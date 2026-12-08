package cli

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
)

func TestPaijianAuthAndPublishCommands(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	key := "ltak_" + strings.Repeat("a", 43)
	t.Setenv("LINGTU_TESTING_PAIJIAN_API_KEY", key)
	var requests atomic.Int32
	var productAccountMissing atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("missing scoped credential")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/auth/me":
			if productAccountMissing.Load() {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"error":{"code":"PRODUCT_ACCOUNT_REQUIRED"}}`)
				return
			}
			fmt.Fprint(w, `{"data":{"user":{"id":"user","status":"active"}}}`)
		case "POST /api/orgs/org/publishing-plans/plan/publish":
			fmt.Fprint(w, `{"data":{"plan":{"status":"published","shareToken":"fixture"}}}`)
		case "POST /api/orgs/org/publishing-plans/plan/stop":
			fmt.Fprint(w, `{"data":{"ok":true}}`)
		default:
			t.Errorf("unexpected route: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{
		"testing": {"paijian": {Origin: server.URL}},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"auth", "status", "--system", "paijian", "--verify"}, `"verified":true`},
		{[]string{"paijian", "publish", "org", "plan"}, ""},
		{[]string{"paijian", "publish", "org", "plan", "--confirm"}, `"status":"published"`},
		{[]string{"paijian", "stop", "org", "plan"}, ""},
		{[]string{"paijian", "stop", "org", "plan", "--confirm"}, `"ok":true`},
	} {
		var out, stderr bytes.Buffer
		args := append(test.args, "--env", "testing", "--json")
		code := Run(context.Background(), args, strings.NewReader(""), &out, &stderr, "test")
		if test.want == "" {
			if code == 0 {
				t.Fatal("plan write accepted without confirmation")
			}
		} else if code != 0 || !strings.Contains(out.String(), test.want) || strings.Contains(out.String(), key) {
			t.Fatalf("%v: exit=%d output=%s error=%s", args, code, &out, &stderr)
		}
	}
	if requests.Load() != 3 {
		t.Fatalf("expected three authorized requests, got %d", requests.Load())
	}
	productAccountMissing.Store(true)
	var out, stderr bytes.Buffer
	code := Run(context.Background(), []string{"login", "--system", "paijian", "--env", "testing", "--no-browser", "--json"},
		strings.NewReader(""), &out, &stderr, "test")
	if code != 3 || !strings.Contains(stderr.String(), "请先在灵途拍剪网站完成一次统一登录") || requests.Load() != 4 {
		t.Fatalf("expected product onboarding guidance without a new device request: exit=%d error=%s", code, &stderr)
	}
}
