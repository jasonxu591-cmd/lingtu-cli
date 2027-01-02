package cli

import (
	"encoding/json"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"github.com/spf13/cobra"
)

func (a *App) creationVideoCommands() *cobra.Command {
	root := &cobra.Command{Use: "videos", Short: "灵途创作视频；规格和价格以实时目录为准"}
	root.AddCommand(a.creationModelsCommand("video"), a.videoRoutingCommands())
	var kind string
	upload := &cobra.Command{Use: "upload <file>", Args: argsN(1), Short: "上传视频或音频参考；图片使用 images upload", RunE: func(cmd *cobra.Command, args []string) error {
		limit := int64(100 << 20)
		if kind == "audio" {
			limit = 15 << 20
		} else if kind != "video" {
			return core.Invalid("kind 须为 video 或 audio")
		}
		data, err := readFile(args[0], limit)
		if err != nil {
			return err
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
		out, err := c.UploadVideoMedia(cmd.Context(), kind, args[0], data)
		if err != nil {
			return err
		}
		return a.result(out)
	}}
	upload.Flags().StringVar(&kind, "kind", "video", "video 或 audio；上限分别为100MB、15MB")
	root.AddCommand(upload, a.creationPrepareCommand("video", false), a.creationPrepareCommand("video", true))
	return root
}

func (a *App) videoRoutingCommands() *cobra.Command {
	root := &cobra.Command{Use: "routing", Short: "Auto 智能选模与档内指定模型，查询规格或预估算力"}
	var tiers []string
	catalog := func(cmd *cobra.Command, args []string) error {
		tier := ""
		if cmd.Name() == "options" {
			if len(tiers) != 1 || tiers[0] == "" {
				return core.Invalid("请指定一次 --tier")
			}
			tier = tiers[0]
		}
		c, err := a.createClient(true)
		if err != nil {
			return err
		}
		out, err := c.VideoRouting(cmd.Context(), tier)
		if err != nil {
			return err
		}
		return a.result(out)
	}
	options := &cobra.Command{Use: "options", Short: "按档位查询模式、分辨率、比例、时长和声音组合", Args: argsN(0), RunE: catalog}
	options.Flags().StringArrayVar(&tiers, "tier", nil, "cost（经济档）、balanced（标准档）、performance（旗舰档）")
	var file string
	preview := &cobra.Command{Use: "preview", Short: "预估模型和会员算力，不锁价、不创建任务", Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
		if file == "" {
			return core.Invalid("请提供 --request-file")
		}
		b, err := readFile(file, 60000)
		if err != nil {
			return err
		}
		var input map[string]any
		if json.Unmarshal(b, &input) != nil || input["routingTier"] == nil {
			return core.Invalid("须提供含 routingTier 的视频 input JSON")
		}
		if err = create.ValidateVideoInput(input); err != nil {
			return err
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
		quote, err := c.PreviewRouting(cmd.Context(), uuid(), input)
		if err != nil {
			return err
		}
		return a.result(quote)
	}}
	preview.Flags().StringVar(&file, "request-file", "", "视频 input JSON，Auto 使用 smart-<routingTier>，仅默认声音时传 audio=true 和 useModelAudio=true")
	root.AddCommand(&cobra.Command{Use: "models", Short: "列出选模目录、可用状态和档位", Args: argsN(0), RunE: catalog}, options, preview)
	return root
}
