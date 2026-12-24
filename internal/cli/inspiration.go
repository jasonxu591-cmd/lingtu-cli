package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"github.com/spf13/cobra"
)

func (a *App) createClient(key bool) (*create.Client, error) {
	c, system, err := a.connection("create", key)
	if err != nil {
		return nil, err
	}
	if key {
		c.Organization = system.Organization
		if a.CreateOrganization != "" {
			c.Organization = a.CreateOrganization
		}
	}
	return &create.Client{HTTP: c}, nil
}
func (a *App) inspirationCommand() *cobra.Command {
	root := &cobra.Command{Use: "inspiration", Short: "灵途内容灵感发现与创作"}
	root.PersistentFlags().StringVar(&a.CreateOrganization, "organization", "", "本次调用的工作区 ID；覆盖本机已选工作区")
	root.AddCommand(a.workspaceCommand(), a.coverPushCommand(), a.creatorHallCommand())
	filters := &cobra.Command{Use: "filters", Args: argsN(0), Short: "免费读取公开分类与筛选值，无需密钥", RunE: func(cmd *cobra.Command, args []string) error {
		c, err := a.createClient(false)
		if err != nil {
			return err
		}
		data, err := c.Facets(cmd.Context())
		if err != nil {
			return err
		}
		return a.result(data)
	}}
	var input create.SearchInput
	var page int
	search := &cobra.Command{Use: "search", Args: argsN(0), Short: "搜索已发布案例；关键词成功 1 算力，AI 有结果 2 算力", Example: "  lingtu inspiration search --query '突出清洁效果的前后对比案例' --mode auto --request-timeout 60s --json", RunE: func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("creation-type") {
			return core.Invalid("--creation-type 已停用；使用 --inspiration 按内容来源分类（tk-photo、tk-video、xhs-photo、1688）")
		}
		if page > 1 && input.RequestID == "" && input.SearchID == "" {
			return core.Invalid("翻页请提供原 --request-id；AI 结果也可用原 --search-id")
		}
		input.Query = strings.TrimSpace(input.Query)
		input.Page = strconv.Itoa(page)
		if input.RequestID == "" {
			input.RequestID = uuid()
		}
		if err := create.ValidateSearch(input); err != nil {
			return err
		}
		c, err := a.createClient(true)
		if err != nil {
			e := core.Classify(err)
			e.OperationID = input.RequestID
			return e
		}
		data, err := c.Search(cmd.Context(), input)
		if err != nil {
			return err
		}
		return a.result(map[string]any{"operation_id": input.RequestID, "result": data})
	}}
	search.Flags().StringVar(&input.Query, "query", "", "关键词或自然语言需求")
	search.Flags().StringVar(&input.Mode, "mode", "auto", "auto / keyword / ai")
	search.Flags().StringVar(&input.RequestID, "request-id", "", "同次重试和翻页沿用原 UUID；新搜索留空自动创建")
	search.Flags().StringVar(&input.SearchID, "search-id", "", "AI 分页沿用上次返回的 searchId 和原条件")
	search.Flags().IntVar(&page, "page", 1, "页码；原搜索翻页不重复扣费")
	search.Flags().StringVar(&input.Sort, "sort", "", "relevance/date-desc/date-asc/number-desc/views/likes/saves/comments/shares")
	search.Flags().StringVar(&input.Filters.Industry, "industry", "", "行业；用 filters 查看实际值")
	search.Flags().StringVar(&input.Filters.ProductType, "product-type", "", "商品类型")
	search.Flags().StringVar(&input.Filters.Inspiration, "inspiration", "", "来源分类：tk-photo / tk-video / xhs-photo / 1688")
	search.Flags().String("creation-type", "", "旧筛选项，已停用")
	_ = search.Flags().MarkHidden("creation-type")
	search.Flags().StringVar(&input.Filters.Category1, "category1", "", "一级类目")
	search.Flags().StringVar(&input.Filters.Category2, "category2", "", "二级类目")
	search.Flags().StringVar(&input.Filters.From, "from", "", "原帖日期起，YYYY-MM-DD")
	search.Flags().StringVar(&input.Filters.To, "to", "", "原帖日期止，YYYY-MM-DD")
	cases := &cobra.Command{Use: "cases", Short: "阅读已发布案例，JSON 或 Markdown"}
	var format, caseOperation string
	get := &cobra.Command{Use: "get <case-id>", Args: argsN(1), Short: "读取完整详情，免费", RunE: func(cmd *cobra.Command, args []string) error {
		if format != "json" && format != "markdown" {
			return core.Invalid("format 仅支持 json/markdown")
		}
		if err := create.ValidateID(args[0]); err != nil {
			return err
		}
		if caseOperation == "" {
			caseOperation = uuid()
		}
		if err := create.ValidateOperation(caseOperation); err != nil {
			return err
		}
		c, err := a.createClient(true)
		if err != nil {
			e := core.Classify(err)
			e.OperationID = caseOperation
			return e
		}
		raw, content, err := c.Case(cmd.Context(), args[0], format, caseOperation)
		if err != nil {
			return err
		}
		if format == "markdown" {
			a.TextResult = &content
			if !a.JSON {
				fmt.Fprintln(a.Err, "操作标识:", caseOperation)
			}
			return a.result(map[string]any{"operation_id": caseOperation, "case_id": args[0], "format": "markdown", "content": content})
		}
		return a.result(map[string]any{"operation_id": caseOperation, "result": raw})
	}}
	get.Flags().StringVar(&format, "format", "json", "json / markdown（普通模式输出 Markdown 正文）")
	get.Flags().StringVar(&caseOperation, "operation-id", "", "Idempotency-Key；同次重试沿用 ID、案例和格式")
	cases.AddCommand(get)
	remakes := &cobra.Command{Use: "remakes", Short: "兼容旧版复刻作品接口"}
	for _, op := range []string{"list", "get"} {
		operation := op
		var id string
		count := 1
		use := "list <case-id>"
		if op == "get" {
			count = 2
			use = "get <case-id> <remake-id>"
		}
		command := &cobra.Command{Use: use, Args: argsN(count), Short: "读取旧版复刻作品；现行生产接口已停止提供", RunE: func(cmd *cobra.Command, args []string) error {
			for _, v := range args {
				if err := create.ValidateID(v); err != nil {
					return err
				}
			}
			if id == "" {
				id = uuid()
			}
			if err := create.ValidateOperation(id); err != nil {
				return err
			}
			c, err := a.createClient(true)
			if err != nil {
				e := core.Classify(err)
				e.OperationID = id
				return e
			}
			remakeID := ""
			if operation == "get" {
				remakeID = args[1]
			}
			data, err := c.Remakes(cmd.Context(), args[0], remakeID, id)
			if err != nil {
				return err
			}
			return a.result(map[string]any{"operation_id": id, "result": data})
		}}
		command.Flags().StringVar(&id, "operation-id", "", "Idempotency-Key；重试沿用原 ID 和资源")
		remakes.AddCommand(command)
	}
	root.AddCommand(filters, search, cases, remakes)
	a.productCommands(root)
	root.AddCommand(a.characterCommands())
	a.creationCommands(root)
	return root
}
