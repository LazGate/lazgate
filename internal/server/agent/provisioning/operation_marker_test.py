import json
import io
import importlib.util
import pathlib
import tempfile
import unittest
import uuid
from unittest import mock

spec = importlib.util.spec_from_file_location('marker', pathlib.Path(__file__).with_name('operation_marker.py'))
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)

class Markers(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        m.ROOT = str(pathlib.Path(self.tmp.name).resolve() / 'operations')
        self.first, self.second = str(uuid.uuid4()), str(uuid.uuid4())
        self.kind = 'amneziawg.install'

    def test_initial_probe_is_read_only_and_missing_is_not_failure(self):
        output = io.StringIO()
        with mock.patch('sys.stdout', output):
            m.marker('probe', self.kind, self.first)
        self.assertEqual(output.getvalue(), 'LAZGATE_MARKER_ABSENT\n')
        self.assertFalse(pathlib.Path(m.ROOT).exists())
        m.marker('claim', self.kind, self.first)
        m.marker('probe', self.kind, self.first)
        output = io.StringIO()
        with mock.patch('sys.stdout', output):
            m.marker('probe', self.kind, self.second)
        self.assertEqual(output.getvalue(), 'LAZGATE_MARKER_DIFFERENT\n')

    def test_cleanup_success_receipt_allows_only_result_replay(self):
        m.CLEANUP_ROOT = str(pathlib.Path(self.tmp.name).resolve() / 'receipts')
        receipt = pathlib.Path(m.CLEANUP_ROOT, str(uuid.uuid4()))
        receipt.mkdir(parents=True, mode=0o700)
        receipt.parent.chmod(0o700)
        result = receipt / 'result.json'
        kind = 'vpn.cleanup'
        def write(state='success', identity=None):
            result.write_text(json.dumps(dict(state=state, operation_id=identity or self.first, operation_kind=kind)))
            result.chmod(0o600)
        for state in ('running', 'failed'):
            write(state)
            with self.assertRaisesRegex(RuntimeError, 'missing'):
                m.marker('check', kind, self.first)
        write(identity=self.second)
        with self.assertRaisesRegex(RuntimeError, 'missing'):
            m.marker('check', kind, self.first)
        write()
        m.marker('check', kind, self.first)
        self.assertFalse(pathlib.Path(m.ROOT).exists())
        m.marker('claim', kind, self.first)
        m.marker('finish', kind, self.first)
        m.marker('check', kind, self.first)
        m.marker('claim', kind, self.second)
        with self.assertRaisesRegex(RuntimeError, 'differs'):
            m.marker('check', kind, self.first)

    def test_uncertain_dispatch_retries_only_pinned_remote_generation(self):
        baseline = m.generation(self.kind)
        # Command was never received; retry creates the first marker.
        m.marker('claim', self.kind, self.first, expected=baseline)
        # Lost result after creation is equally safe.
        m.marker('claim', self.kind, self.first, expected=baseline)
        m.marker('finish', self.kind, self.first)
        next_baseline = m.generation(self.kind)
        m.marker('claim', self.kind, self.second, expected=next_baseline)
        m.marker('finish', self.kind, self.second)
        # A newer operation ran and finished before the delayed command arrived.
        with self.assertRaisesRegex(RuntimeError, 'changed since admission'):
            m.marker('claim', self.kind, str(uuid.uuid4()), expected=next_baseline)

    def test_claim_check_finish_and_lost_ack(self):
        m.marker('claim', self.kind, self.first)
        m.marker('claim', self.kind, self.first)
        m.marker('check', self.kind, self.first)
        m.marker('finish', self.kind, self.first)
        m.marker('finish', self.kind, self.first)
        paths = list(pathlib.Path(m.ROOT).glob(self.kind + '_finished_*'))
        self.assertEqual(len(paths), 1)
        self.assertEqual(paths[0].read_text().strip(), self.first)
        with self.assertRaisesRegex(RuntimeError, 'already finished'):
            m.marker('claim', self.kind, self.first)
        with self.assertRaisesRegex(RuntimeError, 'missing'):
            m.marker('check', self.kind, self.first)

    def test_transfer_requires_expected_owner(self):
        m.marker('claim', self.kind, self.first)
        with self.assertRaisesRegex(RuntimeError, 'another operation'):
            m.marker('claim', self.kind, self.second)
        m.marker('claim', self.kind, self.second, self.first)
        with self.assertRaisesRegex(RuntimeError, 'differs'):
            m.marker('check', self.kind, self.first)
        m.marker('check', self.kind, self.second)
        with self.assertRaisesRegex(RuntimeError, 'differs'):
            m.marker('remove', self.kind, self.first)

    def test_missing_marker_is_never_recreated_by_continue(self):
        with self.assertRaisesRegex(RuntimeError, 'missing'):
            m.marker('check', self.kind, self.first)
        self.assertFalse(pathlib.Path(m.ROOT).exists())

    def test_new_operation_after_finish_does_not_revive_old_one(self):
        m.marker('claim', self.kind, self.first)
        m.marker('finish', self.kind, self.first)
        m.marker('claim', self.kind, self.second)
        m.marker('finish', self.kind, self.first)  # Lost ACK must preserve the newer marker.
        with self.assertRaisesRegex(RuntimeError, 'differs'):
            m.marker('check', self.kind, self.first)
        m.marker('check', self.kind, self.second)

    def test_other_operation_types_are_independent(self):
        m.marker('claim', self.kind, self.first)
        m.marker('claim', 'amneziawg.update', self.second)
        m.marker('check', self.kind, self.first)
        m.marker('check', 'amneziawg.update', self.second)

    def test_reinstall_finish_removes_only_own_intent(self):
        import json
        m.marker('claim', 'amneziawg.reinstall', self.first)
        intents = pathlib.Path(m.ROOT).parent / 'reinstall'
        intents.mkdir(mode=0o700)
        for identity in (self.first, self.second):
            path = intents / (identity + '.json')
            path.write_text(json.dumps({'operation_id': identity}))
            path.chmod(0o600)
        m.marker('finish', 'amneziawg.reinstall', self.first)
        m.marker('finish', 'amneziawg.reinstall', self.first)
        self.assertFalse((intents / (self.first + '.json')).exists())
        self.assertTrue((intents / (self.second + '.json')).exists())

    def test_explicit_reinstallation_transfer_accepts_only_previous_or_absent(self):
        kind = 'hysteria2.reinstall'
        m.marker('claim', kind, self.first)
        m.marker('replace', kind, self.second, self.first)
        m.marker('check', kind, self.second)
        with self.assertRaisesRegex(RuntimeError, 'another operation'):
            m.marker('replace', kind, self.first, str(uuid.uuid4()))
        m.marker('remove', kind, self.second)
        m.marker('replace', kind, self.second, self.first)
        m.marker('check', kind, self.second)

    def test_retire_never_removes_another_operation(self):
        m.marker('retire', self.kind, self.first)
        m.marker('claim', self.kind, self.second)
        with self.assertRaisesRegex(RuntimeError, 'differs'):
            m.marker('retire', self.kind, self.first)
        m.marker('check', self.kind, self.second)

    def test_symlink_is_rejected(self):
        pathlib.Path(m.ROOT).mkdir(mode=0o700)
        target = pathlib.Path(self.tmp.name) / 'foreign'
        target.write_text(self.first)
        pathlib.Path(m.ROOT, self.kind).symlink_to(target)
        with self.assertRaisesRegex(RuntimeError, 'Unsafe'):
            m.marker('claim', self.kind, self.first)
        self.assertEqual(target.read_text(), self.first)

    def test_cleanup_preserves_own_marker_and_neighbours(self):
        host_spec = importlib.util.spec_from_file_location('host', pathlib.Path(__file__).parent / 'uninstall' / 'host.py')
        host = importlib.util.module_from_spec(host_spec)
        host_spec.loader.exec_module(host)
        host.ROOT = str(pathlib.Path(m.ROOT).parent)
        m.marker('claim', 'hysteria2.install', self.first)
        m.marker('claim', 'hysteria2.uninstall', self.second)
        m.marker('claim', 'amneziawg.install', self.first)
        with mock.patch.dict(host.os.environ, {'LAZGATE_OPERATION_KIND': 'hysteria2.uninstall', 'LAZGATE_OPERATION_ID': self.second}):
            host.remove_installation_operation_markers('hysteria')
        self.assertFalse(pathlib.Path(m.ROOT, 'hysteria2.install').exists())
        m.marker('check', 'hysteria2.uninstall', self.second)
        m.marker('finish', 'hysteria2.uninstall', self.second)
        m.marker('check', 'amneziawg.install', self.first)

if __name__ == '__main__':
    unittest.main()
