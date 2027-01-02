# Video-Publish API Reference

## 认证

业务接口请求通过 `x-api-key` header 认证。API base URL 默认 `https://api.ailingtu.com`，通过 `lingtu config set --system lingtuai --origin <HTTPS origin>` 配置，开发环境单独指定 --env。

---

## 接口列表

| 接口 | 用途 |
|------|------|
| `POST /openapi/file/presign` | 获取预签名上传 URL |
| `POST /openapi/file/confirm` | 确认上传完成 |
| `GET /openapi/creatorAccount/pageList` | 获取已授权达人列表 |
| `POST /openapi/creatorPost/create` | 创建视频 / 带货图文发布任务 |
| `GET /openapi/creatorPost/pageList` | 按 postId 查询发布任务状态 |
| `GET /openapi/tiktokshop/creatorAccount/product/listByShop` | 搜索店铺商品 |
| `GET /openapi/tiktokshop/creatorAccount/product/listByShowcase` | 搜索橱窗商品 |

其他公开接口（授权状态、评论、Spark Ads、店铺分析等）用 `lingtu publish api --help` 查看，目录由 OpenAPI 1.18.0 生成。`GET /openapi/creatorAccount/authorizeStatus`（参数 `state`）查询授权结果，仅限 Business 版本会员使用；授权地址响应包含 `state`。`GET /openapi/youtube/creatorAccount/authorizeUrl` 获取 YouTube（Google 账号）授权链接，授权完成后达人出现在达人列表，authSource 为 `GOOGLE_OAUTH`。`POST /openapi/tiktokshop/creatorAccount/product/searchOpenCollaborationProducts` 按类目、佣金率、售价和标题关键词搜索开放合作商品，支持 `nextPageToken` 翻页。

---

## 达人账号管理

### GET /openapi/creatorAccount/pageList

**Query Parameters:**

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| pageSize | number | 是 | 每页数量 |
| pageNumber | number | 是 | 页码 |
| valid | boolean | 否 | 是否有效，默认 true |
| authSource | string | 否 | TIKTOK_SHOP_CREATOR（带货） / TIKTOK_BUSINESS_ACCOUNT_API（不带货） |
| usernames | string[] | 否 | 批量按用户名筛选 |
| registerRegion | string | 否 | 注册地区 |

区域字段随后端版本可能不同。生成默认排期时，优先使用更贴近目标市场/店铺市场的字段：`targetRegion`、`targetMarket`、`marketRegion`、`shopRegion`、`selectionRegion`；没有这些字段时再回退到 `oauthRegion` / `registerRegion`。

**Response:**

```json
{
  "code": 0,
  "data": {
    "list": [{
      "creatorId": "gid_xxx", "username": "shop_creator",
      "authSource": "TIKTOK_SHOP", "oauthRegion": "USA",
      "registerRegion": "US", "selectionRegion": "US",
      "targetMarket": "US", "valid": true, "tagNames": ["top-tier"],
      "permissions": ["PHOTO_SHOPPABLE_PERMISSION_PRODUCT", "VIDEO_SHOPPABLE_PERMISSION"]
    }],
    "total": 1, "pageNumber": 1, "pageSize": 100, "totalPages": 1
  }
}
```

CLI 按返回的授权来源和权限列表筛选带货图文账号，要求 TikTok Shop 授权且包含 `PHOTO_SHOPPABLE_PERMISSION_PRODUCT`。

---

## 文件上传（Presigned URL）

### POST /openapi/file/presign

获取预签名上传 URL。SHA-256 计算方式：`raw bytes → hex → SHA-256`。

**Request Body:**

```json
{
  "fileName": "video.mp4",
  "contentType": "video/mp4",
  "size": 12345678,
  "hash": "<sha256-of-hex-encoded-bytes>"
}
```

**Response:**

```json
{
  "code": 0,
  "data": {
    "fileId": 12345,
    "uploadUrl": "https://s3.xxx/presigned-url",
    "url": "https://cdn.ailingtu.com/xxx.mp4",
    "isNew": true,
    "expiresAt": "2026-07-03T00:00:00Z"
  }
}
```

- `isNew` = true/false（false 表示秒传，文件已存在，跳过 PUT）
- `uploadUrl` 仅在 isNew=true 时需要

### PUT to uploadUrl

```
PUT {uploadUrl}
Content-Type: {contentType}
Body: raw file bytes
```

Windows 若使用本机 HTTP 代理，在启动 CLI 的 PowerShell 中设置 `$env:HTTPS_PROXY = 'http://127.0.0.1:13434'`（端口按实际配置）。`NO_PROXY` 可指定直连域名。上传沿用 `--request-timeout`，直连会尝试已校验的备选地址。PUT 不携带业务 API Key。

排查新文件上传时，在用户确认测试素材与上传流量后，用 `lingtu publish _upload --file <新图片路径> --confirm --request-timeout 5m --json` 单独验证上传。选择内容尚未上传的文件，重命名相同内容仍可能命中缓存。反馈可附 stage、elapsed_ms、file_id 和脱敏错误，预签名 URL 应保密。

### POST /openapi/file/confirm

确认上传完成。

**Request Body:**

```json
{ "fileId": 12345 }
```

---

## 发布管理

### POST /openapi/creatorPost/create

支持 **视频**（默认）与 **带货图文**（`mediaType=PHOTO`）。

#### 视频发布（默认 / mediaType 省略或 VIDEO）

**Request Body:**

```json
{
  "businessId": "12345",
  "businessType": "FILE",
  "creatorId": "gid_xxx",
  "title": "Check out this product!",
  "platform": "TIKTOK_SHOP",
  "scheduledAt": 1751702400000,
  "scheduledTz": "America/New_York",
  "oauthRegion": "USA",
  "tiktokShop": {
    "productInfo": {
      "productId": "pid_001234",
      "title": "爆款T恤",
      "source": "SHOP"
    }
  }
}
```

#### 带货图文发布（mediaType=PHOTO）

多图 + **单个**购物车锚点（`MULTI_PHOTO_ONE_ANCHOR`）：

- `businessId`：**默认首图** fileId（用户上传顺序第 1 张）
- `tiktokShopPhoto.businessIds`：**全部图片** fileId，**严格按用户上传顺序**
- `tiktokShopPhoto.productLinks`：**有且仅有 1 个产品**（多图共用一个挂车）

**Request Body:**

```json
{
  "businessId": "591",
  "businessType": "FILE",
  "creatorId": "2077242233106595840",
  "title": "test #12341234",
  "platform": "TIKTOK_SHOP",
  "mediaType": "PHOTO",
  "scheduledAt": 1784896665989,
  "scheduledTz": "America/New_York",
  "tiktokShopPhoto": {
    "postType": "MULTI_PHOTO_ONE_ANCHOR",
    "businessIds": ["591", "592"],
    "productLinks": [
      {
        "productId": "1732280564607717841",
        "title": "Summer Vibes 2026 Vacease Cord",
        "source": "SHOP"
      }
    ],
    "musicInfo": {
      "id": "7567668059796720391",
      "title": "original sound - ivaaan_beltran",
      "author": "𝑰𝒗𝒂𝒏",
      "duration": "15"
    }
  }
}
```

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| businessId | string | 是 | 主文件 fileId：视频 id；**图文=首图 id**（与 `businessIds[0]` 一致） |
| businessType | string | 是 | "FILE" 或 "AI_TASK" |
| creatorId | string | 是 | 达人 creatorId |
| title | string | 是 | 文案 / caption |
| platform | string | 是 | "TIKTOK_SHOP" / "TIKTOK_BUSINESS" |
| mediaType | string | 是 | `"VIDEO"`=视频；`"PHOTO"`=带货图文（客户端固定传，视频不再省略） |
| scheduledAt | number | 否 | 定时发布时间（epoch ms） |
| scheduledTz | string | 否 | IANA 时区 |
| oauthRegion | string | 否 | 授权区域 |
| tiktokShop | object | 否 | **视频**带货参数（mediaType 非 PHOTO 时） |
| tiktokShop.productInfo | object | 否 | 产品信息 |
| tiktokShop.productInfo.productId | string | 是 | 产品 ID |
| tiktokShop.productInfo.title | string | 是 | 产品标题 |
| tiktokShop.productInfo.source | string | 是 | "SHOP" / "SHOWCASE" |
| tiktokShopPhoto | object | 否 | **图文**带货参数（mediaType=PHOTO 时） |
| tiktokShopPhoto.postType | string | 是 | 固定 `MULTI_PHOTO_ONE_ANCHOR`（多图单锚点） |
| tiktokShopPhoto.businessIds | string[] | 是 | 全部图片 fileId；**顺序=用户上传顺序**；`businessIds[0]` 即首图 |
| tiktokShopPhoto.productLinks | object[] | 是 | 挂车商品；**长度必须为 1**（多图共用一个产品） |
| tiktokShopPhoto.productLinks[].productId | string | 是 | 产品 ID |
| tiktokShopPhoto.productLinks[].title | string | 是 | 购物车标题 |
| tiktokShopPhoto.productLinks[].source | string | 是 | "SHOP" / "SHOWCASE" |
| tiktokShopPhoto.musicInfo | object | 否 | 背景音乐；不传则不挂音乐 |
| tiktokShopPhoto.musicInfo.id | string | 是* | 音乐 ID（有 musicInfo 时必填） |
| tiktokShopPhoto.musicInfo.title | string | 否 | 音乐标题 |
| tiktokShopPhoto.musicInfo.author | string | 否 | 作者 |
| tiktokShopPhoto.musicInfo.duration | string | 否 | 时长（秒，字符串） |

**带货图文图片约束（客户端校验）：**

| 项 | 规则 |
|----|------|
| 张数 | 至少 1 张，最多 15 张 |
| 单张大小 | ≤ 10MB |
| 格式 | JPG, JPEG, PNG, WEBP, HEIC, BMP |
| 尺寸 | 宽高须可读取且大于零，允许任意宽高比 |

**Response:**

```json
{
  "code": 0,
  "data": {
    "id": 100, "postId": "post_xxx",
    "platform": "TIKTOK_SHOP", "title": "Check out this product!",
    "videoUrl": "https://...", "status": "SCHEDULED"
  }
}
```

---

## 商品查询

### GET /openapi/tiktokshop/creatorAccount/product/listByShop

搜索店铺商品。

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| creatorId | string | 是 | 授权达人列表返回的 creatorId |
| pageSize | number | 是 | 每页数量 |
| pageToken | string | 否 | 分页 token |
| titleKeyword | string | 否 | 标题关键词 |

### GET /openapi/tiktokshop/creatorAccount/product/listByShowcase

橱窗查询需要 creatorId、pageSize 和 origin（SHOWCASE 或 LIVE），可传 pageToken。

**Response:**

```json
{
  "code": 0,
  "data": {
    "products": [{
      "id": "pid_xxx", "title": "爆款T恤",
      "price": { "amount": "19.99", "currency": "USD" },
      "images": [{ "url": "https://...", "width": 800, "height": 800 }]
    }],
    "nextPageToken": "", "totalCount": 1
  }
}
```

---

## 错误码

| code | 含义 |
|------|------|
| 0 | 成功 |
| -1 | 参数无效或资源不存在 |
| 401 | 未授权（x-api-key 缺失或无效） |

错误响应包含 `message`（string）字段。

## 发布记录查询（2026-10-11 核对公开规范）

当前基线为 OpenAPI 1.18.0。[官方接口规范](https://ailingtu.com/openapi.json)

`GET /openapi/creatorPost/pageList`，必填 `pageSize`（1～200）、`pageNumber`（从 1 起）。可选 `postId` 为灵途发布任务 ID；另支持 beginTime/endTime（毫秒）、status、creatorUsername、platform 等筛选。CLI 对每个保存的 postId 精确查询，读取 `data.list`。

记录包含 `postId`、`status`、`reason`、`platformPostId`、`scheduledAt`、`scheduledTz`、`publishedAt`。创建成功不是平台发布完成；`SUCCESS` / `COMPLETED` 可报平台成功，`PRE_CHECK_PASSED` 仅预检通过。失败类为 `FAILED` / `SUBMIT_FAILED` / `PRE_CHECK_REJECTED`；`CANCELLED` 表示取消；其他状态保持原值。

查询不到或请求失败不证明未提交。没有 postId 的未知提交不能按相似 caption 自动匹配或重发。通过 posts cancel/update/submit/reschedule 管理原任务，写操作预览确认后执行，不自动新建重复任务。

## 网页功能迁移合同

已开放的能力按[迁移说明](https://ailingtu.com/openapi/migration)接入。草稿与统计等扩展能力沿用各自的固定路径。

- GET `/openapi/tiktok/creatorAccount/publishConfig?creatorId=达人ID`：privacyLevelOptions、commentDisabled、duetDisabled、stitchDisabled、maxVideoPostDurationSec。
- GET `/openapi/tiktokshop/creatorAccount/music/search`：creatorId、keyword、pageSize、region、language；翻页带 pageToken 与 searchId。返回 music、hasMore、nextPageToken、searchId。
- GET `/openapi/tiktokshop/music/favorites`：pageNumber/pageSize/title。POST favorite：musicId/title/author/duration/coverUrl/playUrl；POST unfavorite：musicId。
- GET `/openapi/tiktok/creatorAccount/music/trending`：creatorId、genre、countryCode、dateRange（1DAY/7DAY/30DAY/90DAY）。返回 music；发布必须使用 musicSoundId，不使用 commercialMusicId。
- GET `/openapi/tiktok/creatorAccount/location/search`：creatorId、searchQuery；返回 locations，locationId 与 locationName 成对。
- POST `/openapi/tiktokshop/creatorAccount/photo/upload`：multipart form 的 creatorId、file、returnCoverFileId=true；返回 photoFile.photoUri、coverFileId。
- Business 账号 authSource=TIKTOK_BUSINESS_ACCOUNT_API，platform=TIKTOK_BUSINESS。视频使用 tiktokBusiness（可选布尔值 isAdsOnly，不传 privacyLevel），图文使用 tiktokBusinessPhoto（要求 privacyLevel，有序整数 businessIds，最多15张 JPG/JPEG/WEBP，每张≤10MB）。
- Shop 视频 tiktokShop 可传 musicInfo、preCheck、preCheckOvertime（开启超时固定1800秒）、isAiGenerated、coverUri、coverTimestampMs。Shop 图文可在 tiktokShopPhoto 中传图片、商品、musicInfo 和 isAiGenerated。
- Business 视频 musicSoundInfo={musicSoundId,musicSoundName,musicSoundArtist,musicSoundVolume,videoOriginalSoundVolume}，音量0～100；Business图文去掉两个音量。locationInfo 的 ID/名称成对。品牌声明和AI标识按各场景发送。
- 顶层 coverFileId 与上传封面返回值一致；有上传封面时不传截帧。不带货视频使用 Business（platform=TIKTOK_BUSINESS），不再支持 Login Kit。
- POST `/openapi/creatorPost/{cancel,submit,sync}`：postId。update：postId/title/scheduledAt/scheduledTz及各场景配置，不替换主素材。reschedule：postIds/durationHours（1～24），返回 successCount/failedList。
- GET `/openapi/creatorPost/detail`；GET `/v1/creator/post/{monthlyAccountQuota,stats,stats/dailyAccount}`：detail传postId；统计按日期时区账号等筛选。
- POST `/openapi/creatorAccount/sync`：creatorId；POST `/openapi/tiktokshop/creatorAccount/product/addToShowcase`：creatorId、addType以及productIds或productLink。
- 云草稿 `/v1/creator/postDraft/{create,update,detail,pageList,rename,delete,complete}` 沿用网页的schemaVersion=1与lockVersion合同；JSON载荷须为完整网页V1格式，不能提交内部批次状态。

所有创建任务只报“已提交”。平台 SUCCESS/COMPLETED 才报发布完成，PRE_CHECK_PASSED 只报预审通过。写操作先预览参数，用户确认后执行，不自动重试提交类请求。
