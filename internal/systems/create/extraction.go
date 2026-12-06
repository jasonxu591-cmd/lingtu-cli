package create

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

// ValidateExtractionURL preserves the original signed URL; only the configured
// Create origin receives it, and the server resolves platform share links.
func ValidateExtractionURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || strings.ContainsAny(raw, " \t\r\n") || u.Path == "" || u.Path == "/" {
		return core.Invalid("请提供完整的 HTTPS 作品 URL，不要传分享文案")
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range []string{"tiktok.com", "xiaohongshu.com", "instagram.com", "douyin.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return nil
		}
	}
	for _, domain := range []string{"xhslink.com", "xhslink.cn", "mp.weixin.qq.com"} {
		if host == domain {
			return nil
		}
	}
	return core.Invalid("链接仅支持 TikTok、小红书、Instagram、抖音及微信公众号")
}

func validateExtractedResult(raw json.RawMessage) error {
	var result struct {
		Images       json.RawMessage `json:"images"`
		ImageCount   *int            `json:"imageCount"`
		VideoURL     string          `json:"videoUrl"`
		CoverOnly    bool            `json:"coverOnly"`
		MaterialType string          `json:"materialType"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return core.Fail("invalid_response", "提取结果格式无效；保留原任务查询，不自动重新付费提取")
	}
	if strings.TrimSpace(result.VideoURL) != "" || strings.EqualFold(strings.TrimSpace(result.MaterialType), "VIDEO") {
		return core.Fail("invalid_response", "提取结果为视频，不支持图文复刻；不使用视频封面，不自动重新付费提取")
	}
	if result.CoverOnly {
		return core.Fail("invalid_response", "提取结果仅含封面（coverOnly=true），不是完整图文；不自动重新付费提取")
	}
	images, err := CreationImageURLs(result.Images)
	if err != nil {
		return err
	}
	if len(images) < 1 || len(images) > 20 || (result.ImageCount != nil && *result.ImageCount != len(images)) {
		return core.Fail("invalid_response", "提取图集缺失或数量不符：需要完整 1–20 张图片（支持单图），imageCount 如有返回须与 images 数量一致；不自动重新付费提取")
	}
	return nil
}

// CreationImageURLs reads both extraction image objects and generated-image URL
// strings. The caller retains the original result, including body and image metadata.
func CreationImageURLs(raw json.RawMessage) ([]string, error) {
	var items []json.RawMessage
	if len(raw) == 0 {
		return nil, nil
	}
	if json.Unmarshal(raw, &items) != nil {
		return nil, core.Fail("invalid_response", "提取图片结果格式无效；保留原任务查询，不自动重新付费提取")
	}
	urls := make([]string, 0, len(items))
	for _, item := range items {
		var image string
		if json.Unmarshal(item, &image) != nil {
			var object struct {
				URL string `json:"url"`
			}
			if json.Unmarshal(item, &object) != nil {
				return nil, core.Fail("invalid_response", "提取图片结果格式无效；保留原任务查询，不自动重新付费提取")
			}
			image = object.URL
		}
		u, err := url.Parse(image)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return nil, core.Fail("invalid_response", "提取图片地址无效；保留原任务查询")
		}
		urls = append(urls, image)
	}
	return urls, nil
}
