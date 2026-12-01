<p align="center">
  <img src="docs/brand/icon.svg" alt="Логотип GoSpot" width="128" height="128">
</p>

<h1 align="center">GoSpot</h1>

<p align="center">
  <b>Панель и радиостек цифрового голосового хотспота на Raspberry Pi —<br>
  раскладка файлов совместима с Pi-Star, PHP в системе нет.</b>
</p>

<p align="center">
  <a href="https://github.com/shaposhnikoff/gospot-radio/actions/workflows/deb-release.yml"><img src="https://img.shields.io/github/actions/workflow/status/shaposhnikoff/gospot-radio/deb-release.yml?branch=main&amp;label=build" alt="Состояние сборки"></a>
  <a href="https://github.com/shaposhnikoff/gospot-radio/releases/latest"><img src="https://img.shields.io/github/v/release/shaposhnikoff/gospot-radio?label=release" alt="Последний релиз"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPL--2.0--or--later-blue" alt="Лицензия: GPL-2.0-or-later"></a>
  <a href="docs/INSTALL.ru.md"><img src="https://img.shields.io/badge/platform-Raspberry%20Pi%20%C2%B7%20armhf%20%C2%B7%20Debian%20bookworm%2Ftrixie-c51a4a" alt="Платформа: Raspberry Pi, armhf, Debian bookworm/trixie"></a>
  <a href="https://shaposhnikoff.github.io/gospot-repo/"><img src="https://img.shields.io/website?url=https%3A%2F%2Fshaposhnikoff.github.io%2Fgospot-repo%2F&amp;label=apt%20repo" alt="apt-репозиторий"></a>
  <a href="https://github.com/shaposhnikoff/gospot-radio/discussions"><img src="https://img.shields.io/github/discussions/shaposhnikoff/gospot-radio?label=discussions" alt="Обсуждения"></a>
</p>

<p align="center">
  <a href="README.md">EN</a> | <b>RU</b> | <a href="README.ua.md">UA</a>
  &nbsp;·&nbsp; <a href="docs/INSTALL.ru.md">Установка</a>
  &nbsp;·&nbsp; <a href="https://github.com/shaposhnikoff/gospot-radio/wiki">Wiki</a>
  &nbsp;·&nbsp; <a href="https://github.com/shaposhnikoff/gospot-radio/discussions">Обсуждения</a>
  &nbsp;·&nbsp; <a href="https://github.com/shaposhnikoff/gospot-radio/releases">Релизы</a>
  &nbsp;·&nbsp; <a href="CHANGELOG.ru.md">Изменения</a>
  &nbsp;·&nbsp; <a href="https://www.youtube.com/watch?v=z1854eLqS9U">Видео</a>
</p>

![Панель оператора GoSpot на живой плате](docs/screenshots/dashboard.png)

<p align="center">
  <a href="https://www.youtube.com/watch?v=z1854eLqS9U"><img src="https://img.youtube.com/vi/z1854eLqS9U/maxresdefault.jpg" alt="Видеообзор GoSpot на YouTube" width="560"></a><br>
  <sub>▶ <a href="https://www.youtube.com/watch?v=z1854eLqS9U">Видеообзор на 3 минуты</a> (на английском, с субтитрами): панель оператора, /kiosk, администрирование, профили, CLI <code>gospot</code>, установка</sub>
</p>

## Почему GoSpot

- **Быстро и легко.** Один бинарник на Go отдаёт операторскую панель,
  админку и API; интерфейс — заранее собранный бандл Svelte. Ни PHP, ни
  PHP-FPM, ни nginx — на каждой загрузке страницы ничего не интерпретируется.
- **Совместимость с Pi-Star.** Те же файлы конфигурации радиочасти на тех же
  местах: готовая настройка продолжает работать, классическая резервная копия
  восстанавливается.
- **Безопасная запись.** Каждое изменение проверяется, сверяется с ревизией
  формы и откатывается, если служба не поднялась.
- **По-дебиановски.** Два пакета из подписанного
  [apt-репозитория](https://shaposhnikoff.github.io/gospot-repo/) для Bookworm
  и Trixie, обновление через `apt` и готовый образ Raspberry Pi OS Trixie,
  приложенный к каждому релизу.
- **Автоматизируется.** Командная строка `gospot` делает то же, что и
  страницы, с `--json`, поверх описанного [HTTP API](docs/API.ru.md).
- **Проверено.** Юнит-тесты, 20 сценариев в браузере с настоящим бэкендом,
  87 офлайн-проверок образа и 24 проверки загруженной системы.

## Содержание

- [Состояние](#состояние) · [Журнал изменений](CHANGELOG.ru.md)
- [Что такое GoSpot](#что-такое-gospot) · [Чем GoSpot не является](#чем-gospot-не-является)
  · [Совместимость с Pi-Star](#совместимость-с-pi-star)
- [Что уже работает](#что-уже-работает) · [Поддерживаемое оборудование и ОС](#поддерживаемое-оборудование-и-ос)
  · [Быстрый старт](#быстрый-старт)
- [Структура репозитория](#структура-репозитория) · [Как это проверено](#как-это-проверено)
- [Поддержка и участие](#поддержка-и-участие) ·
  [Лицензии и авторство](#лицензии-и-авторство) · [Что запланировано](#что-запланировано)
  · [Семейство GoSpot](#семейство-gospot)

## Состояние

- **Последняя версия:** GoSpot 0.12.7 (2026-11-28),
  <https://github.com/shaposhnikoff/gospot-radio/releases/latest>. Каждая
  версия — релиз `v<major>.<minor>.<patch>` с обоими пакетами, `SHA256SUMS`
  и описанием на английском и русском; что изменилось в каждой, — в
  [журнале изменений](CHANGELOG.ru.md), включая то, что уже влито в `main`,
  но ещё не выпущено.
- **Образ ОС:** CI собирает образ Raspberry Pi OS Lite Trixie armhf из
  собственных пакетов каждого релиза, проверяет его (87 офлайн-проверок,
  24 проверки загруженной системы) и прикладывает к релизу, начиная с
  0.12.3: `gospot-trixie-armhf-<версия>.img.xz` в *Assets*
  [последнего релиза](https://github.com/shaposhnikoff/gospot-radio/releases/latest).
- **apt-репозиторий:** оба пакета в выпусках `bookworm` и `trixie`; плата
  получает новые релизы через `apt upgrade` или страницу **Update**.
- **Радиопрограммы:** с 0.12.7 собираются из закреплённых исходников
  апстрима (`RADIO_SRC_*` в [`gospot.conf`](dashboard/gospot.conf)) на тех
  ревизиях, из которых были прежние сборки, поэтому форматы конфигураций и
  строки журналов не изменились. Конфигурации радиочасти по умолчанию — это
  конфигурации самих программ из апстрима на тех же ревизиях с коротким
  overlay GoSpot ([`radio/defaults`](radio/defaults),
  [#35](https://github.com/shaposhnikoff/gospot-radio/issues/35)). Из деревьев
  Pi-Star пока берутся только вещи без другого первоисточника: инструменты
  `sbin`, `platformDetect.sh` и прошивки модемов, которые при сборке пакета
  переименовываются под раскладку GoSpot.
- **Новая плата:** Configuration сразу показывает MMDVMHost Configuration;
  сначала выберите **Radio/Modem Type**, затем режимы и нажмите *Apply
  Changes* — см. [первую настройку](docs/INSTALL.ru.md#первая-настройка).
- **В работе:** ход и результат Apply в Configuration
  ([#33](https://github.com/shaposhnikoff/gospot-radio/issues/33)) и поле
  Hotspot Security в DMR
  ([#32](https://github.com/shaposhnikoff/gospot-radio/issues/32)); остальной
  бэклог — в разделе [Что запланировано](#что-запланировано).

## Что такое GoSpot

- **Бэкенд на Go** ([`panel/`](panel)): панель, HTTPS-админка и все записи в
  конфигурацию, плюс небольшой набор ограниченных root-помощников на Python и
  bash ([`panel/helper/gospot-*`](panel/helper)).
- **Интерфейс на Svelte 5 и TypeScript**
  ([`dashboard/src`](dashboard/src)): та же разметка, те же цвета
  и то же поведение, что у классической панели Pi-Star.
- **Радиопакет** ([`radio/`](radio)): MMDVMHost, DMRGateway, шлюзы
  YSF/P25/NXDN/M17/DAPNET/DGId/APRS, межрежимные мосты, демоны D-Star,
  MMDVMCal и обработчики служб — всё в раскладке Pi-Star; радиопрограммы и
  их конфигурации по умолчанию взяты из закреплённых исходников апстрима (из
  деревьев Pi-Star пока берутся только инструменты `sbin`, `platformDetect.sh`
  и прошивки модемов).
- **Образ Raspberry Pi OS Trixie (Debian 13) armhf** ([`image/`](image)):
  пакеты ставятся внутри образа штатно, через `apt`, а не копированием файлов.

На выходе два пакета Debian: `gospot` (панель) и `gospot-radio` (радиослужбы),
архитектура armhf (текущая версия — в [релизах](https://github.com/shaposhnikoff/gospot-radio/releases)). Службы: `gospot-panel` (сборщик данных,
внутренний, порт 8787), `gospot-wizard` (HTTPS-админка, 8788) и `gospot-stage`
(операторская панель, 8789). Радиоюниты ставятся **выключенными**; первый
Apply в Configuration с выбранным Radio/Modem Type и включённым режимом
включает MMDVMHost и сторожа, либо оператор включает их вручную.

## Чем GoSpot не является

- **Это не PHP.** PHP нет ни в исходниках, ни в пакетах, ни во время работы:
  ни PHP-FPM, ни nginx, ни `/var/www/dashboard`. Ничего не проксируется в
  старую панель и не открывается в iframe.
- **Это не Pi-Star.** Имя продукта, имена пакетов, служебные учётные записи и
  пути `gospot-*` — собственные. Проект Pi-Star не поддерживает GoSpot и не
  имеет к нему отношения.
- **Это не форк интерфейса Pi-Star.** Панель написана заново на Svelte и Go;
  классическая панель служила только эталоном поведения.

## Совместимость с Pi-Star

**Раскладка системы совместима**: конфигурации без суффикса `.ini`
(`/etc/mmdvmhost`, `/etc/dmrgateway`, `/etc/ysfgateway`, …), бинарники в
`/usr/local/bin`, скрипты в `/usr/local/sbin`, справочники и базы позывных в
`/usr/local/etc`, маркеры контроллера `/etc/dstar-radio.*`. GoSpot читает и
пишет те же самые файлы, что и оригинал, поэтому готовая настройка радиочасти
продолжает работать. **Классические резервные копии тоже совместимы**:
Backup/Restore принимает классический архив `Pi-Star_Config_*.zip` и
переименовывает те файлы, которые надо (`pistar-remote` → `gospot-remote`,
`pistar-css.ini` → `gospot-css.ini`).

**Имена несовместимы намеренно**: пакеты — `gospot` и `gospot-radio`, файл
настроек — `/etc/gospot/gospot.conf`, журналы — в `/var/log/gospot`.
Обновления «на месте» с платы Pi-Star нет: запишите образ или поставьте
пакеты на чистую систему и восстановите классическую резервную копию — см.
[docs/INSTALL.ru.md](docs/INSTALL.ru.md).

## Что уже работает

**Операторская панель** — `http://<плата>:8789/`, без входа:

- Классическая главная страница: состояние узла и модема, частоты RX/TX,
  включённые режимы MMDVMHost, состояние сетей, Last Heard и Local RF
  Activity, сообщения POCSAG, а при контроллере DStarRepeater — панели D-Star
  (настройки шлюза, активные линки рефлекторов, соединения CCS, группы
  StarNet).
- **Менеджер BrandMeister**: подписки TS1/TS2, статические группы, сброс
  динамических, завершение QSO (нужен ключ API BM); **менеджер TGIF**:
  подключение и отключение, а с токеном TGIF — ещё и статические группы.
- Менеджеры соединений YSF, P25, NXDN и M17; отдельный **D-Star Link Manager**
  с журналом GoSpot-Keeper (линк и отключение через `remotecontrold`).
- **Плеер BrandMeister Hoseline** под Local RF Activity: только прослушивание,
  одна разговорная группа, звук ретранслирует сама плата.
- `/kiosk` — полноэкранное табло для монитора или телевизора рядом с
  хотспотом (1920×1080, 1280×720 и портрет 1080×1920): текущий вызов с именем
  оператора и названием TG либо `Listening — last call N min ago`, ниже —
  последние десять вызовов.
- **Монитор состояния сети**: режим, ячейка которого в Network Status
  остаётся красной или жёлтой, показывается (`YSF Net down since 12:03,
  restarted 1×`) на дашборде, в админке и на `/kiosk`, а его демон
  перезапускается в пределах бюджета перезапусков; остановленный MMDVMHost
  показывается с последней строкой ошибки.
- `/api/dashboard` и `/api/last_heard.php` — для всего, что хочет данные.

**Админка** — `https://<плата>:8788/manage/`, логин `gospot`:

- **Быстрая настройка (Quick Setup)** — при первом запуске админка открывает
  короткий мастер: станция (позывной, DMR ID с именем из RadioID), модем (с
  проверкой модема), частота, режимы с коротким шагом на каждый (мастер
  BrandMeister и Hotspot Security, рефлектор YSF, …), новый пароль вместо
  заводского и итог того, что будет записано, перед одним Apply; результат
  можно сохранить профилем, а *Profiles → New with Quick Setup* так же
  собирает новый профиль. `sudo gospot setup` спрашивает то же в терминале
  ([OPERATION § 4.18](docs/OPERATION.ru.md#418-быстрая-настройка-quick-setup),
  [скриншот](docs/screenshots/setup-5-dmr.png)).
- **Configuration** со всеми разделами: Gateway Hardware Information, Control
  Software (контроллер, симплекс/дуплекс), MMDVMHost Configuration
  (включение режимов), General Configuration, DMR, D-Star, Yaesu System Fusion, P25,
  NXDN, M17, POCSAG, Mobile GPS, Firewall, Wireless и Remote Access Password —
  плюс **Factory Reset**.
- **Expert**: Quick Edit для MMDVMHost, DMRGateway, шлюзов YSF/P25/NXDN/DAPNET,
  ircDDBGateway, TimeServer и DStarRepeater; Full Edit для файла DMRGateway,
  GoSpot-Remote, файла Wi-Fi, System Cron и RSSI.dat; **API Keys**
  (BrandMeister, DAPNET, TGIF); **CSS Tool**; **FW** — прошивка модема с живым
  журналом; **SSH Access** — веб-терминал shellinabox, если он установлен; и
  **проверка джиттера** для BrandMeister, DMR+ и HBLink.
- **Wi-Fi**: состояние и перезапуск адаптера, поиск сетей, добавление и
  удаление профилей, код страны — через NetworkManager или классический
  `wpa_supplicant`, выбор одной настройкой.
- **Calibration**: MMDVMCal на модеме платы с живым графиком, статистикой BER
  и кнопкой *Save Offset*.
- **BrandMeister**: хотспот так, как его видит BrandMeister, его мастер и
  статические подписки на группы (с ключом API BM).
- **Profiles** — именованные наборы режимов, частот, мастеров и рефлекторов
  как в openSPOT: карточка ON AIR, карточки профилей с закреплением и
  быстрыми клавишами 1-9, подтверждение *was → will be* перед каждым
  переключением, *Update profile* после правки, экспорт и импорт
  ([скриншот](docs/screenshots/profiles.png)).
- **Метрики** (по желанию): Prometheus `/metrics` при `METRICS_ENABLE=1`, на
  отдельном порту при `METRICS_LISTEN=0.0.0.0:9101`, и дашборд Grafana
  ([OPERATION.ru.md §15](docs/OPERATION.ru.md#15-метрики-prometheus-и-grafana)).
- **Live Logs** (журнал любой радиослужбы или службы GoSpot, по дням, с
  паузой, фильтром и маскированием секретов), **Power** (перезагрузка и выключение), **Update** (справочники,
  базы позывных и пакеты ОС), **Backup/Restore**.

Любая запись идёт через ограниченный помощник, проверяется, сверяется с
ревизией формы и откатывается, если служба не поднялась.

**Командная строка** — `gospot` на плате ([docs/CLI.ru.md](docs/CLI.ru.md)):
`status`, `heard -f`, `log -f`, `doctor`, `config show/set`, Expert, менеджеры
связей, BrandMeister и TGIF, калибровка, резервная копия и восстановление,
обновление, питание, Wi-Fi, профили и другое, у каждой команды есть `--json`.
Это клиент того же API управления, что и страница админки, поэтому её записи —
это записи страницы; для изменений нужен `sudo`, секреты читаются из stdin и
никогда не передаются в командной строке.

## Поддерживаемое оборудование и ОС

| | Поддержка |
| --- | --- |
| Платы | Raspberry Pi 2 Model B и новее |
| Архитектура | сейчас armhf (ARMv7+); arm64 запланирован |
| Образ ОС | Raspberry Pi OS Lite Trixie (Debian 13), armhf |
| Готовые платы | Raspberry Pi OS Bookworm и Trixie |

## Быстрый старт

Либо записать образ, либо поставить два пакета на уже работающую Raspberry Pi
OS. Оба пути, включая переход с существующей платы Pi-Star, описаны в
**[docs/INSTALL.ru.md](docs/INSTALL.ru.md)** ([English](docs/INSTALL.md)).

## Структура репозитория

| Путь | Содержимое |
| --- | --- |
| [`panel/`](panel) | Бэкенд на Go: панель, служба администрирования, запись конфигураций, root-помощники в `panel/helper/` |
| [`dashboard/`](dashboard) | Интерфейс на Svelte (`src/`), файл настроек `gospot.conf`, пакет `gospot` (`debian/`, `scripts/`) и стенды Chromium (`qa/`) |
| [`radio/`](radio) | Пакет `gospot-radio`: радиопрограммы и демоны D-Star, собранные из исходников, обработчики служб на Python 3, таблица переименований, перевод платы |
| [`image/`](image) | Сборка образа Trixie armhf (Docker + pi-gen; локально и в CI для каждого релиза), юнит первой загрузки, офлайн-проверка, проверка запуском в chroot |
| `Pi-Star_DV_Dash/` (the classic Pi-Star dashboard, kept outside this repository) | Классическая панель, закреплённая как эталон поведения, только для чтения |
| [`docs/`](docs) | Документация верхнего уровня на двух языках, в том числе справочник HTTP API с примерами `curl` и `jq`, [docs/API.ru.md](docs/API.ru.md), и командная строка, [docs/CLI.ru.md](docs/CLI.ru.md) |

Все пути, порты, имена юнитов и служебных учётных записей лежат в **одном**
файле — [`dashboard/gospot.conf`](dashboard/gospot.conf), на
плате это `/etc/gospot/gospot.conf`. Код, помощники, упаковка и тесты читают
его; в коде путей нет.

## Как это проверено

- Юнит-тесты: Go (`go test ./...` в `panel/`), Python-помощники
  (`panel/helper/test_*.py`, `radio/test_*.py`) и интерфейс (`npm test`).
- 20 сценариев в Chromium на изолированном стенде с настоящим Go-бэкендом,
  настоящими помощниками и тестовыми юнитами systemd —
  `dashboard/qa/real-write/run.sh` (`--configure`, `--expert`,
  `--services`, `--backup`, `--css`, `--factory`, `--wifi`, `--calibration`,
  `--jitter`, `--dstar`, `--tgif`, `--hoseline`, `--bm`, `--monitor`, `--modes`, `--profiles`, `--logs`, `--cli`, `--setup`) и `qa/kiosk_screens.py`.
  Каждый сценарий открывает страницу, пишет, читает заново, побайтово сверяет
  файлы на диске и проверяет откат.
- 87 офлайн-проверок готового образа (`image/verify-artifact.sh`): пакеты и
  файлы, включённые и выключенные юниты, отсутствие PHP, nginx и php-fpm,
  отсутствие секретов платы, сверка упакованного файла настроек с
  репозиторным, `visudo -c`, раскладка Pi-Star, разрешение библиотек,
  настройки UART.
- 24 проверки работающей системы (`image/boot-test.sh`): вход в образ через
  `chroot` и qemu-user, первая загрузка, три службы и все слушатели; см.
  [docs/IMAGE-TESTING.ru.md](docs/IMAGE-TESTING.ru.md).

## Поддержка и участие

- **Вопросы и идеи:** [Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions);
  руководства — в [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki).
  Подробнее — [SUPPORT.ru.md](.github/SUPPORT.ru.md).
- **Ошибки и пожелания:** [Issues](https://github.com/shaposhnikoff/gospot-radio/issues/new/choose),
  формы спрашивают плату, ОС, `gospot version` и `gospot doctor`.
- **Уязвимости:** приватно, как описано в [SECURITY.ru.md](.github/SECURITY.ru.md).
- **Код и документация:** см. [CONTRIBUTING.ru.md](.github/CONTRIBUTING.ru.md);
  все участники следуют [Кодексу поведения](.github/CODE_OF_CONDUCT.ru.md).
- **Релизы** (оба пакета `.deb`, образ, контрольные суммы):
  <https://github.com/shaposhnikoff/gospot-radio/releases>.
  У каждой версии тег `v<major>.<minor>.<patch>` и изменения в описании;
  новейшая — <https://github.com/shaposhnikoff/gospot-radio/releases/latest>,
  а пре-релизы `deb-<запуск>-<коммит>` — сборки CI каждого push.
  Образ ОС каждой версии CI собирает из её пакетов и прикладывает к релизу
  (`gospot-trixie-armhf-<версия>.img.xz` и его `.sha256`, начиная с
  0.12.3). Что изменилось — [CHANGELOG.ru.md](CHANGELOG.ru.md).

## Лицензии и авторство

Радиопрограммы, которые поставляет GoSpot, — работа **Джонатана Нейлора
G4KLX**: MMDVMHost, DMRGateway, шлюзы YSF/P25/NXDN/M17/DAPNET/APRS,
ircDDBGateway, DStarRepeater, MMDVMCal и MobileGPS, — и межрежимные мосты
**Энди Урибе CA6JAU** (MMDVM_CM). Все они собраны из исходников апстрима и
остаются под своими лицензиями.

**Pi-Star** Энди Тейлора **MW0MWZ** — эталон, за которым GoSpot повторяет
раскладку системы, формат конфигураций и поведение панели. GoSpot —
независимый проект: это не Pi-Star и это не одобрено Pi-Star.

Собственный код GoSpot — свободное программное обеспечение: его можно
распространять и изменять на условиях GNU General Public License, как она
опубликована Free Software Foundation, версии 2 или (по вашему выбору) любой
более поздней версии (SPDX: `GPL-2.0-or-later`). Он распространяется в
надежде, что будет полезен, но БЕЗ КАКИХ-ЛИБО ГАРАНТИЙ; полный текст — в
[LICENSE](LICENSE).

## Что запланировано

В бэклоге, не в поставке (см. [docs/BACKLOG.md](docs/BACKLOG.md) и
[issues](https://github.com/shaposhnikoff/gospot-radio/issues)):

- MMDVM-01 — конфигурация MMDVMHost против нынешнего поколения апстрима
  (MQTT) и план перехода
  ([#23](https://github.com/shaposhnikoff/gospot-radio/issues/23));
- NET-01 — IPv6 на платах по умолчанию выключен
  ([#20](https://github.com/shaposhnikoff/gospot-radio/issues/20));
- SEC-01 — INI радиочасти с паролями сетей не читаются всеми учётными
  записями ([#21](https://github.com/shaposhnikoff/gospot-radio/issues/21));
- BAK-01 — полная резервная копия: Wi-Fi из NetworkManager, `gospot.conf`,
  профили ([#22](https://github.com/shaposhnikoff/gospot-radio/issues/22));
- HOST-01 — собственный загрузчик справочников, только первоисточники
  ([#1](https://github.com/shaposhnikoff/gospot-radio/issues/1));
- VOICE-01 — передача голоса из веб-интерфейса в BrandMeister, исследовано
  и отложено ([#10](https://github.com/shaposhnikoff/gospot-radio/issues/10));
- пакеты и образ arm64.
 Обсуждение —
[GitHub Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions),
руководства — [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki).

## Семейство GoSpot

| Репозиторий | Что это |
| --- | --- |
| **gospot-radio** (этот) | Дашборд, радиопакеты, образ ОС и документация |
| [gospot-repo](https://github.com/shaposhnikoff/gospot-repo) | Подписанный apt-репозиторий для `gospot` и `gospot-radio`: <https://shaposhnikoff.github.io/gospot-repo/> |
| [gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles) | Справочники и базы ID из первоисточников: <https://shaposhnikoff.github.io/gospot-hostfiles/>, и клиент `HostFilesUpdate.sh`, который ставит `gospot-radio` |

Руководства — [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki),
вопросы и идеи — [Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions).
