package tasks

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type Reference struct {
	Organization string   `json:"organization,omitempty"`
	Environment  string   `json:"environment"`
	System       string   `json:"system"`
	Capability   string   `json:"capability"`
	Origin       string   `json:"origin"`
	ID           string   `json:"id"`
	TaskIDs      []string `json:"task_ids,omitempty"`
	Count        int      `json:"count,omitempty"`
	Query        string   `json:"query,omitempty"`
}

func (r Reference) Encode() string {
	b, _ := json.Marshal(r)
	return "lt1_" + base64.RawURLEncoding.EncodeToString(b)
}
func Decode(s string) (Reference, error) {
	var r Reference
	if len(s) < 5 || len(s) > 16384 || s[:4] != "lt1_" {
		return r, core.Invalid("请提供提交结果中的 ref（lt1_ 开头）")
	}
	b, err := base64.RawURLEncoding.DecodeString(s[4:])
	if err != nil || json.Unmarshal(b, &r) != nil || r.ID == "" || r.System == "" || r.Environment == "" || r.Origin == "" || r.Capability == "" || r.Count < 0 || r.Count > 100 || (r.Query != "" && r.Query != "task") {
		return r, core.Invalid("任务引用无效")
	}
	if r.System == "idea" {
		return r, core.Invalid("旧 idea 任务引用不再支持")
	}
	return r, nil
}

type Artifact struct {
	URL    string `json:"url"`
	Kind   string `json:"kind"`
	TaskID string `json:"task_id,omitempty"`
}
type Item struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	RawStatus string     `json:"raw_status"`
	Artifacts []Artifact `json:"artifacts,omitempty"`
}
type Task struct {
	Ref        string     `json:"ref"`
	ID         string     `json:"id"`
	System     string     `json:"system"`
	Capability string     `json:"capability"`
	Status     string     `json:"status"`
	Items      []Item     `json:"items,omitempty"`
	Artifacts  []Artifact `json:"artifacts,omitempty"`
}
type Generator interface {
	Submit(context.Context, string, Generation) (Task, error)
	Get(context.Context, Reference) (Task, error)
}
type Generation struct {
	Prompt    string
	Model     string
	Params    map[string]any
	Count     int
	RequestID string
}

func Wait(ctx context.Context, ref Reference, timeout, interval time.Duration, fetch func(context.Context, Reference) (Task, error), progress func(Task)) (Task, error) {
	if timeout <= 0 || interval <= 0 {
		return Task{}, core.Invalid("等待时长和轮询间隔必须大于 0")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	last := Task{Ref: ref.Encode(), ID: ref.ID, System: ref.System, Capability: ref.Capability, Status: "unknown"}
	for {
		deadline, _ := ctx.Deadline()
		if ctx.Err() != nil || !time.Now().Before(deadline) {
			kind := "timeout"
			if ctx.Err() == context.Canceled {
				kind = "interrupted"
			}
			return last, &core.Error{Type: kind, Message: "本地等待已结束，服务端任务状态未改变", Task: last, Hint: "使用同一 ref 继续查询或等待"}
		}
		task, err := fetch(ctx, ref)
		if ctx.Err() != nil || !time.Now().Before(deadline) {
			kind := "timeout"
			if ctx.Err() == context.Canceled {
				kind = "interrupted"
			}
			return last, &core.Error{Type: kind, Message: "本地等待已结束，服务端任务状态未改变", Task: last, Hint: "使用同一 ref 继续查询或等待"}
		}
		delay := interval
		if err != nil {
			e := core.Classify(err)
			if !(e.Retryable || e.Type == "network") {
				return last, err
			}
			if e.RetryAfter > 0 {
				deadline, _ := ctx.Deadline()
				remaining := time.Until(deadline)
				if float64(e.RetryAfter) > remaining.Seconds() {
					delay = remaining
				} else if d := time.Duration(e.RetryAfter) * time.Second; d > delay {
					delay = d
				}
			}
		} else {
			last = task
			if progress != nil {
				progress(task)
			}
			switch task.Status {
			case "succeeded":
				return task, nil
			case "failed", "cancelled", "expired":
				return task, &core.Error{Type: "task_failed", Service: ref.System, Message: "生成任务未成功完成", Task: task}
			case "queued", "running":
			default:
				return task, &core.Error{Type: "invalid_response", Service: ref.System, Message: "服务返回未知任务状态，已停止等待", Task: task}
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			kind := "timeout"
			if ctx.Err() == context.Canceled {
				kind = "interrupted"
			}
			return last, &core.Error{Type: kind, Message: "本地等待已结束，服务端任务状态未改变", Task: last, Hint: "使用同一 ref 继续查询或等待"}
		case <-timer.C:
		}
		if interval < 30*time.Second {
			interval *= 2
			if interval > 30*time.Second {
				interval = 30 * time.Second
			}
		}
	}
}
