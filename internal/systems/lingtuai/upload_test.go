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
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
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

func TestUploadFailureStages(t *testing.T) {
	for _, test := range []struct {
		stage, code, requestID string
		httpStatus             int
		upstreamCode           any
		fileID                 int64
	}{
		{stage: "upload_presign", requestID: "req-presign", httpStatus: 200, upstreamCode: -8005},
		{stage: "upload_put", code: "HTTP_CONNECTION_CLOSED", fileID: 123},
		{stage: "upload_put", requestID: "req-storage", httpStatus: 403, upstreamCode: "SignatureDoesNotMatch", fileID: 123},
		{stage: "upload_confirm", requestID: "req-confirm", httpStatus: 200, upstreamCode: -8003, fileID: 123},
	} {
		t.Run(fmt.Sprintf("%s-%d", test.stage, test.httpStatus), func(t *testing.T) {
			storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
					t.Error("credential sent to storage")
				}
				if test.code != "" {
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					conn.Close()
					return
				}
				if test.stage == "upload_put" {
					w.Header().Set("X-Request-Id", "https://private.example/signed?token=private-token")
					w.Header().Set("X-Amz-Request-Id", "req-storage")
					w.WriteHeader(http.StatusForbidden)
					fmt.Fprint(w, `<Error><Code>SignatureDoesNotMatch</Code><Message>private-token ai-test-key</Message></Error>`)
				}
			}))
			defer storage.Close()
			client := api(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/file/presign":
					if test.stage == "upload_presign" {
						w.Header().Set("X-Request-ID", "req-presign")
						fmt.Fprint(w, `{"code":-8005}`)
						return
					}
					fmt.Fprintf(w, `{"code":0,"data":{"fileId":123,"url":"https://cdn.example/ref","isNew":true,"uploadUrl":%q}}`, storage.URL+"?token=private-token")
				case "/v1/file/confirm":
					if test.stage != "upload_confirm" {
						t.Error("confirmed a failed upload")
					}
					w.Header().Set("X-Request-ID", "req-confirm")
					fmt.Fprint(w, `{"code":-8003}`)
				default:
					t.Error("unexpected request")
				}
			})
			client.StorageHTTP = storage.Client()
			path := filepath.Join(t.TempDir(), "ref.mp4")
			if err := os.WriteFile(path, []byte("media"), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := client.Upload(context.Background(), path)
			failure := core.Classify(err)
			if err == nil || failure.Stage != test.stage || failure.Code != test.code || failure.RequestID != test.requestID ||
				failure.HTTPStatus != test.httpStatus || failure.UpstreamCode != test.upstreamCode ||
				failure.FileID != test.fileID || failure.ElapsedMS == nil {
				t.Fatalf("unexpected diagnostic: %+v", *failure)
			}
			raw, err := json.Marshal(failure)
			if err != nil || strings.Contains(string(raw), "private-token") || strings.Contains(string(raw), "ai-test-key") {
				t.Fatalf("unsafe diagnostic: %s, %v", raw, err)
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
