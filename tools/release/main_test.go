package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotExcludesPrivateAndGeneratedFiles(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	for name, data := range map[string]string{"main.go": "package main", "go.mod": "module fixture", ".env": "SECRET=private", ".private/key.go": "private", "dist/file.go": "generated", "node_modules/file.go": "dependency", "skills/shared/SKILL.md": "public"} {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0755)
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dest := t.TempDir()
	hashes, err := snapshot(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(hashes) != 3 {
		t.Fatal("snapshot included unexpected files", hashes)
	}
	for _, p := range []string{".env", ".private/key.go", "dist/file.go", "node_modules/file.go"} {
		if _, err = os.Stat(filepath.Join(dest, p)); !os.IsNotExist(err) {
			t.Fatal("private/generated file copied", p)
		}
	}
}
func TestArchiveContainsOnlyBinaryAndSkills(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "binary")
	os.WriteFile(binary, []byte("executable"), 0755)
	skills := filepath.Join(root, "skills", "lingtu-shared")
	os.MkdirAll(skills, 0755)
	os.WriteFile(filepath.Join(skills, "SKILL.md"), []byte("skill"), 0644)
	path := filepath.Join(root, "archive.tar.gz")
	if err := archive(path, binary, filepath.Join(root, "skills")); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	g, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	tr := tar.NewReader(g)
	count := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		count++
		if h.Name != "lingtu" && h.Name != "skills/lingtu-shared/SKILL.md" {
			t.Fatal(h.Name)
		}
		if h.Name == "lingtu" && h.Mode != 0755 {
			t.Fatal("binary not executable")
		}
	}
	if count != 2 {
		t.Fatal("unexpected archive entries", count)
	}
}
func TestSigningKeyIsProtectedAndNeverOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release.key")
	if err := run([]string{"keygen", "--key", path}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("private key permissions", info.Mode())
	}
	if err := run([]string{"keygen", "--key", path}); err == nil {
		t.Fatal("key overwritten")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("private key changed")
	}
}

func TestReleaseInjectsSameTrustedInstallerIntoEverySkill(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"shared", "inspiration"} {
		dir := filepath.Join(root, "skills", name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("skill"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0755); err != nil {
		t.Fatal(err)
	}
	installer := []byte("trusted public key and signed release source")
	if err := prepareSkillInstallers(root, installer); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"scripts/install.py", "skills/shared/scripts/setup_cli.py", "skills/inspiration/scripts/setup_cli.py"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != string(installer) {
			t.Fatal("installer not injected", name)
		}
	}
}

func TestWindowsZipContainsExecutableAndSkills(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "binary")
	os.WriteFile(binary, []byte("MZ executable"), 0755)
	skills := filepath.Join(root, "skills", "lingtu-shared")
	os.MkdirAll(skills, 0755)
	os.WriteFile(filepath.Join(skills, "SKILL.md"), []byte("skill"), 0644)
	path := filepath.Join(root, "windows.zip")
	if err := archive(path, binary, filepath.Join(root, "skills")); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 2 {
		t.Fatal("unexpected entry count", len(z.File))
	}
	for _, file := range z.File {
		if file.Name != "lingtu-cli.exe" && file.Name != "skills/lingtu-shared/SKILL.md" {
			t.Fatal(file.Name)
		}
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if file.Name == "lingtu-cli.exe" && string(b) != "MZ executable" {
			t.Fatal("wrong binary")
		}
	}
}

func TestStandaloneSkillArchiveContainsOnlyCompleteSkill(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, "lingtu-content-create")
	os.MkdirAll(filepath.Join(skill, "scripts"), 0755)
	os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("name: lingtu-content-create"), 0644)
	os.WriteFile(filepath.Join(skill, "scripts", "setup_cli.py"), []byte("trusted installer"), 0755)
	path := filepath.Join(root, "skill.zip")
	if err := archiveSkill(path, skill); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if len(reader.File) != 2 {
		t.Fatal(len(reader.File))
	}
	found := false
	for _, f := range reader.File {
		if !strings.HasPrefix(f.Name, "lingtu-content-create/") {
			t.Fatal(f.Name)
		}
		if strings.HasSuffix(f.Name, "setup_cli.py") {
			found = true
			if f.Mode().Perm() != 0755 {
				t.Fatal(f.Mode())
			}
		}
	}
	if !found {
		t.Fatal("standalone Skill missing bootstrap")
	}
}
