// SPDX-License-Identifier: Apache-2.0

package cli

// B15 tests: a fake `semgrep` (a shell script first on PATH) records argv, environment and working directory and prints
// the JSON a test gives it. The real Semgrep is run by hand and by scripts/egress-test.sh.

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The fake puts the scanned folder (its last argument) for @ROOT@. semgrep.touch names a file it changes while it runs.
const fakeSemgrep = `#!/bin/sh
d=$(dirname "$0")
rec=scan; [ "$1" = "--version" ] && rec=version
{ for a in "$@"; do echo "ARG:$a"; done; echo "CWD:$(pwd -P)"; env | sort | sed 's/^/ENV:/'; } > "$d/semgrep.$rec.rec"
echo "a warning on stderr PLANTED-VALUE" >&2
if [ $rec = version ]; then
  if [ -f "$d/semgrep.version" ]; then cat "$d/semgrep.version"; else echo 1.190.0; fi
  exit 0
fi
[ -f "$d/semgrep.touch" ] && echo "# changed" >> "$(cat "$d/semgrep.touch")"
for root in "$@"; do :; done
sed "s|@ROOT@|$root|g" "$d/semgrep.json"
if [ -f "$d/semgrep.exit" ]; then exit "$(cat "$d/semgrep.exit")"; fi
exit 0
`

// oneFinding is a scan of two files with one finding and nothing left out.
const oneFinding = `{"version":"1.190.0","results":[{"check_id":"pw","path":"@ROOT@/a.py","start":{"line":3,"col":1},"end":{"line":4,"col":2},"extra":{"severity":"WARNING"}}],
"errors":[],"paths":{"scanned":["@ROOT@/a.py","@ROOT@/b.py"],"skipped":[]}}`

func fakeScanner(t *testing.T, out string) (tools string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake program is a shell script")
	}
	d := t.TempDir()
	putFile(t, filepath.Join(d, "semgrep"), fakeSemgrep)
	if err := os.Chmod(filepath.Join(d, "semgrep"), 0o755); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(d, "semgrep.json"), out)
	t.Setenv("PATH", d+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return d
}

func putFile(t *testing.T, f, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// realDir is a temporary folder by its real path (macOS's own is behind a link).
func realDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

type scanSetup struct{ tools, home, dir, out, src, rules string }

func newScan(t *testing.T, json string) scanSetup {
	t.Helper()
	s := scanSetup{tools: fakeScanner(t, json), out: t.TempDir(), src: realDir(t), rules: filepath.Join(realDir(t), "r.yaml")}
	s.home, s.dir = witnessSetup(t)
	signedWitness(t, s.dir)
	putFile(t, s.rules, "rules: []\n")
	return s
}

func (s scanSetup) run(t *testing.T, flags ...string) (int, string, string) {
	t.Helper()
	return bundleRun(t, append([]string{"--dir", s.dir, "--out", s.out, "--identity", "dev@example.com"}, flags...)...)
}

// ok runs the scan, wants exit 0, and returns the stdout, the bundle's folder and scan.json.
func (s scanSetup) ok(t *testing.T) (out, folder string, scan map[string]any) {
	t.Helper()
	code, out, errs := s.run(t, "--scan", s.src, "--scan-rules", s.rules)
	if code != 0 {
		t.Fatalf("%d %s\n%s", code, out, errs)
	}
	folder = onlyBundle(t, s.out)
	b, err := os.ReadFile(filepath.Join(folder, "scan.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &scan); err != nil {
		t.Fatal(err)
	}
	return out, folder, scan
}

// refused runs with the flags and wants exit 1, the line, and nothing written.
func (s scanSetup) refused(t *testing.T, want string, flags ...string) string {
	t.Helper()
	code, out, errs := s.run(t, flags...)
	if code != 1 || !strings.Contains(errs, "onedroid claims bundle: "+want+"\n") {
		t.Errorf("code %d, want 1 and %q:\n%s\n%s", code, want, out, errs)
	}
	if left, _ := filepath.Glob(filepath.Join(s.out, "*")); len(left) != 0 {
		t.Errorf("nothing may be written, found %v", left)
	}
	if left, _ := filepath.Glob(filepath.Join(s.home, "scan-*")); len(left) != 0 {
		t.Errorf("the temporary folder is still there: %v", left)
	}
	return errs
}

func TestBundleScanRunsSemgrepWithItsNetworkFeaturesOff(t *testing.T) {
	s := newScan(t, oneFinding)
	for _, kv := range []string{"SEMGREP_RULES=p/python", "SEMGREP_APP_TOKEN=tok", "semgrep_lower=1", "SYFT_X=1", "COSIGN_PASSWORD=pw", "SIGSTORE_ID_TOKEN=t", "KEPT=yes",
		"HTTPS_PROXY=http://proxy.example:1", "http_proxy=http://proxy.example:1", "NO_PROXY=127.0.0.1", "no_proxy=*", "Https_Proxy=http://proxy.example:1", "No_Proxy=*", "FTP_PROXY=kept", "TMPDIR=" + os.TempDir()} {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	out, folder, _ := s.ok(t)

	ver := recLines(t, filepath.Join(s.tools, "semgrep.version.rec"))
	if got := filterPrefix(ver, "ARG:"); !reflect.DeepEqual(got, []string{"--version", "--disable-version-check"}) {
		t.Errorf("version argv %q", got)
	}
	scan := recLines(t, filepath.Join(s.tools, "semgrep.scan.rec"))
	want := []string{"scan", "--config", s.rules, "--metrics", "off", "--disable-version-check", "--disable-nosem",
		"--no-rewrite-rule-ids", "--json", "--verbose", s.src}
	if got := filterPrefix(scan, "ARG:"); !reflect.DeepEqual(got, want) {
		t.Errorf("scan argv %q, want %q", got, want)
	}
	if got := filterPrefix(scan, "CWD:"); !reflect.DeepEqual(got, []string{s.src}) {
		t.Errorf("semgrep ran in %q, want the scanned folder %s", got, s.src)
	}
	for name, rec := range map[string][]string{"version": ver, "scan": scan} {
		env := filterPrefix(rec, "ENV:")
		var own, proxies []string
		for _, kv := range env {
			k, v, _ := strings.Cut(kv, "=")
			switch u := strings.ToUpper(k); {
			case k == "SEMGREP_SETTINGS_FILE" || k == "SEMGREP_LOG_FILE" || k == "TMPDIR":
				own = append(own, k)
				if rel, err := filepath.Rel(s.home, v); err != nil || !strings.HasPrefix(rel, "scan-") {
					t.Errorf("%s: %s is %s, want a temporary folder in Indie's home", name, k, v)
				}
				if _, err := os.Stat(v); !os.IsNotExist(err) {
					t.Errorf("%s: %s is still there", name, v)
				}
			case strings.HasSuffix(u, "_PROXY") && u != "FTP_PROXY":
				proxies = append(proxies, kv)
			case strings.HasPrefix(u, "SEMGREP_"), strings.HasPrefix(u, "SYFT_"), strings.HasPrefix(u, "COSIGN_"), strings.HasPrefix(u, "SIGSTORE_"):
				t.Errorf("%s: semgrep got %s", name, k)
			}
		}
		sort.Strings(proxies)
		const nowhere = "_PROXY=http://127.0.0.1:9"
		if want := []string{"ALL" + nowhere, "HTTPS" + nowhere, "HTTP" + nowhere, "all_proxy=http://127.0.0.1:9", "http_proxy=http://127.0.0.1:9",
			"https_proxy=http://127.0.0.1:9"}; !reflect.DeepEqual(proxies, want) {
			t.Errorf("%s: the proxies are %q, want %q", name, proxies, want)
		}
		if len(own) != 3 || !hasLine(env, "KEPT=yes") || !hasLine(env, "FTP_PROXY=kept") {
			t.Errorf("%s: Indie's own variables %v, or the user's KEPT is gone", name, own)
		}
	}

	// scan.json: exactly these fields, in the manifest with its sha256
	b, _ := os.ReadFile(filepath.Join(folder, "scan.json"))
	wantJSON := map[string]any{"scanner": "semgrep", "version": "1.190.0", "rules_sha256": sha256Hex([]byte("rules: []\n")),
		"findings":    []any{map[string]any{"rule": "pw", "severity": "WARNING", "path": "a.py", "start_line": 3.0, "end_line": 4.0}},
		"not_scanned": []any{}, "read_in_part": []any{}, "timeouts": []any{}, "other_warnings": []any{}}
	var got map[string]any
	json.Unmarshal(b, &got)
	if !reflect.DeepEqual(got, wantJSON) {
		t.Errorf("scan.json %s\nwant %v", b, wantJSON)
	}
	var m struct {
		Files map[string]string `json:"files"`
	}
	mb, _ := os.ReadFile(filepath.Join(folder, "manifest.json"))
	json.Unmarshal(mb, &m)
	if m.Files["scan.json"] != sha256Hex(b) {
		t.Errorf("the manifest names scan.json with %q, want %s", m.Files["scan.json"], sha256Hex(b))
	}

	line := "scan: scan.json (Semgrep 1.190.0, rules sha256 " + sha256Hex([]byte("rules: []\n")) + ", 1 findings in 1 files)\n"
	if !strings.Contains(out, "  "+line) {
		t.Errorf("no %q in:\n%s", line, out)
	}

	// the footer of that turn, and the egress listing
	files, _ := filepath.Glob(filepath.Join(s.home, "bundles", "*.json"))
	if len(files) != 1 {
		t.Fatalf("bundles records %v", files)
	}
	var rec bundleExtrasRecord
	rb, _ := os.ReadFile(files[0])
	json.Unmarshal(rb, &rec)
	al, _ := json.Marshal(turnAudit{Session: rec.Session, Seq: rec.Seq, Lines: []auditLine{{Mark: "🟢", ID: "C-001", Text: "hello", Source: "block"}}})
	putFile(t, auditFile(recorder.Store{Dir: s.home}, rec.Session, ".jsonl"), string(al)+"\n")
	var fo, fe, eo, ee bytes.Buffer
	if c := run([]string{"claims", "footer", "--session", rec.Session}, nil, &fo, &fe); c != 0 || !strings.Contains(fo.String(), "- "+line) {
		t.Errorf("footer %d %s lacks %q:\n%s", c, fe.String(), line, fo.String())
	}
	if strings.Contains(fo.String(), s.src) || strings.Contains(fo.String(), "Verify the signature") {
		t.Errorf("the footer names a path of this machine, or a signature there is not:\n%s", fo.String())
	}
	if c := run([]string{"egress"}, nil, &eo, &ee); c != 0 || !strings.Contains(eo.String(), "claims bundle  ran semgrep (no network features)") ||
		!strings.Contains(eo.String(), "The kit opened no connections.") {
		t.Errorf("egress %d %s\n%s", c, ee.String(), eo.String())
	}
}

// A changed scan.json fails the format's checker (run when ONEDROID_CHECK_PY names it).
func TestBundleScanChangedAfterwardsFailsTheChecker(t *testing.T) {
	_, folder, _ := newScan(t, oneFinding).ok(t)
	checkPy(t, folder, 0)
	putFile(t, filepath.Join(folder, "scan.json"), "{}")
	checkPy(t, folder, 1)
}

// Every free-text field, and every field Indie does not know, stays out of the bundle; so does the folder's own path.
func TestBundleScanCopiesNoTextOfTheSource(t *testing.T) {
	const v = "PLANTED-VALUE"
	s := newScan(t, `{"version":"`+v+`","new_field":"`+v+`","skipped_rules":["`+v+`"],
"results":[{"check_id":"pw","path":"@ROOT@/a.py","start":{"line":1},"end":{"line":1},"new":"`+v+`","extra":{"severity":"`+v+`","message":"`+v+`","lines":"`+v+`",
 "metavars":{"$V":{"abstract_content":"`+v+`"}},"metadata":{"x":"`+v+`"},"fingerprint":"`+v+`","new":"`+v+`"}}],
"errors":[{"level":"warn","type":"`+v+`","code":3,"path":"@ROOT@/a.py","message":"`+v+`","long_msg":"`+v+`","spans":[{"file":"`+v+`"}]},
 {"level":"warn","type":["PartialParsing",[{"path":"`+v+`"}]],"path":"@ROOT@/b.py","message":"`+v+`"},
 {"level":"warn","type":{"`+v+`":1},"message":"`+v+`"}],
"paths":{"scanned":["@ROOT@/a.py","@ROOT@/b.py"],"skipped":[{"path":"@ROOT@/c.py","reason":"it holds `+v+`","details":"`+v+`"}]}}`)
	out, folder, scan := s.ok(t)
	filepath.Walk(folder, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		b, _ := os.ReadFile(p)
		for _, bad := range []string{v, s.src, filepath.Dir(s.rules)} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s holds %q:\n%s", p, bad, b)
			}
		}
		return nil
	})
	if strings.Contains(out, v) {
		t.Errorf("the output holds the planted value:\n%s", out)
	}
	if got := scan["not_scanned"]; !reflect.DeepEqual(got, []any{map[string]any{"path": "c.py", "reason": "other"}}) {
		t.Errorf("a reason that is not one word is written as %v", got)
	}
	if got := len(scan["other_warnings"].([]any)); got != 2 {
		t.Errorf("%d other warnings, want 2", got)
	}
}

// One file can be in scanned, skipped and errors at once; each path goes into one list.
func TestBundleScanPutsEachPathInItsList(t *testing.T) {
	s := newScan(t, `{"results":[
 {"check_id":"z","path":"@ROOT@/src/s.py","start":{"line":9},"end":{"line":9},"extra":{"severity":"ERROR"}},
 {"check_id":"b","path":"@ROOT@/a.py","start":{"line":2},"end":{"line":2},"extra":{"severity":"INFO"}},
 {"check_id":"a","path":"@ROOT@/a.py","start":{"line":2},"end":{"line":2},"extra":{"severity":"INFO"}}],
"errors":[
 {"level":"warn","type":["PartialParsing",[]],"path":"@ROOT@/half.py"},
 {"level":"warn","type":"Timeout","path":"@ROOT@/slow.py","rule_id":"r1"},
 {"level":"warn","type":"Timeout","path":"@ROOT@/slow.py","rule_id":"r2"},
 {"level":"warn","type":"Timeout","path":"@ROOT@/both.py","rule_id":"r1"},
 {"level":"warn","type":["PartialParsing",[]],"path":"@ROOT@/both.py"},
 {"level":"info","type":"Something new","path":"@ROOT@/a.py"},
 {"level":"warn","type":"Something new","path":"/elsewhere/x"},
 {"level":"warn","type":"Something new"}],
"paths":{"scanned":["@ROOT@/a.py","@ROOT@/src/s.py","@ROOT@/half.py","@ROOT@/slow.py","@ROOT@/both.py","@ROOT@/quiet.py"],
"skipped":[{"path":"@ROOT@/half.py","reason":"analysis_failed_parser_or_internal_error"},{"path":"@ROOT@/slow.py","reason":"analysis_failed_parser_or_internal_error"},
 {"path":"@ROOT@/both.py","reason":"analysis_failed_parser_or_internal_error"},{"path":"@ROOT@/quiet.py","reason":"analysis_failed_parser_or_internal_error"},
 {"path":"@ROOT@/node_modules/m","reason":"semgrepignore_patterns_match"},{"path":"@ROOT@/node_modules/m","reason":"semgrepignore_patterns_match"},
 {"path":"@ROOT@/big.py","reason":"exceeded_size_limit"},{"path":"@ROOT@/tests/t.py","reason":"semgrepignore_patterns_match"},
 {"path":"/tmp/tmp1.json","reason":"analysis_failed_parser_or_internal_error"},{"path":"@ROOT@-other/x.py","reason":"exceeded_size_limit"}]}}`)
	out, _, scan := s.ok(t)
	obj := func(kv ...string) map[string]any {
		m := map[string]any{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	for k, want := range map[string][]any{
		"not_scanned": {obj("path", "big.py", "reason", "exceeded_size_limit"), obj("path", "node_modules/m", "reason", "semgrepignore_patterns_match"),
			obj("path", "tests/t.py", "reason", "semgrepignore_patterns_match")},
		"read_in_part":   {"both.py", "half.py", "quiet.py"},
		"timeouts":       {obj("path", "both.py", "rule", "r1"), obj("path", "slow.py", "rule", "r1"), obj("path", "slow.py", "rule", "r2")},
		"other_warnings": {obj(), obj(), obj("path", "a.py")},
	} {
		if !reflect.DeepEqual(scan[k], any(want)) {
			t.Errorf("%s is %v, want %v", k, scan[k], want)
		}
	}
	var order []string
	for _, f := range scan["findings"].([]any) {
		order = append(order, f.(map[string]any)["rule"].(string))
	}
	if strings.Join(order, "") != "abz" {
		t.Errorf("the findings are in the order %v", order)
	}
	want := ", 3 findings in 2 files; 3 paths not scanned: 1 exceeded_size_limit, 2 semgrepignore_patterns_match; 3 files read only in part; " +
		"3 times a rule ran out of time on a file; 3 other warnings)\n"
	if !strings.Contains(out, want) {
		t.Errorf("no %q in:\n%s", want, out)
	}
	for _, bad := range []string{"clean", "passed", "secure"} {
		if strings.Contains(strings.ToLower(out), bad) {
			t.Errorf("the output says %q:\n%s", bad, out)
		}
	}
}

// A warning about a file that is in neither list is not lost.
func TestBundleScanKeepsAWarningOnAFileInNoList(t *testing.T) {
	s := newScan(t, `{"results":[],"errors":[{"level":"warn","type":"Timeout","path":"@ROOT@/x.py","rule_id":"r"},
 {"level":"warn","type":["PartialParsing",[]],"path":"@ROOT@/y.py"}],"paths":{"scanned":["@ROOT@/a.py"],"skipped":[]}}`)
	out, _, scan := s.ok(t)
	want := []any{map[string]any{"path": "x.py"}, map[string]any{"path": "y.py"}}
	if !reflect.DeepEqual(scan["other_warnings"], any(want)) || !strings.Contains(out, ", 0 findings in 0 files; 2 other warnings)") {
		t.Errorf("%v\n%s", scan["other_warnings"], out)
	}
}

func TestBundleScanRefusals(t *testing.T) {
	good := func(s scanSetup) []string { return []string{"--scan", s.src, "--scan-rules", s.rules} }
	errorEntry := strings.Replace(oneFinding, `"errors":[]`, `"errors":[{"level":"error","type":"Rule parse error","message":"PLANTED-VALUE"},{"level":"warn","type":"Timeout","path":"@ROOT@/a.py","rule_id":"r"},{"level":"error","type":["PatternParseError",[]]}]`, 1)
	cases := []struct {
		name, json, want string
		setup            func(t *testing.T, s scanSetup)
		flags            func(s scanSetup) []string
		runs             bool // the scan itself was started
	}{
		{name: "not on PATH", want: "scan: semgrep not found on PATH", setup: func(t *testing.T, s scanSetup) { os.Remove(filepath.Join(s.tools, "semgrep")) }},
		{name: "too old", want: "scan: semgrep 1.59.1 is older than 1.60.0", setup: func(t *testing.T, s scanSetup) { putFile(t, filepath.Join(s.tools, "semgrep.version"), "1.59.1\n") }},
		{name: "no version", want: "scan: semgrep's version could not be read", setup: func(t *testing.T, s scanSetup) { putFile(t, filepath.Join(s.tools, "semgrep.version"), "develop\n") }},
		{name: "a version with text after it", want: "scan: semgrep's version could not be read", setup: func(t *testing.T, s scanSetup) {
			putFile(t, filepath.Join(s.tools, "semgrep.version"), "1.190.0 (dev) PLANTED-VALUE\n")
		}},
		{name: "a join rule", want: "scan: --scan-rules holds a join rule (mode: join), which can use rules from elsewhere: r.yaml", setup: func(t *testing.T, s scanSetup) {
			putFile(t, s.rules, "rules:\n  - id: j\n    mode: join\n    join:\n      refs:\n        - rule: p/python\n")
		}},
		{name: "a join rule in a folder", want: "scan: --scan-rules holds a join rule (mode: join), which can use rules from elsewhere: sub/j.yml", setup: func(t *testing.T, s scanSetup) {
			putFile(t, filepath.Join(filepath.Dir(s.rules), "sub", "j.yml"), "rules: [{id: j, mode: join}]\n")
		}, flags: func(s scanSetup) []string { return []string{"--scan", s.src, "--scan-rules", filepath.Dir(s.rules)} }},
		{name: "no rules", want: "scan: --scan needs --scan-rules", flags: func(s scanSetup) []string { return []string{"--scan", s.src} }},
		{name: "no folder", want: "scan: --scan-rules needs --scan", flags: func(s scanSetup) []string { return []string{"--scan-rules", s.rules} }},
		{name: "both empty", want: "scan: --scan must be a folder on this machine", flags: func(s scanSetup) []string { return []string{"--scan", "", "--scan-rules", ""} }},
		{name: "a file to scan", want: "scan: --scan must be a folder on this machine", flags: func(s scanSetup) []string { return []string{"--scan", s.rules, "--scan-rules", s.rules} }},
		{name: "no such folder", want: "scan: --scan must be a folder on this machine", flags: func(s scanSetup) []string { return []string{"--scan", s.src + "/none", "--scan-rules", s.rules} }},
		{name: "rules auto", want: "scan: --scan-rules must be a file or folder on this machine", flags: func(s scanSetup) []string { return []string{"--scan", s.src, "--scan-rules", "auto"} }},
		{name: "rules URL", want: "scan: --scan-rules must be a file or folder on this machine", flags: func(s scanSetup) []string {
			return []string{"--scan", s.src, "--scan-rules", "https://example.com/r.yaml"}
		}},
		{name: "registry pack", want: "scan: --scan-rules must be a file or folder on this machine", flags: func(s scanSetup) []string { return []string{"--scan", s.src, "--scan-rules", "p/python"} }},
		{name: "a link in the rules", want: "scan: --scan-rules holds a link: sub/l.yaml", setup: func(t *testing.T, s scanSetup) {
			putFile(t, filepath.Join(filepath.Dir(s.rules), "sub", "x.yaml"), "x")
			if err := os.Symlink(s.rules, filepath.Join(filepath.Dir(s.rules), "sub", "l.yaml")); err != nil {
				t.Fatal(err)
			}
		}, flags: func(s scanSetup) []string { return []string{"--scan", s.src, "--scan-rules", filepath.Dir(s.rules)} }},
		{name: "a pipe in the rules", want: "scan: --scan-rules holds something that is not a file or folder: p", setup: func(t *testing.T, s scanSetup) {
			if out, err := exec.Command("mkfifo", filepath.Join(filepath.Dir(s.rules), "p")).CombinedOutput(); err != nil {
				t.Fatalf("mkfifo: %v %s", err, out)
			}
		}, flags: func(s scanSetup) []string { return []string{"--scan", s.src, "--scan-rules", filepath.Dir(s.rules)} }},
		{name: "a newline in a rule file's name", want: "scan: --scan-rules holds a file name with a newline", setup: func(t *testing.T, s scanSetup) {
			putFile(t, filepath.Join(filepath.Dir(s.rules), "a\nb.yaml"), "x")
		}, flags: func(s scanSetup) []string { return []string{"--scan", s.src, "--scan-rules", filepath.Dir(s.rules)} }},
		{name: "rules changed", want: "scan: the rules changed during the scan", setup: func(t *testing.T, s scanSetup) { putFile(t, filepath.Join(s.tools, "semgrep.touch"), s.rules) }, runs: true},
		{name: "exit 2", want: "scan: semgrep exited 2", setup: func(t *testing.T, s scanSetup) { putFile(t, filepath.Join(s.tools, "semgrep.exit"), "2") }, runs: true},
		{name: "an error entry at exit 0", json: errorEntry, want: "scan: semgrep reported 2 errors", runs: true},
		{name: "an entry with an unknown level", json: strings.Replace(oneFinding, `"errors":[]`, `"errors":[{"level":"fatal","type":"X"},{"level":"ERROR","type":"X"},{"type":"X"}]`, 1),
			want: "scan: semgrep reported 3 errors", runs: true},
		{name: "not JSON", json: "PLANTED-VALUE", want: "scan: semgrep's output could not be read", runs: true},
		{name: "no results", json: `{"errors":[],"paths":{"scanned":["@ROOT@/a.py"],"skipped":[]}}`, want: "scan: semgrep's output could not be read", runs: true},
		{name: "no errors", json: `{"results":[],"paths":{"scanned":["@ROOT@/a.py"],"skipped":[]}}`, want: "scan: semgrep's output could not be read", runs: true},
		{name: "no skipped", json: `{"results":[],"errors":[],"paths":{"scanned":["@ROOT@/a.py"]}}`, want: "scan: semgrep's output could not be read", runs: true},
		{name: "0 files", json: `{"results":[],"errors":[],"paths":{"scanned":[],"skipped":[]}}`, want: "scan: semgrep scanned 0 files", runs: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.json == "" {
				c.json = oneFinding
			}
			s := newScan(t, c.json)
			if c.setup != nil {
				c.setup(t, s)
			}
			if c.flags == nil {
				c.flags = good
			}
			if errs := s.refused(t, c.want, c.flags(s)...); strings.Contains(errs, "PLANTED-VALUE") {
				t.Errorf("Semgrep's own text is repeated:\n%s", errs)
			}
			if _, err := os.Stat(filepath.Join(s.tools, "semgrep.scan.rec")); (err == nil) != c.runs {
				t.Errorf("the scan was started: %v, want %v", err == nil, c.runs)
			}
		})
	}
}

// A folder of rules: the sha256 is the one `sha256sum` and `sort` give outside Indie, every file counts, and a name like
// p/python is the folder on this machine, by its absolute path.
func TestBundleScanRulesFolder(t *testing.T) {
	s := newScan(t, oneFinding)
	work := realDir(t)
	putFile(t, filepath.Join(work, "p/python/a/x.yaml"), "one\n")
	putFile(t, filepath.Join(work, "p/python/a-b.txt"), "two\n")
	putFile(t, filepath.Join(work, "p/python/.hidden"), "three\n")
	t.Chdir(work)
	s.rules = "p/python"
	out, _, scan := s.ok(t)
	// LC_ALL=C; find . -type f | sed 's|^\./||' | sort | xargs sha256sum | sha256sum
	const want = "5d7c8ee5f661ad301de1ddb65c4708e06ec82b3112ef7e7c7af498c8bc78bc08"
	if scan["rules_sha256"] != want || !strings.Contains(out, "rules sha256 "+want) {
		t.Errorf("rules sha256 %v, want %s", scan["rules_sha256"], want)
	}
	if argv := filterPrefix(recLines(t, filepath.Join(s.tools, "semgrep.scan.rec")), "ARG:"); argv[2] != filepath.Join(work, "p/python") {
		t.Errorf("--config %s, want the absolute path", argv[2])
	}
}

// A folder and rules given through a link are used by their real path: Semgrep leaves links out.
func TestBundleScanFollowsALinkGivenByHand(t *testing.T) {
	s := newScan(t, oneFinding)
	src, links := s.src, t.TempDir()
	for name, to := range map[string]string{"src": s.src, "rules": filepath.Dir(s.rules)} {
		if err := os.Symlink(to, filepath.Join(links, name)); err != nil {
			t.Fatal(err)
		}
	}
	rules := filepath.Dir(s.rules)
	s.src, s.rules = filepath.Join(links, "src"), filepath.Join(links, "rules")
	s.ok(t)
	argv := filterPrefix(recLines(t, filepath.Join(s.tools, "semgrep.scan.rec")), "ARG:")
	if argv[2] != rules || argv[len(argv)-1] != src {
		t.Errorf("argv %q, want the real paths %s and %s", argv, rules, src)
	}
}

// A bundle is never rewritten, and that is said before Semgrep scans.
func TestBundleScanRefusesAnExistingBundleBeforeTheScan(t *testing.T) {
	s := newScan(t, oneFinding)
	s.ok(t)
	rec := filepath.Join(s.tools, "semgrep.scan.rec")
	if err := os.Remove(rec); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := s.run(t, "--scan", s.src, "--scan-rules", s.rules); code != 1 || !strings.Contains(errs, "a bundle is never rewritten") {
		t.Errorf("%d %s", code, errs)
	}
	if _, err := os.Stat(rec); !os.IsNotExist(err) {
		t.Error("the scan ran although the bundle is there already")
	}
}

func TestBundleScanNeverRunsUnasked(t *testing.T) {
	s := newScan(t, oneFinding)
	if code, out, errs := s.run(t); code != 0 || strings.Contains(out, "scan") {
		t.Errorf("%d %s %s", code, out, errs)
	}
	if ms, _ := filepath.Glob(filepath.Join(s.tools, "*.rec")); len(ms) != 0 {
		t.Errorf("semgrep ran without being asked: %v", ms)
	}
}

// The forms a join rule can be written in are seen; an ordinary rule about os.path.join is not taken for one.
func TestBundleScanSeesAJoinRule(t *testing.T) {
	for text, want := range map[string]bool{
		"rules:\n- id: a\n  mode: join\n":           true,
		"rules:\r\n- mode: join\r\n  id: a\r\n":     true,
		"- mode: 'join'\n":                          true,
		"- 'mode' : \"join\"\n":                     true,
		"{\"rules\":[{\"mode\":\"join\"}]}":         true,
		"{rules: [{mode: join, id: a}]}":            true,
		"{rules: [{id: a, mode: join}]}":            true,
		"- mode: join # joins two\n":                true,
		"- mode: # joins two\n    join\n":           true,
		"- mode:\n    join\n":                       true,
		"- ? mode\n  : join\n":                      true,
		"- mode: !!str join\n":                      true,
		"- mode: &m join\n":                         true,
		"x: &m join\nrules:\n- mode: *m\n":          true,
		"x: &m 'join'\nrules:\n- mode: *m\n":        true,
		"- mode: |-\n    join\n":                    true,
		"- mode: >\n    join":                       true,
		"- mode: >\n    join\n":                     true,
		"- mode: \"jo\\x69n\"\n":                    true,
		"- mode: join":                              true,
		"- mode: taint\n":                           false,
		"- mode: search\n  pattern: join\n":         false,
		"- pattern: os.path.join($A, $B)\n":         false,
		"- pattern: open($F, mode=join)\n":          false,
		"- metadata: {file_mode: join}\n":           false,
		"- message: the join mode\n":                false,
		"- pattern: 'f({mode: joined})'\n":          false,
		"- pattern: 'f({mode: join($A)})'\n":        false,
		"- pattern: 'f({mode: \"r\"}, \"\\n\")'\n":  false,
		"- pattern: f(&x, join)\n":                  false,
		"- mode: taint\n  message: \"a\\tb\"\n":     false,
		"- mode: \"taint\"\n  message: \"a\\tb\"\n": false,
	} {
		if got := holdsJoinRule([]byte(text)); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

// Semgrep reads only .yaml and .yml files of a folder, so a text about join rules beside them does not refuse.
func TestBundleScanIgnoresAJoinRuleInAFileSemgrepDoesNotRead(t *testing.T) {
	s := newScan(t, oneFinding)
	putFile(t, filepath.Join(filepath.Dir(s.rules), "README.md"), "Do not write this here:\n\n    mode: join\n")
	s.rules = filepath.Dir(s.rules)
	s.ok(t)
}

// A single file is read as rules whatever its name is.
func TestBundleScanSeesAJoinRuleInASingleFileOfAnyName(t *testing.T) {
	s := newScan(t, oneFinding)
	rules := filepath.Join(filepath.Dir(s.rules), "rules.json")
	putFile(t, rules, `{"rules":[{"mode":"join"}]}`)
	s.refused(t, "scan: --scan-rules holds a join rule (mode: join), which can use rules from elsewhere: rules.json", "--scan", s.src, "--scan-rules", rules)
}
