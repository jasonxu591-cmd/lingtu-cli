# 灵途 CLI

面向人和 Agent 的统一命令行工具，提供灵感发现、商品图片与视频创作、TikTok 发布，以及配音和文件转写。使用 Go + Cobra 独立构建，通过 HTTP 接入业务系统，不依赖其他项目源码或数据库。

官网当前签名分发的版本为 [v0.1.0-preview.81](https://github.com/jasonxu591-cmd/lingtu-cli/releases/tag/v0.1.0-preview.81)。命令名为 `lingtu`。

运行 `lingtu update` 升级后，在工作台「待交付」复制制作或改稿指令，使用商家冻结的本篇预算。也可直接[查看任务广场交付列表](docs/inspiration.md#任务广场与待交付)。

生图失败后，在原机器运行 `lingtu inspiration images diagnose <请求UUID> --json` 离线查看失败阶段和原因。详见[生图诊断](docs/inspiration.md#按请求-id-排查生图失败)。

## 终端主菜单

主菜单顶部显示当前账号和灵途创作工作区。「账号与余额」展示灵途 AI 独立点数、灵途创作工作区余额，以及灵途 AI 导航的站内积分和共享算力。灵途创作余额按当前选择的工作区查询，未登录、网络异常和工作区失效会单独标记。

直接输入 `lingtu` 即可进入主菜单：登录、切换工作区、刷新全部产品账号和余额。操作结束后返回菜单，输入 `q` 退出。登录继续使用灵途 AI / 灵途造物两个入口；切换工作区保留唯一自动选择、多个编号选择的规则。

```sh
lingtu
```

脚本可继续使用 `lingtu login`、`lingtu switch` 和 `lingtu balance --all --json`。非交互输入下直接运行显示帮助，`lingtu --json` 返回菜单选项说明，不读取输入、不自动发起业务请求。余额查询未选工作区时先按既有规则选择，失效的已选组织不会自动切换到其他钱包。

## 能力与业务来源

| 能力 | 命令 | 系统 | 默认生产地址 | 业务 Skill |
| --- | --- | --- | --- | --- |
| 灵感搜索、产品档案、链接提取与图片复刻 | `inspiration` | `create` | `https://create.ailingtu.cn` | `lingtu-content-inspiration` |
| 封面和范式推送、状态查询及待审核封面清理 | `inspiration push-cover` | `create` | `https://create.ailingtu.cn` | — |
| 商品图片、带货视频生成与参考视频理解（底层 content 命令） | `content` | `lingtuai` | `https://api.ailingtu.com` | `lingtu-content-create` |
| 小红书链接提取、策划与复刻 | `inspiration images` | `create` | `https://create.ailingtu.cn` | `lingtu-xhs-remake` |
| TikTok 视频与图文发布 | `publish` | `lingtuai` | `https://api.ailingtu.com` | `lingtu-video-publish` |
| 灵途创作：配音、参考音色克隆、音频/视频转文字 | `audio` | `create` | `https://create.ailingtu.cn` | `lingtu-audio` |
| 灵途 AI 导航：公开作品提取和余额 | `content material fetch --system link2`、`balance --system link2` | `link2` | `https://link2.cn` | [`lingtu-link2-media-download`](skills/lingtu-link2-media-download/SKILL.md) |

`create` 和 `link2` 使用灵途造物账号中心的设备授权。应用访问和算力扣费分别授权。`lingtuai` 使用独立 Key 与结算。凭据按环境、系统和 origin 隔离，不自动跨产品发送。

新版灵途创作的关键词搜索成功扣 1 算力，AI 搜索有结果扣 2 算力，案例读取免费。取下一页时沿用上一页的 `operation_id` 作为 `--request-id`，只改页码；AI 也可使用原 `--search-id`。按来源筛选可用 `--inspiration tk-photo`、`tk-video`、`xhs-photo` 或 `1688`。[灵途创作公开接口](https://create.ailingtu.cn/docs/api.md)

## 灵途 AI 导航

运行 `lingtu login --system link2`，在账号中心确认灵途 AI 导航和当前设备。CLI 会保存应用凭证，导航会自动关联账号。已有手动 Key 仍可通过 `auth import --system link2` 导入，也可由宿主安全注入 `LINGTU_LINK2_KEY`。

```sh
lingtu login --system link2
lingtu auth status --system link2 --verify --json
lingtu balance --system link2 --json
```

站内积分 `points` 为账面值，查询失败时为 `null`。共享算力返回 `sharedCredits.status` 和十进制字符串 `availableUnits`，每 10 单位等于 1 算力。素材解析成功后由导航按平台结算，先用站内积分，再按授权补足共享算力。[灵途 AI 导航接口文档](https://link2.cn/docs)

```sh
lingtu content material fetch --system link2 --platform douyin --url "$SHARE_TEXT" --json
lingtu content material download --url "$MEDIA_URL" --output "$PWD/work.mp4"
```

支持 `tiktok`、`douyin`、`wechat_channels`、`instagram` 和 `xiaohongshu`，默认请求超时 120 秒。视频优先使用 `videoDownload`，其次使用 `video`。单图优先使用 `imageDownload`，多图按 `images` 顺序下载。解析待确认或请求中断时，使用输出的操作标识作为 `--request-id`，以相同平台和链接重试。下载只向媒体地址请求文件。

只提取小红书图文时，直接运行 `lingtu content material fetch --url "$XHS_URL" --json`。此入口使用灵途 AI 导航凭证，接受完整笔记链接及 `xhslink.com`、`xhslink.cn` 分享短链，返回按展示顺序排列的 `data.images` 和包含作者、正文、请求标识等信息的 `data.metadata`。显式指定 `--platform xiaohongshu` 可使用通用提取入口，支持视频和分享文本。

## 任务广场

使用个人创作人身份运行 `lingtu inspiration hall --page 1 --json`，查看认证状态和可投稿商品。用列表中的商品编号替换 `ID`，运行 `lingtu inspiration hall product ID --json` 查看完整档案。添加 `--output-dir 新目录` 可保存仅供本次创作使用的参考图。

确认成稿后才能使用 `lingtu inspiration hall submit ID --confirm`。标准输入为含 `binding`（来自商品详情）、`requestId`（小写 UUID v4）和 `images`（Base64 图片数组）的 JSON。提交结果未知时先用 `lingtu inspiration hall receipt REQUEST_ID --json` 核对回执，避免重复投稿。

## 安装

下载官方签名安装包请访问 [官网安装指南](https://lingtuzaowu.com/cli#install-guide)，按操作系统与 CPU 选包，核对版本与 SHA-256 后解压。支持 macOS ARM64/Intel、Linux ARM64/x64、Windows ARM64/x64。

解压后可直接运行，也可安装到用户目录并同步 Agent Skills：

```sh
# macOS / Linux：在解压目录执行
./lingtu install --add-path
```

```powershell
# Windows：在解压目录执行
.\lingtu-cli.exe install --add-path
```

默认目录为 macOS/Linux 的 `~/.local/bin` 或 Windows 的 `%LOCALAPPDATA%\Lingtu\bin`，可用 `--directory` 指定。只有显式传入 `--add-path` 才修改用户 PATH，完成后重新打开终端。Windows 下文的 `lingtu` 命令请替换为 `lingtu-cli.exe`，或使用安装结果返回的绝对路径。

默认只安装 CLI。用 `lingtu skills install <技能> --agent codex` 按需安装，宿主支持 workbuddy/codex/claude，也可用 `--skills-directory <Skills根目录>`。安装和升级的 `--agent` 只同步已有技能，不补装未选能力。已有同名业务 Skill 会备份到扫描目录以外，不改其他 Skill；公共诊断 Skill `lingtu-shared` 可单独导出使用。

CLI 核心命令及原生 `install/update/uninstall` 无需 Go、Node、Python 或外部 OpenSSL。部分工作流有额外依赖：

- Skill 安装检查工具需要 Python 3.9+；保留的 `install.py` 引导器还需要支持 Ed25519 的 OpenSSL 3+。
- TikTok 发布排期引擎需要 Python 3.9+（含标准库 sqlite3）；Windows 缺少 IANA 时区数据时需准备 `tzdata`。公开 preview.24 的非带货视频检查还需要 `ffprobe`。
- 灵途创作转写本地视频需要 `ffmpeg` 提取首条音轨；直接转写支持的音频文件无需此步骤。

原生安装复制当前运行的程序，首次下载仍需核对可信来源与哈希。后续在线升级使用内置公钥校验签名清单、SHA-256、归档大小与候选版本。

## 登录与状态检查

```sh
lingtu login                          # 在交互终端选择授权入口及应用
lingtu login --system create            # 灵途创作：网页设备授权
lingtu login --system link2           # 灵途 AI 导航：网页设备授权
lingtu login --systems create,link2   # 在同一个网页授权两个应用
lingtu login --system lingtuai        # 灵途 AI：网页确认绑定，自动保存独立 Key 并验证
lingtu status                         # 本地汇总，不联网
lingtu status --verify                # 逐产品请求只读身份接口
lingtu auth status --system create --verify --json
```

运行 `lingtu login`，选择「灵途造物」后可勾选灵途创作和灵途 AI 导航。选好后打开统一账号中心，在同一个网页确认应用列表和当前设备。CLI 会分别保存并验证各应用的凭证，已有有效授权可直接复用。共享算力使用权限仍按应用设置。独立的灵途 AI 在自己的网页登录绑定。

脚本或 Agent 可用 `--system` 指定一个应用，或用 `--systems create,link2` 选择多个统一账号应用。加 `--no-browser` 只显示确认链接。非生产环境追加 `--env`。

低层 `auth import` 只保存凭据，需要验证时另执行 `auth status --verify`。不要把 Key 发到聊天或写入命令参数。

Windows 上若 Codex 和普通 PowerShell 的授权表现不同，先在两个会话分别运行 `lingtu auth status --system create --json`（不加 `--verify`），对比 `configured`、`source` 和 `origin`。生产环境中 `source: environment` 表示使用 `LINGTU_CLI_KEY`，`keychain` 表示系统凭证库，`none` 表示未找到本地凭证。仅在宿主支持安全注入时把 Key 注入目标进程；否则从能够访问凭证的普通 PowerShell 运行。

从 preview.39 起，验证成功也报告实际 `source`，灵途创作成功结果的 `system` 统一为 `create`（旧调用方请将曾收到的 `idea` 迁移为 `create`）。失败可查看 stderr 上的 JSON：`CREDENTIAL_STORE_READ_FAILED` 表示无法读取凭证库；`CREDENTIAL_NOT_CONFIGURED` 表示未找到凭证；`CREDENTIAL_STORE_WRITE_FAILED` 表示写入失败。凭证库错误在可获取时附带数字 `windows_error_code`，不输出底层错误文本；`stage: identity_verify` 表示已进入身份校验，结合 `type` 判断网络或鉴权失败。若网页已确认而保存失败，不要在同一会话反复扫码；先核对账号中心是否留下未使用设备，再按错误提示切换到普通 PowerShell。读取成功或找不到记录不保证随后能写入。

旧版凭据可用 `lingtu auth logout --system audio` 单独清理。仅清理本机凭据，环境变量和账号中心授权需分别处理。

`status` 区分未登录、已配置未验证、已验证和检查失败。JSON 中的 `ready` 在未带 `--verify` 时仅表示本地配置就绪；验证模式还应检查逐产品 `verified`。汇总成功输出时退出 0，即使某产品验证失败；需要单产品失败退出码时使用 `auth status --system <系统> --verify`。

旧灵感地址若已显式写入配置，需手动切换并重新授权：

```sh
lingtu config set --system create --origin https://create.ailingtu.cn
lingtu login --system create
```

凭据不随地址迁移，状态命令会提示旧地址。

## 使用示例

### 灵途创作模型价格

```sh
lingtu inspiration images models --json
lingtu inspiration videos models --json
lingtu inspiration videos models --billing-basis per_video --json
lingtu inspiration videos models --billing-basis per_second --price-tier balanced --json
```

图片和视频目录的 `plan` 是当前工作区的会员等级。规格默认单价已含会员折扣，直接使用，不再打折。`memberPrices` 保留 Free、Basic、Growth、Pro、Elite 五档价格。切换工作区后重新查询目录。

经济档、标准档、旗舰档的 Auto 选模使用 `lingtu inspiration videos routing`。详见[查询规格和预估模型](docs/inspiration.md#auto-视频选模)。

图片和视频的 `submit` 都会先预览扣费，核对工作区、余额和上限后自动提交一次。使用 `--json` 时，预览事件写入 stderr，提交结果中的 `data.task.billingPreview` 保留预计金额。详见[视频扣费预览](docs/inspiration.md#视频扣费预览)。

图片从 `items[].priced_combinations[]` 按规格读取 `priceCreditsPerImage`，单位为算力/张。

视频目录可用 `--billing-basis per_video` 查按条版，或用 `--billing-basis per_second` 查按秒版。省略时保留全部报价。创作 Skill 在用户要求省钱时按相同条件比较两种计费方式的每条总算力。

视频从 `videos[].prices[]` 读取价格。按条计费时使用 `pricePerVideo`，按秒计费时使用 `pricePerSecond`。若提供 `durationPrices`，优先使用 `durationPrices[秒数][plan]` 的整条总价。参考视频单价为 `referencePricePerSecond`，完整参考价表见 `referenceMemberPrices`。

### 灵感发现与图片复刻

```sh
lingtu inspiration filters --json
lingtu inspiration search --query '突出清洁效果的前后对比案例' --mode auto --request-timeout 60s --json
lingtu inspiration cases get <case-id> --format markdown
lingtu inspiration products list --json
lingtu schema inspiration images submit --json
```

分类查询和案例读取免费，搜索按模式结算。成功结果包含 `operation_id` 与 `result`；Markdown 在普通模式输出正文，在 JSON 模式放入 `data.content`。

灵途创作工作区按本机环境与 origin 保存；网页切换工作区不会改变 CLI。运行下列命令即可选择工作区：只有一个可用工作区时自动选中，多个时在终端显示编号菜单，可输入 q 取消。首次生成或提取尚未选择工作区时，也会进入同一流程：

```sh
lingtu switch
lingtu workspace list
lingtu workspace current
```

`lingtu workspace`、`lingtu workspace use` 和原 `lingtu inspiration workspace use` 也可无参数进入选择。脚本可继续使用 `lingtu workspace use <id> --json`；JSON/非终端模式在多个工作区时要求显式 ID，不提示或猜测。

`list` 返回 `selectedId`（本机选择）和 `defaultId`（后端默认），两者可能不同。每次调用可用 `--organization <workspace-id>` 覆盖；已有任务引用始终使用引用中记录的工作区。选择不修改网页 Cookie，也不改变其他产品。

提交会先调用只读计费预览，显示扣费工作区、可用算力和预计扣费，再发送一次生成请求；没有可用工作区、取消选择、余额不足、预览不可用或组织不匹配时停止。提交上限不会高于预览金额或用户给定预算。普通模式预览写入 stderr，`--json` 模式在 stderr 输出一条 `billing_preview` JSON 事件，stdout 仍只有一个结果 JSON；提交结果的 `task.billingPreview` 也保留预览。余额是预览快照，实际提交仍由后端校验。此流程需要后端 `/api/agent/creation/preview` 接口，旧服务不会回退到无预览扣费。

链接提取支持 TikTok、小红书、Instagram、抖音及微信公众号的完整1～20张图集（不理解完整视频）；`kind=tiktok` 是多平台提取兼容类型，平台由URL识别。链接提取和图片生成通过 `extract submit`、`images submit` 直接提交，断连后查询原任务，避免重复生成。业务 Skill 收到明确出图要求后持续执行到下载、保存与看图验收，遵守用户给定的限制；仅研究案例或策划时不提交生成。完整说明见 [灵感发现](docs/inspiration.md) 与 [灵感 Skill](skills/lingtu-content-inspiration/SKILL.md)。

### 灵途 AI 创作

`lingtu-content-create` Skill 默认商品图片流程已改走灵途创作 `create` 的 `inspiration images`，见[图片创作流程](skills/lingtu-content-create/references/images.md)。新视频生成也改走 `create` 的 `inspiration videos`，见[视频创作流程](skills/lingtu-content-create/references/videos.md)。本地整理商品素材无需登录，生成时使用 create 登录。底层 `content image/video` 命令保留独立来源能力与旧任务恢复用途，Skill 不以它们作为生成失败回退。

来源标识 `lingtuai`，生产默认 `https://api.ailingtu.com`，独立 Key 在 https://ailingtu.com/api-keys 管理，通过 `x-api-key` 发送；不使用账号中心设备授权，不套用共享算力充值流程。环境变量优先于按环境、系统和 origin 绑定的系统凭证库。`auth status` 默认仅本地检查；追加 `--verify` 通过 GET /v1/user/info 验证 Key，不提交生成。`lingtu login --system lingtuai` 和 `auth login --system lingtuai` 默认打开灵途 AI 的 `/binduser` 页面，用户确认后匿名查询 `/v1/apiKeyBind/check`，自动保存独立 Key 并验证；低层 `auth import` 仍仅保存。手动隐藏导入用 `login --system lingtuai --manual`，`--stdin` 保持兼容。该绑定不使用账号中心设备协议。

默认授权网页为 `https://app.ailingtu.com`。自定义 API 或非生产环境须通过 `--authorization-origin <对应网页origin>` 指定授权页面。`--login-timeout` 默认 10 分钟，只限制本地等待。授权链接含领取令牌，请勿转发。`auth logout` 清除本机凭据。

```sh
lingtu content models list --json
lingtu content models get --kind video --json
lingtu content models set --kind video --model wan3.0-video --json
# dry-run 仅本地预览；去掉后会提交生成
lingtu content image generate --prompt '商品场景图' --reference-image ./product.jpg --dry-run --json
lingtu content video generate --prompt '商品演示视频' --reference-image ./product.jpg --dry-run --json
lingtu content video tasks wait '<返回的ref>' --timeout 300s --json
lingtu content video tasks download '<返回的ref>' --output /absolute/result.mp4 --json
```

图片默认 `gpt-image-2.5-ext-flare`、9:16；视频默认 `wan3.0-video`、15 秒、480x854。显式 `--model` 优先于当前环境保存的偏好，不自动升分辨率或切换模型。`content understand --url <视频地址>` 可分析参考视频；它会调用业务接口，费用与权限以服务实际返回为准。参数与恢复规则见 [独立来源与旧任务 CLI](docs/legacy-content-cli.md)。

### TikTok 视频与图文发布

支持带货视频、带货图文、不带货视频和不带货图文。不带货使用 Business 授权账号；与内容生成共用 `lingtuai` 凭据。

```sh
lingtu publish api --help
# 从 preview.76 起可查询达人授权状态和搜索开放合作商品
lingtu publish api get-creator-account-authorize-status --params '{"state":"<STATE>"}' --json
lingtu publish api search-open-collaboration-products --params '{"creatorId":"<CREATOR_ID>","titleKeywords":["Men"],"pageSize":20}' --confirm --json
lingtu publish api get-spark-ads-authorization-status --help
lingtu publish creators --platform tiktok_business --json
lingtu schema publish preview --json
# 准备素材、账号、文案、商品与明确的排期/时区后执行 preview
# 用户确认具体预览后才提交原批次
lingtu publish run --batch <batch-id> --confirm --json
lingtu publish status --batch <batch-id> --refresh --json
```

`publish preview` 校验并返回批次，不上传素材或创建发布任务。用户确认后提交，内容变化须重新预览。条目和设置直接传参数或标准输入，不生成 CSV/XLSX、方案文件或批次目录。私有状态库保存审核指纹、锁和提交记录；已提交或结果未知的条目不会因重复运行而重发。只有平台 `SUCCESS/COMPLETED` 才表示发布成功。参数、账号权限与恢复规则见 [发布 Skill](skills/lingtu-video-publish/SKILL.md)。

### 灵途创作 · 配音生成

升级后使用 `lingtu login --system create` 和创作站授权。新命令默认使用个人工作区，团队任务显式加 `--organization <工作区ID>`。恢复操作沿用保存的工作区。旧站的操作记录请在原站核对，不要重新提交。配音和转写历史均支持 `--offset` 分页。

```sh
lingtu audio voices --json
lingtu audio voices --mine --json       # 当前工作区已保存的音色
# 免费创建参考音色；上传原录音，服务端按整数毫秒裁剪1～30秒
lingtu audio clone --file /absolute/path/voice.wav --name '我的声音' --start-ms 1000 --end-ms 21000 --dry-run --json
# dry-run 不提交计费任务
lingtu audio speak --text '要朗读的文案' --voice REAL_VOICE_NAME --dry-run --json
lingtu audio speak --text '要朗读的文案' --voice REAL_VOICE_NAME --model doubao-audio-1.5 --dry-run --json
lingtu audio speak --text '要朗读的文案' --voice REAL_VOICE_NAME --model qwen-audio-1.7 --dry-run --json
lingtu audio transcribe --file /absolute/path/video.mp4 --dry-run --json
# 提交后使用返回的 operation 恢复查询、等待和导出
lingtu audio status --operation <operation-id> --wait --json
lingtu audio download --operation <operation-id> --format srt --output /absolute/path/subtitle.srt --json
```

省略 `--model` 时使用豆包配音 1.0。`--voice` 必填，用于选择音色。语速默认为 0。

| 配音模型 | `--model` | 单次文案上限 | `--speech-rate` |
| --- | --- | --- | --- |
| 豆包配音 1.0 | `default` | 2960 个 Unicode 码点 | -50～100 的整数 |
| 豆包配音 1.5 | `doubao-audio-1.5` | 9960 个 Unicode 码点 | -50～100 的整数 |
| 千问配音 1.7 | `qwen-audio-1.7` | 600 个 UTF-16 单元 | 仅 0 |

豆包配音 1.5 的参考音色需为 2～30 秒、最大 15 MB。千问配音 1.7 的参考音色需为 1～30 秒、最大 10 MB，生成结果不含字幕。参考音色由服务端校验。

费用预估与提交使用相同模型。`--resume` 沿用原模型，不能同时传入 `--model`。

支持配音、参考音色克隆、音频/视频转文字，以及 TXT/SRT/VTT 导出。`audio clone` 去掉 `--dry-run` 后上传原录音并在服务端裁剪、保存免费参考音色（MP3/WAV/M4A，最大50 MiB、最长300秒）；不会生成配音。保存结果的 `voice.name` 可直接用于 `audio speak --voice`。克隆命令按阶段保存ID，显式 `audio clone --resume <operation-id>` 沿用原参数和保存键；上传/裁剪响应未知时停止重发。

配音和转写命令去掉 `--dry-run` 会提交计费任务；提交前保存原参数、幂等键和素材 SHA-256。响应不明确时仅显式使用 `audio speak/transcribe --resume <operation-id>` 恢复原操作，素材变化拒绝恢复。无本地操作记录时可通过 `--kind speak|transcribe --id <任务ID>` 查询。

配音和转写的 `audio status`、`audio history` 在任务成功且结算完成后返回 `chargedAmount`，表示实扣算力。它是保留一位小数的字符串，例如 `"10.8"` 表示实扣 10.8 算力，直接使用即可。字段缺失时请勿按零扣费处理。旧接口若返回整数，请先核对工作区账单，不要自行猜测单位。

只有 `succeeded` 且 `settled` 的结果可用；`needs_review` 和未知状态停止等待，本地超时不表示服务端失败。音频支持 MP3/WAV/OGG，最大 50 MiB、5 小时；视频提取首条音轨后检查，不自动截短或拆分。长文配音也不自动拆单；配音提交前会核对预计费用和预占上限。完整说明见 [配音生成 Skill](skills/lingtu-audio/SKILL.md)。

## 环境与凭据

生产内置上表中的默认地址，非生产需单独配置：

```sh
lingtu config set --env development --system create --origin http://127.0.0.1:3345
lingtu auth import --env development --system create
lingtu auth status --env development --system create --json
```

生产只允许 HTTPS；非生产 HTTP 仅允许本机回环地址。配置文件不保存密钥，不加载其他项目 `.env`。

| 系统 | 生产环境变量 |
| --- | --- |
| `create` | `LINGTU_CLI_KEY` |
| `lingtuai` | `LINGTUAI_KEY` |

环境变量优先于操作系统凭证库。非生产使用 `LINGTU_<ENV>_<SYSTEM>_API_KEY`，大写并将连字符替换为下划线，例如 `LINGTU_DEVELOPMENT_AUDIO_API_KEY`，不继承生产变量。旧 `LINGTU_API_KEY` 已停用。

缺少环境变量且凭证库也没有对应来源凭证时，业务命令返回 authentication（退出码 3）：灵途创作提示 `lingtu login --system create` 网页授权；灵途 AI 提示执行 `lingtu login --system lingtuai` 网页绑定，确认后自动保存并验证。非生产环境的恢复命令保留对应 `--env`。普通模式直接展示提示，JSON 模式放在 `error.hint` 中并返回 `error.service`；CLI 不自动启动授权或发送业务请求。

凭证库条目绑定环境、系统和 origin，不降级到明文文件。`auth logout` 仅删除本地凭据，不清除环境变量或撤销远端授权。`LINGTU_CONFIG_DIR` 可覆盖配置和任务记录目录，必须使用绝对路径。

## Agent 与 Skills

面向开发者的 OpenAPI Skill `lingtu-openapi-guide` 已发布到 [skills.sh](https://www.skills.sh/ailingtu/lingtu-skills/lingtu-openapi-guide)，可独立安装：

```sh
npx skills add ailingtu/lingtu-skills --skill lingtu-openapi-guide
```

它的说明见 [OpenAPI Skill 页面](https://ailingtu.com/openapi/skill)，公开源码在 [`packages/openapi-guide`](https://github.com/ailingtu/lingtu-skills/tree/main/packages/openapi-guide)。CLI 同时通过 `lingtu publish api` 提供当前 OpenAPI 1.18.0 的 57 个公开接口命令；其中 `GET /openapi/creatorAccount/authorizeStatus` 仅限 Business 版本会员使用。

CLI 内嵌六个业务 Skill 和可选的 `lingtu-shared` 公共诊断 Skill：

```sh
lingtu capabilities --json
lingtu skills list --json
lingtu skills install inspiration audio --agent codex
lingtu skills install --all --agent codex  # 明确需要全部时
lingtu skills remove audio --agent codex  # 移出并备份，保留 CLI
lingtu skills export --directory ./lingtu-skills
lingtu schema audio speak --json
```

技能支持简称 `inspiration/create/publish/audio/xhs-remake/link2-download` 或完整名称；未指定技能时不会默认全装，新增能力需要再次明确选择。旧 Python 引导器默认仅安装 CLI，按需安装可用 `--agent codex --skill audio`（可重复指定），全部安装用 `--all-skills`。

图文灵感技能 `0.2.7` 支持批量试做首图、按用户选图续写、逐页与整套验收。普通复刻仍可直接完成整套。商品图默认仅用于本次任务，按用户要求保存到本人产品档案。详见[首图优先的批量复刻](skills/lingtu-content-inspiration/references/remake-v2.md)。

商品素材整理已并入 [AI商品图和视频生成](skills/lingtu-content-create/references/product-materials.md)，使用 `lingtu skills install create --agent codex`。仅整理时无需登录，使用 Python 3.9+，图片处理与预览需要 Pillow。商品生成、图文复刻和小红书改写均可独立读取指定商品目录的 `AI参考图/素材索引.json`，按页面和色款选图，不自动上传或写入云端档案。
旧版已安装独立整理技能时，先用 `lingtu update` 仅升级程序，再用新版执行上述 create 安装命令（替换为实际宿主）。旧技能会移至宿主扫描目录外备份，商品目录无需迁移。旧安装简称 `product-references` 仍可用。

导出目录必须不存在，不会自动修改 Agent 配置。需要调用 CLI 的 Skill 使用随包的 `scripts/setup_cli.py`，先用 `--check` 复用兼容 CLI，缺少或能力不兼容时再 `--ensure` 安装经过签名校验的版本。已有有效授权直接复用，未登录时按对应来源绑定。开发构建未绑定发布源时仅支持本地检查，不能在线安装或升级。

## 升级与卸载

```sh
lingtu update --check                   # 只检查签名清单
lingtu update                           # 升级 CLI，保留现有 Skill
lingtu update --agent codex              # 只同步该宿主已安装的业务 Skill
lingtu uninstall --dry-run               # 查看实际范围
lingtu uninstall                        # 展示范围并确认后卸载
lingtu uninstall --agent codex           # 同时移出并备份业务 Skill
lingtu uninstall --yes --json            # 明确范围后的非交互卸载
```

也可用 `--skills-directory <Skills根目录>` 指定宿主。维护命令操作当前程序的真实安装目录；不覆盖其他同名程序、不降级。升级先准备并验证程序与 Skills，再联动切换，失败恢复原状态，上一版程序留作备份。

如果已安装的技能在新版中下架，请先用旧版 `lingtu skills remove <技能名> --agent codex` 移出并备份该技能，再执行 `lingtu update --agent codex`。其他宿主请替换 `codex`。若已升级，可手动将下架的技能目录移出宿主的技能目录。

旧 CLI 首次升级可能仍使用旧 Skill 清单；升级到新版后用 `skills install audio --agent codex` 等命令补装所需能力。升级只同步宿主中已有的业务技能，已移除技能不会自动恢复。Windows preview.18 及更早使用 `lingtu.exe`，首次跨改名升级需使用新版安装器或新版程序 `install`。

卸载保留凭据、配置、任务记录、已有 Skill 备份和 PATH 配置，不撤销远端设备授权。`uninstall --json` 未带 `--yes` 仅返回计划。Skill 备份在扫描目录外的 `.lingtu-skill-backups`；Windows 无法立即删除的运行中副本会列在 `retained_binary_files`，退出后可按明确路径删除。

## 输出与任务恢复

脚本使用 `--json`：成功向 stdout 写一个 JSON，失败向 stderr 写一个 JSON。人类模式的等待进度写 stderr。`--help`、`--version` 和补全保持传统文本，机器读取版本使用 `lingtu version --json`。

```json
{"ok":true,"data":{"version":"v0.1.0-preview.24"}}
```

```json
{"ok":false,"error":{"type":"authentication","message":"尚未配置此系统和环境的用户 API Key"}}
```

HTTP 请求出错时，终端会显示可公开的原因及可用的 HTTP 状态、业务错误码和请求 ID。JSON 使用 `error.code` 提供传输分类（例如 `HTTP_TIMEOUT`、`HTTP_DNS`、`HTTP_PROXY_AUTH_REQUIRED`、`HTTP_TLS_CERTIFICATE` 和 `HTTP_CONNECTION_CLOSED`），可用的服务侧诊断分别在 `http_status`、`upstream_code` 和 `request_id`。发布账号查询会把已知的 API Key 禁用错误显示为可处理的提示。诊断使用固定的传输错误说明，避免输出底层异常中的地址或凭证。

退出码：0 成功；2 参数错误；3 配置/认证/授权；4 网络/提交结果未知；5 内部错误/响应不兼容；7 等待超时；130 中断；其余业务错误为 1。不要用文案或业务 `code == 0` 判断成功。

生成提交不自动重试；超时、断连或服务端 5xx 可能意味着结果未知。Ctrl+C 仅停止本地操作，不取消远端任务，之后使用原 `ref`、`operation` 或批次查询。任务记录绑定环境、来源和 origin；本地索引不是服务端任务数据库，也不代表跨设备幂等。具体能力的恢复、取消和幂等以其已实现接口为准。

用户 API Key 只发送到当前业务 origin，不跟随 API 重定向。下载重新获取结果链接，不附带业务凭据，仅允许经 DNS 与实际连接校验的 HTTPS 公网地址；流式保存临时文件，完整后发布，不覆盖已有文件。单文件上限 4 GiB，目标目录需存在。

## 本地开发与验证

需要 Go 1.24+，完整 Python 回归还需 Python 3.9+。使用 `git clone https://github.com/jasonxu591-cmd/lingtu-cli.git` 获取源码，在项目根目录执行：

```sh
make build
./bin/lingtu --help
./bin/lingtu capabilities --json
./bin/lingtu doctor --json
make check
make test
```

`make check` 校验五份业务 Skill 的共用认证指引、运行 `go vet ./...` 并检查 gofmt；`make test` 运行 `go test -race ./...` 与 Python 回归。修改 Go 文件后执行 gofmt。共用认证文案源为 `scripts/templates/setup-response.md`，修改后执行 `python3 scripts/sync_skill_guidance.py --write`。

测试使用 `httptest`、模拟凭证库和隔离临时目录，不需要数据库、真实账号或计费接口。真实生成、付费查询和平台发布需明确目标与测试预算。模拟接口通过不等于生产验收完成；Windows/Intel Mac 实机运行以及真实付费业务仍有待验收，见 [公开版验收记录](docs/implementation.md)。

能力按命令和 Skill 划分，适配器按后端系统划分。同一系统可提供多种能力。
## 开源许可证

本项目自行开发的源代码采用 [AGPL-3.0-only](LICENSE)。
[视频与图文发布 Skill](skills/lingtu-video-publish/LICENSE) 和 [小红书图文改写 Skill](skills/lingtu-xhs-remake/LICENSE) 沿用 Apache-2.0。
第三方依赖适用各自的许可证。代码许可证授予软件使用权，品牌标识与托管服务分别适用各自的授权条款。
