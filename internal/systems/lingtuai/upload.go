package lingtuai

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type File struct {
	ID  int64  `json:"file_id"`
	URL string `json:"url"`
}

func (c *Client) Upload(ctx context.Context, path string) (File, error) {
	var out File
	f, e := os.Open(path)
	if e != nil {
		return out, core.Invalid("无法读取参考文件")
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > 300<<20 {
		return out, core.Invalid("参考文件须为 1 字节到 300 MiB 的普通文件")
	}
	h := sha256.New()
	enc := hex.NewEncoder(h)
	if _, e = io.Copy(enc, io.LimitReader(f, (300<<20)+1)); e != nil {
		return out, core.Fail("config", "无法计算文件哈希")
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return out, core.Fail("config", "无法重新读取文件")
	}
	contentType := mime.TypeByExtension(filepath.Ext(path))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	var signed struct {
		ID        json.Number `json:"fileId"`
		URL       string      `json:"url"`
		UploadURL string      `json:"uploadUrl"`
		New       *bool       `json:"isNew"`
	}
	started := time.Now()
	if e = c.call(ctx, "POST", "/openapi/file/presign", map[string]any{"fileName": filepath.Base(path), "contentType": contentType, "size": info.Size(), "hash": hex.EncodeToString(h.Sum(nil))}, &signed); e != nil {
		return out, uploadFailure(e, "upload_presign", 0, started)
	}
	fileID, idErr := signed.ID.Int64()
	if idErr != nil || fileID <= 0 || !mediaURL(signed.URL) || signed.New == nil {
		return out, uploadFailure(core.Fail("invalid_response", "上传签名缺少 fileId、url 或 isNew"), "upload_presign", 0, started)
	}
	out = File{fileID, signed.URL}
	if !*signed.New {
		return out, nil
	}
	if !mediaURL(signed.UploadURL) {
		return out, uploadFailure(core.Fail("invalid_response", "上传地址必须为 HTTPS"), "upload_presign", fileID, started)
	}
	req, e := http.NewRequestWithContext(ctx, "PUT", signed.UploadURL, f)
	if e != nil {
		return out, uploadFailure(core.Fail("invalid_response", "上传地址无效"), "upload_presign", fileID, started)
	}
	req.ContentLength = info.Size()
	req.Header.Set("Content-Type", contentType)
	// Dedicated public-network transport: no business credentials or redirects.
	client := &http.Client{Transport: storageTransport{proxy: http.ProxyFromEnvironment}}
	if c.StorageHTTP != nil {
		copy := *c.StorageHTTP
		client = &copy
	}
	client.Timeout = c.API.HTTP.Timeout
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	var putPhase atomic.Pointer[string]
	setPhase := func(phase string) { putPhase.Store(&phase) }
	setPhase("建立上传连接")
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() { setPhase("上传 TLS 握手") },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err == nil {
				setPhase("建立上传连接")
			}
		},
		GotConn: func(httptrace.GotConnInfo) { setPhase("传输文件") },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				setPhase("等待上传响应")
			}
		},
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	started = time.Now()
	resp, e := client.Do(req)
	if e != nil {
		failure := core.Fail("network", "对象存储上传未收到响应")
		var fileError *os.PathError
		var transportError *core.Error
		switch {
		case errors.As(e, &fileError) && fileError.Op == "read":
			failure.Code, failure.Message = "UPLOAD_FILE_READ", "上传期间无法读取本地文件"
		case errors.As(e, &transportError) && transportError.Code == "HTTP_ADDRESS_BLOCKED":
			failure.Code, failure.Message = transportError.Code, "上传地址解析到非公网地址"
		case errors.As(e, &transportError) && transportError.Code == "HTTP_DNS":
			failure.Code, failure.Message = transportError.Code, "上传域名解析失败"
		case errors.As(e, &transportError) && transportError.Code == "HTTP_TIMEOUT":
			failure.Code, failure.Message = transportError.Code, "上传域名解析超时"
		default:
			core.DescribeHTTPFailure(e, failure)
			if failure.Code == "HTTP_TIMEOUT" {
				failure.Message = *putPhase.Load() + "超时"
			}
		}
		return out, uploadFailure(failure, "upload_put", fileID, started)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return out, uploadFailure(storageResponseFailure(resp, c.API.Key), "upload_put", fileID, started)
	}
	started = time.Now()
	if e = c.call(ctx, "POST", "/openapi/file/confirm", map[string]any{"fileId": fileID}, nil); e != nil {
		return out, uploadFailure(e, "upload_confirm", fileID, started)
	}
	return out, nil
}

func uploadFailure(err error, stage string, fileID int64, started time.Time) error {
	failure := *core.Classify(err)
	elapsed := time.Since(started).Milliseconds()
	failure.Stage, failure.FileID, failure.ElapsedMS = stage, fileID, &elapsed
	return &failure
}

var storageRequestID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

func storageResponseFailure(resp *http.Response, key string) *core.Error {
	failure := &core.Error{Type: "api", Message: "对象存储未接受文件", HTTPStatus: resp.StatusCode}
	for _, header := range []string{"X-Request-ID", "X-Tos-Request-Id", "X-Amz-Request-Id", "X-Oss-Request-Id", "X-Cos-Request-Id"} {
		if id := resp.Header.Get(header); storageRequestID.MatchString(id) && (key == "" || !strings.Contains(id, key)) {
			failure.RequestID = id
			break
		}
	}
	var body struct {
		XMLName xml.Name `xml:"Error"`
		Code    string   `xml:"Code"`
	}
	if xml.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body) == nil {
		switch body.Code {
		case "AccessDenied", "SignatureDoesNotMatch", "RequestExpired", "ExpiredToken", "InvalidArgument",
			"InvalidRequest", "EntityTooLarge", "IncompleteBody", "BadDigest", "RequestTimeout",
			"SlowDown", "InternalError", "ServiceUnavailable":
			failure.UpstreamCode = body.Code
		}
	}
	return failure
}
