package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"net/http"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
)

func selectFixtureWorkspace(t *testing.T, id string) {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.Environments["testing"]["create"]
	s.Organization = id
	cfg.Environments["testing"]["create"] = s
	if err = config.Save(cfg); err != nil {
		t.Fatal(err)
	}
}
func TestWorkspaceSwitchValidatesMembershipAndPreservesEnvironmentAndOrigin(t *testing.T) {
	origin, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/organizations":
			if r.Header.Get("X-Organization-Id") != "" {
				t.Error("listing inherited stale selection")
			}
			fmt.Fprint(w, `{"activeId":"org-a","items":[{"id":"org-a","name":"个人工作区","status":"active","role":"owner"},{"id":"org-b","name":"公司团队","status":"active","role":"member"}]}`)
		case "/api/organizations/org-b/wallet":
			if r.Header.Get("X-Organization-Id") != "org-b" {
				t.Error("wallet not scoped")
			}
			fmt.Fprint(w, `{"available":"123.4","frozen":"3.0"}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	selectFixtureWorkspace(t, "revoked-org")
	if code, _, _, err := createInvoke(t, "inspiration", "workspace", "list", "--json"); code != 0 {
		t.Fatal(code, err)
	}
	if code, _, _, _ := createInvoke(t, "inspiration", "workspace", "use", "unknown", "--json"); code == 0 {
		t.Fatal("unknown membership accepted")
	}
	cfg, _ := config.Load()
	if cfg.Environments["testing"]["create"].Organization != "revoked-org" {
		t.Fatal("failed selection persisted")
	}
	code, result, _, err := createInvoke(t, "inspiration", "workspace", "use", "org-b", "--json")
	if code != 0 {
		t.Fatal(code, err)
	}
	if result["data"].(map[string]any)["wallet"].(map[string]any)["available"] != "123.4" {
		t.Fatal(result)
	}
	cfg, _ = config.Load()
	s := cfg.Environments["testing"]["create"]
	if s.Origin != origin || s.Organization != "org-b" || cfg.Environments["production"] != nil {
		t.Fatal(cfg)
	}
	if code, _, _, err := createInvoke(t, "inspiration", "workspace", "current", "--json"); code != 0 {
		t.Fatal(code, err)
	}
	for _, call := range calls() {
		if call.Method != "GET" {
			t.Fatal("workspace switch mutated remote state", call)
		}
	}
}
func TestCreationPreflightStopsUnsafeSubmissions(t *testing.T) {
	for _, tc := range []struct {
		name, selection, response string
		status                    int
		calls                     int
	}{
		{"no available workspace", "", `{"items":[]}`, 200, 1},
		{"wrong workspace", "org-a", `{"organizationId":"org-b","organizationName":"Other","availableCredits":"900.0","estimatedCredits":"10.0"}`, 200, 1},
		{"insufficient balance", "org-a", `{"organizationId":"org-a","organizationName":"Team","availableCredits":"2.9","estimatedCredits":"10.0"}`, 200, 1},
		{"over budget", "org-a", `{"organizationId":"org-a","organizationName":"Team","availableCredits":"900.0","estimatedCredits":"10.1"}`, 200, 1},
		{"missing balance", "org-a", `{"organizationId":"org-a","organizationName":"Team","estimatedCredits":"10.0"}`, 200, 1},
		{"backend not upgraded", "org-a", `{"error":"not found"}`, 404, 1},
		{"revoked membership", "org-a", `{"error":"forbidden"}`, 403, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/agent/creation/preview" && !(tc.selection == "" && r.URL.Path == "/api/organizations") {
					t.Error("unsafe paid POST", r.URL.Path)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.response)
			})
			selectFixtureWorkspace(t, tc.selection)
			code, _, _, _ := createInvoke(t, "inspiration", "extract", "submit", "https://www.tiktok.com/@fixture/photo/123", "--json")
			if code == 0 || len(calls()) != tc.calls {
				t.Fatal(code, calls())
			}
		})
	}
}
func TestCreationPinsWorkspaceAndPriceAcrossSelectionChanges(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":%q,"kind":"tiktok","state":"processing","billingState":"held","priceCredits":"10.0"}`, id)
	})
	selectFixtureWorkspace(t, "")
	code, result, _, stderr := createInvoke(t, "inspiration", "extract", "submit", "https://www.tiktok.com/@fixture/photo/123", "--request-id", id, "--max-credits", "20", "--organization", "org-a", "--json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	var event struct {
		Event string `json:"event"`
	}
	if json.Unmarshal([]byte(stderr), &event) != nil || event.Event != "billing_preview" {
		t.Fatal(stderr)
	}
	ref := result["data"].(map[string]any)["ref"].(string)
	r, err := tasks.Decode(ref)
	if err != nil || r.Organization != "org-a" {
		t.Fatal(r, err)
	}
	cfg, _ := config.Load()
	if cfg.Environments["testing"]["create"].Organization != "" {
		t.Fatal("one-shot organization persisted")
	}
	selectFixtureWorkspace(t, "org-b")
	if code, _, _, err := createInvoke(t, "inspiration", "tasks", "get", ref, "--organization", "org-c", "--json"); code != 0 {
		t.Fatal(code, err)
	}
	got := calls()
	if len(got) != 3 || got[1].Body["maxCredits"] != "10.0" {
		t.Fatal(got)
	}
	for _, call := range got {
		if call.Organization != "org-a" {
			t.Fatal("workspace changed", call)
		}
	}
	if !strings.Contains(stderr, "公司团队") {
		t.Fatal("billing organization missing", stderr)
	}
}

func TestWorkspaceMenuChoiceAndCancel(t *testing.T) {
	items := []create.Workspace{{ID: "org-a", Name: "个人", Status: "active"}, {ID: "org-b", Name: "公司", Status: "active"}}
	for _, tc := range []struct {
		input, want string
		failed      bool
	}{{"2\nnext\n", "org-b", false}, {"bad\n0\n3\n1\n", "org-a", false}, {"q\n", "", true}, {"", "", true}} {
		in := strings.NewReader(tc.input)
		var out bytes.Buffer
		got, err := readWorkspaceChoice(in, &out, items)
		if (err != nil) != tc.failed || got != tc.want {
			t.Fatal(tc, got, err)
		}
		if !strings.Contains(out.String(), "1. ") || !strings.Contains(out.String(), "2. ") {
			t.Fatal(out.String())
		}
		if strings.Contains(tc.input, "next") && in.Len() != len("next\n") {
			t.Fatal("consumed later input")
		}
	}
}
func TestWorkspaceAutomaticSelectionAndAliases(t *testing.T) {
	for _, args := range [][]string{{"switch"}, {"workspace"}, {"workspace", "use"}, {"inspiration", "workspace", "use"}} {
		t.Run(strings.Join(args, "/"), func(t *testing.T) {
			_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/organizations" {
					fmt.Fprint(w, `{"items":[{"id":"disabled","name":"停用","status":"paused"},{"id":"org-b","name":"公司","status":"active"}]}`)
					return
				}
				if r.URL.Path != "/api/organizations/org-b/wallet" || r.Header.Get("X-Organization-Id") != "org-b" {
					t.Error(r.URL.Path, r.Header)
				}
				fmt.Fprint(w, `{"available":"123.4","frozen":"0.0"}`)
			})
			code, _, _, err := createInvoke(t, append(args, "--json")...)
			if code != 0 {
				t.Fatal(code, err)
			}
			cfg, _ := config.Load()
			if cfg.Environments["testing"]["create"].Organization != "org-b" || len(calls()) != 2 {
				t.Fatal(cfg, calls())
			}
		})
	}
}
func TestMultipleWorkspacesNeverPromptOrGuessInJSON(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"items":[{"id":"org-a","name":"个人","status":"active"},{"id":"org-b","name":"公司","status":"active"}]}`)
	})
	selectFixtureWorkspace(t, "org-a")
	code, _, _, stderr := createInvoke(t, "switch", "--json")
	if code == 0 || !strings.Contains(stderr, "交互终端") || len(calls()) != 1 {
		t.Fatal(code, stderr, calls())
	}
	cfg, _ := config.Load()
	if cfg.Environments["testing"]["create"].Organization != "org-a" {
		t.Fatal("failed menu changed selection")
	}
}
func TestFirstCreationAutomaticallySelectsOnlyActiveWorkspace(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/organizations":
			fmt.Fprint(w, `{"items":[{"id":"org-a","name":"公司","status":"active"}]}`)
		case "/api/organizations/org-a/wallet":
			fmt.Fprint(w, `{"available":"900.0","frozen":"0.0"}`)
		default:
			fmt.Fprintf(w, `{"id":%q,"kind":"tiktok","state":"processing","priceCredits":"10.0","billingState":"held"}`, id)
		}
	})
	selectFixtureWorkspace(t, "")
	code, result, _, stderr := createInvoke(t, "inspiration", "extract", "submit", "https://www.tiktok.com/@fixture/photo/123", "--request-id", id, "--json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	cfg, _ := config.Load()
	if cfg.Environments["testing"]["create"].Organization != "org-a" {
		t.Fatal(cfg)
	}
	ref, _ := tasks.Decode(result["data"].(map[string]any)["ref"].(string))
	if ref.Organization != "org-a" {
		t.Fatal(ref)
	}
	refs, _ := tasks.List("testing")
	if len(refs) != 1 {
		t.Fatal("duplicate unbound reference", refs)
	}
	got := calls()
	if len(got) != 4 || got[2].Path != "/api/agent/creation/preview" || got[3].Path != "/api/agent/creation/tasks" {
		t.Fatal(got)
	}
}
