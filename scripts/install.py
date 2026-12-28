#!/usr/bin/env python3
"""Install a signed Lingtu release. Requires Python 3 and OpenSSL with Ed25519.

Release builds replace the two constants below. Source-tree use needs an explicit
--public-key and --manifest-file. No Node.js or Go runtime is needed by the CLI.
"""
import argparse
from contextlib import contextmanager, nullcontext
import base64
import hashlib
import io
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import zipfile
import stat
import urllib.parse
import urllib.request
import urllib.error

PUBLIC_KEY = """__LINGTU_RELEASE_PUBLIC_KEY__"""
MANIFEST_URL = "__LINGTU_MANIFEST_URL__"
MAX_ARCHIVE = 128 * 1024 * 1024
VERSION = re.compile(r"^v(\d+)\.(\d+)\.(\d+)(?:-([a-z0-9][a-z0-9.-]*))?$")


def https_url(url):
    p = urllib.parse.urlsplit(url)
    if p.scheme != "https" or not p.netloc or p.username or p.password or p.fragment:
        raise ValueError("distribution URLs must use HTTPS without credentials")
    return url


class HTTPSRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        https_url(newurl)
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def fetch(url, maximum):
    https_url(url)
    with urllib.request.build_opener(HTTPSRedirect()).open(url, timeout=60) as response:
        data = response.read(maximum + 1)
    if len(data) > maximum:
        raise ValueError("download exceeds size limit")
    return data


def find_openssl(requested=None):
    candidates = [requested] if requested else [shutil.which("openssl"), "/opt/homebrew/opt/openssl@3/bin/openssl", "/usr/local/opt/openssl@3/bin/openssl"]
    for candidate in candidates:
        if not candidate:
            continue
        try:
            result = subprocess.run([candidate, "version"], capture_output=True, text=True, encoding="utf-8", timeout=5)
        except (OSError, subprocess.SubprocessError):
            continue
        if result.returncode == 0 and re.match(r"OpenSSL (?:[3-9]|[1-9]\d+)\.", result.stdout):
            return candidate
    raise ValueError("OpenSSL 3+ is required for Ed25519 verification; use --openssl /path/to/openssl")


def verify_manifest(raw, public_key, openssl=None):
    openssl = find_openssl(openssl)
    wrapper = json.loads(raw)
    payload = base64.b64decode(wrapper["payload"], validate=True)
    signature = base64.b64decode(wrapper["signature"], validate=True)
    if len(signature) != 64:
        raise ValueError("invalid signature length")
    with tempfile.TemporaryDirectory(prefix="lingtu-verify-") as work:
        directory = Path(work)
        for name, data in (("payload", payload), ("signature", signature), ("public.pem", public_key)):
            (directory / name).write_bytes(data)
        result = subprocess.run(
            [openssl, "pkeyutl", "-verify", "-pubin", "-inkey", str(directory / "public.pem"),
             "-rawin", "-in", str(directory / "payload"), "-sigfile", str(directory / "signature")],
            capture_output=True, timeout=15,
        )
        if result.returncode:
            raise ValueError("signature invalid, or OpenSSL does not support Ed25519; no installation performed")
    manifest = json.loads(payload)
    if manifest.get("schema") != 1 or not VERSION.fullmatch(manifest.get("version", "")):
        raise ValueError("unsupported manifest")
    if not isinstance(manifest.get("artifacts"), dict) or not manifest["artifacts"]:
        raise ValueError("manifest has no artifacts")
    return manifest


def target_platform():
    system = {"Darwin": "darwin", "Linux": "linux", "Windows": "windows"}.get(platform.system())
    machine = {"arm64": "arm64", "aarch64": "arm64", "x86_64": "amd64", "AMD64": "amd64", "ARM64": "arm64"}.get(platform.machine())
    if system is None or machine is None:
        raise ValueError("unsupported operating system or CPU")
    return system + "-" + machine


def binary_name():
    return "lingtu-cli.exe" if platform.system() == "Windows" else "lingtu"


def binary_names():
    return (binary_name(), "lingtu.exe") if platform.system() == "Windows" else (binary_name(),)


def backup_name():
    return "lingtu-cli.previous.exe" if platform.system() == "Windows" else "lingtu.previous"


def default_directory():
    if platform.system() == "Windows":
        return Path(os.environ.get("LOCALAPPDATA", Path.home() / "AppData" / "Local")) / "Lingtu" / "bin"
    return Path.home() / ".local" / "bin"


def validate_archive_name(name, names, size, total):
    if name in names or "\\" in name or ":" in name or name.startswith("/") or any(p in {"", ".", ".."} for p in name.split("/")):
        raise ValueError("unsafe archive entry")
    names.add(name)
    if size < 0 or total + size > MAX_ARCHIVE:
        raise ValueError("archive contents exceed size limit")
    if name not in binary_names() and not name.startswith("skills/"):
        raise ValueError("unexpected archive entry")
    return total + size


def binary_from_archive(data):
    binary = None
    names = set()
    total = 0
    if zipfile.is_zipfile(io.BytesIO(data)):
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            for member in archive.infolist():
                mode = member.external_attr >> 16
                if member.is_dir() or (stat.S_IFMT(mode) not in (0, stat.S_IFREG)):
                    raise ValueError("unsafe archive entry")
                total = validate_archive_name(member.filename, names, member.file_size, total)
                # Read every entry to validate ZIP CRC and actual decompressed size.
                content = archive.read(member)
                if len(content) != member.file_size:
                    raise ValueError("archive entry size mismatch")
                if member.filename in binary_names():
                    if binary is not None:
                        raise ValueError("archive contains multiple CLI binaries")
                    binary = content
    else:
        with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as archive:
            for member in archive:
                if not member.isfile():
                    raise ValueError("unsafe archive entry")
                total = validate_archive_name(member.name, names, member.size, total)
                if member.name in binary_names():
                    if binary is not None:
                        raise ValueError("archive contains multiple CLI binaries")
                    binary = archive.extractfile(member).read()
    if not binary:
        raise ValueError("archive contains no CLI binary")
    return binary


def check_version(path, expected=None):
    result = subprocess.run([str(path), "--version"], capture_output=True, text=True, encoding="utf-8", timeout=15)
    text = result.stdout.strip()
    if result.returncode or not text.startswith("lingtu "):
        raise ValueError("CLI version check failed")
    value = text.removeprefix("lingtu ")
    if expected is not None and value != expected:
        raise ValueError("CLI version does not match signed manifest")
    return value


def version_order(value):
    match = VERSION.fullmatch(value)
    if not match:
        raise ValueError("unrecognized CLI version")
    suffix = match.group(4)
    parts = tuple((0, int(p)) if p.isdigit() else (1, p) for p in suffix.split(".")) if suffix else ()
    return tuple(map(int, match.groups()[:3])) + (suffix is None, parts)


@contextmanager
def installation_lock(destination):
    # A persistent OS-locked file requires no deletion and cannot leave a stale
    # lock after a crash. Keep state outside security-restricted binary folders.
    destination = Path(destination).expanduser().resolve()
    state = Path(tempfile.gettempdir()) / ("lingtu-install-" + hashlib.sha256(str(Path.home().resolve()).encode()).hexdigest()[:16])
    state.mkdir(mode=0o700, exist_ok=True)
    if state.is_symlink() or (hasattr(os, "getuid") and state.stat().st_uid != os.getuid()):
        raise ValueError("installation state directory is not owned by this user")
    name = hashlib.sha256(str(destination).encode()).hexdigest() + ".lock"
    flags = os.O_RDWR | os.O_CREAT | getattr(os, "O_NOFOLLOW", 0)
    descriptor = os.open(state / name, flags, 0o600)
    stream = os.fdopen(descriptor, "r+b")
    try:
        if os.name == "nt":
            import msvcrt
            stream.write(b"0"); stream.flush(); stream.seek(0)
            try: msvcrt.locking(stream.fileno(), msvcrt.LK_NBLCK, 1)
            except OSError: raise ValueError("另一项安装正在进行，请稍后重试")
        else:
            import fcntl
            try: fcntl.flock(stream.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
            except OSError: raise ValueError("另一项安装正在进行，请稍后重试")
        yield
    finally:
        stream.close()  # OS releases the lock even after an interrupted install.


def install(binary, version, destination, allow_downgrade=False, _already_locked=False):
    destination = Path(destination).expanduser().absolute()
    destination.mkdir(parents=True, exist_ok=True)
    if (destination / ".lingtu-install.lock").exists():
        raise ValueError("发现旧版安装记录，需先由 Agent 确认原安装已结束后迁移；不会盲目删除可能仍在使用的锁")
    with (nullcontext() if _already_locked else installation_lock(destination)):
        target, backup = destination / binary_name(), destination / backup_name()
        previous_target = target
        legacy = destination / "lingtu.exe"
        if platform.system() == "Windows" and not target.exists() and (legacy.exists() or legacy.is_symlink()):
            previous_target = legacy
        if target.is_symlink() or backup.is_symlink() or previous_target.is_symlink():
            raise ValueError("refusing to replace a symlink")
        if previous_target.exists():
            previous = check_version(previous_target)
            if version_order(previous) > version_order(version) and not allow_downgrade:
                raise ValueError("refusing a downgrade; use --allow-downgrade only for an intentional rollback")
        # Staging files are renamed into place, so no temporary directory inside
        # ~/.local/bin needs deleting after installation succeeds.
        descriptor, candidate_name = tempfile.mkstemp(prefix=".lingtu-next-", suffix=".exe" if binary_name().endswith(".exe") else "", dir=destination)
        candidate = Path(candidate_name)
        backup_stage = None
        try:
            with os.fdopen(descriptor, "wb") as stream:
                stream.write(binary); stream.flush(); os.fsync(stream.fileno())
            candidate.chmod(0o755)
            check_version(candidate, version)
            had_previous = previous_target.exists()
            if had_previous:
                if platform.system() == "Windows":
                    # Windows permits renaming a running image, but not overwriting it.
                    os.replace(previous_target, backup)
                else:
                    descriptor, name = tempfile.mkstemp(prefix=".lingtu-backup-", dir=destination)
                    os.close(descriptor); backup_stage = Path(name)
                    shutil.copy2(target, backup_stage)
                    os.replace(backup_stage, backup)
            try:
                os.replace(candidate, target)
                check_version(target, version)
            except BaseException:
                if had_previous:
                    if target != previous_target and target.exists():
                        target.unlink()
                    os.replace(backup, previous_target)
                else:
                    try: target.unlink()
                    except OSError: pass
                raise
            return target
        finally:
            # Cleanup must never turn a verified successful install into failure.
            for temporary in (candidate, backup_stage):
                if temporary and temporary.exists():
                    try: temporary.unlink()
                    except OSError: pass


SKILL_ALIASES = {
    "inspiration": "lingtu-content-inspiration",
    "create": "lingtu-content-create",
    "publish": "lingtu-video-publish",
    "audio": "lingtu-audio",
    "xhs-remake": "lingtu-xhs-remake",
    "link2-download": "lingtu-link2-media-download",
}


def install_skill(cli, agent="none", directory=None, selected=None):
    choices = {name: Path.home() / ("." + name) / "skills" for name in ("codex", "workbuddy", "claude")}
    if agent == "none" and not directory:
        return {"state": "skipped", "skills": [], "changed": False}
    if directory:
        parent = Path(directory).expanduser().absolute()
    elif agent == "auto":
        present = [name for name, path in choices.items() if path.parent.is_dir()]
        if len(present) != 1:
            return {"state": "agent_required", "agents": present}
        agent = present[0]
        parent = choices[agent]
    else:
        parent = choices[agent]
    names = list(SKILL_ALIASES.values())
    if selected is not None:
        selected = [SKILL_ALIASES["create"] if name in ("product-references", "lingtu-product-references") else SKILL_ALIASES.get(name, name) for name in selected]
        if any(name not in names for name in selected):
            raise ValueError("未知业务 Skill")
        names = [name for name in names if name in selected]
    else:
        names = [name for name in names if (parent / name).exists() or (parent / name).is_symlink()]
    legacy = parent / "lingtu-product-references"
    if selected is None and legacy.is_dir() and "lingtu-content-create" not in names:
        names.append("lingtu-content-create")
    results = [_install_skill(cli, agent, directory, name) for name in names]
    for name, item in zip(names, results):
        if (name == "lingtu-content-create" and item["state"] == "ready"
                and (parent / name / "scripts/check_library.py").is_file()
                and legacy.is_dir() and not legacy.is_symlink()):
            manifest = legacy / "SKILL.md"
            if (manifest.is_file() and not manifest.is_symlink()
                    and re.search(r"^name:\s*lingtu-product-references\s*$", manifest.read_text(encoding="utf-8"), re.MULTILINE)):
                backups = parent.parent / ".lingtu-skill-backups"
                if backups.is_symlink():
                    raise ValueError("备份目录不能是链接")
                backups.mkdir(mode=0o700, exist_ok=True)
                saved = Path(tempfile.mkdtemp(prefix="merged-", dir=backups)) / legacy.name
                os.rename(legacy, saved)
                item.update(changed=True, skill_backup=str(saved))
    result = dict(results[0]) if results else {"state": "skipped"}
    result["skills"] = results
    if any(r["state"] not in {"ready", "skipped", "unavailable"} for r in results):
        result["state"] = next(r["state"] for r in results if r["state"] not in {"ready", "skipped", "unavailable"})
    result["changed"] = any(r.get("changed", False) for r in results)
    return result


def _install_skill(cli, agent="auto", directory=None, name="lingtu-content-inspiration"):
    choices = {"workbuddy": Path.home() / ".workbuddy" / "skills", "codex": Path.home() / ".codex" / "skills", "claude": Path.home() / ".claude" / "skills"}
    if agent == "none" and not directory:
        return {"state": "skipped"}
    if directory:
        parent = Path(directory).expanduser().absolute()
    else:
        if agent == "auto":
            present = [name for name, path in choices.items() if path.parent.is_dir()]
            if len(present) != 1:
                return {"state": "agent_required", "message": "请选择正在使用的 Agent，以便安装灵途业务 Skill。", "agents": present}
            agent = present[0]
        parent = choices[agent]
    parent.mkdir(parents=True, exist_ok=True)
    target = parent / name
    if target.is_symlink(): raise ValueError("Skill 目录是链接，不能直接替换")
    with tempfile.TemporaryDirectory(prefix="lingtu-skill-export-") as temporary:
        exported = Path(temporary) / "skills"
        subprocess.run([str(cli), "skills", "export", "--directory", str(exported), "--json"], check=True, capture_output=True, text=True, encoding="utf-8", timeout=30)
        source = exported / name
        if not (source / "SKILL.md").is_file():
            if name in {"lingtu-content-create", "lingtu-video-publish", "lingtu-audio", "lingtu-xhs-remake", "lingtu-link2-media-download"}: return {"state": "unavailable", "name": name}
            raise ValueError("CLI 未携带业务 Skill")
        def files(root):
            if any(p.is_symlink() for p in root.rglob("*")): raise ValueError("Skill 包含链接，不能自动替换")
            return {p.relative_to(root).as_posix(): hashlib.sha256(p.read_bytes()).hexdigest() for p in root.rglob("*") if p.is_file()}
        if target.exists() and files(target) == files(source): return {"state": "ready", "directory": str(target), "changed": False}
        if target.exists():
            text = (target / "SKILL.md").read_text(encoding="utf-8") if (target / "SKILL.md").is_file() else ""
            if not re.search(rf"^name:\s*{re.escape(name)}\s*$", text, re.MULTILINE):
                return {"state": "existing_skill", "directory": str(target), "message": "目标位置有其他文件，已保留，请由 Agent 选择安装位置。"}

        stage = Path(tempfile.mkdtemp(prefix=".lingtu-skill-", dir=parent))
        backup = None
        try:
            shutil.copytree(source, stage, dirs_exist_ok=True)
            if target.exists():
                backup_parent = parent.parent / ".lingtu-skill-backups"
                backup_parent.mkdir(mode=0o700, exist_ok=True)
                backup = Path(tempfile.mkdtemp(prefix=name + "-", dir=backup_parent)) / "previous"
                os.rename(target, backup)
            try: os.rename(stage, target)
            except BaseException:
                if backup: os.rename(backup, target)
                raise
        finally:
            if stage.exists(): shutil.rmtree(stage)
    return {"state": "ready", "directory": str(target), "changed": True, "message": "业务 Skill 已安装；宿主需要时请新开会话。"}


def inspect_cli(capability=None, required_command=None, explicit=None, directory=None):
    """Read local version and command metadata only; no API or credentials."""
    candidate = explicit or (shutil.which("lingtu-cli") if platform.system() == "Windows" else None) or shutil.which("lingtu")
    if not candidate:
        for name in binary_names():
            private = Path(directory or default_directory()) / name
            if private.is_file():
                candidate = str(private)
                break
    if not candidate:
        return {"ok": False, "state": "missing", "message": "尚未安装灵途 CLI。", "next": "ensure"}
    candidate = str(Path(candidate).expanduser().absolute())
    try:
        version = check_version(candidate)
        response = subprocess.run([candidate, "capabilities", "--json"], capture_output=True, text=True, encoding="utf-8", timeout=15)
        if response.returncode == 2:
            return {"ok": False, "state": "upgrade_required", "cli": candidate, "version": version, "message": "已安装版本缺少能力查询命令。", "next": "ensure"}
        data = json.loads(response.stdout)
        if response.returncode or data.get("ok") is not True or not isinstance(data.get("data", {}).get("capabilities"), list):
            raise ValueError("invalid capability response")
        names = [entry.get("name") for entry in data["data"]["capabilities"] if isinstance(entry, dict)]
        if capability and capability not in names:
            return {"ok": False, "state": "upgrade_required", "cli": candidate, "version": version, "message": "当前版本尚不支持所需能力。", "capability": capability, "next": "ensure"}
        if required_command:
            response = subprocess.run([candidate, "schema", *required_command, "--json"], capture_output=True, text=True, encoding="utf-8", timeout=15)
            if response.returncode == 2:
                return {"ok": False, "state": "upgrade_required", "cli": candidate, "version": version, "message": "当前版本缺少所需命令。", "next": "ensure"}
            schema = json.loads(response.stdout)
            if response.returncode or schema.get("ok") is not True or schema.get("data", {}).get("command") != "lingtu " + " ".join(required_command):
                raise ValueError("invalid command schema")
        return {"ok": True, "state": "ready", "cli": candidate, "version": version, "capabilities": names, "installed": False}
    except (OSError, ValueError, KeyError, TypeError, AttributeError, subprocess.SubprocessError):
        return {"ok": False, "state": "check_failed", "cli": candidate, "message": "已有 CLI 无法正常运行或返回无效信息；请先诊断，不会直接覆盖。"}


def setup_cli(args):
    status = inspect_cli(args.capability, args.require_command, args.cli, args.directory)
    if args.check or status["ok"] or status["state"] not in {"missing", "upgrade_required"}:
        return status
    if not args.public_key and b"__LINGTU_" in PUBLIC_KEY.encode():
        return {"ok": False, "state": "release_unavailable", "message": "当前安装器为开发模板，尚未绑定发布公钥和安装源。请维护者先发布签名版本；不会下载或安装。"}
    try:
        # No shell profiles or global package managers are changed. Installation
        # is confined to the explicit destination, with the existing rollback.
        installed, version = install_release(args)
    except urllib.error.HTTPError as error:
        return {"ok": False, "state": "release_unavailable", "message": "CLI 安装源尚未发布或暂不可用；请维护者确认发布状态，不改用其他域名或反复下载。", "http_status": error.code}
    except (OSError, ValueError, KeyError, TypeError, tarfile.TarError, zipfile.BadZipFile, subprocess.SubprocessError):
        return {"ok": False, "state": "install_failed", "message": "未完成经过签名校验的安装。请检查安装源、Python 3.9+、OpenSSL 3+、平台及目录权限；不跳过校验。"}
    status = inspect_cli(args.capability, args.require_command, str(installed), args.directory)
    status["installed"] = True
    if not status["ok"]:
        status["state"] = "capability_unavailable"
        status["message"] = "已安装的发布版本未通过所需能力检查；停止，不反复升级或改用其他系统。"
    return status


def release_metadata(args):
    if args.artifact_directory and not args.manifest_file:
        raise ValueError("local archives require an explicit local manifest")
    key = args.public_key.read_bytes() if args.public_key else PUBLIC_KEY.encode()
    if b"__LINGTU_" in key:
        raise LifecycleError("config", "当前为未绑定发布源的开发构建，不能在线升级")
    raw = args.manifest_file.read_bytes() if args.manifest_file else fetch(args.manifest_url, 4 << 20)
    if len(raw) > 4 << 20:
        raise ValueError("manifest exceeds size limit")
    manifest = verify_manifest(raw, key, args.openssl)
    artifact = manifest["artifacts"].get(target_platform())
    if artifact is None:
        raise ValueError("no release for this platform")
    url = https_url(artifact["url"])
    size = artifact["bytes"]
    digest = artifact["sha256"]
    if not isinstance(size, int) or not 0 < size <= MAX_ARCHIVE or not re.fullmatch(r"[a-f0-9]{64}", digest):
        raise ValueError("invalid artifact metadata")
    return manifest, artifact


def install_release(args, _already_locked=False):
    if args.artifact_directory and not args.manifest_file:
        raise ValueError("local archives require an explicit local manifest")
    manifest, artifact = release_metadata(args)
    url, size, digest = artifact["url"], artifact["bytes"], artifact["sha256"]
    if args.artifact_directory:
        name = Path(urllib.parse.urlsplit(url).path).name
        source = args.artifact_directory / name
        if source.stat().st_size != size:
            raise ValueError("local archive size mismatch")
        data = source.read_bytes()
    else:
        data = fetch(url, size)
    if len(data) != size or hashlib.sha256(data).hexdigest() != digest:
        raise ValueError("archive checksum or size mismatch")
    installed = install(binary_from_archive(data), manifest["version"], args.directory, args.allow_downgrade, _already_locked=_already_locked)
    return installed, manifest["version"]


class LifecycleError(ValueError):
    def __init__(self, kind, message):
        super().__init__(message)
        self.kind = kind


def current_installation(args):
    if not args.cli:
        raise LifecycleError("validation", "需要当前 CLI 的绝对路径")
    target = Path(args.cli).expanduser().resolve(strict=True)
    if target.name not in binary_names() or target.parent != Path(args.directory).expanduser().resolve():
        raise LifecycleError("validation", "只能管理当前运行的 lingtu 安装目录")
    if not target.is_file() or target.is_symlink():
        raise LifecycleError("config", "当前 CLI 不是普通文件")
    return target


def update_release(args):
    target = current_installation(args)
    manifest, artifact = release_metadata(args)
    def status():
        current = check_version(target)
        newer = version_order(manifest["version"]) > version_order(current)
        state = "update_available" if newer else ("up_to_date" if manifest["version"] == current else "local_newer")
        return {"cli": str(target), "current_version": current, "latest_version": manifest["version"], "update_available": newer, "state": state, "updated": False}
    if args.update_check:
        return status()
    with installation_lock(target.parent):
        result = status()
        if result["update_available"]:
            data = fetch(artifact["url"], artifact["bytes"]) if not args.artifact_directory else (args.artifact_directory / Path(urllib.parse.urlsplit(artifact["url"]).path).name).read_bytes()
            if len(data) != artifact["bytes"] or hashlib.sha256(data).hexdigest() != artifact["sha256"]:
                raise LifecycleError("invalid_response", "升级归档校验失败，未替换 CLI")
            if target.name != binary_name() and (target.parent / binary_name()).exists():
                raise LifecycleError("conflict", "新旧名称的 CLI 同时存在，请先明确保留哪份安装")
            target = install(binary_from_archive(data), manifest["version"], target.parent, _already_locked=True)
            result.update(cli=str(target), updated=True, update_available=False, state="updated", version=manifest["version"])
        else:
            result["version"] = result["current_version"]
        try:
            skill = install_skill(target, args.agent, args.skills_directory)
        except (OSError, ValueError, subprocess.SubprocessError):
            raise LifecycleError("config", f"CLI 已保留在 {result['version']}，但 Skill 同步失败；请修复目录权限后重试 update --agent 或 --skills-directory")
        if skill["state"] not in {"ready", "skipped"}:
            raise LifecycleError("config", f"CLI 已保留在 {result['version']}，但 Skill 未同步（{skill['state']}）；原有文件已保留")
        result["skill"] = skill
        return result


def managed_binary(path):
    if path.is_symlink() or not path.is_file() or path.stat().st_size > MAX_ARCHIVE:
        raise LifecycleError("config", "安装文件异常或为链接，未卸载")
    data = path.read_bytes()
    managed = any(marker in data for marker in (
        b"github.com/jasonxu591-cmd/lingtu-cli",
        b"github.com/ailingtu/lingtu-cli",
        b"github.com/lingtuzaowu/lingtu-cli",
    ))
    if not (data[:2] == b"MZ" or data[:4] in (b"\x7fELF", b"\xcf\xfa\xed\xfe", b"\xfe\xed\xfa\xcf", b"\xce\xfa\xed\xfe", b"\xfe\xed\xfa\xce")) or not managed:
        raise LifecycleError("config", "安装目录内有非灵途 CLI 文件，未卸载")
    return hashlib.sha256(data).hexdigest()


def uninstall_release(args):
    target = current_installation(args)
    with installation_lock(target.parent):
        binaries = [target]
        backup_names = [backup_name()]
        if platform.system() == "Windows":
            backup_names.append("lingtu.previous.exe")
        for name in backup_names:
            previous = target.parent / name
            if previous.exists() or previous.is_symlink():
                binaries.append(previous)
        hashes = {str(p): managed_binary(p) for p in binaries}
        skill = None
        skills = []
        if args.skills_directory or args.agent != "none":
            choices = {"codex": ".codex", "workbuddy": ".workbuddy", "claude": ".claude"}
            if not args.skills_directory and args.agent not in choices:
                raise LifecycleError("validation", "卸载 Skill 需明确指定宿主")
            parent = Path(args.skills_directory).expanduser().absolute() if args.skills_directory else Path.home() / choices[args.agent] / "skills"
            for name in (*SKILL_ALIASES.values(), "lingtu-product-references"):
                candidate = parent / name
                if parent.is_symlink() or candidate.is_symlink():
                    raise LifecycleError("config", "Skill 目录是链接，未卸载")
                if candidate.exists():
                    if any(p.is_symlink() for p in candidate.rglob("*")):
                        raise LifecycleError("config", "Skill 含符号链接，未卸载")
                    if not candidate.is_dir() or not (candidate / "SKILL.md").is_file() or not re.search(rf"^name:\s*{re.escape(name)}\s*$", (candidate / "SKILL.md").read_text(encoding="utf-8"), re.MULTILINE):
                        raise LifecycleError("config", "同名目录不是灵途业务 Skill，未卸载")
                    skills.append(candidate)
            skill = skills[0] if skills else None
        result = {"state": "planned", "cli": str(target), "remove": [str(p) for p in binaries], "skill": str(skill) if skill else None, "skills": [str(p) for p in skills],
                  "preserved": ["credentials", "configuration", "task_records", "skill_backups"], "requires_confirmation": True}
        if args.dry_run:
            return result
        if not args.yes:
            if not args.prompt:
                return result
            print("将卸载以下文件：", file=sys.stderr)
            for path in result["remove"]:
                print(path, file=sys.stderr)
            for item in skills:
                print(f"Skill 将移出宿主并保留备份：{item}", file=sys.stderr)
            print("登录凭据、配置和任务记录将保留。确认卸载？[y/N] ", end="", file=sys.stderr, flush=True)
            if sys.stdin.readline().strip().lower() not in {"y", "yes"}:
                result.update(state="cancelled", requires_confirmation=False)
                return result
        # Validate all files before moving anything. Never follow a backup symlink.
        if any(managed_binary(p) != hashes[str(p)] for p in binaries):
            raise LifecycleError("conflict", "安装文件在确认期间变化，请重新检查")
        stage = Path(tempfile.mkdtemp(prefix=".lingtu-uninstall-", dir=target.parent))
        moved = []
        backup = None
        skill_moves = []
        try:
            for binary in binaries:
                dest = stage / binary.name
                os.rename(binary, dest)
                moved.append((binary, dest))
            for item in skills:
                backup_parent = item.parent.parent / ".lingtu-skill-backups"
                if backup_parent.is_symlink():
                    raise LifecycleError("config", "Skill 备份目录是链接，未卸载")
                backup_parent.mkdir(mode=0o700, exist_ok=True)
                backup = Path(tempfile.mkdtemp(prefix="uninstalled-", dir=backup_parent)) / "previous"
                os.rename(item, backup)
                skill_moves.append((item, backup))
        except BaseException:
            for original, saved in reversed(skill_moves):
                if saved.exists() and not original.exists(): os.rename(saved, original)
            for original, saved in reversed(moved):
                os.rename(saved, original)
            raise
        result.update(state="uninstalled", requires_confirmation=False, skill_backup=str(backup) if backup else None, skill_backups=[str(saved) for _, saved in skill_moves])
        try:
            shutil.rmtree(stage)
        except OSError:
            result["retained_binary_files"] = [str(saved) for _, saved in moved if saved.exists()]
        return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--manifest-url", default=MANIFEST_URL)
    parser.add_argument("--directory", default=str(default_directory()))
    parser.add_argument("--public-key", type=Path, help="explicit trusted public PEM override")
    parser.add_argument("--manifest-file", type=Path, help="verify a local signed manifest")
    parser.add_argument("--artifact-directory", type=Path, help="use local archives after verifying the manifest")
    parser.add_argument("--openssl", help="OpenSSL 3+ executable; Homebrew installations are detected automatically")
    parser.add_argument("--allow-downgrade", action="store_true")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--update", action="store_true", help="update the currently running CLI")
    mode.add_argument("--update-check", action="store_true", help="verify latest release without installing")
    mode.add_argument("--uninstall", action="store_true", help="remove only the current CLI installation")
    mode.add_argument("--check", action="store_true", help="read-only CLI discovery; no network, installation or credentials")
    mode.add_argument("--ensure", action="store_true", help="reuse a compatible CLI, otherwise install a signed release once")
    parser.add_argument("--capability", help="required capability, for example inspiration")
    parser.add_argument("--require-command", nargs="+", help="required CLI command path, for example inspiration search")
    parser.add_argument("--agent", choices=["auto", "workbuddy", "codex", "claude", "none"], default="none", help="同步对应 Agent 已安装的业务 Skill，新增技能请用 --skill")
    selection = parser.add_mutually_exclusive_group()
    selection.add_argument("--skill", action="append", choices=list(SKILL_ALIASES) + list(SKILL_ALIASES.values()) + ["product-references", "lingtu-product-references"], help="按需安装，可重复指定")
    selection.add_argument("--all-skills", action="store_true", help="明确安装全部业务技能")
    parser.add_argument("--skills-directory", help="明确指定 Agent 的 Skills 根目录")
    parser.add_argument("--json", action="store_true", help="输出机器可解析的安装结果")
    parser.add_argument("--cli", help="explicit existing CLI path to inspect")
    parser.add_argument("--yes", action="store_true", help="confirm the displayed uninstall scope")
    parser.add_argument("--dry-run", action="store_true", help="show uninstall paths without removing files")
    parser.add_argument("--prompt", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    if (args.skill or args.all_skills) and (args.update or args.update_check or args.uninstall):
        parser.error("升级与卸载不接受新增技能选择；请使用 lingtu skills install")
    if (args.skill or args.all_skills) and args.agent == "none" and not args.skills_directory:
        parser.error("选择技能时需要 --agent 或 --skills-directory")
    if args.update or args.update_check or args.uninstall:
        if args.agent == "auto":
            args.agent = "none"
        try:
            result = uninstall_release(args) if args.uninstall else update_release(args)
            print(json.dumps({"ok": True, "data": result}, ensure_ascii=False))
            return 0
        except (OSError, ValueError, KeyError, TypeError, tarfile.TarError, zipfile.BadZipFile, subprocess.SubprocessError) as error:
            kind = error.kind if isinstance(error, LifecycleError) else ("network" if isinstance(error, urllib.error.URLError) else "config")
            print(json.dumps({"ok": False, "error": {"type": kind, "message": str(error)}}, ensure_ascii=False))
            return 1
    if args.check or args.ensure:
        status = setup_cli(args)
        print(json.dumps(status, ensure_ascii=False))
        return 0 if status["ok"] else 3
    with installation_lock(Path(args.directory).expanduser().resolve()):
        installed, version = install_release(args, _already_locked=True)
        try:
            skill = install_skill(installed, args.agent, args.skills_directory, list(SKILL_ALIASES.values()) if args.all_skills else args.skill)
        except (OSError, ValueError, subprocess.SubprocessError):
            skill = {"state": "install_failed", "message": "CLI 已准备好，但业务 Skill 尚未安装。请让 Agent 检查技能目录写入权限；不会改动其他 Skill。"}
    if args.json:
        print(json.dumps({"ok": skill["state"] in {"ready", "skipped"}, "cli": str(installed), "version": version, "skill": skill}, ensure_ascii=False))
    else:
        print("灵途 CLI 已准备好。")
        print(skill.get("message", "已按要求仅准备 CLI。" if skill["state"] == "skipped" else "请查看 Skill 安装结果。"))
    return 0 if skill["state"] in {"ready", "skipped"} else 3


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (ValueError, OSError, KeyError, TypeError, tarfile.TarError, zipfile.BadZipFile, subprocess.SubprocessError) as error:
        print(f"安装未完成：{error}", file=sys.stderr)
        sys.exit(1)
