package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type System struct {
	Origin       string `json:"origin"`
	Organization string `json:"organization,omitempty"`
}
type Config struct {
	Schema       int                          `json:"schema"`
	Environments map[string]map[string]System `json:"environments"`
}

var Name = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

func Dir() (string, error) {
	if d := os.Getenv("LINGTU_CONFIG_DIR"); d != "" {
		if !filepath.IsAbs(d) {
			return "", core.Invalid("LINGTU_CONFIG_DIR 必须为绝对路径")
		}
		return d, nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", core.Fail("config", "无法确定配置目录")
	}
	return filepath.Join(d, "lingtu"), nil
}
func Load() (Config, error) {
	c := Config{Schema: 1, Environments: map[string]map[string]System{}}
	d, err := Dir()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(filepath.Join(d, "config.json"))
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, core.Fail("config", "无法读取配置")
	}
	if json.Unmarshal(b, &c) != nil || c.Schema != 1 || c.Environments == nil {
		return c, core.Fail("config", "配置损坏或版本不兼容")
	}
	return c, nil
}
func Save(c Config) error {
	d, err := Dir()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(d, 0700); err != nil {
		return core.Fail("config", "无法创建配置目录")
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return Atomic(filepath.Join(d, "config.json"), append(b, '\n'), 0600)
}
func Atomic(path string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".lingtu-*")
	if err != nil {
		return atomicError(path, "创建临时文件", err)
	}
	defer os.Remove(f.Name())
	step := "设置临时文件权限"
	if err = f.Chmod(mode); err == nil {
		step = "写入临时文件"
		_, err = f.Write(b)
	}
	if err == nil {
		step = "同步临时文件"
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		step = "关闭临时文件"
		err = closeErr
	}
	if err == nil {
		step = "重命名临时文件"
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return atomicError(path, step, err)
	}
	return nil
}

// Only filesystem errors are included; file contents and credentials are never read.
func atomicError(path, step string, err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return core.Fail("config", fmt.Sprintf("无法原子保存文件 %q（%s，errno=%d）：%v", path, step, errno, err))
	}
	return core.Fail("config", fmt.Sprintf("无法原子保存文件 %q（%s）：%v", path, step, err))
}

func Resolve(c Config, env, system string) (System, error) {
	if system == "idea" {
		return System{}, core.Invalid("旧系统标识 idea 已移除，请使用 create")
	}
	if !Name.MatchString(env) || !Name.MatchString(system) {
		return System{}, core.Invalid("环境或系统名无效")
	}
	s := c.Environments[env][system]
	if s.Origin == "" && env == "production" && system == "create" {
		s.Origin = "https://create.ailingtu.cn"
	}
	if s.Origin == "" && env == "production" && system == "lingtuai" {
		s.Origin = "https://api.ailingtu.com"
	}
	if s.Origin == "" && env == "production" && system == "audio" {
		s.Origin = "https://audio.ailingtu.cn"
	}
	if s.Origin == "" && env == "production" && system == "link2" {
		s.Origin = "https://link2.cn"
	}
	if s.Origin == "" && env == "production" && system == "paijian" {
		s.Origin = "https://paijian.ailingtu.cn"
	}
	if s.Origin == "" {
		return s, core.Fail("config", "请先使用 config set 配置此环境的系统地址")
	}
	if err := core.ValidateOrigin(s.Origin, env); err != nil {
		return s, err
	}
	s.Origin = strings.TrimRight(s.Origin, "/")
	return s, nil
}
