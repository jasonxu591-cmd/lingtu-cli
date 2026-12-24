package cli

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageDiagnosisSurvivesMissingTask(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name, stage, reason string
		exit, posts         int
	}{
		{"balance", "balance", "insufficient_balance", 1, 1},
		{"budget", "budget", "validation", 2, 1},
		{"bad_field", "validation", "INVALID_N", 2, 1},
		{"reference", "reference_download", "IMAGE_DOWNLOAD_HTTP_403_REF_2", 4, 2},
		{"untrusted", "submit", "conflict", 1, 2},
		{"local", "input_json", "validation", 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					http.NotFound(w, r)
					return
				}
				if r.Header.Get("X-Creation-Request-Id") != id {
					t.Error("missing diagnostic header")
				}
				if strings.HasSuffix(r.URL.Path, "/preview") {
					if tc.name == "bad_field" {
						w.WriteHeader(400)
						fmt.Fprint(w, `{"diagnostic":{"stage":"validation","reason":"INVALID_N"}}`)
						return
					}
					available, price := "10.0", "7.5"
					if tc.name == "balance" {
						available = "7.4"
					}
					if tc.name == "budget" {
						price = "7.6"
					}
					fmt.Fprintf(w, `{"organizationId":"org-a","organizationName":"SECRET","availableCredits":%q,"estimatedCredits":%q}`, available, price)
					return
				}
				if tc.name == "untrusted" {
					w.WriteHeader(409)
					fmt.Fprint(w, `{"diagnostic":{"stage":"SECRET","reason":"SECRET"}}`)
					return
				}
				w.WriteHeader(502)
				fmt.Fprint(w, `{"error":"SECRET","diagnostic":{"stage":"reference_download","reason":"IMAGE_DOWNLOAD_HTTP_403_REF_2"}}`)
			})
			selectFixtureWorkspace(t, "org-a")
			file := filepath.Join(t.TempDir(), "input.json")
			if err := os.WriteFile(file, []byte(`{"prompt":"SECRET","image_urls":["https://example.org/?signature=SECRET"]}`), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"inspiration", "images", "prepare", "--request-id", id, "--request-file", file, "--max-credits", "7.5", "--json"}
			code, prep, _, stderr := createInvoke(t, args...)
			if code != 0 {
				t.Fatal(stderr)
			}
			args[2] = "submit"
			if tc.name == "local" {
				if err := os.WriteFile(file, []byte("SECRET"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "reference" {
				args = []string{"inspiration", "tasks", "submit", prep["data"].(map[string]any)["ref"].(string), "--kind", "image", "--request-file", file, "--max-credits", "7.5", "--json"}
			}
			code, _, out, stderr := createInvoke(t, args...)
			if code != tc.exit || out != "" || !strings.Contains(stderr, id) || !strings.Contains(stderr, `"stage":"`+tc.stage+`"`) {
				t.Fatal(code, out, stderr)
			}
			createInvoke(t, "inspiration", "tasks", "get", prep["data"].(map[string]any)["ref"].(string), "--json")
			code, res, out, stderr := createInvoke(t, "inspiration", "images", "diagnose", id, "--json")
			if code != 0 || len(calls()) != tc.posts+1 || strings.Contains(out, "SECRET") || strings.Contains(out, "ltak_") {
				t.Fatal(code, out, stderr, calls())
			}
			events := res["data"].(map[string]any)["events"].([]any)
			if len(events) != 3 || events[1].(map[string]any)["reason"] != tc.reason || events[2].(map[string]any)["reason"] != "not_found" {
				t.Fatal(out)
			}
		})
	}
}

func TestImageDiagnosisDoesNotReplayWhenStorageFails(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":%q,"kind":"image","state":"processing","billingState":"held","priceCredits":"7.5"}`, id)
	})
	dir := os.Getenv("LINGTU_CONFIG_DIR")
	file := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "image-diagnostics"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	code, _, _, stderr := createInvoke(t, "inspiration", "images", "submit", "--request-file", file, "--request-id", id, "--json")
	if code != 0 || len(calls()) != 2 || !strings.Contains(stderr, "image_diagnostic_unavailable") {
		t.Fatal(code, calls(), stderr)
	}
	if code, _, _, _ := createInvoke(t, "inspiration", "images", "diagnose", "../bad", "--json"); code != 2 || len(calls()) != 2 {
		t.Fatal(code)
	}
}
