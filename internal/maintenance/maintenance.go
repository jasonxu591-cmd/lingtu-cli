package maintenance

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/distribution"
)

type Options struct {
	Current, SkillDirectory    string
	ManifestURL, PublicKey     string
	Client                     *http.Client // Optional transport for isolated integration tests.
	Check, Yes, DryRun, Prompt bool
	In                         io.Reader
	Err                        io.Writer
}

func currentInstallation(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	current, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	if !validBinaryName(filepath.Base(current)) {
		return "", fmt.Errorf("只能管理当前运行的灵途 CLI")
	}
	if err = plainFile(current); err != nil {
		return "", err
	}
	return current, nil
}

func httpsURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("发布下载必须使用不带凭据的 HTTPS URL")
	}
	return nil
}

func (o Options) fetch(ctx context.Context, raw string, maximum int64) ([]byte, error) {
	if err := httpsURL(raw); err != nil {
		return nil, err
	}
	if maximum <= 0 || maximum > MaxArchive {
		return nil, fmt.Errorf("发布文件大小无效")
	}
	client := http.Client{Timeout: 2 * time.Minute}
	if o.Client != nil {
		client = *o.Client
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("下载重定向过多")
		}
		return httpsURL(req.URL.String())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	// A dedicated HTTP client, never the business API transport or its credentials.
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, core.Fail("network", fmt.Sprintf("下载失败: %v", err))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, core.Fail("network", fmt.Sprintf("下载返回 HTTP %d", response.StatusCode))
	}
	b, err := readLimited(response.Body, maximum)
	if err != nil {
		return nil, core.Fail("invalid_response", err.Error())
	}
	return b, nil
}

func (o Options) metadata(ctx context.Context) (distribution.Manifest, distribution.Artifact, error) {
	var m distribution.Manifest
	if strings.Contains(o.PublicKey, "__LINGTU_") || strings.Contains(o.ManifestURL, "__LINGTU_") || o.PublicKey == "" || o.ManifestURL == "" {
		return m, distribution.Artifact{}, fmt.Errorf("当前为未绑定发布源的开发构建，不能在线升级")
	}
	key, err := distribution.Public([]byte(o.PublicKey))
	if err != nil {
		return m, distribution.Artifact{}, err
	}
	raw, err := o.fetch(ctx, o.ManifestURL, 4<<20)
	if err != nil {
		return m, distribution.Artifact{}, err
	}
	m, err = distribution.Verify(raw, key)
	if err != nil {
		return m, distribution.Artifact{}, core.Fail("invalid_response", err.Error())
	}
	artifact, ok := m.Artifacts[runtime.GOOS+"-"+runtime.GOARCH]
	if !ok || artifact.Bytes > MaxArchive {
		return m, artifact, fmt.Errorf("当前平台没有有效发布包")
	}
	return m, artifact, nil
}

// Compare releases using the same numeric prerelease ordering as install.py.
func CompareVersions(a, b string) (int, error) {
	if !distribution.VersionPattern.MatchString(a) || !distribution.VersionPattern.MatchString(b) {
		return 0, fmt.Errorf("无法比较非发布版本")
	}
	split := func(s string) ([]string, string, bool) {
		main, suffix, has := strings.Cut(strings.TrimPrefix(s, "v"), "-")
		return strings.Split(main, "."), suffix, has
	}
	numeric := func(a, b string) int {
		a = strings.TrimLeft(a, "0")
		b = strings.TrimLeft(b, "0")
		if len(a) < len(b) {
			return -1
		}
		if len(a) > len(b) {
			return 1
		}
		return strings.Compare(a, b)
	}
	aa, ap, ah := split(a)
	bb, bp, bh := split(b)
	for i := range aa {
		if c := numeric(aa[i], bb[i]); c != 0 {
			return c, nil
		}
	}
	if ah != bh {
		if ah {
			return -1, nil
		}
		return 1, nil
	}
	if !ah {
		return 0, nil
	}
	as, bs := strings.Split(ap, "."), strings.Split(bp, ".")
	digits := func(s string) bool {
		for _, c := range s {
			if c < '0' || c > '9' {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(as) && i < len(bs); i++ {
		an, bn := digits(as[i]), digits(bs[i])
		var c int
		if an && bn {
			c = numeric(as[i], bs[i])
		} else if an != bn {
			if an {
				c = -1
			} else {
				c = 1
			}
		} else {
			c = strings.Compare(as[i], bs[i])
		}
		if c != 0 {
			return c, nil
		}
	}
	if len(as) < len(bs) {
		return -1, nil
	}
	if len(as) > len(bs) {
		return 1, nil
	}
	return 0, nil
}

func Update(ctx context.Context, o Options) (map[string]any, error) {
	current, err := currentInstallation(o.Current)
	if err != nil {
		return nil, err
	}
	m, artifact, err := o.metadata(ctx)
	if err != nil {
		return nil, err
	}
	var lock *os.File
	if !o.Check {
		lock, err = Lock(filepath.Dir(current))
		if err != nil {
			return nil, err
		}
		defer lock.Close()
	}
	version, err := Version(ctx, current)
	if err != nil {
		return nil, err
	}
	order, err := CompareVersions(m.Version, version)
	if err != nil {
		return nil, err
	}
	state := "up_to_date"
	if order > 0 {
		state = "update_available"
	}
	if order < 0 {
		state = "local_newer"
	}
	result := map[string]any{"cli": current, "current_version": version, "latest_version": m.Version, "state": state, "update_available": order > 0, "updated": false}
	if o.Check {
		return result, nil
	}
	result["version"] = version
	var skill map[string]any
	if order > 0 {
		data, err := o.fetch(ctx, artifact.URL, artifact.Bytes)
		if err != nil {
			return nil, err
		}
		if int64(len(data)) != artifact.Bytes || distribution.Hash(data) != artifact.SHA256 {
			return nil, core.Fail("invalid_response", "升级归档校验失败，未替换 CLI")
		}
		binary, err := ArchiveBinary(data, runtime.GOOS == "windows")
		if err != nil {
			return nil, core.Fail("invalid_response", err.Error())
		}
		target := filepath.Join(filepath.Dir(current), BinaryName())
		if skill, err = CommitUpdate(ctx, binary, m.Version, current, target, o.SkillDirectory); err != nil {
			return nil, err
		}
		current = target
		result["cli"] = current
		result["version"] = m.Version
		result["state"] = "updated"
		result["updated"] = true
		result["update_available"] = false
	}
	if order <= 0 {
		skill, err = SyncSkills(ctx, current, o.SkillDirectory)
		if err != nil {
			return nil, err
		}
	}
	result["skill"] = skill
	return result, nil
}

func managedHash(path string) (string, error) {
	if err := plainFile(path); err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := readLimited(f, MaxArchive)
	if err != nil {
		return "", err
	}
	magic := len(b) >= 4 && (bytes.Equal(b[:2], []byte("MZ")) || bytes.Equal(b[:4], []byte("\x7fELF")) || bytes.Equal(b[:4], []byte("\xcf\xfa\xed\xfe")) || bytes.Equal(b[:4], []byte("\xfe\xed\xfa\xcf")) || bytes.Equal(b[:4], []byte("\xce\xfa\xed\xfe")) || bytes.Equal(b[:4], []byte("\xfe\xed\xfa\xce")))
	managed := bytes.Contains(b, []byte("github.com/jasonxu591-cmd/lingtu-cli")) ||
		bytes.Contains(b, []byte("github.com/ailingtu/lingtu-cli")) ||
		bytes.Contains(b, []byte("github.com/lingtuzaowu/lingtu-cli"))
	if !magic || !managed {
		return "", fmt.Errorf("安装目录内有非灵途 CLI 文件，未卸载: %s", path)
	}
	return distribution.Hash(b), nil
}

func Uninstall(ctx context.Context, o Options) (map[string]any, error) {
	current, err := currentInstallation(o.Current)
	if err != nil {
		return nil, err
	}
	lock, err := Lock(filepath.Dir(current))
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	binaries := []string{current}
	backups := []string{backupName()}
	if runtime.GOOS == "windows" {
		backups = append(backups, "lingtu.previous.exe")
	}
	for _, name := range backups {
		path := filepath.Join(filepath.Dir(current), name)
		if _, err = os.Lstat(path); err == nil {
			binaries = append(binaries, path)
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	hashes := map[string]string{}
	for _, p := range binaries {
		hash, err := managedHash(p)
		if err != nil {
			return nil, err
		}
		hashes[p] = hash
	}
	skills := []string{}
	skillHashes := map[string]map[string]string{}
	if o.SkillDirectory != "" {
		if err = checkDirectory(o.SkillDirectory); err != nil {
			return nil, err
		}
		for _, name := range append(SkillNames(), LegacyReferences) {
			path := filepath.Join(o.SkillDirectory, name)
			if _, err = os.Lstat(path); os.IsNotExist(err) {
				continue
			} else if err != nil {
				return nil, err
			}
			if err = validateSkill(path, name); err != nil {
				return nil, err
			}
			skillHashes[path], err = treeHashes(path)
			if err != nil {
				return nil, err
			}
			skills = append(skills, path)
		}
	}
	result := map[string]any{"state": "planned", "cli": current, "remove": binaries, "skills": skills, "requires_confirmation": true, "preserved": []string{"credentials", "configuration", "task_records", "skill_backups"}}
	if len(skills) > 0 {
		result["skill"] = skills[0]
	}
	if o.DryRun {
		return result, nil
	}
	if !o.Yes {
		if !o.Prompt {
			return result, nil
		}
		fmt.Fprintln(o.Err, "将卸载以下文件：")
		for _, p := range binaries {
			fmt.Fprintln(o.Err, p)
		}
		for _, p := range skills {
			fmt.Fprintln(o.Err, "移出并备份 Skill：", p)
		}
		fmt.Fprint(o.Err, "登录凭据、配置和任务记录将保留。确认卸载？[y/N] ")
		answer, _ := bufio.NewReader(o.In).ReadString('\n')
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer != "y" && answer != "yes" {
			result["state"] = "cancelled"
			result["requires_confirmation"] = false
			return result, nil
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	for _, p := range binaries {
		hash, err := managedHash(p)
		if err != nil || hash != hashes[p] {
			return nil, fmt.Errorf("安装文件在确认期间变化，请重新检查")
		}
	}
	for _, p := range skills {
		hash, err := treeHashes(p)
		if err != nil || !equalHashes(hash, skillHashes[p]) {
			return nil, fmt.Errorf("Skill 在确认期间变化，请重新检查")
		}
	}
	stage, err := os.MkdirTemp(filepath.Dir(current), ".lingtu-uninstall-*")
	if err != nil {
		return nil, err
	}
	var moved []move
	fail := func(cause error) (map[string]any, error) {
		if restore := rollback(moved); restore != nil {
			return nil, fmt.Errorf("%v; %w", cause, restore)
		}
		_ = os.Remove(stage)
		return nil, cause
	}
	savedSkills := []string{}
	var skillBackup string
	if len(skills) > 0 {
		root := filepath.Join(filepath.Dir(o.SkillDirectory), ".lingtu-skill-backups")
		if err = checkDirectory(root); err != nil {
			return fail(err)
		}
		if err = os.MkdirAll(root, 0700); err != nil {
			return fail(err)
		}
		skillBackup, err = os.MkdirTemp(root, "uninstalled-*")
		if err != nil {
			return fail(err)
		}
	}
	for _, p := range binaries {
		dest := filepath.Join(stage, filepath.Base(p))
		if err = os.Rename(p, dest); err != nil {
			return fail(err)
		}
		moved = append(moved, move{p, dest})
	}
	for _, p := range skills {
		dest := filepath.Join(skillBackup, filepath.Base(p))
		if err = os.Rename(p, dest); err != nil {
			return fail(err)
		}
		moved = append(moved, move{p, dest})
		savedSkills = append(savedSkills, dest)
	}
	result["state"] = "uninstalled"
	result["requires_confirmation"] = false
	result["skill_backups"] = savedSkills
	if len(savedSkills) > 0 {
		result["skill_backup"] = savedSkills[len(savedSkills)-1]
	}
	if err = os.RemoveAll(stage); err != nil {
		left := []string{}
		for _, p := range binaries {
			saved := filepath.Join(stage, filepath.Base(p))
			if _, e := os.Lstat(saved); e == nil {
				left = append(left, saved)
			}
		}
		result["retained_binary_files"] = left
	}
	return result, nil
}

func equalHashes(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
