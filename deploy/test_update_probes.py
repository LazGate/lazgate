import json
import os
import sys
import tempfile
from pathlib import Path
from unittest import TestCase
from unittest.mock import patch
import test_update_migrations as shared

ex,life=shared.executor,shared.life

class Probes(TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory();self.addCleanup(self.temp.cleanup)
        self.root=str(Path(self.temp.name).resolve())
        # Real pipes and subprocesses; preserve any existing descriptor 7.
        try:saved=os.dup(7)
        except OSError:saved=None
        fd=os.open(os.devnull,os.O_RDONLY);os.dup2(fd,7)
        if fd!=7:os.close(fd)
        def restore():
            if saved is not None:os.dup2(saved,7);os.close(saved)
            else:os.close(7)
        self.addCleanup(restore)
        for p in (patch.object(life,'private_directory',side_effect=lambda path:Path(path).mkdir(parents=True,exist_ok=True)),patch.object(ex,'PROBE_DIRECTORY',self.root)):
            p.start();self.addCleanup(p.stop)

    def events(self):
        with ex.journal_db(self.root) as db:return [json.loads(row[0]) for row in db.execute('SELECT payload FROM events ORDER BY seq')]

    def test_probe_retains_real_stderr_and_exit_code(self):
        with self.assertRaisesRegex(RuntimeError,'missing shared library'):
            ex.probe([sys.executable,'-c','import sys; sys.stderr.write("missing shared library\\n"); sys.exit(7)'])
        events=self.events()
        self.assertIn('missing shared library',''.join(e['output'] for e in events))
        self.assertEqual(events[-1]['action']['exit_code'],7)
        self.assertEqual(events[-1]['action']['state'],'failed')

    def test_parse_stdout_is_separate_from_masked_stderr(self):
        result=ex.probe([sys.executable,'-c','import sys; print("{\\"ok\\":true}"); sys.stderr.write("psk=fixture-canary\\n")'])
        self.assertEqual(json.loads(result),{'ok':True})
        self.assertNotIn('fixture-canary',json.dumps(self.events()))
        self.assertNotIn(b'fixture-canary',Path(self.root,'journal.sqlite').read_bytes())

    def test_syntax_error_and_timeout_have_terminal_journal_entries(self):
        path=Path(self.root,'bad.sh');path.write_text('if\n')
        with self.assertRaises(RuntimeError):ex.run(self.root,['bash','-n',str(path)],'Check migration syntax')
        self.assertIn('syntax error',''.join(e['output'] for e in self.events()))
        with self.assertRaises(TimeoutError):ex.run(self.root,[sys.executable,'-c','import time; print("before timeout",flush=True);time.sleep(10)'],'Check timeout',capture=True,timeout=0.1)
        self.assertEqual(self.events()[-1]['action']['state'],'failed')
        self.assertIn('before timeout',''.join(e['output'] for e in self.events()))

class ArtifactAcknowledgement(TestCase):
    def test_ack_removes_only_assets_and_can_be_repeated(self):
        with tempfile.TemporaryDirectory() as name:
            root=Path(name).resolve();directory=root/'operation';directory.mkdir();assets=directory/'assets';assets.mkdir();(assets/'binary').write_bytes(b'large fixture')
            (directory/'state.json').write_text('{"state":"success"}')
            (directory/'plan.json').write_text('{}');(directory/'executor.py').write_text('diagnostic source')
            (root/'update-block.json').write_text('{"operation_id":"fixture"}')
            with patch.object(ex,'ROOT',str(root)),patch.object(ex,'journal_page',return_value={'events':[]}),patch.object(life,'private_directory',side_effect=lambda path:Path(path).mkdir(parents=True,exist_ok=True)):
                ex.acknowledge(str(directory),'fixture');ex.acknowledge(str(directory),'fixture')
            self.assertFalse(assets.exists());self.assertTrue((directory/'plan.json').exists());self.assertTrue((directory/'executor.py').exists())
            self.assertTrue(json.loads((directory/'state.json').read_text())['acknowledged'])
            self.assertFalse((root/'update-block.json').exists())

    def test_unacknowledged_journal_retains_assets(self):
        with patch.object(ex,'journal_page',return_value={'events':[{}]}),patch.object(life,'remove') as remove:
            with self.assertRaises(RuntimeError):ex.acknowledge('/fixture','id')
            remove.assert_not_called()
