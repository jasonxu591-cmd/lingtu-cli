#!/usr/bin/env python3
"""Read-only checks for a local product reference library."""

import argparse
import hashlib
import json
import re
import sys
from pathlib import Path, PureWindowsPath
from urllib.parse import unquote, urlsplit


SELECTED_GROUPS = {"product_references", "selected_photos", "comparison_photos"}
GENERATION_MODES = {"生图主参考", "生图辅助参考", "商家图辅助参考"}
READ_ONLY_MODES = {"资料核对", "规格核对", "读数核对", "买家观察"}


def local_path(root, value, label, allow_directory=False):
    if not isinstance(value, str) or not value.strip():
        raise ValueError(f"{label}: 缺少本地路径")
    if Path(value).is_absolute() or PureWindowsPath(value).drive:
        raise ValueError(f"{label}: 请使用产品目录相对路径，当前为 {value}")
    path = (root / value).resolve()
    if path != root and root not in path.parents:
        raise ValueError(f"{label}: 路径超出产品目录：{value}")
    if not path.is_file() and not (allow_directory and path.is_dir()):
        raise ValueError(f"{label}: 文件或目录不存在：{value}")
    return path


def array(value, label):
    if not isinstance(value, list):
        raise ValueError(f"{label}: 应为 JSON 数组")
    return value


def strings(value, label):
    items = array(value, label)
    if any(not isinstance(item, str) or not item.strip() for item in items):
        raise ValueError(f"{label}: 数组元素应为非空字符串")
    return items


def sha256(path):
    result = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            result.update(block)
    return result.hexdigest()


def check_markdown_links(root):
    catalog = root / "产品素材清单.md"
    if not catalog.exists():
        return
    fence = ""
    for line_no, line in enumerate(catalog.read_text(encoding="utf-8").splitlines(), 1):
        marker = re.match(r"^ {0,3}(`{3,}|~{3,})(.*)", line)
        if marker and not fence:
            fence = marker[1]
            continue
        if fence:
            if marker and marker[1].startswith(fence) and not marker[2].strip():
                fence = ""
            continue
        line = re.sub(r"(`+).*?\1", "", line)
        starts = re.finditer(r"\]\(\s*|^ {0,3}\[[^\]]+\]:\s*", line)
        for match in starts:
            tail = line[match.end():]
            if tail.startswith("<"):
                dest = tail[1:].partition(">")[0]
            else:
                # A bare Markdown destination can contain balanced parentheses.
                target = []
                depth = 0
                for char in re.findall(r"\\.|.", tail):
                    if char.isspace() or (char == ")" and depth == 0):
                        break
                    if char == "(":
                        depth += 1
                    elif char == ")":
                        depth -= 1
                    target.append(char.lstrip("\\") if len(char) == 2 else char)
                dest = "".join(target)
            parts = urlsplit(dest)
            if parts.scheme or parts.netloc or not parts.path:
                continue
            local_path(root, unquote(parts.path), f"{catalog.name}:{line_no}", True)


def check(root, index):
    if not root.is_dir():
        raise ValueError(f"找不到产品目录：{root}")
    path = local_path(root, index, "--index")
    data = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(data, dict):
        raise ValueError(f"{index}: 根节点应为 JSON 对象")
    group_names = strings(data.get("asset_groups"), "asset_groups")
    if not group_names or len(set(group_names)) != len(group_names):
        raise ValueError("asset_groups 应列出唯一的素材数组名称")
    gallery = path.parent
    preview_groups = strings(data.get("preview_groups", []), "preview_groups")
    tools_only = {
        local_path(root, data[k], k) for k in ("preview", "raw_index") if data.get(k) is not None
    }
    preview_name = data.get("preview") or "AI参考图/选图预览.jpg"
    preview_digest = None
    if (root / preview_name).is_file():
        preview = local_path(root, preview_name, "preview")
        tools_only.add(preview)
        preview_digest = sha256(preview)
    ids = {}
    excluded = set()
    images = {}
    selected = set()
    historical = set()
    replaced = {}
    for group in group_names:
        for pos, row in enumerate(array(data.get(group), group)):
            if not isinstance(row, dict):
                raise ValueError(f"{group}[{pos}]: 素材条目应为 JSON 对象")
            key = row.get("id")
            if not isinstance(key, str) or not key.strip():
                raise ValueError(f"{group}[{pos}]: 缺少有效的素材 id")
            if key in ids:
                raise ValueError(f"{group}[{pos}]: 素材 id 重复：{key}")
            ids[key] = row
            image = local_path(root, row.get("path"), key)
            images[key] = image
            mode = row.get("use_mode")
            if mode is not None and not isinstance(mode, str):
                raise ValueError(f"{key}.use_mode: 应为字符串")
            archived = row.get("status") in ("archived", "superseded", "已归档", "已替换")
            if archived or mode in ("archive_only", "仅归档"):
                historical.add(key)
            inactive = key in historical or mode in ("仅预览", "选图预览")
            if inactive or image in tools_only:
                excluded.add(key)
                if mode in GENERATION_MODES:
                    raise ValueError(f"{key}: 归档或预览素材被标记为生图参考")
            featured = group in SELECTED_GROUPS or group in preview_groups
            if not inactive and (mode in GENERATION_MODES or (featured and mode not in READ_ONLY_MODES)):
                if gallery not in image.parents or image in tools_only or image == path:
                    raise ValueError(f"{key}: 精选素材须指向图库内的独立图片：{row['path']}")
                if image.suffix.lower() not in (".jpg", ".jpeg", ".png", ".webp"):
                    raise ValueError(f"{key}: 精选图片应为 JPEG、PNG 或 WebP：{row['path']}")
                selected.add(key)
            revision = row.get("local_revision")
            if isinstance(revision, dict) and "replaced_sha256" in revision:
                field = f"{key}.local_revision.replaced_sha256"
                for digest in strings(revision["replaced_sha256"], field):
                    if not re.fullmatch("[0-9a-fA-F]{64}", digest):
                        raise ValueError(f"{field}: 无效的 SHA-256：{digest}")
                    replaced[digest.lower()] = key
            for src in strings(row.get("sources", []), f"{key}.sources"):
                local_path(root, src, f"{key}.sources")
    if not selected:
        raise ValueError("缺少可单独使用的精选参考图")
    hashes = {}
    selected_hashes = {}
    for key, row in ids.items():
        if key in selected or "sha256" in row or (replaced and key not in historical):
            image = images[key]
            if image not in hashes:
                hashes[image] = sha256(image)
            actual = hashes[image]
            if key not in historical and actual in replaced:
                raise ValueError(f"{key}: {row['path']} 命中 {replaced[actual]} 已停用的旧图指纹")
            if "sha256" in row and actual != str(row["sha256"]).lower():
                raise ValueError(f"{key}: 文件内容与 sha256 不符：{row['path']}")
            if key in selected:
                if actual == preview_digest:
                    raise ValueError(f"{key}: 精选图片与选图预览内容相同：{row['path']}")
                if actual in selected_hashes:
                    raise ValueError(f"{key}: 与 {selected_hashes[actual]} 的精选图片相同，请复用已有编号")
                selected_hashes[actual] = key
        for parent in strings(row.get("parents", []), f"{key}.parents"):
            if parent not in ids or parent == key:
                raise ValueError(f"{key}.parents: 无效的来源编号 {parent}")
    routes = array(data.get("page_lookup"), "page_lookup")
    for pos, route in enumerate(routes):
        if not isinstance(route, dict):
            raise ValueError(f"page_lookup[{pos}]: 应为 JSON 对象")
        label = f"page_lookup[{pos}] ({route.get('page', '')})"
        for field in ("primary", "optional"):
            values = route.get(field, [] if field == "optional" else None)
            for key in strings(values, f"{label}.{field}"):
                if key not in ids or key in excluded:
                    raise ValueError(f"{label}.{field}: {key} 未登记或已排除出选图范围")
    check_markdown_links(root)
    return len(ids), len(routes)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("product_dir", metavar="PRODUCT_DIR", type=Path)
    parser.add_argument("--index", default="AI参考图/素材索引.json", metavar="RELATIVE")
    args = parser.parse_args()
    try:
        assets, routes = check(args.product_dir.expanduser().resolve(), args.index)
    except (OSError, ValueError, RuntimeError) as error:
        print(f"校验失败：{error}", file=sys.stderr)
        return 1
    print(f"校验通过：{assets} 个素材编号，{routes} 条页面选图记录。")
    return 0


if __name__ == "__main__":
    sys.exit(main())
