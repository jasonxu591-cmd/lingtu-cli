package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
	"github.com/zalando/go-keyring"
)

// fixtureGenerator is test infrastructure only; no fake backend ships in CLI.
type fixtureGenerator struct {
	http             *core.Client
	env, system, cap string
}

func (f fixtureGenerator) Submit(ctx context.Context, cap string, g tasks.Generation) (tasks.Task, error) {
	var v struct {
		ID string `json:"id"`
	}
	if err := f.http.JSON(ctx, "POST", "/generate", map[string]any{"prompt": g.Prompt, "model": g.Model}, &v); err != nil {
		return tasks.Task{}, err
	}
	r := tasks.Reference{Environment: f.env, System: f.system, Capability: cap, Origin: f.http.Origin, ID: v.ID, Count: g.Count}
	return tasks.Task{Ref: r.Encode(), ID: v.ID, System: f.system, Capability: cap, Status: "queued"}, nil
}
func (f fixtureGenerator) Get(ctx context.Context, r tasks.Reference) (tasks.Task, error) {
	var v struct {
		Status string `json:"status"`
	}
	if err := f.http.JSON(ctx, "GET", "/tasks/"+r.ID, nil, &v); err != nil {
		return tasks.Task{}, err
	}
	return tasks.Task{Ref: r.Encode(), ID: r.ID, System: f.system, Capability: r.Capability, Status: v.Status}, nil
}
func TestGenerationFrameworkWithMultipleCapabilitiesAndSystems(t *testing.T) {
	keyring.MockInit()
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	key := "ltak_" + strings.Repeat("x", 43)
	t.Setenv("LINGTU_TESTING_STUDIO_API_KEY", key)
	t.Setenv("LINGTU_TESTING_OTHER_API_KEY", key)
	var submissions, queries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("missing user credential")
		}
		if r.Method == "POST" {
			submissions.Add(1)
			w.Write([]byte(`{"id":"same-id"}`))
		} else {
			queries.Add(1)
			w.Write([]byte(`{"status":"succeeded"}`))
		}
	}))
	defer server.Close()
	conf := config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"studio": {Origin: server.URL}, "other": {Origin: server.URL}}}}
	if err := config.Save(conf); err != nil {
		t.Fatal(err)
	}
	capabilities := []Capability{}
	for _, pair := range [][2]string{{"voice", "studio"}, {"video", "studio"}, {"image", "other"}} {
		system := pair[1]
		capabilities = append(capabilities, Capability{Name: pair[0], System: system, New: func(client *core.Client, env, organization string) tasks.Generator {
			return fixtureGenerator{http: client, env: env, system: system}
		}})
	}
	invoke := func(args ...string) (int, map[string]any, string) {
		var out, err bytes.Buffer
		a := New(strings.NewReader(""), &out, &err, "test")
		a.Capabilities = capabilities
		code := a.Run(context.Background(), append([]string{"--env", "testing", "--json"}, args...))
		var v map[string]any
		if out.Len() > 0 && json.Unmarshal(out.Bytes(), &v) != nil {
			t.Fatalf("stdout is not one JSON result: %s", out.String())
		}
		return code, v, err.String()
	}
	refs := []string{}
	code, _, errText := invoke("voice", "generate", "--prompt", "hello", "--model", "explicit-model", "--dry-run")
	if code != 0 || errText != "" || submissions.Load() != 0 {
		t.Fatal("dry run made a request", code, errText)
	}
	for _, cap := range []string{"voice", "video", "image"} {
		code, out, err := invoke(cap, "generate", "--prompt", "hello", "--model", "explicit-model")
		if code != 0 || err != "" {
			t.Fatal(code, err)
		}
		data := out["data"].(map[string]any)
		refs = append(refs, data["ref"].(string))
	}
	if refs[0] == refs[1] || refs[0] == refs[2] {
		t.Fatal("task references collide across capabilities/systems")
	}
	code, out, err := invoke("voice", "tasks", "wait", refs[0], "--timeout", "1s")
	if code != 0 || err != "" || out["data"].(map[string]any)["status"] != "succeeded" {
		t.Fatal(code, out, err)
	}
	code, _, _ = invoke("video", "tasks", "get", refs[0])
	if code != 2 {
		t.Fatal("accepted wrong capability", code)
	}
	if submissions.Load() != 3 || queries.Load() != 1 {
		t.Fatal("unexpected request replay", submissions.Load(), queries.Load())
	}
}
func TestPublicCLIAndAuthDoNotClaimVerification(t *testing.T) {
	keyring.MockInit()
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	t.Setenv("LINGTU_STUDIO_KEY", "ltak_"+strings.Repeat("x", 43))
	conf := config.Config{Schema: 1, Environments: map[string]map[string]config.System{"production": {"studio": {Origin: "https://api.example.com"}}}}
	if err := config.Save(conf); err != nil {
		t.Fatal(err)
	}
	var out, err bytes.Buffer
	code := Run(context.Background(), []string{"auth", "status", "--system", "studio", "--json"}, strings.NewReader(""), &out, &err, "test")
	if code != 0 || !strings.Contains(out.String(), `"verified":false`) || strings.Contains(out.String(), "ltak_") {
		t.Fatal(code, out.String(), err.String())
	}
	for _, args := range [][]string{{"capabilities", "--json"}, {"schema", "auth", "import", "--json"}, {"skills", "list", "--json"}, {"doctor", "--json"}} {
		out.Reset()
		err.Reset()
		if code = Run(context.Background(), args, strings.NewReader(""), &out, &err, "test"); code != 0 {
			t.Fatal(args, code, err.String())
		}
		var v any
		if json.Unmarshal(out.Bytes(), &v) != nil {
			t.Fatal(out.String())
		}
	}
	out.Reset()
	err.Reset()
	code = Run(context.Background(), []string{"config", "set", "--system", "studio", "--origin", "http://example.com", "--json"}, strings.NewReader(""), &out, &err, "test")
	if code != 2 || out.Len() != 0 || !strings.Contains(err.String(), `"ok":false`) {
		t.Fatal(code, out.String(), err.String())
	}
	out.Reset()
	err.Reset()
	code = Run(context.Background(), []string{"unknown-command", "--json"}, strings.NewReader(""), &out, &err, "test")
	if code != 2 || out.Len() != 0 || !json.Valid(err.Bytes()) {
		t.Fatal("unknown command JSON contract", code, out.String(), err.String())
	}
}

func TestErrorHintPrintedOnceInHumanOutput(t *testing.T) {
	keyring.MockInit()
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	var out, errBuf bytes.Buffer
	// Missing credentials error includes a login hint; verify it is printed exactly once.
	code := Run(context.Background(), []string{"balance", "--system", "create"}, strings.NewReader(""), &out, &errBuf, "test")
	if code == 0 {
		t.Fatal("expected non-zero exit code for missing credentials")
	}
	if count := strings.Count(errBuf.String(), "lingtu login"); count != 1 {
		t.Fatalf("expected hint printed once, got %d occurrences in:\n%s", count, errBuf.String())
	}
}
