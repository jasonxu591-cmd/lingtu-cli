package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateVideoPrepareSubmitAndRecover(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/creation/tasks" && r.URL.Path != "/api/agent/creation/tasks/"+id {
			t.Errorf("unexpected %s", r.URL)
		}
		fmt.Fprintf(w, `{"id":%q,"kind":"video","state":"processing","billingState":"held","priceCredits":"120.0"}`, id)
	})
	file := filepath.Join(t.TempDir(), "video.json")
	if err := os.WriteFile(file, []byte(`{"model":"fixture","prompt":"product demo","resolution":"720p","ratio":"9:16","duration":10,"audio":true,"mediaIds":["image-1"],"referenceImages":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"inspiration", "videos", "prepare", "--request-file", file, "--request-id", id, "--max-credits", "120", "--json"}
	code, result, _, stderr := createInvoke(t, args...)
	if code != 0 {
		t.Fatal(code, stderr)
	}
	ref := result["data"].(map[string]any)["ref"].(string)
	if len(calls()) != 0 {
		t.Fatal("prepare called network")
	}
	code, _, _, stderr = createInvoke(t, "inspiration", "tasks", "submit", ref, "--kind", "video", "--request-file", file, "--max-credits", "120", "--json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	got := calls()
	if len(got) != 1 || got[0].Body["kind"] != "video" || got[0].Body["maxCredits"] != "120" || got[0].Organization != "org-a" {
		t.Fatal(got)
	}
	input := got[0].Body["input"].(map[string]any)
	if input["duration"] != float64(10) || input["audio"] != true {
		t.Fatal(input)
	}
	code, _, _, stderr = createInvoke(t, "inspiration", "tasks", "wait", ref, "--timeout", "1ms", "--json")
	if code == 0 || !strings.Contains(stderr, ref) {
		t.Fatal(code, stderr)
	}
	for _, call := range calls() {
		if call.Method == "POST" && call.Path != "/api/agent/creation/tasks" {
			t.Fatal(call)
		}
	}
	before := len(calls())
	code, _, _, _ = createInvoke(t, "inspiration", "videos", "submit", "--request-file", file, "--json")
	if code != 2 || len(calls()) != before {
		t.Fatal("missing cap reached backend", code)
	}
}

func TestCreateVideoModelsUploadAndInvalidResult(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/organizations":
			fmt.Fprint(w, `{"items":[{"id":"org-a","name":"Fixture","status":"active"}],"activeId":"org-a"}`)
		case "/api/agent/creation/video-models":
			fmt.Fprint(w, `{"videos":[{"model":"fixture","displayName":"示例视频 惠享版"}]}`)
		case "/api/agent/creation/video-media":
			if r.URL.Query().Get("kind") != "audio" || r.Header.Get("X-Organization-Id") != "org-a" {
				t.Error("wrong upload destination")
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
			} else {
				f.Close()
			}
			if r.MultipartForm != nil {
				defer r.MultipartForm.RemoveAll()
			}
			fmt.Fprintf(w, `{"id":%q,"durationSeconds":5}`, id)
		default:
			fmt.Fprintf(w, `{"id":%q,"kind":"video","state":"completed","billingState":"captured","priceCredits":"12.0","result":{"images":["https://example.com/cover.jpg"]}}`, id)
		}
	})
	if code, result, _, err := createInvoke(t, "inspiration", "videos", "models", "--json"); code != 0 {
		t.Fatal(code, err)
	} else {
		entry := result["data"].(map[string]any)["videos"].([]any)[0].(map[string]any)
		if entry["model"] != "fixture" || entry["displayName"] != "示例视频 惠享版" {
			t.Fatal("video catalog lost model identity or display name", entry)
		}
	}
	file := filepath.Join(t.TempDir(), "voice.mp3")
	os.WriteFile(file, make([]byte, 11<<20), 0600)
	if code, _, _, err := createInvoke(t, "inspiration", "videos", "upload", file, "--kind", "audio", "--json"); code != 0 {
		t.Fatal(code, err)
	}
	code, result, _, err := createInvoke(t, "inspiration", "images", "prepare", "--request-file", writeVideoFixture(t), "--request-id", id, "--json")
	if code != 0 {
		t.Fatal(err)
	}
	ref := result["data"].(map[string]any)["ref"].(string)
	if code, _, _, _ := createInvoke(t, "inspiration", "tasks", "download", ref, "--directory", t.TempDir(), "--json"); code == 0 {
		t.Fatal("cover accepted as video")
	}
	if len(calls()) != 3 {
		t.Fatal(calls())
	}
}
func writeVideoFixture(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "request.json")
	b, _ := json.Marshal(map[string]any{"model": "fixture", "prompt": "demo", "resolution": "720p", "ratio": "9:16", "duration": 10, "audio": true})
	if err := os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCreateVideoUnknownSubmitKeepsOriginalRef(t *testing.T) {
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(503)
		fmt.Fprint(w, `{"error":"upstream unavailable"}`)
	})
	id := "11111111-1111-4111-8111-111111111111"
	code, _, _, stderr := createInvoke(t, "inspiration", "videos", "submit", "--request-file", writeVideoFixture(t), "--request-id", id, "--max-credits", "120", "--json")
	if code == 0 || !strings.Contains(stderr, id) || !strings.Contains(stderr, `"ref":"lt1_`) {
		t.Fatal(code, stderr)
	}
	if len(calls()) != 1 || calls()[0].Body["requestId"] != id {
		t.Fatal("submission replayed", calls())
	}
}

func TestCreateVideoBudgetConflictShowsRequiredCredits(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		fmt.Fprint(w, `{"code":"VIDEO_BUDGET_INSUFFICIENT","error":"private backend detail","requiredMaxCredits":"1470.0"}`)
	})
	file := writeVideoFixture(t)
	code, _, _, stderr := createInvoke(t, "inspiration", "videos", "submit", "--request-file", file, "--request-id", id, "--max-credits", "588", "--json")
	if code != 1 || !strings.Contains(stderr, "VIDEO_BUDGET_INSUFFICIENT") ||
		!strings.Contains(stderr, `"required_max_credits":"1470.0"`) ||
		!strings.Contains(stderr, id) || strings.Contains(stderr, "private backend detail") {
		t.Fatal(code, stderr)
	}
	if got := calls(); len(got) != 1 || got[0].Method != "POST" {
		t.Fatal(got)
	}
}

func TestVideoDownloadBeforeCapture(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	for _, tt := range []struct{ kind, state, billing, url, want string }{
		{"video", "completed", "held", "https://cdn.example/a.mp4", "目标文件已存在"},
		{"video", "completed", "reconciliation_required", "https://cdn.example/a.mp4", "目标文件已存在"},
		{"video", "completed", "captured", "https://cdn.example/a.mp4", "目标文件已存在"},
		{"video", "completed", "held", "", "invalid_response"},
		{"video", "completed", "reconciliation_required", "http://cdn.example/a.mp4", "invalid_response"},
		{"video", "completed", "held", "https://user@cdn.example/a.mp4", "invalid_response"},
		{"video", "processing", "held", "https://cdn.example/a.mp4", "暂不可下载"},
		{"video", "completed", "cancelled", "https://cdn.example/a.mp4", "暂不可下载"},
		{"image", "completed", "held", "", "暂不可下载"},
	} {
		t.Run(tt.kind+"-"+tt.state+"-"+tt.billing, func(t *testing.T) {
			_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Errorf("unexpected %s", r.Method)
				}
				fmt.Fprintf(w, `{"id":%q,"kind":%q,"state":%q,"billingState":%q,"priceCredits":"151.0","chargedCredits":null,"result":{"videoUrl":%q,"images":["https://cdn.example/cover.jpg"]}}`, id, tt.kind, tt.state, tt.billing, tt.url)
			})
			code, data, _, stderr := createInvoke(t, "inspiration", "videos", "prepare", "--request-file", writeVideoFixture(t), "--request-id", id, "--max-credits", "151.0", "--json")
			if code != 0 {
				t.Fatal(stderr)
			}
			ref := data["data"].(map[string]any)["ref"].(string)
			dir := t.TempDir()
			// Stop at the no-overwrite guard before any external media request.
			for _, ext := range []string{"mp4", "img"} {
				if err := os.WriteFile(filepath.Join(dir, id+"-01."+ext), []byte("existing"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			code, _, _, stderr = createInvoke(t, "inspiration", "tasks", "download", ref, "--directory", dir, "--json")
			if code == 0 || !strings.Contains(stderr, tt.want) || len(calls()) != 1 {
				t.Fatal(code, stderr, calls())
			}
		})
	}
}
