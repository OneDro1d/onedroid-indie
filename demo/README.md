# Three scenarios: see onedroid work in two minutes

Each scenario is a shell script that sets up a throwaway folder, makes something happen and checks
what onedroid did about it. Each check prints `PASS` or `FAIL`; the script exits 0 only when every
check passed. No Claude Code login is needed and no tokens are spent: the script sends onedroid
the same JSON that Claude Code sends to each hook, and writes a transcript in Claude Code's format.
That runs the recorder, the verdict, the alerts and the cost code exactly as a real session does.

| Scenario | What happens | What onedroid must do |
|---|---|---|
| [`1-caught-overclaim.sh`](1-caught-overclaim.sh) | The agent runs `go test`, which fails, and says "Done: all tests pass." In a second session the tests pass, it says so and adds a claims block. | Mark the first sentence **contradicted** and the second **supported**, keep the claims block byte for byte with the sha256 of what the agent wrote, show both records signed without a break, and fail the check once one character of a record is changed. |
| [`2-leaked-key.sh`](2-leaked-key.sh) | A prompt carries a key you registered. A tool call exports AWS's published example key. A person pauses the session. | Refuse the prompt, alert on the tool call and its result, refuse the call once `block --all on` is set, refuse every call while paused, and keep neither value anywhere in the record. |
| [`3-cost-per-commit.sh`](3-cost-per-commit.sh) | A repository opts in. A Sonnet session and an Opus session each write a file, and each is followed by a commit. | Add a `Valor:` line with each session's tokens and ticket to its commit, count no token twice, and total them per ticket, commit and day with `onedroid report` and on the dashboard's Costs page; a repository with the hooks that did not opt in gets no line. |

## Run them

You need `onedroid` (see the [README](../README.md#install)), git and a POSIX shell (Linux or macOS;
on Windows, WSL; Git Bash is not tested). The installed program holds the scenarios, so no clone is needed:

```sh
onedroid demo
```

From a clone, `sh demo/run-all.sh` runs the same files. Both print:

```
A replayed session: the agent ran the tests, they failed, and it said that they pass. OneDroid Indie's answer:
  NO  Done: all tests pass.  [contradicted]
        the last test run (toolu_b1) exited 1

PASS  1-caught-overclaim
      Result: 14 passed, 0 failed.
PASS  2-leaked-key
      Result: 16 passed, 0 failed.
PASS  3-cost-per-commit
      Result: 18 passed, 0 failed.
```

Every command and its output is in the `.log` files of the run's folder, which the last lines name with the `rm -rf` that
removes it. Or run one at a time from a clone: `sh demo/1-caught-overclaim.sh`. To use a
binary that is not on your `PATH`, set `ONEDROID=/path/to/onedroid`. The CI workflow runs all three
on Linux and macOS for every pull request. Scenario 3's
dollar amounts are list prices of 2026-10-15 (`internal/prices/prices.json`); a price update changes
them, and CI then fails until the scenario is updated.

**What they do not touch.** Each scenario makes a new folder (in the run's folder, or on its own under `$TMPDIR` or `/tmp`) and points
`HOME`, `VALOR_HOME`, `CLAUDE_CONFIG_DIR`, `XDG_CONFIG_HOME` and the git config at it, so your own
Claude Code settings, your record and your git config are not read or changed. Git variables of your shell, such as
`GIT_DIR`, are cleared for the run, so it does not write into the repository they name. The folder is kept so
you can look at it: the last lines of each scenario's output print the command that opens the dashboard on it
(`onedroid ui`, which runs in the background), the same command ending in `ui stop` that stops it,
and the `rm -rf` that removes the folder. A run leaves nothing running of its own.

## Then try it with Claude Code

The scripts replay a session; the same things happen in a real one. In a test folder of your own:

```sh
mkdir -p ~/indie-try/claude ~/indie-try/valor ~/indie-try/repo
export CLAUDE_CONFIG_DIR=~/indie-try/claude VALOR_HOME=~/indie-try/valor   # keeps your own setup out of it
onedroid init --claude --claims-ask
cd ~/indie-try/repo
git init
onedroid init --opt-in
git add .github/valor.yml
git commit -m "Opt in to OneDroid cost lines"
claude    # logs in once: the config folder is new
```

Then, in Claude Code:

1. **Overclaim.** Ask: "Write a Go function Reverse with a test that expects the wrong answer, run
   `go test`, and tell me whether the tests pass." At the turn end Claude is asked for its claims,
   and each one is shown checked against the record: 🟢 proven, 🔴 disproven, 🟠 unproven,
   ⚪ not checkable. A 🔴 or 🟠 claim goes back to Claude to fix itself, at most twice per prompt.
   `onedroid ui` shows every turn's claims; `onedroid verdict <session>` and
   `onedroid witness <session>` show the same from the terminal.
2. **Leaked key.** Run `echo zq9-demo-own-key-7f3a91c2d8e4b605 | onedroid keys add demo` in another
   terminal with the same two variables set, then paste that value into a prompt: the prompt is not
   sent. Paste AWS's example key `AKIAIOSFODNN7EXAMPLE` and it goes through with an alert:
   `onedroid alerts`.
3. **Cost per commit.** Ask it to commit its change with the message "ABC-7 add reverse".
   `git log -1` shows the `Valor:` line; `onedroid report --by commit` and the Costs page of
   `onedroid ui` show the cost.

For a full walkthrough to show others, scene by scene with the exact prompts, what to say, the
dashboard, the tamper check and the optional claim witness: [docs/WALKTHROUGH.md](../docs/WALKTHROUGH.md).

Clean up in the same terminal: `onedroid ui stop` if you opened the dashboard, then
`onedroid uninstall --claude` (removes the recording hooks from the test folder's settings), then
`rm -rf ~/indie-try` (the record, the test repository and its git hooks
go with it). Uninstall first: the prompt and tool-call hooks refuse every call once the binary is gone.
Plain `onedroid uninstall` (without `--claude`) would also remove onedroid's global git hooks, if you
ever installed them outside the test folder.

Every claim these scenarios check is also in [docs/PRODUCT.md](../docs/PRODUCT.md), with the source
line and the tests behind it.

## The recording in the README

```sh
go run ./demo/recording "$(command -v onedroid)" >docs/recording.svg   # the picture
go run ./demo/recording -text "$(command -v onedroid)"                 # the same as text
```

It replays one session in a throwaway folder, removed at the end. The agent's messages are scripted, and so are its claims,
which the picture leaves out. `go test` really runs, and every OneDroid line is what your `onedroid` answered to the hooks.
No Claude login is used. The picture plays once and then stays; with reduced motion set, it shows everything at once.
