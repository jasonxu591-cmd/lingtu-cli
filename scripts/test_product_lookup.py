import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


class ProductLookupTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name) / "商品 A"
        gallery = self.root / "AI参考图"
        gallery.mkdir(parents=True)
        self.index = gallery / "素材索引.json"
        self.image = gallery / "正面.jpg"
        self.image.write_bytes(b"reference")
        self.item = dict(id="A", path="AI参考图/正面.jpg", color="红",
                         use_mode="生图主参考", sha256=hashlib.sha256(b"reference").hexdigest())
        self.rows = [dict(page="封面", color="红", primary=["A"]),
                     dict(page="封面", color="蓝", primary=["A"])]
        self.data = dict(product_references=[self.item], page_lookup=self.rows)

    def run_lookup(self, skill="content-create", *args):
        self.index.write_text(json.dumps(self.data), encoding="utf-8")
        tool = Path(__file__).resolve().parents[1] / "skills" / ("lingtu-" + skill) / "scripts/product_lookup.py"
        return subprocess.run([sys.executable, str(tool), str(self.root), "--page", "封面", *args],
                              cwd=self.root, text=True, capture_output=True)

    def test_standalone_consumers(self):
        for skill in ("content-create", "content-inspiration", "xhs-remake"):
            result = self.run_lookup(skill, "--color", "红")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(json.loads(result.stdout)[0]["path"], str(self.image.resolve()))
            self.assertEqual(self.index.read_text(), json.dumps(self.data))

    def test_reject_ambiguous_wrong_color_and_modified(self):
        self.assertNotEqual(self.run_lookup().returncode, 0)
        self.assertNotEqual(self.run_lookup("content-create", "--color", "蓝").returncode, 0)
        self.rows.pop()
        self.image.write_bytes(b"modified")
        self.assertNotEqual(self.run_lookup().returncode, 0)

    def test_excluded_inputs(self):
        self.rows.pop()
        for change in [dict(status="archived"), dict(use_mode="资料核对"),
                       dict(local_revision=dict(replaced_sha256=[self.item["sha256"]])),
                       dict(path="../outside.jpg")]:
            self.data["product_references"] = [dict(self.item, **change)]
            self.assertNotEqual(self.run_lookup().returncode, 0, change)
