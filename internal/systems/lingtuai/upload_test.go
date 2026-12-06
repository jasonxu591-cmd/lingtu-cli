package lingtuai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUploadPresignPutConfirmAndReuse(t *testing.T) {
	for _, isNew := range []bool{true, false} {
		t.Run(fmt.Sprint(isNew), func(t *testing.T) {
			data := []byte("reference bytes")
			p := filepath.Join(t.TempDir(), "ref.mp4")
			os.WriteFile(p, data, 0600)
			puts, confirms := 0, 0
			storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				puts++
				if r.Method != "PUT" || r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
					t.Error("credential sent to storage")
				}
				got, _ := io.ReadAll(r.Body)
				if string(got) != string(data) {
					t.Error("wrong bytes")
				}
			}))
			defer storage.Close()
			c := api(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-api-key") != "ai-test-key" {
					t.Error("missing business credential")
				}
				switch r.URL.Path {
				case "/v1/file/presign":
					var p map[string]any
					json.NewDecoder(r.Body).Decode(&p)
					h := sha256.Sum256([]byte(hex.EncodeToString(data)))
					if p["hash"] != hex.EncodeToString(h[:]) || p["size"] != float64(len(data)) {
						t.Error(p)
					}
					fmt.Fprintf(w, `{"code":0,"data":{"fileId":123,"url":"https://cdn.example/ref.mp4","uploadUrl":%q,"isNew":%t}}`, storage.URL, isNew)
				case "/v1/file/confirm":
					confirms++
					fmt.Fprint(w, `{"code":0}`)
				default:
					t.Error(r.URL.Path)
				}
			})
			c.StorageHTTP = storage.Client()
			got, e := c.Upload(context.Background(), p)
			expected := 0
			if isNew {
				expected = 1
			}
			if e != nil || got.ID != 123 || puts != expected || confirms != expected {
				t.Fatal(got, e, puts, confirms)
			}
		})
	}
}
func TestStorageRedirectRejected(t *testing.T) {
	targetRequests := 0
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetRequests++ }))
	defer target.Close()
	storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(307)
	}))
	defer storage.Close()
	c := api(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":0,"data":{"fileId":123,"url":"https://cdn.example/ref","uploadUrl":%q,"isNew":true}}`, storage.URL)
	})
	c.StorageHTTP = storage.Client()
	p := filepath.Join(t.TempDir(), "ref")
	os.WriteFile(p, []byte("x"), 0600)
	if _, e := c.Upload(context.Background(), p); e == nil || targetRequests != 0 {
		t.Fatal(e, targetRequests)
	}
}
