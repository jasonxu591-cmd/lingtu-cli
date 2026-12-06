package lingtuai

import (
	"context"
	"encoding/json"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func (c *Client) PublishCover(ctx context.Context, account, path string) (json.RawMessage, error) {
	if !positiveID(account) {
		return nil, core.Invalid("封面上传需要账号正整数主键")
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !contains([]string{".jpg", ".jpeg", ".png", ".webp"}, ext) {
		return nil, core.Invalid("封面须为 JPG、PNG 或 WebP")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, core.Invalid("无法读取封面")
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, (10<<20)+1))
	if e != nil || len(b) == 0 || len(b) > 10<<20 {
		return nil, core.Invalid("封面须为 1 字节到 10 MiB")
	}
	var response struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	e = c.API.MultipartFields(ctx, "/v1/creator/tiktokshop/uploadPhoto", filepath.Base(path), b, map[string]string{"id": account, "returnCoverFileId": "true"}, &response)
	if e != nil {
		return nil, e
	}
	if response.Code == nil || *response.Code != 0 || len(response.Data) == 0 || string(response.Data) == "null" {
		return nil, core.Fail("outcome_unknown", "封面上传未获得可确认结果")
	}
	return response.Data, nil
}
