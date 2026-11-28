#!/usr/bin/env bash
# Unprivileged test of the apt source handling of the image build in a fake
# root filesystem: 00-run.sh parks the source the gospot postinst wrote
# (APT_SOURCE_FILE -> IMAGE_APT_SOURCE_PARKED) so pi-gen's final
# dist-upgrade cannot replace the local packages, and the
# export-image/02-set-sources/03-run.sh that image/build.sh generates puts
# it back byte for byte. A missing or wrong-suite source stops the stage.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
image=$(cd "$here/../../.." && pwd)
settings=$(realpath -e "$image/$(cat "$image/settings.path")")
dash=$(dirname "$settings")
# shellcheck source=/dev/null
. "$settings"
t=$(mktemp -d); trap 'rm -rf "${t:?}"' EXIT
fail() { echo "FAIL image apt source: $*" >&2; exit 1; }

# The export script as image/build.sh writes it, expanded with the settings.
body=$(sed -n '/^cat >"\$sets\/03-run.sh" <<EOF$/,/^EOF$/p' "$image/build.sh" | sed '1d;$d')
[[ -n $body ]] || fail "image/build.sh no longer writes export-image/02-set-sources/03-run.sh"
eval "cat <<EOF
$body
EOF" >"$t/03-run.sh"
chmod 755 "$t/03-run.sh"

prepare() { # prepare SUITE: a stage copy and a root filesystem after the package installation
  rm -rf "$t/stage" "$t/rootfs"
  mkdir -p "$t/stage/00-packages/files" "$t/rootfs$(dirname "$SETTINGS_FILE_INSTALLED")"
  cp "$here/../00-run.sh" "$t/stage/00-packages/"
  touch "$t/stage/00-packages/files/a.deb" "$t/stage/00-packages/files/b.deb"
  printf 'SETTINGS_FILE=%s\n' "$SETTINGS_FILE_INSTALLED" >"$t/stage/image.env"
  cp "$settings" "$t/stage/settings.conf"
  cp "$settings" "$t/rootfs$SETTINGS_FILE_INSTALLED"
  # What the gospot postinst leaves in the image: its helper, run on the rootfs.
  printf 'VERSION_CODENAME=%s\n' "$1" >"$t/os-release"
  sed -e "s|^APT_SOURCE_FILE=.*|APT_SOURCE_FILE=$t/rootfs$APT_SOURCE_FILE|" \
    -e "s|^APT_SOURCE_STATE=.*|APT_SOURCE_STATE=$t/rootfs$APT_SOURCE_STATE|" \
    -e "s|^OS_RELEASE_FILE=.*|OS_RELEASE_FILE=$t/os-release|" "$settings" >"$t/helper.conf"
  GOSPOT_SETTINGS=$t/helper.conf "$dash/debian/gospot-apt-source" install >/dev/null
}
stage() { # run 00-run.sh as pi-gen does, with on_chroot doing nothing
  (cd "$t/stage/00-packages" && ROOTFS_DIR=$t/rootfs bash -c 'on_chroot() { cat >/dev/null; }; set -e; . ./00-run.sh') >"$t/stage.log" 2>&1
}
SETTINGS_FILE_INSTALLED=/etc/gospot/$(basename "$settings")

prepare "$IMAGE_SUITE"
cp "$t/rootfs$APT_SOURCE_FILE" "$t/written"
stage || { cat "$t/stage.log"; fail "stage-local failed"; }
[[ ! -e $t/rootfs$APT_SOURCE_FILE ]] || fail "the source is still active during the build"
cmp -s "$t/rootfs$IMAGE_APT_SOURCE_PARKED" "$t/written" || fail "the parked source differs"
echo "PASS image apt source: stage-local parks $APT_SOURCE_FILE at $IMAGE_APT_SOURCE_PARKED before pi-gen's dist-upgrade"
ROOTFS_DIR=$t/rootfs "$t/03-run.sh" || fail "the export step failed"
cmp -s "$t/rootfs$APT_SOURCE_FILE" "$t/written" && [[ ! -e $t/rootfs$IMAGE_APT_SOURCE_PARKED ]] || fail "not restored"
grep -qx "Suites: $IMAGE_SUITE" "$t/rootfs$APT_SOURCE_FILE" || fail "wrong suite"
echo "PASS image apt source: export-image/02-set-sources/03-run.sh restores it unchanged (suite $IMAGE_SUITE, still the package's copy)"

prepare "$IMAGE_SUITE"
rm "$t/rootfs$APT_SOURCE_FILE"
if stage; then fail "stage-local accepted an image without the source"; fi
grep -q "did not add $APT_SOURCE_FILE" "$t/stage.log" || fail "unexpected message: $(cat "$t/stage.log")"
other=bookworm; [[ $IMAGE_SUITE != bookworm ]] || other=trixie
prepare "$other"
if stage; then fail "stage-local accepted a source for $other"; fi
grep -q "is not for $IMAGE_SUITE" "$t/stage.log" || fail "unexpected message: $(cat "$t/stage.log")"
echo "PASS image apt source: a missing source, or one for $other, stops the stage"
