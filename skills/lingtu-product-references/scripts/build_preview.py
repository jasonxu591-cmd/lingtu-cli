#!/usr/bin/env python3
"""从商品素材索引生成带稳定编号的选图预览。"""
import argparse
import json
import math
import os
import sys
import tempfile
from pathlib import Path

try:
    from PIL import Image, ImageDraw, ImageFont, ImageOps
except ImportError:
    raise SystemExit("生成选图预览需要 Pillow。请使用已安装 Pillow 的 Python 运行。")


GROUP_NAMES = {
    "product_references": ("产品图", "Product references"),
    "selected_photos": ("实拍与场景", "Selected photos"),
    "comparison_photos": ("组合图", "Comparisons"),
    "shop_assets": ("商品页图片", "Shop images"),
}
FORMATS = {".jpg": "JPEG", ".jpeg": "JPEG", ".png": "PNG", ".webp": "WEBP"}


def local_path(root, value):
    if not isinstance(value, str) or not value.strip() or Path(value).is_absolute():
        raise ValueError(f"需要相对商品目录的文件路径，收到 {value!r}")
    target = (root / value).resolve()
    if not target.is_relative_to(root):
        raise ValueError(f"文件位于商品目录之外：{value}")
    return target


def read_sections(root, index, output):
    groups = index.get("preview_groups", [
        key for key in ("product_references", "selected_photos", "comparison_photos") if key in index
    ])
    if not isinstance(groups, list) or not all(isinstance(k, str) for k in groups):
        raise ValueError("preview_groups 应为素材数组名称的列表")
    if not groups:
        raise ValueError("没有找到可预览的素材组，请在索引中指定 preview_groups")
    if any(g in {"raw_assets", "raw_index", "captures"} for g in groups):
        raise ValueError("原片索引不能作为预览组，请选包含商品参考图的素材组")
    for records in index.values():
        if isinstance(records, list):
            for row in records:
                if isinstance(row, dict) and "path" in row:
                    files = [row["path"], *row.get("sources", [])]
                    if any(local_path(root, p) == output for p in files):
                        raise ValueError(f"预览输出路径与素材或来源文件冲突：{output}")

    seen = set()
    sections = []
    for group in groups:
        rows = index.get(group)
        if not isinstance(rows, list):
            raise ValueError(f"预览组 {group} 应为索引中的素材数组")
        active = []
        for row in rows:
            if row.get("status") in {"archived", "superseded", "已归档", "已替换"}:
                continue
            if row.get("use_mode") in {"archive_only", "仅归档", "仅预览", "选图预览"}:
                continue
            identifier = row.get("id")
            if not isinstance(identifier, str) or not identifier.strip() or identifier in seen:
                raise ValueError(f"预览编号缺失或重复：{group} / {identifier!r}")
            seen.add(identifier)
            path = local_path(root, row.get("path"))
            if not path.is_file():
                raise ValueError(f"{identifier} 缺少图片：{path}")
            caption = " · ".join(str(row[key]) for key in ("color", "view") if row.get(key))
            active.append((identifier, path, caption))
        if active:
            sections.append((group, active))
    if not sections:
        raise ValueError("没有有效的精选参考图可生成预览")
    return sections


def choose_fonts():
    # With no CJK font, English section names and stable IDs remain readable.
    candidates = [
        ("/System/Library/Fonts/PingFang.ttc", True),
        ("/System/Library/Fonts/STHeiti Medium.ttc", True),
        (str(Path(os.environ.get("WINDIR", "C:/Windows")) / "Fonts" / "msyh.ttc"), True),
        ("/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc", True),
        ("DejaVuSans.ttf", False),
    ]
    for name, cjk in candidates:
        try:
            return [ImageFont.truetype(name, size) for size in (27, 20, 15)], cjk
        except OSError:
            continue
    return [ImageFont.load_default()] * 3, False


def paste_thumbnail(canvas, path, box):
    x, y, width, height = box
    with Image.open(path) as source:
        image = ImageOps.exif_transpose(source)
        image.thumbnail((width, height), Image.Resampling.LANCZOS)
        rgba = image.convert("RGBA")
        position = (x + (width - rgba.width) // 2, y + (height - rgba.height) // 2)
        canvas.paste(rgba, position, rgba.getchannel("A"))


def draw_sheet(sections):
    (heading, label, small), cjk = choose_fonts()
    total = sum(len(rows) for _, rows in sections)
    ids = [identifier for _, rows in sections for identifier, _, _ in rows]
    card_width = max(240, math.ceil(max((label.getlength(s) for s in ids), default=0)) + 20)
    columns = min(5, max((len(rows) for _, rows in sections), default=1))
    image_height, card_height, gap, margin = 170, 232, 12, 20
    width = 2 * margin + columns * card_width + (columns - 1) * gap
    height = 76 + sum(44 + math.ceil(len(rows) / columns) * card_height for _, rows in sections)
    canvas = Image.new("RGB", (width, height), "white")
    draw = ImageDraw.Draw(canvas)
    title = "参考图选图预览" if cjk else "Reference images"
    draw.text((margin, 12), f"{title}  ·  {total}", font=heading, fill="#182b34")
    y = 56
    for group, rows in sections:
        names = GROUP_NAMES.get(group, (group, group))
        draw.text((margin, y), f"{names[0 if cjk else 1]}  ({len(rows)})", font=label, fill="#23525b")
        y += 44
        for i, (identifier, path, caption) in enumerate(rows):
            x = margin + (i % columns) * (card_width + gap)
            top = y + (i // columns) * card_height
            draw.rectangle((x, top, x + card_width - 1, top + image_height - 1), fill="#f1f3f2")
            paste_thumbnail(canvas, path, (x + 4, top + 4, card_width - 8, image_height - 8))
            draw.text((x, top + image_height + 2), identifier, font=label, fill="#17252b")
            if caption and (cjk or caption.isascii()):
                while caption and small.getlength(caption) > card_width - 6:
                    caption = caption[:-1]
                draw.text((x, top + image_height + 30), caption, font=small, fill="#475c63")
        y += math.ceil(len(rows) / columns) * card_height
    return canvas, total


def build(root, index_name):
    index_path = local_path(root, index_name)
    with index_path.open(encoding="utf-8-sig") as stream:
        index = json.load(stream)
    output = local_path(root, index.get("preview", "AI参考图/选图预览.jpg"))
    if output == index_path:
        raise ValueError("预览输出路径与索引文件冲突")
    # The raw inventory can contain unselected originals absent from asset_groups.
    if output.exists() and index.get("raw_index"):
        raw_index = local_path(root, index["raw_index"])
        if output == raw_index:
            raise ValueError("预览输出路径与原片索引冲突")
        if raw_index.is_file():
            inventory = json.loads(raw_index.read_text(encoding="utf-8-sig"))
            for capture in inventory.get("captures", []):
                sources = [capture[key] for key in ("heic", "mov", "path") if capture.get(key)]
                sources.extend(item["path"] for item in capture.get("files", []) if item.get("path"))
                if any(local_path(root, src) == output for src in sources):
                    raise ValueError(f"预览输出路径与原片冲突：{output}")
    format_name = FORMATS.get(output.suffix.lower())
    if not format_name:
        raise ValueError("预览文件扩展名应为 .jpg、.jpeg、.png 或 .webp")
    sections = read_sections(root, index, output)
    canvas, total = draw_sheet(sections)
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=output.parent, prefix=".preview-", delete=False) as tmp:
        stage = Path(tmp.name)
    try:
        options = {"quality": 90} if format_name in ("JPEG", "WEBP") else {}
        canvas.save(stage, format=format_name, **options)
        os.replace(stage, output)
    finally:
        stage.unlink(missing_ok=True)
    print(f"已生成 {total} 张参考图的选图预览：{output}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("product_dir", type=Path, metavar="PRODUCT_DIR")
    parser.add_argument("--index", default="AI参考图/素材索引.json", metavar="RELATIVE")
    args = parser.parse_args()
    try:
        build(args.product_dir.expanduser().resolve(strict=True), args.index)
    except (ValueError, OSError, TypeError, AttributeError, KeyError) as exc:
        parser.exit(1, f"生成预览失败：{exc}\n")


if __name__ == "__main__":
    main()
