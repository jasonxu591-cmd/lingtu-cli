package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
)

func TestImageResolutionPriorityAcrossPrepareAndSubmit(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name, field, want string
		flags             []string
	}{
		{"default", "", "1K", nil},
		{"stale_json_2K", `,"resolution":"2K"`, "1K", nil},
		{"stale_json_4K", `,"resolution":"4K"`, "1K", nil},
		{"override", `,"resolution":"2K"`, "1K", []string{"--resolution", "1K"}},
		{"explicit_high", "", "2K", []string{"--resolution", "2K"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"id":%q,"kind":"image","state":"processing","billingState":"held","priceCredits":"30.0"}`, id)
			})
			file := filepath.Join(t.TempDir(), "input.json")
			raw := `{"model":"fixture","prompt":"demo","n":1` + tc.field + `}`
			if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"inspiration", "images", "prepare", "--request-file", file, "--request-id", id, "--json"}
			code, response, _, stderr := createInvoke(t, append(args, tc.flags...)...)
			if code != 0 {
				t.Fatal(code, stderr)
			}
			data := response["data"].(map[string]any)
			if len(calls()) != 0 || data["input"].(map[string]any)["resolution"] != tc.want {
				t.Fatal(data, calls())
			}
			ref := data["ref"].(string)
			args = []string{"inspiration", "images", "submit", "--request-file", file, "--request-id", id, "--json"}
			if code, _, _, stderr = createInvoke(t, append(args, tc.flags...)...); code != 0 {
				t.Fatal(code, stderr)
			}
			args = []string{"inspiration", "tasks", "submit", ref, "--kind", "image", "--request-file", file, "--max-credits", "30", "--json"}
			if code, _, _, stderr = createInvoke(t, append(args, tc.flags...)...); code != 0 {
				t.Fatal(code, stderr)
			}
			got := calls()
			if len(got) != 4 {
				t.Fatal(got)
			}
			for _, call := range got {
				input := call.Body["input"].(map[string]any)
				if _, exists := input["quality"]; exists {
					t.Fatalf("%s: added an unrequested quality tier", call.Path)
				}
				if input["resolution"] != tc.want {
					t.Fatalf("%s: got %+v", call.Path, input)
				}
			}
			unchanged, err := os.ReadFile(file)
			if err != nil || string(unchanged) != raw {
				t.Fatal("source JSON changed", err)
			}
		})
	}
}

func TestImageResolutionInvalidValueStopsBeforeNetwork(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name, field string
		flags       []string
	}{
		{"empty_json", `,"resolution":""`, nil},
		{"null_json", `,"resolution":null`, nil},
		{"number_json", `,"resolution":2`, nil},
		{"empty_flag", "", []string{"--resolution", ""}},
		{"space_flag", "", []string{"--resolution", " 2K"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
			file := filepath.Join(t.TempDir(), "request.json")
			if err := os.WriteFile(file, []byte(`{"n":1`+tc.field+`}`), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"inspiration", "images", "submit", "--request-file", file, "--request-id", id, "--json"}
			code, _, _, stderr := createInvoke(t, append(args, tc.flags...)...)
			if code != 2 || len(calls()) != 0 || !strings.Contains(stderr, "resolution") {
				t.Fatal(code, stderr, calls())
			}
		})
	}
}

func TestImageResolutionUnsupportedDefaultNeverUpgrades(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	for _, route := range []string{"direct", "ref"} {
		t.Run(route, func(t *testing.T) {
			_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/agent/creation/preview" {
					t.Errorf("unexpected paid submission: %s", r.URL.Path)
				}
				var body struct {
					Input struct {
						Resolution string `json:"resolution"`
					} `json:"input"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.Input.Resolution != "1K" {
					t.Errorf("unexpected resolution: %q", body.Input.Resolution)
				}
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":"unsupported specification"}`)
			})
			cfg, _ := config.Load()
			system := cfg.Environments["testing"]["create"]
			system.Organization = "org-a"
			cfg.Environments["testing"]["create"] = system
			if err := config.Save(cfg); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "request.json")
			if err := os.WriteFile(file, []byte(`{"model":"fixture","prompt":"demo","n":1,"resolution":"2K"}`), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"inspiration", "images", "submit", "--request-file", file, "--request-id", id, "--json"}
			if route == "ref" {
				code, response, _, stderr := createInvoke(t, "inspiration", "images", "prepare", "--request-file", file, "--request-id", id, "--json")
				if code != 0 {
					t.Fatal(code, stderr)
				}
				ref := response["data"].(map[string]any)["ref"].(string)
				args = []string{"inspiration", "tasks", "submit", ref, "--kind", "image", "--request-file", file, "--max-credits", "30", "--json"}
			}
			code, _, _, stderr := createInvoke(t, args...)
			if code == 0 || len(calls()) != 1 {
				t.Fatal("submission retried/upgraded", code, stderr, calls())
			}
		})
	}
}

func TestImageResolutionFlagRejectsOtherTaskKindsBeforeNetwork(t *testing.T) {
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	for _, kind := range []string{"video", "tiktok"} {
		code, _, _, stderr := createInvoke(t, "inspiration", "tasks", "submit", "not-a-reference", "--kind", kind, "--request-file", "not-read.json", "--max-credits", "10", "--resolution", "1K", "--json")
		if code != 2 || !strings.Contains(stderr, "--resolution 仅用于") || len(calls()) != 0 {
			t.Fatal(code, stderr, calls())
		}
	}
}

func TestImageModelCatalogFailureReturnsPublicDiagnostic(t *testing.T) {
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/creation/models" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusBadGateway)
		fmt.Fprint(w, `{"code":"IMAGE_MODEL_CATALOG_INVALID","error":"private response detail"}`)
	})
	code, _, stdout, stderr := createInvoke(t, "inspiration", "images", "models", "--json")
	if code == 0 || stdout != "" || len(calls()) != 1 ||
		!strings.Contains(stderr, "IMAGE_MODEL_CATALOG_INVALID") ||
		!strings.Contains(stderr, "图片模型目录格式无效") || strings.Contains(stderr, "private response detail") {
		t.Fatal(code, stdout, stderr, calls())
	}
}

func TestImageResolutionCatalogExactMatchAndIsolation(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/agent/creation/models" {
			fmt.Fprint(w, `{"items":[{"model":"other","priced_combinations":[{"size":"9:16","resolution":"1k"}]},{"model":"fixture","priced_combinations":[{"size":"1:1","resolution":"1k"},{"size":"9:16","quality":"high","resolution":"1k"},{"size":"9:16","resolution":"2k"},{"size":"9:16","resolution":"2K"}]}]}`)
			return
		}
		fmt.Fprintf(w, `{"id":%q,"kind":"image","state":"processing","billingState":"held","priceCredits":"30.0"}`, id)
	})
	file := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(file, []byte(`{"model":"fixture","size":"9:16","prompt":"demo","n":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	for i, res := range []string{"1K", "2K"} {
		code, _, _, stderr := createInvoke(t, "inspiration", "images", "submit", "--resolution", res, "--request-file", file, "--request-id", id, "--json")
		if code != 0 {
			t.Fatal(stderr)
		}
		history := calls()
		if len(history) != 3*(i+1) {
			t.Fatal(history)
		}
		for _, call := range history[i*3+1:] {
			if call.Body["input"].(map[string]any)["resolution"] != res {
				t.Fatal(history)
			}
		}
	}
}
