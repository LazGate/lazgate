#!/usr/bin/env python3
"""Build release metadata from this checkout and already built release assets."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import migration_tool

ROOT = Path(__file__).resolve().parent.parent
BINARIES = {'lazgate': 'laz', 'hysteria-agent': 'lazgate-hysteria-agent', 'amnezia-agent': 'lazgate-amnezia-agent', 'masque-agent': 'lazgate-masque-agent', 'shoes-agent': 'lazgate-shoes-agent', 'cascade': 'lazgate-cascade-utils'}
PROVENANCE = {'hysteria-agent': 'hysteria', 'amnezia-agent': 'amnezia', 'masque-agent': 'masque', 'shoes-agent': 'shoes', 'cascade': 'cascade'}
STOPS = {'lazgate': ['lazgate.service', 'lazgate-updater.service'], 'hysteria-agent': ['lazgate-hysteria-agent.service'], 'amnezia-agent': ['lazgate-amnezia-agent.service'], 'masque-agent': ['lazgate-masque-agent.service'], 'shoes-agent': ['lazgate-shoes-agent.service'], 'hysteria-cascade': ['hysteria-server.service'], 'cascade': [ 'lazgate-cascade-utils.service', 'lazgate-cascade-routing.service']}

def build(version, output):
    if any(output.glob('*-linux-arm*')) or any(output.glob('*-linux-aarch64*')):
        raise ValueError('Remove stale ARM artifacts from the release directory before packaging')
    policy = json.loads((ROOT / 'deploy/update-policy.json').read_text())
    migration_tool.check_released(ROOT, ROOT / 'deploy/migrations')
    subprocess.run(['python3', str(ROOT / 'deploy/migration_tool.py'), '--output', str(output)], check=True)
    subprocess.run(['go', 'run', './tools/uninstall-gen', '-release-out', str(output)], cwd=ROOT, check=True)
    catalogue = json.loads((output / 'migrations.json').read_text())
    def artifact(name):
        path = output / name
        return dict(name=name, sha256=hashlib.sha256(path.read_bytes()).hexdigest())
    components, order = {}, []
    tags = migration_tool.release_baseline_tags(ROOT)
    for component in policy['component_order']:
        migration = catalogue[component]
        baseline = {}
        for tag in tags:
            paths = subprocess.check_output(['git', 'ls-tree', '-r', '--name-only', tag, '--', 'deploy/migrations/' + component], cwd=ROOT, text=True).splitlines()
            baseline[tag] = [component + '/' + Path(p).name for p in paths if p.endswith('.sh')]
        baseline[version] = [step['label'] for step in migration['steps']]
        item = dict(version=version, sources=dict(min=policy['minimum_source'], max=version), binaries={} if component == 'hysteria-cascade' else {'amd64': artifact(BINARIES[component]+'-linux-amd64')}, migrations=artifact(migration['artifact']), steps=migration['steps'], baselines=baseline, stops=STOPS[component])
        if component == 'hysteria-cascade':
            item['configuration_only'] = True
        elif component == 'lazgate':
            item['updater_binaries'] = {'amd64': artifact('lazgate-updater-linux-amd64')}
        else:
            files = list(output.glob(PROVENANCE[component]+'-uninstaller-*.sh'))
            if len(files) != 1:
                raise ValueError('release output must contain exactly one current uninstaller')
            path = files[0]
            item['uninstaller'] = dict(version=path.name.removeprefix(PROVENANCE[component]+'-uninstaller-').removesuffix('.sh'), artifact=artifact(path.name))
        components[component] = item
        for step in migration['steps']:
            if step['phase'] == 'pre':
                order.append(dict(component=component, action='migrate', label=step['label']))
        if component == 'lazgate':
            order.append(dict(component=component, action='replace-updater'))
        order.append(dict(component=component, action='verify' if component == 'hysteria-cascade' else 'replace'))
        for step in migration['steps']:
            if step['phase'] == 'post':
                order.append(dict(component=component, action='migrate', label=step['label']))
    # Explicit order may be supplied for transitions requiring cross-component
    # interleaving. The Go validator rejects missing dependencies or wrong phases.
    order = policy.get('order', order)
    release = dict(schema=1, version=version, agent_compatibility=dict(min=policy['minimum_agent'],max=version), server_compatibility=dict(min=policy['minimum_server'],max=version), components=components, order=order)
    # Panels through 0.1.19 reject unknown components even for self-update.
    # Derive the legacy view from the same artifacts and validate both views.
    legacy = dict(release, components={k:v for k,v in components.items() if k != 'shoes-agent'},
                  order=[s for s in order if s['component'] != 'shoes-agent'])
    for filename, manifest in [('release-v2.json', release), ('release.json', legacy)]:
        path = output / filename
        path.write_text(json.dumps(manifest, sort_keys=True, indent=2)+'\n')
        subprocess.run(['go','run','./tools/release-check',str(path)],cwd=ROOT,check=True)
    (output/'checksums.txt').write_text(''.join(hashlib.sha256(p.read_bytes()).hexdigest()+'  '+p.name+'\n' for p in sorted(output.iterdir()) if p.is_file() and p.name!='checksums.txt'))

if __name__ == '__main__':
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('--version',required=True)
    p.add_argument('--output',type=Path,required=True)
    args=p.parse_args()
    build(args.version,args.output.resolve())
