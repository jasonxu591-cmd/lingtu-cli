package create

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

// VideoModels returns the server catalogue; model-specific limits remain authoritative there.
func (c *Client) VideoModels(ctx context.Context, tier, basis string) (json.RawMessage, error) {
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
	if basis == "" {
		return out, nil
	}
	return filterVideoPrices(out, catalog.Videos, basis)
}

// Keep unknown metadata and exact numeric values intact while narrowing each model.
func filterVideoPrices(out json.RawMessage, videos []json.RawMessage, basis string) (json.RawMessage, error) {
	type object = map[string]json.RawMessage
	var catalog object
	if err := json.Unmarshal(out, &catalog); err != nil {
		return nil, err
	}
	matches := make([]object, 0, len(videos))
	for _, raw := range videos {
		var model object
		var prices []json.RawMessage
		if json.Unmarshal(raw, &model) != nil || json.Unmarshal(model["prices"], &prices) != nil || prices == nil {
			return nil, core.Fail("invalid_response", "视频模型价格目录无效")
		}
		kept := prices[:0]
		sizes := []string{}
		for _, price := range prices {
			var rate struct {
				Basis      string `json:"billingBasis"`
				Resolution string `json:"resolution"`
				Second     string `json:"pricePerSecond"`
				Video      string `json:"pricePerVideo"`
			}
			if json.Unmarshal(price, &rate) != nil {
				return nil, core.Fail("invalid_response", "视频规格价格无效")
			}
			// Earlier catalogues omit billingBasis on per-second prices.
			if rate.Basis == "" {
				switch {
				case rate.Second != "" && rate.Video == "":
					rate.Basis = "per_second"
				case rate.Video != "" && rate.Second == "":
					rate.Basis = "per_video"
				}
			}
			if rate.Basis != basis {
				continue
			}
			kept = append(kept, price)
			if rate.Resolution != "" && !slices.Contains(sizes, rate.Resolution) {
				sizes = append(sizes, rate.Resolution)
			}
		}
		if len(kept) == 0 {
			continue
		}
		model["prices"], _ = json.Marshal(kept)
		if _, ok := model["resolutions"]; ok {
			model["resolutions"], _ = json.Marshal(sizes)
		}
		matches = append(matches, model)
	}
	catalog["videos"], _ = json.Marshal(matches)
	return json.Marshal(catalog)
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
	allowed := map[string]bool{"model": true, "prompt": true, "resolution": true, "ratio": true, "duration": true, "audio": true, "mediaIds": true, "referenceVideoFileIds": true, "referenceAudioFileIds": true, "referenceImages": true, "routingTier": true, "useModelAudio": true}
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
	tier, routed := input["routingTier"]
	model := input["model"].(string)
	if routed {
		if tier != "cost" && tier != "balanced" && tier != "performance" {
			return core.Invalid("routingTier 须为 cost、balanced 或 performance")
		}
		if duration <= 0 {
			return core.Invalid("选模时 duration 须为固定正整数秒")
		}
	}
	automatic := routed && model == "smart-"+tier.(string)
	if strings.HasPrefix(model, "smart-") && !automatic {
		return core.Invalid("Auto 模型须与 routingTier 匹配")
	}
	if v, ok := input["useModelAudio"]; ok && (v != true || !automatic || input["audio"] != true) {
		return core.Invalid("仅 Auto 且 audio=true 时可传 useModelAudio=true，其他情况省略该字段")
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

const routingPath = "/api/agent/creation/video-routing/"

// VideoRouting lists public models without a tier, or matching options for one tier.
func (c *Client) VideoRouting(ctx context.Context, tier string) (json.RawMessage, error) {
	path := routingPath + "models"
	switch tier {
	case "":
	case "cost", "balanced", "performance":
		path = routingPath + "options?tier=" + tier
	default:
		return nil, core.Invalid("--tier 须为 cost、balanced 或 performance")
	}
	var out json.RawMessage
	if err := c.HTTP.JSON(ctx, "GET", path, nil, &out); err != nil {
		return nil, err
	}
	var catalog struct {
		Items []json.RawMessage `json:"items"`
	}
	if json.Unmarshal(out, &catalog) != nil || catalog.Items == nil {
		return nil, core.Fail("invalid_response", "视频选模目录无效")
	}
	return out, nil
}

type RoutingQuote struct {
	Selected     string `json:"selected"`
	PriceCredits string `json:"priceCredits"`
}

func (c *Client) PreviewRouting(ctx context.Context, id string, input map[string]any) (RoutingQuote, error) {
	var quote RoutingQuote
	body := map[string]any{"kind": "video", "requestId": id, "maxCredits": "0", "input": input}
	if err := c.HTTP.JSON(ctx, "POST", routingPath+"preview", body, &quote); err != nil {
		return RoutingQuote{}, err
	}
	if strings.TrimSpace(quote.Selected) == "" || !ValidBudget(quote.PriceCredits) {
		return RoutingQuote{}, core.Fail("invalid_response", "视频选模预估无效")
	}
	return quote, nil
}
