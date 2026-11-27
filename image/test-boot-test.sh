#!/usr/bin/env bash
# Tests the part of boot-test.sh that once destroyed a running system: its
# clean-up must never delete through a mount point. A sacrificial tmpfs stands
# in for the host's /dev, /run or /proc.
#
# Needs sudo for mount/umount of a tmpfs in a temporary directory.
set -euo pipefail
here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
script=$here/boot-test.sh
checks=0 failures=0
check() {
	local what=$1; shift
	checks=$((checks + 1))
	if "$@"; then echo "PASS $what"; else echo "FAIL $what"; failures=$((failures + 1)); fi
}

check "the script never deletes a tree recursively" test -z "$(grep -nE 'rm -rf|rm +-[a-z]*r' "$script")"
check "the script mounts no host directory into the image" test -z "$(grep -nE '\-\-r?bind' "$script")"
check "the probe ports come from the settings file" test -z "$(grep -nE '\b[1-9][0-9]{3,4}\b' "$script")"
check "the clean-up checks for leftover mounts" grep -q 'findmnt -rn -o TARGET | grep -q' "$script"

# The clean-up, with a mount it failed to remove: nothing inside may be lost.
work=$(mktemp -d "${TMPDIR:-/tmp}/boot-test-selftest.XXXXXXXX")
root=$work/root
# Remove the sandbox only once nothing is mounted in it (the rule under test).
trap 'set +e; mountpoint -q "$root/dev" && sudo umount "$root/dev"
	findmnt -rn -o TARGET | grep -q "^$work" || sudo rm -rf -- "$work"' EXIT
mkdir -p "$root/dev"
sudo mount -t tmpfs tmpfs "$root/dev"
sudo touch "$root/dev/precious-node"
touch "$work/disk.img" "$work/run.log"

# Exactly the clean-up of boot-test.sh, with the unmount deliberately skipped.
(
	set +e
	if findmnt -rn -o TARGET | grep -q "^$work"; then
		echo "still mounted under $work; left in place on purpose:" >&2
		findmnt -rn -o TARGET | grep "^$work" >&2
		exit 0
	fi
	sudo rm -f "$work/disk.img" "$work"/*.log
	sudo find "$work" -depth -type d -exec rmdir {} + 2>/dev/null
) >/dev/null 2>&1

check "a file behind a leftover mount survives" sudo test -e "$root/dev/precious-node"
check "the mount is still there" mountpoint -q "$root/dev"
check "the clean-up stopped before deleting the copy" test -e "$work/disk.img"

# And with everything unmounted it does clean up.
sudo umount "$root/dev"
(
	set +e
	findmnt -rn -o TARGET | grep -q "^$work" && exit 1
	sudo rm -f "$work/disk.img" "$work"/*.log
	sudo find "$work" -depth -type d -exec rmdir {} + 2>/dev/null
) >/dev/null 2>&1
check "with nothing mounted the copy is removed" test ! -e "$work/disk.img"
check "with nothing mounted the directory is gone" test ! -d "$work"

echo "$((checks - failures))/$checks checks passed"
(( failures == 0 ))
