package credentials

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/zalando/go-keyring"
)

func TestCredentialStoreDiagnosticOmitsRawCause(t *testing.T) {
	t.Setenv("LINGTU_CLI_KEY", "")
	t.Cleanup(keyring.MockInit)
	keyring.MockInitWithError(fmt.Errorf("private backend detail: %w", syscall.Errno(1312)))
	_, _, err := Get("production", "create", "https://example.test")
	failure := core.Classify(err)
	if failure.Code != "CREDENTIAL_STORE_READ_FAILED" || failure.Stage != "credential_store_read" {
		t.Fatal(failure)
	}
	raw, err := json.Marshal(failure)
	if err != nil || strings.Contains(string(raw), "private backend detail") {
		t.Fatal("unsafe diagnostic")
	}
	if strings.Contains(string(raw), `"windows_error_code":1312`) != (runtime.GOOS == "windows") {
		t.Fatal(string(raw))
	}
}

func TestCredentialsBoundToEnvironmentSystemAndOrigin(t *testing.T) {
	keyring.MockInit()
	key := "ltak_" + strings.Repeat("x", 43)
	t.Setenv("LINGTU_CLI_KEY", "")
	t.Setenv("LINGTU_DEVELOPMENT_CREATE_API_KEY", "")
	if err := Set("production", "create", "https://one.example", key); err != nil {
		t.Fatal(err)
	}
	for _, scope := range [][3]string{{"development", "create", "https://one.example"}, {"production", "create", "https://two.example"}, {"production", "other", "https://one.example"}} {
		v, _, err := Get(scope[0], scope[1], scope[2])
		if err != nil || v != "" {
			t.Fatalf("credential escaped scope: %v", scope)
		}
	}
	t.Setenv("LINGTU_CLI_KEY", key)
	if v, _, err := Get("development", "create", "http://127.0.0.1:1234"); err != nil || v != "" {
		t.Fatal("production environment key leaked into development")
	}
	if err := Delete("production", "create", "https://one.example"); err != nil {
		t.Fatal(err)
	}
	if v, source, err := Get("production", "create", "https://one.example"); err != nil || v != key || source != "environment" {
		t.Fatal("logout unexpectedly changes environment")
	}
}

func TestIndependentSourcesAndNoLegacyEnvironment(t *testing.T) {
	keyring.MockInit()
	idea := "ltak_" + strings.Repeat("i", 43)
	t.Setenv("LINGTU_CLI_KEY", idea)
	t.Setenv("LINGTUAI_KEY", "independent-ai-key")
	t.Setenv("LINGTU_API_KEY", "must-never-be-read")
	for _, tc := range []struct{ system, key string }{{"create", idea}, {"lingtuai", "independent-ai-key"}} {
		got, source, e := Get("production", tc.system, "https://example.com")
		if e != nil || got != tc.key || source != "environment" {
			t.Fatal(tc.system, source, e)
		}
		got, _, e = Get("testing", tc.system, "http://127.0.0.1:1234")
		if e != nil || got != "" {
			t.Fatal("production credential leaked", tc.system, e)
		}
	}
	t.Setenv("LINGTU_CLI_KEY", "")
	t.Setenv("LINGTUAI_KEY", "")
	for _, system := range []string{"create", "lingtuai"} {
		got, _, e := Get("production", system, "https://example.com")
		if e != nil || got != "" {
			t.Fatal("legacy credential used", system, e)
		}
	}
	if ValidateSystem("lingtuai", "injected\nheader") == nil {
		t.Fatal("invalid header accepted")
	}
	if ValidateSystem("create", "independent-ai-key") == nil {
		t.Fatal("idea format weakened")
	}
}

func TestPastedInputAndDiagnostics(t *testing.T) {
	for _, raw := range []string{"sk-test_key", "  sk-test_key\r\n", "\x1b[200~sk-test_key\x1b[201~"} {
		got, err := ParseInput("lingtuai", raw)
		if err != nil || got != "sk-test_key" {
			t.Fatal("valid paste rejected", err)
		}
	}
	for _, tc := range []struct{ raw, hint string }{
		{"sk-secret\x1b[201~", "终端控制序列"},
		{"sk-secret\nsecond-line", "换行"},
		{"Bearer sk-secret", "空格"},
		{"sk-\u200bsecret", "不可见字符"},
	} {
		_, err := ParseInput("lingtuai", tc.raw)
		if err == nil || !strings.Contains(err.Error(), tc.hint) || strings.Contains(err.Error(), "secret") {
			t.Fatal("missing safe diagnostic", err)
		}
	}
}

func TestCreateDoesNotReadRetiredCredentials(t *testing.T) {
	keyring.MockInit()
	t.Setenv("LINGTU_CLI_KEY", "")
	t.Setenv("LINGTU_TESTING_CREATE_API_KEY", "")
	key := "ltak_" + strings.Repeat("o", 43)
	origin := "https://create.ailingtu.cn"
	if err := keyring.Set("lingtu-cli", account("testing", "idea", origin), key); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LINGTU_TESTING_IDEA_API_KEY", key)
	got, _, err := Get("testing", "create", origin)
	if err != nil || got != "" {
		t.Fatal("retired credential read", err)
	}
	if _, _, err := Get("testing", "idea", origin); err == nil {
		t.Fatal("retired system accepted")
	}
	if err := Set("testing", "create", origin, key); err != nil {
		t.Fatal(err)
	}
	got, _, err = Get("testing", "create", origin)
	if err != nil || got != key {
		t.Fatal("new credential unavailable", err)
	}
}
