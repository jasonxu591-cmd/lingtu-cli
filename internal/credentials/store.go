package credentials

import (
	"errors"
	"os"
	"regexp"
	"runtime"
	"strings"
	"syscall"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/zalando/go-keyring"
)

func account(env, system, origin string) string { return env + ":" + system + ":" + origin }
func EnvName(system string) string {
	if system == "lingtuai" {
		return "LINGTUAI_KEY"
	}
	if system == "paijian" {
		return "LINGTU_PAIJIAN_API_KEY"
	}
	if system == "create" {
		return "LINGTU_CLI_KEY"
	}
	return "LINGTU_" + strings.ToUpper(strings.ReplaceAll(system, "-", "_")) + "_KEY"
}
func Get(env, system, origin string) (string, string, error) {
	if system == "idea" {
		return "", "", core.Invalid("旧系统标识 idea 已移除，请使用 create")
	}
	// Shared production keys are never silently sent to a development endpoint.
	name := EnvName(system)
	if env != "production" {
		name = "LINGTU_" + strings.ToUpper(strings.ReplaceAll(env, "-", "_")) + "_" + strings.ToUpper(strings.ReplaceAll(system, "-", "_")) + "_API_KEY"
	}
	value := os.Getenv(name)
	if v := value; v != "" {
		if err := ValidateSystem(system, v); err != nil {
			return "", "", err
		}
		return v, "environment", nil
	}
	v, err := keyring.Get("lingtu-cli", account(env, system, origin))
	if err == keyring.ErrNotFound {
		return "", "none", nil
	}
	if err != nil {
		return "", "", storeError(env, system, "CREDENTIAL_STORE_READ_FAILED", "credential_store_read", "无法读取系统凭证库。", err)
	}
	if err := ValidateSystem(system, v); err != nil {
		return "", "", err
	}
	return v, "keychain", nil
}

var keyPattern = regexp.MustCompile(`^ltak_[A-Za-z0-9_-]{43}$`)

// ParseInput accepts a pasted key, including a complete terminal bracketed-paste wrapper.
// Other control sequences are rejected, never silently removed from the key.
func ParseInput(system, raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if strings.HasPrefix(key, "\x1b[200~") && strings.HasSuffix(key, "\x1b[201~") {
		key = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(key, "\x1b[200~"), "\x1b[201~"))
	}
	if err := ValidateSystem(system, key); err != nil {
		return "", err
	}
	return key, nil
}

func ValidateSystem(system, v string) error {
	if system != "lingtuai" {
		return Validate(v)
	}
	if len(v) < 1 || len(v) > 4096 {
		return core.Invalid("密钥长度无效")
	}
	if err := validateCharacters(v); err != nil {
		return err
	}
	return nil
}
func validateCharacters(v string) error {
	for _, c := range v {
		switch {
		case c == 27:
			return core.Invalid("密钥包含终端控制序列；请重新复制密钥本身并粘贴，不要包含终端快捷键")
		case c == '\n' || c == '\r':
			return core.Invalid("密钥包含换行；请只复制一行完整密钥")
		case c == ' ' || c == '\t':
			return core.Invalid("密钥包含空格或制表符；请只粘贴密钥，不要带 Bearer 前缀或变量赋值")
		case c < 33 || c > 126:
			return core.Invalid("密钥包含非 ASCII 或不可见字符；请从密钥页面重新复制，不要带说明文字")
		}
	}
	return nil
}
func Validate(v string) error {
	if err := validateCharacters(v); err != nil {
		return err
	}
	if !keyPattern.MatchString(v) {
		return core.Invalid("密钥长度或格式无效")
	}
	return nil
}
func Set(env, system, origin, key string) error {
	if system == "idea" {
		return core.Invalid("旧系统标识 idea 已移除，请使用 create")
	}
	if err := ValidateSystem(system, key); err != nil {
		return err
	}
	if err := keyring.Set("lingtu-cli", account(env, system, origin), key); err != nil {
		return storeError(env, system, "CREDENTIAL_STORE_WRITE_FAILED", "credential_store_write", "无法写入系统凭证库；不会降级保存明文文件", err)
	}
	return nil
}
func storeError(env, system, code, stage, message string, cause error) *core.Error {
	failure := &core.Error{Type: "config", Code: code, Stage: stage, Service: system, Message: message, Hint: "可通过宿主安全注入该产品和环境对应的密钥变量。"}
	if runtime.GOOS == "windows" {
		var native syscall.Errno
		if errors.As(cause, &native) {
			failure.WindowsErrorCode = uint32(native)
		}
		failure.Hint = "请在用户自己的普通 PowerShell 中运行 lingtu auth status --system " + system + " --env " + env + " --json 检查凭证来源；自动化会话仅在宿主支持安全密钥注入时配置对应环境变量。"
	}
	return failure
}
func Delete(env, system, origin string) error {
	if system == "idea" {
		return core.Invalid("旧系统标识 idea 已移除，请使用 create")
	}
	err := keyring.Delete("lingtu-cli", account(env, system, origin))
	if err != nil && err != keyring.ErrNotFound {
		return core.Fail("config", "无法删除本地凭证")
	}
	return nil
}
