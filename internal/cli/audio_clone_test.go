package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	local "github.com/jasonxu591-cmd/lingtu-cli/internal/audio"
	api "github.com/jasonxu591-cmd/lingtu-cli/internal/systems/audio"
)

const cloneUploadID = "11111111-1111-4111-8111-111111111111"
const cloneClipID = "22222222-2222-4222-8222-222222222222"
const cloneVoice = `{"id":42,"name":"pv_abcdefghijkl","nickname":"我的声音","source":"private","reference_duration":2}`

func cloneFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "voice.wav")
	if e := os.WriteFile(p, []byte("mock audio"), 0600); e != nil {
		t.Fatal(e)
	}
	return p
}
func cloneArgs(file string) []string {
	return []string{"audio", "clone", "--file", file, "--name", "我的声音", "--start-ms", "1000", "--end-ms", "3000", "--json"}
}
func cloneErrorOperation(t *testing.T, stderr string) string {
	t.Helper()
	var out struct {
		Error struct {
			ID string `json:"operation_id"`
		}
	}
	if e := json.Unmarshal([]byte(stderr), &out); e != nil || out.Error.ID == "" {
		t.Fatal(stderr, e)
	}
	return out.Error.ID
}

func TestAudioCloneFlowListAndUsePrivateVoice(t *testing.T) {
	counts := map[string]int{}
	key := ""
	origin := audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
		counts[r.URL.Path]++
		if r.Header.Get("Authorization") == "" {
			t.Error("missing auth")
		}
		switch r.URL.Path {
		case "/api/audio/voice-uploads":
			if e := r.ParseMultipartForm(1 << 20); e != nil {
				t.Error(e)
			}
			f, h, e := r.FormFile("audio")
			if e != nil {
				t.Error(e)
				return
			}
			defer f.Close()
			b, _ := io.ReadAll(f)
			if string(b) != "mock audio" || h.Filename != "voice.wav" || len(r.MultipartForm.File) != 1 {
				t.Error("wrong upload")
			}
			fmt.Fprintf(w, `{"id":%q,"duration":4,"expires_at":"2099-01-01T00:00:00Z"}`, cloneUploadID)
		case "/api/audio/voice-uploads/" + cloneUploadID + "/clips":
			var in map[string]int
			json.NewDecoder(r.Body).Decode(&in)
			if len(in) != 2 || in["start_ms"] != 1000 || in["end_ms"] != 3000 {
				t.Error(in)
			}
			fmt.Fprintf(w, `{"id":%q,"duration":2}`, cloneClipID)
		case "/api/audio/my-voices":
			if r.Method == "GET" {
				fmt.Fprintf(w, `{"voices":[%s]}`, cloneVoice)
				return
			}
			key = r.Header.Get("Idempotency-Key")
			if key == "" {
				t.Error("missing create key")
			}
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			if in["clip_id"] != cloneClipID || in["name"] != "我的声音" || len(in) != 2 {
				t.Error(in)
			}
			fmt.Fprintf(w, `{"voice":%s}`, cloneVoice)
		case "/api/audio/tts/estimate":
			fmt.Fprint(w, `{"organizationId":"personal","available":"200","expected":8,"maximum":16}`)
		case "/api/audio/tts/jobs":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			if in["voice"] != "pv_abcdefghijkl" {
				t.Error(in)
			}
			fmt.Fprint(w, `{"jobId":"private-tts"}`)
		default:
			t.Error(r.URL.Path)
		}
	})
	code, v, _, stderr := createInvoke(t, cloneArgs(cloneFile(t))...)
	if code != 0 {
		t.Fatal(stderr)
	}
	data := v["data"].(map[string]any)
	op := data["operation"].(string)
	if key != op || data["voice"].(map[string]any)["name"] != "pv_abcdefghijkl" || counts["/api/audio/tts/jobs"] != 0 {
		t.Fatal(data, counts)
	}
	o, e := local.Load(op, "testing", origin)
	if e != nil || o.State != "saved" || o.VoiceClip == nil || o.VoiceUpload == nil {
		t.Fatal(o, e)
	}
	os.Remove(o.Source)
	if code, _, _, stderr = createInvoke(t, "audio", "clone", "--resume", op, "--json"); code != 0 || counts["/api/audio/voice-uploads"] != 1 || counts["/api/audio/my-voices"] != 1 {
		t.Fatal(code, stderr, counts)
	}
	if code, _, _, stderr = createInvoke(t, "audio", "voices", "--mine", "--json"); code != 0 {
		t.Fatal(stderr)
	}
	if code, _, _, stderr = createInvoke(t, "audio", "speak", "--text", "hello", "--voice", "pv_abcdefghijkl", "--json"); code != 0 {
		t.Fatal(stderr)
	}
	if code, _, _, _ = createInvoke(t, "audio", "clone", "--resume", op, "--name", "changed", "--json"); code == 0 {
		t.Fatal("changed resume accepted")
	}
}

func TestAudioCloneCreateUnknownResumesOriginalKeyOnly(t *testing.T) {
	uploads, clips, creates := 0, 0, 0
	firstKey := ""
	origin := audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/audio/voice-uploads":
			uploads++
			fmt.Fprintf(w, `{"id":%q,"duration":4,"expires_at":"2099-01-01T00:00:00Z"}`, cloneUploadID)
		case "/api/audio/voice-uploads/" + cloneUploadID + "/clips":
			clips++
			fmt.Fprintf(w, `{"id":%q,"duration":2}`, cloneClipID)
		case "/api/audio/my-voices":
			creates++
			if creates == 1 {
				firstKey = r.Header.Get("Idempotency-Key")
				w.WriteHeader(503)
				return
			}
			if firstKey != r.Header.Get("Idempotency-Key") {
				t.Error("create key changed")
			}
			fmt.Fprintf(w, `{"voice":%s}`, cloneVoice)
		default:
			t.Error(r.URL.Path)
		}
	})
	code, _, _, stderr := createInvoke(t, cloneArgs(cloneFile(t))...)
	if code == 0 || creates != 1 {
		t.Fatal(code, stderr)
	}
	op := cloneErrorOperation(t, stderr)
	o, e := local.Load(op, "testing", origin)
	if e != nil || o.State != "create_unknown" {
		t.Fatal(o, e)
	}
	if code, _, _, stderr = createInvoke(t, "audio", "clone", "--resume", op, "--json"); code != 0 || uploads != 1 || clips != 1 || creates != 2 {
		t.Fatal(stderr, uploads, clips, creates)
	}
}

func TestAudioCloneUnknownNonIdempotentStagesNeverRepeat(t *testing.T) {
	for _, stage := range []string{"upload", "clip"} {
		t.Run(stage, func(t *testing.T) {
			calls := 0
			audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if stage == "clip" && r.URL.Path == "/api/audio/voice-uploads" {
					fmt.Fprintf(w, `{"id":%q,"duration":4,"expires_at":"2099-01-01T00:00:00Z"}`, cloneUploadID)
					return
				}
				w.WriteHeader(503)
			})
			code, _, _, stderr := createInvoke(t, cloneArgs(cloneFile(t))...)
			if code == 0 {
				t.Fatal("failure accepted")
			}
			op := cloneErrorOperation(t, stderr)
			before := calls
			if code, _, _, stderr = createInvoke(t, "audio", "clone", "--resume", op, "--json"); code == 0 || calls != before {
				t.Fatal("unknown stage repeated", stderr, calls, before)
			}
		})
	}
}

func TestAudioCloneValidationAndDryRunDoNotRequest(t *testing.T) {
	audioSetup(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request", r.URL.Path) })
	file := cloneFile(t)
	if c, _, _, e := createInvoke(t, append(cloneArgs(file), "--dry-run")...); c != 0 {
		t.Fatal(e)
	}
	for _, args := range [][]string{
		{"--file", file, "--name", "声音", "--end-ms", "999"},
		{"--file", file, "--name", "声音", "--end-ms", "30001"},
		{"--file", file, "--name", strings.Repeat("声", 31), "--end-ms", "2000"},
		{"--file", file, "--name", "声音", "--description", strings.Repeat("字", 101), "--end-ms", "2000"},
		{"--file", file, "--name", "声音"},
		{"--file", file + ".mp4", "--name", "声音", "--end-ms", "2000"},
	} {
		if c, _, _, _ := createInvoke(t, append([]string{"audio", "clone", "--json"}, args...)...); c == 0 {
			t.Fatal(args)
		}
	}
}

func TestAudioCloneUploadRedirectDoesNotForwardCredentials(t *testing.T) {
	reached := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		t.Error("followed upload redirect", r.Header.Get("Authorization"))
	}))
	defer target.Close()
	calls := 0
	audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	code, _, _, stderr := createInvoke(t, cloneArgs(cloneFile(t))...)
	if code == 0 || calls != 1 || reached {
		t.Fatal(code, stderr, calls, reached)
	}
	op := cloneErrorOperation(t, stderr)
	if c, _, _, _ := createInvoke(t, "audio", "clone", "--resume", op, "--json"); c == 0 || calls != 1 {
		t.Fatal("redirected upload repeated")
	}
}

func TestAudioCloneRejectsInvalidResponsesWithoutAdvancing(t *testing.T) {
	for _, body := range []string{`{"id":"../../bad","duration":4,"expires_at":"later"}`, `{"id":"11111111-1111-4111-8111-111111111111","duration":301,"expires_at":"later"}`, `{}`} {
		t.Run(body, func(t *testing.T) {
			calls := 0
			audioSetup(t, func(w http.ResponseWriter, r *http.Request) { calls++; fmt.Fprint(w, body) })
			code, _, _, stderr := createInvoke(t, cloneArgs(cloneFile(t))...)
			if code == 0 || calls != 1 {
				t.Fatal(code, stderr, calls)
			}
			op := cloneErrorOperation(t, stderr)
			if c, _, _, _ := createInvoke(t, "audio", "clone", "--resume", op, "--json"); c == 0 || calls != 1 {
				t.Fatal("malformed response advanced or retried")
			}
		})
	}
}

func TestAudioCloneResumeKnownStagesAndRejectChangedPreparedFile(t *testing.T) {
	for _, stage := range []string{"prepared", "uploaded", "clipped"} {
		t.Run(stage, func(t *testing.T) {
			calls := []string{}
			origin := audioSetup(t, func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.URL.Path)
				switch r.URL.Path {
				case "/api/audio/voice-uploads/" + cloneUploadID + "/clips":
					fmt.Fprintf(w, `{"id":%q,"duration":2}`, cloneClipID)
				case "/api/audio/my-voices":
					fmt.Fprintf(w, `{"voice":%s}`, cloneVoice)
				default:
					t.Error("stage unnecessarily repeated", r.URL.Path)
				}
			})
			file := cloneFile(t)
			o, e := local.New("testing", origin, "clone")
			if e != nil {
				t.Fatal(e)
			}
			o.Source = file
			o.Upload = file
			o.SourceHash, _ = local.Hash(file)
			o.UploadHash = o.SourceHash
			o.Clone = &api.CloneInput{Name: "我的声音", StartMS: 1000, EndMS: 3000}
			o.State = stage
			if stage != "prepared" {
				o.VoiceUpload = &api.VoiceUpload{ID: cloneUploadID, Duration: 4, ExpiresAt: "2099-01-01T00:00:00Z"}
			}
			if stage == "clipped" {
				o.VoiceClip = &api.VoiceClip{ID: cloneClipID, Duration: 2}
			}
			if e = o.Save(); e != nil {
				t.Fatal(e)
			}
			os.WriteFile(file, []byte("changed"), 0600)
			code, _, _, stderr := createInvoke(t, "audio", "clone", "--resume", o.ID, "--json")
			if stage == "prepared" {
				if code == 0 || len(calls) != 0 {
					t.Fatal("changed source submitted", stderr, calls)
				}
				return
			}
			want := 2
			if stage == "clipped" {
				want = 1
			}
			if code != 0 || len(calls) != want {
				t.Fatal(code, stderr, calls)
			}
		})
	}
}
