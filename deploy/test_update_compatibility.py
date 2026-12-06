"""Host-side regressions; this file also runs unchanged under Python 3.8."""
import contextlib
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

ROOT=Path(__file__).resolve().parent.parent

def load(name,path):
    spec=importlib.util.spec_from_file_location(name,path)
    mod=importlib.util.module_from_spec(spec);spec.loader.exec_module(mod)
    return mod
life=load('lifecycle',ROOT/'internal/server/agent/provisioning/uninstall/host.py')
sys.modules['lifecycle']=life
ex=load('compat_executor',ROOT/'internal/server/agent/updates/executor.py')
baseline=load('compat_baseline',ROOT/'internal/server/agent/provisioning/migration_baseline.py')

class Compatibility(unittest.TestCase):
    def test_baseline_executes_on_supported_python(self):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory).resolve();binary=root/'agent';binary.write_text('#!/bin/sh\necho v1.0.0\n');binary.chmod(0o700)
            step={'label':'hysteria-agent/20261203T010000Z-pre-fixture.sh','sha256':'a'*64}
            artifact={'sha256':hashlib.sha256(binary.read_bytes()).hexdigest()}
            manifest=root/'release.json';manifest.write_text(json.dumps({'version':'v1.0.0','components':{'hysteria-agent':{'version':'1.0.0','binaries':{'arm64':artifact},'steps':[step]}}}))
            with patch.object(life,'ROOT',str(root/'state')),patch.object(life,'locked',return_value=contextlib.nullcontext()),patch.object(life,'private_directory',side_effect=lambda p:Path(p).mkdir(parents=True,exist_ok=True)):
                baseline.baseline('hysteria-agent',str(manifest),str(binary))
                mark=root/'state/migrations'/Path(step['label']+'.json')
                self.assertEqual(json.loads(mark.read_text())['sha256'],step['sha256'])
                baseline.baseline('hysteria-agent',str(manifest),str(binary))
            self.assertEqual(ex.release_version('v1.0.0'),'1.0.0')
            self.assertEqual(ex.release_version('vv1.0.0'),'v1.0.0')

    @unittest.skipUnless(sys.platform=='linux' and os.geteuid()==0,'requires disposable Linux root fixture')
    def test_preparation_lock_is_observed_across_processes(self):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory);state=root/'state.json';state.write_text('{"state":"prepared"}')
            lock=str(root/'lock')
            child=subprocess.Popen([sys.executable,'-c','import fcntl,sys,os; f=open(sys.argv[1],"w"); os.chmod(sys.argv[1],0o600); fcntl.flock(f,fcntl.LOCK_EX); print("locked",flush=True); sys.stdin.read()',lock],stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True)
            try:
                self.assertEqual(child.stdout.readline().strip(),'locked')
                with patch.object(life,'LOCK',lock),patch.object(ex.subprocess,'run') as command:
                    self.assertEqual(ex.observe_executor(directory,'fixture')['state'],'prepared')
                    command.assert_not_called()
            finally:
                child.communicate('release',timeout=5)
            with patch.object(life,'LOCK',lock),patch.object(ex.subprocess,'run',return_value=SimpleNamespace(stdout='LoadState=not-found\n',returncode=0)):
                self.assertEqual(ex.observe_executor(directory,'fixture')['state'],'interrupted')

class EmbeddedCascadeInventory(unittest.TestCase):
    def test_inventory_and_fingerprint_include_vpn_and_embedded_cascade(self):
        agent='/usr/local/bin/lazgate-hysteria-agent'
        files={'/etc/machine-id':'11111111111141118111111111111111',agent:'binary',
               '/etc/systemd/system/lazgate-hysteria-agent.service':'ExecStart='+agent,
               '/etc/systemd/system/hysteria-server.service':'ExecStart=/usr/local/bin/hysteria server -c '+ex.HYSTERIA_CONFIG,
               '/etc/lazgate-hysteria-agent/config.yaml':'agent-config',ex.HYSTERIA_CONFIG:'vpn-config',ex.HYSTERIA_CLIENT:'cascade-config',
               ex.HYSTERIA_DROPIN:'[Service]\nExecStart=\n'+ex.HYSTERIA_EXEC+'\n'}
        registry={'components':{'hysteria':{'origin':'lazgate','phase':'installed','installation_id':'22222222-2222-4222-8222-222222222222'}}}
        layout={key:ex.LAYOUT[key] for key in ('hysteria-agent','hysteria-cascade')}
        def probe(args):
            if args[-1]=='--version':return 'v1.0.0'
            if args[3]=='ActiveState':return 'active'
            if args[3] in ('RequiredBy','BoundBy','ConsistsOf','PropagatesStopTo'):return ''
            if args[3]=='FragmentPath':return '/etc/systemd/system/'+args[-1]
            if args[-1]=='hysteria-server.service':return ex.HYSTERIA_DROPIN
            return ''
        with patch.object(ex,'LAYOUT',layout),patch.object(life,'safe'),patch.object(life,'registry',return_value=registry),patch.object(life,'ownership'),patch.object(ex,'marks',return_value=None),patch.object(ex,'active_block',return_value=''),patch.object(ex,'probe',side_effect=probe),patch.object(ex.platform,'machine',return_value='aarch64'),patch.object(ex.os.path,'exists',side_effect=lambda p:str(p) in files),patch.object(ex.os.path,'isdir',return_value=False),patch.object(ex.os,'stat',return_value=SimpleNamespace(st_uid=0,st_mode=0o644)),patch.object(Path,'read_text',lambda self:files[str(self)]),patch.object(ex,'hash_file',side_effect=lambda p:hashlib.sha256(files[p].encode()).hexdigest()):
            original=ex.inventory()
            self.assertEqual([c['component'] for c in original['components']],['hysteria-agent','hysteria-cascade'])
            for path in (ex.HYSTERIA_CONFIG,ex.HYSTERIA_CLIENT):
                before=files[path];files[path]+=' changed'
                self.assertNotEqual(ex.inventory()['fingerprint'],original['fingerprint'])
                files[path]=before
            files[ex.HYSTERIA_DROPIN]+='Environment=FOREIGN=1\n'
            with self.assertRaises(RuntimeError):ex.inventory()

    def test_readiness_checks_effective_client_configuration(self):
        with patch.object(ex,'check_hysteria_dropin'),patch.object(ex,'probe',return_value='/usr/local/bin/hysteria server -c '+ex.HYSTERIA_CONFIG),patch.object(ex,'run') as run:
            with self.assertRaises(RuntimeError):ex.verify_hysteria_cascade('/fixture')
            run.assert_not_called()


class InitialPublication(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory();self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name).resolve();self.work=self.root/'updates';self.work.mkdir()
        for item in (patch.object(life,'ROOT',str(self.root)),patch.object(ex,'ROOT',str(self.root)),patch.object(ex,'WORK',str(self.work)),patch.object(life,'private_directory',side_effect=lambda p:Path(p).mkdir(parents=True,exist_ok=True))):
            item.start();self.addCleanup(item.stop)
        self.identity='22222222-2222-4222-8222-222222222222'

    def test_interrupted_initial_write_never_publishes_partial_operation(self):
        plan={'id':self.identity,'inventory':{'blocked':''},'components':[]}
        original=ex.save
        def fail_state(path,value):
            if path.endswith('/state.json'):raise OSError('fixture disk failure')
            original(path,value)
        with patch.object(ex,'inventory',return_value=plan['inventory']),patch.object(ex,'save',side_effect=fail_state),patch.object(ex.subprocess,'run') as command:
            with self.assertRaises(OSError):ex.launch(plan,'https://example.test/download/v1','source','source')
            command.assert_not_called()
        self.assertFalse((self.work/self.identity).exists())
        self.assertFalse((self.root/'update-block.json').exists())
        import io
        output=io.StringIO()
        with patch.object(sys,'argv',['executor.py','observe',self.identity]),patch.object(ex.os,'geteuid',return_value=0),patch.object(life,'locked',return_value=contextlib.nullcontext()),contextlib.redirect_stdout(output):
            ex.main()
        self.assertEqual(json.loads(output.getvalue())['state'],'not_started')
        self.assertEqual(ex.active_block(),'')
        self.assertEqual(list(self.work.iterdir()),[])

    def test_legacy_partial_intent_is_cleaned_before_inventory_and_cleanup(self):
        directory=self.work/self.identity;directory.mkdir();(directory/'plan.json').write_text('{}')
        (self.root/'update-block.json').write_text(json.dumps({'operation_id':self.identity}))
        life.update_cleanup_guard('hysteria')
        self.assertEqual(ex.active_block(),'')
        self.assertFalse(directory.exists());self.assertFalse((self.root/'update-block.json').exists())

    def test_execution_evidence_is_never_discarded(self):
        directory=self.work/self.identity;directory.mkdir();(directory/'executor.py').write_text('fixture')
        with self.assertRaises(RuntimeError):life.recover_update_preparations()
        self.assertTrue(directory.exists())

    def test_published_intent_contains_both_files_before_launch(self):
        plan={'id':self.identity,'inventory':{'blocked':''},'components':[]}
        def launch_process(*args,**kwargs):
            directory=self.work/self.identity
            self.assertTrue((directory/'plan.json').exists())
            self.assertEqual(json.loads((directory/'state.json').read_text())['state'],'prepared')
            self.assertFalse((self.work/('.preparing-'+self.identity)).exists())
        with patch.object(ex,'inventory',return_value=plan['inventory']),patch.object(ex.subprocess,'run',side_effect=launch_process) as command:
            ex.launch(plan,'https://example.test/download/v1','source','source')
            command.assert_called_once()

if __name__=='__main__':unittest.main()
