package create

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func TestExtractionURLPlatformsAndBoundaries(t *testing.T) {
	for _, raw := range []string{
		"https://www.tiktok.com/@a/photo/1", "https://www.xiaohongshu.com/explore/abc?xsec_token=a%2Bb&xsec_source=pc_share", "https://www.xiaohongshu.com/discovery/item/abc", "https://xhslink.com/a/abc", "https://xhslink.cn/a/abc", "https://www.instagram.com/p/abc/", "https://www.douyin.com/note/123", "https://v.douyin.com/abc/", "https://mp.weixin.qq.com/s/abc",
	} {
		if err := ValidateExtractionURL(raw); err != nil {
			t.Fatal(raw, err)
		}
	}
	for _, raw := range []string{"http://xhslink.com/a", "https://xhslink.com.evil.test/a", "https://evil.tiktok.com.evil.test/a", "https://user@xhslink.com/a", "https://xhslink.com:443/a", "https://xhslink.com/a 分享文案", "https://mp.weixin.qq.com/", "https://example.com/a", "https://xhslink.com/a#fragment"} {
		if ValidateExtractionURL(raw) == nil {
			t.Fatal("accepted invalid source", raw)
		}
	}
}
func TestExtractionRejectsIncompleteAndVideoResults(t *testing.T) {
	for _, raw := range []string{`null`, `{}`, `{"coverOnly":true,"images":["https://cdn.example/cover.jpg"]}`, `{"materialType":"VIDEO","images":["https://cdn.example/cover.jpg"]}`, `{"images":["http://unsafe.example/a.jpg"]}`} {
		if validateExtractedResult(json.RawMessage(raw)) == nil {
			t.Fatal("accepted incomplete", raw)
		}
	}
	if err := validateExtractedResult(json.RawMessage(`{"images":["https://cdn.example/1.jpg","https://cdn.example/2.jpg"]}`)); err != nil {
		t.Fatal(err)
	}
}

func TestExtractionResultBoundaries(t *testing.T) {
	for _, tc := range []struct{ name, raw, message string }{
		{"single", `{"imageCount":1,"images":["https://cdn.example/1.jpg"],"videoUrl":null,"coverOnly":false,"materialType":"IMAGE","body":"招募正文"}`, ""},
		{"object_single", `{"imageCount":1,"images":[{"id":"source:fixture:0","url":"https://cdn.example/1.jpg","width":1080,"height":1440}],"body":"一张图配一段感人的文字\n保留段落"}`, ""},
		{"legacy_single", `{"images":["https://cdn.example/1.jpg"]}`, ""},
		{"multiple", `{"imageCount":2,"images":["https://cdn.example/1.jpg","https://cdn.example/2.jpg"]}`, ""},
		{"missing_images", `{"imageCount":2,"images":["https://cdn.example/1.jpg"]}`, "图集缺失或数量不符"},
		{"zero_count", `{"imageCount":0,"images":["https://cdn.example/1.jpg"]}`, "图集缺失或数量不符"},
		{"video_url", `{"videoUrl":"https://cdn.example/v.mp4","images":["https://cdn.example/cover.jpg"]}`, "结果为视频"},
		{"video_type", `{"materialType":"video","images":["https://cdn.example/cover.jpg"]}`, "结果为视频"},
		{"cover", `{"coverOnly":true,"images":["https://cdn.example/cover.jpg"]}`, "仅含封面"},
		{"malformed", `{"images":[{"url":123}]}`, "结果格式无效"},
		{"invalid_image", `{"images":["http://cdn.example/1.jpg"]}`, "图片地址无效"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateExtractedResult(json.RawMessage(tc.raw))
			if tc.message == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("got %v; want %s", err, tc.message)
			}
		})
	}
	for _, count := range []int{20, 21} {
		images := make([]string, count)
		for i := range images {
			images[i] = "https://cdn.example/page.jpg"
		}
		raw, _ := json.Marshal(map[string]any{"imageCount": count, "images": images})
		err := validateExtractedResult(raw)
		if (err == nil) != (count == 20) {
			t.Fatalf("count=%d: %v", count, err)
		}
	}
}

func TestExtractionCompletedTaskPreservesResultAndBilling(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	for _, count := range []int{1, 2} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			calls := 0
			result := fmt.Sprintf(`{"imageCount":%d,"images":["https://cdn.example/1.jpg"],"body":"招募正文"}`, count)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"id":%q,"kind":"tiktok","state":"completed","billingState":"captured","priceCredits":"10.0","chargedCredits":"10.0","result":%s}`, id, result)
			}))
			defer server.Close()
			client := Client{HTTP: core.NewClient(server.URL, "", "", "create", "test")}
			task, err := client.Creation(context.Background(), "POST", "tiktok", id, nil)
			if calls != 1 || task.BillingState != "captured" || task.ChargedCredits == nil || *task.ChargedCredits != "10.0" || string(task.Result) != result {
				t.Fatalf("lost result or billing: %+v, calls=%d", task, calls)
			}
			if count == 1 {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				e := core.Classify(err)
				if err == nil || e.OperationID != id || e.Task == nil || !strings.Contains(e.Message, "图集缺失或数量不符") {
					t.Fatalf("missing recovery context: %+v", e)
				}
			}
		})
	}
}

func TestCreationImageURLsRejectsMalformedObjects(t *testing.T) {
	for _, raw := range []string{`[{}]`, `[null]`, `[123]`, `[{"url":null}]`, `[{"url":"http://cdn.example/1.jpg"}]`, `[{"url":"https://user:secret@cdn.example/1.jpg"}]`, `{"url":"https://cdn.example/1.jpg"}`} {
		if _, err := CreationImageURLs(json.RawMessage(raw)); err == nil {
			t.Fatal("accepted invalid images", raw)
		}
	}
	raw := `[{"id":"first","url":"https://cdn.example/1.jpg"},{"id":"second","url":"https://cdn.example/2.jpg"}]`
	urls, err := CreationImageURLs(json.RawMessage(raw))
	if err != nil || len(urls) != 2 || urls[0] != "https://cdn.example/1.jpg" || urls[1] != "https://cdn.example/2.jpg" {
		t.Fatal(urls, err)
	}
}

// Reproduce the reported completed/captured single-image GET response. IDs, URLs
// and personal prose are replaced; field presence, nulls and media shape match.
func TestReportedSingleImageTaskGET(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	const raw = `{"id":"11111111-1111-4111-8111-111111111111","kind":"tiktok","state":"completed","billingState":"captured","priceCredits":"10.0","chargedCredits":"10.0","caseId":"fixture-case","caseStatus":"draft","result":{"body":"一张日常照片，配一段独立发布的故事。\n\t\n希望分享生活里微小的温暖～🈶\n#日常[话题]#","title":"一张照片背后的故事","images":[{"id":"fixture-image","url":"https://cdn.example/stored-image.jpg","width":1080,"height":1079}],"metrics":{"likes":"163","saves":"18","views":"0","shares":"19","comments":"239"},"videoUrl":null,"duplicate":false,"fetchedAt":"2026-11-18T06:17:27.091Z","caseStatus":"draft","imageCount":1,"imageSource":"stored","originalUrl":"https://www.xiaohongshu.com/explore/fixture?xsec_token=fixture&xsec_source=pc_feed","originalAuthor":"示例作者","imagesMayExpire":false,"imageStorageVersion":1,"imageTransferPending":false,"videoTransferPending":false}}`
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet || r.URL.Path != "/api/agent/creation/tasks/"+id {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, raw)
	}))
	defer server.Close()
	client := Client{HTTP: core.NewClient(server.URL, "", "", "create", "test")}
	task, err := client.Creation(context.Background(), http.MethodGet, "tasks/"+id, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	var original CreationTask
	if err := json.Unmarshal([]byte(raw), &original); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || task.State != "completed" || task.BillingState != "captured" || task.CaseStatus == nil || *task.CaseStatus != "draft" || task.ChargedCredits == nil || *task.ChargedCredits != "10.0" || string(task.Result) != string(original.Result) {
		t.Fatalf("response changed: %+v calls=%d", task, calls)
	}
	// Show precisely why preview.34 rejected this valid response: its []string
	// decoder reports an object type mismatch, regardless of image count or body.
	var legacy struct {
		Images []string `json:"images"`
	}
	legacyErr, ok := json.Unmarshal(task.Result, &legacy).(*json.UnmarshalTypeError)
	if !ok || legacyErr.Value != "object" || !strings.HasPrefix(legacyErr.Field, "images") {
		t.Fatalf("expected legacy images object/string mismatch, got %v", legacyErr)
	}
}
