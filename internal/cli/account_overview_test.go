package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
)

func TestProductOverviewKeepsAccountsKeysUnitsAndFailuresSeparate(t *testing.T) {
	_, _ = ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer ltak_"+strings.Repeat("x", 43) {
			t.Error("wrong idea identity", r.Method, r.Header)
		}
		if r.URL.Path == "/api/organizations" {
			fmt.Fprint(w, `{"account":{"id":1,"subject":"11","nickname":"创作A"},"items":[{"id":"org-a","name":"团队A","status":"active"}]}`)
			return
		}
		if r.URL.Path != "/api/organizations/org-a/wallet" || r.Header.Get("X-Organization-Id") != "org-a" {
			t.Error(r.URL, r.Header)
		}
		fmt.Fprint(w, `{"available":"88.8","frozen":"1.0"}`)
	})
	var aiFails, notAuthorized atomic.Bool
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/user/info" || r.Header.Get("x-api-key") != "independent-key" || r.Header.Get("Authorization") != "" {
			t.Error("wrong AI identity", r.URL, r.Header)
		}
		if aiFails.Load() {
			w.WriteHeader(503)
			fmt.Fprint(w, `{"error":"secret-ai-failure"}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"userId":22,"nickname":"AI B","remainPoint":19.75,"phone":"private-phone"}}`)
	}))
	defer ai.Close()
	audio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/api/credits/status?includeBalance=1" || r.Header.Get("Authorization") != "Bearer ltak_"+strings.Repeat("a", 43) || r.Header.Get("x-api-key") != "" || r.Header.Get("X-Organization-Id") != "" {
			t.Error("wrong Audio identity", r.URL, r.Header)
		}
		if notAuthorized.Load() {
			fmt.Fprint(w, `{"account":{"id":3,"subject":"33","name":"声音C"},"state":"needs-authorization","balance":null}`)
			return
		}
		fmt.Fprint(w, `{"account":{"id":3,"subject":"33","name":"声音C","phone":"private-audio"},"state":"ready","balance":{"available":"124","frozen":"7"}}`)
	}))
	defer audio.Close()
	cfg, _ := config.Load()
	cfg.Environments["testing"]["lingtuai"] = config.System{Origin: ai.URL}
	cfg.Environments["testing"]["audio"] = config.System{Origin: audio.URL}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	selectFixtureWorkspace(t, "org-a")
	t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "independent-key")
	t.Setenv("LINGTU_TESTING_AUDIO_API_KEY", "ltak_"+strings.Repeat("a", 43))
	a := New(strings.NewReader(""), io.Discard, io.Discard, "test")
	a.Environment = "testing"
	a.Timeout = time.Second
	a.System = "audio"
	rows := a.productOverview(context.Background())
	if rows[0].AccountID != "22" || rows[0].Available != "19.75" || rows[0].Unit != "点" || rows[1].AccountID != "11" || rows[1].Available != "88.8" || rows[2].AccountID != "33" || rows[2].Available != "12.4" || rows[2].Frozen != "0.7" {
		t.Fatal(rows)
	}
	text := renderOverview(rows)
	for _, label := range []string{"AI B", "创作A", "声音C", "独立额度", "组织钱包", "账号中心个人钱包"} {
		if !strings.Contains(text, label) {
			t.Fatal(text, label)
		}
	}
	if strings.Contains(text, "private-") {
		t.Fatal(text)
	}
	aiFails.Store(true)
	rows = a.productOverview(context.Background())
	if rows[0].Available != "" || rows[0].BalanceState != "unavailable" || rows[1].BalanceState != "ready" || rows[2].BalanceState != "ready" || strings.Contains(renderOverview(rows), "secret-ai") {
		t.Fatal(rows)
	}
	notAuthorized.Store(true)
	rows = a.productOverview(context.Background())
	if rows[2].AccountID != "33" || rows[2].BalanceState != "needs-authorization" || rows[2].Available != "" || !strings.Contains(renderOverview(rows), "未授权查询") {
		t.Fatal(rows)
	}
	code, result, _, stderr := createInvoke(t, "balance", "--all", "--json")
	if code != 0 || len(result["data"].(map[string]any)["products"].([]any)) != 4 || stderr != "" {
		t.Fatal(code, result, stderr)
	}
}

func TestPersonalWorkspaceWalletReportsAvailabilityWithoutInventingBalances(t *testing.T) {
	tests := []struct {
		state, response, text string
		available, frozen     any
	}{
		{"ready", `{"source":"personal","status":"ready","available":"12.4","frozen":"0.0"}`, "账号中心个人共享算力", "12.4", "0.0"},
		{"unauthorized", `{"source":"personal","status":"unauthorized","available":null,"frozen":null}`, "个人共享算力未授权", nil, nil},
		{"unavailable", `{"source":"personal","status":"unavailable","available":null,"frozen":null}`, "个人共享算力暂不可用", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.state, func(t *testing.T) {
			ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/organizations":
					fmt.Fprint(w, `{"account":{"id":1,"subject":"11","nickname":"用户"},"items":[{"id":"personal","name":"我的工作区","status":"active","personal":true}]}`)
				case "/api/organizations/personal/wallet":
					if r.Header.Get("X-Organization-Id") != "personal" {
						t.Error("wrong workspace context")
					}
					fmt.Fprint(w, tt.response)
				default:
					t.Error("unexpected URL", r.URL.Path)
					http.NotFound(w, r)
				}
			})
			code, _, text, stderr := createInvoke(t, "workspace", "use", "personal")
			if code != 0 || !strings.Contains(text, tt.text) || stderr != "" {
				t.Fatal(code, text, stderr)
			}
			code, result, _, stderr := createInvoke(t, "balance", "--json")
			if code != 0 || stderr != "" {
				t.Fatal(code, result, stderr)
			}
			wallet := result["data"].(map[string]any)["wallet"].(map[string]any)
			if wallet["source"] != "personal" || wallet["status"] != tt.state || wallet["available"] != tt.available || wallet["frozen"] != tt.frozen {
				t.Fatal(wallet)
			}
			a := New(strings.NewReader(""), io.Discard, io.Discard, "test")
			a.Environment = "testing"
			row := a.createOverview(context.Background())
			if row.BalanceState != tt.state || row.BillingSource != "account-center-personal-wallet" ||
				strings.Contains(row.text, "组织钱包") || !strings.Contains(row.text, tt.text) {
				t.Fatal(row)
			}
		})
	}
}
