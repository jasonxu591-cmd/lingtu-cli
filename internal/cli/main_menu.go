package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func (a *App) mainMenu(cmd *cobra.Command, _ []string) error {
	if a.JSON {
		return a.result(map[string]any{"interactive": false, "options": []map[string]string{{"label": "登录", "command": "lingtu login"}, {"label": "切换工作区", "command": "lingtu switch"}, {"label": "账号与余额", "command": "lingtu balance --all"}}})
	}
	f, ok := a.In.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return cmd.Help()
	}
	if a.visualTerminal() {
		return a.visualMainMenu(cmd)
	}
	header := a.mainMenuSummary(cmd.Context())
	for {
		if _, err := fmt.Fprintf(a.Err, "\n%s\n\n  1. 登录\n  2. 切换工作区\n  3. 账号与余额\n  q. 退出\n输入编号：", header); err != nil {
			return err
		}
		choice, err := readMainMenuSelection(cmd.Context(), a.In)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		var action []string
		switch choice {
		case "q", "Q", "0":
			return nil
		case "1":
			action = []string{"login"}
			if a.System != "" {
				action = append(action, "--system", a.System)
			}
		case "2":
			action = []string{"switch"}
		case "3":
			fmt.Fprint(a.Err, "账号与余额\n\n", a.mainMenuContext(cmd.Context()))
			back, err := a.waitForMenuReturn(cmd.Context())
			if err != nil {
				return err
			}
			if !back {
				return nil
			}
			header = a.mainMenuSummary(cmd.Context())
			if cmd.Context().Err() != nil {
				return core.Fail("interrupted", "已退出主菜单")
			}
			continue
		default:
			if _, err := fmt.Fprintln(a.Err, "请输入 1、2、3 或 q。"); err != nil {
				return err
			}
			continue
		}
		// Each operation gets fresh flag/result state, but uses the same terminal.
		// The menu consumes exactly one line so subsequent login choices stay intact.
		args := append([]string{"--env", a.Environment, "--request-timeout", a.Timeout.String()}, action...)
		child := New(a.In, a.Out, a.Err, a.Version)
		child.Run(cmd.Context(), args)
		header = a.mainMenuSummary(cmd.Context())
		if cmd.Context().Err() != nil {
			return core.Fail("interrupted", "已退出主菜单")
		}
	}
}
func readMainMenuSelection(ctx context.Context, in io.Reader) (string, error) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		return readMainMenuTerminalLine(ctx, f)
	}
	type result struct {
		value string
		err   error
	}
	done := make(chan result, 1)
	go func() {
		var line strings.Builder
		var b [1]byte
		for {
			n, err := in.Read(b[:])
			if n > 0 {
				if b[0] == '\n' {
					done <- result{value: strings.TrimSpace(line.String())}
					return
				}
				line.WriteByte(b[0])
				if line.Len() > 64 {
					done <- result{err: core.Invalid("菜单输入过长，已退出")}
					return
				}
			}
			if err != nil {
				done <- result{err: err}
				return
			}
		}
	}()
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		return "", core.Fail("interrupted", "已退出主菜单")
	}
}

func readMainMenuTerminalLine(ctx context.Context, in *os.File) (string, error) {
	var line strings.Builder
	for {
		if ctx.Err() != nil {
			return "", core.Fail("interrupted", "已退出主菜单")
		}
		key, ready, err := readTerminalByte(ctx, in, 100*time.Millisecond)
		if err != nil {
			if ctx.Err() != nil {
				return "", core.Fail("interrupted", "已退出主菜单")
			}
			return "", err
		}
		if !ready {
			continue
		}
		if key == '\n' {
			return strings.TrimSpace(line.String()), nil
		}
		line.WriteByte(key)
		if line.Len() > 64 {
			return "", core.Invalid("菜单输入过长，已退出")
		}
	}
}
func (a *App) balanceCommand() *cobra.Command {
	var all bool
	cmd := &cobra.Command{Use: "balance", Args: argsN(0), Short: "查看灵途代做工作区或灵途 AI 导航余额；--all 查看各产品", RunE: func(cmd *cobra.Command, _ []string) error {
		if all {
			snapshot := a.productOverview(cmd.Context())
			if !a.JSON {
				text := renderOverview(snapshot)
				a.TextResult = &text
			}
			return a.result(map[string]any{"environment": a.Environment, "products": snapshot})
		}
		if a.System == "link2" {
			balance, err := a.link2Balance(cmd.Context())
			if err != nil {
				return err
			}
			if !a.JSON {
				text := renderLink2Balance(balance)
				a.TextResult = &text
			}
			return a.result(balance)
		}
		c, err := a.createClient(true)
		if err != nil {
			return err
		}
		if c.HTTP.Organization == "" {
			if err = a.ensureIdeaWorkspace(cmd.Context(), c); err != nil {
				return err
			}
		}
		list, err := c.Workspaces(cmd.Context())
		if err != nil {
			return err
		}
		for _, w := range list.Items {
			if w.ID != c.HTTP.Organization || w.Status != "active" {
				continue
			}
			wallet, err := c.WorkspaceWallet(cmd.Context(), w.ID)
			if err != nil {
				return err
			}
			if !a.JSON {
				text := fmt.Sprintf("当前工作区：%q\n%s", w.Name, renderWorkspaceBalance(wallet))
				a.TextResult = &text
			}
			return a.result(map[string]any{"workspace": w, "wallet": wallet, "environment": a.Environment})
		}
		return core.Fail("forbidden", "所选工作区已停用或你已无权访问，请运行 lingtu switch")
	}}
	cmd.Flags().BoolVar(&all, "all", false, "查看灵途 AI、灵途代做、声音大师和灵途 AI 导航的账号与余额")
	return cmd
}

func (a *App) visualMainMenu(cmd *cobra.Command) error {
	if out, ok := a.Err.(*os.File); ok {
		restoreVT := enableVirtualTerminal(out)
		defer restoreVT()
	}
	fmt.Fprint(a.Err, "\x1b[?1049h")
	defer fmt.Fprint(a.Err, "\x1b[?25h\x1b[?1049l")
	clearMenu(a.Err)
	fmt.Fprintln(a.Err, "正在获取账号与余额…")
	header := a.mainMenuSummary(cmd.Context())
	for {
		clearMenu(a.Err)
		index, err := a.terminalChoice(cmd.Context(), header, []string{"登录", "切换工作区", "账号与余额"})
		if err != nil {
			return err
		}
		if index < 0 {
			return nil
		}
		clearMenu(a.Err)
		if index == 2 {
			fmt.Fprintln(a.Err, "正在获取账号与余额…")
			rows := a.productOverview(cmd.Context())
			clearMenu(a.Err)
			fmt.Fprint(a.Err, "账号与余额\n\n", renderOverview(rows))
			back, err := a.waitForMenuReturn(cmd.Context())
			if err != nil {
				return err
			}
			if !back {
				return nil
			}
			if cmd.Context().Err() != nil {
				return core.Fail("interrupted", "已退出主菜单")
			}
			header = renderMenuSummary(rows, a.Environment)
			continue
		}
		if index != 2 {
			action := "login"
			if index == 1 {
				action = "switch"
			}
			args := []string{"--env", a.Environment, "--request-timeout", a.Timeout.String(), action}
			if index == 0 && a.System != "" {
				args = append(args, "--system", a.System)
			}
			child := New(a.In, a.Out, a.Err, a.Version)
			child.Run(cmd.Context(), args)
			if cmd.Context().Err() != nil {
				return core.Fail("interrupted", "已退出主菜单")
			}
			back, err := a.waitForMenuReturn(cmd.Context())
			if err != nil {
				return err
			}
			if !back {
				return nil
			}
		}
		clearMenu(a.Err)
		fmt.Fprintln(a.Err, "正在刷新账号与余额…")
		header = a.mainMenuSummary(cmd.Context())
		if cmd.Context().Err() != nil {
			return core.Fail("interrupted", "已退出主菜单")
		}
	}
}

func (a *App) waitForMenuReturn(ctx context.Context) (bool, error) {
	if a.visualTerminal() {
		if _, err := fmt.Fprint(a.Err, "\n按回车返回主菜单（按 q 退出）…"); err != nil {
			return false, err
		}
		in := a.In.(*os.File)
		state, err := term.MakeRaw(int(in.Fd()))
		if err != nil {
			_, err = readMainMenuSelection(ctx, a.In)
			return err == nil, err
		}
		defer term.Restore(int(in.Fd()), state)
		readByte := func(ctx context.Context, timeout time.Duration) (byte, bool, error) {
			return readTerminalByte(ctx, in, timeout)
		}
		return waitMenuReturnKey(ctx, readByte)
	}
	if _, err := fmt.Fprint(a.Err, "\n按回车返回主菜单…"); err != nil {
		return false, err
	}
	value, err := readMainMenuSelection(ctx, a.In)
	if err == io.EOF {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if value == "q" || value == "Q" {
		return false, nil
	}
	return true, nil
}

func waitMenuReturnKey(ctx context.Context, readByte terminalByteReader) (bool, error) {
	for {
		if ctx.Err() != nil {
			return false, core.Fail("interrupted", "已退出主菜单")
		}
		key, ready, err := readByte(ctx, 100*time.Millisecond)
		if err != nil {
			if err == io.EOF {
				return false, nil
			}
			if ctx.Err() != nil {
				return false, core.Fail("interrupted", "已退出主菜单")
			}
			return false, err
		}
		if !ready {
			continue
		}
		switch key {
		case '\r', '\n', ' ':
			return true, nil
		case 3:
			return false, core.Fail("interrupted", "已退出主菜单")
		case 4, 'q', 'Q':
			return false, nil
		case 27:
			_, bareEsc, err := readEscapeDirection(ctx, readByte)
			if err != nil {
				return false, err
			}
			if bareEsc {
				return false, nil
			}
		}
	}
}
