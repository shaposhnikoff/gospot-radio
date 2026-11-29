# Changelog

**EN** | [RU](CHANGELOG.ru.md) · Overview: [README.md](README.md)

What changed in each GoSpot version, for the people who run a board. Both
packages, `gospot` (dashboard) and `gospot-radio` (radio stack), always carry
the same version.

- Since 0.12.1 every version is a GitHub release
  [`v<major>.<minor>.<patch>`](https://github.com/shaposhnikoff/gospot-radio/releases)
  with both `.deb` packages, `SHA256SUMS` and English and Russian notes; it
  also reaches the [apt repository](https://shaposhnikoff.github.io/gospot-repo/)
  (`bookworm` and `trixie`). Since 0.12.3 the release also carries the
  Raspberry Pi OS Trixie armhf image built from those packages.
- Versions 0.3.0 to 0.12.0 were published only as CI pre-releases
  `deb-<run>-<commit>`; their dates are the dates of the version commits.
- Issue numbers link to
  [GitHub Issues](https://github.com/shaposhnikoff/gospot-radio/issues);
  backlog codes (PROF-01, ...) are described in
  [docs/BACKLOG.md](docs/BACKLOG.md).

## Unreleased

### Fixed

- **POCSAG Net and the monitor on a board without DAPNET**: with the POCSAG
  mode off and `[POCSAG Network] Enable=1` left over, the dashboard showed a
  red `POCSAG Net` and the network monitor restarted DAPNETGateway three
  times and then asked for an operator, although MMDVMHost opens the POCSAG
  network only while the mode is on and the gateway was never configured.
  `POCSAG Net` now needs the POCSAG mode too (dashboard, monitor, the
  `dapnetgateway` start condition), and the monitor never restarts a daemon
  its unit declines to start (a placeholder configuration): it writes the
  reason once instead.

### Changed

- **Search in the long host lists of Configuration**: YSF Startup Host, the
  modem list and the other lists with 20 or more named entries have a search
  box in front of the list. Every word typed must occur in the entry (number,
  name or country, in any order); the list shows only the matches, the
  selected host stays first, and Enter picks the first match. Number lists
  such as DMR ESSID have no search box.

## 0.12.9 — 2026-11-29

Released 2026-11-29: [v0.12.9](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.9).

### Security

- **Radio configurations closed to other accounts** (SEC-01, [#21](https://github.com/shaposhnikoff/gospot-radio/issues/21)):
  the radio INIs and the controller markers hold the Hotspot Security and
  other network passwords and were `644`, readable by any local account. They
  are now root:`gospot-radioconf` `640` (`RADIO_CONFIG_GROUP`,
  `RADIO_CONFIG_MODE`); the GoSpot services and the radio units read them
  through that group. The upgrade moves world-readable root files once per
  board and lists them in `/var/lib/gospot/radio-modes-migrated`; files with
  another owner are left alone. New files (first install, Factory Reset,
  Restore, a new marker) are created that way; edits keep the file's owner
  and mode. See [docs/FILES.md](docs/FILES.md#radio).

### Radio stack

- **Default configurations from upstream** ([#35](https://github.com/shaposhnikoff/gospot-radio/issues/35)):
  new and factory-reset radio files no longer come from the Pi-Star
  `config_clean.zip`. `gospot-radio` ships `gospot-defaults.zip`: the default
  configuration of each program from the same upstream revision GoSpot builds
  it from (D-Star: the daemon's own built-in defaults), plus a short
  documented GoSpot overlay — GoSpot paths, the callsign `NOCALL`, every mode
  and network off, the gateways in daemon mode. It also has defaults for
  M17Gateway, DAPNETGateway, APRSGateway and MobileGPS, which the old zip
  lacked; an upgrade creates only files that are missing and never changes
  existing ones. After a Factory Reset Quick Setup opens (empty Node
  Callsign), and the D-Star Link Manager returns once a Remote Password is set.
  See [docs/BUILD.md](docs/BUILD.md#31-the-default-radio-configurations-radiodefaults).

### Dashboard

- **Update notice**: when the GoSpot apt repository has a newer `gospot` or
  `gospot-radio` than the board runs, every page header shows a small
  `Update available: <version>` link to the Update page, which now lists the
  installed and available versions; `gospot status` prints an `Update` row
  and `/metrics` has `gospot_update_available`. The status panel reads the
  repository's signed index itself (signature checked with `gpgv`, `Packages`
  checked against `InRelease`), at most every 6 hours while a page is open;
  it is off once the GoSpot apt source is removed. New settings
  `UPDATE_CHECK_ENABLE`, `UPDATE_CHECK_INTERVAL`, `UPDATE_CHECK_TIMEOUT`,
  `DPKG_STATUS_FILE`, `GPGV_BIN`. See
  [docs/OPERATION.md](docs/OPERATION.md#111-the-update-notice).

### Fixes

- **YSF Link Manager on the Admin page** ([#39](https://github.com/shaposhnikoff/gospot-radio/issues/39)):
  a reflector ID listed twice in the host files (`FCS00400`) no longer hides
  the whole block; every link manager lists each target once.

## 0.12.8 — 2026-11-28

Released 2026-11-28: [v0.12.8](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.8).

### Quick Setup and Configuration

- **Quick Setup** ([#34](https://github.com/shaposhnikoff/gospot-radio/issues/34)):
  `/manage/#setup` opens by itself on an unconfigured board — station, modem
  (with a read-only check), frequency, modes with their essential settings,
  the factory password, a summary of what will be written and one Apply,
  then *save as profile*. Also for new profiles (Profiles → *New with Quick
  Setup*) and as `sudo gospot setup`. It posts the Configuration form, so the
  files are byte-identical to setting the same values by hand.
- **Hotspot Security before Apply** ([#32](https://github.com/shaposhnikoff/gospot-radio/issues/32)):
  choosing a BrandMeister or TGIF master shows its password field at once,
  highlighted while empty or the host-file default; master and password are
  written by the same Apply.
- **Apply you can follow** ([#33](https://github.com/shaposhnikoff/gospot-radio/issues/33)):
  Apply is active only after a change, shows progress and a result card
  (what changed, masked; which services restarted) and rebuilds the page in
  place instead of reloading it; the same in Expert and the profile switch.

### Releases

- **apt publishes itself** ([#37](https://github.com/shaposhnikoff/gospot-radio/issues/37)):
  a new version release tells the apt repository through the owner's GitHub
  App, so it appears in `apt` within minutes.

### First-time setup

- **The Radio/Modem Type comes first.** Configuration refuses an Apply that
  would leave an MMDVMHost mode on while no modem type is chosen, and writes
  nothing (`Radio/Modem Type: choose your modem first ...`). Before this,
  such an Apply left `/etc/mmdvmhost` without `[Modem] UARTPort` and
  MMDVMHost aborted at start
  ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).
- **The first working Apply switches the radio on.** The first Apply that
  leaves MMDVMHost able to run (controller MMDVMHost, a modem type, a mode
  on) enables `mmdvmhost.service` and `gospot-watchdog.service` if they are
  disabled, as a classic image starts both at boot. A masked unit is left
  alone ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).
- **No modem, clearly shown.** While no modem is chosen, Configuration shows
  a yellow `No modem selected` banner whose link jumps to the row, the
  Radio/Modem Type row is highlighted with `Choose your modem first`, and the
  admin dashboard shows the same banner with a link to Configuration. Both go
  as soon as a modem is selected
  ([#31](https://github.com/shaposhnikoff/gospot-radio/issues/31)).

### Radio services

- **A failing MMDVMHost is a failed unit.** MMDVMHost now runs in the
  foreground of its unit, so one that dies at start is shown as `failed`
  with the reason in `journalctl -u mmdvmhost` and is restarted every
  5 seconds, instead of systemd reporting success. `mmdvmhost.service` does
  not start with an empty `[Modem] UARTPort` and says why. The gateways get a
  liveness check right after their start
  ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).
- The shipped clean configuration carries `[Modem] Protocol=uart` and
  `UARTPort=` (the default port)
  ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).
- **The reason is visible.** The network status monitor watches MMDVMHost
  itself and shows `MMDVMHost not running since ...: <last error line>`;
  `gospot doctor` shows the same line and says when modes are on without a
  modem type ([#30](https://github.com/shaposhnikoff/gospot-radio/issues/30)).

- **Quick Setup.** On a board that is not set up yet (factory callsign
  `M1ABC`, or no modem type) the admin page opens a short wizard at
  `#setup`: station with the RadioID name of the DMR ID, modem with a
  *Check modem* button, frequency, the modes with one short step each, a new
  password instead of `raspberry`, and the board's *was → will be* summary
  before one Apply through the same path as Configuration; it can save the
  result as a profile. *Profiles → New with Quick Setup* builds a new profile
  the same way, and `sudo gospot setup` asks the same in a terminal. In
  Configuration a DMR or NXDN ID typed into the row a mode switch just
  revealed is now saved by the same Apply, and choosing Duplex shows the RX
  and TX rows at once (WIZ-01,
  [#34](https://github.com/shaposhnikoff/gospot-radio/issues/34)).

## 0.12.7 — 2026-11-28

[Release](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.7)

- **Fresh boards show the mode switches.** Installing or upgrading
  `gospot-radio` creates the MMDVMHost controller marker
  `/etc/dstar-radio.mmdvmhost` (no modem selected) when the board has no
  marker, so a freshly flashed image shows **MMDVMHost Configuration** and
  **Radio/Modem Type** at once. An existing marker is never touched; Factory
  Reset recreates the fresh marker; on a board without a marker, *Apply
  Changes* with Control Software at MMDVMHost creates it
  ([#28](https://github.com/shaposhnikoff/gospot-radio/issues/28)).
- **Host files within minutes of the first boot.** The new
  `gospot-hostfiles-missing.timer` fetches the host lists and `DMRIds.dat` a
  minute after boot while they are missing, and retries every
  `HOSTFILES_MIN_INTERVAL` (10 minutes) for about six hours; installing or
  upgrading the package starts it at once. Before, the daily timer's random
  delay left a new board without them for up to two hours
  ([#27](https://github.com/shaposhnikoff/gospot-radio/issues/27)).
- `gospot doctor` on a new board reports the modem and DMR master checks as
  `SKIP radio not enabled yet (Configuration > Apply)` instead of failing,
  and its host-files hint names `sudo systemctl start
  gospot-hostfiles.service` ([#27](https://github.com/shaposhnikoff/gospot-radio/issues/27)).
- **Controller Mode shows Duplex when `[General] Duplex=1`.** A duplex hat
  left with RX = TX and `Duplex=1` showed `Simplex Node`, so choosing it was
  "No change"; now it is a real change that writes `Duplex=0`
  ([#24](https://github.com/shaposhnikoff/gospot-radio/issues/24)).
- **The watchdog restarts only what is meant to run.** `gospot-watchdog`
  asks the units' own start condition first and leaves a unit alone that is
  not meant to run (its mode or network off, the other controller, not
  installed), logging the reason once instead of a skipped restart every
  five minutes ([#29](https://github.com/shaposhnikoff/gospot-radio/issues/29)).
- `install-release` (pilot board deploys) names the post-install check that
  failed and waits up to `DEPLOY_READY_SECONDS` for the listeners
  ([#29](https://github.com/shaposhnikoff/gospot-radio/issues/29)).
- **Radio programs built from source.** The 22 radio programs (MMDVMHost,
  DMRGateway, the YSF, P25, NXDN, M17, DAPNET and APRS gateways, MMDVMCal,
  the MMDVM_CM bridges, MobileGPS and others) and the display libraries are
  built from pinned upstream sources (`RADIO_SRC_*` in `gospot.conf`) at the
  revisions the previous builds came from, so configuration formats and log
  lines stay the same (REPO-01,
  [#2](https://github.com/shaposhnikoff/gospot-radio/issues/2)).
- Image checks: 85 offline checks and 24 boot checks.

## 0.12.6 — 2026-11-28

[Release](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.6)

- **The redesigned Profiles page.** Under the classic header: an **ON AIR**
  card with mode chips, the frequency, a `modified` badge and *Back to* the
  previous profile; an **Unsaved changes** banner with *Update profile*,
  *Save as new* and *Revert*; mode filters; a grid of profile cards with
  pins, a menu (re-apply, rename, duplicate, export, delete) and a warning
  for a 1 Hz RX/TX split; quick keys 1-9; the *was → will be* confirmation as
  a dialog; save and drag-and-drop import cards
  ([screenshot](docs/screenshots/profiles.png)).
- Pinned profiles come first, appear in the admin dashboard's header menu
  and are listed on `/kiosk`.
- CLI: `gospot profiles pin`, `unpin` and `update`; API: pin, duplicate,
  capture and update.

## 0.12.5 — 2026-11-28

[Release](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.5)

- **Radio programs write their logs again**
  ([#26](https://github.com/shaposhnikoff/gospot-radio/issues/26)):
  - a Configuration Apply that writes anything gives every logging program a
    missing `[Log] FileLevel=1` and completes `/etc/ysfgateway` while YSF is
    in use; a level you set, `0` included, is kept;
  - YSF2DMR, YSF2NXDN and YSF2P25 are no longer forced to `FileLevel=0`;
  - the package upgrade runs a one-time migration on each board: a level of 0
    or none becomes 1, a `FilePath` that is not a directory becomes
    `/var/log/gospot`;
  - `gospot doctor` (`radio logging`) and Live Logs say when a program in use
    writes no log GoSpot can read;
  - the shipped clean configuration logs every program to `/var/log/gospot`.

## 0.12.4 — 2026-11-28

[Release](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.4)

- Profiles: the row button reads **Activate** (Re-apply on the active
  profile), the active row is highlighted, and on a phone the actions are
  stacked full width.
- **The OS image is built in CI for every release** from the release's own
  packages, checked by the offline verifier and the boot test, and attached
  to the release with its `.sha256`, manifest and both reports. 0.12.3 is the
  first release with an image.

## 0.12.3 — 2026-11-28

[Release](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.3)

- **YSF calls in the heard lists.** The last-heard parser now reads every
  call format the shipped MMDVMHost writes: YSF `received RF header`, D-Star
  and YSF late entries, P25 voice transmissions, NXDN headers and late
  entries, M17 voice + data. Before, YSF RF calls never reached Last Heard and
  `Trx` kept showing the previous mode
  ([#25](https://github.com/shaposhnikoff/gospot-radio/issues/25)).

## 0.12.2 — 2026-11-28

[Release](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.2)

- **Controller Mode decides Duplex** on duplex-capable modems: `Simplex Node`
  on a duplex hat now writes `Duplex=0`; before, the modem type forced
  `Duplex=1` on every Apply.
- Releases are versioned `v<major>.<minor>.<patch>`, titled `GoSpot
  <version>`, with generated English and Russian notes; every push is still
  published as a `deb-<run>-<commit>` pre-release.
- The repository gets its brand, the GPL-2.0-or-later licence text and the
  community files (contributing, security, support, code of conduct).

## 0.12.1 — 2026-11-28

[Release](https://github.com/shaposhnikoff/gospot-radio/releases/tag/v0.12.1) —
the first version release.

- The DMR master state follows MMDVMHost's own login when it connects
  directly (`Type=Direct`, no DMRGateway), so `/api/status` and
  `gospot doctor` agree with the green `DMR Net` cell.
- The CLI prints its own error messages whole (they were partly masked as
  secrets).

## 0.12.0 — 2026-11-28

- **The `gospot` command line** (CLI-01,
  [#3](https://github.com/shaposhnikoff/gospot-radio/issues/3)): status,
  heard, logs, doctor, configuration, Expert, link managers, BrandMeister and
  TGIF, calibration, backup and restore, update, power, Wi-Fi, profiles and
  more, each with `--json`. It is a client of the same management API as the
  admin page; changes need `sudo`, secrets come from stdin
  ([docs/CLI.md](docs/CLI.md)).

## 0.11.0 — 2026-11-28

- **The status panel listens on the loopback only** by default
  (`PANEL_LISTEN_ADDRESS=127.0.0.1`); an upgrade adds the setting. Metrics
  alone can be opened with `METRICS_LISTEN=0.0.0.0:9101`
  ([#17](https://github.com/shaposhnikoff/gospot-radio/issues/17)).
- The classic modem log download gives today's controller log, as Live Logs
  does ([#18](https://github.com/shaposhnikoff/gospot-radio/issues/18)).
- Leftovers removed: the old workspace log page, the built-in HTML station
  form and the old BrandMeister key copy
  ([#19](https://github.com/shaposhnikoff/gospot-radio/issues/19)).
- CI builds `gospot-radio` for Bookworm and Trixie, and the `trixie` suite
  of the apt repository carries the Trixie build.

## 0.10.0 — 2026-11-28

- **The apt repository on every board** (APT-01,
  [#6](https://github.com/shaposhnikoff/gospot-radio/issues/6)): the `gospot`
  package installs the repository key and adds the GoSpot source for the
  board's release (Bookworm or Trixie), so `apt upgrade` and the Update page
  install new releases. A source you delete or edit is left alone.

## 0.9.0 — 2026-11-28

- **Configuration profiles** (PROF-01,
  [#8](https://github.com/shaposhnikoff/gospot-radio/issues/8)): named sets
  of mode switches, frequencies, masters and startup reflectors, switched in
  one action after a *was → will be* confirmation; station settings and
  passwords are never part of a profile. Export and import as JSON.

## 0.8.0 — 2026-11-28

- **Optional Prometheus metrics** (MET-01,
  [#15](https://github.com/shaposhnikoff/gospot-radio/issues/15)): off by
  default, `METRICS_ENABLE=1` serves `/metrics` (host health, mode and
  network state, the monitor, calls, radio units), with a Grafana dashboard
  in `docs/grafana/`.
- **The HTTP API reference** with `curl` and `jq` examples (API-01,
  [#16](https://github.com/shaposhnikoff/gospot-radio/issues/16),
  [docs/API.md](docs/API.md)).

## 0.7.0 — 2026-11-28

- **The BrandMeister page** in the admin (BM-01,
  [#5](https://github.com/shaposhnikoff/gospot-radio/issues/5)): the hotspot
  as BrandMeister sees it, the master, and static talkgroup subscriptions
  added and removed with names from the host files. One BrandMeister API key
  for everything.

## 0.6.1 — 2026-11-28

- The parrots run as the radio user; faster start conditions.

## 0.6.0 — 2026-11-28

- **systemd runs every radio daemon itself** (SVC-01,
  [#11](https://github.com/shaposhnikoff/gospot-radio/issues/11)): one unit
  per daemon with `Restart=on-failure`; the classic start conditions became
  the units' own check, so a unit that should not run stays inactive with the
  reason in its journal. `gospot-radio-takeover` moves daemons started by the
  old handlers into their units once.

## 0.5.0 — 2026-11-28

- **Switching a mode in Configuration shows its section at once**, and one
  Apply writes the switch and the section (CFG-01,
  [#4](https://github.com/shaposhnikoff/gospot-radio/issues/4)).
- **Live Logs: a log selector** (LOG-01,
  [#7](https://github.com/shaposhnikoff/gospot-radio/issues/7)): any radio
  service log or GoSpot service journal, by day, with pause, filter, per-log
  download and secrets masked.

## 0.4.0 — 2026-11-28

- **The network status monitor** (MON-01,
  [#9](https://github.com/shaposhnikoff/gospot-radio/issues/9)): every
  10 seconds the enabled modes are checked with the Network Status rules; a
  mode that stays red or amber is reported on the dashboard, the admin page
  and `/kiosk`, and its gateway is restarted within a restart budget.

## 0.3.4 — 2026-11-27

- The Remote Access Password form names the SSH account only when the board
  has it.

## 0.3.3 — 2026-11-27

- Hoseline: long talkgroup names no longer push the Action and Status
  columns aside.

## 0.3.2 — 2026-11-27

- Hoseline offers every BrandMeister talkgroup from the host files, with a
  search by number or name.

## 0.3.1 — 2026-11-27

- Both packages are built and released by CI together; `gospot-radio` ships
  the GoSpot host-files updater, which downloads from the
  [gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles)
  mirror of primary sources.

## 0.3.0 — 2026-11-27

- The first GoSpot line: the Go and Svelte dashboard and HTTPS admin without
  PHP, on the Pi-Star compatible layout, the `gospot` and `gospot-radio`
  packages and the Raspberry Pi OS Trixie image. There is no in-place upgrade
  from the classic packages ([docs/INSTALL.md](docs/INSTALL.md)).
