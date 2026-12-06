package cli

import (
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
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
