"""HTTP 调用：上传、创建发布、达人查询、产品搜索。"""

from __future__ import annotations

import sys
from pathlib import Path
from typing import Any


from .cli_bridge import request, upload
from .config import (API_TIMEOUT, CREATOR_PAGE_LIST_PATH, DEFAULT_BASE_URL, POST_CREATE_PATH,
                     PRODUCT_SHOP_LIST_PATH, PRODUCT_SHOWCASE_LIST_PATH, SUPPORTED_PLATFORMS)


def require_api_key():
    # Auth is resolved by Go only when an actual request is needed. Local commands
    # (status/fill/configure/dry-run service preview) do not inspect credentials.
    return 'managed-by-cli'


def base_url():
    return DEFAULT_BASE_URL


def _request_json(method, path, query_params=None, body=None, timeout=API_TIMEOUT):
    return request(method, path, query_params, body)


def upload_file(file_path, *, default_content_type='video/mp4'):
    return upload(file_path)


def list_creator_accounts(
    page_size: int = 200,
    page_number: int = 1,
    valid: bool = True,
    usernames: list[str] | None = None,
    platform: str | None = None,
    selection_region: str | None = None,
    has_photo_permission: bool | None = None,
) -> dict[str, Any]:
    """获取已授权达人列表。

    has_photo_permission:
      可选。传 True 时带查询参数 hasPhotoPermission=true，
      仅返回具备图文带货权限的账号。
    """
    params: dict[str, Any] = {
        "pageSize": page_size,
        "pageNumber": page_number,
        "valid": valid,
    }
    if platform and platform not in SUPPORTED_PLATFORMS:
        raise SystemExit(f"不支持的平台：{platform}；不带货请使用 tiktok_business")
    if usernames:
        params["usernames"] = usernames
    if platform:
        from .config import AUTH_SOURCE_MAP
        auth_source = AUTH_SOURCE_MAP.get(platform)
        if auth_source:
            params["authSource"] = auth_source
    if selection_region:
        params["selectionRegion"] = selection_region
    if has_photo_permission is not None:
        # 后端期望 true/false 小写；Python urlencode(True) 会变成 "True"
        params["hasPhotoPermission"] = "true" if has_photo_permission else "false"

    items = []
    while True:
        result = _request_json("GET", CREATOR_PAGE_LIST_PATH, query_params=params)
        data = result.get("data") or {}
        page = data.get("list") or []
        items.extend(page)
        total_pages = data.get("totalPages")
        if not page or (total_pages is not None and params["pageNumber"] >= int(total_pages)):
            break
        if total_pages is None and (len(page) < page_size or len(items) >= int(data.get("total", len(items) + 1))):
            break
        params["pageNumber"] += 1
    items = [item for item in items if item.get("authSource") not in ("TIKTOK_LOGIN_KIT", "tiktok")]
    result["data"]["list"] = items
    return result


def _creator_summary(item: dict[str, Any], fallback_username: str = "") -> dict[str, Any]:
    """从 pageList item 抽取发布所需字段（含 authSource / permissions）。"""
    # id: 创作者账号表主键（整数），商品 listByShop/listByShowcase 的 query id 必须用它
    # creatorId: 业务侧创作者 gid（字符串），发布 create_post 用它
    account_id = item.get("id")
    if account_id is None or account_id == "":
        account_id = item.get("accountId") or item.get("creatorAccountId") or ""
    return {
        "id": str(account_id) if account_id != "" and account_id is not None else "",
        "creatorId": item.get("creatorId") or "",
        "username": item.get("username") or fallback_username,
        "authSource": item.get("authSource") or item.get("auth_source") or "",
        "permissions": extract_permissions(item),
        "targetRegion": item.get("targetRegion") or "",
        "targetMarket": item.get("targetMarket") or "",
        "marketRegion": item.get("marketRegion") or "",
        "shopRegion": item.get("shopRegion") or "",
        "selectionRegion": item.get("selectionRegion") or "",
        "oauthRegion": item.get("oauthRegion") or "",
        "registerRegion": item.get("registerRegion") or "",
    }


def extract_permissions(item: dict[str, Any]) -> list[str]:
    """从达人账号对象中解析 permissions 列表。"""
    raw = (
        item.get("permissions")
        if item.get("permissions") is not None
        else item.get("permissionList")
        if item.get("permissionList") is not None
        else item.get("permissionCodes")
        if item.get("permissionCodes") is not None
        else item.get("permission")
    )
    return normalize_permission_list(raw)


def normalize_permission_list(raw: Any) -> list[str]:
    """permissions 可能是 string / list[str] / list[dict]。"""
    if raw is None:
        return []
    if isinstance(raw, str):
        return [p.strip() for p in raw.replace(";", ",").split(",") if p.strip()]
    if isinstance(raw, (list, tuple, set)):
        out: list[str] = []
        for entry in raw:
            if isinstance(entry, str) and entry.strip():
                out.append(entry.strip())
            elif isinstance(entry, dict):
                for key in ("permission", "permissionCode", "permissionName", "code", "name", "value"):
                    val = entry.get(key)
                    if val is not None and str(val).strip():
                        out.append(str(val).strip())
                        break
        return out
    return []


def is_tiktok_shop_auth_source(auth_source: str | None) -> bool:
    """账号是否来自 TikTok Shop 授权。"""
    value = (auth_source or "").strip().upper().replace("-", "_")
    return "TIKTOK_SHOP" in value


def creator_can_publish_photo(creator_info: dict[str, Any] | None) -> tuple[bool, str]:
    """带货图文资格：TikTok Shop 来源 + PHOTO_SHOPPABLE_PERMISSION_PRODUCT。"""
    from .config import PHOTO_SHOPPABLE_PERMISSION

    if not creator_info:
        return False, "未找到达人账号"
    username = creator_info.get("username") or creator_info.get("creatorId") or "?"
    if not is_tiktok_shop_auth_source(str(creator_info.get("authSource") or "")):
        return (
            False,
            f"@{username} 不是 TikTok Shop 授权账号，无法发带货图文（需 authSource 来自 TikTok Shop）",
        )
    perms = creator_info.get("permissions")
    if not isinstance(perms, list):
        perms = normalize_permission_list(perms)
    perm_set = {str(p).strip().upper() for p in perms if str(p).strip()}
    if PHOTO_SHOPPABLE_PERMISSION.upper() not in perm_set:
        return (
            False,
            f"@{username} 缺少权限 {PHOTO_SHOPPABLE_PERMISSION}，无法发带货图文",
        )
    return True, ""


def resolve_creator_id(
    username: str,
    platform: str | None = None,
    has_photo_permission: bool | None = None,
) -> dict[str, Any] | None:
    """根据 username 查找达人，返回 {creatorId, oauthRegion, authSource, permissions, ...}。"""
    raw_username = username.lstrip("@").strip()
    result = list_creator_accounts(
        usernames=[raw_username],
        platform=platform,
        has_photo_permission=has_photo_permission,
    )
    data = result.get("data") or {}
    items = data.get("list") or []
    for item in items:
        if item.get("username", "").lower() == raw_username.lower():
            return _creator_summary(item, fallback_username=raw_username)
    return None


def resolve_creator_batch(
    usernames: list[str],
    platform: str | None = None,
    has_photo_permission: bool | None = None,
) -> tuple[dict[str, dict[str, Any]], list[str]]:
    """批量解析达人 username → {creatorId, oauthRegion, authSource, permissions, ...}。"""
    cleaned = [u.lstrip("@").strip() for u in usernames if u.strip()]
    if not cleaned:
        return {}, []

    result = list_creator_accounts(
        usernames=cleaned,
        platform=platform,
        has_photo_permission=has_photo_permission,
    )
    data = result.get("data") or {}
    items = data.get("list") or []

    found: dict[str, dict[str, Any]] = {}
    for item in items:
        uname = item.get("username", "").lower()
        found[uname] = _creator_summary(item, fallback_username=uname)

    not_found = [u for u in cleaned if u.lower() not in found]
    return found, not_found


def create_post(
    *,
    creator_id: str,
    title: str,
    business_id: str,
    business_type: str = "FILE",
    platform: str,
    scheduled_at: int | None = None,
    scheduled_tz: str | None = None,
    oauth_region: str | None = None,
    product_id: str | None = None,
    product_title: str | None = None,
    product_source: str | None = None,
    media_type: str | None = None,
    business_ids: list[str] | None = None,
    photo_post_type: str = "MULTI_PHOTO_ONE_ANCHOR",
    product_links: list[dict[str, str]] | None = None,
    music_info: dict[str, str] | None = None,
    options: dict[str, Any] | None = None,
    cover: dict[str, Any] | None = None,
) -> dict[str, Any]:
    """创建发布任务。

    media_type:
      - 省略 / "VIDEO"：视频发布（默认，请求体固定传 mediaType=VIDEO）
      - "PHOTO"：TikTok Shop 带货图文，使用 tiktokShopPhoto

    带货图文约定：
      - businessId = 首图 fileId
      - tiktokShopPhoto.businessIds = 全部图片 fileId，顺序=确认的图片数组顺序
      - productLinks 固定 1 个产品（多图单锚点 MULTI_PHOTO_ONE_ANCHOR）
    """
    from .config import PLATFORM_API_MAP

    if platform not in PLATFORM_API_MAP:
        raise SystemExit(f"不支持的平台：{platform}")
    api_platform = PLATFORM_API_MAP[platform]
    normalized_media = (media_type or "VIDEO").strip().upper()
    if normalized_media not in ("VIDEO", "PHOTO"):
        raise SystemExit(f"无效 mediaType：{media_type}（可选：VIDEO / PHOTO）")
    is_photo = normalized_media == "PHOTO"

    body: dict[str, Any] = {
        "businessId": business_id,
        "businessType": business_type,
        "creatorId": creator_id,
        "title": title,
        "platform": api_platform,
        "mediaType": "PHOTO" if is_photo else "VIDEO",
    }

    if scheduled_at is not None:
        body["scheduledAt"] = scheduled_at
    if scheduled_tz:
        body["scheduledTz"] = scheduled_tz
    if oauth_region:
        body["oauthRegion"] = oauth_region

    if platform == "tiktok_business":
        if is_photo:
            ids = [str(i) for i in (business_ids or [business_id])]
            if not ids or any(not i.isdigit() or int(i) <= 0 for i in ids):
                raise SystemExit("不带货图文需要有效整数fileId")
            body["businessId"] = ids[0]
            body["tiktokBusinessPhoto"] = {"businessIds": [int(i) for i in ids]}
        else:
            body["tiktokBusiness"] = {}
    elif is_photo:
        if platform != "tiktok_shop":
            raise SystemExit("带货图文 (mediaType=PHOTO) 仅支持 platform=tiktok_shop")
        # 顺序必须保持用户上传顺序；首图作 businessId
        ids = [str(i).strip() for i in (business_ids or [business_id]) if str(i).strip()]
        if not ids:
            raise SystemExit("带货图文需要至少一张图片 fileId（businessIds）")
        body["businessId"] = ids[0]

        # 多图挂车：productLinks 仅允许 1 个产品
        if product_links:
            if len(product_links) != 1:
                raise SystemExit(
                    f"带货图文 productLinks 只能有 1 个产品，当前 {len(product_links)} 个"
                )
            link = product_links[0]
            links = [{
                "productId": str(link.get("productId") or "").strip(),
                "title": str(link.get("title") or ""),
                "source": str(link.get("source") or product_source or "SHOP").strip() or "SHOP",
            }]
            if not links[0]["productId"]:
                raise SystemExit("带货图文 productLinks[0].productId 不能为空")
        elif product_id and product_source:
            links = [{
                "productId": product_id,
                "title": product_title or "",
                "source": product_source,
            }]
        else:
            raise SystemExit("带货图文必须提供 1 个挂车产品（product_id + product_source）")

        photo: dict[str, Any] = {
            "postType": photo_post_type or "MULTI_PHOTO_ONE_ANCHOR",
            "businessIds": ids,
            "productLinks": links,
        }
        if music_info and music_info.get("id"):
            photo["musicInfo"] = {
                "id": str(music_info["id"]),
                "title": str(music_info.get("title") or ""),
                "author": str(music_info.get("author") or ""),
                "duration": str(music_info.get("duration") or ""),
            }
        body["tiktokShopPhoto"] = photo
    elif platform == "tiktok_shop":
        tiktok_shop: dict[str, Any] = {}
        if product_id and product_source:
            tiktok_shop["productInfo"] = {
                "productId": product_id,
                "title": product_title or "",
                "source": product_source,
            }
        if tiktok_shop:
            body["tiktokShop"] = tiktok_shop

    from .publish_options import apply_options
    opts = dict(options or {})
    if music_info and "musicInfo" not in opts:
        opts["musicInfo"] = music_info
    body = apply_options(body, opts, platform, "photo" if is_photo else "video", cover=cover)
    if platform == "tiktok_business" and is_photo and not body["tiktokBusinessPhoto"].get("privacyLevel"):
        raise SystemExit("不带货图文必须填写账号允许的隐私范围")
    result = _request_json("POST", POST_CREATE_PATH, body=body)
    return result.get("data") or {}


def list_shop_products(
    creator_id: str,
    origin: str = "TIKTOK",
    page_size: int = 20,
    page_token: str | None = None,
    title_keyword: str | None = None,
) -> dict[str, Any]:
    """搜索店铺商品。"""
    params: dict[str, Any] = {
        "id": creator_id,
        "origin": origin,
        "pageSize": page_size,
    }
    if page_token:
        params["pageToken"] = page_token
    if title_keyword:
        params["titleKeyword"] = title_keyword

    return _request_json("GET", PRODUCT_SHOP_LIST_PATH, query_params=params)


def list_showcase_products(
    creator_id: str,
    page_size: int = 20,
    page_token: str | None = None,
) -> dict[str, Any]:
    """搜索橱窗商品。"""
    params: dict[str, Any] = {
        "id": creator_id,
        "origin": "TIKTOK",
        "pageSize": page_size,
    }
    if page_token:
        params["pageToken"] = page_token

    return _request_json("GET", PRODUCT_SHOWCASE_LIST_PATH, query_params=params)


def list_posts(post_id: str) -> list[dict[str, Any]]:
    """Read exact publishing task status, without inferring success from creation."""
    result = _request_json("GET", "/v1/creator/post/pageList", query_params={
        "pageSize": 200, "pageNumber": 1, "postId": post_id,
    })
    return (result.get("data") or {}).get("list") or []


def find_product_title(username: str, product_id: str, source: str = "SHOP") -> str:
    """Match exact product ID across pages; never search the ID as a title keyword."""
    info = resolve_creator_id(username, platform="tiktok_shop")
    if not info or not info.get("id"):
        raise SystemExit(f"达人 {username} 未授权或缺少账号 id")
    token = None
    seen = set()
    while True:
        if source.upper() == "SHOWCASE":
            result = list_showcase_products(info["id"], page_token=token)
        else:
            result = list_shop_products(info["id"], page_token=token)
        data = result.get("data") or {}
        for product in data.get("products") or []:
            if str(product.get("id")) == product_id:
                return str(product.get("title") or "")
        token = data.get("nextPageToken")
        if not token or token in seen:
            return ""
        seen.add(token)
