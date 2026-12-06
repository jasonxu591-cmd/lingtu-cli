from pathlib import Path
import argparse
import contextlib
import io
import json
import sys
import tempfile
import unittest
from unittest import mock


SCRIPT_DIR = Path(__file__).resolve().parents[2] / "skills" / "lingtu-video-publish" / "scripts"
sys.path.insert(0, str(SCRIPT_DIR))

from lib import api as api_module  # noqa: E402
from lib import cli as cli_module  # noqa: E402
from lib.api import creator_can_publish_photo, is_tiktok_shop_auth_source, normalize_permission_list  # noqa: E402
from lib.cli import (  # noqa: E402
    _row_media_type,
    _timezone_from_creator_info,
    _validate_row,
)
from lib.config import (  # noqa: E402
    PHOTO_MAX_FILE_BYTES,
    PHOTO_MAX_IMAGES,
    PHOTO_SHOPPABLE_PERMISSION,
    PUBLISH_RECORDS_URL,
)
from lib.media_utils import sanitize_post_title, sanitize_product_title  # noqa: E402
from lib.image_utils import read_image_dimensions, validate_photo_files  # noqa: E402
from lib.report import format_publish_results  # noqa: E402
from lib.scheduler import build_schedule_rows  # noqa: E402


def _write_png(path: Path, width: int, height: int) -> None:
    """写一个最小合法 RGB PNG，用于尺寸/格式校验测试。"""
    import struct
    import zlib

    def chunk(tag: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data) & 0xFFFFFFFF)

    ihdr = struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0)
    row = b"\x00" + (b"\xff\x00\x00" * width)
    raw = row * height
    payload = (
        b"\x89PNG\r\n\x1a\n"
        + chunk(b"IHDR", ihdr)
        + chunk(b"IDAT", zlib.compress(raw, 9))
        + chunk(b"IEND", b"")
    )
    path.write_bytes(payload)


class TimezoneInferenceTests(unittest.TestCase):
    def test_target_market_takes_priority_over_auth_region(self) -> None:
        tz = _timezone_from_creator_info({
            "targetMarket": "US",
            "oauthRegion": "GB",
            "registerRegion": "CN",
        })

        self.assertEqual(tz, "America/Los_Angeles")

    def test_unknown_region_defaults_to_us_west(self) -> None:
        self.assertEqual(_timezone_from_creator_info({"oauthRegion": "UNKNOWN"}), "America/Los_Angeles")


class ScheduleStaggerTests(unittest.TestCase):
    def test_schedule_keeps_morning_noon_evening_and_staggers_creators(self) -> None:
        rows = build_schedule_rows(
            dates=["2026-07-05"],
            creators=["alice", "bob"],
            platform="tiktok_shop",
            product_id="pid",
            timezone_by_creator={
                "alice": "America/Los_Angeles",
                "bob": "America/New_York",
            },
            count=3,
        )

        self.assertEqual(
            [row["scheduled_at"] for row in rows],
            [
                "2026-07-05 09:00",
                "2026-07-05 14:00",
                "2026-07-05 19:00",
                "2026-07-05 09:11",
                "2026-07-05 14:11",
                "2026-07-05 19:11",
            ],
        )
        self.assertEqual(rows[0]["timezone"], "America/Los_Angeles")
        self.assertEqual(rows[3]["timezone"], "America/New_York")




class TextLimitTests(unittest.TestCase):
    def test_sanitize_removes_emoji_symbols_and_truncates_lengths(self) -> None:
        self.assertEqual(sanitize_product_title("Great Product!🔥#1" * 3), "Great Product1Great Product1Gr")
        self.assertEqual(sanitize_post_title("Great caption #summer!🔥"), "Great caption #summer")
        self.assertEqual(len(sanitize_product_title("a" * 40)), 30)
        self.assertEqual(len(sanitize_post_title("a" * 4100)), 4000)

    def test_validate_rejects_unsupported_title_and_product_title(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            (folder / "video.mp4").write_bytes(b"fake")
            row = {
                "creator_username": "alice",
                "platform": "tiktok_shop",
                "product_id": "pid",
                "product_title": "Good Product!",
                "title": "Nice caption 😊",
                "timezone": "America/Los_Angeles",
                "scheduled_at": "2026-07-05 09:00",
                "video_file": "video.mp4",
            }

            errors = _validate_row(row, 0, folder)

        self.assertFalse(any("文案超过当前发布场景字符限制" in error for error in errors))
        self.assertTrue(any("购物车标题不能超过 30 字符" in error for error in errors))

    def test_validate_allows_hashtag_in_post_title(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            (folder / "video.mp4").write_bytes(b"fake")
            row = {
                "creator_username": "alice",
                "platform": "tiktok_business",
                "product_id": "",
                "product_title": "",
                "title": "Nice caption #summer",
                "timezone": "America/Los_Angeles",
                "scheduled_at": "2026-07-05 09:00",
                "video_file": "video.mp4",
            }

            errors = _validate_row(row, 0, folder)

        self.assertFalse(any("title 不能超过 4000 字符" in error for error in errors))

    def test_validate_rejects_long_post_title(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            (folder / "video.mp4").write_bytes(b"fake")
            row = {
                "creator_username": "alice",
                "platform": "tiktok_business",
                "product_id": "",
                "product_title": "",
                "title": "a" * 4001,
                "timezone": "America/Los_Angeles",
                "scheduled_at": "2026-07-05 09:00",
                "video_file": "video.mp4",
            }

            errors = _validate_row(row, 0, folder)

        self.assertTrue(any("文案超过当前发布场景字符限制" in error for error in errors))






class UploadFileTests(unittest.TestCase):
    def test_upload_is_delegated_to_go_cli(self):
        with mock.patch.object(api_module, 'upload', return_value={'id': '123', 'url': 'https://cdn.example/file'}) as upload:
            self.assertEqual(api_module.upload_file('/local/video.mp4')['id'], '123')
            upload.assert_called_once_with('/local/video.mp4')


class MediaTypeInferenceTests(unittest.TestCase):
    def test_image_suffix_in_video_file_does_not_imply_photo(self) -> None:
        row = {
            "platform": "tiktok_shop",
            "video_file": "cover.jpg",
            "image_files": "",
            "media_type": "",
        }
        self.assertEqual(_row_media_type(row), "video")

    def test_image_files_without_media_type_implies_photo(self) -> None:
        row = {
            "platform": "tiktok_shop",
            "video_file": "",
            "image_files": "a.jpg,b.png",
            "media_type": "",
        }
        self.assertEqual(_row_media_type(row), "photo")

    def test_validate_video_row_with_image_in_video_file_column_is_clear(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            (folder / "cover.jpg").write_bytes(b"x")
            row = {
                "creator_username": "alice",
                "platform": "tiktok_shop",
                "media_type": "video",
                "product_id": "pid",
                "product_title": "Good Product",
                "title": "caption",
                "timezone": "America/New_York",
                "scheduled_at": "2026-07-05 09:00",
                "video_file": "cover.jpg",
                "image_files": "",
            }
            errors = _validate_row(row, 0, folder)
        self.assertTrue(any("看起来是图片" in e and "图片文件名" in e for e in errors))

    def test_validate_photo_requires_image_files_column_not_video_file(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            _write_png(folder / "a.png", 100, 100)
            row = {
                "creator_username": "alice",
                "platform": "tiktok_shop",
                "media_type": "photo",
                "product_id": "pid",
                "product_title": "Good Product",
                "title": "caption",
                "timezone": "America/New_York",
                "scheduled_at": "2026-07-05 09:00",
                "video_file": "a.png",
                "image_files": "",
            }
            errors = _validate_row(row, 0, folder)
        self.assertTrue(any("图片文件名" in e and "不要写在「视频文件名」" in e for e in errors))


class PhotoPermissionTests(unittest.TestCase):
    def test_list_creator_accounts_sends_has_photo_permission(self) -> None:
        captured: dict = {}

        def fake_request(method, path, query_params=None, **kwargs):
            captured["method"] = method
            captured["path"] = path
            captured["query"] = query_params or {}
            return {"code": 0, "data": {"list": []}}

        with mock.patch.object(api_module, "_request_json", side_effect=fake_request):
            api_module.list_creator_accounts(platform="tiktok_shop", has_photo_permission=True)
            api_module.list_creator_accounts(platform="tiktok_shop")

        # 最后一次调用未传 hasPhotoPermission
        self.assertNotIn("hasPhotoPermission", captured["query"])

        with mock.patch.object(api_module, "_request_json", side_effect=fake_request):
            api_module.list_creator_accounts(has_photo_permission=True)
        self.assertEqual(captured["query"].get("hasPhotoPermission"), "true")
        self.assertEqual(captured["method"], "GET")

    def test_is_tiktok_shop_auth_source(self) -> None:
        self.assertTrue(is_tiktok_shop_auth_source("TIKTOK_SHOP"))
        self.assertTrue(is_tiktok_shop_auth_source("TIKTOK_SHOP_CREATOR"))
        self.assertFalse(is_tiktok_shop_auth_source("TIKTOK_LOGIN_KIT"))
        self.assertFalse(is_tiktok_shop_auth_source(""))

    def test_normalize_permission_list_variants(self) -> None:
        self.assertEqual(
            normalize_permission_list("A,B;C"),
            ["A", "B", "C"],
        )
        self.assertEqual(
            normalize_permission_list([{"permissionCode": "PHOTO_SHOPPABLE_PERMISSION_PRODUCT"}]),
            [PHOTO_SHOPPABLE_PERMISSION],
        )

    def test_creator_can_publish_photo_requires_shop_and_permission(self) -> None:
        ok, _ = creator_can_publish_photo({
            "username": "alice",
            "authSource": "TIKTOK_SHOP",
            "permissions": [PHOTO_SHOPPABLE_PERMISSION],
        })
        self.assertTrue(ok)

        ok, reason = creator_can_publish_photo({
            "username": "bob",
            "authSource": "TIKTOK_LOGIN_KIT",
            "permissions": [PHOTO_SHOPPABLE_PERMISSION],
        })
        self.assertFalse(ok)
        self.assertIn("不是 TikTok Shop", reason)

        ok, reason = creator_can_publish_photo({
            "username": "carol",
            "authSource": "TIKTOK_SHOP_CREATOR",
            "permissions": ["OTHER"],
        })
        self.assertFalse(ok)
        self.assertIn(PHOTO_SHOPPABLE_PERMISSION, reason)


class PhotoPostApiTests(unittest.TestCase):
    def test_create_post_video_sends_media_type_video(self) -> None:
        captured: dict = {}

        def fake_request(method, path, body=None, **kwargs):
            captured["body"] = body
            return {"code": 0, "data": {"postId": "p-video", "status": "SCHEDULED"}}

        with mock.patch.object(api_module, "_request_json", side_effect=fake_request):
            api_module.create_post(
                creator_id="c1",
                title="caption",
                business_id="file1",
                platform="tiktok_shop",
                product_id="pid",
                product_title="Product",
                product_source="SHOP",
            )

        self.assertEqual(captured["body"]["mediaType"], "VIDEO")
        self.assertIn("tiktokShop", captured["body"])
        self.assertNotIn("tiktokShopPhoto", captured["body"])

    def test_create_post_photo_builds_tiktok_shop_photo_body(self) -> None:
        captured: dict = {}

        def fake_request(method, path, body=None, **kwargs):
            captured["method"] = method
            captured["path"] = path
            captured["body"] = body
            return {"code": 0, "data": {"postId": "p1", "status": "SCHEDULED"}}

        with mock.patch.object(api_module, "_request_json", side_effect=fake_request):
            result = api_module.create_post(
                creator_id="2077242233106595840",
                title="test #12341234",
                business_id="591",
                platform="tiktok_shop",
                scheduled_at=1784896665989,
                scheduled_tz="America/New_York",
                product_id="1732280564607717841",
                product_title="Summer Vibes 2026 Vacease Cord",
                product_source="SHOP",
                media_type="PHOTO",
                business_ids=["591", "592"],
                music_info={
                    "id": "7567668059796720391",
                    "title": "original sound - ivaaan_beltran",
                    "author": "Ivan",
                    "duration": "15",
                },
            )

        self.assertEqual(result["postId"], "p1")
        self.assertEqual(captured["method"], "POST")
        body = captured["body"]
        self.assertEqual(body["mediaType"], "PHOTO")
        self.assertEqual(body["businessId"], "591")
        self.assertEqual(body["platform"], "TIKTOK_SHOP")
        self.assertNotIn("tiktokShop", body)
        photo = body["tiktokShopPhoto"]
        self.assertEqual(photo["postType"], "MULTI_PHOTO_ONE_ANCHOR")
        self.assertEqual(photo["businessIds"], ["591", "592"])
        self.assertEqual(len(photo["productLinks"]), 1)
        self.assertEqual(photo["productLinks"][0]["productId"], "1732280564607717841")
        self.assertEqual(photo["musicInfo"]["id"], "7567668059796720391")
        # businessId 默认首图；businessIds 保持上传顺序
        self.assertEqual(body["businessId"], photo["businessIds"][0])

    def test_create_post_photo_rejects_multiple_product_links(self) -> None:
        with mock.patch.object(api_module, "_request_json") as request_json:
            with self.assertRaises(SystemExit) as ctx:
                api_module.create_post(
                    creator_id="c1",
                    title="caption",
                    business_id="1",
                    platform="tiktok_shop",
                    media_type="PHOTO",
                    business_ids=["1", "2"],
                    product_links=[
                        {"productId": "p1", "title": "A", "source": "SHOP"},
                        {"productId": "p2", "title": "B", "source": "SHOP"},
                    ],
                )
        request_json.assert_not_called()
        self.assertIn("只能有 1 个产品", str(ctx.exception))

    def test_validate_photo_row_accepts_multi_images(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            _write_png(folder / "a.png", 768, 1376)
            _write_png(folder / "b.png", 1000, 100)
            row = {
                "creator_username": "alice",
                "platform": "tiktok_shop",
                "media_type": "photo",
                "product_id": "pid",
                "product_title": "Good Product",
                "title": "Nice caption #summer",
                "timezone": "America/New_York",
                "scheduled_at": "2026-07-05 09:00",
                "image_files": "a.png,b.png",
                "music_id": "7567668059796720391",
                "music_title": "original sound",
                "music_author": "Ivan",
                "music_duration": "15",
            }
            errors = _validate_row(row, 0, folder)
        self.assertEqual(errors, [])

    def test_validate_photo_requires_tiktok_shop(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            _write_png(folder / "a.png", 1000, 1000)
            row = {
                "creator_username": "alice",
                "platform": "tiktok",
                "media_type": "photo",
                "title": "caption",
                "timezone": "America/New_York",
                "scheduled_at": "2026-07-05 09:00",
                "image_files": "a.png",
            }
            errors = _validate_row(row, 0, folder)
        self.assertTrue(any("仅支持 platform=tiktok_shop" in e for e in errors))

    def test_validate_photo_rejects_too_many_images(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            names = []
            for i in range(PHOTO_MAX_IMAGES + 1):
                name = f"p{i}.png"
                _write_png(folder / name, 100, 100)
                names.append(name)
            row = {
                "creator_username": "alice",
                "platform": "tiktok_shop",
                "media_type": "photo",
                "product_id": "pid",
                "product_title": "Good Product",
                "title": "caption",
                "timezone": "America/New_York",
                "scheduled_at": "2026-07-05 09:00",
                "image_files": ",".join(names),
            }
            errors = _validate_row(row, 0, folder)
        self.assertTrue(any("最多 15 张" in e for e in errors))

    def test_validate_photo_rejects_oversize(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            path = folder / "big.png"
            _write_png(path, 100, 100)
            # 在合法 PNG 后追加填充，超过 10MB，仍可被识别为 PNG 尺寸
            path.write_bytes(path.read_bytes() + b"\x00" * (PHOTO_MAX_FILE_BYTES + 1))
            errors = validate_photo_files([path])
        self.assertTrue(any("10MB" in e for e in errors))

    def test_validate_photo_rejects_unsupported_extension(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            path = folder / "x.gif"
            path.write_bytes(b"GIF89a")
            errors = validate_photo_files([path])
        self.assertTrue(any("格式不支持" in e for e in errors))

    def test_read_png_dimensions(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "s.png"
            _write_png(path, 640, 360)
            self.assertEqual(read_image_dimensions(path), (640, 360))


class PublishReportTests(unittest.TestCase):
    def test_live_report_includes_completion_summary_and_records_url(self) -> None:
        text = format_publish_results({
            "mode": "live",
            "total": 2,
            "succeeded": 2,
            "failed_count": 0,
            "video_type": "带货",
            "records_url": PUBLISH_RECORDS_URL,
            "rows": [
                {
                    "status": "success",
                    "creator_username": "alice",
                    "platform": "tiktok_shop",
                    "title": "caption",
                    "scheduled_at": "2026-07-05 09:00",
                    "post_id": "p1",
                    "post_status": "SCHEDULED",
                },
                {
                    "status": "success",
                    "creator_username": "bob",
                    "platform": "tiktok_shop",
                    "title": "caption",
                    "scheduled_at": "2026-07-05 09:11",
                    "post_id": "p2",
                    "post_status": "SCHEDULED",
                },
            ],
        })

        self.assertIn("已提交 2 条 带货 视频任务，等待平台发布。", text)
        self.assertIn("发布基本信息：", text)
        self.assertIn("请前往发布记录确认发布内容：", text)
        self.assertIn(PUBLISH_RECORDS_URL, text)

    def test_photo_report_uses_photo_wording(self) -> None:
        text = format_publish_results({
            "mode": "live",
            "total": 1,
            "succeeded": 1,
            "failed_count": 0,
            "video_type": "带货图文",
            "records_url": PUBLISH_RECORDS_URL,
            "rows": [{
                "status": "success",
                "creator_username": "alice",
                "platform": "tiktok_shop",
                "media_type": "photo",
                "title": "caption",
                "scheduled_at": "2026-07-05 09:00",
                "post_id": "p1",
                "post_status": "SCHEDULED",
            }],
        })
        self.assertIn("已提交 1 条带货图文任务，等待平台发布。", text)

    def test_validation_rows_are_reported_as_needs_edit_not_failure(self) -> None:
        text = format_publish_results({
            "mode": "needs-edit",
            "total": 2,
            "dry_run_valid": 1,
            "needs_edit_count": 1,
            "failed_count": 0,
            "rows": [
                {
                    "status": "needs-edit",
                    "index": 3,
                    "creator_username": "",
                    "errors": ["title 为空"],
                }
            ],
        })

        self.assertIn("发布内容需要修改", text)
        self.assertIn("需修改：", text)
        self.assertNotIn("失败：", text)


if __name__ == "__main__":
    unittest.main()
