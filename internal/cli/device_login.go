package cli

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
)

var deviceUserCode = regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}$`)
var deviceSecret = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

var deviceSystems = []string{"create", "audio", "link2", "paijian"}

func isDeviceSystem(system string) bool {
	return slices.Contains(deviceSystems, system)
}

func parseDeviceSystems(raw string) ([]string, error) {
	systems := strings.Split(raw, ",")
	seen := make(map[string]bool, len(systems))
	for i, token := range systems {
		system := strings.TrimSpace(token)
		if !isDeviceSystem(system) || seen[system] {
			return nil, core.Invalid("请选择不同的统一账号应用：%s", strings.Join(deviceSystems, "、"))
		}
		systems[i] = system
		seen[system] = true
	}
	if len(systems) < 2 {
		return nil, core.Invalid("--systems 至少选择两个应用；单个应用使用 --system")
	}
	return systems, nil
}

type deviceRequest struct {
	DeviceCode string `json:"deviceCode"`
	UserCode   string `json:"userCode"`
	URL        string `json:"verificationUrl"`
	Expires    int    `json:"expiresIn"`
	Interval   int    `json:"interval"`
}

type deviceLogin struct {
	view    App
	api     *core.Client
	request deviceRequest
	until   time.Time
}

type deviceLoginResult struct {
	System     string         `json:"system"`
	Configured bool           `json:"configured"`
	Verified   bool           `json:"verified"`
	Reused     bool           `json:"reused,omitempty"`
	Details    map[string]any `json:"details,omitempty"`
	Error      *core.Error    `json:"error,omitempty"`
}

func (a *App) deviceLogin(ctx context.Context, systems []string, deviceName string, noBrowser bool) error {
	if deviceName == "" {
		deviceName, _ = os.Hostname()
		if deviceName == "" {
			deviceName = "这台电脑"
		}
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return core.Fail("internal", "无法创建授权请求")
	}
	verifier := base64.RawURLEncoding.EncodeToString(random)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	results := make([]deviceLoginResult, len(systems))
	requests := make(map[int]*deviceLogin)
	codes := url.Values{}
	var accountOrigin, browserURL string
	var labels []string
	for i, system := range systems {
		view := *a
		view.System = system
		login, existing, err := view.prepareDeviceLogin(ctx, deviceName, challenge)
		if err != nil {
			if len(systems) == 1 {
				return err
			}
			failure := *core.Classify(err)
			failure.Service = system
			return &failure
		}
		results[i] = deviceLoginResult{System: system}
		if login == nil {
			results[i].Configured, results[i].Verified, results[i].Reused = true, true, true
			results[i].Details = existing
			continue
		}
		u, _ := url.Parse(login.request.URL)
		origin := u.Scheme + "://" + u.Host
		if accountOrigin != "" && origin != accountOrigin {
			return core.Fail("invalid_response", "所选应用的授权地址不属于同一账号中心")
		}
		for _, code := range codes["code"] {
			if code == login.request.UserCode {
				return core.Fail("invalid_response", "应用返回了重复的设备确认码")
			}
		}
		accountOrigin = origin
		browserURL = u.String()
		codes.Add("code", login.request.UserCode)
		labels = append(labels, authorizedApplication(system)+" "+login.request.UserCode)
		requests[i] = login
	}
	if len(requests) > 0 {
		if len(requests) > 1 {
			browserURL = accountOrigin + "/account/cli/authorize?" + codes.Encode()
		}
		fmt.Fprintln(a.Err, "请打开链接，登录并确认这台设备：\n"+browserURL+"\n确认码："+strings.Join(labels, "、")+"\n完成后会自动返回这里，无需粘贴密钥；按 Ctrl+C 可取消等待。")
		if !noBrowser {
			openAuthorization(browserURL)
		}
		type completed struct {
			index  int
			result deviceLoginResult
		}
		done := make(chan completed, len(requests))
		var store sync.Mutex
		for i, login := range requests {
			go func() { done <- completed{i, login.receive(ctx, verifier, &store)} }()
		}
		for range requests {
			item := <-done
			results[item.index] = item.result
		}
	}
	if len(systems) == 1 {
		result := results[0]
		if result.Error != nil && !result.Configured {
			return result.Error
		}
		return a.singleDeviceLoginResult(result)
	}

	var message strings.Builder
	ready := true
	for _, result := range results {
		fmt.Fprintf(&message, "%s：", authorizedApplication(result.System))
		switch {
		case result.Reused:
			fmt.Fprintln(&message, "已登录")
		case result.Verified:
			fmt.Fprintln(&message, "已授权")
		case result.Configured:
			fmt.Fprintln(&message, "凭证已保存，验证未完成")
		case result.Error != nil:
			fmt.Fprintln(&message, result.Error.Message)
		}
		ready = ready && result.Verified
	}
	if !ready {
		return &core.Error{Type: "authorization", Message: "部分应用未完成授权或验证",
			Hint: strings.TrimSpace(message.String()), Task: results}
	}
	text := message.String()
	a.TextResult = &text
	return a.result(map[string]any{"ready": true, "products": results})
}

func (a *App) prepareDeviceLogin(ctx context.Context, deviceName, challenge string) (*deviceLogin, map[string]any, error) {
	system, err := a.authTarget()
	if err != nil {
		return nil, nil, err
	}
	key, source, err := credentials.Get(a.Environment, a.System, system.Origin)
	if err != nil {
		if failure := core.Classify(err); failure.Code == "CREDENTIAL_STORE_READ_FAILED" && runtime.GOOS == "windows" {
			diagnostic := *failure
			diagnostic.Hint = "尚未发起网页授权。请在用户自己的普通 PowerShell 中运行 lingtu login --system " + a.System + " --env " + a.Environment + " --json。"
			return nil, nil, &diagnostic
		}
		return nil, nil, err
	}
	if key != "" {
		out, check := a.verifyIdentity(ctx)
		if check == nil {
			return nil, out, nil
		}
		kind := core.Classify(check).Type
		if kind != "authentication" && kind != "authorization" {
			return nil, nil, check
		}
		if source == "environment" {
			return nil, nil, core.Fail("config", "运行环境中的旧凭证已失效；请移除旧配置后重新授权，不会自动覆盖环境变量")
		}
	}
	c, _, err := a.connection(a.System, false)
	if err != nil {
		return nil, nil, err
	}
	var metadata struct {
		AccountOrigin       string `json:"accountOrigin"`
		DeviceAuthorization bool   `json:"deviceAuthorization"`
	}
	if err := c.JSON(ctx, "GET", "/api/agent/auth", nil, &metadata); err != nil {
		return nil, nil, err
	}
	if !metadata.DeviceAuthorization {
		return nil, nil, core.Fail("unsupported", "该应用尚未开放网页设备授权，请先更新对应产品服务")
	}
	if err := core.ValidateOrigin(metadata.AccountOrigin, a.Environment); err != nil {
		return nil, nil, core.Fail("invalid_response", "账号授权地址无效")
	}
	if a.Environment == "production" && metadata.AccountOrigin != "https://login.lingtuzaowu.com" {
		return nil, nil, core.Fail("invalid_response", "账号授权来源未被信任")
	}
	var started deviceRequest
	until := time.Now()
	if err := c.JSON(ctx, "POST", "/api/agent/auth/login", map[string]string{"deviceName": deviceName, "challenge": challenge}, &started); err != nil {
		return nil, nil, err
	}
	u, err := url.Parse(started.URL)
	if err != nil || u.Scheme+"://"+u.Host != metadata.AccountOrigin || u.User != nil || u.Fragment != "" ||
		u.Path != "/account/cli/authorize" || len(u.Query()) != 1 || len(u.Query()["code"]) != 1 ||
		u.Query().Get("code") != started.UserCode || !deviceUserCode.MatchString(started.UserCode) ||
		!deviceSecret.MatchString(started.DeviceCode) || started.Expires < 1 || started.Expires > 600 ||
		started.Interval < 5 || started.Interval > 30 {
		return nil, nil, core.Fail("invalid_response", "授权响应无效，请重新发起")
	}
	return &deviceLogin{view: *a, api: c, request: started, until: until.Add(time.Duration(started.Expires) * time.Second)}, nil, nil
}

func (l *deviceLogin) receive(parent context.Context, verifier string, store *sync.Mutex) deviceLoginResult {
	ctx, cancel := context.WithDeadline(parent, l.until)
	defer cancel()
	result := deviceLoginResult{System: l.view.System}
	fail := func(err error) deviceLoginResult {
		result.Error = core.Classify(err)
		return result
	}
	interval := time.Duration(l.request.Interval) * time.Second
	proof := map[string]string{"deviceCode": l.request.DeviceCode, "verifier": verifier}
	for {
		select {
		case <-ctx.Done():
			if parent.Err() != nil {
				return fail(core.Fail("interrupted", "已停止等待网页授权"))
			}
			return fail(core.Fail("timeout", "授权等待已结束；可重新发起登录，未执行任何付费任务"))
		case <-time.After(interval):
		}
		var polled struct {
			State      string `json:"state"`
			Credential string `json:"credential"`
		}
		if err := l.api.JSON(ctx, "POST", "/api/agent/auth/poll", proof, &polled); err != nil {
			failure := core.Classify(err)
			if failure.Type == "network" || failure.Type == "outcome_unknown" || failure.Type == "rate_limit" {
				interval = max(interval, time.Duration(failure.RetryAfter)*time.Second)
				continue
			}
			return fail(err)
		}
		switch polled.State {
		case "pending", "slow_down":
			continue
		case "denied":
			return fail(core.Fail("authorization", "你已拒绝授权，未保存登录信息"))
		case "approved":
			store.Lock()
			err := l.view.saveDeviceCredential(l.api.Origin, polled.Credential)
			store.Unlock()
			if err != nil {
				return fail(err)
			}
			result.Configured = true
			var ack map[string]any
			_ = l.api.JSON(ctx, "POST", "/api/agent/auth/complete", proof, &ack)
			authenticated := *l.api
			authenticated.Key = polled.Credential
			out, err := l.view.verifyConnection(ctx, &authenticated, "keychain")
			if err != nil {
				return fail(err)
			}
			result.Verified, result.Details = true, out
			return result
		default:
			return fail(core.Fail("invalid_response", "授权状态无法确认，请重新发起登录"))
		}
	}
}

func (a *App) singleDeviceLoginResult(result deviceLoginResult) error {
	label := authorizedApplication(result.System)
	message := "已通过灵途造物统一登录授权 " + label + "。\n"
	out := result.Details
	switch {
	case result.Reused:
		message = "已登录 " + label + "。\n"
	case !result.Verified:
		message = "设备已授权并安全保存；应用状态暂未确认，请运行 lingtu auth status --system " + result.System + " --verify 检查。\n"
		if result.Error != nil && result.Error.UpstreamCode == "PRODUCT_ACCOUNT_REQUIRED" {
			message = "设备已授权并安全保存。" + result.Error.Message + "。\n"
		}
		out = map[string]any{"configured": true, "verified": false, "system": result.System}
	default:
		if compute, ok := out["compute"].(map[string]any); ok && compute["state"] == "authorization_required" {
			message += "如需提取或生成图片，请在刚才的授权页单独开通算力使用权限。\n"
		}
		if result.System == "audio" && out["spend_authorized"] == false {
			message += "如需配音或转写，请在刚才的账号中心授权页单独开通声音大师算力使用权限。\n"
		}
	}
	a.TextResult = &message
	return a.result(out)
}
