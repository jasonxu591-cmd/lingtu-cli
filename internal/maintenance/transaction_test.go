//go:build !windows

package maintenance

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func exportingProgram(version string, failInstalled bool) []byte {
	failure := ""
	if failInstalled {
		failure = "case \"$0\" in */lingtu) exit 1;; esac\n"
	}
	var script strings.Builder
	script.WriteString("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n" + failure + "printf 'lingtu " + version + "\\n'; exit 0\nfi\n")
	script.WriteString("if [ \"$1\" = \"skills\" ]; then\n")
	for _, name := range skillNames {
		fmt.Fprintf(&script, "/bin/mkdir -p \"$4/%s\" || exit 1\nprintf '%%s' '%s' > \"$4/%s/SKILL.md\" || exit 1\n", name, "---\nname: "+name+"\n---\nnew instructions "+version+"\n", name)
	}
	script.WriteString("printf '{\"ok\":true}\\n'; exit 0\nfi\nexit 2\n")
	return []byte(script.String())
}

func oldSkillTrees(t *testing.T, parent string) map[string]map[string]string {
	t.Helper()
	result := map[string]map[string]string{}
	for _, name := range skillNames {
		path := filepath.Join(parent, name)
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte("---\nname: "+name+"\n---\nold user customization"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "user-notes.txt"), []byte("preserve my edits"), 0644); err != nil {
			t.Fatal(err)
		}
		var err error
		result[name], err = treeHashes(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	return result
}
func assertSkillTrees(t *testing.T, parent string, want map[string]map[string]string) {
	t.Helper()
	for name, hashes := range want {
		actual, err := treeHashes(filepath.Join(parent, name))
		if err != nil || !equalHashes(actual, hashes) {
			t.Fatal("Skill not restored", name, err)
		}
	}
}

func TestJointUpdateRestoresBothResourcesAndOlderBackup(t *testing.T) {
	testHome(t)
	root := t.TempDir()
	current := filepath.Join(root, BinaryName())
	shellVersion(t, current, "v0.1.0")
	original, err := os.ReadFile(current)
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(root, backupName())
	older := []byte("MZ github.com/lingtuzaowu/lingtu-cli older backup")
	if err = os.WriteFile(backup, older, 0755); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(root, "skills")
	skills := oldSkillTrees(t, parent)
	if _, err = CommitUpdate(context.Background(), exportingProgram("v0.2.0", true), "v0.2.0", current, current, parent); err == nil {
		t.Fatal("installed verification failure accepted")
	}
	restored, err := os.ReadFile(current)
	if err != nil || !bytes.Equal(restored, original) {
		t.Fatal("old CLI not restored", err)
	}
	previous, err := os.ReadFile(backup)
	if err != nil || !bytes.Equal(previous, older) {
		t.Fatal("pre-existing backup lost", err)
	}
	assertSkillTrees(t, parent, skills)
	if _, err = CommitUpdate(context.Background(), exportingProgram("v0.2.0", false), "v0.2.0", current, current, parent); err != nil {
		t.Fatal(err)
	}
	if version, err := Version(context.Background(), current); err != nil || version != "v0.2.0" {
		t.Fatal(version, err)
	}
	previous, err = os.ReadFile(backup)
	if err != nil || !bytes.Equal(previous, original) {
		t.Fatal("successful update backup incorrect", err)
	}
	for _, name := range skillNames {
		content, err := os.ReadFile(filepath.Join(parent, name, "SKILL.md"))
		if err != nil || !strings.Contains(string(content), "new instructions v0.2.0") {
			t.Fatal(name, err)
		}
	}
	saved, err := filepath.Glob(filepath.Join(root, ".lingtu-skill-backups", "updated-*", "*", "user-notes.txt"))
	if err != nil || len(saved) != len(skillNames) {
		t.Fatal("user edits not backed up", saved, err)
	}
}

func TestJointUpdateRejectsForeignSkillBeforeChangingCLI(t *testing.T) {
	testHome(t)
	root := t.TempDir()
	current := filepath.Join(root, BinaryName())
	shellVersion(t, current, "v0.1.0")
	parent := filepath.Join(root, "skills")
	oldSkillTrees(t, parent)
	if err := os.WriteFile(filepath.Join(parent, skillNames[2], "SKILL.md"), []byte("name: unrelated-skill"), 0644); err != nil {
		t.Fatal(err)
	}
	before, err := treeHashes(parent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = CommitUpdate(context.Background(), exportingProgram("v0.2.0", false), "v0.2.0", current, current, parent); err == nil {
		t.Fatal("foreign skill accepted")
	}
	after, err := treeHashes(parent)
	if err != nil || !equalHashes(before, after) {
		t.Fatal("preparation modified live Skills", err)
	}
	if v, _ := Version(context.Background(), current); v != "v0.1.0" {
		t.Fatal("CLI changed before Skill validation")
	}
}

func TestPartialSkillSwitchRestoresEveryPriorTree(t *testing.T) {
	testHome(t)
	root := t.TempDir()
	candidate := filepath.Join(root, "candidate")
	if err := os.WriteFile(candidate, exportingProgram("v0.2.0", false), 0755); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(root, "skills")
	original := oldSkillTrees(t, parent)
	update, err := PrepareSkills(context.Background(), candidate, parent)
	if err != nil {
		t.Fatal(err)
	}
	defer update.Cleanup()
	update.rename = func(from, to string) error {
		if filepath.Base(to) == skillNames[2] && filepath.Dir(from) == update.stage {
			return fmt.Errorf("simulated third Skill commit failure")
		}
		return os.Rename(from, to)
	}
	if err = update.Apply(); err == nil {
		t.Fatal("switch failure ignored")
	}
	assertSkillTrees(t, parent, original)
}

func TestSkillSelectionSurvivesUpdatesAndRemoval(t *testing.T) {
	testHome(t)
	root := t.TempDir()
	candidate := filepath.Join(root, "candidate")
	if err := os.WriteFile(candidate, exportingProgram("v0.2.0", false), 0755); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(root, "skills")
	// A host choice alone must never install a full set.
	if _, err := SyncSkills(context.Background(), candidate, parent); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatal("implicit installation", entries, err)
	}
	if _, err = SyncSkills(context.Background(), candidate, parent, "lingtu-audio"); err != nil {
		t.Fatal(err)
	}
	if _, err = SyncSkills(context.Background(), candidate, parent); err != nil {
		t.Fatal(err)
	}
	entries, err = os.ReadDir(parent)
	if err != nil || len(entries) != 1 || entries[0].Name() != "lingtu-audio" {
		t.Fatal(entries, err)
	}
	if _, err = SyncSkills(context.Background(), candidate, parent, "../foreign"); err == nil {
		t.Fatal("invalid selection accepted")
	}
	result, err := RemoveSkills(parent, "lingtu-audio")
	if err != nil {
		t.Fatal(err)
	}
	backup := result["skill_backup"].(string)
	if _, err = os.Stat(filepath.Join(backup, "lingtu-audio", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err = SyncSkills(context.Background(), candidate, parent); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(parent, "lingtu-audio")); !os.IsNotExist(err) {
		t.Fatal("removed skill reinstalled", err)
	}
}

func TestRemoveSkillsRejectsForeignTreesBeforeMovingAny(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "skills")
	before := oldSkillTrees(t, parent)
	foreign := filepath.Join(parent, "lingtu-audio", "SKILL.md")
	if err := os.WriteFile(foreign, []byte("name: foreign"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveSkills(parent, "lingtu-content-inspiration", "lingtu-audio"); err == nil {
		t.Fatal("foreign tree removed")
	}
	actual, err := treeHashes(filepath.Join(parent, "lingtu-content-inspiration"))
	if err != nil || !equalHashes(actual, before["lingtu-content-inspiration"]) {
		t.Fatal("partial removal", err)
	}
}

func TestLegacyReferencesMigrateAndRollback(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "skills")
	legacy := filepath.Join(parent, LegacyReferences)
	if err := os.MkdirAll(legacy, 0755); err != nil {
		t.Fatal(err)
	}
	old := []byte("name: " + LegacyReferences + "\ncustom instructions")
	if err := os.WriteFile(filepath.Join(legacy, "SKILL.md"), old, 0644); err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(root, "candidate")
	script := `#!/bin/sh
set -e
dest="$4/lingtu-content-create"
mkdir -p "$dest/scripts"
echo "name: lingtu-content-create" > "$dest/SKILL.md"
touch "$dest/scripts/check_library.py"
echo '{"ok":true}'
`
	if err := os.WriteFile(candidate, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	update, err := PrepareSkills(context.Background(), candidate, parent)
	if err != nil {
		t.Fatal(err)
	}
	defer update.Cleanup()
	if err = update.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("legacy skill still active")
	}
	if _, err = os.Stat(filepath.Join(parent, createSkill, "scripts/check_library.py")); err != nil {
		t.Fatal(err)
	}
	if err = update.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(legacy, "SKILL.md")); err != nil || !bytes.Equal(got, old) {
		t.Fatal("legacy edits not restored", err)
	}
	if _, err = os.Stat(filepath.Join(parent, createSkill)); !os.IsNotExist(err) {
		t.Fatal("new skill still active")
	}
}
