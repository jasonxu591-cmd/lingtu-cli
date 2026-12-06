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

spec = importlib.util.spec_from_file_location("installer", Path(__file__).with_name("install.py"))
installer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(installer)


class InstallationTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)

    def binary(self, version):
        return f"#!/bin/sh\nprintf 'lingtu {version}\\n'\n".encode()

    def test_atomic_upgrade_and_previous_copy(self):
        path = installer.install(self.binary("v0.1.0"), "v0.1.0", self.root)
        installer.install(self.binary("v0.2.0"), "v0.2.0", self.root)
        self.assertEqual(installer.check_version(path), "v0.2.0")
        self.assertEqual(installer.check_version(self.root / "lingtu.previous"), "v0.1.0")
        with self.assertRaises(ValueError):
            installer.install(self.binary("v0.1.0"), "v0.1.0", self.root)

    def test_bad_candidate_leaves_original(self):
        path = installer.install(self.binary("v0.1.0"), "v0.1.0", self.root)
        with self.assertRaises(ValueError):
            installer.install(self.binary("v9.0.0"), "v0.2.0", self.root)
        self.assertEqual(installer.check_version(path), "v0.1.0")

    def test_prerelease_numeric_order(self):
        self.assertLess(installer.version_order("v0.1.0-preview.9"), installer.version_order("v0.1.0-preview.10"))
        self.assertLess(installer.version_order("v0.1.0-preview.10"), installer.version_order("v0.1.0"))

    def test_failed_post_switch_check_restores_original(self):
        path = installer.install(self.binary("v0.1.0"), "v0.1.0", self.root)
        original = installer.check_version
        def check(path, expected=None):
            if expected == "v0.2.0" and path.name == "lingtu":
                raise ValueError("simulated post-switch failure")
            return original(path, expected)
        with mock.patch.object(installer, "check_version", side_effect=check):
            with self.assertRaises(ValueError):
                installer.install(self.binary("v0.2.0"), "v0.2.0", self.root)
        self.assertEqual(installer.check_version(path), "v0.1.0")

    def test_archive_traversal_and_symlinks_rejected(self):
        for name, kind in (("../lingtu", tarfile.REGTYPE), ("lingtu", tarfile.SYMTYPE)):
            data = io.BytesIO()
            with tarfile.open(fileobj=data, mode="w:gz") as archive:
                member = tarfile.TarInfo(name)
                member.type = kind
                archive.addfile(member)
            with self.assertRaises(ValueError):
                installer.binary_from_archive(data.getvalue())

    def test_manifest_signature_and_tampering(self):
        key = self.root / "key.pem"
        public = self.root / "public.pem"
        openssl = installer.find_openssl()
        subprocess.run([openssl, "genpkey", "-algorithm", "ED25519", "-out", str(key)], check=True, capture_output=True)
        subprocess.run([openssl, "pkey", "-in", str(key), "-pubout", "-out", str(public)], check=True, capture_output=True)
        payload = json.dumps({"schema": 1, "version": "v0.1.0", "artifacts": {"darwin-arm64": {"url": "https://cdn.example/a", "bytes": 1, "sha256": hashlib.sha256(b"x").hexdigest()}}}).encode()
        (self.root / "payload").write_bytes(payload)
        subprocess.run([openssl, "pkeyutl", "-sign", "-inkey", str(key), "-rawin", "-in", str(self.root / "payload"), "-out", str(self.root / "sig")], check=True, capture_output=True)
        wrapper = {"payload": base64.b64encode(payload).decode(), "signature": base64.b64encode((self.root / "sig").read_bytes()).decode()}
        self.assertEqual(installer.verify_manifest(json.dumps(wrapper), public.read_bytes())["version"], "v0.1.0")
        wrapper["payload"] = base64.b64encode(payload + b" ").decode()
        with self.assertRaises(ValueError):
            installer.verify_manifest(json.dumps(wrapper), public.read_bytes())


if __name__ == "__main__":
    unittest.main()
