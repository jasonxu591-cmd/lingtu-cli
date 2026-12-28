package cli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/maintenance"
	"github.com/spf13/cobra"
)

var skillAliases = map[string]string{
	"inspiration":    "lingtu-content-inspiration",
	"create":         "lingtu-content-create",
	"publish":        "lingtu-video-publish",
	"audio":          "lingtu-audio",
	"xhs-remake":     "lingtu-xhs-remake",
	"link2-download": "lingtu-link2-media-download",
}

func (a *App) manageSkillsCommand(remove bool) *cobra.Command {
	var agent, directory string
	var all bool
	verb, short := "install", "按需安装业务 Skill；未选中的技能保持原状"
	if remove {
		verb, short = "remove", "移出所选业务 Skill 并备份，保留 CLI 和配置"
	}
	cmd := &cobra.Command{Use: verb + " [技能...]", Short: short, RunE: func(cmd *cobra.Command, args []string) error {
		if all && len(args) > 0 {
			return core.Invalid("--all 不能与技能名称同时使用")
		}
		if !all && len(args) == 0 {
			return core.Invalid("请指定技能名称，或用 --all 明确选择全部")
		}
		names := []string{}
		if all {
			names = maintenance.SkillNames()
			if remove {
				names = append(names, maintenance.LegacyReferences)
			}
		} else {
			for _, arg := range args {
				name := skillAliases[arg]
				if arg == "product-references" || arg == maintenance.LegacyReferences {
					name = skillAliases["create"]
					if remove {
						name = maintenance.LegacyReferences
					}
				}
				if name == "" {
					for _, known := range maintenance.SkillNames() {
						if arg == known {
							name = known
							break
						}
					}
				}
				if name == "" {
					return core.Invalid("未知业务 Skill: %s", arg)
				}
				names = append(names, name)
			}
		}
		if !validLifecycleAgent(agent) {
			return core.Invalid("agent 仅支持 codex/workbuddy/claude/none")
		}
		if directory == "~" || strings.HasPrefix(directory, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return lifecycleFailure(err)
			}
			directory = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(directory, "~"), "/"))
		}
		parent, err := maintenance.SkillParent(agent, directory)
		if err != nil {
			return lifecycleFailure(err)
		}
		if parent == "" {
			return core.Invalid("请通过 --agent 或 --skills-directory 指定宿主")
		}
		// Serialize skill-only operations with one another.
		if err = os.MkdirAll(parent, 0755); err != nil {
			return lifecycleFailure(err)
		}
		lock, err := maintenance.Lock(parent)
		if err != nil {
			return lifecycleFailure(err)
		}
		defer lock.Close()
		var result map[string]any
		if remove {
			result, err = maintenance.RemoveSkills(parent, names...)
		} else {
			var executable string
			executable, err = os.Executable()
			if err == nil {
				result, err = maintenance.SyncSkills(cmd.Context(), executable, parent, names...)
			}
		}
		if err != nil {
			return lifecycleFailure(err)
		}
		return a.result(result)
	}}
	cmd.Flags().StringVar(&agent, "agent", "none", "宿主：codex/workbuddy/claude")
	cmd.Flags().StringVar(&directory, "skills-directory", "", "自定义 Skills 根目录")
	cmd.Flags().BoolVar(&all, "all", false, "明确选择全部业务技能")
	return cmd
}
