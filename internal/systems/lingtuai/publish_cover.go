package lingtuai

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func (c *Client) PublishCover(ctx context.Context, account, path string) (json.RawMessage, error) {
	return c.publishImage(ctx, "/openapi/tiktokshop/creatorAccount/photo/upload", account, path, true)
}

func (c *Client) CommentImage(ctx context.Context, creator, path string) (json.RawMessage, error) {
	return c.publishImage(ctx, "/openapi/tiktok/comment/image/upload", creator, path, false)
}

func (c *Client) publishImage(ctx context.Context, endpoint, creator, path string, cover bool) (json.RawMessage, error) {
	if strings.TrimSpace(creator) == "" {
		return nil, core.Invalid("图片上传需要 creatorId")
	}
	ext := strings.ToLower(filepath.Ext(path))
	if cover && !contains([]string{".jpg", ".jpeg", ".png", ".webp"}, ext) {
		return nil, core.Invalid("封面须为 JPG、PNG 或 WebP")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, core.Invalid("无法读取图片")
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, (10<<20)+1))
	if e != nil || len(b) == 0 || len(b) > 10<<20 {
		return nil, core.Invalid("图片须为 1 字节到 10 MiB")
	}
	var response struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	fields := map[string]string{"creatorId": creator}
	if cover {
		fields["returnCoverFileId"] = "true"
	}
	e = c.API.MultipartFields(ctx, endpoint, filepath.Base(path), b, fields, &response)
	if e != nil {
		return nil, e
	}
	if response.Code != nil && *response.Code != 0 {
		return nil, &core.Error{Type: "api", Service: "lingtuai", Message: "图片上传失败", UpstreamCode: *response.Code}
	}
	if response.Code == nil || len(response.Data) == 0 || string(response.Data) == "null" {
		return nil, core.Fail("outcome_unknown", "图片上传未获得可确认结果")
	}
	return response.Data, nil
}
