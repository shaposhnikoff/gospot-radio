**English** | [Русский](API.ru.md)

# GoSpot HTTP API reference

GoSpot is one Go binary (`panel/`) that runs as three HTTP listeners. Every
page of the dashboard is built from the JSON these listeners serve, and the
same JSON works from `curl`, scripts and monitoring. This document lists
every path the binary serves, what each one returns and how to call it.

Everything here was written from the code (`panel/*.go`) and the examples
were run against the isolated stand (see [Verification](#11-how-this-document-is-checked)).
A test (`panel/api_doc_test.go`) fails when the code serves a path this
document does not name.

Contents:

1. [The three listeners](#1-the-three-listeners)
2. [Connecting: certificate, password, placeholders](#2-connecting-certificate-password-placeholders)
3. [Conventions shared by all routes](#3-conventions-shared-by-all-routes)
4. [Writes: the CSRF token](#4-writes-the-csrf-token)
5. [Status panel routes](#5-status-panel-routes-panel_port)
6. [Operator page routes](#6-operator-page-routes-operator_port)
7. [Management: reading](#7-management-reading-management_port)
8. [Management: changing the board](#8-management-changing-the-board)
9. [Recipes](#9-recipes)
10. [Stability](#10-stability)
11. [How this document is checked](#11-how-this-document-is-checked)
12. [Changes](#12-changes)

---

## 1. The three listeners

| Listener | Unit and flag | Port (`gospot.conf`) | Transport | Login | Methods |
| --- | --- | --- | --- | --- | --- |
| Status panel | `gospot-panel`, no flag: `PANEL_LISTEN_ADDRESS:PANEL_PORT` | `PANEL_LISTEN_ADDRESS=127.0.0.1`, `PANEL_PORT=8787` (and `METRICS_LISTEN`) | HTTP | none | GET, HEAD |
| Operator page | `gospot-stage`, `-operator-listen :OPERATOR_PORT` | `OPERATOR_PORT=8789` | HTTP | none | GET and HEAD only; anything else is `405` |
| Management | `gospot-wizard`, `-admin-listen :MANAGEMENT_PORT` | `MANAGEMENT_PORT=8788` | HTTPS (the board's own certificate) | HTTP Basic, user `gospot` | GET, HEAD (pages), POST (changes, with a CSRF token) |

* **Status panel** (`panel/main.go`). The data collector: it follows the
  radio logs, builds the dashboard document and serves it. It has no login,
  so it listens on the loopback only (`PANEL_LISTEN_ADDRESS=127.0.0.1`): the
  other two listeners reach it on `http://127.0.0.1:PANEL_PORT`. From another
  machine read the same documents through the operator page, or open the
  panel with `PANEL_LISTEN_ADDRESS=0.0.0.0` (or `::`, or a board address) in
  `gospot.conf` and restart `gospot-panel`. With
  `METRICS_ENABLE=1` it also serves the Prometheus `/metrics`, the one route
  only this listener has.
* **Operator page** (`panel/operator.go`). The public, read-only dashboard
  and `/kiosk`. It proxies the status panel's JSON, so nothing on this port
  can change the board. No password.
* **Management** (`panel/wizard.go` and the files it dispatches to). The
  admin pages and every API that reads private data or changes the board.
  HTTPS only: a request that arrives without TLS, or while the password
  credential is missing, gets `503`.

Ports are the defaults of `dashboard/gospot.conf`; a board can change them
there. The operator page tells its browser the management port through
`/runtime.json`, so nothing hard-codes `8788`.

## 2. Connecting: certificate, password, placeholders

Examples use `gospot.local` (the image's host name over mDNS) or `<board>`
for the board's name or address. Replace them with yours.

**The certificate.** The management certificate is self-signed and made on
the board (first boot or package install), with the host name, `<host>.local`
and the addresses of that moment in its subject alternative names. Copy it
from the board and let `curl` verify against it:

```sh
ssh gospot@gospot.local cat /etc/gospot/wizard/tls-cert.pem > gospot.pem
openssl x509 -in gospot.pem -noout -fingerprint -sha256 -ext subjectAltName
```

Compare the fingerprint with the one the board prints locally
(`openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout -fingerprint -sha256`,
see [INSTALL.md](INSTALL.md)). Then pass `--cacert gospot.pem` to every
HTTPS call, and use a name or address that is in the certificate's SAN list.
If the board's address changed after the certificate was made, use its host
name. Turning verification off with `-k`/`--insecure` is a last resort for a
one-off check on your own network; never put it in a script.

**The password.** The login is `gospot`; the password is the one set under
Configuration > Remote Access Password (on the board:
`/etc/gospot/wizard/admin-password`). Keep it out of the command line and the
shell history: read it into the environment, or use a netrc file.

```sh
read -rs GOSPOT_PASSWORD; export GOSPOT_PASSWORD
curl -fsS --cacert gospot.pem -u "gospot:$GOSPOT_PASSWORD" https://gospot.local:8788/manage/api/system
```

```sh
# ~/.config/gospot/netrc, mode 0600:
#   machine gospot.local login gospot password <the admin password>
curl -fsS --cacert gospot.pem --netrc-file ~/.config/gospot/netrc https://gospot.local:8788/manage/api/system
```

`-u` with a variable still hands the password to `curl` as an argument (curl
hides it from `ps` after start-up); the netrc file avoids even that. A wrong
or missing password is `401` with `WWW-Authenticate: Basic realm="GoSpot"`.

The recipes below use two shell helpers:

```sh
export GOSPOT=gospot.local
# gs_op/gs_admin <path> [curl options]
gs_op() { local p=$1; shift; curl -fsS "$@" "http://$GOSPOT:8789$p"; }        # operator page
gs_admin() { local p=$1; shift; curl -fsS --cacert gospot.pem -u "gospot:$GOSPOT_PASSWORD" "$@" "https://$GOSPOT:8788$p"; }  # management
```

## 3. Conventions shared by all routes

* **JSON** replies have `Content-Type: application/json`; field names are
  exactly as shown (some documents use Go names such as `Callsign`, newer ones
  use `camelCase`). Unknown fields may be added; see [Stability](#10-stability).
* **Errors** are short `text/plain` messages from `http.Error`, not JSON. Some
  are in Russian (the original admin language), some in English: script on the
  status code, not the text.
* **Times** are UTC, RFC 3339 (`2026-11-27T23:34:01Z`), except fields named
  `clock` (the classic dashboard's local `H:i:s M jS`).
* **Caching**: every reply carries `Cache-Control: no-store`.
* **Request bodies** (management writes) are JSON with
  `Content-Type: application/json`, at most 8 KiB (the backup upload: a ZIP of
  at most 256 KiB). Unknown fields are refused with `400` on most routes.
* **Revisions**: editors return a `revision` (64 hex characters, a SHA-256 of
  what was read). A write sends it back; if the file changed in the meantime
  the write is refused with `409` and nothing is written. Read again and retry.
* **Busy**: routes that run a root helper or `journalctl` allow one or two at a
  time; the others get `503` (or `409` for a second write). Retry later.
* **Status codes on the management port**: before any route, `503` without
  TLS or without the password credential and `401` without a valid login; each
  route answers `405` with an `Allow` header for a method it does not take.

## 4. Writes: the CSRF token

> **Warning.** Every `POST` on the management port changes the board: it
> rewrites configuration, restarts radio services, reboots, flashes modem
> firmware or talks to BrandMeister and TGIF with your API key. Read the route
> before you call it, try it on a board you can reach physically, and keep a
> backup (`GET /manage/api/backup/classic`).

Writes use a double-submit CSRF check (`panel/csrf.go`). A `POST` is accepted
only when all of these hold:

1. it arrives over HTTPS with a valid login;
2. it carries exactly one `Origin` header equal to `https://<the Host header>`
   (for example `https://gospot.local:8788`);
3. it carries the cookie `__Host-gospot-csrf` (64 hex characters) and an
   `X-GoSpot-CSRF` header with the same value;
4. its `Content-Type` is what the route expects (`application/json`, the
   backup upload `application/zip`).

Otherwise it is `403` (token or origin) or `415` (type). The token is issued
by any management `GET` that returns a `csrf` field (the editors,
`/manage/api/power`, `/manage/api/links`, `/manage/api/backup/classic?csrf=1`,
...). The first one sets the cookie; later ones return the same value while
the cookie is sent back. Keep the cookie in a jar:

```sh
jar=$(mktemp)
token=$(curl -fsS --cacert gospot.pem -u "gospot:$GOSPOT_PASSWORD" -c "$jar" -b "$jar" \
  "https://$GOSPOT:8788/manage/api/power" | jq -r .csrf)
gs_write() {   # gs_write <path> <json>: one management write
  curl -sS --fail-with-body --cacert gospot.pem -u "gospot:$GOSPOT_PASSWORD" -b "$jar" \
    -H "Origin: https://$GOSPOT:8788" -H "X-GoSpot-CSRF: $token" \
    -H 'Content-Type: application/json' --data-binary "$2" "https://$GOSPOT:8788$1"
}
```

A write that changes nothing, useful to check the setup: ask the
Configuration page which sections it would show, without saving.

```sh
rev=$(gs_admin /manage/api/configure | jq -r .revision)
gs_write /manage/api/configure "{\"revision\":\"$rev\",\"form\":{},\"preview\":true}" | jq -r '.sections[].id'
```

```
hardware-info
control-software
mmdvmhost
general
dmr
firewall
adminpass
```

---

## 5. Status panel routes (`PANEL_PORT`)

From another machine use the same paths on the operator port, which proxies
them (section 6).

### `GET /api/dashboard`

The dashboard document every page polls (`panel/dashboard.go`). Rebuilt at
most every 500 ms however many clients poll. No parameters. `200`; `500` only
if encoding fails.

```json
{
  "Hostname": "gospot",
  "Callsign": "M1ABC",
  "Version": "0.7.0",
  "Release": "",
  "Controller": "mmdvmhost",
  "Modes": [{"label": "D-Star", "state": "off"}, {"label": "DMR", "state": "on"}],
  "Networks": [{"label": "D-Star Net", "state": "off"}, {"label": "DMR Net", "state": "on"}],
  "TRX": {"kind": "tx", "mode": "DMR", "label": "TX DMR Slot 2"},
  "TX": "435.000000 MHz",
  "RX": "435.000000 MHz",
  "Firmware": "HS_Hat:v1.6.1",
  "TCXO": "14.7456 MHz",
  "DStar": null,
  "DStarInfo": null,
  "DMR": {"ID": "1234567", "CC": "1", "TS1": false, "TS2": true, "Network": true, "Masters": ["BM 2341 United Ki.."]},
  "YSF": null, "P25": null, "NXDN": null, "M17": null, "POCSAG": null,
  "Heard": [
    {"time": "2026-11-27T23:34:01Z", "clock": "01:34:01 Nov 28th", "mode": "DMR Slot 2",
     "callsign": "M0ABC", "suffix": "", "target": "TG 2350", "source": "Net",
     "duration": null, "loss": null, "ber": null, "rssi": null, "live": true, "note": "",
     "name": "", "targetName": "UK Chat"}
  ],
  "Local": [],
  "HeardReady": true,
  "TimeZone": "EET",
  "Now": "2026-11-27T23:34:05.43Z",
  "Theme": {"Page": "edf0f5", "Content": "ffffff", "Banners": "dd4b39", "BannerText": "ffffff",
            "BannerDrop": "303030", "HeadDrop": "8b0000", "Text": "000000", "Even": "f7f7f7",
            "Odd": "d0d0d0", "BannerH1": "", "BannerExt": "", "Lookup": "RadioID"},
  "Monitor": {"Action": "restart", "Paused": false, "Down": []},
  "Profile": {"Name": "BM DMR 438.800", "AppliedAt": "2026-11-28T00:46:50Z", "Modified": false}
}
```

| Field | Meaning |
| --- | --- |
| `Hostname`, `Callsign` | `/etc/hostname`; ircDDBGateway `gatewayCallsign`, else MMDVMHost `[General] Callsign`, upper case |
| `Version`, `Release` | GoSpot build version; `Version` of `/etc/gospot-release` (`[GoSpot]`, or `[Pi-Star]` in a restored classic file) |
| `Controller` | `mmdvmhost`, `dstarrepeater` or `none` (no controller marker). With anything but `mmdvmhost`, `Modes`, `Networks` and the per-mode objects are `null` and `TRX` is empty |
| `Modes`, `Networks` | The Modes Enabled and Network Status cells in page order. `state`: `on` green, `fail` red (enabled but its daemon is not running), `warn` yellow (DMR: daemon runs, master login failed), `off` grey |
| `TRX` | The Trx cell. `kind`: `tx`, `rx`, `hang` (mode hang time after a call), `listening`, `offline` (MMDVMHost not running), `pocsag`; `mode` the mode, `label` the text shown |
| `TX`, `RX` | Frequencies as shown (`[Info]`, else `[Modem]` of MMDVMHost) |
| `Firmware`, `TCXO` | From the modem's protocol banner in the log; empty until seen |
| `DStar` | `{RPT1, RPT2, APRS, IRC}` when D-Star is enabled, else `null` |
| `DStarInfo` | The D-Star panels (`Network`, `Gateway`, `Links`, `CCS`, `CCSShow`, `StarNet`, `Heard`, `Local`) or `null` |
| `DMR` | `{ID, CC, TS1, TS2, Network, Masters}` when DMR is enabled; `Masters` are the enabled DMRGateway networks (or the MMDVMHost master) |
| `YSF`, `P25`, `NXDN`, `M17` | `{Code, Link}`: NAC/RAN/CAN and the link state (`Not Linked`, `Service Not Started` or the reflector/talkgroup); `null` when the network is off |
| `POCSAG` | `{TX, Master}` or `null` |
| `Heard` | Gateway Activity: up to 20 rows, one per callsign + mode + source, newest first |
| `Local` | Local RF Activity: up to 20 RF rows |
| `HeardReady` | `false` until the log follower has read the logs once |
| `TimeZone`, `Now` | The board's zone abbreviation and current time (UTC) |
| `Theme` | CSS Tool colours (hex without `#`) and lookup service |
| `Monitor` | Only when the network status monitor runs (`MONITOR_ENABLE=1`) and its state is fresh: `Action` (`restart`/`notify`), `Paused` (settling after a change), `Down` (modes reported down, same objects as [`/manage/api/monitor`](#get-manageapimonitor)) |
| `Profile` | Only after a configuration profile was applied (PROF-01): `Name`, `AppliedAt` (UTC) and `Modified` (`true` once a radio configuration file changed after the apply); see [Profiles](#profiles-get-post-manageapiprofiles-get-manageapiprofilesexport) |
| `PinnedProfiles` | Only when profiles are pinned: their names, pinned order (shown on `/kiosk`) |
| `NoModem` | Only `true`, while the active controller marker names no `[Modem] Hardware` (no Radio/Modem Type chosen; the admin page shows a banner, issue #31) |
| `Update` | Only after a successful update check of the GoSpot apt repository (`UPDATE_CHECK_ENABLE=1`, see [OPERATION.md section 11.1](OPERATION.md#111-the-update-notice)): `Packages` (`Name`, `Installed`, `Available`, `Newer`) for `gospot` and `gospot-radio`, and `Version`, only when one of them is older than the repository (the version the page headers show as `Update available`) |

Row fields (`Heard`, `Local`): `time` call start (UTC), `clock`, `mode`
(`DMR Slot 2`, `D-Star`, `YSF`, `P25`, `NXDN`, `M17`, `POCSAG`), `callsign`,
`suffix` (D-Star), `target` (`TG 91`, a callsign or reflector), `source`
(`RF` or `Net`), `duration` seconds, `loss` %, `ber` %, `rssi` dBm (numbers or
`null`; `null` while the call is in progress), `live` (`true` while on air),
`note` (`DMR Data`, `POCSAG Data`, `TOut` instead of metrics), `name` (from
`DMRIds.dat`) and `targetName` (from `TGList_*.txt`), `""` when unknown.

### `GET /api/last_heard.php`

The classic Pi-Star public API (`panel/legacy_heard.go`), kept at its
original path. `GET` and `HEAD`. Its rows come from the same log follower as
`/api/dashboard` (`RADIO_LOG_SOURCE`: daily files or journald).

Parameter `num_transmissions` (optional): how many rows, default and maximum
20. An invalid, empty, negative or repeated value returns `[]`.

| Status | When |
| --- | --- |
| `200` | Rows (possibly `[]`) |
| `400` | Unparseable query string; body `[]` |
| `503` | The log follower has not produced a list yet; body `[]`, `Retry-After: 30` |

```json
[
  {"time_utc": "2026-11-27 23:25:03", "mode": "DMR Slot 2", "callsign": "SP1ABC",
   "callsign_suffix": "", "target": "TG 260", "src": "Net", "duration": "4.1",
   "loss": "0%", "bit_error_rate": "0.1%", "rssi": ""}
]
```

All ten fields are strings, as in Pi-Star: `time_utc` (UTC), `mode`,
`callsign` (portable suffix such as `/P` removed), `callsign_suffix` (D-Star),
`target`, `src` (`RF`/`Net`), `duration` seconds, `loss`, `bit_error_rate`,
`rssi` (`S9+10dB (-83 dBm)` style, RF only); `""` when not known yet.

### `GET /api/status`

The status snapshot of the first GoSpot stages (`panel/status.go`), built
from the same inputs as `/api/dashboard`: the radio log follower
(`RADIO_LOG_SOURCE`), the process table and the MMDVMHost configuration.
Rebuilt at most once a second; always `200` JSON. The dashboard pages do not
use it. See [Stability](#10-stability).

```json
{"Node": "gospot",
 "Modem": {"State": "up", "Detail": "Модем ответил на запрос MMDVMHost.",
           "Source": "log: /var/log/gospot/MMDVM-*.log", "At": "2026-11-27T23:25:03Z"},
 "Master": {"State": "down", "Detail": "DMRGateway не запущен.", "Source": "process: DMRGateway",
            "At": "2026-11-27T23:55:13Z"},
 "Radio": {"Callsign": "M1ABC", "ID": "1234567", "RX": "435.000", "TX": "435.000", "Operation": "Simplex",
           "CC": "1", "Slots": "TS2", "Modes": ["DMR"]},
 "Heard": [{"At": "2026-11-27T23:34:01Z", "Source": "Net", "From": "M0ABC", "To": "TG 2350", "Slot": "2",
            "Duration": null, "BER": null, "Loss": null, "RSSI": null, "Mode": "DMR Slot 2", "Suffix": "", "Note": ""}],
 "HeardAvailable": true,
 "UpdatedAt": "2026-11-27T23:35:21Z"}
```

| Field | Meaning |
| --- | --- |
| `Node` | The board's host name |
| `Modem` | `State`: `down` when MMDVMHost is not running (`Source: process: MMDVMHost`); otherwise what MMDVMHost last logged about the modem since the panel started: `up` (the modem answered), `down` (an error or the modem closed), `unknown` (opening, or nothing logged yet). `Detail` is a Russian sentence, `At` when it was logged (or now) |
| `Master` | The DMR master login of the daemon that connects to the master, chosen as the `DMR Net` cell of `/api/dashboard` chooses it: DMRGateway when MMDVMHost's `[DMR Network]` points at the local gateway (`Type=Gateway`, or without `Type` the address `127.0.0.1`), otherwise MMDVMHost itself (`Type=Direct`). `State`: `unknown` when the panel cannot read the MMDVMHost configuration (`config: <CONF_MMDVMHOST>`); `off` when DMR or its network is disabled in the MMDVMHost configuration (`config: <CONF_MMDVMHOST>`); `down` when that daemon is not running (`process: DMRGateway` or `process: MMDVMHost`); `up` when its log confirms the master login; `down` when the login failed or the connection timed out; `unknown` with no login record in the log follower (the last one of today's and yesterday's log, or since boot in the journal, is read at start-up). `Detail` is a Russian sentence naming the daemon |
| `Source` | Where the state came from: `process: <name>`, `config: <path>`, `log: <GOSPOT_LOG_DIR>/<prefix>-*.log` (`MMDVM-*.log` or `DMRGateway-*.log`) or `journal: <unit>` |
| `Radio` | Display fields of the MMDVMHost configuration: `Callsign`, `ID`, `RX`, `TX` (MHz), `Operation` (`Simplex`/`Duplex`), `CC`, `Slots`, `Modes` |
| `Heard`, `HeardAvailable` | The raw last-heard rows (up to 100 calls of the last 24 hours, newest first) and whether the logs have been read |
| `UpdatedAt` | When the snapshot was built |

### `GET /` (status panel)

A minimal HTML status page (`panel/status.html`) from the same snapshot,
refreshing itself every 15 seconds. Any other path on this listener is `404`.

### `GET /metrics` (status panel)

Prometheus metrics (`panel/metrics.go`, MET-01), **off by default**: only with
`METRICS_ENABLE=1` in `gospot.conf`; with `0` the route does not exist
(`404`) and nothing is collected. `METRICS_LISTEN=panel` (the default) serves
it here on `PANEL_PORT`, at the panel's `PANEL_LISTEN_ADDRESS` (loopback by
default); `METRICS_LISTEN=<[IP]:port>` (for example `0.0.0.0:9101` for a
Prometheus on the LAN, or `127.0.0.1:9101`) serves it on a listener of its
own that has only `/metrics`, at that address, and the panel port then
answers `404`. The operator port never
serves or proxies it. No password; no secrets, addresses or callsigns in the
labels. `GET` and `HEAD`, `Content-Type: text/plain; version=0.0.4`; the
document is rebuilt at most once a second.

The families, in short (the full table, units, Prometheus and Grafana
set-up are in [OPERATION.md section 15](OPERATION.md#15-metrics-prometheus-and-grafana)):

| Family | What |
| --- | --- |
| `gospot_info{version,hostname,controller}`, `gospot_heard_ready` | Identity; the radio logs are readable |
| `gospot_update_available{package,installed,available}` | After a successful update check: 1 when the GoSpot apt repository has a newer version of the package |
| `gospot_cpu_temperature_celsius`, `gospot_load1/5/15`, `gospot_memory_*_bytes`, `gospot_root_disk_*_bytes`, `gospot_uptime_seconds` | Host health |
| `gospot_mode_enabled{mode}`, `gospot_network_state{mode}` | Modes Enabled; Network Status as 0 off, 1 ok, 2 amber, 3 red |
| `gospot_monitor_active`, `gospot_monitor_down{mode}`, `gospot_monitor_restarts{mode}` | The network status monitor |
| `gospot_calls_total{mode,source}`, `gospot_call_duration_seconds{mode,source}` (histogram), `gospot_call_last_*` | Calls since the panel started and the last call's BER, loss, RSSI, time |
| `gospot_unit_active{unit}`, `gospot_unit_restarts_total{unit}` | Radio units and systemd's `NRestarts` |

```
gospot_info{version="dev",hostname="gospot",controller="mmdvmhost"} 1
gospot_cpu_temperature_celsius 46
gospot_network_state{mode="DMR"} 3
gospot_monitor_down{mode="DMR"} 1
gospot_calls_total{mode="DMR",source="Net"} 0
```

(From the stand, trimmed: calls are counted only when they end after the panel started.)

---

## 6. Operator page routes (`OPERATOR_PORT`)

No login. Only `GET` and `HEAD`; any other method is `405` with
`Allow: GET, HEAD`. These paths match the whole request URI: a query string
the route does not define (`/api/dashboard?x=1`) falls through to the static
files and is `404`.

### `GET /api/dashboard`, `GET /api/status`, `GET /api/last_heard.php` (operator)

Proxies to the status panel on `127.0.0.1:PANEL_PORT` (3-second timeout,
1 MiB cap). The replies are those of section 5, checked for shape: the
dashboard and status must be JSON objects, the heard list a JSON array.
`/api/last_heard.php` is passed on only as is or with
`?num_transmissions=<1-3 digits>`.

| Status | When |
| --- | --- |
| `200` | The status panel's reply |
| `502` | The status panel is unreachable, answered non-`200` or with the wrong shape |
| `503` | `/api/last_heard.php` only: the panel's `503`, body `[]` |

### `GET /api/hoseline/groups`

The BrandMeister Hoseline player's talkgroups (`panel/hoseline.go`).

```json
{"groups": [91, 2350, 9990], "catalog": [[91, "Worldwide"], [2350, "UK Chat"]], "listeners": 0, "max": 3}
```

`groups`: the favourites (this hotspot's BrandMeister static and dynamic
talkgroups, when its master is BrandMeister, plus `HOSELINE_TALKGROUPS`);
`catalog`: every talkgroup 91–99999999 of `TGList_BM.txt` as `[id, name]`;
`listeners`/`max`: open player sessions and `HOSELINE_MAX_LISTENERS`.

### `GET /api/hoseline` (WebSocket)

Listen-only relay of one Hoseline talkgroup. A WebSocket upgrade with exactly
one parameter, `tg` (a favourite or a talkgroup of the catalog). The request
must carry an `Origin` equal to this listener's own origin
(`http://<board>:8789`), so it works from the dashboard page, not from other
sites.

| Status | When |
| --- | --- |
| `101` | Upgraded |
| `400` | Missing, extra or unknown `tg` |
| `403` | Wrong or missing `Origin` |
| `503` | `HOSELINE_MAX_LISTENERS` sessions open; `Retry-After: 30` |

Frames to the browser: text JSON events `{"type":"listening","tg":91}`,
`{"type":"start","source":2345001}` (DMR ID of the talker),
`{"type":"end"}`, `{"type":"error","message":"…"}`, and binary frames of
μ-law audio, 8 kHz. Internal: the format follows the player.

### `GET /health`

`200` `ok` (text) when the UI files are readable; `503` otherwise. For
watchdogs and load balancers.

### `GET /runtime.json` (operator)

`{"backend":"gospot-go","wizardPort":8788}`: tells the page the management
port. Internal.

### `GET /`, `GET /kiosk` and the UI files

`/` and `/kiosk` serve the single-page app (`index.html`); `/kiosk` is the
wall-screen view. Other paths serve its files (`.html .js .css .svg .png .ico
.woff2 .webp`, at most 16 MiB, no path outside the UI directory); anything
else is `404` — including `/metrics`, which only the status panel serves.

### Classic addresses: `/index.php`, `/mmdvmhost/lh.php`, `/kiosk/`, `/admin/{page}`

Old Pi-Star bookmarks get `302`:

| Path | Location |
| --- | --- |
| `/index.php`, `/mmdvmhost/lh.php`, `/mmdvmhost/localtx.php`, `/mmdvmhost/repeaterinfo.php` | `/` |
| `/kiosk/` | `/kiosk` |
| `/admin/`, `/admin/index.php` | `https://<host>:8788/manage/` |
| `/admin/configure.php` | `https://<host>:8788/manage/#configuration` |
| `/admin/expert/` | `https://<host>:8788/manage/#expert` |
| `/admin/live_modem_log.php` | `https://<host>:8788/manage/#logs` |
| `/admin/config_backup.php` | `https://<host>:8788/manage/#backup` |
| `/admin/sysinfo.php` | `https://<host>:8788/manage/#system` |
| `/admin/update.php` | `https://<host>:8788/manage/#update` (the operator page's `Update available` link) |
| `/admin/download_modem_log.php` | `https://<host>:8788/manage/api/livelog/download` (today's log of the controller, MMDVMHost or DStarRepeater, as the classic page) |

`<host>` is the name the request used, with `MANAGEMENT_PORT`.

---

## 7. Management: reading (`MANAGEMENT_PORT`)

All routes need HTTPS and the login (section 2). Unless stated, `GET` only.

### `GET /manage/api/system`

Host health (`panel/sysinfo.go`), cached 5 seconds across clients.

```json
{"at": "2026-11-27T23:34:59Z", "hostname": "gospot", "model": "Raspberry Pi 2 Model B Rev 1.1",
 "kernel": "6.12.47+rpt-rpi-v7", "uptimeSeconds": 14140, "loadAverage": [0.21, 0.18, 0.12],
 "cpuTempC": 47.2,
 "memory": {"totalBytes": 970506240, "usedBytes": 210694144, "availableBytes": 759812096},
 "swap": {"totalBytes": 536866816, "usedBytes": 0, "availableBytes": 536866816},
 "rootDisk": {"totalBytes": 15383740416, "usedBytes": 3114176512, "availableBytes": 11594887168},
 "services": [{"name": "MMDVMHost", "state": "active"}, {"name": "DMRGateway", "state": "active"}],
 "addresses": ["192.0.2.10"], "platform": "Raspberry Pi 2 Model B",
 "classicServices": [{"name": "MMDVMHost", "state": "running"}]}
```

Illustrative values for a Raspberry Pi 2, lists trimmed.

| Field | Meaning |
| --- | --- |
| `at` | When the values were read |
| `hostname`, `model`, `kernel` | Kernel host name, device-tree model, kernel release (`""` if unreadable) |
| `uptimeSeconds`, `loadAverage`, `cpuTempC` | `/proc/uptime`, 1/5/15-minute load, `thermal_zone0` in °C; `null` if unreadable |
| `memory`, `swap`, `rootDisk` | `totalBytes`, `usedBytes`, `availableBytes`; `null` if unreadable |
| `services` | systemd state of MMDVMHost, DMRGateway, GoSpot Panel, DStarRepeater, ircDDBGateway, TimeServer, GoSpot Watchdog, GoSpot Remote: `active`, `inactive`, `failed`, `activating`, `deactivating`, `reloading`, `not-found`, `masked` or `unknown` |
| `addresses` | Non-loopback, non-link-local addresses of the board |
| `platform` | First line of `platformDetect.sh` |
| `classicServices` | The classic Service Status row: process-based `running`/`stopped` |

### `GET /manage/api/monitor`

The network status monitor (`panel/monitor.go`, MON-01).

```json
{"enabled": true, "action": "restart", "interval": 10, "checkedAt": "2026-11-27T23:35:08Z",
 "modes": [
   {"mode": "D-Star", "state": "off", "down": false, "restarts": 0},
   {"mode": "DMR", "state": "fail", "down": true, "since": "2026-11-27T23:34:18Z", "process": "DMRGateway",
    "restarts": 1, "lastAction": "restarted DMRGateway", "lastAt": "2026-11-27T23:34:48Z"}
 ]}
```

`enabled` (`false` with `modes: []` when `MONITOR_ENABLE=0`), `action`
(`restart` or `notify`), `interval` seconds, `checkedAt`, `paused` (present
while checks are not counted: `settling until <time>`), and per entry of
MMDVMHost, D-Star, DMR, M17, NXDN, P25, YSF, POCSAG: `state` (the Network
Status colour: `on`, `warn`, `fail`, `off`), `down` (`MONITOR_FAIL_AFTER` bad
checks in a row), `since` (first bad check of this outage), `process` (the
gateway it restarts), `restarts` (within `MONITOR_RESTART_WINDOW`),
`lastAction` and `lastAt`. `MMDVMHost` is the controller itself (issue #30):
`fail` while an MMDVMHost mode is on, its unit is enabled, no calibration runs
and MMDVMHost does not; it then has `lastError`, MMDVMHost's last error line
(its unit's journal or today's MMDVM log, secrets masked).

### `GET /manage/api/dashboard`

The [dashboard document](#get-apidashboard) through the management port,
for the admin page. Same reply; `502` when the status panel is unavailable.

### `GET /manage/api/livelog/sources`

The Live Logs sources of `LOG_SOURCES` (`panel/livelog.go`). No query
parameters (`400` otherwise).

```json
{"default": "mmdvmhost", "today": "2026-11-27",
 "sources": [
   {"id": "mmdvmhost", "label": "MMDVMHost", "kind": "file", "available": true, "hasToday": true,
    "days": ["2026-11-27", "2026-11-26"], "running": true},
   {"id": "gospot-panel", "label": "gospot-panel", "kind": "unit", "available": true, "hasToday": true, "running": true},
   {"id": "update", "label": "Update", "kind": "path", "available": false, "hasToday": false, "reason": "no log file"}
 ]}
```

`default`: the source the classic page shows (MMDVMHost, or DStarRepeater
with that controller); `today`: the UTC date daily files use. Per source:
`id` (what you pass as `source`), `label`, `kind` (`file`: daily files in
`GOSPOT_LOG_DIR`; `unit`: a journald unit; `path`: one fixed file),
`available`, `hasToday`, `reason` (`no log files`, `no log today`,
`no log file`), `days` (file sources: up to 62 days with a file, newest
first), `running` (the service's state, when it names one), `logging` (file
sources, only when the program's configuration `CONF_<ID>` makes it write no
log GoSpot reads: `file logging is off ([Log] FileLevel=0)`,
`file logging is off (no [Log] FileLevel)`,
`logs outside the GoSpot log directory ([Log] FilePath)`; never a path).

### `GET /manage/api/livelog`

Reads a log incrementally. Each parameter at most once; any other parameter
is `400`.

| Parameter | Meaning |
| --- | --- |
| `source` | A source `id`. Without it: the classic page (today's controller log, from its current end) |
| `day` | `YYYY-MM-DD`, file sources only; not in the future, at most 400 days back |
| `offset` | Byte position from the previous reply (file and path sources) |
| `cursor` | Journal cursor from the previous reply (unit sources) |

First call without `offset`/`cursor`: a chosen file source returns its last
64 KiB from a line start, a unit source its last 200 entries, the classic page
nothing (only the end position). Then pass the returned `offset` or `cursor`
to get what was appended (at most 256 KiB per call; a file that shrank starts
again at 0).

```json
{"offset": 3036, "data": "M: 2026-11-27 23:45:16.000 Logged into the master successfully\n"}
```

```json
{"offset": 0, "data": "2026-11-27 23:34:03.120 gospot-panel[812]: …\n", "cursor": "s=4c1f…"}
```

`data` holds complete lines only; values that look like secrets (`Password=`,
`token:`, `Authorization: Bearer …`, `scheme://user:password@`) are replaced by
`<hidden>`. Journal lines are formatted `date time ident[pid]: message` (UTC).

| Status | When |
| --- | --- |
| `400` | Unknown source, bad day/offset/cursor, extra parameters |
| `404` | No file for an explicitly chosen past `day` |
| `410` | The journal cursor is no longer valid: start again without it |
| `503` | The file cannot be read, or two journal reads are already running |

### `GET /manage/api/livelog/download`

The same source as a file (`text/plain` attachment, secrets masked): the
whole file of the day (`GoSpot_<host>_<prefix>-<date>.log`), or the last 10000
journal entries of a unit (`<unit>-<date>.log`, at most 8 MiB). Parameters
`source` and `day`; `offset` and `cursor` are `400`. `404` when the file does
not exist.

### `GET /manage/api/hoseline/groups`, `GET /manage/api/hoseline`

The Hoseline player on the admin page: as
[on the operator port](#get-apihoselinegroups), with `Origin`
`https://<board>:8788` for the WebSocket.

### `GET /runtime.json` (management)

`{"operatorPort":8789}`, so admin pages can link to the operator page. Served
without login (it holds only the port).

### `GET /manage/`, `GET /manage`, `GET /manage/index.html`, `GET /manage/assets/{file}`

The admin single-page app (`/manage` redirects to `/manage/` with `301`) and
its bundle (`.js`, `.css`, `.png`). Any other path under `/manage/` is `404`.

### `GET /` (management), `GET POST /manage/api/config`

`GET /` on the management port redirects (`302`) to `/manage/`; other
methods are `405`. (The built-in HTML station form that used to answer there
is gone.)

`/manage/api/config` is the Station Settings page of the admin app
(`panel/wizard.go`, `#settings`). Internal. `GET` reads the station settings
through the root helper:

```json
{"config": {"callsign": "M1ABC", "radio_id": 1234567, "frequency": 435000000, "uart": "/dev/ttyAMA0",
            "claim": 1234567, "master": "192.0.2.41", "port": 62031},
 "csrf": "<64 hex characters>"}
```

`POST` takes JSON (at most 8 KiB) with the CSRF cookie, `X-GoSpot-CSRF` and
`Origin` like every other editor (section 4): `{"action": "apply"}` with
exactly `callsign`, `radio_id`, `frequency`, `uart`, `claim`, `master`,
`port` and `password` (an empty `password` keeps the current one), or
`{"action": "rollback"}` alone (restore the settings before the last apply).
It answers `204`. Errors: `400` bad or extra fields, `403` token or origin,
`413`, `415` not JSON, `502` helper failure, `503` busy.

---

## 8. Management: changing the board

> **Warning.** These routes write to the board. See [section 4](#4-writes-the-csrf-token)
> for the token; every example below assumes `gs_admin`, `gs_write`, `$jar` and `$token`
> from there. They are internal unless [Stability](#10-stability) says
> otherwise: the admin page is their only supported client.

### `GET POST /manage/api/configure`

The Configuration page (`panel/configure.go`, `panel/configure_page.go`).

`GET` returns the page as data:

```json
{"csrf": "…", "revision": "89d96d5f…",
 "sections": [{"id": "general", "title": "General Configuration", "apply": true,
   "rows": [{"cells": [
     {"header": true, "label": "Hostname", "tooltip": {"title": "Hostname", "body": "…"}},
     {"align": "left", "controls": [{"kind": "text", "name": "confHostname", "value": "gospot"}]}]}]}]}
```

A section has `id`, `title`, `rows`, `apply` (shows Apply Changes) and `form`
(a separate form such as `adminPassForm`). A cell has `header`, `colspan`,
`align`, `style`, `label`, `tooltip` and `controls`; a control has `kind`
(`text`, `password`, `select`, `radio`, `toggle`, `hidden`, `static`,
`button`), `name`, `value`, `text`, `options` (`[{value, label}]`) and
`attrs`. The control names are the form keys. `attrs.reveal: "1"` marks a
control whose value decides which sections or rows are shown (the mode
switches, the DMR Master): the page previews on change. `attrs.required: "1"`
with `defaultValue` and `hint` marks a field the page highlights while it is
empty or equal to `defaultValue` (Hotspot Security of a BrandMeister master,
issue #32).

`POST` body: `{"revision": "<from GET>", "form": {"<control name>": "<value>", …}, "preview": false}`.
Only the controls you send are considered; toggles are `ON`/`OFF`. With
`"preview": true` nothing is written and the reply is
`{"revision", "sections"}` as the changed mode switches, the chosen DMR
Master and the Controller Mode (Simplex/Duplex: the RX and TX rows) would
show them. With `"plan": true` nothing is written either: the reply is what
an Apply of the same form would write, `{"revision", "changes", "system",
"restart", "enable"}` (`changes` and `system` as in the Apply reply below,
secret values masked; `restart` whether it restarts the radio services;
`enable` the units it would enable at boot), or the `422` the Apply would get
(Quick Setup's summary, WIZ-01).
Otherwise the changes are validated, written atomically and the radio
services restarted:

```json
{"ok": true, "changed": ["dmrgateway", "mmdvmhost"], "restarted": ["dmrgateway.service", "mmdvmhost.service"],
 "enabled": ["mmdvmhost.service", "gospot-watchdog.service"],
 "changes": [{"file": "mmdvmhost", "section": "DMR", "key": "ColorCode", "from": "1", "to": "7"},
             {"file": "mmdvmhost", "section": "DMR Network", "key": "Password", "from": "••••", "to": "••••", "masked": true}],
 "system": ["modem_ini"]}
```

`enabled` is present when the Apply enabled units: one that leaves MMDVMHost
able to run (controller MMDVMHost, a Radio/Modem Type, a mode on) enables
`mmdvmhost.service` and `gospot-watchdog.service` if they are disabled (issue
#30). `changes` lists every key written, *was → now* (`from`/`to` `null`: the
key was missing / is removed), with password-like values masked (the profile
preview's rule), and `system` names the system settings changed, never their
values (issue #33; the page's summary card). `{"ok": true, "changed": [],
"restarted": [], "changes": [], "system": []}` when nothing differs. `GET`
adds `"pending": ["config"]` when the untouched main form would still write
something (a board without a controller marker, issue #28): the page then
offers its Apply although nothing was edited. `409` stale
revision, `422` invalid value (the message says which; also `Radio/Modem
Type: choose your modem first ...` for an Apply that would leave a mode on
with no modem type), `502` the configuration could not be read.

### Quick Setup: `GET /manage/api/setup`, `GET /manage/api/setup/modem`, `GET /manage/api/setup/radioid`

Read-only routes of the Quick Setup wizard (`panel/setup.go`, WIZ-01, the
admin page `#setup`). They never write a file or start a service: the wizard
writes through `/manage/api/configure` (and `/manage/api/wifi`,
`/manage/api/profiles`).

`GET /manage/api/setup` tells whether the board is set up:

```json
{"configured": false, "reasons": ["callsign", "modem"], "callsign": "M1ABC", "modem": "",
 "controller": "mmdvmhost", "factoryPassword": true, "factoryCallsigns": ["M1ABC", "NOCALL"], "revision": "89d96d5f…",
 "modemPorts": {"zumspotusb": "/dev/ttyACM0", "zumspotgpio": "/dev/ttyAMA0", "…": "…"}}
```

`reasons` (in wizard order): `callsign` — the Node Callsign is empty or one
of `SETUP_FACTORY_CALLSIGNS`; `modem` — no Radio/Modem Type in the controller
marker (or no marker). `configured` is `true` when there is none; the admin
page opens the wizard while it is `false`. `factoryPassword` is `true` while
the admin password is still the factory `raspberry` (the wizard then requires
a new one); it turns `false` as soon as this service has applied a new
Remote Access Password. `controller` is `mmdvmhost`, `dstarrepeater` or `""`;
`modemPorts` the serial port each Radio/Modem Type sets (the wizard shows it
with the choice); `revision` the configuration's current revision (for the next
`POST /manage/api/configure`, such as the wizard's password form after its
Apply).

`GET /manage/api/setup/modem` is the wizard's "Check modem": what MMDVMHost
last reported about the modem, from the status panel (as `gospot doctor`):

```json
{"running": true, "state": "up", "detail": "…", "firmware": "MMDVM_HS_Hat:v1.6.1", "tcxo": "14.7456 MHz", "controller": "mmdvmhost"}
```

`running` is `false` while MMDVMHost is not running (then `state` is `down`
and nothing is known about the modem: it is checked after the first Apply
starts MMDVMHost). `502` when the status panel does not answer.

`GET /manage/api/setup/radioid?id=<DMR ID>` looks the ID up in `DMRIds.dat`
(`GOSPOT_HOSTS_DIR`): `{"id": "2345678", "name": "Alice", "found": true,
"ready": true}`; `ready` is `false` when the file is missing. `400` for an ID
that is not 1–10 digits.

### `POST /manage/api/configure/factory-reset`

Every radio configuration back to the Pi-Star defaults, controller markers and
CSS override removed, Wi-Fi kept, radio services restarted. Body
`{"confirm": "RESET"}`; anything else is `422`. Reply
`{"ok": true, "output": ["…"]}`; `502` on helper failure.

### `GET POST /manage/api/services`, `GET POST /manage/api/protocols`

The DMR services editor and the protocol switches (`panel/services.go`).

```json
{"config": {"dmr": 1, "cc": 1, "network": 1, "ts1": 0, "ts2": 1, "gateway": 1, "master": "192.0.2.41",
            "port": 62031, "rules": ["2,91,2,91,1"], "revision": "57a6…"}, "csrf": "…"}
```

```json
{"config": {"modes": {"DMR": {"Enable": "1", "ColorCode": "1", "net.Enable": "1", "net.Slot2": "1"}},
            "revision": "c463…"}, "csrf": "…"}
```

`POST /manage/api/services` takes the `config` object back with changed
values (and its `revision`); `POST /manage/api/protocols` takes
`{"revision": "…", "changes": {"<mode>": {"<key>": "<value>"}}}` with keys from
the GET (`net.` = the mode's network section). `204` on success, `409` stale,
`422` invalid value, `502` helper failure, `503` busy.

### `GET POST /manage/api/power`

`GET` returns only a token: `{"offset": 0, "data": "", "csrf": "…"}`.
`POST {"action": "reboot"}` or `{"action": "shutdown"}` → `202`
`{"action": "reboot"}`; `400` unknown action, `502` the command failed.

```sh
gs_write /manage/api/power '{"action":"reboot"}'      # reboots the board
```

### `GET POST /manage/api/update`

`GET [?offset=N]`: the update log from byte `N` (default 0):
`{"offset": 1234, "data": "…", "running": false, "csrf": "…"}`.
`POST {"confirm": true}` starts `gospot-native-update.service` → `202`
`{"started": true}`; `400` without confirmation, `409` already running, `502`.

### `GET POST /manage/api/wifi`

The Wi-Fi page (`panel/wifi.go`). `GET`: `{"csrf", "revision", "backend"
(networkmanager|wpa_supplicant), "interface", "country", "countries", "networks":
[{"id", "ssid", "secured"}], "status": {"present", "up", "mac", "ip", "netmask",
"rxPackets", "rxBytes", "txPackets", "txBytes", "ssid", "bssid", "freq", "signal",
"bitrate", "txPower"}}`. No PSK is ever returned.

`POST` actions: `{"action": "save", "revision", "country", "networks": [{"id", "ssid", "psk"}]}`
(at most 32 networks; the list replaces the configured ones) →
`{"ok": true, "message", "note"}`; `{"action": "scan"}` →
`{"networks": [{"bssid", "freq", "signal", "security", "ssid"}]}`;
`{"action": "up"|"down"|"reset"}` for the adapter. `409` stale, `422`
refused, `502` helper failure. Saving or resetting can drop your own Wi-Fi
connection.

### `GET POST /manage/api/backup/classic`

`GET ?csrf=1` → `{"csrf": "…"}`. `GET` without it downloads the
configuration as a classic Pi-Star ZIP (`GoSpot_Config_<host>_<YYYY-Mon-DD>.zip`):

```sh
gs_admin /manage/api/backup/classic -o gospot-backup.zip
```

`POST` with `Content-Type: application/zip` and the archive as the body (at
most 256 KiB) restores it and restarts the services:
`{"ok": true, "output": ["…"]}` (`ok: false` with the reason when refused).
`413` too large, `415` wrong type, `502`.

### `GET POST /manage/api/calibration`

MMDVMCal session for the Calibration page (`panel/calibration.go`).
`GET [?offset=N]`: `{"csrf", "offset", "data", "running"}` (the session
output), plus `revision`, `rxFrequency`, `rxOffset` on the first call
(without `offset`). `POST`:

* `{"action": "start"}` → `202 {"started": true}`; `409` already running.
  It stops the radio for the duration of the session.
* `{"action": "cmd", "cmd": "<key>", "param": ""}` sends one MMDVMCal key
  (`q k b J j n f F`; `z` with `param` `25`, `50` or `100`; `e` with a
  frequency of 6–12 digits) → `{"ok": true}`; `409` not running.
* `{"action": "saveoffset", "param": "<-999999…999999>", "revision": "…"}`
  writes `RXOffset` (and `TXOffset` when present) to MMDVMHost →
  `{"ok": true, "revision", "rxOffset"}`; `409` stale, `422`.

### Profiles: `GET POST /manage/api/profiles`, `GET /manage/api/profiles/export`

Configuration profiles (`panel/profiles.go`, PROF-01): named sets of the
Configuration controls listed in `PROFILE_CONTROLS`, switched in one action.
Station settings and passwords are never part of a profile.

`GET /manage/api/profiles` lists them:

```json
{"csrf": "…", "limit": 32,
 "controls": ["MMDVMModeDMR", "MMDVMModeFUSION", "confFREQ", "dmrColorCode", "ysfStartupHost", "…"],
 "active": {"id": "3cc428bfe60dfe24", "name": "BM DMR 438.800", "appliedAt": "2026-11-28T00:46:50Z", "modified": false,
            "previous": {"id": "9a0be1c27d5e4f10", "name": "YSF 433.450"}},
 "profiles": [{"id": "9a0be1c27d5e4f10", "name": "YSF 433.450", "description": "",
               "created": "2026-11-28T00:40:02Z", "updated": "2026-11-28T00:40:02Z", "controls": 18, "modes": ["FUSION"],
               "frequency": "433.450000 MHz", "rx": "433.450000", "tx": "433.450000", "pinned": true},
              {"id": "3cc428bfe60dfe24", "name": "BM DMR 438.800", "description": "DMR, CC1",
               "created": "2026-11-28T00:45:10Z", "updated": "2026-11-28T00:45:10Z", "controls": 21, "modes": ["DMR"],
               "frequency": "438.800000 MHz", "rx": "438.800000", "tx": "438.800000", "pinned": false}]}
```

`active` is `null` before the first apply; `modified` is `true` once a radio
configuration file changed after it; `previous` (only while that profile
exists) is the profile active before it, for "Back to". The list is pinned
profiles first, then by name. `controls` in a profile is the number of stored
values; `modes` the mode switches it turns on (`DMR`, `FUSION`, …); `rx` and
`tx` the stored frequency in MHz (equal on a simplex profile; `frequency`
starts with `RX` on a duplex one); `pinned` the pin flag.

`POST /manage/api/profiles` takes `{"action": …}`:

* `{"action": "save", "name": "…", "description": "…"}` stores the values the
  Configuration page shows now for the listed controls (with `"form": {…}`,
  a Configuration form as `POST /manage/api/configure` takes it: the values
  that form would set, without applying it; a form the Apply would refuse
  gets the same `422`; Quick Setup's new profile, WIZ-01) →
  `{"ok": true, "profile": {<summary as above>}}`. Name 1–40 printable
  characters, unique without case; description up to 200; at most 32
  profiles.
* `{"action": "rename", "id": "…", "name": "…", "description": "…"}` →
  `{"ok": true, "profile": {…}}`.
* `{"action": "delete", "id": "…"}` → `{"ok": true}`; the radio settings are
  not changed.
* `{"action": "preview", "id": "…"}` plans the profile without writing:

  ```json
  {"revision": "89d96d5f…", "restart": true, "system": [], "skipped": [],
   "controls": [{"control": "confFREQ", "from": "438.800000", "to": "433.450000"},
                {"control": "MMDVMModeFUSION", "from": "OFF", "to": "ON"}],
   "changes": [{"file": "mmdvmhost", "section": "Info", "key": "RXFrequency", "from": "438800000", "to": "433450000"},
               {"file": "mmdvmhost", "section": "System Fusion", "key": "Enable", "from": "0", "to": "1"}]}
  ```

  `changes` are the file keys the apply would write (`from` `null`: the key
  is new; `to` `null`: removed); keys that look like passwords, passphrases,
  PSKs, secrets, tokens or keys have `masked: true` and `••••` as values.
  `skipped` lists profile controls the page would not show (RX/TX on a simplex
  modem, a section whose mode the profile switches off).
* `{"action": "apply", "id": "…", "revision": "<from preview>"}` writes the
  same plan through the Configuration helper (atomic, services restarted,
  rolled back on failure) and records the profile as active →
  `{"ok": true, "profile": "<name>", "changed": ["mmdvmhost", …], "restarted": ["mmdvmhost.service", …], "changes": […], "system": […]}`
  (`changes`/`system` as in the Configuration Apply, masked; `enabled` when
  units were enabled; issue #33);
  `changed` is empty when the profile already matches. `409` when the
  configuration changed since the preview, `422` with the helper's reason
  (`operation failed; previous settings restored`).
* `{"action": "import", "profile": {"gospotProfile": 1, "name": "…", "description": "…", "values": {"<control>": "<value>"}}}`
  stores an exported profile as a new one → `{"ok": true, "profile": {…}}`.
* `{"action": "pin", "id": "…", "pinned": true|false}` sets the pin flag
  (stored in the profile; values and `updated` unchanged) and republishes the
  pinned names for the status panel → `{"ok": true, "profile": {…}}`; `400`
  without `pinned`.
* `{"action": "duplicate", "id": "…", "name": "…"}` stores a copy (same
  values and description, not pinned) under a new name →
  `{"ok": true, "profile": {…}}`.
* `{"action": "capture", "id": "…"}` shows, without writing, what `update`
  would store: the values the Configuration page shows now against the
  profile's →
  `{"revision": "89d96d5f…", "controls": [{"control": "dmrColorCode", "from": "1", "to": "2"}]}`
  (`from` the profile, `to` now; `(not stored)` for a missing side).
* `{"action": "update", "id": "…", "revision": "<from capture>"}` replaces
  the profile's values with the current ones (as `save` takes them); for the
  active profile the record takes the current stamp, so `modified` is `false`
  again. The radio is not changed → `{"ok": true, "profile": {…}, "changed": <rows of capture>}`;
  `409` when the configuration changed since `capture`.

Codes: `400` unknown action or field, `403` CSRF, `404` unknown id, `415` not
JSON, `422` invalid name, description or value, a control not in
`PROFILE_CONTROLS`, a duplicate name or the limit reached, `500` storage
failure, `502` the configuration could not be read.

`GET /manage/api/profiles/export?id=<id>` downloads one profile as
`GoSpot_Profile_<name>.json`, the format `import` takes:

```sh
gs_admin '/manage/api/profiles/export?id=3cc428bfe60dfe24' -o profile.json
jq -c '{action: "import", profile: (. + {name: "BM DMR copy"})}' profile.json > import.json
gs_write /manage/api/profiles "$(cat import.json)" | jq -r .profile.name
```

```
BM DMR copy
```

The export holds `gospotProfile` (`1`), `name`, `description` and `values`
(control name → value, no password).

### BrandMeister: `GET /manage/api/bm/peer`, `GET /manage/api/bm/profile`, `GET /manage/api/bm/talkgroup`, `POST /manage/api/bm/key`, `POST /manage/api/bm/subscription`

The BrandMeister page (`panel/brandmeister.go`, BM-01). The BrandMeister API
is `BM_API_URL`; the profile is read without a key, changes send the key of
`BM_API_KEY_FILE`, which is never returned.

`GET /manage/api/bm/peer`:

```json
{"csrf": "…", "revision": "89d9…", "hasKey": false,
 "peer": {"id": 234123401, "simplex": true, "bm": true, "master": "BM 2341 United Kingdom",
          "field": "dmrMasterHost1", "selected": "192.0.2.41,passw0rd,62031,BM_2341_United_Kingdom",
          "masters": [{"value": "192.0.2.41,passw0rd,62031,BM_2341_United_Kingdom",
                       "name": "BM_2341_United_Kingdom", "address": "192.0.2.41"}]}}
```

`peer` is `null` with an `error` when DMR is off or no DMR ID is set. `id`:
the peer (hotspot) ID; `simplex`: slot 0 only; `bm`: the current master is a
BrandMeister master of `DMR_Hosts.txt`; `master`: its name or address;
`field`/`selected`/`masters`: the Configuration control that holds the master,
its value and the BrandMeister choices (save one through
`POST /manage/api/configure`).

`GET /manage/api/bm/profile`: the peer's subscriptions from BrandMeister.

```json
{"id": 234123401, "static": [{"slot": 0, "talkgroup": 91}], "dynamic": [{"slot": 0, "talkgroup": 9990}]}
```

`409` when DMR is off or the master is not BrandMeister; `502` with the
BrandMeister status when the API fails.

`GET /manage/api/bm/talkgroup`: `TGList_BM.txt` as `[[91, "World-wide"], …]`.

`POST /manage/api/bm/key {"key": "<BrandMeister API v2 key>"}` stores the key
→ `204`; `400` not a v2 key, `422` the file could not be written.

`POST /manage/api/bm/subscription {"peer": 234123401, "slot": 0, "group": 2341, "action": "add"|"delete"}`
adds or removes a static talkgroup → `204`; `400` bad values, `409` peer
changed, master not BrandMeister or slot not available (simplex: slot 0,
duplex: 1 or 2), `422` no key saved, `502` BrandMeister refused (the message
names the HTTP status; `401`/`403` mean the key).

### Link managers: `GET POST /manage/api/links`, `POST /manage/api/links/bm`, `GET POST /manage/api/links/tgif`, `GET POST /manage/api/links/dstar`, `GET /manage/api/links/dstar/keeper`

The classic link managers of the admin page (`panel/links.go`,
`panel/tgif.go`, `panel/dstar_links.go`). Gateways are driven over their UDP
remote-command port; replies are `{"output": "<gateway or API answer>"}`.

`GET /manage/api/links`:

```json
{"csrf": "…",
 "bm": {"master": "BM 2341 United Kingdom", "id": "234123401", "static": ["TG91"], "dynamic": ["TG9990"],
        "manager": false, "simplex": true},
 "tgif": null,
 "managers": [{"mode": "YSF", "selected": "none", "options": [{"value": "none", "label": "None"}]}]}
```

`bm` (only with a BrandMeister master): talkgroups as `TG<n>(<slot>)` or
`TG<n>` (simplex), `null` when there are none; `manager` a v2 key is saved;
`error` when the BrandMeister API failed. `tgif`: `{id, static}` (which TGIF
panel applies). `managers`: YSF, P25, NXDN, M17 link managers whose network
and remote commands are enabled, with `selected`, `room` (M17) and `options`;
`null` when none.

* `POST /manage/api/links {"mode": "YSF", "action": "link"|"unlink", "target": "<option value>", "room": "<M17 A-K>"}`
  → `{"output": "…"}`; `400` unknown mode or target.
* `POST /manage/api/links/bm {"action": "add"|"delete"|"drop-dynamic"|"drop-qso", "tg": "91", "slot": "1"|"2"}`
  → `{"output": "BrandMeister APIv2: OK"}` (or `No Response`); `409` no
  BrandMeister master or no key, `400`.
* `GET /manage/api/links/tgif` → `{"id", "static": ["…"], "dynamic": ["…"], "staticState": "ok"|"unavailable",
  "dynamicState": "ok"|"unavailable"|"denied", "errors": []}`; `409` when the
  TGIF manager does not apply. `POST {"kind": "static"|"dynamic"|"legacy", "action": "ADD"|"DEL"|"LINK"|"UNLINK", "tg", "slot"}`
  → `{"output": "…"}`; `409`, `422` bad talkgroup or slot.
* `GET /manage/api/links/dstar` → `{"csrf", "available", "remote", "modules", "reflectors", "defaultName",
  "defaultLetter", "keeper"}`; `POST {"action": "LINK"|"UNLINK", "module", "refName", "letter", "custom"}`
  → `{"output": "…"}` from `remotecontrold`; `400`, `409` manager or remote
  control not enabled, `422` unknown module or reflector, `502`.
* `GET /manage/api/links/dstar/keeper` downloads the GoSpot-Keeper logbook;
  `404` when there is none.

### Expert: Quick Edit `GET POST /manage/api/expert/{file}`

Every section of one radio configuration file as key/value pairs
(`panel/expert.go`). `{file}` is one of:

| Route | File |
| --- | --- |
| `/manage/api/expert/mmdvmhost` | MMDVMHost |
| `/manage/api/expert/dmrgateway` | DMRGateway |
| `/manage/api/expert/ysfgateway` | YSFGateway |
| `/manage/api/expert/p25gateway` | P25Gateway |
| `/manage/api/expert/nxdngateway` | NXDNGateway |
| `/manage/api/expert/dapnetgateway` | DAPNETGateway |
| `/manage/api/expert/ircddbgateway` | ircDDBGateway (flat file) |
| `/manage/api/expert/dstarrepeater` | DStarRepeater (flat file) |
| `/manage/api/expert/timeserver` | TimeServer (flat file) |
| `/manage/api/expert/starnetserver` | StarNetServer (flat file) |

`GET` → `{"csrf", "revision", "file", "sections": [{"name": "General", "keys": [["Callsign", "M1ABC"], …]}]}`
(flat files: one section named after the file); `404` when not installed.
`POST {"revision", "values": {"<section>": {"<key>": "<value>"}}}` writes
the changed keys with the classic rules and restarts that service →
`{"ok": true, "changed": ["mmdvmhost"], "restarted": ["mmdvmhost.service"], "changes": […], "system": []}`
(`changes` as in the Configuration Apply, password-like values masked; empty
lists when nothing changed; issue #33); `409` stale, `422`.

### Expert: Full Edit `GET POST /manage/api/expert/full/{file}`

The whole file as text. `{file}`:

| Route | File |
| --- | --- |
| `/manage/api/expert/full/dmrgateway` | DMRGateway |
| `/manage/api/expert/full/gospot-remote` | GoSpot Remote |
| `/manage/api/expert/full/wpaconfig` | `wpa_supplicant.conf` |
| `/manage/api/expert/full/cron` | crontab |
| `/manage/api/expert/full/rssidat` | `RSSI.dat` |

`GET` → `{"csrf", "exists", "revision", "text"}`. `POST {"revision", "text"}`
→ `{"ok": true, "restarted": ["mmdvmhost.service", "dmrgateway.service"]}`
(the units restarted after the save, issue #33), or for cron `{"ok": false, "blocked": [...]}` when lines are
refused; `409` stale, `422`.

### Expert tools: `/manage/api/expert/keys`, `/manage/api/expert/css`, `/manage/api/expert/fw`, `/manage/api/expert/ssh`, `/manage/api/expert/jitter`

* `GET /manage/api/expert/keys` → `{"csrf", "targets": [{"id": "bm"|"dapnet"|"tgif", "title",
  "sections": [["key", [["apikey", "…"]]]]}]}`. **The reply contains the stored
  API keys and DAPNET credentials in clear text.** `POST {"target", "values": {"<section>": {"<key>": "<value>"}}}`
  → `{"ok": true}`; `422`.
* `GET /manage/api/expert/css` → `{"csrf", "revision", "exists", "sections": [{"name", "keys"}]}`.
  `POST {"revision", "action": "save", "values"}` or
  `{"revision", "action": "reset", "confirm": "RESET"}` → `{"ok": true}`;
  `409`, `422`, `400`.
* `GET /manage/api/expert/fw [?offset=N]` → `{"csrf", "options": [{"value", "label"}], "running", "offset", "data"}`
  (modem types and the flash log); `502` when the modem helper fails.
  `POST {"modem": "<option value>"}` **flashes the modem firmware** → `202 {"started": true}`;
  `400` unknown type, `409` already running.
* `GET /manage/api/expert/ssh` → `{"port": 4200}`: the shellinabox port, `0`
  when not configured.
* `GET /manage/api/expert/jitter [?offset=N]` → `{"csrf", "running", "offset", "data"}`.
  `POST {"group": ""|"brandmeister"|"dmrplus"|"hblink"}` starts the jitter test
  → `202 {"target": "BM"}`; `409` running, `400`.

---

## 9. Recipes

Set up `gs_op`, `gs_admin` (section 2) first. The outputs are from the isolated stand
(fixture callsigns, no radio).

**All mode states in one line.**

```sh
gs_op /api/dashboard | jq -r '[.Modes[]? | "\(.label)=\(.state)"] | join(" ")'
gs_op /api/dashboard | jq -r '[.Networks[]? | select(.state != "off") | "\(.label)=\(.state)"] | join(" ")'
```

```
D-Star=off DMR=on M17=off NXDN=off P25=off YSF=off DMR XMode=off YSF XMode=off FM=off POCSAG=off
DMR Net=fail
```

**Who is on the air now.**

```sh
gs_op /api/dashboard | jq -r '.TRX.label as $t | [.Heard[] | select(.live)] |
  if length == 0 then $t else .[] | "\($t): \(.callsign) \(.name) -> \(.target) \(.targetName) (\(.source))" end'
```

```
TX DMR Slot 2: M0ABC  -> TG 2350 UK Chat (Net)
```

**The last 10 callsigns.** The classic API, stable since Pi-Star:

```sh
gs_op '/api/last_heard.php?num_transmissions=10' | jq -r '.[] | [.time_utc, .callsign, .target, .src] | @tsv'
```

```
2026-11-27 23:45:14	M0ABC	TG 2350	Net
2026-11-27 23:36:16	SP1ABC	TG 260	Net
2026-11-27 23:35:16	OE1ABC	TG 232	Net
```

With names and local time, from the dashboard document:

```sh
gs_op /api/dashboard | jq -r '.Heard[:10][] | [.clock, .callsign, .name, .target, .targetName, .source] | @tsv'
```

**CPU temperature and load** (management, password needed).

```sh
gs_admin /manage/api/system | jq -r '"CPU \(.cpuTempC // "n/a") °C, load \(.loadAverage // [] | map(tostring) | join(" "))"'
```

```
CPU 39 °C, load 1.46 1.12 0.97
```

**The modes the monitor reports down.**

```sh
gs_admin /manage/api/monitor | jq -r 'if .enabled then (.modes[] | select(.down) |
  "\(.mode) down since \(.since): \(.process) (\(.lastAction // "-"))") else "monitor off" end'
gs_op /api/dashboard | jq -r '.Monitor.Down[]?.mode'      # the same list, no password
```

```
DMR down since 2026-11-27T23:45:30.753290036Z: DMRGateway (reported (MONITOR_ACTION=notify))
DMR
```

**The tail of a chosen service log.** List the source ids, read the last
64 KiB of one, then follow it:

```sh
gs_admin /manage/api/livelog/sources | jq -r '.sources[] | select(.available) | [.id, .label, .kind] | @tsv'
src=dmrgateway
gs_admin "/manage/api/livelog?source=$src" | jq -j .data
off=$(gs_admin "/manage/api/livelog?source=$src" | jq .offset)
while sleep 2; do
  r=$(gs_admin "/manage/api/livelog?source=$src&offset=$off") && jq -j .data <<<"$r" && off=$(jq .offset <<<"$r")
done
```

```
mmdvmhost	MMDVMHost	file
dmrgateway	DMRGateway	file
gospot-panel	gospot-panel	unit
M: 2026-11-27 23:45:16.000 Logged into the master successfully
M: 2026-11-27 23:45:16.000 DMR, password=<hidden> token: <hidden>
M: 2026-11-27 23:45:49.000 appended line
```

The last line arrived while the loop was following the file.

For a `unit` source follow with `&cursor=<.cursor>` instead of `offset`.

**The current BrandMeister subscriptions**, with talkgroup names:

```sh
names=$(gs_admin /manage/api/bm/talkgroup)
gs_admin /manage/api/bm/profile | jq -r --argjson names "$names" '
  ($names | map({key: (.[0] | tostring), value: .[1]}) | from_entries) as $n |
  (.static[] | "static  TS\(.slot) TG\(.talkgroup) \($n[.talkgroup | tostring] // "")"),
  (.dynamic[] | "dynamic TS\(.slot) TG\(.talkgroup) \($n[.talkgroup | tostring] // "")")'
```

```
static  TS0 TG91 World-wide
dynamic TS0 TG9990 Parrot
```

The admin page's BrandMeister Manager reads the same through
`/manage/api/links` (no configuration helper involved):

```sh
gs_admin /manage/api/links | jq -r '.bm // empty | "\(.master) (\(.id)): static \(.static // [] | join(" ")); dynamic \(.dynamic // [] | join(" "))"'
```

```
BM 2341 United Kingdom (234123401): static TG91; dynamic TG9990
```

**What is not well, from the metrics** (`METRICS_ENABLE=1`; no password, from
the board itself, or from where `PANEL_LISTEN_ADDRESS` or `METRICS_LISTEN`
lets you reach it):

```sh
curl -fsS http://$GOSPOT:8787/metrics | grep -E '^gospot_(network_state|monitor_down)\{' | grep -v ' 0$'
```

```
gospot_network_state{mode="DMR"} 3
gospot_monitor_down{mode="DMR"} 1
```

`3` is a red Network Status cell, `2` amber; the second line says the monitor
reports DMR down. For Prometheus and Grafana see
[OPERATION.md section 15](OPERATION.md#15-metrics-prometheus-and-grafana).

---

## 10. Stability

**Public** routes are for scripts and monitoring. Their paths, methods and
the meaning of the documented fields change only with an entry in
[Changes](#12-changes); new fields may appear at any time, so ignore fields
you do not know.

| Route | Listener |
| --- | --- |
| `GET /api/dashboard` | status panel, operator page (and `/manage/api/dashboard`) |
| `GET /api/last_heard.php` | status panel, operator page |
| `GET /api/hoseline/groups` | operator page, management |
| `GET /health` | operator page |
| `GET /manage/api/system` | management |
| `GET /manage/api/monitor` | management |
| `GET /manage/api/livelog/sources`, `GET /manage/api/livelog`, `GET /manage/api/livelog/download` | management |
| `GET /manage/api/bm/profile`, `GET /manage/api/bm/talkgroup` | management |
| `GET /manage/api/backup/classic` (download) | management |
| `GET /manage/api/profiles/export` (the `gospotProfile: 1` file format) | management |

`GET /metrics` (status panel, when enabled) is public too: metric names,
labels and the meaning of values change only with an entry in Changes; new
series may appear.

**Legacy**, kept for compatibility: `GET /api/status` and `GET /` of the
status panel. They work and are built from the same inputs as the dashboard,
but no page uses them; use `/api/dashboard` (or `/metrics`) in new scripts.

**Internal**: everything else, in particular every `POST`, the editors'
`GET` replies (their shape follows the admin page), `/runtime.json`, the
Hoseline WebSocket, the Station Settings API (`/manage/api/config`), the
profile list and actions (`GET POST /manage/api/profiles`) and the UI files. They work and are documented so you can see what the admin page
does, but they change with the admin page without notice. A script that
writes should do what the page does: read, send back the `revision`, check
the status code.

## 11. How this document is checked

* `panel/api_doc_test.go` (part of `go test ./...` in `panel/`, run by CI)
  reads the route patterns, the dispatch `switch` cases, the path comparisons,
  the redirect tables and the Expert file lists from `panel/*.go`, and fails if
  this document or [API.ru.md](API.ru.md) does not name one of them in a code
  span. It also fails when the two documents' route headings differ, or when a
  heading names a path the code no longer serves. When you add a route,
  document it here and in the Russian copy in the same change.
* The examples were run with `curl` and `jq` against the status panel,
  operator page and management listeners started from this tree with a fixture
  `gospot.conf`, and against the isolated stand
  `dashboard/qa/real-write/run.sh --preview --bm` (real Go server, root helpers
  and a local BrandMeister API, no radio); `/metrics` with `METRICS_ENABLE=1`
  on the first. Values such as addresses and IDs in the samples are fixtures.

## 12. Changes

* 2026-11-28 — first version (API-01), describing release 0.7.0 with the
  BrandMeister page (BM-01).
* 2026-11-29 — Update notice: `/api/dashboard` gains `Update`, `/metrics`
  gains `gospot_update_available`, and the operator port redirects
  `/admin/update.php` to the Update page.
* 2026-11-28 — MET-01: `GET /metrics` on the status panel or `METRICS_LISTEN`
  with `METRICS_ENABLE=1` (default off, `404`); the operator port's
  `/metrics` counter is gone (`404`). `/api/status`, `/` and
  `/api/last_heard.php` are built from the shared inputs: `Source` reads
  `log: …`, `journal: …` or `process: …`, the modem state can be `down`, and
  `/api/status` no longer answers `503` before a first snapshot.
* 2026-11-28 — PROF-01: configuration profiles — `GET POST /manage/api/profiles`
  (list, `save`, `rename`, `delete`, `preview`, `apply`, `import`) and
  `GET /manage/api/profiles/export`; `/api/dashboard` gains the `Profile`
  field (`Name`, `AppliedAt`, `Modified`).
* 2026-11-28 — #17: the status panel listens on `PANEL_LISTEN_ADDRESS`
  (`127.0.0.1` by default, also after an upgrade) instead of every
  interface; `METRICS_LISTEN=panel` follows it. #18:
  `/admin/download_modem_log.php` redirects to `/manage/api/livelog/download`.
* 2026-11-28 — #19: `GET /manage/api/log` and `GET /manage/api/log/download`
  (the journald event summary of the removed workspace log page) are gone;
  use `/manage/api/livelog`. The HTML station form at `/` on the management
  port is gone (`/` redirects to `/manage/`); `POST /manage/api/config` takes
  JSON with the `X-GoSpot-CSRF` header and answers `204` instead of the form
  `POST /` with a `csrf` field and `303`.
* 2026-11-28 — WIZ-01 Quick Setup: `GET /manage/api/setup`,
  `GET /manage/api/setup/modem`, `GET /manage/api/setup/radioid`;
  `POST /manage/api/configure` takes `"plan": true` (what an Apply would
  write, nothing written); `trxMode` is a previewed control (`attrs.reveal`);
  `save` in `POST /manage/api/profiles` takes an optional `form`.
* 2026-11-28 — PROF-01 page redesign: `POST /manage/api/profiles` gains
  `pin`, `duplicate`, `capture` and `update`; the list gives `rx`, `tx` and
  `pinned` per profile (pinned first) and `active.previous`;
  `/api/dashboard` gains `PinnedProfiles`. The export format is unchanged.
