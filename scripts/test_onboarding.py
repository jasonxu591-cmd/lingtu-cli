import importlib.util
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

spec=importlib.util.spec_from_file_location("onboarding_installer",Path(__file__).with_name("install.py"))
installer=importlib.util.module_from_spec(spec);spec.loader.exec_module(installer)

class OnboardingTests(unittest.TestCase):
    def setUp(self):
        self.directory=tempfile.TemporaryDirectory();self.addCleanup(self.directory.cleanup);self.root=Path(self.directory.name)
    def binary(self):
        cli=self.root/'lingtu'
        cli.write_text(f'#!{sys.executable}\nimport pathlib,sys\nif sys.argv[1:]==["--version"]: print("lingtu v0.1.0")\nelse:\n target=pathlib.Path(sys.argv[sys.argv.index("--directory")+1])/"lingtu-content-inspiration"\n target.mkdir(parents=True)\n (target/"SKILL.md").write_text("---\\nname: lingtu-content-inspiration\\n---\\nnew instructions")\n (target/"scripts").mkdir()\n (target/"scripts"/"setup_cli.py").write_text("# signed helper")\n')
        cli.chmod(0o755);return cli
    def test_no_implicit_skills_or_reinstallation(self):
        skills = self.root / 'skills'
        with mock.patch.object(installer.subprocess, 'run', side_effect=AssertionError("unexpected export")):
            result = installer.install_skill('fixture', directory=skills)
            self.assertEqual(result['state'], 'skipped')
            self.assertFalse(skills.exists())

    def test_security_policy_forbidding_directory_deletion_cannot_report_failed_install(self):
        with mock.patch.object(Path,'rmdir',side_effect=PermissionError('EISDIR: deletion blocked')):
            installed=installer.install(b"#!/bin/sh\nprintf 'lingtu v0.1.0\\n'\n",'v0.1.0',self.root/'bin')
        self.assertEqual(installer.check_version(installed),'v0.1.0')
        self.assertFalse((installed.parent/'.lingtu-install.lock').exists())
    def test_kernel_lock_blocks_concurrent_install_and_releases_without_deleting(self):
        destination=self.root/'bin'
        with installer.installation_lock(destination):
            with self.assertRaises(ValueError):
                with installer.installation_lock(destination): pass
        with installer.installation_lock(destination): pass
    def test_skill_installs_on_selection_and_repeat_is_idempotent(self):
        cli=self.binary();skills=self.root/'workbuddy'/'skills'
        installed=installer.install_skill(cli,directory=skills,selected=["inspiration"])
        self.assertEqual(installed['state'],'ready')
        self.assertTrue((skills/'lingtu-content-inspiration/scripts/setup_cli.py').is_file())
        self.assertFalse((skills/'lingtu-shared').exists())
        self.assertFalse(installer.install_skill(cli,directory=skills)['changed'])
    def test_update_backs_up_user_edits_outside_agent_scan_and_preserves_other_skills(self):
        cli=self.binary();skills=self.root/'workbuddy'/'skills'
        installer.install_skill(cli,directory=skills,selected=['inspiration'])
        (skills/'lingtu-content-inspiration/SKILL.md').write_text('---\nname: lingtu-content-inspiration\n---\nuser edits')
        other=skills/'other-skill';other.mkdir();(other/'SKILL.md').write_text('unrelated')
        installer.install_skill(cli,directory=skills)
        backups=list((skills.parent/'.lingtu-skill-backups').rglob('SKILL.md'))
        self.assertEqual(len(backups),1);self.assertIn('user edits',backups[0].read_text())
        self.assertEqual((other/'SKILL.md').read_text(),'unrelated')
    def test_unrelated_target_is_not_overwritten(self):
        skills=self.root/'skills';target=skills/'lingtu-content-inspiration';target.mkdir(parents=True);(target/'SKILL.md').write_text('name: user-skill')
        result=installer.install_skill(self.binary(),directory=skills)
        self.assertEqual(result['state'],'existing_skill')
        self.assertEqual((target/'SKILL.md').read_text(),'name: user-skill')

    def test_merged_create_backs_up_legacy_only_after_tools_are_available(self):
        parent = self.root / 'skills'
        legacy = parent / 'lingtu-product-references'
        legacy.mkdir(parents=True)
        (legacy / 'SKILL.md').write_text('name: lingtu-product-references\ncustom')
        with mock.patch.object(installer, '_install_skill', return_value={'state': 'ready'}) as install:
            installer.install_skill('fixture', directory=parent)
            install.assert_called_once_with('fixture', 'none', parent, 'lingtu-content-create')
            self.assertTrue(legacy.exists())
            tools = parent / 'lingtu-content-create/scripts'
            tools.mkdir(parents=True)
            (tools / 'check_library.py').touch()
            result = installer.install_skill('fixture', directory=parent, selected=['product-references'])
            self.assertFalse(legacy.exists())
            self.assertIn('custom', (Path(result['skill_backup']) / 'SKILL.md').read_text())

    def test_business_skills_install_update_and_preserve_backups(self):
        skills = self.root / 'agent' / 'skills'
        expected = (
            'lingtu-content-inspiration', 'lingtu-content-create', 'lingtu-video-publish',
            'lingtu-audio', 'lingtu-xhs-remake', 'lingtu-link2-media-download',
        )

        def export(args, **kwargs):
            destination = Path(args[args.index('--directory') + 1])
            for name in expected:
                target = destination / name
                target.mkdir(parents=True)
                (target / 'SKILL.md').write_text(f'---\nname: {name}\n---\nnew instructions')
        with mock.patch.object(installer.subprocess, 'run', side_effect=export):
            first = installer.install_skill('fixture', directory=skills, selected=list(installer.SKILL_ALIASES))
            self.assertEqual(first['state'], 'ready')
            self.assertEqual(len(first['skills']), len(expected))
            for name in expected:
                self.assertTrue((skills / name / 'SKILL.md').is_file())
            self.assertFalse(installer.install_skill('fixture', directory=skills)['changed'])
            (skills / 'lingtu-content-create' / 'SKILL.md').write_text('---\nname: lingtu-content-create\n---\nuser edits')
            installer.install_skill('fixture', directory=skills)
            backups = list((skills.parent / '.lingtu-skill-backups').rglob('SKILL.md'))
            self.assertEqual(len(backups), 1)
            self.assertIn('user edits', backups[0].read_text())

if __name__=='__main__':unittest.main()
