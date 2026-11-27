#!/usr/bin/env python3
"""Keep the fixed remote bootstrap in both single-file launchers identical."""
from pathlib import Path
import argparse
import re
import sys
parser = argparse.ArgumentParser()
parser.add_argument('--check', action='store_true')
parser.add_argument('--release')
parser.add_argument('--output-dir')
args = parser.parse_args()
if bool(args.release) != bool(args.output_dir) or (args.release and not re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?', args.release)):
    parser.error('Specify --release vX.Y.Z and --output-dir together')
root = Path(__file__).resolve().parent
bootstrap = (root / 'installer-bootstrap.sh').read_text().rstrip()
sh = root / 'install.sh'
cmd = root / 'install.cmd'
old_sh = sh.read_text()
start = old_sh.index("remote_script='")
end = old_sh.index('\n# BOOTSTRAP_END', start)
new_sh = old_sh[:start] + "remote_script='" + bootstrap.replace("'", "'\\''") + "'" + old_sh[end:]
old_cmd = cmd.read_text()
start = old_cmd.index(" $script=@'\n") + len(" $script=@'\n")
end = old_cmd.index("\n'@", start)
new_cmd = old_cmd[:start] + bootstrap + old_cmd[end:]
if args.release:
    new_sh = new_sh.replace('@LAZGATE_RELEASE@', args.release)
    new_cmd = new_cmd.replace('@LAZGATE_RELEASE@', args.release)
    out = Path(args.output_dir)
    out.mkdir(parents=True, exist_ok=True)
    sh, cmd = out / 'install.sh', out / 'install.cmd'
if args.check:
    if old_sh != new_sh or old_cmd != new_cmd:
        sys.exit('Run python3 deploy/generate-launchers.py after changing bootstrap')
else:
    sh.write_text(new_sh)
    cmd.write_bytes(new_cmd.replace('\n', '\r\n').encode('utf-8'))
