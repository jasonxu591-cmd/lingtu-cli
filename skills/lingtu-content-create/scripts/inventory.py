#!/usr/bin/env python3
"""Inventory selected product media, retaining original paths and same-stem companions."""

import argparse
from collections import Counter, defaultdict
import hashlib
import json
import os
from pathlib import Path, PureWindowsPath
import sys


HEIC = {".heic", ".heif"}
MEDIA = HEIC | {
    ".jpg", ".jpeg", ".png", ".webp", ".avif", ".gif", ".bmp", ".tiff", ".tif",
    ".mov", ".mp4", ".m4v", ".webm", ".mkv",
}


def raise_walk_error(error):
    raise error


def gather_files(root, inputs):
    roots = set()
    for raw in inputs:
        rel = Path(raw)
        if rel.is_absolute() or PureWindowsPath(raw).drive or ".." in rel.parts:
            raise ValueError(f"请传入产品目录内的相对路径：{raw}")
        if any(part.startswith(".") for part in rel.parts):
            continue
        if any((root / ancestor).is_symlink() for ancestor in (rel, *rel.parents)):
            continue
        path = root / rel
        if not path.is_dir() and not path.is_file():
            raise ValueError(f"未找到输入文件或目录：{raw}")
        if path.is_file() and path.suffix.lower() not in MEDIA:
            raise ValueError(f"不支持的媒体文件类型：{raw}")
        roots.add(rel)

    files = set()
    for rel in roots:
        if any(parent in roots for parent in rel.parents):
            continue
        path = root / rel
        if path.is_file():
            files.add(rel)
            continue
        for folder, directories, names in os.walk(path, onerror=raise_walk_error):
            base = Path(folder)
            directories[:] = [d for d in directories
                              if not d.startswith(".") and not (base / d).is_symlink()]
            for name in names:
                item = base / name
                if (item.suffix.lower() in MEDIA and not name.startswith(".")
                        and not item.is_symlink() and item.is_file()):
                    files.add(item.relative_to(root))
    return sorted(files, key=lambda rel: rel.as_posix())


def file_info(root, rel):
    digest = hashlib.sha256()
    size = 0
    with (root / rel).open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
            size += len(block)
    return {"path": rel.as_posix(), "bytes": size, "sha256": digest.hexdigest()}


def inventory(root, inputs):
    if not root.is_dir():
        raise ValueError(f"找不到产品目录：{root}")
    groups = defaultdict(list)
    first_seen = {}
    counts = Counter()
    total_bytes = 0
    duplicates = 0
    for rel in gather_files(root, inputs):
        item = file_info(root, rel)
        original = first_seen.setdefault(item["sha256"], item["path"])
        if original != item["path"]:
            item["duplicate_of"] = original
            duplicates += 1
        groups[(rel.parent.as_posix(), rel.stem)].append(item)
        counts[rel.suffix.lower()] += 1
        total_bytes += item["bytes"]

    captures = []
    pairs = 0
    for (folder, stem), files in groups.items():
        stills = [f["path"] for f in files if Path(f["path"]).suffix.lower() in HEIC]
        movies = [f["path"] for f in files if Path(f["path"]).suffix.lower() == ".mov"]
        heic = stills[0] if len(stills) == 1 else None
        mov = movies[0] if len(movies) == 1 else None
        if heic and mov:
            pairs += 1
        captures.append({"group": folder, "stem": stem, "heic": heic, "mov": mov, "files": files})
    totals = {"captures": len(captures), "files": sum(counts.values()), "bytes": total_bytes,
              "duplicate_files": duplicates, "heic_mov_pairs": pairs,
              "by_extension": dict(sorted(counts.items()))}
    return {"path_base": root.name + "/", "totals": totals, "captures": captures}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("product_dir", metavar="PRODUCT_DIR", type=Path)
    parser.add_argument("inputs", nargs="+", metavar="INPUT")
    args = parser.parse_args()
    try:
        data = inventory(args.product_dir.expanduser().resolve(), args.inputs)
        encoded = json.dumps(data, ensure_ascii=False, indent=2) + "\n"
        sys.stdout.buffer.write(encoded.encode("utf-8"))
    except (OSError, ValueError) as error:
        print(f"盘点失败：{error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
