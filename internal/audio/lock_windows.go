//go:build windows

package audio

import (
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"golang.org/x/sys/windows"
	"os"
)

func lock(path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, core.Fail("config", "无法打开Audio操作锁")
	}
	var o windows.Overlapped
	if e = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &o); e != nil {
		f.Close()
		return nil, core.Fail("conflict", "此Audio操作正在执行")
	}
	return f, nil
}
