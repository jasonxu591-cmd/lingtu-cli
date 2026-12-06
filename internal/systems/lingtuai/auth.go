package lingtuai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

// CheckBinding retrieves the credential for one LOCAL binding. The caller must
// use an anonymous client: an existing business key is not needed for pickup.
// Only the observed, exact unbound response is interpreted as still waiting.
// A GET may consume the handover; transport failures must not be retried blindly.
func (c *Client) CheckBinding(ctx context.Context, externalID, token string) (string, bool, error) {
	if c.API.Key != "" || externalID == "" || token == "" {
		return "", false, core.Invalid("绑定查询必须使用匿名客户端及本次授权标识")
	}
	query := url.Values{"platform": {"LOCAL"}, "externUid": {externalID}, "token": {token}}
	var response struct {
		Code    *int   `json:"code"`
		Message string `json:"message"`
		Data    *struct {
			Key string `json:"key"`
		} `json:"data"`
	}
	// net/http may replay GET on a failed reused connection. Pickup may be
	// consumptive, so use fresh connections even though the wire method is GET.
	api := *c.API
	httpClient := *c.API.HTTP
	var transport *http.Transport
	if httpClient.Transport == nil {
		transport = http.DefaultTransport.(*http.Transport).Clone()
	} else if existing, ok := httpClient.Transport.(*http.Transport); ok {
		transport = existing.Clone()
	} else {
		return "", false, core.Fail("config", "当前 HTTP 客户端无法保证领取请求不自动重试")
	}
	transport.DisableKeepAlives = true
	defer transport.CloseIdleConnections()
	httpClient.Transport = transport
	api.HTTP = &httpClient
	if err := api.JSON(ctx, http.MethodGet, "/v1/apiKeyBind/check?"+query.Encode(), nil, &response); err != nil {
		// This endpoint carries a secret in the query. Do not propagate any
		// server-controlled request IDs, codes, actions or retry instructions.
		e := core.Classify(err)
		return "", false, &core.Error{Type: e.Type, Service: "lingtuai", Message: "绑定领取未得到可确认的响应，已停止查询", Hint: "领取是否已完成尚不确定；不要反复点击确认或自动重领。"}
	}
	if response.Code == nil {
		return "", false, core.Fail("invalid_response", "绑定查询缺少业务状态码")
	}
	if *response.Code == -1 && response.Message == "请先绑定apiKey" && response.Data == nil {
		return "", true, nil
	}
	if *response.Code != 0 {
		return "", false, core.Fail("api", "绑定查询返回未识别的业务错误，已停止查询")
	}
	if response.Data == nil || response.Data.Key == "" {
		return "", false, core.Fail("invalid_response", "绑定查询未返回有效凭证")
	}
	return response.Data.Key, false, nil
}

// VerifyIdentity checks the read-only user endpoint without submitting work.
// The user payload is intentionally not exposed: it may contain private fields.
func (c *Client) VerifyIdentity(ctx context.Context) error {
	var info map[string]json.RawMessage
	if err := c.call(ctx, http.MethodGet, "/v1/user/info", nil, &info); err != nil {
		return err
	}
	if len(info) == 0 {
		return core.Fail("invalid_response", "用户信息为空，无法确认凭证有效")
	}
	return nil
}
