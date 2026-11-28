# Contributing to OneDroid Indie

Thank you for helping. Bug reports, fixes and documentation are all welcome. Please follow the
[Code of Conduct](CODE_OF_CONDUCT.md). For a security problem, do not open an issue: see
[SECURITY.md](SECURITY.md).

## Build and test

```sh
go build -o onedroid ./cmd/onedroid
go vet ./...
go test -count=1 ./...
```

Go 1.24 or newer, standard library only: please do not add dependencies. The `internal/cli`
tests are real git scenarios: they build the binary, install the hooks and commit (a turn across
two repositories, edits over reads, amend, failed and aborted commits, cherry-pick, squash, rebase
and a fixup, worktrees, a missing binary, chained hooks, husky and lefthook, a budget overrun,
broken transcript lines, `onedroid post` against a GitHub stand-in). They need `git` on `PATH`.

If you run a built `onedroid` by hand while developing, point `HOME`, `VALOR_HOME`,
`CLAUDE_CONFIG_DIR` and `XDG_CONFIG_HOME` at fresh temporary folders, so it does not install hooks
into your own Claude Code settings or write to your own record.

CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) runs `go vet` and `go test` on Linux,
macOS and Windows for every pull request. Windows is not supported yet, so its job does not fail
the run; a pull request that makes Windows tests pass is welcome.

## Pull requests

- One change per pull request, with a test that fails without it.
- Run `gofmt`, `go vet ./...` and `go test ./...` before you push.
- Say in the description what changed for a user, and update the README, `docs/` or the
  command's help text when behaviour changes. Add a line under "Unreleased" in
  [CHANGELOG.md](CHANGELOG.md).
- Keep data names as they are: `~/.valor`, `.github/valor.yml` and the `Valor:` commit lines are
  read by existing installs.
- Anything that sends data off the machine, or changes what the record keeps, needs the README
  section "What stays on your machine" updated in the same pull request.

## Maintainer note: parity of the cost counting

The token counting was first written in JavaScript, as part of an earlier PWW tool; this
repository is a clean Go rewrite, and a parity test keeps the two counting the same.

`testdata/parity/projects` is a generated Claude Code projects folder (no real transcript
content; `tools/parity/gen-fixtures.mjs`, seeded and deterministic).
`testdata/parity/expected.json` is what the original JavaScript scan logic counts over it, per
model and fast mode, with its list-price cost. `go test ./internal/transcript` checks that the Go totals equal the
original's, read whole and read in uneven pieces. It uses only the files committed here, so you
do not need the original to run it.

Regenerating `expected.json` is for the maintainers only, because the original implementation is
internal to its original authors and is not available to contributors, and so is the script that runs it. If your
change alters how tokens are counted, say so in the pull request and a maintainer will regenerate
the file.

One deliberate difference: a message whose lines are not consecutive is counted once by the Go
code (the line with the most output) and once per run of lines by the original. The fixture
leaves that case out, and `TestDivergenceNonConsecutive` pins it.

## Licence

By contributing you agree that your contribution is licensed under the Apache License, Version
2.0 (see [LICENSE](LICENSE)).
