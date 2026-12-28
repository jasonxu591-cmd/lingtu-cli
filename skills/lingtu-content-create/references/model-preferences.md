> 旧灵途 AI 来源参考：本 Skill 新视频生成不读取此偏好，改用 [create 视频流程](videos.md) 的实时目录。

# 视频模型偏好

本页仅用于灵途 AI 视频。新图片任务由灵途创作模型目录选择，见 [图片流程](images.md)；旧 content image 偏好不会应用到 create。

选择优先级是本次 --model > 当前环境本地偏好 > 内置默认。只要求设置偏好时不生成；“这次换成”不保存，“以后默认”才保存。查询和修改不联网、不读密钥。

```sh
lingtu content models get --kind video --json
lingtu content models set --kind video --model wan3.0-video --json
lingtu content models reset --kind video --json
lingtu content models list --json
```

配置保存在 CLI 用户配置目录（`LINGTU_CONFIG_DIR` 可覆盖）的 `content-create-<环境>.json`，仅保存模型名称，不保存 Key。不读取旧 Python 的 `~/.config/lingtu/content-create.json`；如有旧偏好需用上述 set 命令重新设置。偏好损坏会报错，不静默换模型；本次显式 --model 不读取偏好。查询既有任务不受新偏好影响。

视频 wan3.0-video、15 秒、480x854。比例、尺寸、时长仅用于当前任务，不随模型偏好保存。其他模型不支持默认 480p 时必须显式选择兼容尺寸，不自动升清晰度。目录与限制来自接入时的接口说明，不是实时可用性或价格承诺。
