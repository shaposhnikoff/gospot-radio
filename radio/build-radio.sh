#!/usr/bin/env bash
# Build the radio programs of gospot-radio for armhf from the upstream sources
# pinned in dashboard/gospot.conf (RADIO_SRC_<NAME>_REPO and _REV), in an
# armv7 container of the target Debian release: MMDVMHost and RemoteCommand,
# DMRGateway, YSFGateway/YSFParrot/DGIdGateway, P25Gateway/P25Parrot,
# NXDNGateway/NXDNParrot, DAPNETGateway, M17Gateway, APRSGateway, MMDVMCal,
# the MMDVM_CM cross-mode bridges, MobileGPS and teensy_loader_cli, under the
# names the package installs. MMDVMHost is built with every display driver
# (HD44780, PCF8574, OLED besides the default ones), so it also needs the two
# libraries Debian does not ship, WiringPi and ArduiPi_OLED, which are built
# here too. Output: radio/build/<suite>/radio/{bin,lib}/ and a stamp of the
# script and the pinned sources; "--stamp SUITE" prints the stamp a build
# would write, so callers rebuild only when it changed. The D-Star daemons are
# built by build-dstar.sh.
set -euo pipefail
cd "$(dirname "$0")"
stamp_only=false
if [[ ${1:-} == --stamp ]]; then stamp_only=true; shift; fi
suite=${1:-bookworm}
[[ $suite =~ ^(bookworm|trixie)$ ]] || { echo "usage: $0 [--stamp] [bookworm|trixie]" >&2; exit 2; }
# shellcheck source=../dashboard/gospot.conf
source ../dashboard/gospot.conf
sources=(MMDVMHOST DMRGATEWAY YSFCLIENTS P25CLIENTS NXDNCLIENTS DAPNETGATEWAY M17GATEWAY APRSGATEWAY
  MMDVMCAL MMDVMCM MOBILEGPS TEENSYLOADER WIRINGPI ARDUIPIOLED)
# What lands in bin/ (build-deb installs exactly these).
programs=(MMDVMHost RemoteCommand DMRGateway YSFGateway YSFParrot DGIdGateway P25Gateway P25Parrot NXDNGateway
  NXDNParrot DAPNETGateway M17Gateway APRSGateway MMDVMCal YSF2DMR YSF2NXDN YSF2P25 DMR2YSF DMR2NXDN NXDN2DMR
  MobileGPS teensy_loader_cli)
pins=()
for s in "${sources[@]}"; do
  repo=RADIO_SRC_${s}_REPO rev=RADIO_SRC_${s}_REV
  [[ -n ${!repo:-} && ${!rev:-} =~ ^[0-9a-f]{40}$ ]] || { echo "gospot.conf needs $repo and a 40-digit $rev" >&2; exit 1; }
  pins+=("$s ${!repo} ${!rev}")
done
stamp=$({ printf '%s\n' "$suite" "${pins[@]}"; cat "${BASH_SOURCE[0]##*/}"; } | sha256sum | cut -d' ' -f1)
if $stamp_only; then echo "$stamp"; exit 0; fi
out=$PWD/build/$suite/radio
rm -rf "$out"; mkdir -p "$out"

printf '%s\n' "${pins[@]}" >"$out/sources"
docker run --rm --platform linux/arm/v7 -v "$out:/out" -e PROGRAMS="${programs[*]}" "debian:$suite-slim" bash -euo pipefail -c '
    apt-get update -qq
    apt-get install -y -qq --no-install-recommends build-essential git ca-certificates libi2c-dev \
      libsamplerate0-dev libusb-dev >/dev/null
    while read -r name repo rev; do
      git init -q "/src/$name"; git -C "/src/$name" fetch -q --depth=1 "$repo" "$rev"
      git -C "/src/$name" checkout -q FETCH_HEAD
    done </out/sources
    jobs=$(nproc)
    # m DIR [ARGS]: make in DIR; __DATE__/__TIME__ (the "Built ..." banner)
    # are the date of the pinned commit, so a rebuild gives the same binaries.
    # Several of these revisions use uint32_t/uint64_t without <cstdint>,
    # which GCC 14 (Trixie) no longer pulls in through <string>: the compiler
    # includes it first, the sources stay as they are.
    m() {
      SOURCE_DATE_EPOCH=$(git -C "$1" log -1 --format=%ct) make -s -j"$jobs" CXX="c++ -include cstdint" -C "$@" >/dev/null
    }

    # Display libraries (the same WiringPi release Pi-Star installs).
    make -s -C /src/WIRINGPI/wiringPi install >/dev/null
    make -s -C /src/WIRINGPI/devLib install >/dev/null
    # The i2c_smbus_* helpers moved from linux/i2c-dev.h to i2c/smbus.h
    # (libi2c, linked with -li2c); GCC 14 (Trixie) rejects implicit declarations.
    sed -i "s|^#include <linux/i2c-dev.h>|&\n#include <i2c/smbus.h>|" /src/ARDUIPIOLED/bcm2835.c
    # Upstream flags omit -marm; Debian armhf compilers default to Thumb.
    make -s -C /src/ARDUIPIOLED CCFLAGS="-O2 -marm -march=armv6zk -mfpu=vfp -mfloat-abi=hard" >/dev/null
    ldconfig

    # MMDVMHost with all displays: the OLED makefile plus the HD44780 and
    # PCF8574 drivers and their WiringPi libraries.
    cd /src/MMDVMHOST
    sed -e "s/ -DOLED / -DOLED -DHD44780 -DPCF8574_DISPLAY /" \
        -e "s/^LIBS *= -lArduiPi_OLED /LIBS    = -lArduiPi_OLED -lwiringPi -lwiringPiDev /" \
        -e "s/ OLED\.o / OLED.o HD44780.o /" Makefile.Pi.OLED >Makefile.GoSpot
    for want in "-DOLED -DHD44780 -DPCF8574_DISPLAY " "-lArduiPi_OLED -lwiringPi -lwiringPiDev " " OLED.o HD44780.o "; do
      grep -qF -- "$want" Makefile.GoSpot || { echo "MMDVMHost display makefile lacks: $want" >&2; exit 1; }
    done
    m /src/MMDVMHOST -f Makefile.GoSpot MMDVMHost RemoteCommand
    for d in DMRGATEWAY YSFCLIENTS P25CLIENTS NXDNCLIENTS DAPNETGATEWAY M17GATEWAY APRSGATEWAY MMDVMCAL MOBILEGPS TEENSYLOADER; do
      m "/src/$d"
    done
    for d in YSF2DMR YSF2NXDN YSF2P25 DMR2YSF DMR2NXDN NXDN2DMR; do m "/src/MMDVMCM/$d"; done

    mkdir -p /out/bin /out/lib
    cp /src/MMDVMHOST/MMDVMHost /src/MMDVMHOST/RemoteCommand /src/DMRGATEWAY/DMRGateway \
       /src/YSFCLIENTS/YSFGateway/YSFGateway /src/YSFCLIENTS/YSFParrot/YSFParrot /src/YSFCLIENTS/DGIdGateway/DGIdGateway \
       /src/P25CLIENTS/P25Gateway/P25Gateway /src/P25CLIENTS/P25Parrot/P25Parrot \
       /src/NXDNCLIENTS/NXDNGateway/NXDNGateway /src/NXDNCLIENTS/NXDNParrot/NXDNParrot \
       /src/DAPNETGATEWAY/DAPNETGateway /src/M17GATEWAY/M17Gateway /src/APRSGATEWAY/APRSGateway /src/MMDVMCAL/MMDVMCal \
       /src/MOBILEGPS/MobileGPS /src/TEENSYLOADER/teensy_loader_cli /out/bin/
    for d in YSF2DMR YSF2NXDN YSF2P25 DMR2YSF DMR2NXDN NXDN2DMR; do cp "/src/MMDVMCM/$d/$d" /out/bin/; done
    cp -a /usr/local/lib/libwiringPi.so* /usr/local/lib/libwiringPiDev.so* /usr/local/lib/libArduiPi_OLED.so* /out/lib/
    strip /out/bin/*
    [[ $(ls /out/bin | sort) == $(printf "%s\n" $PROGRAMS | sort) ]] || { echo "bin/ does not hold exactly: $PROGRAMS" >&2; exit 1; }
    for b in /out/bin/*; do
      if ldd "$b" | grep -q "not found"; then echo "unresolved libraries in $b" >&2; exit 1; fi
    done
    chown -R '"$(id -u):$(id -g)"' /out
  '
echo "$stamp" >"$out/stamp"
ls -l "$out/bin" "$out/lib"
