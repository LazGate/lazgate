#!/usr/bin/env python3
"""Shared installation owner. stdout is JSONL; secrets only go to private state/TTY."""
import argparse
import fcntl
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
import uuid
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError

ASSETS = Path(__file__).resolve().parent
PHASES = ('reserve', 'packages', 'download', 'files', 'services', 'health')
ROOT = Path('/opt/lazgate')


def defaults():
    return json.loads((ASSETS / 'defaults.json').read_text())


def release():
    value = json.loads((ASSETS / 'release.json').read_text())['version']
    if not isinstance(value, str) or not re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?', value):
        raise ValueError('Installer is not bound to a release; build with an explicit release tag')
    return value


def validate(raw):
    if not isinstance(raw, dict) or raw.keys() - defaults().keys():
        raise ValueError('Unknown configuration fields')
    c = defaults() | raw
    errors = {}
    for k, v in c.items():
        if k.endswith('_days') or k.endswith('_seconds'):
            low, high = (1, 365) if k.endswith('_days') else (5, 3600)
            if type(v) is not int or not low <= v <= high:
                errors[k] = f'Expected integer {low}..{high}'
        elif not isinstance(v, str):
            errors[k] = 'Expected string'
    if errors:
        return c, errors
    if c['domain'] != 'auto' and (len(c['domain']) > 253 or '.' not in c['domain'] or any(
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
        if [s['name'] for s in self.state['steps']] != list(PHASES):
            raise ValueError('Unknown saved step schema')

    def close(self):
        os.close(self.fd)

    def save(self):
        atomic(self.path, self.state)

    def emit(self):
        # Never include config, invite, or result in the progress protocol.
        event = dict(protocol=1, status=self.state['status'], steps=self.state['steps'])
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
            self.state['finished_at_ms'] = int(time.time()*1000)
            self.save()

    def phase(self, name, config):
        atomic(self.directory / 'initial-settings.json', config)
        error = self.directory / 'error.txt'
        error.unlink(missing_ok=True)
        env = dict(os.environ, LAZ_INSTALLER_STATE=str(self.directory), LAZ_INSTALLER_RELEASE=self.release,
                   LAZ_INSTALLER_RUNTIME=str(ASSETS), **{
            'LAZ_' + k.upper(): config[k] for k in ('domain', 'name', 'timezone')})
        # Inherit operation lock into bash: parent death cannot release it while a phase runs.
        log = self.directory / 'diagnostic.private.log'
        fd = os.open(log, os.O_WRONLY | os.O_CREAT | os.O_APPEND | os.O_NOFOLLOW, 0o600)
        private_file(log)
        with os.fdopen(fd, 'a') as output:
            result = subprocess.run(['bash', str(ASSETS / 'native.sh'), name], env=env,
                                    stdout=output, stderr=output, pass_fds=(self.fd,), timeout=30 if name == 'preflight' else None)
        if result.returncode:
            reason = error.read_text()[:4096].strip() if error.exists() else f'Stage {name} failed; inspect diagnostic.private.log on VPS.'
            raise ValueError(reason)

    def prepare(self, raw):
        c, fields = validate(raw)
        if fields:
            return dict(config=c, fields=fields, checks=[])
        checks = [dict(name='Settings', level='ok', message='Settings are valid.')]
        current = 'Public address'
        try:
            if c['domain'] == 'auto':
                r = subprocess.run(['curl', '--proto', '=https', '--proto-redir', '=https', '-4fsS', '--connect-timeout', '10', '--max-time', '20', 'https://api.ipify.org'], capture_output=True, text=True, check=True)
                c['domain'] = str(ipaddress.IPv4Address(r.stdout.strip())).replace('.', '-') + '.sslip.io'
                checks.append(dict(name=current, level='ok', message=c['domain']))
            current = 'Free disk space'
            for path in (self.directory, Path('/opt')):
                disk = os.statvfs(path)
                if disk.f_bavail * disk.f_frsize < 512 * 1024 * 1024:
                    raise ValueError('Нужно не менее 512 МиБ свободного места')
            checks.append(dict(name=current, level='ok', message='At least 512 MiB is available in the installer directory and /opt.'))
            current = 'System readiness'
            self.phase('preflight', c)
            checks.append(dict(name=current, level='ok', message='Permissions, directories, service accounts, systemd services and required TCP ports passed validation.'))
        except (ValueError, OSError, subprocess.SubprocessError) as exc:
            reason = str(exc) if isinstance(exc, ValueError) else 'Не удалось выполнить проверку VPS или определить IPv4'
            checks.append(dict(name=current, level='error', message=reason))
        return dict(config=c, fields={}, checks=checks)

    def confirm(self, raw):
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
        self.state.update(config=checked['config'], status='running', started_at_ms=int(time.time()*1000), finished_at_ms=0)
        self.save()

    def result(self):
        env = dict(line.split('=', 1) for line in (ROOT / '.env').read_text().splitlines() if '=' in line)
        invite = json.loads((ROOT / 'data/bootstrap-invite.json').read_text())
        if not isinstance(invite, dict) or not all(k in invite for k in ('URL', 'Code', 'ExpiresAt')):
            raise ValueError('Некорректное приглашение')
        return dict(url=env['LAZ_PUBLIC_BASE_URL'] + env['LAZ_WEB_PREFIX'] + '/login', invite=invite, keyPath=str(ROOT / '.env'), healthy=True)

    def run(self):
        c, fields = validate(self.state['config'])
        if fields or self.state['status'] == 'draft':
            raise ValueError('Configuration must be validated and confirmed')
        if self.state['status'] == 'done':
            self.emit()
            return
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
                self.save()
                self.emit()
                self.phase(step['name'], c)
                step['status'] = 'done'
                self.save()
                self.emit()
            self.state['result'] = self.result()
            self.state['status'] = 'done'
        except (ValueError, OSError, KeyError, KeyboardInterrupt):
            # Native error.txt contains only curated diagnostics, never subprocess output.
            reason = 'Установка прервана. Повторите незавершённый этап.'
            error = self.directory / 'error.txt'
            if error.exists():
                reason = error.read_text()[:4096].strip()
            elif step['name'] == 'health':
                reason = 'Сервис не выдал защищённое приглашение владельца. Проверьте diagnostic.private.log.'
            step.update(status='error', error=reason)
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
            c['domain'] = ask('Домен (auto — автоматический адрес)', c['domain'])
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
            if k == 'blank_page_html':
                value = 'Стандартная (изменяется в GUI)' if value in ('', defaults()[k]) else 'Пользовательская из подтверждённой конфигурации'
            print(f'{labels[k]}: {value}', file=tty)
        if self.state['status'] != 'done':
            print('Будут установлены пакеты, пользователи и службы systemd в /opt/lazgate. Нужны TCP 80/443/9443; firewall не меняется.', file=tty)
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
                op.confirm(raw)
    finally:
        op.close()
    return 0


if __name__ == '__main__':
    try:
        sys.exit(main())
    except (ValueError, OSError, KeyboardInterrupt) as error:
        print(str(error) or 'Установка прервана. Повторите запуск.', file=sys.stderr)
        sys.exit(1)
