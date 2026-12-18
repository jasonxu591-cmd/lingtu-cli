package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	assets "github.com/jasonxu591-cmd/lingtu-cli"
)

func TestExportSkillsAreStandaloneAndNeverOverwrite(t *testing.T) {
	target := filepath.Join(t.TempDir(), "skills")
	var out, stderr bytes.Buffer
	args := []string{"skills", "export", "--directory", target, "--json"}
	if code := Run(context.Background(), args, strings.NewReader(""), &out, &stderr, "test"); code != 0 {
		t.Fatal(code, stderr.String())
	}
	expected, err := assets.Skills.ReadFile("scripts/install.py")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"lingtu-shared", "lingtu-content-inspiration", "lingtu-content-create", "lingtu-video-publish", "lingtu-audio", "lingtu-xhs-remake", "lingtu-link2-media-download", "lingtu-product-references"}
	entries, err := os.ReadDir(target)
	if err != nil || len(entries) != len(names) {
		t.Fatalf("unexpected export: %v (%v)", entries, err)
	}
	for _, name := range names {
		helper := filepath.Join(target, name, "scripts", "setup_cli.py")
		actual, err := os.ReadFile(helper)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(actual, expected) {
			t.Fatal("exported installer differs", name)
		}
		info, err := os.Stat(helper)
		if err != nil || info.Mode().Perm()&0100 == 0 {
			t.Fatal("installer not executable", name)
		}
		if _, err := os.Stat(filepath.Join(target, name, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(target, "lingtu-video-publish", "scripts", "lib", "__init__.py")); err != nil {
		t.Fatal("exported publish package is missing its Python package marker", err)
	}

	out.Reset()
	stderr.Reset()
	if code := Run(context.Background(), args, strings.NewReader(""), &out, &stderr, "test"); code == 0 {
		t.Fatal("existing skills overwritten")
	}
}

func TestSkillSelectionRejectsAmbiguousRequests(t *testing.T) {
	for _, args := range [][]string{
		{"skills", "install"},
		{"skills", "install", "audio"},
		{"skills", "install", "audio", "--all", "--agent", "codex"},
		{"skills", "install", "../foreign", "--agent", "codex"},
		{"skills", "remove", "--all"},
	} {
		var out, stderr bytes.Buffer
		if code := Run(context.Background(), args, strings.NewReader(""), &out, &stderr, "test"); code == 0 {
			t.Fatal("invalid request accepted", args, out.String())
		}
	}
}
