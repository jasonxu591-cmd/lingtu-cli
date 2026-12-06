package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"golang.org/x/term"
)

// Visual controls are only emitted when both input and output are terminals.
func (a *App) visualTerminal() bool {
	in, iok := a.In.(*os.File)
	out, ook := a.Err.(*os.File)
	return !a.JSON && iok && ook && term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(out.Fd())) && os.Getenv("TERM") != "dumb" && supportsVirtualTerminal(out)
}

func clearMenu(out io.Writer) { fmt.Fprint(out, "\x1b[H\x1b[2J") }

// terminalChoice owns raw mode only while choosing; browser login and hidden
// credential entry always receive the terminal in its original mode.
func (a *App) terminalChoice(ctx context.Context, title string, labels []string) (int, error) {
	in := a.In.(*os.File)
	out := a.Err.(*os.File)
	restoreVT := enableVirtualTerminal(out)
	defer restoreVT()
	state, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return -1, err
	}
	defer func() {
		fmt.Fprint(a.Err, "\r\n\x1b[?25h")
		_ = term.Restore(int(in.Fd()), state)
	}()
	readByte := func(ctx context.Context, timeout time.Duration) (byte, bool, error) {
		return readTerminalByte(ctx, in, timeout)
	}
	return runTerminalChoice(ctx, title, labels, readByte, a.Err, func() int {
		return terminalWidth(a.Err)
	})
}

func (a *App) terminalMultiChoice(ctx context.Context, title string, labels []string, confirmLabel func(int) string) ([]int, error) {
	in := a.In.(*os.File)
	out := a.Err.(*os.File)
	restoreVT := enableVirtualTerminal(out)
	defer restoreVT()
	state, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return nil, err
	}
	defer func() {
		fmt.Fprint(a.Err, "\r\n\x1b[?25h")
		_ = term.Restore(int(in.Fd()), state)
	}()
	readByte := func(ctx context.Context, timeout time.Duration) (byte, bool, error) {
		return readTerminalByte(ctx, in, timeout)
	}
	return runTerminalMultiChoice(ctx, title, labels, confirmLabel, readByte, a.Err, func() int {
		return terminalWidth(a.Err)
	})
}

type terminalByteReader func(context.Context, time.Duration) (byte, bool, error)

type menuRenderer struct {
	out        io.Writer
	widthFn    func() int
	drawnLines int
}

func (r *menuRenderer) draw(text string) error {
	var b strings.Builder
	// Move back relative to the previous frame instead of using DEC save/restore:
	// when the menu reaches the bottom of the terminal and scrolls, absolute saved
	// coordinates drift down and cause every redraw to append below the old menu.
	if r.drawnLines > 0 {
		if r.drawnLines > 1 {
			fmt.Fprintf(&b, "\x1b[%dA", r.drawnLines-1)
		}
		b.WriteString("\r\x1b[0J")
	} else {
		b.WriteString("\r\x1b[0J\x1b[?25l")
	}
	b.WriteString(strings.ReplaceAll(text, "\n", "\r\n"))
	if _, err := fmt.Fprint(r.out, b.String()); err != nil {
		return err
	}
	width := 0
	if r.widthFn != nil {
		width = r.widthFn()
	}
	r.drawnLines = visualLineCount(text, width)
	return nil
}

func terminalWidth(w io.Writer) int {
	if f, ok := w.(*os.File); ok {
		if width, _, err := term.GetSize(int(f.Fd())); err == nil && width > 0 {
			return width
		}
	}
	return 0
}

func visualLineCount(text string, width int) int {
	lines := strings.Split(text, "\n")
	if width <= 0 {
		return len(lines)
	}
	total := 0
	for _, line := range lines {
		cols := displayWidth(line)
		if cols <= 0 {
			total++
			continue
		}
		total += (cols-1)/width + 1
	}
	return total
}

func displayWidth(s string) int {
	width := 0
	inEscape := false
	for _, r := range s {
		if inEscape {
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				inEscape = false
			}
			continue
		}
		if r == '\x1b' {
			inEscape = true
			continue
		}
		if r == '\r' {
			continue
		}
		if isWideRune(r) {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func isWideRune(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2E80 && r <= 0x303E) ||
		(r >= 0x3041 && r <= 0x33FF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x4E00 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x20000 && r <= 0x2FFFD) ||
		(r >= 0x30000 && r <= 0x3FFFD)
}

const (
	singleChoiceFooter = "↑↓ 选择 · 回车确认 · q 返回 · Ctrl+C 退出"
	multiChoiceFooter  = "↑↓ 选择 · 空格/回车勾选 · a 全选 · q 返回 · Ctrl+C 退出"
)

func renderChoiceMenu(title string, labels []string, selected int, digits, notice, footer string) string {
	var b strings.Builder
	b.WriteString(title)
	b.WriteString("\n\n")
	for i, label := range labels {
		marker := "  "
		if i == selected {
			marker = "› "
		}
		fmt.Fprintf(&b, "%s%d. %s\n", marker, i+1, label)
	}
	b.WriteString("\n" + footer)
	if digits != "" {
		b.WriteString("  编号：" + digits)
	}
	if notice != "" {
		b.WriteString("  " + notice)
	}
	return b.String()
}

func readEscapeDirection(ctx context.Context, readByte terminalByteReader) (dir byte, isBareEsc bool, err error) {
	next, ready, err := readByte(ctx, 80*time.Millisecond)
	if err != nil {
		return 0, false, err
	}
	if !ready {
		return 0, true, nil
	}
	if next != '[' && next != 'O' {
		return 0, false, nil
	}
	code, ready, err := readByte(ctx, 80*time.Millisecond)
	if err != nil {
		return 0, false, err
	}
	if !ready {
		return 0, false, nil
	}
	return code, false, nil
}

func runTerminalChoice(ctx context.Context, title string, labels []string, readByte terminalByteReader, out io.Writer, widthFn func() int) (int, error) {
	renderer := &menuRenderer{out: out, widthFn: widthFn}
	selected := 0
	digits := ""
	dirty := true
	for {
		if dirty {
			if err := renderer.draw(renderChoiceMenu(title, labels, selected, digits, "", singleChoiceFooter)); err != nil {
				return -1, err
			}
			dirty = false
		}
		if err := ctx.Err(); err != nil {
			return -1, core.Fail("interrupted", "已退出选择")
		}
		key, ready, err := readByte(ctx, 100*time.Millisecond)
		if err != nil {
			return -1, err
		}
		if !ready {
			continue
		}
		switch key {
		case 27:
			dir, bareEsc, err := readEscapeDirection(ctx, readByte)
			if err != nil {
				return -1, err
			}
			if bareEsc {
				return -1, nil
			}
			switch dir {
			case 'A':
				selected = (selected + len(labels) - 1) % len(labels)
				digits = ""
				dirty = true
			case 'B':
				selected = (selected + 1) % len(labels)
				digits = ""
				dirty = true
			}
		case 3:
			return -1, core.Fail("interrupted", "已退出选择")
		case 4, 'q', 'Q':
			return -1, nil
		case '\r', '\n':
			if digits != "" {
				value, e := strconv.Atoi(digits)
				if e != nil || value < 1 || value > len(labels) {
					digits = ""
					dirty = true
					continue
				}
				selected = value - 1
			}
			return selected, nil
		case 127, 8:
			if len(digits) > 0 {
				digits = digits[:len(digits)-1]
				dirty = true
			}
		default:
			if key >= '0' && key <= '9' && len(digits) < 6 {
				digits += string(key)
				dirty = true
			}
		}
	}
}

func runTerminalMultiChoice(ctx context.Context, title string, labels []string, confirmLabel func(int) string, readByte terminalByteReader, out io.Writer, widthFn func() int) ([]int, error) {
	renderer := &menuRenderer{out: out, widthFn: widthFn}
	checked := make([]bool, len(labels))
	total := len(labels) + 1
	selected := 0
	digits := ""
	notice := ""
	dirty := true
	buildChoices := func() ([]string, int) {
		choices := make([]string, 0, total)
		count := 0
		for i, label := range labels {
			mark := "○"
			if checked[i] {
				mark = "✓"
				count++
			}
			choices = append(choices, mark+" "+label)
		}
		choices = append(choices, confirmLabel(count))
		return choices, count
	}
	for {
		if dirty {
			choices, _ := buildChoices()
			if err := renderer.draw(renderChoiceMenu(title, choices, selected, digits, notice, multiChoiceFooter)); err != nil {
				return nil, err
			}
			dirty = false
		}
		if err := ctx.Err(); err != nil {
			return nil, core.Fail("interrupted", "已退出选择")
		}
		key, ready, err := readByte(ctx, 100*time.Millisecond)
		if err != nil {
			return nil, err
		}
		if !ready {
			continue
		}
		switch key {
		case 27:
			dir, bareEsc, err := readEscapeDirection(ctx, readByte)
			if err != nil {
				return nil, err
			}
			if bareEsc {
				return nil, nil
			}
			switch dir {
			case 'A':
				selected = (selected + total - 1) % total
				digits = ""
				notice = ""
				dirty = true
			case 'B':
				selected = (selected + 1) % total
				digits = ""
				notice = ""
				dirty = true
			}
		case 3:
			return nil, core.Fail("interrupted", "已退出选择")
		case 4, 'q', 'Q':
			return nil, nil
		case 'a', 'A':
			allChecked := true
			for _, ok := range checked {
				if !ok {
					allChecked = false
					break
				}
			}
			for i := range checked {
				checked[i] = !allChecked
			}
			digits = ""
			notice = ""
			dirty = true
		case ' ':
			if selected < len(labels) {
				checked[selected] = !checked[selected]
				digits = ""
				notice = ""
				dirty = true
			}
		case '\r', '\n':
			if digits != "" {
				value, e := strconv.Atoi(digits)
				digits = ""
				if e != nil || value < 1 || value > total {
					dirty = true
					continue
				}
				selected = value - 1
			}
			if selected < len(labels) {
				checked[selected] = !checked[selected]
				notice = ""
				dirty = true
				continue
			}
			var indices []int
			for i, ok := range checked {
				if ok {
					indices = append(indices, i)
				}
			}
			if len(indices) > 0 {
				return indices, nil
			}
			notice = "请至少选择 1 项"
			dirty = true
		case 127, 8:
			if len(digits) > 0 {
				digits = digits[:len(digits)-1]
				dirty = true
			}
		default:
			if key >= '0' && key <= '9' && len(digits) < 6 {
				digits += string(key)
				notice = ""
				dirty = true
			}
		}
	}
}

func (a *App) choose(ctx context.Context, title string, labels []string) (int, error) {
	index, err := a.terminalChoice(ctx, title, labels)
	if err != nil {
		return -1, err
	}
	if index < 0 {
		return -1, core.Invalid("已取消选择")
	}
	return index, nil
}

func (a *App) chooseMulti(ctx context.Context, title string, labels []string, confirmLabel func(int) string) ([]int, error) {
	indices, err := a.terminalMultiChoice(ctx, title, labels, confirmLabel)
	if err != nil {
		return nil, err
	}
	if len(indices) == 0 {
		return nil, core.Invalid("已取消选择")
	}
	return indices, nil
}
