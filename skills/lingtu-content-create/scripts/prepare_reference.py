#!/usr/bin/env python3
"""从原始实拍导出 sRGB 参考图，支持局部裁切或两张图左右对照。"""
import argparse
import io
import os
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import tempfile

try:
    from PIL import Image, ImageCms, ImageOps, UnidentifiedImageError
except ImportError:
    raise SystemExit("生成参考图需要支持 ImageCms 的 Pillow，请使用已安装 Pillow 的 Python。")


FORMATS = {".jpg": "JPEG", ".jpeg": "JPEG", ".png": "PNG", ".webp": "WEBP"}
SRGB = ImageCms.ImageCmsProfile(ImageCms.createProfile("sRGB"))
# LittleCMS inserts the current time into its built-in ICC header. Pin that
# field so rerunning the same recipe produces the same file fingerprint.
_profile = SRGB.tobytes()
SRGB_BYTES = _profile[:24] + struct.pack(">6H", 2000, 1, 1, 0, 0, 0) + _profile[36:84] + bytes(16) + _profile[100:]


def convert_pixels(source):
    """Apply orientation and color profile, then discard the camera metadata."""
    image = ImageOps.exif_transpose(source)
    alpha = None
    if "A" in image.getbands() or "transparency" in image.info:
        alpha = image.convert("RGBA").getchannel("A")
    embedded = image.info.get("icc_profile")
    if embedded:
        profile = ImageCms.ImageCmsProfile(io.BytesIO(embedded))
        space = profile.profile.xcolor_space.strip()
        mode = {"RGB": "RGB", "CMYK": "CMYK", "GRAY": "L", "Lab": "LAB"}.get(space)
        if mode is None:
            raise ValueError(f"尚不支持输入 ICC 颜色空间 {space}，请先导出带 sRGB 配置的图片")
        rgb = ImageCms.profileToProfile(image.convert(mode), profile, SRGB, outputMode="RGB")
    else:
        rgb = image.convert("RGB")
    if alpha is not None:
        rgb.putalpha(alpha)
    rgb.info.clear()
    return rgb


def decode(path):
    if path.suffix.lower() in {".heic", ".heif"}:
        try:
            import pillow_heif
        except ImportError:
            pass
        else:
            pillow_heif.register_heif_opener()
    try:
        with Image.open(path) as image:
            return convert_pixels(image)
    except UnidentifiedImageError:
        if path.suffix.lower() not in {".heic", ".heif"}:
            raise
        sips = shutil.which("sips") if sys.platform == "darwin" else None
        if not sips:
            raise ValueError("读取 HEIC/HEIF 需要 Pillow 的 HEIF 解码支持（如 pillow-heif）或 macOS sips")
    # sips uses macOS ImageIO and keeps the embedded profile on the decoded PNG.
    with tempfile.TemporaryDirectory() as folder:
        decoded = Path(folder) / "decoded.png"
        result = subprocess.run(
            [sips, "-s", "format", "png", str(path), "--out", str(decoded)],
            capture_output=True, text=True,
        )
        if result.returncode or not decoded.is_file():
            raise ValueError(f"HEIC 解码失败：{path} {result.stderr.strip()}")
        with Image.open(decoded) as image:
            return convert_pixels(image)


def on_white(image):
    if image.mode == "RGB":
        return image
    rgb = Image.new("RGB", image.size, "white")
    rgb.paste(image, (0, 0), image.getchannel("A"))
    return rgb


def side_by_side(left, right, edge):
    if edge < 2:
        raise ValueError("组合图的长边至少需要 2 像素")
    ratio = left.width / left.height + right.width / right.height
    height = max(1, int(min(left.height, right.height, edge, edge / ratio)))
    for image in (left, right):
        image.thumbnail((edge - 1, height), Image.Resampling.LANCZOS)
    canvas = Image.new("RGB", (left.width + right.width, max(left.height, right.height)), "white")
    canvas.paste(on_white(left), (0, (canvas.height - left.height) // 2))
    canvas.paste(on_white(right), (left.width, (canvas.height - right.height) // 2))
    return canvas


def prepare(args):
    source = args.source.expanduser().resolve(strict=True)
    second = args.pair.expanduser().resolve(strict=True) if args.pair else None
    out = args.output.expanduser()
    if not source.is_file() or (second and not second.is_file()):
        raise ValueError("输入应为图片文件")
    if out.is_symlink() or any(out.exists() and out.samefile(p) for p in (source, second) if p):
        raise ValueError("输出与输入同一文件或为符号链接，请另选目标")
    if out.exists() and not args.replace:
        raise ValueError("输出已存在；更新已生成的参考副本可加 --replace")
    fmt = FORMATS.get(out.suffix.lower())
    if not fmt or args.max_edge < 1:
        raise ValueError("输出应为 JPEG、PNG 或 WebP，--max-edge 应为正整数")
    image = decode(source)
    if args.crop:
        x, y, right, bottom = args.crop
        if not (0 <= x < right <= image.width and 0 <= y < bottom <= image.height):
            raise ValueError(f"裁框超出转正后原图 {image.width}×{image.height}，需要左上和右下坐标")
        image = image.crop(tuple(args.crop))
    elif second:
        image = side_by_side(image, decode(second), args.max_edge)
    image.thumbnail((args.max_edge, args.max_edge), Image.Resampling.LANCZOS)
    if fmt == "JPEG":
        image = on_white(image)

    out.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=out.parent, prefix=".reference-", delete=False) as tmp:
        stage = Path(tmp.name)
    try:
        options = {"quality": 92} if fmt in ("JPEG", "WEBP") else {}
        image.save(stage, format=fmt, icc_profile=SRGB_BYTES, **options)
        if args.replace:
            os.replace(stage, out)
        else:
            # Link only if absent, including when two workers finish simultaneously.
            os.link(stage, out)
    finally:
        stage.unlink(missing_ok=True)
    print(f"{out}  {image.width}×{image.height}  sRGB {fmt}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path, metavar="SOURCE", help="原图；组合时为左图")
    parser.add_argument("output", type=Path, metavar="OUTPUT")
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--crop", nargs=4, type=int, metavar=("LEFT", "TOP", "RIGHT", "BOTTOM"),
                       help="转正后像素坐标，不含右、下边界")
    group.add_argument("--pair", type=Path, metavar="SECOND", help="右图，保持两张原图比例")
    parser.add_argument("--max-edge", type=int, default=1600, help="输出长边上限，默认 1600 像素")
    parser.add_argument("--replace", action="store_true", help="允许替换已有参考副本")
    args = parser.parse_args()
    try:
        prepare(args)
    except (ValueError, OSError, ImageCms.PyCMSError) as exc:
        parser.exit(1, f"参考图导出失败：{exc}\n")


if __name__ == "__main__":
    main()
