package lingtuai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func PublishOperationFor(method, path string) (string, PublishOperation, error) {
	for name, op := range PublishOperations {
		if op.Method == method && op.Path == path {
			return name, op, nil
		}
	}
	for name, op := range PublicOperations {
		if !op.Multipart && op.Method == method && op.Path == path {
			return name, op.PublishOperation, nil
		}
	}
	return "", PublishOperation{}, core.Invalid("未接入此发布接口；不会回退 admin 或其他地址")
}
func ValidatePublish(method, path string, params map[string]any) error {
	name, op, e := PublishOperationFor(method, path)
	if e != nil {
		return e
	}
	if params == nil {
		return core.Invalid("接口参数必须为 JSON 对象")
	}
	if hasCredential(params) {
		return core.Invalid("发布参数不能包含认证凭据")
	}
	for _, key := range op.Required {
		v, ok := params[key]
		if !ok || v == nil || v == "" {
			return core.Invalid("缺少发布参数：%s", key)
		}
	}
	if method == "GET" {
		if _, e = publishQuery(params); e != nil {
			return e
		}
	}
	if name == "ai-schedule" {
		if v, ok := params["stream"]; ok && v != false {
			return core.Invalid("AI排期只支持 stream=false")
		}
	}
	if strings.HasPrefix(name, "draft-") {
		if name == "draft-create" || name == "draft-update" || name == "draft-complete" {
			p, ok := params["payload"].(map[string]any)
			if !ok || fmt.Sprint(p["schemaVersion"]) != "1" {
				return core.Invalid("仅支持完整网页草稿 schemaVersion=1")
			}
			for _, key := range []string{"accountSelections", "publishTasks", "unassignedMedia"} {
				if _, ok := p[key].([]any); !ok {
					return core.Invalid("云草稿缺少数组：%s", key)
				}
			}
			if _, ok := p["scheduleSettings"].(map[string]any); !ok {
				return core.Invalid("云草稿缺少排期设置")
			}
			if _, ok := p["lastAiScheduleResult"]; !ok {
				return core.Invalid("云草稿缺少 AI 结果字段")
			}
		}
	}
	return nil
}
func hasCredential(v any) bool {
	switch value := v.(type) {
	case map[string]any:
		for key, item := range value {
			key = strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(key))
			switch key {
			case "apikey", "xapikey", "authorization", "token", "accesstoken", "clientsecret", "lingtuaikey", "lingtuclikey", "lingtuapikey":
				return true
			}
			if hasCredential(item) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if hasCredential(item) {
				return true
			}
		}
	}
	return false
}
func publishQuery(params map[string]any) (string, error) {
	out := url.Values{}
	scalar := func(v any) (string, error) {
		switch x := v.(type) {
		case string:
			return x, nil
		case bool:
			if x {
				return "true", nil
			}
			return "false", nil
		case json.Number:
			return x.String(), nil
		case float64:
			return fmt.Sprint(x), nil
		default:
			return "", core.Invalid("查询参数只支持标量或标量数组")
		}
	}
	for key, v := range params {
		if v == nil {
			continue
		}
		if items, ok := v.([]any); ok {
			for _, item := range items {
				s, e := scalar(item)
				if e != nil {
					return "", e
				}
				out.Add(key, s)
			}
		} else {
			s, e := scalar(v)
			if e != nil {
				return "", e
			}
			out.Set(key, s)
		}
	}
	return out.Encode(), nil
}

// Publish sends exactly one request to a registered endpoint. Mutations
// require explicit confirmation at the CLI boundary and are never retried.
func (c *Client) Publish(ctx context.Context, method, path string, params map[string]any) (map[string]any, error) {
	if e := ValidatePublish(method, path, params); e != nil {
		return nil, e
	}
	name, _, _ := PublishOperationFor(method, path)
	var data json.RawMessage
	if method == "GET" {
		query, _ := publishQuery(params)
		if query != "" {
			path += "?" + query
		}
		if e := c.call(ctx, method, path, nil, &data); e != nil {
			return nil, e
		}
	} else if name == "ai-schedule" {
		body := map[string]any{}
		for k, v := range params {
			body[k] = v
		}
		body["stream"] = false
		var raw json.RawMessage
		if e := c.API.JSON(ctx, method, path, body, &raw); e != nil {
			return nil, e
		}
		var response struct {
			Code    *int              `json:"code"`
			Data    json.RawMessage   `json:"data"`
			Choices []json.RawMessage `json:"choices"`
		}
		if json.Unmarshal(raw, &response) != nil {
			return nil, core.Fail("outcome_unknown", "AI排期响应无效")
		}
		data = raw
		if response.Code != nil {
			if *response.Code != 0 {
				return nil, &core.Error{Type: "api", Service: "lingtuai", Message: "AI排期请求失败", UpstreamCode: *response.Code}
			}
			data = response.Data
		}
		var completion struct {
			Choices []json.RawMessage `json:"choices"`
		}
		if json.Unmarshal(data, &completion) != nil || completion.Choices == nil {
			return nil, core.Fail("invalid_response", "AI排期响应缺少 choices")
		}
	} else {
		// Management endpoints may legitimately return code=0,data=null. Preserve
		// their result without weakening generation/list response validation.
		var envelope struct {
			Code    *int            `json:"code"`
			Data    json.RawMessage `json:"data"`
			Message string          `json:"message"`
			Msg     string          `json:"msg"`
		}
		meta, e := c.API.JSONDiagnostic(ctx, method, path, params, &envelope)
		if e != nil {
			return nil, e
		}
		if envelope.Code == nil {
			return nil, &core.Error{Type: "outcome_unknown", Service: "lingtuai", Message: "发布接口响应缺少业务状态码", HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID}
		}
		if *envelope.Code != 0 {
			message := envelope.Message
			if message == "" {
				message = envelope.Msg
			}
			return nil, &core.Error{Type: "api", Service: "lingtuai", Message: "发布接口业务请求失败", UpstreamCode: *envelope.Code,
				HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID, UpstreamMessage: core.SafeDiagnosticText(message, c.API.Key)}
		}
		data = envelope.Data
		if len(data) == 0 {
			data = json.RawMessage("null")
		}
		if name == "create-creator-post" {
			var created struct {
				PostID json.RawMessage `json:"postId"`
			}
			if json.Unmarshal(data, &created) != nil || opaque(created.PostID) == "" {
				return nil, &core.Error{Type: "outcome_unknown", Service: "lingtuai", Message: "发布已提交但响应缺少 postId，请核实原任务，不能自动重发", HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID}
			}
		}
		if (name == "draft-create" || name == "posts-reschedule") && string(data) == "null" {
			return nil, &core.Error{Type: "outcome_unknown", Service: "lingtuai", Message: "写操作已受理但没有返回可核实的结果", HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID}
		}
	}
	return map[string]any{"code": 0, "data": data}, nil
}
