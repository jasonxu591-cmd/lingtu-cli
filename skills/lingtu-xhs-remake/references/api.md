# 灵途创作 CLI 约定

全部业务通过 Go CLI 的 inspiration 命令，来源 https://create.ailingtu.cn，系统标识 create；认证与工作区见 [认证](auth.md)。

## 参考资料

支持小红书完整笔记及 xhslink.com/xhslink.cn 分享链接，保留完整签名参数，只传 URL。统一任务类型仍是 tiktok，不传 xiaohongshu。

```sh
lingtu inspiration extract prepare 'https://xhslink.cn/a/原始短链' --request-id '<持久化UUID>' --max-credits 10 --json
lingtu inspiration extract submit 'https://xhslink.cn/a/原始短链' --request-id '<同一UUID>' --max-credits 10 --json
lingtu inspiration tasks wait '<ref>' --timeout 300s --json
lingtu inspiration tasks download '<ref>' --directory /absolute/work/reference --json
```

prepare 只本地建档，不联网或扣费。提取每条 10 算力，CLI 提交前核对工作区和实际计费预览，用户主动指定的更低上限不能提高。按用户提取要求直接执行，不设置人工预算或金额确认环节；maxCredits 为内部协议参数。保存返回的 ref、完整 result 元数据及原始页序；超时、未知结果只查询同一 ref，不换 UUID 重提。completed/captured 的完整 1–20 张图集可下载，含 imageCount=1 的完整单图笔记；imageCount 如有返回须与 images 数量一致。提取任务的 result.images 为按序的对象数组（id/url/width/height），生成任务通常为 URL 字符串数组；CLI 两种均兼容，不丢弃原始元数据。download 返回 files 与 task，原样保存 task.result.body/title/原作者/来源及正文段落，图片下载不替代正文保存；历史指标不当实时值。入库后直接生效，无需人工审核。videoUrl 非空或 materialType=VIDEO 表示视频；coverOnly=true 表示仅封面；图片缺失或 imageCount 与 images 数量不符表示图集不完整，按 CLI 的具体错误提示区分并停止，不自动再付费提取。CLI 不提供退款或延后结算能力；已扣费但不可用时保留 ref、task、billingState、chargedCredits 供平台核对，不承诺自动退款，不换 UUID 重提。下载无凭据，不覆盖，.img 须按真实格式读取或转换。明确提取后创作才继续生图；只提取不擅自生成。

## 本地素材

```sh
python3 scripts/lingtu_xhs_manifest.py --material /absolute/material --output /absolute/work/assets-manifest.json
```

脚本扫描路径、尺寸、哈希与重复项，不能替代实际看图。

## 上传、模型与提交

```sh
lingtu inspiration images models --json
lingtu inspiration images upload /absolute/material.jpg --json
lingtu inspiration images prepare --resolution 1K --request-file /absolute/work/page-01.json --request-id '<持久化UUID>' --max-credits '<目录单价>' --json
lingtu inspiration images submit --resolution 1K --request-file /absolute/work/page-01.json --request-id '<同一UUID>' --max-credits '<目录单价>' --json
lingtu inspiration tasks wait '<ref>' --timeout 300s --json
lingtu inspiration tasks download '<ref>' --directory /absolute/work/drafts/01 --json
```

上传返回 URL 可公开访问，先明确方案和素材用途，不上传明确私密素材。本页 JSON 包含 model、prompt、size、resolution、quality、n=1 及 image_urls（按参考角色顺序）；模型/规格及 priced_combinations 必须取自当次模型目录，不沿用其他业务供应商名称或尺寸。size 优先 3:4，模型不支持时说明。maxCredits 按目录价格及张数填写，不假定固定 30；prepare 只本地保存引用，不联网、不报价、不证明生成可用。

提交前持久化 UUID、完整请求和 ref。提交一次后超时或未知结果只查询原 ref，不换 UUID 自动重提。只在 task.state=completed 且 billingState=captured 时下载，保留 chargedCredits；待对账停止交付并请求平台核对。下载无业务凭据、不覆盖。下载结果为 .img，检查实际格式再做 JPG 转换，保留原图，不只修改扩展名。

接口依据：https://create.ailingtu.cn/docs/image-generation.md 与 https://create.ailingtu.cn/docs/content-extraction.md 。后端变化以实际模型目录与错误为准，不能绕过 CLI 调接口。


## 图片分辨率选择

用户未明确指定分辨率时固定使用 `1K`，图片 prepare/submit 命令必须显式传 `--resolution 1K`，请求 JSON 也写 1K。模型或所选比例/质量组合不支持 1K 时立即停止并说明原因，不自动切到 2K/4K、其他模型或最低可用分辨率。只有用户明确指定其他分辨率时，才在本次命令显式传对应 `--resolution`；旧请求 JSON、模型目录排序及画质修饰词都不视为用户选择。

CLI 图片分辨率规则（preview.38 起）：只认显式 `--resolution`；未传该参数时固定 1K，即使请求 JSON 写着 2K/4K 也以 1K 预览和提交。`images prepare`、`images submit`、`tasks submit --kind image` 均执行同一规则，不自动升档或重提。用户明确指定其他分辨率时，prepare 和 submit 必须重复传同一个 `--resolution`，不能仅靠 JSON 或 ref 保留选择。prepare 只在本地返回生效 input，不联网验证模型；预览/服务端拒绝 1K 时停止，不能为绕过错误改成 2K。原请求文件不被改写。

先用 `schema inspiration images submit --json` 检查是否包含 resolution 选项；旧 CLI 缺少该选项时，须在请求 JSON 明确写入目录支持的 `resolution: "1K"`，不能调用不存在的参数，也不把旧 CLI 宣称为已支持默认规则。
