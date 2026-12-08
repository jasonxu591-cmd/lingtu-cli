# 灵途拍剪接口操作

以[公开 OpenAPI](https://paijian.ailingtu.cn/docs/openapi.json)为准。以下 `lingtu` 代表检测到的 CLI；结构化结果可加 `--json`。

## 鉴权与定位

- 运行 `lingtu login --system paijian`，或从终端统一登录菜单勾选「灵途拍剪」。已有有效凭证时自动复用，缺少授权时打开账号中心确认设备，CLI 自动把拍剪凭证存到系统凭证库。
- 用 `lingtu auth status --system paijian --verify --json` 做只读身份核验。没有拍剪产品账号时，先在拍剪网站完成一次统一登录。已有 Key 可通过 `lingtu auth import --system paijian` 隐藏输入，自动化也可配置 `LINGTU_PAIJIAN_API_KEY`。密钥只留在凭证库或自动化环境。
- `lingtu paijian orgs` 查询工作区。`lingtu paijian projects ORG --query 项目名` 查询该工作区的既有项目。结果超过一页时用 `--page` 继续，取准确 ID。保持用户选定的项目，项目缺失时说明阻塞。
- 成功响应通过 `data` 返回。助手对用户汇报 HTTP 状态、业务错误码、请求 ID 和原计划状态即可。401/403 先核对应用授权、工作区角色及计划编辑权限。

## 创建草稿与更新内容

1. `lingtu paijian create ORG` 从标准输入读取 JSON，调用 `POST /api/orgs/{orgId}/publishing-plans`。示例字段如下。
   ```json
   {
     "projectId": "PROJECT_ID",
     "platforms": ["TikTok"],
     "deadline": "2026-12-10T10:00:00Z",
     "notes": "",
     "videoCount": 0,
     "imageTextCount": 3
   }
   ```
   `deadline` 用确认的当地时间和时区转换为 UTC 的 `Z` 时间。平台名用 OpenAPI 枚举值。图文组数量 1–100。用返回的 `plan.id` 作为后续唯一计划引用。
2. `lingtu paijian plan ORG PLAN` 读取草稿，确认项目、状态、`canEdit` 和图文组数。按 `position` 从小到大绑定 `kind=image` 的组与预览系列。续跑时复核原关联、已有文案和已有素材后再修改。
3. 对每组调用 `lingtu paijian document ORG GROUP`，将预览中的 `text` 写入 `group.documentText`。新版计划的 `text` 直接采用「发布内容」，购物车标题单独供发布者挂车时使用。正文上限 1,048,576 字符。公开披露按确认的文案写入；面向领取者的商品与操作说明可使用已确认的计划备注。备注上限 2,000 字符。
4. 核对图片仍与预览中的 SHA-256 一致，逐组按页码顺序逐张执行 `lingtu paijian upload ORG GROUP /path/01.jpg REQUEST_ID SHA256`。每个文件先在本地记录一个唯一 `requestId`，如 UUID，最长 64 字符。同一次上传续跑继续使用这个 ID。命令请求 `/publishing-groups/{id}/uploads`，将签名返回的全部 `fields` 和 JPEG 以 multipart POST 直传到 `uploadUrl`，返回 `fileId`。直传请求只包含签名字段和文件。
5. 收到成功直传回执后记录 `fileId`，执行 `lingtu paijian complete ORG FILE`，对应 `POST /publishing-files/{id}/complete`。逐页确认后再传下一页。记录服务端确认的组和文件 ID、大小和状态，最终以 `lingtu paijian group ORG GROUP` 回读核对。接口未公开图片排序字段，按页号串行上传并保留页号文件名。发现回读顺序与页号冲突时，在发布前核实领取端顺序。

## 已发布图文原位换图

先回读计划和内容组选中要换的原图片 ID。计划须仍在发布期，图文组须尚未领取、交付、回填或安排发布。预先记录原计划和组的令牌、待替换页位置、新图 SHA-256 与上传请求 ID。

- 上传签名接口 `POST /api/orgs/{orgId}/publishing-groups/{id}/uploads` 接收 `name`、`mime`、`size`、`requestId` 以及 `replaceFileId`。签名直传成功后调用 `POST /api/orgs/{orgId}/publishing-files/{id}/complete` 确认新文件。确认时原子切换该页。
- CLI 支持时使用 `lingtu paijian upload ORG GROUP /path/03.jpg REQUEST_ID SHA256 --replace-file OLD_FILE_ID`，再对返回的新文件 ID 执行 `lingtu paijian complete ORG FILE`。在旧版 CLI 上先查帮助确认参数可用。
- 回读原计划和内容组，核对新图片在原位置、其余页顺序一致、两个领取令牌一致。换图成功后沿用原链接。接口返回冲突时回读原状态，再决定是否另发并按组撤下旧版。

## 核验、发布与恢复

- 在项目私有工作区保留必要的续跑记录，例如 `.work/paijian/<本地引用>.json`。记录目标、预览、计划 ID、组与系列的对应、每页上传请求 ID、文件 ID 和阶段。每次远端写入前记录计划或文件意图，得到回执后更新。凭证和签名不写入记录。只读预览无需留下方案文件。
- 发布前用 `plan` 和 `group` 复查草稿，核对实际内容与确认的系列、图片、文案、平台和截止。文件必须在对应组中且已成功完成上传确认。新增、缺失或无法确认的素材先查清再发布。
- `lingtu paijian publish ORG PLAN --confirm` 调用 `POST /publishing-plans/{id}/publish`。然后用 `lingtu paijian plan ORG PLAN` 回读。状态为 `published` 且 `shareToken` 非空时，交付 `https://paijian.ailingtu.cn/share/plan/<URL 编码的 shareToken>`。同一计划已发布且有令牌时，复用其链接。
- 仅在已核对整个旧计划都应停用时，执行 `lingtu paijian stop ORG PLAN --confirm`，再回读状态为 `stopped`。该操作影响计划下全部图文组。
- 创建回执未知时，先用 `lingtu paijian plans ORG --project PROJECT_ID` 查询并核对创建意图、状态、时间和已知记录。只有唯一且可确认的计划才可绑定续跑。暂时查不到或有多个候选时保留未知状态。
- 上传签名或直传回执未知时，先通过 `group` 核对原文件记录。保留原请求和已返回的原文件 ID。直传失败时 CLI 以 `error.operation_id` 返回已登记的文件 ID。已直传且确认失败时，先回读确认状态，再对同一文件 ID 补做确认。OpenAPI 未承诺上传签名按 `requestId` 幂等，遇到无法确定的注册或传输结果时保留原记录，避免另建同名文件。发布回执未知时，查询原计划状态再决定后续动作。
