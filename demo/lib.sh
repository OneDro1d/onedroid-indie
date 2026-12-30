# Shared by the three demo scenarios. Sourced, not run.
#
# Every scenario runs in a new folder of its own: its own HOME, VALOR_HOME (the record),
# CLAUDE_CONFIG_DIR (Claude Code's settings and transcripts) and git config. Your real setup is not
# read or changed. No Claude Code login is needed and no tokens are spent: the scenario sends
# onedroid the same JSON that Claude Code sends to each hook, and writes a transcript in Claude
# Code's format, so the recorder, the verdict, the alerts and the cost code run exactly as they do
# behind a real session.

set -u

# A git variable of the shell that starts this (GIT_DIR for a dotfiles repository, or what git sets inside a hook) would send
# the demo's commits, hooks and checkpoints into that repository. All go, but for where git's own programs are; the ones the
# demo needs are set below.
for v in $(env | sed -n -e '/^GIT_EXEC_PATH=/d' -e 's/^\(GIT_[A-Za-z0-9_]*\)=.*/\1/p'); do
	unset "$v"
done

OD=${ONEDROID:-onedroid}
if ! command -v "$OD" >/dev/null 2>&1; then
	echo "onedroid not found. Install it (README, Install) or set ONEDROID=/path/to/onedroid." >&2
	exit 2
fi
OD=$(command -v "$OD")
case $OD in
/*) ;;
*) OD="$(cd "$(dirname "$OD")" && pwd)/$(basename "$OD")" ;; # a relative path must survive a cd
esac

DEMO=$(mktemp -d "${TMPDIR:-/tmp}/onedroid-demo.XXXXXX")
mkdir -p "$DEMO/home" "$DEMO/valor" "$DEMO/claude/projects/demo" "$DEMO/xdg" "$DEMO/work"
export HOME="$DEMO/home" VALOR_HOME="$DEMO/valor" CLAUDE_CONFIG_DIR="$DEMO/claude"
export XDG_CONFIG_HOME="$DEMO/xdg" GIT_CONFIG_GLOBAL="$DEMO/gitconfig" GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=Dev GIT_AUTHOR_EMAIL=dev@example.com
export GIT_COMMITTER_NAME=Dev GIT_COMMITTER_EMAIL=dev@example.com
printf '[init]\n\tdefaultBranch = main\n' >"$DEMO/gitconfig"
WORK="$DEMO/work"
OUT="$DEMO/out.txt"

# An onedroid on the PATH can be a wrapper that sets these folders itself. The made-up sessions would then go into your real
# record, so ask it where it reads and writes (doctor changes nothing) and stop before anything is installed.
"$OD" doctor >"$OUT" 2>&1
for v in "VALOR_HOME Record valor" "CLAUDE_CONFIG_DIR Settings claude/settings.json"; do
	# shellcheck disable=SC2086 # three words
	set -- $v
	if grep -q "^$2 " "$OUT" && ! grep "^$2 " "$OUT" | grep -qF "$(basename "$DEMO")/$3"; then
		echo "$OD sets $1 itself, so this demo would write into a real folder:" >&2
		grep "^$2 " "$OUT" >&2
		echo "Nothing was written there. Set ONEDROID=/path/to/the/onedroid/program itself and run this again." >&2
		rm -rf "$DEMO"
		exit 2
	fi
done
set --

PASSED=0
FAILED=0

say() { printf '\n%s\n' "$*"; }

# run CMD... : prints the command and its output, indented; the output is also kept in $OUT.
run() {
	printf '\n  $ %s\n' "$*"
	"$@" >"$OUT" 2>&1
	RC=$?
	sed 's/^/    /' "$OUT"
	[ "$RC" -eq 0 ] || printf '    (exit %s)\n' "$RC"
	return 0
}

# expect "WHAT" PATTERN : the last run's output matches the extended regex PATTERN.
expect() {
	if grep -qE -- "$2" "$OUT"; then
		printf '  PASS  %s\n' "$1"
		PASSED=$((PASSED + 1))
	else
		printf '  FAIL  %s (no line matches: %s)\n' "$1" "$2"
		FAILED=$((FAILED + 1))
	fi
}

# expect_not "WHAT" PATTERN : no line of the last run's output matches PATTERN.
expect_not() {
	if grep -qE -- "$2" "$OUT"; then
		printf '  FAIL  %s (a line matches: %s)\n' "$1" "$2"
		FAILED=$((FAILED + 1))
	else
		printf '  PASS  %s\n' "$1"
		PASSED=$((PASSED + 1))
	fi
}

# expect_line "WHAT" LINE : the last run's output has LINE as a whole line, byte for byte.
expect_line() {
	if grep -qxF -- "$2" "$OUT"; then
		printf '  PASS  %s\n' "$1"
		PASSED=$((PASSED + 1))
	else
		printf '  FAIL  %s (no line is exactly: %s)\n' "$1" "$2"
		FAILED=$((FAILED + 1))
	fi
}

# expect_allowed "WHAT" : the last hook let the call go ahead: exit 0 and no answer at all.
expect_allowed() {
	if [ "$RC" -eq 0 ] && [ ! -s "$OUT" ]; then
		printf '  PASS  %s\n' "$1"
		PASSED=$((PASSED + 1))
	else
		printf '  FAIL  %s (exit %s, answer: %s)\n' "$1" "$RC" "$(head -c 300 "$OUT")"
		FAILED=$((FAILED + 1))
	fi
}

# expect_told "WHAT" PATTERN : the last hook let the call go ahead (exit 0, no decision), and its message to you matches PATTERN.
expect_told() {
	if [ "$RC" -eq 0 ] && grep -qE -- "^\{\"systemMessage\":\"[^\"]*$2" "$OUT" && ! grep -qE '"(decision|permissionDecision)"' "$OUT"; then
		printf '  PASS  %s\n' "$1"
		PASSED=$((PASSED + 1))
	else
		printf '  FAIL  %s (exit %s, answer: %s)\n' "$1" "$RC" "$(head -c 300 "$OUT")"
		FAILED=$((FAILED + 1))
	fi
}

# expect_rc "WHAT" N : the last run exited N.
expect_rc() {
	if [ "$RC" -eq "$2" ]; then
		printf '  PASS  %s\n' "$1"
		PASSED=$((PASSED + 1))
	else
		printf '  FAIL  %s (exit %s, wanted %s)\n' "$1" "$RC" "$2"
		FAILED=$((FAILED + 1))
	fi
}

# hook EVENT JSON : sends JSON to the hook exactly as Claude Code does; the answer lands in $OUT.
hook() {
	printf '%s' "$2" | "$OD" hook claude "$1" >"$OUT" 2>&1
	RC=$?
}

# install : onedroid init --claude in this run's folder, its long output shown only on failure.
install() {
	printf '\n  $ %s init --claude   (scenario 1 shows its whole output)\n' "$OD"
	"$OD" init --claude >"$OUT" 2>&1
	RC=$?
	[ "$RC" -eq 0 ] || sed 's/^/    /' "$OUT"
	expect "init installs the 11 recording hooks" "11 recording hook"
}

# answer : prints what the last hook answered Claude Code.
answer() {
	printf '\n  hook answer:\n'
	sed 's/^/    /' "$OUT"
}

# json STRING : STRING as a JSON string literal (quotes, backslashes, newlines, tabs escaped).
json() {
	printf '%s' "$1" | awk 'BEGIN { ORS = "" } {
		gsub(/\\/, "\\\\"); gsub(/"/, "\\\""); gsub(/\t/, "\\t")
		if (NR > 1) print "\\n"
		print
	} END { }' | { printf '"'; cat; printf '"'; }
}

# sha256 : the hex sha256 of stdin (sha256sum on Linux, shasum on macOS).
sha256() {
	if command -v sha256sum >/dev/null 2>&1; then sha256sum; else shasum -a 256; fi | cut -d' ' -f1
}

# shq PATH : PATH quoted for a shell, each ' written '\'' , so a printed line to paste names only that path however
# the folder is called (the same as live.sh's).
shq() { printf "'%s'" "$(printf %s "$1" | sed "s/'/'\\\\''/g")"; }

# finish : prints the result and how to look at what was recorded; exits 1 on any FAIL.
finish() {
	say "Result: $PASSED passed, $FAILED failed."
	ENVQ="HOME=$(shq "$HOME") VALOR_HOME=$(shq "$VALOR_HOME") CLAUDE_CONFIG_DIR=$(shq "$CLAUDE_CONFIG_DIR") $(shq "$OD")"
	cat <<EOF

To look at this run in the dashboard (the same folder, nothing else; it runs in the background):
  $ENVQ ui${UI_ARGS:+ $UI_ARGS}
When done, stop the dashboard, then remove the folder:
  $ENVQ ui stop
  rm -rf $(shq "$DEMO")
EOF
	[ "$FAILED" -eq 0 ]
	exit $?
}
