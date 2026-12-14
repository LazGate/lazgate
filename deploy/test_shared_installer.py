"""Exercise the production state owner with isolated native/system boundaries."""
import fcntl
import importlib.util
import io
import json
import os
import runpy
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

    def test_web_firewall_choice_and_plan_survive_console_resume(self):
        plan = dict(policies=dict(incoming='DROP', outgoing='ACCEPT', routed='DROP'), changes=[], entries=[])
        checked = dict(config=dict(r.defaults(), enable_ufw=True), fields={},
                       checks=[dict(name='UFW', level='ok', mode='inactive', plan=plan)])
        with patch.object(self.op, 'prepare', return_value=checked):
            with self.assertRaisesRegex(ValueError, 'plan changed'):
                self.op.confirm(checked['config'], 'stale-review')
            self.assertEqual(self.op.state['status'], 'draft')
            self.op.confirm(checked['config'], r.ufw_review(checked['checks'][0]))
        terminal = io.StringIO()
        self.op.interactive(terminal, reader=io.StringIO('no\n'))
        self.assertIn('В веб-мастере выбрано включение UFW', terminal.getvalue())
        self.op.confirm({'enable_ufw': False})
        self.assertTrue(self.op.state['config']['enable_ufw'])
        self.assertEqual(self.op.state['ufw_selection']['plan'], plan)

    def test_partial_awg_rollback_keeps_surviving_rules(self):
        repair = runpy.run_path(str(r.ASSETS / 'ufw_transaction.py'))['native_repair_commands']
        marker = {'/etc/lazgate-amnezia-ufw'}
        first = '-A INPUT -p udp -m udp --dport 123 -m comment --comment lazgate-awg -j ACCEPT'
        last = first.replace('123', '124')
        hook = '-A INPUT -j ufw-before-input'
        foreign = '-A INPUT -j LOG'
        baseline = [first, hook, last]
        for current in ([foreign, hook], [foreign, hook, last], [first, foreign, hook]):
            with self.subTest(current=current):
                live = list(current)
                for command in repair(baseline, live, 4, marker):
                    operation, chain, pos, rule = command.split(' ', 3)
                    self.assertEqual(operation, '-I')
                    live.insert(int(pos)-1, '-A '+chain+' '+rule)
                self.assertEqual([line for line in live if line != foreign], baseline)
                self.assertEqual([line for line in live if line in current], current)
                self.assertEqual(repair(baseline, live, 4, marker), [])
                self.assertEqual(repair(baseline, current, 4, set()), [])

    def test_active_panel_preflight_rejects_missing_grpc_without_opt_in(self):
        import types
        from unittest.mock import Mock
        config = dict(domain='panel.test')
        failure = 'IPv6 incoming tcp/9443: missing permission'
        active = types.SimpleNamespace(active_panel_plan=Mock(side_effect=RuntimeError(failure)))
        with patch.dict('sys.modules', ufw_activation=active), patch.object(self.op, 'phase'), \
                patch.object(r.subprocess, 'run', return_value=subprocess.CompletedProcess([],0,'UFW: active')):
            for console in (None, io.StringIO()):
                self.op.console = console
                report = self.op.prepare(config)
                self.assertEqual(report['checks'][-1], dict(name='UFW', level='error', message=failure))
                with self.assertRaisesRegex(ValueError, '9443'):
                    self.op.confirm(config)
                self.assertEqual(self.op.state['status'], 'draft')
                active.active_panel_plan.assert_called_with(self.op.release, console is not None)

    def test_concurrent_authorized_keys_append(self):
        import base64, types
        probe = runpy.run_path(str(r.ASSETS/'probe_key.py'))
        account = types.SimpleNamespace(pw_dir=self.temp.name,pw_uid=os.geteuid())
        directory = self.directory/'.ssh'
        directory.mkdir(mode=0o700)
        keys = directory/'authorized_keys'
        keys.write_bytes(b'original-admin-key\n')
        keys.chmod(0o600)
        class AppendDuringRead(io.FileIO):
            def read(inner):
                original = super().read()
                with keys.open('ab') as admin:
                    admin.write(b'simultaneous-admin-key\n')
                return original
        raw = bytes.fromhex('0000000b')+b'ssh-ed25519'+bytes.fromhex('00000020')+bytes(32)
        record=dict(public='ssh-ed25519 '+base64.b64encode(raw).decode(),id='44444444-4444-4444-8444-444444444444',deadline=2000000000,challenge='a'*64)
        with patch.object(probe['pwd'],'getpwuid',return_value=account), patch.object(os,'fdopen',side_effect=lambda fd,*args,**kw:AppendDuringRead(fd,'r+')):
            probe['update']('add',record)
        original, admin, grant = keys.read_bytes().splitlines()
        self.assertEqual((original,admin),(b'original-admin-key',b'simultaneous-admin-key'))
        self.assertTrue(grant.endswith(('ufw-check-'+record['id']).encode()))

    def test_ownership_failure_preserves_ssh_proof(self):
        import contextlib, sys, time
        with patch.object(sys, 'path', [str(r.ASSETS), *sys.path]):
            import ufw_activation as ufw
        receipt = dict(id='attempt', challenge='proof', phase='waiting', deadline=time.time()+120,
                       active_digest='digest', connection='peer', panel_running=False)
        with patch.object(ufw.life, 'locked', contextlib.nullcontext), patch.object(ufw, 'read', return_value=receipt), \
                patch.object(ufw, 'mode', return_value='active'), patch.object(ufw, 'command'), \
                patch.object(ufw.txn, 'verify_listeners'), patch.object(ufw.txn, 'configuration_digest', return_value='digest'), \
                patch.object(ufw.txn, 'publish_ownership', side_effect=RuntimeError('ownership error')), patch.object(ufw, 'restore') as restore:
            with self.assertRaisesRegex(RuntimeError,'ownership error'):
                ufw.confirm('attempt','proof')
            restore.assert_called_once_with(receipt)
        self.assertEqual(receipt['verified'], ['management_ssh'])
        self.assertEqual(receipt['failed_check'], 'ownership')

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

    def test_firewall_activation_precedes_download_and_services(self):
        self.confirm()
        self.op.state['config']['enable_ufw'] = True
        calls = []
        with patch.object(self.op, 'phase', side_effect=lambda name, config: calls.append(name)), \
                patch.object(self.op, 'activate_firewall', side_effect=lambda: calls.append('activate')), \
                patch.object(self.op, 'result', return_value={}), patch('sys.stdout', io.StringIO()):
            self.op.run()
            self.op.run()
        self.assertEqual(calls, ['reserve', 'packages', 'ufw', 'activate', 'download', 'files', 'services', 'health'])

    def test_resume_repeats_only_the_unfinished_firewall_step(self):
        self.confirm()
        self.op.state['config']['enable_ufw'] = True
        phases = []
        activations = []
        def phase(name, config):
            phases.append(name)
            if name == 'download' and phases.count(name) == 1:
                raise r.InstallationStepError('download failed')
        def activate():
            activations.append('activation')
            if len(activations) == 1:
                raise r.InstallationStepError('activation failed')
        with patch.object(self.op, 'phase', side_effect=phase), patch.object(self.op, 'activate_firewall', side_effect=activate), patch.object(self.op, 'result', return_value={}), patch('sys.stdout', io.StringIO()):
            self.op.run()
            self.assertEqual(self.op.state['steps'][2]['status'], 'error')
            self.op.run()
            self.assertEqual(self.op.state['steps'][2]['status'], 'done')
            self.op.run()
        self.assertEqual(self.op.state['status'], 'done')
        self.assertEqual(phases.count('packages'), 1)
        self.assertEqual(phases.count('download'), 2)
        self.assertEqual(len(activations), 2)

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

    def test_ufw_planner_failure_reaches_wizard_step(self):
        self.confirm()
        self.op.state['config']['enable_ufw'] = True
        diagnostic = 'unaccounted IPv6 tcp listener [::]:2222'
        def failed_activation(*args, **kwargs):
            (self.directory / 'error.txt').write_text(diagnostic)
            print('private traceback', file=kwargs['stderr'])
            return subprocess.CompletedProcess(args, 1)
        output = io.StringIO()
        with patch.object(self.op, 'phase'), patch.object(subprocess, 'run', side_effect=failed_activation), patch('sys.stdout', output):
            self.op.run()
        step = json.loads(output.getvalue().splitlines()[-1])['steps'][2]
        self.assertEqual((step['name'], step['status'], step['error']), ('ufw', 'error', diagnostic))
        self.assertNotIn('private traceback', output.getvalue())

    def test_native_action_history_and_private_output(self):
        self.confirm()
        assets = self.directory / 'action-fixture'
        assets.mkdir()
        (assets / 'defaults.json').write_bytes((r.ASSETS / 'defaults.json').read_bytes())
        helpers = (r.ASSETS / 'native.sh').read_text().split('fail() {')[0]
        (assets / 'native.sh').write_text(helpers + """
if [[ $1 == packages ]]; then
journal_action 'Install required system packages'
printf '%s\\n' 'Reading package lists...' "$TEST_PRIVATE"
printf 'pmstatus:curl:50:private progress\\n' >&"$LAZ_ACTION_FD"
if [[ ! -e $LAZ_INSTALLER_STATE/retry ]]; then exit 23; fi
journal_done
fi
""")
        with patch.object(r, 'ASSETS', assets), patch.dict(os.environ, TEST_PRIVATE='hidden-test-value'), patch.object(self.op, 'result', return_value={}), patch('sys.stdout', io.StringIO()):
            self.op.run()
            self.assertEqual(self.op.state['status'], 'error')
            (self.directory / 'retry').touch()
            self.op.run()
        attempts = json.loads(self.op.path.read_text())['steps'][1]['attempts']
        self.assertEqual([a['status'] for a in attempts], ['error', 'done'])
        for attempt, code in zip(attempts, (23, 0)):
            action, = attempt['actions']
            self.assertEqual(action['exit_code'], code)
            self.assertEqual(action['output'], 'Reading package lists...')
            self.assertEqual(action['packages'], ['curl'])
            self.assertTrue(action['private_output'])
            self.assertGreaterEqual(action['finished_at_ms'], action['started_at_ms'])
        self.assertNotIn('hidden-test-value', json.dumps(attempts))
        self.assertIn('hidden-test-value', (self.directory / 'diagnostic.private.log').read_text())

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
        self.assertEqual(result['url'], 'https://admin.test.example/private/login')
        self.assertNotIn('DO_NOT_PRINT', json.dumps(result))
        import types
        from unittest.mock import Mock
        (self.directory/'launcher.json').write_text('{}')
        probe = types.SimpleNamespace(BINARY='installer',command=Mock(side_effect=subprocess.CalledProcessError(1,'probe')))
        self.confirm()
        with patch.dict('sys.modules',ufw_activation=probe), patch.object(r,'ROOT',root), patch.object(self.op,'phase'), patch('sys.stdout',io.StringIO()):
            self.op.run()
        self.assertEqual(self.op.state['steps'][-1]['error'],'Could not inspect public gRPC listeners')



if __name__ == '__main__':
    unittest.main()
