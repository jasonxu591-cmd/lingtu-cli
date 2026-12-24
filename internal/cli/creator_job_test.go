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
