import copy
import tempfile
from pathlib import Path
import unittest
from unittest.mock import patch
import network as n


class NetworkTests(unittest.TestCase):
    def setUp(self):
        self.before = dict(interface='ens3', driver='virtio_net', fixed=['gso'], max_queues=2,
                           values=dict(buffers={'rmem_max': 8000000}, napi={'gro_flush_timeout': 0},
                                       queues={'combined': 1}, affinity={'rx-0/rps_cpus': '0'},
                                       coalesce={'tx-frames': 1}, offloads={'gso': 'on'}))

    def test_unavailable_queue_mask(self):
        with tempfile.TemporaryDirectory() as root:
            dev = Path(root) / 'eth0'
            (dev / 'device/driver').mkdir(parents=True)
            (dev / 'queues/rx-0').mkdir(parents=True)
            (dev / 'queues/tx-0').mkdir(parents=True)
            (dev / 'type').write_text('1')
            (dev / 'mtu').write_text('1500')
            (dev / 'queues/rx-0/rps_cpus').write_text('0')
            (dev / 'queues/tx-0/xps_cpus').symlink_to('absent')
            for key in n.BUFFERS:
                (Path(root) / key).write_text('212992')
            with patch.object(n, 'NET', Path(root)), patch.object(n, 'CORE', Path(root)), \
                    patch.object(n, 'optional', return_value=''), \
                    patch.object(n.os, 'sched_getaffinity', return_value={0}, create=True):
                snapshot = n.inspect('eth0')
            self.assertEqual(snapshot['values']['affinity'], {'rx-0/rps_cpus': '0'})
            with self.assertRaises(ValueError):
                n.validate(snapshot, {'affinity': {'tx-0/xps_cpus': '1'}})

    def test_validate(self):
        for invalid in [dict(queues={'combined': 3}), dict(affinity={'../bad': '1'}),
                        dict(buffers={'rmem_max': 1}), dict(napi={'gro_flush_timeout': True}),
                        dict(offloads={'gso': 'off'}), dict(napi={'unknown': 1}), dict(sysctl={})]:
            with self.assertRaises(ValueError):
                n.validate(self.before, invalid)

    def test_group_recovery(self):
        state=copy.deepcopy(self.before)
        def change(name,group,values):
            state['values'][group].update(values)
            if group=='coalesce' and values['tx-frames']==0:
                raise ValueError('unsupported')
        with patch.object(n,'inspect',return_value=state),patch.object(n,'change',side_effect=change):
            accepted,warnings=n.apply_groups(self.before,dict(coalesce={'tx-frames':0},napi={'gro_flush_timeout':800000}))
        self.assertEqual(warnings,['coalesce'])
        self.assertEqual(accepted,dict(napi={'gro_flush_timeout':800000}))
        self.assertEqual(state['values']['coalesce'],{'tx-frames':1})

    def test_rollback_order(self):
        with patch.object(n,'change') as change:
            n.restore(dict(disable=False,before=self.before,changes={'queues':{'combined':2}}))
        self.assertEqual([x.args[1] for x in change.call_args_list],['queues','affinity'])

    def test_no_guessing(self):
        with patch.object(n,'physical',return_value=False),patch.object(n,'NET') as net,patch.object(n,'run',return_value='[]'):
            net.iterdir.return_value=[]
            self.assertTrue(n.inspect('')['ambiguous'])
            with self.assertRaises(ValueError):
                n.inspect('lo')
