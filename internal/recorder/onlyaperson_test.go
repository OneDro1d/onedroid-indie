// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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
		{bash("rm -f ~/.valor/sessions/*.paused"), "OneDroid's own folder (rm)"},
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
