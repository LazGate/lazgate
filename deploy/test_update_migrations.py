import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import types
import unittest
from unittest.mock import patch
import migration_tool as compiler

ROOT = Path(__file__).resolve().parent.parent

def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod

life = load('lifecycle', ROOT/'internal/server/agent/provisioning/uninstall/host.py')
sys.modules['lifecycle'] = life
executor = load('update_executor', ROOT/'internal/server/agent/updates/executor.py')
executor.ufw_txn = load('ufw_transaction', ROOT/'internal/common/firewall/activation.py')

class Migrations(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name).resolve()
        (self.root/'hysteria-agent').mkdir()
    def tearDown(self):
        self.temp.cleanup()
    def source(self,name,body):
        p=self.root/'hysteria-agent'/('20261203T010000Z-pre-'+name+'.sh')
        p.write_text(body)
        return p
    def test_split_web_domains(self):
        migration = (ROOT / 'deploy/migrations/lazgate/20261214T015934Z-pre-split-web-domains.sh').read_text()
        sites = self.root / 'caddy-sites'
        sites.mkdir()
        (self.root / '.env').write_text('LAZ_PUBLIC_BASE_URL=https://panel.example\n')
        (self.root / 'Caddyfile').touch()
        (self.root / 'bin').mkdir()
        (self.root / 'bin/caddy').touch()
        panel = sites / 'lazgate.caddy'
        installer = (ROOT / 'internal/installer/native.sh').read_text()
        expected = installer.split('cat >"$tmp/lazgate.caddy" <<EOF\n', 1)[1].split('\nEOF', 1)[0].replace('$domain', 'panel.example') + '\n'
        original = 'panel.example {\n' + expected.split('\n', 1)[1]
        panel.write_text(original)
        vpn = sites / 'hysteria.caddy'
        vpn.write_text('http://client.panel.example {\n}\n')
        script = """
stat() { echo 0; }
find() { :; }
chown() { :; }
runuser() { test "$validate" = ok; }
systemctl() { echo reload; }
flock() { :; }
""" + migration.replace('root=/opt/lazgate', 'root="$target"')
        def run(validate='ok'):
            return subprocess.run(['bash','-c',script], env=dict(os.environ,target=str(self.root),validate=validate), text=True, capture_output=True)
        self.assertNotEqual(run().returncode, 0)
        self.assertEqual(panel.read_text(), original)
        vpn.write_text('http://vpn.example {\n}\n')
        self.assertNotEqual(run('fail').returncode, 0)
        self.assertEqual(panel.read_text(), original)
        for _ in range(2):
            result = run()
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn('reload', result.stdout)
            self.assertEqual(panel.read_text(), expected)
            self.assertEqual(vpn.read_text(),'http://vpn.example {\n}\n')

    def test_masque_authorization_port_migration_is_idempotent(self):
        source = (ROOT/'deploy/migrations/masque-agent/20261203T180000Z-pre-separate-authorization-port.sh').read_text()
        agent = self.root/'config.yaml'
        server = self.root/'masque.toml'
        # Execute the shipped migration against fixture paths and the fixture owner.
        source = source.replace('/etc/lazgate-masque-agent/config.yaml', str(agent)).replace('/etc/masque/masque.toml', str(server)).replace('info.st_uid != 0', 'info.st_uid != os.geteuid()')
        agent.write_text('masque:\n  auth_listen: "127.0.0.1:28263" # managed\nother: "127.0.0.1:28263"\n')
        agent.chmod(0o600)
        server.write_text('url = "http://127.0.0.1:28263/authorize"\n')
        for _ in range(2):
            subprocess.run(['bash', '-c', source], check=True)
            self.assertIn('auth_listen: "127.0.0.1:28266" # managed', agent.read_text())
            self.assertIn('other: "127.0.0.1:28263"', agent.read_text())
            self.assertIn('127.0.0.1:28266/authorize', server.read_text())
            self.assertEqual(agent.stat().st_mode & 0o777, 0o600)
        agent.write_text('masque:\n  auth_listen: 127.0.0.1:29999\n')
        server.write_text('url = "http://127.0.0.1:29999/authorize"\n')
        subprocess.run(['bash', '-c', source], check=True)
        self.assertIn(':29999', agent.read_text())
        self.assertIn(':29999', server.read_text())

    def test_empty_and_deterministic(self):
        data=compiler.history(self.root)
        first=compiler.compile_script(data['hysteria-agent'])
        self.assertEqual(first,compiler.compile_script(data['hysteria-agent']))
        script=self.root/'bundle.sh';script.write_text(first)
        result=subprocess.check_output(['bash','-c','source "$1"; lazgate_migration_catalogue','test',str(script)],text=True)
        self.assertEqual(json.loads(result),[])
    def test_source_has_no_effect_and_steps_are_isolated(self):
        output=self.root/'changed'
        self.source('first',f'cd /\ntrap "touch {output}" EXIT\nexport LEAK=yes\nset +e\n')
        self.source('second','test "${LEAK:-}" = ""\ntest "$PWD" = "$EXPECTED"\n')
        steps=compiler.history(self.root)['hysteria-agent']
        script=self.root/'bundle.sh';script.write_text(compiler.compile_script(steps))
        subprocess.run(['bash','-c','source "$1"; test ! -e "$2"; EXPECTED=$PWD; lazgate_migration_0; lazgate_migration_1','test',str(script),str(output)],check=True)
        self.assertTrue(output.exists())
    def test_invalid_names_syntax_dependencies_and_cycle(self):
        for name,body in [('bad.sh','true'),('20261203T010000Z-pre-bad.sh','if'),('20261203T010000Z-pre-bad.sh','# requires: missing\ntrue'),('20261203T010000Z-pre-bad.sh','# requires: hysteria-agent/20261203T010000Z-pre-bad.sh\ntrue')]:
            with self.subTest(name=name,body=body):
                p=self.root/'hysteria-agent'/name;p.write_text(body)
                with self.assertRaises((ValueError,subprocess.CalledProcessError)):
                    compiler.history(self.root)
                p.unlink()
    def test_released_history_cannot_be_changed_or_deleted(self):
        repo=self.root/'repo';repo.mkdir()
        subprocess.run(['git','init','-q',str(repo)],check=True)
        path=repo/'deploy/migrations/hysteria-agent';path.mkdir(parents=True)
        file=path/'20261203T010000Z-pre-example.sh';file.write_text('true\n')
        subprocess.run(['git','-C',str(repo),'add','.'],check=True)
        subprocess.run(['git','-C',str(repo),'-c','user.name=Fixture','-c','user.email=fixture@example.invalid','commit','-qm','fixture'],check=True)
        subprocess.run(['git','-C',str(repo),'tag','v1.0.0'],check=True)
        compiler.check_released(repo,repo/'deploy/migrations')
        later=path/'20261204T010000Z-pre-later.sh'
        later.write_text('true\n')
        subprocess.run(['git','-C',str(repo),'add','.'],check=True)
        subprocess.run(['git','-C',str(repo),'-c','user.name=Fixture','-c','user.email=fixture@example.invalid','commit','-qm','next release'],check=True)
        subprocess.run(['git','-C',str(repo),'tag','v1.1.0'],check=True)
        subprocess.run(['git','-C',str(repo),'checkout','-q','--detach','v1.0.0'],check=True)
        compiler.check_released(repo,repo/'deploy/migrations')
        file.write_text('false\n')
        with self.assertRaises(ValueError):compiler.check_released(repo,repo/'deploy/migrations')
        file.unlink()
        with self.assertRaises(ValueError):compiler.check_released(repo,repo/'deploy/migrations')
    def test_success_marks_skip_failure_does_not_mark(self):
        source=self.source('once',f'test -e "{self.root}/effect" || printf x > "{self.root}/effect"\n')
        steps=compiler.history(self.root)['hysteria-agent']
        script=self.root/'script.sh';script.write_text(compiler.compile_script(steps))
        step={k:v for k,v in steps[0].items() if k!='body'}|{'function':'lazgate_migration_0'}
        def directory(path):
            life.safe(path);os.makedirs(path,mode=0o700,exist_ok=True)
        def run(directory,args,label):
            subprocess.run(args,check=True)
        with patch.object(executor,'ROOT',str(self.root/'state')),patch.object(life,'private_directory',directory),patch.object(executor,'checked_artifact',return_value=str(script)),patch.object(executor,'run',side_effect=run):
            executor.migrate(str(self.root),{'target':{'migrations':{}}},step)
            executor.migrate(str(self.root),{'target':{'migrations':{}}},step)
            self.assertEqual((self.root/'effect').read_text(),'x')
            changed=step|{'sha256':'0'*64}
            with self.assertRaises(RuntimeError):executor.migrate(str(self.root),{'target':{'migrations':{}}},changed)
            Path(executor.mark_path(step['label'])).unlink()
            with patch.object(executor,'run',side_effect=RuntimeError('interrupted')):
                with self.assertRaises(RuntimeError):executor.migrate(str(self.root),{'target':{'migrations':{}}},step)
            self.assertFalse(Path(executor.mark_path(step['label'])).exists())
    def test_paths_reject_escape_and_symlinks(self):
        for label in ('../escape','hysteria-agent/../bad.sh','evil/20261203T010000Z-pre-ok.sh'):
            with self.assertRaises((RuntimeError,ValueError)):executor.mark_path(label)
        target=self.root/'target';target.write_text('{}')
        link=self.root/'link';link.symlink_to(target)
        with self.assertRaises(RuntimeError):executor.read(str(link))
    def test_checksum_is_verified(self):
        directory=self.root/'operation';(directory/'assets').mkdir(parents=True)
        (directory/'assets/binary').write_bytes(b'wrong')
        with self.assertRaises(RuntimeError):executor.checked_artifact(str(directory),{'name':'binary','sha256':'0'*64})


class CleanupMetadata(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name).resolve()
        self.identity='22222222-2222-4222-8222-222222222222'
        self.directory=self.root/'updates'/self.identity
        self.directory.mkdir(parents=True)
        (self.directory/'plan.json').write_text(json.dumps({'components':[{'installed':{'component':'hysteria-agent'}},{'installed':{'component':'masque-agent'}}]}))
        (self.directory/'state.json').write_text(json.dumps({'state':'success','acknowledged':True}))
        for component in ('hysteria-agent','masque-agent'):
            path=self.root/'migrations'/component
            path.mkdir(parents=True)
            (path/'completed.json').write_text('{}')
        self.remaining={'schema':1,'components':{'masque':{}}}
        for item in (patch.object(life,'ROOT',str(self.root)),patch.object(life,'registry',side_effect=lambda:self.remaining)):
            item.start();self.addCleanup(item.stop)
    def test_cleanup_preserves_neighbor_and_releases_last_receipt(self):
        life.clean_update_data('hysteria')
        self.assertFalse((self.root/'migrations/hysteria-agent').exists())
        self.assertTrue((self.root/'migrations/masque-agent/completed.json').exists())
        self.assertTrue(self.directory.exists())
        self.remaining['components']={}
        life.clean_update_data('masque')
        self.assertFalse((self.root/'updates').exists())
    def test_active_or_unobserved_result_prevents_metadata_cleanup(self):
        for state in [{'state':'running'},{'state':'failed'},{'state':'success'}]:
            (self.directory/'state.json').write_text(json.dumps(state))
            with self.assertRaises(RuntimeError):life.clean_update_data('hysteria')
            self.assertTrue((self.root/'migrations/hysteria-agent/completed.json').exists())
    def test_observed_partial_update_can_be_cleaned(self):
        (self.directory/'state.json').write_text(json.dumps({'state':'failed','observed':True}))
        self.remaining['components']={}
        life.clean_update_data('hysteria')
        self.assertFalse(self.directory.exists())

class CleanupRetry(unittest.TestCase):
    setUp = CleanupMetadata.setUp

    def configure(self, component, neighbor=False):
        migration = component+'-agent' if component in life.PROFILES else component
        affected=[migration]+(['masque-agent'] if neighbor else [])
        (self.directory/'plan.json').write_text(json.dumps({'components':[{'installed':{'component':c}} for c in affected]}))
        (self.root/'update-block.json').write_text(json.dumps({'operation_id':self.identity}))
        marks=self.root/'migrations'/migration
        marks.mkdir(parents=True,exist_ok=True)
        (marks/'completed.json').write_text('{}')
        baselines=self.root/'release-baselines'
        baselines.mkdir(exist_ok=True)
        (baselines/(migration+'.json')).write_text('{}')
        procedures=self.root/'uninstallers'/component
        procedures.mkdir(parents=True)
        (procedures/'old.sh').write_text('fixture')
        self.remaining['components']={component:{'origin':'lazgate','phase':'installed','accounts':{'lazgate-'+component+'-agent':'lazgate'}}}
        if neighbor:self.remaining['components']['masque']={'origin':'lazgate','phase':'installed'}
        def save(record):
            (self.root/'components.json').write_text(json.dumps(record))
            if component not in record['components']:
                raise RuntimeError('interrupted after absence commit')
        return migration,procedures,save

    def test_vpn_retry_finishes_metadata_after_committed_absence(self):
        migration,procedures,save=self.configure('hysteria')
        owners=self.root/'owners';owners.mkdir()
        marker=owners/'lazgate-hysteria-agent';marker.write_text(self.identity)
        remove=life.remove
        def isolated_remove(path):
            if path == '/etc/sudoers.d/lazgate-hysteria-agent':return
            self.assertTrue(str(path).startswith(str(self.root)+'/'))
            remove(path)
        with patch.object(life,'OWNERS',str(owners)),patch.object(life,'private_directory'),patch.object(life,'bootstrap_owner'),patch.object(life,'ownership',return_value=str(marker)),patch.object(life,'clean_shared'),patch.object(life,'clean_account'),patch.object(life,'invoke_saved'),patch.object(life,'exists_before',return_value=False),patch('pwd.getpwnam',side_effect=KeyError),patch.object(life,'remove',side_effect=isolated_remove):
            with patch.object(life,'save',side_effect=save):
                with self.assertRaisesRegex(RuntimeError,'interrupted after absence commit'):
                    life.cleanup('hysteria',self.identity)
            self.assertNotIn('hysteria',json.loads((self.root/'components.json').read_text())['components'])
            self.assertTrue((self.root/'update-block.json').exists())
            self.assertTrue(procedures.exists())
            life.cleanup('hysteria',self.identity)
        self.assertFalse((self.root/'migrations'/migration).exists())
        self.assertFalse((self.root/'release-baselines'/(migration+'.json')).exists())
        self.assertFalse(self.directory.exists())
        self.assertFalse((self.root/'update-block.json').exists())
        self.assertFalse(procedures.exists())
        self.assertFalse(marker.exists())

    def shared_retry(self,neighbor):
        migration,procedures,save=self.configure('cascade',neighbor)
        with patch.object(life,'exists_before',return_value=False),patch.object(life,'consumers',return_value=''),patch.object(life,'invoke_saved'):
            errors=[]
            with patch.object(life,'save',side_effect=save):
                life.clean_shared(self.remaining,errors)
            self.assertEqual(errors,['interrupted after absence commit'])
            self.assertTrue(procedures.exists())
            self.assertTrue((self.root/'migrations'/migration).exists())
            errors=[]
            life.clean_shared(self.remaining,errors)
            self.assertEqual(errors,[])
        self.assertFalse((self.root/'migrations'/migration).exists())
        self.assertFalse(procedures.exists())
        self.assertEqual(self.directory.exists(),neighbor)
        self.assertEqual((self.root/'update-block.json').exists(),neighbor)
        if neighbor:self.assertTrue((self.root/'migrations/masque-agent/completed.json').exists())

    def test_shared_retry_finishes_metadata_after_committed_absence(self):
        self.shared_retry(False)

    def test_shared_retry_preserves_other_affected_installation(self):
        self.shared_retry(True)

    def test_absent_shared_component_preserves_unacknowledged_update(self):
        migration,procedures,_=self.configure('cascade')
        self.remaining['components']={}
        (self.directory/'state.json').write_text(json.dumps({'state':'failed'}))
        with patch.object(life,'exists_before',return_value=False):
            errors=[]
            life.clean_shared(self.remaining,errors)
        self.assertTrue(errors)
        self.assertTrue(procedures.exists())
        self.assertTrue((self.root/'migrations'/migration).exists())
        self.assertTrue((self.root/'update-block.json').exists())

    def test_absent_shared_record_with_remaining_resources_preserves_metadata(self):
        migration,procedures,_=self.configure('cascade')
        self.remaining['components']={}
        with patch.object(life,'exists_before',side_effect=lambda c:c=='cascade'):
            errors=[]
            life.clean_shared(self.remaining,errors)
        self.assertIn('unknown provenance: cascade',errors)
        self.assertTrue(procedures.exists())
        self.assertTrue((self.root/'migrations'/migration).exists())

    def test_receipt_survives_interruption_until_blocker_is_removed(self):
        _,_,_=self.configure('cascade')
        self.remaining['components']={}
        remove=life.remove
        def interrupt(path):
            if path==str(self.root/'update-block.json'):raise RuntimeError('interrupted removing blocker')
            remove(path)
        with patch.object(life,'remove',side_effect=interrupt):
            with self.assertRaisesRegex(RuntimeError,'interrupted removing blocker'):
                life.clean_update_data('cascade')
        self.assertTrue(self.directory.exists())
        life.clean_update_data('cascade')
        self.assertFalse(self.directory.exists())
        self.assertFalse((self.root/'update-block.json').exists())

if __name__=='__main__':unittest.main()
