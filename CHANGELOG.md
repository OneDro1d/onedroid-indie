# Changelog

All notable changes are listed here. Versions follow [Semantic Versioning](https://semver.org/).

## v0.2.0 (29 Nov 2026)

Claims that quote a command's output are checked word for word, without a language model. Linux and macOS, as
before.

- A claim row may carry `quote`: the exact text the cited command or test output contains, as
  `{"quote":"<the exact text>"}` (1 to 4000 characters; it needs a `command` or `test` pointer and cannot be
  on a row with `expect`). The local audit marks the row 🔴 when the recorded output does not hold the text
  (spaces and line breaks folded, case kept). With the remote check on, the row goes to the witness's
  `quote.in-source` method: no model, always a yes or no, 1 credit instead of about 11. If no cited output, once
  redacted, still holds the quote, the row is judged from its text as before. The witness's record states its own
  sentence, not the row's text.
- A promise claim (something the agent will do) is ⚪ not checkable, and the turn is not sent back for it. It was
  marked 🟠 "no evidence pointer", though the format says a promise needs none.
- The claim witness skill says to get a rerun's hash with `onedroid claims hash '<command>'`: `<command> | sha256sum`
  counts the trailing newline the record leaves out, so it never matched.

## v0.1.0 (28 Nov 2026)

The first public release of OneDroid Indie: one binary, `onedroid`, for Linux and macOS.

### Platforms

- Linux and macOS, amd64 and arm64: release archives, the Homebrew cask and `go install`.
- Native Windows is not supported yet: the first Windows CI run failed many tests, so there is
  no Windows build and no Scoop manifest. On Windows, use WSL and the Linux build. CI still runs
  on Windows, without failing the run.
- macOS: a commit message that mentions `--amend` is no longer taken for an amend. macOS has no
  `/proc`, so the git command line comes from `ps`, which drops the quotes; the hook now reads a
  `-m` value as one paragraph of the message it is committing.

### Costs and tests, by group and on the local page

- `onedroid report --by commit|repo|day|session`: the cost grouped per commit or repo (from the
  commits' `Valor:` lines; `--repo PATH`, repeatable, reads several repositories) and per UTC day
  or session (from the recorded sessions' transcripts, priced per message at its day's list price
  and labelled as an estimate; sessions with no transcript are named). `--json` and `--csv` carry
  the grouping. The default report is unchanged.
- `onedroid ui` gains a **Costs** page (day, session, repo, commit) and a **Tests** page (the signed
  pass lists with pass, fail or harness error per scenario and whether the signature verifies, and
  the runner's run records), both linked from the nav, read-only and loopback-only.
  `onedroid ui --repo PATH` (repeatable) names the repositories the Costs page reads.
- The **Sessions** table sorts by Started or Last event (click the column title), and shows each
  session's folder (from its transcript) and the start of its last prompt and last reply. Each
  credential alert links to its event in the session's timeline.
- Fewer false credential alerts: `sk-` inside a word (`task-…`) is no longer an OpenAI or Anthropic
  key, and an assigned value that is code (`process.env.X`, `opts.auth.ref`, `$TOKEN`) is no
  longer a `secret-assignment`. Alerts already raised stay; close them with `onedroid alerts fp <id>`.
- `onedroid test` now also keeps a copy of its signed pass list in `~/.valor/passlists/` (so the
  page can list it whatever `--out` was); `onedroid uninstall --purge` removes that folder.
  `onedroid record run` still writes only to its `--out` folder.

### Session recorder for Claude Code

- `onedroid init --claude` adds the recording hooks to Claude Code's settings (with a backup);
  `onedroid uninstall --claude` restores them.
- A signed, append-only record per session under `~/.valor`: `sessions`, `show`,
  `sessions verify`, `doctor` (is it recording?), `verdict`, `claims`.
- Credential alerts on prompts, tool inputs and tool results; your own registered keys
  (`keys add`) are refused; `block --all on` refuses every credential pattern; `alerts` with
  `ack`, `fp` and `reopen`.
- How much text the record keeps is a choice, `onedroid text [short|full|hash]` (per home).
  `short`, the default, keeps the first 200 characters of each prompt, tool input, message, error
  and denial reason. `full` keeps all of it, so whole prompts, which can contain anything you
  typed, are kept on disk in `~/.valor` (secrets are still redacted at any position; one text is
  cut at 262,144 characters; syncing to a connected plane still sends only the first 511 characters
  of a summary, but `evidence push` of a folder made with `--with-record` sends the record whole). `hash` keeps only a SHA-256. With no argument the command prints the current mode.
  `hash-text on|off` still works as `text hash` and `text short`, and a config with
  `hash_text: true` still reads as hash. An older `onedroid` reading a `full` config keeps the
  default 200 characters, never more than was chosen.
- `pause` and `resume` a session; worktree checkpoints at session start with `checkpoints` and
  `restore`; a local page with `ui`.

### AI token cost per ticket

- Opt-in per repository (`init --opt-in`, `.github/valor.yml`): `Valor:` lines with tokens per
  model and the ticket key in each commit message; `status`, `report` (also `--pr`) and `post`.
- Dated list prices with their sources (`internal/prices/prices.json`).

### Proof of work

- Claims blocks, `witness` decisions, `claims snapshot` and `claims bundle` in the OneDroid
  Evidence format.
- The open basic pack (`test`, B1 to B10) with signed pass lists checked by `verify`.
- `record run`, `record witness`, `record bundle`: a test run as a signed claim record.

### Claims checked at every turn end

- When a turn ends, each claim of the agent's claims block is checked against the session record:
  🟢 proven, 🔴 disproven, 🟠 unproven, ⚪ not checkable. With `onedroid claims fix on` (the
  default), a 🔴 or 🟠 turn goes back to the agent to fix, at most twice per prompt.
- `onedroid claims ask on` (or `init --claude --claims-ask`): a turn that changed something and
  ended without claims is sent back once to add them. Off by default.
- `onedroid claims submit onedroid-claims.jsonl`: the agent hands its claims over in a file it
  wrote, so its reply stays prose. `onedroid claims hash '<command>'` gives the hash a command
  claim cites, computed from the record; a hash the shell printed is not taken.
- `onedroid claims remote show|fix` (experimental, off by default): each claim, with the files and
  command outputs it cites, also goes to the OneDroid claim witness at
  `https://evidence.onedroid.ai/mcp`, which answers SUPPORTED, NOT SUPPORTED or CANNOT WITNESS
  and keeps a signed record. It needs your witness key and your consent, and it costs credits: a
  claim about a test run with a readable log is 1 credit, any other claim 1 credit plus each model
  run's listed price. `onedroid claims remote off` sends nothing again.
- `onedroid claims remote agent-key init` (optional): the agent's own Ed25519 key. Once its public
  line is added in your witness account, each claim sent is signed by the agent.

### Optional: OneDroid Enterprise plane

- `connect`, `sync`, `disconnect`, `evidence push` and `runner`.

### Other

- `egress` lists every connection the kit opened.
- `valor` is kept as an alias for one release; the data keeps its names.
- The copyright holder in `NOTICE` is OneDroid.ai. The `NOTICE` paragraphs on where the costing
  logic and the record format were first written, and when they were relicensed, are unchanged.
- Releases through GoReleaser with checksums, SBOMs and GitHub artifact attestations; Homebrew
  cask and Scoop manifest.
