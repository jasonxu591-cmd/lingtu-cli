package cli

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
	"github.com/spf13/cobra"
)

// Capability binds a user-facing capability to a backend. Multiple capabilities
// may share the same factory. Production adapters register only confirmed APIs.
type Capability struct {
	Name, System, Description string
	Operations                []string
	Command                   func(*App) *cobra.Command
	SupportsOrganization      bool
	New                       func(client *core.Client, environment, organization string) tasks.Generator
}
type App struct {
	In                           io.Reader
	Out, Err                     io.Writer
	Version, Environment, System string
	CreateOrganization           string
	JSON                         bool
	Timeout                      time.Duration
	Result                       any
	HasResult                    bool
	TextResult                   *string
	Capabilities                 []Capability
}

func New(in io.Reader, out, errOut io.Writer, version string) *App {
	return &App{In: in, Out: out, Err: errOut, Version: version, Environment: "production", Timeout: 30 * time.Second, Capabilities: []Capability{{Name: "inspiration", System: "create", Description: "灵途内容灵感发现、产品档案、链接入库与图片复刻", Operations: []string{"workspace list", "workspace use", "workspace current", "hall", "hall product", "hall submit", "hall receipt", "filters", "search", "cases get", "remakes list", "remakes get", "extract submit", "extract prepare", "images models", "images batches prepare", "images batches submit", "images batches get", "images batches continue", "images batches recover", "images upload", "images submit", "images prepare", "products list", "products get", "products create", "products images upload", "products images reference-url", "tasks submit", "tasks get", "tasks wait", "tasks download"}, Command: func(a *App) *cobra.Command { return a.inspirationCommand() }}}}
}
func Run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer, version string) int {
	return New(in, out, errOut, version).Run(ctx, args)
}
func (a *App) Run(ctx context.Context, args []string) int {
	root := a.Root()
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err != nil {
		// Cobra can reject an unknown command before parsing persistent flags.
		for _, arg := range args {
			if arg == "--" {
				break
			}
			if arg == "--json" || arg == "--json=true" {
				a.JSON = true
			}
			if arg == "--json=false" {
				a.JSON = false
			}
		}
		var typed *core.Error
		if !errors.As(err, &typed) {
			err = core.Fail("validation", "命令或参数无效，请查看 --help")
		}
		e := core.Classify(err)
		if a.JSON {
			_ = json.NewEncoder(a.Err).Encode(map[string]any{"ok": false, "error": e})
		} else {
			fmt.Fprintf(a.Err, "%s: %s\n", e.Type, e.Message)
			if e.WindowsErrorCode != 0 {
				fmt.Fprintf(a.Err, "%s（Windows 错误码：%d）\n", e.Code, e.WindowsErrorCode)
			} else if e.Code != "" {
				fmt.Fprintln(a.Err, "错误码:", e.Code)
			}
			if e.HTTPStatus != 0 {
				fmt.Fprintln(a.Err, "HTTP 状态:", e.HTTPStatus)
			}
			if e.UpstreamCode != nil {
				fmt.Fprintln(a.Err, "服务错误码:", e.UpstreamCode)
			}
			if e.RequestID != "" {
				fmt.Fprintln(a.Err, "请求 ID:", e.RequestID)
			}
			if e.Stage != "" && e.ElapsedMS == nil {
				fmt.Fprintln(a.Err, "阶段:", e.Stage)
			}
			if e.ElapsedMS != nil {
				fmt.Fprintf(a.Err, "阶段: %s（%d ms）\n", e.Stage, *e.ElapsedMS)
			}
			if e.FileID != 0 {
				fmt.Fprintln(a.Err, "文件 ID:", e.FileID)
			}
			if e.Hint != "" {
				fmt.Fprintln(a.Err, e.Hint)
			}
			if e.Action != nil {
				fmt.Fprintln(a.Err, e.Action.Label)
				if e.Action.URL != "" {
					fmt.Fprintln(a.Err, e.Action.URL)
				}
			}
			if e.OperationID != "" {
				fmt.Fprintln(a.Err, "操作标识:", e.OperationID)
			}
			if e.Task != nil {
				b, _ := json.Marshal(e.Task)
				fmt.Fprintln(a.Err, string(b))
			}
		}
		return core.ExitCode(err)
	}
	if a.HasResult {
		if a.JSON {
			_ = json.NewEncoder(a.Out).Encode(map[string]any{"ok": true, "data": a.Result})
		} else if a.TextResult != nil {
			fmt.Fprint(a.Out, *a.TextResult)
		} else {
			b, _ := json.MarshalIndent(a.Result, "", "  ")
			fmt.Fprintln(a.Out, string(b))
		}
	}
	return 0
}
func (a *App) result(v any) error { a.Result = v; a.HasResult = true; return nil }
func (a *App) Root() *cobra.Command {
	root := &cobra.Command{Use: "lingtu", Short: "灵途 CLI", SilenceUsage: true, SilenceErrors: true, Version: a.Version, Args: argsN(0), RunE: a.mainMenu}
	root.SetIn(a.In)
	root.SetOut(a.Out)
	root.SetErr(a.Err)
	root.PersistentFlags().BoolVar(&a.JSON, "json", false, "输出稳定的 JSON；错误写入 stderr")
	root.PersistentFlags().StringVar(&a.Environment, "env", a.Environment, "环境名（production / development / testing）")
	root.PersistentFlags().StringVar(&a.System, "system", "", "明确选择后端系统")
	root.PersistentFlags().DurationVar(&a.Timeout, "request-timeout", a.Timeout, "单次 API 请求超时")
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if a.System == "audio" && cmd.CommandPath() != "lingtu auth logout" {
			return core.Invalid("配音已并入灵途创作，请使用 lingtu login --system create。清理旧凭据请执行 lingtu auth logout --system audio")
		}
		if a.System == "idea" {
			return core.Invalid("旧系统标识 idea 已移除，请使用 create")
		}
		if !config.Name.MatchString(a.Environment) {
			return core.Invalid("环境名无效")
		}
		if a.Timeout <= 0 || a.Timeout > 5*time.Minute {
			return core.Invalid("请求超时必须大于 0 且不超过 5m")
		}
		return nil
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return core.Invalid("参数错误：%s", err.Error()) })
	root.SetVersionTemplate("lingtu {{.Version}}\n")
	hasContent := false
	for _, cap := range a.Capabilities {
		if cap.Name == "content-create" {
			hasContent = true
		}
	}
	if !hasContent {
		a.Capabilities = append(a.Capabilities, contentCapability())
	}
	hasPublish := false
	for _, cap := range a.Capabilities {
		if cap.Name == "video-publish" {
			hasPublish = true
		}
	}
	if !hasPublish {
		a.Capabilities = append(a.Capabilities, publishCapability())
	}
	hasAudio := false
	for _, cap := range a.Capabilities {
		if cap.Name == "audio" {
			hasAudio = true
		}
	}
	if !hasAudio {
		a.Capabilities = append(a.Capabilities, audioCapability())
	}
	hasLink2 := false
	for _, cap := range a.Capabilities {
		if cap.Name == "navigation-media" {
			hasLink2 = true
		}
	}
	if !hasLink2 {
		a.Capabilities = append(a.Capabilities, Capability{
			Name: "navigation-media", System: "link2", Description: "灵途 AI 导航公开作品与余额",
			Operations: []string{"content material tiktok-posts", "content material fetch", "content material download", "balance"},
		})
	}
	root.AddCommand(a.balanceCommand(), a.workspaceCommand(), a.configCommand(), a.authCommand(), a.loginWizardCommand(), a.statusCommand(), a.doctorCommand(), a.capabilitiesCommand(), a.schemaCommand(root), a.skillsCommand(), a.installCommand(), a.updateCommand(), a.uninstallCommand())
	root.AddCommand(&cobra.Command{Use: "version", Args: argsN(0), Short: "显示版本（支持 --json）", RunE: func(cmd *cobra.Command, args []string) error {
		return a.result(map[string]string{"version": a.Version})
	}})
	taskCommands := &cobra.Command{Use: "tasks", Short: "管理本机任务引用，不查询或取消服务端任务"}
	taskCommands.AddCommand(a.taskListCommand(""))
	root.AddCommand(taskCommands)
	for _, cap := range a.Capabilities {
		if cap.Command != nil {
			root.AddCommand(cap.Command(a))
		} else if cap.New != nil {
			root.AddCommand(a.generatorCommand(cap))
		}
	}
	return root
}
func (a *App) connection(system string, needKey bool) (*core.Client, config.System, error) {
	client, target, _, err := a.connectionWithSource(system, needKey)
	return client, target, err
}
func (a *App) connectionWithSource(system string, needKey bool) (*core.Client, config.System, string, error) {
	if a.System != "" && a.System != system {
		return nil, config.System{}, "", core.Invalid("此能力属于 %s，不能使用系统 %s", system, a.System)
	}
	conf, err := config.Load()
	if err != nil {
		return nil, config.System{}, "", err
	}
	s, err := config.Resolve(conf, a.Environment, system)
	if err != nil {
		return nil, s, "", err
	}
	key, source := "", "none"
	if needKey {
		key, source, err = credentials.Get(a.Environment, system, s.Origin)
		if err != nil {
			return nil, s, source, err
		}
	}
	if needKey && key == "" {
		return nil, s, source, a.missingCredential(system)
	}
	if key != "" && system != "lingtuai" && !strings.HasPrefix(key, "ltak_") {
		return nil, s, source, core.Invalid("当前产品仅接受账号中心 ltak_ 用户 API Key")
	}
	header := "Authorization"
	if system == "lingtuai" {
		header = "x-api-key"
	}
	c := core.NewClient(s.Origin, key, header, system, a.Version)
	c.HTTP.Timeout = a.Timeout
	return c, s, source, nil
}
func uuid() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func argsN(n int) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != n {
			return core.Invalid("需要 %d 个位置参数", n)
		}
		return nil
	}
}
func readLimited(r io.Reader, max int64) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(r, max+1))
	if e != nil || int64(len(b)) > max {
		return nil, core.Invalid("输入读取失败或超过大小限制")
	}
	return b, nil
}
func readFile(path string, max int64) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, core.Invalid("无法读取输入文件")
	}
	defer f.Close()
	return readLimited(f, max)
}
