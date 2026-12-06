//go:build !windows

package audio

import (
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"golang.org/x/sys/unix"
	"os"
)

func lock(path string) (*os.File, error) {
	fd, e := unix.Open(path, unix.O_RDWR|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if e != nil {
		return nil, core.Fail("config", "无法打开Audio操作锁")
	}
	f := os.NewFile(uintptr(fd), path)
	if e = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); e != nil {
		f.Close()
		return nil, core.Fail("conflict", "此Audio操作正在执行")
	}
	return f, nil
}
