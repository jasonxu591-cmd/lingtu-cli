package maintenance

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/distribution"
)

const LegacyReferences = "lingtu-product-references"
const createSkill = "lingtu-content-create"

var skillNames = []string{"lingtu-content-inspiration", "lingtu-content-create", "lingtu-video-publish", "lingtu-audio", "lingtu-xhs-remake", "lingtu-link2-media-download"}

func SkillParent(agent, directory string) (string, error) {
	if directory != "" {
		return filepath.Abs(directory)
	}
	if agent == "none" {
		return "", nil
	}
	if agent != "codex" && agent != "workbuddy" && agent != "claude" {
		return "", fmt.Errorf("agent 仅支持 codex/workbuddy/claude/none")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "."+agent, "skills"), nil
}

func treeHashes(root string) (map[string]string, error) {
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("Skill 包含链接，未修改")
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("Skill 包含非普通文件")
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		result[filepath.ToSlash(rel)] = distribution.Hash(b)
		return nil
	})
	return result, err
}

func validateSkill(path, name string) error {
	if info, err := os.Lstat(path); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("Skill 目录异常: %s", path)
	}
	if _, err := treeHashes(path); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(path, "SKILL.md"))
	if err != nil || !regexp.MustCompile(`(?m)^name:\s*`+regexp.QuoteMeta(name)+`\s*$`).Match(b) {
		return fmt.Errorf("同名目录不是灵途业务 Skill，已保留: %s", path)
	}
	return nil
}

func checkDirectory(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("目录异常或为链接: %s", path)
	}
	return nil
}

func copyTree(source, target string) error {
	return filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(target, rel)
		if d.IsDir() {
			return os.MkdirAll(dest, 0755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("拒绝复制非普通文件")
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, b, 0644)
	})
}

type move struct{ original, saved string }

func rollback(moves []move) error {
	var last error
	for i := len(moves) - 1; i >= 0; i-- {
		if err := os.Rename(moves[i].saved, moves[i].original); err != nil {
			last = fmt.Errorf("恢复失败，文件保留在 %s: %w", moves[i].saved, err)
		}
	}
	return last
}

// SkillUpdate keeps backups until the binary has also been committed.
// Preparation exports and validates the candidate's Skills without replacing
// any live Skill. Rollback preserves the prior tree, including user edits.
type SkillUpdate struct {
	parent, stage, temporary, backup string
	changed                          []string
	original, desired                map[string]map[string]string
	saved                            []move
	installed                        []string
	rename                           func(string, string) error
	result                           map[string]any
	preserveStage                    bool
}

func PrepareSkills(ctx context.Context, cli, parent string, selected ...string) (*SkillUpdate, error) {
	update := &SkillUpdate{parent: parent, original: map[string]map[string]string{}, desired: map[string]map[string]string{}, rename: os.Rename,
		result: map[string]any{"state": "skipped"}}
	if parent == "" {
		return update, nil
	}
	fail := func(err error) (*SkillUpdate, error) { update.Cleanup(); return nil, err }
	if err := checkDirectory(parent); err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(parent, 0755); err != nil {
		return fail(err)
	}
	var err error
	update.temporary, err = os.MkdirTemp("", "lingtu-skill-export-*")
	if err != nil {
		return fail(err)
	}
	exported := filepath.Join(update.temporary, "skills")
	if _, err = command(ctx, cli, "skills", "export", "--directory", exported, "--json"); err != nil {
		return fail(fmt.Errorf("无法导出候选版本 Skill: %w", err))
	}
	update.stage, err = os.MkdirTemp(parent, ".lingtu-skill-*")
	if err != nil {
		return fail(err)
	}
	legacy := filepath.Join(parent, LegacyReferences)
	_, legacyErr := os.Lstat(legacy)
	migrate := legacyErr == nil && (len(selected) == 0 || slices.Contains(selected, createSkill))
	names, err := selectedSkillNames(parent, selected, skillNames)
	if err != nil {
		return fail(err)
	}
	if migrate && !slices.Contains(names, createSkill) {
		names = append(names, createSkill)
	}
	for _, name := range names {
		source, target := filepath.Join(exported, name), filepath.Join(parent, name)
		if err = validateSkill(source, name); err != nil {
			return fail(err)
		}
		desired, err := treeHashes(source)
		if err != nil {
			return fail(err)
		}
		update.desired[name] = desired
		if _, err = os.Lstat(target); err == nil {
			if err = validateSkill(target, name); err != nil {
				return fail(err)
			}
			original, err := treeHashes(target)
			if err != nil {
				return fail(err)
			}
			update.original[name] = original
			if reflect.DeepEqual(desired, original) {
				continue
			}
		} else if !os.IsNotExist(err) {
			return fail(err)
		}
		if err = copyTree(source, filepath.Join(update.stage, name)); err != nil {
			return fail(err)
		}
		update.changed = append(update.changed, name)
	}
	// Retire the old tree only when the candidate actually contains the merged tools.
	if migrate && update.desired[createSkill]["scripts/check_library.py"] != "" {
		if err = validateSkill(legacy, LegacyReferences); err != nil {
			return fail(err)
		}
		original, err := treeHashes(legacy)
		if err != nil {
			return fail(err)
		}
		update.original[LegacyReferences] = original
		update.changed = append(update.changed, LegacyReferences)
	}
	update.result = map[string]any{"state": "ready", "changed": len(update.changed) > 0, "directory": parent, "skills": names}
	return update, nil
}

func (u *SkillUpdate) Apply() error {
	if len(u.changed) == 0 {
		return nil
	}
	backupRoot := filepath.Join(filepath.Dir(u.parent), ".lingtu-skill-backups")
	if err := checkDirectory(backupRoot); err != nil {
		return err
	}
	if err := os.MkdirAll(backupRoot, 0700); err != nil {
		return err
	}
	var err error
	u.backup, err = os.MkdirTemp(backupRoot, "updated-*")
	if err != nil {
		return err
	}
	fail := func(cause error) error {
		if restore := u.Rollback(); restore != nil {
			return fmt.Errorf("%v; %w", cause, restore)
		}
		return cause
	}
	// Recheck all live targets before moving any tree.
	for _, name := range u.changed {
		target := filepath.Join(u.parent, name)
		original, existed := u.original[name]
		if existed {
			if err = validateSkill(target, name); err != nil {
				return fail(err)
			}
			actual, e := treeHashes(target)
			if e != nil || !reflect.DeepEqual(actual, original) {
				return fail(fmt.Errorf("Skill 在更新准备期间发生变化，未覆盖: %s", target))
			}
		} else if _, e := os.Lstat(target); !os.IsNotExist(e) {
			return fail(fmt.Errorf("Skill 目标在更新准备期间出现，未覆盖: %s", target))
		}
	}
	for _, name := range u.changed {
		target := filepath.Join(u.parent, name)
		if _, existed := u.original[name]; existed {
			saved := filepath.Join(u.backup, name)
			if err = u.rename(target, saved); err != nil {
				return fail(err)
			}
			u.saved = append(u.saved, move{target, saved})
		}
		if name == LegacyReferences {
			continue
		}
		if err = u.rename(filepath.Join(u.stage, name), target); err != nil {
			return fail(err)
		}
		u.installed = append(u.installed, target)
	}
	if len(u.saved) > 0 {
		u.result["skill_backup"] = u.backup
	} else {
		_ = os.Remove(u.backup)
	}
	return nil
}

func (u *SkillUpdate) Rollback() error {
	var failure error
	// Move new trees back to staging before restoring old trees. This also keeps
	// concurrent edits to a new tree recoverable if a restore cannot finish.
	for i := len(u.installed) - 1; i >= 0; i-- {
		target := u.installed[i]
		if err := u.rename(target, filepath.Join(u.stage, filepath.Base(target))); err != nil {
			failure = fmt.Errorf("无法移开新版 Skill %s: %w", target, err)
		}
	}
	if failure == nil {
		u.installed = nil
	}
	for i := len(u.saved) - 1; i >= 0; i-- {
		item := u.saved[i]
		if _, err := os.Lstat(item.original); !os.IsNotExist(err) {
			failure = fmt.Errorf("恢复目标被占用，旧 Skill 保留在 %s", item.saved)
			continue
		}
		if err := u.rename(item.saved, item.original); err != nil {
			failure = fmt.Errorf("旧 Skill 恢复失败，保留在 %s: %w", item.saved, err)
		}
	}
	if failure != nil {
		u.preserveStage = true
		return fmt.Errorf("%w；候选 Skill 保留在 %s", failure, u.stage)
	}
	u.saved = nil
	if u.backup != "" {
		_ = os.Remove(u.backup)
	}
	return nil
}

func (u *SkillUpdate) Cleanup() {
	if u.temporary != "" {
		_ = os.RemoveAll(u.temporary)
	}
	if u.stage != "" && !u.preserveStage {
		_ = os.RemoveAll(u.stage)
	}
}

func SyncSkills(ctx context.Context, cli, parent string, selected ...string) (map[string]any, error) {
	update, err := PrepareSkills(ctx, cli, parent, selected...)
	if err != nil {
		return nil, err
	}
	defer update.Cleanup()
	if err = update.Apply(); err != nil {
		return nil, err
	}
	return update.result, nil
}

// SkillNames returns the supported business skills in display order.
func SkillNames() []string { return append([]string{}, skillNames...) }

// selectedSkillNames defaults to existing trees, so updates never add capabilities.
func selectedSkillNames(parent string, selected, available []string) ([]string, error) {
	names := []string{}
	for _, name := range selected {
		found := false
		for _, known := range available {
			if name == known {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("未知业务 Skill: %s", name)
		}
	}
	for _, name := range available {
		if len(selected) > 0 {
			for _, wanted := range selected {
				if wanted == name {
					names = append(names, name)
					break
				}
			}
		} else {
			if _, err := os.Lstat(filepath.Join(parent, name)); err == nil {
				names = append(names, name)
			} else if !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	return names, nil
}

// RemoveSkills moves only validated business skills outside the host scan directory.
func RemoveSkills(parent string, selected ...string) (map[string]any, error) {
	names, err := selectedSkillNames(parent, selected, append(SkillNames(), LegacyReferences))
	if err != nil {
		return nil, err
	}
	if err = checkDirectory(parent); err != nil {
		return nil, err
	}
	existing := []string{}
	for _, name := range names {
		path := filepath.Join(parent, name)
		if _, e := os.Lstat(path); os.IsNotExist(e) {
			continue
		} else if e != nil {
			return nil, e
		}
		if err = validateSkill(path, name); err != nil {
			return nil, err
		}
		existing = append(existing, name)
	}
	result := map[string]any{"state": "removed", "skills": existing, "directory": parent}
	if len(existing) == 0 {
		return result, nil
	}
	backupRoot := filepath.Join(filepath.Dir(parent), ".lingtu-skill-backups")
	if err = checkDirectory(backupRoot); err != nil {
		return nil, err
	}
	if err = os.MkdirAll(backupRoot, 0700); err != nil {
		return nil, err
	}
	backup, err := os.MkdirTemp(backupRoot, "removed-*")
	if err != nil {
		return nil, err
	}
	moves := []move{}
	for _, name := range existing {
		source, saved := filepath.Join(parent, name), filepath.Join(backup, name)
		if err = os.Rename(source, saved); err != nil {
			if restore := rollback(moves); restore != nil {
				return nil, fmt.Errorf("%v; %w", err, restore)
			}
			return nil, err
		}
		moves = append(moves, move{source, saved})
	}
	result["skill_backup"] = backup
	return result, nil
}
