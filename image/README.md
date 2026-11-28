# GoSpot OS image (Raspberry Pi OS Trixie, armhf)

`image/build.sh` builds a Raspberry Pi OS Lite **Trixie (Debian 13) armhf**
image with Docker and a pinned [pi-gen](https://github.com/RPi-Distro/pi-gen),
locally or in CI.
The GoSpot software comes from two local Debian packages installed with
`apt-get install ./…deb` inside the image, so their dependencies resolve from
the Raspberry Pi OS archive:

| Package | Built by |
| --- | --- |
| `gospot-radio_*_armhf.deb` | `radio/build-deb trixie` (radio programs and D-Star daemons built from pinned upstream sources for Trixie, Pi-Star tools and units) |
| `gospot_*_armhf.deb` | `dashboard/scripts/build-deb` (Go panel, UI, helpers; no PHP) |

CI builds the image of every release `v<version>` from that release's
packages and attaches it to the release (see [In CI](#in-ci)); the local build
stays supported. Every path, name and port used by the build, the checks and the first
boot is in the settings file named by [`image/settings.path`](settings.path)
(now [`dashboard/gospot.conf`](../dashboard/gospot.conf): `IMAGE_*`,
`BOOT_*`, `RADIO_PACKAGE`, `DASHBOARD_PACKAGE`, `WIZARD_SECRETS_HELPER` and the
dashboard and radio keys). The installed path of that file is taken from the
dashboard package's conffiles; package, unit, image and host names are
settings, so a renamed product rebuilds by changing the settings only.

## Build

Requirements: Linux x86-64 or arm64 host, rootful Docker that allows
privileged containers and loop devices, `binfmt_misc` with an ARM entry that
has the `F` flag (`qemu-user-static`/`qemu-user-binfmt`; not needed on an
arm64 CPU with AArch32, which runs armhf programs itself), Git, Go, Node/npm
(dashboard UI), `dpkg-deb`, about 25 GB free under `/var/tmp` and network
access to GitHub, Docker Hub and the Raspberry Pi OS archive. The radio build
compiles the radio programs from the upstream sources pinned in the settings
(`RADIO_SRC_*`, see `docs/BUILD.md`); for the Pi-Star tools, firmware and
default configurations it also needs the two Pi-Star checkouts outside this
repository that `REFERENCE_BINARIES_BIN_DIR` and `REFERENCE_BINARIES_SBIN_DIR`
of the settings point at.

```sh
./image/build.sh                    # packages + image + offline verification
./image/build.sh --prepare-only     # packages + pi-gen context, no Docker build
RADIO_DEB=… DASHBOARD_DEB=… ./image/build.sh   # reuse built packages
./image/boot-test.sh /var/tmp/gospot-*-build.*/pi-gen/deploy/*.img.xz  # run the system in a chroot
```

Each run creates `IMAGE_BUILD_PARENT/$IMAGE_NAME-build.XXXXXXXXXX/` (default
`/var/tmp`, outside the repository). The image, its `.sha256`, a `.manifest`
(pi-gen commit, source commit, package versions and SHA-256) and the build logs
end up in `pi-gen/deploy/`. `--arch` selects the architecture (`IMAGE_ARCH`,
only `armhf` now); arm64 needs a pinned pi-gen `arm64` branch commit and arm64
packages first.

pi-gen builds in an i386 container on every 64-bit host. On an arm64 host
`build.sh` gives it pi-gen's native base image instead (an arm64 host cannot
run an i386 container without emulating all of it); with AArch32, as on
GitHub's `ubuntu-24.04-arm` runners, the whole build then runs without qemu.

## In CI

`.github/workflows/image.yml` (*Build the GoSpot OS image*) runs on
`ubuntu-24.04-arm`. The release job of `deb-release.yml` starts it right
after it creates a release `v<version>`; by hand:

```sh
gh workflow run image.yml -f release=v0.12.1     # empty: the latest release
gh workflow run image.yml -f test_release=true   # attach to a new pre-release image-test-<run> instead
```

It does not rebuild the packages: it downloads the release's `gospot` and the
`gospot-radio` build for `IMAGE_SUITE` (`+trixie`), checks them against the
release's `SHA256SUMS` and their version against the tag, and runs
`RADIO_DEB=… DASHBOARD_DEB=… image/build.sh` on the release's commit with
`image/` of the workflow's commit (the manifest names both when they differ).
Then `verify-artifact.sh` and `boot-test.sh` run on the result, and the
release gets `IMAGE_NAME-<version>.img.xz`, its `.sha256`, its `.manifest`,
`image-verify-<version>.txt` and `image-boot-<version>.txt`; its notes get an
*OS image* block with the link and SHA-256 (replaced, not repeated, on a
re-run). Finally the workflow downloads the published image again and checks
its `.sha256`. Reports and logs are also kept as the workflow artifact
`image-<version>-reports`.

Stages: `stage0 → stage1 → stage2` (Lite, not exported) `→ stage-local`:

| Sub-stage | Does |
| --- | --- |
| `00-packages` | `apt-get install` of both local packages; parks the GoSpot apt source the `gospot` postinst added (`APT_SOURCE_FILE` → `IMAGE_APT_SOURCE_PARKED`); enables `IMAGE_ENABLE_UNITS` (panel, management, operator panel, the two host-file timers); removes the management credentials the postinst created in the build container |
| `01-firstboot` | installs `IMAGE_FIRSTBOOT_SCRIPT` and its unit, ordered before `gospot-wizard.service` |
| `02-uart` | `enable_uart=1`, no serial console on the modem UART, serial gettys masked |

**apt repository.** The `gospot` postinst adds the source of the signed
GoSpot apt repository for the image's suite (`APT_SOURCE_FILE`, `Suites:
trixie`, `Signed-By: APT_REPO_KEYRING`), so a flashed board updates GoSpot
with `apt upgrade` and the dashboard's Update page. While pi-gen's export
stage runs its final `apt-get dist-upgrade`, that source is parked:
`00-packages` moves it to `IMAGE_APT_SOURCE_PARKED`, and `build.sh` adds
`export-image/02-set-sources/03-run.sh`, which moves it back unchanged right
after. Otherwise the dist-upgrade would replace the locally built packages
with the repository's, and the image would no longer hold what the manifest
names. The image ships no package lists of the repository; the first
`apt update` on the board fetches them.

pi-gen settings: hostname `IMAGE_HOSTNAME` (`gospot`), first user
`GOSPOT_LINUX_USER` (`gospot`) with the Pi-Star password `raspberry`,
`DISABLE_FIRST_BOOT_USER_RENAME=1`, SSH enabled, cloud-init kept for
Raspberry Pi Imager customisation (`IMAGE_ENABLE_CLOUD_INIT`). pi-gen deletes
the SSH host keys; every board generates its own on first boot.

The pinned commits fix the **inputs**; Raspberry Pi OS packages, kernel and
firmware come from the live archive at build time, so two builds of the same
sources are not byte-identical. Keep the manifest and SHA-256 with a release.

## First boot and logins

No credential is shared between boards flashed from one image:

- The first-boot unit (`IMAGE_FIRSTBOOT_UNIT`, `gospot-firstboot.service`) runs once (until `IMAGE_FIRSTBOOT_DONE` exists),
  after the network is up and before `gospot-wizard.service`. It deletes any
  management credential in `WIZARD_CONFIG_DIR` and runs the dashboard
  package's credentials helper (`WIZARD_SECRETS_HELPER`) — the code path of the package postinst —
  which creates this board's TLS key and self-signed certificate
  (`CN=gospot`, SAN with the host name and current addresses). An
  interrupted first boot writes no marker and runs again on the next boot.
- SSH host keys are generated on first boot by Raspberry Pi OS.
- Radio units stay **disabled**, as after installing `gospot-radio`. The
  dashboard has no enable buttons: the first **Configuration > Apply** that
  leaves an MMDVMHost mode on with a **Radio/Modem Type** chosen enables
  `mmdvmhost.service` (which starts the gateways of the enabled modes) and
  `gospot-watchdog.service`; an Apply with a mode on and no modem type is
  refused (issue #30). Otherwise `sudo systemctl enable --now
  mmdvmhost.service`.

Default logins, as on a classic Pi-Star image:

| Where | User | Password |
| --- | --- | --- |
| SSH / console | `gospot` | `raspberry` |
| Management (admin) web UI, `https://gospot:8788/manage/` | `gospot` | `raspberry` |
| Operator panel, `http://gospot:8789/` | — | — |

Change the password in **Configuration > Remote Access Password**: it sets
the admin web password and the `gospot` SSH password together (the page, like
Pi-Star, refuses `raspberry`). The management certificate is self-signed;
compare its fingerprint on the console before trusting it:

```sh
openssl x509 -in /etc/gospot/wizard/tls-cert.pem -noout -fingerprint -sha256
```

## Verification

- `image/stage-local/01-firstboot/tests/test_firstboot.sh` — unit tests of
  the first boot and the shared credentials helper (unprivileged).
- `image/stage-local/00-packages/tests/test_apt_park.sh` — the apt source
  parked by `00-packages` and restored by the export step `build.sh`
  generates, in a fake root filesystem (unprivileged).
- `image/verify-artifact.sh IMAGE RADIO_DEB DASHBOARD_DEB` (run by
  `build.sh`) attaches the image read-only through a loop device (`sudo`) and
  checks package versions and files, enabled/disabled units, absence of PHP,
  nginx and php-fpm, absence of credentials and SSH host keys, the packaged
  `gospot.conf` against the repository copy, sudoers (`visudo -c` in the
  image), the Pi-Star layout, library resolution, the apt source (suite,
  address, `Signed-By`, unchanged from the package's copy, not left parked)
  and the fingerprint of its key, and the UART settings.
- `image/boot-test.sh IMAGE` enters a copy of the image with `chroot` (natively
  on an arm64 CPU with AArch32, otherwise through qemu-user), runs first boot, starts the three panel listeners as their units
  do and probes the status API, the operator UI, `/kiosk` and `/manage/`
  (401 without or with wrong credentials, 200 with the first-boot password);
  24 checks. `image/test-boot-test.sh` keeps its safety rules (no host
  directory mounted into the image, no recursive delete). Details in
  [../docs/IMAGE-TESTING.md](../docs/IMAGE-TESTING.md).
- `image/qemu-boot.sh` (QEMU `raspi2b`) is kept but is not an acceptance
  check: the emulated USB Ethernet never comes up.

`image/stage-mmdvm/00-install/files/` is not part of the image any more: it
holds the two INI fixtures (`MMDVM-Host.ini`, `DMRGateway.ini`) that the
dashboard tests and `qa/real-write` start from.
