# Клиентские представления подключений

Данные доступа VPN принадлежат подключению. Сервис `subscriptions.Exporter` загружает одно подключение, проверяет его принадлежность пользователю и текущее состояние пользователя, подключения и сервера, затем формирует запрошенное представление по актуальным настройкам. Переключение клиента или профиля маршрутизации не создаёт новое подключение, не выделяет новый адрес и не перевыпускает данные доступа.

## Поддерживаемые представления

| Протокол | Идентификатор представления | Действия и ограничения |
| --- | --- | --- |
| Hysteria2 | `happ-subscription` | Обычный URL подписки, импорт в Happ и QR; универсальная маршрутизация через адаптер Happ |
| Hysteria2 | `hy2-uri` | Копирование и QR; без клиентской маршрутизации; экранирование данных доступа, IPv6-адреса, SNI, Salamander и Gecko |
| AmneziaWG | `amnezia-conf` | Файл, копирование, существующий импорт через `vpn://` и QR; без доменной маршрутизации |
| MASQUE | `apple-relay` | Профили Apple Network Relay All, Telegram и Social AI; Basic или клиентский сертификат; необходима поддержка TCP и UDP |
| MASQUE | `masque-http3-{port}` | Существующий JSON для конкретного потребителя; только Basic |
| MASQUE | `masque-http2-{port}` | Существующий JSON для конкретного потребителя; только Basic |

Реестр реализован в коде. Он учитывает транспорт и режим авторизации MASQUE, а также неподдерживаемую обфускацию Hysteria. Для метаданных запрашивается только необходимая часть настроек, без загрузки данных доступа и закрытых ключей центра сертификации. Добавление клиента требует записи в реестре и адаптера, без новых данных доступа или моделей подключения. Новые HY2-клиенты и их проверенные ограничения описаны ниже. Для ручного `hy2-uri` разрешены Salamander и Gecko, предусмотренные [официальным форматом URI Hysteria](https://v2.hysteria.network/docs/developers/URI-Scheme/). Совместимость Gecko с Happ не подтверждена: при Gecko предлагается ручной URI, а запрос экспорта Happ возвращает конкретную причину ограничения. Это ограничение адаптера Happ, а не сервера или формата `hy2://`.

Поле `connections.protocol` сохранено: от него зависят синхронизация, агенты протоколов и телеметрия. При создании подключения по-прежнему проверяется соответствие протокола типу узла. Удаление поля потребует отдельной миграции, затрагивающей все протоколы.

## Группы и профили клиентов

Профили организованы в две таблицы:

| Таблица | Содержимое |
| --- | --- |
| `profile_groups` | UUID группы, общий slug и название, даты создания и изменения |
| `client_profiles` | UUID профиля, UUID группы, клиент, собственные копии slug и названия, описание, статус и полный набор универсальных правил в `config_json` |

Каждый клиентский профиль самодостаточен. Ограничения уникальности: `(group_id, client)` и `(client, slug)`. Группа объединяет профили по смыслу, но при выдаче не читается. Подписка выбирает одну активную запись по `client + slug`, без JOIN и без наследования. Метаданные страницы не включают правила; интерфейс показывает только профили выбранного клиента. Если записи для клиента нет, профиль ему не предлагается и подстановка профиля другого клиента не выполняется.

В `config_json` хранятся универсальные правила: версия схемы, упорядоченный список сопоставлений `domain`, `domain_suffix`, `ip`, `cidr`, действия `vpn`, `direct`, `block` и действие по умолчанию. Это не готовая конфигурация Happ. Адаптер выбранного клиента формирует её при запросе и отклоняет правила, которые не может выразить полностью.

Например, группа `social` может содержать отдельные профили Happ и другого поддерживаемого клиента. У них одинаковые slug и названия при создании, но собственные наборы универсальных правил. Автоматического объединения, наследования или синхронизации правил нет. Редактор и автоматическая синхронизация копий slug и названия пока не реализованы; правило обновления через группу оставлено для будущего редактора.

Начальная схема создаёт группы All, Telegram и Social AI и независимые профили поддерживаемых клиентов. У All действие по умолчанию — VPN. Изменения профилей сохраняются при перезапуске; удалённые профили не восстанавливаются.

## HTTP API и интерфейс

- Метаданные страницы и сессии содержат подключения, возможности представлений и описания профилей маршрутизации, без тел конфигураций.
- `POST /client/v1/representation` и `/client/v1/session/representation` формируют по запросу одно представление и возвращают тело, отдельный subscription_url для подписок и ссылку импорта, если она предусмотрена. Входные поля: `connection_id`, `representation`, необязательное `profile`.
- Соответствующие методы `/representation/qr` используют тот же экспорт для QR. Существующий лимит запросов QR отделён от лимита обычного экспорта.
- Авторизованный `GET /client/v1[/session]/representations/{connection}/{representation}/download` отдаёт файл. Для Apple используется этот URL, чтобы мобильный браузер мог распознать ответ как профиль.
- `/export/{subscription-token}?client=happ&representation=happ-subscription&profile=all` возвращает актуальную подписку с заголовками маршрутизации. Токен принадлежит подключению и повторно используется при переключении вариантов. Другие поддерживаемые пары клиента и представления используют тот же метод.
- Сохранены полная и базовая авторизация портала, CSRF, проверки срока действия и отзыва токенов, блокировки и удаления пользователей и подключений. Поведение режима обслуживания не изменено. Ответы экспорта помечены `no-store`.

В рабочем окружении используется настроенный публичный базовый HTTPS URL. Локальный Docker-стенд использует HTTP на localhost. Новые ссылки импорта Happ оборачивают обычный URL в `happ://add/`; обращения к внешнему сервису шифрования отсутствуют. Интерфейс разрешает для ссылок импорта только схемы существующих адаптеров.

Создание подключений администратором и пользователем возвращает метаданные подключения и использует существующий механизм доступа к порталу. Готовые экспорты не возвращаются и не сохраняются. Изменение настроек сервера публикует изменения настроек протокола и необходимых материалов без генерации экспортов всех пользователей. При смене подсети Amnezia по-прежнему проверяются уже выделенные адреса.

## Начальная схема

Поддерживается чистая установка. Каждое хранилище создаётся одной начальной SQL-миграцией: актуальные таблицы, индексы и встроенные профили сразу, без промежуточных моделей и преобразования сохранённых экспортов. Обновление баз прежних версий не поддерживается. Механизм Goose сохранён для будущих последовательных миграций.

Новые идентификаторы Apple детерминированно выводятся из UUID подключения. Случайный пароль контейнера атомарно сохраняется один раз; успешная вставка возвращает данные через `DO NOTHING RETURNING data_encrypted`, а при конфликте отдельный `SELECT` читает победившую запись. Байты PKCS#12 могут различаться из-за случайности при сериализации, но сертификат, ключ, идентификаторы и пароль остаются неизменными. Готовые тела профиля и PKCS#12 не сохраняются.

Подписки используют `/export/` и `/export-group/`. Happ получает обычные URL без шифрования.

## Проверки и измерения

Измерения выполнены на Apple M1 Max, Go darwin/arm64, локальной SQLite, с одним подключением в каждом наборе данных бенчмарка. Это измерения генератора, а не сетевой задержки или пропускной способности рабочего сервера. Число SQL-запросов не включает HTTP-проверку токена. Кеш готовых ответов не добавлялся.

| Повторный экспорт | Время на операцию | Выделено байт на операцию | Выделений памяти на операцию | SQL-запросов |
| --- | ---: | ---: | ---: | ---: |
| HY2 URI | 95 мкс | 12 520 | 306 | 5 |
| Happ | 220 мкс | 79 175 | 600 | 6 |
| Amnezia: файл и импорт | 504 мкс | 1 273 932 | 1 912 | 5 |
| Apple Basic | 143 мкс | 50 170 | 498 | 6 |
| Apple с сертификатом | 896 мкс | 185 589 | 3 179 | 6 |

Первый экспорт Apple с сертификатом: 1,65 мс, 191 740 байт и 3 284 выделения памяти; 20 итераций, подготовка тестовых данных исключена. Этот замер сделан до оптимизации `RETURNING`: тогда первый экспорт выполнял 9 SQL-запросов. После оптимизации тест подтверждает 8 запросов при первой вставке без конфликта; повторный экспорт выполняет 6. Время и выделения памяти после оптимизации отдельно не измерялись. Для остальных первых экспортов создание дополнительных данных представления не требуется. Параллельные измерения `RunParallel` при GOMAXPROCS=10: Happ — 260 мкс/операцию, Amnezia — 434 мкс/операцию, Apple с сертификатом — 1,28 мс/операцию. Эти значения отражают совокупную производительность, а не задержку отдельного запроса. Отдельный тест с 12 конкурентными запросами Apple проверяет стабильность идентификаторов и неизменность закрытого ключа.

Профилирование CPU смешанного бенчмарка показывает существенную долю затрат на ОС, среду выполнения и синхронизацию SQLite; при упаковке сертификата заметен PBKDF2. Основной источник выделений памяти — создание zlib/flate writer при экспорте Amnezia. Профили включают подготовку тестовых данных, поэтому служат для диагностики, а не для изолированного учёта CPU каждого экспорта. Необходимость постоянного кеша экспортов не выявлена.

Проверки включают тесты серверной части и интерфейса, сборку (`make check`), поиск гонок данных в подписках и хранилище, интеграционные тесты хранилища на настоящем PostgreSQL, чистую установку и сохранность данных при повторном открытии, обновление ответа по прежнему URL после смены адреса или порта, истёкшие и отозванные токены, заблокированных и удалённых пользователей и подключения, отказ при неподдерживаемой семантике маршрутизации и параллельную генерацию Apple.

Docker-стенд использовал реальные локально созданные подключения Hysteria, AmneziaWG и MASQUE с работающими агентами протоколов. Проверены все шесть предлагаемых экспортов, заголовки подписки и методы QR; метаданные не содержали готовых конфигураций. Проверка в браузере охватила десктопную и мобильную версии (390×844), светлую и тёмную темы, английский и русский языки, переключение представлений и появление выбора маршрутизации только для поддерживаемого представления.

Не проверены: импорт в установленные приложения Happ, Amnezia и Apple, прохождение трафика через туннель этих приложений и работа внешней зашифрованной обёртки Happ. Успешная HTTP-выдача экспортов не подтверждает эти сценарии.

## Hiddify, sing-box и V2Box (28 ноября 2026)

Добавлены стабильные пары `hiddify` / `hiddify-subscription`, `sing-box` /
`sing-box-config`, `v2box` / `v2box-subscription`. Только для Hysteria2.
`Subscription` больше не подразумевает `Routing`. Реестр HY2-адаптеров отвечает
за совместимость, тело, заголовки и import URL. Проверки владельца и состояния,
загрузка единственного клиентского профиля, credentials и токен остаются общими.
Старые пути Happ сохраняются.

| Клиент | Подписка, QR, файл | Импорт | All / Telegram / Social AI | DNS | Обфускация | Закреплённая версия и проверка |
| --- | --- | --- | --- | --- | --- | --- |
| Happ | Существующий URI + routing header; QR | Существующий `happ://add/` | Без изменений | Существующий Happ DoH | Salamander; Gecko отклонён | Регрессионные Go/HTTP/UI-тесты; GUI приложения не проверялся |
| Hiddify | HY2 URI, обновляемый URL, QR URL/импорта, `.txt` | `hiddify://import/…`; схема документирована для приложения, GUI iOS/Android/macOS не проверен | **Нет управляемых профилей**; правила задаёт приложение | Настройки приложения | Без обфускации, Salamander; Gecko отклонён | App 5.9.15, release core 5.9.15 (`4e5a9a3`, fork sing-box `1.15.0-alpha.13`); выполнены настоящий parser и builder Linux arm64 |
| sing-box | Полный JSON, обновляемый URL, QR URL, `.json` | URL вручную как remote profile или файл в SFA/SFI; deep link не выдаётся | Все три; независимые записи, точный порядок, IPv4/IPv6, blocking fallback | Cloudflare DoH через VPN; Google DoH напрямую для bootstrap/прямых доменов; без FakeDNS | Без обфускации, Salamander; Gecko отклонён | Core **1.12.0**; `check`, реальный Linux TUN, TCP/UDP и HY2. GUI SFA/SFI iOS/Android/macOS не проверен |
| V2Box basic | HY2 URI, обновляемый URL, QR URL/импорта, `.txt` | `v2box://install-sub?url=…`; документировано iOS/Android; macOS GUI не проверен | **Нет управляемых профилей**, включая эквивалент All с LAN-исключениями | Настройки приложения | Без обфускации; Salamander и Gecko отклонены до проверки | Ориентир iOS/macOS **10.2.0**; Android version/core не закреплены экспериментом. Проверены контракт документации, выдача и escaping; реальный импорт/туннель V2Box не проверен |

Версия core не является обещанием проверки всех оболочек с этим core или будущих
версий схемы. В GUI для sing-box показана именно проверенная версия 1.12.0.
У базового URI-представления V2Box маршрутизация отсутствует, а Salamander
по-прежнему отклоняется. Дополнительное JSON-представление `v2box-config`
и проверка его нативного Xray HY2 описаны в последнем разделе документа.

### Основания для ограничений

- [Hiddify URL scheme и форматы подписок](https://hiddify.com/app/URL-Scheme/).
  Исследован [app 5.9.15](https://github.com/hiddify/hiddify-app/tree/v5.9.15):
  `profile_repository.dart` вызывает validation с profile options при импорте и
  обновлении. В [core 5.9.15 parser](https://github.com/hiddify/hiddify-core/blob/v5.9.15/v2/config/parser.go)
  обычный JSON сохраняет только outbounds/endpoints. В
  [builder](https://github.com/hiddify/hiddify-core/blob/v5.9.15/v2/config/builder.go)
  `setRoutingOptions` заменяет `options.Route`, даже после `EnableFullConfig`.
  Эксперимент `build --full-config` с правилом reject для `sentinel.test` подтвердил
  исчезновение правила. Поэтому не используется отдельный импорт глобальных
  правил: он меняет настройки других профилей и не даёт атомарного обновления
  подписки. Выполненный parser/build подтвердил полный HY2 пароль `UUID:password`,
  IPv6 адрес, Unicode tag, SNI, проверку TLS и Salamander.
- [V2Box protocols](https://v2box.app/guide/protocols),
  [subscriptions](https://v2box.app/developers/subscriptions),
  [URL schemes](https://v2box.app/developers/url-schemes),
  [App Store и история версий](https://apps.apple.com/us/app/v2box-v2ray-client/id6446814690).
  Документация заявляет HY2 URI, списки URI и массивы Xray JSON; не описывает
  достаточный проверяемый контракт HY2 outbound + маршруты для обеих платформ.
  Это было ограничением первоначального исследования. Дополнительная проверка
  нативного Xray HY2 и JSON-представление описаны в последнем разделе.
- [sing-box 1.12.0](https://github.com/SagerNet/sing-box/releases/tag/v1.12.0),
  [Android](https://sing-box.sagernet.org/clients/android/),
  [Apple](https://sing-box.sagernet.org/clients/apple/).
  Используются typed DNS servers, route actions `sniff`, `hijack-dns`, `resolve`,
  `route`, `reject`, современный TUN `address`. Нет устаревшего block outbound,
  insecure TLS или автоматически скопированных серверных Brutal-лимитов.

### Маршрутизация, DNS и файлы

sing-box сохраняет каждое правило отдельно, в исходном порядке. `domain` не
превращается в suffix. Блокирующий fallback — завершающий `reject`; валидный
`route.final` после него недостижим. DNS hijacking и passive sniffing дают имя
для обычного DNS/HTTP/TLS, `reverse_mapping` сохраняет соответствие ответов DNS.
Не обещается распознавание имени в произвольном шифрованном трафике, ECH, DoH
стороннего приложения или при неоднозначном shared IP. `resolve` перед
пользовательскими правилами позволяет применять IP/CIDR правила к доменным
назначениям; порядок пользовательских domain/IP правил при этом не меняется.

DNS выбирает Cloudflare или Google по доменным правилам и fallback, не блокирует
ответы по этим правилам: окончательное DIRECT/VPN/BLOCK решает packet routing.
Перекрывающиеся IP-правила могут выбрать другой путь для последующего соединения,
чем путь DNS-запроса. Это не обещание побитового совпадения DNS-политики Happ.
Оба DoH сервера имеют фиксированные bootstrap IP и проверяемое TLS-имя.
Сам VPN outbound разрешает домен сервера через прямой Google DoH, а
`auto_detect_interface` привязывает исходящие соединения к внешнему интерфейсу,
исключая рекурсию через TUN. Адрес сервера IPv6 не отключает и не включает IPv6
внутри VPN: TUN всегда имеет отдельные IPv4 и IPv6 адреса. Фактическая доступность
IPv6 зависит от сети сервера; IPv6 egress в стенде не проверен.

Ответ portal representation содержит **`body`** с настоящим содержимым и отдельное
**`subscription_url`**. UI копирует URL, скачивает body. QR содержит только URL
или app URL. Авторизованный download передаёт `profile` в тот же Build и выдаёт
соответствующие MIME/расширение. Неверный client/representation/profile отвергается.
Happ routing header не попадает другим клиентам; Hiddify и V2Box получают поддерживаемый
`profile-title` с base64 Unicode (у V2Box это заголовок iOS); V2Box также получает
`announce` с ограничением базовой подписки. Для sing-box неподтверждённые заголовки
описаний не выдумываются. Лимиты/traffic/expire не синтезируются, portal token в
подписку не попадает. Обычная подписка содержит имя подключения в URI fragment;
sing-box оболочка задаёт своё отображаемое имя remote profile. Названия и описания
всех управляемых профилей доступны в портале.

Начальная схема содержит независимые профили sing-box и V2Box в общих группах. Для Hiddify копии All/Telegram/Social AI не создаются: маршрутизацией управляет приложение.

### Воспроизводимые проверки

```sh
make check
LAZ_TEST_SING_BOX=/path/to/sing-box-1.12.0 go test ./internal/server/subscriptions -run 'Test(NewHysteria|SingBox)'
LAZ_TEST_HY2_NETWORK=1 LAZ_TEST_HY2_PUBLIC_DNS=1 go test ./internal/server/subscriptions -run TestSingBoxNetwork -v
LAZ_TEST_POSTGRES_URL='postgres://.../postgres?sslmode=disable' go test ./internal/server/storage -run TestPostgresConnectionDataModel -v
python3 deploy/dev/hy2-client-check/hiddify.py /path/to/hiddify-core-linux-arm64 /path/to/temporary-fixtures
go test ./internal/server/subscriptions -run '^$' -bench BenchmarkNewHysteriaSubscriptions -benchtime=150ms -benchmem
go test ./internal/server/storage -run TestExportSQLQueryCounts -v
```

Сетевой стенд создаёт собственные Docker network/containers и удаляет их после
проверки. Не использует данные рабочего сервера. Настоящие sing-box client/server
1.12.0 соединяются по HY2; сгенерированный TUN сохраняется. Только в fixture
добавляется доверенный тестовый сертификат и локальный DNS для контрольных имён.
Реальные адреса источника на TCP/UDP target подтверждают VPN/DIRECT; timeout и
terminal reject подтверждают BLOCK. Проверены exact domain до перекрывающего
suffix и ошибочное TLS-имя (соединение не проходит). Дополнительный public-DNS
режим использует настоящие Cloudflare/Google DoH, проверяя резолвинг через VPN и
напрямую. Полноценный системный импорт и обновление в мобильных GUI этим тестом
не заменяются.

HTTP-тесты охватывают новые клиенты и все три sing-box профиля, стабильный URL
при смене endpoint, no-store/MIME/изоляцию Happ headers, чужой client, отсутствующий
profile, истёкшие/отозванные токены, held/deleted пользователей и подключений,
полную/базовую авторизацию, CSRF, QR и совпадение download с выбранным профилем.
UI-тесты проверяют сайт выбранного клиента, его собственные профили, отсутствие
старого результата после переключения, копирование URL отдельно от скачивания
тела. Ручной visual QA новых экранов на мобильной/десктопной ширине и в обеих темах
не выполнен; тема и layout не менялись. Импорт iOS/Android/macOS всех новых
приложений остаётся непроверенным.

Короткий benchmark, Apple M1 Max / darwin arm64 / SQLite; подготовка вне замера,
без HTTP token authentication, без кеша:

| Экспорт | мкс/операцию | байт/операцию | allocations | SQL |
| --- | ---: | ---: | ---: | ---: |
| Hiddify basic | 103 | 13 176 | 307 | 5 |
| sing-box All | 141 | 30 548 | 395 | 6 |
| sing-box Telegram | 179 | 74 609 | 464 | 6 |
| sing-box Social AI | 344 | 251 405 | 738 | 6 |
| V2Box basic | 97 | 13 176 | 307 | 5 |

## V2Box: полный Xray JSON после дополнительного исследования

Добавлено отдельное представление **`v2box-config`**, client **`v2box`**, kind
**`xray_json`**, `Routing=true`. Старое `v2box-subscription` остаётся URI-подпиской
без профилей только для ранее выданных ссылок. В GUI доступен один вариант
«V2Box» — полный JSON с профилями; базовая URI-подписка скрыта. Hiddify не изменён.

| Возможность | `v2box-config` |
| --- | --- |
| Формат | JSON-массив с одной полной Xray-конфигурацией: inbounds, outbounds, routing, dns, remarks |
| All / Telegram / Social AI | Отдельные независимые ClientProfile, скопированные из текущих Happ один раз |
| Правила | `full:` для точного domain, `domain:` для suffix, отдельные IP/CIDR, исходный порядок |
| Fallback | Явное последнее правило `network: tcp,udp` → vpn/direct/block |
| DNS | Cloudflare DoH через HY2, Google DoH напрямую; прямой bootstrap имени VPN-сервера; без FakeDNS |
| TLS и credentials | `UUID:password` целиком в `hysteriaSettings.auth`, проверяемое TLS-имя, без insecure |
| Обфускация | Salamander через Xray `finalmask.udp`; Gecko отклонён |
| Подписка / импорт / QR | Существующий `/export/` и `v2box://install-sub?url=…`, QR содержит ссылку |
| Файл | Тот же массив JSON, `application/json`, `.json`, выбранный профиль |
| Метаданные | `remarks`: подключение + профиль; base64 `profile-title` и `announce` с описанием профиля |
| Закреплённый core | Xray **26.7.28**, commit **5ca6f4b** |
| Целевая версия приложения | Apple V2Box **10.2.0**; история **10.1.8** явно указывает Xray 26.7.28 |
| Граница проверки | Core и серверные API проверены; импорт и обновление в V2Box 10.2.0 macOS проверены; туннель приложения и GUI iOS/Android не проверены |

### Почему HY2 может работать в полном JSON

Это нативная поддержка Xray, а не sing-box outbound внутри Xray JSON:

```json
{
  "protocol": "hysteria",
  "tag": "vpn",
  "settings": {"version": 2, "address": "vpn.example", "port": 443},
  "streamSettings": {
    "network": "hysteria",
    "security": "tls",
    "hysteriaSettings": {"version": 2, "auth": "UUID:password"},
    "tlsSettings": {"serverName": "vpn.example", "allowInsecure": false, "alpn": ["h3"]}
  }
}
```

Исходники закреплённого [Xray 26.7.28](https://github.com/XTLS/Xray-core/tree/v26.7.28)
содержат `infra/conf/hysteria.go`, `proxy/hysteria`, QUIC transport и Salamander.
[Описание outbound](https://xtls.github.io/en/config/outbounds/hysteria.html) и
[transport](https://xtls.github.io/en/config/transports/hysteria.html) подтверждают
разделение endpoint в `settings` и аутентификации в `hysteriaSettings`.
История [V2Box Apple](https://apps.apple.com/us/app/v2box-v2ray-client/id6446814690)
указывает Xray 26.7.28 начиная с 10.1.8; последующие версии описывают исправления
HY2/FinalMask и Custom JSON.

Разработчик V2Box документирует [полный Xray JSON с routing](https://v2box.app/guide/protocols)
и [JSON-массив в подписке](https://v2box.app/developers/subscriptions).
[Creators API](https://v2box.app/docs) дополнительно требует `protocol` и `tag`
у каждого outbound для iOS — генератор соблюдает это условие. Внешний Creators
API не вызывается, credentials третьим сторонам не отправляются.

Поддержка формата подтверждена также реальным импортом в **V2Box 10.2.0 для
macOS** (28 ноября 2026). Из текущего `NewExporter.Build` получены профили All,
Telegram и Social AI на тестовой SQLite и фиктивных реквизитах. Приложение
загрузило JSON-массив по локальному HTTP URL, показало тип JSON и статус VALID
в редакторе. Содержимое JSON, считанное из редактора через accessibility,
совпало с источником после канонизации: All — 14 правил, Telegram — 43,
Social AI — 172. Сохранились HY2, DNS, credentials, точные правила и их порядок.
Заголовок announce отобразился в списке подписки.

Обновление проверено по тому же URL: источник изменён с одного конфига на три,
а в All изменены remarks и порт endpoint с 443 на 8443. Кнопка синхронизации
загрузила три записи; редактор подтвердил новое имя и порт и совпадение всего
обновлённого JSON с источником. JSON в редакторе сравнивался после сортировки
ключей объектов, без изменения порядка массивов.

Это проверка импортера и ручного обновления подписки, а не рабочего туннеля
приложения: адрес сервера тестовый `2001:db8::1`, поэтому автоматические ping
показывают timeout; VPN не включался. Выбор SOCKS inbound оболочкой, запуск
туннеля, импорт через deep link/QR, GUI iOS/Android и автоматическое обновление
по расписанию этим прогоном не подтверждены. Для Android точная версия core
не установлена; требуется Xray 26.7.28 или новее. Старые базовые URL сохранены
для совместимости, но в каталоге базовый вариант не предлагается.

### Порядок правил и DNS

Используется **`IPOnDemand`**, а не `IPIfNonMatch`: последний сначала обходит правила
без IP-резолвинга, а catch-all может вообще предотвратить повторный проход.
Это способно нарушить универсальный порядок «IP-блокировка перед разрешающим
доменом». `IPOnDemand` подключает DNS к routing context до первого прохода;
проверка IP-правила разрешает имя на месте. Каждое исходное правило сохраняется
отдельной записью. Sniffing ограничен маршрутизацией (`routeOnly=true`), не
подменяет назначение по обнаруженному имени.

Служебные DNS-соединения имеют отдельные tags и маршруты перед пользовательскими
правилами, что предотвращает цикл bootstrap через HY2. IP для `dns.google` и
`cloudflare-dns.com` заданы в hosts, TLS DoH продолжает проверять доменное имя.
DNS-серверы для доменных правил упорядочены, `finalQuery` и
`disableFallbackIfMatch` не дают незаметно перейти к другому resolver после
совпадения. IP-правила определяют путь трафика, не путь DNS-запроса. Core может
передавать доменное назначение HY2-серверу, который выполняет собственный DNS;
это поведение HY2 не является FakeDNS или гарантией одинаковых DNS-ответов на
клиенте и сервере. Произвольный зашифрованный трафик распознавать не обещается.

Custom JSON предоставляет локальный SOCKS5 `127.0.0.1:10808` с UDP. Создание и
защита ОС VPN-интерфейса принадлежат V2Box; этот экспорт не настраивает отдельный
системный TUN поверх TUN приложения. Автоподмена inbounds конкретными оболочками
не подтверждена, поэтому минимальный полный конфиг сохраняет явный SOCKS inbound.

### Хранилище и проверки

Профили V2Box создаются начальной схемой. Они независимы от Happ; credentials и токены не копируются. Повторный запуск не перезаписывает правки и не восстанавливает удалённые профили.

Дополнительные воспроизводимые команды:

```sh
LAZ_TEST_XRAY=/path/to/xray-26.7.28 go test ./internal/server/subscriptions -run TestV2Box -v
LAZ_TEST_XRAY_LINUX=/path/to/linux-arm64/xray LAZ_TEST_HYSTERIA_LINUX=/path/to/linux-arm64/laz-hysteria LAZ_TEST_HY2_PUBLIC_DNS=1 go test ./internal/server/subscriptions -run TestV2BoxNetwork -v
go test ./internal/server/subscriptions -run '^$' -bench BenchmarkV2BoxJSON -benchtime=150ms -benchmem
```

JSON всех стандартных профилей и трёх fallback проходит `xray run -test`.
В сетевом тесте полный JSON извлекается из subscription array и запускается
реальным Xray 26.7.28 против LazGate HY2 server 2.0.0+hy.2.14.0. Тестовый сертификат
добавляется в доверенные только в fixture. Локальные DNS/HTTP/UDP targets
позволяют проверить фактический источник трафика, точные домены и suffix,
блокировку, fallback и приоритет IP-правила перед доменным. Проверка с неверным
TLS-именем должна завершиться отказом. Опциональный public-DNS режим использует
настоящие Cloudflare/Google DoH. Ни один из этих тестов не подменяет GUI V2Box.

Итоговый запуск прошёл для обычного HY2 и Salamander, включая public-DNS режим:
Cloudflare через VPN и Google напрямую возвращают ответы; приоритет IP-блокировки
подтверждён также выбранным outbound в журнале Xray. Fixture ждёт готовности
SOCKS-порта, использует системные корневые сертификаты для DoH и удаляет свои
контейнеры и сеть. `make check` и PostgreSQL integration также прошли.

Контрольный запуск с sing-box **1.12.0 в роли HY2-сервера** пропускал TCP, но
не возвращал UDP-ответы этому Xray. После замены только серверной реализации
на используемый LazGate [laz-hysteria 2.0.0+hy.2.14.0](https://github.com/ro-gri/laz-hysteria/releases/tag/app/v2.0.0%2Bhy.2.14.0)
UDP заработал. Поэтому результат относится к серверу LazGate и не является
заявлением о совместимости этой пары Xray со всеми HY2-реализациями.

HTTP-тесты новых JSON-профилей проходят через обычные export/portal/download/QR
пути, включая полную и базовую авторизацию, CSRF, owner/status/token проверки,
no-store, MIME и свежий endpoint по прежнему URL. UI-тесты отличают subscription
URL от скачиваемого JSON и показывают профили только выбранного клиента.

Короткий benchmark на Apple M1 Max / darwin arm64 / SQLite, без HTTP auth и
подготовки данных; по 6 SQL-запросов на профиль:

| V2Box JSON | мкс/операцию | байт/операцию | allocations |
| --- | ---: | ---: | ---: |
| All | 140 | 37 276 | 411 |
| Telegram | 191 | 87 010 | 521 |
| Social AI | 364 | 287 150 | 916 |

## Clash Mi и Karing — 28 ноября 2026

Новые client IDs: `clash-mi`, `karing`; представления `clash-mi-config` и
`karing-config` используют тот же токен существующего подключения для HY2 и AWG.
MASQUE не изменён. Материалы подключения не перевыпускаются. Общие delivery
адаптеры отвечают за import URL, query, headers и расширение; типизированный
`awgClientParameters` используется также родным Amnezia-экспортом.

| Клиент | HY2 | AWG | All / Telegram / Social AI |
| --- | --- | --- | --- |
| Clash Mi | Полный Mihomo YAML, UUID:password, TLS verification, Salamander | Полный YAML, `amnezia-wg-option.version: 3`, явный `peers[].allowed-ips` | Три самостоятельных профиля; порядок правил и fallback сохранены |
| Karing | sing-box JSON, `outbounds[].type: hysteria2`, TLS verification, Salamander | sing-box JSON, AWG 3.1, endpoint peers с сохранённым keepalive=25 | All / Telegram / Social AI через удалённые source rule-set LazGate; DNS контролирует приложение |

Доступны стабильная подписка, копирование URL, QR URL, скачивание тела и ссылки
импорта `clashmi://install-config?url=…&overwrite=false` /
`karing://install-config?url=…`. QR не содержит конфигурацию с закрытыми ключами.
Параметр `overwrite=false` включён и в обычный URL подписки Clash Mi: это
[документированный способ импорта собственного DNS](https://clashmi.app/guide/provider-faq),
а не требование вручную редактировать YAML. На сервере этот delivery hint не
изменяет выдачу. Для локального файла штатный путь — импорт без встроенной
перезаписи (Built-in — No overwrite). Пользовательские изменения настроек
клиента не входят в критерий совместимости. Режим Rule необходим для правил
профиля; произвольные переопределения пользователя не ограничивают каталог.

### Закреплённые версии и границы проверки

- Clash Mi **1.0.33.1905**, исходники приложения
  [`b4cec63703c3ff736af235fcde0d44fa74b2e160`](https://github.com/KaringX/clashmi/tree/b4cec63703c3ff736af235fcde0d44fa74b2e160).
  Из опубликованного macOS universal `.pkg` извлечён arm64 LibVpnCore и прочитана
  Go build info: `github.com/metacubex/mihomo v1.19.34` заменён на
  `github.com/KaringX/mihomo v1.19.4-0.20261118023001-00a3b8f87cdd`;
  теги `with_gvisor,with_low_memory,macos`. AWG dependency
  `github.com/metacubex/amneziawg-go …-0c1c6f40ecd7`.
  Тесты используют именно этот fork/commit, не HEAD MetaCubeX.
- Karing **1.2.26.2920**, исходники приложения
  [`ec75a0e2a996d4f4be31472ce4b95e18cccf4ba2`](https://github.com/KaringX/karing/tree/ec75a0e2a996d4f4be31472ce4b95e18cccf4ba2).
  Из опубликованного macOS `.pkg` вызван `LibboxVersion`: **1.14.4.2920**.
  Build info содержит `with_wireguard`, `with_quic`, `with_karing`, `macos` и
  замену WG на `github.com/shtorm-7/wireguard-go v0.0.8-extended-1.6.2`.
  Публичный код сверялся отдельно с веткой `karing_v1.14.4`, commit
  [`8a1239597bfced91901334373a701e3aaca0ae48`](https://github.com/KaringX/sing-box/tree/8a1239597bfced91901334373a701e3aaca0ae48).
  Build info не содержит VCS revision основного модуля: равенство публичного
  commit и собранного приложения не утверждается.

Импортные схемы сверены с `lib/screens/scheme_handler.dart` каждого приложения.
Karing [релиз 2920](https://github.com/KaringX/karing/releases/tag/v1.2.26.2920)
содержит исправление AWG 3.1 conversion. Однако `auto_conf_utils.dart`, который
вызывается приложением при импорте, отсутствует в опубликованном дереве этого
тега. Сквозное преобразование `.conf` и обновление в UI **не проверены**;
`LibboxCheckConfig` для нормализованного endpoint JSON принят реальным core,
но это не доказательство корректности импортера `.conf`.

Не сертифицирована ни одна мобильная платформа: iOS/Android импорт, обновление,
TUN/DNS и живой трафик приложений ожидают проверки на устройствах. На macOS
проверены извлечённые бинарные метаданные Karing/Clash Mi, parser Karing и импорт/обновление
подписки в Karing; для Clash Mi полный цикл UI не проверен. Представления сообщают статус в `notice`.

### AWG: преобразование и ограничения

| Поле LazGate | Clash Mi / Mihomo | Karing JSON / результат импорта | Семантика |
| --- | --- | --- | --- |
| ClientPrivateKey | `private-key` | `private_key` | Base64 32 bytes; core → hex UAPI, private key проходит стандартный X25519 clamping |
| ServerPublicKey / PresharedKey | `peers[].public-key` / `pre-shared-key` | `peers[].public_key` / `pre_shared_key` | Base64 → hex в core |
| EndpointHost / EndpointPort | `peers[].server` / `port` | `peers[].address` / `port` | Karing также получает общие server/server_port для импорта |
| AssignedIPv4 / tunnel IPv6 | `ip` / `ipv6` | `local_address`, затем endpoint `address` | IPv6 только при OutgoingIPv6; адрес не выделяется заново |
| MTU / PersistentKeepalive | `mtu` / `persistent-keepalive` | `mtu` / `peers[].persistent_keepalive_interval` | Сохраняются 0 и 25; серверные настройки не меняются |
| Jc / Jmin / Jmax | `jc` / `jmin` / `jmax` | `jc` / `jmin` / `jmax` | Count / bytes; нули не удаляются экспортёром |
| S1–S4 | `s1`–`s4` | `s1`–`s4` | Bytes; при HPK минимум 12, существующая валидация |
| H1–H4 | `h1`–`h4`, строки | `h1`–`h4`, строки | uint32 или включительный диапазон; без преобразования в float |
| I1–I5 | `i1`–`i5` | `i1`–`i5` | CPS `<b>`, `<r>`, `<rc>`, `<rd>`, `<t>` без изменений; пустые опущены |
| HeaderProtectionKey | `header-protection-key` | `header_protection_key` | Base64 → hex UAPI |
| ContentPaddingAddition | `content-padding-addition` | `content_padding_addition` | Bytes, число/диапазон; `(off)` отклонён |
| RekeyAfterTime / RekeyTimeout / RejectAfterTime / KeepaliveTimeout | kebab-case | snake_case | Seconds, число/диапазон; пустое оставляет core default; 0 тоже выбирает default |
| MaxHandshakeAttempts | `max-handshake-attempts` | `max_handshake_attempts` | Count, число/диапазон; `(off)` отклонён |
| RandomTrailers / DisableCookies | `random-trailers` / `disable-cookies` | `random_trailers` / `disable_cookies` | Boolean false сохранён |
| ClientRouteAllowedIPs | `peers[].allowed-ips` | `peers[].allowed_ips` | Сохранённые ограничения; не заменяются /0 |
| DNS | `dns.nameserver` с `#vpn` | Настройки Karing | Clash Mi через peer; Karing использует DNS приложения, частный DNS отклоняется |

Оба проверенных AWG device парсят диапазоны числами, без `(off)`. Нельзя
подменять `(off)` нулём: нулевые таймеры восстанавливают встроенные значения.
Каталог читает только padding/timings/DNS/AllowedIPs/OutgoingIPv6/PersistentKeepalive, **без ключей**,
и возвращает `unavailable_reason` с именем неподдерживаемого поля. Native export
остаётся доступен. Никакого ослабления защиты сервера не предлагается.

Mihomo single-peer shorthand устанавливает /0, поэтому используется только
`peers[]` с точными AllowedIPs. Назначения VPN вне этого набора не обслуживаются
peer и не переводятся в DIRECT. All означает VPN в пределах этих ограничений.
IPv6 endpoint сам по себе не включает IPv6 внутри туннеля. Для AWG без исходящего
IPv6 в YAML отключены IPv6 DNS/трафик, адрес IPv6 не выдаётся.

Clash Mi DNS: bootstrap и разрешение endpoint идут напрямую к IP resolver,
пользовательские DNS-запросы идут через `vpn`, в том числе в split-профилях.
Перехват UDP/TCP 53 — служебный шаг TUN перед пользовательскими правилами;
дополнительных скрытых DIRECT-исключений в списке правил нет.
Для AWG используются сохранённые DNS; недоступный через AllowedIPs DNS отклоняет
представление, а не переводится напрямую. Native DNS validation теперь допускает
IPv4 и IPv6 адреса (не имена и не строки с портами). Redir-host mapping и пассивный
HTTP/TLS/QUIC sniffing не переписывают назначение. ECH, внешний DoH и shared IP
не гарантируют обнаружение домена. Правила domain/domain_suffix/IP/CIDR идут
в исходном порядке, затем MATCH с VPN/DIRECT/REJECT; geoip/geosite отсутствуют.
Gecko в новых адаптерах пока не объявлен совместимым: сетевой тест есть только
для отсутствующей обфускации и Salamander. Серверные bandwidth/Brutal не копируются.

### Хранилище и проверки

Начальная схема создаёт независимые профили `clash-mi` и `karing`. Экспорт выбирает client+slug без JOIN или fallback к другому клиенту. Чистая SQLite и PostgreSQL, повторный запуск, переименование, отключение, удаление и независимость профилей покрыты тестами.

Выполнены:

- `make check`: фронтенд build/tests, generation, Go tests, vet; затем целевые
  проверки после дополнений тестового стенда.
- HTTP ownership, CSRF, expiry/revoke, блокировки/удаление, стабильность URL при
  изменении endpoint, выбранный профиль в download, MIME, QR и EN/RU.
- Все шесть сочетаний Clash Mi protocol/profile приняты закреплённым parser;
  пять матриц AWG (IPv6 on/off, zero/nonzero, bool, ranges, CPS, HPK и нулевые S без HPK) прошли
  реальный device IpcSet/IpcGet. Проверены ключи с учётом clamping и default нулей.
- Изолированный Linux Docker TUN: HY2 plain/Salamander TCP/UDP, фактические
  адреса выхода DIRECT/VPN, BLOCK, exact против suffix, TLS negative test.
- Изолированный native AWG 3.1 сервер (`awg-tools v3.1.20260812`): handshake,
  TCP/UDP через Mihomo TUN, реальные выходы DIRECT/VPN/BLOCK, HPK, padding range,
  таймеры, bool и CPS заданы; отдельно проверен DNS внутри AWG. Динамика таймеров
  не выводится из одного handshake. После сужения peer AllowedIPs VPN-трафик
  предсказуемо блокируется; явный DIRECT продолжает работать, скрытого обхода нет.
- Каталог AWG — 2 SQL-запроса без encrypted/material/profile columns; HY2 full
  export — 6 SQL, basic — 5, без нового кеша.
- Короткий benchmark (Apple M1 Max, 100 exports): Clash Mi HY2 ~171 µs, AWG
  ~286 µs. Старый замер базового экспорта Karing не относится к новому YAML-адаптеру. Это локальный замер, не SLA.

Непроверенное: iOS/Android import/update, Clash Mi macOS import/update, Karing YAML → конечный
AWG UAPI, Karing real TCP/UDP, визуальная проверка тем/mobile GUI, внешний IPv6 endpoint и IPv6 трафик, долговременное
срабатывание диапазонов таймеров. У upstream WG Karing `go test ./device`
не компилируется из-за устаревшего `padding_test.go`; это не засчитано за успех.
Внешние конвертеры не используются. Тестовые контейнеры и сети удаляются в finally;
рабочие compose-стенды и пользовательские данные не затрагиваются.

Воспроизводимый pinned parser/UAPI harness:
`python3 deploy/dev/clashmi-karing-check/check.py`; сетевые пробы — добавить
`--network` (нужен Docker и AWG 3.1 образ из `deploy/dev/Dockerfile`,
`LAZ_TEST_AWG_IMAGE` при другом имени образа). Временные исходники/core не являются
зависимостями сервера. `karing_core_probe.m` вызывает `LibboxVersion` и
`LibboxCheckConfig` извлечённого macOS core, не запускает VPN и не устанавливает
приложение. Тестовые fixtures генерируются Go-тестами только при заданном
`LAZ_CLIENT_FIXTURE_DIR`, с искусственными материалами.

### Karing: JSON и удалённые rule-set

Адаптер выдаёт `application/json`, скачивание — `vpn.json`. Представление
`karing-config`, клиент `karing`, профили и существующий URL подписки сохранены.
Оба протокола используют один путь импорта: sing-box JSON с `outbounds` и
`route.rule_set` типа remote/source. HY2 передаётся как `hysteria2`, AWG — как
`wireguard` с полным `amnezia.version: 3`. Karing переносит AWG из outbounds в
endpoints; peer сразу содержит `address`, `port`, точные AllowedIPs и
`persistent_keepalive_interval`. Стандартное значение 25 больше не ограничивает
каталог и экспорт. Значение 0 также сохраняется.

Правила обслуживает LazGate через `/export/{token-hex}/lazgate-{action}-{index}.json`
с `representation=karing-rules`, hex slug, SHA-256 ревизией и индексом группы в
query. Это другое кодирование того же токена подключения, не новая учётная запись
или отдельный токен. Hex необходим: Karing приводит URL rule-set к нижнему
регистру. Читаемый basename используется приложением как подпись группы.
Ссылки формируются с публичным base URL одинаково для подписки, portal API и
скачивания; в скачанном JSON ссылки абсолютные.

Каждая группа объединяет только соседние правила с одинаковым действием.
Правила внутри source rule-set остаются отдельными OR-альтернативами; разные
типы условий не превращаются в AND. Порядок групп сохраняет first-match,
точный домен отличается от suffix, IP превращается в /32 или /128. Fallback
передаётся IPv4/IPv6 catch-all. Для стандартных профилей получается 2 группы
All и по 3 группы Telegram/Social AI. DIRECT и BLOCK — отдельные outbounds;
каждое route rule содержит ровно `rule_set` и `outbound`, как требует импортёр.

Ревизия всех ссылок меняется при любом изменении маршрутов/действий/fallback,
чтобы обновление не наследовало старые действия и порядок Karing. Сервер
отклоняет старую ревизию и не выдаёт новый набор под старым URL. Обновить
изменённый профиль нужно штатной кнопкой обновления подписки. Ответы no-store;
готовые конфигурации и исторические rule-set на сервере не кешируются.
Загрузка правил проверяет активность токена, срок, пользователя, подключения,
сервера и профиля. Она не загружает материалы VPN и не выдаёт ключи.

DNS остаётся настройкой приложения, что явно указано в notice. Karing не
переносит DNS трафика из тела подписки, включая новый релиз 1.2.26.2934.
Частный/loopback/link-local DNS остаётся причиной несовместимости. Для публичного
DNS перенос сохранённого списка не обещается. Документированный `outbound-dns`
разрешает имена самих VPN-серверов и не заменяет DNS пользовательского трафика:
[Provider FAQ](https://karing.app/en/provider-faq),
[обсуждение DNS подписок](https://github.com/KaringX/karing/issues/2084).
Настройки AWG на сервере не изменяются.

Штатная настройка Karing: Keep [VPN provider] Diversion Rules при импорте;
выключить Disable [VPN provider] Diversion Rules и Custom Diversion Group,
включить правила своей подписки; выбрать Rule и своё подключение.
Произвольные пользовательские переопределения не ограничивают каталог.

Проверено на macOS **Karing 1.2.26.2934**: импорт JSON, сформированного новым
адаптером, AWG All → Telegram → Social AI по одному URL, правильные действия
групп, замена старых групп и импорт HY2 Social AI тем же путём. Share после
обновления AWG сохранил keepalive=25, endpoint address/port и ссылки на актуальную
ревизию Social AI. Share — конфигурация для выбранной подписки, а не снимок
работающего VPN; DIRECT-группы видны в UI, но могут отсутствовать в Share.
Автотесты покрывают оба протокола × три профиля, все AWG-параметры, нули/false,
порядок и fallback, hex URL, HTTP правил, отзыв/expiry/блокировки, старую ревизию,
совпадение portal/download и JSON-расширение. `make check` пройден.
Реальный трафик через Karing, загрузка rule-set его работающим VPN-ядром,
конечный AWG UAPI и iOS/Android не проверены. Тестовая подписка отключена.

Синтетические JSON и исходники rule-set можно получить тестом
`TestClashMiKaringConnectionRepresentations` при `LAZ_CLIENT_FIXTURE_DIR`;
`LAZ_CLIENT_FIXTURE_BASE_URL` задаёт адрес локального стенда (по умолчанию
`https://fixture.example`). Эти фикстуры содержат только тестовые материалы.



### Hiddify: базовая подписка AmneziaWG 3.1

Представление `hiddify-awg`, client `hiddify`, выдаёт JSON с `endpoints[].type=awg`.
Подписка `/export/{token}?client=hiddify&representation=hiddify-awg` использует
существующий токен подключения. Импорт — `hiddify://import/<subscription URL>`;
QR содержит этот URL, download — JSON с `application/json` и `no-store`.
HY2 `hiddify-subscription` и его URI не изменены. Дополнительных профилей,
миграций, credentials, runtime-зависимостей или запросов каталога нет.

**Согласованное ограничение:** DNS и маршрутизацией управляет Hiddify. Профили
All / Telegram / Social AI для этого представления не предлагаются; передача
`profile` отвергается. Обычный parser сохраняет endpoints/outbounds, а builder
заменяет DNS и route даже при `--full-config`. В приложении `allowedProfileHeaders`
не пропускает `remote-dns-address`, хотя это имя есть в `allowedOverrideConfigs`:
HTTP-заголовок или комментарий в файле не обеспечивает перенос DNS.
Частный/loopback/link-local DNS отклоняется с конкретной причиной. Сохранённые
AllowedIPs остаются ограничением peer, без расширения до /0 и без подмены
недоступных назначений на DIRECT. Публичный DNS проверяется на достижимость
через AllowedIPs, но его перенос в Hiddify не обещается. Настройки сервера не
ослабляются. Встроенные правила и DNS Hiddify остаются его собственным поведением.

Закреплённые версии и источники:

- [App 5.9.15](https://github.com/hiddify/hiddify-app/tree/v5.9.15), commit
  `365a2f567aa83558eae990219f3185a32842484f`.
- [Core 5.9.15](https://github.com/hiddify/hiddify-core/tree/v5.9.15), commit
  `4e5a9a357003d0a995360586702fd24c53042e3f`; официальный Linux arm64 binary:
  sing-box `1.15.0-alpha.13`, Go `1.27.3`, сборочный тег `with_awg`.
- [Bundled sing-box](https://github.com/hiddify/hiddify-sing-box/tree/a26e58b376987a3305b201ec87fbc8918f620ad3),
  AWG module [a2ae165](https://github.com/hiddify/amneziawg-go/tree/a2ae165a1b3f062ce9dd3dc3353ebd1c591847a5).
- [AWG format](https://hiddify.com/core/features/protocols/amneziawg/) и
  [URL scheme](https://hiddify.com/app/URL-Scheme/).

| LazGate | JSON / parser → устройство закреплённой версии |
| --- | --- |
| PrivateKey | `private_key`, base64; UAPI hex с обычным WG clamping |
| PublicKey, PresharedKey | `peers[].public_key`, **`preshared_key`**, без замены ключей |
| Endpoint, порт | `peers[].address`, `port`; IPv6 без квадратных скобок |
| IPv4 / IPv6 | `address`: /32 и назначенный /128 только при OutgoingIPv6 |
| MTU | `mtu`; `mtu_discovery=false` предотвращает замену сохранённого MTU |
| AllowedIPs | `peers[].allowed_ips`, полный исходный список |
| PersistentKeepalive | `persistent_keepalive_interval`, включая 25 и 0 |
| Jc/Jmin/Jmax, S1–S4 | `awg.jc/jmin/jmax/s1…s4`; нули устройства проверены |
| H1–H4 | Строки, одиночные числа и диапазоны без изменения |
| I1–I5 | Строки CPS: b/r/rc/rd/t, комбинации и пустые значения |
| HeaderProtectionKey | Декодирование base64 32 байт → 64 hex; те же байты |
| ContentPaddingAddition | `content_padding_addition`: число строкой / диапазон; `(off)` отклоняется |
| Пять таймеров | snake_case, число строкой / диапазон; `(off)` отклоняется |
| RandomTrailers / DisableCookies | Явные boolean, в свежем устройстве false = 0, true = 1 |
| DNS | Не импортируется; согласованное ограничение базовой подписки |

Отсутствующие padding/таймеры не добавляются; явный `"0"` не удаляется адаптером.
В закреплённом AWG device нулевой таймер выбирает встроенный timeout, это не
отключение. `(off)` отвергается и каталогом, и экспортом с названием поля.
При сериализации Hiddify нулевые числа/false/пустые CPS могут исчезнуть из JSON,
но на новом устройстве соответствуют тем же нулевым значениям; это проверено
чтением UAPI и внутреннего нулевого таймера, а не только сравнением JSON.

Проверки разделены по уровням:

- **Go/API:** весь набор параметров, hex-ключ, диапазоны, CPS, false/нули, IPv6,
  ограничения, прежний HY2, владелец, неизменность материалов, подписка после
  изменения endpoint/keepalive, expiry/revoke/блокировки, portal strong/lite,
  QR/download/CSRF, MIME, JSON extension.
- **Официальный Linux core 5.9.15:** parse/build дважды для четырёх матриц,
  запуск до реального AWG IPC, затем IpcSet/IpcGet закреплённого AWG-device.
  Отдельно подтверждена потеря маршрутов и DNS в full-config.
- **Сеть Linux/Docker:** реальный LazGate AWG 3.1 server, handshake, TCP и UDP
  через Hiddify, защита заголовков, padding, диапазоны таймеров, CPS и оба true
  флага. Проверены IPv4 и IPv6 endpoint, IPv4 трафик через оба, TCP/UDP IPv6
  внутри AWG при включённом IPv6-режиме Hiddify (`prefer_ipv4`). По умолчанию
  Hiddify отклоняет IPv6 трафик, даже когда endpoint — IPv6; адрес сервера
  сам по себе не включает IPv6 внутри туннеля. Стенд имеет собственные
  containers/network и удаляет их в finally.
- **macOS GUI 5.9.15:** проверены импорт JSON-файла и подписки по URL,
  два обновления по одному URL: IPv4/keepalive=25/HPK/true → IPv6/keepalive=0/
  без HPK/false → исходная конфигурация. В редакторе импортированного профиля
  сверены MTU, адреса, AllowedIPs, ключи, CPS, диапазоны H/padding/таймеров и
  флаги. Старые ненулевые значения после обновления не остались; нули/false
  сериализованы Hiddify через отсутствие полей, как в проверенном parser/device.
  Редактор показывает импортированный профиль, а не снимок работающего VPN.
  VPN macOS не включался; сетевые проверки относятся к Linux core выше.
  Автообновление синтетической подписки отключено, локальные HTTP-серверы
  остановлены. Открытие `hiddify://` из браузера не проверено: средство
  автоматизации заблокировало переход политикой безопасности. Схема основана
  на официальном контракте и покрыта тестами LazGate.
- **iOS/Android:** приложения не запускались. IPv6 в JSON/parser/UAPI и изолированном
  сетевом стенде проверен; публичный IPv6 интернет не проверялся.
  Не считать Linux core проверкой GUI или мобильных платформ.

Воспроизведение (все fixtures содержат искусственные ключи):

```sh
LAZ_HIDDIFY_FIXTURE_DIR=/tmp/laz-hiddify go test ./internal/server/subscriptions -run TestHiddifyAWGParameters
python3 deploy/dev/hiddify-awg-check/check.py /path/to/hiddify-core-linux-arm64 /tmp/laz-hiddify
# В checkout AWG module a2ae165...:
# скопировать deploy/dev/hiddify-awg-check/device_test.go.txt в device/lazgate_test.go
LAZ_HIDDIFY_FIXTURE_DIR=/tmp/laz-hiddify go test ./device -run TestLazGateHiddifyDevice -v
# В LazGate:
LAZ_TEST_HIDDIFY_NETWORK=1 LAZ_TEST_HIDDIFY_CORE=/path/to/hiddify-core-linux-arm64 go test ./internal/server/subscriptions -run TestHiddifyAWGNetwork -v
make check
```

Runtime debug-логи тестового core содержат синтетический IPC, включая ключи.
Проверочный harness предназначен только для сгенерированных fixtures; реальные
подписки и материалы пользователей ему передавать нельзя.

## Apple Network Relay: доменные профили

Начальная схема создаёт независимые доменные варианты `apple-relay` в группах All, Telegram и Social AI. Они не содержат IP-правил и не эквивалентны IP-маршрутизации других клиентов.

- All направляет поддерживаемые соединения через relay, исключая доменные имена
  `localhost`, `local`, `home.arpa`. Эти исключения не заменяют исключения локальных IP-подсетей.
- Telegram содержит 21 доменное правило; остальные соединения идут напрямую.
- Social AI содержит 81 правило для домена с поддоменами и точное правило
  `yt3.googleusercontent.com`; остальные соединения идут напрямую.

Экспорт использует `MatchDomains` для домена и поддоменов, `MatchFQDNs` для точного
имени, `ExcludedDomains` и `ExcludedFQDNs` для прямых соединений. IP/CIDR, BLOCK
и порядок правил, несовместимый с приоритетом исключений Apple, вызывают явную
ошибку. При скачивании правила не отбрасываются. Обращения непосредственно к
IP-адресам не совпадают с доменными правилами Telegram и Social AI.

Каждая пара «подключение + профиль» получает стабильные отдельные идентификаторы
payload и название с именем профиля. Повторная установка обновляет тот же вариант;
разные варианты не заменяют друг друга. Credentials общие для подключения,
подписанный клиентский сертификат не перевыпускается при выборе профиля.

Для переключения установленных профилей инструкция рассчитана на iOS/iPadOS/macOS
26 или новее (`UIToggleEnabled`). Следует включать только один из альтернативных
профилей одновременно. `.mobileconfig` не обновляется как подписка: после изменения
настроек его нужно скачать и установить повторно.

Автотесты проверяют обе авторизации, доменные списки, точность правил, стабильность
идентификаторов, ссылки на сертификаты и передачу выбранного профиля при скачивании.
Работа маршрутизации и переключения на физическом устройстве Apple отдельно не проверена.
Схема Apple: <https://developer.apple.com/documentation/devicemanagement/relay>.

## Группы подключений

При создании подключений на нескольких серверах одним действием сохраняется
группа с собственным UUID, пользователем и названием. Принадлежность подключений
хранится отдельно от credentials. Совпадение названий не объединяет группы.

На `/client/` порядок выбора: группа, протокол, подключение, приложение, профиль.
Если в группе есть оба протокола, доступен Hysteria2+AmneziaWG. Для нескольких
подключений появляется «Все подключения»; приложения фильтруются по совместимости
со всем выбранным набором. Индивидуальные экспорты остаются доступны.

Happ получает несколько HY2 URI с одним профилем маршрутизации. Clash Mi и Karing
получают все выбранные HY2/AWG подключения и общие правила выбранного профиля.
Hiddify получает HY2 outbounds и AWG endpoints; как и при индивидуальном экспорте,
маршрутизация и DNS настраиваются в Hiddify. sing-box поддерживает общий HY2 экспорт.
Списки All, Telegram и Social AI импортируются раздельно, каждый со всеми
подключениями выбранной группы и протокола.

Для общей конфигурации Clash Mi используется DNS 1.1.1.1 через выбранный сервер.
Экспорт отклоняется, если AllowedIPs одного из AWG-серверов запрещает этот адрес.
IPv6 DNS включён, только если все участники поддерживают его. В индивидуальных
экспортах настройки DNS остаются прежними.

Групповые подписки используют отдельный зашифрованный токен и `/export-group/`.
Индивидуальный токен не открывает доступ к группе. Содержимое строится при запросе:
блокированные и удалённые подключения не выдаются, блокировка пользователя
закрывает всю подписку и rule-set ссылки Karing. Обычные ссылки `/export/` сохраняют
прежнюю область доступа. Токены обоих видов скрываются в диагностике.
