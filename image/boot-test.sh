#!/usr/bin/env bash
# boot-test.sh IMAGE[.xz]: run the system inside a built image and probe it.
#
# The image's root partition is attached to a loop device, mounted on a
# writable copy and entered with chroot; the armhf programs run natively on
# an arm64 machine whose CPU has AArch32, otherwise through qemu-arm-static
# (binfmt_misc). First boot runs, then the three services start and every
# listener is probed.
#
# Safety: the chroot gets fresh proc, sysfs and tmpfs instances, never a bind
# of this machine's /dev, /run or /proc, and the script never deletes a
# directory tree. It removes the disk copy and then rmdir's the mount points,
# which fails loudly instead of deleting through a mount that is still there.
#
# This complements verify-artifact.sh, which inspects the image offline:
# together they cover "the files are right" and "the system actually runs".
# qemu-system-arm -M raspi2b was tried instead and abandoned: its emulated USB
# ethernet never comes up, so a guest there has no network to probe.
#
# Needs: sudo, losetup, curl, xz; qemu-arm-static with binfmt_misc unless the
# machine runs armhf programs itself.
# Paths, ports and names come from the settings file named in settings.path.
set -euo pipefail
[[ $# == 1 && -f $1 ]] || { echo "Usage: $0 IMAGE.img[.xz]" >&2; exit 2; }
img=$(realpath -e "$1")
here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=/dev/null
source "$(realpath -e "$here/$(cat "$here/settings.path")")"

# Service accounts are named after their units (see dashboard/scripts/build-deb).
IFS=, read -ra enable_units <<<"$IMAGE_ENABLE_UNITS"
wizard_user=${UNIT_WIZARD%.service}
panel_user=${wizard_user%-wizard}-panel
stage_user=${wizard_user%-wizard}-stage
web_user=${wizard_user%-wizard}

chosen=()
free_port() { # near the configured port: one nothing listens on and not chosen yet
	local p
	for p in $(seq "$1" "$(($1 + 40))"); do
		[[ " ${chosen[*]} " == *" $p "* ]] && continue
		ss -ltn "sport = :$p" | grep -q LISTEN || { chosen+=("$p"); echo "$p"; return; }
	done
	echo "no free port near $1" >&2; exit 1
}
# The chroot shares this machine's network, so the services listen on free
# ports near their configured ones; command substitution would lose `chosen`.
free_port "$PANEL_PORT" >/dev/null; panel_port=${chosen[-1]}
free_port "$OPERATOR_PORT" >/dev/null; operator_port=${chosen[-1]}
free_port "$MANAGEMENT_PORT" >/dev/null; wizard_port=${chosen[-1]}
# An arm64 CPU with AArch32 runs the image's programs itself; anything else
# needs qemu-arm in binfmt_misc (checked once the image is mounted).
qemu=
if [[ -e /proc/sys/fs/binfmt_misc/qemu-arm ]]; then
	qemu=$(command -v qemu-arm-static) || { echo "qemu-arm-static is not installed" >&2; exit 1; }
elif [[ $(uname -m) != aarch64 ]]; then
	echo "binfmt_misc has no qemu-arm handler (install qemu-user-static)" >&2; exit 1
fi

work=$(mktemp -d "${BUILD_PARENT:-$IMAGE_BUILD_PARENT}/$IMAGE_NAME-boot.XXXXXXXX")
root=$work/root loop= mounted=()
mount_in() { # mount_in TYPE SOURCE RELATIVE_PATH [OPTIONS]
	sudo mkdir -p "$root/$3"
	sudo mount -t "$1" "$2" "$root/$3" ${4:+-o "$4"}
	mounted=("$3" "${mounted[@]}")  # unmount in reverse order
}
unmount_tries() { # a mount a program still holds needs a moment, then force
	local target=$1 i
	for i in 1 2 3 4 5; do
		mountpoint -q "$target" || return 0
		sudo umount "$target" 2>/dev/null && return 0
		sleep 2
	done
	sudo umount -l "$target" 2>/dev/null
	! mountpoint -q "$target"
}
cleanup() {
	local rc=$? m
	set +e
	sudo pkill -f "$DASHBOARD_LIB_DIR/panel -" 2>/dev/null
	sleep 2
	for m in "${mounted[@]}"; do unmount_tries "$root/$m"; done
	unmount_tries "$root/boot/firmware"
	unmount_tries "$root"
	[[ -n $loop ]] && sudo losetup -d "$loop" 2>/dev/null
	# Never a recursive delete: a leftover mount must stop the clean-up, not be
	# deleted through. rmdir removes only empty directories.
	if findmnt -rn -o TARGET | grep -q "^$work"; then
		echo "still mounted under $work; left in place on purpose:" >&2
		findmnt -rn -o TARGET | grep "^$work" >&2
		return $rc
	fi
	sudo rm -f "$work/disk.img" "$work"/*.log
	sudo find "$work" -depth -type d -exec rmdir {} + 2>/dev/null
	[[ -d $work ]] && echo "note: $work was not empty and stays" >&2
	return $rc
}
trap cleanup EXIT

checks=0 failures=0
check() { # check DESCRIPTION COMMAND...: PASS when the command succeeds
	local what=$1; shift
	checks=$((checks + 1))
	if "$@"; then echo "PASS $what"; else echo "FAIL $what"; failures=$((failures + 1)); fi
}
inside() { sudo chroot "$root" /bin/bash -c "$1"; }
quiet() { "$@" >/dev/null 2>&1; }

echo "Image: $img"
mkdir -p "$root"
case $img in
	*.xz) xz -dc "$img" >"$work/disk.img" ;;
	*) cp --reflink=auto "$img" "$work/disk.img" ;;
esac
loop=$(sudo losetup --show -fP "$work/disk.img")
sudo mount "${loop}p2" "$root"
sudo mount "${loop}p1" "$root/boot/firmware"
[[ -z $qemu ]] || sudo cp "$qemu" "$root/usr/bin/"
sudo chroot "$root" /bin/true ||
	{ echo "this machine runs no $IMAGE_ARCH programs: no AArch32 and no qemu-arm in binfmt_misc" >&2; exit 1; }
# Fresh instances only. /dev is a tmpfs with the few nodes the programs need,
# never this machine's devtmpfs, which is shared and would be damaged by a
# careless write or delete inside the chroot.
mount_in proc proc proc
mount_in sysfs sys sys ro
mount_in tmpfs tmpfs dev mode=0755
mount_in tmpfs tmpfs run mode=0755
mount_in devpts devpts dev/pts "newinstance,ptmxmode=0666,mode=0620"
sudo sh -c "cd '$root/dev'
	mknod -m 666 null c 1 3; mknod -m 666 zero c 1 5; mknod -m 666 full c 1 7
	mknod -m 666 random c 1 8; mknod -m 666 urandom c 1 9; mknod -m 666 tty c 5 0
	ln -sf pts/ptmx ptmx; ln -sf /proc/self/fd fd
	ln -sf /proc/self/fd/0 stdin; ln -sf /proc/self/fd/1 stdout; ln -sf /proc/self/fd/2 stderr"

# --- the installed system, before anything runs ---
check "the image is $IMAGE_ARCH" test "$(inside 'dpkg --print-architecture')" = "$IMAGE_ARCH"
check "the image is $IMAGE_SUITE" test "$(inside '. /etc/os-release; echo $VERSION_CODENAME')" = "$IMAGE_SUITE"
for pkg in "$DASHBOARD_PACKAGE" "$RADIO_PACKAGE"; do
	check "$pkg installed" quiet inside "dpkg-query -W -f='\${db:Status-Abbrev}' $pkg | grep -q '^ii'"
done
for u in "${enable_units[@]}" "$IMAGE_FIRSTBOOT_UNIT"; do
	check "$u enabled" test "$(inside "systemctl is-enabled $u 2>/dev/null")" = enabled
done
check "$UNIT_MMDVMHOST not enabled" test "$(inside "systemctl is-enabled $UNIT_MMDVMHOST 2>/dev/null")" != enabled
check "no management credentials yet" test -z "$(inside "ls -A $WIZARD_CONFIG_DIR 2>/dev/null")"
check "no SSH host keys yet" test -z "$(inside 'ls /etc/ssh/ssh_host_* 2>/dev/null')"

# --- first boot ---
inside "$IMAGE_FIRSTBOOT_SCRIPT" >"$work/firstboot.log" 2>&1 || true
sed 's/[A-Za-z0-9+/=]\{20,\}/<hidden>/g' "$work/firstboot.log" | sed 's/^/  /'
check "first boot wrote the admin password" quiet inside "test -s $WIZARD_CONFIG_DIR/admin-password"
check "first boot wrote a valid TLS key pair" quiet inside \
	"test -s $WIZARD_CONFIG_DIR/tls-key.pem && openssl x509 -in $WIZARD_CONFIG_DIR/tls-cert.pem -noout -checkend 0"
check "first boot marked itself done" quiet inside "test -e $IMAGE_FIRSTBOOT_DONE"

# --- the services, started the way their units start them ---
inside "install -d -o $panel_user -g $panel_user $DASHBOARD_STATE_DIR 2>/dev/null
	d=/run/boot-test-cred; mkdir -p \$d
	install -m600 -o $wizard_user $WIZARD_CONFIG_DIR/tls-key.pem \$d/tls-key
	install -m600 -o $wizard_user $WIZARD_CONFIG_DIR/admin-password \$d/admin-password
	chown $wizard_user \$d
	su -s /bin/sh $panel_user -c '$DASHBOARD_LIB_DIR/panel -listen 127.0.0.1:$panel_port' >/tmp/panel.log 2>&1 &
	su -s /bin/sh $stage_user -c '$DASHBOARD_LIB_DIR/panel -operator-listen 127.0.0.1:$operator_port' >/tmp/operator.log 2>&1 &
	su -s /bin/sh $wizard_user -c \"CREDENTIALS_DIRECTORY=\$d $DASHBOARD_LIB_DIR/panel -admin-listen 127.0.0.1:$wizard_port -tls-cert $WIZARD_CONFIG_DIR/tls-cert.pem -tls-key \$d/tls-key\" >/tmp/wizard.log 2>&1 &
	sleep 30" || true

code() { inside "curl -sk -o /dev/null -w '%{http_code}' $1"; }
# The certificate names the board, not 127.0.0.1, so the probe does not verify
# the name; verify-artifact.sh checks the certificate itself.
auth="-u $web_user:\$(cat $WIZARD_CONFIG_DIR/admin-password)"
check "status API answers" test "$(code "http://127.0.0.1:$panel_port/api/dashboard")" = 200
check "operator UI answers" test "$(code "http://127.0.0.1:$operator_port/")" = 200
check "kiosk answers" test "$(code "http://127.0.0.1:$operator_port/kiosk")" = 200
check "the operator page is the dashboard" quiet inside \
	"curl -s http://127.0.0.1:$operator_port/ | grep -q GoSpot"
check "management without credentials is refused" test "$(code "https://127.0.0.1:$wizard_port/manage/")" = 401
check "management with the wrong password is refused" test "$(code "-u $web_user:wrong https://127.0.0.1:$wizard_port/manage/")" = 401
check "management with the first-boot password works" test "$(code "$auth https://127.0.0.1:$wizard_port/manage/")" = 200
check "the management API answers" test "$(code "$auth https://127.0.0.1:$wizard_port/manage/api/system")" = 200

echo "$((checks - failures))/$checks checks passed"
(( failures == 0 ))
