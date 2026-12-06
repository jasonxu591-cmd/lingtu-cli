package cli

import (
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"os/exec"
	"runtime"
)

func publishPython() (string, []string, error) {
	candidates := [][]string{{"python3"}}
	if runtime.GOOS == "windows" {
		candidates = [][]string{{"py", "-3"}, {"python3"}, {"python"}}
	}
	for _, candidate := range candidates {
		path, err := exec.LookPath(candidate[0])
		if err != nil {
			continue
		}
		args := append(append([]string{}, candidate[1:]...), "-c", "import sys; sys.exit(0 if sys.version_info >= (3, 9) else 1)")
		if exec.Command(path, args...).Run() == nil {
			return path, candidate[1:], nil
		}
	}
	return "", nil, core.Fail("config", "发布工作流需要 Python 3.9+（含 sqlite3）")
}
