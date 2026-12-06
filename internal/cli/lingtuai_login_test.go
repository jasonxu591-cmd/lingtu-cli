package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
	"github.com/zalando/go-keyring"
)

func bindingSetup(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	t.Setenv("LINGTUAI_KEY", "")
	t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "")
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"lingtuai": {Origin: server.URL}}}}); err != nil {
		t.Fatal(err)
	}
	return server.URL
}

func TestLingtuAIBrowserLoginAndStoredCredentialReuse(t *testing.T) {
	var checks, verifies atomic.Int32
	var query url.Values
	origin := bindingSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		switch r.URL.Path {
		case "/v1/apiKeyBind/check":
			checks.Add(1)
			query = r.URL.Query()
			if query.Get("platform") != "LOCAL" || len(query.Get("token")) != 36 || len(query.Get("externUid")) != 36 || query.Get("token") == query.Get("externUid") || r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
				t.Error("unsafe pickup")
			}
			fmt.Fprint(w, `{"code":0,"data":{"key":"sk-browser-test"}}`)
		case "/v1/user/info":
			verifies.Add(1)
			if r.Header.Get("x-api-key") != "sk-browser-test" {
				t.Error("stored key not used")
			}
			fmt.Fprint(w, `{"code":0,"data":{"id":123,"private":"do-not-print"}}`)
		default:
			t.Error("unexpected endpoint")
		}
	})
	for i, command := range []string{"login", "auth"} {
		args := []string{command}
		if command == "auth" {
			args = append(args, "login")
		}
		args = append(args, "--system", "lingtuai", "--no-browser", "--authorization-origin", origin, "--device-name", "test device", "--json")
		code, result, out, stderr := createInvoke(t, args...)
		if code != 0 || result["data"].(map[string]any)["verified"] != true {
			t.Fatal(code, stderr)
		}
		if strings.Contains(out+stderr, "sk-browser-test") || strings.Contains(out+stderr, "do-not-print") || strings.Contains(out, query.Get("token")) {
			t.Fatal("secret exposed")
		}
		if i == 0 {
			var target *url.URL
			for _, line := range strings.Split(stderr, "\n") {
				if strings.HasPrefix(line, origin+"/binduser?") {
					target, _ = url.Parse(line)
				}
			}
			if target == nil || target.Query().Get("token") != query.Get("token") || target.Query().Get("userid") != query.Get("externUid") || target.Query().Get("platform") != "local" || target.Query().Get("remark") != "test device" {
				t.Fatal("page and pickup mismatch")
			}
		} else if strings.Contains(stderr, "/binduser?") {
			t.Fatal("existing credential prompted again")
		}
	}
	if checks.Load() != 1 || verifies.Load() != 2 {
		t.Fatal("unexpected requests")
	}
	key, _, err := credentials.Get("testing", "lingtuai", origin)
	if err != nil || key != "sk-browser-test" {
		t.Fatal("key not saved")
	}
	other, _, err := credentials.Get("testing", "create", origin)
	if err != nil || other != "" {
		t.Fatal("other system overwritten")
	}
}

func TestLingtuAIBindingFailuresDoNotRepeatPickup(t *testing.T) {
	for _, mode := range []string{"save", "verify", "invalid-key", "network"} {
		t.Run(mode, func(t *testing.T) {
			var checks atomic.Int32
			origin := bindingSetup(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/apiKeyBind/check":
					checks.Add(1)
					if mode == "network" {
						conn, _, _ := w.(http.Hijacker).Hijack()
						conn.Close()
						return
					}
					if mode == "save" {
						keyring.MockInitWithError(errors.New("test storage failure"))
					}
					if mode == "invalid-key" {
						fmt.Fprint(w, `{"code":0,"data":{"key":"bad key"}}`)
						return
					}
					fmt.Fprint(w, `{"code":0,"data":{"key":"sk-retained"}}`)
				case "/v1/user/info":
					w.WriteHeader(http.StatusUnauthorized)
				default:
					t.Error("unexpected request")
				}
			})
			code, _, out, stderr := createInvoke(t, "login", "--system", "lingtuai", "--authorization-origin", origin, "--no-browser", "--json")
			if code == 0 || checks.Load() != 1 || out != "" || strings.Contains(stderr, "sk-retained") {
				t.Fatal("unsafe failure", code)
			}
			if mode == "verify" {
				key, _, err := credentials.Get("testing", "lingtuai", origin)
				if err != nil || key != "sk-retained" || !strings.Contains(stderr, "凭证已保存") {
					t.Fatal("credential lost after verification failure")
				}
			}
			if mode == "save" && !strings.Contains(stderr, "保存失败") {
				t.Fatal("missing recovery hint")
			}
		})
	}
}

func TestLingtuAIBindingPendingTimeoutAndCancellation(t *testing.T) {
	for _, mode := range []string{"approved", "timeout", "cancelled", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if mode == "unknown" {
					fmt.Fprint(w, `{"code":-1,"message":"other"}`)
				} else if calls == 1 {
					fmt.Fprint(w, `{"code":-1,"message":"请先绑定apiKey"}`)
				} else {
					fmt.Fprint(w, `{"code":0,"data":{"key":"sk-approved"}}`)
				}
			}))
			defer server.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "timeout" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, time.Second)
				defer stop()
			}
			waits := 0
			key, err := waitLingtuAIBinding(ctx, lingtuai.New(core.NewClient(server.URL, "", "x-api-key", "lingtuai", "test"), "testing"), "id", "token", func(ctx context.Context) error {
				waits++
				if mode == "cancelled" {
					cancel()
				}
				if mode == "timeout" || mode == "cancelled" {
					<-ctx.Done()
					return ctx.Err()
				}
				return nil
			})
			if mode == "approved" {
				if err != nil || key != "sk-approved" || calls != 2 || waits != 1 {
					t.Fatal("pending flow failed")
				}
			} else {
				kind := map[string]string{"timeout": "timeout", "cancelled": "interrupted", "unknown": "api"}[mode]
				if err == nil || core.Classify(err).Type != kind || calls != 1 || key != "" {
					t.Fatal("unexpected wait result", err, calls)
				}
			}
		})
	}
}

func TestLingtuAIAuthorizationOrigins(t *testing.T) {
	for _, tc := range []struct{ env, api, page, want string }{
		{"production", "https://api.ailingtu.com", "", "https://app.ailingtu.com"},
		{"testing", "http://127.0.0.1:1234", "http://localhost:4321/", "http://localhost:4321"},
		{"testing", "http://127.0.0.1:1234", "", ""},
		{"production", "https://other.invalid", "", ""},
		{"production", "https://api.ailingtu.com", "http://localhost", ""},
		{"testing", "http://127.0.0.1", "https://example.invalid/path", ""},
		{"production", "https://api.ailingtu.com", "https://user@example.invalid", ""},
	} {
		got, err := lingtuAIAuthorizationOrigin(tc.env, tc.api, tc.page)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Fatal(tc, got, err)
		}
	}
}

func TestLingtuAIEnvironmentKeyAndManualFlags(t *testing.T) {
	var calls atomic.Int32
	origin := bindingSetup(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(401) })
	t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "sk-env")
	code, _, _, stderr := createInvoke(t, "login", "--system", "lingtuai", "--no-browser", "--authorization-origin", origin)
	if code != 3 || calls.Load() != 1 || !strings.Contains(stderr, "环境变量") || strings.Contains(stderr, "/binduser?") {
		t.Fatal("environment credential overridden")
	}
	for _, args := range [][]string{
		{"--manual", "--stdin", "--system", "lingtuai"},
		{"--manual", "--system", "create"},
		{"--stdin", "--system", "lingtuai", "--no-browser"},
		{"--manual", "--system", "lingtuai", "--authorization-origin", origin},
		{"--system", "lingtuai", "--login-timeout", "0s"},
		{"--system", "create", "--authorization-origin", origin},
	} {
		var out, errOut bytes.Buffer
		if code := Run(context.Background(), append([]string{"login", "--env", "testing"}, args...), strings.NewReader(""), &out, &errOut, "test"); code != 2 {
			t.Fatal("invalid combination accepted", args, code)
		}
	}
}

func TestLingtuAIExpiredCredentialPreservedUntilReplacementIsSaved(t *testing.T) {
	for _, approved := range []bool{false, true} {
		t.Run(fmt.Sprint(approved), func(t *testing.T) {
			var checks, verifies atomic.Int32
			origin := bindingSetup(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/user/info":
					verifies.Add(1)
					if r.Header.Get("x-api-key") == "sk-old" {
						w.WriteHeader(401)
						return
					}
					if r.Header.Get("x-api-key") != "sk-new" {
						t.Error("wrong verification key")
					}
					fmt.Fprint(w, `{"code":0,"data":{"id":1}}`)
				case "/v1/apiKeyBind/check":
					checks.Add(1)
					if r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
						t.Error("old key sent during pickup")
					}
					if !approved {
						fmt.Fprint(w, `{"code":-1,"message":"unrecognized error"}`)
						return
					}
					fmt.Fprint(w, `{"code":0,"data":{"key":"sk-new"}}`)
				default:
					t.Error("unexpected endpoint")
				}
			})
			if err := credentials.Set("testing", "lingtuai", origin, "sk-old"); err != nil {
				t.Fatal(err)
			}
			code, _, _, _ := createInvoke(t, "login", "--system", "lingtuai", "--authorization-origin", origin, "--no-browser", "--json")
			key, _, err := credentials.Get("testing", "lingtuai", origin)
			want := "sk-old"
			if approved {
				want = "sk-new"
			}
			if err != nil || key != want || (code == 0) != approved || checks.Load() != 1 {
				t.Fatal("replacement lost old binding or retried")
			}
		})
	}
}

func TestLingtuAILoginDeadlineStopsWithoutCreatingBinding(t *testing.T) {
	var calls atomic.Int32
	origin := bindingSetup(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/v1/apiKeyBind/check" {
			t.Error("unexpected write")
		}
		fmt.Fprint(w, `{"code":-1,"message":"请先绑定apiKey"}`)
	})
	code, _, out, stderr := createInvoke(t, "login", "--system", "lingtuai", "--authorization-origin", origin, "--no-browser", "--login-timeout", "50ms", "--json")
	if code != 7 || out != "" || calls.Load() > 1 || !strings.Contains(stderr, "未取消服务端授权") {
		t.Fatal("deadline not honored", code)
	}
	key, _, err := credentials.Get("testing", "lingtuai", origin)
	if err != nil || key != "" {
		t.Fatal("deadline saved a credential")
	}
}
