#!/bin/bash
# Test the apt repository pieces of the gospot package without root: the
# shipped signing key (debian/gospot-archive-keyring.gpg) has the pinned
# fingerprint, and debian/gospot-apt-source writes, keeps, rewrites and
# removes the deb822 source as postinst/prerm call it, in a fake root.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
conf=$here/../gospot.conf
# shellcheck source=../gospot.conf
. "$conf"
t=$(mktemp -d); trap 'rm -rf "${t:?}"' EXIT
pass() { echo "PASS gospot-apt-source: $*"; }
fail() { echo "FAIL gospot-apt-source: $*" >&2; exit 1; }

# --- the signing key ---
# The fingerprint of the published gospot-repo key (README of gospot-repo).
[[ $APT_REPO_KEY_FINGERPRINT == BAE2BDB85D5AA85ACC6C174F94D8D3BA03C70201 ]] || fail "APT_REPO_KEY_FINGERPRINT changed"
"$here/check-apt-keyring" "$here/gospot-archive-keyring.gpg" "$APT_REPO_KEY_FINGERPRINT"
if "$here/check-apt-keyring" "$here/gospot-archive-keyring.gpg" 0000000000000000000000000000000000000000 2>/dev/null; then
  fail "a wrong fingerprint was accepted"
fi
GNUPGHOME=$t/gnupg; export GNUPGHOME; mkdir -m700 "$GNUPGHOME"
gpg --batch --quiet --import "$here/gospot-archive-keyring.gpg" 2>/dev/null
gpg --batch --armor --export >"$t/armored.asc"
unset GNUPGHOME
if "$here/check-apt-keyring" "$t/armored.asc" "$APT_REPO_KEY_FINGERPRINT" 2>/dev/null; then fail "an armored keyring was accepted"; fi
pass "keyring holds one key with fingerprint $APT_REPO_KEY_FINGERPRINT; wrong fingerprint and armored file refused"

# --- the source helper in a fake root ---
root=$t/root
src=$root$APT_SOURCE_FILE state=$root$APT_SOURCE_STATE osr=$root/etc/os-release
mkdir -p "$root/etc"
settings() { # settings [KEY=value...]: a copy of gospot.conf pointing into the fake root
  sed -e "s|^APT_SOURCE_FILE=.*|APT_SOURCE_FILE=$src|" -e "s|^APT_SOURCE_STATE=.*|APT_SOURCE_STATE=$state|" \
    -e "s|^OS_RELEASE_FILE=.*|OS_RELEASE_FILE=$osr|" "$conf" >"$t/gospot.conf"
  local kv
  for kv; do sed -i "s|^${kv%%=*}=.*|$kv|" "$t/gospot.conf"; done
}
helper() { GOSPOT_SETTINGS=$t/gospot.conf "$here/gospot-apt-source" "$@"; }
os() { printf 'PRETTY_NAME="Raspbian GNU/Linux"\nID=raspbian\nVERSION_CODENAME=%s\n' "$1" >"$osr"; }
expect_source() { # expect_source SUITE: the file the helper writes, and its kept copy
  grep -qx 'Types: deb' "$src" && grep -qx "URIs: $APT_REPO_URL" "$src" && grep -qx "Suites: $1" "$src" &&
    grep -qx 'Components: main' "$src" && grep -qx "Signed-By: $APT_REPO_KEYRING" "$src" &&
    [[ $(grep -c '^[A-Z]' "$src") == 5 ]] && cmp -s "$src" "$state" && [[ $(stat -c %a "$src") == 644 ]] ||
    fail "unexpected source for $1: $(cat "$src" 2>&1)"
}
settings

os bookworm
out=$(helper install)
[[ $out == "gospot: added the apt source $src (suite bookworm)" ]] || fail "first install said: $out"
expect_source bookworm
before=$(md5sum <"$src")
[[ -z $(helper install) && $(md5sum <"$src") == "$before" ]] || fail "a second install changed something"
pass "first install adds the source for bookworm (deb822, Signed-By $APT_REPO_KEYRING); a second install is a no-op"

os '"trixie"'
[[ $(helper install) == "gospot: updated the apt source $src (suite trixie)" ]] || fail "unmodified source not updated"
expect_source trixie
pass "an unmodified source follows a release upgrade to trixie (quoted VERSION_CODENAME)"

settings APT_REPO_URL=https://example.invalid/repo
helper install >/dev/null
grep -qx 'URIs: https://example.invalid/repo' "$src" && cmp -s "$src" "$state" || fail "new APT_REPO_URL not applied"
settings
helper install >/dev/null
expect_source trixie
pass "an unmodified source follows a changed APT_REPO_URL"

sed -i 's|^Suites: .*|Suites: trixie/snapshots/deb-9-d0ca29ae593b|' "$src"
edited=$(md5sum <"$src")
[[ $(helper install) == "gospot: the apt source $src was edited; keeping it" && $(md5sum <"$src") == "$edited" ]] ||
  fail "an edited source was not kept"
[[ -z $(helper remove) && -e $src && -e $state ]] || fail "remove deleted an edited source"
pass "an edited source (snapshot suite) is kept by install and by remove"

rm "$src"
[[ $(helper install) == "gospot: the apt source $src was deleted; not adding it again" && ! -e $src ]] ||
  fail "a deleted source came back"
os bookworm
helper install >/dev/null
[[ ! -e $src ]] || fail "a deleted source came back after a release change"
pass "a source the administrator deleted is not added again by later upgrades"

rm -f "$state"
printf 'Types: deb\nURIs: %s\nSuites: bookworm\nComponents: main\nSigned-By: %s\n' "$APT_REPO_URL" "$APT_REPO_KEYRING" >"$src"
manual=$(md5sum <"$src")
[[ $(helper install) == "gospot: kept the existing apt source $src" && $(md5sum <"$src") == "$manual" && -s $state ]] ||
  fail "a source added by hand was not kept"
os trixie
helper install >/dev/null
[[ $(md5sum <"$src") == "$manual" ]] || fail "a source added by hand was rewritten"
helper remove >/dev/null
[[ $(md5sum <"$src") == "$manual" ]] || fail "remove deleted a source added by hand"
pass "a source added by hand before the package (gospot-repo README) is never rewritten or removed"

rm -f "$src" "$state"
helper install >/dev/null && expect_source trixie
[[ $(helper remove) == "gospot: removed the apt source $src" && ! -e $src && ! -e $state ]] || fail "remove kept the package's source"
helper install >/dev/null && expect_source trixie
pass "remove deletes the package's own source and its copy; a reinstall adds it again"

rm -f "$src" "$state"
for codename in bullseye forky ''; do
  os "$codename"
  out=$(helper install)
  [[ $out == *"has no suite for '${codename:-unknown}'"* && ! -e $src && ! -e $state ]] || fail "suite '$codename': $out"
done
rm "$osr"
[[ $(helper install) == *"no suite for 'unknown'"* && ! -e $src ]] || fail "missing os-release"
os bookworm
settings APT_REPO_URL=
[[ $(helper install) == *"APT_REPO_URL is empty"* && ! -e $src && ! -e $state ]] || fail "empty APT_REPO_URL"
settings
pass "no source on bullseye, forky, an unknown release, without os-release or with APT_REPO_URL empty"

mv "$root/etc/apt/sources.list.d" "$t/real-dir"
ln -s "$t/real-dir" "$root/etc/apt/sources.list.d"
if helper install >/dev/null 2>&1; then fail "wrote through a symlinked directory"; fi
pass "refuses to write through a symlinked directory"

if helper bogus 2>/dev/null; then fail "unknown action accepted"; fi
pass "unknown action refused"
