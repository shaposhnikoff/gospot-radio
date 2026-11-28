set -euo pipefail
# The gospot postinst's one-time radio log level migration (issue #26), run
# from the unpacked package against scratch configurations.
d=${1:?unpacked package directory}
here=$(cd "$(dirname "$0")" && pwd)
. "$here/../gospot.conf"
fail() { echo "FAIL postinst log levels: $*" >&2; exit 1; }
block=$(sed -n '/^# log-levels:/,/^# log-levels end$/p' "$d/DEBIAN/postinst")
[[ -n $block ]] || fail "no log-levels block in postinst"
grep -qF "$DASHBOARD_LIB_DIR/gospot-configure log-levels" <<<"$block" || fail "postinst does not run $DASHBOARD_LIB_DIR/gospot-configure log-levels"
helper=$d$DASHBOARD_LIB_DIR/gospot-configure
[[ -x $helper ]] || fail "no $helper"
t=$(mktemp -d); trap 'rm -rf "${t:?}"' EXIT
mkdir "$t/etc" "$t/log" "$t/state"
# The package's settings with every radio configuration, the log and the
# state directory in the scratch tree (unprivileged runs may name the file).
sed -e "s|^\(CONF_[A-Z0-9_]*\)=/etc/|\1=$t/etc/|" -e "s|^GOSPOT_LOG_DIR=.*|GOSPOT_LOG_DIR=$t/log|" \
    -e "s|^DASHBOARD_STATE_DIR=.*|DASHBOARD_STATE_DIR=$t/state|" "$d/etc/gospot/gospot.conf" >"$t/gospot.conf"
chmod 644 "$t/gospot.conf"
run() { GOSPOT_SETTINGS=$t/gospot.conf sh -eu -c "${block//$DASHBOARD_LIB_DIR\/gospot-configure/$helper}"; }
printf '[General]\nCallsign=M0ABC\n\n[Log]\nDisplayLevel=0\nFileLevel=0\nFilePath=%s\nFileRoot=YSFGateway\n' "$t/log" >"$t/etc/ysfgateway"
chmod 640 "$t/etc/ysfgateway"
printf '[Log]\nFilePath=%s\nFileRoot=P25Gateway\n\n[Network]\nStatic=10200\n' "$t/log" >"$t/etc/p25gateway"
printf '[Log]\nDisplayLevel=0\nFileLevel=1\nFilePath=%s\nFileRoot=MMDVM\n' "$t/log" >"$t/etc/mmdvmhost"
cp "$t/etc/mmdvmhost" "$t/mmdvmhost.before"
out=$(run)
grep -qx 'FileLevel=1' "$t/etc/ysfgateway" && ! grep -q 'FileLevel=0' "$t/etc/ysfgateway" || fail "ysfgateway: $(cat "$t/etc/ysfgateway")"
[[ $(stat -c %a "$t/etc/ysfgateway") == 640 ]] || fail "ysfgateway mode changed"
[[ $(sed -n '/^\[Log\]/,/^$/p' "$t/etc/p25gateway") == $'[Log]\nFilePath='"$t"$'/log\nFileRoot=P25Gateway\nFileLevel=1' ]] || fail "p25gateway: $(cat "$t/etc/p25gateway")"
cmp -s "$t/etc/mmdvmhost" "$t/mmdvmhost.before" || fail "mmdvmhost (FileLevel=1) changed"
[[ $out == *"$t/etc/ysfgateway [Log] FileLevel=0 -> 1"* && $out == *"$t/etc/p25gateway [Log] FileLevel=(missing) -> 1"* ]] || fail "notice: $out"
[[ -f $t/state/log-levels-migrated ]] || fail "no marker"
# Once: a FileLevel=0 set afterwards is the administrator's and stays.
sed -i 's/^FileLevel=1$/FileLevel=0/' "$t/etc/ysfgateway"
[[ -z $(run) ]] && grep -qx 'FileLevel=0' "$t/etc/ysfgateway" || fail "second run changed the administrator's FileLevel=0"
# A failing helper does not fail the package configuration.
rm -f "$t/state/log-levels-migrated"; chmod 666 "$t/gospot.conf"
err=$(run 2>&1 >/dev/null) || fail "a helper failure failed the postinst block"
[[ $err == *"could not check the radio log levels"* ]] || fail "failure notice: $err"
echo "PASS postinst log levels: once per board, ysfgateway FileLevel=0 and p25gateway without a level become 1 (mode kept), FileLevel=1 untouched; a later FileLevel=0 stays; a helper failure is reported, not fatal"
