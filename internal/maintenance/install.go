package maintenance

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/distribution"
)

func DefaultDirectory() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(local, "Lingtu", "bin"), nil
	}
	return filepath.Join(home, ".local", "bin"), nil
}

// Install copies the running release into a private directory. Trust comes from
// the downloaded release; this operation does not claim to authenticate itself.
func Install(ctx context.Context, source, directory, skills string) (map[string]any, error) {
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		return nil, err
	}
	if err = plainFile(source); err != nil {
		return nil, err
	}
	version, err := Version(ctx, source)
	if err != nil {
		return nil, err
	}
	if directory == "" {
		directory, err = DefaultDirectory()
		if err != nil {
			return nil, err
		}
	}
	directory, err = filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	if err = checkDirectory(directory); err != nil {
		return nil, err
	}
	if err = os.MkdirAll(directory, 0755); err != nil {
		return nil, err
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return nil, err
	}
	lock, err := Lock(directory)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	target := filepath.Join(directory, BinaryName())
	current := target
	if runtime.GOOS == "windows" {
		legacy := filepath.Join(directory, "lingtu.exe")
		if _, err = os.Lstat(target); os.IsNotExist(err) {
			if _, e := os.Lstat(legacy); e == nil {
				current = legacy
			}
		}
	}
	var skill map[string]any
	changed := source != target
	if changed {
		if _, err = os.Lstat(current); err == nil {
			if _, err = managedHash(current); err != nil {
				return nil, err
			}
			previous, err := Version(ctx, current)
			if err != nil {
				return nil, err
			}
			order, err := CompareVersions(previous, version)
			if err != nil {
				return nil, err
			}
			if order > 0 {
				return nil, fmt.Errorf("拒绝覆盖更高版本的 CLI")
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		f, err := os.Open(source)
		if err != nil {
			return nil, err
		}
		binary, err := readLimited(f, MaxArchive)
		f.Close()
		if err != nil {
			return nil, err
		}
		if current == target {
			if existing, e := os.ReadFile(target); e == nil && distribution.Hash(existing) == distribution.Hash(binary) {
				changed = false
			}
		}
		if changed {
			if skill, err = CommitUpdate(ctx, binary, version, current, target, skills); err != nil {
				return nil, err
			}
		}
	}
	if !changed {
		skill, err = SyncSkills(ctx, target, skills)
		if err != nil {
			return nil, err
		}
	}
	found, lookupErr := exec.LookPath(strings.TrimSuffix(BinaryName(), ".exe"))
	inPath := false
	if lookupErr == nil {
		resolved, e := filepath.EvalSymlinks(found)
		inPath = e == nil && resolved == target
	}
	return map[string]any{"state": "installed", "cli": target, "version": version, "changed": changed, "in_path": inPath, "skill": skill}, nil
}
