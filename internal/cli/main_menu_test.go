package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
)

func TestMainMenuLineLeavesLaterOperationInputUnread(t *testing.T) {
	in := strings.NewReader("1\r\n2\nsecret\n")
	got, err := readMainMenuSelection(context.Background(), in)
	if err != nil || got != "1" || in.Len() != len("2\nsecret\n") {
		t.Fatal(got, err, in.Len())
	}
	if _, err = readMainMenuSelection(context.Background(), strings.NewReader("")); err != io.EOF {
		t.Fatal(err)
	}
	if _, err = readMainMenuSelection(context.Background(), strings.NewReader(strings.Repeat("x", 65))); err == nil {
		t.Fatal("overlong input accepted")
	}
}
func TestMainMenuInputCancellationDoesNotWaitForTerminal(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readMainMenuSelection(ctx, reader); err == nil {
		t.Fatal("cancelled input blocked or succeeded")
	}
}
func TestBareCommandIsNonBlockingForScripts(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) { t.Error("menu fetched data before selection") })
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"--env", "testing"}, strings.NewReader("1\n"), &stdout, &stderr, "test"); code != 0 || !strings.Contains(stdout.String(), "Usage:") {
		t.Fatal(code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"--env", "testing", "--json"}, strings.NewReader("1\n"), &stdout, &stderr, "test"); code != 0 {
		t.Fatal(code, stderr.String())
	}
	var result struct {
		Data struct {
			Options []map[string]string `json:"options"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || len(result.Data.Options) != 3 || stderr.Len() != 0 || len(calls()) != 0 {
		t.Fatal(stdout.String(), stderr.String(), err)
	}
}
func TestBalanceUsesSelectedWorkspaceAndShowsHumanAmounts(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/organizations" {
			fmt.Fprint(w, `{"items":[{"id":"org-a","name":"公司","status":"active"}]}`)
			return
		}
		if r.URL.Path != "/api/organizations/org-a/wallet" || r.Header.Get("X-Organization-Id") != "org-a" || r.Method != "GET" {
			t.Error(r.URL.Path, r.Header, r.Method)
		}
		fmt.Fprint(w, `{"available":"123.4","frozen":"5.0"}`)
	})
	selectFixtureWorkspace(t, "org-a")
	code, _, out, stderr := createInvoke(t, "balance")
	if code != 0 || !strings.Contains(out, "公司") || !strings.Contains(out, "可用算力：123.4") || !strings.Contains(out, "冻结算力：5.0") || len(calls()) != 2 {
		t.Fatal(code, out, stderr, calls())
	}
	selectFixtureWorkspace(t, "")
	if code, _, _, err := createInvoke(t, "balance", "--json"); code != 0 {
		t.Fatal(code, err)
	}
	cfg, _ := config.Load()
	if cfg.Environments["testing"]["create"].Organization != "org-a" {
		t.Fatal("single workspace not selected")
	}
}

func TestMainMenuContextBindsAccountAndBillingOrganization(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/organizations/org-b/wallet" {
			fmt.Fprint(w, `{"available":"80.0","frozen":"3.0"}`)
			return
		}
		if r.URL.Path != "/api/organizations" || r.Header.Get("X-Organization-Id") != "" {
			t.Error("context should list memberships without stale organization")
		}
		fmt.Fprint(w, `{"account":{"id":7,"subject":"123","nickname":"测试账号","apiKey":"must-not-print"},"activeId":"org-a","items":[{"id":"org-a","name":"默认个人","status":"active"},{"id":"org-b","name":"公司团队","status":"active"}]}`)
	})
	selectFixtureWorkspace(t, "org-b")
	a := New(strings.NewReader(""), io.Discard, io.Discard, "test")
	a.Environment = "testing"
	text := a.mainMenuContext(context.Background())
	for _, value := range []string{"测试账号", "账号中心 ID 123", "当前工作区：\"公司团队\"", "公司团队\"（org-b，组织钱包）"} {
		if !strings.Contains(text, value) {
			t.Fatal(text, value)
		}
	}
	if strings.Contains(text, "must-not-print") || strings.Contains(text, "默认个人") || len(calls()) != 2 {
		t.Fatal(text, calls())
	}
	selectFixtureWorkspace(t, "")
	text = a.mainMenuContext(context.Background())
	if !strings.Contains(text, "尚未选择") {
		t.Fatal(text)
	}
	cfg, _ := config.Load()
	if cfg.Environments["testing"]["create"].Organization != "" {
		t.Fatal("display selected a default workspace")
	}
	selectFixtureWorkspace(t, "revoked")
	text = a.mainMenuContext(context.Background())
	if !strings.Contains(text, "原选择已失效") || !strings.Contains(text, "扣费组织：未确认") || strings.Contains(text, "默认个人") {
		t.Fatal(text)
	}
}
func TestMainMenuContextDoesNotReuseIdentityAfterFailure(t *testing.T) {
	for _, status := range []int{401, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				fmt.Fprint(w, `{"error":"secret-key-and-old-account"}`)
			})
			selectFixtureWorkspace(t, "org-a")
			a := New(strings.NewReader(""), io.Discard, io.Discard, "test")
			a.Environment = "testing"
			text := a.mainMenuContext(context.Background())
			if !strings.Contains(text, "扣费组织：未确认") || strings.Contains(text, "secret-key") || strings.Contains(text, "org-a") || len(calls()) != 1 {
				t.Fatal(text, calls())
			}
			if status == 401 && !strings.Contains(text, "重新登录") {
				t.Fatal(text)
			}
		})
	}
}
func TestMainMenuContextMissingCredentialAndOlderServer(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"items":[{"id":"org-a","name":"团队","status":"active"}]}`)
	})
	a := New(strings.NewReader(""), io.Discard, io.Discard, "test")
	a.Environment = "testing"
	if text := a.mainMenuContext(context.Background()); !strings.Contains(text, "账号资料暂不可用") {
		t.Fatal(text)
	}
	t.Setenv("LINGTU_TESTING_CREATE_API_KEY", "")
	if text := a.mainMenuContext(context.Background()); !strings.Contains(text, "未登录") {
		t.Fatal(text)
	}
	if len(calls()) != 1 {
		t.Fatal(calls())
	}
}

func TestMenuSummaryKeepsAccountAndWorkspaceWithoutDetails(t *testing.T) {
	rows := []productOverview{
		{System: "lingtuai", State: "verified", AccountName: "独立账号", AccountID: "private-ai-id", Available: "52261"},
		{System: "create", State: "verified", AccountName: "许强强.xyz", AccountID: "private-account-id", WorkspaceName: "我的素材库", WorkspaceID: "org-private", Available: "9774.4", Frozen: "0.0"},
		{System: "audio", State: "verified", AccountName: "声音账号", Available: "885571.0"},
	}
	got := renderMenuSummary(rows, "production")
	if got != "灵途 · 许强强.xyz · 我的素材库" {
		t.Fatal(got)
	}
	rows = append(rows, productOverview{System: "future-product", AccountName: "新功能"})
	if more := renderMenuSummary(rows, "production"); more != got {
		t.Fatal(more)
	}
}

func TestMenuSummaryHandlesUnavailableIdentityAndTerminalText(t *testing.T) {
	rows := []productOverview{{System: "create", State: "authentication_required", AccountName: "旧账号", BalanceState: "invalid_selection"}}
	if got := renderMenuSummary(rows, "testing"); got != "灵途（testing） · 未登录 · 工作区已失效" {
		t.Fatal(got)
	}
	rows = []productOverview{{System: "create", State: "verified", AccountName: "a\n\x1b\rb", WorkspaceName: strings.Repeat("很长", 50)}}
	got := renderMenuSummary(rows, "production")
	if strings.ContainsAny(got, "\r\n\x1b") || !strings.Contains(got, "…") || len([]rune(got)) > 50 {
		t.Fatal(got)
	}
	rows = []productOverview{{System: "lingtuai", State: "verified", AccountName: "独立账号"}}
	if got := renderMenuSummary(rows, "production"); got != "灵途 · 灵途 AI：独立账号 · 未选择工作区" {
		t.Fatal(got)
	}
}
