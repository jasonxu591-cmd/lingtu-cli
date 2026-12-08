package paijian

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type Client struct{ API *core.Client }

func (c Client) Call(ctx context.Context, method, path string, body any, out any) error {
	var response struct {
		Data json.RawMessage `json:"data"`
	}
	if err := c.API.JSON(ctx, method, path, body, &response); err != nil {
		return err
	}
	if len(response.Data) == 0 || string(response.Data) == "null" || json.Unmarshal(response.Data, out) != nil {
		kind := "invalid_response"
		if method != http.MethodGet {
			kind = "outcome_unknown"
		}
		return core.Fail(kind, "拍剪未返回有效回执，请查询原记录")
	}
	return nil
}

func (c Client) Verify(ctx context.Context) error {
	var data struct {
		User *struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"user"`
	}
	if err := c.Call(ctx, http.MethodGet, "/api/auth/me", nil, &data); err != nil {
		return err
	}
	if data.User == nil || data.User.ID == "" || data.User.Status != "active" {
		return core.Fail("authentication", "拍剪未确认有效用户，请核对应用授权")
	}
	return nil
}

var numberedJPEG = regexp.MustCompile(`(?i)^[0-9]+\.jpe?g$`)
var uploadID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type UploadReceipt struct {
	FileID    string `json:"fileId"`
	RequestID string `json:"requestId"`
}

func (c Client) Upload(ctx context.Context, org, group, path, requestID, expectedSHA256, replaceFileID string) (UploadReceipt, error) {
	var receipt UploadReceipt
	name := filepath.Base(path)
	if !numberedJPEG.MatchString(name) || len(name) > 255 || !uploadID.MatchString(requestID) {
		return receipt, core.Invalid("请提供编号 JPG 和有效的原上传请求 ID")
	}
	file, err := os.Open(path)
	if err != nil {
		return receipt, core.Invalid("无法打开图片")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 3 || info.Size() > 524288000 {
		return receipt, core.Invalid("图片文件或大小无效")
	}
	var signature [3]byte
	if _, err := io.ReadFull(file, signature[:]); err != nil || signature != [3]byte{0xff, 0xd8, 0xff} {
		return receipt, core.Invalid("图片不是有效的 JPEG 文件")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return receipt, core.Invalid("无法读取图片")
	}
	digest := sha256.New()
	if n, err := io.Copy(digest, file); err != nil || n != info.Size() || hex.EncodeToString(digest.Sum(nil)) != expectedSHA256 {
		return receipt, core.Invalid("图片与预览不一致")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return receipt, core.Invalid("无法读取图片")
	}

	var signed struct {
		File struct {
			ID string `json:"id"`
		} `json:"file"`
		URL    string            `json:"uploadUrl"`
		Fields map[string]string `json:"fields"`
	}
	apiPath := "/api/orgs/" + url.PathEscape(org) + "/publishing-groups/" + url.PathEscape(group) + "/uploads"
	body := map[string]any{"name": name, "mime": "image/jpeg", "size": info.Size(), "requestId": requestID}
	if replaceFileID != "" {
		body["replaceFileId"] = replaceFileID
	}
	if err := c.Call(ctx, http.MethodPost, apiPath, body, &signed); err != nil {
		return receipt, err
	}
	if signed.File.ID == "" {
		return receipt, core.Fail("outcome_unknown", "上传登记缺少文件 ID，请查询原内容组")
	}
	receipt = UploadReceipt{FileID: signed.File.ID, RequestID: requestID}
	if err := c.transfer(ctx, signed.URL, signed.Fields, name, file, info.Size()); err != nil {
		failure := *core.Classify(err)
		failure.OperationID = signed.File.ID
		return receipt, &failure
	}
	return receipt, nil
}

func (c Client) transfer(ctx context.Context, target string, fields map[string]string, name string, file io.Reader, size int64) error {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || fields == nil {
		return core.Fail("invalid_response", "拍剪返回的素材上传签名无效")
	}
	var framing bytes.Buffer
	writer := multipart.NewWriter(&framing)
	for key, value := range fields {
		if strings.ContainsAny(key, "\r\n") || writer.WriteField(key, value) != nil {
			return core.Fail("invalid_response", "拍剪返回的上传字段无效")
		}
	}
	part := make(textproto.MIMEHeader)
	part.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": name}))
	part.Set("Content-Type", "image/jpeg")
	if _, err := writer.CreatePart(part); err != nil {
		return core.Fail("internal", "无法准备素材上传")
	}
	prefixSize := framing.Len()
	if err := writer.Close(); err != nil {
		return core.Fail("internal", "无法准备素材上传")
	}
	prefix, suffix := framing.Bytes()[:prefixSize], framing.Bytes()[prefixSize:]
	body := io.MultiReader(bytes.NewReader(prefix), io.LimitReader(file, size), bytes.NewReader(suffix))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, body)
	if err != nil {
		return core.Fail("invalid_response", "拍剪返回的素材上传地址无效")
	}
	req.ContentLength = int64(framing.Len()) + size
	req.Header.Set("Content-Type", writer.FormDataContentType())
	// Use the no-redirect transport without attaching the business credential.
	resp, err := c.API.HTTP.Do(req)
	if err != nil {
		return core.Fail("outcome_unknown", "素材直传结果未知，请查询原文件")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		kind := "api"
		if resp.StatusCode >= 500 {
			kind = "outcome_unknown"
		}
		return &core.Error{Type: kind, Service: "paijian", Stage: "upload", HTTPStatus: resp.StatusCode, Message: "素材直传未获得成功回执"}
	}
	return nil
}
