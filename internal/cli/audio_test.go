package cli

import (
	"encoding/json"
	"fmt"
	local "github.com/jasonxu591-cmd/lingtu-cli/internal/audio"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func audioSetup(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	origin, _ := ideaSetup(t, handler)
	c := config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"audio": {Origin: origin}, "create": {Origin: origin}}}}
	if e := config.Save(c); e != nil {
		t.Fatal(e)
	}
	t.Setenv("LINGTU_TESTING_AUDIO_API_KEY", "ltak_"+strings.Repeat("a", 43))
	return origin
}
func TestAudioSubmitResumeQueryAndExport(t *testing.T) {
	posts := 0
	key := ""
	settled := false
	audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/audio/tts/estimate":
			fmt.Fprint(w, `{"organizationId":"personal","available":"100.0","expected":10,"maximum":12}`)
		case "/api/audio/tts/jobs":
			if r.Header.Get("X-Audio-Max-Units") != "120" {
				t.Error("missing preview limit")
			}
			posts++
			k := r.Header.Get("Idempotency-Key")
			if key != "" && key != k {
				t.Error("new key on resume")
			}
			key = k
			w.WriteHeader(202)
			fmt.Fprint(w, `{"jobId":"job"}`)
		case "/api/audio/tts/jobs/job":
			fmt.Fprintf(w, `{"id":"job","state":"succeeded","billingState":%q,"subtitle":{"sentences":[{"start_time":0,"end_time":1234,"text":"hello"}]}}`, map[bool]string{true: "settled", false: "capturing"}[settled])
		default:
			t.Error(r.URL.Path)
		}
	})
	code, v, _, err := createInvoke(t, "audio", "speak", "--text", "hello", "--voice", "real", "--json")
	if code != 0 {
		t.Fatal(err)
	}
	op := v["data"].(map[string]any)["operation"].(string)
	if code, _, _, err = createInvoke(t, "audio", "speak", "--resume", op, "--json"); code != 0 || posts != 1 {
		t.Fatal(posts, err)
	}
	target := filepath.Join(t.TempDir(), "out.srt")
	if code, _, _, _ = createInvoke(t, "audio", "download", "--operation", op, "--format", "srt", "--output", target, "--json"); code == 0 {
		t.Fatal("unsettled exported")
	}
	settled = true
	if code, _, _, err = createInvoke(t, "audio", "download", "--operation", op, "--format", "srt", "--output", target, "--json"); code != 0 {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(target)
	if !strings.Contains(string(b), "00:00:01,234") {
		t.Fatal(string(b))
	}
	if code, _, _, _ = createInvoke(t, "audio", "speak", "--resume", op, "--text", "changed", "--json"); code == 0 || posts != 1 {
		t.Fatal("changed resume accepted")
	}
}
func TestAudioAmbiguousUploadPersistsAndExplicitlyRecovers(t *testing.T) {
	posts := 0
	key := ""
	origin := audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
		posts++
		if posts == 1 {
			key = r.Header.Get("Idempotency-Key")
			w.WriteHeader(503)
			return
		}
		if key != r.Header.Get("Idempotency-Key") {
			t.Error("key changed")
		}
		fmt.Fprint(w, `{"id":"job"}`)
	})
	src := filepath.Join(t.TempDir(), "a.mp3")
	os.WriteFile(src, []byte("audio"), 0600)
	code, _, _, stderr := createInvoke(t, "audio", "transcribe", "--file", src, "--json")
	if code == 0 || posts != 1 {
		t.Fatal(code, posts)
	}
	var response struct {
		Error struct {
			Operation string `json:"operation_id"`
		}
	}
	if e := json.Unmarshal([]byte(stderr), &response); e != nil {
		t.Fatal(stderr, e)
	}
	id := response.Error.Operation
	if id == "" {
		t.Fatal(stderr)
	}
	o, e := local.Load(id, "testing", origin)
	if e != nil || o.State != "unknown" {
		t.Fatal(o, e)
	}
	os.WriteFile(src, []byte("changed"), 0600)
	if c, _, _, _ := createInvoke(t, "audio", "transcribe", "--resume", id, "--json"); c == 0 || posts != 1 {
		t.Fatal("changed file submitted")
	}
	os.WriteFile(src, []byte("audio"), 0600)
	if c, _, _, err := createInvoke(t, "audio", "transcribe", "--resume", id, "--json"); c != 0 || posts != 2 {
		t.Fatal(posts, err)
	}
}
func TestAudioLegacyLogoutIsolation(t *testing.T) {
	origin := audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/credits/status" {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `{"state":"needs-authorization"}`)
	})
	t.Setenv("LINGTU_TESTING_AUDIO_API_KEY", "")
	secret := "ltak_" + strings.Repeat("x", 43)
	if e := credentials.Set("testing", "create", origin, secret); e != nil {
		t.Fatal(e)
	}
	if err := credentials.Set("testing", "audio", origin, secret); err != nil {
		t.Fatal(err)
	}
	if c, _, _, e := createInvoke(t, "auth", "logout", "--system", "audio", "--json"); c != 0 {
		t.Fatal(e)
	}
	if k, _, _ := credentials.Get("testing", "create", origin); k != secret {
		t.Fatal("source key removed")
	}
	if k, _, _ := credentials.Get("testing", "audio", origin); k != "" {
		t.Fatal("audio key remains")
	}
}

func TestAudioWaitStopsForReviewAndUnknownState(t *testing.T) {
	state := "needs_review"
	calls := 0
	audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprintf(w, `{"id":"job","state":%q,"billingState":"held","url":"https://invalid.example/secret","subtitle":{"text":"secret"}}`, state)
	})
	for _, value := range []string{"needs_review", "future-state"} {
		state = value
		if code, _, out, stderr := createInvoke(t, "audio", "status", "--kind", "speak", "--id", "job", "--wait", "--json"); code == 0 || strings.Contains(out+stderr, "secret") {
			t.Fatal(code, out, stderr)
		}
	}
	if calls != 2 {
		t.Fatal("kept polling", calls)
	}
}
func TestAudioBrowserLoginDoesNotReuseAnotherProductsKey(t *testing.T) {
	calls := 0
	origin := audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/agent/auth" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected authenticated request", r.URL.Path)
		}
		fmt.Fprint(w, `{"accountOrigin":"https://login.lingtuzaowu.com","deviceAuthorization":false}`)
	})
	t.Setenv("LINGTU_TESTING_AUDIO_API_KEY", "")
	if code, _, _, _ := createInvoke(t, "login", "--system", "audio", "--no-browser", "--json"); code == 0 {
		t.Fatal("accepted unavailable browser flow")
	}
	if k, _, _ := credentials.Get("testing", "audio", origin); k != "" || calls != 0 {
		t.Fatal("silently reused or saved without approval")
	}
}

func TestAudioRateLimitWaitRespectsDeadlineWithoutSubmitting(t *testing.T) {
	var calls atomic.Int32
	audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" {
			t.Error("submitted during wait")
		}
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(429)
	})
	if c, _, _, e := createInvoke(t, "audio", "status", "--kind", "speak", "--id", "job", "--wait", "--wait-timeout", "30ms", "--json"); c == 0 || !strings.Contains(e, "timeout") || calls.Load() != 1 {
		t.Fatal(c, calls.Load(), e)
	}
}

func TestDubbingUsesCreationWithExplicitTeamOnly(t *testing.T) {
	for _, org := range []string{"", "team-a"} {
		audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/audio/voices" || r.Header.Get("X-Organization-Id") != org || r.Header.Get("Authorization") != "Bearer ltak_"+strings.Repeat("x", 43) {
				t.Error("incorrect workspace or credential")
			}
			fmt.Fprint(w, `{"voices":[]}`)
		})
		args := []string{"audio", "voices", "--json"}
		if org != "" {
			args = append(args, "--organization", org)
		}
		if code, _, _, e := createInvoke(t, args...); code != 0 {
			t.Fatal(e)
		}
	}
}

func TestAudioSpeakModels(t *testing.T) {
	for _, model := range []string{"", "default", "doubao-audio-1.5", "qwen-audio-1.7"} {
		want := model
		if want == "" {
			want = "default"
		}
		t.Run("model="+model, func(t *testing.T) {
			var calls atomic.Int32
			audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model string `json:"model"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != want {
					t.Errorf("model=%q want %q err=%v", body.Model, want, err)
				}
				calls.Add(1)
				switch r.URL.Path {
				case "/api/audio/tts/estimate":
					fmt.Fprint(w, `{"organizationId":"personal","available":"100","expected":10,"maximum":12}`)
				case "/api/audio/tts/jobs":
					fmt.Fprint(w, `{"jobId":"job"}`)
				default:
					t.Error(r.URL.Path)
				}
			})
			args := []string{"audio", "speak", "--voice", "real", "--text", "你好", "--json"}
			if model != "" {
				args = append(args, "--model", model)
			}
			code, v, _, stderr := createInvoke(t, args...)
			if code != 0 || calls.Load() != 2 {
				t.Fatal(stderr, calls.Load())
			}
			op := v["data"].(map[string]any)["operation"].(string)
			if code, _, _, _ := createInvoke(t, "audio", "speak", "--resume", op, "--model", "default", "--json"); code == 0 {
				t.Fatal("resume accepted model")
			}
		})
	}
}
