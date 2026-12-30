# Run OneDroid Indie inside an NVIDIA OpenShell sandbox

OpenShell runs an agent in a sandbox under a policy enforced outside the agent: Landlock for files,
one non-root user, and no network except what the policy allows, with every attempt logged as an
OCSF event. The kit runs inside the sandbox unchanged and records what the agent did and what it
cost. OpenShell records what the agent could reach and what it tried.

Steps 1-7 ran on 16 Nov 2026 on macOS (Apple Silicon, Docker Desktop 28.5.1) with
OpenShell 0.1.8, Claude Code 2.1.322 and kit 737809d. The outputs shown are from that run. The
same machine then ran steps 8-10 with kit 7fd20c7 and Claude Code 2.1.325, the version the
Dockerfile now pins. On 17 Nov a fresh sandbox ran steps 1-8 and 10 again with kit ac52be1
(the signed record and the hash text mode in step 6); that run found the restart loss in step 10, fixed in
the kit from this doc's commit on. Linux with Docker Engine was not tried. The files are next to this doc:
[`openshell/Dockerfile`](openshell/Dockerfile) and [`openshell/policy.yaml`](openshell/policy.yaml).

## What you need

- macOS on Apple Silicon with Docker Desktop (tested: 28.5.1). Docker builds the image; the
  sandbox itself runs in OpenShell's microVM (step 2). Linux with Docker Engine was not tried: there
  the Docker driver needs a kernel with Landlock (Linux 6.2 or later, step 2).
- Homebrew on macOS: the OpenShell installer installs a Homebrew formula and runs the gateway as a
  brew service at `https://localhost:17670`.
- Go 1.24 or newer on the host, as in [INSTALL-CODER.md](INSTALL-CODER.md). The sandbox itself gets no GitHub credential and no Go:
  the kit is built on the host and copied into the image.

## 1. Start Docker

```sh
open -a Docker      # macOS
docker info --format "{{.ServerVersion}} {{.OperatingSystem}} {{.Architecture}}"
# 28.5.1 Docker Desktop aarch64
```

## 2. Install OpenShell, and on macOS + Docker Desktop switch to the microVM driver

Read the installer before you run it. Then run it pinned to a release, with telemetry off:

```sh
curl -fsSL -o install.sh https://raw.githubusercontent.com/NVIDIA/OpenShell/main/install.sh
less install.sh     # macOS path: brew tap-new, brew install --formula, brew services restart
env OPENSHELL_VERSION=v0.1.8 OPENSHELL_TELEMETRY_ENABLED=false sh install.sh
openshell --version     # openshell 0.1.8
openshell status        # Status: Connected, Server: https://localhost:17670
```

**The Docker driver does not work with Docker Desktop.** Every `sandbox create`, even with no
policy, fails with `ControlSupervisorStartFailed: Docker sandbox exited before supervisor became
ready`, and neither `openshell logs` nor the gateway log says why. The container's own log does
(it is removed at once; poll `docker ps -aq --filter ancestor=<image>` and `docker logs` to catch it):

```
Error:   × Landlock ABI probe
  ╰─▶ Landlock ABI v3 or newer (Linux 6.2+) is required, but Landlock is not
      implemented (kernel lacks CONFIG_SECURITY_LANDLOCK)
```

Docker Desktop's VM kernel (`6.10.14-linuxkit`) has no Landlock. Use the microVM driver instead.
It is opt-in, never picked on its own, and needs `mkfs.ext4` from e2fsprogs:

```sh
# $(brew --prefix)/var/openshell/gateway.toml, add one line under [openshell.gateway]:
#   compute_driver = "vm"
brew install e2fsprogs          # keg-only; the driver finds /opt/homebrew/opt/e2fsprogs/sbin
brew services restart nvidia/openshell/openshell
openshell gateway info          # Compute drivers: vm (openshell-driver-vm 0.1.8)
```

The whole `gateway.toml` on the test machine:

```toml
[openshell]
version = 2

[openshell.gateway]
compute_driver = "vm"
```

Without e2fsprogs: `ProvisioningFailed: mke2fs or mkfs.ext4 not found in the VM driver's search
directories`. The guest kernel is `6.12.109`, with Landlock. The vm driver takes local Docker images.

Undo: remove the line, `brew services restart nvidia/openshell/openshell`.
Uninstall OpenShell: `brew services stop nvidia/openshell/openshell`,
`brew uninstall nvidia/openshell/openshell`, `rm -rf "$(brew --prefix)/var/openshell"`.

## 3. Build the kit and the sandbox image

Get this doc's two files from the repo, then build the kit on the host with the install line from
INSTALL-CODER.md, cross-compiled for the sandbox. `GOARCH=arm64` on Apple Silicon, `GOARCH=amd64`
on an x86 host. `@latest` takes the newest release; for a repeatable build put a commit instead (this doc
was last run with ac52be112d74ed99b8490d7656208e79ddc20a86):

```sh
git clone --depth 1 https://github.com/OneDro1d/onedroid-indie.git
mkdir onedroid-openshell
cp onedroid-indie/docs/openshell/Dockerfile onedroid-indie/docs/openshell/policy.yaml onedroid-openshell/
env GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go install github.com/OneDro1d/onedroid-indie/cmd/onedroid@latest
cp "$(go env GOPATH)/bin/linux_arm64/onedroid" onedroid-openshell/
```

(On a host that is already `linux/arm64`, `go install` puts the binary in `$(go env GOPATH)/bin`
instead.) Then build the image. The Dockerfile starts from OpenShell's default image
(`nvcr.io/nvidia/base/ubuntu:24.04`), installs git, Node and Claude Code from npm, copies the
binary to `/usr/local/bin/onedroid` with mode 0755, and runs as UID 1500. Claude Code is pinned
(`@anthropic-ai/claude-code@2.1.325`) and tmux is on the apt line (step 8):

Tag the image with the kit's commit, so `sandbox create --from` (step 4) names the build you mean:

```sh
docker build -t onedroid-indie-openshell:<commit> onedroid-openshell
docker run --rm --network none onedroid-indie-openshell:<commit> claude --version
# 2.1.325 (Claude Code)
docker run --rm --network none onedroid-indie-openshell:<commit> readlink -f /usr/local/bin/claude
# /usr/local/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe
```

- **The build warns `npm WARN EBADENGINE … required: { node: '>=22.0.0' }, current: { node: 'v18.19.1' }`.**
  Ubuntu 24.04's `nodejs` is 18. The warning is harmless: Claude Code from npm runs as its own native
  `claude.exe`, not under Node (next point).

- **Keep `COPY --chmod=0755`.** Without it a binary the build context held as 0700 stays
  `-rwx------ root`, and inside the sandbox `onedroid` fails with `Permission denied` (exit 126).
- **The network rule names `claude.exe`.** Claude Code from npm is a native binary, not a Node
  script. The rule must name its real path (the `readlink` above), not `/usr/bin/node` and not the
  `/usr/local/bin/claude` symlink. It is the same in 2.1.322 and 2.1.325. Check it again before
  you change the pinned version.

## 4. Create the sandbox

```sh
env OPENSHELL_TELEMETRY_ENABLED=false openshell sandbox create --name indie \
  --from onedroid-indie-openshell:<commit> --policy onedroid-openshell/policy.yaml \
  --env HOME=/home/sandbox/h --env CLAUDE_CONFIG_DIR=/home/sandbox/h/.claude \
  --no-auto-providers --no-tty --detach
openshell sandbox get indie
# Phase: Ready
# WorkloadIdentity: True (DriverResolved) - Resolved workload UID:GID is 1500:1500
# ConfigurationReady: True (ConfigurationAccepted)
openshell sandbox exec -n indie --no-tty -- onedroid version
```

While it creates, the progress shows `Pulling image nvcr.io/nvidia/base/ubuntu:24.04 … Using cached
root disk` and then `Exporting local image rootfs`. It does use your local image: `onedroid version`
names the commit you built.

**Pass `--no-auto-providers`.** `--auto-providers` creates providers from the host's local
credentials, which would bring the host's keys into the sandbox's reach.

The policy gives one network rule, for Claude Code only (`claude.exe`), to `api.anthropic.com:443`
and `platform.claude.com:443` (the `/login` token exchange at `/v1/oauth/token`). It gives none to
`onedroid` (step 9 adds one for an Enterprise plane; the kit's only other host is GitHub, for
`onedroid post` and `onedroid report --pr`, and those are denied here), read-write on `/home/sandbox`, `/tmp` and the pseudo-terminal
devices `/dev/ptmx` and `/dev/pts` (for tmux, step 8), and Landlock as a hard requirement. The kit's
local page (`onedroid ui`) listens on loopback inside the sandbox, which network policy does not
govern; reach it from the host with `--forward <port>` on create.

Network rules hot-reload; filesystem and process rules are fixed when the sandbox is created:

```sh
openshell policy set indie --policy onedroid-openshell/policy.yaml   # ✓ Policy version 2 submitted
openshell policy list indie       # Pending until the next settings poll (about 10 s)
# OCSF: CONFIG:LOADED [INFO] Policy reloaded successfully [policy_hash:…]
```

## 5. Log Claude Code in (a person)

```sh
openshell sandbox exec -n indie --tty -- claude      # then /login: open the link on the host, paste the code back
# OCSF: HTTP:POST [INFO] ALLOWED POST https://platform.claude.com/v1/oauth/token [policy:claude_code_anthropic_api engine:l7]
```

The credential lives only in the sandbox's throwaway `CLAUDE_CONFIG_DIR` and goes with
`openshell sandbox delete indie`. OpenShell's claude-code provider (`--from-existing`) was not used:
it takes the host's own Claude credential.

If the kit's hooks are already in when you log in (step 6 first), the login shell is a session of
its own, with no prompt, and Claude Code writes no transcript for it. Kits from this doc's commit on
record that as "no transcript" on its session end. Kit 737809d and older record two gaps for it
(`transcript not readable as a .jsonl file | usage not counted at SessionEnd`), and `onedroid doctor`
then exits 1; the recorded work session is not affected.

## 6. Install the kit's hooks and record one session

```sh
openshell sandbox exec -n indie --no-tty -- onedroid init --claude --details
# Added or moved to this binary: 11 recording hook(s) in /home/sandbox/h/.claude/settings.json
# (also: the two skills installed, "Claims ask: off", the machine id, and the key that signs the record,
#  ssh-ed25519 …, with the note that it is a file in this home: integrity only, docs/SIGNING.md)
openshell sandbox exec -n indie --no-tty -- onedroid text hash   # optional: the record keeps sha256s, not prompt text (default: short, the first 200 characters; full: whole prompts on disk)
openshell sandbox exec -n indie --no-tty -- git init -b main /home/sandbox/work
openshell sandbox exec -n indie --no-tty -- env --chdir=/home/sandbox/work onedroid init
# (summary) one "Installed …" line for each of the 4 git hooks; "Not opted in yet" until HEAD has .github/valor.yml
openshell sandbox exec -n indie --no-tty -- onedroid doctor
# OK: every hook is installed and runs, and each checked session's record matches Claude Code's transcript.
openshell sandbox exec -n indie --no-tty -- env --chdir=/home/sandbox/work claude -p "List the files here with the Bash tool." --allowedTools Bash
openshell sandbox exec -n indie --no-tty -- onedroid sessions
# 827d7dfc-…  2026-11-16 09:17  2026-11-16 09:17  7  0     <- the work session, 0 gaps
openshell sandbox exec -n indie --no-tty -- cat /home/sandbox/h/.valor/verdicts/827d7dfc-9384-4c13-8ef3-d48f0b892c38.json
# "record_complete": true, "gaps": 0, "commands": [{"command": "ls -la", "exit_code": 0}], "tools_used": {"Bash": 1}
openshell sandbox exec -n indie --no-tty -- onedroid show 827d7dfc
# with text hash:  1  12:34:19  prompt  prompt: sha256:55c0ea8e…
openshell sandbox exec -n indie --no-tty -- onedroid sessions verify 827d7dfc
# OK: every byte of the record and its manifests is signed, in one chain, by that key.
```

What Claude Code tried to reach during the login and the session (OCSF, one line per host):
ALLOWED only `api.anthropic.com` and `platform.claude.com`, from `claude.exe`. DENIED
`raw.githubusercontent.com`, `downloads.claude.ai`, `mcp-proxy.anthropic.com` (retried about ten
times) and `http-intake.logs.us5.datadoghq.com` from `claude.exe`; `github.com` from
`/usr/lib/git-core/git-remote-http`; `registry.npmjs.org` from `/usr/bin/node`. All on port 443,
reason `transparent_tcp_policy_denied`. The session still completed: none of the denied hosts is
needed for a session.

- A policy that should allow claude.ai connectors or plugin installs needs `mcp-proxy.anthropic.com`
  and `downloads.claude.ai` too.
- claude.ai skill downloads go over `api.anthropic.com`
  (`GET …/api/oauth/organizations/<org>/skills/…/download`), so this policy does not block them.

## 7. Show a denied connection from both sides

```sh
openshell sandbox exec -n indie --no-tty -- curl -sS -m 15 https://example.com
# curl: (7) Failed to connect to example.com port 443 after 4 ms: Couldn't connect to server
openshell logs indie --source sandbox | grep DENIED
# NET:REFUSE [MED] DENIED example.com [reason:policy_dns_ineligible]
# NET:OPEN [MED] DENIED /usr/bin/curl(0) -> example.com:443 [reason:transparent_tcp_policy_denied]
openshell sandbox exec -n indie --no-tty -- onedroid egress
# The kit opened no connections. ... The agent's connections: none named in its recorded tool calls.
```

The supervisor also files a draft policy proposal for each denial (`Flushed denial analysis to
gateway proposals=1`); in the default `manual` approval mode it waits for a person and changes nothing.

## 8. Run Claude Code in tmux

A session started with `openshell sandbox exec` ends with that exec. Started in tmux, it lives in
the sandbox and you attach to it when you want:

```sh
openshell sandbox exec -n indie --no-tty -- tmux new-session -d -s work -x 200 -y 50 \
  -c /home/sandbox/work "claude --allowedTools Bash"
openshell sandbox exec -n indie --tty -- tmux attach -t work
openshell sandbox exec -n indie --no-tty -- tmux ls
# work: 1 windows (created …)
```

- tmux needs `/dev/ptmx` and `/dev/pts` read-write (they are in `policy.yaml`). Without them it
  fails with `create window failed: fork failed: Permission denied` (exit 1). Filesystem rules are
  fixed at create, so a sandbox made from an older policy must be deleted and created again;
  `policy set` does not add them. `exec --tty` works without them.
- **The folder-trust dialog's default answer is "No, exit".** The first time Claude Code starts in
  a folder, Enter alone exits Claude, and the tmux session with it. Press Down, then Enter. From a
  script: `tmux send-keys -t work Down Enter`, and `tmux capture-pane -p -t work` shows the screen
  (the dialog, or Claude's prompt) without attaching.
- After the trust answer, Claude Code 2.1.325 starts with "auto mode on (shift+tab to cycle)".

## 9. Connected to an Enterprise plane

With `onedroid connect`, the kit sends the record to a OneDroid Enterprise plane after each turn. Uncomment the
`onedroid_plane` rule at the end of `policy.yaml`, put your plane's host in it, and load it
with `policy set` (network rules hot-reload). It lets only `/usr/local/bin/onedroid` reach that
host on port 443:

```yaml
  onedroid_plane:
    endpoints:
      - host: <your-plane-host>
        port: 443
        protocol: rest
        enforcement: enforce
        access: full
    binaries:
      - path: /usr/local/bin/onedroid
```

Run on 16 Nov with a test plane (its host shown as `<your-plane-host>`):

```
NET:OPEN [INFO] ALLOWED /usr/local/bin/onedroid(0) -> <your-plane-host>:443 [policy:onedroid_plane engine:opa]
HTTP:POST [INFO] ALLOWED POST https://<your-plane-host>/agent-record/v1/enrol
```

Then `onedroid connect https://<plane> odenr_…` inside the sandbox, as in
[INSTALL-CODER.md](INSTALL-CODER.md). The enrol code is a credential and is used up on enrol: keep
it out of logs and chats. A code given as an argument is visible to other processes in the
sandbox while connect runs (whether OpenShell's logs keep exec arguments was not checked). A kit from this doc's commit on also takes `-` for the code and
reads it from stdin; whether `openshell sandbox exec` passes stdin through was not tried. Without the rule every sync is denied, the batches stay in
the sandbox, and `onedroid connect` shows the failed attempts; nothing is lost. `onedroid sync`
delivers anything the hooks did not.

## 10. After a reboot or a gateway restart

A restart of the gateway stops the sandbox's microVM without a clean shutdown. That ends every
process in the sandbox and clears `/tmp`, so tmux sessions are gone. What had reached the
sandbox's disk stays: the Claude login, the hooks, the record and the plane link.

**What had not reached the disk is lost.** The guest keeps written data in memory for up to 30
seconds before writing it out (`vm.dirty_expire_centisecs = 3000`). On the 17 Nov run, on kit
ac52be1, a restart 16 to 24 seconds after a session's last writes left that session's record (`.jsonl`,
`.manifests.jsonl`, `.sigs`) and Claude Code's own transcript as 0-byte files, while `.seq` still
said 5. The two sessions that had ended a minute earlier came back intact, and still verified.

- Kits from this doc's commit on write each hook's record files to disk before the hook returns
  (fsync): the record, its manifests, signatures and counter, the session-ended marker, alerts,
  claims and usage rows. So the record survives a restart. Claude Code's transcript is Claude Code's, and the
  kit cannot make it sync, so a transcript can still come back short.
- `onedroid doctor` names a session whose record holds fewer entries than were recorded for it ("holds 0 of the
  5 entries recorded"), and so does `onedroid sessions verify` for that session. Older kits left it out of
  `onedroid sessions` with no word.
- Once you know of a lost session (one lost on an older kit, say),
  `onedroid sessions accept-loss <id>` turns doctor's problem into a note, so doctor exits 0 again.
  Entries recorded after the loss keep it accepted. A further loss in that session is a problem again.
  The record is not changed, and `sessions verify` still names the loss.
  What is stored is only the number lost: if you restore a record by hand, delete its `.loss-accepted`
  file, or a later loss of the same number would stay a note.
- Before a planned restart, let the agent finish its turn and wait half a minute, or end the
  session first.

```sh
brew services start nvidia/openshell/openshell     # if it is not running; it starts at login
openshell status
openshell sandbox list                             # wait until indie is Ready
openshell sandbox exec -n indie --no-tty -- onedroid doctor        # exit 0, or exit 1 naming only sessions lost before this kit
openshell sandbox exec -n indie --no-tty -- onedroid connect       # if step 9 connected it: "Connected to https://<plane>"
openshell sandbox exec -n indie --no-tty -- claude -p "say ok"     # a reply, not "Not logged in"
```

For 10 to 40 seconds after a restart (about 35 s on 17 Nov), `sandbox exec` may fail with "sandbox is owned by gateway
replica ... advertises no peer endpoint" and then "not ready (phase: Provisioning)". Both clear by
themselves. Then start tmux again (step 8) and run `onedroid sync`.

## 11. Remove

```sh
openshell sandbox exec -n indie --no-tty -- onedroid uninstall --claude   # the only safe way to remove the fail-closed hooks
openshell sandbox exec -n indie --no-tty -- onedroid disconnect           # if step 9 connected it
openshell sandbox delete indie
```

`onedroid disconnect` forgets the plane in the sandbox but does not revoke the machine's credential:
ask the plane's operator to revoke it there.
