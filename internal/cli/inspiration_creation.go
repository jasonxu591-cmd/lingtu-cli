package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/download"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
	"github.com/spf13/cobra"
	"path/filepath"
	"strings"
	"time"
)

var inspirationCreation = Capability{Name: "inspiration", System: "create"}

const extractionDescription = `提取 TikTok、小红书、Instagram、抖音及微信公众号作品中的完整 1–20 张图片及标题、正文和来源，支持单图配文，入库后直接生效。
支持小红书 xhslink.com/xhslink.cn、抖音 v.douyin.com 分享短链；提供完整 HTTPS 作品 URL，不传整段分享文案，并保留小红书原始签名参数。
kind=tiktok 是服务端沿用的多平台图集提取兼容任务类型，不表示仅支持 TikTok；CLI 自动填写该值，服务端根据 URL 识别平台，不改成 xhs/douyin 等未定义类型。
图文内容包括图片及正文，单图配长文也是完整笔记；不下载或理解完整视频；视频封面、coverOnly 或缺少完整图集不能当作已完成内容理解。`

func extractionExamples(operation string) string {
	return strings.ReplaceAll(`  # 以下为格式示例；替换作品链接/签名及UUID，只执行本次用户指定作品对应的命令。
  # TikTok 图集
  lingtu inspiration extract ACTION 'https://www.tiktok.com/@creator/photo/REPLACE_POST_ID' --request-id '<持久化UUID>' --json
  # 小红书图文；保留真实链接中的签名参数，也支持 xhslink.com/xhslink.cn 短链
  lingtu inspiration extract ACTION 'https://www.xiaohongshu.com/explore/REPLACE_NOTE_ID?xsec_token=REPLACE_TOKEN&xsec_source=pc_share' --request-id '<持久化UUID>' --json
  # Instagram 图片轮播
  lingtu inspiration extract ACTION 'https://www.instagram.com/p/REPLACE_POST_CODE/' --request-id '<持久化UUID>' --json
  # 抖音图文，也支持 v.douyin.com 分享短链
  lingtu inspiration extract ACTION 'https://www.douyin.com/note/REPLACE_POST_ID' --request-id '<持久化UUID>' --json
  # 微信公众号图文；提取结果仍须为完整1–20张图片
  lingtu inspiration extract ACTION 'https://mp.weixin.qq.com/s/REPLACE_ARTICLE_ID' --request-id '<持久化UUID>' --json`, "extract ACTION", "extract "+operation)
}

func (a *App) creationError(err error, r tasks.Reference) error {
	e := core.Classify(err)
	e.OperationID = r.ID
	e.Task = map[string]any{"ref": r.Encode(), "detail": e.Task}
	return e
}
func (a *App) creationResult(task create.CreationTask, r tasks.Reference) error {
	return a.result(map[string]any{"ref": r.Encode(), "task": task})
}
func (a *App) creationPrepareCommand(kind string, local bool) *cobra.Command {
	var requestFile, requestID, budget, resolution string
	operation := "submit"
	if local {
		operation = "prepare"
	}
	use := operation + " <url>"
	n := 1
	if kind == "image" || kind == "video" {
		use = operation
		n = 0
	}
	cmd := &cobra.Command{Use: use, Args: argsN(n), Short: "submit 先预览扣费并检查余额和上限，再提交任务；prepare 仅本地建档，不联网、不扣算力", RunE: func(cmd *cobra.Command, args []string) (runErr error) {
		if requestID == "" {
			requestID = uuid()
		}
		if !create.ValidCreationID(requestID) {
			return core.Invalid("request-id 必须为 UUID")
		}
		attempt := imageAttempt{Operation: operation, Stage: "input_file"}
		if kind == "image" {
			defer func() { a.finishImage(requestID, attempt, &runErr) }()
		}
		var input any
		if kind == "tiktok" {
			if err := create.ValidateExtractionURL(args[0]); err != nil {
				return err
			}
			input = map[string]string{"url": args[0]}
		} else {
			if requestFile == "" {
				return core.Invalid("请使用 --request-file 提供创作 input JSON 文件")
			}
			b, err := readFile(requestFile, 60000)
			if err != nil {
				return err
			}
			attempt.Stage = "input_json"
			var value map[string]any
			if json.Unmarshal(b, &value) != nil || value == nil {
				return core.Invalid("创作请求须为 JSON 对象")
			}
			if kind == "image" {
				attempt.Stage = "resolution"
				if err := applyImageResolution(value, resolution, cmd.Flags().Changed("resolution")); err != nil {
					return err
				}
			}
			if kind == "video" {
				if err := create.ValidateVideoInput(value); err != nil {
					return err
				}
			}
			input = value
		}
		attempt.Stage = "budget"
		if budget == "" {
			if kind == "video" {
				return core.Invalid("视频须按实时目录提供 --max-credits，不使用图片默认价格")
			}
			budget = "10"
			if kind == "image" {
				count := 1
				if value, exists := input.(map[string]any)["n"]; exists {
					n, ok := value.(float64)
					if !ok || n < 1 || n > 4 || n != float64(int(n)) {
						return core.Invalid("n 须为 1–4 的整数")
					}
					count = int(n)
				}
				budget = fmt.Sprint(30 * count)
			}
		}
		if !create.ValidBudget(budget) {
			return core.Invalid("--max-credits 须为大于零、最多一位小数的算力上限")
		}
		attempt.Stage = "workspace"
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		system, err := config.Resolve(cfg, a.Environment, "create")
		if err != nil {
			return err
		}
		r := tasks.Reference{Environment: a.Environment, System: "create", Capability: "inspiration", Origin: system.Origin, Organization: system.Organization, ID: requestID}
		if a.CreateOrganization != "" {
			r.Organization = a.CreateOrganization
		}
		if !local && r.Organization == "" {
			c, err := a.createClient(true)
			if err != nil {
				return err
			}
			if err = a.ensureIdeaWorkspace(cmd.Context(), c); err != nil {
				return err
			}
			r.Organization = c.HTTP.Organization
		}
		attempt.Stage = "local_index"
		if err = tasks.Save(r); err != nil {
			return a.creationError(err, r)
		}
		if local {
			data := map[string]any{"ref": r.Encode(), "requestId": requestID, "maxCredits": budget}
			if kind == "image" {
				data["input"] = input
			}
			return a.result(data)
		}
		attempt.Stage = "workspace"
		c, err := a.createClient(true)
		if err != nil {
			e := core.Classify(err)
			e.OperationID = requestID
			return e
		}
		task, err := a.submitIdeaCreation(cmd.Context(), c, &r, &attempt, map[string]any{"kind": kind, "requestId": requestID, "input": input, "maxCredits": budget})
		if err != nil {
			return a.creationError(err, r)
		}
		attempt.State = task.State
		return a.creationResult(task, r)
	}}
	if kind == "tiktok" {
		cmd.Short = "提取 TikTok、小红书、Instagram、抖音、微信公众号完整图集"
		cmd.Long = extractionDescription
		if local {
			cmd.Short = "本地准备多平台图集提取引用，不联网、不扣算力"
			cmd.Long += "\nprepare 仅本地保存任务引用，不向服务端提交；本次操作使用独立UUID，恢复沿用原UUID。"
		} else {
			cmd.Long += "\nsubmit 会预览计价并提交提取任务，按现有规则计费；超时或结果未知时查询原任务，不更换UUID重提。"
		}
		cmd.Example = extractionExamples(operation)
	}
	cmd.Flags().StringVar(&requestID, "request-id", "", "提交前持久化的 UUID；状态未知时查询原任务")
	if kind == "image" || kind == "video" {
		cmd.Flags().StringVar(&requestFile, "request-file", "", "原生创作 input JSON；规格来自对应 models")
	}
	if kind == "image" {
		cmd.Flags().StringVar(&resolution, "resolution", "1K", "图片分辨率；未显式传此参数时固定 1K，忽略 JSON 中其他分辨率；不支持则停止")
	}
	cmd.Flags().StringVar(&budget, "max-credits", "", "内部算力上限；视频必填，图片默认每张30、提取默认每次10")
	return cmd
}
func (a *App) creationCommands(root *cobra.Command) {
	extract := &cobra.Command{Use: "extract", Short: "提取 TikTok、小红书、Instagram、抖音、微信公众号完整图集", Long: extractionDescription, Example: extractionExamples("submit")}
	extract.AddCommand(a.creationPrepareCommand("tiktok", false), a.creationPrepareCommand("tiktok", true))
	images := &cobra.Command{Use: "images", Short: "图片复刻；查询模型后直接提交"}
	images.AddCommand(&cobra.Command{Use: "upload <file>", Args: argsN(1), Short: "上传本地商品或参考图片供生图读取；图片 URL 可公开访问，不自动投稿", RunE: func(cmd *cobra.Command, args []string) error {
		data, err := readFile(args[0], 10<<20)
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
		media, err := c.UploadCreationMedia(cmd.Context(), args[0], data)
		if err != nil {
			return err
		}
		return a.result(media)
	}})
	images.AddCommand(a.creationModelsCommand("image"), a.creationPrepareCommand("image", false), a.creationPrepareCommand("image", true))
	images.AddCommand(a.imageBatchCommands(), a.imageDiagnoseCommand())
	taskRoot := &cobra.Command{Use: "tasks", Short: "创作任务；引用绑定原系统、环境与地址"}
	var budget, requestFile, kind, resolution string
	submit := &cobra.Command{Use: "submit <ref>", Args: argsN(1), Short: "预览扣费并核对余额和上限，再提交已建档的请求", RunE: func(cmd *cobra.Command, args []string) (runErr error) {
		attempt := imageAttempt{Operation: "submit", Stage: "arguments"}
		if kind == "image" {
			if ref, decodeErr := tasks.Decode(args[0]); decodeErr == nil && ref.Environment == a.Environment && ref.System == "create" && ref.Capability == "inspiration" && create.ValidCreationID(ref.ID) {
				defer func() { a.finishImage(ref.ID, attempt, &runErr) }()
			}
		}
		if !create.ValidBudget(budget) || (kind != "image" && kind != "tiktok" && kind != "video") || requestFile == "" {
			return core.Invalid("需要 --kind image/tiktok/video、--request-file 和内部 --max-credits")
		}
		if cmd.Flags().Changed("resolution") && kind != "image" {
			return core.Invalid("--resolution 仅用于 --kind image；视频分辨率请写入原请求 JSON")
		}
		attempt.Stage = "workspace"
		r, err := a.reference(inspirationCreation, args[0])
		if err != nil {
			return err
		}
		if !create.ValidCreationID(r.ID) {
			return core.Invalid("创作任务 ID 无效")
		}
		attempt.Stage = "input_file"
		b, err := readFile(requestFile, 60000)
		if err != nil {
			return err
		}
		attempt.Stage = "input_json"
		var input map[string]any
		if json.Unmarshal(b, &input) != nil || input == nil {
			return core.Invalid("请求须为 JSON 对象")
		}
		if kind == "image" {
			attempt.Stage = "resolution"
			if err := applyImageResolution(input, resolution, cmd.Flags().Changed("resolution")); err != nil {
				return err
			}
		}
		if kind == "video" {
			if err := create.ValidateVideoInput(input); err != nil {
				return err
			}
		}
		attempt.Stage = "workspace"
		c, err := a.ideaReferenceClient(r)
		if err != nil {
			return a.creationError(err, r)
		}
		attempt.Stage = "local_index"
		if err = tasks.Save(r); err != nil {
			return a.creationError(err, r)
		}
		task, err := a.submitIdeaCreation(cmd.Context(), c, &r, &attempt, map[string]any{"requestId": r.ID, "kind": kind, "input": input, "maxCredits": budget})
		if err != nil {
			return a.creationError(err, r)
		}
		attempt.State = task.State
		return a.creationResult(task, r)
	}}
	submit.Flags().StringVar(&budget, "max-credits", "", "内部算力上限，不要求人工确认")
	submit.Flags().StringVar(&requestFile, "request-file", "", "已持久化的原始 input JSON")
	submit.Flags().StringVar(&resolution, "resolution", "1K", "仅图片：未显式传此参数时固定 1K；其他分辨率须显式指定，不支持则停止")
	submit.Flags().StringVar(&kind, "kind", "", "image（生图）、tiktok（多平台图集提取兼容类型，由URL识别平台）、video（视频生成）")
	taskRoot.AddCommand(submit)
	for _, op := range []string{"get", "wait", "download"} {
		operation := op
		var timeout time.Duration
		var directory string
		cmd := &cobra.Command{Use: op + " <ref>", Args: argsN(1), RunE: func(cmd *cobra.Command, args []string) (runErr error) {
			r, err := a.reference(inspirationCreation, args[0])
			if err != nil {
				return err
			}
			if !create.ValidCreationID(r.ID) {
				return core.Invalid("创作任务 ID 无效")
			}
			var task create.CreationTask
			attempt := imageAttempt{Operation: operation, Stage: "query"}
			defer func() {
				if runErr != nil && (task.Kind == "image" || (task.Kind == "" && a.hasImageHistory(r.ID))) {
					if task.Kind == "image" && task.State == "failed" {
						attempt.Stage = "generation"
					}
					a.finishImage(r.ID, attempt, &runErr)
				}
			}()
			c, err := a.ideaReferenceClient(r)
			if err != nil {
				return a.creationError(err, r)
			}
			ctx := cmd.Context()
			if operation == "wait" {
				if timeout <= 0 || timeout > 30*time.Minute {
					return core.Invalid("timeout 须在 0–30m 之间")
				}
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}
			for {
				task, err = c.Creation(ctx, "GET", "tasks/"+r.ID, r.ID, nil)
				if err != nil {
					return a.creationError(err, r)
				}
				terminal := task.State == "completed" || task.State == "failed" || task.State == "pending" || task.State == "outcome_unknown" || task.State == "quoted" || task.BillingState == "reconciliation_required"
				if operation != "wait" || terminal {
					break
				}
				select {
				case <-ctx.Done():
					return a.creationError(core.Fail("timeout", "等待到期或中断；任务未取消，请查询原引用"), r)
				case <-time.After(15 * time.Second):
				}
			}
			if operation == "download" {
				attempt.Stage = "download"
				if directory == "" {
					return core.Invalid("请使用 --directory 指定已有下载目录")
				}
				if !task.CanDownload() {
					return a.creationError(core.Fail("conflict", "当前任务暂不可下载。视频需生成完成，图片和图集提取还需确认结算。"), r)
				}
				var result struct {
					Images   json.RawMessage `json:"images"`
					VideoURL string          `json:"videoUrl"`
				}
				if json.Unmarshal(task.Result, &result) != nil {
					return a.creationError(core.Fail("invalid_response", "结果无效；请核对原任务"), r)
				}
				ext := "img"
				var urls []string
				if task.Kind == "video" {
					if result.VideoURL == "" {
						return a.creationError(core.Fail("invalid_response", "视频结果为空；不使用封面代替视频"), r)
					}
					urls = []string{result.VideoURL}
					ext = "mp4"
				} else {
					urls, err = create.CreationImageURLs(result.Images)
					if err != nil {
						return a.creationError(err, r)
					}
				}
				if len(urls) == 0 {
					return a.creationError(core.Fail("invalid_response", "图片结果为空；请核对原任务"), r)
				}
				files := []download.Result{}
				for i, raw := range urls {
					file, err := download.Save(ctx, download.Client(), raw, filepath.Join(directory, fmt.Sprintf("%s-%02d.%s", r.ID, i+1, ext)))
					if err != nil {
						e := core.Classify(a.creationError(err, r))
						e.Task = map[string]any{"ref": r.Encode(), "detail": task, "downloaded": files}
						return e
					}
					files = append(files, file)
				}
				return a.result(map[string]any{"ref": r.Encode(), "files": files, "task": task})
			}
			if task.State == "failed" {
				return a.creationError(&core.Error{Type: "task_failed", Message: "创作任务失败；不要更换标识自动重提", Task: task}, r)
			}
			return a.creationResult(task, r)
		}}
		if op == "wait" {
			cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Minute, "总等待时长；每 15 秒只查询原任务")
		}
		if op == "download" {
			cmd.Flags().StringVar(&directory, "directory", "", "已存在目录；不附带业务凭证、不覆盖文件")
		}
		taskRoot.AddCommand(cmd)
	}
	root.AddCommand(extract, images, a.creationVideoCommands(), taskRoot)
}

func (a *App) creationModelsCommand(kind string) *cobra.Command {
	var tiers, bases []string
	details := "图片按张读取 priceCreditsPerImage。"
	if kind == "video" {
		details = "--billing-basis 在本地按规格筛选，可与 --price-tier 组合。视频按条读取 pricePerVideo，按秒读取 pricePerSecond。若有 durationPrices，优先按时长和 plan 读取总价。参考视频单价为 referencePricePerSecond。"
	}
	cmd := &cobra.Command{Use: "models", Short: "查询当前工作区会员价和完整会员价表，默认返回全部档位",
		Long: "plan 表示工作区会员等级，默认单价已含会员折扣，memberPrices 保留全部会员价。" + details, Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
			var tier string
			if len(tiers) > 1 {
				return core.Invalid("--price-tier 只能指定一次")
			}
			if len(tiers) == 1 {
				tier = tiers[0]
				switch tier {
				case "economy", "balanced", "quality":
				default:
					return core.Invalid("--price-tier 须为 economy、balanced 或 quality")
				}
			}
			var basis string
			if len(bases) > 1 {
				return core.Invalid("--billing-basis 只能指定一次")
			}
			if len(bases) == 1 {
				basis = bases[0]
				if basis != "per_video" && basis != "per_second" {
					return core.Invalid("--billing-basis 须为 per_video 或 per_second")
				}
			}
			c, err := a.createClient(true)
			if err != nil {
				return err
			}
			var out json.RawMessage
			if kind == "video" {
				out, err = c.VideoModels(cmd.Context(), tier, basis)
			} else {
				out, err = c.CreationModels(cmd.Context(), tier)
			}
			if err != nil {
				return err
			}
			return a.result(out)
		}}
	if kind == "video" {
		cmd.Flags().StringArrayVar(&bases, "billing-basis", nil, "按计费方式筛选 `basis`，仅可指定一次，可选 per_video（按条）或 per_second（按秒）")
	}
	cmd.Flags().StringArrayVar(&tiers, "price-tier", nil, "按规格筛选档位 `tier`，仅可指定一次，可选 economy（经济档）、balanced（标准档）、quality（旗舰档）")
	return cmd
}
