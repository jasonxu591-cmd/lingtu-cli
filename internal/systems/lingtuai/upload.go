package lingtuai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/download"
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
		ID        int64  `json:"fileId"`
		URL       string `json:"url"`
		UploadURL string `json:"uploadUrl"`
		New       *bool  `json:"isNew"`
	}
	if e = c.call(ctx, "POST", "/v1/file/presign", map[string]any{"fileName": filepath.Base(path), "contentType": contentType, "size": info.Size(), "hash": hex.EncodeToString(h.Sum(nil))}, &signed); e != nil {
		return out, e
	}
	if signed.ID <= 0 || !mediaURL(signed.URL) || signed.New == nil {
		return out, core.Fail("invalid_response", "上传签名缺少 fileId、url 或 isNew")
	}
	out = File{signed.ID, signed.URL}
	if !*signed.New {
		return out, nil
	}
	if !mediaURL(signed.UploadURL) {
		return out, core.Fail("invalid_response", "上传地址必须为 HTTPS")
	}
	req, e := http.NewRequestWithContext(ctx, "PUT", signed.UploadURL, f)
	if e != nil {
		return out, core.Fail("invalid_response", "上传地址无效")
	}
	req.ContentLength = info.Size()
	req.Header.Set("Content-Type", contentType)
	// Dedicated public-network transport: no business credentials or redirects.
	client := download.Client()
	if c.StorageHTTP != nil {
		copy := *c.StorageHTTP
		client = &copy
	}
	client.Timeout = c.API.HTTP.Timeout
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, e := client.Do(req)
	if e != nil {
		return out, core.Fail("network", "对象存储上传失败；不会自动重新提交")
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return out, core.Fail("api", "对象存储未接受文件")
	}
	if e = c.call(ctx, "POST", "/v1/file/confirm", map[string]any{"fileId": signed.ID}, nil); e != nil {
		return out, e
	}
	return out, nil
}
