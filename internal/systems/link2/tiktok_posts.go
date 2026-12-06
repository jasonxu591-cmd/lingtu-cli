package link2

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type TikTokPost struct {
	ID           string `json:"id"`
	URL          string `json:"url"`
	Description  string `json:"description,omitempty"`
	CreatedAt    *int64 `json:"createdAt,omitempty"`
	PlayCount    *int64 `json:"playCount,omitempty"`
	LikeCount    *int64 `json:"likeCount,omitempty"`
	CommentCount *int64 `json:"commentCount,omitempty"`
	ShareCount   *int64 `json:"shareCount,omitempty"`
}

type TikTokPostsPage struct {
	RequestID  string       `json:"requestId"`
	Username   string       `json:"username"`
	Posts      []TikTokPost `json:"posts"`
	HasMore    bool         `json:"hasMore"`
	NextCursor *string      `json:"nextCursor"`
}

var tiktokUsername = regexp.MustCompile(`^[a-zA-Z0-9._]{1,64}$`)
var tiktokCursor = regexp.MustCompile(`^(0|[1-9][0-9]{0,19})$`)

func tiktokProfileUsername(input string) string {
	input = strings.TrimSpace(input)
	if handle := strings.TrimPrefix(input, "@"); tiktokUsername.MatchString(handle) {
		return strings.ToLower(handle)
	}
	link, err := url.Parse(input)
	if err != nil || link.Scheme != "https" || link.User != nil || link.Port() != "" {
		return ""
	}
	switch strings.ToLower(link.Hostname()) {
	case "tiktok.com", "www.tiktok.com", "m.tiktok.com":
	default:
		return ""
	}
	path := strings.TrimSuffix(link.Path, "/")
	if !strings.HasPrefix(path, "/@") {
		return ""
	}
	handle := strings.TrimPrefix(path, "/@")
	if !tiktokUsername.MatchString(handle) {
		return ""
	}
	return strings.ToLower(handle)
}

func (c Client) FetchTikTokPosts(ctx context.Context, profile, cursor string, count int, requestID string) (TikTokPostsPage, error) {
	username := tiktokProfileUsername(profile)
	if username == "" {
		return TikTokPostsPage{}, core.Invalid("--input 必须为 TikTok 账号主页链接或用户名")
	}
	if count < 1 || count > 20 || !tiktokCursor.MatchString(cursor) {
		return TikTokPostsPage{}, core.Invalid("--count 必须为 1 到 20，--cursor 必须为接口返回的续页游标或 0")
	}
	if !requestUUID.MatchString(requestID) {
		return TikTokPostsPage{}, core.Invalid("--request-id 必须是 UUID")
	}
	const retryHint = "如需重试原页，请使用相同的 --request-id、--input、--cursor 和 --count"
	var response struct {
		Data *TikTokPostsPage `json:"data"`
	}
	meta, err := c.API.JSONDiagnostic(ctx, http.MethodPost, "/api/v1/media/tiktok-posts", map[string]any{
		"username": username, "cursor": cursor, "count": count, "requestId": requestID,
	}, &response)
	if meta.HTTPStatus == http.StatusAccepted || meta.HTTPStatus == http.StatusConflict {
		return TikTokPostsPage{}, &core.Error{Type: "pending", Service: c.API.Service, HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID,
			OperationID: requestID, Message: "主页作品查询或积分结算尚未确认", Hint: retryHint}
	}
	if err != nil {
		failure := *core.Classify(err)
		failure.OperationID = requestID
		if meta.HTTPStatus >= 500 || failure.Type == "outcome_unknown" || failure.Type == "interrupted" || failure.Type == "rate_limit" {
			failure.Hint = retryHint
		}
		return TikTokPostsPage{}, &failure
	}
	page := response.Data
	if meta.HTTPStatus != http.StatusOK || page == nil || page.Username != username || page.Posts == nil ||
		page.HasMore != (page.NextCursor != nil) ||
		(page.NextCursor != nil && (!tiktokCursor.MatchString(*page.NextCursor) || *page.NextCursor == cursor)) {
		return TikTokPostsPage{}, &core.Error{Type: "outcome_unknown", Service: c.API.Service, HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID,
			OperationID: requestID, Message: "灵途 AI 导航未返回可识别的主页作品页", Hint: retryHint}
	}
	page.RequestID = requestID
	return *page, nil
}
