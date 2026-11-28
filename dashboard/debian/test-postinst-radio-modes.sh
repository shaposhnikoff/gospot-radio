set -euo pipefail
# The gospot postinst's one-time radio configuration mode migration (SEC-01),
# run from the unpacked package against scratch configurations, and the units'
# group. Unprivileged: the files keep the running user's group.
d=${1:?unpacked package directory}
here=$(cd "$(dirname "$0")" && pwd)
. "$here/../gospot.conf"
fail() { echo "FAIL postinst radio modes: $*" >&2; exit 1; }
post=$d/DEBIAN/postinst
grep -qF "groupadd --system $RADIO_CONFIG_GROUP" "$post" || fail "postinst does not create the group $RADIO_CONFIG_GROUP"
# The group exists before the radio-modes block and the service restarts.
[[ $(grep -n "groupadd --system" "$post" | cut -d: -f1) -lt $(grep -n '^# radio-modes:' "$post" | cut -d: -f1) ]] ||
  fail "the group is created after the migration"
for unit in gospot-panel gospot-wizard gospot-stage; do
  grep -qx "SupplementaryGroups=$RADIO_CONFIG_GROUP" "$d/lib/systemd/system/$unit.service.d/50-gospot.conf" ||
    fail "$unit does not read the radio configurations through $RADIO_CONFIG_GROUP"
done
block=$(sed -n '/^# radio-modes:/,/^# radio-modes end$/p' "$post")
[[ -n $block ]] || fail "no radio-modes block in postinst"
grep -qF "$DASHBOARD_LIB_DIR/gospot-configure radio-modes" <<<"$block" || fail "postinst does not run gospot-configure radio-modes"
helper=$d$DASHBOARD_LIB_DIR/gospot-configure
[[ -x $helper ]] || fail "no $helper"
t=$(mktemp -d); trap 'rm -rf "${t:?}"' EXIT
mkdir "$t/etc" "$t/state"
sed -e "s|^\(CONF_[A-Z0-9_]*\)=/etc/|\1=$t/etc/|" -e "s|^\(MARKER_[A-Z0-9_]*\)=/etc/|\1=$t/etc/|" \
    -e "s|^DASHBOARD_STATE_DIR=.*|DASHBOARD_STATE_DIR=$t/state|" "$d/etc/gospot/gospot.conf" >"$t/gospot.conf"
chmod 644 "$t/gospot.conf"
run() { GOSPOT_SETTINGS=$t/gospot.conf sh -eu -c "${block//$DASHBOARD_LIB_DIR\/gospot-configure/$helper}"; }
for f in mmdvmhost dmrgateway dstar-radio.mmdvmhost ysfgateway; do printf '[General]\nPassword=secret\n' >"$t/etc/$f"; done
chmod 644 "$t/etc/mmdvmhost" "$t/etc/dmrgateway" "$t/etc/dstar-radio.mmdvmhost"
chmod 600 "$t/etc/ysfgateway"
out=$(run)
for f in mmdvmhost dmrgateway dstar-radio.mmdvmhost; do
  [[ $(stat -c %a "$t/etc/$f") == "${RADIO_CONFIG_MODE#0}" ]] || fail "$f is $(stat -c %a "$t/etc/$f")"
  [[ $out == *"$t/etc/$f 0644 -> $RADIO_CONFIG_MODE group $RADIO_CONFIG_GROUP"* ]] || fail "notice for $f: $out"
done
[[ $(stat -c %a "$t/etc/ysfgateway") == 600 ]] || fail "ysfgateway (closed to others) changed"
[[ $out != *secret* ]] || fail "the notice shows file contents"
[[ -f $t/state/radio-modes-migrated ]] || fail "no marker"
# Once: a mode the administrator sets afterwards stays.
chmod 644 "$t/etc/mmdvmhost"
[[ -z $(run) && $(stat -c %a "$t/etc/mmdvmhost") == 644 ]] || fail "second run changed the administrator's mode"
# A failing helper does not fail the package configuration.
rm -f "$t/state/radio-modes-migrated"; chmod 666 "$t/gospot.conf"
err=$(run 2>&1 >/dev/null) || fail "a helper failure failed the postinst block"
[[ $err == *"could not check the radio configuration modes"* ]] || fail "failure notice: $err"
echo "PASS postinst radio modes: group $RADIO_CONFIG_GROUP created first and given to the three GoSpot units; once per board world-readable radio configurations and the marker become $RADIO_CONFIG_MODE (contents never shown), a closed file and a later administrator's mode stay; a helper failure is reported, not fatal"
