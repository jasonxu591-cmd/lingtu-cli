package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLifecycleSchemasAndValidation(t *testing.T) {
	for _, name := range []string{"update", "uninstall"} {
		code, result, _, stderr := createInvoke(t, "schema", name, "--json")
		if code != 0 || result["data"].(map[string]any)["command"] != "lingtu "+name {
			t.Fatal(code, result, stderr)
		}
		code, _, _, stderr = createInvoke(t, name, "--agent", "guess", "--json")
		if code != 2 || !strings.Contains(stderr, "validation") {
			t.Fatal(code, stderr)
		}
	}
	code, _, _, _ := createInvoke(t, "uninstall", "--purge", "--json")
	if code != 2 {
		t.Fatal("purge must not be supported")
	}
}

// Invoke an actual copied executable, rather than replacing the test process or
// touching ~/.local/bin. Uninstall is deliberately tested only inside TempDir.
func TestNativeLifecycleCommands(t *testing.T) {
	root := t.TempDir()
	built := filepath.Join(root, "lingtu-build")
	build := exec.Command("go", "build", "-ldflags", "-X main.version=v0.1.0", "-o", built, "./cmd/lingtu")
	build.Dir = "../.."
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	}
	binary, err := os.ReadFile(built)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"preview-and-delete", "cancel", "foreign-backup", "skill-backup", "development-update", "install-private", "skill-sync-without-runtime"} {
		t.Run(scenario, func(t *testing.T) {
			directory := t.TempDir()
			cli := filepath.Join(directory, "bin", lifecycleBinaryName())
			os.MkdirAll(filepath.Dir(cli), 0700)
			if err := os.WriteFile(cli, binary, 0755); err != nil {
				t.Fatal(err)
			}
			previousName := "lingtu.previous"
			if strings.HasSuffix(lifecycleBinaryName(), ".exe") {
				previousName = strings.TrimSuffix(lifecycleBinaryName(), ".exe") + ".previous.exe"
			}
			previous := filepath.Join(filepath.Dir(cli), previousName)
			os.WriteFile(previous, binary, 0755)
			marker := filepath.Join(directory, "config-and-tasks")
			os.WriteFile(marker, []byte("keep"), 0600)
			invoke := func(input string, args ...string) (map[string]any, string, error) {
				command := exec.Command(cli, args...)
				command.Env = append(os.Environ(), "HOME="+directory, "USERPROFILE="+directory, "LINGTU_CONFIG_DIR="+directory, "PATH="+filepath.Join(directory, "no-runtimes"))
				command.Stdin = strings.NewReader(input)
				var out, stderr bytes.Buffer
				command.Stdout = &out
				command.Stderr = &stderr
				err := command.Run()
				var result map[string]any
				raw := out.Bytes()
				if err != nil {
					raw = stderr.Bytes()
				}
				if len(raw) > 0 && json.Unmarshal(raw, &result) != nil && args[len(args)-1] == "--json" {
					t.Fatal("invalid JSON", string(raw))
				}
				return result, stderr.String(), err
			}
			switch scenario {
			case "preview-and-delete":
				for _, args := range [][]string{{"uninstall", "--dry-run", "--json"}, {"uninstall", "--json"}} {
					result, stderr, err := invoke("", args...)
					if err != nil || result["data"].(map[string]any)["state"] != "planned" {
						t.Fatal(result, stderr, err)
					}
					if _, err := os.Stat(cli); err != nil {
						t.Fatal("preview removed current binary")
					}
				}
				result, stderr, err := invoke("", "uninstall", "--yes", "--json")
				if err != nil || result["data"].(map[string]any)["state"] != "uninstalled" {
					t.Fatal(result, stderr, err)
				}
				for _, name := range []string{cli, previous} {
					if _, err := os.Stat(name); !os.IsNotExist(err) {
						t.Fatal("binary retained", name, err)
					}
				}
			case "cancel":
				_, stderr, err := invoke("n\n", "uninstall")
				if err != nil || !strings.Contains(stderr, "确认卸载") {
					t.Fatal(stderr, err)
				}
				if _, err := os.Stat(cli); err != nil {
					t.Fatal("cancel removed CLI")
				}
			case "foreign-backup":
				os.WriteFile(previous, []byte("user data"), 0600)
				result, stderr, err := invoke("", "uninstall", "--yes", "--json")
				if err == nil || result["ok"] != false {
					t.Fatal(result, stderr, err)
				}
				if _, err := os.Stat(cli); err != nil {
					t.Fatal("invalid plan removed CLI")
				}
			case "skill-backup":
				skill := filepath.Join(directory, ".codex", "skills", "lingtu-content-inspiration")
				os.MkdirAll(skill, 0700)
				os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: lingtu-content-inspiration\n---\nuser customization"), 0600)
				result, stderr, err := invoke("", "uninstall", "--agent", "codex", "--yes", "--json")
				if err != nil {
					t.Fatal(result, stderr, err)
				}
				backup := result["data"].(map[string]any)["skill_backup"].(string)
				content, err := os.ReadFile(filepath.Join(backup, "SKILL.md"))
				if err != nil || !strings.Contains(string(content), "user customization") {
					t.Fatal(backup, err)
				}
				if _, err := os.Stat(skill); !os.IsNotExist(err) {
					t.Fatal("skill still installed")
				}
			case "install-private":
				targetDir := filepath.Join(directory, "带 空格", "installed")
				result, stderr, err := invoke("", "install", "--directory", targetDir, "--json")
				if err != nil {
					t.Fatal(result, stderr, err)
				}
				installed := result["data"].(map[string]any)["cli"].(string)
				actual, err := os.ReadFile(installed)
				if err != nil || !bytes.Equal(actual, binary) {
					t.Fatal("installation failed", err)
				}
				if result["data"].(map[string]any)["in_path"] != false {
					t.Fatal("PATH status inaccurate")
				}
			case "skill-sync-without-runtime":
				parent := filepath.Join(directory, "skills")
				if result, stderr, err := invoke("", "skills", "install", "audio", "--skills-directory", parent, "--json"); err != nil {
					t.Fatal(result, stderr, err)
				}
				if _, err := os.Stat(filepath.Join(parent, "lingtu-content-inspiration")); !os.IsNotExist(err) {
					t.Fatal("unselected skill installed")
				}
				if result, stderr, err := invoke("", "skills", "remove", "audio", "--skills-directory", parent, "--json"); err != nil {
					t.Fatal(result, stderr, err)
				}
				if result, stderr, err := invoke("", "skills", "install", "--all", "--skills-directory", parent, "--json"); err != nil {
					t.Fatal(result, stderr, err)
				}

				for _, repeat := range []bool{false, true} {
					result, stderr, err := invoke("", "install", "--directory", filepath.Dir(cli), "--skills-directory", parent, "--json")
					if err != nil {
						t.Fatal(result, stderr, err)
					}
					skill := result["data"].(map[string]any)["skill"].(map[string]any)
					if skill["state"] != "ready" || repeat && skill["changed"] != false {
						t.Fatal(skill)
					}
				}
				for _, name := range []string{"lingtu-content-inspiration", "lingtu-content-create", "lingtu-video-publish", "lingtu-audio"} {
					if _, err := os.Stat(filepath.Join(parent, name, "SKILL.md")); err != nil {
						t.Fatal(err)
					}
				}
			case "development-update":
				result, stderr, err := invoke("", "update", "--check", "--json")
				if err == nil || result["ok"] != false || !strings.Contains(stderr, "未绑定发布源") {
					t.Fatal(result, stderr, err)
				}
				actual, err := os.ReadFile(cli)
				if err != nil || !bytes.Equal(actual, binary) {
					t.Fatal("development check changed CLI")
				}
			}
			data, err := os.ReadFile(marker)
			if err != nil || string(data) != "keep" {
				t.Fatal("configuration/task marker modified")
			}
		})
	}
}
