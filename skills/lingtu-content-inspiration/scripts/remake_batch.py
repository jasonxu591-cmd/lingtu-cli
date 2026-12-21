#!/usr/bin/env python3
"""Submit/query independent pages and immediately save completed images; never resubmit on failure."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import subprocess
from subprocess import run as run_cli
import sys
import tempfile
import threading

import remake_workflow as workflow
import remake_server_batch as server_batch


@contextmanager
def batch_lock(root):
    # Use the same OS lock protocol, in a separate directory, for the whole runner.
    directory = root / "batch"
    directory.mkdir(mode=0o700, exist_ok=True)
    with workflow.workflow_lock(directory):
        yield directory


def run_batch(args):
    cli = Path(args.cli).expanduser()
    workflow.require(cli.is_absolute() and cli.is_file(), "--cli 须为检查得到的 CLI 绝对路径")
    workflow.require(1 <= args.concurrency <= 20, "并发数须在 1–20 之间")
    resolution = getattr(args, "resolution", "1K")
    workflow.require(isinstance(resolution, str) and resolution and resolution.strip() == resolution, "--resolution 须为非空分辨率，未指定时固定 1K")
    root = Path(args.job).expanduser().resolve()
    mutex = threading.Lock()

    def call(command, page=None, response_file=None):
        with mutex:
            return workflow.execute(argparse.Namespace(command=command, job=str(root), page=page, response_file=response_file))

    with batch_lock(root) as directory:
        job = call("show")
        numbers = args.pages or [p["number"] for p in job["pages"]]
        workflow.require(len(numbers) == len(set(numbers)), "页码不能重复")
        selected = [(n, workflow.current(workflow.page_of(job, n))) for n in numbers]
        # Validate the entire selected set before any submission boundary is recorded.
        fresh = [a for _, a in selected if a["phase"] in {"prepared", "quoted"}]
        if args.command == "submit" and fresh:
            workflow.require(job["approved"], "请先记录用户的创作要求")
            workflow.require(all(workflow.page_ready_for_submission(p) for p in job["pages"]), "先准备整套生成请求和实拍原图页，再提交")
            workflow.enforce_limit(job)
            for attempt in fresh:
                workflow.require(attempt["phase"] == "prepared" and attempt.get("maxCredits"), "选中页面尚未完成本地准备")
                workflow.require(workflow.sha(Path(attempt["requestFile"])) == attempt["requestHash"], "原请求文件已改变")

        individual = getattr(args, "individual", False)
        summaries = []
        if not individual or any(a.get("serverBatch") for _, a in selected):
            summaries = server_batch.refresh(args, cli, root, directory, selected,
                                             [] if individual else fresh, resolution)
            if summaries:
                job = call("show")
                selected = [(n, workflow.current(workflow.page_of(job, n))) for n in numbers]

        def invoke(number, action, ref, result, extra=()):
            command = [str(cli), "--env", args.env, "--request-timeout", "45s", "inspiration", "tasks", action, ref, "--json", *extra]
            prefix = "download" if action == "download" else ""
            response_key = "downloadResponseFile" if prefix else "responseFile"
            error_key = "downloadStderrFile" if prefix else "stderrFile"
            descriptor, name = tempfile.mkstemp(prefix="page-%02d-%s-" % (number, action), suffix=".json", dir=directory)
            result[response_key] = name
            with os.fdopen(descriptor, "wb") as stdout:
                err_descriptor, err_name = tempfile.mkstemp(prefix="page-%02d-stderr-" % number, suffix=".json", dir=directory)
                result[error_key] = err_name
                with os.fdopen(err_descriptor, "wb") as stderr:
                    completed = run_cli(command, stdout=stdout, stderr=stderr, timeout=60, check=False)
            return name if completed.returncode == 0 else err_name

        def save_completed(number, attempt, result):
            result.update(state="completed", billingState="captured", downloaded=False)
            file = attempt.get("file")
            if file and Path(file["path"]).is_file():
                workflow.require(workflow.sha(Path(file["path"])) == file["sha256"], "已下载文件被改动，请保留原件核对")
            else:
                downloads = directory / "downloads"
                downloads.mkdir(exist_ok=True)
                destination = tempfile.mkdtemp(prefix="page-%02d-" % number, dir=downloads)
                response = invoke(number, "download", attempt["ref"], result, ["--directory", destination])
                registered = call("files", number, response)
                result["originalPath"] = registered["recorded"]
            result["downloaded"] = True
            saved = call("save-image", number)
            result.update(saved)
            return result

        def process(item):
            number, attempt = item
            task = attempt.get("task", {})
            result = {"page": number, "action": "get", "ref": attempt.get("ref")}
            try:
                if attempt["phase"] == "local_photo":
                    result = {"page": number, "action": "local-photo", "state": "local_photo"}
                    return {**result, **call("save-image", number)}
                # A completed task without a local file is pending delivery, never skipped.
                if task.get("state") == "completed" and task.get("billingState") == "captured":
                    result["action"] = "save"
                    return save_completed(number, attempt, result)
                if task.get("state") == "failed" and task.get("billingState") == "cancelled":
                    return {"page": number, "action": "skip", "state": "failed"}
                if attempt["phase"] == "batch_waiting":
                    return {"page": number, "action": "get-batch", "state": "pending", "batchId": attempt["serverBatch"]}
                if (args.command != "submit" or not individual) and attempt["phase"] in {"prepared", "quoted"}:
                    return {"page": number, "action": "skip", "state": "unsubmitted"}
                # Persist submission boundaries before network calls; no paid retries.
                action = call("begin-submit", number) if args.command == "submit" and individual and not attempt.get("serverBatch") else {"action": "get", "ref": attempt["ref"]}
                result.update(action)
                extra = ["--max-credits", action["maxCredits"], "--kind", "image", "--request-file", action["requestFile"], "--resolution", resolution] if action["action"] == "submit" else []
                response = invoke(number, action["action"], action["ref"], result, extra)
                observed = call("observe", number, response)
                result.update(observed)
                if observed["state"] == "completed" and observed.get("billingState") == "captured":
                    fresh = workflow.current(workflow.page_of(call("show"), number))
                    return save_completed(number, fresh, result)
            except (ValueError, OSError, KeyError, TypeError, subprocess.SubprocessError) as error:
                recovery = "get original ref; never resubmit"
                if result.get("state") == "local_photo":
                    recovery = "check the recorded source photo and local composition"
                elif result.get("state") == "completed":
                    recovery = ("check the local image or composition" if result["downloaded"] else
                                "restore local download from original ref; never regenerate")
                result.update(needsAttention=True, error=str(error), recovery=recovery)
            return result

        with ThreadPoolExecutor(max_workers=args.concurrency) as pool:
            results = list(pool.map(process, selected))
        pending = sum(bool(page.get("needsComposition")) for page in results)
        next_step = "compose source photos and downloaded originals, review saved images and query unfinished tasks" if pending else "review saved local images; query unfinished tasks and restore pending downloads"
        return {"pages": results, "batches": summaries, "concurrency": args.concurrency,
                "savedImages": sum(bool(p.get("savedPath")) for p in results),
                "pendingComposition": pending, "next": next_step}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["submit", "get", "continue", "recover"])
    parser.add_argument("--job", required=True)
    parser.add_argument("--cli", required=True)
    parser.add_argument("--env", required=True)
    parser.add_argument("--resolution", default="1K", help="未指定时固定 1K；只有用户明确指定时才改用其他分辨率，不支持则停止")
    parser.add_argument("--concurrency", type=int, default=20, help="原子任务查询与下载并发数")
    parser.add_argument("--individual", action="store_true", help="显式使用旧逐页提交；已进入服务端批次的页面仍只查询原批次")
    parser.add_argument("--pages", type=int, nargs="+", help="仅选定已准备页面；默认全部")
    args = parser.parse_args()
    try:
        data = run_batch(args)
        print(json.dumps({"ok": True, "data": data}, ensure_ascii=False))
        return 2 if any(p.get("needsAttention") for p in data["pages"] + data["batches"]) else 0
    except (ValueError, OSError, KeyError, TypeError) as error:
        print(json.dumps({"ok": False, "error": str(error)}, ensure_ascii=False), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
