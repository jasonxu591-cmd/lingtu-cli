"""Bind server-generated child IDs to the original local page attempts."""
import base64
import json
from datetime import datetime, timezone
from pathlib import Path
import subprocess
import uuid
import time
import random
import re
import threading

import remake_workflow as workflow


def identity(ref):
    raw = ref[4:]
    return json.loads(base64.urlsafe_b64decode(raw + "=" * (-len(raw) % 4)))


class RateLimited(ValueError):
    def __init__(self, error):
        super().__init__("图片提交限流")
        self.delay = error.get("retry_after_seconds")
        self.rejected = error.get("upstream_code") == "BATCH_RATE_LIMITED"


class Cooldown:
    """Share a server-requested pause across parallel pages of this render."""
    def __init__(self):
        self.lock = threading.Lock()
        self.until = 0

    def pause(self, delay):
        with self.lock:
            self.until = max(self.until, time.monotonic() + delay)

    def wait(self):
        while True:
            with self.lock:
                remaining = self.until - time.monotonic()
            if remaining <= 0:
                return
            time.sleep(remaining + random.random())


def invoke(args, cli, operation, *values):
    command = [str(cli), "--env", args.env, "--request-timeout", "4m",
               "inspiration", "images", "batches", operation, *values, "--json"]
    result = subprocess.run(command, capture_output=True, timeout=250, check=False)
    if result.returncode:
        try:
            error = json.loads(result.stderr).get("error", {})
        except (ValueError, TypeError):
            error = {}
        kind = error.get("type", "unknown")
        if error.get("http_status") == 429 or kind == "rate_limit":
            raise RateLimited(error)
        hint = error.get("hint") or error.get("message") or "先查询原批次"
        raise ValueError(f"图片批次 {operation} 未确认（{kind}），{hint}")
    response = json.loads(result.stdout)
    workflow.require(response.get("ok") is True, "批次响应无效")
    return response["data"]


def prepare(args, cli, root, directory, selected, resolution):
    batch_id = str(uuid.uuid4())
    items = []
    binding = None
    for page, attempt in selected:
        workflow.require(attempt.get("ref"), "先为各页记录本地准备结果")
        workflow.validate_ref(attempt["ref"], attempt["id"])
        scope = identity(attempt["ref"])
        route = (scope["environment"], scope["origin"], scope.get("organization") or "")
        workflow.require(binding is None or binding == route, "同批页面须绑定相同环境、地址和工作区")
        workflow.require(route[0] == args.env and route[2], "先选择工作区，再为本批准备各页")
        binding = route
        request = workflow.read_json(attempt["requestFile"])
        workflow.require(request.get("resolution") == resolution, "批次分辨率与本页原请求不一致")
        items.append({"input": request, "maxCredits": attempt["maxCredits"]})
    path = directory / f"{batch_id}-request.json"
    workflow.write_private(path, {"requestId": batch_id, "items": items})
    result = invoke(args, cli, "prepare", "--request-file", str(path), "--resolution", resolution,
                    "--organization", binding[2])
    ref = result["ref"]
    scope = identity(ref)
    workflow.require(result["requestId"] == batch_id and scope["id"] == batch_id and
                     scope["system"] == "create" and scope["capability"] == "inspiration-image-batch" and
                     scope["count"] == len(items) and
                     (scope["environment"], scope["origin"], scope.get("organization")) == binding,
                     "本地批次引用与请求不匹配")
    with workflow.journal(root) as (_, job):
        workflow.enforce_limit(job)
        members = []
        for (number, original), item in zip(selected, items):
            attempt = workflow.current(workflow.page_of(job, number))
            workflow.require(attempt == original and workflow.sha(Path(attempt["requestFile"])) == attempt["requestHash"],
                             "页面档案已变更，请核对后重新准备")
            members.append({"page": number, "attemptId": attempt["id"], "prompt": item["input"]["prompt"].strip(),
                            "maxCredits": attempt["maxCredits"]})
            attempt.update(phase="batch_waiting", serverBatch=batch_id,
                           submissionStartedAt=datetime.now(timezone.utc).isoformat())
        job.setdefault("serverBatches", {})[batch_id] = {"ref": ref, "members": members, "submitPending": True}
    return batch_id


def apply_response(root, batch_id, data):
    with workflow.journal(root) as (_, job):
        record = job["serverBatches"][batch_id]
        record.pop("submitPending", None)
        batch = data["batch"]
        refs, items = data["taskRefs"], batch["items"]
        workflow.require(record["ref"] == data["ref"] and batch["id"] == batch_id and batch["groupId"] == batch_id and
                         len(refs) == len(items) == len(record["members"]), "批次响应与本地档案不匹配")
        scope = identity(record["ref"])
        pending = []
        for member, item, ref in zip(record["members"], items, refs):
            workflow.validate_ref(ref, item["id"])
            child = identity(ref)
            workflow.require(all(child.get(k) == scope.get(k) for k in ("environment", "origin", "organization")) and
                             item["prompt"] == member["prompt"] and
                             workflow.credits(item["maxCredits"]) == workflow.credits(member["maxCredits"]),
                             "子任务编号、内容或上限与原批次不匹配")
            page = workflow.page_of(job, member["page"])
            original = next(a for a in page["attempts"] if a["id"] == member["attemptId"])
            workflow.require(original.get("serverBatch") == batch_id and
                             original.get("remoteId", item["id"]) == item["id"] and
                             (not original.get("remoteId") or original.get("ref") == ref),
                             "服务端子任务或引用发生变更")
            original.pop("submissionStatus", None)
            original["remoteId"] = item["id"]
            original["ref"] = ref
            if item["state"] == "submitted" and original["phase"] == "batch_waiting":
                original["phase"] = "submission_started"
            if item["state"] == "pending":
                pending.append(member["page"])
        record["state"] = batch.get("state") or ("pending" if pending else "submitted")
        record["pendingPages"] = pending
        return {"id": batch_id, "ref": record["ref"], "state": record["state"],
                "pendingPages": pending, "error": batch.get("error")}


def mark_waiting(root, batch_id, status):
    with workflow.journal(root) as (_, job):
        for page in job["pages"]:
            for attempt in page["attempts"]:
                if attempt.get("serverBatch") == batch_id and attempt["phase"] == "batch_waiting":
                    attempt["submissionStatus"] = status


def advance(args, cli, root, batch_id, ref, operation):
    cooldown = getattr(args, "cooldown", None) or Cooldown()
    for retry in range(9):
        if operation != "get" or retry:
            cooldown.wait()
        try:
            if operation == "submit":
                with workflow.journal(root) as (_, job):
                    job["serverBatches"][batch_id].pop("submitPending", None)
            data = invoke(args, cli, operation, ref)
        except RateLimited as error:
            delay = error.delay
            # An ambiguous rejection can only be queried, never replayed.
            if operation == "submit":
                if error.rejected:
                    with workflow.journal(root) as (_, job):
                        job["serverBatches"][batch_id]["submitPending"] = True
                else:
                    operation = "get"
        else:
            result = apply_response(root, batch_id, data)
            batch = data["batch"]
            if operation == "get" or not result["pendingPages"]:
                return result
            # Older CLI versions preserve only the human-readable error.
            match = re.fullmatch(r"图片提交限流，请在 ([0-9]+) 秒后继续原批次", batch.get("error") or "")
            limited = batch.get("code") == "IMAGE_SUBMISSION_LIMIT" or match or batch.get("error") == "操作过于频繁，请稍后再试"
            pending = [i for i in batch["items"] if i["state"] == "pending"]
            if (not limited or any(i.get("uncertain") for i in batch["items"]) or
                    any(i.get("taskState") != "not_started" or i.get("billingState") != "unfunded" for i in pending)):
                return dict(result, needsAttention=True)
            delay = int(match[1]) if match else batch.get("retryAfterSeconds")
            operation = "continue"
        mark_waiting(root, batch_id, "rate_limited")
        if type(delay) is not int or delay < 1:
            delay = min(60, 2 ** (retry + 1))
        if retry == 8 or delay > 600:
            return {"id": batch_id, "ref": ref, "needsAttention": True,
                    "error": "限流等待已暂停，请保留原批次", "retryAfterSeconds": delay}
        cooldown.pause(delay)


def refresh(args, cli, root, directory, selected, fresh, resolution):
    existing = list(dict.fromkeys(a["serverBatch"] for _, a in selected if a.get("serverBatch")
                                  and a["phase"] in {"batch_waiting", "submission_started"}))
    if args.command == "continue":
        workflow.require(len(existing) == 1, "继续时用 --pages 选择同一个待处理批次")
    created = None
    if args.command == "submit" and fresh and not existing:
        members = [(number, a) for number, a in selected if a["phase"] == "prepared"]
        workflow.require(1 <= len(members) <= 20, "单批最多 20 页；用 --pages 分组")
        created = prepare(args, cli, root, directory, members, resolution)
        existing.append(created)
    summaries = []
    for batch_id in existing:
        with workflow.journal(root) as (_, current):
            record = current["serverBatches"][batch_id]
            ref = record["ref"]
        operation = "submit" if batch_id == created else "continue" if args.command == "continue" else "get"
        # An interrupted wait before first POST or after confirmed rejection has no server group.
        # The CLI still fences this original ref if another POST has started.
        if operation == "continue" and record.get("submitPending"):
            operation = "submit"
        try:
            summaries.append(advance(args, cli, root, batch_id, ref, operation))
        except (ValueError, OSError, KeyError, TypeError, subprocess.SubprocessError) as error:
            mark_waiting(root, batch_id, "unconfirmed")
            summaries.append({"id": batch_id, "ref": ref, "needsAttention": True, "error": str(error)})
    return summaries
