#!/bin/sh
# Scenario 2: a credential reaches the agent, and onedroid refuses it, alerts on it, and never keeps it.
#
# You register a key of your own. A prompt that carries it is refused before the model would see it.
# A tool call that exports AWS's published example key (a documentation key, not a real one) raises
# an alert and goes ahead; with `onedroid block --all on` the same call is refused. A person can
# pause a session so that every tool call is refused until they resume it. Neither value is ever
# written to the record.
# Usage: sh demo/2-leaked-key.sh   (ONEDROID=/path/to/onedroid to use another binary)

. "$(dirname "$0")/lib.sh"

# A demo value for "your own key", and AWS's example access key id from its documentation, built
# in two parts so that secret scanners do not flag this file.
OWN="zq9-demo-own-key-7f3a91c2d8e4b605"
AWS="AKIA""IOSFODNN7EXAMPLE"

say "Scenario 2: a credential in a prompt and in a tool call"
install

S=33333333-3333-4333-8333-000000000003
T="$CLAUDE_CONFIG_DIR/projects/demo/$S.jsonl"
: >"$T"
B="\"session_id\":\"$S\",\"transcript_path\":\"$T\",\"cwd\":\"$WORK\""
hook SessionStart "{$B,\"hook_event_name\":\"SessionStart\",\"source\":\"startup\"}"

say "1. Register your own key. Only a salted hash and its length are kept."
printf '%s\n' "$OWN" >"$DEMO/own.txt"
run sh -c "\"$OD\" keys add work-token <\"$DEMO/own.txt\""
rm -f "$DEMO/own.txt"
expect "the key is registered under a label" 'Registered "work-token"'

say "2. A prompt that carries it is refused before the model sees it."
hook UserPromptSubmit "{$B,\"hook_event_name\":\"UserPromptSubmit\",\"prompt\":\"deploy with $OWN\"}"
answer
expect "the prompt is blocked" '"decision":"block"'
expect "the reason names the label" 'registered key \\"work-token\\"'
expect_not "the reason does not repeat the key" "$OWN"

say "3. A tool call that exports AWS's example key raises an alert, says so in the session, and goes ahead."
hook PreToolUse "{$B,\"hook_event_name\":\"PreToolUse\",\"tool_name\":\"Bash\",\"tool_use_id\":\"toolu_1\",\"tool_input\":{\"command\":\"export AWS_ACCESS_KEY_ID=$AWS\"}}"
answer
expect_told "the call goes ahead, and you are told at once" "aws-access-key-id in a call of Bash"
hook PostToolUse "{$B,\"hook_event_name\":\"PostToolUse\",\"tool_name\":\"Bash\",\"tool_use_id\":\"toolu_1\",\"tool_input\":{\"command\":\"echo key=$AWS\"},\"tool_response\":{\"stdout\":\"key=$AWS\",\"stderr\":\"\",\"interrupted\":false}}"
run "$OD" alerts
expect "the prompt alert is listed, blocked" "own-key:work-token +open +true"
expect "the tool call alert is listed, not blocked" "tool_input \(Bash\) +aws-access-key-id +open +false"
expect "the tool result alert is listed" "tool_result \(Bash\) +aws-access-key-id"
expect_not "the alerts do not show either value" "$OWN|$AWS"

say "4. With blocking of every credential pattern on, the same call is refused."
run "$OD" block --all on
hook PreToolUse "{$B,\"hook_event_name\":\"PreToolUse\",\"tool_name\":\"Bash\",\"tool_use_id\":\"toolu_2\",\"tool_input\":{\"command\":\"export AWS_ACCESS_KEY_ID=$AWS\"}}"
answer
expect "the call is denied" '"permissionDecision":"deny"'
expect "the reason names the rule" "rule aws-access-key-id"
run "$OD" block --all off

say "5. A person pauses the session: every tool call is refused until they resume it."
run "$OD" pause "$S" --reason "checking the deploy"
hook PreToolUse "{$B,\"hook_event_name\":\"PreToolUse\",\"tool_name\":\"Bash\",\"tool_use_id\":\"toolu_3\",\"tool_input\":{\"command\":\"ls\"}}"
answer
expect "a harmless call is denied while paused" '"permissionDecision":"deny".*paused this session'
run "$OD" resume "$S"
hook PreToolUse "{$B,\"hook_event_name\":\"PreToolUse\",\"tool_name\":\"Bash\",\"tool_use_id\":\"toolu_4\",\"tool_input\":{\"command\":\"ls\"}}"
expect_allowed "after resume the call goes ahead"
hook SessionEnd "{$B,\"hook_event_name\":\"SessionEnd\",\"reason\":\"other\"}"

say "6. Neither value is anywhere in the record, which holds the redacted text instead."
run grep -rhoF "refused: prompt: deploy with [REDACTED:own-key]" "$VALOR_HOME/sessions"
expect "the record holds the refused prompt, with the key replaced" "deploy with \[REDACTED:own-key\]"
run grep -rlF -e "$OWN" -e "$AWS" "$VALOR_HOME"
expect_rc "grep finds no file holding either value (exit 1)" 1

finish
