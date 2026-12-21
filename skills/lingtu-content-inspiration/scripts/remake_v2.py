#!/usr/bin/env python3
"""Local production records for cover-first Lingtu photo remakes."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
from decimal import Decimal
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys
from types import SimpleNamespace
import uuid

import remake_batch
import remake_workflow as engine

require = engine.require
read = engine.read_json
write = engine.write_private
LIFECYCLE = ("draft", "testing", "enabled", "disabled")
SUITE_CHECKS = ("cover_promise", "product_consistent", "visual_consistent",
                "narrative_coherent", "facts_supported")
SEQUENCE_SOURCES = {"observed_page", "observed_post", "suggested"}


def now():
    return datetime.now(timezone.utc).isoformat()


def key(value):
    require(isinstance(value, str) and re.fullmatch(r"[\w-]{1,100}", value), "ID 须由文字、数字、下划线或连字符组成")
    return value


def required_text(data, fields):
    for field in fields:
        require(isinstance(data.get(field), str) and data[field].strip(), f"缺少 {field}")


def validate_publication(publication):
    require(re.findall(r"^## (.+)$", publication, re.M) == ["购物车标题", "发布内容"] and
            publication.partition("## 发布内容")[2].strip(), "发布计划须包含购物车标题和发布内容")


def put_new(path, data):
    require(not path.exists() and not path.is_symlink(), f"记录已存在：{path.name}")
    path.parent.mkdir(parents=True, exist_ok=True)
    write(path, data)


def image(source, assets, expected=None):
    source = Path(source).expanduser()
    fingerprint = engine.sha(source)
    require(expected in (None, fingerprint), "图片与已记录的指纹不同")
    suffix = source.suffix.lower()
    require(suffix in {".jpg", ".jpeg", ".png", ".webp"}, "图片需为 JPG、PNG 或 WebP")
    assets.mkdir(parents=True, exist_ok=True)
    target = assets / (fingerprint + suffix)
    if not target.exists():
        # Publish under the content hash only after the full copy has been verified.
        temporary = assets / f".copy-{uuid.uuid4().hex}"
        shutil.copyfile(source, temporary)
        require(engine.sha(temporary) == fingerprint, "复制时图片内容发生变化")
        temporary.replace(target)
    require(engine.sha(target) == fingerprint, "已归档图片被改动")
    return {"path": str(target), "sha256": fingerprint}


def checked(asset):
    path = Path(asset["path"])
    require(engine.sha(path) == asset["sha256"], "已归档图片被改动")
    return path


def source_photo(spec, product):
    evidence = product.get("evidence", [])
    claim = spec.get("evidenceClaim")
    matching = [asset for asset in evidence if not claim or asset["claim"] == claim]
    if path := spec.get("sourcePhoto"):
        eligible = matching if claim else evidence + product["images"]
        asset = next((asset for asset in eligible if asset["path"] == path), None)
        require(asset, "实拍页须使用已锁定的商品原图或相符的证明素材")
    elif claim or (spec.get("role") == "证明" and matching):
        require(len(matching) == 1, "请为证明页指定能够支持该卖点的唯一实拍")
        asset = matching[0]
    else:
        return None
    checked(asset)
    return asset


class Production:
    def __init__(self, root):
        self.root = Path(root).expanduser().resolve()
        skill = Path(__file__).resolve().parent.parent
        require(self.root != skill and skill not in self.root.parents, "生产资产须存放在 Skill 目录外")
        self.root.mkdir(parents=True, exist_ok=True, mode=0o700)

    def path(self, folder, *parts):
        return self.root.joinpath(folder, *(key(part) for part in parts), "record.json")

    def extract(self, data):
        path = self.path("patterns", data["id"], data["version"])
        source = data["source"]
        required_text(source, ("origin",))
        require(isinstance(source["images"], list) and 1 <= len(source["images"]) <= 20, "须提供 1–20 张来源图")
        if "spec" in data:
            spec = data["spec"]
            require(isinstance(spec, dict) and set(spec) == {"name", "pages", "direction"},
                    "简版范式正文须包含 name、pages、direction")
            required_text(spec, ("name", "direction"))
            roles = spec["pages"]
            require(isinstance(roles, list) and 1 <= len(roles) <= 20 and
                    all(isinstance(role, str) and 1 <= len(role.strip()) <= 40 for role in roles),
                    "简版范式须提供 1–20 个简短页面角色")
            sequence = data.get("pageSequenceSource")
            require(sequence in SEQUENCE_SOURCES, "请标明单图角色、原帖页序或建议页序")
            if sequence == "observed_page":
                require(len(roles) == len(source["images"]) == 1, "单张来源图只记录该页角色")
            if sequence == "observed_post":
                require(len(roles) == len(source["images"]), "原帖页序必须与来源图一一对应")
            data = {**data, "name": spec["name"].strip(), "spec": {**spec, "pages": [role.strip() for role in roles]}}
        else:
            required_text(data, ("name", "fit", "angle", "style", "coverPrompt"))
            for field in ("categories", "structure", "followupPrompts", "quality"):
                require(isinstance(data.get(field), list) and data[field] and all(isinstance(v, str) and v.strip() for v in data[field]), f"请填写 {field}")
        assets = [image(p, path.parent / "assets") for p in source["images"]]
        record = {**data, "schema": 2, "source": {**source, "images": assets}, "cover": assets[0],
                  "state": "draft", "lifecycle": [{"state": "draft", "at": now()}]}
        put_new(path, record)
        return {"pattern": str(path), "state": "draft"}

    def lifecycle(self, data):
        path = self.path("patterns", data["id"], data["version"])
        pattern = read(path)
        require(data["state"] in LIFECYCLE, "范式状态无效")
        if pattern["state"] != data["state"]:
            pattern["state"] = data["state"]
            pattern["lifecycle"].append({"state": data["state"], "at": now()})
            write(path, pattern)
        return {"state": pattern["state"]}

    def product(self, data):
        path = self.path("products", data["id"], data["version"])
        required_text(data, ("name",))
        require(all(isinstance(data.get(k), list) and data[k] and all(isinstance(v, str) and v.strip() for v in data[k]) for k in ("facts", "locks", "images")), "商品须提供事实、外观特征和原图")
        evidence = data.get("evidence", [])
        require(isinstance(evidence, list), "商品证明素材须为列表")
        for entry in evidence:
            required_text(entry, ("path", "claim", "source"))
            require(Path(entry["path"]).is_absolute(), "实拍证明素材须使用本地绝对路径")
        product = {**data, "schema": 2, "images": [image(p, path.parent / "assets") for p in data["images"]]}
        if evidence:
            product["evidence"] = [{**image(entry["path"], path.parent / "assets"),
                                    "claim": entry["claim"], "source": entry["source"]} for entry in evidence]
        put_new(path, product)
        return {"product": str(path), "images": product["images"], "evidence": product.get("evidence", [])}

    def covers(self, data):
        path = self.path("covers", data["batch"])
        require(not path.exists(), "批次已存在，请恢复原批次")
        product = read(self.path("products", data["product"], data["productVersion"]))
        patterns = data["patterns"]
        refs = [(p["id"], p["version"]) for p in patterns]
        require(refs and len(set(refs)) == len(refs), "请选择不重复的范式版本")
        counts = [p.get("count") for p in patterns]
        if all(n is None for n in counts):
            total = data.get("total")
            require(type(total) is int and total > 0, "请填写有效的首图总数")
            quotient, remainder = divmod(total, len(patterns))
            counts = [quotient + (i < remainder) for i in range(len(patterns))]
        else:
            require(all(type(n) is int and n >= 0 for n in counts) and sum(counts) > 0, "逐范式数量须完整填写")
            require(data.get("total", sum(counts)) == sum(counts), "总数与指定数量不符")
        require(type(data.get("test", False)) is bool, "test 须为布尔值")
        slots = {}
        for spec, count in zip(patterns, counts):
            pattern = read(self.path("patterns", spec["id"], spec["version"]))
            fields = ("spec", "pageSequenceSource") if "spec" in pattern else ("angle", "style", "coverPrompt", "followupPrompts", "quality")
            pattern = {k: pattern[k] for k in ("id", "version", "name", "state", "cover", *fields)}
            require(data.get("test") or pattern["state"] == "enabled", "正式首图生产须使用已启用范式")
            variants = spec.get("variants", [])
            require(len(variants) == count, f"请为 {spec['id']} 提供 {count} 个首图方案")
            ideas = [v["idea"].strip() for v in variants]
            require(all(ideas) and len(set(ideas)) == len(ideas), "同一范式下须记录有差异的首图创意")
            for variant in variants:
                required_text(variant, ("idea", "purpose", "prompt"))
                require(isinstance(variant.get("text"), str), "首图须明确文案，无字用空字符串")
                if "spec" in pattern:
                    require(type(variant.get("productVisible")) is bool, "请明确首图是否出商品")
                candidate = f"c{len(slots)+1:03d}"
                slots[candidate] = {"id": candidate, "pattern": pattern, "spec": variant,
                                    "selection": "unselected", "feedback": []}
        record = {"schema": 2, "id": data["batch"], "product": product, "test": data.get("test", False),
                  "study": key(data["study"]) if data.get("study") else None,
                  "targetLanguage": data.get("targetLanguage", "en"), "candidates": slots}
        put_new(path, record)
        return {"batch": str(path), "counts": counts, "candidates": list(slots)}

    def select(self, data):
        path = self.path("covers", data["batch"])
        batch = read(path)
        require(data["decision"] in {"confirmed", "rejected", "unselected"}, "首图选择状态无效")
        ids = data["candidates"]
        require(ids and len(set(ids)) == len(ids), "请选择不重复的首图")
        for id_ in ids:
            candidate = batch["candidates"][id_]
            require(candidate.get("result"), "首图尚未完成")
            checked(candidate["result"]["image"])
            require(candidate["selection"] != "confirmed" or data["decision"] == "confirmed", "已确认首图保持锁定")
            if candidate["selection"] != data["decision"]:
                candidate["selection"] = data["decision"]
                candidate["feedback"].append({"at": now(), "decision": data["decision"], "reason": data.get("reason")})
        write(path, batch)
        return {"decision": data["decision"], "candidates": ids}

    def start(self, data):
        path = self.path("works", data["id"])
        batch = read(self.path("covers", data["batch"]))
        candidate = batch["candidates"][data["candidate"]]
        require(candidate["selection"] == "confirmed", "请先人工确认首图")
        require(batch["test"] or read(self.path("patterns", candidate["pattern"]["id"],
                                                candidate["pattern"]["version"]))["state"] == "enabled",
                "正式新作品须使用已启用范式")
        checked(candidate["result"]["image"])
        pages = data["outline"]
        require(type(data["total"]) is int and 1 <= data["total"] <= 50 and len(pages) == data["total"], "大纲页数须与总页数一致，包含首图")
        roles = candidate["pattern"].get("spec", {}).get("pages")
        if roles is not None:
            require(len(roles) == len(pages), "简版范式页序须与本次大纲一致")
            for number, (page, role) in enumerate(zip(pages, roles), 1):
                require(page.get("role", role) == role, f"第 {number} 页与范式角色不一致")
            pages = [{**page, "role": role} for page, role in zip(pages, roles)]
        for number, spec in enumerate(pages, 1):
            require(spec["number"] == number, "大纲页数须连续")
            required_text(spec, ("purpose",))
            if number > 1:
                require(isinstance(spec.get("text"), str), "续写页须明确文案，无字用空字符串")
                if source_photo(spec, batch["product"]) is None:
                    required_text(spec, ("prompt",))
        required_text(data, ("name", "outputDir", "date"))
        date = datetime.strptime(data["date"], "%Y-%m-%d").date().isoformat()
        require(date == data["date"], "交付日期须为 YYYY-MM-DD")
        output = Path(data["outputDir"]).expanduser().resolve()
        against = [self.root / f for f in ("patterns", "products", "covers", "works", "previews", "jobs")]
        skill = Path(__file__).resolve().parent.parent
        require(all(output != p and p not in output.parents and output not in p.parents for p in [*against, skill]),
                "正式交付目录须与代码、预览及生产档案分开")
        policy = data.get("policy", "manual")
        require(policy in {"manual", "automatic"}, "验收策略无效")
        record = {"schema": 2, "id": data["id"], "name": data["name"], "product": batch["product"],
                  "pattern": candidate["pattern"], "batch": batch["id"], "candidate": candidate["id"],
                  "study": batch["study"], "test": batch["test"],
                  "targetLanguage": batch["targetLanguage"], "cover": candidate["result"], "outline": pages,
                  "pages": {str(n): {"versions": []} for n in range(2, len(pages) + 1)},
                  "policy": policy, "date": date, "outputDir": str(output), "reviews": [],
                  "events": [], "revision": 1, "exports": []}
        put_new(path, record)
        return {"work": str(path), "pages": len(pages), "next": "stage"}

    def slot(self, data):
        if data.get("batch"):
            path = self.path("covers", data["batch"])
            record = read(path)
            slot = record["candidates"][data["candidate"]]
            return path, record, slot, slot["spec"], slot["pattern"], None
        path = self.path("works", data["id"])
        record = read(path)
        checked(record["cover"]["image"])
        n = data["page"]
        require(type(n) is int and str(n) in record["pages"], "只能处理第 2 页及之后的页面")
        slot = record["pages"][str(n)]
        return path, record, slot, slot.get("edit", record["outline"][n - 1]), record["pattern"], n

    def stage(self, data):
        path, record, slot, spec, pattern, number = self.slot(data)
        if slot.get("pending"):
            pending = slot["pending"]
            job = engine.execute(SimpleNamespace(command="show", job=pending["job"]))
            page = job["pages"][0]
            staged = engine.current(page)["spec"] if page["attempts"] else job["plan"]["pages"][0]
            return {"job": pending["job"], "references": staged.get("references", []), "reused": True,
                    "mode": "source-photo" if pending.get("sourcePhoto") else "generate"}
        if number is None:
            require(not slot.get("result"), "候选已完成，追加候选请另建批次")
        else:
            require(not slot.get("active") or slot.get("rework"), "已完成页面须先明确指定返工")
        product = record["product"]
        photo = source_photo(spec, product) if number is not None else None
        visible = spec.get("productVisible", True)
        require(type(visible) is bool, "商品出镜须为布尔值")
        page = {"number": 1, "displayNumber": number or 1, "purpose": spec["purpose"],
                "text": spec["text"], "noOverlay": not spec["text"].strip(), "productVisible": visible}
        refs = []
        if photo is not None:
            page["sourcePhoto"] = photo["path"]
        else:
            if visible:
                originals = {str(checked(a)) for a in product["images"]}
                selected = spec.get("productImages", [product["images"][0]["path"]])
                require(isinstance(selected, list) and all(p in originals for p in selected), "商品参考须来自锁定的商品原图")
                refs = [{"role": "product", "path": p} for p in dict.fromkeys(selected)]
            else:
                require(not spec.get("productImages"), "无商品页不能附商品参考图")
            if number is None and spec.get("usePatternCover"):
                refs.append({"role": "layout", "path": str(checked(pattern["cover"]))})
            if number is not None:
                refs.append({"role": "continuity", "path": str(checked(record["cover"]["image"]))})
                for previous in spec.get("previous", []):
                    require(type(previous) is int and 2 <= previous < number, "前序参考只能使用已完成的前序页")
                    earlier = record["pages"][str(previous)]
                    require(not earlier.get("reviewNeeded") and not earlier.get("rework"), "前序页有待复核或返工")
                    refs.append({"role": "continuity", "path": str(checked(active(earlier)["image"]))})
            if "spec" in pattern:
                role = spec.get("role") or pattern["spec"]["pages"][0]
                prompt = [f"范式方向：{pattern['spec']['direction']}", f"本页角色：{role}"]
            else:
                prompt = [f"范式营销切入点：{pattern['angle']}", f"视觉风格：{pattern['style']}",
                          "质检约束：" + "；".join(pattern["quality"]),
                          pattern["coverPrompt"] if number is None else "续写提示：" + "；".join(pattern["followupPrompts"])]
            if visible:
                prompt.append("商品真实信息：" + "；".join(product["facts"]))
            if number is None:
                prompt.append("本候选创意：" + spec["idea"])
            else:
                prompt.append("全套大纲：" + "；".join(f"第{p['number']}页 {p['purpose']}" for p in record["outline"]))
                prompt.append(f"本页是成品第 {number} 页。延续确认首图的摄影与视觉特征。")
                if spec.get("role") == "证明":
                    prompt.append("据已有资料说明已核实的信息，不能生成或冒充实拍、对比结果或效果证明。")
            page.update(prompt="\n".join([*prompt, spec["prompt"]]), references=refs)
        plan = {"productionV2": True, "targetLanguage": record["targetLanguage"], "productLocks": product["locks"], "pages": [page]}
        job = self.root / "jobs" / ("works" if number is not None else "covers") / record["id"] / (
            f"p{number:02d}-v{len(slot['versions'])+1:02d}" if number is not None else slot["id"])
        job.mkdir(parents=True, exist_ok=True, mode=0o700)
        plan_path = job / "plan.json"
        if plan_path.exists():
            require(read(plan_path) == plan, "本地任务已存在且当前策划不同")
        else:
            write(plan_path, plan)
        if not (job / "job.json").exists():
            engine.initialize(SimpleNamespace(job=job, plan_file=plan_path, output_dir=self.root / "unused-engine-exports"))
        engine.execute(SimpleNamespace(command="approve-plan", job=job))
        slot["pending"] = {"job": str(job), "createdAt": now()}
        if photo is not None:
            engine.execute(SimpleNamespace(command="attempt", job=job, page=1, reason=None, revision_file=None))
            slot["pending"]["sourcePhoto"] = photo
        write(path, record)
        return {"job": str(job), "references": refs, "mode": "source-photo" if photo else "generate"}

    def collect(self, data):
        path, record, slot, _, pattern, number = self.slot(data)
        if not slot.get("pending"):
            result = slot.get("result") if number is None else active(slot)
            require(result, "请先建档和完成出图")
            return {"image": result["image"], "reused": True}
        pending = slot["pending"]
        job = engine.execute(SimpleNamespace(command="show", job=pending["job"]))
        attempt = engine.current(job["pages"][0])
        review = attempt.get("review", {})
        require(review.get("decision") == "pass", "图片须先通过逐页 AI 质检")
        file = attempt["file"]
        saved = engine.verified_composition(file)
        require(review.get("imageSha256") == file["savedSha256"], "质检与成图指纹不匹配")
        task = attempt.get("task", {})
        photo = pending.get("sourcePhoto")
        request = read(attempt["requestFile"]) if photo is None else None
        if photo is not None:
            require(file["sha256"] == photo["sha256"] and Path(file["path"]) == checked(photo),
                    "实拍底图与锁定的证明素材不一致")
        started = attempt.get("submissionStartedAt")
        elapsed = (datetime.now(timezone.utc) - datetime.fromisoformat(started)).total_seconds() if started else None
        result = {"image": image(saved, path.parent / "assets", file["savedSha256"]), "review": review,
                  "product": record["product"]["id"], "pattern": pattern["id"], "patternVersion": pattern["version"],
                  "job": pending["job"], "attemptId": attempt["id"], "chargedCredits": task.get("chargedCredits"),
                  "elapsedToCollectionSeconds": elapsed, "at": now()}
        if request is not None:
            result.update(prompt=request["prompt"], parameters={k: request[k] for k in ("model", "size", "quality", "resolution", "n")})
        else:
            result.update(sourcePhoto=photo, chargedCredits="0")
        slot.pop("pending")
        if number is None:
            slot["result"] = result
        else:
            slot["versions"].append(result)
            slot["active"] = len(slot["versions"])
            slot.pop("rework", None)
            slot.pop("edit", None)
            slot.pop("reviewNeeded", None)
            record["revision"] += 1
            for n, downstream in record["pages"].items():
                if int(n) > number and downstream.get("active"):
                    downstream["reviewNeeded"] = True
        write(path, record)
        return {"image": result["image"], "page": number or 1, "next": "suite-review" if number else "human-selection"}

    def revise(self, data, action):
        path = self.path("works", data["id"])
        work = read(path)
        require(status(work) != "cover-rejected", "首图已驳回，请新建作品")
        checked(work["cover"]["image"])
        required_text(data, ("reason",))
        numbers = data["pages"]
        require(numbers and len(set(numbers)) == len(numbers) and all(type(n) is int and str(n) in work["pages"] for n in numbers),
                "请指定不重复的续写页码，首图不可变更")
        for number in sorted(numbers):
            slot = work["pages"][str(number)]
            require(not slot.get("pending"), "请先恢复当前出图任务")
            require(slot.get("active"), "指定页尚无可用版本")
            if action == "rework":
                slot["rework"] = data["reason"]
                edits = data.get("edits", {})
                if str(number) in edits:
                    edit = {**work["outline"][number - 1], **edits[str(number)], "number": number}
                    require(isinstance(edit.get("text"), str), "续写页须明确文案，无字用空字符串")
                    if source_photo(edit, work["product"]) is None:
                        required_text(edit, ("prompt",))
                    original = work["outline"][number - 1]
                    require(edit["purpose"] == original["purpose"] and edit.get("role") == original.get("role"),
                            "单页返工沿用已锁定的大纲职责")
                    slot["edit"] = edit
            elif action == "rollback":
                version = data["versions"][str(number)]
                require(type(version) is int and 1 <= version <= len(slot["versions"]), "回退版本不存在")
                checked(slot["versions"][version - 1]["image"])
                slot.update(active=version, reviewNeeded=True)
                slot.pop("rework", None)
                slot.pop("edit", None)
            else:
                require(slot.get("reviewNeeded") and not slot.get("rework"), "该页不处于可保留的待复核状态")
                slot.pop("reviewNeeded")
            if action != "retain":
                for later, other in work["pages"].items():
                    if int(later) > number and other.get("active"):
                        other["reviewNeeded"] = True
        work["revision"] += 1
        work["events"].append({"action": action, "pages": numbers, "versions": data.get("versions"),
                               "reason": data["reason"], "at": now()})
        write(path, work)
        return {"revision": work["revision"]}

    def prepare(self, data):
        _, _, slot, _, _, _ = self.slot(data)
        require(slot.get("pending"), "请先执行 stage")
        require(not slot["pending"].get("sourcePhoto"), "实拍页直接执行 compose，无需 prepare")
        directory = Path(slot["pending"]["job"])
        args = dict(job=directory, page=1)
        job = engine.execute(SimpleNamespace(command="show", **args))
        plan = job["plan"]["pages"][0]
        if job["pages"][0]["attempts"]:
            attempt = engine.current(job["pages"][0])
            if attempt.get("ref"):
                return {"job": str(directory), "reuse": True, "next": "submit-or-get"}
            plan = attempt["spec"]
        bindings = data["bindings"]
        require(set(bindings) == {r["path"] for r in plan["references"]}, "请为每张已锁定的参考图提供 URL")
        cli = Path(data["cli"]).expanduser()
        require(cli.is_absolute() and cli.is_file(), "请使用检查得到的 CLI 绝对路径")
        required_text(data, ("model", "size", "quality", "maxCredits"))
        resolution = data.get("resolution", "1K")
        engine.credits(data["maxCredits"])
        with engine.journal(directory) as (_, job):
            for path, binding in bindings.items():
                fingerprint = engine.sha(Path(path))
                require(Path(path).stem == fingerprint, "已锁定的参考图片被改动")
                expires = binding.get("expiresAt")
                if expires:
                    require(datetime.fromisoformat(expires.replace("Z", "+00:00")) > datetime.now(timezone.utc),
                            "参考链接已过期")
                job["assets"][path] = {"url": engine.public_url(binding["url"]), "sha256": fingerprint,
                                       "mediaId": binding.get("mediaId"), "expiresAt": expires}
        engine.execute(SimpleNamespace(command="attempt", reason=None, revision_file=None, **args))
        request = engine.execute(SimpleNamespace(command="request", model=data["model"], size=data["size"],
                                                 quality=data["quality"], resolution=resolution, **args))
        flags = ["--organization", data["organization"]] if data.get("organization") else []
        response = directory / ("prepare-" + request["requestId"] + ".json")
        if not response.exists():
            try:
                outcome = subprocess.run([str(cli), "--env", data.get("env", "production"), *flags,
                                          "inspiration", "images", "prepare", "--request-file", request["requestFile"],
                                          "--request-id", request["requestId"], "--max-credits", data["maxCredits"],
                                          "--resolution", resolution, "--json"],
                                         capture_output=True, check=True, timeout=60)
                write(response, json.loads(outcome.stdout))
            except (subprocess.SubprocessError, json.JSONDecodeError) as error:
                raise ValueError("CLI 本地准备未完成，请核对同一请求和 CLI 配置") from error
        engine.execute(SimpleNamespace(command="prepare", response_file=response, **args))
        return {"job": str(directory), "next": "submit"}

    def render(self, data):
        operation = data["operation"]
        require(operation in {"submit", "get", "continue", "recover"}, "请选择提交或恢复方式")
        concurrency = data.get("parallel", 4)
        require(type(concurrency) is int and 1 <= concurrency <= 8, "并行任务数须在 1–8 之间")
        cli = Path(data["cli"]).expanduser()
        require(cli.is_absolute() and cli.is_file(), "请使用检查得到的 CLI 绝对路径")
        with engine.workflow_lock(self.root):
            items = []
            for locator in data["items"]:
                _, _, slot, _, _, _ = self.slot(locator)
                require(slot.get("pending"), "请先建档和 prepare，再批量生成")
                directory = slot["pending"]["job"]
                job = engine.execute(SimpleNamespace(command="show", job=directory))
                attempt = engine.current(job["pages"][0])
                require(attempt.get("ref") and attempt.get("requestFile"), "所选页面尚未完成 prepare")
                if operation == "submit" and attempt["phase"] == "prepared":
                    for asset in job["assets"].values():
                        expiry = asset.get("expiresAt")
                        if expiry:
                            require(datetime.fromisoformat(expiry.replace("Z", "+00:00")) > datetime.now(timezone.utc),
                                    "未提交页的参考链接已过期，请先刷新")
                request = read(attempt["requestFile"])
                items.append((locator, directory, request["resolution"]))
            require(items and len({directory for _, directory, _ in items}) == len(items),
                    "批量生成须选择不重复的独立任务")

        cooldown = remake_batch.server_batch.Cooldown()

        def run(item):
            locator, directory, resolution = item
            args = SimpleNamespace(command=operation, job=directory, cli=str(cli), env=data.get("env", "production"),
                                   concurrency=1, pages=[1], cooldown=cooldown, individual=False, resolution=resolution)
            try:
                result = remake_batch.run_batch(args)
                page = result["pages"][0]
                return {"item": locator, "state": page.get("state"), "originalPath": page.get("originalPath"),
                        "error": next((r["error"] for r in result["batches"] if r.get("error")), None),
                        "needsAttention": any(r.get("needsAttention") for r in result["pages"] + result["batches"])}
            except (OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError):
                return {"item": locator, "state": "needs-review", "needsAttention": True}

        with ThreadPoolExecutor(max_workers=concurrency) as pool:
            return {"items": list(pool.map(run, items))}

    def screen(self, data):
        path = self.path("covers", data["batch"])
        batch = read(path)
        ids = data.get("candidates") or list(batch["candidates"])
        require(len(set(ids)) == len(ids), "候选不可重复")
        for id_ in ids:
            candidate = batch["candidates"][id_]
            require(candidate.get("result"), "本次筛选包含尚未完成的首图")
            candidate.setdefault("screenedAt", now())
        write(path, batch)
        return {"screened": len(ids)}

    def suite_review(self, data):
        path = self.path("works", data["id"])
        work = read(path)
        snapshot = images(work)
        matched_review(work, data)
        required_text(data, ("notes",))
        checks = data["checks"]
        require(all(type(checks.get(k)) is bool for k in SUITE_CHECKS), "请提交完整的整套质检")
        require(data["decision"] == ("pass" if all(checks[k] for k in SUITE_CHECKS) else "rework"),
                "质检决定与检查项不一致")
        require(not any(r["stage"] == "ai" and r["revision"] == work["revision"] for r in work["reviews"]),
                "当前版本已有整套质检记录，返工后提交新版质检")
        work["reviews"].append({"stage": "ai", "at": now(), "revision": work["revision"],
                                "images": snapshot, "decision": data["decision"], "checks": checks,
                                "notes": data["notes"]})
        write(path, work)
        return {"status": status(work)}

    def accept(self, data):
        changes = []
        ids = set()
        for item in data["works"]:
            path = self.path("works", item["id"])
            require(path not in ids, "批次中存在重复作品")
            ids.add(path)
            work = read(path)
            decision = item.get("decision", "pass")
            require(decision in {"pass", "rework"}, "人工验收决定无效")
            prior = next((r for r in reversed(work["reviews"]) if r["stage"] == "human"), {})
            comparable = {"revision": item["revision"], "images": item["images"], "decision": decision,
                          "reason": item.get("reason"), "pages": item.get("pages")}
            if prior and work["revision"] == item["revision"] and all(prior[k] == v for k, v in comparable.items()):
                require(images(work, require_complete=False) == item["images"], "本地成图已变更")
                continue
            require(work["policy"] == "manual" and status(work) == "awaiting-human", "当前作品不处于待人工验收")
            matched_review(work, item)
            if decision == "rework":
                required_text(item, ("reason",))
                pages = item.get("pages")
                require(pages and len(set(pages)) == len(pages) and all(type(n) is int and
                        (n == 1 or str(n) in work["pages"]) for n in pages), "请填写有效的返工页码")
                if 1 not in pages:
                    for n in pages:
                        work["pages"][str(n)]["rework"] = item["reason"]
                        for later, downstream in work["pages"].items():
                            if int(later) > n and downstream.get("active"):
                                downstream["reviewNeeded"] = True
            work["reviews"].append({"stage": "human", "at": now(), "revision": work["revision"],
                                    "images": item["images"], "decision": decision,
                                    "reason": item.get("reason"), "pages": item.get("pages")})
            changes.append((path, work))
        for path, work in changes:
            write(path, work)
        return {"saved": [w["id"] for _, w in changes]}

    def export(self, data, preview):
        path = self.path("works", data["id"])
        work = read(path)
        snapshot = images(work)
        state = status(work)
        require(state in ({"awaiting-human", "ready"} if preview else {"ready"}),
                "当前版本未通过相应验收，无法导出")
        name = re.sub(r"[^\w-]+", "-", work["name"]).strip("-")[:60]
        require(name, "系列名称无效")
        publication = None
        if not preview:
            publication = Path(data["publication"]).read_text(encoding="utf-8")
            validate_publication(publication)
        output = self.root / "previews" / work["id"] if preview else Path(work["outputDir"])
        if work["test"] and not preview:
            require(self.root / "test-deliveries" in output.parents, "测试作品须交付到 test-deliveries 内的独立目录")
        output.mkdir(parents=True, exist_ok=True)
        with engine.workflow_lock(output):
            kind = "preview" if preview else "delivery"
            prior = next((e for e in work["exports"] if e["revision"] == work["revision"] and e["kind"] == kind), None)
            if prior and prior.get("completedAt"):
                target = Path(prior["directory"])
                require(all(engine.sha(target / f"{i:02d}.jpg") == fingerprint
                            for i, fingerprint in enumerate(snapshot, 1)) and
                        (preview or (target / "发布计划.md").read_text(encoding="utf-8") == prior["publication"]),
                        "已导出的文件发生变化，请核对原件")
                require(prior.get("publication") == publication, "同版作品已有发布计划")
                return {"directory": str(target), "revision": work["revision"], "reused": True}
            if prior is None:
                reserved = {e["directory"] for p in (self.root / "works").glob("*/record.json")
                            for e in read(p)["exports"]}
                for serial in range(1, 10000):
                    target = output / f"{work['date']}-{name}-{serial:02d}"
                    if not target.exists() and str(target) not in reserved:
                        break
                else:
                    raise ValueError("没有可用的系列目录")
                prior = {"kind": kind, "directory": str(target), "revision": work["revision"],
                         "publication": publication, "images": snapshot}
                work["exports"].append(prior)
                write(path, work)
            else:
                target = Path(prior["directory"])
                require(prior["publication"] == publication and prior["images"] == snapshot, "恢复导出须沿用原版本和发布计划")
            # Stage alongside the destination so successful publication is a single rename.
            stage = output / f".v2-{work['id']}-{kind}-{work['revision']}-{uuid.uuid4().hex}"
            stage.mkdir()
            sources = [work["cover"]["image"], *(active(s)["image"] for s in work["pages"].values())]
            for i, source in enumerate(sources, 1):
                destination = stage / f"{i:02d}.jpg"
                shutil.copyfile(checked(source), destination)
                require(engine.sha(destination) == snapshot[i - 1], "导出图片校验失败")
            if publication is not None:
                (stage / "发布计划.md").write_text(publication, encoding="utf-8")
            if target.exists():
                require(sorted(p.name for p in target.iterdir()) == sorted(p.name for p in stage.iterdir()) and
                        all(p.read_bytes() == (target / p.name).read_bytes() for p in stage.iterdir()),
                        "目标目录已有不同成品")
            else:
                stage.rename(target)
            prior["completedAt"] = now()
            write(path, work)
        return {"directory": str(target), "revision": work["revision"]}

    def metrics(self, data):
        study = key(data["study"])
        batches = [read(p) for p in (self.root / "covers").glob("*/record.json")]
        works = [read(p) for p in (self.root / "works").glob("*/record.json")]
        batches = [b for b in batches if b["study"] == study]
        works = [w for w in works if w["study"] == study]
        candidates = [c for b in batches for c in b["candidates"].values()]
        finished = [c for c in candidates if c.get("result")]
        screened = sum(bool(c["selection"] != "unselected" or c.get("screenedAt")) for c in finished)
        confirmed = sum(c["selection"] == "confirmed" for c in finished)
        rejected = sum(c["selection"] == "rejected" for c in finished)
        complete = [w for w in works if all(s.get("active") for s in w["pages"].values())]
        accepted = sum(status(w) == "ready" for w in complete)
        delivered = sum(any(e["kind"] == "delivery" and e.get("completedAt") for e in w["exports"]) for w in works)
        job_dirs = [self.root / "jobs" / area / record["id"]
                    for area, records in (("covers", batches), ("works", works)) for record in records]
        attempts = [a for directory in job_dirs for file in directory.glob("*/job.json")
                    for page in read(file)["pages"] for a in page["attempts"] if a.get("submissionStartedAt")]
        charges = [a.get("task", {}).get("chargedCredits") for a in attempts]
        total = sum((Decimal(c) for c in charges if c is not None), Decimal(0))
        unknown = sum(c is None and a.get("task", {}).get("billingState") != "cancelled"
                      for c, a in zip(charges, attempts))
        ratio = lambda n, d: round(n / d, 4) if d else None
        return {"study": study, "plannedCovers": len(candidates), "finishedCovers": len(finished),
                "products": len({b["product"]["id"] for b in batches}),
                "patterns": len({c["pattern"]["id"] for c in candidates}),
                "screenedCovers": screened, "confirmedCovers": confirmed, "rejectedCovers": rejected,
                "unselectedCovers": screened - confirmed - rejected, "awaitingScreening": len(finished) - screened,
                "coverApprovalRate": ratio(confirmed, screened), "completeWorks": len(complete),
                "acceptedWorks": accepted, "awaitingHumanWorks": sum(status(w) == "awaiting-human" for w in complete),
                "workApprovalRate": ratio(accepted, len(complete)), "deliveredWorks": delivered,
                "knownCredits": str(total), "unknownCostAttempts": unknown,
                "knownCreditsPerDeliveredWork": str(round(total / delivered, 2)) if delivered else None,
                "imageGenerationAttempts": len(attempts),
                "humanInterventions": sum(len(c["feedback"]) + int("screenedAt" in c and not c["feedback"]) for c in finished)
                    + sum(sum(e["stage"] == "human" for e in w["reviews"]) +
                          sum(len(e["pages"]) for e in w["events"]) for w in works)}

    def show(self, data):
        if data.get("batch"):
            batch = read(self.path("covers", data["batch"]))
            return {"batch": batch["id"], "candidates": [
                {"id": c["id"], "selection": c["selection"], "job": (c.get("pending") or {}).get("job"),
                 "image": (c.get("result") or {}).get("image"), "screened": bool(c.get("screenedAt") or c["feedback"])}
                for c in batch["candidates"].values()]}
        work = read(self.path("works", data["id"]))
        return {"id": work["id"], "status": status(work), "revision": work["revision"],
                "images": images(work, require_complete=False), "cover": work["cover"]["image"],
                "pages": [{"number": int(n), "image": active(p)["image"] if p.get("active") else None,
                           "version": p.get("active"), "versions": len(p["versions"]),
                           "rework": p.get("rework"), "reviewNeeded": bool(p.get("reviewNeeded")),
                           "job": (p.get("pending") or {}).get("job")} for n, p in work["pages"].items()]}


def active(slot):
    require(slot.get("active"), "续写页未完成")
    return slot["versions"][slot["active"] - 1]


def images(work, require_complete=True):
    assets = [work["cover"]["image"]]
    for slot in work["pages"].values():
        if require_complete:
            require(not slot.get("rework") and not slot.get("reviewNeeded") and not slot.get("pending"), "有页面待返工、生成或复核")
        assets.append(active(slot)["image"] if slot.get("active") else None)
    if require_complete:
        require(all(assets), "还有续写页未完成")
    for asset in assets:
        if asset:
            checked(asset)
    return [a["sha256"] if a else None for a in assets]


def matched_review(work, data):
    require(data["revision"] == work["revision"] and data["images"] == images(work), "验收必须对应当前整套的版本与图片指纹")


def status(work):
    reviews = [r for r in work["reviews"] if r["revision"] == work["revision"]]
    human = next((r for r in reversed(reviews) if r["stage"] == "human"), {})
    if human.get("decision") == "rework" and 1 in (human.get("pages") or []):
        return "cover-rejected"
    if any(not p.get("active") or p.get("pending") or p.get("rework") or p.get("reviewNeeded") for p in work["pages"].values()):
        return "in-production"
    ai = next((r for r in reversed(reviews) if r["stage"] == "ai"), {})
    if not ai:
        return "awaiting-ai"
    if ai["decision"] != "pass":
        return "ai-rework"
    return "ready" if work["policy"] == "automatic" or human.get("decision") == "pass" else "awaiting-human"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("extract", "lifecycle", "product", "covers", "select", "screen", "start",
                                           "stage", "prepare", "render", "collect", "rework", "rollback", "retain",
                                           "suite-review", "accept", "preview", "deliver", "metrics", "show"))
    parser.add_argument("--root", required=True)
    parser.add_argument("--input", required=True)
    args = parser.parse_args()
    try:
        production = Production(args.root)
        data = read(args.input)
        command = args.command
        if command == "render":
            result = production.render(data)
        else:
            with engine.workflow_lock(production.root):
                if command in {"rework", "rollback", "retain"}:
                    result = production.revise(data, command)
                elif command in {"preview", "deliver"}:
                    result = production.export(data, preview=command == "preview")
                else:
                    result = getattr(production, command.replace("-", "_"))(data)
        print(json.dumps({"ok": True, "data": result}, ensure_ascii=False))
        if command == "render" and any(item["needsAttention"] for item in result["items"]):
            return 2
    except (KeyError, ValueError, OSError, TypeError, ArithmeticError) as error:
        print(json.dumps({"ok": False, "error": str(error)}, ensure_ascii=False), file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
