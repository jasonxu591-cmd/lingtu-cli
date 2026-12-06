from __future__ import annotations
import argparse
import io
import json
import os
from pathlib import Path
import runpy
import sys
import tempfile
import unittest
from contextlib import redirect_stdout, redirect_stderr
from unittest import mock
from zoneinfo import ZoneInfoNotFoundError

SCRIPTS = Path(__file__).resolve().parents[2] / 'skills' / 'lingtu-video-publish' / 'scripts'
sys.path.insert(0, str(SCRIPTS))
from lib import cli
from lib.media_utils import parse_timezone, parse_datetime_to_epoch_ms
from lib.cli_bridge import CLIError
from lib.state import Batch


class PublishTimezoneTests(unittest.TestCase):
    def command(self, *args):
        parsed = cli.build_parser().parse_args(args)
        with redirect_stdout(io.StringIO()) as output:
            parsed.func(parsed)
        return json.loads(output.getvalue())

    def test_short_codes_and_iana_share_validation_and_conversion(self):
        for short, iana in [('GB', 'Europe/London'), ('CN', 'Asia/Shanghai')]:
            self.assertEqual(parse_timezone(short), iana)
            for date in ['2099-01-13 11:33', '2099-07-13 11:33']:
                self.assertEqual(parse_datetime_to_epoch_ms(date, short),
                                 parse_datetime_to_epoch_ms(date, iana))
        for invalid in ['Invalid/NoSuchZone', '/absolute/zone']:
            with self.assertRaisesRegex(SystemExit, '无效时区'):
                parse_timezone(invalid)

    def test_missing_database_reports_dependency_for_short_and_iana(self):
        with mock.patch('zoneinfo.ZoneInfo', side_effect=ZoneInfoNotFoundError('secret raw exception')):
            for zone in ['GB', 'Europe/London']:
                with self.assertRaises(CLIError) as result:
                    parse_timezone(zone)
                self.assertEqual(result.exception.error['type'], 'config')
                self.assertIn('tzdata', result.exception.error['message'])
                self.assertNotIn('secret', json.dumps(result.exception.error))

    def test_preview_then_run_without_database_blocks_before_upload(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            video = root / '视频 (1).mp4'
            video.write_bytes(b'isolated-test-video')
            rows = [{'creator_username': 'alice', 'platform': 'tiktok_shop', 'media_type': 'video',
                     'title': '#outfitinspo', 'timezone': 'GB', 'video_file': str(video),
                     'product_id': 'product', 'product_title': 'Product', 'product_source': 'SHOP',
                     'scheduled_at': '2099-11-13 11:33',
                     'publish_options': {'isAiGenerated': False, 'coverTimestampMs': 0}}]
            with mock.patch.dict(os.environ, {'LINGTU_PUBLISH_STATE_DIR': str(root / 'state')}), \
                 mock.patch.object(cli, 'resolve_creator_batch', return_value=({'alice': {'id': '10', 'creatorId': 'gid'}}, [])), \
                 mock.patch.object(cli, 'upload_file') as upload, \
                 mock.patch.object(cli, 'create_post') as create:
                preview = self.command('preview', '--items', json.dumps(rows))
                batch = preview['batch']
                self.assertEqual(preview['failed_count'], 0)
                with mock.patch('zoneinfo.ZoneInfo', side_effect=ZoneInfoNotFoundError()):
                    for retry in [[], ['--retry-failed']]:
                        result = self.command('publish', '--batch', batch, '--confirm', *retry)
                        self.assertEqual(result['mode'], 'needs-edit')
                        self.assertIn('tzdata', json.dumps(result, ensure_ascii=False))
                upload.assert_not_called()
                create.assert_not_called()
                self.assertEqual(Batch(batch).get('journal', {'entries': {}}), {'entries': {}})


class MediaPathTests(unittest.TestCase):
    def test_absolute_literal_and_missing_paths(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            path = root / '视频 [1] (2).mp4'
            path.write_bytes(b'video')
            self.assertEqual(cli._resolve_media_path(root, str(path)), path)
            with self.assertRaisesRegex(SystemExit, '不是文件'):
                cli._resolve_media_path(root, str(root))
            path.unlink()
            for name in [str(path), path.name]:
                with self.assertRaisesRegex(SystemExit, '不存在'):
                    cli._resolve_media_path(root, name)


class EngineDiagnosticTests(unittest.TestCase):
    def test_corrupt_state_returns_safe_location_and_exit_code(self):
        with tempfile.TemporaryDirectory(prefix='private-path-') as tmp:
            Path(tmp, 'state.sqlite3').write_bytes(b'not a sqlite database')
            args = argparse.Namespace(batch='a' * 32, confirm=True, retry_failed=False)
            args.func = cli.command_publish
            parser = mock.Mock()
            parser.parse_args.return_value = args
            with mock.patch.dict(os.environ, {'LINGTU_PUBLISH_STATE_DIR': tmp}), \
                 mock.patch.object(cli, 'build_parser', return_value=parser), \
                 redirect_stdout(io.StringIO()) as out, redirect_stderr(io.StringIO()) as err:
                with self.assertRaises(SystemExit) as result:
                    runpy.run_path(str(SCRIPTS / 'engine.py'), run_name='__main__')
            self.assertEqual(result.exception.code, 5)
            self.assertEqual(out.getvalue(), '')
            error = json.loads(err.getvalue())['error']
            self.assertEqual(error['type'], 'internal')
            diagnostic = error['task']['diagnostic']
            self.assertEqual(diagnostic['exception_type'], 'DatabaseError')
            self.assertEqual(diagnostic['phase'], 'state_init')
            self.assertEqual(diagnostic['engine_exit_code'], 5)
            self.assertTrue(any(frame['file'] == 'lib/state.py' for frame in diagnostic['frames']))
            self.assertNotIn(tmp, err.getvalue())
            self.assertNotIn('not a database', err.getvalue())


if __name__ == '__main__':
    unittest.main()
