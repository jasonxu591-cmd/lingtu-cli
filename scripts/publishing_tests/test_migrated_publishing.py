from __future__ import annotations
import io
import json
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / 'skills' / 'lingtu-video-publish' / 'scripts'))
from lib import api, cli, services
from lib.publish_options import parse_options, validate_scenario, settings_from_config
from lib.state import Batch
import os


class ScenarioRequestTests(unittest.TestCase):
    def create(self, platform, media='VIDEO', **kwargs):
        with mock.patch.object(api, '_request_json', return_value={'data': {'postId': 'p1'}}) as request:
            api.create_post(creator_id='creator-gid', title='Caption 😀! #tag', business_id='100',
                            platform=platform, media_type=media, **kwargs)
            self.assertEqual(request.call_args.args, ('POST', '/openapi/creatorPost/create'))
            return request.call_args.kwargs['body']

    def test_shop_video_music_precheck_ai_and_zero_frame(self):
        body = self.create('tiktok_shop', product_id='p1', product_title='Name', product_source='SHOP',
                           options={'musicInfo': {'id': 'song', 'title': 'Tune'}, 'preCheck': True,
                                    'preCheckOvertime': 1800, 'isAiGenerated': True, 'coverTimestampMs': 0})
        self.assertEqual(body['title'], 'Caption 😀! #tag')
        self.assertEqual(body['tiktokShop']['musicInfo']['id'], 'song')
        self.assertEqual(body['tiktokShop']['coverTimestampMs'], 0)
        self.assertTrue(body['tiktokShop']['isAiGenerated'])
        self.assertNotIn('tiktokBusiness', body)

    def test_shop_photo_ai_label(self):
        for options in ({}, {'isAiGenerated': True}, {'isAiGenerated': False}):
            with self.subTest(options=options):
                body = self.create('tiktok_shop', 'PHOTO', business_ids=['102', '100'],
                                   product_id='p1', product_title='Name', product_source='SHOP',
                                   options=options)
                photo = body['tiktokShopPhoto']
                if options:
                    self.assertIs(photo['isAiGenerated'], options['isAiGenerated'])
                else:
                    self.assertNotIn('isAiGenerated', photo)
                self.assertNotIn('tiktokShop', body)

    def test_shop_photo_still_rejects_video_options(self):
        with self.assertRaisesRegex(SystemExit, 'preCheck'):
            validate_scenario({'isAiGenerated': True, 'preCheck': True}, 'tiktok_shop', 'photo')

    def test_business_video_maps_sound_volumes_and_location(self):
        body = self.create('tiktok_business', options={
            'musicInfo': {'id': 'clip123', 'title': 'Tune', 'musicSoundVolume': 0, 'videoOriginalSoundVolume': 100},
            'locationInfo': {'locationId': 'loc', 'locationName': 'London'}, 'aigc': True})
        self.assertEqual(body['platform'], 'TIKTOK_BUSINESS')
        self.assertEqual(body['tiktokBusiness']['musicSoundInfo']['musicSoundId'], 'clip123')
        self.assertEqual(body['tiktokBusiness']['musicSoundInfo']['musicSoundVolume'], 0)
        self.assertNotIn('privacyLevel', body['tiktokBusiness'])
        self.assertNotIn('tiktokShop', body)

    def test_business_video_preserves_explicit_ads_only_false_and_omission(self):
        body = self.create('tiktok_business', options={'isAdsOnly': False})
        self.assertIs(body['tiktokBusiness']['isAdsOnly'], False)
        self.assertNotIn('isAdsOnly', self.create('tiktok_business')['tiktokBusiness'])

    def test_ads_only_rejects_non_business_video_scenarios(self):
        for platform, media in (('tiktok_business', 'photo'), ('tiktok_shop', 'video'), ('tiktok_shop', 'photo')):
            with self.subTest(platform=platform, media=media):
                with self.assertRaisesRegex(SystemExit, '此发布场景不支持设置：isAdsOnly'):
                    validate_scenario({'isAdsOnly': True}, platform, media)

    def test_business_photo_integer_order_privacy_and_music(self):
        body = self.create('tiktok_business', 'PHOTO', business_ids=['102', '100'], options={
            'privacyLevel': 'SELF_ONLY', 'autoAddMusic': False, 'musicInfo': {'id': 'clip123'}})
        self.assertEqual(body['businessId'], '102')
        self.assertEqual(body['tiktokBusinessPhoto']['businessIds'], [102, 100])
        self.assertEqual(body['tiktokBusinessPhoto']['musicSoundInfo']['musicSoundId'], 'clip123')
        self.assertNotIn('tiktokShopPhoto', body)

    def test_business_photo_rejects_volumes_and_missing_privacy(self):
        for options in ({}, {'privacyLevel': 'SELF_ONLY', 'musicInfo': {'id': 'clip', 'musicSoundVolume': 50}}):
            with mock.patch.object(api, '_request_json') as request:
                with self.assertRaises(SystemExit):
                    api.create_post(creator_id='c', title='Caption', business_id='100',
                                    platform='tiktok_business', media_type='PHOTO', options=options)
                request.assert_not_called()

    def test_uploaded_shop_cover_not_frame(self):
        body = self.create('tiktok_shop', options={'coverFile': '/cover.jpg'},
                           cover={'coverFileId': '900', 'photoFile': {'photoUri': 'uri'}})
        self.assertEqual(body['coverFileId'], '900')
        self.assertEqual(body['tiktokShop']['coverUri'], 'uri')
        self.assertNotIn('coverTimestampMs', body['tiktokShop'])

    def test_login_removed_before_request(self):
        with mock.patch.object(api, '_request_json') as request:
            for media in ('VIDEO', 'PHOTO'):
                with self.assertRaises(SystemExit):
                    api.create_post(creator_id='c', title='Caption', business_id='100',
                                    platform='tiktok', media_type=media)
            with self.assertRaises(SystemExit):
                api.list_creator_accounts(platform='tiktok')
            request.assert_not_called()

    def test_non_shoppable_creators_use_business_auth_source(self):
        with mock.patch.object(api, '_request_json', return_value={'data': {'list': [], 'totalPages': 1}}) as request:
            api.list_creator_accounts(platform='tiktok_business')
            self.assertEqual(request.call_args.args, ('GET', '/openapi/creatorAccount/pageList'))
            self.assertEqual(request.call_args.kwargs['query_params'], {
                'pageSize': 100, 'pageNumber': 1, 'valid': True,
                'authSource': 'TIKTOK_BUSINESS_ACCOUNT_API'})

    def test_unfiltered_creators_exclude_login_accounts(self):
        accounts = [{'authSource': source} for source in (
            'TIKTOK_LOGIN_KIT', 'TIKTOK_BUSINESS_ACCOUNT_API', 'TIKTOK_SHOP_CREATOR')]
        with mock.patch.object(api, '_request_json', return_value={'data': {'list': accounts, 'totalPages': 1}}):
            self.assertEqual(api.list_creator_accounts()['data']['list'], accounts[1:])

    def test_shop_photo_rejects_video_fields(self):
        with self.assertRaises(SystemExit):
            self.create('tiktok_shop', 'PHOTO', product_id='p', product_source='SHOP',
                        options={'preCheck': True})

    def test_capability_default_and_forbidden_interaction(self):
        config = {'privacyLevelOptions': ['SELF_ONLY'], 'commentDisabled': True}
        result = settings_from_config({}, config, 'tiktok_business', 'photo')
        self.assertEqual(result['privacyLevel'], 'SELF_ONLY')
        self.assertTrue(result['disableComment'])
        with self.assertRaises(SystemExit):
            settings_from_config({'privacyLevel': 'PUBLIC_TO_EVERYONE'}, config, 'tiktok_business', 'photo')
        with self.assertRaises(SystemExit):
            settings_from_config({'disableComment': False}, config, 'tiktok_business', 'photo')

    def test_settings_reject_invalid_types(self):
        for options in ({'musicInfo': {'id': 'a', 'musicSoundVolume': 101}},
                        {'locationInfo': {'locationId': 'loc'}}, {'preCheck': 'false'}, {'isAdsOnly': 'true'},
                        {'musicInfo': {'commercialMusicId': 'wrong'}}, {'coverTimestampMs': -1}):
            with self.assertRaises(SystemExit):
                parse_options(options)


class MigratedCommandTests(unittest.TestCase):
    def command(self, *args):
        parser = cli.build_parser()
        parsed = parser.parse_args(args)
        with redirect_stdout(io.StringIO()) as out:
            parsed.func(parsed)
        return json.loads(out.getvalue())

    def test_service_routes_use_registered_namespaces(self):
        for _, path, _ in services.OPERATIONS.values():
            self.assertTrue(path.startswith(('/openapi/', '/v1/')))
            self.assertNotIn('/admin/', path)

    def test_music_search_creator_id_and_pagination(self):
        with mock.patch.object(api, 'resolve_creator_id', return_value={'id': '10', 'creatorId': 'gid'}), \
             mock.patch.object(api, '_request_json', return_value={'data': {'music': [], 'hasMore': False}}) as request:
            self.command('music', 'search', '--creator', 'alice', '--keyword', 'summer',
                         '--region', 'US', '--page-token', 'next', '--search-id', 'session')
        self.assertEqual(request.call_args.args[1], '/openapi/tiktokshop/creatorAccount/music/search')
        params = request.call_args.kwargs['query_params']
        self.assertEqual(params['creatorId'], 'gid')
        self.assertEqual(params['searchId'], 'session')

    def test_trending_uses_business_account(self):
        with mock.patch.object(api, 'resolve_creator_id', return_value={'creatorId': 'gid20'}) as resolve, \
             mock.patch.object(api, '_request_json', return_value={'data': {'music': []}}) as request:
            self.command('music', 'trending', '--creator', 'alice', '--country-code', 'GB', '--date-range', '30DAY')
        resolve.assert_called_once_with('alice', platform='tiktok_business')
        self.assertEqual(request.call_args.args[1], '/openapi/tiktok/creatorAccount/music/trending')

    def test_task_mutation_preview_does_not_call_api(self):
        with mock.patch.object(api, '_request_json') as request:
            result = self.command('posts', 'cancel', '--post-id', 'p1')
            self.assertEqual(result['params']['postId'], 'p1')
            request.assert_not_called()

    def test_confirm_cancel_exact_task(self):
        with mock.patch.object(api, '_request_json', return_value={'data': None}) as request:
            self.command('posts', 'cancel', '--post-id', 'p1', '--confirm')
        self.assertEqual(request.call_args.args, ('POST', '/openapi/creatorPost/cancel'))
        self.assertEqual(request.call_args.kwargs['body'], {'postId': 'p1'})

    def test_reschedule_validates_window(self):
        with self.assertRaises(SystemExit):
            services.validate_operation('posts-reschedule', {'postIds': ['p1'], 'durationHours': 25})

    def test_cloud_draft_rejects_local_plan(self):
        params = {'title': 'Batch', 'publishTarget': 'TIKTOK_PRODUCT_VIDEO', 'resumeStep': 2,
                  'payload': {'version': 1}, 'fileIds': [], 'taskCount': 0, 'accountCount': 0}
        with self.assertRaises(SystemExit):
            services.validate_operation('draft-create', params)


    def test_cover_upload_uses_cli_bridge(self):
        from lib import cli_bridge
        with mock.patch.object(cli_bridge, 'cover', return_value={'coverFileId': 321}) as cover:
            self.assertEqual(services.upload_cover('10', Path('/cover.jpg'))['coverFileId'], 321)
            cover.assert_called_once_with('10', Path('/cover.jpg'))

    def test_business_folder_plan_settings_and_submission(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            media = root / 'media'
            media.mkdir()
            (media / 'a.mp4').write_bytes(b'fake-video')
            settings = json.dumps({
                'musicInfo': {'id': 'clip', 'musicSoundVolume': 30},
                'aigc': True,
                'isAdsOnly': True,
            })
            parser = cli.build_parser()
            def run(*args):
                parsed = parser.parse_args(args)
                with redirect_stdout(io.StringIO()) as output:
                    parsed.func(parsed)
                return json.loads(output.getvalue())
            with mock.patch.dict(os.environ, {'LINGTU_PUBLISH_STATE_DIR': str(root / 'state')}), \
                 mock.patch.object(cli, 'require_api_key'), \
                 mock.patch.object(cli, 'resolve_creator_batch', return_value=({'alice': {'id': '10', 'creatorId': 'gid'}}, [])), \
                 mock.patch.object(cli, 'get_publish_config', return_value={'maxVideoPostDurationSec': 60}), \
                 mock.patch.object(cli, 'upload_file', return_value={'id': '100'}), \
                 mock.patch.object(api, '_request_json', return_value={'data': {'postId': 'p1'}}) as request:
                preview = run('preview', '--media-folder', str(media), '--platform', 'tiktok_business',
                    '--creators', 'alice', '--date', '2099-10-12', '--count', '1', '--timezone', 'America/Los_Angeles', '--title', 'Caption 😀!',
                    '--settings', settings)
                self.assertIs(preview['rows'][0]['publish_options']['isAdsOnly'], True)
                batch = preview['batch']
                request.assert_not_called()
                run('publish', '--batch', batch, '--confirm')
                body = request.call_args.kwargs['body']
                self.assertEqual(body['tiktokBusiness']['musicSoundInfo']['musicSoundId'], 'clip')
                self.assertTrue(body['tiktokBusiness']['aigc'])
                self.assertIs(body['tiktokBusiness']['isAdsOnly'], True)
                self.assertEqual(body['title'], 'Caption 😀!')
                self.assertEqual(next(iter(Batch(batch).get('journal')['entries'].values()))['status'], 'success')

    def test_preferred_times_and_skip_existing_days(self):
        from lib.plan import build_media_rows
        rows = build_media_rows([[Path('/a.mp4')], [Path('/b.mp4')]], ['alice'], distribution='distribute',
                                date='2099-10-12', count=1, platform='tiktok_business', media_type='video',
                                timezone_by_creator={'alice': 'America/Los_Angeles'}, title='Caption',
                                product_id='', product_title='', preferred_times=['20:00'],
                                existing_dates={'alice': {'2099-10-12', '2099-10-14'}})
        self.assertEqual([row['scheduled_at'] for row in rows], ['2099-10-13 20:00', '2099-10-15 20:00'])

    def test_relay_accepts_openai_response_without_envelope(self):
        with mock.patch.object(api, '_request_json', return_value={'code': 0, 'data': {'choices': [{'message': {'content': '{}'}}]}}) as request:
            result = services.call_service('ai-schedule', {'model': 'model', 'messages': []})
            self.assertIn('choices', result)
            self.assertEqual(request.call_args.args[1], '/v1/relay/chat/completions')
            self.assertFalse(request.call_args.kwargs['body']['stream'])

    def test_preview_without_ffprobe_defers_duration_validation_to_server(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / 'a.mp4').write_bytes(b'fake-video')
            rows = [{'creator_username': 'alice', 'platform': 'tiktok_business', 'media_type': 'video',
                     'title': 'Caption', 'scheduled_at': '2099-10-12 10:00', 'timezone': 'America/Los_Angeles', 'video_file': 'a.mp4'}]
            args = cli.build_parser().parse_args(['preview', '--items', json.dumps([
                dict(rows[0], video_file=str(root / 'a.mp4'))])])
            with mock.patch.dict(os.environ, {'LINGTU_PUBLISH_STATE_DIR': str(root / 'state'), 'PATH': ''}), \
                 mock.patch.object(cli, 'resolve_creator_batch', return_value=({'alice': {'id': '10', 'creatorId': 'gid'}}, [])), \
                 mock.patch.object(cli, 'get_publish_config', return_value={'maxVideoPostDurationSec': 60}), \
                 mock.patch.object(cli, 'upload_file') as upload:
                with redirect_stdout(io.StringIO()) as output:
                    args.func(args)
                self.assertTrue(json.loads(output.getvalue())['batch'])
                upload.assert_not_called()


if __name__ == '__main__':
    unittest.main()
