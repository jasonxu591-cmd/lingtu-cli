package cli

import (
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func (a *App) configCommand() *cobra.Command {
	root := &cobra.Command{Use: "config", Short: "管理不含密钥的环境配置"}
	var origin, org string
	set := &cobra.Command{Use: "set", Args: argsN(0), Short: "配置系统 origin；不会复制旧地址上的凭证", RunE: func(cmd *cobra.Command, args []string) error {
		if !config.Name.MatchString(a.System) {
			return core.Invalid("请通过 --system 指定系统")
		}
		if err := core.ValidateOrigin(origin, a.Environment); err != nil {
			return err
		}
		c, err := config.Load()
		if err != nil {
			return err
		}
		if c.Environments[a.Environment] == nil {
			c.Environments[a.Environment] = map[string]config.System{}
		}
		c.Environments[a.Environment][a.System] = config.System{Origin: strings.TrimRight(origin, "/"), Organization: org}
		if err = config.Save(c); err != nil {
			return err
		}
		return a.result(c.Environments[a.Environment][a.System])
	}}
	set.Flags().StringVar(&origin, "origin", "", "系统 API origin")
	set.Flags().StringVar(&org, "organization", "", "组织上下文（仅在适配器支持时发送）")
	show := &cobra.Command{Use: "show", Args: argsN(0), Short: "显示非敏感配置", RunE: func(cmd *cobra.Command, args []string) error {
		c, err := config.Load()
		if err != nil {
			return err
		}
		return a.result(c)
	}}
	root.AddCommand(set, show)
	return root
}
func (a *App) doctorCommand() *cobra.Command {
	return &cobra.Command{Use: "doctor", Args: argsN(0), Short: "检查本地配置；不发起业务请求", RunE: func(cmd *cobra.Command, args []string) error {
		c, err := config.Load()
		if err != nil {
			return err
		}
		d, err := config.Dir()
		if err != nil {
			return err
		}
		generators := 0
		for _, cap := range a.Capabilities {
			if cap.New != nil {
				generators++
			}
		}
		return a.result(map[string]any{"version": a.Version, "environment": a.Environment, "config_dir": d, "config_schema": c.Schema, "registered_capabilities": len(a.Capabilities), "registered_generators": generators, "network_verified": false, "note": "仅检查本地配置，不代表凭证有效或业务服务可用"})
	}}
}
func (a *App) capabilitiesCommand() *cobra.Command {
	return &cobra.Command{Use: "capabilities", Args: argsN(0), Short: "列出已接通的能力及其后端系统", RunE: func(cmd *cobra.Command, args []string) error {
		list := []map[string]any{}
		for _, c := range a.Capabilities {
			operations := c.Operations
			if operations == nil {
				operations = []string{"generate", "tasks get", "tasks wait", "tasks download"}
			}
			list = append(list, map[string]any{"name": c.Name, "description": c.Description, "system": c.System, "operations": operations, "generation": c.New != nil})
		}
		return a.result(map[string]any{"capabilities": list})
	}}
}
func (a *App) schemaCommand(root *cobra.Command) *cobra.Command {
	return &cobra.Command{Use: "schema [command path...]", Short: "查看命令参数，供脚本和 Agent 读取", RunE: func(cmd *cobra.Command, args []string) error {
		target, rest, err := root.Find(args)
		if err != nil || len(rest) > 0 || (target == root && len(args) > 0) {
			return core.Invalid("找不到对应命令")
		}
		type flag struct {
			Name        string `json:"name"`
			Type        string `json:"type"`
			Default     string `json:"default"`
			Description string `json:"description"`
		}
		flags := []flag{}
		target.Flags().VisitAll(func(f *pflag.Flag) { flags = append(flags, flag{f.Name, f.Value.Type(), f.DefValue, f.Usage}) })
		children := []string{}
		for _, child := range target.Commands() {
			if !child.Hidden {
				children = append(children, child.Name())
			}
		}
		result := map[string]any{"command": target.CommandPath(), "usage": target.Use, "description": target.Short, "flags": flags, "subcommands": children, "globals": []string{"--json", "--env", "--system", "--request-timeout"}}
		if target.Long != "" {
			result["details"] = target.Long
		}
		if target.Example != "" {
			result["examples"] = target.Example
		}
		return a.result(result)
	}}
}
func (a *App) taskListCommand(capability string) *cobra.Command {
	var limit int
	command := &cobra.Command{Use: "list", Args: argsN(0), Short: "列出本地任务引用，不查询服务端", RunE: func(cmd *cobra.Command, args []string) error {
		if limit < 1 || limit > 1000 {
			return core.Invalid("limit 必须为 1–1000")
		}
		refs, err := tasks.List(a.Environment)
		if err != nil {
			return err
		}
		rows := []map[string]string{}
		for _, r := range refs {
			if capability != "" && r.Capability != capability {
				continue
			}
			if a.System != "" && r.System != a.System {
				continue
			}
			if len(rows) >= limit {
				break
			}
			rows = append(rows, map[string]string{"ref": r.Encode(), "system": r.System, "capability": r.Capability, "id": r.ID})
		}
		return a.result(rows)
	}}
	command.Flags().IntVar(&limit, "limit", 20, "最多显示的任务数")
	return command
}
