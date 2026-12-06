import argparse
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
import unittest
import urllib.error
from unittest import mock

spec = importlib.util.spec_from_file_location("setup_installer", Path(__file__).with_name("install.py"))
installer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(installer)


class SetupTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)

    def cli(self, capability="inspiration", schema=True):
        target = self.root / "private-bin" / "lingtu"
        target.parent.mkdir(exist_ok=True)
        schema_action = "print(json.dumps({'ok':True,'data':{'command':'lingtu '+' '.join(args[1:-1])}}))" if schema else "sys.exit(2)"
        target.write_text(
            f"#!{sys.executable}\nimport json,sys\nargs=sys.argv[1:]\n"
            "if args==['--version']: print('lingtu v0.1.0')\n"
            f"elif args==['capabilities','--json']: print(json.dumps({{'ok':True,'data':{{'capabilities':[{{'name':{capability!r}}}]}}}}))\n"
            f"elif args[:1]==['schema']: {schema_action}\n"
            "else: sys.exit(2)\n"
        )
        target.chmod(0o755)
        return target

    def args(self, **changes):
        values = dict(check=False, ensure=True, capability="inspiration", require_command=["inspiration", "search"], cli=None, directory=str(self.root / "bin"), public_key=None)
        values.update(changes)
        return argparse.Namespace(**values)

    def test_ready_reuses_cli_without_network_or_installation(self):
        cli = self.cli()
        with mock.patch.object(installer, "fetch", side_effect=AssertionError("network")), mock.patch.object(installer, "install_release", side_effect=AssertionError("installation")):
            result = installer.setup_cli(self.args(cli=str(cli)))
        self.assertEqual(result["state"], "ready")
        self.assertEqual(result["cli"], str(cli))
        self.assertFalse(result["installed"])

    def test_private_install_is_found_when_not_on_path(self):
        cli = self.cli()
        with mock.patch.object(installer.shutil, "which", return_value=None):
            result = installer.inspect_cli("inspiration", ["inspiration", "search"], directory=cli.parent)
        self.assertTrue(result["ok"])
        self.assertEqual(result["cli"], str(cli))

    def test_missing_check_never_downloads_and_source_template_does_not_install(self):
        with mock.patch.object(installer.shutil, "which", return_value=None), mock.patch.object(installer, "fetch", side_effect=AssertionError("network")):
            result = installer.setup_cli(self.args(check=True, ensure=False))
            self.assertEqual(result["state"], "missing")
            result = installer.setup_cli(self.args())
            self.assertEqual(result["state"], "release_unavailable")
        self.assertFalse((self.root / "bin").exists())

    def test_missing_capability_or_command_requests_upgrade(self):
        cli = self.cli(capability="another")
        self.assertEqual(installer.inspect_cli("inspiration", explicit=str(cli))["state"], "upgrade_required")
        cli = self.cli(schema=False)
        self.assertEqual(installer.inspect_cli("inspiration", ["inspiration", "search"], str(cli))["state"], "upgrade_required")

    def test_broken_cli_is_not_silently_replaced(self):
        broken = self.root / "lingtu"
        broken.write_text("not an executable")
        with mock.patch.object(installer, "install_release") as install:
            result = installer.setup_cli(self.args(cli=str(broken)))
        self.assertEqual(result["state"], "check_failed")
        install.assert_not_called()

    def test_ensure_installs_once_then_checks_new_absolute_path(self):
        installed = self.cli()
        with mock.patch.object(installer, "inspect_cli", side_effect=[{"ok": False, "state": "missing"}, {"ok": True, "state": "ready", "cli": str(installed)}]) as inspect, mock.patch.object(installer, "PUBLIC_KEY", "trusted published key"), mock.patch.object(installer, "install_release", return_value=(installed, "v0.1.0")) as install:
            result = installer.setup_cli(self.args())
        self.assertTrue(result["installed"])
        install.assert_called_once()
        self.assertEqual(inspect.call_args_list[-1].args[2], str(installed))

    def test_unpublished_release_is_not_retried(self):
        failure = urllib.error.HTTPError("https://cdn.example/stable.json", 404, "Not Found", {}, None)
        with mock.patch.object(installer.shutil, "which", return_value=None), mock.patch.object(installer, "PUBLIC_KEY", "trusted published key"), mock.patch.object(installer, "install_release", side_effect=failure) as install:
            result = installer.setup_cli(self.args())
        self.assertEqual(result["state"], "release_unavailable")
        self.assertEqual(result["http_status"], 404)
        install.assert_called_once()

    def test_still_missing_capability_does_not_upgrade_in_a_loop(self):
        installed = self.cli(capability="another")
        with mock.patch.object(installer, "inspect_cli", side_effect=[{"ok": False, "state": "missing"}, {"ok": False, "state": "upgrade_required"}]), mock.patch.object(installer, "PUBLIC_KEY", "trusted published key"), mock.patch.object(installer, "install_release", return_value=(installed, "v0.1.0")) as install:
            result = installer.setup_cli(self.args())
        self.assertEqual(result["state"], "capability_unavailable")
        install.assert_called_once()


if __name__ == "__main__":
    unittest.main()
