"""Media, time and caption validation helpers."""
from __future__ import annotations
import re
import unicodedata
from .config import PRODUCT_TITLE_MAX_LENGTH, POST_TITLE_MAX_LENGTH

def parse_timezone(raw: str | None) -> str:
    """解析时区：短码 → IANA，验证 IANA 有效性，失败则报错。"""
    from .config import TIMEZONE_MAP

    if not raw or not raw.strip():
        return ""

    value = raw.strip()

    # 解析下拉格式 "America/New_York (EST)" → "America/New_York"
    match = re.match(r"^([A-Za-z/_]+)\s*\(.*\)", value)
    if match:
        value = match.group(1).strip()

    value = TIMEZONE_MAP.get(value, value)

    from zoneinfo import ZoneInfo, ZoneInfoNotFoundError
    try:
        ZoneInfo(value)
        return value
    except (ZoneInfoNotFoundError, ValueError) as exc:
        # Windows commonly has no system tzdb. A short code still needs the
        # same database as its IANA name; never let it bypass this check.
        try:
            ZoneInfo('UTC')
        except ZoneInfoNotFoundError:
            from .cli_bridge import CLIError
            raise CLIError({
                'type': 'config',
                'message': '当前发布 Python 无法加载时区数据，请为同一解释器安装 tzdata，并确保预览和提交使用相同的 PYTHONPATH。',
                'hint': 'Windows 默认优先使用 py -3；可用 py -3 -m pip install tzdata 安装。若使用项目内依赖目录，预览、run 和重试进程均需显式继承该目录的 PYTHONPATH。',
            }) from exc
        raise SystemExit(
            f"无效时区：{raw}。请使用 IANA 时区（如 America/New_York）"
            f"或短码（{', '.join(sorted(TIMEZONE_MAP.keys()))}）。"
        )


def parse_datetime_to_epoch_ms(scheduled_at: str, tz_iana: str) -> int:
    """'YYYY-MM-DD HH:MM' + IANA 时区 → 毫秒时间戳。"""
    from datetime import datetime
    from zoneinfo import ZoneInfo

    # Accept the same short codes and dropdown values in every time check.
    timezone = parse_timezone(tz_iana)
    try:
        dt = datetime.strptime(scheduled_at.strip(), "%Y-%m-%d %H:%M")
        tz = ZoneInfo(timezone)
        localized = dt.replace(tzinfo=tz)
        return int(localized.timestamp() * 1000)
    except ValueError as exc:
        raise SystemExit(f"时间格式错误：{scheduled_at}（需要 YYYY-MM-DD HH:MM）") from exc


def sanitize_plain_text(value: str, max_length: int, allowed_symbols: str = "") -> str:
    """清理平台不支持的表情、符号、标点，并截断到最大长度。"""
    normalized = unicodedata.normalize("NFKC", value or "")
    chars: list[str] = []
    previous_space = False
    for char in normalized:
        category = unicodedata.category(char)
        if char in allowed_symbols:
            chars.append(char)
            previous_space = False
        elif category[0] in ("L", "N") or category == "Zs" or char in ("\n", "\r", "\t"):
            if char in ("\n", "\r", "\t") or category == "Zs":
                if not previous_space:
                    chars.append(" ")
                    previous_space = True
            else:
                chars.append(char)
                previous_space = False
    return "".join(chars).strip()[:max_length]


def has_unsupported_plain_text(value: str, max_length: int, allowed_symbols: str = "") -> bool:
    """判断文本是否超长或包含平台不支持的表情/符号/标点。"""
    raw = (value or "").strip()
    return len(raw) > max_length or sanitize_plain_text(raw, max_length, allowed_symbols) != raw


def sanitize_product_title(title: str, max_length: int = PRODUCT_TITLE_MAX_LENGTH) -> str:
    """清理购物车标题：去表情和特殊符号，截断至 max_length 字符。"""
    return sanitize_plain_text(title, max_length)


def sanitize_post_title(title: str, max_length: int = POST_TITLE_MAX_LENGTH) -> str:
    """清理视频文案：去表情和特殊符号，保留 #，截断至 max_length 字符。"""
    return sanitize_plain_text(title, max_length, allowed_symbols="#")


def parse_date_for_filename(date_str: str) -> str:
    """验证并标准化日期格式 YYYY-MM-DD。"""
    import re as _re
    if not _re.match(r"^\d{4}-\d{2}-\d{2}$", date_str.strip()):
        raise SystemExit(f"日期格式错误：{date_str}（需要 YYYY-MM-DD）")
    return date_str.strip()


def parse_media_type(raw: str | None) -> str:
    """解析媒体类：video / photo（大小写不敏感，支持中文）。

    空值默认 video。可写：video / 视频 / 带货视频；photo / 图文 / 图片 / 带货图文。
    """
    value = (raw or "video").strip().lower()
    if value in ("", "video", "v", "视频", "带货视频"):
        return "video"
    if value in ("photo", "image", "p", "图文", "图片", "带货图文"):
        return "photo"
    raise SystemExit(f"无效媒体类：{raw}（可选：video/视频 或 photo/图文）")


def split_media_filenames(raw: str | None) -> list[str]:
    """解析逗号/分号/竖线分隔的媒体文件名列表。"""
    if isinstance(raw, list):
        return [str(p) for p in raw]
    if not raw or not str(raw).strip():
        return []
    parts = re.split(r"[,;|，、]", str(raw))
    return [p.strip() for p in parts if p.strip()]
