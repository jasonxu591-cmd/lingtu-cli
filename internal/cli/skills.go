package cli

import (
	"io/fs"
	"os"
	"path/filepath"

	assets "github.com/jasonxu591-cmd/lingtu-cli"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/maintenance"
	"github.com/spf13/cobra"
)

func (a *App) skillsCommand() *cobra.Command {
	root := &cobra.Command{Use: "skills", Short: "查看、按需安装、移除和导出能力 Skills"}
	list := &cobra.Command{Use: "list", Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
		entries, err := fs.ReadDir(assets.Skills, "skills")
		if err != nil {
			return err
		}
		names := []string{}
		for _, e := range entries {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
		descriptions := map[string]string{
			"lingtu-content-inspiration":   "图文灵感发现和复刻",
			"lingtu-content-create":        "AI商品图和视频生成 by 灵途创作",
			"lingtu-video-publish":         "TikTok 视频与图文发布",
			"lingtu-audio":                 "配音、转文字与字幕",
			"lingtu-xhs-remake":            "爆款小红书图文改写 by 灵途创作",
			"lingtu-link2-media-download":  "全平台媒体内容下载 by 灵途 AI 导航",
			"lingtu-paijian-photo-publish": "灵途拍剪图文发布与领取链接",
			"lingtu-product-references":    "灵途商品参考图整理",
			"lingtu-shared":                "公共诊断（可单独导出）",
		}
		return a.result(map[string]any{"version": a.Version, "skills": names, "descriptions": descriptions, "aliases": skillAliases, "installable": maintenance.SkillNames()})
	}}
	var directory string
	export := &cobra.Command{Use: "export", Args: argsN(0), Short: "导出 Skills 到明确指定的目录，不覆盖现有文件", RunE: func(cmd *cobra.Command, args []string) error {
		if directory == "" {
			return core.Invalid("请通过 --directory 指定导出目录")
		}
		abs, err := filepath.Abs(directory)
		if err != nil {
			return core.Invalid("导出路径无效")
		}
		// Require a new directory so a partially exported set cannot replace live skills.
		if _, err = os.Lstat(abs); err == nil {
			return core.Fail("conflict", "导出目录已存在；请选择新目录")
		}
		if !os.IsNotExist(err) {
			return core.Fail("config", "无法检查导出路径")
		}
		stage, err := os.MkdirTemp(filepath.Dir(abs), ".lingtu-skills-*")
		if err != nil {
			return core.Fail("config", "无法创建导出目录")
		}
		defer os.RemoveAll(stage)
		err = fs.WalkDir(assets.Skills, "skills", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel("skills", path)
			if err != nil {
				return err
			}
			target := filepath.Join(stage, rel)
			if d.IsDir() {
				return os.MkdirAll(target, 0755)
			}
			b, err := assets.Skills.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(target, b, 0644)
		})
		if err != nil {
			return core.Fail("config", "无法导出 Skills")
		}
		installer, err := assets.Skills.ReadFile("scripts/install.py")
		if err != nil {
			return core.Fail("internal", "安装检查工具未随 CLI 打包")
		}
		entries, err := fs.ReadDir(assets.Skills, "skills")
		if err != nil {
			return core.Fail("internal", "无法读取 Skill 清单")
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			scriptDir := filepath.Join(stage, entry.Name(), "scripts")
			if err = os.MkdirAll(scriptDir, 0755); err != nil {
				return core.Fail("config", "无法创建安装检查工具目录")
			}
			if err = os.WriteFile(filepath.Join(scriptDir, "setup_cli.py"), installer, 0755); err != nil {
				return core.Fail("config", "无法导出安装检查工具")
			}
		}
		if err = os.Rename(stage, abs); err != nil {
			return core.Fail("conflict", "无法完成导出，目标可能已存在")
		}
		return a.result(map[string]any{"directory": abs, "version": a.Version})
	}}
	export.Flags().StringVar(&directory, "directory", "", "新建的导出目录；不会自动修改 Agent 配置")
	root.AddCommand(list, export, a.manageSkillsCommand(false), a.manageSkillsCommand(true))
	return root
}
