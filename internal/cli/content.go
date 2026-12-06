package cli

import (
	"strconv"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
	"github.com/spf13/cobra"
)

func contentCapability() Capability {
	return Capability{Name: "content-create", System: "lingtuai", Description: "灵途 AI 商品图片、带货视频生成与参考视频理解", Operations: []string{"material fetch", "material download", "image generate", "video generate", "image tasks import", "video tasks import", "image tasks get", "image tasks wait", "image tasks download", "video tasks get", "video tasks wait", "video tasks download", "files upload", "understand", "models list", "models get", "models set", "models reset"}, Command: func(a *App) *cobra.Command { return a.contentCommand() }, New: func(c *core.Client, env, org string) tasks.Generator { return lingtuai.New(c, env) }}
}
func (a *App) contentCommand() *cobra.Command {
	root := &cobra.Command{Use: "content", Short: "灵途 AI 商品图片与带货视频创作"}
	for _, kind := range []string{"image", "video"} {
		cap := contentCapability()
		cap.Name = "content-" + kind
		cmd := a.generatorCommand(cap)
		cmd.Use = kind
		root.AddCommand(cmd)
	}
	var file string
	upload := &cobra.Command{Use: "upload", Args: argsN(0), Short: "上传参考文件；对象存储不携带业务 Key", RunE: func(cmd *cobra.Command, args []string) error {
		if file == "" {
			return core.Invalid("必须提供 --file")
		}
		c, _, e := a.connection("lingtuai", true)
		if e != nil {
			return e
		}
		v, e := lingtuai.New(c, a.Environment).Upload(cmd.Context(), file)
		if e != nil {
			return e
		}
		return a.result(v)
	}}
	upload.Flags().StringVar(&file, "file", "", "本地图片、视频或音频路径")
	files := &cobra.Command{Use: "files"}
	files.AddCommand(upload)
	root.AddCommand(files, a.materialCommand())
	var source, id, business, local string
	understand := &cobra.Command{Use: "understand", Args: argsN(0), Short: "分析参考视频并返回复刻提示词（单次流式请求）", RunE: func(cmd *cobra.Command, args []string) error {
		count := 0
		for _, v := range []string{source, id, local} {
			if v != "" {
				count++
			}
		}
		if count != 1 {
			return core.Invalid("--url、--file-id、--file 必须且只能提供一个")
		}
		if business != "FILE" && business != "MATERIAL" {
			return core.Invalid("business-type 必须为 FILE 或 MATERIAL")
		}
		c, _, e := a.connection("lingtuai", true)
		if e != nil {
			return e
		}
		client := lingtuai.New(c, a.Environment)
		if local != "" {
			f, e := client.Upload(cmd.Context(), local)
			if e != nil {
				return e
			}
			id = strconv.FormatInt(f.ID, 10)
			business = "FILE"
		}
		v, e := client.Understand(cmd.Context(), source, id, business)
		if e != nil {
			return e
		}
		return a.result(v)
	}}
	understand.Flags().StringVar(&source, "url", "", "公开视频 HTTPS URL")
	understand.Flags().StringVar(&id, "file-id", "", "已上传文件或素材 ID")
	understand.Flags().StringVar(&local, "file", "", "本地参考视频")
	understand.Flags().StringVar(&business, "business-type", "FILE", "FILE 或 MATERIAL")
	root.AddCommand(understand)
	models := &cobra.Command{Use: "models", Short: "本地模型目录与偏好，不调用业务 API"}
	models.AddCommand(&cobra.Command{Use: "list", Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
		if a.System != "" && a.System != "lingtuai" {
			return core.Invalid("此能力属于 lingtuai")
		}
		return a.result(map[string]any{"image": lingtuai.ImageModels, "video": lingtuai.VideoModels, "network_verified": false})
	}})
	for _, op := range []string{"get", "set", "reset"} {
		operation := op
		var kind, model string
		cmd := &cobra.Command{Use: op, Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
			if a.System != "" && a.System != "lingtuai" {
				return core.Invalid("此能力属于 lingtuai")
			}
			if operation == "set" && model == "" {
				return core.Invalid("必须提供 --model")
			}
			if operation != "get" {
				if e := lingtuai.SaveModel(a.Environment, kind, model); e != nil {
					return e
				}
			}
			value, e := lingtuai.DefaultModel(a.Environment, kind)
			if e != nil {
				return e
			}
			return a.result(map[string]string{"kind": kind, "model": value, "environment": a.Environment})
		}}
		cmd.Flags().StringVar(&kind, "kind", "video", "image 或 video")
		if op == "set" {
			cmd.Flags().StringVar(&model, "model", "", "保存默认模型")
		}
		models.AddCommand(cmd)
	}
	root.AddCommand(models)
	return root
}
