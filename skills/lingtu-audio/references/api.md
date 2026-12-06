# Audio HTTP 合同

来源 audio，默认 https://audio.ailingtu.cn。认证 Authorization: Bearer ltak_…；Key只发送到当前配置的业务origin，不跟随API重定向。公网音频下载不附Key。生产Key不会自动用于开发环境。

| 操作 | HTTP接口 |
| --- | --- |
| 公共音色 | GET /api/voices，匿名可读，返回voices |
| 本人参考音色 | GET /api/my-voices；返回 voices，使用 voice.name 配音 |
| 上传参考录音 | POST /api/voice-uploads，multipart单个audio，返回id/duration/expires_at；无幂等恢复 |
| 裁剪参考片段 | POST /api/voice-uploads/:id/clips，JSON start_ms/end_ms，返回id/duration；无幂等恢复 |
| 保存参考音色 | POST /api/my-voices，JSON clip_id/name/description?，Idempotency-Key，201返回voice；同键同内容恢复，冲突409，删除后重放410 |
| 身份及扣费授权检查 | GET /api/credits/status，state=ready或needs-authorization |
| 配音 | POST /api/tts/jobs，JSON text/voice/speech_rate，Idempotency-Key，202返回jobId |
| 配音查询/历史 | GET /api/tts/jobs/:id；GET /api/tts/records |
| 文件转写 | POST /api/recognition/jobs，multipart单个audio文件，Idempotency-Key，201首次、200恢复，返回id |
| 转写查询/历史 | GET /api/recognition/jobs/:id；GET /api/recognition/jobs?offset=0，返回jobs/next，每页20条 |

文字长度按Unicode码点限制（当前2960，随公开服务合同校验），请求不超过32KiB，语速-50～100。无音色默认值、不传供应商参数。公共音色name不同于数字id；本人私有音色通过 audio voices --mine 查询真实name。

执行状态与资金状态独立。仅succeeded+settled开放结果；needs_review停止自动恢复。配音返回临时url和可选subtitle；转写返回subtitle，不返回音频地址。subtitle.sentences中的start_time/end_time为毫秒，TXT/SRT/VTT由CLI本地导出。服务未提供任务取消、按幂等键GET查询或调用方硬预算接口。

转写服务同键直接返回旧任务，不比较新文件。CLI持久化原参数/幂等键和素材SHA-256，恢复前核对，不自动重提。视频需本地ffmpeg，不打包或自动安装；短文件可直接上传音频格式，无需本地ffmpeg。服务器继续校验实际格式、50MiB和5小时时长。

参考音色创建免费、不调用模型；录音最大50 MiB、300秒，服务端裁剪1～30秒并归一化；临时原料和未保存片段24小时过期。上传/裁剪无幂等查询契约，响应不明时不重发。保存支持持久化原键及内容恢复；CLI缓存成功结果不代表音色仍在线有效。参考媒体试听、音色改名/删除仍仅网页会话，不通过CLI下载私有原音频。实时转写与实时翻译不在本Skill范围。设备授权通过 Audio 的 /api/agent/auth 元数据、POST /login、/poll、/complete 网关转交账号中心现有 S256 设备协议，应用 clientId 由产品后端固定；终端不传应用密钥。用户在账号中心确认后关联自己的 Audio 账号，不创建网页会话或扣费授权。旧服务未开放时报告实际阻碍，禁止退回网页 Cookie。
