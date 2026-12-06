package cli

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
)

func TestImageBatchRecoversWithOriginalWorkspaceAfterUnknownSubmit(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	const child = "22222222-2222-4222-8222-222222222222"
	const base = "/api/agent/creation/batches"
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Organization-Id") != "original" {
			t.Error("batch lost original workspace")
		}
		switch r.URL.Path {
		case base:
			w.WriteHeader(503)
			fmt.Fprint(w, `{"code":"UNAVAILABLE"}`)
		case base + "/" + id:
			fmt.Fprintf(w, `{"id":%q,"groupId":%q,"items":[{"id":%q,"prompt":"主图","maxCredits":"18.5","state":"pending","taskState":"not_started","billingState":"unfunded","uncertain":false}]}`, id, id, child)
		case base + "/" + id + "/continue":
			fmt.Fprintf(w, `{"id":%q,"groupId":%q,"state":"submitted","items":[{"id":%q,"prompt":"主图","maxCredits":"18.5","state":"submitted","taskState":"processing","billingState":"held","uncertain":false}]}`, id, id, child)
		default:
			t.Error("unexpected route", r.URL)
			http.NotFound(w, r)
		}
	})
	file := filepath.Join(t.TempDir(), "batch.json")
	request := fmt.Sprintf(`{"requestId":%q,"items":[{"input":{"prompt":"主图","resolution":"4K"},"maxCredits":"18.5"}]}`, id)
	if err := os.WriteFile(file, []byte(request), 0600); err != nil {
		t.Fatal(err)
	}
	command := []string{"inspiration", "images", "batches"}
	code, result, _, errText := createInvoke(t, append(command, "prepare", "--request-file", file, "--organization", "original", "--json")...)
	if code != 0 || len(calls()) != 0 {
		t.Fatal(code, result, errText, calls())
	}
	ref := result["data"].(map[string]any)["ref"].(string)
	selectFixtureWorkspace(t, "changed")
	if code, _, _, errText = createInvoke(t, append(command, "submit", ref, "--json")...); code != 4 {
		t.Fatal(code, errText)
	}
	if code, result, _, errText = createInvoke(t, append(command, "submit", ref, "--json")...); code != 0 {
		t.Fatal(code, result, errText)
	}
	if code, result, _, errText = createInvoke(t, append(command, "continue", ref, "--json")...); code != 0 {
		t.Fatal(code, result, errText)
	}
	childRef := result["data"].(map[string]any)["taskRefs"].([]any)[0].(string)
	decoded, err := tasks.Decode(childRef)
	if err != nil || decoded.Organization != "original" || decoded.ID != child || decoded.Capability != "inspiration" {
		t.Fatal(decoded, err)
	}
	history := calls()
	if len(history) != 4 || history[0].Method != "POST" || history[1].Method != "GET" || history[2].Method != "GET" || history[3].Method != "POST" ||
		history[0].Body["items"].([]any)[0].(map[string]any)["input"].(map[string]any)["resolution"] != "1K" {
		t.Fatal(history)
	}
}
