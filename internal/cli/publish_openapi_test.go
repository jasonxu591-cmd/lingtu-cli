package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
)

func TestPublicAPICatalogCommands(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "test-key")
	if len(lingtuai.PublicOperations) != 52 {
		t.Fatal("review the official catalog and update its coverage baseline")
	}
	file := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(file, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, op := range lingtuai.PublicOperations {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != op.Method || r.URL.Path != op.Path || r.Header.Get("x-api-key") != "test-key" {
					t.Error("unexpected endpoint or missing credential")
				}
				switch {
				case op.Multipart:
					if err := r.ParseMultipartForm(1 << 20); err != nil {
						t.Error(err)
						return
					}
					if r.FormValue("creatorId") != "creator" || len(r.MultipartForm.File["file"]) != 1 {
						t.Error("missing creator or image")
					}
				case op.Method == "GET":
					for _, key := range op.Required {
						if !r.URL.Query().Has(key) {
							t.Error("missing query field", key)
						}
					}
					if slices.Contains(op.Fields, "commentIds") && len(r.URL.Query()["commentIds"]) != 2 {
						t.Error("missing repeated values")
					}
				default:
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					for _, key := range op.Required {
						if body[key] == nil {
							t.Error("missing body field", key)
						}
					}
				}
				fmt.Fprint(w, `{"code":0,"data":{"postId":"post"}}`)
			}))
			defer server.Close()
			if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"lingtuai": {Origin: server.URL}}}}); err != nil {
				t.Fatal(err)
			}
			params := map[string]any{}
			for _, key := range op.Required {
				if key != "file" {
					params[key] = "value"
				}
			}
			if slices.Contains(op.Fields, "creatorId") {
				params["creatorId"] = "creator"
			}
			if slices.Contains(op.Fields, "returnCoverFileId") {
				params["returnCoverFileId"] = true
			}
			if slices.Contains(op.Fields, "commentIds") {
				params["commentIds"] = []string{"a", "b"}
			}
			raw, _ := json.Marshal(params)
			args := []string{"publish", "api", name, "--params", "-", "--env", "testing", "--json"}
			if op.Multipart {
				args = append(args, "--file", file)
			}
			run := func(args []string) string {
				t.Helper()
				var out, stderr bytes.Buffer
				if code := New(bytes.NewReader(raw), &out, &stderr, "test").Run(t.Context(), args); code != 0 {
					t.Fatalf("code %d: %s", code, stderr.String())
				}
				return out.String()
			}
			if op.Method == "POST" {
				if !strings.Contains(run(args), "dry-run") || calls.Load() != 0 {
					t.Fatal("POST preview contacted API")
				}
				args = append(args, "--confirm")
			}
			if !strings.Contains(run(args), `"ok":true`) || calls.Load() != 1 {
				t.Fatal("expected one successful request")
			}
		})
	}
}
