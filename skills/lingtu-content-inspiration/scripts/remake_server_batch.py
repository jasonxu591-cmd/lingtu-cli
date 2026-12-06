"""Bind server-generated child IDs to the original local page attempts."""
import base64
import json
from datetime import datetime, timezone
from pathlib import Path
import subprocess
import uuid

import remake_workflow as workflow


def identity(ref):
    raw = ref[4:]
    return json.loads(base64.urlsafe_b64decode(raw + "=" * (-len(raw) % 4)))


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
        job.setdefault("serverBatches", {})[batch_id] = {"ref": ref, "members": members}
    return batch_id


def apply_response(root, batch_id, data):
    with workflow.journal(root) as (_, job):
        record = job["serverBatches"][batch_id]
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
            ref = current["serverBatches"][batch_id]["ref"]
        operation = "submit" if batch_id == created else "continue" if args.command == "continue" else "get"
        try:
            summaries.append(apply_response(root, batch_id, invoke(args, cli, operation, ref)))
        except (ValueError, OSError, KeyError, TypeError, subprocess.SubprocessError) as error:
            summaries.append({"id": batch_id, "ref": ref, "needsAttention": True, "error": str(error)})
    return summaries
