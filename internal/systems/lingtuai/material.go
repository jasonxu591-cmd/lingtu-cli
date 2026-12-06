package lingtuai

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

// PhotoMaterial preserves source metadata and the ordered image URLs.
type PhotoMaterial struct {
	Images   []string        `json:"images"`
	Metadata json.RawMessage `json:"metadata"`
}

func (c *Client) FetchPhotos(ctx context.Context, source string) (PhotoMaterial, error) {
	var out PhotoMaterial
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !(u.Hostname() == "xhslink.com" || u.Hostname() == "xiaohongshu.com" || strings.HasSuffix(u.Hostname(), ".xiaohongshu.com")) {
		return out, core.Invalid("必须提供小红书 HTTPS 图文链接")
	}
	var raw json.RawMessage
	if err := c.call(ctx, "POST", "/v1/material/fetch", map[string]string{"videoUrl": source}, &raw); err != nil {
		return out, err
	}
	var data struct {
		MaterialType string            `json:"materialType"`
		ImageList    []json.RawMessage `json:"imageList"`
		CoverURL     string            `json:"coverUrl"`
		DownloadAddr string            `json:"downloadAddr"`
		PlayAddr     string            `json:"playAddr"`
		VideoURL     string            `json:"videoUrl"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return out, core.Fail("invalid_response", "素材响应无效；不自动重提")
	}
	if strings.EqualFold(data.MaterialType, "VIDEO") {
		return out, core.Fail("unsupported", "仅支持小红书图文，不支持视频笔记")
	}
	for _, rawImage := range data.ImageList {
		var img struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(rawImage, &img) != nil {
			if json.Unmarshal(rawImage, &img.URL) != nil {
				return out, core.Fail("invalid_response", "图片条目无效")
			}
		}
		if !mediaURL(img.URL) {
			return out, core.Fail("invalid_response", "图片地址无效")
		}
		out.Images = append(out.Images, img.URL)
	}
	if len(out.Images) == 0 {
		if data.DownloadAddr != "" || data.PlayAddr != "" || (data.VideoURL != "" && data.VideoURL != source) {
			return out, core.Fail("unsupported", "仅支持图文，不下载视频封面冒充图文")
		}
		if !mediaURL(data.CoverURL) {
			return out, core.Fail("invalid_response", "素材未返回有效图片")
		}
		out.Images = []string{data.CoverURL}
	}
	out.Metadata = raw
	return out, nil
}
