package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/lingtuai"
	"github.com/spf13/cobra"
)

func (a *App) publicAPICommand() *cobra.Command {
	root := &cobra.Command{Use: "api", Short: "灵途 AI 公开接口"}
	for name, op := range lingtuai.PublicOperations {
		var params, file string
		var confirm bool
		cmd := &cobra.Command{Use: name, Short: op.Summary, Args: argsN(0),
			Long: fmt.Sprintf("%s\n%s %s\n可用字段 %s\n必填字段 %s", op.Summary, op.Method, op.Path, strings.Join(op.Fields, ", "), strings.Join(op.Required, ", ")),
			RunE: func(cmd *cobra.Command, args []string) error {
				if a.System != "" && a.System != "lingtuai" {
					return core.Invalid("此能力属于 lingtuai")
				}
				raw := []byte(params)
				if params == "-" {
					var err error
					raw, err = readLimited(a.In, core.MaxJSON)
					if err != nil {
						return err
					}
				}
				var data map[string]any
				decoder := json.NewDecoder(bytes.NewReader(raw))
				decoder.UseNumber()
				if len(raw) > core.MaxJSON || !json.Valid(raw) || decoder.Decode(&data) != nil || data == nil {
					return core.Invalid("--params 需要 JSON 对象")
				}
				for key := range data {
					if !slices.Contains(op.Fields, key) || key == "file" {
						return core.Invalid("不支持的参数或文件字段，请查看命令帮助")
					}
				}
				if op.Multipart {
					if file == "" {
						return core.Invalid("图片上传需要 --file")
					}
					creator, ok := data["creatorId"].(string)
					if !ok || strings.TrimSpace(creator) == "" {
						return core.Invalid("图片上传需要 creatorId")
					}
					if op.Path == "/openapi/tiktokshop/creatorAccount/photo/upload" && data["returnCoverFileId"] != true {
						return core.Invalid("视频封面需要 returnCoverFileId=true")
					}
				} else if err := lingtuai.ValidatePublish(op.Method, op.Path, data); err != nil {
					return err
				}
				if op.Method == "POST" && !confirm {
					return a.result(map[string]any{"mode": "dry-run", "method": op.Method, "path": op.Path, "params": data})
				}
				c, _, err := a.connection("lingtuai", true)
				if err != nil {
					return err
				}
				client := lingtuai.New(c, a.Environment)
				if op.Multipart {
					var result json.RawMessage
					if op.Path == "/openapi/tiktok/comment/image/upload" {
						result, err = client.CommentImage(cmd.Context(), data["creatorId"].(string), file)
					} else {
						result, err = client.PublishCover(cmd.Context(), data["creatorId"].(string), file)
					}
					if err != nil {
						return err
					}
					return a.result(map[string]any{"code": 0, "data": result})
				}
				out, err := client.Publish(cmd.Context(), op.Method, op.Path, data)
				if err != nil {
					return err
				}
				return a.result(out)
			}}
		cmd.Flags().StringVar(&params, "params", "{}", "JSON 参数对象，传 - 从标准输入读取")
		if op.Multipart {
			cmd.Flags().StringVar(&file, "file", "", "本地图片路径")
		}
		if op.Method == "POST" {
			cmd.Flags().BoolVar(&confirm, "confirm", false, "执行本次请求")
		}
		root.AddCommand(cmd)
	}
	return root
}
