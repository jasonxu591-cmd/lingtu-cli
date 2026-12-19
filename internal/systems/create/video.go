package create

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

// VideoModels returns the server catalogue; model-specific limits remain authoritative there.
func (c *Client) VideoModels(ctx context.Context, tier string) (json.RawMessage, error) {
	var out json.RawMessage
	if err := c.HTTP.JSON(ctx, "GET", modelCatalogPath("video-models", tier), nil, &out); err != nil {
		return nil, err
	}
	var catalog struct {
		Videos []json.RawMessage `json:"videos"`
	}
	if json.Unmarshal(out, &catalog) != nil || catalog.Videos == nil {
		return nil, core.Fail("invalid_response", "视频模型目录无效")
	}
	return out, nil
}

type VideoMedia struct {
	ID              string  `json:"id"`
	DurationSeconds float64 `json:"durationSeconds"`
}

func (c *Client) UploadVideoMedia(ctx context.Context, kind, name string, data []byte) (VideoMedia, error) {
	var out VideoMedia
	limit := 100 << 20
	if kind == "audio" {
		limit = 15 << 20
	} else if kind != "video" {
		return out, core.Invalid("kind 须为 video 或 audio")
	}
	if len(data) == 0 || len(data) > limit {
		return out, core.Invalid("参考素材为空或超过上传大小限制")
	}
	if err := c.HTTP.MultipartMedia(ctx, "/api/agent/creation/video-media?kind="+kind, name, data, limit, &out); err != nil {
		return out, err
	}
	if !ValidCreationID(out.ID) || out.DurationSeconds <= 0 || out.DurationSeconds > 15 {
		return out, core.Fail("outcome_unknown", "上传返回的素材信息无效；不会自动重传")
	}
	return out, nil
}

// ValidateVideoInput checks the public wire schema without inventing model capabilities.
func ValidateVideoInput(input map[string]any) error {
	allowed := map[string]bool{"model": true, "prompt": true, "resolution": true, "ratio": true, "duration": true, "audio": true, "mediaIds": true, "referenceVideoFileIds": true, "referenceAudioFileIds": true, "referenceImages": true}
	for key := range input {
		if !allowed[key] {
			return core.Invalid("未支持的视频 input 字段：%s", key)
		}
	}
	for _, key := range []string{"model", "prompt", "resolution", "ratio"} {
		value, ok := input[key].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return core.Invalid("视频 input 缺少有效 %s", key)
		}
	}
	duration, ok := input["duration"].(float64)
	if !ok || (duration != -1 && (duration <= 0 || duration != math.Trunc(duration) || duration > 9007199254740991)) {
		return core.Invalid("duration 须为正整数秒或目录支持的 -1")
	}
	if _, ok := input["audio"].(bool); !ok {
		return core.Invalid("audio 须为布尔值")
	}
	if v, exists := input["referenceImages"]; exists {
		if _, ok := v.(bool); !ok {
			return core.Invalid("referenceImages 须为布尔值")
		}
	}
	for _, key := range []string{"mediaIds", "referenceVideoFileIds", "referenceAudioFileIds"} {
		value, exists := input[key]
		if !exists {
			continue
		}
		items, ok := value.([]any)
		limit := 3
		if key == "mediaIds" {
			limit = 8
		}
		if !ok || len(items) > limit {
			return core.Invalid("%s 数量或类型无效", key)
		}
		for _, item := range items {
			id, ok := item.(string)
			if !ok || strings.TrimSpace(id) == "" || len(id) > 191 || (key != "mediaIds" && !ValidCreationID(id)) {
				return core.Invalid("%s 含无效素材 ID", key)
			}
		}
		if key == "mediaIds" && input["referenceImages"] != true && len(items) > 2 {
			return core.Invalid("首尾帧模式最多两张图片；参考图模式须设置 referenceImages=true")
		}
	}
	return nil
}
