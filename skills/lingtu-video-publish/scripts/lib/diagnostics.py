"""Safe local failure locations, without exception text, source or locals."""
from contextlib import contextmanager
from pathlib import Path
import traceback


@contextmanager
def phase(name):
    try:
        yield
    except (Exception, SystemExit) as exc:
        if not hasattr(exc, 'publish_phase'):
            exc.publish_phase = name
        raise


def diagnostic(exc, exit_code):
    root = Path(__file__).resolve().parents[1]
    frames = []
    for frame in traceback.extract_tb(exc.__traceback__):
        try:
            relative = Path(frame.filename).resolve().relative_to(root)
        except ValueError:
            continue
        frames.append({'file': relative.as_posix(), 'function': frame.name, 'line': frame.lineno})
    return {'phase': getattr(exc, 'publish_phase', 'local_workflow'),
            'exception_type': type(exc).__name__, 'engine_exit_code': exit_code,
            'frames': frames[-12:]}
