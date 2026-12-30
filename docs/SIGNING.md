# The signed session record

Every time the recorder appends to `sessions/<id>.jsonl` (and to `<id>.manifests.jsonl`), it adds one line to
`sessions/<id>.sigs`. The append and the line happen under the same session lock.

## What a line says

Each line is JSON `{"line", "key", "signature"}`. `line` is the signed text:

```
onedroid-session-sig/1 session=<id> seq=<first>..<next> record=<offset>+<length>:sha256:<hex> manifests=<offset>+<length>:sha256:<hex> prev=sha256:<hex>
```

- `record` and `manifests` name the exact bytes this append added to each file: where they start, how many, and their
  sha256.
- `prev` is the sha256 of the previous line's text (64 zeros on the first line). The lines therefore form one chain.
- `signature` is an SSH signature (SSHSIG, namespace `onedroid-session`) over `line`. It is made with this home's
  ed25519 key, `<home>/passlist.key`. `onedroid key` prints that key as `ssh-ed25519 …`.

## Checking it

- `onedroid sessions verify <session> [--key "ssh-ed25519 …"]` checks every line: the signature, the key, the chain,
  and each range's hash against the files. It also says which bytes no line covers. It exits 0 only when every byte of
  both files is covered.
- With no OneDroid code, one line checks like this:

  ```
  echo 'agent namespaces="onedroid-session" ssh-ed25519 AAAA…' > allowed_signers
  jq -j .line   <one .sigs line> > line        # -j: no newline after the text, it is not part of what was signed
  jq -r .signature <one .sigs line> > line.sig
  ssh-keygen -Y verify -f allowed_signers -I agent -n onedroid-session -s line.sig < line
  ```

  `jq -r .line` adds a newline, and the check then fails.

  The range hashes check with `tail -c +<offset+1> <file> | head -c <length> | sha256sum`.

## What Indie itself uses it for

`onedroid verdict`, the check at the end of a turn and `onedroid claims hash` take a command and its output from Claude Code's
transcript only when they hash to what this record holds, in the part after the last break in its signatures. An entry or a
manifest no valid line covers backs nothing. An entry can still count against a claim ([PRODUCT.md](PRODUCT.md), B1).

`onedroid witness` shows only entries that valid lines cover as evidence. `onedroid claims bundle` and `onedroid claims snapshot` warn
when such lines do not cover every byte of the record they hash ([PRODUCT.md](PRODUCT.md), B4).

## What it proves, and what it does not

- **It proves** that nobody without the key changed, reordered or inserted bytes after the recorder wrote them. Whoever
  holds the key could have. Bytes added by hand are named as not covered.
- **It does not prove who held the key.** The key is a file in the agent's own home, and the agent's user can read
  it. An agent with a shell can therefore write and sign a record of its own. Call it **integrity only** until the
  signer is out of the agent's reach (below).
- **Cutting the end** off the record, its manifests and the `.sigs` together cannot be seen locally. The plane's copy
  and its seals show that.
- The plane does not take `.sigs` yet. It stores canonical events, not the raw bytes, so the line signatures check
  against the local files only.

## Replacing the key

`onedroid key rotate` makes a new key and deletes the present one. Each change is one line of `<home>/signing-keys.jsonl`, JSON
`{"line", "old_signature", "new_signature", "last"}`. `line` is the signed text:

```
onedroid-key-change/1 at=<time> old=<base64> new=<base64> last=sha256:<hex> prev=sha256:<hex>
```

- `old` and `new` are the public keys, as `onedroid key` prints them, without `ssh-ed25519`. Both keys sign `line` (SSHSIG, namespace
  `onedroid-key-change`).
- `last` names, for each session that had signed lines, the sha256 of the text of its last one. The log of changes is among them, under
  a hashed name. `line` holds the sha256 of that list as compact JSON with sorted keys.
- `prev` is the sha256 of the previous change's text (64 zeros on the first one). The last change has to bring the key that the
  home has now.

A signed line of an earlier key counts only up to the one that `last` names for its session. Each signed line holds the hash of
the one before it, so that one hash stands for all lines up to there. Somebody with a copy of the earlier key can therefore
add nothing to a session, change nothing in it, and make no new one.

While the change is made, the new key stands in `passlist.key.next`, and the hooks of running sessions wait for it to go. A change
that was stopped halfway is finished by the next hook when its line is written and no line was signed since the ones it names. Else
it is dropped: the earlier key stays in force, all that it signed still verifies, and `onedroid key rotate` can be run again. One
that a hook can neither finish nor drop, and anything else under that name, holds up no session: it is recorded with the key that
is there, and `onedroid doctor` names what is in the way.

An earlier key is refused as a witness (`onedroid witness --key`, `onedroid record witness --key`) as the present one is: each key
that the list names, and each that signed a line in this home.

`onedroid key` and `onedroid doctor` say so when the list does not hold, when it is gone though the log of changes says that the key
was replaced, and when the home has an earlier key again after the newer one signed. A further change is refused then, but for a list
that is gone.

What it does not do: a program that runs as you can read the new key too. A pass list or a claims folder that the earlier
key signed still names that key, and nothing in it says when it was signed.

## The key at enrolment

`onedroid connect` sends the key as `public_key` with the enrol code. A plane that binds keys answers it back, and the
kit then says the key is recorded for the member the code was minted for. A plane before key binding ignores the
field, and the kit says the key is not bound there. Recording who minted the code is the plane's part.

## Text modes

`onedroid text short|full|hash` (per home) sets how much of the free text each summary keeps. Free text means a
prompt, the agent's last message, a tool call's input, an error and a denial reason. `short`, the default, keeps the
first 200 characters. `full` keeps all of it (up to 262144 characters, then "…"), so whole prompts are on disk, and
secrets are still redacted at any position. `hash` keeps `sha256:<hex>` of the text instead; for a prompt, the hash
equals its manifest's `sha256_whole`. `onedroid hash-text on|off` is the older form: `text hash` and `text short`.
The record is signed the same way in every mode, whatever a summary holds. Syncing to a connected plane sends at most
the first 511 characters of a summary. A claims folder made with `--with-record` holds a copy of the record as it is
(a cut copy would no longer verify), so in `full` mode `onedroid evidence push <folder>` sends whole texts.

The rest of this section is about hash mode.

It covers the record and therefore what the plane receives. It does not cover:

- Claude Code's own transcript;
- the claims and verdict files in the home;
- the hosts a tool call names (`hosts`);
- the short labels Claude Code sends: a sub-agent's `type=`, a session's start `source=` and end `reason=`, a changed
  settings file's path.

A credential alert in `alerts.jsonl` keeps no excerpt with hash text on: only the rule, where it was seen and the tool.

A short text's sha256 can be guessed by trying candidate texts. It hides the text from a reader, not from someone who
already has a candidate.

## Moving the signer out of the agent's reach (design, not built)

The hooks run as the agent's user, so any key they can read, the agent can read too. The signer has to be a
different principal that the hooks ask to sign:

1. **A signer under its own user.** Run a small `onedroid signer` as another Unix user that holds the key in its own
   0700 home. It listens on a Unix socket that the agent's user may connect to but not read beyond.
   - The recorder sends it the text of each line, and it answers the signature.
   - It signs only `onedroid-session-sig/1` lines whose ranges it has checked against the files itself: it reads the
     session files, and the agent's user cannot change what it already hashed. It keeps its own chain head, so it
     never signs a fork or a rewrite.
   - With this, a signature means "the record as the signer saw it when it was written". The agent can still choose
     what to append, but not rewrite what was signed.
2. **A key in Vault (transit, ed25519) or a cloud KMS** behind the same socket. The signer holds a token that the
   agent's user cannot read, and the key never exists as a file. This gives rotation and an audit log of every
   signature.
3. **OpenShell.** The agent runs in the sandbox, while the signer runs on the host or in a second sandbox. The policy
   allows only the socket. This is the same split, enforced by the sandbox rather than by Unix users.

Every option needs the same two things from the kit:

- a `signer` setting in config.json (a socket path) that `signAppend` uses instead of `passlist.key`;
- refusing to sign rather than falling back to the file when the socket is set but answers nothing.

The public key the plane binds at enrolment is then the signer's.
