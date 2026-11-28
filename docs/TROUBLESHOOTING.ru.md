# GoSpot — устранение неисправностей

Реальные проблемы, проверки, которые их выявляют, и команды для запуска.
Каждый путь, имя юнита и строка журнала ниже взяты из фактического кода и
упаковки; здесь нет догадок.

Команды даны так, как их набирают на плате по SSH. Там, где нужны права
root, написано `sudo`.

---

## 0. Первые пять минут

Прежде чем искать что-то конкретное, оцените общую картину.

```sh
# Жив ли сам дашборд?
systemctl status gospot-stage gospot-panel gospot-wizard --no-pager

# Какой контроллер настроен? (должен существовать ровно один из этих файлов)
ls -l /etc/dstar-radio.*

# Что работает, а что лишь «включено»?
systemctl list-units 'mmdvmhost*' 'dmrgateway*' '*gateway*' 'gospot-*' --all --no-pager

# Сегодняшний журнал контроллера (дата в имени файла — UTC)
sudo tail -n 50 /var/log/gospot/MMDVM-$(date -u +%F).log
```

Три факта объясняют большинство жалоб «ничего не работает»:

1. **Радиослужбы поставляются выключенными.** Пакет `gospot-radio` включает
   только таймеры справочников (`gospot-hostfiles.timer`,
   `gospot-hostfiles-missing.timer`). Ничего не выйдет в эфир, пока первый
   Apply в Configuration с выбранным Radio/Modem Type и включённым режимом не
   включит `mmdvmhost.service` и `gospot-watchdog.service` или пока вы не
   включите их сами.
2. **Дашборд не умеет запускать и останавливать службы.** Он только
   перезапускает их как побочный эффект сохранения настройки (и один раз
   включает контроллер, как сказано выше). Невключённая служба не поднимется
   после перезагрузки.
3. **Обработчик службы может «успешно» ничего не запустить** — см.
   следующий раздел. Нулевой код возврата `systemctl start` не доказывает,
   что демон работает.

### В Configuration нет раздела MMDVMHost

**Что видно.** Configuration показывает только Gateway Hardware Information,
Control Software, General Configuration, Firewall и Remote Access Password:
нет **MMDVMHost Configuration**, переключателей режимов, **Radio/Modem Type**
и разделов DMR/YSF/...; дашборд может писать `No Mode Defined...`.

**Почему.** Нет ни одного маркера контроллера. Страница показывает разделы
MMDVMHost, только пока существует `/etc/dstar-radio.mmdvmhost`, как и
классическая. Образы и пакеты до исправления issue #28 (GoSpot 0.12.6 и
старше) его не создавали.

**Проверка.**

```sh
ls -l /etc/dstar-radio.*     # "No such file or directory" — маркера нет
```

Не выводите через `cat` маркер, созданный не вами: в нём может быть пароль
хотспота BrandMeister.

**Исправление.** Любой из способов:

- установить или обновить `gospot-radio` с исправлением (`sudo apt install
  gospot-radio`): его postinst создаёт маркер MMDVMHost, если нет ни одного;
- в Configuration оставить **Control Software** на MMDVMHost и нажать
  *Apply Changes*: это создаст маркер;
- вручную: `printf '[Modem]\nHardware=\n' | sudo install -m 0644 -o root -g
  root /dev/stdin /etc/dstar-radio.mmdvmhost` (только если нет ни одного
  маркера).

Затем перезагрузите Configuration, выберите **Radio/Modem Type** и режимы и
примените.

### MMDVMHost не запускается

**Что видно.** Режимы включены, но ячейки Modes Enabled остаются красными, в
Live Logs ничего нового, а `systemctl status mmdvmhost` пишет `failed`
(`Main process exited, code=dumped, status=6/ABRT` или `status=1/FAILURE`),
`activating (auto-restart)` или `inactive` с `mmdvmhost: not started: ...`.
Главная и `/kiosk` показывают `MMDVMHost not running since ...: <последняя
ошибка>`, как только монитор сетей увидит это три раза подряд;
`sudo gospot doctor` проваливает проверку `modem` с той же ошибкой.

До исправления issue #30 (GoSpot 0.12.6 и старше) юнит был `Type=forking`:
родительский процесс MMDVMHost завершался с кодом 0 раньше, чем падал демон,
поэтому systemd писал `Started` и `Deactivated successfully`, ничего не
перезапускалось и причину нигде не было видно.

**Почему.** Обычная причина на свежей плате: не выбран **Radio/Modem Type**,
поэтому в `[Modem]` файла `/etc/mmdvmhost` есть `Port=`, но нет `UARTPort=`.
Тогда MMDVMHost аварийно завершается: `UARTController.cpp:237:
CUARTController::CUARTController(...): Assertion `!device.empty()' failed.`
После #30 Configuration отклоняет такой Apply, чистая конфигурация содержит
`UARTPort=`, а условие запуска юнита не запускает MMDVMHost с пустым
`UARTPort`. Другие причины: модем не отвечает на своём порту (раздел 2),
MMDVMHost не может прочитать конфигурацию.

**Проверка.**

```sh
systemctl status mmdvmhost.service --no-pager          # failed? последние строки
journalctl -u mmdvmhost.service -b -n 20 --no-pager    # assertion, причина условия запуска
sudo grep -A4 '^\[Modem\]' /etc/mmdvmhost             # Port, Protocol, UARTPort
grep '^Hardware=' /etc/dstar-radio.mmdvmhost           # выбранный тип модема (не cat: там пароли)
sudo tail -n 20 /var/log/gospot/MMDVM-$(date -u +%F).log
systemctl is-enabled mmdvmhost.service gospot-watchdog.service
```

**Исправление.** В Configuration, раздел **General Configuration**, выберите
**Radio/Modem Type** и нажмите *Apply Changes*: это запишет `Protocol=uart`,
`UARTPort=` и порт модема в `/etc/mmdvmhost`, перезапустит MMDVMHost и
включит `mmdvmhost.service` и `gospot-watchdog.service`. Если тип модема был
выбран в старой версии, а `UARTPort` всё равно нет, выберите его ещё раз
(любой Apply, когда строка показывает модем, перезаписывает ключи). Упавший
юнит сам перезапускается каждые 5 секунд; если причина устранена вручную —
`sudo systemctl restart mmdvmhost.service`.

### Не удаётся войти по SSH

**Что вы видите.** `Permission denied, please try again.` на запросе пароля
или, после новой прошивки карты, `WARNING: REMOTE HOST IDENTIFICATION HAS
CHANGED!` и никакого запроса пароля.

**Почему и как исправить.**

- **Учётная запись в образе — `gospot`**, пароль `raspberry`, пока вы его не
  смените: `ssh gospot@gospot.local` (или по IP-адресу платы). Классического
  имени Pi-Star, `pi` и `root` либо нет, либо они не принимают пароль. Если
  вы задали пользователя на экране настройки Raspberry Pi Imager, входите им.
- **Configuration → Remote Access Password меняет и пароль SSH**: после
  смены там старый пароль не подходит и для SSH. На плате, где пакеты
  поставлены на вашу собственную Raspberry Pi OS, пакет `gospot` учётной
  записи для входа не создаёт; остаётся ваша, а форма называет учётную
  запись SSH, только если на плате есть учётная запись `gospot`.
- **У перепрошитой платы новые ключи хоста SSH** (каждая плата создаёт свои
  при первой загрузке), а ваш компьютер помнит старые. Удалите их и
  подключитесь снова, по возможности сверив новый отпечаток:

  ```sh
  ssh-keygen -R gospot.local
  ssh-keygen -R 192.168.1.50     # адрес, по которому вы заходили
  ssh gospot@gospot.local
  ```

### После ручной правки INI радиочасти дашборд показывает «unknown»

**Что видно.** Мастер или режим на дашборде в состоянии `unknown`,
`gospot status` называет `config: /etc/mmdvmhost`, или пропал менеджер
линков шлюза — сразу после того, как INI радиочасти заменили вручную
(редактор, который пишет новый файл, `cp`, распакованная поверх старая
копия).

**Почему.** После SEC-01 INI радиочасти и маркеры контроллера имеют права
root:`gospot-radioconf` `640`: остальные учётные записи не читают пароли в
них, а службы GoSpot читают их через эту группу. Файл, записанный вручную
как `root:root 600` или `640`, закрыт и для GoSpot.

**Проверка и исправление.**

```sh
stat -c '%n %U:%G %a' /etc/mmdvmhost /etc/dmrgateway /etc/ysfgateway /etc/dstar-radio.*
systemctl show -p SupplementaryGroups gospot-panel gospot-wizard gospot-stage
# вернуть файл группе, не открывая его всем
sudo chgrp gospot-radioconf /etc/mmdvmhost && sudo chmod 640 /etc/mmdvmhost
```

Не «чините» правами `644`: так пароль Hotspot Security достанется любой
локальной учётной записи. Правки через Configuration, Expert или
`sudo gospot config set` сохраняют владельца и права; см.
[FILES.ru.md](FILES.ru.md#радио).

---

## 1. Служба не запускается — защита от заводского позывного M1ABC

### Что вы видите

```
$ sudo systemctl start ysfgateway.service
$ echo $?
0
$ systemctl is-active ysfgateway.service
active
$ pgrep YSFGateway
$                       # ничего
```

Юнит сообщает об успехе, ячейка **Network Status** этого режима на дашборде
**красная**, в соответствующей таблице стоит `Service Not Started`, а
менеджер соединений этого режима может вообще не появиться.

### Почему

Каждый радиоюнит запускает свой демон, только когда выполнены классические
условия запуска (`ExecCondition=/usr/share/gospot-radio/gospot-radio-condition <имя>`).
Если какое-то не выполнено, юнит **остаётся неактивным без ошибки** —
намеренно, чтобы ненастроенный узел молчал, а не передавал мусор, — а
причина пишется в журнал юнита:

```sh
journalctl -u ysfgateway -n 5 --no-pager
# ... ysfgateway: not started: the configuration is a placeholder
```

Чаще всего срабатывает защита от заводского позывного. Обработчик
просматривает весь свой файл конфигурации без учёта регистра на наличие
подстановочного позывного Pi-Star `M1ABC` — а для некоторых служб ещё и
подстановочного ID `1234567` — и отказывается работать, если нашёл. GoSpot
добавляет слово `NOCALL` — позывной своих конфигураций по умолчанию
(`gospot-defaults.zip`) — для всех служб из таблицы ниже:

```sh
if [[ $(egrep -h -i "1234567|M1ABC" ${CONFIG} | wc -l) -gt 0 ]]; then
  exit 0;
fi
```

Какая служба какой файл проверяет и по каким подстановкам:

| Юнит | Проверяемый файл конфигурации | Подстановки, блокирующие запуск |
|---|---|---|
| `dmrgateway.service` | `/etc/dmrgateway` | `M1ABC`, `1234567` |
| `ysfgateway.service` | `/etc/ysfgateway` | `M1ABC` |
| `p25gateway.service` | `/etc/p25gateway` | `M1ABC` |
| `nxdngateway.service` | `/etc/nxdngateway` | `M1ABC`, `1234567` |
| `m17gateway.service` | `/etc/m17gateway` | `M1ABC`, `1234567` |
| `dgidgateway.service` | `/etc/dgidgateway` | `M1ABC` |
| `aprsgateway.service` | `/etc/aprsgateway` | `M1ABC`, `1234567` |
| `dapnetgateway.service` | `/etc/dapnetgateway` | `M1ABC`, `TOPSECRET` |
| `ircddbgateway.service` | `/etc/ircddbgateway` | `M1ABC`, `1234567` |
| `timeserver.service` | `/etc/timeserver` | `M1ABC` |
| `dstarrepeater.service` | `/etc/dstarrepeater` | `M1ABC`, `1234567` |
| `ysf2dmr.service` | `/etc/ysf2dmr` | `M1ABC`, `1234567` |
| `ysf2nxdn.service` | `/etc/ysf2nxdn` | `M1ABC`, `12345` |
| `ysf2p25.service` | `/etc/ysf2p25` | `M1ABC`, `1234567` |
| `dmr2ysf.service` | `/etc/dmr2ysf` | `M1ABC`, `1234567` |
| `dmr2nxdn.service` | `/etc/dmr2nxdn` | `M1ABC`, `1234567` |
| `nxdn2dmr.service` | `/etc/nxdn2dmr` | `M1ABC`, `1234567` |

У `mmdvmhost.service` такой защиты **нет**, поэтому MMDVMHost запустится и
на конфигурации по умолчанию — именно поэтому бывает работающий дашборд при
полностью молчащих шлюзах. У него другая предварительная проверка: он не
запустится, если нет `/etc/dstar-radio.mmdvmhost`, и откажется, если есть
`/etc/dstar-radio.dstarrepeater` или работает `dstarrepeaterd`.

В архиве, из которого узел засеивает конфигурацию (`gospot-defaults.zip`),
позывной — `NOCALL`, а на платах, настроенных прежними версиями, остался
`M1ABC` Pi-Star (`Description=M1ABC_GoSpot` в `[Info]`), поэтому файл, который
ни разу не проходил через страницу Configuration, заблокирован по
определению.

### Проверка

```sh
# В каких файлах конфигурации ещё остались подстановки?
sudo grep -rniE 'M1ABC|NOCALL|1234567|TOPSECRET' /etc/mmdvmhost /etc/dmrgateway \
  /etc/ysfgateway /etc/p25gateway /etc/nxdngateway /etc/m17gateway \
  /etc/dgidgateway /etc/aprsgateway /etc/dapnetgateway /etc/ircddbgateway \
  /etc/timeserver /etc/dstarrepeater /etc/ysf2* /etc/dmr2* /etc/nxdn2dmr

# Спросить условия запуска напрямую: при отказе — код 1 и причина
sudo /usr/share/gospot-radio/gospot-radio-condition ysfgateway; echo "exit=$?"   # 0: would start; else prints why not
pgrep -a YSFGateway
```

### Как исправить

Делайте это из дашборда, а не редактором: страница Configuration записывает
позывной и ID во все нужные файлы за один проход.

1. Откройте `https://<host>:8788/manage/#configuration`.
2. В **General Configuration** задайте в `Node Callsign:` свой позывной, а в
   `CCS7/DMR ID:` — свой DMR ID (и `NXDN ID:`, если используете NXDN).
3. Нажмите **`Apply Changes`**. Страница перезагрузится, а радиослужбы будут
   перезапущены.
4. Убедитесь, что ничего не осталось:

```sh
sudo grep -rniE 'M1ABC|NOCALL|1234567' /etc/mmdvmhost /etc/dmrgateway /etc/ysfgateway
sudo systemctl restart ysfgateway.service
pgrep -a YSFGateway
```

`DAPNETGateway` дополнительно требует своего ключа: задайте
`DAPNET AuthKey:` в **POCSAG Configuration**, иначе подстановка
`TOPSECRET` будет держать его выключенным.

Если подстановка осталась в файле, который страница Configuration не
пишет, исправьте её в **Expert → Quick Edit** для этого файла или по SSH.

### Ловушка, о которой стоит знать

Проверка — это простое совпадение подстроки по всему файлу, поэтому
совершенно законное значение, в котором случайно есть `1234567` — DMR ID
вида `12345670`, частота, разговорная группа — тоже заблокирует службу, и
нигде не будет никакого сообщения. Если шлюз отказывается запускаться, а в
позывном вы уверены, поищите `1234567` и посмотрите, что именно совпало.

---

## 2. Модем не отвечает

### Что вы видите

На дашборде `Trx` показывает `OFFLINE`, либо никогда не появляются `FW` и
`TCXO`. На RF никого не слышно.

### Проверка

```sh
# Работает ли MMDVMHost вообще?
pgrep -a MMDVMHost
systemctl status mmdvmhost.service --no-pager

# Что он говорит про модем?
sudo grep -aE 'Opening the MMDVM|MMDVM protocol version|modem' \
  /var/log/gospot/MMDVM-$(date -u +%F).log | tail -n 30

# Какой порт настроен?
sudo sed -n '/^\[Modem\]/,/^\[/p' /etc/mmdvmhost

# Какие последовательные устройства реально есть на плате?
ls -l /dev/ttyAMA* /dev/ttyACM* /dev/ttyUSB* /dev/ttyS* 2>/dev/null

# Спросить у Pi-Star-овского детектора модема (сначала остановите MMDVMHost: порт его)
sudo systemctl stop mmdvmhost.service
sudo /usr/local/sbin/gospot-findmodem
sudo systemctl start mmdvmhost.service
```

`gospot-findmodem` опрашивает `/dev/ttyAMA*`, `/dev/ttyACM*`, `/dev/ttyS*`
и `/dev/ttyUSB*` и печатает строку вида
`Detected MMDVM_HS Port: /dev/ttyAMA0 (GPIO) Baud: 115200 Protocol: V1`.

### Строки журнала, которые важны

Исправный модем один раз при старте выдаёт:

```
MMDVM protocol version: 1, description: MMDVM_HS_Hat-v1.5.2 20201108 14.7456MHz ...
```

Именно из этой строки дашборд берёт значения `FW` и `TCXO` — если они
пустые, MMDVMHost до неё не дошёл. А это отказы:

| Строка журнала | Значение |
|---|---|
| `Cannot open the modem device` | Неверный `[Modem] Port`, устройства нет, либо порт держит другой процесс. |
| `No response from the modem` / `No reply from the modem` | Порт открылся, но никто не ответил: не тот порт, не та распайка, UART не включён, либо UART всё ещё занят консолью. |
| `The MMDVM is not responding` | Модем перестал отвечать во время работы. |
| `Unable to read the firmware version after six attempts` | То же самое, но при запуске. |
| `Error when reading from the modem` | Ошибки последовательного обмена — шлейф, питание, скорость. |
| `Received a NAK to the SET_… command from the modem` | Прошивка отклонила настройку: обычно режим, которого она не поддерживает. |
| `MMDVM protocol version: 2, unsupported` | Прошивка слишком новая или слишком старая для этого MMDVMHost. |
| `Closing the MMDVM` | MMDVMHost сдался и освободил модем. |
| `The modem is answering again` | Модем восстановился. |

### Как исправить

* **Неверный порт.** Задайте `Radio/Modem Type:` в
  **Configuration → General Configuration** — он записывает
  `[Modem] Port`, `Protocol`, `UARTPort` и скорость вместе. Типичная ошибка
  — выбрать GPIO-запись для USB-свистка или наоборот; вторая по
  распространённости — не та частота TCXO.
* **UART занят.** GPIO-модем — это `/dev/ttyAMA0` на 115200, и он работает
  только если последовательная консоль выключена, а UART включён. В
  Raspberry Pi OS загрузочные файлы — это `cmdline.txt` и `config.txt` в
  `/boot/firmware/` (в более старых выпусках — в `/boot/`). Удалите из
  `cmdline.txt` всё `console=serial0,115200`, убедитесь, что в
  `config.txt` есть `enable_uart=1`, и перезагрузитесь. Проверьте, что
  больше ничего не слушает порт:
  `systemctl is-enabled serial-getty@ttyAMA0.service`.
* **Порт держит другой процесс.** Калибровка владеет модемом, пока идёт.
  `sudo fuser -v /dev/ttyAMA0` покажет, кто его держит; если сеанс
  калибровки остался висеть, см. §12.
* **Несовпадение прошивки.** Прошейте правильный вариант из
  **Expert → FW** (`/manage/#expert-tool-fw`) и следите за
  `/var/log/gospot/gospot_modemflash.log`.

### Отвечает, но ничего не слышит

**Что вы видите.** `FW` и `TCXO` показаны, то есть модем отвечает, но когда
вы передаёте с радиостанции, `Trx` остаётся `Listening`, в Local RF Activity
ничего не появляется или вызовы приходят с высоким `BER`.

**Проверка.**

```sh
# Видит ли MMDVMHost вообще что-нибудь с эфира?
sudo grep -a 'received RF' /var/log/gospot/MMDVM-$(date -u +%F).log | tail -n 10

# Частоты и смещения, с которыми работает модем
sudo grep -E '^(RXFrequency|TXFrequency|RXOffset|TXOffset|RXLevel|TXLevel)=' /etc/mmdvmhost
```

**Что смотреть, по порядку.**

* **Частота.** Радиостанция передаёт на `Rx` хотспота и слушает его `Tx`
  (Radio Info на дашборде); в симплексе они совпадают. Разнос ровно в 1 Гц —
  это собственное значение GoSpot по умолчанию для дуплекса, а не настоящий
  разнос (страница Profiles о нём предупреждает): задайте настоящие RX и TX
  в **Configuration → General Configuration**.
* **Режим с обеих сторон.** Режим включён в **MMDVMHost Configuration**, и
  радиостанция в том же режиме. Для DMR цветовой код радиостанции должен
  совпадать с **DMR Colour Code** хотспота, а симплексный хотспот работает во
  втором тайм-слоте (Simplex пишет `Slot1=0`).
* **Смещение частоты.** Многим платам хотспотов нужно смещение RX.
  Используйте **Calibration** ([OPERATION.ru.md, раздел 8](OPERATION.ru.md#8-калибровка)):
  запустите проверку BER своего режима, передавайте, двигайте **Offset**,
  пока BER не станет наименьшим, и нажмите **Save Offset** — она пишет
  `[Modem] RXOffset`.
* **Антенна и расстояние.** Антенна должна стоять; радиостанция на полной
  мощности вплотную к хотспоту может его перегрузить — попробуйте малую
  мощность и метр-два расстояния.
* **Только высокий BER.** Обычно это снова смещение, затем уровни
  (`RXLevel`/`TXLevel`, **Expert → Quick Edit → MMDVMHost**).

---

## 3. DMR не входит на мастер

### Что вы видите

Ячейка `DMR Net` в **Network Status** **жёлтая** (демон работает, но
последний вход не удался) или **красная** (демон вообще не работает).
В Last Heard есть RF-вызовы и нет сетевых.

### В каком файле смотреть

Зависит от того, как подключён DMR, и это видно по конфигурации:

```sh
sudo sed -n '/^\[DMR Network\]/,/^\[/p' /etc/mmdvmhost
```

* `Type=Gateway` или `Address` равный `127.0.0.1` означают, что MMDVMHost
  общается с **DMRGateway** по loopback, а настоящие мастера — это секции
  `[DMR Network 1…6]` и `[XLX Network]` в `/etc/dmrgateway`:

```sh
sudo sed -n '/^\[DMR Network 1\]/,/^\[/p' /etc/dmrgateway
sudo sed -n '/^\[XLX Network\]/,/^\[/p' /etc/dmrgateway
```

* Всё остальное означает, что MMDVMHost подключается **напрямую**, и важны
  `Address`, `Port`, `Password` и `Options` в
  `/etc/mmdvmhost [DMR Network]`.

### Проверка

```sh
# Собственный журнал шлюза, если DMR идёт через DMRGateway
sudo tail -n 60 /var/log/gospot/DMRGateway-$(date -u +%F).log

# Сторона MMDVMHost
sudo grep -aE 'DMR, (Opening|Closing) DMR Network|Logged into the master|Login to the master' \
  /var/log/gospot/MMDVM-$(date -u +%F).log | tail -n 20

# Достаёт ли плата до мастера вообще?
getent hosts <имя-мастера>
ping -c3 <имя-мастера>
```

### Строки журнала, которые важны

Успех:

```
<Network>, Logged into the master successfully
<Network>, Logged into the master via DTC protocol successfully
```

Отказ:

| Строка журнала | Значение |
|---|---|
| `Could not lookup the address of the master` | DNS. Проверьте `/etc/resolv.conf` и канал. |
| `Socket has failed, retrying connection to the master` | Нет маршрута либо межсетевой экран блокирует UDP-порт (у большинства мастеров 62031). |
| `Login to the master has failed, retrying login ...` | Неверный пароль или неверный ID пира. |
| `Connection to the master has timed out, retrying connection` | Пакеты уходят, но ответа нет — NAT или закрытый порт. |
| `Master is closing down` | Мастер вас отключил, часто потому, что с этим же ID зашли откуда-то ещё. |
| `Opening DMR Network` и ничего после | Ещё пытается; подождите несколько секунд и перечитайте. |

### Как исправить

* **Неверный пароль.** Для BrandMeister это пароль Hotspot Security из
  BrandMeister SelfCare, который задаётся в
  **Configuration → DMR Configuration** как `BM Hotspot Security` (в режиме
  шлюза) или `Hotspot Security` (напрямую). Это не пароль дашборда и не
  ключ API BrandMeister. Оставьте поле пустым, чтобы использовать пароль по
  умолчанию из списка хостов.
* **Неверный или дублирующийся ID.** `CCS7/DMR ID:` в
  **General Configuration** должен быть вашим зарегистрированным ID. Если у
  вас несколько хотспотов с одним ID, задайте каждому свой **ESSID**
  (`BrandMeister Network ESSID` или `DMR ESSID`); два пира с одинаковым ID
  будут непрерывно выбивать друг друга, и это выглядит ровно как
  `Master is closing down`.
* **Не тот мастер.** Выберите его заново в `DMR Master` и примените;
  дашборд за один раз запишет адрес, порт и пароль из списка хостов.
* **Устаревший список хостов.** Если вашего мастера нет в списке вообще,
  справочник устарел — см. §8.

---

## 4. Шлюз YSF, P25, NXDN или M17 молчит

### Что вы видите

Ячейка **Network Status** этого режима красная, либо в таблице режима
стоит `Service Not Started` или `Not Linked`, либо менеджер соединений
этого режима отсутствует в админке.

### Проверка

```sh
# Работает?
pgrep -a YSFGateway P25Gateway NXDNGateway M17Gateway

# Почему нет? (обработчик мог выйти с 0 — см. §1)
sudo /usr/share/gospot-radio/gospot-radio-condition ysfgateway; echo "exit=$?"   # 0: would start; else prints why not

# Его собственный журнал
sudo tail -n 60 /var/log/gospot/YSFGateway-$(date -u +%F).log

# Дистанционные команды должны быть включены, иначе менеджер не покажут
sudo sed -n '/^\[Remote Commands\]/,/^\[/p' /etc/ysfgateway

# На месте ли справочники и свежие ли они?
ls -l /usr/local/etc/YSFHosts.txt /usr/local/etc/FCSHosts.txt \
      /usr/local/etc/P25Hosts.txt /usr/local/etc/NXDNHosts.txt \
      /usr/local/etc/M17Hosts.txt
```

### Обычные причины

1. **Режим не включён в MMDVMHost.** И менеджер соединений, и ячейка сети
   опираются на `[System Fusion Network] Enable`, `[P25 Network] Enable`,
   `[NXDN Network] Enable`, `[M17 Network] Enable` в `/etc/mmdvmhost`.
   Включите режим в **Configuration → MMDVMHost Configuration**.
2. **Службу никогда не включали.** `sudo systemctl enable --now
   ysfgateway.service`.
3. **Защита M1ABC.** См. §1 — `ysfgateway`, `p25gateway` и `dgidgateway`
   проверяют `M1ABC`; `nxdngateway` и `m17gateway` — `M1ABC` и `1234567`.
4. **Дистанционные команды выключены.** Менеджер режима показывается только
   когда у его шлюза `[Remote Commands] Enable=1` и корректный `Port`. Без
   этого страница просто не выводит менеджер, ничего не объясняя. Задайте в
   **Expert → Quick Edit** для этого шлюза.
5. **Нет справочника.** Без `YSFHosts.txt` в списке останутся только
   встроенные `None` и `Parrot`. См. §8.
6. **Шлюз работает, но не пишет журнал**, и не видно, к чему он
   подключился. См. [У шлюза нет журнала](#у-шлюза-нет-журнала) в §5.

### D-Star: шлюз молчит

```sh
pgrep -a ircddbgatewayd
sudo /usr/share/gospot-radio/gospot-radio-condition ircddbgateway; echo "exit=$?"   # 0: would start; else prints why not
sudo tail -n 40 /var/log/gospot/Links.log
sudo tail -n 40 /var/log/gospot/Headers.log
ls -l /usr/local/etc/DPlus_Hosts.txt /usr/local/etc/DExtra_Hosts.txt \
      /usr/local/etc/DCS_Hosts.txt /usr/local/etc/XLXHosts.txt
```

Что специфично для D-Star:

* У `ircddbgateway.service` есть защита `M1ABC`/`1234567` по
  `/etc/ircddbgateway` — позывной шлюза должен быть вашим.
* **D-Star Link Manager** требует дистанционного управления ircDDBGateway.
  Задайте `Remote Password:` в
  **Configuration → D-Star Configuration**; менеджер вызывает
  `/usr/local/bin/remotecontrold` с этим паролем и отвечает
  `ircDDBGateway Remote Control is not enabled`, если `remoteEnabled` не
  равен `1`, или `remotecontrold could not be started`, если бинарника нет.
* `CCS_Hosts.txt` **никогда не скачивается** обновлятором справочников,
  поэтому `/usr/local/etc/ircddbgateway/CCS_Hosts.txt` может быть «битой»
  символической ссылкой. Это ожидаемо и на подключение к рефлекторам не
  влияет.
* С контроллером MMDVMHost список соединений рефлекторов доступен только в
  админке; панели CCS и StarNet видны и на публичной странице.
* **Active Starnet Groups** появляется только когда настроен хотя бы один
  позывной StarNet, и панель читает `/var/log/gospot/STARnet.log`. Учтите,
  что `gospot-radio` не устанавливает `starnetserver.service`, поэтому
  группы StarNet в этой сборке нельзя запустить как службу.

---

## 5. Где лежат журналы

### Файлы в `/var/log/gospot`

| Файл | Что это |
|---|---|
| `MMDVM-<ГГГГ-ММ-ДД>.log` | MMDVMHost. Дата в **UTC**. |
| `DMRGateway-<ГГГГ-ММ-ДД>.log` | DMRGateway. |
| `YSFGateway-…`, `P25Gateway-…`, `NXDNGateway-…`, `M17Gateway-…`, `DAPNETGateway-…` | Шлюзы по режимам; отсюда же дашборд читает текущее соединение. |
| `dstarrepeaterd-<дата>.log` / `DStarRepeater-<дата>.log` | Контроллер D-StarRepeater. |
| `Links.log`, `Headers.log`, `STARnet.log` | ircDDBGateway: соединения рефлекторов, заголовки D-Star, группы StarNet. Эти файлы читают панели D-Star. |
| `gospot_update.log` | Страница **Update**. |
| `gospot_modemflash.log` | **Expert → FW**. Очищается при старте прошивки. |
| `gospot_icmptest.log` | **Expert → Jitter Test**. Очищается при старте теста. |

Журнал keeper лежит отдельно: `/var/gospot-keeper/gospot-keeper.log`.

```sh
ls -lt /var/log/gospot/ | head -n 25
sudo tail -f /var/log/gospot/MMDVM-$(date -u +%F).log
```

Каталог имеет владельца `root:mmdvm` и режим `0775`, чтобы радиопользователь
мог в него писать. Если журнала нет, проверьте это первым делом:

```sh
ls -ld /var/log/gospot
```

### Журнал systemd

Собственные службы дашборда пишут в journald:

```sh
sudo journalctl -u gospot-stage -n 100 --no-pager     # UI оператора, :8789
sudo journalctl -u gospot-panel -n 100 --no-pager     # API данных, :8787
sudo journalctl -u gospot-wizard -n 100 --no-pager    # админка, :8788
sudo journalctl -u gospot-hostfiles -n 100 --no-pager # обновления справочников
sudo journalctl -u gospot-watchdog -n 100 --no-pager
sudo journalctl -u gospot-remote -n 100 --no-pager
```

Радиослужбы обычно пишут в файлы, перечисленные выше, но они проходят и
через systemd, поэтому `journalctl` видит собственный вывод обработчика:

```sh
sudo journalctl --utc -u mmdvmhost -u dmrgateway --since '15 minutes ago' --no-pager
sudo journalctl -u ysfgateway -u p25gateway -u nxdngateway -u m17gateway -b --no-pager
```

Полезно знать про транзиентные юниты: прошивка идёт как
`gospot-modem-flash.service`, обновление — как
`gospot-native-update.service`, а выключение — как `gospot-power-reboot` /
`gospot-power-poweroff`.

```sh
sudo journalctl -u gospot-native-update -n 100 --no-pager
sudo journalctl -u gospot-modem-flash -n 100 --no-pager
```

### На что смотреть в Live Logs

**Live Logs** (`/manage/#logs`) — самая полезная страница, потому что это
собственный журнал контроллера в реальном времени. Нужно помнить две вещи:

* Она начинает с **текущего конца** файла и показывает только то, что
  пришло после открытия. Выполните заметное действие — нажмите PTT на RF
  или перезапустите службу — и наблюдайте.
* Она выбирает файл по дате в UTC. Сразу после местной полуночи
  «сегодняшний» файл может всё ещё называться вчерашней датой; это норма, а
  не пустой журнал.

На что смотреть, по порядку:

1. `MMDVM protocol version: …, description: …` — модем ответил. Нет этой
   строки — см. §2.
2. `<Network>, Logged into the master successfully` — мастер DMR вас
   принял. Строка `Login to the master has failed` — см. §3.
3. `DMR Slot N, received RF voice header from <позывной> to TG <n>` — ваша
   радиостанция достаёт до модема. Если при нажатии PTT не появляется
   ничего, проблема в RF или модеме, а не в сети.
4. `DMR Slot N, received network voice header from …` — трафик идёт из
   сети. Если эта строка есть, а предыдущей нет, подписки работают, а ваша
   радиостанция — нет.
5. `DMR Slot N, received RF end of voice transmission …, BER: x.x%` —
   качество вашей собственной передачи. Выше примерно 2 % означает, что
   нужно подстроить частоту или смещение RX (§12).

Весь суточный файл доступен по ссылке `Download the log: here` в нижней
части страницы.

Если Live Logs остаётся пустой навсегда, проверьте, что `RADIO_LOG_SOURCE`
соответствует тому, как службы на самом деле пишут журнал:

```sh
grep -E '^RADIO_LOG_SOURCE|^GOSPOT_LOG_DIR' /etc/gospot/gospot.conf
sudo sed -n '/^\[Log\]/,/^\[/p' /etc/mmdvmhost
```

Live Logs всегда читает **файл**, что бы ни стояло в `RADIO_LOG_SOURCE`.
При `[Log] FileLevel=0` MMDVMHost не пишет файл, и панель никогда не
наполнится; поставьте `FileLevel=1` в
**Expert → Quick Edit → MMDVMHost**.

Источник, показанный неактивным с `no log files`, не имеет файлов
`<префикс>-<дата>.log` в `GOSPOT_LOG_DIR`: сравните его префикс в
`LOG_SOURCES` с `FileRoot` в разделе `[Log]` этой службы (и см. следующий
раздел). Если источник
службы GoSpot (`gospot-panel` и подобные) остаётся пустым, служба управления не может читать журнал; ей нужна
`SupplementaryGroups=systemd-journal` (есть в поставляемом
`gospot-wizard.service`):

```sh
systemctl show -p SupplementaryGroups gospot-wizard.service
sudo -u gospot-wizard journalctl -u gospot-panel.service -n 3
```

### У шлюза нет журнала

**Что вы видите.** Служба запущена и работает, но Live Logs показывает её
журнал как `no log today` или `no log files`, а под выбором источника
строку вроде `YSFGateway: file logging is off ([Log] FileLevel=0), so it
writes no log here.` `gospot doctor` сообщает `radio logging WARN` и
называет программу. В `ls -lt /var/log/gospot` её последний файл старый,
хотя служба с тех пор перезапускалась.

**Почему.** MMDVMHost, DMRGateway, шлюзы и мосты YSF, DGId, P25, NXDN, M17,
DAPNET, APRS (все источники `file` из `LOG_SOURCES`) открывают суточный
файл только при `[Log] FileLevel` от `1`. `FileLevel=0`, отсутствующий
ключ (он считается нулём) или нечисловое значение — файла нет вовсе,
программа работает молча. `FilePath`, отличный от `/var/log/gospot`
(`GOSPOT_LOG_DIR`), кладёт файл туда, где GoSpot его не ищет, а
несуществующий `FilePath` не даёт программе запуститься
(`unable to open the log file`).

Частая причина `FileLevel=0`: шлюз запускали вручную обычным пользователем
(`./YSFGateway /etc/ysfgateway`), который не может писать в
`/var/log/gospot`, и, чтобы он запустился, выставили уровень 0. Запускайте
его как службу или через `sudo -u mmdvm`.

**Проверка.**

```sh
gospot doctor | grep 'radio logging'
for f in /etc/mmdvmhost /etc/dmrgateway /etc/ysfgateway /etc/dgidgateway \
         /etc/p25gateway /etc/nxdngateway /etc/ysf2dmr /etc/ysf2nxdn /etc/ysf2p25; do
  [ -e "$f" ] && printf '%s: ' "$f" && sudo sed -n '/^\[Log\]/,/^\[/p' "$f" | grep -E '^File(Level|Path)=' | paste -sd' '
done
```

**Как исправить.** Задайте `FileLevel=1` и `FilePath=/var/log/gospot` в
`[Log]` программы (**Expert → Quick Edit** для MMDVMHost, DMRGateway,
YSFGateway, P25Gateway, NXDNGateway, DAPNETGateway; для остальных —
`sudo nano`) и перезапустите службу. Отсутствующий `FileLevel` также
добавит следующее **Configuration → Apply Changes**, которое что-нибудь
записывает.

**Что GoSpot делает сам, а что оставляет как есть.**

* Поставляемые настройки по умолчанию (`gospot-defaults.zip`: новые файлы и
  Factory Reset) направляют журналы всех программ в `GOSPOT_LOG_DIR` с
  уровнем 1 или выше (сборка пакета иначе останавливается).
* Configuration добавляет недостающий `FileLevel=1` при любом Apply,
  которое пишет файлы. Принудительный `FileLevel=0` для YSF2DMR, YSF2NXDN и
  YSF2P25, как в классической странице, больше не ставится.
* Первая установка пакета gospot с этим исправлением один раз выполняет
  миграцию (`gospot-configure log-levels` из postinst): уровень 0 или его
  отсутствие становится 1, `FilePath`, который не является каталогом,
  становится `GOSPOT_LOG_DIR`, затронутые запущенные службы
  перезапускаются. Маркер `/var/lib/gospot/log-levels-migrated` перечисляет
  изменения.
* После этого `FileLevel=0` — ваш выбор: GoSpot его обратно не включает.
  Об этом продолжают сообщать только `gospot doctor` и Live Logs.

---

## 6. Пароль админки и TLS-сертификат

### Где они лежат

| Файл | Режим | Что это |
|---|---|---|
| `/etc/gospot/wizard/admin-password` | `0600 root:root` | Пароль админки, открытым текстом. При установке генерируется как 64 случайных hex-символа. |
| `/etc/gospot/wizard/tls-cert.pem` | `0644 root:root` | Самоподписанный сертификат. |
| `/etc/gospot/wizard/tls-key.pem` | `0600 root:root` | Его закрытый ключ. |

Имя пользователя — **`gospot`** (в классическом Pi-Star было `pi-star`).
Админ-служба получает пароль и ключ через credentials systemd при запуске,
поэтому смена пароля планирует перезапуск `gospot-wizard.service` через две
секунды.

### Посмотреть текущий пароль

```sh
sudo cat /etc/gospot/wizard/admin-password
```

Делайте это в терминале, сеанс которого не записывается, и не вставляйте
значение в URL, в командную строку, в журнал или в отчёт об ошибке.

### Сбросить пароль из командной строки

```sh
printf '%s\n' 'новый-пароль' | sudo tee /etc/gospot/wizard/admin-password >/dev/null
sudo chmod 0600 /etc/gospot/wizard/admin-password
sudo chown root:root /etc/gospot/wizard/admin-password
sudo systemctl restart gospot-wizard.service
```

Или сгенерировать:

```sh
sudo sh -c 'umask 077; openssl rand -hex 32 > /etc/gospot/wizard/admin-password'
sudo systemctl restart gospot-wizard.service
sudo cat /etc/gospot/wizard/admin-password
```

Так меняется только веб-пароль. Штатный способ —
**Configuration → Remote Access Password** — меняет веб-пароль **и**
Linux-учётную запись `gospot` одновременно. Чтобы сменить только учётную
запись:

```sh
sudo passwd gospot
```

Пароль должен быть не длиннее 128 символов и не содержать `:` и переводов
строки; дашборд дополнительно отклоняет заводской `raspberry`.

### Сертификат

Сертификат самоподписанный, поэтому каждый браузер один раз предупредит.
Сверьте отпечаток через SSH, а не нажимайте «всё равно продолжить»:

```sh
sudo openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout \
  -fingerprint -sha256 -dates -subject -ext subjectAltName
```

Это RSA 3072 на 825 дней, `CN=<короткое имя узла>`, в SAN — `DNS:<host>`,
`DNS:<host>.local` и все IP-адреса, которые плата имела на момент
установки. Поэтому после переименования платы или переезда в другую подсеть
того имени или адреса, который вы набираете, в сертификате больше нет.
Перегенерируйте его:

```sh
cd /etc/gospot/wizard
host=$(hostname -s)
san="DNS:$host,DNS:$host.local"
for ip in $(hostname -I); do san="$san,IP:$ip"; done
sudo sh -c "umask 077; openssl req -x509 -nodes -newkey rsa:3072 -days 825 \
  -subj '/CN=$host' -addext 'subjectAltName=$san' \
  -keyout /etc/gospot/wizard/tls-key.pem -out /etc/gospot/wizard/tls-cert.pem"
sudo chmod 0644 /etc/gospot/wizard/tls-cert.pem
sudo systemctl restart gospot-wizard.service
```

Проверьте результат, прежде чем ему доверять:

```sh
sudo openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout -checkend 0 -ext subjectAltName
```

### Админка вообще не открывается

```sh
systemctl status gospot-wizard --no-pager
sudo journalctl -u gospot-wizard -n 50 --no-pager
sudo ss -ltnp | grep -E ':8788|:8789|:8787'
```

`Управление недоступно` (HTTP 503) означает, что служба запустилась, но не
получила пригодного пароля — проверьте, что `admin-password` существует и
не пуст. Отсутствующий или просроченный сертификат останавливает службу
совсем, и `journalctl` об этом скажет.

---

## 7. Дашборд не показывает Last Heard

### Откуда берутся строки

Дашборд не сканирует журналы на каждый запрос. Всю страницу питает один
следящий процесс, а выбирает его `RADIO_LOG_SOURCE` в
`/etc/gospot/gospot.conf`:

* **`files`** (в поставке по умолчанию) — он читает хвост
  `/var/log/gospot/MMDVM-<ГГГГ-ММ-ДД>.log` и
  `/var/log/gospot/DMRGateway-<ГГГГ-ММ-ДД>.log` по дате в **UTC**, опрашивая
  дважды в секунду, и подключается к последним 512 КиБ каждого.
* **`journal`** — вместо этого он держит один `journalctl -f`, подключённый
  к юнитам MMDVMHost и DMRGateway.

Принимаются только строки классического формата —
`M: 2026-11-27 06:19:52.211 …`, — поэтому журнал, записанный с другим
уровнем или в другом формате, не даёт ни одной строки.

### Проверка

```sh
grep -E '^RADIO_LOG_SOURCE|^GOSPOT_LOG_DIR' /etc/gospot/gospot.conf

# Существует ли сегодняшний файл и растёт ли он?
ls -l /var/log/gospot/MMDVM-$(date -u +%F).log
sudo tail -n 5 /var/log/gospot/MMDVM-$(date -u +%F).log

# Может ли учётная запись дашборда его прочитать?
ls -ld /var/log/gospot
sudo -u gospot-panel head -c1 /var/log/gospot/MMDVM-$(date -u +%F).log >/dev/null && echo readable

# Пишет ли MMDVMHost в файл вообще?
sudo sed -n '/^\[Log\]/,/^\[/p' /etc/mmdvmhost

# Есть ли что-нибудь в API?
curl -fsS 'http://127.0.0.1:8789/api/last_heard.php?num_transmissions=5'
```

### Варианты отказа

| Симптом | Причина | Что делать |
|---|---|---|
| Таблицы пустые, файла журнала нет | `[Log] FileLevel=0` либо `FilePath`/`FileRoot` не `/var/log/gospot` + `MMDVM` | **Expert → Quick Edit → MMDVMHost**, секция `[Log]`: `FilePath=/var/log/gospot`, `FileRoot=MMDVM`, `FileLevel=1` |
| Таблицы пустые, файл есть и растёт | `RADIO_LOG_SOURCE=journal`, а службы пишут в файлы (или наоборот) | Приведите в соответствие, затем `sudo systemctl restart gospot-panel gospot-stage gospot-wizard` |
| Таблицы пустые сразу после перезапуска | Так и задумано: следящий процесс подключается только к хвосту файла, история с диска не восстанавливается | Дождитесь следующего вызова |
| Таблицы пустые сразу после местной полуночи | Файл с датой в UTC сменился | Нормально, он снова наполнится |
| `Dashboard data unavailable, retrying…` | Операторская страница не достаёт до API данных | `systemctl status gospot-panel`, затем `curl -fsS http://127.0.0.1:8787/api/dashboard \| head -c 200` |
| Строки есть, но имена пустые | Нет `DMRIds.dat` либо он ещё разбирается в фоне | `ls -l /usr/local/etc/DMRIds.dat`, затем §8 |
| Kiosk пишет `Call history unavailable` | У следящего процесса нет пригодного источника вообще | Как выше |
| Нет RF-вызовов YSF (или P25, NXDN, M17), хотя вызовы DMR видны; `Trx` во время передачи держит предыдущий режим | GoSpot 0.12.2 или старше: разбор не знал этих строк вызовов (issue #25) | Обновитесь до 0.12.3 или новее ([INSTALL.ru.md, раздел 4](INSTALL.ru.md#4-обновление)) |

Учтите, что классический дашборд **никак не предупреждает** о неудачном
опросе: он оставляет на экране последние хорошие данные. Если вы
подозреваете, что он «замёрз», сравните время в шапке с часами или
откройте `/kiosk`, где состояние `Connection lost` показывается явно.

`http://<host>:8787/` с другой машины даёт `Connection refused`: панель
состояния слушает только loopback (`PANEL_LISTEN_ADDRESS=127.0.0.1`, в том
числе после обновления). Пользуйтесь панелью оператора, `curl` на самой плате
или откройте её в сеть: `PANEL_LISTEN_ADDRESS=0.0.0.0` (или только метрики:
`METRICS_LISTEN=0.0.0.0:9101`) и `systemctl restart gospot-panel`
([OPERATION.ru.md, раздел 15.1](OPERATION.ru.md#151-как-включить)).

Отдельно: индикаторы модема и мастера на старой странице состояния по
адресу `http://127.0.0.1:8787/` распознают только сеть DMR, буквально
названную `GoDMRServer`; при любом другом имени сети они остаются в
состоянии «неизвестно». Пользуйтесь ячейками **Network Status** дашборда и
журналом.

---

## 8. Справочники устарели

Симптомы: вашего мастера или рефлектора нет в списке; на kiosk пустые имена
групп и операторов; запрос соединения отклонён с `unknown target`;
`gospot doctor` пишет `host files FAIL DMRIds.dat missing (sudo systemctl
start gospot-hostfiles.service)`.

### Что должно быть на месте

Всё лежит в `/usr/local/etc`:

```
DMR_Hosts.txt  YSFHosts.txt  FCSHosts.txt  P25Hosts.txt  NXDNHosts.txt
M17Hosts.txt   XLXHosts.txt  DCS_Hosts.txt DExtra_Hosts.txt DPlus_Hosts.txt
APRSHosts.txt  DMRIds.dat    NXDN.csv
TGList_BM.txt  TGList_P25.txt TGList_NXDN.txt TGList_YSF.txt
nextionGroups.txt nextionUsers.csv
```

### Проверка

```sh
ls -l --time-style=long-iso /usr/local/etc/*.txt /usr/local/etc/DMRIds.dat /usr/local/etc/*.csv

# Когда таймеры срабатывали последний раз и когда сработают снова?
systemctl list-timers 'gospot-hostfiles*' --all --no-pager
systemctl status gospot-hostfiles.timer gospot-hostfiles-missing.service --no-pager
sudo journalctl -u gospot-hostfiles -u gospot-hostfiles-missing -n 50 --no-pager
```

Оба таймера запускают `/usr/local/sbin/HostFilesUpdate.sh` однократной
службой `gospot-hostfiles.service`. `gospot-hostfiles.timer` — суточный
прогон со случайной задержкой до двух часов (в том числе после загрузки), с
догоном прогона, пропущенного пока плата была выключена.

### Нет сразу после первой загрузки

`gospot-hostfiles-missing.timer` скачивает отсутствующие справочники через
минуту после каждой загрузки: на новом образе с сетью они появляются через
несколько минут. Пока нет `DMRIds.dat` или `DMR_Hosts.txt`, а загрузка не
удаётся (ещё нет сети или DNS, сайт недоступен),
`gospot-hostfiles-missing.service` повторяет попытку каждые
`HOSTFILES_MIN_INTERVAL` секунд (10 минут) около шести часов; между
попытками `systemctl status gospot-hostfiles-missing.service` показывает
`activating (auto-restart)`. Если файлов всё ещё нет, проверьте сеть
(`gospot doctor`: `network`, `DNS`) и запустите обновление сами (ниже);
после шести часов неудач попробуют снова суточный таймер и следующая
загрузка. На плате, установленной из пакетов, ту же загрузку запускает
установка или обновление `gospot-radio`.

### Принудительный прогон

Из дашборда: **Update** (`/manage/#update`) запускает тот же самый скрипт, а
затем `apt-get update` и `apt-get upgrade`. Из командной строки, только
справочники:

```sh
sudo systemctl start gospot-hostfiles.service
sudo journalctl -u gospot-hostfiles -n 50 --no-pager
ls -l --time-style=long-iso /usr/local/etc/DMR_Hosts.txt
```

Или напрямую, чтобы видеть вывод:

```sh
sudo /usr/local/sbin/HostFilesUpdate.sh; echo "exit=$?"
```

### Когда он ничего не делает

`HostFilesUpdate.sh` — собственный обновлятор GoSpot (`client/` репозитория
[gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles)). Он
скачивает файлы с сайта справочников GoSpot из `HOSTFILES_BASE_URL` в
`/etc/gospot/gospot.conf` и пишет по строке на каждое решение:

* **`checked N s ago; nothing to do`.** Запуск в пределах
  `HOSTFILES_MIN_INTERVAL` секунд после последней полной проверки ничего не
  делает. Обновить сейчас: `sudo /usr/local/sbin/HostFilesUpdate.sh --force`.
* **`the host-file site has not changed`.** `manifest.json` не менялся с
  прошлого запуска, скачивать нечего.
* **`...; host files left as they are`.** Сайт недоступен, или загрузка
  оборвалась, не совпала по размеру или контрольной сумме, или заняла больше
  `HOSTFILES_TIMEOUT`. Установленные файлы остаются ровно такими, как были.
  Проверьте сайт с платы:

```sh
. /etc/gospot/gospot.conf
curl -fsS "$HOSTFILES_BASE_URL/manifest.json" | head -c 300; echo
```

* **`X: not published, keeping the current copy`.** Сайт этот файл не
  публикует; ваша копия остаётся.
* **Имена всё ещё пустые после обновления.** `DMRIds.dat` большой и
  разбирается в фоне, поэтому имена появляются через несколько секунд после
  изменения файла. Проверьте, что файл правдоподобен:

```sh
wc -l /usr/local/etc/DMRIds.dat
head -n 3 /usr/local/etc/DMRIds.dat
```

Ваши добавления в `HOSTFILES_LOCAL_DIR` (`/root`, как в Pi-Star) вливаются
при каждом запуске; см. README gospot-hostfiles.

`CCS_Hosts.txt` среди загружаемых файлов нет — так и задумано.

После обновления справочников заново откройте страницу Configuration или
менеджера соединений, чтобы списки пересобрались. Перезапускать ничего не
нужно: дашборд перечитывает справочник, как только меняются его время
изменения или размер.

---

## 9. Закончилось место на диске

### Что вы видите

Службы перезапускаются по кругу, `No space to write` в журнале
D-StarRepeater, сохранения не проходят, дашборд пустеет.

### Проверка

```sh
df -h /
df -h /var/log
sudo du -xh --max-depth=1 /var/log | sort -h | tail -n 15
sudo du -xh --max-depth=1 /var/log/gospot | sort -h | tail -n 15
journalctl --disk-usage
```

### Что watchdog делает сам

`gospot-watchdog.service` проверяет каждые пять минут и, **когда том
`/var/log` заполнен больше чем на 90 %**, убирается сам:

* удаляет ротированные `*.1` и `*.1.gz` в корне `/var/log`;
* удаляет файлы `*.log` в `/var/log/gospot` старше суток;
* удаляет файлы `*.gz` где угодно под `/var/log` старше суток;
* обрезает сегодняшний журнал контроллера до последних 500 строк и
  перезапускает контроллер.

Поэтому если диск заполнился, а затем всё восстановилось с перезапуском
контроллера в журнале, это был watchdog, а не сбой. Проверьте, что он
действительно работает:

```sh
systemctl is-active gospot-watchdog.service
sudo journalctl -u gospot-watchdog -n 50 --no-pager
```

### Вручную

```sh
# Старые радиожурналы
sudo find /var/log/gospot -name '*.log' -mtime +1 -print -delete

# Журнал systemd
sudo journalctl --vacuum-size=50M

# Всё, что оставил apt
sudo apt-get clean
sudo apt-get autoremove --purge
```

Если корневая файловая система мала, потому что образ не был расширен:

```sh
sudo /usr/local/sbin/gospot-expand
sudo reboot
```

---

## 10. Проверка того, что настройка действительно записалась

Карточка итога под `Apply Changes` перечисляет файлы, ключи и службы,
которые, по словам платы, изменены (`Changed: nothing: the board already had
these values`, если форма совпала с тем, что на диске; нетронутую страницу
отправить уже нельзя), поэтому сначала прочтите её. Но это всё же отчёт самой
платы: надёжная проверка — прочитать файл.

### Сравните до и после

```sh
# Перед нажатием Apply
sudo cp -a /etc/mmdvmhost /tmp/mmdvmhost.before

# ... внесите изменение в веб-интерфейсе, нажмите Apply, дождитесь карточки итога

sudo diff -u /tmp/mmdvmhost.before /etc/mmdvmhost
```

Либо посмотрите именно тот ключ, который должен был измениться:

```sh
sudo sed -n '/^\[DMR\]/,/^\[/p' /etc/mmdvmhost
sudo grep -n '^ColorCode=' /etc/mmdvmhost
sudo sed -n '/^\[DMR Network 1\]/,/^\[/p' /etc/dmrgateway
```

### Действительно ли перезапустились службы?

```sh
systemctl show mmdvmhost.service dmrgateway.service \
  -p ActiveState -p SubState -p ActiveEnterTimestamp -p InvocationID -p NRestarts
```

Изменившийся `InvocationID` и свежий `ActiveEnterTimestamp` означают, что
юнит действительно перезапустился. Растущий `NRestarts` после изменения
означает, что он падает по кругу на новой конфигурации — читайте журнал.

### Какая страница что пишет

| Страница | Какие файлы может записать | Что перезапускает |
|---|---|---|
| Configuration → `Apply Changes` | любой из 20 файлов радиоконфигурации, а также маркеры контроллера, `/etc/hostname`, `/etc/hosts`, `/etc/hostapd/hostapd.conf`, `/etc/timeserver.dissable`, `/etc/hostfiles.nodextra`, `/etc/hostfiles.ysfupper`, `/etc/hostap.off`, `/etc/crontab`, `/usr/local/sbin/gospot-upnp.service` | все установленные радиослужбы |
| Configuration → `Set Password` | `/etc/gospot/wizard/admin-password`, пароль Linux-учётной записи `gospot` | только `gospot-wizard.service` (через 2 с) |
| Configuration → `Set PSK` | `/etc/hostapd/hostapd.conf` | ничего |
| Expert → Quick Edit | один этот файл | службу этого файла |
| Expert → Full Edit | один этот файл | `dmrgateway` → MMDVMHost + DMRGateway; `gospot-remote` → `gospot-remote`; Wi-Fi, cron, RSSI → ничего |
| Expert → API Keys | `/etc/bmapi.key`, `/etc/dapnetapi.key`, `/etc/tgifapi.key` | ничего |
| Expert → CSS Tool | `/etc/gospot-css.ini` | ничего |
| Wi-Fi | `/etc/wpa_supplicant/wpa_supplicant.conf` либо профили NetworkManager, `/etc/modprobe.d/gospot-wifi-country.conf` | ничего (переподключает интерфейс) |
| Calibration → `Save Offset` | `/etc/mmdvmhost` `[Modem] RXOffset` (и `TXOffset`, только если такой ключ уже есть) | MMDVMHost |

### Почему изменение могло быть отклонено

* `The configuration changed since this page was loaded; reload it` — файл
  изменился под вами (другая вкладка, другой сеанс, восстановление из
  архива). Ничего не записано. Перезагрузите страницу и повторите правку.
* Красная рамка с английским сообщением — значение не прошло проверку, и
  **ничего не записано**.
* `operation failed; previous settings restored` — запись или перезапуск
  сорвались на полпути, и плата всё вернула назад.
* `interrupted operation; inspect private pending backup` — предыдущий
  Apply был прерван (потеря питания, убитый помощник), и плата отказывается
  что-либо трогать, пока не посмотрит человек:

```sh
sudo ls -l /var/lib/gospot/configure-pending.json
sudo python3 -m json.tool /var/lib/gospot/configure-pending.json | head -n 40
```

В этом файле лежит исходный текст каждого файла, который собиралась
записать прерванная операция. Сравните его с тем, что на диске, почините
файлы, убедитесь, что затронутые службы в нужном состоянии, и удалите его:

```sh
sudo rm /var/lib/gospot/configure-pending.json
```

### О соседних ключах

Файл, которого ваша правка касается, дополнительно получает классические
«каждый-раз» приведения для уже имеющихся ключей — например
`[General] RFModeHang` и `NetModeHang` выставляются в `300` в
`/etc/mmdvmhost`, а из `/etc/ysfgateway` убирается старая секция
`[aprs.fi]`. Несколько лишних изменённых строк в diff — это ожидаемо.
Чего не должно меняться **никогда** — это файл, которого вы не трогали
вообще.

---

## 11. Как безопасно откатить изменение

В порядке предпочтения.

### Восстановить резервную копию

Сделайте её **заранее**, на странице **Backup/Restore**
(`/manage/#backup`) → `Download Configuration`. Чтобы откатиться, загрузите
тот же файл через `Restore Configuration`. Плата проверяет архив до того,
как что-либо записать, делает снимок каждого затрагиваемого файла, и если
какой-то шаг не удался — возвращает всё назад и сообщает
`Restore failed; previous configuration restored.`

Успешное восстановление печатает:

```
Your .zip file was uploaded and unpacked (N files).
Writing new Config
Installed N file(s).
Starting Services.
Configuration restored.
```

Помните, что есть в архиве и чего нет: радиоконфигурация, маркер
контроллера, имя узла, `/etc/hosts`, Wi-Fi, три ключа API, оформление и
`RSSI.dat` — есть; пароли админки и системы, а также TLS-материал — нет.
И помните, что архив содержит ваш ключ Wi-Fi и ключи API открытым текстом —
храните его в надёжном месте.

Классические архивы Pi-Star (`Pi-Star_Config_*.zip`) тоже восстанавливаются.

### Вернуть прежнее значение

Для одной настройки это обычно быстрее всего: откройте ту же страницу,
введите прежнее значение, нажмите `Apply Changes`. Всё, что страница
Configuration умеет записывать, она умеет записывать и обратно.

### Factory Reset

**Configuration → Factory Reset**, как последнее средство. Он возвращает
все файлы радиоконфигурации к заводским значениям, удаляет оба маркера
контроллера и файл оформления, создаёт маркер MMDVMHost чистой установки (модем
не выбран) и перезапускает радиослужбы. Он сохраняет
Wi-Fi (чтобы вы не потеряли доступ к плате), Auto AP, имя узла, часовой
пояс, `/etc/crontab`, ключи API, `RSSI.dat`,
`/etc/gospot/gospot.conf`, пароль админки, TLS-сертификат и пароль
Linux-учётной записи `gospot`. Перезагрузки он не делает.

После него контроллер — MMDVMHost с **Radio/Modem Type** `--` и без пароля
хотспота BrandMeister: снова выберите модем и примените.

### Откатить вручную

Файлы конфигурации — обычный текст с тем владельцем и режимом, которые
задал пакет, поэтому копию, снятую через `cp -a`, можно просто положить
обратно:

```sh
sudo cp -a /etc/mmdvmhost /tmp/mmdvmhost.before     # до
sudo cp -a /tmp/mmdvmhost.before /etc/mmdvmhost     # после
sudo systemctl restart mmdvmhost.service dmrgateway.service
```

Не правьте файл вручную, пока открыта страница дашборда для него: страница
затем откажется сохранять с сообщением
`The file changed since this page was loaded; reload it`, и это система
работает как задумано.

---

## 12. Сеанс калибровки оставил узел вне эфира

Запуск калибровки намеренно останавливает MMDVMHost. Он восстанавливается
автоматически, но если что-то пошло совсем не так:

```sh
# MMDVMHost лежит, а калибровка не идёт?
pgrep -a MMDVMCal
pgrep -a MMDVMHost
sudo ls -l /var/lib/gospot/calibration-held.json

# Вернуть всё на место
sudo /usr/lib/gospot/gospot-calibrate restore
systemctl is-active mmdvmhost.service gospot-watchdog.service
```

Обычно это не требуется: если страница перестала опрашивать, сеанс
останавливается, а MMDVMHost восстанавливается через 30 секунд, один сеанс
не может идти дольше часа, и восстановление всё равно выполняется после
каждого сеанса. Надпись `Finnished...` — это собственное написание MMDVMCal,
и она просто означает, что сеанс закончился.

---

## 13. Как собрать отчёт для issue

Встроенного сборщика диагностики нет. Соберите это вручную — именно это
попросит любой, кто будет разбираться. Запускайте от root и прочитайте
результат, прежде чем публиковать.

```sh
out=/tmp/gospot-report-$(date -u +%Y%m%dT%H%M%SZ).txt
{
  echo "=== release ==="
  cat /etc/gospot-release 2>/dev/null
  cat /etc/os-release
  uname -a
  dpkg-query -W 'gospot*' 2>/dev/null

  echo; echo "=== settings ==="
  cat /etc/gospot/gospot.conf

  echo; echo "=== controller ==="
  ls -l /etc/dstar-radio.* 2>/dev/null

  echo; echo "=== units ==="
  systemctl list-units 'mmdvmhost*' 'dmrgateway*' '*gateway*' 'dstarrepeater*' \
    'timeserver*' 'ysf2*' 'dmr2*' 'nxdn2*' 'mobilegps*' 'gospot-*' --all --no-pager
  systemctl list-timers --all --no-pager

  echo; echo "=== resources ==="
  uptime; free -h; df -h /; df -h /var/log
  cat /sys/class/thermal/thermal_zone0/temp 2>/dev/null

  echo; echo "=== serial devices ==="
  ls -l /dev/ttyAMA* /dev/ttyACM* /dev/ttyUSB* /dev/ttyS* 2>/dev/null

  echo; echo "=== modem section ==="
  sed -n '/^\[Modem\]/,/^\[/p' /etc/mmdvmhost 2>/dev/null

  echo; echo "=== host files ==="
  ls -l --time-style=long-iso /usr/local/etc/*.txt /usr/local/etc/DMRIds.dat \
    /usr/local/etc/*.csv 2>/dev/null

  echo; echo "=== placeholders still present ==="
  grep -rniE 'M1ABC|1234567|TOPSECRET' /etc/mmdvmhost /etc/dmrgateway /etc/ysfgateway \
    /etc/p25gateway /etc/nxdngateway /etc/m17gateway /etc/dgidgateway /etc/aprsgateway \
    /etc/dapnetgateway /etc/ircddbgateway /etc/timeserver /etc/dstarrepeater 2>/dev/null

  echo; echo "=== journal, this boot ==="
  journalctl -b --no-pager -n 400 -u gospot-panel -u gospot-stage -u gospot-wizard \
    -u gospot-hostfiles -u gospot-watchdog -u gospot-remote \
    -u mmdvmhost -u dmrgateway

  echo; echo "=== controller log, last 300 lines ==="
  tail -n 300 /var/log/gospot/MMDVM-$(date -u +%F).log 2>/dev/null

  echo; echo "=== gateway log, last 200 lines ==="
  tail -n 200 /var/log/gospot/DMRGateway-$(date -u +%F).log 2>/dev/null
} | sudo tee "$out" >/dev/null
echo "$out"
```

Прежде чем прикладывать файл, **уберите секреты**. Файлы конфигурации и
журналы могут содержать:

* пароли мастера DMR и Hotspot Security
  (`/etc/mmdvmhost [DMR Network] Password`,
  `/etc/dmrgateway [DMR Network *] Password`, пароли
  `[BrandMeister]`/`[TGIF]` в маркере контроллера);
* `remotePassword` из ircDDBGateway;
* `AuthKey` для DAPNET;
* ключи API в `/etc/bmapi.key`, `/etc/dapnetapi.key`, `/etc/tgifapi.key`;
* ключи Wi-Fi в `/etc/wpa_supplicant/wpa_supplicant.conf` или в
  NetworkManager и `wpa_passphrase` точки Auto AP;
* пароль админки в `/etc/gospot/wizard/admin-password`.

Приведённый скрипт этих файлов не читает, но `/etc/gospot/gospot.conf` и
журналы всё равно стоит просмотреть глазами. Быстрая чистка:

```sh
sed -i -E 's/(Password|AuthKey|apikey|psk|PASS)=.*/\1=REDACTED/I' "$out"
```

Также напишите словами:

* что вы делали, что ожидали и что получилось;
* какая страница или команда и какое именно сообщение вы увидели;
* время события в UTC, чтобы можно было найти строки журнала;
* работали ли вообще когда-нибудь на этой плате модем, мастер DMR и тот
  режим, о котором речь.

Сообщайте на <https://github.com/shaposhnikoff/gospot-radio/issues>.

---

## 14. Краткая памятка

```sh
# Службы
systemctl status gospot-stage gospot-panel gospot-wizard --no-pager
sudo systemctl enable --now mmdvmhost.service
sudo systemctl restart mmdvmhost.service dmrgateway.service
sudo /usr/share/gospot-radio/gospot-radio-condition ysfgateway; echo "exit=$?"   # почему юнит не запускается

# Журналы
sudo tail -f /var/log/gospot/MMDVM-$(date -u +%F).log
sudo journalctl -u gospot-wizard -n 100 --no-pager

# Настройки
grep -vE '^\s*(#|$)' /etc/gospot/gospot.conf
sudo systemctl restart gospot-panel gospot-wizard gospot-stage   # после правки

# Справочники
sudo systemctl start gospot-hostfiles.service
systemctl list-timers gospot-hostfiles.timer --all --no-pager

# Доступ в админку
sudo cat /etc/gospot/wizard/admin-password
sudo openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout -fingerprint -sha256

# Модем
sudo systemctl stop mmdvmhost.service && sudo /usr/local/sbin/gospot-findmodem \
  && sudo systemctl start mmdvmhost.service

# SSH после перепрошивки (на вашем компьютере)
ssh-keygen -R gospot.local

# Состояние
curl -fsS http://127.0.0.1:8789/health
curl -fsS http://127.0.0.1:8787/api/dashboard | head -c 300
```

Файл настроек `/etc/gospot/gospot.conf` — это conffile пакета: ваши правки
переживают обновление пакета, а новые ключи из более новой версии
дописываются в него, не затрагивая ваших строк. После правки перезапустите
`gospot-panel`, `gospot-wizard` и `gospot-stage`. Если значение
некорректно, службы не стартуют и сообщают, какой ключ неверен:

```sh
sudo journalctl -u gospot-panel -n 20 --no-pager
```
