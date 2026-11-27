"""Release pinning and interrupted reservation, without changing the host system."""
import base64
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'internal/installer'))
import runner
import reserve


class ReleaseTest(unittest.TestCase):
    def test_generated_artifacts_are_pinned(self):
        with tempfile.TemporaryDirectory() as d:
            for generator in ('generate-launchers.py', 'generate-server-installer.py'):
                subprocess.run([sys.executable, str(ROOT / 'deploy' / generator), '--release', 'v1.2.3', '--output-dir', d], check=True)
            for name in ('install.sh', 'install.cmd', 'install-server.sh'):
                source = (Path(d) / name).read_text()
                self.assertIn("release='v1.2.3'", source.replace("'\\''", "'"))
                self.assertNotIn('releases/latest/download', source)
            source = (Path(d) / 'install-server.sh').read_text()
            encoded = re.search(r'base64 -d >"\$runtime/release.json" <<\'LAZGATE_PAYLOAD\'\n(.*?)LAZGATE_PAYLOAD', source, re.S)[1]
            self.assertEqual(json.loads(base64.b64decode(encoded)), {'version': 'v1.2.3'})

    def test_unstamped_release_rejected(self):
        with self.assertRaisesRegex(ValueError, 'not bound'):
            runner.release()
        with self.assertRaises(ValueError):
            runner.validate({'version': 'v9.9.9'})

    def test_other_release_cannot_resume_or_mutate(self):
        with tempfile.TemporaryDirectory() as d, patch.object(runner, 'release', return_value='v1.2.3'):
            op = runner.Operation(d)
            op.close()
            before = (Path(d) / 'state.json').read_bytes()
            with patch.object(runner, 'release', return_value='v2.0.0'):
                with self.assertRaisesRegex(ValueError, 'different installer release'):
                    runner.Operation(d)
            self.assertEqual((Path(d) / 'state.json').read_bytes(), before)
            op = runner.Operation(d)
            op.close()


class ReservationTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.base = Path(self.temp.name)
        self.state = self.base / 'state'
        self.root = self.base / 'lazgate'
        with patch.object(runner, 'release', return_value='v1.2.3'):
            op = runner.Operation(self.state)
            self.operation = op.state['id']
            op.close()
        self.stage = self.base / ('.lazgate-reserve-' + self.operation)

    def test_resume_partial_skeleton_and_marker(self):
        for phase in ('directory', 'sites', 'marker'):
            with self.subTest(phase=phase):
                self.stage.mkdir(mode=0o700)
                if phase != 'directory':
                    (self.stage / 'caddy-sites').mkdir()
                if phase == 'marker':
                    marker = self.stage / '.lazgate-installation'
                    marker.write_text('nati')
                    marker.chmod(0o600)
                reserve.reserve(self.state, self.root)
                self.assertEqual((self.root / '.lazgate-installation').read_text(), 'native-v1\n')
                self.assertFalse(self.stage.exists())
                reserve.reserve(self.state, self.root)
                import shutil
                shutil.rmtree(self.root)

    def test_crash_before_publish(self):
        with patch.object(reserve, 'rename_noreplace', side_effect=InterruptedError):
            with self.assertRaises(InterruptedError):
                reserve.reserve(self.state, self.root)
        self.assertFalse(self.root.exists())
        reserve.reserve(self.state, self.root)
        self.assertTrue(self.root.is_dir())

    def test_crash_after_publish(self):
        rename = reserve.rename_noreplace
        def crash(source, target):
            rename(source, target)
            raise InterruptedError()
        with patch.object(reserve, 'rename_noreplace', side_effect=crash):
            with self.assertRaises(InterruptedError):
                reserve.reserve(self.state, self.root)
        inode = self.root.stat().st_ino
        reserve.reserve(self.state, self.root)
        self.assertEqual(self.root.stat().st_ino, inode)

    def test_concurrent_foreign_root_is_never_replaced(self):
        rename = reserve.rename_noreplace
        def competing(source, target):
            target.mkdir()
            (target / 'foreign').write_text('keep')
            rename(source, target)
        with patch.object(reserve, 'rename_noreplace', side_effect=competing):
            with self.assertRaises(FileExistsError):
                reserve.reserve(self.state, self.root)
        self.assertEqual((self.root / 'foreign').read_text(), 'keep')
        with self.assertRaisesRegex(ValueError, 'another operation'):
            reserve.reserve(self.state, self.root)

    def test_symlink_stage_rejected(self):
        other = self.base / 'other'
        other.mkdir()
        self.stage.symlink_to(other, target_is_directory=True)
        with self.assertRaises(ValueError):
            reserve.reserve(self.state, self.root)


if __name__ == '__main__':
    unittest.main()
