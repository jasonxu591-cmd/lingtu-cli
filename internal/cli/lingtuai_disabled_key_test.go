package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
)

func TestLingtuAIDisabledKeyRecoveryDoesNotRebindOrRetry(t *testing.T) {
	for _, mode := range []string{"status", "login-keychain", "login-environment", "import", "browser-verification", "generate"} {
		for _, jsonMode := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/json=%v", mode, jsonMode), func(t *testing.T) {
				const key = "sk-disabled-test"
				var requests, pickups, submits atomic.Int32
				origin := bindingSetup(t, func(w http.ResponseWriter, r *http.Request) {
					requests.Add(1)
					switch r.URL.Path {
					case "/v1/apiKeyBind/check":
						pickups.Add(1)
						if mode != "browser-verification" || r.Header.Get("x-api-key") != "" {
							t.Error("unexpected binding request")
						}
						fmt.Fprintf(w, `{"code":0,"data":{"key":%q}}`, key)
						return
					case "/v1/ai/schedule/create":
						submits.Add(1)
						if mode != "generate" || r.Method != "POST" {
							t.Error("unexpected submit")
						}
					case "/v1/user/info":
						if r.Method != "GET" {
							t.Error("identity check was not read-only")
						}
					default:
						t.Error("unexpected endpoint")
					}
					if r.Header.Get("x-api-key") != key {
						t.Error("wrong credential")
					}
					fmt.Fprint(w, `{"code":-2004,"message":"must-not-print-secret","data":{"private":"do-not-print"}}`)
				})
				if mode != "import" && mode != "browser-verification" {
					if err := credentials.Set("testing", "lingtuai", origin, key); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "login-environment" {
					t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", key)
				}
				args := []string{"auth", "status", "--system", "lingtuai", "--verify"}
				switch mode {
				case "login-keychain", "login-environment", "browser-verification":
					args = []string{"login", "--system", "lingtuai", "--authorization-origin", origin, "--no-browser"}
				case "import":
					args = []string{"login", "--system", "lingtuai", "--stdin"}
				case "generate":
					args = []string{"content", "video", "generate", "--prompt", "test"}
				}
				args = append(args, "--env", "testing")
				if jsonMode {
					args = append(args, "--json")
				}
				var out, stderr bytes.Buffer
				code := Run(context.Background(), args, strings.NewReader(key), &out, &stderr, "test")
				if code != 3 || out.Len() != 0 || !strings.Contains(stderr.String(), "Key 已禁用") || !strings.Contains(stderr.String(), "--env testing") {
					t.Fatal("wrong disabled key output", code, stderr.String())
				}
				for _, secret := range []string{key, "must-not-print-secret", "do-not-print"} {
					if strings.Contains(out.String()+stderr.String(), secret) {
						t.Fatal("secret exposed")
					}
				}
				wantRequests := int32(1)
				if mode == "browser-verification" {
					wantRequests = 2
				}
				if requests.Load() != wantRequests || (pickups.Load() == 1) != (mode == "browser-verification") || (submits.Load() == 1) != (mode == "generate") {
					t.Fatal("unexpected rebind or retry")
				}
				if mode != "browser-verification" && strings.Contains(stderr.String(), "/binduser?") {
					t.Fatal("disabled key silently replaced")
				}
				if mode == "login-environment" && !strings.Contains(stderr.String(), "环境变量") {
					t.Fatal("environment precedence not explained")
				}
				if mode == "import" || mode == "browser-verification" {
					if !strings.Contains(stderr.String(), "凭证已保存") || !strings.Contains(stderr.String(), "另一条已启用 Key") {
						t.Fatal("verification wrapper lost disabled key recovery")
					}
				}
				saved, _, err := credentials.Get("testing", "lingtuai", origin)
				if err != nil || saved != key {
					t.Fatal("disabled credential removed or overwritten")
				}
				if jsonMode {
					var response struct {
						OK    bool       `json:"ok"`
						Error core.Error `json:"error"`
					}
					lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
					if err := json.Unmarshal([]byte(lines[len(lines)-1]), &response); err != nil || response.OK || response.Error.Type != "authentication" || response.Error.UpstreamCode != float64(lingtuai.KeyDisabledCode) || response.Error.Retryable {
						t.Fatal("invalid structured error")
					}
				}
			})
		}
	}
}
