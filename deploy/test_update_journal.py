import json
from pathlib import Path
import tempfile
import unittest
import uuid
from unittest.mock import patch, Mock
import test_update_migrations as shared

ex, life = shared.executor, shared.life

class Journal(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root=str(Path(self.temp.name).resolve())
        p=patch.object(life,'private_directory',side_effect=lambda path:Path(path).mkdir(parents=True,exist_ok=True))
        p.start();self.addCleanup(p.stop)

    def action(self,state='done'):
        return dict(id=str(uuid.uuid4()),state=state,output='a'*6000+ex.OUTPUT_OMITTED+'z'*6000)

    def test_large_journal_is_paged_and_never_deleted_without_ack(self):
        identities=[]
        for _ in range(510):
            action=self.action();identities.append(action['id'])
            ex.journal_emit(self.root,action,'text\n')
        first=ex.journal_page(self.root)
        self.assertEqual(first,ex.journal_page(self.root))
        with ex.journal_db(self.root) as db:
            self.assertEqual(db.execute('SELECT count(*) FROM events').fetchone()[0],510)
        received=[]
        while True:
            page=ex.journal_page(self.root)
            self.assertLess(len(json.dumps(page).encode()),ex.JOURNAL_PAGE_BYTES+1024)
            if not page['events']:break
            received.extend(e['action']['id'] for e in page['events'])
            ex.journal_ack(self.root,page['through'])
            ex.journal_ack(self.root,page['through'])
        self.assertEqual(received,identities)
        with ex.journal_db(self.root) as db:
            self.assertEqual(db.execute('SELECT count(*) FROM events').fetchone()[0],0)
            self.assertEqual(db.execute('SELECT count(*) FROM actions').fetchone()[0],0)
        with self.assertRaises(RuntimeError):ex.journal_ack(self.root,page['through']+1)

    def test_ack_does_not_remove_new_events_or_interruption_evidence(self):
        action=self.action('running')
        ex.journal_emit(self.root,action,'before')
        page=ex.journal_page(self.root)
        ex.journal_emit(self.root,action,'after')
        ex.journal_ack(self.root,page['through'])
        ex.journal_interrupted(self.root)
        rest=ex.journal_page(self.root)['events']
        self.assertEqual([e['output'] for e in rest],['after',''])
        self.assertEqual(rest[-1]['action']['state'],'interrupted')
        self.assertNotIn('exit_code',rest[-1]['action'])

    def test_legacy_previews_are_imported_once_without_claiming_full_output(self):
        action=self.action()
        legacy={'actions':[action]}
        ex.journal_import_legacy(self.root,legacy)
        first=ex.journal_page(self.root)
        self.assertFalse(first['events'][0]['action']['full_output'])
        self.assertEqual(first['events'][0]['output'],'')
        ex.journal_ack(self.root,first['through'])
        ex.journal_import_legacy(self.root,legacy)
        self.assertEqual(ex.journal_page(self.root)['events'],[])

    def test_complete_output_is_durable_and_preview_is_bounded(self):
        chunks=[b'begin\n']+[b'x'*4096]*30+[b'\nlast error\n']
        process=Mock();process.stdout.read1.side_effect=chunks+[b''];process.wait.return_value=0
        with patch.object(ex.subprocess,'Popen',return_value=process):
            ex.run(self.root,['fixture'],'fixture')
        collected=[]
        while True:
            page=ex.journal_page(self.root)
            if not page['events']:break
            for event in page['events']:
                collected.append(event['output'])
                self.assertLessEqual(len(event['action'].get('output','').encode()),12000+len(ex.OUTPUT_OMITTED))
            ex.journal_ack(self.root,page['through'])
        self.assertEqual(''.join(collected),b''.join(chunks).decode())

    def test_known_values_with_shared_prefix_do_not_leak_the_longer_suffix(self):
        with patch.object(ex,'EXECUTION_SECRETS',['canary','canary-value']):
            redactor=ex.StreamRedactor()
            output=redactor.feed(b'canary')+redactor.feed(b'-value\n')+redactor.feed(b'',final=True)
            self.assertEqual(output,'<redacted>\n')

    def test_secrets_are_masked_before_any_disk_write_across_all_split_positions(self):
        source=b'normal\ncanary-value\nhttps://user:pass@example.test\n-----BEGIN PRIVATE KEY-----\nkeydata\n-----END PRIVATE KEY-----\nfinal diagnostic\ntoken=hidden\n  continuation-canary\n'
        for step in (1,2,7,4096):
            with self.subTest(step=step),patch.object(ex,'EXECUTION_SECRETS',['canary-value']):
                redactor=ex.StreamRedactor()
                pieces=[redactor.feed(source[i:i+step]) for i in range(0,len(source),step)]
                pieces.append(redactor.feed(b'',final=True))
                result=''.join(pieces)
                for forbidden in ('canary-value','hidden','user:pass','keydata','continuation-canary'):
                    self.assertNotIn(forbidden,result)
                self.assertIn('final diagnostic\n',result)
                self.assertTrue(result.startswith('normal\n'))
                for piece in pieces:
                    if piece:ex.journal_emit(self.root,self.action(),piece)
        raw=Path(self.root,'journal.sqlite').read_bytes()
        for forbidden in (b'canary-value',b'hidden',b'user:pass',b'keydata',b'continuation-canary'):
            self.assertNotIn(forbidden,raw)

if __name__=='__main__':unittest.main()

class UnknownCredentials(unittest.TestCase):
    setUp = Journal.setUp
    def test_unknown_labels_never_reach_sqlite_even_one_byte_at_a_time(self):
        labels = ['psk=', 'api_key=', 'Cookie: ', 'passwd=', 'password=', 'pass-hash=',
                  'password_hash=', 'private key=', 'preshared_key=', 'pre-shared key=',
                  'header_protection-key=', 'secret_key=', 'encryption-key=', 'sshkey=',
                  'Authorization: ', 'invite_code=', 'Bearer ', '--api-key ']
        for number, label in enumerate(labels):
            value = 'fixture-sensitive-value-%d' % number
            source = ('diagnostic\n' + label + value + '\n').encode()
            for size in (1, 2, 7, 4096):
                process=Mock();process.stdout.read1.side_effect=[source[i:i+size] for i in range(0,len(source),size)]+[b''];process.wait.return_value=0
                with self.subTest(label=label,size=size), patch.object(ex.subprocess,'Popen',return_value=process):
                    ex.run(self.root,['fixture'],'fixture')
                    with ex.journal_db(self.root) as db:
                        for payload, in db.execute('SELECT payload FROM events'):
                            self.assertNotIn(value,payload)
                    self.assertNotIn(value.encode(),Path(self.root,'journal.sqlite').read_bytes())
