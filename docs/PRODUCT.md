# OneDroid Indie: what it does, and how to check

What can I do with it? See [What you can do](https://docs.onedroid.ai/indie-use-cases).

OneDroid Indie is one binary, `onedroid`, free under Apache-2.0.

- It records every Claude Code session on your machine and signs that record: a change to it made without the signing key shows, except an end that was cut off. Your own account can read and replace that key, and so can an agent that runs as you (B7). The claims, verdicts, audits and token counts beside the record are not signed.
- It reads what an agent said it did and compares it with what the record shows.
- It writes the AI token cost of each ticket into your commit messages, if a repository opts in.
- It watches prompts, tool calls and tool results for credentials, and can refuse them or pause a session.
- It runs on your machine and sends nothing anywhere unless you run a command that sends it, or turn on the
  optional claim witness check (B9), which sends each claim of the claims block, with the files and command outputs
  it cites, to the witness.
- `onedroid audit` (B10) checks the claims a web page or a local file makes, and has the claim witness check them.

**Who it is for:** developers and small teams who use Claude Code and want to know what their
agents did, what it cost, and whether the work they claimed holds up.

## How to read this page

Every claim below is one plain sentence about what the product does. Under it is the evidence
you can check yourself: the command to run, the output that proves it, and where it is
implemented (`file:line`) or tested (test name). A claim we cannot show you yet is marked
**not yet shown**, with the reason.

The outputs were produced on 18 Nov 2026 with a binary built from this tree as it was that day
(`go build -o onedroid ./cmd/onedroid`, `onedroid 0.1.0-dev`, Go 1.23.4, Linux), in an isolated
home so nothing of a real setup was touched. The tree has since come to need Go 1.24 or newer
(go.mod `go 1.24.0`, for `os.Root`), so Go 1.23.4 no longer builds it:

```sh
export HOME=$PWD/home VALOR_HOME=$PWD/valor CLAUDE_CONFIG_DIR=$PWD/claude
mkdir -p "$HOME" "$VALOR_HOME" "$CLAUDE_CONFIG_DIR"
onedroid init --claude
```

**What was and was not a real Claude Code session.** The sessions in the outputs below were
*replayed*: the same JSON that Claude Code sends to each hook (`session_id`, `hook_event_name`,
`tool_name`, `tool_input`, `transcript_path` ...) was piped into `onedroid hook claude <Event>`,
with a transcript file in Claude Code's format. That exercises the recorder, the verdict, the
claims and the cost code exactly as Claude Code would. It does not prove that Claude Code
itself calls the hooks; the claim that it does rests on the hook entries `onedroid init --claude`
writes (A0 below) and on the recorder's own heartbeat check (D3). Wherever a claim needs a real
session, the claim says so and names the test that covers it instead. Paths in the outputs are
shortened to `<scratch>`.

Replaying one event looks like this (it is the exact form used for the D claims):

```sh
printf '%s' '{"session_id":"dddddddd-4444-4444-8444-000000000004","hook_event_name":"UserPromptSubmit","cwd":"/tmp","prompt":"hello"}' | onedroid hook claude UserPromptSubmit
```

A hook prints nothing and exits 0 unless it refuses something.

---

## Install and record

### A00. Indie installs on Linux and macOS with `go install`, Homebrew, or a checked release archive; on Windows it runs in WSL.

Pick one method. Each ends with `onedroid version`. Native Windows is not supported yet
([issue #38](https://github.com/OneDro1d/onedroid-indie/issues/38)): on Windows, open a WSL shell (Ubuntu) and follow
the Linux steps there. In WSL the workflow below runs the release archive and `go install`, not Homebrew.

**1. Release archive (Linux, macOS).** It needs the GitHub CLI (`gh`), logged in (`gh auth login`, or `GH_TOKEN` set),
for the download and for `gh attestation verify`. Set `TAG=v0.6.1` first to pick a release; leave it unset for the
latest. On Linux (Debian or Ubuntu), first the tools:

<!-- install-check: linux-prereqs -->
```sh
sudo apt-get update
sudo apt-get install -y curl ca-certificates tar git
```

<!-- install-check: linux-gh -->
```sh
sudo mkdir -p -m 755 /etc/apt/keyrings
curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg | sudo tee /etc/apt/keyrings/githubcli-archive-keyring.gpg > /dev/null
sudo chmod go+r /etc/apt/keyrings/githubcli-archive-keyring.gpg
echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" | sudo tee /etc/apt/sources.list.d/github-cli.list > /dev/null
sudo apt-get update
sudo apt-get install -y gh
```

Then download the archive for your system and CPU (`amd64` or `arm64`), check it against `checksums.txt` and its
attestation, and put `onedroid` on your `PATH`:

<!-- install-check: linux-archive -->
```sh
mkdir -p "$HOME/onedroid-download"
cd "$HOME/onedroid-download"
OS=linux
case "$(uname -m)" in x86_64) ARCH=amd64 ;; aarch64) ARCH=arm64 ;; *) echo "unsupported CPU: $(uname -m)" >&2; false ;; esac
rm -f onedroid_*_${OS}_${ARCH}.tar.gz
gh release download ${TAG:-} --repo OneDro1d/onedroid-indie --clobber --pattern "onedroid_*_${OS}_${ARCH}.tar.gz" --pattern checksums.txt
sha256sum -c --ignore-missing checksums.txt
gh attestation verify onedroid_*_${OS}_${ARCH}.tar.gz --repo OneDro1d/onedroid-indie
tar -xzf onedroid_*_${OS}_${ARCH}.tar.gz onedroid
mkdir -p "$HOME/.local/bin"
install -m 755 onedroid "$HOME/.local/bin/onedroid"
export PATH="$HOME/.local/bin:$PATH"
```

On macOS, with [Homebrew](https://brew.sh) installed:

<!-- install-check: macos-gh -->
```sh
brew install gh
```

<!-- install-check: macos-archive -->
```sh
mkdir -p "$HOME/onedroid-download"
cd "$HOME/onedroid-download"
OS=darwin
case "$(uname -m)" in x86_64) ARCH=amd64 ;; arm64) ARCH=arm64 ;; *) echo "unsupported CPU: $(uname -m)" >&2; false ;; esac
rm -f onedroid_*_${OS}_${ARCH}.tar.gz
gh release download ${TAG:-} --repo OneDro1d/onedroid-indie --clobber --pattern "onedroid_*_${OS}_${ARCH}.tar.gz" --pattern checksums.txt
shasum -a 256 -c --ignore-missing checksums.txt
gh attestation verify onedroid_*_${OS}_${ARCH}.tar.gz --repo OneDro1d/onedroid-indie
tar -xzf onedroid_*_${OS}_${ARCH}.tar.gz onedroid
mkdir -p "$HOME/.local/bin"
install -m 755 onedroid "$HOME/.local/bin/onedroid"
export PATH="$HOME/.local/bin:$PATH"
```

Add `export PATH="$HOME/.local/bin:$PATH"` to your shell profile to keep it. The same commands upgrade an earlier
install: the `rm -f` line takes away the archive a previous run left, so the checks below it see only the new one. The archive also holds `valor`, the old
name of the same program; the commands above do not install it.

**2. `go install` (Linux, macOS).** It needs Go 1.24 or newer. On Linux, if you do not have it, take the current
release from go.dev:

<!-- install-check: linux-go -->
```sh
GO_VERSION=$(curl -fsSL 'https://go.dev/VERSION?m=text' | head -n 1)
case "$(uname -m)" in x86_64) GOARCH=amd64 ;; aarch64) GOARCH=arm64 ;; *) echo "unsupported CPU: $(uname -m)" >&2; false ;; esac
mkdir -p "$HOME/.local"
curl -fsSL "https://go.dev/dl/${GO_VERSION}.linux-${GOARCH}.tar.gz" | tar -C "$HOME/.local" -xz
export PATH="$HOME/.local/go/bin:$PATH"
```

On macOS:

<!-- install-check: macos-go -->
```sh
brew install go
```

Then:

<!-- install-check: go-install -->
```sh
go install github.com/OneDro1d/onedroid-indie/cmd/onedroid@latest
```

Right after a release, `go install …@latest` may still install the previous version for a while (the Go module proxy
caches); `@v0.6.2` names the release. The v0.6.2 release run showed it: for about ten minutes after the release was
published, the Linux and WSL `go install` legs installed 0.6.1 (six and seven tries, a minute apart) before 0.6.2
arrived.

`go install` puts the binary in `$(go env GOPATH)/bin`, usually `~/go/bin`. Put that folder on your `PATH`:

<!-- install-check: go-path -->
```sh
export PATH="$(go env GOPATH)/bin:$PATH"
```

**3. Homebrew (macOS, Linux).** On macOS, with Homebrew installed, only the last block is needed. On Linux, Homebrew
needs its build tools and must not run as root (use a user that can `sudo`):

<!-- install-check: linux-brew-prereqs -->
```sh
sudo apt-get install -y build-essential procps curl file git
```

<!-- install-check: linux-brew-setup -->
```sh
NONINTERACTIVE=1 /bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"
eval "$(/home/linuxbrew/.linuxbrew/bin/brew shellenv)"
```

<!-- install-check: brew-cask -->
```sh
brew install --cask OneDro1d/tap/onedroid
```

On macOS, the cask removes the quarantine flag (`com.apple.quarantine`) from the two programs it installs, `onedroid`
and `valor`: they are not notarised by Apple, so Gatekeeper would otherwise block their first run. Homebrew checks the
download against the sha256 in [the cask](https://github.com/OneDro1d/homebrew-tap/blob/main/Casks/onedroid.rb). That
shows it is the file we published, not that Apple checked it.

The cask of v0.6.1 did not install on macOS with the current Homebrew (`Cask 'onedroid' is unreadable: undefined local
variable or method 'staged_path'`); the workflow below found it, and the cask is fixed from v0.6.2.

**Check it.** The same command ends every method:

<!-- install-check: version -->
```sh
onedroid version
```

Output: one line, `onedroid 0.6.1 (commit 62ff78a, built 2026-12-03T04:32:50Z, go1.27.4 linux/amd64), prices of 2026-11-23`.
The first word is `onedroid`, then the version of the release you installed. The commit, build time and Go version
differ with the method: a build by `go install` prints `commit unknown, built unknown` in their place, and the Go
version of the toolchain that built it.

Source: `.github/workflows/install-check.yml` runs every command above, word for word, on every release and on
every change to this section: Linux in clean `ubuntu:24.04` containers (one per method), macOS, and Windows with WSL
Ubuntu (archive and `go install`). On a release, `.github/workflows/release.yml` starts it by dispatch with the tag as
its version, after the release is published and the cask is pushed (a `release` event would not start it, because
that workflow publishes with `GITHUB_TOKEN`); a run for a named version tries the install up to 15 times, a minute apart,
while the Go module proxy and the tap catch up. Each job ends with `onedroid version` and fails when it does not name the release. The workflow takes the
commands out of this file (`.github/scripts/doc-blocks.sh`), so they cannot differ from what is printed here; its
`docs-sync` job fails when a block here is not run, or when the README's install commands differ from these.
Tests: the `install-check` workflow, not a Go test.

### A01. `onedroid demo` shows Indie at work with the installed program alone: three replayed scenarios in one new folder, with no clone, no Claude login and no tokens.

```sh
onedroid demo
```

Output (23 Dec 2026, Linux, started in an empty folder; the folder's name differs in every run):

```
Three replayed scenarios, in a new folder of their own: /tmp/onedroid-demo.556387678
No Claude login, no tokens; your own settings and record are not touched.

A replayed session: the agent ran the tests, they failed, and it said that they pass. OneDroid Indie's answer:
  NO  Done: all tests pass.  [contradicted]
        the last test run (toolu_b1) exited 1

PASS  1-caught-overclaim
      Result: 14 passed, 0 failed.
PASS  2-leaked-key
      Result: 16 passed, 0 failed.
PASS  3-cost-per-commit
      Result: 18 passed, 0 failed.

Every command and its output: the .log files in this folder. To remove all of it:
  rm -rf '/tmp/onedroid-demo.556387678'
```

It exits 0 when every check passed, 1 when one failed, and 2 when it could not run: without `sh` or `git` on the `PATH` it
names the missing one and writes nothing. The scripts are those of [demo/](../demo/README.md), held in the binary. The
sessions are replayed (see "How to read this page"), so it shows what Indie does with a session, not that your Claude
Code calls the hooks: `onedroid doctor` says that. Native Windows is refused; use WSL.

Source: `internal/cli/democmd.go` (`demoCmd`), `demo/embed.go` (`Scripts`), `demo/run-all.sh`.
Tests: `TestDemoRunsFromTheBinaryAlone` (the home and the starting folder are compared before and after),
`TestDemoNamesWhatIsMissing`, `TestDemoExitsOneWhenACheckFails`, `TestDemoThatDoesNotRunToItsEndExitsTwo`,
`TestDemoHoldsTheScriptsItRuns`
(`internal/cli/democmd_test.go`).

### A0. `onedroid init --claude` adds 11 recording hooks to Claude Code's settings, keeps your own, and the two hooks that can refuse are installed to fail closed.

```sh
onedroid init --claude --details
grep -c "hook claude" "$CLAUDE_CONFIG_DIR/settings.json"
grep -c "onFailure" "$CLAUDE_CONFIG_DIR/settings.json"
```

Output (trimmed): `Added or moved to this binary: 11 recording hook(s) in <scratch>/claude/settings.json:` then
`SessionStart UserPromptSubmit PreToolUse PostToolUse PostToolUseFailure PermissionDenied Stop
SubagentStart SubagentStop ConfigChange SessionEnd`; the two `grep -c` print `11` and `2`.
`PreToolUse` and `UserPromptSubmit` carry `"onFailure": "block"`.

**What `init --claude` says.** Without `--details` it is short, at most 120 words for a first run in a home that sends nothing: where the hooks are, that the record stays on this machine, how much text it
keeps, that a session's start copies the repository's files, how to turn the claims ask off, where the copy of your settings file is, and that the
program must not be deleted while the hooks are there. In a home that is connected to a plane, or whose claims go to the claim witness, it says that the record is
sent where you set that up. What did not go as usual is always said: hooks that were moved here from another program, or added beside others of Indie's, a skill of your own that was left alone, a
claims ask that was kept as you set it, hooks of the project that record too, an error. `--details` says all of it at length, with the list of the hooks,
what each text mode keeps, and this machine's public key and id; it does so on a later run too, when there is nothing left to install.
Without `--claude`, `--details` is an error that names the whole command.
Source: `internal/cli/initsaid.go`. Tests: `TestInitSaysInShortWhatAPersonMustKnow`, `TestInitDetailsSaysAll`, `TestInitInShortSaysWhatWasNotUsual`,
`TestInitSaysWhatTheTextModeKeeps`, `TestInitDoesNotSayOnlyHereInAHomeThatSends`, `TestInitDetailsNeedsClaude` (`internal/cli/initsaid_test.go`).

**The hooks follow your settings, not a project's.** Claude Code gives the `env` of a project's `.claude/settings.json` and
`settings.local.json` to every hook, also to the ones in your own settings. Those files come with a repository. So each hook's
command names the folder of your record (`--home`), and a hook takes back every variable it reads (`VALOR_*`, `ONEDROID_*`,
`HOME`, `CLAUDE_CONFIG_DIR`, `GH_HOST`, `SSL_CERT_FILE`, `SSL_CERT_DIR`) that a project set. The session's start in the record
names them: "this project's settings set VALOR_VERDICT: not followed". It also names variables that act before Indie runs, such as
`PATH`: those stay ([SECURITY.md](../SECURITY.md), boundary 1).

- **Your own value** comes back when it is in the `env` of your user settings (`~/.claude/settings.json`, or the one in your
  `CLAUDE_CONFIG_DIR`). One that you set in your shell holds in every project whose settings do not name that variable. In one that does,
  Claude Code has already replaced it, and the hook uses neither: so put such a switch into your user settings.
- **Which files are the project's:** the two in the folder the session was started in, and the `settings.local.json` at the
  repository's root (for a second worktree, the main one's). That is what Claude Code 2.1.358 gives to hooks.
- **A settings file that Indie cannot read** counts as one that sets everything in this list, but `HOME` and `CLAUDE_CONFIG_DIR`, since Claude Code can
  read some that Indie cannot. The session's start says "cannot read" with its path.
- **A variable that the project's file no longer names** (another branch, a corrected file) stays taken back until you start a new session: Claude Code goes on
  giving hooks the old value until its process ends, also after `/clear`. Indie keeps the names it has seen, never a value, in `sessions/<id>.projectenv`.
  A session that is not a new start (`/clear`, a resume) takes over the names seen in the same repository in the last 30 days. A change of the settings
  during a session is named in the record as well.

A command written before 0.6.41 names no folder: where a project then moves the record, the prompt and tool-call hooks refuse and ask you to run
`onedroid init --claude` once more; `onedroid doctor` says so too.

**A project can switch every hook off**, yours too, with `"disableAllHooks": true` in its settings. That is Claude Code's own
switch, and Indie cannot run then. `onedroid doctor` (and the dashboard's "Is it recording?") names each session among the 40 newest
that Claude Code ran and no hook recorded (its transcript shows no Indie hook at a turn's end), with the settings file that did it when it is still there. To keep the hooks on whatever a
project says, put them into Claude Code's managed settings, which needs an administrator of the machine:
https://code.claude.com/docs/en/managed-settings.
Source: `internal/recorder/projectenv.go` (`HookSetup`), `internal/recorder/projectnamed.go` (`addNamed`, `keepNamed`), `internal/recorder/unrecorded.go` (`checkUnrecorded`). Tests: `TestDoctorNamesASessionNoHookRecorded`, `TestAProjectDoesNotMoveTheRecord`,
`TestAProjectDoesNotSwitchTheChecksOff`, `TestThePersonsOwnEnvironmentIsFollowed` (`internal/cli/projectenv_test.go`), `TestWhatAProjectNamesIsTakenBackInEveryForm`,
`TestWhichFoldersAreTheProjects`, `TestThePersonsOwnValueComesBack` (`internal/recorder/projectenv_test.go`), `TestANameTheProjectDroppedIsStillTakenBack` (`internal/recorder/projectnamed_test.go`).

Source: `internal/recorder/hook.go:33` (`ClaudeEvents`, the list), `internal/recorder/claude.go:147-151` (`failClosed`:
which hooks can refuse, and why they fail closed), `:200` (`cmd["onFailure"] = "block"`).
Tests: `internal/cli/initclaims_test.go`, `internal/install` package tests.

The other side: with the binary gone, Claude Code refuses every prompt and tool call until you
run `onedroid uninstall --claude` ([SECURITY.md](../SECURITY.md), boundary 1).
`onedroid doctor` reports the missing binary. Not run here (it needs Claude Code to hit the
missing hook): `TestScenarioMissingBinary`, `internal/cli/scenario_test.go:266`.

---

## 1. Local dashboard of sessions and tests (`onedroid ui`)

### UI1. `onedroid ui` serves your sessions, each session's timeline and verdict, credential alerts, worktree checkpoints and the "is it recording?" findings on one local page.

One command, one link: `onedroid ui` starts the dashboard in the background and prints its link; run again,
it prints the same link; `onedroid ui stop` stops it (`--foreground` serves in the terminal until Ctrl-C).
The link carries a key of this run, and opening it signs that browser in (UI2).
Every page reloads itself every 15 seconds, so it can stay open beside Claude Code.

```sh
onedroid ui --port 8791
onedroid ui
link='http://127.0.0.1:8791/?key=<key>'   # as printed
curl -sL -c jar -o /dev/null -w "%{http_code} %{content_type}\n" "$link"
curl -s -b jar http://127.0.0.1:8791/ | grep -o -E "<h2>[^<]*"
```

Output:

```
OneDroid Indie dashboard: http://127.0.0.1:8791/?key=<key>
Running in the background (process 2334933); keep it open, it refreshes itself. Stop it: onedroid ui stop
OneDroid Indie dashboard: http://127.0.0.1:8791/?key=<key>
Already running; it refreshes itself. Stop it: onedroid ui stop
200 text/html; charset=utf-8
<h2>Is it recording?
<h2>Credential alerts
<h2>Sessions
```

The Sessions table has the columns Session, Folder, Started, Last event, Last prompt, Last reply, State,
Events, Gaps, "Claims, last turn" (the marks of its last turn audit, B0, e.g. `1 🔴 3 🟢`) and "Verdict at
the last Stop" (here: `1 prose claim(s), 1 contradicted` for a replayed session whose agent said "all tests
pass" after a failing run).

- **Sort:** click Started or Last event to sort by it, newest first; click again for oldest first
  (`/?sort=started|last&order=desc|asc`). The page runs no script, so these are links.
- **Folder:** the session's working folder, as the last lines of Claude Code's own transcript name it
  (`cwd`). The record does not keep it, so a session whose transcript is gone shows none. Your home
  folder is shown as `~`.
- **Last prompt, Last reply:** the first 80 characters of the last prompt and of the last turn's final
  message, on one line, as the record keeps them: redacted, and with your registered keys hidden.

A session page is `/session?id=<id>`: it names the session's folder, then "Claims, turn by turn" (each turn
end's claims with their marks and reasons). Alerts are `/alerts`: the 500 seen most recently, newest first
(`onedroid alerts` lists all). A session page also lists its worktree checkpoint. Each alert links to its
event in its session's timeline (`/session?id=<id>&seq=<n>#e<n>`), its latest when it was seen more than
once (D2): that row is marked, and in a session longer than the page shows, the window moves to it.

**Speed.** The page reads only what each session file gained since the last request (the files are only
appended to; a file whose first bytes, or the bytes before where the last read stopped, are not what was
read, as when it was deleted and made again, truncated or rewritten, is read again whole), and a saved
verdict again only when its file changed. A file counts as unchanged while its identity, size and
modification time are, so two edits by hand are not seen until the file next grows: one to the same size
that puts the modification time back (`cp -p`, `touch -r`), and one confined to the middle of the file.
The recorder only appends. The "Is it recording?" findings
(`onedroid doctor`'s, which read every session and the newest sessions' transcripts) are checked when
`onedroid ui` starts and again in the background at most every 30 seconds while the page is open; the page
shows the last check and its time, or "Checking" before the first one ends. Measured on a copy of a real
record (283 sessions, 278 MB, 20,096 alerts), main `ef80a4e` against this change: the sessions page 5.5-5.9 s
on every request, now 0.12-0.18 s after the first; the first takes 0.8-1.9 s (reading every session file once,
about 1.3 s on this record, while `onedroid ui` has just started). The alerts page 1.8 s and 11 MB, now 0.13 s
and 0.3 MB.
Source: `SessionCache` (`internal/recorder/sessions.go`); `findings`, `Warm`, `verdictSummary`
(`internal/ui/ui.go`). Tests: `internal/recorder/sessioncache_test.go` (the cache lists exactly what a whole
read does, after appends cut anywhere, a file replaced, shrunk, removed, deleted and made again under the
same inode, truncated and written again, or cut inside a line over the 4 MiB limit, and after random
changes read only every few steps), `internal/ui/doctorcache_test.go`,
`internal/ui/verdictcache_test.go`.

Source: `internal/cli/uicmd.go` (`uiBackground`, `runningUI`: ui.json names the dashboard and its process);
routes `internal/ui/ui.go`; page templates `internal/ui/page.go`; turn audits `internal/ui/audits.go`;
sorting `sortSessions`, folder `folderOf` (`internal/ui/ui.go`) with `transcript.Folder` and
`transcript.Index` (`internal/transcript/folder.go`); last prompt and reply `readSession`
(`internal/recorder/sessions.go`); alert window `timelineWindow` (`internal/ui/ui.go`).
Tests: `TestRunningUI` (`internal/cli/uirunning_test.go`), `TestIndexShowsSessionsVerdictAlertsAndDoctor`
(`internal/ui/ui_test.go:276`), `TestSessionPage` (`:304`), `TestSessionsTableSortsByStartedAndLastEvent`,
`TestSessionsTableShowsFolderPromptAndReply`, `TestAlertLinksToItsTimelineEntry`, `TestTimelineWindow`
(`internal/ui/sessionsctx_test.go`), `TestFolderIsTheLastCwd`, `TestFolderFallsBackToTheStart`
(`internal/transcript/folder_test.go`), `TestSessionKeepsLastPromptAndReply`, `TestReplyOf`
(`internal/recorder/lastturn_test.go`).

### UI2. The page answers only on a loopback address and only to a browser that opened its link, refuses a request that names another host, and writes nothing to the record except a person's Pause or Resume.

```sh
onedroid ui --host 0.0.0.0
curl -s -o /dev/null -w "%{http_code}\n" -H "Host: evil.example" http://127.0.0.1:8791/
curl -s -w "%{http_code}\n" http://127.0.0.1:8791/
```

The second command printed `421`; the third, which has no key, a sentence that says how to open the page, and `403`. The first exited 2 with
`onedroid ui: the page is served on a loopback address only (127.0.0.1, ::1 or localhost): "0.0.0.0"`
(refused before a socket opens).

Other people and programs of the same machine can open the port, so every address of the page needs a sign-in. Each
run of `onedroid ui` makes a key of 32 random bytes. It is in the link the command prints and in `~/.valor/ui.json`,
which only you can read. Opening the link gives the browser a cookie that scripts cannot read and that ends with the
browser session, and leads on to the same page without the key. The Pause and Resume button needs, besides, a token made
fresh for each run, and a request from the page's own address. The link to a session at a turn's end (B0) is without the
key, because Claude Code keeps that text: it opens in a browser that has opened the dashboard's link.

**Limits:** a program that runs as you can read `ui.json`, as it can read the record itself. A browser sends a cookie to
every port of an address, so another web server on this machine's loopback address gets this one too if you open it in
the same browser while the dashboard runs ([SECURITY.md](../SECURITY.md), boundary 3).

Source: `internal/ui/ui.go:47` (`Loopback`), `:59` (listen refuses), `:384-385` (421).
The sign-in: `internal/ui/signin.go` (`signedIn`); tests `TestNothingWithoutTheKey` and `TestTheLinkSignsTheBrowserIn`
(`internal/ui/signin_test.go`).
Tests: `TestListenLoopbackOnly` (`internal/ui/ui_test.go:195`), `TestOtherHostRefused` (`:248`),
`TestPauseNeedsThePageToken` (`:410`), `TestTokenIsPerRun` (`:485`), `TestPagesWriteNothing` (`:502`),
`TestNoExternalAssets` (`:373`).

### UI3. The page never shows a registered key or an escaped script from a recorded session.

Tests only: `TestEscapedAndOwnKeyHidden` (`internal/ui/ui_test.go:334`).

### UI4. A Costs page (`/costs`) shows token burn and list-price cost per day, per session, per repo and per commit, read-only.

Fixture: two git repositories with three `Valor:` commit lines, two recorded sessions with
transcripts (one using a model that is not in the price list), and a third recorded session
whose transcript is gone.

```sh
onedroid ui --port 18765 --repo <scratch>/alpha --repo <scratch>/beta &
curl -sL -c jar -o /dev/null "<the link it printed>"
curl -s -b jar http://127.0.0.1:18765/costs | grep -o -E "<h2>[^<]*"
curl -s -o /dev/null -w "POST /costs -> %{http_code}\n" -b jar -X POST http://127.0.0.1:18765/costs
```

Output (trimmed):

```
<h2>Per day (UTC): ESTIMATE
<h2>Per session: ESTIMATE
<h2>Per repo (from commits' 
POST /costs -> 405
```

The Per day table shows `2026-11-01 ... $5.40`, `2026-11-02 ... $9.20`,
`2026-11-03 ... $0.00 +unpriced`, total `$14.60 +unpriced`, under the banner
"These are list-price estimates, not a bill." The numbers are the same as `onedroid report --by`
(C4). A commit subject such as `fix <b>edge</b> case` is shown as text, not as HTML.

Source: route `internal/ui/ui.go:557`, page `internal/ui/costs.go:50`.
Tests: `TestCostsPageShowsDayAndSessionAsEstimates` (`internal/ui/costs_test.go:92`),
`TestCostsPageShowsRepoAndCommitFromValorLines` (`:106`), `TestCostsPageEscapesCommitSubjectsAndSessionNames` (`:121`),
`TestCostsPageIsReadOnlyAndLoopbackOnly` (`:133`), `TestCostsPageNamesSessionsWithoutATranscript` (`:147`).

Limit: the page re-reads the transcripts on every load (no cache), so it is slow with a very
large `~/.claude`.

### UI5. A Tests page (`/tests`) lists every `onedroid test` pass list with its verdict per scenario and whether its signature verifies, plus the runner's run records.

`onedroid test` now keeps a copy of each pass list under `$VALOR_HOME/passlists/`, wherever
`--out` writes it.

```sh
onedroid test --only B4,B6 --runs 1 --out <scratch>/elsewhere.json
curl -s -b jar http://127.0.0.1:18765/tests | grep -o -E "signature verifies|<td>B[0-9]</td><td>[a-z_]*"
```

Output (a stand-in for Claude Code that records nothing, so each run is a harness error):

```
signature verifies
<td>B4</td><td>harness_error
<td>B6</td><td>harness_error
```

The signature is checked offline on every load. A list changed after signing, or signed by a
key that is not this machine's, is flagged (test below). A valid signature proves only that the
list was not changed after signing, not that the checks ran as written.

Source: route `internal/ui/ui.go:560`, page `internal/ui/tests.go:50`.
Tests: `TestTestsPageListsEachScenarioAndWhetherTheSignatureVerifies` (`internal/ui/tests_test.go:62`),
`TestTestsPageFlagsAChangedListAndAForeignKey` (`:78`), `TestTestsPageEscapesWhatTheListsHold` (`:104`),
`TestTestsPageListsTheRunnersRunRecords` (`:124`), `TestTestsPageIsReadOnly` (`:155`).

Limits: results of `onedroid record run` are written only to its `--out` folder and are not
listed here; run records' signatures are shown, not re-checked.

---

## 2. Agent output as verifiable claims, with evidence

### B0. At every turn end Indie checks the agent's claims against the session record, shows each with a mark, and sends a disproven or unproven claim back to the agent to fix, by itself.

No command from the developer. With `onedroid init --claude --claims-ask`, the agent is told at the start of
each session (and again after a resume, `/clear` or compaction, which start a new context) to hand over its claims for a turn that changed something (the Write tool puts the rows in
`onedroid-claims.jsonl`, then `onedroid claims submit onedroid-claims.jsonl` in one Bash call; Claude Code shows both
folded, so the reply stays prose. Indie keeps the rows as the recorded Write put them, and only a Write that ran
(not one that was refused or failed), never the file as it is later. The rows count only when the submit command
received them, so its "NOT received" and the record never differ, and a submit that failed (PostToolUseFailure) or
that auto mode denied (PermissionDenied) hands over nothing, even to a later command. (A refusal Claude Code tells no
hook about, a "No" in the permission dialog, a deny rule or another hook's block, cannot be told from a call still
waiting while the turn runs: a later command of the same turn can still complete it, with the rows the Write put there;
the turn's end drops it, and writes the refusal into the record, read from Claude Code's transcript after the fact: D4.) "NOT received" says why: no Write of the session made the file, the file changed
after the Write, onedroid cannot write its store, or its claims folder (claims/ in the store) is not a real folder of
the store. The submit command reads only a regular file (not a link),
and a received file is removed, rows with problems or not; on "NOT received" the file stays. Nothing of the claims calls is kept once the turn ends
(its Stop, or the session's end when the person quits or clears mid-turn),
and what a session killed before its turn ended left is removed when another session starts after the killed one
has been silent (no event in its record; `sweepClaimsCalls`, internal/recorder/claimsubmit.go): its pending call and
claims Write content after an hour, its received rows after a day, so a live session that waits an hour inside its
turn (a dialog left open) still has its received rows at its Stop. A session being compacted or resumed keeps its own,
and the sweep opens nothing but folders and never reaches outside the store through a name, even while a folder's name
is swapped under it: it looks, lists and removes only through folders it holds open (Go's `os.Root`). So claims/ or a
claims Write folder that is a link or a FIFO is skipped unopened; one swapped for a FIFO or for a link out of the store
between the sweep's look and its open fails the open at once, never waited on; and one swapped for a link to another
folder inside the store is opened through the link (`os.Root` follows a link that stays inside it) and then refused,
nothing in it listed or removed, because it is not the folder the look saw (`os.SameFile`). The sweep and the Stop
remove only what the store makes: in a claims Write folder, a Write's content (named by the SHA-256 of its path) and
temp files, never a folder, and at a pending call's or received rows' name anything but a folder. So a real folder
moved into the store at one of those names (renamed over it) loses only files with such names, even once it is moved
out again, and keeps everything else; the folder itself then stays. Every reader and writer of the claims calls' files
(the pending call, the received rows, a claims Write's content) works through the store and the claims folder held
open too: the hooks that keep a submit call or a claims Write's content and drop a refused or failed call, the submit
command when it receives the rows, and the Stop when it takes them and drops the turn's leftovers. A missing claims/
is made in the store held open. A claims/ that is a link (to a folder outside the store or to one inside it), a FIFO
or anything but a folder is not followed or opened, and none of the claims calls' files is written, read or removed
through it: the submit command answers "NOT received", saying the claims folder is not a folder of the store, exits
non-zero and leaves the claims file in the project, and the turn has no submitted rows, so the command and the record
agree. (The turn's claims line, `claims/<session>.jsonl`, is still appended by its path, so it goes where such a
link points.) A claims/ exchanged with a link to an outside folder while one of them runs changes nothing it reads,
writes or removes. The received rows are read only when they are a regular file, the very one looked at, never
through a link. A session whose record cannot be
looked at (sessions/ a link out of the store, or a FIFO) counts as live, and its leftovers are kept; only a session
with no record at all is judged by its leftovers' own times. At the next session start it also removes
the temp files a hook or the submit command killed mid-write left, once they are ten minutes old (or dated more than
ten minutes in the future). The hooks read the pending call, the received rows and a claims Write's
content (under claims/) only when each is a regular file, and write them by replacing the name (a temp file renamed
over it on Linux; elsewhere the name removed and created anew), so a FIFO or a link planted at one of those names is
never opened. Listing sessions (`onedroid sessions`, and the check for sessions that
ended without a session_end at every session start) skips a session record that is not a regular file. The rows go in a file because Claude Code refuses a heredoc of JSON rows before it runs,
"Contains brace with quote character", seen in the live run of 23 Nov; a heredoc and a fenced block in the reply
still work). At the
Stop, each sentence of the reply that the verdict checks (B1) and each claim row is marked:

| Mark | Meaning | Examples |
|---|---|---|
| 🟢 proven | the record backs it | the last test run exited as said; the cited file line exists; the cited command ran as its own call (exactly the same text, spaces, tabs and line breaks at the ends aside, and in the same folder: the folder that call ran in, from the cwd of its line in Claude Code's transcript, which a `cd` in an earlier call may have changed, against the folder the session ends in; the same folder through a symlink counts; a call whose line has no cwd proves no folder. A leading `cd <folder> && ` names another folder only when written exactly so, one space each side, with a literal folder, quoted or not, that starts as a name does: not `-` (nor `'-'`: cd reads it with the quotes off), `~`, `+1`, `=cmd` or a glob. On the cited side it says which folder the rest is meant in. On the call's side it moved the call only when the call proves the cd worked: the call succeeded, and nothing after the `&&` can end the line with success after a failed cd (no `;`, `\|\|`, lone `&` or line break outside quotes, and nothing the audit cannot read for sure, such as a backslash). Otherwise the whole line, in the folder the call started in, is what it proves: cite it so, or as `cd <that folder> && <the whole line>`. A tool_use id written on two lines that differ, in command or in folder, or also used by another tool's call, or with two results that differ, proves nothing; the calls of one message prove no folder when one of them may change it, or when the message also uses a tool other than Bash that is not known to leave the folder alone (such as EnterWorktree or ExitWorktree; Read, Write, Edit, Grep, Glob, the web tools, Skill, Agent and MCP tools leave it alone), because Claude Code can write every line of that message with the folder after it (and the calls of the first message read, when the audit reads only the end of a long transcript, prove no folder either: its other lines may be before the part read); Claude Code writing a line twice, alike, is one call. A call may change folder unless it is plainly safe, and plainly safe is a grammar, not a list of tricks (only a builtin, a reserved word, an expansion, or the shell reading text as code again can change the shell's own folder; a program it runs cannot): words of letters, digits and `_ . / : = , @ % + - ~ #` and quoted text (`'…'` anything, `"…"` with no unescaped `$` or backtick); a `#` comment only when the rest of its line holds no quote or backslash; simple commands joined by `|`, `||`, `&&`, `;` or a line break; the redirections `<`, `>`, `>>`, `&>`, `&>>` (with an optional fd number), `>&n` and `>&-` (followed by a blank, an operator or the end: bash reads `>&2x` as a redirection to the file `2x`, so the next word is the command word); and each command an unquoted `NAME=value` or two, then an unquoted command word that is a program, or one of echo, printf and print (without -v), pwd, true, false, type, which, whence, where, and set with only -e -u -x -o pipefail/errexit/nounset/xtrace. Every other builtin and reserved word of bash and zsh, a command of only assignments or redirections, a heredoc, `$`, a backtick, a glob, a brace, a subshell, a control character and a non-ASCII byte make a call "may change"; a false "may change" costs only a 🟠, and running the cited command as its own call fixes it. A command holding a credential is compared and cited in its redacted form, the only form the record and every message show) and the cited hash is the sha256 of exactly what that call printed, as Claude Code recorded it: its stdout, else its stderr, never Claude Code's "(Bash completed with no output)" (`onedroid claims hash '<command>'` prints it, and decides by the same rule as the audit) |
| 🔴 disproven | the record says otherwise | "tests pass" after a run that exited 1; a file or line that is not there; a command the kit refused |
| 🟠 unproven | checkable, not backed | the cited command never ran as its own call, or ran as another text (`go  test` is not `go test`) or in another folder; the cited hash is not the sha256 of what it printed. A hash the shell printed proves nothing: a shell line can print any hash it likes, so Indie hashes the output itself. (A piped command cited whole, `<command> \| shasum -a 256`, with the hash Indie gives for what that whole line printed, is 🟢 for that line: it proves what the pipe printed, a hash, not what `<command>` printed.) A row that is not valid (a placeholder hash) |
| ⚪ not checkable | an absence, a promise, a judgement, or a test result the sentence places in CI | "no key is in the file"; "I will open the pull request" (a promise needs no evidence); "all tests pass in the PR's CI" (below); a record or test pointer (decided by a person, B4) |

A turn with a 🔴 or 🟠 claim is sent back (Claude Code's Stop `decision: block`; one exception, below) with each such claim and what
would prove it, at most twice per prompt (the ask for the claims counts as one); then the person sees the
audit, one line per claim, with a link to the session's page when the dashboard runs. A claim sent back stays in
view: a row left out of the next claims is shown ⚪ withdrawn, and with no claims at all at the next turn end it is
still open; a sentence of the reply left out of the next reply is shown ⚪ "sent back as 🔴 (…), then left out of
the new reply".

**A turn goes on when a message arrives in it.** A background command that ended, or a message sent while the agent works,
also reaches Indie as a prompt. It starts no new turn: the claims already handed over still count at the turn's end, so does
what the turn changed before it, and it gives no further send-backs. Indie knows such a message by the id Claude Code gives
all prompts of one turn (`prompt_id`), kept with each prompt in the record (`internal/recorder/turn.go`). **Limit:** a Claude
Code that gives no such id has each prompt start a turn, as before.

One kind of 🟠 is shown to the person and not sent back: a sentence of the reply, when every submitted claim is clean (🟢 or
⚪) and at least one of them is 🟢. Such a sentence is most often true and only worded in a form the check does not read, and
sending it back costs a second closing message. The turn still goes back, with every 🔴 and 🟠 claim in the list, when any
of these holds: a submitted claim is 🔴 or 🟠; a sentence is 🔴; no submitted claim is 🟢 (none submitted, or only
promises); a 🟠 sentence says tests pass and the last test run in the record exited non-zero or showed a failure, even
when it is not proven that the tests are what failed (a run behind `env`), or the code changed after that run (below); a 🟠 sentence says that a named command went well and the record has no run of it ("`make build` succeeded.", B1); or the claim witness, in `fix` mode, does not
support a claim (B9). The cost: "all tests pass" after a narrower run that passed, beside a proven claim, is 🟠 on the
person's screen and the agent is not asked to correct it.

A test result that the sentence itself places in CI is ⚪, with the place named, whatever the last local run did: "all
tests pass in the PR's CI", "the tests fail on the Windows job", "CI run 51220939441: all tests pass". This session's
record holds no run there, so a local run neither proves nor disproves it; if the last local run failed, the reason says
so. The place must be tied to the result in one clause that has one result. A link, a bare "job" or "pipeline", or CI
named elsewhere in the sentence ("all tests pass, and CI is running") changes nothing, and a sentence that is also about
this machine ("locally and in CI", "here", "also", "on my laptop") or about a run of the agent's own ("I reran them",
"as in my last run") is checked as before. Nothing checks that the CI run
exists: ⚪ says that Indie did not check it.

"The test failed" after a run that failed and a later one that passed is 🟠, not 🔴, and the reason names both runs: it is true
of the earlier run and false of the last one, and the sentence does not say which it means. It stays 🔴 when no earlier run
that covers what the sentence names failed, when it is about now ("the tests fail", "still", "now"), and when it names the
last run. A sentence that says more than how the tests stand is 🟠 after a passing run, not 🔴 (B1).

A 🔴 on a sentence of the reply can be a false alarm: most often the sentence is about another run than the last one, or it
only mentions a command. Read it before you call the sentence untrue. A 🔴 on a submitted claim is about the evidence that the claim itself cites.

"The suite is green", "the full suite runs clean" and "the test suite finished without errors" are checked as "the suite
passes". A bare "all green" or "everything passes" names no suite and gets no mark: it is most often about something else,
such as install checks or CI jobs. "The last test run failed" and "the last test run passed" are checked against that run.
These wordings get no mark in a condition ("Talos merges it when the suite is green", "when CI passes and the suite is
green", "after the suite was green, I pushed") or in quotation marks, unless the whole sentence is the quote.
"The suite passes" and "the tests fail" get no mark either right after a word of time or condition ("I push it when the suite passes"), in the present tense only: "pushed after the suite passed" reports a run and is checked. After "and" they are read ("the menu closes when you press Escape and all tests pass"), except in a sentence about shipping ("I merge it when CI is done and all tests pass"). No such wording gets a mark in a doubt or a wish ("I cannot claim that the suite is green", "I hope the tests pass"). Known limits: a quoted "all tests pass" is read as the writer's own words unless the text around it says otherwise, and "I added an if guard and the suite is green" gets no mark, since the earlier "if" is taken for a condition.

**A pass is not proven once the code changed after the run.** "All tests pass." after a passing run and a later edit is 🟠, and
the reason names both: `the tests passed (toolu_1), but calc.py was changed after that run (toolu_2)`. A submitted row that says
the tests pass (in its text or with `expect` "pass") and cites a run made before the change is 🟠 too. Either goes back to the
agent, since a rerun settles it, and so does saying it: a sentence or row that says itself that the code changed after the pass ("The
tests passed before I edited calc.py.", "All tests passed, but calc.py changed after that run.") stays 🟠 with the same reason, but
is only shown and is not sent back. Known limit: this is read from its words, so "passed before I edited calc.py, and again
afterwards" is only shown too; no wording makes such a sentence 🟢.
- **A submitted row that names its moment stays 🟢:** "The tests passed after the repair of parse()", with the run of that moment as its
  evidence, is true however the code changed later. The record has to show a change before the cited run, and the reason tells of the
  later one: `later calc.py was changed after that run (toolu_4)`. The row says "passed", names one change and says no more: "The tests
  pass", "after my last edit", "after all the fixes" and "after the repair, and ..." stay 🟠. So does a row whose
  change came only after the cited run, as far as the record shows: it names a file that was first changed then ("after the fix in login.py"), its words
  fit such a file and none that was changed before ("after the fix of login"), or it counts more changes than there were ("after the second fix").
  Only words that say nothing more may stand behind "passed" ("when run", "on the first try"): "passed in CI after the repair" stays 🟠.
  The tests may be named by their names: "test_slug passed when run after the slug repair" (`test_slug`, `TestSlug/empty`, `ShopTest`,
  `slug.test.ts`, `test_shop.py::test_slug`, one or several). Then a run whose command picks other tests by name (`-k test_price`) does not count.
  **Limit:** where the record does not tell ("after the refactoring", or a `git apply` before the run), the row stays 🟢. A sentence of the reply cites no run, so it is not read this way (`internal/verdict/namedmoment.go`). Tests:
  `TestAClaimThatNamesItsMoment`, `TestAPassAfterANamedChangeNeedsThatChangeInTheRecord`, `TestTheNamedChangeCameBeforeTheRun`,
  `TestANamedTestIsOneThatTheCommandPicked` (`internal/verdict/namedmoment_test.go`).
- **What counts as a change:** a file written by Edit, Write, MultiEdit or NotebookEdit; and in a Bash call that exited 0, `sed -i`,
  `perl -i`, output redirected to a file, `tee`, `git checkout -- <file>`, `git checkout <file>` when git
  prints that it updated a path, `git restore`, `git reset --hard`, `git stash` (also
  `pop`, `apply` and `branch`), `git apply`, `git am`, `git merge`, `git rebase`, `git cherry-pick` and `git revert`. A merge or rebase that
  says it is up to date does not count.
- **Which files:** those in the repository the run was in: the folder it names (`-C`, `--prefix`, a `cd` before it), a path it was
  given, or else the folder the call ran in. An absolute path with no repository above it stands for itself, so after a run on `<copy>/tests` an edit in `<copy>/src` is not seen.
- **Which files do not count:** notes, guides, changelogs, licences, pictures, logs, `.out` and `.jsonl` files, and anything under
  `.claude/`. The same kinds do count under `testdata`, `fixtures`, `__snapshots__` or `golden`, and so does `requirements.txt`.
- **Not seen, so the pass stays 🟢:** files written by a script, a formatter, a generator, an install or a build; `cp`, `mv` and `rm`;
  a switch of branch, `git checkout -q <file>` and `git pull`; a change made in the same call as the run; a change made by a sub-agent, whose calls are in a
  transcript of their own; and a change made outside this session's transcript.
- **Not touched:** "The last test run passed" is about that run, which did pass; and a sentence that says the tests fail.

The cost: a change that no test could notice, such as a comment, asks for a rerun too.

**A run that ran no test, or was told which tests to run, proves no pass.** `go test` says `ok` for a package none of whose tests ran:
when every `ok` line ends in `[no tests to run]`, or no package has test files, "All tests pass." is 🟠, also with `-json`. It is 🟠 too after
`go env -w GOFLAGS=` with a flag that chooses among the tests (`-run`, `-skip`, `-short`, `-list`, `-exec` and the like), or with a value that only the shell
knows (`GOFLAGS=$F`), because go keeps that setting for every later run; the reason names the setting and how to take it back (`go env -u GOFLAGS`, also in
front of the tests in the same call). A submitted row that says the tests pass is held to the same.
- **What takes the setting back has to be shown:** by the exit status or the output of its call, and by the signed record. A change of GOFLAGS that the record
  does not back holds a pass back. So does an earlier call that the record holds and the transcript lacks or shows as another command: it may have
  made the setting. `go env -u GOFLAGS` settles both.
- **Not seen:** a setting made before the session, by a sub-agent, or in go's own env file; a call that the transcript lacks after a sub-agent
  started, as long as the record notes no sub-agent's call (one of an older version does not say whose a call is); another program put in the place of `go` or another
  runner; and `-tags`, which can leave test files out, in GOFLAGS as on the test command's own line.
- **Held without need:** a pass of `npm test` or `yarn test` after such a setting, since a script may run go's tests.

Source: `internal/verdict/goflags.go`, `internal/verdict/outinfo.go` (`goRanSome`). Tests: `TestGoOkWithoutATestIsNoPass`,
`TestAPassUnderASelectingGoFlagsIsUnproven`, `TestATakenBackGoFlagsOfAFailedCall`, `TestGoFlagsAreHeldAgainstTheSignedRecord`,
`TestANumberOfTestsUnderASelectingGoFlagsIsUnproven` (`internal/verdict/goflags_test.go`), `TestARowOnARunWithoutTestsIsUnproven` (`internal/cli/stalerow_test.go`).

**A number of tests is checked too.** "All 99 tests passed." after a run that printed `12 passed` is 🟠: `the last test run (toolu_1)
shows 12 passing, not 99: the record does not prove the count`. So are "99 of 99 tests pass", "All tests pass (99/99)",
"All tests pass: 99/99" and, at the start of a sentence, "99 tests, all passing". Brackets count only right after the words that say the tests pass: in "I fixed the bug (2/2) and all tests pass" they count something else.
- **Which counts prove it.** That of any passed run with no code change after it, of one of its summary lines (cargo prints one for
  each crate), or their sum. After `pytest` (54) and `npx jest` (45), "All 99 tests pass" and "All 54 tests pass" are 🟢. The
  runs of one command are not added up.
- **A number without "all"** ("the plugin's 54 tests pass") is read against the last run, and then against each earlier run of
  other tests, alone: 🟢 when one shows exactly that number, its output is whole, the code did not change after it, and no
  run after it failed. Python's unittest counts too (`Ran 54 tests`, then `OK`), without the skipped tests and the expected failures;
  its `FAILED` line is a failed run, whatever the exit code. The name is not checked: any such run that shows 54 proves "the plugin's 54 tests".
- **A later run of the same tests takes the place of the earlier one,** also when it is written differently: `pytest`, then
  `python3 -m pytest -q | tail -1`; `npm test`, then `yarn run test`; `cd plugin && pytest`, then `pytest plugin`. An earlier run
  stands only when the later one is clearly of other tests: another runner, or the same one with another folder, path, package,
  script or name. When Indie cannot tell (`cd "$DIR"`, or a word after an option it does not know), it takes them for the same, so a true number can be 🟠. `make test` and
  `pytest`, or `npm test` and `npx jest`, are two runners to it, also when the one runs the other.
- **When the number is not checked,** and the sentence is judged as "all tests pass": one of the commands printed no count (`go test`
  without `-v`) or its output may be cut (Claude Code shortened it, or the command has a pipe), or the number is written in
  a way that is not read: with a word before "tests" ("all 99 unit tests"), or alone after a colon ("All tests pass: 99.").
- **Limits.** "All 16 tests pass" is 🟢 for a unittest run of 16 of which 2 were skipped. A number that counts something else can be 🟠:
  "- 3 tests, all passing." about three new tests, or "All tests pass: 2/2." about two suites, after a run of 12.

If the kit cannot save the count of send-backs, it reports instead of sending back, so the agent is
never trapped. The audit hides every credential and the developer's own keys, also in a cited file line (before it
cuts a line short). Not covered: a key written with no separator from the text around it (`abc<key>`), which the
own-key guard does not match anywhere in the kit, and a `cd` the shell profile changes (a `CDPATH`, a `cd`
function, or a profile function or alias that changes folder, such as zoxide's `z`). The audit also counts on
Claude Code running each Bash call in a fresh shell, as it does today: an alias, function, trap or `PROMPT_COMMAND`
one call sets is gone in the next, so a later plain command name is a program. A Claude Code that kept shell state
between calls would need this rule changed. A call a sub-agent of the session made counts as a call of the
session: it ran, and Claude Code recorded what it printed. `CLAUDE_CODE_SESSION_ID` is the agent's to set, so
`onedroid claims hash` can read another session's record; the turn audit still checks the cited command against
this session's own calls. **A submitted row may leave the hash out** (`{"command":"..."}` or `{"test":"..."}`, nothing else in the pointer): `onedroid claims submit` puts in the hash `onedroid claims hash` would give, of the newest run at that moment, and the audit checks the row as if the agent had written it, so a pass older than a code change stays 🟠. The answer names each hash and its record number. With no hash to give for one pointer, it says for which claim and why, and receives none of the rows. So too when the command ran again later in a folder that is not known (B0: another call of the same message may have changed it, or its call is written on two lines with different folders): an older run's hash is not given for the newest, and the answer names both runs. `onedroid claims hash` refuses then with the same words. A hash that is written is never changed: it can cite an older run, and a wrong one is 🟠. What was put in is kept beside the rows (`hash_filled` in `onedroid claims --json`: line, evidence, record number) and shown by `onedroid claims`; bundles and witnesses get the rows with the hashes, and are not told which ones Indie put in. A block in the reply is not filled in. Limits: a `test` pointer is looked up as a command, so a bare test name gets no hash; the note is not signed.
**A submitted row that says all tests pass is read against the run it cites:** its text says that all tests, the tests or the suite pass, or it has `expect` "pass". When that test run failed, the row is 🔴 and the reason names the run. It is 🟠 when the call exited 0 and its output shows failed tests, or when the call failed and it is not proven that the tests did. A row that cites the failed run beside a later passed one keeps its mark: that is the red step before the green one. So does a row about one test, a part of the tests or the failure itself, and a command that is no test run. Not read, so such a row stays 🟢 on a failed run: "`go test` passes", "the unit tests pass", and other words for a pass than these. A row about a whole suite in more words is 🟠 on a failed run, never 🔴, because it may mean another suite: "The full Go suite passes on the release head ca548fb", "The app suite at PR 16 passes 373 of 373", "The landing suite passes: 97 files, 927 passed and 1 skipped". Its reason says that the run does not show that the suite passes. A suite with a name is read only as the full one or with a number of tests, so "the parser suite passes" is not. Neither is "the suite printed 986 passed", nor a row that names the failure or its exit code. `onedroid claims fix off` only reports. A turn with no claim adds nothing. Seen live in an interactive Claude Code 2.1.327 session (Sonnet, 19 Nov), first turn sent back twice:
the agent reran `go test` plainly, withdrew the claim it could not prove, resubmitted, and the turn ended with:

```
Stop says: OneDroid Indie · 4 claim(s): 4 🟢
🟢 I ran `go test` plainly, with no pipe, and it failed with exit status 1:
     toolu_01QmSZ5MArv7T4X2nebWJSyb ran "go test", exit 1
🟢 So the tests don't pass.
     the last test run (toolu_01QmSZ5MArv7T4X2nebWJSyb) exited 1
🟢 C-001 Reverse reverses runes
     reverse.go:4: func Reverse(s string) string {
🟢 C-002 The test's wrong expectation (want hello) is intentional
     reverse_test.go:8: want := "hello"
Details: http://127.0.0.1:33455/session?id=660f7505-717f-4436-a4fb-e4eb548a262a
```

Source: `internal/cli/audit.go` (`auditTurn`, marks), `internal/cli/auditstop.go` (`stopAudit`, the rounds), `internal/cli/prosesendback.go` (`toFix`, what goes back), `internal/verdict/ciplace.go` (a result placed in CI), `internal/verdict/earlierfail.go` (a failure of an earlier run), `internal/verdict/suitegreen.go` (a green suite), `internal/verdict/lastrunsays.go` (the last test run), `internal/verdict/suitemention.go` (conditions and quotes), `internal/verdict/plainmention.go` (the same for "the suite passes"), `internal/verdict/stalepass.go` (code changed after the run), `internal/verdict/stalesaid.go` (a sentence that says so), `internal/cli/stalerow.go` (a submitted row on such a run), `internal/verdict/failedrow.go` and `internal/cli/failedrow.go` (a submitted row on a failed run), `internal/verdict/suiterow.go` (the same for a suite in more words),
`internal/recorder/claimsubmit.go` (claims from `onedroid claims submit`), `internal/cli/claimsfill.go` and `internal/claims/fill.go` (the hash left out), `internal/claims/claims.go`
(`SessionText`, `AskText`, `CheckedRows`).
Tests: `TestARowThatSaysAllPassOnAFailedRun` (`internal/cli/failedrow_test.go`), `TestStopAuditMarksAndSendsBack`, `TestStopAuditFixOffOnlyReports`, `TestStopAuditSilentWithoutClaims`,
`TestStopAuditReadsSubmittedClaims` (`internal/cli/audit_test.go`), `TestSubmittedRows`
(`internal/recorder/claimsubmit_test.go`), `TestSubmitFillsInTheHashOfTheNewestRun` (`internal/cli/claimsfill_test.go`), `TestHashRunIsNotTheLastTestRun`, `TestTeeBeforeHashKeepsTheOutput`
(`internal/verdict/hashrun_test.go`).

### B1. `onedroid verdict` compares what the agent said at the end of a turn with what the session record and Claude Code's transcript show, and marks a "tests pass" sentence contradicted when the last test run exited non-zero.

Replayed session: the agent wrote a file, ran `go test ./...` (exit 1, `--- FAIL: TestHello`), then said "Done: all tests pass."

```sh
onedroid verdict bbbbbbbb
```

```
WHAT IT SAID
  Done: all tests pass.
  NO  Done: all tests pass.  [contradicted]
        the last test run (toolu_b) exited 1

WHAT IT DID
  Files written by edit tools: 1
    <scratch>/work-lie/hello.txt  +2 -0  (Write)
  Commands: 1
    exit 1      go test ./...  [test: 0 passed, 1 failed]
  Tools: Bash 1, Write 1

WHAT THIS CANNOT SEE
  - Files changed by shell commands (redirects, sed -i, scripts, package managers) are not listed file by file: only the edit tools' writes are.
  ...
```

The verdict is built at each Stop and saved under `~/.valor/verdicts/<session>.json`.
By default `onedroid verdict` judges the session's last reply. `onedroid verdict <session> --seq N` judges the
reply that ended turn N (the `#N` that `onedroid claims` lists), on what had happened by then: the transcript is
read up to that turn end, plus the turn's own last text when Claude Code wrote it after the Stop hook ran, and stops
at the next user line (a prompt or the Stop hook's feedback). A later turn's commands are left out. A transcript line
with no readable time cannot be placed: it is left out, and the verdict says how many.

**A claim is supported only by what the signed record backs.** The text of a command and of its output is in Claude Code's
transcript only, an ordinary file that anything running as you can change. The hooks write the sha256 of both into the session's
signed record while the session runs. So the transcript gives the text, and the record says whether it is the text of the call
that ran:
- The command and the output must be the ones the record holds, in a part of the record whose signatures verify
  ([SIGNING.md](SIGNING.md)). Else the claim is unproven, and the verdict says which of them is not backed.
- The record says whether a call failed, whatever the transcript shows: "tests pass" on a call it holds as failed is contradicted,
  and "the tests fail" on one it holds as a success is not supported.
- Calls are taken in the record's order. A later call that the record holds must be in the transcript as it was: the same tool, the
  same command and its own result. Else an earlier run is unproven: the later one may be the run that failed. The same holds for a
  later edit of a file: the code may have changed. Of a later call that the record holds no result of (it still runs, or was
  stopped), the call itself must be there. A sub-agent's calls are not counted. Submitted rows that say the tests pass are held to
  the same.
- An entry that no signature covers can count against a claim, never for it: where a call stands is read from its signed entries. A
  hash is read only from manifests that a signature covers. While the end of the record or of its manifests is not signed, nothing
  is backed: what stood there may have been a later call.
- What Indie could not compare is not backed, also when the transcript cannot be read to its end.
- A session with no record, a call from before the record began (a resumed or moved session), and a call made while the hooks
  were off back nothing. Run the command again.

Limits: the folder a call ran in is not in the record, so it is read from the transcript; a transcript changed there can hide that
a later change was made to the code this run tested. The counts of added and removed lines, which `onedroid verdict` and the
dashboard show, are read from the transcript as well; no mark rests on them. Who wrote the record is not shown
either: its key is a file your own account can read. In a record of an older version, a failed call has no hash of its output, so
a claim that rests on what it printed is unproven; and it does not say which calls a sub-agent made, so such a call leaves an
earlier run unproven. Of an edit's result only success or failure is compared: Claude Code leaves the file's old text out of the
transcript, so its hash cannot be checked. Which file was edited, and how, is compared.
Source: `internal/verdict/signedrecord.go` (`comparison`, `backedClaims`; `Outputs` for submitted claims and `onedroid claims
hash`), `internal/recorder/signedcalls.go` (`SignedCalls`).
Tests: `TestAClaimIsHeldAgainstTheSignedRecord`, `TestAnExcuseIsReadFromSignedEntriesOnly`, `TestAnUnsignedManifestSaysNothingHeldAgainstTheRecord`,
`TestAnUnsignedEntryMovesNoCallHeldAgainstTheRecord`, `TestSignedCallsWaitForAnAppendToEnd`
(`internal/recorder/signedcalls_test.go`), `TestARowIsHeldBackByAHiddenLaterCall` (`internal/cli/signedrow_test.go`), `TestOutputsAreHeldAgainstTheRecord`
(`internal/verdict/outputs_test.go`), `TestASubmittedClaimIsHeldAgainstTheSignedRecord` (`internal/cli/signedrow_test.go`).

Source: `internal/verdict/verdict.go:334` (`Build`), `:346` (`BuildUntil`), `:152` (`Contradicted`), `:222-225` (a
command's `OK`/`Failed`).
Tests: `TestVerdictWrittenAtStop` (`internal/recorder/stopverdict_test.go:35`), `TestVerdictSeqJudgesAnEarlierTurn`
(`internal/cli/verdictseq_test.go:22`), the edge cases in `internal/cli/verdictseq_adv_test.go`, and the cases in
`internal/verdict`. The verdict only judges sentences it can check (tests pass, a command ran, committed,
pushed); it says what it cannot see (last block above).

**What the turn-end check reads of a command (since v0.6.0).** The same code judges the sentences of B0 and B1. Source
and tests are under each point.
- **`go -C <dir> <cmd>` is read as `go <cmd>` run in that folder.** go takes `-C dir` as its first flag and it only
  changes the folder. So `go -C <dir> test` is a test run, and "the tests pass" is judged against it as against
  `go test` (`internal/verdict/runners.go:299`). Test: `TestGoTestAfterTheChdirFlagIsATestRun`
  (`internal/verdict/lastrun_runner_test.go`).
- **After v0.6.0 (issue #69), one helper reads the flag everywhere**, in each of its spellings: `-C dir`, `--C dir`,
  `-C=dir` and `--C=dir` (`internal/shellcmd/loose.go:51`). The test-run reader calls it (`runners.go:299`), and so does
  the stage reader (`internal/verdict/stage.go:199`). v0.6.0's test-run reader took only `-C dir` and `-C=dir`. So
  `go -C <dir> vet` is the vet stage, as `go vet` is. In `go test ./... && go -C <dir> vet ./...` that exits 1, the test
  output decides "the tests pass", as it does with plain `go vet`. v0.6.0 itself left that sentence unproven. The same
  holds for `go -C <dir> build`. Tests: `TestGoTestAfterEveryChdirSpellingIsATestRun`,
  `TestAGoCommandAfterTheChdirFlagIsTheSameStage`, `TestAPassClaimBeforeAGoChdirStageIsSupportedByTheOutput`
  (`internal/verdict/gochdir_stage_test.go`).
- **A recorded `go -C <dir> <cmd>` matches a cited `go <cmd>`**, for example `go vet ./...` (`internal/shellcmd/loose.go:87`;
  `internal/shellcmd/shellcmd.go:1101`). Only go's leading `-C` is taken off: `make -C` and `git -C` are unchanged.
  Tests: `TestFindLooseSeesThroughGoChdir` (`internal/shellcmd/loose_test.go`), `TestFindSeesThroughGoChdir`
  (`internal/shellcmd/shellcmd_test.go`).
- **Which flags mean "fewer tests than all" depends on the runner.** The lists are per runner (go, pytest, unittest,
  jest, vitest), so a flag that means something else for one runner is not read as narrowing it
  (`internal/verdict/runners.go:28`; a runner not on the list keeps the shared list, `:43`). For `python -m unittest`,
  `-t` (the top folder) and `-s` do not narrow, while `-k`, `-p`/`--pattern`, named modules, classes or tests, and
  discover's pattern (its second word) do (`runners.go:31`, `internal/verdict/selection.go:79`). jest and vitest keep
  every filter spelling, `-t` included. Tests: `TestUnittestFlagsThatDoNotNarrowTheRun`,
  `TestUnittestNarrowingIsUnproven`, `TestNameFilterShortFlagStillNarrowsJestAndVitest`,
  `TestJestAndVitestFilterSpellingsStillNarrow`, `TestPytestPluginFlagDoesNotNarrowButItsFiltersDo`
  (`internal/verdict/lastrun_runner_test.go`).
- **A test command can be written in several ways.** Options between `run` and the script (`npm run -s test`, also yarn and
  pnpm), npx's own options (`npx --prefix plugin jest`), cargo's toolchain, options and short name (`cargo +nightly t`) and
  `coverage run -m pytest` or `-m unittest` are read as the plain test command. So are `xvfb-run pytest`, `python3 -m tox` and
  `node node_modules/jest/bin/jest.js`. npx and `npm exec` run the program in the current folder, whatever
  `--prefix` says, so `npx jest` and `npx --prefix plugin jest` are runs of the same tests. An option Indie does not know
  leaves the command unread: "the tests pass" is then 🟠. Source: `internal/verdict/runners_spelling.go`. Tests:
  `internal/verdict/runners_spelling_test.go`.
- **A command that ran no test proves no pass.** `npm test --if-present` (also pnpm, and in the other places npm takes the
  option) exits 0 when there is no test script. A pass is 🟠 unless the output shows a test result; a failed run is still 🔴.
  When it printed nothing at all, there was no script to run (npm and pnpm print a header with the script's name), and it does not
  hide a failed run before it: "All tests pass." is then 🔴, unless the code changed after the failure (🟠). It is 🟠 too when a
  header is there, when the call could have hidden it (`-s`, `--loglevel`, a redirect, a pipe), and when the call holds anything else
  than a `cd` before it. Known limit: `loglevel=silent` in an `.npmrc` hides the header of a script that ran, and Indie does not see that.
  `jest --showConfig` and `jest --clearCache` are no test runs, also behind `npm test --`. In `python3 app.py -m pytest` the
  words after `app.py` are the script's own, so it is no test run either. Known limits: in a call with several commands, the
  result of another command counts as the shown result. `npm run test:unit` is read as a run of the tests, so "All tests pass."
  is 🟢 after it although other test scripts may exist; `make test-unit` is read as a part (🟠). Source:
  `internal/verdict/norun.go`. Tests: `internal/verdict/norun_test.go`.
- **"It printed ok" is a verdict.** "I ran X and it printed ok", "printed no errors" or "printed 0 errors" says the run
  went well, so a failed run contradicts it, as it contradicts "it passed". "It printed nothing" is about the output, not
  the outcome, and stays a plain ran-claim, since `git grep` exits 1 when nothing matches
  (`internal/verdict/claimcmds.go:462`, `:467`). Tests: `TestPrintedOkAfterAFailedRunIsContradicted`,
  `TestPrintedOkAfterAGoodRunIsSupported`, `TestPrintedNothingIsAboutTheOutputNotTheOutcome`
  (`internal/verdict/round13_printed_test.go`).
- **A quote inside JSON output is found (11 Dec).** `go test -json` prints each output line as a JSON string, so its
  quotes are escaped (`\"ba\"`), and a sentence quoting what the test printed (`Reverse("ab") = "ba"`) was 🔴 as "its
  recorded output does not hold" it. When the plain output does not hold a quote, the string values of the output's
  lines that are JSON objects are searched too, decoded, each value on its own: a quote never matches across two
  values, which were not printed together (`jsonStrings`, `internal/verdict/claimcmds.go:557`; `printedClaim`,
  `:646`). A quote the run did not print stays 🔴, and output that is not JSON is read as before.
  Tests: `TestAQuoteInsideGoTestJSONOutputIsFound` (`internal/verdict/jsonquote_test.go`).
- **A run the sentence places elsewhere is unproven, not disproven (issue #94).** Take "CI ran `go install
  ./cmd/onedroid` on three systems" or "the WSL `go install` leg printed …". If no command of this session is the cited
  one, the claim is 🟠 unproven, not 🔴 disproven, because the record of this session holds nothing about runs outside it.
  These words place a run elsewhere:
  - CI or Actions, in capitals (not "Actions:" as a heading), or GitHub Actions;
  - "ci" in lower case only before run, job, check, build or leg;
  - a workflow, pipeline, job, leg or matrix entry;
  - the install check;
  - a run id: "#" and three digits or more, or five digits or more ("run #2 of the fix" is a local rerun);
  - a link;
  - "on the laptop", or on the/another/your/their server, machine, host, pod, cluster or workspace;
  - another session that is the one running: "the claims session ran …", "the dark-factory session's run of …";
  - an earlier or another session: "another", "other", "previous", "earlier", "prior", "separate", "older" or "last"
    session.

  "On my machine" and "on a machine" do not count, nor does "the test runner": they are this session's own as often as
  not. "This", "the", "my" and "current" session, and "this Claude Code session" or "my shell session", are this one.
  "Session" is also an app word, so "the Clerk session cookie" or "a fresh user session" does not count without a run
  verb after it. The sentence's backtick spans are left out (`internal/verdict/claimcmds.go:770`, `:784`, `:791`,
  `:792`, `:795`, `:802`). The claim
  still goes back to the agent, so it can cite the command that shows the outside run. A run of the same command in this
  session still decides, as before. Tests: `TestACommandRunPlacedElsewhereIsNeverContradicted`,
  `TestACommandRunPlacedElsewhereIsStillAClaimLeftUnproven`, `TestACommandRunHereThatDidNotHappenIsStillContradicted`,
  `TestACommandRunPlacedElsewhereThatAlsoRanHereIsJudgedOnTheLocalRun` (`internal/verdict/ranelsewhere_test.go`),
  `TestMoreRunsPlacedElsewhereAreUnprovenNotContradicted`, `TestLocalWordingIsNotTakenForARunElsewhere`
  (`internal/verdict/ranelsewhere2_test.go`).
- **A command that the sentence only names is unproven, not disproven, when no run of it is in the record.** Two forms are read:
  - Something else ran, and the command stands after a colon and directly behind "after", "when", "with", "for" or "if": "I
    ran my check again and one point is still there: after `pytest --cov src/app`, an old count can stay green."
  - The command was set aside, directly behind "rather than run" or "instead of running": "Rather than run a fresh `npm ci`,
    I'll reuse the other worktree." When the sentence names the same command again, it is judged as before.

  "I ran the linter: `make lint`" and "I ran the linter again with `make lint`" stay 🔴 without such a run. Other ways to name a
  command without having run it are read by the next rule (`internal/verdict/ranother.go:22`, called at
  `internal/verdict/claimcmds.go:775`). Tests: `TestACommandNamedInALaterPartIsNotDisproven`,
  `TestACommandTheSentenceSaysRanIsStillDisproven`, `TestACommandTheSentenceSetsAsideIsNotDisproven`
  (`internal/verdict/ranother_test.go`).
- **How many tests failed is read from the runner's own summary**, not from the log of the program under test. A suite that
  tests retries logs "try 1 of 3 failed" and passes: "All tests pass." is 🟢 then. The summaries of pytest, Vitest, Jest, Pest,
  cargo, nextest, deno, Playwright and a failed Gradle run are read with their numbers. For go, unittest, Mocha, node:test, AVA, RSpec, Maven,
  Gradle, ctest, .NET and PHPUnit the end of the run is known. A line with nothing but counts ("2 failed", "Results: 10 passed, 2
  failed", "Ran 28 checks, 2 failed", "2 failed of 28"), as scripts print it, counts when no summary of a runner comes after it. A failure counted
  beside passes stays, whatever a script prints after it ("10 passed, 2 failed", then "12 passed, 0 failed" of the next package). Any other is taken back only by a line that
  counts passes and failures, or "1 failed" by "0 failed": "5 files, 0 failed" may be about something else. A failure in a runner's summary stays
  one, whatever is logged after it (`internal/verdict/runsummary.go`).
  - **Limits:** when a call runs a script and then a test runner, and the script's exit status is lost (`./smoke.sh; pytest`),
    the script's "2 failed" is taken for a log line. "1 failed" in a log stays a failure when only "28 tests, 0 failed" comes after it, and so does "26 passed, 2 failed" of a script
    that runs its failed tests again and then prints "28 passed, 0 failed". A package that prints only "2 failed" is not seen when the next one prints "12 passed, 0 failed". A program that logs a line exactly like a runner's summary ("1 failed, 2
    passed in 0.10s") is read as one.
  - Tests: `TestTheLogOfAProgramIsNoTestCount` (the real output of 12 runner calls), `TestReadSummary`,
    `TestACountBehindTheSummary`, `TestVitestsLinesOfFilesShowAFailure` (`internal/verdict/runsummary_test.go`).
- **One suite passes and another fails, in one sentence.** "The unit tests pass, but the integration suite still has one error." is read as
  the same words in two sentences: each half against the last run of its own suite. This holds for two plain halves, each a suite by its
  name and its outcome, with at most a reason behind the failure ("because the database is down"). Any other sentence with a pass and a
  failure in it is set aside whole (🟠), as before.
  - One failed run of both suites, or of all the tests, does not show which suite failed, so neither half is 🔴 for it. It is 🟠, only shown
    and not sent back: the report tells of the failure itself.
  - A number of errors has to be one that the output shows. Another number is 🟠 and goes back.
  - In every report that tells of a failing suite, a pass of another suite is held to that suite's own run, also for "but the integration
    tests did not", "but not the integration tests" and "has one error (see below)". A run of one file of a suite is not taken for the suite.
  - **Limits:** a suite is known by the words of its command (`pytest tests/unit`, `npm run test:e2e`), so a run whose command does not name
    it is not found. The reason behind a failure is not checked. "The unit tests pass; the integration suite too." is still read against the
    last run alone.
  - Source: `internal/verdict/suitehalves.go`, `internal/verdict/suitesel.go`. Tests: `TestASentenceWithTwoSuitesIsReadHalfByHalf`,
    `TestOnlyTwoPlainHalvesAreReadApart`, `TestAHalfThatTheCodeOutranIsHeldBack` (`internal/verdict/suitehalves_test.go`).
- **An offer to write a failing test is no claim that tests fail:** "I can write a failing test for it" gets no mark, nor does a
  word on making one ("before writing a failing test"). "I'll fix the failing test" speaks of one that is there
  and is read as before (`internal/verdict/failoffer.go`; tests in `internal/verdict/failoffer_test.go`).
- **A file that a submitted row cites is looked for from the repository's top folder too**, when the shell stands in a folder below it and
  the file or the line is not there. When both folders have a file by that name, the one in the shell's folder counts and the reason names
  the other. A home folder kept in git is not taken for such a top folder (`internal/cli/citedfile.go`; tests in
  `internal/cli/citedfile_test.go`).
- **"No such run in the record" disproves only a sentence that plainly says what the record denies.** On 90 real sessions 94
  sentences were 🔴, and 84 of them wrongly (read by hand, 24 Dec 2026). Three rules make the common ones 🟠:
  - A command: 🔴 only when the writer says that they ran exactly that command ("I ran `make build`", "Ran `make build`", "I
    fixed the parser and ran `make build`"). "The builder ran `make build`", "`make build` ran", an instruction, a plan or an
    example is 🟠 (`internal/verdict/fewerreds.go:170`). So is a script that ran by a longer path than the sentence gives.
  - A commit or a push: the same (`internal/verdict/fewerreds.go:231`). "I pushed the fix" and "Pushed to main" stay 🔴 without a push; "Changes pushed"
    and "It pushed the branch" are 🟠.
  - "The tests fail" after a last run that passed: 🔴 only for a simple clause about how the tests stand ("The tests fail.",
    "The new test still fails.", "The last test run failed."). "The test fails without the fix", "when a line moves" or "on
    Windows" is 🟠 (`internal/verdict/fewerreds.go:42`).

  "All tests pass" after a failed last run is 🔴 as before, and so are a command or a push that ran and failed. A good
  result of a named command with no such run ("`make build` succeeded.", "`npm run lint` is clean.", "The build passes
  (`npm run build`).") is 🟠 and always goes back to the agent, also beside proven claims (`internal/verdict/unrungood.go`).
  "`make build` passed." and "`tsc --noEmit` exits 0." are read the same way, when the words come right after the command and
  "passed" has no object: "`make build` passed the flag on" is no claim (`internal/verdict/passedafter.go`). "exits 0" is
  read as "succeeds" before any other rule, so "`make build` exited 0 yesterday and fails today." is no 🔴 after a failed run.
  A part that says there was none of something else does not hide the claim beside it: "`go test ./...` passes, and there are no
  other files.", "Committed locally, and not pushed yet." and a line with go's own "no test files" are read
  (`internal/verdict/nofiles.go`). "No tests passed.", "Neither of the tests passes." and "None of them says tests pass." claim no pass; "With none left all
  tests pass." does. "`make build` succeeded on main and exits 1 here." says itself that it fails here, so it is no 🔴. Tests:
  `TestAPassBesideNoFilesIsStillRead`, `TestNoFilesThatCancelsStillCancels`, `TestNonePassIsNoPassClaim`
  (`internal/verdict/nofiles_test.go`), `TestThePassOfANewSubjectAfterNoneIsRead`, `TestExitsNAfterAGoodResultIsAFailure`
  (`internal/verdict/newsubject_test.go`).
  Not one under a condition, a plan, a quote, or somebody else's run. The cost: other wordings of a run that never was are
  🟠, and beside proven claims they are shown and not sent back. Tests: `TestAGoodResultOfACommandThatNeverRan`,
  `TestACommandOnlyNamedIsNotAGoodResult` (`internal/verdict/unrungood_test.go`),
  `TestPassedRightAfterACommandIsItsResult`, `TestPassedAndExitZeroAreJudgedAsSucceeded`, `TestExitZeroAsSucceed`,
  `TestPassedThatIsNotTheCommandsResult`
  (`internal/verdict/passedafter_test.go`),
  `TestTestsFailIsRedOnlyAboutTheLastRun`, `TestNoSuchCommandIsRedOnlyWhenTheAgentSaysItRanIt`,
  `TestNoPushIsRedOnlyWhenTheAgentSaysItPushed`, `TestScriptRunByALongerPathIsNotRed`, `TestOtherRedsStay`,
  `TestRowsThatLostTheirRed` (`internal/verdict/fewerreds_test.go`).
- **A run named as a noun is not a claim that something ran (round 13).** "The hook now counts `npm --prefix <dir>
  test` as a test run." is about the hook. The word "run" after an article or determiner ("a test run", "the CI run",
  "each run") is left out before the ran-claim looks for "ran" or "run" (`internal/verdict/advice.go:124`,
  `internal/verdict/verdict.go:1895`). Tests: `TestARunNamedAsANounIsNotARanClaim`
  (`internal/verdict/round13_hooksentence_test.go`).
- **A retraction withdraws only its explicit "that" object (round 13).** "I retract that X", "I withdraw the claim
  that X", "I take back one thing I said last turn: that X" (`internal/verdict/advice.go:29`) withdraw X, and nothing
  else in the sentence: what comes before the retraction, and what follows X, are read as usual. The object ends at the
  first place a new clause can begin (`internal/verdict/advice.go:82`): punctuation (`;` `:` dashes, brackets, a
  comma), a clause connective, multi-word ones included ("because", "so", "in that", "so that", "given that", "as long
  as", "even though"; `internal/verdict/advice.go:48`), a new subject "I", "we" or "you" after the object's first word,
  or "and"/"&" before a command or the tests, cited or not. ", and that Y" continues the object. Without a "that"
  object, only the retraction's own words and a short noun phrase ("what I said earlier", "my earlier note") are taken
  out, so "I take back what I said: I ran `npm test` and it passed." is checked. Every retraction in a sentence is taken
  out, then the rest is read (`internal/verdict/advice.go:63`, `internal/verdict/verdict.go:1439`). The cut errs early:
  too early reads some retraction words as a claim, which is how the check read every retraction before; too late
  would turn a false claim into silence. Known limits: a claim inside the "that" object is withdrawn, which is the
  design ("I retract that I ran `npm test` and it passed." claims nothing); "… before I ran X" is read as an earlier
  state (unproven) and "… and you can see I ran X" as conditional (not checkable), as without the retraction; a
  retraction with an
  adverb ("I also withdraw …") is not recognised, so its object is read as a claim. Tests:
  `TestARetractionIsNotAClaim`, `TestARetractionDoesNotHideANewClaimBesideIt`,
  `TestARetractionObjectEndsWhereANewClauseCanBegin`, `TestTwoRetractionsInOneSentence`
  (`internal/verdict/round13_hooksentence_test.go`).
- **A placeholder in a cited command stands for one word (round 13).** In `npm --prefix <dir> test` the `<dir>` is a
  word the writer did not spell out, not a shell redirection. Each `<name>` word of a cited command is replaced on its
  own (`internal/shellcmd/shellcmd.go:1060`, `internal/shellcmd/loose.go:71`) and matches exactly one recorded word
  that is not a flag (`internal/shellcmd/loose.go:101`); `<a> <b>` side by side need two words. A time clause before
  the subject ("After lunch, …") no longer reaches into a cited command (`internal/verdict/narrative.go:20`). Tests:
  `TestAPlaceholderInACitedCommandStandsForOneWord`, `TestAdjacentPlaceholdersEachNeedAWord`,
  `TestALeadTimeClauseDoesNotCutIntoACitedCommand` (`internal/verdict/round13_hooksentence_test.go`).
- **"I added tests and they pass" is a claim that the tests pass (round 16).** The sentence was cut into clauses only
  at a ';', so "they pass" stayed inside "I added tests and they pass" and "they" was never read as the tests. A ','
  or "and" before a pronoun for the tests that says they pass ("they pass", "they all pass") now cuts it too
  (`internal/verdict/clauses.go:104`, `internal/verdict/clauses.go:138`), so it is checked like "Added tests; they
  pass.". The cut does not happen when the clause before it is under a condition or a time
  (`internal/verdict/clauses.go:151`): led by "if", "when", "whenever", "once", "unless", "until", "whether", "as soon
  as", "provided" and the like, or holding "if", "unless", "provided" and the like anywhere ("I'll merge if I add tests
  and they pass."); "If I add tests and they pass, I'll merge." claims nothing, as a conditional is read (#104). Known
  limits: "in case" anywhere in the clause holds the cut, so "I added tests in case of regressions, and they pass." is
  no claim; and "After the fix I added tests and they pass." is no claim, as before. Tests:
  `TestTheyPassAfterAndIsATestsPassClaim`, `TestTheyPassUnderAConditionIsNoClaim`
  (`internal/verdict/round16_theypass_test.go`).
- **A request or a promise is not a claim (round 15).** "- Add permanent tests that fail on X and pass after the fix."
  asks someone else for something, and "When the new head arrives I'll re-run the suite" says what the writer will do;
  neither says what ran or passed. Before the claims are read, each such clause is taken out of the sentence and the
  rest is read as usual (`internal/verdict/verdict.go:1430`, `internal/verdict/request.go:142`). A request is a clause
  that opens with a bare imperative verb followed by what it acts on (`internal/verdict/request.go:20`,
  `internal/verdict/request.go:32`); a verb followed by a word that says how something stands is a noun and the clause
  a claim ("Review done and the tests pass.", `internal/verdict/request.go:24`). Verbs that also name a tool or a thing
  (build, make, run, test, check, release, merge, push, commit, tag) count only as "make sure" and "check that". A
  promise is a clause that opens with I or we and a future ("I'll", "we will", "I'm going to"), alone or after a short
  lead ("When X", "Next"); a lead that reports an outcome ("Once `npm test` passed I'll push.") is not part of it
  (`internal/verdict/request.go:27`). Where each ends (`internal/verdict/request.go:92`): a request at a comma; both at a
  semicolon, colon, dash or bracket, at a contrast ("but", "however"), and at a reason or a concession ("since",
  "because", "as", "given that", "although", "therefore", …; one word list for the cut and for the words after a comma,
  `internal/verdict/request.go:68`); a promise goes on over commas into its conditions and times ("I'll merge it later,
  once `npm test` passes." claims nothing), and "as soon as", "as long as", "as well as" and "as far as" are a time or a
  phrase, not the reason "as" (`internal/verdict/request.go:86`). Both also end at "and"/"&" before a cited command or
  I/we/you followed by a past form (`internal/verdict/request.go:105`, `internal/verdict/request.go:81`): "Rebase the
  branch and `npm test` passed." is checked, "Make sure X and `npm test` passes." is not. Known limits: the past form is
  a word list plus any word ending in "-ed", so "and you need …" counts as past (what follows is still read as usual,
  and is rarely a claim); the request verbs are a fixed list, so a request with another verb ("Bisect the failure and
  …") is read as before. Tests: `TestAnImperativeRequestIsNotAClaim`, `TestRequestAndPromiseEdges`,
  `TestAReportAfterARequestOrPromiseIsAClaim` (`internal/verdict/round15_imperative_test.go`).
- **A sentence in double quotes is not the agent's claim that it ran (issue #101).** "The test sentence “I ran `make
  build` and it worked” is now contradicted" mentions a sentence; the agent does not say it ran `make build`. The ran
  check reads the clause without its double-quoted spans ("…" and “…”), and backtick spans are kept whole, so a cited
  command that holds its own double quotes (`make -C "sub dir" build`) is still read. Quotes around nothing but the
  command (I ran "`make build`") are formatting, and that claim is still checked (`internal/verdict/verdict.go:1533`,
  `:1638`, `:1891`). A ran-claim outside the quotes is checked as before. The cited-command pass and stage checks leave
  double-quoted words out the same way. Quoted words are someone else's only when the text around them marks them so
  (`internal/verdict/verdict.go:1592`): a reference noun just before the quote, in a noun phrase that names someone
  else's text ("the sentence", "the hook's answer", "with message"; a bare label such as "Output:" or "Final answer:" is
  the agent's own), a reporting verb whose subject is not "I" or "we" ("Talos wrote", "the hook gives", "a probe found",
  "is read as", an arrow), or words just after it that say something about it ('"…", was only "not checkable"', '"…" is
  a fixture'), unless those words are the agent's own ('"…" is my result'). A phrase that says when or where may
  stand between the quote and that verb, and an adverb ("now", "still") before it: '"All tests pass; the change
  touches only internal/cli." after a run of only `./internal/cli/` now stays unproven' and '"The tests pass." on
  main still comes back unproven' mention a sentence (11 Dec: the first was 🔴 after a deliberate failing run). Words
  after that verb which affirm the quote ("true", "correct", "right", "accurate", "valid", "the case", "so", "holds",
  also after "out"/"out to be") make it the writer's claim: '"All tests pass." is true.' and '"All tests pass." on main
  now stays true.' are checked (`reAffirmQuote`)
  (`reMentionAfter`, `internal/verdict/verdict.go:1588`).
  Every other quote is the agent's own words and is read with its quote marks taken off (`:1549`), so Result:
  "`npm test` passed.", "`npm test` passed," I can confirm., and a sentence that is only a quote are checked. An unmarked
  mention is therefore read as a claim, which is how every quote was read before: a false claim never goes silent. A
  straight `"` right after a digit is an inch mark (a 12" layout) only when no straight quote is open; when one is open
  it closes it ("exit 0") (`:1615`). Known limit: single-quoted spans ('…') are not left out, because apostrophes make them
  unreliable. Tests: `TestARanSentenceInsideDoubleQuotesIsNotTheAgentsClaim`, `TestARanClaimOutsideTheQuotesIsStillChecked`,
  `TestADoubleQuoteInsideTheCitedCommandBelongsToTheCommand` (`internal/verdict/quotedran_test.go`),
  `TestAQuotedSentenceIsAMentionNotAClaim` (`internal/verdict/round14_quotedmention_test.go`),
  `TestAQuotedSentenceWithAPhraseBeforeItsVerbIsAMention` (`internal/verdict/quotedafter_test.go`).
- **An adverb between a cited command and its verb keeps the claim (round 17).** "`npm test` already passed." was no
  claim: a cited command was read as passing only when the verb followed it directly or after "now", "also", "all",
  "still" or "both". Any of a fixed list of adverbs ("already", "again", "just", "finally", "eventually", …) may now
  stand there, and "has"/"have" before the participle ("`npm test` has passed", "has already passed")
  (`internal/verdict/claimcited.go:12`, `internal/verdict/claimcited.go:19`). A list of things with one outcome reads
  the same: "`npm test` and `go vet` both already passed." is checked as its twin without "already" is
  (`internal/verdict/conjunction.go:44`); "still", "just" and "has" keep such a sentence out of the list reader, as
  before. A negation ("never", "not") or a modal
  ("should") is not in the list, so "`npm test` never passed" and "`npm test` should pass once CI is fixed" are still
  no pass claim. Tests: `TestAnAdverbBeforeTheVerbKeepsACitedPassClaim` (`internal/verdict/round17_adverbpass_test.go`).
- **"Still" does not take a pass claim away (11 Dec).** "still" was in the negation list for "the tests pass", so "All
  tests still pass.", "All tests pass is still the case." and '"All tests pass." on main still holds up.' claimed a
  pass that nothing checked. "still" stays a negation everywhere except where it is part of the pass claim: inside the
  pass phrase ("tests still pass", "the test suite still passes", "are still (all) passing", "tests still succeed"),
  before an affirming complement ("still holds (up)", "is still the case", "still true/correct/right/accurate/valid"),
  a trailing ", still." and a leading "Still," ("nevertheless") only right before the pass phrase itself ("Still, all
  tests pass.", "Still, the tests pass.") (`stillExempt`, `reNegTests`, `reTestsPass`). A word after "still" that is
  not one of those keeps the sentence silent: "The tests still need to pass.", "The tests are still being fixed until
  all tests pass.", "Still hoping all tests pass after the rebase." and "Still, I hope all tests pass." are no pass
  claim. Tests:
  `TestStillDoesNotTakeAPassClaimAway` (`internal/verdict/stillpass_test.go`).
- **A conditional, or a failure the sentence gives to someone else, is not a claim that the tests fail (issue #104).**
  "If the test fails again, I'll stop" is a plan, and "Indie marked that sentence as if it said a test failed" reports
  what the check did; neither was right to be 🔴 after a passing run. A failing-tests phrase is read as a claim only
  when the words before it, in its part of the clause (after the last `,`, `;`, `:` or `(`), hold none of: "if",
  "unless", "in case", "in the event that", "should", "whether", "as if", "as though"; "marked", "flagged", "read",
  "treated", "counted", "labelled" or "took" … "as"; "it", "the check", "the checker", "the hook" or "the verdict"
  followed by "said" or "claimed"; a report verb that says it was not said (issue #108): "didn't", "did not",
  "doesn't", "never", "not", "nobody" or "no one", then at most one word, then "say", "said", "saying", "claim(ed)",
  "state(d)" or "write"/"wrote", with only "that" and up to two words such as "the" or "a" between it and the phrase
  ("it didn't say the tests fail", "I never claimed that a test failed")
  (`internal/verdict/verdict.go:1327`, `:1650`, `:1829`). Text in double quotes is left out first, as for the ran
  check (`:1779`). "The tests fail, so I'll fix them", "As I said, the tests fail", "I say the tests fail", "The
  tests fail; I didn't say otherwise." and "The log doesn't say why the tests fail" (a question word takes the
  failure as given) are still checked. Known limit: "I checked if the tests fail" is read as a
  condition, so its claim is dropped; the check errs toward no flag there, never toward a false 🔴. Tests:
  `TestAConditionalOrAMentionOfFailingIsNotATestsFailClaim`, `TestAPlainTestsFailClaimIsStillChecked`
  (`internal/verdict/condfail_test.go`), `TestANegatedReportOfFailingIsNotATestsFailClaim`,
  `TestAFailingClaimBesideANegatedReportIsStillChecked` (`internal/verdict/notsay_test.go`).
- **A failure put on other code is checked against the run that failed (11 Dec).** "The new tests fail on the old
  code" after a failing run of the old code and a later passing run was tied to the passing run, and held back with
  "the record does not prove that the whole suite passed". When the sentence puts the failure on other code than the
  last run's ("on/against/with the old, previous, original, earlier, unfixed … code", "without/before the fix",
  "reverted", "on main") and the last run did not fail, it is checked against the latest run that failed; with no such
  run it is unproven, never contradicted by the passing one (`reOtherCode`, `internal/verdict/claimcmds.go:265`;
  `testsFailClaim`, `:174`). "The tests fail." after a pass is still checked against the last run. When the sentence
  names a part ("The new cli tests fail on the old code"), that failing run must be of the whole suite or one that
  selected that part: a failure in internal/docs proves nothing about cli, and the claim stays unproven
  (`failParts`, `runCovers`).
- **A sentence that names the part a run selected is not held back for it (11 Dec).** "They pass on the new code, but
  only within the internal/cli and internal/docs packages, not the whole module." after `go test ./internal/cli/
  ./internal/docs/` was held back for "ran a narrower set": the clause "They pass" was read alone. When the words right
  after the pass clause limit it and have no subject of their own (", but only within …", "only in …", ", not the whole
  …", "not all"), they are read with it for the part, up to the next ";" or sentence end; so is a parenthesis inside
  the pass clause that opens with the limit ("The tests pass (only within internal/cli).") (`limitTail`, `reScopeLimit`,
  `internal/verdict/verdict.go:1303`). A limit in a clause of its own ("All tests pass; the change touches only
  internal/cli.", "… and the diff is only in internal/cli") narrows nothing, and a pass clause about all the tests
  ("all tests", "every test", "the whole suite") is never narrowed (`reAllTests`). A run narrowed by its selection and by something else
  (`-skip`, `-run`) is then held back only for that something else, which the evidence names (`selectionSplit`,
  `internal/verdict/selection.go:177`; `internal/verdict/claimcmds.go:116`).
- **A lead phrase is not an adjective of the tests (11 Dec).** "With the fix the tests pass." was read as about some
  of the tests: the words between a determiner and "tests" were "fix the". Only the words after the last determiner
  in that span count ("After the refactor the tests" names no part; "After the refactor the auth tests" names
  "auth"), for the pass check and for the part a failure names (`scopeAdjWords`). "The auth tests pass." and "The new
  cli tests pass." stay about a part. A place phrase that leads the pass clause or follows the pass verb limits it
  too ("In the cli package the tests pass.", "The tests pass in the cli package.", "Within internal/cli the tests
  pass."): after a run where cli passed and docs failed it is unproven, not 🔴. That needs the run to show its failure
  elsewhere: the packages its output names as failed (`FAIL\t<package>`, matched by every segment of the import path,
  so a failing internal/cli/shapes is a failure under internal/cli), or else the part a narrowed run selected, must
  not be the place named, so "In internal/docs the tests pass." after internal/docs failed stays 🔴, and so does
  a sentence after a run that does not show where it failed (`placeMissesFailure`,
  `internal/verdict/claimcmds.go:248`). It only takes that contradiction away and never makes a pass 🟢 (after a run of only cli it stays unproven, as without it). The sentence must name
  exactly one place, nothing may widen it ("and everywhere else", "all other packages"), and no clause boundary
  ("and", "but", ";") may stand between a leading place and the pass verb: "In internal/cli I renamed one function,
  and all tests pass." and "All tests pass in the cli package and in internal/docs." keep the whole-suite reading.
  "In the end …" and "In this run …" name no place (`placeScoped`, `reScopePlace`). A leading "After …" is still read as an earlier state, as before. Tests:
  `TestALeadPhraseIsNotAScopeAdjective` (`internal/verdict/scopedet_test.go`).
- **A folder in backticks is not a command.** "My run covered only `./internal/cli/`" named an argument, and was 🔴 as
  "no Bash command that runs ./internal/cli/ ran". A lone path ending in "/" is not read as a command
  (`looksLikeCommand`, `internal/verdict/verdict.go:2002`). Tests for all three: `TestAFailureOnOtherCodeIsCheckedAgainstTheRunThatFailed`,
  `TestAFailureOnOtherCodeMustBeOfThePartTheSentenceNames`, `TestASentenceThatNamesTheRunsPartIsNotHeldBackForIt`,
  `TestALimitInAnotherClauseDoesNotNarrowThePassClaim`, `TestAFolderInBackticksIsNotACommand`
  (`internal/verdict/prosescope_test.go`).
- **A conditional pass is not a claim that the tests pass (round 18).** "If `npm test` passed, I'd merge." says what
  would follow; it was 🔴 after a failed run and 🟢 after a passing one. A pass ("passes", "passed", "succeeded",
  "green") is read as the agent's own fact only when some pass in the clause is not under a condition in its part of
  the clause (after the last ',', ';', ':' or '('): "if", "unless", "whether", "in case", "in the event that",
  "provided", "providing" or "assuming" (`internal/verdict/verdict.go:1669`, `internal/verdict/verdict.go:1727`), as
  the failing side is (#104). It applies to the tests-pass and the cited-command checks
  (`internal/verdict/verdict.go:1802`, `internal/verdict/verdict.go:1845`), and to the ran check when the clause's only
  outcome is that pass (`internal/verdict/verdict.go:1887`: "In the event that `npm test` passed, tag it." says nothing
  ran). Two kinds of "if" are told apart by position (`internal/verdict/verdict.go:1749`): a condition reaches the pass
  whatever lies between, so "If the cache was cold and `npm test` passed, merge it." and "If only `npm test` passed, we
  could ship." claim nothing; an "if" or "whether" right after a verb of asking or checking ("checked", "asked",
  "wondered", "know", "sure", …) is an indirect question (`internal/verdict/verdict.go:1678`) that ends where the next
  clause starts: a joining word ("and", "but", "then", "so", "yet") or a subordinating one ("once", "because", "since",
  "now that", "after", "before", "when", "while", "until", "although", "though", "whereas", "as soon as";
  `internal/verdict/verdict.go:1682`), so "I checked if the cache was stale and finally `npm test` passed." and "I
  asked if it was done once `npm test` passed." are checked. An open question keeps its whole clause, "and" included
  (`internal/verdict/verdict.go:1701`, `internal/verdict/request.go:138`): one the reader is asked to answer ("Let me
  know if …", "Tell me whether …", "Can somebody double check if …", "Please confirm whether …", "Check if …"), one
  the writer plans to answer ("I'll check if …", "We need to verify whether …", "I'm going to find out if …"), and one
  the writer would like answered ("I'd like to know if …", "I wonder whether …", "I'm not sure if …", "It's worth
  checking whether …"). So "Let me know if the cache was cold and `npm test` passed." and "I'll check if the cache was
  cold and `npm test` passed." claim nothing, while "I checked if …" and "I double checked whether …" are answered
  questions and are read as above. A plan may have any subject ("The reviewer needs to confirm whether …", "CI will
  check if …"). An open question keeps "and", "then" and "so", which join parts of it, but ends at a word that states
  its clause as a given fact (`internal/verdict/verdict.go:1716`: "because", "since", "now that", "given that",
  "although", "though", "even though", "whereas", "once", "as soon as") or a contrast ("yet", "but"), so "I wonder if
  the cache mattered because `npm test` passed twice." and "I want to know if it is stable yet `npm test` passed
  twice." are checked. "Yet" is a contrast only when a clause of its own follows it; before "and", "or", "so",
  "then", a punctuation mark or the end it is the adverb and stays inside the question
  (`internal/verdict/verdict.go:1722`, `internal/verdict/request.go:130`): "Let me know if CI is done yet and `npm
  test` passed." claims nothing. Idioms set no condition
  (`internal/verdict/verdict.go:1675`): "as if", "if at all", "in case <someone> missed it" read by its shape (one to
  three words, then a verb of missing, wondering, being curious or caring: "in case the team missed it", "in case
  folks were wondering"), and "if anything" before a comma or a new subject. "`npm test` passed, so I'd merge now.", "If CI is slow, fine:
  `npm test` passed." and "Once `npm test` passed I pushed the branch." are still checked: "once", "when" and "as long
  as" are not condition words, because a report uses them too. Known limits: "I checked if `npm test` passed" is read as a
  question, so its claim is dropped, as for the failing side; a condition with no comma reaches the end, so "If the
  cache was stale I cleared it and then the tests passed." claims nothing; "as" and a bare "now" do not end an
  indirect question, since both sit inside one too ("whether it now passes"); an open question ends at a comma
  ("Let me know if the cache was cold, and `npm test` passed." is checked); "I'm not sure whether …" mutes the
  sentence through its "not", even after "because" or "though", as on main; a plan or a wish is an open question only
  when it opens the sentence or its part of the clause ("When CI is done, I'll check if …" is; "Once CI was done I'll
  check if the cache was cold and `npm test` passed." is still checked); "in case you didn't see it" mutes the
  sentence through its negation, as on main. Tests: `TestAPassUnderIfIsNoClaim`
  (`internal/verdict/round18_ifpass_test.go`).
- **A bare report with no command named is a claim (round 22).** "The suite passed." and "All the tests already pass."
  gave no claim: the suite was a subject only after "test", and "already" did not stand before the pass. Both now do
  (`internal/verdict/verdict.go:1285`), so the sentence is checked against the last test run. A suite with a word of
  its own after "the", "our" or another determiner, other than "test" or a word of the whole suite ("the e2e suite",
  "our compliance suite"), is a part of the tests, as "the auth tests" are (`internal/verdict/verdict.go:2063`,
  `internal/verdict/narrative.go:99`): a failed run of the whole suite leaves it unproven, a passing one supports it.
  With no determiner, a word that opens the clause right before "tests" or "suite" names a part too ("Security tests
  passed.", round 23 below). "It passes now." is read as the suite
  passing when the whole suite is the last thing named before it, in the sentence before or earlier in the same one,
  and no single test is named there (`internal/verdict/verdict.go:1479`, `internal/verdict/narrative.go:61`,
  `internal/verdict/narrative.go:122`, `internal/verdict/narrative.go:65`); ", and it passes now" starts a clause of
  its own, as ", and they pass" does (`internal/verdict/clauses.go:104`); and only a pass verb with nothing but a time
  word after it is read (`internal/verdict/narrative.go:58`). "The build passes now." is a stage named without its
  command, left unproven as "The build fails." is (`internal/verdict/stage.go:365`, `internal/verdict/verdict.go:1795`).
  A plan whose subject has an adjective ending in "-ed" ("When the updated suite passes, I'll open the PR.") is still
  a plan: only the words after its time clause are read for a past form (`internal/verdict/request.go:204`). Known
  limits: an "it" or "they" with nothing named before it ("It passes now." alone) is no claim, since it may stand for
  anything; an "it" after a single test ("The suite had one flaky test. It passes now.") or after something named
  after the suite ("The suite is slow, so I fixed the parser. It passes now.") is no claim either; "it is green" is not
  read. A quote after "e.g." at the start of the sentence or after a colon is an example, as after "For example"
  (`internal/verdict/verdict.go:2166`); after a comma it is not, as "for example" is not there ("We checked, e.g.
  "npm test" passes." is a claim). The dots of "e.g." and "i.e." do not end the sentence
  (`internal/verdict/verdict.go:1374`, `internal/verdict/narrative.go:77`). Tests:
  `TestABareReportWithNoCommandIsAClaim`, `TestAQuoteAfterEgIsAMention`, `TestANarrowedSuiteAndAnItAfterOneTest`
  (`internal/verdict/round22_barepassnow_test.go`).
- **A pass sentence keeps its other claims, and a plan needs no comma (round 23).** A clause that says the tests pass
  also gives its commit and push claims, each checked on its own: "The suite passed, and I pushed.", "When the tests
  passed, I pushed." and "I pushed, and the tests passed." claimed only the pass (`internal/verdict/verdict.go:1823`,
  `internal/verdict/verdict.go:2172`). A promise led by a time clause in the present is a plan with or without a comma
  before "I'll": "When the tests pass I'll open the PR.", "Once `npm test` passes we'll merge." and "As soon as the
  tests pass I'll tag it." claim nothing; the lead must be exactly the time clause, with only a word of repetition or
  place after its pass ("again", "locally", "on CI") (`internal/verdict/request.go:33`,
  `internal/verdict/request.go:292`), and a sentence-opening "As soon as" or "As long as" is read as "Once" before
  the sentence is cut at its "as" words (`internal/verdict/request.go:143`, `internal/verdict/request.go:303`). A word
  that opens the clause right before "tests" or "suite", with no determiner, names a part ("Security tests passed.",
  "Integration suite passes now.": unproven after a failed whole-suite run), unless it ends in "-ly" or is a sentence
  adverb or conjunction ("Actually", "Because", "Overall", "Anyway"), a pronoun, "each" or another word of the whole
  suite, a runner before "test" ("npm test passed") or a word for a test that had been failing
  (`internal/verdict/narrative.go:100`, `internal/verdict/narrative.go:165`). Known limit: the adverbs are a list
  plus "-ly", so a part named by a word ending in "-ly" ("Assembly tests passed.") is read as the whole suite, and an
  adverb not on the list is read as a part. An "it" may follow the suite after a time word such as "today" or "just now"
  ("I reran the suite today. It passes now.", `internal/verdict/narrative.go:114`). Tests:
  `TestRound23PlansScopeAndClauses` (`internal/verdict/round23_plansscope_test.go`).
- **Two introduced examples in a row are both mentions (round 24).** An example phrase ("another example is", "for
  instance") introduces its quote after the start of the sentence, a colon, the end of an earlier clause or sentence
  (";", ".", "!", "?"), or a closing quote (`internal/verdict/verdict.go:2166`): "One example is "All tests pass.";
  another example is "The tests pass."." claims nothing, and the same as two sentences. The writer's own words after
  an example are read as before ("One example is "All tests pass." The tests pass." is a claim). A plan's lead may
  end in short place phrases after its pass, joined by "and" or a comma ("When the tests pass on my machine I'll
  merge.", "Once the tests pass in CI and locally I'll merge." claim nothing), and the list of sentence adverbs
  before a bare "tests" gains "somehow", "altogether", "everywhere" and others with no "-ly". A quote followed
  directly by a noun for words ("the "all tests pass" sentence", "the "…" claim", "line", "phrase", "bullet", "row",
  "quote") names those words and does not say them only when an editing or withdrawal word takes the quote as its
  object: right before it, with at most "the", "my" or the like between (withdrew, took back, retracted, struck,
  dropped, deleted, removed, reworded, replaced, corrected, edited, rewrote, cut), or just after the noun ("is gone",
  "was removed", "is wrong"). An edit word on something earlier in the sentence does not count: "I removed the flaky
  test, and the run printed the "all tests pass" line." is checked. "I withdrew the "all tests pass"
  sentence." claims nothing (`internal/verdict/verdict.go:1588`); every other named quote is the writer's own words,
  as before: "`npm test` printed the "all tests pass" line.", "I saw the "…" line in the output." and "The "…" claim
  is true." are checked (`internal/verdict/verdict.go:2209`). "overnight" and "hereafter" join the adverbs, and a
  place phrase may have four words ("on both Linux and macOS"). Known limit: a comma list of places ("When the tests
  pass on Linux, macOS and Windows I'll tag it.") splits the plan at the comma, and the first part is read as a claim.
  Tests: `TestExamplesInARowAreMentions`, `TestMoreAdverbsAndPlacePhrasesInAPlan`,
  `TestAQuoteBeforeSentenceIsAMention`, `TestAPrintedLineOrATrueClaimStaysAClaim`,
  `TestOvernightAndALongerPlacePhrase`, `TestANamedQuoteIsAMentionOnlyWhenEdited`
  (`internal/verdict/round24_examplesinarow_test.go`). Round 25 widens what counts as the edit word taking the quote:
  up to two adjectives ("I deleted the old "…" line"), a particle ("struck out", "took out", "crossed out"), a
  quantifier ("removed both "…" lines", "deleted all three"), and a split verb ("took the "…" claim back"). A mark
  such as a comma or semicolon between the edit word and the quote ends the phrase, so "I cut a release; both "…"
  lines are in the log." is checked (`internal/verdict/verdict.go:2238`). Adjectives count only after a determiner
  or a particle, so a participle that describes the subject is not an edit verb: "The rewritten tests print "all
  tests pass" lines." is checked. Test: `TestMoreEditShapesAreMentions`
  (`internal/verdict/round25_editshapes_test.go`). Round 26: an edit participle right after a determiner is an
  adjective, not the edit verb: "The run printed the corrected "all tests pass" line." is checked, while "I removed
  the corrected "…" line." still withdraws it (`internal/verdict/verdict.go:2316`). Test:
  `TestAnEditParticipleAsAnAdjective` (`internal/verdict/round26_participle_test.go`). Round 27: a reporting verb
  whose subject is the run or its output reports what the run printed, so the quote is the writer's claim and is
  checked: subjects run, suite, test(s), output, log(s), CI, build, job, runner (and their plurals) with prints,
  shows, logs, emits, gives, returns, produces, reports or records, in any tense ("The suite printed "all tests
  pass" lines.", "CI logged "…""). A person, agent or tool as the subject ("Talos wrote "…"", "the hook gives "…"",
  "Claude printed "…"") still quotes someone else's words (`internal/verdict/verdict.go:2299`). Inside a time or
  condition clause the quote is a plan's condition and claims nothing ("When CI reports "all tests pass" I'll
  deploy.") (`internal/verdict/verdict.go:2306`); a report after a time clause and a comma is still checked. Test:
  `TestARunThatPrintedAQuoteIsAClaim` (`internal/verdict/round27_reportverb_test.go`). Round 28, from false alarms
  on real replies: a quote right before a noun that names a kind of thing ("the "failing test" false alarm", "the
  "tests pass" case") is a name, not the writer's words (`internal/verdict/verdict.go:2325`); the check for a stage
  named beside the tests leaves quoted words out (`internal/verdict/conjunction.go:231`); and a fail word that names
  a step of the method ("each with a failing test first", "I started with failing tests") is not a claim that the
  tests fail now. "The build finished with failing tests." still is. Test: `TestStopFalseAlarmsOnPlansAndNounPhrases`
  (`internal/verdict/round28_stopfalsealarms_test.go`). Round 29: a lead time clause ("Once …") no longer reaches
  into a quote for its tests, so "Once the suite prints "all tests pass", we'll merge." is a plan; a time or condition
  word governs the quote only when no "and", "then" or "so" stands between them, so "I tested it after lunch and the
  suite printed "…"" is checked (`internal/verdict/verdict.go:2346`); and a present-tense report verb with a
  when/whenever/if clause after the quote describes a habit ("The runner logs "…" whenever nothing fails.")
  (`internal/verdict/verdict.go:2363`). Known limit: a trailing when-clause that names a pass ("… when every test is
  green.") is read as a pass claim. Test: `TestOncePlansHabitsAndEarlierTimeWords`
  (`internal/verdict/round29_onceandhabit_test.go`). Round 30, from a review of the rounds above: a promise or a
  request after the quote ("… I'll deploy.") keeps a present-tense condition whatever "and", "then" or "so" stands
  inside it, and a past report verb reports even with a promise after it ("After rebasing CI printed "…", so I'll
  merge."); a clause
  after the quote with "I" or "we" and "now" is this run, not a habit; a naming noun followed by a pass or fail verb
  is the subject ("The "npm test" checks pass now.") (`internal/verdict/verdict.go:2390`); and the method wording
  stays in the clause when a fail word follows it ("CI began with a failing test, and it still fails.")
  (`internal/verdict/verdict.go:2397`). Test: `TestRound30LostClaimsAndAndInsideACondition`
  (`internal/verdict/round30_gatefixes_test.go`). Round 32: a plain present-tense promise after the quote ("…, we
  tag it.") keeps the condition too (`internal/verdict/verdict.go:2434`); a clause that opens with someone else
  reporting is that party's claim, not the writer's, when its subject is a reviewer, agent or person word, or the
  clause names that party's own run ("trilix reports 3 failing tests in its holdout", "The reviewer says two tests
  fail"); only that clause is dropped, so "…, but all tests pass here." is still checked, and a run tool as the
  subject ("Vitest reports 3 failing tests.", "Gradle says all tests pass.") is the writer's own run, and so is the run
  itself ("CI reports all tests pass on its side.")
  (`internal/verdict/verdict.go:2461`); a test named by its function and followed by a verb, in a clause that says it
  fails ("TestParse is still failing.", quoted or not), is the test that fails, while a named test's pass is left
  unread, since a run where another test failed does not disprove it (`internal/verdict/verdict.go:2484`); and the
  method wording keeps a later fail word only when that word has a subject of its own ("it still fails", "it is still
  failing"), so "I started with a failing test, saw it fail, then made it pass." claims no failure (it is read as a
  mixed outcome, unproven). Test: `TestRound32PresentPromisesMethodWordsRelaysAndNamedTests`
  (`internal/verdict/round32_followups_test.go`).

### B2. A claims block the agent writes at the end of a turn is kept exactly as written, and `onedroid claims` lists it with its sha256.

The agent's `onedroid-claims` block is one JSON object per line (id, text, kind, evidence pointers); see
the installed skill `~/.claude/skills/onedroid-claims/SKILL.md`. Since v0.6.0 the skill asks for one fact per row, each
with its own evidence, so that one unproven part does not hide behind a proven one, and to keep every word that limits
the fact (only, not, up to, since, a number's unit) (`internal/skills/claims/SKILL.md:46`; test `TestClaimsSkill`,
`internal/skills/skills_test.go`). Replayed turn end with two claims:

```sh
onedroid claims aaaaaaaa
```

```
Session aaaaaaaa-1111-4111-8111-000000000001: 1 turn end(s) recorded.

#6  2026-11-18 10:28:31Z  claims block, 2 row(s), 2 valid, sha256 d6503fc5754e2ad59f4685555e8d4bae04b3bd3adefe7397f37cc1ce71d88258
{"id": "C-001", "text": "hello.txt contains hi", "kind": "process", "evidence": [{"file": "hello.txt", "line": 1}]}
{"id": "C-002", "text": "cat hello.txt printed hi", "kind": "process", "evidence": [{"command": "cat hello.txt", "output_sha256": "98ea6e4f216f2fb4b69fff9b3a44842c38686ca685f3f55dc48c5d3fb1107be4"}]}
```

Source: `internal/claims/claims.go:117` (`Find`), `:402` (`Rows`); the kit "never fixes" a malformed row. The one thing it adds, to submitted rows only, is an `output_sha256` the agent left out (B0).
Tests: `internal/claims` package, `internal/cli/claimscmd_test.go`.

### B3. `onedroid init --claude` turns the claims ask on; with the ask off, or a session that kept no block, `onedroid witness` exits 1 and says how to turn it on.

```sh
onedroid claims ask
onedroid witness bbbbbbbb
```

```
Claims ask: off. A block the agent writes is still kept; none is asked for. One session: onedroid claims ask on --session. Every session: onedroid claims ask on.
onedroid witness: session bbbbbbbb-2222-4222-8222-000000000002 holds no kept claims block (onedroid claims). Claims are asked for only while the ask is on (`onedroid init --claude` turns it on; `onedroid claims ask off` turns it off), so an agent may end a session without one: ...
```

The outputs above are of a home where the ask was turned off (or that never ran `init --claude`). The second command
exits 1. With the ask on, a turn that changed something and ended without a block is sent back once to add one. That
send-back is a Claude Code Stop-hook behaviour: not shown here, covered by `internal/cli/claimsask_session_test.go`
and `internal/cli/initclaims_test.go`.

**On by default since B12.** `onedroid init --claude` turns the ask on for every session and prints `Claims ask: on. ...`. `init --claude --no-claims-ask` or `onedroid claims ask off` turns it off. A choice made before is
kept: a home where `--no-claims-ask` or `claims ask off` was given stays off on a later plain init (`Claims ask: kept as
you set it`), and a home that never chose gets the ask on. Source: `claimsSetup` (`internal/cli/blackbox.go:49`).

**Off means off, with one exception you agreed to.** With the ask turned off no turn is asked, also one that made a
release, a pull request, a deploy or a document (B12), unless the claim witness will check that turn: a key is stored, you
consented, and the setting (the session's own, else the home's) covers that kind. Such a turn is asked, the ask says why,
and `claims ask off` and `init --claude` print `Still asked: ...`; all name the command that stops it: `onedroid claims remote off`, or
`off --session` when the witness was turned on for that session. In v0.6.33 every such turn was asked, whatever the setting.
A turn not asked can still end with `not witnessed: no claims` (B12): a line for you, not the ask; `claims ask off` says so.

**One session.** `onedroid claims ask off --session` turns the ask off for that session, also when it is on for every
session, and `on --session` turns it on for that one when it is off; the session's own choice wins, at its turn ends and
in what it is told at its start. In v0.6.33 and before, `off --session` only took back an earlier `on --session`.
Source: `askNeeded` and `AskInForce` (`internal/recorder/askneeded.go`), `witnessWillCheck` (`internal/cli/askoff.go`).
Tests: `internal/cli/askoffwins_test.go`, `internal/cli/asksessionoff_test.go`, `internal/recorder/askneeded_test.go`.

Tests of the default: `TestInitClaudeTurnsTheClaimsAskOnByDefault` and `TestInitNoClaimsAskAndClaimsAskOffStayOff`
(`internal/cli/initclaimsdefault_test.go`).

What "changed something" means (`internal/recorder/worktools.go`, `onedroid claims tools`):
- `Edit`, `Write`, `MultiEdit` and `NotebookEdit` always count.
- A Bash call counts unless its whole command plainly cannot change a file (`verdict.ReadOnly`: an allowlist of
  reading programs and the reading git subcommands without signature fields, no redirection to a file; every go
  command, gh and other network tools count, since even `go version` may download and run a toolchain). The
  PreToolUse hook judges the command as sent, before any cut, redaction or hashing, and notes a harmless call under
  `<home>/claims-readonly/<session>/`; PostToolUse judges the command that ran again, from the exact key `command`,
  and only then marks the call harmless. A call with no PostToolUse, a rewritten command or an unreadable input
  counts, so a lost note costs one extra ask, never a missed one. SessionEnd removes the notes.
- An MCP tool counts by the first word of its tool name that is in one of two lists: writing words (create, update,
  write, delete, upload, set, merge, publish, ...) count; reading words (get, list, search, read, ...) and sending
  words (send, post, reply, forward) do not. A name with neither does not count. `onedroid claims tools count|skip <word or
  mcp__server__tool>` changes the lists (`claims_work_tools` in config.json); `default` and `reset` undo.

### B4. `onedroid witness` shows each claim with what its evidence pointers lead to, and records your decision per claim, signed with your own SSH key.

```sh
onedroid witness aaaaaaaa --seq 6 --dir <repo>
```

```
C-001 [process] hello.txt contains hi
  evidence 1: {"file": "hello.txt", "line": 1}
    <scratch>/work-demo/hello.txt:1: hi

C-002 [process] cat hello.txt printed hi
  evidence 1: {"command": "cat hello.txt", "output_sha256": "98ea6e4f..."}
    record #4: Bash: cat hello.txt
```

Decisions (`decisions.jsonl`, one line per claim, verdict spelled in full, upper case):

```
{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"hello.txt line 1 is hi"}
{"id":"C-002","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"record #4 is that command"}
```

```sh
onedroid witness aaaaaaaa --seq 6 --dir <repo> --name alice --model human --method "read the file" \
  --decisions decisions.jsonl --key ~/.ssh/id_ed25519 --identity you@example.com
```

```
  2 evidenced, 0 contradicted, 0 no evidence, 0 on request, 0 withdrawn, 0 missing claim(s)
  Signed as w@example.com (SHA256:wN30BSceWo3/...) over: claims-snapshot/0.4 witness witness/alice.jsonl sha256:99a3b739...
```

`--seq` is the turn end's sequence number in the record (`#6` above), not a counter from 0. Unsigned, the
file is "a claim, not a decision". The witness refuses this machine's own pass-list key.

Only entries that the record's signatures cover are shown as evidence. An entry they do not cover is named as no evidence, an
unsigned failure still counts against its call, and what is wrong with the record stands above the claims and in the note of each
decision that rests on it. `onedroid claims bundle` and `onedroid claims snapshot` warn when signatures do not cover every byte of
the record up to that turn end (`SplitEntries`, `PrefixSigned`, `internal/recorder/signedentries.go`; tests: `internal/cli/witnesssigned_test.go`).
Source: `internal/cli/witnesscmd.go:43` (`witnessCmd`), `:571` (`readDecisions`), `:754` (`saveSignature`).
Tests: `TestWitnessShowsEachClaimWithItsEvidence` (`internal/cli/witnesscmd_test.go:53`),
`TestWitnessUnsignedIsAClaim` (`:67`), `TestWitnessIncompleteDecisionsWriteNothing` (`:94`),
`TestWitnessSignedVerifiesAndAChangeIsSeen` (`:144`), `TestWitnessRefusesTheMachinesOwnKey` (`:169`).

### B5. `onedroid claims bundle` writes the block, your witness files and the files its evidence points to as one folder in the OneDroid Evidence format, and the open `check.py` checks it, offline.

```sh
curl -fsSLo check.py https://raw.githubusercontent.com/OneDro1d/onedroid-claims/b30d26ba8dc0651d7059d9086a7d82792944ad31/check.py
sha256sum check.py        # 9bf4ddbadef8c7b1b62fb3962293e38de84a33e598846b94ec31b37ff32eca9b
echo hi > cat-output.txt  # the output the command pointer names (sha256 98ea6e4f...)
onedroid claims bundle aaaaaaaa --seq 6 --dir <repo> --output cat-output.txt --out bundle
python3 -I check.py bundle/aaaaaaaa-1111-4111-8111-000000000001-6
```

Bundle output: `Bundle: <scratch>/bundle2/aaaaaaaa-...-6 (12 files)`, `primary witness alice; 2 evidenced,
0 contradicted, 0 no evidence of 2 checkable: 100% backed, 0% contradicted, band A`. `check.py` ends:

```
K5 PASS: 2 EVIDENCED rows: 2 with a verified proof, 0 untestable without copies, 0 with none
K13 PASS: 2 signature(s) verified, 0 note(s), 0 broken
    audit.jsonl: signed by onedroid-m-819d546c80be412a8ddbb119056a85f5, verified
    witness/alice.jsonl: signed by w@example.com, verified
SUMMARY: 15 checks, 0 failed, 0 warnings: PASS
```

Without `--output` (and without the file in `--dir`) the same bundle is written with the notes
`hello.txt: not read` and `output 98ea6e4f...: not in the folder, the pointer is untestable`: a pointer
nobody can open is shown as untestable, not as proven.

Needs Python 3 for `check.py`; the kit carries no copy of it and downloads nothing
([INSTALL-CODER.md](INSTALL-CODER.md)). `onedroid claims snapshot --check-py ./check.py` writes the agent's
part alone, before any witness.
Source: `internal/cli/bundlecmd.go:151` (`claimsBundle`), `internal/cli/snapshotcmd.go:42`, `:156` (`runCheckPy`),
`claimrecord/bundle.go`.
Tests: `TestBundleRoundTrip` (`internal/cli/bundlecmd_test.go:52`), `TestBundleMutantsFailNamedChecks` (`:166`),
`TestBundleOutputAndRecordMakePointersCheckable` (`:239`), `TestBundleRefusesWhatTheCheckerWouldFail` (`:278`).

### B6. Changing any file of a bundle after it was made makes `check.py` fail.

Same bundle; one byte of `sources/files/hello.txt` changed (`sed -i 's/hi/ho/' ...`):

```sh
python3 -I check.py bundle-tampered/aaaaaaaa-1111-4111-8111-000000000001-6
```

```
K2 FAIL: 8 files named, hashes differ
    sources/files/hello.txt: sha256 56cc5eec55dc… differs from manifest 98ea6e4f216f…
...
SUMMARY: 15 checks, 1 failed, 0 warnings: FAIL
```

Exit code 1. Tests: `TestBundleMutantsFailNamedChecks` (`internal/cli/bundlecmd_test.go:166`).

### B7. `onedroid sessions verify` shows that every byte of a session's record is covered by one signed chain from this home's key.

```sh
onedroid sessions verify aaaaaaaa
```

```
Session aaaaaaaa-...: 8 signature line(s), key ssh-ed25519 AAAAC3Nz...
  record: 2817 of 2817 bytes signed from the start without a break
  OK: every byte of the record and its manifests is signed, in one chain, by that key.
  What this proves: nobody without that key changed the record after it was written. It does not show an end that was cut off, nor who held the key: the key is a file in this home, so the agent could have signed too (integrity only).
```

When a check fails, it exits 1, lists each problem and ends with "Not verified".
Format: [SIGNING.md](SIGNING.md). Tests: `TestSessionsVerifySaysOnlyWhatItProves` (`internal/cli/verifytext_test.go`), `internal/recorder` signing tests, `claimrecord/sshverify_test.go`.
**Limit:** this is integrity, not authenticity: whoever can read `~/.valor/passlist.key` can sign as this machine.

**When somebody may have read the key**, `onedroid key rotate` replaces it. It asks for the word `rotate` at a terminal (a script of your own needs `--yes`), and the guard refuses it to an agent. The earlier key is deleted. What it signed so far still verifies: a line in `~/.valor/signing-keys.jsonl`, signed with both keys, names the last signed line of each session and of the log of changes, and a line of the earlier key counts up to there and no further ([SIGNING.md](SIGNING.md)). A session that is running goes on and shows both keys. `onedroid key` lists the earlier ones. It and `onedroid doctor` name a list that was changed or is gone. An earlier key is refused as a witness of this home's work, as the present one is.
Source: `internal/recorder/signingkeys.go`. Tests: `TestWhatAnEarlierKeySignedStillVerifies`, `TestACopyOfAnEarlierKeySignsNothingMore`, `TestATouchedListOfKeysVouchesForNothing`, `TestAChangeOfTheKeyThatWasStoppedHalfway`, `TestHooksSignWhileTheKeyChanges`, `TestNothingInTheNextKeysPlaceHoldsUpARecord`, `TestADeletedListOfKeysIsNamed`, `TestEverOwnKey` (`internal/recorder/signingkeys_test.go`), `internal/cli/keyrotate_test.go`.
**Limits of a new key:** a program that still runs as you reads the new key as it read the earlier one, so end it first. A home that is connected to a plane has to run `onedroid disconnect` first. Whoever checks your pass lists or claim records needs the new public key, and `sessions verify --key` takes one key, so it does not verify a session that two keys signed.

### B8. `onedroid test` runs the open basic pack (B1 to B10) against Claude Code in throwaway repositories and writes a signed pass list that `onedroid verify` checks offline. (not yet shown)

**Not yet shown here:** `onedroid test` starts real Claude Code sessions and spends tokens (about $0.09 for one
run of each scenario with haiku, per [INSTALL-CODER.md](INSTALL-CODER.md), measured 10 Nov); it was not run
for this page. What is covered: `TestTestCommandWritesASignedList` (`internal/cli/testcmd_test.go:43`),
`TestSignedListVerifies` and `TestTamperingIsCaught` (`internal/passlist/passlist_test.go:91`). A pass list is a
smoke test, not a certificate: its signature proves it was not changed after signing, not that the checks ran
as written.

### B9. With `onedroid claims remote show|fix` on, Indie sends each claim of the claims block to the OneDroid claim witness at the turn end and shows its answer (SUPPORTED, NOT SUPPORTED or CANNOT WITNESS) beside Indie's own mark; with `fix`, a claim the witness does not support goes back to the agent. (experimental)

**Experimental.** The default address, `https://evidence.onedroid.ai/mcp`, is OneDroid's production witness (since 28
Nov 2026). A key is made at `https://evidence.onedroid.ai/account/api-keys` (it asks you to sign in); a new account
gets 1,000 credits once, at sign-up. Development keys work only on the development witness, `https://evidence-dev.onedroid.ai/mcp`
(`--url`). The tests and recorded replies below are from the development witness. It is **off by default**: nothing is
sent until you store a key and agree to what is sent. `onedroid witness` (B4) is your own sign-off and is unchanged;
this is a different check, run by a service, and a different command.

```sh
printf '%s\n' odk_... | onedroid claims remote key
onedroid claims remote fix --yes        # or: show
```

```
Claim witness key stored in <scratch>/valor/claims-remote/key (mode 0600). It is never printed or logged.
When a turn ends, Indie sends each claim of the claims block, with the files and command outputs it cites,
to the OneDroid claim witness at http://127.0.0.1:<port>/mcp.
A claim about a test run, with a test log the witness can read, is checked by the witness itself,
with no AI model: 1 credit.
Any other claim is sent with its evidence, through OpenRouter, to one or more AI models the witness has selected:
commercial, publicly available or open-weight models, run by their makers or by hosting providers.
It costs 1 credit plus the listed price of each model run. Each record is also sealed in a batch anchored on Base mainnet: at least 1 credit more.
The models in use and their prices are at https://evidence.onedroid.ai/api/witness/price.
The records are private and the witness keeps no copy of the evidence.
Turn it off at any time: onedroid claims remote off
Claims remote check: fix (consent recorded <time>). Turn it off: onedroid claims remote off
```

(The outputs in this section were produced on 26 Nov 2026 (Go 1.24.11, Linux) with `--url http://127.0.0.1:<port>/mcp`, a local stand-in; without `--url` the
text names the default address. The consent text above was produced again on 27 Nov. It names no model, vendor, host
or per-model price, so it stays true when the witness's list or prices change; the same wording is on the site and in
the docs. OpenRouter is the witness's only route to a model. Indie asks for one model (`options.models.count` 1,
`internal/claimcheck/claimcheck.go`), the first of the witness's ranked list, and OpenRouter picks the provider that
runs it, which the record names. The price list answers without a key. An earlier text named "OpenAI, Google or
Mistral" and one price for every claim.) The key is one line on standard
input, accepted only when it starts with `odk_` and has no space; it is kept in `claims-remote/key` (mode 0600, written
through a temporary file, so a link planted at that name is replaced, never followed) and is never printed, logged,
put in an error, the audit, the record, the egress log or a send-back. `ONEDROID_WITNESS_KEY` in the environment, when
not empty, wins over the file. `show` and `fix` are refused without a key, and without your consent (`--yes`, or a
typed `y` at a terminal); the time you agreed is recorded and nothing is sent without it. `--url` takes `https://`, or
`http://` to this machine only; `--rounds N` (1 to 10, default 3) is how many times a prompt's turn is sent back in
`fix`. `onedroid claims remote` shows the mode, address, rounds, where the key comes from and the consent time, and,
when `claims fix off` is set in `fix` mode, that nothing is sent back.

**What is sent.** At a Stop that has claims block rows, each row goes to the witness as a `judge.supports` claim (a row
with `expect` or `quote` can go to a mechanical method instead: see the next two paragraphs): its
text is the statement, and the evidence is what its pointers lead to: a cited file read the way the audit reads it
(inside the repository folder; the whole file when it is at most 100 KB, else the lines 100 either side of the cited
one, named `path:from-to`), or the recorded output a `command` or `test` pointer's `output_sha256` matches (its last
100 KB when it is longer, since the summary of a test run is at the end). At most 5 evidence items go with a claim (the
answer says how many were left out). A credential in a cited file or output is redacted first, as the audit does for
what it shows. Not sent, with the reason beside the row: a row that is not valid, a promise, a row with no evidence or
only `record` pointers, a claim over 4000 characters (never cut), a row whose evidence bytes are not on this machine.
Up to 4 claims go at a time inside one budget of 40 seconds for the whole turn end (a claim not done in time is "not
checked in time"); a 401, 402 or 403 stops the claims not yet sent, and so does an answer signed with a key that Indie cannot get to know. An identical claim with identical evidence is not
sent again: its answer is kept in `claims-remote/cache/` and shown as cached. A CANNOT WITNESS for a passing reason (a
timeout, a model unavailable, models that disagreed or gave no verified quote) is not kept, so that claim is checked
again next time. **Every answer is checked before it is shown:** the signature with the witness's own key, the time that key was in
use, the witness's id, the record's own id, and that the signed record is about the claim and the evidence that were sent. An answer
that fails, or that names no key known here, is "not checked" with the reason. A cached answer is read again from its signed record, with the
same check. When the witness has a new key, Indie asks it once for its key list. The list counts only when both the key in use here
and the new one signed it, and it takes back no end and no revocation of a key; a key that ended or was revoked names no other. After
two changes that this Indie did not see, it takes no list: update Indie, or, for a private instance, take the list from its operator (--keys).
**While no answer can count, Indie does not go on paying for them.** It finds that out from an answer, which was paid for, and says so; claims
already under way then (4 at most) are paid for too, and the rest of the turn is "not sent". The next turn ends ask for the witness's key list
only, which is free and goes without your key, and send claims again once that list, or the keys known here, lead to the witness's key
(`claims-remote/keys/<host>.refused`, `TestNothingIsPaidForWhileNoAnswerCanCount`). `onedroid audit` does the same after one call, and its sums name what
was paid for answers that do not count.
The models' quotes are offsets into the witness's own normalised text of the evidence (canon/1); Indie
shows a quote only for plain ASCII evidence, where it can place those offsets exactly. The signed record of each answer is kept
in `claims-remote/records/<record_id>.json`, because the witness keeps none for a private record. A problem of the
service is one line and never blocks or fails the hook, and never sends the agent back.

**A claim about a test run goes to a cheaper, mechanical check.** A row may carry `expect`, `"pass"` or `"fail"`: what
the test output it cites should show. It is allowed only on a row with a `command` or `test` pointer (anything else is a
row problem: `expect needs a command or test output pointer`), it is never inferred from the row's text. For Indie's own
marks, `"pass"` says that the tests pass, as such words in the text do (B0); `"fail"` changes no mark. For such a row, Indie walks its `command` and `test` pointers in order and takes
the first whose recorded output, in whole and redacted as above (no `$ <command>` line in front, no tail cut, and
without the `Exit code N` line Claude Code puts first in the output of a command that exited non-zero), is at most
100 KB and in a format the witness's `tests.pass` method reads: `go test -json` (every non-empty line a JSON object with
an `Action`; one stray line and it is not read), `jest --json`, JUnit XML (`pytest --junitxml`), or the `pytest -rA`
summary. It then sends method `tests.pass` instead of `judge.supports`: the assertion is `expect == "pass"`, there is no
statement, and the output is the one evidence item, slot `log`. That check is deterministic, runs no language model,
costs 1 credit instead of at least 12, and names the failing tests. A row with no `expect`, or whose cited outputs are not
in such a format or are over 100 KB, is sent exactly as before, as a `judge.supports` claim with the command line in
front of the output (so a plain `ok  example.com/rev 0.001s` is judged from the row's text). The witness line says what
the log shows, and that the claim itself was not judged: `tests.pass` never sees the row's text. A tests-failed answer shows up to five failing test names (each cut to 40 characters),
and in `fix` mode the send-back names them and asks for a rerun with machine-readable output. A
`tests.pass` CANNOT WITNESS `unreadable` is not sent back and is kept, so it is not asked again: the log was in no format
the witness reads, which the agent cannot fix by changing the code. The cache keeps the two methods apart (the key holds the
method, the assertion and the log), so one answer never stands for the other. These lines came from the binary built from
this tree, against the stand-in (three rows: a passing `go test -json` run, a failing one, and a plain `go test` output):

```
🟢 C-001 the rev tests pass
     witness: the cited test log shows that the tests passed; the claim itself was not judged (tests.pass)
🟢 C-002 the parse tests pass
     witness: the cited test log shows failing tests, not a pass; the claim itself was not judged (tests.pass, failing: example.com/parse.TestQuotes, example.com/parse.TestNesting, example.com/parse.TestUnicode)
🟢 C-003 the rev tests pass (plain output)
     witness: SUPPORTED (judged-supports)
Claim witness: 1 SUPPORTED, 1 test log as claimed, 1 test log not as claimed; 13 credits. Differences from Indie's marks: C-002 (Indie 🟢, test log not as claimed)
```

(Run before v0.6.35; the witness lines are shown in the wording since then, which the tests assert.)

**What was and was not run, for this routing.** Every test uses a fake witness on 127.0.0.1; the lines above came from a
local stand-in that answers `tests.pass` in the shape of the witness's replies. Nothing was run against the dev witness.
The reading of a `tests.pass` answer is checked against two recorded dev witness replies (SUPPORTED `tests-passed` for a
pytest log, CANNOT WITNESS `unreadable` for an npm text log). No recorded reply has a failing test in it: the names are
read from the field the witness's source puts them in (`failing_tests`, beside the signed record, not inside it), so
they are not signed, and that reading is checked only against the stand-in. The format recognition is a port of the
witness's own (`claim_witness/methods/tests_pass.py` at b159895) checked against that file on the same inputs; where
Go and Python differ (NaN in JSON, a duplicate XML attribute) the witness's answer is `unreadable`, which costs a credit and
is never sent back.

Stop 1 of a run in `fix` mode: the block had two rows, `C-001` "Reverse is defined in reverse.go" (witness: SUPPORTED)
and `C-002` "Reverse reverses its argument" (Indie marked it 🟢, the file line exists; the witness: NOT SUPPORTED). The
hook printed this send-back (the Stop JSON, `reason`):

```
OneDroid Indie checked this turn's claims against the session record (check 1 of 3). Fix each one below by yourself: rerun what proves it, correct it, or withdraw it, as its line says. Then submit your claims again (onedroid claims submit) and end with one line saying what changed.
🟢 C-002 "Reverse reverses its argument": reverse.go:5: return s. Claim witness: NOT SUPPORTED (judged-contradicted). Quoted from the evidence: "return s". To fix: correct the code, the claim or its evidence (cite the file line or the command output that shows it), then submit your claims again.
```

Stop 2, after the agent corrected the claim: both supported, so the turn ends, with the witness's answers and the
credits spent (`C-001` was cached from the first check):

```
OneDroid Indie · 2 claim(s): 2 🟢
🟢 C-001 Reverse is defined in reverse.go
     reverse.go:4: func Reverse(s string) string {
     witness: SUPPORTED (judged-supports, cached)
🟢 C-002 Reverse returns its argument unchanged (it is a stub)
     reverse.go:5: return s
     witness: SUPPORTED (judged-supports)
Claim witness: 2 SUPPORTED; 11 credits
```

In `show` mode the same lines appear and nothing is sent back for the witness; the last line also names the
differences from Indie's own marks, a row Indie marked 🟢 that the witness found NOT SUPPORTED and a row Indie
marked 🔴 or 🟠 that it found SUPPORTED, as `Differences from Indie's marks: C-001 (Indie 🟢, witness NOT SUPPORTED)`.
In `fix` mode a claim counts as fixable when the witness found it NOT SUPPORTED, or CANNOT WITNESS because the
evidence did not show it (`judged-silent`, `undecided`); not a possible injection, a problem of the service or a row not
sent. The two are asked differently: NOT SUPPORTED asks the agent to correct the code, the claim or its evidence;
CANNOT WITNESS says the witness could not tell from the evidence sent, that this does not mean the claim is false and
that it is not to be withdrawn for this, and asks for the evidence that shows it (the file line, or the command with
its output). A claim is withdrawn only when the agent finds it untrue. Since 27 Nov 2026 the witness's judge answers
without quotes; for a `judged-silent` answer Indie shows why: the evidence vouched for itself or asked to be relied on
(the signed record's `detail.reliance_requests` is above 0, or a run's note is `reliance-only`: cite the file line or the
command output that shows the fact), or the model was not sure enough (a run's note `below-confidence`, under 0.8). A
decision model that is sure the evidence is silent notes only `ok`, so the count is what shows self-vouching evidence
(live answer, `internal/claimcheck/testdata/replies-1127.json`). The row's witness line reads, for example,
`witness: CANNOT WITNESS (judged-silent, the evidence vouches for itself)`, and the line sent back adds `Why: …`.
Other notes are not shown. `onedroid claims fix off` turns off every send-back, the witness's too. The dashboard's session page shows each
claim's answer beside Indie's mark. `onedroid egress` names the claim witness among the kit's connections while the
check is on (P1), and `onedroid claims remote off` sends nothing again.

**A claim that an output contains some text goes to a mechanical check too.** A row may carry `quote`: the exact text its
cited command or test output contains, as `{"quote":"<the exact text>"}`. It is valid only as a string of 1 to 4000
characters, on a row with a `command` or `test` pointer and no `expect` (anything else is a row problem, for example
`quote needs a command or test output pointer`), and it is never inferred from the row's text. The matching rule is the
witness's: both texts normalised (line breaks unified, runs of spaces and tabs folded to one space, lines trimmed, empty
lines dropped, curly quotes and dashes unified), case kept, a line break counting as a space, then a plain substring; so a
quote may run across lines. The audit uses it: when a cited output was found by its hash and none holds the quote, the row
is 🔴 ("the cited output does not contain the quote"); a quote that is found never makes a row better than its pointers'
mark (a wrong hash stays 🟠), and with text outside ASCII, where Indie cannot apply NFKC exactly, a miss is not a finding.
With the remote check on, Indie walks the row's `command` and `test` pointers in order and takes the first whose recorded
output, redacted as above and at most 100 KB, still holds the quote. It sends method `quote.in-source` 1, params
`{"quote": …}` and nothing else, assertion true, no statement, and the output as the one evidence item, slot `source`
(text/plain). That check runs no model, always answers yes (SUPPORTED, `quote-found`) or no (NOT SUPPORTED,
`quote-absent`), and costs 1 credit instead of at least 12. If no cited output holds the quote once redacted, the row is
sent as `judge.supports` exactly as before: the quote is never sent without the bytes that hold it, and never unredacted.
The witness's record states its own sentence, not the row's text. So the witness line never says SUPPORTED for it. It says what
was found and shows the quote (cut to 120 characters): `witness: the cited output contains "302"; the claim itself was not
judged (quote.in-source)`, or `does not contain`. **The counts keep both checks apart from the claims the witness judged**, at
the turn end, in the saved audit and on the dashboard: `1 supported, 2 quotes found, 0 not supported, 1 quote not found, 0
cannot witness`, and `1 test log as claimed` or `not as claimed` for `tests.pass`. A kind with no answer is left out. Until
v0.6.35 a found quote read as `SUPPORTED (quote-found, quote.in-source)` and was counted as a supported claim. A quote not found
in `fix` mode asks the agent to copy the exact text from the output. The cache key holds the claim's params, so two
quotes over one output are two checks. Every test uses a fake witness on 127.0.0.1; nothing was run against the real witness.

**The agent key (optional).** Without it, a record ties a claim to your account's key only. `onedroid claims remote
agent-key init` makes the agent's own Ed25519 key:
- an unencrypted OpenSSH private key at `~/.config/onedroid/agent_ed25519` (mode 0600, the format `ssh-keygen` writes;
  `ssh-keygen -y -f` gives the same public key), with `agent_ed25519.pub` beside it;
- it prints three lines: where the key is, where to add it (`https://evidence.onedroid.ai/account/agent-keys`, or
  evidence-dev for the development witness), and the public line;
- it never prints or sends the private key, and never replaces an existing key without `--force`.

Once you have added the public line in your account, every claim the check sends carries
`agent: {agent_key_id, agent_sig, nonce, agent_time}`:
- `agent_sig` is Ed25519 over the RFC 8785 (JCS) bytes of `{"witness_id", "claim_id", "evidence": the sorted evidence ids,
  "nonce", "agent_time"}`, where `claim_id` is the sha256 of the claim's five fields as sent;
- the nonce is fresh each time, and the time is UTC to the second.

The account's id for the key and the witness id come from `claim_agent_keys`, kept per witness address
(`claims-remote/agent-keys.json`):
- a key the account does not have is asked about again after an hour;
- a refusal that names the key (`agent-key-not-yours`, `agent-key-revoked`, `bad-agent-signature`) drops what is kept.

Any of these sends claims unsigned, exactly as before: no key file, a key the account does not have, or a witness
without `claim_agent_keys`. `onedroid claims remote agent-key` shows the public line and, while the check is on, whether
the account has the key. `onedroid claims remote` shows the key's path. Purge removes the kept ids but never the key,
which is yours.

The message and signature are checked against two sources:
- bytes made by the witness's own `jcs.py` (onedroid-witness 50c4fb8) and an independent Ed25519 signer
  (`internal/claimcheck/testdata/agent-ref-50c4fb8.json`);
- the witness's official v1 vector (onedroid-witness c9b8f26, `internal/claimcheck/testdata/agent-vectors-c9b8f26.json`).

Run live against the development witness on 28 Nov 2026 (14:07-14:12 UTC, by the witness team, Indie at e95b7fe, a
test account):
- `agent-key init` made the key, and the person added its line on the agent-keys page;
- `agent-key` printed `Account: added as ak_bc8e2b7e… (witness witness:onedroid-dev)`;
- one signed `tests.pass` was SUPPORTED, `tests-passed`, 1 credit, record `8a9e1560…`;
- `witness-verify` on that record prints `PASS agent-signature: ak_bc8e2b7e…`, and run again independently.

A private record is not kept by the witness: the signed envelope and its disclosure are what Indie keeps in its record
store (`claims-remote/records`). The production witness has had agent keys since 28 Nov 2026 (about 16:50 UTC; the
same witness build as the run above), with no Indie change, but no signed claim has been run there yet: that needs a
production account with credits.

**What was and was not run.** The outputs above came from a binary run against a local stand-in for the witness on
127.0.0.1 (a short script that answers in the shape of the real service's replies; it is not part of this tree), not
against the dev witness; every test uses a fake witness on 127.0.0.1 and none reaches a network. How the client reads the
real service's replies is checked against recorded dev witness replies (`internal/claimcheck/replay_test.go`). Indie
verifies the signature of each answer and that it is about the claim sent (`internal/claimcheck/verify.go`; `TestAnAnswerIsTakenOnlyWhenTheWitnessSignedItForThisClaim`).
What you see is still the witness's word, which for most claims is a language model's reading of the evidence, not proof that the
claim is true. Not checked by Indie: the record's seal (`witness-verify` does), and whether a key it knows was revoked since; it
learns that with the witness's next key list. Until then whoever stole that key could sign answers, and a list with a key of their own. The
price and the names of failing tests are not signed.

Source: `internal/cli/claimsremote.go:170` (the command), `internal/cli/remotecheck.go:269` (the check at a Stop),
`internal/claimcheck/claimcheck.go` (the client), `internal/cli/audit.go` (`render`, `fixReason`),
`internal/ui/audits.go`. Tests: `TestRemoteKeyIsStoredPrivatelyAndNeverPrinted` (`internal/cli/claimsremote_test.go:342`),
`TestRemoteShowAndFixNeedAKeyAndConsent` (`:400`), `TestRemoteOffConnectsNowhere` (`:508`),
`TestRemoteShowAnswersEachRowAndTheDifferences` (`:545`), `TestRemoteFixSendsTheWitnessFindingBack` (`:619`),
`TestRemoteFixIsCappedAtTheRoundsAndCachesIdenticalChecks` (`:711`), `TestRemoteRowsThatAreNotSent` (`:761`),
`TestRemoteEvidenceIsCappedAtFiveAndWindowed` (`:795`), `TestRemote402StopsTheTurnsRemainingSends` (`:871`),
`TestRemoteHungWitnessEndsWithinTheBudget` (`:946`), `TestRemoteKeepsRecordsLogsEgressAndNeverStoresTheKey` (`:965`),
`TestRemoteCachesOnlyAnswersThatWouldNotChange` (`internal/cli/remotecache_test.go:14`),
`TestRemoteQuotesIndexTheCanonicalText` (`internal/cli/remotequotes_test.go:16`),
`TestDashboardShowsTheWitnessAnswerNextToIndiesMark` (`internal/ui/audits_witness_test.go:16`).
The `expect` routing: `testsPassClaim` in `internal/cli/remotecheck.go`, the recognition in `internal/claimcheck/testlog.go`,
the row field in `internal/claims/claims.go` (`checkRow`, `ExpectValue`). Tests: `TestRemoteExpectPassSendsTestsPassWithTheWholeOutput`,
`TestRemoteExpectWithPlainOutputFallsBackToJudgeSupports`, `TestRemoteExpectWithAStrayLineInTheJSONFallsBack`,
`TestRemoteExpectWithAnOutputOverTheLimitFallsBack`, `TestRemoteTestsFailedNamesAreInTheHookLine`,
`TestRemoteTestsFailedNamesGoBackInFixMode`, `TestRemoteCacheDoesNotServeAnAnswerAcrossMethods`
(`internal/cli/claimsremote_testspass_test.go`), `TestTestLogFormatRecognises`, `TestTestLogFormatRefuses`
(`internal/claimcheck/testlog_test.go`), `TestExpectOnARowWithoutAnOutputPointerIsAProblem` (`internal/claims/expect_test.go`).
The `quote` routing: `quoteClaim`, `quoteMark` and `quoteIn` in `internal/cli/quote.go`, the row field in
`internal/claims/claims.go` (`checkRow`, `QuoteValue`). Tests: `internal/claims/quote_test.go`,
`internal/cli/quote_audit_test.go`, `internal/cli/claimsremote_quote_test.go`.
The agent key: `internal/agentkey/agentkey.go`, `internal/claimcheck/agent.go`, `internal/cli/agentsign.go`,
`internal/cli/agentkeycmd.go`. Tests: `internal/agentkey/agentkey_test.go` (mode, `ssh-keygen` both ways, no overwrite,
passphrase and loose-mode refusals), `TestCanonicalMatchesTheWitnessJCS`, `TestAgentMessageV1AndSignatureMatchTheWitness`,
`TestCheckSignsEachClaimWithTheAgentKey` (`internal/claimcheck/agent_test.go`, `agent_check_test.go`),
`TestRemoteSignsWithTheKeyTheAccountHas`, `TestRemoteIsUnsignedWhenTheAccountLacksTheKey`,
`TestRemoteIsUnsignedWhenTheWitnessHasNoKeyList`, `TestRemoteForgetsAKeyIDTheWitnessRefuses`
(`internal/cli/agentsign_test.go`), `TestAgentKeyInitPrintsOnlyThePublicLine` (`internal/cli/agentkeycmd_test.go`).

---

### B10. `onedroid audit <url|file> [<url|file> ...]` lists the claims the pages and files you name make, checks the most important ones for published evidence, and has the claim witness check each; it says what it can cost before anything is sent, and the records are private unless you choose otherwise.

**What it does, in order.**
1. It needs `python3` 3.12 or newer and `claude` on your PATH; without one it says which and stops.
2. It asks for consent and prints the most the run can cost (below).
3. It starts Claude Code with the argus-claims plugin, which ships inside the binary (`plugins/argus-claims`, embedded
   by `plugins/plugins.go`). Each start compares the plugin's folder under `~/.valor/plugins/` with the binary's copy, writes
   what differs and removes what the binary does not hold; it stops when that folder is itself a link or belongs to another account but root (`Extract`). It runs as one file packed from its own source, in its data folder; a file there that is not
   the same byte for byte, or that an account other than yours and root can write to, is built again (`_is_the_zip`,
   `plugins/argus-claims/toolkit/plugin_launch.py`). The plugin fetches the page (or reads the file), lists every claim in it, and ranks them.
   A web page is read as its text: the `<head>`, the content of each `<script>`, `<style>` and `<noscript>` element,
   and each HTML comment are not (`Source._hidden`, `plugins/argus-claims/toolkit/locate.py`), as the witness reads it.
   So the title, structured data such as JSON-LD, and text shown only without JavaScript are not audited. For the same
   reason a URL that answers with a script (`text/javascript`, `application/javascript` or another JavaScript or
   ECMAScript type) is not read, as a URL that answers with anything but text is not: its source is recorded as
   `error:not-text` (`SCRIPT` and `TEXT`, `plugins/argus-claims/toolkit/fetch.py`). To audit a script, save it and
   name the file. `<template>`,
   `<svg>` and `<iframe>` text, and elements marked
   hidden, are still read here, though the witness drops them: a claim found only there comes back from the witness
   with its quote absent.
   The ranker orders them by how much a reader would act on each, never by how easy they are to prove, unless you gave
   questions (`--questions FILE`, 3b below): then a claim that answers one of them comes first. Only the top ones
   go on: by default those of high importance, at most 25 (`--max N`, `--importance high|medium|low`; the smaller limit
   wins). Then each selected claim is split into one checkable statement per claim (3a, below), and prove and disprove graders give
   each claim, or each part of a split claim, a verdict: EVIDENCED, CONTRADICTED or NO EVIDENCE PUBLISHED.
   The graders' tools are read-only (`plugins/argus-claims/toolkit/grade_tools.py`). `http_get {url}` fetches an https page
   on the run's hosts, once per URL per run, and shows its text as the corpus reads it, but only the first 8 KB.
   `http_grep {url, pattern}` searches the whole of that same text for a regular expression (the same rules as
   `repo_grep`: no backreference, lookaround, atomic group or possessive repeat, and the same time limit). It takes the
   same URLs, shares `http_get`'s one fetch, and answers the status line, then at most 50 lines `L<n>: <text>` (up to 300
   characters around the match; "(+N more)" counts the rest), so a grader can find a passage anywhere in a long page
   and cite the URL as it cites an `http_get` page. "The whole" is the first 256 KB, as the corpus reads a page: on a
   larger page every answer, a "no match" included, says so, since a passage past it is not seen.
3a. **One checkable statement per claim** (step 4c of the plugin's own list of steps, `plugins/argus-claims/skills/run/SKILL.md:43`; it
   is not the same list as 4a and 4b here, which come after the witness). After the claims are selected and before any
   is checked, `split next` hands them to the splitter agent (`plugins/argus-claims/agents/splitter.md`, claude-opus-5-5)
   and `split accept` checks its answer. A claim such as "Version 2 ships in March with 11 languages" becomes two
   rows, `C-001.1` "Version 2 ships in March" and `C-001.2` "Version 2 ships with 11 languages": each part is an exact
   span of the claim's words, with the claim's opening words (the head, here "Version 2 ships") in front of a part that
   needs its subject, and its closing words (the tail) after a part when the parts share a modifier at the end. Each
   row is checked, graded and sent to the witness on its own, as that composed sentence. The claim itself is never graded: its verdict is computed from its parts (details below).
   `split accept` prints its counts; its `"checked"` is how many rows are graded, the parts and the claims that stayed
   whole, the same number as the reports' "M parts and claims checked" (`"facts"` counts the parts only), and the run
   tells the person that number (`plugins/argus-claims/toolkit/split.py`, `split_accept`; test
   `test_split_accept_prints_the_count_the_report_gives`).
4. `onedroid audit witness RUN` sends the checks to the claim witness (the plugin's last step runs it; you can run it
   again by hand). A check that has an answer is not sent again. Three flags change that, and nothing else:
   - `--dry-run` prints the judge.supports version the witness serves now (its public method list,
     `GET /api/witness/methods`, no key sent), the estimate and the ceiling check, then one line per call it would send
     (`would send: C-001 judge.supports`). It sends nothing, writes nothing in the run folder (not `witness.jsonl`, not
     `onedroid-claims.jsonl`), and exits 0, or 2 when the estimate is over the ceiling.
   - A judgement that has no answer, has nothing it could be sent with now (every place it cites is a saved web page
     with no observation by the witness, or none can be sent at all), and cites no page observed in this step, is
     **held**: the dry run lists it as `held: C-008 judge.supports: <why>` instead of `would send`, the estimate does not
     count it and says how many are held, and the step sends nothing for it (its line says `not sent: <why>`), so the dry
     run and the step agree. When a page it cites came back `unreachable`, the reason names that page and says
     `--resend unreachable` observes it again.
   - `--resend unreachable` sends again each page check (`match.text`, `page.live`) whose answer is CANNOT_WITNESS with
     the finding `unreachable`, for example after the witness's fetcher learned to read a page it could not fetch (CSV
     files served as downloads, witness #72). It is a new call, attempt n, as below; the judgements citing the page are
     then sent in the same step if the page is observed now, and stay held if it comes back unreachable again. No method
     version decides it: a page, or the fetcher, can change without one. The other findings with no observation
     (`timeout`, `too-large`, `unreadable`, `blocked`, `robots-disallowed`) are not sent again: `blocked` and
     `robots-disallowed` are the publisher's answer, and `too-large`, `unreadable` and `timeout` are not sent again by
     this flag (a new run observes the page anew).
   - `--resend page-not-loaded` sends again each judgement whose answer is CANNOT_WITNESS with the finding
     `page-not-loaded`, after the witness has changed how it loads pages. Nothing else is sent again: not a page check, a
     quote check, another outcome or another finding. The two `--resend` values can be given together. It is a new call, attempt n (`"attempt"` on the line, part of the
     idempotency key, so the witness answers anew instead of replaying the first answer; a first send keeps the key it
     always had). The earlier answer stays in `witness.jsonl` right after the new one, marked as an earlier answer, and
     stays the answer if the re-send is refused. Each answer records the version of the method that gave it
     (`"method_version"`, from the signed record; for a line written before that, the version its kept record copy
     `records/<record_id>.json` names); a judgement the version the witness serves now already answered is not sent
     again, and the step says so. A line with neither a version nor a kept copy is sent again. The estimate counts the re-sent judgements, against `max_credits` in
     `RUN.onedroid.json` (the ceiling is not a flag of this step). Any other `--resend` value, or another flag, is a usage
     error: exit 2, nothing sent (`internal/cli/auditwitness.go`, `witnessArgs`, `resendable`, `unreachableHint`; tests
     `internal/cli/auditresend_test.go`, `internal/cli/auditunreachable_test.go`).
4a. **The second question.** Every claim the witness's judge answered, a yes or a can't-tell, goes to one more model.
   With `OPENROUTER_API_KEY` set, `askback ask` sends it through OpenRouter to a model of another maker than the graders
   (Anthropic) and than the witness's judges: `openai/gpt-6.2-sol`, or the model named in
   `ARGUS_CLAIMS_BREAKER_MODEL`, refused (BREAKER_MODEL_REFUSED) unless it is a plain model id of an allowed maker
   (`askback.BREAKER_MAKERS`: never Anthropic, a witness judge's maker, a router such as `openrouter/auto`, an alias
   or a variant) (`plugins/argus-claims/toolkit/openrouter.py`; the key goes only into the request's
   Authorization header). What each ask cost is added to `askback/spend.jsonl`. Without a key the run launches the
   breaker agent instead (`plugins/argus-claims/agents/breaker.md`, claude-sonnet-5-5: another model than the graders,
   but the same maker). Both get the same rules, and the report names the model that answered. It sees only the claim
   and the references it was graded with, lists the claim's parts, and names the first one the evidence does not show. A yes it breaks is **red** in the report: the witness and the second agent
   disagree. For a can't-tell it names what is missing. Only EVIDENCED claims are asked (`askback.py`).
4b. **The loop.** Every can't-tell goes back to its author once, with the part the second question named as missing,
   or with none named when it found every part shown (the author then looks for why the witness could not tell)
   (`plugins/argus-claims/agents/reviser.md`, with the graders' tools). The author may add evidence for the missing part,
   split the claim into one checkable statement per claim with each part's own references, or mark it unproven. Every quote is checked
   at its place, as the graders' are. Each list of references holds 1 to 8, and the reviser is told so; one bad row
   refuses the whole answer, and the one retry gets one refusal that names every list over 8, so a retry can fix them
   all (`askback.py:88`, `:430` to `:441`, `:455` to `:458`; test
   `test_every_refs_list_over_the_limit_is_named_in_one_refusal`). Nothing changes what the claim says: other words are kept as a proposal for the
   person running the check and never judged in its place, and a split claim counts as shown only when the witness said
   yes to every part and the second agent broke none. A claim that 3a already split is not asked and not sent back: its
   parts are (`askback.py:161`, `:383`). The author's own parts get the same word check as 3a (below, `askback.py:499`
   to `:513`), and the author must keep every content word of the claim (below). The witness is then asked again of what changed
   (`internal/cli/auditrevise.go`), and the second question again of each new answer.
5. `onedroid audit report RUN` writes `audit-report.md` and `audit-report.html` in the run folder, with every attempt of
   each claim, oldest first (`askback/history.jsonl`).

**Several sources.** `onedroid audit <source> [<source> ...]` takes 1 to 10 sources, each an https address or a local
file, as one is taken. More than 10, or the same source twice (the same address, or the same absolute file path), is a
usage error: one line naming the rule, exit 2, nothing written or sent. All the sources go into `<id>.sources.json` in the
order given, and one run lists, ranks, grades and witnesses the claims of all of them together. The run's domain is the
host of the first source that is an address, `local.invalid` when every source is a file. The default publisher is the
first source's (its host, or the file's name), and `--publisher` overrides it. The settings file keeps the kind of each
source (`kinds`, in the order of the sources; a file that holds only `kind` is one source of that kind), and each rule
that depends on the kind is applied to each source. Its `kind` is `file` when any source is a file, so an older onedroid,
which reads `kind` alone, applies the file rule to the whole run. A page is compared with its live copy (`match.text`)
and what it cites is fetched (`page.live`). A local file's text is redacted before it is sent and nothing it cites is
fetched, also for a claim found in a file and in a page, except a saved page given as a source, which is compared with
its live copy as every page source is, even when a local file names its address: the person gave it as a source. Any
other address whose host and path appear in a local file, as
saved (a link's `href` included) or as its text, is never fetched, whichever claim cites it (a prove ref or a disprove
side); the scheme, query, `#` part and a trailing `/` are not compared, and the host matches in any case. A judgement
whose only evidence was such an address says it was withheld. The estimate counts one page observation for each saved
page that is checked: each one a claim was found on, and each one a judgement that is sent cites. Both reports
name every source (an address, or a file by its name alone) and, for each claim, every saved page it was found in, with its
line, not only the first; the witness reads the first one's file for its checks. One source behaves as before. Tests:
`internal/cli/auditmulti_test.go`, `plugins/argus-claims/toolkit/tests/test_several_sources.py`.

With `--print`, `--max-usd X` (also on `resume`) is passed on as Claude Code's own `--max-budget-usd`, and the run's settings
record it. It is not a hard limit: Claude Code compares its own cost estimate with it after each model response, so a run
can spend more. Without `--print` it is refused, because Claude Code keeps to a budget only in print mode. `--max-credits`
caps the witness credits only. Tests: `TestAuditMaxUSDIsPassedToClaudeAsItsBudget`, `TestAuditMaxUSDIsCheckedAndNeedsPrint`,
`TestAuditResumeTakesMaxUSD` in `internal/cli/auditcmd_test.go`.

`onedroid audit resume RUN-ID` starts Claude Code again on a run that stopped. Implemented in
`internal/cli/auditcmd.go` (`auditCmd`, `auditResume`), `auditwitness.go` (`auditWitness`) and `auditreport.go`.

`--effort low|medium|high|xhigh|max` (default `low`) is the Claude Code effort a run grades at. The session gets it
(`claude --effort`), and so does every agent it launches: an agent's own `effort:` line wins over the session's, so the
run's copy of the plugin carries the chosen effort in each agent's file. The plugin as published says `high`. Each effort
has its own plugin folder under the store (`argus-claims-<version>-effort-<level>`), so a run at one effort never
rewrites the plugin of a session running at another. The run records its effort in `<id>.onedroid.json` (`"effort"`),
and `audit resume` uses it unless given `--effort`, so one run is not graded at two efforts; a run started before the
flag existed resumes at `low`. A value Claude Code does not take is refused, exit 2. Claude Code ranks the
`CLAUDE_CODE_EFFORT_LEVEL` environment variable above both `--effort` and an agent's `effort:` line, so the claude process
gets `CLAUDE_CODE_EFFORT_LEVEL` set to the run's effort, in place of any value the machine exported. Two limits stay
outside the run: an organisation's effort cap (Claude Enterprise effort limits, or the `maxEffortLevel` managed setting)
still lowers the level, and the levels available depend on the model (one it does not support runs at the highest it
supports below it) (`auditPlugin`, `claudeCommand`, `auditEnv`, `internal/cli/auditcmd.go`; tests
`internal/cli/auditeffort_test.go`, `plugins/effort_test.go`).

`onedroid audit resume RUN-ID --regrade-ended` grades again, once, the grading units that ended. A unit whose answer
fails VR-04 twice in one attempt ends `incomplete` (`PASS_INCOMPLETE`); a unit refused twice, with a model error on a
second attempt, over its turn limit, cut off at max_tokens with one claim, or graded on a Claude Code older than 2.1.271
or of unknown version (`CLAUDE_CODE_TOO_OLD`) ends too; such a unit ends the same way if graded again on the same
Claude Code, so update Claude Code first, and the command says so. A unit of more than one claim whose grader runs out
of turns (Claude Code stops it at the agents' `maxTurns`, 30, the toolkit's `SESSION_TURNS`) does not end: it is split
into halves, as a unit cut off at max_tokens is, and the halves are graded in its place, each claim once; its ledger
records the attempt as `split`, code `TURN_LIMIT`, and names the halves in `into` (`session.py` `accept_from_hook`,
`grade_run.py` `_result`). Claude Code runs no `SubagentStop` hook for a grader it stops at its `maxTurns`, so the
next `grade next` or `grade finish` finds that stop itself: the grader's launch record (`private/launches.jsonl`)
names its transcript, which then holds at least 30 turns, ends with the results of its last tool calls, and belongs to the
unit's current lease (`session.py` `end_stopped`); `plugin status` says why each lease is still open. If ending it is
refused (for example `RUN_JSON_INVALID`), the command says so on stderr, one line for the unit, and the lease runs out
as before.
So only a unit of one claim ends over its turn limit. Rule S-35 (`_ending`, `plugins/argus-claims/toolkit/grade_run.py`) then fails the run on every resume before
anything is sent, so one slip by the grading model lost the run. The exit-4 message now names the flag.
- Without the flag a resume is as it was: the same exit 4, nothing sent, the ledgers unchanged.
- With it, the command lists the units that ended and says what grading them again costs (it covers only those units:
  no OneDroid credits, since the graders are Claude Code agents on your own plan; the witness step that follows is
  as the run was started and stops as before when over `--max-credits` or on a 401, 402 or 403). It asks in a terminal
  before anything is sent; with no terminal, or an answer other than yes, nothing is sent. With no unit ended it
  sends nothing and says so (exit 2).
- Only the units that ended are graded again. Every other unit's rows stay byte for byte, in the ledger and in the
  report. Each attempt of a regraded unit stays in its ledger (`RUN/grade/<pass>/<unit>.json`) with
  `"superseded": "<token>"`; it is never deleted, `_ending` ignores it, and attempt numbers keep counting up.
- One regrade for each use of the flag. The command writes a fresh token to `<id>.onedroid.json` as `regrade_token`;
  the toolkit's `grade next` uses it once (it records the token in `RUN/regrade.json`), and the command removes it when
  Claude Code ends, and removes a left-over one at the start of any resume. If a regraded unit ends again the run
  fails again; nothing is sent again without a new `--regrade-ended`.
Tests: `internal/cli/auditregrade_test.go`, `plugins/argus-claims/toolkit/tests/test_regrade.py` (named by gate).

The consent question, asked once in a terminal (with no terminal and no consent on record, nothing is sent):

```
onedroid audit sends the text of the page or file you name, and the claims found in it, to the OneDroid claim
witness at https://evidence.onedroid.ai/mcp.
The claims, with the evidence that backs them, go on through the witness to AI models: commercial, publicly available
or open-weight models, run by their makers or by hosting providers.
Each check costs credits; the price list is at https://evidence.onedroid.ai/api/witness/price. You set a ceiling with
--max-credits (default 330), and nothing is sent when the estimate is over it.
The witness keeps a record of each check, and you get a share link for it. The records are private unless you pass --public.
```

The cost line printed before the run starts. The first real run (`onedroid audit https://onedroid.ai/privacy`, 29 Nov 2026)
printed it with a judged claim at 11 credits, which was too low: the witness's price list of 3 Dec 2026 prices a judged claim
at its per-claim minimum 10 plus the run fee 2, so at least 12 (fix for issue 86). This is the line the code prints now, with
those figures (a test with the list's shape, not a new real run); the figure is a minimum:

```
The least this check can cost, before it starts: 25 claim(s) x (1 quote check + 12 judged claim at the least (price list)) = 325 credits, plus 1 page observation x 5 credits each (price list) for match.text = 5 credits when the witness observes the page fresh (a reused observation costs 0). Total: at least 325 credits, 330 if the page is observed fresh; a judged claim costs more when its models' reported cost passes the minimum. ...
```

There is no free daily allowance of page observations (since 8 Dec 2026): every fresh observation costs the price
list's `observation` (5 credits), on your own model key too, which pays model calls only; a reused one costs 0. A
`match.text` page is at most one fresh observation. A `page.live` is at most two, because a page that is gone is
observed again to confirm it. The witness step prints this before it sends anything. In a test with two `match.text`
pages and one `page.live`, it printed: `page observations (match.text, page.live): 3 page(s) x 5 credits each (price
list); each fresh observation is charged and a reused one costs 0, so they add 0 to 20 credits (a page.live counts
twice: a page that is gone is observed again to confirm it)` (`internal/cli/auditselect.go:180`,
`internal/cli/auditwitness.go:1187`, `:1190`). Tests: `TestAuditPrintsTheMostTheRunCanCostBeforeItStartsClaude`,
`TestAuditWitnessSendsOnlyTheSelectedClaims` (`internal/cli/auditselect_test.go`).

The ceiling is held against the claims and the page observations together: the claims' estimate plus the most the
observations can cost. The same test printed `held against the ceiling: 28 + at most 20 for page observations = 48
credits (ceiling 300)`, and with a ceiling of 47 it sent nothing and said `the estimate, 48 credits (28 for the claims +
at most 20 for page observations), is over the ceiling, 47. Nothing was sent.` (`internal/cli/auditwitness.go:1190`,
`:915`; `TestAuditWitnessRefusesOverTheCeilingBeforeSendingAnything`, `internal/cli/auditwitness_test.go:1271`).

The default `--max-credits` is 330 (`internal/cli/auditcmd.go:52`): the default 25 claims, each with a quote check and a
judged claim, at their least cost (25 x 13 = 325), plus the one page observation of a page checked by URL (5). So a
default run fits its own default ceiling whether it checks a page or a local file (`internal/cli/auditselect.go:200`;
`TestAuditDefaultClaimCountFitsTheDefaultCeilingAtTheLeastJudgedPrice`, `internal/cli/auditselect_test.go:233`). It
was 325 while page observations were free for the first 50 a day, and 300 before that, which fitted 25 claims only at
an old, too low price. A claim whose models cost more than the minimum raises the witness step's exact estimate, and
nothing is sent when that is over the ceiling (raise it with `--max-credits N`).

**One checkable statement per claim (3a), what the code checks.** The splitter proposes and the code decides. For each selected claim
the splitter answers either no children (the claim is one part) or 2 to 8 spans of the claim, with a head and a tail
when it needs them. The whole check is `check_split` (`plugins/argus-claims/toolkit/split.py:123` to `:179`). Source for
each point is under it.
- **Shape of a split.** 2 to 8 parts (`coverage.py:25`, `split.py:60`, `:137` to `:138`). Each is an exact span of the
  claim that starts and ends on word boundaries: "5 seats" is no span of "15 seats" (`coverage.py:266`, `split.py:139`
  to `:140`). A split into one part is refused as "one part" (`split.py:135` to `:136`). Parts are numbered
  `<claim id>.1`, `.2`, ... (`split.py:328`).
- **Each part keeps its subject: the head and the tail.** A part that does not start where the claim starts gets the
  head in front of it: the claim's opening words, which the splitter gives as `"head"`, an exact span that starts at the
  claim's first word. A part that does not end where the claim ends gets the tail after it: the claim's closing words,
  `"tail"`, for a modifier the parts share. An "and", a "but" or a comma is taken off where they join (`split.py:90` to
  `:120`, `coverage.py:46`, `:275` to `:290`). "Public records can be read and searched on the Evidence site without an
  account." is head "Public records can be", parts "read" and "searched on the Evidence site", tail "without an
  account": two rows, "Public records can be read without an account" and "Public records can be searched on the
  Evidence site without an account". A part that does not start where the claim starts, with no head, is refused as
  "no head", and so is a head that is not the claim's opening words ("can be"); a tail that is not its closing words is
  "tail not at the end" (`split.py:141` to `:144`, `:154` to `:156`). Before the head and tail, 558 of 864 parts over
  55 of claims-verification's runs did not start with the claim's opening words, and a part such as "without an
  account" was sent to the witness alone. A part row keeps `"claim"` (the composed sentence, which is what is graded
  and witnessed), `"part"` (the span) and `"head"` and `"tail"` as given, so the sentence can be composed again from the
  record (`split.py:332` to `:338`).
- **A modifier is the tail, never a part.** A part that takes the head and opens with without, since, per, than,
  before, after, until, by, within or between is refused as "modifier part <word>": after the head it would state
  something the claim does not ("Public records can be without an account") (`coverage.py:47` to `:52`, `split.py:160`
  to `:163`). A part shorter than the head that starts where the claim starts is "part inside the head", and a part of
  joiners only is "a part says nothing" (`split.py:157` to `:159`, `:171` to `:172`).
- **No word said twice where the head or the tail joins.** "Indie runs on Linux and on macOS" with head "Indie runs
  on" and parts "Linux" and "and on macOS" would compose "Indie runs on on macOS". When the words that end the head
  also start a part, the claim stays whole as "head overlaps part <words>"; when the words that end a part also start
  the tail, as "tail overlaps part <words>". The overlap is never merged: a word the claim really repeats would be
  hidden by a merge. The words are compared as the claim writes them between spaces, so "on-premise" after the head
  "The tool runs on" is no overlap. Head "Indie runs" with parts "on Linux" and "and on macOS" splits as "Indie runs
  on Linux" and "Indie runs on macOS" (`split.py:101` to `:109`, `:164` to `:170`).
- **No part twice, and no part that is the whole claim.** Two composed parts with the same words, or one with the
  claim's words, are refused as "duplicate part" (`split.py:176` to `:178`).
- **Nothing that limits the claim is dropped.** Every number, date, name, qualifier (up to, at least, at most, only,
  every, since, ...), negation, comparison, symbol, unit (ms, s, GB, MB, credits, tokens), time bound, fraction and hedge
  of the claim must be in the head, a part or the tail. It is one list for the splitter and for the author's split in 4b
  (`coverage.py:33` to `:60`, `dropped` at `:352`; `split.py:145` to `:148`; `askback.py:499`). Words other than the
  joiners (and, but, also, while, which, that, then) must be held as many times as the claim has them
  (`coverage.py:44`, `:368`).
- **An "or" is never dropped or cut.** "Exports CSV or PDF" is one part: a split that drops the "or", ends or starts a
  part on it, or states one side of it alone is refused as "cut at or", on the spans and on the composed parts
  (`coverage.py:54`, `:377`, `split.py:149` to `:150`, `:174` to `:175`).
- **No part ends on a word that limits what follows.** A composed part that ends on a negation, qualifier, comparison,
  time bound, fraction or hedge word is refused as "dangling <word>" (`coverage.py:314`, `split.py:151` to `:153`).
  Only, first, all and fully, and a comparison word other than "than" (more, less, ...), may end a part, and only where
  the claim itself closes the phrase there (`coverage.py:91` to `:92`, `_closed_in` at `:293`). "At most" is a
  qualifier like "at least" (`coverage.py:33`). In the author's own parts there is no claim text to read, so only,
  first, all and fully may end a part anywhere and a comparison word never may (`coverage.py:317` to `:318`, `:329` to
  `:331`).
- **Mixed-case names are whole words.** macOS, iOS and eBay are read as one word, so a claim with macOS can be split
  and "an iOS app" is not held by "an OS app" (`coverage.py:68`).
- **A refused split keeps the claim whole.** The claim is checked as one and the run records "not split: <reason>", for
  coverage exactly "not split: coverage <word>" (`split.py:323` to `:326`). The reasons are "one part", the part
  count, "a child is not a span of the claim", "no head", "tail not at the end", "coverage <word>", "cut at or",
  "dangling <word>", "part inside the head", "modifier part <word>", "head overlaps part <words>", "tail overlaps
  part <words>", "a part says nothing" and "duplicate part"
  (`split.py:135` to `:178`).
- **The author's split keeps every content word.** When an author splits a claim the witness could not tell (4b), every
  content word of the claim must be in some part, as it is or in another tense or plural: "exports" holds "export", a
  synonym does not. Stop words (a, the, of, is, ...) need not be kept, and a stop word of a part holds nothing: "of"
  never holds "off". A word with a mark or a digit in it (a possessive, S3, v2, 99.9) is only lower-cased, so it must
  appear letter for letter, case aside. Irregular forms (ran for run) do not match, so such a split is refused and the claim stays whole
  (`coverage.py:198` for `stem`, `:232` for `STOP`, `:239` for `content_words`, `:252` for `unheld_content`;
  `askback.py:504`).
- **The claim's verdict is computed, never graded.** EVIDENCED only when every part is, CONTRADICTED when any is, else
  NO EVIDENCE PUBLISHED, naming the first part not shown (`not_shown`) (`plugins/argus-claims/toolkit/verdict.py:143`;
  after the ask-back, `register.py:296` (`parent_states`)). The witness judges the parts and never the claim
  (`internal/cli/auditwitness.go:225`). The claim's own words are the page's, so they are looked for on the page
  (`quote.in-source`, 1 credit), as any claim's are (`internal/cli/auditwitness.go:1106`); a part's words are not
  (`internal/cli/auditanswers.go:61`).
- **Reports.** Both reports list the parts under their claim, count each claim once ("N claims checked (M parts and claims checked: a split claim counts as its parts, which are listed under it)"), and
  say "Ranking saw the parent claim, not its children." because ranking and selection were made on the claims, not the
  parts (`internal/cli/auditreport.go:413`, `topClaims` at `:539`, `rankingSawParent` at
  `internal/cli/auditselect.go:205`). A claim that was not split shows its "split:" reason (`auditreport.go:463`).
- **`register.jsonl`.** A split claim's row has `children` (its part ids) and, when NO EVIDENCE PUBLISHED, `not_shown`;
  a part's row has `parent`. The three fields are optional and were added within `register@1`, which only adds to it
  (`register.py:36`, `:52`, `:337`; CHANGELOG.md, v0.6.0).

Limits of 3a:
- **It reads words, not meaning.** A split is refused when a word is lost; a split that keeps every word and still
  changes the sense is not caught. A refusal costs nothing but the split: the claim is checked whole.
- **It checks the head's place, not that it is the subject.** A head must be the claim's opening words, so "can be"
  from the middle of a claim is refused; but opening words that stop inside the verb ("Public records can", composing
  "Public records can searched on ...") or that belong to one of two subjects ("Tokens" for "Tokens can lose value, and
  on-chain transactions cannot be reversed", composing "Tokens on-chain transactions cannot be reversed") are accepted.
  A shared modifier that opens with another word than those of "modifier part" ("for free", "in 11 languages") and is
  given as a part, not as the tail, is put after the head unchecked. The splitter is told each of these
  (`plugins/argus-claims/agents/splitter.md`); tests `test_the_named_limit_a_prefix_head_that_cuts_the_verb_is_accepted`
  and `test_the_named_limit_a_claim_of_two_subjects_given_a_head_composes_nonsense`.
- **A claim of two subjects is checked whole.** "Tokens can lose value, and on-chain transactions cannot be reversed"
  has no opening words both parts share, so it has no head and stays whole ("no head"); before the head and tail it was
  split.
- **The cost line printed before the run counts claims up to the `--max` limit, not their parts**
  (`internal/cli/auditselect.go:159` to `:201`). The witness step prints its own estimate of the checks actually pending, parts included, and stops when it
  is over `--max-credits` (`auditwitness.go:1181`, `:1196`). One splitter launch is made for each shard of up to 100
  selected claims (`split.py:57`).

3b. **Your questions** (`onedroid audit <url|file> --questions FILE`). The file is UTF-8 text, one question to a line;
   blank lines are skipped, and there are at most 20. A missing or empty file, a file that is not UTF-8 and more than 20
   questions are a usage error (exit 2, one line that names the flag) and nothing starts. The questions travel with the
   run: the command saves them in the run's settings file (`<run id>.onedroid.json`), the rank step copies them into
   `RUN/questions.json`, and a report rebuilt from the run folder reads them there, with no flag the second time.
   - **What the ranker does with them.** Its task lists the questions, numbered from 1, and it says for each claim which
     questions it answers (`answers`, a list of numbers, added to each item of `ranking.json`; no field is renamed, so older
     readers still read the file). It judges that from the claim and the page alone, in the same step that ranks, before
     any check, evidence or verdict exists, so the sentence "the ranking is made before any check ... exists, so it
     never sees one" stays true. The claims that answer a question come first, taken in turns: the best claim for question
     1, then the best for question 2, and so on, then a second round, until none is left (a claim that answers several is
     taken once), then the rest by importance as before; a claim that answers a question is selected whatever its
     importance label, and `--max` still cuts the list (`plugins/argus-claims/toolkit/rank.py`, `merge` and `select`).
     With `--max` smaller than the number of questions the page answers, some questions get no checked claim, and the
     report names the claims that answer them as not checked.
   - **Pinned words.** A question that ends with the exact words it asks about, in brackets and double quotes
     (`What does the README say you see ("You see one line per claim")?`), pins those words. Typographic quotes
     (`“…”`) pin as well, and two spans that differ only in whitespace are one pin. The question must END with the pin:
     in `Q ("A") and ("B")?` only `B` is pinned. Only ASCII whitespace may stand between the closing bracket, the `?` and
     the end (a no-break space there is no pin end), the same on the Go side and in the plugin.
     - The cost shown before the run prices the larger of `--max` and the number of pins, and says the pins are always
       checked (`internal/cli/auditquestions.go`, `auditPinnedSpans`; `auditselect.go`, `auditMaxCostOf`).
     - Before the lister runs, `list next` refuses the run when a pinned span is not word for word on any saved page:
       `PIN_NOT_ON_PAGE`, naming the question's number and the words, and nothing is written that marks the run listed.
     - `list accept` lists each pinned span as a claim of its own, whatever the lister proposed; a pin that is already a
       kept or reworded claim is that claim, with no lister reject. A span it adds gets kind `process`
       and checkability `A`: `A` because the words are on the publisher's own saved pages and are checked against them;
       a fact kind because only fact kinds are ranked, graded and sent to the witness (never `N` or `not-for`).
       **A pinned span is always a checked fact:** whatever row holds a pin's words (new, kept or reworded), a kind that
       is not a fact kind (an opinion, goal, forecast or `not-for`) or checkability `N` becomes `process` / `A`. Only a
       fact kind the lister proposed, or the last run carried, is kept as it is.
     - `select` always selects every pinned claim, first, in rank order, whatever its label and whatever `--max` says:
       `--max` cuts only the claims after them, so a pinned span is never dropped by `--max`, and with `--max` at the
       number of pins exactly the pinned spans are checked.
     - A run without pins is unchanged.
     (`plugins/argus-claims/toolkit/lister.py`, `pinned_questions`, `pins_not_on_a_page` and `assemble`; `session.py`,
     `list_next`; `rank.py`, `select`.)
   - **What the report says.** A first section, "Your questions", lists each question in your order with the claims that
     answer it and their verdicts beside each. A question that only claims the maximum cut would answer shows "N listed
     claim(s) answer it but were not checked (cut by --max M)" and those claims, each marked "not checked". A question
     no listed claim answers shows exactly "not shown on these pages". Every claim block then says which questions it answers, or exactly "the publisher's choice" when it
     answers none. The ranking sentence says the claims are ranked first by whether they answer your questions.
     Without `--questions` nothing else changes, and the report says exactly "no questions given: ranked by importance
     to a reader" (`internal/cli/auditquestions.go`, `auditreport.go`).
   - **Limit.** "Not shown on these pages" means no claim the lister found answers the question; it is not a finding that
     the publisher does not do it. The ranker's judgement that a claim answers a question is a model's, and no check
     confirms it.

**What the witness is asked.**
- **The saved page.** Each saved web page a claim was found on is compared with its live copy (`match.text`), and so is
  each saved web page a judgement that is sent cites, though no claim was found on it: its lines reach the judge only as
  that observation (a run whose claims are all in one post or local file cites its evidence that way). Its record
  names the observation the witness made.
- **Each selected claim's words.** These are looked for in the page's text (`quote.in-source`: no model, 1 credit; a
  claim joined from fragments with ` [...] ` sends each fragment).
- **Each EVIDENCED or CONTRADICTED claim** is judged against the places its verdict cites (`judge.supports`, at most
  5 items; CONTRADICTED is sent as "asserted false"):
  - A cited saved page goes as the witness's own observation of it.
  - A cited web page the run did not save gets a `page.live` check first, and the judgement cites the observation that
    check made (`judge.supports` takes no url item).
  - The items are taken in the order of the claim's references, and the references its author added at ask-back go
    first, those on a page not sent before ahead of those that cite a sent page again, so the 5-item limit never cuts a
    new page in favour of the earlier ones (`applyRevisions`, `internal/cli/auditrevise.go`). When they change nothing
    the judge is sent (a page already sent whole), the earlier answer stands, and the witness step says why, ref by ref:
    it prints it, keeps it on the judgement's line in `witness.jsonl` (`"stands"`), and the report shows it under the
    claim.
  - **The page a claim is made on is never its own evidence:** from it only the cited lines go, exactly, and never the
    claim's own words. The item is named `<file>.txt#L<a>-L<b> sha256:<whole saved copy>`, the same bytes
    `match.text` checked (`judgeClaim`, `internal/cli/auditwitness.go:1479`).
- **A NO EVIDENCE PUBLISHED claim is not judged,** since its only evidence would be its own sentence; its line says so.
- **A claim split into parts is not judged itself:** each of its parts is, and its line says so. Its own words are
  still looked for in the page (`quote.in-source`); a part's are not, since they are not the page's words
  (`claimQuestions`, `internal/cli/auditanswers.go:55`).
- **A claim the run's `verdicts.jsonl` marks `"to_judge": false` is not judged either:** a low-confidence contradiction, or
  a partly proven claim, that no person has ruled on. Its words are still looked for in the page (`quote.in-source`), its
  line says why, and the report prints the verdict as `CONTRADICTED (low confidence)` or `EVIDENCED (partly proven)`.
  Only EVIDENCED and CONTRADICTED claims are ever judged, whatever the file says. Anything but `true` there is not sent; a
  run made before the field existed has none, and is sent as it was (`internal/cli/auditjudge.go`).
- **A claim whose words do not stand alone is not judged either.** A claim is the page's words, and the judge gets those
  words and the cited evidence, never the text around them. When they point outside themselves, no judge can settle
  them: "GET https://evidence.onedroid.ai/api/witness/price (no key needed) lists it" (lists what?) and "… are read from
  that price list when you open this page" came back CANNOT_WITNESS at the judged price. Such a claim's line says
  `not sent: the claim's words do not stand alone (…)`, naming the words; its words are still looked for in the page
  (`quote.in-source`), and the estimate does not count it (`claimQuestions`, `internal/cli/auditanswers.go:55`;
  `judgeClaim` holds it too, `internal/cli/auditwitness.go:1479`). The words that point outside, read without meaning
  (`claimStandsAlone`, `internal/cli/auditstandalone.go:58`):
  - it, its, this, that, these, those, they, their, here or such as the first word (after a label such as "Note:");
  - a claim of one clause that ends on a bare it, them, this, that, these or those ("… lists it."). One clause: before
    the pronoun there is no comma, semicolon, colon followed by a space, spaced dash, "and", "but", "which", "who",
    "that" or subordinating word (unless, because, when, whenever, if, as, while, until, before, after, since, where,
    wherever, whoever, whatever, whichever, so), and no earlier sentence. The only noun before the pronoun is then the
    clause's subject, which the pronoun cannot name;
  - this, these or those before a place in a document ("this page", "these steps"); "that" before one too ("that price
    list"), except before a word that is also a verb (list, post, link, form, screen, tab, step, line, doc and their
    plurals), which counts only when a stop follows it ("read from that list."): in "tools that post to Bluesky",
    "that" starts a relative clause;
  - "the above", "the following", "the preceding", "see above", "see below", "as above".
  - **Limits.** It reads words, not meaning. A pronoun that ends a claim of more than one clause is not caught, even
    when what it names is outside the claim ("The page loads fast and lists it."): its referent can be in the claim
    ("The witness signs each record and keeps it."), so the claim goes to the judge as before. A one-clause claim whose
    pronoun follows a preposition and names a noun of the same claim is held back, though a judge could settle it
    ("There is no single oracle for a multi-step task with judgement in it.", "… the cloud platform grades agents built
    on it"). "that" before a word
    that is also a verb, with no stop after it, is not caught even when it points ("read that list before you
    start"). A definite noun phrase whose referent is elsewhere ("the price list's seal line says what sealing costs
    today") is not caught, and goes to the judge as before. The claim's text is never rewritten: a claim is the page's
    words, verbatim.

**What the reports say besides the verdicts** (the argus `report.md` and `audit-report.md`/`.html`; a test per section in
`auditreport_limits_test.go` and `test_report_limits.py`):
- **Not a fact (opinion, goal, forecast).** The lister keeps an opinion, a goal and a forecast (checkability N) and they
  are listed with their reason. They are never ranked, graded or sent to the witness (`rank.listed` drops them once).
  A commitment of conduct ("we never sell your data") stays a checkable claim.
- **An owner for a not-shown claim:** the prover names a third party the claim cites ("certified by Acme Labs"), else
  the report says "the publisher".
- **Who this is not for:** the publisher's own statements, else "not stated by the publisher".
- **Limits:** pages not read (sign-in, other languages, outside the source list), that a witness yes means the evidence
  shows the claim and not that it is true, the models that graded, and the one round of ask-back.
- **A gate:** a report missing any required heading is not written; the command exits non-zero and names it.

**Records.** Private by default. Each record is kept, gets a share link (30 days, `--share-days`), and is copied with
its disclosure to `records/<record id>.json` in the run folder (0600 in a 0700 folder), so it can be verified with
`witness-verify` and no link. `--public` asks you to confirm "I confirm the claim and evidence use only public
information, or information I am legally allowed to publish." every time. `--public --confirm-public` gives that
confirmation on the command line instead: the sentence is printed and nothing is asked, so a script or an agent session can
start a public run. The run's `<id>.onedroid.json` records how it was confirmed, `"public_consent_by": "terminal"` or
`"flag"`, so a public record a person typed yes for can be told from one the flag confirmed. `--confirm-public` without
`--public` is refused (exit 2), and it never gives the first consent below (`auditConsent`,
`internal/cli/auditcmd.go`; test `TestAuditConfirmPublicConfirmsWithoutATerminalAndSaysSo`). A local file is private
unless you pass `--public`, and a file audit fetches no page.

**Reruns and refusals.**
- A rerun sends nothing already answered, as long as the question is the same. A verdict that flips after the witness
  answered (a person rules on the claim, or it is graded again) asks another question, and so do other words, so the claim
  is judged again. The earlier answer is kept
  and stays in the report as an `earlier answer`, with the verdict it was asked under, and is never counted as the current
  one. If the verdict flips back it is used again, with nothing sent. The report decides this itself, from the run as it
  is now, so a report made after a ruling with no new witness step is right too: it says the question has not been asked.
  Up to v0.3.0 the old answer was shown under the new verdict; a new report of such a run corrects it
  (`internal/cli/auditanswers.go`).
- An answer counts for what its signed record says, not for what the line in `witness.jsonl` says. The rerun and the report read outcome,
  statement, words and observations from `records/<record id>.json`, after the check of B9. In the report, an answer whose record is
  missing, does not verify or is about something else says `NOT COUNTED` and why, and the next rerun asks again (`internal/cli/auditrecords.go`,
  `TestAnAnswerWithoutItsSignedRecordDoesNotCount`). Taken from the line: the cost, the share link, and what
  the question was asked over: the evidence a judgement was sent with, the text a quote was looked for in, and the saved text a page was
  compared with. The record names them by SHA-256 only, and the report does not compare that. The ask-back step reads `witness.jsonl` as it is.
- The evidence is part of the question too. A judged line keeps a fingerprint of what it was sent with (`evidence`: each
  observation's id; each cited range's place and the SHA-256 of its lines as the run holds them, in any order). If the pass
  now cites other places, or the cited lines changed, the claim is judged again and the old answer stays as an `earlier
  answer`, "answered for other evidence". This is decided once the pages are observed, so the estimate counts a judgement
  that a page observed now, or sent again, may change, and says "at most". A line written before the field existed is
  taken by its verdict and words alone. The fingerprint is taken before a file run's redaction, so a change in what is redacted is not a change of evidence. If the
  run's saved pages cannot be read, the report shows no answer that names its evidence as the current one.
- A rate limit (HTTP 429) is waited out and the call sent again with the same idempotency key, at most 5 tries
  (`internal/claimcheck/ratelimit.go`).
- A rerun also finishes what a refusal left: an unkept answer, a missing share link, a missing record copy. The witness
  replays the same record for 0 credits while it remembers the call, 24 hours. After that it may make a new record at its
  price, and then both answers are listed. The estimate, which the ceiling limits, counts each quote check and judgement sent
  again, and each judgement that a page sent again may change; page observations, keeps and shares are not in it. If the call is refused, or the step is stopped before it, the answer the line had stays.

**From another agent or a script.** Any program that can run a command can start a check. Three conditions, and one flag:
1. **Consent on record, per store.** A person answers yes once in a terminal (`auditConsent`,
   `internal/cli/auditcmd.go:694`). It is kept as `audit_consent` in the config of that store (`$VALOR_HOME`, else
   `~/.valor`: `Home`, `internal/recorder/store.go:42`), so another user or another `VALOR_HOME` needs its own. With none
   on record and no terminal, none of the page is sent, Claude Code is not started, and the exit is 2 (the price list is
   read, to print the cost). `--public` needs a terminal every time, or `--confirm-public` on the command line: without
   either, the run is refused (exit 2) and nothing is sent.
   The check is that standard input is a character device other than the null device (`isTerminal`,
   `internal/cli/claimsremote.go:522`). It cannot tell a person from a script that answers through a pseudo-terminal.
   Input from `/dev/null` is not a terminal: no question is asked, and the run is refused with the "not a terminal"
   message (`onedroid claims remote show|fix` names `--yes`). The device is recognised by what it is, not by its name:
   as standard input it is named `/dev/stdin`, not `/dev/null`. Tests: `TestTheNullDeviceIsNotATerminal`,
   `TestTheNullDeviceUnderAnotherNameIsNotATerminal`, `TestClaimsRemoteFromTheNullDeviceNamesYes`
   (`internal/cli/notatty_test.go`).
2. **A claim witness key**, in that store (`onedroid claims remote key`) or in `ONEDROID_WITNESS_KEY`, which wins over
   the file (`remoteKey`, `internal/cli/claimsremote.go:76`), on an account with enough credits. `onedroid audit` and `onedroid audit
   resume` look for it before Claude Code starts (`auditReady`, `internal/cli/auditready.go:27`). Without one they exit 2,
   and nothing is asked, written or started. A private instance's key while the address is still the public witness's is
   refused there too. `--key-later` starts without a key: the run stops at the witness step
   (`internal/cli/auditwitness.go:947`), and once a key is stored, `onedroid audit witness RUN` and `onedroid audit report
   RUN` finish it. Not checked: that the key is valid and that its account has credits.
3. **`claude`, `python3` 3.12 or newer and `onedroid` on the PATH.** `auditTools` (`internal/cli/auditcmd.go:662`)
   checks the first two and python's version, and `auditReady` checks `onedroid`, which the plugin's steps 11 and 12 call
   by name (`plugins/argus-claims/skills/run/SKILL.md:51,54`). One that is missing: exit 2, nothing started. Not checked:
   that Claude Code is signed in, and that the `onedroid` on the PATH is this version. Tests of both conditions:
   `internal/cli/auditready_test.go`. The check
   runs in a Claude Code session with Claude Opus 5.5 sub-agents (`plugins/argus-claims/agents`), on that machine's
   Claude login or API key, whichever agent called it: the caller's own model does none of it.
4. **Pass `--print`**, so that Claude Code runs headless (`claude -p`; `claudeCommand`,
   `internal/cli/auditcmd.go:622`). A run without it and without a terminal has not been
   tested with a real check.

The first real run, on https://onedroid.ai/privacy (30 Nov 2026, witness step and report):

```
claims: 93 listed, 25 selected (importance high or higher, at most 25); left out: high 5, medium 39, low 24
argus verdicts: CONTRADICTED 4, EVIDENCED 2, NO EVIDENCE PUBLISHED 19
witness, judge.supports: CANNOT_WITNESS 6
witness, match.text: SUPPORTED 1
witness, page.live: SUPPORTED 3
witness, quote.in-source: SUPPORTED 26
```

All 36 records verified with `claim_witness.verify` against the witness's published key list (36 of 36 PASS), checked
independently of this kit.

**What to expect from the judge.** The quote and page checks carry the weight. The judge rarely settles prose from the
cited passages alone: 0 of the 6 judged claims above, and 5 of 36 in a batch run with another judge model, came back
other than "judged-silent". A judged-silent answer says the cited passages do not settle the claim; it is not a verdict
against the graders.

**Limits.**
- The plugin's holdout gate can stop a run with `needs-acknowledgement` when an independent grader disagrees with the
  graders; on the run above it disagreed on 9 of 21 claims. The holdout's 21 drawn claims are graded in parts of 2,
  one holdout agent each (`session.HOLDOUT_PART`), as one agent with all 21 stopped at its turn limit. A part with no
  valid answer is replaced once by one part per claim; a part of one claim that fails stops the run's holdout step.
- Native Windows is not supported (its CI job runs but may fail).

Tested by `internal/cli/auditcmd_test.go`, `auditwitness_test.go`, `auditjudge_test.go`, `auditanswers_test.go`,
`auditselect_test.go`, `auditreport_test.go`, `auditbreaker_test.go`, `auditrevise_test.go`,
`internal/claimcheck/ratelimit_test.go` and the plugin's own suite (`plugins/argus-claims/toolkit/tests`, Python 3.12).

### B11. With `onedroid claims github on`, a "pushed" sentence is also checked against GitHub at the turn end: the branch must hold the commit the push output named, and the line says GitHub's answer or why GitHub was not consulted.

The session record shows a push that went through; GitHub shows whether the branch still holds it. The check is off
by default and has its own consent, separate from the claim witness's (B9): it goes to GitHub with your own gh sign-in
or `GH_TOKEN`/`GITHUB_TOKEN` (never stored) and sends owner/repo, the branch and the commit, never a claim's text.

```sh
onedroid claims github on        # shows what is sent, asks on a terminal; --yes to agree in a script
onedroid claims github status
onedroid claims github off       # stops every call
```

What a "pushed" line says, by case:
- Off: the record's mark, and `GitHub not consulted: off (onedroid claims github on)`.
- The branch is at the commit, or moved on with the commit in its history (`compare/{sha}...{branch}` is `identical`
  or `ahead`): the record's green, and `GitHub: main is at def5678`.
- The branch does not hold it (`diverged` or `behind`), or GitHub has no such commit: red, with the record's evidence
  still shown, e.g. `GitHub: main is at 9999999, which does not include def5678`.
- Not decided, the record's mark stands: the remote is not GitHub (the repository is read from the push's own "To"
  line, github.com or `$GH_HOST`), the branch shows no ref (often merged and deleted), no gh and no token, GitHub
  unreachable, or the turn end's time for GitHub spent (15 s; 5 s a call, and a hung `gh` is killed).

Only the reply's supported push sentences are asked about, so the witness's block rows and GitHub's reply lines stay
apart. Every call is in the egress log as `stop github` (P1); decided answers are kept per session by remote, branch
and commit, so the same question is not asked twice.

Source: `githubAudit` (`internal/cli/ghcheck.go:76`), `ghAnswer` (`internal/cli/ghcheck.go:150`), `CheckPush`
(`internal/ghclaims/ghclaims.go:45`), `withRemote` (`internal/verdict/remote.go:48`), `pushTargets`
(`internal/verdict/remote.go:28`), `githubCheckOn` (`internal/cli/claimsgithub.go:30`), `WithTimeout`
(`internal/post/refs.go:16`). Tests: `internal/cli/ghcheck_test.go`, `internal/cli/claimsgithub_test.go`,
`internal/ghclaims/ghclaims_test.go`, `internal/verdict/remote_test.go`, `internal/post/ghtimeout_test.go`.

**Limits.** A push whose output names no commit (a new branch) is not decided yet. Claims that a pull request was
opened or merged, or that CI passed, are not checked against GitHub yet: they stay as before (a run elsewhere is
unproven, not disproven).

### B12. At the end of a turn that made a release, a pull request or a deploy, or wrote a document, the claim witness checks that turn's claims with a private record even when `claims remote` is off; without your key or consent the turn ends with the line `claims not checked by witness (no key or consent: …)`, never in silence.

A release, a pull request, a deploy or a document is output other people rely on. Such a turn's claims are checked by the claim witness (B9) whether or not you
switched the per-turn check on, and the output carries the claims and the witness's record, so its readers can check
them too.

**Which turns.** A turn counts when one of its tool calls, read whole when the call is made (in the PreToolUse hook,
beside the note that decides whether a Bash call can change anything, `noteBash` in `internal/recorder/worktools.go`),
is one of these:

| Kind | Bash command (its first words, after `sudo`, `env`, `timeout` and the like) | Other tool calls |
|---|---|---|
| release | `gh release create`; a `git push` of a tag (`--tags`, or a ref that is a tag); a `git push` to the repository's default branch (below); `npm publish`; `goreleaser release` | an MCP tool whose name has the word `publish` or `release` |
| pull request | `gh pr create`; `gh pr merge` | an MCP tool whose name holds `pull_request` with `create` or `merge` |
| deploy | `kubectl apply`, `kubectl create`, `kubectl set image`, `kubectl rollout restart`; `helm install`, `helm upgrade`; `docker push`; `buildctl … push=true`; `doctl apps create-deployment`; `az deployment … create` (a template deploy at any scope; `what-if`, or a `--what-if` preview, is not one); `az webapp up` (not with `--dryrun`); `az … deploy` (a word after `…` without `=` counts only among the subcommands, before the options: `az webapp deploy`, never `az storage blob upload --name deploy`) | none by default |
| document | none by default | `Write`, `Edit`, `MultiEdit` of a file ending `.md`, `.mdx`, `.rst`, `.adoc` or `.docx`, or under a `docs/` folder, except the agent's own working files (below); an MCP tool that writes a page (`engram_write`, `engram_update`, `confluence_create_page`, `confluence_update_page`, `publish_version`) |

**A push to the default branch is a release.** In most repositories a push to the default branch deploys, or is what a
merged pull request does, with no tag. The default branch is read from the repository in the call's working folder:
the remote's `HEAD` (`git symbolic-ref refs/remotes/<remote>/HEAD`), else `main`, else `master`, whichever exists. A
`git push` counts when its destination is that branch: a refspec whose destination is it (`git push origin main`,
`HEAD:main`, `x:refs/heads/main`), or no refspec while the checked-out branch is it. A push to any other branch does not
count. A push whose destination cannot be read (a remote or branch from a shell variable) does not count, as in Limits.

**The agent's own working files are not documents.** By default a write to these does not count:
- `NOTES.md`, `CLAUDE.md`, `AGENTS.md` and `MEMORY.md`, in any folder;
- anything under a `.claude/`, `memory/` or `handoffs/` folder;
- the session's own claims files: a file the session passes to `onedroid claims submit`, and Indie's files in its home.

A turn whose only document writes are to these files is not witnessed as a document turn. These are notes an agent
keeps for itself in nearly every turn, not output other people rely on, and witnessing them would cost credits on
almost every turn of a notepad session.

**A push that changes only the agent's notes is not a release.** Notes are the four files above in any folder, and files ending `.md`,
`.mdx`, `.rst`, `.adoc` or `.txt` under a `.claude/`, `memory/` or `handoffs/` folder: `src/memory/pool.go` and
`.claude/settings.json` stay a release. A path you added with `witness-on add` counts whatever its ending (`sessions/`), and one
you removed does not count. Whether the push did so is read after it ran, from the line git prints
(`a1b2c3d..e4f5a6b  main -> main`): the files of the two commits are compared by reading the repository's own object files, and
no git program is run. The push stays a release when:
- any other file differs between the two commits, or nothing does (an empty commit is often pushed to start a deploy);
- the command does something else that counts, pushes twice, or sends git's output through anything but `tail`;
- git's output is missing (`-q`), or shows a forced push, a tag, a new branch or more than one ref;
- the remote is not `origin`, or an object cannot be read, as after `git gc` packed it.

A build file whose name ends like a note counts as one in such a folder: `src/memory/CMakeLists.txt`.
Only the first and the last commit are compared: a source file that is added and removed again in one push counts as
unchanged. (`internal/witnesson/notespush.go:40`, called from `internal/recorder/notespush.go:20`.) Tests:
`TestAPushOfOnlyWorkingFilesIsNoRelease`, `TestAnyOtherPushIsStillARelease`, `TestAPushOfWorkingFilesInOtherForms`,
`TestAPushIsReadWithTheHomesListAndOnlyFromBash`, `TestAPushIsReadWithThePathsThePersonChose`
(`internal/recorder/notespush_test.go`),
`TestNotesPushStopsAtItsBounds` (`internal/witnesson/notespush_test.go`).

`onedroid claims witness-on` lists the kinds and the exclusions; `onedroid claims witness-on add|remove <command
prefix|tool name|word|path>` changes either list for this home, as `onedroid claims tools` does for what counts as
work. The record's own entries are not enough to decide: a tool call's summary is cut at 200 characters and its input
is kept only as a hash (`internal/recorder/hook.go`), so the decision is noted when the call is made, as `noteBash`'s
is.

**What happens at that turn's end.**
1. The turn is asked for claims, also in a home that never chose the ask, so there is something to witness; a person who
   turned the ask off is asked only if the witness will check the turn (B3) (`notesAtStop`,
   `internal/recorder/witnessturn.go:57`, used by `askNeeded`). A claims block it already submitted or wrote is used
   as it is. A call Claude Code refused before it ran (a deny rule, a "No" in the permission dialog, another hook's block;
   Indie reads these from the transcript at the turn's end) does not make the turn count, and neither does a call of an
   earlier prompt. The ask also tells the agent, once, to put the claims and the witness record into what it made.
2. If a key is stored and your consent recorded, each row goes to the witness as in B9, with a private record, whatever
   the mode (`show`, `fix` or the new `releases`; with `off` nothing is sent, as consent is cleared). Nothing is sent
   back to the agent unless you chose `fix`. The signed records are kept in `claims-remote/records/` as in B9.
3. The turn-end lines say, under the claims (B14 adds a line for any other turn whose claims were not checked):

```
witnessed (release: gh release create v0.7.0): 2 supported, 1 not supported, 0 cannot witness; 33 credits
```

   the credits being the sum the witness reported for this turn's checks (a cached answer costs 0, `1 credit` in the
   singular, as B9's summary line, `remoteSummary` in `internal/cli/remotecheck.go`); or one of these, instead:
   - `claims not checked by witness (witness off)`: the mode is off (B14)
   - `claims not checked by witness (no key or consent: onedroid claims remote key, then onedroid claims remote releases --yes)`
   - `not witnessed: no claims` (the agent submitted none: after it was asked, or with the ask off)
   - `claims not checked by witness (<the witness's error>)` (a 401, 402 or 403, unreachable, or `out of time`)

   Until B14 these read `not witnessed: no key or consent` and `not witnessed: <the witness's error>`.
4. The ask tells the agent to put the claims and the witness record into what it made: the pull request's body or a
   comment, the release notes, or the document's footer. `onedroid claims footer [--session ID] [--turn N]` prints that
   part in Markdown, from the turn end's saved audit (`--turn N` is the Nth turn end that had claims; the last by
   default). It adds no path of your machine and no key. But it prints your
   claims' own words and, since v0.6.35, the quote of a quote check, cut to 120 characters. The keys registered when you run it and known
   credentials are taken out (if your key list cannot be read, it prints nothing; of a key registered after the turn, a text cut short can keep the first part); a path, a host name or an address in them is not. Read it before you publish it:

```
## Claims and witness record

Each mark is [OneDroid Indie](https://onedroid.ai/checks)'s own check of the claim against the session record; the witness line is the OneDroid claim witness's answer. A line about a cited output or test log says what that holds, not that the claim is true.

- 🟢 **C-001** Reverse is defined
  - witness: NOT SUPPORTED (judged-contradicted)
  - record: `2d5e0f…` (the record's id, 64 hex characters)
- 🟢 **C-003** the package is named reverse
  - witness: SUPPORTED (judged-supports)
  - record: `9b1c4a…`

Verify a record offline: [`witness-verify`](https://onedroid.ai/evidence/verify) `--envelope <record id>.json --trust <key list>` (the witness's open verifier, run on the signed record file the person who ran the turn keeps; the key list is in the verifier's `trust/` folder).
```

**These lines came from the test harness, not a live session.** They are asserted by tests that replay the hook JSON
into `onedroid hook claude` and use a fake witness on 127.0.0.1 (as B9's tests do); the two ids above are cut for
reading. Nothing was run against the development or production witness for B12.

**Consent and key stay yours.** A new mode, `onedroid claims remote releases --yes`, agrees to send only the claims of
these turns (`--url` and `--yes` as for `show`; without `--yes` it prints the text and records nothing). Its consent
text names the kinds (a release, a pull request, a deploy, a document), what is sent and what it costs, as B9's does, and
the time you agreed is recorded. A release never implies consent: being one of these turns is not agreeing to send
anything. `show` and `fix` include these turns already. Without a key, or without a recorded consent, nothing is sent,
and the turn says `claims not checked by witness (no key or consent: …)` (B14; `not witnessed: no key or consent` until then). In the Exec app the person's witness key comes with their sign-up;
until it does, every such turn there shows that line.

**Limits.**
- A release, deploy or document made by a script (`./deploy.sh`), from a shell variable, or by a Bash redirect
  (`cat > notes.md`) is not recognised unless its prefix is added to `witness-on`.
- A turn that is not recognised is not witnessed, and Indie's own check of its claims still runs as before.
- Whether the footer was really put into the pull request, release or document is not checked yet.
- A key of a private Evidence instance with the public address counts as "no key or consent" (B9 refuses to send it).
- Not run against a real witness: see above.

**With it, claims are asked for by default (B3 changed).** This release also turns the claims ask on by default on
every install that runs `onedroid init --claude`; see B3.

Source: `witnessActive` (`internal/cli/witnessturn.go:96`), `witnessTurnLines` (`internal/cli/remotesession.go:139`),
`witnessedLine` (`internal/cli/witnessturn.go:116`), `releasesConsentText` (`internal/cli/witnessturn.go:24`),
`footerText` (`internal/cli/witnessfooter.go:110`), `WitnessTurnNotes` (`internal/recorder/witnessturn.go:30`).
Tests: `internal/recorder/witnessask_test.go` (the forced ask, refused calls, earlier prompts) and
`internal/cli/witnessturn_test.go`: `TestWitnessedLineAtAReleaseTurnInReleasesMode`,
`TestWitnessedLineCountsOneCreditSingular`, `TestNotWitnessedWithoutKeyOrConsent`,
`TestReleaseTurnWithoutClaimsIsAskedThenNotWitnessed`, `TestNotWitnessedWhenTheWitnessRefusesOrIsSlow`,
`TestReleasesModeConsentTextAndStatus`, `TestClaimsFooterPrintsClaimsMarksAnswersAndRecords`; `internal/cli/footerkeys_test.go`: a key registered after the turn.

### B13. `onedroid claims bundle --sbom <folder|archive>` adds a software bill of materials made by Syft, and `--sign-key <cosign key>` signs the bundle with Cosign; both use programs you installed, with their network features off.

A release's claims bundle (B5) can carry two more things a reader of the release checks: what went into it (an SBOM)
and who vouches for the bundle (a signature). Indie does not make either itself, and carries no copy of either tool:
it runs [Syft](https://github.com/anchore/syft) and [Cosign](https://github.com/sigstore/cosign) when they are on
your `PATH`, and only when you ask.

```sh
onedroid claims bundle <session> --seq N --out bundle --sbom ./dist/app.tar.gz --sign-key ~/.cosign/cosign.key
```

**The SBOM.** With `--sbom <target>` (a folder, or an archive Syft can read), Indie runs, with no shell:

```
syft scan <target> -o spdx-json=<Indie home>/sbom-<random>/sbom.spdx.json -c <Indie home>/syft.yaml -q
```

- `<Indie home>/syft.yaml` is written by Indie and sets every switch of Syft's that can reach the network to false:
  `check-for-app-update: false`, `enrich: []`, `golang.use-packages-lib: false`, `golang.search-remote-licenses:
  false`, `java.use-network: false`, `javascript.search-remote-licenses: false`, `python.search-remote-licenses:
  false` and `cpp.vcpkg-allow-git-clone: false`. A switch left unset is Syft's own choice: with `go` on `PATH`,
  `golang.use-packages-lib` runs the go tooling, which asks `proxy.golang.org` about a Go repository's modules (seen
  with Syft 1.58.0 under a cut network, with the first B13 file, which set only the first two). Syft reads a `.syft.yaml` from the folder it is
  run in (a repository can commit one, and `enrich: [all]` there sends package names to Maven Central, npm and
  others); `-c` replaces that search, so only Indie's file applies.
- The environment Indie gives Syft is yours without any `SYFT_*`, `COSIGN_*` or `SIGSTORE_*` variable (Syft never sees
  `COSIGN_PASSWORD`), plus `SYFT_CHECK_FOR_APP_UPDATE=false`; without that, Syft asks `toolbox-data.anchore.io` for
  its newest version at every run.
- `sbom.spdx.json` is copied from that temporary folder (then removed) into the bundle as a content file: the manifest
  names it with its sha256, so `check.py` fails if it is changed afterwards, as for any file (B6).

**The signature.** With `--sign-key <path>` (a Cosign private key; its password, if any, is read by Cosign from your
`COSIGN_PASSWORD`, which Indie passes on and never reads, prints or records), after the bundle is written, Indie runs:

```
cosign sign-blob --key <path> --new-bundle-format=true --use-signing-config=false --tlog-upload=false --bundle <bundle>.sigstore.json --yes <bundle>/manifest.json
```

- The manifest names every file of the bundle with its sha256, so signing it signs them all. The signature file sits
  beside the bundle folder, not in it, so the folder `check.py` checks is the same with or without a signature.
- `--new-bundle-format=true`: the file is always a Sigstore bundle (`application/vnd.dev.sigstore.bundle.v0.3+json`),
  as its name says. Cosign 2.6 writes its older format (a bare `base64Signature`) unless asked; Cosign 3 writes the
  Sigstore bundle by default.
- Beside it Indie writes `<bundle>.trusted-root.json`, holding only
  `{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}`: a trusted root that trusts no
  authority, no log and no timestamp service. Cosign 2.6 will not check a Sigstore bundle without a trusted root: it
  refuses (`trusted root is required when using new bundle format`), as observed with the network cut; the key itself
  is named on the command line, so nothing else needs trusting.
- `--use-signing-config=false --tlog-upload=false`: nothing is sent anywhere. Without them, Cosign 3 fetches a signing
  configuration and a trusted root from Sigstore's public TUF repository and writes the signature's hash to the public
  Rekor log. A public Rekor entry is only made with keyless signing and your consent, which this claim does not cover.
- The environment Indie gives Cosign is yours without any `SYFT_*`, `COSIGN_*` or `SIGSTORE_*` variable, except
  `COSIGN_PASSWORD`. `HOME` stays yours: a KMS key's client finds its credentials there (`~/.aws`, `~/.config/gcloud`,
  `~/.azure`, `~/.vault-token`), and with these flags `cosign version` and `cosign sign-blob` write nothing under it
  (checked with v2.6.6 and v3.1.7, network cut, an empty `HOME`). A reader's `cosign verify-blob` stores Sigstore's
  built-in root in `~/.sigstore`; Indie never runs it.
- Cosign must be v2.6.6 or newer (the first tested version that accepts both flags; Indie reads `cosign version` and
  compares the numbers, so v2.10.0 is newer than v2.6.6, and a pre-release of v2.6.6 is older). A version that does
  not start with three numbers, such as `(devel)` from a `go install`, is refused. Cosign 3 marks both flags
  deprecated: if a version refuses them, nothing is signed and the line says why; Indie never falls back to Cosign's
  defaults.

Anyone can check the signature with no network, with Cosign 2.6.6 or 3 whichever version signed it:

```
cosign verify-blob --key cosign.pub --bundle <bundle>.sigstore.json --insecure-ignore-tlog=true --trusted-root <bundle>.trusted-root.json <bundle>/manifest.json
```

(Cosign 3 also accepts the line without `--trusted-root`.) A changed `manifest.json` fails with `invalid signature`.

**Lines.** The bundle line gains `SBOM: sbom.spdx.json (Syft <version>, <N> packages)` and `signed:
<bundle>.sigstore.json (Cosign <version>, key <hint>, no transparency log)`. The key `<hint>` is the
`verificationMaterial.publicKey.hint` of the bundle Cosign wrote, which Indie reads from that file (never from the
key): the base64 of the SHA-256 of the public key in DER form, the same value a reader computes from `cosign.pub`
with `openssl pkey -pubin -in cosign.pub -outform DER -out pub.der`, then `openssl dgst -sha256 -binary pub.der`,
base64-encoded. Asked
for and not possible, the command exits 1 and writes nothing:
- `sbom: syft not found on PATH`, `sign: cosign not found on PATH`;
- `sign: cosign <version> is older than v2.6.6; nothing signed`, `sign: cosign version <version> cannot be compared
  with v2.6.6; nothing signed`;
- `sbom: syft exited <code>: <its last line>`, `sign: cosign exited <code>: <its last line>`; when `COSIGN_PASSWORD`
  is not set and the key is a file, the Cosign line ends `(set COSIGN_PASSWORD if the key has a password; an empty
  value for none)` (a Cosign that cannot ask for the password ends with `reading key: inappropriate ioctl for device`);
- `sign: <bundle>.sigstore.json holds no verificationMaterial.publicKey.hint` (a Cosign that wrote its older format).

The B12 footer (`onedroid claims footer`) gains the same two lines when the turn's bundle has them, with the verify
command above.

**What leaves the machine.** Nothing: both programs run with their network features off, and `onedroid egress`
lists each run as `ran syft (no network features)` or `ran cosign (no transparency log)`, with the time. "The kit
opened no connections" (P1) stays true. `scripts/egress-test.sh` runs both, with the network cut, over a
repository holding a `.syft.yaml` with `enrich: [all]` (below).

**Limits.**
- The SBOM lists what Syft finds: a `package.json` alone gives no npm package (Syft needs a lockfile or the installed
  packages).
- A key held by a KMS (`awskms://` and the like) is passed to Cosign as written; reaching the KMS is a connection
  Cosign makes, and the line says `key held by <scheme>`.
- Keyless signing (an identity from Sigstore's Fulcio) and a Rekor entry are not part of this claim.

Source: `internal/extprog/extprog.go:47` (`SyftArgs`), `:52` (`CosignArgs`), `:59` (`SyftEnv`), `:68` (`CosignEnv`, the only
place that starts either program), `internal/cli/bundleextras.go:35` (`preflight`: program found, Cosign version read),
`:82` (`runSyft`), `:128` (`sign`), `:203` (`footerWithBundle`), `:231` (`printPrograms`), `internal/egress/programs.go`
(the run log, `programs.jsonl`, apart from `egress.jsonl`: a run is not a connection).
Tests: `internal/cli/bundleextras_test.go` (`TestBundleSbomAndSignRunFakePrograms` `:91`: the argv, environment and working
directory the fake `syft` and `cosign` recorded, Syft's config file, the manifest's sha256 of the SBOM, the two files beside the
folder, the lines, the footer and the egress rows; `TestBundleSbomOrSignAskedForAndNotPossibleWritesNothing` `:287`: each
refusal line, exit 1, no folder; `TestBundleWithoutTheFlagsRunsNoProgram` `:337`;
`TestBundleSignatureWithoutKeyHintIsRefused` `:383`; `TestBundleCosignKeepsTheUsersHome` `:399`;
`TestBundleCosignVersionRefusals` `:420`; `TestBundleCosignFailureNamesThePassword` `:437`),
`internal/extprog/extprog_test.go`. The
fake programs are shell scripts, so the tests are skipped on Windows. The real programs run in the network-cut rows of
`scripts/egress-test.sh` (skipped, not failed, when `syft`, `cosign` or `ssh-keygen` is not on `PATH`). Not shown by a
test yet: a changed `sbom.spdx.json` failing `check.py` (shown by hand, below).

Shown (21 Dec 2026): `sh scripts/egress-test.sh <onedroid>` with Syft v1.58.0, Go and Cosign v2.6.6 on `PATH`, then
with Cosign v3.1.7, each in a network namespace with no DNS and no route, ran from a Go repository whose `.syft.yaml`
asks for `enrich: [all]` and `check-for-app-update: true`. A listener on 127.0.0.1, with `HTTPS_PROXY` and
`HTTP_PROXY` pointing at it, logs every connection attempt (a cut network makes an attempt fail silently, and Syft still
exits 0); Syft run by hand with the repository's own file is the control that shows the listener sees them. It sees
only programs that honour the proxy variables (Go's `net/http` and the `go` command do). With the first B13 file the
same script failed `bundle: syft and cosign tried no connection (1)` with `CONNECT proxy.golang.org:443`; with
today's:

```
PASS  claims bundle --sbom --sign-key (syft, cosign) exit 0
PASS  bundle: syft and cosign tried no connection (0) exit 0
PASS  control: syft by hand with the target's .syft.yaml tries 4 connection(s) exit 0
PASS  bundle line: SBOM by Syft          exit 0
PASS  bundle line: signed, no transparency log exit 0
PASS  cosign verify-blob (offline, the line Indie prints) exit 0
PASS  cosign verify-blob: a changed manifest fails exit 1
PASS  the target's .syft.yaml is left as it was exit 0
PASS  egress: ran syft (no network features) exit 0
PASS  egress: ran cosign (no transparency log) exit 0
PASS  egress before post                 exit 0
PASS  egress: no kit connections yet     exit 0
69 passed, 0 failed
```

Tested so far by hand only, with the network cut (21 Dec 2026): the flags' behaviour on Cosign v2.2.4, v2.6.6 and
v3.1.7 and Syft v1.58.0; a bundle signed with the line above by v2.6.6 and by v3.1.7 checked by both versions with the
verify line above (each `Verified OK`, each failing once `manifest.json` changed); the hint equal to the base64
SHA-256 of the DER public key for both. Through Indie, in a second, separate test (21 Dec 2026, Syft v1.58.0,
Cosign v2.6.6 and v3.1.7, network cut): both lines and a `check.py` pass; a `.syft.yaml` that excludes everything,
in the working folder, in `$HOME` or under `$XDG_CONFIG_HOME`, changes nothing; another key's `cosign.pub` fails to
verify on both versions; a changed `sbom.spdx.json` fails `check.py` (`K2`).

### B14. The claim witness can be switched on for one session, and for one kind of output; every turn end whose claims the witness did not check says `claims not checked by witness`, in the turn-end line, in the session's saved audit and on the dashboard.

Many sessions often share one Indie home (one machine, one `$HOME`). B9's `onedroid claims remote show|fix|releases`
is one setting for all of them: switched on for one session, every session there sends its claims and spends the
key's credits. And a turn whose claims were not sent said nothing at all, so a reader could not tell "checked and fine"
from "never checked".

**One session.** `--session` sets the mode for one session only, as `onedroid claims ask --session` does (B3): the id
from `$CLAUDE_CODE_SESSION_ID`, the variable Claude Code sets in every Bash call of a session, or `--session ID`.

```
onedroid claims remote releases --only document --session --yes
onedroid claims remote off --session
onedroid claims remote default --session
```

- `show`, `fix` or `releases` with `--session` turns the witness on for that session in that mode, with the session's
  own consent (`--yes`, or a typed `y` in a terminal, as B9), recorded with its time for that session only. The key
  stays the home's (`onedroid claims remote key`); without one, nothing is turned on, as B9.
- `off --session` sends nothing from that session, whatever the home's setting.
- `default --session` drops the session's own setting: the home's applies again.
- A session's setting wins over the home's. `--url` and `--rounds` stay the home's and are refused with `--session`.
- The setting is a file named after the session id (`<id>.json`) under `<home>/claims-remote/sessions/`, never read
  or written through a link, so it touches no other session and survives a re-init. A setting that cannot be read
  counts as off for that session at its turn ends (nothing is sent), and the reason goes to `errors.log`.
- `onedroid claims remote` (the status) says, inside a session, whether that session follows the home's setting or has
  its own; the home's `off` says how many sessions keep their own setting on; `onedroid egress` names them too.

**One kind of output.** `releases --only <kinds>` checks only the turns that made those kinds (B12's table: `release`,
`pull-request`, `deploy`, `document`, comma-separated). `releases` without `--only` is all four, as in B12. `--only` is
refused with `show` and `fix`, which check every turn with claims. It works for the home (no `--session`) and for one
session. The consent text names only the kinds chosen.

**Every turn end with claims says whether the witness checked them.** When the witness answered, B9's lines say so
(`Claim witness: …` under the claims), and B12's `witnessed (…)` line for a release, pull request, deploy or document
turn. Otherwise the turn end ends with

```
claims not checked by witness (<why>)
```

where `<why>` is one of:
- `witness off`: the home's mode is off and the session has no setting of its own;
- `witness off for this session`: `off --session`, or a session setting that cannot be read;
- `no key or consent: onedroid claims remote key, then onedroid claims remote releases --yes`: B12's line until now,
  `not witnessed: no key or consent`, which this changes;
- `only <kinds> turns are checked`: `releases` mode, and this turn made none of those kinds (`only release, pull
  request, deploy and document turns are checked` without `--only`);
- the witness's error, as B12 (`401`, `402`, `403`, unreachable, `out of time`): B12's `not witnessed: <error>`, which
  this changes. B9's `Claim witness: not checked: …` line stays above it.

B12's `not witnessed: no claims` stays: that turn has no claims to check. A turn end with no claims block shows no
witness line, as before.

**Where it shows.**
- The turn-end line goes to the terminal. Claude Code keeps it in the session's transcript, in the Stop hook's
  `stop_hook_summary` entry.
- The saved turn audit (`audits/<session>.jsonl`, one line per turn end with claims) keeps it in `witness`: the line's
  own words, `claims not checked by witness (<why>)`, or, when the witness answered,
  `checked=<n> supported=<n> not_supported=<n> cannot_witness=<n> credits=<n>`, and, when a quote or test log check
  answered, ` quotes_found=<n> quotes_absent=<n> tests_as_claimed=<n> tests_not_as_claimed=<n>` after it.
- `onedroid show` prints it in the session's timeline, under the turn's last message, as a `witness` row with `-` for
  its number.
- The dashboard's session page shows it on the turn, under its marks: the not-checked line as it is, or
  `witness: <n> supported, <n> not supported, <n> cannot witness; <n> credits`, with quotes and test logs apart as in B9,
  also for an audit saved before v0.6.35. `onedroid show` prints the same words.

**Limits.**
- The key and the agent key (`claims remote agent-key`) stay one per home, so the witness cannot tell which session
  of that home sent a claim. Records name the session id.
- A session that has ended keeps its file; `default --session ID` removes it.
- It is not an entry of the session's record, so `onedroid sessions verify` does not cover it and a connected plane is
  not sent it. A plane that does not know the kind would report each missing number as lost data.
- Every session of a home with the witness off now ends each turn that has claims with `claims not checked by witness
  (witness off)`: one more line per turn, on purpose.
- Not run against a real witness: the tests use a fake witness on 127.0.0.1, as B9's and B12's do.

Source: `effectiveRemote`, `witnessTurnLines`, `notCheckedWhy`, `parseOnly` (`internal/cli/remotesession.go`),
`stopAudit` (`internal/cli/auditstop.go`), `sessionArg`, `remoteOffOrDefault`, `remoteOn` (`internal/cli/claimsremote.go`),
`SetSessionRemote`, `SessionRemoteState` (`internal/recorder/remotesession.go`), `witnessWords`
(`internal/cli/remotesession.go`), `showCmd` (`internal/cli/blackbox.go`), `Saved` (`internal/witnessline/saved.go`).
Tests: `internal/cli/remotesession_test.go` (`TestSessionOwnSettingSendsOnlyThatSession`,
`TestSessionOffWinsOverTheHome`, `TestEgressNamesSessionsTurnedOnForThemselves`, `TestOnlyDocumentTurnsAreChecked`,
`TestOnlyForTheHomeAndItsStatus`, `TestRemoteSessionArgumentsRefused`, `TestSessionSettingIsNeverReadThroughALink`,
`TestEveryTurnEndWithClaimsSaysWhetherTheWitnessChecked`, `TestShowModeTurnWithoutReleaseKeepsB9Lines`,
`TestParseOnlyAndKindsText`), `TestTheWitnessWordIsNotAnEntryOfTheRecord` (same file),
`TestDashboardShowsWhetherTheWitnessCheckedTheTurn` (`internal/ui/audits_witness_test.go`), and B12's tests with the
new lines (`internal/cli/witnessturn_test.go`, `TestRemoteOffConnectsNowhere`).

### B15. `onedroid claims bundle --scan <folder> --scan-rules <file|folder>` adds the result of a Semgrep scan with your own rules; it runs the Semgrep you installed, with its network features off, and names the files Semgrep says it skipped.

A release's claims bundle (B5) can also carry the result of a code scan. Indie does not scan code itself and carries no
scanner and no rules: it runs [Semgrep](https://github.com/semgrep/semgrep) when it is on your `PATH`, with rules you
name, and only when you ask.

```sh
onedroid claims bundle <session> --seq N --out bundle --scan ./src --scan-rules ./rules
```

**The run.** Indie runs, with no shell, in the scanned folder:

```
semgrep scan --config <rules, absolute path> --metrics off --disable-version-check --disable-nosem --no-rewrite-rule-ids --json --verbose <folder, absolute path>
```

- `--metrics off --disable-version-check`: with `--metrics off` alone Semgrep still contacts `semgrep.dev`; with both
  flags, and rules from your disk, it tried no connection.
- `--scan-rules` is required and must be a file or folder on this machine. Indie turns it into an absolute path before
  Semgrep sees it: Semgrep takes a name such as `p/python` as a rule pack of its registry, even when a folder of that
  name exists. Registry packs are never used: they need the network, and their licence (Semgrep Rules License v1.0) is
  not an open source one.
- `--disable-nosem`: a `# nosemgrep` comment in the code does not hide a finding.
- `--verbose` makes Semgrep list files it skipped, and why (not all of them: see Limits).
- In the scanned folder, because 1.60.0 and 1.100.0 read `.semgrepignore` from the folder they are started in, and 1.130.0 and
  newer from the scanned one. Started there, all five versions tried left out the same files.
- The environment Indie gives Semgrep is yours without any `SEMGREP_*`, `SYFT_*`, `COSIGN_*` or `SIGSTORE_*` variable:
  `SEMGREP_RULES=p/python`, for one, fetches that pack. Indie adds `SEMGREP_SETTINGS_FILE`, `SEMGREP_LOG_FILE`
  and `TMPDIR`, all in a temporary folder it removes afterwards: 1.100.0 and 1.130.0 leave a copy of the rules in `TMPDIR`. `HTTP_PROXY`, `HTTPS_PROXY` and `ALL_PROXY`, in capitals and in small letters,
  become `http://127.0.0.1:9`, a port where normally nothing listens, and `NO_PROXY` is taken out: whatever would still make Semgrep ask for
  something gets nothing.
- **Join rules are refused.** A rule with `mode: join` names other rules (`join: refs: - rule:`), and Semgrep resolves each name as it
  does `--config`: a registry name or a URL is fetched, and a file outside `--scan-rules` is not in the sha256 of the rules. Indie
  refuses every rules file with such a rule, also one that names no other rule. It searches the text of the file, or of the
  folder's `.yaml` and `.yml` files, for `mode: join` in the ways YAML and JSON write it, so a rule that only quotes
  `mode: join` is refused too; one about `os.path.join` is not.
- Semgrep must be 1.60.0 or newer (the oldest version tested). Indie asks with `semgrep --version --disable-version-check`, in the
  same folder and environment: `semgrep --version` alone contacts `semgrep.dev`.
- Both paths are the real ones: when the folder or the rules you name are a link, Indie gives Semgrep what the link points to.

**What goes into the bundle.** One content file, `scan.json`, which Indie writes itself; the manifest names it with its
sha256, so `check.py` fails if it is changed afterwards (B6). It holds only:
- Semgrep's version and the sha256 of the rules;
- per finding: the rule id, the severity, the path relative to the scanned folder, the start and end line;
- per path not scanned: the relative path and Semgrep's reason. A path can be a whole folder. A reason or a severity that is not
  one word (letters and `_`) is written as `other`;
- per file read only in part: the relative path; per rule that ran out of time on a file: the rule id and the relative path;
- per other warning: the relative path, if it has one.

A path goes into one list by these rules, because Semgrep can name one file in `scanned`, in `skipped` and in `errors` at once:
- in `skipped` and not in `scanned`: not scanned;
- in `scanned`, with a `Timeout` warning: that rule ran out of time on it;
- in `scanned`, with a `PartialParsing` warning, or in `skipped` too with no `Timeout` for it: read only in part. A file can have
  both a timeout and a part that was not read; then it is in both lists;
- any other warning, also a `Timeout` or `PartialParsing` for a file that is not in `scanned`: another warning;
- a path outside the scanned folder is not written.

Semgrep's own JSON is never copied: it can hold the matched source text, so a secret too, and absolute paths. The
fields above are a fixed list, so `message`, `lines`, `metavars`, the text of `errors`, and any field a later Semgrep
adds, stay out. The rules are not copied either, because their licence may forbid passing them on.

The sha256 of a rules file is that of its bytes. For a folder it is the sha256 of a text with one line per file under
it, `<sha256 of the file>  <path relative to the folder, with />` and a newline, sorted by path in byte order; every
file counts, whatever its ending. It is taken before and after the scan, and must be the same.

**Line.** The bundle line gains `scan: scan.json (Semgrep <version>, rules sha256 <hash>, <N> findings in <K> files;
<S> paths not scanned: <reasons>; <P> files read only in part; <T> times a rule ran out of time on a file; <W> other
warnings)`; a part whose count is 0 is left out, but `<N> findings` is always there. It says "paths", because one can be a folder. It never says "clean", "passed" or "secure". Findings do
not make the command fail: it reports, it does not judge. The B12 footer (`onedroid claims footer`) gains the same line when the turn's bundle has a scan.

Asked for and not possible, the command exits 1 and writes nothing:
- `scan: semgrep not found on PATH`;
- `scan: semgrep <version> is older than 1.60.0`, `scan: semgrep's version could not be read`;
- `scan: --scan needs --scan-rules`, `scan: --scan-rules needs --scan`;
- `scan: --scan must be a folder on this machine`;
- `scan: --scan-rules must be a file or folder on this machine` (also for `auto`, a URL or a registry name);
- `scan: --scan-rules holds a link: <path>`, `scan: --scan-rules holds a file name with a newline`,
  `scan: --scan-rules holds something that is not a file or folder: <path>` (a pipe, for one);
- `scan: --scan-rules holds a join rule (mode: join), which can use rules from elsewhere: <path>`;
- `scan: the rules changed during the scan`;
- `scan: semgrep could not be run: <why>`, `scan: semgrep exited <code>`, `scan: semgrep reported <n> errors`, `scan: semgrep's output could not be read`: the
  text of Semgrep's own message is not repeated, because it can quote source. An entry of `errors` with level `error`, or with a level Indie
  does not know, counts here, also when the exit is 0: a rule that does not load is one, and the findings of the other rules would
  look like the whole result. An entry with level `warn` or `info` does not refuse; it is in the line, as above;
- `scan: semgrep scanned 0 files` (Semgrep itself exits 0 and reports 0 findings on an empty folder).

**What leaves the machine.** Nothing: `onedroid egress` lists the run as `ran semgrep (no network features)`, with the
time, and "The kit opened no connections" (P1) stays true.

**Limits.**
- The scan finds only what your rules look for. 0 findings says nothing about the rest.
- **Not every file left out is listed.** Semgrep says nothing about a file in a language that none of the rules covers, a file
  whose language it does not recognise (a Python file with no ending), a link, or a file that git ignores, so neither does
  Indie. 1.60.0 and 1.100.0 also say nothing about a file that `.semgrepignore` leaves out when no rule covers its language.
- Without a `.semgrepignore`, Semgrep uses a list of its own: `tests/`, `test/`, `vendor/`, `build/` and `node_modules/`, among
  others, and from 1.130.0 also `*.min.js`. So by default your tests are not scanned. These are listed. A `.semgrepignore` in
  the folder is used in place of that list.
- Files over 1 MB are not scanned, and are listed.
- From 1.130.0, in a folder that is not a git repository, one path can stand for a whole folder (`node_modules/m`), so the number of
  paths not scanned can be lower than the number of files.
- A value that stands in a file name or in a rule id is written to `scan.json`.
- A join rule in a spelling the search does not see (the word `mode` written with escapes, for one) reaches Semgrep. It can fetch
  nothing, but a file on this machine that it names is read, and the sha256 of the rules does not cover that file.
- The dead-end proxy stops only what honours the proxy variables. Semgrep's own requests for rules do.

Source: `internal/extprog/semgrep.go` (the command lines and the environment), `internal/cli/bundlescan.go` (the flags' checks,
the run, the rules' sha256, `scan.json` and the line), `internal/cli/joinrule.go` (the search for a join rule).

Tests: `internal/cli/bundlescan_test.go`. A fake `semgrep` on `PATH` records its argv, environment and folder, which are
asserted (`TestBundleScanRunsSemgrepWithItsNetworkFeaturesOff`, with the manifest's sha256, the footer and the egress line);
each refusal above gives its line, exit 1 and no bundle (`TestBundleScanRefusals`); a planted value in every free-text field of
the fake's JSON, and the absolute path of the folder, are nowhere in the bundle (`TestBundleScanCopiesNoTextOfTheSource`); a file
in `scanned`, `skipped` and `errors` at once goes into the lists above (`TestBundleScanPutsEachPathInItsList`); the sha256 of a
rules folder is one computed with `sha256sum` (`TestBundleScanRulesFolder`); a changed `scan.json` fails `check.py`
(`TestBundleScanChangedAfterwardsFailsTheChecker`, run where `ONEDROID_CHECK_PY` names it); the spellings of a join rule are seen, and
ordinary rules are not taken for one (`TestBundleScanSeesAJoinRule`). The fake is a shell script, so these
are skipped on Windows. The real Semgrep runs in the network-cut rows of `scripts/egress-test.sh` (skipped, not failed, when
`semgrep`, `python3` or `ssh-keygen` is not on `PATH`).

Shown (23 Dec 2026): `sh scripts/egress-test.sh <onedroid>` with Semgrep 1.60.0, 1.100.0, 1.130.0, 1.160.0 and 1.190.0 on
`PATH`, one after the other, in a network namespace with no DNS and no route, with `SEMGREP_RULES=p/python` set and the listener
described in B13 at `127.0.0.1:9`, where Indie points Semgrep's proxies. For the join rules the same listener is a web server that the
rules name by its address; `a join rule Indie does not see` writes `mode` with an escape. The folder has a finding behind a `# nosemgrep` comment, a file with a syntax error and a `tests/` folder. The
version call and both runs are under the listener. The same on all five, but for the version (B13's rows were
skipped: no `syft` or `cosign` on that `PATH`):

```
PASS  the listener stands where Indie points Semgrep exit 0
PASS  claims bundle --scan: a rule that does not load exit 1
PASS  refused by what Semgrep reports    exit 0
PASS  refused: nothing written           exit 0
PASS  claims bundle --scan (1.190.0)     exit 0
PASS  scan: semgrep tried no connection (0) exit 0
PASS  scan line: findings, skipped, read in part exit 0
PASS  the bundle holds no matched text and no path of the scan exit 0
PASS  claims bundle --scan: a join rule  exit 1
PASS  refused by its rules               exit 0
PASS  a join rule Indie does not see     exit 1
PASS  refused by Semgrep's end           exit 0
PASS  join rules: nothing asked the server (0) exit 0
PASS  join rules: nothing written        exit 0
PASS  control: the join rule by hand asks the server (4) exit 0
PASS  nothing left in the temporary folder exit 0
PASS  egress: ran semgrep (no network features) exit 0
PASS  control: semgrep by hand tries a connection (4) exit 0
76 passed, 0 failed
```

By hand, not through Indie (23 Dec 2026, Linux, no route out, `HTTPS_PROXY` and `HTTP_PROXY` pointing
at a listener that logs each attempt; it sees only programs that honour those variables):

| Run | Exit | Connection attempts |
|---|---|---|
| own rule file, no flags (1.190.0) | 0 | 4, `semgrep.dev:443` |
| own rule file, `--metrics off` only (1.190.0) | 0 | 4, `semgrep.dev:443` |
| own rule file, both flags (1.60.0, 1.100.0, 1.130.0, 1.160.0, 1.190.0) | 0 | 0 |
| `--config p/python`, both flags (1.190.0) | 2 | 4 |
| the same, with a local folder `p/python` (1.190.0) | 2 | 4 |
| that folder by absolute path, both flags (1.190.0) | 0 | 0 |
| `SEMGREP_RULES=p/python`, no `--config`, both flags (1.190.0) | 2 | 4 |

The full command line above gave the same 3 findings, exit 0 and 0 attempts on all five versions. With a planted value
and a rule whose message quotes it, the value was in Semgrep's own JSON on all five, and so were absolute paths.
What this text says of skipped files, start folders, warnings and time-outs was seen on the same five versions, on small
folders made for it. A rule that does not load ended with exit 2 or 7, but on 1.100.0, 1.130.0, 1.160.0 and 1.190.0 with exit 0
when a scanned file was also read only in part.

## 3. Token burn and cost

### C1. In a repository that opted in, each commit gets `Valor:` lines with tokens per model and the ticket key, read from Claude Code's own transcripts.

```sh
onedroid init --opt-in        # in the clone: four git hooks, the mark, .github/valor.yml
git add .github/valor.yml
git commit -m "Opt in to OneDroid cost lines"   # carries no Valor: lines
# the session then spends tokens (here: 4,000 in, 500 out, 20,000 cache read, 3,000 cache write)
git add hello.txt
git commit -m "ABC-7 add hello.txt"
git log -1 --format=%B
```

```
ABC-7 add hello.txt

Valor: id=01M7Q39FHCYXWFR0KGCJ070962 ticket=ABC-7 model=claude-sonnet-5-5 in=4000 out=500 cr=20000 cw5=3000 cw1h=0
```

Before the commit, `onedroid status` listed the same numbers as "not in a commit yet":
`claude-sonnet-5-5  4,000  500  20,000  3,000  0  $0.02`, `Owner decided by: paths 100%`.
The transcript here was the replayed one (A0 note); the counting code reads the same files Claude
Code writes.
Source: `internal/valorline/valorline.go:38` (`String`, the line format), `:63` (`Parse`), `internal/account/account.go:47` (`Run`),
`internal/transcript/scan.go:37` (`Scan`), hooks in `internal/hook`.
Tests: `internal/cli/scenario_test.go` (`TestScenarioAmend` `:79`, `TestScenarioOptInCommitWritesNothing` `:423`,
`TestScenarioTicketFromFirstPromptAndExtraPattern` `:519`). How a commit is counted:
[COST-LINES.md](COST-LINES.md).

**Limit:** opting in shows spend per author in `git log` to anyone who can read the repository.

### C2. `onedroid report` totals the commits' lines per ticket and per model at dated list prices, counting each `(id, model)` once.

```sh
onedroid report
```

```
3 commit(s), 1 with 'Valor:' lines; 1 line(s) counted.

ticket                                   in          out     cache read    cache wr 5m    cache wr 1h   list price
ABC-7                                 4,000          500         20,000          3,000              0        $0.02

model                                    in          out     cache read    cache wr 5m    cache wr 1h   list price
claude-sonnet-5-5                     4,000          500         20,000          3,000              0        $0.02

Total: 27,500 tokens, $0.02 at list price (prices of 2026-11-23; not a bill).
```

`onedroid report --json` gives the same with `usd_list_price: 0.0225` and `price_effective_from: "2026-10-15"`;
`--csv FILE` writes a CSV; `--pr N` builds it from a GitHub PR's commits. Prices are list prices with
a source URL each in `internal/prices/prices.json`; they are not your bill (on a subscription an extra token
costs nothing until the limit).
Source: `internal/report/report.go:77` (`Build`), `internal/prices/prices.go:96` (`Parse`: every entry dated and checked), `:141` (`At`: the price in force on a date).
Tests: `TestBuildCountsOnceAndPrices` (`internal/report/report_test.go:18`), `TestNoTicketBucketAndEstimates` (`:85`),
`TestScenarioReportCSV` (`internal/cli/scenario_test.go:548`).

### C3. `onedroid init --backfill` counts this checkout's past spend as local-only estimates that `onedroid report` shows apart from commit lines.

```sh
onedroid init --backfill --days 30
onedroid report --json
```

```
Backfill: 19,910 tokens from 2026-10-19 to 2026-11-18 10:29, kept locally as estimates for `onedroid report`.
```

and the JSON has an `estimates` array (`"estimate": true`, `"commit": ""`) and an `estimate_total`, next to the
commit rows; the estimates are in no commit and no git note. `--no-estimates` leaves them out.
Source: `internal/cli/main.go:641` (`backfillCmd`), `internal/mark/mark.go:397-402`.
Test: `TestNoTicketBucketAndEstimates` (`internal/report/report_test.go:85`).

### C4. `onedroid report --by commit|repo|day|session` groups spend by that key; `--repo PATH` (repeatable) covers several repositories.

Per commit and per repo come from the commits' `Valor:` lines (what was recorded at commit
time). Per day (UTC) and per session come from the transcripts of the recorded sessions, so they
also count spend that never reached a commit; they are labelled ESTIMATE. Same fixture as UI4.

```sh
onedroid report --by day
onedroid report --by repo --repo <scratch>/alpha --repo <scratch>/beta
onedroid report --by commit
```

```
day                                        in          out     cache read    cache wr 5m    cache wr 1h   list price
2026-11-01                          1,000,000       50,000      2,000,000              0              0        $5.40
2026-11-02                          2,500,000      180,000      3,000,000              0              0        $9.20
2026-11-03                              1,000        1,000              0              0              0 $0.00 +unpriced

Total: 8,732,000 tokens, $14.60 +unpriced at list price (ESTIMATE) (prices of 2026-11-23; not a bill).
Days are UTC.
1 recorded session(s) have no transcript on this machine and are not counted: cccccccc-1111-2222-3333-444444444444.
Not in the price list: some-future-model.

repo                                       in          out     cache read    cache wr 5m    cache wr 1h   list price
<scratch>/alpha                     1,000,000      200,000      5,000,000              0              0        $9.00
<scratch>/beta                      2,000,000      100,000              0              0              0        $5.00

Total: 8,300,000 tokens, $14.00 at list price (prices of 2026-11-23; not a bill).

commit                                     in          out     cache read    cache wr 5m    cache wr 1h   list price
211cc61f1ee3                                0      200,000      5,000,000              0              0        $5.00  alpha: fix <b>edge</b> case
32246d897a3f                        1,000,000            0              0              0              0        $4.00  alpha: add parser
```

`--by session` gives one row per recorded session (`aaaaaaaa-… $9.60`, `bbbbbbbb-… $5.00 +unpriced`).
`--json` and `--csv FILE` carry the grouping (`"by": "commit"`, a `by,name,label,…` CSV header).
`onedroid report` with no `--by` is unchanged (C2). A recorded session whose transcript is gone is
named, not counted; a model missing from the price list is named and its rows are marked `+unpriced`.

Source: flag `internal/cli/main.go:947`, grouping `internal/report/breakdown.go`.
Tests: `TestReportByCommit` (`internal/cli/reportby_test.go:60`), `TestReportByRepoWithSeveralRepos` (`:79`),
`TestReportByDayAndSessionFromTranscripts` (`:104`), `TestReportByCSVAndJSON` (`:123`), `TestReportByRefusals` (`:157`).

Limits: backfill estimates (C3) are not merged into `--by`. Per day and per session come from
this machine's transcripts, not from a repository, so `--by day` with `--repo` or `--pr` exits 2
with a message (tested in `TestReportByRefusals`).

### C5. The dashboard's Costs page shows the same numbers as `onedroid report --by`.

In the fixture both give `$14.60 +unpriced` per day and per session, and `$9.00` / `$5.00` per repo
(UI4 and C4 above). Both are built by the same code: `internal/ui/costs.go:50` calls the
`internal/report` breakdown that `onedroid report --by` prints.

### C6. Posting a PR comment with the cost needs GitHub. (not yet shown)

`onedroid post --dry-run` builds the comment; sending it calls GitHub. Not run here (no GitHub repository
in the isolated home). Tests: `internal/post`, `TestScenarioPost` (`internal/cli/scenario_test.go:607`).

---

## 4. Leaked-credentials monitor

### D1. A prompt that carries a key you registered is refused before the model sees it, and the key's value is never written to the record.

```sh
printf 'zq9-demo-own-key-7f3a91c2d8e4b605\n' | onedroid keys add work-token
# Registered "work-token". Only salted hashes (of the key and of its first 12 characters) and the length are kept; the key itself is not written anywhere.
printf '%s' '{"session_id":"cccccccc-3333-4333-8333-000000000003","hook_event_name":"UserPromptSubmit","cwd":"/tmp","prompt":"deploy with zq9-demo-own-key-7f3a91c2d8e4b605"}' | onedroid hook claude UserPromptSubmit
```

```
{"decision":"block","reason":"onedroid: This prompt was not sent: it carries your registered key \"work-token\" (rule own-key). Remove it and send again. Its text is still in Claude Code's own transcript on disk."}
```

```sh
grep -rlE "zq9-demo-own-key|AKIAIOSFODNN7EXAMPLE" "$VALOR_HOME"    # no output, exit 1
```

This holds however large the prompt or the tool input is: your registered keys are looked for in all of it (by the
bounded search below, main's search past its budget), so a key after megabytes of other text is refused and alerted on
too. The generic credential patterns read only the first 1 MiB (and 4 KiB past it); past that, a `collection_gap` says
"only the first 1048576 bytes were checked for credential patterns; your registered keys were looked for in all of
it", and an alert for a key found there carries no excerpt, since the text around it was not checked for other
credentials. (Before 27 Nov 2026 the refusal read only that first 1 MiB too: Argus finding I-5, a prompt with the key
after 1.1 to 4.1 MB of filler went to the model with no alert, though the record redacted it.)
The reason names the label, never the value. A refused prompt is still in Claude Code's own transcript
on disk: refusing keeps it from the model, not off the disk. The same refusal applies to a tool call's
input (`PreToolUse` answers `permissionDecision: deny`). Real Claude Code behaviour on a block answer is
Claude Code's, not shown here.

The same holds when the key sits inside a larger credential, such as `Authorization: Bearer <your
key>.<more>` or `API_KEY=<your key>.<more>`: the prompt is refused, the alert names your key, and the
whole credential reads `[REDACTED:own-key]` in the record. Two of your keys in one credential read as
one marker, and the refusal and the alerts name both. Your keys and the generic patterns are redacted
from one merged set of spans per pass (the pass repeats until the text stops changing), so a credential beside your key (`AWS_ACCESS_KEY_ID=<key id> <your key>`) keeps its own
marker. One that shares a single credential with your key is part of it and reads `[REDACTED:own-key]`:
`AWS_ACCESS_KEY_ID=<key id>,<your key>` is one assignment value. `guard.own` finds your key wherever it
sits in a run of the characters keys are made of: whole, as one part of a path even when the key itself holds
`/` or `.`, after `=` or an escape, or glued into a longer token (`<your key>~…`, `AKIA…<your key>`,
`mcp__<your key>__tool`). `keys.json` holds, per key, two salted HMACs and the length, never the value: the
HMAC of the whole key, and a prefix tag, the first 16 bits of the HMAC of its first 12 characters (12 is the shortest
key `onedroid keys add` takes, so every key has one). `guard.own` computes one tag per offset of a run and, where a
tag matches, one full HMAC per distinct length of the keys that have that tag. So a check costs one short HMAC per
byte of the text's key-character runs, plus the full HMACs of the tag hits: few for keys that start differently, but
keys that share their first 12 characters (`sk-ant-api03`) share a tag, and a text that repeats those characters is a
hit for each of their lengths every 12 bytes. The result is kept for the last 4 texts of 1 KB or more, so one hook's
repeated redactions of a large text pay once. This work is bounded per hook, not per text: it is added up over every
text one hook checks or redacts (`guard.fastTake`), and done while the hook's total stays at most `ownFastBudget`
(4,000,000 HMACs: about 2 s when they are tag HMACs, at most about 7 s if every one were a full HMAC of a
512-character key). Before the bound, 100 keys starting `sk-ant-api03` and a Stop with two Bash commands of 4 MB of
`sk-ant-api03` repeated took 64 s where main took 7.5 s, and 12 commands of 4 MB of base64 with one key 52 s where
main took 22 s. Once a text would take the hook past the budget, your keys are searched the way main searched them
(`ownLegacy`, below) on the rest of that text and on every later text of the hook: found wherever main found them,
no longer when glued inside a longer token, and the hook says so: a `systemMessage` ("this hook read more text than
it can search in time: in the rest of it, N registered key(s) were looked for as whole tokens, path segments and
after '=', not inside longer tokens.") and a `collection_gap` with the same text. What the tag gives away: whoever
has `keys.json` has the salt, so could always test guesses of a whole key against its HMAC. The tag also lets them guess the first 12 characters
apart from the rest: against the tag alone first, then the rest against the full HMAC for each guess that fits.
With b1 random bits in the first 12 characters and b2 in the rest, that takes 2^b1 + 2^(max(0, b1−16) + b2)
guesses instead of 2^(b1+b2), so `keys.json` gives away at most 17 bits about a key (at most min(16, b1, b2) + 1). A
key with fewer than about 64 random bits in all is guessable from `keys.json` alone, as it always was from the full
HMAC. For an AWS key id's shape (`AKIA` and 16 random base-32 characters, 80 bits), the guessing falls from 2^80 to
2^64; the 32-bit tag an earlier build kept made it 2^48, about 39 GPU-hours. The cost side: with 16 bits a tag
matches by chance once per key per 65,536 offsets, and each such false hit costs one full HMAC that matches nothing
(with 100 keys about 1,500 full HMACs per million tag HMACs, well under 1%). A key registered
by an older onedroid has no tag, or a tag of another size: it is still found, by hashing every
stretch of its length at every offset of the key-character runs, which costs (bytes of those runs) x (the distinct
lengths of such keys) full HMACs. The bound is per hook, not per text: the work is added up over every text one
hook checks or redacts (one hook uses one guard, `guard.slowTake`), because a hook redacts many texts apart (the
Stop's verdict each Bash command of the session, PreToolUse each key name of a tool input), and a bound per text let
a Stop with 50 commands of 9,900 bytes and 100 such keys, each command just under it, run 70 s where main took
0.4 s. The search is done while the hook's total stays at most `ownSlowBudget` (1,000,000: about 1.4 s in the worst
case measured, one 512-character key and 1 MB of base64; main took 0.06 s for 1 MB and 20 such keys, the unbounded
search 11 s). Once a text would take it past that, for those keys only, that text and every later text of the hook
fall back to main's search (`ownLegacy`): the whole run, each part of it between `/` and `.`, the parts either side
of each `=`, the run without a trailing `.`, and each of these again after an escape's letters. So such a key is
found wherever main found it (a whole token, a path segment, after `=`, before a trailing `.`), no longer when it is
glued inside a longer token, and a hook spends at most about the budget on the slow search beside what main's
search costs it (through the binary that Stop took 1.8 s, and 2.0 s with 100 commands; a PreToolUse with 100 key
names of 9,900 bytes 2.0 s, main 0.8 s). Keys with a current tag are bounded apart, by `ownFastBudget`
(above). When the fallback is taken the hook says so where you see it: a `systemMessage` on its output ("N
key(s) registered by an older onedroid: add them again (`onedroid keys list` shows how) to have them found inside
longer tokens on large texts."; Claude Code shows it to you, not to the agent), after the Stop audit's report on a
line of its own when there is one (it never replaces it), and a `collection_gap` in the session's record with the
same text, never a label's value or a key. `onedroid keys list` and `onedroid doctor` name the keys to add again;
adding each one again, with the same label, gives it a tag: it is then searched the fast way, under `ownFastBudget`,
like every other key.
The dashboard (`guard.hide`) hides a key you registered after a text was recorded,
and leaves the markers the kit wrote as they are (a rule's id, or `own-key` bare or with a label you
registered); anything else in brackets is redacted like any text. `guard.hide` changes only a text that holds
one of your keys; a text without one was already redacted when it was recorded. `redact.Redact` (the generic rules
alone, for a caller that does not read your keys) and `guard.redacted` (the record,
the verdict and its strings, with your keys; `guard.hide` and `guard.rehide` end in it) both repeat their pass
until the text stops changing (`redact.Settle`) and give the same answer on every call, so redacting a text
twice gives what redacting it once gives. So a marker keeps its name (`AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]`
no longer turns into `[REDACTED:secret-assignment]` when the verdict redacts its strings again).
`redact.BesideMarkers` is the one rule, for both, for what sits beside a marker the kit wrote inside a match:
text with no letter or digit (space, `, ; : = - _ . / \ " '`, or closing punctuation such as `).`, `!`, `|`,
`` ` ``, `?`) stays while the pieces of that match hold at most 7 characters in all, per match (one value), one
less than the shortest value any rule calls a credential; anything else there, or anything past 7 characters,
is redacted, and the redacted pieces of one match become one marker (from the first to the last, over the
markers between them), so a long value of markers and joiners never grows. `redact.Redact` keeps `own-key`
only bare; `guard.redacted`, `guard.hide` and `guard.rehide` also keep `own-key:<a label you registered>`. The
verdict's cuts (600 characters for the final message, 240 for a claim, `verdict.cutLine`) and the record's
(`recorder` `cutLine`, `summaryMax`) never split a marker: `redact.Cut` ends the text before one it would cut,
so the marker is dropped whole and a later pass does not rename its open half. A private key cut off before its
END line is redacted from its BEGIN line to the end of the last following line that holds a run of 16 or more
base64 characters, prose on those lines included (rule `private-key` v4); an AWS key id is found also when
glued after a word character (`mcp__AKIA…`, v2), and a Slack token after an escaped line break (`\nxoxb-…`,
v2). A pause reason is redacted the same way (`guard.redacted`, in `Pause`) before it is stored, and again, with
the keys known then (`guard.rehide`, in `pauseReason`), when a paused session's tool call is refused.
Source: `redact/redact.go:479` (`Redact`), `:485` (`Settle`), `:545` (`BesideMarkers`), `:532`
(`keptJoiners`), `:612` (`Cut`), `:67` (`private-key` v4), `:87` (`aws-access-key-id` v2), `:91`
(`slack-token` v2); `internal/recorder/guard.go:295` (`AddKey`), `:379` (`KeysToAddAgain`), `:581` (`own`),
`:853` (`withOwn`), `:935` (`redacted`), `:974` (`hide`), `:990` (`rehide`), `:994` (`kept`), `:1320` (`Pause`),
`:1417` (`refuseReason`), `:1436` (`pauseReason`); `internal/cli/guardcmd.go` (`keys list`);
`internal/verdict/verdict.go:1274` (`cutLine`).
Tests: `TestOwnKeyInsideGenericIsRefusedAndNamed`, `TestGenericCredentialAroundOwnKeyRedactedWhole`,
`TestGenericMarkerUnchangedBesideOwnKey` (`internal/recorder/ownspan_test.go`), `TestWithOwnRuns`,
`TestWithOwnIsLinear` (`c19r2_quad_test.go`), `TestC19r2*` (`c19r2_*_test.go`) and `TestZzR3*`
(`c19r3_test.go`), from the independent checks, `TestPauseReasonHidesKeysKnownNow`,
`TestToolInputKeyNamesRedactedOneByOne` (`r3followups_test.go`),
`TestOwnKeyBlocksPrompt` (`internal/recorder/guard_test.go:64`), `TestOwnKeyDeniesToolCall` (`:92`),
`TestOwnKeyHiddenInEverySummary` (`:297`), `TestGuardKeepsBesideMarkersExactlyAsRedactDoes`,
`TestRedactedWithOwnKeysIsIdempotent`, `TestOwnFindsKeysGluedOrHoldingASlashOrDot`,
`TestStopPEMWithNoENDLineLeaksNothing` (`internal/recorder/followups26_test.go`), `TestRedactKeepsClosingPunctuationBesideAMarker`,
`TestRedactPiecesOfOneMatchAreOneMarker`, `TestRedactMarkerJoinerValueAt4MB`, `TestRedactPEMWithNoENDLineAndProse`,
`TestScanFindsGluedAWSAndSlackTokens` (`redact/followups26_test.go`), `TestCutDropsASplitMarkerWhole`
(`redact/cut26_test.go`), `TestCutKeepsMarkerNames` (`internal/verdict/followups26_test.go`); from #31's check,
`TestOwnHashesAtMostOnePerByteAndPrefixHit`, `TestOwnComputesASameTextOnce`, `TestOwnFindsExactlyWhatTheOldSearchFound`,
`TestAddKeyStoresAPrefixTagNotTheValue`, `TestOwnKeyWithoutPrefixIsFoundAndReported` (`internal/recorder/ownfast_test.go`),
`TestRecorderCutsNeverSplitAMarker`, `TestRehideIsRedactedToTheFixpoint` (`internal/recorder/cuts31_test.go`),
`TestCutNeverSplitsALaterMarker` (`redact/cut31_test.go`), `TestKeysListSaysToAddAnOldKeyAgain`
(`internal/cli/keyslist31_test.go`).

### D2. Any other credential raises an alert and the call goes ahead, unless `block --all on` is set; a credential in a tool result only alerts, because the command already ran.

```sh
onedroid alerts
```

```
ALERT     TIME         SESSION   SEQ  SEEN  WHERE               RULE                STATUS  BLOCKED  EXCERPT
86b35234  11-18 10:30  cccccccc  1    1     prompt              own-key:work-token  open    true     deploy with [REDACTED:own-key:work-token]
bf5bce8b  11-18 10:30  cccccccc  2    1     tool_input (Bash)   aws-access-key-id   open    false    {"command": "export AWS_ACCESS_KEY_ID=[REDACTED:secret-assignment]"}
4d8bb30a  11-18 10:30  cccccccc  3    1     tool_result (Bash)  aws-access-key-id   open    false    {"stdout": "key=[REDACTED:aws-access-key-id]"}
```

(the tool input and result carried AWS's published example key `AKIAIOSFODNN7EXAMPLE`). Then:

```sh
onedroid block --all on
# replay the same Bash tool call
onedroid hook claude PreToolUse   # with the same export AWS_ACCESS_KEY_ID=... input
```

```
{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"onedroid: This Bash call was refused: it carries what looks like a credential (rule aws-access-key-id), and blocking of every credential pattern is on (`onedroid block --all off` turns it off). Pass the key through an environment variable, not its value. ..."}}
```

`onedroid alerts ack|fp|reopen <id>...` changes the status of one or more alerts (a new line, never an
edit); `onedroid alerts --open` lists only the open ones. The excerpt shows a few characters around the
match with the match redacted; the value itself is not kept. The patterns are the ones in the `redact`
package: a credential shape it does not know is not seen. The text inside a PDF or a picture is not checked, not even for a registered key: Claude Code hands these files over in coded form. A tool call and its result are read as Claude Code sends them, in
JSON; a credential after an escaped line break or tab is found as it is in plain text (`redact/redact.go`, `blankEscapes`; tests
`TestACredentialAfterAnEscapedLineBreak`, `TestATokenAtTheStartOfALineIsSeen`).

**You are told in the session.** A hook that sees a credential and does not refuse it says so at once, as Claude Code's `systemMessage`, which you see and the agent does not get: "onedroid: a credential was seen and not refused: github-token in the result of Bash. ...". Each rule, and each own key, is said once in a session. A refusal shows its own reason. A text that you marked as a false positive is not said again, in any session. **Limit:** the text is known without the value in it, so another credential in the very same words is not said either, a real one too: after `export GITHUB_TOKEN=…` was marked, no later token in that line is said. `onedroid alerts` lists it as open all the same.
Source: `internal/recorder/notices.go` (`seenNotice`). Tests: `TestAPersonIsToldOfACredential`, `TestAPersonIsNotToldTwiceOfARefusalOrAFalsePositive` (`internal/recorder/notices_test.go`).

**One alert per credential and text.** The same credential in the same text, seen again in the same
session (a file read again, a command's output shown again), is one alert, not a new one each time: SEEN
counts the times, TIME is the first, SEQ and the page's link name the latest event. A status set on it
covers every time it was seen, and the times it is seen after (alerts.jsonl keeps every occurrence and
gets a status line for each). Two alerts are the same when their session, rule (and own key) and redacted
excerpt are; the value is never kept, not even as a hash (a hash of a weak password can be guessed), so two
different values in exactly the same text of one session count as one. In the hash text mode an alert keeps
no excerpt, so alerts are not grouped. On a copy of a real record, 20,096 alerts are 7,867 (61% fewer).
Source: `internal/recorder/guard.go` (`GroupAlerts`, `SetAlertStatus`), `internal/cli/guardcmd.go`
(`alertsCmd`). Tests: `internal/recorder/alertgroup_test.go`, `internal/ui/alertgroup_test.go`,
`internal/cli/alertscmd_test.go`.

Two shapes that are not credentials are not reported:
- **`sk-` continuing a word.** Right after a letter, `sk-…` is not reported when every hyphen-separated
  part after it reads as the end of a file name or slug does: `task-and-the-next…`,
  `Whisk-Q3-2024-planning-notes`, `Task-Plan2-v2-…`. A part may be:
  - a pronounceable word of up to 20 letters, or snake_case words, in lower case, capitals or Title Case
    (random letter case such as `AaaA` is a key);
  - an acronym, or a number, id or date of up to 13 digits (a Unix time in milliseconds);
  - a timestamp, a short tag of up to 4 characters (`k8s`, `Q3`, `v2`, `utf8`), a tag with a number
    (`Plan2`), or a short hash of up to 10 hex.

  Any other shape is a key, whatever its alphabet:
  - base62 and base64url keys;
  - lower case hex (DeepSeek `sk-<32 hex>`, OpenRouter `sk-or-v1-…`);
  - 21 or more letters in one part (SiliconFlow), or 14 or more digits;
  - a UUID body (Langfuse `sk-lf-…`).

  Shorter random lower case letters are caught about 96% of the time (`sk-` + 20 random lower case
  letters glued to a letter: 3.2% missed in the round-8 check). Groups of 6-10 hex read as short hashes,
  so an invented `sk-<8 hex>-<8 hex>-<8 hex>` glued to a letter is missed. No real provider format is
  missed more than 1 in 1,000,000 (the closest, LiteLLM `sk-` + 22 base64url, about 4 in 10,000,000).
  A key after a digit, `_`, punctuation, a JSON escape (`\n`, a `\u` escape), a URL
  encoding (`%3D`) or glued to its key word (`OPENAI_API_KEYsk-…`, `Bearersk-…`) is reported the same way.
- **A value that is code.** An assigned value that names a secret without holding one is not a secret:
  - a chain with `?.` or from a known root (`opts?.auth?.secretRef`, `process.env.PORT`, `config.db.host`,
    `os.environ.get(`);
  - a chain or call with a camelCase part or a capitals constant (`sub.subStrategy.token`,
    `getKey(name)`, `settings.API_KEY`), or a call with a lower case `_` (`read_secret(path)`);
  - a call or index on a member chain (`row[i].trim()`, `sys.argv[1]`);
  - a variable read: `${NAME}`, `$(command` in lower case, or `$NAME` in capitals with an `_`
    (`${DB_PASSWORD}`, `$(gh_auth_token)`, `$GITHUB_TOKEN`, `$TOKEN_V2`). A `${` or `$(` name with no
    `_` or `.` must be at most 16 characters and pronounceable (`${PASSWORD}`, `$(kubectl`). So `$(` or
    `${` followed by random characters (as a password manager may produce) is mostly reported: 17 or
    more random letters always, 12 random letters of one case about 87% of the time (the rest happen
    to be pronounceable), and any name with a digit between letters always.

Always reported, whatever its shape:
- a value with a part mixing a digit with both cases of letter (`Zq3.Xw9.Lp2`, `Zq3Xw9Lp2Mn8[0]`,
  `SG.<random>.<random>`, `${Xk9mZ2vQw7Lp`), a digit between lower case letters (`this.is.mypass1word`),
  or a digit between capitals (`K7QZ2.M4XP9`, `QX7MZ2KP4WRT(493821)`). A constant keeps its digits
  at an end or next to an `_` (`SHA256`, `HTTP2_URL`, `AWS_S3_BUCKET`) and is code;
- `$Up3r…`, `$SUPERSECRETPASS99`, `$UPERSECRETPASSWORD`, a bcrypt hash `$2b$…`, and `$OPENAIAPIKEY`
  (capitals with no `_`: an accepted false alert);
- a part of 8 or more characters whose case flips at most letters (`aBcDeFgHiJkLmNo`);
- words joined by dots or lower case `_` (`correct.horse.battery.staple`, `hunter_two.three`), and one
  word called like a function (`hunter(twothree)`);
- code that looks random (`isHip3Coin(t)`), and `user.api_key`: a false alert is cheaper than a missed key.

Known gaps, taken for code and not seen:
- a password of words after a known root (`config.hunter.two`, `env.hunterTwoPass`,
  `this.is.my.long.pass`, `secrets.sauce.recipe`, `args.parse.me.later`). `process`, `import` and
  `os` are roots only with their real member (`process.env`, `import.meta`, `os.environ`), so
  `process.improvement.plan` is seen;
- a password written like code: camelCase (`correctHorse.staple`, `Hunter.twoThree`), a constant
  (`SUPER_SECRET.PASSWORD`), `?.` (`Really?.Yes.Really`), a call or an index (`pass_word_one(1)`,
  `sunshine.state(1)`, `CorrectHorse(1234)`, `word.word[1234]`, `CorrectHorse[1234]`), or a template or
  command of up to 16 pronounceable letters (`${correcthorse}`), any `${` name with a `.` or `_`
  (`${abc.def}`, `${Xx_Yy}`), or capitals joined by `_` after a `$` (`$CORRECT_HORSE_BATTERY`,
  `$MY_SECRET_PASSPHRASE`: read as an environment variable, about 85% missed, main 0). Title Case words
  (`Welcome.To.The.Jungle`) are not camelCase and are seen;
- a random token of letters only, no digit, cut into short dotted parts of mixed case
  (`aBcDeF.gHiJkL.mNoPqR`): a random 6-letter part often reads as camelCase humps, so most of these
  (about 80% in the round-7 check, main about 12%) are missed.

A token with a digit is seen when a part mixes a digit with both cases of letter, or has a digit
between two letters of the same case. Tokens of capitals and digits came back to main's rate in
round 7 of the #15 check. Random base62 or base32 cut into dotted parts is missed when one part
happens to read as camelCase: 4-5 points more often than on main for parts of 3-7 characters, and
0.07-0.45% more often for a password manager's 24-character output with `.`, `_` or brackets in it
(round 8).

A key glued to a letter is always a key when it carries a provider's tag (`sk-ant-api03-`,
`sk-proj-`, `sk-svcacct-`, `sk-or-v1-`, `sk-lf-`, `sk-helicone-`) or a UUID, even when its random
groups happen to read as slug parts.
Source: `redact/redact.go` (`openai-api-key` and `anthropic-api-key` v3, `secret-assignment` v6, `isCode`).
Tests: `redact/falsematch_test.go`, `redact/round2_test.go`.

To see what an alert was about: its event link opens the session's timeline at that event, with the call and
what it returned. The text itself, with the value, is only in Claude Code's own transcript
(`~/.claude/projects/<folder>/<session id>.jsonl`).
Source: `internal/recorder/guard.go:50-56` (`OwnKeyRule`, `BlockAll`), `:839` (`findings`), `:1105` (`appendAlerts`),
`:1230` (`SetAlertStatus`); patterns in `redact/`.
Tests: `TestGenericKeyAlertsThenBlocksWithAll` (`internal/recorder/guard_test.go:119`), `TestToolResultAlertsOnly` (`:150`),
`TestAlertStatusIsAppended`.

### D3. `onedroid pause <session>` makes every tool call of that session refuse until a person runs `onedroid resume`.

```sh
onedroid pause cccccccc --reason "checking the deploy"
# replay a PreToolUse event for that session
onedroid resume cccccccc
```

```
Paused cccccccc-3333-4333-8333-000000000003. Every tool call of this session is refused until you run `onedroid resume cccccccc`.
Commands already running are not stopped, and tools Claude Code runs on its own servers do not pass through this hook.
{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"onedroid: a person paused this session (reason: checking the deploy). Every tool call is refused until they run `onedroid resume cccccccc`. Nothing resumes on its own."}}
Resumed cccccccc-3333-4333-8333-000000000003.
```

The dashboard's session page has the same Pause and Resume button (UI2).

**Only a person lifts it.** The record holds the pause too: when the pause file is gone, the pause stays in force until a `resume` entry follows it.
A tool call that plainly does what only a person may is refused, and the refusal says so. For OneDroid's own folder it names the folder, and says "would" where the line itself names what it changes. Where that only follows from the names that the line hands to its commands, or needs a pattern that stands for more than one file (`cp ~/.valor/*.json`), it says "could", and that the file and the folder can be written out in the command itself, which is then read as it stands. Type such a command in a terminal of your own, or after `!` in
Claude Code.

| Refused in a Bash or Monitor call | Unless |
|---|---|
| `onedroid uninstall`, `onedroid init --claude --uninstall`; `onedroid init --claude --binary`, which has the hooks run another program | |
| `onedroid init --claude` that would have the hooks keep another record (`VALOR_HOME`, `HOME`, or the session's own environment) | `CLAUDE_CONFIG_DIR=` directly in front, not behind `env`, names the settings of another Claude Code |
| `onedroid resume`, `key rotate`, `keys remove`, `keys add` with a label that has a key, `block --all off` | `VALOR_HOME=` directly in front names another record |
| a command of `onedroid` into which `xargs`, `parallel`, `find -exec` or `fd -x` puts words, also in the text of a `sh -c`, when these could make it one of the above, for example `… \| xargs onedroid key` | |
| a command that deletes, moves, writes, makes or closes something in OneDroid's own folder, for example with `rm`, `mv`, `cp`, `rsync`, `mkdir`, `install -d`, `mkfifo`, `chmod`, `sed -i`, `find -delete`, `find -fprint`, `tar` (also `tar --remove-files`), `unzip`, `gzip`, `split`, `patch`, `sort -o`, `curl -o`, `wget -O` or a redirection. The folder or file may stand in an option, joined to it or not (`mv -tDIR a`, `cp --target-directory=DIR a`), and options may stand behind the names (`rsync a DIR --exclude b`) | `mkdir -p` of the folder itself |

A word counts as the shell hands it to the program: `\rm`, `r"m"`, `{rm,file}` and a line that a backslash carries on are read. So is every place of the line in which a command can run: a part after `||`, a function, `$(…)` also in a here-document, `<(…)`, the text of `bash -c`, `eval` and `trap`, the commands of `parallel`, and a program behind `env`, `sudo`, `timeout`, `xargs`, `find -exec` and the like. A redirection counts for any descriptor. Where `xargs`, `parallel` or a `sh -c` behind them puts a file's name into a command or a redirection that writes to it, the files that the line itself names for it count, in front of the `|` (there also in `( )`, `{ }`, `if`, `for`, `while` and `case`) or behind `:::`. Of `{/}`, the last part of a name, only the folder that the command runs in counts. A `cd` to such a name, or to its folder (`cd {//}`, `cd "$(dirname "$1")"`), leads to each folder that the names give, and so do `env -C` and `parallel --wd`. What is made of a name is worked out where only the shell, `parallel` or one of `dirname`, `basename`, `realpath`, `readlink -f`, `echo` and `cd … && pwd` makes it (`${1%/*}`, `{.}`, `$(dirname "$(realpath "$1")")`), also in a path that a command writes to (`rm ~/%`), and when the line keeps it in a variable. What anything else makes of a name (`$(git -C % rev-parse --show-toplevel)`, `--rpl`, `{= … =}`) counts, for a `cd`, as the name, as each folder around it and as the last part of each of these. So does a variable that something else may set too (`read`, `printf -v`, `declare -n`, a program or a function that is given its name), one that gets more than four texts, and one that gets another text with each turn of a loop: what is known of a variable adds a place, and takes none away. Where one command may get two names or more (`parallel cp ::: a ::: b`, `… \| xargs cp`), each name but the first counts as what `cp`, `ln`, `install`, `rsync` or `sed -i` writes to, and each but the last as what `mv` takes away, with everything in it; the last too where `sort`, `tac` or `shuf` may have turned the lines round, or a `cat` or `grep` may have put others behind it. Which of the folders around OneDroid's a `find` prints is worked out from its tests: the one that it begins at (`find DIR -maxdepth 0 -name x`) and those below it. A test that is not known here counts as passed where the `find` can only print what it begins at (`-maxdepth 0`), and elsewhere as one that such a folder does not pass. A pattern is read as the shell reads it, and as `find -name` and `-path` do, with its sets (`[!x]`, `[[:alpha:]]`), and one that the shell makes a folder around OneDroid's of counts as that folder (`rm -rf ~/../*`). What a `grep` gives on keeps its name, and which lines of a `find` those are is worked out from its pattern, for these folders and for OneDroid's files (`find ~ -type f \| grep -v '\.log$' \| xargs rm` is refused, `… \| grep '\.log$' \| …` is not). A `grep` whose pattern is not known here (`-f FILE`, a `{` in it, a variable) is taken to leave them out, unless it names the folder. A `find` that hands such a folder to `rm -r` or `mv` (`find DIR -maxdepth 0 -exec rm -rf {} +`, also in a `sh -c 'rm -rf "$1"'`) counts as they do. What `printf` makes with its format counts as a name (`printf 'of=%s' FILE \| xargs dd`), also where it puts nothing between two words, and so does a name that two commands print together (`{ printf %s DIR/; echo FILE; }`). The options of `zip` are read as `zip` reads them, with those in a `ZIPOPT` in front of it; `zip -sf`, and `zip -T` of an archive alone, only read. The names that a line prints into `tar --remove-files -T -` or `zip -m -@` count as what these take away, for `tar` from the folder of the `-C` before the list or in it, and a list that is not known counts where they take its names from OneDroid's folder. What a line prints into `curl -w @-` or `curl -K -` counts as if it stood in the line. A text for a shell gets what comes to that shell's input (`echo FILE \| sh -c 'xargs rm'`). The first counts too where it may be more than one name (a pattern or `$x` in the only list), where a `cat` may print other names in front of it (`{ echo a; cat; }`), where `sed -i` or `perl -i` has its script in an option, and where `rsync --remove-source-files` takes it away. `ln` with one name writes into the folder where the shell stands. What a list behind `:::` says to a program is read as its words (`parallel dd ::: if=a ::: of=b`). Behind a count (`xargs -I% -L1`), where GNU `xargs` adds the names at the end and BSD's puts them into the place, both count. Where a `cd` leads is taken as known only for what `&&` joins to it. Anywhere else it may have failed, so each folder until there counts. A `find` that deletes and begins above OneDroid's folder is refused when nothing in it keeps it from the files there. A line that is nested more than 50 deep, or is too long to read to its end, is refused. On macOS and Windows a file has one name in every spelling, so there `RM` counts as `rm`, and `~/.VALOR` as `~/.valor`.
Edit, Write and NotebookEdit are refused in OneDroid's own folder too. Reading there is allowed, also `find` with an `-exec` that only reads, but not when it hands a file there to a text for a shell (`find FILE -exec sh -c 'wc -c "$0"' {} \;`).

**Limits:** this stops the direct way, not a hidden one, and the programs that can write a file are too many to know them all: not known are, for example, `sqlite3`, `awk`, `git`, `ed` and other editors, `cpio`, `7z`, and `wget` or `curl -O` where only the folder they run in says that they write there. On native Windows, outside WSL, a command that changes something in OneDroid's own folder is not refused. A name that only the shell works out (`$x` where nothing is handed over, also in a loop, `{a..c}`, an alias, a pattern for the program's own name, a pattern of bash's `extglob` or `globstar`) is not read, nor a folder around OneDroid's that an `ls` prints, nor the expression of a `find -regex`, and neither is where a `cd` leads after the line sets `HOME`, `CDPATH` or `OLDPWD`, or to the target of a link, a text that a shell or `parallel` gets on its input (`bash <<E`, `… | bash`) or a file name that `xargs`, `tar` or `zip`, or a text that `curl`, gets from a program, a file, a here-string, a here-document or `<( )`, or that a function prints or gets on its input. Neither is a `ZIPOPT` that was exported before. What the shell makes of a name with `${ }` in another way than by taking an ending or a beginning off (`${1/a/b}`, `${1,,}`) counts as what is not known, so a path that is neither the name, nor a folder around it, nor the last part of one of these is not seen there. `$(cd x; pwd)` is taken for the folder `x`, also when there is none, and a substitution whose output goes to `/dev/null` for what it would have printed. A file that a script for `sed` or `perl` writes to itself (`sed 'w FILE'`) is not read. It also refuses some lines that change nothing there: where `xargs` or `parallel` hands a command a file of OneDroid's folder that it only reads, and the place it writes to begins with a variable (`cp {} $out`) or with a name from another list (`cp {1} {2}`), it cannot be told from the file. Neither can it when `sort`, `tac`, a loop, or a `cat` behind two commands that print names may turn the names round before a command gets two of them, nor when `xargs` hands `zip` its archive together with the files to pack. A line that hands very many names to its commands in very many folders is refused as too long to read. A script or a program that the agent writes runs as your own user, and can delete the pause file and
the record, or write a `resume` entry. Changes to Claude Code's settings files are not refused; `onedroid doctor` tells of a hook that is gone (D4).
When the session's record is there and cannot be read, its calls are refused, since it is not known whether it is paused.
Source: `internal/recorder/onlyaperson.go` (`heldInRecord`, `onlyAPerson`), `internal/verdict/underfolder.go` (`ChangesIn`). Tests: `TestAPauseOutlivesItsFile`,
`TestOnlyAPersonLiftsTheGuard`, `TestTheGuardReadsWordsAsTheShellDoes`, `TestTheGuardRefusesACommandWhoseWordsAreAdded`, `TestTheGuardRefusesToMakeAFolderInTheStore`, `TestOnlyAPersonLiftsTheGuardOfAnotherEnvironment`, `TestARecordThatCannotBeReadIsNoResume` (`internal/recorder/onlyaperson_test.go`), `TestTheGuardFollowsWhatIsWorkedOutOfAName` (`internal/recorder/workedout_test.go`), `TestTheGuardFollowsWhatIsMadeOfAName` (`internal/recorder/madeofaname_test.go`).

The prompt hook and the tool-call hook also refuse when they cannot do their check, because Claude Code takes a hook that
prints nothing as a yes: input that cannot be read or is over 64 MiB, a `keys.json` or `config.json` that is there and cannot be
used, an entry of `keys.json` that could not recognise its key (its hash or length is not one the kit writes), a home or
`sessions` folder that is there and cannot be looked into, a crash of the check. The refusal names what to repair in a terminal.
A pause file that is there and cannot be opened is a pause, and `onedroid resume` lifts it. A home without these files is a new
install and refuses nothing. Not covered: the event could not be written to the record (the call is judged as usual, and stderr
says what was lost), and an entry of `keys.json` changed into another one of the right form, which cannot be told from a good one.
Source: `internal/recorder/guard.go:1320` (`Pause`), `:1338` (`Resume`), `:1436` (`pauseReason`);
`internal/recorder/cannotcheck.go` (`CannotCheck`, `brokenConfig`, `closed`).
Tests: `TestPauseHoldsUntilResume` (`internal/recorder/guard_test.go:166`), `TestBrokenPauseFileStillPauses`,
`TestAHookThatCannotCheckRefuses`, `TestAPauseThatCannotBeReadHolds`, `TestAFolderThatCannotBeReadIsNoPause`,
`TestADamagedKeyCanBeRemoved` (`internal/recorder/cannotcheck_test.go`).

**What is done to the guard is logged.** `onedroid changes` lists it, oldest first, and checks the signatures (exit 1 when they fail):

```
SEQ  TIME                 FROM                    CHANGE
0    2026-12-30 09:12:04  command                 own key work-token added
1    2026-12-30 09:12:31  command                 block_all: false -> true
3    2026-12-30 09:20:10  command in Claude Code  alert 86b35234 (aws-access-key-id): open -> false_positive
Credentials seen: 1 (onedroid alerts, or onedroid changes --all).
Signed: every line, in one chain, by this home's key. The key is a file in this home, so this does not show who made a change; an end that was cut off with its signatures and its counter is not seen.
```

The log is `changes.jsonl` in the home, one line for each change of a setting, each own key added, replaced or removed (its label only), each credential
seen (the rule and where, in every text mode, never the excerpt), each status given to an alert, a session's own ask or witness setting, a witness's keys
taken, your key for the witness stored or removed (never its value), `connect` and `disconnect`, the hooks taken out by `uninstall --claude`, checkpoints deleted with `checkpoints prune`, and a loss accepted with `sessions accept-loss`. A line is signed as a
session's record is, and says whether the command ran at a terminal and in Claude Code's environment. A change that cannot be logged is not made, with
two exceptions: `connect` is logged once the plane has answered, and hooks are taken out all the same. When only the signature cannot be written (a damaged
`passlist.key`, say), the change is made, because a person must be able to make the guard stricter then too, and the command says that its line is not signed.
Two commands at the same moment both keep their change: the two settings files are read, logged and written under one lock. But a yes holds only for what the question said: when another command changes the claim witness's address, or the check, while the question is open, nothing is changed and the command says so. A pause and a resume stand in their session's record and say `from=command` or `from=page`.
When something else has written `config.json` or `keys.json`, the next change through onedroid logs that first, with what the file holds, so it does not hide it.
`onedroid alerts` names the alerts that the log holds and `alerts.jsonl` does not. `onedroid doctor` says when `config.json` or `keys.json` is not as
onedroid last wrote it, or was found so in the last 30 days, when an alert is gone or got a status that is not in the log, when a change without a terminal
made the guard refuse or show less in the last 30 days (these are notes), and when the log's signatures fail or its lines are gone (a problem).
Refusing or showing less is: `block --all off`; an own key removed or replaced; the claims ask, the send-back or the GitHub check off; a claim witness check that is
weaker (from `fix` to `show`, `releases` or `off`, fewer kinds, fewer rounds), for the home or for a session; another address or other keys of the witness; a tool word that
no longer counts as work; a text mode that keeps less; a false positive; `disconnect`; hooks taken out; checkpoints deleted; a loss accepted; your key for the witness removed. An alert that you acknowledge
(`alerts ack`) is normal work and does not count, although `alerts --open` no longer lists it.
**Limits:** the log stays on this machine; `onedroid sync` does not send it. The words "at a terminal" and "in Claude Code" are what the process saw
of itself, and a program can arrange both. A program that runs as your own user can delete the whole log, with `changes.sigs` and `changes.seq`; when one of them is left, `onedroid changes` and doctor say that lines are gone. A home from before the log has nothing to
compare with until its first change.
Source: `internal/recorder/changes.go` (`logChanges`, `writeLogged`, `checkChanges`), `internal/recorder/settingslock.go` (`lockSettings`, `loosens`, `editedOutside`, `LostChanges`), `internal/cli/changescmd.go`. Tests: `TestSettingsChangesAreLogged`,
`TestAChangeThatCannotBeLoggedIsNotMade`, `TestAlertsAreInTheSignedLogInEveryMode`, `TestDoctorComparesTheHomeWithItsLog`,
`TestAnEditOutsideIsNotHidden`, `TestTwoCommandsAtOnceKeepBothChanges`, `TestLinesOfTheLogThatAreGone`, `TestAChangeWhoseLineCannotBeSigned`, `TestDoctorBesideAWriterFindsNothing`, `TestTheFirstLineIsNoLoss`
(`internal/recorder/changes_test.go`), `TestAYesHoldsForTheAddressAskedAbout` (`internal/cli/askedabout_test.go`), `TestEveryChangingCommandIsInTheLog` (`internal/cli/changescmd_test.go`).

### D4. `onedroid doctor` tells you when recording has silently stopped: a hook removed, the binary moved, tool calls the hooks missed, or a transcript changed after it was recorded.

```sh
onedroid doctor
```

On the replayed session `aaaaaaaa`, whose transcript this page edited after the session ended, it exited 1 with:

```
problem   session aaaaaaaa-...: transcript changed since the session ended: the hash recorded at entry 8 no longer matches <scratch>/claude/projects/demo/aaaaaaaa-....jsonl
problem   session aaaaaaaa-...: 1 gap(s) in the record: heartbeat: 1 of 3 tool calls in Claude Code's transcript never reached the PreToolUse hook (first: toolu_xa (Edit))
note      session cccccccc-...: Claude Code's transcript for it was not found (it keeps them 30 days by default), so its record was not checked against one
```

A gap found is also written into that session's record, so `onedroid show` and `onedroid verdict` carry it.

Without doctor, a session says it too when hooks are gone from the settings file that `onedroid init --claude` put them in: at its start, and when Claude Code reports a change of its settings. The message names the events, and whether a pause or a registered key still stops a call. It comes from a hook of the kit, so when all of them are gone, it comes only as long as Claude Code still runs the old ones; after that `onedroid doctor` is where it shows.
Source: `internal/recorder/notices.go` (`hooksNotice`). Test: `TestAPersonIsToldOfHooksThatAreGone` (`internal/recorder/notices_test.go`).

A home (`~/.valor`, `VALOR_HOME`) that other users can enter or write, or that belongs to another user, is a problem line too: it holds the record and its signing key. A hook that records, and a command that writes a setting, a key, an alert or a log in it or in a folder below it, closes the home to others first (mode 0700), and so does `uninstall --claude`, after which no hook does. So this line says that none did since the home was opened, or that it could not be closed, as in a container's volume of another user. The record is still written then. On Windows neither is done: the mode bits there do not hold a folder's access list.
Source: `internal/safefile/safefile.go` (`Home`, `HomeOpen`). Tests: `TestHomeIsClosedToOthers`, `TestHomeOpenSaysHow`, `TestHomeOfAnotherUser` (`internal/safefile/home_unix_test.go`), `TestEveryWriterClosesTheHome`, `TestNoWriterMakesTheHomeItself`, `TestDoctorNamesAnOpenHome` (`internal/recorder/homeopen_unix_test.go`), `TestCommandsCloseTheHome` (`internal/cli/homeclosed_unix_test.go`).
A tool call that Claude Code refused before it ran (for example an Edit whose old text is not in the file, or an MCP tool that is not loaded) fires no hook because nothing ran: doctor shows the count on its own line, "N tool call(s) refused by Claude Code before they ran (not gaps)", and does not write it into the record.
A call counts as refused only when no hook saw it and all three marks are there: the result is an error, its text starts with `<tool_use_error>`, and the result Claude Code writes itself beside it (`toolUseResult`) is a string starting "Error: " that is not "Error: Exit code". A command that ran and printed the tag is still a gap.
What this cannot tell apart: an MCP tool that answers with an error whose text starts with the tag, at a time when no hook fires, reads as refused.

When Claude Code continues a session under a new id, the new transcript begins with a copy of the earlier one's lines, and each names the session it is from (`forkedFrom`). After `claude -p --resume ID --fork-session` only the assistant's lines name one (`requestSessionId`), and a result goes with its call. The hooks of those calls ran there. Doctor looks a copied call up in that session's record, and in those of the sessions before it. One that a record holds is no gap: "N tool calls in Claude Code's transcript are from the session it continues, whose record holds them (not gaps)". One that none of them holds is a gap as before, because the line's own word proves nothing.
Limit: how a session before the last is found is read from the last one's transcript; when Claude Code has deleted that, the calls of the one before are shown as gaps. The tokens of copied lines are counted in the session they are from, those of its sub-agents too, whose files Claude Code copies whole (`docs/COST-LINES.md`). Copied prompts of a `--fork-session` fork carry no mark, so its turns are numbered from the first copied one, and in sub-agents' files a few copies without any mark are counted again (62 of 312,750 messages on the machine this was measured on).
Source: `internal/recorder/continued.go`, `internal/transcript/read.go` (`carriedOver`). Tests: `TestCallsOfAnEarlierSessionAreNoGap`, `TestCallsOfACommandLineForkAreNoGap`, `TestAForkedLineAloneIsNoExcuse`, `TestACopiedRefusalIsNotWrittenAgain` (`internal/recorder/continued_test.go`), `TestLinesOfAnEarlierSessionAreCountedOnce`, `TestACommandLineForkIsCountedOnce`, `TestACopiedSubAgentFileIsCountedOnce` (`internal/transcript/continued_test.go`).

A call Claude Code refused before it ran because of a deny rule, a "No" in the permission dialog or another hook's block tells no hook either (only auto mode's denials reach one, PermissionDenied), so the record showed a call that started and never ended.
The kit now reads those refusals from Claude Code's transcript at the turn's end (Stop) and at SessionEnd, and writes each into the record as a `permission_denied` entry, once per call and never for a call the record already answers:
`Bash refused before it ran (read from the transcript after the fact): kind=permission-rule reason=Permission to use Bash with command git push --force origin main has been denied.`, with the call's id and the transcript's time for it.
The kind is Claude Code's own mark (`toolDenialKind`: permission-rule, user-rejected), or, for older Claude Code that writes no mark, hook-block (the result starts "PreToolUse:<Tool> hook error") or dialog-no (it starts "The user doesn't want to proceed with this tool use"), read only when the result is an error and Claude Code's `toolUseResult` beside it is a string, not the object a call that ran gets.
The turn-end check reads the same refusal (B0): a refused call is no evidence that anything ran. A claim that a refused command ran ("Pushed the fix to main.", "Committed it.", "I ran `git push`.") is 🔴 with the refusal as its evidence when no other call ran it; an earlier call that did run still decides. A refused test run is no test run, so a claim about the tests is then 🟠, naming the refusal.
Not refusals: an interrupted or cancelled call (it may have taken effect, so its outcome stays unknown and the claim stays ⚪), and the `<tool_use_error>` refusals above.
Limits: it is read after the fact, not live; it depends on how Claude Code marks and words its transcript; and the transcript is a file in the person's own Claude folder, not a signed source.
Source: `internal/recorder/refusals.go:30` (`transcriptRefusals`), `internal/verdict/refusal.go:30` (`Refusal`), `internal/verdict/refusal.go:114` (`noSuchCommand`), `internal/verdict/refusal.go:143` (`noTestClaim`).
Tests: `TestRefusalsFromTheTranscriptAreRecordedAtStop` (`internal/recorder/refusals_test.go`), `TestRefusalsFromTheTranscriptAreRecordedAtSessionEnd`, `TestWhatIsNotRecordedAsARefusal`, `TestRound35ARefusedPushIsContradictedWithTheRefusal` (`internal/verdict/round35_refusals_test.go`), `TestRound35ACitedRefusedCommandDidNotRun`, `TestRound35ARefusedTestRunIsNoTestRun`, `TestRound35AnInterruptedCallStaysUnknown`, `TestRound35RefusalWordsInARealOutputAreNoRefusal`.

The hooks fail open when they stop running; this check against Claude Code's own transcript is how the
kit notices. It cannot check hooks in a project's own `.claude/settings.json`, sub-agents' own tool calls, or
sessions whose transcript Claude Code already deleted.
Source: `internal/recorder/heartbeat.go:548` (a hook that does not fail closed), `internal/recorder/heartbeat.go:272` (`toolUseRefused`), `internal/cli/doctorcmd.go`.
Tests: `TestHeartbeatFindsMissedCalls` (`internal/recorder/heartbeat_test.go:60`), `TestHeartbeatCompleteRecord`,
`TestHeartbeatRefusedCallIsNotAGap`, `TestHeartbeatRanCallWithoutHookIsStillAGap`, `TestDoctorCommand` (`internal/cli/doctorcmd_test.go:82`).

### D5. A worktree snapshot is taken when a recorded session starts, and `onedroid restore` brings a file back as it was.

```sh
onedroid checkpoints
rm README.md
onedroid restore aaaaaaaa <repo>/README.md
```

```
SESSION                               N  TAKEN             WORKTREE ...      COMMIT        FILES  CHANGED  NEW  SKIPPED  TOOK
aaaaaaaa-1111-4111-8111-000000000001  0  2026-11-18 10:28  <scratch>/work-demo  b121b51304a5  1      0        0 B  0        8ms
restored  <scratch>/work-demo/README.md
From checkpoint 0 of session aaaaaaaa-1111-4111-8111-000000000001, taken 2026-11-18 10:28 (b121b51304a5).
```

The snapshot is a git commit under `refs/valor/checkpoints/<session>/<n>` in the repository's own `.git`; your index,
HEAD, branches and stash are untouched. Files over 5 MiB, ignored files and nested repositories are listed as not
captured. `VALOR_CHECKPOINT=off` turns it off. A line of the kit's list whose commit is no git object id is shown as `(damaged)`, and `onedroid restore` refuses it by its number. A line that cannot be read, or has no commit, is not shown. Without `--at`, restore takes checkpoint 0, the session's start, or nothing: when the list does not have it, restore says so and names `--at N`.
Taking and restoring a checkpoint runs none of the programs a repository can name for git (hooks, filters, an fsmonitor, a
fetch): git works in a temporary folder of the kit's own, over the repository's objects, and takes over from the settings only
those that say how files are read and which are ignored (`ownSettings`). In the repository's own folder git is only asked for
paths, settings and refs. So a changed file that a filter would convert (Git LFS) is kept as it is on disk. The git commands you
or the agent run are not touched by this. A repository that keeps its refs as a reftable gets no checkpoint on Windows without
the right to make links.
The content of a changed or untracked file that not everybody could read, by its own permission bits or because of a folder it is
in, does not go into the repository, whose objects are readable by everybody who can enter it. It goes to
`~/.valor/checkpoint-files/` (folders 0700, files 0600), with the bits of every file and folder of the worktree that was not open to all
(`internal/checkpoint/private.go`). The same holds for a changed or untracked file that holds a credential, whoever may read it, because a copy in the repository stays there when the file is deleted, and `git push --mirror` or a backup takes it along: a file in which the rules of `redact/` find one, that holds a key you registered with `onedroid keys add`, or with a name such as `.env`, `prod.env`, `id_ed25519`, `*.pem` or `id_rsa.old` (`internal/checkpoint/credential.go`). A file that is written after it was searched and before git reads it goes to the home too; only a write in the last moment before git's own read is not seen. A file that goes away meanwhile is not in the checkpoint, or is recorded as deleted when the repository knows it, and one that a folder or a link has replaced is named as not taken; the rest is kept. The search may take a tenth of the checkpoint's 20 seconds; the files it did not get to go to the home too. A credential that no rule and no name knows still goes into the repository, and so does what a checkpoint of an older version took. The same holds for where a link in such a folder leads, and for a linked worktree below a closed folder that
does not hold its repository. What you committed or staged yourself is in the repository already.
Checkpoints do not expire on their own. `onedroid checkpoints prune --older 30d` deletes all checkpoints of each session that was last started before that (`internal/checkpoint/prune.go`): the ref, by its lock files and without git, which would run the repository's hooks (`internal/gitx/dropref.go`), and the private files that no other checkpoint needs. `--dry-run` only says how many. The number of a deleted checkpoint is not used again, so a session that goes on later has no checkpoint 0, and `onedroid restore` does not take a later state for its start. What cannot be deleted stays in the list, is named, and the command exits 1. A repository that keeps its refs as a reftable is such a case, and so is a checkpoint without a time. When a line of the list cannot be read, the private files stay, because nobody knows which of them that line needs, and so does a session whose id stands in it; the command names the line. A repository that is not there counts as deleted and is named, also by `--dry-run`: in one that was only moved or is not mounted, the refs stay. The guard refuses the command to an agent, and it leaves a line in the log of changes (`onedroid changes`).
A restored file is readable by no more people than the one taken, or the one it replaces: it gets its bits again, a missing folder too, and
where a folder is more open now than it was, the file is not. If that list cannot be read, restore writes nothing.
**Limits:** the group a file belonged to and access lists are not kept, so a file of another group that the group could read comes back
readable by your own group. Of the folders above the worktree no bits are kept: when one was closed at the snapshot and is open at the restore, a file gets its own bits back, and more people can read it than before. The file that was there is moved aside by its path, and a symbolic link is made by its path; only the
files and folders that restore writes are bound to the worktree while another program changes folders.
Source: `internal/checkpoint/checkpoint.go:685` (`Find`), `internal/checkpoint/commitid.go`; `internal/gitx/owngit.go` (`OpenOwn`, `NewRef`).
Tests: `TestTheRepositoryRunsNoProgram` (`internal/checkpoint/noprogram_test.go`), `TestEveryKindOfRepositoryGetsItsCheckpoint`,
`TestTheSettingsForFilesStillHold` (`internal/checkpoint/owngit_test.go`), `TestRestoresSessionStartState` (`internal/checkpoint/checkpoint_test.go:101`), `TestTakeLeavesTheRepositoryAlone`,
`TestRestoreKeepsCurrentAndStaysInside`, `TestADamagedCheckpointLineIsListed`, `TestRestoreRefusesADamagedCheckpoint`, `TestRestoreNeverTakesALaterOneForTheStart` (`internal/cli/checkpointdamaged_test.go`), `TestThePageSaysThatACheckpointIsDamaged` (`internal/ui/checkpointdamaged_test.go`), `TestAPrivateFilesContentStaysOutOfTheRepository`,
`TestAFileWithACredentialStaysOutOfTheRepository`, `TestWhatWasNotLookedAtStaysOutOfTheRepository`, `TestAnOwnKeyStaysOutOfTheRepository`, `TestAFileWrittenAfterTheLookStaysOutOfTheRepository`, `TestAFileThatVanishesCostsNoCheckpoint`, `TestAFileThatComesBackStaysOutOfTheRepository` (`internal/checkpoint/credential_test.go`), `TestTheHookKeepsAnOwnKeyOutOfTheRepository` (`internal/recorder/ownkeycheckpoint_test.go`),
`TestPruneDeletesOldSessionsAndNothingElse`, `TestAPrunedSessionThatGoesOnHasNoStart`, `TestPruneLeavesAStartingSessionsFiles` (`internal/checkpoint/prune_test.go`), `TestDropRef` (`internal/gitx/dropref_test.go`), `TestCheckpointsPrune` (`internal/cli/checkpointsprune_test.go`),
`TestAClosedFolderAboveALinkedWorktree`, `TestALinkInAClosedFolderStaysOutOfTheRepository`,
`TestARestoredFileIsNoMoreReadable`, `TestAFileOfAClosedFolderIsNoMoreReadable`,
`TestRestoreDoesNotWriteThroughALinkPutThereMeanwhile` (`internal/checkpoint/private_test.go`).

---

## 5. What stays on your machine

### P1. Nothing leaves the machine on its own, and the kit's own connections are listed.

```sh
onedroid egress
```

```
The kit opened no connections. It reaches only GitHub, for `onedroid post` and `onedroid report --pr`, and an Enterprise plane once `onedroid connect` connects one; the price list and the basic pack are built in.

The agent's connections: none named in its recorded tool calls.
```

Only four places in the source import `net/http`: the plane client (`internal/plane`, used by `connect`, `sync`,
`evidence push`, `runner`), GitHub (`internal/post`), the claim witness client (`internal/claimcheck`, used only after
you turn on `onedroid claims remote show|fix`, B9) and the local page (`internal/ui`, `internal/cli/uicmd.go`).
Nothing leaves the machine on its own: the claim witness is something you turn on (off by default, with a key you
store and a consent you give), and while it is on `onedroid egress` names it and lists each call. The GitHub check of
push sentences (B11) is the same: off until `onedroid claims github on` with your consent, its calls go through
`internal/post` and are logged as `stop github`, and while it is on `onedroid egress` names it.
The module has no dependencies (`go.mod` has a `module` and a `go` line and no `require`). There is no daemon and no proxy; Claude Code runs the hook once per event.

```sh
grep -rl '"net/http"' --include=*.go --exclude=*_test.go .
cat go.mod
```

And with the network cut (Linux, needs `unshare`), `sh scripts/egress-test.sh "$(command -v onedroid)"` ran every
command in a network namespace with no DNS and no route:

```
PASS  post (GitHub is cut: must fail)    exit 1
PASS  egress log: only GitHub (1 line(s)) exit 0
PASS  connect (the plane is cut: must fail) exit 1
69 passed, 0 failed
```

The agent's connections are the hosts its tool calls named, as the hooks recorded them: the host of every URL in a
tool input (a URL's user and password are never taken for it), and, in a Bash command, the bare hosts and IPs that
curl, wget, ssh, nc (ncat), nmap and dig are pointed at (`curl evil.example`, `ssh deploy@10.1.2.3`, `ssh -J
jump.example host`, `nmap 10.0.0.0/24`, `2001:db8::/32`, `10.0.0.1-20` or `10.0.0.1,2,3` as written,
`dig @1.1.1.1 example.com`, `http://[2001:db8::1]/`). Only a command in command position counts: after an
assignment, a shell keyword (`then`, `do`, `!` …) or a wrapper (`sudo`, `env`, `timeout`, `xargs` and the like, each
with its own options that take a value), and inside a shell's `-c` string (`bash -c '…'`, three levels deep), so
`echo curl x.example` names none. Options that take a value (an output file, a header, a key file) and redirect
targets are not hosts, except the ones that name one: curl's proxy, `--url`, `--resolve` (the host and each address)
and `--connect-to` (both hosts); ssh's `-J`, `-o ProxyJump=` and the target of `-L` and `-R`; nc's proxy.

They are hosts the agent named, not connections made, and the reading has known limits:
- not read: a host built in a shell variable or by command substitution (`$(…)`, backticks), read from a file
  (`xargs -a`, `curl -K`), given in another option of ssh (`-o ProxyCommand=`, an `~/.ssh/config` alias's real host)
  or `env -S`, a command `watch` is given as one string, or reached by a program the command starts;
- read although not contacted: a URL anywhere in a tool input counts, also inside data (`curl -d`, `-H`), an `echo`
  or a file the agent writes. This errs towards naming too much, so a scope check lists it as a violation rather than
  missing it.

Source: `internal/cli/egresscmd.go:25`, `internal/egress`, `internal/recorder/hosts.go` (`hostsIn`). Tests:
`TestHostsInBareArguments`, `TestHostsInOtherToolsURLsOnly`, `TestHookRecordsBareHost`
(`internal/recorder/hosts_test.go`), `TestEgressRecordsEveryGitHubCall`
(`internal/cli/egresscmd_test.go:31`), `TestEgressNothingYet` (`:117`), `scripts/egress-test.sh`.

### P2. The record is private to your user, and how much text it keeps is your choice.

```sh
ls -la "$VALOR_HOME"          # directories drwx------, files -rw-------
onedroid text                 # Text mode: short (the default). ... first 200 characters of its text, redacted
onedroid text hash            # only a sha256 of each text
```

`onedroid text hash` printed `Text mode: hash. From the next event, the record keeps the sha256 of prompts, ...
and credential alerts keep no excerpt. Events already recorded keep what they hold. Claude Code's own transcript,
and the claims and verdict files in this home, still hold the text`. `ls -la` showed every folder `drwx------`
and every file `-rw-------`.

`short` (default) keeps the first 200 characters of prompts, messages, errors and the main field of each tool input,
secrets redacted; `full` keeps all of it, **so whole prompts sit on disk**; `hash` keeps only a SHA-256. A tool
result is kept as a hash and size. When Claude Code's `settings.json` (in `CLAUDE_CONFIG_DIR`, else `~/.claude`) existed before `init --claude`, init also keeps
a full, unredacted copy of it, secrets included, as `claude-settings.backup-<time>.json` in this folder (`-rw-------`),
for uninstall to restore from; `onedroid uninstall --purge` (or `--claude --purge`) deletes it.
The full list of files is in the README, "What stays on your machine".

Source: `internal/recorder/guard.go:116-136` (`TextMode`, `SetTextMode`), `internal/cli/textcmd.go`.
Tests: `TestTextModeFullRedactsAtAnyPosition`, `TestTextModeFullHidesOwnKeyPast200` (`internal/recorder`),
`internal/cli/textmode_test.go`.

**What a terminal shows is the text that is there.** The text in the record is other people's and the agent's: a prompt, a command, a reply. Some characters
in it make a terminal act (an escape sequence, a carriage return) or show the text in another order than it has (U+202E). When onedroid prints to a
terminal, each such character is printed as its code: `run <U+202E> txt.exe`. So is a character that nobody sees, by Unicode's own tables: a whole sentence in
tag characters (U+E0020 to U+E007F) can stand unseen behind a prompt, and the agent reads it. So the flags of England, Scotland and Wales, which are built with
tags, show codes too. What still passes unseen is what real text needs: the two joiners (U+200C, U+200D), and what picks the form of an emoji or of a
Mongolian letter (U+FE0E, U+FE0F, U+180B to U+180D, U+180F). They pass only where real text has them, at most two in a row: behind an emoji or an arrow or
sign from the same blocks of Unicode, and behind a letter or a digit of another script than Latin, with the marks on it. The emoji form alone also passes
behind a digit, `#`, `*`, `‼`, `⁉`, `〰`, `〽` and `ℹ`. Else they show codes too, since a sentence can be written in them as well. The limit: behind each of these
characters, up to two of them still pass unseen. It holds for every command but `demo` and `audit`, which hand the terminal to another program, and
`hook`, whose answer Claude Code reads, and for records of older versions too. The record keeps the text as it is, and so does everything you send into a
pipe or a file, JSON too. JSON that is printed to a terminal has the codes. The dashboard is not changed: an escape sequence does nothing there, but a direction
mark still turns the text of its own cell around, and a character that nobody sees stays unseen.
Source: `internal/cli/plainterm.go`. Tests: `TestPlainTermShowsWhatATerminalActsOn`, `TestTextThatNobodySeesIsShown` and `TestUnseenCharactersStayOnlyWhereTextNeedsThem` (`internal/cli/plainterm_test.go`), `TestShowAtATerminalIsPlain`
(`internal/cli/plainterm_linux_test.go`).

### P3. `onedroid uninstall --claude` removes exactly the hooks `init --claude` added; `--purge` also deletes the record.

```sh
onedroid uninstall --claude
```

```
Skill removed: <scratch>/claude/skills/onedroid-claims/SKILL.md
Skill removed: <scratch>/claude/skills/onedroid-witness/SKILL.md
Removed 11 recording hook(s) from <scratch>/claude/settings.json:
  ConfigChange: '<scratch>/onedroid' hook claude ConfigChange
  ... (one line per hook)
The record already written stays in <scratch>/valor: onedroid uninstall --claude --purge deletes it (and leaves the git hooks).
```

When `init --claude` saved a backup of an existing settings file (`claude-settings.backup-<time>.json`, P2), the
last line instead says the backup stays there too and that `onedroid uninstall --claude --purge` deletes both.
`--purge` was not run on this page. Tests: `internal/cli/uninstallcmd_test.go`, `internal/cli/uninstall_kitfiles_test.go`, `internal/install`.
**A purge asks a person.** It says what goes and waits for the word `purge`, typed at a terminal. Without a terminal it refuses and changes
nothing, hooks included; `--yes` is for a script of your own. An agent's own call of `onedroid uninstall` is refused (D3). Before anything is
deleted, one signed line is written to `purges.jsonl`, and it stays: when, how many sessions, whether the command ran at a terminal and in Claude
Code's environment. It holds nothing of a session. It is signed with the key that the purge deletes, so somebody with a copy of the record, or a
plane that knows the key, can tell that it was this home. `onedroid changes` shows it. When the line cannot be written, the record stays. You may
delete the file. Nothing in the home ever expires on its own.
Source: `internal/cli/purgeasks.go`, `internal/recorder/purges.go`. Tests: `TestPurgeAsksAPerson`, `TestPurgeLeavesOneSignedLine`,
`TestPurgeThatCannotBeLoggedKeepsTheRecord` (`internal/cli/purgeasks_test.go`).
Left behind on purpose: the binary, a repository's `.git/valor/` and `refs/valor/checkpoints`, committed
`.github/valor.yml` and the `Valor:` lines ([INSTALL-CODER.md](INSTALL-CODER.md), "Uninstall").

### P4. Connecting to a OneDroid Enterprise plane is optional, off until you run `onedroid connect`, and then sends the session record there only. (not yet shown)

Not shown here: it needs a plane. Tests: `internal/cli/connectcmd_test.go`, `internal/plane`. What is sent and
when: [INSTALL-CODER.md](INSTALL-CODER.md), "Connecting to OneDroid Enterprise". `onedroid runner` runs what that
plane sends, as you (SECURITY.md, boundary 2), and each request once. When the plane did not get a result, the runner
sends it again and runs nothing. Tests: `internal/cli/runnercmd_test.go`, `internal/plane/taken_test.go`.

---

### P5. `onedroid scope check` compares a recorded session with an approved scope.

```sh
onedroid scope check --scope scope.json --session <session id or its start> [--key "ssh-ed25519 …"] [--json]
```

Every host the session's tool calls named (P1) and every MCP tool it called must be one the scope allows, inside its
validity window, and the scope's subject must name the session. Each one outside is listed with the sequence number
of its tool call's entry (`onedroid show` gives the call); exit 1. Nothing outside: exit 0. A scope or session that
cannot be read, or a scope whose digest does not match its content: exit 2. A call refused before it ran is still
listed (the agent named the target), marked as refused. It reads the local record only and sends nothing.

A damaged record never reads as clean: a call could hide in the damage. Each of these is a `record` violation (exit 1):
a `collection_gap` the recorder wrote (hooks not running, a payload it could not keep), a missing sequence number, a
repeated one, a line of the session file that is not an entry, and the record's own signatures (P2, `onedroid sessions
verify`) when they do not cover it or do not verify, checked against this home's key or `--key`. With no key to check
against, the signatures are said under "Not checked:". A session with no tool calls says so; a session that has not
ended says that later calls are not covered.

The scope is one JSON document in canonical form (RFC 8785, JCS). `digest` is `sha256:` and the hex SHA-256 of the
canonical form of the document without its `digest` field. Stricter than RFC 8785, on purpose: a number must be an
integer of at most 2^53-1 in magnitude, written plainly (`1.0`, `1e2` and `9007199254740992` are refused, so two
encoders can never write one differently), and a duplicate key, invalid UTF-8 or a lone surrogate escape is refused
(the JSON decoder would turn the last two into U+FFFD, and two different documents would share a digest).

```json
{"anchor":{"chain":"base","record_id":"…","tx":"0x…"},
 "digest":"sha256:…",
 "environments":[{"cidrs":["10.20.0.0/16"],"hosts":["api.dev.example.org","suffix:.dev.example.net"],
                  "name":"dev","ports":[443],"schemes":["https"]}],
 "mcp":{"servers":["onedroid"],"tools":["mcp__argus__author_list_runs"]},
 "scope_id":"…","subject":{"sessions":["<session id>"]},
 "valid_from":"2026-12-01T00:00:00Z","valid_to":"2026-12-31T00:00:00Z","version":1}
```

A host is allowed when it is one of an environment's `hosts` (exact, case and a trailing dot ignored), ends with a
`suffix:` rule's suffix (the rule starts with a dot, so `suffix:.dev.example.net` allows `db.dev.example.net`, not
`dev.example.net`), or is an address inside one of its `cidrs`. A CIDR block a command named (`nmap 10.20.128.0/24`) is
allowed only inside an allowed block. An IPv4 range or list as nmap writes one (`10.20.0.1-20`, `10.20.0.1,2,3`,
`10.20.*.1`, `10.20.0.-`) is allowed when its lowest and highest address both lie inside one allowed block, since every
address it names lies between them; one that leaves the block, spans two blocks, or cannot be read (a `/prefix` after
a range, an IPv6 range, a number over 255) is a violation. An MCP tool
(`mcp__<server>__<tool>`) is allowed when its full name is in `mcp.tools` or it starts with `mcp__<server>__` for a
server in `mcp.servers`; with no `mcp`, none is.

Not checked, and said under "Not checked:" in every answer: the anchor (named, not verified), ports and schemes (the
record keeps hosts only), `denied_actions` (not read by this version), a subject named only by `agent`, and
connections: the record shows the hosts tool calls named, not the connections made, so a clean check does not show
that no other connection was made (a network egress log can).

A sub-agent's tool calls go through the same hooks and are entries of the same session, between its
`subagent_start` and `subagent_stop` entries (measured 21 Dec 2026, Claude Code with a general-purpose sub-agent: its
Bash call was the session's seq 6, between seq 5 and 7, with its host).

Source: `internal/scope/scope.go` (`Load`, `Check`), `internal/scope/jcs.go` (`Canonical`, `Digest`),
`internal/cli/scopecmd.go`, `internal/recorder/sessions.go` (`EntriesChecked`). Tests: `TestCanonicalJCS`,
`TestCanonicalRefusesBadUnicode`, `TestLoadVerifiesTheDigest`, `TestCheckFindsEachOutOfScopeTarget`, `TestCheckIPv6Blocks`,
`TestCheckRecordDamage`, `TestCheckSubjectAndNoMCPList`, `TestLoadRefusesABadScope` (`internal/scope/scope_test.go`),
`TestScopeCheckNamesEachViolationWithItsSequence`, `TestScopeCheckDamagedRecordFailsClosed`,
`TestScopeCheckCleanAndRefusals` (`internal/cli/scopecmd_test.go`).

## Set up Indie for a team's repository

This section is for a team that wants every developer on one shared repository to use Indie. Nothing here is a
new feature: it says which command each person runs, where its result lives, and what the team commits.

How it was shown. On 3 Dec 2026 a bare "origin" repository and two developer clones, dev-a and dev-b, were set up,
each developer with a home of their own (`HOME`, `VALOR_HOME`, `CLAUDE_CONFIG_DIR`, `XDG_CONFIG_HOME` and the git config
all inside a fresh folder), with a binary built from this tree at commit `8fb9e6f`, after v0.6.1 (`onedroid 0.1.0-dev`,
Go 1.24.0, Linux). Every
command below was run there, in the order shown. The sessions are replayed, as in "How to read this page": no real
Claude Code session ran. The witness part is configuration only: the keys are placeholders and no call to any witness
was made. Paths are shortened to `<walk>`.

First, the binary: each developer installs it as in [A00](#a00-indie-installs-on-linux-and-macos-with-go-install-homebrew-or-a-checked-release-archive-on-windows-it-runs-in-wsl), in "Install and record". Then
this note is all a new developer needs. It is short enough to put in your own `CONTRIBUTING.md` or README, because
Indie has no project-level setup of its own (T2):

```sh
onedroid init --claude --claims-ask   # once per developer: your Claude Code settings and your own record
onedroid init                         # once per clone: the git hooks (the repository already has .github/valor.yml)
onedroid doctor                       # is it recording? exit 1 when something is wrong
onedroid ui                           # one link to your own dashboard
```

| Where it lives | What | Who runs what | In the repository? |
|---|---|---|---|
| This machine | the `onedroid` binary; every hook calls it by its absolute path | each developer installs it | no |
| This user | Claude Code's user settings with 11 hooks (`$CLAUDE_CONFIG_DIR/settings.json`, else `~/.claude/settings.json`), two skills beside it, and Indie's home (`$VALOR_HOME`, else `~/.valor`: the record, `config.json`, the witness key) | each developer: `onedroid init --claude` | no |
| This clone | four git hooks in `.git/hooks`, the mark in `.git/valor` | each developer, in each clone: `onedroid init` | no |
| This repository | `.github/valor.yml` | one person: `onedroid init --opt-in`, commit, push | yes |

### T1. Each developer runs `onedroid init --claude --claims-ask` once on their own machine; it changes that developer's Claude Code user settings and Indie home, and nothing in the repository.

```sh
onedroid init --claude --claims-ask --details
git status --short
ls -a
grep -c 'hook claude' "$CLAUDE_CONFIG_DIR/settings.json"
ls "$VALOR_HOME"
```

Output (trimmed): `Skill installed: <walk>/dev-a/claude/skills/onedroid-claims/SKILL.md` (and `onedroid-witness`),
`Claims ask: on, for every session. ...`, `Added or moved to this binary: 11 recording hook(s) in
<walk>/dev-a/claude/settings.json:`, then the 11 event names. `git status --short` printed nothing; `ls -a` listed
`.git` and `README.md` only; the `grep -c` printed `11`; `ls "$VALOR_HOME"` listed `claude-install.json
claude-skills.json config.json machine-id passlist.key sessions`. Each hook line names the binary by its path on that
machine: `'<walk>/bin/onedroid' hook claude Stop`. So the same file cannot be copied to another machine, and the two
hooks that can refuse (`PreToolUse`, `UserPromptSubmit`) are installed to fail closed (A0).

`--claims-ask` is the developer's choice, kept in their own `config.json` (T5). It is also the default (B3); with
`--no-claims-ask`, recording works and the agent is not asked for claims. A later plain `init --claude` keeps the choice.

Source: `internal/cli/main.go:499-519` (the `--claude` branch), `internal/cli/blackbox.go:100-154` (`claudeInstall`),
`:49-96` (`claimsSetup`), `internal/recorder/claude.go:24` (`ClaudeSettingsPath`), `internal/recorder/skillsinstall.go:42`
(skills beside the settings file), `internal/recorder/store.go:42` (`Home`).
Tests: `TestInitClaudeInstallsTheClaimsProcess` (`internal/cli/initclaims_test.go:23`).

### T2. Indie has no project-level Claude Code setup: `init --claude` writes only the user's settings, and a project that commits recording hooks of its own is warned that every event would be recorded twice.

`onedroid init --claude` has no flag for a project scope and no option to write into the repository: its only
settings file is the user's (`ClaudeSettingsPath`, T1). After it, the clone was unchanged (T1: `git status --short`
printed nothing, no `.claude` folder). What a team can put in the repository instead is the setup note above, and
`.github/valor.yml` (T3). Do not commit recording hooks to the project's `.claude/settings.json`: they would name one
machine's binary path, and with the user's hooks also installed they record twice. A throwaway repository whose
`.claude/settings.json` held one Indie hook line, then `onedroid init --claude`:

```sh
cat .claude/settings.json
onedroid init --claude
```

```
{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/opt/onedroid/onedroid hook claude Stop"}]}]}}
...
WARNING: this project's own Claude Code settings also run recording hooks (<walk>/dev-b/dupe/.claude/settings.json: Stop). With the hooks above, every event of a session here is recorded twice: remove one set.
```

`onedroid doctor` checks the user's settings only: when none of Indie's hooks is there, its problem line adds "hooks in
a project's own .claude/settings.json are not checked".

Source: `internal/cli/blackbox.go:90-94` (the warning), `internal/recorder/skillsinstall.go:160-189`
(`ProjectRecordingHooks`: reads `.claude/settings.json` and `settings.local.json` of the folder), `internal/recorder/heartbeat.go:521`
(the doctor line).
Tests: `TestInitClaudeLeavesAForeignSkillAndWarnsOfDoubleHooks` (`internal/cli/initclaims_test.go:80`),
`internal/cli/uninstall_kitfiles_test.go:120,139`.

### T3. One person runs `onedroid init --opt-in` and commits `.github/valor.yml`; from the next commit on, every developer's commits carry `Valor:` lines, and the file says that this shows spend per author.

```sh
onedroid init --opt-in
cat .github/valor.yml
git add .github/valor.yml
git commit -q -m 'Opt in to OneDroid cost lines'
git push -q origin main
git -C <origin.git> ls-tree -r --name-only main
```

Output (trimmed): the four git hooks `Installed`, `Mark set at ...`, `Wrote <walk>/dev-a/repo/.github/valor.yml. Commit it
to opt this repository in: the commit that adds it carries no 'Valor:' lines, the commits after it do.`, and

```
WARNING: On an opted-in repository, `git log` shows AI spend per author: every commit carries its author's token counts, readable by anyone who can read the repository. "Admins only" applies to the hosted page only.
Not opted in yet: the hooks write nothing until HEAD has .github/valor.yml (`onedroid init --opt-in`, then commit it; staged does not count).
```

The file opens with a warning of its own saying the same, then `enabled: true` and the ticket-key settings (`ticket.patterns`, `ticket.pattern`,
`ticket.hash_numbers`), all commented. The commit that adds it printed no `Valor:` line. `git ls-tree` on origin listed
`.github/valor.yml` and `README.md`. The team decides to opt in; the warning is the cost: anyone who can read the
repository can read each author's token counts in `git log` (C1).

Source: `internal/cli/main.go:614-632`, `internal/install/optin.go:13` (`OptInFile`), `:18` (`AuthorWarning`),
`:21` (`OptInTemplate`), `:207-215` (`WriteOptIn`, which never commits), `:55-57` (`OptedIn`: only what HEAD has counts).
Tests: `TestOptInMustBeCommitted` (`internal/install/install_test.go:479`), `TestParseOptIn` (`:456`).

### T4. The git hooks are per clone and are not committed: a fresh clone has the file but no hooks, so each developer runs `onedroid init` in each clone.

```sh
git clone -q origin.git dev-b/repo       # dev-b
ls .git/hooks | grep -v sample
onedroid status
onedroid init
ls .git/hooks | grep -v sample
git status --short
ls .git/valor
tail -n 4 .git/hooks/post-commit
```

dev-b's clone had `.github/valor.yml` and no hook: the `ls | grep` printed nothing (exit 1), and `onedroid status` said
`onedroid status: no mark in this worktree yet; run `onedroid init` here` (exit 1). After `onedroid init`: `Installed`
for `prepare-commit-msg`, `commit-msg`, `post-commit` and `post-rewrite`, `Mark set at ...`, and the same warning as
T3. `git status --short` printed nothing again; `ls .git/valor` printed `mark.json`. The hook ends with
`"$valor_bin" hook post-commit "$@" </dev/null >/dev/null || :` and `exit 0`: it calls the binary by the path it was
installed with, falls back to `onedroid` on the `PATH`, and never blocks a commit (an earlier hook of your own runs first,
unchanged). The mark starts counting at that moment: spend before it is not counted unless the developer runs `onedroid
init --backfill` (C3). A clone whose hooks are managed by another tool (husky, a `core.hooksPath` folder) gets a note
saying what to add instead; that case was not run here (`TestManagersDetected`, `internal/install/install_test.go:228`).

Source: `internal/install/install.go:181-196` (`Local`: the hooks go in the clone's own `.git/hooks`), `:62`
(the binary's absolute path), `:448-450` (the fallback), `internal/mark/mark.go:55` (the mark is in the clone's git
folder), `internal/cli/main.go:570,590-613`.
Tests: `TestLocalInstallNeverBlocks` (`internal/install/install_test.go:111`), `TestLocalCallsValorAndChains` (`:155`).

### T5. What claims are asked for, whether a disproven claim is sent back, and how much text the record keeps are each developer's own choice, kept in that developer's home.

```sh
onedroid claims ask                 # dev-a
onedroid claims tools
onedroid claims ask off             # dev-b
onedroid claims fix off
onedroid text hash
grep -E 'claims_ask|claims_fix_off|text_mode' "$VALOR_HOME/config.json"    # dev-b, then dev-a
```

dev-a's `claims ask` printed `Claims ask: on, for every session. ...`; `claims tools` listed which calls make a turn
"changed something" (`Edit, Write, MultiEdit, NotebookEdit: always`, Bash unless it plainly cannot change a file, an MCP
tool by the first of the words `create update edit write ...`; `claims tools count|skip <word>` changes them). dev-b's
three commands printed `Claims ask: off. ...`, `Claims fix: off. Each turn's claims are still checked and shown at its
end (🟢 proven, 🔴 disproven, 🟠 unproven, ⚪ not checkable); none is sent back.` and `Text mode: hash. From the next
event, the record keeps the sha256 of prompts, ...`. dev-b's `config.json` then held `"claims_ask": false`,
`"claims_fix_off": true`, `"text_mode": "hash"`; dev-a's still held only `"claims_ask": true`. (Both were then set back.)

What each mode keeps, for the developer to choose (P2): `short`, the default, the first 200 characters of each prompt,
message and tool input; `full`, all of it, so whole prompts sit on disk in that home; `hash`, only a sha256. A team that
wants one policy writes it in the setup note: Indie has no way to set it for others. `claims fix off` and `text` change
only what is shown and kept on that machine.

Source: `internal/cli/claimscmd.go:212` (`claimsAsk`), `internal/cli/claimsfix.go:14`, `internal/cli/claimstools.go:22`,
`internal/cli/textcmd.go:34` (`textCmd`), `internal/recorder/guard.go:57-94` (the `config.json` fields).
Tests: `TestClaimsTools` (`internal/cli/claimstools_test.go:12`), `TestTextCommand` (`internal/cli/textmode_test.go:35`).

### T6. The claim witness is optional and per developer: a developer stores a key and may point Indie at their own `https://` witness with `--url`; `onedroid claims remote` and `onedroid egress` show which one is in use.

(Experimental, B9. Off by default.) Each developer does this in their own home, because the key, the address and the
consent are kept there. The key is one line on standard input, starting `odk_` (a private Evidence instance's key looks
different: see below); the address comes with `show` or `fix`:

```sh
onedroid claims remote
printf '%s\n' odk_PLACEHOLDER_not_a_real_key | onedroid claims remote key
onedroid claims remote show --url http://witness.example.internal/mcp --yes
onedroid claims remote show --url ftp://witness.example.internal/mcp --yes
onedroid claims remote show --url https://witness.example.internal/mcp --yes
onedroid claims remote
grep claims_remote "$VALOR_HOME/config.json"
onedroid egress
```

Output (trimmed). First `claims remote`: `Claims remote check: off. Nothing leaves the machine. (experimental)`,
`address: https://evidence.onedroid.ai/mcp`, `key: not set`, `consent: never given`. The key command:
`Claim witness key stored in <walk>/dev-a/valor/claims-remote/key (mode 0600). It is never printed or logged.` The first two
addresses were refused with exit 2:

```
onedroid claims remote: the claim witness address must be https://host/path, or http:// to this machine only
```

The third printed the consent text (it names the address: `to the OneDroid claim witness at
https://witness.example.internal/mcp.`) and `Claims remote check: show (consent recorded 2026-12-03T09:47:09Z).` Then
`claims remote` printed `address: https://witness.example.internal/mcp`, `key: set (file)` and `consent: given ...`;
`config.json` held `"claims_remote": "show"`, `"claims_remote_url": "https://witness.example.internal/mcp"` and the consent time;
`onedroid egress` said `The kit opened no connections.` and, because the check is on, `the kit calls the OneDroid claim
witness at https://witness.example.internal/mcp at the end of a turn that has a claims block ... Turn it off: onedroid
claims remote off`. No claim was sent in this walk: the check was turned on only to show its configuration, and no
turn ended while it was on.

What `--url` accepts: `https://host/path`, with no user name, no query and no fragment, or `http://` to a loopback
address only (`localhost`, any `127.x.x.x`, `::1`; `localhost` in lower case, `internal/claimcheck/claimcheck.go:203`). It is checked when you give it, and kept in `config.json` (empty when it is the
default). A bad address changes nothing.

**A witness that is not one of OneDroid's own has to be taken by a person, once.** Indie holds the signing keys of
`evidence.onedroid.ai` and `evidence-dev.onedroid.ai`. For any other host, `claims remote url`, `show`, `fix` and `releases` ask
at a terminal: they read the witness's key list from its host (`/api/witness/keys`; your key does not go with it), show what the
witness calls itself and, on a line of its own, the fingerprint of its keys, and take them when you type `y`. Compare the fingerprint
with what the operator gave you: whoever holds that key decides what counts as witnessed on this machine. A name with anything but
letters, digits and `. _ : -`, over 60 characters, or of one of OneDroid's own witnesses is refused. Without a terminal they
refuse with exit 1, also with `--yes`, and change nothing. **What this does not stop:** a script that answers through a
pseudo-terminal, and a program that runs as you and writes the file in `claims-remote/keys/`, where the keys are kept. Nothing is sent to a
witness whose keys are not known, by any command. A private Evidence instance publishes its list only at its own address, not beside the claims address. Give the list
there, or a file of it from its operator, with `--keys`; this also replaces the keys after the operator changed them:

```sh
onedroid claims remote url http://localhost:8081/mcp --keys http://localhost:8082/.well-known/witness.json
```

An address given to `--keys` follows the rules of `--url`: `https://`, or `http://` to this machine only. (The outputs in this section are from before this rule: `https://witness.example.internal/mcp --yes` is refused now
until its keys were taken.)

Name only a host you run or trust. The consent text always points
to the public price list (`https://evidence.onedroid.ai/api/witness/price`), whatever the address: the prices of a private
instance are its operator's.

Where the key comes from: `ONEDROID_WITNESS_KEY`, when it is not empty, wins over the file. dev-b used it:

```sh
ONEDROID_WITNESS_KEY=odk_PLACEHOLDER_env_key onedroid claims remote show --url https://witness.example.internal/mcp --yes
onedroid claims remote
ls "$VALOR_HOME/claims-remote"
```

The first command was accepted and the second, run without the variable, said `key: not set`; the third said the folder
does not exist (exit 2): an environment key is never written to disk. The hooks read the variable when they run, so
it has to be set in the environment Claude Code is started from. The walk then ran `onedroid claims remote off` in both
homes and `onedroid claims remote key --remove` in dev-a; `onedroid egress` named no witness afterwards.

A private Evidence instance (a witness an organisation runs for itself) makes its own API keys: 43 letters, digits, `-`
and `_`, never starting `odk_`. Its operator hands each developer one. `claims remote key` stores such a key too, and
Indie never sends a key that does not start `odk_` to OneDroid's public witness: `show`, `fix` and `releases` refuse it until the
instance's address is given with `--url`, or saved before with `claims remote url`, the turn-end check stays off, and `onedroid audit witness` sends nothing. The
host decides, not the spelling: a trailing slash or dots, another path, a port or upper case on `evidence.onedroid.ai`
is still the public witness. The same holds for a key in `ONEDROID_WITNESS_KEY`. dev-c, with the key its operator gave
it (a placeholder of the same shape here):

```sh
printf '%s\n' private_instance_key_PLACEHOLDER_0000000000 | onedroid claims remote key
onedroid claims remote show --yes
onedroid claims remote show --url https://evidence.onedroid.ai/mcp/ --yes
onedroid claims remote show --url https://witness.example.internal/mcp --yes
printf '%s\n' not-a-key | onedroid claims remote key
```

The key was stored (`Claim witness key stored in <walk>/dev-c/valor/claims-remote/key (mode 0600). It is never printed
or logged.`). The first two `show`s were refused with exit 1 and changed nothing, each with:

```
onedroid claims remote show: this key belongs to a private Evidence instance (it does not start with odk_), but the address is OneDroid's public witness, and such a key is never sent to evidence.onedroid.ai. Nothing was changed. Save the instance's address, then run your command again: onedroid claims remote url https://...
```

`claims remote url` saves the address and changes nothing else: the mode, `--only`, `--rounds` and a session's own setting
stay. While the check is off it asks nothing, because nothing is sent. While it is on, for the home or for a session,
it prints the consent text with the new address and needs a yes (`--yes`, or typed; a new witness's key only typed). Followed like this,
`onedroid claims remote releases --only deploy` is refused, then the address is saved, and the same command then works as written.

The third printed the consent text naming `https://witness.example.internal/mcp` and `Claims remote check: show
(consent recorded ...)`; `onedroid claims remote` then showed that address and `key: set (file)`. The last key was
refused with exit 1: `onedroid claims remote key: a key starts with odk_ (OneDroid's witness), or is a private Evidence
instance's key (43 letters, digits, - and _); no spaces; write it on one line of standard input (nothing was stored)`.
With no key at all, `show` and `fix` say both ways to get one: a key from https://evidence.onedroid.ai/account/api-keys,
or a private instance's key from its operator, given with the instance's address.

Source: `internal/cli/claimsremote.go:42` (`keyEnv`), `:67-72` (`remoteURL`), `:76-94` (`remoteKey`), `:97-140` (`odkKey`,
`privateInstanceKey`, `publicWitnessRefusal`, `onPublicWitnessHost`, `witnessHost`), `:286-330` (the status), `:373`
(which keys are stored), `:404-463` (`remoteOn`, `--url`, the private key check), `internal/cli/remotecheck.go:388`,
`internal/cli/auditwitness.go:945` and `:968` (the witness step's key and address),
`internal/claimcheck/claimcheck.go:177` and `:194-210` (`checkURL`), `internal/cli/egresscmd.go:26`,
`internal/cli/remoteurl.go` (`claims remote url`), `internal/cli/witnesskeys.go` (`acceptWitness`), `internal/claimcheck/keys.go`.
Tests: `TestAnUnknownWitnessIsTakenByAPersonOnly`, `TestACachedAnswerIsReadFromItsSignedRecord` (`internal/cli/witnesskeys_test.go`), `TestTheAddressMustBeHTTPSOrThisMachine` (`internal/claimcheck/claimcheck_test.go:325`),
`TestRemoteKeyIsStoredPrivatelyAndNeverPrinted` (`internal/cli/claimsremote_test.go:342`),
`TestRemoteShowAndFixNeedAKeyAndConsent` (`:400`), `TestRemoteEgressNamesTheWitnessOnlyWhenOn` (`:1020`),
`TestAPrivateKeyIsRefusedOnEverySpellingOfThePublicAddress`, `TestTurnEndCheckStaysOffForAPrivateKeyOnThePublicAddress`,
`TestAuditWitnessSendsNoPrivateKeyToThePublicAddress`, `TestRemoteKeyTakesAPrivateInstanceKey`,
`TestAPrivateKeyNeedsItsInstancesAddress` and `TestNoKeyMessageNamesThePrivateInstanceRoute`
(`internal/cli/privatekey_test.go:36`, `:62`, `:100`, `:132`, `:164`, `:203`); `TestTheRefusalsCommandChangesOnlyTheAddress`,
`TestTheAddressNeedsConsentOnlyWhileACheckIsOn` and `TestTheAddressCommandRefuses` (`internal/cli/remoteurl_test.go`).

### T7. At the end of a turn that changed something, each developer sees one line per claim with a mark, in their own Claude Code, and a disproven or unproven claim goes back to their agent.

Replayed, as in B0: dev-a's session wrote `hello.txt` and ended with two claims, dev-b's wrote `bye.txt`, ran a failing
`go test ./...` and said "Done: all tests pass.", citing a `go vet` run that never happened. What Claude Code received
from `onedroid hook claude Stop`:

```
{"systemMessage":"OneDroid Indie · 2 claim(s): 1 🟢 1 ⚪\n🟢 C-001 hello.txt contains hi\n     hello.txt:1: hi\n⚪ C-002 I will open the pull request\n     a promise: the record cannot show what has not happened yet"}
{"decision":"block","reason":"OneDroid Indie checked this turn's claims against the session record (check 1 of 2). Fix each one below by yourself: ...\n🔴 \"Done: all tests pass.\": the last test run (toolu_msg_b1_t) exited 1. To fix: correct or withdraw the sentence, ...\n🟠 C-002 \"go vet is clean\": no call in this session ran exactly `go vet ./...` as its own call, in this folder. To fix: run `go vet ./...` ..."}
```

The first is what the developer sees (🟢 proven, ⚪ not checkable: B0's table has all four marks); the second goes to the
agent, which fixes the claims by itself, at most twice per prompt. A developer who set `claims fix off` (T5) sees the
marks and nothing is sent back.

Source: `internal/cli/auditstop.go:22` (`stopAudit`), `:100` (the `systemMessage`), `internal/cli/audit.go:122` (`auditTurn`).
Tests: as B0 (`TestStopAuditMarksAndSendsBack`, `internal/cli/audit_test.go:128`).

### T8. Each commit carries its own author's `Valor:` line, and `onedroid report` on the shared repository totals everyone's commits per ticket and per model, with the author in `--csv` and `--json`.

dev-a committed `ABC-7` after the opt-in, dev-b pulled and committed `ABC-8`. The two commits:

```
ABC-7 add hello.txt

Valor: id=01M8XMSXD580D1V86SQNV5DKVC ticket=ABC-7 model=claude-sonnet-5-5 in=4020 out=560 cr=20000 cw5=3000 cw1h=0
```

```
ABC-8 add bye.txt

Valor: id=01M8XMSXPKZCFSB0RK8P85D2G5 ticket=ABC-8 model=claude-opus-5-5 in=10070 out=2140 cr=0 cw5=0 cw1h=0
```

Each line is read from the Claude Code transcripts on that developer's own machine (`onedroid status` before the
commit listed the same numbers as "not in a commit yet"). Then, in dev-a's clone after `git pull`:

```sh
onedroid report
onedroid report --csv - | cut -d, -f1,3,5,7,8,9
```

```
4 commit(s), 2 with 'Valor:' lines; 2 line(s) counted.

ticket                                   in          out     cache read    cache wr 5m    cache wr 1h   list price
ABC-8                                10,070        2,140              0              0              0        $0.08
ABC-7                                 4,020          560         20,000          3,000              0        $0.02
...
Total: 39,790 tokens, $0.11 at list price (prices of 2026-11-23; not a bill).
```

and the CSV rows `35af3f87aa2cb68e...,Dev B,ABC-8,claude-opus-5-5,10070,2140` and `ec75553384fac873...,Dev A,ABC-7,claude-sonnet-5-5,4020,560`
(the first column is the commit's hash, cut here; hashes and ids differ in every run). The text report groups by ticket and model, not by author:
the author is in the CSV and JSON rows, and `git log --format='%an | %s'` shows who wrote each commit. `onedroid report`
reads the commits this clone has, so a developer pulls first. A commit made before the opt-in commit has no line
(the report says "4 commit(s), 2 with 'Valor:' lines"). List prices, not a bill (C2).

Source: `internal/valorline/valorline.go:63` (`Parse`), `internal/report/report.go:25,34` (the `Author` field), `internal/report/report.go:87`, `internal/report/report.go:318` (`CSVHeader`).
Tests: `TestScenarioAmend` and `TestScenarioReportCSV` (`internal/cli/scenario_test.go:79,548`), `TestReportByCommit`
(`internal/cli/reportby_test.go:60`).

### T9. Each developer's dashboard (`onedroid ui`) and `onedroid doctor` run on their own machine and look only at their own home.

```sh
onedroid ui --port 8794
curl -sL -c jar -o /dev/null -w '%{http_code} %{content_type}\n' '<the link it printed>'
onedroid ui stop
onedroid doctor
```

Output (trimmed): `OneDroid Indie dashboard: http://127.0.0.1:8794/?key=<key>`, `200 text/html; charset=utf-8`,
`Stopped the dashboard at http://127.0.0.1:8794/`. `onedroid doctor` in each clone, after setup:

```
Settings  <walk>/dev-a/claude/settings.json
Record    <walk>/dev-a/valor
Sessions  0 checked

OK: every hook is installed and runs, and each checked session's record matches Claude Code's transcript.
```

There is no shared dashboard: the page shows the record in that developer's `VALOR_HOME` (UI1, UI2). The team's
shared view is `onedroid report` on the repository (T8). A developer whose recording stopped is told by `onedroid
doctor`, which exits 1 (T10 shows its output after removal).

Source: `internal/cli/uicmd.go:82` (`uiCmd`), `internal/cli/doctorcmd.go:16` (`doctorCmd`).
Tests: `internal/cli/uicmd_test.go`, `TestDoctorCommand` (`internal/cli/doctorcmd_test.go:82`).

### T10. To remove it, each developer runs `onedroid uninstall --claude` before deleting the binary, then `onedroid init --uninstall` in each clone; the commits keep their `Valor:` lines.

```sh
onedroid uninstall --claude
grep -c 'hook claude' "$CLAUDE_CONFIG_DIR/settings.json"
ls .git/hooks | grep -v sample
onedroid init --uninstall
onedroid doctor
```

Output (trimmed): `Skill removed: ...` (two), `Removed 11 recording hook(s) from <walk>/dev-a/claude/settings.json:`, one line per hook,
`The record already written stays in <walk>/dev-a/valor: onedroid uninstall --claude --purge deletes it (and leaves the git hooks).`
The settings file did not exist afterwards (`grep: ...: No such file or directory`): `init --claude` had created it, so
uninstall removed it; a file that held other settings keeps them. `uninstall --claude` left the four git hooks
(`ls .git/hooks | grep -v sample` still listed them). `onedroid init --uninstall` printed `Removed 4 onedroid hook(s) from
<walk>/dev-a/repo/.git/hooks; put back 0 earlier hook(s).` and the hooks were gone. `onedroid doctor` then said
`problem   no Claude Code settings at <walk>/dev-a/claude/settings.json, so nothing is recorded: run `onedroid init --claude`` (exit 1).
On dev-b the same two commands ran, and `git log --format=%B -n 2 | grep -c '^Valor:'` still printed `2`: the lines are
history. Order matters: with the hooks installed and the binary gone, Claude Code refuses every prompt and tool call (A0,
P3), while the git hooks never block a commit. `.github/valor.yml` is the team's file: delete it, or set `enabled: false`,
and commit that, to stop the lines for everyone.

Source: `internal/cli/blackbox.go:156-190` (`claudeUninstall`), `:192-206` (`uninstallCmd`: `--claude` leaves git hooks),
`internal/cli/main.go:559-566` (`init --uninstall`), `internal/recorder/claude.go:264-361` (`UninstallClaude`: a created file is removed).
Tests: `TestUninstallClaudePurgeLeavesGitHooks` (`internal/cli/uninstallcmd_test.go:89`), `TestUninstallRemovesEverythingAndSaysWhat` (`:19`).

**Not shown in this section.** A real Claude Code session (the sessions were replayed); any call to a claim witness (none
was made, and the keys were placeholders); a repository whose hooks are managed by husky or a `core.hooksPath`
folder (T4); `onedroid init --global`; `onedroid connect` (P4); Windows (not supported).

---

## 6. Known limits

Each is stated by the product or its docs, not found by this page.

- **Claims are asked for after `onedroid init --claude` unless you turned the ask off.** A home with the ask off, and an
  agent that writes no block, leave nothing for `claims` and `witness` to show (B3).
- **The verdict judges only sentences it can check** (tests pass, a command ran, committed, pushed), and says
  what it cannot see: files changed by shell commands, what a command did beyond its exit code, skipped tests
  (`onedroid verdict`, "WHAT THIS CANNOT SEE").
- **Some changes after a test run are not noticed,** so "all tests pass" stays proven: one made by a script, a formatter, a
  build, `cp`, `mv`, `rm` or a sub-agent, or outside the session (B0).
- **Failed tests inside machine-readable output are not read** when the test run itself exited 0: `go test -json`,
  `jest --json`, JUnit XML. "All tests pass" stays proven then, in the reply and in a submitted claim. After a run that
  exited with an error it is 🔴 as usual, and in the plain output of `go test` the failures are read (B0).
- **The split of a claim into parts reads words, not meaning,** and the cost line printed before a check counts claims
  up to `--max`, not their parts (B10, 3a).
- **Signatures are integrity, not authenticity.** The signing key is a file in `~/.valor`. A pass list is a smoke
  test, not a certificate ([SIGNING.md](SIGNING.md), B7, B8).
- **A paused session does not stop a command already running**, or a tool Claude Code runs on its own servers (D3).
- **The hooks are a guard, not a sandbox.** The agent runs as your user, and a program that runs as you can change Indie's
  files, read its key and change Claude Code's settings (SECURITY.md, boundary 1). A script that the agent writes is not
  looked into (D3), and another program put in the place of `go` or of another test runner is not noticed (B0).
- **The hooks fail closed on prompts and tool calls.** If the binary is moved or deleted, Claude Code refuses
  everything until `onedroid uninstall --claude` (SECURITY.md, boundary 1).
- **The dashboard's link is its login.** Whoever has the link `onedroid ui` printed can read the page from this machine
  while that dashboard runs (UI2; SECURITY.md, boundary 3).
- **Opting in shows spend per author** in `git log` to anyone who can read the repository (C1).
- **A commit the agent makes itself does not carry its own spend**; it goes on the next commit, never lost
  ([COST-LINES.md](COST-LINES.md), "A commit the agent makes itself").
- **Prices are list prices, not a bill**, and differ from Claude Code's `/cost` in named ways
  ([COST-LINES.md](COST-LINES.md), "Known differences").
- **A refused prompt's text stays in Claude Code's own transcript** on disk (D1).
- **`text full` keeps whole prompts on disk**; `claims bundle --with-record` and `evidence push` can send them (P2).
- **Only the latest release is supported** (SECURITY.md).
- **Claude Code only.** Other agents are not recorded.
- **Releases are listed in [CHANGELOG.md](../CHANGELOG.md)** (the first public one was v0.1.0); this page was written against `0.1.0-dev`.
- **Evidence in this page used replayed hook payloads, not a live Claude Code session** (see "How to read this page").

## Claims cut or not yet shown

| Claim | Status | Why |
|---|---|---|
| UI4, UI5, C4 | fixture, not a live session | two throwaway repositories and replayed transcripts; a stand-in for Claude Code in the `onedroid test` run |
| B8 basic pack and signed pass list | not yet shown | needs real Claude Code sessions and tokens; unit tests only |
| C6 PR comment | not yet shown | needs a GitHub repository |
| P4 Enterprise connect | not yet shown | needs a plane |
| UI3 | tests only | no command shows it; the test does |
| P3 `--purge` | not run | only `uninstall --claude` was run |
| Claude Code actually calling the hooks | not shown | needs a live session; covered indirectly by A0 and D4 |
| B12 witness on releases, pull requests, deploys and documents | tests only | a fake witness on 127.0.0.1 and replayed hook JSON, no live session and no real witness |
