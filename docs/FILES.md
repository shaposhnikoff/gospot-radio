# Where GoSpot keeps its settings and secrets

[Русская версия](FILES.ru.md)

Everything on a board lives in ordinary system directories. Every path below
is a key of `/etc/gospot/gospot.conf` (the copy in the repository is
[`dashboard/gospot.conf`](../dashboard/gospot.conf)); the key name is given
in brackets. Owners and modes are those of a board installed from the
packages (checked on the pilot board, 0.12.1).

What to know before you change anything:

- **Secrets** are files readable by root only (`600`), or by the service
  account that needs them. Nothing GoSpot shows in a page, an API reply, the
  CLI or a log contains them: they are masked (`<hidden>`).
- **Package upgrades keep your settings.** `gospot.conf` is merged (new keys
  are added, your values stay), the radio INIs, the API keys, the admin
  password and the TLS pair are never rewritten by an upgrade.
- **Edit through GoSpot, not by hand**, when you can (Configuration, Expert,
  `sudo gospot config set`): it validates, keeps a revision, restarts the
  right services in the right order and rolls back on failure.

## GoSpot itself

| What | Path | Owner, mode |
|---|---|---|
| All GoSpot paths, ports, units, URLs | `/etc/gospot/gospot.conf` | root, `644` |
| Admin dashboard password (user `gospot`) | `/etc/gospot/wizard/admin-password` (`WIZARD_CONFIG_DIR`) | root, `600` |
| An earlier copy of the admin password, if present | `/etc/gospot/wizard/admin-password.bak` | root, `600` |
| HTTPS certificate of the admin dashboard | `/etc/gospot/wizard/tls-cert.pem` | root, `644` |
| HTTPS private key | `/etc/gospot/wizard/tls-key.pem` | root, `600` |
| Configuration profiles | `/var/lib/gospot-profiles/` (`PROFILES_DIR`) | `gospot-wizard`, `700` |
| Active profile, monitor state | `/run/gospot-monitor/` (`PROFILE_STATE_FILE`, `MONITOR_STATE_FILE`) | cleared at reboot |
| BrandMeister page state | `/var/lib/gospot-bm/` (`DASHBOARD_BM_STATE_DIR`) | `gospot-wizard`, `700` |
| Dashboard CSS overrides | `/etc/gospot-css.ini` (`GOSPOT_CSS_FILE`) | root, `644` |
| Logs of the radio programs (each writes one only with `[Log] FileLevel` ≥ 1 and `FilePath` = this directory) | `/var/log/gospot/` (`GOSPOT_LOG_DIR`) | — |
| Marker of the one-time log level migration (what it changed) | `/var/lib/gospot/log-levels-migrated` (`DASHBOARD_STATE_DIR`) | root, `600` |

The admin password is created at first boot (image) or by the package
postinst. Configuration → Remote Access Password sets it and, with the same
value, the password of the board's Linux user (`GOSPOT_LINUX_USER`, `gospot`). Forgot it?
`sudo cat /etc/gospot/wizard/admin-password` on the board.

## Radio

The radio programs keep their classic INI files, so a classic configuration
backup restores into GoSpot. They and the two controller markers hold network
passwords, so they are **root:`gospot-radioconf`, `640`**
(`RADIO_CONFIG_GROUP`, `RADIO_CONFIG_MODE`, SEC-01): the GoSpot services
and the radio units read them through that group (`SupplementaryGroups=`),
other local accounts cannot.

| What | Path |
|---|---|
| MMDVMHost: frequencies, callsign, DMR ID, modes, modem | `/etc/mmdvmhost` (`CONF_MMDVMHOST`) |
| DMRGateway: BrandMeister, TGIF, DMR+ networks | `/etc/dmrgateway` (`CONF_DMRGATEWAY`) |
| Gateways | `/etc/ysfgateway`, `/etc/dgidgateway`, `/etc/p25gateway`, `/etc/nxdngateway`, `/etc/m17gateway`, `/etc/dapnetgateway`, `/etc/aprsgateway`, `/etc/ircddbgateway` (`CONF_*`) |
| Cross-mode bridges | `/etc/ysf2dmr`, `/etc/ysf2nxdn`, `/etc/ysf2p25`, `/etc/dmr2ysf`, `/etc/dmr2nxdn`, `/etc/nxdn2dmr` |
| D-Star | `/etc/dstarrepeater`, `/etc/ircddbgateway`, `/etc/timeserver`, `/etc/starnetserver` |
| Which controller runs (MMDVMHost or DStarRepeater), the modem type (`[Modem] Hardware`) and the BrandMeister hotspot password | `/etc/dstar-radio.mmdvmhost`, `/etc/dstar-radio.dstarrepeater` (`MARKER_*`); `gospot-radio` creates the MMDVMHost one with no modem selected when neither exists, and never changes an existing one |
| Remote control by RF | `/etc/gospot-remote` (`CONF_GOSPOT_REMOTE`) |
| The defaults new and reset files come from: the upstream default configuration of each program, from the revision GoSpot builds it from, with the GoSpot overlay (`radio/defaults`) | `/usr/share/gospot-radio/gospot-defaults.zip` (`RADIO_DEFAULTS_ZIP`), part of the `gospot-radio` package |
| Host lists and ID databases | `/usr/local/etc/` (`GOSPOT_HOSTS_DIR`), updated by `gospot-hostfiles.timer` (daily) and `gospot-hostfiles-missing.timer` (a minute after boot while missing) from [gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles) |

**Hotspot Security password.** The password of your BrandMeister hotspot
(not your BrandMeister account password) is `Password=` in the
`[DMR Network N]` section of `/etc/dmrgateway`, or in `[DMR Network]` of
`/etc/mmdvmhost` when MMDVMHost connects to the master directly
(`Type=Direct`). Since SEC-01 only root and the `gospot-radioconf` group read
these files (`sudo -u nobody cat /etc/dmrgateway` is refused).

How the modes come about:

- **Upgrade.** Once per board the `gospot` package moves every radio INI and
  marker that is root-owned and readable by others (the classic `644`) to
  root:`gospot-radioconf` `640`, and lists what it changed in
  `/var/lib/gospot/radio-modes-migrated` (`DASHBOARD_STATE_DIR`, root `600`).
  A file with another owner, or already closed to others, is left as it is.
  After that a mode you set yourself stays.
- **New files** (first install, Factory Reset, Restore, a new controller
  marker, Expert Full Edit of a missing file) are created root:`gospot-radioconf`
  `640`. Restore writes the radio files that way even though classic Pi-Star
  restores wrote `644`.
- **Edits** (Configuration, Expert, profiles, Calibration) keep the owner,
  group and mode a file has.

## API keys

| What | Path | Owner, mode |
|---|---|---|
| BrandMeister API key (BrandMeister page, static talk groups) | `/etc/bmapi.key` (`BM_API_KEY_FILE`) | `gospot-wizard`, `600` |
| TGIF | `/etc/tgifapi.key` (`TGIF_API_KEY_FILE`) | `gospot-wizard`, `600` |
| DAPNET | `/etc/dapnetapi.key` (`DAPNET_API_KEY_FILE`) | `gospot-wizard`, `600` |

A key file exists only once the key is set (Expert → API Keys, or
`sudo gospot keys set`). The dashboard never sends a stored key back to the
browser.

## System

| What | Path |
|---|---|
| Wi-Fi networks and their passwords (NetworkManager) | `/etc/NetworkManager/system-connections/*.nmconnection` (root, `600`) |
| Wi-Fi on boards without NetworkManager | `/etc/wpa_supplicant/wpa_supplicant.conf` (`WPA_SUPPLICANT_CONF`) |
| Wi-Fi country | `/etc/modprobe.d/gospot-wifi-country.conf` (`WIFI_REGDOM_CONF`) |
| Static address (classic setups) | `/etc/dhcpcd.conf` (`DHCPCD_CONF`) |
| Host name | `/etc/hostname`, `/etc/hosts` |
| Linux user password | a hash in `/etc/shadow` (set together with the admin password) |
| SSH host keys | `/etc/ssh/ssh_host_*`, created on each board at first boot; an image carries none |
| GoSpot apt repository source | `/etc/apt/sources.list.d/gospot.sources` (`APT_SOURCE_FILE`) and its signing key `/usr/share/keyrings/gospot.gpg` (`APT_REPO_KEYRING`) |

## What a configuration backup contains

Configuration → Backup/Restore (and `sudo gospot backup`) writes a ZIP with
the classic member names:

- the radio INIs (`mmdvmhost`, `dmrgateway`, `ysfgateway`, `dgidgateway`,
  `p25gateway`, `nxdngateway`, `m17gateway`, `dapnetgateway`, `ysf2dmr`,
  `ircddbgateway`, `dstarrepeater`, `starnetserver`, `timeserver`,
  `gospot-remote`) and the two controller markers;
- the API keys (`bmapi.key`, `tgifapi.key`, `dapnetapi.key`);
- `hostname`, `hosts`, `gospot-css.ini`, `RSSI.dat`;
- `wpa_supplicant.conf`, and `dhcpcd.conf` only when it sets a static address.

It does **not** contain `gospot.conf`, the admin password, the TLS pair, the
profiles, the NetworkManager Wi-Fi connections or the Linux user password.
The backup holds your Hotspot Security password and API keys: store it like
a password.

## Looking without revealing

```sh
sudo gospot config show          # radio settings, secrets masked
sudo gospot keys show            # which API keys are set, not their values
sudo ls -l /etc/gospot/wizard/   # owners and modes
stat -c '%n %U:%G %a' /etc/mmdvmhost /etc/dmrgateway   # radio INI owners and modes
sudo gospot doctor               # host files, disk, clock, services
```
