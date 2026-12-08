package cli

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/paijian"
	"github.com/spf13/cobra"
)

type paijianOperation struct {
	use, description, method, path string
	arguments                      int
	jsonInput, paginated           bool
}

var paijianOperations = []paijianOperation{
	{use: "orgs", description: "列出拍剪工作区", method: http.MethodGet, path: "/api/orgs"},
	{use: "projects ORG", description: "查询拍剪项目", method: http.MethodGet, path: "/projects", arguments: 1, paginated: true},
	{use: "plans ORG", description: "查询发布计划", method: http.MethodGet, path: "/publishing-plans", arguments: 1, paginated: true},
	{use: "plan ORG PLAN", description: "读取发布计划", method: http.MethodGet, path: "/publishing-plans/{id}", arguments: 2},
	{use: "group ORG GROUP", description: "读取内容组", method: http.MethodGet, path: "/publishing-groups/{id}", arguments: 2},
	{use: "create ORG", description: "创建拍剪草稿，标准输入传入 JSON", method: http.MethodPost, path: "/publishing-plans", arguments: 1, jsonInput: true},
	{use: "document ORG GROUP", description: "保存内容组正文，标准输入传入 JSON", method: http.MethodPatch, path: "/publishing-groups/{id}/document", arguments: 2, jsonInput: true},
	{use: "complete ORG FILE", description: "确认素材上传", method: http.MethodPost, path: "/publishing-files/{id}/complete", arguments: 2},
	{use: "publish ORG PLAN", description: "发布拍剪计划并生成领取链接", method: http.MethodPost, path: "/publishing-plans/{id}/publish", arguments: 2},
	{use: "stop ORG PLAN", description: "停用拍剪计划", method: http.MethodPost, path: "/publishing-plans/{id}/stop", arguments: 2},
}

func paijianCapability() Capability {
	operations := make([]string, 0, len(paijianOperations)+1)
	for _, op := range paijianOperations {
		name, _, _ := strings.Cut(op.use, " ")
		operations = append(operations, name)
	}
	return Capability{
		Name: "paijian-photo-publish", System: "paijian", Description: "灵途拍剪图文计划与领取链接",
		Operations: append(operations, "upload"),
		Command:    (*App).paijianCommand,
	}
}

func (a *App) paijianCommand() *cobra.Command {
	root := &cobra.Command{Use: "paijian", Short: "灵途拍剪图文计划与领取链接"}
	for _, op := range paijianOperations {
		root.AddCommand(a.paijianOperationCommand(op))
	}
	var replaceFileID string
	upload := &cobra.Command{
		Use: "upload ORG GROUP FILE REQUEST_ID SHA256", Args: argsN(5), Short: "登记并直传一张已核对的编号 JPG",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validatePaijianIDs(args[:2]); err != nil {
				return err
			}
			if cmd.Flags().Changed("replace-file") {
				if len(replaceFileID) > 32 || validatePaijianIDs([]string{replaceFileID}) != nil {
					return core.Invalid("待替换图片 ID 无效")
				}
			}
			client, _, err := a.connection("paijian", true)
			if err != nil {
				return err
			}
			receipt, err := (paijian.Client{API: client}).Upload(cmd.Context(), args[0], args[1], args[2], args[3], args[4], replaceFileID)
			if err != nil {
				return err
			}
			return a.result(receipt)
		},
	}
	upload.Flags().StringVar(&replaceFileID, "replace-file", "", "已发布图文中待替换的原图片 ID")
	root.AddCommand(upload)
	return root
}

func (a *App) paijianOperationCommand(op paijianOperation) *cobra.Command {
	var page int
	var query, project string
	var confirm bool
	isPlanList := op.paginated && op.path == "/publishing-plans"
	isPublish := strings.HasSuffix(op.path, "/publish")
	isStop := strings.HasSuffix(op.path, "/stop")
	cmd := &cobra.Command{Use: op.use, Short: op.description, Args: argsN(op.arguments), RunE: func(cmd *cobra.Command, args []string) error {
		if isPublish && !confirm {
			return core.Invalid("请确认计划后使用 --confirm 发布")
		}
		if isStop && !confirm {
			return core.Invalid("请核对受影响的内容组后使用 --confirm 停用")
		}
		if err := validatePaijianIDs(args); err != nil {
			return err
		}
		path := op.path
		if len(args) == 2 {
			path = strings.ReplaceAll(path, "{id}", url.PathEscape(args[1]))
		}
		if len(args) > 0 {
			path = "/api/orgs/" + url.PathEscape(args[0]) + path
		}
		if op.paginated {
			if page < 1 {
				return core.Invalid("页码必须大于 0")
			}
			params := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {"100"}}
			if query != "" {
				params.Set("q", query)
			}
			if project != "" {
				params.Set("projectId", project)
			}
			path += "?" + params.Encode()
		}
		var body any
		if op.jsonInput {
			raw, err := readLimited(a.In, core.MaxJSON)
			if err != nil {
				return err
			}
			var object map[string]json.RawMessage
			if json.Unmarshal(raw, &object) != nil || len(object) == 0 {
				return core.Invalid("请通过标准输入提供 JSON 对象")
			}
			body = object
		}
		client, _, err := a.connection("paijian", true)
		if err != nil {
			return err
		}
		var data json.RawMessage
		if err := (paijian.Client{API: client}).Call(cmd.Context(), op.method, path, body, &data); err != nil {
			return err
		}
		return a.result(data)
	}}
	if op.paginated {
		cmd.Flags().IntVar(&page, "page", 1, "页码")
		cmd.Flags().StringVar(&query, "query", "", "搜索词")
	}
	if isPlanList {
		cmd.Flags().StringVar(&project, "project", "", "拍剪项目 ID")
	}
	if isPublish {
		cmd.Flags().BoolVar(&confirm, "confirm", false, "确认发布已核对的拍剪计划")
	}
	if isStop {
		cmd.Flags().BoolVar(&confirm, "confirm", false, "确认停用整份拍剪计划")
	}
	return cmd
}

func validatePaijianIDs(ids []string) error {
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\\r\n") {
			return core.Invalid("拍剪资源 ID 无效")
		}
	}
	return nil
}
