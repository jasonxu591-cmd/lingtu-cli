package lingtuai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
)

func api(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	c := core.NewClient(s.URL, "ai-test-key", "x-api-key", "lingtuai", "test")
	return New(c, "testing")
}
func TestSubmitAndPartialSchedule(t *testing.T) {
	posts := 0
	phase := 0
	c := api(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "ai-test-key" || r.Header.Get("Authorization") != "" {
			t.Error("wrong credential header")
		}
		if r.Method == "POST" {
			posts++
			if r.URL.Path != "/v1/ai/schedule/create" {
				t.Error(r.URL.Path)
			}
			var p map[string]any
			json.NewDecoder(r.Body).Decode(&p)
			if p["type"] != "VIDEO_GENERATION" || len(p["taskId"].(string)) != 8 || p["nums"] != float64(2) {
				t.Error(p)
			}
			fmt.Fprint(w, `{"code":0,"data":{"scheduleId":9007199254740993,"taskIds":["a","b"]}}`)
			return
		}
		if r.URL.Query().Get("scheduleId") != "9007199254740993" {
			t.Error(r.URL.String())
		}
		rows := `{"taskId":"a","scheduleId":"9007199254740993","type":"VIDEO_GENERATION","status":"COMPLETED","customResult":{"videoUrl":"https://cdn.example/video.mp4","coverUrl":"https://cdn.example/cover.jpg"}}`
		if phase > 0 {
			rows += `,{"taskId":"b","type":"VIDEO_GENERATION","status":"COMPLETED","resultUrl":"https://cdn.example/b.mp4"}`
		}
		fmt.Fprintf(w, `{"code":0,"data":[%s]}`, rows)
	})
	g := tasks.Generation{Prompt: "product", Model: "wan3.0-video", Count: 2}
	Defaults("content-video", &g)
	submitted, e := c.Submit(context.Background(), "content-video", g)
	if e != nil {
		t.Fatal(e)
	}
	ref, e := tasks.Decode(submitted.Ref)
	if e != nil || ref.ID != "9007199254740993" {
		t.Fatal(ref, e)
	}
	partial, e := c.Get(context.Background(), ref)
	if e != nil || partial.Status != "running" || len(partial.Artifacts) != 1 || strings.Contains(partial.Artifacts[0].URL, "cover") {
		t.Fatal(partial, e)
	}
	phase = 1
	complete, e := c.Get(context.Background(), ref)
	if e != nil || complete.Status != "succeeded" || len(complete.Artifacts) != 2 || posts != 1 {
		t.Fatal(complete, e, posts)
	}
}
func TestSubmitNeverRetriesAndPreservesOperationID(t *testing.T) {
	for _, body := range []string{`oops`, `{"code":0,"data":{}}`, `{"code":42,"data":{}}`} {
		t.Run(body, func(t *testing.T) {
			posts := 0
			c := api(t, func(w http.ResponseWriter, r *http.Request) { posts++; fmt.Fprint(w, body) })
			g := tasks.Generation{Prompt: "x", Model: "wan3.0-video", Count: 1}
			Defaults("content-video", &g)
			_, e := c.Submit(context.Background(), "content-video", g)
			if e == nil || posts != 1 || core.Classify(e).OperationID == "" {
				t.Fatal(e, posts)
			}
		})
	}
}
func TestGetRejectsWrongTypeAndUnknownState(t *testing.T) {
	for _, tc := range []struct {
		row   string
		err   bool
		state string
	}{
		{`{"taskId":"x","type":"IMAGE_GENERATION","status":"COMPLETED"}`, true, ""},
		{`{"taskId":"x","type":"VIDEO_GENERATION","status":"ALIEN"}`, false, "unknown"},
		{`{"taskId":"x","type":"VIDEO_GENERATION","status":"COMPLETED","customResult":{"coverUrl":"https://cdn.example/cover.jpg"}}`, false, "unknown"},
		{`{"taskId":"x","type":"VIDEO_GENERATION","status":"FAILED"}`, false, "failed"},
	} {
		c := api(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"code":0,"data":[%s]}`, tc.row) })
		r := tasks.Reference{ID: "s", System: "lingtuai", Capability: "content-video", Count: 1}
		got, e := c.Get(context.Background(), r)
		if (e != nil) != tc.err || (!tc.err && got.Status != tc.state) {
			t.Fatal(got, e)
		}
	}
}
func TestValidateBeforeUploadOrGeneration(t *testing.T) {
	requests := 0
	c := api(t, func(w http.ResponseWriter, r *http.Request) { requests++ })
	for _, g := range []tasks.Generation{
		{Prompt: "x", Model: "gemini-omni-video", Count: 1, Params: map[string]any{"size": "480x854", "seconds": 10}},
		{Prompt: "x", Model: "wan3.0-video", Count: 1, Params: map[string]any{"size": "480x854", "seconds": 31}},
		{Prompt: "x", Model: "wan3.0-video", Count: 1, Params: map[string]any{"size": "480x854", "seconds": 15, "prompt": "override"}},
	} {
		if _, e := c.Submit(context.Background(), "content-video", g); e == nil {
			t.Fatal("invalid request accepted")
		}
	}
	if requests != 0 {
		t.Fatal(requests)
	}
}
func TestStreamValidation(t *testing.T) {
	for _, tc := range []struct {
		body   string
		valid  bool
		prompt string
	}{
		{"data:{\"status\":\"streaming\",\"result\":\"hello\",\"id\":9007199254740993}\ndata: {\"status\":\"streaming\",\"result\":\" world\",\"id\":9007199254740993}\ndata:{\"status\":\"done\",\"result\":\"duplicate\"}\n", true, "hello world"},
		{"data: {\"status\":\"streaming\",\n" + "data: \"result\":\"text\"}\n\ndata: [DONE]\n", true, "text"},
		{"data:{\"status\":\"streaming\",\"result\":\"legacy eof\"}\n", true, "legacy eof"},
		{"data:{\"status\":\"streaming\",\"result\":\"x\",\"id\":1}\ndata:{\"status\":\"done\",\"id\":2}\n", false, ""},
		{"data:{\"status\":\"done\"}\n", false, ""},
		{"data:{\"status\":\"streaming\",\"result\":3}\n", false, ""},
		{"data:{\"status\":\"error\",\"result\":\"secret\"}\n", false, ""},
		{"data:broken\n", false, ""},
	} {
		got, e := parseStream(strings.NewReader(tc.body))
		if (e == nil) != tc.valid || (tc.valid && got.Prompt != tc.prompt) {
			t.Fatalf("%q: %#v %v", tc.body, got, e)
		}
	}
}
func TestUnderstandOneRequest(t *testing.T) {
	posts := 0
	c := api(t, func(w http.ResponseWriter, r *http.Request) {
		posts++
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["type"] != "REPLICATION" || body["url"] != "https://example.com/video" {
			t.Error(body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data:{\"status\":\"streaming\",\"result\":\"brief\"}\ndata:{\"status\":\"done\"}\n")
	})
	got, e := c.Understand(context.Background(), "https://example.com/video", "", "FILE")
	if e != nil || got.Prompt != "brief" || posts != 1 {
		t.Fatal(got, e, posts)
	}
}

func TestImportedDirectTaskAndEncodedIDs(t *testing.T) {
	c := api(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ai/task/query" || r.URL.Query().Get("taskId") != "x/+&?" {
			t.Error(r.URL.String())
		}
		fmt.Fprint(w, `{"code":0,"data":{"taskId":"x/+&?","scheduleId":"different","type":"IMAGE_GENERATION","status":"COMPLETED","resultUrl":"https://cdn.example/image.png"}}`)
	})
	got, e := c.Get(context.Background(), tasks.Reference{ID: "x/+&?", Query: "task", Capability: "content-image", Count: 1})
	if e != nil || got.Status != "succeeded" {
		t.Fatal(got, e)
	}
}

func TestExtImageSizeDefaultsAndValidation(t *testing.T) {
	g := tasks.Generation{Model: "gpt-image-2.5-ext-flare", Prompt: "page", Count: 1}
	Defaults("content-image", &g)
	if g.Params["size"] != "1920x1080" {
		t.Fatal(g)
	}
	if err := Validate("content-image", g); err != nil {
		t.Fatal(err)
	}
	g.Params["size"] = "invalid"
	if Validate("content-image", g) == nil {
		t.Fatal("invalid size accepted")
	}
}
