// Package audio implements only the public Audio HTTP contract.
package audio

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

const MaxFile = 50 << 20

const (
	DefaultModel    = "default"
	Doubao15        = "doubao-audio-1.5"
	Qwen17          = "qwen-audio-1.7"
	TextLimit       = 2960
	MaxRequestBytes = 64 << 10
)

type Client struct{ API *core.Client }
type Input struct {
	Model      string `json:"model,omitempty"`
	Text       string `json:"text"`
	Voice      string `json:"voice"`
	SpeechRate int    `json:"speech_rate"`
}
type Sentence struct {
	Start float64 `json:"start_time"`
	End   float64 `json:"end_time"`
	Text  string  `json:"text"`
}
type Subtitle struct {
	Text      string     `json:"text,omitempty"`
	Sentences []Sentence `json:"sentences,omitempty"`
}
type Job struct {
	ID            string    `json:"id"`
	State         string    `json:"state"`
	BillingState  string    `json:"billingState"`
	URL           string    `json:"url,omitempty"`
	Subtitle      *Subtitle `json:"subtitle,omitempty"`
	Error         string    `json:"error,omitempty"`
	ErrorCode     string    `json:"errorCode,omitempty"`
	ChargedAmount string    `json:"chargedAmount,omitempty"` // Already in public credits.
}

func (j Job) Ready() bool { return j.State == "succeeded" && j.BillingState == "settled" }

// Pending is deliberately an allowlist; new states must not cause endless polling.
func (j Job) Pending() bool {
	if j.State == "needs_review" || j.BillingState == "needs_review" || j.BillingState == "cancelled" {
		return false
	}
	switch j.BillingState {
	case "none", "holding", "held", "capturing", "settled", "cancelling", "cancelled":
	default:
		return false
	}
	switch j.State {
	case "queued", "running", "generated", "stored", "succeeded":
		return !j.Ready()
	}
	return false
}
func Validate(in Input) error {
	text := strings.TrimSpace(in.Text)
	n, limit, unit := utf8.RuneCountInString(text), TextLimit, "Unicode 码点"
	switch in.Model {
	case "", DefaultModel: // Older saved operations omit model. Preserve their request body.
	case Doubao15:
		limit = 9960
	case Qwen17:
		if in.SpeechRate != 0 {
			return core.Invalid("千问配音 1.7 仅支持 --speech-rate 0")
		}
		n, limit, unit = 0, 600, "UTF-16 单元"
		for _, r := range text {
			n += utf16.RuneLen(r)
		}
	default:
		return core.Invalid("--model 仅支持 %s、%s、%s", DefaultModel, Doubao15, Qwen17)
	}
	if !utf8.ValidString(in.Text) || n < 1 || n > limit {
		return core.Invalid("文案须为 1～%d 个%s，长文请先分段", limit, unit)
	}
	if in.Voice == "" || !utf8.ValidString(in.Voice) || utf8.RuneCountInString(in.Voice) > 100 || in.SpeechRate < -50 || in.SpeechRate > 100 {
		return core.Invalid("须指定真实音色标识，语速为-50～100的整数")
	}
	b, _ := json.Marshal(in)
	if len(b) > MaxRequestBytes {
		return core.Invalid("请求超过64 KiB")
	}
	return nil
}
func (c Client) Voices(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	e := c.API.JSON(ctx, "GET", "/api/audio/voices", nil, &out)
	return out, e
}

type Estimate struct {
	Organization string  `json:"organizationId"`
	Maximum      float64 `json:"maximum"`
	Expected     float64 `json:"expected"`
	Available    string  `json:"available"`
}

func (c Client) Preview(ctx context.Context, in Input) (Estimate, error) {
	var out Estimate
	if e := c.API.JSON(ctx, "POST", "/api/audio/tts/estimate", in, &out); e != nil {
		return out, e
	}
	available, e := strconv.ParseFloat(out.Available, 64)
	if e != nil || math.IsNaN(available) || math.IsInf(available, 0) || out.Organization == "" || c.API.Organization != "" && out.Organization != c.API.Organization || out.Expected <= 0 || out.Maximum < out.Expected {
		return out, core.Fail("invalid_response", "无法核对配音工作区或预估费用")
	}
	if available < out.Maximum {
		return out, core.Fail("insufficient_balance", "当前工作区可用算力不足")
	}
	return out, nil
}
func (c Client) Speak(ctx context.Context, in Input, key string, maximum ...float64) (string, error) {
	if e := Validate(in); e != nil {
		return "", e
	}
	var out struct {
		ID string `json:"jobId"`
	}
	headers := map[string]string{"Idempotency-Key": key}
	if len(maximum) > 0 {
		headers["X-Audio-Max-Units"] = strconv.FormatInt(int64(math.Round(maximum[0]*10)), 10)
	}
	if e := c.API.JSONHeaders(ctx, "POST", "/api/audio/tts/jobs", in, &out, headers); e != nil {
		return "", e
	}
	if out.ID == "" {
		return "", core.Fail("outcome_unknown", "配音响应缺少jobId；请保留原操作恢复")
	}
	return out.ID, nil
}
func (c Client) Transcribe(ctx context.Context, name string, data []byte, key string) (string, error) {
	var out Job
	if e := c.API.MultipartAudio(ctx, "/api/audio/recognition/jobs", name, data, key, &out); e != nil {
		return "", e
	}
	if out.ID == "" {
		return "", core.Fail("outcome_unknown", "转写响应缺少id；请保留原操作恢复")
	}
	return out.ID, nil
}
func Route(kind string) (string, error) {
	switch kind {
	case "speak":
		return "/api/audio/tts/jobs", nil
	case "transcribe":
		return "/api/audio/recognition/jobs", nil
	}
	return "", core.Invalid("kind须为speak或transcribe")
}
func (c Client) Get(ctx context.Context, kind, id string) (Job, error) {
	var out Job
	path, e := Route(kind)
	if e != nil {
		return out, e
	}
	if id == "" {
		return out, core.Invalid("缺少任务ID")
	}
	e = c.API.JSON(ctx, "GET", path+"/"+url.PathEscape(id), nil, &out)
	if e == nil && (out.ID != id || out.State == "" || out.BillingState == "") {
		e = core.Fail("invalid_response", "Audio任务响应缺少或不匹配状态/ID")
	}
	if !out.Ready() {
		out.ChargedAmount = ""
		out.URL = ""
		out.Subtitle = nil
	}
	return out, e
}
func (c Client) History(ctx context.Context, kind string, offset int) (json.RawMessage, error) {
	path, e := Route(kind)
	if e != nil {
		return nil, e
	}
	if offset < 0 || offset > 100000 {
		return nil, core.Invalid("offset须为0～100000")
	}
	if kind == "speak" {
		path = "/api/audio/tts/records"
	}
	path += "?offset=" + strconv.Itoa(offset)
	var out map[string]json.RawMessage
	e = c.API.JSON(ctx, "GET", path, nil, &out)
	if e != nil {
		return nil, e
	}
	field := "records"
	if kind == "transcribe" {
		field = "jobs"
	}
	var records []map[string]json.RawMessage
	if json.Unmarshal(out[field], &records) != nil {
		return nil, core.Fail("invalid_response", "历史列表格式无效")
	}
	for _, record := range records {
		var state, billing string
		_ = json.Unmarshal(record["state"], &state)
		_ = json.Unmarshal(record["billingState"], &billing)
		if state != "succeeded" || billing != "settled" {
			delete(record, "subtitle")
			delete(record, "audio_url")
			delete(record, "url")
			delete(record, "chargedAmount")
		}
	}
	// The server mirrors the same page in records and jobs. Return only the filtered list.
	delete(out, "records")
	delete(out, "jobs")
	out[field], _ = json.Marshal(records)
	b, e := json.Marshal(out)
	return b, e
}
