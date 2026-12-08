package paijian

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func TestUploadUsesSignedMultipartWithoutBusinessCredential(t *testing.T) {
	photo := []byte{0xff, 0xd8, 0xff, 0xd9}
	path := filepath.Join(t.TempDir(), "01.jpg")
	if err := os.WriteFile(path, photo, 0600); err != nil {
		t.Fatal(err)
	}
	var signedRequests, storageRequests atomic.Int32
	storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		storageRequests.Add(1)
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("storage request contains wrong method or credentials")
		}
		if err := r.ParseMultipartForm(1024); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil || header.Filename != "01.jpg" || header.Header.Get("Content-Type") != "image/jpeg" ||
			!bytes.Equal(data, photo) || r.FormValue("key") != "fixture" {
			t.Error("unexpected multipart upload")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer storage.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signedRequests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/api/orgs/org/publishing-groups/group/uploads" ||
			r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("unexpected upload signature request")
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["requestId"] != fmt.Sprintf("request-%d", signedRequests.Load()) ||
			body["name"] != "01.jpg" || body["size"] != float64(len(photo)) ||
			(signedRequests.Load() == 1 && body["replaceFileId"] != nil) ||
			(signedRequests.Load() == 2 && body["replaceFileId"] != "existing-file") {
			t.Error("unexpected signature parameters")
		}
		fmt.Fprintf(w, `{"data":{"file":{"id":"file-1"},"uploadUrl":%q,"fields":{"key":"fixture"}}}`, storage.URL)
	}))
	defer api.Close()
	client := Client{API: core.NewClient(api.URL, "fixture", "Authorization", "paijian", "test")}
	client.API.HTTP.Transport = storage.Client().Transport
	ctx := context.Background()
	if _, err := client.Upload(ctx, "org", "group", path, "request-1", "stale", ""); err == nil {
		t.Fatal("mismatched image fingerprint was accepted")
	}
	receipt, err := client.Upload(ctx, "org", "group", path, "request-1", fmt.Sprintf("%x", sha256.Sum256(photo)), "")
	if err != nil || receipt.FileID != "file-1" || receipt.RequestID != "request-1" {
		t.Fatalf("upload result: %+v, %v", receipt, err)
	}
	if _, err := client.Upload(ctx, "org", "group", path, "request-2", fmt.Sprintf("%x", sha256.Sum256(photo)), "existing-file"); err != nil {
		t.Fatal(err)
	}
	if signedRequests.Load() != 2 || storageRequests.Load() != 2 {
		t.Fatal("unexpected request counts")
	}
}
