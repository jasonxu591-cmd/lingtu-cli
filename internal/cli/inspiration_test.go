package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/testfixtures"
	"github.com/zalando/go-keyring"
)

type ideaCall struct {
	Method, Path, Auth, Operation string
	Organization                  string
	Body                          map[string]any
}

func ideaSetup(t *testing.T, handler http.HandlerFunc) (string, func() []ideaCall) {
	t.Helper()
	keyring.MockInit()
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	t.Setenv("LINGTU_TESTING_CREATE_API_KEY", "ltak_"+strings.Repeat("x", 43))
	calls := []ideaCall{}
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		if r.Method == "POST" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			json.NewDecoder(r.Body).Decode(&b)
			data, _ := json.Marshal(b)
			r.Body = io.NopCloser(bytes.NewReader(data))
		}
		mu.Lock()
		calls = append(calls, ideaCall{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), r.Header.Get("Idempotency-Key"), r.Header.Get("X-Organization-Id"), b})
		mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	conf := config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"create": {Origin: server.URL}}}}
	if err := config.Save(conf); err != nil {
		t.Fatal(err)
	}
	return server.URL, func() []ideaCall { mu.Lock(); defer mu.Unlock(); return append([]ideaCall(nil), calls...) }
}
func createInvoke(t *testing.T, args ...string) (int, map[string]any, string, string) {
	t.Helper()
	var out, err bytes.Buffer
	code := Run(context.Background(), append([]string{"--env", "testing"}, args...), strings.NewReader(""), &out, &err, "test")
	var v map[string]any
	if out.Len() > 0 && strings.Contains(out.String(), `"ok"`) {
		if e := json.Unmarshal(out.Bytes(), &v); e != nil {
			t.Fatal("stdout is not a single JSON value", out.String())
		}
	}
	return code, v, out.String(), err.String()
}
func TestInspirationDiscoveryWorkflowAndOperationIdentity(t *testing.T) {
	var examples map[string]map[string]json.RawMessage
	if err := json.Unmarshal([]byte(testfixtures.IdeaContract), &examples); err != nil {
		t.Fatal(err)
	}
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/facets":
			w.Write(examples["filters"]["application/json"])
		case "/api/agent/search":
			w.Write(examples["search"]["application/json"])
		case "/api/agent/cases/example-case":
			if r.URL.Query().Get("format") == "markdown" {
				var s string
				json.Unmarshal(examples["case"]["text/markdown"], &s)
				w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
				w.Write([]byte(s))
			} else {
				w.Write(examples["case"]["application/json"])
			}
		case "/api/cases/example-case/remakes":
			w.Write(examples["remakes"]["application/json"])
		case "/api/cases/example-case/remakes/example-remake":
			w.Write(examples["remake"]["application/json"])
		default:
			t.Errorf("unexpected call %s", r.URL.String())
			w.WriteHeader(404)
		}
	})
	code, _, _, errText := createInvoke(t, "inspiration", "filters", "--json")
	if code != 0 || errText != "" {
		t.Fatal(code, errText)
	}
	if calls()[0].Auth != "" {
		t.Fatal("public facets received a credential")
	}
	code, first, _, errText := createInvoke(t, "inspiration", "search", "--query", "前后对比案例", "--mode", "auto", "--industry", "示例行业", "--inspiration", "tk-photo", "--from", "2026-10-01", "--to", "2026-10-26", "--sort", "views", "--request-timeout", "60s", "--json")
	if code != 0 || errText != "" {
		t.Fatal(code, errText)
	}
	operation := first["data"].(map[string]any)["operation_id"].(string)
	request := calls()[1]
	if request.Body["q"] != "前后对比案例" || request.Body["page"] != "1" || request.Body["requestId"] != operation || request.Body["preference"] != "auto" || request.Body["sort"] != "views" {
		t.Fatalf("%+v", request)
	}
	if request.Body["filters"].(map[string]any)["inspiration"] != "tk-photo" {
		t.Fatal("filters not mapped")
	}
	code, second, _, _ := createInvoke(t, "inspiration", "search", "--query", "前后对比案例", "--search-id", "example-search", "--page", "2", "--json")
	if code != 0 {
		t.Fatal(code)
	}
	if second["data"].(map[string]any)["operation_id"] == operation {
		t.Fatal("pagination reused operation identity")
	}
	if calls()[2].Body["page"] != "2" || calls()[2].Body["searchId"] != "example-search" {
		t.Fatal("pagination not mapped")
	}
	// Explicit retry preserves request identity and the entire body; no implicit replay.
	retry := []string{"inspiration", "search", "--query", "前后对比案例", "--mode", "auto", "--industry", "示例行业", "--inspiration", "tk-photo", "--from", "2026-10-01", "--to", "2026-10-26", "--sort", "views", "--request-id", operation, "--json"}
	if code, _, _, _ := createInvoke(t, retry...); code != 0 {
		t.Fatal(code)
	}
	a, _ := json.Marshal(calls()[1].Body)
	b, _ := json.Marshal(calls()[3].Body)
	if !bytes.Equal(a, b) {
		t.Fatal("retry changed request")
	}
	for _, args := range [][]string{{"inspiration", "cases", "get", "example-case", "--json"}, {"inspiration", "remakes", "list", "example-case", "--json"}, {"inspiration", "remakes", "get", "example-case", "example-remake", "--json"}} {
		code, result, _, e := createInvoke(t, args...)
		if code != 0 || e != "" {
			t.Fatal(args, code, e)
		}
		if result["data"].(map[string]any)["operation_id"] == "" {
			t.Fatal("missing operation ID")
		}
		if calls()[len(calls())-1].Operation == "" {
			t.Fatal("missing Idempotency-Key")
		}
	}
	code, _, plain, e := createInvoke(t, "inspiration", "cases", "get", "example-case", "--format", "markdown", "--operation-id", "read-markdown")
	if code != 0 || !strings.HasPrefix(plain, "# ") || !strings.Contains(e, "read-markdown") {
		t.Fatal(code, plain, e)
	}
	code, md, _, e := createInvoke(t, "inspiration", "cases", "get", "example-case", "--format", "markdown", "--operation-id", "read-markdown", "--json")
	if code != 0 || e != "" || !strings.HasPrefix(md["data"].(map[string]any)["content"].(string), "# ") {
		t.Fatal(code, md, e)
	}
	if len(calls()) != 9 {
		t.Fatal("unexpected implicit requests", len(calls()))
	}
	for _, call := range calls()[1:] {
		if !strings.HasPrefix(call.Auth, "Bearer ltak_") {
			t.Fatal("missing account key")
		}
	}
}
func TestInspirationErrorsAreStructuredAndNeverReplayMeteredCalls(t *testing.T) {
	cases := []struct {
		status, exit int
		kind         string
	}{{401, 3, "authentication"}, {402, 1, "quota"}, {403, 3, "authorization"}, {409, 1, "conflict"}, {410, 1, "gone"}, {429, 1, "rate_limit"}, {503, 4, "outcome_unknown"}}
	for _, test := range cases {
		t.Run(test.kind, func(t *testing.T) {
			_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "9")
				w.WriteHeader(test.status)
				w.Write([]byte(`{"error":"private upstream text","code":"QUOTA_EXCEEDED","quota":{"metric":"agent","remaining":0,"limit":100,"resetAt":"2026-10-27T00:00:00+08:00"},"membershipUrl":"/membership"}`))
			})
			code, _, out, errText := createInvoke(t, "inspiration", "search", "--query", "清洁", "--json")
			var v map[string]any
			if json.Unmarshal([]byte(errText), &v) != nil {
				t.Fatal(errText)
			}
			e := v["error"].(map[string]any)
			if code != test.exit || out != "" || e["type"] != test.kind || e["operation_id"] == "" || len(calls()) != 1 {
				t.Fatal(code, errText, len(calls()))
			}
			if strings.Contains(errText, "private upstream text") || strings.Contains(errText, "ltak_") {
				t.Fatal("sensitive response leaked")
			}
			if test.status == 402 {
				if e["quota"].(map[string]any)["remaining"] != float64(0) {
					t.Fatal("missing quota")
				}
			}
		})
	}
}
func TestInspirationTimeoutValidationAndRegistration(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(100 * time.Millisecond):
			w.Write([]byte(`{}`))
		case <-r.Context().Done():
		}
	})
	code, _, _, errText := createInvoke(t, "inspiration", "search", "--query", "清洁", "--request-timeout", "5ms", "--json")
	if code != 4 || !strings.Contains(errText, "operation_id") || len(calls()) != 1 {
		t.Fatal(code, errText, len(calls()))
	}
	before := len(calls())
	for _, args := range [][]string{{"search", "--query", "清洁", "--from", "2026-02-30"}, {"search", "--query", "清洁", "--mode", "ai", "--page", "2"}, {"search", "--query", "清洁", "--mode", "keyword", "--page", "2"}, {"search", "--query", "清洁", "--creation-type", "实拍"}, {"search", "--query", "清洁", "--inspiration", "invented"}, {"search", "--query", "清洁", "--sort", "invented"}, {"cases", "get", "example-case", "--format", "html"}} {
		code, _, _, _ := createInvoke(t, append([]string{"inspiration"}, append(args, "--json")...)...)
		if code != 2 {
			t.Fatal(args, code)
		}
	}
	if len(calls()) != before {
		t.Fatal("invalid input called server")
	}
	code, caps, _, _ := createInvoke(t, "capabilities", "--json")
	if code != 0 {
		t.Fatal(code)
	}
	first := caps["data"].(map[string]any)["capabilities"].([]any)[0].(map[string]any)
	if first["generation"] != false || first["system"] != "create" {
		t.Fatal(first)
	}
	code, schema, _, _ := createInvoke(t, "schema", "inspiration", "search", "--json")
	if code != 0 || schema["data"].(map[string]any)["command"] != "lingtu inspiration search" {
		t.Fatal(code, schema)
	}
}

func TestInspirationSearchPagesReuseOriginalIdentity(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/agent/search" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		var input map[string]any
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		page := input["page"].(string)
		fmt.Fprintf(w, `{"items":[],"total":25,"page":%s,"pages":2}`, page)
	})
	for _, mode := range []string{"keyword", "ai"} {
		args := []string{"inspiration", "search", "--mode", mode, "--query", "清洁", "--inspiration", "xhs-photo", "--json"}
		code, result, _, stderr := createInvoke(t, args...)
		if code != 0 {
			t.Fatal(code, stderr)
		}
		id := result["data"].(map[string]any)["operation_id"].(string)
		code, result, _, stderr = createInvoke(t, append(args, "--page", "2", "--request-id", id)...)
		if code != 0 || result["data"].(map[string]any)["operation_id"] != id {
			t.Fatal(code, result, stderr)
		}
		history := calls()
		first, second := history[len(history)-2].Body, history[len(history)-1].Body
		if first["page"] != "1" || second["page"] != "2" {
			t.Fatal(first, second)
		}
		first = maps.Clone(first)
		first["page"] = second["page"]
		a, _ := json.Marshal(first)
		b, _ := json.Marshal(second)
		if !bytes.Equal(a, b) {
			t.Fatal("paging altered search conditions", string(a), string(b))
		}
	}
}
