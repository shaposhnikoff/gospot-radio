# GoSpot — руководство оператора

GoSpot — это совместимый с Pi-Star дашборд хотспота, в котором нет PHP:
бэкенд на Go (`panel/`), интерфейс на Svelte (`dashboard/src`),
небольшой набор root-помощников (`panel/helper/gospot-*`) и пакет радиочасти
(`radio/`).

Всё в этом руководстве написано по фактическому коду. Каждый путь, порт,
имя юнита и предел взяты из файла настроек — репозиторной копии
`dashboard/gospot.conf`, которая на плате установлена как
`/etc/gospot/gospot.conf`.

Названия элементов интерфейса приведены по-английски, как они и выглядят на
экране.

---

## 1. Где что находится

| Что | Адрес | Служба |
|---|---|---|
| Панель оператора | `http://<host>:8789/` | `gospot-stage.service` |
| Экран на стену (kiosk) | `http://<host>:8789/kiosk` | `gospot-stage.service` |
| Админка | `https://<host>:8788/manage/` | `gospot-wizard.service` |
| API состояния (только loopback) | `http://127.0.0.1:8787/` | `gospot-panel.service` |
| Командная строка | `gospot` на плате ([раздел 16](#16-командная-строка-gospot)) | — |
| Настройки и секреты на плате | [FILES.ru.md](FILES.ru.md) | — |

Один и тот же бинарник `/usr/lib/gospot/panel` работает во всех трёх ролях;
роль задаёт флаг в юните:

```
gospot-stage    /usr/lib/gospot/panel -operator-listen :8789
gospot-panel    /usr/lib/gospot/panel            (127.0.0.1:8787, из gospot.conf)
gospot-wizard   /usr/lib/gospot/panel -admin-listen :8788 \
                  -tls-cert /etc/gospot/wizard/tls-cert.pem -tls-key %d/tls-key
```

Порты — это `OPERATOR_PORT`, `PANEL_PORT` и `MANAGEMENT_PORT` в
`gospot.conf`. Операторский порт отдаёт страницы и проксирует
`/api/dashboard`, `/api/status` и `/api/last_heard.php` на панель `:8787`;
он принимает **только GET и HEAD**, поэтому через открытый порт изменить
что-либо на узле невозможно.
При `METRICS_ENABLE=1` порт панели отдаёт ещё и метрики Prometheus по
`/metrics` ([раздел 15](#15-метрики-prometheus-и-grafana)); порт оператора —
никогда.

У панели состояния нет входа, поэтому она слушает **только loopback**:
`PANEL_LISTEN_ADDRESS=127.0.0.1` в `gospot.conf`. Панель оператора и админка
читают её там; с других машин используйте панель оператора. Чтобы открыть
её в сеть (например, для Prometheus, который опрашивает `/metrics` на 8787),
задайте `PANEL_LISTEN_ADDRESS=0.0.0.0` (все интерфейсы, `::` — и IPv6) или
один из собственных адресов платы и перезапустите `gospot-panel`; адрес
платы должен оставаться назначенным, иначе панель не запустится. Выпуски до
этой настройки слушали все интерфейсы; обновление дописывает ключ со
значением `127.0.0.1`, так что обновлённая плата слушает только loopback,
пока администратор не задаст другое. Только для метрик подходит
`METRICS_LISTEN=0.0.0.0:9101`: он открывает лишь `/metrics`, а панель
остаётся на loopback (раздел 15.1).

Три службы работают от своих учётных записей (`gospot-stage`,
`gospot-panel`, `gospot-wizard`) и читают INI радиочасти и маркеры
контроллера через группу `gospot-radioconf` (`SupplementaryGroups=` в их
юнитах, `RADIO_CONFIG_GROUP`): у этих файлов права root:`gospot-radioconf`
`640`, они закрыты для любой другой локальной учётной записи, потому что в
них пароли сетей (SEC-01, [FILES.ru.md](FILES.ru.md#радио)). Юниты радио
получают ту же группу.

### Вход в админку

Админка работает по HTTPS с базовой HTTP-авторизацией.

* Имя пользователя: **`gospot`**.
* Пароль: содержимое `/etc/gospot/wizard/admin-password`
  (`root:root`, режим `0600`). При первой установке пакет записывает туда
  случайное значение (`openssl rand -hex 32`).
* Сертификат: `/etc/gospot/wizard/tls-cert.pem` (публичный, режим `0644`) и
  `tls-key.pem` (режим `0600`) — самоподписанный RSA-3072 на 825 дней,
  `CN=<короткое имя узла>`, в SAN — `DNS:<host>`, `DNS:<host>.local` и все
  адреса, которые `hostname -I` выдавал во время установки.

Сертификат самоподписанный, поэтому перед первым вводом пароля сверьте его
отпечаток через SSH:

```sh
ssh <host> 'cat /etc/gospot/wizard/tls-cert.pem' > host.crt
openssl x509 -in host.crt -noout -fingerprint -sha256 -dates -ext subjectAltName
```

### Классические адреса Pi-Star продолжают работать

Старые закладки не ломаются, а перенаправляются. На операторском порту
`/index.php`, `/mmdvmhost/lh.php`, `/mmdvmhost/localtx.php` и
`/mmdvmhost/repeaterinfo.php` ведут на `/`, а `/kiosk/` — на `/kiosk`.
Эти адреса ведут в админку по HTTPS на порт 8788:

| Классический путь | Куда ведёт |
|---|---|
| `/admin/`, `/admin/index.php` | `/manage/` |
| `/admin/configure.php` | `/manage/#configuration` |
| `/admin/expert/` | `/manage/#expert` |
| `/admin/live_modem_log.php` | `/manage/#logs` |
| `/admin/config_backup.php` | `/manage/#backup` |
| `/admin/sysinfo.php` | `/manage/#system` |
| `/admin/download_modem_log.php` | `/manage/api/livelog/download` (журнал контроллера, MMDVMHost или DStarRepeater, за сегодня, как Live Logs → Download) |

---

## 2. Панель оператора

![Панель оператора на живой плате (включены DMR и YSF)](screenshots/dashboard.png)

![Та же страница на телефоне, ширина 390 px](screenshots/dashboard-mobile.png)

Откройте `http://<host>:8789/`. Это классическая раскладка Pi-Star: шапка,
узкое меню слева, широкая колонка содержимого и подвал. Ширина фиксирована —
820 px; на экранах уже 829 px левая колонка скрывается, а широкие таблицы
прокручиваются внутри своего блока.

### 2.1 Шапка и подвал

* Слева вверху, мелким шрифтом: `Hostname: <имя>` — из `/etc/hostname`.
* Справа вверху, мелким шрифтом: `GoSpot: <версия>` — версия сборки
  дашборда. Под ней, только когда в apt-репозитории GoSpot есть более новый
  пакет, — жёлтая ссылка `Update available: <версия>` (см.
  [раздел 11.1](#111-уведомление-об-обновлении)).
* Заголовок: `GoSpot Digital Voice Dashboard for <позывной>`. Позывной — это
  `gatewayCallsign` из ircDDBGateway, если он задан, иначе
  `[General] Callsign` из MMDVMHost.
* Под заголовком, если вы их заполнили в **Expert → CSS Tool**, — второй
  заголовок (`BannerH1`) и строка текста (`BannerExtText`).
* Строка ссылок справа: `Dashboard | Admin | Configuration | Kiosk`.
* Подвал: `GoSpot — Pi-Star compatible.`, упоминания авторов ircDDBGateway
  Dashboard и MMDVMDash и ссылки на issues и релизы GoSpot.

Заголовок вкладки браузера: `GoSpot - Digital Voice Dashboard - <позывной>`.

### 2.2 Три состояния до обычной страницы

* **`Loading…`** — ни одного снимка ещё не получено.
* **`Dashboard data unavailable, retrying…`** — первый опрос не удался.
  Страница продолжает пробовать раз в секунду.
* **`No Mode Defined...`** — нет ни одного маркера контроллера
  (`/etc/dstar-radio.mmdvmhost`, `/etc/dstar-radio.dstarrepeater`). Страница
  пишет `I don't know what mode I am in, you probably just need to configure
  me.` и через 10 секунд переходит на страницу конфигурации.
  После чистой установки этого не бывает: пакет `gospot-radio` создаёт маркер
  MMDVMHost, если нет ни одного (см. 4.1).

С маркером D-StarRepeater раскладка меняется на чисто D-Star: без меню
режимов и сетей, без плеера Hoseline, зато с панелями D-Star.

### 2.3 Modes Enabled

По две ячейки в строке, всегда в этом порядке:

`D-Star`, `DMR`, `M17`, `NXDN`, `P25`, `YSF`, `DMR XMode`, `YSF XMode`,
`FM`, `POCSAG`.

### 2.4 Network Status

`D-Star Net`, `DMR Net`, `M17 Net`, `NXDN Net`, `P25 Net`, `YSF Net`,
`DMR2NXDN`, `DMR2YSF`, `YSF2DMR`, `YSF2NXDN`, `YSF2P25`, `POCSAG Net`.

В обеих таблицах используются одни и те же четыре цвета, и цвет — это и есть
всё сообщение:

| Цвет | Значение |
|---|---|
| Зелёный | Режим включён в `/etc/mmdvmhost` **и** владеющий им демон работает. |
| Красный | Режим включён, но его демон **не** работает. На эту ячейку надо смотреть в первую очередь, когда что-то молчит. |
| Жёлтый | Только `DMR Net`: демон работает, но последняя попытка входа на мастер DMR не удалась. |
| Серый | Режим выключен (а для межрежимных записей — мост просто не запущен). |

За какой демон отвечает сеть: D-Star — `ircddbgatewayd`, свои режимы —
`YSFGateway`, `P25Gateway`, `NXDNGateway`, `M17Gateway`, `DAPNETGateway`,
DMR — `MMDVMHost` или `DMRGateway`, если DMR идёт через шлюз. Всё остальное
принадлежит `MMDVMHost`. `POCSAG Net` считается включённой, только пока
включён и режим POCSAG: MMDVMHost открывает сеть POCSAG только тогда, так что
`[POCSAG Network] Enable=1` при выключенном режиме — серая ячейка.

#### Монитор сетевого статуса

Служба HTTPS-управления (`gospot-wizard`) сама проверяет эти ячейки каждые
`MONITOR_INTERVAL` секунд (по умолчанию 10) ровно по правилам выше. Красная
или жёлтая ячейка, которая держится `MONITOR_FAIL_AFTER` проверок подряд (3,
то есть 30 секунд), считается упавшей:

* на главной, в админке и в `/kiosk` появляется красная строка вида
  `YSF Net down since 12:03, restarted 1×` над Network Status (в `/kiosk` —
  в шапке);
* при `MONITOR_ACTION=restart` (по умолчанию) демон этого режима из списка
  выше перезапускается — не больше `MONITOR_RESTART_LIMIT` раз (3) за
  `MONITOR_RESTART_WINDOW` (час); дальше строка заканчивается на
  `operator needed`, и до конца окна больше ничего не перезапускается. При
  `MONITOR_ACTION=notify` монитор только сообщает;
* каждое изменение пишется в журнал службы управления:
  `journalctl -u gospot-wizard | grep monitor:`.

Красная ячейка, чей демон его юнит systemd отказывается запускать (условие
запуска: конфигурация-заглушка вроде ненастроенного DAPNETGateway, режим
выключен), падением не считается: перезапуск будет отклонён снова. Ячейка
остаётся красной, монитор ничего не перезапускает и один раз пишет причину
из условия, например `POCSAG Net: DAPNETGateway not started by its unit: the
configuration is a placeholder; not restarted`. Исправьте конфигурацию или
выключите сеть.

Монитор следит и за самим MMDVMHost (issue #30): пока включён режим MMDVMHost
и включён `mmdvmhost.service`, незапущенный MMDVMHost тоже считается упавшим
и показывается как `MMDVMHost not running since 12:03, restarted 1×:
<последняя строка ошибки>` — последняя строка, которую его юнит записал в
журнал (assertion, причина условия запуска), или последняя строка `E:`/`F:`
сегодняшнего журнала MMDVM, смотря что новее. Калибровка (модемом владеет
MMDVMCal) и невключённый юнит падением не считаются.

`MONITOR_START_GRACE` секунд (60) после запуска службы, после изменения
файла настроек радио (Configuration, Expert, восстановление) и после
перезапуска ничего не считается, поэтому применение настроек его не
вызывает. `MONITOR_MODES` ограничивает набор режимов (`DMR,YSF`),
`MONITOR_ENABLE=0` выключает монитор. Настройки — в
`/etc/gospot/gospot.conf`; после изменения перезапустите `gospot-wizard`.
Текущее состояние по режимам — `/manage/api/monitor`
([справочник API](API.ru.md#get-manageapimonitor)).

`gospot-watchdog` продолжает работать: раз в пять минут он проверяет, что
радиопроцессы существуют. Монитор быстрее, следует цветам Network Status
(включая неудачный вход на мастер DMR) и держит лимит перезапусков.

### 2.5 Radio Info

| Строка | Что показывает |
|---|---|
| `Trx` | Состояние приёма/передачи, с цветовой индикацией (ниже). |
| `Tx` | `[Info] TXFrequency`, при отсутствии — `[Modem] TXFrequency`, в виде `NNN.NNNNNN MHz`. |
| `Rx` | То же для частоты приёма. |
| `FW` | Баннер прошивки модема, из строки `MMDVM protocol version: …, description: …` в журнале. До появления этой строки ряда нет. |
| `TCXO` | Значение TCXO из того же баннера. Скрыто, когда неизвестно. |

Состояния `Trx`:

| Ячейка | Цвет | Значение |
|---|---|---|
| `TX <режим>` | красный | Прямо сейчас в эфир передаётся **сетевой** вызов, например `TX DMR Slot 2`. |
| `RX <режим>` | зелёно-серый | Прямо сейчас принимается **RF**-вызов. |
| `POCSAG` | зелёно-серый | Пейджинговое сообщение за последние 5 секунд. |
| `Listening <режим>` | оттенок режима (D-Star — голубой, DMR — оранжевый, YSF — жёлтый, P25/M17/FM — розовый, NXDN — фиолетовый) | Время удержания режима после вызова: модем ещё держится на этом режиме. |
| `Listening` | зелёный | MMDVMHost работает и свободен. |
| `OFFLINE` | серый | MMDVMHost не работает. |

Время удержания берётся из `General/ModeHang`, затем из `ModeHang` режима,
затем из `General/RFModeHang` и `General/NetModeHang`; по умолчанию
10 секунд.

### 2.6 Таблицы по режимам

Показываются только для включённых режимов:

* **D-Star Repeater** — `RPT1`, `RPT2`; **D-Star Network** — `APRS`, `IRC`.
* **DMR Repeater** — `DMR ID`, `DMR CC`, а также `TS1`/`TS2` как зелёное
  `enabled` или серое `disabled`; **DMR Master** — по строке на каждый
  настроенный мастер из секций DMRGateway `XLX Network 1`, `XLX Network` и
  `DMR Network 1…6`, либо серое `No DMR Network`.
* **YSF Network** — текущее соединение.
* **P25 Radio / P25 Network** (`NAC`), **NXDN Radio / NXDN Network**
  (`RAN`), **M17 Radio / M17 Network** (`CAN`).
* **POCSAG** — `Tx`; **POCSAG Master**.

У строки соединения три варианта прочтения: `Service Not Started` (процесс
шлюза вообще не запущен), `Not Linked` (работает, но соединение неизвестно)
или само соединение. Соединение читается из журнала самого шлюза
(`/var/log/gospot/<Gateway>-<ГГГГ-ММ-ДД>.log`, дата в UTC, последние
64 КиБ, побеждает самая свежая подходящая строка), то есть отражает то, что
шлюз действительно сделал, а не то, что записано как стартовый хост.

### 2.7 Gateway Activity — список последних станций

Заголовок: **`Gateway Activity`**. Это таблица Pi-Star «Last Heard» под её
исходным названием. Показывается до **20** строк, сеть и RF вместе, свежие
сверху; повторы одного позывного в том же режиме из того же источника
сворачиваются до самой свежей записи.

| Колонка | Что означает ячейка |
|---|---|
| `Time (<зона>)` | Местное время вызова, `ЧЧ:ММ:СС Мес Nth`. |
| `Mode` | Режим передачи. `DMR Slot 2` показывается как `DMR TS2`. |
| `Callsign` | Вызывающий. Позывной — ссылка на RadioID (или QRZ, см. Expert → CSS Tool), рядом ссылка `(GPS)` на aprs.fi; «голый» DMR ID больше 9999 — ссылка на базу RadioID; суффикс D-Star добавляется как `/B`. |
| `Target` | Разговорная группа, рефлектор или `CQCQCQ`. Пробелы неразрывные, поэтому `TG 91` не переносится. |
| `Src` | `RF` на зелёном фоне либо `Net` без цвета. |
| `Dur(s)` | Длительность в секундах с одним знаком. `TOut` — вызов оборвался по таймауту; пусто — длительность неизвестна. |
| `Loss` | Потери пакетов. В RF-строке без измерения показывается `0%`, в сетевой строке остаётся пусто. Зелёный ровно при 1 %, янтарный от 1 % до 3 %, красный выше 3 %, ниже 1 % — без цвета. |
| `BER` | Частота битовых ошибок. Зелёный до 1,9 %, янтарный 2,0–4,9 %, красный от 5 %. `??%` для оборвавшегося вызова, пусто — не измерялось, при 0 % — без цвета. |

Две разновидности строк выглядят иначе намеренно:

* **Текущий вызов** заменяет три ячейки метрик одной красной с текстом
  `TX <n>+ sec` (`TX ∞ sec` после 999 секунд), счёт идёт в реальном времени.
* **Передача данных** (`DMR Data`, `POCSAG Data`) заменяет их одной зелёной
  ячейкой с этой подписью.

**Откуда берутся строки.** Строки, как и состояние `Trx` выше, читаются из
журналов радиочасти ([TROUBLESHOOTING §7](TROUBLESHOOTING.ru.md#7-дашборд-не-показывает-last-heard)).
Разбор следует строкам вызовов того MMDVMHost, который ставит GoSpot, для
всех режимов: RF-вызов YSF начинается с `YSF, received RF header from
<позывной> to DG-ID <n>`, распознаются и поздние входы D-Star и YSF,
голосовые передачи P25 и их конец, заголовки и поздние входы NXDN и вызовы
M17 voice + data. До 0.12.2 RF-вызовы YSF (и эти формы) в список не
попадали, а `Trx` продолжал показывать предыдущий режим (issue #25).

### 2.8 Local RF Activity

Та же таблица, только RF, без POCSAG, до 20 строк. Вместо `Loss`:

| Колонка | Что означает ячейка |
|---|---|
| `RSSI` | S-метр по среднему уровню в дБм: `rel = дБм + 93`, `S = round(rel/6 + 9)` с ограничением 0…9. Вид `S9+10dB (-83)` при `rel > 0`, иначе `S4 (-120)`. |

### 2.9 Плеер BrandMeister Hoseline

![Плеер Hoseline: сначала избранное, затем все группы BrandMeister, есть поиск](screenshots/hoseline.png)

Сразу под Local RF Activity, заголовок **`BrandMeister Hoseline`**. Это
**только прослушивание**: плата подписывается на одну разговорную группу
BrandMeister и отдаёт звук в ваш браузер. Никакого пути на передачу нет.

| Элемент | Что делает |
|---|---|
| `Find TG or name` | Появляется, когда в справочниках есть список BrandMeister. Оставляет группы, в номере или названии которых есть каждое введённое слово (`ukraine kyiv`, `2340`), и выбирает первое совпадение. |
| `Talkgroup` | Список групп: сначала **Favourites** (избранное), затем **All BrandMeister talkgroups** с названиями (`TG 25501 Ukraine Kyiv`). Без списка BrandMeister показывается только избранное, как `TG <n>`. TG 91 выбирается заранее, если она в избранном, иначе первая запись. Смена во время прослушивания перезапускает поток на новой группе. |
| `Play` | Открывает трансляцию. Нужен настоящий щелчок — браузер разрешает звук только по действию пользователя. |
| `Stop` | Закрывает трансляцию и аудиоконтекст. |
| `Status` | `Loading…`, `Talkgroups unavailable`, `Connecting to TG <n>…`, `Listening to TG <n>` (плюс `: <вызывающий>` во время передачи, как ссылка на RadioID/QRZ), ошибка либо `Stopped`. |

**Откуда берётся список групп.** **Избранное** — это два источника,
объединённые, отсортированные и дедуплицированные, остаются только
91…99999999:

1. `HOSELINE_TALKGROUPS` из `gospot.conf` (в поставке `91,2504,2550,9990`).
2. Собственный профиль хотспота в BrandMeister — его статические и
   динамические подписки на включённых таймслотах. Для этого нужны
   включённый DMR, мастер, имя которого начинается с `BM`, и ID пира;
   профиль публичный, поэтому **ключ API не читается и не передаётся**.
   Результат кешируется на 5 минут (на 1 минуту после ошибки).

За ним идут **все группы BrandMeister** из `TGList_BM.txt` в `/usr/local/etc`
с названиями. Этот файл приходит со справочниками (`HostFilesUpdate.sh`),
поэтому список следует за BrandMeister без всяких настроек. Плата принимает
группу из избранного или любую группу этого списка, и ничего больше.

**Сколько слушателей.** `HOSELINE_MAX_LISTENERS` (по умолчанию `3`)
считается **отдельно для каждой службы дашборда**: у страницы оператора на
8789 и у админки на 8788 своя квота, и каждый слушатель — это одно
соединение наверх. Когда места кончились, в ячейке состояния появляется
`Too many listeners: all 3 Hoseline slots are in use. Try again later.`
Обратите внимание: квота у служб разная, поэтому четвёртый слушатель всё
ещё может подключиться с другой страницы.

**Как идёт звук.** Браузер открывает WebSocket к плате
(`/api/hoseline?tg=<n>`); плата проверяет заголовок `Origin` и отказывает
всему, что открыто не с этого дашборда (`Open the player from this
dashboard`). Затем плата запрашивает `HOSELINE_PAGE_URL`
(`https://hose.brandmeister.network/`), достаёт из страницы публичный токен
spotter и открывает `HOSELINE_SPOTTER_URL`
(`wss://hose.brandmeister.network/spotter/`) с `Origin` этой страницы. Звук
приходит как **G.711 µ-law 8 кГц** и передаётся без изменений; браузер
декодирует его по таблице и воспроизводит через AudioWorklet с буфером
джиттера 0,2 с (на операторской странице по обычному HTTP, где AudioWorklet
недоступен, — цепочкой буферов). Никакого AMBE и никакого вокодерного
донгла здесь нет: spotter BrandMeister уже отдаёт транскодированный звук.

Другие сообщения в ячейке состояния: `Hoseline disconnected`,
`Hoseline refused the connection`, `Hoseline page unavailable`,
`Hoseline token reference not found`, `Hoseline token value not found`,
`Hoseline relay unavailable`.

### 2.10 Панели D-Star

С контроллером D-StarRepeater — или с MMDVMHost и включённой сетью D-Star —
в колонке содержимого появляются ещё блоки, читаемые из
`/var/log/gospot/Links.log`, `STARnet.log` и `Headers.log`:

* **D-Star Link Information** — по строке на радиомодуль: `Radio`,
  `Default`, `Auto`, `Timer`, `Link`, `Linked to`, `Mode`, `Direction`,
  `Last Change (<зона>)`. У модуля без соединения стоит `Down`, `None`,
  `--`, `----`, `----`.
* **Active CCS Connections** — только после того, как в `Links.log`
  появилась строка `CCS link`.
* **Active Starnet Groups** и **Active Starnet Group Members** — только
  когда настроен хотя бы один позывной StarNet.
* **Gateway Activity** (до 20 строк) и **Local RF Activity** (до 500 строк,
  только заголовки репитера) из `Headers.log` — при контроллере
  D-StarRepeater.

С MMDVMHost список соединений рефлекторов доступен только в админке; CCS и
StarNet видны и на публичной странице.

### 2.11 Как часто обновляется

Страница опрашивает `/api/dashboard` раз в секунду, последовательно, с
`Cache-Control: no-store`. Сервер пересобирает снимок не чаще, чем раз в
500 мс, сколько бы браузеров ни смотрело, поэтому дополнительные зрители
почти ничего не стоят. Строки Last Heard поступают из одного следящего за
журналом процесса, а не из сканирования на каждый запрос.

Когда опрос не удаётся, страница оставляет на экране последние хорошие
данные и продолжает попытки, **никак не предупреждая об этом**. Если цифры
выглядят застывшими, сверьте время во второй вкладке или откройте `/kiosk` —
там состояние `Connection lost` показывается явно.

---

## 3. Админка

![Админка: оборудование, состояние служб, подключения и менеджер BrandMeister](screenshots/admin.png)

`https://<host>:8788/manage/` — та же классическая страница плюс
административные элементы. Её строка ссылок:

`Dashboard | Admin | Live Logs | Power | Update | Configuration | Kiosk`

В конце меню любой административной страницы есть ссылка `Kiosk`.

### 3.1 Gateway Hardware Information

Блок в начале страницы, только в админке, обновляется раз в 15 секунд. Пока в
маркере контроллера не назван модем (свежая плата), над ним жёлтая строка
`⚠ No modem selected. Choose the Radio/Modem Type in Configuration (General
Configuration) first: ...` со ссылкой на Configuration (issue #31).

| Ячейка | Что показывает |
|---|---|
| `Hostname` | Имя узла, после 16 символов обрезается с `..`. В подсказке — все не-loopback IP-адреса. |
| `Kernel` | Версия ядра. |
| `Platform` | Определённая плата. В подсказке `Uptime: up N weeks, N days, N hours, N minutes`. |
| `CPU Load` | Средняя загрузка за 1 / 5 / 15 минут, по два знака. |
| `CPU Temp` | `<C>°C / <F>°F`. Зелёный ниже 50 °C, янтарный от 50 °C, красный от 69 °C. |

Ниже — строка **Service Status**, по ячейке на службу: зелёная, когда
работает, и тускло-красная, когда нет: `MMDVMHost`, `DStarRepeater`,
`ircDDBGateway`, `TimeServer`, `GoSpot-Watchdog`, `GoSpot-Remote`.
Определение идёт по работающему процессу, поэтому зелёная ячейка означает,
что программа действительно жива.

### 3.2 Страницы админки

| Страница | Адрес |
|---|---|
| Админ-дашборд | `/manage/` |
| Configuration | `/manage/#configuration` |
| Expert | `/manage/#expert` |
| Live Logs | `/manage/#logs` |
| Power | `/manage/#power` |
| Update | `/manage/#update` |
| Backup/Restore | `/manage/#backup` |
| Calibration | `/manage/#calibration` |
| BrandMeister | `/manage/#brandmeister` |
| Profiles | `/manage/#profiles` |
| Wi-Fi | `/manage/#wifi` (и `/manage/#wifi-conf`) |
| Сведения о системе | `/manage/#system` |

Меню самого админ-дашборда короткое (`Live Logs`, `Power`, `Update`,
`Configuration`, `BrandMeister`, `Profiles`). Expert, Backup/Restore, Calibration и
Factory Reset открываются из меню страницы **Configuration**, где стоит
`Dashboard | Admin | Expert | Calibrate | Power | Update | Backup/Restore |
Profiles | Factory Reset | Kiosk`. У страницы Wi-Fi пункта меню нет вообще: на неё
ведёт ссылка `Wireless status and configuration` в разделе *Wireless
Configuration* страницы Configuration, либо адрес `/manage/#wifi`.

---

## 4. Configuration

![Страница Configuration; секреты показаны замаскированными](screenshots/configuration.png)

`/manage/#configuration`. Страница целиком собирается на плате: сервер
отдаёт каждый видимый раздел в виде строк, ячеек и элементов управления, а
браузер рисует их в классической раскладке. Раздел, который классическая
страница скрыла бы, вообще не передаётся — а непереданный раздел **и не
применяется**, поэтому скрытый режим невозможно записать случайно.

**Переключатель режима сразу показывает его раздел.** В MMDVMHost
Configuration включение режима (DMR, D-Star, M17, YSF, P25, NXDN, кросс-режимы,
POCSAG) спрашивает плату, какие разделы страница показывает при текущих
переключателях, — ничего не сохраняется. Новый раздел появляется сразу со
значениями, которые использовала бы плата; уже введённое в других полях
остаётся. Одно **Apply Changes** затем записывает и переключатель, и новый
раздел. Выключение режима скрывает его раздел; собственные настройки режима
остаются в файлах и вернутся при следующем включении. Уход со страницы без
Apply ничего не записывает.

### 4.1 Разделы, в порядке страницы

| Раздел | Когда показывается |
|---|---|
| **Gateway Hardware Information** | всегда (только чтение, без кнопки Apply) |
| **Control Software** | всегда |
| **MMDVMHost Configuration** | существует маркер `/etc/dstar-radio.mmdvmhost` |
| **General Configuration** | всегда |
| **DMR Configuration** | контроллер MMDVMHost, есть `/etc/mmdvmhost`, `[DMR] Enable = 1` |
| **D-Star Configuration** | есть маркер D-StarRepeater **или** в MMDVMHost включён `[D-Star] Enable` |
| **Yaesu System Fusion Configuration** | контроллер MMDVMHost и либо `[System Fusion Network] Enable`, либо включённый `/etc/dmr2ysf` |
| **P25 Configuration** | контроллер MMDVMHost и `[P25 Network] Enable = 1` |
| **NXDN Configuration** | контроллер MMDVMHost и `[NXDN Network] Enable = 1` либо включённый `/etc/dmr2nxdn` |
| **M17 Configuration** | контроллер MMDVMHost и `[M17 Network] Enable = 1` |
| **POCSAG Configuration** | `[POCSAG] Enable = 1` |
| **Mobile GPS Configuration** | есть `/etc/mobilegps` и маркер MMDVMHost |
| **Firewall Configuration** | всегда |
| **Wireless Configuration** | есть интерфейс `wlan0`, `wlan1` или `wlan0_ap` |
| **Remote Access Password** | всегда |

**Первая настройка.** Если на плате нет ни одного маркера, пакет
`gospot-radio` (при установке, обновлении, а значит, и в каждом образе)
создаёт `/etc/dstar-radio.mmdvmhost` — `root:root`, режим 0644, `[Modem]` с
пустым `Hardware=`, — поэтому свежая плата показывает **MMDVMHost
Configuration** и **Radio/Modem Type** со значением `--`; выберите модем и
режимы и примените. Существующий маркер пакет не меняет никогда. На плате,
где маркера всё ещё нет, **Control Software** показывает MMDVMHost по
умолчанию, и *Apply Changes* создаёт маркер, как классическая страница.
Дальше сначала модем: при существующем маркере Apply, после которого включён
режим MMDVMHost, а Radio/Modem Type не выбран, отклоняется (`Radio/Modem Type: choose your modem first
(General Configuration). MMDVMHost cannot start with DMR on and no Radio/Modem
Type; nothing was changed.`) — без `[Modem] UARTPort`, который пишет выбор
типа модема, MMDVMHost аварийно завершается (issue #30). Первый Apply, после
которого включён режим и выбран модем, перезапускает радиоюниты и включает
`mmdvmhost.service` и `gospot-watchdog.service` (раздел 14.1). Пока модем не
выбран, страница об этом говорит (issue #31): жёлтый баннер вверху — `⚠ No
modem selected. Choose your Radio/Modem Type in General Configuration first:
...`, ссылка в нём прокручивает к строке и ставит на неё фокус, — и сама
строка **Radio/Modem Type**, подсвеченная жёлтым, с `⚠ Choose your modem
first` рядом со списком. Оба исчезают, как только вы выбрали модем, ещё до
*Apply Changes*, и не появляются после него; снова выбранный `--` возвращает
их.

Именно выбор контроллера заставляет разделы режимов появляться или
исчезать. Симплекс/дуплекс раздел не добавляет и не убирает, он меняет
строки частот внутри **General Configuration** (одно поле `Radio Frequency`
для симплекса, отдельные RX и TX для дуплекса).

Каждый раздел — таблица из двух колонок с заголовком `Setting` / `Value`, и
у большинства заголовков есть подсказка по наведению.

### 4.2 Gateway Hardware Information

Та же строка только для чтения, что и на админ-дашборде: `Hostname`,
`Kernel`, `Platform` (время работы в подсказке), `CPU Load`, `CPU Temp` с
теми же порогами зелёного/янтарного/красного. Полей ввода и кнопки Apply
нет.

### 4.3 Control Software

* **Controller Software** — `DStarRepeater` или
  `MMDVMHost (DV-Mega Minimum Firmware 3.07 Required)`. Выбор другого
  варианта вызывает предупреждение `After applying your Configuration
  Settings, you will need to powercycle your Pi.` Apply переименовывает
  существующий маркер контроллера в выбранное имя (так что выбор модема
  внутри него сохраняется) и удаляет второй.
* **Controller Mode** — `Simplex Node` или
  `Duplex Repeater (or Half-Duplex on Hotspots)`. Пишет
  `/etc/mmdvmhost [General] Duplex` и `[DMR Network] Slot1`; `Slot2` всегда
  ставится в 1. Переход в дуплекс на узле, где RX равен TX, опускает RX на
  один герц ниже TX, чтобы можно было показать обе строки; обратный переход
  делает RX = TX. На модеме, умеющем дуплекс (дуплексная плата, плата
  репитера), этот выбор определяет `Duplex`: `Simplex Node` пишет `Duplex=0`
  и `Slot1=0`. В классической панели тип модема перебивал выбор, и дуплексная
  плата в симплексе оставалась с `Duplex=1`. На симплексном модеме `Duplex`
  остаётся 0, а `Duplex Repeater` означает полудуплекс с разносом (RX ≠ TX).
  Страница показывает `Duplex Repeater`, если RX ≠ TX или `[General]
  Duplex=1`; классическая панель смотрела только на частоты, поэтому
  дуплексная плата, оставленная с RX = TX и `Duplex=1` (ошибкой,
  исправленной в 0.12.2), показывала `Simplex Node`, и выбор его давал
  «No change». Теперь `Simplex Node` + **Apply** — настоящее изменение: оно
  пишет `Duplex=0` и `Slot1=0`. Строки частот по-прежнему следуют частотам:
  одна строка `Radio Frequency` при RX = TX, иначе строки RX и TX. На
  модеме только для симплекса `Duplex=1` не учитывается (правило модема в
  любом случае пишет `Duplex=0`).

### 4.4 MMDVMHost Configuration

По строке на каждый собственный режим, в порядке `DMR`, `D-Star`, `M17`,
`YSF`, `P25`, `NXDN`. В строке — переключатель режима и поля
`RF Hangtime:` и `Net Hangtime:` (0–999 секунд; если в файле нет
`ModeHang`, показывается `20`). Переключатель пишет и `[<режим>] Enable`, и
`[<режим> Network] Enable`, а включение собственного режима выключает
соответствующий межрежимный мост (DMR → `ysf2dmr` off, YSF → `dmr2ysf` off,
P25 → `ysf2p25` off, NXDN → `ysf2nxdn` off). Времена удержания также
переносятся в шлюзы, которым они нужны (таймауты `dmrgateway`,
`dgidgateway`, `p25gateway`, `nxdngateway`, `m17gateway`).

Ниже режимов — переключатели межрежимных мостов, каждый показывается только
при наличии своего файла конфигурации: `YSF2DMR:`, `YSF2NXDN:`,
`YSF2P25:`, `DMR2YSF:` и `DMR2NXDN:` (оба с пометкой
`Uses 7 prefix on DMRGateway`) и `POCSAG:` (`POCSAG Paging Features`,
нужен `/etc/dapnetgateway`). Включение `DMR2YSF` или `DMR2NXDN`
пересобирает `/etc/dmrgateway [DMR Network 3]` как межрежимную сеть и
выключает конфликтующий собственный режим.

Последней идёт строка **MMDVM Display Type**: три списка в одной ячейке —
дисплей (`None`, `OLED Type 3`, `OLED Type 6`, `Nextion`, `HD44780`,
`TFT Serial`, `LCDproc`), порт (`None`, `modem` и все реально
существующие `/dev/tty*`) и раскладка Nextion (`G4KLX`, `ON7LDS L2`,
`ON7LDS L3`, `ON7LDS L3 HS`).

### 4.5 General Configuration

| Поле | Правила и куда записывается |
|---|---|
| `Hostname:` | До 15 строчных букв, цифр и дефисов, не начинается и не заканчивается дефисом. `.local` добавлять не нужно. Выполняет `hostnamectl set-hostname`, перезаписывает `/etc/hosts` и строку `ssid=` в `/etc/hostapd/hostapd.conf`. |
| `Node Callsign:` | До 7 букв и цифр, приводится к верхнему регистру. Пишется в ircDDBGateway, TimeServer, StarNetServer, MMDVMHost, все шлюзы YSF/P25/NXDN/M17/DGId и межрежимные мосты; из него же строятся описание `<CALL>_GoSpot` и пароль APRS-IS. |
| `CCS7/DMR ID:` | До 9 цифр. Показывается только при включённых DMR, P25 или YSF. Пишется в MMDVMHost `[General] Id` и `[DMR] Id`, ysfgateway, XLX-сеть DMRGateway, мосты и dgidgateway. |
| `NXDN ID:` | 1–65535, только при включённом NXDN. |
| `Radio Frequency:` (или `RX:`/`TX:`) | МГц, до шести знаков после точки, больше 0. Пишется в герцах в `[Info] RXFrequency`/`TXFrequency` MMDVMHost и всех шлюзов; по частоте TX выбирается буква модуля D-Star (1240–1300 МГц → `A`, 420–450 → `B`, 218–226 → `A`, 144–148 → `C`). |
| `Latitude:` / `Longitude:` | От −90 до 90 и от −180 до 180. Пишется в ircDDBGateway и в секцию `[Info]` каждого шлюза. |
| `Town:` / `Country:` | До 30 символов из `A–Z a–z 0–9 пробел . , -`. |
| `URL:` | `Auto` подставляет `https://www.qrz.com/db/<ПОЗЫВНОЙ>`; `Manual` оставляет введённое. |
| `Radio/Modem Type:` | 56 моделей; первая запись `--` означает «не менять». Пишет `[Modem] Hardware` в маркер контроллера и соответствующие порт, протокол, скорость и дуплекс (`Port`, `Protocol=uart`, `UARTPort`). Пока в маркере не назван модем, Apply с включённым режимом MMDVMHost отклоняется. |
| `Node Type:` | `Private` или `Public` — задаёт `SelfOnly` в секциях DMR, D-Star, YSF, P25 и NXDN. |
| `DMR Access List:` | Только при включённом DMR **и** узле `Public`. До 50 символов из цифр и запятых; пусто — список удаляется. |
| `APRS Host Enable:` | Только при установленном `/etc/aprsgateway`. Подсказка предупреждает: включение делает ваше местоположение публичным. |
| `APRS Host:` | Из `/usr/local/etc/APRSHosts.txt`. |
| `System Time Zone:` | Из `timedatectl list-timezones`, применяется через `timedatectl set-timezone`. |

Строки «Dashboard Language» здесь нет: в GoSpot нет PHP-файлов языков,
поэтому поле намеренно убрано.

### 4.6 DMR Configuration

Список мастеров берётся из `/usr/local/etc/DMR_Hosts.txt`.

* **DMR Master** — все хосты, кроме XLX. Выбор `DMRGateway` (локальная
  запись `127.0.0.1:62031`) переводит узел в режим шлюза и открывает строки
  отдельных сетей ниже; всё остальное — прямое подключение.
* При выбранном **DMRGateway**: `BrandMeister Master`,
  `BM Hotspot Security` (пароль), `BrandMeister Network ESSID`,
  `BrandMeister Network Enable`, строка ссылок на страницу вашего
  устройства в BrandMeister, `DMR+ Master`, опции `DMR+ Network`,
  `DMR+ Network ESSID`, `DMR+ Network Enable`, `XLX Master`,
  `XLX Startup TG`, `XLX Startup Module` и `XLX Master Enable`.
* При мастере **BM**: `Hotspot Security` и строка ссылок BrandMeister.
  Оставьте пароль пустым, чтобы использовать пароль из списка хостов.
* При **FreeDMR**: `DMR Options` и строка `FreeDMR Help` со ссылками на
  руководство и калькулятор опций. При DMR+/HB/FD/FreeSTAR — `DMR Options`.
* При **TGIF**: `Hotspot Security`, который пишется в `[TGIF] Password`
  маркера контроллера.
* Не в режиме шлюза: `DMR ESSID`.
* Всегда: `DMR Colour Code` (0–15), `DMR EmbeddedLCOnly`,
  `DMR DumpTAData`.

Hotspot Security — это пароль, которого ждёт ваш мастер DMR. Это не пароль
дашборда и не ключ API BrandMeister.

Строки следуют мастеру, **выбранному в списке**, а не только уже сохранённому
(issue #32): при выборе мастера BrandMeister или TGIF (или `DMRGateway`, или
другого BrandMeister Master в режиме шлюза) страница спрашивает у платы
раздел таким, каким его покажет этот выбор, ещё до записи, поэтому поле
`Hotspot Security` появляется сразу. Введите пароль и нажмите
`Apply Changes` один раз: мастер и пароль записываются вместе, а пароль по
умолчанию из списка хостов (`passw0rd` у BrandMeister) поверх введённого не
пишется. Если снова выбрать прежний мастер, строка исчезает и ничего не
записывается. Для мастера BrandMeister (в режиме шлюза — пока включён
`BrandMeister Network Enable`) поле подсвечено жёлтым с подсказкой
«⚠ Set your BrandMeister Hotspot Security password», пока оно пустое или
совпадает с паролем по умолчанию: BrandMeister не принимает хотспот без
собственного пароля. Пароль нигде не показывается: поле — ввод пароля, а
итог Apply перечисляет его ключи со значением `••••`.

![Hotspot Security подсвечено сразу после выбора мастера BrandMeister](screenshots/configuration-hotspot-security.png)

### 4.7 D-Star Configuration

* `RPT1 Callsign:` — ваш позывной плюс выбранная буква модуля.
* `RPT2 Callsign:` — показывается для справки, берётся из
  `/etc/dstarrepeater`.
* `Remote Password:` — пароль дистанционного управления ircDDBGateway, до
  30 символов. Именно он нужен D-Star Link Manager; пустое поле его никогда
  не стирает.
* `Default Reflector:` — список рефлекторов (`DCS`/`XLX` из
  `DCS_Hosts.txt`, `REF`/`XRF` из `DPlus_Hosts.txt`, `XRF` из
  `DExtra_Hosts.txt`), поле `Text Entry` для всего, чего нет в списке,
  буква модуля и `Startup` / `Manual` для автоматического подключения при
  загрузке.
* `ircDDBGateway Language:` — 13 языков объявлений, применяется и к
  ircDDBGateway, и к TimeServer.
* `Time Announcements:` — включение удаляет `/etc/timeserver.dissable`,
  выключение создаёт его.
* `Callsign Routing:` — маршрутизация по позывному через ircDDB.
* `Use DPlus for XRF:` — создаёт или удаляет `/etc/hostfiles.nodextra`.
  Строка помечена `Note: Update Required if changed`: после изменения
  запустите **Update**, чтобы справочники пересобрались.

### 4.8 Yaesu System Fusion Configuration

* `YSF Startup Host:` — `None`, `YSF00001 - Parrot`,
  `YSF00002 - Link YSF2DMR`, `YSF00003 - Link YSF2NXDN`,
  `YSF00004 - Link YSF2P25`, затем `YSFHosts.txt` и `FCSHosts.txt`.
  Поле поиска перед списком сужает его: введите номер, имя или страну
  (должно совпасть каждое слово, в любом порядке) и нажмите Enter, чтобы
  выбрать первое совпадение. Такое же поле есть у каждого списка на этой
  странице, где 20 и больше записей с названиями (модемы, списки хостов).
* `UPPERCASE Hostfiles:` — для радиостанций Yaesu FT-70D, которые
  показывают только верхний регистр. Тоже с пометкой
  `Note: Update Required if changed`.
* `WiresX Passthrough:`
* При включённом YSF2DMR: `(YSF2DMR)CCS7/DMR ID:`, `DMR Master:`,
  `Hotspot Security:`, `DMR TG:`.
* При включённом YSF2NXDN: `(YSF2NXDN) NXDN ID:`, `NXDN Startup Host:`.
* При включённом YSF2P25: `(YSF2P25) CCS7/DMR ID:`, `P25 Startup Host:`.

### 4.9 P25, NXDN и M17

* **P25** — `P25 Startup Host:` (`None`, `10 - Parrot`, `P25Hosts.txt`,
  `P25HostsLocal.txt`) и `P25 NAC:` (ровно три шестнадцатеричные цифры).
* **NXDN** — `NXDN Startup Host:` и `NXDN RAN:` (1–64).
* **M17** — `M17 Startup Host:`, это два списка в одной строке (рефлектор
  из `M17Hosts.txt` и буква модуля `A`–`Z`), и `M17 CAN:` (0–64).

Особенность, унаследованная от эталона: строки `P25 NAC` и `NXDN RAN`
скрыты, пока сохранённое значение равно `0` или пусто. Поэтому NAC или RAN,
который сейчас нулевой, приходится задавать через
**Expert → Quick Edit**.

### 4.10 POCSAG Configuration

Нужен `/etc/dapnetgateway`; сохранение без него отклоняется с сообщением
`DAPNETGateway is not installed; its settings cannot be saved`.

* `POCSAG Server:` — `dapnet.afu.rwth-aachen.de`,
  `db0dbn.ig-funk-siebengebirge.de`, `dapnet.db0sda.ampr.org (HAMNET)` или
  `node1.dapnet-italia.it`.
* `POCSAG Node Callsign:` — до 12 символов из `A–Z 0–9 / -`.
* `POCSAG Radio Frequency:` — в МГц. Поле подсвечивается **зелёным**, когда
  значение попадает в пригодный для пейджинга участок (144–148, 220–225,
  420–450 или 842–950 МГц, но вне 145,8–146 и 435–438), и **красным** в
  остальных случаях. Цвет считается при сборке страницы, поэтому обновляется
  только после сохранения и перезагрузки страницы.
* `DAPNET AuthKey:` — до 50 символов.
* `POCSAG Whitelist:` / `POCSAG Blacklist:` — номера RIC через запятую;
  пусто — список удаляется.

### 4.11 Mobile GPS Configuration

`MobileGPS Enable:`, `GPS Port:` (реально существующие последовательные
порты) и `GPS Port Speed:` (до 6 цифр). Включение также направляет
MMDVMHost, YSFGateway и NXDNGateway на `127.0.0.1:7834`. Файл
`/etc/mobilegps` правится построчно — существующая строка `Key=`
заменяется, но никогда не добавляется, — поэтому ключ, которого в файле нет,
с этой страницы задать нельзя.

### 4.12 Firewall Configuration

`Dashboard Access`, `ircDDBGateway Remote` и `SSH Access` принимают значения
`Private` или `Public` и включают либо выключают соответствующую строку
проброса порта (80, 10022, 22) в `/usr/local/sbin/gospot-upnp.service`.
`Auto AP` — `On`/`Off`: создаёт или удаляет `/etc/hostap.off`, помечен
`Note: Reboot Required if changed`. `uPNP` — `On`/`Off`: комментирует или
раскомментирует строку `gospot-upnp.service` в `/etc/crontab`.

Строка `Auto AP` появляется только при наличии
`/etc/hostapd/hostapd.conf`.

### 4.13 Wireless Configuration

Ссылка на страницу Wi-Fi, затем SSID точки доступа Auto AP (ваше имя узла) и
`PSK:` / `Confirm PSK:` со своей кнопкой **`Set PSK`**. PSK должен быть
длиной от 8 до 63 печатных ASCII-символов, и оба поля должны совпадать.
Значение записывается в `wpa_passphrase=` в
`/etc/hostapd/hostapd.conf`. Ничего не перезапускается — Auto AP подхватит
новый ключ при следующей загрузке.

### 4.14 Remote Access Password

`Password:` / `Confirm Password:` для пользователя `gospot`, со своей кнопкой
**`Set Password`**. Предупреждение в строке говорит правду:

> This changes the password for this admin page AND the "gospot" SSH account

Правила: поля должны совпадать, не больше 128 символов, без `:` и без
переводов строки; заводской пароль `raspberry` отклоняется. Apply записывает
`/etc/gospot/wizard/admin-password` (режим `0600`), выполняет `chpasswd` для
учётной записи `gospot` и планирует перезапуск `gospot-wizard.service` через
две секунды, чтобы ответ успел дойти до браузера. Браузер спросит новый
пароль при следующем запросе; радиослужбы не затрагиваются.

### 4.15 Как работает Apply

1. **Кнопка.** Во всех разделах, кроме трёх указанных выше, внизу таблицы
   стоит `Apply Changes`. Это одна и та же кнопка: каждая отправляет **всю
   основную форму**, поэтому нажатие в разделе DMR применяет и то, что вы
   изменили в General, Firewall, POCSAG и остальных. Отдельны только
   `Set PSK` и `Set Password` — они отправляют только свои два поля.
   **Кнопка активна, только пока её форма отличается от показанной
   страницей** (issue #33): любой изменённый переключатель, список, вариант,
   текстовое поле или пароль — в том числе в разделе, который только что
   открыл переключатель режима, — включает все `Apply Changes`; если вернуть
   значение, кнопки снова выключаются, как и после успешного Apply. Серая
   кнопка означает, что применять нечего. Исключение — плата без маркера
   контроллера: нетронутая форма там всё равно создаёт маркер (issue #28),
   поэтому `Apply Changes` активна сразу.
2. **Запрос.** `POST /manage/api/configure` в JSON, с CSRF-токеном,
   выданным странице, содержащий `revision` с момента загрузки и все
   элементы этой формы.
3. **Что реально записывается.** Сервер строит план дважды: один раз из
   того, что вы отправили, и один раз из копии формы, где каждое поле
   возвращено к значению, которое страница показывала. Всё, в чём планы
   совпали, отбрасывается, как и всё, что уже совпадает с файлом на диске.
   **Поэтому форма, которую вы не трогали, ничего не пишет и ничего не
   перезапускает.** Обратная сторона: файл, которого ваша правка **всё же**
   касается, дополнительно получает классические «каждый-раз» приведения для
   уже имеющихся ключей, поэтому одна правка DMR законно может переписать
   пару соседних ключей в том же файле.
   А форма, которая хоть что-то записывает (она и так перезапускает все
   радиослужбы), какой бы раздел вы ни правили, ещё и полностью, вместе с
   недостающими ключами, дополняет две вещи: `/etc/ysfgateway`, пока YSF
   используется, получает классическую миграцию YSFGateway
   (`[Remote Commands]`, без которого нет менеджера YSF-соединений,
   `[GPSD]`, `Enable`/`Suffix` в `[APRS]`, удаление старых `[aprs.fi]` и
   `[Mobile GPS]`), а каждая программа, журнал которой GoSpot читает в
   Live Logs, получает `[Log] FileLevel=1`, если в её `[Log]` указан
   `FilePath`, но нет уровня. Заданный `FileLevel`, в том числе `0`,
   сохраняется; в отличие от классической страницы, YSF2DMR, YSF2NXDN и
   YSF2P25 больше не получают принудительный `FileLevel=0`.
4. **Файлы.** Читаются и пишутся только радиоконфигурации, названные в
   `gospot.conf`. Ключи правятся на месте: комментарии, порядок, владелец и
   режим сохраняются, а **файл, которого нет, никогда не создаётся**. Перед
   записью оригиналы сохраняются в
   `/var/lib/gospot/configure-pending.json`; если какой-то шаг не удался,
   все файлы возвращаются на место, службы перезапускаются снова, и вы
   получаете `operation failed; previous settings restored`.
5. **Службы.** Если план затрагивает хоть один файл — или любую системную
   настройку, кроме пароля и PSK точки Auto AP, — радиослужбы
   перезапускаются, сначала шлюзы, контроллеры последними:
   `dmrgateway`, `ysfgateway`, `ysf2dmr`, `ysf2nxdn`, `ysf2p25`,
   `dgidgateway`, `ysfparrot`, `p25gateway`, `p25parrot`, `nxdngateway`,
   `nxdnparrot`, `nxdn2dmr`, `m17gateway`, `dmr2ysf`, `dmr2nxdn`,
   `dapnetgateway`, `aprsgateway`, `mobilegps`, `ircddbgateway`,
   `timeserver`, `gospot-remote`, `gospot-watchdog`, `mmdvmhost`,
   `dstarrepeater`. Неустановленные юниты пропускаются. **Формы пароля и
   PSK Auto AP не перезапускают ни одной радиослужбы.** Если после Apply
   MMDVMHost может работать (контроллер MMDVMHost, выбран Radio/Modem Type,
   включён режим), затем включаются `mmdvmhost.service` и
   `gospot-watchdog.service`, если они выключены; замаскированный юнит не
   трогается. Если включить не удалось, всё откатывается, как в шаге 4.
6. **Ход и итог — без перезагрузки.** Пока плата работает, нажатая кнопка
   показывает `Applying…`, остальные кнопки выключены, а жёлтая строка под
   ней — `Writing files… Restarting radio services… N s` с прошедшими
   секундами (для форм пароля и PSK — только `Writing files…`). Затем
   страница заново читает конфигурацию и пересобирает разделы **на месте**
   из того, что теперь на диске, — применённый раздел остаётся там же на
   экране, — а зелёная карточка итога под той же кнопкой перечисляет
   записанное: `Changed` (файлы), `Settings` (системные настройки, например
   маркер контроллера), `Restarted` (службы), `Enabled at boot`, если Apply
   включил MMDVMHost, и каждый ключ в виде `file [section] key: было → стало`;
   значения ключей, похожих на пароль, показаны как `••••`. Введённое в
   других формах (Remote Access Password, Auto AP PSK) сохраняется. Всю
   страницу перезагружает только смена управляющей программы (вместе с ней
   меняются меню); карточка и позиция прокрутки после такой перезагрузки
   восстанавливаются.

   ![Apply идёт: «Applying…» и строка хода под разделом DMR](screenshots/configuration-apply-progress.png)
   ![Карточка итога после Apply](screenshots/configuration-apply-result.png)
7. **Ошибки.** Значение, которое плата не приняла, возвращается понятным
   английским сообщением в красной карточке под кнопкой, которая остаётся
   активной, и **ничего не записывается** — так
   же, как Apply, который запустил бы MMDVMHost с включённым режимом без
   Radio/Modem Type. Если
   кто-то (или другая вкладка) изменил конфигурацию, пока ваша страница была
   открыта, вы получите
   `The configuration changed since this page was loaded; reload it` —
   перезагрузите страницу и повторите правку.

Сбой шага отвечает `operation failed; previous settings restored`, и
карточка добавляет, что прежние файлы возвращены, а службы перезапущены с
ними. Карточка итога — это то, что плата сообщает о записанном; как проверить
сами файлы — см. «Проверка того, что настройка действительно записалась» в
руководстве по устранению неисправностей.

### 4.16 Factory Reset

Последний пункт меню страницы Configuration. Он спрашивает:

> WARNING: This will set all your settings back to factory defaults. WiFi
> setup will be retained to maintain network access to this Pi.

**Что сбрасывается:** все файлы радиоконфигурации
(`/etc/mmdvmhost`, `/etc/dmrgateway`, `/etc/ysfgateway`, `/etc/p25gateway`,
`/etc/nxdngateway`, `/etc/m17gateway`, `/etc/dapnetgateway`,
`/etc/dgidgateway`, `/etc/aprsgateway`, `/etc/ircddbgateway`,
`/etc/dstarrepeater`, `/etc/timeserver`, `/etc/starnetserver`,
`/etc/ysf2dmr`, `/etc/ysf2nxdn`, `/etc/ysf2p25`, `/etc/dmr2ysf`,
`/etc/dmr2nxdn`, `/etc/gospot-remote`, `/etc/mobilegps`) возвращаются к
значениям из `/usr/share/gospot-radio/gospot-defaults.zip`
(`RADIO_DEFAULTS_ZIP`). Это конфигурации по умолчанию самих программ из
апстрима, той же ревизии, из которой GoSpot собирает программу, с коротким
overlay GoSpot (`radio/defaults/overlay`): хост-файлы в `GOSPOT_HOSTS_DIR`,
журналы в `GOSPOT_LOG_DIR` с `FileLevel` 1, позывной `NOCALL`, все режимы,
сети режимов и CW ID выключены, шлюзы в режиме демона. При следующем входе в
админку открывается быстрая настройка (Node Callsign пуст). D-Star Link
Manager появляется снова, когда в Configuration задан Remote Password. Затем
**удаляются** оба маркера контроллера и файл оформления
`/etc/gospot-css.ini`, создаётся маркер контроллера чистой установки
`/etc/dstar-radio.mmdvmhost` (MMDVMHost, `[Modem]` с пустым `Hardware=`), после
чего установленные радиослужбы перезапускаются.

**Что сохраняется:** Wi-Fi в обоих бэкендах, файл страны Wi-Fi, Auto AP и
`/etc/hostapd/hostapd.conf`, имя узла и `/etc/hosts`, `/etc/dhcpcd.conf`,
часовой пояс, `/etc/crontab` и скрипт UPnP, три файла ключей API,
`RSSI.dat`, сам `/etc/gospot/gospot.conf`, пароль админки, TLS-сертификат и
ключ, а также пароль Linux-учётной записи `gospot`.

Перезагрузки **не происходит**. Контроллер снова MMDVMHost без выбранного
модема (и без пароля хотспота BrandMeister): Configuration показывает
**MMDVMHost Configuration** с **Radio/Modem Type** `--`; выберите модем (или
DStarRepeater в **Control Software**) и примените.

### 4.17 Профили

![Страница Profiles](screenshots/profiles.png)

`/manage/#profiles`, в меню админки и в меню страницы Configuration. Как в
openSPOT, **профиль** — именованный набор настроек радио, между которыми
оператор переключается одним действием: например, `BM DMR 438.800`,
`YSF 433.450` и `YSF 145.375` (тот же режим на другой частоте). Шапка и
подвал страницы — классические, как на всех страницах админки; тело
страницы — карточки (на телефоне:
[profiles-mobile.png](screenshots/profiles-mobile.png)).

**Что входит в профиль.** Только элементы Configuration из списка
`PROFILE_CONTROLS` в `gospot.conf`. По умолчанию: переключатели режимов
раздела *MMDVMHost Configuration* (DMR, D-Star, M17, YSF, P25, NXDN,
кросс-режимы YSF2… и DMR2…, POCSAG), частота (симплекс либо RX и TX на
дуплексном модеме), мастер(ы) DMR, цветовой код и опции DMR+, стартовые
рефлекторы YSF, P25, NXDN и M17, мастер и группа YSF2DMR, стартовые ID
YSF2NXDN и YSF2P25, рефлектор D-Star по умолчанию с автоподключением и
сервер DAPNET. **Станционные настройки в профиль не входят никогда**:
позывной, DMR/NXDN ID, координаты и описание, оборудование и модем,
калибровка, пароли (Hotspot Security, Remote Access, Auto AP), Wi-Fi,
часовой пояс и дисплей остаются общими, а элемент `PROFILE_CONTROLS` с
именем пароля или ключа плата не принимает.

**ON AIR.** Карточка вверху показывает активный профиль: имя, метки
режимов, частоту (`433.900 000 MHz simplex` или `RX … · TX … MHz duplex`)
и время применения, плюс метку `modified`, как только файл
радиоконфигурации изменился после применения (ручная правка, Apply в
Configuration, Expert). Кнопка **Back to <профиль>** предлагает профиль,
который был активен до этого, и открывает для него обычное переключение
(ниже). Пока профиль изменён, полоса **Unsaved changes** предлагает:

- **Update profile** — записать в активный профиль значения, которые сейчас
  показывает страница Configuration. Сначала диалог показывает *элемент: в
  профиле → сейчас*; радио при этом не меняется, и профиль снова совпадает с
  платой (в том числе когда правка была вне элементов профиля, например
  Beacons в Expert). Если конфигурация изменилась между диалогом и
  подтверждением, обновление отклоняется (`409`).
- **Save as new…** — подставляет свободное имя (`<имя> copy`) в форму
  сохранения внизу и ставит в неё фокус.
- **Revert** — переключает на активный профиль ещё раз (тот же диалог
  переключения), его значения записываются поверх правок.

**Список.** `Profiles N of 32 used`, фильтры по режимам (`All · n`,
`DMR · n`, `D-Star · n`, `YSF · n`, `NXDN · n`, а также P25, M17, POCSAG или
кросс-режим, если какой-то профиль его включает), **Import** (открывает выбор
файла в карточке импорта) и **New from current** (фокус в форму
сохранения). Каждый профиль — карточка (четыре в ряд на компьютере, две на
планшете, одна на телефоне): имя, описание (или *No description*), метки
режимов (у каждого режима свой цвет везде и всегда его название), частота
(симплекс — одна строка и `Simplex`, дуплекс — строки RX и TX), быстрая
клавиша и кнопка **Switch**; карточка активного профиля обведена, вместо
кнопки — **✓ Active**.

- Если RX и TX отличаются ровно на 1 Гц, карточка предупреждает *RX and TX
  differ by 1 Hz. Probably a typo: check the frequencies.* — собственный
  обработчик Controller Mode в GoSpot ставит RX = TX − 1 Гц при переводе узла
  в дуплекс, и профиль, сохранённый сразу после этого, несёт такой разнос;
  введите настоящие RX и TX на странице Configuration и нажмите **Update
  profile**.
- **☆ / ★ Закрепить**: закреплённые профили идут первыми в списке (и
  получают младшие быстрые клавиши), в меню шапки дашборда админки и на
  экране `/kiosk`. Признак хранится в профиле, не меняет его настройки и не
  попадает в экспорт.
- **Быстрые клавиши**: первые девять карточек (сначала закреплённые, затем по
  имени, без учёта фильтра) показывают `Quick key 1`…`9`. Нажатие этой цифры,
  пока фокус на странице, открывает тот же диалог переключения — без
  подтверждения ничего не переключается. Клавиши не действуют при вводе в
  поле, при открытом диалоге или меню и вместе с Ctrl, Alt или Meta.
- Меню **…**: **Re-apply** (только у активного), **Rename**, **Duplicate**
  (те же настройки и описание под новым именем), **Export**, **Delete…**
  (спрашивает подтверждение; настройки радио не меняются).

**Switch** сначала показывает в диалоге разницу «было → станет»: таблицу по
элементам (`confFREQ 438.800000 → 433.450000`, `MMDVMModeFUSION OFF → ON`) и
таблицу по ключам файлов (`mmdvmhost [System Fusion] Enable: 0 → 1`);
значение любого ключа, похожего на пароль, показано как `••••`. До нажатия
**Confirm switch** ничего не пишется; **Cancel** или Escape закрывает
диалог. Затем плата отправляет ту форму, которую отправила бы страница
Configuration после ввода значений профиля — все элементы как показаны,
поверх них значения профиля, плюс разделы, которые открывают его
переключатели режимов, — поэтому правила [§4.15](#415-как-работает-apply)
действуют без изменений: нетронутые значения ничего не пишут, включённый
режим открывает и применяет свой раздел, после записи файлов радиослужбы
перезапускаются, а при сбое любого шага все файлы возвращаются и приходит
`operation failed; previous settings restored`. Элемент профиля, которого
страница не показала бы (RX/TX на симплексном модеме, раздел режима, который
профиль выключает), указан как *Not applied*. Если конфигурация изменилась
после показа разницы, переключение отклоняется — `The configuration changed
since the difference was shown; review it again`. Профиль, который уже
совпадает с настройками, ничего не пишет и не перезапускает — он только
становится активным. После **Confirm switch** диалог показывает ту же строку
хода, что и Configuration (`Writing files… Restarting radio services… N s`),
а затем остаётся открытым с карточкой итога — файлы, перезапущенные службы и
каждый изменённый ключ, значения паролей как `••••` — или, при сбое, с
ошибкой и пометкой, что прежние файлы возвращены; **Close** закрывает его
(issue #33).

**В других местах.** Шапки дашборда, админки и `/kiosk` показывают
`Profile: <имя>` с `(modified)`, как описано выше. На дашборде админки
(`/manage/`) эта надпись открывает меню профилей (закреплённые первыми), выбор
открывает тот же диалог переключения. `/kiosk` (порт оператора, только
чтение) показывает закреплённые профили рядом с активным (`★ имя · имя`) и
переключать не умеет. Активный профиль записан в `PROFILES_DIR/active.state`
(вместе с предыдущим) и публикуется для панели статуса в
`PROFILE_STATE_FILE` (имя, время, отметка радиофайлов и имена закреплённых
профилей, без id).

**Save current settings as a new profile** (внизу слева) берёт значения,
которые страница Configuration показывает сейчас, для перечисленных
элементов, видимых на странице: выключенный режим скрывает свой раздел,
поэтому профиль с выключенным YSF не несёт рефлектора YSF. Имя — от 1 до 40
печатных символов, уникальное без учёта регистра; описание необязательно (до
200). Хранится не более 32 профилей.

**Import profile** (внизу справа): перетащите экспортированный `.json` в
рамку или нажмите **Browse…**, при желании введите другое имя и нажмите
**Import profile**. Неизвестные элементы, неверные значения и повторные
имена отклоняются. **Export** скачивает `GoSpot_Profile_<имя>.json`
(`gospotProfile`, `name`, `description`, `values`). В экспорте нет паролей:
элементы мастера DMR — это значения списка страницы Configuration,
построенного из публичного `DMR_Hosts.txt`.

**Хранение.** По одному JSON-файлу на профиль в `PROFILES_DIR`
(`/var/lib/gospot-profiles`, `StateDirectory` службы `gospot-wizard`), имя
файла — случайный id, режим `0600`, владелец `gospot-wizard`; закрепление —
поле `pinned` в нём. **Backup/Restore пока не включает профили** (помощник
восстановления принимает только плоские члены архива); нужные профили
экспортируйте.

### 4.18 Быстрая настройка (Quick Setup)

![Quick Setup: шаг «Станция»](screenshots/setup-1-station.png)

`/manage/#setup` — короткий мастер для первого запуска платы и для новых
профилей; **всё остальное по-прежнему настраивается в Configuration**.
Шапка и подвал классические, как у остальных страниц админки; каждый шаг —
один экран с кнопками *Back* и *Next* и строкой шагов сверху (телефон:
[setup-1-station-mobile.png](screenshots/setup-1-station-mobile.png)).

**Когда открывается.** При входе в админку (`/manage/`), пока плата не
настроена — позывной узла пуст или один из `SETUP_FACTORY_CALLSIGNS`
(`M1ABC`, `NOCALL`) либо в маркере контроллера нет Radio/Modem Type, —
открывается `#setup`. *Skip, I'll use Configuration* открывает Configuration,
и этот браузер больше не открывает мастер сам (флаг в `localStorage`);
страницы админки и Configuration показывают строку *This board is not set up
yet … Quick Setup*, пока плата не настроена. Настроенная плата открывает
админку как обычно; `#setup` можно открыть вручную в любое время.

**Шаги.**

1. **Station** — позывной узла (проверяется при вводе: буквы и цифры, до 7,
   не заводской), CCS7/DMR ID с именем, которое для него даёт RadioID (из
   `DMRIds.dat` — сразу видно, ваш ли это номер), часовой пояс и в свёрнутом
   блоке широта, долгота, город и страна.
2. **Modem** — список Radio/Modem Type из Configuration, сгруппированный
   (платы-шапки Raspberry Pi, USB-модемы, прочие) и с поиском; рядом
   показывается последовательный порт, который задаёт этот тип. **Check
   modem** спрашивает у платы, что MMDVMHost последним сообщил о модеме
   (прошивка, TCXO — как `gospot doctor`). На новой плате MMDVMHost ещё не
   запущен: мастер так и говорит и поясняет, что проверка заработает после
   Apply; радиослужбы он не запускает никогда.
   ![Модем](screenshots/setup-2-modem.png)
3. **Frequency** — Simplex или Duplex. При выборе Duplex сразу появляются
   поля RX и TX (предпросмотр платы, как в Configuration) с предупреждением,
   пока RX отличается от TX на 1 Гц (заглушка, которую оставляет
   переключатель дуплекса) или частота вне любительских диапазонов модемов
   хотспотов.
   ![Частота, дуплекс](screenshots/setup-3-frequency-duplex.png)
4. **Modes** — DMR, YSF, D-Star, P25, NXDN, M17, POCSAG (те, что показывает
   MMDVMHost Configuration платы). Каждый включённый режим добавляет короткий
   шаг только с главными элементами со страницы Configuration: DMR — мастер
   DMR и для BrandMeister — Hotspot Security (подсвечен, пока не задан свой
   пароль, issue #32), цветовой код; YSF — стартовый рефлектор; D-Star —
   рефлектор и модуль по умолчанию; P25, NXDN, M17 — стартовая группа или
   рефлектор; POCSAG — сервер DAPNET, позывной и AuthKey. Остальные
   настройки режима — в Configuration.
   ![DMR](screenshots/setup-5-dmr.png)
5. **Security** — новый пароль администратора (та же форма, что Configuration
   → Remote Access Password: админка и учётная запись SSH `gospot`).
   **Обязателен, пока на плате заводской пароль `raspberry`**, иначе по
   желанию (*Skip*). Страна Wi-Fi, если на плате есть Wi-Fi.
6. **Summary** — что запишет Apply, по ответу платы без записи
   (`"plan": true`): каждый ключ *было → станет*, пароли скрыты, системные
   настройки по названию, будут ли перезапущены радиослужбы и какие юниты
   включатся при загрузке. **Apply** выполняет по порядку: Apply
   Configuration (проверка ревизии, откат при сбое, строка хода и карточка
   итога из § 4.15; первый Apply работоспособного радио включает
   `mmdvmhost.service` при загрузке, issue #30); *Save as profile* с именем
   из режимов и частоты (`DMR+YSF 433.450`, можно изменить); страну Wi-Fi; и
   **пароль последним** — HTTPS-служба перезапускается с ним через несколько
   секунд, и браузер спрашивает новый пароль. Отказ называет поле и
   предлагает *Go to <шаг>*.
   ![Итог](screenshots/setup-8-summary.png)

**То же, что Configuration.** Мастер редактирует элементы самой страницы
Configuration — те же имена, варианты, предпросмотры и правила на плате — и
отправляет ту же форму через тот же `POST /manage/api/configure`; браузер не
решает, что будет записано. Стенд это проверяет: те же значения, введённые в
Configuration на той же свежей плате, дают ту же форму и побайтово те же
файлы. Ради этого в Configuration исправлены две вещи, которые действуют и на
странице: DMR или NXDN ID, введённый в строку, открытую включённым режимом,
сохраняется тем же Apply, а выбор Duplex сразу показывает строки RX и TX.

**Новый профиль через Quick Setup.** *Profiles → New with Quick Setup*
(`/manage/#setup-profile`) начинает с текущих настроек на шаге частоты:
частота, режимы и их шаги, затем **Save profile** — без применения (плата
сохраняет то, что задала бы эта форма) или, с *Apply it now too*, после
Apply. ![Новый профиль](screenshots/setup-profile-2-summary.png)

**Секреты.** Пароли живут только в памяти страницы: они нигде не
показываются, не сохраняются в браузере, скрыты во всех ответах и никогда не
попадают в профиль.

**В терминале.** `sudo gospot setup` задаёт те же вопросы (Enter оставляет
значение в скобках, `?` показывает варианты, пароли без эха) и отправляет те
же формы; см. [CLI](CLI.ru.md#быстрая-настройка-sudo).

---

## 5. Expert

![Меню редакторов Expert](screenshots/expert.png)

`/manage/#expert`. Начальная страница — классическое предупреждение: эти
редакторы дают доступ к настройкам, которых нет на обычной странице
Configuration, и **страница Configuration может перезаписать то, что вы
здесь поменяли**. Меню состоит из трёх строк.

### 5.1 Quick Edit

Поэлементный редактор одного файла конфигурации: по таблице на каждую
секцию INI, каждый ключ — текстовое поле, после каждой таблицы кнопка
`Apply Changes` (для TimeServer — `Save Changes`). Сохранение отправляет все
секции сразу, но **записываются только те поля, которые вы действительно
изменили**, и перезапускается только служба этого файла.

| Пункт меню | Файл | Перезапускает |
|---|---|---|
| `DStarRepeater` | `/etc/dstarrepeater` | `dstarrepeater.service` |
| `ircDDBGateway` | `/etc/ircddbgateway` | `ircddbgateway.service` |
| `TimeServer` | `/etc/timeserver` | `timeserver.service` |
| `MMDVMHost` | `/etc/mmdvmhost` | `mmdvmhost.service` |
| `DMR GW` | `/etc/dmrgateway` | `dmrgateway.service` |
| `YSF GW` | `/etc/ysfgateway` | `ysfgateway.service` |
| `P25 GW` | `/etc/p25gateway` | `p25gateway.service` |
| `NXDN GW` | `/etc/nxdngateway` | `nxdngateway.service` |
| `DAPNET GW` | `/etc/dapnetgateway` | `dapnetgateway.service` |

Неустановленный файл отвечает `<name> is not installed`. Если файл
изменился, пока страница была открыта, вы получите
`The file changed since this page was loaded; reload it`.

Как и в Configuration (issue #33), кнопки `Apply Changes` активны, только
пока значение отличается от файла; нажатая показывает `Applying…` и под ней
`Writing the file… Restarting its service… N s`, таблицы перечитываются на
месте, а карточка итога перечисляет изменённые ключи (`file [section] key:
было → стало`, пароли как `••••`) и перезапущенную службу.

Quick Edit для M17 нет (как и в эталоне), а редактор `starnetserver`
существует в API, но пункта меню у него нет.

У «плоского» файла без секций INI (DStarRepeater, ircDDBGateway, TimeServer)
единственная таблица подписана именем файла, а не именем секции. Очистка
поля в плоском файле сохраняет один пробел; в `/etc/mmdvmhost` опустошённое
поле становится `none`, кроме `[DMR Network] Options`, который становится
пробелом — это классические правила записи, и они применяются **только** к
полям, которые вы правили.

### 5.2 Full Edit

Весь файл в одном текстовом поле (80 × 45) и кнопка `Apply Changes` под ним.
Используйте его, когда нужно видеть каждую строку, включая правила, которые
Quick Edit не отображает.

| Пункт меню | Файл | Перезапускает |
|---|---|---|
| `DMR GW` | `/etc/dmrgateway` | `mmdvmhost.service`, `dmrgateway.service` |
| `GoSpot-Remote` | `/etc/gospot-remote` | `gospot-remote.service` |
| `WiFi` | `/etc/wpa_supplicant/wpa_supplicant.conf` (режим `0600`) | ничего |
| `System Cron` | `/etc/crontab` | ничего |
| `RSSI Dat` | `/usr/local/etc/RSSI.dat` | ничего |

Если файла ещё нет, страница пишет
`This file does not exist yet; saving will create it.` `Apply Changes`
активна, только пока текст отличается от файла (issue #33); во время
сохранения строка хода показывает секунды, а затем карточка итога называет
перезапущенные службы. После успешного
сохранения страница перечитывает файл и предупреждает
`The saved file differs from what was submitted.`, если по пути что-то
изменилось.

С поставляемым бэкендом Wi-Fi `networkmanager` правка
`wpa_supplicant.conf` здесь ни на что не влияет: сети живут в профилях
NetworkManager. Используйте страницу Wi-Fi.

**System Cron проверяется перед сохранением.** Строка, похожая на способ
превратить украденные учётные данные дашборда в шелл, отклоняется, а файл
остаётся нетронутым; вы получите `Crontab not saved — blocked line(s):` с
пояснением на каждую нарушающую строку. Отклоняются шаблоны
`passwd`/`chpasswd`/`htpasswd`, `usermod -p`, обращения к `/etc/shadow`,
`/etc/passwd` или `.htpasswd`, `nc`/`ncat`/`netcat`, `socat` с
`EXEC:`/`SYSTEM:`, `/dev/tcp/` и `/dev/udp/`, загрузка, переданная в шелл по
конвейеру, типовые обратные шеллы на Python и Perl, `base64`,
`b64decode`/`b64encode`, `fromhex`, `xxd`, экранирования `\xNN` и
`\uNNNN`, `eval` и `openssl -d`. Если такой шаблон действительно нужен,
правьте `/etc/crontab` по SSH.

### 5.3 API Keys

`#expert-full-apikeys`. Три отдельные таблицы, у каждой своя кнопка
`Apply Changes`:

| Таблица | Файл | Формат |
|---|---|---|
| `BrandMeister API Key` | `/etc/bmapi.key` | `[key]` / `apikey=` |
| `DAPNET API Credentials` | `/etc/dapnetapi.key` | `[DAPNETAPI]` / `USER=`, `PASS=`, `TRXAREA=` |
| `TGIF Static Talkgroups API Key` | `/etc/tgifapi.key` | `[key]` / `apikey=` |

Каждый файл перезаписывается целиком, владелец `gospot-wizard`, режим
`0600`. Пустое поле сохраняется как слово `none`.

**Ключи BrandMeister v2 — это длинные JWT-токены**, намного длиннее
512-символьного предела остальных значений INI; поля ключей принимают до
4096 символов, а поле ввода шириной 72 символа, поэтому значение будет
прокручиваться. BrandMeister Link Manager показывает форму управления только
если сохранённый ключ длиной не меньше 200 символов и состоит только из
`A–Z a–z 0–9 . _ ~ -` — короткий ключ v1 читается как «ключа нет».

Чтобы **читать** свои подписки BrandMeister, ключ не нужен вовсе; он нужен
только для добавления и удаления. Страница BrandMeister (§6.2) сохраняет
тот же файл тем же помощником и никогда не показывает ключ обратно.

У этой страницы нет проверки устаревшей формы: если открыть её в двух
вкладках, победит та, которую сохранили последней. Кроме того, каждый файл
перезаписывается из показанных полей, поэтому ключ, лежащий выше первой
строки `[секция]`, будет потерян при первом сохранении — держите все ключи
под их секциями.

### 5.4 CSS Tool

`#expert-tool-css`. Правит `/etc/gospot-css.ini`, который читают и панель
оператора, и kiosk. По таблице на секцию, `Apply Changes` после каждой:

| Секция / ключ | По умолчанию | Что меняет |
|---|---|---|
| `[Background] Page` | `edf0f5` | Фон страницы. |
| `[Background] Content` | `ffffff` | Панель содержимого. |
| `[Background] Banners` | `dd4b39` | Шапку, подвал и заголовки таблиц — и акцентный цвет kiosk. |
| `[Text] Banners` | `ffffff` | Текст баннеров. |
| `[Text] BannersDrop` | `303030` | Тень заголовка. |
| `[Tables] HeadDrop` | `8b0000` | Тень заголовков таблиц. |
| `[Tables] BgEven` / `BgOdd` | `f7f7f7` / `d0d0d0` | Чередующиеся строки таблиц. |
| `[Content] Text` | `000000` | Основной текст. |
| `[BannerH1] Enabled` / `Text` | `0` / `Some Text` | Второй заголовок под основным. |
| `[BannerExtText] Enabled` / `Text` | `0` / `Some long text entry` | Строку текста под заголовком. |
| `[Lookup] Service` | `RadioID` | Список: `RadioID Callsign Lookup` или `QRZ Callsign Lookup`. Определяет, куда ведут ссылки с позывных в Last Heard и Local RF Activity и ссылка с имени вызывающего в плеере Hoseline. |

Все поля — обычные текстовые; подборщиков цвета нет. Цвета задаются
3- или 6-значным hex без `#`, и всё, что не является корректным hex,
игнорируется при отрисовке, поэтому опечатка оставляет цвет по умолчанию, а
не ломает вёрстку. Длина значения ограничена 256 символами.

Две детали, которые стоит знать: файл создаётся только при первом нажатии
`Apply Changes` (простое открытие страницы ничего не создаёт), а **пустой**
текст баннера сохраняется как слово `none`, которое затем и появится в
баннере, если выставить `Enabled=1`. Поставьте там пробел или реальный
текст либо оставьте `Enabled=0`.

Кнопка **`Factory Reset`** внизу этой страницы сбрасывает *только*
оформление: введите в запросе `RESET`, и файл будет удалён, что вернёт
классическую палитру Pi-Star. Ничего больше на узле не затрагивается.

### 5.5 FW — прошивка модема

`#expert-tool-fw`. Выберите свою плату в `Select Modem:` и нажмите
`Upgrade Modem`; браузер сначала спросит
`This will flash the modem firmware. Are you sure?`

Список — это то, что сообщает установленный `gospot-modemupgrade`; штатный
набор — 31 запись с понятными названиями вроде
`MMDVM_HS_Hat (14.7456MHz TCXO) GPIO`, `ZUMSpot RPi boards/hotspots GPIO`,
`DV-Mega Raspberry Pi Hat (Single or Dual Band) GPIO` и
`Repeater - Repeater Builder STM32_DVM_PiHat V5 GPIO`. Выбор не той записи
может оставить модем неработоспособным до прошивки правильной, поэтому
сверьте частоту TCXO и слово GPIO/USB со своей платой.

Прошивка идёт отдельным процессом, в транзиентном юните, поэтому закрытие
браузера её не прерывает. Журнал **очищается в момент старта прошивки** и
пишется в `/var/log/gospot/gospot_modemflash.log`; страница читает его раз в
секунду под заголовком `Modem Flash/Upgrade Output`. Вторая попытка во время
работы отклоняется с `A firmware upgrade is already running`.

### 5.6 SSH Access

`#expert-tool-ssh`. Встраивает веб-терминал Shell In A Box этого узла,
используя порт из `SHELLINABOX_PORT` в `/etc/default/shellinabox`. Если
shellinabox не установлен, страница пишет `SSH Feature not yet installed`.

Поскольку админка работает по HTTPS, а shellinabox — по обычному HTTP,
встроенный фрейм, скорее всего, будет заблокирован браузером как смешанное
содержимое. Пользуйтесь ссылкой `Click here for fullscreen SSH client` под
фреймом — она открывает терминал отдельной страницей.

### 5.7 Jitter Test

У теста джиттера **нет пункта меню** — в Pi-Star его тоже не было.
Открывайте по адресу:

| Адрес | Цель |
|---|---|
| `/manage/#expert-tool-jitter-brandmeister` | BrandMeister |
| `/manage/#expert-tool-jitter-dmrplus` | DMR+ |
| `/manage/#expert-tool-jitter-hblink` | HBLink |
| `/manage/#expert-tool-jitter` | DMR+ (значение по умолчанию, когда группа не указана) |

**Открытие страницы запускает измерение.** Плата очищает
`/var/log/gospot/gospot_icmptest.log`, запускает `gospot-jittertest` против
этой группы хостов и выводит журнал на страницу под заголовком
`Test Running`. Прогон останавливается через `JITTER_TIMEOUT` секунд (по
умолчанию 120). Если тест уже идёт, страница следит за ним, а не запускает
второй.

Кнопки остановки нет, и заголовок остаётся `Test Running` даже после
окончания прогона — тест закончен, когда журнал перестал расти. Уход со
страницы прекращает только отображение; измерение на плате доходит до
конца. Не переключайтесь на другую цель во время работы: новая страница
покажет журнал всё ещё идущего прежнего теста.

### 5.8 Ограничение на размер в редакторах Expert

Любое сохранение в Expert отправляется одним JSON-запросом, а админ-служба
принимает не больше **8 КБ** тела запроса. Quick Edit отправляет все поля
файла, Full Edit — весь текст, поэтому необычно большой файл (длинный
`RSSI.dat`, сильно расширенный `/etc/dmrgateway`) может не сохраниться и
вернуть `Некорректный запрос`. Такой файл правьте по SSH. Штатные файлы
значительно меньше предела.

---

## 6. Менеджеры соединений

Менеджеры соединений живут только на **админ**-дашборде (`/manage/`); на
публичной странице их никогда нет. Они обновляются раз в 180 секунд, как в
Pi-Star.

### 6.1 BrandMeister

**`Active BrandMeister Connections`** появляется, когда DMR включён и имя
найденного мастера начинается с `BM`:

| Колонка | Значение |
|---|---|
| `BM Master` | Мастер, на который вы вошли, найденный в `DMR_Hosts.txt`. |
| `Repeater ID` | ID пира, который видит BrandMeister. |
| `Static TGs` | Ваши статические подписки в виде `TG<n>(<слот>)` либо `None`. |
| `Dynamic TGs` | Ваши динамические подписки либо `None`. |

Список читается из **публичного** профиля устройства BrandMeister, поэтому
появляется и без ключа API. Если API недоступен, в ячейке `Static TGs`
вместо списка стоит причина, например `BrandMeister API: 404`.

**`BrandMeister Manager`** появляется только при сохранённом пригодном
ключе v2 (см. Expert → API Keys). В нём есть `Talkgroup` (до 7 цифр), `Slot`
(`TS1`/`TS2`, по умолчанию TS2), `Add / Remove` (по умолчанию `Add`) и три
кнопки:

| Кнопка | Что делает |
|---|---|
| `Set Static` | Добавляет или удаляет статическую подписку на этом слоте. |
| `Drop QSO` | Сбрасывает вызов, который сейчас маршрутизирован на этот слот. |
| `Drop All Dynamic` | Очищает все динамические группы на этом слоте. |

Результат — одна строка, `BrandMeister APIv2: OK` или
`BrandMeister APIv2: No Response`, она видна три секунды. На **симплексном**
хотспоте плата всегда использует слот 0, что бы ни было выбрано
переключателями.

### 6.2 Страница BrandMeister (`#brandmeister`)

`/manage/#brandmeister`; открывается пунктом `BrandMeister` меню
админ-дашборда и ссылкой `BrandMeister Page` в строке *BrandMeister
Network* раздела Configuration → DMR Configuration. Страница управляет
собственным пиром хотспота в BrandMeister. Каждая команда — один запрос
со страницы, поэтому обновление страницы ничего не повторяет; после каждой
команды пир и профиль перечитываются. Ошибки показываются красной строкой с
причиной от платы или BrandMeister; строка об успехе появляется только
после подтверждения изменения платой.

**`BrandMeister Peer`**

| Строка | Значение |
|---|---|
| `Peer ID` | ID, который видит BrandMeister: в режиме шлюза — DMRGateway `[DMR Network 1] Id` (иначе MMDVMHost `[General] Id`), при прямом мастере — MMDVMHost `[DMR] Id` (иначе `[General] Id`); тот же ID, что в ссылках BrandMeister на странице Configuration. |
| `Mode` | `Simplex (slot 0)`, если в MMDVMHost `[DMR Network] Slot1=0`, иначе `Duplex (TS1 / TS2)`. |
| `Master` | Текущий мастер из `DMR_Hosts.txt`, например `BM 2341 United Kingdom`; `(not a BrandMeister master)`, если это не мастер BrandMeister. |
| `API Key` | `set` или `not set`, поле пароля и кнопка `Save Key`. |

**Ключ.** На плате один ключ API BrandMeister: `BM_API_KEY_FILE`
(`/etc/bmapi.key`), тот же файл, что правит Expert → API Keys. Страница
сохраняет его тем же root-помощником (`gospot-configure keys-write`):
меняется только `[key] apikey`, остальные значения файла и файлы ключей
DAPNET и TGIF не трогаются, файл остаётся `0600` `gospot-wizard`. Нужен
ключ v2 (не короче 200 символов из `A–Z a–z 0–9 . _ ~ -`). Браузеру ключ не
возвращается — страница знает только `set` / `not set`, — и в журналы не
пишется. На `BM_API_URL` он уходит заголовком `Authorization: Bearer …`
только при изменении подписок; профиль читается без ключа. (До 0.3.x API
страницы хранил второй файл ключа, `DASHBOARD_BM_STATE_DIR/api-key`; этот
файл больше не читается и не пишется, а обновление пакета один раз удаляет
его — только этот обычный файл и только если `BM_API_KEY_FILE` не указывает
на него. Если ключ был только там, сохраните его снова на этой странице.)

**`BrandMeister Master`** — `Find master` сужает список мастеров
BrandMeister из `DMR_Hosts.txt` по ID, стране или адресу (`2341`,
`united kingdom`, `2341.master`); в `Master` — совпадения, текущий отмечен
`(current)`. `Save Master` спрашивает подтверждение и отправляет в Apply
страницы Configuration (`POST /manage/api/configure`) **только** этот
мастер: `dmrMasterHost1` — DMRGateway `[DMR Network 1]` `Address`, `Port`,
`Name` (и `Password`, только если его нет), — когда MMDVMHost работает
через DMRGateway, иначе `dmrMasterHost` (прямой мастер MMDVMHost). Другие
настройки не меняются; как и при любом Apply, радиослужбы перезапускаются,
а страница, открытая до другого изменения, отклоняется как устаревшая.
Список берётся из `DMR_Hosts.txt`, который загрузчик хост-файлов собирает из
API BrandMeister (`/v2/master`); сама плата это API не вызывает.

**`Static Talkgroups`** — слот, группа и название (из `TGList_BM.txt`)
каждой статической подписки, у каждой кнопка `Remove`. **`Dynamic
Talkgroups`** — то же, только для чтения. Обе таблицы читаются из
публичного профиля устройства (`<BM_API_URL>device/<id>/profile`); при
мастере не BrandMeister они не показываются.

**`Add Static Talkgroup`** — `Find TG or name` сужает `TGList_BM.txt` по
номеру или словам названия (`2341`, `uk call`) и выбирает первое совпадение
в `Talkgroup`; `Slot` предлагает `0 (simplex)` для симплексного пира и
`TS1` / `TS2` для дуплексного. `Add Static` создаёт подписку в сети
BrandMeister — локальные правила `TGRewrite` не меняются.

Что может сказать красная строка:

| Сообщение | Причина |
|---|---|
| `Save a BrandMeister API key first.` | В `BM_API_KEY_FILE` нет пригодного ключа; ничего не отправлено. |
| `BrandMeister API refused the API key (HTTP 401).` (или 403) | Неверный, просроченный или отозванный ключ. |
| `BrandMeister API: HTTP <n>.` | BrandMeister ответил этой ошибкой, например 503. |
| `BrandMeister API is unreachable.` | `BM_API_URL` не отвечает. |
| `This slot is not available for this peer.` | Слот 1/2 у симплексного пира или 0 у дуплексного. |
| `The peer ID has changed; reload the page.` | Конфигурация изменилась после загрузки страницы. |
| `The DMR master is not a BrandMeister master; choose one first.` | Для подписок нужен мастер BrandMeister. |

### 6.3 TGIF

Два разных менеджера, и вы всегда видите только один из них.

**С токеном** (Expert → API Keys → `TGIF Static Talkgroups API Key`) и ID
пира TGIF из 6–9 цифр вы получаете **`Active TGIF Connections`** —
`TGIF Master` (всегда `tgif.network`), `Repeater ID`, `Static TGs`,
`Dynamic TGs` — и форму **`TGIF Manager`** с `Talkgroup`, `Slot`,
`Add / Remove` и двумя кнопками:

* **`Set Static`** — добавляет или удаляет статическую группу.
* **`Set Dynamic`** — задаёт динамическую группу либо отключает её
  (`Remove` отправляет TG 4000).

Подтверждения: `Static Talkgroup added.`, `Static Talkgroup removed.`,
`Dynamic Talkgroup set.`, `Dynamic Talkgroup unlinked.` Отказы приходят
понятным английским текстом, например:

* `The Static TG API token is invalid or has been revoked.`
* `This token was created for a different hotspot ID / ESSID.`
* `The hotspot is not currently connected to TGIF.`
* `TGIF Hotspot Security is required for Static Talkgroups.`
* `This TGIF API token cannot manage Dynamic Talkgroups. Re-create the
  token on tgif.network, then save the new one in Expert > API Keys.`
* `TGIF rate limited the request. Wait before trying again.`

Ячейка `Token too old` означает, что у токена нет права на динамические
группы; `Unavailable` — что API не ответил.

**Без токена** вы получаете старый **`TGIF Manager`**:
`Talkgroup Number`, `Slot`, `Link / Unlink` (по умолчанию `UnLink`) и
кнопка `Modify Static`. Он обращается к старой точке сессий
(`http://tgif.network:5040/api/sessions/update/`) без учётных данных и
отвечает `TGIF API: OK` либо `TGIF API: No Response`. На симплексном
хотспоте выбранный слот игнорируется.

### 6.4 YSF, P25, NXDN и M17

По менеджеру на каждый включённый режим, с заголовком `YSF Link Manager`,
`P25 Link Manager`, `NXDN Link Manager` или `M17 Link Manager`. У каждого
список рефлекторов/групп, переключатели `Link`/`UnLink` и кнопка
`Request Change`. У M17 есть второй список — модуль `A`–`K`.

Списки берутся из справочников в `/usr/local/etc`: `YSFHosts.txt` и
`FCSHosts.txt` (плюс фиксированные записи `Parrot` и
`Link YSF2DMR/NXDN/P25`), `P25Hosts.txt` + `P25HostsLocal.txt`,
`NXDNHosts.txt` + `NXDNHostsLocal.txt`, `M17Hosts.txt`. Если справочника
нет, в списке останутся только встроенные записи.

Команда отправляется прямо на UDP-порт дистанционного управления самого
шлюза на `127.0.0.1`, поэтому шлюз должен быть запущен **и** иметь
`[Remote Commands] Enable=1` с корректным `Port` в своей конфигурации —
иначе менеджер этого режима просто не показывается. В ответ приходит либо
собственный ответ шлюза, либо
`Command sent: "<команда>" to port: <порт>`, если он не ответил, либо
`Unable to send the command`.

В списке отображается *стартовый* хост из конфигурации шлюза, а не текущее
соединение. Текущее соединение — в левой колонке дашборда.

### 6.5 D-Star

**`D-Star Link Manager`** показывается с контроллером D-StarRepeater либо с
MMDVMHost и включённой сетью D-Star. Поля: `Radio Module` (записи
`repeaterBand1…4` из `/etc/ircddbgateway`), `Reflector` (списки хостов DCS,
XLX, REF и XRF плюс вариант `Text Entry` для всего, чего нет в списке),
буква модуля `A`–`Z`, `Link / Un-Link` и `Request Change`.

Команда идёт через собственное дистанционное управление ircDDBGateway: плата
запускает `/usr/local/bin/remotecontrold` с приватным временным файлом
`.Remote Control`, содержащим `127.0.0.1`, порт и пароль из
`/etc/ircddbgateway`. Поэтому **должны быть заданы `remotePassword` и
`remoteEnabled=1`** — см. Configuration → D-Star Configuration →
`Remote Password:`. Возможные ответы:

* последняя строка вывода самого `remotecontrold` (пароли замаскированы);
* `Cannot link to myself - Aborting link request!`;
* `ircDDBGateway Remote Control is not enabled`;
* `remotecontrold could not be started`.

Когда работает `gospot-keeper`, на странице также показывается
**`GoSpot-Keeper Logbook`** — последние пять строк
`/var/gospot-keeper/gospot-keeper.log` под заголовком
`GoSpot-Keeper Log Entries (UTC)` — и кнопка **`Download Logbook`**. Если
keeper не запущен, блок скрыт.

---

## 7. Wi-Fi

`/manage/#wifi`. Два представления с кнопками для перехода между ними.

### 7.1 Состояние и статистика (`#wifi`)

Обновляется само раз в 15 секунд. Кнопки: **`Refresh`**,
**`Reset WiFi Adapter`**, **`Configure WiFi`**.

* *Interface Information* — `Interface Name`, `Interface Status`
  (`Interface is up` зелёным, `Interface is down` красным,
  `Interface is not present` красным), `IP Address`, `Subnet Mask`,
  `Mac Address`.
* *Interface Statistics* — `Received Packets`, `Received Bytes`,
  `Transferred Packets`, `Transferred Bytes`, в привычном виде
  `567890 (554.5 KiB)`.
* *Wireless Information* — `Connected To` (SSID), `AP Mac Address`,
  `Bitrate`, `Signal Level`, `Transmit Power` (когда известно),
  `Channel Info` (например `2.4GHz Ch6 (2.437 GHz)`), `WiFi Country`.

Всё это читается из ядра, `ip` и `iw`, поэтому одинаково в обоих бэкендах.
В подвале написано `Information provided by ip and iw`.

**`Reset WiFi Adapter`** опускает интерфейс и поднимает его обратно (около
трёх секунд) и выполняет повторное сканирование. На бэкенде
`wpa_supplicant` он также перечитывает конфигурацию; на NetworkManager —
отключает и подключает устройство.

### 7.2 Сети и страна (`#wifi-conf`)

`WiFi Regulatory Domain (Country Code) :` — список кодов ISO 3166-1
alpha-2. Плата, у которой страна не задана, читается как `JP`, как и в
Pi-Star.

Для каждой сохранённой сети: SSID, поле PSK и кнопка `Delete`. Кнопки
снизу: **`Scan for Networks (10 secs)`**, **`Add Network`** и
**`Save (and connect)`**. Таблица результатов сканирования —
`Connect | SSID | Channel | Signal | Security`, в каждой строке кнопка
`Select`, которая создаёт новую сеть с этим SSID.

Правила:

* До 32 сетей.
* SSID: 1–32 байта, без управляющих символов.
* PSK: 8–63 печатных ASCII-символа либо ровно 64 шестнадцатеричные цифры.
* **Плата никогда не возвращает сохранённый PSK в браузер.** У сохранённой
  защищённой сети в поле стоит подсказка `(saved; leave blank to keep)`:
  оставьте его пустым, чтобы сохранить ключ, или введите новый, чтобы
  заменить.
* Поскольку хранимый ключ выводится из SSID, **при смене SSID защищённой
  сети PSK нужно ввести заново**:
  `network <n>: enter the PSK again when changing the SSID (the stored key
  is derived from it)`.
* Парольные фразы превращаются в 256-битный ключ WPA на плате (PBKDF2
  HMAC-SHA1, 4096 итераций, соль — SSID), и хранится или передаётся
  NetworkManager только хеш — открытая фраза никогда не попадает в файл,
  журнал или сообщение об ошибке.

Если кто-то изменил настройки Wi-Fi, пока ваша страница была открыта, вы
получите `The Wi-Fi configuration changed since this page was loaded; reload
it`, и ничего не запишется. Ошибки проверки появляются под заголовком
`WiFi configuration NOT saved.`, с зелёной и красной подсветкой полей; и
здесь тоже ничего не записывается.

### 7.3 Два бэкенда

`WIFI_BACKEND` в `gospot.conf` определяет, какой из них используется. Оба
управляются с одной и той же страницы.

**`networkmanager`** (в поставке по умолчанию и то, что используют
Raspberry Pi OS Bookworm и Trixie). Сети — это профили соединений `nmcli`;
профили точки доступа и ad-hoc скрыты, потому что они не клиентские.
Сохранение — последовательность шагов `nmcli connection modify` / `add` /
`delete`, затем `nmcli device connect`. Если шаг не удался, вы получите
`NetworkManager refused a change (<n> of <m> applied); reload the page`.
Страна живёт в `/etc/modprobe.d/gospot-wifi-country.conf` как
`options cfg80211 ieee80211_regdom=XX` и применяется сразу через
`iw reg set`; если это не удалось, появляется примечание
`Country saved; it applies after a reboot`.

**`wpa_supplicant`** (классический Pi-Star). Сети — это блоки
`network={…}` файла `/etc/wpa_supplicant/wpa_supplicant.conf`, а страна —
строка `country=` в том же файле. Перезаписываются только те блоки, которые
вы изменили или удалили; каждый остальной байт файла сохраняется. Файл
всегда остаётся `root:root` с режимом `0600` — режим исправляется, даже
если содержимое не изменилось. После сохранения плата выполняет
`wpa_cli reconfigure`, кроме случая, когда сейчас поднята точка Auto AP: её
плата не трогает, и вы можете увидеть
`Saved, but wpa_supplicant did not reload the configuration`.

---

## 8. Калибровка

`/manage/#calibration`. Это живое управление радио: **запуск калибровки
останавливает MMDVMHost**, поэтому узел на всё время сеанса уходит из
эфира.

Нажатие **`Start`**:

1. берёт исключительную блокировку, поэтому одновременно может идти только
   один сеанс;
2. останавливает, по порядку, те из `gospot-watchdog.timer`,
   `gospot-watchdog.service` и `mmdvmhost.timer`, которые активны, а затем
   `mmdvmhost.service` — попутно печатая `Stopping GoSpot Services...`;
3. запускает MMDVMCal один раз на три секунды и убивает его, чтобы
   «разбудить» модем, после чего запускает по-настоящему на порту и
   скорости из `/etc/mmdvmhost [Modem]`.

Далее страница предлагает:

* **кнопки режимов** с индикаторами — `D-Star`, `DMR`, `YSF`, `P25`,
  `NXDN` — каждая запускает тест BER MMDVMCal для этого режима;
* **`Base Freq.`** (настроенная частота приёма), текущую **`Frequency`**,
  **`Offset`** с `-` и `+` и **`Step`** в `25`, `50` или `100` герц;
* **`Save Offset`**, которая *не* является командой MMDVMCal: она записывает
  `[Modem] RXOffset` в `/etc/mmdvmhost` (а также `TXOffset`, но только если
  такой ключ в файле уже есть);
* таблицу **показателей BER** с колонками `Current` и `Total` для
  `Frames`, `Bits`, `Errors`, `BER` и `Seconds`, с выбираемым интервалом
  обновления 1, 2, 3, 5, 10 или 30 секунд;
* график **`Bit Error Rate (BER)`** за последние 180 секунд.

**`Stop`** отправляет клавишу выхода MMDVMCal и закрывает сеанс; плата
печатает `Starting GoSpot Services...`, запускает всё, что держала, и
перезапускает MMDVMHost.

Помнить об остановке не обязательно. Если страница перестала опрашивать —
вы закрыли вкладку, браузер упал, ноутбук заснул — сеанс останавливается, а
MMDVMHost восстанавливается через 30 секунд
(`CALIBRATION_IDLE_TIMEOUT`). Есть и жёсткий предел — один час на сеанс
(`CALIBRATION_MAX_RUNTIME`), и восстановление выполняется после каждого
сеанса на случай, если сам помощник умер первым. Надпись `Finnished...` —
это собственное написание MMDVMCal, и она означает, что сеанс закончился.

Адрес с `-debug` (`/manage/#calibration-debug`) дополнительно показывает
необработанный вывод MMDVMCal.

---

## 9. Live Logs

![Live Logs: журнал MMDVMHost в реальном времени](screenshots/live-logs.png)

`/manage/#logs`. Показывает **сегодняшний журнал контроллера**, по мере
дописывания:

* `/var/log/gospot/MMDVM-<ГГГГ-ММ-ДД>.log` с контроллером MMDVMHost;
* `/var/log/gospot/dstarrepeaterd-<дата>.log` (или
  `DStarRepeater-<дата>.log`) с D-StarRepeater.

Дата — **UTC**, так Pi-Star всегда называл эти файлы: сразу после местной
полуночи «сегодняшний» файл ещё может называться вчерашней датой.

Панель начинает с текущего конца файла и показывает только то, что
дописано после открытия страницы, опрашивая раз в секунду. Автопрокрутка
работает только пока вы уже внизу, поэтому можно отлистать вверх и читать,
не будучи возвращённым обратно.

Ссылка `Download the log: here` отдаёт **весь** файл за сутки как
`GoSpot_<имя-узла>_MMDVM-<дата>.log`.

### Выбор другого журнала

Строка над окном выбирает, что в нём показано:

* **`Log:`** — источники из `LOG_SOURCES` в `gospot.conf`: дневные файлы
  радиослужб в `GOSPOT_LOG_DIR` (MMDVMHost, DMRGateway, YSFGateway,
  DGIdGateway, шлюзы P25/NXDN/M17/DAPNET/APRS, кросс-модовые утилиты,
  ircDDBGateway, DStarRepeater), журналы служб GoSpot (`gospot-panel`,
  `gospot-wizard`, `gospot-stage`, `gospot-hostfiles`, `gospot-watchdog`,
  `gospot-remote`) и постоянные журналы Update и прошивки модема. Источник
  без единого файла журнала показан неактивным с причиной (`no log files`);
  `no log today` (за сегодня журнала нет) и `stopped` (служба не запущена)
  выводятся рядом с именем.
* Если собственная конфигурация программы не даёт ей писать журнал, который
  GoSpot может прочитать, — `[Log] FileLevel=0` или уровня нет, либо
  `FilePath` не `GOSPOT_LOG_DIR`, — под выбором источника об этом сказано,
  например `YSFGateway: file logging is off ([Log] FileLevel=0), so it
  writes no log here.` `gospot doctor` сообщает то же как
  `radio logging WARN`. См.
  [TROUBLESHOOTING](TROUBLESHOOTING.ru.md#у-шлюза-нет-журнала).
* Выбор источника очищает окно и показывает **последние 64 КБ** его журнала
  (для службы — последние 200 записей journald), затем дочитывает его раз в
  секунду. Адрес становится `/manage/#logs-<id>` (например
  `#logs-dmrgateway`), поэтому закладка сразу открывает этот журнал; просто
  `/manage/#logs` — классическая страница, описанная выше.
* **`Day:`** (для дневных файлов) показывает другой день UTC, за который есть
  файл; первый пункт, `(today)`, следует за сегодняшним файлом и через
  полночь.
* **`Pause`** останавливает чтение до `Resume`; ничего не теряется, окно
  потом догоняет журнал.
* **`Filter:`** оставляет только строки с этим текстом (без учёта
  регистра); очистка поля возвращает все строки.
* Ссылка `Download the log: here` отдаёт выбранный источник и день:
  `GoSpot_<имя-узла>_<префикс>-<дата>.log` для файла, `<служба>-<дата>.log` с
  последними (до 10000) записями journald для службы.

Значения, похожие на секреты, заменяются на `<hidden>` и в окне, и в
скачанном файле: всё, что идёт после `Password`, `passwd`, `passphrase`,
`APIKey`/`api_key`, `AuthKey`, `Token`, `Secret`, `PSK`, `Authorization`
(вместе со схемой `Bearer`/`Basic`) или `credentials` со знаком `=` или `:`,
а также пароль в адресе вида `схема://пользователь:пароль@узел`. Файлы на
плате не меняются.

Браузер передаёт только id источника, день и позицию; всё остальное
(неизвестный id, путь вроде `../../etc/shadow`, день в будущем, старше 400
дней или не дата) плата отклоняет с `400`, не открывая файлов. Чтобы
добавить или изменить источник, поправьте `LOG_SOURCES` (формат описан
рядом) и перезапустите `gospot-wizard`.

Как читать журнал или следить за ним из скрипта — см.
[`/manage/api/livelog`](API.ru.md#get-manageapilivelog) в справочнике API.

---

## 10. Power

![Страница Power](screenshots/power.png)

`/manage/#power`. Две кнопки, `Reboot` и `Shutdown`, каждая за браузерным
`Are you sure?`. Команда планируется с задержкой в три секунды, чтобы
страница успела ответить.

* После `Reboot`:
  `Reboot command has been sent to your Pi, please wait up to 90 secs for it
  to reboot.` Страница отсчитывает 90 секунд и затем переходит на панель
  оператора.
* После `Shutdown`:
  `Shutdown command has been sent to your Pi, please wait 30 secs for it to
  fully shutdown before removing the power.` Дождитесь, пока погаснет
  зелёный индикатор активности, и только потом снимайте питание.

---

## 11. Update

![Страница Update, когда в репозитории есть более новый GoSpot: установленные и доступные версии над Start Update](screenshots/update-page.png)

`/manage/#update`. Одна кнопка, `Start Update`, без второго подтверждения —
достаточно одного щелчка, поэтому не нажимайте её, пока кто-то работает
через хотспот.

Выполняется, в этом порядке, с записью всего в
`/var/log/gospot/gospot_update.log`:

1. `HostFilesUpdate.sh` — обновляет списки хостов и базы ID в
   `/usr/local/etc`;
2. `apt-get update`;
3. `apt-get -y -o Dpkg::Options::=--force-confold upgrade` — так что ваши
   правки файлов конфигурации сохраняются.

Никакой дашборд из git не выкачивается, и перезагрузки не происходит.
Неудачная загрузка справочников записывается в журнал, но не прерывает
обновление пакетов.

**Здесь обновляется и сам GoSpot.** На Bookworm и Trixie пакет `gospot`
добавляет источник подписанного apt-репозитория GoSpot,
`/etc/apt/sources.list.d/gospot.sources` (см.
[INSTALL.ru.md](INSTALL.ru.md#источник-который-ведёт-пакет-gospot)), поэтому
шаг 3 вместе с обновлениями Raspberry Pi OS ставит новейшие `gospot` и
`gospot-radio` из релизов версий (`v0.12.1`, …) ветки `main`, —
`sudo apt update && sudo apt upgrade`
в консоли делает то же самое. Что это значит во время работы:

- `gospot.conf` и файлы конфигурации радиослужб сохраняются; новые
  настройки дописываются в `gospot.conf`.
- Обновление `gospot` перезапускает `gospot-panel`, `gospot-wizard` и
  `gospot-stage`: страница админки пропадает на несколько секунд. Само
  обновление продолжается в своём юните.
- Радиослужбы не перезапускаются: они работают на старых программах до
  своего перезапуска или перезагрузки платы.
- `apt-get upgrade` никогда не ставит новую зависимость; релиз, которому она
  нужна, откладывается (`kept back` в журнале) до
  `sudo apt install gospot gospot-radio` из консоли.
- Чтобы оставить GoSpot на текущей версии, удалите файл источника:
  следующие обновления пакета его не вернут, и эта страница будет обновлять
  только Raspberry Pi OS. На Trixie в репозитории своя сборка
  `gospot-radio` `…+trixie`; сборка для Bookworm туда никогда не ставится.

Работа идёт в транзиентном юните systemd, поэтому закрытие браузера её не
прерывает. Страница читает журнал раз в секунду, а заголовок меняется с
`Update Running` на `Update Finished`.

![Update Running на gospot3: хост-файлы, затем apt-get update скачивает репозиторий GoSpot](screenshots/update-running.jpg)

![Update Finished на gospot3: gospot и gospot-radio 0.12.9 распакованы и настроены вместе с пакетами Raspberry Pi OS](screenshots/update-finished.jpg)

Версия в правом верхнем углу — это версия панели, которая отдала страницу;
чтобы увидеть новую, обновите страницу после `Update Finished`. Запуск
второго обновления во время работы первого отклоняется. Рассчитывайте на
несколько минут; на медленной карте и при большом наборе пакетов — существенно больше.


### 11.1 Уведомление об обновлении

![Шапка админки с Update available: 0.12.9-1](screenshots/update-notice.png)

Когда в apt-репозитории GoSpot есть более новые `gospot` или `gospot-radio`,
чем стоят на плате, в шапке каждой страницы — панели оператора, главной
странице админки и остальных страницах админки — над заголовком появляется
небольшая жёлтая ссылка **`Update available: <версия>`**. На странице
оператора она ведёт на `/admin/update.php`, откуда попадаешь на эту страницу
(вход в админку как обычно); на страницах админки — на `/manage/#update`.
Пока плата обновлена, ничего не показывается. На самой этой странице над
`Start Update` есть таблица пакетов с версиями `Installed` и `Available`
(`(newer)` отмечает пакет, который надо обновить) под заголовком
`GoSpot update available: <версия>` или `GoSpot is up to date`. `gospot
status` тоже печатает строку `Update`.

![То же уведомление на экране телефона 390 px](screenshots/update-notice-mobile.png)

Как панель состояния это узнаёт:

1. Читает источник GoSpot `/etc/apt/sources.list.d/gospot.sources`
   (`APT_SOURCE_FILE`): выпуск, компонент и ключ `Signed-By`; архитектуру
   берёт у установленного `gospot`. Источник должен указывать на
   `APT_REPO_URL`.
2. Скачивает `dists/<выпуск>/InRelease` и проверяет подпись через `gpgv`
   (`GPGV_BIN`) этим ключом, затем скачивает `main/binary-<арх>/Packages` и
   сверяет его с SHA256 из `InRelease` — те же проверки, что делает `apt`.
   `apt-get update` не запускается, root не нужен.
3. Сравнивает самую новую версию из списка с установленной
   (`DPKG_STATUS_FILE`) по правилам версий Debian: кандидат CI вроде
   `0.12.8-1+ci.46` новее `0.12.8-1`, так что плате с кандидатом не
   предлагают «обновиться» до релиза, на котором он основан.

Проверку запускает открытая страница, не чаще одного раза в
`UPDATE_CHECK_INTERVAL` секунд (6 часов); страницы её не ждут, остальные
загрузки берут готовый результат. Установленные версии перечитываются при
каждом изменении базы dpkg, поэтому уведомление пропадает сразу после
обновления, без нового скачивания. Запросы несут только общий User-Agent
`GoSpot-update-check`. Неудачная проверка (нет сети, плохая подпись,
несовпадение контрольной суммы) уведомления не показывает и один раз
пишется в журнал `gospot-panel` как `update check: …`; повтор — через
интервал.

Проверка выключена при `UPDATE_CHECK_ENABLE=0`, пустом `APT_REPO_URL` или
без файла источника — то есть если вы удалили его, чтобы остаться на своей
версии GoSpot. После изменения этих настроек перезапустите `gospot-panel`.

---

## 12. Резервная копия и восстановление

![Страница Backup/Restore](screenshots/backup-restore.png)

`/manage/#backup`. Две половины: `Download Configuration` и
`Restore Configuration`.

**Download** отдаёт `GoSpot_Config_<имя-узла>_<ГГГГ-Мес-ДД>.zip`, в
котором:

`dhcpcd.conf` (только если в нём есть нераскомментированная строка
`static ip_address`), `wpa_supplicant.conf`, `ircddbgateway`, `mmdvmhost`,
`dstarrepeater`, `dapnetgateway`, `p25gateway`, `m17gateway`,
`ysfgateway`, `ysf2dmr`, `dgidgateway`, `nxdngateway`, `dmrgateway`,
`starnetserver`, `timeserver`, `gospot-remote`, `dstar-radio.mmdvmhost`,
`dstar-radio.dstarrepeater`, `hosts`, `hostname`, `bmapi.key`,
`dapnetapi.key`, `tgifapi.key`, `gospot-css.ini`, `RSSI.dat`.

Как и написано на странице: системные пароли и пароль дашборда в архив
**не** попадают, а настройки беспроводной сети **попадают**. У этого две
стороны: архив содержит ваш ключ Wi-Fi и ключи API BrandMeister, DAPNET и
TGIF в открытом виде. Относитесь к нему как к секрету.

**Restore** спрашивает `This will overwrite the current configuration with
the contents of <имя>. Continue?`, затем загружает архив (не больше 256 КБ,
4 МБ в распакованном виде). Плата принимает только участников из списка
выше и игнорирует всё остальное; архив, в котором нет ничего узнаваемого,
отвечает `ZIP contained no recognised GoSpot or Pi-Star config files.`

**Классические архивы Pi-Star тоже восстанавливаются.** В
`Pi-Star_Config_*.zip` имена совпадают, кроме двух, которые
переназначаются при загрузке: `pistar-remote` → `/etc/gospot-remote` и
`pistar-css.ini` → `/etc/gospot-css.ini`. Файл `config.php` из классического
архива читается только ради часового пояса — если такая зона есть на этой
плате, она применяется, и в выводе появляется
`Timezone set to <зона>.`

Если в архиве есть участник `dstar-radio.*`, **оба** маркера контроллера
сначала удаляются и записывается тот, что в архиве, — то есть контроллер
следует за архивом. После этого плата перезапускает `dstarrepeater`,
`ircddbgateway`, `timeserver`, `gospot-watchdog`, `gospot-remote`,
`ysfgateway`, `ysf2dmr`, `p25gateway`, `nxdngateway`, `m17gateway`,
`dapnetgateway`, `mobilegps`, `dmrgateway` и `mmdvmhost` и печатает:

```
Your .zip file was uploaded and unpacked (N files).
Writing new Config
Installed N file(s).
Starting Services.
Configuration restored.
```

Если что-то не удалось на полпути, плата возвращает все файлы на место,
перезапускает службы снова и сообщает
`Restore failed; previous configuration restored.`

Профили конфигурации ([§4.17](#417-профили)) в архив не входят;
экспортируйте их со страницы Profiles.

---

## 13. Экран на стену /kiosk

![/kiosk при 1280×720](screenshots/kiosk.png)

`http://<host>:8789/kiosk` — полноэкранный тёмный экран входящих вызовов
только для чтения, предназначенный для монитора или телевизора рядом с
хотспотом. Его отдаёт **только** операторский порт (у админ-службы его нет),
и он действительно только для чтения: нажимать на нём нечего.

### 13.1 Что показывает

**Верхняя полоса.** Позывной вашей станции слева с «чипом» частот
(`TX … · RX …` либо одна частота на симплексном узле); справа — «чип»
соединения (`● Live`, `● Connecting` или `● Connection lost`) и настенные
часы.

**Карточка в середине**, одна из четырёх:

* **В эфире** — метка `ON AIR · RF` или `ON AIR · Network` (с
  `· +N more`, когда вызовов несколько), позывной очень крупно (с суффиксом
  D-Star как `/B`), имя оператора под ним и сетка фактов: `Target` с
  разговорной группой и её названием строкой ниже, `Mode` (с отдельным
  `TS1`/`TS2` для DMR) и `Duration`, растущая как `м:сс` или `ч:мм:сс`.
  Карточка **зелёная для RF-вызова** и **красная для сетевого** — те же два
  цвета, что использует классическая ячейка TRX. Счётчик идёт по часам
  платы, поэтому неверные часы на телевизоре его не искажают.
* **Ожидание** — `Listening` зелёным (или `Modem offline` серым), затем
  одно из `Last call just now` / `Last call 42 s ago` /
  `Last call 7 min ago` / `Last call 2 h 5 min ago`, либо
  `No calls in the last 24 hours`, либо `Call history unavailable`. Ниже —
  последний вызов в три строки: `Last caller` (позывной и имя), `Target`
  (группа и её название) и либо `RF`, либо `Network` с длительностью,
  «чипом» качества и уровнем сигнала. **Именно здесь видны BER и сигнал для
  RF-вызова** — они становятся известны только после окончания передачи: в
  RF-строке «чип» — это BER, а курсивом рядом показание S-метра
  (`S9+10dB (-83)`); в сетевой строке «чип» — `потери · BER`, а сигнала
  нет. Цвет «чипа» — зелёный, янтарный или красный по худшему из двух
  измерений.
* **Связь потеряна** — янтарным: `Connection lost`, затем
  `No reply from the hotspot for <время>. Retrying every second; the list
  below is the last one received.`
* **`Connecting…`** — до первого ответа.

**Список ниже**: последние **10** вызовов, сетевые и RF, без текущего
вызова, чтобы он не дублировался. Колонки: время, позывной, имя, название
группы, группа, режим (с маленькой зелёной меткой `RF` или тусклой `Net`),
длительность и «чип» качества. Текст режима окрашен в классические цвета
режимов. При полном отсутствии истории написано `No calls heard yet`; в
состоянии потери связи весь список тускнеет.

### 13.2 Откуда берутся имена

Из двух наборов данных в `/usr/local/etc`, которые поддерживают в
актуальном состоянии таймеры справочников (§14.2):

* **`DMRIds.dat`** — имена операторов. Читается точно так же, как его читает
  собственная база пользователей MMDVMHost, включая необязательную строку
  заголовка с названиями колонок (`RADIO_ID`, `CALLSIGN`, `FIRST_NAME`,
  `LAST_NAME`, …). Имя в строке — это имя плюс фамилия, если в файле есть
  такая колонка. Поиск идёт сначала по DMR ID, затем по позывному. Файл
  большой, поэтому разбирается **в фоне**: первые несколько секунд после
  перезапуска или после замены файла имена будут пустыми, а потом появятся.
* **`TGList_BM.txt`**, **`TGList_P25.txt`**, **`TGList_NXDN.txt`** —
  названия разговорных групп, в формате `Dest ID;Option;Name;Description`.
  Для DMR приватный вызов человеку подхватывается из базы операторов,
  поэтому приватный вызов показывает имя, а не просто номер.

Эти имена передаются в JSON дашборда как поля `name` и `targetName` и
используются только kiosk; классические таблицы их игнорируют.

### 13.3 Как запустить на телевизоре

Направьте браузер телевизора на `http://<host>:8789/kiosk` и включите в
браузере полноэкранный или kiosk-режим. Больше странице ничего не нужно:

* она заполняет окно и никогда не прокручивается, в 1920×1080, 1280×720 и
  портретном 1080×1920;
* она сама скрывает курсор мыши, поэтому отдельная утилита для этого не
  нужна;
* она использует только системные шрифты и ничего не загружает из
  интернета;
* в ней нет подсказок по наведению, поэтому всё читается без мыши;
* она опрашивает раз в секунду и **полностью прекращает опрос, пока вкладка
  скрыта**, корректно возобновляя работу — переключение вкладок никогда не
  даёт ложного `Connection lost`;
* если дашборд обновили под ней, страница замечает новую версию и
  перезагружает себя.

Её акцентные цвета (`--accent`, цвет текста и тени) — это значения
`[Background] Banners`, `[Text] Banners` и `[Text] BannersDrop` из
**Expert → CSS Tool**; остальная палитра — фиксированная тёмная.

---

## 14. Радиослужбы

### 14.1 Они поставляются выключенными

Пакет `gospot-radio` устанавливает все радиоюниты, но **не включает ни
одного** — включаются только таймеры справочников. Это сделано намеренно:
свежая плата не должна начинать передавать на конфигурации по умолчанию.
Пакет дашборда, напротив, включает и запускает свои три юнита
(`gospot-panel`, `gospot-wizard`, `gospot-stage`), поэтому веб-интерфейс
доступен сразу.

В самом дашборде **нет кнопок запуска, остановки и включения**. Переходы
состояния служб, которые он может вызвать, — это перезапуски как побочный
эффект сохранения, страница Power, удержание на время калибровки и одно
включение: первый Apply в Configuration, после которого включён режим
MMDVMHost и выбран Radio/Modem Type, включает `mmdvmhost.service` и
`gospot-watchdog.service` (issue #30) — классический образ Pi-Star запускает
оба при загрузке. `mmdvmhost.service` тянет за собой все юниты шлюзов, а
условие запуска каждого шлюза решает, работать ли ему, поэтому включать нужно
только контроллер. Замаскированный или уже включённый юнит не трогается.
Остальное делается по SSH:

```sh
sudo systemctl enable --now mmdvmhost.service
sudo systemctl enable --now dmrgateway.service        # DMR через DMRGateway
sudo systemctl enable --now ysfgateway.service        # YSF
sudo systemctl enable --now p25gateway.service        # P25
sudo systemctl enable --now nxdngateway.service       # NXDN
sudo systemctl enable --now m17gateway.service        # M17
sudo systemctl enable --now dapnetgateway.service     # POCSAG / DAPNET
sudo systemctl enable --now ircddbgateway.service     # D-Star
sudo systemctl enable --now timeserver.service        # объявления времени D-Star
sudo systemctl enable --now gospot-watchdog.service   # следит, чтобы всё работало
```

Полный набор, который устанавливает пакет: `mmdvmhost`, `dmrgateway`,
`ysfgateway`, `ysfparrot`, `p25gateway`, `p25parrot`, `nxdngateway`,
`nxdnparrot`, `nxdn2dmr`, `dapnetgateway`, `m17gateway`, `dgidgateway`,
`aprsgateway`, `ysf2dmr`, `ysf2nxdn`, `ysf2p25`, `dmr2ysf`, `dmr2nxdn`,
`mobilegps`, `ircddbgateway`, `timeserver`, `timercontrol`,
`dstarrepeater`, а также `gospot-watchdog` и `gospot-remote` — все
`.service`.

Сначала настройте режим в Configuration, и только потом включайте службу.
Некоторые обработчики служб отказываются запускаться, пока в конфигурации
остаётся значение по умолчанию — см. руководство по устранению
неисправностей.

**Как работают юниты.** MMDVMHost работает на переднем плане своего юнита
(`Type=exec`): `gospot-radio-foreground` запускает его на копии
`/etc/mmdvmhost` в `/run/gospot-radio/mmdvmhost/` с `[General] Daemon=0` (и
`[Log] DisplayLevel=0`, который режим демона тоже включает), поэтому
MMDVMHost, упавший при запуске, — это **failed**-юнит, и `Restart=on-failure`
перезапускает его каждые 5 секунд. Права root он сохраняет в обоих режимах
(сборка GoSpot с драйверами дисплеев их никогда не сбрасывает). Шлюзы
по-прежнему уходят в фон по своему `Daemon=1` (`Type=forking`, root они
сбрасывают сами, на `mmdvm`); через секунду после запуска
`gospot-radio-alive` проверяет, что демон жив, поэтому шлюз, упавший сразу,
тоже проваливает запуск, а не получает от systemd «Deactivated successfully».
`mmdvmhost.service` не запускается, пока `[Modem] UARTPort` пуст (Radio/Modem
Type не выбран): в его журнале `mmdvmhost: not started: [Modem] UARTPort is
empty: choose the Radio/Modem Type ...`.

### 14.2 Таймеры справочников

Два таймера справочников — единственные юниты, которые пакет радиочасти
включает при установке. Оба запускают `gospot-hostfiles.service`, то есть
однократный `/usr/local/sbin/HostFilesUpdate.sh`. Суточный,
`gospot-hostfiles.timer`:

```ini
OnBootSec=10min
OnCalendar=daily
RandomizedDelaySec=2h
Persistent=true
```

То есть: раз в сутки со случайной задержкой до двух часов (чтобы размазать
нагрузку на сайт справочников), с догоном прогона, пропущенного пока плата
была выключена; случайная задержка действует и на прогон после загрузки,
поэтому он приходит через 10 минут — примерно 2 часа после неё.

Отсутствующие справочники его не ждут. `gospot-hostfiles-missing.timer`
срабатывает через минуту после каждой загрузки, без случайной задержки, и
запускает `gospot-hostfiles-missing.service`. Этот юнит что-то делает,
только пока в `/usr/local/etc` нет `DMRIds.dat` или `DMR_Hosts.txt` (только
что записанный образ, неудачная первая загрузка): он запускает
`gospot-hostfiles.service` и, пока тот завершается ошибкой (сети ещё нет,
сайт недоступен), повторяет попытку каждые `HOSTFILES_MIN_INTERVAL` секунд
(по умолчанию 10 минут, но не чаще раза в минуту) около шести часов. Его же запускает установка
или обновление `gospot-radio`. Если файлы на месте, он пропускается, а
прогон в пределах `HOSTFILES_MIN_INTERVAL` после последней полной проверки
сайт не трогает, так что лишних загрузок не бывает.

```sh
systemctl list-timers 'gospot-hostfiles*' --all --no-pager
```

`HostFilesUpdate.sh` скачивает файлы в `/usr/local/etc`, сохраняя по одной предыдущей копии
каждого как `<файл>.1`:

* списки серверов — `DMR_Hosts.txt`, `YSFHosts.txt`, `FCSHosts.txt`,
  `P25Hosts.txt`, `NXDNHosts.txt`, `M17Hosts.txt`, `XLXHosts.txt`,
  `DCS_Hosts.txt`, `DExtra_Hosts.txt`, `DPlus_Hosts.txt`, `APRSHosts.txt`;
* базы позывных — `DMRIds.dat`, `NXDN.csv`;
* списки групп — `TGList_BM.txt`, `TGList_P25.txt`, `TGList_NXDN.txt`,
  `TGList_YSF.txt`;
* данные Nextion — `nextionGroups.txt`, `nextionUsers.csv`.

Это те самые файлы, которые стоят за каждым списком хостов на страницах
Configuration и менеджеров соединений, а также за именами операторов и
групп на kiosk. Если на момент срабатывания таймера у платы нет
IP-адреса, скрипт просто выходит, ничего не трогая.

Страница **Update** запускает тот же самый скрипт, поэтому ждать таймер не
обязательно.

### 14.3 Watchdog

`gospot-watchdog.service` — порт watchdog из Pi-Star на Python 3. Через
девяносто секунд после старта и затем каждые пять минут он:

* перезапускает любой настроенный радиопроцесс, который не работает,
  останавливая и запуская его юнит, — но только юнит, которому положено
  работать: сначала он спрашивает собственное условие запуска юнитов
  (`gospot-radio-condition`), и юнит, которому оно отказывает (режим или
  сеть выключены, другой контроллер, не установлен, конфигурация с
  заглушкой), не трогается, а причина пишется в журнал сторожа один раз на
  изменение (`... is not meant to run (<причина>); leaving it alone`). До
  0.12.6 такие юниты «перезапускались» каждые пять минут (issue #29). Если
  файла условия нет или он не принадлежит root, перезапускается каждый
  пропавший процесс, как раньше;
* перезапускает DStarRepeater после отказа DVAP (`Bad DVAP header`,
  `Cannot open the D-Star modem`) или переполнения буфера
  (`No space to write`) в последних пяти минутах его журнала;
* перезапускает `gospot-remote`, когда он включён, но не работает;
* **чистит том журналов, когда `/var/log` заполнен больше чем на 90 %**:
  удаляет ротированные `*.1` и `*.1.gz`, файлы `*.log` в
  `/var/log/gospot` и файлы `*.gz` где угодно под `/var/log` старше суток,
  обрезает сегодняшний журнал контроллера до последних 500 строк и
  перезапускает контроллер.

### 14.4 Дистанционное управление по эфиру

`gospot-remote.service`, когда в `/etc/gospot-remote` стоит
`[enable] enabled=true`, следит в радиожурналах за командами от позывного
из секции `[keeper]` и выполняет их: `svckill` (остановить контроллер и
watchdog), `svcrestart`, `reboot`, `shutdown` и `hostfiles` (запустить
обновление справочников). По D-Star он также отвечает на `getip`,
`wifissid`, `wifirssi` и `8Ball` медленным текстом. Команды адресуются как
разговорная группа или ID DMR, группа P25, поле `UR` в D-Star или комната
YSF — настраивается в этом файле по режимам. Правьте его в
**Expert → Full Edit → GoSpot-Remote**.

---

## 15. Метрики (Prometheus и Grafana)

GoSpot умеет отдавать своё состояние в [Prometheus](https://prometheus.io/):
здоровье узла, ячейки Modes и Network Status, монитор сетевого статуса, число
и длительность вызовов, радиоюниты. **По умолчанию выключено**: при
`METRICS_ENABLE=0` эндпоинта `/metrics` нет вообще (`404`) и ничего не
собирается.

### 15.1 Как включить

```sh
sudo sed -i 's/^METRICS_ENABLE=.*/METRICS_ENABLE=1/' /etc/gospot/gospot.conf
sudo systemctl restart gospot-panel
curl -s http://127.0.0.1:8787/metrics | head
```

`METRICS_LISTEN` задаёт, где отдаётся `/metrics`:

* `panel` (по умолчанию) — на самой панели состояния,
  `http://<PANEL_LISTEN_ADDRESS>:PANEL_PORT/metrics`. Метрики следуют за
  адресом панели, а он по умолчанию `127.0.0.1`: опрашивать их может только
  сама плата, пока панель не открыта (`PANEL_LISTEN_ADDRESS=0.0.0.0`).
* `[IP]:порт`, например `0.0.0.0:9101`, `:9101` (все интерфейсы) или
  `127.0.0.1:9101`, — отдельный слушатель в `gospot-panel`, который отдаёт
  только `/metrics`, на своём адресе независимо от `PANEL_LISTEN_ADDRESS`;
  порт панели тогда отвечает `404`. Порт должен отличаться от `PANEL_PORT`,
  `MANAGEMENT_PORT` и `OPERATOR_PORT`; иначе `gospot-panel` не запустится и
  назовёт ключ в журнале.

Для Prometheus на другой машине выберите одно из двух:

```sh
# В сеть только /metrics (порт 9101), панель остаётся на loopback:
sudo sed -i 's/^METRICS_LISTEN=.*/METRICS_LISTEN=0.0.0.0:9101/' /etc/gospot/gospot.conf
# или вся панель состояния вместе с /metrics на 8787, как раньше:
sudo sed -i 's/^PANEL_LISTEN_ADDRESS=.*/PANEL_LISTEN_ADDRESS=0.0.0.0/' /etc/gospot/gospot.conf
sudo systemctl restart gospot-panel
```

Первый вариант не открывает ничего, кроме метрик; второй открывает без входа
ещё и `/api/dashboard`, `/api/status` и страницу состояния (`/`).

Порт оператора (8789) `/metrics` не отдаёт и не проксирует никогда. Пароля у
эндпоинта нет: он только читает и не содержит секретов — ни паролей, ни
ключей, ни адресов, ни услышанных позывных; в метках — имена режимов,
источников и юнитов, версия GoSpot, имя узла и контроллер. Опрашивайте его из
доверенной сети или привяжите к `127.0.0.1` и ходите через SSH-туннель.

Опрос почти ничего не стоит: документ пересобирается не чаще раза в секунду,
часть дашборда — тот же снимок (500 мс), что отдаёт `/api/dashboard`, а опрос
узла и единственный `systemctl show` для всех радиоюнитов выполняются не чаще
раза в 5 секунд. Вызовы считает обработчик журналов, когда приходит запись о
конце вызова, — по одному разу на вызов, а не при опросе.

### 15.2 Метрики

| Метрика | Тип | Метки | Значение |
| --- | --- | --- | --- |
| `gospot_info` | gauge | `version`, `hostname`, `controller` | Всегда 1; сведения — в метках |
| `gospot_heard_ready` | gauge | | 1, когда журналы радио (`RADIO_LOG_SOURCE`) читаются |
| `gospot_update_available` | gauge | `package`, `installed`, `available` | После успешной проверки обновлений ([раздел 11.1](#111-уведомление-об-обновлении)): 1, когда в apt-репозитории GoSpot есть более новая версия пакета |
| `gospot_cpu_temperature_celsius` | gauge | | Температура процессора (`thermal_zone0`) |
| `gospot_load1`, `gospot_load5`, `gospot_load15` | gauge | | Средняя загрузка |
| `gospot_memory_total_bytes`, `gospot_memory_available_bytes` | gauge | | Память (`MemAvailable`) |
| `gospot_root_disk_total_bytes`, `gospot_root_disk_available_bytes` | gauge | | Корневая ФС, место, доступное пользователям |
| `gospot_uptime_seconds` | gauge | | Время с загрузки |
| `gospot_mode_enabled` | gauge | `mode` | 1, если режим включён в MMDVMHost (ячейка Modes не серая) |
| `gospot_network_state` | gauge | `mode` | Ячейка Network Status: 0 выкл. (серая), 1 норма (зелёная), 2 жёлтая (не удался вход на мастер DMR), 3 красная (шлюз не запущен) — правила раздела 2.4 |
| `gospot_monitor_active` | gauge | | 1, когда монитор сетевого статуса работает и его состояние свежее |
| `gospot_monitor_down` | gauge | `mode` | 1, когда монитор считает режим упавшим |
| `gospot_monitor_restarts` | gauge | `mode` | Перезапуски монитором за `MONITOR_RESTART_WINDOW`; уменьшается, когда перезапуски выходят из окна, поэтому это не счётчик |
| `gospot_calls_total` | counter | `mode`, `source` | Завершённые вызовы с запуска `gospot-panel`; `source` — `RF` или `Net` |
| `gospot_call_duration_seconds` | histogram | `mode`, `source` | Длительность завершённых вызовов, у которых она есть (корзины от 1 до 300 с) |
| `gospot_call_last_ber_percent` | gauge | `mode`, `source` | BER последнего завершённого вызова |
| `gospot_call_last_loss_percent` | gauge | `mode` | Потери пакетов последнего сетевого вызова |
| `gospot_call_last_rssi_dbm` | gauge | `mode` | RSSI последнего вызова по RF |
| `gospot_call_last_timestamp_seconds` | gauge | `mode`, `source` | Начало последнего завершённого вызова (Unix-время) |
| `gospot_unit_active` | gauge | `unit` | 1, если радиоюнит активен; установленные юниты из списков `WATCHDOG_*_PROCESSES` |
| `gospot_unit_restarts_total` | counter | `unit` | `NRestarts` systemd: автоматические перезапуски юнита; сбрасывается при ручном запуске юнита |

Режимы: `D-Star`, `DMR`, `YSF`, `P25`, `NXDN`, `M17`, `FM` и `POCSAG`; у
`gospot_network_state` есть и ячейки кросс-режимов (`DMR2YSF`, `YSF2DMR` и
другие). С контроллером DStarRepeater рядов по режимам нет — как нет и
панелей Modes и Network Status. Метрики последнего вызова берутся из тех же
строк, что Gateway Activity. Вызовы, закончившиеся до запуска `gospot-panel`,
не считаются, так что перезапуск обнуляет счётчики, а Prometheus учитывает
сброс в `rate()` и `increase()`.

### 15.3 Prometheus

```yaml
scrape_configs:
  - job_name: gospot
    scrape_interval: 15s
    static_configs:
      - targets: ['192.168.1.50:9101']   # плата: METRICS_LISTEN или PANEL_PORT при открытом PANEL_LISTEN_ADDRESS
        labels:
          board: gospot
```

Несколько запросов:

```promql
# Режимы, у которых Network Status сейчас жёлтый или красный
gospot_network_state >= 2

# Режимы, которые монитор считает упавшими
gospot_monitor_down == 1

# Перезапуски радиоюнитов systemd за последний час
increase(gospot_unit_restarts_total[1h]) > 0

# Наибольшее число перезапусков монитором по режимам за последний час
max_over_time(gospot_monitor_restarts[1h])

# Вызовы по режимам за последний час
sum by (mode) (increase(gospot_calls_total[1h]))

# Медианная длительность вызова по режимам за последний час
histogram_quantile(0.5, sum by (le, mode) (rate(gospot_call_duration_seconds_bucket[1h])))

# Горячий процессор, почти полный корневой диск
gospot_cpu_temperature_celsius > 70
gospot_root_disk_available_bytes / gospot_root_disk_total_bytes < 0.1
```

Правило оповещения для режима, который остаётся красным:

```yaml
groups:
  - name: gospot
    rules:
      - alert: GoSpotNetworkDown
        expr: gospot_network_state == 3
        for: 5m
        annotations:
          summary: '{{ $labels.mode }} network is red on {{ $labels.instance }}'
```

### 15.4 Grafana

[`docs/grafana/gospot.json`](grafana/gospot.json) — небольшая панель:
температура, загрузка, память, диск, время работы и версия; Network Status
как шкала состояний (серый, зелёный, жёлтый, красный); вызовы за 5 минут по
режимам и источникам; медиана и 90-й процентиль длительности вызова;
последние BER, RSSI и потери пакетов; перезапуски монитором и systemd;
радиоюниты как шкала состояний. В Grafana: **Dashboards → New → Import**,
загрузите файл и выберите источник данных Prometheus. Переключатель
**Board** вверху выбирает одну или несколько плат по метке `instance`.

## 16. Командная строка (`gospot`)

`gospot` делает из оболочки на плате то же, что и страницы. Это клиент тех же
слушателей: он читает панель состояния на `127.0.0.1:PANEL_PORT` без входа и
отправляет каждое изменение через HTTPS API управления на
`127.0.0.1:MANAGEMENT_PORT`, поэтому изменение, сделанное через `gospot`,
проверяется, записывается, сопровождается перезапуском и откатывается точно
так же, как то же изменение на странице.

```sh
gospot status                         # любой пользователь
gospot heard -f
gospot doctor
sudo gospot config set dmrColorCode=7 # изменения — через sudo (файл пароля администратора доступен только root)
sudo gospot expert set mmdvmhost DMR ColorCode=5
sudo gospot keys set bm key apikey < bm-key.txt   # секреты из stdin, никогда в аргументах
sudo gospot power reboot --yes
```

У каждой команды есть `--json`; коды завершения: `0` — успех, `1` — ошибка,
`2` — неверное использование. Полный справочник, команды, для которых пока
нет маршрута API (`service start|stop|restart`), и то, как CLI проверяется, —
в [CLI.ru.md](CLI.ru.md).
