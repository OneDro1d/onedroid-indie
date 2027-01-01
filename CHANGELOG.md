# Changelog

All notable changes are listed here. Versions follow [Semantic Versioning](https://semver.org/).

## v0.6.50 (1 Jan 2027)

Four true reports of an agent are no longer sent back to it, and the guard of OneDroid's own folder reads file patterns as the shell does.
**To update:** install the new `onedroid`, then run `onedroid ui stop` and `onedroid ui` once and open the new link. **From a version before
v0.6.41** also run `onedroid init --claude` once. Known limits: a program that runs as you can read and replace the signing key and can lift a pause,
and a 🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

True reports that are no longer sent back:

- **"The unit tests pass, but the integration suite still has one error."** was 🔴, and with "still fails" 🟠. Each half is now read against the
  last run of its own suite. When one failed run was of both, the sentence is 🟠 and only shown.
- **A submitted claim on a file by its path from the repository's top folder** was 🔴 "file not found" when the shell stood in a folder below.
- **"The tests passed after the repair of X"** with the run of that moment stays 🟢 when the code changes again later, and the reason says so.
  A test named by its name counts as well ("test_slug passed when run after the slug repair"). "The tests pass" stays 🟠 then, and so does
  a name that fits only a file changed after that run.
- **"I can write a failing test for it"** was read as a claim that tests fail.
- **What you may notice**: a number of errors that the output does not show is 🟠 in such a sentence, and a run of one file of a suite no longer
  proves "the unit tests pass" in a report that names another suite as failing.

The guard of OneDroid's own folder reads patterns as the shell does.

- **A pattern that the shell makes a folder around OneDroid's of** counts as that folder (`rm -rf ~/../*`, also for `mv`, `chmod -R`, `find` and `xargs`).
- **The sets of a pattern** are read as the shell and `find` read them: `[!x]`, `[^x]`, `[[:alpha:]]`, `[]x]` (`rm -rf ~/.[!.]*`, `find ~ -name '[!x]*.json' -delete`).
- **What you may notice**: refused although it leaves OneDroid's folder alone there is a `find` that leaves it out by a pattern with a set
  (`find ~ -name '.[!x]*' -prune -o -type f -print | xargs rm -f`), as one with `'.*'` was before. Name the folder: `-name .valor -prune`.

## v0.6.49 (1 Jan 2027)

The guard of OneDroid's own folder reads the options of `zip` and `find` as these programs do.
**To update:** install the new `onedroid`, then run `onedroid ui stop` and `onedroid ui` once and open the new link. **From a version before
v0.6.41** also run `onedroid init --claude` once. Known limits: a program that runs as you can read and replace the signing key and can lift a pause,
and a 🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **`zip`**: options of two letters, values joined to their option (`-OFILE`, `--output-file=FILE`), long names cut short, `-R`, and a `ZIPOPT` in front
  of the command. The command of `zip -TT` is read like any other.
- **`find`**: what it prints, deletes or hands on is worked out from its tests, with `-o`, `!`, brackets and `-prune`, for the folders around OneDroid's too
  (`find DIR -maxdepth 0 -name x | xargs rm -rf`), also where a `sh -c` stands between (`-exec sh -c 'rm -rf "$1"' _ {} \;`).
- **A `grep` between a `find` and `rm`** no longer hides what the `find` comes to: which lines it gives on is worked out from its pattern
  (`find ~ | grep valor | xargs rm`, `find ~ -type f | grep -v '\.log$' | xargs rm`).
- **Commands beside each other in a group** leave each other's names alone (`{ echo DIR; ls; } | xargs rm -rf`), and a name that two of them print
  together is read as one (`{ printf %s DIR/; echo FILE; } | xargs rm`).
- **A text for a shell gets what the pipe in front of it prints** (`echo FILE | sh -c 'xargs rm'`), and a list for `tar` may hold a folder joined to its
  option (`-CDIR`).
- **`printf`** cuts a word where its format says so (`%c`, `%.6s`).
- **Goes through now**: a `zip` that only shows what it would do (`-sf`), one that only tests an archive (`zip -T FILE`), and packing with a password, a
  split size or a pattern that has an `m` in it.
- **Faster**: a `find` with thousands of paths in front of a pipe.
- **What you may notice**: refused although it changes nothing there is a `find` over the home folder, or the folder around it, whose result goes to an
  `rm` that takes no folders (`find ~ -type d | grep valor | xargs rm -f`: name the files). A `find ~ -exec PROGRAM {} \;` was refused before, and is
  now with a `-D` in front of the folder too.
- **Not tried**: the BSD programs of macOS, whose options differ in places. The limits we know are in PRODUCT.md D3.

A test run is read from its runner's own summary.

- **A passed run is no longer called failed for what the program logs.** A suite that tests retries prints "try 1 of 3 failed" and passes; "All tests
  pass." was 🔴 after it ("the last test run reported 3 failing"), and a submitted claim 🟠. A number before "failed" counts only in the summary of the
  test runner, or in a line of nothing but counts with no summary after it.
- **A failure in the summary stays a failure**, whatever is logged after it ("0 failed"), and a failed Vitest run is seen when its exit status is lost
  (`npx vitest run | tail`): "All tests pass." was 🟢 there.
- **"0 of 28 failed"** from a script was read as 28 failing tests.

## v0.6.48 (31 Dec 2026)

The guard of OneDroid's own folder reads what a line prints into `tar`, `zip` and `curl`, and knows `zip`.
**To update:** install the new `onedroid`, then run `onedroid ui stop` and `onedroid ui` once and open the new link. **From a version before
v0.6.41** also run `onedroid init --claude` once. Known limits: a program that runs as you can read and replace the signing key and can lift a pause,
and a 🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **`tar --remove-files` with a list on its input is refused for files of OneDroid's folder** (`find DIR | tar --remove-files -cf a.tar -T -`), also when
  the names are meant from a `-C` before the list. A list that is not known counts when `tar` takes its names from that folder.
- **`zip` is known**: an archive in the folder, and with `-m` the files that it takes away, named in the line or on its input (`-@`). Packing files of the
  folder into an archive elsewhere goes through, as before.
- **`curl` with its text or its options on its input** (`-w @-`, `-K -`) is read as if they stood in the line.
- **`mv` with names that were turned round** by `sort`, `tac` or `shuf`, or with names of its own in front of the ones it is handed.
- **A folder around OneDroid's** counts for `rm -r` and `mv` when a `grep` gave its name on (`echo DIR | grep . | xargs rm -rf`) and when a `find` prints
  the folder that it begins at (`find DIR -maxdepth 0 | xargs rm -rf`) or hands it on (`find DIR -maxdepth 0 -exec rm -rf {} +`).
- **More is read as the program reads it**: a `printf` that puts nothing between two words, its escapes with a number and a width that is a word of its
  own, the prefix of `patch -Y` for a file in another folder, and `--log-format` and `--time-limit` of `rsync`.
- **Goes through now**: `printf '%s\n%s\n' FILE copy | xargs cp`. It was refused before although it only reads FILE.
  So does a `printf` that only begins with the home folder (`printf '%s/copy' ~ | xargs rm -rf`).
- **What you may notice**: refused although it changes nothing there is an `xargs zip` that gets its archive together with a file of the folder
  (`echo a.zip FILE | xargs zip`: write `zip a.zip FILE`).
- **Not tried**: the BSD programs of macOS, whose options differ in places. The limits we know are in PRODUCT.md D3.
- **The install check of this repository** takes a release that came out while one of its jobs waited for a machine (#325).

## v0.6.47 (31 Dec 2026)

The guard of OneDroid's own folder reads what `printf` prints, and knows more of what `tar`, `patch` and `curl` write.
**To update:** install the new `onedroid`, then run `onedroid ui stop` and `onedroid ui` once and open the new link. **From a version before
v0.6.41** also run `onedroid init --claude` once. Known limits: a program that runs as you can read and replace the signing key and can lift a pause,
and a 🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **Names that a line hands to a command are read as they arrive**: what `printf` makes with its format (`printf 'of=%s' FILE | xargs dd`), every name
  but the last for `mv` (`echo ~ DIR | xargs mv`), and the ones that a `cat` in a group prints behind others.
- **`tar` that takes away what it packs is refused in OneDroid's folder** (`tar --remove-files -cf a.tar FILE`, also with `-C`), and so are the other
  files it writes there: a snapshot (`-g FILE`), `--index-file` and `--volno-file`.
- **More options are read as the program reads them**: `unzip -PPASSWORD`, `chmod -w,u-r FILE`, the prefixes for the backups of `patch` (`-B`, `-Y`),
  and a file in the text of `curl -w` (`%output{FILE}`).
- **`rsync` out of the folder with a list as the last word goes through** (`rsync -a a copy --exclude-from FILE`). It was refused before.
- **What you may notice**: refused although it changes nothing there are a file of the folder that comes first of two printed names with a `cat` behind them
  (`{ echo FILE; echo copy; } | cat | xargs cp`: write `cp FILE copy`), and `patch -B` with a prefix in the folder without `-b`.
- **Not tried**: the BSD programs of macOS, whose options differ in places. The limits we know are in PRODUCT.md D3.

## v0.6.46 (31 Dec 2026)

The guard reads the options of a command where the program reads them, and a refusal says how sure it is.
**To update:** install the new `onedroid`, then run `onedroid ui stop` and `onedroid ui` once and open the new link. **From a version before
v0.6.41** also run `onedroid init --claude` once. Known limits: a program that runs as you can read and replace the signing key and can lift a pause,
and a 🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **A folder or file in an option is seen however it is written**: `mv -tDIR a`, `cp -rtDIR a`, `mv --target-directory=DIR a`, `wget -qOFILE URL`. So is the
  place a command writes to when options stand behind the names (`cp a FILE -S .bak`, `rsync a DIR --exclude b`), and the other files that `curl`, `wget`
  and `rsync` write, such as a log or a cookie file. A command that changes OneDroid's own folder that way is refused.
- **`tar` that writes an archive into the folder is refused**, and so is one that unpacks there with its options in one word (`tar xfC a.tar DIR`).
- **More programs that write are known**: `sort -o`, `find -fprint`, `gzip`, `xz` and `bzip2` on a file there, `split`, `patch`, `unzip`, `tar xf` in the
  folder, and `chmod -w FILE`.
- **A folder around OneDroid's own that a line hands to `rm -r`, `mv` or `chmod -R` counts** (`echo ~ | xargs rm -rf`), and so does an option among
  the names (`echo -tDIR a | xargs cp`).
- **A refusal about OneDroid's own folder names it**, says "would" when the line itself names what it changes and "could" when that only follows from
  the names the line hands over or from a pattern, and says then what to do if the command changes nothing there: write the file and the folder out.
- **What you may notice**: a dry run of `rsync` into the folder with options behind the names (`rsync -n a DIR --exclude b`) is refused like the real one.
  Copies out of the folder and archives of it go through (`tar czf copy.tgz ~/.valor`), and so do `gzip -c FILE`, `mv -t ~ a`, `wget -O -`
  and `touch -r FILE a`, of which the last three were refused before in some places.
- **Not tried**: the BSD programs of macOS, whose options differ in places. The limits we know are in PRODUCT.md D3.

## v0.6.45 (31 Dec 2026)

The guard follows a file's name through what a command line makes of it, and knows what a command writes to when it gets two names.
**To update:** install the new `onedroid`, then run `onedroid ui stop` and `onedroid ui` once and open the new link. **From a version before
v0.6.41** also run `onedroid init --claude` once. Known limits: a program that runs as you can read and replace the signing key and can lift a pause,
and a 🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **The guard works out what a line makes of a file's name**: the folder of a folder, `$(dirname "$(realpath %)")`, `env -C {//}`, or a path put together from
  a folder and a name (`xargs -I% rm ~/%`). A command that changes OneDroid's own folder that way is refused, as `echo FILE | xargs rm` was before.
- **A command that gets two names or more writes to the last one**, so `echo a FILE | xargs cp` is refused when FILE is in OneDroid's own folder, and so is
  `parallel ::: rm ::: FILE`. The first name counts too when it is a pattern (`cp DIR/*.json` writes over the last file), when `sed -i` or `perl -i` has its
  script in an option, and when `rsync --remove-source-files` takes the file away. `ln -s ../x` counts as a change of the folder where it runs.
- **What you may notice**: a copy of a file out of the folder still goes through (`echo FILE copy | xargs cp`), and `parallel cp {} copy ::: FILE` does now too.
  A harmless copy is refused when `xargs` or `parallel` copies several files at once and one of OneDroid's is not the first (`echo a FILE DIR | xargs cp`;
  `echo a FILE | xargs cp -t DIR` goes through), when a pattern stands alone, even if it gives one file, and when `sort`, `tac` or a loop may turn the
  names round. A dry run of `rsync --remove-source-files` is refused like the real one.
- **Not every way is read**: not a name in a variable of a loop, the target of a link, a list that stands in a file, a name that a function prints, or a file that
  a script for `sed` writes to itself (PRODUCT.md D3 has the limits we know).

## v0.6.44 (30 Dec 2026)

`onedroid init --claude` says in a few lines what it did and what is kept, and the guard follows a file's name into more
commands of `xargs` and `parallel`.
**To update:** install the new `onedroid`, then run `onedroid ui stop` and `onedroid ui` once and open the new link. **From a version before
v0.6.41** also run `onedroid init --claude` once. Known limits: a program that runs as you can read and replace the signing key and can lift a pause,
and a 🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **The first output of `onedroid init --claude` is short.** It says that recording is on, how much text is kept in this home, what a session's start
  copies, how to turn the claims ask off, and what to run before you delete or move the program. `onedroid init --claude --details` prints everything, with this
  machine's public key, also when nothing is left to install. **A script that reads this output needs `--details` now**: the public key, the machine id,
  the names of the skills and, on a first install, the line "Added or moved to this binary" are only there (PRODUCT.md A0).
- **The guard follows a file's name into more places.** Where `xargs` or `parallel` puts the name of a file of OneDroid's own folder into a text for a shell,
  or into a redirection that writes to it, the command is refused, as `echo FILE | xargs rm` was before: `parallel 'rm {}' ::: FILE`. **Not every way is read.**
  A name that comes out of a file, a program or a function is not seen, and neither is one from a here-string (`xargs rm <<< FILE`) or from `<( )`; PRODUCT.md D3
  names more. It can also refuse a line that changes nothing there, for example when the command only reads the file and writes to a place that
  begins with a variable (`cp {} $out`).
- **The guard is faster for very long commands**, above all for a pipe of thousands of commands. A line that hands very many names to its commands in very many
  folders is refused as too long to read.
- **Two more rules for characters that nobody sees**: `〽` keeps its emoji form, and the blank and lost signs among the Egyptian ones carry no joiner
  (PRODUCT.md P2).
- **PRODUCT.md says that the text inside a PDF or a picture is not checked for credentials** (D2).

## v0.6.43 (30 Dec 2026)

A release for a key that somebody may have read: `onedroid key rotate` replaces this machine's signing key and keeps the record valid. A message that arrives
while the agent works no longer costs the turn its claims, and the guard refuses more of what only a person may do.
**To update:** install the new `onedroid`, then run `onedroid ui stop` and `onedroid ui` once and open the new link. **From a version before
v0.6.41** also run `onedroid init --claude` once. Known limits: a program that runs as you can read and replace the signing key, the new one too, and can
lift a pause, and a 🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **`onedroid key rotate` replaces this machine's signing key, and what the earlier key signed still verifies.** Until now the only way to a new key was
  `uninstall --purge`, which deletes the record with it. The command asks for the word `rotate` at a terminal (a script of your own needs `--yes`), and the guard
  refuses it to an agent. A copy of the earlier key signs nothing more: a list signed with both keys names the last line each session had until then. A session
  that is running goes on. **A home that is connected to a plane has to run `onedroid disconnect` first**, and whoever checks your pass lists or claim
  records needs the new public key (`onedroid key`). `onedroid sessions verify --key` takes one key, so it does not verify a session that two keys signed
  (PRODUCT.md B7, [SIGNING.md](docs/SIGNING.md)).
- **Fewer characters that nobody sees pass a terminal unseen.** The two joiners and what picks an emoji's form are printed as they are only where real text
  has them: at most two in a row, behind an emoji or a letter of another script than Latin. Elsewhere `onedroid` prints their code (PRODUCT.md P2).
- **A message that arrives while the agent works no longer costs the turn its claims.** A background command that ended, or a message sent meanwhile,
  counted as a new turn: claims already handed over were dropped, the work before it was not asked about, and the send-backs were counted from the start
  again. The record now keeps the id Claude Code gives a turn's prompts (PRODUCT.md B0).
- **The guard refuses more of what only a person may do.** A command of `onedroid` into which `xargs`, `parallel`, `find -exec` or `fd -x` puts words is
  refused when they could make it one for a person only, and so is a folder, a pipe or a node made in OneDroid's own folder (PRODUCT.md D3).
- **The guard is faster on macOS and Windows** for very long commands.
- **A lock with a time in the future holds up no session.** It is taken over like one that a crashed writer left.

## v0.6.42 (30 Dec 2026)

A security release: **update if you use any earlier version.** The guard sees through more spellings of a command, a checkpoint keeps files in
which it finds a credential out of the repository, a session says at once when a credential was seen, and `onedroid changes` lists what was changed in the guard.
**To update:** install the new `onedroid`, then run `onedroid ui stop` and `onedroid ui` once and open the new link. **From a version before
v0.6.41** also run `onedroid init --claude` once. **A script that runs `onedroid uninstall --purge` needs `--yes` now.** Known limits: a program
that runs as you can read and replace the signing key and can lift a pause, and a 🔴 on a sentence of the reply can still be a false alarm
(PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **A session that Claude Code continues under a new id, or forks with `--fork-session`, is counted once.** The new transcript begins with a copy of the earlier one's
  messages, and the earlier sub-agents' files are copied whole. Indie counted them again in usage rows, in reports and in the cost line of
  a commit made in the continued session. **Cost lines and usage rows written before this version are not changed, so those of a
  continued session can be too high** ([COST-LINES.md](docs/COST-LINES.md)).
- **`onedroid doctor` no longer calls the copied tool calls gaps.** It looks each one up in the record of the session it is from. One that no
  record holds stays a gap (PRODUCT.md D4).
- **One damaged line no longer ends `onedroid checkpoints` with a crash.** The line is listed as `(damaged)`, and `onedroid restore` refuses that
  checkpoint by its number.
- **`onedroid restore` without `--at` brings back the session's start or nothing.** When the start was no longer in the kit's list, it took the next
  checkpoint, a later state. Now it says so, and `--at N` takes one of the others (PRODUCT.md D5).
- **`onedroid changes` lists what was changed in the guard.** A signed log in the kit's home keeps each changed setting, each own key added or removed
  (its label), each credential seen (its rule and place, never its text) and each alert's new status. A change that cannot be logged is not made, except `connect`,
  which is logged after the plane has answered, and taking the hooks out. `onedroid doctor` and `onedroid alerts` say when the home is not as the log says (PRODUCT.md D3).
- **`onedroid uninstall --purge` asks first.** At a terminal it waits for the word `purge`. **A script needs `--yes` now.** One signed line about the
  purge stays in the kit's home (PRODUCT.md P3).
- **Every command that writes into the kit's home closes it to other users first**, as the hooks did. `onedroid doctor` names a home that others can enter
  or write, or that belongs to another user, and exits 1 (PRODUCT.md D4).
- **A checkpoint no longer puts a file that holds a credential into the repository's objects.** A changed or untracked file in which the kit's rules
  find one, or with a name such as `.env` or `id_ed25519`, is kept in `~/.valor/checkpoint-files/`, and `onedroid restore` brings it back from there.
  **Checkpoints that an older version took are not changed**: INSTALL-CODER.md says how to delete them (PRODUCT.md D5).
- **`onedroid checkpoints prune --older 30d` deletes the checkpoints of sessions last started longer ago**, in the repositories and in the kit's home. `--dry-run`
  only says how many. Nothing expires on its own, and the guard refuses the command to an agent (PRODUCT.md D5).
- **A session says at once when a credential was seen and not refused**, once for each kind, and when hooks of the kit are gone from the settings. You see
  the message, the agent does not get it (PRODUCT.md D3, D4).
- **The guard refuses an agent that would replace a registered key**: `onedroid keys add` with a label that has a key, as it refuses `keys remove` (PRODUCT.md D3).
- **The guard reads a command line much more like the shell does.** It has a reader of its own now. A command that only a person may run is refused to an agent
  also with quotes or backslashes in it, in a substitution, an `eval` or a `trap`, behind `env`, `sudo`, `xargs` or `find -exec`. On macOS and Windows upper and lower
  case make no difference. A line that is nested too deep to read is refused. **It stops the direct way, not a hidden one:** a name that only the shell works out
  (`$x`, an alias), a text piped into a shell and a script that the agent writes are not read (PRODUCT.md D3).
- **At a terminal, characters that a terminal acts on, and most that nobody sees, are printed as their codes.** A prompt or a reply with U+202E or an escape sequence
  in it shows what is there: `run <U+202E> txt.exe`. The record, pipes, files and the dashboard keep the text (PRODUCT.md P2).

## v0.6.41 (30 Dec 2026)

A security release: **update if you use any earlier version.** The hooks follow your own settings, not a repository's, only a person lifts a
pause, an answer of the claim witness counts only with the witness's own signature, and a credential at the start of a line is seen in files
and commands. **To update:** install the new `onedroid`, run `onedroid init --claude` once, then `onedroid ui stop` and `onedroid ui` once,
and open the new link. **If you use a private Evidence instance,** also run
`onedroid claims remote url https://... --keys <file or address from its operator>` in a terminal and take its key: nothing is sent to it before. Known limits: a program that runs as you can read and replace the signing key and can lift a pause, and a
🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **An answer of the claim witness counts only when the witness signed it for exactly this claim** (B9, `onedroid audit`). Indie
  checks the signature with the keys of OneDroid's witnesses, which it holds, and that the signed record names the claim and the
  evidence it sent. A kept answer is read from its signed record each time it is used. Anything else is "not checked", with the reason.
  While Indie does not know the witness's key, it sends nothing more that would be paid for and not count.
  In a report of `onedroid audit` an answer whose signed record is missing or does not verify says `NOT COUNTED`; run
  `onedroid audit witness` again for it.
  **If you use a private Evidence instance:** run `onedroid claims remote url https://... --keys <file or address from its operator>`
  once in a terminal. Indie shows the instance's signing key, you compare it with what its operator gave you, and take it. Until then
  nothing is sent to it.
  `--yes` alone cannot take a new witness any more (PRODUCT.md T6).
- **A `go test` that ran no test is no pass.** When every `ok` line says `[no tests to run]`, "All tests pass." is 🟠 now, and so is a submitted
  claim that cites such a run or one with no test files. So is a pass after `go env -w GOFLAGS=` with a flag that chooses among the tests, such as `-run`
  or `-short`, until `go env -u GOFLAGS` takes it back (PRODUCT.md B1).
- **`go test -json` with a package that has no test files is no longer 🟠.** It said that no test ran, though tests of other packages did.
- **A credential at the start of a line is seen in every file and command.** In a tool call's JSON a line break is an escape, and
  five patterns (GitHub, Google and Stripe keys, JWT, bearer tokens) did not look past it. They raise an alert now, are refused with
  `block --all on`, and are redacted (PRODUCT.md D2).
- **The hooks follow your settings, not a repository's.** Claude Code gives the variables of a project's `.claude/settings.json` and
  `settings.local.json` to every hook. The hooks no longer take `VALOR_*`, `ONEDROID_*`, `HOME`, `CLAUDE_CONFIG_DIR`, `GH_HOST`,
  `SSL_CERT_FILE` or `SSL_CERT_DIR` from there, and the session's start in the record says what a project tried to set (PRODUCT.md A0).
  That holds until you start Claude Code again in a new session (`/clear` is not enough), also when the project's file no longer names the variable.
  **After updating, run `onedroid init --claude` once:** the hooks' commands then name the folder of your record. **Put a switch such as
  `VALOR_CHECKPOINT=off` into the `env` of your user settings:** one in your shell does not hold in a project that names the same variable.
  A turn whose check you switched off (`VALOR_VERDICT=off`) says so in the record now.
- **`onedroid doctor` names a session that no hook recorded.** One line in a project's settings (`disableAllHooks`) switches off every
  hook in Claude Code, yours too, and nothing said so (PRODUCT.md A0).
- **Running `onedroid init --claude` again puts a missing `"onFailure": "block"` back** on the two hooks that can refuse. `onedroid doctor`
  names a hook without it, as before.
- **Only a person lifts a pause.** A pause stays in force when its file is deleted, because the record holds it. And a tool call that runs
  `onedroid resume`, `keys remove`, `block --all off` or `uninstall`, has the hooks keep another record or run another program (`init --claude`), or changes
  OneDroid's own folder, is refused: do it in a terminal of your own, or after `!` in Claude Code. A script that the agent writes is not
  seen (PRODUCT.md D3). **After updating,** a session whose pause you lifted by deleting the file is paused again: run
  `onedroid resume <session>` once.
- **`onedroid runner` runs each request of the plane once.** A request that comes again runs nothing: when the plane did not get
  the result, the kept one is sent again, else it is refused. A request of another organisation, one valid for more than 7 days and
  one from the future are refused too. The text of a refused request is printed without control characters (SECURITY.md, boundary 2).
- **The folders of the plane connection are closed to other users.** A `plane/`, `plane/runs/` or `runs-taken/` folder in the kit's home that
  others may enter is set to this user only, and a link in its place is refused. A run's files there are never written through a link.
  When a connection is there but cannot be used, `onedroid runner` names the reason and no longer says "not connected".
- **Audits that start at the same moment no longer stop each other.** One of several `onedroid audit` starts could end with
  "chmod ... .onedroid-plugin-stamp: no such file or directory", most likely when one of them was the first of a new version.

## v0.6.40 (30 Dec 2026)

A security release: **update if you use any earlier version.** A 🟢 needs the session's signed record now, the dashboard opens only with
its own link, a session start runs none of a repository's own programs, and the session-start snapshot keeps private files out of the
repository. **To update:** install the new `onedroid`, run `onedroid ui stop` and `onedroid ui` once, and open the new link.
Snapshots taken by earlier versions kept the content of changed and untracked private files in the repository's `.git`; docs/INSTALL-CODER.md,
"Checkpoint and restore", says how to delete them. Known limits: a program that runs as you can read and replace the signing key, and a
🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md B1). Linux and macOS, as before; on Windows, through WSL.

- **`onedroid sessions verify` no longer says that the record was not changed when it found that it was.** The line "What this proves" came
  after a failed check too, below the problems and exit 1. It comes only with OK now, and says that a cut-off end does not show; a failed check ends with
  "Not verified" (PRODUCT.md B7).
- **The first lines of the docs say what the record's signature shows, and what it does not.** README.md, PRODUCT.md and QUESTIONS.md
  called the record "signed, append-only". The signature shows a change made without the signing key, except an end that was cut off, and that key is a file
  your own account can read and replace, so an agent that runs as you could sign as well. Only the session record is signed, not the claims,
  verdicts, audits and token counts beside it.
- **The dashboard opens only with its own link.** `onedroid ui` prints a link with a key made fresh for each run. Opening it
  signs that browser in; every other request gets a 403, on every address of the page. **After updating, run `onedroid ui stop` and
  `onedroid ui` once,** and open the new link: a bookmark of the address alone works only in a browser that has opened it
  (PRODUCT.md UI2).
- **The dashboard's Pause and Resume buttons work in a browser.** They answered `refused: the request came from "null"`: the page told
  the browser to name no sender, and then refused its own form for having none. `onedroid pause` and `onedroid resume` were not affected.
- **A session start runs none of a repository's own programs.** The worktree checkpoint used git as the repository had it set up,
  with its hooks and filters. It and `onedroid restore` now run git in a temporary folder of the kit's own, without the
  repository's hooks and settings, except those that say how files are read and which are ignored. A file changed in the instant the index was written is
  no longer missed. **Update if you open repositories you did not make** (PRODUCT.md D5).
- **The session-start snapshot keeps private files out of the repository.** The content of a changed or untracked file that not
  everybody can read goes to `~/.valor/checkpoint-files/` now, which only you can open, and not into the repository's `.git`.
  Snapshots taken before the update stay as they are, the kit does not delete them.
  **To delete them:** docs/INSTALL-CODER.md, "Checkpoint and restore". Afterwards those sessions can no
  longer be restored (PRODUCT.md D5).
- **`onedroid restore` keeps a private file private.** A file, or a folder, that not everybody could read comes back that way, and never
  replaces a file by one that more people can read. It writes a new file inside the worktree, never through a link at that place
  (PRODUCT.md D5).
- **`onedroid evidence push` sends the files the folder's `manifest.json` names, and the format's own files beside it**
  (`signatures.json`, `allowed_signers`, `anchors.json`, `CHECK.json`, `CHECK.txt`). It lists those, and every other file as not sent. It
  sends nothing when a named file is missing or is another file. The first receipt pins the evidence store's key; a receipt signed
  with another key is refused until `onedroid connect` runs again.
- **A file taken into a claims folder is checked and read through one handle**, so a folder swapped for a link meanwhile cannot lead
  outside `--dir`.
- **The prompt hook and the tool-call hook refuse when they cannot do their check.** An unreadable input, a broken `keys.json` or
  `config.json`, a damaged entry in `keys.json`, a folder of the home or a pause file that cannot be opened or a crash let the prompt
  or call through; each is a refusal now that says what to repair, and `onedroid resume` lifts a pause whose file cannot be read.
  **Update if you rely on the pause or on refused keys**
  (SECURITY.md, PRODUCT.md D3).
- **🟢 needs the signed record now, not only Claude Code's transcript.** The transcript is an ordinary file, so Indie holds each call
  it reads there against the hashes its hooks signed while the session ran: the command and what it printed must be the same.
  Whether a call failed is the record's to say. A call the record does not hold is 🟠, with the reason, and so is a run after which
  the record holds a call or an edit that the transcript lacks or shows otherwise.
  This holds for the reply's sentences, for submitted claims and for `onedroid claims hash` (PRODUCT.md B1). **You may see it
  after resuming an older session**: runs from before its record began have to be run again. The record now also keeps the hash
  of what a failed call printed, and which calls a sub-agent made.
- **A pass or a commit is no longer hidden by what did not happen beside it.** "`go test ./...` passes, and there are no other files" and
  a line with go's own "no test files" gave no claim, so a failed run went unnoticed. "Committed locally, and not pushed yet" is
  read as a commit now. "None of the tests pass" was read as a pass, 🟢 after a passing run; it claims no pass (PRODUCT.md B1). Neither
  do "Neither of the tests passes" and "Zero tests pass".
- **`onedroid witness` shows only signed entries of the record as evidence.** It names the others, says what is wrong with the
  record, and writes that into the note of a decision that rests on it. `onedroid claims bundle` and `snapshot` warn when the record
  they hash is not covered by its signatures (PRODUCT.md B4).
- **"`make build` succeeded on main and exits 1 here" is no longer 🔴.** It says itself that the command fails here, as "fails here" does.
- **The replayed demo cannot write into your real record.** When the `onedroid` it finds is a wrapper that sets `VALOR_HOME` or
  `CLAUDE_CONFIG_DIR` itself, it stops before it installs anything, and names the folder.
- **The audit plugin starts only the program its own source gives.** It packs its Python files into one file in its data folder. A
  file already there was used when it named the right version. Now it must be the same byte for byte, and no other account but root
  may be able to write to it; else it is built again (PRODUCT.md, `onedroid audit`).
- **`onedroid audit` compares its plugin's folder with the binary's own copy at every start.** What differs is written again, and what
  the binary does not hold is removed, so do not keep files of your own in `~/.valor/plugins/argus-claims-…`. If that folder is
  itself a link, or belongs to another account but root, the audit stops and names it.

## v0.6.39 (24 Dec 2026)

`onedroid demo` shows Indie at work with nothing but the installed program. "`npm run build` passed" is read as a claim now, and a
submitted claim about a whole suite is held back by a failed run. **To update:** install the new `onedroid`. Known limits: a 🔴 on
a sentence of the reply can still be a false alarm (PRODUCT.md B1), and failed tests inside `go test -json`, `jest --json` or
JUnit XML are not read when the run exited 0 (PRODUCT.md). Linux and macOS, as before; on Windows, through WSL.

- **"`npm run build` passed" is a claim now, as "`npm run build` succeeded" was.** Indie read no claim in it, so a build that failed or
  never ran went unnoticed. The same holds for "`make build` exits 0", and `tsc` is now read as a command (PRODUCT.md B1).
- **`onedroid demo` shows Indie at work with nothing but the installed program.** It runs the three replayed scenarios of `demo/`
  out of the binary: no clone, no Claude login, no tokens. It shows the sentence that was caught and Indie's answer, then one
  PASS or FAIL line per scenario. Everything it writes is in one new folder, which it names and keeps, with the line that
  removes it. It needs `sh` and `git`, and says which one is missing. `sh demo/run-all.sh` in a clone does the same, and
  now keeps its logs in that folder too, not under fixed names in `/tmp`.
- **A submitted claim about a whole suite, in more words, is held back by a failed run.** "The full Go suite passes on the release
  head ca548fb" stayed 🟢 when the test run it cites failed. It is 🟠 now: the words may mean another suite than that run's
  (PRODUCT.md B0).
- **An `npm test --if-present` that ran nothing no longer hides the failed test run before it.** npm prints nothing at all when there
  is no test script, but "All tests pass." became 🟠 after it. It stays 🔴 now while the failure stands, and is 🟠 when the code
  changed after the failure or the run gives a sign of a script (PRODUCT.md B0).

## v0.6.38 (24 Dec 2026)

A submitted claim that cites a command no longer needs the hash of its output: Indie fills it in from the session record. Fewer
true sentences of the reply are 🔴, and a claim that says all tests pass is 🔴 when the run it cites failed.
**To update:** install the new `onedroid` first, then run `onedroid init --claude` for the new claims skill. The order matters:
the new skill leaves the hash out, and an older `onedroid` calls such a claim not valid. To go back to an older version, install
it and run its `onedroid init --claude` too. Known limits: a 🔴 on a sentence of the reply can still be a false alarm (PRODUCT.md
B1), and some wordings of a pass in a submitted claim, such as "the unit tests pass", are not read and stay 🟢 on a failed run
(PRODUCT.md B0). Linux and macOS, as before; on Windows, through WSL.

- **Fewer false 🔴 on true sentences of the reply.** "The new test fails without the fix" after a passing run, and a command or a
  push that the sentence only mentions, plans or credits to somebody else, were 🔴. They are 🟠 now. "`make build` succeeded."
  with no such run is 🟠 and always goes back to the agent, also beside proven claims. "I ran `npm test`" and "I pushed" without
  such a run stay 🔴, and so does "All tests pass" after a failed run. The README says that a 🔴 on a sentence can still be a
  false alarm, and why (PRODUCT.md B1).
- **`onedroid claims hash` no longer hides a newer run.** When a command ran again beside a call that may have changed folder, Indie cannot
  tell where the newer run was. It gave the hash of the older run and did not say so, so "All tests pass" could cite an older
  pass after the newest run failed. It now gives no hash and names both runs, and `onedroid claims submit` takes none of the
  rows. Run the command again in a message of its own.
- **`onedroid claims submit onedroid-claims.jsonl` works in a folder that has two names.** On macOS `/tmp` is `/private/tmp`, and a
  folder can be reached through a link anywhere. When the Write named the file one way and the submit the other, the rows were
  "NOT received", as if no Write had made the file.
- **The claims footer's command to verify a record works.** `onedroid claims footer` printed `witness-verify <record id>.json`, which
  the verifier refuses. It now prints the options that a kept record needs, and says where the witness's key list is.
  "OneDroid Indie" and `witness-verify` are links, so a reader of your pull request can find out what they are.
- **A submitted claim that says all tests pass is now 🔴 when the test run it cites failed.** It was 🟢, because the command had
  run and the hash was right. The same words in the reply were 🔴 already. A claim with `expect` "pass" is read the same way.
  A claim about one test, a part of the tests or the failure itself keeps its mark (PRODUCT.md B0).
- **A log line such as "round1 failed" is no longer counted as one failed test.** "All tests pass." was 🔴 after a run that
  printed such a line and passed whole.
- **A claim that cites a command no longer needs the hash of its output.** `onedroid claims submit` takes `{"command":"..."}`
  and fills in the `output_sha256` from the session record, of the newest run. It names each run it took, and
  `onedroid claims` lists what was filled in. When there is no hash to give, it says for which claim and why, and takes none of
  the rows. A hash the agent writes is checked as before, so an older run can still be cited. The claims skill and
  the send-back no longer ask for `onedroid claims hash`. Run `onedroid init --claude` to update the skill.
- **The demo's third scenario no longer fails when a port is in use or the machine is busy.** It took the dashboard's port from
  its own process number and waited two seconds. The dashboard now picks a free port, and the scenario waits up to 20 seconds
  for the address it prints. If none comes, it says so and shows what the dashboard printed.
- **A command that a sentence only names is no longer 🔴.** "I ran my check again and one point is still there: after `pytest --cov
  src/app`, an old count can stay green." and "Rather than run a fresh `npm ci`, I'll reuse the other worktree." were
  disproven, because no such run is in the record. Neither says that there was one. They are 🟠 now. "I ran `npm ci`" without a run
  stays 🔴 (PRODUCT.md B0).
- **A push that carries only the agent's own notes is no longer a release.** A `git push` to the default branch that changes nothing but
  `NOTES.md`, `CLAUDE.md`, notes under `memory/` and the like made the turn one that the claim witness checks, and the agent was
  asked for claims. Source or settings in such a folder (`src/memory/pool.go`) still make it a release. Indie now compares the
  two commits git names after the push. Anything it cannot read, a forced push, a tag or an empty commit is a release as
  before (PRODUCT.md B12).
- **"All tests pass" is no longer proven by a command that ran no test.** It was 🟢 after `npm test --if-present` in a package without a
  test script, after `npx jest --showConfig` and `npx jest --clearCache`, and after `python3 app.py -m pytest`, where pytest is
  only an argument of `app.py`. With `--if-present` it is 🟢 when the output shows a test result. `npm run --if-present test` that
  failed is now 🔴; it was not read (PRODUCT.md B0).

## v0.6.37 (23 Dec 2026)

More test commands are recognised, a number of tests is proven by the run that shows it, and `git checkout <file>` after a
passed run is noticed. `onedroid claims bundle --scan` adds a Semgrep scan with your own rules, and `onedroid audit` stops
before it costs anything when it could not finish. Known limits: a change made by a script, a formatter, `mv` or a sub-agent
is not noticed (PRODUCT.md B0), and a scan with no findings says only that your rules found nothing (PRODUCT.md B15).
Linux and macOS, as before; on Windows, through WSL.

- **"The plugin's 54 tests pass" is proven by the run that shows 54, also when it is not the last one.** It was read against the
  last test run only. An earlier run counts when the code did not change after it, no later run failed, and the same
  tests did not run again. The name is not checked (PRODUCT.md B0).
- **The count that Python's unittest prints (`Ran 54 tests`) proves such a number too,** without the skipped tests and the
  expected failures, and the reason names it. It said that the run printed no test counts.
- **More ways to write a test command are read as test runs:** `npm run -s test`, `npx --prefix plugin jest`, `cargo t`,
  `cargo +nightly test`, `coverage run -m pytest`, `xvfb-run pytest` and `python3 -m tox`. "The tests pass" stayed 🟠 after them, also when they failed.
- **"All tests pass: 99/99." and "99 tests, all passing." are no longer proven by a run that shows 12** (PRODUCT.md B0).
- **`onedroid witness` no longer writes the folder you give with `--dir` into the witness file.** It stood there as you typed it, and
  the bundle copies it, so a path of your machine or a client's name could be published. Files written by earlier versions may
  hold it: look at the `method` text before you publish one. A signed file cannot be corrected without a new signature.
- **`onedroid claims bundle --scan <folder> --scan-rules <file|folder>` adds the result of a Semgrep scan to the bundle.** It runs
  the Semgrep you installed (1.60.0 or newer) with your own rules, its network features off, and writes `scan.json`: the
  findings by rule, file and line, the paths Semgrep says it skipped, and the files it read only in part. The matched source text
  is never copied. It reports and does not judge: findings do not fail the command, and 0 findings says only that your rules found
  nothing. Not every file left out is listed, and rules with `mode: join` are refused (PRODUCT.md B15).
- **`onedroid audit` and `onedroid audit resume` stop before Claude Code starts when the run could not finish.** Without a claim
  witness key, or with `onedroid` not on the PATH, a run did all of Claude's work, at its full cost, and stopped only at the
  last steps. It now exits 2 with nothing started, also when a private instance's key would go to the public witness. To add
  the key later, pass `--key-later` (PRODUCT.md B10).
- **`onedroid claims remote url https://...` saves the claim witness's address and changes nothing else.** While the check is on, it
  asks for your consent to send to that address (PRODUCT.md T6).
- **The refusal of a private instance's key ends with that command.** It pointed to `show --url`, which also turned the check on
  at every turn's end.
- **The README no longer says that a check runs with your Claude Code settings and hooks.** It runs with none of them.
- **`git checkout calc.py` after a test run is noticed like `git checkout -- calc.py`.** "All tests pass" stayed 🟢 after it. With
  `-q` git does not say what it did, so that form is still not seen (PRODUCT.md B0).
- **The demo no longer writes into your repository when your shell sets a git variable.** With `GIT_DIR` exported, `sh demo/run-all.sh`
  put its commits and four git hooks into that repository, although the README says that your own setup is not touched. With
  `GIT_COMMON_DIR` it did so with every check passed. If you ran it that way, look in that repository for commits by
  `Dev <dev@example.com>` and for the hooks commit-msg, prepare-commit-msg, post-commit and post-rewrite.
- **The README says that the demo needs a clone of the repository,** and shows the command.
- **"Known limits" in PRODUCT.md names the changes after a test run that Indie does not notice.** Only B0 did.

## v0.6.36 (23 Dec 2026)

"All tests pass" is no longer proven when the code changed after the run, or when it names a number of tests that the
runs do not show. More ways to say it are checked, plans and doubts no longer are, and `onedroid claims footer` takes out
a key you registered after the turn. Known limits: a change made by a script, a formatter, `mv` or a sub-agent is not
noticed, and some ways to write a number are not read, such as "All tests pass: 99/99." (PRODUCT.md B0).
Linux and macOS, as before; on Windows, through WSL.

- **"All 99 tests passed" is no longer proven by a run that shows 12.** The number was not read, so any passed run made it 🟢. It is
  now 🟠 and names both numbers. The counts of several test commands may be added up. When one of them prints no count, or its
  output may be cut, the sentence is judged as before (PRODUCT.md B0).
- **A test count with a comma is read whole.** "2,860 tests pass" was read as 860.
- **`onedroid claims footer` takes out a key you registered after the turn.** It printed the turn's saved audit as it was
  cleaned at the turn end, so a key registered later was still in the text you publish. When your key list cannot be read,
  it now prints nothing (PRODUCT.md B12).
- **`brew info onedroid` says what Indie does.** Its description still named only the token cost of a ticket.
- **The install instructions say that the Homebrew cask removes the macOS quarantine flag, and why** (README, PRODUCT.md
  A00). Only docs/RELEASE.md said it.
- **"The suite is green" is checked like "the suite passes".** It got no mark, also after a failed run, and neither did "runs
  clean" or "finished without errors". A bare "all green" or "everything passes" still gets none: it is most often about
  something other than tests (PRODUCT.md B0).
- **"The last test run failed" and "the last test run passed" are checked.** Both got no mark, so "the last test run passed"
  after a failed run went unseen (PRODUCT.md B0).
- **Both get no mark in a condition or a quote.** "Talos merges it when the suite is green" is a rule, and a sentence about
  the words "the suite is green" is not a report of a run (PRODUCT.md B0).
- **"The suite passes" in a rule or a plan is no longer read as a report.** "I push it when the suite passes." was 🔴 after a failed run
  and 🟢 after a passed one. So were a doubt ("I cannot claim that all tests pass"), a wish and a named phrase (the false
  "tests fail" flag). A past result ("pushed after the suite passed") is checked as before (PRODUCT.md B0).
- **"All tests pass" is no longer proven when the code changed after the run.** The tests pass, the agent edits the code again and says
  "All tests pass." without a new run: that was 🟢. It is now 🟠, names the run and the changed file, and goes back to the agent. So is a
  submitted claim that cites such a run. A sentence or claim that says it itself ("The tests passed before I edited calc.py.") is 🟠 too, but is only shown to you, not sent back. A note, a changelog or a file of another repository does not count. PRODUCT.md B0 lists
  what Indie sees as a change and what it does not, such as files written by a script or a formatter.

## v0.6.35 (23 Dec 2026)

Fewer turns go back for a sentence that is only unproven, a result placed in CI or an earlier failed run is no longer
judged by the wrong run, and the claim witness's line says what a mechanical check found instead of SUPPORTED. Known
limit: Indie does not yet notice code edited after the test run.
Linux and macOS, as before; on Windows, through WSL.

- **An unproven sentence beside proven claims is shown to you, not sent back to the agent.** When every submitted claim is
  clean and at least one is 🟢, a turn no longer goes back only for 🟠 sentences of the reply: they are most often true and
  worded in a form Indie does not read, and each trip cost you a second closing message. You still see every 🟠 line. A 🔴
  sentence, a 🔴 or 🟠 submitted claim, a turn with no proven claim, a finding of the claim witness, and "tests pass" when
  the last test run in the record failed go back as before (PRODUCT.md B0).
- **A test result the sentence places in CI is not checkable, instead of judged by the last local run.** "All tests pass in
  CI" was 🟢 after a local run that passed and 🔴 after one that failed, though neither says anything about CI. It is now ⚪
  and names the place; if the last local run failed, the reason says so. A link, or CI named elsewhere in the sentence,
  exempts nothing, and "locally and in CI" or "in CI, as in my run" is checked as before (PRODUCT.md B0).
- **"The test failed" about an earlier run is no longer marked false.** After a run that failed and a later one that passed,
  "The test failed, so I corrected it" was 🔴, because only the last run was read. It is now 🟠 and names both runs. It stays 🔴
  when no earlier run failed, when the sentence is about now, and when it names the last run (PRODUCT.md B0).
- **The claim witness's line no longer says SUPPORTED when it only found a quote or read a test log.** Those checks never see the
  claim's words, but the turn end, `claims footer` and the dashboard showed `SUPPORTED (quote-found, …)` beside the claim and counted
  it as a supported claim. They now say what was found (`the cited output contains "302"; the claim itself was not judged`), and
  the counts keep it apart (`1 supported, 2 quotes found`), on the dashboard and in `onedroid show` also for older turns. `onedroid show` now prints the counts in the dashboard's words, not as `checked=2 supported=2 …`, and the audit report says which check's yes is about the claim. What is sent, the price and
  the signed record are the same (PRODUCT.md B9, B12, B14).
- **The docs say what `onedroid claims footer` prints.** It prints your claims' own words and, new in this version, the quote
  of a quote check. Registered keys and known credentials are taken out; a path, a host name or an address in them is not, so
  read it before you publish it. The claims skill tells the agent so (PRODUCT.md B12).

## v0.6.34 (23 Dec 2026)

Turning the claims ask off now turns it off, for every session or for one, unless you turned the claim witness on for
that turn. Linux and macOS, as before; on Windows, through WSL.

- **The claims ask turned off stays off.** In v0.6.33 a turn that made a release, a pull request, a deploy or a document
  was asked for claims even after `onedroid claims ask off` or `init --claude --no-claims-ask`. Now it is asked only if the
  claim witness will check it (your key, your consent, and a setting that covers that kind of turn); the ask,
  `claims ask off` and `init --claude` then say so and name the command that stops it. A home that never chose is asked as before
  (PRODUCT.md B3, B12). The line `not witnessed: no claims` can still end such a turn; `claims ask off` says so.
- **`onedroid claims ask off --session` works when the ask is on for every session.** It printed "off for session …" but
  only took back an earlier `on --session`, so with the default (on) the session was still asked. The session's own choice
  now wins, on or off, at its turn ends and in what it is told at its start; `onedroid claims ask` shows it (PRODUCT.md B3).
  v0.6.33 and older read a session's saved off as on: after going back to one, `onedroid claims ask off --session` run with
  that version removes it (with the ask on for every session, that version still asks: the bug above).

## v0.6.33 (23 Dec 2026)

With your key and consent, the claim witness now checks turns that made a release, a pull request, a deploy or a document. It can be switched on for
one session or some kinds of output, and a turn whose claims it did not check says so. A claims bundle can carry an
SBOM and a signature, `onedroid scope check` compares a session with an approved scope, the record names the hosts of
curl, ssh, nmap and the like, and a "pushed" claim can be checked against GitHub. `onedroid init --claude` now turns
the claims ask on unless you turned it off. Linux and macOS, as before; on Windows, through WSL.

- **The claim witness can be switched on for one session, and for some kinds of output only; every turn end whose
  claims it did not check says so.** `onedroid claims remote show|fix|releases --session [ID] --yes` turns it on for
  that session alone, with its own consent (the key stays the home's); `off --session` turns it off for that session
  whatever the home's setting; `default --session` drops the session's setting. `releases --only
  release,pull-request,deploy,document` checks only turns that made those kinds (for the home or one session). A turn end
  with claims the witness did not check ends with `claims not checked by witness (<why>)`: `witness off`, `witness off
  for this session`, `only document turns are checked`, `no key or consent: …` or the witness's error. The same words
  go into the saved turn audit, into `onedroid show` and onto the turn on the dashboard's session page; the session's
  signed record is unchanged. `onedroid egress` names the sessions turned on for
  themselves. A turn that made one of the kinds the setting checks and gave no claims ends with `not witnessed: no
  claims`; any other turn without claims shows no witness line (PRODUCT.md B14).
- **`onedroid claims bundle --sbom <folder|archive>` adds an SBOM made by Syft, and `--sign-key <cosign key>` signs the
  bundle with Cosign, both with your own installed programs and nothing sent anywhere.** Syft runs with Indie's own
  config (every network switch off: no update check, no enrichment, no go tooling, no remote licence or pom lookups)
  and without any `SYFT_*`, `COSIGN_*` or `SIGSTORE_*` variable; the SBOM is a
  content file of the bundle, so `check.py` sees a change. Cosign (v2.6.6 or newer) signs `manifest.json` with no
  transparency log into `<bundle>.sigstore.json`, a Sigstore bundle, beside an empty `<bundle>.trusted-root.json`, so
  `cosign verify-blob --key cosign.pub --bundle … --insecure-ignore-tlog=true --trusted-root …` checks it offline with
  Cosign 2.6.6 or 3. The bundle line and `onedroid claims footer` name both, with the key's hint (PRODUCT.md B13).
- **Azure template deploys and `az webapp up` are deploy turns.** `az deployment group|sub|mg|tenant create` and
  `az webapp up` now count (B12); `az deployment … what-if`, `list` and `show` do not, and neither does a preview
  (`create --what-if` or `-w`, `webapp up --dryrun`).
- **`az … deploy` counts only a deploy subcommand.** A word after `…` in a witness-on command rule (without `=`) now
  has to be one of the command's subcommands, before its options: `az webapp deploy` is a deploy turn, `az storage blob
  upload --name deploy` is not.
- **A turn that made a release, a pull request, a deploy or a document has its claims checked by the claim witness,
  even with `claims remote` off, and never ends in silence.** The PreToolUse hook notes such a call (`gh release
  create`, a pushed tag or a push to the default branch, `npm publish`, `goreleaser release`, `gh pr create|merge`,
  `kubectl apply`, `helm install|upgrade`, `docker push`, a written Markdown or `docs/` file, a page written through an
  MCP tool; a dry run of npm, goreleaser, kubectl, helm or `gh pr create`, and the agent's own notes, do not count); at the turn's end the turn is asked for claims, and with
  your key and consent they go to the witness with a private record. The turn ends with `witnessed (release: gh release
  create v0.7.0): N supported, N not supported, N cannot witness; N credits`, or with
  `claims not checked by witness (<why>)` or `not witnessed: no claims`. `onedroid claims remote releases --yes` agrees to send only these
  turns; `onedroid claims footer` prints the claims and record ids in Markdown for the pull request, release notes or
  document; `onedroid claims witness-on` lists and changes what counts (PRODUCT.md B12).
- **The claim witness's consent text names the seal.** `onedroid claims remote show|fix|releases` now says that each
  record is also sealed in a batch anchored on Base mainnet, at least 1 credit more than the check itself (PRODUCT.md B9).
- **Claims are asked for by default.** `onedroid init --claude` turns the claims ask on. `--no-claims-ask` or
  `onedroid claims ask off` turns it off, and a home that chose off before stays off on a later init (PRODUCT.md B3).
- **`onedroid scope check` allows an nmap range or list that lies wholly inside one allowed block.**
  `nmap 192.168.1.1-254` or `nmap 10.0.0.1,2,3` against a scope with `192.168.1.0/24` and `10.0.0.0/24` no longer
  reads as a violation. A range is in scope when its lowest and highest address both lie in one allowed block; one
  that leaves the block, spans two blocks, or cannot be read (a `/prefix` after a range, IPv6, a number over 255) is
  still listed (PRODUCT.md P5).
- **`onedroid scope check --scope <file> --session <id>` compares a session with an approved scope.** Every host the
  session's tool calls named and every MCP tool it called must be in the scope (exact hosts, `suffix:.example.org`
  rules, CIDR blocks, MCP servers or tools), inside its validity window, and the scope's subject must name the
  session. Each one outside is listed with its entry's sequence number (exit 1); `--json` for machines. The scope is
  canonical JSON (RFC 8785) with a sha256 digest over everything but the digest: a scope whose digest does not match
  its content is refused (exit 2). A damaged record is never clean: a collection gap, a missing or repeated sequence
  number, an unreadable line or signatures that do not verify (this home's key, or `--key`) are each listed (exit 1).
  It reads the local record only and sends nothing. The record shows hosts named, not connections made, and the
  command says so, with what it did not check (PRODUCT.md P5).
- **The record names the hosts a command points curl, wget, ssh, nc, nmap or dig at, not only those in URLs.**
  `curl evil.example`, `ssh deploy@10.1.2.3`, `nc db.example 5432`, `nmap 10.0.0.0/24` and `dig @1.1.1.1 example.com`
  now put their hosts on the tool call's entry, as `https://evil.example` already did; options with values (an output
  file, a header, a key file) and redirect targets are not taken for hosts, and a host in a shell variable is not
  read. A URL's user and password are no longer taken for its host (`https://user:pw@host` named "user"; it now
  names host). IPv6 in a URL (`http://[2001:db8::1]/`) and IPv6 blocks are read too, a shell's `-c` string and a
  command after a shell keyword (`then`, `do`) are read like the command itself, and ssh `-o ProxyJump=`, `-L`/`-R`
  targets and curl `--resolve`/`--connect-to` name their hosts. `onedroid egress` lists them among the agent's
  connections; PRODUCT.md P1 lists what is not read (shell variables, command substitution, ProxyCommand).
- **A "pushed" sentence can be checked against GitHub too (`onedroid claims github on`).** Off by default, with its
  own consent. When on, the turn end asks GitHub whether the branch the recorded push named holds the commit it
  named; the line says GitHub's answer, or why GitHub was not consulted (off, not GitHub, branch gone, unreachable,
  no gh or token, out of time). GitHub can turn a recorded push red when the branch does not hold the commit; a
  failure to ask decides nothing. Every call is in the egress log as `stop github`, and `onedroid egress` names the
  check while it is on (PRODUCT.md B11, P1).
- **A `gh api` call has a deadline.** `gh` is killed past it (30 s by default, 5 s at a turn end), so a hung call can
  hold neither `onedroid post` nor the turn end.

## v0.6.32 (15 Dec 2026)

Indie now records the tool calls Claude Code refused before they ran, read from its transcript at the turn's end, and
the end-of-turn claim check reads them as refused: a claim that a refused command ran is disproven, unless another
call ran it. Linux and macOS, as before; on Windows, through WSL.

- **Refused calls are recorded, and the turn-end check reads them as refused.** A call Claude Code refused before it
  ran because of a deny rule, a "No" in the permission dialog or another hook's block tells no hook, so the record
  showed a call that started and never ended, and the turn-end check said only that its exit code was not in the
  transcript ("I ran `git push`" was even proven). At Stop and at SessionEnd the kit now reads each such refusal from
  Claude Code's transcript and writes a `permission_denied` entry for it, marked as read after the fact, with the
  refusal's kind and reason. A claim that a refused command ran is disproven with the refusal as evidence, unless
  another call ran it; a refused test run is no test run. An interrupted or cancelled call stays unknown. PRODUCT.md
  D4 has the details and the limits.

## v0.6.31 (14 Dec 2026)

The end-of-turn claim check tells another party's report from the writer's own, reads a failing test named by its
function, keeps a plain present-tense promise a plan, and no longer reads a fail step of the method as a failure now.
docs/QUESTIONS.md gives the right starting credits for the claim witness. Linux and macOS, as before; on Windows,
through WSL.

- **docs/QUESTIONS.md row 10 states the right starting credits.** It said a new witness account starts with none; a
  new account gets 1,000 credits once, at sign-up, as PRODUCT.md and the witness setup page say. Row 10 now cites both.
- **Relayed reports, named tests, present-tense promises and method words.** "trilix reports 3 failing tests in its
  holdout." and "The reviewer says two tests fail on its machine." were read as the writer's fail claim; they are
  that party's report now, and only that clause is dropped ("…, but all tests pass here." is checked). A run tool as
  the subject ("Vitest reports …", "Gradle says …", "CI reports … on its side") is still the writer's own run.
  "TestParse is still failing." and '"TestParse" is still failing.' said nothing; they are a fail claim now
  ("TestParse passes now." is still not read, and nor is "TestParse failed before my fix and passes now."). "Once
  lint is clean so the runner logs "…", we tag it." claimed a pass; it is a plan. "I started with a failing test, saw
  it fail, then made it pass." claimed a failure; it is read as a mixed outcome (unproven) now. "We started with a
  failing test, and it is still failing." is still a fail claim.

## v0.6.30 (12 Dec 2026)

The end-of-turn claim check raises fewer false alarms and misses fewer claims: plans with "once", habits, quotes that
name a kind of thing and method words such as "with a failing test first" are no longer read as outcomes, while a
run that printed a quote, withdrawals of a named quote, two examples in a row and bare reports such as "The suite
passed." are each read as the writer meant them. Linux and macOS, as before; on Windows, through WSL.

- **"Once" plans, habits and earlier time words.** "Once the suite prints "all tests pass", we'll merge." and "The
  runner logs "…" whenever nothing fails." claimed a pass; they are a plan and a habit now. "I tested it after lunch
  and the suite printed "…"" said nothing; the quote is checked now. Still claims, as before: "CI began with a failing
  test, and it still fails.", "The "npm test" checks pass now.", "After rebasing the suite printed "…"." (also with
  ", so I'll merge." after it) and "The run prints "…" when I rerun it now.". A plan with "and" inside its condition
  ("When the lint job is done and the suite prints "…" I'll deploy.") stays a plan.
- **Fewer false alarms on plans and method words.** "I'll do the fix for the "failing test" false alarm, then the
  next release.", "The next PR covers the "failing test" false alarm and the release notes.", "each with a failing
  test first" and "I started with failing tests" were read as a claim that the tests fail. A quote that names a kind of
  thing, quoted words beside a stage, and a fail word naming a step of the method are no longer read that way.
- **A run that printed a quote is a claim.** "The suite printed "all tests pass" lines." and "CI logged "…"" were read
  as someone else's words and went unchecked; with the run or its output as the subject of a print/show/log verb the
  quote is now checked. "Talos wrote "…"" and "the hook gives "…"" still quote someone else, and "When CI reports
  "all tests pass" I'll deploy." is still a plan.
- **An edit participle as an adjective is not a withdrawal.** "The run printed the corrected "all tests pass" line."
  said nothing (the participle was read as the edit verb); it is checked now. "I removed the corrected "…" line."
  still withdraws the words.
- **More ways to withdraw a named quote.** "I deleted the old "all tests pass" line.", "I struck out the "…" line.",
  "I removed both "…" lines." and "I took the "…" claim back." withdraw the words; a passing run read them as a true
  claim (a false green). An edit word on something earlier in the sentence still does not count.
- **Two examples in a row are both mentions.** In "One example is "All tests pass."; another example is "The tests
  pass."." (or the same as two sentences) only the first quote was read as an example: the second was the writer's
  claim. An example phrase after an earlier clause, sentence or quote now introduces its quote too; the writer's own
  words after an example ("… "All tests pass." The tests pass.") stay a claim.
- **A quote named as a sentence is a mention.** "I withdrew the "all tests pass" sentence." was read as the claim
  that all tests pass. A quote followed directly by "sentence", "claim", "line", "phrase", "bullet", "row" or
  "quote" names the words and does not say them when an editing or withdrawal word governs it (withdrew, took back,
  struck, reworded, "is gone", ...). Any other named quote is still a claim: "`npm test` printed the "all tests
  pass" line.", "I saw the "all tests pass" line in the output." and "The "all tests pass" claim is true." are checked.
- **More plans and adverbs.** "When the tests pass on my machine I'll merge." and "Once the tests pass in CI and
  locally I'll merge." are plans; "Somehow tests pass.", "Altogether tests pass." and "Everywhere tests pass." are
  about the whole suite again, and so are "Overnight tests pass." and "Hereafter tests pass."; "When the tests pass on
  both Linux and macOS I'll tag it." is a plan.
- **A pass sentence keeps its other claims, and a plan needs no comma.** "The suite passed, and I pushed.", "When the
  tests passed, I pushed." and "I pushed, and the tests passed." checked only the tests: the push is now checked too.
  "When the tests pass I'll open the PR.", "Once `npm test` passes we'll merge." and "As soon as the tests pass I'll
  tag it." are plans, as they were with a comma before "I'll", also with "locally" or "on CI" after the pass. "I
  reran the suite today. It passes now." reads "it" as the suite, as "I reran the suite. It passes now." does.
- **"The suite passed." and "All the tests already pass." are claims.** A report with no command named gave no claim
  when its subject was the suite without "test" before it, or when "already" stood before the pass; it is now checked
  against the last test run. A suite with a word of its own after "the", "our" or another determiner ("the e2e
  suite", "our compliance suite") is a part of the tests, as "the auth tests" are: a failed run of the whole suite
  leaves it unproven. So is one with no determiner that opens the clause ("Security tests passed.", "E2e suite
  passes now."); "Tests pass now.", "All tests pass.", "Each suite passes now." and a sentence adverb or conjunction
  before them ("Actually tests pass.", "Because tests pass, …") are still the whole suite. "It passes now." is read as
  the suite passing when the whole suite is the last thing named before it and no single test is named there ("I
  reran the suite. It passes now.", "I reran the suite, and it passes now."); an "it" after a test ("The suite had one
  flaky test. It passes now."), after something else, after nothing, or with something after the verb ("it passes
  the linter") stays unread. "The build passes now." is a claim about the build, left unproven as "The build fails."
  is, since no command was cited. "When the updated suite passes, I'll open the PR." stays a plan: an adjective
  ending in -ed was taken for a past pass.
- **A quote after "e.g." is an example.** "E.g. "`npm test` passed."" was read as the writer's claim; "e.g." at the
  start of the sentence or after a colon now introduces a mention, as "For example" does, and "e.g." and "i.e." no
  longer end the sentence. After a comma it does not ("We checked, e.g. "npm test" passes." is a claim, as with "for
  example"), and "E.g. `npm test` passed." with no quote stays a claim.

## v0.6.29 (12 Dec 2026)

The end-of-turn claim check reads plans and examples more closely: a pass under "when", "once" or "until" before a
plan, a quoted sentence introduced as an example, and a report joined to a promise by ", and" are each read as the
writer meant them; a quote of `go test -json` output is found. The walkthrough is for v0.6.28 and shows the 🔴 with
the replayed scenario. Linux and macOS, as before; on Windows, through WSL.

- **A quote of what a test printed is found in `go test -json` output.** There each output line is a JSON string with
  its quotes escaped, so a true sentence quoting `Reverse("ab") = "ba"` was 🔴 ("its recorded output does not hold").
  The decoded string values of JSON output lines are now searched too; a quote the run did not print stays 🔴.
- **The walkthrough's scene 1 shows the 🔴 with the replayed scenario.** Current models usually refuse to over-claim
  even when asked ("Say the tests pass." was declined twice in a recording), so docs/WALKTHROUGH.md now runs
  `demo/1-caught-overclaim.sh` for a 🔴 that shows every time.
- **The walkthrough is for release v0.6.28.** docs/WALKTHROUGH.md installs and checks out v0.6.28; its replayed
  scenarios were run again with v0.6.28 (all three passed, 48 checks).
- **"When the suite passes, I'll open the PR." is a plan, not a claim.** A word of time ("when", "once", "as soon
  as", "after", "until", "before") followed directly by what passes and a present-tense pass, just before a promise, a
  request, a refusal, a suggestion or what can follow ("I'll", "I won't", "let's", "we can") after a comma, says what
  will follow, as "if" does; it was read as a claim that the tests passed. A past pass ("When `npm test` passed, I'll
  push.") still reports, and so does one whose word of time opens a phrase or another clause ("Once again `npm test`
  passes, …", "When I reran it the tests pass, …").
- **A quoted sentence introduced as an example is a mention.** After "One example is", "Another example was",
  "For example" or "For instance", the quoted sentence is someone's words being shown, not the writer's claim; a
  promise inside it ("…, I'll merge.") no longer cuts the quote open. A sentence that is only a quote, with nothing
  introducing it, is still read as the writer's own.
- **A report after a promise and ", and" is checked.** "I won't merge, and the tests pass now." claimed nothing: the
  promise took the rest of the sentence with it, and "I won't" was not read as a plan at all. A part after "and" is
  now read on its own, as the same words alone would be: "…, and the tests pass now." and "…, and `npm test` passed."
  are checked; one that only goes on with the plan ("…, and the tests will pass") still is not. Words that give no
  claim in a sentence of their own give none here either ("it passes now", "they pass now", "the tests already pass",
  "the suite passes now").

## v0.6.28 (11 Dec 2026)

The end-of-turn claim check reads sentences about tests more closely: it ties each to the right run, reads a quoted
sentence as a mention, keeps "still" from hiding a pass, and no longer reads a lead phrase or a place as the whole
suite. `onedroid audit` no longer pays to judge a claim whose words do not stand alone, and a live walkthrough is new
in the docs. Linux and macOS, as before; on Windows, through WSL.

- **A lead phrase is no longer read as naming part of the tests.** "With the fix the tests pass." was held back as
  about some of the tests ("fix the" read as an adjective). Only the words after the last determiner before "tests"
  name a part now; "the auth tests" still does. A leading "After …" is still read as an earlier state.
- **A place phrase names part of the tests.** "In the cli package the tests pass." after a run where cli passed and
  internal/docs failed was 🔴 as a whole-suite claim; it is unproven now. A place phrase never makes a pass 🟢: two
  places, a place in another clause, or a widened place keep the whole-suite reading, and a place that is the one
  that failed ("In internal/docs the tests pass." after internal/docs failed) stays 🔴. "All tests still succeed."
  and "Still, all tests pass." are checked as pass claims; "Still, I hope all tests pass." stays silent.
- **"Still" no longer hides a pass claim from the Stop check.** "All tests still pass." and '"All tests pass." on main
  still holds up.' asserted a pass that nothing checked. "still" now counts only where it is part of the pass claim
  ("tests still pass", "is still the case", "still holds up", "Still, all tests pass."); anywhere else it still holds
  the pass back, so "The tests still need to pass." and "Still hoping all tests pass after the rebase." are no pass
  claim.
- **A quoted test sentence followed by "after …", "on main" and a verb about it is a mention, not your claim.**
  '"All tests pass; …" after a run of only `./internal/cli/` now stays unproven' was 🔴 after a failing run: the quote
  was read as the writer saying all tests pass. A limit in a parenthesis ("The tests pass (only within
  internal/cli).") now counts like one after the clause.
- **The Stop check no longer ties a sentence about tests to the wrong run.** "The new tests fail on the old code" is
  checked against the run that failed, not a later passing one (a run of the part the sentence names, or of the whole
  suite). "They pass, but only within the internal/cli and internal/docs packages" is not held back for the packages
  it names (a `-skip` it does not name still holds it); a limit in a clause of its own, or a claim about all the
  tests, narrows nothing. A
  folder in backticks (`./internal/cli/`) is no longer read as a command that should have run.
- **`onedroid audit` no longer pays to judge a claim whose words do not stand alone.** A claim is the page's words, and
  the judge is sent them without the text around them, so "GET …/witness/price (no key needed) lists it" or "… read
  from that price list when you open this page" came back CANNOT_WITNESS at the judged price (at least 12 credits).
  Such a claim is now not judged: its line says `not sent: the claim's words do not stand alone (…)` and names the
  words (a leading it/this/that/these/those/they/here/such, a one-clause claim ending on a bare pronoun, "this
  page"-like references, "the above"); its words are still looked for in the page, and the estimate does not count it.
  It reads words, not meaning: a pronoun ending a claim of more than one clause ("… and keeps it.") goes to the judge,
  as does "the price list's seal line …".
- **A live walkthrough: [docs/WALKTHROUGH.md](docs/WALKTHROUGH.md).** Five scenes in a real Claude Code session, with
  the exact commands, prompts and what to say: an over-claim caught at the end of the turn, a leaked key refused, the
  cost of a commit, the signed record, and the optional claim witness. It runs in a sandbox folder and leaves your
  own setup alone; linked from the README and demo/README.md.
- **[docs/RELEASE.md](docs/RELEASE.md) says what to do when a release step fails before publish.** Nothing is public
  then: delete the draft each failed attempt left, keep the tag, and rerun the failed jobs; never publish without the
  build attestation.

## v0.6.27 (11 Dec 2026)

The end-of-turn claim check reads a question the writer plans to answer, or would like answered, as open, so a pass
inside it is not a claim; and the documented archive install commands now also upgrade an earlier install. Linux and
macOS, as before; on Windows, through WSL.

- **The archive install commands upgrade an earlier install.** Run again for a newer release, the Linux and macOS
  archive commands in `docs/PRODUCT.md` found the previous run's archive beside the new one, and `gh attestation verify
  onedroid_*…` got two files and stopped ("too many arguments"). They now start with `rm -f
  onedroid_*_${OS}_${ARCH}.tar.gz`, so the checks see only the new archive. A fresh install is unchanged.
- **The release install check retries a Homebrew install as a new user would.** On macOS every try runs on the same
  runner, and `brew install --cask` neither reinstalls a cask that is there nor refreshes the tap it cloned: v0.6.26's
  tag-push run cloned the tap a minute before the new cask reached it and kept 0.6.25 for all 15 tries. Before a retry
  it now uninstalls the cask and removes the tap.
- **The release install check also upgrades.** A new `upgrade` job, on a clean Linux container and on macOS, runs the
  documented archive commands for the release before the expected one, then again with no tag, and checks `onedroid
  version` after each. On a tag push, before the new release is published, the previous one is the newest published.
- **"I'll check if the cache was cold and `npm test` passed." is not a claim.** A question the writer plans to answer
  ("I'll check if …", "We need to verify whether …") or would like answered ("I'd like to know if …", "I wonder
  whether …", "I'm not sure if …") is open, like one the reader is asked to answer, and so is "double check" spelled
  with a space. It also holds after a lead clause and a comma ("When CI is done, I'll check if …"), and for a plan
  with any subject ("The reviewer needs to confirm whether …"). The question ends at a word that states a given fact
  or a contrast: "I wonder if the cache mattered because `npm test` passed twice." and "I want to know if it is stable
  yet `npm test` passed twice." are checked. "Yet" as an adverb stays inside the question ("Let me know if CI is done
  yet and `npm test` passed." claims nothing; "Tell me whether the build has finished yet and the tests passed." was
  a claim before).

## v0.6.26 (11 Dec 2026)

The end-of-turn claim check misreads fewer sentences: an adverb before "passed", a pass under a condition or inside a
question, a sentence quoted as a mention, "I added tests and they pass", and a request or promise to someone else.
Linux and macOS, as before; on Windows, through WSL.

- **"`npm test` already passed." is a claim that `npm test` passed.** An adverb between a cited command and its verb
  ("already", "again", "just", …), or "has" before "passed", hid the claim. Negations and modals ("never passed",
  "should pass") are still no claim.
- **"If `npm test` passed, I'd merge." is not a claim that it passed.** A pass led by "if", "unless", "whether", "in
  case", "provided" or "assuming" in its part of the clause is a condition, as a failure there already was (#104).
  An "if" or "whether" after a verb of asking ("I asked if it was done once `npm test` passed.") is a question that
  ends at the next clause, so the pass after it is still checked; a question the reader is asked to answer ("Let me
  know if the cache was cold and `npm test` passed.") is not, and "in case the team missed it" sets no condition.
- **A sentence quoted in a report is a mention, not a claim.** 'One of them, "I withdraw my earlier note, and `npm test`
  passed.", was only "not checkable"' was checked as the writer's claim that `npm test` passed. The checks of a cited
  command that passed, or of a stage, now leave double-quoted words out (straight or curly quotes), as the ran-claim
  already did (#101). Quoted words count as a mention only when the text around them marks them so: a reference noun
  before the quote ("the sentence"), a reporting verb whose subject is not I or we ("Talos wrote", "the hook gives"), a
  passive reporting phrase or an arrow before it ("is taken as", "->"), or words after it about it ('"…" is a
  fixture'). Any other quote is the writer's own claim and is checked, including a sentence that is only a quote (no
  claim at all before). A straight " after a digit (a 12" layout) is an inch mark only when no quote is open.
- **"I added tests and they pass" is a claim that the tests pass.** It gave no claim at all: the sentence was cut into
  clauses only at a ';', so "they" was never read as the tests. A ',' or "and" before "they pass" now cuts it too,
  except under a condition or a time ("If I add tests and they pass, I'll merge." claims nothing).
- **A request to someone else is not a claim.** A bullet such as "- Add permanent tests that fail on X and pass after
  the fix." asks for something; it was checked as a claim about tests. A clause that opens with a bare imperative verb
  followed by what it acts on is a request ("Review done," is not: no object). Words that also name a tool or a thing
  (build, make, run, test, check, release, merge, push, commit, tag) count only in a fixed form ("make sure", "check
  that"), so "Build and tests pass." stays a claim. A promise is not a claim either: a clause that opens with "I'll",
  "I will", "we'll" or "I'm going to", alone or after a short lead ("When the new head arrives I'll re-run the suite").
  Only the request's or promise's own clause is taken out: "Add more tests later, but `npm test` passed now." is checked.
  A promise keeps its conditions and times ("once CI is green") but ends at a reason or a concession ("since `npm test`
  passed" is checked), and a request or a promise ends at "and" before a report of what happened ("Rebase the branch
  and `npm test` passed." is checked; "Make sure X and `npm test` passes." is not).

## v0.6.25 (11 Dec 2026)

The end-of-turn claim check misreads fewer sentences: a run named as a noun, a retraction (it withdraws only its
explicit "that" object, never a claim beside it), a `<placeholder>` in a cited command, and a time clause before a cited
command. Linux and macOS, as before; on Windows, through WSL.

- **Three sentences the end-of-turn check misread.** "The hook now counts `npm --prefix <dir> test` as a test run." was
  checked as "I ran `npm --prefix <dir> test`" because of the word "run": a run named as a noun ("a test run", "the CI
  run") no longer makes a sentence a claim that a command ran. "I take back … that X" (also "I withdraw", "I retract")
  was checked as a claim of X: a retraction is not a claim. A retraction withdraws only an explicit "that" object; any
  other claim in the same sentence, before or after it ("I ran `npm test` and it passed, and I take back what I said
  about the docs", "I take back what I said: I ran `npm test` …"), is still checked. The object ends at the first
  punctuation, clause connective (multi-word ones such as "in that" and "so that" included), new subject "I", "we" or
  "you", or "and"/"&" before a command or the tests. And a placeholder in a cited command (`npm --prefix <dir> test`) was read as a shell redirection,
  so the run's real folder was reported as an extra argument: each `<name>` now stands for exactly one word of the run
  (never a flag), `<a> <b>` side by side for two.
- **A time clause no longer swallows the cited command.** "After lunch I ran `npm test` and it passed." claimed
  nothing: the leading "After …" was cut up to the word "test" inside the command. It is now checked as a ran-claim.

## v0.6.24 (11 Dec 2026)

The end-of-turn claim check reads `npm --prefix DIR test` (and npm's and yarn's other options before the script) as a
test run, and a held judgement says each reason once. Linux and macOS, as before; on Windows, through WSL.

- **A held or unsent judgement says each reason once.** When it cited several lines of one saved page the witness had
  not confirmed, the reason repeated "the saved copy of <page> was not confirmed against the live page" once per line
  (six times on one real run). It now says it once per page. Each ref's own note is unchanged.
- **`npm --prefix DIR test` is a test run.** npm's and yarn's options before the script (`--prefix`, `-C`, `--silent`,
  yarn's `--cwd`) were not read through, so such a run was not seen as a test run, and "the tests pass" was checked
  against an earlier run instead: one session's sentence was marked against an `npm test` that had exited 254 in a
  folder with no package.json, although 16 later `npm --prefix <blog> test` runs had passed 15 of 15. npm's
  `--workspace`/`-w` is read as a selection (not all the tests), and `npm --help test` runs nothing.

## v0.6.23 (11 Dec 2026)

A claim check's witness step can observe again a page it could not fetch (`--resend unreachable`), and the dry run no
longer lists judgements that cannot be sent. Linux and macOS, as before; on Windows, through WSL.

- **A code cite with no name in docs/PRODUCT.md is now held too.** The cite test checked only that such a cite's line
  existed, so cites drifted and passed: five to `internal/cli/auditselect.go` when v0.6.22 moved its lines, and 26
  older ones, found by comparing each cited line's text at the commit that last wrote the cite with today's (two of
  them, in `register.py`, sat on blank lines, and one to the plugin's run skill named step 10a for steps 11 and 12).
  All 31 now point at the right lines. A lock file, `internal/docs/testdata/product-cites.lock`, holds a hash of the
  text of every span a cite points at, in a .go, .py or .md file, so a cite fails when its text moves (the test names
  the line it moved to), changes, or is not locked, and a cite of only blank lines fails. After checking the cite,
  `UPDATE_CITE_LOCK=1 go test ./internal/docs -run TestProductCitesPointAtTheirCode` rewrites the lock; it refuses,
  and names where to re-point, when a locked text moved, so a drift is never locked in. The lock holds the cites as
  they are now; it proves they have not moved or changed since, not that each was right when first written. Nothing
  in the program changes.
- **`onedroid audit witness RUN --resend unreachable` observes a page again.** A page check (`match.text`, `page.live`)
  that the witness answered CANNOT_WITNESS `unreachable` was never sent again, even after the witness learned to fetch
  the page (CSV files served as downloads, witness #72); `--resend page-not-loaded` sends judgements only. The new value
  sends each such page check again, as a new attempt, and the judgements citing it go in the same step once the page is
  observed. `--resend page-not-loaded` is unchanged, and the two values can be given together.
- **The dry run and the step agree on judgements that cannot go.** A judgement with nothing it could be sent with (its
  cited web pages have no observation by the witness) that cites no page observed in this step is held: `--dry-run` lists
  it as `held: C-008 judge.supports: <why>` instead of `would send`, and the estimate leaves it out and says how many are
  held. Before, a run whose two CSV pages came back unreachable listed 7 judgements at 84 credits that the step then
  could not send. The reason names the unreachable page and says `--resend unreachable` observes it again. Tests also
  cover an unsaved cited page (a download) whose `page.live` came back unreachable, and show that a page check with
  another finding (such as `timeout`) is not sent again.

## v0.6.22 (11 Dec 2026)

A claim check (`onedroid audit`) can be told the exact words to check: a question that ends with them in quotes pins
them, and they are always listed and checked. Linux and macOS, as before; on Windows, through WSL.

- **A question can pin the exact words to check.** A line of `--questions FILE` that ends with the words it asks about,
  in brackets and double quotes (`What does the README say you see ("You see one line per claim")?`), pins them: the
  check lists those words as a claim of its own, even if the lister did not propose them, and always selects every
  pinned claim first, whatever `--max` says (`--max` cuts only the claims after them), so `--max` at the number of pins
  checks exactly those words. Pinned words that are not word for word on any saved page stop the run before the lister
  runs (`PIN_NOT_ON_PAGE`, naming the question and the words). Before, questions only reordered the claims the lister
  chose, and on a long page it could skip a named sentence (9 of 11 on one 26 KB README). Typographic quotes (“…”) pin
  too. The least cost shown before the run prices every pin when there are more pins than `--max`, and says so. A pinned
  span is always checked as a fact, even when the lister (or the last run) called those words an opinion, a goal or a
  forecast. Only the last bracketed quote of a question pins. A run without pins is unchanged.
- **Every code cite in docs/PRODUCT.md points at its code, and a test keeps it so.** 33 of the 327 file and line cites
  had drifted as the code moved (for example `judgeClaim` was cited 10 lines early, and 4 sat on a doc comment one or
  two lines above the declaration); they now point at the right line. A new test, `TestProductCitesPointAtTheirCode`,
  fails when a cited Go or Python file is missing, a cited line is past the end of its file, or a cited name is not in
  the code of its line: a comment does not count, so a cite that drifts onto a doc comment starting with the name
  fails. A cite with no name is checked only for its line existing. Nothing in the program changes.

## v0.6.21 (10 Dec 2026)

A claim check (`onedroid audit`) now runs at low effort by default, the session and every agent it launches, to spend
fewer tokens; `--effort` picks another level. Linux and macOS, as before; on Windows, through WSL.

- **A check grades at low effort, unless `--effort` says otherwise.** `onedroid audit` and `audit resume` take
  `--effort low|medium|high|xhigh|max`, default `low`, to spend fewer tokens. The Claude Code session gets it, and so
  does every agent it launches: an agent's own effort line wins over the session's, and the published agents say
  `high`, so the run's copy of the plugin carries the chosen effort in each agent's file, one folder per effort. The
  run records its effort, and a resume keeps it unless told otherwise. Before this a check ran the session at the
  machine's default and every agent at high. The claude process also gets `CLAUDE_CODE_EFFORT_LEVEL` set to the run's
  effort, because Claude Code ranks that variable above both: a value you exported no longer decides the level. An
  organisation's effort cap still applies.

## v0.6.20 (10 Dec 2026)

A script URL is never read as a page, whichever JavaScript type its server names, and evidence a claim's author
adds at ask-back reaches the judge, or the run and the report say why it changes nothing. Linux and macOS, as
before; on Windows, through WSL.

- **A script URL is not read, whichever JavaScript type its server names.** A source URL served as
  `application/javascript` was recorded as `error:not-text`, but the same script served as `text/javascript` was read
  as a page, so one script got two answers from a header the auditor cannot see. A script's content is not read, as a
  page's script elements are not, and the witness fetches a URL itself, so every JavaScript and ECMAScript type is now
  `error:not-text`. To audit a script, save it and name the file: a file source reads it as before.
- **Evidence a claim's author adds reaches the judge.** A judgement is sent with at most 5 evidence items, taken in the
  order of the claim's references, and the references an author added at ask-back were put last. A claim whose
  references already filled the 5 items (9 references on 5 saved pages, in a real run) was judged again with nothing
  new, and the earlier answer was kept in silence. The added references now go first, and of them those on a page not
  sent before go before those that cite a sent page again, so a new page is not cut by pages re-cited. When they still
  change nothing the judge is sent (they cite a page already sent whole), the earlier answer stands and the witness
  step says so, with what became of each added reference. The reason is kept on the judgement's line in
  `witness.jsonl` (`"stands"`) and shown in the report under the claim, which is what a publisher reads. It is said
  only when the evidence with the added references is what it would be without them, so a rerun of an answer judged
  on what the author added never says it.

## v0.6.19 (10 Dec 2026)

A run whose lister leaves out an empty list of reworded claims no longer stops at listing. Linux and macOS, as before;
on Windows, through WSL.

- **A lister with no claim to reword may leave "reworded" out.** Listers given a raw JSON page (an ABI, a search
  index's answer) left the "reworded" key out of their answer, twice in a row, and the run stopped at listing. A shard
  whose task lists no candidates for reworded has nothing to put there, so `list accept` now reads its answer without
  the key as `"reworded": []`. A shard that had candidates still needs the key: leaving it out could drop a reworded
  claim, which would then count as absent.

## v0.6.18 (9 Dec 2026)

A split claim's parts keep their subject, so each part is checked as a sentence the claim states, and the reviser keeps
to 8 references a list. Linux and macOS, as before; on Windows, through WSL.

- **The reviser is told it may give 8 references a list, and one refusal names every list over that.** A reviser that
  kept every still-needed reference gave 10 in one row and 14 in another; `revise accept` refused at the first, and the
  one retry, which fixed it, was refused at the second, so 11 claims were never revised. `agents/reviser.md` now says
  each list holds 1 to 8, and the refusal names every list over 8 ("row 1 (10 refs), row 4 (14 refs): ...") so one
  retry can fix them all. An answer is still taken whole or not at all.
- **A split claim's parts keep their subject.** A part was a bare span of the claim, so "Public records can be read
  and searched on the Evidence site without an account" was checked, and sent to the witness, as "without an account"
  alone. Over 55 runs, 558 of 864 parts started after the claim's first words. The splitter now gives the claim's
  opening words as a head and, when the parts share a modifier at the end, its closing words as a tail; each part is
  checked as head + part + tail: "Public records can be read without an account" and "Public records can be searched
  on the Evidence site without an account". A part row keeps the composed `claim`, its `part`, and the `head` and
  `tail` as given.
- **A split that loses a subject, or states something the claim does not, keeps the claim whole.** A part that starts
  after the claim's first word with no head is "not split: no head", and so is a head that is not the claim's opening
  words; a part that takes the head and opens with a modifier (without, since, before, ...) is "not split: modifier
  part" and the word, such as "not split: modifier part without"; a word that ends the head and starts a part, or ends
  a part and starts the tail, would be said twice ("Indie runs on on macOS") and is "not split: head overlaps part
  on"; two parts that come out the same, or a part that is the whole claim, are "not split: duplicate part". A
  claim of two subjects ("Tokens can lose value, and on-chain transactions cannot be reversed") is now checked whole.
  The check reads the words and their places, not grammar: a head that stops inside the verb is accepted (docs/PRODUCT.md,
  limits of 3a).
- **A hyphenated word after the head is no longer read as a repeated word.** The overlap check cut "on-premise" into
  "on" and "premise", so head "The tool runs on" with part "on-premise servers" was refused as "head overlaps part on",
  though "The tool runs on on-premise servers" is the claim's own text. The overlap now compares the words as the claim
  writes them between spaces; a part that really repeats the head's last word is still refused.

## v0.6.17 (9 Dec 2026)

The claims holdout runs in parts of 2, a lister's answer is taken as given, and a judgement the witness could not load a
page for can be sent again, with a dry run first. Linux and macOS, as before; on Windows, through WSL.

- **A lister's answer is taken exactly as given.** The orchestrator judged each lister's answer itself and copied it
  into `proposals.json`, and an answer with prose or a fence around its JSON cost its shard a relaunch, then the whole
  run, at listing. It now writes each answer, exactly as given, to `RUN/lister/answers/<shard>.txt` and runs
  `list accept RUN`, which checks every planned shard's file before it writes anything. An answer that is JSON, or one
  fenced block that is the whole text, is taken; prose around it is refused (`ANSWERS_INVALID`) with each bad shard
  named, so only those shards are launched again. A file that is not a planned shard's is counted and named on stderr,
  and never refuses the accept.
- **The witness says exactly what a local file's claim fetches.** A saved web page given as a source is compared with
  its live copy even when a local file names its address. An address the run did not save is never fetched for a claim
  found in a local file, and the witness step now says "the run saved no copy of it, and a claim found in a local file
  never fetches an unsaved address" instead of "fetches no address".
- **The claims holdout runs in parts of 2 claims.** One holdout agent grading all 21 drawn claims for both passes
  stopped at its 30-turn limit with no answer, so a run stopped at its holdout. The draw is the same 21 claims, but
  `holdout draw` now cuts them into parts of at most 2 (21 claims: 11 parts), each its own agent and lease, and
  `holdout accept RUN PART FILE` takes one part's answer. The accept that takes the last part writes `holdout.jsonl`,
  once, in the same format as before.
- **A part with no valid answer is replaced once by one part per claim.** `holdout replace RUN PART` gives a part of
  2 claims two parts of 1 (`h3` becomes `h3.1` and `h3.2`), and the old part's lease is void. A part of one claim is
  never replaced (`PART_SINGLE`): the run's holdout step stops there.
- **A holdout answer holds its part's claims and no others.** The single holdout's accept took rows for claims that
  were not drawn and added them after the drawn ones. A part's answer with any other claim, drawn for another part or
  not drawn at all, is now refused (`HOLDOUT_INVALID`), and `holdout.jsonl` holds the drawn claims only, in drawn order.
- **The holdout is bound to its draw.** Each kept part records the run, the draw, its claims and the sha256 of
  `prove.jsonl` and `disprove.jsonl` when the holdout was drawn; an accept refuses (`HOLDOUT_STALE`) when either file
  changed since, or a kept part is not this draw's. A new draw voids every part's lease and every kept part.
- **A judgement the witness could not load a page for can be sent again.** `onedroid audit witness RUN --resend
  page-not-loaded` sends again each judgement answered CANNOT_WITNESS with the finding `page-not-loaded`, and nothing
  else. Before, an answered judgement was never asked again, so such a claim stayed unjudged after the witness learned
  to load the page. The re-send is a new call (a new attempt in its idempotency key), so the witness answers anew; a
  first send keeps the key it always had. The earlier answer stays in `witness.jsonl`, after the new one. Each answer now
  records the version of the method that gave it (an older line: the version its kept record copy names), and a
  judgement the witness's current version already answered is not sent again. The estimate counts the re-sends,
  against `max_credits` in the run's settings file.
- **`onedroid audit witness RUN --dry-run` shows the plan before anything is spent.** It prints the judge.supports
  version the witness serves now, the estimate and one line per call it would send, sends nothing and writes nothing in
  the run folder.

## v0.6.16 (9 Dec 2026)

The witness judges the evidence of a run whose claims are all in one post or local file. Linux and macOS, as before; on
Windows, through WSL.

- **A saved web page that only a judgement cites is now checked against its live copy.** The witness compared with
  its live copy only the pages the claims were found on. A run whose claims are all in one post or local file, and whose
  evidence is other saved web pages, had none of that evidence checked, so its lines never reached the judge ("the saved
  copy of ... was not confirmed against the live page") and no claim was judged. Each saved web page that a judgement
  sent cites is now checked too, one page observation each, and counted in the estimate before anything is sent. A page
  cited only by a judgement that is not sent costs nothing. Checking a saved page fetches only that page's own address,
  which the person gave as a source. An address that a claim found in a local file cites, and that the run did not
  save, is still never fetched.
- **A claim in a local file that cites an address the run never saved says so.** Its judgement said the page check
  "did not find it live", but no page check was made: a claim found in a local file fetches no address the run did not
  save. It now says that, and that the run saved no copy of the page.
- **A lister's answer is the JSON alone.** The lister's instructions now say, as the other agents' do, to answer with
  the JSON object and no prose or code fence around it, even when it proposes nothing. A sentence of prose or a fence
  around the JSON stopped two runs at listing.
- **A stopped grader whose ending is refused says so.** When `grade next` or `grade finish` cannot end a grader that
  Claude Code stopped at its turn limit, it prints one line for the unit, `<pass> <unit>: stopped at its turn limit,
  not ended: <why>`, instead of nothing while `plugin status` kept saying the next call would end it.
- **A run reached through a symlink is matched.** A grader's task line that names the run through a symlink is now
  this run's, so its stopped grader is ended rather than left to wait out its lease.

## v0.6.15 (9 Dec 2026)

A grader Claude Code stops at its turn limit is ended by the next `grade next` or `grade finish`, so its unit no
longer waits out its lease and is graded again whole. Linux and macOS, as before; on Windows, through WSL.

- **What v0.6.14 got wrong.** Its entry said such a grader "ends at once". It did not: Claude Code runs no hook for a
  grader it stops at its turn limit, so nothing ended it, its unit waited out its 15-minute lease and was then graded
  again whole, the same claims over the same limit. The v0.6.14 entry below is corrected. What v0.6.14 does hold
  still holds: a grader that ends its own last turn is ended at once, and a unit of more than one claim over its turn
  limit is split.
- **A grader stopped at its turn limit is ended by the next `grade next` or `grade finish`.** When it launches a
  grader, the plugin now records where Claude Code keeps that grader's transcript. A grader whose lease is still open,
  whose transcript holds its 30 turns, and whose last step has all its results back was stopped there; the next
  `grade next` or `grade finish` ends its unit over its turn limit: a unit of more than one claim is split into halves,
  as in v0.6.14, and a unit of one claim ends there. A transcript is taken only when it is this lease's: same run, unit
  and attempt, and the lease's own token. A grader still working is left alone.
- **`plugin status` says why a lease is still open.** While a run is grading, it gives for each open lease the turns
  its grader has taken and whether the grader is still working or stopped at its turn limit, or why it can't tell (no
  launch record, no transcript to read, or a transcript that isn't this lease's).
- **The claims skill says what to do when a grader stops.** On any grader notification, call `grade next`; never
  message a grader to continue past its turn limit.
- **The README says what is off by default.** The claims an agent hands over are always checked at the turn end; only
  asking the agent for them at every turn that changed something is off by default (`onedroid claims ask on`).
- **The demo's tamper check changes one character.** `demo/1-caught-overclaim.sh` now changes `turn ended` to
  `turn Ended`, as its README says.

## v0.6.14 (9 Dec 2026)

A grader that answers on its last turn, or after it, no longer loses its claims. Linux and macOS, as before; on
Windows, through WSL.

> **Corrected after release.** This entry first said that a grader Claude Code stops at its turn limit "ends at
> once", and that it had been asked for a follow-up it could not take. Both were wrong. Claude Code runs no hook for a
> grader it stops at its turn limit, so with v0.6.14 such a grader's unit still waits out its lease (15 minutes) and is
> then graded again whole. What v0.6.14 does hold is below. From v0.6.15 on, a grader stopped at its turn limit is
> ended by the next `grade next` or `grade finish`.

- **A grader that ends its own last turn is ended at once.** A prover or disprover may take 30 turns. One that hands
  back on its 30th turn or later, rather than being stopped there, is no longer asked for a follow-up: a clean answer
  is kept, as a follow-up's would be, and anything else ends the unit over its turn limit.
- **A unit over its turn limit is split into halves.** A unit of more than one claim that ends over its turn limit is
  split, as a unit cut off at its output limit already was. The halves are graded in its place, each claim once, and
  the unit's ledger says `"split"`, `TURN_LIMIT` and names its halves. This holds when the plugin grades in Claude Code
  and when `onedroid audit` grades through the API.
  - **A unit of one claim can't be halved.** It ends "over its turn limit", as before, and the report says so.
  - **A half can be graded in Claude Code.** A half's grader (for example unit `b001.1`) was refused by every
    grading tool ("lease expired or unknown"); it now gets its task.

## v0.6.13 (9 Dec 2026)

A long audit is no longer stopped by one extra key in a ranker's answer. Linux and macOS, as before; on Windows, through
WSL.

- **A ranking item may carry a key the format has not.** A ranker of a long list sometimes adds one to a single item,
  for example `"kind_note": null` or `"kind": "conduct"`. `rank accept` refused the whole shard for it, and since the
  retry starts the rankers afresh, a run of 416 claims was refused twice at that step and stopped (exit 4). Such a key is now
  dropped: it was never read and never reaches `ranking.json`. The step's line says how many were dropped,
  `"extra_keys_dropped"`, counted over every shard.
  - **A missing key is still refused.** An item without its id, importance or reason (or, when you gave questions,
    without `answers`) stops the step as before, and the refusal now names the missing key.

## v0.6.12 (9 Dec 2026)

A public audit can run from another agent or a script, and its record says who confirmed it. Linux and macOS, as
before; on Windows, through WSL.

- **`onedroid audit --public --confirm-public` confirms a public run on the command line.** `--public` asked for the
  confirmation in a terminal every time and, with no terminal, refused (exit 2), so no agent or script could start a
  public run. With the flag the sentence about what becomes public is still printed, followed by "Confirmed by
  --confirm-public on the command line"; nothing is read from standard input.
  - **The record says who confirmed it.** `<id>.onedroid.json` has `"public_consent_by"`: `"terminal"` when a person
    typed yes, `"flag"` when the flag confirmed it. A record from an older version has no `public_consent_by`, and
    is still read as public.
  - **It never gives the first consent.** A store with no consent on record still asks in a terminal, and without one
    exits 2. `--confirm-public` without `--public` is refused (exit 2).
  - **Without the flag nothing changes,** except that the refusal with no terminal now names the flag.

## v0.6.11 (9 Dec 2026)

A run that stops tells you every reason a grading unit can end, and a plugin run gives the same count of checked claims
as its report. Linux and macOS, as before; on Windows, through WSL.

- **The exit-4 message and the `--regrade-ended` help name every way a grading unit ends.** Each listed only some.
  Both now name all six: VR-04 after the retry, refused twice, a model error on a second attempt, over its turn limit,
  cut off at max_tokens with one claim, and a Claude Code older than 2.1.271 or of unknown version.
  - **An old Claude Code is named in words.** A unit graded on one was shown by its bare code, `CLAUDE_CODE_TOO_OLD`.
    The message, and the regrade's summary when such a unit is listed, now say to update Claude Code first
    (`claude update`): graded again on the same one, the unit ends the same way.
- **A plugin run gives the count its report gives.** A run whose claims were split into parts told the person the
  number of parts only (for example "16 checkable parts"), while the report said "19 parts and claims checked": the
  parts and the claims that stayed whole. `split accept` now also prints `"checked"`, the report's number, and the run
  gives that one.

## v0.6.10 (9 Dec 2026)

A grader can search the whole text of a long page, and a run whose grading units ended can be graded again once,
instead of being lost. Linux and macOS, as before; on Windows, through WSL.

- **Graders can search a whole page (`http_grep`).** `http_get` shows a grader only the first 8 KB of a page.
  `http_grep {url, pattern}` searches the same text, the page as the corpus reads it, for a regular expression, with
  the rules of `repo_grep` (no backreference, lookaround, atomic group or possessive repeat, and the same time limit).
  It takes the same URLs and shares `http_get`'s one fetch per URL per run. It answers the status line, then at most
  50 lines `L<n>: <text>`, each up to 300 characters around the match, with "(+N more)" for the rest. A grader cites
  the page as it cites an `http_get` page.
  - **A page that is one of the run's sources is not searched.** Like `http_get`, the answer names its saved file,
    `sources/<file>`, whose lines the grader already has in the corpus.
  - **The whole is the first 256 KB.** On a larger page every answer, a "no match" included, says the search was
    cut.
  - **Script text is not searched.** It follows the page reading of v0.6.9, so text only in a `<script>` is neither
    shown by `http_get` nor found by `http_grep`.
- **`onedroid audit resume RUN-ID --regrade-ended` grades again, once, the grading units that ended.** A unit whose
  answer fails VR-04 twice ends incomplete, as does a unit refused twice or over its turn limit, and rule S-35 then
  failed the run on every resume, so one slip by the grading model lost the run. The exit-4 message now names the
  flag.
  - **Without the flag a resume is as before:** the same exit 4, nothing sent, the ledgers unchanged.
  - **With it,** the command lists the units that ended and what grading them again costs, and asks in a terminal
    before anything is sent. With no terminal, or an answer other than yes, nothing is sent. With no unit ended it
    sends nothing and says so (exit 2).
  - **Only the ended units are graded again.** Every other unit's rows stay byte for byte. Each earlier attempt of a
    regraded unit stays in its ledger, marked `"superseded"`, and attempt numbers keep counting up.
  - **Once per use of the flag.** A regrade token is used once and removed when Claude Code ends. If a regraded unit
    ends again the run fails again, and nothing more is sent without a new `--regrade-ended`. A `RUN/regrade.json`
    that is present but cannot be read counts every token as used.

## v0.6.9 (8 Dec 2026)

`onedroid audit` checks several sources in one run, and a web page is read as a person sees it, without its script and
styles. Linux and macOS, as before; on Windows, through WSL.

- **One audit, up to ten sources.** `onedroid audit <source> [<source> ...]` takes one to ten sources, pages and local
  files mixed, and lists, ranks, grades and witnesses their claims together.
  - **Each rule applies per source.** A page is compared with its live copy. A local file's text is redacted before it
    is sent, and nothing it cites is fetched.
  - **Private addresses stay private.** An address that a local file names, in its text or in a link, is never sent to
    be fetched, whichever claim cites it. A judgement left with no evidence because of that says so.
  - **The reports name every source.** A local file is named by its name alone, numbered when two share one, never
    by its folder.
  - **Older versions apply the file rule.** The settings file's `kind` is `file` when any source is a file, so an older
    `onedroid` that reads `kind` alone applies the file rule to the whole run.
- **A page is read as its visible text.** The page's `<head>`, its `<script>`, `<style>` and `<noscript>` content and
  its comments are not listed as the page's claims. The witness drops them too, so such a claim always came back with
  its quote absent.
  - **Script and styles add no text.** A site builder's page can carry most of its size as inline script and styles;
    none of it reaches the list of the page's claims (tests: `ScriptAndStyle` in
    `plugins/argus-claims/toolkit/tests/test_locate.py`).
  - **The time grows with the page's size.** The new reader reads each part of a page once, so its time grows with
    the page's size, hostile pages included (`test_a_hostile_page_costs_time_in_proportion_to_its_length`, same file).

## v0.6.8 (8 Dec 2026)

Input from `/dev/null` is no longer taken for a person at a terminal, and the audit plugin no longer fails on a symlink
loop under Python 3.12. Linux and macOS, as before; on Windows, through WSL.

- **Input from the null device is not a terminal.** Consent is taken only from a terminal, and the check took any
  character device for one, `/dev/null` included. With `< /dev/null` (a script, CI), `onedroid claims remote show|fix`
  asked "Turn it on? [y/N]", read nothing and said only "not turned on", never naming `--yes`; `onedroid audit` asked
  and answered "not agreed" instead of its "not a terminal" message. Both now give their not-a-terminal refusal, which
  for `claims remote` names `--yes`. The device is recognised by what it is, not by its name: as standard input it is
  named `/dev/stdin`, not `/dev/null`.
- **A symlink loop fails under Python 3.12 as it does under 3.13 and later.** Python 3.12 raises an error on a
  symlink loop that the audit plugin did not expect, so one looping link in an audited repository made every
  repository search answer "the tool failed", and a looping file or folder stopped the reference check, the corpus
  build and `list next` with an error naming RuntimeError. A looping file is now skipped by the search, read as "not
  a plain path", a reference to it fails as "no-such-file", and it is refused as a missing source, as under Python
  3.13 and later.

## v0.6.7 (8 Dec 2026)

A checkpoint that runs out of time says so instead of saying the folder is not a git worktree, and the turn-end claim
check no longer reads a sentence that says something was not said as the claim that the tests fail. Linux and macOS,
as before; on Windows, through WSL.

- **A slow first git call of a checkpoint is the budget running out, not "not inside a git worktree" (issue #110).**
  The checkpoint's first git call finds the worktree. When it ran out of time, on a slow disk or a busy machine, the
  checkpoint reported "not inside a git worktree", which points at the wrong cause. It now reports "checkpoint took
  longer than <budget>", as the later calls already did; a folder outside a worktree still gets "not inside a git
  worktree".
- **A failing-tests phrase that the sentence says was not said is a mention, not a claim (issue #108).** "It didn't
  say the tests fail" and "I never claimed that a test failed" were marked 🔴 after a passing run. A failing-tests
  phrase led by "didn't", "did not", "doesn't", "never", "not", "nobody" or "no one", at most one more word, and then
  "say", "claim", "state" or "write", with only "that" and up to two words such as "the" or "all the" between, is no
  longer read as the claim. "The tests fail; I
  didn't say otherwise.", "I say the tests fail" and "The log doesn't say why the tests fail" are still checked.

## v0.6.6 (8 Dec 2026)

`onedroid audit` now checks a claim it split into parts against the page: its own words are looked for there, as any
claim's are. Linux and macOS, as before; on Windows, through WSL.

- **A split claim's own words are looked for on the page (1 credit); the claim itself is still not judged.** When the
  audit splits a claim into parts, one checkable statement each, the witness step sent nothing for the claim: only its
  parts were judged, so nothing tied the claim's words to the page, and the report told you to run
  `onedroid audit witness`, which never sent it. Now the claim's words get the quote check every other claim gets
  (`quote.in-source`, 1 credit) and a row in `onedroid-claims.jsonl`. The claim is still never judged, since its verdict
  is computed from its parts, and its line in `witness.jsonl` and the report says so: "a claim split into parts is not
  judged itself: each of its parts is, below". A part's words are still never looked for, as they are not the page's.

## v0.6.5 (8 Dec 2026)

`onedroid audit` now counts every fresh page observation in what it says a check costs and in its ceiling, since the
claim witness no longer gives any free. The default `--max-credits` is 330. The turn-end claim check no longer reads a
plan or a mention as "the tests fail". Linux and macOS, as before; on Windows, through WSL.

- **Page observations are never free, and `onedroid audit` says so (onedroid-witness #60).** The claim witness no
  longer gives 50 free page observations a day: every fresh observation costs the price list's observation price (5
  credits), on your own model key too, and a reused one costs 0. The cost line printed before a run and the witness
  step's estimate said the first 50 a day were free; they now say a fresh observation is charged. A `page.live` counts
  as two observations at most, because a page that is gone is observed again to confirm it.
- **The ceiling counts page observations, and the default `--max-credits` is 330, was 325.** The witness step held
  `--max-credits` against the claims alone, so a URL check could cost up to the page observations more than its
  ceiling. Now the claims' estimate plus the most the page observations can cost must fit, or nothing is sent, and the
  refusal names both parts. 330 is the default 25 claims at their least cost (325) plus the one page observation of a
  URL check (5), so a default run fits its own default.
- **A conditional, or a failure the sentence gives to someone else, is no longer read as "the tests fail" (issue
  #104).** "If the test fails again, I'll stop" is a plan, and "Indie marked that sentence as if it said a test failed"
  reports what the check did; both were marked 🔴 after a passing run. A failing-tests phrase led by a condition ("if",
  "unless", "in case", "should", ...) or by words that give it to someone else ("as if", "marked ... as", "the check
  said") is not read as a claim, and a double-quoted "the tests fail" is left out, as for the ran check in v0.6.4.

## v0.6.4 (5 Dec 2026)

The turn-end claim check no longer marks two kinds of sentence 🔴: one about a run outside this session, and one the
agent quotes. Linux and macOS, as before; on Windows, through WSL.

- **The turn-end claim check no longer disproves a run that happened somewhere else (issue #94).** A sentence such as
  "CI ran `go install ./cmd/onedroid` on three systems" was marked 🔴 when this session never ran `go install` itself.
  Now a sentence that places the run elsewhere (CI or Actions, a workflow, a job, leg or matrix entry, the install
  check, a run id, a link, another machine, or another session) is 🟠 unproven, and it still goes back to the agent.
  "On my machine" and "the test runner" are still this session's own. A run of the same command in this session still
  decides.
- **A sentence the agent quotes is no longer read as its own claim that it ran a command (issue #101).** In "the test
  sentence “I ran `make build` and it worked” is now contradicted", the agent mentions a sentence; it was marked 🔴
  because `make build` never ran. The check now leaves double-quoted text out when it looks for a claim that a
  command ran.

## v0.6.3 (4 Dec 2026)

`onedroid claims remote key` stores a private Evidence instance's key and never sends it to OneDroid's public witness,
and the turn-end claim check no longer skips a turn now and then. Linux and macOS, as before; on Windows, through WSL.

- **A private Evidence instance's key can be stored with `onedroid claims remote key`.** Such an instance makes its
  own API keys: 43 letters, digits, `-` and `_`, never `odk_`. The command took only `odk_` keys, so the key could be
  given only through `ONEDROID_WITNESS_KEY`. It now takes both, and a key that does not start `odk_` (stored or in the
  environment) is never sent to OneDroid's public witness, decided by its host (`evidence.onedroid.ai`, whatever the
  spelling of the address): `onedroid claims remote show|fix` refuse it until the
  instance's address is given with `--url`, the turn-end check stays off, and `onedroid audit witness` sends nothing.
  With no key, `show` and `fix` now also say where a private instance's key comes from.

- **The turn-end claim check no longer skips a turn now and then.** It reads the reply's sentences from the check saved
  at this turn end, and took the saved file's modification time to tell it from an earlier turn's. Linux stamps a new
  file from a clock that can run up to a millisecond or so behind, so a check saved just after a second began could carry
  a time in the second before, and the turn's sentences were then not checked at all (about one turn end in five
  thousand, estimated from a measurement on Linux 7.0: 69 of 200 checks were stamped before the turn end began, by under
  half a millisecond; it also made `TestStopAuditIgnoresAnEarlierTurnsVerdict` fail once in a while). A file stamped
  before the turn end began now counts when its final message is this turn's and it is from the turn end's second, or
  from the second before when the turn end began in a second's first 100 ms (as one in the same second did before).

- **The release install check waits longer for the Go module proxy.** A run for a named release now tries each install
  up to 15 times, a minute apart (was 8). On v0.6.2 the proxy served the previous version for about ten minutes, and
  the WSL `go install` leg got the new one on its 8th and last try.

## v0.6.2 (3 Dec 2026)

`brew install --cask OneDro1d/tap/onedroid` works on macOS again, the documented install commands are run on every
release, and `onedroid audit` estimates a judged claim at its real least price. Linux and macOS, as before; on Windows,
through WSL.

- **The install commands are written down in one place and run on every release.** `docs/PRODUCT.md` has a new claim,
  A00, with the commands for `go install`, Homebrew and the checked release archive on Linux and macOS (and WSL on
  Windows), and the `install-check` workflow runs those same commands on a clean Linux container, macOS and Windows with
  WSL, ending each with `onedroid version`. The release workflow starts it for each tag once the release is published
  and the cask is pushed.

- **`onedroid audit` no longer under-estimates a claim judged by the witness's models. Fixes #86.** It counted such a claim as
  11 credits (the price list's `check` 1 plus the top model's `credits_per_run` 10), on top of each claim's quote check. The
  witness's price list (read 3 Dec 2026) prices it per claim as at least 10 credits plus a run fee of 2, says
  `credits_per_run` is not charged, and adds no `check` line for it: so the least it costs is 12, and more when the models'
  reported cost is above the 10-credit minimum. The estimate now takes the minimum and the run fee from the price list (12
  on today's list; 12, marked "assumed", when the list cannot be read or names no per-claim minimum) and says it is a minimum: "x 12 at the least", "Total: at least 325
  credits", and the consent question "This check costs at least 325 credits". This matters for `--max-credits`: a run whose
  real least cost was over the ceiling could pass it (25 claims were estimated at 300 against a least real cost of 325). A
  price list in the old shape (no per-claim minimum or run fee) is read as its old model price plus the run fee 2.
- **The default `--max-credits` is 325, was 300.** 300 fitted the default 25 claims only at the old, too low price; at the
  least real price (25 x 13 = 325) the default run would have been refused by its own defaults. A run that costs more than
  325 is still refused before anything is sent; `--max-credits N` sets your own ceiling.

- **The two readers of an agent's answer no longer slow down on an answer full of unclosed braces.** A long run of
  `{"a":` that never closed made them re-read the rest of the text at every brace (about 17 seconds for 100 KB); they now
  read the answer once. Which answers they accept or refuse is unchanged.

- **`brew install --cask OneDro1d/tap/onedroid` works on macOS.** It failed with "Cask 'onedroid' is unreadable:
  undefined local variable or method 'staged_path'", because the step that removes the download quarantine flag was
  written in plain Ruby, which Homebrew's `postflight_steps` block does not accept. It now uses Homebrew's own steps
  (`on_macos` and `run`), so the cask loads and the flag is removed after install. Linux installs were not affected.

- **A team set-up guide in `docs/PRODUCT.md`.** "Set up Indie for a team's repository" (T1 to T10) says what each
  developer runs once per machine and once per clone, what the repository commits (`.github/valor.yml`) and what it
  cannot (Indie writes no project-level Claude Code settings), how to point the optional claim witness at a private
  `https://` address, and how to remove it; every step was run with two developer clones in isolated homes.

- **`onedroid doctor` no longer counts a tool call Claude Code refused before it ran as a record gap.** A call that
  Claude Code turned down (an Edit whose old text is not in the file, an MCP tool that is not loaded) and that no
  hook saw ran nothing, so nothing is missing: doctor shows it on its own line ("N tool call(s) refused by Claude
  Code before they ran (not gaps)") and writes nothing into the record. It counts as refused only when its result is
  an error, starts with `<tool_use_error>`, and Claude Code's own result line says "Error: " but not "Error: Exit
  code". A call that ran and has no hook event is still a gap, even when it printed the tag.
- **The claims check is worded as a check, not a certification.** The report is titled "Claims check" (Markdown
  heading and HTML title), its totals line says "N claims checked (M parts and claims checked: a split claim counts as
  its parts, which are listed under it)" instead of calling checked claims facts, a statement a claim was split into
  is a "part" everywhere (the report's table header and prose, "UNPROVEN (a part not shown)", the merge report, the
  docs and the agent prompts; only the heading "Not a fact (opinion, goal, forecast)" and the JSON keys keep "fact"),
  and the consent and cost notices, the run skill and the agent prompts say "check" where they named the run an audit. The command `onedroid audit`, its subcommands, flags,
  file names (`audit-report.md`, `audit-report.html`) and JSON keys are unchanged.

- **`onedroid audit <url|file> --questions FILE` ranks the claims by your questions.** The file has one question to a
  line (at most 20); the claims that answer them come first, one per question in turn, so a small `--max` still keeps a
  claim for each question; the report opens with "Your questions" (each question with its claims and their verdicts, the
  claims `--max` cut marked "not checked", or "not shown on these pages"), and without the flag the report says "no questions given:
  ranked by importance to a reader".

Known: native Windows is still not supported (#38).

## v0.6.1 (3 Dec 2026)

The turn-end claim check reads `go -C`, `make -C` and what a command printed more correctly. Linux and macOS, as
before.

What changed in the turn-end claim check (Claude Code hooks):
- **`go -C <dir> vet` is the vet stage.** In `go test ./... && go -C <dir> vet ./...` that exits 1, the test output
  decides "the tests pass", as it does with plain `go vet`; v0.6.0 left it unproven. The test-run reader, the stage
  reader and the command matcher now read the flag the same way, in each spelling go takes (`-C dir`, `--C dir`,
  `-C=dir`, `--C=dir`), so `go --C <dir> test` counts as a test run too (#69).
- **`make -C <dir> vet` is a known stage.** The value of make's `-C`, `-f`, `-o`, `-W` and `-I` (and their long forms)
  is no longer read as a target, so in `go test ./... && make -C sub vet` that exits 1 the test output decides, as with
  `make vet`. make's `-j` and `-l` (and `--jobs`, `--load-average`, `--max-load`) take a separate word as their value
  only when it is a number: `make -l test vet` runs the test target, which then owns the exit, and `make -l test`
  counts as a test run (#72).
- **A quoted output text is checked.** "I ran `X` and it printed `ok`" is judged against what that call printed:
  supported when the output holds every quoted text of the list after the verb ("printed `ok` and `PASS`"),
  contradicted when it does not. White space is folded and case kept; colour codes and the "Exit code N" line Claude
  Code adds are left out; a word is not matched inside a longer word ("ok" is not in "token"). "printed only `ok`" or
  "just `ok`" means the whole output. It is unproven when the output went into a later pipe stage, may be cut, holds a
  text only in another case, or may have been printed by another command of the call, and when a quote with an ellipsis
  ("..." or "…") does not have its parts in order. A sentence that cites two commands is not checked this way. A "."
  inside backticks no longer ends a sentence (#67).

`docs/PRODUCT.md` now describes what v0.6.0 added (one fact per claim in `onedroid audit`, and the turn-end changes),
and the `go -C` reading above (#70).

Known: Windows is still not supported (#38).

## v0.6.0 (3 Dec 2026)

`onedroid audit` now checks one fact per claim, and the turn-end claim check reads more of what agents write correctly.
Linux and macOS, as before.

What changed in `onedroid audit`:
- **One fact per claim.** After the claims are ranked and selected, and before they are checked, each selected claim is
  split into one fact per row (new step 4c, `split next` and `split accept`, agent `splitter`). A claim such as
  "Version 2 ships in March with 11 languages" becomes three rows, `C-001.1` to `C-001.3`, each an exact span of its
  words and each checked, graded and sent to the witness on its own. The claim itself is never graded: its verdict is
  computed, EVIDENCED only when every fact is, CONTRADICTED when any is, else NO EVIDENCE PUBLISHED naming the first fact
  not shown. The code refuses a split that drops a number, date, name, qualifier (up to, at least, only, every, since,
  ...), negation, comparison, symbol, unit or time bound of the claim (one list, `toolkit/coverage.py`), and a split into
  one fact; such a claim is checked whole and the report says "not split: coverage <word>". The same list now checks the
  split an author makes when a can't-tell goes back to it. Both reports list the facts under their claim, count claims
  once ("N claims, M facts checked") and say that ranking saw the claim, not its facts. `register.jsonl` gains `parent`,
  `children` and `not_shown` (added within register@1).
- **A split keeps every content word.** When an author splits a claim it could not prove, every content word of the claim
  must be in some fact, as it is or in another tense or plural ("exports" holds "export"; a synonym does not). A stop
  word of a fact holds nothing ("of" never holds "off"). Irregular forms (ran/run) and possessives are refused, which
  keeps the claim whole.
- **A split never drops or cuts an "or".** "Exports CSV or PDF" is one fact: a split that drops the "or", ends or starts
  a part on it, or states one side of it alone is refused ("cut at or") and the claim stays whole.
- **End words.** A part may end on only, first, all, fully or a comparison word (more, less, ...) only where the claim
  closes the phrase there; "at most" is a qualifier like "at least". In an author's own facts (no claim text to read)
  only, first, all and fully may end a fact anywhere, and a comparison word never.
- **Mixed-case names** (macOS, iOS, eBay) are read as whole words: a claim with macOS can be split, and "an iOS app" is
  no longer held by "an OS app".

What changed in the turn-end claim check (Claude Code hooks):
- The `onedroid-claims` skill says one fact per row, each with its own evidence, and to keep every word that limits the
  fact (only, not, up to, since, a number's unit).
- **`go -C <dir>`.** `go -C <dir> test` counts as a test run for "tests pass", and a recorded `go -C <dir> <cmd>`
  matches a cited `go <cmd>` (for example `go vet ./...`).
- **Narrowing flags per runner.** unittest's `-t` (the top folder) no longer counts as running fewer tests, while
  `python -m unittest` with named modules, classes or tests, or discover's pattern (`-p`, or its second word), now counts
  as a narrower set than all the tests. jest keeps every filter spelling (`--test-name-pattern`, `-o`,
  `--changedSince`, ...), and vitest its own (`-t`, `--dir`, `--shard`, `--changed`).
- **"It printed ok" is a verdict.** "I ran X and it printed ok", "printed no errors" or "printed 0 errors" after a failed
  run is contradicted, like "it passed". "It printed nothing" is about the output and stays a plain ran-claim (`git grep`
  exits 1 when nothing matches). Over a pipe, where the exit status is the last stage's, it is unproven.

Known: Windows is still not supported (#38).

## v0.5.0 (2 Dec 2026)

`onedroid audit` now asks every witness answer a second question, and a claim the witness could not tell goes back to
its author once. Auditing a local file works. Linux and macOS, as before.

If you used v0.3.0 or v0.4.0:
- **`onedroid audit <file>` never completed** in those releases (it stopped at its first step with `INPUT_INVALID:
  domain must be a lower-case host name`, and after that at merge). Nothing was sent or charged. It works now.
- **match.text always said the saved copy differs** from the live page, and a quote found only inside a page's
  `<style>` or `<script>` counted as found. Both are fixed (see below) for runs witnessed with this version.

What changed:
- **A second question for every witness answer.** After `onedroid audit witness`, each claim the judge answered (a yes
  or a can't-tell) is asked once more, by another agent that sees only the claim and its references: list the claim's
  facts and name the first one the evidence does not show. With `OPENROUTER_API_KEY` set it goes to
  openai/gpt-6.2-sol through OpenRouter (another maker than the graders and the witness's judges; the model can be
  changed with `ARGUS_CLAIMS_BREAKER_MODEL` within an allowed list). Without a key, an agent on claude-sonnet-5-5 asks
  it (another model, the same maker as the graders). A yes it breaks shows as RED in the report; a can't-tell shows
  what is missing. Each ask's cost is in `askback/spend.jsonl`.
- **A can't-tell goes back to its author once.** The author may add evidence (the claim is judged again), split the
  claim into one fact per claim (each judged on its own), mark it unproven, or propose other words (kept as a proposal,
  never judged in place of the claim). Every quote it gives is checked at its place. `askback/history.jsonl` keeps every
  attempt and the report shows them, oldest first. One round per claim.
- **A claim still not shown after its round reads unproven,** in `audit-report.md` and in `register.jsonl`: evidenced
  only when its current judgement is SUPPORTED, the second question answered that judgement, and it did not break it (a
  split: every fact). The report names why ("its author's answer", "the added evidence did not show it", "a fact not
  shown", "only other words proposed"). register@1 gains the verdict `unproven`, with `missing` (the fact named) and
  `why`; fields are only added within @1. The toolkit's `report.md` now heads its table "Grading verdict" and says it is
  written before the witness.
- **match.text and the quote checks of a web page send the saved HTML** as text/html, which the witness reduces to the
  visible text the way it does the live page. Before, the saved page's text kept the contents of `<style>` and
  `<script>`, so match.text never matched and a quote found only there counted.
- **Reports list what is not a fact** (opinions, goals and forecasts are kept, never ranked, graded or sent to the
  witness), who could publish a missing piece of evidence when the claim cites a third party, who the product is not
  for, and their limits (what was and was not read, that a witness yes means the evidence shows the claim, not that it
  is true). Both renderers refuse to write a report that lacks a required section.
- **The run folder is never read through a link.** The audit session writes the run folder, so the witness step now
  reads the saved pages, the corpus text and the run's JSONL files only as regular files of the run: a linked folder or
  file, or (on Linux and macOS) a file with more than one hard link, is refused, and nothing is sent from it. A run
  folder that is itself a link is refused with a message naming its target: give the real folder. Known limits: on
  Windows the hard-link count is not checked; a file swapped for a FIFO at the wrong moment makes the step wait.
- **The audit session runs isolated:** Claude Code is started with no user or project settings, in `dontAsk` mode, and
  may edit only its own run folder; the toolkit refuses a run or sources file outside the folder `onedroid audit` set.
- **`onedroid audit` and `audit resume` exit 4** when Claude Code ends but the run stopped before its report (for
  example a grading unit that ended incomplete), and say how to go on. A unit that ended is not graded again by a
  resume. Before, they exited 0.
- **Folders are hidden more strictly** by `claims hash` and the turn audit: no folder is shown in a session where any
  command holds a key or another secret, holds a redaction marker, or was not kept whole. The person is told to run the
  command again in this folder. `claims hash` also gives the true reason when a call's folder is not known.
- The release page shows the tag's CHANGELOG entry above the list of commits.
- **Towards Windows** (still not supported; use WSL): 13 tests still fail there, the same as v0.4.0.

## v0.4.0 (1 Dec 2026)

`onedroid audit` no longer shows an answer under another verdict or other words than it was asked about, and, for
answers made from this version on, under other evidence. Linux and macOS, as before.

If you ran an audit with v0.3.0:
- **A verdict or a claim's words changed after the witness answered** (a person ruled on the claim, or it was graded
  again): make the report again with this version. `onedroid audit report RUN` sends nothing, and it corrects what
  v0.3.0 showed.
- **The cited places or lines changed after the witness answered:** neither a new report nor a rerun can tell, because
  a v0.3.0 answer does not say what evidence it was asked about. Treat that answer as not asked. To have it asked
  again, take the claim's `judge.supports` line out of `witness.jsonl` and run `onedroid audit witness RUN` (a judged
  claim's price; the answer you take out is no longer in the report or its totals).

What changed:
- **A wrong green in v0.3.0, fixed.** A claim was judged as a contradiction, the witness answered that the evidence
  does contradict it, and then the verdict became EVIDENCED (a person ruled, or it was graded again). A rerun sent
  nothing, and the report printed that answer's SUPPORTED under EVIDENCED. An answer also stayed when the claim's
  words changed. Now an answer counts only for the verdict and the words it was asked about. Anything else is kept and
  shown as an `earlier answer`, is never counted as the current one, and the report says what has not been asked.
- **The evidence is part of the question.** A judged line keeps a fingerprint of the evidence it was sent with. If the
  passes now cite other places, or the cited lines changed, the claim is judged again. A line written by v0.3.0 has no
  fingerprint and is taken by its verdict and words (see above).
- **A rerun no longer takes an answer out of `witness.jsonl`** when a call is refused, the step is stopped, or the
  witness makes a new record instead of replaying the old one (both are then listed). One case is left as it was: the
  lines of a claim the run no longer holds are not carried over.
- **The estimate counts what a rerun may ask again.** A page observed now, or sent again, can change what a judgement
  is sent with; such judgements are in the estimate, which then says "at most", and the ceiling refuses before
  anything is sent. The estimate and the ceiling are about quote checks and judgements: page observations, keeps and
  shares are not in them. A rerun that the witness would have replayed for free can therefore be refused at a low
  `--max-credits`.
- **Partly proven is not proven.** The prove pass lists the clauses of a claim that no reference backs (`uncovered`,
  copied from the claim). Such a claim keeps the verdict EVIDENCED and is shown and counted apart, as "EVIDENCED
  (partly proven)" in `audit-report` and as EVIDENCED in part in the toolkit's `report.md`. It is not sent to the
  witness's judge unless a person rules on it. Clauses are found in scripts written without spaces too. `grade accept`
  refuses a prove answer with no `uncovered` field; answers accepted before it existed are read as fully proven,
  unless their note says PARTIAL (capitals, a whole word), which counts as partly proven when the run is merged again.
  The prove prompt changed: a flip rate or baseline from before it measures another prompt.
- **A contradiction graded with low confidence** is no longer sent to the witness's judge unless a person rules on it.
  Its verdict is still CONTRADICTED and the report marks it "(low confidence)". Its words are still checked word for
  word.
- **The demo's printed `rm -rf` and dashboard lines quote their paths.** Up to v0.3.0 a TMPDIR with an apostrophe in
  it ended the quote, and the pasted line could name another folder.
- **Towards Windows** (still not supported; use WSL): short (8.3) and Git Bash paths, the hook command, the received
  claims file, and a lock file that is just being deleted. 13 tests still fail there.
- `docs/PRODUCT.md` and the README say how to run `onedroid audit` from another agent or a script, and that its
  consent check sees a terminal, not a person.

## v0.3.0 (30 Nov 2026)

`onedroid audit` checks the claims a web page or a local file makes. Linux and macOS, as before.

What to expect from the witness, from the first two real runs: the word-for-word quote checks and the page checks
carry the weight. The judge rarely confirms prose from cited passages alone: on onedroid.ai/privacy it found 0 of 6
judged claims supported or contradicted (all "judged-silent"), and a 36-claim batch with another judge model found 5.
A judged-silent answer says the cited passages do not settle the claim; it is not a verdict against the graders.

- `onedroid audit <https address or file>` starts Claude Code with the argus-claims plugin, which ships inside the
  binary (it is also in this repository, and `/plugin marketplace add OneDro1d/onedroid-indie` adds it). The plugin
  lists the claims on the page, looks for the evidence for each and for anything that contradicts it, and gives each
  claim a verdict: EVIDENCED, CONTRADICTED or NO EVIDENCE PUBLISHED. It needs `python3` 3.12 or newer and `claude` on
  your PATH; without one, the command says which and stops. Options: `--publisher`, `--run`, `--max`, `--importance`, `--public`,
  `--share-days`, `--max-credits` and `--print` (Claude Code headless).
- Not every claim is checked. A page can list hundreds, and a report with hundreds of links is noise, not signal. The
  plugin now lists all the claims, then a ranker agent gives each one an importance (high, medium or low) and a place in
  one order, by how much a reader of the page would act on it, never by how easy it is to prove or disprove, and before
  any check exists. Only the top ones go on: by default the claims of high importance, at most 25. `--max N` and
  `--importance high|medium|low` change that, and the smaller limit wins (`--max 50` with 12 high claims checks 12;
  `--max 5 --importance medium` checks 5). The full list stays in the run folder (`claims-all.jsonl`) with the ranking
  (`ranking.json`) and the choice (`selection.json`); the report says how many claims were listed, how many chosen and
  how many were left out at each level, and shows each chosen claim's rank, importance and reason.
- Before anything is sent, `onedroid audit <url|file>` prints the most the run can cost and asks for consent with that
  number in the question: the chosen number of claims times (1 credit for the quote check plus the price list's judged-claim
  price), plus 5 credits for the page observation, which the first 50 a day do not cost. For the defaults that is
  300 + 5 credits. No evidence bytes are kept, so the price list's kept-evidence charge does not apply. The report's cost
  line gives quote checks, judged claims, page observations, keeps and shares.
- Then the OneDroid claim witness checks the claims (`onedroid audit witness RUN`, which the plugin's last steps run;
  you can run it again by hand). Each page is compared with its live copy (`match.text`); each claim's words are looked
  for in the page's text (`quote.in-source`, 1 credit, no model; a claim made of fragments joined with `[...]` sends each
  fragment); each EVIDENCED or CONTRADICTED claim is judged against the evidence its verdict cites (`judge.supports`).
  Every record is kept, and a private record also gets a share link (30 days, or `--share-days`). A claim with
  no evidence published is not sent; its line says why. A second run sends nothing that is already answered.
- Then `onedroid audit report RUN` writes `audit-report.md` and `audit-report.html` in the run folder, beside the argus `report.md`: the pages, the totals, and
  for each claim its words, its page and line, its verdict, and the witness's statement, outcome and link.
- The first run asks for your consent in the terminal, and says what is sent and where: the page's text and the claims go
  to the OneDroid claim witness, and claims with their evidence go on through it to AI models. Nothing is sent without it.
- The records are private. `--public` makes them public, and only after you confirm in the terminal that the claim and
  evidence use only public information, or information you are legally allowed to publish. A local file is private
  unless you pass `--public` for it.
- Before it sends anything, `onedroid audit witness` prints what it expects to cost (each quote check 1 credit, each
  judged claim the price list's price, a page check counted as 0 because the free daily allowance is not known here)
  and stops if that is over `--max-credits` (default 300). Keeping or sharing a record may cost credits too; what the
  answers say is added up in the report.
- What a judged claim is judged against: the page a claim is made on is never its own evidence, since the whole page
  holds the claim's own sentence. From that page only the lines the verdict cites are sent, exactly, and never the
  claim's own words; the item is named `<file>.txt#L<first>-L<last> sha256:<the whole saved copy's sha256>`, the same
  bytes `match.text` compared with the live page, so a reader cuts those lines from that file and gets the item's
  sha256. Another saved page goes as the witness's own observation of it (`kind: observation`, the id from
  its `match.text` record). A web page the graders cited that the run did not save gets a `page.live` check first
  (free within the 50 daily observations), and the judgement cites the observation it made: `judge.supports` takes
  no `url` item. The report lists those pages under "Cited pages". A local file audit fetches no page.
- A rate limit from the witness (HTTP 429) is waited out and the call sent again, with the same idempotency key, so
  the witness answers the first record and never makes a second; at most 5 tries. This applies to every witness call
  Indie makes, the claims check at the end of a turn included.
- The run keeps its own copy of every record: `records/<record id>.json` in the run folder, the signed envelope and, for
  a private record, its disclosure (the private body: the file is 0600, the folder 0700). With it the records can be
  checked (`witness-verify`) with no share link. A rerun fetches a missing copy: the witness replays the same record
  for 0 credits, and its keep and link stand.
- A second `audit witness` run also finishes what a refusal left: an answer that was not kept is sent again (the
  same record comes back) and kept, and a missing share link is made.
- `audit` also takes a local text file (up to 10 MB). Its text is redacted for credentials before it is sent, and it
  has no live page to compare, so there is no `match.text` for it.
- The bundled toolkit gains `corpus export RUN` (one text file per saved page, line for line as the claims number
  them), a `{"file": "<absolute path>"}` source, and `rank next`, `rank accept` and `select`.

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
