#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# expected-now.sh VERSION      prints the versions an install may name in this job of the install-check workflow, as an
#                              extended regular expression (0\.6\.46 or 0\.6\.46|0\.6\.47). VERSION is the release the
#                              run was planned with.
#
# A run on a push or a pull request installs the newest release, and its job may wait for a machine while the next
# release comes out. So the newest release is read again when the job starts, and both are right: the module proxy and
# the tap may still give the older one. A run for a named release (ATTEMPTS is not 1) takes that release only. When the
# newest one cannot be read, or is not a release version, only VERSION is right.
set -eu

planned=$1
newest=""
if [ "${ATTEMPTS:-}" = 1 ]; then
	newest=$(gh release view --repo "$GITHUB_REPOSITORY" --json tagName --jq .tagName) || newest=""
	newest=${newest#v}
	# Three numbers on one line, or it is left out: this goes into the text of a script.
	case $newest in
	*[!0-9.]* | *.*.*.*) newest="" ;;
	[0-9]*.[0-9]*.[0-9]*) ;;
	*) newest="" ;;
	esac
fi
want=$planned
if [ -n "$newest" ] && [ "$newest" != "$planned" ]; then want="$planned|$newest"; fi
printf '%s\n' "$want" | sed 's/\./\\./g'
