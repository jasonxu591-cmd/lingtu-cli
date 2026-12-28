package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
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

func TestImageBatchAdmissionLimitKeepsRequest(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	count := 0
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		count++
		if count == 1 {
			w.Header().Set("Retry-After", "12")
			w.WriteHeader(429)
			fmt.Fprint(w, `{"code":"BATCH_RATE_LIMITED"}`)
			return
		}
		fmt.Fprintf(w, `{"id":%q,"groupId":%q,"state":"paused","code":"IMAGE_SUBMISSION_LIMIT","retryAfterSeconds":10,"items":[{"id":"22222222-2222-4222-8222-222222222222","prompt":"主图","maxCredits":"18.5","state":"pending","taskState":"not_started","billingState":"unfunded"}]}`, id, id)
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

	if code, _, _, errText = createInvoke(t, append(command, "submit", ref, "--json")...); code == 0 {
		t.Fatal("expected 429")
	}
	var rejection struct {
		Error map[string]any `json:"error"`
	}
	if json.Unmarshal([]byte(errText), &rejection) != nil || rejection.Error["upstream_code"] != "BATCH_RATE_LIMITED" || rejection.Error["retry_after_seconds"] != float64(12) || rejection.Error["http_status"] != float64(429) {
		t.Fatal(errText)
	}
	if code, result, _, errText = createInvoke(t, append(command, "submit", ref, "--json")...); code != 0 {
		t.Fatal(errText)
	}
	history := calls()
	if len(history) != 2 || !reflect.DeepEqual(history[0].Body, history[1].Body) || history[1].Method != "POST" || history[1].Body["requestId"] != id || result["data"].(map[string]any)["batch"].(map[string]any)["code"] != "IMAGE_SUBMISSION_LIMIT" {
		t.Fatal(history, result)
	}
}

func TestRecoverMissingBatchOnlyRegistersOriginal(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	const base = "/api/agent/creation/batches"
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/agent/creation/models":
			fmt.Fprint(w, `{"items":[{"model":"fixture","priced_combinations":[{"size":"9:16","quality":"auto","resolution":"2K"},{"size":"9:16","quality":"auto","resolution":"1k"}]}]}`)
		case base:
			w.WriteHeader(429)
		case base + "/" + id:
			w.WriteHeader(404)
		case base + "/" + id + "/recover":
			fmt.Fprintf(w, `{"id":%q,"groupId":%q,"state":"pending","items":[{"id":"22222222-2222-4222-8222-222222222222","prompt":"主图","maxCredits":"18.5","state":"pending","taskState":"not_started","billingState":"unfunded"}]}`, id, id)
		default:
			t.Error("unexpected paid operation")
		}
	})
	file := filepath.Join(t.TempDir(), "batch.json")
	request := fmt.Sprintf(`{"requestId":%q,"items":[{"input":{"model":"fixture","size":"9:16","quality":"auto","prompt":"主图","resolution":"4K"},"maxCredits":"18.5"}]}`, id)
	if err := os.WriteFile(file, []byte(request), 0600); err != nil {
		t.Fatal(err)
	}
	command := []string{"inspiration", "images", "batches"}
	code, result, _, errText := createInvoke(t, append(command, "prepare", "--request-file", file, "--organization", "original", "--json")...)
	if code != 0 || len(calls()) != 0 {
		t.Fatal(code, result, errText, calls())
	}
	ref := result["data"].(map[string]any)["ref"].(string)

	if code, _, _, _ = createInvoke(t, append(command, "recover", ref, "--json")...); code == 0 || len(calls()) != 0 {
		t.Fatal("needs original marker")
	}
	if code, _, _, _ = createInvoke(t, append(command, "submit", ref, "--json")...); code == 0 {
		t.Fatal("expected 429")
	}
	if code, _, _, _ = createInvoke(t, append(command, "continue", ref, "--json")...); code == 0 || len(calls()) != 3 {
		t.Fatal("continue replayed missing group")
	}
	if code, _, _, errText = createInvoke(t, append(command, "recover", ref, "--json")...); code != 0 {
		t.Fatal(errText)
	}
	history := calls()
	if len(history) != 5 || history[3].Method != "GET" || history[4].Method != "POST" || !reflect.DeepEqual(history[1].Body, history[4].Body) || history[1].Body["items"].([]any)[0].(map[string]any)["input"].(map[string]any)["resolution"] != "1k" {
		t.Fatal(history)
	}
}
