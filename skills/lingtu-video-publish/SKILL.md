---
name: lingtu-video-publish
metadata:
  version: "0.4.16"
description: TikTok 视频与图文批量发布 by 灵途 AI。根据素材和要求直接展示账号、文案、商品与当地发布时间，用户确认后提交并查询结果。支持带货和不带货视频/图文。不生成排期表或方案文件，不用于内容生成。
license: Apache-2.0
---

# TikTok 视频与图文批量发布 by 灵途 AI

## 准备与认证

首次使用运行本 Skill 的 `scripts/setup_cli.py --check --capability video-publish --require-command publish api create-file-upload --json`；缺少或不兼容时使用同一工具的 --ensure，复用返回的 CLI 绝对路径。Windows 使用 py -3，PowerShell 调用带引号路径时加 `&`。尚未发布所需能力、验签失败或已有程序损坏时说明实际障碍，不反复重装或绕过校验。

只检查灵途 AI 凭证，不要求先授权灵途代做。使用同一 `lingtuai` 来源（默认 https://api.ailingtu.com）、`LINGTUAI_KEY` 与系统凭证库；已有灵途 AI Key 直接复用。不读取 LINGTU_CLI_KEY 或旧 LINGTU_API_KEY，不使用网页登录令牌。先运行 auth status --system lingtuai --json；缺凭证按 [安装与配置回复](references/setup-response.md) 使用新版 CLI 发起灵途 AI 网页绑定，展示真实链接并等待确认。

下文 lingtu 指实际 CLI。业务接口由 Go 适配器调用；随包 Python 处理素材、排期和校验，通过当前 CLI 调用已登记的接口。达人、商品、素材与发布任务使用 `/openapi`；草稿、额度等扩展沿用现有路径。达人标识取授权列表返回的 `creatorId`。不绕过 CLI、切换其他 API 源或回退 /admin。接口合同见 [API 参考](references/api.md)，场景设置及管理见 [发布设置与管理](references/migrated-workflow.md)。未确认开放的接口遇到404/403按实际错误处理，不宣称全部已联调。

公开接口目录通过 `lingtu publish api --help` 查看。各子命令的帮助列出接口路径及参数，使用 `--params` 输入 JSON，multipart 图片用 `--file`。POST 默认预览，确认后加 `--confirm`。 查评论、Spark Ads 授权或店铺分析时，先用对应子命令的 `--help` 核对参数。视频与图文排期继续走预览、确认、提交和状态回读流程。

## 给素材 → 看预览 → 确认发布

### 准备内容

复用用户已经给出的素材、账号、商品、日期、语言、频率和时区，只集中询问影响执行的缺失或歧义。两种常用入口：①“把这个视频发布到某达人号，不带货”，使用 `--platform tiktok_business` 查询 Business 授权账号并发布不带货视频；②“把这个视频发布到某达人号，带货”，解析视频和带货账号，并确认挂载商品。

**两种场景都必须明确排期和时区。** 未提供时集中询问：“立即发布还是指定日期和时间？按哪个时区？”定时发布需确认具体日期和当地时间；批量发布还需确认日期范围/频率或接受一份明确的排期建议。不得默认立即发布，不得根据达人市场、账号地区、系统时间或美国美西推定时区。只有用户明确选择立即发布，才设置 publishImmediately=true；即使立即发布也要明确时区。用户已提供的信息不重复询问，尚缺的信息仍需补问。排期和时区未明确前可继续素材/账号等只读检查，不进入可确认的发布预览。

视频每个文件一条，递归扫描并自然排序；图文每个直接子文件夹一篇，图片自然排序。散图先确认分篇和顺序，再直接传图片数组；不要求用户创建目录或整理表格，不修改原素材。

用 `publish creators` 查询账号，只选指定账号或唯一符合条件的账号。多账号明确 distribute（每份只发一次）或 all（每账号全部），展示任务量和重复内容，不默认全账号。带货账号可按地区筛选；不带货账号不按国家筛选。带货图文须有 PHOTO_SHOPPABLE_PERMISSION_PRODUCT，不带货视频和图文均使用 Business 账号（`authSource=TIKTOK_BUSINESS_ACCOUNT_API`）。不再查询或使用 Login Kit 普通账号；用户说“不带货视频”即走 Business，无需再询问普通版或高级版。无授权引导 https://app.ailingtu.com/video-post；无店铺/商品引导 https://app.ailingtu.com/teamshop。

用 `publish products search` 精确匹配带货商品，不随意分配商品。优先沿用已有文案，缺失时根据素材和卖点生成草稿，不编造折扣或功效、不用文件名当文案。保留文案表情、标点和 hashtag；带货≤4000、非带货≤2000字符。购物车标题去标点/表情且≤30字符。账号权限、素材、发布配置和相关额度在确认前完成检查，避免让用户确认不可执行的内容。

### 直接展示预览

调用 `publish preview`，直接在对话展示实际媒体、账号分配、逐条文案、商品/购物车标题、立即发布或当地时间/时区、音乐/封面等设置、总任务数和日期范围。该命令校验并返回内部批次ID，不上传素材、不创建发布任务。

**不生成或要求 CSV、XLSX、JSON 方案、Markdown 方案、设置文件、请求文件或批次目录；不把文件编辑当作用户步骤。** 条目和设置由 Agent 直接传参数，复杂或较大的输入通过标准输入传递。内部批次ID由 Agent 保管，用于确认、状态查询和恢复，用户不需要操作它。

素材目录在用户明确排期与时区后可计算具体时间：--count 可选1～7，多余素材顺延，不循环复用。每天3条仅可作为待确认的排期建议，不代替询问；--timezone 必须使用用户明确的时区。--times 指定当地时间，--skip-existing-days 跳过已有活动排期日期。单条立即发布或逐条文案/商品/时间不同，用 --items 直接传完整条目；图片用有序路径数组，可包含逗号等文件名字符。

用户直接描述修改意图，Agent 用 `preview --batch <原ID> --items <完整条目数组>` 更新并重新展示。已开始提交的批次不能编辑，转为管理原任务。任何无效项阻止整批提交，不静默丢条目；用户明确要求只发有效部分时，单独展示其准确数量和内容并确认。

### 确认并提交

用户确认具体预览内容和数量后，执行 `publish run --batch <原ID> --confirm`。不能把泛泛“帮我发视频”当作对具体预览的确认。提交前复核素材指纹、文案、设置与账号身份；变化时重新预览并确认。

返回已提交、失败、未知和跳过数，随后自动查询一次 `publish status --batch <原ID> --refresh`。只说“已提交 X 个发布任务”；只有平台返回 SUCCESS / COMPLETED 才说发布成功，PRE_CHECK_PASSED 仅为预审通过。附 https://app.ailingtu.com/video-center?tab=records。持续跟踪或完成提醒仅在用户要求时设置。

```sh
lingtu publish creators --platform tiktok_shop --region US --json
lingtu publish products search --creator-username alice --source shop --json
lingtu publish preview --media-folder /素材目录 --platform tiktok_shop --creators alice --date 2099-10-12 --count 2 --timezone America/Los_Angeles --product-id PRODUCT_ID --product-title '商品标题' --title '供审核的文案' --json
# 用户确认上述具体预览后
lingtu publish run --batch BATCH_ID --confirm --json
lingtu publish status --batch BATCH_ID --refresh --json
```

示例日期仅展示语法，实际使用用户确认的目标市场日期。图文加 --media-type photo，不带货视频和图文用 --platform tiktok_business。其他命令先查 `lingtu schema publish <子命令路径> --json`，路径分词传参。

## 媒体与恢复约束

支持 Shop 带货视频、带货图文，以及 Business 不带货视频和图文，共四种场景。图文 1～15 张，每张 ≤10MiB，允许任意宽高比。Shop 支持 JPG/JPEG/PNG/WEBP/HEIC/BMP，不带货仅 JPG/JPEG/WEBP。视频字段不能填图片。视频时长由服务端验证，本地不读取时长。封面与截帧互斥，封面进入审核指纹并关联当前达人的 creatorId。

CLI 在私有状态库保存审核、锁和提交状态，不在素材目录或工作目录留下方案文件。每条创建请求前持久化未知状态，收到 postId 后立即记账。重复运行跳过已提交或未知条目；不得删除状态、换批次或重建预览绕过去重。不承诺跨设备或服务端幂等。

恢复原批次时，CLI 先识别已有提交记录，成功和 unknown 条目无需重读源素材；即使源文件已删除或替换也不会重新发布。接口错误的 HTTP 状态、业务码、请求 ID 及脱敏消息保存在批次条目的 error 中，可通过 status 查询。旧版本已经丢失的诊断不能追溯补回。审核绑定异常时停止，不清理状态绕过去重。

遇到 `upload_put` 超时，先查看错误阶段、耗时和素材 `file_id`。Windows 代理设置和新文件验证方法见 [素材上传](references/api.md#put-to-uploadurl)。只有创建发布任务的响应才会给出 `postId`。

上传等明确的提交前失败，核实后可用 --confirm --retry-failed；已提交、请求超时/断连或响应缺 postId 不自动重发。状态刷新失败或查不到记录保留原状态，不按相似文案猜匹配。Ctrl+C 只停止本地操作，之后查询原批次。

任务失败先检查原因，再用 posts submit 或 posts reschedule 管理原任务；取消、修改、重排先展示请求并确认，查看部分成功与 failedList。云草稿保留完整网页V1 payload 和 lockVersion，未知 schemaVersion 拒绝写入，冲突不自动覆盖。云草稿不作为本地素材直接发布；complete 失败只处理同一请求，不重新发布。

## 依赖和升级

Go CLI 负责认证与 HTTP，本地发布需要 Python 3.9+（含标准库 sqlite3）。HEIC 校验可能需要额外解码支持；Windows 缺少 IANA 时区数据时需准备 tzdata。缺依赖明确说明，不伪造校验通过。

本 Skill 随 CLI 嵌入、导出和发布。用户明确要求升级时，用已检测到的 CLI 执行 update --skills-directory <当前宿主Skills根目录> --json，再用首次准备命令核对新版接口能力。不能只替换新版说明后继续调用依赖旧表格的命令，不使用原产品 SkillHub 渠道替换 CLI 版。

## 遇到问题与反馈

遇到安装、登录、接口调用或任务执行问题时，向用户说明具体错误、当前任务状态和可行的下一步；仍阻塞使用或需要人工排查时，提示：**遇到问题请联系开发者：yh8000m**。

反馈可附操作步骤、CLI 版本、错误码和脱敏后的错误信息；不要提供 API Key、授权领取令牌、完整授权链接或其他凭据。提交结果未知或本地等待超时时，保留原任务引用并先查询状态，不为排障重复提交可能扣费或发布的请求。
