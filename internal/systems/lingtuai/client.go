// Package lingtuai adapts the independent Lingtu AI API. It does not use
// account-center authentication or shared compute billing. Its browser binding
// hands over an independent API key through the Lingtu AI API.
package lingtuai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
)

type Client struct {
	API         *core.Client
	Environment string
	StorageHTTP *http.Client
}

// KeyDisabledCode is the observed business response for a disabled API key,
// including when the HTTP status is 200. Other business codes remain unmapped.
const KeyDisabledCode = -2004

func New(c *core.Client, env string) *Client { return &Client{API: c, Environment: env} }
func (c *Client) call(ctx context.Context, method, path string, body any, out any) error {
	var envelope struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	meta, err := c.API.JSONDiagnostic(ctx, method, path, body, &envelope)
	if err != nil {
		failure := *core.Classify(err)
		failure.UpstreamMessage = ""
		return &failure
	}
	if envelope.Code == nil {
		return &core.Error{Type: responseKind(method), Service: "lingtuai", Message: "灵途 AI 响应缺少业务状态码", HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID}
	}
	if *envelope.Code != 0 {
		if *envelope.Code == KeyDisabledCode {
			command := "lingtu auth import --system lingtuai"
			if c.Environment != "production" {
				command += " --env " + c.Environment
			}
			return &core.Error{Type: "authentication", Service: "lingtuai", Message: "灵途 AI API Key 已禁用，无法继续调用", UpstreamCode: KeyDisabledCode,
				HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID,
				Hint: "请在当前环境的灵途 AI API 密钥管理页核对并按需启用此 Key，或在自己的终端执行 " + command + " 导入另一条已启用 Key；不要重复提交原任务。"}
		}
		return &core.Error{Type: "api", Service: "lingtuai", Message: "灵途 AI 业务请求失败", UpstreamCode: *envelope.Code, HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID}
	}
	if out != nil && (len(envelope.Data) == 0 || string(envelope.Data) == "null" || json.Unmarshal(envelope.Data, out) != nil) {
		return &core.Error{Type: responseKind(method), Service: "lingtuai", Message: "灵途 AI 响应数据无效", HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID}
	}
	return nil
}
func responseKind(method string) string {
	if method == "GET" {
		return "invalid_response"
	}
	return "outcome_unknown"
}
func Kind(cap string) string {
	if cap == "content-image" {
		return "IMAGE_GENERATION"
	}
	if cap == "content-video" {
		return "VIDEO_GENERATION"
	}
	return ""
}
func (c *Client) Submit(ctx context.Context, cap string, g tasks.Generation) (tasks.Task, error) {
	if err := Validate(cap, g); err != nil {
		return tasks.Task{}, err
	}
	if g.RequestID != "" {
		return tasks.Task{}, core.Invalid("灵途 AI 尚未确认请求幂等协议，不支持 --request-id")
	}
	params := map[string]any{}
	for k, v := range g.Params {
		params[k] = v
	}
	if err := c.references(ctx, params); err != nil {
		return tasks.Task{}, err
	}
	params["prompt"], params["model"] = g.Prompt, g.Model
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return tasks.Task{}, core.Fail("internal", "无法创建任务标识")
	}
	clientID := hex.EncodeToString(b)
	var created struct {
		ScheduleID json.RawMessage   `json:"scheduleId"`
		TaskIDs    []json.RawMessage `json:"taskIds"`
	}
	if err := c.call(ctx, "POST", "/v1/ai/schedule/create", map[string]any{"taskId": clientID, "type": Kind(cap), "params": params, "nums": g.Count}, &created); err != nil {
		e := core.Classify(err)
		e.OperationID = clientID
		return tasks.Task{}, e
	}
	id := opaque(created.ScheduleID)
	if id == "" {
		return tasks.Task{}, &core.Error{Type: "outcome_unknown", Message: "生成已提交，但响应缺少 scheduleId", OperationID: clientID}
	}
	ref := tasks.Reference{Environment: c.Environment, System: "lingtuai", Capability: cap, Origin: c.API.Origin, ID: id, Count: g.Count}
	for _, raw := range created.TaskIDs {
		v := opaque(raw)
		if v == "" {
			return tasks.Task{}, &core.Error{Type: "outcome_unknown", Message: "生成已提交，但 taskIds 无效", OperationID: clientID, Task: task(ref, "unknown")}
		}
		ref.TaskIDs = append(ref.TaskIDs, v)
	}
	return task(ref, "queued"), nil
}
func opaque(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		if _, err := strconv.ParseUint(n.String(), 10, 64); err == nil {
			return n.String()
		}
	}
	return ""
}
func task(r tasks.Reference, status string) tasks.Task {
	return tasks.Task{Ref: r.Encode(), ID: r.ID, System: r.System, Capability: r.Capability, Status: status}
}
func status(raw string) string {
	switch strings.ToUpper(raw) {
	case "WAITING_SUBMIT", "SUBMITTING", "PENDING":
		return "queued"
	case "PROCESSING", "SUBMIT_FAILED":
		return "running"
	case "COMPLETED", "SUCCEEDED", "SUCCESS", "DONE", "FINISHED":
		return "succeeded"
	case "FAILED", "ERROR", "FAILURE":
		return "failed"
	case "CANCELLED":
		return "cancelled"
	case "EXPIRED":
		return "expired"
	}
	return "unknown"
}

type record struct {
	ID         json.RawMessage `json:"taskId"`
	ScheduleID json.RawMessage `json:"scheduleId"`
	Type       string          `json:"type"`
	Status     string          `json:"status"`
	ResultURL  string          `json:"resultUrl"`
	Custom     struct {
		VideoURL string `json:"videoUrl"`
		CoverURL string `json:"coverUrl"`
	} `json:"customResult"`
	Result struct {
		URL          string `json:"url"`
		ResultURL    string `json:"resultUrl"`
		VideoURL     string `json:"videoUrl"`
		ThumbnailURL string `json:"thumbnailUrl"`
	} `json:"result"`
}

func (c *Client) Get(ctx context.Context, r tasks.Reference) (tasks.Task, error) {
	t := task(r, "queued")
	if Kind(r.Capability) == "" {
		return t, core.Invalid("未知生成能力")
	}
	var raw json.RawMessage
	path := "/v1/ai/task/listByScheduleId?scheduleId=" + url.QueryEscape(r.ID)
	if r.Query == "task" {
		path = "/v1/ai/task/query?taskId=" + url.QueryEscape(r.ID)
	}
	if err := c.call(ctx, "GET", path, nil, &raw); err != nil {
		return t, err
	}
	var rows []record
	if r.Query == "task" {
		var row record
		if json.Unmarshal(raw, &row) != nil || opaque(row.ID) != r.ID {
			return t, core.Fail("invalid_response", "任务详情 ID 不匹配")
		}
		rows = []record{row}
	} else if json.Unmarshal(raw, &rows) != nil {
		var list map[string]json.RawMessage
		if json.Unmarshal(raw, &list) != nil {
			return t, core.Fail("invalid_response", "灵途 AI 任务列表格式无效")
		}
		found := false
		for _, key := range []string{"list", "records", "items"} {
			if value, ok := list[key]; ok {
				if json.Unmarshal(value, &rows) != nil {
					return t, core.Fail("invalid_response", "灵途 AI 任务列表格式无效")
				}
				found = true
				break
			}
		}
		if !found {
			return t, core.Fail("invalid_response", "灵途 AI 响应缺少任务列表")
		}
	}
	wanted := map[string]bool{}
	for _, id := range r.TaskIDs {
		wanted[id] = true
	}
	seen := map[string]bool{}
	all := true
	for _, row := range rows {
		id := opaque(row.ID)
		if id == "" {
			return t, core.Fail("invalid_response", "任务缺少 taskId")
		}
		if len(wanted) > 0 && !wanted[id] {
			continue
		}
		if sid := opaque(row.ScheduleID); sid != "" && sid != r.ID && r.Query != "task" {
			return t, core.Fail("invalid_response", "任务不属于当前 schedule")
		}
		if seen[id] {
			return t, core.Fail("invalid_response", "任务列表包含重复 ID")
		}
		seen[id] = true
		if row.Type != Kind(r.Capability) {
			return t, core.Fail("invalid_response", "返回的媒体类型与任务引用不符")
		}
		st := status(row.Status)
		item := tasks.Item{ID: id, Status: st, RawStatus: row.Status}
		if st == "succeeded" {
			urls := []string{row.Custom.VideoURL, row.Result.URL, row.ResultURL}
			kind := "video"
			if r.Capability == "content-image" {
				kind = "image"
				urls = []string{row.Result.URL, row.Result.ResultURL, row.ResultURL, row.Custom.CoverURL, row.Custom.VideoURL, row.Result.VideoURL, row.Result.ThumbnailURL}
			}
			for _, u := range urls {
				if u != "" {
					if !mediaURL(u) {
						return t, core.Fail("invalid_response", "结果地址无效")
					}
					item.Artifacts = []tasks.Artifact{{URL: u, Kind: kind, TaskID: id}}
					break
				}
			}
			if len(item.Artifacts) == 0 {
				st = "unknown"
				item.Status = st
			}
		}
		t.Items = append(t.Items, item)
		t.Artifacts = append(t.Artifacts, item.Artifacts...)
		if st != "succeeded" {
			all = false
		}
	}
	expected := r.Count
	if len(wanted) > expected {
		expected = len(wanted)
	}
	if expected < 1 {
		expected = 1
	}
	if len(t.Items) < expected {
		all = false
	}
	if all {
		t.Status = "succeeded"
	} else if len(t.Items) > 0 {
		t.Status = "running"
	}
	for _, item := range t.Items {
		if item.Status == "failed" || item.Status == "cancelled" || item.Status == "expired" {
			t.Status = item.Status
			break
		}
		if item.Status == "unknown" {
			t.Status = "unknown"
		}
	}
	return t, nil
}
func mediaURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Fragment == ""
}
func positiveID(s string) bool { n, e := strconv.ParseInt(s, 10, 64); return e == nil && n > 0 }
func (c *Client) references(ctx context.Context, p map[string]any) error {
	for _, spec := range []struct {
		key, target string
		ids         bool
	}{{"reference_images", "inputReferences", false}, {"reference_videos", "videoFileIds", true}, {"reference_audio", "audioFileIds", true}} {
		value, ok := p[spec.key]
		if !ok {
			continue
		}
		delete(p, spec.key)
		if _, exists := p[spec.target]; exists {
			return core.Invalid("不能同时提供本地参考参数和 %s", spec.target)
		}
		values, ok := value.([]string)
		if !ok {
			return core.Invalid("参考素材必须为字符串列表")
		}
		out := []any{}
		for _, v := range values {
			if spec.ids && positiveID(v) {
				n, _ := strconv.ParseInt(v, 10, 64)
				out = append(out, n)
				continue
			}
			if !spec.ids && mediaURL(v) {
				out = append(out, v)
				continue
			}
			f, err := c.Upload(ctx, v)
			if err != nil {
				return err
			}
			if spec.ids {
				out = append(out, f.ID)
			} else {
				out = append(out, f.URL)
			}
		}
		p[spec.target] = out
	}
	return nil
}

var _ tasks.Generator = (*Client)(nil)
