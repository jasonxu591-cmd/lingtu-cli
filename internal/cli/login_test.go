package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"net/http"
	"strings"
	"testing"
)

func TestLoginSelectionLeavesSecretUnread(t *testing.T) {
	for _, pair := range [][2]string{{"1", "lingtuai"}, {"2", "lingtuzaowu"}, {"audio", "audio"}, {"create", "create"}, {"lingtuai\r", "lingtuai"}} {
		in := strings.NewReader(pair[0] + "\nsecret\n")
		got, err := readLoginSelection(in)
		if err != nil || got != pair[1] || in.Len() != len("secret\n") {
			t.Fatalf("selection %q: %q, %v, remaining %d", pair[0], got, err, in.Len())
		}
	}
	for _, input := range []string{"q\n", "3\n", "4\n", "", strings.Repeat("x", 65)} {
		if _, err := readLoginSelection(strings.NewReader(input)); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}

func TestLoginWizardNoninteractiveAndKeyImport(t *testing.T) {
	origin, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/user/info" || r.Header.Get("x-api-key") != "test-only-independent-key" || r.Header.Get("Authorization") != "" {
			t.Error("wrong verification request")
		}
		fmt.Fprint(w, `{"code":0,"data":{"id":123,"apiKey":"must-not-be-exposed"}}`)
	})
	conf := config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"lingtuai": {Origin: origin}}}}
	if err := config.Save(conf); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"login"}, {"login", "--json"}, {"login", "--stdin"}, {"login", "--system", "other"}, {"login", "--system", "lingtuai", "--stdin", "--no-browser"}} {
		var out, stderr bytes.Buffer
		if Run(context.Background(), args, strings.NewReader(""), &out, &stderr, "test") == 0 {
			t.Fatal("accepted", args)
		}
	}
	secret := "test-only-independent-key"
	var out, stderr bytes.Buffer
	code := Run(context.Background(), []string{"login", "--env", "testing", "--system", "lingtuai", "--stdin", "--json"}, strings.NewReader(secret), &out, &stderr, "test")
	if code != 0 || !strings.Contains(out.String(), `"verified":true`) || strings.Contains(out.String()+stderr.String(), secret) {
		t.Fatal(code, out.String(), stderr.String())
	}
	if strings.Contains(out.String(), "must-not-be-exposed") {
		t.Fatal("private payload exposed")
	}
	if len(calls()) != 1 {
		t.Fatal("expected one identity request", calls())
	}
}

func TestLoginWizardUsesExistingBrowserAuthorization(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/auth/status" {
			t.Error("unexpected endpoint", r.URL.Path)
		}
		fmt.Fprint(w, `{"verified":true}`)
	})
	code, _, _, stderr := createInvoke(t, "login", "--system", "create", "--no-browser", "--json")
	if code != 0 || len(calls()) != 1 {
		t.Fatal(code, stderr, calls())
	}
}

func TestLoginVerificationFailureKeepsKeyAndReturnsJSONHint(t *testing.T) {
	origin, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"lingtuai": {Origin: origin}}}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "")
	var out, stderr bytes.Buffer
	code := Run(context.Background(), []string{"login", "--system", "lingtuai", "--env", "testing", "--stdin", "--json"}, strings.NewReader("sk-saved-test"), &out, &stderr, "test")
	if code != 3 || out.Len() != 0 || len(calls()) != 1 {
		t.Fatal(code, out.String(), stderr.String())
	}
	var reply struct {
		Error struct {
			Hint string `json:"hint"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stderr.Bytes(), &reply); err != nil || !strings.Contains(reply.Error.Hint, "--env testing") || strings.Contains(stderr.String(), "sk-saved-test") {
		t.Fatal("unsafe or unstructured failure", err, stderr.String())
	}
	key, _, err := credentials.Get("testing", "lingtuai", origin)
	if err != nil || key != "sk-saved-test" {
		t.Fatal("saved key lost", err)
	}
}

func TestLoginDoesNotVerifyAnEnvironmentKeyInsteadOfImportedKey(t *testing.T) {
	ideaSetup(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "sk-environment")
	var out, stderr bytes.Buffer
	code := Run(context.Background(), []string{"login", "--system", "lingtuai", "--env", "testing", "--stdin", "--json"}, strings.NewReader("sk-new-input"), &out, &stderr, "test")
	if code != 2 || !strings.Contains(stderr.String(), "环境变量优先") || strings.Contains(stderr.String(), "sk-environment") {
		t.Fatal(code, stderr.String())
	}
}

func TestUnifiedApplicationSelectionDoesNotConsumeNextLine(t *testing.T) {
	for _, pair := range [][2]string{{"1", "create"}, {"2", "audio"}, {"create", "create"}, {"audio", "audio"}} {
		in := strings.NewReader(pair[0] + "\nremaining\n")
		got, err := readUnifiedAppSelection(in)
		if err != nil || got != pair[1] || in.Len() != len("remaining\n") {
			t.Fatal(pair, got, err, in.Len())
		}
	}
	for _, input := range []string{"3\n", "q\n", "lingtuai\n"} {
		if _, err := readUnifiedAppSelection(strings.NewReader(input)); err == nil {
			t.Fatal("accepted", input)
		}
	}
}
