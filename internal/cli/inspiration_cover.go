package cli

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/spf13/cobra"
)

const coverProductionOrigin = "https://create.ailingtu.cn"

var coverIDPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-5[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)

func (a *App) coverPushCommand() *cobra.Command {
	command := &cobra.Command{
		Use: "push-cover <操作>", Args: argsN(1),
		Short: "读取标准输入 JSON，用灵途代做 API Key 推送封面、范式或查询同步状态",
	}
	command.AddCommand(a.coverDeleteCommand())
	var origin string
	command.Flags().StringVar(&origin, "origin", "", "图片开发预期的灵途代做服务地址")
	command.RunE = func(cmd *cobra.Command, args []string) error {
		switch args[0] {
		case "import", "pattern-import", "pattern-attach":
		case "status", "patterns", "pattern-inventory", "pattern-export":
			if a.Environment != "production" {
				return core.Invalid("请使用工作台配置的本地联调连接查询")
			}
		default:
			return core.Invalid("不支持此图片开发操作")
		}
		client, err := a.coverConnection(origin)
		if err != nil {
			return err
		}
		body, err := readLimited(a.In, 48<<20+256<<10)
		if err != nil {
			return err
		}
		var result json.RawMessage
		limit := int64(core.MaxJSON)
		if args[0] == "pattern-export" {
			limit = 48<<20 + 256<<10
		}
		if err := client.JSONLimit(cmd.Context(), "POST", "/api/cover-inspiration/"+args[0], json.RawMessage(body), &result, limit); err != nil {
			return err
		}
		return a.result(result)
	}
	return command
}

func (a *App) coverConnection(origin string) (*core.Client, error) {
	if a.Environment != "development" && a.Environment != "production" {
		return nil, core.Invalid("图片开发仅支持 production 或 development 环境")
	}
	client, _, err := a.connection("create", true)
	if err != nil {
		return nil, err
	}
	target, err := url.Parse(client.Origin)
	if err != nil || client.Origin != origin {
		return nil, core.Invalid("灵途 CLI 配置的灵途代做地址必须与图片开发配置一致")
	}
	if a.Environment == "production" && client.Origin != coverProductionOrigin {
		return nil, core.Invalid("图片开发的 production 环境须使用灵途代做正式地址")
	}
	if a.Environment == "development" && (target.Scheme != "http" || target.Hostname() != "127.0.0.1" || target.Port() == "") {
		return nil, core.Invalid("图片开发的 development 环境须使用本机联调地址")
	}
	return client, nil
}

func (a *App) coverDeleteCommand() *cobra.Command {
	var origin string
	var confirm bool
	command := &cobra.Command{
		Use: "delete <封面ID>", Args: argsN(1),
		Short: "删除指定封面及专属图片和备份",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !coverIDPattern.MatchString(args[0]) {
				return core.Invalid("请提供同步状态中返回的封面 ID")
			}
			if !confirm {
				return core.Invalid("请核对封面 ID 后使用 --confirm 删除")
			}
			if origin == "" && a.Environment == "production" {
				origin = coverProductionOrigin
			}
			client, err := a.coverConnection(origin)
			if err != nil {
				return err
			}
			var receipt struct {
				ID             string `json:"id"`
				Deleted        *bool  `json:"deleted"`
				DeletedAssets  int    `json:"deletedAssets"`
				SharedAssets   int    `json:"sharedAssets"`
				BackupsRemoved int    `json:"backupsRemoved"`
			}
			if err := client.JSON(cmd.Context(), "POST", "/api/cover-inspiration/delete", map[string]string{"id": args[0]}, &receipt); err != nil {
				var failure *core.Error
				if errors.As(err, &failure) {
					if failure.UpstreamCode == "COVER_ALREADY_REVIEWED" {
						failure.Message = "只能永久删除未上架过的待审核封面"
					}
					if failure.Type == "outcome_unknown" {
						failure.Hint = "用同一封面 ID 再次运行 delete --confirm，继续未完成的清理"
					}
				}
				return err
			}
			if receipt.ID != args[0] || receipt.Deleted == nil {
				return &core.Error{Type: "outcome_unknown", Message: "封面删除回执无法确认", Hint: "用同一封面 ID 再次运行 delete --confirm，继续未完成的清理"}
			}
			return a.result(receipt)
		},
	}
	command.Flags().StringVar(&origin, "origin", "", "图片开发服务地址，生产环境默认使用灵途代做正式地址")
	command.Flags().BoolVar(&confirm, "confirm", false, "确认永久删除该封面")
	return command
}
