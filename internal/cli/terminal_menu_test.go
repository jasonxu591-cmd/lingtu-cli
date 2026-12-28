package cli

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func scriptedByteReader(keys ...byte) terminalByteReader {
	i := 0
	return func(context.Context, time.Duration) (byte, bool, error) {
		if i >= len(keys) {
			return 0, false, nil
		}
		k := keys[i]
		i++
		return k, true, nil
	}
}

func TestRunTerminalChoiceRedrawsInPlaceWithoutSaveRestore(t *testing.T) {
	var out bytes.Buffer
	// Down arrow (ESC [ B), unrelated key ('x'), Enter.
	readByte := scriptedByteReader(27, '[', 'B', 'x', '\r')
	index, err := runTerminalChoice(
		context.Background(),
		"选择要绑定的产品",
		[]string{"灵途 AI", "灵途造物"},
		readByte,
		&out,
		func() int { return 80 },
	)
	if err != nil {
		t.Fatalf("runTerminalChoice failed: %v", err)
	}
	if index != 1 {
		t.Fatalf("index = %d, want 1", index)
	}
	rendered := out.String()
	if strings.Contains(rendered, "\x1b7") || strings.Contains(rendered, "\x1b8") {
		t.Fatalf("must not use DEC save/restore cursor, got %q", rendered)
	}
	// Initial draw + 1 redraw on Down arrow = 2 draws total (no extra redraw on ESC [ or 'x').
	if count := strings.Count(rendered, "选择要绑定的产品"); count != 2 {
		t.Fatalf("draw count = %d, want 2; output=%q", count, rendered)
	}
	// Menu has 6 lines (title, blank, 2 choices, blank, footer), so redraw moves up 5 lines.
	if !strings.Contains(rendered, "\x1b[5A\r\x1b[0J") {
		t.Fatalf("expected relative cursor-up redraw \\x1b[5A\\r\\x1b[0J, got %q", rendered)
	}
}

func TestRunTerminalMultiChoiceKeepsCursorAndRedrawsInPlace(t *testing.T) {
	var out bytes.Buffer
	// 1) Enter toggles item 0 (checked: [0], cursor stays on 0)
	// 2) Down arrow -> item 1
	// 3) Space toggles item 1 (checked: [0, 1], cursor stays on 1)
	// 4) Down arrow -> item 2
	// 5) Down arrow -> confirm (index 3)
	// 6) Enter confirms -> returns [0, 1]
	readByte := scriptedByteReader(
		'\r',
		27, '[', 'B',
		' ',
		27, '[', 'B',
		27, '[', 'B',
		'\r',
	)
	indices, err := runTerminalMultiChoice(
		context.Background(),
		"选择本次授权的应用 · 回车切换选中状态",
		[]string{"灵途创作", "灵途声音大师", "灵途 AI 导航"},
		func(n int) string { return fmt.Sprintf("打开授权网页（已选 %d 项）", n) },
		readByte,
		&out,
		func() int { return 80 },
	)
	if err != nil {
		t.Fatalf("runTerminalMultiChoice failed: %v", err)
	}
	if !reflect.DeepEqual(indices, []int{0, 1}) {
		t.Fatalf("indices = %v, want [0 1]", indices)
	}
	rendered := out.String()
	if strings.Contains(rendered, "\x1b7") || strings.Contains(rendered, "\x1b8") {
		t.Fatalf("must not use DEC save/restore cursor, got %q", rendered)
	}
	// 1 initial + 5 state changes = 6 draws; 5 relative redraws moving up 7 lines (8-line menu).
	if count := strings.Count(rendered, "\x1b[7A\r\x1b[0J"); count != 5 {
		t.Fatalf("in-place redraw count = %d, want 5", count)
	}
	if !strings.Contains(rendered, "打开授权网页（已选 2 项）") {
		t.Fatalf("expected updated selection count in output, got %q", rendered)
	}
}

func TestRunTerminalMultiChoiceRequiresAtLeastOneSelection(t *testing.T) {
	var out bytes.Buffer
	// Digit '4' + Enter on confirm with 0 selected -> shows notice; then '1' + Enter toggles item 0; then '4' + Enter confirms.
	readByte := scriptedByteReader('4', '\r', '1', '\r', '4', '\r')
	indices, err := runTerminalMultiChoice(
		context.Background(),
		"选择本次授权的应用 · 回车切换选中状态",
		[]string{"灵途创作", "灵途声音大师", "灵途 AI 导航"},
		func(n int) string { return fmt.Sprintf("打开授权网页（已选 %d 项）", n) },
		readByte,
		&out,
		func() int { return 80 },
	)
	if err != nil {
		t.Fatalf("runTerminalMultiChoice failed: %v", err)
	}
	if !reflect.DeepEqual(indices, []int{0}) {
		t.Fatalf("indices = %v, want [0]", indices)
	}
	if !strings.Contains(out.String(), "请至少选择 1 项") {
		t.Fatalf("expected empty-selection notice, got %q", out.String())
	}
}

func TestVisualLineCountWrapsWideCharacters(t *testing.T) {
	// "选择本次授权的应用" has 9 CJK chars = 18 display columns.
	// In a 10-column terminal that wraps to 2 visual rows.
	if got := visualLineCount("选择本次授权的应用\nabc", 10); got != 3 {
		t.Fatalf("visualLineCount = %d, want 3", got)
	}
	if got := visualLineCount("选择本次授权的应用\nabc", 80); got != 2 {
		t.Fatalf("visualLineCount = %d, want 2", got)
	}
}

func TestRunTerminalMultiChoiceToggleAllAndFooter(t *testing.T) {
	var out bytes.Buffer
	// 'a' selects all 3 -> 'a' deselects all -> 'a' selects all 3 -> '4' + Enter confirms.
	readByte := scriptedByteReader('a', 'a', 'a', '4', '\r')
	indices, err := runTerminalMultiChoice(
		context.Background(),
		"选择本次授权的应用 · 回车切换选中状态",
		[]string{"灵途创作", "灵途声音大师", "灵途 AI 导航"},
		func(n int) string { return fmt.Sprintf("打开授权网页（已选 %d 项）", n) },
		readByte,
		&out,
		func() int { return 80 },
	)
	if err != nil {
		t.Fatalf("runTerminalMultiChoice failed: %v", err)
	}
	if !reflect.DeepEqual(indices, []int{0, 1, 2}) {
		t.Fatalf("indices = %v, want [0 1 2]", indices)
	}
	rendered := out.String()
	if !strings.Contains(rendered, multiChoiceFooter) {
		t.Fatalf("expected multi-choice footer %q in output", multiChoiceFooter)
	}
	if !strings.Contains(rendered, "打开授权网页（已选 3 项）") {
		t.Fatalf("expected all-selected count in output, got %q", rendered)
	}
}

func TestWaitMenuReturnKey(t *testing.T) {
	back, err := waitMenuReturnKey(context.Background(), scriptedByteReader('\r'))
	if err != nil || !back {
		t.Fatalf("Enter: got (%v, %v), want (true, nil)", back, err)
	}
	back, err = waitMenuReturnKey(context.Background(), scriptedByteReader('q'))
	if err != nil || back {
		t.Fatalf("q: got (%v, %v), want (false, nil)", back, err)
	}
	back, err = waitMenuReturnKey(context.Background(), scriptedByteReader(3))
	if err == nil || back {
		t.Fatalf("Ctrl+C: got (%v, %v), want (false, error)", back, err)
	}
}
