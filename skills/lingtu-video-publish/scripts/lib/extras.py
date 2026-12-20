"""User-facing selection, configuration and task management commands."""
from __future__ import annotations
import json
import sys
from pathlib import Path

from . import api
from .services import OPERATIONS, call_service, validate_operation


def command_service(args):
    from .cli import print_json
    operation = args.operation
    params = (json.load(sys.stdin) if args.params == '-' else json.loads(args.params)) if args.params else {}
    if not isinstance(params, dict):
        raise SystemExit('参数文件必须为JSON对象')
    for attr, key in [('post_id', 'postId'), ('keyword', 'keyword'), ('region', 'region'),
                      ('language', 'language'), ('genre', 'genre'), ('country_code', 'countryCode'),
                      ('date_range', 'dateRange'), ('music_id', 'musicId'), ('search_query', 'searchQuery'),
                      ('page_token', 'pageToken'), ('search_id', 'searchId'), ('draft_id', 'draftId')]:
        value = getattr(args, attr, None)
        if value is not None:
            params[key] = value
    if operation in ('music-search', 'music-favorites', 'posts-list', 'draft-list', 'managers'):
        params.setdefault('pageSize', 20)
    if operation in ('music-favorites', 'posts-list', 'draft-list', 'managers'):
        params.setdefault('pageNumber', 1)
    if getattr(args, 'creator', None):
        platform = 'tiktok_business' if operation in ('music-trending', 'location-search') else getattr(args, 'platform', 'tiktok_shop')
        info = api.resolve_creator_id(args.creator, platform=platform)
        if not info or not info.get('creatorId'):
            raise SystemExit('达人未找到或缺少creatorId，请先查询creators')
        params['creatorId'] = info['creatorId']
    if operation == 'music-favorites' and 'keyword' in params:
        params['title'] = params.pop('keyword')
    validate_operation(operation, params)
    method, path, _ = OPERATIONS[operation]
    if method == 'POST' and not args.confirm:
        print_json({'mode': 'dry-run', 'operation': operation, 'method': method, 'path': path, 'params': params,
                    'note': '向用户展示后确认再加--confirm执行；不会自动重试写操作。'})
        return
    result = call_service(operation, params)
    output = {'operation': operation, 'data': result}
    print_json(output)


def add_commands(subparsers):
    def common(p):
        p.add_argument('--params', help='完整参数JSON对象，直接传参；其他选项覆盖同名字段')
        p.add_argument('--confirm', action='store_true')
        p.set_defaults(func=command_service)

    p = subparsers.add_parser('service', help='通过固定接口管理账号、发布统计、云草稿或AI排期')
    p.add_argument('operation', choices=tuple(OPERATIONS))
    common(p)
    for group, operations in {
        'music': {'search': 'music-search', 'trending': 'music-trending', 'favorites': 'music-favorites',
                  'favorite': 'music-favorite', 'unfavorite': 'music-unfavorite'},
        'posts': {name: 'posts-' + name for name in ('list', 'detail', 'stats', 'daily', 'cancel', 'delete', 'submit', 'sync', 'update', 'reschedule', 'bind-video', 'to-library')},
        'draft': {name: 'draft-' + name for name in ('list', 'detail', 'create', 'update', 'rename', 'delete', 'complete')},
    }.items():
        p = subparsers.add_parser(group, help={'music': '搜索、试听链接、收藏和高级版热门音乐', 'posts': '查询、修改或管理服务端发布任务', 'draft': '管理网页兼容的云端草稿JSON'}[group])
        children = p.add_subparsers(dest='action', required=True)
        for name, operation in operations.items():
            c = children.add_parser(name)
            common(c)
            c.set_defaults(operation=operation)
            if group == 'music':
                c.add_argument('--creator')
                for flag in ('keyword', 'region', 'language', 'genre', 'country-code', 'date-range', 'music-id', 'page-token', 'search-id'):
                    c.add_argument('--' + flag)
            elif group == 'posts':
                c.add_argument('--post-id')
            else:
                c.add_argument('--draft-id')
    p = subparsers.add_parser('location', help='搜索高级版账号可用的地域标签')
    common(p)
    p.add_argument('--creator', required=True)
    p.add_argument('--search-query', required=True)
    p.set_defaults(operation='location-search')
    p = subparsers.add_parser('publish-config', help='查看账号当前发布能力')
    common(p)
    p.add_argument('--creator', required=True)
    p.add_argument('--platform', choices=('tiktok_business',), default='tiktok_business')
    p.set_defaults(operation='publish-config')
    p = subparsers.add_parser('quota', help='查询本月可发布账号额度')
    common(p)
    p.set_defaults(operation='quota')
