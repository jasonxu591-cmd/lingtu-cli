package maintenance

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/distribution"
)

const MaxArchive int64 = 128 << 20

func BinaryName() string {
	if runtime.GOOS == "windows" {
		return "lingtu-cli.exe"
	}
	return "lingtu"
}
func backupName() string {
	if runtime.GOOS == "windows" {
		return "lingtu-cli.previous.exe"
	}
	return "lingtu.previous"
}
func validBinaryName(name string) bool {
	return name == BinaryName() || runtime.GOOS == "windows" && name == "lingtu.exe"
}

func Lock(directory string) (*os.File, error) {
	directory, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return nil, err
	}
	var state string
	// Match Python's persistent OS lock, including its home-hash prefix.
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(home)))
	state = filepath.Join(os.TempDir(), "lingtu-install-"+hash[:16])
	if err = os.MkdirAll(state, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(state)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !ownedDirectory(info) {
		return nil, fmt.Errorf("安装状态目录异常或不属于当前用户")
	}
	if _, err = os.Lstat(filepath.Join(directory, ".lingtu-install.lock")); !os.IsNotExist(err) {
		return nil, fmt.Errorf("发现旧版安装记录，请先确认旧安装已结束")
	}
	return openLock(filepath.Join(state, fmt.Sprintf("%x.lock", sha256.Sum256([]byte(directory)))))
}

func readLimited(r io.Reader, maximum int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maximum+1))
	if err == nil && int64(len(b)) > maximum {
		err = fmt.Errorf("文件超过大小限制")
	}
	return b, err
}

// Read every member (including Skills) so CRC and decompression limits apply to
// the entire archive. Never extract paths supplied by the archive to disk.
func ArchiveBinary(data []byte, windows bool) ([]byte, error) {
	names := map[string]bool{}
	var total int64
	var binary []byte
	read := func(name string, size int64, regular bool, r io.Reader) error {
		if names[name] || strings.ContainsAny(name, "\\:") || strings.HasPrefix(name, "/") || !regular {
			return fmt.Errorf("不安全的归档条目")
		}
		for _, part := range strings.Split(name, "/") {
			if part == "" || part == "." || part == ".." {
				return fmt.Errorf("不安全的归档路径")
			}
		}
		names[name] = true
		isBinary := name == "lingtu" && !windows || windows && (name == "lingtu.exe" || name == "lingtu-cli.exe")
		if !isBinary && !strings.HasPrefix(name, "skills/") {
			return fmt.Errorf("归档含非预期文件")
		}
		if size < 0 || size > MaxArchive-total {
			return fmt.Errorf("归档解压超过大小限制")
		}
		total += size
		b, err := readLimited(r, size)
		if err != nil || int64(len(b)) != size {
			return fmt.Errorf("归档内容校验失败: %v", err)
		}
		if isBinary {
			if binary != nil {
				return fmt.Errorf("归档包含多个 CLI 程序")
			}
			binary = b
		}
		return nil
	}
	if windows {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, f := range z.File {
			if f.UncompressedSize64 > uint64(MaxArchive) {
				return nil, fmt.Errorf("归档过大")
			}
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			err = read(f.Name, int64(f.UncompressedSize64), f.Mode().IsRegular(), r)
			r.Close()
			if err != nil {
				return nil, err
			}
		}
	} else {
		g, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		defer g.Close()
		limited := &io.LimitedReader{R: g, N: MaxArchive + 1}
		t := tar.NewReader(limited)
		for {
			h, err := t.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if err = read(h.Name, h.Size, h.Typeflag == tar.TypeReg || h.Typeflag == tar.TypeRegA, t); err != nil {
				return nil, err
			}
		}
		// Drain the gzip stream to validate its trailer as well.
		if _, err = io.Copy(io.Discard, limited); err != nil {
			return nil, err
		}
		if limited.N == 0 {
			return nil, fmt.Errorf("归档解压超过大小限制")
		}
	}
	if len(binary) == 0 {
		return nil, fmt.Errorf("归档未包含 CLI 程序")
	}
	return binary, nil
}

func command(ctx context.Context, path string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, args...).Output()
}
func Version(ctx context.Context, path string) (string, error) {
	b, err := command(ctx, path, "--version")
	text := strings.TrimSpace(string(b))
	if err != nil || !strings.HasPrefix(text, "lingtu ") || !distribution.VersionPattern.MatchString(strings.TrimPrefix(text, "lingtu ")) {
		return "", fmt.Errorf("CLI 版本检查失败")
	}
	return strings.TrimPrefix(text, "lingtu "), nil
}

func plainFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("拒绝操作非普通文件: %s", path)
	}
	return nil
}

// Replace a verified candidate, preserving the previous executable. Windows
// requires moving a running image away before the new file can take its name.
type Candidate struct {
	Path, current, target, version string
	preserve                       bool
}

func PrepareCandidate(ctx context.Context, binary []byte, version, current, target string) (*Candidate, error) {
	c := &Candidate{current: current, target: target, version: version}
	if filepath.Dir(current) != filepath.Dir(target) {
		return nil, fmt.Errorf("安装目录不一致")
	}
	candidate, err := os.CreateTemp(filepath.Dir(target), ".lingtu-next-*"+filepath.Ext(target))
	if err != nil {
		return nil, err
	}
	c.Path = candidate.Name()
	if _, err = candidate.Write(binary); err == nil {
		err = candidate.Sync()
	}
	closeErr := candidate.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(c.Path, 0755)
	}
	if err == nil {
		got, e := Version(ctx, c.Path)
		if e != nil || got != version {
			err = fmt.Errorf("候选程序版本与签名清单不一致")
		}
	}
	if err != nil {
		c.Cleanup()
		return nil, err
	}
	return c, nil
}

func (c *Candidate) Cleanup() {
	if !c.preserve && c.Path != "" {
		_ = os.Remove(c.Path)
	}
}

func (c *Candidate) Install(ctx context.Context) (err error) {
	current, target, version, next := c.current, c.target, c.version, c.Path

	if filepath.Dir(current) != filepath.Dir(target) {
		return fmt.Errorf("安装目录不一致")
	}
	backup := filepath.Join(filepath.Dir(target), backupName())
	for _, path := range []string{target, backup, current} {
		if e := plainFile(path); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	if current != target {
		if _, e := os.Lstat(target); !os.IsNotExist(e) {
			return fmt.Errorf("新旧名称同时存在，未替换")
		}
	}
	hadPrevious := false
	if _, e := os.Lstat(current); e == nil {
		hadPrevious = true
	} else if !os.IsNotExist(e) {
		return e
	}
	if hadPrevious {
		// A failed attempt must preserve the backup from the prior successful
		// update too, rather than consuming it while restoring current.
		if _, e := os.Lstat(backup); e == nil {
			if _, e = managedHash(backup); e != nil {
				return e
			}
			f, e := os.CreateTemp(filepath.Dir(target), ".lingtu-older-*")
			if e != nil {
				return e
			}
			older := f.Name()
			if e = f.Close(); e != nil {
				return e
			}
			if e = os.Remove(older); e != nil {
				return e
			}
			if e = os.Rename(backup, older); e != nil {
				return e
			}
			defer func() {
				if err != nil {
					if _, exists := os.Lstat(backup); !os.IsNotExist(exists) {
						err = fmt.Errorf("%v；更早的历史备份另保留在 %s", err, older)
						return
					}
					if restore := os.Rename(older, backup); restore != nil {
						err = fmt.Errorf("%v；历史备份保留在 %s: %w", err, older, restore)
					}
				} else {
					_ = os.Remove(older)
				}
			}()
		} else if !os.IsNotExist(e) {
			return e
		}
		if runtime.GOOS == "windows" {
			err = os.Rename(current, backup)
		} else {
			// Copy via a temporary file so a failed write cannot destroy the old backup.
			b, e := os.ReadFile(current)
			if e != nil {
				return e
			}
			f, e := os.CreateTemp(filepath.Dir(target), ".lingtu-backup-*")
			if e != nil {
				return e
			}
			temp := f.Name()
			defer os.Remove(temp)
			_, err = f.Write(b)
			if err == nil {
				err = f.Sync()
			}
			e = f.Close()
			if err == nil {
				err = e
			}
			if err == nil {
				err = os.Chmod(temp, 0755)
			}
			if err == nil {
				err = os.Rename(temp, backup)
			}
		}
		if err != nil {
			return err
		}
	}
	if err = os.Rename(next, target); err == nil {
		got, e := Version(ctx, target)
		if e != nil || got != version {
			err = fmt.Errorf("切换后程序版本校验失败")
		}
	}
	if err != nil {
		if hadPrevious {
			if runtime.GOOS == "windows" || current != target {
				_ = os.Remove(target)
			}
			if restore := os.Rename(backup, current); restore != nil {
				c.preserve = true
				return fmt.Errorf("%v；恢复失败，上一版保留在 %s，候选程序 %s: %w", err, backup, next, restore)
			}
		} else {
			_ = os.Remove(target)
		}
	}
	return err
}

func Replace(ctx context.Context, binary []byte, version, current, target string) error {
	c, err := PrepareCandidate(ctx, binary, version, current, target)
	if err != nil {
		return err
	}
	defer c.Cleanup()
	return c.Install(ctx)
}

// CommitUpdate stages and validates both resources before touching live state.
// Skill backups remain available until binary installation and version checks
// succeed. Every returned installation failure attempts to restore both.
func CommitUpdate(ctx context.Context, binary []byte, version, current, target, parent string) (map[string]any, error) {
	candidate, err := PrepareCandidate(ctx, binary, version, current, target)
	if err != nil {
		return nil, err
	}
	defer candidate.Cleanup()
	skills, err := PrepareSkills(ctx, candidate.Path, parent)
	if err != nil {
		return nil, err
	}
	defer skills.Cleanup()
	if err = skills.Apply(); err != nil {
		return nil, err
	}
	if err = candidate.Install(ctx); err != nil {
		if restore := skills.Rollback(); restore != nil {
			return nil, fmt.Errorf("%v; %w", err, restore)
		}
		return nil, err
	}
	return skills.result, nil
}
