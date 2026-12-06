package lingtuai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func TestVerifyIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		valid      bool
	}{
		{"success", `{"code":0,"data":{"id":123}}`, 200, true},
		{"unauthorized", `{}`, 401, false},
		{"business failure", `{"code":401,"data":{"id":123}}`, 200, false},
		{"null", `{"code":0,"data":null}`, 200, false},
		{"empty", `{"code":0,"data":{}}`, 200, false},
		{"missing code", `{"data":{"id":123}}`, 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != "GET" || r.URL.Path != "/v1/user/info" || r.Header.Get("x-api-key") != "test-key" {
					t.Error("wrong request")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			err := New(core.NewClient(server.URL, "test-key", "x-api-key", "lingtuai", "test"), "testing").VerifyIdentity(context.Background())
			if (err == nil) != tc.valid || calls != 1 {
				t.Fatal(err, calls)
			}
		})
	}
}

func TestDisabledKeyBusinessResponseIsAuthenticationFailure(t *testing.T) {
	for _, environment := range []string{"production", "testing"} {
		for _, code := range []int{KeyDisabledCode, -2005, -1} {
			t.Run(fmt.Sprintf("%s/%d", environment, code), func(t *testing.T) {
				calls := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					fmt.Fprintf(w, `{"code":%d,"message":"must-not-print-secret","data":{"id":123}}`, code)
				}))
				defer server.Close()
				err := New(core.NewClient(server.URL, "test-key", "x-api-key", "lingtuai", "test"), environment).VerifyIdentity(context.Background())
				if err == nil || calls != 1 {
					t.Fatal("business failure accepted or retried")
				}
				e := core.Classify(err)
				if e.UpstreamCode != code || e.Service != "lingtuai" || e.Retryable {
					t.Fatal("lost error metadata")
				}
				if strings.Contains(e.Message+e.Hint, "must-not-print-secret") {
					t.Fatal("raw response exposed")
				}
				if code == KeyDisabledCode {
					if e.Type != "authentication" || core.ExitCode(e) != 3 || !strings.Contains(e.Message, "Key 已禁用") || !strings.Contains(e.Hint, "不要重复提交原任务") {
						t.Fatal("missing disabled key recovery", e)
					}
					if strings.Contains(e.Hint, "--env testing") != (environment == "testing") {
						t.Fatal("wrong environment in recovery")
					}
				} else if e.Type != "api" || strings.Contains(e.Message, "禁用") {
					t.Fatal("unknown business code treated as disabled key")
				}
			})
		}
	}
}
