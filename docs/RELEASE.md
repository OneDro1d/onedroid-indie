# Releasing OneDroid Indie

No signing keys. `onedroid` ships for Linux and macOS through `go install`, a Homebrew tap
and GitHub Releases built by GoReleaser with a `checksums.txt` and GitHub artifact attestations,
which anyone can check with `gh attestation verify`. A command-line tool installed this way
triggers neither macOS Gatekeeper nor the Windows download warning, so there is no notarisation or
code-signing certificate. A click-to-download installer would need both, and is a separate
decision.

## What is in the repository

| File | Does |
|---|---|
| `.goreleaser.yaml` | builds `onedroid` for linux and darwin on amd64 and arm64 (CGO off, `-trimpath`, version, commit and date set into `internal/cli.version`, `commit`, `date`, which `onedroid version` prints; the `valor` alias is built beside it); archives `onedroid_<version>_<os>_<arch>.tar.gz` with LICENSE, NOTICE and README; `checksums.txt` (SHA-256); one SPDX JSON SBOM per archive (syft); a changelog from git; a **draft** GitHub Release; the Homebrew cask `onedroid` (`homebrew_casks`; GoReleaser 2.x deprecated formulas), written to `dist/` only (`skip_upload`). No Windows build, so no Scoop manifest and no winget yet (see "Windows, later"). |
| `.github/workflows/release.yml` | runs **only** on a pushed `v*` tag, and its job runs **only** when the repository is public (`if: github.event.repository.private == false`). It refuses a tag whose commit is not on `main`. Order: GoReleaser builds and uploads to a draft release; `actions/attest-build-provenance` attests the archives, `checksums.txt` and the SBOMs; then the release is published and the cask is pushed to `OneDro1d/homebrew-tap` (`Casks/onedroid.rb`); last, it starts `install-check` by dispatch with the tag as its version, which installs the published release with the commands in `docs/PRODUCT.md` (A00) on Linux, macOS and WSL. Nothing is public before it is attested. Every action is pinned to a commit SHA, and Go, GoReleaser and syft to one version each: raise them by hand in this file. A first job, without write permission, runs `govulncheck` with that Go and stops the release on a known hole the code reaches. `TAP_DEPLOY_KEY` is read only by the tap's checkout step. Permissions: `contents: read` by default; the job has `contents: write`, `id-token: write`, `attestations: write`, `actions: write` (only for that dispatch). |
| `.github/workflows/install-check.yml` | runs the A00 install commands, taken out of `docs/PRODUCT.md`, on a clean Linux container, macOS and Windows with WSL; each job ends with `onedroid version`, which must name the release. A run without a named release also takes a newer one that came out while its job waited for a machine (`.github/scripts/expected-now.sh`). Started by `release.yml` for each tag (a `release` event would not start it: the release is published with `GITHUB_TOKEN`), and on every change to the install commands. After a release, find its run with `gh run list --repo OneDro1d/onedroid-indie --workflow install-check.yml --event workflow_dispatch`. |
| `.github/workflows/ci.yml` | `go vet` and `go test` on Linux, macOS and Windows for every pull request and every push to `dev` and `main`; the Windows job does not fail the run until Windows is supported. |

`go install …@vX` builds carry no ldflags; `onedroid version` then takes the version from the
module version Go embeds (the commit and date stay `unknown` for a module-proxy build).

## Before going public

**Scan the whole history for secrets** before the visibility switch: a public repository exposes
every commit, not only `main`. At least `odts_`, `ghp_`, `github_pat_`, `sk-ant`, `Bearer` over
`git log -p --all`, and no transcript (`*.jsonl` outside `testdata/`). Done 17 Nov 2026: no
credentials in 233 commits. Run it again for any commits added since.

## Going public and the first release

1. **Make the repository public** (Settings → General → Danger Zone → Change visibility; an org
   owner). Public repositories get free Actions minutes and free artifact attestations.
2. **Create the two package repositories** (public, each with a README; nothing else needed):
   - `OneDro1d/homebrew-tap`: the workflow writes `Casks/onedroid.rb` (a cask, not a formula: see
     below), so users run `brew install --cask OneDro1d/tap/onedroid`;
   - `OneDro1d/scoop-bucket`: kept for Windows support; nothing is written to it yet.

   Both must exist **before** the first tag, or the release fails at the publish step.
3. **Add two deploy keys**, one per package repository, each with write access to that repository
   only. The workflow's own `GITHUB_TOKEN` cannot push to another repository; a deploy key reaches
   exactly one, and needs no person's token. A repository admin makes them; the private half goes
   straight into the secret and is never written to a file or printed:

   ```sh
   ssh-keygen -t ed25519 -N "" -C onedroid-indie-release -f tap_key
   gh repo deploy-key add tap_key.pub --repo OneDro1d/homebrew-tap --allow-write --title onedroid-indie-release
   gh secret set TAP_DEPLOY_KEY --repo OneDro1d/onedroid-indie < tap_key
   rm tap_key tap_key.pub
   ```

   (`BUCKET_DEPLOY_KEY` for `OneDro1d/scoop-bucket` is for later, with Windows.) Make the key in a
   folder only you can read (mode 0700), and remove both files once the secret is set.
4. **Optional dry run** on any machine with Go, from a clean checkout of the commit to tag:

   ```sh
   go run github.com/goreleaser/goreleaser/v2@v2.20.7 check
   go run github.com/goreleaser/goreleaser/v2@v2.20.7 release --snapshot --clean --skip=publish
   # without syft installed, add sbom: --skip=publish,sbom
   ./dist/onedroid_linux_amd64_v1/onedroid version
   ```

   `dist/` is in `.gitignore`.
5. **Tag and push.** `CHANGELOG.md` must have an entry for the tag (`## v0.1.0 (date)`): the workflow puts it at the
   top of the release page, above the list of commits, and refuses a tag without one
   (`.github/release-notes.sh v0.1.0` prints it). The commit you tag must **not** carry `[skip ci]` in its message: GitHub
   skips a tag-push run for a commit that says so. Use a short release commit without it, or tag
   a merge commit whose message lacks it.

   ```sh
   git tag -a v0.1.0 -m "OneDroid Indie v0.1.0"
   git push origin v0.1.0
   ```

   The `release` workflow builds into a draft release, attests the archives, `checksums.txt`
   and the SBOMs, then publishes the release and pushes the cask and the manifest. Tag only a
   commit on `main`: the workflow refuses any other.

## If a step fails before publish

If a step fails before "Publish the release" (GoReleaser, or the attestation when Sigstore's
transparency log answers an error, as for v0.6.27), nothing is public: the release is still a draft,
the tap is untouched and the release's install check was not started (the re-run starts it once the
release is published). Keep the tag. Delete the draft first, then re-run the failed job:

```sh
gh release delete <tag> --repo OneDro1d/onedroid-indie --yes
gh run rerun <release run id> --repo OneDro1d/onedroid-indie --failed
```

Without `--cleanup-tag`, `gh release delete` removes only the draft. Delete it first: the re-run
builds again, and with `.goreleaser.yaml` as it is (no `use_existing_draft`) GoReleaser can make a
new draft beside the old one; "Publish the release" picks a release by its tag, so it could then
publish the old draft's unattested files. Each failed attempt leaves its own draft, so
delete it before every re-run. An attestation error is usually a Sigstore incident: check
https://status.sigstore.dev/, wait and re-run (v0.6.27 went through on the third attempt); never
publish without it.

## If a step fails after publish

If the release is published but pushing the cask or the manifest fails (a missing package
repository, a deploy key removed or without write access), the release itself is fine; only the
package repository is behind. Fix the cause, then push the file by hand: on a clean checkout of
the tagged commit run

```sh
go run github.com/goreleaser/goreleaser/v2@v2.20.7 release --snapshot --clean --skip=publish,sbom
```

and copy the cask (`dist/homebrew/Casks/onedroid.rb`) to `Casks/onedroid.rb` in
`OneDro1d/homebrew-tap`. A snapshot names a snapshot version and computes its own checksums, so
set the `version` and every URL and SHA-256 in the copied file to the published release's (from
its `checksums.txt`) before you commit. Then check with `brew install --cask OneDro1d/tap/onedroid`
and `onedroid version`. (The exact `dist/` paths can differ between
GoReleaser versions: `find dist -name onedroid.rb -o -name onedroid.json`.)

## Verifying a release

```sh
gh release download v0.1.0 --repo OneDro1d/onedroid-indie
sha256sum --ignore-missing -c checksums.txt
gh attestation verify onedroid_0.1.0_linux_amd64.tar.gz --repo OneDro1d/onedroid-indie
gh attestation verify checksums.txt --repo OneDro1d/onedroid-indie
gh attestation verify onedroid_0.1.0_linux_amd64.tar.gz.sbom.json --repo OneDro1d/onedroid-indie
```

`gh attestation verify <file> --repo OneDro1d/onedroid-indie` checks that the file was
built by this repository's release workflow (Sigstore, keyless; no key of ours involved).

## Installing (for users)

```sh
# Go 1.24 or newer
go install github.com/OneDro1d/onedroid-indie/cmd/onedroid@latest

# Homebrew (macOS, Linux)
brew install --cask OneDro1d/tap/onedroid

# Windows: not supported natively yet; use WSL and the Linux build

# Or download from GitHub Releases, verify (above), unpack, put onedroid on PATH
```

Then `onedroid version`. See the README for the quick start, and
[COST-LINES.md](COST-LINES.md) before opting a repository in (opting in shows spend per author in
`git log`).

## Homebrew: a cask, not a formula

GoReleaser 2.19 marks `brews` (formulas) deprecated, and `goreleaser check` fails on it, so the
tap gets a cask (`homebrew_casks`, macOS and Linux). Unlike a formula, Homebrew quarantines what
a cask downloads, so on macOS an un-notarised binary would be stopped by Gatekeeper on first run.
The cask removes the quarantine flag after install (`postflight`, GoReleaser's documented step).
Package managers do not trigger Gatekeeper for formulas; for this cask that holds only
because of that step. Check it on a Mac with the first release.

## Windows, later

Native Windows is not supported yet: the first Windows CI run (28 Nov 2026) failed many tests,
so there is no Windows build. With Windows support, Scoop goes back into `.goreleaser.yaml` (a
`scoops:` block, pushed to `OneDro1d/scoop-bucket` like the cask) and then winget. winget needs a fork of
`microsoft/winget-pkgs` that GoReleaser pushes a manifest branch to and opens a PR from, and
Microsoft reviews the first submission by hand. Turn it on after the first release has shipped
through Scoop. winget then needs a token (`WINGET_GITHUB_TOKEN`) that can push to that
fork and open a PR from it: a deploy key cannot open a PR, so that one does need a person's token.
