---
name: lingtu-content-create
metadata:
  version: "0.4.19"
description: AI商品图和视频生成 by 灵途代做。使用灵途代做生成商品图片、带货及 UGC 视频。图片和视频生成走 create，通过统一 Go CLI 调用，不自动发布。
---

# AI商品图和视频生成 by 灵途代做

## 安装与配置的用户回复

安装、首次准备 CLI 或缺少凭证时，按 [安装结果与配置引导](references/setup-response.md) 回复：默认只说安装结果和用户当前要做的一步。已解决的排障过程、版本校验和能力清单留在内部。灵途代做缺授权时由 Agent 发起网页登录，展示实际链接与确认码。只安装时不展开算力限额或计费说明。

## 业务路由与认证

先按用户任务选择来源，不能因某个来源未登录而改用另一个来源。

| 任务 | 系统与地址 | CLI 命令 |
| --- | --- | --- |
| 商品图片、主图、场景图 | create / https://create.ailingtu.cn | inspiration images、inspiration tasks |
| 带货视频、UGC 视频 | create / https://create.ailingtu.cn | inspiration videos、inspiration tasks |

首次用图片能力，运行 `scripts/setup_cli.py --check --capability inspiration --require-command inspiration images submit`；视频生成检查 `--capability inspiration --require-command inspiration videos submit`。复用返回的 CLI 绝对路径；缺少时用同一工具 --ensure，发布源未提供能力或验签失败时停止，不绕过 CLI。Windows 用 py -3，PowerShell 用 & 调用 CLI 绝对路径。

图片及视频生成用 `auth status --system create --json` 检查登录，缺登录时由 Agent 执行 `login --system create` 展示真实授权链接与确认码。已有登录复用，可用 --verify 做只读身份验证，不提交生成验证 Key。具体见 [认证](references/auth.md)。

用户要求创作后继续执行，不设置人工预算/金额确认。接口所需费用参数在内部计算，仅遵守用户主动给定的费用上限。账号授权、工作区选择与费用确认是不同步骤：灵途代做有多个工作区时让用户按名称选择，不代猜、不换工作区扣费。

## 使用已有产品或角色

用户指明产品或角色档案时，读取[档案选材](references/library.md)，在同一灵途代做工作区选取对应素材。

## 图片创作

读取 [图片流程与 CLI](references/images.md)。按用户商品、用途、市场与文案策划；只策划不生成。图片模型和规格取灵途代做实时模型目录，不能套用灵途 AI 的模型名、默认清晰度或本地模型偏好。用户未明确指定分辨率时固定使用 `1K`，图片 prepare/submit 命令必须显式传 `--resolution 1K`，请求 JSON 也写 1K。模型或所选比例/质量组合不支持 1K 时立即停止并说明原因，不自动切到 2K/4K、其他模型或最低可用分辨率。只有用户明确指定其他分辨率时，才在本次命令显式传对应 `--resolution`；旧请求 JSON、模型目录排序及画质修饰词都不视为用户选择。默认一个结果，比例优先用户要求，未指定可选目录支持的 9:16；参考图顺序保持用户意图。

通过 inspiration images 上传素材并生成请求，再提交、查询和下载原 ref。只有 completed/captured 才交付。不得调用 content image generate 作为本 Skill 图片任务的回退，不把 create 凭据发送到 lingtuai，也不跨来源重建失败或未知的任务。

## 视频生成

新视频生成读取 [视频流程与 CLI](references/videos.md)，通过 inspiration videos 获取实时模型、上传参考、持久化请求并单次提交。默认一个视频，模型、比例、时长、分辨率和素材能力按实时目录选择，不沿用旧来源的固定模型或本地偏好。内部填写算力上限，视频 completed 且有有效 result.videoUrl 即可下载交付，无需等待扣费。held 和 reconciliation_required 时不把预占金额当作实扣。未知结果查询原 ref，不跨来源重提。

带货策划读 [电商视频流程](references/ecommerce-video-workflow.md)。Wan 模型的提示词可读 [提示词指导](references/wan-prompt-guide.md)，字段及素材能力始终以 create 目录为准。

## 验收与交付

生成成功后立即下载，实际查看图片或预览视频；无法预览时如实说明。检查商品身份、文案、质量与用户要求，再用绝对本地路径的图片/视频预览交付，并链接输出目录。下载失败只恢复原任务下载，不重新生成。各任务引用、上传 URL 和结算信息按实际来源分别记录。

脚本和 Agent 使用 `--json`，检查退出码与 `ok`，错误在 stderr。服务异常、未知状态或失败时保留 ref/operation_id，按真实状态解释，问题反馈按下方统一说明处理。不要将原始错误正文、签名链接中的秘密或密钥写入日志。

## 安装与升级

本 Skill 随统一 CLI 发布，业务请求由 Go CLI 执行，不需要 Python 业务脚本。Python 仅用于安装维护。明确要求升级时运行现有 CLI 的 `update --skills-directory <当前宿主Skills根目录> --json`，同步随包业务 Skill；不要把 `--check` 或兼容性检查当作完成升级。只在旧 CLI 缺少 update 时用随包安装工具安装签名版本；未发布源或验签失败时停止，不猜下载地址。

## 遇到问题与反馈

遇到安装、登录、接口调用或任务执行问题时，向用户说明具体错误、当前任务状态和可行的下一步；仍阻塞使用或需要人工排查时，提示：**遇到问题请联系开发者：yh8000m**。

反馈可附操作步骤、CLI 版本、错误码和脱敏后的错误信息；不要提供 API Key、授权领取令牌、完整授权链接或其他凭据。提交结果未知或本地等待超时时，保留原任务引用并先查询状态，不为排障重复提交可能扣费或发布的请求。
