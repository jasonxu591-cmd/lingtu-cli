package cli

import (
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/download"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/link2"
	"github.com/spf13/cobra"
)

func (a *App) materialCommand() *cobra.Command {
	root := &cobra.Command{Use: "material", Short: "公开作品提取与无凭据下载"}
	var source, media, output, platform, requestID string
	fetch := &cobra.Command{Use: "fetch", Args: argsN(0), Short: "单次提取作品及元数据；可能收费，不自动重试", RunE: func(cmd *cobra.Command, args []string) error {
		if source == "" {
			return core.Invalid("必须提供 --url")
		}
		if a.System == "link2" {
			c, _, err := a.connection("link2", true)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("request-timeout") {
				c.HTTP.Timeout = 120 * time.Second
			}
			id := requestID
			if id == "" {
				id = uuid()
				if id == "" {
					return core.Fail("internal", "无法生成素材请求标识")
				}
			}
			v, err := (link2.Client{API: c}).FetchMaterial(cmd.Context(), platform, source, id)
			if err != nil {
				return err
			}
			return a.result(v)
		}
		if cmd.Flags().Changed("platform") || cmd.Flags().Changed("request-id") {
			return core.Invalid("--platform 和 --request-id 仅用于 --system link2")
		}
		c, _, err := a.connection("lingtuai", true)
		if err != nil {
			return err
		}
		v, err := lingtuai.New(c, a.Environment).FetchPhotos(cmd.Context(), source)
		if err != nil {
			return err
		}
		return a.result(v)
	}}
	fetch.Flags().StringVar(&source, "url", "", "公开作品链接；link2 也接受分享文本")
	fetch.Flags().StringVar(&platform, "platform", "", "link2 作品平台：tiktok、douyin、wechat_channels、instagram、xiaohongshu")
	fetch.Flags().StringVar(&requestID, "request-id", "", "link2 原请求 UUID；新操作省略时自动生成")
	save := &cobra.Command{Use: "download", Args: argsN(0), Short: "下载提取结果中的媒体，不附带业务凭据，不覆盖", RunE: func(cmd *cobra.Command, args []string) error {
		if media == "" || output == "" {
			return core.Invalid("需要 --url 和 --output")
		}
		v, err := download.Save(cmd.Context(), download.Client(), media, output)
		if err != nil {
			return err
		}
		return a.result(v)
	}}
	save.Flags().StringVar(&media, "url", "", "提取结果的媒体 URL")
	save.Flags().StringVar(&output, "output", "", "目标文件绝对路径")
	root.AddCommand(fetch, save, a.tiktokPostsCommand())
	return root
}
