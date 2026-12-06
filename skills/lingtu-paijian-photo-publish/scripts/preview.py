"""Preview delivered image posts locally before uploading with Lingtu CLI."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import sys


MAX_FILE_SIZE = 524288000
TITLE_HEADINGS = ("推荐标题", "标题", "Title")
BODY_HEADINGS = ("TikTok 正文", "发布正文", "正文", "发布文案", "Caption")


def first_section(sections, names):
    for name in names:
        if sections.get(name):
            return sections[name]
    return ""


def inspect_series(folder):
    markdown = folder / "发布计划.md"
    sections = {
        match[1].strip(): match[2].strip()
        for match in re.finditer(r"^##[ \t]+([^\n]+)\n(.*?)(?=^#{1,2}[ \t]+|\Z)",
                                 markdown.read_text(encoding="utf-8-sig"), re.M | re.S)
    }
    product_fields = {}
    if "发布内容" in sections:
        title = ""
        caption = sections["发布内容"]
        if not caption:
            raise ValueError(f"{markdown} 的发布内容为空")
        product_fields = {"cartTitle": sections.get("购物车标题", "")}
    elif "商品内容" in sections:
        title = ""
        caption = sections["商品内容"]
        if not caption:
            raise ValueError(f"{markdown} 的商品内容为空")
        product_fields = {
            "cartTitle": sections.get("购物车标题", ""),
            "tags": sections.get("商品标签", ""),
        }
    else:
        title = first_section(sections, TITLE_HEADINGS)
        caption = first_section(sections, BODY_HEADINGS)
        inline_titles = re.findall(r"^-\s+推荐标题\s+\*\*(.+?)\*\*\s*$", caption, re.M)
        if len(inline_titles) > 1:
            raise ValueError(f"{markdown} 有多个推荐标题")
        if inline_titles:
            title = title or inline_titles[0]
        caption = re.sub(r"^-\s+(?:推荐标题|备选标题)\s+\*\*.+?\*\*[ \t]*$",
                         "", caption, flags=re.M).strip()
        if not title or not caption:
            raise ValueError(f"{markdown} 缺少可识别的标题或正文")
    numbered_images = []
    for file in folder.iterdir():
        if file.is_file() and file.suffix.lower() in (".jpg", ".jpeg"):
            if not re.fullmatch(r"[0-9]+", file.stem):
                raise ValueError(f"图片缺少页码：{file}")
            numbered_images.append((int(file.stem), file))
    numbered_images.sort()
    if not numbered_images or [i for i, _ in numbered_images] != list(range(1, len(numbered_images) + 1)):
        raise ValueError(f"{folder} 的图片缺失、重号或页码不连续")
    return {
        "series": folder.name,
        "title": title,
        "caption": caption,
        "text": "\n\n".join(part for part in (title, caption, product_fields.get("tags")) if part),
        **product_fields,
        "productCheck": sections.get("挂载前核对", ""),
        "images": [inspect_image(file) for _, file in numbered_images],
    }


def inspect_image(file):
    size = file.stat().st_size
    if not 0 < size <= MAX_FILE_SIZE or len(file.name) > 255:
        raise ValueError(f"图片大小或文件名超出接口限制：{file}")
    digest = hashlib.sha256()
    with file.open("rb") as stream:
        magic = stream.read(3)
        if magic != b"\xff\xd8\xff":
            raise ValueError(f"图片不是 JPEG：{file}")
        digest.update(magic)
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return {"path": str(file.resolve()), "name": file.name, "size": size, "sha256": digest.hexdigest()}


def preview(paths):
    folders = []
    for path in paths:
        folder = Path(path).resolve(strict=True)
        if not folder.is_dir():
            raise ValueError(f"请选择交付日期目录或系列目录：{folder}")
        if (folder / "发布计划.md").is_file():
            folders.append(folder)
        else:
            children = sorted(
                child.resolve() for child in folder.iterdir()
                if child.is_dir() and (
                    (child / "发布计划.md").is_file()
                    or any(re.fullmatch(r"[0-9]+\.jpe?g", file.name, re.I) for file in child.iterdir())
                )
            )
            if not children:
                raise ValueError(f"未找到带发布计划.md 的系列：{folder}")
            folders.extend(children)
    folders = list(dict.fromkeys(folders))
    if not 1 <= len(folders) <= 100:
        raise ValueError("每个计划支持 1–100 个图文内容组")
    return [inspect_series(folder) for folder in folders]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("paths", nargs="+", help="交付日期或图文系列目录")
    args = parser.parse_args()
    try:
        print(json.dumps(preview(args.paths), ensure_ascii=False, indent=2))
    except (ValueError, OSError) as error:
        print(str(error), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
