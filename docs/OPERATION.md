# GoSpot — Operator Guide

GoSpot is a Pi-Star–compatible hotspot dashboard with no PHP anywhere: a Go
backend (`panel/`), a Svelte user interface (`dashboard/src`), a small
set of root helpers (`panel/helper/gospot-*`) and a radio platform package
(`radio/`).

Everything in this guide was written from the code that ships. Every path,
port, unit name and limit comes from the settings file — the repository copy
`dashboard/gospot.conf`, installed on the board as
`/etc/gospot/gospot.conf`.

---

## 1. Where everything lives

| What | Address | Service |
|---|---|---|
| Operator dashboard | `http://<host>:8789/` | `gospot-stage.service` |
| Wall screen (kiosk) | `http://<host>:8789/kiosk` | `gospot-stage.service` |
| Admin dashboard | `https://<host>:8788/manage/` | `gospot-wizard.service` |
| Status/data API (loopback) | `http://127.0.0.1:8787/` | `gospot-panel.service` |
| Command line | `gospot` on the board ([section 16](#16-the-command-line-gospot)) | — |
| Settings and secrets on the board | [FILES.md](FILES.md) | — |

One binary, `/usr/lib/gospot/panel`, runs in all three roles; the role is a
command-line flag set in each unit:

```
gospot-stage    /usr/lib/gospot/panel -operator-listen :8789
gospot-panel    /usr/lib/gospot/panel            (127.0.0.1:8787, from gospot.conf)
gospot-wizard   /usr/lib/gospot/panel -admin-listen :8788 \
                  -tls-cert /etc/gospot/wizard/tls-cert.pem -tls-key %d/tls-key
```

The ports are `OPERATOR_PORT`, `PANEL_PORT` and `MANAGEMENT_PORT` in
`gospot.conf`. The operator port serves the pages and proxies
`/api/dashboard`, `/api/status` and `/api/last_heard.php` to the panel on
8787; it accepts **GET and HEAD only**, so nothing on the open port can
change the node.
With `METRICS_ENABLE=1` the panel port also serves Prometheus metrics at
`/metrics` ([section 15](#15-metrics-prometheus-and-grafana)); the operator
port never does.

The status panel has no login, so it listens on the **loopback only**:
`PANEL_LISTEN_ADDRESS=127.0.0.1` in `gospot.conf`. The operator page and the
admin dashboard read it there; other machines use the operator page. To open
it to the network (for example for a Prometheus that scrapes `/metrics` on
8787), set `PANEL_LISTEN_ADDRESS=0.0.0.0` (every interface, `::` for IPv6
too) or one of the board's own addresses, and restart `gospot-panel`; a
board address must stay assigned, or the panel cannot start. Releases before
this setting listened on every interface; an upgrade adds the key with
`127.0.0.1`, so an upgraded board is loopback-only until the administrator
sets otherwise. For metrics alone, `METRICS_LISTEN=0.0.0.0:9101` opens only
`/metrics` and keeps the panel on the loopback (section 15.1).

The three services run as their own accounts (`gospot-stage`,
`gospot-panel`, `gospot-wizard`) and read the radio INIs and the controller
markers through the `gospot-radioconf` group (`SupplementaryGroups=` in
their units, `RADIO_CONFIG_GROUP`): those files are root:`gospot-radioconf`
`640`, closed to every other local account because they hold the network
passwords (SEC-01, [FILES.md](FILES.md#radio)). The radio units carry the
same group.

### Logging in to the admin dashboard

The admin dashboard is HTTPS with HTTP Basic authentication.

* Login name: **`gospot`**.
* Password: the contents of `/etc/gospot/wizard/admin-password`
  (`root:root`, mode `0600`). On the first install the package writes a
  random value there (`openssl rand -hex 32`).
* Certificate: `/etc/gospot/wizard/tls-cert.pem` (public, mode `0644`) and
  `tls-key.pem` (mode `0600`) — a self-signed RSA-3072 certificate valid for
  825 days, `CN=<short hostname>`, with `DNS:<host>`, `DNS:<host>.local` and
  every address `hostname -I` reported at install time in the SAN.

Because the certificate is self-signed, compare its fingerprint over SSH
before you type the password the first time:

```sh
ssh <host> 'cat /etc/gospot/wizard/tls-cert.pem' > host.crt
openssl x509 -in host.crt -noout -fingerprint -sha256 -dates -ext subjectAltName
```

### Classic Pi-Star addresses still work

Old bookmarks are redirected rather than broken. On the operator port,
`/index.php`, `/mmdvmhost/lh.php`, `/mmdvmhost/localtx.php` and
`/mmdvmhost/repeaterinfo.php` go to `/`, and `/kiosk/` goes to `/kiosk`.
These go to the admin dashboard over HTTPS on port 8788:

| Classic path | Lands on |
|---|---|
| `/admin/`, `/admin/index.php` | `/manage/` |
| `/admin/configure.php` | `/manage/#configuration` |
| `/admin/expert/` | `/manage/#expert` |
| `/admin/live_modem_log.php` | `/manage/#logs` |
| `/admin/config_backup.php` | `/manage/#backup` |
| `/admin/sysinfo.php` | `/manage/#system` |
| `/admin/download_modem_log.php` | `/manage/api/livelog/download` (today's controller log, MMDVMHost or DStarRepeater, as Live Logs → Download) |

---

## 2. The operator dashboard

![The operator dashboard on a live board (DMR and YSF enabled)](screenshots/dashboard.png)

![The same page on a phone, 390 px wide](screenshots/dashboard-mobile.png)

Open `http://<host>:8789/`. The page is the classic Pi-Star layout: a header,
a narrow menu column on the left, a wide content column, and a footer. It is
fixed at 820 px; below 829 px the left column is hidden and wide tables
scroll inside their own block.

### 2.1 Header and footer

* Top left, small: `Hostname: <name>` — read from `/etc/hostname`.
* Top right, small: `GoSpot: <version>` — the dashboard build version.
  Below it, only when the GoSpot apt repository has a newer package, a
  yellow `Update available: <version>` link (see
  [section 11.1](#111-the-update-notice)).
* Title: `GoSpot Digital Voice Dashboard for <callsign>`. The callsign is
  ircDDBGateway's `gatewayCallsign` if it is set, otherwise MMDVMHost
  `[General] Callsign`.
* Below the title, if you filled them in under **Expert → CSS Tool**, a
  second heading (`BannerH1`) and a line of banner text (`BannerExtText`).
* Right-hand link row: `Dashboard | Admin | Configuration | Kiosk`.
* Footer: `GoSpot — Pi-Star compatible.`, the ircDDBGateway/MMDVMDash
  attributions, and links to the GoSpot issues and releases.

The browser tab reads `GoSpot - Digital Voice Dashboard - <callsign>`.

### 2.2 Three states before the normal page

* **`Loading…`** — no snapshot has arrived yet.
* **`Dashboard data unavailable, retrying…`** — the first poll failed. The
  page keeps retrying once a second.
* **`No Mode Defined...`** — neither controller marker
  (`/etc/dstar-radio.mmdvmhost`, `/etc/dstar-radio.dstarrepeater`) exists.
  The page says `I don't know what mode I am in, you probably just need to
  configure me.` and sends you to the configuration page after 10 seconds.
  A fresh install does not get here: the `gospot-radio` package creates the
  MMDVMHost marker when neither exists (see 4.1).

With the D-StarRepeater marker the page switches to the D-Star-only layout:
no mode/network menu, no Hoseline player, and the D-Star panels instead.

### 2.3 Modes Enabled

Two cells per row, always in this order:

`D-Star`, `DMR`, `M17`, `NXDN`, `P25`, `YSF`, `DMR XMode`, `YSF XMode`,
`FM`, `POCSAG`.

### 2.4 Network Status

`D-Star Net`, `DMR Net`, `M17 Net`, `NXDN Net`, `P25 Net`, `YSF Net`,
`DMR2NXDN`, `DMR2YSF`, `YSF2DMR`, `YSF2NXDN`, `YSF2P25`, `POCSAG Net`.

Both tables use the same four colours, and the colour is the whole message:

| Colour | Meaning |
|---|---|
| Green | The mode is enabled in `/etc/mmdvmhost` **and** the daemon that owns it is running. |
| Red | The mode is enabled but its daemon is **not** running. This is the cell to look at first when something is silent. |
| Yellow | `DMR Net` only: the daemon runs, but the last login attempt to the DMR master failed. |
| Grey | The mode is switched off (or, for the cross-mode entries, the bridge daemon is simply not running). |

The daemon checked per network is `ircddbgatewayd` for D-Star, `YSFGateway`,
`P25Gateway`, `NXDNGateway`, `M17Gateway`, `DAPNETGateway` for their own
modes, and `MMDVMHost` — or `DMRGateway`, when DMR goes through the gateway —
for DMR. Everything else is owned by `MMDVMHost`. `POCSAG Net` counts as
enabled only while the POCSAG mode is on too: MMDVMHost opens its POCSAG
network only then, so `[POCSAG Network] Enable=1` with the mode off is grey.

#### The network status monitor

The HTTPS management service (`gospot-wizard`) checks these cells for you
every `MONITOR_INTERVAL` seconds (10 by default), with exactly the rules
above. A red or yellow cell that stays so for `MONITOR_FAIL_AFTER` checks in a
row (3, so 30 seconds) is reported down:

* the dashboard, the admin page and `/kiosk` show a red line such as
  `YSF Net down since 12:03, restarted 1×` above Network Status (on `/kiosk`
  in the header);
* with `MONITOR_ACTION=restart` (the default) the mode's daemon from the list
  above is restarted — at most `MONITOR_RESTART_LIMIT` times (3) per
  `MONITOR_RESTART_WINDOW` (one hour); after that the line ends with
  `operator needed` and nothing more is restarted until the window passes.
  With `MONITOR_ACTION=notify` it only reports;
* every change is written to the management service's journal:
  `journalctl -u gospot-wizard | grep monitor:`.

A red cell whose daemon its systemd unit declines to start (the start
condition: a placeholder configuration such as an unset DAPNETGateway, its
mode off) is not an outage: a restart would be declined again. The cell stays
red, the monitor restarts nothing and writes the condition's reason once,
for example `POCSAG Net: DAPNETGateway not started by its unit: the
configuration is a placeholder; not restarted`. Fix the configuration or
switch the network off.

It also watches MMDVMHost itself (issue #30): while an MMDVMHost mode is on
and `mmdvmhost.service` is enabled, an MMDVMHost that does not run is down as
well, shown as `MMDVMHost not running since 12:03, restarted 1×: <its last
error line>` — the last line its unit wrote to the journal (an assertion, the
start condition's reason) or the last `E:`/`F:` line of today's MMDVM log,
whichever is newer. A calibration (MMDVMCal holds the modem) and a unit that
is not enabled are not outages.

Nothing is counted for `MONITOR_START_GRACE` seconds (60) after the service
starts, after a radio configuration file changes (Configuration, Expert,
restore) and after a restart, so applying settings never triggers it.
`MONITOR_MODES` limits it to some modes (`DMR,YSF`); `MONITOR_ENABLE=0` turns
it off. The settings are in `/etc/gospot/gospot.conf`; restart
`gospot-wizard` after changing them. The current state, per mode, is at
`/manage/api/monitor` ([API reference](API.md#get-manageapimonitor)).

`gospot-watchdog` still runs: it checks every five minutes that the radio
processes exist. The monitor is faster, follows the Network Status colours
(including a failed DMR master login) and keeps a restart budget.

### 2.5 Radio Info

| Row | What it shows |
|---|---|
| `Trx` | The transmit/receive state, colour-coded (below). |
| `Tx` | `[Info] TXFrequency`, falling back to `[Modem] TXFrequency`, as `NNN.NNNNNN MHz`. |
| `Rx` | The same for the receive frequency. |
| `FW` | The modem firmware banner, taken from the `MMDVM protocol version: …, description: …` line in the log. Hidden until that line has been seen. |
| `TCXO` | The TCXO value from the same banner. Hidden when unknown. |

`Trx` states:

| Cell | Colour | Meaning |
|---|---|---|
| `TX <mode>` | red | A **network** call is being transmitted on RF right now, e.g. `TX DMR Slot 2`. |
| `RX <mode>` | green-grey | An **RF** call is being received right now. |
| `POCSAG` | green-grey | A pager message within the last 5 seconds. |
| `Listening <mode>` | per-mode tint (D-Star pale blue, DMR orange, YSF yellow, P25/M17/FM pink, NXDN violet) | Mode hang time after the last call: the modem is still held on that mode. |
| `Listening` | green | MMDVMHost is running and idle. |
| `OFFLINE` | grey | MMDVMHost is not running. |

Hang time comes from `General/ModeHang`, then the per-mode `ModeHang`, then
`General/RFModeHang` and `General/NetModeHang`, defaulting to 10 seconds.

### 2.6 The per-mode side tables

Shown only for the modes you have enabled:

* **D-Star Repeater** — `RPT1`, `RPT2`; **D-Star Network** — `APRS`, `IRC`.
* **DMR Repeater** — `DMR ID`, `DMR CC`, and `TS1`/`TS2` as green `enabled`
  or grey `disabled`; **DMR Master** — one row per configured master, taken
  from the DMRGateway sections `XLX Network 1`, `XLX Network` and
  `DMR Network 1…6`, or a grey `No DMR Network`.
* **YSF Network** — the current link.
* **P25 Radio / P25 Network** (`NAC`), **NXDN Radio / NXDN Network** (`RAN`),
  **M17 Radio / M17 Network** (`CAN`).
* **POCSAG** — `Tx`; **POCSAG Master**.

The link row has three possible readings: `Service Not Started` (the gateway
process is not running at all), `Not Linked` (it runs but no link is known),
or the link itself. The link is read from the gateway's own log file
(`/var/log/gospot/<Gateway>-<YYYY-MM-DD>.log`, UTC date, last 64 KiB,
newest matching line wins), so it reflects what the gateway actually did,
not what is configured as the startup host.

### 2.7 Gateway Activity — the last-heard list

Heading: **`Gateway Activity`**. This is the Pi-Star "Last Heard" table under
its original heading. It shows up to **20** rows, network and RF together,
newest first; duplicates of the same callsign in the same mode from the same
source are collapsed to the most recent one.

| Column | What the cell means |
|---|---|
| `Time (<zone>)` | Local wall clock of the call, `HH:MM:SS Mon Nth`. |
| `Mode` | The transmitted mode. `DMR Slot 2` is shown as `DMR TS2`. |
| `Callsign` | The caller. A callsign links to RadioID (or QRZ — see Expert → CSS Tool), with a `(GPS)` link to aprs.fi next to it; a bare DMR ID above 9999 links to the RadioID database; a D-Star suffix is appended as `/B`. |
| `Target` | The talkgroup, reflector or `CQCQCQ`. Spaces are non-breaking so `TG 91` cannot wrap. |
| `Src` | `RF` on a green background, or `Net` with no colour. |
| `Dur(s)` | Duration in seconds to one decimal. `TOut` means the call timed out; empty means the duration is not known. |
| `Loss` | Packet loss. On an RF row with no measurement it reads `0%`; on a network row it stays empty. Green at exactly 1 %, amber above 1 % up to 3 %, red above 3 %, no colour below 1 %. |
| `BER` | Bit error rate. Green up to 1.9 %, amber 2.0–4.9 %, red from 5 %. `??%` for a timed-out call, empty when not measured, no colour at 0 %. |

Two rows look different on purpose:

* A **call in progress** replaces the three metric cells with one red cell
  reading `TX <n>+ sec` (`TX ∞ sec` past 999 seconds), counting up live.
* A **data transfer** (`DMR Data`, `POCSAG Data`) replaces them with one
  green cell carrying that label.

**Where the rows come from.** The rows, and the `Trx` state above, are read
from the radio logs ([TROUBLESHOOTING §7](TROUBLESHOOTING.md#7-the-dashboard-shows-no-last-heard)).
The parser follows the call lines of the MMDVMHost that GoSpot ships, for
every mode: a YSF RF call starts with `YSF, received RF header from <call> to
DG-ID <n>`, and the D-Star and YSF late entries, the P25 voice transmissions
and their end, the NXDN headers and late entries and the M17 voice + data
calls are all recognised. Up to 0.12.2 YSF RF calls (and those other forms)
never reached the list, and `Trx` kept showing the previous mode (issue #25).

### 2.8 Local RF Activity

Same table, RF only, POCSAG excluded, up to 20 rows. `Loss` is replaced by:

| Column | What the cell means |
|---|---|
| `RSSI` | An S-meter built from the average dBm: `rel = dBm + 93`, `S = round(rel/6 + 9)` clamped to 0…9. Rendered `S9+10dB (-83)` when `rel > 0`, otherwise `S4 (-120)`. |

### 2.9 The BrandMeister Hoseline player

![The Hoseline player: favourites first, then every BrandMeister talkgroup, with a search field](screenshots/hoseline.png)

Directly below Local RF Activity, heading **`BrandMeister Hoseline`**. It is a
**listen-only** relay: the board subscribes to one BrandMeister talkgroup and
streams the audio to your browser. There is no transmit path of any kind.

| Control | What it does |
|---|---|
| `Find TG or name` | Shown when the host files have the BrandMeister list. Narrows the list to talkgroups whose number or name contains every word typed (`ukraine kyiv`, `2340`) and selects the first match. |
| `Talkgroup` | Drop-down of the talkgroups: **Favourites** first, then **All BrandMeister talkgroups** with their names (`TG 25501 Ukraine Kyiv`). Without the BrandMeister list only the favourites are shown, as `TG <n>`. TG 91 is pre-selected when it is a favourite, otherwise the first entry. Changing it while listening restarts the stream on the new talkgroup. |
| `Play` | Opens the relay. Must be a real click — the browser only lets audio start from a user gesture. |
| `Stop` | Closes the relay and the audio context. |
| `Status` | `Loading…`, `Talkgroups unavailable`, `Connecting to TG <n>…`, `Listening to TG <n>` (plus `: <caller>` while someone is talking, as a RadioID/QRZ link), an error, or `Stopped`. |

**Where the talkgroup list comes from.** The **favourites** are two sources
merged, sorted and de-duplicated, keeping only 91…99999999:

1. `HOSELINE_TALKGROUPS` in `gospot.conf` (shipped as `91,2504,2550,9990`).
2. The hotspot's own BrandMeister profile — its static and dynamic
   subscriptions on the timeslots it has enabled. This needs DMR enabled, a
   master whose name starts with `BM`, and a peer ID; the profile is public,
   so **no API key is read or sent**. The result is cached for 5 minutes
   (1 minute after a failure).

After them comes **every BrandMeister talkgroup** of `TGList_BM.txt` in
`/usr/local/etc`, with its name. That file comes with the host files
(`HostFilesUpdate.sh`), so the list follows BrandMeister without any setting.
The board accepts a favourite or any talkgroup of that list, nothing else.

**How many listeners.** `HOSELINE_MAX_LISTENERS` (default `3`) is counted
**per dashboard service**: the operator page on 8789 and the admin page on
8788 each have their own allowance, and each listener is one upstream
connection. When they are all taken the status cell reads
`Too many listeners: all 3 Hoseline slots are in use. Try again later.`
Note that this is per service — a fourth listener can still get in from the
other page.

**The audio path.** Your browser opens a WebSocket to the board
(`/api/hoseline?tg=<n>`); the board checks the `Origin` header and refuses
anything not opened from this dashboard (`Open the player from this
dashboard`). The board then fetches `HOSELINE_PAGE_URL`
(`https://hose.brandmeister.network/`), reads the public spotter token out of
the page, and opens `HOSELINE_SPOTTER_URL`
(`wss://hose.brandmeister.network/spotter/`) with that page's `Origin`. Audio
arrives as **G.711 µ-law at 8 kHz** and is passed through untouched; the
browser decodes it with a lookup table and plays it through an AudioWorklet
with a 0.2-second jitter buffer (on the plain-HTTP operator page, where
AudioWorklet is unavailable, chained buffer sources instead). There is no
AMBE step and no vocoder dongle involved — BrandMeister's spotter already
serves transcoded audio.

Other messages you may see in the status cell: `Hoseline disconnected`,
`Hoseline refused the connection`, `Hoseline page unavailable`,
`Hoseline token reference not found`, `Hoseline token value not found`,
`Hoseline relay unavailable`.

### 2.10 D-Star panels

With the D-StarRepeater controller — or with MMDVMHost and the D-Star network
enabled — the content column also carries, read from
`/var/log/gospot/Links.log`, `STARnet.log` and `Headers.log`:

* **D-Star Link Information** — one row per radio module: `Radio`,
  `Default`, `Auto`, `Timer`, `Link`, `Linked to`, `Mode`, `Direction`,
  `Last Change (<zone>)`. An unlinked module shows `Down`, `None`, `--`,
  `----`, `----`.
* **Active CCS Connections** — only when a `CCS link` line has appeared in
  `Links.log`.
* **Active Starnet Groups** and **Active Starnet Group Members** — only when
  at least one StarNet callsign is configured.
* **Gateway Activity** (up to 20 lines) and **Local RF Activity** (up to 500
  lines, repeater headers only) from `Headers.log`, under the D-StarRepeater
  controller.

With MMDVMHost the reflector-link list is admin-only; CCS and StarNet are
public.

### 2.11 How often it refreshes

The page polls `/api/dashboard` once a second, sequentially, with
`Cache-Control: no-store`. The server rebuilds its snapshot at most every
500 ms however many browsers are watching, so extra viewers cost almost
nothing. Last-heard rows come from a single log follower, not from a scan
per request.

When polling fails the page keeps the last good data on screen and retries;
there is **no visible warning**. If the numbers look frozen, check the clock
in a second tab or open `/kiosk`, which does say `Connection lost`.

---

## 3. The admin dashboard

![The admin dashboard: hardware, service status, BrandMeister connections and manager](screenshots/admin.png)

`https://<host>:8788/manage/` is the same classic page with the admin
controls added. Its link row is:

`Dashboard | Admin | Live Logs | Power | Update | Configuration | Kiosk`

Every admin page also carries a `Kiosk` link at the end of its menu.

### 3.1 Gateway Hardware Information

The admin-only block at the top of the page, refreshed every 15 seconds.
While the controller marker names no modem (a fresh board), a yellow line
above it says `⚠ No modem selected. Choose the Radio/Modem Type in
Configuration (General Configuration) first: ...`, with a link to
Configuration (issue #31).

| Cell | What it shows |
|---|---|
| `Hostname` | The host name, truncated with `..` past 16 characters. The tooltip lists every non-loopback IP address. |
| `Kernel` | The kernel release. |
| `Platform` | The detected board. The tooltip shows `Uptime: up N weeks, N days, N hours, N minutes`. |
| `CPU Load` | 1 / 5 / 15-minute load average, two decimals each. |
| `CPU Temp` | `<C>°C / <F>°F`. Green below 50 °C, amber from 50 °C, red from 69 °C. |

Below it, a **Service Status** row with one cell per service — green when
running, dull red when not: `MMDVMHost`, `DStarRepeater`, `ircDDBGateway`,
`TimeServer`, `GoSpot-Watchdog`, `GoSpot-Remote`. These are detected by
looking for the running process, so a cell is green only if the program is
genuinely alive.

### 3.2 The admin pages

| Page | Address |
|---|---|
| Admin dashboard | `/manage/` |
| Configuration | `/manage/#configuration` |
| Expert | `/manage/#expert` |
| Live Logs | `/manage/#logs` |
| Power | `/manage/#power` |
| Update | `/manage/#update` |
| Backup/Restore | `/manage/#backup` |
| Calibration | `/manage/#calibration` |
| BrandMeister | `/manage/#brandmeister` |
| Profiles | `/manage/#profiles` |
| Wi-Fi | `/manage/#wifi` (and `/manage/#wifi-conf`) |
| System info | `/manage/#system` |

The admin dashboard's own menu is short (`Live Logs`, `Power`, `Update`,
`Configuration`, `BrandMeister`, `Profiles`). Expert, Backup/Restore, Calibration and
Factory Reset are reached from the **Configuration** page's menu, which carries
`Dashboard | Admin | Expert | Calibrate | Power | Update | Backup/Restore |
Profiles | Factory Reset | Kiosk`. The Wi-Fi page has no menu entry at all: it is
reached from the `Wireless status and configuration` link in the
Configuration page's *Wireless Configuration* section, or by typing
`/manage/#wifi`.

---

## 4. Configuration

![The Configuration page; secrets are shown masked](screenshots/configuration.png)

`/manage/#configuration`. The whole page is built on the board: the server
sends every visible section as rows, cells and controls, and the browser
draws them in the classic layout. A section that the classic page would
hide is not sent at all — and a section that is not sent is **not applied**
either, so a hidden mode can never be written by accident.

**Switching a mode shows its section at once.** In MMDVMHost Configuration,
turning a mode switch on (DMR, D-Star, M17, YSF, P25, NXDN, the cross modes,
POCSAG) asks the board which sections the page shows with the switches as
they are now — nothing is saved. The new section appears immediately with
the values the board would use; what you have already typed elsewhere stays.
One **Apply Changes** then writes the switch and the new section together.
Turning a mode off hides its section; the mode's own settings stay in the
files, so they are back the next time you turn it on. Leaving the page
without Apply writes nothing.

### 4.1 The sections, in page order

| Section | Shown when |
|---|---|
| **Gateway Hardware Information** | always (read-only, no Apply button) |
| **Control Software** | always |
| **MMDVMHost Configuration** | the marker `/etc/dstar-radio.mmdvmhost` exists |
| **General Configuration** | always |
| **DMR Configuration** | MMDVMHost controller, `/etc/mmdvmhost` present, `[DMR] Enable = 1` |
| **D-Star Configuration** | the D-StarRepeater marker exists, **or** MMDVMHost `[D-Star] Enable` is on |
| **Yaesu System Fusion Configuration** | MMDVMHost controller and either `[System Fusion Network] Enable` or `/etc/dmr2ysf` enabled |
| **P25 Configuration** | MMDVMHost controller and `[P25 Network] Enable = 1` |
| **NXDN Configuration** | MMDVMHost controller and `[NXDN Network] Enable = 1`, or `/etc/dmr2nxdn` enabled |
| **M17 Configuration** | MMDVMHost controller and `[M17 Network] Enable = 1` |
| **POCSAG Configuration** | `[POCSAG] Enable = 1` |
| **Mobile GPS Configuration** | `/etc/mobilegps` exists and the MMDVMHost marker exists |
| **Firewall Configuration** | always |
| **Wireless Configuration** | a `wlan0`, `wlan1` or `wlan0_ap` interface exists |
| **Remote Access Password** | always |

Choosing the controller is what makes the mode sections appear or vanish.

**First-time setup.** When the board has neither marker, the `gospot-radio`
package (install, upgrade, and so every image) creates
`/etc/dstar-radio.mmdvmhost` — `root:root`, mode 0644, `[Modem]` with an empty
`Hardware=` — so a fresh board shows **MMDVMHost Configuration** and
**Radio/Modem Type** at `--`; pick the modem and the modes and apply. An
existing marker is never changed by the package. On a board that still has no
marker, **Control Software** shows MMDVMHost as the default and *Apply
Changes* creates the marker, as the classic page does. Then the modem comes
first: with a marker, an Apply that leaves an MMDVMHost mode on with no
Radio/Modem Type is refused
(`Radio/Modem Type: choose your modem first (General Configuration). MMDVMHost
cannot start with DMR on and no Radio/Modem Type; nothing was changed.`),
because MMDVMHost aborts without the `[Modem] UARTPort` the modem type writes
(issue #30). The first Apply that leaves a mode on with a modem chosen
restarts the radio units and enables `mmdvmhost.service` and
`gospot-watchdog.service` (section 14.1). Until a modem is chosen the page
says so (issue #31): a yellow banner at the top, `⚠ No modem selected. Choose
your Radio/Modem Type in General Configuration first: ...`, whose link
scrolls to the row and puts the focus on it, and the **Radio/Modem Type** row
itself highlighted in yellow with `⚠ Choose your modem first` next to the
list. Both go as soon as you select a modem, before *Apply Changes*, and stay
gone after it; picking `--` again brings them back.
Simplex/duplex does not add or remove a section; it changes the frequency
rows inside **General Configuration** (one `Radio Frequency` box for
simplex, separate RX and TX boxes for duplex).

Each section is a two-column table headed `Setting` / `Value`, and most
headers carry a hover tooltip explaining the field.

### 4.2 Gateway Hardware Information

The same read-only row as on the admin dashboard: `Hostname`, `Kernel`,
`Platform` (uptime in the tooltip), `CPU Load`, `CPU Temp` with the same
green/amber/red thresholds. No inputs, no Apply button.

### 4.3 Control Software

* **Controller Software** — `DStarRepeater` or
  `MMDVMHost (DV-Mega Minimum Firmware 3.07 Required)`. Picking the other
  one pops up `After applying your Configuration Settings, you will need to
  powercycle your Pi.` Apply renames the existing controller marker to the
  chosen name (so your modem selection inside it survives) and removes the
  other.
* **Controller Mode** — `Simplex Node` or
  `Duplex Repeater (or Half-Duplex on Hotspots)`. Writes
  `/etc/mmdvmhost [General] Duplex` and `[DMR Network] Slot1`; `Slot2` is
  always set to 1. Switching to duplex on a node whose RX equals TX sets
  RX one hertz below TX so that both rows can be shown; switching back to
  simplex sets RX = TX. On a duplex-capable modem (a duplex hat, a repeater
  board) this choice decides `Duplex`: `Simplex Node` writes `Duplex=0` and
  `Slot1=0`. The classic page let the modem type override it, so a duplex
  hat in simplex kept `Duplex=1`. On a simplex modem `Duplex` stays 0 and
  `Duplex Repeater` means a half-duplex split (RX ≠ TX).
  The page shows `Duplex Repeater` when RX ≠ TX or when `[General]
  Duplex=1`; the classic page looked at the frequencies only, so a duplex
  hat left with RX = TX and `Duplex=1` (by the bug fixed in 0.12.2) showed
  `Simplex Node`, and choosing it was "No change". Now `Simplex Node` +
  **Apply** is a real change that writes `Duplex=0` and `Slot1=0`. The
  frequency rows still follow the frequencies: one `Radio Frequency` row
  while RX = TX, RX and TX rows otherwise. On a simplex-only modem
  `Duplex=1` does not count (its modem rule writes `Duplex=0` either way).

### 4.4 MMDVMHost Configuration

One row per native mode, in the order `DMR`, `D-Star`, `M17`, `YSF`, `P25`,
`NXDN`. Each row has a mode toggle plus `RF Hangtime:` and `Net Hangtime:`
(0–999 seconds, shown as `20` when the file has no `ModeHang`). The toggle
writes both `[<mode>] Enable` and `[<mode> Network] Enable`, and turning a
native mode on disables the matching cross-mode bridge (DMR on → `ysf2dmr`
off, YSF on → `dmr2ysf` off, P25 on → `ysf2p25` off, NXDN on → `ysf2nxdn`
off). Hang times are also mirrored into the gateways that need them
(`dmrgateway` timeouts, `dgidgateway`, `p25gateway`, `nxdngateway`,
`m17gateway`).

Below the modes, the cross-mode toggles — each shown only when its
configuration file exists: `YSF2DMR:`, `YSF2NXDN:`, `YSF2P25:`,
`DMR2YSF:` and `DMR2NXDN:` (both noted `Uses 7 prefix on DMRGateway`), and
`POCSAG:` (`POCSAG Paging Features`, needs `/etc/dapnetgateway`). Enabling
`DMR2YSF` or `DMR2NXDN` rebuilds `/etc/dmrgateway [DMR Network 3]` as the
cross-over network and switches off the conflicting native mode.

Last comes **MMDVM Display Type**: three drop-downs on one row — the display
(`None`, `OLED Type 3`, `OLED Type 6`, `Nextion`, `HD44780`, `TFT Serial`,
`LCDproc`), the port (`None`, `modem`, and every `/dev/tty*` the board
actually has), and the Nextion layout (`G4KLX`, `ON7LDS L2`, `ON7LDS L3`,
`ON7LDS L3 HS`).

### 4.5 General Configuration

| Field | Rules and where it lands |
|---|---|
| `Hostname:` | Up to 15 lower-case letters, digits and hyphens, not starting or ending with one. Do not add `.local`. Runs `hostnamectl set-hostname`, rewrites `/etc/hosts` and the `ssid=` line of `/etc/hostapd/hostapd.conf`. |
| `Node Callsign:` | Up to 7 letters/digits, upper-cased. Written into ircDDBGateway, TimeServer, StarNetServer, MMDVMHost, every YSF/P25/NXDN/M17/DGId gateway and the cross-mode bridges, and used to build the `<CALL>_GoSpot` description and the APRS-IS passcode. |
| `CCS7/DMR ID:` | Up to 9 digits. Shown only when DMR, P25 or YSF is enabled. Written to MMDVMHost `[General] Id` and `[DMR] Id`, ysfgateway, the DMRGateway XLX network, the bridges and dgidgateway. |
| `NXDN ID:` | 1–65535, only when NXDN is enabled. |
| `Radio Frequency:` (or `RX:`/`TX:`) | MHz with up to six decimals, above 0. Written in hertz to `[Info] RXFrequency`/`TXFrequency` of MMDVMHost and every gateway, and used to pick the D-Star module letter from the band (1240–1300 MHz → `A`, 420–450 → `B`, 218–226 → `A`, 144–148 → `C`). |
| `Latitude:` / `Longitude:` | −90…90 and −180…180. Written to ircDDBGateway and the `[Info]` section of every gateway. |
| `Town:` / `Country:` | Up to 30 characters from `A–Z a–z 0–9 space . , -`. |
| `URL:` | `Auto` fills in `https://www.qrz.com/db/<CALLSIGN>`; `Manual` keeps what you typed. |
| `Radio/Modem Type:` | 56 models; the first entry `--` means "leave unchanged". Writes `[Modem] Hardware` into the controller marker and the matching port, protocol, baud rate and duplex keys (`Port`, `Protocol=uart`, `UARTPort`). While the marker names no modem, an Apply with an MMDVMHost mode on is refused. |
| `Node Type:` | `Private` or `Public` — sets `SelfOnly` in the DMR, D-Star, YSF, P25 and NXDN sections. |
| `DMR Access List:` | Only when DMR is enabled **and** the node is Public. Up to 50 characters of digits and commas; empty removes the list. |
| `APRS Host Enable:` | Only with `/etc/aprsgateway` installed. The tooltip warns: enabling it makes your location public. |
| `APRS Host:` | From `/usr/local/etc/APRSHosts.txt`. |
| `System Time Zone:` | From `timedatectl list-timezones`; applied with `timedatectl set-timezone`. |

There is no "Dashboard Language" row: GoSpot has no PHP language files, so the
field was deliberately dropped.

### 4.6 DMR Configuration

The master list comes from `/usr/local/etc/DMR_Hosts.txt`.

* **DMR Master** — every non-XLX host. Choosing `DMRGateway` (the local
  `127.0.0.1:62031` entry) switches the node into gateway mode and reveals
  the per-network rows below; anything else is a direct connection.
* With **DMRGateway** selected: `BrandMeister Master`,
  `BM Hotspot Security` (password), `BrandMeister Network ESSID`,
  `BrandMeister Network Enable`, a row of links to your BrandMeister
  device page, `DMR+ Master`, `DMR+ Network` options,
  `DMR+ Network ESSID`, `DMR+ Network Enable`, `XLX Master`,
  `XLX Startup TG`, `XLX Startup Module` and `XLX Master Enable`.
* With a **BM** master: `Hotspot Security` plus the BrandMeister link row.
* The BrandMeister link row ends with `BrandMeister Page`, which opens the
  board's own BrandMeister page (§6.2) in the same tab.
  Leave the password empty to use the host's default.
* With **FreeDMR**: `DMR Options` plus a `FreeDMR Help` row with links to
  the options guide and calculator. With DMR+/HB/FD/FreeSTAR: `DMR Options`.
* With **TGIF**: `Hotspot Security`, written to the controller marker's
  `[TGIF] Password`.
* Not in gateway mode: `DMR ESSID`.
* Always: `DMR Colour Code` (0–15), `DMR EmbeddedLCOnly`, `DMR DumpTAData`.

Hotspot Security is the password your DMR master expects — it is not the
dashboard password and not the BrandMeister API key.

The rows follow the master **chosen in the list**, not only the one already
saved (issue #32): picking a BrandMeister or TGIF master (or `DMRGateway`, or
another BrandMeister Master in gateway mode) asks the board for the section
as that choice would show it, before anything is written, so the
`Hotspot Security` field is there at once. Type the password and press
`Apply Changes` once: the master and the password are written together, and
the host file's default password (`passw0rd` for BrandMeister) is not
written over what you typed. Choosing the old master again removes the row
and writes nothing. For a BrandMeister master (in gateway mode: while
`BrandMeister Network Enable` is on) the field is highlighted in yellow with
"⚠ Set your BrandMeister Hotspot Security password" while it is empty or
still the host file's default, because BrandMeister refuses a hotspot
without its own password. The password is never shown: the field is a
password input, and the Apply summary lists its keys with the value `••••`.

![Hotspot Security highlighted right after choosing a BrandMeister master](screenshots/configuration-hotspot-security.png)

### 4.7 D-Star Configuration

* `RPT1 Callsign:` — your callsign plus a module letter you choose.
* `RPT2 Callsign:` — shown for reference, taken from `/etc/dstarrepeater`.
* `Remote Password:` — ircDDBGateway's remote-control password, up to 30
  characters. This is the password the D-Star Link Manager needs; leaving
  the box empty never clears it.
* `Default Reflector:` — the reflector list (`DCS`/`XLX` from
  `DCS_Hosts.txt`, `REF`/`XRF` from `DPlus_Hosts.txt`, `XRF` from
  `DExtra_Hosts.txt`), a `Text Entry` box for anything not listed, a module
  letter, and `Startup` / `Manual` for automatic connection at boot.
* `ircDDBGateway Language:` — 13 announcement languages, applied to both
  ircDDBGateway and TimeServer.
* `Time Announcements:` — on removes `/etc/timeserver.dissable`, off creates it.
* `Callsign Routing:` — ircDDB call routing on or off.
* `Use DPlus for XRF:` — creates or removes `/etc/hostfiles.nodextra`. The
  row is marked `Note: Update Required if changed`: run **Update** afterwards
  so the host files are rebuilt.

### 4.8 Yaesu System Fusion Configuration

* `YSF Startup Host:` — `None`, `YSF00001 - Parrot`,
  `YSF00002 - Link YSF2DMR`, `YSF00003 - Link YSF2NXDN`,
  `YSF00004 - Link YSF2P25`, then `YSFHosts.txt` and `FCSHosts.txt`.
  The search box in front of the list narrows it: type a number, a name or
  a country (every word must match, in any order) and press Enter to pick
  the first match. Every list on this page with 20 or more named entries
  (the modem list, the host lists) has the same box.
* `UPPERCASE Hostfiles:` — for Yaesu FT-70D radios, which only display
  upper case. Also marked `Note: Update Required if changed`.
* `WiresX Passthrough:`
* With YSF2DMR enabled: `(YSF2DMR)CCS7/DMR ID:`, `DMR Master:`,
  `Hotspot Security:`, `DMR TG:`.
* With YSF2NXDN enabled: `(YSF2NXDN) NXDN ID:`, `NXDN Startup Host:`.
* With YSF2P25 enabled: `(YSF2P25) CCS7/DMR ID:`, `P25 Startup Host:`.

### 4.9 P25, NXDN and M17 Configuration

* **P25** — `P25 Startup Host:` (`None`, `10 - Parrot`, `P25Hosts.txt`,
  `P25HostsLocal.txt`) and `P25 NAC:` (exactly three hex digits).
* **NXDN** — `NXDN Startup Host:` and `NXDN RAN:` (1–64).
* **M17** — `M17 Startup Host:`, which is two drop-downs on one row (the
  reflector from `M17Hosts.txt` and the module letter `A`–`Z`), and
  `M17 CAN:` (0–64).

Note a quirk inherited from the reference page: the `P25 NAC` and `NXDN RAN`
rows are hidden while the stored value is `0` or empty, so a NAC or RAN that
is currently zero has to be set from **Expert → Quick Edit** instead.

### 4.10 POCSAG Configuration

Needs `/etc/dapnetgateway`; a save without it is refused with
`DAPNETGateway is not installed; its settings cannot be saved`.

* `POCSAG Server:` — `dapnet.afu.rwth-aachen.de`,
  `db0dbn.ig-funk-siebengebirge.de`, `dapnet.db0sda.ampr.org (HAMNET)` or
  `node1.dapnet-italia.it`.
* `POCSAG Node Callsign:` — up to 12 characters of `A–Z 0–9 / -`.
* `POCSAG Radio Frequency:` — in MHz. The box is tinted **green** when the
  value is inside a paging-friendly band (144–148, 220–225, 420–450 or
  842–950 MHz but outside 145.8–146 and 435–438) and **red** otherwise. The
  colour is computed when the page is built, so it only updates after a save
  and reload.
* `DAPNET AuthKey:` — up to 50 characters.
* `POCSAG Whitelist:` / `POCSAG Blacklist:` — comma-separated RIC numbers;
  empty removes the list.

### 4.11 Mobile GPS Configuration

`MobileGPS Enable:`, `GPS Port:` (the serial ports the board actually has)
and `GPS Port Speed:` (up to 6 digits). Enabling it also points MMDVMHost,
YSFGateway and NXDNGateway at `127.0.0.1:7834`. `/etc/mobilegps` is edited
line by line — an existing `Key=` line is replaced, never appended — so a
key the file does not have cannot be set from this page.

### 4.12 Firewall Configuration

`Dashboard Access`, `ircDDBGateway Remote` and `SSH Access` are each
`Private` or `Public`, and they switch the matching port-forward line
(80, 10022, 22) in `/usr/local/sbin/gospot-upnp.service` on or off.
`Auto AP` is `On`/`Off` — it creates or removes `/etc/hostap.off` and is
marked `Note: Reboot Required if changed`. `uPNP` is `On`/`Off` and comments
or uncomments the `gospot-upnp.service` line in `/etc/crontab`.

The `Auto AP` row only appears when `/etc/hostapd/hostapd.conf` exists.

### 4.13 Wireless Configuration

A link to the Wi-Fi page, then the Auto AP SSID (your hostname) and
`PSK:` / `Confirm PSK:` with their own **`Set PSK`** button. The PSK must be
8 to 63 printable ASCII characters and both boxes must match. It is written
to `wpa_passphrase=` in `/etc/hostapd/hostapd.conf`. Nothing is restarted —
Auto AP picks the new key up on the next reboot.

### 4.14 Remote Access Password

`Password:` / `Confirm Password:` for the user `gospot`, with their own
**`Set Password`** button. The warning on the row is accurate:

> This changes the password for this admin page AND the "gospot" SSH account

Rules: both boxes must match, at most 128 characters, no `:` and no line
breaks, and the factory default `raspberry` is refused. Apply writes
`/etc/gospot/wizard/admin-password` (mode `0600`), runs `chpasswd` for the
`gospot` Linux account, and schedules a restart of `gospot-wizard.service`
two seconds later so the reply still reaches your browser. Your browser will
ask for the new password on the next request; no radio service is touched.

### 4.15 How Apply works

1. **The button.** Every section except the three above shows
   `Apply Changes` at the bottom of its table. They are all the same button:
   each one posts **the whole main form**, so pressing the DMR section's
   button also applies anything you changed in General, Firewall, POCSAG and
   so on. Only `Set PSK` and `Set Password` are separate — they post their
   own two fields and nothing else. **A button is active only while its form
   differs from what the page showed** (issue #33): any changed switch, list,
   option, text or password field — including one in a section a mode switch
   has just revealed — activates every `Apply Changes`; putting the value
   back disables them again, and so does a successful Apply. A greyed-out
   button means there is nothing to apply. The one exception is a board
   without a controller marker: there the untouched form still creates the
   marker (issue #28), so `Apply Changes` is active from the start.
2. **The request.** `POST /manage/api/configure` as JSON, with the CSRF
   token the page was given, carrying the `revision` from the load and every
   control of that form.
3. **What is actually written.** The server plans the change twice: once from
   what you posted, and once from a copy of the form where every field is
   reset to the value the page displayed. Anything both plans agree on is
   dropped, and so is anything already identical to the file on disk. **A
   form you did not touch therefore writes nothing and restarts nothing.**
   The flip side: a file that your edit *does* touch also receives the
   classic every-save tidy-ups for keys it already has, so one DMR change can
   legitimately rewrite a few neighbouring keys in the same file.
   And a form that writes anything (it restarts every radio service anyway)
   also completes two things in full, missing keys included, whichever
   section you edited: `/etc/ysfgateway` gets the classic YSFGateway
   migration while YSF is in use (`[Remote Commands]`, which the YSF Link
   Manager needs, `[GPSD]`, `[APRS]` `Enable`/`Suffix`, the old `[aprs.fi]`
   and `[Mobile GPS]` removed), and each program GoSpot reads in Live Logs
   gets `[Log] FileLevel=1` if its `[Log]` names a `FilePath` but no level.
   A `FileLevel` that is set, `0` included, is kept; unlike the classic page,
   YSF2DMR, YSF2NXDN and YSF2P25 are no longer forced to `FileLevel=0`.
4. **The files.** Only the radio configuration files named in
   `gospot.conf` are read or written. Keys are edited in place: comments,
   ordering, ownership and modes are kept, and **a file that does not exist
   is never created**. Before anything is written the originals are saved to
   `/var/lib/gospot/configure-pending.json`; if any step fails every file is
   put back, the services are restarted again, and you get
   `operation failed; previous settings restored`.
5. **The services.** If the plan touches any file — or any system setting
   other than the password and the Auto AP PSK — the radio services are
   restarted, gateways first and the controllers last:
   `dmrgateway`, `ysfgateway`, `ysf2dmr`, `ysf2nxdn`, `ysf2p25`,
   `dgidgateway`, `ysfparrot`, `p25gateway`, `p25parrot`, `nxdngateway`,
   `nxdnparrot`, `nxdn2dmr`, `m17gateway`, `dmr2ysf`, `dmr2nxdn`,
   `dapnetgateway`, `aprsgateway`, `mobilegps`, `ircddbgateway`,
   `timeserver`, `gospot-remote`, `gospot-watchdog`, `mmdvmhost`,
   `dstarrepeater`. Units that are not installed are skipped. **The password
   and Auto AP PSK forms restart no radio service at all.** When the Apply
   leaves MMDVMHost able to run (controller MMDVMHost, a Radio/Modem Type, a
   mode on), `mmdvmhost.service` and `gospot-watchdog.service` are then
   enabled if they are disabled; a masked unit is left alone. If enabling
   fails, everything is rolled back as in step 4.
6. **Progress and the result, without a reload.** While the board works,
   the pressed button reads `Applying…`, every other button is disabled and a
   yellow status line under it says `Writing files… Restarting radio
   services… N s` with the seconds so far (`Writing files…` alone for the
   password and PSK forms). Then the page reads the configuration again and
   rebuilds the sections **in place** from what is now on disk — the section
   you applied stays where it was on the screen — and a green summary card
   under that button lists what was written: `Changed` (the files),
   `Settings` (system settings such as the controller marker),
   `Restarted` (the services), `Enabled at boot` when the Apply enabled
   MMDVMHost, and every key as `file [section] key: was → now`, the values
   of password-like keys shown as `••••`. Values you had typed in the other
   forms (Remote Access Password, Auto AP PSK) are kept. Only switching the
   controller software reloads the whole page, since the menus change with
   it; the card and your scroll position are restored after that reload.

   ![Apply in progress: "Applying…" and the status line under the DMR section](screenshots/configuration-apply-progress.png)
   ![The summary card after the Apply](screenshots/configuration-apply-result.png)
7. **Errors.** A value the board rejects comes back as a plain English
   message in a red card under the button, which stays active, and
   **nothing is written** — so does an Apply that
   would start MMDVMHost with a mode on and no Radio/Modem Type. If someone else (or
   another tab) changed the configuration while your page was open you get
   `The configuration changed since this page was loaded; reload it` —
   reload and make the change again.

A failed step answers `operation failed; previous settings restored`, and the
card adds that the previous files were put back and the services restarted
with them. The summary card is what the board reports it wrote; to check the
files themselves, see "Checking that a change landed" in the troubleshooting
guide.

### 4.16 Factory Reset

The last entry in the Configuration page's menu. It asks:

> WARNING: This will set all your settings back to factory defaults. WiFi
> setup will be retained to maintain network access to this Pi.

**What it resets:** every radio configuration file
(`/etc/mmdvmhost`, `/etc/dmrgateway`, `/etc/ysfgateway`, `/etc/p25gateway`,
`/etc/nxdngateway`, `/etc/m17gateway`, `/etc/dapnetgateway`,
`/etc/dgidgateway`, `/etc/aprsgateway`, `/etc/ircddbgateway`,
`/etc/dstarrepeater`, `/etc/timeserver`, `/etc/starnetserver`,
`/etc/ysf2dmr`, `/etc/ysf2nxdn`, `/etc/ysf2p25`, `/etc/dmr2ysf`,
`/etc/dmr2nxdn`, `/etc/gospot-remote`, `/etc/mobilegps`) back to the
defaults in `/usr/share/gospot-radio/gospot-defaults.zip`
(`RADIO_DEFAULTS_ZIP`). They are the upstream default configurations of each
program, from the same revision GoSpot builds that program from, with a short
GoSpot overlay (`radio/defaults/overlay`): host files in `GOSPOT_HOSTS_DIR`,
logs in `GOSPOT_LOG_DIR` at `FileLevel` 1, the callsign `NOCALL`, every mode,
mode network and the CW ID off, the gateways in daemon mode. Quick Setup
opens on the next visit to the admin page (empty Node Callsign). The D-Star
Link Manager appears again once a Remote Password is set in Configuration. It then **removes**
both controller markers and the dashboard theme file
`/etc/gospot-css.ini`, creates the fresh-install controller marker
`/etc/dstar-radio.mmdvmhost` (MMDVMHost, `[Modem]` with an empty `Hardware=`),
and restarts the installed radio services.

**What it keeps:** Wi-Fi in both backends, the Wi-Fi country file, Auto AP
and `/etc/hostapd/hostapd.conf`, the hostname and `/etc/hosts`,
`/etc/dhcpcd.conf`, the time zone, `/etc/crontab` and the UPnP script, the
three API key files, `RSSI.dat`, `/etc/gospot/gospot.conf`, the admin
password, the TLS certificate and key, and the `gospot` Linux password.

It does **not** reboot. The controller is MMDVMHost again with no modem
selected (and no BrandMeister hotspot password): Configuration shows
**MMDVMHost Configuration** with **Radio/Modem Type** at `--`; pick the modem
(or DStarRepeater in **Control Software**) and apply.

### 4.17 Profiles

![The Profiles page](screenshots/profiles.png)

`/manage/#profiles`, in the admin menu and in the Configuration page's menu.
As on an openSPOT, a **profile** is a named set of radio settings you switch
between in one action — for example `BM DMR 438.800`, `YSF 433.450` and
`YSF 145.375` (the same mode on another frequency). The page keeps the
classic GoSpot header and footer; its body is a card layout (phone layout:
[profiles-mobile.png](screenshots/profiles-mobile.png)).

**What a profile holds.** Only the Configuration controls listed in
`PROFILE_CONTROLS` in `gospot.conf`. By default: the mode switches of
*MMDVMHost Configuration* (DMR, D-Star, M17, YSF, P25, NXDN, the YSF2… and
DMR2… cross-modes, POCSAG), the radio frequency (simplex, or RX and TX on a
duplex modem), the DMR master(s), colour code and DMR+ options, the YSF, P25,
NXDN and M17 startup reflectors, the YSF2DMR master and talkgroup, the
YSF2NXDN and YSF2P25 startup IDs, the D-Star default reflector and its
auto-link switch, and the DAPNET server. **Station settings are never part of
a profile**: callsign, DMR/NXDN IDs, location and description, hardware and
modem, calibration, passwords (Hotspot Security, Remote Access, Auto AP),
Wi-Fi, time zone and display stay shared, and the board refuses a
`PROFILE_CONTROLS` entry that names a password or key control.

**ON AIR.** The card at the top shows the active profile: its name, mode
chips, the frequency (`433.900 000 MHz simplex`, or `RX … · TX … MHz
duplex`) and when it was applied, plus a `modified` badge once a radio
configuration file changed after the apply (a manual edit, Configuration
Apply, Expert). **Back to <profile>** offers the profile that was active
before this one and opens the normal switch (below) for it. While the
profile is modified, an **Unsaved changes** banner offers:

- **Update profile** — stores the values the Configuration page shows now in
  the active profile. A dialog lists *setting: in the profile → current*
  first; nothing on the radio changes, and the profile then matches the board
  again (also when the change was outside the profile's settings, such as a
  Beacons edit in Expert). If the configuration changes between the dialog
  and the confirm, the update is refused (`409`).
- **Save as new…** — fills a free name (`<name> copy`) into the save form at
  the bottom and focuses it.
- **Revert** — switches to the active profile again (the same switch dialog),
  which writes its values back over the edits.

**The list.** `Profiles N of 32 used`, mode filters (`All · n`, `DMR · n`,
`D-Star · n`, `YSF · n`, `NXDN · n`, and P25, M17, POCSAG or a cross-mode
when a profile switches it on), **Import** (opens the file chooser of the
import card) and **New from current** (focuses the save form). Each profile
is a card — four in a row on a desktop, two on a tablet, one on a phone —
with its name, description (or *No description*), mode chips (one colour per
mode everywhere, always with the mode's name), the frequency (simplex: one
line and `Simplex`; duplex: RX and TX lines), its quick key, and **Switch**;
the active profile's card is outlined and reads **✓ Active**.

- When RX and TX differ by exactly 1 Hz, the card warns *RX and TX differ by
  1 Hz. Probably a typo: check the frequencies.* — GoSpot's own Controller
  Mode handler sets RX = TX − 1 Hz when it switches a node to duplex, so a
  profile saved right after that carries the split; enter the real RX and TX
  on the Configuration page and use **Update profile**.
- **☆ / ★ Pin**: pinned profiles come first in the list (so they get the low
  quick keys), in the admin dashboard header menu and on the `/kiosk` screen.
  The flag is stored with the profile; it does not change its settings and is
  not part of an export.
- **Quick keys**: the first nine cards (pinned first, then by name, regardless
  of the mode filter) show `Quick key 1`…`9`. Pressing that digit while the
  page has the focus opens the same switch dialog — it never switches
  without the confirm. Keys are ignored while you type in a field, while a
  dialog or menu is open, and with Ctrl, Alt or Meta.
- **…** menu: **Re-apply** (active profile only), **Rename**, **Duplicate**
  (same settings and description under a new name), **Export**, **Delete…**
  (asks first; the radio settings are not changed).

**Switch** first shows the difference, *was → will be*, in a dialog: one
table per setting (`confFREQ 438.800000 → 433.450000`, `MMDVMModeFUSION OFF →
ON`) and one per file key (`mmdvmhost [System Fusion] Enable: 0 → 1`), with
the value of any password-like key shown as `••••`. Nothing is written until
you press **Confirm switch**; **Cancel** or Escape closes the dialog. The
board then posts the form the Configuration page would post after you typed
the profile's values — every control as shown, the profile's values over
them, and the sections its mode switches reveal — so the rules of
[§4.15](#415-how-apply-works) apply unchanged: untouched values write
nothing, a mode switched on reveals and applies its section, the radio
services restart after the files are written, and a failed step restores
every file and answers `operation failed; previous settings restored`. A
profile control the page would not show (RX/TX on a simplex modem, a section
whose mode the profile switches off) is listed as *Not applied*. If the
configuration changed after the difference was shown, the switch is refused —
`The configuration changed since the difference was shown; review it again`.
A profile that already matches writes and restarts nothing; it is only marked
active. After **Confirm switch** the dialog shows the same progress line as
Configuration (`Writing files… Restarting radio services… N s`) and then stays
open with the summary card — files, services restarted and every key changed,
password-like values as `••••` — or, on a failure, the error with the note that
the previous files were put back; **Close** closes it (issue #33).

**Elsewhere.** The dashboard and admin headers and the `/kiosk` header show
`Profile: <name>`, with `(modified)` as above. On the admin dashboard
(`/manage/`) that label opens a menu of the profiles, pinned first, and a
choice opens the same switch dialog. `/kiosk` (operator port, read only)
lists the pinned profiles next to the active one (`★ name · name`) and
cannot switch. The active profile is recorded in `PROFILES_DIR/active.state`
(with the previously active one) and published for the status panel in
`PROFILE_STATE_FILE` (name, time, a stamp of the radio files and the pinned
names, no ids).

**Save current settings as a new profile** (bottom left) takes the values
the Configuration page shows now, for the listed controls the page shows — a
mode that is switched off hides its section, so a YSF-off profile does not
carry a YSF reflector. Give a name (1 to 40 printable characters, unique
regardless of case) and an optional description (up to 200). At most 32
profiles are kept.

**Import profile** (bottom right): drop an exported `.json` on the box or
**Browse…**, optionally type another name, then **Import profile**. Unknown
controls, bad values and duplicate names are refused. **Export** downloads
`GoSpot_Profile_<name>.json` (`gospotProfile`, `name`, `description`,
`values`). Exports hold no password: the DMR master entries are the option
values of the Configuration page, built from the public `DMR_Hosts.txt`.

**Storage.** One JSON file per profile in `PROFILES_DIR`
(`/var/lib/gospot-profiles`, a `StateDirectory` of `gospot-wizard`), named by
a random id, mode `0600`, owner `gospot-wizard`; the pin is a `pinned` field
in it. **Backup/Restore does not include profiles yet** (the restore helper
accepts only flat archive members); export the ones you want to keep.

### 4.18 Quick Setup

![Quick Setup: the station step](screenshots/setup-1-station.png)

`/manage/#setup` — a short wizard for the first start of a board and for new
profiles; **Configuration stays the place for everything else**. It keeps the
classic GoSpot header and footer; each step is one screen with *Back* and
*Next* and a row of step chips on top (phone layout:
[setup-1-station-mobile.png](screenshots/setup-1-station-mobile.png)).

**When it opens.** Entering the admin page (`/manage/`) while the board is
not set up — the Node Callsign is empty or one of `SETUP_FACTORY_CALLSIGNS`
(`M1ABC`, `NOCALL`), or the controller marker has no Radio/Modem Type —
switches to `#setup`. *Skip, I'll use Configuration* opens Configuration and
this browser stops opening the wizard (a `localStorage` flag); the admin and
Configuration pages keep a *This board is not set up yet … Quick Setup* line
until it is. A set-up board opens the admin page as always; `#setup` can be
opened by hand at any time.

**The steps.**

1. **Station** — Node Callsign (checked as you type: letters and digits, up
   to 7, not the factory one), the CCS7/DMR ID with the name RadioID gives
   for it (from `DMRIds.dat`, so you see at once whether the number is
   yours), the time zone, and — folded away — latitude, longitude, town and
   country.
2. **Modem** — the Radio/Modem Type list of Configuration, grouped (Raspberry
   Pi hats, USB modems, others) and searchable; the serial port the type
   sets is shown next to it. **Check modem** asks the board what MMDVMHost
   last reported about the modem (firmware, TCXO — as `gospot doctor`). On a
   new board MMDVMHost is not running yet: the wizard says so and that the
   check works after the Apply; it never starts a radio service.
   ![Modem](screenshots/setup-2-modem.png)
3. **Frequency** — Simplex or Duplex. Choosing Duplex shows the RX and TX
   fields at once (the board's preview, as in Configuration), with a warning
   while RX is 1 Hz from TX (the placeholder the duplex switch leaves) or a
   frequency is outside the amateur bands hotspot modems use.
   ![Frequency, duplex](screenshots/setup-3-frequency-duplex.png)
4. **Modes** — DMR, YSF, D-Star, P25, NXDN, M17, POCSAG (those the board's
   MMDVMHost Configuration shows). Each mode switched on adds a short step
   with only its essential controls, taken from the Configuration page:
   DMR — the DMR master and, for BrandMeister, Hotspot Security (highlighted
   until you set your own password, issue #32), colour code; YSF — the
   startup reflector; D-Star — the default reflector and module; P25, NXDN,
   M17 — the startup talkgroup or reflector; POCSAG — the DAPNET server,
   callsign and AuthKey. Everything else of the mode stays in Configuration.
   ![DMR](screenshots/setup-5-dmr.png)
5. **Security** — a new admin password (the same form as Configuration →
   Remote Access Password: the admin page and the `gospot` SSH account).
   **Required while the board still uses the factory password `raspberry`**;
   otherwise optional (*Skip*). The Wi-Fi country, when the board has Wi-Fi.
6. **Summary** — what Apply will write, asked from the board without writing
   anything (`"plan": true`): every key *was → will be*, passwords masked,
   the system settings by name, whether the radio restarts and which units
   start at boot. **Apply** then runs, in this order: the Configuration
   Apply (revision check, rollback on failure, the progress line and the
   summary card of § 4.15, and the first Apply of a usable radio enables
   `mmdvmhost.service` at boot, issue #30); *Save as profile* with a name
   built from the modes and frequency (`DMR+YSF 433.450`, editable); the
   Wi-Fi country; and **the password last** — the HTTPS service restarts
   with it a few seconds later and the browser asks for the new password.
   A refusal names the field and offers *Go to <step>*.
   ![Summary](screenshots/setup-8-summary.png)

**The same as Configuration.** The wizard edits the Configuration page's own
controls — the same names, options, previews and rules on the board — and
posts the same form through the same `POST /manage/api/configure`; nothing in
the browser decides what is written. The stand checks it: the same values
typed into Configuration on the same fresh board post the identical form and
leave every file byte-for-byte the same. Two Configuration details made this
possible and apply to the page too: a DMR or NXDN ID typed into the row a
switched-on mode reveals is saved by the same Apply, and choosing Duplex shows
the RX and TX rows at once.

**New profile with Quick Setup.** *Profiles → New with Quick Setup*
(`/manage/#setup-profile`) starts from the current settings at the frequency
step: frequency, modes and their steps, then **Save profile** — without
applying (the board stores what that form would set) or, with *Apply it now
too*, after the Apply. ![New profile](screenshots/setup-profile-2-summary.png)

**Secrets.** Passwords live only in the page's memory: they are never shown,
never stored in the browser, masked in every answer and never part of a
profile.

**In a terminal.** `sudo gospot setup` asks the same questions (Enter keeps
the value in brackets, `?` lists the choices, passwords without echo) and
posts the same forms; see [CLI](CLI.md#setup-sudo).

---

## 5. Expert

![The Expert editors menu](screenshots/expert.png)

`/manage/#expert`. The landing page is the classic warning: these editors
let you reach settings the main Configuration page does not expose, and
**the Configuration page can overwrite what you change here**. The menu has
three rows.

### 5.1 Quick Edit

A field-by-field editor of one configuration file: one table per INI
section, every key as a text box, and an `Apply Changes` button after each
table (`Save Changes` for TimeServer). Saving posts all sections at once but
**only the fields you actually edited are written**, and only that file's own
service is restarted.

| Menu entry | File | Restarts |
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

A file that is not installed answers `<name> is not installed`. If the file
changed while the page was open you get
`The file changed since this page was loaded; reload it`.

As in Configuration (issue #33), the `Apply Changes` buttons are active only
while a value differs from the file; the pressed one shows `Applying…` with
`Writing the file… Restarting its service… N s` under it, the tables are read
again in place and a summary card lists the keys changed (`file [section]
key: was → now`, passwords as `••••`) and the service restarted.

There is no Quick Edit for M17 (as in the reference), and the
`starnetserver` editor exists in the API but has no menu entry.

For a flat file without INI sections (DStarRepeater, ircDDBGateway,
TimeServer) the single table is headed with the file name instead of a
section name. Clearing a field in a flat file stores a single space; in
`/etc/mmdvmhost` an emptied field becomes `none`, except `[DMR Network]
Options`, which becomes a space — these are the classic write rules and they
are applied **only** to fields you actually edited.

### 5.2 Full Edit

The whole file in one textarea (80 × 45), with `Apply Changes` below it. Use
this when you need to see every line, including rules Quick Edit does not
model.

| Menu entry | File | Restarts |
|---|---|---|
| `DMR GW` | `/etc/dmrgateway` | `mmdvmhost.service`, `dmrgateway.service` |
| `GoSpot-Remote` | `/etc/gospot-remote` | `gospot-remote.service` |
| `WiFi` | `/etc/wpa_supplicant/wpa_supplicant.conf` (mode `0600`) | nothing |
| `System Cron` | `/etc/crontab` | nothing |
| `RSSI Dat` | `/usr/local/etc/RSSI.dat` | nothing |

If the file does not exist yet the page says
`This file does not exist yet; saving will create it.` `Apply Changes` is
active only while the text differs from the file (issue #33); while it saves,
a status line shows the seconds, and a summary card then names the services
restarted. After a successful save the page re-reads the file and warns
`The saved file differs from what was submitted.` if anything was changed on
the way in.

With the shipped `networkmanager` Wi-Fi backend, editing
`wpa_supplicant.conf` here changes nothing the board uses — the networks
live in NetworkManager profiles. Use the Wi-Fi page instead.

**System Cron is checked before it is saved.** A line that looks like a way
to turn stolen dashboard credentials into a shell is refused and the file is
left alone; you get `Crontab not saved — blocked line(s):` with one
explanation per offending line. The patterns refused are `passwd`/`chpasswd`/
`htpasswd`, `usermod -p`, references to `/etc/shadow`, `/etc/passwd` or
`.htpasswd`, `nc`/`ncat`/`netcat`, `socat` with `EXEC:`/`SYSTEM:`,
`/dev/tcp/` or `/dev/udp/`, a download piped into a shell, the usual
Python/Perl reverse-shell one-liners, `base64`, `b64decode`/`b64encode`,
`fromhex`, `xxd`, `\xNN` and `\uNNNN` escapes, `eval`, and `openssl -d`. If
you genuinely need one of those, edit `/etc/crontab` over SSH.

### 5.3 API Keys

`#expert-full-apikeys`. Three separate tables, each with its own
`Apply Changes` button:

| Table | File | Format |
|---|---|---|
| `BrandMeister API Key` | `/etc/bmapi.key` | `[key]` / `apikey=` |
| `DAPNET API Credentials` | `/etc/dapnetapi.key` | `[DAPNETAPI]` / `USER=`, `PASS=`, `TRXAREA=` |
| `TGIF Static Talkgroups API Key` | `/etc/tgifapi.key` | `[key]` / `apikey=` |

Each file is rewritten whole, owned by `gospot-wizard` with mode `0600`. An
empty box is stored as the literal `none`.

**BrandMeister v2 keys are long JWT-style tokens**, well past the 512-character
limit the other INI values have; the key fields accept up to 4096
characters, and the input box is 72 characters wide, so the value will
scroll. The BrandMeister Link Manager only offers its management form when
the stored key is at least 200 characters long and made only of
`A–Z a–z 0–9 . _ ~ -` — a short v1 key is read as "no key".

Reading your BrandMeister subscriptions needs no key at all; the key is only
needed to add or remove them. The BrandMeister page (§6.2) saves the same
file through the same helper and never shows the key back.

This page has no stale-form check: if you open it in two tabs, whichever you
save last wins. It also rewrites each file from the fields it shows, so a key
sitting above the first `[section]` line of one of these files would be lost
on the first save — put every key under its section heading.

### 5.4 CSS Tool

`#expert-tool-css`. Edits `/etc/gospot-css.ini`, which both the operator
dashboard and the kiosk read. One table per section, `Apply Changes` after
each:

| Section / key | Default | What it changes |
|---|---|---|
| `[Background] Page` | `edf0f5` | The page background. |
| `[Background] Content` | `ffffff` | The content panel. |
| `[Background] Banners` | `dd4b39` | Header, footer and table headings — and the kiosk's accent colour. |
| `[Text] Banners` | `ffffff` | Banner text. |
| `[Text] BannersDrop` | `303030` | The title's drop shadow. |
| `[Tables] HeadDrop` | `8b0000` | Table-heading drop shadow. |
| `[Tables] BgEven` / `BgOdd` | `f7f7f7` / `d0d0d0` | The alternating table rows. |
| `[Content] Text` | `000000` | Body text. |
| `[BannerH1] Enabled` / `Text` | `0` / `Some Text` | A second heading under the title. |
| `[BannerExtText] Enabled` / `Text` | `0` / `Some long text entry` | A line of text under the heading. |
| `[Lookup] Service` | `RadioID` | A drop-down: `RadioID Callsign Lookup` or `QRZ Callsign Lookup`. This decides where the callsign links in Last Heard and Local RF Activity point, and where the Hoseline caller name links. |

Every field is a plain text box; there are no colour pickers. Colours are
3- or 6-digit hex without a `#`, and anything that is not valid hex is
ignored when the page is drawn, so a typo leaves the default colour rather
than breaking the layout. Values are limited to 256 characters.

Two details worth knowing: the file is created only when you first press
`Apply Changes` (just opening the page creates nothing), and an **empty**
banner text is stored as the literal word `none`, which will then appear in
the banner if you also set `Enabled=1`. Put a space or real text there, or
leave `Enabled=0`.

The **`Factory Reset`** button at the bottom of this page resets *only* the
theme: type `RESET` in the prompt and the file is deleted, which restores the
classic Pi-Star palette. Nothing else on the node is touched.

### 5.5 FW — modem firmware

`#expert-tool-fw`. Pick your board from `Select Modem:` and press
`Upgrade Modem`; the browser asks
`This will flash the modem firmware. Are you sure?` first.

The list is whatever the installed `gospot-modemupgrade` reports — the stock
set is 31 entries, shown with friendly names such as
`MMDVM_HS_Hat (14.7456MHz TCXO) GPIO`, `ZUMSpot RPi boards/hotspots GPIO`,
`DV-Mega Raspberry Pi Hat (Single or Dual Band) GPIO` and
`Repeater - Repeater Builder STM32_DVM_PiHat V5 GPIO`. Picking the wrong one
can leave the modem unusable until you flash the right one, so check the
TCXO frequency and the GPIO/USB wording against your board.

The flash runs detached, in a transient unit, so closing the browser does not
abort it. The log is **cleared when the flash starts** and written to
`/var/log/gospot/gospot_modemflash.log`; the page follows it once a second
under the heading `Modem Flash/Upgrade Output`. A second attempt while one is
running is refused with `A firmware upgrade is already running`.

### 5.6 SSH Access

`#expert-tool-ssh`. Embeds the Shell In A Box web terminal of this host,
using the port from `SHELLINABOX_PORT` in `/etc/default/shellinabox`. If
shellinabox is not installed the page says `SSH Feature not yet installed`.

Because the admin dashboard is HTTPS and shellinabox is plain HTTP, the
embedded frame is likely to be blocked by your browser as mixed content.
Use the `Click here for fullscreen SSH client` link below the frame, which
opens the terminal as its own page.

### 5.7 Jitter Test

The jitter test has **no menu entry** — in Pi-Star it did not either. Open it
by address:

| Address | Target |
|---|---|
| `/manage/#expert-tool-jitter-brandmeister` | BrandMeister |
| `/manage/#expert-tool-jitter-dmrplus` | DMR+ |
| `/manage/#expert-tool-jitter-hblink` | HBLink |
| `/manage/#expert-tool-jitter` | DMR+ (the default when no group is named) |

**Opening the page starts the measurement.** The board clears
`/var/log/gospot/gospot_icmptest.log`, runs `gospot-jittertest` against that
host group and streams the log into the page under the heading
`Test Running`. The run is stopped after `JITTER_TIMEOUT` seconds (120 by
default). If a test is already running the page follows that one instead of
starting a second.

There is no stop button, and the heading stays `Test Running` even after the
run has finished — the test is over when the log stops growing. Leaving the
page only stops the display; the measurement on the board runs to its end.
Do not switch to another target while one is running: the new page will show
the still-running old test's log.

### 5.8 Size limits on the Expert editors

Every Expert save is sent as one JSON request, and the admin service accepts
at most **8 KB** of request body. Quick Edit posts every field of the file,
Full Edit posts the whole text, so an unusually large file — a long
`RSSI.dat`, a heavily extended `/etc/dmrgateway` — can be too big to save and
comes back as `Некорректный запрос` (a bad-request error). Edit such a file
over SSH instead. The stock files are well inside the limit.

---

## 6. Link managers

The link managers live on the **admin** dashboard (`/manage/`) only — the
public dashboard never shows them. They refresh every 180 seconds, as in
Pi-Star.

### 6.1 BrandMeister

**`Active BrandMeister Connections`** appears when DMR is enabled and the
resolved master's name starts with `BM`:

| Column | Meaning |
|---|---|
| `BM Master` | The master you are logged into, looked up in `DMR_Hosts.txt`. |
| `Repeater ID` | The peer ID BrandMeister sees. |
| `Static TGs` | Your static subscriptions, as `TG<n>(<slot>)`, or `None`. |
| `Dynamic TGs` | Your dynamic subscriptions, or `None`. |

The list is read from the **public** BrandMeister device profile, so it
appears even without an API key. If the API is unreachable the `Static TGs`
cell carries the reason instead, e.g. `BrandMeister API: 404`.

**`BrandMeister Manager`** appears only when a usable v2 API key is stored
(see Expert → API Keys). It has `Talkgroup` (up to 7 digits), `Slot`
(`TS1`/`TS2`, default TS2), `Add / Remove` (default `Add`) and three buttons:

| Button | What it does |
|---|---|
| `Set Static` | Adds or removes a static subscription for that slot. |
| `Drop QSO` | Drops the call currently routed to that slot. |
| `Drop All Dynamic` | Clears every dynamic group on that slot. |

The result is one line, `BrandMeister APIv2: OK` or
`BrandMeister APIv2: No Response`, shown for three seconds. On a **simplex**
hotspot the board always uses slot 0 whatever the radio buttons say.

### 6.2 The BrandMeister page (`#brandmeister`)

`/manage/#brandmeister`, reached from `BrandMeister` in the admin
dashboard's menu and from `BrandMeister Page` in the *BrandMeister Network*
row of Configuration → DMR Configuration. It manages the hotspot's own
BrandMeister peer; every command is a single request from the page, so
reloading it never repeats one, and after each command the peer and the
profile are read again. Errors are shown in a red line with the board's or
BrandMeister's reason; a success line appears only when the board confirmed
the change.

**`BrandMeister Peer`**

| Row | Meaning |
|---|---|
| `Peer ID` | The ID BrandMeister sees: DMRGateway `[DMR Network 1] Id` in gateway mode (else MMDVMHost `[General] Id`), MMDVMHost `[DMR] Id` (else `[General] Id`) with a direct master — the same ID as the Configuration page's BrandMeister links. |
| `Mode` | `Simplex (slot 0)` when MMDVMHost `[DMR Network] Slot1=0`, else `Duplex (TS1 / TS2)`. |
| `Master` | The current master from `DMR_Hosts.txt`, e.g. `BM 2341 United Kingdom`; `(not a BrandMeister master)` when it is not one. |
| `API Key` | `set` or `not set`, a password box and `Save Key`. |

**The key.** There is one BrandMeister API key on the board:
`BM_API_KEY_FILE` (`/etc/bmapi.key`), the file Expert → API Keys edits. The
page saves into it through the same root helper (`gospot-configure
keys-write`): only `[key] apikey` changes, the file's other values and the
DAPNET and TGIF key files are left alone, and the file stays `0600`
`gospot-wizard`. The key must be a v2 key (at least 200 characters of
`A–Z a–z 0–9 . _ ~ -`). It is never sent back to the browser — the page
only learns `set` / `not set` — and never written to a log. It is sent to
`BM_API_URL` as `Authorization: Bearer …` on subscription changes only;
reading the profile uses no key. (Before 0.3.x the page's API kept a second
key file, `DASHBOARD_BM_STATE_DIR/api-key`; that file is no longer read or
written, and a package upgrade deletes it once — only that regular file, and
not if `BM_API_KEY_FILE` names it. Save the key again on this page if you had
only that copy.)

**`BrandMeister Master`** — `Find master` narrows the BrandMeister masters
of `DMR_Hosts.txt` by ID, country or address (`2341`, `united kingdom`,
`2341.master`); `Master` lists the matches with the current one marked
`(current)`. `Save Master` asks for confirmation and then posts **only**
that master to the Configuration page's Apply (`POST
/manage/api/configure`): `dmrMasterHost1` — DMRGateway `[DMR Network 1]`
`Address`, `Port`, `Name` (and `Password` only when missing) — when
MMDVMHost talks to DMRGateway, otherwise `dmrMasterHost` (MMDVMHost's direct
master). No other setting changes; as with every Apply, the radio services
restart and a page opened before another change is refused as stale. The
list comes from `DMR_Hosts.txt`, which the host-files updater builds from
the BrandMeister API (`/v2/master`) — the board does not call that API
itself.

**`Static Talkgroups`** — slot, talkgroup and name (from `TGList_BM.txt`)
of each static subscription, each with `Remove`. **`Dynamic Talkgroups`** —
the same, read only. Both come from the public device profile
(`<BM_API_URL>device/<id>/profile`); with a master that is not BrandMeister
they are not shown.

**`Add Static Talkgroup`** — `Find TG or name` narrows `TGList_BM.txt` by
number or name words (`2341`, `uk call`) and selects the first match in
`Talkgroup`; `Slot` offers `0 (simplex)` on a simplex peer and `TS1` / `TS2`
on a duplex one. `Add Static` creates the subscription on BrandMeister — it
does not touch the local `TGRewrite` rules.

What the red line can say:

| Message | Why |
|---|---|
| `Save a BrandMeister API key first.` | No usable key in `BM_API_KEY_FILE`; nothing was sent. |
| `BrandMeister API refused the API key (HTTP 401).` (or 403) | Wrong, expired or revoked key. |
| `BrandMeister API: HTTP <n>.` | BrandMeister answered with that error, e.g. 503. |
| `BrandMeister API is unreachable.` | No answer from `BM_API_URL`. |
| `This slot is not available for this peer.` | Slot 1/2 on a simplex peer or 0 on a duplex one. |
| `The peer ID has changed; reload the page.` | The configuration changed after the page was loaded. |
| `The DMR master is not a BrandMeister master; choose one first.` | Subscriptions need a BrandMeister master. |

### 6.3 TGIF

Two different managers, and you only ever see one of them.

**With a token** (Expert → API Keys → `TGIF Static Talkgroups API Key`) and a
TGIF peer ID of 6–9 digits, you get **`Active TGIF Connections`** —
`TGIF Master` (always `tgif.network`), `Repeater ID`, `Static TGs`,
`Dynamic TGs` — and a **`TGIF Manager`** form with `Talkgroup`, `Slot`,
`Add / Remove` and two buttons:

* **`Set Static`** — adds or removes a static talkgroup.
* **`Set Dynamic`** — sets the dynamic talkgroup, or unlinks it (`Remove`
  sends TG 4000).

Confirmations are `Static Talkgroup added.`, `Static Talkgroup removed.`,
`Dynamic Talkgroup set.`, `Dynamic Talkgroup unlinked.` Failures come back
as plain English, for example:

* `The Static TG API token is invalid or has been revoked.`
* `This token was created for a different hotspot ID / ESSID.`
* `The hotspot is not currently connected to TGIF.`
* `TGIF Hotspot Security is required for Static Talkgroups.`
* `This TGIF API token cannot manage Dynamic Talkgroups. Re-create the
  token on tgif.network, then save the new one in Expert > API Keys.`
* `TGIF rate limited the request. Wait before trying again.`

A cell reading `Token too old` means the token has no Dynamic-TG permission;
`Unavailable` means the API did not answer.

**Without a token** you get the legacy **`TGIF Manager`** instead:
`Talkgroup Number`, `Slot`, `Link / Unlink` (default `UnLink`) and a
`Modify Static` button. It calls the old session endpoint
(`http://tgif.network:5040/api/sessions/update/`) with no credentials and
answers `TGIF API: OK` or `TGIF API: No Response`. On a simplex hotspot the
slot you pick is ignored.

### 6.4 YSF, P25, NXDN and M17

One manager per enabled mode, headed `YSF Link Manager`,
`P25 Link Manager`, `NXDN Link Manager` or `M17 Link Manager`. Each has a
reflector/talkgroup drop-down, `Link`/`UnLink` radio buttons and a
`Request Change` button. M17 has a second drop-down for the module `A`–`K`.

The lists come from the host files in `/usr/local/etc`: `YSFHosts.txt` and
`FCSHosts.txt` (plus the fixed `Parrot` and `Link YSF2DMR/NXDN/P25`
entries), `P25Hosts.txt` + `P25HostsLocal.txt`, `NXDNHosts.txt` +
`NXDNHostsLocal.txt`, and `M17Hosts.txt`. If a host file is missing you are
left with only the built-in entries.

The command is sent straight to the gateway's own remote-command UDP port on
`127.0.0.1`, so the gateway has to be running **and** have
`[Remote Commands] Enable=1` with a valid `Port` in its configuration file —
otherwise the manager for that mode is simply not shown. You get back either
the gateway's own reply, or
`Command sent: "<command>" to port: <port>` when it did not answer, or
`Unable to send the command`.

The drop-down shows the *startup* host from the gateway's configuration, not
the current link. The live link is in the left-hand column of the dashboard.

### 6.5 D-Star

**`D-Star Link Manager`** is shown with the D-StarRepeater controller, or
with MMDVMHost and the D-Star network enabled. Fields: `Radio Module` (the
`repeaterBand1…4` entries of `/etc/ircddbgateway`), `Reflector` (the DCS,
XLX, REF and XRF host lists, plus a `Text Entry` option for anything not
listed), a module letter `A`–`Z`, `Link / Un-Link`, and `Request Change`.

The command goes through ircDDBGateway's own remote control: the board runs
`/usr/local/bin/remotecontrold` with a private, temporary
`.Remote Control` file holding `127.0.0.1`, the port and the password from
`/etc/ircddbgateway`. So **`remotePassword` and `remoteEnabled=1` must be
set** — see Configuration → D-Star Configuration → `Remote Password:`.
Possible answers:

* the last line of `remotecontrold`'s own output (passwords masked);
* `Cannot link to myself - Aborting link request!`;
* `ircDDBGateway Remote Control is not enabled`;
* `remotecontrold could not be started`.

When `gospot-keeper` is running the page also shows the
**`GoSpot-Keeper Logbook`** — the last five lines of
`/var/gospot-keeper/gospot-keeper.log` under the heading
`GoSpot-Keeper Log Entries (UTC)` — and a **`Download Logbook`** button. If
the keeper is not running the block is hidden.

---

## 7. Wi-Fi

`/manage/#wifi`. Two views, with buttons to switch between them.

### 7.1 Wireless Information and Statistics (`#wifi`)

Refreshes itself every 15 seconds. Buttons: **`Refresh`**,
**`Reset WiFi Adapter`**, **`Configure WiFi`**.

* *Interface Information* — `Interface Name`, `Interface Status`
  (`Interface is up` green, `Interface is down` red,
  `Interface is not present` red), `IP Address`, `Subnet Mask`,
  `Mac Address`.
* *Interface Statistics* — `Received Packets`, `Received Bytes`,
  `Transferred Packets`, `Transferred Bytes`, with the familiar
  `567890 (554.5 KiB)` formatting.
* *Wireless Information* — `Connected To` (SSID), `AP Mac Address`,
  `Bitrate`, `Signal Level`, `Transmit Power` (when known), `Channel Info`
  (e.g. `2.4GHz Ch6 (2.437 GHz)`), `WiFi Country`.

All of this is read from the kernel, `ip` and `iw`, so it is the same in
both backends. The footer says `Information provided by ip and iw`.

**`Reset WiFi Adapter`** takes the interface down and back up (about three
seconds) and rescans. On the `wpa_supplicant` backend it also reloads the
configuration; on NetworkManager it disconnects and reconnects the device.

### 7.2 Networks and country (`#wifi-conf`)

`WiFi Regulatory Domain (Country Code) :` is a drop-down of ISO 3166-1
alpha-2 codes. A board whose country is not set reads as `JP`, as in
Pi-Star.

For each saved network: the SSID, a PSK box, and a `Delete` button. Buttons
at the bottom: **`Scan for Networks (10 secs)`**, **`Add Network`** and
**`Save (and connect)`**. The scan result table is `Connect | SSID |
Channel | Signal | Security`, with a `Select` button per row that fills in a
new network with that SSID.

Rules:

* Up to 32 networks.
* SSID: 1–32 bytes, no control characters.
* PSK: 8–63 printable ASCII characters, or exactly 64 hex digits.
* **The board never sends a saved PSK back to the browser.** A saved secured
  network shows the placeholder `(saved; leave blank to keep)`; leave it
  blank to keep the key, or type a new one to replace it.
* Because the stored key is derived from the SSID, **changing a secured
  network's SSID requires re-entering the PSK**:
  `network <n>: enter the PSK again when changing the SSID (the stored key
  is derived from it)`.
* Passphrases are turned into the 256-bit WPA key on the board (PBKDF2
  HMAC-SHA1, 4096 iterations, salted with the SSID) and only the hash is
  stored or handed to NetworkManager — the clear passphrase is never written
  to a file, a log or an error message.

If someone else changed the Wi-Fi configuration while your page was open you
get `The Wi-Fi configuration changed since this page was loaded; reload it`
and nothing is written. Validation errors appear under
`WiFi configuration NOT saved.`, with green/red field highlighting; again,
nothing is written.

### 7.3 The two backends

`WIFI_BACKEND` in `gospot.conf` decides which one is used. Both are driven
from the same page.

**`networkmanager`** (the shipped default, and what Raspberry Pi OS
Bookworm and Trixie use). Networks are `nmcli` connection profiles;
hotspot and ad-hoc profiles are hidden because they are not client
networks. A save is a sequence of `nmcli connection modify` / `add` /
`delete` steps followed by `nmcli device connect`. If a step fails you get
`NetworkManager refused a change (<n> of <m> applied); reload the page`.
The country lives in `/etc/modprobe.d/gospot-wifi-country.conf` as
`options cfg80211 ieee80211_regdom=XX` and is applied immediately with
`iw reg set`; when that fails the note is
`Country saved; it applies after a reboot`.

**`wpa_supplicant`** (classic Pi-Star). Networks are the `network={…}`
blocks of `/etc/wpa_supplicant/wpa_supplicant.conf`, and the country is the
`country=` line in the same file. Only the blocks you changed or deleted are
rewritten; every other byte of the file is preserved. The file is always
left `root:root` mode `0600` — the mode is corrected even when the content
did not change. After a save the board runs `wpa_cli reconfigure`, unless
Auto AP is currently up, in which case it does not disturb the access point
and you may see `Saved, but wpa_supplicant did not reload the
configuration`.

---

## 8. Calibration

`/manage/#calibration`. This is live control of the radio: **starting a
calibration stops MMDVMHost**, so the node is off the air for the whole
session.

Pressing **`Start`**:

1. takes an exclusive lock, so only one session can run;
2. stops, in order, whichever of `gospot-watchdog.timer`,
   `gospot-watchdog.service` and `mmdvmhost.timer` are active, and then
   `mmdvmhost.service` — it prints `Stopping GoSpot Services...` while it
   does;
3. runs MMDVMCal once for three seconds and kills it, to wake the modem,
   then starts it for real on the port and speed from
   `/etc/mmdvmhost [Modem]`.

The page then offers:

* **mode buttons** with status lights — `D-Star`, `DMR`, `YSF`, `P25`,
  `NXDN` — each starting MMDVMCal's BER test for that mode;
* **`Base Freq.`** (the configured RX frequency), the live **`Frequency`**,
  an **`Offset`** with `-` and `+`, and a **`Step`** of `25`, `50` or `100`
  hertz;
* **`Save Offset`**, which is *not* an MMDVMCal command: it writes
  `[Modem] RXOffset` into `/etc/mmdvmhost` (and `TXOffset` too, but only
  when that key already exists in the file);
* a **BER figures** table with `Current` and `Total` columns for `Frames`,
  `Bits`, `Errors`, `BER` and `Seconds`, with a selectable update interval
  of 1, 2, 3, 5, 10 or 30 seconds;
* a **`Bit Error Rate (BER)`** chart over the last 180 seconds.

**`Stop`** sends MMDVMCal's quit key and closes the session; the board then
prints `Starting GoSpot Services...`, starts everything it held and restarts
MMDVMHost.

You do not have to remember to stop it. If the page stops polling — you
closed the tab, the browser crashed, the laptop went to sleep — the session
is stopped and MMDVMHost is restored after 30 seconds
(`CALIBRATION_IDLE_TIMEOUT`). There is also a hard limit of one hour per
session (`CALIBRATION_MAX_RUNTIME`), and a restore is run after every
session in case the helper itself died first. The banner `Finnished...` is
MMDVMCal's own spelling and means the session ended.

Adding `-debug` to the address (`/manage/#calibration-debug`) shows
MMDVMCal's raw output as well.

---

## 9. Live Logs

![Live Logs following the MMDVMHost log](screenshots/live-logs.png)

`/manage/#logs`. Shows **today's controller log**, appended live:

* `/var/log/gospot/MMDVM-<YYYY-MM-DD>.log` with the MMDVMHost controller;
* `/var/log/gospot/dstarrepeaterd-<date>.log` (or `DStarRepeater-<date>.log`)
  with D-StarRepeater.

The date is **UTC**, which is how Pi-Star has always named these files: just
after local midnight the file for "today" may still be yesterday's name.

The pane starts at the current end of the file and shows only what is
appended after you open the page, polled once a second. It auto-scrolls only
while you are already at the bottom, so you can scroll up to read without
being dragged back down.

`Download the log: here` hands you the **whole** file of the day as
`GoSpot_<hostname>_MMDVM-<date>.log`.

### Choosing another log

The row above the pane picks what it shows:

* **`Log:`** lists the sources of `LOG_SOURCES` in `gospot.conf`: the radio
  services' daily files in `GOSPOT_LOG_DIR` (MMDVMHost, DMRGateway,
  YSFGateway, DGIdGateway, P25/NXDN/M17/DAPNET/APRS gateways, the
  cross-mode tools, ircDDBGateway, DStarRepeater), the journals of the
  GoSpot services (`gospot-panel`, `gospot-wizard`, `gospot-stage`,
  `gospot-hostfiles`, `gospot-watchdog`, `gospot-remote`) and the fixed
  Update and modem-flash logs. A source with no log files at all is greyed
  out with the reason (`no log files`); `no log today` and `stopped` (the
  service is not running) are shown next to the name.
* When the program's own configuration makes it write no log GoSpot can
  read — `[Log] FileLevel=0` or no level, or a `FilePath` other than
  `GOSPOT_LOG_DIR` — a line under the selector says so, for example
  `YSFGateway: file logging is off ([Log] FileLevel=0), so it writes no log
  here.` `gospot doctor` reports the same as `radio logging WARN`. See
  [TROUBLESHOOTING](TROUBLESHOOTING.md#a-gateway-has-no-log).
* Choosing a source clears the pane and shows the **last 64 KB** of that log
  (the last 200 journal entries for a service), then follows it once a
  second. The address becomes `/manage/#logs-<id>` (for example
  `#logs-dmrgateway`), so a bookmark opens that log directly; plain
  `/manage/#logs` is the classic page above.
* **`Day:`** (daily-file sources) shows another UTC day that has a file;
  the first entry, `(today)`, follows today's file across midnight.
* **`Pause`** stops reading until `Resume`; nothing is lost, the pane then
  catches up.
* **`Filter:`** shows only the lines containing the text (case does not
  matter); clearing it shows everything again.
* `Download the log: here` then gives the chosen source and day:
  `GoSpot_<hostname>_<prefix>-<date>.log` for a file, `<service>-<date>.log`
  with up to the last 10000 journal entries for a service.

Values that look like secrets are replaced with `<hidden>` both in the pane
and in the download: anything after `Password`, `passwd`, `passphrase`,
`APIKey`/`api_key`, `AuthKey`, `Token`, `Secret`, `PSK`, `Authorization`
(with its `Bearer`/`Basic` scheme) or `credentials` followed by `=` or `:`,
and the password of a `scheme://user:password@host` address. The files on
the board are not changed.

The browser only ever sends the source id, a day and its position; the
board refuses anything else (an unknown id, a path such as
`../../etc/shadow`, a day in the future, older than 400 days or not a date)
with `400` before opening any file. To add or change a source, edit
`LOG_SOURCES` (the format is described next to it) and restart
`gospot-wizard`.

To read or follow a log from a script, see
[`/manage/api/livelog`](API.md#get-manageapilivelog) in the API reference.

---

## 10. Power

![The Power page](screenshots/power.png)

`/manage/#power`. Two buttons, `Reboot` and `Shutdown`, each behind a
browser `Are you sure?`. The command is scheduled three seconds ahead so the
page can answer first.

* After `Reboot`:
  `Reboot command has been sent to your Pi, please wait up to 90 secs for it
  to reboot.` The page counts down 90 seconds and then takes you to the
  operator dashboard.
* After `Shutdown`:
  `Shutdown command has been sent to your Pi, please wait 30 secs for it to
  fully shutdown before removing the power.` Wait for the green activity LED
  to stop before pulling the plug.

---

## 11. Update

![The Update page with a newer GoSpot in the repository: installed and available versions above Start Update](screenshots/update-page.png)

`/manage/#update`. One button, `Start Update`, with no second confirmation —
the single click is enough, so do not press it while someone is talking
through the hotspot.

It runs, in this order, writing everything to
`/var/log/gospot/gospot_update.log`:

1. `HostFilesUpdate.sh` — refreshes the host lists and ID databases in
   `/usr/local/etc`;
2. `apt-get update`;
3. `apt-get -y -o Dpkg::Options::=--force-confold upgrade` — so your local
   edits to configuration files are kept.

It never pulls a dashboard from git, and it does not reboot. A failing
host-file download is logged but does not stop the package upgrade.

**GoSpot itself updates here.** On Bookworm and Trixie the `gospot` package
adds the source of the signed GoSpot apt repository,
`/etc/apt/sources.list.d/gospot.sources` (see
[INSTALL.md](INSTALL.md#the-source-the-gospot-package-keeps)), so step 3
installs the newest `gospot` and `gospot-radio` of the version releases
(`v0.12.1`, …) from `main` along
with the Raspberry Pi OS updates — `sudo apt update && sudo apt upgrade` on
the console does the same. What that means while it runs:

- `gospot.conf` and the radio configuration files are kept; new settings are
  appended to `gospot.conf`.
- The `gospot` upgrade restarts `gospot-panel`, `gospot-wizard` and
  `gospot-stage`: the admin page drops for a few seconds. The update itself keeps running in its own unit.
- The radio services are not restarted: they keep running the old programs
  until they are restarted or the board reboots.
- `apt-get upgrade` never installs a new dependency; a release that needs one
  is held back (`kept back` in the log) until
  `sudo apt install gospot gospot-radio` from the console.
- To keep GoSpot at its version, delete the source file: later package
  upgrades do not add it back, and this page then updates only Raspberry Pi
  OS. On Trixie the repository carries its own `…+trixie` build of
  `gospot-radio`; the Bookworm build is never installed there.

The work runs in a transient systemd unit, so closing the browser does not
interrupt it. The page polls the log once a second and the heading switches
from `Update Running` to `Update Finished`.

![Update Running on gospot3: host files, then apt-get update fetching the GoSpot repository](screenshots/update-running.jpg)

![Update Finished on gospot3: gospot and gospot-radio 0.12.9 unpacked and set up together with Raspberry Pi OS packages](screenshots/update-finished.jpg)

The version at the top right is that of the panel that served the page;
reload the page after `Update Finished` to see the new one. Starting a second update while
one is running is refused. Expect a few minutes; on a slow card and a large
package set, considerably more.


### 11.1 The update notice

![The admin dashboard header with Update available: 0.12.9-1](screenshots/update-notice.png)

When the GoSpot apt repository has a newer `gospot` or `gospot-radio` than
the board runs, the header of every page — the operator dashboard, the admin
dashboard and the other admin pages — shows a small yellow
**`Update available: <version>`** link above the title. On the operator page
it opens `/admin/update.php`, which leads to this page (admin login as
usual); on the admin pages it opens `/manage/#update`. Nothing is shown while
the board is up to date. This page itself lists, above `Start Update`, each
package with its `Installed` and `Available` version (`(newer)` marks the
one to update) under `GoSpot update available: <version>` or
`GoSpot is up to date`. `gospot status` prints an `Update` row as well.

![The same notice on a 390 px phone screen](screenshots/update-notice-mobile.png)

How the status panel finds out:

1. It reads the GoSpot source `/etc/apt/sources.list.d/gospot.sources`
   (`APT_SOURCE_FILE`) for the suite, component and `Signed-By` keyring, and
   takes the architecture of the installed `gospot`. The source must point
   at `APT_REPO_URL`.
2. It downloads `dists/<suite>/InRelease` and checks its signature with
   `gpgv` (`GPGV_BIN`) against that keyring, then downloads
   `main/binary-<arch>/Packages` and checks it against the SHA256 in
   `InRelease` — the same checks `apt` makes. It runs no `apt-get update`
   and needs no root.
3. It compares the newest version listed with the one installed
   (`DPKG_STATUS_FILE`) in Debian version order: a CI candidate such as
   `0.12.8-1+ci.46` counts as newer than `0.12.8-1`, so a board running a
   candidate is not told to "update" to the release it is based on.

An open page starts the check, at most once every `UPDATE_CHECK_INTERVAL`
seconds (6 hours); pages never wait for it, and other page loads reuse the
result. The installed versions are re-read whenever the dpkg database
changes, so the notice disappears right after an upgrade without a new
download. The requests carry only the generic User-Agent
`GoSpot-update-check`. A failed check (no network, bad signature, a
checksum mismatch) shows no notice and is logged once in the `gospot-panel`
journal as `update check: …`; it is tried again after the interval.

The check is off when `UPDATE_CHECK_ENABLE=0`, when `APT_REPO_URL` is empty,
or when the source file is missing — that is, once you deleted it to keep
GoSpot at its version. Restart `gospot-panel` after changing these settings.

---

## 12. Backup and Restore

![The Backup/Restore page](screenshots/backup-restore.png)

`/manage/#backup`. Two halves: `Download Configuration` and
`Restore Configuration`.

**Download** hands you `GoSpot_Config_<hostname>_<YYYY-Mon-DD>.zip`
containing:

`dhcpcd.conf` (only if it holds an uncommented `static ip_address` line),
`wpa_supplicant.conf`, `ircddbgateway`, `mmdvmhost`, `dstarrepeater`,
`dapnetgateway`, `p25gateway`, `m17gateway`, `ysfgateway`, `ysf2dmr`,
`dgidgateway`, `nxdngateway`, `dmrgateway`, `starnetserver`, `timeserver`,
`gospot-remote`, `dstar-radio.mmdvmhost`, `dstar-radio.dstarrepeater`,
`hosts`, `hostname`, `bmapi.key`, `dapnetapi.key`, `tgifapi.key`,
`gospot-css.ini`, `RSSI.dat`.

As the page says: system and dashboard passwords are **not** in the archive,
and wireless configuration **is**. That cuts both ways — the archive
contains your Wi-Fi key and your BrandMeister, DAPNET and TGIF API keys in
clear. Treat it as a secret.

**Restore** asks `This will overwrite the current configuration with the
contents of <name>. Continue?`, then uploads the archive (at most 256 KB,
4 MB unpacked). The board only accepts members from the list above and
ignores everything else; an archive with nothing recognisable answers
`ZIP contained no recognised GoSpot or Pi-Star config files.`

**Classic Pi-Star archives restore too.** `Pi-Star_Config_*.zip` members
have the same names except for two, which are mapped on the way in:
`pistar-remote` → `/etc/gospot-remote` and `pistar-css.ini` →
`/etc/gospot-css.ini`. A classic archive's `config.php` is read for its time
zone only — if the zone exists on this board it is applied and the output
says `Timezone set to <zone>.`

If the archive contains a `dstar-radio.*` member, **both** controller markers
are removed first and the archived one is written, so the controller follows
the archive. Afterwards the board restarts `dstarrepeater`,
`ircddbgateway`, `timeserver`, `gospot-watchdog`, `gospot-remote`,
`ysfgateway`, `ysf2dmr`, `p25gateway`, `nxdngateway`, `m17gateway`,
`dapnetgateway`, `mobilegps`, `dmrgateway` and `mmdvmhost`, and prints:

```
Your .zip file was uploaded and unpacked (N files).
Writing new Config
Installed N file(s).
Starting Services.
Configuration restored.
```

If anything fails part-way the board puts every file back, restarts the
services again and tells you
`Restore failed; previous configuration restored.`

Configuration profiles ([§4.17](#417-profiles)) are not in the archive;
export them from the Profiles page.

---

## 13. The /kiosk wall screen

![/kiosk at 1280×720](screenshots/kiosk.png)

`http://<host>:8789/kiosk` is a full-screen, dark, read-only view of
incoming calls, meant for a monitor or TV next to the hotspot. It is served
by the **operator** port only (the admin service does not have it), and it
is read-only: there is nothing on it to press.

### 13.1 What it shows

**Top bar.** Your station callsign on the left with a frequency chip
(`TX … · RX …`, or just the frequency on a simplex node); on the right a
connection chip — `● Live`, `● Connecting` or `● Connection lost` — and a
wall clock.

**The card in the middle**, one of four:

* **On air** — the badge `ON AIR · RF` or `ON AIR · Network` (with
  `· +N more` when several calls overlap), the callsign in very large type
  (with the D-Star suffix as `/B`), the operator's name underneath, and a
  facts grid: `Target` with the talkgroup and its name below it, `Mode`
  (with `TS1`/`TS2` split out for DMR), and `Duration` counting up as
  `m:ss` or `h:mm:ss`. The card is **green for an RF call** and **red for a
  network call** — the same two colours the classic TRX cell uses. The
  counter runs on the board's clock, so a wrong clock on the TV does not
  distort it.
* **Idle** — `Listening` in green (or `Modem offline` in grey), then one of
  `Last call just now` / `Last call 42 s ago` / `Last call 7 min ago` /
  `Last call 2 h 5 min ago`, or `No calls in the last 24 hours`, or
  `Call history unavailable`. Below that, the last call in three lines:
  `Last caller` (callsign and name), `Target` (talkgroup and name), and
  either `RF` or `Network` with the duration, a quality chip and the signal.
  **This is where you see BER and signal for an RF call** — they are only
  known once the transmission has ended: an RF row shows the BER as the chip
  and the S-meter reading (`S9+10dB (-83)`) beside it; a network row shows
  `loss · BER` and no signal. The chip is green, amber or red on the worse
  of the two measurements.
* **Connection lost** — amber: `Connection lost`, then
  `No reply from the hotspot for <time>. Retrying every second; the list
  below is the last one received.`
* **Connecting…** — before the first reply.

**The list below**: the last **10** calls, network and RF, with the call in
progress left out so it is not shown twice. Columns: time, callsign, name,
target name, target, mode (with a small green `RF` or dim `Net` tag),
duration and the quality chip. The mode text uses the classic per-mode
colours. With no history at all it says `No calls heard yet`; in the lost
state the whole list dims.

### 13.2 Where the names come from

Two data sets in `/usr/local/etc`, both kept up to date by the host-files
timers (§14.2):

* **`DMRIds.dat`** — the operator names. It is read exactly the way
  MMDVMHost's own user database reads it, including an optional header line
  naming the columns (`RADIO_ID`, `CALLSIGN`, `FIRST_NAME`, `LAST_NAME`, …).
  A row's name is the first name plus the last name when the file has one.
  Lookup is by DMR ID first, then by callsign. The file is large, so it is
  parsed **in the background**: for a few seconds after a restart, or after
  the file is replaced, names will be blank and then appear.
* **`TGList_BM.txt`**, **`TGList_P25.txt`**, **`TGList_NXDN.txt`** — the
  talkgroup names, in the `Dest ID;Option;Name;Description` format. For DMR
  a private call to a person falls back to the operator database, so a
  private call shows a name rather than a bare number.

These names are carried in the dashboard JSON as the `name` and `targetName`
fields and are used by the kiosk only; the classic tables ignore them.

### 13.3 Running it on a TV

Point the TV's browser at `http://<host>:8789/kiosk` and put the browser in
its own full-screen or kiosk mode. The page needs nothing else:

* it fills the viewport and never scrolls, in 1920×1080, 1280×720 and
  portrait 1080×1920;
* it hides the mouse pointer itself, so you do not need a pointer-hiding
  tool;
* it uses only system fonts and loads nothing from the internet;
* it has no hover tooltips, so everything is readable without a mouse;
* it polls once a second and **stops polling entirely while the tab is
  hidden**, resuming cleanly — switching tabs never produces a false
  `Connection lost`;
* if the dashboard is upgraded under it, the page notices the new version
  and reloads itself.

Its accent colours (`--accent`, text and drop shadow) are the
`[Background] Banners`, `[Text] Banners` and `[Text] BannersDrop` values
from **Expert → CSS Tool**; the rest of the palette is a fixed dark theme.

---

## 14. The radio services

### 14.1 They ship switched off

The `gospot-radio` package installs every radio unit but **enables none of
them** — only the host-files timers are enabled. This is deliberate: a fresh
board must not start transmitting on a default configuration. The dashboard
package, by contrast, enables and starts its own three units
(`gospot-panel`, `gospot-wizard`, `gospot-stage`), so the web interface is
up immediately.

The dashboard itself has **no start/stop/enable buttons**. The service
transitions it can cause are restarts as a side effect of saving something,
the Power page, the calibration hold — and one enable: the first
Configuration Apply that leaves an MMDVMHost mode on with a Radio/Modem Type
chosen enables `mmdvmhost.service` and `gospot-watchdog.service` (issue #30),
as a classic Pi-Star image starts both at boot. `mmdvmhost.service` wants
every gateway unit, and each gateway's start condition decides whether it
runs, so the controller is the only radio unit that needs enabling. A masked
or already enabled unit is left alone. Anything else is an SSH job:

```sh
sudo systemctl enable --now mmdvmhost.service
sudo systemctl enable --now dmrgateway.service        # DMR via DMRGateway
sudo systemctl enable --now ysfgateway.service        # YSF
sudo systemctl enable --now p25gateway.service        # P25
sudo systemctl enable --now nxdngateway.service       # NXDN
sudo systemctl enable --now m17gateway.service        # M17
sudo systemctl enable --now dapnetgateway.service     # POCSAG / DAPNET
sudo systemctl enable --now ircddbgateway.service     # D-Star
sudo systemctl enable --now timeserver.service        # D-Star time announcements
sudo systemctl enable --now gospot-watchdog.service   # keeps the above running
```

The full set the package installs is `mmdvmhost`, `dmrgateway`,
`ysfgateway`, `ysfparrot`, `p25gateway`, `p25parrot`, `nxdngateway`,
`nxdnparrot`, `nxdn2dmr`, `dapnetgateway`, `m17gateway`, `dgidgateway`,
`aprsgateway`, `ysf2dmr`, `ysf2nxdn`, `ysf2p25`, `dmr2ysf`, `dmr2nxdn`,
`mobilegps`, `ircddbgateway`, `timeserver`, `timercontrol`,
`dstarrepeater`, plus `gospot-watchdog` and `gospot-remote` — all
`.service`.

Configure the mode **first**, in Configuration, and enable the service
afterwards. Several of the service handlers refuse to start while a
configuration still holds a default value — see the troubleshooting guide.

**How the units run.** MMDVMHost runs in the foreground of its unit
(`Type=exec`): `gospot-radio-foreground` starts it on a copy of
`/etc/mmdvmhost` in `/run/gospot-radio/mmdvmhost/` with `[General] Daemon=0`
(and `[Log] DisplayLevel=0`, which daemon mode forces too), so an MMDVMHost
that dies at start is a **failed** unit and `Restart=on-failure` restarts it
every 5 seconds. It keeps root either way (the GoSpot build with the display
drivers never drops it). The gateways still go to the background by their
`Daemon=1` (`Type=forking`, they drop root to `mmdvm` themselves); one second
after the start `gospot-radio-alive` checks that the daemon still runs, so a
gateway that dies at once fails its start too instead of systemd reporting
"Deactivated successfully". `mmdvmhost.service` does not start while
`[Modem] UARTPort` is empty (no Radio/Modem Type chosen): its journal says
`mmdvmhost: not started: [Modem] UARTPort is empty: choose the Radio/Modem
Type ...`.

### 14.2 The host-files timers

The two host-file timers are the only units the radio package enables on
install. Both run `gospot-hostfiles.service`, which is a one-shot
`/usr/local/sbin/HostFilesUpdate.sh`. The daily one,
`gospot-hostfiles.timer`:

```ini
OnBootSec=10min
OnCalendar=daily
RandomizedDelaySec=2h
Persistent=true
```

So: once a day with up to two hours of random delay (to spread the load on
the host-file site), catching up a run missed while the board was off; the
random delay applies to the boot run too, so it comes 10 minutes to about
2 hours after boot.

Missing host files do not wait for it. `gospot-hostfiles-missing.timer`
fires a minute after every boot, without a random delay, and starts
`gospot-hostfiles-missing.service`. That unit does something only while
`DMRIds.dat` or `DMR_Hosts.txt` is missing in `/usr/local/etc` (a freshly
flashed image, a failed first download): it starts
`gospot-hostfiles.service` and, while that fails (no network yet, the site
unreachable), retries every `HOSTFILES_MIN_INTERVAL` seconds (10 minutes by
default, never less than one) for about six hours. Installing or upgrading `gospot-radio` starts
it too. With the files present it is skipped, and no run checks the site
within `HOSTFILES_MIN_INTERVAL` of the last full check, so it never adds
downloads.

```sh
systemctl list-timers 'gospot-hostfiles*' --all --no-pager
```

`HostFilesUpdate.sh` downloads into `/usr/local/etc`, keeping one previous copy of each file
as `<file>.1`:

* server lists — `DMR_Hosts.txt`, `YSFHosts.txt`, `FCSHosts.txt`,
  `P25Hosts.txt`, `NXDNHosts.txt`, `M17Hosts.txt`, `XLXHosts.txt`,
  `DCS_Hosts.txt`, `DExtra_Hosts.txt`, `DPlus_Hosts.txt`, `APRSHosts.txt`;
* callsign databases — `DMRIds.dat`, `NXDN.csv`;
* talkgroup lists — `TGList_BM.txt`, `TGList_P25.txt`, `TGList_NXDN.txt`,
  `TGList_YSF.txt`;
* Nextion data — `nextionGroups.txt`, `nextionUsers.csv`.

These are the files behind every host drop-down on the Configuration and
link-manager pages, and behind the operator and talkgroup names on the
kiosk. If the board has no IP address when the timer fires, the script
simply exits without touching anything.

The **Update** page runs exactly the same script, so you never have to wait
for the timer.

### 14.3 The watchdog

`gospot-watchdog.service` is the Python 3 port of Pi-Star's watchdog. Ninety
seconds after it starts, and then every five minutes, it:

* restarts any configured radio process that is not running, by stopping and
  starting its unit — but only a unit that is meant to run: it asks the
  units' own start condition (`gospot-radio-condition`) first, and a unit it
  rules out (its mode or network off, the other controller, not installed, a
  placeholder configuration) is left alone, with the reason written to the
  watchdog's journal once per change (`... is not meant to run (<reason>); leaving it
  alone`). Up to 0.12.6 such units were "restarted" every five minutes
  (issue #29). If the condition file is missing or not root's own, every
  missing process is restarted as before;
* restarts DStarRepeater after a DVAP failure (`Bad DVAP header`,
  `Cannot open the D-Star modem`) or a full buffer (`No space to write`) in
  the last five minutes of its log;
* restarts `gospot-remote` when it is enabled but not running;
* **cleans the log volume when `/var/log` is over 90 % full**: it removes
  rotated `*.1` and `*.1.gz` files, `*.log` files in `/var/log/gospot` and
  `*.gz` files anywhere under `/var/log` older than a day, trims today's
  controller log to its last 500 lines and restarts the controller.

### 14.4 Remote control over RF

`gospot-remote.service`, when `/etc/gospot-remote` has
`[enable] enabled=true`, watches the radio logs for commands from the
callsign in its `[keeper]` section and acts on them: `svckill` (stop the
controller and the watchdog), `svcrestart`, `reboot`, `shutdown` and
`hostfiles` (run the host-file update). Over D-Star it also answers
`getip`, `wifissid`, `wifirssi` and `8Ball` as slow-data text. Commands are
addressed as a DMR talkgroup or ID, a P25 talkgroup, a D-Star `UR` field or
a YSF room, configured per mode in that file. Edit it under
**Expert → Full Edit → GoSpot-Remote**.

---

## 15. Metrics (Prometheus and Grafana)

GoSpot can publish its state for [Prometheus](https://prometheus.io/): host
health, the Modes and Network Status cells, the network status monitor, call
counts and durations, and the radio units. The endpoint is **off by
default**; with `METRICS_ENABLE=0` there is no `/metrics` at all (`404`) and
nothing is collected.

### 15.1 Turning them on

```sh
sudo sed -i 's/^METRICS_ENABLE=.*/METRICS_ENABLE=1/' /etc/gospot/gospot.conf
sudo systemctl restart gospot-panel
curl -s http://127.0.0.1:8787/metrics | head
```

`METRICS_LISTEN` says where `/metrics` is served:

* `panel` (the default) — on the status panel itself,
  `http://<PANEL_LISTEN_ADDRESS>:PANEL_PORT/metrics`. The metrics follow the
  panel's address, which is `127.0.0.1` by default: only the board itself
  can scrape them until you open the panel (`PANEL_LISTEN_ADDRESS=0.0.0.0`).
* `[IP]:port`, e.g. `0.0.0.0:9101`, `:9101` (every interface) or
  `127.0.0.1:9101` — a separate listener in `gospot-panel` that serves only
  `/metrics`, at its own address whatever `PANEL_LISTEN_ADDRESS` is; the
  panel port then answers `404`. The port must differ from `PANEL_PORT`,
  `MANAGEMENT_PORT` and `OPERATOR_PORT`; `gospot-panel` refuses to start
  otherwise and names the key in its journal.

For a Prometheus on another machine choose one of the two:

```sh
# Only /metrics on the network (port 9101), the panel stays on the loopback:
sudo sed -i 's/^METRICS_LISTEN=.*/METRICS_LISTEN=0.0.0.0:9101/' /etc/gospot/gospot.conf
# or the whole status panel, /metrics included, on 8787 as before:
sudo sed -i 's/^PANEL_LISTEN_ADDRESS=.*/PANEL_LISTEN_ADDRESS=0.0.0.0/' /etc/gospot/gospot.conf
sudo systemctl restart gospot-panel
```

The first exposes nothing but the metrics; the second also opens
`/api/dashboard`, `/api/status` and the status page (`/`) without a login.

The operator port (8789) never serves or proxies `/metrics`. The endpoint has
no password: it is read-only and carries no secrets — no passwords, keys,
addresses or heard callsigns; the labels hold mode, source and unit names,
the GoSpot version, the host name and the controller. Scrape it from a
network you trust, or bind it to `127.0.0.1` and reach it through an SSH
tunnel.

A scrape costs almost nothing: the document is rebuilt at most once a second,
its dashboard part is the same 500 ms snapshot `/api/dashboard` serves, and
the host probe and the single `systemctl show` for all radio units run at
most every 5 seconds. Calls are counted by the log follower when a call's
end record arrives, once per call, never by a scrape.

### 15.2 The metrics

| Metric | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `gospot_info` | gauge | `version`, `hostname`, `controller` | Always 1; the labels carry the information |
| `gospot_heard_ready` | gauge | | 1 when the radio logs (`RADIO_LOG_SOURCE`) are readable |
| `gospot_update_available` | gauge | `package`, `installed`, `available` | After a successful update check ([section 11.1](#111-the-update-notice)): 1 when the GoSpot apt repository has a newer version of the package |
| `gospot_cpu_temperature_celsius` | gauge | | CPU temperature (`thermal_zone0`) |
| `gospot_load1`, `gospot_load5`, `gospot_load15` | gauge | | Load averages |
| `gospot_memory_total_bytes`, `gospot_memory_available_bytes` | gauge | | Memory (`MemAvailable`) |
| `gospot_root_disk_total_bytes`, `gospot_root_disk_available_bytes` | gauge | | Root file system, space available to users |
| `gospot_uptime_seconds` | gauge | | Time since boot |
| `gospot_mode_enabled` | gauge | `mode` | 1 when the mode is on in MMDVMHost (its Modes cell is not grey) |
| `gospot_network_state` | gauge | `mode` | Network Status cell: 0 off (grey), 1 ok (green), 2 amber (DMR master login failed), 3 red (gateway not running) — the rules of section 2.4 |
| `gospot_monitor_active` | gauge | | 1 when the network status monitor runs and its state is fresh |
| `gospot_monitor_down` | gauge | `mode` | 1 when the monitor reports the mode down |
| `gospot_monitor_restarts` | gauge | `mode` | Restarts by the monitor within `MONITOR_RESTART_WINDOW`; it falls as restarts age out, so it is not a counter |
| `gospot_calls_total` | counter | `mode`, `source` | Finished calls since `gospot-panel` started; `source` is `RF` or `Net` |
| `gospot_call_duration_seconds` | histogram | `mode`, `source` | Duration of finished calls that report one (buckets 1 s to 300 s) |
| `gospot_call_last_ber_percent` | gauge | `mode`, `source` | BER of the last finished call |
| `gospot_call_last_loss_percent` | gauge | `mode` | Packet loss of the last network call |
| `gospot_call_last_rssi_dbm` | gauge | `mode` | RSSI of the last RF call |
| `gospot_call_last_timestamp_seconds` | gauge | `mode`, `source` | Start of the last finished call (Unix time) |
| `gospot_unit_active` | gauge | `unit` | 1 when the radio unit is active; installed units of the `WATCHDOG_*_PROCESSES` lists |
| `gospot_unit_restarts_total` | counter | `unit` | systemd's `NRestarts`: automatic restarts of the unit; reset when the unit is started by hand |

Modes are `D-Star`, `DMR`, `YSF`, `P25`, `NXDN`, `M17`, `FM` and `POCSAG`;
`gospot_network_state` also has the cross-mode cells (`DMR2YSF`, `YSF2DMR`
and the others). With the DStarRepeater controller the per-mode series are
absent, as the Modes and Network Status panels are. The last-call gauges come
from the same rows as Gateway Activity. Calls that ended before
`gospot-panel` started are not counted, so a restart resets the counters and
Prometheus handles the reset in `rate()` and `increase()`.

### 15.3 Prometheus

```yaml
scrape_configs:
  - job_name: gospot
    scrape_interval: 15s
    static_configs:
      - targets: ['192.168.1.50:9101']   # the board: METRICS_LISTEN, or PANEL_PORT with PANEL_LISTEN_ADDRESS opened
        labels:
          board: gospot
```

A few queries:

```promql
# Modes whose Network Status is amber or red right now
gospot_network_state >= 2

# The modes the monitor reports down
gospot_monitor_down == 1

# Radio unit restarts by systemd in the last hour
increase(gospot_unit_restarts_total[1h]) > 0

# The most monitor restarts per mode within the last hour
max_over_time(gospot_monitor_restarts[1h])

# Calls per mode in the last hour
sum by (mode) (increase(gospot_calls_total[1h]))

# Median call duration per mode over the last hour
histogram_quantile(0.5, sum by (le, mode) (rate(gospot_call_duration_seconds_bucket[1h])))

# Hot CPU, nearly full root disk
gospot_cpu_temperature_celsius > 70
gospot_root_disk_available_bytes / gospot_root_disk_total_bytes < 0.1
```

An alerting rule for a mode that stays red:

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

[`docs/grafana/gospot.json`](grafana/gospot.json) is a small dashboard:
temperature, load, memory, disk, uptime and version; Network Status as a
state timeline (grey, green, amber, red); calls per 5 minutes by mode and
source; median and 90th-percentile call duration; last BER, RSSI and packet
loss; monitor and systemd restarts; the radio units as a state timeline. In
Grafana: **Dashboards → New → Import**, upload the file and choose your
Prometheus data source. The **Board** selector at the top picks one or more
boards by their `instance` label.

## 16. The command line (`gospot`)

`gospot` does from a shell on the board what the pages do. It is a client of
the same listeners: it reads the status panel on `127.0.0.1:PANEL_PORT`
without a login and sends every change through the HTTPS management API on
`127.0.0.1:MANAGEMENT_PORT`, so a change made with `gospot` is checked,
written, restarted and rolled back exactly as the same change on the page.

```sh
gospot status                         # any user
gospot heard -f
gospot doctor
sudo gospot config set dmrColorCode=7 # changes need sudo (the admin password file is root-only)
sudo gospot expert set mmdvmhost DMR ColorCode=5
sudo gospot keys set bm key apikey < bm-key.txt   # secrets from stdin, never as arguments
sudo gospot power reboot --yes
```

Every command takes `--json`; exit codes are `0` ok, `1` failure, `2` usage.
The full reference, the commands without an API route yet (`service
start|stop|restart`) and how the CLI is tested are in
[CLI.md](CLI.md).
