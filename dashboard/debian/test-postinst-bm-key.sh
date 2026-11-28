#!/bin/bash
# test-postinst-bm-key.sh DIR: run the old BrandMeister key clean-up of an
# unpacked gospot package's postinst (dpkg-deb -R) against a scratch copy of
# DASHBOARD_BM_STATE_DIR (issue #19): only the regular file api-key goes, a
# link, a directory or a key that gospot.conf still names as BM_API_KEY_FILE
# stays, a second run does nothing, and the key is never printed.
set -euo pipefail
d=${1:?unpacked package directory}
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=../gospot.conf
. "$here/../gospot.conf"
fail() { echo "FAIL postinst old BrandMeister key: $*" >&2; exit 1; }
old=$DASHBOARD_BM_STATE_DIR/api-key
block=$(sed -n '/^# old-bm-key:/,/^# old-bm-key end$/p' "$d/DEBIAN/postinst")
[[ -n $block ]] || fail "no old-bm-key block in postinst"
grep -qxF "old_bm_key=$old" <<<"$block" || fail "postinst does not name $old"
[[ $(grep -c "^old_bm_key=" "$d/DEBIAN/postinst") == 1 ]] || fail "old_bm_key set more than once"
t=$(mktemp -d); trap 'rm -rf "${t:?}"' EXIT
secret=bm-key-canary-$RANDOM$RANDOM
run() { # run the block with the scratch state directory and settings file
  sed -e "s|^old_bm_key=.*|old_bm_key=$t/state/api-key|" -e "s|/etc/gospot/gospot.conf|$t/gospot.conf|g" <<<"$block" >"$t/block.sh"
  sh -eu "$t/block.sh"
}
reset() { rm -rf "${t:?}/state" "$t/target"; mkdir "$t/state"; cp "$here/../gospot.conf" "$t/gospot.conf"; }
# A regular file is removed once, with a notice that does not show the key.
reset; printf '%s\n' "$secret" >"$t/state/api-key"; echo keep >"$t/state/other"
out=$(run)
[[ ! -e $t/state/api-key && -f $t/state/other ]] || fail "regular api-key not removed, or a neighbour removed"
[[ $out == *"removed the old BrandMeister key file"* && $out != *"$secret"* ]] || fail "notice: $out"
[[ -z $(run) ]] || fail "second run not silent"
# A link is not followed or removed; its target keeps the content.
reset; printf '%s\n' "$secret" >"$t/target"; ln -s "$t/target" "$t/state/api-key"
[[ -z $(run) && -L $t/state/api-key && $(cat "$t/target") == "$secret" ]] || fail "link handled"
# A directory of that name stays.
reset; mkdir "$t/state/api-key"; [[ -z $(run) && -d $t/state/api-key ]] || fail "directory handled"
# A key the board's settings still use is kept.
reset; printf '%s\n' "$secret" >"$t/state/api-key"
sed -i "s|^BM_API_KEY_FILE=.*|BM_API_KEY_FILE=$t/state/api-key|" "$t/gospot.conf"
[[ -z $(run) && -f $t/state/api-key ]] || fail "BM_API_KEY_FILE removed"
# Nothing there: no output.
reset; [[ -z $(run) ]] || fail "absent file not silent"
echo "PASS postinst old BrandMeister key: $old removed once as a regular file (not printed); a link, a directory and a key still named by BM_API_KEY_FILE kept"
