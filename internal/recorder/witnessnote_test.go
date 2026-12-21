// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/witnesson"
)

// gitFolder makes a folder with a .git of plain files: HEAD on branch cur, and the branches in heads.
func gitFolder(t *testing.T, cur string, heads ...string) string {
	t.Helper()
	top := t.TempDir()
	g := filepath.Join(top, ".git")
	os.MkdirAll(filepath.Join(g, "refs", "heads"), 0o755)
	os.WriteFile(filepath.Join(g, "HEAD"), []byte("ref: refs/heads/"+cur+"\n"), 0o644)
	for _, h := range heads {
		os.WriteFile(filepath.Join(g, "refs", "heads", h), []byte("abc\n"), 0o644)
	}
	return top
}

func preCall(t *testing.T, s Store, tool, id, cwd string, input any) []byte {
	t.Helper()
	return answer(t, s, "PreToolUse", map[string]any{"tool_name": tool, "tool_use_id": id, "cwd": cwd, "tool_input": input})
}

func noteOf(t *testing.T, s Store, id string) (Note, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.Dir, "witness-on", sess, id))
	if err != nil {
		return Note{}, false
	}
	var n Note
	if err := json.Unmarshal(b, &n); err != nil {
		t.Fatalf("note %s is not JSON: %v: %s", id, err, b)
	}
	return n, true
}

func TestPreToolUseNotesTheKindOfATurn(t *testing.T) {
	s := store(t)
	cwd := t.TempDir()
	cmd := func(c string) map[string]any { return map[string]any{"command": c} }
	preCall(t, s, "Bash", "toolu_rel", cwd, cmd("gh release create v0.7.0 --notes x"))
	n, ok := noteOf(t, s, "toolu_rel")
	if !ok || n.Kind != string(witnesson.KindRelease) || n.Prefix != "gh release create v0.7.0" || n.ToolUseID != "toolu_rel" || n.Time.IsZero() {
		t.Fatalf("release note: %+v ok=%v", n, ok)
	}
	// the folder is private and the note is mode 0600
	d := filepath.Join(s.Dir, "witness-on", sess)
	if fi, err := os.Stat(d); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 { // no Unix modes on Windows
		t.Fatalf("folder: %v %v", fi, err)
	}
	if fi, err := os.Stat(filepath.Join(d, "toolu_rel")); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("note mode: %v %v", fi, err)
	}
	preCall(t, s, "Bash", "toolu_pr", cwd, cmd("gh pr create --title x"))
	preCall(t, s, "Bash", "toolu_dep", cwd, cmd("kubectl apply -f x.yaml"))
	preCall(t, s, "mcp__x__create_release", "toolu_mcp", cwd, map[string]any{})
	preCall(t, s, "Write", "toolu_doc", cwd, map[string]any{"file_path": filepath.Join(cwd, "docs", "guide.md")})
	for id, kind := range map[string]witnesson.Kind{"toolu_pr": witnesson.KindPR, "toolu_dep": witnesson.KindDeploy,
		"toolu_mcp": witnesson.KindRelease, "toolu_doc": witnesson.KindDoc} {
		if n, ok := noteOf(t, s, id); !ok || n.Kind != string(kind) {
			t.Errorf("%s: %+v ok=%v, want %s", id, n, ok, kind)
		}
	}
	// not a turn that counts: nothing is noted
	preCall(t, s, "Bash", "toolu_ls", cwd, cmd("ls -la"))
	preCall(t, s, "Bash", "toolu_list", cwd, cmd("gh release list"))
	preCall(t, s, "Bash", "toolu_dry", cwd, cmd("npm publish --dry-run"))
	preCall(t, s, "Write", "toolu_notes", cwd, map[string]any{"file_path": filepath.Join(cwd, "NOTES.md")})
	preCall(t, s, "Write", "toolu_go", cwd, map[string]any{"file_path": filepath.Join(cwd, "main.go")})
	preCall(t, s, "Write", "toolu_home", cwd, map[string]any{"file_path": filepath.Join(s.Dir, "x.md")})
	preCall(t, s, "mcp__x__search", "toolu_search", cwd, map[string]any{})
	for _, id := range []string{"toolu_ls", "toolu_list", "toolu_dry", "toolu_notes", "toolu_go", "toolu_home", "toolu_search"} {
		if _, ok := noteOf(t, s, id); ok {
			t.Errorf("%s was noted", id)
		}
	}
	// no usable tool_use_id: no note, and no failure
	preCall(t, s, "Bash", "", cwd, cmd("gh release create v1"))
	preCall(t, s, "Bash", "../../x", cwd, cmd("gh release create v1"))
	if fs, _ := os.ReadDir(d); len(fs) != 5 {
		t.Errorf("%d notes, want 5", len(fs))
	}
}

func TestPushToTheDefaultBranchIsReadFromTheCallsFolder(t *testing.T) {
	s := store(t)
	onMain := gitFolder(t, "main", "main")
	onFeature := gitFolder(t, "feature", "main", "feature")
	push := map[string]any{"command": "git push origin main"}
	preCall(t, s, "Bash", "toolu_a", onMain, push)
	preCall(t, s, "Bash", "toolu_b", onFeature, map[string]any{"command": "git push origin feature"})
	preCall(t, s, "Bash", "toolu_c", onFeature, map[string]any{"command": "git push"})
	preCall(t, s, "Bash", "toolu_d", onMain, map[string]any{"command": "git push"})
	preCall(t, s, "Bash", "toolu_e", t.TempDir(), map[string]any{"command": "git push"}) // no repository
	// the folder comes from the command: cd X && ..., git -C X
	elsewhere := t.TempDir()
	// a folder reaches Bash with forward slashes (C:/x on Windows): a backslash is Bash's escape, never read as a folder
	preCall(t, s, "Bash", "toolu_f", elsewhere, map[string]any{"command": "cd " + filepath.ToSlash(onMain) + " && git push"})
	preCall(t, s, "Bash", "toolu_g", elsewhere, map[string]any{"command": "git -C " + filepath.ToSlash(onMain) + " push origin main"})
	preCall(t, s, "Bash", "toolu_h", onMain, map[string]any{"command": "cd " + filepath.ToSlash(onFeature) + " && git push"})
	want := map[string]bool{"toolu_a": true, "toolu_b": false, "toolu_c": false, "toolu_d": true, "toolu_e": false,
		"toolu_f": true, "toolu_g": true, "toolu_h": false}
	for id, w := range want {
		if n, ok := noteOf(t, s, id); ok != w {
			t.Errorf("%s: noted %v (%+v), want %v", id, ok, n, w)
		}
	}
}

func TestWitnessOnListOfTheHomeChangesWhatIsNoted(t *testing.T) {
	s := store(t)
	cwd := t.TempDir()
	e := witnesson.Extra{
		AddCommands:    []witnesson.Rule{{Match: "make deploy", Kind: witnesson.KindDeploy}},
		RemoveCommands: []string{"gh pr merge"},
		AddExcluded:    []string{"scratch/"},
	}
	if err := SaveWitnessOn(s, e); err != nil {
		t.Fatal(err)
	}
	if got := LoadWitnessOn(s); len(got.AddCommands) != 1 || got.AddCommands[0].Match != "make deploy" || got.AddCommands[0].Kind != witnesson.KindDeploy ||
		len(got.RemoveCommands) != 1 || len(got.AddExcluded) != 1 {
		t.Fatalf("round trip: %+v", got)
	}
	if fi, err := os.Stat(filepath.Join(s.Dir, "witness-on.json")); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("list file: %v %v", fi, err)
	}
	preCall(t, s, "Bash", "toolu_m", cwd, map[string]any{"command": "make deploy ENV=prod"})
	preCall(t, s, "Bash", "toolu_pm", cwd, map[string]any{"command": "gh pr merge 4"})
	preCall(t, s, "Write", "toolu_sx", cwd, map[string]any{"file_path": filepath.Join(cwd, "scratch", "a.md")})
	if _, ok := noteOf(t, s, "toolu_m"); !ok {
		t.Error("an added command was not noted")
	}
	if _, ok := noteOf(t, s, "toolu_pm"); ok {
		t.Error("a removed command was noted")
	}
	if _, ok := noteOf(t, s, "toolu_sx"); ok {
		t.Error("an added exclusion was noted")
	}
	// a missing or broken file is the built-in rules
	os.WriteFile(filepath.Join(s.Dir, "witness-on.json"), []byte("{not json"), 0o600)
	preCall(t, s, "Bash", "toolu_pm2", cwd, map[string]any{"command": "gh pr merge 4"})
	if _, ok := noteOf(t, s, "toolu_pm2"); !ok {
		t.Error("a broken list file turned the built-in rules off")
	}
}

func TestWitnessConfigNamesTheClaimsFileAndTheHome(t *testing.T) {
	s := store(t)
	w := t.TempDir()
	c := WitnessConfig(s, "onedroid claims submit onedroid-claims-1.jsonl", w)
	if c.ClaimsFile != filepath.Join(w, "onedroid-claims-1.jsonl") || c.Home != s.Dir {
		t.Fatalf("config: %+v", c)
	}
	if c := WitnessConfig(s, "ls", w); c.ClaimsFile != "" || c.Home != s.Dir {
		t.Fatalf("config: %+v", c)
	}
}

func TestANoteThroughASymlinkIsRefusedAndTheCallGoesOn(t *testing.T) {
	s := store(t)
	os.MkdirAll(s.Dir, 0o700)
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(s.Dir, "witness-on")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	out := preCall(t, s, "Bash", "toolu_s", t.TempDir(), map[string]any{"command": "gh release create v1"})
	if len(out) != 0 {
		t.Fatalf("the tool call was answered: %s", out)
	}
	if fs, _ := os.ReadDir(elsewhere); len(fs) != 0 {
		t.Fatalf("wrote through the symlink: %v", fs)
	}
	if got := TurnKinds(s, sess, time.Time{}); len(got) != 0 {
		t.Fatalf("read through the symlink: %v", got)
	}
}

func TestTurnKindsReadsTheNotesOfOneTurn(t *testing.T) {
	s := store(t)
	cwd := t.TempDir()
	preCall(t, s, "Bash", "toolu_old", cwd, map[string]any{"command": "gh release create v1"})
	time.Sleep(20 * time.Millisecond)
	start := time.Now()
	time.Sleep(20 * time.Millisecond)
	preCall(t, s, "Bash", "toolu_pr", cwd, map[string]any{"command": "gh pr create"})
	time.Sleep(5 * time.Millisecond)
	preCall(t, s, "Bash", "toolu_dep", cwd, map[string]any{"command": "helm upgrade r ./c"})
	got := TurnKinds(s, sess, start)
	if len(got) != 2 || got[0].ToolUseID != "toolu_pr" || got[0].Kind != "pull request" || got[0].Prefix != "gh pr create" ||
		got[1].ToolUseID != "toolu_dep" || got[1].Kind != "deploy" {
		t.Fatalf("since the turn started: %+v", got)
	}
	if all := TurnKinds(s, sess, time.Time{}); len(all) != 3 || all[0].ToolUseID != "toolu_old" {
		t.Fatalf("all: %+v", all)
	}
	// other sessions, bad session ids and a folder that does not exist give nothing
	if got := TurnKinds(s, "99999999-2222-3333-4444-555555555555", start); len(got) != 0 {
		t.Fatalf("another session: %+v", got)
	}
	if got := TurnKinds(s, "../x", start); len(got) != 0 {
		t.Fatalf("a bad session id: %+v", got)
	}
	// junk in the folder is skipped: not JSON, a kind that is not one, a symlink, a folder, too big
	d := filepath.Join(s.Dir, "witness-on", sess)
	os.WriteFile(filepath.Join(d, "toolu_junk"), []byte("{no"), 0o600)
	os.WriteFile(filepath.Join(d, "toolu_kind"), []byte(`{"kind":"nonsense","prefix":"x","time":"2999-01-01T00:00:00Z"}`), 0o600)
	os.WriteFile(filepath.Join(d, "toolu_big"), append([]byte(`{"kind":"release","prefix":"`), make([]byte, 1<<20)...), 0o600)
	os.Mkdir(filepath.Join(d, "toolu_dir"), 0o700)
	os.Symlink(filepath.Join(d, "toolu_pr"), filepath.Join(d, "toolu_link"))
	if got := TurnKinds(s, sess, start); len(got) != 2 {
		t.Fatalf("with junk: %+v", got)
	}
}

func TestSessionEndRemovesTheWitnessNotesAndPermissionDeniedOne(t *testing.T) {
	s := store(t)
	cwd := t.TempDir()
	preCall(t, s, "Bash", "toolu_1", cwd, map[string]any{"command": "gh release create v1"})
	preCall(t, s, "Bash", "toolu_2", cwd, map[string]any{"command": "gh pr create"})
	answer(t, s, "PermissionDenied", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_2", "tool_input": map[string]any{"command": "gh pr create"}})
	if _, ok := noteOf(t, s, "toolu_2"); ok {
		t.Error("a denied call stayed noted")
	}
	if _, ok := noteOf(t, s, "toolu_1"); !ok {
		t.Fatal("the other note is gone")
	}
	answer(t, s, "SessionEnd", map[string]any{"reason": "exit"})
	if _, err := os.Stat(filepath.Join(s.Dir, "witness-on", sess)); !os.IsNotExist(err) {
		t.Fatalf("the session's witness notes are still there: %v", err)
	}
}

func TestARefusedCallIsNotNoted(t *testing.T) {
	s := store(t)
	// a paused session refuses every tool call
	if err := Pause(s, sess, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	out := preCall(t, s, "Bash", "toolu_p", t.TempDir(), map[string]any{"command": "gh release create v1"})
	if len(out) == 0 {
		t.Fatal("the call was not refused")
	}
	if _, ok := noteOf(t, s, "toolu_p"); ok {
		t.Error("a refused call was noted")
	}
}
