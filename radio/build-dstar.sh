#!/usr/bin/env bash
# Rebuild the D-Star daemons of the Pi-Star PS4 set (ircddbgatewayd, timeserverd,
# starnetserverd, remotecontrold, timercontrold, aprs/text/voicetransmitd,
# dstarrepeaterd) for armhf against the target release's wxWidgets 3.2; the
# PS4 builds need wxWidgets 3.0, which Bookworm and Trixie no longer ship.
# Revisions (RADIO_SRC_IRCDDBGATEWAY_* and RADIO_SRC_DSTARREPEATER_* in
# gospot.conf) match the PS4 builds (20240107_PS4) so /etc/ircddbgateway and
# /etc/dstarrepeater keep the Pi-Star format. Output: radio/build/<suite>/dstar/
# and a stamp of the script and the pinned sources; "--stamp SUITE" prints the
# stamp a build would write.
set -euo pipefail
cd "$(dirname "$0")"
stamp_only=false
if [[ ${1:-} == --stamp ]]; then stamp_only=true; shift; fi
suite=${1:-bookworm}
[[ $suite =~ ^(bookworm|trixie)$ ]] || { echo "usage: $0 [--stamp] [bookworm|trixie]" >&2; exit 2; }
# shellcheck source=../dashboard/gospot.conf
source ../dashboard/gospot.conf
for rev in "$RADIO_SRC_IRCDDBGATEWAY_REV" "$RADIO_SRC_DSTARREPEATER_REV"; do
  [[ $rev =~ ^[0-9a-f]{40}$ ]] || { echo "gospot.conf needs 40-digit RADIO_SRC_IRCDDBGATEWAY_REV and RADIO_SRC_DSTARREPEATER_REV" >&2; exit 1; }
done
stamp=$({ printf '%s\n' "$suite" "$RADIO_SRC_IRCDDBGATEWAY_REPO $RADIO_SRC_IRCDDBGATEWAY_REV" \
  "$RADIO_SRC_DSTARREPEATER_REPO $RADIO_SRC_DSTARREPEATER_REV" "$DSTAR_IRCDDB_DATA_DIR $DSTAR_REPEATER_DATA_DIR $GOSPOT_LOG_DIR"
  cat "${BASH_SOURCE[0]##*/}"; } | sha256sum | cut -d' ' -f1)
if $stamp_only; then echo "$stamp"; exit 0; fi
out=$PWD/build/$suite/dstar
rm -rf "$out"; mkdir -p "$out"

docker run --rm --platform linux/arm/v7 -v "$out:/out" \
  -e IRCDDB_REPO="$RADIO_SRC_IRCDDBGATEWAY_REPO" -e IRCDDB_REV="$RADIO_SRC_IRCDDBGATEWAY_REV" \
  -e DSTAR_REPO="$RADIO_SRC_DSTARREPEATER_REPO" -e DSTAR_REV="$RADIO_SRC_DSTARREPEATER_REV" \
  -e IRCDDB_DATA="$DSTAR_IRCDDB_DATA_DIR" -e DSTAR_DATA="$DSTAR_REPEATER_DATA_DIR" -e LOGS="$GOSPOT_LOG_DIR" \
  "debian:$suite-slim" bash -euo pipefail -c '
    apt-get update -qq
    apt-get install -y -qq --no-install-recommends build-essential git ca-certificates libwxgtk3.2-dev \
      libasound2-dev libusb-1.0-0-dev >/dev/null
    fetch() { git init -q "$1"; git -C "$1" fetch -q "$2" "$3"; git -C "$1" checkout -q FETCH_HEAD; }
    fetch /src/ircddb "$IRCDDB_REPO" "$IRCDDB_REV"
    fetch /src/dstar "$DSTAR_REPO" "$DSTAR_REV"
    jobs=$(nproc)
    flags="BUILD=release LOGDIR=$LOGS CONFDIR=/etc"
    make -s -j"$jobs" -C /src/ircddb $flags DATADIR="$IRCDDB_DATA" >/dev/null
    make -s -j"$jobs" -C /src/ircddb/StarNetServer $flags DATADIR="$IRCDDB_DATA" >/dev/null
    make -s -j"$jobs" -C /src/dstar $flags DATADIR="$DSTAR_DATA" DStarRepeater/dstarrepeaterd >/dev/null
    mkdir -p /out/bin /out/ircddbgateway /out/dstarrepeater
    cp /src/ircddb/ircDDBGateway/ircddbgatewayd /src/ircddb/TimeServer/timeserverd /src/ircddb/RemoteControl/remotecontrold \
       /src/ircddb/TimerControl/timercontrold /src/ircddb/APRSTransmit/aprstransmitd /src/ircddb/TextTransmit/texttransmitd \
       /src/ircddb/VoiceTransmit/voicetransmitd /src/ircddb/StarNetServer/starnetserverd /src/dstar/DStarRepeater/dstarrepeaterd /out/bin/
    cp /src/ircddb/Data/*.ambe /src/ircddb/Data/*.indx /out/ircddbgateway/
    cp /src/dstar/Data/*.ambe /src/dstar/Data/*.indx /out/dstarrepeater/ 2>/dev/null || true
    strip /out/bin/*
    for b in /out/bin/*; do ldd "$b" | grep -q "not found" && { echo "unresolved libraries in $b" >&2; exit 1; }; done
    ldd /out/bin/ircddbgatewayd | grep -o "libwx[^ ]*" | sort -u > /out/wx-libs
    chown -R '"$(id -u):$(id -g)"' /out
  '
echo "$stamp" >"$out/stamp"
ls -l "$out/bin"; cat "$out/wx-libs"
