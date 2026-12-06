package cli

import (
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/link2"
	"github.com/spf13/cobra"
)

func (a *App) tiktokPostsCommand() *cobra.Command {
	var profile, cursor, requestID string
	var count int
	cmd := &cobra.Command{Use: "tiktok-posts", Args: argsN(0), Short: "查询一页 TikTok 主页公开作品，可用游标续页；可能收费", RunE: func(cmd *cobra.Command, args []string) error {
		if a.System != "" && a.System != "link2" {
			return core.Invalid("主页作品查询仅支持 --system link2")
		}
		if profile == "" {
			return core.Invalid("必须提供 --input")
		}
		client, _, err := a.connection("link2", true)
		if err != nil {
			return err
		}
		if !cmd.Flags().Changed("request-timeout") {
			client.HTTP.Timeout = 120 * time.Second
		}
		id := requestID
		if id == "" {
			id = uuid()
			if id == "" {
				return core.Fail("internal", "无法生成主页作品查询标识")
			}
		}
		page, err := (link2.Client{API: client}).FetchTikTokPosts(cmd.Context(), profile, cursor, count, id)
		if err != nil {
			return err
		}
		return a.result(page)
	}}
	cmd.Flags().StringVar(&profile, "input", "", "TikTok 账号主页链接、@用户名或裸用户名")
	cmd.Flags().StringVar(&cursor, "cursor", "0", "上一页 nextCursor，首次查询省略")
	cmd.Flags().IntVar(&count, "count", 20, "每页请求数量，1 至 20")
	cmd.Flags().StringVar(&requestID, "request-id", "", "原页请求 UUID；查询新页时省略则自动生成")
	return cmd
}
