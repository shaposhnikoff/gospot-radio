<p align="center">
  <img src="docs/brand/icon.svg" alt="GoSpot logo" width="128" height="128">
</p>

<h1 align="center">GoSpot</h1>

<p align="center">
  <b>A digital-voice hotspot dashboard and radio stack for the Raspberry Pi —<br>
  Pi-Star compatible on disk, PHP-free in operation.</b>
</p>

<p align="center">
  <a href="https://github.com/shaposhnikoff/gospot-radio/actions/workflows/deb-release.yml"><img src="https://img.shields.io/github/actions/workflow/status/shaposhnikoff/gospot-radio/deb-release.yml?branch=main&amp;label=build" alt="Build status"></a>
  <a href="https://github.com/shaposhnikoff/gospot-radio/releases/latest"><img src="https://img.shields.io/github/v/release/shaposhnikoff/gospot-radio?label=release" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPL--2.0--or--later-blue" alt="License: GPL-2.0-or-later"></a>
  <a href="docs/INSTALL.md"><img src="https://img.shields.io/badge/platform-Raspberry%20Pi%20%C2%B7%20armhf%20%C2%B7%20Debian%20bookworm%2Ftrixie-c51a4a" alt="Platform: Raspberry Pi, armhf, Debian bookworm/trixie"></a>
  <a href="https://shaposhnikoff.github.io/gospot-repo/"><img src="https://img.shields.io/website?url=https%3A%2F%2Fshaposhnikoff.github.io%2Fgospot-repo%2F&amp;label=apt%20repo" alt="apt repository"></a>
  <a href="https://github.com/shaposhnikoff/gospot-radio/discussions"><img src="https://img.shields.io/github/discussions/shaposhnikoff/gospot-radio?label=discussions" alt="Discussions"></a>
</p>

<p align="center">
  <b>EN</b> | <a href="README.ru.md">RU</a> | <a href="README.ua.md">UA</a>
  &nbsp;·&nbsp; <a href="docs/INSTALL.md">Install</a>
  &nbsp;·&nbsp; <a href="https://github.com/shaposhnikoff/gospot-radio/wiki">Wiki</a>
  &nbsp;·&nbsp; <a href="https://github.com/shaposhnikoff/gospot-radio/discussions">Discussions</a>
  &nbsp;·&nbsp; <a href="https://github.com/shaposhnikoff/gospot-radio/releases">Releases</a>
  &nbsp;·&nbsp; <a href="CHANGELOG.md">Changelog</a>
  &nbsp;·&nbsp; <a href="https://www.youtube.com/watch?v=z1854eLqS9U">Video</a>
</p>

![GoSpot operator dashboard on a live board](docs/screenshots/dashboard.png)

<p align="center">
  <a href="https://www.youtube.com/watch?v=z1854eLqS9U"><img src="https://img.youtube.com/vi/z1854eLqS9U/maxresdefault.jpg" alt="GoSpot video overview on YouTube" width="560"></a><br>
  <sub>▶ <a href="https://www.youtube.com/watch?v=z1854eLqS9U">3-minute video overview</a>: operator panel, /kiosk, administration, profiles, the <code>gospot</code> CLI, install</sub>
</p>

## Why GoSpot

- **Fast and light.** One Go binary serves the operator panel, the
  administration and the API; the UI is a pre-built Svelte bundle. No PHP,
  no PHP-FPM, no nginx — nothing to interpret on every page load.
- **Pi-Star compatible.** The same radio configuration files in the same
  places, so an existing setup keeps working, and a classic backup restores.
- **Safe writes.** Every change is validated, checked against the form
  revision and rolled back if the service does not come back.
- **Debian-native.** Two packages from a signed
  [apt repository](https://shaposhnikoff.github.io/gospot-repo/) for Bookworm
  and Trixie, upgrades with `apt`, and a ready Raspberry Pi OS Trixie image
  attached to every release.
- **Scriptable.** The `gospot` command line does what the pages do, with
  `--json`, on top of a documented [HTTP API](docs/API.md).
- **Tested.** Unit tests, 20 browser scenarios against the real backend, 85
  offline checks of the image and 24 checks of the booted system.

## Contents

- [Status](#status) · [Changelog](CHANGELOG.md)
- [What GoSpot is](#what-gospot-is) · [What GoSpot is not](#what-gospot-is-not)
  · [Pi-Star compatibility](#pi-star-compatibility)
- [What works today](#what-works-today) · [Hardware and OS support](#hardware-and-os-support)
  · [Quick start](#quick-start)
- [Repository layout](#repository-layout) · [Verification](#verification)
- [Support and contributing](#support-and-contributing) ·
  [Licence and attribution](#licence-and-attribution) · [Planned](#planned)
  · [GoSpot family](#gospot-family)

## Status

- **Latest version:** GoSpot 0.12.7 (2026-11-28),
  <https://github.com/shaposhnikoff/gospot-radio/releases/latest>. Every
  version is a release `v<major>.<minor>.<patch>` with both packages,
  `SHA256SUMS` and English and Russian notes; what changed in each one is in
  the [changelog](CHANGELOG.md), including what is merged on `main` but not
  released yet.
- **OS image:** CI builds a Raspberry Pi OS Lite Trixie armhf image from each
  release's own packages, checks it (87 offline checks, 24 checks of the
  booted system) and attaches it to the release, since 0.12.3:
  `gospot-trixie-armhf-<version>.img.xz` under *Assets* of the
  [latest release](https://github.com/shaposhnikoff/gospot-radio/releases/latest).
- **apt repository:** both packages in the suites `bookworm` and `trixie`;
  a board follows new releases with `apt upgrade` or the **Update** page.
- **Radio programs:** built from pinned upstream sources (`RADIO_SRC_*` in
  [`gospot.conf`](dashboard/gospot.conf)) since 0.12.7, at the revisions the
  earlier builds came from, so configuration formats and log lines are
  unchanged. The default radio configurations are the upstream ones of each
  program at those revisions with a short GoSpot overlay
  ([`radio/defaults`](radio/defaults),
  [#35](https://github.com/shaposhnikoff/gospot-radio/issues/35)). From the
  Pi-Star trees still come only the things with no other upstream: the `sbin`
  tools, `platformDetect.sh` and the modem firmware, renamed for the GoSpot
  layout when the package is built.
- **A fresh board:** Configuration shows MMDVMHost Configuration at once;
  choose the **Radio/Modem Type** first, then the modes, and *Apply Changes*
  — see [first-time setup](docs/INSTALL.md#first-time-setup).
- **In progress:** Configuration Apply progress and result
  ([#33](https://github.com/shaposhnikoff/gospot-radio/issues/33)) and the
  DMR Hotspot Security field
  ([#32](https://github.com/shaposhnikoff/gospot-radio/issues/32)); the rest
  of the backlog is under [Planned](#planned).

## What GoSpot is

- A **Go backend** ([`panel/`](panel)) that serves the dashboard, the HTTPS
  management UI and every configuration write, plus a small set of restricted
  root helpers in Python and bash ([`panel/helper/gospot-*`](panel/helper)).
- A **Svelte 5 / TypeScript UI** ([`dashboard/src`](dashboard/src))
  that reproduces the classic Pi-Star layout, colours and behaviour.
- A **radio package** ([`radio/`](radio)) with MMDVMHost, DMRGateway, the
  YSF/P25/NXDN/M17/DAPNET/DGId/APRS gateways, the cross-mode bridges, the
  D-Star daemons, MMDVMCal and the service handlers, all on the Pi-Star layout,
  the radio programs and their default configurations taken from pinned
  upstream sources (only the `sbin` tools, `platformDetect.sh` and modem
  firmware still come from the Pi-Star trees).
- A **Raspberry Pi OS Trixie (Debian 13) armhf image** ([`image/`](image)) that
  installs those packages the normal way, with `apt`, inside the image.

Two Debian packages come out of it: `gospot` (dashboard) and `gospot-radio`
(radio services), architecture armhf (current version in [Releases](https://github.com/shaposhnikoff/gospot-radio/releases)). Services:
`gospot-panel` (the collector, internal, port 8787), `gospot-wizard` (HTTPS
management, 8788) and `gospot-stage` (operator panel, 8789). Radio units are
installed **disabled**; the first Configuration Apply with a Radio/Modem Type
and a mode on enables MMDVMHost and the watchdog, or the operator enables
them by hand.

## What GoSpot is not

- **Not PHP.** There is no PHP in the sources, in the packages or at runtime —
  no PHP-FPM, no nginx, no `/var/www/dashboard`. Nothing is proxied to, or
  iframed from, an old dashboard.
- **Not Pi-Star.** The product name, the package names, the service accounts and
  the `gospot-*` paths are ours. GoSpot is not endorsed by, affiliated with or
  supported by the Pi-Star project.
- **Not a Pi-Star fork of the UI.** The dashboard was rewritten from scratch in
  Svelte and Go against the classic dashboard as a behavioural reference.

## Pi-Star compatibility

**The system layout is compatible**: configuration files without an `.ini`
suffix (`/etc/mmdvmhost`, `/etc/dmrgateway`, `/etc/ysfgateway`, …), binaries in
`/usr/local/bin`, scripts in `/usr/local/sbin`, host lists and ID databases in
`/usr/local/etc`, controller markers `/etc/dstar-radio.*`. GoSpot reads and
writes exactly the files the original did, so an existing radio configuration
keeps working. **Classic backups are compatible** too: Backup/Restore accepts a
classic `Pi-Star_Config_*.zip` and renames the members it has to
(`pistar-remote` → `gospot-remote`, `pistar-css.ini` → `gospot-css.ini`).

**The names are not compatible on purpose**: the packages are `gospot` and
`gospot-radio`, the settings file is `/etc/gospot/gospot.conf` and the logs are
in `/var/log/gospot`. There is no in-place upgrade from a Pi-Star board: flash
the image or install on a clean system and restore a classic backup — see
[docs/INSTALL.md](docs/INSTALL.md).

## What works today

**Operator panel** — `http://<host>:8789/`, no login:

- Classic dashboard: node and modem state, RX/TX frequencies, enabled
  MMDVMHost modes, network status, Last Heard and Local RF Activity, POCSAG
  pages, and the D-Star panels (gateway config, active reflector links, CCS
  connections, StarNet groups) when DStarRepeater is the controller.
- A **BrandMeister manager** (TS1/TS2 subscriptions, static talkgroups,
  dropping dynamic ones, ending a QSO — with a BM API key) and a **TGIF
  manager** (connect/disconnect, plus static TG lists with a TGIF token).
- YSF, P25, NXDN and M17 link managers; a **D-Star Link Manager** with the
  GoSpot-Keeper logbook (link/unlink via `remotecontrold`).
- **BrandMeister Hoseline player** under Local RF Activity: listen-only, one
  talkgroup at a time, relayed by the board itself.
- `/kiosk` — a full-screen wall display for a TV next to the hotspot
  (1920×1080, 1280×720 and portrait 1080×1920): the current call with operator
  name and talkgroup name, or `Listening — last call N min ago`, plus the last
  ten calls.
- The **network status monitor**: a mode whose Network Status cell stays red
  or amber is reported (`YSF Net down since 12:03, restarted 1×`) on the
  dashboard, the admin page and `/kiosk`, and its daemon is restarted within
  a restart budget; a stopped MMDVMHost is shown with its last error line.
- `/api/dashboard` and `/api/last_heard.php` for anything that wants the data.

**Administration** — `https://<host>:8788/manage/`, login `gospot`:

- **Quick Setup** — on the first start the admin page opens a short wizard:
  station (callsign, DMR ID with the RadioID name), modem (with a modem
  check), frequency, the modes with one short step each (BrandMeister master
  and Hotspot Security, YSF reflector, …), a new password instead of the
  factory one, and a summary of what will be written before one Apply; it can
  save the result as a profile, and *Profiles → New with Quick Setup* builds a
  new profile the same way. `sudo gospot setup` asks the same in a terminal
  ([OPERATION § 4.18](docs/OPERATION.md#418-quick-setup),
  [screenshot](docs/screenshots/setup-5-dmr.png)).
- **Configuration** with every section: Gateway Hardware Information, Control
  Software (controller, simplex/duplex), MMDVMHost Configuration (mode
  switches), General Configuration, DMR, D-Star, Yaesu System Fusion, P25,
  NXDN, M17, POCSAG, Mobile GPS, Firewall, Wireless and Remote Access Password
  — plus **Factory Reset**.
- **Expert**: Quick Edit for MMDVMHost, DMRGateway, the YSF/P25/NXDN/DAPNET
  gateways, ircDDBGateway, TimeServer and DStarRepeater; Full Edit for the
  DMRGateway file, GoSpot-Remote, the Wi-Fi file, System Cron and RSSI.dat;
  **API Keys** (BrandMeister, DAPNET, TGIF); **CSS Tool**; **FW** (modem
  firmware flashing with a live log); **SSH Access** (the shellinabox web
  terminal, if installed); and the **jitter test** for BrandMeister, DMR+ and
  HBLink.
- **Wi-Fi**: status and adapter reset, network scan, profile add/delete,
  country code — over NetworkManager or classic `wpa_supplicant`, selected by
  one setting.
- **Calibration**: MMDVMCal on the board's modem with the live graph, BER
  statistics and *Save Offset*.
- **BrandMeister**: the hotspot as BrandMeister sees it, its master and the
  static talkgroup subscriptions (with a BM API key).
- **Profiles** — openSPOT-style named sets of modes, frequencies, masters and
  reflectors: an ON AIR card, profile cards with pins and quick keys 1-9, a
  *was → will be* confirmation before every switch, *Update profile* after an
  edit, export and import
  ([screenshot](docs/screenshots/profiles.png)).
- **Metrics** (optional): Prometheus `/metrics` with `METRICS_ENABLE=1`,
  on its own port with `METRICS_LISTEN=0.0.0.0:9101`, and a Grafana
  dashboard ([OPERATION.md §15](docs/OPERATION.md#15-metrics-prometheus-and-grafana)).
- **Live Logs** (any radio service log or GoSpot service journal, by day,
  with pause, filter and secrets masked), **Power** (reboot/shutdown), **Update** (host files, ID
  databases and OS packages), **Backup/Restore**.

Every write goes through a restricted helper, is validated, is checked against
a stale-form revision, and is rolled back if the service fails to restart.

**Command line** — `gospot` on the board ([docs/CLI.md](docs/CLI.md)): `status`,
`heard -f`, `log -f`, `doctor`, `config show/set`, Expert, link managers,
BrandMeister and TGIF, calibration, backup/restore, update, power, Wi-Fi,
profiles and more, each with `--json`. It is a client of the same management
API as the admin page, so its writes are the page's writes; changes need
`sudo`, secrets are read from stdin, never from the command line.

## Hardware and OS support

| | Supported |
| --- | --- |
| Boards | Raspberry Pi 2 Model B and newer |
| Architecture | armhf (ARMv7+) today; arm64 is planned |
| OS image | Raspberry Pi OS Lite Trixie (Debian 13), armhf |
| Existing boards | Raspberry Pi OS Bookworm and Trixie |

## Quick start

Flash the image, or install the two packages on a Raspberry Pi OS you already
run. Both routes, including moving from an existing Pi-Star board, are in
**[docs/INSTALL.md](docs/INSTALL.md)** ([Russian](docs/INSTALL.ru.md)).

## Repository layout

| Path | Contents |
| --- | --- |
| [`panel/`](panel) | Go backend: dashboard, management service, configuration writers, root helpers in `panel/helper/` |
| [`dashboard/`](dashboard) | Svelte UI (`src/`), the settings file `gospot.conf`, the `gospot` package (`debian/`, `scripts/`) and the Chromium test stands (`qa/`) |
| [`radio/`](radio) | The `gospot-radio` package: radio programs and D-Star daemons built from source, Python 3 service handlers, rename table, board migration |
| [`image/`](image) | Docker + pi-gen build of the Trixie armhf image (locally, and in CI for every release), first-boot unit, offline verifier, chroot boot test |
| `Pi-Star_DV_Dash/` (the classic Pi-Star dashboard, kept outside this repository) | The classic dashboard, pinned as a read-only behavioural reference |
| [`docs/`](docs) | Top-level documentation, English and Russian, including the HTTP API reference with `curl` and `jq` examples, [docs/API.md](docs/API.md), and the command line, [docs/CLI.md](docs/CLI.md) |

Every path, port, unit name and service account lives in **one** file —
[`dashboard/gospot.conf`](dashboard/gospot.conf), installed as
`/etc/gospot/gospot.conf`. Code, helpers, packaging and tests read it; nothing
hard-codes a path.

## Verification

- Unit tests: Go (`go test ./...` in `panel/`), the Python helpers
  (`panel/helper/test_*.py`, `radio/test_*.py`) and the UI (`npm test`).
- 20 Chromium scenarios on an isolated stand with the real Go backend, real
  helpers and test systemd units — `dashboard/qa/real-write/run.sh`
  (`--configure`, `--expert`, `--services`, `--backup`, `--css`, `--factory`,
  `--wifi`, `--calibration`, `--jitter`, `--dstar`, `--tgif`, `--hoseline`, `--bm`, `--monitor`, `--modes`, `--profiles`, `--logs`, `--cli`, `--setup`)
  and `qa/kiosk_screens.py`. Each opens the page, writes, re-reads, compares
  the files on disk byte for byte and checks the rollback.
- 87 offline checks on the finished image (`image/verify-artifact.sh`):
  packages and files, enabled and disabled units, absence of PHP/nginx/php-fpm
  and of per-board secrets, the packaged settings file against the repository
  copy, `visudo -c`, the Pi-Star layout, library resolution, UART settings.
- 24 checks of the running system (`image/boot-test.sh`): the image entered
  with `chroot` through qemu-user, first boot, the three services and every
  listener; see [docs/IMAGE-TESTING.md](docs/IMAGE-TESTING.md).

## Support and contributing

- **Questions and ideas:** [Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions);
  guides are in the [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki).
  More in [SUPPORT.md](.github/SUPPORT.md).
- **Bugs and feature requests:** [Issues](https://github.com/shaposhnikoff/gospot-radio/issues/new/choose),
  with forms that ask for the board, the OS, `gospot version` and
  `gospot doctor`.
- **Security problems:** privately, as described in [SECURITY.md](.github/SECURITY.md).
- **Code and documentation:** see [CONTRIBUTING.md](.github/CONTRIBUTING.md);
  everyone follows the [Code of Conduct](.github/CODE_OF_CONDUCT.md).
- **Releases** (both `.deb` packages, the image, the checksums):
  <https://github.com/shaposhnikoff/gospot-radio/releases>.
  Each version is tagged `v<major>.<minor>.<patch>` with its changes in the
  notes; the newest is <https://github.com/shaposhnikoff/gospot-radio/releases/latest>,
  and the `deb-<run>-<commit>` pre-releases are CI builds of every push.
  CI builds the OS image of each version from its packages and attaches it to
  the release (`gospot-trixie-armhf-<version>.img.xz` with its `.sha256`,
  since 0.12.3). What changed: [CHANGELOG.md](CHANGELOG.md).

## Licence and attribution

The radio software GoSpot ships is **Jonathan Naylor G4KLX's** work — MMDVMHost,
DMRGateway, the YSF/P25/NXDN/M17/DAPNET/APRS gateways, ircDDBGateway,
DStarRepeater, MMDVMCal and MobileGPS — with the cross-mode bridges of
**Andy Uribe CA6JAU** (MMDVM_CM), all built from their upstream sources and
remaining under their own licences.

**Pi-Star**, by **Andy Taylor MW0MWZ**, is the reference whose system layout,
configuration format and dashboard behaviour GoSpot follows. GoSpot is an
independent project; it is not Pi-Star and carries no Pi-Star endorsement.

GoSpot's own code is free software: you can redistribute it and/or modify it
under the terms of the GNU General Public License as published by the Free
Software Foundation, either version 2 of the License, or (at your option) any
later version (SPDX: `GPL-2.0-or-later`). It is distributed in the hope that
it will be useful, but WITHOUT ANY WARRANTY; see [LICENSE](LICENSE) for the
full text.

## Planned

On the backlog, not shipped (see [docs/BACKLOG.md](docs/BACKLOG.md) and the
[issues](https://github.com/shaposhnikoff/gospot-radio/issues)):

- MMDVM-01 — the MMDVMHost configuration against the current upstream
  generation (MQTT) and a migration plan
  ([#23](https://github.com/shaposhnikoff/gospot-radio/issues/23));
- NET-01 — IPv6 off on boards by default
  ([#20](https://github.com/shaposhnikoff/gospot-radio/issues/20));
- SEC-01 — radio INI files with network passwords not readable by every
  account ([#21](https://github.com/shaposhnikoff/gospot-radio/issues/21));
- BAK-01 — a complete backup: NetworkManager Wi-Fi, `gospot.conf`, profiles
  ([#22](https://github.com/shaposhnikoff/gospot-radio/issues/22));
- HOST-01 — the host-file updater of our own, primary sources only
  ([#1](https://github.com/shaposhnikoff/gospot-radio/issues/1));
- VOICE-01 — transmitting voice from the web UI to BrandMeister, researched
  and deferred ([#10](https://github.com/shaposhnikoff/gospot-radio/issues/10));
- arm64 packages and image.

Discussion: [GitHub Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions);
guides: [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki).

## GoSpot family

| Repository | What it is |
| --- | --- |
| **gospot-radio** (this one) | The dashboard, the radio packages, the OS image and the documentation |
| [gospot-repo](https://github.com/shaposhnikoff/gospot-repo) | The signed apt repository for `gospot` and `gospot-radio`, at <https://shaposhnikoff.github.io/gospot-repo/> |
| [gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles) | Host files and ID databases from primary sources, at <https://shaposhnikoff.github.io/gospot-hostfiles/>, and the `HostFilesUpdate.sh` client that `gospot-radio` ships |

Guides: [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki) ·
questions and ideas: [Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions).
