#!/usr/bin/env bash
# Dry run of scripts/install-release against a stub board: ssh runs the
# board script locally with sh, and sudo, apt-get, apt-cache, dpkg,
# dpkg-query, systemctl, hostname, stat, curl and cmp are stubs that log
# their calls and play the board. GitHub downloads come from fixture
# packages. Checks both modes, the suite selection of the release mode and
# that a changed radio unit, a missing source or a wrong board fail.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
t=$(mktemp -d); trap 'rm -rf "${t:?}"' EXIT
# shellcheck source=../gospot.conf
. "$here/../gospot.conf"
board=$t/board stubs=$t/stubs fixtures=$t/fixtures
mkdir -p "$t/tree/scripts" "$board" "$stubs" "$fixtures"
cp "$here/install-release" "$t/tree/scripts/"
# The settings with the board files in the stub board; CI builds both suites.
sed -e "s|^OS_RELEASE_FILE=.*|OS_RELEASE_FILE=$board/os-release|" \
  -e "s|^APT_SOURCE_FILE=.*|APT_SOURCE_FILE=$board/gospot.sources|" \
  -e "s|^CI_RADIO_SUITES=.*|CI_RADIO_SUITES=bookworm,trixie|" \
  -e "s|^DEPLOY_READY_SECONDS=.*|DEPLOY_READY_SECONDS=3|" "$here/../gospot.conf" >"$t/tree/gospot.conf"
grep -qx 'DEPLOY_READY_SECONDS=3' "$t/tree/gospot.conf"
export STUB_BOARD=$board STUB_FIXTURES=$fixtures STUB_HOST=$DEPLOY_HOST STUB_LOG=$t/log STUB_URLS=$t/urls

stub() { printf '#!/bin/bash\n%s\n' "$2" >"$stubs/$1"; chmod 755 "$stubs/$1"; }
real_sha256sum=$(command -v sha256sum) real_cmp=$(command -v cmp)
stub ssh 'echo "ssh ${*:1:6}" >>"$STUB_LOG"; host=; for a; do case $a in -*|BatchMode=*|StrictHostKeyChecking=*) ;; *) [ -z "$host" ] && host=$a ;; esac; done
[ "$host" = "$STUB_HOST" ] || { echo "ssh to $host" >&2; exit 255; }
exec sh -c "${@: -1}"'
stub sudo 'echo "sudo $*" >>"$STUB_LOG"; [ "$1" = -n ] && shift; while [[ $1 == *=* ]]; do export "$1"; shift; done; exec "$@"'
stub hostname 'cat "$STUB_BOARD/hostname"'
stub dpkg '[ "$1" = --print-architecture ] && { echo armhf; exit; }; echo "dpkg $*" >>"$STUB_LOG"'
stub dpkg-query 'if [[ $2 == -f=* ]]; then cat "$STUB_BOARD/installed-$3"; else for p in "${@:2}"; do echo "$p	$(cat "$STUB_BOARD/installed-$p")"; done; fi'
stub apt-cache 'for p in "${@:2}"; do printf "%s:\n  Installed: %s\n  Candidate: %s\n" "$p" "$(cat "$STUB_BOARD/installed-$p")" "$(cat "$STUB_BOARD/candidate-$p")"; done'
stub apt-get 'echo "apt-get $*" >>"$STUB_LOG"
[ "$1" = update ] && exit 0
[ -e "$STUB_BOARD/restart-radio" ] && echo changed >"$STUB_BOARD/invocation"
[ -e "$STUB_BOARD/perms-new" ] && mv "$STUB_BOARD/perms-new" "$STUB_BOARD/perms"
[ -e "$STUB_BOARD/no-upgrade" ] && exit 0
for a; do case $a in gospot|gospot-radio) cp "$STUB_BOARD/candidate-$a" "$STUB_BOARD/installed-$a" ;; ./*.deb) echo "$a" >>"$STUB_BOARD/installed-files" ;; esac; done'
stub systemctl 'case $1 in is-active) [ -e "$STUB_BOARD/inactive-$2" ] && { echo inactive; exit 3; }; echo active ;; show) for u in "${@:6}"; do echo "InvocationID=$(cat "$STUB_BOARD/invocation")-$u"; echo ActiveState=active; done ;; esac'
stub stat 'm=$(cat "$STUB_BOARD/perms" 2>/dev/null || echo "root:root 644"); for f in "${@:3}"; do echo "$f $m"; done'
stub sha256sum "case \$1 in -c) exec $real_sha256sum \"\$@\" ;; esac; for f; do echo \"0000  \$f\"; done"
stub journalctl 'echo "journalctl $*" >>"$STUB_LOG"; echo "Nov 28 16:35:38.392129 gospot3 systemd[1]: Starting dmrgateway.service - GoSpot dmrgateway..."'
stub cmp "if [ \"\$1\" = - ]; then exec $real_cmp - \"\$STUB_BOARD/index.html\"; fi; exec $real_cmp \"\$@\""
stub curl 'out= url= next=; for a; do
  [ -n "$next" ] && { out=$a; next=; continue; }
  case $a in -o) next=1 ;; http://*|https://*) url=$a ;; esac
done
case $url in
  https://github.com/*/releases/download/*) echo "$url" >>"$STUB_URLS"; cp "$STUB_FIXTURES/$(basename "${url//%2B/+}")" "$out" ;;
  https://*/manage/) # manage-fail: that many first probes fail as a starting listener does
    n=$(cat "$STUB_BOARD/manage-fail" 2>/dev/null || echo 0); echo probe >>"$STUB_BOARD/manage-probes"
    if [ "$n" -gt 0 ]; then echo $((n - 1)) >"$STUB_BOARD/manage-fail"; echo -n 000; echo "curl: (35) OpenSSL SSL_connect: SSL_ERROR_SYSCALL in connection to $url" >&2; exit 35; fi
    cat "$STUB_BOARD/manage-code" 2>/dev/null || echo -n 401 ;;
  http://*) cat "$STUB_BOARD/served.html" 2>/dev/null || cat "$STUB_BOARD/index.html" ;;
esac'
export PATH=$stubs:$PATH

# Fixture release: gospot, gospot-radio for bookworm (no suffix) and for trixie.
pkg() { # pkg NAME VERSION
  local p=$t/pkg-$1-$2
  mkdir -p "$p/DEBIAN"
  printf 'Package: %s\nVersion: %s\nArchitecture: armhf\nMaintainer: test <t@localhost>\nDescription: fixture\n' "$1" "$2" >"$p/DEBIAN/control"
  dpkg-deb --root-owner-group --build "$p" "$fixtures/${1}_${2}_armhf.deb" >/dev/null
}
v=0.7.0-1+ci.42
pkg gospot "$v"; pkg gospot-radio "$v"; pkg gospot-radio "$v+trixie"
(cd "$fixtures" && $real_sha256sum gospot_*.deb gospot-radio_*.deb >SHA256SUMS)
tag=deb-42-0123456789ab

reset_board() { # reset_board CODENAME
  rm -rf "$board"; mkdir -p "$board"
  echo "$DEPLOY_HOST" >"$board/hostname"
  printf 'ID=raspbian\nVERSION_CODENAME=%s\n' "$1" >"$board/os-release"
  printf 'Types: deb\nURIs: %s\nSuites: %s\n' "$APT_REPO_URL" "$1" >"$board/gospot.sources"
  echo id1 >"$board/invocation"; echo '<html>' >"$board/index.html"
  echo 0.6.0-1 >"$board/installed-gospot"; echo 0.6.0-1 >"$board/installed-gospot-radio"
  echo "$v" >"$board/candidate-gospot"; echo "$v" >"$board/candidate-gospot-radio"
  : >"$t/log"
}
run() { "$t/tree/scripts/install-release" "$@" >"$t/out" 2>&1; }
pass() { echo "PASS install-release: $*"; }
fail() { echo "FAIL install-release: $*" >&2; cat "$t/out" "$t/log" >&2; exit 1; }

for args in "" "deb-1" "deb-42-0123456789AB" "--apt extra" "--release" "v0.7" "v0.7.0-1" "0.7.0" "V0.7.0" "v0.7.0 extra" "v0.7.0-rc1"; do
  rc=0
  # shellcheck disable=SC2086
  run $args || rc=$?
  [[ $rc == 2 ]] || fail "'$args' exited $rc, expected the usage error 2"
done
[[ ! -s $t/log ]] || fail "a usage error reached the board"
[[ ! -s $t/urls ]] || fail "a usage error downloaded $(cat "$t/urls")"
pass "usage errors (no argument, bad deb- and v tags, extra arguments) stop before GitHub and the board"

reset_board bookworm
run --apt || fail "--apt on bookworm"
grep -qx 'PASS both packages installed (apt): operator bytes match; both radio INIs, ownership, modes, unit states and InvocationIDs unchanged' "$t/out" || fail "no PASS line"
update=$(grep -n '^apt-get update' "$t/log" | cut -d: -f1)
install=$(grep -n '^apt-get install -y -q -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold gospot gospot-radio$' "$t/log" | cut -d: -f1)
[[ -n $update && -n $install && $update -lt $install ]] || fail "expected apt-get update, then apt-get install gospot gospot-radio"
[[ $(cat "$board/installed-gospot") == "$v" && $(cat "$board/installed-gospot-radio") == "$v" ]] || fail "versions not updated"
pass "--apt: apt-get update, then apt-get install gospot gospot-radio keeping gospot.conf; candidates installed; radio state compared"

reset_board bookworm; touch "$board/restart-radio"
if run --apt; then fail "--apt passed although a radio unit restarted"; fi
! grep -q '^PASS' "$t/out" || fail "PASS printed after a radio restart"
grep -qx 'FAIL radio state: the radio INIs or units changed during the install (- before, + after)' "$t/out" || fail "no radio state FAIL line"
for u in "$UNIT_MMDVMHOST" "$UNIT_DMRGATEWAY"; do
  grep -qx -- "-InvocationID=id1-$u" "$t/out" && grep -qx -- "+InvocationID=changed-$u" "$t/out" || fail "no before/after diff for $u"
done
grep -q 'GoSpot dmrgateway' "$t/out" && grep -q "^journalctl .*-u $UNIT_MMDVMHOST -u $UNIT_DMRGATEWAY" "$t/log" || fail "no journal of the radio units"
pass "--apt fails when the install changes a radio unit's InvocationID, printing the before/after diff and the units' journal"

# Issue #29: the listeners restarted by the install answer late; the checks
# wait for them, and every check that fails names itself with its output.
reset_board bookworm; echo 2 >"$board/manage-fail"
run --apt || fail "--apt with a management listener that answers at the third probe"
grep -q '^PASS both packages installed (apt)' "$t/out" || fail "no PASS line after a slow management start"
grep -qx 'management listener (HTTPS 401 on '"$MANAGEMENT_PORT"'): ready at try 3' "$t/out" && [[ $(wc -l <"$board/manage-probes") == 3 ]] || fail "expected three management probes"
pass "a management listener that fails the TLS handshake twice is waited for (PASS at the third probe)"

reset_board bookworm; echo -n 502 >"$board/manage-code"
rc=0; run --apt || rc=$?
[[ $rc == 1 ]] || fail "management answering 502 exited $rc, expected 1"
grep -qx "FAIL management listener (HTTPS 401 on $MANAGEMENT_PORT), not ready after 3 tries one second apart: management" "$t/out" &&
  grep -qx "HTTP 502 from https://$DEPLOY_ADDRESS:$MANAGEMENT_PORT/manage/, expected 401" "$t/out" || fail "no named management FAIL with its output"
! grep -q '^PASS' "$t/out" && [[ $(wc -l <"$board/manage-probes") == 3 ]] || fail "expected 3 probes and no PASS"
[[ $(grep -c '^sudo -n sha256sum' "$t/log") == 1 ]] || fail "the after snapshot ran after the failed check"
pass "a management listener that never answers 401 fails as 'FAIL management listener' with the HTTP code, exit 1"

reset_board bookworm; echo '<html>other' >"$board/served.html"
rc=0; run --apt || rc=$?
[[ $rc == 1 ]] && grep -q '^FAIL operator page (bytes of index.html on '"$OPERATOR_PORT"'), not ready after 3 tries' "$t/out" &&
  grep -q 'differ' "$t/out" && ! grep -q '^PASS' "$t/out" || fail "no named operator page FAIL"
pass "an operator page that differs from index.html fails as 'FAIL operator page' with the cmp output, exit 1"

reset_board bookworm; touch "$board/inactive-gospot-wizard"
rc=0; run --apt || rc=$?
[[ $rc == 1 ]] && grep -qx 'FAIL unit gospot-wizard: systemctl is-active gospot-wizard' "$t/out" && grep -qx inactive "$t/out" &&
  [[ ! -e $board/manage-probes ]] || fail "no named unit FAIL"
pass "an inactive GoSpot unit fails as 'FAIL unit gospot-wizard' with its state, before the probes"

reset_board bookworm; touch "$board/no-upgrade"
if run --apt; then fail "--apt passed without the candidate installed"; fi
grep -q 'the repository candidate was' "$t/out" || fail "no candidate message"
pass "--apt fails when the board does not end on the repository candidate"

reset_board bookworm; rm "$board/gospot.sources"
if run --apt; then fail "--apt passed without a source"; fi
! grep -q '^apt-get' "$t/log" || fail "apt-get ran without a source"
pass "--apt refuses a board without $APT_SOURCE_FILE before running apt"

reset_board bookworm; echo pistar1 >"$board/hostname"
if run --apt; then fail "--apt ran on another board"; fi
! grep -q '^apt-get\|^sudo' "$t/log" || fail "commands ran on another board"
pass "--apt refuses a board whose host name is not $DEPLOY_HOST"

reset_board bookworm; : >"$t/urls"
run "$tag" || fail "release on bookworm"
grep -qx "https://github.com/$RELEASE_GITHUB/releases/download/$tag/SHA256SUMS" "$t/urls" || fail "downloaded $(cat "$t/urls")"
[[ $(cat "$board/installed-files") == $'./gospot_'"$v"$'_armhf.deb\n./gospot-radio_'"$v"'_armhf.deb' ]] || fail "bookworm got $(cat "$board/installed-files")"
grep -q '^PASS both packages installed (release)' "$t/out" || fail "no PASS line"
pass "release: a bookworm board gets gospot and the gospot-radio build without a suite suffix"

reset_board trixie
run "$tag" || fail "release on trixie"
[[ $(cat "$board/installed-files") == $'./gospot_'"$v"$'_armhf.deb\n./gospot-radio_'"$v"'+trixie_armhf.deb' ]] || fail "trixie got $(cat "$board/installed-files")"
pass "release: a trixie board gets the gospot-radio build $v+trixie"

# A version release carries the same files under the tag v<major>.<minor>.<patch>.
reset_board bookworm; : >"$t/urls"
run v0.7.0 || fail "release v0.7.0 on bookworm"
grep -q '^GitHub Release v0.7.0:' "$t/out" || fail "tag not printed"
[[ $(cat "$t/urls") == "https://github.com/$RELEASE_GITHUB/releases/download/v0.7.0/SHA256SUMS"$'\n'* ]] || fail "downloaded $(cat "$t/urls")"
! grep -v "/releases/download/v0.7.0/" "$t/urls" || fail "a file came from another release"
grep -qx "https://github.com/$RELEASE_GITHUB/releases/download/v0.7.0/gospot-radio_0.7.0-1%2Bci.42_armhf.deb" "$t/urls" || fail "no encoded gospot-radio URL"
[[ $(cat "$board/installed-files") == $'./gospot_'"$v"$'_armhf.deb\n./gospot-radio_'"$v"'_armhf.deb' ]] || fail "bookworm got $(cat "$board/installed-files")"
grep -q '^PASS both packages installed (release)' "$t/out" || fail "no PASS line"
reset_board trixie
run v0.7.0 || fail "release v0.7.0 on trixie"
[[ $(cat "$board/installed-files") == $'./gospot_'"$v"$'_armhf.deb\n./gospot-radio_'"$v"'+trixie_armhf.deb' ]] || fail "trixie got $(cat "$board/installed-files")"
pass "release v0.7.0: every file from that tag; bookworm and trixie boards get their gospot-radio build"

grep -v '+trixie' "$fixtures/SHA256SUMS" >"$t/sums" && mv "$t/sums" "$fixtures/SHA256SUMS"
reset_board trixie
if run "$tag"; then fail "a bookworm-only release installed on trixie"; fi
grep -q "has no gospot-radio for trixie" "$t/out" && [[ ! -e $board/installed-files ]] || fail "expected a refusal"
pass "release: a trixie board refuses a release without a trixie gospot-radio"

# SEC-01: the gospot postinst moves world-readable radio INIs to the radio
# group once; any other owner or mode change still fails.
reset_board bookworm; echo "root:$RADIO_CONFIG_GROUP ${RADIO_CONFIG_MODE#0}" >"$board/perms-new"
run --apt || fail "--apt failed on the SEC-01 move of the radio INIs"
grep -qx "PASS both packages installed (apt): operator bytes match; both radio INIs, ownership, modes (moved to root:$RADIO_CONFIG_GROUP ${RADIO_CONFIG_MODE#0} once, SEC-01), unit states and InvocationIDs unchanged" "$t/out" || fail "no SEC-01 PASS line"
reset_board bookworm; echo "root:root 600" >"$board/perms-new"
if run --apt; then fail "--apt passed although the radio INI modes changed"; fi
grep -qx -- "+$CONF_MMDVMHOST root:root 600" "$t/out" || fail "no before/after diff of the modes"
pass "--apt accepts only the one-time SEC-01 move of the radio INIs to root:$RADIO_CONFIG_GROUP ${RADIO_CONFIG_MODE#0}; another mode change fails with its diff"
