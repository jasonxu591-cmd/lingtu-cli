// Package create adapts the published create.ailingtu.cn APIs.
package create

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type Client struct{ HTTP *core.Client }
type Filters struct {
	Industry    string `json:"industry,omitempty"`
	ProductType string `json:"productType,omitempty"`
	Inspiration string `json:"inspiration,omitempty"`
	Category1   string `json:"category1,omitempty"`
	Category2   string `json:"category2,omitempty"`
	From        string `json:"from,omitempty"`
	To          string `json:"to,omitempty"`
}
type SearchInput struct {
	Query     string  `json:"q"`
	RequestID string  `json:"requestId"`
	Mode      string  `json:"preference"`
	Filters   Filters `json:"filters"`
	Sort      string  `json:"sort,omitempty"`
	Page      string  `json:"page,omitempty"`
	SearchID  string  `json:"searchId,omitempty"`
}
type SearchResult struct {
	Items                []json.RawMessage `json:"items"`
	Total                int               `json:"total"`
	Page                 int               `json:"page"`
	Pages                int               `json:"pages"`
	SearchID             string            `json:"searchId,omitempty"`
	SearchLogID          string            `json:"searchLogId,omitempty"`
	FallbackFromSearchID string            `json:"fallbackFromSearchId,omitempty"`
	Understanding        string            `json:"understanding,omitempty"`
	Query                string            `json:"query,omitempty"`
}
type Facet struct {
	Kind   string  `json:"kind"`
	Name   string  `json:"name"`
	Parent *string `json:"parent"`
}

var Sorts = []string{"relevance", "date-desc", "date-asc", "number-desc", "views", "likes", "saves", "comments", "shares"}
var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var safeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,191}$`)
var operation = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,199}$`)

func ValidateID(id string) error {
	if !safeID.MatchString(id) {
		return core.Invalid("案例或复刻 ID 无效")
	}
	return nil
}
func ValidateOperation(id string) error {
	if !operation.MatchString(id) {
		return core.Invalid("operation-id 必须为 1–200 个安全 ASCII 字符")
	}
	return nil
}
func jsLength(s string) int { return len(utf16.Encode([]rune(s))) }
func ValidateSearch(input SearchInput) error {
	if !utf8.ValidString(input.Query) || strings.TrimSpace(input.Query) == "" || jsLength(input.Query) > 500 {
		return core.Invalid("query 必须为 1–500 个字符")
	}
	if !uuidPattern.MatchString(input.RequestID) {
		return core.Invalid("request-id 必须为 UUID")
	}
	if input.Mode != "auto" && input.Mode != "keyword" && input.Mode != "ai" {
		return core.Invalid("mode 仅支持 auto/keyword/ai")
	}
	if input.Mode == "keyword" && jsLength(input.Query) > 200 {
		return core.Invalid("关键词模式最多 200 个字符")
	}
	if input.Sort != "" {
		found := false
		for _, s := range Sorts {
			if s == input.Sort {
				found = true
			}
		}
		if !found {
			return core.Invalid("sort 不受支持")
		}
	}
	if !regexp.MustCompile(`^[0-9]{1,6}$`).MatchString(input.Page) || input.Page == "0" {
		return core.Invalid("page 必须为 1–999999")
	}
	if jsLength(input.SearchID) > 191 {
		return core.Invalid("search-id 过长")
	}
	if input.Mode == "keyword" && input.SearchID != "" {
		return core.Invalid("关键词翻页应沿用原 --request-id，不使用 --search-id")
	}
	for _, v := range []string{input.Filters.Industry, input.Filters.ProductType, input.Filters.Category1, input.Filters.Category2} {
		if !utf8.ValidString(v) || jsLength(v) > 100 {
			return core.Invalid("分类筛选值最多 100 个字符")
		}
	}
	switch input.Filters.Inspiration {
	case "", "tk-photo", "tk-video", "xhs-photo", "1688":
	default:
		return core.Invalid("inspiration 仅支持 tk-photo、tk-video、xhs-photo 或 1688")
	}
	for _, v := range []string{input.Filters.From, input.Filters.To} {
		if v != "" {
			parsed, err := time.Parse("2006-01-02", v)
			if err != nil || parsed.Format("2006-01-02") != v {
				return core.Invalid("日期必须为有效的 YYYY-MM-DD")
			}
		}
	}
	if input.Filters.From != "" && input.Filters.To != "" && input.Filters.From > input.Filters.To {
		return core.Invalid("开始日期不能晚于结束日期")
	}
	data, _ := json.Marshal(input)
	if len(data) > 8000 {
		return core.Invalid("搜索请求超过接口 8000 字节限制")
	}
	return nil
}
func (c *Client) Facets(ctx context.Context) ([]Facet, error) {
	var out []Facet
	if err := c.HTTP.JSON(ctx, "GET", "/api/facets", nil, &out); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, core.Fail("invalid_response", "分类接口未返回数组")
	}
	for _, f := range out {
		if f.Kind == "" || f.Name == "" {
			return nil, core.Fail("invalid_response", "分类接口字段不完整")
		}
	}
	return out, nil
}
func (c *Client) Search(ctx context.Context, input SearchInput) (SearchResult, error) {
	var out SearchResult
	if err := ValidateSearch(input); err != nil {
		return out, err
	}
	if err := c.HTTP.JSON(ctx, "POST", "/api/agent/search", input, &out); err != nil {
		return out, meteredError(err, input.RequestID, c.HTTP.Origin)
	}
	if out.Items == nil || out.Total < 0 || out.Pages < 1 || out.Page < 1 || out.Page > out.Pages {
		return out, meteredError(core.Fail("invalid_response", "搜索响应缺少有效的列表和分页字段"), input.RequestID, c.HTTP.Origin)
	}
	return out, nil
}
func (c *Client) Case(ctx context.Context, id, format, operationID string) (json.RawMessage, string, error) {
	if err := ValidateID(id); err != nil {
		return nil, "", err
	}
	if err := ValidateOperation(operationID); err != nil {
		return nil, "", err
	}
	if format != "json" && format != "markdown" {
		return nil, "", core.Invalid("format 仅支持 json/markdown")
	}
	path := "/api/agent/cases/" + url.PathEscape(id) + "?format=" + format
	headers := map[string]string{"Idempotency-Key": operationID}
	if format == "markdown" {
		content, err := c.HTTP.TextHeaders(ctx, "GET", path, headers)
		if err != nil {
			return nil, "", meteredError(err, operationID, c.HTTP.Origin)
		}
		return nil, content, nil
	}
	var raw json.RawMessage
	if err := c.HTTP.JSONHeaders(ctx, "GET", path, nil, &raw, headers); err != nil {
		return nil, "", meteredError(err, operationID, c.HTTP.Origin)
	}
	var shape struct {
		ID    string  `json:"id"`
		Title *string `json:"title"`
	}
	if json.Unmarshal(raw, &shape) != nil || shape.ID != id || shape.Title == nil {
		return nil, "", meteredError(core.Fail("invalid_response", "案例响应与请求不匹配"), operationID, c.HTTP.Origin)
	}
	return raw, "", nil
}
func (c *Client) Remakes(ctx context.Context, caseID, remakeID, operationID string) (json.RawMessage, error) {
	if err := ValidateID(caseID); err != nil {
		return nil, err
	}
	if remakeID != "" {
		if err := ValidateID(remakeID); err != nil {
			return nil, err
		}
	}
	if err := ValidateOperation(operationID); err != nil {
		return nil, err
	}
	path := "/api/cases/" + url.PathEscape(caseID) + "/remakes"
	if remakeID != "" {
		path += "/" + url.PathEscape(remakeID)
	}
	var raw json.RawMessage
	if err := c.HTTP.JSONHeaders(ctx, "GET", path, nil, &raw, map[string]string{"Idempotency-Key": operationID}); err != nil {
		failure := core.Classify(meteredError(err, operationID, c.HTTP.Origin))
		if failure.Type == "gone" {
			failure.Message = "复刻作品读取接口已停用"
			failure.Hint = "使用 lingtu inspiration cases get 读取原案例"
		}
		return nil, failure
	}
	if remakeID != "" {
		var shape struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &shape) != nil || shape.ID != remakeID {
			return nil, meteredError(core.Fail("invalid_response", "复刻响应与请求不匹配"), operationID, c.HTTP.Origin)
		}
	} else {
		var shape struct {
			Items []json.RawMessage `json:"items"`
		}
		if json.Unmarshal(raw, &shape) != nil || shape.Items == nil {
			return nil, meteredError(core.Fail("invalid_response", "复刻列表格式无效"), operationID, c.HTTP.Origin)
		}
	}
	return raw, nil
}
func meteredError(err error, operationID, origin string) error {
	e := core.Classify(err)
	e.OperationID = operationID
	e.Retryable = false
	switch e.UpstreamCode {
	case "ORGANIZATION_INSUFFICIENT_BALANCE":
		e.Hint = "所选团队工作区算力不足，请在灵途创作的工作区钱包处理"
		return e
	case "INSUFFICIENT_BALANCE":
		e.Hint = "个人共享算力不足，请在账号中心处理"
		return e
	case "SPEND_NOT_AUTHORIZED":
		e.Hint = "请在账号中心为灵途创作单独开通共享算力使用权限"
		return e
	case "SEARCH_RECONCILIATION_REQUIRED":
		e.Hint = "原搜索的结果或结算待核对；保留原 request-id"
		return e
	case "SEARCH_FAILED":
		e.Hint = "该次搜索已明确失败；需要再次发起搜索时使用新的 request-id"
		return e
	}
	switch e.Type {
	case "authentication":
		e.Hint = "请在账号中心检查用户 API Key 是否有效并授权灵途创作"
	case "authorization":
		e.Hint = "请先通过网页登录灵途创作关联账号，业务权限由产品判断"
	case "quota":
		if e.Quota != nil || e.UpstreamCode == "QUOTA_EXCEEDED" {
			e.Hint = "本站 Agent 额度不足，请等待额度重置或查看会员方案"
			e.MembershipURL = origin + "/membership"
		} else {
			e.Hint = "请核对当前工作区的算力余额和授权"
		}
	case "rate_limit":
		e.Hint = "已触发系统限流；等待后手动重试同次操作，沿用操作标识和全部原参数"
	case "gone":
		e.Hint = "AI 搜索结果已过期或不可用；需要重新搜索并使用新的 request-id"
	case "conflict":
		e.Hint = "操作正在处理或幂等参数冲突；核对原操作标识和全部参数，不要自动换标识重试"
	default:
		e.Hint = "请保留操作标识；若确认重试同次操作，沿用该标识和全部原参数，不自动重试"
	}
	return e
}
