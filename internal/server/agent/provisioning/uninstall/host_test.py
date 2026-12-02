import importlib.util
import pathlib
import tempfile
import unittest
import os
import json
import contextlib
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('host', pathlib.Path(__file__).with_name('host.py'))
host = importlib.util.module_from_spec(spec)
spec.loader.exec_module(host)

class HostTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(dir=os.path.realpath(tempfile.gettempdir()))
        self.addCleanup(self.temp.cleanup)
        self.root = self.temp.name + '/lazgate'
        self.patcher = patch.object(host, 'ROOT', self.root)
        self.patcher.start()
        self.addCleanup(self.patcher.stop)

    def test_numeric_version_order_and_paths(self):
        self.assertEqual(sorted(['1.9.0', '1.10.0', '2.0.0'], key=host.version_key, reverse=True), ['2.0.0', '1.10.0', '1.9.0'])
        for value in ('../1.0.0', '01.2.3', 'v1.0.0', '1.0.0;id'):
            with self.assertRaises(RuntimeError): host.version_key(value)
        with self.assertRaises(RuntimeError): host.procedure_path('../evil', host.VERSION)

    def test_symlink_parent_is_rejected(self):
        link = self.temp.name + '/link'
        os.symlink(self.temp.name, link)
        with self.assertRaises(RuntimeError): host.safe(link + '/file')
        with self.assertRaises(RuntimeError): host.remove(link)
        self.assertTrue(os.path.islink(link))

    @unittest.skipUnless(os.geteuid() == 0, 'durable registry permissions require root in disposable Linux fixture')
    def test_intent_survives_partial_install_and_repeated_probe(self):
        with patch.object(host, 'exists_before', return_value=False):
            host.prepare('amnezia-tools', b'procedure-v1')
        before = host.registry()
        with patch.object(host, 'exists_before', side_effect=AssertionError('must not re-probe provenance')):
            host.prepare('amnezia-tools', b'procedure-v1')
        self.assertEqual(before, host.registry())
        self.assertEqual(host.registry()['components']['amnezia-tools']['origin'], 'lazgate')
        self.assertEqual(os.stat(self.root).st_mode & 0o777, 0o700)
        self.assertEqual(os.stat(self.root + '/components.json').st_mode & 0o777, 0o600)
        self.assertEqual(os.stat(host.procedure_path('amnezia-tools', host.VERSION)).st_mode & 0o777, 0o700)
        self.assertNotIn('consumers', pathlib.Path(self.root + '/components.json').read_text())

    @unittest.skipUnless(os.geteuid() == 0, 'root fixture')
    def test_external_origin_and_procedure_integrity(self):
        with patch.object(host, 'exists_before', return_value=True): host.prepare('caddy', b'v1')
        with patch.object(host, 'exists_before', return_value=False): host.prepare('caddy', b'v1')
        self.assertEqual(host.registry()['components']['caddy']['origin'], 'external')
        with self.assertRaises(RuntimeError): host.prepare('caddy', b'changed-without-version-bump')
        self.assertEqual(pathlib.Path(host.procedure_path('caddy', host.VERSION)).read_bytes(), b'v1')

    @unittest.skipUnless(os.geteuid() == 0, 'root fixture')
    def test_error_retains_procedure_and_runs_independent_cleanup(self):
        with patch.object(host, 'exists_before', return_value=False):
            host.prepare('amnezia-module', b'v1')
            host.prepare('amnezia-tools', b'v1')
        seen = []
        def execute(component, action):
            seen.append(component)
            if component == 'amnezia-module': raise RuntimeError('module is busy')
        errors = []
        with patch.object(host, 'exists_before', return_value=False), patch.object(host, 'consumers', return_value=''), patch.object(host, 'invoke_saved', side_effect=execute):
            host.clean_shared(host.registry(), errors)
        self.assertEqual(seen, ['amnezia-module', 'amnezia-tools'])
        self.assertEqual(errors, ['module is busy'])
        r = host.registry()['components']
        self.assertEqual(r['amnezia-module']['phase'], 'cleaning')
        self.assertNotIn('amnezia-tools', r)
        self.assertTrue(pathlib.Path(host.procedure_path('amnezia-module', host.VERSION)).exists())

    @unittest.skipUnless(os.geteuid() == 0, 'root fixture')
    def test_probe_error_never_means_no_consumers(self):
        with patch.object(host, 'exists_before', return_value=False): host.prepare('caddy', b'v1')
        errors = []
        with patch.object(host, 'exists_before', return_value=False), patch.object(host, 'consumers', side_effect=PermissionError('inventory denied')), patch.object(host, 'invoke_saved') as execute:
            host.clean_shared(host.registry(), errors)
            execute.assert_not_called()
        self.assertTrue(errors)
        self.assertIn('caddy', host.registry()['components'])

    def test_disabled_config_retains_amnezia(self):
        with patch.object(host, 'inventory_files', return_value=['/etc/amnezia/amneziawg/lz-awg-out.conf']), patch.object(host, 'run') as command:
            self.assertEqual(host.amnezia_consumers(), 'remaining tunnel configuration')
            command.assert_not_called()

    def test_inventory_follows_system_alias_but_removal_rejects_it(self):
        base = pathlib.Path(self.temp.name)
        units = base / 'usr/lib/systemd/system'
        units.mkdir(parents=True)
        (base / 'lib').symlink_to('usr/lib')
        template = units / 'awg-quick@.service'
        template.write_text('ExecStart=awg-quick up %i\n')
        alias = base / 'lib/systemd/system/awg-quick@.service'
        self.assertEqual(host.inventory_files([str(alias.parent / '*.service')]), [str(alias)])
        with self.assertRaises(RuntimeError): host.remove(str(alias))
        self.assertTrue(template.exists())
        with patch.object(host.os, 'scandir', side_effect=PermissionError('inventory denied')):
            with self.assertRaises(PermissionError): host.inventory_files([str(alias.parent / '*.service')])

    @contextlib.contextmanager
    def amnezia_fixture(self):
        units = pathlib.Path(self.temp.name) / 'units'
        units.mkdir()
        (units / 'awg-quick@.service').write_text('ExecStart=awg-quick up %i\n')
        inventory = host.inventory_files
        present = host.present
        def files(patterns):
            return inventory(patterns) if all(p.startswith(str(units)) for p in patterns) else []
        with patch.object(host, 'SYSTEMD_DIRS', (str(units),)), patch.object(host, 'NETWORK_INTEGRATION_DIRS', ()), \
             patch.object(host, 'inventory_files', side_effect=files), patch.object(host, 'run', return_value='[]'), \
             patch.object(host.shutil, 'which', return_value=None), \
             patch.object(host, 'present', side_effect=lambda p: str(p).startswith(self.temp.name) and present(p)):
            yield units

    def test_amnezia_template_is_not_a_consumer_but_instances_and_dropins_are(self):
        with self.amnezia_fixture() as units:
            self.assertEqual(host.amnezia_consumers(), '')
            for path in (units / 'awg-quick@awg0.service', units / 'multi-user.target.wants/awg-quick@lz-awg-out.service'):
                path.parent.mkdir(exist_ok=True)
                path.symlink_to(units / 'awg-quick@.service')
                self.assertEqual(host.amnezia_consumers(), 'remaining enabled or disabled tunnel unit')
                path.unlink()
            dropin = units / 'awg-quick@.service.d/override.conf'
            dropin.parent.mkdir()
            dropin.write_text('ExecStartPost=awg show\n')
            self.assertEqual(host.amnezia_consumers(), 'remaining service or drop-in references Amnezia')

    @unittest.skipUnless(os.geteuid() == 0, 'root fixture')
    def test_last_amnezia_consumer_collects_module_tools_and_catalogue(self):
        with self.amnezia_fixture(), patch.object(host, 'exists_before', return_value=False):
            for component in ('amnezia-module', 'amnezia-tools'):
                host.prepare(component, b'fixture')
            errors = []
            with patch.object(host, 'invoke_saved') as execute:
                r = host.registry()
                host.clean_shared(r, errors)
            self.assertEqual(errors, [])
            self.assertEqual([call.args for call in execute.call_args_list],
                             [('amnezia-module', 'shared-resources'), ('amnezia-tools', 'shared-resources')])
            self.assertEqual(host.registry()['components'], {})
            host.final_cleanup(r)
            self.assertFalse(pathlib.Path(self.root).exists())

    @unittest.skipUnless(os.geteuid() == 0, 'root fixture')
    def test_cleanup_retries_across_registry_and_owner_finalization(self):
        installation = '9286c624-66ee-4de0-b4db-42e0400d50f5'
        for boundary in ('before-commit', 'after-commit', 'after-owner', 'after-procedure'):
            with self.subTest(boundary=boundary), tempfile.TemporaryDirectory(dir=self.temp.name) as temp:
                root = temp + '/registry'
                owners = temp + '/owners'
                with patch.object(host, 'ROOT', root), patch.object(host, 'OWNERS', owners), \
                     patch.object(host, 'exists_before', return_value=False), \
                     patch('pwd.getpwnam', side_effect=KeyError), \
                     patch.object(host, 'invoke_saved'), patch.object(host, 'clean_shared'), \
                     patch.object(host, 'clean_account'):
                    host.prepare('hysteria', b'fixture')
                    marker = owners + '/lazgate-hysteria-agent'
                    host.atomic(marker, (installation + '\n').encode())
                    saved = root + '/uninstallers/hysteria'
                    save, remove = host.save, host.remove
                    def commit(r):
                        if 'hysteria' not in r['components'] and boundary == 'before-commit':
                            raise RuntimeError('interrupted')
                        save(r)
                        if 'hysteria' not in r['components'] and boundary == 'after-commit':
                            raise RuntimeError('interrupted')
                    def erase(path):
                        if path.startswith('/etc/sudoers.d/'):
                            return
                        remove(path)
                        if (path == marker and boundary == 'after-owner') or (path == saved and boundary == 'after-procedure'):
                            raise RuntimeError('interrupted')
                    with patch.object(host, 'save', side_effect=commit), patch.object(host, 'remove', side_effect=erase):
                        with self.assertRaisesRegex(RuntimeError, 'interrupted'):
                            host.cleanup('hysteria', installation)
                    if 'hysteria' in host.registry()['components']:
                        self.assertTrue(pathlib.Path(marker).exists())
                    if boundary == 'after-commit':
                        with self.assertRaisesRegex(RuntimeError, 'ownership does not match'):
                            host.cleanup('hysteria', '0286c624-66ee-4de0-b4db-42e0400d50f5')
                        self.assertTrue(pathlib.Path(marker).exists())
                    with patch.object(host, 'remove', side_effect=lambda path: None if path.startswith('/etc/sudoers.d/') else remove(path)):
                        host.cleanup('hysteria', installation)
                    self.assertNotIn('hysteria', host.registry()['components'])
                    self.assertFalse(pathlib.Path(marker).exists())
                    self.assertFalse(pathlib.Path(saved).exists())

    def test_protocol_cleanup_removes_restore_hook_and_preserves_foreign_dropins(self):
        with self.amnezia_fixture() as units:
            dropins = units / 'awg-quick@awg0.service.d'
            dropins.mkdir()
            hook = dropins / 'lazgate.conf'
            hook.write_text('[Service]\nExecStartPost=/usr/bin/awg syncconf awg0 /var/lib/lazgate-amnezia-agent/awg/awg0.conf\n')
            remove = host.remove
            def erase(path):
                if path.startswith('/etc/systemd/system/'):
                    remove(str(units / path.removeprefix('/etc/systemd/system/')))
                else:
                    remove(self.temp.name + '/resources' + path)
            with patch.object(host, 'stop'), patch.object(host, 'detach_local'), \
                 patch.object(host, 'clean_web'), patch.object(host, 'clean_certificate'), \
                 patch.object(host, 'remove', side_effect=erase):
                self.assertEqual(host.amnezia_consumers(), 'remaining service or drop-in references Amnezia')
                host.protocol_resources('amnezia')
                self.assertFalse(hook.exists())
                self.assertEqual(host.amnezia_consumers(), '')
                foreign = dropins / 'foreign.conf'
                foreign.write_text('[Service]\nExecStartPost=/usr/bin/awg show\n')
                host.protocol_resources('amnezia')
                self.assertTrue(foreign.exists())
                self.assertEqual(host.amnezia_consumers(), 'remaining service or drop-in references Amnezia')

    def test_web_cleanup_respects_service_state_and_rolls_back_errors(self):
        cases = [('active', None), ('inactive', None), ('failed', None),
                 ('activating', None), ('unknown', None), ('active', 'probe'),
                 ('active', 'validate'), ('active', 'reload')]
        for state, error in cases:
            for resume in (False, True):
                with self.subTest(state=state, error=error, resume=resume), tempfile.TemporaryDirectory(dir=self.temp.name) as temp:
                    sites = pathlib.Path(temp)
                    path = sites / 'hysteria.caddy'
                    backup = sites / '.hysteria-uninstall-backup'
                    foreign = sites / 'foreign.caddy'
                    foreign.write_text('foreign site')
                    body = '# LazGate route owner: hysteria\nhttp://vpn.example.test {}\n'
                    (backup if resume else path).write_text(body)
                    def run(*args):
                        self.assertFalse(path.exists())
                        self.assertTrue(backup.exists())
                        if args[0] == '/opt/lazgate/bin/caddy':
                            if error == 'validate': raise RuntimeError('invalid config')
                            return ''
                        if args[:2] == ('systemctl', 'show'):
                            if error == 'probe': raise RuntimeError('probe failed')
                            return state
                        if args[:2] == ('systemctl', 'reload'):
                            if error == 'reload': raise RuntimeError('reload failed')
                            self.assertEqual(state, 'active')
                            return ''
                        self.fail('unexpected command: ' + str(args))
                    success = state in ('active', 'inactive', 'failed') and error is None
                    with patch.object(host, 'CADDY_SITES', temp), patch.object(host, 'run', side_effect=run) as command:
                        if success:
                            host.clean_web('hysteria')
                            host.clean_web('hysteria')  # Repeating absence needs no service commands.
                        else:
                            with self.assertRaises(RuntimeError): host.clean_web('hysteria')
                        reloads = [call for call in command.call_args_list if call.args[:2] == ('systemctl', 'reload')]
                        self.assertEqual(bool(reloads), state == 'active' and error in (None, 'reload'))
                    self.assertEqual(path.exists(), not success)
                    if not success: self.assertEqual(path.read_text(), body)
                    self.assertFalse(backup.exists())
                    self.assertEqual(foreign.read_text(), 'foreign site')

    @unittest.skipUnless(os.geteuid() == 0, 'root fixture')
    def test_cleanup_recovers_bootstrap_interrupted_before_owner_marker(self):
        installation = '9286c624-66ee-4de0-b4db-42e0400d50f5'
        owners = self.temp.name + '/owners'
        marker = owners + '/lazgate-hysteria-agent'
        atomic, remove = host.atomic, host.remove
        def interrupted(path, content, mode=0o600):
            if path == marker: raise RuntimeError('interrupted before owner publication')
            atomic(path, content, mode)
        with patch.object(host, 'OWNERS', owners), patch.object(host, 'exists_before', return_value=False), \
             patch('pwd.getpwnam', side_effect=KeyError):
            with patch.object(host, 'atomic', side_effect=interrupted):
                with self.assertRaisesRegex(RuntimeError, 'interrupted'):
                    host.prepare('hysteria', b'fixture', installation)
            self.assertFalse(pathlib.Path(marker).exists())
            self.assertEqual(host.registry()['components']['hysteria']['installation_id'], installation)
            # Cleanup must reconstruct the proof before invoking any saved resource action.
            def resources(component, action):
                self.assertEqual(pathlib.Path(marker).read_text().strip(), installation)
                self.assertEqual((component, action), ('hysteria', 'resources'))
            with patch.object(host, 'invoke_saved', side_effect=resources) as execute, \
                 patch.object(host, 'clean_shared'), patch.object(host, 'clean_account'), \
                 patch.object(host, 'remove', side_effect=lambda path: None if path.startswith('/etc/sudoers.d/') else remove(path)):
                host.cleanup('hysteria', installation)
                execute.assert_called_once()
            self.assertEqual(host.registry()['components'], {})
            self.assertFalse(pathlib.Path(marker).exists())

    @unittest.skipUnless(os.geteuid() == 0, 'root fixture')
    def test_missing_owner_never_claims_external_legacy_or_different_installation(self):
        owner = '9286c624-66ee-4de0-b4db-42e0400d50f5'
        other = '0286c624-66ee-4de0-b4db-42e0400d50f5'
        for case in ('external', 'installed', 'unbound', 'different-id', 'foreign-marker'):
            with self.subTest(case=case), tempfile.TemporaryDirectory(dir=self.temp.name) as temp:
                with patch.object(host, 'ROOT', temp + '/registry'), patch.object(host, 'OWNERS', temp + '/owners'), \
                     patch.object(host, 'exists_before', return_value=False), patch('pwd.getpwnam', side_effect=KeyError):
                    host.prepare('hysteria', b'fixture')
                    r = host.registry()
                    item = r['components']['hysteria']
                    if case != 'unbound': item['installation_id'] = other if case == 'different-id' else owner
                    if case == 'external': item['origin'] = 'external'
                    if case == 'installed': item['phase'] = 'installed'
                    host.save(r)
                    marker = temp + '/owners/lazgate-hysteria-agent'
                    if case == 'foreign-marker': host.atomic(marker, (other + '\n').encode())
                    with patch.object(host, 'invoke_saved') as execute, patch.object(host, 'clean_shared') as shared:
                        with self.assertRaises(RuntimeError): host.cleanup('hysteria', owner)
                        execute.assert_not_called()
                        shared.assert_not_called()
                    self.assertEqual(host.registry(), r)
                    if case == 'foreign-marker': self.assertEqual(pathlib.Path(marker).read_text().strip(), other)
                    else: self.assertFalse(pathlib.Path(marker).exists())

    @unittest.skipUnless(os.geteuid() == 0, 'root fixture')
    def test_prepare_preserves_installation_identity_and_rejects_rebinding(self):
        owner = '9286c624-66ee-4de0-b4db-42e0400d50f5'
        with patch.object(host, 'OWNERS', self.temp.name + '/owners'), patch.object(host, 'exists_before', return_value=False):
            host.prepare('hysteria', b'fixture', owner)
            before = host.registry()
            host.prepare('hysteria', b'fixture', owner)
            self.assertEqual(host.registry(), before)
            with self.assertRaises(RuntimeError):
                host.prepare('hysteria', b'fixture', '0286c624-66ee-4de0-b4db-42e0400d50f5')
            self.assertEqual(host.registry(), before)

    def test_external_systemd_unit_preserves_amnezia_and_service_account(self):
        with self.amnezia_fixture() as units:
            external = pathlib.Path(self.temp.name) / 'partner'
            external.mkdir()
            definition = external / 'partner-vpn.service'
            text = '[Service]\nExecStart=/usr/bin/awg show\nUser=partner-vpn\n'
            definition.write_text(text)
            unit = units / 'partner-vpn.service'
            for mode in ('file', 'absolute link', 'relative link'):
                with self.subTest(mode=mode):
                    if mode == 'file': unit.write_text(text)
                    elif mode == 'absolute link': unit.symlink_to(definition)
                    else: unit.symlink_to('../partner/partner-vpn.service')
                    self.assertEqual(host.amnezia_consumers(), 'remaining service or drop-in references Amnezia')
                    with self.assertRaisesRegex(RuntimeError, 'account used by remaining systemd unit'):
                        host.account_unused('partner-vpn')
                    with patch('pwd.getpwnam') as account, patch.object(host, 'run') as command, patch.object(host, 'remove') as remove:
                        account.return_value.pw_dir = '/home/partner-vpn'
                        with self.assertRaises(RuntimeError): host.clean_account('partner-vpn', '/home/partner-vpn')
                        command.assert_not_called()
                        remove.assert_not_called()
                    unit.unlink()
            self.assertEqual(definition.read_text(), text)

    def test_external_dropins_and_directory_aliases_are_inspected(self):
        with self.amnezia_fixture() as units:
            external = pathlib.Path(self.temp.name) / 'partner'
            external.mkdir()
            (external / 'override.conf').write_text('[Service]\nExecStartPost=/usr/bin/awg show\nGroup=partner-vpn\n')
            dropins = units / 'partner.service.d'
            dropins.symlink_to(external, target_is_directory=True)
            # Directory aliases and cycles must not cause unbounded traversal.
            (external / 'cycle').symlink_to(units, target_is_directory=True)
            self.assertEqual(host.amnezia_consumers(), 'remaining service or drop-in references Amnezia')
            with self.assertRaisesRegex(RuntimeError, 'account used by remaining systemd unit'):
                host.account_unused('partner-vpn')
            dropins.unlink()
            dropins.mkdir()
            (dropins / 'override.conf').symlink_to(external / 'override.conf')
            with self.assertRaises(RuntimeError): host.account_unused('partner-vpn')
            self.assertTrue(host.amnezia_consumers())

    def test_unreadable_linked_units_fail_closed_for_components_and_accounts(self):
        with self.amnezia_fixture() as units:
            unit = units / 'partner.service'
            target = pathlib.Path(self.temp.name) / 'partner.service'
            original_open = os.open
            for failure in ('missing', 'loop', 'denied', 'invalid text', 'fifo'):
                with self.subTest(failure=failure):
                    if failure == 'loop': unit.symlink_to(unit)
                    else: unit.symlink_to(target)
                    if failure == 'fifo': os.mkfifo(target)
                    elif failure != 'missing': target.write_bytes(b'\xff' if failure == 'invalid text' else b'[Service]\n')
                    def opening(path, *args, **kwargs):
                        if failure == 'denied' and str(path) == str(unit): raise PermissionError('fixture access denied')
                        return original_open(path, *args, **kwargs)
                    with patch.object(host.os, 'open', side_effect=opening):
                        with self.assertRaisesRegex(RuntimeError, 'cannot read systemd definition: .*partner.service'):
                            host.amnezia_consumers()
                        with self.assertRaisesRegex(RuntimeError, 'cannot read systemd definition: .*partner.service'):
                            host.account_unused('partner-vpn')
                        with patch('pwd.getpwnam') as account, patch.object(host, 'run') as command, patch.object(host, 'remove') as remove:
                            account.return_value.pw_dir = '/home/partner-vpn'
                            with self.assertRaises(RuntimeError): host.clean_account('partner-vpn', '/home/partner-vpn')
                            command.assert_not_called()
                            remove.assert_not_called()
                    unit.unlink()
                    if target.exists(): target.unlink()

    def test_systemd_masks_and_unrelated_linked_units_are_not_consumers(self):
        with self.amnezia_fixture() as units:
            (units / 'masked.service').symlink_to('/dev/null')
            target = pathlib.Path(self.temp.name) / 'other.service'
            target.write_text('[Service]\nExecStart=/bin/true\nUser=unrelated\n')
            (units / 'other.service').symlink_to(target)
            self.assertEqual(host.amnezia_consumers(), '')
            host.account_unused('partner-vpn')
            with patch.object(host.os, 'scandir', side_effect=PermissionError('fixture directory denied')):
                with self.assertRaisesRegex(RuntimeError, 'cannot inspect systemd directory'):
                    host.account_unused('partner-vpn')

    @unittest.skipUnless(os.geteuid() == 0, 'root fixture')
    def test_unreadable_systemd_target_retains_shared_procedures(self):
        with self.amnezia_fixture() as units, patch.object(host, 'exists_before', return_value=False):
            for component in ('amnezia-module', 'amnezia-tools'):
                host.prepare(component, b'fixture')
            (units / 'partner.service').symlink_to(self.temp.name + '/missing.service')
            errors = []
            with patch.object(host, 'invoke_saved') as execute:
                host.clean_shared(host.registry(), errors)
                execute.assert_not_called()
            self.assertEqual(len(errors), 2)
            self.assertTrue(all('partner.service' in error for error in errors))
            for component in ('amnezia-module', 'amnezia-tools'):
                self.assertIn(component, host.registry()['components'])
                self.assertTrue(pathlib.Path(host.procedure_path(component, host.VERSION)).exists())

    def test_site_retains_caddy_even_if_service_is_stopped(self):
        with patch.object(host, 'inventory_files', return_value=['foreign.caddy']):
            self.assertEqual(host.consumers('caddy'), 'remaining Caddy site')

if __name__ == '__main__': unittest.main()
