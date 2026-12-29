package audio

import (
	"context"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type CloneInput struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	StartMS     int    `json:"start_ms"`
	EndMS       int    `json:"end_ms"`
}

type PrivateVoice struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Nickname    string  `json:"nickname"`
	Source      string  `json:"source"`
	Description string  `json:"description"`
	Duration    float64 `json:"reference_duration"`
}

type VoiceUpload struct {
	ID        string  `json:"id"`
	Duration  float64 `json:"duration"`
	ExpiresAt string  `json:"expires_at"`
}

type VoiceClip struct {
	ID       string  `json:"id"`
	Duration float64 `json:"duration"`
}

var voiceObjectID = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
var privateVoiceName = regexp.MustCompile(`^pv_[A-Za-z0-9_-]{12}$`)

func ValidateClone(in CloneInput) error {
	if !utf8.ValidString(in.Name) || strings.TrimSpace(in.Name) == "" || utf8.RuneCountInString(in.Name) > 30 || !utf8.ValidString(in.Description) || utf8.RuneCountInString(in.Description) > 100 {
		return core.Invalid("音色名称须为1～30个Unicode字符，介绍最多100个字符")
	}
	if in.StartMS < 0 || in.EndMS > 300000 || in.EndMS <= in.StartMS || in.EndMS-in.StartMS < 1000 || in.EndMS-in.StartMS > 30000 {
		return core.Invalid("须明确指定1～30秒片段，起止毫秒范围为0～300000")
	}
	return nil
}
func validVoiceDuration(d float64) bool {
	return !math.IsNaN(d) && !math.IsInf(d, 0) && d >= 1 && d <= 300
}
func (c Client) MyVoices(ctx context.Context) ([]PrivateVoice, error) {
	var out struct {
		Voices []PrivateVoice `json:"voices"`
	}
	if e := c.API.JSON(ctx, "GET", "/api/audio/my-voices", nil, &out); e != nil {
		return nil, e
	}
	if out.Voices == nil {
		return nil, core.Fail("invalid_response", "工作区音色列表缺失")
	}
	for _, v := range out.Voices {
		if !ValidPrivateVoice(v) {
			return nil, core.Fail("invalid_response", "工作区音色信息无效")
		}
	}
	return out.Voices, nil
}
func ValidPrivateVoice(v PrivateVoice) bool {
	return v.ID > 0 && v.Source == "private" && privateVoiceName.MatchString(v.Name)
}
func (c Client) UploadVoice(ctx context.Context, name string, data []byte) (VoiceUpload, error) {
	var out VoiceUpload
	e := c.API.MultipartAudio(ctx, "/api/audio/voice-uploads", name, data, "", &out)
	if e == nil && (!voiceObjectID.MatchString(out.ID) || !validVoiceDuration(out.Duration) || out.ExpiresAt == "") {
		e = core.Fail("outcome_unknown", "上传响应无效；不会自动重复上传")
	}
	return out, e
}
func (c Client) ClipVoice(ctx context.Context, id string, in CloneInput) (VoiceClip, error) {
	var out VoiceClip
	if e := ValidateClone(in); e != nil {
		return out, e
	}
	if !voiceObjectID.MatchString(id) {
		return out, core.Invalid("上传ID无效")
	}
	body := map[string]int{"start_ms": in.StartMS, "end_ms": in.EndMS}
	e := c.API.JSON(ctx, "POST", "/api/audio/voice-uploads/"+id+"/clips", body, &out)
	if e == nil && (!voiceObjectID.MatchString(out.ID) || !validVoiceDuration(out.Duration) || out.Duration > 30) {
		e = core.Fail("outcome_unknown", "裁剪响应无效；不会自动重复裁剪")
	}
	return out, e
}
func (c Client) CreateVoice(ctx context.Context, clip string, in CloneInput, key string) (PrivateVoice, error) {
	var out struct {
		Voice PrivateVoice `json:"voice"`
	}
	if e := ValidateClone(in); e != nil {
		return out.Voice, e
	}
	if !voiceObjectID.MatchString(clip) || key == "" {
		return out.Voice, core.Invalid("片段ID或创建键无效")
	}
	body := struct {
		ClipID      string `json:"clip_id"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
	}{clip, in.Name, in.Description}
	e := c.API.JSONHeaders(ctx, "POST", "/api/audio/my-voices", body, &out, map[string]string{"Idempotency-Key": key})
	if e == nil && !ValidPrivateVoice(out.Voice) {
		e = core.Fail("outcome_unknown", "保存音色响应无效；请使用原操作恢复")
	}
	return out.Voice, e
}
