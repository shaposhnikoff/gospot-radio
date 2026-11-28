# Где GoSpot хранит настройки и секреты

[English version](FILES.md)

На плате всё лежит в обычных системных каталогах. Каждый путь ниже — это
ключ из `/etc/gospot/gospot.conf` (копия в репозитории —
[`dashboard/gospot.conf`](../dashboard/gospot.conf)); имя ключа указано в
скобках. Владельцы и права — как на плате, установленной из пакетов
(проверено на пилотной плате, 0.12.1).

Что знать, прежде чем что-то менять:

- **Секреты** — это файлы, которые читает только root (`600`) или
  служебная учётная запись, которой они нужны. Ни страница, ни ответ API, ни
  CLI, ни журнал их не показывают: они замаскированы (`<hidden>`).
- **Обновления пакетов сохраняют настройки.** `gospot.conf` объединяется
  (новые ключи добавляются, ваши значения остаются); INI радиочасти, ключи
  API, пароль админки и пара TLS при обновлении не перезаписываются.
- **Меняйте через GoSpot, а не руками**, когда это возможно (Configuration,
  Expert, `sudo gospot config set`): так значение проверяется, сохраняется
  ревизия, нужные службы перезапускаются в правильном порядке, а при сбое
  всё откатывается.

## Сам GoSpot

| Что | Путь | Владелец, права |
|---|---|---|
| Все пути, порты, юниты и адреса GoSpot | `/etc/gospot/gospot.conf` | root, `644` |
| Пароль админки (пользователь `gospot`) | `/etc/gospot/wizard/admin-password` (`WIZARD_CONFIG_DIR`) | root, `600` |
| Прежняя копия пароля админки, если есть | `/etc/gospot/wizard/admin-password.bak` | root, `600` |
| Сертификат HTTPS админки | `/etc/gospot/wizard/tls-cert.pem` | root, `644` |
| Закрытый ключ HTTPS | `/etc/gospot/wizard/tls-key.pem` | root, `600` |
| Профили настроек | `/var/lib/gospot-profiles/` (`PROFILES_DIR`) | `gospot-wizard`, `700` |
| Активный профиль, состояние монитора | `/run/gospot-monitor/` (`PROFILE_STATE_FILE`, `MONITOR_STATE_FILE`) | стирается при перезагрузке |
| Состояние страницы BrandMeister | `/var/lib/gospot-bm/` (`DASHBOARD_BM_STATE_DIR`) | `gospot-wizard`, `700` |
| Свои стили дашборда | `/etc/gospot-css.ini` (`GOSPOT_CSS_FILE`) | root, `644` |
| Журналы радиопрограмм (каждая пишет журнал только при `[Log] FileLevel` ≥ 1 и `FilePath`, равном этому каталогу) | `/var/log/gospot/` (`GOSPOT_LOG_DIR`) | — |
| Маркер однократной миграции уровней журналов (что она изменила) | `/var/lib/gospot/log-levels-migrated` (`DASHBOARD_STATE_DIR`) | root, `600` |

Пароль админки создаётся при первой загрузке (образ) или postinst пакета.
Configuration → Remote Access Password задаёт его и тем же значением пароль
пользователя Linux на плате (`GOSPOT_LINUX_USER`, `gospot`). Забыли пароль?
`sudo cat /etc/gospot/wizard/admin-password` на плате.

## Радио

Радиопрограммы хранят классические INI-файлы, поэтому классическая
резервная копия конфигурации восстанавливается в GoSpot. В них и в двух
маркерах контроллера лежат пароли сетей, поэтому их права —
**root:`gospot-radioconf`, `640`** (`RADIO_CONFIG_GROUP`,
`RADIO_CONFIG_MODE`, SEC-01): службы GoSpot и юниты радио читают их через
эту группу (`SupplementaryGroups=`), остальные локальные учётные записи — нет.

| Что | Путь |
|---|---|
| MMDVMHost: частоты, позывной, DMR ID, режимы, модем | `/etc/mmdvmhost` (`CONF_MMDVMHOST`) |
| DMRGateway: сети BrandMeister, TGIF, DMR+ | `/etc/dmrgateway` (`CONF_DMRGATEWAY`) |
| Шлюзы | `/etc/ysfgateway`, `/etc/dgidgateway`, `/etc/p25gateway`, `/etc/nxdngateway`, `/etc/m17gateway`, `/etc/dapnetgateway`, `/etc/aprsgateway`, `/etc/ircddbgateway` (`CONF_*`) |
| Мосты между режимами | `/etc/ysf2dmr`, `/etc/ysf2nxdn`, `/etc/ysf2p25`, `/etc/dmr2ysf`, `/etc/dmr2nxdn`, `/etc/nxdn2dmr` |
| D-Star | `/etc/dstarrepeater`, `/etc/ircddbgateway`, `/etc/timeserver`, `/etc/starnetserver` |
| Какой контроллер работает (MMDVMHost или DStarRepeater), тип модема (`[Modem] Hardware`) и пароль хотспота BrandMeister | `/etc/dstar-radio.mmdvmhost`, `/etc/dstar-radio.dstarrepeater` (`MARKER_*`); `gospot-radio` создаёт маркер MMDVMHost без выбранного модема, если нет ни одного, и никогда не меняет существующий |
| Удалённое управление по эфиру | `/etc/gospot-remote` (`CONF_GOSPOT_REMOTE`) |
| Значения по умолчанию для новых и сброшенных файлов: конфигурация по умолчанию каждой программы из апстрима, той ревизии, из которой GoSpot её собирает, с overlay GoSpot (`radio/defaults`) | `/usr/share/gospot-radio/gospot-defaults.zip` (`RADIO_DEFAULTS_ZIP`), часть пакета `gospot-radio` |
| Списки хостов и базы ID | `/usr/local/etc/` (`GOSPOT_HOSTS_DIR`), обновляют `gospot-hostfiles.timer` (раз в сутки) и `gospot-hostfiles-missing.timer` (через минуту после загрузки, если их нет) из [gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles) |

**Пароль Hotspot Security.** Пароль вашего хотспота в BrandMeister (не
пароль учётной записи BrandMeister) — это `Password=` в секции
`[DMR Network N]` файла `/etc/dmrgateway`, а при прямом подключении
MMDVMHost к мастеру (`Type=Direct`) — в секции `[DMR Network]` файла
`/etc/mmdvmhost`. После SEC-01 эти файлы читают только root и группа
`gospot-radioconf` (`sudo -u nobody cat /etc/dmrgateway` получает отказ).

Откуда берутся права:

- **Обновление.** Один раз на плате пакет `gospot` переводит каждый INI
  радиочасти и маркер, которые принадлежат root и доступны на чтение всем
  (классические `644`), на root:`gospot-radioconf` `640` и записывает, что
  изменил, в `/var/lib/gospot/radio-modes-migrated` (`DASHBOARD_STATE_DIR`,
  root `600`). Файл с другим владельцем или уже закрытый от остальных не
  трогается. После этого права, выставленные вами, сохраняются.
- **Новые файлы** (первая установка, Factory Reset, Restore, новый маркер
  контроллера, Expert Full Edit отсутствующего файла) создаются
  root:`gospot-radioconf` `640`. Restore пишет файлы радиочасти именно так,
  хотя классический Pi-Star писал `644`.
- **Правки** (Configuration, Expert, профили, Calibration) сохраняют
  владельца, группу и права файла.

## Ключи API

| Что | Путь | Владелец, права |
|---|---|---|
| Ключ API BrandMeister (страница BrandMeister, статические группы) | `/etc/bmapi.key` (`BM_API_KEY_FILE`) | `gospot-wizard`, `600` |
| TGIF | `/etc/tgifapi.key` (`TGIF_API_KEY_FILE`) | `gospot-wizard`, `600` |
| DAPNET | `/etc/dapnetapi.key` (`DAPNET_API_KEY_FILE`) | `gospot-wizard`, `600` |

Файл ключа появляется только после того, как ключ задан (Expert → API Keys
или `sudo gospot keys set`). Сохранённый ключ дашборд браузеру не
возвращает.

## Система

| Что | Путь |
|---|---|
| Сети Wi-Fi и их пароли (NetworkManager) | `/etc/NetworkManager/system-connections/*.nmconnection` (root, `600`) |
| Wi-Fi на платах без NetworkManager | `/etc/wpa_supplicant/wpa_supplicant.conf` (`WPA_SUPPLICANT_CONF`) |
| Страна Wi-Fi | `/etc/modprobe.d/gospot-wifi-country.conf` (`WIFI_REGDOM_CONF`) |
| Статический адрес (классические установки) | `/etc/dhcpcd.conf` (`DHCPCD_CONF`) |
| Имя хоста | `/etc/hostname`, `/etc/hosts` |
| Пароль пользователя Linux | хэш в `/etc/shadow` (задаётся вместе с паролем админки) |
| Ключи хоста SSH | `/etc/ssh/ssh_host_*`, создаются на каждой плате при первой загрузке; в образе их нет |
| Источник apt-репозитория GoSpot | `/etc/apt/sources.list.d/gospot.sources` (`APT_SOURCE_FILE`) и ключ подписи `/usr/share/keyrings/gospot.gpg` (`APT_REPO_KEYRING`) |

## Что входит в резервную копию конфигурации

Configuration → Backup/Restore (и `sudo gospot backup`) создаёт ZIP с
классическими именами файлов:

- INI радиочасти (`mmdvmhost`, `dmrgateway`, `ysfgateway`, `dgidgateway`,
  `p25gateway`, `nxdngateway`, `m17gateway`, `dapnetgateway`, `ysf2dmr`,
  `ircddbgateway`, `dstarrepeater`, `starnetserver`, `timeserver`,
  `gospot-remote`) и оба маркера контроллера;
- ключи API (`bmapi.key`, `tgifapi.key`, `dapnetapi.key`);
- `hostname`, `hosts`, `gospot-css.ini`, `RSSI.dat`;
- `wpa_supplicant.conf`, а `dhcpcd.conf` — только если в нём задан
  статический адрес.

В неё **не входят** `gospot.conf`, пароль админки, пара TLS, профили,
подключения Wi-Fi NetworkManager и пароль пользователя Linux. В копии лежат
пароль Hotspot Security и ключи API: храните её как пароль.

## Посмотреть, ничего не раскрывая

```sh
sudo gospot config show          # настройки радио, секреты замаскированы
sudo gospot keys show            # какие ключи API заданы, без значений
sudo ls -l /etc/gospot/wizard/   # владельцы и права
stat -c '%n %U:%G %a' /etc/mmdvmhost /etc/dmrgateway   # владельцы и права INI радиочасти
sudo gospot doctor               # хостфайлы, диск, часы, службы
```
