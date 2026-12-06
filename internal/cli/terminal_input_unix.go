//go:build !windows

package cli

import (
	"context"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// Poll before reading so cancellation never leaves a reader behind consuming
// the next operation's input. A timeout also disambiguates Escape from arrows.
func readTerminalByte(ctx context.Context, in *os.File, timeout time.Duration) (byte, bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return 0, false, nil
		}
		wait := min(remaining, 50*time.Millisecond)
		fds := []unix.PollFd{{Fd: int32(in.Fd()), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, max(1, int(wait.Milliseconds())))
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return 0, false, err
		}
		if n > 0 {
			var b [1]byte
			count, err := in.Read(b[:])
			if count == 0 && err == nil {
				err = io.EOF
			}
			return b[0], true, err
		}
	}
}

func supportsVirtualTerminal(*os.File) bool { return true }

func enableVirtualTerminal(*os.File) func() { return func() {} }
