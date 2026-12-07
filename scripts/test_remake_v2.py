"""Offline verification of cover-first production gates, using local fixture images."""
import importlib.util
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

SKILL_SCRIPTS = Path(__file__).resolve().parents[1] / "skills/lingtu-content-inspiration/scripts"
sys.path.insert(0, str(SKILL_SCRIPTS))
try:
    import remake_v2 as v2
    import remake_workflow as engine
finally:
    sys.path.pop(0)

if importlib.util.find_spec("PIL") is not None:
    from PIL import Image
else:
    Image = None


@unittest.skipUnless(Image is not None, "Pillow is required for image workflows")
class ProductionTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.production = v2.Production(self.root / "production")
        self.photo = self.root / "product.jpg"
        Image.new("RGB", (24, 42), "green").save(self.photo)
        for pattern in ("angles", "details", "closeups"):
            self.production.extract(dict(id=pattern, version="v1", name=pattern, fit="physical item",
                                         angle="see actual construction", style="window light", coverPrompt="overview",
                                         categories=["wearables"], structure=["hook", "detail"],
                                         followupPrompts=["similar light"], quality=["real facts"],
                                         source={"origin": "https://example.com/source", "images": [str(self.photo)]}))
        for product in ("dog", "dino"):
            self.production.product(dict(id=product, version="v1", name=product, facts=[product],
                                         locks=["green"], images=[str(self.photo)]))

    def lifecycle(self, pattern, state):
        self.production.lifecycle(dict(id=pattern, version="v1", state=state))

    def covers(self, batch="one", product="dog", variants=(("angles", 1),), specified=False, test=False):
        choices = []
        for pattern, count in variants:
            choice = dict(id=pattern, version="v1", variants=[
                dict(idea=f"Composition {i}", purpose="show construction", text="Take a closer look", prompt=f"scene {i}")
                for i in range(count)])
            if specified:
                choice["count"] = count
            choices.append(choice)
        return self.production.covers(dict(batch=batch, product=product, productVersion="v1",
                                           total=sum(n for _, n in variants), patterns=choices, test=test, study="test-study"))

    def finish_image(self, item, color):
        stage = self.production.stage(item)
        job = Path(stage["job"])
        self.assertEqual(self.production.stage(item)["job"], stage["job"])
        with engine.journal(job) as (_, record):
            spec = record["plan"]["pages"][0]
            photo = job / "finished.jpg"
            Image.new("RGB", (24, 42), color).save(photo)
            request = job / "fixture-request.json"
            engine.write_private(request, dict(prompt=spec["prompt"], model="local-fixture", size="9:16",
                                               quality="fixture", resolution="1K", n=1))
            record["pages"][0]["attempts"].append(dict(
                id="fixture", file=dict(savedPath=str(photo), layout={"font": "fixture"}, savedSha256=engine.sha(photo)),
                requestFile=str(request), submissionStartedAt=v2.now(), task={"chargedCredits": "1.0"},
                review=dict(decision="pass", imageSha256=engine.sha(photo))))
        return self.production.collect(item)["image"]

    def start(self, id_="work", batch="one"):
        return self.production.start(dict(id=id_, batch=batch, candidate="c001", name="系列", total=3,
                                          outputDir=str(self.root / "deliveries"), date="2026-12-05", outline=[
                dict(number=1, purpose="introduce"),
                dict(number=2, purpose="closer look", text="Front", prompt="front detail"),
                dict(number=3, purpose="complete", text="Back", prompt="back detail", previous=[2])]))

    def review(self, id_="work", passed=True):
        state = self.production.show({"id": id_})
        self.production.suite_review(dict(id=id_, revision=state["revision"], images=state["images"],
                                          notes="Local fixture verification", decision="pass" if passed else "rework",
                                          checks={name: passed for name in v2.SUITE_CHECKS}))
        return {k: state[k] for k in ("id", "revision", "images")}

    def test_lifecycle_and_counts(self):
        with self.assertRaisesRegex(ValueError, "已启用"):
            self.covers()
        self.lifecycle("angles", "testing")
        self.covers("testing", test=True)
        for pattern in ("angles", "details", "closeups"):
            self.lifecycle(pattern, "enabled")
        info = self.covers(variants=(("angles", 2), ("details", 2), ("closeups", 1)))
        self.assertEqual(info["counts"], [2, 2, 1])
        self.assertEqual(self.covers("two", "dino", (("angles", 1), ("details", 3)), specified=True)["counts"], [1, 3])
        self.lifecycle("angles", "disabled")
        self.production.stage({"batch": "two", "candidate": "c001"})
        with self.assertRaisesRegex(ValueError, "已启用"):
            self.covers("disabled")

    def test_batch_render_reuses_the_same_jobs(self):
        self.lifecycle("angles", "enabled")
        self.covers(variants=(("angles", 2),))
        locators = [{"batch": "one", "candidate": f"c{i:03d}"} for i in (1, 2)]
        expected = set()
        for item in locators:
            stage = self.production.stage(item)
            job = Path(stage["job"])
            expected.add(str(job))
            with engine.journal(job) as (_, record):
                request = job / "fixture-request.json"
                engine.write_private(request, {"resolution": "1K"})
                record["pages"][0]["attempts"].append(
                    {"phase": "submission_started", "ref": "fixture", "requestFile": str(request)})
        with patch.object(v2.remake_batch, "run_batch", return_value={
                "pages": [{"state": "processing"}], "batches": []}) as run:
            result = self.production.render({"items": locators, "operation": "get", "cli": sys.executable})
        self.assertEqual({call.args[0].job for call in run.call_args_list}, expected)
        self.assertTrue(all(call.args[0].command == "get" for call in run.call_args_list))
        self.assertEqual([item["state"] for item in result["items"]], ["processing", "processing"])

    def test_compact_pattern_keeps_no_product_cover_and_uses_real_proof(self):
        pattern = {"id": "compact", "version": "v1", "pageSequenceSource": "suggested",
                   "spec": {"name": "场景种草", "pages": ["钩子", "种草", "证明"], "direction": "用场景引出商品"},
                   "source": {"origin": "https://example.com/cover", "images": [str(self.photo)]}}
        with self.assertRaisesRegex(ValueError, "单张来源"):
            self.production.extract({**pattern, "pageSequenceSource": "observed_page"})
        self.production.extract(pattern)
        proof = self.root / "photo.jpg"
        Image.new("RGB", (24, 42), "yellow").save(proof)
        product = self.production.product({"id": "stick", "version": "v1", "name": "防晒棒",
                    "facts": ["包装为黄色"], "locks": ["木纹底座"], "images": [str(self.photo)],
                    "evidence": [{"path": str(proof), "claim": "开盖是棒体", "source": "商品官方照片"}]})
        variant = {"idea": "抬手遮阳", "purpose": "引出海边烈日", "text": "", "prompt": "手机自拍", "productVisible": False}
        case = {"batch": "compact", "product": "stick", "productVersion": "v1", "total": 1, "test": True,
                "patterns": [{"id": "compact", "version": "v1", "variants": [variant]}]}
        self.production.covers(case)
        locator = {"batch": "compact", "candidate": "c001"}
        staged = self.production.stage(locator)
        self.assertEqual(staged["references"], [])
        args = {"job": staged["job"], "page": 1}
        engine.execute(SimpleNamespace(command="attempt", reason=None, revision_file=None, **args))
        raw = engine.execute(SimpleNamespace(command="request", model="fixture", size="4:5",
                                             quality="fixture", resolution="1K", **args))
        request = engine.read_json(raw["requestFile"])
        self.assertEqual(request["image_urls"], [])
        self.assertNotIn("木纹底座", request["prompt"])
        self.assertNotIn("包装为黄色", request["prompt"])
        self.assertIn("钩子", request["prompt"])
        cover = self.finish_image(locator, "blue")
        start = {"id": "compact-work", **locator, "name": "海边防晒", "total": 3,
                 "outputDir": str(self.production.root / "test-deliveries" / "compact"), "date": "2026-12-06",
                 "outline": [{"number": 1, "purpose": "遮阳开场"},
                             {"number": 2, "purpose": "展示防晒棒", "prompt": "手持防晒棒", "text": "海边带上它"},
                             {"number": 3, "purpose": "核对棒体", "text": "", "evidenceClaim": "开盖是棒体"}]}
        with self.assertRaisesRegex(ValueError, "人工确认"):
            self.production.start(start)
        self.production.select({"batch": "compact", "candidates": ["c001"], "decision": "confirmed"})
        self.production.start(start)
        page_two = self.production.stage({"id": start["id"], "page": 2})
        self.assertEqual([ref["role"] for ref in page_two["references"]], ["product", "continuity"])
        resumed = self.production.stage({"id": start["id"], "page": 2})
        self.assertEqual(resumed, {**page_two, "reused": True})
        item = {"id": start["id"], "page": 3}
        page_three = self.production.stage(item)
        self.assertEqual(page_three["mode"], "source-photo")
        self.assertEqual(page_three["references"], [])
        with self.assertRaisesRegex(ValueError, "无需 prepare"):
            self.production.prepare(item)
        args = {"job": page_three["job"], "page": 1}
        layout = self.root / "layout.json"
        engine.write_private(layout, {"blocks": []})
        result = engine.execute(SimpleNamespace(command="compose", layout_file=layout, **args))
        report = self.root / "review.json"
        engine.write_private(report, {"decision": "pass", "checks": dict.fromkeys(engine.CHECKS, True),
                                      "imageSha256": result["imageSha256"]})
        engine.execute(SimpleNamespace(command="review", report_file=report, **args))
        self.production.collect(item)
        work = engine.read_json(self.production.path("works", start["id"]))
        evidence = work["pages"]["3"]["versions"][0]
        self.assertEqual(evidence["sourcePhoto"], product["evidence"][0])
        self.assertEqual(evidence["chargedCredits"], "0")
        self.assertEqual(work["cover"]["image"], cover)

    def test_cover_review_rework_rollback_and_delivery(self):
        self.lifecycle("angles", "enabled")
        self.covers()
        self.covers("two", "dino", (("angles", 3),))
        for batch in ("one", "two"):
            self.finish_image({"batch": batch, "candidate": "c001"}, "red")
        for index, color in ((2, "white"), (3, "black")):
            self.finish_image({"batch": "two", "candidate": f"c{index:03d}"}, color)
        with self.assertRaisesRegex(ValueError, "确认"):
            self.start()
        self.production.select(dict(batch="two", candidates=["c002"], decision="rejected", reason="Weak hook"))
        self.production.screen(dict(batch="two", candidates=["c002", "c003"]))
        for name, batch in (("work", "one"), ("other", "two")):
            self.production.select(dict(batch=batch, candidates=["c001"], decision="confirmed"))
            self.start(name, batch)
            self.finish_image({"id": name, "page": 2}, "yellow")
            staged = self.production.stage({"id": name, "page": 3})
            self.assertEqual([r["role"] for r in staged["references"]], ["product", "continuity", "continuity"])
            self.finish_image({"id": name, "page": 3}, "blue")

        cover = self.production.show({"id": "work"})["cover"]["sha256"]
        stale = self.review()
        self.review("other", passed=False)
        with self.assertRaisesRegex(ValueError, "未通过"):
            self.production.export({"id": "other"}, preview=True)
        preview = Path(self.production.export({"id": "work"}, preview=True)["directory"])
        self.assertEqual(engine.sha(preview / "01.jpg"), cover)
        publication = self.root / "publication.md"
        publication.write_text("## 购物车标题\nItem\n\n## 发布内容\nA look at the item\n")
        export = {"id": "work", "publication": str(publication)}
        with self.assertRaisesRegex(ValueError, "未通过"):
            self.production.export(export, preview=False)
        self.assertFalse((self.root / "deliveries").exists())
        self.production.accept({"works": [{**stale, "decision": "rework", "pages": [2], "reason": "Try closer crop"}]})
        self.finish_image({"id": "work", "page": 2}, "purple")
        self.assertTrue(self.production.show({"id": "work"})["pages"][1]["reviewNeeded"])
        with self.assertRaisesRegex(ValueError, "复核"):
            self.review()
        self.production.revise(dict(id="work", pages=[3], reason="Still matches"), "retain")
        fresh = self.review()
        with self.assertRaisesRegex(ValueError, "版本"):
            self.production.accept({"works": [stale]})
        self.production.revise(dict(id="other", pages=[2, 3], reason="Improve both"), "rework")
        self.finish_image({"id": "other", "page": 2}, "brown")
        self.finish_image({"id": "other", "page": 3}, "gray")
        other = self.review("other")
        self.production.accept({"works": [fresh, other]})
        self.production.accept({"works": [fresh, other]})  # Same batch can resume idempotently.
        old = Path(self.production.export(export, preview=False)["directory"])
        self.assertEqual(engine.sha(old / "01.jpg"), cover)
        before_rollback = engine.sha(old / "02.jpg")
        self.production.revise(dict(id="work", pages=[2], versions={"2": 1}, reason="Prefer first crop"), "rollback")
        self.production.revise(dict(id="work", pages=[2, 3], reason="Rechecked both pages"), "retain")
        self.production.accept({"works": [self.review()]})
        new = Path(self.production.export(export, preview=False)["directory"])
        self.assertNotEqual(old, new)
        self.assertNotEqual(engine.sha(new / "02.jpg"), before_rollback)
        self.assertEqual(engine.sha(old / "02.jpg"), before_rollback)
        self.assertEqual(engine.sha(new / "01.jpg"), cover)
        self.assertTrue(self.production.export(export, preview=False)["reused"])
        metrics = self.production.metrics({"study": "test-study"})
        self.assertEqual(metrics["coverApprovalRate"], 0.5)
        self.assertEqual(metrics["workApprovalRate"], 1)
        self.assertEqual(metrics["deliveredWorks"], 1)
        self.assertEqual(metrics["knownCredits"], "11.0")
        (new / "01.jpg").write_bytes(b"modified")
        with self.assertRaisesRegex(ValueError, "发生变化"):
            self.production.export(export, preview=False)


if __name__ == "__main__":
    unittest.main()
