# Установка GoSpot

English version: [INSTALL.md](INSTALL.md) · Обзор: [../README.ru.md](../README.ru.md)

Есть два пути:

1. **[Записать образ GoSpot](#1-запись-образа)** — готовая система Raspberry Pi
   OS Lite Trixie (Debian 13) armhf, оба пакета уже установлены.
2. **[Поставить два пакета](#2-установка-пакетов-на-готовую-систему)** на уже
   работающую Raspberry Pi OS (Bookworm или Trixie), в том числе на
   существующую плату Pi-Star, — из подписанного apt-репозитория, чтобы
   следующие релизы приходили через `apt upgrade` и страницу Update.

Дальше пройдите **[чек-лист после установки](#3-после-установки)**.
Новые релизы в обоих случаях приходят одинаково: **[обновление](#4-обновление)**.

Любой путь ниже — это настройка из файла
[`dashboard/gospot.conf`](../dashboard/gospot.conf), на плате это
`/etc/gospot/gospot.conf`. Если вы меняли настройку, подставляйте своё
значение, а не напечатанное здесь по умолчанию.

---

## 1. Запись образа

### Где лежит файл образа

**Из релиза.** К каждому релизу `v<версия>` приложен образ этой версии: его
собирает CI (`.github/workflows/image.yml`) из двух пакетов самого релиза и
проверяет офлайн-проверкой и проверкой запуском:
<https://github.com/shaposhnikoff/gospot-radio/releases/latest>, раздел
*Assets*:

```
gospot-trixie-armhf-<версия>.img.xz            # сам образ
gospot-trixie-armhf-<версия>.img.xz.sha256     # контрольная сумма
gospot-trixie-armhf-<версия>.manifest          # коммит pi-gen, коммит исходников, версии пакетов
image-verify-<версия>.txt, image-boot-<версия>.txt   # протоколы обеих проверок
```

В описании релиза образ и его SHA-256 указаны в разделе *OS image · Образ ОС*.
Перед записью сверьте сумму скачанного файла:

```sh
sha256sum -c gospot-trixie-armhf-<версия>.img.xz.sha256
```

У только что созданного релиза образа может ещё не быть: сборка образа
начинается сразу после релиза и идёт около четверти часа
([BUILD.ru.md](BUILD.ru.md#образ-в-ci)).

**Локальная сборка.** Требования к машине и запуск `./image/build.sh` описаны
в [`image/README.md`](../image/README.md). Каждый запуск создаёт новый каталог
внутри `IMAGE_BUILD_PARENT` (по умолчанию `/var/tmp`), вне репозитория:

```
/var/tmp/gospot-trixie-armhf-build.XXXXXXXXXX/pi-gen/deploy/
├── image_<дата>-gospot-trixie-armhf.img.xz           # сам образ
├── image_<дата>-gospot-trixie-armhf.img.xz.sha256    # контрольная сумма
└── image_<дата>-gospot-trixie-armhf.manifest         # коммит pi-gen, коммит исходников, версии пакетов
```

`gospot-trixie-armhf` — это `IMAGE_NAME`, `<дата>` подставляет pi-gen. Сумма
сверяется так же:

```sh
cd /var/tmp/gospot-trixie-armhf-build.*/pi-gen/deploy
sha256sum -c image_*-gospot-trixie-armhf.img.xz.sha256
```

Храните `.manifest` и `.sha256` вместе с образом: закреплённые коммиты
фиксируют входные данные сборки, но пакеты Raspberry Pi OS, ядро и прошивка
берутся из живого архива, поэтому две сборки одних и тех же исходников не
совпадают побайтово.

### Запись на карту

**Raspberry Pi Imager** — *Choose OS* → *Use custom*, выбрать файл `.img.xz`,
выбрать карту, записать. Экран настройки Imager (имя узла, пользователь,
Wi-Fi, ключ SSH) работает: в образе оставлен cloud-init из Raspberry Pi OS.
Если ничего не настраивать, применятся значения самого образа.

**`dd`** — вместо `/dev/sdX` подставьте устройство карты и проверьте его
дважды (`lsblk`): `dd` ничего не переспросит.

```sh
xz -dc image_<дата>-gospot-trixie-armhf.img.xz \
  | sudo dd of=/dev/sdX bs=4M conv=fsync oflag=direct status=progress
sync
```

### Первая загрузка

Ни один секрет не общий у плат, записанных с одного образа. При первой загрузке,
до запуска службы администрирования:

- **Ключи хоста SSH** генерирует сама Raspberry Pi OS (в образе их нет).
- **`gospot-firstboot.service`** (`/usr/local/sbin/gospot-firstboot`) удаляет
  всё из `/etc/gospot/wizard`, затем создаёт приватный ключ TLS и
  самоподписанный сертификат именно этой платы (`CN=gospot`, в SAN — имя узла и
  текущие адреса) и задаёт заводской пароль веб-админки. Маркер
  `/var/lib/gospot-firstboot/done` пишется последним, поэтому прерванная первая
  загрузка просто повторится при следующей.
- Запускаются службы панели (`gospot-panel`, `gospot-wizard`, `gospot-stage`) и
  таймеры справочников. Через минуту после загрузки
  `gospot-hostfiles-missing.timer` видит, что справочников в образе ещё нет, и
  скачивает их (списки серверов и групп, `DMRIds.dat`): при наличии сети они
  появляются в `/usr/local/etc` через несколько минут после первой загрузки.
  Без сети попытка повторяется каждые 10 минут (`HOSTFILES_MIN_INTERVAL`)
  около шести часов, дальше их скачает суточный `gospot-hostfiles.timer`.
  **Радиоюниты остаются выключенными** до первого Apply в Configuration с
  выбранным Radio/Modem Type и режимом (ниже).

Через минуту-две:

| Куда | Адрес | Пользователь | Пароль |
| --- | --- | --- | --- |
| SSH и консоль | `gospot.local` | `gospot` | `raspberry` |
| Операторская панель | `http://gospot.local:8789/` | — | — |
| Настенное табло | `http://gospot.local:8789/kiosk` | — | — |
| Админка | `https://gospot.local:8788/manage/` | `gospot` | `raspberry` |

Если mDNS в вашей сети не работает, подставьте IP-адрес платы вместо
`gospot.local`.

```sh
ssh gospot@gospot.local        # пароль: raspberry
```

Сертификат админки самоподписанный, браузер предупредит. Сверьте отпечаток на
самой плате, прежде чем доверять:

```sh
openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout -fingerprint -sha256
```

### Быстрая настройка при первом запуске

Когда вы впервые открываете админку (`https://<плата>:8788/manage/`) на плате,
которая ещё не настроена — позывной заводской `NOCALL` (`M1ABC` на платах
прежних версий) или пустой либо не
выбран **Radio/Modem Type**, — вместо неё открывается **Quick Setup**
(`/manage/#setup`): шесть коротких шагов (станция, модем, частота, режимы с
коротким шагом на каждый режим, безопасность, итог) и один *Apply*. Заводской
пароль `raspberry` мастер меняет по ходу, так что разделы ниже он делает за
вас; см. [OPERATION § 4.18](OPERATION.ru.md#418-быстрая-настройка-quick-setup).
*Skip, I'll use Configuration* открывает классическую страницу (браузер
запоминает выбор); пока плата не настроена, страницы Configuration и админки
показывают ссылку на мастер. Без браузера те же вопросы задаёт в терминале
`sudo gospot setup`.

### Сразу смените пароль

Откройте **Configuration → Remote Access Password**, введите пароль и нажмите
*Set Password*. Одна форма меняет и пароль веб-админки, и пароль системной
учётной записи `gospot`. Заводской `raspberry` не принимается, как и в
Pi-Star; HTTPS-служба перезапустится через пару секунд, и браузер спросит
новые данные.

### Первая настройка

Это делает Quick Setup (выше); вручную — откройте **Configuration**. Радиопакет уже создал маркер контроллера
`/etc/dstar-radio.mmdvmhost` (MMDVMHost, `[Modem]` с пустым `Hardware=`),
поэтому страница сразу показывает **MMDVMHost Configuration** с
переключателями режимов. **Radio/Modem Type** показывает `--`: выберите свой
модем, включите нужные режимы, задайте позывной, DMR ID и частоту и нажмите
*Apply Changes*. Выбор модема хранится в маркере (как и пароль хотспота
BrandMeister, когда вы его зададите).

Сначала выберите **Radio/Modem Type**: Apply, после которого включён режим, а
тип модема не выбран, отклоняется (`Radio/Modem Type: choose your modem first
...`, ничего не записывается) — без порта модема, который записывает выбор
типа модема, MMDVMHost не запускается (issue #30). Пока тип модема не выбран,
страница показывает жёлтый баннер `No modem selected` и подсвечивает строку
(issue #31).

### Включите радиослужбы

Радиоюниты специально поставлены выключенными: ненастроенный хотспот не должен
выходить в эфир. Первый Apply, после которого включён режим MMDVMHost и выбран
тип модема, перезапускает радиоюниты и **включает** `mmdvmhost.service` и
`gospot-watchdog.service` — как классический образ Pi-Star запускает их при
загрузке; `mmdvmhost.service` запускает шлюзы включённых режимов (каждый юнит
сам проверяет свои условия запуска, как это делали классические обработчики
служб). Замаскированный вами или уже включённый юнит не трогается. Вручную:

```sh
sudo systemctl enable --now mmdvmhost.service     # контроллер и нужные ему шлюзы
systemctl status mmdvmhost.service ysfgateway.service
journalctl -u dmrgateway -n 3 --no-pager          # почему шлюз не запустился
```

systemd сам запускает каждый демон и перезапускает упавший. MMDVMHost работает
на переднем плане своего юнита, поэтому упавший при запуске (нет порта модема,
модем не отвечает) — это **failed**-юнит с причиной в `journalctl -u
mmdvmhost`, который перезапускается каждые 5 секунд; `sudo gospot doctor` и
монитор сетей панели показывают его последнюю строку ошибки. После Apply
страница Configuration перезапускает юниты.

**Обновление платы с GoSpot 0.5 и старше** (демоны ещё запущены старыми
shell-обработчиками): выполните один раз, это несколько секунд без эфира —

```sh
sudo gospot-radio-takeover --check   # покажет демоны, работающие вне своих юнитов
sudo gospot-radio-takeover
```

### Модем и UART

Образ уже подготовил последовательный порт GPIO для модема-платы:
`enable_uart=1` в `/boot/firmware/config.txt`, в
`/boot/firmware/cmdline.txt` нет `console=serial0`, а
`serial-getty@ttyAMA0.service` и `serial-getty@serial0.service` замаскированы.
Для MMDVM_HS или ZUMspot больше ничего не нужно — только выбрать верный
**Radio/Modem Type** в Configuration, который заодно задаёт порт
(`/dev/ttyAMA0` для платы на GPIO, `/dev/ttyUSB0` или `/dev/ttyACM0` для
USB-модема). `sudo gospot-findmodem` покажет, что он нашёл.

---

## 2. Установка пакетов на готовую систему

Raspberry Pi OS Bookworm или Trixie, armhf, Raspberry Pi 2 Model B или новее.

### Из apt-репозитория

Основной способ. Подписанный репозиторий
[gospot-repo](https://github.com/shaposhnikoff/gospot-repo) по адресу
<https://shaposhnikoff.github.io/gospot-repo/> (`APT_REPO_URL`) содержит все
релизы версий (`v0.12.1`, …), собранные из `main`, в выпусках `bookworm` и
`trixie`; пре-релизы CI `deb-…` туда не попадают. Добавьте его
один раз и поставьте оба пакета:

```sh
sudo curl -fsSL https://shaposhnikoff.github.io/gospot-repo/gospot.gpg \
  -o /usr/share/keyrings/gospot.gpg
. /etc/os-release
cat <<SRC | sudo tee /etc/apt/sources.list.d/gospot.sources
Types: deb
URIs: https://shaposhnikoff.github.io/gospot-repo
Suites: $VERSION_CODENAME
Components: main
Signed-By: /usr/share/keyrings/gospot.gpg
SRC
sudo apt update
sudo apt install gospot gospot-radio
```

Проверьте ключ, прежде чем ему доверять: отпечаток должен быть
`BAE2 BDB8 5D5A A85A CC6C 174F 94D8 D3BA 03C7 0201`
(`APT_REPO_KEY_FINGERPRINT`; `gpg --show-keys /usr/share/keyrings/gospot.gpg`).
Пакеты — те же файлы, что в релизах GitHub.

**Bookworm и Trixie** получают каждый свою сборку `gospot-radio`: в выпуске
`trixie` — сборка `…+trixie` (`CI_RADIO_SUITES`, см.
[BUILD.ru.md](BUILD.ru.md#6-ci)), в выпуске `bookworm` — сборка без
суффикса; `gospot` в обоих — один и тот же файл. Сборку для Bookworm на
Trixie не предлагают никогда: её D-Star-демоны не совпадают с библиотеками
Trixie с 64-битным `time_t`.

**Дальше** `sudo apt update && sudo apt upgrade` — или страница **Update**
панели, которая делает то же самое, — ставит каждый новый релиз GoSpot. Ваш
`gospot.conf` и конфигурации радиослужб сохраняются, как при любом
обновлении.

**После обновления панель состояния слушает только loopback.** У
`gospot-panel` (`PANEL_PORT`, 8787: `/api/dashboard`, `/api/status`,
`/metrics`) нет входа. Выпуски до `PANEL_LISTEN_ADDRESS` слушали все
интерфейсы; обновление дописывает в ваш `gospot.conf`
`PANEL_LISTEN_ADDRESS=127.0.0.1` (неизменённый файл заменяется новым с тем же
значением), так что после него панель отвечает только на самой плате.
Панель оператора и админка продолжают работать: они читают панель на плате.
Если Prometheus опрашивает `http://<плата>:8787/metrics`, откройте доступ
снова — либо только к метрикам на отдельном порту, либо ко всей панели, как
раньше:

```sh
sudo sed -i 's/^METRICS_LISTEN=.*/METRICS_LISTEN=0.0.0.0:9101/' /etc/gospot/gospot.conf      # опрашивать <плата>:9101
# или: sudo sed -i 's/^PANEL_LISTEN_ADDRESS=.*/PANEL_LISTEN_ADDRESS=0.0.0.0/' /etc/gospot/gospot.conf
sudo systemctl restart gospot-panel
```

См. [OPERATION.ru.md, раздел 15](OPERATION.ru.md#15-метрики-prometheus-и-grafana).

Обновление также удаляет файл ключа BrandMeister, который прежние выпуски
держали в `/var/lib/gospot-bm/api-key` (`DASHBOARD_BM_STATE_DIR`); рабочий
ключ — `BM_API_KEY_FILE` (`/etc/bmapi.key`), он остаётся.

#### Источник, который ведёт пакет `gospot`

Пакет `gospot` ставит ключ подписи в `/usr/share/keyrings/gospot.gpg`
(`APT_REPO_KEYRING`) и при первой установке сам пишет
`/etc/apt/sources.list.d/gospot.sources` (`APT_SOURCE_FILE`) для выпуска
работающей системы (`VERSION_CODENAME` из `/etc/os-release`). Поэтому плата,
получившая GoSpot из файла `.deb` или из образа, тоже обновляется из
репозитория. Правила:

- Только на Bookworm и Trixie (`APT_REPO_SUITES`); на другом выпуске или при
  пустом `APT_REPO_URL` источник не добавляется.
- Копия файла в том виде, как его записал пакет, хранится в
  `/var/lib/gospot-apt/gospot.sources` (`APT_SOURCE_STATE`). Пока источник
  совпадает с этой копией, обновление поддерживает его актуальным (новый
  адрес или новый выпуск после перехода Bookworm → Trixie).
- **Чтобы перестать обновляться из репозитория, удалите файл.** Обновления
  его не вернут. Изменённый вами файл (например, выпуск-снимок, см. ниже)
  остаётся как есть, как и источник, добавленный вручную до установки
  пакета.
- `apt remove gospot` удаляет источник вместе с ключом, если вы его не
  меняли; `apt purge gospot` удаляет и хранимую копию, так что новая
  установка снова добавит источник.

#### Откат

Каждый релиз версии — ещё и подписанный снимок своего выпуска с именем его
тега. Укажите в `Suites:` снимок (страница репозитория перечисляет их с
версиями) и поставьте его версии:

```sh
sudo sed -i 's|^Suites: .*|Suites: bookworm/snapshots/v0.12.1|' \
  /etc/apt/sources.list.d/gospot.sources
sudo apt update
sudo apt install --allow-downgrades gospot=0.12.1-1+ci.24 gospot-radio=0.12.1-1+ci.24
```

Снимков старых релизов `deb-…` (`bookworm/snapshots/deb-9-…`) больше нет:
2026-11-28 репозиторий перешёл на релизы версий. Источник, где такой снимок
ещё указан, ломает `apt update`, пока в `Suites:` не будет снимок `v…` или
обычный выпуск.

Чтобы снова получать новые релизы, верните `Suites: bookworm` (или `trixie`).
Пока файл отличается от копии пакета, обновления его не трогают. Релизы
старше первого, в котором есть ключ репозитория, не содержат
`/usr/share/keyrings/gospot.gpg`; откат на такой релиз удаляет ключ, и
`apt update` отвергает источник GoSpot, пока вы снова не скачаете ключ
командой `curl` выше.

### Из файлов `.deb`

Без доступа к репозиторию или для CI-сборки ветки скопируйте оба файла
`.deb` на плату и установите их одной командой, чтобы `apt` разрешил
зависимости из архива Raspberry Pi OS. Новейшая версия — релиз GitHub с
отметкой *latest*, <https://github.com/shaposhnikoff/gospot-radio/releases/latest>,
с тегом `v<major>.<minor>.<patch>` и заголовком `GoSpot <версия>`; в его
описании — изменения, команды установки и `SHA256SUMS`. Кроме того, каждый
push любой ветки публикуется пре-релизом `deb-<запуск>-<коммит12>` (кандидат
CI) с файлами того же состава:

```sh
sudo apt update
sudo apt install ./gospot_0.12.8-1+ci.*_armhf.deb ./gospot-radio_0.12.8-1+ci.*_armhf.deb          # bookworm
sudo apt install ./gospot_0.12.8-1+ci.*_armhf.deb ./gospot-radio_0.12.8-1+ci.*+trixie_armhf.deb   # trixie
```

Именно одной командой: `gospot-radio` создаёт раскладку, которую настраивает
`gospot`, а при обновлении одна транзакция сразу заменяет оба установленных
пакета. На Bookworm и Trixie пакет `gospot` затем добавляет источник
репозитория, как описано выше. Сборка для Trixie называется
`gospot-radio_<версия>+trixie_armhf.deb`; файл без суффикса — сборка для
Bookworm. Описание релиза перечисляет обе с командами.

### Что создают пакеты

**`gospot`** (панель):

- `/etc/gospot/gospot.conf` — файл настроек, conffile dpkg: ваши правки
  переживают обновление. Пакет с новыми настройками допишет их в изменённую
  копию, не трогая существующие строки. После правки вручную перезапустите
  `gospot-panel`, `gospot-wizard` и `gospot-stage`.
- `/usr/lib/gospot/` — Go-бинарник `panel`, ограниченные помощники
  (`gospot-config`, `gospot-configure`, `gospot-power`, `gospot-native-update`,
  `gospot-modem`, `gospot-calibrate`, `gospot-jitter`) и средства миграции.
- `/usr/share/gospot/ui/` — веб-интерфейс.
- `/etc/sudoers.d/gospot` (права 0440, при установке проверяется `visudo -c`) —
  точный список вызовов помощников, которые службы вправе выполнить от root.
- `/lib/systemd/system/gospot-{panel,wizard,stage}.service` — включены и
  запущены; три непривилегированные системные учётные записи `gospot-panel`,
  `gospot-wizard`, `gospot-stage`.
- `/etc/gospot/wizard/` — пароль админки, ключ TLS и самоподписанный
  сертификат этой платы; создаются при установке, если их нет.
- `/var/lib/gospot` и `/var/lib/gospot-bm` — состояние помощников и кэш
  BrandMeister.
- `/usr/share/keyrings/gospot.gpg` — открытый ключ apt-репозитория GoSpot, а
  на Bookworm и Trixie — источник `/etc/apt/sources.list.d/gospot.sources` с
  хранимой копией в `/var/lib/gospot-apt/`
  ([выше](#источник-который-ведёт-пакет-gospot)).

**При чистой установке пароль админки случайный**, а не `raspberry`. Прочитайте
его один раз и смените в Configuration:

```sh
sudo cat /etc/gospot/wizard/admin-password
```

**`gospot-radio`** (радиослужбы):

- Радиобинарники в `/usr/local/bin` (MMDVMHost, DMRGateway, шлюзы
  YSF/P25/NXDN/M17/DAPNET/DGId/APRS, межрежимные мосты, «попугаи», MMDVMCal,
  MobileGPS, демоны D-Star), инструменты `gospot-*` и обработчики служб в
  `/usr/local/sbin`.
- Разделяемые библиотеки, которых нет в Debian (`libwiringPi`,
  `libArduiPi_OLED`), в `/usr/local/lib` с регистрацией через `ldconfig`.
- Системная учётная запись `mmdvm` (группы `dialout` и `tty`), каталог
  `/var/log/gospot` (`root:mmdvm`, права 0775) и `/usr/local/etc` для
  справочников и баз позывных.
- По юниту systemd на каждую службу в `/lib/systemd/system`, **все
  выключены**, и два включённых таймера справочников: `gospot-hostfiles.timer`
  обновляет списки серверов, списки групп и `DMRIds.dat` через десять минут
  после загрузки и затем раз в сутки (со случайной задержкой до двух часов);
  `gospot-hostfiles-missing.timer` скачивает их через минуту после загрузки,
  пока нет `DMRIds.dat` или `DMR_Hosts.txt`. Установка или обновление пакета
  на плате без справочников запускает эту загрузку сразу.
- `/etc/gospot-release`, если его ещё нет. Отсутствующие конфигурации
  радиослужб создаются из настроек Pi-Star по умолчанию, переписанных под
  раскладку GoSpot (в `[Modem]` MMDVMHost добавляются также `Protocol=uart` и
  `UARTPort=` с портом по умолчанию — они нужны MMDVMHost в сборке GoSpot);
  **существующие конфигурации не трогаются.**
- Маркер контроллера `/etc/dstar-radio.mmdvmhost` (`root:root`, режим 0644,
  `[Modem]` с пустым `Hardware=`: MMDVMHost, модем не выбран), если на плате
  нет ни одного маркера контроллера, — при установке и при каждом
  обновлении. Существующий маркер (`.mmdvmhost` или `.dstarrepeater`) не
  меняется никогда: в нём ваш выбор модема и пароль хотспота BrandMeister.

### Переход с существующей платы Pi-Star

**Обновления «на месте»** с классического Pi-Star или пакетов `pistar-*`
**нет**: GoSpot 0.3 — новая линия, его пакеты не объявляют
`Conflicts`/`Replaces`/`Provides` на старые и не содержат кода миграции.
Прошейте образ (раздел 1) или поставьте пакеты на чистую Raspberry Pi OS.
Сначала сделайте классическую резервную копию (Configuration >
Backup/Restore): её настройки радио восстанавливаются в GoSpot.

Плату с апстрим-раскладкой (`MMDVM-Host.ini`, журналы в journald) можно один
раз перевести на раскладку GoSpot скриптом `radio/migrate-board`: он сначала
сохраняет всё в резервную копию и откатывает изменения при любой ошибке.

Имя входа в админку — **`gospot`** (в классическом Pi-Star было `pi-star`).

### Модем и UART на готовой системе

Если модем — плата на GPIO, а система раньше не работала под Pi-Star,
освободите последовательный порт сами: пакеты не правят загрузочные файлы.

```sh
# убрать последовательную консоль из командной строки ядра
sudo sed -i -E 's/(^| )console=(serial0|ttyAMA0|ttyS0)(,[^ ]*)?( |$)/\1/g' /boot/firmware/cmdline.txt
# включить UART на GPIO
grep -q '^enable_uart=1' /boot/firmware/config.txt \
  || printf '\n[all]\nenable_uart=1\n' | sudo tee -a /boot/firmware/config.txt
sudo systemctl mask serial-getty@ttyAMA0.service serial-getty@serial0.service
sudo reboot
```

На Bookworm и более старых раскладках эти два файла могут называться
`/boot/cmdline.txt` и `/boot/config.txt`. Для USB-модемов (`/dev/ttyUSB0`,
`/dev/ttyACM0`) ничего из этого не нужно.

---

## 3. После установки

Откройте **`https://<плата>:8788/manage/`** и пройдите список сверху вниз.
Каждый раздел по кнопке *Apply* записывает свои файлы и перезапускает свои
службы.

1. **Пароль** — Configuration → *Remote Access Password*, если вы ещё не
   меняли его.
2. **Сначала модем** — Configuration → *General Configuration*:
   *Radio/Modem Type*. Он задаёт порт и скорость модема; Apply, который
   включает режим без него, отклоняется ([первая настройка](#первая-настройка)).
   Если не знаете, что подключено, поможет `sudo gospot-findmodem`.
3. **Позывной и ID** — тот же раздел: *Node Callsign* и *CCS7/DMR ID*. Без
   них ни одна сеть не заработает.
4. **Частота** — тот же раздел: *Radio Frequency* (в дуплексе — *Radio
   Frequency RX* и *TX*). Частота должна быть разрешена вашей лицензией.
5. **Режимы** — Configuration → *Control Software* (контроллер, MMDVMHost или
   DStarRepeater, и симплекс или дуплекс) и *MMDVMHost Configuration*
   (переключатели DMR, D-Star, YSF, P25, NXDN, M17 и POCSAG).
6. **Мастер DMR** — Configuration → *DMR Configuration*: *DMR Master*
   (BrandMeister, DMR+, XLX, FreeDMR, …), *DMR ESSID* и *DMR Color Code*, а
   также пароль *Hotspot Security*, который ваш мастер ждёт от этого
   хотспота (это не пароль админки и не ключ API). Для управления группами
   BrandMeister добавьте ключ API в Expert → *API Keys*.
7. **Включите службы** для выбранных режимов (см.
   [выше](#включите-радиослужбы)) и посмотрите на **Live Logs** и операторскую
   панель: мастер должен подняться, а модем — отозваться.
8. **Сделайте резервную копию** — Backup/Restore выгружает в ZIP конфигурации
   радиослужб, маркеры контроллера, ключи API, файл оформления, `RSSI.dat`,
   `hosts`/`hostname` и `wpa_supplicant.conf`. Системных паролей в архиве нет.

Калибровка, CSS Tool, проверка джиттера и настенное табло `/kiosk` доступны в
любой момент.

---

## 4. Обновление

Все пути ниже сохраняют `gospot.conf`, файлы конфигурации радиочасти и
маркер контроллера; новые настройки дописываются в `gospot.conf`. Что
изменилось в каждой версии — [CHANGELOG.ru.md](../CHANGELOG.ru.md).

**Из apt-репозитория** — плата, прошитая образом, и любая плата, на которой
пакет `gospot` добавил свой источник (Bookworm и Trixie):

```sh
sudo apt update && sudo apt upgrade
```

или **Update** в админке (`/manage/#update`): она обновляет справочники и
выполняет то же обновление ([OPERATION.ru.md, раздел
11](OPERATION.ru.md#11-update)). `apt upgrade` никогда не ставит новую
зависимость; релиз, которому она нужна, остаётся `kept back` до `sudo apt
install gospot gospot-radio`. Обновление `gospot` перезапускает три службы
дашборда; радиослужбы работают на старых программах, пока не перезапустятся
или плата не перезагрузится. Вернуться на старую версию — см.
[Откат](#откат).

**Из файлов `.deb`** — скачайте оба файла нового релиза для своего выпуска
и установите их одной командой, как в [Из файлов `.deb`](#из-файлов-deb).

**Прошивкой нового образа** — сначала сделайте резервную копию
(Backup/Restore), затем прошейте, смените пароль и восстановите копию. У
платы появятся новые ключи хоста SSH и новый сертификат TLS, поэтому SSH
предупредит о сменившемся ключе хоста: удалите старый командой
`ssh-keygen -R gospot.local` (и для IP-адреса, по которому вы заходили) и
сверьте отпечаток нового сертификата, как в [Первой
загрузке](#первая-загрузка). Профилей в резервной копии пока нет:
экспортируйте те, что хотите сохранить.

**Пилотная плата с машины разработчика** —
`dashboard/scripts/install-release v<major>.<minor>.<patch>` ставит один
релиз версии, `install-release --apt` — то, что предлагает apt-источник
платы; оба проверяют плату и состояние радиочасти до и после
([BUILD.ru.md, раздел 7](BUILD.ru.md#7-деплой-релиза-на-плату)).
