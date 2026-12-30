# AI token cost per ticket: the `Valor:` commit lines

`onedroid` reads the Claude Code transcripts already on a developer's machine, works out which
repository each turn belongs to, and writes the tokens into the commit message as `Valor:` lines,
one per model, with the ticket key. It is opt-in per repository.

- Light: no daemon, no proxy, no server on the path. `git push` is the only transport.
- Commit lines carry numbers only: token counts, the model name, the ticket key and an id. Never
  prompts, code or logs.
- Tokens are the fact; dollars are derived from a public, dated price list
  (`internal/prices/prices.json`).
- Never blocks a commit: every hook wrapper exits 0, even when the binary is missing or fails.
- Never loses spend silently: what is not in a commit yet, what a rewrite dropped and whether
  the counting is behind all show in `onedroid status`.

> **Opting in shows spend per author.** On an opted-in repository, `git log` shows AI spend per
> author: every commit carries its author's token counts, readable by anyone who can read the
> repository. The opt-in file `.github/valor.yml` and `onedroid init` say so too. The repository
> decides.

## Opting in

```sh
cd <repo>
onedroid init --opt-in        # hooks in this clone, the mark, and .github/valor.yml
git add .github/valor.yml
git commit -m "Opt in to OneDroid cost lines"
```

Opted in means HEAD has `.github/valor.yml` (`git cat-file -e HEAD:.github/valor.yml`), and the
settings are read from that committed copy. A staged or untracked copy does not count, so the
opt-in commit itself carries no `Valor:` lines; on an unborn branch nothing is opted in. Each commit
after it gets lines like:

```
Valor: id=01M5JT7DKCM2M57F2SWDNRD663 ticket=CAT-2 model=claude-opus-5-5 in=12034 out=8811 cr=402113 cw5=20110 cw1h=88000
Valor: id=01M5JT7DKCM2M57F2SWDNRD663 ticket=CAT-2 model=claude-opus-5-5:fast in=2100 out=900 cr=50000 cw5=0 cw1h=4000
```

`in` input, `out` output, `cr` cache read, `cw5` / `cw1h` 5-minute and 1-hour cache writes.
Fast mode is its own model key (`…:fast`). `ticket=-` means no ticket key was found. The lines
go before the trailer block, so a closing `Co-Authored-By:` stays last.

| Command | Does |
|---|---|
| `onedroid init [--opt-in]` | installs the hooks in this clone (chaining hooks already there), sets the mark: every transcript is read from its **current end**, so the first commit does not scan the past |
| `onedroid init --global` | `core.hooksPath` for every repository, chaining each one's own hooks and a previous global folder |
| `onedroid init --backfill [--days 30]` | counts this checkout's past spend up to the mark: **local-only estimates** for `onedroid report`, in no commit and no git note |
| `onedroid status [--json]` | this checkout's spend not in a commit yet (per model, list price), which rule decided it, spend owned elsewhere or by no one, whether the counting is **behind**, a commit attempt that wrote lines but made no commit, and **lost** lines |
| `onedroid report [--json \| --csv FILE] [-- <git log args>]` | per ticket and per model, at each commit's own list price, from the commits' lines; `(id, model)` counted once; backfill estimates shown apart |
| `onedroid report --by commit\|repo [--repo PATH]...` | the same lines grouped per commit or per repository; `--repo` repeats to read several repositories; `--json` and `--csv` carry the grouping |
| `onedroid report --by day\|session` | **list-price estimates** from the recorded sessions' transcripts, per UTC day or per session; not tied to a commit; a session whose transcript is gone is named |
| `onedroid report --pr N` | the same from a PR's own commits on GitHub |
| `onedroid post [--pr N] [--dry-run] [--csv FILE]` | writes this branch's PR comment, or updates it: "this PR: 1.2M tokens, ≈ $4.10 at list price, ABC-123, scenario tests: passed". The scenario-tests part appears only when the repository has a scenario-test check run on the PR's latest commit (a check run whose name starts with "Argus"), and is left out otherwise. Through `gh` (your sign-in), else the GitHub API with `$GH_TOKEN` / `$GITHUB_TOKEN` for that call only. No token is ever stored |

husky and lefthook: `onedroid init` writes nothing into them, prints the lines to add and exits 1
(on purpose, as below: the hooks are not in place yet).

A repository that sets its own `core.hooksPath` (a folder such as `.claude/hooks`): `onedroid init`
writes nothing into that folder either. It prints each file there and the one line for it, naming
the binary by its full path, and exits 1 (on purpose: the hooks are not in place yet, so a script
that runs `init --opt-in && git add` stops until they are). Run again, it says "already in" for each
line present exactly as printed (the binary's path in single quotes); a line written another way
works the same but is listed as one to add. It still sets the mark, and with `--opt-in` still writes
`.github/valor.yml`, so once the lines are in and the opt-in file is committed, the next commit
carries the line. `onedroid init --global` cannot serve such a repository: its own setting beats the
global one. Add all four lines: **without the post-commit line the mark never moves, so every
commit repeats the spend since the mark** and the lines overcount.

## How a commit is counted

**The hooks.** `prepare-commit-msg` adds up the turns this checkout owns since the mark and
writes the lines; `post-commit` moves the mark only when the new commit is that attempt's (a
pending id it confirms), so a commit that fails or is aborted moves nothing; `post-rewrite`
records the lines a rewrite dropped (a `fixup!`, an edited squash) as **lost**, shown in
`onedroid status` (not recovered). During a rebase, cherry-pick or merge the hooks do nothing:
replayed commits keep their lines and new spend waits for the next ordinary commit.

**`commit-msg` too.** A fourth hook, `commit-msg`, handles one case: when the message is empty
before the editor opens (`git commit` with no `-m`), `prepare-commit-msg` cannot write lines
without making an empty message non-empty, which would stop git from aborting an empty commit.
`commit-msg` writes them after the editor, only if the message has text. (`--no-verify` skips
`commit-msg`; the commit then carries no lines, the mark stays where it was, and the spend goes on
the next commit.) With `git commit -v` the lines go above git's scissors line, never into the diff
below it that git drops.

**A commit the agent makes itself.** Claude Code writes the message that runs `git commit` to its
transcript only after the command has finished (together with the command's result). So when the
hooks run, that message is not on disk yet, and its spend goes on the next commit, never lost. A
session whose very first action is the commit gives that commit no line at all; the next commit
carries it. Seen 10 Nov 2026: the commit's assistant message stamped 23:19:51.141, the hook at
23:19:51.25, the message on disk at 23:19:51.289.

**Amend** counts from the amended commit's own start (kept in `.git/valor/commits/`) to now
and replaces its lines, keeping its id. git gives the hook the same arguments for
`commit --amend -m` and `commit -m`; `onedroid` reads the git process's command line to tell them
apart (Linux `/proc`, Windows `NtQueryInformationProcess`, `ps` elsewhere). If it cannot, the
reflog tells `post-commit`, and a line the amend dropped is recorded as lost, never counted
twice.

**The time budget** (5 s, `VALOR_BUDGET=3s` to change it) is one per commit, shared by its
hooks: `prepare-commit-msg` records when the commit began (`clock.json`) and reads transcripts
only until then plus the budget. The hooks after it read no transcripts and do a small, fixed
amount of work, so a commit takes at most the budget plus that overhead. If reading runs out,
nothing partial is written. The spend stays pending, the reading progress is kept so the next
run goes on from there, and `onedroid status` says the counting is behind.

Reading is cheap when little changed: the directory listing gives each transcript's size, and a
file whose size equals the kept offset is not opened; a file that grew is read only from the
kept offset. The reading state is written compactly (files grouped by folder, a file read to
its end as a bare offset), and a scan that finishes in time is not written to disk at all.

**Which checkout owns a turn**, each turn once:

1. **Named paths:** the checkouts the turn's tool calls name. Edits count over reads: when the
   turn edits files, only the edited checkouts count; checkouts it only read count when it
   edited nothing. Two or more: split evenly (the token counts are divided so the shares add
   up exactly).
2. **Sticky:** a turn naming none keeps the last owner in that transcript (an owner decided
   by rule 1 or 2).
3. **cwd:** the session's folder is in a checkout.
4. **Branch:** the folder is gone and its branch is one of the repository's (not main, master,
   dev, develop, trunk); the checkout with that branch checked out, else the main checkout.

A checkout is found by the file system (the nearest `.git` upwards), so every repository's
hook splits a turn the same way, and a linked worktree is a checkout of its own: a commit in
one worktree never takes another's turns. A tool that names its paths in fields of its own
(`Edit`, `Write`, `MultiEdit`, `NotebookEdit`, `Read`, `NotebookRead`, `Grep`, `Glob`, `LS`)
names those fields only, each taken whole, spaces included: the text an edit writes is not a
path. For any other tool, paths are taken from every string of its input: any absolute path (so
repositories under `/tmp`, `/var`, `/mnt`, `/Volumes` too), a quoted absolute path whole, Git Bash
drives (`/c/...`), and a relative `git -C`. Every turn read since the mark keeps its own owner,
however many turns follow it. Paths under Claude Code's own home are neutral. On Windows a network
name (`\\host\share`, `//host/share`) is never looked up: the pattern finds such strings in
ordinary text (a regex `\\p`, a `//` comment), and each lookup blocked for about 6 s on a test
laptop. A repository on a network share is therefore not attributed by path.

**Edits vs reads** is an approximation: `Edit`, `Write`, `MultiEdit`, `NotebookEdit` edit; a
`Bash` or `PowerShell` command edits when it looks like it (git's writing subcommands, a
redirection into a file, `sed -i`, `cp`/`mv`/`rm`/`mkdir`/`touch`/`tee`, PowerShell's
`Set-Content` and friends, `go mod tidy`, `npm install`); every other tool call reads. Every
checkout an editing command names counts as edited.

A turn is what follows a person's prompt; tool results and Claude Code's own meta lines do not
start one. A sub-agent's transcript is its own sequence of turns.

## Ticket key

Order: the branch name, then the commit message, then the session's first prompt, then the PR
title (`onedroid post` only). The first prompt is read for the patterns only; its text is never
kept or written.

The default pattern is `[A-Z][A-Z0-9]+-\d+` with a deny list (`SHA-256`, `UTF-8`, `ISO-8601` …
are not tickets). `.github/valor.yml` adds patterns and turns on `#n`:

```yaml
ticket:
  patterns: ['PROJ-B[0-9]+', 'REQ-[0-9]{6,}']   # tried beside the default
  hash_numbers: false                          # GitHub appends "(#145)" to squash commits
```

## Prices

`prices.json` holds dated, effective-from list prices per model and per `<model>:fast`, each
entry with its source URL. A commit is priced at the entry in force on its own date; a commit
older than a model's first entry is priced at that entry and labelled **backdated**. The
vendor's published pricing page is the source of truth.

### Known differences against Claude Code's `/cost`

| | `onedroid` | `/cost` |
|---|---|---|
| Sonnet 5.5 cache read | **$0.10** per million, the published price | $0.20 in Claude Code's built-in table |
| Scope | each repository's share of a turn (split evenly between repositories) | the whole session, every folder |
| Long prompts (Haiku 5.5 over 100,000 tokens) | priced at the first tier: a turn's tokens do not say each request's size | the request's own tier |
| Lines a resumed session carries over, also in its sub-agents' files, `<synthetic>` messages | not counted (counted in their own session); a few copies in sub-agents' files that carry no mark are counted again | as Claude Code counts them |

Prices are list prices, not a bill: on a subscription an extra token costs nothing until the
limit is hit.

## Where things are kept

Per worktree, in `<git dir>/valor/` (the main checkout's `.git/valor/`, a linked worktree's
`.git/worktrees/<name>/valor/`): the mark (a byte offset per transcript), the pending attempt,
each commit's start, a resumable scan, the commit in progress (`clock.json`), lost lines,
backfill estimates, `hook.log`. Numbers, folders and ids only.
