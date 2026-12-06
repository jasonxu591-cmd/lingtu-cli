package maintenance

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/distribution"
)

func TestVersionOrdering(t *testing.T) {
	for _, pair := range [][2]string{{"v0.1.0-preview.9", "v0.1.0-preview.10"}, {"v0.1.0-preview.99", "v0.1.0"}, {"v0.1.9", "v0.2.0"}, {"v0.1.0-1", "v0.1.0-alpha"}, {"v0.1.0-a", "v0.1.0-a.1"}, {"v9.0.0", "v100000000000000000000.0.0"}} {
		c, err := CompareVersions(pair[0], pair[1])
		if err != nil || c >= 0 {
			t.Fatal(pair, c, err)
		}
		c, err = CompareVersions(pair[1], pair[0])
		if err != nil || c <= 0 {
			t.Fatal(pair, c, err)
		}
	}
	if _, err := CompareVersions("dev", "v0.1.0"); err == nil {
		t.Fatal("dev version accepted")
	}
}

func zipArchive(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, content := range entries {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func tarArchive(t *testing.T, name string, binary []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	if err := w.WriteHeader(&tar.Header{Name: name, Size: int64(len(binary)), Mode: 0755}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestArchiveValidation(t *testing.T) {
	for _, name := range []string{"lingtu-cli.exe", "lingtu.exe"} {
		got, err := ArchiveBinary(zipArchive(t, map[string]string{name: "MZ binary", "skills/example/SKILL.md": "skill"}), true)
		if err != nil || string(got) != "MZ binary" {
			t.Fatal(name, err)
		}
	}
	for _, entries := range []map[string]string{
		{"lingtu-cli.exe": "MZ", "lingtu.exe": "MZ"},
		{"lingtu-cli.exe": "MZ", "skills/../../escape": "bad"},
		{"lingtu-cli.exe": "MZ", "C:/escape": "bad"},
		{"lingtu": "wrong platform"},
	} {
		if _, err := ArchiveBinary(zipArchive(t, entries), true); err == nil {
			t.Fatal("accepted unsafe ZIP", entries)
		}
	}
	if _, err := ArchiveBinary(tarArchive(t, "../lingtu", []byte("bad")), false); err == nil {
		t.Fatal("accepted tar traversal")
	}
	if _, err := ArchiveBinary(tarArchive(t, "lingtu", []byte("binary")), false); err != nil {
		t.Fatal(err)
	}
}

func testHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}
func TestSharedLockAndSymlinks(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	lock, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Lock(dir); err == nil {
		second.Close()
		t.Fatal("concurrent lock accepted")
	}
	lock.Close()
	again, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
	if err = os.WriteFile(filepath.Join(dir, ".lingtu-install.lock"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if f, err := Lock(dir); err == nil {
		f.Close()
		t.Fatal("legacy lock ignored")
	}
}

func TestLockInteroperatesWithPythonBootstrap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Python launcher and native Windows execution require Windows validation")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("optional Python compatibility test")
	}
	testHome(t)
	directory := t.TempDir()
	script, err := filepath.Abs("../../scripts/install.py")
	if err != nil {
		t.Fatal(err)
	}
	code := `import importlib.util,sys
s=importlib.util.spec_from_file_location('bootstrap',sys.argv[1])
m=importlib.util.module_from_spec(s);s.loader.exec_module(m)
with m.installation_lock(sys.argv[2]):
 print('locked',flush=True)
 sys.stdin.readline()
`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, python, "-c", code, script, directory)
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	in, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var stderr bytes.Buffer
	child.Stderr = &stderr
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "locked" {
		t.Fatal(line, err, stderr.String())
	}
	if lock, err := Lock(directory); err == nil {
		lock.Close()
		t.Error("Go ignored Python installation lock")
	}
	in.Close()
	if err = child.Wait(); err != nil {
		t.Fatal(err, stderr.String())
	}
	lock, err := Lock(directory)
	if err != nil {
		t.Fatal(err)
	}
	lock.Close()
}

func shellVersion(t *testing.T, path, version string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'lingtu "+version+"\\n'\n"), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestSignedUpdateAndRollback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix only; PE builds tested separately")
	}
	testHome(t)
	t.Setenv("PATH", filepath.Join(t.TempDir(), "no-runtimes"))
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	public := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	dir := t.TempDir()
	current := filepath.Join(dir, BinaryName())
	shellVersion(t, current, "v0.1.0")
	binary := []byte("#!/bin/sh\nprintf 'lingtu v0.2.0\\n'\n")
	archive := tarArchive(t, "lingtu", binary)
	var manifest []byte
	artifactRequests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
			t.Error("credentials leaked")
		}
		if r.URL.Path == "/stable.json" {
			w.Write(manifest)
		} else {
			artifactRequests++
			w.Write(archive)
		}
	}))
	defer server.Close()
	sign := func(data []byte) {
		m := distribution.Manifest{Schema: 1, Version: "v0.2.0", Artifacts: map[string]distribution.Artifact{runtime.GOOS + "-" + runtime.GOARCH: {URL: server.URL + "/binary.tar.gz", SHA256: distribution.Hash(data), Bytes: int64(len(data))}}}
		manifest, err = distribution.Sign(m, private)
		if err != nil {
			t.Fatal(err)
		}
	}
	sign(archive)
	options := Options{Current: current, ManifestURL: server.URL + "/stable.json", PublicKey: public, Client: server.Client(), Check: true}
	result, err := Update(context.Background(), options)
	if err != nil || result["state"] != "update_available" || artifactRequests != 0 {
		t.Fatal(result, err, artifactRequests)
	}
	if v, _ := Version(context.Background(), current); v != "v0.1.0" {
		t.Fatal("check replaced binary")
	}
	// A valid signed manifest still must not allow corrupted archive bytes.
	original := append([]byte(nil), archive...)
	archive[0] ^= 1
	options.Check = false
	if _, err = Update(context.Background(), options); err == nil {
		t.Fatal("accepted corrupted download")
	}
	archive = original
	if v, _ := Version(context.Background(), current); v != "v0.1.0" {
		t.Fatal("corruption replaced binary")
	}
	// A signed wrong-version executable must be rejected before replacement.
	archive = tarArchive(t, "lingtu", []byte("#!/bin/sh\nprintf 'lingtu v9.0.0\\n'\n"))
	sign(archive)
	if _, err = Update(context.Background(), options); err == nil {
		t.Fatal("accepted wrong version")
	}
	if v, _ := Version(context.Background(), current); v != "v0.1.0" {
		t.Fatal("wrong candidate replaced binary")
	}
	// Simulate a candidate that passes staging but fails after it is installed.
	failing := fmt.Sprintf("#!/bin/sh\ncase \"$0\" in *%s) exit 1;; esac\nprintf 'lingtu v0.2.0\\n'\n", BinaryName())
	archive = tarArchive(t, "lingtu", []byte(failing))
	sign(archive)
	if _, err = Update(context.Background(), options); err == nil {
		t.Fatal("failed switch accepted")
	}
	if v, _ := Version(context.Background(), current); v != "v0.1.0" {
		t.Fatal("old version not restored")
	}
	archive = tarArchive(t, "lingtu", binary)
	sign(archive)
	result, err = Update(context.Background(), options)
	if err != nil || result["state"] != "updated" {
		t.Fatal(result, err)
	}
	if v, _ := Version(context.Background(), current); v != "v0.2.0" {
		t.Fatal(v)
	}
	if v, _ := Version(context.Background(), filepath.Join(dir, backupName())); v != "v0.1.0" {
		t.Fatal("backup missing", v)
	}
	// Tamper with the signature, not just the archive.
	manifest[len(manifest)-6] ^= 1
	options.Check = true
	if _, err = Update(context.Background(), options); err == nil {
		t.Fatal("tampered signature accepted")
	}
}

func TestRedirectPolicyAndLimits(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/downgrade":
			http.Redirect(w, r, "http://127.0.0.1/blocked", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, server.URL+"/loop", http.StatusFound)
		default:
			w.Write([]byte("too large"))
		}
	}))
	defer server.Close()
	o := Options{Client: server.Client()}
	for _, path := range []string{"/downgrade", "/loop", "/large"} {
		if _, err := o.fetch(context.Background(), server.URL+path, 2); err == nil {
			t.Fatal(path, "accepted")
		}
	}
}

func TestUserPathConfiguration(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("do not mutate a real Windows registry during tests")
	}
	home := testHome(t)
	t.Setenv("SHELL", "/bin/zsh")
	directory := filepath.Join(home, "带 空格'目录", "bin")
	profile, err := AddPath(directory)
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(first), "'\"'\"'") {
		t.Fatal("path not shell quoted", string(first))
	}
	if _, err = AddPath(directory); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(profile)
	if !bytes.Equal(first, second) {
		t.Fatal("duplicate PATH entry")
	}
}

func TestBashPathPreservesLoginConfiguration(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell profiles")
	}
	home := testHome(t)
	t.Setenv("SHELL", "/bin/bash")
	profile := filepath.Join(home, ".profile")
	original := "# existing login setup\nexport USER_SETTING=keep\n"
	if err := os.WriteFile(profile, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := AddPath(filepath.Join(home, "bin")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".bash_profile")); !os.IsNotExist(err) {
		t.Fatal("new file would shadow existing .profile")
	}
	updated, err := os.ReadFile(profile)
	if err != nil || !strings.HasPrefix(string(updated), original) {
		t.Fatal("existing shell setup changed", err)
	}
	if b, err := os.ReadFile(filepath.Join(home, ".bashrc")); err != nil || !strings.Contains(string(b), "# Lingtu CLI") {
		t.Fatal("non-login shell not configured", err)
	}
}
