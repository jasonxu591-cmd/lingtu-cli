package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProductDocumentRevisionAndPrivateImage(t *testing.T) {
	picture := []byte("\x89PNG\r\n\x1a\nfixture")
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ltak_") || r.Header.Get("X-Organization-Id") != "org" {
			t.Error("library lost authentication or workspace")
		}
		switch r.URL.Path {
		case "/api/products/product/document":
			if r.Method == http.MethodGet {
				w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
				fmt.Fprint(w, "# 产品\n")
				return
			}
			if r.Method != http.MethodPatch {
				t.Error(r.Method)
			}
			var draft struct {
				Revision int    `json:"revision"`
				Body     string `json:"body"`
			}
			if err := json.NewDecoder(r.Body).Decode(&draft); err != nil || draft.Body != "# 产品修改\n" {
				t.Error("unexpected document request", draft, err)
			}
			w.Header().Set("Content-Type", "application/json")
			if draft.Revision == 0 {
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"code":"CONFLICT"}`)
				return
			}
			fmt.Fprint(w, `{"title":"产品文档.md","body":"# 产品修改","revision":2}`)
		case "/api/products/product/images/image":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(picture)
		default:
			t.Error("unexpected library route", r.URL)
		}
	})
	selectFixtureWorkspace(t, "org")
	args := []string{"inspiration", "products"}
	code, data, _, stderr := createInvoke(t, append(args, "document", "get", "product", "--json")...)
	if code != 0 || data["data"].(map[string]any)["body"] != "# 产品\n" {
		t.Fatal(code, data, stderr)
	}
	file := filepath.Join(t.TempDir(), "draft.md")
	if err := os.WriteFile(file, []byte("# 产品修改\n"), 0600); err != nil {
		t.Fatal(err)
	}
	code, _, _, stderr = createInvoke(t, append(args, "document", "save", "product", "--file", file, "--revision", "0", "--json")...)
	if code == 0 || !strings.Contains(stderr, "document.revision") {
		t.Fatal(code, stderr)
	}
	code, data, _, stderr = createInvoke(t, append(args, "document", "save", "product", "--file", file, "--revision", "1", "--json")...)
	if code != 0 || data["data"].(map[string]any)["revision"] != float64(2) {
		t.Fatal(code, data, stderr)
	}
	output := filepath.Join(t.TempDir(), "product.png")
	code, _, _, stderr = createInvoke(t, append(args, "images", "download", "product", "image", "--output", output, "--json")...)
	got, err := os.ReadFile(output)
	if code != 0 || err != nil || !bytes.Equal(got, picture) {
		t.Fatal(code, stderr, err)
	}
	if code, _, _, _ = createInvoke(t, append(args, "images", "download", "product", "image", "--output", output, "--json")...); code == 0 {
		t.Fatal("existing private file overwritten")
	}
	if history := calls(); len(history) != 5 ||
		history[1].Method != http.MethodPatch {
		t.Fatal(history)
	}
}

func TestCharacterMediaDoesNotFollowRedirects(t *testing.T) {
	var externalCalls atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalCalls.Add(1)
		http.NotFound(w, r)
	}))
	defer external.Close()
	ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/characters":
			fmt.Fprint(w, `{"items":[{"id":"character","name":"角色"}]}`)
		case "/api/characters/character":
			fmt.Fprint(w, `{"id":"character","media":[{"id":"voice"}]}`)
		case "/api/characters/character/media/voice":
			w.Header().Set("Content-Type", "audio/mpeg")
			fmt.Fprint(w, "ID3fixture")
		case "/api/characters/character/media/redirect":
			http.Redirect(w, r, external.URL, http.StatusFound)
		default:
			t.Errorf("unexpected character route %s", r.URL)
		}
	})
	if code, _, _, stderr := createInvoke(t, "inspiration", "characters", "list", "--json"); code != 0 {
		t.Fatal(code, stderr)
	}
	if code, _, _, stderr := createInvoke(t, "inspiration", "characters", "get", "character", "--json"); code != 0 {
		t.Fatal(code, stderr)
	}
	output := filepath.Join(t.TempDir(), "voice.mp3")
	if code, _, _, stderr := createInvoke(t, "inspiration", "characters", "media", "download", "character", "voice", "--output", output, "--json"); code != 0 {
		t.Fatal(code, stderr)
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != "ID3fixture" {
		t.Fatal(string(got), err)
	}
	rejected := filepath.Join(t.TempDir(), "redirect.mp3")
	if code, _, _, _ := createInvoke(t, "inspiration", "characters", "media", "download", "character", "redirect", "--output", rejected, "--json"); code == 0 || externalCalls.Load() != 0 {
		t.Fatal("authenticated media download followed a redirect")
	}
	if _, err := os.Stat(rejected); !os.IsNotExist(err) {
		t.Fatal("redirect response was written", err)
	}
}
