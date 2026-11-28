// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fuRow = `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`

// fuWrite runs a claims-file Write as Claude Code does (PreToolUse, the file, PostToolUse).
func fuWrite(t *testing.T, dir, id, content string) string {
	t.Helper()
	path := filepath.Join(dir, "onedroid-claims.jsonl")
	in := map[string]any{"file_path": path, "content": content}
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": id, "cwd": dir, "tool_input": in})
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cliHook(t, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": id, "cwd": dir, "tool_input": in,
		"tool_response": map[string]any{"type": "create", "filePath": path}})
	return path
}

func fuSubmitCall(t *testing.T, dir, id, path string) map[string]any {
	t.Helper()
	in := map[string]any{"command": "onedroid claims submit " + path}
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "cwd": dir, "tool_input": in})
	return in
}

func fuRun(t *testing.T, path string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run([]string{"claims", "submit", path}, nil, &out, &errb)
	return code, out.String() + errb.String()
}

// The second check of #25, N1: a submit call the person refused, or that failed, stayed pending, and a later command
// (a script the agent wrote) could complete it. A refused or failed call now hands over nothing.
func TestARefusedOrFailedSubmitCallCannotBeCompletedLater(t *testing.T) {
	for _, event := range []string{"PermissionDenied", "PostToolUseFailure"} {
		t.Run(event, func(t *testing.T) {
			dir, tp := auditSession(t, nil)
			path := fuWrite(t, dir, "w1", fuRow+"\n")
			in := fuSubmitCall(t, dir, "s1", path)
			cliHook(t, event, map[string]any{"tool_name": "Bash", "tool_use_id": "s1", "cwd": dir, "tool_input": in,
				"reason": "user rejected", "error": "killed"})
			if code, got := fuRun(t, path); code == 0 {
				t.Fatalf("a %s submit was completed by a later command: %q", event, got)
			}
			stopWith(t, dir, tp, "Done.")
			if m := lastClaimsLine(t); m["submitted"] == true || recordedBlock(m) != "" {
				t.Errorf("recorded as submitted: %v", m)
			}
		})
	}
	// another call's refusal leaves the submit as it is
	dir, tp := auditSession(t, nil)
	path := fuWrite(t, dir, "w1", fuRow+"\n")
	fuSubmitCall(t, dir, "s1", path)
	cliHook(t, "PermissionDenied", map[string]any{"tool_name": "Bash", "tool_use_id": "other", "cwd": dir,
		"tool_input": map[string]any{"command": "rm -rf /"}, "reason": "no"})
	if code, got := fuRun(t, path); code != 0 {
		t.Fatalf("another call's refusal dropped the submit: %d %q", code, got)
	}
	stopWith(t, dir, tp, "Done.")
	if m := lastClaimsLine(t); recordedBlock(m) != fuRow {
		t.Errorf("block %q, want the row", recordedBlock(m))
	}
}

// N3: a received file whose rows have format problems stayed in the person's folder; the docs say a received file
// is removed.
func TestAReceivedFileWithProblemsIsRemoved(t *testing.T) {
	dir, _ := auditSession(t, nil)
	bad := strings.Replace(fuRow, `"rule"`, `"bogus"`, 1)
	path := fuWrite(t, dir, "w1", bad+"\n")
	fuSubmitCall(t, dir, "s1", path)
	code, got := fuRun(t, path)
	if code != 0 || !strings.Contains(got, "received, 0 valid") {
		t.Fatalf("= %d %q, want received with a problem", code, got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the received file is still there (%v)", err)
	}
}

// N4: "NOT received" always blamed the file. With the session known, the call's age does not matter (the kept call
// is dropped when the turn ends); a store that cannot be written is named as such.
func TestNotReceivedNamesTheRealCause(t *testing.T) {
	t.Run("an old call of a known session", func(t *testing.T) {
		dir, _ := auditSession(t, nil)
		path := fuWrite(t, dir, "w1", fuRow+"\n")
		fuSubmitCall(t, dir, "s1", path)
		old := time.Now().Add(-10 * time.Minute)
		ps, _ := filepath.Glob(filepath.Join(os.Getenv("VALOR_HOME"), "claims", "*.pending"))
		for _, p := range ps {
			os.Chtimes(p, old, old)
		}
		if code, got := fuRun(t, path); code != 0 {
			t.Errorf("a permission prompt of 10 minutes made it NOT received: %q", got)
		}
	})
	t.Run("no Write made the file", func(t *testing.T) {
		dir, _ := auditSession(t, nil)
		path := filepath.Join(dir, "onedroid-claims.jsonl")
		os.WriteFile(path, []byte(fuRow+"\n"), 0o600)
		fuSubmitCall(t, dir, "s1", path)
		code, got := fuRun(t, path)
		if code == 0 || !strings.Contains(got, "no Write") {
			t.Errorf("= %d %q, want NOT received naming no Write", code, got)
		}
	})
	t.Run("the file changed after the Write", func(t *testing.T) {
		dir, _ := auditSession(t, nil)
		path := fuWrite(t, dir, "w1", fuRow+"\n")
		fuSubmitCall(t, dir, "s1", path)
		os.WriteFile(path, []byte(strings.Replace(fuRow, "C-001", "C-009", 1)+"\n"), 0o600)
		code, got := fuRun(t, path)
		if code == 0 || !strings.Contains(got, "changed after") {
			t.Errorf("= %d %q, want NOT received naming the change", code, got)
		}
	})
	t.Run("the store cannot be written", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes anywhere")
		}
		dir, _ := auditSession(t, nil)
		path := fuWrite(t, dir, "w1", fuRow+"\n")
		fuSubmitCall(t, dir, "s1", path)
		cd := filepath.Join(os.Getenv("VALOR_HOME"), "claims")
		os.Chmod(cd, 0o500)
		defer os.Chmod(cd, 0o700)
		code, got := fuRun(t, path)
		if code == 0 || !strings.Contains(got, "cannot write") || strings.Contains(got, "Write the rows to the file again") {
			t.Errorf("= %d %q, want NOT received naming the store, not the file", code, got)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("a file that was not received was removed: %v", err)
		}
	})
}

// N5: the command read the named path and later removed whatever was there. It now reads only a regular file, and
// removes it only when it is still the file it read.
func TestSubmitReadsAndRemovesOnlyTheRegularFileItRead(t *testing.T) {
	dir, _ := auditSession(t, nil)
	target := filepath.Join(t.TempDir(), "onedroid-claims.jsonl")
	os.WriteFile(target, []byte(fuRow+"\n"), 0o600)
	link := filepath.Join(dir, "onedroid-claims.jsonl")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks here")
	}
	fuSubmitCall(t, dir, "s1", link)
	code, got := fuRun(t, link)
	if code == 0 || !strings.Contains(got, "not a regular file") {
		t.Errorf("a symlink = %d %q, want refused as not a regular file", code, got)
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("the link's target was removed: %v", err)
	}
}

// N6: a session killed with no Stop and no SessionEnd left a claims Write's raw content and a pending submit in the
// store. The next session's start removes what any session left there over an hour ago.
func TestSessionStartRemovesStaleClaimsCalls(t *testing.T) {
	dir, _ := auditSession(t, nil)
	path := fuWrite(t, dir, "w1", fuRow+"\n")
	fuSubmitCall(t, dir, "s1", path)
	cd := filepath.Join(os.Getenv("VALOR_HOME"), "claims")
	stale, _ := filepath.Glob(filepath.Join(cd, "*.pending"))
	w, _ := filepath.Glob(filepath.Join(cd, "*.written"))
	ws, _ := filepath.Glob(filepath.Join(cd, "*.written", "*"))
	stale = append(append(stale, w...), ws...)
	if len(stale) < 3 {
		t.Fatalf("setup: kept %v", stale)
	}
	// The session was killed two hours ago: its record had no event since (the check of #28, F1: the sweep goes by the
	// session's silence, not by the leftovers' own times). A claims line of an earlier turn is in the store too, and
	// must stay (F2: this check looked at no file before).
	records, _ := filepath.Glob(filepath.Join(os.Getenv("VALOR_HOME"), "sessions", "*.jsonl"))
	if len(records) == 0 {
		t.Fatalf("setup: no session record")
	}
	line := strings.TrimSuffix(stale[0], ".pending") + ".jsonl"
	os.WriteFile(line, []byte(fuRow+"\n"), 0o600)
	old := time.Now().Add(-2 * time.Hour)
	for _, p := range append(append(append([]string{}, stale...), records...), line) {
		os.Chtimes(p, old, old)
	}
	lines, _ := filepath.Glob(filepath.Join(cd, "*.jsonl"))
	if len(lines) == 0 {
		t.Fatalf("setup: no claims line to keep")
	}
	cliHookAs(t, "bbbbbbbb-1111-2222-3333-444444444444", "SessionStart", map[string]any{"cwd": dir, "source": "startup"})
	for _, p := range stale {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("still there after a new session started: %s", p)
		}
	}
	for _, p := range lines {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a claims line file was removed: %s", p)
		}
	}
	// a fresh one stays
	path = fuWrite(t, dir, "w2", fuRow+"\n")
	fuSubmitCall(t, dir, "s2", path)
	cliHookAs(t, "cccccccc-1111-2222-3333-444444444444", "SessionStart", map[string]any{"cwd": dir, "source": "startup"})
	if ps, _ := filepath.Glob(filepath.Join(cd, "*.pending")); len(ps) == 0 {
		t.Errorf("a fresh pending submit was removed")
	}
}
