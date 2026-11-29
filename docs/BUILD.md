# Building and testing GoSpot

Everything here is run from a clone of the repository on a Linux x86-64 or
arm64 machine. Two Debian packages and one OS image come out of it:

| Artifact | Built by | Built in CI? |
| --- | --- | --- |
| `gospot_<version>_armhf.deb` (dashboard) | `dashboard/scripts/build-deb` | yes |
| `gospot-radio_<version>_armhf.deb` (radio platform) | `radio/build-deb [bookworm\|trixie]` | no |
| `gospot-<suite>-<arch>.img.xz` (OS image) | `image/build.sh` | yes, per release, from its packages (`image.yml`) |

Russian version: [BUILD.ru.md](BUILD.ru.md). How the pieces fit together:
[ARCHITECTURE.md](ARCHITECTURE.md).

---

## 1. Prerequisites

| Tool | Needed for | Notes |
| --- | --- | --- |
| **Go** | the panel binary and its tests | the version in `panel/go.mod`; the only Go module in the tree |
| **Node.js 22 + npm** | the Svelte UI, the frontend tests, the package audits | run `npm ci` in `dashboard/` first |
| **Python 3.11+** | the root helpers and their tests, the radio tooling, the QA stand | no third-party packages |
| **`dpkg-deb`, `dpkg`** | both packages | `dpkg --validate-version` is called on the version |
| **`qemu-user-static`** | running the armhf binary on an x86 host | `scripts/test-native-runtime.mjs` runs the packaged ARM binary under `qemu-arm-static`; CI installs the package explicitly |
| **Docker (rootful)** | the radio programs and D-Star daemons built from source, the OS image, the QA stand | the image build needs privileged containers and loop devices |
| **`binfmt_misc` with an ARM entry carrying the `F` flag** | the armhf containers and the image build | `qemu-user-static` / `qemu-user-binfmt`; not needed for the image on an arm64 CPU with AArch32 |
| **`openssl`, `sudo`, `visudo`, `socat`, `zip`/`unzip`** | credentials, sudoers validation, the QA relay, config seeding tests | |
| **Chromium + a matching ChromeDriver** | `qa/real-write/run.sh` | `$CHROME_BIN` and `$CHROMEDRIVER` override discovery |
| **~25 GB free under `/var/tmp`** | the OS image | `IMAGE_BUILD_PARENT` |

The radio programs are built from their upstream sources (section 3), which
the build fetches itself, and so are the default radio configurations
(`radio/defaults`, section 3.1). For what has no other upstream than Pi-Star —
the reusable `sbin` tools, `platformDetect.sh` and the modem firmware — the
radio package still needs the two Pi-Star trees outside the repository, at the paths the settings name
(`REFERENCE_BINARIES_BIN_DIR`, `REFERENCE_BINARIES_SBIN_DIR`, relative to
`dashboard/`), checked out at the commits `REFERENCE_BINARIES_BIN_REV` and
`REFERENCE_BINARIES_SBIN_REV` (`radio/build-deb` refuses any other). In a git
worktree, link them in or point the settings at them. They are not
submodules and are not checked out by a plain clone. The build also fetches
`HostFilesUpdate.sh` from `HOSTFILES_CLIENT_REPO` at `HOSTFILES_CLIENT_REV`
into `radio/build/`.

First-time setup:

```sh
git clone git@github.com:shaposhnikoff/gospot-radio.git
cd gospot-radio/dashboard
npm ci
```

## 2. The dashboard package (`gospot`)

```sh
cd dashboard
scripts/build-deb                       # no arguments, no options
DEB_VERSION=0.12.8+local.1 scripts/build-deb
```

The script takes **no arguments**; the only input is `DEB_VERSION`. Without
it, the version is the `Version:` line of `debian/control`
(currently `0.12.8-1`); CI uses `${base}+ci.${GITHUB_RUN_NUMBER}`. The version
must match `^[0-9][A-Za-z0-9.+~-]*$` and pass `dpkg --validate-version`.

What it does, in order:

1. `npm run check` — `svelte-check`, so a type error fails the build.
2. `npm run package:native` — `vite build` into `dist/`, then
   `scripts/package-native.mjs`, which audits `dist/`, creates
   `build/release-XXXXXX/`, copies the bundle to `release/ui`, writes
   `ui/runtime.json` (`{"backend":"gospot-go","wizardPort":<MANAGEMENT_PORT>}`),
   normalises modes to `0755`/`0644`, re-audits and prints
   `Native release: <path>`.
3. `source ./gospot.conf` — **every installation path and port comes from the
   settings file**: `DASHBOARD_LIB_DIR`, `DASHBOARD_UI_DIR`,
   `WIZARD_CONFIG_DIR`, `DASHBOARD_BM_STATE_DIR`, `PANEL_PORT`,
   `MANAGEMENT_PORT`, `OPERATOR_PORT`.
4. Cross-compiles the panel:
   ```sh
   CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go -C ../panel build -trimpath \
     -ldflags="-s -w -X main.dashboardVersion=$version" -o "$p$lib/panel" .
   ```
5. Generates `/etc/sudoers.d/gospot` from `debian/sudoers` by substituting
   `@DASHBOARD_LIB_DIR@`, mode `0440`, and **fails the build if any `@`
   placeholder is left** (`unresolved sudoers placeholder`).
6. Generates the three units from their templates by rewriting `ExecStart`, and
   fails the build on a leftover placeholder. A `50-gospot.conf` drop-in is
   written per unit; the `gospot-wizard` drop-in also adds the two
   `LoadCredential=` lines and `StateDirectory=`.
7. Writes `GOSPOT_CLI` (`/usr/bin/gospot`, CLI-01): a small shell
   wrapper `exec <DASHBOARD_LIB_DIR>/panel cli "$@"`, mode `0755` (the audit
   allows no symlink, so it is a script, not a link).
8. Installs the seven root helpers from `../panel/helper/`, the settings file as
   the single conffile `/etc/gospot/gospot.conf`, `gospot.conf.default`,
   `gospot-conf-merge`, `gospot-migrate` and the UI tree; the apt repository
   key `debian/gospot-archive-keyring.gpg` as `APT_REPO_KEYRING` (after
   `debian/check-apt-keyring` confirmed `APT_REPO_KEY_FINGERPRINT`) and the
   source helper `gospot-apt-source`, which `postinst` runs after the
   settings merge and `prerm` on removal (see
   [INSTALL.md](INSTALL.md#the-source-the-gospot-package-keeps)).
9. `node scripts/audit-native.mjs` — rejects symlinks, non-regular files, any
   path containing `classic`, `compat` or `docroot`, `.php*`/`.phtml`/`.phar`
   files, `<?php`/`<?=` bytes anywhere, `php` in a dependency field, and
   `php-fpm`/`php-cgi`/`php` commands in the units or maintainer scripts.
10. Writes a deterministic `DEBIAN/md5sums` (the conffile deliberately
   excluded) and builds with `dpkg-deb --root-owner-group`.

Output and the printed SHA-256:

```
dashboard/build/release-<id>/gospot_<version>_armhf.deb
```

Check the built artifact without installing it:

```sh
bash scripts/test-deb-entry build/release-<id>/gospot_<version>_armhf.deb
```

That unpacks the package with `dpkg-deb -R`, re-runs `audit-native.mjs`, runs
`debian/test-apt-package.sh` (the apt key, helper and maintainer scripts) and
`debian/test-postinst-bm-key.sh` (the postinst removal of the old
BrandMeister key file on a scratch copy) and `debian/test-postinst-log-levels.sh`
(the one-time radio log level migration of the postinst, run with the
packaged helper on scratch configurations) and `debian/test-postinst-radio-modes.sh`
(SEC-01: the group `RADIO_CONFIG_GROUP` created before the one-time move of
world-readable radio configurations to `RADIO_CONFIG_MODE`, and the three
units' `SupplementaryGroups=`), and then runs
`scripts/test-native-runtime.mjs`, which asserts the packaged
`/etc/gospot/gospot.conf` is byte-identical to the repository copy and **starts
the real ARM binary under `qemu-arm-static`** to check the operator HTML and
assets byte for byte, `/runtime.json`, `404` for `/not-installed.php`, `405`
for `POST /`, the `/admin/configure.php` → `https://…:8788/manage/#configuration`
redirect, and the HTTPS management listener (anonymous `401`, Basic
`gospot:<password>` `200` with byte-identical HTML and assets), that the
`gospot-panel` unit passes no `-listen` and the status panel binds
`127.0.0.1` only with the packaged `PANEL_LISTEN_ADDRESS` (every interface
with `0.0.0.0`), and the CLI: `/usr/bin/gospot` is the expected wrapper,
`cli version` reports the package version, `cli completion bash` and a usage
error (exit `2`). Set `NATIVE_BROWSER=1` for an extra browser pass.

## 3. The radio package (`gospot-radio`)

Three scripts, each taking the Debian suite as its only argument, and a
package check:

```sh
cd radio
./build-radio.sh [bookworm|trixie]      # default bookworm
./build-dstar.sh [bookworm|trixie]      # default bookworm
./build-deb      [bookworm|trixie]      # default bookworm; chains the two above
DEB_VERSION=0.12.8+local.1 ./build-deb trixie
./test-deb build/trixie/gospot-radio_0.12.8+local.1_armhf.deb trixie
```

Every radio program is built **from its upstream source**, at the commit
pinned in `gospot.conf` (`RADIO_SRC_<NAME>_REPO` and `RADIO_SRC_<NAME>_REV`),
in a `debian:<suite>-slim` container run with `--platform linux/arm/v7`, so
it links against the libraries of the release it is installed on. The
commits are the ones the Pi-Star PS4 builds were made from (their `git #`
banners and dates), so the configuration files and the log lines the
dashboard reads do not change. They predate g4klx's move to MQTT logging (and
the `MMDVM-Host.ini` generation without file logs, `[Info]`, the Direct DMR
network and M17), which the dashboard does not support yet:

| Program(s) | Upstream | Commit |
| --- | --- | --- |
| MMDVMHost, RemoteCommand | `g4klx/MMDVMHost` | `218a017` (2024-02-09) |
| DMRGateway | `g4klx/DMRGateway` | `3a6e47d` (2024-01-25) |
| YSFGateway, YSFParrot, DGIdGateway | `g4klx/YSFClients` | `f7f94b3` (2023-10-04) |
| P25Gateway, P25Parrot | `g4klx/P25Clients` | `77bffe8` (2024-01-18) |
| NXDNGateway, NXDNParrot | `g4klx/NXDNClients` | `c60a861` (2024-01-20) |
| DAPNETGateway | `g4klx/DAPNETGateway` | `dde4c01` (2025-03-18) |
| M17Gateway | `g4klx/M17Gateway` | `072b0ad` (2024-01-28) |
| APRSGateway | `g4klx/APRSGateway` | `e763271` (2022-11-21) |
| MMDVMCal | `g4klx/MMDVMCal` | `de37cc9` (2024-01-11) |
| YSF2DMR, YSF2NXDN, YSF2P25, DMR2YSF, DMR2NXDN, NXDN2DMR | `juribeparada/MMDVM_CM` | `ffa4707` (2022-10-13) |
| MobileGPS | `LasVegasCoder/MobileGPS` (a copy of g4klx's history, which is no longer on GitHub) | `07e9783` (2018-11-07) |
| `teensy_loader_cli` | `PaulStoffregen/teensy_loader_cli` | `d239f76` (2018-05-20) |
| `libwiringPi`, `libwiringPiDev` | `WiringPi/WiringPi` | `4639b7a` (tag 3.14) |
| `libArduiPi_OLED` | `hallard/ArduiPi_OLED` | `4119148` |
| the nine D-Star daemons | `g4klx/ircDDBGateway`, `g4klx/DStarRepeater` | `5a489bf`, `fea6b5a` |

`build-radio.sh` builds them with the upstream makefiles and flags, without
patching the sources (the C++ compiler is called as
`c++ -include cstdint`: several of these revisions use `uint32_t`/`uint64_t`
without including `<cstdint>`, which GCC 14 on Trixie no longer pulls in). MMDVMHost is built with every display driver, as on
Pi-Star: the OLED makefile plus the HD44780 and PCF8574 drivers, so it links
against `libwiringPi`, `libwiringPiDev` and `libArduiPi_OLED`, which Debian
does not ship and which the same container builds (ArduiPi_OLED gets an
explicit `CCFLAGS="-O2 -marm -march=armv6zk -mfpu=vfp -mfloat-abi=hard"`
because upstream omits `-marm` and Debian armhf defaults to Thumb). The
version banners are the upstream ones (`MMDVMHost version 20240207 git
#218a017…`, where the PS4 builds said `20240210_PS4`); `__DATE__` and
`__TIME__` in the `Built …` banners are the date of the pinned commit
(`SOURCE_DATE_EPOCH`), not of the build day. Every program is
stripped and checked with `ldd`; the build fails if `bin/` does not hold
exactly the 22 programs. Output: `radio/build/<suite>/radio/{bin,lib}`.

`build-dstar.sh` rebuilds the nine D-Star daemons for **wxWidgets 3.2** (the
PS4 builds need 3.0, which Bookworm and Trixie no longer ship), in the same
kind of container with `libwxgtk3.2-dev`. It sources `gospot.conf` and bakes
the layout in through make variables only — no source patching:
`BUILD=release`, `CONFDIR=/etc`, `LOGDIR=$GOSPOT_LOG_DIR`, and `DATADIR` from
`DSTAR_IRCDDB_DATA_DIR` / `DSTAR_REPEATER_DATA_DIR`. Every binary is stripped
and checked with `ldd` for unresolved libraries; the build fails on any. It
prints the built binaries and the `libwx*` libraries `ircddbgatewayd` resolved
against. Output: `radio/build/<suite>/dstar/{bin,ircddbgateway,dstarrepeater}`
and `wx-libs`.

Both scripts write a `stamp` next to their output: a hash of the suite, the
script and the pinned sources it builds. `./build-radio.sh --stamp <suite>`
(and `build-dstar.sh --stamp`) prints the stamp a build would write;
`build-deb` rebuilds only when it differs, and CI caches each output under its
stamp.

`build-deb` assembles the package by hand and calls `dpkg-deb` — it is not a
`dpkg-buildpackage` source package, and `radio/debian/` holds only `control`
and `postinst`. It runs the two sub-builds automatically if their stamps
differ, resolves `gospot-rename.table` against `gospot.conf`, rebrands the
Pi-Star tools and `platformDetect.sh`, generates 27 systemd units and the
`paths` and `config-seed` data files, and aborts on any of:

* a radio program missing from `build-radio.sh`'s output or carrying a
  Pi-Star name or `_PS4` tag;
* a D-Star binary that still contains a Pi-Star path, or a `dstarrepeaterd`
  that does not log to `$GOSPOT_LOG_DIR` (override with
  `GOSPOT_ALLOW_STALE_DSTAR=1`, for inspection only);
* a unit named in the settings that the package does not install;
* a settings key the `paths` file needs but `gospot.conf` lacks;
* a `gospot-defaults.zip` member with no matching `CONF_*` key, or anything
  `radio/gospot-defaults` refuses while it builds the zip (section 3.1);
* any `*.php` file, any `*pistar*`/`*pi-star*` file name, or any text
  occurrence of `pistar`/`pi-star`/`pi_star` the table neither renames nor
  explicitly allows.

Output and the printed SHA-256:

```
radio/build/<suite>/gospot-radio_<version>_armhf.deb
```

`test-deb <deb> <suite>` installs the package with `apt-get` in an armv7
container of that suite and checks every program in `$GOSPOT_BIN_DIR`: its
libraries resolve, and it starts — the daemons and bridges print
`<name> version <date>`, the parrots, MMDVMCal, RemoteCommand and
`teensy_loader_cli` their usage; the D-Star daemons are checked for their
libraries only. CI runs it on every build.

Note: only `build-radio.sh` and `build-dstar.sh` validate the suite argument;
`build-deb` uses it only as the `build/<suite>` path component.

### 3.1 The default radio configurations (`radio/defaults`)

The package ships `RADIO_DEFAULTS_ZIP` (`/usr/share/gospot-radio/gospot-defaults.zip`):
one default configuration per file Configuration edits (the helper's `FILES`,
20 members), which the `postinst` seeds where a file is missing and Factory
Reset restores. Issue #35: none of it comes from Pi-Star any more.

* **`radio/defaults/upstream/`** — the upstream default of each daemon, taken
  from the same repository and revision GoSpot builds the daemon from
  (`RADIO_SRC_<SOURCE>_REPO`/`_REV`): MMDVMHost `MMDVM.ini`, DMRGateway
  `DMRGateway.ini`, the YSF/P25/NXDN/M17/DAPNET/APRS gateways, DGIdGateway,
  MobileGPS and the MMDVM_CM bridges `YSF2DMR`, `YSF2NXDN`, `YSF2P25`, `DMR2YSF`,
  `DMR2NXDN`. ircDDBGateway, TimeServer, StarNetServer and DStarRepeater ship
  no example: their files are what each daemon's own configuration class
  (`C…Config::write()`) writes with no configuration present, i.e. the
  binary's built-in defaults (`radio/defaults/dstar-defaults.sh`).
* **`radio/defaults/gospot/gospot-remote`** — GoSpot's own template for the
  keeper remote (no upstream).
* **`radio/defaults/SOURCES`** — member, source, revision, upstream path (or
  `write:<class>`) and the git blob id of every committed copy.
* **`radio/defaults/overlay`** — the only changes: paths to `GOSPOT_HOSTS_DIR`
  and `GOSPOT_LOG_DIR`, `Daemon=1` for the `Type=forking` units, the neutral
  callsign `NOCALL` instead of upstream's own, every MMDVMHost mode, mode
  network and the CW ID off, DMRGateway's XLX start link off, the classic
  `[Enabled] Enabled=0` switches, the YSF/P25/NXDN gateways' remote command
  ports on (the Admin link managers), the DMR2YSF/DMR2NXDN cross-over ports
  62033/62034 and 62035/62036, and ircDDBGateway's `logEnabled=1`,
  `remoteEnabled=1`, `remotePort=10022` (Links.log, Headers.log and the
  D-Star Link Manager; the remote port opens only once a Remote Password is
  set). Each group carries its reason.

`radio/gospot-defaults SETTINGS radio/defaults OUT.zip` (called by
`build-deb`) checks every copy against its blob id and every revision against
the pin, applies the overlay and fails on an overlay key that changes nothing,
a `[Log] FilePath` other than `GOSPOT_LOG_DIR` or without `FileLevel` ≥ 1
(issue #26), any callsign but `NOCALL`, or a Pi-Star name. The zip is
byte-identical between builds.

`radio/test_gospot_defaults.py` proves offline that the archive is the
upstream files plus the overlay and nothing else, line by line.
`radio/defaults/refresh --check` proves the copies against the pinned
revisions themselves (git, network, Docker for the D-Star members); after a
`RADIO_SRC_*` pin moves, `radio/defaults/refresh` takes the new files and the
build refuses to run until it has.

## 4. The OS image

```sh
./image/build.sh                                 # packages + image + offline verification
./image/build.sh --prepare-only                  # packages + pi-gen context, no Docker build
./image/build.sh --arch armhf                    # explicit architecture (default: IMAGE_ARCH)
RADIO_DEB=… DASHBOARD_DEB=… ./image/build.sh     # reuse already built packages
BUILD_PARENT=/srv/build ./image/build.sh         # override IMAGE_BUILD_PARENT
```

Options, exactly as the script's own usage prints them:

* `--arch ARCH` — image architecture, default `IMAGE_ARCH` from the settings.
  Only `armhf` is supported now; `arm64` exits with the reason (it needs a
  pinned pi-gen `arm64` branch commit and arm64 packages first).
* `--prepare-only` — fetch pi-gen, build the packages and prepare the Docker
  context, then stop and print the command to finish by hand.
* `--help` / `-h` — the usage text.

Environment: `RADIO_DEB` and `DASHBOARD_DEB` point at already built packages
instead of building them (the script verifies each one's `Package` and
`Architecture` fields against `RADIO_PACKAGE`/`DASHBOARD_PACKAGE` and the
requested architecture); `BUILD_PARENT` overrides `IMAGE_BUILD_PARENT`, and the
build refuses a parent inside the repository or a path with spaces.

Every path, name, port and pinned revision comes from the settings file named
by `image/settings.path` (currently `dashboard/gospot.conf`):
`IMAGE_NAME`, `IMAGE_SUITE`, `IMAGE_ARCH`, `IMAGE_HOSTNAME`,
`IMAGE_DEFAULT_PASSWORD`, `IMAGE_ENABLE_UNITS`, `IMAGE_ENABLE_CLOUD_INIT`,
`IMAGE_COMPRESSION`, `IMAGE_MASK_UNITS`, `IMAGE_FIRSTBOOT_*`, `BOOT_CONFIG_TXT`,
`BOOT_CMDLINE_TXT`, `IMAGE_PIGEN_REPO`, `IMAGE_PIGEN_REV_ARMHF`,
`IMAGE_BUILD_PARENT`, `IMAGE_BUILD_RASPBIAN_MIRROR`, `RADIO_PACKAGE`,
`DASHBOARD_PACKAGE`. The *installed* path of the settings file is read out of
the dashboard package's own `conffiles`.

**Where the output lands.** Each run creates
`$IMAGE_BUILD_PARENT/<IMAGE_NAME>-build.XXXXXXXXXX/` (default under
`/var/tmp`, outside the repository). Inside it, `pi-gen/deploy/` holds:

* `<image>.img.xz` — the compressed image;
* `<image>.img.xz.sha256`;
* `<image>.manifest` — pi-gen repository and commit, suite and architecture,
  the source commit (marked if the tree was dirty), and each package's name,
  version, SHA-256 and file name;
* the pi-gen build logs.

The build directory also keeps `radio-build-deb.log` and
`dashboard-build-deb.log` when it built the packages itself, and the same
`manifest`. The pinned commits fix the *inputs*; Raspberry Pi OS packages, the
kernel and the firmware come from the live archive, so two builds of the same
sources are not byte-identical — keep the manifest and the SHA-256 with a
release.

### The image in CI

`.github/workflows/image.yml`, *Build the GoSpot OS image*, builds the image
of one release `v<version>` and attaches it to that release. The release job
of `deb-release.yml` starts it (`gh workflow run image.yml -f
release=v<version>`) right after it creates a new release; run it by hand for
any other one:

```sh
gh workflow run image.yml -f release=v0.12.1     # empty release: the latest one
gh workflow run image.yml -f test_release=true   # attach to a new pre-release image-test-<run>
```

* **Runner `ubuntu-24.04-arm`.** Its Neoverse-N2 cores run armhf programs
  themselves (AArch32 at EL0), so pi-gen (with the native base image that
  `build.sh` selects on aarch64), `verify-artifact.sh` and `boot-test.sh` run
  without qemu; the runner has no `qemu-arm` in `binfmt_misc` and needs none.
  It has over 100 GB free under `/var/tmp`; below 40 GB the job first removes
  preinstalled toolchains.
* **Inputs.** The release's own packages, never rebuilt: `gospot_*_armhf.deb`
  and the `gospot-radio` build for `IMAGE_SUITE` (`+trixie` while `trixie` is
  not the first suite of `CI_RADIO_SUITES`), checked against the release's
  `SHA256SUMS` and their upstream version against the tag. The sources are
  the release's commit (so `gospot.conf` is the copy the package ships, which
  `stage-local` and `verify-artifact.sh` insist on), with `image/` of the
  workflow's commit, so a fixed tool also rebuilds older releases; the
  manifest then says `image tools <commit>`.
* **Checks.** `build.sh` (which runs `verify-artifact.sh` itself), then
  `verify-artifact.sh` and `boot-test.sh` once more on the renamed image,
  each into a report.
* **Publishing.** The release gets `IMAGE_NAME-<version>.img.xz`, its
  `.sha256`, its `.manifest` (the build's, plus the release tag, the image
  tools commit if different and the run URL), `image-verify-<version>.txt`
  and `image-boot-<version>.txt` (`gh release upload --clobber`). The notes
  keep their text and get an *OS image · Образ ОС* block with the link, size
  and SHA-256, between `<!-- gospot-image -->` markers, so a re-run replaces
  it. The `SHA256SUMS` of the packages is not changed. The job then downloads
  the published image and checks its `.sha256`. Reports and logs are also the
  workflow artifact `image-<version>-reports`.
* **Time and size.** The first runs took 11 minutes in all: `build.sh`
  about 8 (pi-gen 7.7), each check under a minute, publishing half a
  minute. The image of `v0.12.1` is 554 MiB (`xz`); the build uses about
  1 GB of the runner's disk once pi-gen's container is gone.
* **Limits.** At most 330 minutes; one run per release at a time
  (`concurrency`); permissions `contents: write` only. With `test_release`
  the job only reads the release and publishes to a new pre-release
  `image-test-<run id>` with a copy of its notes; delete that afterwards
  (`gh release delete image-test-<id> --cleanup-tag`).

### Verifying an image

`build.sh` runs the first of these itself:

```sh
image/verify-artifact.sh IMAGE RADIO_DEB DASHBOARD_DEB
image/boot-test.sh IMAGE
```

`verify-artifact.sh` is an **offline** check: it attaches the root and boot
partitions read-only through a loop device (needs `sudo`) and inspects them
from the host, running `visudo`, `dpkg` and `ldd` *inside* the image (natively
on an arm64 CPU with AArch32, otherwise through qemu-user). It asserts, among other things: both packages installed at the
expected versions with files matching their `md5sums`; `IMAGE_ENABLE_UNITS`
enabled and every radio unit **not** enabled; `IMAGE_MASK_UNITS` masked; no
PHP, nginx or php-fpm packages or files and no `/var/www/dashboard`; no
Pi-Star file names and Pi-Star mentioned only where the rename table allows;
no management credentials, no first-boot marker, no SSH host keys and no
private keys under `/etc`, `/home`, `/root`, `/var/lib`; the build mirror
absent from `/etc/apt`; `machine-id` uninitialised; the packaged
`gospot.conf` byte-identical to the repository copy and root-owned; sudoers
parsing with `visudo -c`; the first-boot unit ordered before the management
service and conditioned on its marker; hostname and first user; every settings
directory present with `$GOSPOT_LOG_DIR` at mode `775`; the radio
configurations seeded; the controller marker `MARKER_MMDVMHOST` present
(root-owned, `0644`, no modem selected) and no `MARKER_DSTARREPEATER`; every program in `$GOSPOT_BIN_DIR` executable and
resolving its libraries; the apt source `APT_SOURCE_FILE` for `IMAGE_SUITE`
from `APT_REPO_URL`, identical to the package's kept copy and no longer
parked, with its key at `APT_REPO_KEYRING` carrying
`APT_REPO_KEY_FINGERPRINT`; and `enable_uart=1` with no serial console.

The image gets that source from the `gospot` postinst in `stage-local`.
`stage-local/00-packages` moves it to `IMAGE_APT_SOURCE_PARKED` and
`image/build.sh` adds `export-image/02-set-sources/03-run.sh`, which moves it
back right after pi-gen's final `apt-get dist-upgrade`: otherwise that
upgrade would replace the locally built packages with the repository's.

`boot-test.sh` checks that the installed system actually runs: it enters a
copy of the image with `chroot` (natively or through qemu-user, as above), runs first boot, starts the
three panel listeners as their units do and probes them on loopback (24
checks: packages and units, first-boot credentials and TLS key pair, the
status API, operator UI, kiosk, and `/manage/` refusing no or wrong
credentials and accepting the first-boot password). It never mounts a host
directory into the image and never deletes a tree recursively.
[IMAGE-TESTING.md](IMAGE-TESTING.md) describes how it works, its safety rules
and why `image/qemu-boot.sh` (QEMU `raspi2b`, whose emulated USB Ethernet never
comes up) is not an acceptance check.

The first-boot logic and the parking of the apt source have their own
unprivileged unit tests:

```sh
image/stage-local/01-firstboot/tests/test_firstboot.sh
image/stage-local/00-packages/tests/test_apt_park.sh
```

## 5. Test suites

The authoritative list is the CI test step. From `dashboard/`:

```sh
npm ci
npm test
go -C ../panel test ./...
python3 -B -m unittest discover -s ../panel/helper
debian/test-gospot-conf-merge.sh
debian/test-gospot-migrate.sh
debian/test-gospot-apt-source.sh
scripts/test-install-release.sh
scripts/test-release-notes.sh
../radio/test_seed_configs.sh
python3 -B -m unittest discover -s ../radio -p 'test_gospot_*.py'
```

### Go

```sh
cd panel
gofmt -l .            # must print nothing
go vet ./...
go test ./...
```

`panel/` is the only Go module. `panel/config_test.go` loads the repository
copy of `gospot.conf`, so a key added to the code without being added to the
settings file fails here. Benchmarks live in `panel/configure_bench_test.go`.

### The Python root helpers

```sh
env -u GOSPOT_SETTINGS python3 -B -m unittest discover -s panel/helper
```

Clear `GOSPOT_SETTINGS` explicitly: the helpers honour it when not running as
root, so a value left over in the shell would point the tests at the wrong
settings file. The suite covers `gospot-configure` (read, plan, apply,
rollback, the per-file editors, backup/restore, factory reset, the CSS tool and
both Wi-Fi backends), `gospot-config`, `gospot-calibrate`, and the DMR services
and protocols paths. No root, no network and no systemd are needed — the tests
substitute `systemctl` and run against temporary fixtures.

### The radio package

```sh
radio/test_seed_configs.sh
python3 -B -m unittest discover -s radio -p 'test_gospot_*.py'
```

`test_seed_configs.sh` has no shebang (its first line is `set -euo pipefail`),
so run it as an executable file or through `bash`; it needs `zip` and `unzip`.
It builds its own fixture archive and proves that absent configurations are
created at mode `0644` byte for byte from the archive, that an existing file
is left byte- and mode-identical, that a listed-but-absent member is skipped,
that a second run changes nothing, and the marker and SEC-01 group rules.

The Python suites cover `gospot-watchdog`, `gospot-remote`, `gospot-rebrand`,
`gospot-radio-migrate` and the source build (`test_gospot_build.py`: every
`RADIO_SRC_*` is a GitHub repository with a 40-digit commit, the build stamps
follow the suite and the pins, unpinned revisions and unknown suites are
refused, and `build-deb` installs exactly the programs `build-radio.sh`
builds, taking nothing but the firmware and `platformDetect.sh` from the
Pi-Star binary tree; `test_gospot_defaults.py` checks the default
configurations, section 3.1). The two daemon suites run the real daemon and its
real handler as subprocesses with a fake `systemctl`, so they need no root.
One `gospot-rebrand` test is skipped unless the Pi-Star binary trees are
checked out next to the repository.

### The dashboard shell tests

```sh
cd dashboard
debian/test-gospot-conf-merge.sh
debian/test-gospot-migrate.sh
debian/test-gospot-apt-source.sh
scripts/test-install-release.sh
scripts/test-release-notes.sh
debian/test-apt-source-container.sh build/release-*/gospot_*_armhf.deb   # optional: Docker + armv7 + network
```

`test-gospot-conf-merge.sh` proves the conffile merge rule: keys the installed
copy lacks are appended exactly once, a locally edited value such as
`PANEL_PORT=9999` survives and the packaged default is not re-added, a
commented-out key is ignored, the second run prints nothing and changes no
bytes, and merging the file into itself is a no-op.

`test-gospot-apt-source.sh` checks the apt repository pieces without root.
The shipped key `debian/gospot-archive-keyring.gpg` must hold exactly one
public key with the fingerprint `APT_REPO_KEY_FINGERPRINT`
(`BAE2BDB85D5AA85ACC6C174F94D8D3BA03C70201`, the published gospot-repo key;
`debian/check-apt-keyring` refuses a wrong fingerprint and an armored file,
and `scripts/build-deb` runs it before packaging). Then
`debian/gospot-apt-source` runs in a fake root: the first install writes the
deb822 source for the `VERSION_CODENAME` of the fake `/etc/os-release`, a
second one changes nothing, an unmodified source follows a new suite and a
new `APT_REPO_URL`, an edited source (snapshot suite), a deleted one and one
added by hand before the package are never rewritten or re-added, `remove`
deletes only the package's own copy, and bullseye, forky, an unknown
release, a missing `os-release` or an empty `APT_REPO_URL` add nothing.
`scripts/test-deb-entry` also runs `debian/test-apt-package.sh` on the built
package: the key at `APT_REPO_KEYRING` and in `md5sums`, the helper, no
source and no conffile for it in the package, and the maintainer scripts
calling it (postinst after the settings merge, prerm on remove, postrm on
purge).

`test-install-release.sh` is the dry run of `scripts/install-release`
against a stub board: `ssh` runs the board script locally with `sh`, and
`sudo`, `apt-get`, `apt-cache`, `dpkg`, `systemctl`, `curl` and the other
board commands are logging stubs; the GitHub release comes from fixture
packages. It checks the usage errors, `--apt` (`apt-get update`, then one
`apt-get install gospot gospot-radio` keeping `gospot.conf`, the candidates
installed), the failures on a radio unit that restarted (with the
before/after diff and the units' journal), a candidate apt did not install,
a missing source and a wrong host name; a management listener that fails
the TLS handshake for its first probes (waited for, PASS) and one that never
answers 401, an operator page that differs and an inactive GoSpot unit (each
a named `FAIL`, exit 1); and the release
mode's choice of the `gospot-radio` build for the board's suite, for a
`deb-…` pre-release and for a `v…` release (every file from that tag).

`test-release-notes.sh` runs `scripts/release-notes` on a throw-away git
history: the version check (both packages must agree, `1:0.3.0-2` is
`0.3.0`, `0.3.0~rc1` gives no release), the notes since the previous version
bump, since the previous `v*` tag and since `--base`, the grouping, the
merges, evidence, backlog and `[skip ci]` commits left out, and the download
links, install lines and `SHA256SUMS` of `--sums`.

`test-apt-source-container.sh DEB [SUITE...]` is not in CI: it installs the
package in clean armv7 `debian:bookworm` and `debian:trixie` containers and
checks the source against the live repository (`apt-get update` verifies it
with the shipped key, `apt-cache policy` offers `gospot` from it), then
reinstall, delete, edit, remove and purge.

`test-gospot-migrate.sh` drives the one-time takeover of a `pistar-dashboard`
installation against four fixture roots with a fake `systemctl`: local values
kept, build-time and obsolete keys handled, credentials and state copied with
modes, owners and mtimes preserved, the Wi-Fi country modprobe file renamed,
the old tree never modified, the old unit disabled exactly once, the migration
marker written, full idempotence, existing credentials never overwritten, a
fresh install untouched, and no secret in the output. The owner-remapping
check is skipped when `fakeroot` is not installed.

### The frontend

```sh
cd dashboard
npm test                 # tsx --test src/*.test.ts && node --test scripts/package-native.test.mjs
npm run check            # svelte-check --tsconfig ./tsconfig.json
npm run dev              # vite --host 127.0.0.1 --port 5173 --strictPort
npm run build            # vite build
npm run preview          # vite preview --host 127.0.0.1 --port 4173 --strictPort
```

`npm test` runs the unit tests of the logic modules — `calibration`, `classic`,
`data`, `dstar`, `hoseline`, `kiosk`, `runtime`, `tgif`, `wifi` — plus the
packaging test. `svelte-check` is also the first step of `scripts/build-deb`,
so a type error cannot reach a package. There is also a kiosk screenshot
harness, after a build:

```sh
npm run build && python3 -B qa/kiosk_screens.py --out <dir>
```

The pictures in `docs/screenshots/` come from the live pilot board
(`DEPLOY_HOST`), read-only:

```sh
python3 -B qa/board_screens.py --out ../docs/screenshots
```

It opens SSH tunnels to the operator and management listeners, pins the
board's TLS key, keeps the admin password in memory only, clicks and saves
nothing, blanks secret-like fields before each picture, and skips the Wi-Fi,
API key and password pages.

### The isolated Chromium stand (`qa/real-write`)

This is the end-to-end gate: a real Svelte bundle, the real Go binary, the
shipped root helpers, the generated sudoers, and real file writes — with no
Raspberry Pi, no PHP, no SSH to a board, and no UART or MMDVMHost emulation.
Run it from `dashboard/`:

```sh
qa/real-write/run.sh                       # default: station settings
qa/real-write/run.sh --configure
qa/real-write/run.sh --services
qa/real-write/run.sh --expert
qa/real-write/run.sh --backup
qa/real-write/run.sh --css
qa/real-write/run.sh --factory
qa/real-write/run.sh --wifi
qa/real-write/run.sh --calibration
qa/real-write/run.sh --jitter
qa/real-write/run.sh --dstar
qa/real-write/run.sh --logs
qa/real-write/run.sh --tgif
qa/real-write/run.sh --hoseline
qa/real-write/run.sh --bm
qa/real-write/run.sh --monitor
qa/real-write/run.sh --modes
qa/real-write/run.sh --profiles
qa/real-write/run.sh --cli
qa/real-write/run.sh --setup
qa/real-write/run.sh --preview             # interactive stand, no assertions
qa/real-write/run.sh --dist build/release-<id>/ui   # ship a built release instead of rebuilding
```

Flag parsing is strictly positional: `--preview` must be first, `--dist DIR`
must be the last two arguments, and exactly one scenario runs. The complete
set of scenario flags and what each one proves:

| Flag | What it proves |
| --- | --- |
| *(none)* | Station settings: callsign `DEMO1 → DEMO2` and master address `192.0.2.11 → 192.0.2.12`, every other byte unchanged, both files' applied SHA-256 printed; a confirmed operator rollback is byte-identical and consumes `previous.json`; then an injected service failure restores both files in the right recovery order and leaves no pending state |
| `--configure` | The Configuration page: on an untouched page every Apply is disabled and the untouched form posted anyway writes and restarts nothing; a change activates Apply and its revert disables it again (issue #33); while the Apply of `Colour Code 1 → 7` runs, the pressed button reads `Applying…` and the status line `Writing files… Restarting radio services… N s`, then the sections are rebuilt in place without a reload, the DMR section keeps its screen position and a summary card lists the file, the restarts and `mmdvmhost [DMR] ColorCode: 1 → 7` (`CONFIGURE_SCREENSHOTS=<dir>` saves the progress and result screens, desktop and phone); a chosen BrandMeister master shows Hotspot Security before Apply, highlighted while empty or `passw0rd`, and one Apply writes the typed password to `[DMR Network]` and the marker, masked in the card and the reply (issue #32); `Colour Code 1 → 7` changes exactly that line and restarts DMRGateway then MMDVMHost; an invalid value (`422`) and a stale page (`409`) write nothing; the Remote Access Password form refuses a mismatch, then writes mode `0600` with no radio restart and only a scheduled management-service restart |
| `--services` | DMR services: `ColorCode 1 → 7` and `TGRewrite0` destination `91 → 310`, a fresh GET, exact comparison of both INIs, a confirmed rollback, plus CSRF `403`, invalid rule `422`, stale form `409` and no extra restarts |
| `--expert` | Expert Quick Edit (Apply disabled until a value changes and after a revert; `ColorCode 1 → 5` with a progress line and a summary card of the key and the restart, no reload; one MMDVMHost restart, reopen shows the new value, unchanged values posted write nothing, stale `409`, missing CSRF `403`), Full Edit of DMRGateway (Apply disabled until the text changes; whole text written keeping `mmdvm:mmdvm 600`, MMDVMHost then DMRGateway restarted and named in the summary card), System Cron refusing a blocked pattern, and API Keys storing a 1 KB BrandMeister JWT at `0600` with no restarts |
| `--backup` | The classic zip download (`GoSpot_Config_<host>_<Y-M-d>.zip`, classic member names, exact bytes, no PHP), restore with modes preserved and the right restart order, a classic `Pi-Star_Config` archive restoring `pistar-css.ini` as `/etc/gospot-css.ini`, and an unsafe archive refused with no writes or restarts |
| `--css` | CSS Tool: defaults with no file; a save writes the classic file `root:root 644` (an empty value as none) with no restarts; the banner colour and `BannerH1` show on the admin pages and the dashboard; the QRZ lookup round-trips; a stale page `409`; Factory Reset refuses a wrong confirmation and removes the file on `RESET` |
| `--factory` | Factory Reset: Cancel writes nothing; OK restores MMDVMHost, DMRGateway and a missing YSFGateway byte for byte from `gospot-defaults.zip` as the package builds it (`radio/gospot-defaults`: the upstream defaults with the overlay — an upstream value such as `[Modem] UARTSpeed` kept, callsign `NOCALL`, every mode off; `FilePath` = `GOSPOT_LOG_DIR`, `FileLevel` ≥ 1, no classic path) with owners and modes kept, removes the controller marker and the CSS override, and restarts DMRGateway then MMDVMHost |
| `--wifi` | The Wi-Fi page against a `wpa_supplicant` fixture (the stand rewrites `WIFI_BACKEND` for this scenario): networks listed without keys; a save without CSRF `403`; Delete + Save sends one POST and removes only the selected block, keeping `root:root 600`; a PSK change matches an **independently computed** WPA hash (PBKDF2-HMAC-SHA1, 4096 rounds, 32 bytes) with every other byte kept; a two-tab stale form `409` with no second install; an invalid PSK blocked in the page and `422` from the API; a missing `wlan0` reported; no restarts |
| `--calibration` | Start holds MMDVMHost and runs MMDVMCal on the `[Modem]` port; output and the saved frequency are shown; key presses reach MMDVMCal's stdin; a second start `409`; Save Offset writes exactly `[Modem] RXOffset` (`mmdvm:mmdvm 640`, no restart); a stale page `409`; Stop and an abandoned page each restart MMDVMHost exactly once |
| `--jitter` | The Expert Jitter Test runs `gospot-jittertest BM` into a cleared log (`root:root 644`) and shows it; a second run `409`; an unknown group `400`; no group means DMR+; no restarts |
| `--dstar` | The D-Star panels for both controllers (link information, link manager, active CCS connections with StarNet groups and members; with DStarRepeater also the gateway software configuration and the activity tables); link, unlink and Text Entry each invoke the fake `remotecontrold` exactly once with the exact argument list, through a private `0700` home with a `0600` control file that is removed afterwards; CSRF `403`, bad input `400`, unknown module or reflector `422`, a self-link invoking nothing; gateway passwords never reach the page, the network or the logs |
| `--logs` | Live Logs with fixture daily logs of MMDVMHost, DMRGateway and YSFGateway and one journald unit (`gospot-panel`, served by `qa/fixtures/fake-journalctl` since the container has no journald): `#logs` without a source shows only new MMDVMHost lines with the classic download; each source shows only its own lines and an appended line within 2 s, and downloads its own file named by host and day; the day selector shows and downloads yesterday's file; `Password=`/`token=` values masked in the pane, the API download and a real browser download; filter and pause; `source=../../etc/shadow`, an unknown id, a future, impossible or malformed day and a bad cursor are `400` with no journal read; requests carry only id, day, offset and cursor; on a 390 px mobile screen deep links `#logs-<id>` open their source without horizontal overflow and an unknown id falls back to the classic page |
| `--tgif` | Against a local HTTPS TGIF double: the classic table with placeholders and then static and dynamic groups; Set Static add/remove and Set Dynamic remove each send exactly one request with the classic JSON and a `Bearer` token; `TG 0` refused without a request; with no token the legacy manager sends one token-less `GET sessions/update/<id>/1/91`; the token is absent from the page, the request bodies and the service log |
| `--hoseline` | Against a local spotter double: the table under Local RF Activity lists the configured talkgroups; Play opens exactly one relay (the spotter saw the page token, the `Origin` and the `spotter` subprotocol, then the subscription); μ-law frames and start/end events arrive and the status links the caller; Stop closes the upstream connection; at `HOSELINE_MAX_LISTENERS` Play shows the limit error without a new relay; audio also works without AudioWorklet; no CSP errors |
| `--bm` | The BrandMeister page against a local HTTPS BrandMeister API double (`fake_bm.py`, `BM_API_URL` rewritten for the stand, MMDVMHost through DMRGateway on a `BM_2341` master): opened from the admin menu, it shows the simplex peer, its master and the profile read without `Authorization`; Add without a key shows the reason and sends nothing; a wrong key is saved `0600` through `keys-write` and BrandMeister's `401` is shown; HTTP `503` is shown; no refusal shows a success or changes the subscriptions; a TG found by name is added and the same subscription removed, each with exactly one authorized request (peer ID, slot 0, TG checked) and a profile re-read; every POST carries the CSRF header and one without it is `403`; reloads repeat nothing; the master found by country is saved after `confirm()` through the Configuration apply with only `dmrMasterHost1`, changing exactly DMRGateway `Address` and `Name` with one radio restart; the key is absent from the page, the network bodies and the logs |
| `--monitor` | YSF on with a `YSFGateway` stand-in, `MONITOR_INTERVAL=2`, `MONITOR_FAIL_AFTER=2`, `MONITOR_MODES=YSF`: the monitor shows YSF green; the stand-in is killed and restarted once through `sudo gospot-monitor` (the test `systemctl` records it), the API and the admin page report `YSF Net down since HH:MM, restarted 1×`; the second restart revives it and the line disappears; the wizard log has the down / restarted / up again lines; radio files and the DMR/MMDVMHost units untouched. Other scenarios run with `MONITOR_ENABLE=0`. |
| `--modes` | CFG-01, with DMR on and the YSFGateway defaults installed: switching YSF on shows its section without a write, reload or restart; one Apply writes `[System Fusion]`/`[System Fusion Network]` `Enable=1` and WiresX passthrough, keeps `[General]`, `[DMR]`, `[DMR Network]`, `[Modem]`, owner and mode; reopened through the menu it shows the saved value; switching YSF off writes `Enable=0` and keeps the YSF settings; on a 390 px phone leaving without Apply writes nothing. |
| `--profiles` | PROF-01: profile A (DMR, 438.800 MHz simplex, CC1) and profile B (DMR off, YSF on, 433.450 MHz, startup host YSF00001) saved from the Configuration page (0600 JSON owned by `gospot-wizard`, only `PROFILE_CONTROLS`); A, B, A switched on the Profiles page with the card's Switch button and the confirm dialog (difference first; after the confirm the dialog shows the progress line, then stays open with the summary card or the error with the rollback note, issue #33): B changes only the switches, frequencies and startup host in `/etc/MMDVM-Host.ini`, DMRGateway and YSFGateway, callsign/IDs/`[Modem]`/owner and mode unchanged, DMRGateway then MMDVMHost restarted; A → B → A byte-identical; an identical apply writes nothing; injected MMDVMHost failure rolls back with the error shown; stale difference 409; the admin header shows the profile and `(modified)`; the ON AIR card shows `modified` and Back to; Update profile after a manual ColorCode edit stores it and back (no write, no restart); pin stored, listed first and published for `/kiosk`; the admin header menu opens the same confirm; quick key ignored while typing, `1` switches to B; Back to A byte-identical; export, import (unknown control 422), rename, delete from the card menu; `PROFILES_SCREENSHOTS=<dir>` also saves `profiles.png` and `profiles-mobile.png`; no secret in responses, the page or the export; 1280 px and 390 px. |
| `--cli` | CLI-01: the `gospot` command line inside the container (the package's wrapper, `MANAGEMENT_PORT` pointed at the stand listener, the admin password and certificate in `WIZARD_CONFIG_DIR`): Configuration Colour Code `1 → 7` and Quick Edit `[DMR] ColorCode 1 → 5`, each first on the page and then with `gospot` from the same fixture, give byte-identical INIs with the same restarts (DMRGateway then MMDVMHost; MMDVMHost); the page shows the value the CLI wrote; an invalid value is `422` with no write; the BrandMeister API key typed in the page and read by `gospot keys set` from stdin give the same `/etc/bmapi.key` bytes, owner and mode; without sudo the management commands refuse; `power`, `factory-reset` and `restore` refuse without `--yes`; `service restart` reports the missing API route; every process command line and environment of the container is sampled meanwhile and neither the key nor the admin password appears there, in the CLI output or in the service logs |
| `--setup` | WIZ-01 Quick Setup, run with the factory admin password `raspberry`: a fresh state (Factory Reset from the packaged `gospot-defaults.zip`, no marker, then the marker `seed-configs` creates as the `gospot-radio` postinst does; factory callsign `NOCALL`); `/manage/` opens `#setup`; station (empty callsign and `M1ABC` refused, the DMR ID's name from a fixture `DMRIds.dat`), modem (grouped and searchable list, the port, *Check modem* reports that MMDVMHost is not running and starts nothing), frequency (band warning; Duplex shows RX/TX at once with the 1 Hz warning; back to Simplex), modes DMR and YSF adding their steps, DMR (a BrandMeister master reveals Hotspot Security, highlighted until set), YSF startup reflector, security (the factory password must change; mismatch refused), summary (the board's masked plan; nothing written or restarted until Apply); one Apply: the files, one radio restart, `mmdvmhost.service` enabled, the profile `DMR+YSF 433.450` saved, the password written `0600` last and the HTTPS restart scheduled; no secret in any answer, the page, browser storage, the stored profile or the service logs; the admin page then stays the admin page. Then the fresh state again and the same values typed into Configuration (its banner links to Quick Setup): the posted form is identical and every configuration file, the marker and the password file are byte-for-byte the same, with the same restarts and enabled units. Finally *Profiles → New with Quick Setup* (frequency, YSF only) saves a profile without Apply, writing and restarting nothing. `SETUP_SCREENSHOTS=<dir>` saves every step at 1280 px and 390 px (`docs/screenshots/setup-*.png`). |
| `--update` | Update notice: `fake_repo.py` serves a GoSpot apt repository signed with a throw-away key made by `run.sh` (`gospot 0.12.9-1`, `gospot-radio 0.12.8-1`), the stand's source file names that key as `Signed-By`, and a fixture dpkg status has both at `0.12.8-1`. The first admin page load makes the status panel fetch `InRelease` (real `gpgv`) and `Packages` (SHA256 from `InRelease`) exactly once, with the User-Agent `GoSpot-update-check`; `/manage/` and the Power page header show `Update available: 0.12.9-1` linking `/manage/#update`; the Update page lists both packages with installed and available versions and has no header notice; `/api/dashboard` `Update` matches; after the dpkg status moves to `0.12.9-1` the notice goes without a new request; no check error is logged; radio files and units untouched. `UPDATE_SCREENSHOTS=<dir>` saves the admin header at 1280 px and 390 px and the Update page. |
| `--preview` | Builds and runs `preview.go` as a loopback HTTP gateway and prints its URL for manual inspection. It is not part of any release and not meant for a real board |

How the isolation works, and therefore what the result means:

* A **dedicated `--internal` Docker network** and a per-run container built
  from `qa/real-write/Dockerfile` (`debian:bookworm-slim` plus `python3` and
  `sudo`, with the `gospot-wizard` and `mmdvm` system users), `--pids-limit`
  set. An internal network publishes no ports, so a `socat` relay forwards raw
  TLS bytes on loopback — TLS and authentication still terminate at the real Go
  server.
* **No host system bus.** A stub `systemctl` inside the container talks over
  one bind-mounted Unix socket to `qa/real-write/bridge.py` on the host, which
  accepts only `(dmrgateway|mmdvmhost).service (ok|fail)` and only restarts two
  disposable per-run `systemd-run --user` units. Failure injection is the test
  service exiting non-zero, and recovery requires systemd's own confirmation.
* The configuration files are copies of the INI fixtures under
  `image/stage-mmdvm/00-install/files/` with test-only identities, owned
  `mmdvm:mmdvm`. Credentials are generated per run.
* Only real artifacts are used: the UI is either freshly built or the release
  passed with `--dist`, the Go binary is cross-built from `panel/`, the four
  helpers are copied from `panel/helper/` and **SHA-256-verified inside the
  container**, and the sudoers file is generated from `debian/sudoers` and
  validated with `visudo -c`.
* Assertions are independent of the UI: both radio INIs are compared byte for
  byte against an oracle built separately, the restart history is read from the
  container's own event log, and leftover `previous.json`/`pending.json` are
  checked for.

Evidence is the `PASS …` lines on stdout, together with the applied SHA-256
digests, the UI hash verification line, the HTTPS status-code line and the
per-restart systemd results. On failure the script dumps the service results
and the service log, and the Python harness prints the page and the browser
console. Everything transient is removed by an `EXIT` trap (containers,
network, user units and the work directory); the runtime Docker image is kept
so a re-run is fast.

Requirements: Docker, Go, npm with local dependencies, Chromium with a matching
ChromeDriver, Python 3, OpenSSL, `socat`, and a working `systemctl --user` on
Linux. The first run needs Debian package access to build the container.

## 6. CI

`.github/workflows/deb-release.yml`, *Build and publish GoSpot Bookworm debs*,
runs **on every push to a branch** (`on: push`, `branches: ['**']`; not on
tag pushes, so a `v*` tag starts no build of its own; the build jobs are
skipped for a branch deletion). Top-level permissions are `contents: read`.

The `build` job on `ubuntu-24.04` checks out without submodules and without
persisted credentials, sets up Node 22 (npm cache keyed on
`dashboard/package-lock.json`) and Go from `panel/go.mod`, runs the test
list from §5, installs `qemu-user-static`, builds the dashboard package with
`DEB_VERSION="${base}+ci.${GITHUB_RUN_NUMBER}"`, asserts exactly one
`gospot_*_armhf.deb` with the expected `Version` and `Architecture`, runs
`scripts/test-deb-entry` on it, and uploads the `.deb` plus a `SHA256SUMS` as
the `bookworm-armhf` artifact.

The `plan` job reads `CI_RADIO_SUITES` from `gospot.conf` (comma separated,
`bookworm` and/or `trixie`; now `bookworm,trixie`) and hands it on as a matrix.

The `radio` job runs once per suite of that list, in parallel with `build`.
It clones the two Pi-Star repositories at the commits pinned in `gospot.conf`
(`REFERENCE_BINARIES_*_REPO`/`_REV`) to the `REFERENCE_BINARIES_*_DIR` paths
(only for the `sbin` tools, `platformDetect.sh` and firmware), runs the radio tests against them and
`radio/defaults/refresh --check` (first suite only),
registers QEMU for armv7 and restores the programs built from source and the
D-Star daemons of that suite from the cache (keys `radio-src-<suite>-` and
`radio-dstar-<suite>-` plus the build stamps; the first run per suite and
stamp builds them in an armv7 `debian:<suite>-slim` container, which takes
long). It then runs `radio/build-deb <suite>`: the first suite of the list
gets the same `+ci.<run>` version as `gospot`, every other one
`+ci.<run>+<suite>` (`0.7.0-1+ci.42+trixie`), so both builds fit into one
release and into one pool of the apt repository. `radio/build-deb` refuses
reference checkouts that are not at the pinned commits and fetches
`HostFilesUpdate.sh` from `client/` of `gospot-hostfiles` at
`HOSTFILES_CLIENT_REV`. The job checks the package fields, that
`HostFilesUpdate.sh` is in the package and, with `radio/test-deb`, that every
program of the installed package starts, and uploads it as the artifact
`radio-<suite>`.

**Trixie builds are behind that flag.** `trixie` is in `CI_RADIO_SUITES`
since gospot-repo maps the `+trixie` builds to its `trixie` suite and the
builds without a suffix to `bookworm`; every version release carries both
(`gospot-radio_<version>+trixie_armhf.deb` and the Bookworm build), and the
CI image is built with the Trixie one. Before that mapping the repository
put every `.deb` of a release into `bookworm`, where a Trixie build would
have replaced the Bookworm one, so the flag must not get ahead of
gospot-repo. `radio/build-deb trixie` is also what the local image build
uses.

The `release` job needs all of them. It checks out the whole history with
its tags and first runs `scripts/release-notes version`: the `Version` of
`dashboard/debian/control` and `radio/debian/control` must be the same, or
the job fails before publishing anything; `0.12.8-1` is the release version
`0.12.1` (an epoch and the Debian revision are dropped; a version that is not
`<major>.<minor>.<patch>`, such as `0.13.0~rc1-1`, gets no version release).
It re-verifies the dashboard checksum, writes a `SHA256SUMS` with one line
for `gospot` and one per `gospot-radio` build, and publishes:

* **Every push: a pre-release** under the per-run tag
  `deb-<run number>-<first 12 of the commit>` (title
  `Bookworm+Trixie armhf · build <run>`) — creating it or `--clobber`-ing the
  files if a re-run uses the same tag. These are the CI candidates of every
  branch; `install-release deb-…` installs them on the pilot board.
* **On the default branch, once per version: the release `v<version>`**
  (`v0.12.1`, title `GoSpot 0.12.1`, marked *latest*, the tag on the pushed
  commit) with the same `.deb` files and `SHA256SUMS`, if no release of that
  name exists yet. A later push with the same version only gets its
  pre-release; a tag `v<version>` without a release is left alone with a
  warning. The job runs one at a time per branch, so two pushes of one
  version cannot both create it. The notes come from `scripts/release-notes`:
  the commit subjects since the previous `v*` tag (before the first one:
  since the commit that set the previous version), grouped into versions
  (`Release x.y.z: …` subjects), features, fixes, documentation and
  build/tests/CI by their wording, without merges and without `[skip ci]`,
  `Evidence:` and `Backlog` commits; then how to install (apt, the `.deb`
  links per suite, `install-release v<version>`) and the `SHA256SUMS`. The
  headings and the install text are in English and Russian; the commit
  subjects are as written (English).

When it created `v<version>` it sends a `repository_dispatch`
(`gospot-release`) to the apt repository named by `APT_REPO_GITHUB` in
`gospot.conf` ([gospot-repo](https://github.com/shaposhnikoff/gospot-repo)),
which publishes only the `v*` releases, so it publishes the new version at
once instead of on its hourly run. The call uses the owner's GitHub App
(REPO-02): the secrets `GOSPOT_REPO_APP_ID` and `GOSPOT_REPO_APP_PRIVATE_KEY`
mint a one-hour installation token (`actions/create-github-app-token`) for
gospot-repo only, the app having *Contents: Read and write* there and
nothing elsewhere. Without the secrets, or if a step fails, it only leaves a
warning, the release job still succeeds and the hourly run publishes.

So every commit gets a pre-release with **both packages** and their
`SHA256SUMS`, and every new version on `main` a release `v<version>`. The
newest version is always <https://github.com/shaposhnikoff/gospot-radio/releases/latest>
(`RELEASE_GITHUB` in `gospot.conf`); pre-releases are never *latest*.

The releases before 2026-11-28 were all `deb-*` releases. They stay, marked
as pre-releases, and `v0.12.1` was created from the files of
`deb-24-d427e2004da5` by `scripts/migrate-releases.sh` (dry run by default,
`--apply` to act: it creates `v<version>` from the newest `deb-*` release or
`--from deb-…` with the notes since the first `deb-*` release, keeping the
build workflow disabled meanwhile, then marks every `deb-*` release a
pre-release).

When it created `v<version>` it also starts `image.yml` for it (the job has
`actions: write` for that): a `workflow_dispatch` made with `GITHUB_TOKEN`
starts a run, a release event would not. If the call fails it leaves a
warning with the command to run by hand. The OS image of the release is then
built from its packages, checked and attached to it
([The image in CI](#the-image-in-ci)); the local build (`image/build.sh`)
stays supported.

## 7. Deploying a release to a board

The supported paths install **published, verified packages** — no source
sync, no rebuild on the board:

```sh
cd dashboard
scripts/install-release v<major>.<minor>.<patch>      # one version release (v0.12.1)
scripts/install-release deb-<run number>-<commit12>   # one CI pre-release (any branch: candidates)
scripts/install-release --apt                         # the newest versions in the board's apt source
```

**Release mode.** The tag must match `^v[0-9]+\.[0-9]+\.[0-9]+$` or
`^deb-[0-9]+-[0-9a-f]{12}$`; both forms carry the same kind of files. The
script downloads `SHA256SUMS` and every `.deb` it lists from that GitHub
release of `RELEASE_GITHUB`:
exactly one `gospot` and one `gospot-radio` per suite (a build without a
suffix is for the first suite of `CI_RADIO_SUITES`, `…+trixie` for Trixie).
It verifies the digests, checks each package's `Package` and `Architecture`
fields, prints the release tag, the checksums and which `gospot-radio` is
for which suite, and streams the packages over SSH to `DEPLOY_HOST` from the
settings (`gospot3`) with `BatchMode=yes` and `StrictHostKeyChecking=yes`.
The board installs `gospot` and the `gospot-radio` of its own
`VERSION_CODENAME`, and refuses a release that has none for it (a Bookworm
build is never put on Trixie).

**`--apt` mode** is how a board gets what the apt repository offers, exactly
as the Update page or `apt upgrade` would. It needs the source
`APT_SOURCE_FILE`, which the `gospot` package adds, and refuses the board
before running apt without it. It runs `apt-get update`, prints
`apt-cache policy gospot gospot-radio`, installs both with one
`apt-get install gospot gospot-radio` and requires the installed versions to
be the candidates it saw (apt does not downgrade, so a board that runs a
newer branch build fails here instead of silently staying on it).

In both modes the board first asserts its host name and architecture, takes
a **before** snapshot (the SHA-256, owner, group and mode of both radio INIs
and the `ActiveState` and `InvocationID` of `mmdvmhost.service` and
`dmrgateway.service`), installs with `sudo -n apt-get install` (not
`dpkg -i`, so a dependency missing on the board comes from the archive; with
`--force-confold`, so the board's `gospot.conf` is kept and `postinst` merges
new keys into it), runs `dpkg -V gospot gospot-radio` tolerating only the
conffile line, checks that `gospot-stage`, `gospot-wizard`, `gospot-panel`
and `gospot-hostfiles.timer` are active (the radio services keep whatever
state they had), waits for the management listener to answer `401` without
credentials using the board's own certificate and for the operator page to
be byte-identical to the installed `index.html` (each probed once a second,
at most `DEPLOY_READY_SECONDS` times: the listeners the install restarted
refuse or end the TLS handshake for a moment, which `curl --retry` does not
cover), and re-takes the snapshot requiring it to be unchanged:

```
PASS both packages installed (release): operator bytes match; both radio INIs,
     ownership, modes, unit states and InvocationIDs unchanged
```

A check that fails prints `FAIL <check>` and the command's output, and the
script exits 1. A changed snapshot prints `FAIL radio state`, the
before/after diff and the journal of both radio units since the first
snapshot. The comparison is strict: a radio unit that is inactive because
its `ExecCondition` skips it (for example `dmrgateway.service` with the DMR
network off) still gets a new `InvocationID` each time something starts it.
Up to 0.12.6 `gospot-watchdog` "restarted" such units every few minutes, so
a run during which it did failed with `+InvocationID=…` on that unit and a
`Skipped due to 'exec-condition'` journal line (issue #29, both failed runs
on gospot3 on 2026-11-28); the watchdog now asks the same
`gospot-radio-condition` first and leaves such units alone. Anything that
still starts a radio unit during the install fails the run, as it should.

The other scripts in the tree are development aids, not release paths, and each
says so: `panel/deploy.sh` and `panel/deploy-wizard.sh` install a
freshly cross-built binary and a generated unit onto the fixed pilot board (see
`panel/README.md` and `panel/WIZARD.md`); `scripts/release-gospot3` chains the
checks, the build and both of those; `scripts/deploy-gospot3` manages the
Python staging server under `/opt/gospot-stage/` and installs no package at
all. Converting a board from the upstream radio layout to the Pi-Star layout is
`radio/migrate-board <gospot-radio_*.deb>`, which backs everything up, has a
`trap … ERR` rollback and verifies the modem banner and the DMR master login
before declaring success.

Do not present a deployment of the native part as an installation of the full
dashboard, and do not change a working Raspberry Pi for a test — write,
failure and rollback runs belong on the isolated fixtures.

## 8. Conventions a contributor must follow

1. **No PHP.** Not in the sources, not in the packages, not in the
   dependencies, not at runtime; no build or install step may need PHP, PHP-FPM
   or the old PHP docroot. A port must not be replaced by a shell around PHP,
   an iframe, a proxy to a PHP page, or a link to the old admin UI or another
   board — every function must work through GoSpot's own UI and API on the
   target node. `Pi-Star_DV_Dash` at revision `10bf34c9` stays an immutable
   external reference; it is not part of the product, its package or its
   required runtime. `scripts/audit-native.mjs`, the radio build's own checks
   and `image/verify-artifact.sh` all enforce this.
2. **Paths only in `gospot.conf`.** Add a new path, port or parameter to
   `dashboard/gospot.conf` with a comment **first**, then read it from
   the code. Hard-coding such a value in code, scripts, units, `sudoers` or
   tests is forbidden; `sudoers` and systemd drop-ins are generated at build
   time. The only exceptions are the installed path of the settings file itself
   and standard OS tools. `panel/config_test.go` loads the repository copy, and
   `scripts/test-native-runtime.mjs` compares it with the packaged one.
   Keep the format strict: `KEY=value` per line, `#` comments, no quotes, no
   spaces, no expansion — Bash, Go and Python must all read it identically.
   After editing the file on a board, restart `gospot-panel`, `gospot-wizard`
   and `gospot-stage`; a new key is appended to a locally edited conffile by
   `gospot-conf-merge` on upgrade.
3. **A module is finished only when its tests are green.** When a page,
   section, helper or package is done, write the tests and check **all** of its
   behaviour before moving on: Go, Python-helper and frontend unit tests for
   every write rule, refusal and rollback; then the end-to-end Chromium run on
   the isolated stand (open → change → save → open again, with an independent
   check of the files, their modes and the service restarts); then the package
   build, `scripts/test-deb-entry`, and a check on the pilot board that does not
   harm the radio side. A red test is fixed now, not later.
4. **Keep the classic look and the speed.** The dashboard, the admin UI and
   every section reproduce the reference markup, block order, labels, colours
   and colouring rules. Deviate only for security or usability. A page polls
   one JSON endpoint; logs are followed by a single long-running reader; INI
   files are re-read only when they change; nothing forks `grep` or `tail` per
   request.
5. **Both languages, always.** Every document exists as `<name>.md` and
   `<name>.ru.md`, and editing one without the other counts as unfinished.
6. **Record evidence, not claims.** Save the command, the actual output and the
   exit status; distinguish clearly between a field being displayed, a
   successful file write on the stand, a simulated command and an action
   confirmed on hardware. Never publish passwords, PSKs or tokens.
