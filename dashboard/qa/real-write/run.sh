#!/usr/bin/env bash
# Loopback-only real Svelte -> Go -> sudo -> shipped helpers -> test INIs.
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
here=$PWD
fixture=$here/qa/real-write
template=$here/../image/stage-mmdvm/00-install/files
export DOCKER_HOST=unix:///var/run/docker.sock
unset DOCKER_CONTEXT
dist=
scenario=()
preview=false
wifi=false
if [[ ${1:-} == --preview ]]; then preview=true; shift; fi
if [[ ${1:-} == --services ]]; then scenario+=(--services); shift; fi
if [[ ${1:-} == --expert ]]; then scenario+=(--expert); shift; fi
if [[ ${1:-} == --backup ]]; then scenario+=(--backup); shift; fi
if [[ ${1:-} == --configure ]]; then scenario+=(--configure); shift; fi
if [[ ${1:-} == --css ]]; then scenario+=(--css); shift; fi
if [[ ${1:-} == --factory ]]; then scenario+=(--factory); shift; fi
if [[ ${1:-} == --wifi ]]; then scenario+=(--wifi); wifi=true; shift; fi
if [[ ${1:-} == --calibration ]]; then scenario+=(--calibration); shift; fi
if [[ ${1:-} == --jitter ]]; then scenario+=(--jitter); shift; fi
# --dstar: fixture logs/configs and a fake remotecontrold are installed by the scenario itself.
if [[ ${1:-} == --dstar ]]; then scenario+=(--dstar); shift; fi
# --logs: fixture logs and a fake journalctl are installed by the scenario itself.
if [[ ${1:-} == --logs ]]; then scenario+=(--logs); shift; fi
tgif=false
if [[ ${1:-} == --tgif ]]; then scenario+=(--tgif); tgif=true; shift; fi
hoseline=false
if [[ ${1:-} == --hoseline ]]; then scenario+=(--hoseline); hoseline=true; shift; fi
bm=false
if [[ ${1:-} == --bm ]]; then scenario+=(--bm); bm=true; shift; fi
monitor=false
if [[ ${1:-} == --monitor ]]; then scenario+=(--monitor); monitor=true; shift; fi
# --modes: CFG-01, the scenario installs the YSFGateway defaults itself.
if [[ ${1:-} == --modes ]]; then scenario+=(--modes); shift; fi
if [[ ${1:-} == --profiles ]]; then scenario+=(--profiles); shift; fi
# --cli: CLI-01, the gospot command line inside the container next to the page.
cli=false
if [[ ${1:-} == --cli ]]; then scenario+=(--cli); cli=true; shift; fi
# --setup: WIZ-01 Quick Setup on a fresh state, with the factory admin password.
setup=false
if [[ ${1:-} == --setup ]]; then scenario+=(--setup); setup=true; shift; fi
# --update: the update notice against a signed fixture apt repository (fake_repo.py).
update=false
if [[ ${1:-} == --update ]]; then scenario+=(--update); update=true; shift; fi
if (($#)); then
  [[ $# == 2 && $1 == --dist ]] || { echo "Usage: $0 [--dist build/release-.../ui]" >&2; exit 2; }
  dist=$(realpath -e "$2")
  [[ $dist == "$here"/build/release-*/ui && -f $dist/index.html && -d $dist/assets ]] || exit 2
fi
base=/tmp/opencode
[[ -d $base ]] || base=/tmp
work=$(mktemp -d "$base/write.XXXXXXXX")
name=pstar-write-qa-$(openssl rand -hex 5)
bridge=
relay=
gateway=
cleanup() {
  [[ -z $gateway ]] || kill "$gateway" 2>/dev/null || :
  [[ -z $relay ]] || kill "$relay" 2>/dev/null || :
  [[ -z $bridge ]] || kill "$bridge" 2>/dev/null || :
  docker rm -f "$name" >/dev/null 2>&1 || :
  docker network rm "$name" >/dev/null 2>&1 || :
  for role in mmdvmhost dmrgateway; do
    systemctl --user stop "$name-$role.service" >/dev/null 2>&1 || :
    systemctl --user reset-failed "$name-$role.service" >/dev/null 2>&1 || :
  done
  rm -rf -- "$work"
}
trap cleanup EXIT
systemctl --user show -p Version
docker build -q -t gospot-write-qa-runtime:bookworm - < "$fixture/Dockerfile"
if [[ -z $dist ]]; then
  dist=$work/dist
  npm run build -- --outDir "$dist"
fi
CGO_ENABLED=0 go -C ../panel build -trimpath -o "$work/server" .
mkdir "$work/bridge"
for role in dmrgateway mmdvmhost; do
  systemd-run --user --quiet --unit="$name-$role" --property=Type=oneshot --property=RemainAfterExit=yes --property=StartLimitIntervalSec=0 \
    /bin/sh -c 'if test -f "$1"; then exit 42; fi' sh "$work/fault-$role"
done
python3 "$fixture/bridge.py" "$work/bridge" "$name" >"$work/service-results" 2>&1 &
bridge=$!
sed -e 's/^Callsign=NOCALL$/Callsign=DEMO1/' -e 's/^Id=1$/Id=10001/' "$template/MMDVM-Host.ini" >"$work/MMDVM-Host.ini"
sed -e 's/^Address=master.invalid$/Address=192.0.2.11/' -e 's/^Id=1$/Id=10001/' \
    -e 's/^Password=$/Password=test-only/' "$template/DMRGateway.ini" >"$work/DMRGateway.ini"
openssl rand -hex 20 >"$work/admin-password"
if $setup; then printf 'raspberry\n' >"$work/admin-password"; fi
openssl req -x509 -nodes -newkey rsa:2048 -days 1 -keyout "$work/key.pem" -out "$work/cert.pem" \
  -subj /CN=127.0.0.1 -addext 'subjectAltName=IP:127.0.0.1' 2>/dev/null
sed 's|@DASHBOARD_LIB_DIR@|/usr/local/libexec|g' debian/sudoers >"$work/sudoers"
# The fixture keeps its own layout; only its copy of gospot.conf differs.
# --wifi: the Wi-Fi page edits a wpa_supplicant.conf fixture (no NetworkManager here).
stand_conf=()
if $wifi; then stand_conf=(-e 's|^WIFI_BACKEND=.*|WIFI_BACKEND=wpa_supplicant|'); fi
# --cli: the CLI reaches the management API on MANAGEMENT_PORT; here that is the stand's listener.
if $cli; then stand_conf+=(-e 's|^MANAGEMENT_PORT=.*|MANAGEMENT_PORT=8443|'); fi
# The network status monitor runs only in --monitor, fast and on YSF only (the
# stand has no radio processes, so every other mode would read red); there
# /metrics (METRICS_ENABLE=1) is checked against the dashboard and the monitor.
if $monitor; then
  stand_conf+=(-e 's|^MONITOR_INTERVAL=.*|MONITOR_INTERVAL=2|' -e 's|^MONITOR_FAIL_AFTER=.*|MONITOR_FAIL_AFTER=2|'
               -e 's|^MONITOR_START_GRACE=.*|MONITOR_START_GRACE=4|' -e 's|^MONITOR_MODES=.*|MONITOR_MODES=YSF|'
               -e 's|^METRICS_ENABLE=.*|METRICS_ENABLE=1|')
else
  stand_conf+=(-e 's|^MONITOR_ENABLE=.*|MONITOR_ENABLE=0|')
fi
sed "${stand_conf[@]}" -e 's|^CONF_MMDVMHOST=.*|CONF_MMDVMHOST=/etc/MMDVM-Host.ini|' -e 's|^CONF_DMRGATEWAY=.*|CONF_DMRGATEWAY=/etc/DMRGateway.ini|' \
    -e 's|^DASHBOARD_LIB_DIR=.*|DASHBOARD_LIB_DIR=/usr/local/libexec|' -e 's|^DASHBOARD_UI_DIR=.*|DASHBOARD_UI_DIR=/usr/local/share/gospot-native-ui|' \
    gospot.conf >"$work/gospot.conf"
if $tgif; then
  # The container has no internet: only the stand's gospot.conf points TGIF at
  # fake_tgif.py inside it (HTTPS with the stand certificate, legacy over HTTP).
  # DMRGateway network 1 becomes the TGIF master with a 9-digit ID.
  sed -i -e 's|^TGIF_API_URL=.*|TGIF_API_URL=https://127.0.0.1:8601/v1/|' \
         -e 's|^TGIF_SESSION_URL=.*|TGIF_SESSION_URL=http://127.0.0.1:8602/api/sessions/update/|' "$work/gospot.conf"
  sed -i -e 's/^Address=192\.0\.2\.11$/Address=tgif.network/' -e 's/^Id=10001$/Id=234123401/' "$work/DMRGateway.ini"
  grep -qx 'Address=tgif.network' "$work/DMRGateway.ini" && grep -qx 'Id=234123401' "$work/DMRGateway.ini"
fi
if $hoseline; then
  # The container has no internet: only the stand's gospot.conf points the
  # Hoseline page and spotter at fake_hoseline.py inside it (HTTPS/WSS with the
  # stand certificate).
  sed -i -e 's|^HOSELINE_PAGE_URL=.*|HOSELINE_PAGE_URL=https://127.0.0.1:8603/|' \
         -e 's|^HOSELINE_SPOTTER_URL=.*|HOSELINE_SPOTTER_URL=wss://127.0.0.1:8603/spotter/|' "$work/gospot.conf"
  grep -qx 'HOSELINE_SPOTTER_URL=wss://127.0.0.1:8603/spotter/' "$work/gospot.conf"
fi
if $bm; then
  # A local HTTPS BrandMeister API; MMDVMHost talks to DMRGateway (the classic
  # Address/Port pair), whose Network 1 is the BM_2341 master of the fixture
  # DMR_Hosts.txt that qa/real_write_browser.py --bm installs.
  sed -i -e 's|^BM_API_URL=.*|BM_API_URL=https://127.0.0.1:8604/v2/|' "$work/gospot.conf"
  grep -qx 'BM_API_URL=https://127.0.0.1:8604/v2/' "$work/gospot.conf"
  sed -i -e '/^GatewayPort=62031$/a\Address=127.0.0.1' -e '/^GatewayPort=62031$/a\Port=62031' "$work/MMDVM-Host.ini"
  grep -qx 'Address=127.0.0.1' "$work/MMDVM-Host.ini" && grep -qx 'Port=62031' "$work/MMDVM-Host.ini"
  sed -i -e 's/^Address=192\.0\.2\.11$/Address=192.0.2.41/' -e 's/^Id=10001$/Id=234123401/' "$work/DMRGateway.ini"
  grep -qx 'Address=192.0.2.41' "$work/DMRGateway.ini" && grep -qx 'Id=234123401' "$work/DMRGateway.ini"
fi
if $update; then
  # A fixture GoSpot apt repository signed with a throw-away key: gospot is
  # newer than the fixture dpkg status, gospot-radio is not. The panel reads it
  # from fake_repo.py on the loopback, as on a board from APT_REPO_URL.
  sed -i -e 's|^APT_REPO_URL=.*|APT_REPO_URL=http://127.0.0.1:8605/gospot-repo|' \
         -e 's|^DPKG_STATUS_FILE=.*|DPKG_STATUS_FILE=/run/gospot-qa/dpkg-status|' "$work/gospot.conf"
  grep -qx 'APT_REPO_URL=http://127.0.0.1:8605/gospot-repo' "$work/gospot.conf"
  repo=$work/repo/gospot-repo/dists/bookworm
  mkdir -p "$repo/main/binary-armhf" "$work/gnupg"
  chmod 700 "$work/gnupg"
  printf 'Package: gospot\nVersion: 0.12.9-1\nArchitecture: armhf\n\nPackage: gospot-radio\nVersion: 0.12.8-1\nArchitecture: armhf\n' \
    >"$repo/main/binary-armhf/Packages"
  { printf 'Origin: GoSpot\nLabel: GoSpot\nCodename: bookworm\nArchitectures: armhf\nComponents: main\nSHA256:\n'
    printf ' %s %s main/binary-armhf/Packages\n' "$(sha256sum <"$repo/main/binary-armhf/Packages" | cut -d' ' -f1)" \
      "$(stat -c %s "$repo/main/binary-armhf/Packages")"; } >"$repo/Release"
  GNUPGHOME=$work/gnupg gpg --batch --quiet --passphrase '' --quick-gen-key 'GoSpot QA repository' ed25519 sign 1d
  GNUPGHOME=$work/gnupg gpg --batch --quiet --clearsign -o "$repo/InRelease" "$repo/Release"
  GNUPGHOME=$work/gnupg gpg --batch --quiet --export >"$work/gospot-qa.gpg"
  rm "$repo/Release"
fi
test -s "$work/sudoers"
docker network create --internal "$name" >/dev/null
docker run -d --name "$name" --network "$name" \
  --mount type=bind,source="$work/bridge",target=/qa-bridge,readonly \
  --pids-limit=120 gospot-write-qa-runtime:bookworm sleep infinity >/dev/null
docker exec "$name" mkdir -p /usr/local/libexec /usr/local/share/gospot-native-ui /run/credentials /run/gospot-qa /etc/gospot
docker cp "$work/gospot.conf" "$name:/etc/gospot/gospot.conf"
docker cp "$dist/." "$name:/usr/local/share/gospot-native-ui/"
(cd "$dist" && sha256sum index.html assets/*) >"$work/ui.sha256"
echo "Admin UI source: $dist; verifying container files against source hashes"
docker exec -i -w /usr/local/share/gospot-native-ui "$name" sha256sum -c - <"$work/ui.sha256"
for f in MMDVM-Host.ini DMRGateway.ini; do docker cp "$work/$f" "$name:/etc/$f"; done
# The default configurations for Factory Reset, built as gospot-radio builds
# them (radio/gospot-defaults from radio/defaults) and where it installs them.
radio_share=$(sed -n 's/^RADIO_SHARE_DIR=//p' gospot.conf)
defaults_zip=$(sed -n 's/^RADIO_DEFAULTS_ZIP=//p' gospot.conf)
../radio/gospot-defaults gospot.conf ../radio/defaults "$work/gospot-defaults.zip"
docker exec "$name" mkdir -p "$radio_share"
docker cp "$work/gospot-defaults.zip" "$name:$defaults_zip"
# The seeding tool of the gospot-radio postinst, where the package installs
# it (--configure runs it on a fresh state, issue #28).
docker cp ../radio/seed-configs "$name:$radio_share/seed-configs"
docker exec "$name" sh -eu -c 'chown root:root "$1/seed-configs" "$2"; chmod 755 "$1/seed-configs"; chmod 644 "$2"' \
  sh "$radio_share" "$defaults_zip"
for h in gospot-config gospot-configure gospot-calibrate gospot-jitter gospot-monitor; do
  docker cp "../panel/helper/$h" "$name:/usr/local/libexec/$h"
  test "$(sha256sum "../panel/helper/$h"|cut -d' ' -f1)" = "$(docker exec "$name" sha256sum "/usr/local/libexec/$h"|cut -d' ' -f1)"
done
docker cp "$work/server" "$name:/usr/local/bin/gospot-wizard"
docker cp "$fixture/systemctl-client" "$name:/usr/bin/systemctl"
docker cp "$work/sudoers" "$name:/etc/sudoers.d/gospot-wizard"
for f in admin-password key.pem cert.pem; do docker cp "$work/$f" "$name:/run/credentials/$f"; done
# SEC-01: the radio configurations are root:RADIO_CONFIG_GROUP RADIO_CONFIG_MODE
# as on a board; the stand's services run as gospot-wizard, a member of the
# group here (SupplementaryGroups= of the units on a board).
radio_group=$(sed -n 's/^RADIO_CONFIG_GROUP=//p' gospot.conf)
radio_mode=$(sed -n 's/^RADIO_CONFIG_MODE=//p' gospot.conf)
[[ -n $radio_group && -n $radio_mode ]]
docker exec "$name" sh -eu -c '
  groupadd --system "$1"; usermod -aG "$1" gospot-wizard
  chown root:"$1" /etc/DMRGateway.ini /etc/MMDVM-Host.ini
  chmod "$2" /etc/DMRGateway.ini /etc/MMDVM-Host.ini' sh "$radio_group" "$radio_mode"
docker exec --user gospot-wizard "$name" id -Gn | grep -qw "$radio_group"
for f in /etc/DMRGateway.ini /etc/MMDVM-Host.ini; do
  if docker exec --user nobody "$name" cat "$f" >/dev/null 2>&1; then echo "nobody can read $f" >&2; exit 1; fi
  docker exec --user gospot-wizard "$name" cat "$f" >/dev/null
done
docker exec "$name" sh -eu -c '
  chmod 755 /usr/local/bin/gospot-wizard /usr/bin/systemctl /usr/local/libexec/gospot-*
  chmod -R a+rX /usr/local/share/gospot-native-ui
  chown -R gospot-wizard:gospot-wizard /run/credentials; chmod -R go-rwx /run/credentials
  chown root:root /etc/sudoers.d/gospot-wizard /usr/local/libexec/gospot-* /usr/bin/systemctl /etc/gospot/gospot.conf
  chmod 644 /etc/gospot/gospot.conf
  chmod 0440 /etc/sudoers.d/gospot-wizard; visudo -c
  touch /run/gospot-qa/events
'
wizard_env=()
if $tgif; then
  docker cp "$fixture/fake_tgif.py" "$name:/usr/local/libexec/fake_tgif.py"
  docker exec "$name" sh -eu -c '
    printf "[GoSpot]\nVersion=4.3.9\n" >/etc/gospot-release
  '
  docker exec -d "$name" python3 -I /usr/local/libexec/fake_tgif.py --settings /etc/gospot/gospot.conf \
    --cert /run/credentials/cert.pem --key /run/credentials/key.pem --log /run/gospot-qa/tgif-requests --delay 1.5
  # Trust the stand certificate for the fake HTTPS API only in this stand.
  wizard_env=(-e SSL_CERT_FILE=/run/credentials/cert.pem)
fi
if $hoseline; then
  docker cp "$fixture/fake_hoseline.py" "$name:/usr/local/libexec/fake_hoseline.py"
  docker exec -d "$name" python3 -I /usr/local/libexec/fake_hoseline.py --settings /etc/gospot/gospot.conf \
    --cert /run/credentials/cert.pem --key /run/credentials/key.pem --log /run/gospot-qa/hoseline-events
  # Trust the stand certificate for the fake page and spotter only in this stand.
  wizard_env=(-e SSL_CERT_FILE=/run/credentials/cert.pem)
fi
if $update; then
  docker cp "$work/repo" "$name:/srv/repo"
  docker cp "$work/gospot-qa.gpg" "$name:/usr/share/keyrings/gospot-qa.gpg"
  docker cp "$fixture/fake_repo.py" "$name:/usr/local/libexec/fake_repo.py"
  docker exec "$name" sh -eu -c '
    chown -R root:root /srv/repo /usr/share/keyrings/gospot-qa.gpg; chmod -R a+rX /srv/repo; chmod 644 /usr/share/keyrings/gospot-qa.gpg
    src=$(sed -n "s/^APT_SOURCE_FILE=//p" /etc/gospot/gospot.conf)
    mkdir -p "$(dirname "$src")"
    printf "Types: deb\nURIs: http://127.0.0.1:8605/gospot-repo\nSuites: bookworm\nComponents: main\nSigned-By: /usr/share/keyrings/gospot-qa.gpg\n" >"$src"
    printf "Package: gospot\nStatus: install ok installed\nArchitecture: armhf\nVersion: 0.12.8-1\n\nPackage: gospot-radio\nStatus: install ok installed\nArchitecture: armhf\nVersion: 0.12.8-1\n" \
      >/run/gospot-qa/dpkg-status
    chmod 644 "$src" /run/gospot-qa/dpkg-status'
  docker exec -d "$name" python3 -I /usr/local/libexec/fake_repo.py --settings /etc/gospot/gospot.conf \
    --root /srv/repo --log /run/gospot-qa/repo-requests
fi
# The monitor's runtime directory (RuntimeDirectory= of gospot-wizard on a board).
if $bm; then
  docker cp "$fixture/fake_bm.py" "$name:/usr/local/libexec/fake_bm.py"
  docker exec -d "$name" python3 -I /usr/local/libexec/fake_bm.py --settings /etc/gospot/gospot.conf \
    --cert /run/credentials/cert.pem --key /run/credentials/key.pem --log /run/gospot-qa/bm-requests \
    --expect /run/gospot-qa/bm-expected-key --fail /run/gospot-qa/bm-fail
  wizard_env=(-e SSL_CERT_FILE=/run/credentials/cert.pem)
fi
monitor_dir=$(dirname "$(sed -n 's/^MONITOR_STATE_FILE=//p' "$work/gospot.conf")")
docker exec "$name" install -d -o gospot-wizard -g gospot-wizard -m 0755 "$monitor_dir"
# The wizard's StateDirectory for configuration profiles (scripts/build-deb).
profiles_dir=$(sed -n 's/^PROFILES_DIR=//p' "$work/gospot.conf")
docker exec "$name" install -d -o gospot-wizard -g gospot-wizard -m 0700 "$profiles_dir"
if $monitor; then
  # YSF on, with a YSFGateway stand-in (a copy of sleep: /proc/*/comm is its name).
  docker exec "$name" sh -eu -c '
    printf "\n[System Fusion]\nEnable=1\n\n[System Fusion Network]\nEnable=1\n" >>/etc/MMDVM-Host.ini
    cp /bin/sleep /usr/local/bin/YSFGateway
  '
  docker exec -d "$name" /usr/local/bin/YSFGateway infinity
fi
# The status panel feeds /manage/api/dashboard (theme, versions); it listens on PANEL_PORT from gospot.conf.
docker exec -d --user gospot-wizard "$name" sh -c 'exec /usr/local/bin/gospot-wizard 2>>/tmp/gospot-panel.log'
docker exec -d --user gospot-wizard -e CREDENTIALS_DIRECTORY=/run/credentials ${wizard_env[@]+"${wizard_env[@]}"} "$name" \
  sh -c 'exec /usr/local/bin/gospot-wizard -admin-listen :8443 -tls-cert /run/credentials/cert.pem -tls-key /run/credentials/key.pem 2>>/tmp/gospot-wizard.log'
ip=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$name")
[[ $ip =~ ^([0-9]+\.){3}[0-9]+$ ]]
# An internal-only Docker network deliberately has no published ports. Relay
# raw TLS bytes on loopback; TLS/auth still terminate at the real Go server.
socat -d -d TCP4-LISTEN:0,bind=127.0.0.1,fork "TCP4:$ip:8443" 2>"$work/relay.log" &
relay=$!
for ((i=0;i<100;i++)); do
  port=$(sed -nE 's/.*listening on .*127\.0\.0\.1:([0-9]+).*/\1/p' "$work/relay.log" | head -1)
  [[ -z $port ]] || break
  sleep .02
done
[[ $port =~ ^[0-9]+$ ]] || { cat "$work/relay.log"; exit 1; }
origin=https://127.0.0.1:$port
curl --noproxy '*' --retry 5 --retry-connrefused --retry-delay 1 --max-time 8 -sS --cacert "$work/cert.pem" \
  -o /dev/null -w 'HTTPS /manage/ without credentials: %{http_code}\n' "$origin/manage/"
if $preview; then
  go build -o "$work/preview-gateway" "$fixture/preview.go"
  "$work/preview-gateway" -listen "127.0.0.1:${PREVIEW_PORT:-8790}" -upstream "$origin" -assets "$dist" -credentials "$work" &
  gateway=$!
  echo "Preview: http://127.0.0.1:${PREVIEW_PORT:-8790}/#console"
  echo "Isolated fixture: $name; state: $work; no hardware access"
  wait "$gateway"
  exit $?
fi
python3 qa/real_write_browser.py "${scenario[@]}" --origin "$origin" --work "$work" --key "$work/key.pem" --container "$name" || {
  cat "$work/service-results"; echo "wizard log:"; docker exec "$name" tail -n 20 /tmp/gospot-wizard.log; exit 1;
}
cat "$work/service-results"
for role in dmrgateway mmdvmhost; do
  systemctl --user is-active "$name-$role.service"
done
