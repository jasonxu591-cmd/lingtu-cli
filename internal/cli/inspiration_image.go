package cli

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
)

// applyImageResolution fills the local image request before preview or submission.
// Only an explicit CLI flag opts into another resolution; JSON cannot opt in.
// The server validates the exact catalogue combination; we never upgrade it.
func applyImageResolution(input map[string]any, override string, explicit bool) error {
	if explicit {
		if override == "" || strings.TrimSpace(override) != override {
			return core.Invalid("--resolution 须为模型目录中的非空分辨率，例如 1K")
		}
		input["resolution"] = override
		return nil
	}
	value, exists := input["resolution"]
	if !exists {
		input["resolution"] = "1K"
		return nil
	}
	resolution, ok := value.(string)
	if !ok || resolution == "" || strings.TrimSpace(resolution) != resolution {
		return core.Invalid("请求 resolution 须为模型目录中的非空字符串；省略时默认 1K")
	}
	input["resolution"] = "1K"
	return nil
}

var imageKResolution = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[kK]$`)

// Resolve only the suffix spelling. The preview remains authoritative for unsupported specs.
func resolveImageResolutions(ctx context.Context, c *create.Client, inputs ...map[string]any) error {
	var catalog struct {
		Items []struct {
			Model string
			Specs []struct{ Size, Resolution, Quality string } `json:"priced_combinations"`
		}
	}
	for _, input := range inputs {
		model, _ := input["model"].(string)
		size, _ := input["size"].(string)
		quality, _ := input["quality"].(string)
		resolution, _ := input["resolution"].(string)
		if model == "" || size == "" || !imageKResolution.MatchString(resolution) {
			continue
		}
		if catalog.Items == nil {
			raw, err := c.CreationModels(ctx, "")
			if err != nil {
				return err
			}
			if json.Unmarshal(raw, &catalog) != nil || catalog.Items == nil {
				return core.Fail("invalid_response", "图片模型目录响应无效，请刷新后重试")
			}
		}
		for _, item := range catalog.Items {
			if item.Model != model {
				continue
			}
			for _, spec := range item.Specs {
				if spec.Size == size && spec.Quality == quality && strings.EqualFold(spec.Resolution, resolution) && imageKResolution.MatchString(spec.Resolution) {
					input["resolution"] = spec.Resolution
					if spec.Resolution == resolution {
						break
					}
				}
			}
			break
		}
	}
	return nil
}
