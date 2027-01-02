import io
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
    def test_shoes_socket_ownership(self):
        with contextlib.ExitStack() as stack:
            stack.enter_context(patch.object(host, 'safe'))
            stack.enter_context(patch.object(host.os, 'readlink', return_value='/usr/local/bin/shoes'))
            stack.enter_context(patch.object(pathlib.Path, 'read_bytes', return_value=b'/usr/local/bin/shoes\x00--no-reload\x00/etc/shoes/config.yaml\x00'))
            for sockets, overrides, expected in [('pid=7,fd=5\npid=7,fd=6', '', True),
                                                ('pid=7,fd=5\npid=8,fd=6', '', False),
                                                ('pid=7,fd=5', 'custom.conf', False),
                                                ('no process details', '', False)]:
                with self.subTest(sockets=sockets, overrides=overrides), patch.object(host, 'run', side_effect=['/etc/systemd/system/shoes.service', overrides, '7']):
                    self.assertEqual(host.managed_settings_listener('shoes', 443, 'udp', sockets), expected)

    def test_group_deadline_allows_shoes_acme(self):
        for component, minutes in [('shoes', 20), ('hysteria', 7), ('masque', 7), ('amnezia', 7)]:
            with self.subTest(component=component), patch.object(host, 'group_directory', return_value='/fixture'), \
                    patch.object(host, 'group_json', return_value=None), patch.object(host, 'atomic'), \
                    patch.object(host, 'settings_clock', side_effect=['later', 'earlier']) as clock:
                self.assertEqual(host.group_authority('group', 'init', component), 'pending')
                self.assertEqual(clock.call_args_list[0].args, (host.timedelta(minutes=minutes),))

    def test_module_list_alias(self):
        path = '/etc/modules-load.d/modules.conf'
        with patch.object(host, 'safe') as check, patch.object(os.path, 'islink', return_value=True), patch.object(os, 'readlink', return_value='../modules'), patch.object(os, 'lstat') as info:
            info.return_value.st_uid = 0
            info.return_value.st_mode = 0o100644
            self.assertEqual(host.module_list_path(path), '/etc/modules')
            check.assert_called_with('/etc/modules', False)
            info.return_value.st_mode = 0o100666
            check.side_effect = lambda name, *args: self.fail_unsafe_link() if name == path else None
            with self.assertRaises(RuntimeError):
                host.module_list_path(path)

    def fail_unsafe_link(self):
        raise RuntimeError('unsafe link')

    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(dir=os.path.realpath(tempfile.gettempdir()))
        self.addCleanup(self.temp.cleanup)
        runtime = patch.dict(os.environ, {'RUNTIME_DIRECTORY': self.temp.name})
        runtime.start()
        self.addCleanup(runtime.stop)
        self.root = self.temp.name + '/lazgate'
        self.patcher = patch.object(host, 'ROOT', self.root)
        self.patcher.start()
        self.addCleanup(self.patcher.stop)

    def test_ufw_removal_receipt_requires_verified_mutation(self):
        record = dict(family='4', transport='route/awg0/lz-awg-out/10.72.0.0/24', marker='test')
        for result in ('UFW resource already in requested state', 'UFW owned rule removal verified'):
            with patch.object(host, 'UFW_CHANGE_SOURCE', '', create=True), patch.object(host, 'run_script', return_value=result):
                buf = io.StringIO()
                with contextlib.redirect_stdout(buf):
                    host.ufw_change_listener(record, 'remove', '0' * 64, reason='VPN transit route no longer required by amnezia')
                if result.endswith('requested state'):
                    self.assertEqual(buf.getvalue(), '')
                else:
                    receipt = json.loads(buf.getvalue().removeprefix('LAZGATE_UFW_REMOVED '))
                    self.assertEqual(receipt['flow'], dict(family=4, direction='routed', source='10.72.0.0/24',
                                                          input_interface='awg0', output_interface='lz-awg-out'))

    def test_settings_caddy_reload_failure_does_not_stop_recovered_vpn(self):
        operation = '87ac8f50-3c88-45b1-8c11-bb455a49cf89'
        config, fragment = host.settings_files('hysteria')
        files = {config: 'new config', fragment: 'new fragment'}
        state = dict(phase='pending', operation=operation, installation=operation,
                     records={}, changed={}, files={config: 'old config', fragment: 'old fragment'})
        calls = []

        def command(*args, **kwargs):
            calls.append(args)
            if args[:2] == ('systemctl', 'show'):
                return 'active'
            if args[:2] == ('systemctl', 'reload') and calls.count(args) == 1:
                raise RuntimeError('transient Caddy reload failure')
            return ''

        with contextlib.ExitStack() as stack:
            for name in ('ufw_installation_owner', 'settings_save', 'remove_recovery_units'):
                stack.enter_context(patch.object(host, name))
            stack.enter_context(patch.object(host, 'settings_load', return_value=state))
            stack.enter_context(patch.object(host, 'settings_file', side_effect=files.get))
            stack.enter_context(patch.object(host, 'restore_settings_file', side_effect=files.__setitem__))
            stack.enter_context(patch.object(host, 'settings_ufw_records', return_value={}))
            stack.enter_context(patch.object(host.fcntl, 'flock'))
            stack.enter_context(patch.object(host, 'run', side_effect=command))
            stack.enter_context(patch.object(host, 'settings_recovery_units', return_value=()))
            with self.assertRaisesRegex(RuntimeError, 'transient Caddy'):
                host.settings_transaction('hysteria', 'rollback', operation, operation)
            self.assertTrue(state['files_restored'])
            self.assertEqual(state['phase'], 'rolling-back')
            reload = ('systemctl', 'reload', 'lazgate-caddy.service')
            start = ('systemctl', 'start', 'lazgate-hysteria-agent', 'hysteria-server')
            self.assertLess(calls.index(start), calls.index(reload))
            self.assertEqual(host.settings_transaction('hysteria', 'rollback', operation, operation), 'rolled-back')
            self.assertEqual(calls.count(('systemctl', 'stop', 'lazgate-hysteria-agent', 'hysteria-server')), 1)

    def test_ufw_rollback_is_armed_before_mutation_and_preserves_intent_on_failure(self):
        import uuid
        installation = str(uuid.uuid4())
        stored = {}
        events = []

        def save_record(record):
            stored.update(record)
            events.append(record['phase'])

        def command(*args, **kwargs):
            if args[:2] == ('systemctl', 'start'):
                events.append('timer')
            return ''

        def change(record, action, digest=None, mode='', reason=''):
            events.append(action)
            if action == 'append':
                raise RuntimeError('interrupted after write')

        with patch.object(host, 'ufw_installation_owner'), patch.object(host, 'safe'), \
                patch.object(host, 'UFW_STOCK_HOOKS_SOURCE', '', create=True), \
                patch.object(host, 'remaining_ufw_listener_consumer', return_value=''), \
                patch.object(host, 'ufw_record', side_effect=lambda install, family, port=None, transport='udp': dict(stored) if port and stored else None), \
                patch.object(host, 'save_ufw_record', side_effect=save_record), \
                patch.object(host, 'private_directory'), patch.object(host, 'atomic'), \
                patch.object(host, 'run', side_effect=command), patch.object(host, 'ufw_change_listener', side_effect=change), \
                patch.object(host, 'remove') as remove_record:
            with self.assertRaisesRegex(RuntimeError, 'interrupted'):
                host.ufw_open_listener('hysteria', installation, '4', 8443, 'a' * 64)
            self.assertEqual(events, ['pending', 'timer', 'append'])
            marker = stored['marker']
            with self.assertRaisesRegex(RuntimeError, 'interrupted'):
                host.ufw_open_listener('hysteria', installation, '4', 8443, 'b' * 64)
            self.assertEqual(stored['marker'], marker)
            host.ufw_remove_listener('hysteria', installation, '4', rollback_marker=str(uuid.uuid4()), port=8443)
            remove_record.assert_not_called()
            host.ufw_remove_listener('hysteria', installation, '4', rollback_marker=marker, port=8443)
            self.assertEqual(events[-2:], ['removing', 'remove'])
            remove_record.assert_called_once_with(host.ufw_record_path(installation, '4', 8443))

    def test_ufw_confirmation_verifies_and_suppresses_watchdog(self):
        import uuid
        installation = str(uuid.uuid4())
        record = dict(installation=installation, family='6', port=8443, marker=str(uuid.uuid4()), phase='applied')
        with patch.object(host, 'ufw_installation_owner'), patch.object(host, 'ufw_record', return_value=record), \
                patch.object(host, 'save_ufw_record'), patch.object(host, 'ufw_change_listener') as change:
            with self.assertRaisesRegex(RuntimeError, 'expired attempt'):
                host.ufw_confirm_listener('hysteria', installation, '6', str(uuid.uuid4()))
            change.assert_not_called()
            host.ufw_confirm_listener('hysteria', installation, '6', record['marker'])
            self.assertEqual(record['phase'], 'confirmed')
            change.assert_called_once_with(record, 'verify')
            host.ufw_remove_listener('hysteria', installation, '6', rollback_marker=record['marker'])
            self.assertEqual(change.call_count, 1)

    def test_ufw_transaction_replays_after_each_mutation(self):
        import uuid

        boundaries = ('pending', 'arm', 'append', 'applied', 'confirmed', 'disarm',
                      'removing', 'remove-rule', 'remove-record')
        for boundary in boundaries:
            with self.subTest(boundary=boundary), contextlib.ExitStack() as patches:
                installation = str(uuid.uuid4())
                current = None
                armed = set()
                live = {'foreign-restricted-tcp-2222'}
                failed = False

                def interrupt(event):
                    nonlocal failed
                    if event == boundary and not failed:
                        failed = True
                        raise RuntimeError('simulated interruption after ' + event)

                def record(*args):
                    return dict(current) if current else None

                def save(value):
                    nonlocal current
                    current = dict(value)
                    interrupt(current['phase'])

                def arm(component, value):
                    armed.add(value['marker'])
                    interrupt('arm')

                def disarm(component, value):
                    armed.discard(value['marker'])
                    interrupt('disarm')

                def change(value, action, digest=None, mode='', reason=''):
                    if action == 'append':
                        self.assertIn(value['marker'], armed)
                        live.add(value['marker'])
                        interrupt('append')
                    elif action == 'verify':
                        self.assertIn(value['marker'], live)
                    elif action == 'remove':
                        live.discard(value['marker'])
                        interrupt('remove-rule')

                def remove_record(path):
                    nonlocal current
                    current = None
                    interrupt('remove-record')

                for name, substitute in {
                    'ufw_installation_owner': lambda *args, **kwargs: None, 'ufw_record': record,
                    'save_ufw_record': save, 'ufw_arm_watchdog': arm, 'ufw_disarm_watchdog': disarm,
                    'ufw_change_listener': change, 'remove': remove_record, 'run': lambda *args, **kwargs: '',
                    'remaining_ufw_listener_consumer': lambda *args, **kwargs: '', 'UFW_STOCK_HOOKS_SOURCE': '',
                }.items():
                    patches.enter_context(patch.object(host, name, substitute, create=True))

                def retry(action):
                    try:
                        return action()
                    except RuntimeError as err:
                        self.assertIn('simulated interruption', str(err))
                        self.assertIn('foreign-restricted-tcp-2222', live)
                        return action()

                marker = retry(lambda: host.ufw_open_listener('hysteria', installation, '4', 8443, 'a' * 64))
                retry(lambda: host.ufw_confirm_listener('hysteria', installation, '4', marker, port=8443))
                self.assertEqual(live, {'foreign-restricted-tcp-2222', marker})
                self.assertFalse(armed)
                retry(lambda: host.ufw_remove_listener('hysteria', installation, '4', port=8443))
                self.assertEqual(live, {'foreign-restricted-tcp-2222'})
                self.assertIsNone(current)
                self.assertTrue(failed)

    def test_reinstallation_preserves_access_and_cleanup_receipt(self):
        import uuid
        previous, replacement, operation = (str(uuid.uuid4()) for _ in range(3))
        owners = self.temp.name + '/owners'
        item = {'origin': 'lazgate', 'phase': 'installed', 'versions': {}, 'installation_id': previous, 'accounts': {'lazgate-hysteria-agent': 'lazgate'}}
        registry = {'components': {'hysteria': item}}
        mkdir = lambda path: os.makedirs(path, mode=0o700, exist_ok=True)
        mkdir(owners)
        marker = pathlib.Path(owners, 'lazgate-hysteria-agent')
        marker.write_text(previous + '\n')
        with patch.object(host, 'OWNERS', owners), patch.object(host, 'private_directory', side_effect=mkdir), patch.object(host, 'registry', return_value=registry), patch.object(host, 'save'), patch.object(host, 'ownership', return_value=str(marker)), patch.object(host, 'bootstrap_owner'), patch.object(host, 'invoke_saved') as resources, patch.object(host, 'clean_shared'), patch.object(host, 'clean_update_data'), patch.object(host, 'update_cleanup_guard'), patch.object(host, 'clean_account') as account, patch.dict(os.environ, {'LAZGATE_REINSTALL_NEXT': replacement, 'LAZGATE_OPERATION_ID': operation}):
            host.cleanup('hysteria', previous)
            self.assertEqual(item['installation_id'], replacement)
            self.assertEqual(item['phase'], 'installing')
            self.assertEqual(marker.read_text().strip(), replacement)
            self.assertTrue(pathlib.Path(self.root, 'reinstall', previous + '.json').exists())
            account.assert_not_called()
            host.cleanup('hysteria', previous)
            self.assertEqual(resources.call_count, 1, 'lost cleanup ACK repeated removal')
            account.assert_not_called()
            next_operation, next_installation = str(uuid.uuid4()), str(uuid.uuid4())
            with patch.dict(os.environ, {'LAZGATE_REINSTALL_PRIOR_OPERATION': operation, 'LAZGATE_REINSTALL_PRIOR_ID': replacement, 'LAZGATE_REINSTALL_NEXT': next_installation, 'LAZGATE_OPERATION_ID': next_operation}):
                host.cleanup('hysteria', previous)
                self.assertEqual(item['installation_id'], next_installation)
                self.assertEqual(resources.call_count, 2)
                host.cleanup('hysteria', previous)
                self.assertEqual(resources.call_count, 2)
                account.assert_not_called()
            skipped_operation, skipped_installation, final_operation, final_installation = (str(uuid.uuid4()) for _ in range(4))
            ancestors = json.dumps([dict(operation_id=next_operation, replacement_id=next_installation)])
            with patch.dict(os.environ, {'LAZGATE_REINSTALL_PRIOR_OPERATION': skipped_operation, 'LAZGATE_REINSTALL_PRIOR_ID': skipped_installation, 'LAZGATE_REINSTALL_ANCESTORS': ancestors, 'LAZGATE_REINSTALL_NEXT': final_installation, 'LAZGATE_OPERATION_ID': final_operation}):
                host.cleanup('hysteria', previous)
                self.assertEqual(item['installation_id'], final_installation)
                self.assertEqual(resources.call_count, 3)
                host.cleanup('hysteria', previous)
                self.assertEqual(resources.call_count, 3)
                account.assert_not_called()


    def test_finished_markers_do_not_retain_last_catalogue(self):
        directory = pathlib.Path(self.root, 'operations')
        directory.mkdir(parents=True)
        (directory / 'vpn.cleanup_finished_123').write_text('fixture')
        with patch.object(host, 'update_cleanup_guard'), patch.object(host, 'exists_before', return_value=False), patch.object(host, 'run', return_value=''), patch.object(host, 'present', side_effect=lambda path: path.startswith(self.root) and os.path.exists(path)), patch.object(host, 'remove') as remove:
            host.final_cleanup({'components': {}})
            remove.assert_called_once_with(self.root)
            remove.reset_mock()
            (directory / 'amneziawg.install').write_text('active')
            host.final_cleanup({'components': {}})
            remove.assert_not_called()

    def test_panel_uses_go_masque_consumers_without_tomllib(self):
        import sys
        with patch.dict(sys.modules, tomllib=None), patch.object(host,'present',side_effect=lambda path:path=='/etc/masque/masque.toml'), patch.object(host,'run',return_value=''), patch.object(host,'registry',return_value={'components':{}}):
            self.assertEqual(host.remaining_ufw_listener_consumer('panel',9443,'tcp',masque_checked=True),'')

    @unittest.skipUnless(os.geteuid()==0, 'requires root-owned recovery receipt')
    def test_cleanup_requires_finished_firewall_even_with_install_marker(self):
        import uuid
        name=str(uuid.uuid4())
        work=pathlib.Path(self.temp.name,'provisioning')
        directory=work/name/'firewall'
        directory.mkdir(parents=True,mode=0o700)
        receipt=directory/'ufw.json'
        with patch.object(host,'PROVISIONING_ROOT',str(work)):
            for marked in (False,True):
                if marked:(directory.parent/'done').touch()
                for phase in ('waiting','restoring','restore_failed','confirmed','rolled_back'):
                    receipt.write_text(json.dumps(dict(operation=name,phase=phase)))
                    if phase in ('confirmed','rolled_back'):
                        host.provisioning_cleanup_units()
                    else:
                        with self.assertRaisesRegex(RuntimeError,'unfinished firewall'):
                            host.provisioning_cleanup_units()
                (directory/'foreign').touch()
                with self.assertRaisesRegex(RuntimeError,'remaining firewall'):
                    host.provisioning_cleanup_units()
                (directory/'foreign').unlink()

    def test_provisioning_artifacts_and_unknown_data(self):
        import uuid
        work = pathlib.Path(self.temp.name, 'provisioning')
        artifacts = work / str(uuid.uuid4()) / 'artifacts' / 'amnezia'
        artifacts.mkdir(parents=True, mode=0o700)
        (artifacts / 'module.deb').write_bytes(b'build')
        with patch.object(host, 'PROVISIONING_ROOT', str(work)):
            self.assertEqual(host.provisioning_cleanup_units(), [])
            (artifacts.parent / 'foreign').mkdir()
            with self.assertRaisesRegex(RuntimeError, 'unrecognized build artifacts'):
                host.provisioning_cleanup_units()

    @unittest.skipUnless(os.geteuid() == 0, "requires disposable root fixture")
    def test_unknown_provisioning_data_preserves_management_access(self):
        import uuid
        identity = str(uuid.uuid4())
        work = pathlib.Path(self.temp.name, 'provisioning')
        owners = work / 'owners'
        owners.mkdir(parents=True)
        marker = owners / 'lazgate-hysteria-agent'
        marker.write_text(identity)
        (work / 'unknown').mkdir()
        item = {'origin': 'lazgate', 'phase': 'installed', 'installation_id': identity, 'accounts': {'lazgate-hysteria-agent': 'lazgate'}}
        with patch.object(host, 'PROVISIONING_ROOT', str(work)), patch.object(host, 'OWNERS', str(owners)), patch.object(host, 'registry', return_value={'components': {'hysteria': item}}), patch.object(host, 'save'), patch.object(host, 'ownership', return_value=str(marker)), patch.object(host, 'bootstrap_owner'), patch.object(host, 'invoke_saved'), patch.object(host, 'clean_shared'), patch.object(host, 'update_cleanup_guard'), patch.object(host, 'clean_account') as account, patch.object(host, 'remove') as remove:
            with self.assertRaisesRegex(RuntimeError, 'unrecognized provisioning state'):
                host.cleanup('hysteria', identity)
            account.assert_not_called()
            self.assertNotIn(unittest.mock.call('/etc/sudoers.d/lazgate-hysteria-agent'), remove.call_args_list)

    @unittest.skipUnless(os.geteuid() == 0, "requires disposable root fixture")
    def test_cleanup_finalization_and_lost_reply(self):
        import uuid
        identity, operation = str(uuid.uuid4()), str(uuid.uuid4())
        receipts = self.temp.name + '/receipts'
        source = pathlib.Path(self.temp.name, 'procedure.sh')
        source.write_text('fixture')
        events = []
        def finish():
            result = json.loads(pathlib.Path(receipts, identity, 'result.json').read_text())
            self.assertEqual(result['state'], 'success')
            events.append('finish')
        with patch.object(host, 'CLEANUP_ROOT', receipts), patch.object(host.os, 'geteuid', return_value=0), patch.object(host.sys, 'argv', ['host', 'hysteria', 'cleanup', identity]), patch.dict(os.environ, {'LAZGATE_PROCEDURE_PATH': str(source), 'LAZGATE_OPERATION_ID': operation, 'LAZGATE_OPERATION_KIND': 'vpn.cleanup'}), patch.object(host, 'locked', side_effect=contextlib.nullcontext), patch.object(host, 'cleanup', return_value={'components': {}}) as cleanup, patch.object(host, 'remove_installation_operation_markers'), patch.object(host, 'final_cleanup') as final, patch.object(host, 'finish_cleanup_operation_marker', side_effect=finish), patch.object(host, 'acknowledge_cleanup', side_effect=RuntimeError('lost reply')):
            final.side_effect = RuntimeError('finalization failed')
            with self.assertRaisesRegex(RuntimeError, 'finalization failed'):
                host.main()
            self.assertEqual(events, [], 'marker finished before finalization')
            final.side_effect = None
            final.return_value = False
            with self.assertRaisesRegex(RuntimeError, 'lost reply'):
                host.main()
            self.assertEqual(events, ['finish'])
            cleanup.reset_mock()
            final.reset_mock()
            with self.assertRaisesRegex(RuntimeError, 'lost reply'):
                host.main()
            cleanup.assert_not_called()
            final.assert_not_called()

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

    def test_unregistered_amnezia_requires_positive_consumer_evidence(self):
        for reason, expected in [('remaining tunnel configuration', []),
                                 ('', ['unknown provenance: amnezia-tools']),
                                 (PermissionError('inventory denied'), ['inventory denied'])]:
            with self.subTest(reason=reason), contextlib.ExitStack() as stack:
                stack.enter_context(patch.object(host, 'exists_before', side_effect=lambda c: c == 'amnezia-tools'))
                stack.enter_context(patch.object(host, 'amnezia_consumers', side_effect=[reason]))
                clean = stack.enter_context(patch.object(host, 'clean_update_data'))
                remove = stack.enter_context(patch.object(host, 'remove'))
                execute = stack.enter_context(patch.object(host, 'invoke_saved'))
                errors = []
                state = {'components': {}}
                host.clean_shared(state, errors)
                self.assertEqual(errors, expected)
                self.assertEqual(state['components'], {})
                execute.assert_not_called()
                self.assertNotIn(('amnezia-tools',), [call.args for call in clean.call_args_list])
                self.assertFalse(any('amnezia-tools' in call.args[0] for call in remove.call_args_list))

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
                    def run(*args, purpose):
                        self.assertTrue(purpose)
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


class ReinstallationCleanupTests(unittest.TestCase):
    setUp = HostTests.setUp
    @unittest.skipUnless(os.geteuid() == 0, "root-owned host fixture")
    def test_cleanup_selects_current_owner_and_rejects_foreign(self):
        import uuid
        for phase in ('original', 'replacement', 'partial', 'foreign'):
            with self.subTest(phase=phase):
                original, replacement, operation, foreign = (str(uuid.uuid4()) for _ in range(4))
                actual = original if phase == 'original' else foreign if phase == 'foreign' else replacement
                owners = self.temp.name + '/owners'
                os.makedirs(owners, mode=0o700, exist_ok=True)
                marker = pathlib.Path(owners, 'lazgate-hysteria-agent')
                marker.write_text(original if phase == 'partial' else actual)
                os.chmod(marker, 0o600)
                intent = pathlib.Path(self.root, 'reinstall', original + '.json')
                intent.parent.mkdir(parents=True, exist_ok=True)
                os.chmod(self.root, 0o700)
                os.chmod(intent.parent, 0o700)
                intent.write_text(json.dumps(dict(component='hysteria', previous=original, next=replacement, operation_id=operation)))
                item = dict(origin='lazgate', phase='installing', versions={}, installation_id=actual, accounts={'lazgate-hysteria-agent': 'lazgate'})
                registry = {'components': {'hysteria': item}}
                lineage = json.dumps([dict(operation_id=operation, replacement_id=replacement)])
                def ownership(component, identity):
                    self.assertEqual(marker.read_text().strip(), identity)
                    return str(marker)
                with patch.object(host, 'OWNERS', owners), patch.object(host, 'registry', return_value=registry), patch.object(host, 'save'), patch.object(host, 'ownership', side_effect=ownership), patch.object(host, 'bootstrap_owner'), patch.object(host, 'invoke_saved') as resources, patch.object(host, 'clean_shared'), patch.object(host, 'clean_update_data'), patch.object(host, 'update_cleanup_guard'), patch.object(host, 'clean_account') as account, patch.object(host, 'remove'), patch.dict(os.environ, {'LAZGATE_CLEANUP_LINEAGE': lineage}):
                    if phase == 'foreign':
                        with self.assertRaisesRegex(RuntimeError, 'another installation'):
                            host.cleanup('hysteria', original)
                        resources.assert_not_called()
                        account.assert_not_called()
                    else:
                        host.cleanup('hysteria', original)
                        self.assertNotIn('hysteria', registry['components'])
                        resources.assert_called_once()
                        account.assert_called_once()

if __name__ == '__main__': unittest.main()
