package cli

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
)

// An authorization page is separate from the API origin. Never guess the
// production page for an explicitly configured alternative API or environment.
func lingtuAIAuthorizationOrigin(environment, apiOrigin, pageOrigin string) (string, error) {
	if pageOrigin == "" {
		if environment != "production" || apiOrigin != "https://api.ailingtu.com" {
			return "", core.Invalid("自定义 API 或非生产环境须使用 --authorization-origin 指定对应授权网页 origin")
		}
		pageOrigin = "https://app.ailingtu.com"
	}
	if err := core.ValidateOrigin(pageOrigin, environment); err != nil {
		return "", err
	}
	return strings.TrimRight(pageOrigin, "/"), nil
}

func (a *App) lingtuAIBrowserLogin(ctx context.Context, noBrowser bool, deviceName, pageOrigin string, timeout time.Duration) error {
	if timeout <= 0 || timeout > 10*time.Minute {
		return core.Invalid("--login-timeout 须大于 0 且不超过 10 分钟；仅限制本地等待，不代表服务端授权有效期")
	}
	system, err := a.authTarget()
	if err != nil {
		return err
	}
	key, source, err := credentials.Get(a.Environment, a.System, system.Origin)
	if err != nil {
		return err
	}
	if key != "" {
		out, check := a.verifyIdentity(ctx)
		if check == nil {
			message := "已登录灵途 AI。\n"
			a.TextResult = &message
			return a.result(out)
		}
		failure := core.Classify(check)
		// A disabled key is an explicit access decision. Show its recovery
		// instructions rather than silently replacing it through a new binding.
		if failure.UpstreamCode == lingtuai.KeyDisabledCode {
			e := *failure
			if source == "environment" {
				e.Hint += " 当前凭证来自环境变量，请更新或移除该变量；不会自动覆盖它。"
			}
			return &e
		}
		// Unmapped HTTP 200 business failures do not establish credential expiry.
		kind := failure.Type
		if kind != "authentication" && kind != "authorization" {
			return check
		}
		if source == "environment" {
			return core.Fail("config", "环境变量中的凭证未通过验证；请移除旧配置后重新授权，不会自动覆盖环境变量")
		}
	}
	pageOrigin, err = lingtuAIAuthorizationOrigin(a.Environment, system.Origin, pageOrigin)
	if err != nil {
		return err
	}
	token, externalID := uuid(), uuid()
	if token == "" || externalID == "" {
		return core.Fail("internal", "无法创建授权请求")
	}
	query := url.Values{"platform": {"local"}, "userid": {externalID}, "token": {token}}
	if deviceName != "" {
		if len(deviceName) > 128 || strings.ContainsAny(deviceName, "\r\n\x1b") {
			return core.Invalid("设备名称须为不超过 128 字节的单行文字")
		}
		query.Set("remark", deviceName)
	}
	target := pageOrigin + "/binduser?" + query.Encode()
	fmt.Fprintln(a.Err, "请打开链接，登录灵途 AI 并确认绑定：\n"+target+"\n完成后会自动保存凭证，无需复制 Key。链接包含本次领取令牌，请勿转发。")
	if !noBrowser {
		openAuthorization(target)
	}
	c, _, err := a.connection("lingtuai", false)
	if err != nil {
		return err
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	key, err = waitLingtuAIBinding(waitCtx, lingtuai.New(c, a.Environment), externalID, token, func(ctx context.Context) error {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	})
	if err != nil {
		return err
	}
	if err = credentials.Set(a.Environment, "lingtuai", system.Origin, key); err != nil {
		return core.Fail("config", "已领取凭证，但系统凭证库保存失败；未写入明文文件。远端可能已创建 Key，请在密钥管理页核对并撤销未使用的 Key，再重新登录")
	}
	out, err := a.verifyIdentity(ctx)
	if err != nil {
		e := *core.Classify(err)
		e.Hint = "凭证已保存，身份验证尚未完成；请执行 lingtu auth status --system lingtuai --verify --env " + a.Environment + " 重查，不要重复绑定。" + e.Hint
		return &e
	}
	message := "灵途 AI 已登录，可以开始使用。\n"
	a.TextResult = &message
	return a.result(out)
}

func waitLingtuAIBinding(ctx context.Context, client *lingtuai.Client, externalID, token string, wait func(context.Context) error) (string, error) {
	stopped := func() error {
		if ctx.Err() == context.DeadlineExceeded {
			return core.Fail("timeout", "本地授权等待已结束；未取消服务端授权。若已确认绑定，请先在密钥管理页核对，勿反复创建 Key")
		}
		return core.Fail("interrupted", "本地授权等待已停止；未取消服务端授权")
	}
	for {
		if ctx.Err() != nil {
			return "", stopped()
		}
		key, pending, err := client.CheckBinding(ctx, externalID, token)
		if err != nil {
			if ctx.Err() != nil {
				return "", stopped()
			}
			return "", err
		}
		if !pending {
			return key, nil
		}
		if err := wait(ctx); err != nil {
			if ctx.Err() != nil {
				return "", stopped()
			}
			return "", core.Fail("interrupted", "授权等待已停止")
		}
	}
}
