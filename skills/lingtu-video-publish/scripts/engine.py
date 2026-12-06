"""Internal CLI entry point. Local workflow only; no direct networking."""
from __future__ import annotations
import contextlib
import io
import json
import sys
from lib.cli_bridge import CLIError
from lib.diagnostics import diagnostic, phase

output = io.StringIO()
try:
    # Keep source compatibility for Python 3.9; argparse handles the local schema.
    with contextlib.redirect_stdout(output), contextlib.redirect_stderr(io.StringIO()):
        with phase('runtime_init'):
            from lib.cli import build_parser
        parser = build_parser()
        args = parser.parse_args()
        args.func(args)
    value = output.getvalue()
    # Go's public layer owns the final output/envelope; all workflow results are JSON.
    parsed = json.loads(value)
    print(json.dumps(parsed, ensure_ascii=False))
except CLIError as exc:
    error = dict(exc.error)
    if 'task' not in error:
        error['task'] = {'diagnostic': diagnostic(exc, 3)}
    print(json.dumps({'error': error}, ensure_ascii=False), file=sys.stderr)
    sys.exit(3)
except KeyboardInterrupt:
    print(json.dumps({'error': {'type': 'interrupted', 'message': '本地操作已停止，请通过批次ID查询原任务'}}), file=sys.stderr)
    sys.exit(130)
except SystemExit as exc:
    try:
        result = json.loads(output.getvalue())
    except ValueError:
        result = None
    if isinstance(result, dict) and result.get('failed_count', 0):
        unknown = any(row.get('status') == 'unknown' for row in result.get('rows', []))
        error = {'type': 'outcome_unknown' if unknown else 'task_failed',
                 'message': '部分发布任务结果未知，请保留记录并核实，不能自动重发' if unknown else '部分任务未提交，请检查原批次记录',
                 'task': result}
        print(json.dumps({'error': error}, ensure_ascii=False), file=sys.stderr)
        sys.exit(4 if unknown else 1)
    message = str(exc) if not isinstance(exc.code, int) else '命令参数无效，请使用 publish 子命令帮助'
    print(json.dumps({'error': {'type': 'validation', 'message': message}}, ensure_ascii=False), file=sys.stderr)
    sys.exit(2)
except json.JSONDecodeError:
    print(json.dumps({'error': {'type': 'validation', 'message': '发布参数必须为有效JSON，请检查条目或设置'}}), file=sys.stderr)
    sys.exit(2)
except Exception as exc:
    print(json.dumps({'error': {'type': 'internal',
        'message': '本地发布流程无法完成，请检查诊断位置并查询原批次状态',
        'task': {'diagnostic': diagnostic(exc, 5)}}}, ensure_ascii=False), file=sys.stderr)
    sys.exit(5)
