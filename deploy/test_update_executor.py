import hashlib
import json
from pathlib import Path
import tempfile
import subprocess
import os
import signal
import sys
import time
from types import SimpleNamespace
import unittest
from unittest.mock import patch, Mock
import test_update_migrations as shared

ex, life = shared.executor, shared.life

class Executor(unittest.TestCase):
    def setUp(self):
        self.tmp=tempfile.TemporaryDirectory()
        self.root=Path(self.tmp.name).resolve()
        self.addCleanup(self.tmp.cleanup)
        self.work=self.root/'operation';(self.work/'assets').mkdir(parents=True)
        self.binary=self.root/'agent';self.binary.write_bytes(b'old-binary')
        self.config=self.root/'config';self.config.write_text('private-key-canary')
        self.steps=[]
        body=b'\x7fELF\x02\x01'+b'\0'*12+(62).to_bytes(2,'little')+b'new-binary'
        self.artifacts={}
        for name,value in [('agent',body),('migrations',b'#!/bin/bash\n'),('procedure',b'new-procedure')]:
            (self.work/'assets'/name).write_bytes(value)
            self.artifacts[name]={'name':name,'sha256':hashlib.sha256(value).hexdigest()}
        self.registry={'schema':1,'components':{'hysteria':{'origin':'lazgate','phase':'installed','versions':{'1.0.0':hashlib.sha256(b'old-procedure').hexdigest()}}}}
        old=self.root/'uninstallers/hysteria';old.mkdir(parents=True);(old/'1.0.0.sh').write_bytes(b'old-procedure')
        self.plan={'id':'11111111-1111-4111-8111-111111111111','inventory':{'fingerprint':'inventory','architecture':'amd64'},'release':{'version':'v1.1.0'},'components':[{'installed':{'component':'hysteria-agent','version':'v1.0.0'},'baseline':[],'target':{'version':'v1.1.0','binaries':{'amd64':self.artifacts['agent']},'migrations':self.artifacts['migrations'],'steps':self.steps,'uninstaller':{'version':'1.1.0','artifact':self.artifacts['procedure']},'stops':['agent.service']}}],'order':[{'component':'hysteria-agent','action':'replace'}]}
        (self.work/'plan.json').write_text(json.dumps(self.plan))
        (self.work/'state.json').write_text(json.dumps({'state':'prepared','actions':[],'components':{'hysteria-agent':{'actual_version':'v1.0.0','successful_release':'v1.0.0'}}}))
        self.commands=[]
        def directory(path):Path(path).mkdir(mode=0o700,parents=True,exist_ok=True)
        def probe(args, label=None):return json.dumps(self.steps) if args[0]=='bash' else 'v1.1.0'
        for item in [patch.object(ex,'check_stop_unit',return_value=True),patch.object(ex,'affected_services',return_value={'agent.service':'active'}),patch.object(ex,'load_secrets'),patch.object(ex,'ROOT',str(self.root)),patch.object(ex,'LAYOUT',{'hysteria-agent':(str(self.binary),'agent.service','hysteria')}),patch.object(ex,'inventory',return_value=self.plan['inventory']),patch.object(life,'private_directory',side_effect=directory),patch.object(life,'registry',return_value=self.registry),patch.object(life,'save',side_effect=lambda value:None),patch.object(ex,'probe',side_effect=probe),patch('fcntl.flock'),patch.object(ex,'run',side_effect=lambda directory,args,label:self.commands.append(args))]:
            item.start();self.addCleanup(item.stop)
    def state(self):return json.loads((self.work/'state.json').read_text())
    def test_resume_legacy_awg_restore(self):
        unit = 'awg-quick@awg0.service'
        self.plan['components'][0]['installed']['component'] = 'amnezia-agent'
        self.plan['order'][0]['component'] = 'amnezia-agent'
        ex.save(str(self.work/'plan.json'), self.plan)
        state = self.state()
        state.update(state='resuming', current_action='restore/' + unit,
                     completed=['prepare','register-procedures','plan/0','reload','start/agent.service'],
                     services_before={'agent.service':'active',unit:'active'}, stop_units=['agent.service'])
        ex.save(str(self.work/'state.json'), state)
        self.binary.write_bytes((self.work/'assets/agent').read_bytes())
        with patch.dict(ex.LAYOUT, {'amnezia-agent':ex.LAYOUT['hysteria-agent']}), \
             patch.object(ex,'AWG_REPAIR','repair',create=True), \
             patch.object(ex,'replace_binary',side_effect=AssertionError('replayed replacement')):
            ex.execute(str(self.work))
        self.assertLess(self.commands.index(['bash','-eu','-c','repair']),
                        self.commands.index(['systemctl','start',unit]))
        self.assertEqual(self.state()['state'],'awaiting_confirmation')

    def test_repair_awg_hooks(self):
        boot = self.root/'awg0.conf'
        migration = (Path(__file__).parent/'migrations/amnezia-agent/20261214T084524Z-pre-repair-awg-hooks.sh').read_text()
        migration = migration.replace('/etc/amnezia/amneziawg/awg0.conf',str(boot))
        env = dict(os.environ,PATH=str(self.root)+os.pathsep+os.environ['PATH'])
        for name in ['ufw','iptables','ip6tables']:
            tool = self.root/name
            tool.write_text('#!/bin/sh\necho Status: active\n')
            tool.chmod(0o700)
        def run():
            return subprocess.run(['bash','-eu','-c',migration],env=env,capture_output=True)
        start = '[Interface]\nAddress = 10.8.1.1/24\nAddress = fd60:ead0:e095:b1b::a08:101/64\nMTU = 1376\n'
        end = 'ListenPort = 443\nPrivateKey = canary\n[Peer]\nPublicKey = keep\n'
        prefix = 'PostUp = for d in /proc/sys/net/ipv6/conf/*; do case "$d" in */all|*/default|*/lo) continue;; esac; if [ "$(cat "$d/accept_ra")" = 1 ] '
        tail = ' [ "$(cat "$d/forwarding")" = 0 ]; then printf 2 > "$d/accept_ra"; fi; done; sysctl -w net.ipv6.conf.all.forwarding=1 >/dev/null; sysctl -w net.ipv6.conf.awg0.accept_ra=0 >/dev/null; echo keep\nPostDown = echo keep\n'
        for broken in [prefix+'[Interface]\n[Interface]\n'+tail,prefix+'[Interface]\n']:
            boot.write_text(start+broken+end)
            boot.chmod(0o600)
            result=run()
            self.assertEqual(result.returncode,0,result.stderr)
            self.assertNotIn(b'canary',result.stdout+result.stderr)
            fixed=boot.read_text()
            self.assertTrue(fixed.startswith(start+prefix+'&&'))
            self.assertTrue(fixed.endswith(end))
            if broken.endswith(tail):
                self.assertEqual(fixed,start+prefix+'&&'+tail+end)
            else:
                self.assertIn('ip6tables -w 5 -t nat -D POSTROUTING -s fd60:ead0:e095:b1b::/64',fixed)
            before=boot.stat()
            self.assertEqual(run().returncode,0)
            self.assertEqual(boot.stat().st_ino,before.st_ino)
            self.assertEqual(boot.read_text(),fixed)
        (self.root/'ip6tables').write_text('#!/bin/sh\nexit 1\n')
        original=start+prefix+'[Interface]\n'+end
        boot.write_text(original)
        self.assertNotEqual(run().returncode,0)
        self.assertEqual(boot.read_text(),original)

    def test_awg_migration_idempotent(self):
        script = (Path(__file__).parent/'migrations/amnezia-agent/20261214T030942Z-pre-remove-empty-awg-instructions.sh').read_text()
        paths = [self.root/'boot.conf', self.root/'snapshot.conf']
        data = b'[Interface]\r\nI1 = <r 3>\r\n# I2 =\r\nPostUp = echo I3=\r\n[Peer]\nPublicKey = canary\n'
        for path, source in zip(paths, ['/etc/amnezia/amneziawg/awg0.conf','/var/lib/lazgate-amnezia-agent/awg/awg0.conf']):
            script = script.replace(source, str(path))
            path.write_bytes(data.replace(b'# I2', b'I2= \r\nI3 =\n I4 =\t\nI5=\n# I2'))
            path.chmod(0o600)
        def run():
            return subprocess.run(['bash','-eu','-c',script], capture_output=True)
        for _ in range(2):
            result = run()
            self.assertEqual(result.returncode,0,result.stderr)
            self.assertNotIn(b'canary',result.stdout+result.stderr)
            for path in paths:
                self.assertEqual(path.read_bytes(),data)
                self.assertEqual(path.stat().st_mode & 0o777,0o600)
        paths[1].unlink()
        paths[1].symlink_to(paths[0])
        self.assertNotEqual(run().returncode,0)

    def test_explicit_resume_skips_completed_stops_replacement_and_inventory(self):
        def fail_start(directory,args,label):
            self.commands.append(args)
            if args[:2] == ['systemctl','start']:
                raise RuntimeError('start interrupted')
        with patch.object(ex,'run',side_effect=fail_start):
            with self.assertRaises(RuntimeError): ex.execute(str(self.work))
        self.assertIn('plan/0',self.state()['completed'])
        self.assertEqual(self.state()['state'],'failed')
        before=list(self.commands)
        state=self.state();state['state']='resuming';ex.save(str(self.work/'state.json'),state)
        with patch.object(ex,'inventory',side_effect=AssertionError('global inventory replayed')), patch.object(ex,'replace_binary',side_effect=AssertionError('completed replacement replayed')):
            ex.execute(str(self.work))
        resumed=self.commands[len(before):]
        self.assertNotIn(['systemctl','stop','agent.service'],resumed)
        self.assertEqual(self.state()['state'],'awaiting_confirmation')
        self.assertEqual(self.state()['services_before'],{'agent.service':'active'})

    def test_replacement_lost_result_does_not_replace_already_matching_binary(self):
        source=str(self.work/'assets/agent')
        self.binary.write_bytes(Path(source).read_bytes())
        with patch.object(ex,'filesystem_action',side_effect=AssertionError('matching binary replaced')):
            ex.replace_binary(str(self.work),source,str(self.binary))

    def test_resume_rejects_legacy_cursor_and_duplicate_attempt_does_not_launch(self):
        identity=self.plan['id'];attempt='22222222-2222-4222-8222-222222222222'
        with self.assertRaisesRegex(RuntimeError,'Legacy release checkpoint'):
            ex.resume(str(self.work),identity,attempt)
        state=self.state();state.update(checkpoint_version=2,attempt=attempt,state='failed')
        ex.save(str(self.work/'state.json'),state)
        with patch.object(ex.subprocess,'run',side_effect=AssertionError('duplicate launched')):
            ex.resume(str(self.work),identity,attempt)
        self.assertEqual(self.state()['state'],'failed')

    def test_resume_systemd_unavailable_then_accepts_observer_once(self):
        identity = self.plan['id']
        old, attempt = '11111111-1111-4111-8111-111111111111', '22222222-2222-4222-8222-222222222222'
        state = self.state() | dict(checkpoint_version=2, attempt=old, state='failed')
        ex.save(str(self.work/'state.json'), state)
        down = SimpleNamespace(returncode=1, stdout='')
        running = SimpleNamespace(returncode=0, stdout='LoadState=loaded\nActiveState=active\nJob=0')
        with patch.object(ex.subprocess, 'run', side_effect=[down, running]) as systemctl:
            with self.assertRaisesRegex(RuntimeError, 'ownership'):
                ex.resume(str(self.work), identity, attempt)
            self.assertEqual(self.state(), state)
            ex.resume(str(self.work), identity, attempt)
            self.assertEqual(self.state()['observer_attempt'], attempt)
            ex.resume(str(self.work), identity, attempt)
            with self.assertRaisesRegex(RuntimeError, "Stale release attempt"):
                ex.resume(str(self.work), identity, old)
            self.assertEqual(systemctl.call_count, 2)

    def test_resume_repairs_missing_executor_files_before_start(self):
        identity=self.plan['id']; attempt='22222222-2222-4222-8222-222222222222'
        state=self.state(); state.update(checkpoint_version=2,state='failed',base='fixture')
        ex.save(str(self.work/'state.json'),state)
        ex.save(str(self.root/'update-block.json'),dict(operation_id=identity))
        def command(args, **kwargs):
            if args[0]=='systemd-run':
                self.assertEqual((self.work/'executor.py').read_text(),'executor fixture')
                self.assertEqual((self.work/'lifecycle.py').read_text(),'lifecycle fixture')
            return SimpleNamespace(returncode=0,stdout='LoadState=not-found\n')
        with patch.object(ex,'EXECUTOR_SOURCE','executor fixture',create=True), patch.object(ex,'LIFECYCLE_SOURCE','lifecycle fixture',create=True), patch.object(ex,'download_assets'), patch.object(ex.subprocess,'run',side_effect=command):
            ex.resume(str(self.work),identity,attempt)
        self.assertEqual(self.state()['state'],'resuming')

    def test_resume_reclaims_unpublished_block_and_records_download_failure(self):
        identity = self.plan['id']
        attempt = '22222222-2222-4222-8222-222222222222'
        state = self.state() | dict(checkpoint_version=2, base='https://mirror.test/download/v1', state='interrupted')
        ex.save(str(self.work/'state.json'), state)
        for name in ('executor.py', 'lifecycle.py'):
            (self.work/name).write_text('fixture')
        def unavailable(*args):
            self.assertEqual(self.state()['attempt'], attempt)
            self.assertEqual(ex.read(str(self.root/'update-block.json'))['operation_id'], identity)
            raise RuntimeError('mirror unavailable')
        with patch.object(ex.subprocess, 'run', return_value=SimpleNamespace(returncode=0, stdout='LoadState=not-found')), patch.object(ex, 'download_assets', side_effect=unavailable) as download:
            with self.assertRaisesRegex(RuntimeError, 'mirror unavailable'):
                ex.resume(str(self.work), identity, attempt)
            ex.resume(str(self.work), identity, attempt)
            download.assert_called_once()
        self.assertEqual(self.state()['observer_attempt'], attempt)
        self.assertEqual(self.state()['state'], 'failed')
        self.assertIn('mirror unavailable', self.state()['error'])

    def test_stop_is_repeated_before_pending_replacement(self):
        with patch.object(ex,'replace_binary',side_effect=RuntimeError('interrupted')):
            with self.assertRaisesRegex(RuntimeError,'interrupted'):
                ex.execute(str(self.work))
        self.assertIn('stop/agent.service', self.state()['completed'])
        ex.save(str(self.work/'state.json'),self.state() | {'state':'resuming'})
        self.commands.clear()
        replace = ex.replace_binary
        def require_stop(*args):
            self.assertIn(['systemctl','stop','agent.service'],self.commands)
            replace(*args)
        with patch.object(ex,'replace_binary',side_effect=require_stop):
            ex.execute(str(self.work))
        self.assertEqual(self.state()['completed'].count('stop/agent.service'),1)

    def test_resume_restarts_and_verifies_primary_and_dependent_after_readiness_failure(self):
        before={'agent.service':'active','dependent.service':'active'}
        def fail_readiness(directory,args,label):
            if label=='local readiness':
                raise RuntimeError('service down')
        with patch.object(ex,'affected_services',return_value=before), patch.object(ex,'run',side_effect=fail_readiness):
            with self.assertRaisesRegex(RuntimeError,'service down'):
                ex.execute(str(self.work))
        self.assertIn('restore/dependent.service',self.state()['completed'])
        ex.save(str(self.work/'state.json'),self.state() | {'state':'resuming'})
        ex.execute(str(self.work))
        for unit in before:
            self.assertIn(['systemctl','start',unit],self.commands)
            self.assertIn(['systemctl','is-active','--quiet',unit],self.commands)

    def test_inventory_fields_cannot_be_forged_with_a_copied_fingerprint(self):
        expected = self.plan['inventory'] | {'components':[{'component':'hysteria-agent','version':'1.0.0'}]}
        forged = expected | {'components':[{'component':'hysteria-agent','version':'0.1.0'}]}
        self.assertFalse(ex.same_inventory(expected,forged))
        self.assertTrue(ex.same_inventory(expected,expected | {'blocked':''}))
    def test_checksum_failure_precedes_service_stops(self):
        (self.work/'assets/agent').write_bytes(b'corrupted')
        with patch.object(ex.subprocess,'run',return_value=SimpleNamespace(stdout='inactive')):
            with self.assertRaises(RuntimeError):ex.execute(str(self.work))
        self.assertEqual(self.commands,[])
        self.assertEqual(self.binary.read_bytes(),b'old-binary')
        self.assertEqual(self.state()['state'],'failed')
    def test_complete_plan_preserves_secrets_and_prunes_only_after_confirmation(self):
        ex.execute(str(self.work))
        self.assertEqual(self.state()['state'],'awaiting_confirmation')
        self.assertEqual(self.config.read_text(),'private-key-canary')
        self.assertTrue((self.root/'uninstallers/hysteria/1.0.0.sh').exists())
        self.assertTrue((self.root/'uninstallers/hysteria/1.1.0.sh').exists())
        self.assertEqual(self.state()['components']['hysteria-agent']['successful_release'],'v1.0.0')
        with self.assertRaises(RuntimeError):ex.execute(str(self.work))
        ex.confirm(str(self.work));ex.confirm(str(self.work))
        self.assertEqual(self.state()['state'],'success')
        self.assertFalse((self.root/'uninstallers/hysteria/1.0.0.sh').exists())
        self.assertEqual(self.registry['components']['hysteria']['versions'],{'1.1.0':self.artifacts['procedure']['sha256']})
    def test_active_dependents_are_restored_and_inactive_ones_stay_stopped(self):
        before = {'agent.service':'active', 'awg-quick@awg0.service':'active', 'laz-masque.service':'active', 'idle.service':'inactive'}
        with patch.object(ex,'affected_services',return_value=before):
            ex.execute(str(self.work))
        self.assertEqual(self.state()['services_before'],before)
        for unit in ('awg-quick@awg0.service','laz-masque.service'):
            self.assertIn(['systemctl','start',unit],self.commands)
            self.assertIn(['systemctl','is-active','--quiet',unit],self.commands)
        self.assertNotIn(['systemctl','start','idle.service'],self.commands)
        self.assertLess(self.commands.index(['systemctl','start','agent.service']),self.commands.index(['systemctl','start','laz-masque.service']))

    def check_optional_service_restoration(self, previous):
        optional = ['lazgate-cascade-utils.timer', 'lazgate-cascade-utils.service']
        units = optional + ['agent.service']
        before = {unit:previous for unit in optional} | {'agent.service':'active'}
        with patch.object(ex,'stop_units',return_value=units),patch.object(ex,'affected_services',return_value=before):
            ex.execute(str(self.work))
        self.assertEqual(self.state()['state'],'awaiting_confirmation')
        self.assertEqual(self.state()['services_before'],before)
        self.assertIn(['systemctl','start','agent.service'],self.commands)
        for unit in optional:
            self.assertIn(['systemctl','stop',unit],self.commands)
            self.assertEqual(['systemctl','start',unit] in self.commands,previous == 'active')

    def test_inactive_legacy_timer_and_refresh_service_stay_stopped(self):
        self.check_optional_service_restoration('inactive')

    def test_active_legacy_timer_and_refresh_service_are_restored(self):
        self.check_optional_service_restoration('active')

    def test_failure_after_prepare_keeps_both_procedures(self):
        with patch.object(ex,'run',side_effect=lambda directory,args,label: (_ for _ in ()).throw(RuntimeError('stop failed')) if args[:2]==['systemctl','stop'] else None),patch.object(ex.subprocess,'run',return_value=SimpleNamespace(stdout='inactive')):
            with self.assertRaises(RuntimeError):ex.execute(str(self.work))
        self.assertEqual(self.state()['state'],'failed')
        self.assertTrue((self.root/'uninstallers/hysteria/1.0.0.sh').exists())
        self.assertTrue((self.root/'uninstallers/hysteria/1.1.0.sh').exists())
        self.assertEqual(self.binary.read_bytes(),b'old-binary')

class ServiceLifecycle(unittest.TestCase):
    def test_release_does_not_require_obsolete_timer(self):
        builder = shared.load('update_release_builder',shared.ROOT/'deploy/build-update-release.py')
        self.assertNotIn('lazgate-cascade-utils.timer',builder.STOPS['cascade'])

    def test_missing_optional_cascade_units_are_not_required(self):
        selected = {'cascade':{'target':{'stops':['lazgate-cascade-utils.service','lazgate-cascade-routing.service']}}}
        def probe(args):
            if args[3] == 'FragmentPath':
                return '/routing.service' if args[-1] == 'lazgate-cascade-routing.service' else ''
            return ''
        with patch.object(ex,'probe',side_effect=probe),patch.object(life,'safe'),patch.object(ex.os,'stat',return_value=SimpleNamespace(st_uid=0,st_mode=0o644)):
            self.assertEqual(ex.stop_units(selected),['lazgate-cascade-routing.service'])
        with patch.object(ex,'probe',return_value=''):
            with self.assertRaises((RuntimeError,FileNotFoundError)):
                ex.check_stop_unit('lazgate-cascade-routing.service')

    def test_legacy_timer_is_stopped_when_present(self):
        selected = {'cascade':{'target':{'stops':['lazgate-cascade-utils.service','lazgate-cascade-routing.service']}}}
        with patch.object(ex,'check_stop_unit',return_value=True):
            self.assertEqual(ex.stop_units(selected),['lazgate-cascade-utils.timer','lazgate-cascade-utils.service','lazgate-cascade-routing.service'])

    def test_transitive_stop_dependencies_are_captured_once(self):
        states = {'routing.service':'active','awg-quick@awg0.service':'active','laz-masque.service':'active','idle.service':'inactive'}
        edges = {('routing.service','RequiredBy'):'awg-quick@awg0.service laz-masque.service',('laz-masque.service','BoundBy'):'idle.service',('idle.service','ConsistsOf'):'routing.service'}
        def probe(args):
            return states[args[-1]] if args[3] == 'ActiveState' else edges.get((args[-1],args[3]),'')
        with patch.object(ex,'probe',side_effect=probe):
            self.assertEqual(ex.affected_services(['routing.service']),states)

    def test_cascade_routing_requires_live_default_for_each_enabled_family(self):
        rule = '10123: from all fwmark 0x20000000/0x20000000 lookup 51823'
        fallback = 'unreachable default metric 32760'
        route = 'default dev lz-awg-out metric 10'
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root/'ip').write_text('''#!/bin/sh
case "$*" in
 "-4 rule show"|"-6 rule show") echo "$RULE" ;;
 "-4 route show table 51823 default") echo "$ROUTE4" ;;
 "-6 route show table 51823 default") echo "$ROUTE6" ;;
 *) exit 2 ;;
esac
''')
            (root/'iptables').write_text('#!/bin/sh\nexit "$IPTABLES_EXIT"\n')
            (root/'ip6tables').symlink_to('iptables')
            for name in ('ip', 'iptables'):
                (root/name).chmod(0o755)
            for families, v4, v6, good_rule, firewall, success in [
                    (['4'], route, '', True, 0, True),
                    (['4','6'], route, route, True, 0, True),
                    (['4'], '', '', True, 0, False),
                    (['4','6'], route, '', True, 0, False),
                    (['4'], route + ' linkdown', '', True, 0, False),
                    (['4'], 'default dev eth0', '', True, 0, False),
                    (['4'], route, '', False, 0, False),
                    (['4'], route, '', True, 1, False)]:
                with self.subTest(families=families, v4=v4, v6=v6, good_rule=good_rule, firewall=firewall):
                    env = os.environ | dict(PATH=directory+os.pathsep+os.environ['PATH'],
                                            RULE=rule if good_rule else 'lookup 123', IPTABLES_EXIT=str(firewall),
                                            ROUTE4=v4+'\n'+fallback, ROUTE6=v6+'\n'+fallback)
                    result = subprocess.run(['bash','-c',ex.ROUTING_CHECK,'cascade-readiness',*families[1:]],
                                            env=env, capture_output=True)
                    self.assertEqual(result.returncode == 0, success, result.stderr)

class StreamingOutput(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name).resolve()
        self.state_path=self.root/'state.json'
        self.state_path.write_text(json.dumps({'actions':[]}))
        item=patch.object(life,'private_directory',side_effect=lambda path:Path(path).mkdir(parents=True,exist_ok=True))
        item.start();self.addCleanup(item.stop)

    def state(self):
        with ex.journal_db(str(self.root)) as db:
            row=db.execute('SELECT payload FROM events ORDER BY seq DESC LIMIT 1').fetchone()
        return json.loads(row[0])['action'] if row else {}

    def test_systemd_failure_reports_only_this_attempt(self):
        process=Mock()
        process.stdout.read1.side_effect=[b'job failed\n',b'']
        process.wait.return_value=1
        log=b"Line unrecognized: `I2='\nsyntax error: unexpected end of file\nPrivateKey = test-canary\n"
        with patch.object(ex.subprocess,'Popen',return_value=process), patch.object(ex.subprocess,'check_output',return_value=log) as query:
            with self.assertRaisesRegex(RuntimeError,'unexpected end of file'):
                ex.run(str(self.root),['systemctl','start','awg-quick@awg0.service'],'restore')
        state=self.state()
        self.assertEqual(state['exit_code'],1)
        self.assertIn('I2=',state['output'])
        self.assertNotIn('test-canary',state['output'])
        args=query.call_args.args[0]
        self.assertEqual(args[args.index('--unit')+1],'awg-quick@awg0.service')
        self.assertEqual(args[args.index('--since')+1],'@%.3f' % (state['started_at_ms']/1000))
        self.assertIn('--until',args)
        with patch.object(ex.subprocess,'check_output',side_effect=FileNotFoundError):
            self.assertEqual(ex.service_diagnostic(['systemctl','restart','test.service'],0),'')

    def test_split_secret_is_masked_in_every_snapshot_and_exit_code_preserved(self):
        chunks=iter([b'diagnostic: canary-',b'value\n',b'token=hidden\n',b''])
        snapshots=[]
        def read(size):
            snapshots.append(self.state())
            return next(chunks)
        process=Mock()
        process.stdout.read1.side_effect=read
        process.wait.return_value=17
        with patch.object(ex,'EXECUTION_SECRETS',['canary-value']),patch.object(ex.os,'killpg'),patch.object(ex.subprocess,'Popen',return_value=process):
            with self.assertRaisesRegex(RuntimeError,'exit 17'):
                ex.run(str(self.root),['command'],'fixture')
        self.assertIn('diagnostic:',snapshots[1]['output'])
        self.assertEqual(snapshots[1]['state'],'running')
        for snapshot in snapshots:
            self.assertNotIn('canary-',snapshot.get('output',''))
            self.assertNotIn('hidden',snapshot.get('output',''))
        self.assertEqual(self.state()['exit_code'],17)
        self.assertEqual(self.state()['state'],'failed')

    def full_output(self):
        with ex.journal_db(str(self.root)) as db:
            return ''.join(json.loads(row[0])['output'] for row in db.execute('SELECT payload FROM events ORDER BY seq'))

    def test_launch_errors_finish_action_without_inventing_exit_code(self):
        for error in (FileNotFoundError(2,'missing executable'),PermissionError(13,'permission denied')):
            with self.subTest(error=type(error).__name__),patch.object(ex.subprocess,'Popen',side_effect=error):
                with self.assertRaises(type(error)) as raised:
                    ex.run(str(self.root),['command'],'fixture')
            self.assertIs(raised.exception,error)
            action=self.state()
            self.assertEqual(action['state'],'failed')
            self.assertGreaterEqual(action['finished_at_ms'],action['started_at_ms'])
            self.assertNotIn('exit_code',action)
            self.assertIn(type(error).__name__,action['output'])
            self.assertIn(str(error),self.full_output())

    def test_read_errors_preserve_output_and_only_include_observed_exit_code(self):
        for code in (None,17):
            with self.subTest(code=code):
                error=OSError('read failed canary-value')
                process=Mock()
                process.stdout.read1.side_effect=[b'diagnostic before failure\n',error]
                process.pid=12345
                process.poll.return_value=code
                # A second cleanup failure must not replace the reader error.
                process.stdout.close.side_effect=OSError('close also failed')
                with patch.object(ex,'EXECUTION_SECRETS',['canary-value']),patch.object(ex.os,'killpg'),patch.object(ex.subprocess,'Popen',return_value=process):
                    with self.assertRaises(OSError) as raised:
                        ex.run(str(self.root),['command'],'fixture')
                self.assertIs(raised.exception,error)
                action=self.state()
                self.assertEqual(action['state'],'failed')
                self.assertIn('finished_at_ms',action)
                self.assertIn('diagnostic before failure',action['output'])
                self.assertIn('read failed',action['output'])
                self.assertNotIn('canary-value',action['output'])
                if code is None:self.assertNotIn('exit_code',action)
                else:self.assertEqual(action['exit_code'],code)
                self.assertIn('diagnostic before failure',self.full_output())
                self.assertNotIn('canary-value',self.full_output())
                self.assertNotIn(b'canary-value',(self.root/'journal.sqlite').read_bytes())
                ex.journal_interrupted(str(self.root))
                self.assertEqual(self.state(),action)

    def test_log_write_failure_stops_the_process_group(self):
        changed = self.root / 'late-mutation'
        pidfile = self.root / 'child-pid'
        original = ex.journal_emit
        def emit(directory, action, output=''):
            if output and action['state'] == 'running':
                raise OSError('journal write failed')
            original(directory, action, output)
        program = '(sleep 1; touch "$1") & echo $! > "$2"; echo ready; wait'
        with patch.object(ex, 'journal_emit', side_effect=emit), patch.object(ex.subprocess, 'Popen', wraps=subprocess.Popen) as popen:
            real_popen = popen._mock_wraps
            # The worker inherits fd 7 from the host lock in production.
            popen.side_effect = lambda *a, **kw: real_popen(*a, **(kw | {'pass_fds': ()}))
            with self.assertRaisesRegex(OSError, 'journal write failed'):
                ex.run(str(self.root), ['sh','-c',program,'test',str(changed),str(pidfile)], 'failure')
        if sys.platform == 'linux':
            with self.assertRaises(ProcessLookupError):
                os.kill(int(pidfile.read_text()), 0)
        self.assertFalse(changed.exists())

    def test_wait_failure_still_finishes_the_action(self):
        process=Mock()
        process.stdout.read1.side_effect=[b'diagnostic\n',b'']
        process.wait.side_effect=OSError('wait failed')
        process.pid=12345
        process.poll.return_value=None
        with patch.object(ex.os,'killpg'),patch.object(ex.subprocess,'Popen',return_value=process):
            with self.assertRaisesRegex(OSError,'wait failed'):
                ex.run(str(self.root),['command'],'fixture')
        self.assertEqual(self.state()['state'],'failed')
        self.assertIn('wait failed',self.full_output())
        self.assertNotIn('exit_code',self.state())

    def test_close_failure_records_actual_code_and_executor_failure(self):
        process=Mock()
        process.stdout.read1.side_effect=[b'diagnostic\n',b'']
        process.wait.return_value=0
        process.stdout.close.side_effect=OSError('close failed')
        with patch.object(ex.os,'killpg'),patch.object(ex.subprocess,'Popen',return_value=process):
            with self.assertRaisesRegex(OSError,'close failed'):
                ex.run(str(self.root),['command'],'fixture')
        self.assertEqual(self.state()['state'],'failed')
        self.assertEqual(self.state()['exit_code'],0)
        self.assertIn('close failed',self.full_output())

    def test_retention_boundary_does_not_publish_partial_secret(self):
        process=Mock()
        prefix=b'x'*(ex.OUTPUT_LIMIT-len(b'canary-'))
        process.stdout.read1.side_effect=[prefix+b'canary-',b'value',b'']
        process.wait.return_value=0
        with patch.object(ex,'EXECUTION_SECRETS',['canary-value']),patch.object(ex.os,'killpg'),patch.object(ex.subprocess,'Popen',return_value=process):
            ex.run(str(self.root),['command'],'fixture')
        self.assertNotIn('canary-',self.state()['output'])
        self.assertFalse(self.state()['truncated'])
        self.assertLessEqual(len(self.state()['output'].encode()),2*ex.OUTPUT_LIMIT)

    def test_bounded_output_and_truncation_at_exact_limit(self):
        for size in (0,5999,6000,6001,11999,12000,12001,20000):
            with self.subTest(size=size):
                raw=(b'begin:'+b'x'*size+b':final error')[:size]
                process=Mock()
                process.stdout.read1.side_effect=[raw[i:i+4096] for i in range(0,len(raw),4096)]+[b'']
                process.wait.return_value=0
                with patch.object(ex.os,'killpg'),patch.object(ex.subprocess,'Popen',return_value=process):
                    ex.run(str(self.root),['command'],'fixture')
                expected=raw.decode() if size <= 12000 else raw[:6000].decode()+ex.OUTPUT_OMITTED+raw[-6000:].decode()
                self.assertEqual(self.state()['output'],expected)
                self.assertEqual(self.state()['truncated'],size > 12000)

    def test_tail_keeps_updating_while_command_runs(self):
        capture=ex.OutputCapture()
        capture.append(b'initial diagnostic\n'+b'x'*15000)
        capture.append(b'latest diagnostic')
        self.assertTrue(capture.snapshot()['output'].startswith('initial diagnostic'))
        self.assertTrue(capture.snapshot()['output'].endswith('latest diagnostic'))
        capture.append(b'final error')
        self.assertTrue(capture.snapshot()['output'].endswith('final error'))

    def test_tail_boundaries_mask_secrets_and_remember_sensitive_labels(self):
        with patch.object(ex,'EXECUTION_SECRETS',['canary-value']):
            capture=ex.OutputCapture()
            capture.append(b'x'*18000+b'canary-value'+b'y'*5995)
            self.assertNotIn('value',capture.snapshot()['output'])
            capture.append(b'token=hidden'+b'z'*15000)
            self.assertEqual(capture.snapshot()['output'],'[sensitive command output omitted]')

    def test_multibyte_output_stays_valid_at_both_boundaries(self):
        capture=ex.OutputCapture()
        raw=('Ж🙂'*3000).encode()
        for offset in range(0,len(raw),4096):
            capture.append(raw[offset:offset+4096])
        output=capture.snapshot()['output']
        self.assertNotIn('�',output)
        self.assertLessEqual(len(output.encode()),12000+len(ex.OUTPUT_OMITTED))

    def test_output_survives_executor_kill_before_command_finishes(self):
        # Run the real pipe reader and atomic writer in a disposable process
        # group; kill both executor and sleeping command after observing output.
        worker = r"""
import os, sys
from pathlib import Path
sys.path.insert(0,sys.argv[1])
import test_update_migrations as shared
shared.life.private_directory=lambda path:Path(path).mkdir(parents=True,exist_ok=True)
fd=os.open(os.devnull,os.O_RDONLY)
os.dup2(fd,7)
popen=shared.executor.subprocess.Popen
def record_child(*args, **kwargs):
    child=popen(*args, **kwargs)
    Path(sys.argv[2], 'child-group').write_text(str(child.pid))
    return child
shared.executor.subprocess.Popen=record_child
shared.executor.run(sys.argv[2],[sys.executable,'-c',"import os,time; os.write(1,b'live stdout\\n'+b'x'*15000); os.write(2,b'live stderr'); time.sleep(60)"],'fixture')
"""
        process=subprocess.Popen([sys.executable,'-c',worker,str(shared.ROOT/'deploy'),str(self.root)],start_new_session=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE)
        try:
            deadline=time.monotonic()+10
            while time.monotonic()<deadline:
                action=self.state()
                if 'live stderr' in action.get('output',''):
                    break
                if process.poll() is not None:
                    self.fail(process.communicate()[1].decode())
                time.sleep(0.02)
            else:
                self.fail('output was not persisted while command was running')
            self.assertIsNone(process.poll())
            self.assertEqual(self.state()['state'],'running')
            self.assertNotIn('exit_code',self.state())
        finally:
            if process.poll() is None:
                os.killpg(process.pid,signal.SIGKILL)
            child_group = self.root / 'child-group'
            if child_group.exists():
                try: os.killpg(int(child_group.read_text()),signal.SIGKILL)
                except ProcessLookupError: pass
            process.communicate(timeout=5)
        self.assertIn('live stdout',self.state()['output'])
        self.assertIn('live stderr',self.state()['output'])
        self.assertIn(ex.OUTPUT_OMITTED,self.state()['output'])
        self.assertTrue(self.state()['truncated'])

if __name__=='__main__':unittest.main()

class PreparationObservation(unittest.TestCase):
    def test_missing_launch_is_not_an_endless_observation_error(self):
        import io
        import uuid
        from contextlib import nullcontext, redirect_stdout
        for lock, expected in ((nullcontext(), 'not_started'), (BlockingIOError(), 'starting')):
            output = io.StringIO()
            kwargs = {'side_effect': lock} if isinstance(lock, Exception) else {'return_value': lock}
            with patch.object(ex.os, 'geteuid', return_value=0), patch.object(ex.os.path, 'exists', return_value=False), patch.object(life, 'locked', **kwargs), patch.object(life, 'recover_update_preparations'), patch.object(ex.sys, 'argv', ['executor', 'observe', str(uuid.uuid4())]), redirect_stdout(output):
                ex.main()
            self.assertEqual(json.loads(output.getvalue())['state'], expected)

    def test_live_preparation_lock_prevents_false_interruption(self):
        with patch.object(ex,'read',return_value={'state':'prepared'}),patch.object(life,'locked',side_effect=BlockingIOError),patch.object(ex.subprocess,'run') as command,patch.object(ex,'save') as save:
            self.assertEqual(ex.observe_executor('/fixture','id')['state'],'prepared')
            command.assert_not_called();save.assert_not_called()

    def test_pending_systemd_job_and_unknown_state_are_not_interrupted(self):
        from contextlib import nullcontext
        for status in ('LoadState=loaded\nActiveState=inactive\nJob=42 /job/42\n','LoadState=loaded\nActiveState=activating\nJob=0\n'):
            with patch.object(ex,'read',return_value={'state':'prepared'}),patch.object(life,'locked',return_value=nullcontext()),patch.object(ex.subprocess,'run',return_value=SimpleNamespace(stdout=status,returncode=0)),patch.object(ex,'save') as save:
                self.assertEqual(ex.observe_executor('/fixture','id')['state'],'prepared');save.assert_not_called()
        with patch.object(ex,'read',return_value={'state':'prepared'}),patch.object(life,'locked',return_value=nullcontext()),patch.object(ex.subprocess,'run',return_value=SimpleNamespace(stdout='',returncode=1)),patch.object(ex,'save') as save:
            with self.assertRaises(RuntimeError):ex.observe_executor('/fixture','id')
            save.assert_not_called()

    def test_dead_preparation_is_interrupted_after_lock_is_released(self):
        from contextlib import nullcontext
        with patch.object(ex,'read',return_value={'state':'prepared'}),patch.object(life,'locked',return_value=nullcontext()),patch.object(ex.subprocess,'run',return_value=SimpleNamespace(stdout='LoadState=not-found\n',returncode=0)),patch.object(ex,'save') as save,patch.object(ex,'journal_interrupted') as journal:
            self.assertEqual(ex.observe_executor('/fixture','id')['state'],'interrupted')
            journal.assert_called_once_with('/fixture');save.assert_called_once()

class PanelVersion(unittest.TestCase):
    setUp = Executor.setUp
    state = Executor.state

    def prepare(self, component='lazgate'):
        self.marker = self.root / 'version'
        self.marker.write_text('v1.0.0\n')
        p = patch.object(ex, 'PANEL_VERSION', str(self.marker))
        p.start()
        self.addCleanup(p.stop)
        self.plan['components'] = [{'installed': {'component': component}, 'target': {'version': 'v1.1.0'}}]
        (self.work / 'plan.json').write_text(json.dumps(self.plan))
        state = {'state': 'awaiting_confirmation', 'components': {component: {}}}
        (self.work / 'state.json').write_text(json.dumps(state))

    def test_failed_replace_and_repeated_confirmation(self):
        self.prepare()
        replace = os.replace
        def fail_marker(src, dst):
            if dst == str(self.marker):
                raise OSError('marker write failed')
            return replace(src, dst)
        with patch.object(os, 'replace', side_effect=fail_marker):
            with self.assertRaisesRegex(OSError, 'marker write failed'):
                ex.confirm(str(self.work))
        self.assertEqual(self.state()['state'], 'awaiting_confirmation')
        self.assertEqual(self.marker.read_text(), 'v1.0.0\n')
        self.assertFalse(list(self.root.glob('.version-*')))
        ex.confirm(str(self.work))
        self.assertEqual(self.state()['state'], 'success')
        self.assertEqual(self.marker.read_text(), 'v1.1.0\n')
        self.assertEqual(self.marker.stat().st_mode & 0o777, 0o600)
        inode = self.marker.stat().st_ino
        ex.confirm(str(self.work))
        self.assertEqual(self.marker.stat().st_ino, inode)

    def test_retry_after_version_written_before_success_saved(self):
        self.prepare()
        save = ex.save
        def fail_success(path, state):
            if state.get('state') == 'success':
                raise OSError('receipt write failed')
            return save(path, state)
        with patch.object(ex, 'save', side_effect=fail_success):
            with self.assertRaisesRegex(OSError, 'receipt write failed'):
                ex.confirm(str(self.work))
        self.assertEqual(self.state()['state'], 'awaiting_confirmation')
        self.assertEqual(self.marker.read_text(), 'v1.1.0\n')
        ex.confirm(str(self.work))
        self.assertEqual(self.state()['state'], 'success')
        self.assertEqual(self.marker.read_text(), 'v1.1.0\n')

    def test_missing_marker_and_symlink(self):
        self.prepare()
        self.marker.unlink()
        self.marker.symlink_to(self.binary)
        with self.assertRaisesRegex(RuntimeError, 'symlink'):
            ex.confirm(str(self.work))
        self.assertEqual(self.binary.read_bytes(), b'old-binary')
        self.marker.unlink()
        ex.confirm(str(self.work))
        self.assertEqual(self.marker.read_bytes(), b'v1.1.0\n')

    def test_agent_confirmation_does_not_change_panel_version(self):
        self.prepare('shoes-agent')
        ex.confirm(str(self.work))
        self.assertEqual(self.marker.read_text(), 'v1.0.0\n')


class UpdaterReplacement(unittest.TestCase):
    setUp = Executor.setUp
    state = Executor.state
    def test_helper_is_replaced_without_running_installation_migration(self):
        component=self.plan['components'][0]
        component['installed']['component']='lazgate'
        component['target'].pop('uninstaller')
        component['target']['stops']=['lazgate.service','lazgate-updater.service']
        component['target']['updater_binaries']={'amd64':self.artifacts['agent']}
        self.plan['order']=[{'component':'lazgate','action':'replace-updater'},{'component':'lazgate','action':'replace'}]
        (self.work/'plan.json').write_text(json.dumps(self.plan))
        (self.work/'state.json').write_text(json.dumps({'state':'prepared','components':{'lazgate':{}}}))
        helper=self.root/'updater';helper.write_bytes(b'old-helper')
        with patch.object(ex,'UPDATER_BINARY',str(helper)),patch.object(ex,'LAYOUT',{'lazgate':(str(self.binary),'lazgate.service','')}),patch.object(ex,'affected_services',return_value={'lazgate.service':'active','lazgate-updater.service':'active'}):
            ex.execute(str(self.work))
        self.assertEqual(helper.read_bytes(),(self.work/'assets/agent').read_bytes())
        self.assertIn(['systemctl','restart','lazgate-updater.service'],self.commands)
        self.assertEqual(self.state()['state'],'awaiting_confirmation')

class ProcedurePruning(unittest.TestCase):
    setUp = Executor.setUp
    state = Executor.state

    def test_failed_unlink_keeps_procedure_registered_for_cleanup(self):
        ex.execute(str(self.work))
        old=str(self.root/'uninstallers/hysteria/1.0.0.sh')
        remove=life.remove
        def fail(path,*args,**kwargs):
            if path==old:raise OSError('fixture unlink failed')
            return remove(path,*args,**kwargs)
        with patch.object(life,'remove',side_effect=fail):
            with self.assertRaisesRegex(OSError,'unlink failed'):ex.confirm(str(self.work))
        self.assertTrue(Path(old).exists())
        self.assertIn('1.0.0',self.registry['components']['hysteria']['versions'])
        ex.confirm(str(self.work))
        self.assertNotIn('1.0.0',self.registry['components']['hysteria']['versions'])

    def test_cleanup_recovers_unlink_before_registry_commit(self):
        import copy
        ex.execute(str(self.work))
        durable=copy.deepcopy(self.registry)
        with patch.object(life,'save',side_effect=OSError('registry write failed')):
            with self.assertRaisesRegex(OSError,'registry write failed'):ex.confirm(str(self.work))
        self.assertFalse((self.root/'uninstallers/hysteria/1.0.0.sh').exists())
        # Simulate restart: the durable registry still references the removed file.
        work=self.root/'updates';work.mkdir();target=work/self.plan['id'];self.work.rename(target)
        state=json.loads((target/'state.json').read_text());state.update(state='failed',observed=True);(target/'state.json').write_text(json.dumps(state))
        with patch.object(life,'ROOT',str(self.root)),patch.object(life,'registry',return_value=durable),patch.object(life,'save') as save:
            life.update_cleanup_guard('hysteria')
            save.assert_called_once()
        self.assertEqual(list(durable['components']['hysteria']['versions']),['1.1.0'])
