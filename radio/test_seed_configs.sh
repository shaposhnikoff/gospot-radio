set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
t=$(mktemp -d); trap 'rm -rf "${t:?}"' EXIT
cd "$t"
printf '[General]\nCallsign=NOCALL\n[Log]\nFilePath=/var/log/gospot\nFileRoot=YSFGateway\n' >ysfgateway
printf 'gatewayCallsign=\n' >ircddbgateway
printf '[General]\nCallsign=DEFAULT\n' >mmdvmhost
printf '[enable]\nenabled=false\n' >gospot-remote
zip -q defaults.zip ysfgateway ircddbgateway mmdvmhost gospot-remote
mkdir etc
printf '[General]\nCallsign=UT3UDX\n' >etc/mmdvmhost
chmod 600 etc/mmdvmhost
printf 'ysfgateway %s/etc/ysfgateway\nircddbgateway %s/etc/ircddbgateway\nmmdvmhost %s/etc/mmdvmhost\ngospot-remote %s/etc/gospot-remote\nmissing %s/etc/missing\n' \
  "$t" "$t" "$t" "$t" "$t" >seed
"$here/seed-configs" seed defaults.zip >out 2>err
cmp -s ysfgateway etc/ysfgateway && cmp -s ircddbgateway etc/ircddbgateway && cmp -s gospot-remote etc/gospot-remote
[[ $(cat etc/mmdvmhost) == $'[General]\nCallsign=UT3UDX' ]]
[[ $(stat -c %a etc/mmdvmhost) == 600 && $(stat -c %a etc/ysfgateway) == 644 && $(stat -c %a etc/gospot-remote) == 644 ]]
[[ ! -e etc/missing ]] && ! ls etc/.gospot-seed.* >/dev/null 2>&1
before=$(stat -c %Y etc/ysfgateway); "$here/seed-configs" seed defaults.zip >out2 2>/dev/null
[[ $(stat -c %Y etc/ysfgateway) == "$before" && ! -s out2 ]]
grep -q "created $t/etc/ysfgateway from the GoSpot defaults" out
[[ ! -e etc/dstar-radio.mmdvmhost ]]  # no marker arguments: no marker
echo "PASS seed-configs: missing ysfgateway/ircddbgateway/gospot-remote created 0644 byte for byte from the zip, existing mmdvmhost (0600) untouched, a member the zip lacks skipped, idempotent"

# Issue #28: the controller marker, as the gospot-radio postinst passes it.
mm=$t/etc/dstar-radio.mmdvmhost ds=$t/etc/dstar-radio.dstarrepeater
: >empty
seed_markers() { "$here/seed-configs" empty defaults.zip "$mm" "$ds"; }
# 1. neither marker: the MMDVMHost marker with no modem selected, 0644
seed_markers >out3
[[ -f $mm && $(cat "$mm") == $'[Modem]\nHardware=' && $(stat -c %a "$mm") == 644 && $(stat -c %u "$mm") == "$(id -u)" && ! -e $ds ]]
grep -qx "gospot-radio: created $mm (MMDVMHost controller, no modem selected)" out3
if ls etc/.gospot-seed.* >/dev/null 2>&1; then exit 1; fi
# 2. an existing marker (modem choice, network password) is never touched
printf '[Modem]\nHardware=zumspotgpio\n[BrandMeister]\nPassword=qa-not-a-secret\n' >"$mm"; chmod 600 "$mm"
cp -p "$mm" mm.before; touch -d '2020-01-01' "$mm"; before=$(stat -c %Y "$mm")
seed_markers >out4
cmp -s "$mm" mm.before
[[ $(stat -c %a "$mm") == 600 && $(stat -c %Y "$mm") == "$before" && ! -s out4 && ! -e $ds ]]
# 3. the DStarRepeater controller: no MMDVMHost marker is added
rm -f "$mm"; printf '[Modem]\nHardware=dvap\n' >"$ds"
seed_markers >out5
[[ ! -e $mm && ! -L $mm && $(cat "$ds") == $'[Modem]\nHardware=dvap' && ! -s out5 ]]
# 4. a dangling symlink in place of a marker counts as present and stays
rm -f "$ds"; ln -s "$t/nowhere" "$ds"
seed_markers >out6
[[ ! -e $mm && -L $ds && ! -s out6 ]]
echo "PASS seed-configs markers: no marker -> $mm with [Modem] Hardware= (0644, no modem selected); existing marker (0600, modem and password) untouched; DStarRepeater marker (or a symlink in its place) -> no MMDVMHost marker"

# SEC-01: with RADIO_CONFIG_GROUP (here the running user's group) new files
# and the marker are RADIO_CONFIG_MODE in that group; an unknown group keeps 0644.
rm -rf etc; mkdir etc
grp=$(id -gn)
RADIO_CONFIG_GROUP=$grp RADIO_CONFIG_MODE=0640 "$here/seed-configs" seed defaults.zip "$mm" "$ds" >out7 2>/dev/null
[[ $(stat -c '%G %a' etc/ysfgateway) == "$grp 640" && $(stat -c '%G %a' "$mm") == "$grp 640" ]]
rm -rf etc; mkdir etc
RADIO_CONFIG_GROUP=no-such-group-sec01 "$here/seed-configs" seed defaults.zip "$mm" "$ds" >out8 2>/dev/null
[[ $(stat -c %a etc/ysfgateway) == 644 && $(stat -c %a "$mm") == 644 ]]
echo "PASS seed-configs modes: with RADIO_CONFIG_GROUP new configurations and the marker are RADIO_CONFIG_MODE in that group; without the group 0644"
