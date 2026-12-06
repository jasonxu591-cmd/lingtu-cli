package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func (a *App) authTarget() (config.System, error) {
	if a.System == "" {
		a.System = "create"
	}
	if !config.Name.MatchString(a.System) {
		return config.System{}, core.Invalid("使用 --system 明确指定授权产品")
	}
	c, err := config.Load()
	if err != nil {
		return config.System{}, err
	}
	return config.Resolve(c, a.Environment, a.System)
}
func (a *App) authCommand() *cobra.Command {
	root := &cobra.Command{Use: "auth", Short: "管理本机用户 API Key，不配置产品服务器密钥"}
	var verify bool
	imp := a.importCommand()
	status := &cobra.Command{Use: "status", Args: argsN(0), Short: "查看本地凭证是否已配置，不消耗产品额度", RunE: func(cmd *cobra.Command, args []string) error {
		s, err := a.authTarget()
		if err != nil {
			return err
		}
		if verify {
			if a.System == "" {
				a.System = "create"
			}
			if a.System != "create" && a.System != "lingtuai" && a.System != "audio" && a.System != "link2" && a.System != "paijian" {
				return core.Fail("unsupported", "该系统尚无身份检查接口")
			}
			data, err := a.verifyIdentity(cmd.Context())
			if err != nil {
				return err
			}
			return a.result(data)
		}
		key, source, err := credentials.Get(a.Environment, a.System, s.Origin)
		if err != nil {
			return err
		}
		return a.result(map[string]any{"configured": key != "", "source": source, "verified": false, "system": a.System, "environment": a.Environment, "origin": s.Origin})
	}}
	status.Flags().BoolVar(&verify, "verify", false, "通过只读身份接口验证凭证（支持灵途创作、灵途 AI、声音大师、灵途 AI 导航和灵途拍剪）")
	logout := &cobra.Command{Use: "logout", Args: argsN(0), Short: "删除指定产品的本地凭证；环境变量和中心授权需分别撤销", RunE: func(cmd *cobra.Command, args []string) error {
		s, err := a.authTarget()
		if err != nil {
			return err
		}
		if err = credentials.Delete(a.Environment, a.System, s.Origin); err != nil {
			return err
		}
		name := credentials.EnvName(a.System)
		if a.Environment != "production" {
			name = "LINGTU_" + strings.ToUpper(strings.ReplaceAll(a.Environment, "-", "_")) + "_" + strings.ToUpper(strings.ReplaceAll(a.System, "-", "_")) + "_API_KEY"
		}
		return a.result(map[string]any{"local_credential_removed": true, "environment_credential_present": os.Getenv(name) != "", "server_authorization_revoked": false})
	}}
	root.AddCommand(a.loginCommand(), imp, status, logout)
	return root
}

func (a *App) importCommand() *cobra.Command {
	var stdin bool
	imp := &cobra.Command{Use: "import", Args: argsN(0), Short: "从隐藏输入或 stdin 导入指定来源的用户 API Key", RunE: func(cmd *cobra.Command, args []string) error {
		s, err := a.authTarget()
		if err != nil {
			return err
		}
		var b []byte
		if stdin {
			b, err = readLimited(a.In, 4096)
		} else {
			f, ok := a.In.(*os.File)
			if !ok || !term.IsTerminal(int(f.Fd())) {
				return core.Invalid("非交互环境请使用 --stdin；不要将密钥放入命令参数")
			}
			fmt.Fprint(a.Err, "用户 API Key: ")
			b, err = term.ReadPassword(int(f.Fd()))
			fmt.Fprintln(a.Err)
		}
		if err != nil {
			return core.Fail("config", "无法读取密钥")
		}
		key, err := credentials.ParseInput(a.System, string(b))
		if err != nil {
			return err
		}
		if a.System != "lingtuai" && !strings.HasPrefix(key, "ltak_") {
			return core.Invalid("只接受账号中心 ltak_ 用户 API Key")
		}
		if err = credentials.Set(a.Environment, a.System, s.Origin, key); err != nil {
			return err
		}
		return a.result(map[string]any{"configured": true, "verified": false, "system": a.System, "environment": a.Environment})
	}}
	imp.Flags().BoolVar(&stdin, "stdin", false, "从标准输入读取密钥")
	return imp
}

// missingCredential describes the next step without starting an authorization
// flow or making a business request. Keep the selected environment in commands.
func (a *App) missingCredential(system string) *core.Error {
	envFlag := ""
	if a.Environment != "production" {
		envFlag = " --env " + a.Environment
	}
	err := &core.Error{Type: "authentication", Code: "CREDENTIAL_NOT_CONFIGURED", Stage: "credential_lookup", Service: system}
	switch system {
	case "create":
		err.Message = "尚未配置灵途创作凭证，请先完成网页登录授权"
		err.Hint = "请执行：lingtu login --system create" + envFlag + "\n按网页提示登录并确认设备授权，完成后重试原命令。"
	case "audio":
		err.Message = "尚未授权灵途声音大师，请完成灵途造物统一网页登录"
		err.Hint = "请执行：lingtu login --system audio" + envFlag + "\n在账号中心登录并确认声音大师设备授权，无需复制 Key 或另去声音大师网页登录。"
	case "link2":
		err.Message = "尚未完成灵途 AI 导航网页授权"
		err.Hint = "请执行 lingtu login --system link2" + envFlag
	case "paijian":
		err.Message = "尚未配置灵途拍剪凭证"
		err.Hint = "请执行 lingtu login --system paijian" + envFlag + "，在账号中心确认设备授权"
	case "lingtuai":
		err.Message = "尚未配置灵途 AI 凭证，请完成网页登录绑定"
		err.Hint = "请执行：lingtu login --system lingtuai" + envFlag + "\n按网页提示登录并确认绑定，CLI 会自动保存独立 Key；非生产或自定义 API 须指定 --authorization-origin。手动导入可在 https://ailingtu.com/api-keys 创建 Key，再使用 login --system lingtuai --manual" + envFlag + "；不要把 Key 发到聊天里。"
	default:
		err.Message = "尚未配置此系统和环境的用户 API Key"
		err.Hint = "请在自己的终端执行：lingtu auth import --system " + system + envFlag
	}
	return err
}
