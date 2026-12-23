#!/bin/sh
# Runs the three demo scenarios and prints one line per scenario. Exits 1 if any check failed.
# Usage: sh demo/run-all.sh [FOLDER]   (ONEDROID=/path/to/onedroid to use another binary)
# Everything the run writes goes into one new folder, or into FOLDER when one is given: `onedroid demo` runs this same
# file and gives the new folder that it made. The folder is kept, and the last line printed removes it.

DIR=$(dirname "$0")
RUN=${1:-}
[ -n "$RUN" ] || RUN=$(mktemp -d "${TMPDIR:-/tmp}/onedroid-demo.XXXXXX") || exit 2
RUN=$(cd "$RUN" && pwd) || exit 2
export TMPDIR="$RUN" # each scenario makes its own folder in here

FAILED=0
for s in 1-caught-overclaim 2-leaked-key 3-cost-per-commit; do
	LOG="$RUN/$s.log"
	if sh "$DIR/$s.sh" >"$LOG" 2>&1; then
		if [ "$s" = 1-caught-overclaim ]; then
			echo "A replayed session: the agent ran the tests, they failed, and it said that they pass. OneDroid Indie's answer:"
			# the marked sentence and its reason, the line below it, as `onedroid verdict` printed them
			grep -A 1 -F '[contradicted]' "$LOG" | sed -n '1,2s/^    //p'
			echo
		fi
		printf 'PASS  %s\n' "$s"
	else
		FAILED=1
		printf 'FAIL  %s (log: %s)\n' "$s" "$LOG"
	fi
	grep -E '^Result:' "$LOG" | sed 's/^/      /'
done

# the path quoted for a shell, each ' written '\'' (as in lib.sh), so the line to paste names only this folder
Q="'$(printf %s "$RUN" | sed "s/'/'\\\\''/g")'"
printf '\nEvery command and its output: the .log files in this folder. To remove all of it:\n  rm -rf %s\n' "$Q"
exit $FAILED
