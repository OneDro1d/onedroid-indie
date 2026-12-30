# Security

## Reporting a vulnerability

Please report a vulnerability **privately**, through GitHub's private vulnerability reporting:
open the repository's **Security** tab and choose **Report a vulnerability**
(<https://github.com/OneDro1d/onedroid-indie/security/advisories/new>). Do not open a public
issue, pull request or discussion for it.

Include what you found, how to reproduce it, the `onedroid version` output and your operating
system. We will acknowledge the report, keep you informed while we work on a fix, and credit you
in the advisory unless you ask us not to.

## Supported versions

Only the latest release is supported. Fixes are released as a new version; please upgrade before
reporting.

## In scope

- The `onedroid` binary and its `valor` alias, built from this repository: the Claude Code and git
  hooks, the session record and its signatures, credential detection and redaction, the pause,
  checkpoints and restore, the local page (`onedroid ui`), the cost lines, claims, witness, the
  basic pack and pass lists, `record`, `connect`, `sync`, `evidence push` and `runner`.
- The release workflow and what it publishes (archives, `checksums.txt`, attestations, the
  Homebrew cask).

Out of scope: Claude Code itself, GitHub, `gh`, and a OneDroid Enterprise plane (report those to
their owners), and the boundaries below, which are deliberate.

## Security model: three boundaries

**1. The Claude Code hooks fail closed.** `onedroid init --claude` installs the prompt and
tool-call hooks (UserPromptSubmit and PreToolUse) to block on failure. The hooks themselves refuse
too when they run and cannot do their check: input they cannot read, a `keys.json` or `config.json`
that is there and broken, a registered key's entry that is damaged, a folder of the home or a pause
file that cannot be opened, a crash. The refusal says what to repair. They take none of their own
settings from a project's `.claude/settings.json` or `settings.local.json`, which come with a
repository. Claude Code gives a trusted project's variables to everything it starts, though, and the
system and the shell act on some of them (such as `PATH`, `LD_PRELOAD` or `BASH_ENV`) before Indie runs. The
record names those at the session's start, and cannot undo them: trust a folder in Claude
Code only when you would run its code. The hooks are a guard, not a sandbox: the agent runs as your user, and a program that runs as
you can change Indie's files and Claude Code's settings. The other side of blocking: if the binary the
hooks name is missing or moved, Claude Code refuses every prompt and tool call until you run
`onedroid uninstall --claude` (or reinstall the binary at the same path, or remove the
`onedroid hook claude` entries from the settings file by hand). Run `onedroid uninstall --claude`
before you delete or move the binary. `onedroid doctor` reports a missing binary.

**2. `onedroid runner` runs what the connected plane sends, as you.** Once this machine is
connected to a plane (`onedroid connect`), `onedroid runner` takes work from that plane, including
scenarios that run shell commands, and runs it with your user's rights on this machine. Requests
must be signed by the plane's pinned key, be of the organisation this machine is connected to, be
addressed to this machine and be valid for 7 days at most, and each runs once: a request that comes
a second time runs nothing. The runner is not a sandbox: the limits a scenario set names (hosts,
tokens, time) are carried with the request and not enforced yet, and a run gets the environment of
the shell that started the runner. Whoever controls the plane controls what runs. Only connect a
plane you trust, and only run `onedroid runner` on a machine where that is acceptable.

**3. The link of `onedroid ui` is its login.** The page serves your session record on a loopback
address (127.0.0.1, ::1 or localhost only), to a browser that opened the link the command printed.
That link carries a key made fresh for each run; every address of the page refuses a request without
it, also from other users and programs of the same machine. Do not pass the link on. The key is in
`~/.valor/ui.json` too, which only you can read: a program that runs as you can read it, as it can
read the record itself. A browser sends the page's cookie to every port of the address, so do not open
another person's server on this machine's loopback address in the same browser while the page runs.
`onedroid ui stop` ends the page and its key.

What the record keeps and what can leave the machine is listed in the README, "What stays on your
machine".
