# 视频创作：灵途创作

普通指定模型的视频从 `videos[].prices[]` 读取价格。按条计费时使用 `pricePerVideo`，按秒计费时使用 `pricePerSecond`。若提供 `durationPrices`，优先使用 `durationPrices[秒数][plan]` 的整条总价。参考视频单价为 `referencePricePerSecond`，完整参考价表见 `referenceMemberPrices`。默认单价对应当前工作区的 `memberPrices[plan]`，不再打折。

来源 create / https://create.ailingtu.cn。协议依据 [视频生成指南](https://create.ailingtu.cn/docs/video-generation.md) 与 [OpenAPI](https://create.ailingtu.cn/docs/openapi.json)。视频生成用 inspiration videos。

```sh
lingtu inspiration videos models --json
lingtu workspace current --json
lingtu inspiration images upload /absolute/product.jpg --json
lingtu inspiration videos upload /absolute/motion.mp4 --kind video --json
lingtu inspiration videos upload /absolute/voice.mp3 --kind audio --json
lingtu inspiration videos prepare --request-file /absolute/work/video.json --request-id '<持久化UUID>' --max-credits '<内部算力上限>' --json
lingtu inspiration videos submit --request-file /absolute/work/video.json --request-id '<同一UUID>' --max-credits '<同一上限>' --json
lingtu inspiration tasks wait '<ref>' --timeout 30m --json
lingtu inspiration tasks download '<ref>' --directory /absolute/work/results --json
```

## 按整条费用比价

用户只看一种计费方式时，用以下命令筛选。第二条示例同时限制标准档。两个筛选参数都只用于查目录，按条版没有独立的 routingTier。

```sh
lingtu inspiration videos models --billing-basis per_video --json
lingtu inspiration videos models --billing-basis per_second --price-tier balanced --json
```

用户要求省钱时，按以下顺序操作。

1. 在当前工作区运行一次 `lingtu inspiration videos models --json`，保留同一份目录的两种报价。用户限定价格档位时加 `--price-tier`。用户指定 Auto 或分流模型时沿用下文预估流程，不擅自改为普通模型。只要求比价时不提交任务。
2. 按用户指定的模型或版本、生成模式、比例、分辨率、时长、声音和实际参考素材筛选，检查 `durationOptions`、时长上下限和输入限制。不得为了降价缩短视频、降画质或删素材。按规格的 `billingBasis` 区分计费方式，字段省略时仅凭唯一存在的单价字段识别。跳过未知、冲突或缺价规格。
3. 对同一条视频按当前 `plan` 计算总算力，使用十进制金额，不重复打折。按条取 `pricePerVideo` 一次。按秒有 `durationPrices` 时取 `durationPrices[秒数][plan]`，缺该项就跳过。以上两种均不另加参考费用。普通纯输出按秒价乘输出秒数。带参考视频时先核对适用的 `referenceTotals` 或参考费率和计费时长，参考音频按下文规则计入。无法确定整条价的规格不参与排名，不能拿秒价、自动时长 -1 或默认对比时长代替总价。
4. 排除超过用户上限的候选，分别找出两种计费方式中满足条件的最低整条价，优先推荐总价较低的模型，列明模型、计费方式和每条算力。同价时优先用户偏好。仅一类有有效报价时说明比较范围，两类均没有时说明原因并停止。用户要求生成时只提交选中的一个模型，普通模型省略 `routingTier`，以选定整条报价作为 `--max-credits`。改参数或工作区后重新比价。

例如，假设同规格按条 84.5 算力，按秒 9 算力且无额外费用。10 秒选按条（84.5 低于 90），5 秒选按秒（45 低于 84.5）。若 10 秒会员总价表给出 80，则选按秒。示例价格不能用于真实任务。

## Auto 视频选模

用户指定 Auto 或要求按档位选模时，先运行 `lingtu schema inspiration videos routing preview --json` 检查支持情况。固定模型的普通请求仍可省略 `routingTier`，使用 `videos models` 查价。

| 档位 | 图片和视频目录 --price-tier | 选模 --tier 与 routingTier | Auto model |
| --- | --- | --- | --- |
| 经济档 | economy | cost | smart-cost |
| 标准档 | balanced | balanced | smart-balanced |
| 旗舰档 | quality | performance | smart-performance |

```sh
lingtu inspiration videos routing models --json
lingtu inspiration videos routing options --tier balanced --json
lingtu inspiration videos routing preview --request-file video.json --json
```

只选择 `available=true` 且支持该档的模型。按同一规格行匹配模式、素材限制、分辨率、比例和 `duration.values` 中的固定正整数秒数。档内指定模型时用公开模型 ID 替代 smart-*，保留 routingTier。以下为标准档 video.json 示例，使用前核对实时规格。

```json
{"model":"smart-balanced","routingTier":"balanced","prompt":"海浪拍打礁石","resolution":"720P","ratio":"9:16","duration":5,"audio":true}
```

仅当 Auto 当前规格所有可用模型的 `audio_values` 都为空且接受默认声音时，同时传 `audio=true` 和 `useModelAudio=true`。其他情况省略 useModelAudio。指定静音传 `audio=false`，没有支持静音的规格就停止。

选模预估使用独立 UUID 和零上限，不建任务、不预占。读取 `data.selected` 和已含会员折扣的 `data.priceCredits`，无需再加参考素材费用。用预估金额作提交上限，超出用户上限则停止。保留原 Auto input，另存正式 UUID，沿用 videos prepare 和 submit。切换工作区或修改参数后重新预估。预估不锁价，提交时服务端重算并锁定当次选中的模型。模型不可用时重新核对规格，提交结果未知时只查询原任务。

## 普通模型查价

先检查 schema inspiration videos，当前版本没有命令则按升级流程处理；未发布时说明限制，不回退其他来源。models 返回 videos 目录，按 model、ratios、resolutions、inputTypes、时长及计价选择，默认一个视频，不固定旧来源模型或 480x854。用户选择优先；无适用规格或价格缺失时停止，不猜价格。内部有 durationPrices 时按所选秒数和会员档位的整条预占填写，否则按模型目录单价、时长及计价条件填写 maxCredits（正数且最多一位小数）；不询问预算或确认报价，用户主动指定的上限仍须遵守。正式价格与会员折扣由服务端校验，提交时预占、完成按实际费用结算并释放差额。

## 通用提交流程

提交前保存 UUID、完整 input 和 maxCredits；prepare 仅本地建档，不上传、不联网、不扣费。prepare 后也可用 inspiration tasks submit <ref> --kind video --request-file <原input文件> --max-credits <原上限>。两个 submit 入口均先调用 `POST /api/agent/creation/preview`。预览不创建任务、不冻结、不扣费。CLI 校验工作区、余额和算力上限，通过后自动用相同请求体发送一次 `POST /api/agent/creation/tasks`。预览失败即停止，不绕过预览，不自动调整上限。提交超时、断连或结果未知时保留原 ref，用 tasks get/wait 恢复，不能换 UUID、模型或来源重提。

使用 `--json` 时，stderr 的 `billing_preview` 事件包含 `data.organizationId`、`organizationName`、`availableCredits` 和 `estimatedCredits`。提交成功后 stdout 的 `data.task.billingPreview` 也保留本次预览。预估已含会员折扣，不重复打折。预览不锁价，提交时核对 `priceCredits`，最终实扣以结算后的 `chargedCredits` 为准。

video.json 示例（占位值必须换为目录支持的值）：

```json
{
  "model": "目录模型",
  "prompt": "商品身份、场景、动作、运镜与声音要求",
  "resolution": "目录分辨率",
  "ratio": "9:16",
  "duration": 10,
  "audio": true,
  "mediaIds": ["本工作区图片上传返回的id"],
  "referenceImages": true,
  "referenceVideoFileIds": [],
  "referenceAudioFileIds": []
}
```

首尾帧最多两张图；图片参考模式设置 referenceImages=true，最多八张且遵守模型目录限制。视频/音频参考各最多三个，上传上限分别 100MB/15MB；各类参考总时长不超过15秒，参考视频加生成时长不超过30秒。duration 为正整数秒；只有目录明确支持自动时长时才传 -1。素材必须来自相同 create 工作区；上传前确认用途，不上传明确私密素材，不将 lingtuai fileId 或私有产品图片 URL 冒充 mediaIds。提示词标号与素材顺序一致。参考图不要求额外优化生成。

仅普通模型自行计算算力上限时需计入参考素材。按条或有 durationPrices 的规格不另加参考费用。其他规格含参考音频时，按所选分辨率的目录秒价额外预占 15 秒算力。收到 `VIDEO_BUDGET_INSUFFICIENT` 时，读取 CLI JSON 的 `required_max_credits`。该次请求未预占或发起生成。仅在已授权预算允许时，使用原 UUID 和原 input，调整 `--max-credits` 后显式提交。

每15秒查询原任务。pending、outcome_unknown、待对账停止轮询并保留原引用；本地超时或中断不取消服务端任务。视频 state=completed 且 result.videoUrl 有效时，billingState 为 held、reconciliation_required 或 captured 均可立即下载到提前创建的目录。held 表示费用待结算，reconciliation_required 表示费用待核对，二者均保留原任务，不重提。仅 captured 后按 chargedCredits 说明实扣。CLI 使用无业务凭据的安全下载，不覆盖原文件。临时链接须在任务创建后24小时内下载，失败先查原任务更新链接，不重新生成。不使用封面作为视频交付，不承诺取消。
