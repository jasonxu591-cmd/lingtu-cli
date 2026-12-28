package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/term"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
	"github.com/spf13/cobra"
)

func (a *App) workspaceCommand() *cobra.Command {
	root := &cobra.Command{Use: "workspace [id]", Aliases: []string{"workspaces", "switch"}, Short: "查看和切换灵途创作扣费工作区（仅保存到本机当前环境）"}
	for _, op := range []string{"list", "current", "use"} {
		operation := op
		use, n := op, 0
		if op == "use" {
			use += " [id]"
		}
		argsCheck := argsN(n)
		if op == "use" {
			argsCheck = func(_ *cobra.Command, args []string) error {
				if len(args) > 1 {
					return core.Invalid("最多提供一个工作区 ID")
				}
				return nil
			}
		}
		sub := &cobra.Command{Use: use, Args: argsCheck, RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.createClient(true)
			if err != nil {
				return err
			}
			list, err := c.Workspaces(cmd.Context())
			if err != nil {
				return err
			}
			selected := c.HTTP.Organization
			if operation == "list" {
				return a.result(map[string]any{"items": list.Items, "selectedId": selected, "defaultId": list.ActiveID})
			}
			if operation == "use" {
				if len(args) > 0 {
					selected = args[0]
				} else {
					selected, err = a.pickWorkspace(cmd.Context(), list.Items)
					if err != nil {
						return err
					}
				}
			}
			if selected == "" {
				return core.Invalid("尚未选择扣费工作区，请运行 lingtu switch")
			}
			var workspace *create.Workspace
			for i := range list.Items {
				if list.Items[i].ID == selected && list.Items[i].Status == "active" {
					workspace = &list.Items[i]
					break
				}
			}
			if workspace == nil {
				return core.Fail("forbidden", "所选工作区已停用或你已无权访问；请重新选择")
			}
			wallet, err := c.WorkspaceWallet(cmd.Context(), selected)
			if err != nil {
				return err
			}
			if operation == "use" {
				if err = a.saveIdeaWorkspace(c, selected); err != nil {
					return err
				}
				if !a.JSON {
					text := fmt.Sprintf("已切换到工作区：%q\n%s", workspace.Name, renderWorkspaceBalance(wallet))
					a.TextResult = &text
				}
			}
			return a.result(map[string]any{"workspace": workspace, "wallet": wallet, "environment": a.Environment})
		}}
		root.AddCommand(sub)
		if op == "use" {
			root.Args = sub.Args
			root.RunE = sub.RunE
		}
	}
	return root
}
func renderWorkspaceBalance(wallet create.WorkspaceWallet) string {
	switch wallet.Status {
	case "unauthorized":
		return "余额：个人共享算力未授权\n"
	case "unavailable":
		return "余额：个人共享算力暂不可用\n"
	}
	text := fmt.Sprintf("可用算力：%s\n冻结算力：%s\n", *wallet.Available, *wallet.Frozen)
	if wallet.Source == "personal" {
		text = "扣费来源：账号中心个人共享算力\n" + text
	}
	return text
}

func (a *App) ideaReferenceClient(r tasks.Reference) (*create.Client, error) {
	c, err := a.createClient(true)
	if err == nil && r.Organization != "" {
		c.HTTP.Organization = r.Organization
	}
	return c, err
}

// Submit video with its explicit cap using the public single-POST contract.
// Image and extraction previews validate the selected workspace and its balance.
// The image server obtains a real-time quote and reserves that amount within the submitted cap.
func (a *App) submitIdeaCreation(ctx context.Context, c *create.Client, r *tasks.Reference, attempt *imageAttempt, body map[string]any) (create.CreationTask, error) {
	attempt.Stage = "workspace"
	if body["kind"] == "tiktok" {
		input, ok := body["input"].(map[string]any)
		var raw string
		if ok {
			raw, _ = input["url"].(string)
		} else if values, yes := body["input"].(map[string]string); yes {
			raw = values["url"]
		}
		if err := create.ValidateExtractionURL(raw); err != nil {
			return create.CreationTask{}, err
		}
	}

	if c.HTTP.Organization == "" {
		if err := a.ensureIdeaWorkspace(ctx, c); err != nil {
			return create.CreationTask{}, err
		}
		r.Organization = c.HTTP.Organization
		if err := tasks.Save(*r); err != nil {
			return create.CreationTask{}, err
		}
	}
	// The public video contract specifies one tasks POST, without a separate preview.
	// Keep the caller's catalogue-derived cap; the server prices and reserves it.
	if body["kind"] == "video" {
		return c.Creation(ctx, "POST", "tasks", r.ID, body)
	}
	if body["kind"] == "image" {
		attempt.Stage = "catalog"
		input, _ := body["input"].(map[string]any)
		if err := resolveImageResolutions(ctx, c, input); err != nil {
			return create.CreationTask{}, err
		}
	}
	attempt.Stage = "preview"
	preview, err := c.PreviewCreation(ctx, body)
	if err != nil {
		return create.CreationTask{}, err
	}
	units := func(s string) int64 {
		whole, decimal, found := strings.Cut(s, ".")
		if !found {
			decimal = "0"
		}
		v, _ := strconv.ParseInt(whole+decimal, 10, 64)
		return v
	}
	attempt.Stage = "budget"
	if units(preview.EstimatedCredits) > units(body["maxCredits"].(string)) {
		return create.CreationTask{}, core.Invalid("预计扣费超过 --max-credits 上限，已停止提交")
	}
	attempt.Stage = "balance"
	if units(preview.AvailableCredits) < units(preview.EstimatedCredits) {
		return create.CreationTask{}, core.Fail("insufficient_balance", "所选工作区可用算力不足，已停止提交")
	}
	attempt.Stage = "preview_output"
	if a.JSON {
		err = json.NewEncoder(a.Err).Encode(map[string]any{"event": "billing_preview", "data": preview})
	} else {
		_, err = fmt.Fprintf(a.Err, "扣费工作区：%q（%s）\n可用算力：%s；预计扣费：%s\n", preview.OrganizationName, preview.OrganizationID, preview.AvailableCredits, preview.EstimatedCredits)
	}
	if err != nil {
		return create.CreationTask{}, err
	}
	attempt.Stage = "local_index"
	r.Organization = preview.OrganizationID
	if err = tasks.Save(*r); err != nil {
		return create.CreationTask{}, err
	}
	if body["kind"] == "tiktok" {
		body["maxCredits"] = preview.EstimatedCredits
	}
	attempt.Stage = "submit"
	task, err := c.Creation(ctx, "POST", "tasks", r.ID, body)
	task.BillingPreview = &preview
	return task, err
}

func (a *App) saveIdeaWorkspace(c *create.Client, id string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.Environments[a.Environment] == nil {
		cfg.Environments[a.Environment] = map[string]config.System{}
	}
	cfg.Environments[a.Environment]["create"] = config.System{Origin: c.HTTP.Origin, Organization: id}
	return config.Save(cfg)
}
func (a *App) ensureIdeaWorkspace(ctx context.Context, c *create.Client) error {
	list, err := c.Workspaces(ctx)
	if err != nil {
		return err
	}
	id, err := a.pickWorkspace(ctx, list.Items)
	if err != nil {
		return err
	}
	if _, err = c.WorkspaceWallet(ctx, id); err != nil {
		return err
	}
	if err = a.saveIdeaWorkspace(c, id); err != nil {
		return err
	}
	c.HTTP.Organization = id
	return nil
}
func (a *App) pickWorkspace(ctx context.Context, all []create.Workspace) (string, error) {
	items := []create.Workspace{}
	for _, item := range all {
		if item.Status == "active" {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return "", core.Fail("forbidden", "没有可用工作区，请先在灵途创作网页加入或创建工作区")
	}
	if len(items) == 1 {
		if !a.JSON {
			if _, err := fmt.Fprintf(a.Err, "只有一个可用工作区，自动选中：%q\n", items[0].Name); err != nil {
				return "", err
			}
		}
		return items[0].ID, nil
	}
	f, ok := a.In.(*os.File)
	if a.JSON || !ok || !term.IsTerminal(int(f.Fd())) {
		return "", core.Invalid("有多个工作区，请在交互终端运行 lingtu switch；脚本可使用 lingtu workspace use <id> 或 --organization <id>")
	}
	if a.visualTerminal() {
		labels := make([]string, len(items))
		for i, item := range items {
			labels[i] = fmt.Sprintf("%q", item.Name)
		}
		index, err := a.choose(ctx, "选择灵途创作工作区", labels)
		if err != nil {
			return "", err
		}
		return items[index].ID, nil
	}
	return readWorkspaceChoice(a.In, a.Err, items)
}
func readWorkspaceChoice(in io.Reader, out io.Writer, items []create.Workspace) (string, error) {
	if _, err := fmt.Fprintln(out, "选择灵途创作工作区："); err != nil {
		return "", err
	}
	for i, w := range items {
		if _, err := fmt.Fprintf(out, "  %d. %q\n", i+1, w.Name); err != nil {
			return "", err
		}
	}
	for {
		if _, err := fmt.Fprint(out, "输入编号，输入 q 取消："); err != nil {
			return "", err
		}
		var line strings.Builder
		var b [1]byte
		for {
			n, err := in.Read(b[:])
			if n > 0 {
				if b[0] == '\n' {
					break
				}
				line.WriteByte(b[0])
				if line.Len() > 64 {
					return "", core.Invalid("选择输入过长，已取消")
				}
			}
			if err != nil {
				return "", core.Invalid("未完成工作区选择，已取消")
			}
		}
		value := strings.TrimSpace(line.String())
		if strings.EqualFold(value, "q") {
			return "", core.Invalid("已取消工作区切换")
		}
		n, err := strconv.Atoi(value)
		if err == nil && n >= 1 && n <= len(items) {
			return items[n-1].ID, nil
		}
		if _, err := fmt.Fprintln(out, "请输入有效编号或 q。"); err != nil {
			return "", err
		}
	}
}
