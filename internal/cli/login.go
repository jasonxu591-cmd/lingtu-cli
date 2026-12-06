package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func (a *App) loginWizardCommand() *cobra.Command {
	cmd := a.loginCommand()
	browserLogin := cmd.RunE
	cmd.Short = "选择灵途 AI 或灵途造物授权入口"
	cmd.Long = "灵途 AI 打开自己的网页确认绑定并自动保存独立 API Key；灵途造物旗下应用在账号中心完成设备授权。灵途 AI 手动导入可使用 --manual（隐藏输入）或 --stdin。登录与应用扣费权限分别确认。\n脚本使用 --system create、audio、link2、paijian 或 lingtuai 选择应用；--systems create,paijian 可在同一网页授权多个统一账号应用。"
	var stdin bool
	var manual bool
	var reuseFrom string
	cmd.Flags().StringVar(&reuseFrom, "reuse-from", "", "显式复用已有统一Key，目前仅支持audio复用create")
	cmd.Flags().BoolVar(&stdin, "stdin", false, "从标准输入读取API Key，须指定--system lingtuai或audio")
	cmd.Flags().BoolVar(&manual, "manual", false, "灵途 AI 手动隐藏输入独立 API Key")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("systems") {
			if manual || stdin || reuseFrom != "" {
				return core.Invalid("--systems 仅用于网页授权")
			}
			return browserLogin(cmd, args)
		}
		if manual && (stdin || (a.System != "" && a.System != "lingtuai")) {
			return core.Invalid("--manual 仅适用于灵途 AI，不能与 --stdin 组合")
		}
		if stdin && a.System != "lingtuai" && a.System != "audio" {
			return core.Invalid("--stdin 须配合 --system lingtuai；网页授权不读取 API Key")
		}
		if reuseFrom != "" && a.System != "audio" {
			return core.Invalid("--reuse-from仅支持--system audio")
		}
		if a.System == "" {
			f, ok := a.In.(*os.File)
			if a.JSON || !ok || !term.IsTerminal(int(f.Fd())) {
				return core.Invalid("请用 --system 指定应用（create、audio、link2、paijian、lingtuai），或用 --systems 一次授权多个统一账号应用")
			}
			var selected string
			var err error
			if a.visualTerminal() {
				var index int
				index, err = a.choose(cmd.Context(), "选择要绑定的产品 · "+a.Environment, []string{"灵途 AI — 网页登录并确认绑定", "灵途造物 — 统一登录，按应用授权"})
				if err == nil {
					selected = []string{"lingtuai", "lingtuzaowu"}[index]
				}
			} else {
				fmt.Fprintf(a.Err, "选择要绑定的产品（环境：%s）：\n  1. 灵途 AI — 网页登录并确认绑定，自动保存独立 Key\n  2. 灵途造物 — lingtuzaowu.com 统一登录，按应用授权\n输入编号或产品标识，输入 q 取消：", a.Environment)
				selected, err = readLoginSelection(a.In)
				if err != nil {
					return err
				}
			}
			if err != nil {
				return err
			}
			a.System = selected
		}
		if a.System == "lingtuzaowu" {
			f, ok := a.In.(*os.File)
			if a.JSON || !ok || !term.IsTerminal(int(f.Fd())) {
				return core.Invalid("使用 --system 选择一个应用，或用 --systems 选择多个统一账号应用")
			}
			systems, err := a.chooseDeviceSystems(cmd)
			if err != nil {
				return err
			}
			a.System = ""
			if len(systems) == 1 {
				a.System = systems[0]
			} else if err := cmd.Flags().Set("systems", strings.Join(systems, ",")); err != nil {
				return err
			}
			return browserLogin(cmd, args)
		}

		if manual && a.System != "lingtuai" {
			return core.Invalid("--manual 仅适用于灵途 AI")
		}
		if (stdin || manual || reuseFrom != "") && (cmd.Flags().Changed("authorization-origin") || cmd.Flags().Changed("login-timeout")) {
			return core.Invalid("网页授权参数不能与手动 Key 绑定组合")
		}
		switch a.System {
		case "create", "link2", "paijian":
			return browserLogin(cmd, args)
		case "audio":
			if stdin || reuseFrom != "" {
				if cmd.Flags().Changed("no-browser") || cmd.Flags().Changed("device-name") {
					return core.Invalid("网页授权参数不能与手动 Key 绑定组合")
				}
				return a.audioLogin(cmd, stdin, reuseFrom)
			}
			return browserLogin(cmd, args)
		case "lingtuai":
			if !stdin && !manual {
				return browserLogin(cmd, args)
			}
			if cmd.Flags().Changed("no-browser") || cmd.Flags().Changed("device-name") {
				return core.Invalid("网页授权参数不能与手动 Key 绑定组合")
			}
			name := credentials.EnvName(a.System)
			if a.Environment != "production" {
				name = "LINGTU_" + strings.ToUpper(strings.ReplaceAll(a.Environment, "-", "_")) + "_LINGTUAI_API_KEY"
			}
			if os.Getenv(name) != "" {
				check := "lingtu auth status --system lingtuai --verify"
				if a.Environment != "production" {
					check += " --env " + a.Environment
				}
				return core.Invalid("当前 %s 环境变量优先于凭证库；请使用 %s 检查现有凭证，或移除该变量后再导入新 Key", name, check)
			}
			if !a.JSON && !stdin {
				fmt.Fprintln(a.Err, "请前往 https://ailingtu.com/api-keys 创建 API Key，然后在此终端隐藏输入；不要把 Key 发到聊天里。")
			}
			imp := a.importCommand()
			if stdin {
				_ = imp.Flags().Set("stdin", "true")
			}
			if err := imp.RunE(cmd, args); err != nil {
				return err
			}
			verified, err := a.verifyIdentity(cmd.Context())
			if err != nil {
				e := *core.Classify(err)
				retry := "lingtu auth status --system lingtuai --verify"
				if a.Environment != "production" {
					retry += " --env " + a.Environment
				}
				e.Hint = "凭证已保存，但服务端验证未完成；可执行 " + retry + " 重查。" + e.Hint
				return &e
			}
			_ = a.result(verified)
			if !a.JSON {
				message := "灵途 AI 凭证已保存并通过服务端验证，可以开始使用。\n"
				a.TextResult = &message
			}
			return nil
		default:
			return core.Invalid("请选择 --system create、audio、link2、paijian 或 lingtuai；其他系统请使用 auth import --system <系统标识>")
		}
	}
	return cmd
}

// Read only one menu line; never consume a subsequent password or app choice.
func readMenuLine(in io.Reader) (string, error) {
	var line strings.Builder
	var b [1]byte
	for line.Len() < 64 {
		n, err := in.Read(b[:])
		if n > 0 {
			if b[0] == '\n' {
				break
			}
			line.WriteByte(b[0])
		}
		if err != nil {
			return "", core.Invalid("未完成选择，登录已取消")
		}
	}
	selection := strings.TrimSpace(line.String())
	if selection == "q" || selection == "Q" {
		return "", core.Invalid("登录已取消")
	}
	return selection, nil
}
func readLoginSelection(in io.Reader) (string, error) {
	value, err := readMenuLine(in)
	if err != nil {
		return "", err
	}
	switch value {
	case "1", "lingtuai":
		return "lingtuai", nil
	case "2", "lingtuzaowu":
		return "lingtuzaowu", nil
	default:
		if isDeviceSystem(value) {
			return value, nil
		}
		return "", core.Invalid("无效选择，请输入 1（灵途 AI）或 2（灵途造物）")
	}
}
func readUnifiedAppSelection(in io.Reader) (string, error) {
	value, err := readMenuLine(in)
	if err != nil {
		return "", err
	}
	switch value {
	case "1", "create":
		return "create", nil
	case "2", "audio":
		return "audio", nil
	default:
		return "", core.Invalid("无效选择，请输入 1（灵途创作）或 2（灵途声音大师）")
	}
}

func (a *App) chooseDeviceSystems(cmd *cobra.Command) ([]string, error) {
	labels := make([]string, len(deviceSystems))
	for i, system := range deviceSystems {
		labels[i] = authorizedApplication(system)
	}
	if !a.visualTerminal() {
		fmt.Fprintln(a.Err, "选择本次授权的应用：")
		for i, label := range labels {
			fmt.Fprintf(a.Err, "  %d. %s\n", i+1, label)
		}
		fmt.Fprint(a.Err, "输入编号或应用标识，多项用逗号分隔，输入 q 取消：")
		value, err := readMenuLine(a.In)
		if err != nil {
			return nil, err
		}
		values := strings.Split(value, ",")
		for i, token := range values {
			for index, system := range deviceSystems {
				if strings.TrimSpace(token) == fmt.Sprint(index+1) {
					values[i] = system
					break
				}
			}
		}
		if len(values) == 1 && isDeviceSystem(strings.TrimSpace(values[0])) {
			return []string{strings.TrimSpace(values[0])}, nil
		}
		return parseDeviceSystems(strings.Join(values, ","))
	}
	indices, err := a.chooseMulti(cmd.Context(), "选择本次授权的应用 · 回车切换选中状态", labels, func(count int) string {
		return fmt.Sprintf("打开授权网页（已选 %d 项）", count)
	})
	if err != nil {
		return nil, err
	}
	selection := make([]string, 0, len(indices))
	for _, index := range indices {
		selection = append(selection, deviceSystems[index])
	}
	return selection, nil
}
