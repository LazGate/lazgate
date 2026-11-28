"""Opt-in pinned Mihomo parser/UAPI/network checks, outside the server module.
Run from the repository: python3 deploy/dev/clashmi-karing-check/check.py [--network]
Downloads source to a temporary directory; never touches a running LazGate stack.
"""
import argparse
import io
import os
import pathlib
import shutil
import subprocess
import tarfile
import tempfile
import urllib.request

PIN = '00a3b8f87cdd'
source = pathlib.Path(__file__).resolve().parent
repo = source.parents[2]
args = argparse.ArgumentParser()
args.add_argument('--network', action='store_true', help='also build Linux/arm64 core and run isolated Docker HY2/AWG probes')
options = args.parse_args()

def run(*command, cwd=repo, env=None):
    subprocess.run(command, cwd=cwd, env=env, check=True)

with tempfile.TemporaryDirectory(prefix='lazgate-clients-') as temporary:
    root = pathlib.Path(temporary).resolve()
    fixtures = root/'fixtures'
    env = dict(os.environ, LAZ_CLIENT_FIXTURE_DIR=str(fixtures))
    run('go','test','./internal/server/subscriptions','-run','TestClashMiKaringConnectionRepresentations|TestMihomoAWGParameters|TestAWGZeroPacketParametersWithoutHeaderProtection','-count=1',env=env)
    url = f'https://codeload.github.com/KaringX/mihomo/tar.gz/{PIN}'
    with tarfile.open(fileobj=io.BytesIO(urllib.request.urlopen(url).read())) as archive:
        for member in archive.getmembers():
            destination = (root/member.name).resolve()
            if not destination.is_relative_to(root):
                raise RuntimeError('unsafe archive path')
            if member.isfile():
                destination.parent.mkdir(parents=True, exist_ok=True)
                destination.write_bytes(archive.extractfile(member).read())
    core = next(root.glob('mihomo-*'))
    (core/'cmd/lazcheck').mkdir(parents=True)
    shutil.copyfile(source/'parser.go.txt',core/'cmd/lazcheck/main.go')
    shutil.copyfile(source/'mihomo_uapi_test.go.txt',core/'adapter/outbound/lazgate_uapi_test.go')
    run('go','run','./cmd/lazcheck',*[str(p) for p in sorted(fixtures.glob('*.yaml'))],cwd=core)
    run('go','test','-tags','with_gvisor','./adapter/outbound','-run','TestLazGateAWGUAPI','-count=1',cwd=core,env=env)
    if options.network:
        # The application sets this group-name callback. Standalone fork CLI does not.
        (core/'lazgate_hook.go').write_text('package main\nimport rc "github.com/metacubex/mihomo/rules/common"\nfunc init(){rc.HookProxyGroup=func(s string)string{return s}}\n')
        binary = root/'mihomo-linux'
        architecture = subprocess.check_output(['docker','info','--format','{{.Architecture}}'],text=True).strip()
        goarch = {'aarch64':'arm64','x86_64':'amd64'}[architecture]
        run('go','build','-tags','with_gvisor','-o',str(binary),'.',cwd=core,env=dict(env,GOOS='linux',GOARCH=goarch,CGO_ENABLED='0'))
        run('go','test','./internal/server/subscriptions','-run','TestClashMiNetwork|TestClashMiAWGNetwork','-v','-count=1',env=dict(env,LAZ_TEST_CLASHMI_NETWORK='1',LAZ_TEST_MIHOMO_LINUX=str(binary)))
