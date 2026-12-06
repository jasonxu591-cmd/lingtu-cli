# 旧灵途 AI 任务恢复 CLI

本页记录独立 lingtuai 命令及旧任务恢复。商品图片与视频生成 Skill 使用 create，见 [图片流程](../skills/lingtu-content-create/references/images.md) 与 [视频流程](../skills/lingtu-content-create/references/videos.md)。

先检查 `lingtu schema content --json`，使用已迁移的 Go 命令，不调用旧 Python 业务脚本。

```sh
lingtu content models get --kind video --json
lingtu content models list --json
# 恢复旧任务（仅保存本地引用，不创建任务；count 填原批次数量）
lingtu content video tasks import --schedule-id '<scheduleId>' --count 1 --json
lingtu content video tasks import --task-id '<taskId>' --json
lingtu content video tasks get '<ref>' --json
lingtu content video tasks wait '<ref>' --timeout 300s --json
lingtu content video tasks download '<ref>' --output /absolute/result.mp4 --index 0 --json
lingtu content files upload --file /absolute/reference.mp4 --json
```

商品图片生成 Skill 的新图片任务使用 inspiration 命令。`--reference-image`、`--reference-video`、`--reference-audio` 可重复，保持用户顺序；视频和音频参考仅 Wan 支持。生成支持 `--model`、`--count`（默认 1）、`--wait`、`--timeout`、`--dry-run`。`--dry-run` 仅本地校验和逻辑预览，不上传、不读取凭证、不报价。

视频支持 `--size` 和 `--seconds`。`--params` 只接受已适配的生成参数 JSON 对象；不允许覆盖 prompt/model 或未适配字段。不支持未经确认的幂等协议，不能传 `--request-id`。不通过 direct-create 失败后切换 schedule-create 重交。

上传限制 300 MiB；CLI 流式计算 `sha256(hex(raw_bytes))`，presign → 无业务 Key 的 PUT → confirm；`isNew:false` 直接复用已有文件。生成只提交一次 `/v1/ai/schedule/create`，ref 绑定环境、来源、origin、能力、scheduleId 与返回的 taskIds。查询 `/v1/ai/task/listByScheduleId`；部分完成不报告整批成功，视频封面不当视频。下载不附带业务 Key，不覆盖已有文件。


任务/结果由后端保留，CLI 本地任务索引不是服务端数据库；不承诺取消、保留期限或未确认的收费方式。API 调整应同步适配器和测试，不能临时绕过 CLI 调接口。

大视频上传可按需显式设置 --request-timeout 600s。恢复旧 Python 任务时使用 tasks import；单 taskId 走 /v1/ai/task/query，scheduleId 走批次列表，不能互换。
