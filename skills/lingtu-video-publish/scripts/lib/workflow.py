"""Direct previews and submission status; no user-managed plan files."""
from __future__ import annotations
import argparse
import hashlib
import json
import sys
from pathlib import Path
from .plan import scan_media, build_media_rows
from .state import Batch


def command_preview(args):
    from . import cli
    from .publish_options import parse_options
    if bool(args.items) == bool(args.media_folder):
        raise SystemExit('请提供素材目录或完整发布条目，两者只选一种。')
    if args.items:
        rows = json.load(sys.stdin) if args.items == '-' else json.loads(args.items)
        if not isinstance(rows, list) or not rows or any(not isinstance(row, dict) for row in rows):
            raise SystemExit('--items必须为非空发布条目数组')
        source = Path.cwd().resolve()
    else:
        source = Path(args.media_folder).expanduser().resolve()
        if not source.is_dir():
            raise SystemExit(f'素材文件夹不存在：{source}')
        if not args.timezone:
            raise SystemExit('请先询问并明确发布时区，再使用--timezone传入；不能按账号地区推断。')
        if not args.creators or not args.date:
            raise SystemExit('请明确账号和目标市场日期；直接立即发布可使用--items。')
        if not 1 <= args.count <= 7:
            raise SystemExit('每日条数需在1～7之间。')
        rows = prepare_rows(args, source)
    # Media paths are absolute; working-directory changes must not create a new batch.
    source = Path.home().resolve()
    options = parse_options(args.settings)
    for row in rows:
        if not row.get('timezone') or not cli.parse_timezone(row['timezone']):
            raise SystemExit('请先询问并明确每条发布内容的时区；立即发布也需要明确时区。')
        if 'publish_options' not in row:
            row['publish_options'] = options
        paths = cli._row_media_filenames(row)
        cover = parse_options(row.get('publish_options')).get('coverFile')
        if cover:
            paths.append(cover)
        if any(not Path(path).is_absolute() for path in paths):
            raise SystemExit('发布条目中的素材和封面必须使用绝对路径。')
    request = {'source': str(source), 'rows': rows}
    identity = hashlib.sha256(json.dumps(request, sort_keys=True, ensure_ascii=False).encode()).hexdigest()[:32]
    batch = Batch(args.batch or identity)
    with batch.lock():
        previous = batch.get('request')
        if previous != request and batch.get('journal', {}).get('entries'):
            raise SystemExit('批次已开始提交，请管理原任务，不能修改批次内容。')
        if previous != request:
            batch.set('review', None)
            batch.set('request', request)
        cli._command_publish_locked(argparse.Namespace(batch=batch.id, date='', confirm=False,
            retry_failed=False, sleep_ms=0, format='json'), batch)


def prepare_rows(args, source):
    from . import cli
    groups = scan_media(source, args.media_type)
    if not groups:
        raise SystemExit('没有找到可发布的素材。')
    usernames = [name.strip().lstrip('@') for name in args.creators.split(',') if name.strip()]
    usernames = list(dict.fromkeys(name.lower() for name in usernames))
    if len(usernames) > 1 and not args.distribution:
        raise SystemExit('多个达人需明确素材分配：--distribution distribute（每份一次）或 all（每人全部）。')
    if args.media_type == 'photo' and args.platform not in ('tiktok_shop', 'tiktok_business'):
        raise SystemExit('图文只支持 tiktok_shop 或 tiktok_business。')
    cli.require_api_key()
    info, missing = cli.resolve_creator_batch(usernames, platform=args.platform,
                                              has_photo_permission=True if args.media_type == 'photo' and args.platform == 'tiktok_shop' else None)
    if missing:
        raise SystemExit('以下达人未授权或不满足权限，请处理后再预览：' + ', '.join(missing))
    if args.media_type == 'photo' and args.platform == 'tiktok_shop':
        for creator in info.values():
            ok, reason = cli.creator_can_publish_photo(creator)
            if not ok:
                raise SystemExit(reason)
    product_title = args.product_title
    if args.platform == 'tiktok_shop' and args.product_id and not product_title:
        titles = {cli.sanitize_product_title(cli.find_product_title(name, args.product_id)) for name in usernames}
        if len(titles) == 1:
            product_title = titles.pop()
    timezone = cli.parse_timezone(args.timezone) if args.timezone else ''
    zones = cli._timezone_map_for_creators(usernames, info, timezone, args.region)
    preferred_times = None
    if args.times:
        import re
        preferred_times = [value.strip() for value in args.times.split(',')]
        if len(preferred_times) != args.count or len(set(preferred_times)) != len(preferred_times) or any(not re.fullmatch(r'(?:[01]\d|2[0-3]):[0-5]\d', value) for value in preferred_times):
            raise SystemExit('--times需填写每日条数个互不重复的HH:MM时间')
        preferred_times.sort()
    existing_dates = {}
    if args.skip_existing_days:
        from .services import call_service
        from datetime import datetime
        from zoneinfo import ZoneInfo
        active = {'WAITING_SUBMIT', 'SUBMITTING', 'PRE_CHECK_SUBMITTING', 'PRE_CHECK', 'PRE_CHECK_PASSED', 'PENDING', 'PROCESSING', 'SCHEDULED'}
        for username in usernames:
            blocked = set()
            page = 1
            while True:
                data = call_service('posts-list', {'creatorUsername': username, 'pageSize': 200, 'pageNumber': page}) or {}
                records = data.get('list') or []
                for record in records:
                    stamp = record.get('scheduledAt')
                    if record.get('status') in active and stamp:
                        try:
                            date = datetime.fromtimestamp(int(stamp) / 1000, ZoneInfo(zones[username])).strftime('%Y-%m-%d')
                        except (ValueError, TypeError, OverflowError) as exc:
                            raise SystemExit('已有排期时间无法解析，不能自动跳过日期') from exc
                        blocked.add(date)
                if not records or page >= data.get('totalPages', (int(data.get('total', len(records))) + 199) // 200):
                    break
                page += 1
            existing_dates[username] = blocked
    rows = build_media_rows(groups, usernames, distribution=args.distribution or 'distribute',
                            date=cli.parse_date_for_filename(args.date), count=args.count,
                            platform=args.platform, media_type=args.media_type,
                            timezone_by_creator=zones, title=args.title,
                            product_id=args.product_id, product_title=product_title,
                            preferred_times=preferred_times, existing_dates=existing_dates)
    return rows


def command_status(args):
    from . import cli
    from .api import list_posts
    batch = Batch(args.batch)
    with batch.lock():
        if not batch.get('request'):
            raise SystemExit('发布批次不存在。')
        journal = batch.get('journal', {'entries': {}})
        if args.refresh:
            cli.require_api_key()
            for entry in journal['entries'].values():
                post_id = entry.get('post_id')
                if not post_id:
                    continue  # Unknown submission cannot safely be matched by caption.
                try:
                    records = list_posts(str(post_id))
                    record = next((r for r in records if str(r.get('postId')) == str(post_id)), None)
                    if record:
                        entry['post_status'] = record.get('status')
                        entry['reason'] = record.get('reason')
                        entry['platform_post_id'] = record.get('platformPostId')
                        entry.pop('refresh_error', None)
                    else:
                        entry['refresh_error'] = '未查到记录，保留原状态；不能据此重发。'
                except SystemExit as exc:
                    entry['refresh_error'] = str(exc)
                batch.set("journal", journal)
        cli.print_json({'batch': batch.id, 'records_url': cli.PUBLISH_RECORDS_URL, 'entries': list(journal['entries'].values()),
                        'note': 'success 表示任务已提交；仅 SUCCESS / COMPLETED 表示平台成功，PRE_CHECK_PASSED 仅为预检通过。空 entries 仅表示没有逐条提交记录，不能证明未上传素材或服务端未收到请求。'})
