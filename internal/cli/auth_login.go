package cli

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	audioapi "github.com/jasonxu591-cmd/lingtu-cli/internal/systems/audio"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/link2"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/paijian"
	"github.com/spf13/cobra"
)

func (a *App) verifyIdentity(ctx context.Context) (map[string]any, error) {
	c, _, source, err := a.connectionWithSource(a.System, true)
	if err != nil {
		return nil, err
	}
	return a.verifyConnection(ctx, c, source)
}
func (a *App) verifyConnection(ctx context.Context, c *core.Client, source string) (map[string]any, error) {
	if a.System == "lingtuai" {
		if err := lingtuai.New(c, a.Environment).VerifyIdentity(ctx); err != nil {
			return nil, identityVerificationError(err)
		}
		return map[string]any{"configured": true, "verified": true, "system": a.System, "environment": a.Environment, "source": source}, nil
	}
	if a.System == "audio" {
		out, e := (audioapi.Client{API: c}).Verify(ctx)
		if e != nil {
			return nil, identityVerificationError(e)
		}
		out["environment"] = a.Environment
		out["source"] = source
		return out, nil
	}
	if a.System == "link2" {
		if _, err := (link2.Client{API: c}).Balance(ctx); err != nil {
			return nil, identityVerificationError(err)
		}
		return map[string]any{"configured": true, "verified": true, "system": a.System, "environment": a.Environment, "source": source}, nil
	}
	if a.System == "paijian" {
		if err := (paijian.Client{API: c}).Verify(ctx); err != nil {
			failure := core.Classify(err)
			if failure.UpstreamCode == "PRODUCT_ACCOUNT_REQUIRED" {
				diagnostic := *failure
				diagnostic.Type = "config"
				diagnostic.Message = "请先在灵途拍剪网站完成一次统一登录，再验证设备授权"
				return nil, identityVerificationError(&diagnostic)
			}
			return nil, identityVerificationError(err)
		}
		return map[string]any{"configured": true, "verified": true, "system": a.System, "environment": a.Environment, "source": source}, nil
	}
	var out map[string]any
	if err := c.JSON(ctx, "GET", "/api/agent/auth/status", nil, &out); err != nil {
		return nil, identityVerificationError(err)
	}
	if out["verified"] != true {
		return nil, identityVerificationError(core.Fail("invalid_response", "服务尚未确认授权状态"))
	}
	out["configured"] = true
	out["system"] = a.System
	out["source"] = source
	return out, nil
}
func identityVerificationError(err error) *core.Error {
	failure := *core.Classify(err)
	failure.Stage = "identity_verify"
	return &failure
}

func (a *App) saveDeviceCredential(origin, credential string) error {
	if err := credentials.Set(a.Environment, a.System, origin, credential); err != nil {
		failure := *core.Classify(err)
		if failure.Code != "CREDENTIAL_STORE_WRITE_FAILED" {
			return err
		}
		failure.Message = "网页已确认、凭证已领取，但未保存到本机凭证库；未完成交接，也未写入明文文件。"
		failure.Hint = "请在账号中心的设备列表核对并撤销本次未使用的设备，再运行 lingtu login --system " + a.System + " --env " + a.Environment + " --json 重试。"
		if runtime.GOOS == "windows" {
			failure.Hint = "请先切换到用户自己的普通 PowerShell。不要在当前会话反复扫码。 " + failure.Hint
		}
		return &failure
	}
	return nil
}

func (a *App) loginCommand() *cobra.Command {
	var noBrowser bool
	var deviceName string
	var authorizationOrigin string
	var loginTimeout time.Duration
	var systems string
	cmd := &cobra.Command{Use: "login", Args: argsN(0), Short: "打开网页授权，无需复制密钥", RunE: func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("systems") {
			if a.System != "" || cmd.Flags().Changed("authorization-origin") || cmd.Flags().Changed("login-timeout") {
				return core.Invalid("--systems 不能与 --system 或独立网页绑定参数组合")
			}
			selected, err := parseDeviceSystems(systems)
			if err != nil {
				return err
			}
			return a.deviceLogin(cmd.Context(), selected, deviceName, noBrowser)
		}
		if a.System == "" {
			a.System = "create"
		}
		if a.System == "lingtuai" {
			return a.lingtuAIBrowserLogin(cmd.Context(), noBrowser, deviceName, authorizationOrigin, loginTimeout)
		}
		if cmd.Flags().Changed("authorization-origin") || cmd.Flags().Changed("login-timeout") {
			return core.Invalid("--authorization-origin 和 --login-timeout 仅适用于灵途 AI 网页绑定")
		}
		if !isDeviceSystem(a.System) {
			return core.Fail("unsupported", "该应用尚未接入网页授权")
		}
		return a.deviceLogin(cmd.Context(), []string{a.System}, deviceName, noBrowser)
	}}
	cmd.Flags().StringVar(&systems, "systems", "", "一次授权多个统一账号应用，逗号分隔："+strings.Join(deviceSystems, ","))
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "仅显示授权链接，不自动打开浏览器")
	cmd.Flags().StringVar(&deviceName, "device-name", "", "授权页设备名称；灵途 AI 使用为绑定备注")
	cmd.Flags().StringVar(&authorizationOrigin, "authorization-origin", "", "灵途 AI 授权网页 origin；自定义 API 或非生产环境须显式指定")
	cmd.Flags().DurationVar(&loginTimeout, "login-timeout", 10*time.Minute, "灵途 AI 本地授权等待上限，不代表服务端有效期（最长 10 分钟）")
	return cmd
}
func openAuthorization(target string) {
	name, args := "xdg-open", []string{target}
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	if runtime.GOOS == "windows" {
		name = "rundll32"
		args = []string{"url.dll,FileProtocolHandler", target}
	}
	command := exec.Command(name, args...)
	if command.Start() == nil {
		go command.Wait()
	}
}

func authorizedApplication(system string) string {
	switch system {
	case "audio":
		return "灵途声音大师"
	case "link2":
		return "灵途 AI 导航"
	case "paijian":
		return "灵途拍剪"
	}
	return "灵途创作"
}
