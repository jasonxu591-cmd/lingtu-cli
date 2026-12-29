package cli

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"syscall"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/zalando/go-keyring"
)

func TestBrowserAuthorizationPersistsCredentialWithoutExposingProofOrKey(t *testing.T) {
	credential := "ltak_" + strings.Repeat("z", 43)
	deviceCode := strings.Repeat("d", 43)
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/agent/auth":
			fmt.Fprint(w, `{"accountOrigin":"https://login.lingtuzaowu.com","deviceAuthorization":true}`)
		case "/api/agent/auth/login":
			fmt.Fprintf(w, `{"deviceCode":%q,"userCode":"ABCD-2345","verificationUrl":"https://login.lingtuzaowu.com/account/cli/authorize?code=ABCD-2345","expiresIn":30,"interval":5}`, deviceCode)
		case "/api/agent/auth/poll":
			fmt.Fprintf(w, `{"state":"approved","credential":%q}`, credential)
		case "/api/agent/auth/complete":
			fmt.Fprint(w, `{"state":"completed"}`)
		case "/api/agent/cases/original-hoodie-case":
			if r.Header.Get("Authorization") != "Bearer "+credential || r.URL.Query().Get("format") != "markdown" {
				t.Error("original case not read with stored credential")
			}
			w.Header().Set("Content-Type", "text/markdown")
			fmt.Fprint(w, "# Original hoodie case\n\nOriginal layout and caption")
		case "/api/agent/auth/status":
			if r.Header.Get("Authorization") != "Bearer "+credential {
				t.Error("wrong stored credential")
			}
			fmt.Fprint(w, `{"verified":true,"compute":{"state":"authorization_required"}}`)
		default:
			t.Error("unexpected endpoint", r.URL.Path)
		}
	})
	t.Setenv("LINGTU_TESTING_CREATE_API_KEY", "")
	code, result, out, stderr := createInvoke(t, "auth", "login", "--system", "create", "--no-browser", "--device-name", "WorkBuddy", "--json")
	if code != 0 || result["data"].(map[string]any)["verified"] != true {
		t.Fatal(code, result, stderr)
	}
	records := calls()
	if len(records) != 5 {
		t.Fatal("unexpected calls", records)
	}
	verifier := records[2].Body["verifier"].(string)
	hash := sha256.Sum256([]byte(verifier))
	if records[1].Body["challenge"] != base64.RawURLEncoding.EncodeToString(hash[:]) {
		t.Fatal("proof binding missing")
	}
	code, verified, verifyOut, verifyErr := createInvoke(t, "auth", "status", "--system", "create", "--verify", "--json")
	if code != 0 || verified["data"].(map[string]any)["verified"] != true || verified["data"].(map[string]any)["source"] != "keychain" {
		t.Fatal(code, verifyErr)
	}
	code, original, caseOut, caseErr := createInvoke(t, "inspiration", "cases", "get", "original-hoodie-case", "--format", "markdown", "--operation-id", "resume-original-case", "--json")
	if code != 0 || !strings.Contains(original["data"].(map[string]any)["content"].(string), "Original layout and caption") {
		t.Fatal(code, caseErr)
	}
	if len(calls()) != 7 || calls()[6].Operation != "resume-original-case" {
		t.Fatal("case recovery duplicated or lost original operation", calls())
	}
	out += verifyOut + caseOut
	stderr += verifyErr + caseErr
	for _, secret := range []string{credential, deviceCode, verifier} {
		if strings.Contains(out+stderr, secret) {
			t.Fatal("secret leaked")
		}
	}
}
func TestVerifiedStatusIsReadOnlyIdentityCheck(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/agent/auth/status" {
			t.Error("paid or unexpected call")
		}
		fmt.Fprint(w, `{"verified":true,"system":"idea"}`)
	})
	code, result, _, stderr := createInvoke(t, "auth", "status", "--system", "create", "--verify", "--json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	if len(calls()) != 1 {
		t.Fatal("request replayed")
	}
	data := result["data"].(map[string]any)
	if data["system"] != "create" || data["source"] != "environment" {
		t.Fatal(data)
	}
}

func TestCredentialReadFailureStopsBeforeBrowserAuthorization(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected HTTP request", r.URL.Path)
	})
	t.Setenv("LINGTU_TESTING_CREATE_API_KEY", "")
	t.Cleanup(keyring.MockInit)
	keyring.MockInitWithError(fmt.Errorf("private backend detail: %w", syscall.Errno(5)))
	code, _, out, stderr := createInvoke(t, "login", "--system", "create", "--no-browser", "--json")
	if code != 3 || len(calls()) != 0 || out != "" || !strings.Contains(stderr, "CREDENTIAL_STORE_READ_FAILED") || strings.Contains(stderr, "private backend detail") {
		t.Fatal(code, out, stderr)
	}
	keyring.MockInit()
	code, _, _, stderr = createInvoke(t, "auth", "status", "--system", "create", "--verify", "--json")
	if code != 3 || len(calls()) != 0 || !strings.Contains(stderr, "CREDENTIAL_NOT_CONFIGURED") {
		t.Fatal(code, stderr)
	}
}

func TestApprovedDeviceCredentialWriteFailure(t *testing.T) {
	t.Cleanup(keyring.MockInit)
	keyring.MockInitWithError(fmt.Errorf("private backend detail: %w", syscall.Errno(5)))
	app := App{Environment: "testing", System: "create"}
	secret := "ltak_" + strings.Repeat("z", 43)
	failure := core.Classify(app.saveDeviceCredential("https://example.test", secret))
	if failure.Type != "config" || failure.Code != "CREDENTIAL_STORE_WRITE_FAILED" || failure.Stage != "credential_store_write" ||
		!strings.Contains(failure.Message, "网页已确认") || !strings.Contains(failure.Hint, "lingtu login --system create --env testing --json") {
		t.Fatal(failure)
	}
	if strings.Contains(failure.Message+failure.Hint, secret) || strings.Contains(failure.Message+failure.Hint, "private backend detail") {
		t.Fatal("unsafe diagnostic")
	}
}

func TestRetiredAudioAuthorization(t *testing.T) {
	audioSetup(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request", r.URL.Path) })
	for _, args := range [][]string{
		{"login", "--system", "audio"}, {"auth", "login", "--system", "audio"}, {"auth", "import", "--system", "audio", "--stdin"},
		{"login", "--systems", "create,audio"}, {"auth", "status", "--system", "audio", "--verify"}, {"login", "--system", "audio", "--reuse-from", "create"},
		{"status", "--system", "audio"}, {"balance", "--system", "audio"},
	} {
		if code, _, _, _ := createInvoke(t, append(args, "--json")...); code == 0 {
			t.Fatal(args)
		}
	}
}
