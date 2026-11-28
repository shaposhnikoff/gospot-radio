#!/usr/bin/env bash
# One-off move of the GitHub releases of RELEASE_GITHUB to version releases.
#
#   migrate-releases.sh [--apply] [--from deb-RUN-COMMIT]
#
# 1. Creates the release v<version> (title "GoSpot <version>", latest) from
#    the files of the newest deb-<run>-<sha12> release (or --from), at its
#    commit, with notes from scripts/release-notes since the commit of the
#    first deb-* release. Skipped if v<version> already exists.
# 2. Marks every deb-* release that is not one yet as a pre-release, so the
#    deb-* tags keep their files and links (install-release deb-…) but are no
#    longer "latest" and gospot-repo no longer publishes them.
#
# Without --apply it only reads (gh api, gh release download into a temporary
# directory) and prints what it would do, with the notes. With --apply it
# makes those changes; the build workflow is disabled while v<version> is
# created, so the new tag does not start an old-style build.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=../gospot.conf
source "$here/../gospot.conf"
repo=$RELEASE_GITHUB
workflow=deb-release.yml
die() { echo "migrate-releases: $*" >&2; exit 1; }
usage() { echo "usage: migrate-releases.sh [--apply] [--from deb-RUN-COMMIT]" >&2; exit 2; }
apply=0 from=
while [[ $# -gt 0 ]]; do
  case $1 in
    --apply) apply=1; shift ;;
    --from) [[ $# -ge 2 && $2 =~ ^deb-[0-9]+-[0-9a-f]{12}$ ]] || usage; from=$2; shift 2 ;;
    *) usage ;;
  esac
done
for tool in gh git sha256sum dpkg-deb; do command -v "$tool" >/dev/null || die "$tool is not installed"; done
root=$(git -C "$here" rev-parse --show-toplevel)
run() { # run CMD...: print it; execute it only with --apply
  if [[ $apply == 1 ]]; then printf 'run:'; else printf 'would run:'; fi
  printf ' %q' "$@"; echo
  [[ $apply == 0 ]] || "$@"
}

releases=$(gh api --paginate "repos/$repo/releases?per_page=100" \
  --jq '.[] | [.tag_name, (.prerelease | tostring), (.draft | tostring)] | @tsv') ||
  die "cannot list the releases of $repo"
deb=$(awk -F'\t' '$1 ~ /^deb-[0-9]+-[0-9a-f]{12}$/ && $3 == "false"' <<<"$releases" |
  sort -t- -k2,2n)
[[ -n $deb ]] || die "no deb-* release in $repo"
echo "$repo: $(wc -l <<<"$deb") deb-* releases, $(awk -F'\t' '$2 == "true"' <<<"$deb" | wc -l) of them pre-releases"

first=$(head -1 <<<"$deb" | cut -f1)
source_tag=${from:-$(tail -1 <<<"$deb" | cut -f1)}
grep -q "^$source_tag"$'\t' <<<"$deb" || die "no release $source_tag"
# Commits named by the tags (deb-<run>-<sha12>), resolved in the local clone.
commit_of() {
  git -C "$root" rev-parse --verify -q "${1##*-}^{commit}" ||
    die "commit ${1##*-} of $1 is not in $root; git fetch first"
}
base=$(commit_of "$first")
target=$(commit_of "$source_tag")
status=$(gh api "repos/$repo/compare/main...$target" --jq .status) || die "cannot compare $target with main"
[[ $status == behind || $status == identical ]] || die "$source_tag ($target) is not on main ($status)"
version=$("$here/release-notes" version "$target")
[[ -n $version ]] || die "the packages at $target have no x.y.z version"
tag=v$version
echo "source: $source_tag (commit ${target:0:12}, version $version); notes since $first (commit ${base:0:12})"

tmp=$(mktemp -d); trap 'rm -rf "${tmp:?}"' EXIT
if grep -q "^$tag"$'\t' <<<"$releases"; then
  echo "$tag exists: left as it is"
elif gh api "repos/$repo/git/ref/tags/$tag" >/dev/null 2>&1; then
  die "the tag $tag exists without a release; look at it before running this again"
else
  gh release download "$source_tag" --repo "$repo" --dir "$tmp/files" \
    --pattern '*.deb' --pattern SHA256SUMS || die "cannot download $source_tag"
  (cd "$tmp/files" && sha256sum --check --strict --quiet SHA256SUMS) || die "$source_tag: checksum mismatch"
  listed=$(awk '{ print $2 }' "$tmp/files/SHA256SUMS" | LC_ALL=C sort)
  present=$(cd "$tmp/files" && ls -1 -- *.deb | LC_ALL=C sort)
  [[ $listed == "$present" ]] || die "$source_tag: SHA256SUMS does not list exactly its .deb files"
  dash=$(git -C "$root" show "$target:dashboard/debian/control" | sed -n 's/^Version: //p')
  for f in "$tmp"/files/*.deb; do
    [[ $(dpkg-deb -f "$f" Version) == "$dash"* ]] || die "$f is $(dpkg-deb -f "$f" Version), not a $dash build"
  done
  "$here/release-notes" --base "$base" --sums "$tmp/files/SHA256SUMS" --repo "$repo" "$version" "$target" >"$tmp/notes.md"
  echo "== notes of $tag ($(wc -l <"$tmp/notes.md") lines)"
  cat "$tmp/notes.md"
  echo "== end of notes"
  echo "files: $(cd "$tmp/files" && ls -1 | tr '\n' ' ')"
  run gh workflow disable "$workflow" --repo "$repo"
  [[ $apply == 0 ]] || trap 'gh workflow enable "$workflow" --repo "$repo" || echo "ENABLE $workflow AGAIN: gh workflow enable $workflow --repo $repo" >&2; rm -rf "${tmp:?}"' EXIT
  (cd "$tmp/files" && run gh release create "$tag" ./*.deb SHA256SUMS --repo "$repo" \
    --target "$target" --title "GoSpot $version" --notes-file "$tmp/notes.md" --latest)
  run gh workflow enable "$workflow" --repo "$repo"
  [[ $apply == 0 ]] || trap 'rm -rf "${tmp:?}"' EXIT
fi

while IFS=$'\t' read -r name pre _; do
  [[ $pre == true ]] && continue
  run gh release edit "$name" --repo "$repo" --prerelease
done <<<"$deb"

if [[ $apply == 1 ]]; then
  echo "latest release now: $(gh api "repos/$repo/releases/latest" --jq .tag_name)"
else
  echo "dry run: nothing changed; run with --apply to make these changes"
fi
