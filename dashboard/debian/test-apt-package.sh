#!/bin/bash
# test-apt-package.sh DIR: check the apt repository pieces of an unpacked
# gospot package (dpkg-deb -R): the signing key at APT_REPO_KEYRING with the
# pinned fingerprint, the source helper, and the maintainer scripts calling
# it. The source itself is not a package file: postinst creates it.
set -euo pipefail
d=${1:?unpacked package directory}
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=../gospot.conf
. "$here/../gospot.conf"
fail() { echo "FAIL apt package: $*" >&2; exit 1; }
lib=$DASHBOARD_LIB_DIR
cmp -s "$d$APT_REPO_KEYRING" "$here/gospot-archive-keyring.gpg" || fail "$APT_REPO_KEYRING is not debian/gospot-archive-keyring.gpg"
[[ $(stat -c %a "$d$APT_REPO_KEYRING") == 644 ]] || fail "$APT_REPO_KEYRING is not mode 0644"
"$here/check-apt-keyring" "$d$APT_REPO_KEYRING" "$APT_REPO_KEY_FINGERPRINT" >/dev/null
grep -q " ${APT_REPO_KEYRING#/}\$" "$d/DEBIAN/md5sums" || fail "$APT_REPO_KEYRING missing from md5sums"
cmp -s "$d$lib/gospot-apt-source" "$here/gospot-apt-source" && [[ -x $d$lib/gospot-apt-source ]] || fail "$lib/gospot-apt-source"
[[ ! -e $d$APT_SOURCE_FILE && ! -e $d$APT_SOURCE_STATE ]] || fail "the source must be created by postinst, not shipped"
! grep -qx "$APT_SOURCE_FILE" "$d/DEBIAN/conffiles" || fail "the source must not be a conffile"
# postinst: merge new settings first (APT_* keys on an edited conffile), then the source.
merge=$(grep -n "^$lib/gospot-conf-merge " "$d/DEBIAN/postinst" | cut -d: -f1)
source_line=$(grep -nx "$lib/gospot-apt-source install" "$d/DEBIAN/postinst" | cut -d: -f1)
[[ -n $merge && -n $source_line && $merge -lt $source_line ]] || fail "postinst must run gospot-conf-merge, then gospot-apt-source install"
grep -qx "if \[ \"\$1\" = remove \]; then $lib/gospot-apt-source remove || true; fi" "$d/DEBIAN/prerm" || fail "prerm remove"
grep -qx "    rm -f $APT_SOURCE_FILE $APT_SOURCE_STATE" "$d/DEBIAN/postrm" || fail "postrm purge"
for s in postinst prerm postrm; do
  ! grep -q @ "$d/DEBIAN/$s" || fail "placeholder left in $s"
  sh -n "$d/DEBIAN/$s" || fail "$s does not parse"
done
echo "PASS apt package: $APT_REPO_KEYRING ($APT_REPO_KEY_FINGERPRINT) and $lib/gospot-apt-source shipped; postinst adds $APT_SOURCE_FILE after the settings merge, prerm and postrm purge remove it"
