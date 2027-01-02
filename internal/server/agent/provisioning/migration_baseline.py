"""Record covered labels only after the caller has verified fresh installation."""
import hashlib
import json
import os
import pathlib
import re
import subprocess
import sys
import lifecycle


def release_version(value):
    return value[1:] if value.startswith('v') else value


def baseline(component, manifest, binary):
    if component not in ('lazgate', 'hysteria-agent', 'amnezia-agent', 'masque-agent', 'shoes-agent', 'cascade', 'hysteria-cascade'):
        raise RuntimeError('invalid migration component')
    lifecycle.safe(manifest, False)
    lifecycle.safe(binary, False)
    release = json.loads(pathlib.Path(manifest).read_text())
    if component == 'hysteria-cascade' and component not in release['components']:
        return  # Historical descriptors have no labels for this component.
    target = release['components'][component]
    actual = subprocess.check_output([binary, '--version'], text=True).strip()
    if release_version(actual) != release_version(target['version']):
        raise RuntimeError('baseline version does not match installed binary')
    digest = hashlib.sha256(pathlib.Path(binary).read_bytes()).hexdigest()
    binaries = release['components']['hysteria-agent']['binaries'] if component == 'hysteria-cascade' else target['binaries']
    if digest not in {a['sha256'] for a in binaries.values()}:
        raise RuntimeError('baseline binary checksum mismatch')
    root = lifecycle.ROOT + '/migrations'
    with lifecycle.locked():
        lifecycle.private_directory(lifecycle.ROOT)
        lifecycle.private_directory(root)
        lifecycle.private_directory(root + '/' + component)
        os.sync()
        for step in target['steps']:
            prefix, name = step['label'].split('/')
            if prefix != component or not re.fullmatch(r'[0-9]{8}T[0-9]{6}Z-(pre|post)-[a-z][a-z0-9]*(?:-[a-z0-9]+)*\.sh', name) or not re.fullmatch('[a-f0-9]{64}', step['sha256']):
                raise RuntimeError('invalid migration baseline label')
            path = root + '/' + component + '/' + name + '.json'
            lifecycle.safe(path)
            if os.path.exists(path):
                if json.loads(pathlib.Path(path).read_text())['sha256'] != step['sha256']:
                    raise RuntimeError('migration checksum changed')
                continue
            lifecycle.atomic(path, (json.dumps(dict(label=step['label'], sha256=step['sha256'], source='fresh-install:' + release['version']), sort_keys=True) + '\n').encode())

if __name__ == '__main__':
    baseline(*sys.argv[1:])
