# Сборка и тестирование GoSpot

Всё описанное выполняется в клоне репозитория на машине с Linux x86-64 или
arm64. На выходе — два пакета Debian и один образ ОС:

| Артефакт | Чем собирается | Собирается в CI? |
| --- | --- | --- |
| `gospot_<версия>_armhf.deb` (дашборд) | `dashboard/scripts/build-deb` | да |
| `gospot-radio_<версия>_armhf.deb` (радиоплатформа) | `radio/build-deb [bookworm\|trixie]` | нет |
| `gospot-<выпуск>-<арх>.img.xz` (образ ОС) | `image/build.sh` | да, для каждого релиза, из его пакетов (`image.yml`) |

Английская версия: [BUILD.md](BUILD.md). Как устроена система:
[ARCHITECTURE.ru.md](ARCHITECTURE.ru.md).

---

## 1. Что должно быть установлено

| Инструмент | Для чего | Примечания |
| --- | --- | --- |
| **Go** | бинарник панели и его тесты | версия из `panel/go.mod`; это единственный Go-модуль в дереве |
| **Node.js 22 и npm** | интерфейс на Svelte, тесты фронтенда, проверки пакета | сначала `npm ci` в `dashboard/` |
| **Python 3.11+** | root-помощники и их тесты, инструменты радиочасти, стенд QA | сторонние пакеты не нужны |
| **`dpkg-deb`, `dpkg`** | оба пакета | версия проверяется через `dpkg --validate-version` |
| **`qemu-user-static`** | запуск armhf-бинарника на хосте x86 | `scripts/test-native-runtime.mjs` запускает упакованный ARM-бинарник под `qemu-arm-static`; CI ставит этот пакет явно |
| **Docker (rootful)** | сборка радиопрограмм и демонов D-Star из исходников, образ ОС, стенд QA | сборке образа нужны привилегированные контейнеры и loop-устройства |
| **`binfmt_misc` с ARM-записью и флагом `F`** | armhf-контейнеры и сборка образа | `qemu-user-static` / `qemu-user-binfmt`; для образа на arm64 с AArch32 не нужен |
| **`openssl`, `sudo`, `visudo`, `socat`, `zip`/`unzip`** | учётные данные, проверка sudoers, релей стенда, тесты засева конфигураций | |
| **Chromium и совпадающий по версии ChromeDriver** | `qa/real-write/run.sh` | `$CHROME_BIN` и `$CHROMEDRIVER` переопределяют автоопределение |
| **~25 ГБ свободного места под `/var/tmp`** | образ ОС | `IMAGE_BUILD_PARENT` |

Радиопрограммы собираются из исходников апстрима (раздел 3), которые сборка
скачивает сама; оттуда же и конфигурации радиочасти по умолчанию
(`radio/defaults`, раздел 3.1). Для того, у чего нет другого первоисточника,
кроме Pi-Star, — переиспользуемых инструментов `sbin`, `platformDetect.sh` и
прошивок модемов — пакету радиочасти по-прежнему нужны два дерева Pi-Star вне репозитория, по путям из настроек
(`REFERENCE_BINARIES_BIN_DIR`, `REFERENCE_BINARIES_SBIN_DIR`, относительно
`dashboard/`) на коммитах `REFERENCE_BINARIES_BIN_REV` и
`REFERENCE_BINARIES_SBIN_REV` (с другими `radio/build-deb` работать
отказывается). В git-worktree их нужно подключить ссылками или указать к ним
путь в настройках. Это не submodule-и, и обычный клон их не выкачивает.
Сборка также берёт `HostFilesUpdate.sh` из `HOSTFILES_CLIENT_REPO` на коммите
`HOSTFILES_CLIENT_REV` и кладёт его в `radio/build/`.

Первоначальная подготовка:

```sh
git clone git@github.com:shaposhnikoff/gospot-radio.git
cd gospot-radio/dashboard
npm ci
```

## 2. Пакет дашборда (`gospot`)

```sh
cd dashboard
scripts/build-deb                       # без аргументов и без опций
DEB_VERSION=0.12.9+local.1 scripts/build-deb
```

Скрипт **не принимает аргументов**; единственный вход — переменная окружения
`DEB_VERSION`. Без неё версия берётся из строки `Version:` в
`debian/control` (сейчас `0.12.9-1`); CI использует
`${base}+ci.${GITHUB_RUN_NUMBER}`. Версия должна подходить под
`^[0-9][A-Za-z0-9.+~-]*$` и пройти `dpkg --validate-version`.

Что происходит, по порядку:

1. `npm run check` — `svelte-check`, поэтому ошибка типов ломает сборку.
2. `npm run package:native` — `vite build` в `dist/`, затем
   `scripts/package-native.mjs`: он проверяет `dist/`, создаёт
   `build/release-XXXXXX/`, копирует бандл в `release/ui`, пишет
   `ui/runtime.json`
   (`{"backend":"gospot-go","wizardPort":<MANAGEMENT_PORT>}`), приводит режимы
   к `0755`/`0644`, проверяет ещё раз и печатает `Native release: <путь>`.
3. `source ./gospot.conf` — **все пути установки и порты берутся из файла
   настроек**: `DASHBOARD_LIB_DIR`, `DASHBOARD_UI_DIR`, `WIZARD_CONFIG_DIR`,
   `DASHBOARD_BM_STATE_DIR`, `PANEL_PORT`, `MANAGEMENT_PORT`,
   `OPERATOR_PORT`.
4. Кросс-компиляция панели:
   ```sh
   CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go -C ../panel build -trimpath \
     -ldflags="-s -w -X main.dashboardVersion=$version" -o "$p$lib/panel" .
   ```
5. Генерация `/etc/sudoers.d/gospot` из `debian/sudoers` подстановкой
   `@DASHBOARD_LIB_DIR@`, режим `0440`, и **сборка прерывается, если остался
   любой `@`** (`unresolved sudoers placeholder`).
6. Генерация трёх юнитов из шаблонов перезаписью `ExecStart`, со
   прерыванием сборки при оставшемся placeholder. Для каждого юнита пишется
   drop-in `50-gospot.conf`; у `gospot-wizard` в drop-in добавляются две
   строки `LoadCredential=` и `StateDirectory=`.
7. Запись `GOSPOT_CLI` (`/usr/bin/gospot`, CLI-01): короткая обёртка
   `exec <DASHBOARD_LIB_DIR>/panel cli "$@"`, режим `0755` (проверка пакета
   не допускает символических ссылок, поэтому это скрипт, а не ссылка).
8. Установка семи root-помощников из `../panel/helper/`, файла настроек как
   единственного conffile `/etc/gospot/gospot.conf`, `gospot.conf.default`,
   `gospot-conf-merge`, `gospot-migrate` и дерева интерфейса; ключа
   apt-репозитория `debian/gospot-archive-keyring.gpg` как `APT_REPO_KEYRING`
   (после того как `debian/check-apt-keyring` подтвердил
   `APT_REPO_KEY_FINGERPRINT`) и помощника источника `gospot-apt-source`,
   который `postinst` запускает после слияния настроек, а `prerm` — при
   удалении (см.
   [INSTALL.ru.md](INSTALL.ru.md#источник-который-ведёт-пакет-gospot)).
9. `node scripts/audit-native.mjs` — отвергает символические ссылки,
   необычные файлы, любой путь со `classic`, `compat` или `docroot`, файлы
   `.php*`/`.phtml`/`.phar`, байты `<?php`/`<?=` где угодно, `php` в поле
   зависимостей и команды `php-fpm`/`php-cgi`/`php` в юнитах и
   maintainer-скриптах.
10. Запись детерминированного `DEBIAN/md5sums` (conffile намеренно исключён) и
   сборка через `dpkg-deb --root-owner-group`.

Результат и напечатанная SHA-256:

```
dashboard/build/release-<id>/gospot_<версия>_armhf.deb
```

Проверить собранный артефакт, не устанавливая его:

```sh
bash scripts/test-deb-entry build/release-<id>/gospot_<версия>_armhf.deb
```

Этот скрипт распаковывает пакет через `dpkg-deb -R`, снова запускает
`audit-native.mjs`, запускает `debian/test-apt-package.sh` (ключ apt,
помощник и maintainer-скрипты), `debian/test-postinst-bm-key.sh` (удаление
старого файла ключа BrandMeister в postinst на временной копии) и
`debian/test-postinst-log-levels.sh` (однократная миграция уровней журналов
радиопрограмм в postinst, упакованным помощником на временных
конфигурациях) и `debian/test-postinst-radio-modes.sh` (SEC-01: группа
`RADIO_CONFIG_GROUP` создаётся до однократного перевода доступных всем
конфигураций радиочасти на `RADIO_CONFIG_MODE`, и `SupplementaryGroups=` у
трёх юнитов), а затем
`scripts/test-native-runtime.mjs`, который
проверяет, что упакованный `/etc/gospot/gospot.conf` побайтово совпадает с
репозиторной копией, и **запускает настоящий ARM-бинарник под
`qemu-arm-static`**, сверяя побайтово HTML и ресурсы панели оператора,
`/runtime.json`, `404` для `/not-installed.php`, `405` для `POST /`,
перенаправление `/admin/configure.php` →
`https://…:8788/manage/#configuration` и HTTPS-слушатель управления
(анонимно `401`, с Basic `gospot:<пароль>` — `200` с побайтово совпадающими
HTML и ресурсами), что юнит `gospot-panel` не передаёт `-listen`, а
панель состояния слушает только `127.0.0.1` с упакованным
`PANEL_LISTEN_ADDRESS` (все интерфейсы — с `0.0.0.0`), а также CLI:
`/usr/bin/gospot` — ожидаемая обёртка, `cli version` сообщает версию пакета,
`cli completion bash` и ошибка использования (код `2`). Переменная
`NATIVE_BROWSER=1` добавляет проход через браузер.

## 3. Пакет радиоплатформы (`gospot-radio`)

Три скрипта, каждый принимает выпуск Debian как единственный аргумент, и
проверка пакета:

```sh
cd radio
./build-radio.sh [bookworm|trixie]      # по умолчанию bookworm
./build-dstar.sh [bookworm|trixie]      # по умолчанию bookworm
./build-deb      [bookworm|trixie]      # по умолчанию bookworm; сам вызывает два предыдущих
DEB_VERSION=0.12.9+local.1 ./build-deb trixie
./test-deb build/trixie/gospot-radio_0.12.9+local.1_armhf.deb trixie
```

Каждая радиопрограмма собирается **из исходников апстрима** на коммите,
закреплённом в `gospot.conf` (`RADIO_SRC_<ИМЯ>_REPO` и `RADIO_SRC_<ИМЯ>_REV`),
в контейнере `debian:<выпуск>-slim`, запущенном с `--platform linux/arm/v7`,
поэтому она связана с библиотеками того выпуска, на который ставится.
Коммиты — те, из которых собраны сборки Pi-Star PS4 (по их баннерам `git #` и
датам), поэтому файлы конфигурации и строки журналов, которые читает
дашборд, не меняются. Они старше перехода g4klx на журналирование через MQTT
(и поколения `MMDVM-Host.ini` без файловых журналов, `[Info]`, прямой
DMR-сети Direct и M17), которое дашборд пока не поддерживает:

| Программы | Апстрим | Коммит |
| --- | --- | --- |
| MMDVMHost, RemoteCommand | `g4klx/MMDVMHost` | `218a017` (2024-02-09) |
| DMRGateway | `g4klx/DMRGateway` | `3a6e47d` (2024-01-25) |
| YSFGateway, YSFParrot, DGIdGateway | `g4klx/YSFClients` | `f7f94b3` (2023-10-04) |
| P25Gateway, P25Parrot | `g4klx/P25Clients` | `77bffe8` (2024-01-18) |
| NXDNGateway, NXDNParrot | `g4klx/NXDNClients` | `c60a861` (2024-01-20) |
| DAPNETGateway | `g4klx/DAPNETGateway` | `dde4c01` (2025-03-18) |
| M17Gateway | `g4klx/M17Gateway` | `072b0ad` (2024-01-28) |
| APRSGateway | `g4klx/APRSGateway` | `e763271` (2022-11-21) |
| MMDVMCal | `g4klx/MMDVMCal` | `de37cc9` (2024-01-11) |
| YSF2DMR, YSF2NXDN, YSF2P25, DMR2YSF, DMR2NXDN, NXDN2DMR | `juribeparada/MMDVM_CM` | `ffa4707` (2022-10-13) |
| MobileGPS | `LasVegasCoder/MobileGPS` (копия истории g4klx, которой больше нет на GitHub) | `07e9783` (2018-11-07) |
| `teensy_loader_cli` | `PaulStoffregen/teensy_loader_cli` | `d239f76` (2018-05-20) |
| `libwiringPi`, `libwiringPiDev` | `WiringPi/WiringPi` | `4639b7a` (тег 3.14) |
| `libArduiPi_OLED` | `hallard/ArduiPi_OLED` | `4119148` |
| девять демонов D-Star | `g4klx/ircDDBGateway`, `g4klx/DStarRepeater` | `5a489bf`, `fea6b5a` |

`build-radio.sh` собирает их makefile-ами и флагами апстрима, без правки
исходников (компилятор C++ вызывается как `c++ -include cstdint`: часть этих
ревизий использует `uint32_t`/`uint64_t`, не подключая `<cstdint>`, а GCC 14
в Trixie больше не подтягивает его сам). MMDVMHost собирается со всеми драйверами дисплеев, как в
Pi-Star: makefile для OLED плюс драйверы HD44780 и PCF8574, поэтому он связан
с `libwiringPi`, `libwiringPiDev` и `libArduiPi_OLED`, которых нет в Debian
и которые собираются в том же контейнере (ArduiPi_OLED получает явный
`CCFLAGS="-O2 -marm -march=armv6zk -mfpu=vfp -mfloat-abi=hard"`, потому что в
апстриме нет `-marm`, а armhf в Debian по умолчанию собирает Thumb). Баннеры
версий — апстримные (`MMDVMHost version 20240207 git #218a017…`, где сборки
PS4 писали `20240210_PS4`); `__DATE__` и `__TIME__` в баннерах `Built …` —
дата закреплённого коммита (`SOURCE_DATE_EPOCH`), а не день сборки. Каждая
программа проходит `strip` и проверку
`ldd`; сборка падает, если в `bin/` не ровно 22 программы. Результат:
`radio/build/<выпуск>/radio/{bin,lib}`.

`build-dstar.sh` пересобирает девять демонов D-Star под **wxWidgets 3.2**
(сборкам PS4 нужен 3.0, которого нет ни в Bookworm, ни в Trixie) в таком же
контейнере с `libwxgtk3.2-dev`. Он подключает `gospot.conf` и закладывает
раскладку только переменными make, без правки исходников: `BUILD=release`,
`CONFDIR=/etc`, `LOGDIR=$GOSPOT_LOG_DIR` и `DATADIR` из
`DSTAR_IRCDDB_DATA_DIR` / `DSTAR_REPEATER_DATA_DIR`. Каждый бинарник
проходит `strip` и проверку `ldd` на неразрешённые библиотеки; сборка падает
при любой. В конце печатаются собранные бинарники и библиотеки `libwx*`, с
которыми связался `ircddbgatewayd`. Результат:
`radio/build/<выпуск>/dstar/{bin,ircddbgateway,dstarrepeater}` и `wx-libs`.

Оба скрипта кладут рядом с результатом `stamp` — хеш выпуска, самого скрипта и
закреплённых исходников, которые он собирает. `./build-radio.sh --stamp
<выпуск>` (и `build-dstar.sh --stamp`) печатает stamp, который записала бы
сборка; `build-deb` пересобирает, только если он отличается, а CI кеширует
каждый результат под его stamp.

`build-deb` собирает пакет вручную и вызывает `dpkg-deb` — это не исходный
пакет для `dpkg-buildpackage`, и в `radio/debian/` есть только `control` и
`postinst`. Он автоматически запускает две подсборки, если их stamp
отличается, подставляет значения из `gospot.conf` в `gospot-rename.table`,
переписывает инструменты Pi-Star и `platformDetect.sh`, генерирует 27
systemd-юнитов и файлы данных `paths` и `config-seed`, и прерывается при любом
из условий:

* радиопрограмма, которой нет в результате `build-radio.sh` или в которой
  есть имя Pi-Star или метка `_PS4`;
* демон D-Star, в котором остался путь Pi-Star, или `dstarrepeaterd`, который
  не пишет в `$GOSPOT_LOG_DIR` (обход — `GOSPOT_ALLOW_STALE_DSTAR=1`, только
  для изучения);
* юнит, названный в настройках, но не устанавливаемый пакетом;
* ключ настроек, нужный файлу `paths`, но отсутствующий в `gospot.conf`;
* член `gospot-defaults.zip` без соответствующего ключа `CONF_*` или всё,
  что `radio/gospot-defaults` отвергает при сборке архива (раздел 3.1);
* любой файл `*.php`, любое имя файла с `*pistar*`/`*pi-star*` или любое
  текстовое вхождение `pistar`/`pi-star`/`pi_star`, которое таблица не
  переименовывает и не разрешает явно.

Результат и напечатанная SHA-256:

```
radio/build/<выпуск>/gospot-radio_<версия>_armhf.deb
```

`test-deb <deb> <выпуск>` ставит пакет через `apt-get` в armv7-контейнер
этого выпуска и проверяет каждую программу в `$GOSPOT_BIN_DIR`: её библиотеки
разрешаются, и она запускается — демоны и мосты печатают
`<имя> version <дата>`, попугаи, MMDVMCal, RemoteCommand и `teensy_loader_cli`
— подсказку по запуску; у демонов D-Star проверяются только библиотеки. CI
выполняет её на каждой сборке.

Обратите внимание: аргумент выпуска проверяют только `build-radio.sh` и
`build-dstar.sh`; `build-deb` использует его лишь как часть пути
`build/<выпуск>`.

### 3.1 Конфигурации радиочасти по умолчанию (`radio/defaults`)

Пакет ставит `RADIO_DEFAULTS_ZIP` (`/usr/share/gospot-radio/gospot-defaults.zip`):
по одной конфигурации по умолчанию на каждый файл, который правит
Configuration (`FILES` помощника, 20 членов); `postinst` создаёт из него
отсутствующие файлы, Factory Reset восстанавливает их все. Issue #35: ничего
из этого больше не берётся из Pi-Star.

* **`radio/defaults/upstream/`** — конфигурация по умолчанию каждого демона из
  того же репозитория и той же ревизии, из которых GoSpot собирает сам демон
  (`RADIO_SRC_<ИСТОЧНИК>_REPO`/`_REV`): `MMDVM.ini` MMDVMHost, `DMRGateway.ini`,
  шлюзы YSF/P25/NXDN/M17/DAPNET/APRS, DGIdGateway, MobileGPS и мосты MMDVM_CM
  `YSF2DMR`, `YSF2NXDN`, `YSF2P25`, `DMR2YSF`, `DMR2NXDN`. У ircDDBGateway,
  TimeServer, StarNetServer и DStarRepeater примера нет: их файлы — то, что
  записывает собственный класс конфигурации демона (`C…Config::write()`) без
  исходного файла, то есть встроенные значения бинарника
  (`radio/defaults/dstar-defaults.sh`).
* **`radio/defaults/gospot/gospot-remote`** — собственный шаблон GoSpot для
  удалённого управления владельца (апстрима нет).
* **`radio/defaults/SOURCES`** — член, источник, ревизия, путь в апстриме (или
  `write:<класс>`) и git blob id каждой сохранённой копии.
* **`radio/defaults/overlay`** — единственные изменения: пути к
  `GOSPOT_HOSTS_DIR` и `GOSPOT_LOG_DIR`, `Daemon=1` для юнитов `Type=forking`,
  нейтральный позывной `NOCALL` вместо позывных авторов апстрима, все режимы,
  сети режимов и CW ID MMDVMHost выключены, стартовая привязка XLX у
  DMRGateway выключена, классические переключатели `[Enabled] Enabled=0`,
  порты удалённых команд шлюзов YSF/P25/NXDN включены (менеджеры линков
  в Admin),
  порты кросс-режима DMR2YSF/DMR2NXDN 62033/62034 и 62035/62036, а у
  ircDDBGateway `logEnabled=1`, `remoteEnabled=1`, `remotePort=10022`
  (Links.log, Headers.log и D-Star Link Manager; удалённый порт открывается
  только после того, как задан Remote Password). У каждой группы указана
  причина.

`radio/gospot-defaults НАСТРОЙКИ radio/defaults ВЫХОД.zip` (его вызывает
`build-deb`) сверяет каждую копию с её blob id и каждую ревизию с
закреплённой, применяет overlay и останавливается на ключе overlay, который
ничего не меняет, на `[Log] FilePath` не равном `GOSPOT_LOG_DIR` или без
`FileLevel` ≥ 1 (issue #26), на любом позывном, кроме `NOCALL`, и на имени
Pi-Star. Архив побайтово одинаков от сборки к сборке.

`radio/test_gospot_defaults.py` без сети доказывает построчно, что архив —
это файлы апстрима плюс overlay и ничего больше. `radio/defaults/refresh
--check` сверяет копии с самими закреплёнными ревизиями (git, сеть, Docker
для членов D-Star); после смены ревизии `RADIO_SRC_*` `radio/defaults/refresh`
забирает новые файлы, и до этого сборка не запускается.

## 4. Образ ОС

```sh
./image/build.sh                                 # пакеты + образ + офлайн-проверка
./image/build.sh --prepare-only                  # пакеты + контекст pi-gen, без сборки в Docker
./image/build.sh --arch armhf                    # явная архитектура (по умолчанию IMAGE_ARCH)
RADIO_DEB=… DASHBOARD_DEB=… ./image/build.sh     # использовать уже собранные пакеты
BUILD_PARENT=/srv/build ./image/build.sh         # переопределить IMAGE_BUILD_PARENT
```

Опции — ровно так, как их печатает сам скрипт:

* `--arch ARCH` — архитектура образа, по умолчанию `IMAGE_ARCH` из настроек.
  Сейчас поддержан только `armhf`; `arm64` завершается с объяснением (сначала
  нужны закреплённый коммит ветки `arm64` в pi-gen и arm64-пакеты).
* `--prepare-only` — выкачать pi-gen, собрать пакеты и подготовить контекст
  Docker, затем остановиться и напечатать команду для завершения вручную.
* `--help` / `-h` — текст подсказки.

Окружение: `RADIO_DEB` и `DASHBOARD_DEB` указывают на уже собранные пакеты
вместо их сборки (скрипт сверяет у каждого поля `Package` и `Architecture` с
`RADIO_PACKAGE`/`DASHBOARD_PACKAGE` и запрошенной архитектурой);
`BUILD_PARENT` переопределяет `IMAGE_BUILD_PARENT`, причём сборка отказывается
работать, если родительский каталог находится внутри репозитория или путь
содержит пробелы.

Каждый путь, имя, порт и закреплённая ревизия берутся из файла настроек,
указанного в `image/settings.path` (сейчас `dashboard/gospot.conf`):
`IMAGE_NAME`, `IMAGE_SUITE`, `IMAGE_ARCH`, `IMAGE_HOSTNAME`,
`IMAGE_DEFAULT_PASSWORD`, `IMAGE_ENABLE_UNITS`, `IMAGE_ENABLE_CLOUD_INIT`,
`IMAGE_COMPRESSION`, `IMAGE_MASK_UNITS`, `IMAGE_FIRSTBOOT_*`,
`BOOT_CONFIG_TXT`, `BOOT_CMDLINE_TXT`, `IMAGE_PIGEN_REPO`,
`IMAGE_PIGEN_REV_ARMHF`, `IMAGE_BUILD_PARENT`,
`IMAGE_BUILD_RASPBIAN_MIRROR`, `RADIO_PACKAGE`, `DASHBOARD_PACKAGE`.
*Установленный* путь файла настроек читается из `conffiles` самого пакета
дашборда.

**Куда попадает результат.** Каждый запуск создаёт
`$IMAGE_BUILD_PARENT/<IMAGE_NAME>-build.XXXXXXXXXX/` (по умолчанию под
`/var/tmp`, вне репозитория). Внутри, в `pi-gen/deploy/`, лежат:

* `<образ>.img.xz` — сжатый образ;
* `<образ>.img.xz.sha256`;
* `<образ>.manifest` — репозиторий и коммит pi-gen, выпуск и архитектура,
  коммит исходников (с отметкой, если рабочий каталог был грязным), а также
  имя, версия, SHA-256 и имя файла каждого пакета;
* журналы сборки pi-gen.

В сборочном каталоге также остаются `radio-build-deb.log` и
`dashboard-build-deb.log`, если пакеты собирались здесь же, и тот же
`manifest`. Закреплённые коммиты фиксируют *входные данные*; пакеты
Raspberry Pi OS, ядро и прошивка берутся из живого архива, поэтому две сборки
из одних исходников не побайтово одинаковы — храните манифест и SHA-256 вместе
с релизом.

### Образ в CI

`.github/workflows/image.yml`, *Build the GoSpot OS image*, собирает образ
одного релиза `v<версия>` и прикладывает его к этому релизу. Задание
`release` из `deb-release.yml` запускает его (`gh workflow run image.yml -f
release=v<версия>`) сразу после создания нового релиза; для любого другого
релиза его запускают вручную:

```sh
gh workflow run image.yml -f release=v0.12.1     # пустой release — последний релиз
gh workflow run image.yml -f test_release=true   # приложить к новому пре-релизу image-test-<запуск>
```

* **Раннер `ubuntu-24.04-arm`.** Его ядра Neoverse-N2 сами выполняют
  armhf-программы (AArch32 на EL0), поэтому pi-gen (с родным базовым образом,
  который `build.sh` выбирает на aarch64), `verify-artifact.sh` и
  `boot-test.sh` работают без qemu; записи `qemu-arm` в `binfmt_misc` на
  раннере нет, и она не нужна. Под `/var/tmp` свободно больше 100 ГБ; если
  меньше 40 ГБ, задание сначала удаляет предустановленные тулчейны.
* **Входные данные.** Пакеты самого релиза, без пересборки:
  `gospot_*_armhf.deb` и сборка `gospot-radio` для `IMAGE_SUITE` (`+trixie`,
  пока `trixie` не первый выпуск в `CI_RADIO_SUITES`); они сверяются с
  `SHA256SUMS` релиза, а их версия — с тегом. Исходники — коммит релиза (тогда
  `gospot.conf` совпадает с копией из пакета, чего требуют `stage-local` и
  `verify-artifact.sh`), а `image/` — из коммита workflow, чтобы исправленный
  инструмент собирал и старые релизы; тогда в манифесте есть строка
  `image tools <коммит>`.
* **Проверки.** `build.sh` (он сам запускает `verify-artifact.sh`), затем
  ещё раз `verify-artifact.sh` и `boot-test.sh` на переименованном образе,
  каждый в свой протокол.
* **Публикация.** К релизу прикладываются `IMAGE_NAME-<версия>.img.xz`, его
  `.sha256`, `.manifest` (манифест сборки плюс тег релиза, коммит
  инструментов, если он другой, и адрес запуска), `image-verify-<версия>.txt`
  и `image-boot-<версия>.txt` (`gh release upload --clobber`). Описание
  сохраняет свой текст и получает блок *OS image · Образ ОС* со ссылкой,
  размером и SHA-256 между метками `<!-- gospot-image -->`, поэтому повторный
  запуск заменяет блок, а не дублирует. `SHA256SUMS` пакетов не меняется.
  Затем задание скачивает опубликованный образ и сверяет его `.sha256`.
  Протоколы и журналы также сохраняются как артефакт `image-<версия>-reports`.
* **Время и размер.** Первые запуски шли 11 минут целиком: `build.sh`
  около 8 (pi-gen 7,7), каждая проверка меньше минуты, публикация полминуты.
  Образ `v0.12.1` — 554 МиБ (`xz`); после удаления контейнера pi-gen сборка
  занимает на диске раннера около 1 ГБ.
* **Ограничения.** Не больше 330 минут; один запуск на релиз одновременно
  (`concurrency`); права — только `contents: write`. С `test_release`
  задание только читает релиз и публикует в новый пре-релиз
  `image-test-<id запуска>` с копией его описания; его потом удаляют
  (`gh release delete image-test-<id> --cleanup-tag`).

### Проверка образа

Первую из этих команд `build.sh` выполняет сам:

```sh
image/verify-artifact.sh ОБРАЗ RADIO_DEB DASHBOARD_DEB
image/boot-test.sh ОБРАЗ
```

`verify-artifact.sh` — **офлайн**-проверка: он подключает корневой и
загрузочный разделы только для чтения через loop-устройство (нужен `sudo`) и
изучает их с хоста, запуская `visudo`, `dpkg` и `ldd` *внутри* образа (на
arm64 с AArch32 — напрямую, иначе через qemu-user). Среди прочего он проверяет: оба пакета установлены в ожидаемых
версиях и их файлы совпадают с `md5sums`; `IMAGE_ENABLE_UNITS` включены, а все
радиоюниты **не** включены; `IMAGE_MASK_UNITS` замаскированы; нет пакетов и
файлов PHP, nginx и php-fpm и нет `/var/www/dashboard`; нет имён файлов
Pi-Star, а упоминания Pi-Star встречаются только там, где это разрешает
таблица переименований; нет учётных данных управления, нет маркера первого
запуска, нет ключей хоста SSH и нет закрытых ключей под `/etc`, `/home`,
`/root`, `/var/lib`; сборочное зеркало отсутствует в `/etc/apt`;
`machine-id` не инициализирован; упакованный `gospot.conf` побайтово совпадает
с репозиторной копией и принадлежит root; sudoers разбирается через
`visudo -c`; юнит первого запуска упорядочен до службы управления и
обусловлен своим маркером; имя узла и первый пользователь на месте; все
каталоги из настроек существуют, а у `$GOSPOT_LOG_DIR` режим `775`;
конфигурации радиослужб засеяны; маркер контроллера `MARKER_MMDVMHOST` на месте
(владелец root, `0644`, модем не выбран), а `MARKER_DSTARREPEATER` нет; все программы в `$GOSPOT_BIN_DIR`
исполняемы и разрешают свои библиотеки; apt-источник `APT_SOURCE_FILE` для
`IMAGE_SUITE` с адресом `APT_REPO_URL` совпадает с хранимой копией пакета и
больше не «припаркован», а его ключ в `APT_REPO_KEYRING` имеет отпечаток
`APT_REPO_KEY_FINGERPRINT`; и `enable_uart=1` без консоли на
последовательном порту.

Этот источник образ получает от `postinst` пакета `gospot` в `stage-local`.
`stage-local/00-packages` переносит его в `IMAGE_APT_SOURCE_PARKED`, а
`image/build.sh` добавляет `export-image/02-set-sources/03-run.sh`, который
возвращает его сразу после финального `apt-get dist-upgrade` pi-gen: иначе
это обновление заменило бы локально собранные пакеты пакетами из
репозитория.

`boot-test.sh` проверяет, что установленная система действительно работает:
он входит в копию образа через `chroot` (напрямую или через qemu-user, как выше), выполняет первую
загрузку, запускает три слушателя панели так же, как их юниты, и опрашивает их
на loopback (24 проверки: пакеты и юниты, учётные данные и пара ключей TLS
первой загрузки, API статуса, интерфейс оператора, киоск и `/manage/`, который
отказывает без учётных данных и с неверными и принимает пароль первой
загрузки). Он никогда не монтирует в образ каталоги хоста и никогда не удаляет
дерево рекурсивно. [IMAGE-TESTING.ru.md](IMAGE-TESTING.ru.md) описывает, как
он работает, его правила безопасности и почему `image/qemu-boot.sh` (QEMU
`raspi2b`, где эмулируемый USB-Ethernet так и не поднимается) не является
приёмочной проверкой.

У логики первого запуска и у «парковки» apt-источника есть собственные
непривилегированные юнит-тесты:

```sh
image/stage-local/01-firstboot/tests/test_firstboot.sh
image/stage-local/00-packages/tests/test_apt_park.sh
```

## 5. Наборы тестов

Канонический список — тестовый шаг CI. Из `dashboard/`:

```sh
npm ci
npm test
go -C ../panel test ./...
python3 -B -m unittest discover -s ../panel/helper
debian/test-gospot-conf-merge.sh
debian/test-gospot-migrate.sh
debian/test-gospot-apt-source.sh
scripts/test-install-release.sh
scripts/test-release-notes.sh
../radio/test_seed_configs.sh
python3 -B -m unittest discover -s ../radio -p 'test_gospot_*.py'
```

### Go

```sh
cd panel
gofmt -l .            # не должен печатать ничего
go vet ./...
go test ./...
```

`panel/` — единственный Go-модуль. `panel/config_test.go` загружает
репозиторную копию `gospot.conf`, поэтому ключ, добавленный в код, но не в
файл настроек, падает здесь. Бенчмарки лежат в
`panel/configure_bench_test.go`.

### Python-помощники с правами root

```sh
env -u GOSPOT_SETTINGS python3 -B -m unittest discover -s panel/helper
```

`GOSPOT_SETTINGS` нужно явно сбросить: помощники учитывают эту переменную при
запуске не от root, и оставшееся в оболочке значение направило бы тесты на
чужой файл настроек. Набор покрывает `gospot-configure` (чтение, план,
применение, откат, редакторы отдельных файлов, резервное копирование и
восстановление, заводской сброс, CSS Tool и оба бэкенда Wi-Fi),
`gospot-config`, `gospot-calibrate`, а также пути служб и протоколов DMR.
Ни root, ни сеть, ни systemd не нужны — тесты подменяют `systemctl` и работают
на временных фикстурах.

### Пакет радиоплатформы

```sh
radio/test_seed_configs.sh
python3 -B -m unittest discover -s radio -p 'test_gospot_*.py'
```

У `test_seed_configs.sh` нет shebang (первая строка — `set -euo pipefail`),
поэтому запускайте его как исполняемый файл или через `bash`; нужны `zip` и
`unzip`. Он собирает собственный архив-фикстуру и доказывает, что
отсутствующие конфигурации создаются с режимом `0644` побайтово из архива,
что существующий файл остаётся побайтово и по режиму неизменным, что
перечисленный, но отсутствующий в архиве член пропускается, что повторный
запуск ничего не меняет, а также правила маркера и группы SEC-01.

Python-наборы покрывают `gospot-watchdog`, `gospot-remote`, `gospot-rebrand`,
`gospot-radio-migrate` и сборку из исходников (`test_gospot_build.py`: каждый
`RADIO_SRC_*` — репозиторий GitHub с 40-значным коммитом, stamp сборки
следует за выпуском и ревизиями, незакреплённые ревизии и неизвестные
выпуски отклоняются, а `build-deb` ставит ровно те программы, которые
собирает `build-radio.sh`, и не берёт из дерева бинарников Pi-Star ничего,
кроме прошивок и `platformDetect.sh`; конфигурации по умолчанию проверяет
`test_gospot_defaults.py`, раздел 3.1). Два набора для демонов запускают настоящий демон и
его настоящий обработчик как подпроцессы с подменённым `systemctl`, поэтому
root не нужен. Один тест `gospot-rebrand` пропускается, если деревья
бинарников Pi-Star не выложены рядом с репозиторием.

### Shell-тесты дашборда

```sh
cd dashboard
debian/test-gospot-conf-merge.sh
debian/test-gospot-migrate.sh
debian/test-gospot-apt-source.sh
scripts/test-install-release.sh
scripts/test-release-notes.sh
debian/test-apt-source-container.sh build/release-*/gospot_*_armhf.deb   # по желанию: Docker + armv7 + сеть
```

`test-gospot-conf-merge.sh` доказывает правило слияния conffile: ключи,
которых нет в установленной копии, дописываются ровно один раз, локально
изменённое значение вроде `PANEL_PORT=9999` сохраняется и упакованное значение
по умолчанию не добавляется, закомментированный ключ игнорируется, повторный
запуск ничего не печатает и не меняет байты, а слияние файла с самим собой —
пустая операция.

`test-gospot-apt-source.sh` проверяет части apt-репозитория без root.
Поставляемый ключ `debian/gospot-archive-keyring.gpg` должен содержать ровно
один открытый ключ с отпечатком `APT_REPO_KEY_FINGERPRINT`
(`BAE2BDB85D5AA85ACC6C174F94D8D3BA03C70201`, опубликованный ключ
gospot-repo; `debian/check-apt-keyring` отвергает неверный отпечаток и
armored-файл, а `scripts/build-deb` запускает его перед упаковкой). Затем
`debian/gospot-apt-source` работает в фиктивном корне: первая установка
пишет источник deb822 для `VERSION_CODENAME` из фиктивного `/etc/os-release`,
вторая ничего не меняет, неизменённый источник следует за новым выпуском и
новым `APT_REPO_URL`, изменённый (выпуск-снимок), удалённый и добавленный
вручную до пакета источники никогда не переписываются и не возвращаются,
`remove` удаляет только собственную копию пакета, а на bullseye, forky,
неизвестном выпуске, без `os-release` или с пустым `APT_REPO_URL` ничего не
добавляется. `scripts/test-deb-entry` также запускает
`debian/test-apt-package.sh` на собранном пакете: ключ в `APT_REPO_KEYRING` и
в `md5sums`, помощник, отсутствие в пакете самого источника и conffile для
него, вызовы помощника из maintainer-скриптов (postinst после слияния
настроек, prerm при удалении, postrm при purge).

`test-install-release.sh` — пробный прогон `scripts/install-release` на
плате-заглушке: `ssh` выполняет скрипт платы локально через `sh`, а `sudo`,
`apt-get`, `apt-cache`, `dpkg`, `systemctl`, `curl` и остальные команды
платы — журналирующие заглушки; релиз GitHub собран из фикстурных пакетов.
Он проверяет ошибки использования, режим `--apt` (`apt-get update`, затем
один `apt-get install gospot gospot-radio` с сохранением `gospot.conf`,
установлены кандидаты), отказ при перезапущенном радиоюните (с разницей
снимков до/после и журналом юнитов), при кандидате, который apt не поставил,
без источника и при чужом имени узла; слушатель управления, который первые
попытки обрывает рукопожатие TLS (его дожидаются, PASS), и слушатель, который
так и не отвечает 401, отличающуюся страницу оператора и неактивный юнит
GoSpot (каждый случай — именованный `FAIL`, код 1); а также выбор
сборки `gospot-radio` под выпуск платы в режиме релиза — для пре-релиза
`deb-…` и для релиза `v…` (все файлы берутся из этого тега).

`test-release-notes.sh` запускает `scripts/release-notes` на одноразовой
истории git: проверку версии (оба пакета должны совпадать, `1:0.3.0-2` — это
`0.3.0`, `0.3.0~rc1` релиза не даёт), заметки с предыдущей смены версии, с
предыдущего тега `v*` и с `--base`, группировку, пропуск слияний, протоколов,
бэклога и коммитов `[skip ci]`, а также ссылки на скачивание, строки установки
и `SHA256SUMS` из `--sums`.

`test-apt-source-container.sh DEB [ВЫПУСК...]` в CI не входит: он ставит пакет
в чистые armv7-контейнеры `debian:bookworm` и `debian:trixie` и проверяет
источник на живом репозитории (`apt-get update` проверяет его поставляемым
ключом, `apt-cache policy` предлагает оттуда `gospot`), затем переустановку,
удаление файла, правку, remove и purge.

`test-gospot-migrate.sh` прогоняет одноразовый перевод установки
`pistar-dashboard` на четырёх фикстурных корнях с подменённым `systemctl`:
локальные значения сохранены, сборочные и устаревшие ключи обработаны,
учётные данные и состояние скопированы с сохранением режимов, владельцев и
времён, файл страны Wi-Fi для modprobe переименован, старое дерево не
изменено, старый юнит выключен ровно один раз, маркер миграции записан, полная
идемпотентность, существующие учётные данные никогда не перезаписываются,
чистая установка не затронута, и в выводе нет секретов. Проверка
переназначения владельцев пропускается, если `fakeroot` не установлен.

### Фронтенд

```sh
cd dashboard
npm test                 # tsx --test src/*.test.ts && node --test scripts/package-native.test.mjs
npm run check            # svelte-check --tsconfig ./tsconfig.json
npm run dev              # vite --host 127.0.0.1 --port 5173 --strictPort
npm run build            # vite build
npm run preview          # vite preview --host 127.0.0.1 --port 4173 --strictPort
```

`npm test` запускает юнит-тесты модулей логики — `calibration`, `classic`,
`data`, `dstar`, `hoseline`, `kiosk`, `runtime`, `tgif`, `wifi` — и тест
упаковки. `svelte-check` также является первым шагом `scripts/build-deb`,
поэтому ошибка типов не может попасть в пакет. Есть и набор снимков экрана
киоска, после сборки:

```sh
npm run build && python3 -B qa/kiosk_screens.py --out <каталог>
```

Картинки в `docs/screenshots/` снимаются с живой пилотной платы
(`DEPLOY_HOST`) только на чтение:

```sh
python3 -B qa/board_screens.py --out ../docs/screenshots
```

Скрипт открывает SSH-туннели к слушателям оператора и управления, закрепляет
TLS-ключ платы, держит пароль админки только в памяти, ничего не нажимает и
не сохраняет, перед каждым снимком затирает поля, похожие на секреты, и не
снимает страницы Wi-Fi, ключей API и пароля.

### Изолированный стенд на Chromium (`qa/real-write`)

Это сквозной барьер: настоящий бандл Svelte, настоящий Go-бинарник,
поставляемые root-помощники, сгенерированный sudoers и настоящая запись в
файлы — без Raspberry Pi, без PHP, без SSH на плату и без эмуляции UART или
MMDVMHost. Запускается из `dashboard/`:

```sh
qa/real-write/run.sh                       # по умолчанию: настройки станции
qa/real-write/run.sh --configure
qa/real-write/run.sh --services
qa/real-write/run.sh --expert
qa/real-write/run.sh --backup
qa/real-write/run.sh --css
qa/real-write/run.sh --factory
qa/real-write/run.sh --wifi
qa/real-write/run.sh --calibration
qa/real-write/run.sh --jitter
qa/real-write/run.sh --dstar
qa/real-write/run.sh --logs
qa/real-write/run.sh --tgif
qa/real-write/run.sh --hoseline
qa/real-write/run.sh --bm
qa/real-write/run.sh --monitor
qa/real-write/run.sh --modes
qa/real-write/run.sh --profiles
qa/real-write/run.sh --cli
qa/real-write/run.sh --setup
qa/real-write/run.sh --preview             # интерактивный стенд, без проверок
qa/real-write/run.sh --dist build/release-<id>/ui   # взять готовый релиз вместо пересборки
```

Разбор флагов строго позиционный: `--preview` должен идти первым,
`--dist КАТАЛОГ` — последними двумя аргументами, и выполняется ровно один
сценарий. Полный набор флагов сценариев и что каждый доказывает:

| Флаг | Что доказывает |
| --- | --- |
| *(нет)* | Настройки станции: позывной `DEMO1 → DEMO2` и адрес мастера `192.0.2.11 → 192.0.2.12`, все прочие байты неизменны, напечатаны применённые SHA-256 обоих файлов; подтверждённый откат оператора побайтово идентичен и потребляет `previous.json`; затем внедрённый отказ службы восстанавливает оба файла в правильном порядке и не оставляет состояния pending |
| `--configure` | Страница Configuration: на нетронутой странице все Apply выключены, а нетронутая форма, отправленная всё равно, ничего не пишет и не перезапускает; изменение включает Apply, его отмена снова выключает (issue #33); пока идёт Apply `Colour Code 1 → 7`, нажатая кнопка показывает `Applying…`, а строка хода — `Writing files… Restarting radio services… N s`, затем разделы пересобираются на месте без перезагрузки, раздел DMR остаётся на прежнем месте экрана, а карточка итога перечисляет файл, перезапуски и `mmdvmhost [DMR] ColorCode: 1 → 7` (`CONFIGURE_SCREENSHOTS=<каталог>` сохраняет экраны хода и итога, настольный и телефонный); выбранный мастер BrandMeister показывает Hotspot Security до Apply, подсвеченное, пока оно пустое или `passw0rd`, и один Apply пишет введённый пароль в `[DMR Network]` и маркер, скрытый в карточке и ответе (issue #32); `Colour Code 1 → 7` меняет ровно эту строку и перезапускает DMRGateway, затем MMDVMHost; некорректное значение (`422`) и устаревшая страница (`409`) ничего не пишут; форма Remote Access Password отвергает несовпадение, затем пишет с режимом `0600` без перезапуска радиослужб и только с запланированным перезапуском службы управления |
| `--services` | Службы DMR: `ColorCode 1 → 7` и адресат `TGRewrite0` `91 → 310`, свежий GET, точное сравнение обоих INI, подтверждённый откат, а также CSRF `403`, некорректное правило `422`, устаревшая форма `409` и отсутствие лишних перезапусков |
| `--expert` | Expert Quick Edit (Apply выключен, пока значение не изменено, и после отмены правки; `ColorCode 1 → 5` со строкой хода и карточкой итога с ключом и перезапуском, без перезагрузки; один перезапуск MMDVMHost, повторное открытие показывает новое значение, неизменённые значения, отправленные всё равно, ничего не пишут, устаревшая `409`, отсутствующий CSRF `403`), Full Edit DMRGateway (Apply выключен, пока текст не изменён; пишется весь текст с сохранением `mmdvm:mmdvm 600`, перезапуск MMDVMHost, затем DMRGateway, названных в карточке итога), System Cron отклоняет запрещённый шаблон, API Keys сохраняет JWT BrandMeister на 1 КБ с режимом `0600` и без перезапусков |
| `--backup` | Скачивание классического zip (`GoSpot_Config_<узел>_<Г-М-Д>.zip`, классические имена членов, точные байты, без PHP), восстановление с сохранением режимов и правильным порядком перезапуска, классический архив `Pi-Star_Config` восстанавливает `pistar-css.ini` как `/etc/gospot-css.ini`, небезопасный архив отвергается без записей и перезапусков |
| `--css` | CSS Tool: значения по умолчанию при отсутствии файла; сохранение пишет классический файл `root:root 644` (пустое значение — как отсутствие) без перезапусков; цвет баннера и `BannerH1` видны на страницах админки и дашборде; выбор QRZ сохраняется и перечитывается; устаревшая страница `409`; Factory Reset отвергает неверное подтверждение и удаляет файл по `RESET` |
| `--factory` | Factory Reset: Cancel ничего не пишет; OK восстанавливает MMDVMHost, DMRGateway и отсутствующий YSFGateway побайтово из `gospot-defaults.zip` в том виде, в каком его собирает пакет (`radio/gospot-defaults`: значения апстрима с overlay — значение апстрима вроде `[Modem] UARTSpeed` сохраняется, позывной `NOCALL`, все режимы выключены; `FilePath` = `GOSPOT_LOG_DIR`, `FileLevel` ≥ 1, без классических путей), с сохранением владельцев и режимов, удаляет маркер контроллера и переопределение CSS и перезапускает DMRGateway, затем MMDVMHost |
| `--wifi` | Страница Wi-Fi на фикстуре `wpa_supplicant` (для этого сценария стенд переписывает `WIFI_BACKEND`): сети перечислены без ключей; сохранение без CSRF `403`; Delete и Save отправляют один POST и удаляют только выбранный блок, сохраняя `root:root 600`; при смене PSK результат совпадает с **независимо вычисленным** WPA-хешем (PBKDF2-HMAC-SHA1, 4096 раундов, 32 байта), все прочие байты сохранены; устаревшая форма в двух вкладках `409` без повторной записи; некорректный PSK блокируется на странице и даёт `422` от API; отсутствующий `wlan0` отражён в статусе; перезапусков нет |
| `--calibration` | Start удерживает MMDVMHost и запускает MMDVMCal на порту из `[Modem]`; показываются вывод и сохранённая частота; нажатия клавиш доходят до stdin MMDVMCal; второй Start — `409`; Save Offset пишет ровно `[Modem] RXOffset` (`mmdvm:mmdvm 640`, без перезапуска); устаревшая страница `409`; Stop и брошенная страница каждый раз перезапускают MMDVMHost ровно один раз |
| `--jitter` | Expert Jitter Test запускает `gospot-jittertest BM` в очищенный журнал (`root:root 644`) и показывает его; второй запуск `409`; неизвестная группа `400`; без группы используется DMR+; перезапусков нет |
| `--dstar` | Панели D-Star для обоих контроллеров (информация о линках, менеджер линков, активные соединения CCS с группами и участниками StarNet; с DStarRepeater — ещё конфигурация ПО шлюза и таблицы активности); link, unlink и Text Entry каждый раз вызывают поддельный `remotecontrold` ровно один раз с точным списком аргументов, через приватный домашний каталог `0700` с файлом управления `0600`, который затем удаляется; CSRF `403`, некорректный ввод `400`, неизвестный модуль или рефлектор `422`, самоподключение не вызывает ничего; пароли шлюза не попадают ни на страницу, ни в сеть, ни в журналы |
| `--logs` | Live Logs с фикстурными дневными журналами MMDVMHost, DMRGateway и YSFGateway и одним юнитом journald (`gospot-panel`, его отдаёт `qa/fixtures/fake-journalctl`, потому что в контейнере нет journald): `#logs` без источника показывает только новые строки MMDVMHost и классическое скачивание; каждый источник показывает только свои строки и дописанную строку не позже чем через 2 с и скачивает свой файл с именем узла и датой; выбор дня показывает и скачивает вчерашний файл; значения `Password=`/`token=` замаскированы в окне, в скачивании через API и в настоящем скачивании браузером; фильтр и пауза; `source=../../etc/shadow`, неизвестный id, будущий, невозможный или неверный день и неверный курсор — `400` без чтения журнала; запросы несут только id, день, смещение и курсор; на мобильном экране 390 px ссылки `#logs-<id>` открывают свой источник без горизонтальной прокрутки, а неизвестный id возвращает классическую страницу |
| `--tgif` | Против локального HTTPS-дублёра TGIF: классическая таблица с заполнителями, затем статические и динамические группы; Set Static (добавление и удаление) и Set Dynamic (удаление) каждый раз отправляют ровно один запрос с классическим JSON и токеном `Bearer`; `TG 0` отвергается без запроса; без токена старый менеджер отправляет один `GET sessions/update/<id>/1/91` без авторизации; токена нет ни на странице, ни в телах запросов, ни в журнале службы |
| `--hoseline` | Против локального дублёра споттера: таблица под Local RF Activity перечисляет настроенные группы; Play открывает ровно один релей (споттер видел токен страницы, `Origin` и подпротокол `spotter`, затем подписку); приходят кадры μ-law и события начала и конца, статус связывает вызывающего; Stop закрывает исходящее соединение; при достижении `HOSELINE_MAX_LISTENERS` Play показывает ошибку лимита без нового релея; звук работает и без AudioWorklet; ошибок CSP нет |
| `--bm` | Страница BrandMeister против локального HTTPS-дублёра API BrandMeister (`fake_bm.py`, `BM_API_URL` переписан для стенда, MMDVMHost через DMRGateway на мастере `BM_2341`): открытая из меню админки, она показывает симплексный пир, его мастер и профиль, прочитанный без `Authorization`; Add без ключа показывает причину и ничего не отправляет; неверный ключ сохраняется `0600` через `keys-write`, и показывается `401` от BrandMeister; показывается HTTP `503`; ни один отказ не даёт сообщения об успехе и не меняет подписки; найденная по названию TG добавляется, и та же подписка удаляется — каждый раз ровно один авторизованный запрос (сверены ID пира, слот 0, TG) и повторное чтение профиля; каждый POST несёт заголовок CSRF, а POST без него получает `403`; обновление страницы ничего не повторяет; мастер, найденный по стране, после `confirm()` сохраняется через Apply страницы Configuration только с `dmrMasterHost1` и меняет ровно `Address` и `Name` DMRGateway с одним перезапуском радиослужб; ключа нет ни на странице, ни в телах запросов, ни в журналах |
| `--monitor` | YSF включён, вместо `YSFGateway` — заглушка, `MONITOR_INTERVAL=2`, `MONITOR_FAIL_AFTER=2`, `MONITOR_MODES=YSF`: монитор показывает YSF зелёным; заглушку убивают, и она один раз перезапускается через `sudo gospot-monitor` (тестовый `systemctl` это записывает), API и админка сообщают `YSF Net down since HH:MM, restarted 1×`; второй перезапуск её поднимает, строка исчезает; в журнале мастера есть строки о падении, перезапуске и восстановлении; радиофайлы и юниты DMR/MMDVMHost не тронуты. Остальные сценарии идут с `MONITOR_ENABLE=0`. |
| `--modes` | CFG-01, DMR включён, установлены значения YSFGateway по умолчанию: включение YSF показывает его раздел без записи, перезагрузки и перезапуска; одно Apply пишет `Enable=1` в `[System Fusion]`/`[System Fusion Network]` и WiresX passthrough, не трогает `[General]`, `[DMR]`, `[DMR Network]`, `[Modem]`, владельца и права; после повторного открытия через меню значение на месте; выключение YSF пишет `Enable=0` и сохраняет настройки YSF; на телефоне 390 px уход без Apply ничего не пишет. |
| `--profiles` | PROF-01: профиль A (DMR, 438.800 МГц симплекс, CC1) и профиль B (DMR выключен, YSF включён, 433.450 МГц, стартовый хост YSF00001) сохраняются со страницы Configuration (JSON 0600, владелец `gospot-wizard`, только `PROFILE_CONTROLS`); A, B, A переключаются на странице Profiles кнопкой Switch карточки и диалогом подтверждения (сначала разница; после подтверждения диалог показывает строку хода, затем остаётся открытым с карточкой итога или ошибкой с пометкой об откате, issue #33): B меняет только переключатели, частоты и стартовый хост в `/etc/MMDVM-Host.ini`, DMRGateway и YSFGateway, позывной/ID/`[Modem]`/владелец и права прежние, перезапущены DMRGateway и затем MMDVMHost; A → B → A побайтово равны; повторное применение ничего не пишет; инъекция сбоя MMDVMHost — откат и сообщение об ошибке; устаревшая разница — 409; шапка админки показывает профиль и `(modified)`; карточка ON AIR показывает `modified` и Back to; Update profile после ручной правки ColorCode записывает её и обратно (без записи радиофайлов и перезапусков); закрепление сохраняется, профиль идёт первым и публикуется для `/kiosk`; меню шапки админки открывает тот же диалог; быстрая клавиша не действует при вводе, `1` переключает на B; Back to возвращает A побайтово; экспорт, импорт (неизвестный элемент — 422), переименование, удаление из меню карточки; с `PROFILES_SCREENSHOTS=<каталог>` сохраняются `profiles.png` и `profiles-mobile.png`; секретов нет в ответах, на странице и в экспорте; 1280 px и 390 px. |
| `--cli` | CLI-01: командная строка `gospot` внутри контейнера (обёртка из пакета, `MANAGEMENT_PORT` направлен на слушатель стенда, пароль администратора и сертификат в `WIZARD_CONFIG_DIR`): Colour Code на странице Configuration `1 → 7` и Quick Edit `[DMR] ColorCode 1 → 5` — сначала на странице, затем через `gospot` с той же фикстуры — дают побайтово одинаковые INI и те же перезапуски (DMRGateway, затем MMDVMHost; MMDVMHost); страница показывает значение, записанное CLI; неверное значение — `422` без записи; ключ BrandMeister API, введённый на странице и прочитанный `gospot keys set` из stdin, даёт одинаковые байты, владельца и права `/etc/bmapi.key`; без sudo команды управления отказывают; `power`, `factory-reset` и `restore` без `--yes` отказывают; `service restart` сообщает об отсутствии маршрута API; всё это время снимаются командные строки и окружения всех процессов контейнера — ни ключа, ни пароля администратора нет ни там, ни в выводе CLI, ни в журналах служб |
| `--setup` | WIZ-01, быстрая настройка, с заводским паролем админки `raspberry`: свежее состояние (Factory Reset из упакованного `gospot-defaults.zip`, маркера нет, затем маркер, который создаёт `seed-configs`, как postinst `gospot-radio`; заводской позывной `NOCALL`); `/manage/` открывает `#setup`; станция (пустой позывной и `M1ABC` отклоняются, имя DMR ID из фикстуры `DMRIds.dat`), модем (сгруппированный список с поиском, порт, *Check modem* сообщает, что MMDVMHost не запущен, и ничего не запускает), частота (предупреждение о диапазоне; Duplex сразу показывает RX/TX с предупреждением про 1 Гц; обратно Simplex), режимы DMR и YSF добавляют свои шаги, DMR (мастер BrandMeister открывает Hotspot Security, подсвеченный, пока не задан), стартовый рефлектор YSF, безопасность (заводской пароль обязательно сменить; несовпадение отклоняется), итог (маскированный план платы; до Apply ничего не пишется и не перезапускается); один Apply: файлы, один перезапуск радио, включён `mmdvmhost.service`, сохранён профиль `DMR+YSF 433.450`, пароль записан `0600` последним и запланирован перезапуск HTTPS; секретов нет ни в одном ответе, на странице, в хранилище браузера, в сохранённом профиле и в журналах служб; после этого админка остаётся админкой. Затем снова свежее состояние и те же значения в Configuration (её баннер ведёт на мастер): отправленная форма та же, все файлы конфигурации, маркер и файл пароля побайтово совпадают, перезапуски и включённые юниты те же. Наконец *Profiles → New with Quick Setup* (частота, только YSF) сохраняет профиль без Apply — без записи и перезапусков. `SETUP_SCREENSHOTS=<каталог>` сохраняет каждый шаг в 1280 px и 390 px (`docs/screenshots/setup-*.png`). |
| `--update` | Уведомление об обновлении: `fake_repo.py` отдаёт apt-репозиторий GoSpot, подписанный одноразовым ключом, который создаёт `run.sh` (`gospot 0.12.9-1`, `gospot-radio 0.12.8-1`); файл источника стенда называет этот ключ в `Signed-By`, а фикстура статуса dpkg содержит оба пакета версии `0.12.8-1`. Первая загрузка админки заставляет панель состояния ровно один раз скачать `InRelease` (настоящий `gpgv`) и `Packages` (SHA256 из `InRelease`) с User-Agent `GoSpot-update-check`; шапки `/manage/` и страницы Power показывают `Update available: 0.12.9-1` со ссылкой на `/manage/#update`; страница Update перечисляет оба пакета с установленной и доступной версиями и уведомления в шапке не имеет; `Update` в `/api/dashboard` совпадает; после перехода статуса dpkg на `0.12.9-1` уведомление пропадает без нового запроса; ошибок проверки в журнале нет; файлы радио и юниты не тронуты. `UPDATE_SCREENSHOTS=<каталог>` сохраняет шапку админки в 1280 px и 390 px и страницу Update. |
| `--preview` | Собирает и запускает `preview.go` как loopback-шлюз HTTP и печатает его адрес для ручного осмотра. В релиз не входит и для настоящей платы не предназначен |

Как устроена изоляция — и, значит, что означает результат:

* **Выделенная сеть Docker `--internal`** и контейнер на каждый запуск,
  собранный из `qa/real-write/Dockerfile` (`debian:bookworm-slim` плюс
  `python3` и `sudo`, с системными пользователями `gospot-wizard` и `mmdvm`),
  с ограничением числа процессов. Внутренняя сеть не публикует портов, поэтому
  релей на `socat` перебрасывает сырые байты TLS на loopback — TLS и
  аутентификация по-прежнему терминируются на настоящем Go-сервере.
* **Никакой системной шины хоста.** Заглушка `systemctl` внутри контейнера
  общается через один смонтированный Unix-сокет с `qa/real-write/bridge.py` на
  хосте, который принимает только `(dmrgateway|mmdvmhost).service (ok|fail)` и
  перезапускает лишь два одноразовых юнита `systemd-run --user` этого запуска.
  Отказ создаётся тем, что тестовая служба завершается с ненулевым кодом, а
  восстановление требует подтверждения от самого systemd.
* Файлы конфигурации — копии INI-фикстур из
  `image/stage-mmdvm/00-install/files/` с тестовыми идентификаторами,
  владелец `mmdvm:mmdvm`. Учётные данные генерируются на каждый запуск.
* Используются только настоящие артефакты: интерфейс либо собирается заново,
  либо берётся из релиза, переданного через `--dist`; Go-бинарник
  кросс-собирается из `panel/`; четыре помощника копируются из
  `panel/helper/` и **сверяются по SHA-256 внутри контейнера**; файл sudoers
  генерируется из `debian/sudoers` и проверяется через `visudo -c`.
* Проверки не зависят от интерфейса: оба радио-INI сравниваются побайтово с
  отдельно построенным эталоном, история перезапусков читается из собственного
  журнала событий контейнера, и проверяется отсутствие остатков
  `previous.json`/`pending.json`.

Доказательства — строки `PASS …` на stdout вместе с применёнными
SHA-256-дайджестами, строкой проверки хешей интерфейса, строкой кода
HTTPS-ответа и результатами systemd по каждому перезапуску. При сбое скрипт
выводит результаты служб и журнал службы, а Python-обвязка печатает страницу и
консоль браузера. Всё временное удаляет обработчик `EXIT` (контейнеры, сеть,
пользовательские юниты и рабочий каталог); Docker-образ стенда сохраняется,
чтобы повторный запуск был быстрым.

Требования: Docker, Go, npm с локальными зависимостями, Chromium и
совпадающий по версии ChromeDriver, Python 3, OpenSSL, `socat` и работающий
`systemctl --user` под Linux. Первому запуску нужен доступ к пакетам Debian,
чтобы собрать контейнер.

## 6. CI

`.github/workflows/deb-release.yml`, *Build and publish GoSpot Bookworm debs*,
запускается **на каждый push в ветку** (`on: push`, `branches: ['**']`; не на
push тега, так что тег `v*` своей сборки не запускает; задания сборки
пропускаются при удалении ветки). Права верхнего уровня —
`contents: read`.

Задание `build` на `ubuntu-24.04` делает checkout без submodule-ей и без
сохранения учётных данных, настраивает Node 22 (кеш npm по
`dashboard/package-lock.json`) и Go из `panel/go.mod`, выполняет список
тестов из §5, ставит `qemu-user-static`, собирает пакет дашборда с
`DEB_VERSION="${base}+ci.${GITHUB_RUN_NUMBER}"`, проверяет, что получился
ровно один `gospot_*_armhf.deb` с ожидаемыми `Version` и `Architecture`,
запускает на нём `scripts/test-deb-entry` и выгружает `.deb` вместе с
`SHA256SUMS` как артефакт `bookworm-armhf`.

Задание `plan` читает `CI_RADIO_SUITES` из `gospot.conf` (через запятую,
`bookworm` и/или `trixie`; сейчас `bookworm,trixie`) и передаёт его дальше
как матрицу.

Задание `radio` запускается для каждого выпуска из этого списка,
параллельно с `build`. Оно клонирует два репозитория Pi-Star на коммитах,
закреплённых в `gospot.conf` (`REFERENCE_BINARIES_*_REPO`/`_REV`), в пути
`REFERENCE_BINARIES_*_DIR` (только ради инструментов `sbin`,
`platformDetect.sh` и прошивок), прогоняет на них тесты
радиочасти и `radio/defaults/refresh --check` (только для первого выпуска), регистрирует QEMU для armv7 и берёт
собранные из исходников программы и демоны D-Star этого выпуска из кеша
(ключи `radio-src-<выпуск>-` и `radio-dstar-<выпуск>-` плюс stamp сборки;
первый запуск для выпуска и stamp собирает их в armv7-контейнере
`debian:<выпуск>-slim`, это долго). Затем
выполняется `radio/build-deb <выпуск>`: первый выпуск списка получает ту же
версию `+ci.<запуск>`, что и `gospot`, каждый следующий — `+ci.<запуск>+<выпуск>`
(`0.7.0-1+ci.42+trixie`), чтобы обе сборки поместились в один релиз и в один
пул apt-репозитория. `radio/build-deb` отказывается работать с деревьями
бинарников не на закреплённых коммитах и берёт `HostFilesUpdate.sh` из
`client/` репозитория `gospot-hostfiles` на коммите `HOSTFILES_CLIENT_REV`.
Задание проверяет поля пакета, наличие в нём `HostFilesUpdate.sh` и через
`radio/test-deb` — что каждая программа установленного пакета запускается, и
выгружает его как артефакт `radio-<выпуск>`.

**Сборки для Trixie включаются этим флагом.** `trixie` стоит в
`CI_RADIO_SUITES` с тех пор, как gospot-repo относит сборки `+trixie` к своему
выпуску `trixie`, а сборки без суффикса — к `bookworm`; каждый релиз версии
несёт обе (`gospot-radio_<версия>+trixie_armhf.deb` и сборку для Bookworm), и
образ в CI собирается со сборкой для Trixie. До такого разделения репозиторий
клал каждый `.deb` релиза в `bookworm`, где сборка для Trixie заменила бы
сборку для Bookworm, поэтому флаг не должен опережать gospot-repo. Тот же
`radio/build-deb trixie` использует и локальная сборка образа.

Задание `release` ждёт их все. Оно берёт всю историю с тегами и сначала
выполняет `scripts/release-notes version`: `Version` в
`dashboard/debian/control` и `radio/debian/control` должны совпадать, иначе
задание падает, ничего не опубликовав; `0.12.9-1` — это версия релиза
`0.12.1` (эпоха и ревизия Debian отбрасываются; версия не вида
`<major>.<minor>.<patch>`, например `0.13.0~rc1-1`, релиза версии не
получает). Затем оно повторно проверяет сумму пакета дашборда, пишет
`SHA256SUMS` с одной строкой для `gospot` и по строке на каждую сборку
`gospot-radio` и публикует:

* **На каждый push — пре-релиз** под тегом этого запуска
  `deb-<номер запуска>-<первые 12 символов коммита>` (заголовок
  `Bookworm+Trixie armhf · build <запуск>`), создавая его или перезаписывая
  файлы с `--clobber`, если тот же тег используется повторно. Это кандидаты
  CI любой ветки; `install-release deb-…` ставит их на пилотную плату.
* **На ветке по умолчанию, один раз на версию, — релиз `v<версия>`**
  (`v0.12.1`, заголовок `GoSpot 0.12.1`, отмечен *latest*, тег на коммите
  push) с теми же `.deb` и `SHA256SUMS`, если релиза с таким именем ещё нет.
  Следующий push с той же версией получает только пре-релиз; тег
  `v<версия>` без релиза не трогается, а в журнал идёт предупреждение.
  Задание выполняется по одному на ветку, так что два push одной версии не
  создадут его дважды. Описание пишет `scripts/release-notes`: темы коммитов
  с предыдущего тега `v*` (до первого — с коммита, установившего предыдущую
  версию), сгруппированные на версии (темы `Release x.y.z: …`), новое,
  исправления, документацию и сборку/тесты/CI по формулировке, без слияний и
  без коммитов `[skip ci]`, `Evidence:` и `Backlog`; затем как установить
  (apt, ссылки на `.deb` по выпускам, `install-release v<версия>`) и
  `SHA256SUMS`. Заголовки и текст установки — на английском и русском; темы
  коммитов — как написаны (по-английски).

Если оно создало `v<версия>`, то отправляет `repository_dispatch`
(`gospot-release`) apt-репозиторию из ключа `APT_REPO_GITHUB` в
`gospot.conf` ([gospot-repo](https://github.com/shaposhnikoff/gospot-repo)),
который публикует только релизы `v*`, чтобы тот опубликовал новую версию
сразу, а не на ежечасном прогоне. Вызов идёт от GitHub App владельца
(REPO-02): секреты `GOSPOT_REPO_APP_ID` и `GOSPOT_REPO_APP_PRIVATE_KEY`
выпускают токен установки на час (`actions/create-github-app-token`) только
для gospot-repo, где у приложения право *Contents: Read and write*, а больше
нигде прав нет. Без секретов или при ошибке шаг оставляет предупреждение,
задание релиза всё равно успешно, а релиз публикует ежечасный прогон.

Таким образом у каждого коммита есть пре-релиз с **обоими пакетами** и их
`SHA256SUMS`, а у каждой новой версии в `main` — релиз `v<версия>`. Новейшая
версия всегда по адресу <https://github.com/shaposhnikoff/gospot-radio/releases/latest>
(`RELEASE_GITHUB` в `gospot.conf`); пре-релизы никогда не бывают *latest*.

Релизы до 2026-11-28 были только `deb-*`. Они остаются, отмеченные как
пре-релизы, а `v0.12.1` создан из файлов `deb-24-d427e2004da5` скриптом
`scripts/migrate-releases.sh` (по умолчанию пробный прогон, `--apply` —
выполнить: создаёт `v<версия>` из новейшего релиза `deb-*` или
`--from deb-…` с описанием с первого релиза `deb-*`, на это время отключая
workflow сборки, затем отмечает каждый релиз `deb-*` как пре-релиз).

Создав `v<версия>`, задание также запускает для него `image.yml` (для этого у
задания есть право `actions: write`): `workflow_dispatch` от `GITHUB_TOKEN`
запускает прогон, а событие релиза — нет. Если вызов не удался, остаётся
предупреждение с командой для ручного запуска. Затем образ ОС релиза
собирается из его пакетов, проверяется и прикладывается к нему
([Образ в CI](#образ-в-ci)); локальная сборка (`image/build.sh`) остаётся
поддерживаемой.

## 7. Деплой релиза на плату

Поддерживаемые пути устанавливают **опубликованные проверенные пакеты** — без
синхронизации исходников и без пересборки на плате:

```sh
cd dashboard
scripts/install-release v<major>.<minor>.<patch>                    # один релиз версии (v0.12.1)
scripts/install-release deb-<номер запуска>-<12 символов коммита>   # один пре-релиз CI (любая ветка: кандидаты)
scripts/install-release --apt                                       # новейшие версии из apt-источника платы
```

**Режим релиза.** Тег должен соответствовать `^v[0-9]+\.[0-9]+\.[0-9]+$` или
`^deb-[0-9]+-[0-9a-f]{12}$`; в обоих видах лежат одинаковые по составу файлы.
Скрипт скачивает `SHA256SUMS` и все перечисленные в нём `.deb` из этого релиза
GitHub репозитория `RELEASE_GITHUB`: ровно один `gospot` и по одному `gospot-radio` на выпуск (сборка без
суффикса — для первого выпуска из `CI_RADIO_SUITES`, `…+trixie` — для
Trixie). Он проверяет дайджесты, сверяет поля `Package` и `Architecture`
каждого пакета, печатает тег релиза, контрольные суммы и то, какой
`gospot-radio` для какого выпуска, и передаёт пакеты по SSH на `DEPLOY_HOST`
из настроек (`gospot3`) с `BatchMode=yes` и `StrictHostKeyChecking=yes`.
Плата ставит `gospot` и `gospot-radio` своего `VERSION_CODENAME` и
отказывается от релиза, где такого нет (сборка для Bookworm никогда не
попадает на Trixie).

**Режим `--apt`** — то, как плата получает предлагаемое apt-репозиторием,
ровно как страница Update или `apt upgrade`. Ему нужен источник
`APT_SOURCE_FILE`, который добавляет пакет `gospot`; без него скрипт
отказывается ещё до запуска apt. Он выполняет `apt-get update`, печатает
`apt-cache policy gospot gospot-radio`, ставит оба пакета одним
`apt-get install gospot gospot-radio` и требует, чтобы установленные версии
совпали с увиденными кандидатами (apt не понижает версии, поэтому плата с
более новой сборкой ветки падает здесь, а не остаётся на ней молча).

В обоих режимах плата сначала проверяет имя узла и архитектуру, делает
снимок **до** (SHA-256, владелец, группа и режим обоих радио-INI плюс
`ActiveState` и `InvocationID` у `mmdvmhost.service` и `dmrgateway.service`),
ставит пакеты через `sudo -n apt-get install` (а не `dpkg -i`, чтобы
недостающая на плате зависимость пришла из архива; с `--force-confold`, чтобы
`gospot.conf` платы остался, а `postinst` дописал в него новые ключи),
выполняет `dpkg -V gospot gospot-radio`, допуская только строку conffile,
проверяет активность `gospot-stage`, `gospot-wizard`, `gospot-panel` и
`gospot-hostfiles.timer` (радиослужбы остаются в том состоянии, в каком
были), дожидается, пока слушатель управления ответит `401` без учётных данных
с собственным сертификатом платы, а страница оператора побайтово совпадёт с
установленным `index.html` (каждая проба раз в секунду, не больше
`DEPLOY_READY_SECONDS` раз: перезапущенные установкой слушатели на мгновение
отказывают в соединении или обрывают рукопожатие TLS, а `curl --retry` это
не покрывает), и делает снимок заново, требуя, чтобы он не изменился:

```
PASS both packages installed (release): operator bytes match; both radio INIs,
     ownership, modes, unit states and InvocationIDs unchanged
```

Проверка, которая не прошла, печатает `FAIL <проверка>` и вывод команды, и
скрипт завершается с кодом 1. Изменившийся снимок печатает `FAIL radio
state`, разницу снимков до/после и журнал обоих радиоюнитов с первого
снимка. Сравнение строгое: радиоюнит, неактивный потому, что его пропускает
`ExecCondition` (например, `dmrgateway.service` при выключенной сети DMR),
всё равно получает новый `InvocationID` при каждой попытке его запустить. По
0.12.6 включительно `gospot-watchdog` «перезапускал» такие юниты раз в
несколько минут, и прогон, во время которого это случалось, падал с
`+InvocationID=…` у этого
юнита и строкой журнала `Skipped due to 'exec-condition'` (issue #29, оба
неудачных прогона на gospot3 2026-11-28); теперь watchdog сначала спрашивает
тот же `gospot-radio-condition` и такие юниты не трогает. Если что-то ещё
запустит радиоюнит во время установки, прогон упадёт, как и должен.

Остальные скрипты в дереве — вспомогательные для разработки, а не пути
релиза, и каждый об этом говорит: `panel/deploy.sh` и
`panel/deploy-wizard.sh` ставят свежесобранный бинарник и сгенерированный
юнит на фиксированную пилотную плату (см. `panel/README.md` и
`panel/WIZARD.md`); `scripts/release-gospot3` объединяет проверки, сборку и
оба этих скрипта; `scripts/deploy-gospot3` управляет Python-сервером staging
под `/opt/gospot-stage/` и не ставит никакого пакета. Перевод платы с
апстрим-раскладки радиочасти на раскладку Pi-Star — это
`radio/migrate-board <gospot-radio_*.deb>`, который делает резервные копии,
имеет откат через `trap … ERR` и до объявления успеха проверяет баннер модема
и вход в мастер DMR.

Не выдавайте деплой нативной части за установку полной админки и не меняйте
работающую Raspberry ради теста — прогоны с записью, отказами и откатами
выполняются на изолированных фикстурах.

## 8. Правила, которые должен соблюдать участник

1. **Никакого PHP.** Ни в исходниках, ни в пакетах, ни в зависимостях, ни во
   время работы; ни один шаг сборки или установки не должен требовать PHP,
   PHP-FPM или старого PHP docroot. Перенос нельзя заменить оболочкой вокруг
   PHP, iframe, проксированием PHP-страницы или ссылкой на старую админку либо
   другую плату — каждая функция должна работать через собственный интерфейс и
   API GoSpot на целевом узле. `Pi-Star_DV_Dash` ревизии `10bf34c9` остаётся
   неизменяемым внешним эталоном; он не входит в продукт, его пакет и
   обязательный runtime. Это проверяют `scripts/audit-native.mjs`,
   собственные проверки сборки радиопакета и `image/verify-artifact.sh`.
2. **Пути — только в `gospot.conf`.** Новый путь, порт или параметр
   **сначала** добавляется в `dashboard/gospot.conf` с комментарием, и
   только потом читается из кода. Зашивать такие значения в код, скрипты,
   юниты, `sudoers` или тесты запрещено; `sudoers` и drop-in юниты
   генерируются при сборке. Исключения — только путь самого установленного
   файла настроек и штатные утилиты ОС. `panel/config_test.go` загружает
   репозиторную копию, а `scripts/test-native-runtime.mjs` сверяет её с
   упакованной. Формат остаётся строгим: `KEY=value` по строке, `#` —
   комментарий, без кавычек, пробелов и подстановок, чтобы Bash, Go и Python
   читали файл одинаково. После правки файла на плате перезапустите
   `gospot-panel`, `gospot-wizard` и `gospot-stage`; новый ключ дописывается в
   изменённый вручную conffile через `gospot-conf-merge` при обновлении.
3. **Модуль закрывается только зелёными тестами.** Когда страница, раздел,
   помощник или пакет готов, напишите тесты и проверьте **весь** его
   функционал, прежде чем идти дальше: юнит-тесты Go, Python-помощников и
   фронтенда на каждое правило записи, отказ и откат; затем сквозной прогон в
   Chromium на изолированном стенде (открыть → изменить → сохранить → открыть
   заново, с независимой сверкой файлов, прав и перезапусков служб); затем
   сборку пакета, `scripts/test-deb-entry` и проверку на пилотной плате без
   вреда для радиочасти. Красный тест чинится сейчас, а не потом.
4. **Сохраняйте классический вид и быстродействие.** Дашборд, админка и все
   разделы повторяют разметку эталона, порядок блоков, подписи, цвета и
   правила раскраски. Отклоняйтесь только ради безопасности или
   работоспособности. Страница опрашивает одну JSON-точку; журналы читает один
   долгоживущий обработчик; INI перечитываются только при изменении; ничего не
   запускает `grep` или `tail` на каждый запрос.
5. **Всегда два языка.** Каждый документ существует как `<имя>.md` и
   `<имя>.ru.md`, и правка одного без второго считается незаконченной.
6. **Фиксируйте доказательства, а не утверждения.** Сохраняйте команду,
   фактический вывод и код завершения; явно различайте показ поля, успешную
   файловую запись на стенде, моделируемую команду и действие, подтверждённое
   на железе. Никогда не публикуйте пароли, PSK и токены.
