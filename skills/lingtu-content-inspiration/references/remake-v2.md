# 首图优先的批量复刻

用于用户明确要先试做、筛选首图再续写的批量任务。为本批选定稳定的本地资产目录和交付位置，续跑沿用原目录和 ID。用实际 Skill 路径调用：

```sh
python3 <Skill目录>/scripts/remake_v2.py <命令> --root <资产根目录> --input <本次输入.json>
```

`--input` 内容中的文件路径使用绝对路径。固定根目录与各 ID 后再继续原任务。数据分为 `patterns`、`products`、`covers`、`works`、`jobs`、`previews`；不要放入 Skill 代码目录。用户交付按项目规则选择输出目录。无需看板。用本地档案查询生产状态。先按[逐页执行指南](remake-execution.md)检查运行脚本的 Python 已安装 Pillow。

## 1. 提取范式

简版范式正文只有 `name`、`pages`、`direction`。每页用一个简短角色描述作用。优先复用钩子、场景、共鸣、痛点、卖点、对比、证明、教程、清单、种草、转化，确有需要可提出新角色。具体文案、提示词、构图和商品出镜安排在生产时按目标商品确定。

```json
{
  "id": "sun-shade-selfie-wearable",
  "version": "v1",
  "spec": {
    "name": "场景种草型",
    "pages": ["钩子", "种草", "证明"],
    "direction": "从夏日场景引出商品，再用实拍证明一项卖点。"
  },
  "pageSequenceSource": "suggested",
  "source": {"origin": "来源图文或归档链接", "images": ["/absolute/reference.jpg"]}
}
```

用 `extract` 保存。单张图的已观察角色记为 `observed_page`，只填一个角色。完整图文按原帖页序提供素材和角色，记为 `observed_post`。从首图推演的后续页另存为 `suggested`。脚本在本地保留来源图，只有确需用于生成且获准使用的图片才作为生成参考。原帖查找见[案例读取](case-access.md)与[平台提取](creation.md)。老任务可以继续沿用含 `coverPrompt`、`structure` 和 `followupPrompts` 的既有范式记录。

`lifecycle` 用 `id`、`version`、`state` 记录人工决定。状态对应 `draft` 草稿、`testing` 测试中、`enabled` 已启用、`disabled` 已停用。

## 2. 商品首图池

首图候选和续写页生成可见的真人风格人脸时，按[人脸真实感](remake-planning.md#人脸真实感)编写各自的 `prompt` 并逐页质检。

逐张看商品实拍，按[商品素材规则](product-materials.md)整理事实与素材。`product` 接收 `id`、`version`、`name`、`facts[]`、`locks[]`、原图绝对路径 `images[]`，可另附证明素材 `evidence[]`，逐张填写 `path`、其能支持的 `claim` 和 `source`。命令返回已归档原图和证明素材的位置。这里的商品档案只保存在本地，用于记录本批素材和指纹。商品图默认仅本次使用。生成参考和可选云端存档按[商品图指南](product-materials.md)处理。

`covers` 接收 `batch`、`product`、`productVersion`、`patterns[]`、`targetLanguage`（默认 en）、可选 `study` 与 `test`。均分模式传 `total`，指定模式给每个范式传 `count`。每个范式同时给出 `id`、`version` 和按分配数量策划的 `variants[]`，每项含 `idea`、`purpose`、最终 `text`、画面 `prompt`。简版范式的候选要明确 `productVisible`。无商品首图用 `false`，可省略 `productImages` 或填 `[]`，生成请求也没有商品参考和商品外观信息。首图无需叠字时 `text` 填空字符串。首图出商品时可用 `productImages` 指定 `product` 返回的本地原图路径，省略则用第一张。确有使用参考首图的权利且版式需要视觉参考时，可设 `usePatternCover`，成品首图使用本次新生成图。

按下节生成并逐张收集。给用户展示已通过逐页质检的候选和候选编号。候选未出齐时说明实际进度。出完后结束首图阶段。`select` 接收 `batch`、`candidates[]`、`decision`（`confirmed`、`rejected`、`unselected`）和可选 `reason`，根据客户的实际决定记录。确认后锁定该首图。`screen` 以 `batch` 和可选 `candidates[]` 记录用户已完成筛选、未点选的候选。不要把尚未查看的候选计入认可率。

## 3. 续写与逐页执行

人工确认和启动作品分别执行。`start` 接收 `id`（作品 ID）、`batch`、`candidate`、`name`、`total`（含首图）、`outline[]`、`outputDir`、`date`（用户所在地的交付日期）。根据已确认首图、范式和商品资料先定整体大纲。每页用从 1 开始的 `number`、`purpose`，后续页填写 `text`，生成页另填 `prompt`。简版范式的大纲继承页面角色并核对顺序。可用 `productImages[]` 选取商品原图，用 `previous[]` 指定需要的前序页。测试作品的正式交付目录须位于 `test-deliveries/` 下，正式生产默认人工验收。仅当用户明确委托自动验收时设置 `policy: "automatic"`，整套 AI 质检仍须通过。

证明页优先用真实素材。用 `evidenceClaim` 选中能支持该卖点的实拍。只有一份证明素材时，「证明」页可直接沿用。多份同类素材时用 `sourcePhoto` 指定已归档的图片路径。`sourcePhoto` 也可用于其他需要直接排版的实拍页。实拍页用原图本地排版，缺对应证据时用可核实的资料说明，生成图里的演示结果、评价或功效不作真实证明。

每张图执行以下操作，封面用 `{"batch":"…","candidate":"c001"}` 定位，续写用 `{"id":"…","page":2}` 定位：

1. `stage` 建立或恢复页面档案，返回 `job`、参考职责和 `mode`。生成页的旧执行器内部页码为 1，成品页码由 V2 记录。实拍页的 `mode` 为 `source-photo`，直接执行本地 `compose` 和 `review`，然后 `collect`。
2. 按现有 [CLI 工作区、模型目录和计费规则](creation.md#工作区与计费预览)准备出图。给 `prepare` 传定位字段和 `cli`（绝对路径）、`env`（默认 production）、`model`、`size`、`quality`、`resolution`（显式传 1K，除非用户指定其他分辨率）、单张 `maxCredits`，以及按 `stage` 返回的本地参考文件路径映射的 `bindings`。没有参考图时传空对象。每个绑定包含实际 `url`，保留可获取的 `expiresAt` 与 `mediaId`。商品图按[仅本次使用](product-materials.md#仅本次使用)取得可用链接。选用已有云端档案图片时用限时参考链接。其他本地参考（包括选定首图和前序页）仅在用户已授权公开用途时按[素材上传流程](remake-execution.md#本地素材上传)取得可公开访问的链接。若用户主动提出总上限，把首图、续写、返工和原任务尚未结算的占用一并计入。
3. 用 `render` 批量提交或查询。输入 `items[]`（多个已准备页面的定位字段）、`operation`（`submit`、`get` 或明确续跑的 `continue`）、`cli` 绝对路径，可选 `env` 和 `parallel`（默认 4）。需要查看单页原始诊断时，用[现有批量执行工具](remake-execution.md)针对对应 `job` 查询。提交不明先查询原任务。明确失败并结算取消后，可由旧执行器在同一 job 创建新的 attempt，再运行 V2 `prepare`。已准备但未提交且链接到期时，用旧执行器 `attempt --revise-unsubmitted --revision-file`，修订文件使用该 job 的第 1 页 spec，注明原因后刷新绑定。批次边界已记录的任务查询原批次。
4. 保存底图，实际看图后用旧执行器 `compose`、`review` 做本地叠字和 AI 逐页质检，无字页用 `{"blocks":[]}`。底图问题只返工本张，叠字问题只改排版。通过后执行 `collect`，记录结果、指纹、质检、生成信息或实拍卖点与来源。V2 状态用 `show` 查询，待复核前序页须先复核。

## 4. 整套质检、返工与交付

- 用 `show` 取得作品 `revision`、图片指纹数组 `images` 和各页位置。逐张看实际图，再检查整套是否兑现首图承诺、商品真实、视觉一致、叙事连贯及事实有依据。向 `suite-review` 提交 `id`、`revision`、`images`、`decision`（`pass` 或 `rework`）、`notes` 及布尔 `checks`，字段为 `cover_promise`、`product_consistent`、`visual_consistent`、`narrative_coherent`、`facts_supported`。
- `preview` 用 `id` 导出待人工验收图片。人工完成验收后，`accept` 用 `works[]` 批量提交，每项含 `id`、`revision`、`images` 和 `decision`。驳回填写 `pages[]` 和 `reason`；包含首图时该作品终止，换图需重新确认并新建。
- `rework`、`retain`、`rollback` 输入 `id`、`pages[]`、`reason`。返工可用 `edits` 按页码覆盖构图、叠字或素材选择，页面职责沿用全局大纲。回退另外传 `versions`，以页码对应历史版本号。保留待复核页需要先实际看图，注明理由。变更后的全组要重新质检和验收。
- `deliver` 输入 `id` 和 `publication`（待发布计划 Markdown 的绝对路径），沿用已有交付格式。正式交付必须使用本流程的 `deliver`，它会核对验收版本和图片指纹。
- `metrics` 用 `study` 汇总已筛选首图的认可率、完整作品的验收率、可核实的单套交付算力、人工干预和提交次数。核对未知结算数。技术试验和后续业务测试分别用不同的 study ID。

### 旧批次安全恢复

升级到 CLI preview.63 或更高版本，使用原机、原账号、原工作区和原任务目录。先按原 items 用 render 的 get 查询，对照已完成文件和历史记录排除已出图、已扣费及其他已提交尝试。用户授权继续生成后，只对未完成的原单页 items 执行 render，operation 设为 recover。不要重建批次、删除 started 或替换原图链接。recover 先核对原档，未找到批次时只补登记，核对子任务和预算后才继续生成。发现记录冲突、缺少原档、已冻结或结果不明时停止并核对。独立 CLI 的 images batches recover 只查询或补登记，不启动出图。

遇到 1000 字符限制时服务端会精简重复的整套大纲等辅助说明，保留原档、单页要求与商品约束。仍超限时查看进度卡片中的具体原因，不要重复提交。
