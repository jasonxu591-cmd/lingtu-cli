//go:build !windows

package maintenance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Only called for an explicit --add-path. Never rewrite unrelated shell content.
func AddPath(directory string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	profiles := []string{filepath.Join(home, ".profile")}
	switch filepath.Base(os.Getenv("SHELL")) {
	case "zsh":
		zdot := os.Getenv("ZDOTDIR")
		if zdot == "" {
			zdot = home
		}
		profiles = []string{filepath.Join(zdot, ".zprofile")}
	case "bash":
		// Preserve bash's existing login-file precedence; creating .bash_profile
		// ahead of an existing .profile would silently stop loading that file.
		login := filepath.Join(home, ".profile")
		for _, name := range []string{".bash_profile", ".bash_login", ".profile"} {
			candidate := filepath.Join(home, name)
			if _, e := os.Lstat(candidate); e == nil {
				login = candidate
				break
			} else if !os.IsNotExist(e) {
				return "", e
			}
		}
		profiles = []string{login, filepath.Join(home, ".bashrc")}
	case "sh", "":
	default:
		return "", fmt.Errorf("当前 Shell 暂不支持自动配置 PATH，请手动加入 %s", directory)
	}
	for _, path := range profiles {
		if err = plainFile(path); err != nil && !os.IsNotExist(err) {
			return "", err
		}
	}
	quoted := "'" + strings.ReplaceAll(directory, "'", "'\"'\"'") + "'"
	line := "export PATH=" + quoted + ":\"$PATH\""
	for _, path := range profiles {
		b, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		exists := false
		for _, existing := range strings.Split(string(b), "\n") {
			if existing == line {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return "", err
		}
		_, err = fmt.Fprintf(f, "\n# Lingtu CLI\n%s\n", line)
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return "", err
		}
	}
	return strings.Join(profiles, ", "), nil
}
