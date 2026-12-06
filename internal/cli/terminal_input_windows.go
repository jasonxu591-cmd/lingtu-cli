//go:build windows

package cli

import (
	"context"
	"io"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL        = syscall.NewLazyDLL("kernel32.dll")
	procPeekConsoleInW = kernel32DLL.NewProc("PeekConsoleInputW")
	procReadConsoleInW = kernel32DLL.NewProc("ReadConsoleInputW")
)

const keyEventType = 0x0001

type consoleInputRecord struct {
	EventType uint16
	_         uint16
	Event     [16]byte
}

func consumeNonKeyEvents(handle windows.Handle) bool {
	var rec consoleInputRecord
	var read uint32
	for {
		r1, _, _ := procPeekConsoleInW.Call(
			uintptr(handle),
			uintptr(unsafe.Pointer(&rec)),
			1,
			uintptr(unsafe.Pointer(&read)),
		)
		if r1 == 0 {
			// Not a console input handle; fall back to normal Read.
			return true
		}
		if read == 0 {
			return false
		}
		if rec.EventType == keyEventType {
			return true
		}
		// Discard mouse, focus, or window-resize events so Read does not block.
		_, _, _ = procReadConsoleInW.Call(
			uintptr(handle),
			uintptr(unsafe.Pointer(&rec)),
			1,
			uintptr(unsafe.Pointer(&read)),
		)
	}
}

func readTerminalByte(ctx context.Context, in *os.File, timeout time.Duration) (byte, bool, error) {
	deadline := time.Now().Add(timeout)
	handle := windows.Handle(in.Fd())
	for {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return 0, false, nil
		}
		result, err := windows.WaitForSingleObject(handle, uint32(max(1, min(remaining, 50*time.Millisecond).Milliseconds())))
		if err != nil {
			return 0, false, err
		}
		if result == windows.WAIT_OBJECT_0 {
			if !consumeNonKeyEvents(handle) {
				continue
			}
			var b [1]byte
			count, err := in.Read(b[:])
			if count == 0 && err == nil {
				err = io.EOF
			}
			return b[0], true, err
		}
	}
}

func supportsVirtualTerminal(out *os.File) bool {
	handle := windows.Handle(out.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return false
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return true
	}
	if err := windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return false
	}
	_ = windows.SetConsoleMode(handle, mode)
	return true
}

func enableVirtualTerminal(out *os.File) func() {
	handle := windows.Handle(out.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return func() {}
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return func() {}
	}
	if err := windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return func() {}
	}
	return func() {
		_ = windows.SetConsoleMode(handle, mode)
	}
}
