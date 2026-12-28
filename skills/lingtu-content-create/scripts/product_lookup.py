"""Resolve local product references without changing the library or uploading files."""
import argparse
import hashlib
import json
from pathlib import Path, PureWindowsPath

MODES = {"生图主参考", "生图辅助参考", "商家图辅助参考"}


def local_file(root, value):
    path = Path(value)
    if path.is_absolute() or PureWindowsPath(value).anchor:
        raise ValueError("仅接受商品目录内的相对路径")
    path = (root / path).resolve()
    if root not in path.parents or not path.is_file():
        raise ValueError(f"素材不存在或超出商品目录：{value}")
    return path


def lookup(root, page, color):
    root = root.resolve()
    index = local_file(root, "AI参考图/素材索引.json")
    data = json.loads(index.read_text(encoding="utf-8"))
    groups = data.get("asset_groups", ["product_references", "selected_photos",
                                       "comparison_photos", "shop_assets"])
    preview = data.get("preview") or "AI参考图/选图预览.jpg"
    excluded = set()
    if (root / preview).is_file():
        excluded.add(hashlib.sha256(local_file(root, preview).read_bytes()).hexdigest())
    assets = {}
    for group in groups:
        for item in data.get(group, []):
            key = item["id"]
            if key in assets:
                raise ValueError(f"素材编号重复：{key}")
            excluded.update(h.lower() for h in item.get("local_revision", {}).get("replaced_sha256", []))
            assets[key] = (group, item)

    rows = [row for row in data["page_lookup"] if row["page"] == page
            and (not color or row.get("color") == color)]
    if len(rows) != 1:
        raise ValueError("未唯一匹配页面和色款，请核对 page_lookup")
    row = rows[0]
    result = []
    for role in ("primary", "optional"):
        for key in row.get(role, []):
            group, item = assets[key]
            if item.get("status") in ("archived", "superseded", "已归档", "已替换"):
                continue
            mode = item.get("use_mode")
            if not mode and group in ("product_references", "selected_photos", "comparison_photos"):
                mode = "待看图核实用途"
            elif mode not in MODES:
                continue
            wanted = color or row.get("color")
            if wanted and item.get("color") and item["color"] != wanted:
                continue
            path = local_file(root, item["path"])
            if index.parent not in path.parents or path.suffix.lower() not in (".jpg", ".jpeg", ".png", ".webp"):
                raise ValueError(f"请使用图库内的独立图片：{key}")
            digest = hashlib.sha256(path.read_bytes()).hexdigest()
            if digest in excluded:
                continue
            if item.get("sha256") and digest != item["sha256"].lower():
                raise ValueError(f"素材内容已变化，请先核对：{key}")
            result.append(dict(id=key, path=str(path), role=role, use_mode=mode,
                               color=item.get("color"), view=item.get("view")))
    if not result:
        raise ValueError("没有可用于生成的参考图，请核对用途或补充实拍")
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("product_dir", type=Path)
    parser.add_argument("--page", required=True)
    parser.add_argument("--color")
    args = parser.parse_args()
    try:
        print(json.dumps(lookup(args.product_dir, args.page, args.color), ensure_ascii=False))
    except (OSError, KeyError, TypeError, ValueError, AttributeError) as error:
        parser.error(str(error))
