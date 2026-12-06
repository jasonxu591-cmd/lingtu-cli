"""Private CLI state, never a user-managed schedule or output artifact."""
from __future__ import annotations
import json
import os
import re
import sqlite3
from pathlib import Path
from contextlib import contextmanager
from .plan import batch_lock
from .diagnostics import phase


class Batch:
    @phase('state_init')
    def __init__(self, batch_id):
        if not isinstance(batch_id, str) or not re.fullmatch(r'[a-f0-9]{32}', batch_id):
            raise SystemExit('批次ID无效，请使用发布预览返回的ID。')
        self.id = batch_id
        root = os.environ.get('LINGTU_PUBLISH_STATE_DIR')
        if not root or not Path(root).is_absolute():
            raise SystemExit('CLI内部状态目录未配置，请通过 lingtu publish 执行。')
        self.root = Path(root)
        self.root.mkdir(parents=True, exist_ok=True, mode=0o700)
        self.path = self.root / 'state.sqlite3'
        with self.connect() as db:
            db.execute('CREATE TABLE IF NOT EXISTS batches (id TEXT, key TEXT, value TEXT, PRIMARY KEY(id,key))')
        if os.name != 'nt':
            self.path.chmod(0o600)

    @contextmanager
    def connect(self):
        db = sqlite3.connect(self.path)
        try:
            db.execute('PRAGMA synchronous=FULL')
            with db:
                yield db
        finally:
            db.close()

    @phase('state_read')
    def get(self, key, default=None):
        with self.connect() as db:
            value = db.execute('SELECT value FROM batches WHERE id=? AND key=?', (self.id, key)).fetchone()
        return json.loads(value[0]) if value else default

    @phase('state_write')
    def set(self, key, value):
        with self.connect() as db:
            db.execute('INSERT OR REPLACE INTO batches VALUES (?,?,?)', (self.id, key, json.dumps(value, ensure_ascii=False)))

    def lock(self):
        directory = self.root / self.id
        directory.mkdir(mode=0o700, exist_ok=True)
        return batch_lock(directory)
