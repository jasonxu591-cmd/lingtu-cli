package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
)

func TestHallJob(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	key := "ltak_" + strings.Repeat("z", 43)
	t.Setenv("LINGTU_DEVELOPMENT_CREATE_API_KEY", key)
	const id = "12345678-1234-4123-8123-123456789abc"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID, Op             string
			Version, AccountID int
		}
		if r.Method != "POST" || r.URL.Path != "/api/agent/creator-hall/job" || r.Header.Get("Authorization") != "Bearer "+key || json.NewDecoder(r.Body).Decode(&body) != nil || body.ID != id || body.AccountID != 2 || body.Version != 3 || body.Op != "accept" {
			t.Error("unexpected request")
		}
		json.NewEncoder(w).Encode(map[string]string{"id": id, "private": "hidden"})
	}))
	defer srv.Close()
	if e := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"development": {"create": {Origin: srv.URL}}}}); e != nil {
		t.Fatal(e)
	}
	for _, op := range []string{"accept", "settle"} {
		var out, err bytes.Buffer
		status := Run(context.Background(), []string{"inspiration", "hall", "job", op, "--env", "development", "--json"}, strings.NewReader(`{"id":"`+id+`","op":"settle","version":3,"accountId":2}`), &out, &err, "test")
		if (status == 0) != (op == "accept") || strings.Contains(out.String(), "hidden") {
			t.Fatal(status, err.String())
		}
	}
}

func TestMerchantOnlyGeneration(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	t.Setenv("LINGTU_DEVELOPMENT_CREATE_API_KEY", "ltak_"+strings.Repeat("z", 43))
	const id = "12345678-1234-4123-8123-123456789abc"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.URL.Path != "/api/agent/creator-hall/job" || r.Header.Get("X-Organization-Id") != "" || json.NewDecoder(r.Body).Decode(&body) != nil || body["op"] != "generate" || body["generation"].(map[string]any)["supplement"] != nil {
			t.Error("unexpected generation route or payment")
		} else if refs := body["generation"].(map[string]any)["references"].([]any); len(refs) != 2 || refs[0] != id || refs[1] != "mine:product:photo" {
			t.Error("mixed references lost")
		}
		json.NewEncoder(w).Encode(map[string]any{"id": id, "billing": map[string]any{"payer": "merchant", "remaining": 87.5}, "task": map[string]any{"requestId": id, "state": "processing"}})
	}))
	defer srv.Close()
	if e := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"development": {"create": {Origin: srv.URL}}}}); e != nil {
		t.Fatal(e)
	}
	var out, err bytes.Buffer
	status := Run(context.Background(), []string{"inspiration", "hall", "job", "generate", "--env", "development", "--json"}, strings.NewReader(`{"id":"`+id+`","version":3,"accountId":2,"generation":{"requestId":"`+id+`","prompt":"test","maxCredits":"12.5","references":["`+id+`","mine:product:photo"],"supplement":{"confirmed":true}}}`), &out, &err, "test")
	if status != 0 || !strings.Contains(out.String(), "87.5") {
		t.Fatal(status, err.String(), out.String())
	}
}
