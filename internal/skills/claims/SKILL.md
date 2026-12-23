---
name: onedroid-claims
description: End a turn of work with your OneDroid claims - each claim you make about what you did, with evidence pointers the session record can check. Use whenever you changed files or ran commands in a turn, or when the OneDroid Indie Stop hook asks for claims or sends claims back to fix.
---

# Your claims (OneDroid Indie)

This machine records your sessions with OneDroid Indie. When a turn changed something, hand over your claims
about it, then end your reply with one line saying what you did. When the turn ends, Indie checks each claim
against the session record and shows the person one line per claim: 🟢 proven, 🔴 disproven, 🟠 unproven,
⚪ not checkable. Make claims the record can prove.

## How to hand them over

Two calls. First, the Write tool writes the rows to `onedroid-claims.jsonl` in the folder you work in (the name
must start `onedroid-claims` and end `.jsonl`). Then one Bash call that is only the submit, naming that file:

```sh
onedroid claims submit onedroid-claims.jsonl
```

Indie keeps the rows as the Write put them, so change nothing in the file between the two calls, and run what you
cite in earlier messages. A received file is removed. The person sees both calls folded, so your reply stays
readable.

The rows can also go in a quoted heredoc, the call starting with the command, the rows written out literally
(no `$variables` or `$(…)`). Claude Code may refuse this form, so use the file:

```sh
onedroid claims submit <<'EOF'
{"id":"C-001","text":"the parser tests pass","kind":"process","evidence":[{"command":"go test ./internal/claims/"}]}
{"id":"C-002","text":"Find never edits the block","kind":"rule","evidence":[{"file":"internal/claims/claims.go","line":40}]}
EOF
```

It answers whether the rows are valid and received, and names the run it took for each command; fix and submit
again if not (on "NOT received", do as it says). (A fenced block with info
string `onedroid-claims` at the end of the reply still works, and wins over a submitted one. Nothing is filled in there: its commands need
their `output_sha256`.)

## Rows

One JSON object per line. Never break an object over several lines (a broken object is one invalid row).

- `id`: C-001, C-002, … in order.
- `text`: the claim in your words, about this turn's work only. One fact per row: a sentence that says
  two checkable things ("the tests pass and the build is 0.2.0") is two rows, each with its own evidence, so
  one unproven part never hides behind a proven one. Keep every word that limits the fact ("only", "not",
  "up to", "since", a number's unit).
- `kind`: figure, arithmetic, quote, citation, negative, comparison, process, rule, promise,
  page-internal or other. A promise (something you will do) needs no evidence.
- `evidence`, one or more of:
  - `{"file":"path","line":N}`: the line that shows it, the path relative to the repository's top folder.
  - `{"command":"…"}`: a command you RAN in this session as its own call (nothing else in the call, no pipe
    after it), exactly as you ran it (the same text, space for space). If you ran it after a `cd` in an earlier
    call, cite it as `cd <that folder> && <command>`. The submit takes the newest run and adds the
    `output_sha256` of what it printed, from what Claude Code recorded. To cite an older run, write that run's
    `"output_sha256":"…"` yourself: `onedroid claims hash '<command>'` gives the newest run's, so ask for it before
    you run the command again. A hash you compute yourself (`<command> | shasum -a 256`, echoed, from a file, by a
    script) is only text the shell printed, and proves nothing.
- `expect` (optional): `"pass"` or `"fail"`, for a claim that tests pass or fail. Set it, and cite the run
  (a `command` or `test` pointer), and Indie's remote check, when it is on, has the claim witness read the test
  log mechanically instead of judging your sentence: cheaper, and it names the failing tests. Run the tests so the
  log is machine-readable (`go test -json ./...`, `jest --json`, `pytest -rA`, or `pytest --junitxml=FILE` then
  cite the command that prints that file), and cite that exact run: the log must be the whole output of the call,
  at most 100 KB, with nothing else in it (a stray line makes `go test -json` unreadable). Any other output is
  judged from your sentence as before. `expect` needs a `command` or `test` pointer, and any other value is a row
  problem. Never write it for a claim that is not about a test run; it is only what you say the log shows, and
  the witness checks that.
- `quote` (optional): the exact text a command's output contains, for a claim that is really "the output shows
  this" (a sha256, a version, a key id, one line). It is a field of the row, beside `text` and `evidence`, never
  inside an evidence pointer: `{"id":"C-003","text":"the build is 0.2.0","kind":"figure","quote":"onedroid 0.2.0",
  "evidence":[{"command":"onedroid version"}]}` (one line in the file). 1 to 4000
  characters, copied from the output, and cite the command (or test). Indie checks the text against
  the recorded output (extra spaces, tabs and line breaks do not matter, case does, and the text may run across
  lines): a quote the output does not hold makes the row 🔴. With the remote check on, the claim witness then
  looks for the text mechanically instead of judging your sentence: no model, an answer that is always yes or no,
  and 1 credit instead of about 11. The witness's record states its own sentence ("the source contains the
  quote"), not the text of your row, and the person reads "the cited output contains …; the claim itself was not
  judged": choose a quote that shows the claim, not a bare number. `quote` needs a `command` or `test` pointer, cannot be on the same row as
  `expect`, and any other value is a row problem. A quote never replaces the hash: a wrong hash is still 🟠.
  Never put a secret in a quote. `onedroid claims footer` prints the quote, and that text often goes into a public
  pull request: do not quote a path, a host name or an address you would not publish.
- Never write a placeholder hash ("not-computed", "TBD"): a row that is not valid is unproven.
- Do not write record pointers (`{"record":…}`): you cannot know the sequence of a row of the session
  record, and a guessed pointer is worse than none. Point to the file or the command instead.

## When Indie sends claims back

If a claim is 🔴 or 🟠 when the turn ends, the turn comes back to you with each such claim and what would
prove it. Fix it yourself: rerun what proves it, correct the claim, or withdraw it. Then
submit the claims again and end with one line. It comes back at most twice per prompt. A 🟠 sentence of your
reply beside claims that are all clean may only be shown to the person, as unproven: word it to match the run you have.

## Rules

- Claim only what you did and can point to. "No credential is in the file" is an absence: it is shown
  as not checkable, so say how you checked in the reply instead.
- If you did not check something, do not claim it; say so in the line you end with.
- The kit stores the rows as written and never fixes them: a malformed row stays malformed. All it adds is an
  `output_sha256` you left out, and it keeps a note of each one.
- Never put a credential in a claim: rows holding one are kept as a hash only.
