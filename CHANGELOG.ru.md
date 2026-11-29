# Журнал изменений

[EN](CHANGELOG.md) | **RU** · Обзор: [README.ru.md](README.ru.md)

Что изменилось в каждой версии GoSpot — для тех, кто держит плату. Оба
пакета, `gospot` (дашборд) и `gospot-radio` (радиочасть), всегда одной
версии.

- С 0.12.1 каждая версия — релиз GitHub
  [`v<major>.<minor>.<patch>`](https://github.com/shaposhnikoff/gospot-radio/releases)
  с обоими пакетами `.deb`, `SHA256SUMS` и описанием на английском и русском;
  она же попадает в [apt-репозиторий](https://shaposhnikoff.github.io/gospot-repo/)
  (`bookworm` и `trixie`). С 0.12.3 к релизу приложен и образ Raspberry Pi
  OS Trixie armhf, собранный из этих пакетов.
- Версии с 0.3.0 по 0.12.0 публиковались только пре-релизами CI
  `deb-<запуск>-<коммит>`; их даты — даты коммитов версий.
- Номера issues ведут в
  [GitHub Issues](https://github.com/shaposhnikoff/gospot-radio/issues);
  коды задач бэклога (PROF-01, ...) описаны в
  [docs/BACKLOG.md](docs/BACKLOG.md).

## Не выпущено

### Исправлено

- **POCSAG Net и монитор на плате без DAPNET**: при выключенном режиме POCSAG
  и оставшемся `[POCSAG Network] Enable=1` главная показывала красную
  `POCSAG Net`, а монитор сетей трижды перезапускал DAPNETGateway и звал
  оператора, хотя MMDVMHost открывает сеть POCSAG только при включённом
  режиме, а шлюз ни разу не настраивали. Теперь `POCSAG Net` требует и режим
  POCSAG (главная, монитор, условие запуска `dapnetgateway`), а монитор не
  перезапускает демон, который его юнит отказывается запускать
  (конфигурация-заглушка): он один раз пишет причину.

### Изменено

- **Поиск в длинных списках хостов на Configuration**: у YSF Startup Host,
  списка модемов и других списков, где 20 и больше записей с названиями,
  перед списком стоит поле поиска. Каждое введённое слово должно найтись в
  записи (номер, имя или страна, в любом порядке); список показывает только
  совпадения, выбранный хост остаётся первым, Enter выбирает первое
  совпадение. У числовых списков вроде DMR ESSID поиска нет.

## 0.12.9 — 2026-11-29

Выпущено 2026-11-29: [v0.12.9](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.9).

### Безопасность

- **Конфигурации радиочасти закрыты от других учётных записей** (SEC-01, [#21](https://github.com/shaposhnikoff/gospot-radio/issues/21)):
  в INI радиочасти и маркерах контроллера лежат пароль Hotspot Security и
  пароли других сетей, а права были `644` — читать могла любая локальная
  учётная запись. Теперь это root:`gospot-radioconf` `640`
  (`RADIO_CONFIG_GROUP`, `RADIO_CONFIG_MODE`); службы GoSpot и юниты радио
  читают их через эту группу. Обновление один раз на плате переводит
  доступные всем файлы root и записывает их список в
  `/var/lib/gospot/radio-modes-migrated`; файлы с другим владельцем не
  трогаются. Новые файлы (первая установка, Factory Reset, Restore, новый
  маркер) создаются так же; правки сохраняют владельца и права файла. См.
  [docs/FILES.ru.md](docs/FILES.ru.md#радио).

### Радиочасть

- **Конфигурации по умолчанию из апстрима** ([#35](https://github.com/shaposhnikoff/gospot-radio/issues/35)):
  новые и сброшенные файлы радиочасти больше не берутся из `config_clean.zip`
  Pi-Star. `gospot-radio` ставит `gospot-defaults.zip`: конфигурация по
  умолчанию каждой программы из той же ревизии апстрима, из которой GoSpot её
  собирает (у D-Star — встроенные значения самого демона), плюс короткий
  описанный overlay GoSpot — пути GoSpot, позывной `NOCALL`, все режимы и сети
  выключены, шлюзы в режиме демона. Добавлены значения по умолчанию для
  M17Gateway, DAPNETGateway, APRSGateway и MobileGPS, которых в старом архиве
  не было; обновление создаёт только отсутствующие файлы и никогда не меняет
  существующие. После Factory Reset открывается быстрая настройка (Node
  Callsign пуст), а D-Star Link Manager возвращается, когда задан Remote
  Password. См. [docs/BUILD.ru.md](docs/BUILD.ru.md#31-конфигурации-радиочасти-по-умолчанию-radiodefaults).

### Дашборд

- **Уведомление об обновлении**: когда в apt-репозитории GoSpot есть более
  новые `gospot` или `gospot-radio`, чем на плате, в шапке каждой страницы
  появляется небольшая ссылка `Update available: <версия>` на страницу
  Update, которая теперь показывает установленные и доступные версии;
  `gospot status` печатает строку `Update`, а в `/metrics` есть
  `gospot_update_available`. Панель состояния сама читает подписанный индекс
  репозитория (подпись проверяется `gpgv`, `Packages` сверяется с
  `InRelease`) не чаще раза в 6 часов, пока открыта страница; после удаления
  источника apt GoSpot проверка выключена. Новые настройки
  `UPDATE_CHECK_ENABLE`, `UPDATE_CHECK_INTERVAL`, `UPDATE_CHECK_TIMEOUT`,
  `DPKG_STATUS_FILE`, `GPGV_BIN`. См.
  [docs/OPERATION.ru.md](docs/OPERATION.ru.md#111-уведомление-об-обновлении).

### Исправления

- **YSF Link Manager на странице Admin** ([#39](https://github.com/shaposhnikoff/gospot-radio/issues/39)):
  ID рефлектора, записанный в файлах хостов дважды (`FCS00400`), больше не
  прячет весь блок; каждый менеджер линков показывает каждую цель один раз.

## 0.12.8 — 2026-11-28

Выпущено 2026-11-28: [v0.12.8](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.8).

### Quick Setup и Configuration

- **Quick Setup** ([#34](https://github.com/shaposhnikoff/gospot-radio/issues/34)):
  `/manage/#setup` открывается сам на ненастроенной плате — станция, модем
  (с проверкой без записи), частота, режимы с главными настройками, смена
  заводского пароля, сводка того, что будет записано, и один Apply, затем
  «сохранить как профиль». Также для новых профилей (Profiles → *New with
  Quick Setup*) и как `sudo gospot setup`. Мастер отправляет форму
  Configuration, поэтому файлы побайтно совпадают с ручной настройкой.
- **Hotspot Security до Apply** ([#32](https://github.com/shaposhnikoff/gospot-radio/issues/32)):
  при выборе мастера BrandMeister или TGIF поле пароля появляется сразу и
  подсвечено, пока пустое или стоит пароль из хостфайла; мастер и пароль
  пишутся одним Apply.
- **Понятный Apply** ([#33](https://github.com/shaposhnikoff/gospot-radio/issues/33)):
  кнопка активна только после изменения, показывает ход и карточку итога
  (что изменилось — с маскировкой, какие службы перезапущены) и обновляет
  страницу на месте без перезагрузки; так же в Expert и при переключении
  профиля.

### Релизы

- **apt публикуется сам** ([#37](https://github.com/shaposhnikoff/gospot-radio/issues/37)):
  новый релиз версии сообщает apt-репозиторию через GitHub App владельца, и
  версия появляется в `apt` за несколько минут.

### Первая настройка

- **Сначала Radio/Modem Type.** Configuration отклоняет Apply, после
  которого включён режим MMDVMHost, а тип модема не выбран, и ничего не
  пишет (`Radio/Modem Type: choose your modem first ...`). Раньше такой Apply
  оставлял `/etc/mmdvmhost` без `[Modem] UARTPort`, и MMDVMHost падал при
  запуске ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).
- **Первый рабочий Apply включает радио.** Первый Apply, после которого
  MMDVMHost может работать (контроллер MMDVMHost, выбран модем, включён
  режим), включает `mmdvmhost.service` и `gospot-watchdog.service`, если они
  выключены, — как классический образ запускает их при загрузке.
  Замаскированный юнит не трогается
  ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).
- **Модем не выбран — это видно.** Пока модем не выбран, Configuration
  показывает жёлтую полосу `No modem selected` со ссылкой на строку, строка
  Radio/Modem Type подсвечена с подписью `Choose your modem first`, а
  главная страница админки показывает ту же полосу со ссылкой на
  Configuration. Обе пропадают сразу после выбора модема
  ([#31](https://github.com/shaposhnikoff/gospot-radio/issues/31)).

### Радиослужбы

- **Упавший MMDVMHost — упавший юнит.** MMDVMHost теперь работает в юните
  на переднем плане, поэтому упавший при запуске виден как `failed` с
  причиной в `journalctl -u mmdvmhost` и перезапускается каждые 5 секунд,
  а не отчитывается systemd об успехе. `mmdvmhost.service` не запускается с
  пустым `[Modem] UARTPort` и пишет почему. Шлюзы проверяются на живость
  сразу после запуска
  ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).
- Поставляемая чистая конфигурация содержит `[Modem] Protocol=uart` и
  `UARTPort=` (порт по умолчанию)
  ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).
- **Причина видна.** Монитор состояния сети следит и за самим MMDVMHost и
  показывает `MMDVMHost not running since ...: <последняя строка ошибки>`;
  `gospot doctor` показывает ту же строку и сообщает, если режимы включены
  без типа модема ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).

- **Быстрая настройка.** На плате, которая ещё не настроена (заводской
  позывной `M1ABC` или не выбран модем), админка открывает короткий мастер
  `#setup`: станция с именем DMR ID из RadioID, модем с кнопкой *Check
  modem*, частота, режимы с коротким шагом на каждый, новый пароль вместо
  `raspberry` и итог платы *было → станет* перед одним Apply тем же путём,
  что и Configuration; результат можно сохранить профилем. *Profiles → New
  with Quick Setup* так же собирает новый профиль, а `sudo gospot setup`
  спрашивает то же в терминале. В Configuration DMR или NXDN ID, введённый в
  строку, которую только что открыл переключатель режима, теперь сохраняется
  тем же Apply, а выбор Duplex сразу показывает строки RX и TX (WIZ-01,
  [#34](https://github.com/shaposhnikoff/gospot-radio/issues/34)).

## 0.12.7 — 2026-11-28

[Релиз](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.7)

- **На новой плате видны переключатели режимов.** Установка или обновление
  `gospot-radio` создаёт маркер контроллера MMDVMHost
  `/etc/dstar-radio.mmdvmhost` (модем не выбран), если на плате нет ни одного
  маркера, поэтому свежепрошитый образ сразу показывает **MMDVMHost
  Configuration** и **Radio/Modem Type**. Существующий маркер не трогается;
  Factory Reset создаёт маркер новой платы заново; на плате без маркера
  *Apply Changes* с Control Software на MMDVMHost создаёт его
  ([#28](https://github.com/shaposhnikoff/gospot-radio/issues/28)).
- **Справочники — через минуты после первой загрузки.** Новый
  `gospot-hostfiles-missing.timer` через минуту после загрузки скачивает
  списки хостов и `DMRIds.dat`, пока их нет, и повторяет попытку каждые
  `HOSTFILES_MIN_INTERVAL` (10 минут) около шести часов; установка или
  обновление пакета запускает его сразу. Раньше случайная задержка
  ежедневного таймера оставляла новую плату без них до двух часов
  ([#27](https://github.com/shaposhnikoff/gospot-radio/issues/27)).
- `gospot doctor` на новой плате отмечает проверки модема и мастера DMR как
  `SKIP radio not enabled yet (Configuration > Apply)`, а не как ошибку, а
  подсказка по справочникам называет `sudo systemctl start
  gospot-hostfiles.service` ([#27](https://github.com/shaposhnikoff/gospot-radio/issues/27)).
- **Controller Mode показывает Duplex при `[General] Duplex=1`.** Дуплексная
  плата, оставшаяся с RX = TX и `Duplex=1`, показывала `Simplex Node`, и
  выбор его был «No change»; теперь это настоящее изменение, которое пишет
  `Duplex=0` ([#24](https://github.com/shaposhnikoff/gospot-radio/issues/24)).
- **Сторож перезапускает только то, что должно работать.**
  `gospot-watchdog` сначала спрашивает собственное условие запуска юнита и
  не трогает юнит, которому работать не положено (режим или сеть выключены,
  другой контроллер, не установлен), записывая причину один раз вместо
  пропущенного перезапуска каждые пять минут
  ([#29](https://github.com/shaposhnikoff/gospot-radio/issues/29)).
- `install-release` (деплой на пилотную плату) называет упавшую проверку
  после установки и ждёт слушателей до `DEPLOY_READY_SECONDS`
  ([#29](https://github.com/shaposhnikoff/gospot-radio/issues/29)).
- **Радиопрограммы собраны из исходников.** 22 радиопрограммы (MMDVMHost,
  DMRGateway, шлюзы YSF, P25, NXDN, M17, DAPNET и APRS, MMDVMCal, мосты
  MMDVM_CM, MobileGPS и другие) и библиотеки дисплеев собираются из
  закреплённых исходников апстрима (`RADIO_SRC_*` в `gospot.conf`) на тех
  ревизиях, из которых были прежние сборки, поэтому форматы конфигураций и
  строки журналов не изменились (REPO-01,
  [#2](https://github.com/shaposhnikoff/gospot-radio/issues/2)).
- Проверки образа: 85 офлайн-проверок и 24 проверки загрузки.

## 0.12.6 — 2026-11-28

[Релиз](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.6)

- **Новая страница Profiles.** Под классической шапкой: карточка **ON AIR**
  с метками режимов, частотой, отметкой `modified` и кнопкой *Back to* к
  предыдущему профилю; полоса **Unsaved changes** с *Update profile*,
  *Save as new* и *Revert*; фильтры по режимам; сетка карточек профилей с
  закреплением, меню (re-apply, rename, duplicate, export, delete) и
  предупреждением о разносе RX/TX в 1 Гц; быстрые клавиши 1-9; подтверждение
  *was → will be* в диалоге; карточки сохранения и импорта с
  перетаскиванием файла ([скриншот](docs/screenshots/profiles.png)).
- Закреплённые профили идут первыми, есть в меню шапки главной страницы
  админки и перечислены на `/kiosk`.
- CLI: `gospot profiles pin`, `unpin` и `update`; API: pin, duplicate,
  capture и update.

## 0.12.5 — 2026-11-28

[Релиз](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.5)

- **Радиопрограммы снова пишут журналы**
  ([#26](https://github.com/shaposhnikoff/gospot-radio/issues/26)):
  - Apply в Configuration, который что-то пишет, добавляет каждой
    пишущей журнал программе недостающий `[Log] FileLevel=1` и дополняет
    `/etc/ysfgateway`, пока используется YSF; заданный вами уровень,
    включая `0`, сохраняется;
  - YSF2DMR, YSF2NXDN и YSF2P25 больше не получают принудительно
    `FileLevel=0`;
  - обновление пакета один раз на каждой плате выполняет миграцию: уровень 0
    или отсутствующий становится 1, `FilePath`, который не является
    каталогом, становится `/var/log/gospot`;
  - `gospot doctor` (`radio logging`) и Live Logs сообщают, если
    используемая программа не пишет журнала, который GoSpot может прочитать;
  - поставляемая чистая конфигурация направляет журналы всех программ в
    `/var/log/gospot`.

## 0.12.4 — 2026-11-28

[Релиз](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.4)

- Profiles: кнопка в строке называется **Activate** (Re-apply у активного
  профиля), активная строка подсвечена, на телефоне действия стоят друг под
  другом во всю ширину.
- **Образ ОС собирается в CI для каждого релиза** из собственных пакетов
  релиза, проверяется офлайн-проверкой и тестом загрузки и прикладывается к
  релизу вместе с `.sha256`, манифестом и обоими протоколами. 0.12.3 —
  первый релиз с образом.

## 0.12.3 — 2026-11-28

[Релиз](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.3)

- **Вызовы YSF в списках услышанных.** Разбор Last Heard читает все форматы
  вызовов, которые пишет поставляемый MMDVMHost: YSF `received RF header`,
  поздние входы D-Star и YSF, голосовые передачи P25, заголовки и поздние
  входы NXDN, M17 voice + data. Раньше RF-вызовы YSF не попадали в Last
  Heard, а `Trx` продолжал показывать предыдущий режим
  ([#25](https://github.com/shaposhnikoff/gospot-radio/issues/25)).

## 0.12.2 — 2026-11-28

[Релиз](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.2)

- **Controller Mode решает Duplex** на модемах с дуплексом: `Simplex Node`
  на дуплексной плате теперь пишет `Duplex=0`; раньше тип модема
  принудительно ставил `Duplex=1` при каждом Apply.
- Релизы получают версии `v<major>.<minor>.<patch>`, заголовок `GoSpot
  <версия>` и сгенерированное описание на английском и русском; каждый push
  по-прежнему публикуется пре-релизом `deb-<запуск>-<коммит>`.
- У репозитория появились фирменный стиль, текст лицензии GPL-2.0-or-later
  и файлы сообщества (участие, безопасность, поддержка, кодекс поведения).

## 0.12.1 — 2026-11-28

[Релиз](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.1) —
первый релиз версии.

- Состояние мастера DMR следует собственному входу MMDVMHost, когда он
  подключается напрямую (`Type=Direct`, без DMRGateway), поэтому
  `/api/status` и `gospot doctor` согласны с зелёной ячейкой `DMR Net`.
- CLI печатает свои сообщения об ошибках целиком (раньше они частично
  маскировались как секреты).

## 0.12.0 — 2026-11-28

- **Командная строка `gospot`** (CLI-01,
  [#3](https://github.com/shaposhnikoff/gospot-radio/issues/3)): состояние,
  услышанные, журналы, doctor, конфигурация, Expert, менеджеры связей,
  BrandMeister и TGIF, калибровка, резервная копия и восстановление,
  обновление, питание, Wi-Fi, профили и другое, у каждой команды есть
  `--json`. Это клиент того же API управления, что и админка; для изменений
  нужен `sudo`, секреты читаются из stdin ([docs/CLI.ru.md](docs/CLI.ru.md)).

## 0.11.0 — 2026-11-28

- **Панель состояния по умолчанию слушает только loopback**
  (`PANEL_LISTEN_ADDRESS=127.0.0.1`); обновление добавляет эту настройку.
  Одни метрики можно открыть через `METRICS_LISTEN=0.0.0.0:9101`
  ([#17](https://github.com/shaposhnikoff/gospot-radio/issues/17)).
- Классическая загрузка журнала модема отдаёт сегодняшний журнал
  контроллера, как Live Logs
  ([#18](https://github.com/shaposhnikoff/gospot-radio/issues/18)).
- Убраны остатки: старая страница журнала, встроенная HTML-форма станции и
  старая копия ключа BrandMeister
  ([#19](https://github.com/shaposhnikoff/gospot-radio/issues/19)).
- CI собирает `gospot-radio` для Bookworm и Trixie, и выпуск `trixie`
  apt-репозитория получает сборку для Trixie.

## 0.10.0 — 2026-11-28

- **apt-репозиторий на каждой плате** (APT-01,
  [#6](https://github.com/shaposhnikoff/gospot-radio/issues/6)): пакет
  `gospot` ставит ключ репозитория и добавляет источник GoSpot для выпуска
  платы (Bookworm или Trixie), поэтому `apt upgrade` и страница Update ставят
  новые релизы. Удалённый или изменённый вами источник не трогается.

## 0.9.0 — 2026-11-28

- **Профили конфигурации** (PROF-01,
  [#8](https://github.com/shaposhnikoff/gospot-radio/issues/8)): именованные
  наборы переключателей режимов, частот, мастеров и стартовых рефлекторов,
  переключаются одним действием после подтверждения *was → will be*;
  настройки станции и пароли в профиль никогда не входят. Экспорт и импорт в
  JSON.

## 0.8.0 — 2026-11-28

- **Метрики Prometheus по желанию** (MET-01,
  [#15](https://github.com/shaposhnikoff/gospot-radio/issues/15)): по
  умолчанию выключены, `METRICS_ENABLE=1` отдаёт `/metrics` (здоровье платы,
  состояние режимов и сети, монитор, вызовы, радиоюниты), дашборд Grafana —
  в `docs/grafana/`.
- **Справочник HTTP API** с примерами `curl` и `jq` (API-01,
  [#16](https://github.com/shaposhnikoff/gospot-radio/issues/16),
  [docs/API.ru.md](docs/API.ru.md)).

## 0.7.0 — 2026-11-28

- **Страница BrandMeister** в админке (BM-01,
  [#5](https://github.com/shaposhnikoff/gospot-radio/issues/5)): хотспот
  так, как его видит BrandMeister, мастер и статические подписки на
  разговорные группы — добавление и удаление с названиями из справочников.
  Один ключ API BrandMeister для всего.

## 0.6.1 — 2026-11-28

- Попугаи работают от радиопользователя; условия запуска проверяются
  быстрее.

## 0.6.0 — 2026-11-28

- **systemd сам запускает каждый радиодемон** (SVC-01,
  [#11](https://github.com/shaposhnikoff/gospot-radio/issues/11)): по юниту
  на демон с `Restart=on-failure`; классические условия запуска стали
  проверкой самого юнита, поэтому юнит, которому не положено работать,
  остаётся неактивным с причиной в журнале. `gospot-radio-takeover` один раз
  переводит в юниты демоны, запущенные старыми обработчиками.

## 0.5.0 — 2026-11-28

- **Включение режима в Configuration сразу показывает его раздел**, и один
  Apply пишет и переключатель, и раздел (CFG-01,
  [#4](https://github.com/shaposhnikoff/gospot-radio/issues/4)).
- **Live Logs: выбор журнала** (LOG-01,
  [#7](https://github.com/shaposhnikoff/gospot-radio/issues/7)): журнал любой
  радиослужбы или служб GoSpot, по дням, с паузой, фильтром, загрузкой
  выбранного журнала и маскированием секретов.

## 0.4.0 — 2026-11-28

- **Монитор состояния сети** (MON-01,
  [#9](https://github.com/shaposhnikoff/gospot-radio/issues/9)): каждые
  10 секунд включённые режимы проверяются по правилам Network Status; режим,
  который остаётся красным или жёлтым, показывается на дашборде, в админке и
  на `/kiosk`, а его шлюз перезапускается в пределах бюджета перезапусков.

## 0.3.4 — 2026-11-27

- Форма Remote Access Password называет учётную запись SSH, только если она
  есть на плате.

## 0.3.3 — 2026-11-27

- Hoseline: длинные названия групп больше не сдвигают столбцы Action и
  Status.

## 0.3.2 — 2026-11-27

- Hoseline предлагает все разговорные группы BrandMeister из справочников,
  с поиском по номеру или названию.

## 0.3.1 — 2026-11-27

- CI собирает и выпускает оба пакета вместе; `gospot-radio` ставит
  загрузчик справочников GoSpot, который качает с зеркала первоисточников
  [gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles).

## 0.3.0 — 2026-11-27

- Первая линия GoSpot: дашборд и HTTPS-админка на Go и Svelte без PHP, на
  совместимой с Pi-Star раскладке, пакеты `gospot` и `gospot-radio` и образ
  Raspberry Pi OS Trixie. Обновления «на месте» с классических пакетов нет
  ([docs/INSTALL.ru.md](docs/INSTALL.ru.md)).
