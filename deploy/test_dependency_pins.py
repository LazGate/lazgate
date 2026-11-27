"""Offline checks for build dependency pins; no network resolution in CI."""
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[1]


class DependencyPinsTest(unittest.TestCase):
    def test_actions_are_commit_pinned(self):
        for path in (ROOT / '.github/workflows').glob('*.yml'):
            for action in re.findall(r'uses:\s*(\S+)', path.read_text()):
                if action.startswith('./'):
                    continue
                self.assertRegex(action, r'^[^@]+@[0-9a-f]{40}$', str(path))

    def test_docker_defaults_are_digest_pinned(self):
        source = (ROOT / 'deploy/dev/Dockerfile').read_text()
        args = dict(re.findall(r'^ARG (\w+)=(\S+)', source, re.M))
        stages = set()
        for image, stage in re.findall(r'^FROM (\S+) AS (\S+)', source, re.M):
            if image.startswith('${'):
                image = args[image[2:-1]]
            if image not in stages:
                self.assertRegex(image, r'@sha256:[0-9a-f]{64}$')
            stages.add(stage)
        self.assertRegex(args['DELVE_VERSION'], r'^v\d+\.\d+\.\d+$')
        compose = (ROOT / 'deploy/dev/compose.yml').read_text()
        self.assertIn('${LAZ_DEV_AWG_NODE_IMAGE:-' + args['NODE_IMAGE'] + '}', compose)

    def test_caddy_version_and_architecture_hashes(self):
        source = (ROOT / 'internal/installer/native.sh').read_text()
        self.assertNotIn('releases/latest', source)
        self.assertRegex(source, r'caddy_tag=v\d+\.\d+\.\d+')
        for arch in ('amd64', 'arm64'):
            self.assertRegex(source, arch + r'\) caddy_checksum=[0-9a-f]{128} ')
        self.assertIn('sha512sum --check --status', source)


if __name__ == '__main__':
    unittest.main()
