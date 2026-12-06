import argparse
import base64
from datetime import datetime, timedelta, timezone
import importlib.util
import json
from pathlib import Path
import struct
import tempfile
import threading
import unittest
from unittest import mock
import subprocess
import sys
import zlib

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("remake_workflow", ROOT / "skills/lingtu-content-inspiration/scripts/remake_workflow.py")
workflow = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(workflow)
SCAN_SPEC = importlib.util.spec_from_file_location("scan_assets", SPEC.origin.replace("remake_workflow.py", "scan_assets.py"))
scanner = importlib.util.module_from_spec(SCAN_SPEC)
SCAN_SPEC.loader.exec_module(scanner)


def png():
    def chunk(name, content):
        return struct.pack("!I", len(content)) + name + content + struct.pack("!I", zlib.crc32(name + content) & 0xffffffff)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack("!IIBBBBB", 2, 2, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(b"\0" + b"\xff\0\0" * 2 + b"\0" + b"\xff\0\0" * 2)) + chunk(b"IEND", b"")


class WorkflowTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.job = self.root / "internal/job"
        self.output = self.root / "outputs"
        self.spec = {"targetLanguage": "en", "targetMarket": None, "productLocks": ["red package", "SKU-1"], "pages": [self.page(1), self.page(2)]}
        self.plan = self.write("plan.json", self.spec)
        self.call("init", plan_file=str(self.plan), output_dir=str(self.output))
        self.call("approve-plan")
        WorkflowTests.use_legacy_job(self)

    def use_legacy_job(self):
        with workflow.journal(self.job) as (_, job):
            job.pop("textMode")

    def page(self, n):
        return {"number": n, "purpose": "show product", "text": "Exact English text", "prompt": "front view; warm light; product centered", "references": [{"role": "layout", "url": "https://media.example/reference.png"}, {"role": "product", "url": "https://media.example/product.png"}]}

    def write(self, name, value):
        target = self.root / name
        target.write_text(json.dumps(value), encoding="utf-8")
        return target

    def call(self, command, **kw):
        values = dict(command=command, job=str(self.job), page=1, plan_file=None, output_dir=None, path=None, response_file=None, model=None, size=None, resolution=None, quality=None, max_credits=None, max_reworks=0, reason=None, report_file=None, publication_file=None, name=None, date=None, revision_file=None, refresh_expired=False)
        values.update(kw)
        return workflow.execute(argparse.Namespace(**values))

    def prepare(self, n, price="2.0"):
        attempt = self.call("attempt", page=n)
        request = self.call("request", page=n, model="fixture", size="9:16", resolution="1K", quality="fixture")
        raw = json.dumps({"id": attempt["id"], "system": "create", "capability": "inspiration", "environment": "testing", "origin": "https://idea.example", "organization": "workspace-a"}).encode()
        ref = "lt1_" + base64.urlsafe_b64encode(raw).decode().rstrip("=")
        data = {"ref": ref, "task": {"id": attempt["id"], "kind": "image", "state": "processing", "priceCredits": price}}
        response = self.write("prepare-%s.json" % n, {"ok": True, "data": {"ref": ref, "requestId": attempt["id"], "maxCredits": price}})
        self.call("prepare", page=n, response_file=str(response))
        return attempt, data, request

    def finished(self, n, data, rework=False, image_bytes=None, review=True):
        self.call("begin-submit", page=n)
        task = {**data["task"], "state": "completed", "billingState": "captured", "chargedCredits": data["task"]["priceCredits"], "result": {"images": ["https://media.example/output.png"]}}
        response = self.write("status-%s.json" % n, {"ok": True, "data": {"ref": data["ref"], "task": task}})
        self.call("observe", page=n, response_file=str(response))
        image = self.root / ("page-%s.img" % n)
        image.write_bytes(image_bytes or png())
        download = self.write("download-%s.json" % n, {"ok": True, "data": {"ref": data["ref"], "files": [{"path": str(image)}]}})
        self.call("files", page=n, response_file=str(download))
        if not review:
            return image
        checks = {k: True for k in workflow.CHECKS}
        if rework:
            checks["text_correct"] = False
        report = self.write("review-%s.json" % n, {"decision": "rework" if rework else "pass", "checks": checks, "notes": "wrong text" if rework else "fixture review"})
        self.call("review", page=n, report_file=str(report))
        return image

    def test_lock_survives_file_retention_and_releases_on_process_exit(self):
        with workflow.workflow_lock(self.job):
            with self.assertRaisesRegex(ValueError, "正在使用"):
                self.call("show")
        code = "import importlib.util,os; from pathlib import Path; s=importlib.util.spec_from_file_location('w',%r); w=importlib.util.module_from_spec(s); s.loader.exec_module(w); lock=w.workflow_lock(Path(%r)); lock.__enter__(); os._exit(0)" % (SPEC.origin, str(self.job))
        subprocess.run([sys.executable, "-c", code], check=True, timeout=10)
        self.assertTrue(self.call("show")["approved"])
        self.assertTrue((self.job / ".workflow.lock").is_file())

    def test_reads_and_updates_work_when_all_deletion_is_denied(self):
        before = (self.job / "job.json").stat().st_mtime_ns
        with mock.patch.object(workflow.os, "unlink", side_effect=PermissionError("blocked")), mock.patch.object(Path, "rmdir", side_effect=PermissionError("blocked")):
            self.call("show")
            self.assertEqual((self.job / "job.json").stat().st_mtime_ns, before)
            self.call("attempt")
        original = (self.job / "job.json").read_bytes()
        with mock.patch.object(workflow.os, "replace", side_effect=PermissionError("interrupted")):
            with self.assertRaises(PermissionError):
                self.call("attempt", page=2)
        self.assertEqual((self.job / "job.json").read_bytes(), original)
        self.assertEqual(len(list(self.job.glob(".record-*"))), 1)
        self.call("show")

    def test_legacy_lock_is_preserved_and_never_automatically_bypassed(self):
        legacy = self.job / ".lock"
        legacy.mkdir()
        with self.assertRaisesRegex(ValueError, "旧版锁"):
            self.call("show")
        self.assertTrue(legacy.is_dir())
        legacy.rename(self.job / ".legacy-lock-archive")
        self.assertTrue(self.call("show")["approved"])

    def test_page_roles_exact_text_and_duplicate_submission_guard(self):
        first, _, request = self.prepare(1)
        self.prepare(2)
        body = workflow.read_json(request["requestFile"])
        self.assertEqual(body["n"], 1)
        self.assertEqual(body["image_urls"], ["https://media.example/reference.png", "https://media.example/product.png"])
        self.assertIn("Exact English text", body["prompt"])
        self.assertIn("red package", body["prompt"])
        self.call("authorize", max_credits="4.0")
        self.assertEqual(self.call("begin-submit")["action"], "submit")
        self.assertEqual(self.call("begin-submit")["action"], "get")
        with self.assertRaisesRegex(ValueError, "原任务"):
            self.call("attempt", reason="retry after network timeout")
        stored = self.call("show")
        self.assertEqual(stored["pages"][0]["attempts"][0]["id"], first["id"])
        self.assertEqual((self.job / "job.json").stat().st_mode & 0o777, 0o600)

    def test_creation_does_not_require_budget_authorization(self):
        self.prepare(1)
        self.prepare(2)
        self.assertIsNone(self.call("show")["authorization"])
        first = self.call("begin-submit", page=1)
        second = self.call("begin-submit", page=2)
        self.assertEqual(first["action"], "submit")
        self.assertEqual(second["action"], "submit")
        self.assertEqual(first["maxCredits"], "2.0")
        self.assertIsNone(self.call("show")["authorization"])

    def test_save_image_creates_local_jpeg_before_visual_review_and_reuses_it(self):
        _, first, _ = self.prepare(1)
        self.prepare(2)
        self.finished(1, first)
        # This test only checks persistence; remove the fixture's prior visual review.
        with workflow.journal(self.job) as (_, job):
            workflow.current(job["pages"][0]).pop("review", None)
        saved = self.call("save-image", page=1)
        path = Path(saved["savedPath"])
        self.assertTrue(path.read_bytes().startswith(b"\xff\xd8"))
        self.assertIn(self.output.resolve(), path.parents)
        self.assertFalse(saved["reviewed"])
        self.assertEqual(self.call("save-image", page=1)["savedPath"], str(path))
        self.assertEqual([p.name for p in path.parent.iterdir()], [path.name])

    def test_total_budget_covers_whole_set_not_each_page(self):
        self.call("authorize", max_credits="3.0")
        self.prepare(1)
        with self.assertRaisesRegex(ValueError, "准备整套"):
            self.call("begin-submit")
        self.prepare(2)
        with self.assertRaisesRegex(ValueError, "超过用户预算"):
            self.call("begin-submit")
        self.assertEqual(self.call("show")["pages"][0]["attempts"][0]["phase"], "prepared")

    def test_rework_is_new_paid_attempt_and_changes_only_that_page(self):
        _, data, _ = self.prepare(1)
        second, _, _ = self.prepare(2)
        self.call("authorize", max_credits="4.0", max_reworks=1)
        self.finished(1, data, rework=True)
        revised = self.page(1)
        revised["prompt"] = "large clearly separated letters; correct the failed text"
        revision = self.write("revision.json", revised)
        new = self.call("attempt", reason="wrong text", revision_file=str(revision))
        self.assertNotEqual(new["id"], data["task"]["id"])
        _, new_data, request = self.prepare(1)
        self.assertIn("correct the failed text", workflow.read_json(request["requestFile"])["prompt"])
        with self.assertRaisesRegex(ValueError, "超过用户预算"):
            self.call("begin-submit")
        self.call("authorize", max_credits="6.0", max_reworks=1)
        self.finished(1, new_data, rework=True)
        with self.assertRaisesRegex(ValueError, "返工次数"):
            self.call("attempt", reason="still wrong")
        self.assertEqual(self.call("show")["pages"][1]["attempts"][0]["id"], second["id"])

    def test_request_change_blocks_submission_without_opening_replacement(self):
        _, _, request = self.prepare(1)
        self.prepare(2)
        Path(request["requestFile"]).write_text('{}')
        with self.assertRaisesRegex(ValueError, "原请求文件已改变"):
            self.call("begin-submit")
        self.assertEqual(self.call("show")["pages"][0]["attempts"][0]["phase"], "prepared")

    def test_continuity_revision_replaces_only_unsubmitted_quote_without_rework(self):
        self.prepare(1)
        original, _, _ = self.prepare(2)
        self.call("authorize", max_credits="4.0")
        revised = self.page(2)
        revised["references"].append({"role": "continuity", "url": "https://media.example/approved-page.png"})
        revision = self.write("continuity.json", revised)
        self.call("attempt", page=2, revise_unsubmitted=True, reason="approved continuity reference", revision_file=str(revision))
        new, _, request = self.prepare(2)
        self.assertNotEqual(original["id"], new["id"])
        self.assertEqual(workflow.allocated(self.call("show")), 40)
        self.assertIn("https://media.example/approved-page.png", workflow.read_json(request["requestFile"])["image_urls"])
        self.call("begin-submit", page=2)
        with self.assertRaisesRegex(ValueError, "已提交"):
            self.call("attempt", page=2, revise_unsubmitted=True, reason="another reference", revision_file=str(revision))
        self.assertEqual(self.call("begin-submit", page=2)["action"], "get")

    def test_one_time_product_upload_builds_request_and_rejects_changed_assets(self):
        image = self.root / "product.png"
        image.write_bytes(png())
        with workflow.journal(self.job) as (_, job):
            job["plan"]["pages"][0]["references"][1] = {"role": "product", "path": str(image)}
        response = self.write("upload.json", {"ok": True, "data": {"id": "media-1", "url": "https://media.example/own.png", "width": 2, "height": 2}})
        self.call("asset", path=str(image), response_file=str(response))
        self.call("attempt")
        request_options = dict(model="fixture", size="9:16", resolution="1K", quality="fixture")
        request = self.call("request", **request_options)
        self.assertEqual(workflow.read_json(request["requestFile"])["image_urls"], [
            "https://media.example/reference.png",
            "https://media.example/own.png",
        ])
        image.write_bytes(png() + b"changed")
        with self.assertRaisesRegex(ValueError, "内容已改变"):
            self.call("request", **request_options)

    def test_partial_delivery_blocked_and_complete_package_is_real_jpeg(self):
        _, first, _ = self.prepare(1)
        _, second, _ = self.prepare(2)
        self.call("authorize", max_credits="4.0")
        self.finished(1, first)
        publication = self.root / "publication.md"
        publication.write_text("# Publication plan\nTitle\nBody\nSource\n", encoding="utf-8")
        args = dict(publication_file=str(publication), name="fixture", date="2026-10-26")
        with self.assertRaisesRegex(ValueError, "有页面未通过"):
            self.call("deliver", **args)
        self.finished(2, second)
        prior = self.output / "2026-10-26-fixture-01"
        prior.mkdir(parents=True)
        (prior / "keep.txt").write_text("user content")
        with mock.patch.object(workflow.os, "unlink", side_effect=PermissionError("blocked")), mock.patch.object(Path, "rmdir", side_effect=PermissionError("blocked")):
            result = self.call("deliver", **args)
        output = Path(result["outputDir"])
        self.assertEqual(output.name, "2026-10-26-fixture-02")
        self.assertEqual(sorted(p.name for p in output.iterdir()), ["01.jpg", "02.jpg", "发布计划.md"])
        self.assertTrue((output / "01.jpg").read_bytes().startswith(b"\xff\xd8"))
        self.assertEqual((prior / "keep.txt").read_text(), "user content")
        with self.assertRaisesRegex(ValueError, "已交付"):
            self.call("deliver", **args)

    def test_new_job_composes_after_download_and_delivers_the_reviewed_bytes(self):
        try:
            from PIL import Image, ImageChops
        except ImportError:
            self.skipTest("Pillow is required for the real composition test")
        fonts = (Path("/System/Library/Fonts/Helvetica.ttc"),
                 Path("/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"),
                 Path("C:/Windows/Fonts/arial.ttf"))
        font = next((font for font in fonts if font.is_file()), None)
        if font is None:
            self.skipTest("No local test font")
        fixture = self.root / "background.png"
        Image.new("RGB", (400, 640), "#3B573D").save(fixture)
        photo_page = {"number": 2, "purpose": "show product detail",
                      "text": self.page(1)["text"], "sourcePhoto": str(fixture)}
        self.job = self.root / "local-text"
        plan = self.write("mixed.json", {**self.spec, "pages": [self.page(1), photo_page]})
        self.call("init", plan_file=str(plan), output_dir=str(self.output))
        self.call("approve-plan")
        photo_attempt = self.call("attempt", page=2)
        self.assertEqual(photo_attempt["next"], "compose")
        self.assertEqual(self.call("attempt", page=2),
                         {"id": photo_attempt["id"], "reused": True, "next": "compose"})
        with self.assertRaisesRegex(ValueError, "直接本地排版"):
            self.call("begin-submit", page=2)
        _, first, request = self.prepare(1)
        prompt = workflow.read_json(request["requestFile"])["prompt"]
        self.assertNotIn(self.page(1)["text"], prompt)
        self.assertIn("无需预留文字区", prompt)
        self.assertIn("真实的印字、标识与刻字", prompt)

        original = self.finished(1, first, image_bytes=fixture.read_bytes(), review=False)
        self.assertEqual(self.call("save-image"), {"originalPath": str(original.resolve()), "needsComposition": True})
        self.assertEqual(self.call("save-image", page=2),
                         {"originalPath": str(fixture), "needsComposition": True})

        publication = self.root / "publication.md"
        publication.write_text("# Publication", encoding="utf-8")
        delivery = dict(publication_file=str(publication), name="fixture", date="2026-12-04")
        checks = {key: True for key in workflow.CHECKS}
        report = self.write("report.json", {"decision": "pass", "checks": checks})
        with self.assertRaisesRegex(ValueError, "先执行 compose"):
            self.call("review", report_file=str(report))
        with self.assertRaisesRegex(ValueError, "未通过"):
            self.call("deliver", **delivery)

        block = {"text": "Exact English\ntext", "box": [0.08, 0.10, 0.80, 0.27],
                 "size": 33, "strokeWidth": 2}
        layout = {"font": str(font), "blocks": [block]}
        path = self.write("layout.json", layout)
        first_composition = self.call("compose", layout_file=str(path))
        self.assertEqual(self.call("compose", layout_file=str(path)), first_composition)
        with Image.open(first_composition["savedPath"]) as composed, Image.open(original) as base:
            self.assertEqual(composed.size, base.size)
            edited = ImageChops.difference(composed, base).crop((32, 64, 352, 230))
            self.assertGreater(edited.getextrema()[0][1], 100)
        self.assertEqual(original.read_bytes(), fixture.read_bytes())
        self.write("report.json", {"decision": "pass", "checks": checks,
                                  "imageSha256": first_composition["imageSha256"]})
        self.call("review", report_file=str(report))

        block["box"] = [0.08, 0.60, 0.80, 0.27]
        self.write("layout.json", layout)
        second_composition = self.call("compose", layout_file=str(path))
        self.assertNotEqual(first_composition["imageSha256"], second_composition["imageSha256"])
        self.assertEqual(len(self.call("show")["pages"][0]["attempts"]), 1)
        with self.assertRaisesRegex(ValueError, "当前合成图"):
            self.call("review", report_file=str(report))
        with self.assertRaisesRegex(ValueError, "未通过"):
            self.call("deliver", **delivery)

        self.write("report.json", {"decision": "pass", "checks": checks,
                                  "imageSha256": second_composition["imageSha256"]})
        self.call("review", report_file=str(report))
        photo_composition = self.call("compose", page=2, layout_file=str(path))
        self.write("report.json", {"decision": "pass", "checks": checks,
                                  "imageSha256": photo_composition["imageSha256"]})
        self.call("review", page=2, report_file=str(report))
        composed = Path(second_composition["savedPath"])
        accepted_bytes = composed.read_bytes()
        composed.write_bytes(accepted_bytes + b"tampered")
        with self.assertRaisesRegex(ValueError, "合成图被修改"):
            self.call("deliver", **delivery)
        composed.write_bytes(accepted_bytes)
        output = Path(self.call("deliver", **delivery)["outputDir"])
        self.assertEqual((output / "01.jpg").read_bytes(), accepted_bytes)
        self.assertEqual((output / "02.jpg").read_bytes(), Path(photo_composition["savedPath"]).read_bytes())
        self.assertEqual(workflow.sha(fixture), workflow.sha(original))

    def test_inventory_deduplicates_contents_without_claiming_visual_analysis(self):
        first = self.root / "one.png"
        second = self.root / "two.png"
        first.write_bytes(png())
        second.write_bytes(png())
        result = scanner.scan([str(first), str(second)])
        self.assertEqual(result["assets"][1]["duplicateOf"], str(first))
        self.assertIsNone(result["assets"][0]["visualAnalysis"])

    def test_combined_budget_includes_already_paid_extraction(self):
        with workflow.journal(self.job) as (_, job):
            job["plan"]["priorCharges"] = [{"reason": "TikTok extraction", "chargedCredits": "3.0"}]
        self.prepare(1)
        self.prepare(2)
        with self.assertRaisesRegex(ValueError, "上限低于"):
            self.call("authorize", max_credits="4.0")
        self.call("authorize", max_credits="7.0")
        self.assertEqual(self.call("begin-submit")["action"], "submit")

    def test_uncertain_response_never_opens_a_replacement_attempt(self):
        _, data, _ = self.prepare(1)
        self.prepare(2)
        self.call("authorize", max_credits="8.0", max_reworks=2)
        self.call("begin-submit")
        task = {**data["task"], "state": "outcome_unknown", "billingState": "held", "chargedCredits": None}
        response = self.write("unknown.json", {"ok": True, "data": {"ref": data["ref"], "task": task}})
        self.call("observe", response_file=str(response))
        with self.assertRaisesRegex(ValueError, "原任务"):
            self.call("attempt", reason="network problem")
        self.assertEqual(self.call("begin-submit")["action"], "get")
        self.assertEqual(workflow.allocated(self.call("show")), 40)

    def test_initialization_preserves_prepared_analysis_and_existing_journal(self):
        other = self.root / "prepared"
        other.mkdir()
        analysis = other / "assets-analysis.json"
        analysis.write_text("existing analysis", encoding="utf-8")
        self.call("init", job=str(other), plan_file=str(self.plan), output_dir=str(self.output))
        before = (other / "job.json").read_bytes()
        with self.assertRaisesRegex(ValueError, "已有工作档案"):
            self.call("init", job=str(other), plan_file=str(self.plan), output_dir=str(self.output))
        self.assertEqual((other / "job.json").read_bytes(), before)
        self.assertEqual(analysis.read_text(), "existing analysis")


class BatchTests(unittest.TestCase):
    page = WorkflowTests.page
    write = WorkflowTests.write
    call = WorkflowTests.call
    prepare = WorkflowTests.prepare
    def setUp(self):
        WorkflowTests.setUp(self)
        sys.path.insert(0, str(Path(SPEC.origin).parent))
        self.addCleanup(lambda: sys.path.pop(0))
        import remake_batch
        self.batch = remake_batch
        self.args = argparse.Namespace(command="submit", job=str(self.job), cli=sys.executable, env="testing", concurrency=2, pages=None)
        self.args.individual = True

    def prepared(self):
        self.prepare(1)
        self.prepare(2)
        self.call("authorize", max_credits="4.0")

    def response(self, command, **kwargs):
        self.assertEqual(command[1:5], ["--env", "testing", "--request-timeout", "45s"])
        operation, ref = command[7:9]
        encoded = ref[4:]
        task_id = json.loads(base64.urlsafe_b64decode(encoded + "=" * (-len(encoded) % 4)))["id"]
        raw = {"ok": True, "data": {"ref": ref, "task": {"id": task_id, "kind": "image", "state": "processing", "billingState": "held"}}}
        kwargs["stdout"].write(json.dumps(raw).encode())
        return subprocess.CompletedProcess(command, 0)

    def test_submits_before_waiting_and_resumes_only_by_get(self):
        self.prepared()
        barrier = threading.Barrier(2)
        operations = []
        def invoke(command, **kwargs):
            operations.append(command[7])
            barrier.wait(timeout=5)  # Serial execution would fail here.
            return self.response(command, **kwargs)
        with mock.patch.object(self.batch, "run_cli", side_effect=invoke):
            result = self.batch.run_batch(self.args)
        self.assertEqual(operations, ["submit", "submit"])
        self.assertTrue(all(p["state"] == "processing" for p in result["pages"]))
        operations.clear()
        with mock.patch.object(self.batch, "run_cli", side_effect=invoke):
            self.batch.run_batch(self.args)
        self.assertEqual(operations, ["get", "get"])
        self.assertEqual(len(list((self.job / "batch").glob("page-*.json"))), 8)

    def test_server_batch_recovers_children_and_continues_only_explicitly(self):
        photo = self.root / "photo.png"
        photo.write_bytes(png())
        with workflow.journal(self.job) as (_, job):
            job["textMode"] = workflow.LOCAL_TEXT
            job["plan"]["pages"].append({"number": 3, "purpose": "show detail",
                                        "text": "Product detail", "sourcePhoto": str(photo)})
            job["pages"].append({"number": 3, "attempts": []})
        self.call("attempt", page=3)
        self.prepared()
        self.args.individual = False
        operations, original_refs = [], {}
        members = ["11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"]
        scope = {"system": "create", "environment": "testing", "origin": "https://idea.example",
                 "organization": "workspace-a"}

        def ref(task_id, capability, **extra):
            data = {**scope, **extra, "id": task_id, "capability": capability}
            return "lt1_" + base64.urlsafe_b64encode(json.dumps(data).encode()).decode().rstrip("=")

        def batch_api(args, cli, action, *values):
            operations.append(action)
            if action == "prepare":
                request = workflow.read_json(values[1])
                self.assertEqual(len(request["items"]), 2)
                original_refs.update(id=request["requestId"], items=request["items"],
                                     ref=ref(request["requestId"], "inspiration-image-batch", count=2))
                return {"ref": original_refs["ref"], "requestId": request["requestId"]}
            self.assertEqual(values, (original_refs["ref"],))
            if action == "submit":
                raise subprocess.TimeoutExpired("batch submit", 10)
            return {"ref": original_refs["ref"], "taskRefs": [ref(x, "inspiration") for x in members],
                    "batch": {"id": original_refs["id"], "groupId": original_refs["id"],
                              "items": [{**item, "id": child, "prompt": item["input"]["prompt"],
                                         "state": "submitted" if i == 0 or action == "continue" else "pending"}
                                        for i, (item, child) in enumerate(zip(original_refs["items"], members))]}}

        with mock.patch.object(self.batch.server_batch, "invoke", side_effect=batch_api), mock.patch.object(self.batch, "run_cli", side_effect=self.response) as queries:
            failed = self.batch.run_batch(self.args)
            self.assertTrue(failed["batches"][0]["needsAttention"])
            self.assertEqual(failed["pages"][2], {"page": 3, "action": "local-photo", "state": "local_photo",
                                                  "originalPath": str(photo), "needsComposition": True})
            self.assertFalse(queries.called)
            recovered = self.batch.run_batch(self.args)
            self.assertEqual(operations, ["prepare", "submit", "get"])
            self.assertEqual(recovered["batches"][0]["pendingPages"], [2])
            self.assertEqual(queries.call_count, 1)
            self.args.command, self.args.pages = "continue", [2]
            final = self.batch.run_batch(self.args)
            self.assertEqual(operations, ["prepare", "submit", "get", "continue"])
            self.assertEqual(final["batches"][0]["state"], "submitted")
            self.assertEqual(queries.call_count, 2)
        first, second, local = [workflow.current(page) for page in self.call("show")["pages"]]
        self.assertEqual([a["remoteId"] for a in (first, second)], members)
        self.assertTrue(all(a["task"]["state"] == "processing" for a in (first, second)))
        self.assertEqual(local["phase"], "local_photo")
        self.assertNotIn("serverBatch", local)
        self.assertNotIn("maxCredits", local)

    def test_default_resolution_is_fixed_and_recovery_does_not_override(self):
        self.prepared()
        with mock.patch.object(self.batch, "run_cli", side_effect=self.response) as network:
            self.batch.run_batch(self.args)
        for call in network.call_args_list:
            command = call.args[0]
            self.assertEqual(command[command.index("--resolution") + 1], "1K")
        self.args.resolution = "2K"
        with mock.patch.object(self.batch, "run_cli", side_effect=self.response) as network:
            self.batch.run_batch(self.args)
        for call in network.call_args_list:
            self.assertEqual(call.args[0][7], "get")
            self.assertNotIn("--resolution", call.args[0])

    def test_explicit_resolution_is_forwarded_for_fresh_submissions(self):
        self.prepared()
        self.args.resolution = "2K"
        with mock.patch.object(self.batch, "run_cli", side_effect=self.response) as network:
            self.batch.run_batch(self.args)
        for call in network.call_args_list:
            command = call.args[0]
            self.assertEqual(command[command.index("--resolution") + 1], "2K")

    def test_invalid_resolution_blocks_before_submission_markers(self):
        self.prepared()
        for resolution in ["", " 2K", None]:
            self.args.resolution = resolution
            with self.subTest(resolution=resolution), mock.patch.object(self.batch, "run_cli") as network:
                with self.assertRaisesRegex(ValueError, "--resolution"):
                    self.batch.run_batch(self.args)
                network.assert_not_called()
        self.assertTrue(all(workflow.current(p)["phase"] == "prepared" for p in self.call("show")["pages"]))

    def test_changed_page_blocks_entire_batch_before_network(self):
        self.prepare(1)
        _, _, request = self.prepare(2)
        Path(request["requestFile"]).write_text('{}')
        with mock.patch.object(self.batch, "run_cli") as network:
            with self.assertRaisesRegex(ValueError, "原请求文件已改变"):
                self.batch.run_batch(self.args)
        network.assert_not_called()
        self.assertTrue(all(workflow.current(p)["phase"] == "prepared" for p in self.call("show")["pages"]))

    def test_timeout_preserves_marker_and_recovers_original_ref(self):
        self.prepared()
        self.args.pages = [1]
        with mock.patch.object(self.batch, "run_cli", side_effect=subprocess.TimeoutExpired("fixture", 60)) as network:
            result = self.batch.run_batch(self.args)
        self.assertEqual(network.call_count, 1)
        page = result["pages"][0]
        self.assertTrue(page["needsAttention"])
        self.assertTrue(Path(page["responseFile"]).exists())
        self.assertTrue(Path(page["stderrFile"]).exists())
        self.assertEqual(workflow.current(self.call("show")["pages"][0])["phase"], "submission_started")
        with mock.patch.object(self.batch, "run_cli", side_effect=self.response) as network:
            recovered = self.batch.run_batch(self.args)
        self.assertEqual(network.call_args.args[0][7:9], ["get", page["ref"]])
        self.assertEqual(recovered["pages"][0]["state"], "processing")
        self.assertEqual(workflow.current(self.call("show")["pages"][1])["phase"], "prepared")

    def test_real_cli_process_receives_environment_and_persists_response(self):
        self.prepared()
        cli = self.root / "fixture-cli"
        cli.write_text("#!" + sys.executable + "\n" + "\n".join([
            "import sys,json,base64",
            "assert sys.argv[1:5] == ['--env','testing','--request-timeout','45s']",
            "assert sys.argv[5:8] == ['inspiration','tasks','submit']",
            "assert sys.argv[9:14] == ['--json','--max-credits','2.0','--kind','image']",
            "assert sys.argv[14] == '--request-file' and json.load(open(sys.argv[15]))['n'] == 1",
            "assert sys.argv[16:18] == ['--resolution','1K']",
            "ref=sys.argv[8]; raw=ref[4:]",
            "task_id=json.loads(base64.urlsafe_b64decode(raw+'='*(-len(raw)%4)))['id']",
            "print(json.dumps({'ok':True,'data':{'ref':ref,'task':{'id':task_id,'kind':'image','state':'queued','billingState':'held'}}}))",
        ]) + "\n")
        cli.chmod(0o700)
        self.args.cli = str(cli)
        result = self.batch.run_batch(self.args)
        self.assertEqual([p["state"] for p in result["pages"]], ["queued", "queued"])
        self.assertTrue(all(workflow.current(p)["task"]["state"] == "queued" for p in self.call("show")["pages"]))
        self.assertTrue(all(Path(p["responseFile"]).stat().st_mode & 0o777 == 0o600 for p in result["pages"]))

    def test_twenty_requests_run_together_and_twenty_first_queues(self):
        with workflow.journal(self.job) as (_, job):
            for number in range(3, 22):
                job["plan"]["pages"].append(self.page(number))
                job["pages"].append({"number": number, "attempts": []})
        for number in range(1, 22):
            self.prepare(number)
        self.call("authorize", max_credits="42.0")
        self.args.concurrency = 20
        barrier = threading.Barrier(20)
        lock = threading.Lock()
        counts = {"entered": 0, "active": 0, "peak": 0}
        def invoke(command, **kwargs):
            with lock:
                counts["entered"] += 1
                position = counts["entered"]
                counts["active"] += 1
                counts["peak"] = max(counts["peak"], counts["active"])
            try:
                if position <= 20:
                    barrier.wait(timeout=10)
                return self.response(command, **kwargs)
            finally:
                with lock:
                    counts["active"] -= 1
        with mock.patch.object(self.batch, "run_cli", side_effect=invoke):
            result = self.batch.run_batch(self.args)
        self.assertEqual(counts["peak"], 20)
        self.assertEqual(counts["entered"], 21)
        self.assertTrue(all(p["state"] == "processing" for p in result["pages"]))
        for concurrency in (0, 21):
            self.args.concurrency = concurrency
            with self.subTest(concurrency=concurrency), mock.patch.object(self.batch, "run_cli") as network:
                with self.assertRaisesRegex(ValueError, "1–20"):
                    self.batch.run_batch(self.args)
                network.assert_not_called()

    def completed_response(self, command, **kwargs):
        operation, ref = command[7:9]
        encoded = ref[4:]
        task_id = json.loads(base64.urlsafe_b64decode(encoded + "=" * (-len(encoded) % 4)))["id"]
        if operation == "download":
            destination = Path(command[command.index("--directory") + 1])
            image = destination / "original.img"
            image.write_bytes(png())
            data = {"ref": ref, "files": [{"path": str(image)}]}
        else:
            data = {"ref": ref, "task": {"id": task_id, "kind": "image", "state": "completed", "billingState": "captured", "chargedCredits": "2.0", "result": {"images": ["https://media.example/output.png"]}}}
        kwargs["stdout"].write(json.dumps({"ok": True, "data": data}).encode())
        return subprocess.CompletedProcess(command, 0)

    def test_completed_submission_immediately_downloads_and_saves_without_budget_step(self):
        self.prepare(1)
        self.prepare(2)
        with mock.patch.object(self.batch, "run_cli", side_effect=self.completed_response) as network:
            result = self.batch.run_batch(self.args)
        self.assertEqual([c.args[0][7] for c in network.call_args_list].count("submit"), 2)
        self.assertEqual([c.args[0][7] for c in network.call_args_list].count("download"), 2)
        self.assertEqual(result["savedImages"], 2)
        for page in result["pages"]:
            self.assertTrue(Path(page["savedPath"]).read_bytes().startswith(b"\xff\xd8"))
            self.assertTrue(Path(page["originalPath"]).exists())
            self.assertFalse(page["reviewed"])
        self.args.command = "get"
        with mock.patch.object(self.batch, "run_cli") as network:
            again = self.batch.run_batch(self.args)
        network.assert_not_called()
        self.assertEqual({p["savedPath"] for p in result["pages"]}, {p["savedPath"] for p in again["pages"]})

    def test_new_batch_reports_downloaded_pages_ready_to_compose(self):
        with workflow.journal(self.job) as (_, job):
            job["textMode"] = workflow.LOCAL_TEXT
        self.prepare(1)
        self.prepare(2)
        with mock.patch.object(self.batch, "run_cli", side_effect=self.completed_response):
            result = self.batch.run_batch(self.args)
        self.assertEqual(result["pendingComposition"], 2)
        self.assertEqual(result["savedImages"], 0)
        for page in result["pages"]:
            self.assertTrue(Path(page["originalPath"]).exists())
            self.assertTrue(page["needsComposition"])
            self.assertNotIn("savedPath", page)
        self.args.command = "get"
        with mock.patch.object(self.batch, "run_cli") as network:
            self.assertEqual(self.batch.run_batch(self.args)["pendingComposition"], 2)
        network.assert_not_called()

    def test_failed_download_resumes_completed_task_without_generating_again(self):
        self.prepare(1)
        self.prepare(2)
        def fail_download(command, **kwargs):
            if command[7] == "download":
                kwargs["stderr"].write(json.dumps({"ok": False, "error": {"type": "network"}}).encode())
                return subprocess.CompletedProcess(command, 4)
            return self.completed_response(command, **kwargs)
        with mock.patch.object(self.batch, "run_cli", side_effect=fail_download):
            failed = self.batch.run_batch(self.args)
        self.assertTrue(all(p.get("needsAttention") and not p["downloaded"] for p in failed["pages"]))
        refs = [p["ref"] for p in failed["pages"]]
        self.args.command = "get"
        with mock.patch.object(self.batch, "run_cli", side_effect=self.completed_response) as network:
            recovered = self.batch.run_batch(self.args)
        self.assertEqual([c.args[0][7] for c in network.call_args_list], ["download", "download"])
        self.assertEqual([p["ref"] for p in recovered["pages"]], refs)
        self.assertEqual(recovered["savedImages"], 2)
        self.assertTrue(all(len(p["attempts"]) == 1 for p in self.call("show")["pages"]))

    def test_second_runner_cannot_operate_same_job(self):
        self.prepared()
        with self.batch.batch_lock(self.job):
            with self.assertRaisesRegex(ValueError, "正在使用"):
                self.batch.run_batch(self.args)


if __name__ == "__main__":
    unittest.main()
