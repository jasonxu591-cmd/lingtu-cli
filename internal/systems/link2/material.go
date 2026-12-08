package link2

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type Material struct {
	RequestID     string   `json:"requestId"`
	Author        string   `json:"author,omitempty"`
	Description   string   `json:"description,omitempty"`
	Cover         string   `json:"cover,omitempty"`
	Video         string   `json:"video,omitempty"`
	VideoPreview  string   `json:"videoPreview,omitempty"`
	VideoDownload string   `json:"videoDownload,omitempty"`
	ImageDownload string   `json:"imageDownload,omitempty"`
	Images        []string `json:"images"`
	Archive       *struct {
		ExpiresAt int64  `json:"expiresAt"`
		Signature string `json:"signature"`
	} `json:"archive,omitempty"`
}

// PhotoMaterial is the photo-only result, with the extraction details kept as metadata.
type PhotoMaterial struct {
	Images   []string `json:"images"`
	Metadata Material `json:"metadata"`
}

func (c Client) FetchPhotos(ctx context.Context, source, requestID string) (PhotoMaterial, error) {
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" {
		return PhotoMaterial{}, core.Invalid("必须提供小红书 HTTPS 图文链接")
	}
	host := strings.ToLower(u.Hostname())
	if host != "xhslink.com" && host != "xhslink.cn" && host != "xiaohongshu.com" && !strings.HasSuffix(host, ".xiaohongshu.com") {
		return PhotoMaterial{}, core.Invalid("必须提供小红书 HTTPS 图文链接")
	}
	material, err := c.FetchMaterial(ctx, "xiaohongshu", source, requestID)
	if err != nil {
		failure := *core.Classify(err)
		if failure.Hint != "" {
			failure.Hint = "如需重试原操作，请使用相同的 --request-id 和 --url"
		}
		return PhotoMaterial{}, &failure
	}
	if material.Video != "" || material.VideoDownload != "" || material.VideoPreview != "" {
		return PhotoMaterial{}, &core.Error{Type: "unsupported", Service: c.API.Service,
			OperationID: material.RequestID, Message: "仅支持小红书图文，不支持视频笔记"}
	}
	images := material.Images
	if len(images) <= 1 && material.ImageDownload != "" {
		images = []string{material.ImageDownload}
	}
	return PhotoMaterial{Images: images, Metadata: material}, nil
}

var requestUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func (c Client) FetchMaterial(ctx context.Context, platform, source, requestID string) (Material, error) {
	switch platform {
	case "tiktok", "douyin", "wechat_channels", "instagram", "xiaohongshu":
	default:
		return Material{}, core.Invalid("--platform 必须为 tiktok、douyin、wechat_channels、instagram 或 xiaohongshu")
	}
	if strings.TrimSpace(source) == "" || len(utf16.Encode([]rune(source))) > 2048 {
		return Material{}, core.Invalid("--url 必须提供公开作品链接或分享文本，最多 2048 字符")
	}
	if !requestUUID.MatchString(requestID) {
		return Material{}, core.Invalid("--request-id 必须是 UUID")
	}

	retryHint := "如需重试原操作，请使用相同的 --request-id、--platform 和 --url"
	var response struct {
		Data *Material `json:"data"`
	}
	meta, err := c.API.JSONDiagnostic(ctx, http.MethodPost, "/api/v1/media/download", map[string]string{
		"platform": platform, "url": source, "requestId": requestID,
	}, &response)
	if meta.HTTPStatus == http.StatusAccepted || meta.HTTPStatus == http.StatusConflict {
		return Material{}, &core.Error{Type: "pending", Service: c.API.Service, HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID,
			OperationID: requestID, Message: "素材解析或积分结算尚未确认", Hint: retryHint}
	}
	if err != nil {
		failure := *core.Classify(err)
		failure.OperationID = requestID
		switch failure.Type {
		case "outcome_unknown", "interrupted", "rate_limit":
			failure.Hint = retryHint
		}
		if failure.HTTPStatus == http.StatusUnprocessableEntity {
			failure.Type = "unsupported"
			failure.Message = "该作品暂无可下载的媒体"
		}
		return Material{}, &failure
	}
	invalid := &core.Error{Type: "outcome_unknown", Service: c.API.Service, HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID,
		OperationID: requestID, Message: "灵途 AI 导航未返回可识别的素材", Hint: retryHint}
	out := response.Data
	if meta.HTTPStatus != http.StatusOK || out == nil || out.Images == nil {
		return Material{}, invalid
	}
	for _, link := range []*string{&out.Cover, &out.Video, &out.VideoPreview, &out.VideoDownload, &out.ImageDownload} {
		if *link != "" {
			resolved, ok := mediaURL(c.API.Origin, *link)
			if !ok {
				return Material{}, invalid
			}
			*link = resolved
		}
	}
	for i, link := range out.Images {
		resolved, ok := mediaURL(c.API.Origin, link)
		if !ok {
			return Material{}, invalid
		}
		out.Images[i] = resolved
	}
	if out.VideoDownload == "" && out.Video == "" && out.ImageDownload == "" && len(out.Images) == 0 {
		return Material{}, invalid
	}
	out.RequestID = requestID
	return *out, nil
}

func mediaURL(origin, raw string) (string, bool) {
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		raw = origin + raw
	}
	u, err := url.Parse(raw)
	return raw, err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") && u.User == nil && u.Fragment == ""
}
