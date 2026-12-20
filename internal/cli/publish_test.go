package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
)

func TestPublishCorruptStateReturnsDiagnostic(t *testing.T) {
	if _, _, err := publishPython(); err != nil {
		t.Skip("Python 3.9+ required")
	}
	root := t.TempDir()
	t.Setenv("LINGTU_CONFIG_DIR", root)
	const origin = "https://publish-test.invalid"
	if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{
		"testing": {"lingtuai": {Origin: origin}},
	}}); err != nil {
		t.Fatal(err)
	}
	scope := fmt.Sprintf("%x", sha256.Sum256([]byte("testing:"+origin)))
	state := filepath.Join(root, "publish", scope)
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "state.sqlite3"), []byte("invalid database"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	app := New(strings.NewReader(""), &out, &stderr, "test")
	code := app.Run(t.Context(), []string{"publish", "run", "--batch", strings.Repeat("a", 32), "--confirm", "--env", "testing", "--json"})
	var reply struct {
		Error struct {
			Type string `json:"type"`
			Task struct {
				Diagnostic struct {
					Phase         string `json:"phase"`
					ExceptionType string `json:"exception_type"`
					ExitCode      int    `json:"engine_exit_code"`
				} `json:"diagnostic"`
			} `json:"task"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stderr.Bytes(), &reply); err != nil {
		t.Fatal(err, stderr.String())
	}
	d := reply.Error.Task.Diagnostic
	if code != 5 || out.Len() != 0 || reply.Error.Type != "internal" || d.Phase != "state_init" || d.ExceptionType != "DatabaseError" || d.ExitCode != 5 {
		t.Fatal(code, out.String(), stderr.String())
	}
	if strings.Contains(stderr.String(), root) {
		t.Fatal("diagnostic exposed private path", stderr.String())
	}
}

func TestPublishRequiresConfirmationBeforeNetwork(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	var out, stderr bytes.Buffer
	app := New(strings.NewReader(`{"postId":"p"}`), &out, &stderr, "test")
	code := app.Run(t.Context(), []string{"publish", "_request", "--method", "POST", "--path", "/openapi/creatorPost/cancel", "--json"})
	if code != 2 || out.Len() != 0 || !strings.Contains(stderr.String(), "--confirm") {
		t.Fatal(code, out.String(), stderr.String())
	}
}
func TestNativePublishBatchPreviewDedupeAndUnknownOutcome(t *testing.T) {
	if _, _, e := publishPython(); e != nil {
		t.Skip("Python 3.9+ required")
	}
	binary := filepath.Join(t.TempDir(), lifecycleBinaryName())
	build := exec.Command("go", "build", "-o", binary, "./cmd/lingtu")
	build.Dir = "../.."
	if out, e := build.CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	t.Run("creators diagnostics", func(t *testing.T) {
		t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
		t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "publish-native-key")
		for _, test := range []struct {
			name, platform, output string
			exit                   int
			json                   bool
		}{
			{"transport JSON", "tiktok_shop", `"code":"HTTP_CONNECTION_CLOSED"`, 4, true},
			{"transport terminal", "tiktok_shop", "HTTP 连接中断", 4, false},
			{"business JSON", "tiktok_business", `"upstream_code":-2004`, 3, true},
			{"business terminal", "tiktok_business", "请求 ID: req-creators-1", 3, false},
		} {
			t.Run(test.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/openapi/creatorAccount/pageList" || r.Header.Get("x-api-key") != "publish-native-key" {
						t.Error("incorrect creator account request")
					}
					if r.URL.Query().Get("authSource") == "TIKTOK_SHOP_CREATOR" {
						conn, _, err := http.NewResponseController(w).Hijack()
						if err != nil {
							t.Error(err)
							return
						}
						conn.Close()
						return
					}
					w.Header().Set("X-Request-ID", "req-creators-1")
					fmt.Fprint(w, `{"code":-2004,"message":"private-upstream-text"}`)
				}))
				defer server.Close()
				if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"lingtuai": {Origin: server.URL}}}}); err != nil {
					t.Fatal(err)
				}
				args := []string{"publish", "creators", "--env", "testing", "--platform", test.platform}
				if test.json {
					args = append(args, "--json")
				}
				out, err := exec.Command(binary, args...).CombinedOutput()
				exit, ok := err.(*exec.ExitError)
				if !ok || exit.ExitCode() != test.exit || !strings.Contains(string(out), test.output) ||
					strings.Contains(string(out), "private-upstream-text") || strings.Contains(string(out), "publish-native-key") {
					t.Fatalf("exit: %v, output: %s", err, out)
				}
			})
		}
	})
	for _, outcome := range []string{"success", "missing-id", "business-error"} {
		unknown := outcome != "success"
		t.Run(outcome, func(t *testing.T) {
			t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
			t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "publish-native-key")
			t.Setenv("LINGTU_CLI_KEY", "must-not-be-used")
			var posts, uploads atomic.Int32
			var phase atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-api-key") != "publish-native-key" || r.Header.Get("Authorization") != "" {
					t.Error("wrong source credentials")
				}
				switch r.URL.Path {
				case "/openapi/creatorAccount/pageList":
					fmt.Fprint(w, `{"code":0,"data":{"list":[{"id":9007199254740993,"creatorId":"gid-alice","username":"alice","authSource":"TIKTOK_SHOP_CREATOR","oauthRegion":"US","permissions":["PHOTO_SHOPPABLE_PERMISSION_PRODUCT"]}],"total":1,"totalPages":1}}`)
				case "/openapi/file/presign":
					uploads.Add(1)
					fmt.Fprint(w, `{"code":0,"data":{"fileId":123,"url":"https://cdn.example/video.mp4","isNew":false}}`)
				case "/openapi/creatorPost/create":
					posts.Add(1)
					var body map[string]any
					json.NewDecoder(r.Body).Decode(&body)
					if body["creatorId"] != "gid-alice" || body["mediaType"] != "VIDEO" {
						t.Error(body)
					}
					if outcome == "business-error" {
						w.Header().Set("X-Request-ID", "req-business-56")
						fmt.Fprint(w, `{"code":8123,"message":"商品发布被拒绝 publish-native-key https://files.example/x?token=private-link"}`)
					} else if unknown {
						fmt.Fprint(w, `{"code":0,"data":{}}`)
					} else {
						fmt.Fprint(w, `{"code":0,"data":{"postId":"post-native","status":"SCHEDULED"}}`)
					}
				case "/openapi/creatorPost/pageList":
					status := "PRE_CHECK_PASSED"
					if phase.Load() > 0 {
						status = "SUCCESS"
					}
					fmt.Fprintf(w, `{"code":0,"data":{"list":[{"postId":"post-native","status":%q}],"total":1}}`, status)
				default:
					t.Error(r.Method, r.URL.String())
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			if e := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"lingtuai": {Origin: server.URL}}}}); e != nil {
				t.Fatal(e)
			}
			invoke := func(args ...string) (map[string]any, int, string) {
				c := exec.Command(binary, append(append([]string{"publish"}, args...), "--env", "testing", "--json")...)
				var out, stderr bytes.Buffer
				c.Stdout = &out
				c.Stderr = &stderr
				e := c.Run()
				code := 0
				if e != nil {
					code = e.(*exec.ExitError).ExitCode()
				}
				var result map[string]any
				if code == 0 {
					if e = json.Unmarshal(out.Bytes(), &result); e != nil {
						t.Fatal(e, out.String(), stderr.String())
					}
				} else {
					if out.Len() != 0 {
						t.Fatal("error wrote stdout", out.String())
					}
					if e = json.Unmarshal(stderr.Bytes(), &result); e != nil {
						t.Fatal(e, stderr.String())
					}
				}
				return result, code, stderr.String()
			}
			root := t.TempDir()
			media := filepath.Join(root, "media")
			os.Mkdir(media, 0700)
			os.WriteFile(filepath.Join(media, "one.mp4"), []byte("local-video"), 0600)
			_, code, e := invoke("run", "--batch", strings.Repeat("a", 32), "--confirm")
			if code != 2 || posts.Load() != 0 || uploads.Load() != 0 {
				t.Fatal("unreviewed submission", code, e)
			}
			preview, code, e := invoke("preview", "--media-folder", media, "--platform", "tiktok_shop", "--creators", "alice", "--date", "2099-10-12", "--count", "1", "--timezone", "America/Los_Angeles", "--title", "Caption #product", "--product-id", "product", "--product-title", "Product")
			if code != 0 || posts.Load() != 0 || uploads.Load() != 0 {
				t.Fatal("preview wrote", code, e)
			}
			batch := preview["data"].(map[string]any)["batch"].(string)
			_, code, e = invoke("run", "--batch", batch, "--confirm")
			if unknown {
				if code != 4 {
					t.Fatal("unknown result lost", code, e)
				}
			} else if code != 0 {
				t.Fatal(code, e)
			}
			if outcome == "business-error" {
				for _, expected := range []string{"upstream_code", "8123", "http_status", "200", "req-business-56", "商品发布被拒绝"} {
					if !strings.Contains(e, expected) {
						t.Fatalf("missing %s: %s", expected, e)
					}
				}
				for _, secret := range []string{"publish-native-key", "private-link", "files.example"} {
					if strings.Contains(e, secret) {
						t.Fatalf("diagnostic leaked %s", secret)
					}
				}
			}
			if posts.Load() != 1 || uploads.Load() != 1 {
				t.Fatal(posts.Load(), uploads.Load())
			}
			_, _, _ = invoke("run", "--batch", batch, "--confirm", "--retry-failed")
			if posts.Load() != 1 || uploads.Load() != 1 {
				t.Fatal("replayed submitted or unknown row", posts.Load(), uploads.Load())
			}
			if !unknown {
				result, code, e := invoke("status", "--batch", batch, "--refresh")
				if code != 0 || !strings.Contains(fmt.Sprint(result), "PRE_CHECK_PASSED") {
					t.Fatal(code, result, e)
				}
				phase.Store(1)
				result, code, e = invoke("status", "--batch", batch, "--refresh")
				if code != 0 || !strings.Contains(fmt.Sprint(result), "SUCCESS") {
					t.Fatal(code, result, e)
				}
			}
			entries, e2 := os.ReadDir(root)
			if e2 != nil || len(entries) != 1 || entries[0].Name() != "media" {
				t.Fatal("unexpected plan artifacts", entries, e2)
			}
			entries, e2 = os.ReadDir(media)
			if e2 != nil || len(entries) != 1 || entries[0].Name() != "one.mp4" {
				t.Fatal("media changed", entries, e2)
			}
			if err := os.Remove(filepath.Join(media, "one.mp4")); err != nil {
				t.Fatal(err)
			}
			for _, flags := range [][]string{nil, {"--confirm"}, {"--confirm", "--retry-failed"}} {
				result, code, diagnostic := invoke(append([]string{"run", "--batch", batch}, flags...)...)
				if code != 0 || !strings.Contains(fmt.Sprint(result), "skipped") || posts.Load() != 1 || uploads.Load() != 1 {
					t.Fatal("deleted media recovery replayed or failed", code, result, diagnostic, posts.Load(), uploads.Load())
				}
				if outcome == "business-error" && !strings.Contains(fmt.Sprint(result), "req-business-56") {
					t.Fatal("recovery lost original diagnostic", result)
				}
			}
			if err := os.WriteFile(filepath.Join(media, "one.mp4"), []byte("replacement video"), 0600); err != nil {
				t.Fatal(err)
			}
			_, code, e = invoke("run", "--batch", batch, "--confirm", "--retry-failed")
			if code != 0 || posts.Load() != 1 || uploads.Load() != 1 {
				t.Fatal("replacement replayed", code, e)
			}

		})
	}
}
