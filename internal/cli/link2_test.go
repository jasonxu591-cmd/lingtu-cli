package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func TestLink2BalanceAndMaterial(t *testing.T) {
	var pending, partial atomic.Bool
	origin, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "" || r.Header.Get("X-Organization-Id") != "" {
			t.Error("unexpected credential or organization header")
		}
		switch r.URL.Path {
		case "/api/v1/account/balance":
			if partial.Load() {
				fmt.Fprint(w, `{"data":{"points":null,"sharedCredits":{"status":"unauthorized","availableUnits":null}}}`)
				return
			}
			fmt.Fprint(w, `{"data":{"points":0,"sharedCredits":{"status":"authorized","availableUnits":"9000000000000001"}}}`)
		case "/api/v1/media/download":
			if pending.Load() {
				w.WriteHeader(http.StatusAccepted)
				fmt.Fprint(w, `{"error":"正在解析"}`)
				return
			}
			fmt.Fprint(w, `{"data":{"author":"作者","video":"https://cdn.example/video.mp4","videoDownload":"/media/video?download=1","images":[]}}`)
		default:
			t.Error("unexpected request", r.URL)
		}
	})
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Environments["testing"]["link2"] = config.System{Origin: origin}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	key := "ltak_" + strings.Repeat("n", 43)
	t.Setenv("LINGTU_TESTING_LINK2_API_KEY", "")
	var out, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"auth", "import", "--env", "testing", "--system", "link2", "--stdin"},
		strings.NewReader(key+"\n"), &out, &stderr, "test"); code != 0 || len(calls()) != 0 {
		t.Fatal(code, out.String(), stderr.String())
	}

	code, _, stdout, errText := createInvoke(t, "balance", "--system", "link2")
	if code != 0 || errText != "" || !strings.Contains(stdout, "站内积分：0 积分") ||
		!strings.Contains(stdout, "共享算力：900000000000000.1 算力") {
		t.Fatal(code, stdout, errText)
	}
	partial.Store(true)
	code, _, stdout, errText = createInvoke(t, "balance", "--system", "link2")
	if code != 0 || errText != "" || !strings.Contains(stdout, "站内积分：暂不可用") ||
		!strings.Contains(stdout, "共享算力：未授权") {
		t.Fatal(code, stdout, errText)
	}

	source := "分享文本 https://v.douyin.com/example/"
	args := []string{"content", "material", "fetch", "--system", "link2", "--platform", "douyin", "--url", source, "--json"}
	code, result, _, errText := createInvoke(t, args...)
	if code != 0 || errText != "" {
		t.Fatal(code, result, errText)
	}
	data := result["data"].(map[string]any)
	id, _ := data["requestId"].(string)
	if id == "" || data["videoDownload"] != origin+"/media/video?download=1" || len(data["images"].([]any)) != 0 {
		t.Fatal(data)
	}
	pending.Store(true)
	code, _, stdout, errText = createInvoke(t, append(args, "--request-id", id)...)
	var failure struct {
		Error core.Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(errText), &failure); err != nil || code == 0 || stdout != "" ||
		failure.Error.Type != "pending" || failure.Error.OperationID != id {
		t.Fatal(code, stdout, errText)
	}
	log := calls()
	if len(log) != 4 || log[0].Method != "GET" || log[1].Method != "GET" || log[2].Method != "POST" || log[3].Method != "POST" {
		t.Fatal(log)
	}
	for _, call := range log {
		if call.Auth != "Bearer "+key {
			t.Fatal("wrong authorization")
		}
	}
	for _, call := range log[2:] {
		if call.Body["requestId"] != id || call.Body["platform"] != "douyin" || call.Body["url"] != source {
			t.Fatal(call.Body)
		}
	}
}

func TestLink2TikTokPostsPagination(t *testing.T) {
	const cursor = "9223372036854775807"
	const key = "ltak_nnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnn"
	origin, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/media/tiktok-posts" || r.Method != http.MethodPost {
			t.Error("unexpected request", r.URL)
		}
		var body struct {
			Cursor string `json:"cursor"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Cursor == "0" {
			fmt.Fprint(w, `{"data":{"username":"example","posts":[{"id":"9007199254740993","url":"https://www.tiktok.com/@example/video/9007199254740993"}],"hasMore":true,"nextCursor":"`+cursor+`"}}`)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprint(w, `{"error":"查询尚未完成"}`)
	})
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Environments["testing"]["link2"] = config.System{Origin: origin}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LINGTU_TESTING_LINK2_API_KEY", key)

	args := []string{"content", "material", "tiktok-posts", "--input", "https://www.tiktok.com/@Example/", "--json"}
	code, result, _, errText := createInvoke(t, args...)
	if code != 0 || errText != "" {
		t.Fatal(code, result, errText)
	}
	page := result["data"].(map[string]any)
	if page["hasMore"] != true || page["nextCursor"] != cursor || page["posts"].([]any)[0].(map[string]any)["id"] != "9007199254740993" {
		t.Fatal(page)
	}
	id := "550e8400-e29b-41d4-a716-446655440002"
	code, _, stdout, errText := createInvoke(t, append(args, "--cursor", cursor, "--request-id", id)...)
	var failure struct {
		Error core.Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(errText), &failure); err != nil || code == 0 || stdout != "" ||
		failure.Error.Type != "pending" || failure.Error.OperationID != id {
		t.Fatal(code, stdout, errText)
	}
	code, _, _, _ = createInvoke(t, "content", "material", "tiktok-posts", "--input", "https://www.tiktok.com/@example/video/123", "--json")
	log := calls()
	if code == 0 || len(log) != 2 || log[1].Body["cursor"] != cursor || log[0].Auth != "Bearer "+key {
		t.Fatal(code, log)
	}
}
