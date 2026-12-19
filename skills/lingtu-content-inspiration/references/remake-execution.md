# 图文复刻：批量执行、逐页验收与交付

运行包内工具时使用实际 Skill 绝对路径。以下 `WORKFLOW` 指 `<Skill目录>/scripts/remake_workflow.py`，只是说明中的简写，不是已设置的环境变量。remake_workflow.py 维护本地档案与图片保存，不联网、不读 Key。remake_batch.py 通过已检查的 CLI 批量提交和查询，不自行读取 Key。所有业务调用用首次检查得到的 CLI 绝对路径，并始终带同一 --env（如使用开发环境）。

## 档案与方案

输出目录按用户明确指定 > 同任务已确认目录 > 当前可写工作区独立成品目录。内部档案独立存于用户工作区的 `.lingtu/inspiration/jobs/<任务名>/` 或用户指定目录，不写入 Skill 目录，也不嵌在交付目录中。内部目录应位于已忽略的位置；项目没有相应忽略规则时可用 ~/.lingtu/inspiration/jobs，不自动修改 Git 设置。新版本使用新档案；修改延续原引用，不随机重建任务。

真人佩戴页和 UGC 自拍页的 `prompt` 按 [真人佩戴与 UGC 自拍](remake-planning.md#真人佩戴与-ugc-自拍) 写清拍摄方式和商品上身关系。

plan.json 至少包含以下结构。示例只说明字段，实际文字与素材必须来自本次策划，不照抄：

```json
{
  "targetLanguage": "en",
  "targetMarket": null,
  "visualStyle": "手机实拍感",
  "referenceLanguage": {"value":"en","evidence":"实际图中文字为英语","confidence":"high"},
  "referenceMarket": {"value":null,"evidence":"无明确地域线索","confidence":"unknown"},
  "productLocks": ["以用户实际素材记录的 SKU、颜色、包装、配件"],
  "pages": [{
    "number": 1,
    "purpose": "封面传达与商品相关的问题",
    "text": "实际选定的目标语言短句",
    "prompt": "本页新增信息、主体、动作、景别、构图、光线、色彩与实拍质感",
    "productVisible": true,
    "references": [
      {"role":"layout","url":"https://公开参考图地址/reference.png"},
      {"role":"product","path":"/商品图的本地绝对路径/product.png"}
    ]
  }]
}
```

按[策划规则](remake-planning.md#视觉风格与关键细节用图)记录主风格，在封面或细节页填写单页 `visualStyle` 来覆盖。生成页通过每页 `prompt` 落实风格。

实拍原图直接做底图时，该页填写 `number`、`purpose`、`text` 和 `sourcePhoto`。`sourcePhoto` 使用本地实拍文件的绝对路径。需要裁切或留边时，填写本地处理版本的路径，并在素材分析中记录原图。实拍页可省略生成用的 `prompt` 和 `references`，与生成页使用同一套页序。

无叠字页填写 `text: ""` 和 `noOverlay: true`，验收原有商品印字并用 `{"blocks":[]}` 合成 JPG。纯场景等无商品页填写 `productVisible: false`，可以用 `references: []`；有商品露出的生成页仍须指定商品原图。

`layout` 只参考页面作用、摄影构图和色彩，`product` 锁定用户商品与身份；只有确需连续性时加入 `continuity`（优先用已通过页的原始底图），不能替代原商品素材。每个生成页只传相关参考，顺序就是 image_urls 顺序；生成页有商品露出时必须有 product 参考。每个生成页独立任务、n=1；用户未指定分辨率时固定 1K；模型不支持 1K 就停止，不自动改成 2K/4K、其他模型或最低可用规格。WORKFLOW request、CLI prepare 及批量 submit 都应显式传 --resolution 1K；只有用户明确指定其他分辨率时才在这三个阶段传同一指定值，不能依赖旧 JSON 中的规格；独立任务默认批量提交并发生成，不是等一页出图验收后再提交下一页。不把全组参考塞进所有页面，也不照搬旧接口的 model/size/nums 参数。

```sh
python3 WORKFLOW init --job <新内部目录> --output-dir <独立成品根目录> --plan-file <plan.json>
# 用户已要求生成/复刻时，记录本次创作范围；只要方案的请求不进入生成。
python3 WORKFLOW approve-plan --job <内部目录>
```

工具独占创建 job.json；目录可包含此前保存的素材清单、brief 与同一 plan.json，原档案不覆盖；job.json 使用 0600，保存每页 attempt、固定 UUID、请求文件、参考角色、内部算力上限、ref、实扣、下载路径与验收报告。`show --job` 可恢复且不会重写档案。`.workflow.lock` 是常驻文件，进程退出自动释放锁，文件存在不表示仍在运行，不能删除它。遇到并发提示等待原进程结束，不用 `rm` 清锁、不更换任务标识重提。

旧版 `.lock` 目录不能证明是否仍有旧脚本运行；先停止并确认旧脚本已经退出，再把旧目录重命名归档，保留原 job.json 与任务引用。不要自动删除锁、临时记录或输出，也不要申请会话内允许所有删除。写入中断的 `.record-*`、导出暂存及未完成交付目录保留以便排查；仅成功返回的 outputDir 算作已完成交付，清理另由用户决定。

## 本地素材上传

默认用本次提供的商品图。仅用于 `sourcePhoto` 的底图直接从本地读取。用作生成参考时，上例的本地商品图用 `role=product` 和绝对 `path`，已可供生成服务读取的商品图用 `role=product` 和 `url`。使用现有档案图片时，通过 `products images reference-url` 取得限时链接，并按 [档案参考指南](product-materials.md#将档案图片接入生成) 检查有效期及修订未提交页面。

首次需要上传时先用 `lingtu schema inspiration images upload --json` 确认命令存在。缺少时运行包内 setup_cli.py `--ensure --capability inspiration --require-command inspiration images upload`；安装源未发布则说明原因，不猜测旧接口或换用其他产品。

方案选定后，使用 `lingtu inspiration images upload <本地图片> --request-timeout 60s --json`，将 stdout 保存到内部 upload.json，再运行：

```sh
python3 WORKFLOW asset --job <内部目录> --path <原图片绝对路径> --response-file <upload.json>
```

上传前按 [仅本次使用](product-materials.md#仅本次使用) 核对素材用途与链接可访问范围。单张 10 MiB 内 JPEG/PNG/WebP 静态图，服务端按真实字节、尺寸和帧数验证。Key 只发业务 origin，不跟随重定向。

同一任务的相同素材优先复用已记录 URL。上传响应未知时保留现场，不自动重传；本地内容变更后不能沿用旧的上传记录。

## 逐页请求与后台提交参数

先对含 `sourcePhoto` 的页面运行 `attempt --page N`。返回 `next: compose` 后走本地排版与验收。混合图集仅为生成页准备请求，整套都是实拍原图时直接进入本地排版。

先运行 `images models --json`，核对固定 1K 与所选 model/size/quality 是否有已定价组合；没有则停止，不能自行升档。用户明确指定其他分辨率时才核对该指定规格。不要从示例推断可用模型或固定价格。

先为所有页面准备请求与内部算力参数。下列单页命令仅本地建档，不请求报价、不提交生成、不扣费；不要在此阶段插入逐页等待：

```sh
python3 WORKFLOW attempt --job <内部目录> --page 1
python3 WORKFLOW request --job <内部目录> --page 1 --model <目录模型> --size <目录比例> --resolution 1K --quality <目录质量>
# 使用 request 返回的 requestFile 和 requestId，不能另造 UUID。
lingtu inspiration images prepare --resolution 1K --request-file <requestFile> --request-id <requestId> --max-credits <本页内部上限> --json
python3 WORKFLOW prepare --job <内部目录> --page 1 --response-file <本页prepare.json>
```

工具补齐页面目的、商品特征和参考图分工。新档案的 `text` 只供本地叠字，`purpose` 和 `prompt` 只写页面作用和具体画面。生成完整自然的画面，无需留文字区，也不添加标题、字幕、贴纸文字或参考帖文字；商品本身有依据的包装印字、标识、刻字照常保留。

每页 n=1，按当次模型目录对应规格的折后单价填写内部 maxCredits。正式提交由服务端内部取得实时报价、校验上限并预占。用户要求生成/复刻即继续，不询问预算、不确认报价或金额。只有用户主动给出上限时才用 `authorize` 记录并遵守，包括前置提取、整套生成与返工；未指定时无需运行它。本地 prepare 不替代模型目录的价格检查，不创建远端报价草稿。

## 整套批量提交与查询（默认路径）

开始逐页 prepare 前先选择本次灵途代做工作区。用随包检查工具确认 CLI 支持 `inspiration images batches prepare`。把同一工作区中最多 20 个相互独立的已准备页面提交到一个服务端任务组。

```sh
python3 <Skill目录>/scripts/remake_batch.py submit --resolution 1K --job <内部目录> --cli <CLI绝对路径> --env <同一环境>
python3 <Skill目录>/scripts/remake_batch.py get --job <内部目录> --cli <CLI绝对路径> --env <同一环境>
# 只有用户明确继续原批次时，选择这一批的待提交页：
python3 <Skill目录>/scripts/remake_batch.py continue --job <内部目录> --cli <CLI绝对路径> --env <同一环境> --pages 2 3
```

`submit` 在发送前锁定本地页面、原请求和批次引用。服务端在提交前分配子任务 UUID。收到批次响应后按原始顺序核对页面提示词和算力上限，再将子任务引用写回原档案。批次显示 submitted 只表示提交，成品仍按子任务查询。默认分辨率为 1K；只有用户明确指定其他分辨率时才传 `--resolution`，且与每页已建档请求保持一致。

本地中断、超时或部分提交时先运行 `get`。再次执行 `submit` 会查询选中页面已绑定的原批次。只有用户明确要求继续，才运行 `continue`；服务端继续未接受项目。原批次查不到或存在待核对的结果时报告状态，保留引用及原输入。已经提交的旧版独立任务继续用 `get` 查询。只有明确选择逐页提交、且页面未进入任何服务端批次时才用 `--individual`。

`--concurrency` 控制子任务查询和下载；服务端生成的并发与排队由平台决定。每次 `get` 获取一轮快照，并立即下载保存已完成且已结算的底图。新档案返回 `originalPath` 和 `needsComposition`，合成之后的页面还会返回 `savedPath` 与 `imageSha256`。未提交页面保留原计划。依赖前一页成品的页面用 `--pages` 分批处理，取得真实成品后再修订尚未进入批次的依赖页，重新 request/prepare。

单页诊断可以用 `begin-submit --page N`。仅 action=submit 才运行 `tasks submit <ref> --kind image --request-file <原requestFile> --max-credits <本页上限>`；action=get 时查询原任务。旧的未提交报价通过 `attempt --revise-unsubmitted` 修订并重新准备。参考链接到期只修订还未进入提交边界的页面；已进入批次的页面保留原引用。

## 下载、本地叠字与看图验收

开始生图或实拍图本地排版前，用实际运行 Python 执行 `python3 -c "import PIL"`。缺少 Pillow 时在工作区现有虚拟环境中安装或新建虚拟环境，使用该环境的 Python 运行 `compose`。选用覆盖目标语言的本地字体。

批量脚本会立即保存已完成且已确认结算的底图。手动恢复单页时，用 `tasks download <ref> --directory <新的内部下载目录> --json` 下载，再用 `files --job <内部目录> --page 1 --response-file <download.json>` 关联原文件。下载失败沿用原 ref 恢复，已保存的页先处理。

看过每页底图后，从该页 `text` 拆出文字块。根据实际构图选位置，文字直接叠在照片上，优先避开主体。背景影响可读性时可加细描边。实拍细节页对照原图核对标注指向、形状和颜色。把以下格式的排版 JSON 存在任务档案中，替换为本页真实文案和已确认的字体绝对路径：

```json
{
  "font": "/本地字体的绝对路径/适合目标语言的字体.ttf",
  "blocks": [
    {"text": "标题第一行\n标题第二行", "box": [0.08, 0.12, 0.84, 0.25],
     "size": 56, "align": "left", "color": "#FFFFFF", "strokeWidth": 2}
  ]
}
```

`box` 是按实际图宽高归一化的左、上、宽、高，`size` 与可选的 `strokeWidth` 是像素值。文字用显式换行，可加多个文字块。默认左对齐、白字、无描边；可设 `strokeColor`，也可按块覆盖 `font` 和 `fontIndex`。合成时会检查文字是否超出区域，按原图尺寸写入内部档案的 `待验收/`。

```sh
python3 WORKFLOW compose --job <内部目录> --page 1 --layout-file <本页排版.json>
```

打开 `compose` 返回的 `savedPath`，检查原尺寸和手机缩略图，再执行 `review --job <内部目录> --page 1 --report-file <本页report.json>`。报告须带本次看过的合成图的 `imageSha256`，用合成命令返回的值替换下例：

```json
{
  "imageSha256": "<本次合成图的 imageSha256>",
  "decision": "pass",
  "checks": {
    "text_correct": true,
    "product_consistent": true,
    "language_correct": true,
    "mobile_readable": true,
    "narrative_fulfilled": true,
    "reference_identity_removed": true,
    "facts_supported": true
  },
  "notes": "根据实际查看记录结论；没有看图不能填写通过"
}
```

检查文字逐字正确、无多余字/水印/昵称、商品 SKU 与包装一致、语言和用户覆盖正确、手机可读、符合本页内容作用、无照抄身份或虚构事实。没有视觉能力或图片无法打开时说明未验收，不填全 true。

文案、字号、换行、位置或对比度有问题时，修订排版文件后对同一页再次执行 `compose`，查看并重新验收新图。只有底图本身有关键错误才考虑重新生图：对已合成的问题页提交 `decision=rework` 报告，记录具体问题。实拍底图需要替换时，在修订方案中填写可核对的新 `sourcePhoto`。用 `attempt --page 1 --reason <原因> --revision-file <revision.json>` 建立修订记录，再按新底图来源继续。默认每页最多两次生成返工，遵守用户主动指定的限制。合格页复用。

更新前已经建档的任务继续沿用原请求和原验收方式。新档案自动启用本地叠字。

## 交付

底图和待验收合成图保存在内部档案。整套通过后，把已验收合成图原样写入指定交付目录。

先检查全组页序、封面承诺兑现、商品与画面连续性。每套 `发布计划.md` 只写以下两节，按此顺序使用二级标题。字段名用中文，填写的购物车标题、正文和标签使用本次目标语言。

```markdown
## 购物车标题
<购物车里展示的短商品名>

## 发布内容
<可直接发布的正文>
<#相关标签>
```

无需挂车时购物车标题留空。发布文案使用已核实的商品信息，最多选五个相关标签。页序以 JPG 编号为准，策划与来源记录留在内部档案。

```sh
python3 WORKFLOW deliver --job <内部目录> --publication-file <内部发布计划.md> --name <系列名> --date <用户时区的YYYY-MM-DD>
```

所有页面通过才交付。工具校验验收图的文件指纹，并在成品根目录创建 `YYYY-MM-DD-系列名-NN/`，仅包含按页编号 JPG 和一份发布计划.md。序号避让已有目录，不覆盖旧成品；参考、草稿、提示词、请求、任务号和失败报告只留内部档案。

优先展示成品目录绝对路径、图片及简短验收结论；不把内部档案混作交付物。部分完成不能标记整套完成。此流程仅按上述约定管理本人的产品档案，不自动投稿、不操作无关私有素材库、不发布、不监控数据；本地档案不是平台素材库。

对本次使用的未归档商品原图，交付时简短提供「保存为产品档案」选项。仅在用户明确要求时按 [商品图档案指南](product-materials.md#保存为产品档案) 执行，交付无需等待选择。
