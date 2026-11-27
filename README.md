# GoSpot

GoSpot is a Pi-Star compatible digital voice hotspot: an operator dashboard, an
authenticated HTTPS management UI, a Go backend with restricted system helpers,
the radio service package and a Raspberry Pi OS image build. No PHP anywhere.

| Directory | Holds |
| --- | --- |
| `dashboard/` | Svelte 5 + TypeScript UI, `gospot.conf` (every system path), Debian packaging of `gospot`, build scripts and the QA stands |
| `panel/` | Go HTTP/API service for the operator panel and the management UI, plus the Python root helpers in `panel/helper/` |
| `radio/` | Debian packaging of `gospot-radio`: radio daemons, the D-Star rebuild, the Python 3 watchdog/remote ports and the rename table |
| `image/` | Local Raspberry Pi OS Trixie image build (Docker + pinned pi-gen) and its offline/QEMU verification |
| `docs/` | Backlog and acceptance notes |

Packages: `gospot` and `gospot-radio`, both `0.3.0-1`, armhf. This is a new
lineage: neither package declares `Provides`/`Conflicts`/`Replaces` on the old
`pistar-*` packages and no in-place upgrade from them is supported.

## Build

```sh
cd dashboard
npm ci
scripts/build-deb          # build/release-*/gospot_*_armhf.deb
cd ../radio
./build-deb bookworm       # build/bookworm/gospot-radio_*_armhf.deb
```

Needs Linux, Node.js 22, Go (version in `panel/go.mod`), Python 3, `dpkg-deb`
and, for the radio package, Docker.

`radio/build-deb` still assembles the radio binaries from the published Pi-Star
builds, so it needs two checkouts **outside this repository**, named by
`REFERENCE_BINARIES_BIN_DIR` and `REFERENCE_BINARIES_SBIN_DIR` in
[`dashboard/gospot.conf`](dashboard/gospot.conf): `Pi-Star_v4_Binaries_Bin`
(PS4 daemons, modem firmware, `config_clean.zip`) and `Pi-Star_Binaries_sbin`
(the reusable sbin tools and service handlers, rewritten at build time by
`radio/gospot-rebrand` with `radio/gospot-rename.table`). Point those two keys
at your own checkouts. Nothing else in the tree needs them, and no part of the
tree needs the classic `Pi-Star_DV_Dash` dashboard: it is an external,
read-only behaviour reference only.

## Tests

From the repository root:

```sh
gofmt -l panel && go -C panel vet ./... && go -C panel test ./...
env -u GOSPOT_SETTINGS python3 -B -m unittest discover -s panel/helper
python3 -B -m unittest discover -s radio -p 'test_gospot_*.py'
radio/test_seed_configs.sh
dashboard/debian/test-gospot-conf-merge.sh
image/stage-local/01-firstboot/tests/test_firstboot.sh
(cd dashboard && npm ci && npm test && npm run check && npm run build)
```

`gospot.conf` must not be group- or world-writable, or the root helpers refuse
it and their tests fail: build with a `022` umask, or `chmod 644` it.

Write, rollback and refusal scenarios run in Chromium against disposable
fixtures: `dashboard/qa/real-write/run.sh` (Docker, Chromium, `systemctl --user`).

## Still to do

- Build the radio daemons from pinned g4klx sources instead of the Pi-Star
  binaries, as `radio/build-dstar.sh` already does for D-Star.
- The bilingual (English/Russian) documentation set under `docs/`; this file is
  a stub until it lands.
- The `gospot` command line interface (see `docs/BACKLOG.md`, CLI-01).

Project instructions: [dashboard/AGENTS.md](dashboard/AGENTS.md).
