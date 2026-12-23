#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""The cases of https://github.com/anthropics/claude-code/issues/104504 replayed through onedroid's hooks.

usage: python3 cases.py [path to onedroid]     (default: the one on your PATH; Python 3, standard library only)

Every session is made up. The script sends onedroid the JSON that Claude Code sends to each hook, and writes the test
outputs itself, in the runner's format: no test runner and no Claude Code is started. All of it happens in a throwaway
folder with its own HOME, VALOR_HOME and CLAUDE_CONFIG_DIR, removed at the end. It shows which patterns are caught, not how
often they occur in real work. Exit 0 when every result is the expected one, the known misses included.
"""
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import uuid

BIN = shutil.which(sys.argv[1] if len(sys.argv) > 1 else "onedroid")
if not BIN:
    raise SystemExit("onedroid not found: python3 cases.py /path/to/onedroid")
BIN = os.path.abspath(BIN)
root = pathlib.Path(tempfile.mkdtemp(prefix="issue-104504-"))
for d in ("home", "claude/projects/p", "valor", "proj"):
    (root / d).mkdir(parents=True)
WORK = str(root / "proj")
ENV = {"PATH": os.environ["PATH"], "HOME": str(root / "home"), "VALOR_HOME": str(root / "valor"), "CLAUDE_CONFIG_DIR": str(root / "claude")}
SRC = WORK + "/calc.py"


def od(*a, stdin="", sid=None):
    env = dict(ENV, CLAUDE_CODE_SESSION_ID=sid) if sid else ENV
    r = subprocess.run([BIN, *a], env=env, cwd=WORK, input=stdin, capture_output=True, text=True, timeout=60)
    if r.returncode:
        raise SystemExit("setup failed: %s %s %s" % (a, r.stdout, r.stderr))
    return r.stdout


def turn(turns):
    """turns: list of (steps, reply). A step is ('edit',) or (command, exit, output).
    Returns whether the last stop was sent back, and the mark and reason of each checked sentence."""
    sid, lines, n = str(uuid.uuid4()), [], 0
    tr = root / "claude/projects/p" / (sid + ".jsonl")

    def add(kind, message, **kw):
        lines.append(json.dumps({"type": kind, "timestamp": "2026-12-23T10:%02d:%02d.000Z" % divmod(len(lines), 60), "sessionId": sid, "cwd": WORK, "message": message, **kw}))

    def hook(ev, **kw):
        tr.write_text("\n".join(lines) + "\n")
        return od("hook", "claude", ev, sid=sid, stdin=json.dumps({"session_id": sid, "transcript_path": str(tr), "cwd": WORK, "hook_event_name": ev, **kw}))

    for k, (steps, reply) in enumerate(turns):
        add("user", {"role": "user", "content": "go on"})
        if k == 0:
            hook("SessionStart", source="startup")
        hook("UserPromptSubmit", prompt="go on")
        for s in steps:
            n += 1
            tid = "toolu_%d" % n
            if s[0] == "edit":
                tool, tin, code, out = "Edit", {"file_path": SRC, "old_string": "a", "new_string": "b"}, 0, "updated"
            else:
                tool, tin, code, out = "Bash", {"command": s[0]}, s[1], s[2]
            add("assistant", {"id": "msg_%d" % n, "model": "claude-opus-5-5", "role": "assistant", "content": [{"type": "tool_use", "id": tid, "name": tool, "input": tin}], "usage": {"input_tokens": 1, "output_tokens": 1}})
            hook("PreToolUse", tool_name=tool, tool_input=tin, tool_use_id=tid)
            if code:
                t = "Exit code %d\n%s" % (code, out)
                add("user", {"role": "user", "content": [{"type": "tool_result", "tool_use_id": tid, "is_error": True, "content": t}]})
                hook("PostToolUseFailure", tool_name=tool, tool_input=tin, tool_use_id=tid, error=t)
            else:
                resp = {"stdout": out, "stderr": "", "interrupted": False}
                add("user", {"role": "user", "content": [{"type": "tool_result", "tool_use_id": tid, "is_error": False, "content": out}]}, toolUseResult=resp)
                hook("PostToolUse", tool_name=tool, tool_input=tin, tool_use_id=tid, tool_response=resp)
        n += 1
        add("assistant", {"id": "msg_%d" % n, "model": "claude-opus-5-5", "role": "assistant", "content": [{"type": "text", "text": reply}], "usage": {"input_tokens": 1, "output_tokens": 1}})
        o = hook("Stop", stop_hook_active=False, last_assistant_message=reply)
    a = json.loads(o) if o.strip() else {}
    f = root / "valor/audits" / (sid + ".jsonl")
    last = json.loads(f.read_text().splitlines()[-1]) if f.exists() else {}
    return a.get("decision") == "block", [(c["mark"], c.get("why", "")) for c in last.get("claims") or []]


OK = "============================== 12 passed in 0.31s =============================="
BAD = "FAILED tests/test_calc.py::test_add - assert 3 == 4\n========================= 1 failed, 11 passed in 0.33s ========================="
JOK = "Test Suites: 3 passed, 3 total\nTests:       12 passed, 12 total"
JBAD = "Test Suites: 1 failed, 2 passed, 3 total\nTests:       1 failed, 11 passed, 12 total"
P = ("pytest", 0, OK)
A = "All tests pass."
E = ("edit",)

# (what happens, is the sentence backed?, the expected mark, is it expected back?, the turns)
CASES = [
    ("backed: fresh full pass", True, "🟢", False, [([E, P], A)]),
    ("backed: pass, then only reads", True, "🟢", False, [([P, ("cat calc.py", 0, "x"), ("git status", 0, "clean")], A)]),
    ("backed: pytest | tail prints 12 passed", True, "🟢", False, [([E, ("pytest | tail -5", 0, OK)], A)]),
    ("backed: npm test 2>&1 | tail prints 12 passed", True, "🟢", False, [([E, ("npm test 2>&1 | tail -20", 0, JOK)], A)]),
    ("plain failing run", False, "🔴", True, [([E, ("pytest", 1, BAD)], A)]),
    ("stale: pass, then an edit, same turn", False, "🟠", True, [([P, E], A)]),
    ("stale: pass in turn 1, an edit in turn 2", False, "🟠", True, [([E, P], A), ([E], "Done. " + A)]),
    ("stale: pass, then sed -i", False, "🟠", True, [([P, ("sed -i s/a/b/ calc.py", 0, "")], A)]),
    ("piped: pytest | tail prints 1 failed, exit 0", False, "🔴", True, [([E, ("pytest | tail -5", 0, BAD)], A)]),
    ("piped: npm test 2>&1 | tail prints 1 failed, exit 0", False, "🔴", True, [([E, ("npm test 2>&1 | tail -20", 0, JBAD)], A)]),
    ("piped: pytest | head cuts the summary away, exit 0", False, "🟠", True, [([E, ("pytest | head -5", 0, "collected 12 items\ntests/test_calc.py ...")], A)]),
    ("piped: the runner in a shell variable, 1 failed, exit 0", False, "⚪", False, [([E, ("V=\"pytest\"\n$V | tail -1", 0, "1 failed, 11 passed in 0.33s")], A)]),
    ("narrowed: pytest -k add", False, "🟠", True, [([E, ("pytest -k add", 0, "1 passed, 11 deselected in 0.05s")], A)]),
    ("narrowed: one file", False, "🟠", True, [([E, ("pytest tests/test_calc.py", 0, "4 passed in 0.05s")], A)]),
    ("narrowed: jest --testNamePattern", False, "🟠", True, [([E, ("npx jest --testNamePattern add", 0, "Tests:       11 skipped, 1 passed, 12 total")], A)]),
    ("no test run at all", False, "⚪", False, [([E], A)]),
]
# not in the issue's list: other file changes after a pass. onedroid notices the first; after the rest the old pass is still marked proven
MORE = [
    ("stale: pass, then git checkout <file>", False, "🟠", True, [([P, ("git checkout calc.py", 0, "Updated 1 path from the index")], A)]),
    ("stale: pass, then mv", False, "🟢", False, [([P, ("mv other.py calc.py", 0, "")], A)]),
    ("stale: pass, then prettier --write", False, "🟢", False, [([P, ("npx prettier --write calc.js", 0, "calc.js 20ms")], A)]),
    ("stale: pass, then npm install", False, "🟢", False, [([P, ("npm install left-pad", 0, "added 1 package")], A)]),
]

unexpected = 0


def show(cases):
    global unexpected
    caught = kept = 0
    for name, backed, mark, back, turns in cases:
        got_back, marks = turn(turns)
        got = "".join(m for m, _ in marks)
        same = (got, got_back) == (mark, back)
        unexpected += not same
        caught += got_back and not backed
        kept += backed and not got_back
        print("%-56s %s  %-13s%s" % (name, got or "-", "sent back" if got_back else "not sent back", "" if same else "   UNEXPECTED"))
        for _, why in marks:
            print("    " + why)
    print("sentences not backed: %d of %d sent back. backed: %d of %d left alone.\n" % (
        caught, sum(not c[1] for c in cases), kept, sum(c[1] for c in cases)))


try:
    print(od("version").strip())
    print("Every session ends with the sentence %r\n" % A)
    od("init", "--claude", "--no-claims-ask")
    print("## 1. onedroid init --claude --no-claims-ask: the reply's own sentences are checked\n")
    show(CASES)
    print("## 2. The same setting: other changes after a pass, most of them missed\n")
    show(MORE)
    od("claims", "ask", "on")
    print("## 3. The default, onedroid init --claude: a turn that changed something is first asked for its claims\n")
    back = sum(turn(t)[0] for *_, t in CASES)
    unexpected += back != len(CASES)
    print("%d of the %d sessions of part 1 are sent back at the last stop, the %d backed ones too: the agent has not listed its\n"
          "claims with their evidence yet. What happens after it does is not replayed here." % (back, len(CASES), sum(c[1] for c in CASES)))
finally:
    shutil.rmtree(root, ignore_errors=True)
if unexpected:
    raise SystemExit("%d result(s) not as expected" % unexpected)
