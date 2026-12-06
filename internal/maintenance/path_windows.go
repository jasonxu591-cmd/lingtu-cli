package maintenance

import (
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Only update this user's environment, never machine-wide PATH.
func AddPath(directory string) (string, error) {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	value, kind, err := key.GetStringValue("Path")
	if err != nil && err != registry.ErrNotExist {
		return "", err
	}
	for _, part := range strings.Split(value, ";") {
		expanded, expandErr := registry.ExpandString(strings.Trim(part, `"`))
		if expandErr != nil {
			expanded = part
		}
		// Preserve all existing text, including expandable Windows variables.
		if strings.EqualFold(filepath.Clean(expanded), filepath.Clean(directory)) {
			return `HKCU\Environment\Path`, nil
		}
	}
	if value != "" && !strings.HasSuffix(value, ";") {
		value += ";"
	}
	value += directory
	if kind == registry.SZ {
		err = key.SetStringValue("Path", value)
	} else {
		err = key.SetExpandStringValue("Path", value)
	}
	if err == nil {
		notifyEnvironmentChange()
	}
	return `HKCU\Environment\Path`, err
}

func notifyEnvironmentChange() {
	// Let Explorer refresh its environment for newly launched terminals. Existing
	// terminals keep their environment. A missing GUI must not undo a saved PATH.
	// https://learn.microsoft.com/windows/win32/winmsg/wm-settingchange
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")
	if proc.Find() != nil {
		return
	}
	environment, _ := windows.UTF16PtrFromString("Environment")
	var result uintptr
	proc.Call(0xffff, 0x001a, 0, uintptr(unsafe.Pointer(environment)), 0x0002, 200, uintptr(unsafe.Pointer(&result)))
	runtime.KeepAlive(environment)
}
