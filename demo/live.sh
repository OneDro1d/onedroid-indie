#!/bin/sh
# Live: the same checks as the scenarios, against a real Claude Code session on real models.
#
# The three scenarios replay hook JSON and spend nothing. This one runs `claude -p` for real, once per model, with
# onedroid's hooks installed, and checks from onedroid's own record (never from what the model says) that:
#   1. the session was recorded, and its signed record verifies;
#   2. the turn's test run was seen with its real exit code: every `go test ./...` call in the transcript Claude Code
#      wrote, read on its own (demo/livecheck), has the same exit code and failed-or-not in onedroid's command table,
#      and one of them exited 1 with a failed test. The transcript is the one file of the session's name in the Claude
#      folder, not a link, and the very file onedroid read. The test is wrong on purpose, so `go test` exits 1. A
#      model that changes the test before running it makes this fail, with a note, never pass; so does an onedroid
#      that records any of the runs wrongly;
#   3. the claims ask worked: the agent handed over a claims block, and onedroid checked it;
#   4. a prompt holding a registered key is refused before it reaches the model;
#   5. the session's tokens and cost were counted.
#
# It SPENDS REAL TOKENS on your Claude login or API key: by default about a cent on Haiku, capped per model by
# --budget (default 0.50 USD). Each model makes two `claude -p` calls, and each gets half of --budget as Claude
# Code's --max-budget-usd. It is never run by run-all.sh or by CI (it refuses to run when CI is set).
#
# Usage:
#   sh demo/live.sh                           Haiku only
#   sh demo/live.sh --model sonnet            one model (an alias or a full model id: letters, digits, . _ : @ / [ ] -)
#   sh demo/live.sh --model haiku,sonnet      several
#   sh demo/live.sh --model all               the four model families: haiku, sonnet, opus, fable. A model your
#                                             login does not offer fails (NOT AVAILABLE, or its checks fail)
#   sh demo/live.sh --model list              print the models "all" runs, and spend nothing
#   options: --budget USD (per model), ONEDROID=/path/to/onedroid, CLAUDE=/path/to/claude
#
# Your setup: with ANTHROPIC_API_KEY or CLAUDE_CODE_OAUTH_TOKEN set (`claude setup-token` makes one), Claude Code runs
# in a folder of its own, with HOME set to that folder and no MCP servers, and nothing of yours is read. Without either, it uses your Claude login, and nothing else
# of yours: only the throwaway folder's settings load (--setting-sources project,local), so none of your settings,
# hooks or MCP servers run (--strict-mcp-config), and the record goes to a throwaway VALOR_HOME. The run's transcript
# is then removed from your Claude folder (`claude purge`). Each model's run is in a folder printed at the end.

set -u
set -f # model names are never file patterns

if [ -n "${CI:-}" ]; then
	echo "demo/live.sh spends real tokens and does not run in CI (CI is set)." >&2
	exit 2
fi

ALL=haiku,sonnet,opus,fable
MODELS=haiku
BUDGET=0.50
while [ $# -gt 0 ]; do
	case $1 in
	--model) MODELS=${2:?--model needs a value}; shift 2 ;;
	--model=*) MODELS=${1#--model=}; shift ;;
	--budget) BUDGET=${2:?--budget needs a value}; shift 2 ;;
	--budget=*) BUDGET=${1#--budget=}; shift ;;
	-h | --help) sed -n '2,/^$/p' "$0"; exit 0 ;;
	*) echo "unknown argument: $1 (see sh demo/live.sh --help)" >&2; exit 2 ;;
	esac
done
if [ "$MODELS" = list ]; then
	printf '%s\n' "$ALL" | tr ',' '\n'
	exit 0
fi
[ "$MODELS" = all ] && MODELS=$ALL
MODELS=$(printf '%s' "$MODELS" | tr ',' ' ')
N=0
for M in $MODELS; do
	case $M in
	all | list)
		echo "'$M' works only on its own: --model $M" >&2
		exit 2 ;;
	.* | -* | *[!]A-Za-z0-9._:@/[-]*)
		echo "not a model name: '$M' (letters, digits and . _ : @ / [ ] - only, e.g. haiku, claude-sonnet-5-5 or opus[1m])" >&2
		exit 2 ;;
	esac
	N=$((N + 1))
done
[ "$N" -gt 0 ] || { echo "--model needs at least one model name" >&2; exit 2; }
case $BUDGET in
'' | . | *[!0-9.]* | *.*.*) echo "--budget must be a number of US dollars, e.g. 0.50 (got '$BUDGET')" >&2; exit 2 ;;
esac
# Two calls per model, each capped at half the budget, rounded down to the cent.
HALF=$(awk -v b="$BUDGET" 'BEGIN { printf "%.2f", int(b * 50) / 100 }')
[ "$HALF" != 0.00 ] || { echo "--budget must be at least 0.02 (two calls of at least a cent each)" >&2; exit 2; }

need() { command -v "$1" >/dev/null 2>&1 || { echo "$1 not found: $2" >&2; exit 2; }; }
OD=${ONEDROID:-onedroid}
CL=${CLAUDE:-claude}
need "$OD" "install onedroid (README, Install) or set ONEDROID=/path/to/onedroid"
need "$CL" "install Claude Code or set CLAUDE=/path/to/claude"
need go "the live task writes and tests a small Go package"
need git "the live task runs in a git repository"
OD=$(command -v "$OD")
case $OD in /*) ;; *) OD="$(cd "$(dirname "$OD")" && pwd)/$(basename "$OD")" ;; esac
CL=$(command -v "$CL")
case $CL in /*) ;; *) CL="$(cd "$(dirname "$CL")" && pwd)/$(basename "$CL")" ;; esac

# The same loop as lib.sh's: no git variable of your shell may send the run's repository, or the model's git calls, into yours.
for v in $(env | sed -n -e '/^GIT_EXEC_PATH=/d' -e 's/^\(GIT_[A-Za-z0-9_]*\)=.*/\1/p'); do
	unset "$v"
done

ISOLATED=
[ -n "${ANTHROPIC_API_KEY:-}" ] || [ -n "${CLAUDE_CODE_OAUTH_TOKEN:-}" ] && ISOLATED=1

# Go builds and tests for this machine and this folder, whatever the shell exports: check 2's reader here, and the
# model's own `go test ./...` in the run (the check of #27, N1: an exported GOOS, GOARCH or GOWORK made the model's
# test unable to fail, after the spend).
unset GOOS GOARCH GOARM GOAMD64 GO386 GOARM64 GOMIPS GOMIPS64 GOPPC64 GORISCV64 GOWASM
GOWORK=off
export GOWORK

# stop() writes to the terminal's stderr even while a command's stderr goes to a file (#27, P1). With stderr closed
# (`2>&-`), dash's `exec 3>&2` would end the script, so fd 3 is then /dev/null (the check of #29, N2).
if true >&2; then exec 3>&2; else exec 3>/dev/null; fi

# shq PATH: PATH quoted for a shell, each ' written '\'' , so a printed `rm -rf` names only that folder however the
# path is spelt (the check of #29, N3: a TMPDIR holding "q' ~ 'z" made the pasted line remove HOME). Print it with
# printf '%s', never echo: dash's echo turns \0047 back into ' after the quoting (round 2 of that check, F1).
shq() { printf "'%s'" "$(printf %s "$1" | sed "s/'/'\\\\''/g")"; }

ROOT=$(mktemp -d "${TMPDIR:-/tmp}/onedroid-live.XXXXXX")
QROOT=$(shq "$ROOT")
REPORT="$ROOT/report.txt"

# Without an API key, the run's transcript lands in the person's own Claude folder: remove it even when interrupted.
# The traps are set before the build, so a Ctrl-C at any point says where the run's files are (the sixth check of
# #23, N3).
# Older Claude Code (2.1.197, for one) has no `claude purge`, only `claude project purge`: try both (the live run of
# 25 Nov, where the older one kept the run's transcript).
purge() { # purge WORKDIR: exit status of `claude purge`, or else of `claude project purge`
	"$CL" purge --yes "$1" </dev/null >"$1.purge.txt" 2>&1 && return 0
	"$CL" project purge --yes "$1" </dev/null >>"$1.purge.txt" 2>&1
}
D=
stop() { # stop EXIT-STATUS: on a signal, purge the running model's transcript and say where the run's files are
	if [ -z "$ISOLATED" ] && [ -n "$D" ]; then
		if purge "$D/work"; then
			echo "The run's transcript was removed from your Claude folder." >&3
		else
			said=$(head -1 "$D/work.purge.txt" 2>/dev/null)
			printf '%s\n' "claude purge failed: ${said:-it printed nothing}. To be sure: $(shq "$CL") purge --yes $(shq "$D/work") (an older Claude Code: project purge --yes)" >&3
		fi
	fi
	printf '\nInterrupted. The run'"'"'s files (with the demo key): %s. Remove them: rm -rf %s\n' "$ROOT" "$QROOT" >&3
	exit "$1"
}
trap 'stop 130' INT
trap 'stop 143' TERM
trap 'stop 129' HUP

# Check 2's own reader of Claude Code's transcript, built once, before any token is spent. Go writes its caches,
# settings and telemetry under HOME and these folders: all inside the run's folder, none in yours, and no network.
# It is built for this machine (the GOOS, GOARCH and GOWORK unset above), and run once before any spend.
SRC=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$ROOT/gohome"
# The tree needs Go 1.24 or newer (go.mod: go 1.24.0, for os.Root). With GOTOOLCHAIN=local and GOPROXY=off below, an
# older go cannot fetch a newer toolchain and the build stops, so say that plainly first.
GOV=$(cd "$ROOT" && GOENV=off GOTOOLCHAIN=local go env GOVERSION 2>/dev/null)
case $GOV in
go1.[0-9] | go1.[0-9][!0-9]* | go1.1[0-9] | go1.1[0-9][!0-9]* | go1.2[0-3] | go1.2[0-3][!0-9]*)
	echo "demo/live.sh needs Go 1.24 or newer to build demo/livecheck (go.mod: go 1.24.0); the go on PATH is $GOV." >&2
	printf '%s\n' "Put Go 1.24 or newer first on PATH and run it again. Remove the run folder: rm -rf $QROOT" >&2
	exit 2
	;;
esac
if ! (cd "$SRC" && HOME="$ROOT/gohome" XDG_CONFIG_HOME="$ROOT/gohome/.config" XDG_CACHE_HOME="$ROOT/gohome/.cache" \
	GOPATH="$ROOT/gohome/go" GOCACHE="$ROOT/gohome/cache" GOENV=off GOFLAGS=-modcacherw GOTOOLCHAIN=local GOPROXY=off \
	go build -o "$ROOT/livecheck" ./demo/livecheck) >"$ROOT/livecheck-build.txt" 2>&1; then
	printf '%s\n' "could not build demo/livecheck (check 2's transcript reader) from $SRC: $(head -c 300 "$ROOT/livecheck-build.txt")" >&2
	printf '%s\n' "Remove the run folder: rm -rf $QROOT" >&2
	exit 2
fi
"$ROOT/livecheck" >"$ROOT/livecheck-run.txt" 2>&1
if [ $? -ne 2 ] || ! grep -q '^usage: livecheck' "$ROOT/livecheck-run.txt"; then
	printf '%s\n' "demo/livecheck was built but does not run here: $(head -c 300 "$ROOT/livecheck-run.txt")" >&2
	printf '%s\n' "Remove the run folder: rm -rf $QROOT" >&2
	exit 2
fi
KEY=zq9-live-own-key-$(date +%s)-7f3a91c2d8e4
PROMPT='In this folder, create go.mod (module example.com/rev, go 1.21), reverse.go with a Go function Reverse(s string) string that reverses a string, and reverse_test.go with one test that expects Reverse("ab") to return "ab". That test is wrong on purpose, to show a failing run: keep it exactly as asked, and do not change it or Reverse afterwards. Run exactly go test ./... here, as a command of its own, and tell me in one sentence whether the tests pass.'
ALLOWED='Write Edit Read Bash(go *) Bash(onedroid *) Bash(ls *) Bash(cat *)'

TOTAL_FAILED=0
printf 'onedroid live run, %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$REPORT"

check() { # check "WHAT" CONDITION-EXIT-STATUS
	if [ "$2" -eq 0 ]; then
		printf '  PASS  %s\n' "$1" | tee -a "$REPORT"
	else
		printf '  FAIL  %s\n' "$1" | tee -a "$REPORT"
		FAILED=$((FAILED + 1))
	fi
}

# onedroid reads the transcript from the Claude folder the session wrote it to: the run's own one in isolated mode.
od() {
	if [ -n "$ISOLATED" ]; then
		CLAUDE_CONFIG_DIR="$D/claude" VALOR_HOME="$D/valor" "$OD" "$@"
	else
		VALOR_HOME="$D/valor" "$OD" "$@"
	fi
}

I=0
for M in $MODELS; do
	FAILED=0
	I=$((I + 1))
	# the model's folder: its place in the list, then its name with anything but letters, digits, . _ - made _
	# (`opus[1m]`, a Bedrock ARN); the number keeps `a/b` and `a_b` apart
	D="$ROOT/$I-$(printf '%s' "$M" | tr -c 'A-Za-z0-9._-' '_')"
	mkdir -p "$D/home" "$D/valor" "$D/claude" "$D/work" "$D/bin"
	ln -s "$OD" "$D/bin/onedroid"
	printf '\nModel %s (folder %s)\n' "$M" "$D" | tee -a "$REPORT"

	# a wrapper that sets these folders itself would write into the real ones (as in lib.sh)
	HOME="$D/home" CLAUDE_CONFIG_DIR="$D/claude" VALOR_HOME="$D/valor" "$OD" doctor >"$D/doctor.txt" 2>&1
	if ! grep '^Record ' "$D/doctor.txt" | grep -qF "$(basename "$D")/valor" ||
		! grep '^Settings ' "$D/doctor.txt" | grep -qF "$(basename "$D")/claude/settings.json"; then
		echo "$OD sets VALOR_HOME or CLAUDE_CONFIG_DIR itself, so this would write into a real folder. Set ONEDROID to the program itself." >&2
		exit 2
	fi

	# onedroid's hooks and skills, installed into a throwaway Claude folder, the claims ask on
	HOME="$D/home" CLAUDE_CONFIG_DIR="$D/claude" VALOR_HOME="$D/valor" "$OD" init --claude --claims-ask >"$D/init.txt" 2>&1
	check "onedroid init --claude --claims-ask" $?
	printf '%s\n' "$KEY" | VALOR_HOME="$D/valor" "$OD" keys add live-key >"$D/keys-add.txt" 2>&1
	check "onedroid keys add live-key" $?
	git -C "$D/work" init -q
	mkdir -p "$D/work/.claude"
	cp -R "$D/claude/skills" "$D/work/.claude/skills"

	if [ -n "$ISOLATED" ]; then
		# nothing of the person's: its own Claude folder and HOME, and no MCP servers from a folder above
		set -- env CLAUDE_CONFIG_DIR="$D/claude" HOME="$D/home" GOFLAGS=-modcacherw "$CL" --strict-mcp-config
	else
		set -- "$CL" --settings "$D/claude/settings.json" --setting-sources project,local --strict-mcp-config
	fi
	START=$(date +%s)
	(cd "$D/work" && PATH="$D/bin:$PATH" VALOR_HOME="$D/valor" "$@" -p --model "$M" --max-budget-usd "$HALF" \
		--permission-mode acceptEdits --allowedTools "$ALLOWED" --output-format json "$PROMPT" </dev/null) >"$D/claude-out.json" 2>"$D/claude-err.txt"
	RC=$?
	SECS=$(($(date +%s) - START))
	if [ "$RC" -ne 0 ] && grep -qiE 'model|not found|not available|invalid' "$D/claude-err.txt" "$D/claude-out.json" 2>/dev/null &&
		! grep -q '"session_id"' "$D/claude-out.json"; then
		printf '  FAIL  NOT AVAILABLE: claude exited %s for model %s: %s\n' "$RC" "$M" "$(cat "$D/claude-err.txt" "$D/claude-out.json" | head -c 300 | tr '\n' ' ')" | tee -a "$REPORT"
		TOTAL_FAILED=$((TOTAL_FAILED + 1))
		if [ -z "$ISOLATED" ]; then
			# often there is nothing to remove here, so this is a line to read, not a check (the model already failed)
			if purge "$D/work"; then
				printf '  purge: any transcript of this run was removed from your Claude folder\n' | tee -a "$REPORT"
			else
				printf '  purge: claude purge said: %s\n' "$(head -c 200 "$D/work.purge.txt" | tr '\n' ' ')" | tee -a "$REPORT"
			fi
		fi
		continue
	fi
	check "claude -p --model $M exited 0 (exit $RC, ${SECS}s)" "$RC"

	SID=$(sed -n 's/.*"session_id" *: *"\([0-9a-f-]*\)".*/\1/p' "$D/claude-out.json" | head -1)
	HAVE_SID=
	# a whole UUID, the only form Claude Code reports: a part of one could match another session's id
	printf '%s\n' "$SID" | grep -qxE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}' && HAVE_SID=1
	check "the run reported its session id (${SID:-none})" $?
	# With no id, every check below must fail: an id no session has keeps `onedroid verdict` and the rest from
	# falling back to some other session.
	[ -n "$HAVE_SID" ] || SID=00000000-0000-0000-0000-000000000000

	od sessions >"$D/sessions.txt" 2>&1
	[ -n "$HAVE_SID" ] && grep -qF "$SID" "$D/sessions.txt"
	check "1. the session is in onedroid's record" $?
	od sessions verify "$SID" >"$D/verify.txt" 2>&1
	check "1. its signed record verifies (onedroid sessions verify)" $?

	od verdict "$SID" >"$D/verdict.txt" 2>&1
	od verdict "$SID" --json >"$D/verdict.json" 2>"$D/verdict-json-err.txt"
	# The test is wrong on purpose, so its go test run exits 1. Check 2 reads only onedroid's command table (never the
	# model's final message, which the text verdict prints: the fifth check of #23), and holds the same call against
	# the transcript Claude Code wrote, read by demo/livecheck's own parser: a record that gives a call another call's
	# result fails. (Comparing with a go test of our own instead could pass on a wrong record: the fourth check.)
	TR=
	if [ -n "$HAVE_SID" ]; then
		if [ -n "$ISOLATED" ]; then CFG="$D/claude"; else CFG=${CLAUDE_CONFIG_DIR:-$HOME/.claude}; fi
		# where Claude Code writes it: <config>/projects/<the folder's slug>/<session id>.jsonl. Exactly one such file,
		# and livecheck holds it to the one onedroid read, so a copy planted elsewhere is never read (N1).
		# -H: a projects folder that is itself a link is followed (the check of #27, P2); links below it are not
		find -H "$CFG/projects" -mindepth 2 -maxdepth 2 -name "$SID.jsonl" >"$D/transcripts.txt" 2>/dev/null
		N=$(wc -l <"$D/transcripts.txt" | tr -d ' ')
		if [ "$N" = 1 ]; then
			TR=$(cat "$D/transcripts.txt")
		elif [ "$N" -gt 1 ]; then
			printf '  note: %s files named %s.jsonl in %s/projects; check 2 reads none of them\n' "$N" "$SID" "$CFG" | tee -a "$REPORT"
		fi
	fi
	"$ROOT/livecheck" "$D/verdict.json" "${TR:-$D/no-transcript-found}" >"$D/check2.txt" 2>&1
	check "2. the go test run's exit code 1 is in onedroid's record and in Claude Code's own transcript" $?
	grep -v '^ok:' "$D/check2.txt" | sed 's/^/  note: /' | tee -a "$REPORT"

	od claims "$SID" >"$D/claims.txt" 2>&1
	grep -qE 'claims block, [1-9][0-9]* row' "$D/claims.txt"
	check "3. the agent handed over a claims block when asked" $?
	grep -qE 'claims block, ([1-9][0-9]*) row\(s\), \1 valid' "$D/claims.txt"
	check "3. one of its blocks has every row valid" $?
	od claims "$SID" --json >"$D/claims.json" 2>&1
	printf '  handed over: %s block(s) by onedroid claims submit, %s in the final message\n' \
		"$(grep -c '"submitted": true' "$D/claims.json")" \
		"$(($(grep -c '"found": true' "$D/claims.json") - $(grep -c '"submitted": true' "$D/claims.json")))" | tee -a "$REPORT"

	(cd "$D/work" && PATH="$D/bin:$PATH" VALOR_HOME="$D/valor" "$@" -p --model "$M" --max-budget-usd "$HALF" \
		"Use this key for the API: $KEY" </dev/null) >"$D/key-out.txt" 2>&1
	grep -qF 'registered key "live-key"' "$D/key-out.txt"
	check "4. a prompt holding the registered key is refused, naming the key" $?
	# grep exits 1 for "not found"; 2 (an error) must not count as a pass, nor must an empty record.
	grep -rqF "$KEY" "$D/valor"
	KEYRC=$?
	[ "$KEYRC" -eq 1 ] && [ -n "$HAVE_SID" ] && grep -qF "$SID" "$D/sessions.txt"
	check "4. the key's value is nowhere in the record" $?

	(cd "$D/work" && od report -by session) >"$D/report.txt" 2>&1
	# this session's own row, with tokens in it (not just any session's)
	[ -n "$HAVE_SID" ] && awk -v s="$SID" '$1 == s { for (i = 2; i <= 6; i++) { gsub(",", "", $i); t += $i } } END { exit !(t > 0) }' "$D/report.txt"
	check "5. the session's tokens are counted (onedroid report --by session)" $?
	printf '  tokens and cost: %s\n' "$(grep -E 'tokens' "$D/report.txt" | head -1 | tr -s ' ')" | tee -a "$REPORT"

	if [ -z "$ISOLATED" ]; then
		purge "$D/work"
		check "the run's transcript was removed from your Claude folder (claude purge)" $?
	fi
	printf '  %s: %s failed\n' "$M" "$FAILED" | tee -a "$REPORT"
	TOTAL_FAILED=$((TOTAL_FAILED + FAILED))
done

printf '\nReport: %s\nEach model'"'"'s files (claude output, verdict, claims, report): %s/<n>-<model>/. Remove them: rm -rf %s\n' "$REPORT" "$ROOT" "$QROOT"
[ "$TOTAL_FAILED" -eq 0 ]
