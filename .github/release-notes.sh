#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# release-notes.sh TAG [CHANGELOG]: prints the entry of CHANGELOG.md for TAG (what is under its `## TAG` heading, to the
# next `## `). Fails when there is none or it is empty: a release page without it shows only a list of commits, and
# what a person must know before upgrading is not on it (v0.1.0 to v0.4.0).
# A heading starts its line and is not in a fenced code block. This is not all of Markdown, so a file with what it does
# not read is refused, not guessed at: a fence left open, an indented fence (in a list, the list's end closes it), a line
# that starts with `<` (an HTML comment or <pre> can hold a heading that is none), a heading indented by one to three
# spaces or with a tab or nothing after its `##`. Only what is above the entry's end is looked at. Tested by internal/cli/release_notes_test.go.
set -eu
tag=$1
file=${2:-CHANGELOG.md}
if ! notes=$(TAG="$tag" awk '
	# the fence sign a line starts with (up to three spaces before it), "" when it is none
	function fence(line,    s, c, n) {
		s = line
		sub(/^ ? ? ?/, "", s)
		c = substr(s, 1, 1)
		if (c != "`" && c != "~") return ""
		n = 1
		while (substr(s, n + 1, 1) == c) n++
		if (n < 3) return ""
		rest = substr(s, n + 1)
		return substr(s, 1, n)
	}
	{
		f = fence($0)
		if (open != "") { # in a fence: only its own sign, as long or longer, with nothing after it, closes it
			if (f != "" && substr(f, 1, 1) == substr(open, 1, 1) && length(f) >= length(open) && rest ~ /^[ \t]*$/) open = ""
		} else if (f != "" && !(substr(f, 1, 1) == "`" && index(rest, "`"))) {
			if ($0 ~ /^ /) exit 1
			open = f
		} else if ($0 ~ /^ ? ? ?</ || $0 ~ /^( |  |   )##([ \t]|$)/ || $0 ~ /^##(\t|$)/) {
			exit 1
		} else if ($0 ~ /^## /) {
			if (on) exit
			if (($2 "") == (ENVIRON["TAG"] "")) { on = 1; next }
		}
		if (on) print
	}
	END { if (open != "") exit 1 } # after an exit 1 above, the status stays 1
' "$file"); then
	echo "release-notes.sh: $file cannot be read, or has Markdown above the end of the $tag entry that this script does not read (see its head)" >&2
	exit 1
fi
if [ -z "$(printf %s "$notes" | tr -d '[:space:]')" ]; then
	echo "release-notes.sh: $file has no entry for $tag" >&2
	exit 1
fi
printf '%s\n' "$notes"
