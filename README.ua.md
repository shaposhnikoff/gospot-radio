<p align="center">
  <img src="docs/brand/icon.svg" alt="Логотип GoSpot" width="128" height="128">
</p>

<h1 align="center">GoSpot</h1>

<p align="center">
  <b>Панель і радіостек цифрового голосового хотспота для Raspberry Pi —<br>
  розкладка файлів сумісна з Pi-Star, у роботі жодного PHP.</b>
</p>

<p align="center">
  <a href="https://github.com/shaposhnikoff/gospot-radio/actions/workflows/deb-release.yml"><img src="https://img.shields.io/github/actions/workflow/status/shaposhnikoff/gospot-radio/deb-release.yml?branch=main&amp;label=build" alt="Стан збирання"></a>
  <a href="https://github.com/shaposhnikoff/gospot-radio/releases/latest"><img src="https://img.shields.io/github/v/release/shaposhnikoff/gospot-radio?label=release" alt="Останній реліз"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPL--2.0--or--later-blue" alt="Ліцензія: GPL-2.0-or-later"></a>
  <a href="docs/INSTALL.md"><img src="https://img.shields.io/badge/platform-Raspberry%20Pi%20%C2%B7%20armhf%20%C2%B7%20Debian%20bookworm%2Ftrixie-c51a4a" alt="Платформа: Raspberry Pi, armhf, Debian bookworm/trixie"></a>
  <a href="https://shaposhnikoff.github.io/gospot-repo/"><img src="https://img.shields.io/website?url=https%3A%2F%2Fshaposhnikoff.github.io%2Fgospot-repo%2F&amp;label=apt%20repo" alt="apt-репозиторій"></a>
  <a href="https://github.com/shaposhnikoff/gospot-radio/discussions"><img src="https://img.shields.io/github/discussions/shaposhnikoff/gospot-radio?label=discussions" alt="Обговорення"></a>
</p>

<p align="center">
  <a href="README.md">EN</a> | <a href="README.ru.md">RU</a> | <b>UA</b>
  &nbsp;·&nbsp; <a href="docs/INSTALL.md">Встановлення</a>
  &nbsp;·&nbsp; <a href="https://github.com/shaposhnikoff/gospot-radio/wiki">Wiki</a>
  &nbsp;·&nbsp; <a href="https://github.com/shaposhnikoff/gospot-radio/discussions">Обговорення</a>
  &nbsp;·&nbsp; <a href="https://github.com/shaposhnikoff/gospot-radio/releases">Релізи</a>
  &nbsp;·&nbsp; <a href="CHANGELOG.md">Зміни</a>
  &nbsp;·&nbsp; <a href="https://www.youtube.com/watch?v=z1854eLqS9U">Відео</a>
</p>

![Операторська панель GoSpot на робочій платі](docs/screenshots/dashboard.png)

<p align="center">
  <a href="https://www.youtube.com/watch?v=z1854eLqS9U"><img src="https://img.youtube.com/vi/z1854eLqS9U/maxresdefault.jpg" alt="Відеоогляд GoSpot на YouTube" width="560"></a><br>
  <sub>▶ <a href="https://www.youtube.com/watch?v=z1854eLqS9U">Відеоогляд на 3 хвилини</a> (англійською, із субтитрами): операторська панель, /kiosk, адміністрування, профілі, CLI <code>gospot</code>, встановлення</sub>
</p>

## Чому GoSpot

- **Швидко й легко.** Один бінарний файл на Go обслуговує операторську панель,
  адміністрування та API; інтерфейс — заздалегідь зібраний бандл Svelte. Ні
  PHP, ні PHP-FPM, ні nginx — під час завантаження сторінки нічого не
  інтерпретується.
- **Сумісність із Pi-Star.** Ті самі файли конфігурації радіочастини в тих
  самих місцях, тож наявне налаштування й далі працює, а класична резервна
  копія відновлюється.
- **Безпечний запис.** Кожна зміна перевіряється, звіряється з ревізією форми
  й відкочується, якщо служба не піднялася.
- **Рідний для Debian.** Два пакети з підписаного
  [apt-репозиторію](https://shaposhnikoff.github.io/gospot-repo/) для Bookworm
  і Trixie, оновлення через `apt` і готовий образ Raspberry Pi OS Trixie,
  доданий до кожного релізу.
- **Піддається автоматизації.** Командний рядок `gospot` робить те саме, що й
  сторінки, з `--json`, поверх задокументованого [HTTP API](docs/API.md).
- **Перевірено.** Модульні тести, 20 браузерних сценаріїв зі справжнім
  бекендом, 87 офлайн-перевірок образу та 24 перевірки завантаженої системи.

## Зміст

- [Стан](#стан) · [Журнал змін](CHANGELOG.md)
- [Що таке GoSpot](#що-таке-gospot) · [Чим GoSpot не є](#чим-gospot-не-є)
  · [Сумісність із Pi-Star](#сумісність-із-pi-star)
- [Що вже працює](#що-вже-працює) · [Підтримуване обладнання та ОС](#підтримуване-обладнання-та-ос)
  · [Швидкий старт](#швидкий-старт)
- [Структура репозиторію](#структура-репозиторію) · [Як це перевірено](#як-це-перевірено)
- [Підтримка та участь](#підтримка-та-участь) ·
  [Ліцензія та авторство](#ліцензія-та-авторство) · [Що заплановано](#що-заплановано)
  · [Родина GoSpot](#родина-gospot)

## Стан

- **Остання версія:** GoSpot 0.12.7 (2026-11-28),
  <https://github.com/shaposhnikoff/gospot-radio/releases/latest>. Кожна
  версія — це реліз `v<major>.<minor>.<patch>` з обома пакетами, `SHA256SUMS`
  та описом англійською й російською; що змінилося в кожній, — у
  [журналі змін](CHANGELOG.md), зокрема те, що вже влито в `main`, але ще не
  випущено.
- **Образ ОС:** CI збирає образ Raspberry Pi OS Lite Trixie armhf із власних
  пакетів кожного релізу, перевіряє його (87 офлайн-перевірок, 24 перевірки
  завантаженої системи) і додає до релізу, починаючи з 0.12.3:
  `gospot-trixie-armhf-<version>.img.xz` в *Assets*
  [останнього релізу](https://github.com/shaposhnikoff/gospot-radio/releases/latest).
- **apt-репозиторій:** обидва пакети у випусках `bookworm` і `trixie`; плата
  отримує нові релізи через `apt upgrade` або сторінку **Update**.
- **Радіопрограми:** від 0.12.7 збираються із закріпленого вихідного коду
  апстриму (`RADIO_SRC_*` у [`gospot.conf`](dashboard/gospot.conf)) на тих
  самих ревізіях, з яких були попередні збірки, тому формати конфігурацій і
  рядки журналів не змінилися. Типові конфігурації радіочастини — це
  апстримні конфігурації кожної програми на тих самих ревізіях із коротким
  оверлеєм GoSpot ([`radio/defaults`](radio/defaults),
  [#35](https://github.com/shaposhnikoff/gospot-radio/issues/35)). З дерев
  Pi-Star досі беруться лише речі, що не мають іншого першоджерела:
  інструменти `sbin`, `platformDetect.sh` і прошивки модемів, які під час
  збирання пакета перейменовуються під розкладку GoSpot.
- **Нова плата:** Configuration одразу показує MMDVMHost Configuration;
  спершу виберіть **Radio/Modem Type**, потім режими й натисніть *Apply
  Changes* — див. [перше налаштування](docs/INSTALL.md#first-time-setup).
- **У роботі:** перебіг і результат Apply у Configuration
  ([#33](https://github.com/shaposhnikoff/gospot-radio/issues/33)) та поле
  Hotspot Security у DMR
  ([#32](https://github.com/shaposhnikoff/gospot-radio/issues/32)); решта
  беклогу — у розділі [Що заплановано](#що-заплановано).

## Що таке GoSpot

- **Бекенд на Go** ([`panel/`](panel)), який обслуговує панель, HTTPS-інтерфейс
  керування та всі записи конфігурації, а також невеликий набір обмежених
  root-помічників на Python і bash ([`panel/helper/gospot-*`](panel/helper)).
- **Інтерфейс на Svelte 5 / TypeScript** ([`dashboard/src`](dashboard/src)),
  який відтворює класичні розмітку, кольори й поведінку Pi-Star.
- **Радіопакет** ([`radio/`](radio)) з MMDVMHost, DMRGateway, шлюзами
  YSF/P25/NXDN/M17/DAPNET/DGId/APRS, міжрежимними мостами, демонами D-Star,
  MMDVMCal і обробниками служб — усе в розкладці Pi-Star; радіопрограми та
  їхні типові конфігурації взято із закріпленого вихідного коду апстриму (з
  дерев Pi-Star досі беруться лише інструменти `sbin`, `platformDetect.sh` і
  прошивки модемів).
- **Образ Raspberry Pi OS Trixie (Debian 13) armhf** ([`image/`](image)), у
  якому ці пакети встановлюються звичайним способом, через `apt`, усередині
  образу.

На виході два пакети Debian: `gospot` (панель) і `gospot-radio`
(радіослужби), архітектура armhf (поточна версія — у [релізах](https://github.com/shaposhnikoff/gospot-radio/releases)). Служби:
`gospot-panel` (збирач даних, внутрішній, порт 8787), `gospot-wizard`
(HTTPS-керування, 8788) і `gospot-stage` (операторська панель, 8789).
Радіоюніти встановлюються **вимкненими**; перший Apply у Configuration з
вибраним Radio/Modem Type та увімкненим режимом вмикає MMDVMHost і сторожову
службу (watchdog), або оператор вмикає їх вручну.

## Чим GoSpot не є

- **Не PHP.** PHP немає ні у вихідному коді, ні в пакетах, ні під час роботи —
  ні PHP-FPM, ні nginx, ні `/var/www/dashboard`. Ніщо не проксується до старої
  панелі й не вбудовується з неї через iframe.
- **Не Pi-Star.** Назва продукту, назви пакетів, службові облікові записи та
  шляхи `gospot-*` — наші власні. Проєкт Pi-Star не схвалює GoSpot, не
  підтримує його і не пов’язаний із ним.
- **Не форк інтерфейсу Pi-Star.** Панель написано з нуля на Svelte і Go, а
  класична панель слугувала лише еталоном поведінки.

## Сумісність із Pi-Star

**Розкладка системи сумісна**: файли конфігурації без суфікса `.ini`
(`/etc/mmdvmhost`, `/etc/dmrgateway`, `/etc/ysfgateway`, …), бінарні файли в
`/usr/local/bin`, скрипти в `/usr/local/sbin`, списки хостів і бази
ідентифікаторів у `/usr/local/etc`, маркери контролера `/etc/dstar-radio.*`.
GoSpot читає й записує саме ті файли, що й оригінал, тож наявна конфігурація
радіочастини й далі працює. **Класичні резервні копії теж сумісні**:
Backup/Restore приймає класичний `Pi-Star_Config_*.zip` і перейменовує ті
файли, які потрібно (`pistar-remote` → `gospot-remote`,
`pistar-css.ini` → `gospot-css.ini`).

**Назви навмисно несумісні**: пакети — `gospot` і `gospot-radio`, файл
налаштувань — `/etc/gospot/gospot.conf`, журнали — у `/var/log/gospot`.
Оновлення «на місці» з плати Pi-Star немає: запишіть образ або встановіть
пакети на чисту систему й відновіть класичну резервну копію — див.
[docs/INSTALL.md](docs/INSTALL.md).

## Що вже працює

**Операторська панель** — `http://<host>:8789/`, без входу:

- Класична панель: стан вузла й модема, частоти RX/TX, увімкнені режими
  MMDVMHost, стан мереж, Last Heard і Local RF Activity, повідомлення POCSAG,
  а коли контролером є DStarRepeater — панелі D-Star (конфігурація шлюзу,
  активні з’єднання з рефлекторами, з’єднання CCS, групи StarNet).
- **Менеджер BrandMeister** (підписки TS1/TS2, статичні розмовні групи,
  скидання динамічних, завершення QSO — з ключем API BM) і **менеджер TGIF**
  (підключення та відключення, а з токеном TGIF — ще й списки статичних TG).
- Менеджери з’єднань YSF, P25, NXDN і M17; **D-Star Link Manager** з журналом
  GoSpot-Keeper (з’єднання та роз’єднання через `remotecontrold`).
- **Програвач BrandMeister Hoseline** під Local RF Activity: лише
  прослуховування, одна розмовна група за раз, звук ретранслює сама плата.
- `/kiosk` — повноекранне табло для телевізора поруч із хотспотом
  (1920×1080, 1280×720 і портретне 1080×1920): поточний виклик з ім’ям
  оператора й назвою розмовної групи або `Listening — last call N min ago`, а
  також останні десять викликів.
- **Монітор стану мережі**: режим, комірка якого в Network Status лишається
  червоною чи бурштиновою, показується (`YSF Net down since 12:03, restarted 1×`)
  на панелі, сторінці адміністрування та `/kiosk`, а його демон
  перезапускається в межах бюджету перезапусків; зупинений MMDVMHost
  показується з останнім рядком помилки.
- `/api/dashboard` і `/api/last_heard.php` — для всього, кому потрібні ці
  дані.

**Адміністрування** — `https://<host>:8788/manage/`, логін `gospot`:

- **Quick Setup** — під час першого запуску сторінка адміністрування відкриває
  короткий майстер: станція (позивний, DMR ID з ім’ям із RadioID), модем (з
  перевіркою модема), частота, режими — по одному короткому кроку на кожен
  (master-сервер BrandMeister і Hotspot Security, рефлектор YSF, …), новий
  пароль замість заводського та підсумок того, що буде записано, перед єдиним
  Apply; результат можна зберегти як профіль, а *Profiles → New with Quick
  Setup* так само створює новий профіль. `sudo gospot setup` запитує те саме
  в терміналі
  ([OPERATION § 4.18](docs/OPERATION.md#418-quick-setup),
  [знімок екрана](docs/screenshots/setup-5-dmr.png)).
- **Configuration** з усіма розділами: Gateway Hardware Information, Control
  Software (контролер, симплекс/дуплекс), MMDVMHost Configuration
  (перемикачі режимів), General Configuration, DMR, D-Star, Yaesu System
  Fusion, P25, NXDN, M17, POCSAG, Mobile GPS, Firewall, Wireless і Remote
  Access Password — а також **Factory Reset**.
- **Expert**: Quick Edit для MMDVMHost, DMRGateway, шлюзів YSF/P25/NXDN/DAPNET,
  ircDDBGateway, TimeServer і DStarRepeater; Full Edit для файлу DMRGateway,
  GoSpot-Remote, файлу Wi-Fi, System Cron і RSSI.dat; **API Keys**
  (BrandMeister, DAPNET, TGIF); **CSS Tool**; **FW** (прошивка модема з
  журналом у реальному часі); **SSH Access** (вебтермінал shellinabox, якщо
  його встановлено); а також **тест джитера** для BrandMeister, DMR+ і HBLink.
- **Wi-Fi**: стан і скидання адаптера, сканування мереж, додавання та
  видалення профілів, код країни — через NetworkManager або класичний
  `wpa_supplicant`, вибір робиться одним налаштуванням.
- **Calibration**: MMDVMCal на модемі плати з графіком у реальному часі,
  статистикою BER і кнопкою *Save Offset*.
- **BrandMeister**: хотспот таким, яким його бачить BrandMeister, його
  master-сервер і підписки на статичні розмовні групи (з ключем API BM).
- **Profiles** — іменовані набори режимів, частот, master-серверів і
  рефлекторів у стилі openSPOT: картка ON AIR, картки профілів із закріпленням
  і швидкими клавішами 1-9, підтвердження *was → will be* перед кожним
  перемиканням, *Update profile* після редагування, експорт та імпорт
  ([знімок екрана](docs/screenshots/profiles.png)).
- **Метрики** (необов’язково): Prometheus `/metrics` з `METRICS_ENABLE=1`,
  на окремому порту з `METRICS_LISTEN=0.0.0.0:9101`, і дашборд Grafana
  ([OPERATION.md §15](docs/OPERATION.md#15-metrics-prometheus-and-grafana)).
- **Live Logs** (журнал будь-якої радіослужби або журнал служби GoSpot, за
  днями, з паузою, фільтром і маскуванням секретів), **Power**
  (перезавантаження та вимкнення), **Update** (файли хостів, бази
  ідентифікаторів і пакети ОС), **Backup/Restore**.

Кожен запис проходить через обмежений помічник, перевіряється, звіряється з
ревізією форми (щоб не записати застарілу) і відкочується, якщо службу не
вдалося перезапустити.

**Командний рядок** — `gospot` на платі ([docs/CLI.md](docs/CLI.md)): `status`,
`heard -f`, `log -f`, `doctor`, `config show/set`, Expert, менеджери з’єднань,
BrandMeister і TGIF, калібрування, резервне копіювання та відновлення,
оновлення, живлення, Wi-Fi, профілі та інше, кожна команда — з `--json`. Це
клієнт того самого API керування, що й сторінка адміністрування, тож його
записи — це записи сторінки; для змін потрібен `sudo`, секрети читаються зі
stdin і ніколи — з командного рядка.

## Підтримуване обладнання та ОС

| | Підтримується |
| --- | --- |
| Плати | Raspberry Pi 2 Model B і новіші |
| Архітектура | наразі armhf (ARMv7+); arm64 заплановано |
| Образ ОС | Raspberry Pi OS Lite Trixie (Debian 13), armhf |
| Наявні плати | Raspberry Pi OS Bookworm і Trixie |

## Швидкий старт

Запишіть образ або встановіть два пакети на Raspberry Pi OS, яка у вас уже
працює. Обидва шляхи, зокрема перехід з наявної плати Pi-Star, описано в
**[docs/INSTALL.md](docs/INSTALL.md)** ([російською](docs/INSTALL.ru.md)).

## Структура репозиторію

| Шлях | Вміст |
| --- | --- |
| [`panel/`](panel) | Бекенд на Go: панель, служба керування, запис конфігурацій, root-помічники в `panel/helper/` |
| [`dashboard/`](dashboard) | Інтерфейс на Svelte (`src/`), файл налаштувань `gospot.conf`, пакет `gospot` (`debian/`, `scripts/`) і тестові стенди Chromium (`qa/`) |
| [`radio/`](radio) | Пакет `gospot-radio`: радіопрограми й демони D-Star, зібрані з вихідного коду, обробники служб на Python 3, таблиця перейменувань, перенесення плати |
| [`image/`](image) | Збирання образу Trixie armhf через Docker + pi-gen (локально й у CI для кожного релізу), юніт першого завантаження, офлайн-перевірка, тест запуску в chroot |
| `Pi-Star_DV_Dash/` (класична панель Pi-Star, зберігається поза цим репозиторієм) | Класична панель, закріплена як еталон поведінки лише для читання |
| [`docs/`](docs) | Документація верхнього рівня англійською та російською, зокрема довідник HTTP API з прикладами `curl` і `jq`, [docs/API.md](docs/API.md), і командний рядок, [docs/CLI.md](docs/CLI.md) |

Кожен шлях, порт, назва юніта та службовий обліковий запис зберігаються в
**одному** файлі — [`dashboard/gospot.conf`](dashboard/gospot.conf), який
встановлюється як `/etc/gospot/gospot.conf`. Код, помічники, пакування й
тести читають його; жоден шлях не зашито в код.

## Як це перевірено

- Модульні тести: Go (`go test ./...` у `panel/`), Python-помічники
  (`panel/helper/test_*.py`, `radio/test_*.py`) та інтерфейс (`npm test`).
- 20 сценаріїв у Chromium на ізольованому стенді зі справжнім Go-бекендом,
  справжніми помічниками й тестовими юнітами systemd —
  `dashboard/qa/real-write/run.sh`
  (`--configure`, `--expert`, `--services`, `--backup`, `--css`, `--factory`,
  `--wifi`, `--calibration`, `--jitter`, `--dstar`, `--tgif`, `--hoseline`, `--bm`, `--monitor`, `--modes`, `--profiles`, `--logs`, `--cli`, `--setup`)
  і `qa/kiosk_screens.py`. Кожен сценарій відкриває сторінку, записує,
  перечитує, побайтово порівнює файли на диску й перевіряє відкат.
- 87 офлайн-перевірок готового образу (`image/verify-artifact.sh`): пакети й
  файли, увімкнені та вимкнені юніти, відсутність PHP/nginx/php-fpm і секретів
  окремої плати, звіряння упакованого файлу налаштувань із копією в
  репозиторії, `visudo -c`, розкладка Pi-Star, розв’язання бібліотек,
  налаштування UART.
- 24 перевірки робочої системи (`image/boot-test.sh`): вхід в образ через
  `chroot` і qemu-user, перше завантаження, три служби й усі порти, що
  слухають; див. [docs/IMAGE-TESTING.md](docs/IMAGE-TESTING.md).

## Підтримка та участь

- **Запитання та ідеї:** [Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions);
  посібники — у [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki).
  Докладніше — у [SUPPORT.md](.github/SUPPORT.md).
- **Помилки та побажання:** [Issues](https://github.com/shaposhnikoff/gospot-radio/issues/new/choose),
  з формами, які запитують плату, ОС, `gospot version` і
  `gospot doctor`.
- **Проблеми безпеки:** приватно, як описано в [SECURITY.md](.github/SECURITY.md).
- **Код і документація:** див. [CONTRIBUTING.md](.github/CONTRIBUTING.md);
  усі учасники дотримуються [Кодексу поведінки](.github/CODE_OF_CONDUCT.md).
- **Релізи** (обидва пакети `.deb`, образ, контрольні суми):
  <https://github.com/shaposhnikoff/gospot-radio/releases>.
  Кожна версія має тег `v<major>.<minor>.<patch>`, а її зміни — в описі
  релізу; найновіша — <https://github.com/shaposhnikoff/gospot-radio/releases/latest>,
  а передрелізи `deb-<run>-<commit>` — це збірки CI для кожного push.
  CI збирає образ ОС кожної версії з її пакетів і додає його до релізу
  (`gospot-trixie-armhf-<version>.img.xz` разом із `.sha256`, починаючи з
  0.12.3). Що змінилося: [CHANGELOG.md](CHANGELOG.md).

## Ліцензія та авторство

Радіопрограми, які постачає GoSpot, — це робота **Джонатана Нейлора G4KLX**:
MMDVMHost, DMRGateway, шлюзи YSF/P25/NXDN/M17/DAPNET/APRS, ircDDBGateway,
DStarRepeater, MMDVMCal і MobileGPS, — а також міжрежимні мости
**Енді Урібе CA6JAU** (MMDVM_CM). Усі вони зібрані з апстримного вихідного
коду й лишаються під власними ліцензіями.

**Pi-Star** від **Енді Тейлора MW0MWZ** — це еталон, чиї розкладку системи,
формат конфігурації та поведінку панелі відтворює GoSpot. GoSpot — незалежний
проєкт; це не Pi-Star, і Pi-Star його не схвалював.

Власний код GoSpot — вільне програмне забезпечення: ви можете поширювати
та/або змінювати його на умовах GNU General Public License в редакції, яку
опублікувала Free Software Foundation, версії 2 ліцензії або (на ваш вибір)
будь-якої пізнішої версії (SPDX: `GPL-2.0-or-later`). Він поширюється з
надією, що буде корисним, але БЕЗ БУДЬ-ЯКИХ ГАРАНТІЙ; повний текст — у
[LICENSE](LICENSE).

## Що заплановано

У беклозі, ще не випущено (див. [docs/BACKLOG.md](docs/BACKLOG.md) та
[issues](https://github.com/shaposhnikoff/gospot-radio/issues)):

- MMDVM-01 — конфігурація MMDVMHost порівняно з поточним поколінням апстриму
  (MQTT) і план міграції
  ([#23](https://github.com/shaposhnikoff/gospot-radio/issues/23));
- NET-01 — IPv6 на платах типово вимкнено
  ([#20](https://github.com/shaposhnikoff/gospot-radio/issues/20));
- SEC-01 — INI-файли радіочастини з мережевими паролями, доступні для
  читання не всім обліковим записам ([#21](https://github.com/shaposhnikoff/gospot-radio/issues/21));
- BAK-01 — повна резервна копія: Wi-Fi з NetworkManager, `gospot.conf`,
  профілі ([#22](https://github.com/shaposhnikoff/gospot-radio/issues/22));
- HOST-01 — власний засіб оновлення файлів хостів, лише з першоджерел
  ([#1](https://github.com/shaposhnikoff/gospot-radio/issues/1));
- VOICE-01 — передавання голосу з вебінтерфейсу до BrandMeister, досліджено
  й відкладено ([#10](https://github.com/shaposhnikoff/gospot-radio/issues/10));
- пакети та образ arm64.

Обговорення: [GitHub Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions);
посібники: [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki).

## Родина GoSpot

| Репозиторій | Що це |
| --- | --- |
| **gospot-radio** (цей) | Панель, радіопакети, образ ОС і документація |
| [gospot-repo](https://github.com/shaposhnikoff/gospot-repo) | Підписаний apt-репозиторій для `gospot` і `gospot-radio`, за адресою <https://shaposhnikoff.github.io/gospot-repo/> |
| [gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles) | Файли хостів і бази ідентифікаторів із першоджерел, за адресою <https://shaposhnikoff.github.io/gospot-hostfiles/>, і клієнт `HostFilesUpdate.sh`, який постачає `gospot-radio` |

Посібники: [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki) ·
запитання та ідеї: [Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions).
