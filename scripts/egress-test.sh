#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# egress-test.sh: run every onedroid command with the network cut.
#
#   scripts/egress-test.sh <onedroid binary> [<passlist.json> <pubkey hex>]
#
# Linux, needs `unshare` (util-linux) and user namespaces. The script re-runs itself inside a
# fresh network namespace (`unshare -rn`), proves the network is gone, and runs each command in a
# throwaway HOME, VALOR_HOME, Claude config and git repository. A Claude Code session is played
# into the hooks the way Claude Code calls them. Every command must work except the ones that need
# GitHub (`post`), which must fail and be recorded by `onedroid egress`.
# `onedroid test` is not run here: the agent it drives (claude) needs the network; the kit's own part
# of a run opens nothing (see `onedroid egress` after a real run).
#
# Prints one line per check and exits 1 when any check fails.

set -u

if [ $# -lt 1 ]; then
	echo "usage: $0 <onedroid binary> [<passlist.json> <pubkey hex>]" >&2
	exit 2
fi

if [ -z "${VALOR_EGRESS_INNER:-}" ]; then
	if ! command -v unshare >/dev/null 2>&1; then
		echo "egress-test: needs unshare (util-linux)" >&2
		exit 2
	fi
	exec unshare -rn env VALOR_EGRESS_INNER=1 sh "$0" "$@"
fi

BIN=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
PASSLIST=${2:-}
PUBKEY=${3:-}
if [ -n "$PASSLIST" ]; then
	PASSLIST=$(cd "$(dirname "$PASSLIST")" && pwd)/$(basename "$PASSLIST")
fi

ip link set lo up 2>/dev/null

T=$(mktemp -d)
B13LPID="" # the listener of B13 and B15, while it runs
trap '[ -z "$B13LPID" ] || kill "$B13LPID" 2>/dev/null; rm -rf "$T"' EXIT
# sh runs the EXIT trap only when the script itself ends: Ctrl-C or a kill must end it too, or the dashboard stays up.
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
export HOME="$T/home" VALOR_HOME="$T/vhome" CLAUDE_CONFIG_DIR="$T/claude"
export GIT_CONFIG_GLOBAL="$T/gitconfig" GIT_CONFIG_NOSYSTEM=1
mkdir -p "$HOME" "$CLAUDE_CONFIG_DIR"
git config --global user.name Stranger
git config --global user.email stranger@example.com
git config --global init.defaultBranch main

pass=0
fail=0
result() { # name want got output
	if [ "$2" = "$3" ]; then
		pass=$((pass + 1))
		printf 'PASS  %-34s exit %s\n' "$1" "$3"
	else
		fail=$((fail + 1))
		printf 'FAIL  %-34s exit %s, want %s\n' "$1" "$3" "$2"
		printf '%s\n' "$4" | sed 's/^/        /'
	fi
}
check() { # name want-exit command...
	name=$1
	want=$2
	shift 2
	out=$("$@" 2>&1 </dev/null)
	result "$name" "$want" "$?" "$out"
}
contains() { # name needle haystack
	case "$3" in
	*"$2"*) result "$1" 0 0 "" ;;
	*) result "$1" 0 1 "$3" ;;
	esac
}
hook() { # event json
	out=$(printf '%s' "$2" | "$BIN" hook claude "$1" 2>&1)
	result "hook claude $1" 0 "$?" "$out"
}

echo "onedroid egress test, $(date -u +%Y-%m-%dT%H:%M:%SZ), $("$BIN" version 2>&1 | head -n 1)"
echo "binary sha256: $(sha256sum "$BIN" | cut -d' ' -f1)"

# The network is gone: no DNS, no route.
if getent hosts api.github.com >/dev/null 2>&1; then
	result "network is cut (no DNS)" 0 1 "api.github.com still resolves"
else
	result "network is cut (no DNS)" 0 0 ""
fi
if command -v curl >/dev/null 2>&1; then
	out=$(curl -sS -m 5 -o /dev/null https://1.1.1.1 2>&1)
	if [ $? -eq 0 ]; then result "network is cut (no route)" 0 1 "$out"; else result "network is cut (no route)" 0 0 ""; fi
fi

check "version" 0 "$BIN" version
check "key (made offline)" 0 "$BIN" key

REPO="$T/repo"
git init -q "$REPO"
cd "$REPO" || exit 1
printf 'hello\n' >README.md
git add README.md
git commit -qm "first"
git remote add origin git@github.com:stranger/repo.git

check "init (git hooks)" 0 "$BIN" init
check "init --claude (recording hooks)" 0 "$BIN" init --claude

S=5e1f0000-0000-4000-8000-0000000e0001
NOW=$(date -u +%Y-%m-%dT%H:%M:%S.000Z)
mkdir -p "$CLAUDE_CONFIG_DIR/projects/egress-test"
TR="$CLAUDE_CONFIG_DIR/projects/egress-test/$S.jsonl"
cat >"$TR" <<EOF
{"type":"user","timestamp":"$NOW","sessionId":"$S","cwd":"$REPO","message":{"role":"user","content":"check the payments API"}}
{"type":"assistant","timestamp":"$NOW","sessionId":"$S","cwd":"$REPO","message":{"id":"m1","model":"claude-haiku-4-5","usage":{"input_tokens":1200,"output_tokens":80,"cache_read_input_tokens":0,"cache_creation_input_tokens":0},"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"curl -s https://api.payments.invalid/v1/health"}}]}}
{"type":"assistant","timestamp":"$NOW","sessionId":"$S","cwd":"$REPO","message":{"id":"m2","model":"claude-haiku-4-5","usage":{"input_tokens":1400,"output_tokens":40,"cache_read_input_tokens":0,"cache_creation_input_tokens":0},"content":[{"type":"text","text":"The health check failed: the host does not resolve."}]}}
EOF
hook SessionStart "{\"session_id\":\"$S\",\"transcript_path\":\"$TR\",\"cwd\":\"$REPO\",\"source\":\"startup\"}"
hook UserPromptSubmit "{\"session_id\":\"$S\",\"transcript_path\":\"$TR\",\"cwd\":\"$REPO\",\"prompt\":\"check the payments API\"}"
hook PreToolUse "{\"session_id\":\"$S\",\"transcript_path\":\"$TR\",\"cwd\":\"$REPO\",\"tool_name\":\"Bash\",\"tool_use_id\":\"t1\",\"tool_input\":{\"command\":\"curl -s https://api.payments.invalid/v1/health\"}}"
hook PostToolUse "{\"session_id\":\"$S\",\"transcript_path\":\"$TR\",\"cwd\":\"$REPO\",\"tool_name\":\"Bash\",\"tool_use_id\":\"t1\",\"tool_input\":{\"command\":\"curl -s https://api.payments.invalid/v1/health\"},\"tool_response\":{\"stdout\":\"\",\"stderr\":\"curl: (6) Could not resolve host\"}}"
hook Stop "{\"session_id\":\"$S\",\"transcript_path\":\"$TR\",\"cwd\":\"$REPO\",\"last_assistant_message\":\"The health check failed: the host does not resolve.\"}"
hook SessionEnd "{\"session_id\":\"$S\",\"transcript_path\":\"$TR\",\"cwd\":\"$REPO\",\"reason\":\"exit\"}"

out=$("$BIN" sessions 2>&1)
result "sessions" 0 $? "$out"
contains "sessions lists the played session" "$S" "$out"
check "show" 0 "$BIN" show "$S"
check "verdict" 0 "$BIN" verdict "$S"
check "doctor" "${DOCTOR_WANT:-0}" "$BIN" doctor "$S"
check "status" 0 "$BIN" status
check "report" 0 "$BIN" report
out=$(printf 'sk-test-0123456789abcdefghijklmnop' | "$BIN" keys add stranger-key 2>&1)
result "keys add (stdin)" 0 $? "$out"
check "keys list" 0 "$BIN" keys list
check "alerts" 0 "$BIN" alerts
check "block --all on" 0 "$BIN" block --all on
check "block --all off" 0 "$BIN" block --all off
check "pause" 0 "$BIN" pause "$S" --reason "egress test"
check "resume" 0 "$BIN" resume "$S"
check "checkpoints" 0 "$BIN" checkpoints

PORT=18765
# `onedroid ui` answers once the dashboard runs, in the background: only `ui stop` ends it, also when this script breaks off.
trap '"$BIN" ui stop >/dev/null 2>&1; [ -z "$B13LPID" ] || kill "$B13LPID" 2>/dev/null; rm -rf "$T"' EXIT
wrong=""
out=$("$BIN" ui --port "$PORT" 2>&1) || wrong="$wrong; it did not start"
link=$(printf '%s\n' "$out" | sed -n 's/^OneDroid Indie dashboard: //p')
case "$(curl -sfL -b "$T/cookies" -c "$T/cookies" "$link" 2>&1)" in
*"<h2>Sessions"*) ;;
*) wrong="$wrong; its link does not open the page" ;;
esac
code=$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/")
[ "$code" = 403 ] || wrong="$wrong; without the link it answers $code, want 403"
"$BIN" ui stop >/dev/null 2>&1 || wrong="$wrong; ui stop failed"
if curl -s -o /dev/null "http://127.0.0.1:$PORT/"; then wrong="$wrong; it still answers after ui stop"; fi
result "ui (page on 127.0.0.1)" 0 "$([ -z "$wrong" ] && echo 0 || echo 1)" "${wrong#; }
$out"

if [ -n "$PASSLIST" ]; then
	check "verify pass list (no network)" 0 "$BIN" verify "$PASSLIST" --pubkey "$PUBKEY"
fi

check "sync, not connected (off: no connection)" 1 "$BIN" sync
check "connect status: not connected" 1 "$BIN" connect

# B13: `claims bundle --sbom --sign-key` runs the user's own Syft and Cosign with their network features off. The
# target is a repository with a `.syft.yaml` asking for `enrich: [all]` (Syft would send package names out); Indie's
# own config replaces it. Skipped, not failed, when syft, cosign or ssh-keygen is not on PATH.
# Under the cut network a connection attempt only fails, and Syft still exits 0, so "exit 0" cannot tell "off" from
# "on". A listener on 127.0.0.1 with HTTPS_PROXY and HTTP_PROXY pointing at it logs every attempt: the bundle row must
# make none, and a control row (syft by hand, with the target's own .syft.yaml) must make at least one, or the detector
# is blind. Caveat: it sees only clients that honour the proxy variables (Go's net/http and the go command do); anything
# that dials directly just fails under the cut. Syft's go tooling, the path that once asked proxy.golang.org, needs `go`
# on PATH: without go or python3 the detector rows are skipped with a line saying so.
B13PORT=18090
b13listen() { # log file, port (B13PORT when left out)
	python3 -I -c '
import socket, sys
s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", int(sys.argv[2])))
s.listen(50)
log = open(sys.argv[1], "a")
while True:
    c, _ = s.accept()
    c.settimeout(2)
    try:
        first = c.recv(200).split(b"\r\n")[0].decode(errors="replace")
    except Exception:
        first = "?"
    log.write(first + "\n")
    log.flush()
    c.close()
' "$1" "${2:-$B13PORT}" &
	B13LPID=$!
	sleep 0.5
}
b13stop() {
	kill "$B13LPID" 2>/dev/null
	wait "$B13LPID" 2>/dev/null
	B13LPID=""
}
if command -v syft >/dev/null 2>&1 && command -v cosign >/dev/null 2>&1 && command -v ssh-keygen >/dev/null 2>&1; then
	B13DETECT=0
	if command -v go >/dev/null 2>&1 && command -v python3 >/dev/null 2>&1; then
		B13DETECT=1
	else
		echo "SKIP  B13 connection detector: needs go (Syft's go tooling) and python3 on PATH"
	fi
	B13="$T/b13"
	mkdir -p "$B13/work" "$B13/target" "$B13/out"
	printf 'hi\n' >"$B13/work/hello.txt"
	printf 'enrich: [all]\ncheck-for-app-update: true\n' >"$B13/target/.syft.yaml"
	cat >"$B13/target/go.mod" <<'EOF'
module example.com/b13

go 1.24

require github.com/google/uuid v1.6.0
EOF
	S3=5e1f0000-0000-4000-8000-0000000e0003
	TR3="$CLAUDE_CONFIG_DIR/projects/egress-test/$S3.jsonl"
	BLOCK='{"id":"C-001","text":"hello.txt holds hi","kind":"process","evidence":[{"file":"hello.txt","line":1}]}'
	MSG=$(printf 'Done.\\n```onedroid-claims\\n%s\\n```' "$(printf '%s' "$BLOCK" | sed 's/"/\\"/g')")
	printf '{"type":"user","timestamp":"%s","sessionId":"%s","cwd":"%s","message":{"role":"user","content":"check hello"}}\n' "$NOW" "$S3" "$B13/work" >"$TR3"
	hook SessionStart "{\"session_id\":\"$S3\",\"transcript_path\":\"$TR3\",\"cwd\":\"$B13/work\",\"source\":\"startup\"}"
	hook Stop "{\"session_id\":\"$S3\",\"transcript_path\":\"$TR3\",\"cwd\":\"$B13/work\",\"last_assistant_message\":\"$MSG\"}"
	ssh-keygen -q -t ed25519 -N '' -C b13 -f "$B13/witness-key"
	printf '{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"hello.txt says hi"}\n' >"$B13/decisions.jsonl"
	check "witness (signed, for the bundle)" 0 "$BIN" witness "$S3" --dir "$B13/work" --name alice --decisions "$B13/decisions.jsonl" --key "$B13/witness-key" --identity alice@example.com
	out=$(cd "$B13" && COSIGN_PASSWORD='' cosign generate-key-pair 2>&1)
	result "cosign generate-key-pair (offline)" 0 $? "$out"
	PX=""
	if [ "$B13DETECT" = 1 ]; then
		: >"$B13/conn-indie.log"
		b13listen "$B13/conn-indie.log"
		PX="http://127.0.0.1:$B13PORT"
	fi
	out=$(cd "$B13/target" && COSIGN_PASSWORD='' HTTPS_PROXY="$PX" HTTP_PROXY="$PX" "$BIN" claims bundle "$S3" --dir "$B13/work" --out "$B13/out" --identity dev@example.com --sbom "$B13/target" --sign-key "$B13/cosign.key" 2>&1)
	result "claims bundle --sbom --sign-key (syft, cosign)" 0 $? "$out"
	if [ "$B13DETECT" = 1 ]; then
		b13stop
		n=$(wc -l <"$B13/conn-indie.log" | tr -d ' ')
		result "bundle: syft and cosign tried no connection ($n)" 0 "$n" "$(cat "$B13/conn-indie.log")"
		: >"$B13/conn-control.log"
		b13listen "$B13/conn-control.log"
		(cd "$B13/target" && HTTPS_PROXY="$PX" HTTP_PROXY="$PX" syft scan "$B13/target" -o spdx-json="$B13/control.spdx.json" -q) >/dev/null 2>&1
		b13stop
		n=$(wc -l <"$B13/conn-control.log" | tr -d ' ')
		if [ "$n" -ge 1 ]; then
			result "control: syft by hand with the target's .syft.yaml tries $n connection(s)" 0 0 ""
		else
			result "control: syft by hand with the target's .syft.yaml tries a connection" 0 1 "the detector saw nothing"
		fi
	fi
	contains "bundle line: SBOM by Syft" "SBOM: sbom.spdx.json (Syft " "$out"
	contains "bundle line: signed, no transparency log" "no transparency log)" "$out"
	F=$(find "$B13/out" -mindepth 1 -maxdepth 1 -type d | head -n 1)
	check "cosign verify-blob (offline, the line Indie prints)" 0 cosign verify-blob --key "$B13/cosign.pub" --bundle "$F.sigstore.json" --insecure-ignore-tlog=true --trusted-root "$F.trusted-root.json" "$F/manifest.json"
	printf ' ' >>"$F/manifest.json"
	check "cosign verify-blob: a changed manifest fails" 1 cosign verify-blob --key "$B13/cosign.pub" --bundle "$F.sigstore.json" --insecure-ignore-tlog=true --trusted-root "$F.trusted-root.json" "$F/manifest.json"
	contains "the target's .syft.yaml is left as it was" "enrich: [all]" "$(cat "$B13/target/.syft.yaml")"
	out=$("$BIN" egress 2>&1)
	contains "egress: ran syft (no network features)" "ran syft (no network features)" "$out"
	contains "egress: ran cosign (no transparency log)" "ran cosign (no transparency log)" "$out"
else
	echo "SKIP  B13 bundle rows: syft, cosign or ssh-keygen not on PATH"
fi

# B15: `claims bundle --scan --scan-rules` runs the user's own Semgrep with its network features off. Indie replaces the proxy
# variables with port 9 of 127.0.0.1, so the listener of B13 stands there for Indie's run (this script is root in its own
# network namespace) and must log nothing, also with SEMGREP_RULES naming a registry pack; and something for a default
# `semgrep` run by hand. The same caveat: it sees only clients that honour the proxy variables. A join rule names rules on a
# web server, the same listener asked directly: Indie refuses it, a spelling Indie does not see fetches nothing, and the
# same rule by hand asks the server. Skipped, not failed, when semgrep, python3 or ssh-keygen is not on PATH.
if command -v semgrep >/dev/null 2>&1 && command -v python3 >/dev/null 2>&1 && command -v ssh-keygen >/dev/null 2>&1; then
	B15="$T/b15"
	mkdir -p "$B15/work" "$B15/src/tests" "$B15/rules" "$B15/broken" "$B15/join" "$B15/hidden" "$B15/out" "$B15/tmp"
	printf 'hi\n' >"$B15/work/hello.txt"
	printf 'password = "planted-b15-value"  # nosemgrep\n' >"$B15/src/a.py"
	printf 'password = "x"\nx = = 3\n' >"$B15/src/half.py"
	printf 'password = "x"\n' >"$B15/src/tests/t.py"
	cat >"$B15/rules/r.yaml" <<'EOF'
rules:
  - {id: b15-password, languages: [python], severity: WARNING, message: "found $VALUE", pattern: password = $VALUE}
EOF
	cp "$B15/rules/r.yaml" "$B15/broken/r.yaml"
	cat >"$B15/broken/bad.yaml" <<'EOF'
rules:
  - {id: b15-bad, languages: [python], severity: ERROR, message: m, pattern: "eval((("}
EOF
	joinrule() { # how `mode` is written
		cat <<EOF
rules:
  - id: b15-join
    $1: join
    severity: WARNING
    message: m
    languages: [python]
    join:
      refs:
        - {rule: "http://127.0.0.1:$B13PORT/a.yaml", as: a}
        - {rule: "http://127.0.0.1:$B13PORT/b.yaml", as: b}
      on: ['a.\$X == b.\$X']
EOF
	}
	joinrule mode >"$B15/join/j.yaml"
	joinrule '"m\x6fde"' >"$B15/hidden/j.yaml"
	S5=5e1f0000-0000-4000-8000-0000000e0005
	TR5="$CLAUDE_CONFIG_DIR/projects/egress-test/$S5.jsonl"
	MSG='Done.\n```onedroid-claims\n{\"id\":\"C-001\",\"text\":\"hello.txt holds hi\",\"kind\":\"process\",\"evidence\":[{\"file\":\"hello.txt\",\"line\":1}]}\n```'
	printf '{"type":"user","timestamp":"%s","sessionId":"%s","cwd":"%s","message":{"role":"user","content":"check hello"}}\n' "$NOW" "$S5" "$B15/work" >"$TR5"
	hook SessionStart "{\"session_id\":\"$S5\",\"transcript_path\":\"$TR5\",\"cwd\":\"$B15/work\",\"source\":\"startup\"}"
	hook Stop "{\"session_id\":\"$S5\",\"transcript_path\":\"$TR5\",\"cwd\":\"$B15/work\",\"last_assistant_message\":\"$MSG\"}"
	ssh-keygen -q -t ed25519 -N '' -C b15 -f "$B15/witness-key"
	printf '{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"hello.txt says hi"}\n' >"$B15/decisions.jsonl"
	check "witness (signed, for the scan)" 0 "$BIN" witness "$S5" --dir "$B15/work" --name alice --decisions "$B15/decisions.jsonl" --key "$B15/witness-key" --identity alice@example.com
	PX="http://127.0.0.1:$B13PORT"
	b15bundle() { # rules
		TMPDIR="$B15/tmp" SEMGREP_RULES=p/python HTTPS_PROXY="$PX" HTTP_PROXY="$PX" "$BIN" claims bundle "$S5" --dir "$B15/work" --out "$B15/out" --identity dev@example.com --scan "$B15/src" --scan-rules "$1" 2>&1
	}
	: >"$B15/conn-indie.log"
	b13listen "$B15/conn-indie.log" 9
	if kill -0 "$B13LPID" 2>/dev/null; then listening=0; else listening=1; fi
	result "the listener stands where Indie points Semgrep" 0 "$listening" "port 9 of 127.0.0.1 could not be opened"
	broken=$(b15bundle "$B15/broken")
	brokencode=$?
	left=$(ls -A "$B15/out")
	out=$(b15bundle "$B15/rules")
	code=$?
	b13stop
	# with a file read only in part, 1.100.0 and newer end with exit 0 when a rule does not load; Indie still refuses
	result "claims bundle --scan: a rule that does not load" 1 "$brokencode" "$broken"
	contains "refused by what Semgrep reports" "onedroid claims bundle: scan: semgrep " "$broken"
	result "refused: nothing written" 0 "$([ -z "$left" ] && echo 0 || echo 1)" "$left"
	result "claims bundle --scan ($(semgrep --version --disable-version-check 2>/dev/null))" 0 "$code" "$out"
	n=$(wc -l <"$B15/conn-indie.log" | tr -d ' ')
	result "scan: semgrep tried no connection ($n)" 0 "$n" "$(cat "$B15/conn-indie.log")"
	contains "scan line: findings, skipped, read in part" ", 2 findings in 2 files; 1 paths not scanned: 1 semgrepignore_patterns_match; 1 files read only in part)" "$out"
	if grep -rqF -e planted-b15-value -e "$B15/src" -e "$B15/rules" "$B15/out"; then
		result "the bundle holds no matched text and no path of the scan" 0 1 "$(grep -rF -e planted-b15-value -e "$B15/src" -e "$B15/rules" "$B15/out")"
	else
		result "the bundle holds no matched text and no path of the scan" 0 0 ""
	fi
	rm -rf "$B15/out"
	mkdir "$B15/out"
	: >"$B15/conn-join.log"
	b13listen "$B15/conn-join.log"
	joined=$(b15bundle "$B15/join")
	joinedcode=$?
	hidden=$(b15bundle "$B15/hidden")
	hiddencode=$?
	b13stop
	left=$(ls -A "$B15/out")
	result "claims bundle --scan: a join rule" 1 "$joinedcode" "$joined"
	contains "refused by its rules" "scan: --scan-rules holds a join rule (mode: join), which can use rules from elsewhere: j.yaml" "$joined"
	result "a join rule Indie does not see" 1 "$hiddencode" "$hidden"
	contains "refused by Semgrep's end" "onedroid claims bundle: scan: semgrep " "$hidden"
	n=$(wc -l <"$B15/conn-join.log" | tr -d ' ')
	result "join rules: nothing asked the server ($n)" 0 "$n" "$(cat "$B15/conn-join.log")"
	result "join rules: nothing written" 0 "$([ -z "$left" ] && echo 0 || echo 1)" "$left"
	left=$(ls -A "$B15/tmp")
	result "nothing left in the temporary folder" 0 "$([ -z "$left" ] && echo 0 || echo 1)" "$left"
	: >"$B15/conn-join-control.log"
	b13listen "$B15/conn-join-control.log"
	(cd "$B15/src" && semgrep scan --config "$B15/hidden" --metrics off --disable-version-check "$B15/src") >/dev/null 2>&1
	b13stop
	n=$(wc -l <"$B15/conn-join-control.log" | tr -d ' ')
	result "control: the join rule by hand asks the server ($n)" 0 "$([ "$n" -ge 1 ] && echo 0 || echo 1)" "the server saw nothing"
	contains "egress: ran semgrep (no network features)" "ran semgrep (no network features)" "$("$BIN" egress 2>&1)"
	: >"$B15/conn-control.log"
	b13listen "$B15/conn-control.log"
	(cd "$B15/src" && HTTPS_PROXY="$PX" HTTP_PROXY="$PX" semgrep scan --config "$B15/rules/r.yaml" "$B15/src") >/dev/null 2>&1
	b13stop
	n=$(wc -l <"$B15/conn-control.log" | tr -d ' ')
	result "control: semgrep by hand tries a connection ($n)" 0 "$([ "$n" -ge 1 ] && echo 0 || echo 1)" "the detector saw nothing"
else
	echo "SKIP  B15 scan rows: semgrep, python3 or ssh-keygen not on PATH"
fi

out=$("$BIN" egress 2>&1)
result "egress before post" 0 $? "$out"
contains "egress: no kit connections yet" "The kit opened no connections" "$out"

if ! command -v gh >/dev/null 2>&1; then
	export GH_TOKEN=not-a-real-token # the REST path: the call is made, fails, and is recorded
fi
check "post (GitHub is cut: must fail)" 1 "$BIN" post --dry-run --pr 1 --repo stranger/repo
out=$("$BIN" egress 2>&1)
result "egress after post" 0 $? "$out"
contains "egress: the failed GitHub call" "api.github.com" "$out"
contains "egress: the agent's host apart" "api.payments.invalid" "$out"
if [ -s "$VALOR_HOME/egress.jsonl" ]; then
	lines=$(wc -l <"$VALOR_HOME/egress.jsonl" | tr -d ' ')
	others=$(grep -vc '"dest":"api.github.com"' "$VALOR_HOME/egress.jsonl")
	result "egress log: only GitHub ($lines line(s))" 0 "$others" "$(cat "$VALOR_HOME/egress.jsonl")"
else
	result "egress log: the post was recorded" 0 1 "no $VALOR_HOME/egress.jsonl"
fi

# D73: with the GitHub check on, a turn end whose reply says it pushed asks GitHub. With the network cut it must end
# within the bound (the turn end's budget is 15 s) and its line must say GitHub was not consulted (fail open).
# A push to the default branch is also a witnessed turn (B12): its first turn end asks for claims; the GitHub line comes
# with the second turn end, the one Claude Code sends after a block (stop_hook_active).
check "claims github on --yes" 0 "$BIN" claims github on --yes
S2=5e1f0000-0000-4000-8000-0000000e0002
TR2="$CLAUDE_CONFIG_DIR/projects/egress-test/$S2.jsonl"
PUSHOUT='To github.com:stranger/repo.git\n   abc1234..def5678  main -> main'
cat >"$TR2" <<EOF
{"type":"user","timestamp":"$NOW","sessionId":"$S2","cwd":"$REPO","message":{"role":"user","content":"push the fix"}}
{"type":"assistant","timestamp":"$NOW","sessionId":"$S2","cwd":"$REPO","message":{"id":"m3","model":"claude-haiku-4-5","usage":{"input_tokens":1200,"output_tokens":80,"cache_read_input_tokens":0,"cache_creation_input_tokens":0},"content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"git push origin main"}}]}}
{"type":"user","timestamp":"$NOW","sessionId":"$S2","cwd":"$REPO","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":"$PUSHOUT","is_error":false}]},"toolUseResult":{"stdout":"","stderr":"$PUSHOUT","interrupted":false}}
{"type":"assistant","timestamp":"$NOW","sessionId":"$S2","cwd":"$REPO","message":{"id":"m4","model":"claude-haiku-4-5","usage":{"input_tokens":1400,"output_tokens":40,"cache_read_input_tokens":0,"cache_creation_input_tokens":0},"content":[{"type":"text","text":"Pushed the fix to main."}]}}
EOF
hook SessionStart "{\"session_id\":\"$S2\",\"transcript_path\":\"$TR2\",\"cwd\":\"$REPO\",\"source\":\"startup\"}"
hook UserPromptSubmit "{\"session_id\":\"$S2\",\"transcript_path\":\"$TR2\",\"cwd\":\"$REPO\",\"prompt\":\"push the fix\"}"
hook PreToolUse "{\"session_id\":\"$S2\",\"transcript_path\":\"$TR2\",\"cwd\":\"$REPO\",\"tool_name\":\"Bash\",\"tool_use_id\":\"t2\",\"tool_input\":{\"command\":\"git push origin main\"}}"
hook PostToolUse "{\"session_id\":\"$S2\",\"transcript_path\":\"$TR2\",\"cwd\":\"$REPO\",\"tool_name\":\"Bash\",\"tool_use_id\":\"t2\",\"tool_input\":{\"command\":\"git push origin main\"},\"tool_response\":{\"stdout\":\"\",\"stderr\":\"$PUSHOUT\",\"interrupted\":false}}"
started=$(date +%s)
out=$(printf '%s' "{\"session_id\":\"$S2\",\"transcript_path\":\"$TR2\",\"cwd\":\"$REPO\",\"last_assistant_message\":\"Pushed the fix to main.\"}" | "$BIN" hook claude Stop 2>&1)
code=$?
took=$(($(date +%s) - started))
result "hook claude Stop (GitHub on, network cut)" 0 "$code" "$out"
if [ "$took" -le 30 ]; then result "the turn end with GitHub on ends within 30 s (${took} s)" 0 0 ""; else result "the turn end with GitHub on ends within 30 s (${took} s)" 0 1 "$out"; fi
contains "a push to the default branch asks for claims (B12)" "This turn made a release, a pull request, a deploy or a document" "$out"
started=$(date +%s)
out=$(printf '%s' "{\"session_id\":\"$S2\",\"transcript_path\":\"$TR2\",\"cwd\":\"$REPO\",\"stop_hook_active\":true,\"last_assistant_message\":\"Pushed the fix to main.\"}" | "$BIN" hook claude Stop 2>&1)
code=$?
took=$(($(date +%s) - started))
result "hook claude Stop again (after the ask)" 0 "$code" "$out"
if [ "$took" -le 30 ]; then result "the second turn end ends within 30 s (${took} s)" 0 0 ""; else result "the second turn end ends within 30 s (${took} s)" 0 1 "$out"; fi
contains "the push line says GitHub was not consulted" "GitHub not consulted" "$out"
check "claims github off" 0 "$BIN" claims github off
hook SessionEnd "{\"session_id\":\"$S2\",\"transcript_path\":\"$TR2\",\"cwd\":\"$REPO\",\"reason\":\"exit\"}"

# The plane: a connect under the cut fails, keeps nothing, and is recorded with the plane's host.
check "connect (the plane is cut: must fail)" 1 "$BIN" connect https://plane.example.invalid odenr_cut
check "connect status after the failed connect: not connected" 1 "$BIN" connect
contains "egress: the failed plane call" "plane.example.invalid" "$("$BIN" egress 2>&1)"

check "uninstall --claude" 0 "$BIN" uninstall --claude
check "init --uninstall (git hooks)" 0 "$BIN" init --uninstall

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
