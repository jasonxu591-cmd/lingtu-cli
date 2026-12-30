# Audio HTTP 合同

[创作站文档](https://create.ailingtu.cn/docs)。默认个人工作区，团队请求始终携带 X-Organization-Id。来源 create，默认 https://create.ailingtu.cn，接口使用 /api/audio 前缀。认证 Authorization: Bearer ltak_…；Key只发送到当前配置的业务origin，不跟随API重定向。公网音频下载不附Key。生产Key不会自动用于开发环境。

| 操作 | HTTP接口 |
| --- | --- |
| 可用音色 | GET /api/audio/voices，需要创作站授权，返回voices |
| 工作区参考音色 | GET /api/audio/my-voices；返回 voices，使用 voice.name 配音 |
| 上传参考录音 | POST /api/audio/voice-uploads，multipart单个audio，返回id/duration/expires_at；无幂等恢复 |
| 裁剪参考片段 | POST /api/audio/voice-uploads/:id/clips，JSON start_ms/end_ms，返回id/duration；无幂等恢复 |
| 保存参考音色 | POST /api/audio/my-voices，JSON clip_id/name/description?，Idempotency-Key，返回voice；同键同内容恢复，冲突409，删除后拒绝重放 |
| 工作区算力授权检查 | GET /api/audio/credits/status，state=ready或needs-authorization |
| 配音预估 | POST /api/audio/tts/estimate，JSON text/voice/model/speech_rate，返回 expected 和 maximum |
| 配音 | POST /api/audio/tts/jobs，与预估使用相同参数，Idempotency-Key，返回jobId |
| 配音查询/历史 | GET /api/audio/tts/jobs/:id；GET /api/audio/tts/records?offset=0，返回 records/next，每页 50 条 |
| 文件转写 | POST /api/audio/recognition/jobs，multipart单个audio文件，Idempotency-Key，返回id |
| 转写查询/历史 | GET /api/audio/recognition/jobs/:id；GET /api/audio/recognition/jobs?offset=0，返回jobs/next，每页50条 |

省略 `--model` 时使用豆包配音 1.0。`--voice` 必填，用于选择音色。语速默认为 0。

| 配音模型 | `--model` | 单次文案上限 | `--speech-rate` |
| --- | --- | --- | --- |
| 豆包配音 1.0 | `default` | 2960 个 Unicode 码点 | -50～100 的整数 |
| 豆包配音 1.5 | `doubao-audio-1.5` | 9960 个 Unicode 码点 | -50～100 的整数 |
| 千问配音 1.7 | `qwen-audio-1.7` | 600 个 UTF-16 单元 | 仅 0 |

豆包配音 1.5 的参考音色需为 2～30 秒、最大 15 MB。千问配音 1.7 的参考音色需为 1～30 秒、最大 10 MB，生成结果不含字幕。参考音色由服务端校验。

请求体不超过 64 KiB。旧操作未保存 model 时，恢复请求继续省略该字段。公共音色name不同于数字id；工作区私有音色通过 audio voices --mine 查询真实name。

配音和转写的 `audio status`、`audio history` 在任务成功且结算完成后返回 `chargedAmount`，表示实扣算力。它是保留一位小数的字符串，例如 `"10.8"` 表示实扣 10.8 算力，直接使用即可。字段缺失时请勿按零扣费处理。旧接口若返回整数，请先核对工作区账单，不要自行猜测单位。

执行状态与资金状态独立。仅succeeded+settled开放结果；needs_review停止自动恢复。配音返回临时url和可选subtitle；转写返回subtitle，不返回音频地址。subtitle.sentences中的start_time/end_time为毫秒，TXT/SRT/VTT由CLI本地导出。服务未提供任务取消或按幂等键 GET 查询。配音请求使用 X-Audio-Max-Units 限制预占，值为预估 maximum 的十倍取整，超过上限返回 409。

转写服务校验文件摘要，内容冲突时拒绝重复请求。CLI持久化原参数/幂等键和素材SHA-256，恢复前核对，不自动重提。视频需本地ffmpeg，不打包或自动安装；短文件可直接上传音频格式，无需本地ffmpeg。服务器继续校验实际格式、50MiB和5小时时长。

参考音色创建免费、不调用模型；录音最大50 MiB、300秒，服务端裁剪1～30秒并归一化；临时原料和未保存片段24小时过期。上传/裁剪无幂等查询契约，响应不明时不重发。保存支持持久化原键及内容恢复；CLI缓存成功结果不代表音色仍在线有效。参考媒体试听、音色改名/删除仍仅网页会话，不通过CLI下载私有原音频。实时转写与实时翻译不在本Skill范围。设备授权沿用灵途创作。配音提交前调用 POST /api/audio/tts/estimate 预览工作区和费用。
