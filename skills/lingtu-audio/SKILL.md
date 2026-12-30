---
name: lingtu-audio
metadata:
  version: "0.3.1"
description: 灵途创作配音：使用公共或工作区参考音色生成配音，将本地录音裁剪保存为参考音色，将音频或视频中的讲话转成文字，保存音频及 TXT/SRT/VTT 字幕。用于配音、克隆本人音色、查询工作区音色和导出字幕。不用于私有音色改名删除、实时识别、实时翻译或直接解析平台链接。
---

# 灵途创作配音

## 准备

使用本 Skill 的 `scripts/setup_cli.py --check --capability audio --require-command audio speak --json` 检查 CLI，复用返回的绝对路径。缺少兼容版本时使用同一工具的 --ensure；尚未公开所需能力时报告实际障碍，不反复安装。Windows 使用 py -3，PowerShell 带引号程序路径前加 `&`。

通过现有 CLI 的 audio 命令访问灵途创作。先执行 `lingtu auth status --system create --json`，未登录时运行 `lingtu login --system create`。新任务默认使用个人工作区。仅在明确指定团队时追加 `--organization <工作区ID>`，不要根据网页或本机已选工作区推断。恢复操作沿用保存的工作区。授权不足时停止，不切换钱包。用 `lingtu capabilities --json` 核实 audio 的 system 为 create。旧版需先升级，不复用旧授权。

## 配音

用户给文案、语言或音色偏好后，调用 `lingtu audio voices --json` 选择真实公共音色 name。音色不明确时展示匹配候选供选择，不随意代用。工作区参考音色使用 `lingtu audio voices --mine --json` 查询，准确使用返回的 `name`（pv_…），不能将数字 id 或昵称代替配音标识，不猜测标识。

省略 `--model` 时使用豆包配音 1.0。`--voice` 必填，用于选择音色。语速默认为 0。

| 配音模型 | `--model` | 单次文案上限 | `--speech-rate` |
| --- | --- | --- | --- |
| 豆包配音 1.0 | `default` | 2960 个 Unicode 码点 | -50～100 的整数 |
| 豆包配音 1.5 | `doubao-audio-1.5` | 9960 个 Unicode 码点 | -50～100 的整数 |
| 千问配音 1.7 | `qwen-audio-1.7` | 600 个 UTF-16 单元 | 仅 0 |

豆包配音 1.5 的参考音色需为 2～30 秒、最大 15 MB。千问配音 1.7 的参考音色需为 1～30 秒、最大 10 MB，生成结果不含字幕。参考音色由服务端校验。

用 `lingtu schema audio speak --json` 检查参数。用户指定模型时，在本地检查和正式提交中使用同一 `--model`。旧版缺少此参数时提示升级，不要擅自换成默认模型。恢复任务时只传原操作 ID，沿用原模型。

保留原文案，不主动改写。长文超限时提出分段并让用户确定内容，不自动拆成多笔计费任务。CLI 提交前会自动预估并限制预占金额，未提供自定义预算选项；用户设置最高费用时先停止提交，不能伪称可保证预算。

```sh
lingtu audio speak --text '要朗读的完整文案' --voice REAL_VOICE_NAME --speech-rate 0 --dry-run --json
lingtu audio speak --text '要朗读的文案' --voice REAL_VOICE_NAME --model doubao-audio-1.5 --dry-run --json
lingtu audio speak --text '要朗读的文案' --voice REAL_VOICE_NAME --model qwen-audio-1.7 --dry-run --json
lingtu audio speak --text '要朗读的完整文案' --voice REAL_VOICE_NAME --speech-rate 0 --json
```

也可用 --text-file 指定UTF-8文件，与 --text 互斥。dry-run 只是本地参数检查，不是报价、余额预留或音色在线验证。提交会生成计费任务；只有用户已明确委托具体文案和音色才提交。

## 录音创建参考音色

此能力需额外运行 `scripts/setup_cli.py --check --capability audio --require-command audio clone --json` 确认 CLI 命令；公开版本或后端尚未开放时说明实际障碍，不循环安装或绕过鉴权。

接收用户本人或有权使用的本地录音、音色名称及明确选定的 1～30 秒片段。起止时间不明确时先补齐，不自行截取。支持 MP3、PCM WAV、AAC/ALAC M4A，最大50 MiB、最长300秒；名称1～30个Unicode字符，介绍最多100个。当前命令会上传整个录音，由服务端裁剪和格式归一化，不伪称仅上传所选片段；如用户只允许传出片段，先停在本地处理方案并确定素材。这里是保存参考录音，创建免费，不训练独立模型、不自动生成配音。

```sh
lingtu audio clone --file /绝对路径/录音.wav --name '我的声音' --start-ms 1000 --end-ms 21000 --dry-run --json
lingtu audio clone --file /绝对路径/录音.wav --name '我的声音' --start-ms 1000 --end-ms 21000 --json
lingtu audio voices --mine --json
lingtu audio clone --resume OP --json
```

也可传 `--description`；省略采用服务端模板。dry-run 只校验本地参数、扩展名与文件大小，不验证真实格式、时长、声音质量或可用授权。服务端负责真实音频检查，无需本机 ffmpeg；较大录音可显式使用全局 `--request-timeout 180s`，超时不能当作服务端失败。

CLI 记录原参数、文件SHA-256、上传ID、片段ID和保存幂等键，逐阶段落盘。保留响应中的 operation；仅在用户要求恢复时运行原 `clone --resume`，不传新参数。已知上传/片段不重复创建；保存响应未知时沿用原片段及键恢复。上传或裁剪响应未知时没有幂等查询能力，CLI 会停止重发，不能换键或自动新建操作；先核实，临时素材24小时过期。音色创建成功输出 voice.name，之后指定它配音；创建请求不等于付费配音授权。成功后可用 `voices --mine` 查看当前有效音色，已保存操作的本地回显不是在线有效性检查。

## 音频与视频转文字

仅接收本地路径。平台链接先通过已有下载能力取得文件，不把网页URL传入 --file。音频支持 MP3/WAV/OGG，1字节到50 MiB、最长5小时，服务器检查实际格式与时长。视频支持MP4/MOV/MKV/WEBM/AVI/M4V，CLI调用ffmpeg提取首条音轨为MP3；无音轨、缺工具、提取失败或超限时停止，不静默截短或自动拆分。

```sh
lingtu audio transcribe --file /绝对路径/素材.mp4 --json
```

不提供说话人识别、自动翻译或总结承诺。需要整理文字时先保存真实转写，再按用户要求另行整理。

## 查询、恢复与交付

提交成功只表示已受理，保存返回的 operation 和 id；使用 `lingtu audio status --operation OP --wait --json` 等待。只有 state=succeeded 且 billingState=settled 才能使用结果；未知状态或 needs_review 停止自动处理，保留任务联系支持。本地超时不等于服务端失败。

请求失败时保留错误中的操作ID，不自动重新运行提交命令。用户明确要求恢复后使用 `audio speak --resume OP` 或 `audio transcribe --resume OP`，不传新参数、不新建幂等键。CLI校验原素材；已保存任务ID时不会再次提交。恢复时素材改变就停止，不绕过去重。

```sh
lingtu audio download --operation OP --format audio --output /绝对路径/配音.mp3 --json
lingtu audio download --operation OP --format txt --output /绝对路径/文字.txt --json
lingtu audio download --operation OP --format srt --output /绝对路径/字幕.srt --json
lingtu audio download --operation OP --format vtt --output /绝对路径/字幕.vtt --json
```

配音可保存音频及服务端提供的字幕；转写导出TXT/SRT/VTT，无音频下载结果。字幕缺失时如实说明，不编造时间戳。每次下载重新查询原任务以刷新链接，不重新生成；下载不携带业务Key。不覆盖已有文件。交付真实绝对路径，音频可在对话中播放，说明缺失字幕或尚未结算状态。

配音和转写的 `audio status`、`audio history` 在任务成功且结算完成后返回 `chargedAmount`，表示实扣算力。它是保留一位小数的字符串，例如 `"10.8"` 表示实扣 10.8 算力，直接使用即可。字段缺失时请勿按零扣费处理。旧接口若返回整数，请先核对工作区账单，不要自行猜测单位。

历史用 `audio history --kind speak` 或 `--kind transcribe --offset 0`；配音和转写每页最多 50 条，按 next 偏移继续。无本地operation时可使用 --kind 与 --id 查询/下载，不按相似文案猜任务。

接口边界及本地依赖见 [API说明](references/api.md)。本Skill随CLI签名分发，升级同时同步CLI和Skill；本地模拟通过不代表生产模型或计费验收完成。

## 遇到问题与反馈

遇到安装、登录、接口调用或任务执行问题时，向用户说明具体错误、当前任务状态和可行的下一步；仍阻塞使用或需要人工排查时，提示：**遇到问题请联系开发者：yh8000m**。

反馈可附操作步骤、CLI 版本、错误码和脱敏后的错误信息；不要提供 API Key、授权领取令牌、完整授权链接或其他凭据。提交结果未知或本地等待超时时，保留原任务引用并先查询状态，不为排障重复提交可能扣费或发布的请求。
