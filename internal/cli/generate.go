package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/download"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
	"github.com/spf13/cobra"
)

func (a *App) generator(cap Capability) (tasks.Generator, error) {
	c, s, err := a.connection(cap.System, true)
	if err != nil {
		return nil, err
	}
	if s.Organization != "" && !cap.SupportsOrganization {
		return nil, core.Fail("unsupported", "此适配器尚未声明组织上下文支持")
	}
	return cap.New(c, a.Environment, s.Organization), nil
}
func (a *App) reference(cap Capability, token string) (tasks.Reference, error) {
	r, err := tasks.Decode(token)
	if err != nil {
		return r, err
	}
	if r.Environment != a.Environment || r.System != cap.System || r.Capability != cap.Name {
		return r, core.Invalid("任务引用与当前环境、系统或能力不匹配")
	}
	c, err := config.Load()
	if err != nil {
		return r, err
	}
	s, err := config.Resolve(c, a.Environment, cap.System)
	if err != nil {
		return r, err
	}
	if r.Origin != s.Origin {
		return r, core.Invalid("系统地址已变更；请恢复原环境配置后查询原任务")
	}
	return r, nil
}
func (a *App) generatorCommand(cap Capability) *cobra.Command {
	root := &cobra.Command{Use: cap.Name, Short: cap.Description}
	var prompt, promptFile, model, params, requestID string
	var images, videos, audio []string
	var size, ratio string
	var seconds int
	var count int
	var wait, dryRun bool
	var timeout time.Duration
	submit := &cobra.Command{Use: "generate", Args: argsN(0), Short: "提交生成；默认立即返回任务引用，不自动重试", RunE: func(cmd *cobra.Command, args []string) error {
		if (prompt == "") == (promptFile == "") {
			return core.Invalid("--prompt 和 --prompt-file 必须且只能提供一个")
		}
		if a.System != "" && a.System != cap.System {
			return core.Invalid("此能力属于 %s", cap.System)
		}
		if cap.System == "lingtuai" && model == "" {
			var e error
			model, e = lingtuai.DefaultModel(a.Environment, strings.TrimPrefix(cap.Name, "content-"))
			if e != nil {
				return e
			}
		}
		if model == "" || count < 1 || count > 100 {
			return core.Invalid("必须提供 --model，count 必须为 1–100")
		}
		if timeout <= 0 {
			return core.Invalid("timeout 必须大于 0")
		}
		if promptFile != "" {
			b, err := readFile(promptFile, 1<<20)
			if err != nil {
				return err
			}
			prompt = string(b)
		}
		if strings.TrimSpace(prompt) == "" || len(prompt) > 1<<20 || !utf8.ValidString(prompt) {
			return core.Invalid("提示词为空或超过 1 MiB")
		}
		options := map[string]any{}
		if params != "" {
			if json.Unmarshal([]byte(params), &options) != nil || options == nil {
				return core.Invalid("params 必须为 JSON 对象")
			}
		}
		if _, ok := options["prompt"]; ok {
			return core.Invalid("params 不能覆盖 prompt")
		}
		if _, ok := options["model"]; ok {
			return core.Invalid("params 不能覆盖 model")
		}
		if cap.System == "lingtuai" {
			fields := map[string]any{}
			if len(images) > 0 {
				fields["reference_images"] = images
			}
			if len(videos) > 0 {
				fields["reference_videos"] = videos
			}
			if len(audio) > 0 {
				fields["reference_audio"] = audio
			}
			if cmd.Flags().Changed("size") {
				fields["size"] = size
			}
			if cmd.Flags().Changed("aspect-ratio") {
				fields["aspectRatio"] = ratio
			}
			if cmd.Flags().Changed("seconds") {
				fields["seconds"] = seconds
			}
			for k, v := range fields {
				if _, ok := options[k]; ok {
					return core.Invalid("参数重复：%s", k)
				}
				options[k] = v
			}
			g := tasks.Generation{Prompt: prompt, Model: model, Params: options, Count: count}
			lingtuai.Defaults(cap.Name, &g)
			if requestID != "" {
				return core.Invalid("灵途 AI 尚未确认幂等协议，不支持 --request-id")
			}
			if err := lingtuai.Validate(cap.Name, g); err != nil {
				return err
			}
		}
		if dryRun {
			return a.result(map[string]any{"dry_run": true, "operation": "submit_generation", "system": cap.System, "capability": cap.Name, "environment": a.Environment, "model": model, "count": count, "params": options, "note": "仅为逻辑操作预览，不读取凭证、不调用接口、不预估费用"})
		}
		gen, err := a.generator(cap)
		if err != nil {
			return err
		}
		task, err := gen.Submit(cmd.Context(), cap.Name, tasks.Generation{Prompt: prompt, Model: model, Params: options, Count: count, RequestID: requestID})
		if err != nil {
			return err
		}
		ref, err := a.reference(cap, task.Ref)
		if err != nil {
			return &core.Error{Type: "outcome_unknown", Message: "生成已提交，但适配器返回无效任务引用", Task: task}
		}
		if err = tasks.Save(ref); err != nil {
			fmt.Fprintln(a.Err, "任务已提交，本地索引保存失败；请保留返回的 ref")
		}
		if wait {
			task, err = tasks.Wait(cmd.Context(), ref, timeout, 3*time.Second, gen.Get, a.progress)
			if err != nil {
				return err
			}
		}
		return a.result(task)
	}}
	if cap.System == "lingtuai" {
		submit.Flags().StringArrayVar(&images, "reference-image", nil, "本地参考图片或 HTTPS URL，可重复")
		if cap.Name == "content-video" {
			submit.Flags().StringArrayVar(&videos, "reference-video", nil, "本地参考视频或文件 ID，可重复")
			submit.Flags().StringArrayVar(&audio, "reference-audio", nil, "本地参考音频或文件 ID，可重复")
			submit.Flags().StringVar(&size, "size", "480x854", "视频尺寸")
			submit.Flags().IntVar(&seconds, "seconds", 0, "视频时长，默认按模型选择")
		} else {
			submit.Flags().StringVar(&ratio, "aspect-ratio", "9:16", "图片比例")
		}
	}
	submit.Flags().StringVar(&prompt, "prompt", "", "提示词")
	submit.Flags().StringVar(&promptFile, "prompt-file", "", "UTF-8 提示词文件")
	submit.Flags().StringVar(&model, "model", "", "明确选择模型，不自动替换模型或供应商")
	submit.Flags().StringVar(&params, "params", "", "能力特有的 JSON 参数")
	submit.Flags().StringVar(&requestID, "request-id", "", "系统支持时使用的请求标识；不自动承诺幂等")
	submit.Flags().IntVar(&count, "count", 1, "生成数量，实际限制由适配器和系统检查")
	submit.Flags().BoolVar(&wait, "wait", false, "提交后等待完成")
	submit.Flags().BoolVar(&dryRun, "dry-run", false, "预览逻辑操作，不提交、不读取凭证")
	submit.Flags().DurationVar(&timeout, "timeout", 10*time.Minute, "本地等待超时（如 600s、10m）")
	taskRoot := &cobra.Command{Use: "tasks", Short: "查询、等待与下载；服务端是任务状态来源"}
	taskRoot.AddCommand(a.taskListCommand(cap.Name))
	if cap.System == "lingtuai" {
		var scheduleID, taskID string
		var expected int
		imp := &cobra.Command{Use: "import", Args: argsN(0), Short: "将已有 schedule/task ID 保存为可恢复的本地任务引用，不提交生成", RunE: func(cmd *cobra.Command, args []string) error {
			if (scheduleID == "") == (taskID == "") || expected < 1 || expected > 100 {
				return core.Invalid("必须且只能提供 schedule-id 或 task-id；count 为 1–100")
			}
			if a.System != "" && a.System != cap.System {
				return core.Invalid("此能力属于 lingtuai")
			}
			conf, e := config.Load()
			if e != nil {
				return e
			}
			system, e := config.Resolve(conf, a.Environment, cap.System)
			if e != nil {
				return e
			}
			ref := tasks.Reference{Environment: a.Environment, System: cap.System, Capability: cap.Name, Origin: system.Origin, ID: scheduleID, Count: expected}
			if taskID != "" {
				if expected != 1 {
					return core.Invalid("导入单任务时 count 必须为 1")
				}
				ref.ID = taskID
				ref.Query = "task"
			}
			if _, e = tasks.Decode(ref.Encode()); e != nil {
				return e
			}
			if e = tasks.Save(ref); e != nil {
				return e
			}
			return a.result(map[string]any{"ref": ref.Encode(), "submitted": false, "verified": false})
		}}
		imp.Flags().StringVar(&scheduleID, "schedule-id", "", "已有生成批次 ID")
		imp.Flags().StringVar(&taskID, "task-id", "", "已有单任务 ID")
		imp.Flags().IntVar(&expected, "count", 1, "原批次预期生成数量")
		taskRoot.AddCommand(imp)
	}
	for _, op := range []string{"get", "wait", "download"} {
		operation := op
		var limit time.Duration
		var output string
		var index int
		command := &cobra.Command{Use: op + " <ref>", Args: argsN(1), Short: map[string]string{"get": "查询一次任务状态", "wait": "等待任务；中断不取消服务端任务", "download": "重新查询结果链接后下载指定文件"}[op], RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := a.reference(cap, args[0])
			if err != nil {
				return err
			}
			gen, err := a.generator(cap)
			if err != nil {
				return err
			}
			var task tasks.Task
			if operation == "wait" {
				if limit <= 0 {
					return core.Invalid("timeout 必须大于 0")
				}
				task, err = tasks.Wait(cmd.Context(), ref, limit, 3*time.Second, gen.Get, a.progress)
			} else {
				task, err = gen.Get(cmd.Context(), ref)
			}
			if err != nil {
				return err
			}
			if operation != "download" {
				return a.result(task)
			}
			if output == "" {
				return core.Invalid("下载必须提供 --output 文件路径")
			}
			if task.Status != "succeeded" {
				return &core.Error{Type: "task_not_ready", Message: "生成尚未成功完成", Task: task}
			}
			if index < 0 || index >= len(task.Artifacts) {
				return core.Invalid("结果文件索引无效或服务尚未返回结果文件")
			}
			result, err := download.Save(cmd.Context(), download.Client(), task.Artifacts[index].URL, output)
			if err != nil {
				e := core.Classify(err)
				e.Task = task
				return e
			}
			return a.result(result)
		}}
		if op == "wait" {
			command.Flags().DurationVar(&limit, "timeout", 10*time.Minute, "本地等待超时")
		}
		if op == "download" {
			command.Flags().StringVar(&output, "output", "", "目标文件路径（默认不覆盖）")
			command.Flags().IntVar(&index, "index", 0, "结果文件索引，从 0 开始")
		}
		taskRoot.AddCommand(command)
	}
	root.AddCommand(submit, taskRoot)
	return root
}
func (a *App) progress(task tasks.Task) {
	if !a.JSON {
		fmt.Fprintf(a.Err, "%s %s: %s\n", task.System, task.ID, task.Status)
	}
}
