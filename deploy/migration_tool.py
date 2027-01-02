#!/usr/bin/env python3
"""Deterministic, repository-only migration compiler. No release downloads."""
import argparse
import datetime
import hashlib
import json
from pathlib import Path
import re
import subprocess

COMPONENTS = ('lazgate', 'hysteria-agent', 'amnezia-agent', 'masque-agent', 'shoes-agent', 'cascade', 'hysteria-cascade')
NAME = re.compile(r'([0-9]{8}T[0-9]{6}Z)-(pre|post)-[a-z][a-z0-9]*(?:-[a-z0-9]+)*\.sh')


def history(root):
    result = {}
    for component in COMPONENTS:
        steps = []
        for path in sorted((root / component).glob('*.sh')):
            match = NAME.fullmatch(path.name)
            if not match or path.is_symlink():
                raise ValueError('invalid migration: ' + str(path))
            datetime.datetime.strptime(match[1], '%Y%m%dT%H%M%SZ')
            body = path.read_bytes()
            subprocess.run(['bash', '-n', str(path)], check=True)
            label = component + '/' + path.name
            deps = []
            for line in body.decode().splitlines():
                if line.startswith('# requires: '):
                    deps.extend(line.removeprefix('# requires: ').split())
            steps.append(dict(label=label, phase=match[2], sha256=hashlib.sha256(body).hexdigest(), requires=deps, body=body.decode()))
        result[component] = steps
    known = {step['label']: step for steps in result.values() for step in steps}
    for steps in result.values():
        for step in steps:
            if len(set(step['requires'])) != len(step['requires']):
                raise ValueError('duplicate dependency: ' + step['label'])
            for dep in step['requires']:
                if dep not in known:
                    raise ValueError('unknown dependency: ' + dep)
    visiting, visited = set(), set()
    def visit(label):
        if label in visiting:
            raise ValueError('dependency cycle: ' + label)
        if label in visited:
            return
        visiting.add(label)
        for dep in known[label]['requires']:
            visit(dep)
        visiting.remove(label)
        visited.add(label)
    for label in known:
        visit(label)
    return result


def compile_script(steps):
    # Source files live inside subshell functions, never at top level. Registration
    # is data returned on demand, so sourcing has no side effects or exit.
    output = ['#!/bin/bash\n# Generated; source this file, then invoke a selected function.\n']
    for index, step in enumerate(steps):
        output.append('# BEGIN ' + step['label'] + ' sha256=' + step['sha256'] + '\n')
        output.append('lazgate_migration_' + str(index) + '() (\nset -euo pipefail\n' + step['body'] + '\n)\n')
        output.append('# END ' + step['label'] + '\n')
    output.append("lazgate_migration_catalogue() {\ncat <<'LAZGATE_MIGRATION_CATALOGUE'\n")
    output.append(json.dumps([{k: v for k, v in step.items() if k != 'body'} | {'function': 'lazgate_migration_' + str(i)} for i, step in enumerate(steps)], sort_keys=True, separators=(',', ':')))
    output.append('\nLAZGATE_MIGRATION_CATALOGUE\n}\n')
    return ''.join(output)


def release_baseline_tags(repo):
    # Rewording a commit changes its ID but preserves the entire released tree.
    git = ['git', '-C', str(repo)]
    history = set(subprocess.check_output([*git, 'log', '--format=%T', 'HEAD'], text=True).splitlines())
    tags = subprocess.check_output([*git, 'tag', '--list', 'v*'], text=True).splitlines()
    return [tag for tag in tags if subprocess.check_output(
        [*git, 'rev-parse', tag + '^{tree}'], text=True).strip() in history]


def check_released(repo, root):
    relative = root.relative_to(repo).as_posix()
    git = ['git', '-C', str(repo)]
    ancestors = set(release_baseline_tags(repo))
    tags = subprocess.check_output([*git, 'tag', '--list', 'v*'], text=True).splitlines()
    for tag in tags:
        paths = subprocess.check_output(['git', '-C', str(repo), 'ls-tree', '-r', '--name-only', tag, '--', relative], text=True).splitlines()
        for path in paths:
            if not path.endswith('.sh'):
                continue
            current = repo / path
            if tag not in ancestors and not current.is_symlink() and not current.exists():
                continue
            old = subprocess.check_output([*git, 'show', tag + ':' + path])
            if not current.is_file() or current.is_symlink() or current.read_bytes() != old:
                raise ValueError('released migration changed: ' + tag + ':' + path)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--root', type=Path, default=Path(__file__).resolve().parent / 'migrations')
    parser.add_argument('--output', type=Path)
    parser.add_argument('--check-history', action='store_true')
    parser.add_argument('--new', choices=COMPONENTS)
    parser.add_argument('--phase', choices=('pre', 'post'))
    parser.add_argument('--action')
    args = parser.parse_args()
    if args.new:
        if not args.phase or not args.action or not re.fullmatch('[a-z][a-z0-9]*(?:-[a-z0-9]+)*', args.action):
            parser.error('--new requires --phase and a lowercase kebab-case --action')
        name = datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ') + '-' + args.phase + '-' + args.action + '.sh'
        directory = args.root / args.new
        directory.mkdir(parents=True, exist_ok=True)
        with (directory / name).open('x') as out:
            out.write('# Idempotent migration: preserve settings and tolerate partial execution.\n# requires: \n')
        print(directory / name)
        return
    data = history(args.root)
    if args.check_history:
        check_released(Path(__file__).resolve().parent.parent, args.root.resolve())
    if args.output:
        args.output.mkdir(parents=True, exist_ok=True)
        catalogue = {}
        for component, steps in data.items():
            script = compile_script(steps)
            path = args.output / (component + '-migrations.sh')
            path.write_text(script)
            subprocess.run(['bash', '-n', str(path)], check=True)
            catalogue[component] = dict(artifact=path.name, sha256=hashlib.sha256(script.encode()).hexdigest(), steps=[{k: v for k, v in step.items() if k != 'body'} | {'function': 'lazgate_migration_' + str(i)} for i, step in enumerate(steps)])
        (args.output / 'migrations.json').write_text(json.dumps(catalogue, sort_keys=True, indent=2) + '\n')

if __name__ == '__main__':
    main()
