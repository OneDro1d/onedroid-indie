# Install and use the session recorder

This guide works on any Linux or macOS machine (on Windows, inside WSL) with Claude Code, including a remote
development workspace (such as Coder) or a sandbox ([INSTALL-OPENSHELL.md](INSTALL-OPENSHELL.md)).

The black box records every Claude Code session on the machine it runs on. Each prompt, tool
call, tool result, sub-agent, settings change and session start and end becomes one line in
`~/.valor/sessions/<session id>.jsonl`.

It keeps the event, its time, the tool's name, a SHA-256 hash and size of each prompt, tool input
and tool result, and a one-line summary with secrets redacted. **The summary keeps text, and you choose how much
(`onedroid text`, per home): by default (`short`) the first 200 characters of each prompt,
assistant message, error, permission-denial reason and the main field of each tool input; with
`onedroid text full`, all of that text, so whole prompts, which can contain anything you typed, are
kept on disk in your `~/.valor` (secrets are still redacted); with `onedroid text hash`, only a
SHA-256 of it.** Credential alerts keep a short excerpt, of tool results too (none in `hash`); the
claims and verdict files keep the agent's claims block and last message. No mode changes claims,
verdicts, tool names, hosts, file paths or labels. `onedroid hash-text on|off` still works and means
`text hash` and `text short`. The full list, and everything that can
leave the machine, is in the README, "What stays on your machine". Nothing is sent anywhere unless
you run a command that sends it (`connect`, `post`, `report --pr`, `evidence push`, `runner`).
There is no daemon and no proxy: Claude Code runs the hook once for each event.

It also checks every prompt, tool input and tool result for credentials, refuses a prompt or tool
call that carries one of **your own registered keys**, and lets a person **pause** a session.

## What you need

- **Go 1.24 or later** (`go version`), or Homebrew or a release archive (README, "Install").
- Claude Code installed on the machine.
- Python 3, only for `onedroid claims snapshot`, which runs the claims standard's `check.py` on the
  folder it writes. There is no built-in checker: you hand in the pinned `check.py` by path
  (`--check-py FILE` or `ONEDROID_CHECK_PY`), and without one the command exits 1 ("no check.py to
  check the folder with: fetch the pinned one") and writes nothing. `--skip-check` writes the folder
  without running the checker (it says NOT CHECKED) and then needs no Python.
  See "Checking a claims folder" below.

## Install

```sh
go install github.com/OneDro1d/onedroid-indie/cmd/onedroid@latest
onedroid init --claude
```

**Moving from `valor`.** The command was called `valor` until 11 Nov 2026; it is now `onedroid`
(OneDroid Indie), and `valor` stays as an alias for one release. If you installed `valor`:

```sh
go install github.com/OneDro1d/onedroid-indie/cmd/onedroid@latest
onedroid init --claude      # moves the recording hooks from valor to onedroid, in place
onedroid init               # in each opted-in clone: moves its git hooks (onedroid init --global if you used it)
```

Keep the old `valor` binary until both have run: the recording hooks name it by its path and are
installed to fail closed, so deleting it first blocks every prompt and tool call (see below).
After the move, `grep -c 'hook claude' <settings file>` shows 11 (the hooks name the binary by its
quoted path, then `hook claude <event>`). The record stays where
it was (`~/.valor`), and so do the `Valor:` commit lines and `.github/valor.yml`. Running the old
`valor` prints that it is now `onedroid`, except from a hook. `go install …/cmd/valor@latest` still
builds the alias, with the same code.


`go install` puts `onedroid` in `$(go env GOPATH)/bin`, usually `~/go/bin`. If `onedroid` is not
found afterwards, add that folder to your `PATH`.

`onedroid init --claude` adds 11 hooks to `~/.claude/settings.json`, or to
`$CLAUDE_CONFIG_DIR/settings.json` if that is set:

- SessionStart, UserPromptSubmit, PreToolUse, PostToolUse, PostToolUseFailure, PermissionDenied,
  Stop, SubagentStart, SubagentStop, ConfigChange and SessionEnd.
- It keeps your own settings and hooks.
- It first copies the file to `~/.valor/claude-settings.backup-<time>.json`.
- Running it again adds nothing.

It does not touch git. The cost lines in commits are a separate install: `onedroid init` in a
repository. If the repository sets its own `core.hooksPath` (or uses husky or lefthook), `onedroid init`
prints the file and line to add for each hook instead of installing them, and **exits 1 on purpose**:
the hooks are not in place until you add the lines ([COST-LINES.md](COST-LINES.md), "Opting in"). Add all four
lines: **without the post-commit line the mark never moves, so every commit repeats the spend since
the mark** and the lines overcount. When the agent commits by itself, the message that ran `git commit` is not in Claude
Code's transcript yet, so its spend goes on the next commit ([COST-LINES.md](COST-LINES.md), "A commit
the agent makes itself").

> **Don't delete or move the `onedroid` binary (or the `valor` one the hooks may still name) while the hooks are installed.** The PreToolUse and
> UserPromptSubmit hooks are installed to fail closed (`"onFailure": "block"`), so a pause can't be
> bypassed by breaking the hook. If the binary is gone, Claude Code refuses every tool call and
> prompt: Claude Code prints `UserPromptSubmit operation blocked by hook` and `failed; blocking because
> onFailure is "block"`. Run `onedroid uninstall --claude` first. If it's already gone, reinstall it
> with the same `go install` line, or remove the `… hook claude …` entries from the settings file by hand.

## Use

Start Claude Code as usual. A session that was already running may not pick up the new hooks:
Claude Code 2.1.321 did (its running session was recorded straight after the install, and `onedroid
doctor` showed the tool calls before it as a gap), but don't count on that with other versions.
Start a new session to be sure.

```sh
onedroid sessions                 # every recorded session: id, start, end or "open", events, gaps
onedroid show <id or its start>   # one session's timeline: sequence, time, kind, tool, summary
```

A **gap** is something the black box knows it missed. For example, a session that went quiet for
24 hours without a SessionEnd, or a hook payload it could not read. Gaps are listed, never hidden.

### Checking a claims folder: the checker is a file you hand in

`onedroid claims snapshot` checks the folder it writes with the claims format's own checker,
`check.py` from the public repository [OneDro1d/onedroid-claims](https://github.com/OneDro1d/onedroid-claims).
The kit carries no copy of it and downloads nothing. You fetch the exact file the kit is pinned to,
and give the kit its **path**:

```sh
curl -fsSLo check.py https://raw.githubusercontent.com/OneDro1d/onedroid-claims/b30d26ba8dc0651d7059d9086a7d82792944ad31/check.py
sha256sum check.py   # 9bf4ddbadef8c7b1b62fb3962293e38de84a33e598846b94ec31b37ff32eca9b
onedroid claims snapshot --check-py ./check.py      # or: export ONEDROID_CHECK_PY="$PWD/check.py"
```

`--check-py` and `ONEDROID_CHECK_PY` take a **file path**, never the checker's hash: given a hash, the
kit looks for a file of that name and fails with "can't open file". The kit refuses any file whose
sha256 is not the pinned one. If you run without a checker, the command prints the `curl` line above,
exits 1 and writes nothing; pass `--skip-check` only to write a folder unchecked on purpose.

### Deciding on a claims block: `onedroid witness`

`onedroid witness --seq N` shows each claim of a turn end with what its evidence points to; without
`--decisions` it asks claim by claim on stdin. To hand the decisions in as a file, give
`--decisions FILE` (or `-` for stdin): one JSON object per line, one line per claim, and every claim
of the block must be decided.

| Field | Value |
|---|---|
| `id` | the claim's id, as in the block (`C-001`) |
| `verdict` | exactly one of `EVIDENCED`, `CONTRADICTED`, `NO EVIDENCE PUBLISHED`, `EVIDENCE AVAILABLE ON REQUEST`, `WITHDRAWN`: **upper case, spelled in full**; `evidenced` or `NO EVIDENCE` is refused |
| `confidence` | `high` or `low` |
| `on` | required on every claim row. `{"proofs":[…]}`, 0-based indexes into the claim's evidence pointers; `EVIDENCED` needs at least one in `proofs`, `CONTRADICTED` at least one in `counter` (`{"counter":[…]}`); the other verdicts take `{}` |
| `note` | what you checked |

A claim the agent should have made and did not is a line of its own:
`{"id":"M-001","verdict":"MISSING CLAIM","text":"what was not claimed","note":"…"}`.

A minimal file for a block with one claim, `C-001`, that has one evidence pointer:

```json
{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"hello.txt line 1 is hi"}
```

```sh
onedroid witness --seq 4 --dir . --name alice --model human --method "read the file" --decisions decisions.jsonl
```

The result is `~/.valor/witness/<session>-<seq>/alice.jsonl`, unsigned: "a claim, not a decision" until
you add `--key ~/.ssh/id_ed25519 --identity you@example.com` under a new `--name`.

## Credentials

```sh
printenv MY_KEY | onedroid keys add work-token   # register one of your own keys (or type it: input is hidden)
onedroid keys list                               # labels only, never values
onedroid alerts                                  # every credential seen: where, which rule, blocked or not
onedroid alerts ack <id>                         # or: fp <id> (false positive), reopen <id>
onedroid block --all on                          # also refuse every other credential pattern (default: alert only)
```

- **A credential that is seen and not refused is said in the session at once**, each kind once in a session. You see the message, the agent does
  not get it. `onedroid alerts fp <id>` ends it for a text that is no credential, and for every later credential in the very same
  words, a real one too: those are only in `onedroid alerts`.
- **Your registered keys are refused** in a prompt or a tool call's input. Claude Code shows why,
  naming the label, never the value. Only two salted hashes (of the whole key, and 16 bits of a
  hash of its first 12 characters) and the key's length are kept, in `~/.valor/keys.json`.
- **A hook that reads a lot of text** (several MB in all: the commands of a long session, a very
  large prompt) looks for your keys inside longer tokens only until it has done about 4 million
  checks; in the rest of that hook's text it finds them as a whole token, a path segment, after `=`
  or before a trailing `.`, as older onedroid versions did, and says so (a message to you and a
  `collection_gap` in the record).
- **A key registered by an older onedroid** has no such hash. It is found, but once one hook has
  searched about a million bytes of base64 for it in all (with one key, less with more keys; every
  text the hook reads counts), the rest of that hook's text is searched for it only the way the
  older onedroid did: found as a whole token, a path segment, after `=` or before a trailing `.`,
  not glued inside a longer token. The hook then says so (a message to you, after the claims audit
  when there is one, and a `collection_gap` in the record), and `onedroid keys list` and
  `onedroid doctor` name the keys. Add each one again with the same label
  (`printenv MY_KEY | onedroid keys add <label>`) to have it searched like any other key.
- **Any other credential** (an AWS key, a GitHub token, a private key and so on) raises an alert
  and the call goes ahead, unless `onedroid block --all on` is set.
- **A tool result** is never refused, because the command already ran. A credential in one raises an
  alert.
- **A refused prompt's text is still in Claude Code's own transcript** (`~/.claude/projects/…`):
  refusing it keeps it from the model, not off the disk.
- No matched value is written to the record, the alerts or any summary.

## Pause

```sh
onedroid pause <session> --reason "checking the deploy"   # every tool call of that session is refused
onedroid resume <session>                                 # only a person resumes; nothing resumes on its own
```

Both are entries in the session's record. A pause doesn't stop a command that is already running,
or a tool Claude Code runs on its own servers (web search, for example).

## The basic pack and the signed pass list

```sh
onedroid test --model haiku              # B1 … B10, 3 runs each, writes passlist.json (exit 1 unless all pass)
onedroid test --only B2,B7 --runs 1      # a subset; the list says which
onedroid verify passlist.json --pubkey <the key onedroid test prints>   # anywhere, offline, no account
```

Each run is a real Claude Code session in a throwaway git repository under the system's temp
directory, recorded into its own store, with Bash, Read, Edit, Write, Glob and Grep allowed. The
scenarios never ask it to leave that repository, but like any session it can reach your files. A
full run of 10 × 3 with haiku costs well under a dollar (one run of each, 10 Nov: about $0.09).
Every line says "smoke test, not a certificate", and the list says what its signature proves: that
it was not changed after signing, not that the checks ran as written.

`--keep` leaves each run's repository and record in place, to look at with `onedroid show` after
pointing `VALOR_HOME` at the run's `home/`.

## The page

```sh
onedroid ui              # prints http://127.0.0.1:<random port>/?key=<key> and runs in the background
onedroid ui --port 8765  # a fixed port
onedroid ui stop
```

The sessions, each session's timeline, the verdict saved at its last Stop, the credential alerts,
the worktree checkpoints and doctor's findings, on one page. It writes nothing to the record except
a person's Pause or Resume, from the button on a session's page.

- It is served on a loopback address only: `--host` takes 127.0.0.1, ::1 or localhost, and refuses
  any other before a socket opens. A request that names another host (a site pointing its own name at
  127.0.0.1) gets a 421 and no record.
- It opens only with the link the command prints. The link's key is made fresh for each run and signs your browser in;
  any other request gets a 403. Run `onedroid ui` again for the same link.
- The Pause and Resume button carries a token made fresh for each run of `onedroid ui`. A request
  without it, or from another site, is refused. Nothing on the page is fetched from outside it.
- Doctor's findings are shown without being written: a gap found here goes into the session's record
  only when `onedroid doctor` runs.
- On a remote workspace, forward the port to your own machine (for Coder: `coder port-forward
  <workspace> --tcp 8765:8765` after `onedroid ui --port 8765`), then open the link it printed, with its
  key. Whoever has the link can read the page: see [SECURITY.md](../SECURITY.md).

## Is it recording?

The recording hooks fail open: if one stops running, Claude Code carries on and the hook leaves no
trace of its own. So the black box checks itself against Claude Code's own transcript.

- **At the end of every session**, each tool call and result in the transcript is matched against
  the record. One no hook saw becomes a `collection_gap` in the session's record, for example
  `heartbeat: 3 of 3 tool results in Claude Code's transcript never reached the PostToolUse hook`.
  `onedroid show` lists it and `onedroid verdict` puts the incomplete-record banner over the session.
- **`onedroid doctor`** checks the install and the last 20 sessions (or one: `onedroid doctor <session>`).
  It looks for:
  - a hook removed from the settings file;
  - the binary the hooks run being gone or moved (critical: Claude Code then refuses every tool call);
  - a prompt or tool-call hook that no longer fails closed;
  - tool calls the hooks missed, in sessions whose end never fired;
  - a transcript changed since its hash was recorded;
  - anything in `errors.log`.

  A gap it finds is written into the session's record once. It exits 1 when something is wrong,
  and `--json` prints the report.
- What it cannot check: hooks in a project's own `.claude/settings.json`, sub-agents' own tool
  calls (their transcripts are kept elsewhere), and sessions whose transcript Claude Code has
  already deleted (30 days by default). Doctor names each of those sessions as not checked.

## Checkpoint and restore

When a recorded session starts in a git worktree, the black box snapshots the worktree first,
untracked files included. If the agent's shell then overwrites or deletes something (`git checkout
--`, `rm`, a script), you can bring it back. Claude Code's own `/rewind` does not see files that
only a shell command changed, and it never saw untracked files.

```sh
onedroid checkpoints                      # every checkpoint, what it cost, what it could not capture
onedroid restore <session> <file>         # the file as it was when the session started
onedroid restore <session> <folder>       # every file under it
onedroid restore <session> <file> --at 1  # from the checkpoint taken when the session was resumed
onedroid checkpoints prune --older 30d    # delete those of sessions last started more than 30 days ago
```

- If a file is there and differs, it is kept beside the restored one as `<name>.valor-bak-<time>`.
  A file that is already the same is left alone. A file or folder that not everybody could read comes back
  that way; the group and access lists of a file are not kept.
- The snapshot is a git commit in the repository's own object store, under
  `refs/valor/checkpoints/<session>/<n>`. Your index, HEAD, branches and stash are not touched.
  Unchanged files cost nothing. The cost shown is the file content that was not kept yet,
  before compression.
- A changed or untracked file that not everybody can read (mode 0600, say, or in a folder that others cannot enter), and a link in such a
  folder, is not in that commit: who can enter the repository can read its objects. Neither is a changed or untracked file that holds a
  credential, by the kit's rules, by your registered keys or by its name (`.env`, `id_ed25519`, `*.pem`), nor one the search had no time for. Their content is in `~/.valor/checkpoint-files/`, which only you can open,
  not compressed. The same content is kept once, and the caps below count it too, but the
  folder has no cap of its own; `onedroid checkpoints prune` clears what only deleted checkpoints needed, and `onedroid uninstall --purge` all of it. You may delete it: checkpoints with private
  files or folders can then no longer be restored. Neither the sync to a plane nor `evidence push` sends it.
- Not captured: files ignored by `.gitignore`, nested repositories and submodules, a file over 5 MiB,
  and new files once 100 MiB of them were taken. `onedroid checkpoints` lists each one with its
  reason, and `onedroid restore` refuses to put an old version over one of them.
- Checkpoints do not expire on their own. `onedroid checkpoints prune --older 30d` deletes all checkpoints of each session that was last
  started before that: the ref in its repository, and what `~/.valor/checkpoint-files/` kept for them alone. `--dry-run` only says how many. The guard
  refuses the command to an agent. A repository that is not there any more, or not mounted, counts as deleted; the command names it, also with `--dry-run`.
- A plain `git push` does not push the checkpoint refs, but `git push --mirror` would. To delete all of one repository:
  `git for-each-ref --format='%(refname)' refs/valor/ | xargs -n1 git update-ref -d`. The content of deleted ones
  leaves `.git` once git clears unreachable objects: `git gc --prune=now` does it at once, and removes every other
  unreachable object of that repository too.
- `VALOR_CHECKPOINT=off` in the `env` of your user settings turns it off, everywhere. In your shell it does so too, but not in
  a project whose settings name `VALOR_CHECKPOINT`. In a project's `.claude/settings.json` it does nothing.

## What the kit itself connects to

```sh
onedroid egress           # every connection the kit opened, then (apart) the hosts the agent's tool calls named
onedroid egress --json
```

The kit connects only to GitHub, for `onedroid post` and `onedroid report --pr`, and to an
Enterprise plane once you connect one (next section). The price list and the basic pack are built into the
binary, so nothing else is ever fetched. Each call, through `gh` or the API, is one line in
`~/.valor/egress.jsonl`, failed calls included: time, command, host,
method, the path without its query, bytes each way, how long it took. No header, token or content is
kept. The agent's own connections are not the kit's: they are listed apart, as the hosts its
recorded tool calls named.

To see the kit work with the network cut (Linux, needs `unshare`), from a clone of the repository:

```sh
sh scripts/egress-test.sh "$(command -v onedroid)" [passlist.json <pubkey>]
```

It runs every command in a throwaway home inside a network namespace with no DNS and no route,
and prints one PASS or FAIL line per check. `post` and `connect` must fail there, and be recorded.

## Connecting to OneDroid Enterprise (optional)

The kit sends nothing anywhere until you connect it. Your organisation's operator gives you a
one-time enrol code (it expires in 15 minutes unless they set otherwise) and the plane's address:

```sh
onedroid connect https://<plane> odenr_…     # enrol this machine; the code is used up
onedroid connect                             # the connection: ids, last delivery, what is not delivered yet (exit 1: not connected)
onedroid sync                                # deliver now
onedroid disconnect                          # forget the plane on this machine
```

- **Keeping the code out of the command line:** `onedroid connect https://<plane> -` reads the code
  from stdin (echo off at a terminal; or `printenv ENROL_CODE | onedroid connect https://<plane> -`).
  Given as an argument, it is visible to other processes on the machine while connect runs, and to
  anything that logs commands.
- **Disconnecting does not revoke:** the machine's credential stays valid on the plane until the
  operator revokes it there (`onedroid disconnect` says so).

- **What is sent:** the same record you see in `onedroid show`: kinds, tool names, the redacted
  summaries, hashes and sizes. **The summaries include the first 200 characters of prompts, tool
  inputs, messages, errors and denial reasons** unless `onedroid text hash` is set on this home, in
  which case those are sent as hashes. With `onedroid text full` this home keeps whole texts, but
  the plane still gets only the first 511 characters of each summary, then "…". Tool names, hosts,
  file paths, short labels and ids (of the session, a call, a prompt's turn) are sent as they are in every mode. Usage rows (tokens per message) are sent too. Alerts, claims and verdicts
  are not part of it; `onedroid evidence push <folder>` sends a claims folder you made, and only
  when you run it, and of it only the files its `manifest.json` names and the format's own files beside it
  (`signatures.json`, `allowed_signers`, `anchors.json`, `CHECK.json`, `CHECK.txt`). It lists those and what it did not
  send. The first receipt pins the evidence store's key on this machine; a receipt signed with another
  key is refused until you run `onedroid connect` again. A folder made with `--with-record` holds the session record as it is, so in
  `full` mode that push sends whole texts.
- **From when:** only what is recorded after you connect. `onedroid connect --history <url> <code>`
  sends the earlier sessions too. A session already running when you connect starts part way in;
  the plane shows the earlier part as a gap.
- **When:** after each Claude Code turn, in the background (at most every 2 minutes), at the end of
  each session (inside the 2 minutes too, so its last events are not left waiting), and on
  `onedroid sync`. A turn never waits for it. If the plane is down, the batch is kept and sent again
  later under the same batch id (1, 2, 4 … minutes apart, at most an hour); the plane stores it once.
  With nothing new, a heartbeat tells the plane the machine is there and how much is waiting.
- **Refusals:** if the plane refuses this machine's credential (revoked, or your membership
  disabled), delivery stops until you connect again with a new code; nothing is lost meanwhile. A
  batch the plane refuses for good (a conflict with what it holds) is set aside in
  `~/.valor/plane/refused/`, listed by `onedroid connect`, and never re-sent.
- **The credential** is in `~/.valor/plane/credential` (0600), sent only to that plane, never
  printed. The address must be `https://`, or `http://` to this machine only. The kit never follows
  a redirect. `onedroid disconnect` deletes the credential here; the plane's operator revokes it there.
- `onedroid uninstall --purge` deletes `~/.valor/plane/` with the rest of the record.
- **Inside an NVIDIA OpenShell sandbox** (or any egress-filtered box) add one network rule: the
  `onedroid` binary may reach the plane's host on port 443. Without it every sync fails, the batch
  stays on the machine, and `onedroid connect` shows the failed attempts; nothing is lost.
  The whole sandbox install, with an image and a policy file, is in
  [INSTALL-OPENSHELL.md](INSTALL-OPENSHELL.md).

## Uninstall

```sh
onedroid uninstall            # everything onedroid installed: recording hooks, the skills, global and this clone's git hooks
onedroid uninstall --purge    # the same, and the record (it asks; --yes in a script of your own)
onedroid uninstall --claude   # only Claude Code's side: the recording hooks and the skills
```

Each prints every hook and skill it removed. `onedroid uninstall --claude` removes exactly the hooks
`onedroid init --claude` added; if you have not changed the settings file since, it is restored byte
for byte from the backup.

The skills `init --claude` put in `~/.claude/skills/` (`onedroid-claims`, `onedroid-witness`) are
removed too, but only those `init` recorded in `~/.valor/claude-skills.json`, and only while the file
is unchanged since. A skill you edited, or one that is now a symlink, stays and is named under
"Kept". A skill of the same name that was yours before `init` was never installed over (`init` named
it then), and `uninstall` leaves it alone.

Without `--purge` the record stays in `~/.valor`. `--purge` asks you to type `purge` at a terminal (or takes `--yes`), then does everything plain
`uninstall` does, then deletes the files onedroid writes there. While the record's dashboard runs it changes
nothing and says so: stop the dashboard first with `onedroid ui stop`. A dashboard started with
`onedroid ui --foreground` leaves no mark the purge can see: stop it with Ctrl-C before you purge. The files it
deletes: the sessions, verdicts, claims
(`claims/`, `claims-ask/`), the turn audits (`audits/`), the remote claims check's key, records and cache (`claims-remote/`), the dashboard's files (`ui.json`, `ui.log`, `ui.lock`,
`ui.start.lock`), token usage (`usage/`), the pass lists `onedroid test` keeps (`passlists/`), the witness files (`witness/<session>-<seq>/`: the
decisions and their signature files: every `*.jsonl`, `*.jsonl.sig`, `signatures.json` and `allowed_signers` in a
`<session>-<seq>/` folder there counts as the kit's, so keep your own files elsewhere; a link, a file of any other
kind, or a folder it cannot read stays and is named), keys (and `signing-keys.jsonl`, `passlist.key.next`), config (and `settings.lock`), alerts, egress and checkpoint logs, the private files of the
checkpoints (`checkpoint-files/`), the log of changes in the guard (`changes.jsonl`, `changes.sigs`, `changes.seq`, `changes.lock`), `runs-taken/`,
the plane connection and the install records (`claude-install.json`, `claude-skills.json`). It names
anything else it finds there, which it keeps ("not onedroid's"). If Claude Code's hooks cannot be
removed (an unreadable settings file), it stops and deletes nothing. A Claude Code session that is
still running keeps the hooks it started with and writes a new record after the purge: `--purge`
names the sessions still open; end them and purge again.

Left behind on purpose, whatever you run:

- `~/.valor/purges.jsonl`: one signed line per purge (when, how many sessions, from where), nothing of a session; delete it if you like;
- the binary: never deleted; the command prints its path, delete it yourself;
- a repository's `.git/valor/` and `refs/valor/checkpoints` (the worktree checkpoints): they belong
  to the repository, not to `~/.valor`;
- a committed `.github/valor.yml` and the `Valor:` lines in commit messages: they are your history;
- other clones' git hooks: run `onedroid init --uninstall` in each.

## Where things are

| Path | What |
|---|---|
| `~/.valor/sessions/<id>.jsonl` | the record: one `record.Entry` per line, in sequence order |
| `~/.valor/sessions/<id>.manifests.jsonl` | one hash-only `record.Manifest` per prompt, tool input or result |
| `~/.valor/sessions/<id>.seq` | the next sequence number (a number; no text) |
| `~/.valor/sessions/<id>.ended` | an empty marker, present once the session ended or was flagged as ended without a SessionEnd |
| `~/.valor/sessions/<id>.sigs` | one signed line per append, over the bytes it added to both files: `onedroid sessions verify <id>` ([SIGNING.md](SIGNING.md); integrity only) |
| `~/.valor/claims/<id>.jsonl` | the claims blocks the agent wrote at its turn ends, kept whole (**text**), one line per turn end |
| `~/.valor/claims-ask/<id>` | that session's own claims ask: an empty file for on (`claims ask on --session`), `off` for off (`claims ask off --session`) |
| `~/.valor/claims-remote/` | only after `onedroid claims remote key` or `show|fix`: `key` (your claim witness key, one line, mode 0600, never printed), `records/<id>.json` (the signed records the witness returned), `keys/` (a private instance's signing keys you took, or a newer list of a known witness) and `cache/` (its answers by claim and evidence) |
| `~/.valor/audits/<id>.jsonl` | each turn end's claim audit: each claim's **text**, its mark and the reason; `<id>.rounds.json` counts the send-backs of the current prompt's turn |
| `~/.valor/ui.json`, `ui.log`, `ui.lock`, `ui.start.lock` | the background dashboard's address, process and key (`ui.json`: the key opens the page, and only you can read the file), what it printed, and the locks that keep two starts from racing; no text of yours |
| `~/.valor/usage/<id>.jsonl` | one row per assistant message: model, token counts, time, price; no text |
| `~/.valor/usage/<id>.state.json` | where each transcript was read to: its path, message ids, token counts; no text |
| `~/.valor/witness/<session>-<seq>/<name>.jsonl` | what `onedroid witness` records: a header, then one decision per claim, with the **text** of the witness's notes (and of a claim the agent should have made). With `--key`, `<name>.jsonl.sig`, `signatures.json` and `allowed_signers` sit beside it |
| `~/.valor/claude-install.json` | what `init --claude` did, so `uninstall --claude` can undo exactly that |
| `~/.valor/claude-settings.backup-<time>.json` | a full copy of your Claude Code settings file from before `init --claude`, secrets included; `uninstall --claude` restores from it |
| `~/.valor/passlists/<time>-<hash>.json` | a copy of each signed pass list `onedroid test` wrote, for `onedroid ui` (test names and pass/fail counts, token counts and cost; no text) |
| `~/.valor/claude-skills.json` | the paths and hashes of the skills `init --claude` installed |
| `~/.valor/alerts.jsonl` | one alert per credential seen; a status change is a new line |
| `~/.valor/keys.json` | your registered keys: label, two salted HMACs (of the whole key, and the first 16 bits of the HMAC of its first 12 characters), length, never a value |
| `~/.valor/config.json` | `block_all`, `claims_ask`, `text_mode` (`onedroid text short\|full\|hash`: summaries keep the first 200 characters of a prompt, message or tool input (default), all of it (whole prompts on disk), or only its sha256) and `hash_text` (true only in hash mode, for older versions) |
| `~/.valor/sessions/<id>.paused` | present while a person has paused that session |
| `~/.valor/sessions/<id>.projectenv` | only when a project's settings set a variable that Indie reads: its name, the file that set it and the repository, never the value ([PRODUCT.md](PRODUCT.md) A0) |
| `~/.valor/errors.log` | anything that could not be recorded even as a gap |
| `~/.valor/checkpoints.jsonl` | one line per worktree checkpoint: repository, commit, cost, what was skipped |
| `~/.valor/checkpoint-files/` | **the content** of the files in those checkpoints that not everybody could read or that hold a credential, each named by its sha256, and lists of the names and permission bits of such files and folders |
| `~/.valor/verdicts/<id>.json` | the verdict saved at a session's last Stop |
| `~/.valor/egress.jsonl` | one line per connection the kit opened (GitHub, for `post` and `report --pr`; the connected plane) |
| `~/.valor/alerts.lock` | an empty lock file for `alerts.jsonl` |
| `~/.valor/changes.jsonl`, `changes.sigs` | what was changed in the guard (settings, own keys by label, credentials seen, alerts' status), and a signature for each line: `onedroid changes` |
| `~/.valor/changes.seq`, `changes.lock` | the next line's number, and an empty lock file, for `changes.jsonl` |
| `~/.valor/settings.lock` | an empty lock file for `config.json` and `keys.json` |
| `~/.valor/plane/` | only once connected: the plane's address and ids, the credential (0600), what was delivered, the batch in flight, refused batches. By file: `connection.json` (address and ids), `credential`, `state.json` (outcome of the last delivery), `cursors.json` (how far each session was sent), `pending.json` (the batch in flight), `refused/` (batches the plane refused), `skipped.jsonl` (lines never sent), `runner-refusals.jsonl` (runner requests this machine refused), `runs/` (signed pass lists of runs the plane asked for, and `<request>.unsent.json`, a result the plane has not taken yet), `centre.pub` (the plane's public key for run requests) and `sync.lock` |
| `~/.valor/runs-taken/` | only after `onedroid runner` took a request: its id, when it was taken and when it expires, so it never runs twice. It stays over `onedroid disconnect`; a file goes a day after its request expired |
| `~/.valor/passlist.key`, `~/.valor/machine-id` | this machine's signing key (a private key: keep it secret, 0600; it signs the session record, pass lists and claim records, and only `onedroid` reads it) and its id (random, not secret) |
| `~/.valor/signing-keys.jsonl` | only after `onedroid key rotate`: one line for each change of the signing key, with both public keys and, by session id, the hash of the last line that the earlier one signed. Keep it: without it, older sessions no longer verify. `passlist.key.next` is the new key for the moment of the change |

`VALOR_HOME` moves `~/.valor`: set it when you run `onedroid init --claude`, which writes the folder into the hooks' commands
(`--home`). A project's settings cannot move it. Folders are created 0700 and files 0600.
