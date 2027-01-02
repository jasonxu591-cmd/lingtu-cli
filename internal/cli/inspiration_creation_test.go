package cli

import (
	"encoding/json"
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreationDirectSubmitReadAndValidation(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":%q,"kind":"tiktok","state":"processing","billingState":"held","priceCredits":"10.0","result":null}`, id)
	})
	code, result, _, stderr := createInvoke(t, "inspiration", "extract", "submit", "https://www.tiktok.com/@fixture/photo/123", "--request-id", id, "--json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	data := result["data"].(map[string]any)
	ref := data["ref"].(string)
	if code, _, _, err := createInvoke(t, "inspiration", "tasks", "get", ref, "--json"); code != 0 {
		t.Fatal(code, err)
	}
	got := calls()
	if len(got) != 3 || got[1].Body["kind"] != "tiktok" || got[1].Body["requestId"] != id || got[1].Body["maxCredits"] != "10.0" || got[1].Path != "/api/agent/creation/tasks" || got[2].Method != "GET" {
		t.Fatal(got)
	}
	for _, call := range got {
		if !strings.HasPrefix(call.Auth, "Bearer ltak_") {
			t.Fatal("central key not used")
		}
	}
	if code, _, _, _ := createInvoke(t, "inspiration", "extract", "submit", "https://tiktok.com.evil.test/a", "--json"); code != 2 {
		t.Fatal("bad url accepted", code)
	}
	if code, _, _, _ := createInvoke(t, "inspiration", "extract", "submit", "https://tiktok.com/@fixture/photo/123", "--max-credits", "0", "--json"); code != 2 {
		t.Fatal("zero budget accepted", code)
	}
	if len(calls()) != 3 {
		t.Fatal("invalid request reached backend")
	}
}
func TestCreationTimeoutPreservesRefWithoutReplay(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(503)
		fmt.Fprint(w, `{"error":"not configured"}`)
	})
	code, _, _, stderr := createInvoke(t, "inspiration", "extract", "submit", "https://tiktok.com/@fixture/photo/123", "--request-id", id, "--json")
	if code == 0 || !strings.Contains(stderr, `"ref":"lt1_`) || !strings.Contains(stderr, id) {
		t.Fatal(code, stderr)
	}
	if len(calls()) != 2 {
		t.Fatal("request replayed")
	}
}
func TestCreationImageSubmitUsesRequestFileAndStandaloneReferenceExport(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/agent/creation/models" {
			fmt.Fprint(w, `{"items":[{"model":"fixture","priced_combinations":[{"size":"1:1","quality":"flare","resolution":"1k"}]}]}`)
			return
		}
		fmt.Fprintf(w, `{"id":%q,"kind":"image","state":"processing","priceCredits":"30.0","billingState":"held"}`, id)
	})
	file := filepath.Join(t.TempDir(), "input.json")
	request := map[string]any{"model": "fixture", "prompt": "original product", "size": "1:1", "resolution": "1K", "quality": "flare", "n": 1}
	body, _ := json.Marshal(request)
	if err := os.WriteFile(file, body, 0600); err != nil {
		t.Fatal(err)
	}
	if code, _, _, err := createInvoke(t, "inspiration", "images", "submit", "--request-file", file, "--request-id", id, "--json"); code != 0 {
		t.Fatal(code, err)
	}
	got := calls()
	if len(got) != 3 || got[1].Body["input"].(map[string]any)["resolution"] != "1k" || got[2].Body["input"].(map[string]any)["resolution"] != "1k" || got[2].Body["maxCredits"] != "30" || got[2].Path != "/api/agent/creation/tasks" || got[2].Body["kind"] != "image" || got[2].Body["input"].(map[string]any)["prompt"] != "original product" {
		t.Fatal(got)
	}
	target := filepath.Join(t.TempDir(), "skills")
	if code, _, _, err := createInvoke(t, "skills", "export", "--directory", target, "--json"); code != 0 {
		t.Fatal(code, err)
	}
	if _, err := os.Stat(filepath.Join(target, "lingtu-content-inspiration", "references", "creation.md")); err != nil {
		t.Fatal("creation guide missing from embedded skill", err)
	}
}

func TestCreationPrepareIsLocalAndSubmitUsesOriginalInput(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":%q,"kind":"image","state":"processing","priceCredits":"60.0","billingState":"held"}`, id)
	})
	file := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(file, []byte(`{"model":"fixture","prompt":"two images","n":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	code, result, _, stderr := createInvoke(t, "inspiration", "images", "prepare", "--request-file", file, "--request-id", id, "--json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	data := result["data"].(map[string]any)
	if len(calls()) != 0 || data["maxCredits"] != "60" || data["requestId"] != id {
		t.Fatal(data, calls())
	}
	ref := data["ref"].(string)
	if code, _, _, stderr = createInvoke(t, "inspiration", "tasks", "submit", ref, "--kind", "image", "--request-file", file, "--max-credits", "60", "--json"); code != 0 {
		t.Fatal(code, stderr)
	}
	got := calls()
	if len(got) != 2 || got[1].Path != "/api/agent/creation/tasks" || got[1].Body["requestId"] != id || got[1].Body["maxCredits"] != "60" || got[1].Body["input"].(map[string]any)["prompt"] != "two images" {
		t.Fatal(got)
	}
}

func TestImageSubmitPreservesCapAboveCatalogEstimate(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	const catalogEstimate = "31.5"
	const quote = "32.8"
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/agent/creation/models":
			fmt.Fprint(w, `{"items":[{"model":"gpt-image-2.6-flare","priced_combinations":[{"size":"9:16","quality":"medium","resolution":"1K"}]}]}`)
		case "/api/agent/creation/preview":
			fmt.Fprintf(w, `{"organizationId":"org-a","organizationName":"公司团队","availableCredits":"900.0","estimatedCredits":%q}`, catalogEstimate)
		case "/api/agent/creation/tasks":
			var request struct {
				MaxCredits string `json:"maxCredits"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			if request.MaxCredits != quote {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":"算力预算不足"}`)
				return
			}
			fmt.Fprintf(w, `{"id":%q,"kind":"image","state":"queued","billingState":"held","priceCredits":%q}`, id, quote)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	selectFixtureWorkspace(t, "org-a")
	file := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(file, []byte(`{"model":"gpt-image-2.6-flare","prompt":"white cup","size":"9:16","resolution":"1k","quality":"medium","n":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"inspiration", "images", "submit", "--request-file", file, "--resolution", "1k", "--request-id", id, "--json"}
	if code, _, _, err := createInvoke(t, append(args, "--max-credits", "31.4")...); code == 0 || len(calls()) != 2 {
		t.Fatal("should stop before submission when the explicit cap is too low", code, err, calls())
	}
	code, result, _, stderr := createInvoke(t, append(args, "--max-credits", quote)...)
	if code != 0 {
		t.Fatal(code, stderr)
	}
	task := result["data"].(map[string]any)["task"].(map[string]any)
	if len(calls()) != 5 || calls()[4].Body["input"].(map[string]any)["resolution"] != "1K" || calls()[4].Body["maxCredits"] != quote || task["priceCredits"] != quote || task["billingState"] != "held" {
		t.Fatal(calls(), task)
	}
}

func creationSetup(t *testing.T, handler http.HandlerFunc) (string, func() []ideaCall) {
	t.Helper()
	origin, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/agent/creation/preview" {
			var b struct {
				Kind  string `json:"kind"`
				Input struct {
					N int `json:"n"`
				} `json:"input"`
			}
			json.NewDecoder(r.Body).Decode(&b)
			price := "10.0"
			if b.Kind == "image" {
				price = fmt.Sprintf("%d.0", 30*max(1, b.Input.N))
			}
			fmt.Fprintf(w, `{"organizationId":"org-a","organizationName":"公司团队","availableCredits":"900.0","estimatedCredits":%q}`, price)
			return
		}
		handler(w, r)
	})
	cfg, _ := config.Load()
	s := cfg.Environments["testing"]["create"]
	s.Organization = "org-a"
	cfg.Environments["testing"]["create"] = s
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	return origin, calls
}

func TestMultiPlatformExtractionPreservesSignedURLAndBudget(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	source := "https://www.xiaohongshu.com/explore/abc?xsec_token=a%2Bb&xsec_source=pc_share"
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":%q,"kind":"tiktok","state":"processing","billingState":"held","priceCredits":"10.0"}`, id)
	})
	code, _, _, stderr := createInvoke(t, "inspiration", "extract", "submit", source, "--request-id", id, "--json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	got := calls()
	if len(got) != 2 || got[1].Body["kind"] != "tiktok" || got[1].Body["maxCredits"] != "10.0" || got[1].Body["input"].(map[string]any)["url"] != source {
		t.Fatal(got)
	}
	code, _, _, _ = createInvoke(t, "inspiration", "extract", "submit", source, "--max-credits", "9", "--json")
	if code == 0 || len(calls()) != 3 {
		t.Fatal("budget cap not enforced before paid submission", code, calls())
	}
}

// Match extraction's object-array contract, rather than image generation's string array.
func TestExtractionObjectImagesAndCaptionSurviveSubmitGetAndDownload(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	const body = "那天我只是拍下了窗边的一束光。\n后来才明白，陪伴藏在这些微小的日常里。"
	for _, count := range []int{1, 2} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			images := make([]map[string]any, count)
			for i := range images {
				images[i] = map[string]any{"id": fmt.Sprint("media-", i), "url": fmt.Sprintf("https://cdn.example/%d.jpg", i), "width": 1080, "height": 1440}
			}
			result := map[string]any{"images": images, "imageCount": count, "title": "窗边的光", "body": body, "coverOnly": false, "videoUrl": nil, "originalAuthor": "fixture", "imageSource": "stored", "imagesMayExpire": false}
			_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(map[string]any{"id": id, "kind": "tiktok", "state": "completed", "billingState": "captured", "priceCredits": "10.0", "chargedCredits": "10.0", "result": result})
			})
			code, response, _, stderr := createInvoke(t, "inspiration", "extract", "submit", "https://www.xiaohongshu.com/explore/fixture", "--request-id", id, "--json")
			if code != 0 {
				t.Fatal(code, stderr)
			}
			data := response["data"].(map[string]any)
			ref := data["ref"].(string)
			check := func(task map[string]any) {
				t.Helper()
				got := task["result"].(map[string]any)
				if got["body"] != body || got["title"] != "窗边的光" || got["imageCount"] != float64(count) || task["chargedCredits"] != "10.0" {
					t.Fatalf("lost content/billing: %+v", task)
				}
				items := got["images"].([]any)
				if len(items) != count || items[0].(map[string]any)["id"] != "media-0" {
					t.Fatal(items)
				}
			}
			check(data["task"].(map[string]any))
			code, response, _, stderr = createInvoke(t, "inspiration", "tasks", "get", ref, "--json")
			if code != 0 {
				t.Fatal(code, stderr)
			}
			check(response["data"].(map[string]any)["task"].(map[string]any))
			// A pre-existing target stops before any media network request. This proves
			// download decoded the object URLs and reached the existing no-overwrite guard.
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, id+"-01.img"), []byte("existing"), 0600); err != nil {
				t.Fatal(err)
			}
			code, _, _, stderr = createInvoke(t, "inspiration", "tasks", "download", ref, "--directory", dir, "--json")
			if code == 0 || !strings.Contains(stderr, `"type":"conflict"`) || !strings.Contains(stderr, "目标文件已存在") || !strings.Contains(stderr, "窗边的光") {
				t.Fatal(code, stderr)
			}
			got := calls()
			if len(got) != 4 || got[2].Method != "GET" || got[3].Method != "GET" {
				t.Fatal("unexpected replay", got)
			}
		})
	}
}

func TestCreationModelPriceTiers(t *testing.T) {
	for _, kind := range []string{"images", "videos"} {
		t.Run(kind, func(t *testing.T) {
			path := "/api/agent/creation/models"
			if kind == "videos" {
				path = "/api/agent/creation/video-models"
			}
			_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != path {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
				}
				fmt.Fprintf(w, `{"items":[],"videos":[],"query":%q,"priceTiers":[{"value":"economy"}]}`, r.URL.RawQuery)
			})
			base := []string{"inspiration", kind, "models", "--json"}
			for _, tier := range []string{"", "economy", "balanced", "quality"} {
				args := base
				want := ""
				if tier != "" {
					args = append(args, "--price-tier", tier)
					want = "priceTier=" + tier
				}
				code, result, _, stderr := createInvoke(t, args...)
				if code != 0 {
					t.Fatal(code, stderr)
				}
				data := result["data"].(map[string]any)
				if data["query"] != want || data["priceTiers"] == nil {
					t.Fatal(data)
				}
			}
			before := len(calls())
			for _, flags := range [][]string{{"--price-tier="}, {"--price-tier", "cheap"}, {"--price-tier", "economy,quality"}, {"--price-tier", "quality", "--price-tier", "quality"}} {
				code, _, _, stderr := createInvoke(t, append(base, flags...)...)
				if code != 2 || len(calls()) != before {
					t.Fatal(flags, code, stderr)
				}
			}
		})
	}
}

func TestCreationCatalogPreservesMemberRates(t *testing.T) {
	const prices = `{"free":"10.0","basic":"9.5","growth":"9.0","pro":"8.5","elite":"8.0"}`
	for _, tc := range []struct{ kind, key, specs, field string }{
		{"images", "items", "priced_combinations", "priceCreditsPerImage"},
		{"videos", "videos", "prices", "pricePerVideo"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"plan":"growth",%q:[{%q:[{%q:"9.0","memberPrices":%s}]}]}`, tc.key, tc.specs, tc.field, prices)
			})
			code, out, _, stderr := createInvoke(t, "inspiration", tc.kind, "models", "--json")
			if code != 0 {
				t.Fatal(stderr)
			}
			data := out["data"].(map[string]any)
			model := data[tc.key].([]any)[0].(map[string]any)
			spec := model[tc.specs].([]any)[0].(map[string]any)
			rates := spec["memberPrices"].(map[string]any)
			if data["plan"] != "growth" || spec[tc.field] != "9.0" || len(rates) != 5 || rates["free"] != "10.0" || rates["growth"] != spec[tc.field] {
				t.Fatal(data)
			}
		})
	}
}

func TestVideoBillingBasis(t *testing.T) {
	_, calls := creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/creation/video-models" || r.URL.RawQuery != "priceTier=balanced" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"plan":"pro","comparisonDuration":10,"videos":[
		{"model":"mixed","durationOptions":[5,10],"resolutions":["720P","1080P"],"prices":[
		{"billingBasis":"per_video","resolution":"720P","pricePerVideo":"84.5","memberPrices":{"pro":"84.5"}},
		{"resolution":"1080P","pricePerSecond":"10","durationPrices":{"10":{"pro":"92.5"}}}]},
		{"model":"legacy","prices":[{"pricePerVideo":"88"}]},
		{"model":"seconds","prices":[{"billingBasis":"per_second","pricePerSecond":"9.5"}]},
		{"model":"unknown","prices":[{"billingBasis":"other","pricePerSecond":"3"},{"pricePerVideo":"1","pricePerSecond":"2"}]}]}`)
	})
	base := []string{"inspiration", "videos", "models", "--json", "--price-tier", "balanced"}
	for _, tt := range []struct{ basis, model, size, key string }{
		{"per_video", "legacy", "720P", "memberPrices"}, {"per_second", "seconds", "1080P", "durationPrices"},
	} {
		code, result, _, stderr := createInvoke(t, append(base, "--billing-basis", tt.basis)...)
		if code != 0 {
			t.Fatal(stderr)
		}
		data := result["data"].(map[string]any)
		videos := data["videos"].([]any)
		if len(videos) != 2 || videos[1].(map[string]any)["model"] != tt.model || data["plan"] != "pro" || data["comparisonDuration"] == nil {
			t.Fatal(data)
		}
		m := videos[0].(map[string]any)
		prices := m["prices"].([]any)
		if len(prices) != 1 || prices[0].(map[string]any)[tt.key] == nil || fmt.Sprint(m["resolutions"]) != "["+tt.size+"]" || m["durationOptions"] == nil {
			t.Fatal(m)
		}
	}
	for _, flags := range [][]string{{"--billing-basis="}, {"--billing-basis", "video"}, {"--billing-basis", "per_video,per_second"}, {"--billing-basis", "per_video", "--billing-basis", "per_video"}} {
		if code, _, _, _ := createInvoke(t, append(base, flags...)...); code != 2 {
			t.Fatal(flags, code)
		}
	}
	if code, _, _, _ := createInvoke(t, "inspiration", "images", "models", "--billing-basis", "per_video", "--json"); code == 0 || len(calls()) != 2 {
		t.Fatal(code, calls())
	}
}

func TestVideoBillingBasisNoMatch(t *testing.T) {
	creationSetup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"videos":[{"model":"seconds","prices":[{"pricePerSecond":"8"}]}]}`)
	})
	code, result, _, stderr := createInvoke(t, "inspiration", "videos", "models", "--billing-basis=per_video", "--json")
	if code != 0 || len(result["data"].(map[string]any)["videos"].([]any)) != 0 {
		t.Fatal(result, stderr)
	}
}
