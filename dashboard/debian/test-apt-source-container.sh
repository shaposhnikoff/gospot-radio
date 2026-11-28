#!/bin/bash
# test-apt-source-container.sh DEB [SUITE...]: install the gospot package in
# a clean armv7 Debian container of each SUITE (default: every suite of
# APT_REPO_SUITES) and check the apt source end to end, against the live
# repository APT_REPO_URL:
#   - postinst adds APT_SOURCE_FILE for the container's suite, Signed-By the
#     shipped key; apt-get update verifies the live repository with it, and
#     apt-cache policy offers gospot from it;
#   - a deleted source is not added back by a reinstall (postinst configure
#     of an installed version); an edited one is kept;
#   - remove drops the package's own source, purge drops the kept copy, a
#     new install adds the source again.
# Needs Docker with armv7 emulation (binfmt_misc + qemu-user-static) and
# network access to Debian and to APT_REPO_URL. Not part of CI.
set -euo pipefail
deb=$(realpath -e "${1:?usage: $0 DEB [SUITE...]}")
shift
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=../gospot.conf
. "$here/../gospot.conf"
suites=("$@")
[[ ${#suites[@]} -gt 0 ]] || IFS=, read -ra suites <<<"$APT_REPO_SUITES"
for suite in "${suites[@]}"; do
  echo "== debian:$suite (linux/arm/v7)"
  docker run --rm --platform linux/arm/v7 -v "$deb:/tmp/gospot.deb:ro" \
    -e SUITE="$suite" -e SRC="$APT_SOURCE_FILE" -e STATE="$APT_SOURCE_STATE" -e URL="$APT_REPO_URL" \
    -e KEYRING="$APT_REPO_KEYRING" "debian:$suite" bash -euo pipefail -c '
    export DEBIAN_FRONTEND=noninteractive
    check() { echo "PASS $SUITE: $*"; }
    apt-get update -qq
    # The local file, as boards install a release; its dependencies come from Debian.
    cp /tmp/gospot.deb /root/gospot.deb
    apt-get install -y -qq /root/gospot.deb >/root/install.log 2>&1 || { cat /root/install.log; exit 1; }
    grep "gospot: added the apt source" /root/install.log
    grep -qx "Suites: $SUITE" "$SRC" && grep -qx "URIs: $URL" "$SRC" && grep -qx "Signed-By: $KEYRING" "$SRC"
    cmp -s "$SRC" "$STATE"
    check "postinst added $SRC for $SUITE, Signed-By $KEYRING"
    apt-get update 2>&1 | tee /root/update.log | grep -F "$URL" | sed "s/^/  /"
    ! grep -E "^(W|E): " /root/update.log
    apt-cache policy gospot | tee /root/policy.log | sed "s/^/  /"
    grep -qF "$URL $SUITE/main armhf Packages" /root/policy.log
    check "apt-get update verified the live repository with the shipped key; apt-cache policy offers gospot from it"
    sed -i "s|^Suites: .*|Suites: $SUITE/snapshots/edited|" "$SRC"
    cp "$SRC" /root/edited
    apt-get install -y -qq --reinstall /root/gospot.deb >/root/reinstall.log 2>&1 || { cat /root/reinstall.log; exit 1; }
    cmp -s "$SRC" /root/edited
    check "a reinstall keeps an edited source"
    rm "$SRC"
    apt-get install -y -qq --reinstall /root/gospot.deb >/root/reinstall.log 2>&1 || { cat /root/reinstall.log; exit 1; }
    grep "was deleted; not adding it again" /root/reinstall.log
    test ! -e "$SRC"
    check "a reinstall does not add back a deleted source"
    apt-get purge -y -qq gospot >/dev/null
    test ! -e "$SRC" && test ! -e "$STATE"
    apt-get install -y -qq /root/gospot.deb >/root/install.log 2>&1 || { cat /root/install.log; exit 1; }
    cmp -s "$SRC" "$STATE"
    check "after purge, a new install adds the source again"
    apt-get remove -y -qq gospot >/dev/null
    test ! -e "$SRC" && test ! -e "$STATE"
    test ! -e "$KEYRING"
    check "remove drops the package source together with its key"
    apt-get update -qq
    check "apt-get update still works after remove"
  '
done
