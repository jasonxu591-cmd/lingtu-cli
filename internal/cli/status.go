package cli

import (
	"fmt"
	"strings"
	"sync"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
	"github.com/spf13/cobra"
)

type accountStatus struct {
	System          string      `json:"system"`
	Name            string      `json:"name"`
	Origin          string      `json:"origin,omitempty"`
	Configured      bool        `json:"configured"`
	Verified        bool        `json:"verified"`
	Source          string      `json:"source,omitempty"`
	State           string      `json:"state"`
	Hint            string      `json:"hint,omitempty"`
	SpendAuthorized *bool       `json:"spend_authorized,omitempty"`
	Error           *core.Error `json:"error,omitempty"`
}

func (a *App) statusCommand() *cobra.Command {
	var verify bool
	cmd := &cobra.Command{Use: "status", Args: argsN(0), Short: "查看各产品凭证与当前地址；--verify 请求只读身份接口", RunE: func(cmd *cobra.Command, args []string) error {
		if a.System != "" && a.System != "create" && a.System != "lingtuai" && a.System != "audio" && a.System != "link2" {
			return core.Invalid("请选择 --system create、lingtuai、audio 或 link2")
		}
		conf, err := config.Load()
		if err != nil {
			return err
		}
		selected := a.System
		allProducts := [][2]string{{"create", "灵途创作"}, {"lingtuai", "灵途 AI"}, {"audio", "声音大师"}, {"link2", "灵途 AI 导航"}}
		products := make([][2]string, 0, len(allProducts))
		for _, product := range allProducts {
			if selected != "" && selected != product[0] {
				continue
			}
			products = append(products, product)
		}
		rows := make([]accountStatus, len(products))
		var wg sync.WaitGroup
		for i, product := range products {
			wg.Add(1)
			go func(index int, item [2]string) {
				defer wg.Done()
				row := accountStatus{System: item[0], Name: item[1], State: "unconfigured"}
				target, e := config.Resolve(conf, a.Environment, row.System)
				if e == nil {
					row.Origin = target.Origin
					var key string
					key, row.Source, e = credentials.Get(a.Environment, row.System, target.Origin)
					row.Configured = key != ""
					if row.Configured {
						row.State = "configured"
					}
					if e == nil && verify && row.Configured {
						view := *a
						view.System = row.System
						var verified map[string]any
						verified, e = view.verifyIdentity(cmd.Context())
						if flag, ok := verified["spend_authorized"].(bool); ok {
							row.SpendAuthorized = &flag
						}
						if e == nil {
							row.Verified = true
							row.State = "verified"
						}
					}
				}
				if e != nil {
					row.Error = core.Classify(e)
					row.State = "error"
				}
				if !row.Configured && e == nil {
					row.Hint = "lingtu login --system " + row.System
					if a.Environment != "production" {
						row.Hint += " --env " + a.Environment
					}
				}
				if a.Environment == "production" && row.System == "create" && (row.Origin == "https://idea.link2.cn" || row.Origin == "https://idea.ailingtu.cn") {
					row.Hint = "当前显式配置使用旧地址；确认迁移后执行 lingtu config set --system create --origin https://create.ailingtu.cn，再运行 lingtu login --system create；旧凭证不会自动迁移。"
				}
				rows[index] = row
			}(i, product)
		}
		wg.Wait()
		ready := true
		var lines strings.Builder
		for _, row := range rows {
			if row.Error != nil || !row.Configured {
				ready = false
			}
			label := map[string]string{"unconfigured": "未登录", "configured": "已配置，未验证", "verified": "已验证", "error": "检查失败"}[row.State]
			fmt.Fprintf(&lines, "%s：%s\n", row.Name, label)
			if row.SpendAuthorized != nil {
				if *row.SpendAuthorized {
					fmt.Fprintln(&lines, "  算力扣费：已授权")
				} else {
					fmt.Fprintf(&lines, "  算力扣费：未授权，请前往%s网页完成授权\n", row.Name)
				}
			}
			if row.Origin != "" {
				fmt.Fprintf(&lines, "  地址：%s\n", row.Origin)
			}
			if row.Error != nil {
				fmt.Fprintf(&lines, "  %s：%s\n", row.Error.Type, row.Error.Message)
			}
			if row.Hint != "" {
				fmt.Fprintf(&lines, "  %s\n", row.Hint)
			}
		}
		text := lines.String()
		a.TextResult = &text
		return a.result(map[string]any{"environment": a.Environment, "ready": ready, "products": rows})
	}}
	cmd.Flags().BoolVar(&verify, "verify", false, "请求各产品只读身份接口，不提交生成；失败记录在产品状态中")
	return cmd
}
