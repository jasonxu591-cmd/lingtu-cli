package config

import (
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAtomicRenameFailureReportsPathAndSystemError(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "Application Support", "lingtu", "config.json")
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	err := Atomic(target, []byte("secret-file-content"), 0600)
	if err == nil {
		t.Fatal("rename over directory succeeded")
	}
	e := core.Classify(err)
	for _, want := range []string{target, "重命名临时文件", "rename", "errno="} {
		if !strings.Contains(e.Message, want) {
			t.Fatalf("missing %q: %v", want, err)
		}
	}
	if e.Type != "config" || strings.Contains(e.Message, "secret-file-content") {
		t.Fatal(e)
	}
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil || len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Fatalf("temporary file leaked: %v %v", entries, err)
	}
}

func TestAtomicCreateFailureReportsPathAndSystemError(t *testing.T) {
	target := filepath.Join(t.TempDir(), "missing", "config.json")
	err := Atomic(target, []byte("secret-file-content"), 0600)
	if err == nil || !strings.Contains(err.Error(), target) || !strings.Contains(err.Error(), "创建临时文件") || !strings.Contains(err.Error(), "errno=") {
		t.Fatal(err)
	}
}
