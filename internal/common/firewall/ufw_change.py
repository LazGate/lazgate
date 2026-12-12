"""Change one planned UFW rule without replacing foreign rules or reloading."""
import fcntl
import hashlib
import os
import runpy
import stat
import shlex
import subprocess
import sys

import ufw.backend_iptables
import ufw.common
import ufw.util


def assert_scoped_delta(before, after, expected, rule, remove):
    # UFW regenerates the entire file from its CLI tuples. Even an
    # apparently harmless CLI append can discard hand-written rules.
    old = [line for line in before.splitlines() if line.strip()]
    new = [line for line in after.splitlines() if line.strip()]
    larger, smaller = (old, new) if remove else (new, old)
    marker = ' comment=' + rule.comment
    locations = [i for i, line in enumerate(larger)
                 if line.startswith('### tuple ### ') and line.endswith(marker)]
    if len(locations) == 1:
        index = locations[0]
        if (index + 1 < len(larger) and shlex.split(larger[index + 1]) == expected
                and larger[:index] + larger[index + 2:] == smaller):
            return
    raise RuntimeError('UFW would rewrite unrelated persistent firewall configuration')


def read_rule_file(path):
    with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW), 'rb') as rules:
        info = os.fstat(rules.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or info.st_mode & 0o022:
            raise RuntimeError('unsafe UFW rules file')
        return rules.read()


def change():
    operation, family, expected_digest, *args = sys.argv[1:]
    if operation not in ('append', 'verify', 'verify-absent', 'remove') or family not in ('4', '6') or not args:
        raise RuntimeError('invalid UFW rule change request')
    if os.geteuid() != 0:
        raise RuntimeError('UFW rule change requires root')

    # Match the UFW CLI's POSIX record lock. flock(2) would not serialize
    # with UFW. Acquire before the CLI constructs its backend and reads files.
    with os.fdopen(os.open('/run/ufw.lock', os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600), 'r+') as lock:
        info = os.fstat(lock.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or info.st_mode & 0o022:
            raise RuntimeError('unsafe UFW lock')
        fcntl.lockf(lock, fcntl.LOCK_EX)
        path = '/etc/ufw/user6.rules' if family == '6' else '/etc/ufw/user.rules'
        digest = hashlib.sha256(read_rule_file(path)).hexdigest()
        if digest != expected_digest:
            raise RuntimeError('UFW permanent rules changed since planning')

        def inherited_lock(lockfile, dryrun):
            if lockfile != '/run/ufw.lock' or dryrun:
                raise RuntimeError('unexpected UFW lock parameters')
            return lock

        # The CLI runs in this process, under the lock already acquired.
        ufw.util.create_lock = inherited_lock
        ufw.util.release_lock = lambda _lock: None
        backend = ufw.backend_iptables.UFWBackendIptables
        set_rule = backend.set_rule
        executed = False

        def guarded_set_rule(self, rule, allow_reload=True):
            nonlocal executed
            if executed or self.files['rules6' if rule.v6 else 'rules'] != path:
                raise RuntimeError('unexpected UFW rules file or repeated operation')
            executed = True
            remove = operation == 'remove'
            enabled = self.is_enabled()
            mode = os.environ.get('LAZGATE_EXPECTED_UFW_MODE', '')
            if mode and mode != ('active' if enabled else 'inactive'):
                raise RuntimeError('UFW mode changed since planning')
            if bool(rule.v6) != (family == '6'):
                raise RuntimeError('UFW state or IP family changed')
            if bool(rule.remove) != remove or rule.position != 0 or rule.action != 'allow':
                raise RuntimeError('request is not a scoped UFW allow change')
            if not rule.get_comment().startswith('lazgate-'):
                raise RuntimeError('missing UFW resource marker')
            rule.normalize()
            def matches():
                found = []
                for existing in self.rules6 if rule.v6 else self.rules:
                    existing.normalize()
                    match = ufw.common.UFWRule.match(existing, rule)
                    if match <= 0:
                        found.append(match)
                return found

            existing = matches()
            if existing not in ([], [0]):
                raise RuntimeError('UFW rule has external or uncertain ownership')

            executable = self.ip6tables if rule.v6 else self.iptables
            prefix = 'ufw6' if rule.v6 else 'ufw'
            suffix = 'forward' if rule.forward else 'output' if rule.direction == 'out' else 'input'
            chain = prefix + '-user-' + suffix
            # The stock append code removes unqualified RETURNs from the
            # target chain. Preserve such rules by refusing this layout.
            if enabled:
                chain_rules = subprocess.check_output([executable, '-w', '5', '-S', chain], text=True)
                if '-A ' + chain + ' -j RETURN' in chain_rules.splitlines():
                    raise RuntimeError('UFW user chain contains an external RETURN')
            else:
                rules = subprocess.check_output([executable, '-w', '5', '-S'], text=True).splitlines()
                if '-N ' + chain in rules:
                    raise RuntimeError('UFW reports disabled but its live user chain remains')

            rendered = self._get_rules_from_formatted(
                '-A ' + chain + ' ' + rule.format_rule() + '\n', prefix, suffix)
            if len(rendered) != 1:
                raise RuntimeError('UFW rule expands into multiple rules')
            expected = shlex.split(rendered[0])
            if expected[:2] != ['-A', chain]:
                raise RuntimeError('unexpected UFW rule target')
            check = [executable, '-w', '5', '-C', chain, *expected[2:]]
            def live():
                rc = subprocess.run(check, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode
                if rc not in (0, 1):
                    raise RuntimeError('cannot verify live UFW rule')
                return rc == 0

            if enabled and live() != bool(existing):
                # The lifecycle saved ownership intent before entering here.
                # Recover the write-file/kernel boundary using only that exact
                # marked rule; never reload a snapshot over later changes.
                if operation == 'append' and existing == [0] and not self._need_reload(rule.v6):
                    subprocess.check_call([executable, '-w', '5', *expected])
                    if not live():
                        raise RuntimeError('UFW pending rule was not restored in the kernel')
                    return 'UFW pending live append recovered'
                # With no persistent tuple, UFW's live rule carries no unique
                # ownership marker. An equivalent rule may now be foreign;
                # retain it and the pending intent instead of guessing.
                raise RuntimeError('UFW permanent and live rule presence differs')
            if operation in ('verify', 'verify-absent'):
                if bool(existing) != (operation == 'verify'):
                    raise RuntimeError('UFW rule does not have the confirmed presence')
                return 'UFW resource verified'
            if bool(existing) != remove:
                return 'UFW resource already in requested state'
            if enabled and self._need_reload(rule.v6):
                raise RuntimeError('change requires reloading UFW')
            write_rules = self._write_rules

            def write_and_validate(v6):
                if bool(v6) != (family == '6'):
                    raise RuntimeError('UFW changed the target rules file')
                before = read_rule_file(path)
                if hashlib.sha256(before).hexdigest() != expected_digest:
                    raise RuntimeError('UFW permanent rules changed before write')
                parts = []
                writer = ufw.util.write_to_file
                try:
                    self.dryrun = True
                    ufw.util.write_to_file = lambda _fd, text: parts.append(text)
                    write_rules(v6)
                finally:
                    self.dryrun = False
                    ufw.util.write_to_file = writer
                assert_scoped_delta(before.decode(), ''.join(parts), expected, rule, remove)
                if read_rule_file(path) != before:
                    raise RuntimeError('UFW permanent rules changed during preview')
                write_rules(v6)
                assert_scoped_delta(before.decode(), read_rule_file(path).decode(), expected, rule, remove)

            def checked_write(v6=False):
                try:
                    write_and_validate(v6)
                except Exception as error:
                    # UFW 0.36.2 swallows generic _write_rules errors before
                    # proceeding to the live rule change. UFWError propagates.
                    raise ufw.common.UFWError(str(error)) from error

            self._write_rules = checked_write
            output = set_rule(self, rule, allow_reload=False)
            if enabled and live() == remove:
                raise RuntimeError('UFW command did not produce the expected live rule')
            self.rules = []
            self.rules6 = []
            self._read_rules()
            if matches() != ([] if remove else [0]):
                raise RuntimeError('UFW command did not produce the expected permanent rule')
            if remove:
                scope = args[:args.index('comment')]
                reason = os.environ.get('LAZGATE_UFW_REMOVAL_REASON')
                print(f"Removed UFW rule: IPv{family} {' '.join(scope)}" + (f" — {reason}" if reason else ''), flush=True)
                print('UFW owned rule removal verified', flush=True)
            return output

        backend.set_rule = guarded_set_rule
        os.environ.pop('TESTSTATE', None)
        sys.argv = ['/usr/sbin/ufw', *args]
        try:
            runpy.run_path('/usr/sbin/ufw', run_name='__main__')
        except SystemExit as error:
            if error.code not in (0, None):
                raise
            if not executed:
                raise RuntimeError('UFW did not execute the selected rule operation') from error


if __name__ == '__main__':
    change()
