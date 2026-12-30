# 图片创作：灵途创作

图片从 `items[].priced_combinations[]` 按规格读取 `priceCreditsPerImage`，单位为算力/张。默认单价对应当前工作区的 `memberPrices[plan]`，不再打折。

来源固定 create / https://create.ailingtu.cn，使用 inspiration 命令，不使用 content image 或灵途 AI 图片偏好。业务请求统一走 Go CLI。

```sh
lingtu inspiration images models --json
lingtu workspace current --json
lingtu inspiration images upload /absolute/product.jpg --json
lingtu inspiration images prepare --resolution 1K --request-file /absolute/work/image.json --request-id '<持久化UUID>' --max-credits '<目录总价>' --json
lingtu inspiration images submit --resolution 1K --request-file /absolute/work/image.json --request-id '<同一UUID>' --max-credits '<目录总价>' --json
lingtu inspiration tasks wait '<ref>' --timeout 300s --json
lingtu inspiration tasks download '<ref>' --directory /absolute/work/results --json
```

models 返回实时模型、参考图限制、priced_combinations。内部按目录和数量计算 maxCredits，不询问或确认金额；用户主动指定上限必须遵守。prepare 只本地建档，不联网、不报价；提交前保存 UUID、完整请求，提交结果保存 ref。CLI 自动预览工作区、余额与计价后单次提交，费用不足或权限缺失时按实际问题处理，不换来源或工作区。

image.json 示例中的占位值必须替换为目录返回的真实规格：

```json
{
  "model": "目录中的模型",
  "prompt": "本次商品画面及文案",
  "size": "目录支持的比例",
  "resolution": "1K",
  "quality": "目录中的质量",
  "n": 1,
  "image_urls": ["素材上传返回的公开HTTPS地址"]
}
```

本地参考图先上传，保持顺序；明确素材用途，不上传明确私密图片。已有灵途创作私有产品图片须先通过 inspiration products images reference-url 获取限时参考 URL，不能把私有 imageUrl 直接传给模型。默认只生成一个结果，用户需要多张时遵守模型 n 限制并计算总价，不擅自增加变体或返工。仅确认服务端明确失败后，才按用户意图决定返工；超时、断网、未知结果只查询原 ref，不换 UUID 重提。

completed 且 billingState=captured 后下载。reconciliation_required 停止交付并请平台核对。下载目录先创建，结果 .img 按真实格式查看，转换 JPG 时实际转码，保留原始图。下载失败只恢复下载，不新建付费任务。图片完成不等于发布，不自动投稿。


## 图片分辨率选择

用户未明确指定分辨率时固定使用 `1K`，图片 prepare/submit 命令必须显式传 `--resolution 1K`，请求 JSON 也写 1K。模型或所选比例/质量组合不支持 1K 时立即停止并说明原因，不自动切到 2K/4K、其他模型或最低可用分辨率。只有用户明确指定其他分辨率时，才在本次命令显式传对应 `--resolution`；旧请求 JSON、模型目录排序及画质修饰词都不视为用户选择。

CLI 图片分辨率规则（preview.38 起）：只认显式 `--resolution`；未传该参数时固定 1K，即使请求 JSON 写着 2K/4K 也以 1K 预览和提交。`images prepare`、`images submit`、`tasks submit --kind image` 均执行同一规则，不自动升档或重提。用户明确指定其他分辨率时，prepare 和 submit 必须重复传同一个 `--resolution`，不能仅靠 JSON 或 ref 保留选择。prepare 只在本地返回生效 input，不联网验证模型；预览/服务端拒绝 1K 时停止，不能为绕过错误改成 2K。原请求文件不被改写。

先用 `schema inspiration images submit --json` 检查是否包含 resolution 选项；旧 CLI 缺少该选项时，须在请求 JSON 明确写入目录支持的 `resolution: "1K"`，不能调用不存在的参数，也不把旧 CLI 宣称为已支持默认规则。
