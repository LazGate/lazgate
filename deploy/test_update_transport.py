import contextlib
import json
import os
from pathlib import Path
import re
import stat
import tempfile
import unittest
from unittest import mock

SOURCE = Path(__file__).resolve().parents[1] / 'internal/server/agent/provisioning/uninstall/transport_migration.py'
UTILS = '/usr/local/bin/lazgate-cascade-utils'


class TransportMigrationTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        assets = root / 'updates' / 'fixture' / 'assets'
        assets.mkdir(parents=True)
        env = mock.patch.dict(os.environ, {'LAZGATE_UPDATE_ASSETS': str(assets)})
        env.start()
        self.addCleanup(env.stop)
        (assets.parent / 'state.json').write_text(json.dumps({'services_before': {
            'lazgate-cascade-routing.service': 'active', 'laz-masque.service': 'active',
            'awg-quick@awg0.service': 'inactive',
        }}))
        self.snapshot = root / 'routing.json'
        self.snapshot.write_text('{"sources":[{"name":"amnezia"},{"name":"masque"}]}\n')
        conf = root / 'masque.toml'
        conf.touch()
        self.binaries = (root / 'masque', root / 'probe')
        stage = (root / 'new-server', root / 'new-probe')
        for path in (*self.binaries, *stage):
            path.write_bytes(path.name.encode())
        self.original = [path.read_bytes() for path in self.binaries]
        self.calls = []
        self.failure = None
        self.active = set()
        self.ns = dict(__name__='transport_test', os=os, pathlib=__import__('pathlib'), json=json,
                       tempfile=tempfile, stat=stat, re=re)
        exec(SOURCE.read_text(), self.ns)
        self.ns.update(ROOT=str(root), CASCADE_SNAPSHOT=str(self.snapshot), MASQUE_CONF=str(conf),
                       MASQUE_BINARIES=tuple(map(str, self.binaries)),
                       MASQUE_LINK=str(root / 'masque0.conf'), MASQUE_TARGET=str(root / 'masque-routing.json'),
                       present=os.path.lexists, safe=lambda *args: None,
                       private_directory=lambda path: Path(path).mkdir(exist_ok=True),
                       atomic=lambda path, data: Path(path).write_bytes(data),
                       transport_file=lambda path: Path(path).read_bytes(),
                       transport_release_host_lock=contextlib.nullcontext,
                       cascade_restart_dropin=lambda unit, install: False,
                       transport_stage_masque=lambda directory: self.stage(stage),
                       registry=lambda: {'components': {'masque': {'phase': 'installed', 'origin': 'lazgate'}}},
                       run=self.run_fake, transport_service_active=lambda unit: unit in self.active)

    def stage(self, stage):
        self.calls.append(('check staged MASQUE',))
        return tuple(map(str, stage))

    def run_fake(self, *args, purpose):
        self.assertTrue(purpose)
        self.calls.append(args)
        if args == (UTILS, 'apply', str(self.snapshot)) and self.failure == 'route':
            raise RuntimeError('no external route')
        if args[0] == 'curl' and self.failure == 'readiness':
            self.failure = None
            raise RuntimeError('MASQUE readiness failed')
        if args[:2] == ('systemctl', 'start'):
            self.active.add(args[2])
        if args[:2] == ('systemctl', 'stop'):
            self.active.discard(args[2])
        return ''

    def test_cascade_reuses_the_normal_apply_and_verify_path(self):
        before = self.snapshot.read_bytes()
        self.ns['cascade_transport_migrate']('cascade')
        self.assertEqual(self.calls, [(UTILS, 'apply', str(self.snapshot)), (UTILS, 'verify-transport')])
        self.assertEqual(before, self.snapshot.read_bytes())
        self.assertEqual(self.original, [path.read_bytes() for path in self.binaries])

    def test_mtu_migration_skips_verified_state_and_applies_missing_rules(self):
        verify = (UTILS, 'verify-transport')
        apply = (UTILS, 'apply', str(self.snapshot))
        self.ns['cascade_transport_migrate']('cascade', verify_first=True)
        self.assertEqual(self.calls, [verify])

        self.calls.clear()
        def missing_rules(*args, purpose):
            result = self.run_fake(*args, purpose=purpose)
            if args == verify and apply not in self.calls:
                raise RuntimeError('missing TCPMSS rules')
            return result
        self.ns['run'] = missing_rules
        self.ns['cascade_transport_migrate']('cascade', verify_first=True)
        self.assertEqual(self.calls, [verify, apply, verify])

    def test_cascade_apply_error_resumes_previously_running_services(self):
        self.failure = 'route'
        with self.assertRaisesRegex(RuntimeError, 'no external route'):
            self.ns['cascade_transport_migrate']('cascade')
        self.assertEqual({'lazgate-cascade-routing.service', 'laz-masque.service'}, self.active)
        self.assertNotIn((UTILS, 'verify-transport'), self.calls)

    def test_standalone_masque_readiness_error_restores_the_original_binaries(self):
        self.failure = 'readiness'
        with self.assertRaisesRegex(RuntimeError, 'MASQUE readiness failed'):
            self.ns['cascade_transport_migrate']('masque')
        self.assertEqual(self.original, [path.read_bytes() for path in self.binaries])
        self.assertEqual({'laz-masque.service'}, self.active)
        self.ns['cascade_transport_migrate']('masque')
        self.assertEqual([b'new-server', b'new-probe'], [path.read_bytes() for path in self.binaries])
