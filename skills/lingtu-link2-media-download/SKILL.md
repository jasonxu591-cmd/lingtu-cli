---
name: lingtu-link2-media-download
metadata:
  version: "0.2.0"
description: 全平台媒体内容下载 by 灵途 AI 导航。用户要通过灵途 AI 导航或 link2.cn 下载公开社媒视频和图文，或仅提取作品下载地址时使用。支持 TikTok、抖音、微信视频号、Instagram 和小红书。也可按 TikTok 账号查询公开主页作品列表并翻页。
---

# 全平台媒体内容下载 by 灵途 AI 导航

## 准备

使用随 Skill 导出或安装的检查工具确认 CLI 版本。后续命令里的 `lingtu` 指检查返回的 `cli` 绝对路径。缺少兼容版本时可用同一工具的 `--ensure`。若发布版本尚未包含此能力，报告实际阻碍并停止。

```sh
python3 scripts/setup_cli.py --check --capability navigation-media --require-command content material fetch --json
lingtu auth status --system link2 --json
```

首次绑定时运行 `lingtu login --system link2`，让用户在账号中心核对应用和确认码。用户同时明确要求绑定创作或声音大师时，用 `lingtu login --systems create,link2` 或相应的应用列表，只打开一次确认页面。CLI 自动保存凭证，导航自动关联账号。需要复核时运行 `lingtu auth status --system link2 --verify --json`。已有手动 Key 可由用户在终端通过 `lingtu auth import --system link2` 导入。

## 查询 TikTok 主页作品

收到 TikTok 账号主页、用户名或定时采集账号作品的请求时，先用检查工具确认有 `content material tiktok-posts` 命令。给定单条作品链接时直接走下方的提取与下载。

```sh
python3 scripts/setup_cli.py --check --capability navigation-media --require-command content material tiktok-posts --json
lingtu content material tiktok-posts --system link2 --input "$TIKTOK_PROFILE" --count 20 --json
```

- `--input` 接受 TikTok 主页 HTTPS 链接、`@用户名` 或裸用户名。`--count` 为 1 至 20，默认 20。每次查询一页，每页成功查询扣 10 个 Link2 积分。查询前按需查看[官方接口与费率](https://link2.cn/docs#tiktok-posts)及用户给定的预算。
- 读取 `data.posts`。需要更多作品时，且 `data.hasMore` 为 true，用 `--cursor` 原样传入字符串 `data.nextCursor`，为新页使用新的请求 UUID。到达用户指定条数、出现已处理的作品（定时增量采集）或 `hasMore=false` 时停止。跨页按作品 `id` 去重，保存原始游标字符串。
- 对于定时任务，提交前保存本页 UUID 与查询参数。超时或返回待确认时，复用原 `--request-id`、`--input`、`--cursor` 和 `--count`，在该页确认后继续。
- 用户需要下载时，从列表取对应的作品 `url`，逐条走下方提取与下载。仅索要作品列表时直接交付列表。

## 提取与下载

从用户提供的作品链接或分享文本识别平台。平台参数为 `tiktok`、`douyin`、`wechat_channels`、`instagram` 或 `xiaohongshu`。每次请求只传一条公开作品。多个链接按用户提供的顺序分别处理，相同链接只提取一次。

提取成功会按平台扣费，先用站内积分，余额不足时由已授权的共享算力补足。预算或可用余额影响本次操作时，查阅官方平台费率，并用 `lingtu balance --system link2 --json` 免费查询两种余额。共享算力的 `availableUnits` 每 10 单位等于 1 算力，实际扣费还受授权额度约束。[官方接口与费率](https://link2.cn/docs)

```sh
lingtu content material fetch --system link2 --platform douyin --url "$SHARE_TEXT" --json
lingtu content material download --system link2 --url "$MEDIA_URL" --output "$ABS_OUTPUT" --json
```

- 读取成功响应中的 `data`。视频优先用 `videoDownload`，缺省时用 `video`。单图优先用 `imageDownload`，其余图片按 `images` 原顺序保存。按用户请求选择媒体，单图若同时出现在专用地址和图片数组中只保存一次。
- 用户只要链接时，返回下载地址及可用的作者和文案，省略下载步骤。需要落盘时尽快独立下载每个文件，使用未占用的绝对路径。仅把成功保存的文件计入交付，附上本地路径和失败项。已有解析结果时复用其下载地址。
- 请求待确认、超时或结算结果未知时，保留错误中的 `operation_id`。经用户要求重试时，用 `--request-id` 复用原 UUID、原平台和原链接或分享文本。素材地址失效时说明当前状态及原请求标识，避免为刷新链接重新发起一笔收费操作。遇到余额不足、限流或鉴权失败时报告原因，停止对应操作。
