[English](CLI.md) | **Русский**

# Командная строка `gospot`

`gospot` — интерфейс командной строки GoSpot (CLI-01). Он делает то же, что и
дашборд, из оболочки на плате: показывает состояние, следит за вызовами и
журналами, меняет настройки, связывает и разрывает связи, запускает калибровку
и тест джиттера, делает резервную копию, восстанавливает, обновляет,
перезагружает.

Содержание:

1. [Как это устроено](#1-как-это-устроено)
2. [Кому что можно](#2-кому-что-можно)
3. [Параметры, вывод и коды завершения](#3-параметры-вывод-и-коды-завершения)
4. [Секреты](#4-секреты)
5. [Команды](#5-команды)
6. [Чего CLI пока не умеет](#6-чего-cli-пока-не-умеет)
7. [Дополнение в оболочке](#7-дополнение-в-оболочке)
8. [Как это проверяется](#8-как-это-проверяется)

---

## 1. Как это устроено

CLI — **клиент собственных слушателей GoSpot на плате**, а не вторая
реализация дашборда:

* **чтение** публичных данных идёт с панели состояния на loopback
  (`http://127.0.0.1:PANEL_PORT`, без входа): документ дашборда, состояние,
  строки last heard;
* каждое **изменение** идёт через **HTTPS API управления** на loopback
  (`https://127.0.0.1:MANAGEMENT_PORT/manage/api/...`) со входом
  администратора и той же обработкой CSRF-токена, что и у страницы админки.

Поэтому проверки, ревизия устаревшей формы, порядок перезапуска служб, откат
при неудачном перезапуске и root-помощники — ровно те же, что у дашборда:
`gospot config set dmrColorCode=7` и то же изменение на странице Configuration
пишут побайтово одинаковые файлы (это доказывает стенд,
[раздел 8](#8-как-это-проверяется)). Команда отправляет то же, что и страница:
всю форму (или все ключи редактора) в только что прочитанном виде с вашими
значениями и ревизию этого чтения.

Пакет ставит `GOSPOT_CLI` (`/usr/bin/gospot`) — короткую обёртку, которая
запускает бинарник дашборда в режиме CLI (`/usr/lib/gospot/panel cli "$@"`).
Как и службы, он читает `/etc/gospot/gospot.conf` (другой файл —
`--config FILE`) и отказывается работать с некорректным.

HTTPS-соединение доверяет **только** сертификату управления самой платы,
`WIZARD_CONFIG_DIR/tls-cert.pem`; проверка никогда не отключается. CLI
подключается к `127.0.0.1` и проверяет имя, которое есть в самом сертификате.

## 2. Кому что можно

| Команды | Нужно |
| --- | --- |
| `status`, `heard`, `links`, `service list`, `doctor`, `version`, `completion`, `hoseline`, `api /api/...` | ничего: любой пользователь |
| всё остальное (`log`, `config`, `expert`, `css`, `keys`, `link`, `unlink`, `bm`, `tgif`, `calibrate`, `jitter`, `backup`, `restore`, `update`, `power`, `wifi`, `factory-reset`, `profiles`, `links --managers`, `api /manage/...`) | root: `sudo gospot ...` |

Команды, работающие через API управления, читают пароль администратора из
`WIZARD_CONFIG_DIR/admin-password` (`/etc/gospot/wizard/admin-password`,
доступен только root). Без sudo они останавливаются с сообщением

```
gospot: this command uses the management API and needs the admin password: run it with sudo
```

`doctor` работает и без sudo, но системный журнал читает только с ним.
Отдельной группы без root в этой версии нет.

## 3. Параметры, вывод и коды завершения

```
gospot [--json] [--config FILE] COMMAND [ARGS]
gospot help [COMMAND]
```

* `--json` (в любом месте строки) печатает результат в JSON: ответ API (с
  замаскированными секретами, см. ниже) или небольшой объект вроде
  `{"ok": true}`. Режимы слежения (`heard -f`, `log -f`, `calibrate`) печатают
  по одному JSON-объекту на строку. При ошибке с `--json` печатается и
  `{"error": "...", "status": 409}`.
* Вывод для человека короткий, выровнен по колонкам и никогда не цветной.
* Параметры можно писать до и после аргументов; `--` заканчивает их.

| Код | Значение |
| --- | --- |
| `0` | выполнено |
| `1` | ошибка: плата отказала (сообщение называет HTTP-код и причину), служба недоступна, `doctor` нашёл непройденную проверку |
| `2` | использование: неизвестная команда или параметр, не хватает аргумента, разрушительная команда без `--yes` и без терминала для вопроса |

Разрушительные команды (`power`, `factory-reset`, `restore`, `update`,
`css reset`, `profiles apply`, `profiles update`, `profiles delete`, `wifi down`, `wifi reset`)
спрашивают подтверждение в терминале (`factory-reset` ждёт слово `RESET`); в
скриптах передайте `--yes`.

## 4. Секреты

* **Никогда в аргументах.** Пароли, PSK и ключи API читаются из stdin (первая
  строка) или, в терминале, с запросом без эха (дважды, для подтверждения).
  Секрет, переданный как `NAME=value`, отвергается до любой отправки:

  ```
  $ sudo gospot config set confPassword=abc
  gospot: confPassword is a password: pass it with --secret confPassword (read from stdin), never as an argument
  ```

* **Никогда не печатаются.** Значения полей паролей, PSK, ключей, токенов и
  секретов, значение каждого поля-пароля страницы Configuration и CSRF-токен
  показываются как `••••` и в таблицах, и в `--json`; текст (журналы, файлы
  Full Edit) проходит ту же маскировку, что и Live Logs (`Password=<hidden>`),
  как и сообщения об ошибках с ответом сервера или строкой журнала. Собственные
  сообщения CLI печатаются целиком (`needs the admin password: run it with
  sudo`), а неизвестный параметр повторяется без того, что идёт после `=`.
  `keys show` сообщает только, задан ли ключ: `(set)`.
* Пароль администратора передаётся только в заголовке `Authorization` на
  `127.0.0.1`; CLI ничего не журналирует и никогда не кладёт секрет в
  аргументы процесса или переменные окружения (стенд, пока работает CLI,
  снимает все процессы платы, чтобы это доказать).
* `backup` записывает архив (в нём ключи и пароли) с правами `0600` и никогда
  не перезаписывает существующий файл.

## 5. Команды

### Состояние (без sudo)

```sh
gospot status                 # хост, режимы, сети, Trx, модем, мастер DMR, профиль, монитор, обновление
gospot heard -n 5             # 5 последних вызовов Gateway Activity
gospot heard --local          # Local RF Activity
gospot heard -f               # слежение: новые вызовы и окончание каждого
gospot links                  # связь каждого включённого режима
gospot service list           # состояние systemd радиослужб и служб GoSpot
gospot doctor                 # разбор неисправности одной командой, см. ниже
gospot version
```

```
$ gospot status
Host        gospot (M1ABC), GoSpot 0.10.0, controller mmdvmhost
Modes       DMR
Networks    DMR Net=ok
Trx         Listening
Frequency   TX 438.800000 MHz, RX 438.800000 MHz
Modem       up: Модем ответил на запрос MMDVMHost.
DMR         ID 1234567, CC 1, TS2, masters BM 2341 United Ki..
DMR master  up: DMRGateway подтвердил вход на мастер-сервер.
```

Когда в apt-репозитории GoSpot есть более новый пакет (см.
[OPERATION.ru.md, раздел 11.1](OPERATION.ru.md#111-уведомление-об-обновлении)),
`status` заканчивается строкой вида `Update      0.12.9-1 available (Update page or sudo apt upgrade)`.

`doctor` за один запуск проверяет: отвечает ли панель состояния; ответил ли
модем MMDVMHost (если MMDVMHost не работает: `FAIL`, когда режимы включены, а
Radio/Modem Type не выбран, или юнит включён либо настроен, — с последней
строкой ошибки MMDVMHost из его журнала или сегодняшнего журнала MMDVM; `SKIP`
на плате, где радио пока ничего не требует); вошёл ли DMR на мастер (вход
DMRGateway или, при `Type=Direct`, самого MMDVMHost; пропускается, если сеть
DMR выключена); подняты ли все включённые сети; нет
ли упавших служб; есть ли у платы адрес и разрешается ли имя сервера
хост-файлов (DNS); есть ли `DMR_Hosts.txt` и `DMRIds.dat` и не старше ли они
7 дней (`FAIL`/`WARN` с командой, которая скачает их сейчас:
`sudo systemctl start gospot-hostfiles.service`); заполнена ли корневая файловая система меньше чем на 85 %
(предупреждение) и 95 % (ошибка); синхронизированы ли часы; ошибки в журнале
(с sudo) и строки `E:`/`F:` за последние 24 часа в сегодняшних и вчерашних
журналах MMDVMHost и DMRGateway; `radio logging`: пишет ли журнал каждая
используемая радиопрограмма (её служба включена или запущена), журнал
которой GoSpot читает в Live Logs, то есть стоит ли в её `[Log]`
`FileLevel` от 1 и `FilePath` `GOSPOT_LOG_DIR` (`WARN` называет программу и
причину, например `YSFGateway: file logging is off ([Log] FileLevel=0)`; см.
[TROUBLESHOOTING](TROUBLESHOOTING.ru.md#у-шлюза-нет-журнала)); режимы,
которые монитор сети считает упавшими. Каждая строка — `OK`, `WARN`, `FAIL` или `SKIP`; любой `FAIL` даёт
код `1`.

Остановленный MMDVMHost — неисправность, только если он должен работать. На
новой плате (`mmdvmhost.service` не включён и нет маркера контроллера
`/etc/dstar-radio.mmdvmhost`) `modem` и `DMR master` показывают `SKIP radio
not enabled yet (Configuration > Apply)`. Когда юнит включён, остановленный
MMDVMHost — это `FAIL ... (mmdvmhost.service is enabled; see sudo
gospot log mmdvmhost)`; если маркер есть, а юнит выключен, — `FAIL ...
(dstar-radio.mmdvmhost is configured but not enabled: sudo systemctl enable
--now mmdvmhost.service)`. С контроллером D-StarRepeater `modem` — `SKIP`
(проверка читает MMDVMHost).

```text
modem         SKIP    radio not enabled yet (Configuration > Apply)
DMR master    SKIP    radio not enabled yet (Configuration > Apply)
host files    FAIL    DMRIds.dat missing (sudo systemctl start gospot-hostfiles.service)
```

### Журналы (sudo)

```sh
sudo gospot log                       # источники Live Logs (* — классический по умолчанию)
sudo gospot log dmrgateway            # последние 64 КиБ сегодняшнего журнала DMRGateway
sudo gospot log dmrgateway --day 2026-11-27
sudo gospot log gospot-panel -f       # следить за журналом юнита (Ctrl-C — стоп)
```

### Настройка (sudo)

```sh
sudo gospot config show                       # все элементы: раздел, имя, значение
sudo gospot config show --section dmr
sudo gospot config show dmrColorCode confFREQ
sudo gospot config set dmrColorCode=7
sudo gospot config set MMDVMModeFUSION=ON ysfStartupHost=YSF00001
sudo gospot config set --secret adminPassword  # Remote Access Password, спрашивается дважды
echo "$psk" | sudo gospot config set --secret autoapPsk
sudo gospot config set dmrMasterHost=BM_2341_United_Kingdom --secret bmHSSecurity
```

Имена — это имена элементов страницы Configuration (`config show` их
перечисляет). Переключатели принимают `ON`/`OFF` (а также `on`, `1`, `yes`,
`off`, `0`, `no`); списки — значение варианта или его подпись. Если
переключатель режима открывает новые элементы, CLI сначала спрашивает у платы
страницу с новыми переключателями (как это делает страница), поэтому открытые
элементы можно задать той же командой. Так же работает DMR Master: выбор
мастера BrandMeister или TGIF открывает его строку Hotspot Security, и
`--secret bmHSSecurity` (или `tgifHSSecurity`) задаёт пароль тем же Apply
(issue #32). Элементы отдельной формы Remote Access
Password задаются отдельно. Ответ называет изменённые файлы и перезапущенные
службы:

```
Changed    dmrgateway, mmdvmhost
Restarted  dmrgateway.service, mmdvmhost.service
```

### Быстрая настройка (sudo)

```sh
sudo gospot setup          # Quick Setup в терминале
sudo gospot setup --yes    # то же без последнего вопроса «Apply?»
```

Шаги Quick Setup из админки (WIZ-01,
[OPERATION § 4.18](OPERATION.ru.md#418-быстрая-настройка-quick-setup)) в виде
вопросов: позывной узла (заводской не принимается), CCS7/DMR ID с именем из
RadioID, часовой пояс, Radio/Modem Type, симплекс или дуплекс и частоты,
режимы (список через запятую: `dmr, ysf, dstar, p25, nxdn, m17, pocsag`) и
главные элементы каждого, пароль администратора (обязателен, пока он
заводской `raspberry`; вводится дважды без эха), затем план платы (каждый
ключ *было → станет*, секреты скрыты) и после `yes` — один Apply,
необязательный профиль и пароль последним. Enter оставляет значение в
скобках, `?` показывает варианты списка, Ctrl-D отменяет до любой записи. Как
и страница, команда отправляет форму Configuration (предпросмотры,
`"plan": true`, Apply), так что что записать, решают правила платы. Нужен
терминал; в скриптах — `config set`.

### Expert (sudo)

```sh
sudo gospot expert get mmdvmhost                    # Quick Edit: все разделы и ключи
sudo gospot expert get mmdvmhost DMR ColorCode      # одно значение
sudo gospot expert set mmdvmhost DMR ColorCode=5
sudo gospot expert set dmrgateway "DMR Network 1" --secret Password
sudo gospot expert get --full dmrgateway            # текст Full Edit (секреты замаскированы)
sudo gospot expert edit cron                        # Full Edit в $VISUAL/$EDITOR
sudo gospot expert edit rssidat --from rssi.dat     # или --from - (stdin)
sudo gospot css show
sudo gospot css set Background Page=1a1a1a
sudo gospot css reset --yes
sudo gospot keys show
sudo gospot keys set bm key apikey < bm-key.txt     # ключ из stdin
```

Файлы Quick Edit: `mmdvmhost`, `dmrgateway`, `ysfgateway`, `p25gateway`,
`nxdngateway`, `dapnetgateway`, `ircddbgateway`, `dstarrepeater`,
`timeserver`, `starnetserver` (у плоских файлов один раздел с именем файла).
Файлы Full Edit: `dmrgateway`, `gospot-remote`, `wpaconfig`, `cron`,
`rssidat`. Quick Edit, как и страница, меняет только существующие ключи.
`expert edit` открывает закрытую (`0600`) временную копию и отправляет её,
только если она изменилась.

### Радио (sudo)

```sh
sudo gospot link YSF YSF00001         # YSF, P25, NXDN, M17: цель менеджера связей
sudo gospot link M17 M17-M17 --room C
sudo gospot unlink YSF
sudo gospot link dstar "M1ABC  B" REF001 C
sudo gospot unlink dstar "M1ABC  B"
sudo gospot links --managers          # применимые менеджеры связей и их цели
sudo gospot bm static                 # статические и динамические группы пира
sudo gospot bm static add 2341        # симплекс: слот 0; дуплекс: --slot 1|2
sudo gospot bm static delete 2341
sudo gospot bm drop dynamic           # или: bm drop qso
sudo gospot bm key < bm-key.txt       # ключ BrandMeister API v2 из stdin
sudo gospot tgif static
sudo gospot tgif static add 31665 --slot 2
sudo gospot tgif dynamic set 31665 --slot 1
sudo gospot tgif dynamic unlink --slot 1
sudo gospot tgif legacy link 31665    # платы без токена TGIF
sudo gospot calibrate                 # сеанс MMDVMCal, клавиши из stdin
sudo gospot calibrate status
sudo gospot calibrate offset -150     # пишет [Modem] RXOffset (и TXOffset)
sudo gospot jitter brandmeister       # или dmrplus, hblink; без группы — DMR+
```

`calibrate` запускает MMDVMCal (на это время MMDVMHost остановлен), печатает
его вывод и отправляет каждую введённую строку: `q` — выход, `k` `b` `J` `j`
`n` `f` `F` — как на странице Calibration, `z 25|50|100` — шаг, `e <Гц>` —
частота. Конец ввода или Ctrl-C отправляет `q`; плата перезапускает MMDVMHost.

### Обслуживание (sudo)

```sh
sudo gospot backup                    # GoSpot_Config_<хост>_<дата>.zip в текущий каталог, 0600
sudo gospot backup -o /root/before-change.zip
sudo gospot restore /root/before-change.zip --yes
sudo gospot update --yes              # хост-файлы и пакеты, журнал печатается до конца
sudo gospot power reboot --yes        # или shutdown
sudo gospot factory-reset             # спрашивает RESET; в скриптах --yes
sudo gospot wifi                      # бэкенд, интерфейс, страна, сети (без PSK)
sudo gospot wifi scan
sudo gospot wifi add Field            # PSK с запросом или из stdin; --open — без ключа
sudo gospot wifi remove Club
sudo gospot wifi country UA
sudo gospot wifi reset --yes          # может оборвать ваш собственный сеанс по Wi-Fi
```

### Профили (sudo)

```sh
sudo gospot profiles                              # * активный, *+ активный и изменённый после применения
sudo gospot profiles save "BM 438.800" --description "DMR, CC1"
sudo gospot profiles preview "BM 438.800"         # что изменит применение
sudo gospot profiles apply "BM 438.800" --yes
sudo gospot profiles update "BM 438.800" --yes     # записать в него текущие настройки (спросит)
sudo gospot profiles pin "BM 438.800"             # первым в списках, в меню шапки админки и на /kiosk
sudo gospot profiles unpin "BM 438.800"
sudo gospot profiles export "BM 438.800" -o bm.json
sudo gospot profiles import bm.json --name "BM copy"
sudo gospot profiles delete "BM copy" --yes
```

Профиль указывается именем (регистр не важен) или идентификатором.

### Прочее

```sh
gospot hoseline 91 | aplay -t raw -f MU_LAW -r 8000   # BrandMeister Hoseline, 8 кГц mu-law
gospot api /api/dashboard                              # любой маршрут панели состояния
sudo gospot api /manage/api/system                     # любой маршрут управления, JSON с отступами и маскировкой
echo '{"revision":"…","form":{},"preview":true}' | sudo gospot api -X POST /manage/api/configure --data -
```

`api` принимает маршруты из [API.ru.md](API.ru.md); `POST` получает CSRF-токен
и `Origin`, как и любая другая запись. Двоичные ответы (резервная копия)
отвергаются — для них есть отдельная команда.

## 6. Чего CLI пока не умеет

CLI не добавляет собственных путей записи. Если у API управления нет
маршрута, команда так и говорит и завершается с кодом `1`:

| Команда | Почему |
| --- | --- |
| `service start`, `service stop`, `service restart` | В API управления нет маршрута для запуска, остановки или перезапуска службы: дашборд перезапускает службы только в составе изменения настроек (Apply, Quick Edit, восстановление, профили). `service list` работает. |

Не вошло в эту версию, хотя маршрут в API есть (пока — через `gospot api`):
прошивка модема (`/manage/api/expert/fw`), форма настроек станции
(`/manage/api/config`), редакторы служб DMR и протоколов
(`/manage/api/services`, `/manage/api/protocols`).

## 7. Дополнение в оболочке

```sh
source <(gospot completion bash)     # или добавьте в ~/.bashrc
source <(gospot completion zsh)
```

## 8. Как это проверяется

* **Юнит-тесты Go** (`panel/cli_test.go`, входят в `go test ./...`): разбор
  аргументов и ошибки использования; каждая команда записи против
  HTTPS-фикстуры, которая проверяет вход, метод и путь, `Origin`, CSRF-cookie
  и заголовок, тип содержимого и сравнивает точное JSON-тело с тем, что
  отправляет страница; закреплённый сертификат (другой отвергается до любой
  отправки); отказы без `--yes`; секреты в аргументах отвергаются, читаются из
  stdin и отсутствуют во всём выводе и во всех командах, которые запускает CLI.
* **Изолированный стенд**, `dashboard/qa/real-write/run.sh --cli` (см.
  [BUILD.ru.md](BUILD.ru.md#изолированный-стенд-на-chromium-qareal-write)):
  внутри контейнера CLI и страница меняют одни и те же параметры — Colour Code
  на странице Configuration `1 → 7`, Quick Edit `[DMR] ColorCode 1 → 5`, ключ
  BrandMeister API — и результаты побайтово совпадают, с теми же
  перезапусками; страница показывает значение, записанное CLI; неверное
  значение — `422` без записи; без sudo команды управления отказывают;
  разрушительные команды без `--yes` отказывают. Всё это время снимаются
  командные строки и окружения всех процессов контейнера: ключа API и пароля
  администратора нет ни в одной из них, ни в выводе CLI, ни в журналах служб.
* **Пакет** (`scripts/test-deb-entry`): `/usr/bin/gospot` — ожидаемая обёртка,
  а упакованный ARM-бинарник отвечает на `cli version` версией пакета.
