"""Check the pinned Hiddify parser/builder, without pretending to test its GUI.
Usage: python3 hiddify.py /path/to/v5.9.15/core-directory /temporary/fixture-directory
The core directory must contain hiddify-core and libcronet.so for Linux arm64.
"""
import json
import pathlib
import subprocess
import sys
import urllib.parse

core, work = [pathlib.Path(p).resolve() for p in sys.argv[1:]]
password = '11111111-1111-4111-8111-111111111111:test +/#?@:secret'
uri = ('hy2://' + urllib.parse.quote(password, safe='') + '@[2001:db8::1]:443/?' +
       urllib.parse.urlencode({'sni':'vpn.example','insecure':'0','obfs':'salamander','obfs-password':'test +/?'}) + '#%D0%A2%D0%B5%D1%81%D1%82')
(work/'input.txt').write_text(uri)

def run(*args):
    return subprocess.run(['docker','run','--rm','-v',str(core)+':/tool:ro',
        '-v',str(work)+':/work','-e','LD_LIBRARY_PATH=/tool','--entrypoint','/tool/hiddify-core',
        'debian:bookworm-slim',*args],check=True,capture_output=True,text=True).stdout

version = run('version')
assert 'v5.9.15' in version
run('parse','/work/input.txt','-o','/work/parsed.json')
run('build','-c','/work/parsed.json','-o','/work/built.json')
built = json.loads((work/'built.json').read_text())
out = next(o for o in built['outbounds'] if o['type']=='hysteria2')
assert out['password']==password
assert out['server']=='2001:db8::1'
assert out['obfs']=={'type':'salamander','password':'test +/?'}
assert out['tls']['server_name']=='vpn.example' and not out['tls'].get('insecure',False)
parsed = json.loads((work/'parsed.json').read_text())
parsed['route']={'rules':[{'domain':['sentinel.test'],'action':'reject'}],'final':out['tag']}
(work/'full.json').write_text(json.dumps(parsed))
run('build','--full-config','-c','/work/full.json','-o','/work/full-built.json')
assert 'sentinel.test' not in json.dumps(json.loads((work/'full-built.json').read_text())['route'])
print('PASS: Hiddify 5.9.15 HY2 credentials/IPv6/SNI/TLS/Salamander; confirmed routing replacement')
