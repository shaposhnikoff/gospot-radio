#!/usr/bin/env bash
# dstar-defaults.sh IRCDDBGATEWAY_SRC DSTARREPEATER_SRC OUT_DIR
# Upstream ships no example configuration for ircDDBGateway, TimeServer,
# StarNetServer and DStarRepeater: each daemon starts from the built-in
# defaults of its configuration class. This compiles a three-line program per
# daemon against that class of the given source trees (the pinned
# revisions, see SOURCES) and lets the class write its file with no
# configuration present, so OUT_DIR gets exactly those defaults as
# ircddbgateway, timeserver, starnetserver and dstarrepeater. The files do
# not depend on the CPU: the container runs natively (linux/amd64).
set -euo pipefail
[[ $# -eq 3 ]] || { echo "usage: $0 IRCDDBGATEWAY_SRC DSTARREPEATER_SRC OUT_DIR" >&2; exit 2; }
ircddb=$(cd "$1" && pwd) dstar=$(cd "$2" && pwd)
mkdir -p "$3"; out=$(cd "$3" && pwd)
docker run --rm --platform linux/amd64 -v "$ircddb:/src/ircddb:ro" -v "$dstar:/src/dstar:ro" -v "$out:/out" \
  debian:bookworm-slim bash -euo pipefail -c '
    apt-get update -qq >/dev/null
    apt-get install -y -qq --no-install-recommends g++ libwxgtk3.2-dev >/dev/null 2>&1
    cd "$(mktemp -d)"
    gen() { # gen NAME HEADER CLASS-CONSTRUCTION SOURCES...
      local name=$1 header=$2 make=$3; shift 3
      printf "#include \"%s\"\n#include <wx/init.h>\nint main(int, char** argv) {\n  wxInitializer init;\n  const wxString dir = wxString::FromUTF8(argv[1]);\n  %s\n  return c.write() ? 0 : 1;\n}\n" \
        "$header" "$make" >"$name.cpp"
      g++ -O0 -w $(wx-config --cxxflags) "$@" "$name.cpp" -o "$name" $(wx-config --libs)
    }
    I=/src/ircddb D=/src/dstar
    gen ircddbgateway IRCDDBGatewayConfig.h "CIRCDDBGatewayConfig c(dir, wxT(\"ircddbgateway\"), wxEmptyString);" \
      -I$I/Common $I/Common/IRCDDBGatewayConfig.cpp
    gen timeserver TimeServerConfig.h "CTimeServerConfig c(dir, wxEmptyString);" \
      -I$I/Common -I$I/TimeServer $I/TimeServer/TimeServerConfig.cpp
    gen starnetserver StarNetServerConfig.h "CStarNetServerConfig c(dir);" \
      -I$I/Common -I$I/StarNetServer $I/StarNetServer/StarNetServerConfig.cpp
    gen dstarrepeater DStarRepeaterConfig.h "CDStarRepeaterConfig c(dir, wxT(\"dstarrepeater\"), wxEmptyString, false);" \
      -I$D/Common $D/Common/DStarRepeaterConfig.cpp
    work=$(mktemp -d)
    for n in ircddbgateway timeserver starnetserver dstarrepeater; do ./$n "$work"; done
    for n in ircddbgateway timeserver starnetserver dstarrepeater; do
      [[ -s $work/$n ]] || { echo "the configuration writer left no $n" >&2; exit 1; }
      install -m644 "$work/$n" /out/$n
    done
    chown '"$(id -u):$(id -g)"' /out/*
  '
