#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# release-notes.sh TAG [CHANGELOG]: prints the entry of CHANGELOG.md for TAG (what is under its `## TAG` heading, to the
# next `## `). Fails when there is none or it is empty: a release page without it shows only a list of commits, and
# what a person must know before upgrading is not on it (v0.1.0 to v0.4.0).
set -eu
tag=$1
file=${2:-CHANGELOG.md}
notes=$(awk -v tag="$tag" '
	on && /^## / { exit }
	on { print }
	$1 == "##" && $2 == tag { on = 1 }
' "$file")
if [ -z "$(printf %s "$notes" | tr -d '[:space:]')" ]; then
	echo "release-notes.sh: $file has no entry for $tag" >&2
	exit 1
fi
printf '%s\n' "$notes"
