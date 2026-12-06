"""argparse 解析与子命令实现。"""

from __future__ import annotations

import argparse
import json
import os
import sys
import time
from pathlib import Path
from typing import Any

from .api import (
    creator_can_publish_photo,
    create_post,
    extract_permissions,
    is_tiktok_shop_auth_source,
    list_creator_accounts,
    list_shop_products,
    require_api_key,
    resolve_creator_batch,
    upload_file,
    find_product_title,
)
from .config import (
    DEFAULT_PHOTO_POST_TYPE,
    IMAGE_EXTENSIONS,
    PHOTO_MAX_IMAGES,
    PHOTO_SHOPPABLE_PERMISSION,
    PLATFORM_LABELS,
    PRODUCT_TITLE_MAX_LENGTH,
    POST_TITLE_MAX_LENGTH,
    PUBLISH_RECORDS_URL,
    REGION_TIMEZONE_MAP,
    SUPPORTED_MEDIA_TYPES,
    SUPPORTED_PLATFORMS,
)
from .image_utils import validate_photo_files
from .diagnostics import phase
from .cli_bridge import CLIError
from .media_utils import (
    parse_date_for_filename, parse_datetime_to_epoch_ms, parse_media_type,
    parse_timezone, has_unsupported_plain_text, sanitize_product_title,
    split_media_filenames,
)
from .report import format_creators, format_products, format_publish_results
from .scheduler import auto_assign_schedule, build_schedule_rows, compute_schedule_times
from .plan import row_fingerprint
from .state import Batch
from .publish_options import parse_options, validate_scenario, settings_from_config
from .services import get_publish_config, upload_cover


def print_json(data: Any) -> None:
    print(json.dumps(data, ensure_ascii=False, indent=2))


def _timezone_from_creator_info(creator_info: dict[str, Any]) -> str:
    for key in (
        "targetRegion",
        "targetMarket",
        "marketRegion",
        "shopRegion",
        "selectionRegion",
        "oauthRegion",
        "registerRegion",
    ):
        region = str(creator_info.get(key) or "").strip()
        if not region:
            continue
        normalized = region.upper().replace("-", "_")
        if normalized in REGION_TIMEZONE_MAP:
            return REGION_TIMEZONE_MAP[normalized]
    return "America/Los_Angeles"


def _timezone_map_for_creators(
    creators: list[str],
    creator_info_by_username: dict[str, dict[str, Any]] | None,
    timezone_override: str,
    region_hint: str = "",
) -> dict[str, str]:
    if timezone_override:
        return {creator.lower(): timezone_override for creator in creators}
    if region_hint:
        region_tz = _timezone_from_creator_info({"targetRegion": region_hint})
        return {creator.lower(): region_tz for creator in creators}
    creator_info_by_username = creator_info_by_username or {}
    return {
        creator.lower(): _timezone_from_creator_info(creator_info_by_username.get(creator.lower(), {}))
        for creator in creators
    }


def _normalize_region(raw: str | None) -> str:
    return (raw or "").strip().upper().replace("-", "_")


def command_creators(args: argparse.Namespace) -> None:
    platform = args.platform or None
    region = _normalize_region(getattr(args, "region", ""))
    selection_region = region if platform == "tiktok_shop" and region else None
    has_photo = getattr(args, "has_photo_permission", False) or None
    if has_photo:
        has_photo = True
    else:
        has_photo = None
    result = list_creator_accounts(
        platform=platform,
        page_size=args.page_size,
        selection_region=selection_region,
        has_photo_permission=has_photo,
    )
    data = result.get("data") or {}
    items = data.get("list") or []

    if args.username:
        keyword = args.username.strip().lower()
        items = [i for i in items if keyword in (i.get("username") or "").lower()]

    # 标注图文能力，便于筛选（服务端 hasPhotoPermission 筛过则均为 true）
    for item in items:
        can_photo, _ = creator_can_publish_photo({
            "username": item.get("username") or "",
            "authSource": item.get("authSource") or "",
            "permissions": extract_permissions(item),
        })
        item["canPublishPhoto"] = can_photo if not has_photo else True

    if args.format == "json":
        print_json({"creators": items, "total": len(items)})
        return

    print(format_creators(items))


# ── publish ──────────────────────────────────────────────────

def command_publish(args: argparse.Namespace) -> None:
    batch = Batch(args.batch)
    with phase('batch_lock'), batch.lock():
        _command_publish_locked(args, batch)


@phase('publish_preflight')
def _command_publish_locked(args: argparse.Namespace, batch=None) -> None:
    batch = batch or Batch(args.batch)
    data = batch.get('request')
    if not data:
        raise SystemExit('发布预览不存在，请先运行 publish preview。')
    folder = Path(data['source'])
    rows = data['rows']
    if not rows:
        raise SystemExit('发布内容为空。')

    # Bind journal entries to the original reviewed row before touching media.
    # Never recompute a submitted row's identity from deleted/replaced files.
    journal = batch.get("journal", {"entries": {}})
    reviewed = batch.get("review") or {}
    blocked = {}
    if journal["entries"]:
        old_rows = reviewed.get("rows", [])
        old_fingerprints = reviewed.get("fingerprints", [])
        clean = lambda row: {k: v for k, v in row.items() if k != "_options"}
        if (len(old_rows) != len(rows) or len(old_fingerprints) != len(rows)
                or any(clean(a) != clean(b) for a, b in zip(rows, old_rows))
                or not set(journal["entries"]).issubset(set(old_fingerprints))):
            raise SystemExit("批次提交记录与原审核方案不一致，请保留记录并核实，禁止重复提交。")
        for idx, row in enumerate(rows):
            fingerprint = old_fingerprints[idx]
            prior = journal["entries"].get(fingerprint)
            if prior and (prior.get("post_id") or prior.get("status") != "failed" or not getattr(args, "retry_failed", False)):
                row["_options"] = old_rows[idx].get("_options", {})
                blocked[id(row)] = fingerprint

    # 校验每行
    validation_errors: list[dict[str, Any]] = []
    valid_rows: list[dict[str, Any]] = []
    for idx, row in enumerate(rows):
        errors = [] if id(row) in blocked else _validate_row(row, idx, folder)
        if errors:
            validation_errors.append({"index": idx + 1, "row": row, "errors": errors})
        else:
            valid_rows.append(row)

    # 自动分配时间为空的行
    if valid_rows:
        rows_with_empty_time = [r for r in valid_rows if id(r) not in blocked and not (r.get("scheduled_at") or "").strip() and not parse_options(r.get("publish_options")).get("publishImmediately")]
        if rows_with_empty_time and not args.date:
            raise SystemExit("存在未填写时间的行，请使用 --date 指定日期以自动分配时间。")
        if rows_with_empty_time and args.date:
            valid_rows = auto_assign_schedule(valid_rows, parse_date_for_filename(args.date))

    # 图文：校验达人须 TikTok Shop + PHOTO_SHOPPABLE_PERMISSION_PRODUCT
    row_index_by_id = {id(row): idx + 1 for idx, row in enumerate(rows)}
    photo_rows = [r for r in valid_rows if id(r) not in blocked and _row_media_type(r) == "photo" and r["platform"] == "tiktok_shop"]
    if photo_rows:
        require_api_key()
        photo_usernames = list({r["creator_username"].strip() for r in photo_rows if r.get("creator_username")})
        photo_creator_map, _ = resolve_creator_batch(
            photo_usernames,
            platform="tiktok_shop",
            has_photo_permission=True,
        )
        still_valid: list[dict[str, Any]] = []
        for row in valid_rows:
            if id(row) in blocked or _row_media_type(row) != "photo" or row["platform"] != "tiktok_shop":
                still_valid.append(row)
                continue
            username = (row.get("creator_username") or "").strip()
            info = photo_creator_map.get(username.lower())
            excel_index = row_index_by_id.get(id(row), 0)
            if not info:
                validation_errors.append({
                    "index": excel_index,
                    "row": row,
                    "errors": [
                        f"未找到可发图文的 TikTok Shop 达人：{username}"
                        f"（需 authSource=TikTok Shop 且 hasPhotoPermission / {PHOTO_SHOPPABLE_PERMISSION}）"
                    ],
                })
                continue
            ok, reason = creator_can_publish_photo(info)
            if not ok:
                validation_errors.append({
                    "index": excel_index,
                    "row": row,
                    "errors": [reason],
                })
                continue
            still_valid.append(row)
        valid_rows = still_valid

    # Settings and live account capabilities are part of the reviewed plan.
    config_cache = {}
    for row in valid_rows:
        if id(row) in blocked:
            continue
        options = parse_options(row.get("publish_options"))
        if _row_music_info(row):
            if "musicInfo" in options and options["musicInfo"] != _row_music_info(row):
                raise SystemExit("音乐列与发布设置中的曲目不一致，请只保留一种来源")
            options["musicInfo"] = _row_music_info(row)
        if row["platform"] != "tiktok_shop":
            key = (row["platform"], row["creator_username"].lower())
            if key not in config_cache:
                info = resolve_creator_batch([row["creator_username"]], platform=row["platform"])[0].get(key[1])
                if not info or not info.get("id"):
                    raise SystemExit("达人未授权或缺少账号主键，无法读取发布配置")
                config_cache[key] = get_publish_config(info["id"])
            options = settings_from_config(options, config_cache[key], row["platform"], _row_media_type(row))
        row["_options"] = options
        validate_scenario(options, row["platform"], _row_media_type(row))

    def fingerprint_for(row):
        if id(row) in blocked:
            return blocked[id(row)]
        paths = [str(_resolve_media_path(folder, name).resolve()) for name in _row_media_filenames(row)]
        if row["_options"].get("coverFile"):
            paths.append(str(_resolve_media_path(folder, row["_options"]["coverFile"]).resolve()))
        return row_fingerprint(row, folder, paths)

    fingerprints = [fingerprint_for(row) for row in valid_rows]
    # Previously implemented identity and review checks apply to the richer row.
    if len(set(fingerprints)) != len(fingerprints):
        raise SystemExit("方案有完全重复的发布条目，请去重后重新预览。")
    if not validation_errors and not set(journal["entries"]).issubset(set(fingerprints)):
        raise SystemExit("已记录条目的素材或设置已变化，请保留原批次并核实，禁止重新提交。")
    review_payload = {"rows": valid_rows, "fingerprints": fingerprints}
    if not validation_errors:  # All batch formats bind the reviewed creator IDs.
        from datetime import datetime, timezone
        bindings = dict(reviewed.get("creators", {})) if blocked else {}
        active_rows = [r for r in valid_rows if id(r) not in blocked]
        for row_platform in {r["platform"] for r in active_rows}:
            names = list({r["creator_username"] for r in active_rows if r["platform"] == row_platform})
            found, missing = resolve_creator_batch(names, platform=row_platform)
            if missing:
                raise SystemExit("方案达人已失效，请重新选择并确认：" + ", ".join(missing))
            for name, info in found.items():
                bindings[row_platform + ":" + name] = info["creatorId"]
        review_payload["creators"] = bindings
        now_ms = int(datetime.now(timezone.utc).timestamp() * 1000)
        for row in active_rows:
            if not row["_options"].get("publishImmediately") and parse_datetime_to_epoch_ms(row["scheduled_at"], row["timezone"]) <= now_ms + 300000:
                raise SystemExit("方案包含已过期或距离当前不足5分钟的时间，请调整排期后重新预览。")
    # dry-run: persist the exact reviewed content; credentials are never persisted.
    if not args.confirm:
        results = _build_validation_results(rows, valid_rows, validation_errors, mode="dry-run")
        results["batch"] = batch.id
        if not validation_errors:
            batch.set("review", review_payload)
        elif not journal["entries"]:
            batch.set("review", None)

        for entry, row in zip(results["rows"], valid_rows):
            if id(row) in blocked:
                prior = journal["entries"][blocked[id(row)]]
                entry.update({"status": "skipped", "prior_status": prior.get("status"),
                              "post_id": prior.get("post_id"), "error": prior.get("error"),
                              "errors": prior.get("errors", [])})
                results["skipped_count"] = results.get("skipped_count", 0) + 1
        if args.format == "json":
            print_json(results)
        else:
            print(format_publish_results(results))
            print("\n这是 dry-run。加 --confirm 执行实际发布。", file=sys.stderr)
        return

    if validation_errors:
        results = _build_validation_results(rows, valid_rows, validation_errors, mode="needs-edit")
        if args.format == "json":
            print_json(results)
        else:
            print(format_publish_results(results))
        return

    if True:  # Confirm only the exact previously displayed preview.
        if batch.get("review") != review_payload:
            raise SystemExit("方案或素材已变化，请重新运行 lingtu publish run 预览并让用户确认。")

    # 批量查 creatorId（图文优先按 TikTok Shop 源解析）
    creator_map = {}
    active_rows = [r for r in valid_rows if id(r) not in blocked]
    for row_platform in {r["platform"] for r in active_rows}:
        platform_names = list({r["creator_username"].strip() for r in active_rows if r["platform"] == row_platform})
        found, _ = resolve_creator_batch(platform_names, platform=row_platform)
        creator_map.update({(row_platform, name): info for name, info in found.items()})
    photo_usernames = list({
        r["creator_username"].strip()
        for r in active_rows
        if _row_media_type(r) == "photo" and r["platform"] == "tiktok_shop"
    })
    if photo_usernames:
        shop_map, _ = resolve_creator_batch(
            photo_usernames,
            platform="tiktok_shop",
            has_photo_permission=True,
        )
        creator_map.update({("tiktok_shop", name): info for name, info in shop_map.items()})

    results: dict[str, Any] = {
        "mode": "live",
        "batch": batch.id,
        "total": len(valid_rows),
        "succeeded": 0,
        "failed_count": 0,
        "video_type": _video_type_from_rows(valid_rows),
        "records_url": PUBLISH_RECORDS_URL,
        "rows": [],
    }

    for idx, row in enumerate(valid_rows):
        if idx > 0 and args.sleep_ms > 0:
            time.sleep(args.sleep_ms / 1000.0)

        username = row["creator_username"].strip()
        media_type = _row_media_type(row)
        media_names = _row_media_filenames(row)
        entry: dict[str, Any] = {
            "index": idx + 1,
            "creator_username": username,
            "platform": row.get("platform", ""),
            "media_type": media_type,
            "title": row.get("title", ""),
            "video_file": row.get("video_file", ""),
            "image_files": row.get("image_files", ""),
            "scheduled_at": row.get("scheduled_at", ""),
            "status": "failed",
            "post_id": None,
            "video_url": None,
            "post_status": None,
            "timezone": row.get("timezone", ""),
            "publish_options": row.get("_options", {}),
            "errors": [],
        }

        fingerprint = fingerprints[idx]
        prior = journal["entries"].get(fingerprint)
        if prior and (prior.get("post_id") or prior.get("status") != "failed" or not getattr(args, "retry_failed", False)):
            entry.update({"status": "skipped", "prior_status": prior.get("status"),
                          "error": prior.get("error"), "file_ids": prior.get("file_ids", []),
                          "post_id": prior.get("post_id"),
                          "post_status": prior.get("post_status"),
                          "errors": ["已有提交记录，跳过；状态不明时请先核实，禁止自动重发。"]})
            results["rows"].append(entry)
            results["skipped_count"] = results.get("skipped_count", 0) + 1
            continue
        submission_started = False
        try:
            creator_info = creator_map.get((row["platform"], username.lower()))
            if not creator_info:
                raise SystemExit(f"未找到创作者账号：{username}。请确认该账号已授权。")

            expected_id = review_payload.get("creators", {}).get(row["platform"] + ":" + username.lower())
            if expected_id and creator_info.get("creatorId") != expected_id:
                raise SystemExit("达人身份在执行期间已变化，请重新预览确认。")
            if media_type == "photo" and row["platform"] == "tiktok_shop":
                ok, reason = creator_can_publish_photo(creator_info)
                if not ok:
                    raise SystemExit(reason)

            # 上传媒体（视频 1 个 / 图文多张）。
            # 图文：严格按 image_files 用户填写顺序上传；
            # businessId=首图 fileId，businessIds=全部 fileId（同序）。
            file_ids: list[str] = []
            last_url = ""
            for media_name in media_names:
                media_path = _resolve_media_path(folder, media_name)
                print(f"[{idx + 1}/{len(valid_rows)}] 上传：{media_name}", file=sys.stderr)
                default_ct = "image/jpeg" if media_type == "photo" else "video/mp4"
                upload_result = upload_file(str(media_path), default_content_type=default_ct)
                file_id = str(upload_result.get("id", "") or "")
                if not file_id:
                    raise SystemExit(f"上传成功但未返回 fileId：{media_name}")
                file_ids.append(file_id)
                last_url = upload_result.get("url", "") or last_url
            entry["video_url"] = last_url

            # 构建发布请求
            platform = row.get("platform", "tiktok_shop")
            tz_str = parse_timezone(row.get("timezone"))
            scheduled_at = None
            scheduled_tz = None
            if row.get("scheduled_at", "").strip():
                scheduled_at = parse_datetime_to_epoch_ms(row["scheduled_at"].strip(), tz_str)
                scheduled_tz = tz_str

            print(f"[{idx + 1}/{len(valid_rows)}] 发布：{username} - {row.get('title', '')}", file=sys.stderr)
            clean_title = row.get("title", "").strip()
            raw_product_title = row.get("product_title") or ""
            clean_product_title = sanitize_product_title(raw_product_title) if raw_product_title else ""
            music_info = _row_music_info(row)

            cover = None
            if row["_options"].get("coverFile"):
                cover = upload_cover(creator_info["id"], _resolve_media_path(folder, row["_options"]["coverFile"]))
            if row["_options"].get("publishImmediately"):
                scheduled_at = int(time.time() * 1000)
                scheduled_tz = tz_str or None
            # Recheck actual media immediately before submission.
            if fingerprint_for(row) != fingerprint:
                raise SystemExit("素材在执行期间已变化，请重新预览确认。")
            if scheduled_at is not None and not row["_options"].get("publishImmediately") and scheduled_at <= int(time.time() * 1000) + 300000:
                raise SystemExit("距离发布时间不足5分钟，请重新调整方案")
            entry["status"] = "unknown"
            entry["creator_id"] = creator_info["creatorId"]
            entry["file_ids"] = file_ids
            journal["entries"][fingerprint] = dict(entry)
            batch.set("journal", journal)
            submission_started = True
            post_result = create_post(
                creator_id=creator_info["creatorId"],
                title=clean_title or "Untitled",
                business_id=file_ids[0],
                platform=platform,
                scheduled_at=scheduled_at,
                scheduled_tz=scheduled_tz,
                oauth_region=creator_info.get("oauthRegion"),
                product_id=row.get("product_id") or None,
                product_title=clean_product_title,
                product_source=row.get("product_source") or "SHOP",
                media_type="PHOTO" if media_type == "photo" else "VIDEO",
                business_ids=file_ids if media_type == "photo" else None,
                photo_post_type=DEFAULT_PHOTO_POST_TYPE,
                music_info=music_info,
                options=row["_options"],
                cover=cover,
            )

            if not post_result.get("postId"):
                raise SystemExit("服务端未返回 postId，提交状态不明，请核实发布记录，不能自动重发。")
            entry["status"] = "success"
            entry["post_id"] = post_result.get("postId") or str(post_result.get("id", ""))
            entry["post_status"] = post_result.get("status", "")
            entry["video_url"] = post_result.get("videoUrl") or entry["video_url"]

        except CLIError as exc:
            entry["error"] = exc.error
            entry["errors"].append(str(exc))
        except SystemExit as exc:
            entry["errors"].append(str(exc))
        except Exception as exc:
            entry["errors"].append(f"{type(exc).__name__}: {exc}")

        if entry["errors"]:
            entry["status"] = "unknown" if submission_started else "failed"
        journal["entries"][fingerprint] = dict(entry)
        batch.set("journal", journal)
        results["rows"].append(entry)
        if entry["status"] == "success":
            results["succeeded"] += 1
        else:
            results["failed_count"] += 1

    if args.format == "json":
        print_json(results)
    else:
        print(format_publish_results(results))
    if results["failed_count"] > 0:
        sys.exit(1)


def _build_validation_results(
    rows: list[dict[str, Any]],
    valid_rows: list[dict[str, Any]],
    validation_errors: list[dict[str, Any]],
    *,
    mode: str,
) -> dict[str, Any]:
    results: dict[str, Any] = {
            "mode": "dry-run",
            "total": len(rows),
            "dry_run_valid": len(valid_rows),
            "dry_run_invalid": len(validation_errors),
            "needs_edit_count": len(validation_errors),
            "succeeded": 0,
            "failed_count": 0,
            "rows": [],
            "validation_errors": validation_errors,
        }
    if mode == "needs-edit":
        results["mode"] = "needs-edit"

    for idx, row in enumerate(valid_rows):
        results["rows"].append({
            "index": idx + 1,
            "creator_username": row.get("creator_username", ""),
            "platform": row.get("platform", ""),
            "media_type": _row_media_type(row),
            "title": row.get("title", ""),
            "video_file": row.get("video_file", ""),
            "image_files": row.get("image_files", ""),
            "scheduled_at": row.get("scheduled_at", ""),
            "timezone": row.get("timezone", ""),
            "product_id": row.get("product_id", ""),
            "product_title": row.get("product_title", ""),
            "publish_options": row.get("_options", {}),
            "status": "dry-run",
        })
    for ve in validation_errors:
        results["rows"].append({
            "index": ve["index"],
            "creator_username": ve["row"].get("creator_username", ""),
            "platform": ve["row"].get("platform", ""),
            "media_type": _row_media_type(ve["row"]),
            "title": ve["row"].get("title", ""),
            "video_file": ve["row"].get("video_file", ""),
            "image_files": ve["row"].get("image_files", ""),
            "scheduled_at": ve["row"].get("scheduled_at", ""),
            "status": "needs-edit",
            "errors": ve["errors"],
        })
    return results


def _item_can_publish_photo(item: dict[str, Any]) -> bool:
    """pageList 原始 item 是否可发带货图文。"""
    summary = {
        "username": item.get("username") or "",
        "authSource": item.get("authSource") or item.get("auth_source") or "",
        "permissions": extract_permissions(item),
    }
    ok, _ = creator_can_publish_photo(summary)
    return ok


def _looks_like_image_filenames(names: list[str]) -> bool:
    """文件名是否全部为支持的图片扩展名。"""
    if not names:
        return False
    return all(Path(n).suffix.lower() in IMAGE_EXTENSIONS for n in names)


def _row_media_type(row: dict[str, Any]) -> str:
    """解析行媒体类（刻意不做激进推断）。

    优先级：
    1. 显式「媒体类」列（video / photo / 中文别名）
    2. 仅当媒体类为空且「图片文件名」有值 → photo
    3. 默认 video

    不会因为「视频文件名」是 .jpg 等就当成图文，避免填错列却进图文链路。
    """
    raw = (row.get("media_type") or "").strip()
    if raw:
        try:
            return parse_media_type(raw)
        except SystemExit:
            return "video"
    if row.get("image_files"):
        return "photo"
    return "video"


def _row_media_filenames(row: dict[str, Any]) -> list[str]:
    """取出该行需要上传的媒体文件名列表。

    图文只认「图片文件名」；视频只认「视频文件名」。互不顶替，方便报「媒体类型填错了」。
    """
    if _row_media_type(row) == "photo":
        return split_media_filenames(row.get("image_files"))
    return [row["video_file"]] if row.get("video_file") else []


def _resolve_media_path(folder: Path, name: str) -> Path:
    path = folder / name
    if path.is_file():
        return path
    if path.exists():
        raise SystemExit(f"媒体路径不是文件：{name}")
    # glob accepts relative patterns only. Absolute paths are always literal.
    if Path(name).is_absolute():
        raise SystemExit(f"媒体文件不存在：{name}")
    try:
        candidates = [p for p in folder.glob(name) if p.is_file()]
    except (NotImplementedError, ValueError, OSError):
        raise SystemExit(f"媒体路径无效：{name}") from None
    if len(candidates) == 1:
        return candidates[0]
    if len(candidates) > 1:
        raise SystemExit(f"媒体匹配多个文件，请填写明确文件名：{name}")
    raise SystemExit(f"媒体文件不存在：{name}")


def _row_music_info(row: dict[str, Any]) -> dict[str, str] | None:
    music_id = (row.get("music_id") or "").strip()
    if not music_id:
        return None
    return {
        "id": music_id,
        "title": (row.get("music_title") or "").strip(),
        "author": (row.get("music_author") or "").strip(),
        "duration": (row.get("music_duration") or "").strip(),
    }


def _validate_row(row: dict[str, str], idx: int, folder: Path) -> list[str]:
    """逐行校验，返回错误信息列表。"""
    errors: list[str] = []

    creator = (row.get("creator_username") or "").strip()
    if not creator:
        errors.append("creator_username 为空")

    platform = (row.get("platform") or "").strip()
    if platform not in SUPPORTED_PLATFORMS:
        errors.append(f"platform 无效：{platform}（可选：{', '.join(SUPPORTED_PLATFORMS)}）")

    raw_media = (row.get("media_type") or "").strip()
    if raw_media:
        try:
            media_type = parse_media_type(raw_media)
        except SystemExit as exc:
            errors.append(str(exc))
            media_type = "video"
    else:
        media_type = _row_media_type(row)

    if media_type == "photo" and platform and platform not in ("tiktok_shop", "tiktok_business"):
        errors.append("带货图文仅支持 platform=tiktok_shop")

    title = (row.get("title") or "").strip()
    if not title:
        errors.append("title 为空")
    elif len(title) > (POST_TITLE_MAX_LENGTH if platform == "tiktok_shop" else 2000):
        errors.append("文案超过当前发布场景字符限制（带货4000，非带货2000）")
    try:
        options = parse_options(row.get("publish_options"))
        validate_scenario(options, platform, media_type)
        if options.get("coverFile"):
            cover_path = _resolve_media_path(folder, options["coverFile"])
            if cover_path.suffix.lower() not in (".jpg", ".jpeg", ".png", ".webp") or not 0 < cover_path.stat().st_size <= 10 * 1024 * 1024:
                errors.append("封面需为JPG/PNG/WEBP且不超过10MB")
    except SystemExit as exc:
        errors.append(str(exc))

    if platform == "tiktok_shop":
        product_id = (row.get("product_id") or "").strip()
        if not product_id:
            errors.append("带货 (tiktok_shop) 必须填写 产品ID")
        product_title = (row.get("product_title") or "").strip()
        if not product_title:
            errors.append("带货 (tiktok_shop) 必须填写 购物车标题")
        elif has_unsupported_plain_text(product_title, PRODUCT_TITLE_MAX_LENGTH):
            errors.append(f"购物车标题不能超过 {PRODUCT_TITLE_MAX_LENGTH} 字符，且不能包含表情、标点或特殊符号")

    if platform == "tiktok_shop" and (row.get("product_source") or "SHOP") not in ("SHOP", "SHOWCASE"):
        errors.append("商品来源必须为 SHOP 或 SHOWCASE")
    if media_type == "video" and len(_row_media_filenames(row)) > 1:
        errors.append("每条视频任务只能有一个视频文件")
    scheduled_at = (row.get("scheduled_at") or "").strip()
    if scheduled_at:
        import re
        if not re.match(r"^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$", scheduled_at):
            errors.append(f"scheduled_at 格式错误：{scheduled_at}（需要 YYYY-MM-DD HH:MM）")

    tz_raw = (row.get("timezone") or "").strip()
    if tz_raw:
        try:
            tz = parse_timezone(tz_raw)
            if scheduled_at:
                parse_datetime_to_epoch_ms(scheduled_at, tz)
        except SystemExit as exc:
            errors.append(str(exc))
    elif scheduled_at:
        errors.append("scheduled_at 已填写时，timezone 不能为空")

    image_names = split_media_filenames(row.get("image_files"))
    video_names = [row["video_file"]] if row.get("video_file") else []

    # 列填错时直接说清楚，避免被当成权限/图片规格问题
    if media_type == "video":
        if image_names:
            errors.append(
                "媒体类为视频时不要填「图片文件名」；发图文请把媒体类改为 photo/图文，图片写在「图片文件名」"
            )
        if video_names and _looks_like_image_filenames(video_names):
            errors.append(
                "「视频文件名」看起来是图片（"
                + ", ".join(video_names[:3])
                + ("…" if len(video_names) > 3 else "")
                + "）。发图文请：媒体类=photo/图文，并把文件写到「图片文件名」字段"
            )
    elif media_type == "photo":
        if video_names and not image_names:
            errors.append(
                "带货图文请把图片写在「图片文件名」字段（按顺序传图片数组），不要写在「视频文件名」"
            )
        elif video_names and image_names:
            errors.append("带货图文只需填「图片文件名」，请清空「视频文件名」避免混淆")

    media_names = _row_media_filenames(row)
    if not media_names:
        if media_type == "photo":
            errors.append(
                f"图片文件名为空（至少 1 张、最多 {PHOTO_MAX_IMAGES} 张，多图用逗号分隔，如 a.jpg,b.jpg）"
            )
        else:
            errors.append("视频文件名为空")
    elif media_type == "photo":
        resolved: list[Path] = []
        missing = False
        for name in media_names:
            try:
                resolved.append(_resolve_media_path(folder, name))
            except SystemExit:
                errors.append(f"图片文件不存在：{name}")
                missing = True
        if not missing:
            if platform == "tiktok_business":
                from .image_utils import read_image_dimensions
                if not 1 <= len(resolved) <= 15:
                    errors.append("不带货图文需1～15张图片")
                for photo in resolved:
                    if photo.suffix.lower() not in (".jpg", ".jpeg", ".webp"):
                        errors.append("不带货图文只支持JPG/JPEG/WEBP")
                    if not 0 < photo.stat().st_size <= 10 * 1024 * 1024 or not read_image_dimensions(photo):
                        errors.append(f"图片损坏、为空或超过10MB：{photo.name}")
            else:
                errors.extend(validate_photo_files(resolved))
    else:
        for name in media_names:
            try:
                _resolve_media_path(folder, name)
            except SystemExit:
                errors.append(f"视频文件不存在：{name}")

    music_id = (row.get("music_id") or "").strip()

    return errors


def _video_type_from_rows(rows: list[dict[str, Any]]) -> str:
    media_types = {_row_media_type(row) for row in rows}
    platforms = {row.get("platform") for row in rows if row.get("platform")}
    if media_types == {"photo"} and platforms == {"tiktok_shop"}:
        return "带货图文"
    if platforms == {"tiktok_shop"}:
        return "带货"
    if platforms == {"tiktok_business"}:
        return "不带货图文" if media_types == {"photo"} else "不带货视频"
    return "混合"


# ── fill ─────────────────────────────────────────────────────

def command_products_search(args: argparse.Namespace) -> None:
    username = args.creator_username.strip()
    platform = args.platform or "tiktok_shop"
    source = args.source or "shop"

    require_api_key()

    creator_info = resolve_creator_batch([username], platform=platform)[0].get(username.lower())
    if not creator_info:
        raise SystemExit(f"未找到创作者账号：{username}")

    # 商品接口 id 为账号表整数主键，不是 creatorId（长字符串）
    account_id = (creator_info.get("id") or "").strip()
    if not account_id:
        raise SystemExit(
            f"创作者 {username} 缺少账号 id（pageList 的 id 字段），无法查询店铺/橱窗商品"
        )

    if source == "shop":
        result = list_shop_products(
            creator_id=account_id,
            page_size=args.page_size,
            title_keyword=args.keyword or None,
        )
    else:
        from .api import list_showcase_products
        result = list_showcase_products(
            creator_id=account_id,
            page_size=args.page_size,
        )

    data = result.get("data") or {}
    products = data.get("products") or []

    if args.keyword and source == "shop":
        keyword = args.keyword.strip().lower()
        products = [p for p in products if keyword in (p.get("title") or "").lower()]

    if args.format == "json":
        print_json({"products": products, "total": len(products)})
        return

    print(format_products(products, source))


# ── argparse helpers ─────────────────────────────────────────

def add_format_argument(parser: argparse.ArgumentParser, default: str = "json") -> None:
    parser.add_argument("--format", choices=("json", "text"), default=default, help="输出格式。")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="灵途批量视频发布。")
    subparsers = parser.add_subparsers(dest="command", required=True)

    from .workflow import command_preview, command_status
    p = subparsers.add_parser('preview', help='直接预览素材、文案和排期，不生成方案文件')
    p.add_argument('--media-folder')
    p.add_argument('--items', help='完整发布条目JSON数组；由Agent直接传参，不写文件')
    p.add_argument('--batch', help='修改已有预览；已开始提交的批次不可编辑')
    p.add_argument('--platform', choices=SUPPORTED_PLATFORMS, default='tiktok_shop')
    p.add_argument('--media-type', choices=SUPPORTED_MEDIA_TYPES, default='video')
    p.add_argument('--creators', default='')
    p.add_argument('--distribution', choices=('distribute', 'all'))
    p.add_argument('--date', default='')
    p.add_argument('--count', type=int, default=3)
    p.add_argument('--times', default='')
    p.add_argument('--skip-existing-days', action='store_true')
    p.add_argument('--timezone', default='')
    p.add_argument('--region', default='')
    p.add_argument('--title', default='')
    p.add_argument('--product-id', default='')
    p.add_argument('--product-title', default='')
    p.add_argument('--settings', default='{}', help='发布设置JSON对象，由Agent直接传参')
    p.set_defaults(func=command_preview)
    p = subparsers.add_parser('status', help='查看批次提交记录并刷新平台状态')
    p.add_argument('--batch', required=True)
    p.add_argument('--refresh', action='store_true')
    p.set_defaults(func=command_status)
    from .extras import add_commands
    add_commands(subparsers)

    # creators
    p = subparsers.add_parser("creators", help="列出已授权的创作者账号。")
    p.add_argument("--platform", choices=SUPPORTED_PLATFORMS, default=None, help="筛选平台。")
    p.add_argument("--username", default="", help="按用户名搜索。")
    p.add_argument("--region", "--country", dest="region", default="", help="地区筛选，仅 tiktok_shop 带货达人列表支持。")
    p.add_argument(
        "--has-photo-permission",
        action="store_true",
        help="仅拉取有带货图文权限的账号（查询参数 hasPhotoPermission=true）。",
    )
    p.add_argument("--page-size", type=int, default=200, help="每页数量。")
    add_format_argument(p, default="json")
    p.set_defaults(func=command_creators)

    # publish
    p = subparsers.add_parser("publish", help="复核预览，用户确认后提交。")
    p.add_argument("--batch", required=True, help="预览返回的批次ID。")
    p.add_argument("--date", default="", help="自动排期日期 YYYY-MM-DD（未填时间的行必传）。")
    p.add_argument("--confirm", action="store_true", help="确认发布（默认 dry-run）。")
    p.add_argument("--retry-failed", action="store_true", help="重试明确在提交前失败的条目；已提交或状态不明的条目仍跳过。")
    p.add_argument("--sleep-ms", type=int, default=500, help="每行操作间隔毫秒，默认 500。")
    add_format_argument(p, default="json")
    p.set_defaults(func=command_publish)

    # products
    pp = subparsers.add_parser("products", help="商品查询（子命令）。")
    pps = pp.add_subparsers(dest="products_command", required=True)
    ps = pps.add_parser("search", help="搜索创作者的商品。")
    ps.add_argument("--creator-username", required=True, help="创作者用户名。")
    ps.add_argument("--platform", choices=SUPPORTED_PLATFORMS, default="tiktok_shop", help="平台。")
    ps.add_argument("--source", choices=("shop", "showcase"), default="shop", help="商品来源。")
    ps.add_argument("--keyword", default="", help="商品标题关键词。")
    ps.add_argument("--page-size", type=int, default=20, help="每页数量。")
    add_format_argument(ps, default="json")
    ps.set_defaults(func=command_products_search)

    return parser


def main() -> None:
    parser = build_parser()
    args = parser.parse_args()
    args.func(args)


def run() -> None:
    try:
        main()
    except KeyboardInterrupt:
        sys.exit(130)
