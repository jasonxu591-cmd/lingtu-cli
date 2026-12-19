package cli

import (
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"os"
	"strings"
)

func (a *App) audioLogin(cmd *cobra.Command, stdin bool, reuse string) error {
	if stdin && reuse != "" {
		return core.Invalid("--stdin与--reuse-from互斥")
	}
	if reuse != "" && reuse != "create" {
		return core.Invalid("目前只支持--reuse-from create")
	}
	target, e := a.authTarget()
	if e != nil {
		return e
	}
	name := credentials.EnvName("audio")
	if a.Environment != "production" {
		name = "LINGTU_" + strings.ToUpper(strings.ReplaceAll(a.Environment, "-", "_")) + "_AUDIO_API_KEY"
	}
	if os.Getenv(name) != "" {
		return core.Invalid("%s优先于凭证库；先用auth status --system audio --verify验证，或移除环境变量再绑定", name)
	}
	if reuse == "" && !stdin && !a.JSON {
		if f, ok := a.In.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			fmt.Fprintf(a.Err, "灵途声音大师绑定地址：%s\n绑定方式：\n  1. 复用已绑定的灵途代做统一 Key（会发送到当前 Audio 地址）\n  2. 隐藏输入新的统一 Key\n输入1或2，q取消：", target.Origin)
			selection, e := readUnifiedAppSelection(a.In)
			if e != nil {
				return e
			}
			// This manual-key submenu keeps 1 for reuse and 2 for import.
			if selection == "create" {
				reuse = "create"
			} else if selection != "audio" {
				return core.Invalid("请选择1或2")
			}
		}
	}
	if reuse == "create" {
		conf, e := config.Load()
		if e != nil {
			return e
		}
		source, e := config.Resolve(conf, a.Environment, "create")
		if e != nil {
			return e
		}
		key, _, e := credentials.Get(a.Environment, "create", source.Origin)
		if e != nil {
			return e
		}
		if key == "" {
			return core.Fail("authentication", "当前环境没有可复用的灵途代做统一 Key")
		}
		if e = credentials.Set(a.Environment, "audio", target.Origin, key); e != nil {
			return e
		}
	} else {
		if !a.JSON && !stdin {
			fmt.Fprintln(a.Err, "先网页登录Audio关联账号，在账号中心创建并授权Audio的统一Key；在终端隐藏输入，不要发送到聊天。")
		}
		imp := a.importCommand()
		if stdin {
			_ = imp.Flags().Set("stdin", "true")
		}
		if e = imp.RunE(cmd, nil); e != nil {
			return e
		}
	}
	out, e := a.verifyIdentity(cmd.Context())
	if e != nil {
		ce := *core.Classify(e)
		ce.Hint = "Audio绑定已保存，验证未完成；检查Audio应用授权和本站账号关联后执行 lingtu auth status --system audio --verify"
		if a.Environment != "production" {
			ce.Hint += " --env " + a.Environment
		}
		return &ce
	}
	return a.result(out)
}
