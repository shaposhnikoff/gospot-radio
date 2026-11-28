set -euo pipefail
# scripts/release-notes against a throw-away git history: the version check,
# the base of the notes (the previous version bump, then the previous v* tag,
# then --base), the grouping, the noise left out and the install section.
here=$(cd "$(dirname "$0")" && pwd)
t=$(mktemp -d); trap 'rm -rf "${t:?}"' EXIT
r=$t/repo
mkdir -p "$r/dashboard/scripts" "$r/dashboard/debian" "$r/radio/debian"
cp "$here/release-notes" "$r/dashboard/scripts/"
printf 'CI_RADIO_SUITES=bookworm,trixie\nRELEASE_GITHUB=example/gospot-radio\n' >"$r/dashboard/gospot.conf"
g() { git -C "$r" -c user.name=test -c user.email=t@localhost -c commit.gpgsign=false -c tag.gpgsign=false "$@"; }
g init -q -b main
set_version() { # set_version DASHBOARD [RADIO]
  printf 'Package: gospot\nVersion: %s\n' "$1" >"$r/dashboard/debian/control"
  printf 'Package: gospot-radio\nVersion: %s\n' "${2:-$1}" >"$r/radio/debian/control"
}
commit() { echo "$1" >>"$r/log"; g add -A; g commit -q -m "$1"; }
notes=$r/dashboard/scripts/release-notes
pass() { echo "PASS release-notes: $*"; }
fail() { echo "FAIL release-notes: $*" >&2; [[ ! -f $t/out ]] || cat "$t/out" >&2; exit 1; }
has() { grep -qxF -- "$1" "$t/out" || fail "no line: $1"; }
hasnt() { ! grep -qF -- "$1" "$t/out" || fail "unexpected: $1"; }
h() { g log --all -F --grep="$1" -n1 --format=%H | cut -c1-7; } # h SUBJECT: its short hash

set_version 0.1.0-1; commit "GoSpot: the first version"
commit "Add the station page"
commit "Fix the clock on the status line"
commit "Evidence: stand regression 3/3 on 0.1.0 [skip ci]"
commit "Backlog X-01: a later idea"
commit "Document the station page in English and Russian"
g checkout -q -b feature
commit "CI: build both suites"
g checkout -q main
g merge -q --no-ff -m "Merge feature: build both suites" feature
set_version 0.2.0-1; commit "Release 0.2.0: the station page"
first=$(g rev-list --max-parents=0 HEAD)

[[ $("$notes" version) == 0.2.0 ]] || fail "version printed $("$notes" version)"
[[ $("$notes" version HEAD~1) == 0.1.0 ]] || fail "version of HEAD~1"
pass "version: 0.2.0-1 is 0.2.0, also for an older commit"

"$notes" 0.2.0 >"$t/out"
has "Since 0.1.0-1 (commit ${first:0:12}): 5 commits; 2 backlog, evidence and \`[skip ci]\` commits left out."
has "- **0.2.0**: the station page ($(g rev-parse HEAD | cut -c1-7))"
has "- Add the station page ($(h "Add the station page"))"
grep -A3 '^### Fixes' "$t/out" | grep -qF -- "- Fix the clock on the status line" || fail "fix not under Fixes"
grep -A3 '^### Documentation' "$t/out" | grep -qF -- "- Document the station page" || fail "docs not under Documentation"
grep -A3 '^### Build, tests and CI' "$t/out" | grep -qF -- "- CI: build both suites" || fail "CI not under Build"
hasnt "GoSpot: the first version"; hasnt "Evidence:"; hasnt "Backlog"; hasnt "Merge feature"
has "Full diff · все изменения: https://github.com/example/gospot-radio/compare/${first:0:12}...v0.2.0"
has "From a development machine to the pilot board · С машины разработчика на пилотную плату: \`dashboard/scripts/install-release v0.2.0\`."
hasnt "## SHA256SUMS"
pass "no v* tag: the commits since the previous version bump, grouped; merges, evidence, backlog and [skip ci] left out"

g tag v0.2.0
commit "Add the talkgroup list"
set_version 0.2.1-1; commit "Release 0.2.1: talkgroups"
"$notes" 0.2.1 >"$t/out"
has "Since v0.2.0: 2 commits; 0 backlog, evidence and \`[skip ci]\` commits left out."
hasnt "station page"
has "- Add the talkgroup list ($(h "Add the talkgroup list"))"
pass "the commits since the previous v* tag only"

g tag v0.2.1
"$notes" 0.2.1 >"$t/out"
has "Since v0.2.0: 2 commits; 0 backlog, evidence and \`[skip ci]\` commits left out."
pass "a commit already tagged v0.2.1 still gets the notes since v0.2.0"

"$notes" --base "$first" 0.2.1 >"$t/out"
has "Since commit ${first:0:12}: 7 commits; 2 backlog, evidence and \`[skip ci]\` commits left out."
has "- **0.2.1**: talkgroups ($(g rev-parse HEAD | cut -c1-7))"
has "- **0.2.0**: the station page ($(h "Release 0.2.0"))"
pass "--base: every commit after it"

v=0.2.1-1+ci.7
for f in "gospot_${v}_armhf.deb" "gospot-radio_${v}_armhf.deb" "gospot-radio_${v}+trixie_armhf.deb"; do
  printf '%064d  %s\n' 0 "$f"
done >"$t/SHA256SUMS"
"$notes" --sums "$t/SHA256SUMS" --repo other/name 0.2.1 >"$t/out"
has "| [\`gospot_${v}_armhf.deb\`](https://github.com/other/name/releases/download/v0.2.1/gospot_0.2.1-1%2Bci.7_armhf.deb) | bookworm, trixie |"
has "| [\`gospot-radio_${v}+trixie_armhf.deb\`](https://github.com/other/name/releases/download/v0.2.1/gospot-radio_0.2.1-1%2Bci.7%2Btrixie_armhf.deb) | trixie |"
has "sudo apt install ./gospot_${v}_armhf.deb ./gospot-radio_${v}_armhf.deb   # bookworm"
has "sudo apt install ./gospot_${v}_armhf.deb ./gospot-radio_${v}+trixie_armhf.deb   # trixie"
has "## SHA256SUMS"
has "$(printf '%064d  %s' 0 "gospot-radio_${v}+trixie_armhf.deb")"
pass "--sums: download links per suite, the apt install line per suite and the SHA256SUMS"

echo "0000  evil;rm -rf ~.deb" >"$t/bad"
if "$notes" --sums "$t/bad" 0.2.1 >"$t/out" 2>&1; then fail "a bad SHA256SUMS line was accepted"; fi
for args in "" "v0.2.1" "0.2" "0.2.1-1" "--base" "--sums $t/nope 0.2.1" "0.2.1 HEAD extra"; do
  rc=0; "$notes" $args >"$t/out" 2>&1 || rc=$?
  [[ $rc != 0 ]] || fail "'$args' succeeded"
done
pass "refuses a bad SHA256SUMS line, a version that is not x.y.z, missing values and extra arguments"

set_version 0.2.2-1 0.2.1-1; commit "Bump only the dashboard"
if "$notes" version >"$t/out" 2>&1; then fail "two versions accepted"; fi
grep -q 'gospot is 0.2.2-1 but gospot-radio is 0.2.1-1' "$t/out" || fail "no mismatch message"
set_version 1:0.3.0~rc1-1; commit "A release candidate"
[[ -z $("$notes" version 2>"$t/out") ]] && grep -q 'not <major>.<minor>.<patch>' "$t/out" || fail "0.3.0~rc1 gave a version"
set_version 1:0.3.0-2; commit "Epoch and revision"
[[ $("$notes" version) == 0.3.0 ]] || fail "1:0.3.0-2 is not 0.3.0"
pass "version: two package versions fail, 0.3.0~rc1 gives no release, 1:0.3.0-2 is 0.3.0"
