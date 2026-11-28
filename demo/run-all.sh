#!/bin/sh
# Runs the three demo scenarios and prints one line per scenario. Exits 1 if any check failed.
# Usage: sh demo/run-all.sh   (ONEDROID=/path/to/onedroid to use another binary)

DIR=$(dirname "$0")
FAILED=0
for s in 1-caught-overclaim 2-leaked-key 3-cost-per-commit; do
	if sh "$DIR/$s.sh" >"${TMPDIR:-/tmp}/onedroid-demo-$s.log" 2>&1; then
		printf 'PASS  %s\n' "$s"
	else
		FAILED=1
		printf 'FAIL  %s (log: %s)\n' "$s" "${TMPDIR:-/tmp}/onedroid-demo-$s.log"
	fi
	grep -E '^Result:' "${TMPDIR:-/tmp}/onedroid-demo-$s.log" | sed 's/^/      /'
done
exit $FAILED
