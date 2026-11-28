# GoSpot — Troubleshooting

Real problems, the checks that identify them, and the commands to run. Every
path, unit name and log string below was taken from the code and packaging
that ships; nothing here is guessed.

Commands are shown as you would type them on the board over SSH. Where a
command needs root it is written with `sudo`.

---

## 0. The first five minutes

Before chasing anything specific, get the shape of the problem.

```sh
# Is the dashboard itself alive?
systemctl status gospot-stage gospot-panel gospot-wizard --no-pager

# Which controller is configured? (exactly one of these should exist)
ls -l /etc/dstar-radio.*

# What is running, and what is merely "enabled"?
systemctl list-units 'mmdvmhost*' 'dmrgateway*' '*gateway*' 'gospot-*' --all --no-pager

# Today's controller log (UTC date in the file name)
sudo tail -n 50 /var/log/gospot/MMDVM-$(date -u +%F).log
```

Three facts explain most "nothing works" reports:

1. **The radio services ship disabled.** The `gospot-radio` package enables
   only the host-file timers (`gospot-hostfiles.timer`,
   `gospot-hostfiles-missing.timer`). Nothing transmits until the first
   Configuration Apply with a Radio/Modem Type and a mode on enables
   `mmdvmhost.service` and `gospot-watchdog.service`, or you enable them
   yourself.
2. **The dashboard cannot start or stop services.** It only restarts them as
   a side effect of saving a setting (and enables the controller once, as
   above). A service that is not enabled does not come back after a reboot.
3. **A service handler can "succeed" without starting anything** — see the
   next section. `systemctl start` returning 0 is not proof that the daemon
   is running.

### Configuration shows no MMDVMHost section

**What you see.** Configuration lists only Gateway Hardware Information,
Control Software, General Configuration, Firewall and Remote Access Password:
no **MMDVMHost Configuration**, no mode switches, no **Radio/Modem Type**, no
DMR/YSF/... sections; the dashboard may say `No Mode Defined...`.

**Why.** Neither controller marker exists. The page shows the MMDVMHost
sections only while `/etc/dstar-radio.mmdvmhost` exists, as the classic page
does. Images and packages before the fix of issue #28 (GoSpot 0.12.6 and
older) did not create it.

**The check.**

```sh
ls -l /etc/dstar-radio.*     # "No such file or directory": no marker
```

Do not `cat` a marker you did not create: it can hold the BrandMeister hotspot
password.

**The fix.** Any of these:

- install or upgrade `gospot-radio` with the fix (`sudo apt install
  gospot-radio`): its postinst creates the MMDVMHost marker when neither exists;
- in Configuration, leave **Control Software** at MMDVMHost and press *Apply
  Changes*: that creates the marker;
- by hand: `printf '[Modem]\nHardware=\n' | sudo install -m 0644 -o root -g
  root /dev/stdin /etc/dstar-radio.mmdvmhost` (only when neither marker
  exists).

Then reload Configuration, pick **Radio/Modem Type** and the modes, and apply.

### MMDVMHost does not start

**What you see.** Modes are on, but the Modes Enabled cells stay red, Live
Logs show nothing new, and `systemctl status mmdvmhost` says `failed`
(`Main process exited, code=dumped, status=6/ABRT` or `status=1/FAILURE`),
`activating (auto-restart)`, or `inactive` with `mmdvmhost: not started:
...`. The dashboard and `/kiosk` show `MMDVMHost not running since ...:
<last error>` once the network status monitor has seen it three times;
`sudo gospot doctor` fails the `modem` check with the same last error.

Before the fix of issue #30 (GoSpot 0.12.6 and older) the unit was
`Type=forking`: MMDVMHost's parent exited 0 before the daemon died, so
systemd logged `Started` and `Deactivated successfully`, nothing was
restarted and nothing showed the reason.

**Why.** The usual one on a fresh board: no **Radio/Modem Type** was chosen,
so `/etc/mmdvmhost` `[Modem]` has `Port=` but no `UARTPort=`. MMDVMHost then
aborts: `UARTController.cpp:237: CUARTController::CUARTController(...):
Assertion `!device.empty()' failed.` Since #30 Configuration refuses such an
Apply, the clean configuration carries `UARTPort=`, and the unit's start
condition refuses to start MMDVMHost with an empty `UARTPort`. Other causes:
a modem that does not answer on its port (section 2), a configuration
MMDVMHost cannot read.

**The check.**

```sh
systemctl status mmdvmhost.service --no-pager          # failed? its last lines
journalctl -u mmdvmhost.service -b -n 20 --no-pager    # the assertion, the condition's reason
sudo grep -A4 '^\[Modem\]' /etc/mmdvmhost             # Port, Protocol, UARTPort
grep '^Hardware=' /etc/dstar-radio.mmdvmhost           # the chosen modem type (do not cat the file: passwords)
sudo tail -n 20 /var/log/gospot/MMDVM-$(date -u +%F).log
systemctl is-enabled mmdvmhost.service gospot-watchdog.service
```

**The fix.** In Configuration, **General Configuration**, choose the
**Radio/Modem Type** and press *Apply Changes*: that writes `Protocol=uart`,
`UARTPort=` and the port of the modem into `/etc/mmdvmhost`, restarts
MMDVMHost and enables `mmdvmhost.service` and `gospot-watchdog.service`.
If the modem type was chosen on an older version but `UARTPort` is still
missing, choose it again (any Apply with the row showing the modem rewrites
the keys). A failed unit restarts by itself every 5 seconds; after fixing the
cause by hand, `sudo systemctl restart mmdvmhost.service`.

### Cannot log in over SSH

**What you see.** `Permission denied, please try again.` at the password
prompt, or, after you flashed the card again, `WARNING: REMOTE HOST
IDENTIFICATION HAS CHANGED!` and no prompt at all.

**Why and the fix.**

- **The account on the image is `gospot`**, password `raspberry` until you
  change it: `ssh gospot@gospot.local` (or the board's IP address). The
  classic Pi-Star account name, `pi` and `root` do not exist or do not take a
  password. If you set a user in Raspberry Pi Imager's customisation screen,
  log in with that one.
- **Configuration → Remote Access Password changes the SSH password too**:
  after you set it there, the old password no longer works over SSH either.
  On a board installed from packages on your own Raspberry Pi OS the `gospot`
  package creates no login account; you keep your own, and the form names the
  SSH account only when the board has a `gospot` account.
- **A reflashed board has new SSH host keys** (each board generates its own
  on the first boot), so your computer still remembers the old ones. Remove
  them and connect again, comparing the new fingerprint if you can:

  ```sh
  ssh-keygen -R gospot.local
  ssh-keygen -R 192.168.1.50     # the address you used
  ssh gospot@gospot.local
  ```

### The dashboard shows "unknown" after a radio INI was edited by hand

**What you see.** The master or a mode reads `unknown` on the dashboard,
`gospot status` names `config: /etc/mmdvmhost`, or a gateway's link manager
is missing, right after a radio INI was replaced by hand (an editor that
writes a new file, `cp`, an old backup unpacked over it).

**Why.** Since SEC-01 the radio INIs and the controller markers are
root:`gospot-radioconf` `640`: other accounts cannot read the passwords in
them, and the GoSpot services read them through that group. A file written
by hand as `root:root 600` or `640` closes it to GoSpot too.

**The check and the fix.**

```sh
stat -c '%n %U:%G %a' /etc/mmdvmhost /etc/dmrgateway /etc/ysfgateway /etc/dstar-radio.*
systemctl show -p SupplementaryGroups gospot-panel gospot-wizard gospot-stage
# give a file back to the group, without opening it to everyone
sudo chgrp gospot-radioconf /etc/mmdvmhost && sudo chmod 640 /etc/mmdvmhost
```

Do not "fix" it with `644`: that hands the Hotspot Security password to every
local account. Editing through Configuration, Expert or `sudo gospot config
set` keeps the owner and mode; see [FILES.md](FILES.md#radio).

---

## 1. A service does not start — the M1ABC default-callsign guard

### What you see

```
$ sudo systemctl start ysfgateway.service
$ echo $?
0
$ systemctl is-active ysfgateway.service
active
$ pgrep YSFGateway
$                       # nothing
```

The unit reports success, the dashboard's **Network Status** cell for that
mode is **red**, the matching side table reads `Service Not Started`, and
the link manager for that mode may not appear at all.

### Why

Each radio unit starts its daemon only when the classic start conditions
hold (`ExecCondition=/usr/share/gospot-radio/gospot-radio-condition <name>`).
When one fails, the unit **stays inactive without an error** — deliberately,
so an unconfigured node stays silent instead of transmitting rubbish — and
the reason goes to the unit's journal:

```sh
journalctl -u ysfgateway -n 5 --no-pager
# ... ysfgateway: not started: the configuration is a placeholder
```

The check that catches almost everyone is the default-callsign guard. The
handler greps its whole configuration file, case-insensitively, for the
Pi-Star placeholder callsign `M1ABC` — and for several services also the
placeholder ID `1234567` — and gives up if it finds either. GoSpot adds the
word `NOCALL`, the callsign of its own default configurations
(`gospot-defaults.zip`), for every service in the table below:

```sh
if [[ $(egrep -h -i "1234567|M1ABC" ${CONFIG} | wc -l) -gt 0 ]]; then
  exit 0;
fi
```

Which service checks which file and which placeholders:

| Unit | Configuration file checked | Placeholders that block the start |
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

`mmdvmhost.service` has **no** such guard, so MMDVMHost will start on a
default configuration — which is why you can see a working dashboard with
every gateway silent. Its own pre-flight is different: it refuses to start
unless `/etc/dstar-radio.mmdvmhost` exists, and refuses if
`/etc/dstar-radio.dstarrepeater` exists or `dstarrepeaterd` is running.

The archive the node seeds its configuration from (`gospot-defaults.zip`)
names the callsign `NOCALL`, and boards set up by earlier versions carry the
Pi-Star `M1ABC` (`Description=M1ABC_GoSpot` in `[Info]`), so a file that has
never been through the Configuration page is blocked by definition.

### The check

```sh
# Which configuration files still hold a placeholder?
sudo grep -rniE 'M1ABC|NOCALL|1234567|TOPSECRET' /etc/mmdvmhost /etc/dmrgateway \
  /etc/ysfgateway /etc/p25gateway /etc/nxdngateway /etc/m17gateway \
  /etc/dgidgateway /etc/aprsgateway /etc/dapnetgateway /etc/ircddbgateway \
  /etc/timeserver /etc/dstarrepeater /etc/ysf2* /etc/dmr2* /etc/nxdn2dmr

# Ask the start conditions directly: exit 1 and the reason when they fail
sudo /usr/share/gospot-radio/gospot-radio-condition ysfgateway; echo "exit=$?"   # 0: would start; else prints why not
pgrep -a YSFGateway
```

### The fix

Do it from the dashboard, not with an editor — the Configuration page writes
the callsign and the ID into every file that needs them in one pass.

1. Open `https://<host>:8788/manage/#configuration`.
2. In **General Configuration** set `Node Callsign:` to your own callsign
   and `CCS7/DMR ID:` to your own DMR ID (and `NXDN ID:` if you use NXDN).
3. Press **`Apply Changes`**. The page reloads and the radio services are
   restarted.
4. Re-check that nothing is left:

```sh
sudo grep -rniE 'M1ABC|NOCALL|1234567' /etc/mmdvmhost /etc/dmrgateway /etc/ysfgateway
sudo systemctl restart ysfgateway.service
pgrep -a YSFGateway
```

`DAPNETGateway` additionally needs its own key: set `DAPNET AuthKey:` in
**POCSAG Configuration**, otherwise the placeholder `TOPSECRET` keeps it
down.

If a placeholder survives in a file the Configuration page does not write,
fix it in **Expert → Quick Edit** for that file, or over SSH.

### A trap worth knowing

The guard is a plain substring match over the whole file, so a legitimate
value that happens to contain `1234567` — a DMR ID like `12345670`, a
frequency, a talkgroup — will also block the service, with no message
anywhere. If a gateway refuses to start and you are sure the callsign is
right, grep for `1234567` and look at what actually matched.

---

## 2. The modem does not answer

### What you see

On the dashboard, `Trx` shows `OFFLINE`, or `FW` and `TCXO` never appear.
Nothing is ever heard on RF.

### The check

```sh
# Is MMDVMHost running at all?
pgrep -a MMDVMHost
systemctl status mmdvmhost.service --no-pager

# What does it say about the modem?
sudo grep -aE 'Opening the MMDVM|MMDVM protocol version|modem' \
  /var/log/gospot/MMDVM-$(date -u +%F).log | tail -n 30

# Which port is configured?
sudo sed -n '/^\[Modem\]/,/^\[/p' /etc/mmdvmhost

# What serial devices does the board actually have?
ls -l /dev/ttyAMA* /dev/ttyACM* /dev/ttyUSB* /dev/ttyS* 2>/dev/null

# Ask the Pi-Star modem probe (stop MMDVMHost first: it owns the port)
sudo systemctl stop mmdvmhost.service
sudo /usr/local/sbin/gospot-findmodem
sudo systemctl start mmdvmhost.service
```

`gospot-findmodem` probes `/dev/ttyAMA*`, `/dev/ttyACM*`, `/dev/ttyS*` and
`/dev/ttyUSB*` and prints a line like
`Detected MMDVM_HS Port: /dev/ttyAMA0 (GPIO) Baud: 115200 Protocol: V1`.

### The log lines that matter

A healthy modem produces, once per start:

```
MMDVM protocol version: 1, description: MMDVM_HS_Hat-v1.5.2 20201108 14.7456MHz ...
```

That line is also where the dashboard's `FW` and `TCXO` rows come from — if
they are blank, MMDVMHost never got this far. These are the failures:

| Log line | Meaning |
|---|---|
| `Cannot open the modem device` | Wrong `[Modem] Port`, or the device is not present, or another process holds it. |
| `No response from the modem` / `No reply from the modem` | The port opened but nothing answered: wrong port, wrong wiring, UART not enabled, or the serial console still owns the UART. |
| `The MMDVM is not responding` | The modem stopped answering while running. |
| `Unable to read the firmware version after six attempts` | Same, during start-up. |
| `Error when reading from the modem` | Serial errors — cabling, power, baud rate. |
| `Received a NAK to the SET_… command from the modem` | The firmware refused a setting: usually a mode the firmware does not support. |
| `MMDVM protocol version: 2, unsupported` | Firmware too new or too old for this MMDVMHost. |
| `Closing the MMDVM` | MMDVMHost gave up and released the modem. |
| `The modem is answering again` | It recovered. |

### The fix

* **Wrong port.** Set `Radio/Modem Type:` in **Configuration → General
  Configuration** — it writes `[Modem] Port`, `Protocol`, `UARTPort` and the
  baud rate together. Choosing a GPIO entry for a USB stick (or the other
  way round) is the usual mistake; so is picking the wrong TCXO frequency.
* **The UART is taken.** A GPIO modem is `/dev/ttyAMA0` at 115200 baud, and
  it only works if the serial console is off and the UART is enabled. On
  Raspberry Pi OS the boot files are `cmdline.txt` and `config.txt` in
  `/boot/firmware/` (older releases: `/boot/`). Remove any
  `console=serial0,115200` from `cmdline.txt`, make sure `enable_uart=1` is
  in `config.txt`, and reboot. Confirm nothing else is listening:
  `systemctl is-enabled serial-getty@ttyAMA0.service`.
* **Another process has the port.** Calibration holds the modem while it
  runs. `sudo fuser -v /dev/ttyAMA0` shows who has it; see §12 if a
  calibration session was left behind.
* **Firmware mismatch.** Flash the right firmware from
  **Expert → FW** (`/manage/#expert-tool-fw`) and watch
  `/var/log/gospot/gospot_modemflash.log`.

### It answers, but nothing is heard

**What you see.** `FW` and `TCXO` are shown, so the modem answers, but when
you transmit from your radio `Trx` stays `Listening` and nothing appears in
Local RF Activity, or calls appear with a high `BER`.

**The check.**

```sh
# Does MMDVMHost see anything from RF at all?
sudo grep -a 'received RF' /var/log/gospot/MMDVM-$(date -u +%F).log | tail -n 10

# The frequencies and offsets the modem uses
sudo grep -E '^(RXFrequency|TXFrequency|RXOffset|TXOffset|RXLevel|TXLevel)=' /etc/mmdvmhost
```

**What to look at, in this order.**

* **The frequency.** Your radio transmits on the hotspot's `Rx` and listens
  on its `Tx` (Radio Info on the dashboard); in simplex both are the same.
  A split of exactly 1 Hz is GoSpot's own duplex default, not a real split
  (the Profiles page warns about it): set the real RX and TX in
  **Configuration → General Configuration**.
* **The mode on both sides.** The mode is switched on in **MMDVMHost
  Configuration** and the radio is in the same mode. For DMR the radio's
  colour code must be the hotspot's **DMR Colour Code**, and a simplex
  hotspot works on time slot 2 (Simplex writes `Slot1=0`).
* **The frequency offset.** Many hotspot boards need an RX offset. Use
  **Calibration** ([OPERATION.md section 8](OPERATION.md#8-calibration)):
  start the BER test of your mode, transmit, move the **Offset** until the
  BER is lowest and press **Save Offset**, which writes `[Modem] RXOffset`.
* **The antenna and the distance.** An antenna must be fitted; a radio at
  full power right next to the hotspot can overload it, so try low power and
  a metre or two of distance.
* **High BER only.** Usually the offset again; then the levels
  (`RXLevel`/`TXLevel`, **Expert → Quick Edit → MMDVMHost**).

---

## 3. DMR does not log in to the master

### What you see

The `DMR Net` cell in **Network Status** is **yellow** (the daemon runs but
the last login failed) or **red** (the daemon is not running at all).
Last Heard shows RF calls but no network calls.

### Which file to look in

It depends on how DMR is wired, which you can read off the configuration:

```sh
sudo sed -n '/^\[DMR Network\]/,/^\[/p' /etc/mmdvmhost
```

* `Type=Gateway`, or an `Address` of `127.0.0.1`, means MMDVMHost talks to
  **DMRGateway** on the loopback, and the real masters are the
  `[DMR Network 1…6]` and `[XLX Network]` sections of `/etc/dmrgateway`:

```sh
sudo sed -n '/^\[DMR Network 1\]/,/^\[/p' /etc/dmrgateway
sudo sed -n '/^\[XLX Network\]/,/^\[/p' /etc/dmrgateway
```

* Anything else means MMDVMHost connects **directly**, and `Address`,
  `Port`, `Password` and `Options` in `/etc/mmdvmhost [DMR Network]` are
  what matter.

### The check

```sh
# The gateway's own log, if DMR goes through DMRGateway
sudo tail -n 60 /var/log/gospot/DMRGateway-$(date -u +%F).log

# MMDVMHost's side
sudo grep -aE 'DMR, (Opening|Closing) DMR Network|Logged into the master|Login to the master' \
  /var/log/gospot/MMDVM-$(date -u +%F).log | tail -n 20

# Can the board even reach the master?
getent hosts <master-hostname>
ping -c3 <master-hostname>
```

### The log lines that matter

Success:

```
<Network>, Logged into the master successfully
<Network>, Logged into the master via DTC protocol successfully
```

Failure:

| Log line | Meaning |
|---|---|
| `Could not lookup the address of the master` | DNS. Check `/etc/resolv.conf` and your uplink. |
| `Socket has failed, retrying connection to the master` | No route, or a firewall blocking the UDP port (62031 for most masters). |
| `Login to the master has failed, retrying login ...` | Wrong password or wrong peer ID. |
| `Connection to the master has timed out, retrying connection` | Packets going out but nothing coming back — NAT or a blocked port. |
| `Master is closing down` | The master dropped you, often because the same ID logged in elsewhere. |
| `Opening DMR Network` but nothing after it | Still trying; wait a few seconds and re-read. |

### The fix

* **Wrong password.** For BrandMeister that is the Hotspot Security
  password from BrandMeister SelfCare, set in
  **Configuration → DMR Configuration** as `BM Hotspot Security` (in
  gateway mode) or `Hotspot Security` (direct). It is not the dashboard
  password and not the BrandMeister API key. Leave the field empty to use
  the host list's default password.
* **Wrong or duplicated ID.** `CCS7/DMR ID:` in **General Configuration**
  must be your own registered ID. If you run more than one hotspot on the
  same ID, give each one a different **ESSID** (`BrandMeister Network ESSID`
  or `DMR ESSID`); two peers with the same ID will keep kicking each other
  off, which looks exactly like `Master is closing down`.
* **Wrong master.** Re-pick it in `DMR Master` and apply; the dashboard
  writes the address, port and password from the host list in one go.
* **Stale host list.** If your master is not in the drop-down at all, the
  host list is out of date — see §8.

---

## 4. The YSF, P25, NXDN or M17 gateway is silent

### What you see

The mode's **Network Status** cell is red, or the side table shows
`Service Not Started` or `Not Linked`, or the link manager for that mode is
missing from the admin dashboard.

### The check

```sh
# Running?
pgrep -a YSFGateway P25Gateway NXDNGateway M17Gateway

# Why not? (the handler may have exited 0 — see §1)
sudo /usr/share/gospot-radio/gospot-radio-condition ysfgateway; echo "exit=$?"   # 0: would start; else prints why not

# Its own log
sudo tail -n 60 /var/log/gospot/YSFGateway-$(date -u +%F).log

# Remote commands must be on, or the link manager will not be shown
sudo sed -n '/^\[Remote Commands\]/,/^\[/p' /etc/ysfgateway

# Are the host lists there and recent?
ls -l /usr/local/etc/YSFHosts.txt /usr/local/etc/FCSHosts.txt \
      /usr/local/etc/P25Hosts.txt /usr/local/etc/NXDNHosts.txt \
      /usr/local/etc/M17Hosts.txt
```

### The usual causes

1. **The mode is not enabled in MMDVMHost.** The link manager and the
   network cell both key off `[System Fusion Network] Enable`,
   `[P25 Network] Enable`, `[NXDN Network] Enable`, `[M17 Network] Enable`
   in `/etc/mmdvmhost`. Turn the mode on in
   **Configuration → MMDVMHost Configuration**.
2. **The service was never enabled.** `sudo systemctl enable --now
   ysfgateway.service`.
3. **The M1ABC guard.** See §1 — `ysfgateway`, `p25gateway` and
   `dgidgateway` check for `M1ABC`; `nxdngateway` and `m17gateway` check for
   `M1ABC` and `1234567`.
4. **Remote commands off.** The link manager for a mode is shown only when
   that gateway has `[Remote Commands] Enable=1` and a valid `Port`. Without
   it the page simply omits the manager, with no explanation. Set it in
   **Expert → Quick Edit** for that gateway.
5. **Missing host list.** With no `YSFHosts.txt` the drop-down keeps only
   the built-in `None` and `Parrot` entries. See §8.
6. **The gateway works but writes no log**, so nothing explains what it
   linked to. See [A gateway has no log](#a-gateway-has-no-log) in §5.

### D-Star: the gateway is silent

```sh
pgrep -a ircddbgatewayd
sudo /usr/share/gospot-radio/gospot-radio-condition ircddbgateway; echo "exit=$?"   # 0: would start; else prints why not
sudo tail -n 40 /var/log/gospot/Links.log
sudo tail -n 40 /var/log/gospot/Headers.log
ls -l /usr/local/etc/DPlus_Hosts.txt /usr/local/etc/DExtra_Hosts.txt \
      /usr/local/etc/DCS_Hosts.txt /usr/local/etc/XLXHosts.txt
```

Specific to D-Star:

* `ircddbgateway.service` carries the `M1ABC`/`1234567` guard on
  `/etc/ircddbgateway` — the gateway callsign has to be yours.
* The **D-Star Link Manager** needs ircDDBGateway's remote control. Set
  `Remote Password:` in **Configuration → D-Star Configuration**; the
  manager drives `/usr/local/bin/remotecontrold` with that password and
  answers `ircDDBGateway Remote Control is not enabled` if
  `remoteEnabled` is not `1`, or `remotecontrold could not be started` if
  the binary is missing.
* `CCS_Hosts.txt` is **never downloaded** by the host-file updater, so
  `/usr/local/etc/ircddbgateway/CCS_Hosts.txt` may be a dangling symlink.
  That is expected and does not affect reflector linking.
* With the MMDVMHost controller the reflector-link list is admin-only; CCS
  and StarNet panels are also shown on the public dashboard.
* `Active Starnet Groups` appears only when at least one StarNet callsign is
  configured, and the panel reads `/var/log/gospot/STARnet.log`. Note that
  `gospot-radio` installs no `starnetserver.service`, so StarNet groups
  cannot be run as a service on this build.

---

## 5. Where the logs are

### Files under `/var/log/gospot`

| File | What it is |
|---|---|
| `MMDVM-<YYYY-MM-DD>.log` | MMDVMHost. The date is **UTC**. |
| `DMRGateway-<YYYY-MM-DD>.log` | DMRGateway. |
| `YSFGateway-…`, `P25Gateway-…`, `NXDNGateway-…`, `M17Gateway-…`, `DAPNETGateway-…` | The per-mode gateways; also where the dashboard reads the current link from. |
| `dstarrepeaterd-<date>.log` / `DStarRepeater-<date>.log` | The D-StarRepeater controller. |
| `Links.log`, `Headers.log`, `STARnet.log` | ircDDBGateway: reflector links, D-Star headers, StarNet groups. The D-Star dashboard panels read these. |
| `gospot_update.log` | The **Update** page. |
| `gospot_modemflash.log` | **Expert → FW**. Cleared when a flash starts. |
| `gospot_icmptest.log` | **Expert → Jitter Test**. Cleared when a test starts. |

The keeper logbook is elsewhere: `/var/gospot-keeper/gospot-keeper.log`.

```sh
ls -lt /var/log/gospot/ | head -n 25
sudo tail -f /var/log/gospot/MMDVM-$(date -u +%F).log
```

The directory is `root:mmdvm` mode `0775` so the radio user can write to it.
If a log is missing, check that first:

```sh
ls -ld /var/log/gospot
```

### The journal

The dashboard's own services log to journald:

```sh
sudo journalctl -u gospot-stage -n 100 --no-pager     # operator UI, :8789
sudo journalctl -u gospot-panel -n 100 --no-pager     # data API, :8787
sudo journalctl -u gospot-wizard -n 100 --no-pager    # admin UI, :8788
sudo journalctl -u gospot-hostfiles -n 100 --no-pager # host-file updates
sudo journalctl -u gospot-watchdog -n 100 --no-pager
sudo journalctl -u gospot-remote -n 100 --no-pager
```

The radio services normally log to the files above, but they also go through
systemd, so `journalctl` sees the handler's own output:

```sh
sudo journalctl --utc -u mmdvmhost -u dmrgateway --since '15 minutes ago' --no-pager
sudo journalctl -u ysfgateway -u p25gateway -u nxdngateway -u m17gateway -b --no-pager
```

Transient units are worth knowing about: a firmware flash runs as
`gospot-modem-flash.service`, an update as `gospot-native-update.service`,
and power-off as `gospot-power-reboot` / `gospot-power-poweroff`.

```sh
sudo journalctl -u gospot-native-update -n 100 --no-pager
sudo journalctl -u gospot-modem-flash -n 100 --no-pager
```

### What to look at in Live Logs

**Live Logs** (`/manage/#logs`) is the single most useful page, because it
is the controller's own log appended in real time. Two things to remember:

* It starts at the **current end** of the file and only shows what arrives
  after you open it. Press an obvious action — key up on RF, or restart a
  service — and watch.
* It picks the file by UTC date. Just after local midnight, "today's" file
  may still carry yesterday's date; that is normal, not an empty log.

What to look for, in order:

1. `MMDVM protocol version: …, description: …` — the modem answered. No
   such line means §2.
2. `<Network>, Logged into the master successfully` — the DMR master
   accepted you. A `Login to the master has failed` line means §3.
3. `DMR Slot N, received RF voice header from <call> to TG <n>` — your radio
   is reaching the modem. If you key up and nothing appears at all, the
   problem is RF or the modem, not the network.
4. `DMR Slot N, received network voice header from …` — traffic is coming
   down from the network. Present without the RF line means your
   subscriptions work and your radio does not.
5. `DMR Slot N, received RF end of voice transmission …, BER: x.x%` — the
   quality of your own transmission. Above about 2 % means the frequency or
   the RX offset needs calibrating (§12).

The whole day's file is available from the `Download the log: here` link at
the bottom of the page.

If Live Logs stays empty forever, check that `RADIO_LOG_SOURCE` matches how
the services actually log:

```sh
grep -E '^RADIO_LOG_SOURCE|^GOSPOT_LOG_DIR' /etc/gospot/gospot.conf
sudo sed -n '/^\[Log\]/,/^\[/p' /etc/mmdvmhost
```

Live Logs always reads the **file**, whatever `RADIO_LOG_SOURCE` says. With
`[Log] FileLevel=0` MMDVMHost writes no file and the pane will never fill;
set `FileLevel=1` in **Expert → Quick Edit → MMDVMHost**.

A source greyed out as `no log files` has no `<prefix>-<date>.log` in
`GOSPOT_LOG_DIR`: compare its prefix in `LOG_SOURCES` with the `FileRoot` of
that service's `[Log]` section (and see the next section). If a GoSpot service source (`gospot-panel`
and the like) stays empty, the management
service cannot read the journal; it needs `SupplementaryGroups=systemd-journal`
(shipped in `gospot-wizard.service`):

```sh
systemctl show -p SupplementaryGroups gospot-wizard.service
sudo -u gospot-wizard journalctl -u gospot-panel.service -n 3
```

### A gateway has no log

**What you see.** The service runs and works, but Live Logs offers its log
as `no log today` or `no log files`, with a line under the selector such as
`YSFGateway: file logging is off ([Log] FileLevel=0), so it writes no log
here.` `gospot doctor` reports `radio logging WARN` and names the program.
`ls -lt /var/log/gospot` shows its newest file days old, although the
service was restarted since.

**Why.** MMDVMHost, DMRGateway and the YSF, DGId, P25, NXDN, M17, DAPNET,
APRS gateways and bridges (every `file` source of `LOG_SOURCES`) open their
daily file only with `[Log] FileLevel` of `1` or more. `FileLevel=0`, a
missing key (it counts as 0) or a non-numeric value means no file at all;
the program runs silently. A `FilePath` other than `/var/log/gospot`
(`GOSPOT_LOG_DIR`) puts the file where GoSpot does not look, and a
`FilePath` that does not exist stops the program at start
(`unable to open the log file`).

A common way to get `FileLevel=0`: running a gateway by hand as an ordinary
user (`./YSFGateway /etc/ysfgateway`), which cannot write
`/var/log/gospot`, and setting the level to 0 to make it start. Run it as
the service instead, or with `sudo -u mmdvm`.

**The check.**

```sh
gospot doctor | grep 'radio logging'
for f in /etc/mmdvmhost /etc/dmrgateway /etc/ysfgateway /etc/dgidgateway \
         /etc/p25gateway /etc/nxdngateway /etc/ysf2dmr /etc/ysf2nxdn /etc/ysf2p25; do
  [ -e "$f" ] && printf '%s: ' "$f" && sudo sed -n '/^\[Log\]/,/^\[/p' "$f" | grep -E '^File(Level|Path)=' | paste -sd' '
done
```

**The fix.** Set `FileLevel=1` and `FilePath=/var/log/gospot` in the
program's `[Log]` (**Expert → Quick Edit** for MMDVMHost, DMRGateway,
YSFGateway, P25Gateway, NXDNGateway, DAPNETGateway; `sudo nano` for the
others), then restart that service. A missing `FileLevel` is also added by
the next **Configuration → Apply Changes** that writes anything.

**What GoSpot does by itself, and what it leaves alone.**

* The shipped defaults (`gospot-defaults.zip`, used for new files and by
  Factory Reset) log every program to `GOSPOT_LOG_DIR` at level 1 or more
  (the package build refuses anything else).
* Configuration adds a missing `FileLevel=1` on any Apply that writes. It
  no longer forces YSF2DMR, YSF2NXDN and YSF2P25 to `FileLevel=0` as the
  classic page did.
* The first installation of a gospot package with this fix runs a one-time
  migration (`gospot-configure log-levels` from the postinst): a level of 0
  or none becomes 1, a `FilePath` that is not a directory becomes
  `GOSPOT_LOG_DIR`, and the affected running services restart. The marker
  `/var/lib/gospot/log-levels-migrated` lists what it changed.
* After that a `FileLevel=0` is your choice: GoSpot never turns it back on.
  Only `gospot doctor` and Live Logs keep saying so.

---

## 6. The admin password and the TLS certificate

### Where they live

| File | Mode | What it is |
|---|---|---|
| `/etc/gospot/wizard/admin-password` | `0600 root:root` | The admin password, in clear. Generated at install as 64 random hex characters. |
| `/etc/gospot/wizard/tls-cert.pem` | `0644 root:root` | The self-signed certificate. |
| `/etc/gospot/wizard/tls-key.pem` | `0600 root:root` | Its private key. |

The login name is **`gospot`** (classic Pi-Star used `pi-star`). The admin
service reads the password and the key through systemd credentials at start,
which is why a password change schedules a restart of
`gospot-wizard.service` two seconds later.

### Read the current password

```sh
sudo cat /etc/gospot/wizard/admin-password
```

Do this in a terminal that is not being recorded, and do not paste the value
into a URL, a command line, a log or a bug report.

### Reset the password from the shell

```sh
printf '%s\n' 'a-new-password' | sudo tee /etc/gospot/wizard/admin-password >/dev/null
sudo chmod 0600 /etc/gospot/wizard/admin-password
sudo chown root:root /etc/gospot/wizard/admin-password
sudo systemctl restart gospot-wizard.service
```

Or generate one:

```sh
sudo sh -c 'umask 077; openssl rand -hex 32 > /etc/gospot/wizard/admin-password'
sudo systemctl restart gospot-wizard.service
sudo cat /etc/gospot/wizard/admin-password
```

This changes only the web password. The normal way — **Configuration →
Remote Access Password** — changes the web password **and** the `gospot`
Linux account together. To change only the Linux account:

```sh
sudo passwd gospot
```

The password must be at most 128 characters and must not contain `:` or a
line break; the dashboard also refuses the factory default `raspberry`.

### The certificate

The certificate is self-signed, so every browser will warn once. Verify the
fingerprint over SSH before you accept it, rather than clicking through:

```sh
sudo openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout \
  -fingerprint -sha256 -dates -subject -ext subjectAltName
```

It is RSA 3072, valid 825 days, `CN=<short hostname>`, with
`DNS:<host>`, `DNS:<host>.local` and every IP address the board had at
install time in the SAN. So after you rename the board or move it to a new
subnet, the name or address you type will not be in the certificate any
more. Regenerate it:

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

Check it before trusting it:

```sh
sudo openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout -checkend 0 -ext subjectAltName
```

### The admin page will not load at all

```sh
systemctl status gospot-wizard --no-pager
sudo journalctl -u gospot-wizard -n 50 --no-pager
sudo ss -ltnp | grep -E ':8788|:8789|:8787'
```

`Управление недоступно` (HTTP 503) means the service started but has no
usable password credential — check that `admin-password` exists and is not
empty. A missing or expired certificate stops the service outright, and
`journalctl` will say so.

---

## 7. The dashboard shows no Last Heard

### Where the rows come from

The dashboard does not scan logs per request. One follower feeds the whole
page, and `RADIO_LOG_SOURCE` in `/etc/gospot/gospot.conf` chooses it:

* **`files`** (the shipped default) — it tails
  `/var/log/gospot/MMDVM-<YYYY-MM-DD>.log` and
  `/var/log/gospot/DMRGateway-<YYYY-MM-DD>.log`, by **UTC** date, polling
  twice a second, and attaches to the last 512 KiB of each.
* **`journal`** — it keeps one `journalctl -f` attached to the MMDVMHost and
  DMRGateway units instead.

Only lines in the classic format are accepted — `M: 2026-11-27 06:19:52.211 …`
— so a log written at a different level or in a different format produces no
rows.

### The check

```sh
grep -E '^RADIO_LOG_SOURCE|^GOSPOT_LOG_DIR' /etc/gospot/gospot.conf

# Does today's file exist, and is it growing?
ls -l /var/log/gospot/MMDVM-$(date -u +%F).log
sudo tail -n 5 /var/log/gospot/MMDVM-$(date -u +%F).log

# Can the dashboard account read it?
ls -ld /var/log/gospot
sudo -u gospot-panel head -c1 /var/log/gospot/MMDVM-$(date -u +%F).log >/dev/null && echo readable

# Is MMDVMHost logging to a file at all?
sudo sed -n '/^\[Log\]/,/^\[/p' /etc/mmdvmhost

# Does the API have anything?
curl -fsS 'http://127.0.0.1:8789/api/last_heard.php?num_transmissions=5'
```

### The failure modes

| Symptom | Cause | Fix |
|---|---|---|
| Tables empty, log file missing | `[Log] FileLevel=0`, or `FilePath`/`FileRoot` not `/var/log/gospot` + `MMDVM` | **Expert → Quick Edit → MMDVMHost**, `[Log]` section: `FilePath=/var/log/gospot`, `FileRoot=MMDVM`, `FileLevel=1` |
| Tables empty, file exists and grows | `RADIO_LOG_SOURCE=journal` while the services log to files (or the reverse) | Set it to match, then `sudo systemctl restart gospot-panel gospot-stage gospot-wizard` |
| Tables empty right after a restart | Expected: the follower only attaches to the tail of the file; history is not rebuilt from disk | Wait for the next call |
| Tables empty just after local midnight | The UTC-dated file rolled over | Normal; it fills again |
| `Dashboard data unavailable, retrying…` | The operator page cannot reach the data API | `systemctl status gospot-panel`, then `curl -fsS http://127.0.0.1:8787/api/dashboard \| head -c 200` |
| Rows appear but names are blank | `DMRIds.dat` is missing, or still being parsed in the background | `ls -l /usr/local/etc/DMRIds.dat`, then §8 |
| The kiosk says `Call history unavailable` | The follower has no usable source at all | As above |
| YSF (or P25, NXDN, M17) RF calls are missing while DMR calls show; `Trx` keeps the previous mode while you transmit | GoSpot 0.12.2 or older: the parser did not know these call lines (issue #25) | Upgrade to 0.12.3 or newer ([INSTALL.md section 4](INSTALL.md#4-upgrading)) |

Note that the classic dashboard shows **no warning** when polling fails: it
keeps the last good data on screen. If you suspect it is frozen, compare the
time in the header with the clock, or open `/kiosk`, which states
`Connection lost` explicitly.

`http://<host>:8787/` from another machine gives `Connection refused`: the
status panel listens on the loopback only (`PANEL_LISTEN_ADDRESS=127.0.0.1`,
also after an upgrade). Use the operator page, `curl` on the board, or open it
for the network with `PANEL_LISTEN_ADDRESS=0.0.0.0` (or only the metrics with
`METRICS_LISTEN=0.0.0.0:9101`) and `systemctl restart gospot-panel`
([OPERATION.md section 15.1](OPERATION.md#151-turning-them-on)).

Also note that the modem/master indicators on the legacy status page at
`http://127.0.0.1:8787/` only recognise a DMR network literally named
`GoDMRServer`; on any other network name they stay `unknown`. Use the
dashboard's **Network Status** cells and the log instead.

---

## 8. Host files are out of date

Symptoms: your master or reflector is missing from a drop-down; talkgroup
and operator names are blank on the kiosk; a link request is refused with
`unknown target`; `gospot doctor` says `host files FAIL DMRIds.dat missing
(sudo systemctl start gospot-hostfiles.service)`.

### What should be there

Everything lives in `/usr/local/etc`:

```
DMR_Hosts.txt  YSFHosts.txt  FCSHosts.txt  P25Hosts.txt  NXDNHosts.txt
M17Hosts.txt   XLXHosts.txt  DCS_Hosts.txt DExtra_Hosts.txt DPlus_Hosts.txt
APRSHosts.txt  DMRIds.dat    NXDN.csv
TGList_BM.txt  TGList_P25.txt TGList_NXDN.txt TGList_YSF.txt
nextionGroups.txt nextionUsers.csv
```

### The check

```sh
ls -l --time-style=long-iso /usr/local/etc/*.txt /usr/local/etc/DMRIds.dat /usr/local/etc/*.csv

# When did the timers last run, and when will they run next?
systemctl list-timers 'gospot-hostfiles*' --all --no-pager
systemctl status gospot-hostfiles.timer gospot-hostfiles-missing.service --no-pager
sudo journalctl -u gospot-hostfiles -u gospot-hostfiles-missing -n 50 --no-pager
```

Both timers run `/usr/local/sbin/HostFilesUpdate.sh` as the one-shot
`gospot-hostfiles.service`. `gospot-hostfiles.timer` is the daily run, with
up to two hours of random delay (also after boot), catching up a run missed
while the board was off.

### Missing right after the first boot

`gospot-hostfiles-missing.timer` fetches missing host files a minute after
every boot: on a new image with a network they arrive within a few minutes.
While `DMRIds.dat` or `DMR_Hosts.txt` is missing and the download fails (no
network or DNS yet, the site unreachable), `gospot-hostfiles-missing.service`
retries every `HOSTFILES_MIN_INTERVAL` seconds (10 minutes) for about six
hours; `systemctl status gospot-hostfiles-missing.service` shows `activating
(auto-restart)` in between. If the files are still missing, check the network
(`gospot doctor`: `network`, `DNS`) and start the update yourself (below);
after six hours of failures the daily timer and the next boot try again. On a
board installed from packages, installing or upgrading `gospot-radio` starts
the same download.

### Force a run

From the dashboard: **Update** (`/manage/#update`) runs exactly the same
script, then `apt-get update` and `apt-get upgrade`. From the shell, just
the host files:

```sh
sudo systemctl start gospot-hostfiles.service
sudo journalctl -u gospot-hostfiles -n 50 --no-pager
ls -l --time-style=long-iso /usr/local/etc/DMR_Hosts.txt
```

Or directly, to see the output:

```sh
sudo /usr/local/sbin/HostFilesUpdate.sh; echo "exit=$?"
```

### When it does nothing

`HostFilesUpdate.sh` is GoSpot's own updater (`client/` of
[gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles)). It
downloads from the GoSpot host-file site in `HOSTFILES_BASE_URL` of
`/etc/gospot/gospot.conf` and logs one line per decision:

* **`checked N s ago; nothing to do`.** A run within `HOSTFILES_MIN_INTERVAL`
  seconds of the last full check does nothing. Update now with
  `sudo /usr/local/sbin/HostFilesUpdate.sh --force`.
* **`the host-file site has not changed`.** `manifest.json` was not modified
  since the last run, so nothing needed downloading.
* **`...; host files left as they are`.** The site is unreachable, or a
  download was cut short, had the wrong size or checksum, or took longer than
  `HOSTFILES_TIMEOUT`. The installed files stay exactly as they were. Check
  the site from the board:

```sh
. /etc/gospot/gospot.conf
curl -fsS "$HOSTFILES_BASE_URL/manifest.json" | head -c 300; echo
```

* **`X: not published, keeping the current copy`.** The site does not publish
  that file; your copy stays.
* **Names still blank after an update.** `DMRIds.dat` is large and is parsed
  in the background, so names appear a few seconds after the file changes.
  Check the file is plausible:

```sh
wc -l /usr/local/etc/DMRIds.dat
head -n 3 /usr/local/etc/DMRIds.dat
```

Your own additions in `HOSTFILES_LOCAL_DIR` (`/root`, as on Pi-Star) are
merged in on every run; see the gospot-hostfiles README.

`CCS_Hosts.txt` is not among the downloads — that is by design.

After a host-file update, re-open the Configuration or link-manager page so
the drop-downs are rebuilt. You do not need to restart anything: the
dashboard re-reads a host file whenever its timestamp or size changes.

---

## 9. No space left on the device

### What you see

Services restarting in a loop, `No space to write` in the D-StarRepeater
log, saves failing, the dashboard going blank.

### The check

```sh
df -h /
df -h /var/log
sudo du -xh --max-depth=1 /var/log | sort -h | tail -n 15
sudo du -xh --max-depth=1 /var/log/gospot | sort -h | tail -n 15
journalctl --disk-usage
```

### What the watchdog already does

`gospot-watchdog.service` checks every five minutes and, **when the `/var/log`
volume is over 90 % full**, cleans up on its own:

* removes rotated `*.1` and `*.1.gz` files at the top of `/var/log`;
* removes `*.log` files in `/var/log/gospot` older than a day;
* removes `*.gz` files anywhere under `/var/log` older than a day;
* trims today's controller log to its last 500 lines and restarts the
  controller.

So if the disk filled and then recovered with a controller restart in the
log, that was the watchdog, not a fault. Check it is actually running:

```sh
systemctl is-active gospot-watchdog.service
sudo journalctl -u gospot-watchdog -n 50 --no-pager
```

### Doing it by hand

```sh
# Old radio logs
sudo find /var/log/gospot -name '*.log' -mtime +1 -print -delete

# The journal
sudo journalctl --vacuum-size=50M

# Everything apt left behind
sudo apt-get clean
sudo apt-get autoremove --purge
```

If the root filesystem is small because the image was never expanded:

```sh
sudo /usr/local/sbin/gospot-expand
sudo reboot
```

---

## 10. Checking that a configuration change really landed

The summary card under `Apply Changes` lists the files, keys and services
the board reports it changed (`Changed: nothing: the board already had these
values` when the form matched what is on disk, which an untouched page no
longer lets you post), so it is the first thing to read. It is still the
board's own account: the reliable check is to read the file.

### Compare before and after

```sh
# Before you press Apply
sudo cp -a /etc/mmdvmhost /tmp/mmdvmhost.before

# ... make the change in the web interface, press Apply, wait for the summary card

sudo diff -u /tmp/mmdvmhost.before /etc/mmdvmhost
```

Or just look at the key you expected to change:

```sh
sudo sed -n '/^\[DMR\]/,/^\[/p' /etc/mmdvmhost
sudo grep -n '^ColorCode=' /etc/mmdvmhost
sudo sed -n '/^\[DMR Network 1\]/,/^\[/p' /etc/dmrgateway
```

### Did the services really restart?

```sh
systemctl show mmdvmhost.service dmrgateway.service \
  -p ActiveState -p SubState -p ActiveEnterTimestamp -p InvocationID -p NRestarts
```

A changed `InvocationID` and a fresh `ActiveEnterTimestamp` mean the unit
genuinely restarted. A growing `NRestarts` after a change means it is
crash-looping on the new configuration — read the log.

### Which page writes what

| Page | Files it may write | Restarts |
|---|---|---|
| Configuration → `Apply Changes` | any of the 20 radio configuration files, plus the controller markers, `/etc/hostname`, `/etc/hosts`, `/etc/hostapd/hostapd.conf`, `/etc/timeserver.dissable`, `/etc/hostfiles.nodextra`, `/etc/hostfiles.ysfupper`, `/etc/hostap.off`, `/etc/crontab`, `/usr/local/sbin/gospot-upnp.service` | every installed radio service |
| Configuration → `Set Password` | `/etc/gospot/wizard/admin-password`, the `gospot` Linux password | `gospot-wizard.service` only (2 s later) |
| Configuration → `Set PSK` | `/etc/hostapd/hostapd.conf` | nothing |
| Expert → Quick Edit | that one file | that file's own service |
| Expert → Full Edit | that one file | `dmrgateway` → MMDVMHost + DMRGateway; `gospot-remote` → `gospot-remote`; Wi-Fi, cron, RSSI → nothing |
| Expert → API Keys | `/etc/bmapi.key`, `/etc/dapnetapi.key`, `/etc/tgifapi.key` | nothing |
| Expert → CSS Tool | `/etc/gospot-css.ini` | nothing |
| Wi-Fi | `/etc/wpa_supplicant/wpa_supplicant.conf` or NetworkManager profiles, `/etc/modprobe.d/gospot-wifi-country.conf` | nothing (it reconnects the interface) |
| Calibration → `Save Offset` | `/etc/mmdvmhost` `[Modem] RXOffset` (and `TXOffset` only if that key already exists) | MMDVMHost |

### Why a change may be refused

* `The configuration changed since this page was loaded; reload it` — the
  file changed under you (another tab, another session, a restore). Nothing
  was written. Reload and redo the change.
* A red box with an English message — the value failed validation and
  **nothing was written**.
* `operation failed; previous settings restored` — a write or a restart
  failed part-way and the board put everything back.
* `interrupted operation; inspect private pending backup` — a previous Apply
  was cut off (power loss, a killed helper) and the board refuses to touch
  anything until a human looks at it:

```sh
sudo ls -l /var/lib/gospot/configure-pending.json
sudo python3 -m json.tool /var/lib/gospot/configure-pending.json | head -n 40
```

That file holds the original text of every file the interrupted operation
was going to write. Compare it with what is on disk, repair the files, make
sure the affected services are in the state you want, and then remove it:

```sh
sudo rm /var/lib/gospot/configure-pending.json
```

### Note on neighbouring keys

A file your edit touches also receives the classic every-save tidy-ups for
keys it already has — for example `[General] RFModeHang` and `NetModeHang`
being set to `300` in `/etc/mmdvmhost`, or the old `[aprs.fi]` section being
dropped from `/etc/ysfgateway`. Seeing a few extra lines change in the diff
is expected. What should *never* change is a file you did not touch at all.

---

## 11. The safe way to undo a change

In order of preference.

### Restore a backup

Take one **before** you experiment, from **Backup/Restore**
(`/manage/#backup`) → `Download Configuration`. To undo, upload the same
file through `Restore Configuration`. The board validates the archive before
writing anything, snapshots every file it touches, and if any step fails it
puts everything back and tells you
`Restore failed; previous configuration restored.`

A successful restore prints:

```
Your .zip file was uploaded and unpacked (N files).
Writing new Config
Installed N file(s).
Starting Services.
Configuration restored.
```

Remember what is and is not in the archive: the radio configuration, the
controller marker, the hostname, `/etc/hosts`, Wi-Fi, the three API keys,
the theme and `RSSI.dat` are; the admin and system passwords and the TLS
material are not. Also remember the archive holds your Wi-Fi key and API
keys in clear — keep it somewhere safe.

Classic Pi-Star archives (`Pi-Star_Config_*.zip`) restore too.

### Re-apply the old value

For a single setting this is usually quickest: open the same page, type the
previous value, press `Apply Changes`. Everything the Configuration page
writes it can also write back.

### Factory Reset

**Configuration → Factory Reset**, as a last resort. It returns every radio
configuration file to the stock defaults, removes both controller markers
and the theme file, creates the fresh-install MMDVMHost marker (no modem
selected), and restarts the radio services. It keeps Wi-Fi (so you
do not lose access to the board), Auto AP, the hostname, the time zone,
`/etc/crontab`, the API keys, `RSSI.dat`, `/etc/gospot/gospot.conf`, the
admin password, the TLS certificate and the `gospot` Linux password. It does
not reboot.

Afterwards the controller is MMDVMHost with **Radio/Modem Type** at `--`
and no BrandMeister hotspot password: pick the modem again and apply.

### Roll back by hand

The configuration files are plain text with the ownership and mode the
package set, so a copy taken with `cp -a` can simply be put back:

```sh
sudo cp -a /etc/mmdvmhost /tmp/mmdvmhost.before     # before
sudo cp -a /tmp/mmdvmhost.before /etc/mmdvmhost     # after
sudo systemctl restart mmdvmhost.service dmrgateway.service
```

Do not hand-edit a file while a dashboard page for it is open: the page will
then refuse to save with
`The file changed since this page was loaded; reload it`, which is the
system working as intended.

---

## 12. A calibration session left the node off the air

Starting a calibration stops MMDVMHost on purpose. It is restored
automatically, but if something went badly wrong:

```sh
# Is MMDVMHost down with no calibration running?
pgrep -a MMDVMCal
pgrep -a MMDVMHost
sudo ls -l /var/lib/gospot/calibration-held.json

# Put everything back
sudo /usr/lib/gospot/gospot-calibrate restore
systemctl is-active mmdvmhost.service gospot-watchdog.service
```

Normally you do not need this: if the page stops polling the session is
stopped and MMDVMHost restored after 30 seconds, one session can never run
longer than an hour, and a restore is run after every session anyway. The
banner `Finnished...` is MMDVMCal's own spelling and simply means the
session ended.

---

## 13. Collecting a report for an issue

There is no built-in diagnostics bundle. Collect this by hand — it is what
anyone looking at the problem will ask for. Run it as root and read the
result before you post it.

```sh
out=/tmp/gospot-report-$(date -u +%Y%m%dT%H%M%SZ).txt
{
  echo "=== release ==="
  cat /etc/gospot-release 2>/dev/null
  cat /etc/os-release
  uname -a
  dpkg-query -W 'gospot*' 2>/dev/null

  echo; echo "=== settings (no secrets in this file) ==="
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

Before you attach it, **remove the secrets**. The configuration files and
logs can contain:

* DMR master and Hotspot Security passwords
  (`/etc/mmdvmhost [DMR Network] Password`, `/etc/dmrgateway [DMR Network *]
  Password`, the controller marker's `[BrandMeister]`/`[TGIF]` passwords);
* the ircDDBGateway `remotePassword`;
* the DAPNET `AuthKey`;
* API keys in `/etc/bmapi.key`, `/etc/dapnetapi.key`, `/etc/tgifapi.key`;
* Wi-Fi keys in `/etc/wpa_supplicant/wpa_supplicant.conf` or
  NetworkManager, and the Auto AP `wpa_passphrase`;
* the admin password in `/etc/gospot/wizard/admin-password`.

The script above does not read those files, but
`/etc/gospot/gospot.conf` and the logs are worth a read-through anyway.
A quick scrub:

```sh
sed -i -E 's/(Password|AuthKey|apikey|psk|PASS)=.*/\1=REDACTED/I' "$out"
```

Also say, in words:

* what you did, what you expected, what happened;
* which page or command, and the exact message you saw;
* the UTC time of the event, so the log lines can be found;
* whether the modem, the DMR master and the mode in question had ever
  worked on this board before.

Report it at <https://github.com/shaposhnikoff/gospot-radio/issues>.

---

## 14. Quick reference

```sh
# Services
systemctl status gospot-stage gospot-panel gospot-wizard --no-pager
sudo systemctl enable --now mmdvmhost.service
sudo systemctl restart mmdvmhost.service dmrgateway.service
sudo /usr/share/gospot-radio/gospot-radio-condition ysfgateway; echo "exit=$?"   # why the unit does not start

# Logs
sudo tail -f /var/log/gospot/MMDVM-$(date -u +%F).log
sudo journalctl -u gospot-wizard -n 100 --no-pager

# Settings
grep -vE '^\s*(#|$)' /etc/gospot/gospot.conf
sudo systemctl restart gospot-panel gospot-wizard gospot-stage   # after editing it

# Host files
sudo systemctl start gospot-hostfiles.service
systemctl list-timers gospot-hostfiles.timer --all --no-pager

# Admin access
sudo cat /etc/gospot/wizard/admin-password
sudo openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout -fingerprint -sha256

# Modem
sudo systemctl stop mmdvmhost.service && sudo /usr/local/sbin/gospot-findmodem \
  && sudo systemctl start mmdvmhost.service

# SSH after reflashing (on your computer)
ssh-keygen -R gospot.local

# Health
curl -fsS http://127.0.0.1:8789/health
curl -fsS http://127.0.0.1:8787/api/dashboard | head -c 300
```

The settings file `/etc/gospot/gospot.conf` is a package conffile: your edits
survive a package upgrade, and new keys from a newer package are appended to
it without touching your lines. Restart `gospot-panel`, `gospot-wizard` and
`gospot-stage` after editing it. If a value is invalid the services refuse to
start and say which key is wrong:

```sh
sudo journalctl -u gospot-panel -n 20 --no-pager
```
