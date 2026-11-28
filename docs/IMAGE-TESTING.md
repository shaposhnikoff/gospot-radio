# Testing a built image

[Русская версия](IMAGE-TESTING.ru.md)

A GoSpot image is accepted by three checks, from the cheapest to the most
complete:

| Check | What it proves | Needs |
|---|---|---|
| `image/stage-local/01-firstboot/tests/test_firstboot.sh` | the first-boot script in isolation | nothing (unprivileged) |
| `image/verify-artifact.sh IMAGE RADIO_DEB DASHBOARD_DEB` | the files in the image are right (84 offline checks, see [BUILD.md](BUILD.md#verifying-an-image)) | `sudo`, qemu-user (none on an arm64 CPU with AArch32) |
| `image/boot-test.sh IMAGE` | the installed system actually runs: first boot, the three services, every listener (23 checks) | `sudo`, qemu-user (none on an arm64 CPU with AArch32) |

After these, a flashed live board is the final word: radio, modem, Wi-Fi and
the real systemd start-up can only be seen there (see
[RF-ACCEPTANCE.md](RF-ACCEPTANCE.md)).

This document covers `boot-test.sh`: how it works, why it is built this way,
and how to run it.

## What boot-test.sh does

The script runs the image's own armhf programs on the build machine, inside
a **chroot** on a copy of the image:

1. Decompresses (or copies) the image to a scratch directory under
   `IMAGE_BUILD_PARENT` (or `BUILD_PARENT` if set) and attaches it to a loop
   device.
2. Mounts the root partition, then the boot partition on `/boot/firmware`.
3. Makes sure the image's armhf programs run here. An arm64 CPU with
   AArch32 (the Neoverse-N2 of GitHub's `ubuntu-24.04-arm` runners, a
   Raspberry Pi 3/4/5 on a 64-bit OS) runs them itself; on any other host
   the script copies `qemu-arm-static` into the root, so they run through
   `binfmt_misc`. If the image's `/bin/true` does not run, it stops there.
4. Gives the chroot **fresh** kernel file systems: its own `proc`, a
   read-only `sysfs`, a `tmpfs` for `/dev` holding just the few nodes the
   programs need (`null`, `zero`, `full`, `random`, `urandom`, `tty`), a
   `devpts` instance of its own, and a `tmpfs` for `/run`.
5. Checks the installed system before anything has run.
6. Runs the first-boot script (`IMAGE_FIRSTBOOT_SCRIPT`) the way
   `IMAGE_FIRSTBOOT_UNIT` does on a board.
7. Starts the three panel listeners with the same accounts and arguments
   as `gospot-panel`, `gospot-stage` and `gospot-wizard`. The management
   listener gets its credentials through `CREDENTIALS_DIRECTORY`, as
   systemd's `LoadCredential=` would hand them over.
8. Probes every listener with `curl` from inside the chroot.
9. Cleans up: it stops the programs, unmounts everything in reverse order,
   detaches the loop device and deletes the copy.

It is a chroot, not `systemd-nspawn`. systemd does not run inside: the
services are started by the script, not by their units. Unit ordering and
dependencies are checked statically by `verify-artifact.sh`, and the real
start-up on a live board.

The chroot shares the build machine's network. The listeners therefore bind
`127.0.0.1` only, on the first free ports near `PANEL_PORT`,
`OPERATOR_PORT` and `MANAGEMENT_PORT` from `gospot.conf`. Nothing is exposed
to the network, and a dashboard already running on the machine is not
disturbed.

## The checks

**Before anything runs**

- the architecture is `IMAGE_ARCH` and the release is `IMAGE_SUITE`;
- `gospot` and `gospot-radio` are installed;
- every unit of `IMAGE_ENABLE_UNITS` and the first-boot unit are enabled;
- `mmdvmhost` is **not** enabled (the operator enables the radio);
- the image carries no management credentials and no SSH host keys. Every
  board must create its own.

**First boot**

- first boot writes the admin password;
- first boot writes a valid TLS key pair (`openssl x509 -checkend 0`);
- first boot leaves its done marker.

**The running services**

- the status API (`/api/dashboard`) answers `200`;
- the operator UI and `/kiosk` answer `200`, and the page is the GoSpot
  dashboard;
- `/manage/` answers `401` without credentials and `401` with a wrong
  password;
- `/manage/` and `/manage/api/system` answer `200` with the password first
  boot wrote.

The first-boot output is printed with anything that looks like a key or a
password replaced by `<hidden>`. The probes read the password inside the
chroot and never print it.

## Running it

```sh
# once: qemu-user with binfmt_misc
sudo apt install qemu-user-static

image/boot-test.sh /var/tmp/gospot-*-build.*/pi-gen/deploy/*.img.xz
```

The script ends with `N/23 checks passed` and exits `0` only when all of
them pass. It takes a few minutes, most of it decompressing the image and
the 30 seconds the services get to start. Keep the output with a release as
`dashboard/qa/evidence/image-boot-<image>.txt`; the image workflow attaches
it to the release as `image-boot-<version>.txt`
([BUILD.md](BUILD.md#the-image-in-ci)).

It needs `sudo` (loop devices, mounts, `chroot`), `losetup`, `curl` and
`xz`, and — unless the CPU runs armhf programs itself — `qemu-arm-static`
with a registered `qemu-arm` handler. Paths, unit names
and ports come from the settings file named in `image/settings.path`.

### If it stops with "still mounted"

When a mount under the scratch directory cannot be removed, the script
**leaves everything in place** and lists the mounts. To clean up by hand:

```sh
findmnt -rn -o TARGET | grep /var/tmp/gospot-trixie-armhf-boot.   # what is left
sudo umount /var/tmp/gospot-trixie-armhf-boot.XXXXXXXX/root/dev/pts  # deepest first
# ...the other mounts, ending with root/boot/firmware and root
losetup -a | grep disk.img          # the loop device, if still attached
sudo losetup -d /dev/loopN
```

Delete the directory only after `findmnt` shows nothing under it.

## Why it is built this way

### Why not a full emulated Raspberry Pi

The first approach was `image/qemu-boot.sh`: it boots the image under
`qemu-system-arm -M raspi2b` with the image's own kernel, device tree and
initramfs. The kernel boots, but the emulated USB Ethernet of that machine
never comes up, so the guest has no network and nothing can be probed. That
script stays in the repository, but it is **not** an acceptance check
today. The chroot gives up the real kernel and systemd in exchange for a
test that runs reliably in minutes. A live board covers what the chroot
cannot.

### The safety rules, and the incident behind them

An earlier version of `boot-test.sh` gave the chroot this machine's `/dev`,
`/proc`, `/sys` and `/run` with `mount --rbind`. Its clean-up ended with a
recursive delete of the scratch directory. One run left a bind mount in
place, and the recursive delete went through it: it **deleted the host's
`/dev` and `/run`**, and the machine had to be rebooted.

The script is now built so that this cannot happen again:

- **No host directory is ever mounted into the image.** `proc`, `sysfs`,
  `devpts` and both `tmpfs` are new instances. A mistake inside the chroot
  can only damage the chroot.
- **No recursive delete.** The clean-up deletes two known files (the disk
  copy and the logs), then removes the directories with `rmdir`. `rmdir`
  removes only empty directories, so it fails instead of deleting through
  a mount.
- **A leftover mount stops the clean-up.** Before deleting anything the
  script asks `findmnt` for mounts under the scratch directory. If any
  remains, it prints them and stops.
- **Busy mounts get time.** Each unmount is retried for about ten seconds
  after the programs are stopped, then detached lazily. Only an unmount that
  really took effect lets the clean-up continue.

`image/test-boot-test.sh` keeps these rules in force. It needs `sudo` to
mount one sacrificial `tmpfs` in a temporary directory, and it checks that:

- `boot-test.sh` contains no recursive `rm` and no `--bind`/`--rbind`;
- its probe ports come from the settings file;
- it checks for leftover mounts;
- with a mount left in place, the clean-up keeps the file inside it and the
  disk copy;
- with nothing mounted, the clean-up removes everything.

Run it after any change to `boot-test.sh`:

```sh
image/test-boot-test.sh      # 9/9 checks passed
```
