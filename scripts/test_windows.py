"""Exercise Windows paths and replacement rules on the development host.

These simulations do not substitute for running the PE binaries on Windows.
"""
import argparse
import importlib.util
import io
from pathlib import Path
import stat
import tempfile
import unittest
from unittest import mock
import zipfile

spec = importlib.util.spec_from_file_location("windows_installer", Path(__file__).with_name("install.py"))
installer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(installer)


class WindowsTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        patch = mock.patch.object(installer.platform, "system", return_value="Windows")
        patch.start()
        self.addCleanup(patch.stop)

    @staticmethod
    def archive(entries):
        stream = io.BytesIO()
        with zipfile.ZipFile(stream, "w", zipfile.ZIP_DEFLATED) as archive:
            for name, data in entries:
                archive.writestr(name, data)
        return stream.getvalue()

    def test_platform_and_private_directory(self):
        for machine, target in [("AMD64", "windows-amd64"), ("ARM64", "windows-arm64")]:
            with mock.patch.object(installer.platform, "machine", return_value=machine):
                self.assertEqual(installer.target_platform(), target)
        with mock.patch.dict(installer.os.environ, {"LOCALAPPDATA": str(self.root)}):
            self.assertEqual(installer.default_directory(), self.root / "Lingtu" / "bin")
        self.assertEqual(installer.binary_name(), "lingtu-cli.exe")

    def test_zip_binary_and_skill(self):
        data = self.archive([("lingtu-cli.exe", b"MZ binary"), ("skills/example/SKILL.md", b"skill")])
        self.assertEqual(installer.binary_from_archive(data), b"MZ binary")

    def test_legacy_archive_and_ambiguous_archive(self):
        self.assertEqual(installer.binary_from_archive(self.archive([("lingtu.exe", b"old")])), b"old")
        with self.assertRaises(ValueError):
            installer.binary_from_archive(self.archive([("lingtu.exe", b"old"), ("lingtu-cli.exe", b"new")]))

    def test_legacy_install_migrates_and_failed_switch_restores_old_name(self):
        legacy = self.root / "lingtu.exe"
        target = self.root / "lingtu-cli.exe"
        legacy.write_text("v0.1.0")
        replace = installer.os.replace
        def fail_switch(source, destination):
            if source.name.startswith(".lingtu-next-"):
                raise PermissionError("simulated migration failure")
            return replace(source, destination)
        with mock.patch.object(installer, "check_version", side_effect=self.version_check):
            with mock.patch.object(installer.os, "replace", side_effect=fail_switch), self.assertRaises(PermissionError):
                installer.install(b"v0.2.0", "v0.2.0", self.root)
            self.assertEqual(legacy.read_text(), "v0.1.0")
            self.assertFalse(target.exists())
            self.assertEqual(installer.install(b"v0.2.0", "v0.2.0", self.root), target)
        self.assertFalse(legacy.exists())
        self.assertEqual(target.read_text(), "v0.2.0")
        self.assertEqual((self.root / "lingtu-cli.previous.exe").read_text(), "v0.1.0")

    def test_zip_unsafe_entries_and_wrong_platform_rejected(self):
        for name in ["../lingtu-cli.exe", "C:/lingtu-cli.exe", "skills/../../bad", "skills\\bad", "/lingtu-cli.exe", "skills//bad", "lingtu"]:
            with self.subTest(name=name), self.assertRaises(ValueError):
                installer.binary_from_archive(self.archive([("lingtu-cli.exe", b"binary"), (name, b"bad")]))
        with mock.patch.object(installer, "MAX_ARCHIVE", 4), self.assertRaises(ValueError):
            installer.binary_from_archive(self.archive([("lingtu-cli.exe", b"large")]))
        link = zipfile.ZipInfo("skills/link")
        link.create_system = 3
        link.external_attr = (stat.S_IFLNK | 0o777) << 16
        with self.assertRaises(ValueError):
            installer.binary_from_archive(self.archive([("lingtu-cli.exe", b"binary"), (link, b"target")]))

    def version_check(self, path, expected=None):
        version = path.read_text()
        if expected and version != expected:
            raise ValueError("version mismatch")
        return version

    def test_upgrade_moves_running_image_before_replacement(self):
        target = self.root / "lingtu-cli.exe"
        target.write_text("v0.1.0")
        replace = installer.os.replace
        def windows_replace(source, destination):
            if destination == target and target.exists():
                raise PermissionError("Windows cannot overwrite a running image")
            return replace(source, destination)
        with mock.patch.object(installer, "check_version", side_effect=self.version_check), mock.patch.object(installer.os, "replace", side_effect=windows_replace):
            installed = installer.install(b"v0.2.0", "v0.2.0", self.root)
        self.assertEqual(installed, target)
        self.assertEqual(target.read_text(), "v0.2.0")
        self.assertEqual((self.root / "lingtu-cli.previous.exe").read_text(), "v0.1.0")

    def test_failed_switch_restores_running_image(self):
        target = self.root / "lingtu-cli.exe"
        target.write_text("v0.1.0")
        replace = installer.os.replace
        def fail_switch(source, destination):
            if source.name.startswith(".lingtu-next-"):
                raise PermissionError("simulated switch failure")
            return replace(source, destination)
        with mock.patch.object(installer, "check_version", side_effect=self.version_check), mock.patch.object(installer.os, "replace", side_effect=fail_switch):
            with self.assertRaises(PermissionError):
                installer.install(b"v0.2.0", "v0.2.0", self.root)
        self.assertEqual(target.read_text(), "v0.1.0")

    def test_discovery_and_uninstall_recognize_exe_and_backup(self):
        target = self.root / "lingtu-cli.exe"
        binary = b"MZ github.com/lingtuzaowu/lingtu-cli"
        target.write_bytes(binary)
        backup = self.root / "lingtu-cli.previous.exe"
        backup.write_bytes(binary)
        marker = self.root / "configuration"
        marker.write_text("keep")
        args = argparse.Namespace(cli=str(target), directory=str(self.root), agent="none", skills_directory=None,
                                  dry_run=False, yes=True, prompt=False)
        self.assertEqual(installer.current_installation(args), target)
        with mock.patch.object(installer.shutil, "which", return_value=None), mock.patch.object(installer, "check_version", side_effect=ValueError("found")):
            self.assertEqual(installer.inspect_cli(directory=self.root)["cli"], str(target))
        result = installer.uninstall_release(args)
        self.assertEqual(result["state"], "uninstalled")
        self.assertFalse(target.exists())
        self.assertFalse(backup.exists())
        self.assertEqual(marker.read_text(), "keep")

    def test_legacy_discovery_and_uninstall(self):
        target = self.root / "lingtu.exe"
        backup = self.root / "lingtu.previous.exe"
        for path in (target, backup):
            path.write_bytes(b"MZ github.com/lingtuzaowu/lingtu-cli")
        with mock.patch.object(installer.shutil, "which", return_value=None), mock.patch.object(installer, "check_version", side_effect=ValueError("found")):
            self.assertEqual(installer.inspect_cli(directory=self.root)["cli"], str(target))
        args = argparse.Namespace(cli=str(target), directory=str(self.root), agent="none", skills_directory=None,
                                  dry_run=False, yes=True, prompt=False)
        self.assertEqual(installer.uninstall_release(args)["state"], "uninstalled")
        self.assertFalse(target.exists())
        self.assertFalse(backup.exists())


if __name__ == "__main__":
    unittest.main()
