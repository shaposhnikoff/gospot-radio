[English](API.md) | **Русский**

# Справочник HTTP API GoSpot

GoSpot — одна программа на Go (`panel/`), которая работает как три
HTTP-слушателя. Каждая страница панели собрана из JSON, который они отдают, и
этот же JSON годится для `curl`, скриптов и мониторинга. Здесь перечислены все
пути, которые обслуживает программа, что каждый отдаёт и как его вызывать.

Всё написано по коду (`panel/*.go`), примеры выполнены на изолированном стенде
(см. [Проверка](#11-как-проверяется-этот-документ)). Тест
(`panel/api_doc_test.go`) падает, если код обслуживает путь, которого нет в
этом документе.

Содержание:

1. [Три слушателя](#1-три-слушателя)
2. [Подключение: сертификат, пароль, обозначения](#2-подключение-сертификат-пароль-обозначения)
3. [Общие правила](#3-общие-правила)
4. [Запись: CSRF-токен](#4-запись-csrf-токен)
5. [Пути панели состояния](#5-пути-панели-состояния-panel_port)
6. [Пути страницы оператора](#6-пути-страницы-оператора-operator_port)
7. [Управление: чтение](#7-управление-чтение-management_port)
8. [Управление: изменения на плате](#8-управление-изменения-на-плате)
9. [Рецепты](#9-рецепты)
10. [Стабильность](#10-стабильность)
11. [Как проверяется этот документ](#11-как-проверяется-этот-документ)
12. [Изменения](#12-изменения)

---

## 1. Три слушателя

| Слушатель | Юнит и флаг | Порт (`gospot.conf`) | Транспорт | Вход | Методы |
| --- | --- | --- | --- | --- | --- |
| Панель состояния | `gospot-panel`, без флага: `PANEL_LISTEN_ADDRESS:PANEL_PORT` | `PANEL_LISTEN_ADDRESS=127.0.0.1`, `PANEL_PORT=8787` (и `METRICS_LISTEN`) | HTTP | нет | GET, HEAD |
| Страница оператора | `gospot-stage`, `-operator-listen :OPERATOR_PORT` | `OPERATOR_PORT=8789` | HTTP | нет | только GET и HEAD; остальное — `405` |
| Управление | `gospot-wizard`, `-admin-listen :MANAGEMENT_PORT` | `MANAGEMENT_PORT=8788` | HTTPS (собственный сертификат платы) | HTTP Basic, пользователь `gospot` | GET, HEAD (страницы), POST (изменения, с CSRF-токеном) |

* **Панель состояния** (`panel/main.go`). Сборщик данных: следит за журналами
  радиослужб, строит документ панели и отдаёт его. Входа у него нет, поэтому
  он слушает только loopback (`PANEL_LISTEN_ADDRESS=127.0.0.1`): два других
  слушателя обращаются к нему по `http://127.0.0.1:PANEL_PORT`. С другой
  машины читайте те же документы через страницу оператора или откройте
  панель: `PANEL_LISTEN_ADDRESS=0.0.0.0` (или `::`, или адрес платы) в
  `gospot.conf` и перезапуск `gospot-panel`. При
  `METRICS_ENABLE=1` он же отдаёт `/metrics` для Prometheus — единственный
  путь, который есть только у этого слушателя.
* **Страница оператора** (`panel/operator.go`). Публичная панель только для
  чтения и `/kiosk`. Она проксирует JSON панели состояния, поэтому через этот
  порт ничего на плате изменить нельзя. Пароля нет.
* **Управление** (`panel/wizard.go` и файлы, куда он передаёт запросы).
  Страницы админки и все API, которые читают закрытые данные или меняют
  плату. Только HTTPS: запрос без TLS или при отсутствующем пароле получает
  `503`.

Порты — значения по умолчанию из `dashboard/gospot.conf`; на плате их можно
поменять там же. Страница оператора узнаёт порт управления из
`/runtime.json`, поэтому `8788` нигде не зашит.

## 2. Подключение: сертификат, пароль, обозначения

В примерах используется `gospot.local` (имя платы из образа по mDNS) или
`<board>` — имя или адрес платы. Подставьте свои.

**Сертификат.** Сертификат управления самоподписанный и создаётся на плате
(при первой загрузке или установке пакета); в альтернативных именах — имя
хоста, `<host>.local` и адреса на тот момент. Скопируйте его с платы и дайте
`curl` проверять по нему:

```sh
ssh gospot@gospot.local cat /etc/gospot/wizard/tls-cert.pem > gospot.pem
openssl x509 -in gospot.pem -noout -fingerprint -sha256 -ext subjectAltName
```

Сравните отпечаток с тем, что плата печатает локально
(`openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout -fingerprint -sha256`,
см. [INSTALL.ru.md](INSTALL.ru.md)). Затем передавайте `--cacert gospot.pem` в
каждый HTTPS-запрос и обращайтесь по имени или адресу из списка SAN
сертификата. Если адрес платы сменился после выпуска сертификата, используйте
имя хоста. Отключать проверку через `-k`/`--insecure` — крайняя мера для
разовой проверки в своей сети; в скрипты это не ставить.

**Пароль.** Логин — `gospot`, пароль — тот, что задан в Configuration >
Remote Access Password (на плате: `/etc/gospot/wizard/admin-password`). Не
пишите его в командной строке и истории оболочки: прочитайте в переменную
окружения или используйте файл netrc.

```sh
read -rs GOSPOT_PASSWORD; export GOSPOT_PASSWORD
curl -fsS --cacert gospot.pem -u "gospot:$GOSPOT_PASSWORD" https://gospot.local:8788/manage/api/system
```

```sh
# ~/.config/gospot/netrc, права 0600:
#   machine gospot.local login gospot password <пароль администратора>
curl -fsS --cacert gospot.pem --netrc-file ~/.config/gospot/netrc https://gospot.local:8788/manage/api/system
```

`-u` с переменной всё же передаёт пароль `curl` аргументом (после запуска curl
скрывает его от `ps`); файл netrc обходится и без этого. Неверный или
отсутствующий пароль — `401` с `WWW-Authenticate: Basic realm="GoSpot"`.

Рецепты ниже используют две функции оболочки:

```sh
export GOSPOT=gospot.local
# gs_op/gs_admin <путь> [параметры curl]
gs_op() { local p=$1; shift; curl -fsS "$@" "http://$GOSPOT:8789$p"; }        # страница оператора
gs_admin() { local p=$1; shift; curl -fsS --cacert gospot.pem -u "gospot:$GOSPOT_PASSWORD" "$@" "https://$GOSPOT:8788$p"; }  # управление
```

## 3. Общие правила

* **JSON**-ответы идут с `Content-Type: application/json`; имена полей точно
  такие, как показано (в старых документах — имена Go вроде `Callsign`, в
  новых — `camelCase`). Новые поля могут появляться; см.
  [Стабильность](#10-стабильность).
* **Ошибки** — короткий текст `text/plain` от `http.Error`, не JSON. Часть на
  русском (исходный язык админки), часть на английском: в скриптах опирайтесь
  на код ответа, а не на текст.
* **Время** — UTC, RFC 3339 (`2026-11-27T23:34:01Z`), кроме полей `clock`
  (местное время в формате классической панели `H:i:s M jS`).
* **Кеширование**: у каждого ответа `Cache-Control: no-store`.
* **Тела запросов** (запись в управлении) — JSON с
  `Content-Type: application/json`, не больше 8 КиБ (загрузка резервной копии —
  ZIP до 256 КиБ). Неизвестные поля в большинстве путей отклоняются с `400`.
* **Ревизии**: редакторы возвращают `revision` (64 шестнадцатеричных символа,
  SHA-256 прочитанного). Запись отправляет её обратно; если файл тем временем
  изменился, запись отклоняется с `409` и ничего не пишется. Перечитайте и
  повторите.
* **Занято**: пути, которые запускают root-помощник или `journalctl`,
  допускают один-два запроса одновременно; остальные получают `503` (или `409`
  для второй записи). Повторите позже.
* **Коды ответа на порту управления**: до любого пути — `503` без TLS или без
  пароля и `401` без верного входа; каждый путь отвечает `405` с заголовком
  `Allow` на метод, который он не принимает.

## 4. Запись: CSRF-токен

> **Внимание.** Каждый `POST` на порту управления меняет плату: переписывает
> конфигурацию, перезапускает радиослужбы, перезагружает, прошивает модем или
> обращается к BrandMeister и TGIF с вашим API-ключом. Прочитайте описание пути
> до вызова, пробуйте на плате, до которой можете дотянуться руками, и держите
> резервную копию (`GET /manage/api/backup/classic`).

Запись защищена двойной CSRF-проверкой (`panel/csrf.go`). `POST` принимается,
только если выполнено всё:

1. запрос пришёл по HTTPS с верным входом;
2. в нём ровно один заголовок `Origin`, равный `https://<заголовок Host>`
   (например, `https://gospot.local:8788`);
3. в нём есть cookie `__Host-gospot-csrf` (64 шестнадцатеричных символа) и
   заголовок `X-GoSpot-CSRF` с тем же значением;
4. `Content-Type` такой, какой ждёт путь (`application/json`, для загрузки
   резервной копии — `application/zip`).

Иначе ответ `403` (токен или Origin) или `415` (тип). Токен выдаёт любой
`GET` управления, в ответе которого есть поле `csrf` (редакторы,
`/manage/api/power`, `/manage/api/links`, `/manage/api/backup/classic?csrf=1`,
...). Первый ставит cookie; следующие возвращают то же значение, пока cookie
отправляется обратно. Храните cookie в файле:

```sh
jar=$(mktemp)
token=$(curl -fsS --cacert gospot.pem -u "gospot:$GOSPOT_PASSWORD" -c "$jar" -b "$jar" \
  "https://$GOSPOT:8788/manage/api/power" | jq -r .csrf)
gs_write() {   # gs_write <путь> <json>: одна запись в управление
  curl -sS --fail-with-body --cacert gospot.pem -u "gospot:$GOSPOT_PASSWORD" -b "$jar" \
    -H "Origin: https://$GOSPOT:8788" -H "X-GoSpot-CSRF: $token" \
    -H 'Content-Type: application/json' --data-binary "$2" "https://$GOSPOT:8788$1"
}
```

Запись, которая ничего не меняет, — для проверки настройки: спросить у
страницы Configuration, какие разделы она покажет, без сохранения.

```sh
rev=$(gs_admin /manage/api/configure | jq -r .revision)
gs_write /manage/api/configure "{\"revision\":\"$rev\",\"form\":{},\"preview\":true}" | jq -r '.sections[].id'
```

```
hardware-info
control-software
mmdvmhost
general
dmr
firewall
adminpass
```

---

## 5. Пути панели состояния (`PANEL_PORT`)

С другой машины используйте те же пути на порту оператора, который их
проксирует (раздел 6).

### `GET /api/dashboard`

Документ панели, который опрашивают все страницы (`panel/dashboard.go`).
Пересобирается не чаще раза в 500 мс, сколько бы клиентов ни опрашивало.
Параметров нет. `200`; `500` — только если не удалось закодировать ответ.

```json
{
  "Hostname": "gospot",
  "Callsign": "M1ABC",
  "Version": "0.7.0",
  "Release": "",
  "Controller": "mmdvmhost",
  "Modes": [{"label": "D-Star", "state": "off"}, {"label": "DMR", "state": "on"}],
  "Networks": [{"label": "D-Star Net", "state": "off"}, {"label": "DMR Net", "state": "on"}],
  "TRX": {"kind": "tx", "mode": "DMR", "label": "TX DMR Slot 2"},
  "TX": "435.000000 MHz",
  "RX": "435.000000 MHz",
  "Firmware": "HS_Hat:v1.6.1",
  "TCXO": "14.7456 MHz",
  "DStar": null,
  "DStarInfo": null,
  "DMR": {"ID": "1234567", "CC": "1", "TS1": false, "TS2": true, "Network": true, "Masters": ["BM 2341 United Ki.."]},
  "YSF": null, "P25": null, "NXDN": null, "M17": null, "POCSAG": null,
  "Heard": [
    {"time": "2026-11-27T23:34:01Z", "clock": "01:34:01 Nov 28th", "mode": "DMR Slot 2",
     "callsign": "M0ABC", "suffix": "", "target": "TG 2350", "source": "Net",
     "duration": null, "loss": null, "ber": null, "rssi": null, "live": true, "note": "",
     "name": "", "targetName": "UK Chat"}
  ],
  "Local": [],
  "HeardReady": true,
  "TimeZone": "EET",
  "Now": "2026-11-27T23:34:05.43Z",
  "Theme": {"Page": "edf0f5", "Content": "ffffff", "Banners": "dd4b39", "BannerText": "ffffff",
            "BannerDrop": "303030", "HeadDrop": "8b0000", "Text": "000000", "Even": "f7f7f7",
            "Odd": "d0d0d0", "BannerH1": "", "BannerExt": "", "Lookup": "RadioID"},
  "Monitor": {"Action": "restart", "Paused": false, "Down": []},
  "Profile": {"Name": "BM DMR 438.800", "AppliedAt": "2026-11-28T00:46:50Z", "Modified": false}
}
```

| Поле | Значение |
| --- | --- |
| `Hostname`, `Callsign` | `/etc/hostname`; `gatewayCallsign` ircDDBGateway, иначе `[General] Callsign` MMDVMHost, заглавными |
| `Version`, `Release` | Версия сборки GoSpot; `Version` из `/etc/gospot-release` (`[GoSpot]` или `[Pi-Star]` в восстановленном классическом файле) |
| `Controller` | `mmdvmhost`, `dstarrepeater` или `none` (нет маркера контроллера). Если не `mmdvmhost`, то `Modes`, `Networks` и объекты режимов — `null`, а `TRX` пустой |
| `Modes`, `Networks` | Ячейки Modes Enabled и Network Status в порядке страницы. `state`: `on` зелёный, `fail` красный (режим включён, но его служба не запущена), `warn` жёлтый (DMR: служба работает, вход на мастер не удался), `off` серый |
| `TRX` | Ячейка Trx. `kind`: `tx`, `rx`, `hang` (время удержания режима после вызова), `listening`, `offline` (MMDVMHost не запущен), `pocsag`; `mode` — режим, `label` — показанный текст |
| `TX`, `RX` | Частоты в виде для показа (`[Info]`, иначе `[Modem]` MMDVMHost) |
| `Firmware`, `TCXO` | Из строки протокола модема в журнале; пусто, пока не встретилась |
| `DStar` | `{RPT1, RPT2, APRS, IRC}`, если D-Star включён, иначе `null` |
| `DStarInfo` | Панели D-Star (`Network`, `Gateway`, `Links`, `CCS`, `CCSShow`, `StarNet`, `Heard`, `Local`) или `null` |
| `DMR` | `{ID, CC, TS1, TS2, Network, Masters}`, если DMR включён; `Masters` — включённые сети DMRGateway (или мастер MMDVMHost) |
| `YSF`, `P25`, `NXDN`, `M17` | `{Code, Link}`: NAC/RAN/CAN и состояние связи (`Not Linked`, `Service Not Started` или рефлектор/группа); `null`, если сеть выключена |
| `POCSAG` | `{TX, Master}` или `null` |
| `Heard` | Gateway Activity: до 20 строк, по одной на позывной + режим + источник, новые сверху |
| `Local` | Local RF Activity: до 20 строк RF |
| `HeardReady` | `false`, пока сборщик ни разу не прочитал журналы |
| `TimeZone`, `Now` | Сокращение часового пояса платы и текущее время (UTC) |
| `Theme` | Цвета CSS Tool (hex без `#`) и сервис поиска позывных |
| `Monitor` | Только если монитор сетей работает (`MONITOR_ENABLE=1`) и его состояние свежее: `Action` (`restart`/`notify`), `Paused` (пауза после изменения), `Down` (режимы, признанные упавшими, те же объекты, что в [`/manage/api/monitor`](#get-manageapimonitor)) |
| `Profile` | Только после применения профиля конфигурации (PROF-01): `Name`, `AppliedAt` (UTC) и `Modified` (`true`, как только файл радиоконфигурации изменился после применения); см. [Профили](#профили-get-post-manageapiprofiles-get-manageapiprofilesexport) |
| `PinnedProfiles` | Только когда есть закреплённые профили: их имена в порядке закрепления (показываются на `/kiosk`) |
| `NoModem` | Только `true`, пока в маркере активного контроллера нет `[Modem] Hardware` (Radio/Modem Type не выбран; админка показывает баннер, issue #31) |
| `Update` | Только после успешной проверки обновлений в apt-репозитории GoSpot (`UPDATE_CHECK_ENABLE=1`, см. [OPERATION.ru.md, раздел 11.1](OPERATION.ru.md#111-уведомление-об-обновлении)): `Packages` (`Name`, `Installed`, `Available`, `Newer`) для `gospot` и `gospot-radio` и `Version` — только когда один из них старее репозитория (эту версию шапки страниц показывают как `Update available`) |

Поля строки (`Heard`, `Local`): `time` — начало вызова (UTC), `clock`, `mode`
(`DMR Slot 2`, `D-Star`, `YSF`, `P25`, `NXDN`, `M17`, `POCSAG`), `callsign`,
`suffix` (D-Star), `target` (`TG 91`, позывной или рефлектор), `source` (`RF`
или `Net`), `duration` секунды, `loss` %, `ber` %, `rssi` дБм (числа или
`null`; `null`, пока идёт вызов), `live` (`true`, пока в эфире), `note`
(`DMR Data`, `POCSAG Data`, `TOut` вместо метрик), `name` (из `DMRIds.dat`) и
`targetName` (из `TGList_*.txt`), `""`, если неизвестно.

### `GET /api/last_heard.php`

Классический публичный API Pi-Star (`panel/legacy_heard.go`) на прежнем пути.
`GET` и `HEAD`. Строки берутся из того же сборщика журналов, что и для
`/api/dashboard` (`RADIO_LOG_SOURCE`: суточные файлы или journald).

Параметр `num_transmissions` (необязательный): сколько строк, по умолчанию и
максимум 20. Неверное, пустое, отрицательное или повторённое значение даёт
`[]`.

| Код | Когда |
| --- | --- |
| `200` | Строки (возможно `[]`) |
| `400` | Строку запроса не удалось разобрать; тело `[]` |
| `503` | Сборщик ещё не построил список; тело `[]`, `Retry-After: 30` |

```json
[
  {"time_utc": "2026-11-27 23:25:03", "mode": "DMR Slot 2", "callsign": "SP1ABC",
   "callsign_suffix": "", "target": "TG 260", "src": "Net", "duration": "4.1",
   "loss": "0%", "bit_error_rate": "0.1%", "rssi": ""}
]
```

Все десять полей — строки, как в Pi-Star: `time_utc` (UTC), `mode`,
`callsign` (без переносного суффикса вроде `/P`), `callsign_suffix` (D-Star),
`target`, `src` (`RF`/`Net`), `duration` секунды, `loss`, `bit_error_rate`,
`rssi` (вида `S9+10dB (-83 dBm)`, только RF); `""`, пока неизвестно.

### `GET /api/status`

Снимок состояния первых этапов GoSpot (`panel/status.go`), собранный из тех
же источников, что и `/api/dashboard`: сборщик журналов радио
(`RADIO_LOG_SOURCE`), таблица процессов и конфигурация MMDVMHost.
Пересобирается не чаще раза в секунду; всегда `200` JSON. Страницы панели его
не используют. См. [Стабильность](#10-стабильность).

```json
{"Node": "gospot",
 "Modem": {"State": "up", "Detail": "Модем ответил на запрос MMDVMHost.",
           "Source": "log: /var/log/gospot/MMDVM-*.log", "At": "2026-11-27T23:25:03Z"},
 "Master": {"State": "down", "Detail": "DMRGateway не запущен.", "Source": "process: DMRGateway",
            "At": "2026-11-27T23:55:13Z"},
 "Radio": {"Callsign": "M1ABC", "ID": "1234567", "RX": "435.000", "TX": "435.000", "Operation": "Simplex",
           "CC": "1", "Slots": "TS2", "Modes": ["DMR"]},
 "Heard": [{"At": "2026-11-27T23:34:01Z", "Source": "Net", "From": "M0ABC", "To": "TG 2350", "Slot": "2",
            "Duration": null, "BER": null, "Loss": null, "RSSI": null, "Mode": "DMR Slot 2", "Suffix": "", "Note": ""}],
 "HeardAvailable": true,
 "UpdatedAt": "2026-11-27T23:35:21Z"}
```

| Поле | Значение |
| --- | --- |
| `Node` | Имя хоста платы |
| `Modem` | `State`: `down`, если MMDVMHost не запущен (`Source: process: MMDVMHost`); иначе то, что MMDVMHost последним записал о модеме с запуска панели: `up` (модем ответил), `down` (ошибка или модем закрыт), `unknown` (открывается или записей ещё нет). `Detail` — фраза по-русски, `At` — когда это записано (или текущее время) |
| `Master` | Вход на мастер DMR той службы, которая к нему подключается; выбирается так же, как для ячейки `DMR Net` в `/api/dashboard`: DMRGateway, если `[DMR Network]` MMDVMHost указывает на локальный шлюз (`Type=Gateway` или, без `Type`, адрес `127.0.0.1`), иначе сам MMDVMHost (`Type=Direct`). `State`: `unknown`, если панель не может прочитать конфигурацию MMDVMHost (`config: <CONF_MMDVMHOST>`); `off`, если DMR или его сеть выключены в конфигурации MMDVMHost (`config: <CONF_MMDVMHOST>`); `down`, если эта служба не запущена (`process: DMRGateway` или `process: MMDVMHost`); `up`, когда её журнал подтверждает вход на мастер; `down`, если вход не удался или истекло время ожидания связи; `unknown`, если записи о входе нет (при запуске читается последняя из журналов за сегодня и вчера или, для journald, с момента загрузки). `Detail` — фраза по-русски с именем службы |
| `Source` | Откуда состояние: `process: <имя>`, `config: <путь>`, `log: <GOSPOT_LOG_DIR>/<префикс>-*.log` (`MMDVM-*.log` или `DMRGateway-*.log`) или `journal: <юнит>` |
| `Radio` | Поля конфигурации MMDVMHost для показа: `Callsign`, `ID`, `RX`, `TX` (МГц), `Operation` (`Simplex`/`Duplex`), `CC`, `Slots`, `Modes` |
| `Heard`, `HeardAvailable` | Необработанные строки последних вызовов (до 100 вызовов за последние 24 часа, новые первыми) и прочитаны ли журналы |
| `UpdatedAt` | Когда собран снимок |

### `GET /` (панель состояния)

Минимальная HTML-страница состояния (`panel/status.html`) из того же снимка,
обновляется сама раз в 15 секунд. Любой другой путь этого слушателя — `404`.

### `GET /metrics` (панель состояния)

Метрики Prometheus (`panel/metrics.go`, MET-01), **по умолчанию выключены**:
только при `METRICS_ENABLE=1` в `gospot.conf`; при `0` пути нет (`404`) и
ничего не собирается. `METRICS_LISTEN=panel` (по умолчанию) отдаёт их здесь,
на `PANEL_PORT`, по адресу панели `PANEL_LISTEN_ADDRESS` (по умолчанию
loopback); `METRICS_LISTEN=<[IP]:порт>` (например, `0.0.0.0:9101` для
Prometheus в локальной сети или `127.0.0.1:9101`) — на отдельном слушателе по
этому адресу, у которого есть только `/metrics`, а порт панели тогда отвечает
`404`. Порт оператора их не отдаёт и не проксирует. Пароля нет;
секретов, адресов и позывных в метках нет. `GET` и `HEAD`,
`Content-Type: text/plain; version=0.0.4`; документ пересобирается не чаще
раза в секунду.

Семейства вкратце (полная таблица, единицы, настройка Prometheus и Grafana —
в [OPERATION.ru.md, раздел 15](OPERATION.ru.md#15-метрики-prometheus-и-grafana)):

| Семейство | Что |
| --- | --- |
| `gospot_info{version,hostname,controller}`, `gospot_heard_ready` | Версия и плата; журналы радио читаются |
| `gospot_update_available{package,installed,available}` | После успешной проверки обновлений: 1, когда в apt-репозитории GoSpot есть более новая версия пакета |
| `gospot_cpu_temperature_celsius`, `gospot_load1/5/15`, `gospot_memory_*_bytes`, `gospot_root_disk_*_bytes`, `gospot_uptime_seconds` | Состояние платы |
| `gospot_mode_enabled{mode}`, `gospot_network_state{mode}` | Modes Enabled; Network Status: 0 выкл, 1 норма, 2 жёлтый, 3 красный |
| `gospot_monitor_active`, `gospot_monitor_down{mode}`, `gospot_monitor_restarts{mode}` | Монитор сетей |
| `gospot_calls_total{mode,source}`, `gospot_call_duration_seconds{mode,source}` (гистограмма), `gospot_call_last_*` | Вызовы с запуска панели и BER, потери, RSSI и время последнего вызова |
| `gospot_unit_active{unit}`, `gospot_unit_restarts_total{unit}` | Радиоюниты и `NRestarts` systemd |

```
gospot_info{version="dev",hostname="gospot",controller="mmdvmhost"} 1
gospot_cpu_temperature_celsius 46
gospot_network_state{mode="DMR"} 3
gospot_monitor_down{mode="DMR"} 1
gospot_calls_total{mode="DMR",source="Net"} 0
```

(Со стенда, обрезано: вызовы считаются, только если закончились после запуска
панели.)

---

## 6. Пути страницы оператора (`OPERATOR_PORT`)

Без входа. Только `GET` и `HEAD`; любой другой метод — `405` с
`Allow: GET, HEAD`. Эти пути сравниваются со всем URI запроса: строка запроса,
которой у пути нет (`/api/dashboard?x=1`), уходит к статическим файлам и даёт
`404`.

### `GET /api/dashboard`, `GET /api/status`, `GET /api/last_heard.php` (оператор)

Прокси к панели состояния на `127.0.0.1:PANEL_PORT` (тайм-аут 3 секунды,
предел 1 МиБ). Ответы те же, что в разделе 5, с проверкой формы: документ
панели и статус должны быть JSON-объектами, список вызовов — JSON-массивом.
`/api/last_heard.php` пропускается только как есть или с
`?num_transmissions=<1-3 цифры>`.

| Код | Когда |
| --- | --- |
| `200` | Ответ панели состояния |
| `502` | Панель состояния недоступна, ответила не `200` или не той формой |
| `503` | Только `/api/last_heard.php`: `503` панели, тело `[]` |

### `GET /api/hoseline/groups`

Разговорные группы плеера BrandMeister Hoseline (`panel/hoseline.go`).

```json
{"groups": [91, 2350, 9990], "catalog": [[91, "Worldwide"], [2350, "UK Chat"]], "listeners": 0, "max": 3}
```

`groups` — избранное (статические и динамические группы BrandMeister этого
хотспота, если его мастер — BrandMeister, плюс `HOSELINE_TALKGROUPS`);
`catalog` — все группы 91–99999999 из `TGList_BM.txt` как `[id, name]`;
`listeners`/`max` — открытые сеансы плеера и `HOSELINE_MAX_LISTENERS`.

### `GET /api/hoseline` (WebSocket)

Ретрансляция одной группы Hoseline только на прослушивание. Переход на
WebSocket с ровно одним параметром `tg` (группа из избранного или каталога).
Запрос должен нести `Origin`, равный собственному источнику слушателя
(`http://<board>:8789`), поэтому работает со страницы панели, а не с чужих
сайтов.

| Код | Когда |
| --- | --- |
| `101` | Переход выполнен |
| `400` | `tg` нет, лишние параметры или неизвестная группа |
| `403` | Неверный или отсутствующий `Origin` |
| `503` | Открыто `HOSELINE_MAX_LISTENERS` сеансов; `Retry-After: 30` |

Кадры в браузер: текстовые JSON-события `{"type":"listening","tg":91}`,
`{"type":"start","source":2345001}` (DMR ID говорящего), `{"type":"end"}`,
`{"type":"error","message":"…"}` и двоичные кадры звука μ-law, 8 кГц.
Внутренний: формат следует плееру.

### `GET /health`

`200` `ok` (текст), если файлы интерфейса читаются; иначе `503`. Для
watchdog и балансировщиков.

### `GET /runtime.json` (оператор)

`{"backend":"gospot-go","wizardPort":8788}` — сообщает странице порт
управления. Внутренний.

### `GET /`, `GET /kiosk` и файлы интерфейса

`/` и `/kiosk` отдают одностраничное приложение (`index.html`); `/kiosk` —
экран для стены. Остальные пути отдают его файлы (`.html .js .css .svg .png
.ico .woff2 .webp`, не больше 16 МиБ, ничего вне каталога интерфейса); всё
прочее — `404`, в том числе `/metrics`: его отдаёт только панель состояния.

### Классические адреса: `/index.php`, `/mmdvmhost/lh.php`, `/kiosk/`, `/admin/{page}`

Старые закладки Pi-Star получают `302`:

| Путь | Location |
| --- | --- |
| `/index.php`, `/mmdvmhost/lh.php`, `/mmdvmhost/localtx.php`, `/mmdvmhost/repeaterinfo.php` | `/` |
| `/kiosk/` | `/kiosk` |
| `/admin/`, `/admin/index.php` | `https://<host>:8788/manage/` |
| `/admin/configure.php` | `https://<host>:8788/manage/#configuration` |
| `/admin/expert/` | `https://<host>:8788/manage/#expert` |
| `/admin/live_modem_log.php` | `https://<host>:8788/manage/#logs` |
| `/admin/config_backup.php` | `https://<host>:8788/manage/#backup` |
| `/admin/sysinfo.php` | `https://<host>:8788/manage/#system` |
| `/admin/update.php` | `https://<host>:8788/manage/#update` (ссылка `Update available` на странице оператора) |
| `/admin/download_modem_log.php` | `https://<host>:8788/manage/api/livelog/download` (журнал контроллера, MMDVMHost или DStarRepeater, за сегодня, как на классической странице) |

`<host>` — имя из запроса, порт — `MANAGEMENT_PORT`.

---

## 7. Управление: чтение (`MANAGEMENT_PORT`)

Все пути требуют HTTPS и входа (раздел 2). Если не сказано иное — только
`GET`.

### `GET /manage/api/system`

Состояние платы (`panel/sysinfo.go`), кешируется на 5 секунд для всех
клиентов.

```json
{"at": "2026-11-27T23:34:59Z", "hostname": "gospot", "model": "Raspberry Pi 2 Model B Rev 1.1",
 "kernel": "6.12.47+rpt-rpi-v7", "uptimeSeconds": 14140, "loadAverage": [0.21, 0.18, 0.12],
 "cpuTempC": 47.2,
 "memory": {"totalBytes": 970506240, "usedBytes": 210694144, "availableBytes": 759812096},
 "swap": {"totalBytes": 536866816, "usedBytes": 0, "availableBytes": 536866816},
 "rootDisk": {"totalBytes": 15383740416, "usedBytes": 3114176512, "availableBytes": 11594887168},
 "services": [{"name": "MMDVMHost", "state": "active"}, {"name": "DMRGateway", "state": "active"}],
 "addresses": ["192.0.2.10"], "platform": "Raspberry Pi 2 Model B",
 "classicServices": [{"name": "MMDVMHost", "state": "running"}]}
```

Значения для примера (Raspberry Pi 2), списки обрезаны.

| Поле | Значение |
| --- | --- |
| `at` | Когда прочитаны значения |
| `hostname`, `model`, `kernel` | Имя хоста ядра, модель из device tree, версия ядра (`""`, если не читается) |
| `uptimeSeconds`, `loadAverage`, `cpuTempC` | `/proc/uptime`, нагрузка за 1/5/15 минут, `thermal_zone0` в °C; `null`, если не читается |
| `memory`, `swap`, `rootDisk` | `totalBytes`, `usedBytes`, `availableBytes`; `null`, если не читается |
| `services` | Состояние systemd для MMDVMHost, DMRGateway, GoSpot Panel, DStarRepeater, ircDDBGateway, TimeServer, GoSpot Watchdog, GoSpot Remote: `active`, `inactive`, `failed`, `activating`, `deactivating`, `reloading`, `not-found`, `masked` или `unknown` |
| `addresses` | Адреса платы, кроме loopback и link-local |
| `platform` | Первая строка `platformDetect.sh` |
| `classicServices` | Классическая строка Service Status: по процессам, `running`/`stopped` |

### `GET /manage/api/monitor`

Монитор сетей (`panel/monitor.go`, MON-01).

```json
{"enabled": true, "action": "restart", "interval": 10, "checkedAt": "2026-11-27T23:35:08Z",
 "modes": [
   {"mode": "D-Star", "state": "off", "down": false, "restarts": 0},
   {"mode": "DMR", "state": "fail", "down": true, "since": "2026-11-27T23:34:18Z", "process": "DMRGateway",
    "restarts": 1, "lastAction": "restarted DMRGateway", "lastAt": "2026-11-27T23:34:48Z"}
 ]}
```

`enabled` (`false` и `modes: []` при `MONITOR_ENABLE=0`), `action`
(`restart` или `notify`), `interval` в секундах, `checkedAt`, `paused` (есть,
пока проверки не засчитываются: `settling until <время>`), и для каждого из
MMDVMHost, D-Star, DMR, M17, NXDN, P25, YSF, POCSAG: `state` (цвет Network
Status: `on`, `warn`, `fail`, `off`), `down` (`MONITOR_FAIL_AFTER` плохих
проверок подряд), `since` (первая плохая проверка этого сбоя), `process`
(шлюз, который перезапускается), `restarts` (за `MONITOR_RESTART_WINDOW`),
`lastAction` и `lastAt`. `MMDVMHost` — сам контроллер (issue #30): `fail`,
пока включён режим MMDVMHost, включён его юнит, не идёт калибровка, а
MMDVMHost не работает; тогда есть `lastError` — последняя строка ошибки
MMDVMHost (из журнала его юнита или сегодняшнего журнала MMDVM, секреты
замаскированы).

### `GET /manage/api/dashboard`

[Документ панели](#get-apidashboard) через порт управления, для страницы
админки. Тот же ответ; `502`, если панель состояния недоступна.

### `GET /manage/api/livelog/sources`

Источники Live Logs из `LOG_SOURCES` (`panel/livelog.go`). Без параметров
запроса (иначе `400`).

```json
{"default": "mmdvmhost", "today": "2026-11-27",
 "sources": [
   {"id": "mmdvmhost", "label": "MMDVMHost", "kind": "file", "available": true, "hasToday": true,
    "days": ["2026-11-27", "2026-11-26"], "running": true},
   {"id": "gospot-panel", "label": "gospot-panel", "kind": "unit", "available": true, "hasToday": true, "running": true},
   {"id": "update", "label": "Update", "kind": "path", "available": false, "hasToday": false, "reason": "no log file"}
 ]}
```

`default` — источник классической страницы (MMDVMHost или DStarRepeater с
этим контроллером); `today` — дата UTC в именах суточных файлов. Для каждого
источника: `id` (то, что передаётся в `source`), `label`, `kind` (`file` —
суточные файлы в `GOSPOT_LOG_DIR`; `unit` — юнит journald; `path` — один
постоянный файл), `available`, `hasToday`, `reason` (`no log files`,
`no log today`, `no log file`), `days` (файловые источники: до 62 дней с
файлом, новые первыми), `running` (состояние службы, если она указана),
`logging` (файловые источники, только когда конфигурация программы
`CONF_<ID>` не даёт ей писать журнал, который читает GoSpot:
`file logging is off ([Log] FileLevel=0)`,
`file logging is off (no [Log] FileLevel)`,
`logs outside the GoSpot log directory ([Log] FilePath)`; путь не
передаётся никогда).

### `GET /manage/api/livelog`

Читает журнал по частям. Каждый параметр не больше одного раза; любой другой
параметр — `400`.

| Параметр | Значение |
| --- | --- |
| `source` | `id` источника. Без него — классическая страница (сегодняшний журнал контроллера с текущего конца) |
| `day` | `YYYY-MM-DD`, только файловые источники; не в будущем, не старше 400 дней |
| `offset` | Позиция в байтах из прошлого ответа (источники `file` и `path`) |
| `cursor` | Курсор журнала из прошлого ответа (источники `unit`) |

Первый вызов без `offset`/`cursor`: выбранный файловый источник отдаёт
последние 64 КиБ с начала строки, источник `unit` — последние 200 записей,
классическая страница — ничего (только позицию конца). Дальше передавайте
полученный `offset` или `cursor`, чтобы получить дописанное (не больше
256 КиБ за вызов; уменьшившийся файл читается снова с 0).

```json
{"offset": 3036, "data": "M: 2026-11-27 23:45:16.000 Logged into the master successfully\n"}
```

```json
{"offset": 0, "data": "2026-11-27 23:34:03.120 gospot-panel[812]: …\n", "cursor": "s=4c1f…"}
```

`data` содержит только целые строки; значения, похожие на секреты
(`Password=`, `token:`, `Authorization: Bearer …`, `scheme://user:password@`),
заменяются на `<hidden>`. Строки journald имеют вид
`дата время ident[pid]: сообщение` (UTC).

| Код | Когда |
| --- | --- |
| `400` | Неизвестный источник, неверные day/offset/cursor, лишние параметры |
| `404` | Нет файла за явно выбранный прошедший `day` |
| `410` | Курсор журнала устарел: начните заново без него |
| `503` | Файл не читается или уже идут два чтения журнала |

### `GET /manage/api/livelog/download`

Тот же источник файлом (вложение `text/plain`, секреты скрыты): весь файл за
день (`GoSpot_<host>_<prefix>-<date>.log`) или последние 10000 записей журнала
юнита (`<unit>-<date>.log`, не больше 8 МиБ). Параметры `source` и `day`;
`offset` и `cursor` — `400`. `404`, если файла нет.

### `GET /manage/api/hoseline/groups`, `GET /manage/api/hoseline`

Плеер Hoseline на странице админки: как
[на порту оператора](#get-apihoselinegroups), с `Origin`
`https://<board>:8788` для WebSocket.

### `GET /runtime.json` (управление)

`{"operatorPort":8789}`, чтобы страницы админки могли ссылаться на страницу
оператора. Отдаётся без входа (в нём только порт).

### `GET /manage/`, `GET /manage`, `GET /manage/index.html`, `GET /manage/assets/{file}`

Одностраничное приложение админки (`/manage` перенаправляется на `/manage/`
с `301`) и его сборка (`.js`, `.css`, `.png`). Любой другой путь под
`/manage/` — `404`.

### `GET /` (управление), `GET POST /manage/api/config`

`GET /` на порту управления перенаправляет (`302`) на `/manage/`; другие
методы — `405`. (Встроенной HTML-формы станции, которая отвечала здесь раньше,
больше нет.)

`/manage/api/config` — страница Station Settings приложения админки
(`panel/wizard.go`, `#settings`). Внутренний. `GET` читает настройки станции
через root-помощник:

```json
{"config": {"callsign": "M1ABC", "radio_id": 1234567, "frequency": 435000000, "uart": "/dev/ttyAMA0",
            "claim": 1234567, "master": "192.0.2.41", "port": 62031},
 "csrf": "<64 шестнадцатеричных символа>"}
```

`POST` принимает JSON (не больше 8 КиБ) с CSRF-cookie, `X-GoSpot-CSRF` и
`Origin`, как любой другой редактор (раздел 4): `{"action": "apply"}` ровно с
`callsign`, `radio_id`, `frequency`, `uart`, `claim`, `master`, `port` и
`password` (пустой `password` оставляет текущий) или один
`{"action": "rollback"}` (вернуть настройки до последнего apply). Отвечает
`204`. Ошибки: `400` неверные или лишние поля, `403` токен или Origin, `413`,
`415` не JSON, `502` сбой помощника, `503` занято.

---

## 8. Управление: изменения на плате

> **Внимание.** Эти пути пишут на плату. Токен — в [разделе 4](#4-запись-csrf-токен);
> все примеры ниже предполагают `gs_admin`, `gs_write`, `$jar` и `$token` оттуда. Пути
> внутренние, если в [Стабильности](#10-стабильность) не сказано иное:
> единственный поддерживаемый клиент — страница админки.

### `GET POST /manage/api/configure`

Страница Configuration (`panel/configure.go`, `panel/configure_page.go`).

`GET` возвращает страницу как данные:

```json
{"csrf": "…", "revision": "89d96d5f…",
 "sections": [{"id": "general", "title": "General Configuration", "apply": true,
   "rows": [{"cells": [
     {"header": true, "label": "Hostname", "tooltip": {"title": "Hostname", "body": "…"}},
     {"align": "left", "controls": [{"kind": "text", "name": "confHostname", "value": "gospot"}]}]}]}]}
```

У раздела есть `id`, `title`, `rows`, `apply` (показывать Apply Changes) и
`form` (отдельная форма вроде `adminPassForm`). У ячейки — `header`,
`colspan`, `align`, `style`, `label`, `tooltip` и `controls`; у элемента —
`kind` (`text`, `password`, `select`, `radio`, `toggle`, `hidden`, `static`,
`button`), `name`, `value`, `text`, `options` (`[{value, label}]`) и `attrs`.
Имена элементов — ключи формы. `attrs.reveal: "1"` отмечает элемент, от
значения которого зависит, какие разделы или строки показаны (переключатели
режимов, DMR Master): страница запрашивает preview при изменении.
`attrs.required: "1"` вместе с `defaultValue` и `hint` отмечает поле, которое
страница подсвечивает, пока оно пустое или равно `defaultValue` (Hotspot
Security мастера BrandMeister, issue #32).

Тело `POST`: `{"revision": "<из GET>", "form": {"<имя элемента>": "<значение>", …}, "preview": false}`.
Учитываются только присланные элементы; переключатели — `ON`/`OFF`. С
`"preview": true` ничего не пишется, а ответ — `{"revision", "sections"}`
такими, какими их покажут изменённые переключатели режимов, выбранный DMR
Master и Controller Mode (Simplex/Duplex: строки RX и TX). С `"plan": true`
тоже ничего не пишется: ответ — то, что запишет Apply той же формы,
`{"revision", "changes", "system", "restart", "enable"}` (`changes` и
`system` — как в ответе Apply ниже, секреты скрыты; `restart` — будут ли
перезапущены радиослужбы; `enable` — какие юниты включатся при загрузке),
либо тот же `422`, что получил бы Apply (сводка мастера быстрой настройки,
WIZ-01). Иначе изменения
проверяются, атомарно записываются, и радиослужбы перезапускаются:

```json
{"ok": true, "changed": ["dmrgateway", "mmdvmhost"], "restarted": ["dmrgateway.service", "mmdvmhost.service"],
 "enabled": ["mmdvmhost.service", "gospot-watchdog.service"],
 "changes": [{"file": "mmdvmhost", "section": "DMR", "key": "ColorCode", "from": "1", "to": "7"},
             {"file": "mmdvmhost", "section": "DMR Network", "key": "Password", "from": "••••", "to": "••••", "masked": true}],
 "system": ["modem_ini"]}
```

`enabled` есть, если Apply включил юниты: Apply, после которого MMDVMHost
может работать (контроллер MMDVMHost, выбран Radio/Modem Type, включён
режим), включает `mmdvmhost.service` и `gospot-watchdog.service`, если они
выключены (issue #30). `changes` перечисляет каждый записанный ключ «было →
стало» (`from`/`to` `null`: ключа не было / он удалён), значения ключей,
похожих на пароль, скрыты (правило предпросмотра профилей), а `system`
называет изменённые системные настройки, никогда не их значения (issue #33;
карточка итога страницы). `{"ok": true, "changed": [], "restarted": [],
"changes": [], "system": []}`, если ничего не отличается. `GET` добавляет
`"pending": ["config"]`, если нетронутая основная форма всё равно что-то
запишет (плата без маркера контроллера, issue #28): тогда страница
предлагает её Apply, хотя ничего не изменено. `409` устаревшая ревизия, `422` неверное значение (в сообщении
сказано, какое; также `Radio/Modem Type: choose your modem first ...` для
Apply, после которого режим остался бы включён без типа модема), `502`
конфигурацию не удалось прочитать.

### Быстрая настройка: `GET /manage/api/setup`, `GET /manage/api/setup/modem`, `GET /manage/api/setup/radioid`

Маршруты мастера быстрой настройки только для чтения (`panel/setup.go`,
WIZ-01, страница админки `#setup`). Они никогда не пишут файлы и не
запускают службы: мастер пишет через `/manage/api/configure` (и
`/manage/api/wifi`, `/manage/api/profiles`).

`GET /manage/api/setup` сообщает, настроена ли плата:

```json
{"configured": false, "reasons": ["callsign", "modem"], "callsign": "M1ABC", "modem": "",
 "controller": "mmdvmhost", "factoryPassword": true, "factoryCallsigns": ["M1ABC", "NOCALL"], "revision": "89d96d5f…",
 "modemPorts": {"zumspotusb": "/dev/ttyACM0", "zumspotgpio": "/dev/ttyAMA0", "…": "…"}}
```

`reasons` (в порядке шагов мастера): `callsign` — позывной узла пуст или
один из `SETUP_FACTORY_CALLSIGNS`; `modem` — в маркере контроллера нет
Radio/Modem Type (или маркера нет). `configured` — `true`, когда причин нет;
пока он `false`, страница админки открывает мастер. `factoryPassword` —
`true`, пока пароль админки заводской `raspberry` (мастер тогда требует
новый); становится `false`, как только эта служба применила новый Remote
Access Password. `controller` — `mmdvmhost`, `dstarrepeater` или `""`;
`modemPorts` — последовательный порт, который задаёт каждый Radio/Modem Type
(мастер показывает его рядом с выбором); `revision` — текущая ревизия конфигурации (для следующего
`POST /manage/api/configure`, например формы пароля мастера после его Apply).

`GET /manage/api/setup/modem` — кнопка мастера «Check modem»: что MMDVMHost
последним сообщил о модеме, по данным панели состояния (как `gospot doctor`):

```json
{"running": true, "state": "up", "detail": "…", "firmware": "MMDVM_HS_Hat:v1.6.1", "tcxo": "14.7456 MHz", "controller": "mmdvmhost"}
```

`running` — `false`, пока MMDVMHost не запущен (тогда `state` — `down` и о
модеме ничего не известно: проверка возможна после первого Apply, который
запускает MMDVMHost). `502`, если панель состояния не отвечает.

`GET /manage/api/setup/radioid?id=<DMR ID>` ищет ID в `DMRIds.dat`
(`GOSPOT_HOSTS_DIR`): `{"id": "2345678", "name": "Alice", "found": true,
"ready": true}`; `ready` — `false`, если файла нет. `400` для ID не из 1–10
цифр.

### `POST /manage/api/configure/factory-reset`

Все конфигурации радио возвращаются к значениям Pi-Star, маркеры контроллера
и переопределение CSS удаляются, Wi-Fi сохраняется, радиослужбы
перезапускаются. Тело `{"confirm": "RESET"}`; что-либо другое — `422`. Ответ
`{"ok": true, "output": ["…"]}`; `502` при сбое помощника.

### `GET POST /manage/api/services`, `GET POST /manage/api/protocols`

Редактор служб DMR и переключатели протоколов (`panel/services.go`).

```json
{"config": {"dmr": 1, "cc": 1, "network": 1, "ts1": 0, "ts2": 1, "gateway": 1, "master": "192.0.2.41",
            "port": 62031, "rules": ["2,91,2,91,1"], "revision": "57a6…"}, "csrf": "…"}
```

```json
{"config": {"modes": {"DMR": {"Enable": "1", "ColorCode": "1", "net.Enable": "1", "net.Slot2": "1"}},
            "revision": "c463…"}, "csrf": "…"}
```

`POST /manage/api/services` принимает объект `config` обратно с изменёнными
значениями (и его `revision`); `POST /manage/api/protocols` принимает
`{"revision": "…", "changes": {"<режим>": {"<ключ>": "<значение>"}}}` с ключами
из GET (`net.` — сетевой раздел режима). `204` при успехе, `409` устаревшая
ревизия, `422` неверное значение, `502` сбой помощника, `503` занято.

### `GET POST /manage/api/power`

`GET` возвращает только токен: `{"offset": 0, "data": "", "csrf": "…"}`.
`POST {"action": "reboot"}` или `{"action": "shutdown"}` → `202`
`{"action": "reboot"}`; `400` неизвестное действие, `502` команда не
выполнена.

```sh
gs_write /manage/api/power '{"action":"reboot"}'      # перезагружает плату
```

### `GET POST /manage/api/update`

`GET [?offset=N]`: журнал обновления с байта `N` (по умолчанию 0):
`{"offset": 1234, "data": "…", "running": false, "csrf": "…"}`.
`POST {"confirm": true}` запускает `gospot-native-update.service` → `202`
`{"started": true}`; `400` без подтверждения, `409` уже идёт, `502`.

### `GET POST /manage/api/wifi`

Страница Wi-Fi (`panel/wifi.go`). `GET`: `{"csrf", "revision", "backend"
(networkmanager|wpa_supplicant), "interface", "country", "countries", "networks":
[{"id", "ssid", "secured"}], "status": {"present", "up", "mac", "ip", "netmask",
"rxPackets", "rxBytes", "txPackets", "txBytes", "ssid", "bssid", "freq", "signal",
"bitrate", "txPower"}}`. PSK не возвращается никогда.

Действия `POST`: `{"action": "save", "revision", "country", "networks": [{"id", "ssid", "psk"}]}`
(до 32 сетей; список заменяет настроенные) → `{"ok": true, "message", "note"}`;
`{"action": "scan"}` → `{"networks": [{"bssid", "freq", "signal", "security", "ssid"}]}`;
`{"action": "up"|"down"|"reset"}` для адаптера. `409` устаревшая ревизия,
`422` отказ, `502` сбой помощника. Сохранение или сброс могут оборвать ваше
собственное подключение по Wi-Fi.

### `GET POST /manage/api/backup/classic`

`GET ?csrf=1` → `{"csrf": "…"}`. `GET` без него скачивает конфигурацию
классическим ZIP Pi-Star (`GoSpot_Config_<host>_<YYYY-Mon-DD>.zip`):

```sh
gs_admin /manage/api/backup/classic -o gospot-backup.zip
```

`POST` с `Content-Type: application/zip` и архивом в теле (не больше 256 КиБ)
восстанавливает его и перезапускает службы: `{"ok": true, "output": ["…"]}`
(`ok: false` с причиной при отказе). `413` слишком большой, `415` не тот тип,
`502`.

### `GET POST /manage/api/calibration`

Сеанс MMDVMCal для страницы Calibration (`panel/calibration.go`).
`GET [?offset=N]`: `{"csrf", "offset", "data", "running"}` (вывод сеанса),
плюс `revision`, `rxFrequency`, `rxOffset` при первом вызове (без `offset`).
`POST`:

* `{"action": "start"}` → `202 {"started": true}`; `409` уже идёт. На время
  сеанса радио останавливается.
* `{"action": "cmd", "cmd": "<клавиша>", "param": ""}` отправляет одну
  клавишу MMDVMCal (`q k b J j n f F`; `z` с `param` `25`, `50` или `100`; `e`
  с частотой из 6–12 цифр) → `{"ok": true}`; `409` сеанс не идёт.
* `{"action": "saveoffset", "param": "<-999999…999999>", "revision": "…"}`
  записывает `RXOffset` (и `TXOffset`, если он есть) в MMDVMHost →
  `{"ok": true, "revision", "rxOffset"}`; `409` устаревшая ревизия, `422`.

### Профили: `GET POST /manage/api/profiles`, `GET /manage/api/profiles/export`

Профили конфигурации (`panel/profiles.go`, PROF-01): именованные наборы
элементов Configuration из списка `PROFILE_CONTROLS`, переключаемые одним
действием. Станционные настройки и пароли в профиль не входят никогда.

`GET /manage/api/profiles` возвращает список:

```json
{"csrf": "…", "limit": 32,
 "controls": ["MMDVMModeDMR", "MMDVMModeFUSION", "confFREQ", "dmrColorCode", "ysfStartupHost", "…"],
 "active": {"id": "3cc428bfe60dfe24", "name": "BM DMR 438.800", "appliedAt": "2026-11-28T00:46:50Z", "modified": false,
            "previous": {"id": "9a0be1c27d5e4f10", "name": "YSF 433.450"}},
 "profiles": [{"id": "9a0be1c27d5e4f10", "name": "YSF 433.450", "description": "",
               "created": "2026-11-28T00:40:02Z", "updated": "2026-11-28T00:40:02Z", "controls": 18, "modes": ["FUSION"],
               "frequency": "433.450000 MHz", "rx": "433.450000", "tx": "433.450000", "pinned": true},
              {"id": "3cc428bfe60dfe24", "name": "BM DMR 438.800", "description": "DMR, CC1",
               "created": "2026-11-28T00:45:10Z", "updated": "2026-11-28T00:45:10Z", "controls": 21, "modes": ["DMR"],
               "frequency": "438.800000 MHz", "rx": "438.800000", "tx": "438.800000", "pinned": false}]}
```

`active` — `null` до первого применения; `modified` — `true`, как только файл
радиоконфигурации изменился после него; `previous` (пока такой профиль
существует) — профиль, активный до него, для «Back to». В списке сначала
закреплённые профили, затем по имени. `controls` в профиле — число
сохранённых значений; `modes` — включаемые им режимы (`DMR`, `FUSION`, …);
`rx` и `tx` — сохранённая частота в МГц (у симплексного профиля равны; у
дуплексного `frequency` начинается с `RX`); `pinned` — признак закрепления.

`POST /manage/api/profiles` принимает `{"action": …}`:

* `{"action": "save", "name": "…", "description": "…"}` сохраняет значения,
  которые страница Configuration показывает сейчас, для перечисленных
  элементов (с `"form": {…}` — формой Configuration в том виде, в каком её
  принимает `POST /manage/api/configure`: значения, которые эта форма
  установила бы, без применения; форма, которую отклонил бы Apply, получает
  тот же `422`; новый профиль мастера быстрой настройки, WIZ-01) → `{"ok": true, "profile": {<сводка как выше>}}`. Имя — 1–40
  печатных символов, уникальное без учёта регистра; описание — до 200; не
  более 32 профилей.
* `{"action": "rename", "id": "…", "name": "…", "description": "…"}` →
  `{"ok": true, "profile": {…}}`.
* `{"action": "delete", "id": "…"}` → `{"ok": true}`; настройки радио не
  меняются.
* `{"action": "preview", "id": "…"}` планирует профиль без записи:

  ```json
  {"revision": "89d96d5f…", "restart": true, "system": [], "skipped": [],
   "controls": [{"control": "confFREQ", "from": "438.800000", "to": "433.450000"},
                {"control": "MMDVMModeFUSION", "from": "OFF", "to": "ON"}],
   "changes": [{"file": "mmdvmhost", "section": "Info", "key": "RXFrequency", "from": "438800000", "to": "433450000"},
               {"file": "mmdvmhost", "section": "System Fusion", "key": "Enable", "from": "0", "to": "1"}]}
  ```

  `changes` — ключи файлов, которые запишет применение (`from` `null` —
  новый ключ, `to` `null` — удаляется); у ключей, похожих на пароли,
  парольные фразы, PSK, секреты, токены или ключи, — `masked: true` и
  значения `••••`. `skipped` — элементы профиля, которых страница не
  показала бы (RX/TX на симплексном модеме, раздел режима, который профиль
  выключает).
* `{"action": "apply", "id": "…", "revision": "<из preview>"}` пишет тот же
  план через помощник Configuration (атомарно, с перезапуском служб и откатом
  при сбое) и отмечает профиль активным →
  `{"ok": true, "profile": "<имя>", "changed": ["mmdvmhost", …], "restarted": ["mmdvmhost.service", …], "changes": […], "system": […]}`
  (`changes`/`system` — как в Apply страницы Configuration, со скрытыми
  значениями; `enabled`, если юниты включены; issue #33);
  `changed` пуст, если профиль уже совпадает. `409` — конфигурация изменилась
  после preview, `422` — с причиной от помощника
  (`operation failed; previous settings restored`).
* `{"action": "import", "profile": {"gospotProfile": 1, "name": "…", "description": "…", "values": {"<элемент>": "<значение>"}}}`
  сохраняет экспортированный профиль как новый → `{"ok": true, "profile": {…}}`.
* `{"action": "pin", "id": "…", "pinned": true|false}` ставит или снимает
  закрепление (хранится в профиле; значения и `updated` не меняются) и заново
  публикует имена закреплённых для панели статуса →
  `{"ok": true, "profile": {…}}`; без `pinned` — `400`.
* `{"action": "duplicate", "id": "…", "name": "…"}` сохраняет копию (те же
  значения и описание, без закрепления) под новым именем →
  `{"ok": true, "profile": {…}}`.
* `{"action": "capture", "id": "…"}` без записи показывает, что сохранит
  `update`: значения, которые сейчас показывает страница Configuration,
  против значений профиля →
  `{"revision": "89d96d5f…", "controls": [{"control": "dmrColorCode", "from": "1", "to": "2"}]}`
  (`from` — профиль, `to` — сейчас; `(not stored)` — значения нет).
* `{"action": "update", "id": "…", "revision": "<из capture>"}` заменяет
  значения профиля текущими (так же, как их берёт `save`); у активного
  профиля запись получает текущую отметку, и `modified` снова `false`. Радио
  не меняется → `{"ok": true, "profile": {…}, "changed": <строк capture>}`;
  `409` — конфигурация изменилась после `capture`.

Коды: `400` — неизвестное действие или поле, `403` — CSRF, `404` —
неизвестный id, `415` — не JSON, `422` — неверные имя, описание или
значение, элемент не из `PROFILE_CONTROLS`, повторное имя или достигнут
предел, `500` — сбой хранилища, `502` — не удалось прочитать конфигурацию.

`GET /manage/api/profiles/export?id=<id>` скачивает один профиль как
`GoSpot_Profile_<имя>.json` — в том формате, который принимает `import`:

```sh
gs_admin '/manage/api/profiles/export?id=3cc428bfe60dfe24' -o profile.json
jq -c '{action: "import", profile: (. + {name: "BM DMR copy"})}' profile.json > import.json
gs_write /manage/api/profiles "$(cat import.json)" | jq -r .profile.name
```

```
BM DMR copy
```

В экспорте — `gospotProfile` (`1`), `name`, `description` и `values`
(имя элемента → значение, без паролей).

### BrandMeister: `GET /manage/api/bm/peer`, `GET /manage/api/bm/profile`, `GET /manage/api/bm/talkgroup`, `POST /manage/api/bm/key`, `POST /manage/api/bm/subscription`

Страница BrandMeister (`panel/brandmeister.go`, BM-01). API BrandMeister —
`BM_API_URL`; профиль читается без ключа, изменения отправляют ключ из
`BM_API_KEY_FILE`, который никогда не возвращается.

`GET /manage/api/bm/peer`:

```json
{"csrf": "…", "revision": "89d9…", "hasKey": false,
 "peer": {"id": 234123401, "simplex": true, "bm": true, "master": "BM 2341 United Kingdom",
          "field": "dmrMasterHost1", "selected": "192.0.2.41,passw0rd,62031,BM_2341_United_Kingdom",
          "masters": [{"value": "192.0.2.41,passw0rd,62031,BM_2341_United_Kingdom",
                       "name": "BM_2341_United_Kingdom", "address": "192.0.2.41"}]}}
```

`peer` — `null` с `error`, если DMR выключен или не задан DMR ID. `id` — ID
пира (хотспота); `simplex` — только слот 0; `bm` — текущий мастер есть среди
мастеров BrandMeister в `DMR_Hosts.txt`; `master` — его имя или адрес;
`field`/`selected`/`masters` — элемент Configuration, который хранит мастер,
его значение и варианты BrandMeister (сохраняется через
`POST /manage/api/configure`).

`GET /manage/api/bm/profile` — подписки пира по данным BrandMeister.

```json
{"id": 234123401, "static": [{"slot": 0, "talkgroup": 91}], "dynamic": [{"slot": 0, "talkgroup": 9990}]}
```

`409`, если DMR выключен или мастер не BrandMeister; `502` с кодом
BrandMeister, если API не ответил.

`GET /manage/api/bm/talkgroup` — `TGList_BM.txt` как `[[91, "World-wide"], …]`.

`POST /manage/api/bm/key {"key": "<ключ BrandMeister API v2>"}` сохраняет
ключ → `204`; `400` не ключ v2, `422` файл не удалось записать.

`POST /manage/api/bm/subscription {"peer": 234123401, "slot": 0, "group": 2341, "action": "add"|"delete"}`
добавляет или удаляет статическую группу → `204`; `400` неверные значения,
`409` сменился пир, мастер не BrandMeister или слот недоступен (симплекс —
слот 0, дуплекс — 1 или 2), `422` ключ не сохранён, `502` BrandMeister
отказал (в сообщении код HTTP; `401`/`403` — дело в ключе).

### Менеджеры связей: `GET POST /manage/api/links`, `POST /manage/api/links/bm`, `GET POST /manage/api/links/tgif`, `GET POST /manage/api/links/dstar`, `GET /manage/api/links/dstar/keeper`

Классические менеджеры связей админки (`panel/links.go`, `panel/tgif.go`,
`panel/dstar_links.go`). Шлюзами управляют через их UDP-порт удалённых
команд; ответы — `{"output": "<ответ шлюза или API>"}`.

`GET /manage/api/links`:

```json
{"csrf": "…",
 "bm": {"master": "BM 2341 United Kingdom", "id": "234123401", "static": ["TG91"], "dynamic": ["TG9990"],
        "manager": false, "simplex": true},
 "tgif": null,
 "managers": [{"mode": "YSF", "selected": "none", "options": [{"value": "none", "label": "None"}]}]}
```

`bm` (только с мастером BrandMeister): группы как `TG<n>(<слот>)` или `TG<n>`
(симплекс), `null`, если их нет; `manager` — сохранён ключ v2; `error` — API
BrandMeister не ответил. `tgif` — `{id, static}` (какая панель TGIF
подходит). `managers` — менеджеры связей YSF, P25, NXDN, M17, у которых
включены сеть и удалённые команды, с `selected`, `room` (M17) и `options`;
`null`, если их нет.

* `POST /manage/api/links {"mode": "YSF", "action": "link"|"unlink", "target": "<значение варианта>", "room": "<M17 A-K>"}`
  → `{"output": "…"}`; `400` неизвестный режим или цель.
* `POST /manage/api/links/bm {"action": "add"|"delete"|"drop-dynamic"|"drop-qso", "tg": "91", "slot": "1"|"2"}`
  → `{"output": "BrandMeister APIv2: OK"}` (или `No Response`); `409` нет
  мастера BrandMeister или ключа, `400`.
* `GET /manage/api/links/tgif` → `{"id", "static": ["…"], "dynamic": ["…"], "staticState": "ok"|"unavailable",
  "dynamicState": "ok"|"unavailable"|"denied", "errors": []}`; `409`, если
  менеджер TGIF неприменим. `POST {"kind": "static"|"dynamic"|"legacy", "action": "ADD"|"DEL"|"LINK"|"UNLINK", "tg", "slot"}`
  → `{"output": "…"}`; `409`, `422` неверная группа или слот.
* `GET /manage/api/links/dstar` → `{"csrf", "available", "remote", "modules", "reflectors", "defaultName",
  "defaultLetter", "keeper"}`; `POST {"action": "LINK"|"UNLINK", "module", "refName", "letter", "custom"}`
  → `{"output": "…"}` от `remotecontrold`; `400`, `409` менеджер или
  удалённое управление не включены, `422` неизвестный модуль или рефлектор,
  `502`.
* `GET /manage/api/links/dstar/keeper` скачивает журнал GoSpot-Keeper; `404`,
  если его нет.

### Expert: Quick Edit `GET POST /manage/api/expert/{file}`

Все разделы одного файла конфигурации радио парами ключ/значение
(`panel/expert.go`). `{file}` — одно из:

| Путь | Файл |
| --- | --- |
| `/manage/api/expert/mmdvmhost` | MMDVMHost |
| `/manage/api/expert/dmrgateway` | DMRGateway |
| `/manage/api/expert/ysfgateway` | YSFGateway |
| `/manage/api/expert/p25gateway` | P25Gateway |
| `/manage/api/expert/nxdngateway` | NXDNGateway |
| `/manage/api/expert/dapnetgateway` | DAPNETGateway |
| `/manage/api/expert/ircddbgateway` | ircDDBGateway (плоский файл) |
| `/manage/api/expert/dstarrepeater` | DStarRepeater (плоский файл) |
| `/manage/api/expert/timeserver` | TimeServer (плоский файл) |
| `/manage/api/expert/starnetserver` | StarNetServer (плоский файл) |

`GET` → `{"csrf", "revision", "file", "sections": [{"name": "General", "keys": [["Callsign", "M1ABC"], …]}]}`
(у плоских файлов — один раздел с именем файла); `404`, если не установлен.
`POST {"revision", "values": {"<раздел>": {"<ключ>": "<значение>"}}}`
записывает изменённые ключи по классическим правилам и перезапускает эту
службу → `{"ok": true, "changed": ["mmdvmhost"], "restarted": ["mmdvmhost.service"], "changes": […], "system": []}`
(`changes` — как в Apply страницы Configuration, значения паролей скрыты;
пустые списки, если ничего не изменилось; issue #33); `409` устаревшая
ревизия, `422`.

### Expert: Full Edit `GET POST /manage/api/expert/full/{file}`

Файл целиком как текст. `{file}`:

| Путь | Файл |
| --- | --- |
| `/manage/api/expert/full/dmrgateway` | DMRGateway |
| `/manage/api/expert/full/gospot-remote` | GoSpot Remote |
| `/manage/api/expert/full/wpaconfig` | `wpa_supplicant.conf` |
| `/manage/api/expert/full/cron` | crontab |
| `/manage/api/expert/full/rssidat` | `RSSI.dat` |

`GET` → `{"csrf", "exists", "revision", "text"}`. `POST {"revision", "text"}`
→ `{"ok": true, "restarted": ["mmdvmhost.service", "dmrgateway.service"]}`
(юниты, перезапущенные после сохранения, issue #33) или для cron
`{"ok": false, "blocked": [...]}`, если строки
отклонены; `409` устаревшая ревизия, `422`.

### Инструменты Expert: `/manage/api/expert/keys`, `/manage/api/expert/css`, `/manage/api/expert/fw`, `/manage/api/expert/ssh`, `/manage/api/expert/jitter`

* `GET /manage/api/expert/keys` → `{"csrf", "targets": [{"id": "bm"|"dapnet"|"tgif", "title",
  "sections": [["key", [["apikey", "…"]]]]}]}`. **В ответе сохранённые
  API-ключи и учётные данные DAPNET открытым текстом.**
  `POST {"target", "values": {"<раздел>": {"<ключ>": "<значение>"}}}` →
  `{"ok": true}`; `422`.
* `GET /manage/api/expert/css` → `{"csrf", "revision", "exists", "sections": [{"name", "keys"}]}`.
  `POST {"revision", "action": "save", "values"}` или
  `{"revision", "action": "reset", "confirm": "RESET"}` → `{"ok": true}`;
  `409`, `422`, `400`.
* `GET /manage/api/expert/fw [?offset=N]` → `{"csrf", "options": [{"value", "label"}], "running", "offset", "data"}`
  (типы модемов и журнал прошивки); `502`, если помощник модема не сработал.
  `POST {"modem": "<значение варианта>"}` **прошивает модем** →
  `202 {"started": true}`; `400` неизвестный тип, `409` уже идёт.
* `GET /manage/api/expert/ssh` → `{"port": 4200}`: порт shellinabox, `0`, если
  не настроен.
* `GET /manage/api/expert/jitter [?offset=N]` → `{"csrf", "running", "offset", "data"}`.
  `POST {"group": ""|"brandmeister"|"dmrplus"|"hblink"}` запускает тест
  джиттера → `202 {"target": "BM"}`; `409` уже идёт, `400`.

---

## 9. Рецепты

Сначала задайте `gs_op`, `gs_admin` (раздел 2). Вывод получен на изолированном стенде
(тестовые позывные, без радио).

**Состояние всех режимов одной строкой.**

```sh
gs_op /api/dashboard | jq -r '[.Modes[]? | "\(.label)=\(.state)"] | join(" ")'
gs_op /api/dashboard | jq -r '[.Networks[]? | select(.state != "off") | "\(.label)=\(.state)"] | join(" ")'
```

```
D-Star=off DMR=on M17=off NXDN=off P25=off YSF=off DMR XMode=off YSF XMode=off FM=off POCSAG=off
DMR Net=fail
```

**Кто сейчас в эфире.**

```sh
gs_op /api/dashboard | jq -r '.TRX.label as $t | [.Heard[] | select(.live)] |
  if length == 0 then $t else .[] | "\($t): \(.callsign) \(.name) -> \(.target) \(.targetName) (\(.source))" end'
```

```
TX DMR Slot 2: M0ABC  -> TG 2350 UK Chat (Net)
```

**Последние 10 позывных.** Классический API, стабильный со времён Pi-Star:

```sh
gs_op '/api/last_heard.php?num_transmissions=10' | jq -r '.[] | [.time_utc, .callsign, .target, .src] | @tsv'
```

```
2026-11-27 23:45:14	M0ABC	TG 2350	Net
2026-11-27 23:36:16	SP1ABC	TG 260	Net
2026-11-27 23:35:16	OE1ABC	TG 232	Net
```

С именами и местным временем, из документа панели:

```sh
gs_op /api/dashboard | jq -r '.Heard[:10][] | [.clock, .callsign, .name, .target, .targetName, .source] | @tsv'
```

**Температура и загрузка CPU** (управление, нужен пароль).

```sh
gs_admin /manage/api/system | jq -r '"CPU \(.cpuTempC // "n/a") °C, load \(.loadAverage // [] | map(tostring) | join(" "))"'
```

```
CPU 39 °C, load 1.46 1.12 0.97
```

**Режимы, которые монитор считает упавшими.**

```sh
gs_admin /manage/api/monitor | jq -r 'if .enabled then (.modes[] | select(.down) |
  "\(.mode) down since \(.since): \(.process) (\(.lastAction // "-"))") else "monitor off" end'
gs_op /api/dashboard | jq -r '.Monitor.Down[]?.mode'      # тот же список, без пароля
```

```
DMR down since 2026-11-27T23:45:30.753290036Z: DMRGateway (reported (MONITOR_ACTION=notify))
DMR
```

**Хвост журнала выбранной службы.** Список id источников, последние 64 КиБ
одного из них, затем слежение:

```sh
gs_admin /manage/api/livelog/sources | jq -r '.sources[] | select(.available) | [.id, .label, .kind] | @tsv'
src=dmrgateway
gs_admin "/manage/api/livelog?source=$src" | jq -j .data
off=$(gs_admin "/manage/api/livelog?source=$src" | jq .offset)
while sleep 2; do
  r=$(gs_admin "/manage/api/livelog?source=$src&offset=$off") && jq -j .data <<<"$r" && off=$(jq .offset <<<"$r")
done
```

```
mmdvmhost	MMDVMHost	file
dmrgateway	DMRGateway	file
gospot-panel	gospot-panel	unit
M: 2026-11-27 23:45:16.000 Logged into the master successfully
M: 2026-11-27 23:45:16.000 DMR, password=<hidden> token: <hidden>
M: 2026-11-27 23:45:49.000 appended line
```

Последняя строка пришла, пока цикл следил за файлом. Для источника `unit`
следите через `&cursor=<.cursor>` вместо `offset`.

**Текущие подписки BrandMeister** с названиями групп:

```sh
names=$(gs_admin /manage/api/bm/talkgroup)
gs_admin /manage/api/bm/profile | jq -r --argjson names "$names" '
  ($names | map({key: (.[0] | tostring), value: .[1]}) | from_entries) as $n |
  (.static[] | "static  TS\(.slot) TG\(.talkgroup) \($n[.talkgroup | tostring] // "")"),
  (.dynamic[] | "dynamic TS\(.slot) TG\(.talkgroup) \($n[.talkgroup | tostring] // "")")'
```

```
static  TS0 TG91 World-wide
dynamic TS0 TG9990 Parrot
```

BrandMeister Manager админки читает то же через `/manage/api/links` (без
помощника конфигурации):

```sh
gs_admin /manage/api/links | jq -r '.bm // empty | "\(.master) (\(.id)): static \(.static // [] | join(" ")); dynamic \(.dynamic // [] | join(" "))"'
```

```
BM 2341 United Kingdom (234123401): static TG91; dynamic TG9990
```

**Что не в порядке, по метрикам** (`METRICS_ENABLE=1`; без пароля, с самой
платы или оттуда, куда её открывают `PANEL_LISTEN_ADDRESS` или
`METRICS_LISTEN`):

```sh
curl -fsS http://$GOSPOT:8787/metrics | grep -E '^gospot_(network_state|monitor_down)\{' | grep -v ' 0$'
```

```
gospot_network_state{mode="DMR"} 3
gospot_monitor_down{mode="DMR"} 1
```

`3` — красная ячейка Network Status, `2` — жёлтая; вторая строка значит, что
монитор считает DMR упавшим. Prometheus и Grafana — в
[OPERATION.ru.md, раздел 15](OPERATION.ru.md#15-метрики-prometheus-и-grafana).

---

## 10. Стабильность

**Публичные** пути — для скриптов и мониторинга. Их пути, методы и смысл
описанных полей меняются только с записью в разделе
[Изменения](#12-изменения); новые поля могут появиться в любой момент, поэтому
незнакомые поля игнорируйте.

| Путь | Слушатель |
| --- | --- |
| `GET /api/dashboard` | панель состояния, страница оператора (и `/manage/api/dashboard`) |
| `GET /api/last_heard.php` | панель состояния, страница оператора |
| `GET /api/hoseline/groups` | страница оператора, управление |
| `GET /health` | страница оператора |
| `GET /manage/api/system` | управление |
| `GET /manage/api/monitor` | управление |
| `GET /manage/api/livelog/sources`, `GET /manage/api/livelog`, `GET /manage/api/livelog/download` | управление |
| `GET /manage/api/bm/profile`, `GET /manage/api/bm/talkgroup` | управление |
| `GET /manage/api/backup/classic` (скачивание) | управление |
| `GET /manage/api/profiles/export` (формат файла `gospotProfile: 1`) | управление |

`GET /metrics` (панель состояния, если включён) тоже публичный: имена
метрик, метки и смысл значений меняются только с записью в разделе
«Изменения»; новые ряды могут появиться.

**Устаревшие**, оставлены для совместимости: `GET /api/status` и `GET /`
панели состояния. Они работают и собраны из тех же источников, что и панель,
но ни одна страница их не использует; в новых скриптах берите
`/api/dashboard` (или `/metrics`).

**Внутренние** — всё остальное, в частности каждый `POST`, ответы `GET`
редакторов (их форма следует странице админки), `/runtime.json`, WebSocket
Hoseline, API страницы Station Settings (`/manage/api/config`), список и действия
профилей (`GET POST /manage/api/profiles`) и файлы интерфейса. Они
работают и описаны, чтобы было видно, что делает админка, но меняются вместе
с ней без предупреждения. Скрипт, который пишет, должен делать то же, что
страница: прочитать, отправить обратно `revision`, проверить код ответа.

## 11. Как проверяется этот документ

* `panel/api_doc_test.go` (входит в `go test ./...` в `panel/`, запускается
  в CI) берёт из `panel/*.go` шаблоны маршрутов, ветки `switch` диспетчера,
  сравнения путей, таблицы перенаправлений и списки файлов Expert и падает,
  если этот документ или [API.md](API.md) не называет какой-то из них в
  блоке кода. Он падает и тогда, когда заголовки путей в двух документах
  различаются или заголовок называет путь, который код больше не обслуживает.
  Добавляя путь, описывайте его здесь и в английской версии в том же
  изменении.
* Примеры выполнены `curl` и `jq` на слушателях панели состояния, страницы
  оператора и управления, запущенных из этого дерева с тестовым
  `gospot.conf`, и на изолированном стенде
  `dashboard/qa/real-write/run.sh --preview --bm` (настоящий Go-сервер,
  root-помощники и локальный API BrandMeister, без радио); `/metrics` — с
  `METRICS_ENABLE=1` на первом из них. Адреса и ID в примерах — тестовые.

## 12. Изменения

* 2026-11-28 — первая версия (API-01), описывает выпуск 0.7.0 со страницей
  BrandMeister (BM-01).
* 2026-11-29 — уведомление об обновлении: в `/api/dashboard` добавлено
  `Update`, в `/metrics` — `gospot_update_available`, порт оператора
  перенаправляет `/admin/update.php` на страницу Update.
* 2026-11-28 — MET-01: `GET /metrics` на панели состояния или
  `METRICS_LISTEN` при `METRICS_ENABLE=1` (по умолчанию выключен, `404`);
  счётчика `/metrics` на порту оператора больше нет (`404`). `/api/status`,
  `/` и `/api/last_heard.php` собираются из общих источников: `Source` вида
  `log: …`, `journal: …` или `process: …`, модем может быть `down`, а
  `/api/status` больше не отвечает `503` до первого снимка.
* 2026-11-28 — PROF-01: профили конфигурации — `GET POST /manage/api/profiles`
  (список, `save`, `rename`, `delete`, `preview`, `apply`, `import`) и
  `GET /manage/api/profiles/export`; в `/api/dashboard` добавлено поле
  `Profile` (`Name`, `AppliedAt`, `Modified`).
* 2026-11-28 — #17: панель состояния слушает `PANEL_LISTEN_ADDRESS`
  (по умолчанию `127.0.0.1`, в том числе после обновления), а не все
  интерфейсы; `METRICS_LISTEN=panel` следует за ним. #18:
  `/admin/download_modem_log.php` перенаправляет на
  `/manage/api/livelog/download`.
* 2026-11-28 — #19: `GET /manage/api/log` и `GET /manage/api/log/download`
  (сводка событий journald для удалённой страницы журнала рабочего места)
  удалены; используйте `/manage/api/livelog`. HTML-формы станции на `/` порта
  управления больше нет (`/` перенаправляет на `/manage/`);
  `POST /manage/api/config` принимает JSON с заголовком `X-GoSpot-CSRF` и
  отвечает `204` вместо формы `POST /` с полем `csrf` и `303`.
* 2026-11-28 — WIZ-01, быстрая настройка: `GET /manage/api/setup`,
  `GET /manage/api/setup/modem`, `GET /manage/api/setup/radioid`;
  `POST /manage/api/configure` принимает `"plan": true` (что запишет Apply,
  без записи); `trxMode` — элемент с предпросмотром (`attrs.reveal`); `save`
  в `POST /manage/api/profiles` принимает необязательный `form`.
* 2026-11-28 — переделка страницы PROF-01: в `POST /manage/api/profiles`
  добавлены `pin`, `duplicate`, `capture` и `update`; список отдаёт `rx`, `tx`
  и `pinned` у каждого профиля (закреплённые первыми) и `active.previous`;
  в `/api/dashboard` добавлено `PinnedProfiles`. Формат экспорта прежний.
