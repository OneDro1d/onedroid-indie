package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/mark"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/internal/valorline"
)

// valorBin is the valor binary the hooks call, built once for the package's tests.
var valorBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "valor-bin-")
	if err != nil {
		panic(err)
	}
	valorBin = filepath.Join(dir, "onedroid")
	if runtime.GOOS == "windows" {
		valorBin += ".exe"
	}
	out, err := exec.Command("go", "build", "-o", valorBin, "../../cmd/onedroid").CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "go build: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func call(args ...string) (int, string, string) {
	var o, e bytes.Buffer
	code := run(args, strings.NewReader(""), &o, &e)
	return code, o.String(), e.String()
}

func TestVersionAndHelp(t *testing.T) {
	code, out, _ := call("version")
	if code != 0 || !strings.HasPrefix(out, "onedroid 0.1.0-dev") || !strings.Contains(out, "prices of 2026-11-23") {
		t.Errorf("version: %d %q", code, out)
	}
	if code, _, _ := call(); code != 2 {
		t.Error("no command: usage, 2")
	}
	if code, _, e := call("nope"); code != 2 || !strings.Contains(e, "unknown command") {
		t.Error("unknown command")
	}
}

func TestHookAlwaysZero(t *testing.T) {
	// Outside any repository, with missing files, unknown hooks: always 0, nothing printed.
	old, _ := os.Getwd()
	os.Chdir(t.TempDir())
	defer os.Chdir(old)
	for _, args := range [][]string{{"hook"}, {"hook", "prepare-commit-msg", "/no/such/file", "message"}, {"hook", "post-commit"}, {"hook", "post-rewrite", "amend"}, {"hook", "commit-msg"}, {"hook", "nope"}} {
		code, out, _ := call(args...)
		if code != 0 || out != "" {
			t.Errorf("%v: %d %q", args, code, out)
		}
	}
}

// ---------- a world: isolated git config, Claude home, repositories, sessions ----------

type world struct {
	t        *testing.T
	base     string
	projects string
	n        int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	os.MkdirAll(home, 0o755)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(base, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "Dev")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "dev@example.com")
	}
	t.Setenv("VALOR_BUDGET", "")
	t.Setenv("GIT_EDITOR", "true")
	cfg := filepath.Join(base, "claude")
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	projects := filepath.Join(cfg, "projects")
	os.MkdirAll(projects, 0o755)
	os.WriteFile(filepath.Join(base, "gitconfig"), []byte("[init]\n\tdefaultBranch = main\n[core]\n\tautocrlf = false\n[advice]\n\tskippedCherryPicks = false\n"), 0o644)
	return &world{t: t, base: base, projects: projects}
}

func (w *world) git(dir string, args ...string) string {
	w.t.Helper()
	out, err := w.gitErr(dir, args...)
	if err != nil {
		w.t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return out
}

func (w *world) gitErr(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (w *world) valor(dir string, args ...string) string {
	w.t.Helper()
	cmd := exec.Command(valorBin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("valor %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// repo makes a repository with one commit, Valor installed and opted in (the opt-in commit
// made), and answers its folder.
func (w *world) repo(name string) string {
	w.t.Helper()
	dir := filepath.Join(w.base, name)
	os.MkdirAll(dir, 0o755)
	w.git(dir, "init", "-q")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte(name+"\n"), 0o644)
	w.git(dir, "add", ".")
	w.git(dir, "commit", "-q", "-m", "init")
	out := w.valor(dir, "init", "--opt-in", "--binary", valorBin)
	if !strings.Contains(out, "per author") {
		w.t.Errorf("init must say plainly that git log shows spend per author: %s", out)
	}
	w.git(dir, "add", ".github/valor.yml")
	w.git(dir, "commit", "-q", "-m", "opt in to Valor")
	return dir
}

// commit changes a file and commits with -m; it answers the new commit's message.
func (w *world) commit(dir, msg string, extra ...string) string {
	w.t.Helper()
	w.n++
	os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.txt", w.n)), []byte("x\n"), 0o644)
	w.git(dir, "add", ".")
	w.git(dir, append([]string{"commit", "-q", "-m", msg}, extra...)...)
	return w.git(dir, "log", "-1", "--format=%B")
}

func lines(msg string) []valorline.Line { return valorline.Parse(msg) }

func sum(ls []valorline.Line) transcript.Tokens {
	var t transcript.Tokens
	for _, l := range valorline.Dedupe(ls) {
		t.Add(l.Tokens)
	}
	return t
}

// session is a generated Claude Code transcript (nothing in it is real).
type session struct {
	w    *world
	path string
	id   string
	cwd  string
	n    int
}

func (w *world) session(cwd string) *session {
	w.n++
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", w.n)
	p := filepath.Join(w.projects, fmt.Sprintf("proj-%d", w.n), id+".jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	return &session{w: w, path: p, id: id, cwd: cwd}
}

func (s *session) raw(line string) {
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		s.w.t.Fatal(err)
	}
	f.WriteString(line)
	f.Close()
}

func (s *session) prompt(text string) {
	b, _ := json.Marshal(map[string]any{"type": "user", "sessionId": s.id, "cwd": s.cwd, "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"message": map[string]any{"role": "user", "content": text}})
	s.raw(string(b) + "\n")
}

type tool struct {
	name  string
	input map[string]string
}

func edit(path string) tool    { return tool{"Edit", map[string]string{"file_path": path}} }
func read(path string) tool    { return tool{"Read", map[string]string{"file_path": path}} }
func bash(command string) tool { return tool{"Bash", map[string]string{"command": command}} }
func slash(p string) string    { return filepath.ToSlash(p) }
func tok(in, out, cr, cw5, cw1h int64) transcript.Tokens {
	return transcript.Tokens{Input: in, Output: out, CacheRead: cr, CacheWrite5m: cw5, CacheWrite1h: cw1h}
}

// say writes one assistant message with its usage and tool calls.
func (s *session) say(model string, k transcript.Tokens, tools ...tool) {
	s.n++
	content := []any{map[string]any{"type": "text", "text": "placeholder"}}
	for i, tl := range tools {
		content = append(content, map[string]any{"type": "tool_use", "id": fmt.Sprintf("t%d-%d", s.n, i), "name": tl.name, "input": tl.input})
	}
	usage := map[string]any{"input_tokens": k.Input, "output_tokens": k.Output, "cache_read_input_tokens": k.CacheRead,
		"cache_creation_input_tokens": k.CacheWrite5m + k.CacheWrite1h, "cache_creation": map[string]any{"ephemeral_1h_input_tokens": k.CacheWrite1h, "ephemeral_5m_input_tokens": k.CacheWrite5m}}
	b, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": s.id, "cwd": s.cwd, "gitBranch": "main", "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"message": map[string]any{"id": fmt.Sprintf("msg_%s_%d", s.id[len(s.id)-6:], s.n), "model": model, "usage": usage, "content": content}})
	s.raw(string(b) + "\n")
}

func valorDir(t *testing.T, dir string) string {
	d, err := mark.Dir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func statusJSON(w *world, dir string) statusOut {
	w.t.Helper()
	var s statusOut
	if err := json.Unmarshal([]byte(w.valor(dir, "status", "--json")), &s); err != nil {
		w.t.Fatal(err)
	}
	return s
}

const opus = "claude-opus-5-5"

func TestBuildInfoFallback(t *testing.T) {
	bi := &debug.BuildInfo{Main: debug.Module{Version: "v0.2.0"}, Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "390506cabcdef0123"}, {Key: "vcs.time", Value: "2026-10-25T10:00:00Z"}}}
	read := func() (*debug.BuildInfo, bool) { return bi, true }
	if v, c, d := buildInfo("0.1.0-dev", "unknown", "unknown", read); v != "0.2.0" || c != "390506c" || d != "2026-10-25T10:00:00Z" {
		t.Errorf("go install build: %s %s %s", v, c, d)
	}
	if v, c, d := buildInfo("1.0.0", "abc1234", "2026-10-25", read); v != "1.0.0" || c != "abc1234" || d != "2026-10-25" {
		t.Errorf("ldflags must win: %s %s %s", v, c, d)
	}
	// go install …@<commit> from the module proxy: no vcs.* settings, the pseudo-version names the commit.
	for _, pv := range []struct{ mv, c, d string }{
		{"v0.1.0-dev.2.0.20261115141809-737809d73593", "737809d", "2026-11-15T14:18:09Z"}, // vX.Y.Z-pre.0.T-H
		{"v0.0.0-20261115141809-737809d73593", "737809d", "2026-11-15T14:18:09Z"},         // vX.0.0-T-H
		{"v0.2.1-0.20261115141809-737809d73593", "737809d", "2026-11-15T14:18:09Z"},       // vX.Y.Z-0.T-H
		{"v0.1.0-dev.3", "unknown", "unknown"},                                            // a tag names no commit
	} {
		pread := func() (*debug.BuildInfo, bool) { return &debug.BuildInfo{Main: debug.Module{Version: pv.mv}}, true }
		if _, c, d := buildInfo("0.1.0-dev", "unknown", "unknown", pread); c != pv.c || d != pv.d {
			t.Errorf("%s: commit %s built %s, want %s %s", pv.mv, c, d, pv.c, pv.d)
		}
	}
	devel := func() (*debug.BuildInfo, bool) { return &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true }
	if v, _, _ := buildInfo("0.1.0-dev", "unknown", "unknown", devel); v != "0.1.0-dev" {
		t.Errorf("(devel) keeps the default: %s", v)
	}
}
