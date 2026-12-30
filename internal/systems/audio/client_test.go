package audio

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestContractAndSettlement(t *testing.T) {
	n := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Error("missing auth")
		}
		switch r.URL.Path {
		case "/api/audio/tts/jobs":
			if r.Header.Get("Idempotency-Key") != "original" {
				t.Error("key changed")
			}
			w.WriteHeader(202)
			fmt.Fprint(w, `{"jobId":"id"}`)
		case "/api/audio/recognition/jobs":
			if e := r.ParseMultipartForm(1 << 20); e != nil {
				t.Error(e)
			}
			if len(r.MultipartForm.File["audio"]) != 1 || r.Header.Get("Idempotency-Key") != "original" {
				t.Error("wrong multipart")
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"id":"id"}`)
		default:
			fmt.Fprint(w, `{"id":"id","state":"succeeded","billingState":"capturing","url":"https://private.example","subtitle":{"text":"secret"}}`)
		}
	}))
	defer s.Close()
	c := Client{API: core.NewClient(s.URL, "key", "Authorization", "create", "test")}
	ctx := context.Background()
	if id, e := c.Speak(ctx, Input{Text: "hello", Voice: "real"}, "original"); e != nil || id != "id" {
		t.Fatal(id, e)
	}
	if _, e := c.Transcribe(ctx, "audio.mp3", []byte("audio"), "original"); e != nil {
		t.Fatal(e)
	}
	j, e := c.Get(ctx, "speak", "id")
	if e != nil || j.Ready() || j.URL != "" || j.Subtitle != nil {
		t.Fatal(j, e)
	}
	if _, e := c.Speak(ctx, Input{Text: strings.Repeat("界", TextLimit+1), Voice: "real"}, "new"); e == nil || n != 3 {
		t.Fatal("invalid input submitted", n, e)
	}
	for _, j := range []Job{{State: "new", BillingState: "held"}, {State: "running", BillingState: "needs_review"}, {State: "needs_review", BillingState: "held"}} {
		if j.Pending() {
			t.Fatal(j)
		}
	}
}
func TestRedirectNoCredentialsEscape(t *testing.T) {
	escaped := 0
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { escaped++ }))
	defer dest.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dest.URL, 307) }))
	defer source.Close()
	c := Client{API: core.NewClient(source.URL, "secret", "Authorization", "create", "test")}
	if _, e := c.Speak(context.Background(), Input{Text: "hello", Voice: "real"}, "key"); e == nil || escaped != 0 {
		t.Fatal(e, escaped)
	}
}

func TestHistoryDoesNotExposeUnsettledResults(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"records":[{"url":"private"}],"jobs":[{"id":"j","state":"stored","billingState":"capturing","subtitle":{"text":"private"},"audio_url":"https://private.example"}],"next":null}`)
	}))
	defer s.Close()
	c := Client{API: core.NewClient(s.URL, "key", "Authorization", "create", "test")}
	v, e := c.History(context.Background(), "transcribe", 0)
	if e != nil || strings.Contains(string(v), "private") {
		t.Fatal(string(v), e)
	}
}

func TestSpeechModelLimits(t *testing.T) {
	for _, tc := range []struct {
		model, text string
		rate        int
		valid       bool
	}{
		{"", strings.Repeat("字", 2960), -50, true},
		{"default", strings.Repeat("字", 2961), 0, false},
		{Doubao15, strings.Repeat("😀", 9960), 100, true},
		{Doubao15, strings.Repeat("字", 9961), 0, false},
		{Qwen17, strings.Repeat("😀", 300), 0, true},
		{Qwen17, strings.Repeat("😀", 300) + "字", 0, false},
		{Qwen17, "你好", 1, false},
		{"unknown", "你好", 0, false},
	} {
		err := Validate(Input{Voice: "real", Model: tc.model, Text: tc.text, SpeechRate: tc.rate})
		if (err == nil) != tc.valid {
			t.Errorf("model=%q bytes=%d rate=%d err=%v", tc.model, len(tc.text), tc.rate, err)
		}
	}
}

func TestChargedAmountUsesServerCredits(t *testing.T) {
	const settled = `{"id":"id","state":"succeeded","billingState":"settled","chargedAmount":"10.8"}`
	const pending = `{"id":"pending","state":"running","billingState":"holding","chargedAmount":"12.0"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/id"):
			fmt.Fprint(w, settled)
		case strings.HasSuffix(r.URL.Path, "/pending"):
			fmt.Fprint(w, pending)
		default:
			fmt.Fprintf(w, `{"records":[%s,%s],"jobs":[%s,%s],"next":null}`, settled, pending, settled, pending)
		}
	}))
	defer server.Close()
	c := Client{API: core.NewClient(server.URL, "key", "Authorization", "create", "test")}
	for kind, field := range map[string]string{"speak": "records", "transcribe": "jobs"} {
		for id, want := range map[string]string{"id": "10.8", "pending": ""} {
			j, err := c.Get(context.Background(), kind, id)
			if err != nil || j.ChargedAmount != want {
				t.Fatal(kind, j, err)
			}
		}
		raw, err := c.History(context.Background(), kind, 0)
		var page map[string][]Job
		if err != nil || json.Unmarshal(raw, &page) != nil || len(page[field]) != 2 || page[field][0].ChargedAmount != "10.8" || page[field][1].ChargedAmount != "" {
			t.Fatal(kind, string(raw), err)
		}
	}
}
