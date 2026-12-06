package download

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDownloadDoesNotLeakCredentialsOrOverwrite(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "result.mp4")
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
			t.Fatal("credential leaked")
		}
		return &http.Response{StatusCode: 200, ContentLength: 5, Body: io.NopCloser(strings.NewReader("video"))}, nil
	})}
	result, err := Save(context.Background(), client, "https://cdn.example/video", path)
	if err != nil || result.Bytes != 5 {
		t.Fatal(err)
	}
	if _, err = Save(context.Background(), client, "https://cdn.example/video", path); err == nil {
		t.Fatal("overwrote file")
	}
	b, _ := os.ReadFile(path)
	if string(b) != "video" {
		t.Fatal("file changed")
	}
}
func TestTruncationLeavesNoFinalFile(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "video.mp4")
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: 10, Body: io.NopCloser(strings.NewReader("short"))}, nil
	})}
	if _, err := Save(context.Background(), client, "https://cdn.example/video", path); err == nil {
		t.Fatal("accepted truncated response")
	}
	files, _ := os.ReadDir(directory)
	if len(files) != 0 {
		t.Fatal("left partial download")
	}
}
func TestRejectPrivateDownload(t *testing.T) {
	for _, raw := range []string{"http://example.com/file", "https://127.0.0.1/file", "https://[::1]/file", "https://10.0.0.1/file", "https://user:password@example.com/file"} {
		if URL(raw) == nil {
			t.Fatal(raw)
		}
	}
	if PublicIP(net.ParseIP("169.254.169.254")) {
		t.Fatal("metadata address allowed")
	}
}
