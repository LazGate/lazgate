#!/usr/bin/env python3
"""Shared installation owner. stdout is JSONL; secrets only go to private state/TTY."""
import argparse
import fcntl
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import signal
import stat
import subprocess
import sys
import tempfile
import time
import traceback
import uuid
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError

ASSETS = Path(__file__).resolve().parent
PHASES = ('reserve', 'packages', 'download', 'files', 'services', 'health')
ROOT = Path('/opt/lazgate')


class InstallationStepError(ValueError):
    pass


def defaults():
    return json.loads((ASSETS / 'defaults.json').read_text())


def release():
    value = json.loads((ASSETS / 'release.json').read_text())['version']
    if not isinstance(value, str) or not re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?', value):
        raise ValueError('Installer is not bound to a release; build with an explicit release tag')
    return value


def validate(raw):
    if not isinstance(raw, dict) or raw.keys() - defaults().keys() - {'enable_ufw'}:
        raise ValueError('Unknown configuration fields')
    c = defaults() | raw
    errors = {}
    for k, v in c.items():
        if k == 'enable_ufw':
            if type(v) is not bool:
                errors[k] = 'Expected boolean'
        elif k.endswith('_days') or k.endswith('_seconds'):
            low, high = (1, 365) if k.endswith('_days') else (5, 3600)
            if type(v) is not int or not low <= v <= high:
                errors[k] = f'Expected integer {low}..{high}'
        elif not isinstance(v, str):
            errors[k] = 'Expected string'
    if errors:
        return c, errors
    if c['domain'] != 'auto' and (len(c['domain']) > 246 or '.' not in c['domain'] or any(
            not re.fullmatch(r'[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?', x) for x in c['domain'].split('.'))):
        errors['domain'] = 'Укажите полное DNS-имя или auto'
    if not c['name'].strip() or len(c['name']) > 80 or any(x in c['name'] for x in '\r\n\0'):
        errors['name'] = 'Название должно содержать от 1 до 80 символов без перевода строки'
    try:
        if len(c['blank_page_html'].encode('utf-8')) > 65536:
            raise ValueError()
    except (ValueError, UnicodeError):
        errors['blank_page_html'] = 'HTML заглушки должен быть в UTF-8 и не превышать 64 КиБ'
    try:
        if not c['timezone'] or c['timezone'].startswith('/') or '..' in c['timezone'] or c['timezone'] == 'Local':
            raise ValueError()
        ZoneInfo(c['timezone'])
    except (ValueError, ZoneInfoNotFoundError):
        errors['timezone'] = 'Укажите часовой пояс IANA'
    return c, errors


def ufw_review(check):
    payload = json.dumps([check['mode'], check['plan']], sort_keys=True, separators=(',', ':')).encode()
    return hashlib.sha256(payload).hexdigest()


def atomic(path, value):
    fd, name = tempfile.mkstemp(prefix='.write-', dir=path.parent)
    try:
        with os.fdopen(fd, 'w') as f:
            json.dump(value, f, ensure_ascii=False)
            f.flush()
            os.fsync(f.fileno())
        os.replace(name, path)
        fd = os.open(path.parent, os.O_RDONLY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    finally:
        if os.path.exists(name):
            os.unlink(name)


def private_file(path):
    s = path.lstat()
    if not stat.S_ISREG(s.st_mode) or s.st_uid != os.geteuid() or stat.S_IMODE(s.st_mode) != 0o600 or s.st_nlink != 1:
        raise ValueError('Unsafe private file: ' + str(path))


# Only known public command output is copied out of the protected diagnostic log.
# In particular, APT source URLs, service environments and invitations stay private.
PUBLIC_OUTPUT = re.compile(
    r'(?:Reading (?:package lists|state information)\.{3}|Building dependency tree\.{3}|'
    r'[0-9]+ upgraded, [0-9]+ newly installed, [0-9]+ to remove and [0-9]+ not upgraded\.|'
    r'(?:Unpacking|Setting up) [a-z0-9][a-z0-9+.:~-]* \([0-9A-Za-z.+:~_-]+\)(?: \.\.\.)?|'
    r'[a-z0-9][a-z0-9+.-]* is already the newest version \([0-9A-Za-z.+:~_-]+\)\.|'
    r'Python [0-9.]+|Valid configuration|Waiting for LazGate\.\.\.)')


def collect_action_output(path, start, end, action):
    with path.open('rb') as stream:
        stream.seek(start)
        output = []
        while stream.tell() < end:
            line = stream.readline(end - stream.tell()).decode(errors='replace').strip()
            if PUBLIC_OUTPUT.fullmatch(line):
                output.append(line)
            elif line:
                action['private_output'] = True
    if output:
        action['output'] = '\n'.join(output)


def now_ms():
    return time.time_ns() // 1_000_000


def finish_action(action, status, code=None, error=''):
    action.update(status=status, finished_at_ms=now_ms())
    if code is not None:
        action['exit_code'] = code
    if error:
        action['error'] = error


class Operation:
    def __init__(self, directory, inherited=None, console=None):
        self.release = release()
        self.directory = Path(directory)
        self.console = console
        self.directory.mkdir(mode=0o700, parents=True, exist_ok=True)
        s = self.directory.lstat()
        if not stat.S_ISDIR(s.st_mode) or s.st_uid != os.geteuid() or stat.S_IMODE(s.st_mode) != 0o700:
            raise ValueError('Unsafe state directory')
        self.fd = inherited if inherited is not None else os.open(self.directory / 'lock', os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
        private_file(self.directory / 'lock')
        try:
            fcntl.flock(self.fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            os.close(self.fd)
            raise ValueError('Installation already running / Установка уже выполняется') from None
        self.path = self.directory / 'state.json'
        if self.path.exists() or self.path.is_symlink():
            private_file(self.path)
            self.state = json.loads(self.path.read_text())
        else:
            self.state = dict(id=str(uuid.uuid4()), release=self.release, status='draft', config=defaults(), steps=[dict(name=n, status='pending') for n in PHASES])
            self.save()
        if self.state.get('release') != self.release:
            os.close(self.fd)
            raise ValueError('Operation belongs to a different installer release; use its original installer')
        if [s['name'] for s in self.state['steps']] not in (list(PHASES), ['reserve', 'packages', 'ufw', *PHASES[2:]]):
            raise ValueError('Unknown saved step schema')

        previous_checks = self.state.get('check_attempts', [])
        if previous_checks and previous_checks[-1]['status'] == 'running':
            self.close_attempt({'attempts': previous_checks, 'status': 'error', 'error': 'Installation was interrupted. Retry the incomplete step.'})
            self.save()

    def close(self):
        os.close(self.fd)

    def save(self):
        atomic(self.path, self.state)

    def emit(self):
        # Never include config, invite, or result in the progress protocol.
        event = dict(protocol=1, status=self.state['status'], steps=[{k: v for k, v in step.items() if k != 'attempts'} for step in self.state['steps']])
        if self.console:
            for step in event['steps']:
                if step['status'] in ('running', 'error'):
                    print(f"{step['name']}: {step['status']} {step.get('error', '')}", file=self.console, flush=True)
        else:
            print(json.dumps(event, ensure_ascii=False), flush=True)

    def recover(self):
        if self.state['status'] == 'running':
            self.state['status'] = 'error'
            step = next((s for s in self.state['steps'] if s['status'] != 'done'), self.state['steps'][-1])
            step.update(status='error', error='Установка прервана. Повторите незавершённый этап.')
            self.close_attempt(step)
            self.state['finished_at_ms'] = now_ms()
            self.save()

    def close_attempt(self, step):
        attempts = step.get('attempts', [])
        if attempts and attempts[-1]['status'] == 'running':
            attempt = attempts[-1]
            attempt.update(status=step['status'], finished_at_ms=now_ms())
            if step.get('error'):
                attempt['error'] = step['error']
            for action in attempt['actions']:
                if action['status'] == 'running':
                    finish_action(action, step['status'], error=step.get('error', ''))

    def start_action(self, attempt, title, command, kind):
        action = dict(name=title, command=command, kind=kind, status='running', started_at_ms=now_ms())
        attempt['actions'].append(action)
        self.save()
        return action

    def native_actions(self, name, env, log, attempt):
        script = ASSETS / 'native.sh'
        lines = script.read_text().splitlines()
        reader, writer = os.pipe()
        with os.fdopen(reader, encoding='utf-8', errors='replace') as events:
            try:
                child = subprocess.Popen(['bash', str(script), name], stdout=log, stderr=log,
                                         env=dict(env, LAZ_ACTION_FD=str(writer)), pass_fds=(self.fd, writer))
            finally:
                os.close(writer)
            active = None
            try:
                for line in events:
                    line = line.rstrip('\n')
                    if line.startswith('begin '):
                        _, number, offset = line.split()
                        start, offset = int(number), int(offset)
                        title = re.fullmatch(r"journal_action '([^']+)'", lines[start - 1].strip())[1]
                        end = lines.index('journal_done', start)
                        active = self.start_action(attempt, title, '\n'.join(lines[start:end]), 'Bash')
                    elif line.startswith('done ') and active:
                        collect_action_output(self.directory / 'diagnostic.private.log', offset, int(line.split()[1]), active)
                        finish_action(active, 'done', 0)
                        active = None
                        self.save()
                    elif active and line.startswith('pmstatus:'):
                        # The remaining APT fields can contain repository or package script output.
                        package = line.split(':', 2)[1]
                        if re.fullmatch(r'[a-z0-9][a-z0-9+.-]*', package):
                            packages = active.setdefault('packages', [])
                            if package not in packages:
                                packages.append(package)
                                self.save()
                code = child.wait()
                if active and code:
                    collect_action_output(self.directory / 'diagnostic.private.log', offset, os.fstat(log.fileno()).st_size, active)
                    active['exit_code'] = code if code >= 0 else None
                return code
            except BaseException:
                child.kill()
                child.wait()
                raise

    def phase(self, name, config):
        atomic(self.directory / 'initial-settings.json', config)
        error = self.directory / 'error.txt'
        error.unlink(missing_ok=True)
        env = dict(os.environ, LAZ_INSTALLER_STATE=str(self.directory), LAZ_INSTALLER_RELEASE=self.release,
                   LAZ_INSTALLER_RUNTIME=str(ASSETS), LAZ_INSTALLER_OPERATION=self.state['id'], LAZ_INSTALLER_ENABLE_UFW='1' if config.get('enable_ufw') else '0', **{
            'LAZ_' + k.upper(): config[k] for k in ('domain', 'name', 'timezone')})
        # Inherit operation lock into bash: parent death cannot release it while a phase runs.
        log = self.directory / 'diagnostic.private.log'
        fd = os.open(log, os.O_WRONLY | os.O_CREAT | os.O_APPEND | os.O_NOFOLLOW, 0o600)
        private_file(log)
        with os.fdopen(fd, 'a') as output:
            step = next((step for step in self.state['steps'] if step['name'] == name), {})
            attempts = step.get('attempts', [])
            if attempts and attempts[-1]['status'] == 'running':
                code = self.native_actions(name, env, output, attempts[-1])
            else:
                code = subprocess.run(['bash', str(ASSETS / 'native.sh'), name], env=env,
                                      stdout=output, stderr=output, pass_fds=(self.fd,), timeout=30 if name == 'preflight' else None).returncode
        if code:
            reason = error.read_text()[:4096].strip() if error.exists() else f'Stage {name} failed; inspect diagnostic.private.log on VPS.'
            raise InstallationStepError(reason)

    def prepare(self, raw):
        c, fields = validate(raw)
        if fields:
            return dict(config=c, fields=fields, checks=[])
        attempt = dict(host=os.uname().nodename, started_at_ms=now_ms(), status='running', actions=[])
        self.state.setdefault('check_attempts', []).append(attempt)
        checks = []

        def begin(name, kind, command):
            return self.start_action(attempt, name, command, kind)

        def record(action, message, level='ok', **details):
            checks.append(dict(name=action['name'], level=level, message=message, **details))
            action['output'] = message
            finish_action(action, 'done' if level == 'ok' else 'error', error=message if level == 'error' else '')
            self.save()

        action = begin('Settings', 'Python', 'Validate installation settings')
        record(action, 'Settings are valid.')
        try:
            if c['domain'] == 'auto':
                action = begin('Public address', 'Bash', 'curl --proto =https --proto-redir =https -4fsS --connect-timeout 10 --max-time 20 https://api.ipify.org')
                r = subprocess.run(['curl', '--proto', '=https', '--proto-redir', '=https', '-4fsS', '--connect-timeout', '10', '--max-time', '20', 'https://api.ipify.org'], capture_output=True, text=True, check=True)
                c['domain'] = str(ipaddress.IPv4Address(r.stdout.strip())).replace('.', '-') + '.sslip.io'
                record(action, c['domain'])
            action = begin('Free disk space', 'Python', 'Check available space in the installer directory and /opt')
            for path in (self.directory, Path('/opt')):
                disk = os.statvfs(path)
                if disk.f_bavail * disk.f_frsize < 512 * 1024 * 1024:
                    raise ValueError('Нужно не менее 512 МиБ свободного места')
            record(action, 'At least 512 MiB is available in the installer directory and /opt.')
            action = begin('System readiness', 'Bash', 'bash native.sh preflight')
            self.phase('preflight', c)
            record(action, 'Permissions, directories, service accounts, systemd services and required TCP ports passed validation.')
            action = begin('UFW', 'Python', 'Inspect UFW status and prepare the firewall plan')
            result = subprocess.run(['/bin/sh', str(ASSETS / 'inspect-ufw.sh')], capture_output=True, text=True, timeout=30)
            messages = {'UFW: active': 'UFW is active.',
                        'UFW: inactive': 'UFW is disabled. This installation requires no UFW rules.',
                        'UFW: absent': 'UFW is not installed. This installation requires no UFW rules.'}
            if result.returncode or result.stdout.strip() not in messages:
                raise ValueError('Could not determine UFW status.')
            plan = None
            observed_mode = result.stdout.split()[1]
            if observed_mode == 'active':
                from ufw_activation import active_panel_plan
                plan = active_panel_plan(self.release, self.console is not None)
                message = messages[result.stdout.strip()]
            elif c.get('enable_ufw') and observed_mode != 'active':
                if not (self.directory / 'launcher.json').exists():
                    raise ValueError('Restart the local launcher to verify SSH access.')
                from ufw_activation import check_host, life
                with life.locked():
                    connection=json.loads((self.directory / 'launcher.json').read_text())['connection']
                    plan=check_host(connection)
                    if result.stdout.strip() == 'UFW: absent':
                        message = 'UFW will be installed inactive with INPUT DROP, OUTPUT ACCEPT and FORWARD DROP. The installer will check these policies before activation.'
                    else:
                        message = 'UFW activation will require a new SSH connection.'
            else:
                message = messages[result.stdout.strip()]
            record(action, message, plan=plan, mode=observed_mode)
        except (RuntimeError, ValueError, OSError, subprocess.SubprocessError) as exc:
            reason = str(exc) if isinstance(exc, (ValueError, RuntimeError)) else 'Не удалось выполнить проверку VPS или определить IPv4'
            record(action, reason, 'error')
        attempt.update(status='error' if checks[-1]['level'] == 'error' else 'done', finished_at_ms=now_ms())
        self.save()
        report = dict(config=c, fields={}, checks=checks, check_attempts=self.state['check_attempts'])
        decision = next((item for item in checks if item['name']=='UFW' and item['level']=='ok'), None)
        if c.get('enable_ufw') and decision:
            report['ufw_review'] = ufw_review(decision)
        return report

    def confirm(self, raw, review=None):
        if self.state['status'] != 'draft':
            # Configuration of a confirmed operation is immutable, including retries.
            c, fields = validate(self.state['config'])
            if fields:
                raise ValueError('Invalid saved configuration')
            if self.state['status'] != 'done':
                self.state.update(status='running', finished_at_ms=0)
                self.save()
            return
        checked = self.prepare(raw)
        if checked['fields'] or any(c['level'] == 'error' for c in checked['checks']):
            raise ValueError(json.dumps(checked, ensure_ascii=False))
        if checked['config'].get('enable_ufw'):
            decision = next(item for item in checked['checks'] if item['name'] == 'UFW')
            if review != ufw_review(decision):
                raise ValueError('The UFW plan changed. Run checks and review the permissions again.')
            self.state['ufw_selection'] = dict(mode=decision['mode'], plan=decision['plan'])
        self.state.update(config=checked['config'], status='running', started_at_ms=int(time.time()*1000), finished_at_ms=0)
        self.save()

    def result(self):
        env = dict(line.split('=', 1) for line in (ROOT / '.env').read_text().splitlines() if '=' in line)
        invite = json.loads((ROOT / 'data/bootstrap-invite.json').read_text())
        if not isinstance(invite, dict) or not all(k in invite for k in ('URL', 'Code', 'ExpiresAt')):
            raise InstallationStepError('Некорректное приглашение')
        result = dict(url=env['LAZ_PUBLIC_BASE_URL'].replace('https://','https://admin.',1) + env['LAZ_WEB_PREFIX'] + '/login', invite=invite, keyPath=str(ROOT / '.env'), healthy=True)
        if (self.directory/'launcher.json').exists():
            from ufw_activation import BINARY, command
            try:
                families = json.loads(command(str(BINARY), '-mode','grpc-families'))
            except (subprocess.SubprocessError, OSError, ValueError) as error:
                raise InstallationStepError('Could not inspect public gRPC listeners') from error
            result['grpc_families'] = families
        return result

    def activate_firewall(self):
        receipt = self.directory / 'ufw.json'
        with (self.directory / 'diagnostic.private.log').open('a') as log:
            result = subprocess.run([sys.executable, str(ASSETS/'ufw_activation.py'), 'start', self.state['id']],
                                    stdout=log, stderr=log)
        if not receipt.exists():
            error = self.directory / 'error.txt'
            if error.exists():
                raise InstallationStepError(error.read_text()[:4096].strip())
            raise InstallationStepError(f'UFW preparation failed (exit {result.returncode}). See diagnostic.private.log.')
        while True:
            state = json.loads(receipt.read_text())
            if state['phase'] in ('confirmed', 'already_active', 'rolled_back'):
                with (self.directory / 'diagnostic.private.log').open('a') as log:
                    print('UFW activation:', state['phase'], file=log)
                    if state['phase'] == 'confirmed':
                        for entry in state['plan']['entries']:
                            status = 'permission added' if entry['disposition'] == 'needs-allow' else entry['disposition']
                            scope = ' '.join(str(entry[key]) for key in ('input_interface', 'source', 'output_interface', 'destination') if entry.get(key))
                            print(f"UFW {status}: {entry['reason']} · IPv{entry['family']} {entry['direction']} "
                                  f"{entry.get('transport', '')}/{entry.get('port') or '*'} {scope}", file=log)
                return {'confirmed': 'UFW enabled and verified', 'already_active': 'UFW is active.', 'rolled_back': 'UFW changes were restored.'}[state['phase']]
            if result.returncode or state['phase'] not in ('preparing', 'waiting', 'restoring') or time.time() > state['deadline'] + 30:
                raise InstallationStepError('UFW recovery requires inspection. See diagnostic.private.log.')
            time.sleep(1)

    def run(self):
        c, fields = validate(self.state['config'])
        if fields or self.state['status'] == 'draft':
            raise ValueError('Configuration must be validated and confirmed')
        if self.state['status'] == 'done':
            self.emit()
            return
        if c.get('enable_ufw') and all(step['name'] != 'ufw' for step in self.state['steps']):
            # In earlier operations a completed packages step included activation.
            status = 'done' if self.state['steps'][1]['status'] == 'done' else 'pending'
            self.state['steps'].insert(2, dict(name='ufw', status=status))
        self.state.update(status='running', finished_at_ms=0)
        self.state.setdefault('started_at_ms', int(time.time()*1000))
        self.save()
        step = self.state['steps'][-1]
        try:
            for step in self.state['steps']:
                if step['status'] == 'done':
                    continue
                step.update(status='running')
                step.pop('error', None)
                attempt = dict(host=os.uname().nodename, started_at_ms=now_ms(), status='running', actions=[])
                step.setdefault('attempts', []).append(attempt)
                self.save()
                self.emit()
                self.phase(step['name'], c)
                if step['name'] == 'ufw':
                    action = self.start_action(attempt, 'Activate UFW and verify connectivity',
                                               'python3 ufw_activation.py start ' + self.state['id'], 'Python')
                    outcome = self.activate_firewall()
                    if outcome:
                        action['output'] = outcome
                    finish_action(action, 'done')
                if step['name'] == 'health':
                    action = self.start_action(attempt, 'Verify installation result', 'Read owner invitation and verify public gRPC listeners', 'Python')
                    self.state['result'] = self.result()
                    finish_action(action, 'done')
                step['status'] = 'done'
                self.close_attempt(step)
                self.save()
                self.emit()
            if 'result' not in self.state:
                self.state['result'] = self.result()
            self.state['status'] = 'done'
        except (ValueError, OSError, KeyError, KeyboardInterrupt) as exc:
            try:
                with (self.directory / 'diagnostic.private.log').open('a') as log:
                    traceback.print_exc(file=log)
            except OSError:
                pass  # Preserve the original failure if diagnostic storage is unavailable.
            # Native error.txt contains only curated diagnostics, never subprocess output.
            reason = f"Stage {step['name']} failed ({type(exc).__name__}). See diagnostic.private.log."
            error = self.directory / 'error.txt'
            if isinstance(exc, InstallationStepError):
                reason = str(exc)
            elif error.exists():
                reason = error.read_text()[:4096].strip()
            elif isinstance(exc, KeyboardInterrupt):
                reason = 'Установка прервана. Повторите незавершённый этап.'
            elif isinstance(exc, OSError) and exc.errno:
                reason = f"Stage {step['name']}: {os.strerror(exc.errno)} (errno {exc.errno})."
            elif step['name'] == 'health':
                reason = 'Сервис не выдал защищённое приглашение владельца. Проверьте diagnostic.private.log.'
            step.update(status='error', error=reason)
            self.close_attempt(step)
            self.state['status'] = 'error'
        finally:
            self.state['finished_at_ms'] = int(time.time()*1000)
            self.save()
            self.emit()

    def interactive(self, tty, reader=None):
        self.console = tty
        self.recover()
        def ask(prompt, default):
            print(prompt + f' [{default}]: ', end='', file=tty, flush=True)
            line = (reader or tty).readline()
            if not line:
                raise ValueError('Terminal closed')
            return line.strip() or default
        if self.state['status'] == 'draft':
            c = defaults()
            c['domain'] = ask('Основной домен (настройте DNS для него, admin и client, либо укажите auto)', c['domain'])
            c['name'] = ask('Название сервиса (можно изменить в GUI)', c['name'])
            c['timezone'] = ask('Часовой пояс IANA для статистики; после установки изменить нельзя', c['timezone'])
            checked = self.prepare(c)
            for check in checked['checks']:
                print(f"{check['name']}: {check['message']}", file=tty)
            if checked['fields']:
                raise ValueError('; '.join(checked['fields'].values()))
            if any(x['level'] == 'error' for x in checked['checks']):
                raise ValueError('Проверки не пройдены. Исправьте причину и повторите запуск.')
            c = checked['config']
        else:
            c = self.state['config']
            print('Сохранённая операция:', self.state['status'], file=tty)
        labels = dict(domain='Домен / адрес HTTPS', name='Название сервиса', timezone='Часовой пояс статистики (неизменяем)',
                      blank_page_html='Публичная заглушка', telemetry_retention_days='История VPN, дней',
                      availability_retention_days='История доступности, дней', traffic_retention_days='Статистика трафика, дней',
                      telemetry_interval_seconds='Сбор статистики, секунд', heartbeat_interval_seconds='Проверка VPN, секунд')
        print('Релиз:', self.release, file=tty)
        for k, value in c.items():
            if k == 'enable_ufw':
                continue
            if k == 'blank_page_html':
                value = 'Стандартная (изменяется в GUI)' if value in ('', defaults()[k]) else 'Пользовательская из подтверждённой конфигурации'
            print(f'{labels[k]}: {value}', file=tty)
        if self.state['status'] != 'done':
            print('Будут установлены пакеты, пользователи и службы systemd в /opt/lazgate. Нужны TCP 80/443/9443.', file=tty)
            if c.get('enable_ufw'):
                print('В веб-мастере выбрано включение UFW. Для проверки SSH нужен запущенный локальный скрипт.', file=tty)
            if ask('Подтвердить установку / продолжение? Введите yes', 'no') != 'yes':
                return
            self.confirm(c)
            self.run()
        if self.state['status'] == 'done':
            r = self.state['result']
            print('LazGate и HTTPS проверены.\n' + r['url'], file=tty)
            print('Приглашение владельца (не передавайте другим):\n' + json.dumps(r['invite'], ensure_ascii=False, indent=2), file=tty)
            print('Сохраните /opt/lazgate/.env (ключ шифрования), keys и резервную копию БД data. Без исходного ключа данные не восстановить.\n/var/lib/lazgate-installer нужен для продолжения; содержит секреты и должен оставаться root-only.', file=tty)
        else:
            raise ValueError('Исправьте причину и повторно запустите install-server.sh либо веб-мастер.')


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('mode', choices=['init', 'recover', 'check', 'confirm', 'run', 'interactive'])
    parser.add_argument('--state', default='/var/lib/lazgate-installer')
    parser.add_argument('--config')
    parser.add_argument('--lock-fd', type=int)
    parser.add_argument('--ufw-review')
    args = parser.parse_args()
    os.umask(0o077)
    if args.mode not in ('init', 'recover') and (sys.platform != 'linux' or os.geteuid() != 0):
        raise ValueError('Run as root on Linux')
    # Signal interruptions retain the last checkpoint. SIGKILL is recovered on next invocation.
    def interrupted(signum, frame):
        raise KeyboardInterrupt()
    for sig in (signal.SIGTERM, signal.SIGHUP):
        signal.signal(sig, interrupted)
    op = Operation(args.state, args.lock_fd)
    try:
        if args.mode in ('init', 'recover'):
            op.recover()
        elif args.mode == 'interactive':
            with open('/dev/tty', 'r') as reader, open('/dev/tty', 'w') as tty:
                op.interactive(tty, reader)
        elif args.mode == 'run':
            op.run()
            if op.state['status'] != 'done':
                return 1
        else:
            private_file(Path(args.config))
            raw = json.loads(Path(args.config).read_text())
            if args.mode == 'check':
                print(json.dumps(op.prepare(raw), ensure_ascii=False))
            else:
                op.confirm(raw, args.ufw_review)
    finally:
        op.close()
    return 0


if __name__ == '__main__':
    try:
        sys.exit(main())
    except (ValueError, OSError, KeyboardInterrupt) as error:
        print(str(error) or 'Установка прервана. Повторите запуск.', file=sys.stderr)
        sys.exit(1)
