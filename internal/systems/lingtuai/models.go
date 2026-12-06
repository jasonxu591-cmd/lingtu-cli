package lingtuai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
)

type Model struct {
	Seconds        []int    `json:"seconds,omitempty"`
	DefaultSeconds int      `json:"default_seconds,omitempty"`
	Resolutions    []string `json:"resolutions,omitempty"`
}

var VideoModels = map[string]Model{
	"wan3.0-video":      {nil, 15, []string{"480", "720"}},
	"gemini-omni-video": {[]int{6, 8, 10}, 10, []string{"720", "1080"}},
	"veo3.1-extend":     {[]int{8}, 8, []string{"720"}}, "veo3.1-lite-extend": {[]int{8}, 8, []string{"720"}},
	"grok-imagine-1.5": {[]int{6, 10, 15, 20, 25, 30}, 15, []string{"720"}},
	"seedance2.0":      {[]int{4, 8, 10, 12, 15}, 10, []string{"480", "720"}}, "seedance2.0-mini": {[]int{4, 8, 10, 12, 15}, 10, []string{"480", "720"}}, "seedance2.0-fast": {[]int{4, 8, 10, 12, 15}, 10, []string{"480", "720"}},
}
var ImageModels = []string{"gpt-image-2.5-ext-flare", "gpt-image-2", "nano-banana-2", "nano-banana-2-2k", "nano-banana-2-4k", "seedream5.0-lite"}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if s == x {
			return true
		}
	}
	return false
}
func validModel(kind, model string) bool {
	if kind == "image" {
		return contains(ImageModels, model)
	}
	_, ok := VideoModels[model]
	return kind == "video" && ok
}
func DefaultModel(env, kind string) (string, error) {
	p, e := preferencesPath(env)
	if e != nil {
		return "", e
	}
	prefs := map[string]string{}
	b, e := os.ReadFile(p)
	if e != nil && !os.IsNotExist(e) {
		return "", core.Fail("config", "无法读取模型偏好")
	}
	if e == nil && json.Unmarshal(b, &prefs) != nil {
		return "", core.Fail("config", "模型偏好文件损坏")
	}
	for k, v := range prefs {
		if !validModel(k, v) {
			return "", core.Fail("config", "模型偏好包含未知模型")
		}
	}
	if m := prefs[kind]; m != "" {
		return m, nil
	}
	if kind == "image" {
		return "gpt-image-2.5-ext-flare", nil
	}
	if kind == "video" {
		return "wan3.0-video", nil
	}
	return "", core.Invalid("kind 必须为 image 或 video")
}
func preferencesPath(env string) (string, error) {
	d, e := config.Dir()
	if e != nil {
		return "", e
	}
	if !config.Name.MatchString(env) {
		return "", core.Invalid("环境名无效")
	}
	return filepath.Join(d, "content-create-"+env+".json"), nil
}
func SaveModel(env, kind, model string) error {
	if kind != "image" && kind != "video" {
		return core.Invalid("kind 必须为 image 或 video")
	}
	if model != "" && !validModel(kind, model) {
		return core.Invalid("不支持此模型")
	}
	p, e := preferencesPath(env)
	if e != nil {
		return e
	}
	prefs := map[string]string{}
	b, e := os.ReadFile(p)
	if e != nil && !os.IsNotExist(e) {
		return core.Fail("config", "无法读取模型偏好")
	}
	if e == nil && json.Unmarshal(b, &prefs) != nil {
		return core.Fail("config", "模型偏好文件损坏")
	}
	if model == "" {
		delete(prefs, kind)
	} else {
		prefs[kind] = model
	}
	b, _ = json.MarshalIndent(prefs, "", "  ")
	if os.MkdirAll(filepath.Dir(p), 0700) != nil {
		return core.Fail("config", "无法创建偏好目录")
	}
	return config.Atomic(p, append(b, '\n'), 0600)
}
func Defaults(cap string, g *tasks.Generation) {
	if g.Params == nil {
		g.Params = map[string]any{}
	}
	if cap == "content-image" {
		if strings.HasPrefix(g.Model, "gpt-image-2.5-ext-") {
			if _, ok := g.Params["size"]; !ok {
				g.Params["size"] = "1920x1080"
			}
		}
		if _, ok := g.Params["aspectRatio"]; !ok {
			g.Params["aspectRatio"] = "9:16"
		}
	} else {
		if _, ok := g.Params["size"]; !ok {
			g.Params["size"] = "480x854"
		}
		if _, ok := g.Params["seconds"]; !ok {
			g.Params["seconds"] = VideoModels[g.Model].DefaultSeconds
		}
	}
}
func Validate(cap string, g tasks.Generation) error {
	kind := "video"
	if cap == "content-image" {
		kind = "image"
	}
	if Kind(cap) == "" || !validModel(kind, g.Model) {
		return core.Invalid("不支持此能力或模型")
	}
	if strings.TrimSpace(g.Prompt) == "" || g.Count < 1 || g.Count > 100 {
		return core.Invalid("提示词或生成数量无效")
	}
	allowed := map[string]bool{"inputReference": true, "inputReferences": true, "reference_images": true}
	if kind == "image" {
		allowed["aspectRatio"] = true
		allowed["size"] = true
	} else {
		for _, k := range []string{"size", "seconds", "watermark", "videoFileIds", "audioFileIds", "reference_videos", "reference_audio"} {
			allowed[k] = true
		}
	}
	for k := range g.Params {
		if !allowed[k] {
			return core.Invalid("不支持的生成参数：%s", k)
		}
	}
	if v, ok := g.Params["inputReference"]; ok {
		u, yes := v.(string)
		if !yes || !mediaURL(u) {
			return core.Invalid("参考图片必须为 HTTPS URL")
		}
	}
	if v, ok := g.Params["inputReferences"]; ok {
		b, _ := json.Marshal(v)
		var urls []string
		if json.Unmarshal(b, &urls) != nil || len(urls) == 0 {
			return core.Invalid("inputReferences 必须为非空 URL 列表")
		}
		for _, u := range urls {
			if !mediaURL(u) {
				return core.Invalid("参考图片必须为 HTTPS URL")
			}
		}
	}
	if kind == "image" {
		if v, ok := g.Params["size"]; ok {
			size, yes := v.(string)
			if !yes || !strings.HasPrefix(g.Model, "gpt-image-2.5-ext-") || !contains([]string{"1920x1080", "2560x1440", "3840x2160"}, size) {
				return core.Invalid("此图片模型不支持指定 size")
			}
		}
		ratio, _ := g.Params["aspectRatio"].(string)
		if !contains([]string{"1:1", "2:3", "3:2", "3:4", "4:3", "4:5", "5:4", "9:16", "16:9", "21:9"}, ratio) {
			return core.Invalid("图片比例无效")
		}
		return nil
	}
	size, _ := g.Params["size"].(string)
	resolution := map[string]string{"480x854": "480", "854x480": "480", "720x1280": "720", "1280x720": "720", "1080x1920": "1080", "1920x1080": "1080"}[size]
	if resolution == "" || !contains(VideoModels[g.Model].Resolutions, resolution) {
		return core.Invalid("此模型不支持指定 size；请显式选择兼容尺寸，不自动提高分辨率")
	}
	raw, e := json.Marshal(g.Params["seconds"])
	var seconds int
	if e != nil || json.Unmarshal(raw, &seconds) != nil {
		return core.Invalid("seconds 必须为整数")
	}
	valid := false
	if g.Model == "wan3.0-video" {
		valid = seconds == -1 || (seconds >= 1 && seconds <= 30)
	} else {
		for _, n := range VideoModels[g.Model].Seconds {
			if n == seconds {
				valid = true
			}
		}
	}
	if !valid {
		return core.Invalid("此模型不支持指定时长")
	}
	if v, ok := g.Params["watermark"]; ok {
		if _, ok := v.(bool); !ok {
			return core.Invalid("watermark 必须为布尔值")
		}
	}
	for _, k := range []string{"videoFileIds", "audioFileIds"} {
		if v, ok := g.Params[k]; ok {
			if g.Model != "wan3.0-video" {
				return core.Invalid("参考视频和音频仅支持 wan3.0-video")
			}
			raw, _ := json.Marshal(v)
			var ids []int64
			if json.Unmarshal(raw, &ids) != nil || len(ids) == 0 {
				return core.Invalid("参考文件 ID 必须为正整数数组")
			}
			for _, id := range ids {
				if id <= 0 {
					return core.Invalid("参考文件 ID 必须为正整数")
				}
			}
		}
	}
	if g.Model != "wan3.0-video" {
		for _, k := range []string{"reference_videos", "reference_audio"} {
			if _, ok := g.Params[k]; ok {
				return core.Invalid("参考视频和音频仅支持 wan3.0-video")
			}
		}
	}
	return nil
}
