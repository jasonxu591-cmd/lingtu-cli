package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
)

func TestCoverPushUsesOnlyTheConfiguredDevelopmentCredential(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	key := "ltak_" + strings.Repeat("x", 43)
	t.Setenv("LINGTU_DEVELOPMENT_CREATE_API_KEY", key)
	const input = `{"planId":"my-cover"}`
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/api/cover-inspiration/import" ||
			r.Header.Get("Authorization") != "Bearer "+key || string(body) != input {
			t.Error("incorrect cover push request")
		}
		_, _ = io.WriteString(w, `{"created":true}`)
	}))
	defer server.Close()
	if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{
		"development": {"create": {Origin: server.URL}},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, origin := range []string{server.URL, "http://127.0.0.1:1"} {
		var stdout, stderr bytes.Buffer
		args := []string{"inspiration", "push-cover", "import", "--env", "development", "--origin", origin, "--json"}
		code := Run(context.Background(), args, strings.NewReader(input), &stdout, &stderr, "test")
		if (code == 0) != (origin == server.URL) || strings.Contains(stdout.String()+stderr.String(), key) {
			t.Fatal("unexpected exit code or credential in output")
		}
		if code == 0 && !strings.Contains(stdout.String(), `"created":true`) {
			t.Fatal("missing push receipt")
		}
	}
	if calls.Load() != 1 {
		t.Fatal("push should only call the configured origin")
	}
}

func TestCoverDeleteRequiresConfirmationAndUsesCoverID(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	const id = "00000000-0000-5000-8000-000000000001"
	key := "ltak_" + strings.Repeat("x", 43)
	t.Setenv("LINGTU_DEVELOPMENT_CREATE_API_KEY", key)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/api/cover-inspiration/delete" ||
			r.Header.Get("Authorization") != "Bearer "+key || string(body) != `{"id":"`+id+`"}` {
			t.Error("incorrect cover delete request")
		}
		_, _ = io.WriteString(w, `{"id":"`+id+`","deleted":true,"deletedAssets":1,"sharedAssets":1,"backupsRemoved":1}`)
	}))
	defer server.Close()
	if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{
		"development": {"create": {Origin: server.URL}},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, origin string
		flags      []string
		wantOK     bool
	}{
		{id: id, origin: server.URL},
		{id: "0001", origin: server.URL, flags: []string{"--confirm"}},
		{id: id, origin: "http://127.0.0.1:1", flags: []string{"--confirm"}},
		{id: id, origin: server.URL, flags: []string{"--confirm"}, wantOK: true},
	} {
		var stdout, stderr bytes.Buffer
		args := []string{"inspiration", "push-cover", "delete", tc.id, "--origin", tc.origin, "--env", "development", "--json"}
		code := Run(context.Background(), append(args, tc.flags...), strings.NewReader(""), &stdout, &stderr, "test")
		if (code == 0) != tc.wantOK || strings.Contains(stdout.String()+stderr.String(), key) {
			t.Fatalf("unexpected result for %q: %d %s", tc.id, code, stderr.String())
		}
		if tc.wantOK && (!strings.Contains(stdout.String(), `"deleted":true`) || !strings.Contains(stdout.String(), `"backupsRemoved":1`)) {
			t.Fatalf("missing cleanup receipt: %s", stdout.String())
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("got %d network requests, want 1", calls.Load())
	}
}
