package cli

import (
	"context"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/download"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"github.com/spf13/cobra"
)

func (a *App) productDocumentCommands() *cobra.Command {
	root := &cobra.Command{Use: "document", Short: "读取和按版本保存产品 Markdown"}
	root.AddCommand(&cobra.Command{Use: "get <product-id>", Args: argsN(1), RunE: func(cmd *cobra.Command, args []string) error {
		c, err := a.createClient(true)
		if err != nil {
			return err
		}
		body, err := c.ReadProductDocument(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		a.TextResult = &body
		return a.result(map[string]string{"body": body})
	}})
	var file string
	var revision int
	save := &cobra.Command{Use: "save <product-id>", Args: argsN(1), Short: "保存全文，使用产品详情中的 document.revision", RunE: func(cmd *cobra.Command, args []string) error {
		if file == "" || !cmd.Flags().Changed("revision") {
			return core.Invalid("请提供 --file 和产品详情中的 --revision")
		}
		body, err := readFile(file, 200000)
		if err != nil {
			return err
		}
		c, err := a.createClient(true)
		if err != nil {
			return err
		}
		result, err := c.SaveProductDocument(cmd.Context(), args[0], string(body), revision)
		if err != nil {
			return err
		}
		return a.result(result)
	}}
	save.Flags().StringVar(&file, "file", "", "产品 Markdown 文件，UTF-8")
	save.Flags().IntVar(&revision, "revision", 0, "从产品详情读取的文档版本")
	root.AddCommand(save)
	return root
}

func (a *App) characterCommands() *cobra.Command {
	root := &cobra.Command{Use: "characters", Short: "读取现有角色和私有素材，用于生成时选材"}
	for _, op := range []string{"list", "get"} {
		use, n := op, 0
		if op == "get" {
			use, n = "get <character-id>", 1
		}
		root.AddCommand(&cobra.Command{Use: use, Args: argsN(n), RunE: func(cmd *cobra.Command, args []string) error {
			id := ""
			if len(args) == 1 {
				id = args[0]
			}
			c, err := a.createClient(true)
			if err != nil {
				return err
			}
			result, err := c.Characters(cmd.Context(), id)
			if err != nil {
				return err
			}
			return a.result(result)
		}})
	}
	media := &cobra.Command{Use: "media", Short: "读取角色图片或声音"}
	media.AddCommand(a.privateCreateMediaDownload("character-id", "media-id", (*create.Client).DownloadCharacterMedia))
	root.AddCommand(media)
	return root
}

func (a *App) privateCreateMediaDownload(parent, asset string, fetch func(*create.Client, context.Context, string, string) ([]byte, error)) *cobra.Command {
	var output string
	cmd := &cobra.Command{Use: "download <" + parent + "> <" + asset + ">", Args: argsN(2), Short: "从灵途创作保存私有素材，无覆盖", RunE: func(cmd *cobra.Command, args []string) error {
		if output == "" {
			return core.Invalid("必须提供 --output")
		}
		c, err := a.createClient(true)
		if err != nil {
			return err
		}
		data, err := fetch(c, cmd.Context(), args[0], args[1])
		if err != nil {
			return err
		}
		result, err := download.SaveBytes(data, output)
		if err != nil {
			return err
		}
		return a.result(result)
	}}
	cmd.Flags().StringVar(&output, "output", "", "本地目标文件路径，不覆盖已有文件")
	return cmd
}
