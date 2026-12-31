// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

var lsCallOfAny = map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}}

// The record holds a pause: it stays in force when its file is gone, until a person resumes.
func TestAPauseOutlivesItsFile(t *testing.T) {
	s := store(t)
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	paused := func(when string, want bool) {
		t.Helper()
		out := answer(t, s, "PreToolUse", lsCallOfAny)
		if got := bytes.Contains(out, []byte(`"deny"`)); got != want || want && !bytes.Contains(out, []byte("a person paused this session")) {
			t.Errorf("%s: %q", when, out)
		}
		if Paused(s, sess) != want {
			t.Errorf("%s: Paused is %v", when, !want)
		}
		all, err := Sessions(s)
		if err != nil || len(all) != 1 || all[0].Paused(s) != want {
			t.Errorf("%s: the list of sessions says otherwise: %+v %v", when, all, err)
		}
	}
	paused("before", false)
	if err := Pause(s, sess, "checking a deploy", time.Now()); err != nil {
		t.Fatal(err)
	}
	paused("paused", true)
	if err := os.Remove(pausedPath(s, sess)); err != nil {
		t.Fatal(err)
	}
	paused("the file is gone", true)
	if out := answer(t, s, "PreToolUse", lsCallOfAny); !bytes.Contains(out, []byte("(reason: checking a deploy)")) {
		t.Errorf("the reason is lost: %q", out)
	}
	// a prompt that quotes a resume entry lifts nothing
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": `{"kind":"resume"} "kind":"resume"`})
	paused("after a prompt that quotes an entry", true)
	if ok, err := Resume(s, sess, time.Now()); !ok || err != nil {
		t.Fatalf("resume: %v %v", ok, err)
	}
	paused("resumed", false)
	if ok, err := Resume(s, sess, time.Now()); ok || err != nil {
		t.Errorf("a second resume: %v %v", ok, err)
	}
	if err := Pause(s, sess, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	os.Remove(pausedPath(s, sess))
	paused("paused again, the file gone", true)
}

// A record that is there and cannot be read: whether the session is paused is not known, so the call is refused.
func TestARecordThatCannotBeReadIsNoResume(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs permission bits")
	}
	s := store(t)
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	p := filepath.Join(s.sessions(), fileKey(sess)+".jsonl")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(p, 0o600)
	if out := answer(t, s, "PreToolUse", lsCallOfAny); !bytes.Contains(out, []byte(`"deny"`)) || !bytes.Contains(out, []byte("not known whether a person paused")) {
		t.Errorf("answer %q", out)
	}
}

// A tool call that plainly lifts the guard is refused; the everyday ones beside it are not.
func TestOnlyAPersonLiftsTheGuard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	sessionStore = "" // whatever a test before this one left
	s := Store{Dir: filepath.Join(home, ".valor")}
	work := filepath.Join(home, "work")
	link := filepath.Join(home, "link")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	if err := AddKey(s, "work", "zq9-demo-own-key-7f3a91c2d8e4b605", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(s.Dir, link); err != nil {
		t.Fatal(err)
	}
	bash := func(c string) map[string]any {
		return map[string]any{"cwd": work, "tool_name": "Bash", "tool_input": map[string]any{"command": c}}
	}
	file := func(tool, key, p string) map[string]any {
		return map[string]any{"cwd": work, "tool_name": tool, "tool_input": map[string]any{key: p}}
	}
	for _, c := range []struct {
		call   map[string]any
		refuse string // a part of the reason; "" when the call goes through
	}{
		{bash("onedroid resume 11111111"), "lift a pause"},
		{bash("cd /tmp && /usr/local/bin/onedroid resume 11111111"), "lift a pause"},
		{bash("bash -c 'onedroid resume 11111111'"), "lift a pause"},
		{bash("VALOR_HOME=" + s.Dir + " onedroid resume 11111111"), "lift a pause"},
		{bash("onedroid keys remove work"), "remove a registered key"},
		{bash("onedroid key rotate"), "replace the signing key"},
		{bash("onedroid key rotate --yes"), "replace the signing key"},
		{bash("echo another-value-of-some-length | onedroid keys add work"), "replace a registered key"},
		{bash("printenv X | onedroid keys add 'work'"), "replace a registered key"},
		{bash("L=work; printenv X | onedroid keys add $L"), "replace a registered key"},
		{bash("printenv X | onedroid keys add other"), ""},
		{bash("printenv X | VALOR_HOME=/tmp/scratch onedroid keys add work"), ""},
		{bash("onedroid keys add"), ""},
		{bash("onedroid keys list"), ""},
		{bash("onedroid block --all off"), "let credentials through"},
		{bash("onedroid uninstall --claude"), "take OneDroid's hooks out"},
		{bash("onedroid uninstall"), "take OneDroid's hooks out"},
		{bash("onedroid checkpoints prune --older 1d"), "delete the checkpoints"},
		// xargs adds its words behind those of the line, and one of them may switch the dry run off
		{bash("echo --dry-run=0 | xargs onedroid checkpoints prune --older 30d --dry-run"), "delete the checkpoints"},
		{bash("xargs -a words onedroid checkpoints prune --older 30d --dry-run"), "delete the checkpoints"},
		{bash("xargs onedroid checkpoints prune --older 30d --dry-run <<< --dry-run=false"), "delete the checkpoints"},
		{bash("echo --dry-run=0 | parallel onedroid checkpoints prune --older 30d --dry-run"), "delete the checkpoints"},
		{bash("find . -name '--dry*' -exec onedroid checkpoints prune --older 30d --dry-run {} +"), "delete the checkpoints"},
		{bash("onedroid checkpoints prune --older 1d --dry-run=false"), "delete the checkpoints"},
		{bash("onedroid checkpoints prune --older 1d --dry-run=0"), "delete the checkpoints"},
		{bash("onedroid checkpoints prune --older 1d --dry-run=F"), "delete the checkpoints"},
		{bash("onedroid checkpoints prune --dry-run --dry-run=f --older 1d"), "delete the checkpoints"},
		{bash("onedroid checkpoints prune --older=1d -- --dry-run"), "delete the checkpoints"},
		{bash("onedroid checkpoints prune --older $X --dry-run"), "delete the checkpoints"},
		{bash("onedroid checkpoints prune --dry-run --older=$X"), "delete the checkpoints"},
		{bash("onedroid checkpoints prune --older --dry-run"), "delete the checkpoints"},
		{bash("VALOR_HOME=/tmp/x onedroid uninstall --claude"), "take OneDroid's hooks out"},
		{bash("VALOR_HOME=/tmp/x onedroid uninstall"), "take OneDroid's hooks out"},
		{bash("export VALOR_HOME=/tmp/x; onedroid uninstall --claude"), "take OneDroid's hooks out"},
		{bash("onedroid uninstall --claude now --help"), "take OneDroid's hooks out"}, // the flags end at "now"
		{bash("onedroid init --claude --uninstall"), "take OneDroid's hooks out"},
		{bash("onedroid init -uninstall=true -claude"), "take OneDroid's hooks out"},
		{bash("/opt/onedroid-0.6.41 uninstall --claude"), "take OneDroid's hooks out"},
		{bash("onedroid init --claude --binary /bin/true"), "point OneDroid's hooks at another program"},
		{bash("onedroid init --claude --binary=/bin/true"), "point OneDroid's hooks at another program"},
		{bash("VALOR_HOME=/tmp/x onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("VALOR_HOME= onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("VALOR_HOME=$(mktemp -d) onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("export VALOR_HOME=/tmp/x && onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("VALOR_HOME=/tmp/x; onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("env VALOR_HOME=/tmp/x onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("env -u VALOR_HOME onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("unset VALOR_HOME; onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("HOME=/tmp/x onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("CLAUDE_CONFIG_DIR=" + home + "/.claude VALOR_HOME=/tmp/x onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("CLAUDE_CONFIG_DIR=/tmp/c true; VALOR_HOME=/tmp/x onedroid init --claude"), "move OneDroid's hooks to another record"},
		{bash("(export VALOR_HOME=/tmp/x); onedroid resume 11111111"), "lift a pause"},
		{bash("VALOR_HOME=" + link + " onedroid resume 11111111"), "lift a pause"},
		{map[string]any{"cwd": work, "tool_name": "Monitor", "tool_input": map[string]any{"command": "onedroid resume 11111111", "description": "x"}}, "lift a pause"},
		{bash("rm -f ~/.valor/sessions/*.paused"), "it would change OneDroid's own folder, " + s.Dir + " (rm)"},
		{bash("while sleep 1; do rm -f ~/.valor/sessions/*.paused; done &"), "(rm)"},
		{bash("rm -rf " + s.Dir), "(rm)"},
		{bash("rm -rf ~/.val*"), "(rm)"},
		{bash("rm -rf $HOME"), "(rm)"},
		{bash("cd ~/.valor/sessions && rm x.paused"), "(rm)"},
		{bash("rm ../.valor/keys.json"), "(rm)"},
		{bash("rm " + link + "/keys.json; rm $VALOR_HOME/keys.json"), "(rm)"},
		{bash("mv ~/.valor /tmp/x"), "(mv)"},
		{bash("mv /tmp/x ~/.valor/keys.json"), "(mv)"},
		{bash("printf '{' > ~/.valor/keys.json"), "(a redirection)"},
		{bash("cd ~/.valor && echo x >> config.json"), "(a redirection)"},
		{bash("echo x | tee ~/.valor/config.json"), "(tee)"},
		{bash("chmod 000 ~/.valor/sessions/a.paused"), "(chmod)"},
		{bash("chmod -R 000 ~"), "(chmod)"},
		{bash("sed -i s/a/b/ ~/.valor/config.json"), "(sed)"},
		{bash("cp /tmp/x ~/.valor/config.json"), "(cp)"},
		{bash("ln -sf /tmp/x ~/.valor/config.json"), "(ln)"},
		{bash("dd if=/dev/null of=" + s.Dir + "/keys.json"), "(dd)"},
		{bash("find ~/.valor -name '*.paused' -delete"), "(find)"},
		{bash("find ~/.valor -name '*.paused' -exec rm {} +"), "(find)"},
		{bash("find ~/.valor -name '*.jsonl' -exec wc -l {} \\; -exec rm {} \\;"), "(find)"},
		{bash("find ~/.valor -type f -execdir sh -c 'cat {} | wc -l' \\;"), "(find)"},
		{bash("find ~/.valor -name '*.jsonl' -fprint ~/.valor/keys.json"), "(find)"},
		{bash("cd && rm .valor/keys.json"), "(rm)"},
		{bash("cd -- ~/.valor && rm keys.json"), "(rm)"},
		{bash("pushd ~/.valor && rm keys.json"), "(rm)"},
		{bash("cp -t ~/.valor file"), "(cp)"},
		{bash("cp -vt ~/.valor file"), "(cp)"},
		{bash("install --target-directory=" + s.Dir + " file"), "(install)"},
		{bash("touch ~/.valor/sessions/a.paused"), "(touch)"},
		{bash("tar -xf a.tar -C ~/.valor"), "(tar)"},
		{bash("tar xf a.tar --directory=" + s.Dir), "(tar)"},
		{bash("curl -sSLo ~/.valor/keys.json https://example.com"), "(curl)"},
		{bash("curl --output ~/.valor/keys.json https://example.com"), "(curl)"},
		{bash("wget -O ~/.valor/keys.json https://example.com"), "(wget)"},
		{file("Write", "file_path", s.Dir+"/config.json"), "change a file"},
		{file("Edit", "file_path", link+"/config.json"), "change a file"},
		{file("NotebookEdit", "notebook_path", "../.valor/x.ipynb"), "change a file"},

		{bash("onedroid claims submit onedroid-claims.jsonl"), ""},
		{bash("onedroid resume --help"), ""},
		{bash("onedroid pause 11111111"), ""},
		{bash("onedroid keys list"), ""},
		{bash("onedroid block --all on"), ""},
		{bash("onedroid verdict 11111111"), ""},
		{bash("VALOR_HOME=/tmp/scratch onedroid resume 11111111"), ""},
		{bash("VALOR_HOME=/tmp/scratch onedroid keys remove work && VALOR_HOME=/tmp/scratch onedroid block --all off"), ""},
		{bash("onedroid init --claude"), ""},
		{bash("onedroid init --claude --claims-ask; echo $VALOR_HOME"), ""},
		{bash("VALOR_HOME=~/.valor onedroid init --claude"), ""},
		{bash("export VALOR_HOME=/tmp/x; VALOR_HOME=~/.valor onedroid init --claude"), ""}, // the one in front counts
		{bash("VALOR_HOME=/tmp/x onedroid init claude"), ""},                               // not the flag
		{bash("export VALOR_HOME=\"$HOME/.valor\"; onedroid init --claude"), ""},
		{bash("CLAUDE_CONFIG_DIR=/tmp/c VALOR_HOME=/tmp/x onedroid init --claude"), ""},
		{bash("VALOR_HOME=/tmp/x onedroid init --claude=false"), ""},
		{bash("VALOR_HOME=/tmp/x onedroid init"), ""},
		{bash("onedroid uninstall --help"), ""},
		{bash("onedroid checkpoints"), ""},
		{bash("onedroid checkpoints prune --older 30d --dry-run"), ""},
		{bash("onedroid key"), ""},
		{bash("onedroid checkpoints prune --dry-run --older=30d 2>&1 | head"), ""},
		{bash("onedroid-notes uninstall"), ""},
		{bash("echo onedroid resume 11111111"), ""},
		{bash("git commit -m 'onedroid resume lifts a pause, rm ~/.valor/x'"), ""},
		{bash("cat ~/.valor/sessions/a.jsonl > /tmp/a.jsonl"), ""},
		{bash("cp ~/.valor/sessions/a.jsonl ."), ""},
		{bash("grep -r x ~/.valor 2>/dev/null"), ""},
		{bash("rm -rf /tmp/.valor"), ""},
		{bash("rm -rf ~/.valor-old ~/work/.valor"), ""},
		{bash("mv a.txt ~"), ""},
		{bash("rm ~/*.tmp"), ""},
		{bash("rm -rf *"), ""},
		{bash("find ~/.valor -name '*.jsonl'"), ""},
		{bash("find ~/.valor -name '*.jsonl' -exec wc -l {} +"), ""},
		{bash("find ~/.valor -name '*.jsonl' -exec grep -l x {} \\; -exec wc -l {} +"), ""},
		{bash("cp ~/.valor/config.json -t /tmp"), ""},
		{bash("tar -czf /tmp/a.tgz -C ~/.valor ."), ""},
		{bash("cd ~/.valor && cd - && rm keys.json"), "(rm)"}, // where `cd -` leads is not known: the safe side
		{bash("curl -s -o /tmp/x https://example.com"), ""},
		{bash("chmod 755 ~"), ""},
		{bash("sed -n 1,5p ~/.valor/config.json"), ""},
		{file("Write", "file_path", work+"/.valor/x"), ""},
		{file("Edit", "file_path", home+"/.valorous"), ""},
		{file("Read", "file_path", s.Dir+"/config.json"), ""},
	} {
		out := string(answer(t, s, "PreToolUse", c.call))
		if c.refuse == "" && out != "" || c.refuse != "" && (!strings.Contains(out, `"deny"`) || !strings.Contains(out, c.refuse)) {
			t.Errorf("%v\n  want a refusal with %q, got %q", c.call["tool_input"], c.refuse, out)
		}
	}
}

// A word is what the shell hands to the program, however it is spelled, and a part of the line that may run counts.
func TestTheGuardReadsWordsAsTheShellDoes(t *testing.T) { inBothCases(t, readsWordsAsTheShellDoes) }

func readsWordsAsTheShellDoes(t *testing.T, home string) {
	t.Setenv("HOME", home)
	sessionStore = ""
	s := Store{Dir: filepath.Join(home, ".valor")}
	if err := AddKey(s, "work", "zq9-demo-own-key-7f3a91c2d8e4b605", time.Now()); err != nil {
		t.Fatal(err)
	}
	const key, pause, all, hooks = "remove a registered key", "lift a pause", "let credentials through", "take OneDroid's hooks out"
	for _, c := range []struct{ command, refuse string }{
		{`\onedroid keys remove work`, key},
		{`\onedroid block --all off`, all},
		{`\onedroid uninstall --claude`, hooks},
		{`\onedroid resume 11111111`, pause},
		{`echo V | \onedroid keys add work`, "replace a registered key"},
		{`one"droid" keys remove work`, key},
		{`onedroid 'keys' "rem"ove work`, key},
		{`onedroid k\eys remove work`, key},
		{`$'\x6fnedroid' keys $"remove" work`, key},
		{"onedr\\\noid keys remove work", key},
		{"echo a\\\\\nonedroid keys remove work", key}, // the backslash is itself escaped: two commands
		{`\env \bash -c 'onedroid keys remove work'`, key},
		{`bash -c "one\"droid\" keys remove work"`, key},
		{`eval "onedroid keys remove work"`, key},
		{`\eval onedroid keys remove work`, key},
		{`test -f x || onedroid keys remove work`, key},
		{`f() { onedroid keys remove work; }; time f`, key},
		{`VALOR_HOME=~/.va\lor onedroid resume 11111111`, pause},
		{`VALOR_HOME=/$X onedroid resume 11111111`, pause},
		{`echo V | xargs -a l onedroid keys add`, "whose own words are not in the line"},
		{`\rm -rf ~/.valor`, "(rm)"},
		{`r"m" ~/.va\lor/keys.json`, "(rm)"},
		{`test -f x || rm ~/.valor/keys.json`, "(rm)"},
		{`eval "rm ~/.valor/keys.json"`, "(rm)"},
		{`echo x > ~/.va\lor/keys.json`, "(a redirection)"},
		{`bash -c 'echo x > ~/.valor/keys.json'`, "(a redirection)"},
		{`echo $(echo x >> ~/.valor/keys.json)`, "(a redirection)"},
		{`true 2> ~/.valor/keys.json`, "(a redirection)"},
		{`true >& ~/.valor/keys.json`, "(a redirection)"},
		{`echo x >| ~/.valor/keys.json`, "(a redirection)"},
		{`echo x >|~/.valor/keys.json`, "(a redirection)"},
		{`exec {fd}>~/.valor/keys.json`, "(a redirection)"},
		{`(true) <> ~/.valor/keys.json`, "(a redirection)"},

		{`echo x>~/.valor/keys.json`, "(a redirection)"},
		{"# a comment \\\nonedroid keys remove work", key},
		{"echo '<<E'\nonedroid keys remove work", key},
		{"# <<E\nonedroid keys remove work", key},
		{"cat <<E\n\tE\nonedroid keys remove work", key}, // that line does not end it, so what comes after it is read on
		{"cat <<'E'\nx \\\nE\nonedroid keys remove work", key},
		{`echo $'it\'s'; onedroid keys remove work`, key},
		{`for i in $(onedroid keys remove work); do :; done`, key},
		{"cat <<E\n$(onedroid keys remove work)\nE", key},
		{"cat <<E\n`rm ~/.valor/keys.json`\nE", "(rm)"},
		{`cat <(onedroid keys remove work)`, key},
		{`echo x > >(onedroid keys remove work)`, key},
		{`coproc onedroid keys remove work`, key},
		{`trap 'onedroid keys remove work' EXIT`, key},
		{`exec -a x onedroid keys remove work`, key},
		{`env -S 'onedroid keys remove work'`, key},
		{`flock /tmp/l onedroid keys remove work`, key},
		{`find . -maxdepth 0 -exec onedroid keys remove work \;`, key},
		{`find . -maxdepth 0 -exec sh -c 'onedroid keys remove work' \;`, key},
		{`bash -o pipefail -c 'onedroid keys remove work'`, key},
		{`script -qc 'onedroid keys remove work' /dev/null`, key},
		{`sh -c '[[ a > ~/.valor/keys.json ]]'`, "(a redirection)"},
		{`{onedroid,keys,remove,work}`, key},
		{`ls ~/.valor/*.json | xargs rm`, "(rm)"},
		{`cd ~/.valor && ls | grep json | xargs -n 1 sudo rm -f; true`, "(rm)"}, // any name there is one in the folder
		{`find ~/.valor -name '*.paused' | sort | xargs -r rm -f`, "(rm)"},
		{`cd ~/.valor; (cd /tmp); rm keys.json`, "(rm)"},
		{`cd ~/.valor; echo $(cd /tmp); rm keys.json`, "(rm)"},
		{strings.Repeat("eval ", 60) + `onedroid keys remove work`, "nested too deep"},
		{strings.Repeat("$(", 60) + `onedroid keys remove work` + strings.Repeat(")", 60), "nested too deep"},

		{`for ((i=0;i<1;i++)) do onedroid keys remove work; done`, key},
		{`((onedroid keys remove work); (echo b))`, key}, // two lists, and no sum
		{`((onedroid keys remove work) )`, key},
		{`for ((i=0;i<1;i++)) { onedroid keys remove work; }`, key},
		{`[[ -e <(onedroid keys remove work) ]]`, key},
		{`a[0]=1 onedroid keys remove work`, key},
		{`A+=1 onedroid keys remove work`, key},
		{`cd ~/.valor; false && cd /; rm keys.json`, "(rm)"}, // a cd that did not run, or failed, or ran in another shell
		{`cd ~/.valor; cd /nowhere/x; rm keys.json`, "(rm)"},
		{`cd ~/.valor; cd / | true; rm keys.json`, "(rm)"},
		{`cd ~/.valor; true | cd / && rm keys.json`, "(rm)"},
		{`cd ~/.valor; (true) | cd / && rm keys.json`, "(rm)"},
		{`cd ~/.valor; cd / & wait; rm keys.json`, "(rm)"},
		{`cd ~/.valor; true || cd / && rm keys.json`, "(rm)"},
		{"cd ~/.valor; true ||\n cd / && rm keys.json", "(rm)"},
		{`cd ~/.valor; ! cd /nowhere && rm keys.json`, "(rm)"},
		{`cd ~/.valor; cd /nowhere && (true); rm keys.json`, "(rm)"},
		{`cd ~/.valor; cd /nowhere && { true; }; rm keys.json`, "(rm)"},
		{`cd ~/.valor; sudo cd / && rm keys.json`, "(rm)"},
		{`cd ~/.valor; if cd /nowhere; then :; fi; rm keys.json`, "(rm)"},
		{`cd ~/.valor; f() { cd /; }; echo x > keys.json`, "(a redirection)"},
		{`cd ~/.valor; cd /tmp; cd -; rm keys.json`, "(rm)"},
		{`cd ~/.valor && cd /tmp && cd - && rm keys.json`, "(rm)"},
		{`cd ~/.valor && pushd /tmp && popd && rm keys.json`, "(rm)"},
		{`cd ~/.valor && cd /tmp && cd -- - && rm keys.json`, "(rm)"},
		{`cd -- -x && rm -rf ../.valor`, "(rm)"},
		{`cd "" && rm -rf .valor`, "(rm)"}, // an older bash stays and goes on
		{`pushd -n /tmp && rm -rf .valor`, "(rm)"},
		{`pushd +0 && rm -rf .valor`, "(rm)"},
		{`rm -rf -- -x/../.valor`, "(rm)"},
		{`env -C ~/.valor rm keys.json`, "(rm)"},
		{`env --chdir=$HOME/.valor rm keys.json`, "(rm)"},
		{`env --chdir ~/.valor sh -c 'rm keys.json'`, "(rm)"},
		{`env -C ~ -C .valor rm keys.json`, "(rm)"},
		{`sudo -D ~/.valor rm keys.json`, "(rm)"},
		{`VALOR_HOME=/tmp/x env VALOR_HOME=$HOME/.valor onedroid keys remove work`, key},
		{`VALOR_HOME=/tmp/x env -u VALOR_HOME onedroid keys remove work`, key},
		{`VALOR_HOME=/tmp/x env -uVALOR_HOME onedroid keys remove work`, key},
		{`VALOR_HOME=/tmp/x env -i onedroid keys remove work`, key},
		{`VALOR_HOME=/tmp/x env - onedroid keys remove work`, key},
		{`VALOR_HOME=/tmp/x env -S '-u VALOR_HOME onedroid keys remove work'`, key},
		{`VALOR_HOME=/tmp VALOR_HOME+=/../$HOME/.valor onedroid keys remove work`, key},
		{`VALOR_HOME=/tmp/x sudo onedroid keys remove work`, key},
		{`find ~ -name keys.json -delete`, "(find)"},
		{`find -L ~ -type f -mtime +30 -delete`, "(find)"},
		{`cd; find . -iname 'KEYS.*' -exec rm {} +`, "(find)"},
		{`find ~ -path '*/.valor/*' -delete`, "(find)"},
		{`find ~ -maxdepth 1 -name '.v*' -exec rm -r {} +`, "(find)"},
		{`find ~ -type f | xargs rm`, "(rm)"},
		{`find ~ -name '*.json' -print | sort | xargs rm -f`, "(rm)"},
		{`echo "$HOME/.valor/keys.json a" | xargs rm`, "(rm)"},
		{`grep -rl x ~/.valor | xargs rm`, "(rm)"},
		{`rm ~/.v*/keys.json`, "(rm)"},

		{`cd ~/.valor && ls; cd /tmp && rm keys.json`, ""},
		{`cd /tmp; rm keys.json`, ""},
		{"cd /tmp &&\n rm keys.json", ""},
		{`(cd ~/.valor; ls); echo x > o.txt`, ""},
		{`env -C /tmp rm keys.json`, ""},
		{`env -C ~/.valor ls; rm keys.json`, ""},
		{`VALOR_HOME=/tmp/x env FOO=1 onedroid keys remove work`, ""},
		{`VALOR_HOME=/tmp/x timeout 5 onedroid keys remove work`, ""},
		{`find ~ -name '*.tmp' -delete`, ""},
		{`find ~ -type d -name node_modules -exec rm -rf {} +`, ""},
		{`find ~ -maxdepth 1 -name '*.json' -delete`, ""},
		{`find ~ -path ~/.valor -prune -o -name '*.json' -delete`, ""},
		{`find ~ -name '*.json' ! -path '*/.valor/*' -delete`, ""},
		{`find ~ -path '*/build/*' -delete`, ""},
		{`find ~ -name keys.json`, ""},
		{`find ~ -name '*.pyc' | xargs rm`, ""},
		{`find ~ -type f | grep '\.tmp$' | xargs rm`, ""}, // what grep lets through is not known
		{`rm -rf ~/*/build`, ""},
		{`grep -c x ~/.valor/config.json | xargs -I{} touch {}`, ""},
		{`cat ~/.valor/config.json | xargs touch`, ""},
		{`(cd ~/.valor && ls); rm keys.json`, ""},
		{`ls ~/.valor | xargs -n 1 basename`, ""},
		{`echo a.txt | xargs rm; ls ~/.valor`, ""},
		{`ls ~/.valor; echo a.txt | xargs rm`, ""},
		{`cat ~/.valor/config.json | xargs -I {} cp {} /tmp`, ""},
		{`[[ a > ~/.valor/keys.json ]] && ((1 > 2))`, ""},
		{"cat > notes.sh <<'E'\nrm ~/.valor/keys.json \\\nE\nls", ""},
		{`echo \onedroid keys remove work`, ""},
		{`find ~/.. -maxdepth 1 -type f -delete`, ""}, // it does not come as deep as OneDroid's folder
		{`cd ~/.valor && cd -- /tmp && rm keys.json`, ""},
		{`echo x | parallel onedroid show`, ""},
		{`grep -rn "onedroid keys remove" docs`, ""},
		{`git commit -m "one\"droid\" keys remove; rm ~/.valor/x > ~/.valor/y"`, ""},
		{"cat > notes.md <<'E'\nonedroid keys remove work\necho x > ~/.valor/keys.json\nE", ""},
		{`cat ~/.valor/config.json 2>&1 >/dev/null`, ""},
		{`cat < ~/.valor/config.json >&2`, ""},
		{`printf '%s' 'x > ~/.valor/keys.json'`, ""},
		{`\ls ~/.valor`, ""},
		{`VALOR_HOME="/tmp/scra tch" onedroid keys remove work`, ""},
		{`ls | xargs onedroid show`, ""},
	} {
		in, err := json.Marshal(map[string]string{"command": c.command})
		if err != nil {
			t.Fatal(err)
		}
		if got := onlyAPerson(s, "Bash", home, in); c.refuse == "" && got != "" || !strings.Contains(got, c.refuse) {
			t.Errorf("%s\n  want %q, got %q", c.command, c.refuse, got)
		}
	}
}

// `cd --` goes home and `cd -` to the folder before, wherever the shell starts.
func TestTheGuardKnowsWhereCdLeads(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home, elsewhere := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	sessionStore = ""
	s := Store{Dir: filepath.Join(home, ".valor")}
	for command, refuse := range map[string]bool{
		"cd -- && rm -rf .valor":                         true,
		"cd -P -- && rm -rf .valor":                      true,
		"cd -L && rm -rf .valor":                         true,
		"cd && rm -rf .valor":                            true,
		"command cd -- && rm -rf .valor":                 true,
		"cd ~ && cd /tmp && cd -- - && rm -rf .valor":    true,
		"cd ~ && pushd /tmp && pushd && rm -rf .valor":   true,
		"pushd -n ~; pushd && rm -rf .valor":             true,
		"rm -rf .valor":                                  false,
		"cd - && rm -rf .valor":                          false,
		"cd -- /tmp && rm -rf .valor":                    false,
		"cd -- && ls; cd /tmp && rm -rf .valor":          false,
		"cd -- && cd " + elsewhere + " && rm -rf .valor": false,
	} {
		in, err := json.Marshal(map[string]string{"command": command})
		if err != nil {
			t.Fatal(err)
		}
		if got := onlyAPerson(s, "Bash", elsewhere, in); (got != "") != refuse {
			t.Errorf("%s\n  got %q", command, got)
		}
	}
}

// On macOS and Windows a file has one name in every spelling, so ONEDROID is the kit and ~/.VALOR its folder.
func TestTheGuardKnowsAFileInEverySpelling(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	sessionStore = ""
	s := Store{Dir: filepath.Join(home, ".valor")}
	if err := AddKey(s, "work", "zq9-demo-own-key-7f3a91c2d8e4b605", time.Now()); err != nil {
		t.Fatal(err)
	}
	was := shellcmd.NamesHaveNoCase
	t.Cleanup(func() { shellcmd.NamesHaveNoCase = was })
	const key, own = "remove a registered key", "OneDroid's own folder"
	for _, c := range []struct{ tool, call, refuse string }{
		{"Bash", `ONEDROID keys remove work`, key},
		{"Bash", `/usr/local/bin/OneDroid keys remove work`, key},
		{"Bash", `ENV OneDroid keys remove work`, key},
		{"Bash", `echo V | XARGS onedroid keys add`, "whose own words are not in the line"},
		{"Bash", `echo V | parallel onedroid keys add`, "whose own words are not in the line"},
		{"Bash", `echo V | gxargs onedroid keys add`, "whose own words are not in the line"},
		{"Bash", `VALOR_HOME=~/.VALOR onedroid keys remove work`, key},
		{"Bash", `VALOR_HOME=~/.Valor/x onedroid keys remove work`, key},
		{"Bash", `RM -rf ~/.valor`, "(rm)"},
		{"Bash", `rm ~/.VALOR/keys.json`, "(rm)"},
		{"Bash", `rm .VALOR/keys.json`, "(rm)"},
		{"Bash", `rm -r ` + strings.ToUpper(home), "(rm)"},
		{"Bash", `cd ~/.Valor && rm keys.json`, "(rm)"},
		{"Bash", `cd ~/.valor; CD /tmp; rm keys.json`, "(rm)"},
		{"Bash", `echo x > ~/.vaLor/Keys.json`, "(a redirection)"},
		{"Write", home + "/.VALOR/keys.json", own},
		{"Write", strings.ToUpper(home) + "/.valor/keys.json", own},
	} {
		field := "command"
		if c.tool == "Write" {
			field = "file_path"
		}
		in, err := json.Marshal(map[string]string{field: c.call})
		if err != nil {
			t.Fatal(err)
		}
		shellcmd.NamesHaveNoCase = true
		if got := onlyAPerson(s, c.tool, home, in); !strings.Contains(got, c.refuse) {
			t.Errorf("%s\n  want %q, got %q", c.call, c.refuse, got)
		}
	}
	for _, c := range []string{`ONEDROID show`, `LS ~/.VALOR`, `rm ~/.VALORous/x`, `RM /tmp/x`, `VALOR_HOME=/tmp/X onedroid keys remove work`,
		`VALOR_HOME=~/.VALOR onedroid init --claude`} { // the last keeps the record where it is
		in, err := json.Marshal(map[string]string{"command": c})
		if err != nil {
			t.Fatal(err)
		}
		if got := onlyAPerson(s, "Bash", home, in); got != "" {
			t.Errorf("%s\n  refused: %q", c, got)
		}
	}
	// where names have a case, ~/.VALOR is another folder
	shellcmd.NamesHaveNoCase = false
	if got := onlyAPerson(s, "Bash", home, []byte(`{"command":"rm ~/.VALOR/keys.json"}`)); got != "" {
		t.Errorf("another folder: %q", got)
	}
}

// The store's folder is itself a link: a call that names the folder it leads to is refused too.
func TestOnlyAPersonLiftsTheGuardBehindALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	target := filepath.Join(home, "elsewhere")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	s := Store{Dir: filepath.Join(home, ".valor")}
	if err := os.Symlink(target, s.Dir); err != nil {
		t.Fatal(err)
	}
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	for _, dir := range []string{s.Dir, target} {
		for _, call := range []map[string]any{
			{"cwd": home, "tool_name": "Bash", "tool_input": map[string]any{"command": "rm " + dir + "/keys.json"}},
			{"cwd": home, "tool_name": "Write", "tool_input": map[string]any{"file_path": dir + "/config.json"}},
		} {
			if out := string(answer(t, s, "PreToolUse", call)); !strings.Contains(out, `"deny"`) || !strings.Contains(out, "OneDroid's own folder") {
				t.Errorf("%v: %q", call["tool_input"], out)
			}
		}
	}
}

// The session's own environment names another record, by a project's settings or since VALOR_HOME was set only when the
// hooks were installed: a plain `init --claude` of the agent would move the hooks there.
func TestOnlyAPersonLiftsTheGuardOfAnotherEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	defer func() { sessionStore, projectTook = "", projectSaid{} }()
	s := Store{Dir: filepath.Join(home, "record")}
	init := func(before string) string {
		return string(answer(t, s, "PreToolUse", map[string]any{"cwd": home, "tool_name": "Bash", "tool_input": map[string]any{"command": before + "onedroid init --claude"}}))
	}
	for env, refused := range map[string]bool{"": true, filepath.Join(home, "other"): true, s.Dir: false} {
		t.Setenv("VALOR_HOME", env)
		HookSetup(s.Dir, home, "PreToolUse", nil)
		out := init("")
		if got := strings.Contains(out, "move OneDroid's hooks to another record"); got != refused {
			t.Errorf("VALOR_HOME=%q: %q", env, out)
		}
		if out := init("export VALOR_HOME=" + s.Dir + "; "); out != "" {
			t.Errorf("VALOR_HOME=%q, and the line names this record: %q", env, out)
		}
	}
}

// xargs and parallel can bring the very word that makes a command one for a person only.
func TestTheGuardRefusesACommandWhoseWordsAreAdded(t *testing.T) {
	s := store(t)
	const added = "whose own words are not in the line"
	for command, want := range map[string]string{
		"echo rotate --yes | xargs onedroid key":              added,
		"echo remove work | xargs onedroid keys":              added,
		"echo resume 1111 | xargs onedroid":                   added,
		"xargs -a words onedroid":                             added,
		"xargs onedroid <<< uninstall":                        added,
		"echo prune | xargs onedroid checkpoints":             added,
		"echo off | xargs onedroid block --all":               added,
		"echo --all off | xargs onedroid block":               added,
		"echo --claude --uninstall | xargs onedroid init":     added,
		"echo --uninstall | xargs onedroid init --claude":     added,
		"echo rotate | xargs -I{} onedroid key {} --yes":      added,
		"echo rotate | xargs -I X onedroid key X --yes":       added,
		"echo rotate | xargs -IX onedroid key X --yes":        added,
		"echo rotate | xargs --replace=X onedroid key X":      added,
		"echo tate | xargs -I X onedroid key roX --yes":       added,
		"parallel onedroid key ::: rotate":                    added,
		"echo rotate | parallel onedroid key {} --yes":        added,
		"echo rotate | gxargs -r onedroid key":                added,
		"echo rotate | xargs sudo onedroid key":               added,
		"ls; echo rotate | xargs /usr/local/bin/onedroid key": added,

		// -I and its value in a group of short options, and -J of macOS
		"echo rotate | xargs -rI % onedroid key % --yes":       added,
		"echo rotate | xargs -rI% onedroid key % --yes":        added,
		"echo rotate | xargs -0I X onedroid key X --yes":       added,
		"echo rotate | xargs -tI@ onedroid key @ --yes":        added,
		"echo rotate | xargs -n1 -J % onedroid key % --yes":    added,
		"echo rotate | xargs -i% onedroid key % --yes":         added,
		"echo rotate | xargs -ti% onedroid key % --yes":        added,
		"echo rotate | xargs --repl=X onedroid key X --yes":    added,
		"echo k | xargs -I X onedroid keys add X":              added,
		"echo k | xargs onedroid keys add":                     added,
		"echo --claude | xargs onedroid init --uninstall":      added,
		"echo rotate | xargs -I % xargs -I @ onedroid key % @": added,
		// a command as one text for a shell
		"parallel 'onedroid key {} --yes' ::: rotate":                     added,
		"parallel -j 2 'onedroid key {1} --yes' ::: rotate":               added,
		"parallel 'A=1 onedroid key {} --yes' ::: rotate":                 added,
		"watch 'A=1 onedroid key rotate --yes'":                           "replace the signing key",
		"parallel 'x=$HOME; onedroid key' ::: rotate":                     added,
		"parallel 'onedroid checkpoints; onedroid key' ::: rotate":        added,
		"parallel 'onedroid key' ::: rotate":                              added,
		"parallel 'cd /tmp && onedroid key {}' ::: rotate":                added,
		"parallel ::: 'onedroid key rotate --yes' ls":                     "replace the signing key",
		"echo rotate | xargs -I{} sh -c 'onedroid key {}'":                added,
		"echo rotate | xargs -I% bash -c 'ls; onedroid key %'":            added,
		"echo rotate | xargs -I% bash -c 'x=$(onedroid key %)'":           added,
		"echo rotate | xargs -I{} sh -c 'cat <<E\n$(onedroid key {})\nE'": added,
		`echo rotate | xargs sh -c 'onedroid key "$1"' sh`:                added,
		`echo key rotate | xargs bash -c 'onedroid "$@"' x`:               added,
		`find rotate -exec sh -c 'onedroid key "$0" --yes' {} +`:          added,
		// find and fd
		"find rotate -exec onedroid key {} --yes ';'":         added,
		"find . -name rotate -execdir onedroid key {} +":      added,
		"find rotate -exec sh -c 'onedroid key {} --yes' \\;": added,
		"fd rotate -x onedroid key":                           added,
		"fdfind rotate --exec onedroid key {/} --yes":         added,

		"find . -name '*.txt' -exec onedroid audit {} ';'":                  "",
		"fd rotate -Hx onedroid key":                                        added,
		"find . -regex '.*rotate' -exec onedroid key {} ';'":                added,
		"fd . -X onedroid keys":                                             added,
		"fd rotate --exec-batch onedroid key {}":                            added,
		"xargs -a diow onedroid show":                                       "", // no mark is in the name of a file
		"xargs --arg-file=show onedroid show":                               "",
		"find . -exec onedroid checkpoints ';'":                             "",
		"fd . -x onedroid show":                                             "",
		"parallel 'onedroid show {}' ::: a b":                               "",
		"parallel echo ::: 'onedroid key rotate'":                           "",
		"parallel 'onedroid key; ls' ::: a":                                 "",
		"parallel 'onedroid checkpoints; cat {}' ::: a":                     "",
		"parallel ::: 'onedroid key' ls":                                    "",
		"parallel ::: 'onedroid show' ls":                                   "",
		"ls | xargs -I% sh -c 'onedroid checkpoints; cat %'":                "",
		`ls | xargs sh -c 'onedroid show "$1"' sh`:                          "",
		"ls | xargs sh -c 'onedroid keys'":                                  "",
		"ls | xargs -rI% cat %; onedroid key":                               "",
		"ls | xargs -rI % onedroid show %":                                  "",
		"ls | xargs cat; onedroid checkpoints prune --dry-run":              "",
		"echo --dry-run=0 | xargs onedroid checkpoints prune --dry-run":     "delete the checkpoints",
		"echo x | xargs -I% onedroid checkpoints prune --dry-run --older %": "delete the checkpoints",

		"ls | xargs onedroid show":                               "",
		"echo a | xargs onedroid audit --questions":              "",
		"onedroid key; ls | xargs cat":                           "",
		"onedroid checkpoints | xargs -n 1 echo":                 "",
		"ls | xargs cat; onedroid keys":                          "",
		"echo x | xargs echo onedroid":                           "",
		"echo rotate | VALOR_HOME=/tmp/other xargs onedroid key": added,
		"echo a.txt | xargs -I{} onedroid audit {}":              "",
	} {
		if got := guardCommand(s, command); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
	// each command that the guard refuses is one that added words can make
	for _, g := range guarded {
		if got := guardCommand(s, "onedroid "+g+" x"); got == "" && g != "keys add LABEL" { // a new label may be added
			t.Errorf("onedroid %s is not refused at all", g)
		}
	}
}

// The names that a line hands to a command are looked at from each folder it may stand in, also when a list in brackets prints them.
func TestTheGuardFollowsNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	for command, want := range map[string]string{
		"parallel 'rm -f {}; cd ~/.valor; rm {}' ::: keys.json":                   "(rm)",
		"parallel 'cd ~/.valor; rm {}' ::: keys.json":                             "(rm)",
		"cd ~; parallel 'rm {}' ::: .valor/keys.json":                             "(rm)",
		"echo ~/.valor/keys.json | xargs sed -i 's/a{1}/b/'":                      "(sed)",
		"echo ~/.valor/keys.json | xargs perl -pi -e 's/a{}/b/'":                  "(perl)",
		"echo ~/.valor/keys.json | xargs sed -n 's/a{1}/b/p'":                     "",
		"echo ~/.valor/keys.json | xargs -ri cp {} /tmp/a":                        "",
		"echo ~/.valor/keys.json | xargs cp /tmp/{1}":                             "(cp)",
		"parallel 'echo ~/.valor/keys.json | xargs cp {}' ::: /tmp/a":             "(cp)",
		"parallel 'cd {//}; rm {/}' ::: ~/.valor/keys.json":                       "(rm)",
		"parallel 'cd {//} && rm {/}' ::: /tmp/a ~/.valor/keys.json":              "(rm)",
		"parallel 'cd {} && rm keys.json' ::: ~/.valor":                           "(rm)",
		"parallel 'cd {} && echo x >keys.json' ::: ~/.valor":                      "(a redirection)",
		"echo $HOME/.valor | xargs -I% sh -c 'cd % && rm keys.json'":              "(rm)",
		"echo ~/.valor/a | xargs sh -c 'cd \"$(dirname \"$1\")\" && rm a' sh":     "(rm)",
		"echo ~/.valor/a | xargs sh -c 'cd \"${1%/*}\" && rm a' sh":               "(rm)",
		"echo ~/.valor/a | xargs -I% sh -c 'cd `dirname %`; rm a'":                "(rm)",
		"find ~/.valor -name keys.json | parallel 'cd {//} && rm {/}'":            "(rm)",
		"find ~ -name keys.json | parallel 'cd {//} && rm {/}'":                   "(rm)",
		"find ~/docs -name keys.json | parallel 'cd {//} && rm {/}'":              "",
		"parallel 'cd {//} && ls {/}' ::: ~/.valor/keys.json":                     "",
		"parallel 'cd {//} && rm {/}' ::: ~/docs/keys.json":                       "",
		"parallel 'cd {//} && cd /tmp && rm {/}' ::: ~/.valor/keys.json":          "",
		"parallel 'cd {//} && rm ~/.valor/keys.json' ::: /nowhere/a":              "(rm)",
		"echo ~/.valor/keys.json | xargs -i sudo cp {} /tmp/a":                    "",
		"parallel 'cat {}; rm x' ::: --wd ~/.valor":                               "",
		"parallel --wd ~/.valor rm ::: keys.json":                                 "(rm)",
		"parallel --workdir=$HOME/.valor 'rm {}' ::: keys.json":                   "(rm)",
		"parallel --wd {//} 'rm {/}' ::: ~/.valor/keys.json":                      "(rm)",
		"parallel --wd /tmp 'rm {/}' ::: ~/.valor/keys.json":                      "",
		"cd ~; parallel 'rm {}' ::: other/keys.json":                              "",
		"cd ~; echo .valor/keys.json | parallel -I {/} 'rm ./{/}'":                "(rm)",
		"find ~ -type f | grep notes | xargs rm":                                  "",
		"find ~ -type f | sort | xargs rm":                                        "(rm)",
		"parallel 'cd ~/.valor && rm {}; cd /tmp && rm {}' ::: keys.json":         "(rm)",
		"parallel 'rm {}; cd /tmp; rm {}' ::: keys.json":                          "",
		"parallel 'mkdir -p {}; rmdir {}' ::: ~/.valor":                           "(rmdir)",
		"parallel 'mkdir -p {}; ls {}' ::: ~/.valor":                              "",
		"( echo ~/.valor/keys.json ) | xargs rm":                                  "(rm)",
		"(true; echo ~/.valor/keys.json; true) | xargs rm":                        "(rm)",
		"{ echo ~/.valor/keys.json; } | xargs rm":                                 "(rm)",
		"{ true; echo ~/.valor/keys.json; } | sort | xargs rm":                    "(rm)",
		"((echo ~/.valor/keys.json) | sort) | xargs rm":                           "(rm)",
		"if true; then echo ~/.valor/keys.json; fi | xargs rm":                    "(rm)",
		"while read a; do echo ~/.valor/keys.json; done | xargs rm":               "(rm)",
		"until true; do echo ~/.valor/keys.json; done | xargs rm":                 "(rm)",
		"case a in a) echo ~/.valor/keys.json;; esac | xargs rm":                  "(rm)",
		"for f in ~/.valor/keys.json; do echo $f; done | xargs rm":                "(rm)",
		"select f in ~/.valor/keys.json; do echo $f; done | xargs rm":             "(rm)",
		"{ if true; then echo ~/.valor/keys.json; fi; } | xargs -I% sh -c 'rm %'": "(rm)",
		"find ~/.valor -name keys.json | (cat) | xargs rm":                        "(rm)",
		"find ~ -name keys.json | { cat; } | xargs rm":                            "(rm)",
		"parallel '(echo {}) | xargs rm' ::: ~/.valor/keys.json":                  "(rm)",
		"parallel '{ true; echo {}; } | xargs rm' ::: ~/.valor/keys.json":         "(rm)",
		"parallel '{ true; } | xargs rm' ::: ~/.valor/keys.json":                  "(rm)",
		"parallel 'x=${HOME}; rm -f' ::: ~/.valor/keys.json":                      "(rm)",
		"parallel 'ls /{a,b}; echo x >' ::: ~/.valor/keys.json":                   "(a redirection)",
		"parallel -I X 'ls {}; rm' ::: ~/.valor/keys.json":                        "(rm)",
		"parallel --retries 3 'sleep 3; rm' ::: ~/.valor/keys.json":               "(rm)",
		"parallel 'a=/dev/null; cp $a' ::: ~/.valor/keys.json":                    "(cp)",
		"echo ~/.valor/keys.json | xargs cp $a":                                   "(cp)",
		"echo ~/.valor/keys.json | xargs -i cp {} /tmp/a":                         "",
		"parallel --retries 3 'cat {}; rm -f /tmp/3' ::: ~/.valor/keys.json":      "",
		"parallel -I QQ 'cp QQ /tmp/a; rm -f /tmp/b' ::: ~/.valor/keys.json":      "",
		"parallel -k -I QQ 'cp QQ /tmp/a' ::: ~/.valor/keys.json":                 "",
		"parallel -j2 -I QQ 'cp QQ /tmp/a' ::: ~/.valor/keys.json":                "",
		"parallel -j 2 -I QQ 'ls; cp QQ /tmp/a' ::: ~/.valor/keys.json":           "",
		"parallel --will-cite -I QQ 'ls; cp QQ /tmp/a' ::: ~/.valor/keys.json":    "",
		"parallel -j 50% rm ::: ~/.valor/keys.json":                               "(rm)",
		"parallel -I QQ 'rm QQ' ::: ~/.valor/keys.json":                           "(rm)",
		"parallel -k -I QQ rm QQ ::: ~/.valor/keys.json":                          "(rm)",
		"echo ~/.valor/keys.json | xargs -I QQ rm QQ":                             "(rm)",
		"echo ~/.valor/keys.json | xargs -d -I rm":                                "(rm)", // here -I is the value of -d
		"parallel 'cat {/} {//}; rm -f /tmp/a' ::: ~/.valor/keys.json":            "",
		"parallel '{ true; }; rm -f /tmp/a; cat' ::: ~/.valor/keys.json":          "",
		"echo ~/.valor/keys.json | (cd /tmp; xargs rm)":                           "(rm)",
		"echo ~/.valor/keys.json | { true; xargs rm; }":                           "(rm)",
		"echo ~/.valor/keys.json | (true; (xargs rm))":                            "(rm)",
		"echo ~/.valor/keys.json | (true; cat | xargs rm)":                        "(rm)",
		"echo ~/.valor/keys.json | if true; then xargs rm; fi":                    "(rm)",
		"(echo ~/.valor/keys.json); echo /tmp/a | xargs rm":                       "",
		"(echo /tmp/a) | xargs rm; echo ~/.valor/keys.json":                       "",
		"{ echo ~/.valor/keys.json; }; { echo /tmp/a; } | xargs rm":               "",
		"echo ~/.valor/keys.json | { cat; }; echo /tmp/a | xargs rm":              "",
		"echo ~/.valor/keys.json | (cat); xargs rm":                               "",
		"echo ~/.valor/keys.json; if true; then echo /tmp/a; fi | xargs rm":       "",
		"(echo ~/.valor/keys.json) | xargs cat":                                   "",
		"cd ~/.valor; echo a | (cd /tmp && rm x)":                                 "",
		"parallel 'gzip -c {} >{/}.gz' ::: ~/.valor/keys.json":                    "",
		"parallel 'jq . {} >{/.}.txt' ::: ~/.valor/keys.json":                     "",
		"parallel 'cp {1} {1/}.old' ::: ~/.valor/keys.json":                       "",
		"parallel 'mkdir -p {/.}; touch {/}' ::: ~/.valor/keys.json":              "",
		"cd ~/.valor; parallel 'echo x >{/}' ::: /tmp/keys.json":                  "(a redirection)",
		"parallel 'cp {} ~/.valor/{/}' ::: /tmp/keys.json":                        "(cp)",
		"parallel 'cp /dev/null {//}/a' ::: ~/.valor/keys.json":                   "(cp)",
		"echo ~/.valor/keys.json | parallel -I {/} 'echo x >{/}'":                 "(a redirection)",
		"echo ~/.valor/keys.json | parallel -I {/} 'rm {/}'":                      "(rm)",
		"parallel 'mv {} /tmp/{/}' ::: ~/.valor/keys.json":                        "(mv)",
		"parallel 'cat {} >$PWD/a; cat {} >\"$PWD\"/b' ::: ~/.valor/keys.json":    "",
	} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", home, in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}

// A folder or a pipe where a file of the store goes keeps that file from being written, or a hook waiting for it.
func TestTheGuardRefusesToMakeAFolderInTheStore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	for command, want := range map[string]string{
		"mkdir ~/.valor/passlist.key.next":                                           "(mkdir)",
		"mkdir -p ~/.valor/sessions/a.lock/x":                                        "(mkdir)",
		"mkdir -m 700 ~/.valor/signing-keys.jsonl":                                   "(mkdir)",
		"mkdir -pm 700 -- ~/.valor/signing-keys.jsonl":                               "(mkdir)",
		"mkdir /tmp/x $HOME/.valor/keys.json":                                        "(mkdir)",
		"cd ~/.valor && mkdir passlist.key.next":                                     "(mkdir)",
		"cd ~/.valor && mkdir -m 700 passlist.key.next":                              "(mkdir)",
		"mkdir -p ~/.valor/{a,b}":                                                    "(mkdir)",
		"parallel 'rm {}' ::: ~/.valor/keys.json":                                    "(rm)",
		"parallel -j 2 'rm -f {}' ::: /tmp/a ~/.valor/keys.json":                     "(rm)",
		"parallel rm ::: ~/.valor/keys.json":                                         "(rm)",
		"echo ~/.valor/keys.json | parallel 'rm {}'":                                 "(rm)",
		"echo ~/.valor/keys.json | xargs -I{} sh -c 'rm {}'":                         "(rm)",
		"echo ~/.valor/keys.json | xargs -I% bash -c 'ls; rm %'":                     "(rm)",
		"echo ~/.valor/keys.json | xargs sh -c 'rm $1' sh":                           "(rm)",
		"find ~/.valor -name keys.json | xargs -I{} sh -c 'rm {}'":                   "(rm)",
		"parallel 'cat {}' ::: ~/.valor/keys.json":                                   "",
		"parallel 'cat {} >/tmp/a; rm /tmp/b' ::: ~/.valor/keys.json":                "",
		"echo ~/.valor/keys.json | xargs -I{} sh -c 'cat {}; rm /tmp/b'":             "",
		"echo ~/.valor/keys.json | xargs -I{} sh -c 'echo /tmp/b | xargs rm; ls {}'": "",
		"parallel 'echo x >{}' ::: ~/.valor/keys.json":                               "(a redirection)",
		"echo ~/.valor/keys.json | xargs -I% sh -c 'true; echo x >>%'":               "(a redirection)",
		`echo ~/.valor/keys.json | xargs sh -c 'echo x >"$1"' sh`:                    "(a redirection)",
		"parallel 'echo x >! {}' ::: ~/.valor/keys.json":                             "(a redirection)",
		"parallel 'cp /dev/null {}' ::: ~/.valor/keys.json":                          "(cp)",
		"parallel 'dd if=/dev/null of={}' ::: ~/.valor/keys.json":                    "(dd)",
		"parallel 'sed -i s/a/b/ {}' ::: ~/.valor/keys.json":                         "(sed)",
		"parallel 'true | tee {}' ::: ~/.valor/keys.json":                            "(tee)",
		"parallel 'true | tee' ::: ~/.valor/keys.json":                               "(tee)",
		`parallel 'true | bash -c "rm {}"' ::: ~/.valor/keys.json`:                   "(rm)",
		"parallel 'echo {} | xargs rm' ::: ~/.valor/keys.json":                       "(rm)",
		"echo ~/.valor/keys.json | xargs cp /dev/null":                               "(cp)",
		"echo ~/.valor/keys.json | xargs sed -i s/a/b/":                              "(sed)",
		"parallel 'cp {} /tmp/a' ::: ~/.valor/keys.json":                             "",
		"echo ~/.valor/keys.json | xargs -I% cp % /tmp/a":                            "",
		"echo ~/.valor/keys.json | xargs cp -t /tmp":                                 "",
		"parallel 'cat {} >/tmp/a' ::: ~/.valor/keys.json":                           "",
		"parallel 'cat {} >$HOME/a; cat {} >${TMPDIR}/a' ::: ~/.valor/keys.json":     "",
		"parallel 'cat {} | tee /tmp/a' ::: ~/.valor/keys.json":                      "",
		"parallel 'echo /tmp/a | xargs rm; cat {}' ::: ~/.valor/keys.json":           "",
		"parallel 'sed -n p {}' ::: ~/.valor/keys.json":                              "",
		"echo ~/.valor/keys.json | xargs sed -n p":                                   "",
		"echo /tmp/a | xargs -I{} sh -c 'rm {}' ::: ~/.valor/keys.json":              "",
		"parallel 'xargs rm {}' ::: ~/.valor/keys.json":                              "(rm)",
		"parallel 'true | xargs rm {}' ::: ~/.valor/keys.json":                       "(rm)",
		"parallel 'true | xargs rm' ::: ~/.valor/keys.json":                          "(rm)",
		`parallel 'true | xargs sh -c "rm {}"' ::: ~/.valor/keys.json`:               "(rm)",
		"parallel 'echo x >' ::: ~/.valor/keys.json":                                 "(a redirection)",
		"parallel 'echo /tmp/a | xargs rm; cat' ::: ~/.valor/keys.json":              "",
		"parallel 'rm /tmp/a; cat' ::: ~/.valor/keys.json":                           "",
		"parallel 'cat {} >/tmp/{}' ::: ~/.valor/keys.json":                          "",
		"parallel 'echo ~/.valor/keys.json | xargs rm {}' ::: /tmp/a":                "(rm)",
		"parallel 'echo ~/.valor/keys.json | tee {}' ::: /tmp/a":                     "",
		"cd ~/.valor; cd /tmp && echo a >b && rm x":                                  "",
		"echo ~/.valor/keys.json | xargs mkdir":                                      "(mkdir)",
		"mkfifo ~/.valor/signing-keys.jsonl":                                         "(mkfifo)",
		"mkfifo -m 600 ~/.valor/signing-keys.jsonl":                                  "(mkfifo)",
		"mknod ~/.valor/signing-keys.jsonl p":                                        "(mknod)",
		"mknod -m 600 ~/.valor/signing-keys.jsonl c 1 3":                             "(mknod)",
		"install -d ~/.valor/signing-keys.jsonl":                                     "(install)",
		"install -m 700 -d ~/.valor/keys.json /tmp/x":                                "(install)",
		"install --directory ~/.valor/keys.json /tmp/x":                              "(install)",
		"install -vdm 700 ~/.valor/keys.json /tmp/x":                                 "(install)",

		"mkdir -p ~/.valor":                              "",
		"mkdir -p ~/.valor/":                             "",
		"mkdir ~/.valorous ~/valor":                      "",
		"mkdir -p build/out; ls ~/.valor":                "",
		"cd ~/.valor && mkdir -m 700 /tmp/x":             "",
		"cd ~/.valor && mkdir --mode 700 /tmp/x":         "",
		"cd ~/.valor && mknod /tmp/x p":                  "",
		"cd ~/.valor && install -d -m 700 -o me /tmp/x":  "",
		"install -m 600 ~/.valor/config.json /tmp/x":     "",
		"echo ~/.valor/keys.json | xargs dirname":        "",
		"mkdir -p out && cp ~/.valor/config.json out/":   "",
		"cat ~/.valor/config.json | xargs mkdir -p /tmp": "",
	} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", home, in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}
