package audio

import (
	"context"
	api "github.com/jasonxu591-cmd/lingtu-cli/internal/systems/audio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStateScopeLockAndMutation(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	src := filepath.Join(t.TempDir(), "audio.mp3")
	os.WriteFile(src, []byte("old"), 0600)
	o, e := New("testing", "https://audio.example", "transcribe")
	if e != nil {
		t.Fatal(e)
	}
	if e = Prepare(context.Background(), &o, src); e != nil {
		t.Fatal(e)
	}
	if e = o.Save(); e != nil {
		t.Fatal(e)
	}
	if _, e = Load(o.ID, "production", o.Origin); e == nil {
		t.Fatal("cross-env reuse")
	}
	if _, e = Load(o.ID, o.Environment, "https://other.example"); e == nil {
		t.Fatal("cross-origin reuse")
	}
	l, e := Lock(o.ID)
	if e != nil {
		t.Fatal(e)
	}
	if second, e := Lock(o.ID); e == nil {
		second.Close()
		t.Fatal("concurrent lock accepted")
	}
	l.Close()
	l, e = Lock(o.ID)
	if e != nil {
		t.Fatal(e)
	}
	l.Close()
	os.WriteFile(src, []byte("new"), 0600)
	if e = o.CheckFiles(); e == nil {
		t.Fatal("changed source accepted")
	}
}
func TestSubtitleFormatsAndNoOverwrite(t *testing.T) {
	sub := &api.Subtitle{Sentences: []api.Sentence{{Start: 1234, End: 62007, Text: "hello"}}}
	s, e := Export(sub, "srt")
	if e != nil || !strings.Contains(string(s), "00:00:01,234 --> 00:01:02,007") {
		t.Fatal(string(s), e)
	}
	v, e := Export(sub, "vtt")
	if e != nil || !strings.HasPrefix(string(v), "WEBVTT\n\n") || !strings.Contains(string(v), "00:00:01.234") {
		t.Fatal(string(v), e)
	}
	if _, e = Export(nil, "srt"); e == nil {
		t.Fatal("invented subtitles")
	}
	sub.Sentences[0].End = 1
	if _, e = Export(sub, "srt"); e == nil {
		t.Fatal("bad timestamps")
	}
	path := filepath.Join(t.TempDir(), "output.txt")
	if e = SaveOutput(path, []byte("first")); e != nil {
		t.Fatal(e)
	}
	if e = SaveOutput(path, []byte("second")); e == nil {
		t.Fatal("overwritten")
	}
}
func TestVideoMissingToolAndFailedTrack(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("shell fixture")
	}
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	src := filepath.Join(root, "video.mp4")
	os.WriteFile(src, []byte("video"), 0600)
	t.Setenv("PATH", root)
	o, _ := New("testing", "https://audio.example", "transcribe")
	if e := Prepare(context.Background(), &o, src); e == nil {
		t.Fatal("missing ffmpeg")
	}
	os.WriteFile(filepath.Join(root, "ffmpeg"), []byte("#!/bin/sh\nexit 1\n"), 0700)
	if e := Prepare(context.Background(), &o, src); e == nil {
		t.Fatal("no audio track accepted")
	}
}

func TestVideoExtractsFirstTrackAndKeepsFingerprint(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("shell fixture")
	}
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	src := filepath.Join(root, "my video.mp4")
	os.WriteFile(src, []byte("video"), 0600)
	// A fake encoder checks the first-track selection and writes a bounded fixture.
	script := "#!/bin/sh\nseen=0\nfor arg in \"$@\"; do\n test \"$arg\" = '0:a:0' && seen=1\n output=\"$arg\"\ndone\ntest \"$seen\" = 1 || exit 1\nprintf audio > \"$output\"\n"
	os.WriteFile(filepath.Join(root, "ffmpeg"), []byte(script), 0700)
	t.Setenv("PATH", root)
	o, _ := New("testing", "https://audio.example", "transcribe")
	if e := Prepare(context.Background(), &o, src); e != nil {
		t.Fatal(e)
	}
	if o.Upload == o.Source || o.UploadHash == "" {
		t.Fatal(o)
	}
	st, e := os.Stat(o.Upload)
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, e)
	}
	if e = o.CheckFiles(); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(o.Upload, []byte("different"), 0600)
	if e = o.CheckFiles(); e == nil {
		t.Fatal("changed extraction accepted")
	}
}
func TestOversizeUploadRejectedBeforeReading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.mp3")
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(api.MaxFile + 1); e != nil {
		t.Fatal(e)
	}
	f.Close()
	if _, e = ReadUpload(path); e == nil {
		t.Fatal("oversize accepted")
	}
}
