package cli

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreationUploadLocalMaterial(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data;") {
			t.Error("not multipart")
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		file.Close()
		fmt.Fprint(w, `{"id":"media-1","url":"https://media.example/product.png","width":2,"height":2}`)
	})
	file := filepath.Join(t.TempDir(), "product.png")
	os.WriteFile(file, []byte("image fixture"), 0600)
	code, result, _, stderr := createInvoke(t, "inspiration", "images", "upload", file, "--json")
	if code != 0 || result["data"].(map[string]any)["id"] != "media-1" {
		t.Fatal(code, result, stderr)
	}
	if len(calls()) != 1 || calls()[0].Path != "/api/agent/creation/media" {
		t.Fatal(calls())
	}
}
