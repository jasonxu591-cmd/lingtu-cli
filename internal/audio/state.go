// Package audio maintains local Audio requests, without credentials or backend imports.
package audio

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	api "github.com/jasonxu591-cmd/lingtu-cli/internal/systems/audio"
)

type Operation struct {
	Maximum      float64           `json:"maximum,omitempty"`
	Organization string            `json:"organization,omitempty"`
	Schema       int               `json:"schema"`
	ID           string            `json:"operation"`
	Environment  string            `json:"environment"`
	Origin       string            `json:"origin"`
	Kind         string            `json:"kind"`
	Key          string            `json:"idempotency_key"`
	Input        api.Input         `json:"input"`
	Source       string            `json:"source,omitempty"`
	SourceHash   string            `json:"source_hash,omitempty"`
	Upload       string            `json:"upload,omitempty"`
	UploadHash   string            `json:"upload_hash,omitempty"`
	JobID        string            `json:"job_id,omitempty"`
	State        string            `json:"state"`
	Clone        *api.CloneInput   `json:"clone,omitempty"`
	VoiceUpload  *api.VoiceUpload  `json:"voice_upload,omitempty"`
	VoiceClip    *api.VoiceClip    `json:"voice_clip,omitempty"`
	Voice        *api.PrivateVoice `json:"voice,omitempty"`
}

var operationID = regexp.MustCompile(`^[a-f0-9]{32}$`)

func New(env, origin, kind string) (Operation, error) {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		return Operation{}, core.Fail("internal", "无法创建操作标识")
	}
	id := hex.EncodeToString(b[:])
	return Operation{Schema: 1, ID: id, Environment: env, Origin: origin, Kind: kind, Key: id, State: "prepared"}, nil
}
func Dir(id string) (string, error) {
	if !operationID.MatchString(id) {
		return "", core.Invalid("操作ID无效")
	}
	d, e := config.Dir()
	return filepath.Join(d, "audio", id), e
}
func (o Operation) Save() error {
	d, e := Dir(o.ID)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(d, 0700); e != nil {
		return core.Fail("config", "无法创建Audio私有状态目录")
	}
	b, e := json.Marshal(o)
	if e != nil {
		return e
	}
	return config.Atomic(filepath.Join(d, "request.json"), b, 0600)
}
func Load(id, env, origin string) (Operation, error) {
	var o Operation
	d, e := Dir(id)
	if e != nil {
		return o, e
	}
	b, e := os.ReadFile(filepath.Join(d, "request.json"))
	if e != nil {
		return o, core.Fail("config", "无法读取Audio操作")
	}
	if json.Unmarshal(b, &o) != nil || o.Schema != 1 || o.ID != id || o.Key != id || o.Environment != env || o.Origin != origin || (o.Kind != "speak" && o.Kind != "transcribe" && o.Kind != "clone") {
		return o, core.Fail("conflict", "Audio操作损坏或不属于当前环境和地址")
	}
	return o, nil
}
func Hash(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", core.Invalid("无法读取素材")
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		return "", core.Invalid("素材须为普通文件")
	}
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", core.Fail("config", "无法核对素材")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func (o Operation) CheckFiles() error {
	for path, want := range map[string]string{o.Source: o.SourceHash, o.Upload: o.UploadHash} {
		if path == "" || want == "" {
			return core.Fail("conflict", "恢复素材信息缺失")
		}
		got, e := Hash(path)
		if e != nil {
			return e
		}
		if got != want {
			return core.Fail("conflict", "素材已变化；不能使用原幂等键恢复")
		}
	}
	return nil
}
func ReadUpload(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, core.Invalid("无法读取音频")
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > api.MaxFile {
		return nil, core.Invalid("音频须为普通文件，大小1字节到50 MiB")
	}
	b, e := io.ReadAll(io.LimitReader(f, api.MaxFile+1))
	if e != nil || len(b) == 0 || len(b) > api.MaxFile {
		return nil, core.Invalid("音频为空或超过50 MiB")
	}
	return b, nil
}

// Lock is released by the OS even after crashes; never unlink the lock inode.
func Lock(id string) (*os.File, error) {
	d, e := Dir(id)
	if e != nil {
		return nil, e
	}
	return lock(filepath.Join(d, "lock"))
}
