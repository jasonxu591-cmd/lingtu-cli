package maintenance

import (
	"fmt"
	"golang.org/x/sys/windows"
	"os"
)

func openLock(path string) (*os.File, error) {
	if info, err := os.Lstat(path); err == nil && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
		return nil, fmt.Errorf("安装锁不是普通文件")
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if _, err = f.WriteAt([]byte("0"), 0); err != nil {
		f.Close()
		return nil, err
	}
	var overlapped windows.Overlapped
	if err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &overlapped); err != nil {
		f.Close()
		return nil, fmt.Errorf("另一项安装正在进行，请稍后重试: %w", err)
	}
	return f, nil
}

func ownedDirectory(info os.FileInfo) bool { return true }
