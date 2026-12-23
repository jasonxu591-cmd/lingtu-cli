# 网页发布能力在 Skill 中的使用

达人查询、商品、音乐、封面、素材及发布任务按灵途 AI OpenAPI 1.14.0 接入。草稿、额度和 AI 排期等扩展沿用各自的固定路径。业务请求使用 x-api-key，预签名 PUT 单独发送。

## 发布场景

| platform | media-type | 功能 |
|---|---|---|
| tiktok_shop | video | 商品、平台配乐、预审、AI标识、上传或截帧封面 |
| tiktok_shop | photo | 多图单商品锚点、平台配乐、AI 标识 |
| tiktok_business | video | 不带货，商用配乐与两个音量、地域、互动、品牌声明、AI标识、封面 |
| tiktok_business | photo | 不带货不带货图文，隐私、评论、品牌声明、选曲或自动配乐、地域 |

先 creators 查询当前平台的授权账号。普通与不带货账号不按国家筛选；图文仅 Shop 按返回的带货图文权限筛选。不带货图文仅 JPG/JPEG/WEBP，每张≤10MB、1～15张，不沿用Shop图片格式名单。

## 选曲与试听

```bash
lingtu publish music search --creator alice --keyword summer --region US --language en
# 搜索结果翻页必须同时保留原pageToken和searchId
lingtu publish music search --creator alice --keyword summer --page-token TOKEN --search-id SESSION
lingtu publish music favorites --keyword summer
lingtu publish music favorite --params '{"musicId":"ID","title":"Tune"}'
lingtu publish music favorite --params '{"musicId":"ID","title":"Tune"}'  --confirm
lingtu publish music unfavorite --music-id MUSIC_ID --confirm
lingtu publish music trending --creator business_alice --genre ALL --country-code US --date-range 7DAY
lingtu publish location --creator business_alice --search-query london
```

展示若干真实候选曲名、作者、时长、排名（如有）和试听链接。使用服务端返回的 playUrl/previewUrl，不下载远程音频绕过展示限制。用户选择后将ID及展示信息写入发布设置并重新预览。热门音乐用 musicSoundId，绝不能把 commercialMusicId 写入 id。试听URL可能过期，过期后重新查。

收藏参数：`{"musicId":"ID","title":"Tune","author":"Artist","duration":"15"}`，可选 coverUrl/playUrl。收藏与取消也属于写操作，按用户明确要求执行。

## 发布设置

```bash
lingtu publish publish-config --creator alice --platform tiktok
lingtu publish quota
lingtu publish preview --batch BATCH_ID --items '<完整条目数组>'
```

Agent 根据对话将设置直接放入每条的 publish_options 对象，不要求用户理解接口字段，不创建设置文件。更新条目后重新预览并取得确认。也可在扫描素材目录时用 --settings '<设置JSON对象>' 为全批提供默认设置。

带货图文和视频均可用 `--settings '{"isAiGenerated":true}'` 开启 TikTok 原生 AI 生成内容标识。逐条设置时将该布尔值放入 `publish_options`，预览时逐条展示。传 `false` 表示关闭，省略时不发送该字段。

带货视频设置示例：

```json
{
  "musicInfo": {"id": "MUSIC_ID", "title": "Tune", "author": "Artist", "duration": "15"},
  "preCheck": true,
  "preCheckOvertime": 1800,
  "isAiGenerated": true,
  "coverFile": "/absolute/path/cover.jpg"
}
```

不带货视频设置示例：

```json
{
  "musicInfo": {"id": "MUSIC_SOUND_ID", "title": "Tune", "author": "Artist", "musicSoundVolume": 30, "videoOriginalSoundVolume": 100},
  "locationInfo": {"locationId": "LOCATION_ID", "locationName": "London"},
  "disableComment": false,
  "brandContentToggle": false,
  "brandOrganicToggle": false,
  "aigc": true,
  "coverTimestampMs": 0
}
```

不带货视频可选布尔值 `isAdsOnly`，在 `--settings` 或逐条 `publish_options` 中传入，预览展示该值，提交时写入 `tiktokBusiness.isAdsOnly`。

不带货图文允许 privacyLevel、autoAddMusic、disableComment、brandContentToggle、brandOrganicToggle、musicInfo（无音量）、locationInfo。Login Kit 普通账号已移除；不带货视频使用 tiktok_business，账号查询使用 authSource=TIKTOK_BUSINESS_ACCOUNT_API。先询问排期和时区；只有用户明确选择立即发布后才加 publishImmediately=true，预览仍展示已确认的时区。不得默认立即发布或推断时区。

封面上传时自动使用该达人的 creatorId和 returnCoverFileId=true；封面文件也进入内容指纹。上传后传coverFileId，Shop额外传photoUri对应的coverUri。封面与截帧互斥。

非带货发布前读取账号发布配置，不允许不在列表中的隐私范围；账号已禁止互动时必须保持禁用。视频时长由服务端验证，本地不读取时长、不比较账号时长上限，也不依赖ffprobe。文案保持用户原文，带货≤4000，非带货≤2000；只有购物车标题继续限制标点/表情与30字符。

## 排期与AI

preview 支持 --times 09:00,19:00 --count 2，明确时间不再额外错峰。--skip-existing-days 查询每个账号已有活动排期并跳过对应当地日期。自动错峰时间只能在用户明确日期、频率和时区后作为具体预览展示确认。所有非立即提交至少距当前5分钟，上传后再次检查。

Agent 可按用户要求建议排期，或用 `service ai-schedule --params '<JSON对象>'` 预览请求，确认后加 --confirm 调用 `/v1/relay/chat/completions`（model/messages，stream=false）。结果直接读取，不保存文件。核对账号、素材、商品和时区后，通过 preview 更新条目并展示；模型建议不代表用户已确认发布。

## 发布任务管理

```bash
lingtu publish posts list --params '{"pageSize":20,"pageNumber":1}'
lingtu publish posts detail --post-id POST_ID
lingtu publish posts cancel --post-id POST_ID
lingtu publish posts cancel --post-id POST_ID --confirm
lingtu publish posts submit --post-id POST_ID --confirm
lingtu publish posts sync --post-id POST_ID --confirm
lingtu publish posts update --params '<任务更新JSON对象>'
lingtu publish posts reschedule --params '{"postIds":["p1"],"durationHours":6}'
lingtu publish posts stats --params '{"pageSize":20,"pageNumber":1}'
lingtu publish posts daily --params '{"pageSize":20,"pageNumber":1}'
```

更新参数需要 postId/title/scheduledAt/scheduledTz；配置结构采用更新接口的 tiktokshop、tiktok、tiktokBusiness 或 tiktokBusinessPhoto 字段，先detail读取并保留未修改配置，不直接发送 preview 的简化设置对象。主素材不替换，修改图片/视频要另做新方案，并先处理旧任务。重排参数示例：`{"postIds":["p1"],"durationHours":6}`；展示成功数量与failedList，不能把部分失败报成全部成功。

所有POST默认只展示请求；确认后加--confirm，不能自动重试提交类操作。posts submit 是重新提交同一服务端任务，不要新建一条来替代失败重提。取消、修改、重排后刷新status；先前预览不代表服务端更新后状态。可用delete删除失败/取消记录，bind-video/to-library沿用网页相同参数合同。

账号与商品辅助接口：service account-sync、managers、showcase-add，参数见api.md。无授权仍优先引导网页完成授权，不生成灵途账号绑定URL。

## 云端草稿

```bash
lingtu publish draft list
lingtu publish draft detail --draft-id DRAFT_ID
lingtu publish draft create --params '<完整网页V1创建参数>'
lingtu publish draft update --params '<完整网页V1更新参数>' --confirm
```

提供网页云草稿API的查询和管理入口；内部批次与网页云草稿是独立状态，不相互直接转换，也不把云草稿直接当成本地素材路径发布。保存必须使用完整网页V1：accountSelections、scheduleSettings、lastAiScheduleResult、publishTasks、unassignedMedia，以及同次生成的fileIds/taskCount/accountCount。发布设置、音乐和地域都在各publishTasks中保存；本地File和blob地址不得保存。

update/rename/delete/complete带已读取的lockVersion，版本冲突保留数据，不能自动覆盖。complete只在该云草稿全部任务已明确提交成功后执行，失败只重试同一份complete请求，绝不重新发布。未知schemaVersion拒绝写入。详情输出保留网页原始Payload和resolvedFiles，不改字段、不强塞默认值；恢复编辑可交给网页继续。

## 直接传发布条目

逐条内容不同、散图分组或立即发布时，Agent 直接传 --items JSON数组。每条包含 creator_username、platform、media_type、title、timezone，以及 video_file（单个素材路径）或 image_files（有序路径数组）。带货加 product_id、product_title、product_source；定时加 scheduled_at（当地 YYYY-MM-DD HH:MM）；立即发布在 publish_options 中设置 publishImmediately=true。发布设置、账号配置、素材和任务数量都会展示并校验。

```sh
lingtu publish preview --items '[{"creator_username":"alice","platform":"tiktok_shop","media_type":"video","title":"Caption 😀 #tag","video_file":"/素材/video.mp4","product_id":"PRODUCT_ID","product_title":"Product","product_source":"SHOP","timezone":"America/Los_Angeles","publish_options":{"publishImmediately":true}}]' --json
```

修改内容时使用 preview --batch BATCH_ID --items '<修改后的完整数组>'；保留所有未修改条目与设置。大批数据用 --items - 从标准输入读取，管理接口同样支持 --params -。不创建中间请求文件。run --batch BATCH_ID 默认重新校验预览；只有用户确认后才加 --confirm。
