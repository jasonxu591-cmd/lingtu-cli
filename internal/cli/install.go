package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/maintenance"
	"github.com/spf13/cobra"
)

func (a *App) installCommand() *cobra.Command {
	var directory, agent, skills string
	var addPath bool
	command := &cobra.Command{Use: "install", Args: argsN(0), Short: "安装当前下载的 CLI，可同步 Skill；无需 Python、Node 或外部 OpenSSL", RunE: func(cmd *cobra.Command, args []string) error {
		if !validLifecycleAgent(agent) {
			return core.Invalid("agent 仅支持 codex/workbuddy/claude/none")
		}
		expand := func(path string) (string, error) {
			if path == "~" || strings.HasPrefix(path, "~/") {
				home, err := os.UserHomeDir()
				if err != nil {
					return "", err
				}
				return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/")), nil
			}
			return path, nil
		}
		var err error
		directory, err = expand(directory)
		if err != nil {
			return core.Fail("config", err.Error())
		}
		skills, err = expand(skills)
		if err != nil {
			return core.Fail("config", err.Error())
		}
		parent, err := maintenance.SkillParent(agent, skills)
		if err != nil {
			return core.Fail("config", err.Error())
		}
		current, err := os.Executable()
		if err != nil {
			return core.Fail("config", err.Error())
		}
		result, err := maintenance.Install(cmd.Context(), current, directory, parent)
		if err != nil {
			return lifecycleFailure(err)
		}
		if addPath {
			profile, e := maintenance.AddPath(filepath.Dir(result["cli"].(string)))
			if e != nil {
				return core.Fail("config", fmt.Sprintf("CLI 已安装到 %s，但 PATH 配置失败：%v", result["cli"], e))
			}
			result["path_configuration"] = profile
			result["new_terminal_required"] = true
		}
		if !a.JSON {
			message := fmt.Sprintf("CLI 已安装：%s\n", result["cli"])
			if addPath {
				message += "PATH 已配置；请在新终端中使用。\n"
			}
			if !addPath && result["in_path"] == false {
				message += "当前请使用上述绝对路径；需要配置 PATH 时可加 --add-path。\n"
			}
			a.TextResult = &message
		}
		return a.result(result)
	}}
	command.Flags().StringVar(&directory, "directory", "", "安装目录；默认用户私有 bin")
	command.Flags().StringVar(&agent, "agent", "none", "同步宿主已安装的 Skill：codex/workbuddy/claude；新增技能用 skills install")
	command.Flags().StringVar(&skills, "skills-directory", "", "自定义 Skills 根目录")
	command.Flags().BoolVar(&addPath, "add-path", false, "将安装目录加入当前用户 PATH；需新开终端")
	return command
}
