package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/zalando/go-keyring"
)

func TestMissingCredentialsOfferSourceSpecificRecovery(t *testing.T) {
	for _, env := range []string{"production", "testing"} {
		for _, system := range []string{"create", "lingtuai"} {
			for _, jsonMode := range []bool{false, true} {
				t.Run(env+"/"+system+"/"+map[bool]string{false: "text", true: "json"}[jsonMode], func(t *testing.T) {
					keyring.MockInit()
					t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
					for _, name := range []string{"LINGTU_CLI_KEY", "LINGTUAI_KEY", "LINGTU_API_KEY", "LINGTU_TESTING_CREATE_API_KEY", "LINGTU_TESTING_LINGTUAI_API_KEY"} {
						t.Setenv(name, "")
					}
					var requests atomic.Int32
					server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); w.WriteHeader(500) }))
					defer server.Close()
					if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{env: {system: {Origin: server.URL}}}}); err != nil {
						t.Fatal(err)
					}
					args := []string{"inspiration", "search", "--query", "test"}
					want := "lingtu login --system create"
					unwanted := "https://ailingtu.com/api-keys"
					if system == "lingtuai" {
						args = []string{"content", "image", "generate", "--prompt", "test"}
						want = "lingtu login --system lingtuai"
						unwanted = "auth login"
					}
					if env != "production" {
						want += " --env " + env
					}
					args = append(args, "--env", env)
					if jsonMode {
						args = append(args, "--json")
					}
					code, out, stderr := contentRun(t, args...)
					if code != 3 || out != "" || requests.Load() != 0 {
						t.Fatalf("code=%d stdout=%q requests=%d stderr=%q", code, out, requests.Load(), stderr)
					}
					if !strings.Contains(stderr, want) || strings.Contains(stderr, unwanted) {
						t.Fatalf("incorrect recovery: %s", stderr)
					}
					if system == "lingtuai" && !strings.Contains(stderr, "https://ailingtu.com/api-keys") {
						t.Fatal("missing key creation URL")
					}
					if env == "production" && strings.Contains(stderr, "--env") {
						t.Fatal("unexpected environment in production recovery")
					}
					if jsonMode {
						var reply struct {
							OK    bool       `json:"ok"`
							Error core.Error `json:"error"`
						}
						if err := json.Unmarshal([]byte(stderr), &reply); err != nil {
							t.Fatal(err)
						}
						if reply.OK || reply.Error.Type != "authentication" || reply.Error.Service != system || !strings.Contains(reply.Error.Hint, want) {
							t.Fatalf("invalid JSON recovery: %#v", reply)
						}
					}
				})
			}
		}
	}
}
