package cli

import (
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"github.com/spf13/cobra"
)

func (a *App) productCommands(root *cobra.Command) {
	products := &cobra.Command{Use: "products", Short: "本人产品档案与私有图片；不消耗 Agent 次数或共享算力，占用会员存储"}
	for _, op := range []string{"list", "get"} {
		operation := op
		use, n := "list", 0
		if op == "get" {
			use, n = "get <product-id>", 1
		}
		products.AddCommand(&cobra.Command{Use: use, Args: argsN(n), RunE: func(cmd *cobra.Command, args []string) error {
			id := ""
			if operation == "get" {
				id = args[0]
				if err := create.ValidateID(id); err != nil {
					return err
				}
			}
			c, err := a.createClient(true)
			if err != nil {
				return err
			}
			out, err := c.Products(cmd.Context(), id)
			if err != nil {
				return err
			}
			return a.result(out)
		}})
	}
	var input create.ProductInput
	createProduct := &cobra.Command{Use: "create", Args: argsN(0), Short: "创建产品及初始文档；无幂等，响应未知时先 list 核对", RunE: func(cmd *cobra.Command, args []string) error {
		if err := create.ValidateProductInput(input); err != nil {
			return err
		}
		c, err := a.createClient(true)
		if err != nil {
			return err
		}
		out, err := c.CreateProduct(cmd.Context(), input)
		if err != nil {
			return err
		}
		return a.result(out)
	}}
	createProduct.Flags().StringVar(&input.Name, "name", "", "产品名称（必填，最多 200 字符）")
	createProduct.Flags().StringVar(&input.Description, "description", "", "有依据的产品介绍")
	createProduct.Flags().StringVar(&input.Audience, "audience", "", "用户确认的受众")
	createProduct.Flags().StringVar(&input.SellingPoints, "selling-points", "", "有依据的卖点")
	images := &cobra.Command{Use: "images", Short: "产品私有图片与限时生图参考链接"}
	images.AddCommand(&cobra.Command{Use: "upload <product-id> <file>", Args: argsN(2), Short: "保存本地图片到本人产品；无幂等，响应未知时先 get 核对", RunE: func(cmd *cobra.Command, args []string) error {
		if err := create.ValidateID(args[0]); err != nil {
			return err
		}
		data, err := readFile(args[1], 10<<20)
		if err != nil {
			return err
		}
		if len(data) == 0 {
			return core.Invalid("图片不能为空")
		}
		c, err := a.createClient(true)
		if err != nil {
			return err
		}
		out, err := c.UploadProductImage(cmd.Context(), args[0], args[1], data)
		if err != nil {
			return err
		}
		return a.result(out)
	}})

	images.AddCommand(&cobra.Command{Use: "reference-url <product-id> <material-id>", Args: argsN(2), Short: "获取 1 小时有效的 HTTPS 生图参考链接；原图仍为私有", RunE: func(cmd *cobra.Command, args []string) error {
		for _, id := range args {
			if err := create.ValidateID(id); err != nil {
				return err
			}
		}
		c, err := a.createClient(true)
		if err != nil {
			return err
		}
		out, err := c.ProductImageReferenceURL(cmd.Context(), args[0], args[1])
		if err != nil {
			return err
		}
		return a.result(out)
	}})
	images.AddCommand(a.privateCreateMediaDownload("product-id", "material-id", (*create.Client).DownloadProductImage))
	products.AddCommand(createProduct, images, a.productDocumentCommands())
	root.AddCommand(products)
}
