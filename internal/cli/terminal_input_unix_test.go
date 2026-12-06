//go:build !windows

package cli

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestTerminalInputTimeoutAndCancellationLeaveInputUnread(t *testing.T) {
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	defer out.Close()
	if _, ready, err := readTerminalByte(context.Background(), in, time.Millisecond); ready || err != nil {
		t.Fatal(ready, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := readTerminalByte(ctx, in, time.Second); err == nil {
		t.Fatal("cancellation ignored")
	}
	if _, err := out.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	key, ready, err := readTerminalByte(context.Background(), in, time.Second)
	if key != 'x' || !ready || err != nil {
		t.Fatal(key, ready, err)
	}
}
