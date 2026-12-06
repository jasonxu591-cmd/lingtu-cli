package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/distribution"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/maintenance"
	"github.com/spf13/cobra"
)

func lifecycleBinaryName() string {
	if runtime.GOOS == "windows" {
		return "lingtu-cli.exe"
	}
	return "lingtu"
}

func validLifecycleAgent(agent string) bool {
	return agent == "none" || agent == "codex" || agent == "workbuddy" || agent == "claude"
}

func lifecycleFailure(err error) error {
	var typed *core.Error
	if errors.As(err, &typed) {
		return typed
	}
	if errors.Is(err, context.Canceled) {
		return core.Fail("interrupted", "操作已中断；请检查当前安装状态")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.Fail("timeout", "安装维护超时；请检查当前安装状态")
	}
	return core.Fail("config", err.Error())
}

// The running executable selects the installation. PATH is never used to choose
// a binary to replace or remove. Native maintenance shares the bootstrap lock
// and verifies the bound release signature without external runtimes.
func (a *App) runLifecycle(cmd *cobra.Command, mode, agent, skillsDirectory string, flags ...string) error {
	if !validLifecycleAgent(agent) {
		return core.Invalid("agent 仅支持 codex/workbuddy/claude/none")
	}
	current, err := os.Executable()
	if err != nil {
		return core.Fail("config", "无法确定当前 CLI 的安装路径")
	}
	current, err = filepath.EvalSymlinks(current)
	if err != nil || (filepath.Base(current) != lifecycleBinaryName() && !(runtime.GOOS == "windows" && filepath.Base(current) == "lingtu.exe")) {
		return core.Fail("config", "只能管理当前运行的 lingtu 程序（Windows 为 lingtu-cli.exe）")
	}
	current, err = filepath.Abs(current)
	if err != nil {
		return core.Fail("config", "当前 CLI 路径无效")
	}
	if skillsDirectory != "" {
		if skillsDirectory == "~" || strings.HasPrefix(skillsDirectory, "~/") {
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				return core.Fail("config", "无法确定 Skill 用户目录")
			}
			skillsDirectory = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(skillsDirectory, "~"), "/"))
		}
		skillsDirectory, err = filepath.Abs(skillsDirectory)
		if err != nil {
			return core.Invalid("Skill 路径无效")
		}
	}
	parent, err := maintenance.SkillParent(agent, skillsDirectory)
	if err != nil {
		return core.Fail("config", err.Error())
	}
	options := maintenance.Options{Current: current, SkillDirectory: parent, ManifestURL: distribution.ManifestURL, PublicKey: distribution.PublicKeyPEM, In: a.In, Err: a.Err}
	var data map[string]any
	if mode == "--uninstall" {
		for _, flag := range flags {
			switch flag {
			case "--yes":
				options.Yes = true
			case "--dry-run":
				options.DryRun = true
			case "--prompt":
				options.Prompt = true
			}
		}
		data, err = maintenance.Uninstall(cmd.Context(), options)
	} else {
		options.Check = mode == "--update-check"
		data, err = maintenance.Update(cmd.Context(), options)
	}
	if err != nil {
		return lifecycleFailure(err)
	}
	if !a.JSON {
		var message string
		switch data["state"] {
		case "updated":
			message = fmt.Sprintf("CLI 已升级：%v → %v。\n", data["current_version"], data["version"])
		case "update_available":
			message = fmt.Sprintf("发现新版：%v → %v。运行 lingtu update 升级。\n", data["current_version"], data["latest_version"])
		case "up_to_date":
			message = fmt.Sprintf("当前已是最新版：%v。\n", data["current_version"])
		case "local_newer":
			message = fmt.Sprintf("本机版本 %v 高于公开版本 %v，已保留本机版本。\n", data["current_version"], data["latest_version"])
		case "uninstalled":
			message = "CLI 已卸载；登录凭据、配置和任务记录已保留。\n"
			if backup, ok := data["skill_backup"].(string); ok {
				message += "配套 Skill 已移出宿主，备份：" + backup + "\n"
			}
		case "cancelled":
			message = "已取消卸载，安装文件已保留。\n"
		case "planned":
			message = "卸载计划：\n"
			if paths, ok := data["remove"].([]string); ok {
				for _, p := range paths {
					message += fmt.Sprint(p) + "\n"
				}
			}
			if skill, ok := data["skill"].(string); ok {
				message += "移出并备份 Skill：" + skill + "\n"
			}
			message += "登录凭据、配置和任务记录将保留；确认后加 --yes 执行。\n"
		}
		if skill, ok := data["skill"].(map[string]any); ok && skill["state"] == "ready" {
			message += "配套 Skill 已同步；宿主需要时请新开会话。\n"
		}
		if leftovers, ok := data["retained_binary_files"].([]string); ok && len(leftovers) > 0 {
			message += fmt.Sprintf("仍保留临时程序副本：%v\n", leftovers)
		}
		if strings.TrimSpace(message) != "" {
			a.TextResult = &message
		}
	}
	return a.result(data)
}

func (a *App) updateCommand() *cobra.Command {
	var check bool
	var agent, directory string
	command := &cobra.Command{Use: "update", Args: argsN(0), Short: "检查或升级当前 CLI；验签、保留上一版并在失败时回退", RunE: func(cmd *cobra.Command, args []string) error {
		mode := "--update"
		if check {
			mode = "--update-check"
		}
		return a.runLifecycle(cmd, mode, agent, directory)
	}}
	command.Flags().BoolVar(&check, "check", false, "只检查签名发布清单，不下载程序或修改安装")
	command.Flags().StringVar(&agent, "agent", "none", "同步指定宿主已安装的 Skill：codex/workbuddy/claude；默认仅升级 CLI")
	command.Flags().StringVar(&directory, "skills-directory", "", "同时同步到自定义 Skills 根目录")
	return command
}

func (a *App) uninstallCommand() *cobra.Command {
	var yes, dryRun bool
	var agent, directory string
	command := &cobra.Command{Use: "uninstall", Args: argsN(0), Short: "卸载当前 CLI，保留凭据、配置与任务记录；默认先确认路径", RunE: func(cmd *cobra.Command, args []string) error {
		flags := []string{}
		if dryRun {
			flags = append(flags, "--dry-run")
		}
		if yes {
			flags = append(flags, "--yes")
		} else if !a.JSON && !dryRun {
			flags = append(flags, "--prompt")
		}
		return a.runLifecycle(cmd, "--uninstall", agent, directory, flags...)
	}}
	command.Flags().BoolVar(&yes, "yes", false, "确认按所列范围卸载；不清除凭据或任务")
	command.Flags().BoolVar(&dryRun, "dry-run", false, "只列出实际路径，不卸载")
	command.Flags().StringVar(&agent, "agent", "none", "同时移出并备份指定宿主的 Skill：codex/workbuddy/claude")
	command.Flags().StringVar(&directory, "skills-directory", "", "同时移出并备份自定义 Skills 根目录内的业务 Skill")
	return command
}
