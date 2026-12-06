"""Local planning bridge: credentials and HTTP remain in the same Go CLI."""
from __future__ import annotations
import json
import os
from pathlib import Path
import shutil
import subprocess

class CLIError(SystemExit):
    def __init__(self, error):
        self.error = error
        super().__init__(error.get('message', 'CLI 请求失败'))

def invoke(arguments, payload=None):
    cli = os.environ.get('LINGTU_PUBLISH_CLI') or (shutil.which('lingtu-cli') if os.name == 'nt' else None) or shutil.which('lingtu')
    if not cli:
        candidate = Path.home() / '.local' / 'bin' / 'lingtu'
        if os.name == 'nt':
            candidate = Path(os.environ.get('LOCALAPPDATA', '')) / 'Lingtu' / 'bin' / 'lingtu-cli.exe'
            if not candidate.is_file():
                candidate = candidate.with_name('lingtu.exe')
        if candidate.is_file(): cli = str(candidate)
    if not cli or not Path(cli).is_absolute():
        raise SystemExit('请先使用本 Skill 的 setup_cli.py 检查或准备兼容 CLI')
    command = [cli, *arguments, '--system', 'lingtuai', '--env', os.environ.get('LINGTU_PUBLISH_ENV', 'production'),
               '--request-timeout', os.environ.get('LINGTU_PUBLISH_TIMEOUT', '300s'), '--json']
    result = subprocess.run(command, input=json.dumps(payload or {}, ensure_ascii=False), capture_output=True, text=True, encoding='utf-8')
    try:
        reply = json.loads(result.stdout if result.returncode == 0 else result.stderr)
    except (ValueError, TypeError) as exc:
        raise CLIError({'type': 'outcome_unknown', 'message': 'CLI 未返回有效结果；保留原记录，不自动重试提交'}) from exc
    if result.returncode or not reply.get('ok'):
        raise CLIError(reply.get('error') or {'type': 'api', 'message': 'CLI 请求失败'})
    return reply.get('data')

def request(method, path, query=None, body=None):
    args = ['publish', '_request', '--method', method, '--path', path]
    if method != 'GET': args += ['--confirm']
    return invoke(args, query if method == 'GET' else body)

def upload(path):
    value = invoke(['publish', '_upload', '--file', str(Path(path).expanduser().resolve()), '--confirm'])
    return {'id': str(value['file_id']), 'url': value['url']}

def cover(account_id, path):
    return invoke(['publish', '_cover', '--account-id', str(account_id), '--file', str(Path(path).expanduser().resolve()), '--confirm'])
