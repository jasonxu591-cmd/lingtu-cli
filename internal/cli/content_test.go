package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/zalando/go-keyring"
)

func contentRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, err bytes.Buffer
	code := Run(context.Background(), args, strings.NewReader(""), &out, &err, "test")
	return code, out.String(), err.String()
}
func TestContentDryRunPreferencesAndSystemBinding(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	t.Setenv("LINGTUAI_KEY", "must-not-be-read\n")
	for _, args := range [][]string{
		{"content", "models", "set", "--kind", "video", "--model", "wan3.0-video", "--json"},
		{"content", "video", "generate", "--prompt", "product", "--dry-run", "--json"},
		{"content", "image", "generate", "--prompt", "product", "--dry-run", "--json"},
	} {
		code, out, e := contentRun(t, args...)
		if code != 0 {
			t.Fatal(args, code, out, e)
		}
	}
	for _, args := range [][]string{
		{"content", "video", "generate", "--prompt", "product", "--system", "create", "--dry-run", "--json"},
		{"content", "video", "generate", "--prompt", "product", "--model", "gemini-omni-video", "--dry-run", "--json"},
		{"content", "video", "generate", "--prompt", "product", "--params", `{"prompt":"overwrite"}`, "--dry-run", "--json"},
	} {
		if code, _, _ := contentRun(t, args...); code != 2 {
			t.Fatal(args, code)
		}
	}
}
func TestContentCLIIndependentAuthAndRecovery(t *testing.T) {
	keyring.MockInit()
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	t.Setenv("LINGTU_TESTING_LINGTUAI_API_KEY", "independent-key")
	t.Setenv("LINGTU_CLI_KEY", "wrong-source")
	posts := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "independent-key" || r.Header.Get("Authorization") != "" {
			t.Error("wrong source key")
		}
		if r.Method == "POST" {
			posts++
			fmt.Fprint(w, `{"code":0,"data":{"scheduleId":"schedule","taskIds":["task"]}}`)
		} else {
			fmt.Fprint(w, `{"code":0,"data":{"records":[{"taskId":"task","type":"VIDEO_GENERATION","status":"COMPLETED","resultUrl":"https://cdn.example/out.mp4"}]}}`)
		}
	}))
	defer s.Close()
	if e := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"lingtuai": {Origin: s.URL}}}}); e != nil {
		t.Fatal(e)
	}
	code, out, e := contentRun(t, "content", "video", "generate", "--prompt", "product", "--env", "testing", "--json")
	if code != 0 {
		t.Fatal(code, out, e)
	}
	var reply struct {
		Data struct {
			Ref string `json:"ref"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(out), &reply)
	code, out, e = contentRun(t, "content", "video", "tasks", "get", reply.Data.Ref, "--env", "testing", "--json")
	if code != 0 || !strings.Contains(out, `"status":"succeeded"`) || posts != 1 {
		t.Fatal(code, out, e, posts)
	}
	if code, _, _ := contentRun(t, "content", "image", "tasks", "get", reply.Data.Ref, "--env", "testing", "--json"); code != 2 {
		t.Fatal("cross capability reference accepted")
	}
	code, out, e = contentRun(t, "content", "video", "tasks", "import", "--schedule-id", "schedule", "--env", "testing", "--json")
	if code != 0 || posts != 1 || !strings.Contains(out, `"submitted":false`) {
		t.Fatal(code, out, e, posts)
	}
}
