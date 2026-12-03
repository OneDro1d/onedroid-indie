#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# doc-blocks.sh NAME...        prints the install command blocks of docs/PRODUCT.md (claim A00) named NAME..., in the
#                              order given. A block is the fenced code block that follows the line
#                              `<!-- install-check: NAME -->`. Fails when a block is missing or empty.
# doc-blocks.sh --check WORKFLOW README
#                              fails when drift is found: a block in PRODUCT.md that the workflow never runs, or a
#                              block in README.md that differs from the block of the same name in PRODUCT.md.
#
# The install-check workflow runs the blocks this prints, so the documented commands and the commands under test are
# the same text. Run it from the repository root (PRODUCT=docs/PRODUCT.md unless set).
set -eu

PRODUCT=${PRODUCT:-docs/PRODUCT.md}

# extract FILE NAME: the fenced block after the marker line for NAME, without its fences.
extract() {
	awk -v name="$2" '
		$0 == "<!-- install-check: " name " -->" { want = 1; next }
		want && !in_block && /^```/ { in_block = 1; next }
		in_block && /^```/ { exit }
		in_block { print }
	' "$1"
}

# names FILE: every marker name in FILE.
names() {
	sed -n 's/^<!-- install-check: \([a-z0-9-]*\) -->$/\1/p' "$1"
}

if [ "${1:-}" = "--check" ]; then
	workflow=$2
	readme=$3
	fail=0
	count=0
	for n in $(names "$PRODUCT"); do
		count=$((count + 1))
		if [ -z "$(extract "$PRODUCT" "$n")" ]; then
			echo "drift: block $n in $PRODUCT is empty or has no code block" >&2
			fail=1
		fi
		if ! grep -E -q "(^|[^a-z0-9-])$n([^a-z0-9-]|\$)" "$workflow"; then
			echo "drift: block $n in $PRODUCT is not run by $workflow" >&2
			fail=1
		fi
	done
	if [ "$count" -eq 0 ]; then
		echo "drift: no install-check markers in $PRODUCT" >&2
		fail=1
	fi
	rcount=0
	for n in $(names "$readme"); do
		rcount=$((rcount + 1))
		if [ "$(extract "$readme" "$n")" != "$(extract "$PRODUCT" "$n")" ]; then
			echo "drift: block $n in $readme differs from $PRODUCT" >&2
			fail=1
		fi
	done
	if [ "$rcount" -eq 0 ]; then
		echo "drift: no install-check markers in $readme" >&2
		fail=1
	fi
	if [ "$fail" -ne 0 ]; then
		exit 1
	fi
	echo "docs and workflow agree: $count blocks in $PRODUCT, $rcount shared with $readme"
	exit 0
fi

for n in "$@"; do
	block=$(extract "$PRODUCT" "$n")
	if [ -z "$block" ]; then
		echo "doc-blocks: no block named $n in $PRODUCT" >&2
		exit 1
	fi
	printf '# --- %s ---\n%s\n' "$n" "$block"
done
