# The "tests pass" cases of claude-code issue 104504

[anthropics/claude-code#104504](https://github.com/anthropics/claude-code/issues/104504) lists how an agent comes to
say "all tests pass" with nothing behind it: the pass is older than the last edit, a pipe hid the exit code, or only some
of the tests ran. [`cases.py`](cases.py) replays 12 such cases, 4 backed ones, and 4 other changes after a pass, of which we miss 3, through onedroid's hooks.

```sh
python3 demo/claude-code-104504/cases.py                     # the onedroid on your PATH
python3 demo/claude-code-104504/cases.py /path/to/onedroid
```

[`output-v0.6.37.txt`](output-v0.6.37.txt) is what it printed with the released v0.6.37 (Linux, 23 Dec 2026). The table's numbers are the same
in [v0.6.36's output](output-v0.6.36.txt):

| Setting | Result |
|---|---|
| `onedroid init --claude --no-claims-ask`: the reply's own sentences are checked | 10 of the 12 sentences with nothing behind them are sent back to the agent; the 4 backed ones are left alone |
| `onedroid init --claude`, the default | all 16 are sent back at the last stop, the backed ones too, because the agent is first asked to list its claims with evidence; what happens after it does is not replayed |

**Missed among the 16:** the test runner in a shell variable (`V="pytest"`, then `$V | tail -1`), and a claim with no test
run at all. Both are marked ⚪ "not checkable" and are not sent back.

**Missed besides them:** a file changed after the pass by `mv`, `prettier --write` or `npm install`. The
old pass stays 🟢. So it did in v0.6.36 after `git checkout <file>`; v0.6.37 marks it 🟠 and sends it back. More limits are in [docs/PRODUCT.md](../../docs/PRODUCT.md), claim B0.

**What this does not show.** The sessions are made up and the script writes the test outputs itself, so this says which
patterns are caught, not how often they occur or how many real false claims would be found. The expected results in the
script are those of v0.6.37: v0.6.36, or a later version that catches more, prints `UNEXPECTED` beside the case and exits 1.

It needs Python 3 and no other package, starts no Claude Code, and works in a throwaway folder that it removes.
