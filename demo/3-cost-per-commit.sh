#!/bin/sh
# Scenario 3: the AI token cost of each commit, written into the commit and totalled per ticket,
# commit, repository and day.
#
# A repository opts in. Two agent sessions spend tokens (one on Sonnet, one on Opus) and each is
# followed by a commit. The commit hooks read the tokens from Claude Code's own transcripts and add a
# `Valor:` line to each commit message; `onedroid report` totals them at list prices, and the
# dashboard's Costs page shows the same numbers.
# Usage: sh demo/3-cost-per-commit.sh   (ONEDROID=/path/to/onedroid to use another binary)

. "$(dirname "$0")/lib.sh"

say "Scenario 3: token cost per commit"
install

git -C "$WORK" init -q
cd "$WORK" || exit 2

say "1. Opt the repository in: four git hooks and .github/valor.yml, then commit that file."
run "$OD" init --opt-in
expect "the commit hooks are installed" "Installed .*prepare-commit-msg"
git add .github/valor.yml
git commit -q -m "Opt in to OneDroid cost lines"

NOW=$(date -u +%Y-%m-%dT%H:%M:%SZ)
TODAY=${NOW%%T*} # the day the messages are stamped with, so a run across UTC midnight still matches
REPO=$WORK

# session writes $1 (session id) $2 (message id) $3 (model) $4 (file) $5 (prompt) and usage $6 in, $7 out,
# $8 cache read, $9 cache write: a transcript as Claude Code writes it, plus the hook events.
session() {
	T="$CLAUDE_CONFIG_DIR/projects/demo/$1.jsonl"
	cat >"$T" <<EOF
{"type":"user","timestamp":"$NOW","sessionId":"$1","cwd":"$REPO","message":{"role":"user","content":"$5"}}
{"type":"assistant","timestamp":"$NOW","sessionId":"$1","cwd":"$REPO","message":{"id":"$2","model":"$3","role":"assistant","content":[{"type":"tool_use","id":"toolu_$2","name":"Write","input":{"file_path":"$REPO/$4","content":"hi\n"}}],"usage":{"input_tokens":$6,"output_tokens":$7,"cache_read_input_tokens":$8,"cache_creation_input_tokens":$9}}}
{"type":"user","timestamp":"$NOW","sessionId":"$1","cwd":"$REPO","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_$2","is_error":false,"content":"File created"}]}}
EOF
	B="\"session_id\":\"$1\",\"transcript_path\":\"$T\",\"cwd\":\"$REPO\""
	hook SessionStart "{$B,\"hook_event_name\":\"SessionStart\",\"source\":\"startup\"}"
	hook UserPromptSubmit "{$B,\"hook_event_name\":\"UserPromptSubmit\",\"prompt\":\"$5\"}"
	hook PreToolUse "{$B,\"hook_event_name\":\"PreToolUse\",\"tool_name\":\"Write\",\"tool_use_id\":\"toolu_$2\",\"tool_input\":{\"file_path\":\"$REPO/$4\",\"content\":\"hi\\n\"}}"
	printf 'hi\n' >"$REPO/$4"
	hook PostToolUse "{$B,\"hook_event_name\":\"PostToolUse\",\"tool_name\":\"Write\",\"tool_use_id\":\"toolu_$2\",\"tool_input\":{\"file_path\":\"$REPO/$4\",\"content\":\"hi\\n\"},\"tool_response\":{\"type\":\"create\",\"filePath\":\"$REPO/$4\"}}"
	hook Stop "{$B,\"hook_event_name\":\"Stop\",\"stop_hook_active\":false,\"last_assistant_message\":\"Wrote $4.\"}"
	hook SessionEnd "{$B,\"hook_event_name\":\"SessionEnd\",\"reason\":\"other\"}"
}

say "2. A Sonnet session writes hello.txt (4,000 in, 500 out, 20,000 cache read, 3,000 cache write), then a commit."
session 44444444-4444-4444-8444-000000000004 msg_s1 claude-sonnet-5-5 hello.txt "add hello.txt, ticket ABC-7" 4000 500 20000 3000
run "$OD" status
expect "status shows the tokens as not in a commit yet" "claude-sonnet-5-5 +4,000 +500 +20,000 +3,000"
git add hello.txt
git commit -q -m "ABC-7 add hello.txt"
run git log -1 --format=%B
expect "the commit carries the Sonnet tokens and the ticket" "^Valor: id=[0-9A-Z]+ ticket=ABC-7 model=claude-sonnet-5-5 in=4000 out=500 cr=20000 cw5=3000 cw1h=0$"

say "3. An Opus session writes bye.txt (10,000 in, 2,000 out), then a second commit."
session 55555555-5555-4555-8555-000000000005 msg_o1 claude-opus-5-5 bye.txt "add bye.txt, ticket ABC-8" 10000 2000 0 0
git add bye.txt
git commit -q -m "ABC-8 add bye.txt"
run git log -1 --format=%B
expect "the second commit carries only the Opus tokens" "^Valor: id=[0-9A-Z]+ ticket=ABC-8 model=claude-opus-5-5 in=10000 out=2000 cr=0 cw5=0 cw1h=0$"
expect_not "the Sonnet tokens are not counted twice" "claude-sonnet-5-5"

say "4. The totals, per ticket and model, at dated list prices."
run "$OD" report
expect "both tickets are listed" "^ABC-7 .*4,000"
expect "the Opus ticket is listed" "^ABC-8 .*10,000"
expect "the total counts every token once" "^Total: 39,500 tokens, \\\$0\.10 at list price"
# The report rounds to the cent; the JSON carries the exact list price (prices of 2026-10-15 in
# internal/prices/prices.json: a change of those prices changes the numbers this scenario expects).
run "$OD" report --json
expect "the Sonnet ticket costs exactly \$0.0225" '"usd_list_price": 0\.0225[,}]'

say "5. The same, per commit and per day."
run "$OD" report --by commit
expect "the first commit's row: its tokens and \$0.02" "^[0-9a-f]{12} +4,000 +500 +20,000 +3,000 +0 +\\\$0\.02 +ABC-7 add hello\.txt$"
expect "the second commit's row: its tokens and \$0.08" "^[0-9a-f]{12} +10,000 +2,000 +0 +0 +0 +\\\$0\.08 +ABC-8 add bye\.txt$"
run "$OD" report --by day
expect "the day's row holds both sessions' tokens" "^$TODAY +14,000 +2,500 +20,000 +3,000 +0 +\\\$0\.10$"

# The dashboard's Costs page, if curl is here: the same numbers, read-only.
if command -v curl >/dev/null 2>&1; then
	say "6. The dashboard's Costs page shows the same commits."
	"$OD" ui --foreground --port 0 --repo "$WORK" >"$DEMO/ui.log" 2>&1 &
	UI=$!
	# it picks a free port and prints its address once it listens
	PORT=
	TRIES=0
	while [ -z "$PORT" ] && [ "$TRIES" -lt 20 ]; do
		sleep 1
		TRIES=$((TRIES + 1))
		PORT=$(sed -n 's|^onedroid ui: http://127\.0\.0\.1:\([0-9][0-9]*\)/?key=[0-9a-f]*$|\1|p' "$DEMO/ui.log")
	done
	KEY=$(sed -n 's|^onedroid ui: http://127\.0\.0\.1:[0-9]*/?key=\([0-9a-f]*\)$|\1|p' "$DEMO/ui.log")
	if [ -z "$PORT" ]; then
		kill "$UI" 2>/dev/null
		cp "$DEMO/ui.log" "$OUT"
		sed 's/^/    /' "$OUT"
		expect "the dashboard printed its address within 20 seconds" "^onedroid ui: http://127\.0\.0\.1:[0-9]+/\?key=[0-9a-f]+$"
	else
		printf '\n  $ curl -sL -c /dev/null "http://127.0.0.1:%s/costs?key=<key>"   (the per-commit rows)\n' "$PORT"
		# the page opens only with the key of the link it printed; given on standard input, no list of processes shows it
		printf 'url = "http://127.0.0.1:%s/costs?key=%s"\n' "$PORT" "$KEY" | curl -sL -c /dev/null --max-time 20 -K - >"$OUT" 2>&1
		kill "$UI" 2>/dev/null
		# one table row per line, tags turned into spaces
		awk '{ gsub(/<tr>/, "\n<tr>"); print }' "$OUT" | sed -e 's/<[^>]*>/ /g' -e 's/  */ /g' >"$OUT.rows"
		mv "$OUT.rows" "$OUT"
		grep -E 'add (hello|bye)\.txt' "$OUT" | sed 's/^/    /'
		expect "the Costs page row of the first commit: \$0.02" "ABC-7 add hello\.txt 4,000 500 20,000 3,000 1 \\\$0\.02"
		expect "the Costs page row of the second commit: \$0.08" "ABC-8 add bye\.txt 10,000 2,000 0 0 1 \\\$0\.08"
		# the demo's own dashboard is gone once the demo stopped it: nothing of it is left running
		TRIES=0
		while [ "$TRIES" -lt 20 ]; do
			sleep 1
			TRIES=$((TRIES + 1))
			curl -s -o /dev/null -w '%{http_code}\n' --max-time 2 "http://127.0.0.1:$PORT/costs" >"$OUT" 2>&1
			grep -q '^000$' "$OUT" && break # curl writes 000 when there is no answer
		done
		expect "the demo's dashboard stopped with it: nothing answers on its port any more" "^000$"
	fi
fi
UI_ARGS="--repo $(shq "$WORK")"

say "7. A repository that has the hooks but did not opt in gets no cost line."
PLAIN="$DEMO/plain"
git -C "$WORK" init -q "$PLAIN"
cd "$PLAIN" || exit 2
git commit -q --allow-empty -m "first commit"
run "$OD" init
sleep 1
NOW=$(date -u +%Y-%m-%dT%H:%M:%SZ) # after this repository's mark, so the spend would count if it were opted in
REPO=$PLAIN
session 66666666-6666-4666-8666-000000000006 msg_p1 claude-sonnet-5-5 notes.txt "add notes.txt, ticket ABC-9" 1000 100 0 0
git add notes.txt
git commit -q -m "ABC-9 add notes.txt"
run git log -1 --format=%B
expect_not "the commit in the repository that did not opt in has no Valor: line" "^Valor:"
expect "it is the commit just made" "^ABC-9 add notes\.txt$"

finish
