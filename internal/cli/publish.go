package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	assets "github.com/jasonxu591-cmd/lingtu-cli"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func publishCapability() Capability {
	operations := []string{}
	for _, spec := range publishCommands {
		operations = append(operations, strings.Join(spec.Path, " "))
	}
	for name := range lingtuai.PublicOperations {
		operations = append(operations, "api "+name)
	}
	sort.Strings(operations)
	return Capability{Name: "video-publish", System: "lingtuai", Description: "TikTok 视频与图文排期、方案审核、确认发布、任务与云草稿管理", Operations: operations, Command: func(a *App) *cobra.Command { return a.publishCommand() }}
}
func (a *App) publishCommand() *cobra.Command {
	root := &cobra.Command{Use: "publish", Short: "TikTok 视频与图文发布；默认预览，确认后提交"}
	nodes := map[string]*cobra.Command{"": root}
	for _, definition := range publishCommands {
		spec := definition
		path := ""
		parent := root
		for i, name := range spec.Path {
			if path != "" {
				path += " "
			}
			path += name
			node := nodes[path]
			if node == nil {
				node = &cobra.Command{Use: name, Short: "灵途 AI 发布：" + path}
				nodes[path] = node
				parent.AddCommand(node)
			}
			parent = node
			if i != len(spec.Path)-1 {
				continue
			}
			node.Use = name
			for _, arg := range spec.Positionals {
				node.Use += " <" + arg + ">"
			}
			node.Args = argsN(len(spec.Positionals))
			node.RunE = func(cmd *cobra.Command, args []string) error { return a.runPublishEngine(cmd, spec, args) }
			for _, flag := range spec.Flags {
				switch flag.Type {
				case "bool":
					node.Flags().Bool(flag.Name, false, flag.Description)
				case "int":
					n, _ := strconv.Atoi(flag.Default)
					node.Flags().Int(flag.Name, n, flag.Description)
				default:
					node.Flags().String(flag.Name, flag.Default, flag.Description)
				}
				if flag.Required {
					_ = node.MarkFlagRequired(flag.Name)
				}
			}
		}
	}
	root.AddCommand(a.publicAPICommand(), a.publishRequestCommand(), a.publishUploadCommand(false), a.publishUploadCommand(true))
	return root
}
func (a *App) runPublishEngine(cmd *cobra.Command, spec publishCommandSpec, positionals []string) error {
	if a.System != "" && a.System != "lingtuai" {
		return core.Invalid("此能力属于 lingtuai")
	}
	python, prefix, e := publishPython()
	if e != nil {
		return core.Fail("config", "发布排期工具需要 Python 3.9+")
	}
	stage, e := os.MkdirTemp("", "lingtu-publish-engine-")
	if e != nil {
		return core.Fail("config", "无法准备本地排期工具")
	}
	defer os.RemoveAll(stage)
	const base = "skills/lingtu-video-publish/scripts"
	e = fs.WalkDir(assets.Skills, base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		target := filepath.Join(stage, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		b, err := assets.Skills.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0600)
	})
	if e != nil {
		return core.Fail("internal", "发布排期工具未完整打包")
	}
	args := append(append([]string{}, prefix...), filepath.Join(stage, "engine.py"))
	args = append(args, spec.Engine...)
	args = append(args, positionals...)
	allowedFlags := map[string]bool{}
	for _, f := range spec.Flags {
		allowedFlags[f.Name] = true
	}
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if !allowedFlags[f.Name] {
			return
		}
		if f.Value.Type() == "bool" {
			if f.Value.String() == "true" {
				args = append(args, "--"+f.Name)
			}
		} else {
			args = append(args, "--"+f.Name, f.Value.String())
		}
	})
	current, e := os.Executable()
	if e != nil {
		return core.Fail("config", "无法定位当前 CLI")
	}
	child := exec.CommandContext(cmd.Context(), python, args...)
	child.Stdin = a.In
	stateDir, e := config.Dir()
	if e != nil {
		return e
	}
	cfg, e := config.Load()
	if e != nil {
		return e
	}
	origin := cfg.Environments[a.Environment]["lingtuai"].Origin
	scope := fmt.Sprintf("%x", sha256.Sum256([]byte(a.Environment+":"+origin)))
	child.Env = append(publishEngineEnvironment(os.Environ(), current, a.Environment, a.Timeout.String()),
		"LINGTU_PUBLISH_STATE_DIR="+filepath.Join(stateDir, "publish", scope))
	var out, stderr boundedPublishOutput
	child.Stdout = &out
	child.Stderr = &stderr
	e = child.Run()
	if cmd.Context().Err() != nil {
		return &core.Error{Type: "interrupted", Service: "lingtuai", Message: "本地发布操作已停止；请通过批次ID查询原任务", Hint: "使用 publish status --batch <批次ID> --refresh，不自动重发"}
	}
	if e != nil {
		var reply struct {
			Error *core.Error `json:"error"`
		}
		if json.Unmarshal(stderr.Bytes(), &reply) == nil && reply.Error != nil {
			reply.Error.Service = "lingtuai"
			return reply.Error
		}
		return &core.Error{Type: "outcome_unknown", Service: "lingtuai", Message: "本地发布工具未返回可确认结果，请通过原批次ID查询提交记录", Hint: "先查询原批次状态，不自动重新提交"}
	}
	decoder := json.NewDecoder(bytes.NewReader(out.Bytes()))
	decoder.UseNumber()
	var result any
	if decoder.Decode(&result) != nil {
		return core.Fail("invalid_response", "本地发布工具输出无效，请保留原提交记录")
	}
	if value, ok := result.(map[string]any); ok {
		if value["mode"] == "needs-edit" {
			return &core.Error{Type: "validation", Message: "发布方案需要修改；尚未提交", Task: result}
		}
		if rows, ok := value["rows"].([]any); ok {
			for _, item := range rows {
				if row, ok := item.(map[string]any); ok && row["status"] == "unknown" {
					return &core.Error{Type: "outcome_unknown", Message: "部分发布任务结果未知，请保留记录并核实，不能自动重发", Task: result}
				}
			}
		}
	}
	return a.result(result)
}
func publishEngineEnvironment(env []string, cli, environment, timeout string) []string {
	out := []string{}
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		if !strings.HasPrefix(key, "LINGTU_PUBLISH_") {
			out = append(out, item)
		}
	}
	return append(out, "LINGTU_PUBLISH_CLI="+cli, "LINGTU_PUBLISH_ENV="+environment, "LINGTU_PUBLISH_TIMEOUT="+timeout, "PYTHONIOENCODING=utf-8", "PYTHONDONTWRITEBYTECODE=1")
}

type boundedPublishOutput struct{ bytes.Buffer }

func (b *boundedPublishOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > core.MaxJSON {
		return 0, fmt.Errorf("publish output exceeds limit")
	}
	return b.Buffer.Write(p)
}
func (a *App) publishRequestCommand() *cobra.Command {
	var method, path string
	var confirm bool
	cmd := &cobra.Command{Use: "_request", Hidden: true, Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
		raw, e := readLimited(a.In, core.MaxJSON)
		if e != nil {
			return e
		}
		var params map[string]any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if d.Decode(&params) != nil || params == nil {
			return core.Invalid("发布参数必须为 JSON 对象")
		}
		if e = lingtuai.ValidatePublish(method, path, params); e != nil {
			return e
		}
		if method != "GET" && !confirm {
			return core.Invalid("发布写操作需要 --confirm")
		}
		c, _, e := a.connection("lingtuai", true)
		if e != nil {
			return e
		}
		out, e := lingtuai.New(c, a.Environment).Publish(cmd.Context(), method, path, params)
		if e != nil {
			return e
		}
		return a.result(out)
	}}
	cmd.Flags().StringVar(&method, "method", "GET", "固定接口方法")
	cmd.Flags().StringVar(&path, "path", "", "已登记的接口路径")
	cmd.Flags().BoolVar(&confirm, "confirm", false, "明确执行写操作")
	return cmd
}
func (a *App) publishUploadCommand(cover bool) *cobra.Command {
	name := "_upload"
	if cover {
		name = "_cover"
	}
	var file, account string
	var confirm bool
	cmd := &cobra.Command{Use: name, Hidden: true, Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
		if !confirm || file == "" {
			return core.Invalid("上传需要明确文件和 --confirm")
		}
		c, _, e := a.connection("lingtuai", true)
		if e != nil {
			return e
		}
		client := lingtuai.New(c, a.Environment)
		if cover {
			v, e := client.PublishCover(cmd.Context(), account, file)
			if e != nil {
				return e
			}
			return a.result(v)
		}
		v, e := client.Upload(cmd.Context(), file)
		if e != nil {
			return e
		}
		return a.result(v)
	}}
	cmd.Flags().StringVar(&file, "file", "", "本地素材路径")
	cmd.Flags().StringVar(&account, "account-id", "", "封面关联的 creatorId")
	cmd.Flags().BoolVar(&confirm, "confirm", false, "允许上传素材")
	return cmd
}
