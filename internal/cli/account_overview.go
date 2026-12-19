package cli

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	audioapi "github.com/jasonxu591-cmd/lingtu-cli/internal/systems/audio"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/link2"
)

type productOverview struct {
	System          string               `json:"system"`
	State           string               `json:"state"`
	AccountName     string               `json:"account_name,omitempty"`
	AccountID       string               `json:"account_id,omitempty"`
	AccountIDSource string               `json:"account_id_source,omitempty"`
	BalanceState    string               `json:"balance_state"`
	Available       string               `json:"available,omitempty"`
	Frozen          string               `json:"frozen,omitempty"`
	Unit            string               `json:"unit"`
	BillingSource   string               `json:"billing_source"`
	WorkspaceName   string               `json:"workspace_name,omitempty"`
	WorkspaceID     string               `json:"workspace_id,omitempty"`
	Points          *int64               `json:"points,omitempty"`
	SharedCredits   *link2.SharedCredits `json:"shared_credits,omitempty"`
	text            string
}

func (a *App) mainMenuContext(ctx context.Context) string {
	return renderOverview(a.productOverview(ctx))
}
func renderOverview(rows []productOverview) string {
	var text strings.Builder
	for _, row := range rows {
		text.WriteString(row.text)
	}
	return text.String()
}
func (a *App) productOverview(ctx context.Context) []productOverview {
	timeout := a.Timeout
	if timeout > 5*time.Second {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	systems := []string{"lingtuai", "create", "audio", "link2"}
	rows := make([]productOverview, len(systems))
	var wg sync.WaitGroup
	for i, system := range systems {
		wg.Add(1)
		go func(index int, target string) {
			defer wg.Done()
			view := *a
			view.System = ""
			switch target {
			case "lingtuai":
				rows[index] = view.aiOverview(ctx)
			case "create":
				rows[index] = view.createOverview(ctx)
			case "audio":
				rows[index] = view.audioOverview(ctx)
			case "link2":
				rows[index] = view.link2Overview(ctx)
			}
		}(i, system)
	}
	wg.Wait()
	return rows
}
func overviewFailure(system string, local bool, err error) productOverview {
	label := map[string]string{"lingtuai": "灵途 AI", "create": "灵途代做", "audio": "声音大师", "link2": "灵途 AI 导航"}[system]
	state, message := "unavailable", "暂时无法确认（网络或服务异常）"
	if local {
		state, message = "unconfigured", "未登录或本机凭证不可用"
	} else if kind := core.Classify(err).Type; kind == "authentication" || kind == "authorization" {
		state, message = "authentication_required", "授权失效，请重新登录"
	}
	out := productOverview{System: system, State: state, BalanceState: "unavailable", Unit: "算力"}
	switch system {
	case "lingtuai":
		out.Unit = "点"
		out.BillingSource = "independent-points"
	case "link2":
		out.Unit = "积分"
		out.BillingSource = "site-points"
	case "create":
		out.BillingSource = "organization-wallet"
	case "audio":
		out.BillingSource = "account-center-personal-wallet"
	}
	out.text = fmt.Sprintf("%s账号：%s\n%s余额：未确认\n", label, message, label)
	if system == "link2" {
		out.text = fmt.Sprintf("%s账号：%s\n%s", label, message, renderLink2Balance(link2.Balance{}))
	}
	if system == "create" {
		out.text += "当前工作区：未确认\n灵途代做扣费组织：未确认\n"
	}
	return out
}
func (a *App) link2Balance(ctx context.Context) (link2.Balance, error) {
	c, _, err := a.connection("link2", true)
	if err != nil {
		return link2.Balance{}, err
	}
	return (link2.Client{API: c}).Balance(ctx)
}

func renderLink2Balance(balance link2.Balance) string {
	points := "暂不可用"
	if balance.Points != nil {
		points = fmt.Sprintf("%d 积分", *balance.Points)
	}
	shared := "暂不可用"
	switch balance.SharedCredits.Status {
	case "authorized":
		shared = balance.SharedCredits.Available() + " 算力"
	case "unauthorized":
		shared = "未授权"
	}
	return fmt.Sprintf("灵途 AI 导航站内积分：%s\n灵途 AI 导航共享算力：%s\n", points, shared)
}

func (a *App) link2Overview(ctx context.Context) productOverview {
	c, _, err := a.connection("link2", true)
	if err != nil {
		return overviewFailure("link2", true, err)
	}
	balance, err := (link2.Client{API: c}).Balance(ctx)
	if err != nil {
		return overviewFailure("link2", false, err)
	}
	out := productOverview{System: "link2", State: "verified", BalanceState: "unavailable", Unit: "积分",
		BillingSource: "site-points", Points: balance.Points, SharedCredits: &balance.SharedCredits, text: renderLink2Balance(balance)}
	if balance.Points != nil {
		out.BalanceState = "ready"
	}
	return out
}

func (a *App) aiOverview(ctx context.Context) productOverview {
	c, _, err := a.connection("lingtuai", true)
	if err != nil {
		return overviewFailure("lingtuai", true, err)
	}
	info, err := lingtuai.New(c, a.Environment).AccountSummary(ctx)
	if err != nil {
		return overviewFailure("lingtuai", false, err)
	}
	return productOverview{System: "lingtuai", State: "verified", AccountName: info.Name, AccountID: info.ID, AccountIDSource: "lingtuai", BalanceState: "ready", Available: info.RemainingPoints, Unit: "点", BillingSource: "independent-points", text: fmt.Sprintf("灵途 AI账号：%q（灵途 AI ID %s）\n灵途 AI余额：%s 点（独立额度）\n", info.Name, info.ID, info.RemainingPoints)}
}
func (a *App) audioOverview(ctx context.Context) productOverview {
	c, _, err := a.connection("audio", true)
	if err != nil {
		return overviewFailure("audio", true, err)
	}
	info, err := (audioapi.Client{API: c}).AccountSnapshot(ctx)
	if err != nil {
		return overviewFailure("audio", false, err)
	}
	out := productOverview{System: "audio", State: "verified", AccountName: info.Account.Name, AccountID: info.Account.Subject, AccountIDSource: "account-center", BalanceState: info.State, Unit: "算力", BillingSource: "account-center-personal-wallet"}
	out.text = fmt.Sprintf("声音大师账号：%q（账号中心 ID %s）\n", out.AccountName, out.AccountID)
	if info.State != "ready" {
		out.text += "声音大师余额：未授权查询（账号中心个人钱包）\n"
		return out
	}
	out.Available = info.AvailableCredits
	out.Frozen = info.FrozenCredits
	out.text += fmt.Sprintf("声音大师余额：可用算力：%s；冻结算力：%s（账号中心个人钱包）\n", out.Available, out.Frozen)
	return out
}
func (a *App) createOverview(ctx context.Context) productOverview {
	c, err := a.createClient(true)
	if err != nil {
		return overviewFailure("create", true, err)
	}
	list, err := c.Workspaces(ctx)
	if err != nil {
		return overviewFailure("create", false, err)
	}
	out := productOverview{System: "create", State: "identity_unavailable", BalanceState: "unselected", Unit: "算力", BillingSource: "organization-wallet", AccountIDSource: "account-center"}
	if list.Account != nil {
		out.State = "verified"
		out.AccountName = list.Account.Nickname
		out.AccountID = list.Account.Subject
		out.text = fmt.Sprintf("灵途代做账号：%q（账号中心 ID %s）\n", out.AccountName, out.AccountID)
	} else {
		out.text = "灵途代做账号：已授权，账号资料暂不可用\n"
	}
	if c.HTTP.Organization == "" {
		out.text += "当前工作区：尚未选择\n灵途代做扣费组织：尚未选择，请从菜单切换工作区\n灵途代做余额：未确认\n"
		return out
	}
	for _, w := range list.Items {
		if w.ID != c.HTTP.Organization || w.Status != "active" {
			continue
		}
		out.WorkspaceName = w.Name
		out.WorkspaceID = w.ID
		out.text += fmt.Sprintf("当前工作区：%q\n", w.Name)
		wallet, err := c.WorkspaceWallet(ctx, w.ID)
		if w.Personal || wallet.Source == "personal" {
			out.BillingSource = "account-center-personal-wallet"
			out.text += "灵途代做扣费来源：账号中心个人共享算力\n"
		} else {
			out.text += fmt.Sprintf("灵途代做扣费组织：%q（%s，组织钱包）\n", w.Name, w.ID)
		}
		if err != nil {
			out.BalanceState = "unavailable"
			out.text += "灵途代做余额：未确认（余额查询失败）\n"
			return out
		}
		out.BalanceState = wallet.Status
		if wallet.Available != nil && wallet.Frozen != nil {
			out.BalanceState = "ready"
			out.Available = *wallet.Available
			out.Frozen = *wallet.Frozen
			out.text += fmt.Sprintf("灵途代做余额：可用 %s 算力，冻结 %s 算力\n", out.Available, out.Frozen)
		} else {
			out.text += renderWorkspaceBalance(wallet)
		}
		return out
	}
	out.BalanceState = "invalid_selection"
	out.text += "当前工作区：原选择已失效\n灵途代做扣费组织：未确认，请重新选择工作区\n灵途代做余额：未确认\n"
	return out
}

// Keep the home header independent of the number of connected products.
func renderMenuSummary(rows []productOverview, environment string) string {
	account, workspace := "未登录", "未选择工作区"
	for _, system := range []string{"create", "audio", "lingtuai"} {
		found := false
		for _, row := range rows {
			if row.System != system {
				continue
			}
			if system == "create" {
				if row.WorkspaceName != "" {
					workspace = row.WorkspaceName
				} else if row.BalanceState == "invalid_selection" {
					workspace = "工作区已失效"
				}
			}
			if row.State == "verified" && row.AccountName != "" {
				account = row.AccountName
				if system == "lingtuai" {
					account = "灵途 AI：" + account
				}
				found = true
			}
		}
		if found {
			break
		}
	}
	label := func(value string) string {
		value = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, value)
		runes := []rune(value)
		if len(runes) > 20 {
			value = string(runes[:19]) + "…"
		}
		return value
	}
	title := "灵途"
	if environment != "production" {
		title += "（" + label(environment) + "）"
	}
	return title + " · " + label(account) + " · " + label(workspace)
}
func (a *App) mainMenuSummary(ctx context.Context) string {
	return renderMenuSummary(a.productOverview(ctx), a.Environment)
}
