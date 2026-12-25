package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCreatorHall(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	key := "ltak_" + strings.Repeat("x", 43)
	t.Setenv("LINGTU_DEVELOPMENT_CREATE_API_KEY", key)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/agent/creator-hall" || r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("X-Organization-Id") != "" {
			t.Error("unexpected request")
		}
		switch r.URL.Query().Get("page") {
		case "0":
			io.WriteString(w, `{"state":"pending","deliveries":[{"product":"private"}],"items":[{"name":"private"}]}`)
		case "1":
			io.WriteString(w, `{"state":"enabled","productStats":{"a":{"submitted":4,"selected":2,"delivered":1,"paid":0}},"deliveries":[{"product":"stand","state":"revision","feedback":"adjust angle","note":"private"}],"items":[{"id":"a","name":"cup","coverLanguage":"英文","coverDirections":["natural"],"suggestedCount":2,"creatorGrant":"private"}]}`)
		case "2":
			w.WriteHeader(401)
		default:
			t.Error("unexpected page")
		}
	}))
	defer srv.Close()
	if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"development": {"create": {Origin: srv.URL}}}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ page, want string }{{"1", "pending"}, {"2", "cup"}, {"3", ""}, {"0", ""}} {
		var out, err bytes.Buffer
		code := Run(context.Background(), []string{"inspiration", "hall", "--page", tc.page, "--env", "development", "--json"}, strings.NewReader(""), &out, &err, "test")
		if (tc.page == "2" && (!strings.Contains(out.String(), `"delivered":1`) || !strings.Contains(out.String(), `"paid":0`) || !strings.Contains(out.String(), "adjust angle") || !strings.Contains(out.String(), "natural") || !strings.Contains(out.String(), "英文"))) || (code == 0) != (tc.want != "") || !strings.Contains(out.String(), tc.want) || strings.Contains(out.String()+err.String(), key) || strings.Contains(out.String(), "private") {
			t.Errorf("unexpected result on page %s", tc.page)
		}
	}
}

func TestCreatorWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LINGTU_CONFIG_DIR", dir)
	key := "ltak_" + strings.Repeat("x", 43)
	t.Setenv("LINGTU_DEVELOPMENT_CREATE_API_KEY", key)
	const request = "12345678-1234-4123-8123-123456789abc"
	const profile = "- **产品名称**：水杯\n\n- **目标受众**：通勤族\n- **场景限制**：仅室内。"
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("wrong auth")
		}
		switch r.URL.RequestURI() {
		case "/api/agent/creator-hall?productId=abc":
			json.NewEncoder(w).Encode(map[string]any{
				"accountId": 1, "id": "abc", "name": "cup", "creatorGrant": "private", "imageGrant": "secret", "images": []string{"photo"}, "suggestedCount": 1, "document": profile, "coverLanguage": "西班牙语", "coverDirections": []string{"natural"},
			})
		case "/api/agent/covers/hall/abc/reference-url":
			var in map[string]string
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || in["grant"] != "secret" || in["sha256"] != strings.Repeat("a", 64) {
				t.Error("unexpected reference")
			}
			io.WriteString(w, `{"url":"https://example.org/photo","expiresIn":3600,"expiresAt":"2099-01-01T00:00:00Z"}`)
		case "/api/agent/covers/hall/abc/photo?grant=secret":
			w.Header().Set("Content-Type", "image/jpeg")
			io.WriteString(w, "photo")
		case "/api/agent/covers/hall":
			posts.Add(1)
			var in struct {
				RequestID, ProductID, CreatorGrant string
				Images                             []string
			}
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || in.RequestID != request || in.ProductID != "abc" || in.CreatorGrant != "private" || len(in.Images) != 1 {
				t.Error("wrong submission")
			}
			io.WriteString(w, `{"id":"batch1"}`)
		case "/api/agent/creator-hall?requestId=" + request:
			io.WriteString(w, `{"id":"batch1","found":true}`)
		default:
			t.Error("unexpected endpoint")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"development": {"create": {Origin: srv.URL}}}}); err != nil {
		t.Fatal(err)
	}
	run := func(ok bool, input string, args ...string) string {
		t.Helper()
		var out, err bytes.Buffer
		cmd := append([]string{"inspiration", "hall", "--env", "development", "--json"}, args...)
		code := Run(context.Background(), cmd, strings.NewReader(input), &out, &err, "test")
		if (code == 0) != ok || strings.Contains(out.String()+err.String(), key) || strings.Contains(out.String(), "private") || strings.Contains(out.String(), "secret") {
			t.Fatalf("unexpected result for %v, code %d", args, code)
		}
		return out.String()
	}
	run(false, "", "product", "abc", "--image", "1", "--account-id", "2")
	run(false, "", "product", "abc", "--image", "2", "--account-id", "1")
	if !strings.Contains(run(true, "", "product", "abc", "--image", "1", "--account-id", "1"), "cGhvdG8=") {
		t.Fatal("missing image preview")
	}
	out := run(true, "", "product", "abc", "--output-dir", dir+"/photos")
	var reply struct {
		Data struct{ Binding, Document string }
	}
	if json.Unmarshal([]byte(out), &reply) != nil || len(reply.Data.Binding) != 64 {
		t.Fatal("missing binding")
	}
	refArgs := []string{"product", "abc", "--account-id", "1", "--reference-sha256", strings.Repeat("a", 64), "--binding"}
	run(false, "", append(refArgs, "stale")...)
	if !strings.Contains(run(true, "", append(refArgs, reply.Data.Binding)...), "https://example.org/photo") {
		t.Fatal("missing signed reference")
	}
	if reply.Data.Document != profile {
		t.Fatal("incomplete product document with assets")
	}
	var detail struct {
		Data struct {
			Document        string
			CoverLanguage   string
			CoverDirections []string
		}
	}
	if json.Unmarshal([]byte(run(true, "", "product", "abc")), &detail) != nil || detail.Data.Document != profile || detail.Data.CoverLanguage != "西班牙语" || strings.Join(detail.Data.CoverDirections, ",") != "natural" {
		t.Fatal("incomplete product document")
	}
	if photo, err := os.ReadFile(dir + "/photos/0.img"); err != nil || string(photo) != "photo" {
		t.Fatal("missing asset")
	}
	in := `{"binding":"` + reply.Data.Binding + `","requestId":"` + request + `","images":["YQ=="]}`
	run(false, in, "submit", "abc")
	run(false, strings.ReplaceAll(in, reply.Data.Binding, "changed"), "submit", "abc", "--confirm")
	run(false, strings.ReplaceAll(in, `"YQ=="`, `"YQ==","Yg=="`), "submit", "abc", "--confirm")
	run(true, in, "submit", "abc", "--confirm")
	if !strings.Contains(run(true, "", "receipt", request), "batch1") || posts.Load() != 1 {
		t.Fatal("unexpected posts or receipt")
	}
}
