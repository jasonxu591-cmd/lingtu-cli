package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
)

func TestStatusAggregatesWithoutNetworkAndVerifiesExplicitly(t *testing.T) {
	failAI := false
	origin, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/agent/auth/status":
			fmt.Fprint(w, `{"verified":true}`)
		case "/api/credits/status":
			fmt.Fprint(w, `{"state":"needs-authorization"}`)
		case "/api/v1/account/balance":
			fmt.Fprint(w, `{"data":{"points":0,"sharedCredits":{"status":"unauthorized","availableUnits":null}}}`)
		case "/v1/user/info":
			if r.Header.Get("x-api-key") != "sk-test" || r.Header.Get("Authorization") != "" {
				t.Error("wrong authentication header")
			}
			if failAI {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{"id":1,"apiKey":"private-payload"}}`)
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	})
	conf := config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"create": {Origin: origin}, "lingtuai": {Origin: origin}, "audio": {Origin: origin}, "link2": {Origin: origin}}}}
	if err := config.Save(conf); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "")
	if err := credentials.Set("testing", "lingtuai", origin, "sk-test"); err != nil {
		t.Fatal(err)
	}
	if err := credentials.Set("testing", "audio", origin, "ltak_"+strings.Repeat("a", 43)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LINGTU_TESTING_LINK2_API_KEY", "ltak_"+strings.Repeat("n", 43))
	invoke := func(extra ...string) struct {
		Ready    bool            `json:"ready"`
		Products []accountStatus `json:"products"`
	} {
		t.Helper()
		var out, stderr bytes.Buffer
		args := append([]string{"status", "--env", "testing", "--json"}, extra...)
		if code := Run(context.Background(), args, strings.NewReader(""), &out, &stderr, "test"); code != 0 {
			t.Fatal(code, stderr.String())
		}
		var reply struct {
			Data struct {
				Ready    bool            `json:"ready"`
				Products []accountStatus `json:"products"`
			} `json:"data"`
		}
		if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String()+stderr.String(), "sk-test") || strings.Contains(out.String(), "private-payload") {
			t.Fatal("credential or user payload leaked")
		}
		return reply.Data
	}
	local := invoke()
	if len(calls()) != 0 || len(local.Products) != 4 || !local.Ready || local.Products[1].Verified {
		t.Fatal("local status made claims or requests", local)
	}
	checked := invoke("--verify")
	if len(calls()) != 4 || !checked.Ready || !checked.Products[0].Verified || !checked.Products[1].Verified || !checked.Products[3].Verified {
		t.Fatal(checked, calls())
	}
	var textOut, textErr bytes.Buffer
	if code := Run(context.Background(), []string{"status", "--env", "testing", "--verify"}, strings.NewReader(""), &textOut, &textErr, "test"); code != 0 {
		t.Fatal(code, textErr.String())
	}
	if !strings.Contains(textOut.String(), "算力扣费：未授权，请前往声音大师网页完成授权") || strings.Contains(textOut.String(), "Audio网页") {
		t.Fatalf("unexpected spend authorization copy:\n%s", textOut.String())
	}
	failAI = true
	failed := invoke("--system", "lingtuai", "--verify")
	if failed.Ready || failed.Products[0].Verified || !failed.Products[0].Configured || failed.Products[0].Error.Type != "authentication" {
		t.Fatal(failed)
	}
	if key, _, err := credentials.Get("testing", "lingtuai", origin); err != nil || key != "sk-test" {
		t.Fatal("failed verification removed credential")
	}
}

func TestStatusLegacyOriginAndUnconfiguredEnvironment(t *testing.T) {
	ideaSetup(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected network") })
	conf := config.Config{Schema: 1, Environments: map[string]map[string]config.System{"production": {"create": {Origin: "https://idea.link2.cn"}}}}
	if err := config.Save(conf); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LINGTU_CLI_KEY", "")
	var out, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"status", "--system", "create"}, strings.NewReader(""), &out, &stderr, "test"); code != 0 || !strings.Contains(out.String(), "旧地址") || !strings.Contains(out.String(), "未登录") {
		t.Fatal(code, out.String(), stderr.String())
	}
	unchanged, err := config.Load()
	if err != nil || unchanged.Environments["production"]["create"].Origin != "https://idea.link2.cn" {
		t.Fatal("status silently changed origin")
	}
}
