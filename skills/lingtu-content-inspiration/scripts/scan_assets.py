#!/usr/bin/env python3
"""Local asset inventory only. Semantic analysis requires actually viewing images."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import sys


def scan(paths):
    files = set()
    extensions = {".jpg", ".jpeg", ".png", ".webp", ".gif", ".heic", ".heif", ".avif"}
    for raw in paths:
        root = Path(raw).expanduser()
        if not root.exists() or root.is_symlink():
            raise ValueError("素材路径不存在或为符号链接")
        if root.is_file():
            files.add(root.absolute())
        else:
            files.update(p.absolute() for p in root.rglob("*") if p.is_file() and not p.is_symlink() and not any(part.startswith(".") for part in p.relative_to(root).parts) and p.suffix.lower() in extensions)
    result, hashes = [], {}
    for path in sorted(files):
        if path.suffix.lower() not in extensions or not 0 < path.stat().st_size <= 40 * 1024 * 1024:
            raise ValueError("图片格式不支持或超过 40 MB")
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        result.append({"path": str(path), "bytes": path.stat().st_size, "sha256": digest, "duplicateOf": hashes.get(digest), "visualAnalysis": None})
        hashes.setdefault(digest, str(path))
    return {"assets": result, "note": "清单只证明文件与内容去重，不能代替实际查看图片；平台上传仅接受 10 MB 内 JPEG/PNG/WebP 静态图"}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--material", action="append", required=True)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    try:
        result = scan(args.material)
        descriptor = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, "w", encoding="utf-8") as stream:
            json.dump(result, stream, ensure_ascii=False, indent=2)
        print(json.dumps({"ok": True, "assets": len(result["assets"]), "output": str(Path(args.output).absolute())}, ensure_ascii=False))
    except (ValueError, OSError) as error:
        print(json.dumps({"ok": False, "error": str(error)}, ensure_ascii=False), file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
