# 商品图的本次使用与产品档案

先实际看图，确认哪些是用户的商品原图，哪些是案例、版式、人物或场景参考。

## 仅本次使用

默认直接采用本次提供的商品图，跳过产品档案的查询、匹配、创建和写入，无需用户先选择是否建档。策划阶段保留原图和本地素材分析。用户明确指定从已有档案取图时，按名称或 ID 核对后读取选中的图片，并使用 [档案限时参考链接](#将档案图片接入生成)。

进入生成阶段时，已可供生成服务读取的 HTTPS 商品图直接使用。本地图片按 [素材上传流程](remake-execution.md#本地素材上传) 调用 `inspiration images upload`，供本次任务读取。该接口返回可公开访问的链接。上传前说明链接的可访问性，按用户对素材公开用途的授权使用。素材明确私密或未获准使用公开链接时，可使用用户允许的替代素材或指定的档案图片。「仅本次使用」指产品档案的保存选择，上传接口未提供链接到期或删除保证。

## 保存为产品档案

仅在用户明确要求时执行。用户主动要求先存档可直接处理。交付后选择保存时，使用原商品素材和已核实的产品信息。只保存用户选择且有权归档的商品原图。案例图、其他参考、生成成品和公开上传链接保留在各自的任务记录中。

### 确认产品归属

- 用户指定已有产品 ID 时读取详情核对；指定产品名称时先读本人产品列表，明确匹配才复用。同名但 SKU/包装不同、多个候选或新旧款混淆时简短请用户选择，不擅自合并。
- 没有指定时，查看图片外观、包装文字与现有产品，给出有依据的建议，例如“看起来是这款随行杯，建议归到已有的随行杯产品”。只有明确匹配才自动复用；推测的品牌、型号、功效不写成事实。
- 用户已要求保存且没有匹配项时新建。类别清楚时用可辨认的通用名称。不确定型号但不影响归档时用“待确认产品－蓝色瓶装”等中性暂名，说明识别待确认，无需阻断本地素材分析与策划。用户后续纠正时以用户为准，不自行调用未提供的修改命令。
- 多张同一商品的不同视角归入同一产品；明显不同商品分别建档，组合装与独立商品无法判断时再询问。只保存可见事实和用户提供的信息，不生成虚构卖点。

### CLI 准备与私有归档

先确认新命令存在；使用本 Skill 的实际安装目录与首次检测得到的 CLI 绝对路径：

```sh
lingtu schema inspiration products images upload --json
# 缺少命令时才执行；发布版本仍缺命令则说明尚未可用，不无限升级。
python3 <Skill目录>/scripts/setup_cli.py --ensure --capability inspiration --require-command inspiration products images upload
```

以下命令复用灵途创作的现有登录和系统凭证库，不读取凭证内容、不索取明文 Key、不改用 Cookie。非生产须显式配置 origin，所有命令带同一 `--env development`；localhost 文档链接不是授权使用生产凭证。

```sh
lingtu inspiration products list --json
lingtu inspiration products get <product-id> --json
# 没有匹配产品时：
lingtu inspiration products create --name '<产品名称或中性暂名>' --json
# 使用创建返回的 data.id 或已核对的 product.id，逐张上传：
lingtu inspiration products images upload <product-id> <本地图片绝对路径> --request-timeout 60s --json
lingtu inspiration products get <product-id> --json
```

创建可选 `--description`、`--audience`、`--selling-points`，仅填已有依据的内容；自动建立初始 Markdown 文档。列表含 `items` 与 `storage`，详情含 `product`、`document`、`images`、`storage`。图片上传返回 `id`、`title`、`imageUrl`、`uploadedBy`、`uploadedAt`；最终重新读取详情确认图片确已关联，不能只凭调用开始就报告归档成功。

JPEG/PNG/WebP，每张不超过 10 MiB；其他格式先真实转换。保存到内部任务目录的 product-materials.json：环境、origin、产品 ID/名称、识别依据与待确认项、每张本地路径及 SHA-256、materialId、私有 imageUrl、后续生成用 referenceUrl、expiresIn 与 expiresAt（尚无则为空）。同一任务恢复先核对已有记录及产品详情，不重复创建或上传；文件内容变更不能沿用原映射。该文件是内部素材映射，不修改 remake_workflow.py 的 job.json 结构。

创建和图片上传均无幂等去重。超时、断连或无效响应后分别用 list/get 核对，不自动重放；不能确认归属或是否上传成功时报告待核对。容量不足（413）保留已有产品和成功图片，说明存储空间不足，不自动删除、归档或改用公开上传绕过。归档产品停止文件读写。产品操作不消耗 Agent 次数或共享算力，文档和图片占用会员存储，不能说成不占资源。

## 读取或更新现有档案

```sh
lingtu inspiration products document get <product-id>
lingtu inspiration products document save <product-id> --file <本地Markdown> --revision <文档版本> --json
lingtu inspiration products images download <product-id> <material-id> --output <本地目标路径> --json
```

保存提交全文。只在用户要求保存或更新档案时调用，从最新产品详情读取 `document.revision`；409 时重读并核对，再决定如何合并或保存。下载使用详情中的素材 ID，CLI 在已配置的灵途创作地址完成鉴权并保存原图。私有下载结果按用户本次素材授权使用，生成通常直接用临时参考链接。

## 将档案图片接入生成

产品 `imageUrl` 是 `/api/products/<id>/images/<materialId>` 形式的私有地址，需要认证。即使拼成完整 HTTPS URL 也不能放入 `image_urls`，不能把 Bearer Key 拼进 URL 或交给生图服务。

本次选用档案图片时，在生成前取得该图片的限时链接：

```sh
lingtu inspiration products images reference-url <product-id> <material-id> --json
```

接口为 `POST /api/products/{id}/images/{materialId}/reference-url`，无需请求体，不接受存储路径、有效期或 ACL 参数。返回 `data.url`、`data.expiresIn=3600`、`data.expiresAt`。`data.url` 可直接用于生图 `image_urls`，模型读取无需 Cookie 或 API Key；原图 ACL 保持私有，不增加存储用量、不消耗 Agent 次数或共享算力。

在 product-materials.json 中保存 materialId 与有效期映射，内部文件使用 0600；限时链接不是长期产品图片地址，不写入产品正文或成品发布计划，也不向用户展示完整签名参数。链接持有者在有效期内可读，归档产品或撤销 Key 不会立即撤销已签发链接，已下载副本不能撤回。用户允许素材用于本次 AI 参考即可继续，不再要求允许永久公开；用户明确禁止给外部模型读取时只归档、不签发或生成。

逐页 plan.json 的商品参考使用 `{"role":"product","url":"<实际返回的限时链接>"}`；`layout` 仍是案例版式参考。同一轮相关页面可共用仍有效的链接；有本地素材时保留路径和内容指纹用于追溯，但不再用 WORKFLOW asset 绑定临时链接为长期本地上传记录。只有远端产品图片、没有本地副本也能通过产品/图片 ID 直接取得参考链接；实际看图分析可使用此链接，下载时不附带业务 Key。

在每次 AI 调用前按需申请，先取得新链接再准备逐页 request/prepare，提交前检查参考链接 expiresAt，给排队及模型抓图留足有效时间。不要将 1 小时当作任务完成保证。链接过期或需要刷新时：

- 从未提交的页面：重新取得链接，将完整页面结构中的 product 参考 URL 更新到 revision.json，用 `WORKFLOW attempt --revise-unsubmitted --reason '更新产品参考临时链接' --revision-file <revision.json>`，然后重新 request/prepare，并遵守用户主动指定的限制。不是只改 plan.json 或请求文件：本地档案已绑定原请求。按 [执行指南](remake-execution.md) 保留旧档案；仍未提交的页面一起准备、批量执行。
- 已提交、超时或结果未知的页面：先用原 ref 查询，不因 URL 过期刷新请求或自动重提。明确失败且已释放后，才在本次创作范围及返工次数内处理后续任务。
- 签发失败或返回无效链接：停止该页生成，按实际权限/归档状态处理，不自动改用公开图床或重复上传。缺少命令时，用包内 setup_cli.py 检查 `--require-command inspiration products images reference-url`；发布版本仍不支持就说明尚未可用。

按实际结果记录产品创建、图片归档、限时链接签发及生成状态。后续选择保存本次商品图时，使用本地原图通过 `products images upload` 写入私有档案。
