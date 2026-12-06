package tasks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func Save(r Reference) error {
	d, err := config.Dir()
	if err != nil {
		return err
	}
	d = filepath.Join(d, "tasks")
	if err = os.MkdirAll(d, 0700); err != nil {
		return core.Fail("config", "无法创建任务索引目录")
	}
	b, _ := json.Marshal(r)
	sum := sha256.Sum256([]byte(r.Encode()))
	return config.Atomic(filepath.Join(d, hex.EncodeToString(sum[:])+".json"), b, 0600)
}
func List(env string) ([]Reference, error) {
	result := []Reference{}
	d, err := config.Dir()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(filepath.Join(d, "tasks"))
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return nil, core.Fail("config", "无法读取任务索引")
	}
	sort.SliceStable(files, func(i, j int) bool {
		a, ae := files[i].Info()
		b, be := files[j].Info()
		return ae == nil && be == nil && a.ModTime().After(b.ModTime())
	})
	for _, f := range files {
		if f.IsDir() || filepath.Ext(f.Name()) != ".json" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d, "tasks", f.Name()))
		if err != nil {
			return nil, core.Fail("config", "无法读取任务索引项")
		}
		var r Reference
		if json.Unmarshal(b, &r) != nil {
			return nil, core.Fail("config", "任务索引损坏")
		}
		if r.Environment == env {
			result = append(result, r)
		}
	}
	return result, nil
}
