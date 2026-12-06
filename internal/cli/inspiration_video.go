package cli

import (
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/spf13/cobra"
)

func (a *App) creationVideoCommands() *cobra.Command {
	root := &cobra.Command{Use: "videos", Short: "灵途创作视频；规格和价格以实时目录为准"}
	root.AddCommand(&cobra.Command{Use: "models", Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
		c, err := a.createClient(true)
		if err != nil {
			return err
		}
		out, err := c.VideoModels(cmd.Context())
		if err != nil {
			return err
		}
		return a.result(out)
	}})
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
