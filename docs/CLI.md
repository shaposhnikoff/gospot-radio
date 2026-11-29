**English** | [Русский](CLI.ru.md)

# The `gospot` command line

`gospot` is the command-line interface of GoSpot (CLI-01). It does what the
dashboard does, from a shell on the board: show the state, follow the calls and
the logs, change the configuration, link and unlink, run the calibration and
the jitter test, back up, restore, update, reboot.

Contents:

1. [How it works](#1-how-it-works)
2. [Who may run what](#2-who-may-run-what)
3. [Options, output and exit codes](#3-options-output-and-exit-codes)
4. [Secrets](#4-secrets)
5. [Commands](#5-commands)
6. [What the CLI cannot do yet](#6-what-the-cli-cannot-do-yet)
7. [Shell completion](#7-shell-completion)
8. [How it is tested](#8-how-it-is-tested)

---

## 1. How it works

The CLI is a **client of the board's own GoSpot listeners**, not a second
implementation of the dashboard:

* it **reads** public data from the status panel on the loopback
  (`http://127.0.0.1:PANEL_PORT`, no login): the dashboard document, the
  status, the last-heard rows;
* every **change** goes through the **HTTPS management API** on the loopback
  (`https://127.0.0.1:MANAGEMENT_PORT/manage/api/...`), with the admin login
  and the same CSRF token handling as the admin page.

So validation, the stale-form revision, the order in which services are
restarted, the rollback on a failed restart and the root helpers are exactly
the dashboard's: `gospot config set dmrColorCode=7` and the same change on the
Configuration page write byte-identical files (the stand proves it,
[section 8](#8-how-it-is-tested)). A command posts what the page posts: the
whole form (or every key of the editor) as just read, with your values changed,
and the revision of that read.

The package installs `GOSPOT_CLI` (`/usr/bin/gospot`), a small shell wrapper
that runs the dashboard binary in its CLI mode
(`/usr/lib/gospot/panel cli "$@"`). Like the services it reads
`/etc/gospot/gospot.conf` (another file with `--config FILE`) and refuses an
invalid one.

The HTTPS connection trusts **only** the board's management certificate,
`WIZARD_CONFIG_DIR/tls-cert.pem`; verification is never turned off. The CLI
connects to `127.0.0.1` and checks a name the certificate itself holds.

## 2. Who may run what

| Commands | Needs |
| --- | --- |
| `status`, `heard`, `links`, `service list`, `doctor`, `version`, `completion`, `hoseline`, `api /api/...` | nothing: any user |
| everything else (`log`, `config`, `expert`, `css`, `keys`, `link`, `unlink`, `bm`, `tgif`, `calibrate`, `jitter`, `backup`, `restore`, `update`, `power`, `wifi`, `factory-reset`, `profiles`, `links --managers`, `api /manage/...`) | root: `sudo gospot ...` |

Commands that use the management API read the admin password from
`WIZARD_CONFIG_DIR/admin-password` (`/etc/gospot/wizard/admin-password`,
readable by root only). Without sudo they stop with

```
gospot: this command uses the management API and needs the admin password: run it with sudo
```

`doctor` works without sudo but reads the system journal only with it.
There is no separate non-root group in this version.

## 3. Options, output and exit codes

```
gospot [--json] [--config FILE] COMMAND [ARGS]
gospot help [COMMAND]
```

* `--json` (anywhere on the line) prints the result as JSON: the API's reply
  (secrets masked, see below) or a small object such as `{"ok": true}`.
  Follow modes (`heard -f`, `log -f`, `calibrate`) print one JSON object per
  line. With `--json` a failure also prints `{"error": "...", "status": 409}`.
* Human output is short, aligned in columns and never coloured.
* Options may come before or after the arguments; `--` ends them.

| Exit code | Meaning |
| --- | --- |
| `0` | done |
| `1` | failed: the board refused (the message names the HTTP status and the reason), a service is unreachable, `doctor` found a failed check |
| `2` | usage: unknown command or option, missing argument, a destructive command without `--yes` and without a terminal to ask on |

Destructive commands (`power`, `factory-reset`, `restore`, `update`,
`css reset`, `profiles apply`, `profiles update`, `profiles delete`, `wifi down`, `wifi reset`)
ask on the terminal (`factory-reset` wants the word `RESET`); in a script pass
`--yes`.

## 4. Secrets

* **Never in arguments.** Passwords, PSKs and API keys are read from stdin
  (the first line) or, on a terminal, from a prompt without echo (twice, to
  confirm). A secret given as `NAME=value` is refused before anything is sent:

  ```
  $ sudo gospot config set confPassword=abc
  gospot: confPassword is a password: pass it with --secret confPassword (read from stdin), never as an argument
  ```

* **Never printed.** Values of password, PSK, key, token and secret fields, the
  value of every password control of the Configuration page and the CSRF token
  are shown as `••••` in tables and in `--json`; text (logs, Full Edit files)
  goes through the same masking as Live Logs (`Password=<hidden>`), and so do
  error messages that carry a server reply or a log line. The CLI's own
  messages are printed whole (`needs the admin password: run it with sudo`),
  and an unknown option is echoed without what follows its `=`.
  `keys show` says only whether a key is `(set)`.
* The admin password travels only in the `Authorization` header to
  `127.0.0.1`; the CLI does not log, and it never puts a secret in a process
  argument or environment variable (the stand samples every process of the
  board while the CLI runs to prove it).
* `backup` writes the archive (which holds keys and passwords) with mode `0600`
  and never overwrites a file.

## 5. Commands

### State (no sudo)

```sh
gospot status                 # host, modes, networks, Trx, modem, DMR master, profile, monitor, update
gospot heard -n 5             # the last 5 calls of Gateway Activity
gospot heard --local          # Local RF Activity
gospot heard -f               # follow: new calls and the end of each call
gospot links                  # the link of every enabled mode
gospot service list           # systemd state of the radio and GoSpot services
gospot doctor                 # one-shot diagnosis, see below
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

When the GoSpot apt repository has a newer package (see
[OPERATION.md section 11.1](OPERATION.md#111-the-update-notice)), `status`
ends with a row like `Update      0.12.9-1 available (Update page or sudo apt upgrade)`.

`doctor` checks, in one run: the status panel answers; the modem answered
MMDVMHost (when MMDVMHost does not run: `FAIL` while modes are on and no
Radio/Modem Type is chosen, or the unit is enabled or configured, with
MMDVMHost's last error line from its journal or today's MMDVM log; `SKIP` on a
board where nothing asks for the radio yet); DMR is logged in to its master (DMRGateway's login, or MMDVMHost's
own with `Type=Direct`; skipped when the DMR network is off); every enabled
network is up; no
service has failed; the board has an address and resolves the host-files
server (DNS); `DMR_Hosts.txt` and `DMRIds.dat` exist and are at most 7 days
old (`FAIL`/`WARN` with the command that fetches them now,
`sudo systemctl start gospot-hostfiles.service`); the root file system is below 85 % (warning) and 95 % (failure); the
clock is synchronised; errors in the journal (with sudo) and `E:`/`F:` lines in
today's and yesterday's MMDVMHost and DMRGateway logs of the last 24 hours;
`radio logging`: every radio program in use (its service enabled or running)
that GoSpot reads in Live Logs writes its log, that is its `[Log]` has
`FileLevel` 1 or more and `FilePath` `GOSPOT_LOG_DIR` (`WARN` names the
program and the problem, for example `YSFGateway: file logging is off ([Log]
FileLevel=0)`; see [TROUBLESHOOTING](TROUBLESHOOTING.md#a-gateway-has-no-log));
modes the network monitor reports down. Each line is `OK`, `WARN`, `FAIL` or
`SKIP`; any `FAIL` makes the exit code `1`.

A stopped MMDVMHost is a fault only when it is meant to run. On a new board
(`mmdvmhost.service` not enabled and no controller marker
`/etc/dstar-radio.mmdvmhost`) `modem` and `DMR master` say `SKIP radio not
enabled yet (Configuration > Apply)`. Once the unit is enabled, a stopped
MMDVMHost is `FAIL ... (mmdvmhost.service is enabled; see sudo gospot log mmdvmhost)`;
with the marker but the unit disabled it is `FAIL ... (dstar-radio.mmdvmhost is
configured but not enabled: sudo systemctl enable --now mmdvmhost.service)`.
With the D-StarRepeater controller `modem` is `SKIP` (it reads MMDVMHost).

```text
modem         SKIP    radio not enabled yet (Configuration > Apply)
DMR master    SKIP    radio not enabled yet (Configuration > Apply)
host files    FAIL    DMRIds.dat missing (sudo systemctl start gospot-hostfiles.service)
```

### Logs (sudo)

```sh
sudo gospot log                       # the Live Logs sources (* = the classic default)
sudo gospot log dmrgateway            # the last 64 KiB of today's DMRGateway log
sudo gospot log dmrgateway --day 2026-11-27
sudo gospot log gospot-panel -f       # follow a journal unit (Ctrl-C to stop)
```

### Configuration (sudo)

```sh
sudo gospot config show                       # every control: section, name, value
sudo gospot config show --section dmr
sudo gospot config show dmrColorCode confFREQ
sudo gospot config set dmrColorCode=7
sudo gospot config set MMDVMModeFUSION=ON ysfStartupHost=YSF00001
sudo gospot config set --secret adminPassword  # Remote Access Password, asked twice
echo "$psk" | sudo gospot config set --secret autoapPsk
sudo gospot config set dmrMasterHost=BM_2341_United_Kingdom --secret bmHSSecurity
```

Names are the control names of the Configuration page (`config show` lists
them). Switches take `ON`/`OFF` (also `on`, `1`, `yes`, `off`, `0`, `no`);
selects take the option value or its label. A mode switch that reveals more
controls makes the CLI ask the board for the page with the new switches first
(as the page does), so the revealed controls can be set in the same command.
A DMR Master does the same: choosing a BrandMeister or TGIF master reveals its
Hotspot Security row, and `--secret bmHSSecurity` (or `tgifHSSecurity`) sets
the password in the same Apply (issue #32).
Controls of the separate Remote Access Password form are set on their own.
The reply names the files changed and the services restarted:

```
Changed    dmrgateway, mmdvmhost
Restarted  dmrgateway.service, mmdvmhost.service
```

### Setup (sudo)

```sh
sudo gospot setup          # Quick Setup in the terminal
sudo gospot setup --yes    # the same, without the final "Apply?" question
```

The steps of the admin page's Quick Setup (WIZ-01,
[OPERATION § 4.18](OPERATION.md#418-quick-setup)) as questions: Node callsign
(the factory one is refused), CCS7/DMR ID with the RadioID name, time zone,
Radio/Modem Type, Simplex or duplex and the frequencies, the modes (a comma
separated list: `dmr, ysf, dstar, p25, nxdn, m17, pocsag`) and the essential
controls of each, the admin password (required while it is the factory
`raspberry`, read twice without echo), then the board's plan (every key *was
→ will be*, secrets masked) and, after `yes`, one Apply, an optional profile
and the password last. Enter keeps the value in brackets, `?` lists the
choices of a list, Ctrl-D cancels before anything is written. Like the page it
posts the Configuration form (previews, `"plan": true`, Apply), so the board's
rules decide what is written. It needs a terminal; scripts use `config set`.

### Expert (sudo)

```sh
sudo gospot expert get mmdvmhost                    # Quick Edit: every section and key
sudo gospot expert get mmdvmhost DMR ColorCode      # one value
sudo gospot expert set mmdvmhost DMR ColorCode=5
sudo gospot expert set dmrgateway "DMR Network 1" --secret Password
sudo gospot expert get --full dmrgateway            # Full Edit text (secrets masked)
sudo gospot expert edit cron                        # Full Edit in $VISUAL/$EDITOR
sudo gospot expert edit rssidat --from rssi.dat     # or --from - (stdin)
sudo gospot css show
sudo gospot css set Background Page=1a1a1a
sudo gospot css reset --yes
sudo gospot keys show
sudo gospot keys set bm key apikey < bm-key.txt     # the key from stdin
```

Quick Edit files: `mmdvmhost`, `dmrgateway`, `ysfgateway`, `p25gateway`,
`nxdngateway`, `dapnetgateway`, `ircddbgateway`, `dstarrepeater`,
`timeserver`, `starnetserver` (the flat files have one section named after the
file). Full Edit files: `dmrgateway`, `gospot-remote`, `wpaconfig`, `cron`,
`rssidat`. Quick Edit changes existing keys only, as the page. `expert edit`
opens a private (`0600`) temporary copy and posts it only if it changed.

### Radio (sudo)

```sh
sudo gospot link YSF YSF00001         # YSF, P25, NXDN, M17: a target of the link manager
sudo gospot link M17 M17-M17 --room C
sudo gospot unlink YSF
sudo gospot link dstar "M1ABC  B" REF001 C
sudo gospot unlink dstar "M1ABC  B"
sudo gospot links --managers          # the link managers that apply, with their targets
sudo gospot bm static                 # the peer's static and dynamic talkgroups
sudo gospot bm static add 2341        # simplex: slot 0; duplex: --slot 1|2
sudo gospot bm static delete 2341
sudo gospot bm drop dynamic           # or: bm drop qso
sudo gospot bm key < bm-key.txt       # BrandMeister API v2 key from stdin
sudo gospot tgif static
sudo gospot tgif static add 31665 --slot 2
sudo gospot tgif dynamic set 31665 --slot 1
sudo gospot tgif dynamic unlink --slot 1
sudo gospot tgif legacy link 31665    # boards without a TGIF token
sudo gospot calibrate                 # MMDVMCal session, keys from stdin
sudo gospot calibrate status
sudo gospot calibrate offset -150     # writes [Modem] RXOffset (and TXOffset)
sudo gospot jitter brandmeister       # or dmrplus, hblink; none = DMR+
```

`calibrate` starts MMDVMCal (MMDVMHost is stopped meanwhile), prints its output
and sends each line you type: `q` quit, `k` `b` `J` `j` `n` `f` `F` as on the
Calibration page, `z 25|50|100` the step, `e <Hz>` the frequency. End of input
or Ctrl-C sends `q`; the board restarts MMDVMHost.

### Maintenance (sudo)

```sh
sudo gospot backup                    # GoSpot_Config_<host>_<date>.zip in the current directory, 0600
sudo gospot backup -o /root/before-change.zip
sudo gospot restore /root/before-change.zip --yes
sudo gospot update --yes              # host files and packages, prints the log until it ends
sudo gospot power reboot --yes        # or shutdown
sudo gospot factory-reset             # asks for RESET; --yes in scripts
sudo gospot wifi                      # backend, interface, country, networks (no PSK)
sudo gospot wifi scan
sudo gospot wifi add Field            # the PSK from the prompt or stdin; --open for none
sudo gospot wifi remove Club
sudo gospot wifi country UA
sudo gospot wifi reset --yes          # may cut your own Wi-Fi session
```

### Profiles (sudo)

```sh
sudo gospot profiles                              # * active, *+ active and modified since
sudo gospot profiles save "BM 438.800" --description "DMR, CC1"
sudo gospot profiles preview "BM 438.800"         # what an apply would change
sudo gospot profiles apply "BM 438.800" --yes
sudo gospot profiles update "BM 438.800" --yes     # store the current settings in it (asks first)
sudo gospot profiles pin "BM 438.800"             # pinned first in lists, the admin header menu and /kiosk
sudo gospot profiles unpin "BM 438.800"
sudo gospot profiles export "BM 438.800" -o bm.json
sudo gospot profiles import bm.json --name "BM copy"
sudo gospot profiles delete "BM copy" --yes
```

A profile is named by its name (case does not matter) or its id. The list
shows pinned profiles first (`PIN` column).

### Anything else

```sh
gospot hoseline 91 | aplay -t raw -f MU_LAW -r 8000   # BrandMeister Hoseline, 8 kHz mu-law
gospot api /api/dashboard                              # any status panel route
sudo gospot api /manage/api/system                     # any management route, JSON pretty-printed and masked
echo '{"revision":"…","form":{},"preview":true}' | sudo gospot api -X POST /manage/api/configure --data -
```

`api` takes the routes of [API.md](API.md); `POST` gets the CSRF token and the
`Origin` like every other write. Binary replies (the backup) are refused; use
the dedicated command.

## 6. What the CLI cannot do yet

The CLI does not add write paths of its own. Where the management API has no
route, the command says so and exits `1`:

| Command | Why |
| --- | --- |
| `service start`, `service stop`, `service restart` | The management API has no route to start, stop or restart a service: the dashboard restarts services only as part of a configuration change (Apply, Quick Edit, restore, profiles). `service list` works. |

Not in this version, although the API has a route (use `gospot api` meanwhile):
the modem firmware flash (`/manage/api/expert/fw`), the station settings form
(`/manage/api/config`), the DMR services and protocol editors
(`/manage/api/services`, `/manage/api/protocols`).

## 7. Shell completion

```sh
source <(gospot completion bash)     # or put it in ~/.bashrc
source <(gospot completion zsh)
```

## 8. How it is tested

* **Go unit tests** (`panel/cli_test.go`, part of `go test ./...`): argument
  parsing and usage errors; every write command against a fixture HTTPS server
  that checks the login, the method and path, the `Origin`, the CSRF cookie and
  header and the content type, and compares the exact JSON body with the body
  the page sends; the pinned certificate (another one is refused before
  anything is sent); refusals without `--yes`; secrets refused in arguments,
  read from stdin and absent from every output and every command the CLI runs.
* **The isolated stand**, `dashboard/qa/real-write/run.sh --cli` (see
  [BUILD.md](BUILD.md#the-isolated-chromium-stand-qareal-write)): inside the container the CLI
  and the page change the same parameters — Configuration Colour Code
  `1 → 7`, Quick Edit `[DMR] ColorCode 1 → 5`, the BrandMeister API key — and
  the results are byte-identical, with the same restarts; the page shows the
  value the CLI wrote; an invalid value is `422` with nothing written; without
  sudo the management commands refuse; destructive commands refuse without
  `--yes`. While it runs, every process command line and environment of the
  container is sampled: the API key and the admin password appear in none of
  them, nor in the CLI's output or the service logs.
* **The package** (`scripts/test-deb-entry`): `/usr/bin/gospot` is the
  expected wrapper and the packaged ARM binary answers `cli version` with the
  package version.
