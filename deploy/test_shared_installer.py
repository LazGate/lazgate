"""Exercise the production state owner with isolated native/system boundaries."""
import fcntl
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('runner', ROOT / 'internal/installer/runner.py')
r = importlib.util.module_from_spec(spec)
spec.loader.exec_module(r)


class RunnerTest(unittest.TestCase):
    def setUp(self):
        release = patch.object(r, 'release', return_value='v1.2.3')
        release.start()
        self.addCleanup(release.stop)
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.directory = Path(self.temp.name)
        self.op = r.Operation(self.directory)
        self.addCleanup(self.op.close)

    def confirm(self):
        with patch.object(self.op, 'prepare', return_value=dict(config=r.defaults() | {'domain': 'panel.example.test'}, fields={}, checks=[])):
            self.op.confirm({})

    def test_defaults_validation(self):
        c, errors = r.validate({})
        self.assertFalse(errors)
        self.assertEqual(c, r.defaults())
        for key in c:
            with self.subTest(key=key):
                self.assertTrue(r.validate({key: None})[1])
        for value in [0, 366, 1.5, True, '', '14']:
            self.assertIn('telemetry_retention_days', r.validate({'telemetry_retention_days': value})[1])
        for field, values in {'domain': ['', 'x;id', '-bad.test', 'foo.test.'], 'timezone': ['', '../UTC', 'Local', '/etc/passwd'], 'name': ['', 'x\ny', 'x'*81]}.items():
            for value in values:
                self.assertIn(field, r.validate({field: value})[1])
        self.assertIn('blank_page_html', r.validate({'blank_page_html': 'я'*32769})[1])
        self.assertFalse(r.validate({'name': 'Мой VPN', 'timezone': 'Europe/Moscow'})[1])
        with self.assertRaises(ValueError):
            r.validate({'unknown': 1})

    def test_native_receives_installer_release_not_environment_override(self):
        with patch.dict(os.environ, {'LAZ_VERSION': 'v9.9.9', 'LAZ_INSTALLER_RELEASE': 'v9.9.9'}):
            with patch.object(r.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0)) as run:
                self.op.phase('download', r.defaults())
        self.assertEqual(run.call_args.kwargs['env']['LAZ_INSTALLER_RELEASE'], 'v1.2.3')
        self.assertNotIn('version', self.op.state['config'])

    def test_lock_across_processes_and_no_config_mutation(self):
        before = self.op.path.read_bytes()
        script = 'import fcntl,os,sys; f=os.open(sys.argv[1],os.O_RDWR); fcntl.flock(f,fcntl.LOCK_EX|fcntl.LOCK_NB)'
        result = subprocess.run(['python3', '-c', script, str(self.directory / 'lock')], capture_output=True)
        self.assertNotEqual(result.returncode, 0)
        with self.assertRaisesRegex(ValueError, 'already running'):
            r.Operation(self.directory)
        self.assertEqual(before, self.op.path.read_bytes())

    def test_native_child_keeps_lock_after_parent_exits(self):
        directory = self.directory / 'inherited'
        owner = r.Operation(directory)
        child = subprocess.Popen(['python3', '-c', 'import sys; print("ready",flush=True); sys.stdin.readline()'],
                                 pass_fds=(owner.fd,), stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        try:
            self.assertEqual(child.stdout.readline().strip(), 'ready')
            owner.close()
            with self.assertRaisesRegex(ValueError, 'already running'):
                r.Operation(directory)
        finally:
            child.communicate('done\n', timeout=5)
        next_owner = r.Operation(directory)
        next_owner.close()

    def test_retry_progress_and_protected_result(self):
        self.confirm()
        calls = []
        def phase(name, config):
            calls.append(name)
            if name == 'files':
                (self.directory / 'error.txt').write_text('Curated failure')
                raise ValueError('secret child error must not escape')
        output = io.StringIO()
        with patch.object(self.op, 'phase', side_effect=phase), patch('sys.stdout', output):
            self.op.run()
        saved = json.loads(self.op.path.read_text())
        self.assertEqual(saved['status'], 'error')
        self.assertEqual(saved['steps'][3]['error'], 'Curated failure')
        start = saved['started_at_ms']
        (self.directory / 'error.txt').unlink()
        result = dict(url='https://panel.example.test/private/login', invite={'Code': 'SECRET', 'URL': 'https://panel.example.test/register', 'ExpiresAt': '2027-01-01'}, keyPath='/opt/lazgate/.env', healthy=True)
        with patch.object(self.op, 'phase', side_effect=lambda n, c: calls.append(n)), patch.object(self.op, 'result', return_value=result), patch('sys.stdout', output):
            self.op.confirm({'domain': 'changed.example.test'})
            self.op.run()
            self.op.run()
        self.assertEqual(calls, ['reserve', 'packages', 'download', 'files', 'files', 'services', 'health'])
        self.assertEqual(self.op.state['started_at_ms'], start)
        self.assertEqual(self.op.state['config']['domain'], 'panel.example.test')
        self.assertEqual(self.op.state['result'], result)
        self.assertNotIn('SECRET', output.getvalue())
        self.assertNotIn('secret child', output.getvalue())
        for line in output.getvalue().splitlines():
            self.assertEqual(set(json.loads(line)), {'protocol', 'status', 'steps'})
        self.assertEqual(self.op.path.stat().st_mode & 0o777, 0o600)

    def test_interrupted_step_is_retried(self):
        self.confirm()
        self.op.state['steps'][0]['status'] = 'done'
        self.op.state['steps'][1]['status'] = 'running'
        self.op.save()
        self.op.recover()
        self.assertEqual(self.op.state['status'], 'error')
        self.assertEqual(self.op.state['steps'][1]['status'], 'error')
        self.assertEqual(self.op.state['steps'][0]['status'], 'done')
        with patch.object(self.op, 'phase', side_effect=KeyboardInterrupt), patch('sys.stdout', io.StringIO()):
            self.op.run()
        self.assertEqual(json.loads(self.op.path.read_text())['steps'][1]['status'], 'error')

    def test_console_minimal_questions_and_name(self):
        class TTY(io.StringIO):
            def __init__(self):
                super().__init__()
                self.answers = iter(['panel.example.test\n', 'Мой сервис\n', 'Europe/Moscow\n', 'yes\n'])
            def readline(self):
                return next(self.answers)
        tty = TTY()
        def prepare(c):
            return dict(config=c, fields={}, checks=[])
        result = dict(url='https://panel.example.test/login', invite={'Code': 'PRIVATE_INVITE'}, keyPath='/opt/lazgate/.env', healthy=True)
        public = io.StringIO()
        with patch.object(self.op, 'prepare', side_effect=prepare), patch.object(self.op, 'phase'), patch.object(self.op, 'result', return_value=result), patch('sys.stdout', public):
            self.op.interactive(tty)
        self.assertEqual(self.op.state['config']['name'], 'Мой сервис')
        self.assertEqual(self.op.state['config']['timezone'], 'Europe/Moscow')
        self.assertEqual(self.op.state['config']['blank_page_html'], r.defaults()['blank_page_html'])
        self.assertEqual(tty.getvalue().count(']: '), 4)
        self.assertIn('PRIVATE_INVITE', tty.getvalue())
        self.assertNotIn('PRIVATE_INVITE', public.getvalue())

    def test_reject_symlink_or_public_state(self):
        self.op.path.chmod(0o644)
        with self.assertRaises(ValueError):
            r.private_file(self.op.path)
        link = self.directory / 'link'
        link.symlink_to(self.op.path)
        with self.assertRaises(ValueError):
            r.private_file(link)

    def test_result_file_contract(self):
        root = self.directory / 'app'
        (root / 'data').mkdir(parents=True)
        (root / '.env').write_text('LAZ_PUBLIC_BASE_URL=https://test.example\nLAZ_WEB_PREFIX=/private\nLAZ_SECRET_KEY=DO_NOT_PRINT\n')
        invite = dict(URL='https://test.example/register', Code='CODE', ExpiresAt='2027-01-01')
        (root / 'data/bootstrap-invite.json').write_text(json.dumps(invite))
        with patch.object(r, 'ROOT', root):
            result = self.op.result()
        self.assertEqual(result['invite'], invite)
        self.assertEqual(result['url'], 'https://test.example/private/login')
        self.assertNotIn('DO_NOT_PRINT', json.dumps(result))


if __name__ == '__main__':
    unittest.main()
