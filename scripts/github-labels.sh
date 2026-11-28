#!/usr/bin/env bash
# Create or update the GoSpot issue label set in one or more repositories.
#
#   scripts/github-labels.sh                      # shaposhnikoff/gospot-radio
#   scripts/github-labels.sh OWNER/REPO [...]     # other repositories
#   DRY_RUN=1 scripts/github-labels.sh ...        # print the gh commands only
#
# Needs gh, logged in with write access to the repositories. Labels are
# created or updated in place (gh label create --force), so their issues
# keep them; labels that are not in this list are left alone.
set -euo pipefail

repos=("$@")
if [ ${#repos[@]} -eq 0 ]; then
	repos=(shaposhnikoff/gospot-radio)
fi

# name|colour|description
labels=(
	# kind of issue
	"bug|d73a4a|Something does not work as documented"
	"enhancement|a2eeef|New feature or request"
	"documentation|0075ca|Documentation in English and Russian"
	"question|d876e3|Further information is requested"
	"security|e11d21|Security problem or hardening"
	"cleanup|c5def5|Remove leftovers, simplify, no behaviour change"
	# planning
	"backlog|0e8a16|Planned work, accepted into the backlog"
	"deferred|bfdadc|Postponed by the owner"
	"critical|b60205|Breaks radio operation; do first"
	"good first issue|7057ff|Small, well-described, good for newcomers"
	# area
	"radio|fbca04|gospot-radio package: MMDVMHost, gateways, D-Star, service handlers"
	"dashboard|1d76db|Operator panel, admin pages, Go backend, CLI"
	"image|5319e7|Raspberry Pi OS image build and first boot"
	"packaging|c2e0c6|Debian packages, apt repository, install and upgrade"
	"ci|ededed|GitHub Actions workflows and releases"
)

run() {
	if [ -n "${DRY_RUN:-}" ]; then
		printf '%q ' "$@"
		printf '\n'
	else
		"$@"
	fi
}

for repo in "${repos[@]}"; do
	echo "== $repo"
	for entry in "${labels[@]}"; do
		IFS='|' read -r name colour description <<<"$entry"
		run gh label create "$name" --repo "$repo" --color "$colour" \
			--description "$description" --force
	done
done
