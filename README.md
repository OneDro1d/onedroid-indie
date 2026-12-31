# OneDroid Indie

OneDroid Indie verifies what a Claude Code agent claims about its own work, such as "all tests pass", against evidence:
the signed record that its hooks keep of the session. Claims that the record disproves or does not prove go back to the
agent to fix before the turn ends, at most twice per prompt. It checks the claims the agent hands over and the sentences
of its reply that it can read, not everything the agent says.

OneDroid Indie is the free, open-source (Apache-2.0) edition of OneDroid, for testing agentic
systems. It is one binary, `onedroid`, for developers and small teams who use Claude Code and want
to know what their agents did, what that cost, and whether the work they claimed holds up. It
records every Claude Code session on your machine and signs that record ([what that shows](docs/SIGNING.md#what-it-proves-and-what-it-does-not)); it writes the
AI token cost of each ticket into your commit messages (opt-in per repository); and it turns an
agent's claims and test runs into evidence a person can check. It checks the claims the agent hands
over at the turn end; `onedroid init --claude` has it asked for them at every turn that changed
something (`onedroid claims ask off` stops that, `off --session` for one session, see the quick start). Everything runs locally: nothing leaves your machine unless you
run a command that sends it, or turn on the optional claim witness check, which sends each claim
with the files and command outputs it cites to the witness.

What it does, claim by claim, with the command to check each one: [docs/PRODUCT.md](docs/PRODUCT.md).
Twelve questions to ask before you install it, each answered with where to check:
[docs/QUESTIONS.md](docs/QUESTIONS.md).

![A terminal replay. go test exits 1, the agent says "Done: all tests pass.", and OneDroid Indie marks that sentence disproven, names the failed run and sends the turn back. The agent corrects the code, go test exits 0, and its new "All tests pass." is marked proven.](docs/recording.svg)

This is a replay: the agent's messages are scripted, `go test` really ran, and every OneDroid line is what v0.6.34
printed. [Make it yourself](demo/README.md#the-recording-in-the-readme).

## Install

With Go 1.24 or newer:

<!-- install-check: go-install -->
```sh
go install github.com/OneDro1d/onedroid-indie/cmd/onedroid@latest
```

`go install` puts `onedroid` in `$(go env GOPATH)/bin`, usually `~/go/bin`: add it to your `PATH` if needed.

With Homebrew (macOS, Linux):

<!-- install-check: brew-cask -->
```sh
brew install --cask OneDro1d/tap/onedroid
```

On macOS, the cask removes the quarantine flag (`com.apple.quarantine`) from the two programs it installs, `onedroid`
and `valor`: they are not notarised by Apple, so Gatekeeper would otherwise block their first run. Homebrew checks the
download against the sha256 in [the cask](https://github.com/OneDro1d/homebrew-tap/blob/main/Casks/onedroid.rb). That
shows it is the file we published, not that Apple checked it.

Linux and macOS. Native Windows is not supported yet (many tests still fail there); on Windows,
use WSL and the Linux build.

Or download an archive from [GitHub Releases](https://github.com/OneDro1d/onedroid-indie/releases)
and check it. Every release has a `checksums.txt` and a GitHub artifact attestation, so

```sh
gh attestation verify <file> --repo OneDro1d/onedroid-indie
```

proves the file was built by this repository's release workflow. The full steps for each method (download
the right archive, check it, put `onedroid` on your `PATH`, Go and Homebrew prerequisites on Linux, WSL) are in
[docs/PRODUCT.md](docs/PRODUCT.md#a00-indie-installs-on-linux-and-macos-with-go-install-homebrew-or-a-checked-release-archive-on-windows-it-runs-in-wsl),
and a workflow runs them on every release. Then `onedroid version`.

## See it work first: `onedroid demo`

```sh
onedroid demo
```

It replays three scenarios in a new folder of their own: an agent that says the tests pass
when they failed, a credential in a prompt and a tool call, and the token cost of two commits. You see the
caught sentence with Indie's answer, then PASS or FAIL for each scenario. No Claude Code login is needed, no tokens are
spent and your own setup is not touched. It needs `sh` and `git`. The folder is kept, and the last line printed removes it.
In a release without this command, run `sh demo/run-all.sh` from a clone of this repository. See
[demo/README.md](demo/README.md), which also shows how to try the same with a real session. To show
it to others in a real Claude Code session, scene by scene with the exact prompts:
[docs/WALKTHROUGH.md](docs/WALKTHROUGH.md).

## Quick start: record your Claude Code sessions

```sh
onedroid init --claude                # the recording hooks, and the agent's claims checked at every turn end
onedroid ui                           # one link to the dashboard; it runs in the background and refreshes itself
# start a new Claude Code session and work as usual
```

That is the whole day-to-day loop: you work in Claude Code, and keep the dashboard open beside it.
`onedroid init --claude --details` says at length what is installed and what is kept.

Setting it up for a team on one shared repository (what each developer runs, what the repository commits, the
optional private claim witness, removal): [Set up Indie for a team's repository](docs/PRODUCT.md#set-up-indie-for-a-teams-repository).

- **At the end of every turn that changed something**, the agent hands over its claims about it (a folded
  `onedroid claims submit` call of a file it Wrote, so its reply stays readable) and Indie checks each claim against the
  session record. You see one line per claim at the end of the turn: 🟢 proven, 🔴 disproven, 🟠 unproven,
  ⚪ not checkable, with the reason and a link to the session's page.
- **A 🔴 or 🟠 claim goes back to the agent** before you see the turn end: it reruns what proves it,
  corrects the claim or withdraws it, by itself, at most twice per prompt. Claims nobody can check (an
  absence, a judgement, a test result in CI) are shown, never sent back. An unproven sentence of the reply beside
  submitted claims that are clean, one of them proven, is only shown too, unless it says that tests pass after a failed run, or that a command went well which never ran.
  `onedroid claims fix off` only reports.
- **A 🔴 on a sentence of the reply can be a false alarm.** The common cause: the sentence is about another run than the last
  one, or it only mentions a command. Read the reason before you call the sentence untrue.
- **Optionally, the OneDroid claim witness** (experimental, off by default; `onedroid claims remote`): with your key
  (made at https://evidence.onedroid.ai/account/api-keys) and your consent, each claim of the block, with the files and outputs it cites, goes to the witness at the turn
  end, which answers SUPPORTED, NOT_SUPPORTED or CANNOT_WITNESS (for a quote or a test log it says only what that output holds, not that the claim is true). `show` prints its answers beside Indie's marks;
  `fix` also sends a claim it does not support back to the agent. A claim about a test run with a readable log costs
  1 credit (no AI model); any other claim goes through OpenRouter to AI models the witness selects and costs 1 credit
  plus each model run's listed price ([price list](https://evidence.onedroid.ai/api/witness/price)). Optionally,
  `onedroid claims remote agent-key init` makes the agent's own Ed25519 key; once you add its public line in your
  account, each claim is signed with it, so a record names the agent, not only your account.
- **The dashboard** (`onedroid ui`; run it again for the same link, `onedroid ui stop` to stop it) shows
  your sessions with their last turn's marks, each turn's claims, the credential alerts, and the token
  cost per day, session, repo and commit.

```sh
onedroid sessions           # the same from the terminal: every recorded session
onedroid show <session>     # one session's timeline
onedroid verdict <session> [--seq N]   # what the agent said against what it did (the last reply, or turn N's)
onedroid doctor             # is it recording? exit 1 when something is wrong
onedroid scope check --scope scope.json --session <session>   # every host and MCP tool it named, against an approved scope
```

The page is read-only (its one write is the Pause button) and answers only on a loopback address.
**Costs** shows the token burn at list price per UTC day and per session (from the recorded
sessions' transcripts: estimates), and per repo and per commit (from the commits' `Valor:` lines,
for the repository you start `onedroid ui` in, or each `--repo PATH`). **Tests** lists your signed
pass lists from `onedroid test` (per scenario pass, fail or harness error, k of N, and whether the
signature verifies) and the run records the runner keeps.

**With `onedroid init --claude --no-claims-ask`, claims are not asked for.** Recording needs nothing more, but nothing makes the agent
hand over claims: it may on its own (the installed claims skill suggests it), or not; what it hands over is
still checked at the turn end.
A session without one leaves `onedroid claims` and `onedroid witness` nothing to show: `onedroid
witness` then exits 1 with "holds no kept claims block" and says how to turn claims on. To have the agent end a
turn that changed something with a claims block, run `onedroid claims ask on` (every session; or
`onedroid init --claude --claims-ask`, which also undoes an earlier off), or `onedroid claims ask on --session` inside one Claude
Code session. `onedroid claims ask off` turns it off again (`off --session`: for this session only). One thing still
asks: if you turned on the claim witness, a turn it will check is asked for claims, until `onedroid claims remote off`
(`off --session` if you turned the witness on for one session). A turn that made a release, a pull request, a deploy or a
document without claims can still end with the line `not witnessed: no claims`: it is for you, not the ask coming back.
A block the agent writes on its own is kept either way. A turn "changed something" when it edited a file, ran a Bash command that can change
a file (`ls`, `cat`, `grep`, `git log` and `git status` do not count), or called an MCP tool whose name
says it writes (`engram_update` counts; `slack_send_message` and `engram_search` do not).
`onedroid claims tools` shows the words and changes them.

> **Before you delete or move the binary, run `onedroid uninstall --claude`.** The prompt and
> tool-call hooks fail closed: with the binary gone, Claude Code refuses every prompt and tool
> call. See [SECURITY.md](SECURITY.md).

The full guide, with credentials, pause, checkpoints and the plane:
[docs/INSTALL-CODER.md](docs/INSTALL-CODER.md). In an NVIDIA OpenShell sandbox:
[docs/INSTALL-OPENSHELL.md](docs/INSTALL-OPENSHELL.md).

## What stays on your machine

- **Commit lines** (`onedroid init --opt-in`): token counts, model, ticket key and an id, in the
  commit message. Numbers only.
- **Session recorder** (`onedroid init --claude`) keeps, under `~/.valor/` (readable by your user
  only: files 0600, folders 0700):
  - `sessions/<session>.jsonl`: one line per Claude Code event, with its time, the tool's name, a
    SHA-256 hash and size of each prompt, tool input and tool result, and a one-line summary with
    secrets redacted. **The summary keeps text, as much as you choose** (`onedroid text`, per
    home, three modes). `short`, the default: the first 200 characters of each prompt,
    assistant message, error and permission-denial reason, and of the main field of each tool
    input (the command, file path, URL, pattern, query or description; with none of those, the
    input's key names). `full`: all of that text, not only the first 200 characters, so **whole
    prompts, which can contain anything you typed, are kept on disk** in this home (secrets are
    still redacted, wherever they sit in the text; a single text past 262,144 characters is cut).
    `hash`: only the SHA-256 of that text. It always keeps tool names, hosts named in tool inputs (in URLs, and the bare hosts and
    IPs a command points curl, wget, ssh, nc, nmap or dig at), settings file paths
    and Claude Code's short labels (start source, end reason, sub-agent type and id, the id of a prompt's turn). A tool result
    is kept as a hash and size.
  - Beside each `sessions/<session>.jsonl`, no text of its own: `<session>.manifests.jsonl` (one
    hash-only line per prompt, tool input or result: kind, size and SHA-256), `<session>.sigs` (one
    signed line per append: offsets and hashes, integrity only), `<session>.seq` (the next sequence
    number), `<session>.ended` (an empty marker once the session ended) and, while a person has
    paused the session, `<session>.paused`.
  - `alerts.jsonl`: when a prompt, tool input or **tool result** carries a credential, a short
    redacted excerpt around it.
  - `claims/` and `verdicts/`: the claims block the agent writes at the end of a turn, kept whole,
    and the verdict on it, which holds the agent's last message (up to 600 characters), commands
    and edited file paths taken from Claude Code's transcript, the working folder and the
    transcript's path. `claims/<session>.submitted` holds the rows a turn handed to `onedroid claims
    submit` until that turn ends.
  - `audits/`: `<session>.jsonl` holds each turn end's claim audit (each claim's text, mark and reason,
    as shown at the end of the turn and on the dashboard); `<session>.rounds.json` counts how often the
    current prompt's turn was sent back to fix its claims.
  - `claims-remote/`: only once you turn on the remote claims check (`onedroid claims remote`, experimental). `key`
    is your claim witness key, one line, mode 0600, never printed or logged; `records/<id>.json` the signed
    records the witness returned; `cache/` its answers by claim and evidence, so an identical check is not sent
    again. Nothing is sent, and none of it is written, while the check is off.
  - `runs-taken/`: one small file for each run request `onedroid runner` took from the plane (its id, when it was taken
    and when it expires), so no request runs twice. It stays over `onedroid disconnect`, and a file goes a day after its
    request expired. No text of yours.
  - `ui.json` and `ui.log`: the address, process and key of the dashboard `onedroid ui` runs in the
    background, and what it printed; `ui.lock` and `ui.start.lock` keep two starts from racing. No
    text of yours.
  - `usage/`: `<session>.jsonl` holds model, token counts, time and price per message, and the
    commit; `<session>.state.json` holds where each transcript was read to (the transcript's path,
    message ids and token counts). No text.
  - `passlists/`: a copy of each signed pass list `onedroid test` writes (scenario ids, pass or
    fail counts, token counts and cost; no text), so `onedroid ui` can list your test results
    whatever `--out` was.
  - `witness/<session>-<sequence>/<name>.jsonl` (made by `onedroid witness`): the decisions you or
    another witness record on a claims block, one line per claim. **It holds text the witness
    wrote**: a note per claim, and the text of a claim the agent should have made. With `--key`,
    `<name>.jsonl.sig`, `signatures.json` and `allowed_signers` sit beside it (a signature, hashes and
    the signer's public key). `claims-ask/<session>` is that session's own claims ask: an
    empty file for on, `off` for off.
  - `claude-skills.json`: the paths and hashes of the two skills `init --claude` installed, so
    uninstall removes only those. `claude-install.json`: what `init --claude` changed in Claude
    Code's settings, so `uninstall --claude` undoes exactly that. Neither holds your text.
  - `passlist.key` and `machine-id`: **`passlist.key` is a private signing key. Keep it secret**
    (it is made on first use, readable by your user only). It signs the session record, pass
    lists and claim records made on this machine, so whoever holds it can sign as this machine:
    never copy it into a repository, a chat or a shared backup. Only `onedroid` itself (your
    commands and its hooks) reads it, to sign, and the key is never sent anywhere. What you give to someone who checks your
    records is the public half (`onedroid key`), which `onedroid connect` also sends to the plane
    you name. `onedroid key rotate` replaces the key; `signing-keys.jsonl` then names the earlier public keys and, by session id, the hash of
    the last line each one signed (`passlist.key.next` is there only for the moment of the change).
    `machine-id` is a random id for this machine (`m-` and hex), not a secret.
  - `config.json`: your settings (`block_all`, `claims_ask`, `claims_fix_off`, `text_mode`, and `hash_text`, which an older version of `onedroid`
    reads; it is true only in hash mode). `keys.json`: the
    labels, lengths and salted hashes of the keys you registered with `onedroid keys add`, never
    a key's value.
  - `changes.jsonl`: what was changed in the guard, as `onedroid changes` lists it: each setting with its old and new value, the labels of
    your keys, the rule and place of each credential seen, never its text. `changes.sigs`: a signature for each line. `changes.seq` and
    `changes.lock`: the next line's number, and an empty lock file. `settings.lock`: one for `config.json` and `keys.json`.
  - `errors.log`: anything that could not be recorded even as a gap, as short messages.
    `egress.jsonl`: one line per connection `onedroid` opened (time, command, host), failed ones
    included. `alerts.lock`: an empty lock file for `alerts.jsonl`.
  - `plane/`, only once you ran `onedroid connect`: the plane's address and ids, **its credential
    for this machine** (`credential`, sent only to that plane), what was delivered, the batch in
    flight, batches the plane refused, lines never sent, the plane's public key and the signed
    pass lists of runs it asked for. `onedroid disconnect` stops the sending and
    `onedroid uninstall --purge` deletes the folder.
  - `purges.jsonl`: what `onedroid uninstall --purge` leaves: one signed line per purge (when, how many sessions, from where),
    nothing of a session. You may delete it.
  - `checkpoints.jsonl`: the folders and git directories of the snapshots below. `checkpoint-files/`: **the content** of the
    files in them that not everybody could read (a 0600 file with a key, say) or that hold a credential, unredacted, and the
    permission bits of such files and folders.
  - `claude-settings.backup-<time>.json`: **a full, unredacted copy of your Claude Code settings
    file** as it was before `onedroid init --claude` changed it, so uninstall can restore it. If
    that file holds secrets (an `env` block with a token, say), so does the copy. Delete it once you
    no longer need to restore; `onedroid uninstall --purge` deletes it.
  - In each repository you work in: at session start, a snapshot of the working tree, untracked
    files included, under `refs/valor/checkpoints/` in that repository's own `.git`, private files apart
    (above). `onedroid restore` uses both.
- **`onedroid text short|full|hash`** (per home; with no argument it prints the current mode)
  sets how much text summaries keep, from the next event on: `short` is the default (the first 200
  characters), `full` keeps all of the text (whole prompts on disk), `hash` replaces the text with
  its SHA-256 and drops alert excerpts. Events already recorded keep what they hold. No mode changes
  claims, verdicts, checkpoints, tool names, hosts, file paths or labels. `onedroid hash-text on|off`
  still works: it means `text hash` and `text short`. Syncing to a connected plane sends at most the
  first 511 characters of a summary in every mode. The one exception: a claims folder made with
  `--with-record` holds a copy of the session record as it is, so in `full` mode
  `onedroid evidence push <folder>` sends whole texts.
- **What leaves the machine:** nothing on its own, and there is no telemetry.
  - `git push` carries the commit lines.
  - `onedroid post` and `onedroid report --pr` call GitHub, through `gh`, or with `GH_TOKEN` /
    `GITHUB_TOKEN` when `gh` is not installed.
  - `onedroid audit` sends the page or file you name, and the claims found in it, to Claude Code's model and to the
    claim witness, once you agreed to it in a terminal.
  - `onedroid connect` enrols this machine with a plane you name. From then on, until
    `onedroid disconnect`, the session record (summaries included) and usage rows are sent there
    after each turn, as are `onedroid sync` and `onedroid evidence push`. `onedroid runner` takes
    work from that plane: see its help before you run it.

## What it does

### 1. Session recorder for Claude Code

Claude Code's hooks write one line per event (prompt, tool call, tool result, sub-agent, settings
change, session start and end) to a record under `~/.valor`, and every append is signed by a key
made for this home. A change made without that key shows, except an end that was cut off. The key is a file your own account can read and replace, so an agent that runs as you could sign too; `onedroid sessions verify --key` with the key you noted down earlier shows a replaced one. The claims, verdicts, audits and token counts kept beside the record are not signed.

```sh
onedroid sessions verify <session>      # every byte of the record signed, in one chain (integrity only)
onedroid verdict [session] [--seq N]    # what the agent did against what it said (last reply, or turn N's)
onedroid claims [session]               # the claims blocks the agent wrote at its turn ends
onedroid claims hash '<command>'        # (the agent's) sha256 of what that command printed, from the record
printenv MY_KEY | onedroid keys add work-token   # your own key: refused in prompts and tool calls
onedroid alerts                         # every credential seen; ack | fp | reopen <id>
onedroid pause <session>                # refuse every tool call until a person resumes it
onedroid checkpoints                    # worktree snapshots taken at session start
onedroid restore <session> <path>       # bring a file or folder back
```

Details: [docs/INSTALL-CODER.md](docs/INSTALL-CODER.md); the signature format:
[docs/SIGNING.md](docs/SIGNING.md).

### 2. AI token cost per ticket

In a repository that opts in, each commit gets `Valor:` lines with the tokens per model and the
ticket key, read from the Claude Code transcripts already on your machine. No daemon, no proxy;
`git push` is the only transport, and a hook never blocks a commit.

```sh
onedroid init --opt-in                  # in a clone: the git hooks and .github/valor.yml
onedroid status                         # spend not in a commit yet (after init)
onedroid report                         # per ticket and per model, at list price, from the commits
onedroid report --by commit             # the same cost per commit (or --by repo), from the 'Valor:' lines
onedroid report --by repo --repo ../api --repo ../web   # several repositories at once (--repo repeats)
onedroid report --by day                # per UTC day, from the recorded sessions' transcripts: an ESTIMATE
onedroid report --by session --csv -    # per recorded session; --json and --csv work with every --by
onedroid post --dry-run                 # the PR comment for this branch (a GitHub origin remote)
```

`--by commit` and `--by repo` count the same lines as the default report (a line copied into
several commits is counted once, on the oldest), so they add up to its total; spend in no commit
is not counted. `--by day` and `--by session` read the transcripts of the sessions the recorder
holds and price every assistant message at the list price of its own UTC day. They say they are
**estimates**: list prices as if billed per token, not a bill, and not tied to a commit. A recorded
session whose transcript is no longer on this machine is named, not counted. `--by day` and
`--by session` read no repository, so they refuse `--repo` and `--pr`.

> **⚠ Opting in shows spend per author.** On an opted-in repository, **`git log` shows AI spend per
> author**: every commit carries its author's token counts, readable by anyone who can read the
> repository. An "admins only" view on a hosted page is a view, not a secret. The opt-in file
> `.github/valor.yml` and `onedroid init` say so too. The repository decides.

How a commit is counted, the ticket key, prices and the hook details:
[docs/COST-LINES.md](docs/COST-LINES.md).

### 3. Proof of work

OneDroid checks the claims an agent hands over at the turn end. `onedroid init --claude` turns on asking
the agent for them (`onedroid claims ask off` turns it off, see the quick start): an
agent ends a turn that changed something with a claims block, and a person (or a service) checks
each claim against the evidence and signs a decision. Test runs become signed records too.

```sh
onedroid witness [session]              # each claim with what its evidence pointers lead to
onedroid claims snapshot --check-py ./check.py   # the agent's part as a folder in the OneDroid Evidence format
onedroid test --model haiku             # the open basic pack (B1 … B10), signed pass list
onedroid verify passlist.json --pubkey <key>     # check a pass list anywhere, offline
onedroid record run …                   # a test run as a signed claim record
```

A pass list is a smoke test, not a certificate: its signature proves it was not changed after
signing, not that the checks ran as written. Details: [docs/INSTALL-CODER.md](docs/INSTALL-CODER.md).

Claim records follow the open [OneDroid claims standard](https://github.com/OneDro1d/onedroid-claims),
whose `check.py` checks them. When a message names `SPEC 13`, `SPEC 16`, a check such as `K13`, or a
rule such as `VR-I11`, it means that section, check or rule of the standard's
[SPEC.md](https://github.com/OneDro1d/onedroid-claims/blob/main/SPEC.md).

### 4. Check the claims of a page or a file

`onedroid audit <https address|file>` lists the claims a page or a file makes, checks the most important ones for
published evidence, and has the OneDroid claim witness check each. It prints the least the run costs in witness
credits before it starts (a minimum: a judged claim costs more when its models' cost is higher). What it does, step by step: [docs/PRODUCT.md](docs/PRODUCT.md), claim B10.

```sh
onedroid audit https://example.com/pricing      # the first time: consent, asked in your terminal
onedroid audit resume <run id>                  # start Claude Code again on a run that stopped
onedroid audit resume <run id> --regrade-ended  # once: grade again the grading units that ended (VR-04 twice, refused twice, ...)
```

#### Run it from another agent or a script

Any program that can run a command can start a check: another Claude Code session, Codex, a CI job. Three conditions, and one flag:

1. **A person's consent is on record in the store.** A person runs `onedroid audit <url|file>` once in a terminal and
   answers yes. The answer is kept in that store's `config.json` (`$VALOR_HOME`, else `~/.valor`), not for the whole
   machine: another user, or another `VALOR_HOME`, needs its own. With none on record and no terminal, the command
   sends none of the page, does not start Claude Code, and exits 2. `--public` asks again in a terminal every time;
   with no terminal, add `--confirm-public` to confirm it on the command line, and the run records that the flag, not a
   person, confirmed it. Without either, a `--public` run is refused. **The check sees a terminal, not a person:** a script that
   answers through a pseudo-terminal passes it. Do not do that: the first consent has to be a person's, and a public
   run that no person confirms should say so, with `--confirm-public`.
2. **A claim witness key is in that store** (`onedroid claims remote key`), or in `ONEDROID_WITNESS_KEY`, on an account
   with enough credits. Make one at https://evidence.onedroid.ai/account/api-keys. Without a key nothing is started, and
   the exit is 2. To add the key later, start with `--key-later`: the run stops at the witness step, and
   `onedroid audit witness RUN` and `onedroid audit report RUN` finish it. **Not checked before the start:** that the key is
   valid and its account has credits.
3. **`claude` (Claude Code, signed in), `python3` 3.12 or newer, and `onedroid` are on the PATH**, whichever agent
   calls. If one is missing, nothing is started, and the exit is 2. **Not checked before the start:** that Claude Code is
   signed in. The check runs in a Claude Code session with Claude Opus 5.5 sub-agents, on that machine's Claude login or
   API key, and with none of that user's Claude Code settings, hooks or plugins. The caller's own model does none of it.
4. **Pass `--print`**, so that Claude Code runs headless (`claude -p`). A run without it and without a terminal has not been
   tested with a real audit.

## Connecting to an Enterprise plane (optional)

OneDroid Enterprise is a control plane that collects records from several machines and teams.
Indie works without it. `onedroid connect https://<plane> <code>` enrols this machine with a
one-time code from the plane's operator; from then on the session record is sent to that plane
after each turn, until `onedroid disconnect`. `onedroid runner` runs the work that plane sends,
as you, so connect only a plane you trust. What is sent, when, and what happens on each answer:
[docs/INSTALL-CODER.md](docs/INSTALL-CODER.md), "Connecting to OneDroid Enterprise".

## Moving from `valor`

The command was called `valor`; it is now `onedroid`, and `valor` stays as an alias for one
release. The data keeps its names (`~/.valor`, `.github/valor.yml`, the `Valor:` lines). Install
`onedroid`, then run `onedroid init --claude` and, in each opted-in clone, `onedroid init`: they
move the installed hooks in place. Keep the old binary until both have run. Steps:
[docs/INSTALL-CODER.md](docs/INSTALL-CODER.md), "Moving from `valor`".

## Build and test

```sh
go build -o onedroid ./cmd/onedroid
go vet ./...
go test ./...
```

Go 1.24 or newer, standard library only. The `internal/cli` tests are real git scenarios: they
build the binary, install the hooks and commit. CI runs vet and the tests on Linux and macOS for
every pull request, and on Windows without failing the run until Windows is supported
([.github/workflows/ci.yml](.github/workflows/ci.yml)). Releases:
[docs/RELEASE.md](docs/RELEASE.md).

## Security

Report a vulnerability privately, and read the security model (what the hooks, the runner and the
local page can do): [SECURITY.md](SECURITY.md).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md). Changes are
listed in [CHANGELOG.md](CHANGELOG.md).

## Licence

Apache-2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
