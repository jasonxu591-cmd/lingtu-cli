import argparse
import base64
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import tarfile
import tempfile
import unittest
from unittest import mock

spec = importlib.util.spec_from_file_location("lifecycle_installer", Path(__file__).with_name("install.py"))
installer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(installer)


class LifecycleTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.bin = self.root / "private-bin"
        self.bin.mkdir()
        self.cli = self.bin / "lingtu"
        self.cli.write_bytes(self.program("v0.1.0"))
        self.cli.chmod(0o755)
        self.args = argparse.Namespace(cli=str(self.cli), directory=str(self.bin), agent="none", skills_directory=None,
            public_key=self.root / "public.pem", manifest_file=self.root / "manifest.json", manifest_url="https://unused.invalid/stable.json",
            artifact_directory=self.root, openssl=None, update_check=False, yes=False, prompt=False, dry_run=False)

    @staticmethod
    def program(version):
        return f"#!/bin/sh\nprintf 'lingtu {version}\\n'\n".encode()

    def release(self, version="v0.2.0"):
        openssl = installer.find_openssl()
        private = self.root / "private.pem"
        subprocess.run([openssl, "genpkey", "-algorithm", "ED25519", "-out", str(private)], check=True, capture_output=True)
        subprocess.run([openssl, "pkey", "-in", str(private), "-pubout", "-out", str(self.args.public_key)], check=True, capture_output=True)
        buffer = io.BytesIO()
        binary = self.program(version)
        with tarfile.open(fileobj=buffer, mode="w:gz") as archive:
            item = tarfile.TarInfo("lingtu")
            item.size = len(binary)
            item.mode = 0o755
            archive.addfile(item, io.BytesIO(binary))
        data = buffer.getvalue()
        (self.root / "release.tar.gz").write_bytes(data)
        payload = json.dumps({"schema": 1, "version": version, "artifacts": {installer.target_platform(): {
            "url": "https://unused.invalid/release.tar.gz", "bytes": len(data), "sha256": hashlib.sha256(data).hexdigest()}}}).encode()
        (self.root / "payload").write_bytes(payload)
        subprocess.run([openssl, "pkeyutl", "-sign", "-inkey", str(private), "-rawin", "-in", str(self.root / "payload"), "-out", str(self.root / "signature")], check=True, capture_output=True)
        self.args.manifest_file.write_text(json.dumps({"payload": base64.b64encode(payload).decode(), "signature": base64.b64encode((self.root / "signature").read_bytes()).decode()}))

    def managed_files(self):
        self.cli.write_bytes(b"\x7fELFgithub.com/ailingtu/lingtu-cli current")
        previous = self.bin / "lingtu.previous"
        previous.write_bytes(b"\x7fELFgithub.com/lingtuzaowu/lingtu-cli previous")
        return previous

    def skill(self):
        parent = self.root / ".codex" / "skills"
        target = parent / "lingtu-content-inspiration"
        target.mkdir(parents=True)
        (target / "SKILL.md").write_text("---\nname: lingtu-content-inspiration\n---\nuser edits")
        other = parent / "other-skill"
        other.mkdir()
        (other / "keep").write_text("unrelated")
        self.args.skills_directory = str(parent)
        return target, other

    def test_uninstall_moves_all_business_skills_and_rolls_back_third_failure(self):
        self.managed_files()
        original, other = self.skill()
        second = original.parent / 'lingtu-content-create'
        second.mkdir()
        (second / 'SKILL.md').write_text('---\nname: lingtu-content-create\n---\nuser edits')
        third = original.parent / 'lingtu-video-publish'
        third.mkdir()
        (third / 'SKILL.md').write_text('---\nname: lingtu-video-publish\n---\nuser edits')
        self.args.yes = True
        real_rename = installer.os.rename
        def rename(source, destination):
            if Path(source) == third:
                raise PermissionError('second skill cannot move')
            return real_rename(source, destination)
        with mock.patch.object(installer.os, 'rename', side_effect=rename):
            with self.assertRaises(PermissionError):
                installer.uninstall_release(self.args)
        self.assertTrue(self.cli.is_file())
        self.assertTrue(original.is_dir())
        self.assertTrue(second.is_dir())
        result = installer.uninstall_release(self.args)
        self.assertEqual(result['state'], 'uninstalled')
        self.assertEqual(len(result['skill_backups']), 3)
        self.assertFalse(original.exists())
        self.assertFalse(second.exists())
        self.assertFalse(third.exists())
        self.assertTrue(other.is_dir())

    def test_check_verifies_manifest_without_archive_or_changes(self):
        self.release()
        self.args.update_check = True
        before = {p: p.read_bytes() for p in self.bin.iterdir()}
        (self.root / "release.tar.gz").unlink()
        with mock.patch.object(installer, "fetch", side_effect=AssertionError("network")), mock.patch.object(installer, "install_skill", side_effect=AssertionError("skill write")):
            result = installer.update_release(self.args)
        self.assertEqual(result["state"], "update_available")
        self.assertEqual(before, {p: p.read_bytes() for p in self.bin.iterdir()})

    def test_upgrade_keeps_previous_and_defaults_to_cli_only(self):
        self.release()
        old = self.cli.read_bytes()
        result = installer.update_release(self.args)
        self.assertTrue(result["updated"])
        self.assertEqual(result["skill"]["state"], "skipped")
        self.assertEqual(installer.check_version(self.cli), "v0.2.0")
        self.assertEqual((self.bin / "lingtu.previous").read_bytes(), old)

    def test_same_or_newer_local_never_downloads_or_downgrades(self):
        self.release()
        (self.root / "release.tar.gz").unlink()
        for version, state in [("v0.2.0", "up_to_date"), ("v0.3.0", "local_newer")]:
            self.cli.write_bytes(self.program(version))
            self.assertEqual(installer.update_release(self.args)["state"], state)
            self.assertEqual(installer.check_version(self.cli), version)

    def test_update_cli_protocol_with_signed_local_release(self):
        self.release()
        command = ["python3", str(Path(installer.__file__)), "--update", "--cli", str(self.cli),
                   "--directory", str(self.bin), "--manifest-file", str(self.args.manifest_file),
                   "--public-key", str(self.args.public_key), "--artifact-directory", str(self.root), "--agent", "none", "--json"]
        response = subprocess.run(command, check=True, capture_output=True, text=True)
        result = json.loads(response.stdout)
        self.assertTrue(result["ok"])
        self.assertEqual(result["data"]["state"], "updated")
        self.assertFalse(result["data"]["update_available"])
        self.assertEqual(installer.check_version(self.cli), "v0.2.0")
        self.assertEqual(installer.check_version(self.bin / "lingtu.previous"), "v0.1.0")

    def test_same_version_can_sync_selected_skill_without_archive(self):
        self.release("v0.1.0")
        (self.root / "release.tar.gz").unlink()
        self.args.agent = "codex"
        with mock.patch.object(installer, "install_skill", return_value={"state": "ready"}) as sync:
            result = installer.update_release(self.args)
        self.assertFalse(result["updated"])
        sync.assert_called_once_with(self.cli, "codex", None)

    def test_default_uninstall_leaves_skill_installed(self):
        self.managed_files()
        skill, _ = self.skill()
        self.args.skills_directory = None
        self.args.yes = True
        with mock.patch.object(Path, "home", return_value=self.root):
            result = installer.uninstall_release(self.args)
        self.assertEqual(result["state"], "uninstalled")
        self.assertTrue(skill.exists())

    def test_bad_signature_and_archive_preserve_current(self):
        self.release()
        old = self.cli.read_bytes()
        raw = self.args.manifest_file.read_text()
        broken = json.loads(raw)
        broken["payload"] = base64.b64encode(b"forged").decode()
        self.args.manifest_file.write_text(json.dumps(broken))
        with self.assertRaises(ValueError):
            installer.update_release(self.args)
        self.args.manifest_file.write_text(raw)
        (self.root / "release.tar.gz").write_bytes(b"tampered")
        with self.assertRaises(installer.LifecycleError):
            installer.update_release(self.args)
        self.assertEqual(self.cli.read_bytes(), old)
        self.assertFalse((self.bin / "lingtu.previous").exists())

    def test_skill_failure_reports_cli_upgrade_as_partial(self):
        self.release()
        self.args.agent = "codex"
        with mock.patch.object(installer, "install_skill", return_value={"state": "existing_skill"}):
            with self.assertRaisesRegex(installer.LifecycleError, "CLI 已保留在 v0.2.0"):
                installer.update_release(self.args)
        self.assertEqual(installer.check_version(self.cli), "v0.2.0")

    def test_json_and_dry_run_never_remove_files(self):
        previous = self.managed_files()
        for dry in (True, False):
            self.args.dry_run = dry
            result = installer.uninstall_release(self.args)
            self.assertEqual(result["state"], "planned")
            self.assertEqual(result["remove"], [str(self.cli), str(previous)])
            self.assertTrue(self.cli.exists())
            self.assertTrue(previous.exists())

    def test_rejected_prompt_preserves_install(self):
        self.managed_files()
        self.args.prompt = True
        with mock.patch("sys.stdin", io.StringIO("n\n")), mock.patch("sys.stderr", io.StringIO()):
            self.assertEqual(installer.uninstall_release(self.args)["state"], "cancelled")
        self.assertTrue(self.cli.exists())

    def test_uninstall_backups_skill_preserves_other_data(self):
        previous = self.managed_files()
        skill, other = self.skill()
        config = self.root / "credentials-and-jobs"
        config.write_text("preserve")
        self.args.yes = True
        result = installer.uninstall_release(self.args)
        self.assertEqual(result["state"], "uninstalled")
        self.assertFalse(self.cli.exists())
        self.assertFalse(previous.exists())
        self.assertFalse(skill.exists())
        backup = Path(result["skill_backup"])
        self.assertIn("user edits", (backup / "SKILL.md").read_text())
        self.assertEqual(backup.parent.parent, skill.parent.parent / ".lingtu-skill-backups")
        self.assertEqual((other / "keep").read_text(), "unrelated")
        self.assertEqual(config.read_text(), "preserve")

    def test_foreign_backup_and_symlink_rejected_before_mutation(self):
        previous = self.managed_files()
        self.args.yes = True
        previous.write_text("unrelated")
        with self.assertRaises(installer.LifecycleError):
            installer.uninstall_release(self.args)
        previous.unlink()
        foreign = self.root / "foreign"
        foreign.write_text("keep")
        previous.symlink_to(foreign)
        with self.assertRaises(installer.LifecycleError):
            installer.uninstall_release(self.args)
        self.assertTrue(self.cli.exists())
        self.assertEqual(foreign.read_text(), "keep")

    def test_unrelated_skill_rejected_before_cli_removal(self):
        self.managed_files()
        skill, _ = self.skill()
        (skill / "SKILL.md").write_text("name: another-skill")
        self.args.yes = True
        with self.assertRaises(installer.LifecycleError):
            installer.uninstall_release(self.args)
        self.assertTrue(self.cli.exists())

    def test_failed_skill_move_restores_binaries(self):
        previous = self.managed_files()
        skill, _ = self.skill()
        self.args.yes = True
        rename = installer.os.rename
        def fail_skill(source, dest):
            if Path(source) == skill:
                raise PermissionError("simulated skill move failure")
            return rename(source, dest)
        with mock.patch.object(installer.os, "rename", side_effect=fail_skill):
            with self.assertRaises(PermissionError):
                installer.uninstall_release(self.args)
        self.assertTrue(self.cli.exists())
        self.assertTrue(previous.exists())
        self.assertTrue(skill.exists())

    def test_lock_alias_cannot_bypass_shared_install_lock(self):
        self.managed_files()
        alias = self.root / "alias-bin"
        alias.symlink_to(self.bin, target_is_directory=True)
        with installer.installation_lock(alias):
            with self.assertRaisesRegex(ValueError, "另一项安装"):
                installer.uninstall_release(self.args)

    def test_update_and_uninstall_share_installation_lock(self):
        self.managed_files()
        self.args.yes = True
        with installer.installation_lock(self.bin):
            with self.assertRaisesRegex(ValueError, "另一项安装"):
                installer.uninstall_release(self.args)
        self.assertTrue(self.cli.exists())


if __name__ == "__main__":
    unittest.main()
