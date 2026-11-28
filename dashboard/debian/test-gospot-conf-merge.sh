#!/bin/bash
# Test debian/gospot-conf-merge: only missing keys are appended, edits kept, idempotent.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
t=$(mktemp -d); trap 'rm -rf "${t:?}"' EXIT
printf '# local\nPANEL_PORT=9999\nCONF_MMDVMHOST=/etc/mmdvmhost\n' >"$t/conf"
printf '# default\nPANEL_PORT=8787\nCONF_MMDVMHOST=/etc/mmdvmhost\nWIFI_BACKEND=networkmanager\n# WIFI_INTERFACE=commented\nWIFI_INTERFACE=wlan0\n' >"$t/default"
out=$("$here/gospot-conf-merge" "$t/conf" "$t/default")
[[ $out == $'gospot: added setting WIFI_BACKEND\ngospot: added setting WIFI_INTERFACE' ]]
grep -qx 'PANEL_PORT=9999' "$t/conf" && ! grep -q 'PANEL_PORT=8787' "$t/conf"
[[ $(grep -c '^WIFI_BACKEND=networkmanager$' "$t/conf") == 1 && $(grep -c '^WIFI_INTERFACE=wlan0$' "$t/conf") == 1 ]]
before=$(md5sum <"$t/conf"); [[ -z $("$here/gospot-conf-merge" "$t/conf" "$t/default") && $(md5sum <"$t/conf") == "$before" ]]
cp "$here/../gospot.conf" "$t/same"; [[ -z $("$here/gospot-conf-merge" "$t/same" "$here/../gospot.conf") ]]; cmp -s "$t/same" "$here/../gospot.conf"
# Issue #17: a board's edited conffile from before PANEL_LISTEN_ADDRESS gains
# the loopback default (its panel used to listen on every interface); a value
# the administrator set is kept.
grep -v '^PANEL_LISTEN_ADDRESS=' "$here/../gospot.conf" >"$t/old"
[[ $("$here/gospot-conf-merge" "$t/old" "$here/../gospot.conf") == 'gospot: added setting PANEL_LISTEN_ADDRESS' ]]
[[ $(grep -c '^PANEL_LISTEN_ADDRESS=' "$t/old") == 1 ]] && grep -qx 'PANEL_LISTEN_ADDRESS=127.0.0.1' "$t/old"
sed 's/^PANEL_LISTEN_ADDRESS=.*/PANEL_LISTEN_ADDRESS=0.0.0.0/' "$here/../gospot.conf" >"$t/open"
[[ -z $("$here/gospot-conf-merge" "$t/open" "$here/../gospot.conf") ]] && grep -qx 'PANEL_LISTEN_ADDRESS=0.0.0.0' "$t/open"
echo "PASS gospot-conf-merge: missing WIFI_* keys appended once, local PANEL_PORT kept, unchanged conffile untouched, idempotent;" \
  "an old conffile gains PANEL_LISTEN_ADDRESS=127.0.0.1, an administrator's 0.0.0.0 is kept"
