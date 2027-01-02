---
name: lingtu-content-create
metadata:
  version: "0.7.0"
description: AI商品图和视频生成 by 灵途创作。整理商品页、实拍和已有商品素材，建立、补充或校订本地参考图库，按色款和用途选图。使用灵途创作生成商品图片、带货及 UGC 视频。图片和视频生成走 create，通过统一 Go CLI 调用，支持生图报错诊断和请求 ID 排查，不自动发布。
---

# AI商品图和视频生成 by 灵途创作

## 先判断商品素材需求

- “整理产品图”“给这个商品建库”、补充实拍或修正标注，按[商品素材整理](references/product-materials.md)执行。仅整理时直接交付本地清单、索引和预览，跳过 CLI 安装检查、登录、上传和生成。只在实际处理图片时检查 Pillow。
- 用户指定已有商品图库或提供带 `AI参考图/素材索引.json` 的商品目录时，按[本地图库选图](references/product-lookup.md)逐页或逐镜头复用，优先于默认素材目录。
- 临时给图或商品链接要求生成时，只筛选本次需要的素材，不自动建库。明确要求先整理再生成时，完成整理后从索引选图，再继续下面的创作流程。

## 安装与配置的用户回复

安装、首次准备 CLI 或缺少凭证时，按 [安装结果与配置引导](references/setup-response.md) 回复：默认只说安装结果和用户当前要做的一步。已解决的排障过程、版本校验和能力清单留在内部。灵途创作缺授权时由 Agent 发起网页登录，展示实际链接与确认码。只安装时不展开算力限额或计费说明。

## 业务路由与认证

先按用户任务选择来源，不能因某个来源未登录而改用另一个来源。

| 任务 | 系统与地址 | CLI 命令 |
| --- | --- | --- |
| 商品图片、主图、场景图 | create / https://create.ailingtu.cn | inspiration images、inspiration tasks |
| 带货视频、UGC 视频 | create / https://create.ailingtu.cn | inspiration videos、inspiration tasks |

首次用图片能力，运行 `scripts/setup_cli.py --check --capability inspiration --require-command inspiration images submit`；视频生成检查 `--capability inspiration --require-command inspiration videos submit`。复用返回的 CLI 绝对路径；缺少时用同一工具 --ensure，发布源未提供能力或验签失败时停止，不绕过 CLI。Windows 用 py -3，PowerShell 用 & 调用 CLI 绝对路径。

图片及视频生成用 `auth status --system create --json` 检查登录，缺登录时由 Agent 执行 `login --system create` 展示真实授权链接与确认码。已有登录复用，可用 --verify 做只读身份验证，不提交生成验证 Key。具体见 [认证](references/auth.md)。

用户要求创作后继续执行，不设置人工预算/金额确认。接口所需费用参数在内部计算，仅遵守用户主动给定的费用上限。账号授权、工作区选择与费用确认是不同步骤：灵途创作有多个工作区时让用户按名称选择，不代猜、不换工作区扣费。

## 使用已有产品或角色

用户指明产品或角色档案时，读取[档案选材](references/library.md)，在同一灵途创作工作区选取对应素材。

## 工作区会员价

图片和视频目录的 `plan` 是当前工作区的会员等级。规格默认单价已含会员折扣，直接使用，不再打折。`memberPrices` 保留 Free、Basic、Growth、Pro、Elite 五档价格。切换工作区后重新查询目录。旧版视频目录若默认单价与价表不同，按 `memberPrices[plan]` 核对。

## 图片创作

读取 [图片流程与 CLI](references/images.md)。按用户商品、用途、市场与文案策划；只策划不生成。图片模型和规格取灵途创作实时模型目录，不能套用灵途 AI 的模型名、默认清晰度或本地模型偏好。用户未明确指定分辨率时固定使用 `1K`，图片 prepare/submit 命令必须显式传 `--resolution 1K`，请求 JSON 也写 1K。模型或所选比例/质量组合不支持 1K 时立即停止并说明原因，不自动切到 2K/4K、其他模型或最低可用分辨率。只有用户明确指定其他分辨率时，才在本次命令显式传对应 `--resolution`；旧请求 JSON、模型目录排序及画质修饰词都不视为用户选择。默认一个结果，比例优先用户要求，未指定可选目录支持的 9:16；参考图顺序保持用户意图。

通过 inspiration images 上传素材并生成请求，再提交、查询和下载原 ref。只有 completed/captured 才交付。不得调用 content image generate 作为本 Skill 图片任务的回退，不把 create 凭据发送到 lingtuai，也不跨来源重建失败或未知的任务。

## 生图报错时自动诊断

提交前为每次生图保存请求 UUID，逐页记录页码与 UUID 的对应关系。分别读取 stdout 和 stderr，逐行解析 JSON，保留退出码和脱敏后的错误字段。`billing_preview` 是预览事件。

生图准备、提交、查询、等待或下载报错，或返回 `ok=false`、任务失败、结果未知、批次暂停时，Agent 在原机器用原 CLI、环境和配置目录立即执行以下只读命令。即使退出码为 0 也要检查任务状态。无需用户手动排查。

```sh
lingtu inspiration images diagnose '<原请求UUID>' --json
```

- 使用原 `--request-id`、`data.requestId` 或对应错误的 `error.operation_id`。不要用 HTTP 跟踪号、工作台编号或 ref 代替。批次先查生图批次 UUID，再按 `failed_item_id` 或已确认的失败子任务 UUID 分别诊断，标明对应页码。
- 按时间和操作匹配 `data.events` 中本次最早的相关错误，结合原错误的 `stage`、`code`、`reason`、`message` 和 HTTP 状态解释。保留首次错误，后续查询 404 单独说明。不要把本地准备成功当作已受理。
- 在同一轮直接告诉用户**完整请求 ID、失败环节、具体原因、错误码和下一步**，有批次和子任务 ID 时分别列出。只说证据能确认的状态。例：“请求 ID `<原请求UUID>`。读取第 2 张参考图时被拒绝（HTTP 403，`IMAGE_DOWNLOAD_HTTP_403_REF_2`）。请检查该图的访问权限。”
- 无 UUID、旧版无诊断命令、无记录或诊断自身失败时，直接反馈已有 ID 和原始报错的脱敏摘要，明确缺失的信息和未确定的原因。不要编造 ID、反复诊断或让用户重提来收集日志。超时、404 或缺少记录均不能证明未扣费。结果未知只查询原任务，不自动重提。不要展示密钥、签名链接、请求正文或原始日志。

## 视频生成

用户要求视频省钱、最低价或预算内优先时，按[视频整条比价](references/videos.md#按整条费用比价)同时检查按条版和按秒版。先满足用户的模型、模式、画质、时长、参考素材和声音要求，再按当前工作区的整条会员价推荐。明确指定 Auto、模型或计费方式时，只在指定范围内选择。

新视频生成读取 [视频流程与 CLI](references/videos.md)，通过 inspiration videos 获取实时模型、上传参考、持久化请求并单次提交。Auto 使用 videos routing 查询经济档、标准档或旗舰档的规格并预估，保留原 Auto 参数提交。默认一个视频，模型、比例、时长、分辨率和素材能力按实时目录选择，不沿用旧来源的固定模型或本地偏好。内部填写算力上限。submit 自动预览当前工作区会员价并检查余额和上限，预览失败即停止，不绕过。视频 completed 且有有效 result.videoUrl 即可下载交付，无需等待扣费。held 和 reconciliation_required 时不把预占金额当作实扣。未知结果查询原 ref，不跨来源重提。

带货策划读 [电商视频流程](references/ecommerce-video-workflow.md)。Wan 模型的提示词可读 [提示词指导](references/wan-prompt-guide.md)，字段及素材能力始终以 create 目录为准。

## 验收与交付

生成成功后立即下载，实际查看图片或预览视频；无法预览时如实说明。检查商品身份、文案、质量与用户要求，再用绝对本地路径的图片/视频预览交付，并链接输出目录。下载失败只恢复原任务下载，不重新生成。各任务引用、上传 URL 和结算信息按实际来源分别记录。

脚本和 Agent 使用 `--json`，检查退出码与 `ok`，错误在 stderr。服务异常、未知状态或失败时保留 ref/operation_id，按真实状态解释，问题反馈按下方统一说明处理。不要将原始错误正文、签名链接中的秘密或密钥写入日志。

## 安装与升级

本 Skill 随统一 CLI 发布，业务请求由 Go CLI 执行，不需要 Python 业务脚本。Python 仅用于安装维护。明确要求升级时运行现有 CLI 的 `update --skills-directory <当前宿主Skills根目录> --json`，同步随包业务 Skill；不要把 `--check` 或兼容性检查当作完成升级。只在旧 CLI 缺少 update 时用随包安装工具安装签名版本；未发布源或验签失败时停止，不猜下载地址。

## 遇到问题与反馈

遇到安装、登录、接口调用或任务执行问题时，向用户说明具体错误、当前任务状态和可行的下一步；仍阻塞使用或需要人工排查时，提示：**遇到问题请联系开发者：yh8000m**。

反馈可附操作步骤、CLI 版本、错误码和脱敏后的错误信息；不要提供 API Key、授权领取令牌、完整授权链接或其他凭据。提交结果未知或本地等待超时时，保留原任务引用并先查询状态，不为排障重复提交可能扣费或发布的请求。
