from __future__ import annotations

import io
import json
import sys
import tempfile
import unittest
from contextlib import redirect_stdout, redirect_stderr
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / 'skills' / 'lingtu-video-publish' / 'scripts'))
from lib import cli, api, workflow
from lib.plan import scan_media, build_media_rows, batch_lock
from lib.state import Batch
import os


class FolderWorkflowTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.media = self.root / 'media'
        self.media.mkdir()
        for name in ('v10.mp4', 'v2.mp4', 'v1.mp4'):
            (self.media / name).write_bytes(name.encode())
        self.batch = None
        state = mock.patch.dict(os.environ, {'LINGTU_PUBLISH_STATE_DIR': str(self.root / 'state')})
        state.start()
        self.addCleanup(state.stop)
        self.parser = cli.build_parser()
        self.resolver = mock.patch.object(cli, 'resolve_creator_batch', side_effect=lambda names, **kw:
            ({n.lower(): {'id': '10', 'creatorId': 'id-' + n, 'username': n} for n in names}, []))
        self.resolver.start()
        self.auth = mock.patch.object(cli, 'require_api_key', return_value='test')
        self.auth.start()
        config = mock.patch.object(cli, 'get_publish_config', return_value={'privacyLevelOptions': ['PUBLIC_TO_EVERYONE']})
        config.start()
        self.addCleanup(config.stop)
        self.addCleanup(self.resolver.stop)
        self.addCleanup(self.auth.stop)
        self.addCleanup(self.temp.cleanup)

    def run_cli(self, *args):
        parsed = self.parser.parse_args(args)
        with redirect_stdout(io.StringIO()) as out, redirect_stderr(io.StringIO()):
            parsed.func(parsed)
        return json.loads(out.getvalue()) if out.getvalue().lstrip().startswith('{') else out.getvalue()

    def plan(self):
        result = self.run_cli('preview', '--media-folder', str(self.media),
                            '--platform', 'tiktok_business', '--creators', 'alice,bob', '--distribution', 'distribute',
                            '--date', '2099-10-12', '--count', '1', '--timezone', 'America/Los_Angeles', '--title', 'Caption')
        self.batch = result['batch']
        return result

    def publish(self, *extra):
        return self.run_cli('publish', '--batch', self.batch, '--sleep-ms', '0', '--format', 'json', *extra)

    def test_natural_order_distribution_and_no_copy(self):
        result = self.plan()
        rows = Batch(self.batch).get('request')['rows']
        self.assertEqual(result['total'], 3)
        self.assertEqual([Path(r['video_file']).name for r in rows], ['v1.mp4', 'v2.mp4', 'v10.mp4'])
        self.assertEqual([r['creator_username'] for r in rows], ['alice', 'bob', 'alice'])
        self.assertTrue(rows[2]['scheduled_at'].startswith('2099-10-13'))
        self.assertEqual(sorted(p.name for p in self.media.iterdir()), ['v1.mp4', 'v10.mp4', 'v2.mp4'])
        self.assertEqual(sorted(p.name for p in self.root.iterdir()), ['media', 'state'])

    def test_all_explicitly_repeats_each_material(self):
        groups = scan_media(self.media, 'video')
        rows = build_media_rows(groups, ['alice', 'bob'], distribution='all', date='2099-10-12',
                                count=2, platform='tiktok_business', media_type='video',
                                timezone_by_creator={'alice': 'America/Los_Angeles', 'bob': 'America/Los_Angeles'},
                                title='Caption', product_id='', product_title='')
        self.assertEqual(len(rows), 6)
        self.assertEqual(len({r['video_file'] for r in rows}), 3)

    def test_ambiguous_root_photo_group_rejected(self):
        (self.media / 'p.jpg').write_bytes(b'image')
        with self.assertRaisesRegex(SystemExit, '分组不明确'):
            scan_media(self.media, 'photo')

    def test_confirm_requires_review_then_changed_file_rejected(self):
        self.plan()
        Batch(self.batch).set('review', None)
        with mock.patch.object(cli, 'upload_file') as upload:
            with self.assertRaisesRegex(SystemExit, '重新运行 lingtu publish run'):
                self.publish('--confirm')
            self.publish()
            (self.media / 'v1.mp4').write_bytes(b'changed')
            with self.assertRaisesRegex(SystemExit, '重新运行 lingtu publish run'):
                self.publish('--confirm')
            upload.assert_not_called()

    def test_changed_creator_requires_new_review(self):
        self.plan()
        self.publish()
        with mock.patch.object(cli, 'resolve_creator_batch', return_value=(
                {'alice': {'id': '10', 'creatorId': 'changed'}, 'bob': {'id': '11', 'creatorId': 'id-bob'}}, [])), \
             mock.patch.object(cli, 'upload_file') as upload:
            with self.assertRaisesRegex(SystemExit, '重新运行 lingtu publish run'):
                self.publish('--confirm')
            upload.assert_not_called()

    def test_changed_caption_invalidates_review(self):
        self.plan()
        self.publish()
        request = Batch(self.batch).get('request')
        request['rows'][0]['title'] = 'Changed'
        Batch(self.batch).set('request', request)
        with mock.patch.object(cli, 'upload_file') as upload:
            with self.assertRaisesRegex(SystemExit, '重新运行 lingtu publish run'):
                self.publish('--confirm')
            upload.assert_not_called()


    def test_repeated_confirm_does_not_upload_or_create_again(self):
        self.plan()
        self.publish()
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f1'}) as upload, \
             mock.patch.object(cli, 'create_post', return_value={'postId': 'p1', 'status': 'PENDING'}) as create:
            first = self.publish('--confirm')
            second = self.publish('--confirm')
            self.assertEqual(first['succeeded'], 3)
            self.assertEqual(second['skipped_count'], 3)
            self.assertEqual(upload.call_count, 3)
            self.assertEqual(create.call_count, 3)
        self.assertEqual(len(Batch(self.batch).get('journal')['entries']), 3)

    def test_unknown_submission_never_retried(self):
        self.plan()
        self.publish()
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f1'}), \
             mock.patch.object(cli, 'create_post', side_effect=SystemExit('timeout')) as create:
            with self.assertRaises(SystemExit):
                self.publish('--confirm')
            second = self.publish('--confirm', '--retry-failed')
            self.assertEqual(second['skipped_count'], 3)
            self.assertEqual(create.call_count, 3)
        self.assertEqual({v['status'] for v in Batch(self.batch).get('journal')['entries'].values()}, {'unknown'})

    def test_interruption_keeps_intent_and_blocks_duplicate(self):
        self.plan()
        self.publish()
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f1'}), \
             mock.patch.object(cli, 'create_post', side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                self.publish('--confirm')
        entries = Batch(self.batch).get('journal')['entries']
        self.assertEqual(len(entries), 1)
        self.assertEqual(next(iter(entries.values()))['status'], 'unknown')
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f1'}), \
             mock.patch.object(cli, 'create_post', return_value={'postId': 'p2'}) as create:
            result = self.publish('--confirm')
            self.assertEqual(result['skipped_count'], 1)
            self.assertEqual(create.call_count, 2)

    def test_missing_task_id_is_unknown(self):
        self.plan()
        self.publish()
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f1'}), \
             mock.patch.object(cli, 'create_post', return_value={'id': 123}):
            with self.assertRaises(SystemExit):
                self.publish('--confirm')
        entries = Batch(self.batch).get('journal')['entries']
        self.assertEqual({v['status'] for v in entries.values()}, {'unknown'})

    def test_concurrent_batch_lock_rejected(self):
        self.plan()
        with Batch(self.batch).lock():
            with self.assertRaises(SystemExit):
                with Batch(self.batch).lock():
                    self.fail('second publisher acquired lock')

    def test_retry_only_upload_failure(self):
        self.plan()
        self.publish()
        with mock.patch.object(cli, 'upload_file', side_effect=SystemExit('upload failed')), \
             mock.patch.object(cli, 'create_post') as create:
            with self.assertRaises(SystemExit):
                self.publish('--confirm')
            create.assert_not_called()
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f1'}), \
             mock.patch.object(cli, 'create_post', return_value={'postId': 'p1'}):
            self.assertEqual(self.publish('--confirm')['skipped_count'], 3)
            self.assertEqual(self.publish('--confirm', '--retry-failed')['succeeded'], 3)

    def test_mixed_recovery_skips_deleted_success_and_unknown_retries_only_failed(self):
        from lib.cli_bridge import CLIError
        self.plan()
        self.publish()
        rejection = {'type': 'api', 'service': 'lingtuai', 'message': '发布接口业务请求失败',
                     'upstream_code': 8123, 'http_status': 200, 'request_id': 'req-56',
                     'upstream_message': '商品发布被拒绝'}
        with mock.patch.object(cli, 'upload_file', side_effect=[{'id': 'f1'}, {'id': 'f2'}, SystemExit('upload failed')]), \
             mock.patch.object(cli, 'create_post', side_effect=[{'postId': 'p1'}, CLIError(rejection)]):
            with self.assertRaises(SystemExit):
                self.publish('--confirm')
        batch = Batch(self.batch)
        original_review = batch.get('review')
        original = batch.get('journal')
        entries = list(original['entries'].values())
        self.assertEqual([e['status'] for e in entries], ['success', 'unknown', 'failed'])
        self.assertEqual(entries[1]['error'], rejection)
        for entry in entries[:2]:
            Path(entry['video_file']).unlink()
        # Default preview/confirm must neither inspect media nor call account APIs.
        with mock.patch.object(cli, 'upload_file') as upload, \
             mock.patch.object(cli, 'create_post') as create, \
             mock.patch.object(cli, 'resolve_creator_batch', side_effect=AssertionError('unexpected account lookup')):
            self.assertEqual(self.publish()['skipped_count'], 3)
            result = self.publish('--confirm')
            self.assertEqual(result['skipped_count'], 3)
            self.assertEqual(result['rows'][1]['error'], rejection)
            upload.assert_not_called()
            create.assert_not_called()
        # A missing retryable file reports validation, and cannot erase recovery bindings.
        failed_file = Path(entries[2]['video_file'])
        content = failed_file.read_bytes()
        failed_file.unlink()
        result = self.publish('--retry-failed')
        self.assertEqual(result['dry_run_invalid'], 1)
        self.assertEqual(batch.get('review'), original_review)
        failed_file.write_bytes(content)
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f3'}) as upload, \
             mock.patch.object(cli, 'create_post', return_value={'postId': 'p3'}) as create:
            result = self.publish('--confirm', '--retry-failed')
            self.assertEqual(result['succeeded'], 1)
            self.assertEqual(result['skipped_count'], 2)
            upload.assert_called_once_with(str(failed_file), default_content_type='video/mp4')
            create.assert_called_once()
        current = batch.get('journal')['entries']
        for fingerprint in original_review['fingerprints'][:2]:
            self.assertEqual(current[fingerprint], original['entries'][fingerprint])

    def test_replacing_submitted_media_cannot_create_new_identity(self):
        self.plan()
        self.publish()
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f'}), \
             mock.patch.object(cli, 'create_post', side_effect=[{'postId': 'p'}, SystemExit('timeout'), {'postId': 'p3'}]):
            with self.assertRaises(SystemExit):
                self.publish('--confirm')
        journal = Batch(self.batch).get('journal')
        for path in self.media.iterdir():
            path.write_bytes(b'replaced content')
        with mock.patch.object(cli, 'upload_file') as upload, mock.patch.object(cli, 'create_post') as create:
            for flags in [(), ('--confirm',), ('--confirm', '--retry-failed')]:
                self.assertEqual(self.publish(*flags)['skipped_count'], 3)
            upload.assert_not_called()
            create.assert_not_called()
        self.assertEqual(Batch(self.batch).get('journal'), journal)

    def test_retry_preview_cannot_orphan_existing_failed_record(self):
        self.plan()
        self.publish()
        with mock.patch.object(cli, 'upload_file', side_effect=SystemExit('upload failed')):
            with self.assertRaises(SystemExit):
                self.publish('--confirm')
        batch = Batch(self.batch)
        original_review, original_journal = batch.get('review'), batch.get('journal')
        path = self.media / 'v1.mp4'
        original_content = path.read_bytes()
        path.write_bytes(b'replaced retryable media')
        with mock.patch.object(cli, 'upload_file') as upload, mock.patch.object(cli, 'create_post') as create:
            with self.assertRaisesRegex(SystemExit, '禁止重新提交'):
                self.publish('--retry-failed')
            upload.assert_not_called()
            create.assert_not_called()
        self.assertEqual(batch.get('review'), original_review)
        self.assertEqual(batch.get('journal'), original_journal)
        path.write_bytes(original_content)
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f'}), \
             mock.patch.object(cli, 'create_post', return_value={'postId': 'p'}):
            self.assertEqual(self.publish('--confirm', '--retry-failed')['succeeded'], 3)

    def test_missing_recovery_binding_fails_closed(self):
        self.plan()
        self.publish()
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f'}), \
             mock.patch.object(cli, 'create_post', side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                self.publish('--confirm')
        Batch(self.batch).set('review', None)
        with mock.patch.object(cli, 'upload_file') as upload, mock.patch.object(cli, 'create_post') as create:
            with self.assertRaisesRegex(SystemExit, '禁止重复提交'):
                self.publish('--confirm', '--retry-failed')
            upload.assert_not_called()
            create.assert_not_called()

    def test_status_refresh_exact_id_retains_failed_query(self):
        self.plan()
        Batch(self.batch).set('journal', {'entries': {
            'a': {'status': 'success', 'post_id': 'p1', 'post_status': 'PENDING'},
            'b': {'status': 'unknown'}}})
        with mock.patch.object(api, 'list_posts', return_value=[{'postId': 'p1', 'status': 'PRE_CHECK_PASSED'}]) as posts:
            result = self.run_cli('status', '--batch', self.batch, '--refresh')
            posts.assert_called_once_with('p1')
            self.assertEqual(result['entries'][0]['post_status'], 'PRE_CHECK_PASSED')
        with mock.patch.object(api, 'list_posts', side_effect=SystemExit('network error')):
            result = self.run_cli('status', '--batch', self.batch, '--refresh')
            self.assertEqual(result['entries'][0]['post_status'], 'PRE_CHECK_PASSED')
            self.assertIn('refresh_error', result['entries'][0])


    def test_edit_preview_rechecks_and_preserves_batch(self):
        self.plan()
        request = Batch(self.batch).get('request')
        request['rows'][0]['title'] = 'New caption 😀 #tag'
        result = self.run_cli('preview', '--batch', self.batch, '--items', json.dumps(request['rows']))
        self.assertEqual(result['batch'], self.batch)
        self.assertEqual(result['rows'][0]['title'], 'New caption 😀 #tag')
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f'}), \
             mock.patch.object(cli, 'create_post', return_value={'postId': 'p'}) as post:
            self.publish('--confirm')
            self.assertEqual(post.call_args_list[0].kwargs['title'], 'New caption 😀 #tag')
        with self.assertRaisesRegex(SystemExit, '已开始提交'):
            request['rows'][0]['title'] = 'Another caption'
            self.run_cli('preview', '--batch', self.batch, '--items', json.dumps(request['rows']))

    def test_identical_preview_recovers_same_batch_and_never_resubmits(self):
        self.plan()
        original = self.batch
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f'}), \
             mock.patch.object(cli, 'create_post', return_value={'postId': 'p'}) as post:
            self.publish('--confirm')
            self.plan()
            self.assertEqual(self.batch, original)
            self.assertEqual(self.publish('--confirm')['skipped_count'], 3)
            self.assertEqual(post.call_count, 3)

    def test_invalid_row_blocks_whole_batch(self):
        self.plan()
        rows = Batch(self.batch).get('request')['rows']
        rows[0]['title'] = ''
        preview = self.run_cli('preview', '--batch', self.batch, '--items', json.dumps(rows))
        self.assertEqual(preview['needs_edit_count'], 1)
        with mock.patch.object(cli, 'upload_file') as upload:
            self.assertEqual(self.publish('--confirm')['mode'], 'needs-edit')
            upload.assert_not_called()

    def test_comma_in_video_path_and_stdin(self):
        path = self.media / 'video,1.mp4'
        path.write_bytes(b'video')
        rows = [{'creator_username': 'alice', 'platform': 'tiktok_shop', 'media_type': 'video',
                 'title': 'Caption', 'video_file': str(path), 'timezone': 'America/Los_Angeles',
                 'product_id': 'p', 'product_title': 'Name',
                 'publish_options': {'publishImmediately': True}}]
        with mock.patch('sys.stdin', io.StringIO(json.dumps(rows))):
            preview = self.run_cli('preview', '--items', '-')
        self.assertEqual(preview['needs_edit_count'], 0)
        self.batch = preview['batch']
        with mock.patch.object(cli, 'upload_file', return_value={'id': 'f'}) as upload, \
             mock.patch.object(cli, 'create_post', return_value={'postId': 'p'}):
            self.assertEqual(self.publish('--confirm')['succeeded'], 1)
            upload.assert_called_once_with(str(path), default_content_type='video/mp4')

    def test_photo_arrays_preserve_commas_and_order(self):
        try:
            from .test_video_publish import _write_png
        except ImportError:
            from test_video_publish import _write_png
        paths = [self.media / 'image,2.png', self.media / 'image,1.png']
        for path in paths:
            _write_png(path, 100, 100)
        rows = [{'creator_username': 'alice', 'platform': 'tiktok_shop', 'media_type': 'photo',
                 'title': 'Caption', 'image_files': [str(p) for p in paths],
                 'product_id': 'p', 'product_title': 'Name', 'timezone': 'America/Los_Angeles',
                 'publish_options': {'publishImmediately': True, 'isAiGenerated': True}}]
        with mock.patch.object(cli, 'creator_can_publish_photo', return_value=(True, '')):
            preview = self.run_cli('preview', '--items', json.dumps(rows))
            self.assertEqual(preview['needs_edit_count'], 0)
            self.assertIs(preview['rows'][0]['publish_options']['isAiGenerated'], True)
            self.batch = preview['batch']
            with mock.patch.object(cli, 'upload_file', side_effect=[{'id': '2'}, {'id': '1'}]) as upload, \
                 mock.patch.object(cli, 'create_post', return_value={'postId': 'p'}) as post:
                self.publish('--confirm')
                self.assertIs(post.call_args.kwargs['options']['isAiGenerated'], True)
                self.assertEqual([c.args[0] for c in upload.call_args_list], [str(p) for p in paths])
                self.assertEqual(post.call_args.kwargs['business_ids'], ['2', '1'])

    def test_explicit_items_reuse_scanned_preview_across_working_directories(self):
        self.plan()
        rows = Batch(self.batch).get('request')['rows']
        with mock.patch('pathlib.Path.cwd', return_value=self.root / 'elsewhere'):
            preview = self.run_cli('preview', '--items', json.dumps(rows))
        self.assertEqual(preview['batch'], self.batch)

    def test_missing_timezone_requires_question_before_preview(self):
        with self.assertRaisesRegex(SystemExit, '询问.*时区'):
            self.run_cli('preview', '--media-folder', str(self.media), '--creators', 'alice',
                         '--date', '2099-10-12', '--title', 'Caption')
        row = {'creator_username': 'alice', 'platform': 'tiktok_business', 'title': 'Caption',
               'video_file': str(self.media / 'v1.mp4'), 'publish_options': {'publishImmediately': True}}
        with self.assertRaisesRegex(SystemExit, '立即发布也需要明确时区'):
            self.run_cli('preview', '--items', json.dumps([row]))

    def test_removed_file_commands_rejected(self):
        for command in ('plan', 'gen-csv', 'fill', 'configure'):
            with redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                self.parser.parse_args([command])


class ApiPaginationTests(unittest.TestCase):
    def test_creator_pages_preserve_filters(self):
        with mock.patch.object(api, '_request_json', side_effect=[
            {'data': {'list': [{'username': 'a'}], 'totalPages': 2}},
            {'data': {'list': [{'username': 'b', 'authSource':'TIKTOK_SHOP_CREATOR', 'permissions':['PHOTO_SHOPPABLE_PERMISSION_PRODUCT']}], 'totalPages': 2}},
        ]) as request:
            result = api.list_creator_accounts(platform='tiktok_shop', has_photo_permission=True)
            self.assertEqual([item['username'] for item in result['data']['list']], ['b'])
            self.assertEqual(request.call_count, 2)
            self.assertNotIn('hasPhotoPermission', request.call_args.kwargs['query_params'])

    def test_product_title_reads_next_page_by_id(self):
        with mock.patch.object(api, 'resolve_creator_id', return_value={'creatorId': 'gid'}), \
             mock.patch.object(api, 'list_shop_products', side_effect=[
                 {'data': {'products': [{'id': 'wrong', 'title': 'Wrong'}], 'nextPageToken': 'next'}},
                 {'data': {'products': [{'id': 'p1', 'title': 'Correct'}]}},
             ]) as products:
            self.assertEqual(api.find_product_title('alice', 'p1'), 'Correct')
            self.assertEqual(products.call_args.kwargs['page_token'], 'next')


if __name__ == '__main__':
    unittest.main()
