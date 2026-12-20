// release builds immutable cross-platform packages from a frozen source copy.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/distribution"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}
func writeExclusive(path string, b []byte, mode os.FileMode) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	ce := f.Close()
	if e == nil {
		e = ce
	}
	return e
}
func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("use keygen or build")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	keyPath := flags.String("key", ".private/release.key", "Ed25519 private key PEM")
	version := flags.String("version", "", "version, for example v0.1.0")
	base := flags.String("base-url", "https://cdn.ailingtu.cn/lingtu-cli", "HTTPS distribution prefix")
	output := flags.String("output", "dist", "artifact parent directory")
	if e := flags.Parse(args[1:]); e != nil {
		return e
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}
	switch args[0] {
	case "keygen":
		if e := os.MkdirAll(filepath.Dir(*keyPath), 0700); e != nil {
			return e
		}
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return e
		}
		der, e := x509.MarshalPKCS8PrivateKey(priv)
		if e != nil {
			return e
		}
		pd, e := x509.MarshalPKIXPublicKey(pub)
		if e != nil {
			return e
		}
		if e = writeExclusive(*keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); e != nil {
			return fmt.Errorf("refusing to replace key: %w", e)
		}
		if e = writeExclusive(*keyPath+".pub.pem", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pd}), 0644); e != nil {
			return e
		}
		fmt.Println("Created protected release key and public PEM; back up the private key securely.")
		return nil
	case "build":
		if !distribution.VersionPattern.MatchString(*version) {
			return fmt.Errorf("version must be explicit semver with v prefix")
		}
		if !strings.HasPrefix(*base, "https://") || strings.ContainsAny(*base, "?#\r\n") {
			return fmt.Errorf("base-url must be an HTTPS prefix without query or fragment")
		}
		secret, e := os.ReadFile(*keyPath)
		if e != nil {
			return fmt.Errorf("release signing key unavailable")
		}
		priv, e := distribution.Private(secret)
		if e != nil {
			return e
		}
		source, e := os.MkdirTemp("", "lingtu-release-source-*")
		if e != nil {
			return e
		}
		defer os.RemoveAll(source)
		hashes, e := snapshot(source)
		if e != nil {
			return e
		}
		pub, e := x509.MarshalPKIXPublicKey(priv.Public())
		if e != nil {
			return e
		}
		publicPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))
		installer, e := os.ReadFile(filepath.Join(source, "scripts", "install.py"))
		if e != nil {
			return e
		}
		installerText := strings.ReplaceAll(string(installer), "__LINGTU_RELEASE_PUBLIC_KEY__", strings.TrimSpace(publicPEM))
		installerText = strings.ReplaceAll(installerText, "__LINGTU_MANIFEST_URL__", strings.TrimRight(*base, "/")+"/stable.json")
		boundPath := filepath.Join(source, "internal", "distribution", "source.go")
		boundSource, e := os.ReadFile(boundPath)
		if e != nil {
			return e
		}
		boundText := strings.ReplaceAll(string(boundSource), "__LINGTU_RELEASE_PUBLIC_KEY__", strings.TrimSpace(publicPEM))
		boundText = strings.ReplaceAll(boundText, "__LINGTU_MANIFEST_URL__", strings.TrimRight(*base, "/")+"/stable.json")
		if e = os.WriteFile(boundPath, []byte(boundText), 0644); e != nil {
			return e
		}
		// Embed the same verified installer in each independently usable Skill.
		if e = prepareSkillInstallers(source, []byte(installerText)); e != nil {
			return e
		}
		dir := filepath.Join(*output, *version)
		if e = os.MkdirAll(*output, 0755); e != nil {
			return e
		}
		if e = os.Mkdir(dir, 0755); e != nil {
			return fmt.Errorf("version directory must not already exist: %w", e)
		}
		success := false
		defer func() {
			if !success {
				os.RemoveAll(dir)
			}
		}()
		m := distribution.Manifest{Schema: 1, Version: *version, Artifacts: map[string]distribution.Artifact{}, Sources: hashes}
		for _, target := range []string{"darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64", "windows-amd64", "windows-arm64"} {
			parts := strings.Split(target, "-")
			binary := filepath.Join(source, "lingtu-build")
			cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w -X main.version="+*version, "-o", binary, "./cmd/lingtu")
			cmd.Dir = source
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+parts[0], "GOARCH="+parts[1])
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if e = cmd.Run(); e != nil {
				return fmt.Errorf("build %s failed", target)
			}
			extension := ".tar.gz"
			if parts[0] == "windows" {
				extension = ".zip"
			}
			name := "lingtu-" + *version + "-" + target + extension
			path := filepath.Join(dir, name)
			if e = archive(path, binary, filepath.Join(source, "skills")); e != nil {
				return e
			}
			b, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			m.Artifacts[target] = distribution.Artifact{URL: strings.TrimRight(*base, "/") + "/releases/" + *version + "/" + name, SHA256: distribution.Hash(b), Bytes: int64(len(b))}
			fmt.Println("Built", target)
		}
		entries, e := os.ReadDir(filepath.Join(source, "skills"))
		if e != nil {
			return e
		}
		m.Skills = map[string]distribution.Artifact{}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name() + "-" + *version + ".zip"
			path := filepath.Join(dir, name)
			if e = archiveSkill(path, filepath.Join(source, "skills", entry.Name())); e != nil {
				return e
			}
			data, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			m.Skills[entry.Name()] = distribution.Artifact{URL: strings.TrimRight(*base, "/") + "/releases/" + *version + "/" + name, SHA256: distribution.Hash(data), Bytes: int64(len(data))}
		}
		signed, e := distribution.Sign(m, priv)
		if e != nil {
			return e
		}
		if _, e = distribution.Verify(signed, priv.Public().(ed25519.PublicKey)); e != nil {
			return e
		}
		if e = writeExclusive(filepath.Join(dir, "manifest.json"), signed, 0644); e != nil {
			return e
		}
		if e = writeExclusive(filepath.Join(dir, "install.py"), []byte(installerText), 0755); e != nil {
			return e
		}
		success = true
		fmt.Println("Release ready:", dir, "(not uploaded)")
		return nil
	default:
		return fmt.Errorf("unknown operation")
	}
}
func prepareSkillInstallers(source string, installer []byte) error {
	if err := os.WriteFile(filepath.Join(source, "scripts", "install.py"), installer, 0755); err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(source, "skills"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(source, "skills", entry.Name())
		if _, err = os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
			return err
		}
		dir = filepath.Join(dir, "scripts")
		if err = os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(dir, "setup_cli.py"), installer, 0755); err != nil {
			return err
		}
	}
	return nil
}
func snapshot(dest string) (map[string]string, error) {
	hashes := map[string]string{}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "dist" || d.Name() == "bin" || d.Name() == "node_modules" || d.Name() == "__pycache__") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := filepath.Ext(path)
		skillMetadata := strings.HasPrefix(filepath.ToSlash(path), "skills/") &&
			strings.HasSuffix(filepath.ToSlash(path), "/agents/openai.yaml")
		catalog := filepath.ToSlash(path) == "internal/systems/lingtuai/openapi_catalog.json"
		if !catalog && !skillMetadata && path != "go.mod" && path != "go.sum" && d.Name() != "LICENSE" && ext != ".go" && ext != ".md" && ext != ".py" && ext != ".sh" {
			return nil
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		hashes[filepath.ToSlash(path)] = distribution.Hash(b)
		target := filepath.Join(dest, path)
		if e = os.MkdirAll(filepath.Dir(target), 0755); e != nil {
			return e
		}
		return os.WriteFile(target, b, 0644)
	})
	return hashes, err
}
func archive(path, binary, skills string) error {
	f, e := os.Create(path)
	if e != nil {
		return e
	}
	defer f.Close()
	var add func(string, []byte, int64) error
	var closeArchive func() error
	if strings.HasSuffix(path, ".zip") {
		z := zip.NewWriter(f)
		closeArchive = z.Close
		add = func(name string, b []byte, mode int64) error {
			h := &zip.FileHeader{Name: name, Method: zip.Deflate}
			h.SetMode(os.FileMode(mode))
			w, err := z.CreateHeader(h)
			if err != nil {
				return err
			}
			_, err = w.Write(b)
			return err
		}
	} else {
		g := gzip.NewWriter(f)
		t := tar.NewWriter(g)
		closeArchive = func() error {
			if err := t.Close(); err != nil {
				return err
			}
			return g.Close()
		}
		add = func(name string, b []byte, mode int64) error {
			h := &tar.Header{Name: name, Mode: mode, Size: int64(len(b)), ModTime: time.Unix(0, 0), Typeflag: tar.TypeReg}
			if e := t.WriteHeader(h); e != nil {
				return e
			}
			_, e := t.Write(b)
			return e
		}
	}
	b, e := os.ReadFile(binary)
	if e != nil {
		return e
	}
	binaryName := "lingtu"
	if strings.HasSuffix(path, ".zip") {
		binaryName = "lingtu-cli.exe"
	}
	if e = add(binaryName, b, 0755); e != nil {
		return e
	}
	paths := []string{}
	e = filepath.WalkDir(skills, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	if e != nil {
		return e
	}
	sort.Strings(paths)
	for _, p := range paths {
		b, e = os.ReadFile(p)
		if e != nil {
			return e
		}
		rel, _ := filepath.Rel(skills, p)
		if e = add("skills/"+filepath.ToSlash(rel), b, 0644); e != nil {
			return e
		}
	}
	if e = closeArchive(); e != nil {
		return e
	}
	return f.Close()
}

// archiveSkill contains a single complete independently installable Skill,
// including the same release-bound bootstrap used by CLI export.
func archiveSkill(path, skill string) error {
	f, e := os.Create(path)
	if e != nil {
		return e
	}
	defer f.Close()
	z := zip.NewWriter(f)
	e = filepath.WalkDir(skill, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsafe Skill entry")
		}
		rel, err := filepath.Rel(filepath.Dir(skill), p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		header := &zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Deflate}
		header.SetMode(0644)
		if filepath.Base(p) == "setup_cli.py" {
			header.SetMode(0755)
		}
		w, err := z.CreateHeader(header)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	})
	if e != nil {
		z.Close()
		return e
	}
	if e = z.Close(); e != nil {
		return e
	}
	return f.Close()
}
