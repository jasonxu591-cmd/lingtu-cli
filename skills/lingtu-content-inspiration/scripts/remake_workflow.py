#!/usr/bin/env python3
"""Offline, durable page journals. Never calls business APIs or reads API keys."""
import argparse
from contextlib import contextmanager
from datetime import datetime, timezone, date
from decimal import Decimal, InvalidOperation
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
from urllib.parse import urlsplit
import uuid
import base64

CHECKS = ("text_correct", "product_consistent", "language_correct", "mobile_readable", "narrative_fulfilled", "reference_identity_removed", "facts_supported")
LOCAL_TEXT = "local"
ROLES = {"layout": "只参考页面作用、构图、色彩和文字层级，不复制人物、品牌、原文案、水印或独特插画", "product": "本次用户素材，保持商品 SKU、颜色、包装、配件及有依据的人物身份", "continuity": "本组已验收页，只用于连续性，不能取代用户原始商品素材"}
STATES = {"quoted", "submitting", "queued", "submitted", "processing", "finalizing", "completed", "failed", "pending", "outcome_unknown"}

def require(value, message):
    if not value:
        raise ValueError(message)


def read_json(path):
    path = Path(path)
    require(path.is_file() and not path.is_symlink() and path.stat().st_size <= 2 * 1024 * 1024, "JSON 文件不存在、为链接或超过 2 MB")
    return json.loads(path.read_text(encoding="utf-8"))


def write_private(path, data):
    raw = (json.dumps(data, ensure_ascii=False, indent=2) + "\n").encode()
    descriptor, temporary = tempfile.mkstemp(prefix=".record-", dir=path.parent)
    # Interrupted writes are retained for diagnosis; successful writes rename atomically.
    with os.fdopen(descriptor, "wb") as stream:
        stream.write(raw)
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, path)


def sha(path):
    require(path.is_file() and not path.is_symlink() and path.stat().st_size <= 40 * 1024 * 1024, "图片不存在、为链接或超过 40 MB")
    return hashlib.sha256(path.read_bytes()).hexdigest()


def credits(value):
    require(isinstance(value, str) and re.fullmatch(r"(0|[1-9]\d{0,14})(\.\d)?", value), "算力必须是最多一位小数的十进制字符串")
    return int(Decimal(value) * 10)


def public_url(value):
    require(isinstance(value, str), "图片地址无效")
    parsed = urlsplit(value)
    host = parsed.hostname or ""
    require(parsed.scheme == "https" and "." in host and not parsed.username and not parsed.password and not parsed.port and not parsed.fragment and not re.fullmatch(r"[\d.]+", host) and not host.endswith((".local", ".internal", ".localhost")), "图片必须是公开 HTTPS 地址")
    return value


def cli_response(path):
    response = read_json(path)
    if response.get("ok") is True:
        return response["data"]
    error = response.get("error", {})
    if error.get("type") == "task_failed":
        task = error.get("task", {})
        return {"ref": task.get("ref"), "task": task.get("detail")}
    raise ValueError("CLI 未返回可确认的业务结果；保留原引用查询，不能新建任务重试")


def validate_ref(ref, task_id):
    require(isinstance(ref, str) and ref.startswith("lt1_"), "缺少 CLI 任务引用")
    raw = ref[4:]
    value = json.loads(base64.urlsafe_b64decode(raw + "=" * (-len(raw) % 4)))
    require(value.get("id") == task_id and value.get("system") == "create" and value.get("capability") == "inspiration" and value.get("environment") and value.get("origin"), "任务引用与本页不匹配")
    return ref


@contextmanager
def workflow_lock(root):
    require(not (root / ".lock").exists(), "检测到旧版锁目录；先停止旧脚本，再将 .lock 重命名归档。不要删除锁或重新提交付费任务")
    flags = os.O_RDWR | os.O_CREAT | getattr(os, "O_NOFOLLOW", 0)
    descriptor = os.open(root / ".workflow.lock", flags, 0o600)
    with os.fdopen(descriptor, "r+b") as stream:
        if os.name == "nt":
            import msvcrt
            if os.fstat(stream.fileno()).st_size == 0:
                stream.write(b"0"); stream.flush()
            stream.seek(0)
            try:
                msvcrt.locking(stream.fileno(), msvcrt.LK_NBLCK, 1)
            except OSError:
                raise ValueError("工作档案正在使用，请等待原进程结束；不要删除锁文件")
        else:
            import fcntl
            try:
                fcntl.flock(stream.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
            except OSError:
                raise ValueError("工作档案正在使用，请等待原进程结束；不要删除锁文件")
        yield  # Closing the descriptor releases the lock, including on process exit.


@contextmanager
def journal(directory):
    root = Path(directory).expanduser().resolve()
    require(root.is_dir() and not (root / "job.json").is_symlink(), "工作档案不存在")
    with workflow_lock(root):
        data = read_json(root / "job.json")
        require(data.get("version") == 1, "工作档案版本不支持")
        before = json.dumps(data, sort_keys=True)
        yield root, data
        if json.dumps(data, sort_keys=True) != before:
            write_private(root / "job.json", data)


def page_of(job, number):
    require(1 <= number <= len(job["pages"]), "页码超出范围")
    return job["pages"][number - 1]


def current(page):
    require(page["attempts"], "请先创建本页 attempt")
    return page["attempts"][-1]


def page_ready_for_submission(page):
    if not page["attempts"]:
        return False
    attempt = current(page)
    return attempt["phase"] == "local_photo" or bool(attempt.get("maxCredits"))


def obligation(attempt):
    if attempt.get("abandoned"):
        return 0
    task = attempt.get("task", {})
    if task.get("billingState") == "captured":
        return credits(task["chargedCredits"])
    if task.get("billingState") == "cancelled":
        return 0
    return credits(attempt["maxCredits"]) if attempt.get("maxCredits") else (credits(attempt["quote"]["priceCredits"]) if attempt.get("quote") else 0)


def allocated(job):
    return sum(credits(c["chargedCredits"]) for c in job["plan"].get("priorCharges", [])) + sum(obligation(a) for page in job["pages"] for a in page["attempts"])


def enforce_limit(job):
    # A user-stated ceiling remains binding; no ceiling is invented for ordinary creation.
    auth = job.get("authorization")
    if auth and auth.get("maxCredits"):
        require(allocated(job) <= credits(auth["maxCredits"]), "整套任务与返工总占用超过用户预算")


def rework_limit(job):
    return (job.get("authorization") or {}).get("maxReworks", 2)


def validate_page(page, index):
    require(page.get("number") == index and isinstance(page.get("purpose"), str) and page["purpose"].strip(),
            "每页须按序包含目的")
    text = page.get("text")
    no_overlay = page.get("noOverlay", False)
    require(type(no_overlay) is bool and isinstance(text, str) and bool(text.strip()) != no_overlay,
            "每页须填写精确文案，无字页须明确标记")
    if "sourcePhoto" in page:
        source = page["sourcePhoto"]
        require(isinstance(source, str) and Path(source).is_absolute(), "实拍原图须使用本地绝对路径")
        return
    require(isinstance(page.get("prompt"), str) and page["prompt"].strip(), "生成页须包含画面提示词")
    visible = page.get("productVisible", True)
    require(isinstance(page.get("references"), list) and len(page["references"]) <= 16, "每页至多指定 16 张有关参考")
    for ref in page["references"]:
        require(ref.get("role") in ROLES and bool(ref.get("path")) != bool(ref.get("url")), "每张参考须明确角色及唯一的 path/url")
        if ref.get("url"):
            public_url(ref["url"])
        else:
            require(Path(ref["path"]).is_absolute(), "素材路径必须为绝对路径")
    if visible:
        require(any(r["role"] == "product" for r in page["references"]), "商品露出页须有用户商品参考，不能只用原帖商品")


def initialize(args):
    plan = read_json(args.plan_file)
    require(isinstance(plan.get("pages"), list) and 1 <= len(plan["pages"]) <= 50, "方案须包含 1–50 页")
    require(isinstance(plan.get("targetLanguage"), str) and plan["targetLanguage"].strip() and isinstance(plan.get("productLocks"), list) and all(isinstance(v, str) and v.strip() for v in plan["productLocks"]) and plan["productLocks"], "请记录目标语言和商品不可变特征")
    require(isinstance(plan.get("priorCharges", []), list), "先前费用记录须为列表")
    for charge in plan.get("priorCharges", []):
        require(charge.get("reason") and credits(charge.get("chargedCredits")) >= 0, "先前费用须有实际金额与原因")
    for index, page in enumerate(plan["pages"], 1):
        validate_page(page, index)
    root = Path(args.job).expanduser().resolve()
    output = Path(args.output_dir).expanduser().resolve()
    skill = Path(__file__).resolve().parent.parent
    require(root != skill and skill not in root.parents, "任务不能写入 Skill 安装目录")
    require(root != output and root not in output.parents and output not in root.parents, "内部档案与成品目录须分开")
    root.mkdir(mode=0o700, parents=True, exist_ok=True)
    with workflow_lock(root):
        require(not (root / "job.json").exists(), "已有工作档案，不能覆盖；请 show 恢复或创建新版本")
        plan_path = root / "plan.json"
        if plan_path.exists():
            require(read_json(plan_path) == plan, "已有 plan.json 内容不同，不覆盖")
        else:
            write_private(plan_path, plan)
        job = {"version": 1, "textMode": LOCAL_TEXT, "outputDir": str(output), "plan": plan, "approved": False, "authorization": None, "assets": {}, "pages": [{"number": p["number"], "attempts": []} for p in plan["pages"]]}
        descriptor = os.open(root / "job.json", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, "w", encoding="utf-8") as stream:
            json.dump(job, stream, ensure_ascii=False, indent=2)
            stream.flush()
            os.fsync(stream.fileno())
    return {"job": str(root), "pages": len(plan["pages"]), "next": "approve-plan"}


def execute(args):
    if args.command == "init":
        return initialize(args)
    with journal(args.job) as (root, job):
        if args.command == "show":
            return job
        if args.command == "approve-plan":
            job["approved"] = True
            return {"approved": True, "note": "仅记录用户已选定方案；不是付费授权"}
        if args.command == "asset":
            require(job["approved"], "方案未选定，不应提前上传商品素材")
            path = Path(args.path).expanduser().resolve()
            data = cli_response(args.response_file)
            public_url(data["url"])
            require(data.get("id") and data.get("width", 0) > 0 and data.get("height", 0) > 0, "上传信息无效")
            job["assets"][str(path)] = {"sha256": sha(path), "url": data["url"], "mediaId": data["id"]}
            return {"recorded": str(path)}
        if args.command == "authorize":
            require(job["approved"] and credits(args.max_credits) > 0, "先记录创作要求及用户主动指定的正数上限")
            require(0 <= args.max_reworks <= 2, "每页质量返工上限为 0–2")
            require(credits(args.max_credits) >= allocated(job), "上限低于已准备或已提交任务的总占用")
            job["authorization"] = {"maxCredits": args.max_credits, "maxReworks": args.max_reworks}
            return {"authorization": job["authorization"], "note": "仅记录用户主动指定的限制；未指定时无需调用"}
        if args.command == "deliver":
            return deliver(root, job, args)
        page = page_of(job, args.page)
        if args.command == "attempt":
            require(job["approved"], "请先记录用户的创作要求")
            if page["attempts"]:
                previous = current(page)
                revise = getattr(args, "revise_unsubmitted", False)
                if revise:
                    require(previous["phase"] in {"prepared", "quoted"} and not previous.get("submissionStartedAt"), "已提交页面不能替换未提交请求，只能查询原任务")
                    require(args.revision_file and args.reason, "替换未提交页须提供修订方案与原因")
                    previous.update(phase="request_replaced", abandoned=True)
                if previous["phase"] in {"prepared", "quoted"} and not revise:
                    require(not args.revision_file, "已有未提交的 attempt；不能用相同标识改变请求")
                    return {"id": previous["id"], "reused": True}
                if previous["phase"] == "local_photo" and not args.revision_file:
                    return {"id": previous["id"], "reused": True, "next": "compose"}
                permitted = previous.get("review", {}).get("decision") == "rework" or (previous.get("task", {}).get("state") == "failed" and previous["task"].get("billingState") == "cancelled")
                require(permitted or revise, "原任务未明确结束或页面已通过，只能查询原任务，不能重复生成")
                require(revise or sum(bool(a.get("submissionStartedAt")) for a in page["attempts"]) <= rework_limit(job), "超过用户允许的本页返工次数")
                require(revise or args.reason, "返工须记录具体原因")
            spec = read_json(args.revision_file) if args.revision_file else job["plan"]["pages"][args.page - 1]
            validate_page(spec, args.page)
            attempt = {"id": str(uuid.uuid4()), "phase": "prepared", "reason": args.reason or None, "spec": spec}
            if "sourcePhoto" in spec:
                require(job.get("textMode") == LOCAL_TEXT, "实拍原图页需要本地叠字档案")
                source = Path(spec["sourcePhoto"])
                attempt.update(phase="local_photo", file={"path": str(source), "sha256": sha(source)})
            page["attempts"].append(attempt)
            return {"id": attempt["id"], "next": "compose" if attempt["phase"] == "local_photo" else "request"}
        attempt = current(page)
        local_text = job.get("textMode") == LOCAL_TEXT
        if args.command == "request":
            require(attempt["phase"] == "prepared" and not attempt.get("ref"), "建档后不能修改原请求；修改方案需创建新版本")
            spec = attempt["spec"]
            urls = []
            roles = []
            for index, ref in enumerate(spec["references"], 1):
                if ref.get("url"):
                    url = public_url(ref["url"])
                else:
                    path = Path(ref["path"]).resolve()
                    asset = job["assets"].get(str(path))
                    require(asset and asset["sha256"] == sha(path), "本地素材尚未上传或内容已改变")
                    url = asset["url"]
                urls.append(url)
                role = ROLES[ref["role"]]
                if local_text and ref["role"] == "layout":
                    role = "只参考页面作用、摄影构图和色彩，忽略文字及其排版，不复制人物、品牌、水印或独特插画"
                roles.append("参考图%d：%s" % (index, role))
            prompt_parts = ["目标：图文第%d页。页面目的：%s" % (spec.get("displayNumber", args.page), spec["purpose"]), *roles]
            if not local_text:
                prompt_parts.append("目标语言：" + job["plan"]["targetLanguage"])
            if spec.get("productVisible", True):
                prompt_parts.extend(["本页商品露出：使用用户真实商品素材",
                                     "商品不可变特征：" + "；".join(job["plan"]["productLocks"])])
            else:
                prompt_parts.append("本页不出现商品，不额外补画商品。")
            prompt_parts.extend([
                "画面与构图：" + spec["prompt"],
                ("生成构图完整的画面，无需预留文字区。不要添加标题、字幕、贴纸文字或任何后期文案。"
                 "保留商品参考图上原有且真实的印字、标识与刻字。" if local_text else
                 "图中文字须逐字使用（不得增加其他文字）：\n" + spec["text"]),
                "禁止复制原作者身份、水印、原品牌与原商品；不生成无依据的价格、功效、评价或效果证明。",
            ])
            request = {"model": args.model, "size": args.size, "resolution": args.resolution, "quality": args.quality, "n": 1, "prompt": "\n".join(prompt_parts), "image_urls": urls}
            target = root / ("page-%02d-%s-request.json" % (args.page, attempt["id"]))
            if target.exists():
                require(read_json(target) == request, "同一 attempt 的请求不可修改")
            else:
                write_private(target, request)
            attempt["requestFile"] = str(target)
            attempt["requestHash"] = sha(target)
            return {"requestFile": str(target), "requestId": attempt["id"], "referenceRoles": roles}
        if args.command == "prepare":
            require(attempt["phase"] == "prepared" and attempt.get("requestFile"), "请先建立本页请求")
            require(sha(Path(attempt["requestFile"])) == attempt["requestHash"], "原请求文件已改变")
            data = cli_response(args.response_file)
            require(data["requestId"] == attempt["id"] and credits(data["maxCredits"]) > 0, "本地准备结果与本页不匹配")
            validate_ref(data["ref"], attempt["id"])
            require(not attempt.get("ref") or (attempt["ref"] == data["ref"] and attempt["maxCredits"] == data["maxCredits"]), "同一请求不能更换环境或算力上限")
            attempt.update(ref=data["ref"], maxCredits=data["maxCredits"])
            return {"ref": data["ref"], "allocatedCredits": str(Decimal(allocated(job)) / 10)}
        if args.command == "begin-submit":
            require(attempt["phase"] != "local_photo", "实拍原图页直接本地排版")
            require(not attempt.get("serverBatch") or attempt.get("remoteId"), "保留原批次，先查询服务端子任务")
            if attempt["phase"] not in {"prepared", "quoted"}:
                return {"action": "get", "ref": attempt["ref"], "message": "先前提交可能已执行，只查询原任务"}
            require(job["approved"] and attempt["phase"] == "prepared" and attempt.get("maxCredits"), "请先记录创作要求并完成本页本地准备；旧未提交报价须修订为新请求")
            require(all(page_ready_for_submission(p) for p in job["pages"]), "先准备整套生成请求和实拍原图页，再提交")
            require(sha(Path(attempt["requestFile"])) == attempt["requestHash"], "原请求文件已改变")
            enforce_limit(job)
            attempt["phase"] = "submission_started"
            attempt["submissionStartedAt"] = datetime.now(timezone.utc).isoformat()
            return {"action": "submit", "ref": attempt["ref"], "maxCredits": attempt["maxCredits"], "requestFile": attempt["requestFile"]}
        if args.command == "observe":
            require(attempt["phase"] not in {"prepared", "quoted"}, "未记录提交边界，不能接入未知任务")
            data = cli_response(args.response_file)
            require(data["ref"] == attempt["ref"], "任务引用改变，不能跨环境接续")
            task = data["task"]
            require(task["id"] == attempt.get("remoteId", attempt["id"]) and task["kind"] == "image" and task["state"] in STATES, "未知任务或状态")
            if task.get("billingState") == "captured":
                require(task.get("chargedCredits") is not None and credits(task["chargedCredits"]) <= credits(attempt.get("maxCredits") or attempt["quote"]["priceCredits"]), "实际结算金额无效，需平台核对")
            previous = attempt.get("task", {})
            if previous.get("state") in {"completed", "failed"}:
                require(task["state"] == previous["state"], "不能用旧响应覆盖已结束任务")
            if previous.get("billingState") in {"captured", "cancelled"}:
                require(task.get("billingState") == previous["billingState"] and task.get("chargedCredits") == previous.get("chargedCredits"), "不能覆盖已确认的结算记录")
            attempt["task"] = task
            attempt["phase"] = "observed"
            return {"state": task["state"], "billingState": task.get("billingState"), "allocatedCredits": str(Decimal(allocated(job)) / 10)}
        if args.command == "files":
            task = attempt.get("task", {})
            require(task.get("state") == "completed" and task.get("billingState") == "captured", "仅接收完成且已确认结算的本页成品")
            data = cli_response(args.response_file)
            require(data["ref"] == attempt["ref"] and len(data["files"]) == 1, "下载结果必须属于本页且只有一张图片")
            file = Path(data["files"][0]["path"]).resolve()
            fingerprint = sha(file)
            previous_file = attempt.get("file", {})
            unchanged = previous_file.get("sha256") == fingerprint
            if not unchanged:
                attempt.pop("review", None)
            attempt["file"] = {**(previous_file if unchanged else {}), "path": str(file), "sha256": fingerprint}
            return {"recorded": str(file)}
        if args.command == "compose":
            require(local_text, "本档案沿用原有生图方式")
            require(not job.get("delivery"), "任务已交付，不能修改已交付档案")
            file = attempt.get("file")
            require(file and sha(Path(file["path"])) == file["sha256"], "缺少完整本地底图，请先恢复下载")
            layout = read_json(args.layout_file)
            saved = Path(file["savedPath"]) if file.get("savedPath") else None
            if layout != file.get("layout") or not saved or not saved.is_file() or sha(saved) != file["savedSha256"]:
                image = io.BytesIO()
                compose_image(Path(file["path"]), image, layout, no_overlay=attempt["spec"].get("noOverlay", False))
                pending = root / "待验收"
                require(not pending.is_symlink(), "图片保存目录不能是链接")
                pending.mkdir(exist_ok=True)
                with tempfile.NamedTemporaryFile(prefix=f"{args.page:02d}-{attempt['id'][:8]}-",
                                                 suffix=".jpg", dir=pending, delete=False) as stream:
                    stream.write(image.getbuffer())
                    stream.flush()
                    os.fsync(stream.fileno())
                    saved = Path(stream.name)
                file.update(layout=layout, savedPath=str(saved), savedSha256=sha(saved))
                attempt.pop("review", None)
            return {"savedPath": str(saved), "imageSha256": file["savedSha256"],
                    "reviewed": attempt.get("review", {}).get("decision") == "pass"}
        if args.command == "save-image":
            file = attempt.get("file")
            require(file and sha(Path(file["path"])) == file["sha256"], "缺少完整本地图片，请先恢复下载")
            if local_text:
                result = {"originalPath": file["path"], "needsComposition": not file.get("savedPath")}
                if file.get("savedPath"):
                    result.update(savedPath=str(verified_composition(file)), imageSha256=file["savedSha256"],
                                  reviewed=attempt.get("review", {}).get("decision") == "pass")
                return result
            if file.get("savedPath"):
                saved = Path(file["savedPath"])
                require(sha(saved) == file["savedSha256"], "已保存图片被修改，请保留现场核对，不能覆盖")
                return {"savedPath": str(saved), "reviewed": attempt.get("review", {}).get("decision") == "pass"}
            output = Path(job["outputDir"])
            output.mkdir(parents=True, exist_ok=True)
            name = re.sub(r"[^\w-]+", "-", root.name).strip("-")[:45] or "images"
            pending = output / ("待验收-" + name + "-" + hashlib.sha256(str(root).encode()).hexdigest()[:8])
            require(not pending.is_symlink(), "图片保存目录不能是链接")
            pending.mkdir(exist_ok=True)
            # Keep staging internal and never overwrite an existing picture.
            descriptor, temporary = tempfile.mkstemp(prefix=".image-", suffix=".jpg", dir=root)
            os.close(descriptor)
            jpeg(Path(file["path"]), Path(temporary))
            for index in range(1, 10000):
                suffix = "" if index == 1 else "-%02d" % index
                target = pending / ("%02d-%s%s.jpg" % (args.page, attempt["id"][:8], suffix))
                try:
                    with target.open("xb") as stream:
                        stream.write(Path(temporary).read_bytes())
                        stream.flush()
                        os.fsync(stream.fileno())
                    break
                except FileExistsError:
                    continue
            else:
                raise ValueError("图片保存目录中没有可用文件名")
            file.update(savedPath=str(target), savedSha256=sha(target))
            return {"savedPath": str(target), "reviewed": False}
        if args.command == "review":
            file = attempt.get("file")
            require(file and sha(Path(file["path"])) == file["sha256"], "缺少未变更的本页图片，无法验收")
            report = read_json(args.report_file)
            require(report.get("decision") in {"pass", "rework"} and all(type(report.get("checks", {}).get(k)) is bool for k in CHECKS), "请实际看图，并提供完整的逐页验收结果")
            passed = all(report["checks"][k] for k in CHECKS)
            require((report["decision"] == "pass") == passed, "验收决定与检查项不一致")
            require(passed or report.get("notes"), "返工须说明具体问题")
            if local_text:
                verified_composition(file)
                require(report.get("imageSha256") == file["savedSha256"], "验收报告须引用当前合成图的 imageSha256")
            attempt["review"] = report
            return {"decision": report["decision"], "note": "仅返工问题页；已完成图片保留，遵守用户明确的限制"}
        raise ValueError("未知命令")


def verified_composition(file):
    require(file.get("layout") and file.get("savedPath"), "本页还没有本地叠字成图，请先执行 compose")
    saved = Path(file["savedPath"])
    require(sha(saved) == file["savedSha256"], "本地合成图被修改，请保留现场并以新版排版重新合成")
    return saved


def compose_image(source, destination, layout, *, no_overlay=False):
    try:
        from PIL import Image, ImageColor, ImageDraw, ImageFont, ImageOps
    except ImportError as error:
        raise ValueError("本地叠字需要 Pillow，请使用已安装 Pillow 的 Python 运行 compose") from error

    require(isinstance(layout, dict), "排版文件必须是 JSON 对象")
    blocks = layout.get("blocks")
    require(isinstance(blocks, list) and (not blocks if no_overlay else 1 <= len(blocks) <= 20),
            "无字页的 blocks 须为空，叠字页须包含 1–20 个文字块")
    try:
        with Image.open(source) as opened:
            require(getattr(opened, "n_frames", 1) == 1 and opened.width * opened.height <= 40000000,
                    "底图须为尺寸合理的静态图")
            image = ImageOps.exif_transpose(opened).convert("RGB")
    except Image.DecompressionBombError as error:
        raise ValueError("底图尺寸过大，无法合成") from error
    draw = ImageDraw.Draw(image)

    for block in blocks:
        require(isinstance(block, dict), "文字块必须是 JSON 对象")
        text = block.get("text")
        require(isinstance(text, str) and text.strip() and len(text) <= 2000 and "\t" not in text,
                "每个文字块须提供有效文案，换行使用换行符")
        box = block.get("box")
        require(isinstance(box, list) and len(box) == 4 and
                all(type(value) in (float, int) and 0 <= value <= 1 for value in box),
                "box 须为 0 到 1 之间的 [左, 上, 宽, 高]")
        x, y, width, height = box
        require(width > 0 and height > 0 and x + width <= 1.000000001 and y + height <= 1.000000001,
                "文字区必须在画面内")
        left, top = round(x * image.width), round(y * image.height)
        right, bottom = round((x + width) * image.width), round((y + height) * image.height)
        font_path = block.get("font", layout.get("font"))
        require(isinstance(font_path, str) and Path(font_path).is_absolute() and Path(font_path).is_file(),
                "请指定支持目标语言的本地字体绝对路径")
        font_index = block.get("fontIndex", layout.get("fontIndex", 0))
        size = block.get("size")
        stroke = block.get("strokeWidth", 0)
        require(type(size) is int and 1 <= size <= min(image.size) and
                type(font_index) is int and 0 <= font_index <= 100 and
                type(stroke) is int and 0 <= stroke <= size // 4, "字号、字体索引或描边宽度无效")
        align = block.get("align", "left")
        require(align in ("left", "center", "right"), "文字对齐须为 left、center 或 right")
        font = ImageFont.truetype(font_path, size, index=font_index)
        spacing = round(size * 0.2)
        ink = ImageColor.getcolor(block.get("color", "#FFFFFF"), "RGB")
        outline = ImageColor.getcolor(block.get("strokeColor", "#000000"), "RGB")
        x0, y0, x1, y1 = draw.multiline_textbbox(
            (0, 0), text, font=font, align=align, spacing=spacing, stroke_width=stroke)
        remaining = right - left - (x1 - x0)
        require(remaining >= 0 and y1 - y0 <= bottom - top, "文案超出文字区，请调整位置、字号或换行")
        offset = {"left": 0, "center": remaining // 2, "right": remaining}[align]
        draw.multiline_text((left + offset - x0, top - y0), text, font=font, fill=ink,
                            align=align, spacing=spacing, stroke_width=stroke, stroke_fill=outline)
    image.save(destination, "JPEG", quality=95, subsampling=0)


def jpeg(source, destination):
    try:
        from PIL import Image, ImageOps
    except ImportError:
        tool = shutil.which("sips")
        require(tool, "交付 JPG 需要 Pillow 或 macOS sips；请在允许的环境准备转换工具，不能仅改扩展名")
        subprocess.run([tool, "-s", "format", "jpeg", str(source), "--out", str(destination)], check=True, capture_output=True, timeout=60)
        require(destination.read_bytes().startswith(b"\xff\xd8"), "转换结果不是 JPEG")
        return
    Image.MAX_IMAGE_PIXELS = 40000000
    with Image.open(source) as opened:
        require(getattr(opened, "n_frames", 1) == 1 and opened.width * opened.height <= 40000000, "成品须为尺寸合理的静态图")
        image = ImageOps.exif_transpose(opened).convert("RGBA")
        background = Image.new("RGB", image.size, "white")
        background.paste(image, mask=image.getchannel("A"))
        background.save(destination, "JPEG", quality=95)


def deliver(root, job, args):
    require(not job["plan"].get("productionV2"), "V2 单页档案须通过整套验收后由 V2 导出")
    require(not job.get("delivery"), "本任务已交付；新版本使用新档案，不覆盖旧成品")
    sources = []
    local_text = job.get("textMode") == LOCAL_TEXT
    for page in job["pages"]:
        attempt = current(page)
        review = attempt.get("review", {})
        require(review.get("decision") == "pass", "有页面未通过，不能标记整套完成")
        file = attempt["file"]
        require(sha(Path(file["path"])) == file["sha256"], "验收后的成品内容改变")
        if local_text:
            saved = verified_composition(file)
            require(review.get("imageSha256") == file["savedSha256"], "当前合成图尚未验收")
            sources.append((saved, file["savedSha256"]))
        else:
            sources.append((Path(file["path"]), None))
    publication = Path(args.publication_file).read_text(encoding="utf-8")
    require(publication.strip(), "请先准备完整发布计划")
    name = re.sub(r"[^\w-]+", "-", args.name).strip("-")[:60]
    require(name, "系列名称无效")
    day = date.fromisoformat(args.date) if args.date else date.today()
    output = Path(job["outputDir"])
    output.mkdir(parents=True, exist_ok=True)
    # Retain staging/partial exports if interrupted; no automatic workspace cleanup.
    stage = Path(tempfile.mkdtemp(prefix=".remake-export-", dir=root))
    for index, (source, fingerprint) in enumerate(sources, 1):
        destination = stage / ("%02d.jpg" % index)
        if local_text:
            shutil.copyfile(source, destination)
            require(sha(destination) == fingerprint, "复制过程中合成图被改变，请重新核对已验收图片")
        else:
            jpeg(source, destination)
    (stage / "发布计划.md").write_text(publication, encoding="utf-8")
    for number in range(1, 10000):
        target = output / ("%s-%s-%02d" % (day.isoformat(), name, number))
        try:
            target.mkdir()
            break
        except FileExistsError:
            continue
    else:
        raise ValueError("找不到不冲突的交付目录")
    for file in sorted(stage.iterdir()):
        destination = target / file.name
        with destination.open("xb") as stream:
            stream.write(file.read_bytes())
    job["delivery"] = str(target)
    return {"outputDir": str(target), "pages": len(sources), "allocatedCredits": str(Decimal(allocated(job)) / 10)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["init", "show", "approve-plan", "asset", "attempt", "request", "prepare", "authorize", "begin-submit", "observe", "files", "save-image", "compose", "review", "deliver"])
    parser.add_argument("--job", required=True, help="独立的内部工作目录；init 不覆盖既有 job.json")
    parser.add_argument("--page", type=int)
    for option in ("plan-file", "output-dir", "path", "response-file", "model", "size", "resolution", "quality", "max-credits", "reason", "report-file", "publication-file", "name", "date", "revision-file", "layout-file"):
        parser.add_argument("--" + option)
    parser.add_argument("--revise-unsubmitted", action="store_true", help="替换从未提交页的方案及请求；保留旧记录，不算付费返工")
    parser.add_argument("--max-reworks", type=int, default=0)
    args = parser.parse_args()
    required = {"init": ("plan_file", "output_dir"), "asset": ("path", "response_file"), "request": ("model", "size", "resolution", "quality"), "prepare": ("response_file",), "authorize": ("max_credits",), "observe": ("response_file",), "files": ("response_file",), "compose": ("layout_file",), "review": ("report_file",), "deliver": ("publication_file", "name")}
    try:
        require(all(getattr(args, k) for k in required.get(args.command, ())), "缺少此命令需要的参数，请查看 --help 及复刻工作流")
        if args.command in {"attempt", "request", "prepare", "begin-submit", "observe", "files", "save-image", "compose", "review"}:
            require(args.page is not None, "请指定 --page")
        print(json.dumps({"ok": True, "data": execute(args)}, ensure_ascii=False))
    except (ValueError, OSError, KeyError, TypeError, InvalidOperation, subprocess.SubprocessError) as error:
        print(json.dumps({"ok": False, "error": str(error)}, ensure_ascii=False), file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
