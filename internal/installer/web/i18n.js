'use strict';
function readPreference(key, allowed) {
  try { const value=localStorage.getItem(key);return allowed.includes(value)?value:'system'; }
  catch { return 'system'; }
}
function savePreference(key, value) {
  try { localStorage.setItem(key,value); } catch { /* Preferences still work when storage is unavailable. */ }
}
window.installerTheme = (() => {
  const media=window.matchMedia?.('(prefers-color-scheme: dark)');
  let preference=readPreference('lazgate-installer-theme',['light','dark','system']);
  function render(){document.documentElement.dataset.theme=preference==='system'?(media?.matches?'dark':'light'):preference;}
  function apply(value){preference=['light','dark'].includes(value)?value:'system';savePreference('lazgate-installer-theme',preference);render();}
  media?.addEventListener('change',render);
  render();
  return {apply,get preference(){return preference;}};
})();
window.installerI18n = (() => {
  const catalogs = { en: {}, ru: {
"Settings": "Настройка",
"Confirmation": "Подтверждение",
"Checks": "Проверка",
"Installation": "Установка",
"Continue": "Далее",
"Installation settings": "Параметры установки",
"What will be installed": "Что будет установлено",
"Applications and services": "Приложения и службы",
"LazGate manages users and VPN servers. Service: lazgate.": "LazGate — управление пользователями и VPN-серверами. Служба: lazgate.",
"Caddy provides HTTPS and automatically issues and renews certificates. Service: lazgate-caddy.": "Caddy — веб-сервер для HTTPS, автоматического выпуска и продления сертификатов. Служба: lazgate-caddy.",
"Both services will start automatically when the server starts.": "Обе службы будут запускаться автоматически при старте сервера.",
"System users": "Системные пользователи",
"lazgate runs LazGate; lazgate-caddy runs Caddy.": "lazgate — для запуска LazGate; lazgate-caddy — для запуска Caddy.",
"These service accounts cannot log in to a shell. They are not LazGate administrator accounts.": "Эти служебные пользователи не могут входить в командную оболочку. Это не учётные записи администраторов LazGate.",
"Files and dependencies": "Файлы и компоненты",
"Applications, settings, data and the encryption key will be stored in /opt/lazgate.": "Приложения, настройки, данные и ключ шифрования будут размещены в /opt/lazgate.",
"Required packages will be installed using apt: ca-certificates, curl, jq, openssl, tar and openssh-client.": "Через apt будут установлены необходимые пакеты: ca-certificates, curl, jq, openssl, tar и openssh-client.",
"VPN servers are not installed at this stage. Add them after signing in to LazGate.": "VPN-серверы на этом этапе не устанавливаются. Их можно добавить после входа в LazGate.",
"Back": "Назад",
"Continue to checks": "Перейти к проверке",
"Server checks": "Проверка сервера",
"Certificate issuance and HTTPS availability will be checked during installation.": "Выпуск сертификата и доступность HTTPS будут проверены во время установки.",
"Check again": "Проверить повторно",
"Install": "Установить",
"Custom placeholder": "Собственная заглушка",
"Checking server and settings…": "Проверяем сервер и настройки…",
"Checks passed. You can start installation.": "Проверки пройдены. Можно начать установку.",
"Resolve the errors or return to settings, then run the checks again.": "Устраните ошибки или вернитесь к настройкам, затем запустите проверку повторно.",
"Settings are valid.": "Настройки корректны.",
"Public address": "Публичный адрес",
"Free disk space": "Свободное место",
"At least 512 MiB is available in the installer directory and /opt.": "В каталоге установщика и /opt доступно не менее 512 МиБ.",
"System readiness": "Готовность системы",
"Permissions, directories, service accounts, systemd services and required TCP ports passed validation.": "Проверены права доступа, каталоги, системные пользователи, службы systemd и необходимые TCP-порты.",
  "Install LazGate": "Установка LazGate",
  "Initial installation": "Первичная установка",
  "Secure SSH connection to your server.": "Защищённое подключение через SSH к вашему серверу.",
  "Language": "Язык",
  "Theme": "Тема",
  "System": "Системный",
  "Light": "Светлая",
  "Dark": "Тёмная",
  "Domain": "Домен",
  "Your DNS domain, or auto for a sslip.io address": "Свой DNS-домен или auto для адреса sslip.io",
  "Service name": "Название сервиса",
  "IANA time zone": "Часовой пояс IANA",
  "Cannot be changed after installation.": "После установки изменить нельзя.",
  "Release version": "Версия релиза",
  "Release": "Релиз",
  "Time zone": "Часовой пояс",
  "Public placeholder HTML": "HTML публичной заглушки",
  "Leave blank to use the default placeholder. Maximum 64 KiB.": "Пустое поле оставляет стандартную заглушку. Не более 64 КиБ.",
  "Data retention": "Хранение данных",
  "Detailed VPN history retention, days *": "Хранение подробной истории работы VPN, дней *",
  "How long to retry statistics delivery while disconnected and retain detailed traffic reports. Aggregated statistics are stored separately.": "Срок доставки статистики при отсутствии связи и хранения детальной информации о трафике. Сводная статистика сохраняется отдельно.",
  "Availability history retention, days *": "Хранение истории доступности, дней *",
  "Retention starts at the end of an interval. Open intervals are not deleted.": "Срок отсчитывается от окончания интервала. Незавершённые интервалы не удаляются.",
  "Detailed traffic statistics retention, days *": "Хранение подробной статистики трафика, дней *",
  "How long to retain hourly and daily statistics after each period ends. They are deleted only after being included in larger aggregates. Monthly statistics are retained indefinitely.": "Срок хранения почасовой и суточной статистики после окончания периода. Удаляется только после включения в более крупные сводки. Месячная статистика сохраняется без ограничения срока.",
  "Server communication": "Связь с серверами",
  "Statistics collection interval, seconds *": "Интервал сбора статистики, сек. *",
  "How often to collect traffic, active connections and VPN status. A shorter interval increases detail, load and data volume.": "Как часто собирать трафик, активные подключения и состояние VPN. Меньший интервал повышает детализацию, нагрузку и объём данных.",
  "VPN health check interval, seconds *": "Интервал проверки состояния VPN, сек. *",
  "How often to check the VPN service and report its status.": "Как часто проверять состояние VPN-службы и сообщать его сервису.",
  "Check server and settings": "Проверить сервер и настройки",
  "Confirm installation": "Подтверждение установки",
  "Confirm and install": "Подтвердить и установить",
  "Service": "Сервис",
  "Installation progress": "Ход установки",
  "You can close the browser. Installation will continue on the VPS. Run the same local script to return.": "Можно закрыть браузер: установка продолжится на VPS. Для возврата запустите тот же локальный скрипт.",
  "Retry incomplete step": "Повторить незавершённый этап",
  "Done": "Готово",
  "Open service": "Открыть сервис",
  "Create owner account": "Создать владельца",
  "Invitation code": "Код приглашения",
  "This invitation grants owner access. Do not share it.": "Приглашение даёт доступ владельца. Не передавайте его другим.",
  "Key file: ": "Файл ключа: ",
  ". Keep it with your backup in a safe place. Encrypted data cannot be restored without the original key.": ". Храните его вместе с резервной копией в безопасном месте. Без исходного ключа зашифрованные данные не восстановить.",
  "Close installer": "Завершить работу мастера",
  "Detected automatically": "Определяется автоматически",
  "Reserve directories": "Резервирование каталогов",
  "System packages": "Системные пакеты",
  "Download and verify releases": "Загрузка и проверка релизов",
  "Keys and configuration": "Ключи и конфигурация",
  "Start services": "Запуск сервисов",
  "Check service and HTTPS": "Проверка сервиса и HTTPS",
  "Pending": "Ожидает",
  "Running": "Выполняется",
  "Error": "Ошибка",
  "Preparing directories and checking permissions.": "Подготовка каталогов и проверка прав доступа.",
  "Installing required system packages.": "Установка необходимых системных пакетов.",
  "Downloading the selected release and verifying its files.": "Загрузка выбранного релиза и проверка файлов.",
  "Saving service settings and creating keys.": "Сохранение настроек сервиса и создание ключей.",
  "Configuring and starting services.": "Настройка и запуск служб.",
  "Checking service availability and the secure connection.": "Проверка доступности сервиса и защищённого подключения.",
  "Correct the highlighted fields": "Исправьте поля формы",
  "Resolve the failed checks": "Устраните ошибки проверок",
  "Placeholder HTML must not exceed 64 KiB": "HTML заглушки не должен превышать 64 КиБ",
  "The installer has closed. LazGate is still running.": "Мастер завершён. LazGate продолжает работать.",
  "Run the local script to access the installer.": "Запустите локальный скрипт для доступа к мастеру.",
  "Access expired. Run the local script again.": "Доступ истёк. Запустите локальный скрипт повторно",
  "Access expired. Restart the local script.": "Доступ истёк. Перезапустите локальный скрипт",
  "LazGate and HTTPS checks passed.": "LazGate и HTTPS проверены.",
  "Expires": "Действует до",
  "Detailed VPN history": "Подробная история VPN",
  "Availability history": "История доступности",
  "Detailed statistics": "Подробная статистика",
  "Statistics collection": "Сбор статистики",
  "VPN health checks": "Проверка состояния VPN",
  "Default placeholder": "Стандартная заглушка",
  "Enter a fully qualified DNS name or auto": "Укажите полное DNS-имя или auto",
  "Invalid DNS name": "Недопустимое DNS-имя",
  "Name must contain 1–80 characters without line breaks": "Название должно содержать от 1 до 80 символов без перевода строки",
  "Placeholder HTML must be UTF-8 and no larger than 64 KiB": "HTML заглушки должен быть в UTF-8 и не превышать 64 КиБ",
  "Enter a whole number from 1 to 365 days": "Целое число от 1 до 365 дней",
  "Enter a whole number from 5 to 3600 seconds": "Целое число от 5 до 3600 секунд",
  "Enter latest or vX.Y.Z": "Укажите latest или vX.Y.Z",
  "Enter an IANA time zone": "Укажите часовой пояс IANA",
  "Unknown IANA time zone": "Неизвестный часовой пояс IANA",
  "Permissions, directories, services and ports": "Права, каталоги, сервисы и порты",
  "GitHub HTTPS release source": "Источник релизов GitHub HTTPS",
  "Domain and certificate": "Домен и сертификат",
  "DNS must point to the VPS; inbound TCP ports 80, 443 and 9443 must be accessible. The installer does not modify the firewall. Auto uses the public IPv4 address and sslip.io.": "DNS должен указывать на VPS; входящие TCP 80, 443 и 9443 должны быть доступны. Firewall установщик не меняет. Для auto используется публичный IPv4 и sslip.io",
  "Installation was interrupted. Retry the incomplete step.": "Установка прервана. Повторите незавершённый этап.",
  "At least 512 MiB of free space is required": "Нужно не менее 512 МиБ свободного места",
  "Could not check the VPS or detect its IPv4 address": "Не удалось выполнить проверку VPS или определить IPv4",
  "Installation is already running": "installer is already running",
  "The service did not export an owner invitation. Check diagnostic.private.log.": "Сервис не выдал защищённое приглашение владельца. Проверьте diagnostic.private.log.",
  "Installation has already been confirmed": "operation already confirmed",
  "Installation is in progress": "installation in progress",
  "Invalid configuration": "bad config",
  "This field is required": "Заполните поле",
  "Enter a whole number": "Введите целое число",
  "Enter a number from {min} to {max}": "Введите число от {min} до {max}",
  "The server is considered unavailable after {seconds} seconds without VPN status updates.": "Если сведения о состоянии VPN не поступают в течение {seconds} сек., сервер считается недоступным.",
  "{count} days": "{count} дн.",
  "{count} sec": "{count} сек.",
  "{done} of {total} steps completed": "Завершено {done} из {total} этапов",
  "Elapsed": "Прошло",
  "Duration": "Продолжительность",
  "h": "ч",
  "min": "мин",
  "sec": "сек",
  "Free space: ": "Свободное место: ",
  "At least 512 MiB of free space is required in ": "Нужно не менее 512 МиБ свободного места в "
} };
  const serverMessages = {
  "Установка LazGate": "Install LazGate",
  "Первичная установка": "Initial installation",
  "Защищённое подключение через SSH к вашему серверу.": "Secure SSH connection to your server.",
  "Язык": "Language",
  "Тема": "Theme",
  "Системный": "System",
  "Светлая": "Light",
  "Тёмная": "Dark",
  "Домен": "Domain",
  "Свой DNS-домен или auto для адреса sslip.io": "Your DNS domain, or auto for a sslip.io address",
  "Название сервиса": "Service name",
  "Часовой пояс IANA": "IANA time zone",
  "После установки изменить нельзя.": "Cannot be changed after installation.",
  "Версия релиза": "Release version",
  "Релиз": "Release",
  "Часовой пояс": "Time zone",
  "HTML публичной заглушки": "Public placeholder HTML",
  "Пустое поле оставляет стандартную заглушку. Не более 64 КиБ.": "Leave blank to use the default placeholder. Maximum 64 KiB.",
  "Хранение данных": "Data retention",
  "Хранение подробной истории работы VPN, дней *": "Detailed VPN history retention, days *",
  "Срок доставки статистики при отсутствии связи и хранения детальной информации о трафике. Сводная статистика сохраняется отдельно.": "How long to retry statistics delivery while disconnected and retain detailed traffic reports. Aggregated statistics are stored separately.",
  "Хранение истории доступности, дней *": "Availability history retention, days *",
  "Срок отсчитывается от окончания интервала. Незавершённые интервалы не удаляются.": "Retention starts at the end of an interval. Open intervals are not deleted.",
  "Хранение подробной статистики трафика, дней *": "Detailed traffic statistics retention, days *",
  "Срок хранения почасовой и суточной статистики после окончания периода. Удаляется только после включения в более крупные сводки. Месячная статистика сохраняется без ограничения срока.": "How long to retain hourly and daily statistics after each period ends. They are deleted only after being included in larger aggregates. Monthly statistics are retained indefinitely.",
  "Связь с серверами": "Server communication",
  "Интервал сбора статистики, сек. *": "Statistics collection interval, seconds *",
  "Как часто собирать трафик, активные подключения и состояние VPN. Меньший интервал повышает детализацию, нагрузку и объём данных.": "How often to collect traffic, active connections and VPN status. A shorter interval increases detail, load and data volume.",
  "Интервал проверки состояния VPN, сек. *": "VPN health check interval, seconds *",
  "Как часто проверять состояние VPN-службы и сообщать его сервису.": "How often to check the VPN service and report its status.",
  "Проверить сервер и настройки": "Check server and settings",
  "Подтверждение установки": "Confirm installation",
  "Подтвердить и установить": "Confirm and install",
  "Сервис": "Service",
  "Ход установки": "Installation progress",
  "Можно закрыть браузер: установка продолжится на VPS. Для возврата запустите тот же локальный скрипт.": "You can close the browser. Installation will continue on the VPS. Run the same local script to return.",
  "Повторить незавершённый этап": "Retry incomplete step",
  "Готово": "Done",
  "Открыть сервис": "Open service",
  "Создать владельца": "Create owner account",
  "Код приглашения": "Invitation code",
  "Приглашение даёт доступ владельца. Не передавайте его другим.": "This invitation grants owner access. Do not share it.",
  "Файл ключа: ": "Key file: ",
  ". Храните его вместе с резервной копией в безопасном месте. Без исходного ключа зашифрованные данные не восстановить.": ". Keep it with your backup in a safe place. Encrypted data cannot be restored without the original key.",
  "Завершить работу мастера": "Close installer",
  "Определяется автоматически": "Detected automatically",
  "Резервирование каталогов": "Reserve directories",
  "Системные пакеты": "System packages",
  "Загрузка и проверка релизов": "Download and verify releases",
  "Ключи и конфигурация": "Keys and configuration",
  "Запуск сервисов": "Start services",
  "Проверка сервиса и HTTPS": "Check service and HTTPS",
  "Ожидает": "Pending",
  "Выполняется": "Running",
  "Ошибка": "Error",
  "Подготовка каталогов и проверка прав доступа.": "Preparing directories and checking permissions.",
  "Установка необходимых системных пакетов.": "Installing required system packages.",
  "Загрузка выбранного релиза и проверка файлов.": "Downloading the selected release and verifying its files.",
  "Сохранение настроек сервиса и создание ключей.": "Saving service settings and creating keys.",
  "Настройка и запуск служб.": "Configuring and starting services.",
  "Проверка доступности сервиса и защищённого подключения.": "Checking service availability and the secure connection.",
  "Исправьте поля формы": "Correct the highlighted fields",
  "Устраните ошибки проверок": "Resolve the failed checks",
  "HTML заглушки не должен превышать 64 КиБ": "Placeholder HTML must not exceed 64 KiB",
  "Мастер завершён. LazGate продолжает работать.": "The installer has closed. LazGate is still running.",
  "Запустите локальный скрипт для доступа к мастеру.": "Run the local script to access the installer.",
  "Доступ истёк. Запустите локальный скрипт повторно": "Access expired. Run the local script again.",
  "Доступ истёк. Перезапустите локальный скрипт": "Access expired. Restart the local script.",
  "LazGate и HTTPS проверены.": "LazGate and HTTPS checks passed.",
  "Действует до": "Expires",
  "Подробная история VPN": "Detailed VPN history",
  "История доступности": "Availability history",
  "Подробная статистика": "Detailed statistics",
  "Сбор статистики": "Statistics collection",
  "Проверка состояния VPN": "VPN health checks",
  "Стандартная заглушка": "Default placeholder",
  "Укажите полное DNS-имя или auto": "Enter a fully qualified DNS name or auto",
  "Недопустимое DNS-имя": "Invalid DNS name",
  "Название должно содержать от 1 до 80 символов без перевода строки": "Name must contain 1–80 characters without line breaks",
  "HTML заглушки должен быть в UTF-8 и не превышать 64 КиБ": "Placeholder HTML must be UTF-8 and no larger than 64 KiB",
  "Целое число от 1 до 365 дней": "Enter a whole number from 1 to 365 days",
  "Целое число от 5 до 3600 секунд": "Enter a whole number from 5 to 3600 seconds",
  "Укажите latest или vX.Y.Z": "Enter latest or vX.Y.Z",
  "Укажите часовой пояс IANA": "Enter an IANA time zone",
  "Неизвестный часовой пояс IANA": "Unknown IANA time zone",
  "Права, каталоги, сервисы и порты": "Permissions, directories, services and ports",
  "Источник релизов GitHub HTTPS": "GitHub HTTPS release source",
  "Домен и сертификат": "Domain and certificate",
  "DNS должен указывать на VPS; входящие TCP 80, 443 и 9443 должны быть доступны. Firewall установщик не меняет. Для auto используется публичный IPv4 и sslip.io": "DNS must point to the VPS; inbound TCP ports 80, 443 and 9443 must be accessible. The installer does not modify the firewall. Auto uses the public IPv4 address and sslip.io.",
  "Установка прервана. Повторите незавершённый этап.": "Installation was interrupted. Retry the incomplete step.",
  "Нужно не менее 512 МиБ свободного места": "At least 512 MiB of free space is required",
  "Не удалось выполнить проверку VPS или определить IPv4": "Could not check the VPS or detect its IPv4 address",
  "Installation already running / Установка уже выполняется": "Installation is already running",
  "installer is already running": "Installation is already running",
  "Сервис не выдал защищённое приглашение владельца. Проверьте diagnostic.private.log.": "The service did not export an owner invitation. Check diagnostic.private.log.",
  "operation already confirmed": "Installation has already been confirmed",
  "installation in progress": "Installation is in progress",
  "bad config": "Invalid configuration"
};
  const languages = { en: 'English', ru: 'Русский' };
  let preference=readPreference('lazgate-installer-language',[...Object.keys(languages),'system']);
  const systemLanguage=()=>{
    const code=(navigator.language||'').toLowerCase().split('-')[0];
    return Object.hasOwn(languages,code)?code:'en';
  };
  let locale=preference==='system'?systemLanguage():preference;
  catalogs.ru['theme\u0004System'] = 'Системная';
  function t(text, values = {}, context) {
    text = serverMessages[text] || text;
    // These diagnostics originate from the installer backend, not from UI labels.
    text = text.replace(/^Свободное место: /, 'Free space: ').replace(/^Нужно не менее 512 МиБ свободного места в /, 'At least 512 MiB of free space is required in ')
      .replace(/^GitHub вернул (\d+). Проверьте сеть\/лимит API$/, 'GitHub returned $1. Check the network and API rate limit')
      .replace(/^Этап (.+) завершился с ошибкой\. Проверьте защищённый diagnostic.private.log на VPS; исправьте причину и повторите этап$/, 'Step $1 failed. Check the protected diagnostic.private.log on the VPS, resolve the cause and retry');
    let result = (context && catalogs[locale]?.[context+'\u0004'+text]) || catalogs[locale]?.[text] || text;
    if(locale === 'ru') result = result.replace(/^Free space: /, catalogs.ru['Free space: '])
      .replace(/^At least 512 MiB of free space is required in /, catalogs.ru['At least 512 MiB of free space is required in '])
      .replace(/^GitHub returned (\d+). Check the network and API rate limit$/, 'GitHub вернул $1. Проверьте сеть/лимит API')
      .replace(/^Step (.+) failed. Check the protected diagnostic.private.log on the VPS, resolve the cause and retry$/, 'Этап $1 завершился с ошибкой. Проверьте защищённый diagnostic.private.log на VPS; исправьте причину и повторите этап');
    return result.replace(/\{(\w+)\}/g, (placeholder,key) => values[key] === undefined ? placeholder : String(values[key]));
  }
  function render() {
    locale=preference==='system'?systemLanguage():preference;document.documentElement.lang=locale;
    const select=document.querySelector('#language');
    if(select)for(const [code,name] of Object.entries(languages)){
      if(!Array.from(select.options).some(option=>option.value===code))select.add(new Option(name,code),select.options.length-1);
    }
    for(const el of document.querySelectorAll('[data-i18n]'))el.textContent=t(el.dataset.i18n,{},el.dataset.i18nContext);
    for(const el of document.querySelectorAll('[data-i18n-aria]'))el.setAttribute('aria-label',t(el.dataset.i18nAria));
    document.title=t('Install LazGate');
  }
  function apply(value) {
    preference=Object.hasOwn(languages,value)?value:'system';
    savePreference('lazgate-installer-language',preference);render();
  }
  return {t,apply,render,get locale(){return locale;},get preference(){return preference;}};
})();
