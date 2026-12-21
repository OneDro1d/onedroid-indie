// SPDX-License-Identifier: Apache-2.0

package cli

// B13 tests: fake `syft` and `cosign` programs (shell scripts first on PATH) record argv, environment and working
// directory; the real programs are run only by hand and by scripts/egress-test.sh.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

const fakeSyft = `#!/bin/sh
d=$(dirname "$0")
{ for a in "$@"; do echo "ARG:$a"; done; echo "CWD:$(pwd)"; env | sort | sed 's/^/ENV:/'; } > "$d/syft.rec"
if [ -f "$d/syft.fail" ]; then echo "first line" >&2; echo "syft: cannot read the target" >&2; exit 3; fi
out=""
while [ $# -gt 0 ]; do if [ "$1" = "-o" ]; then out="${2#spdx-json=}"; fi; shift; done
cat > "$out" <<'EOF'
{"spdxVersion":"SPDX-2.3","creationInfo":{"creators":["Organization: Anchore, Inc","Tool: syft-1.58.0"]},"packages":[{"name":"a"},{"name":"b"},{"name":"c"}]}
EOF
`

const fakeCosign = `#!/bin/sh
d=$(dirname "$0")
{ for a in "$@"; do echo "ARG:$a"; done; echo "CWD:$(pwd)"; env | sort | sed 's/^/ENV:/'; } > "$d/cosign.$1.rec"
if [ "$1" = "version" ]; then
  v=v2.6.6; [ -f "$d/cosign.version" ] && v=$(cat "$d/cosign.version")
  printf 'GitVersion:    %s\nGitCommit:     abc\n' "$v"; exit 0
fi
if [ -f "$d/cosign.fail" ]; then echo "Error: unknown flag: --new-bundle-format" >&2; exit 1; fi
out=""
while [ $# -gt 0 ]; do if [ "$1" = "--bundle" ]; then out="$2"; fi; shift; done
echo '{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","verificationMaterial":{"publicKey":{"hint":"aGludC1vZi10aGUta2V5"}}}' > "$out"
`

// fakeTools puts fake syft and cosign first on PATH and returns the folder they record into.
func fakeTools(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake programs are shell scripts")
	}
	d := t.TempDir()
	for name, src := range map[string]string{"syft": fakeSyft, "cosign": fakeCosign} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(src), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", d+string(os.PathListSeparator)+os.Getenv("PATH"))
	return d
}

func recLines(t *testing.T, f string) []string {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func filterPrefix(lines []string, p string) []string {
	var out []string
	for _, l := range lines {
		if strings.HasPrefix(l, p) {
			out = append(out, strings.TrimPrefix(l, p))
		}
	}
	return out
}

func envNames(env []string) []string {
	var n []string
	for _, kv := range env {
		n = append(n, strings.SplitN(kv, "=", 2)[0])
	}
	sort.Strings(n)
	return n
}

func TestBundleSbomAndSignRunFakePrograms(t *testing.T) {
	tools := fakeTools(t)
	home, dir := witnessSetup(t)
	signedWitness(t, dir)
	t.Setenv("SYFT_CONFIG", "/evil.yaml")
	t.Setenv("SYFT_SCAN_EXCLUDE", "x")
	t.Setenv("COSIGN_REPOSITORY", "evil.example/r")
	t.Setenv("COSIGN_PASSWORD", "pw-from-the-user")
	t.Setenv("SIGSTORE_ID_TOKEN", "tok")
	t.Setenv("HOME", "/the/users/home")
	target, key := t.TempDir(), filepath.Join(t.TempDir(), "cosign.key")
	os.WriteFile(key, []byte("not read by indie"), 0o600)
	outDir := t.TempDir()

	code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir, "--identity", "dev@example.com", "--sbom", target, "--sign-key", key)
	if code != 0 {
		t.Fatalf("%d %s\n%s", code, out, errs)
	}
	folder := onlyBundleFolder(t, outDir)
	base := filepath.Join(outDir, folder)

	// syft: exact argv, environment, working directory
	sy := recLines(t, filepath.Join(tools, "syft.rec"))
	t.Logf("syft argv: %q", filterPrefix(sy, "ARG:"))
	t.Logf("syft cwd: %v", filterPrefix(sy, "CWD:"))
	t.Logf("syft env (SYFT_*, COSIGN_*, SIGSTORE_*, HOME): %v", relevantEnv(filterPrefix(sy, "ENV:")))
	cfg := filepath.Join(home, "syft.yaml")
	// the SBOM is written in a temporary folder of Indie's home (sbom-*), never in the bundle's own folder
	gotSyft := filterPrefix(sy, "ARG:")
	tmpOut := ""
	if len(gotSyft) == 7 {
		tmpOut = strings.TrimPrefix(gotSyft[3], "spdx-json=")
	}
	if rel, err := filepath.Rel(home, tmpOut); err != nil || !strings.HasPrefix(rel, "sbom-") || filepath.Base(tmpOut) != "sbom.spdx.json" {
		t.Errorf("syft output %q, want <home>/sbom-*/sbom.spdx.json", tmpOut)
	}
	wantSyft := []string{"scan", target, "-o", "spdx-json=" + tmpOut, "-c", cfg, "-q"}
	if strings.Join(gotSyft, "\n") != strings.Join(wantSyft, "\n") {
		t.Errorf("syft argv %q, want %q", gotSyft, wantSyft)
	}
	if _, err := os.Stat(filepath.Dir(tmpOut)); !os.IsNotExist(err) {
		t.Errorf("the temporary SBOM folder %s is still there", filepath.Dir(tmpOut))
	}
	_ = base
	if b, _ := os.ReadFile(cfg); string(b) != "check-for-app-update: false\nenrich: []\ngolang:\n  use-packages-lib: false\n  search-remote-licenses: false\njava:\n  use-network: false\njavascript:\n  search-remote-licenses: false\npython:\n  search-remote-licenses: false\ncpp:\n  vcpkg-allow-git-clone: false\n" {
		t.Errorf("syft.yaml %q", b)
	}
	if cwd, _ := os.Getwd(); strings.Join(filterPrefix(sy, "CWD:"), "") != cwd {
		t.Errorf("syft ran in %v, want the folder onedroid ran in: %s", filterPrefix(sy, "CWD:"), cwd)
	}
	syEnv := filterPrefix(sy, "ENV:")
	for _, n := range envNames(syEnv) {
		if (strings.HasPrefix(n, "SYFT_") && n != "SYFT_CHECK_FOR_APP_UPDATE") || strings.HasPrefix(n, "COSIGN_") || strings.HasPrefix(n, "SIGSTORE_") {
			t.Errorf("syft got %s", n)
		}
	}
	if !hasLine(syEnv, "SYFT_CHECK_FOR_APP_UPDATE=false") || !hasLine(syEnv, "HOME=/the/users/home") {
		t.Errorf("syft env lacks SYFT_CHECK_FOR_APP_UPDATE=false or the user's HOME: %v", relevantEnv(syEnv))
	}

	// cosign: version, then sign-blob
	ver := recLines(t, filepath.Join(tools, "cosign.version.rec"))
	if got := filterPrefix(ver, "ARG:"); strings.Join(got, " ") != "version" {
		t.Errorf("cosign version argv %q", got)
	}
	co := recLines(t, filepath.Join(tools, "cosign.sign-blob.rec"))
	t.Logf("cosign argv: %q", filterPrefix(co, "ARG:"))
	t.Logf("cosign cwd: %v", filterPrefix(co, "CWD:"))
	t.Logf("cosign env (SYFT_*, COSIGN_*, SIGSTORE_*, HOME): %v", relevantEnv(filterPrefix(co, "ENV:")))
	wantCosign := []string{"sign-blob", "--key", key, "--new-bundle-format=true", "--use-signing-config=false", "--tlog-upload=false",
		"--bundle", base + ".sigstore.json", "--yes", filepath.Join(base, "manifest.json")}
	if got := filterPrefix(co, "ARG:"); strings.Join(got, "\n") != strings.Join(wantCosign, "\n") {
		t.Errorf("cosign argv %q, want %q", got, wantCosign)
	}
	coEnv := filterPrefix(co, "ENV:")
	for _, n := range envNames(coEnv) {
		if (strings.HasPrefix(n, "COSIGN_") && n != "COSIGN_PASSWORD") || strings.HasPrefix(n, "SIGSTORE_") || strings.HasPrefix(n, "SYFT_") {
			t.Errorf("cosign got %s", n)
		}
	}
	if !hasLine(coEnv, "COSIGN_PASSWORD=pw-from-the-user") || !hasLine(coEnv, "HOME=/the/users/home") {
		t.Errorf("cosign env lacks COSIGN_PASSWORD or the user's HOME: %v", relevantEnv(coEnv))
	}
	if got := strings.Join(filterPrefix(co, "CWD:"), ""); got != strings.Join(filterPrefix(sy, "CWD:"), "") {
		t.Errorf("cosign cwd %s", got)
	}

	// the files beside the folder, and the SBOM in the manifest with its sha256
	if b, err := os.ReadFile(base + ".trusted-root.json"); err != nil || string(b) != `{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}` {
		t.Errorf("trusted root %q %v", b, err)
	}
	if _, err := os.Stat(base + ".sigstore.json"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(base, "sigstore.json")); err == nil {
		t.Error("the signature must sit beside the folder, not in it")
	}
	sbom, err := os.ReadFile(filepath.Join(base, "sbom.spdx.json"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(sbom)
	mb, _ := os.ReadFile(filepath.Join(base, "manifest.json"))
	var m struct {
		Files map[string]string `json:"files"`
	}
	if err := json.Unmarshal(mb, &m); err != nil {
		t.Fatal(err)
	}
	if m.Files["sbom.spdx.json"] != hex.EncodeToString(sum[:]) {
		t.Errorf("manifest names sbom with %q, want %x", m.Files["sbom.spdx.json"], sum)
	}

	// the lines
	wantLines := []string{
		"  SBOM: sbom.spdx.json (Syft 1.58.0, 3 packages)\n",
		"  signed: " + base + ".sigstore.json (Cosign v2.6.6, key aGludC1vZi10aGUta2V5, no transparency log)\n",
		"  verify it: cosign verify-blob --key cosign.pub --bundle " + base + ".sigstore.json --insecure-ignore-tlog=true --trusted-root " + base + ".trusted-root.json " + base + "/manifest.json\n",
	}
	for _, w := range wantLines {
		if !strings.Contains(out, w) {
			t.Errorf("no %q in:\n%s", w, out)
		}
	}

	// the footer of that turn gains the two lines, with names and no path of this machine
	var rec bundleExtrasRecord
	files, _ := filepath.Glob(filepath.Join(home, "bundles", "*.json"))
	if len(files) != 1 {
		t.Fatalf("bundles records %v", files)
	}
	b, _ := os.ReadFile(files[0])
	json.Unmarshal(b, &rec)
	al, _ := json.Marshal(turnAudit{Session: rec.Session, Seq: rec.Seq, Lines: []auditLine{{Mark: "🟢", ID: "C-001", Text: "hello", Source: "block"}}})
	ap := auditFile(recorder.Store{Dir: home}, rec.Session, ".jsonl")
	os.MkdirAll(filepath.Dir(ap), 0o700)
	os.WriteFile(ap, append(al, '\n'), 0o600)
	var fo, fe bytes.Buffer
	if c := run([]string{"claims", "footer", "--session", rec.Session}, nil, &fo, &fe); c != 0 {
		t.Fatalf("footer %d %s", c, fe.String())
	}
	f := fo.String()
	name := filepath.Base(base)
	for _, w := range []string{
		"- SBOM: sbom.spdx.json (Syft 1.58.0, 3 packages)\n",
		"- signed: " + name + ".sigstore.json (Cosign v2.6.6, key aGludC1vZi10aGUta2V5, no transparency log)\n",
		"cosign verify-blob --key cosign.pub --bundle " + name + ".sigstore.json --insecure-ignore-tlog=true --trusted-root " + name + ".trusted-root.json " + name + "/manifest.json",
	} {
		if !strings.Contains(f, w) {
			t.Errorf("footer lacks %q:\n%s", w, f)
		}
	}
	if strings.Contains(f, outDir) || strings.Contains(f, home) {
		t.Errorf("the footer goes into a public place: no path of this machine:\n%s", f)
	}

	// the egress listing: two program rows, and still no connection
	var eo, ee bytes.Buffer
	if c := run([]string{"egress"}, nil, &eo, &ee); c != 0 {
		t.Fatalf("egress %d %s", c, ee.String())
	}
	e := eo.String()
	for _, w := range []string{"The kit opened no connections.", "claims bundle  ran syft (no network features)", "claims bundle  ran cosign (no transparency log)"} {
		if !strings.Contains(e, w) {
			t.Errorf("egress lacks %q:\n%s", w, e)
		}
	}
	if strings.Contains(e, "The kit's own connections") {
		t.Errorf("a program run is not a connection:\n%s", e)
	}
}

func hasLine(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func onlyBundleFolder(t *testing.T, out string) string {
	t.Helper()
	ds, _ := filepath.Glob(filepath.Join(out, "*"))
	var dirs []string
	for _, d := range ds {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			dirs = append(dirs, filepath.Base(d))
		}
	}
	if len(dirs) != 1 {
		t.Fatalf("bundle folders %v in %v", dirs, ds)
	}
	return dirs[0]
}

func TestBundleSbomOrSignAskedForAndNotPossibleWritesNothing(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, tools string)
		args  func(target, key string) []string
		want  string
	}{
		{"syft not on PATH", func(t *testing.T, tools string) { os.Remove(filepath.Join(tools, "syft")) },
			func(tg, k string) []string { return []string{"--sbom", tg} }, "sbom: syft not found on PATH"},
		{"cosign not on PATH", func(t *testing.T, tools string) { os.Remove(filepath.Join(tools, "cosign")) },
			func(tg, k string) []string { return []string{"--sign-key", k} }, "sign: cosign not found on PATH"},
		{"cosign too old", func(t *testing.T, tools string) {
			os.WriteFile(filepath.Join(tools, "cosign.version"), []byte("v2.6.5"), 0o644)
		},
			func(tg, k string) []string { return []string{"--sign-key", k} }, "sign: cosign v2.6.5 is older than v2.6.6; nothing signed"},
		{"cosign 2.2.4", func(t *testing.T, tools string) {
			os.WriteFile(filepath.Join(tools, "cosign.version"), []byte("v2.2.4"), 0o644)
		},
			func(tg, k string) []string { return []string{"--sbom", tg, "--sign-key", k} }, "sign: cosign v2.2.4 is older than v2.6.6; nothing signed"},
		{"syft exits non-zero", func(t *testing.T, tools string) { os.WriteFile(filepath.Join(tools, "syft.fail"), nil, 0o644) },
			func(tg, k string) []string { return []string{"--sbom", tg} }, "sbom: syft exited 3: syft: cannot read the target"},
		{"cosign exits non-zero (flags refused)", func(t *testing.T, tools string) { os.WriteFile(filepath.Join(tools, "cosign.fail"), nil, 0o644) },
			func(tg, k string) []string { return []string{"--sbom", tg, "--sign-key", k} }, "sign: cosign exited 1: Error: unknown flag: --new-bundle-format"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tools := fakeTools(t)
			if strings.Contains(c.name, "not on PATH") {
				// a PATH with only the tools folder and the system's: the one removed is gone
				t.Setenv("PATH", tools+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
			}
			_, dir := witnessSetup(t)
			signedWitness(t, dir)
			c.setup(t, tools)
			outDir := t.TempDir()
			args := append([]string{"--dir", dir, "--out", outDir, "--identity", "dev@example.com"}, c.args(t.TempDir(), filepath.Join(t.TempDir(), "k"))...)
			code, out, errs := bundleRun(t, args...)
			if code != 1 || !strings.Contains(errs, c.want) {
				t.Fatalf("code %d, want 1 and %q:\n%s\n%s", code, c.want, out, errs)
			}
			if left, _ := filepath.Glob(filepath.Join(outDir, "*")); len(left) != 0 {
				t.Errorf("nothing may be written, found %v", left)
			}
			if strings.Contains(out, "Bundle:") {
				t.Errorf("no bundle line when nothing was written:\n%s", out)
			}
		})
	}
}

func TestBundleWithoutTheFlagsRunsNoProgram(t *testing.T) {
	tools := fakeTools(t)
	_, dir := witnessSetup(t)
	signedWitness(t, dir)
	outDir := t.TempDir()
	if code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir, "--identity", "dev@example.com"); code != 0 {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if ms, _ := filepath.Glob(filepath.Join(tools, "*.rec")); len(ms) != 0 {
		t.Errorf("programs ran without being asked: %v", ms)
	}
}

// relevantEnv is the part of a program's environment the B13 rules are about.
func relevantEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		for _, p := range []string{"SYFT_", "COSIGN_", "SIGSTORE_", "HOME="} {
			if strings.HasPrefix(kv, p) {
				out = append(out, kv)
			}
		}
	}
	return out
}

// bundleSignRefused runs `claims bundle --sbom --sign-key` and expects exit 1 with want in stderr and nothing written:
// no bundle folder, no signature, no trusted root.
func bundleSignRefused(t *testing.T, want string) (stderr string) {
	t.Helper()
	_, dir := witnessSetup(t)
	signedWitness(t, dir)
	outDir := t.TempDir()
	code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir, "--identity", "dev@example.com",
		"--sbom", t.TempDir(), "--sign-key", filepath.Join(t.TempDir(), "cosign.key"))
	if code != 1 || !strings.Contains(errs, want) {
		t.Fatalf("code %d, want 1 and %q:\n%s\n%s", code, want, out, errs)
	}
	if left, _ := filepath.Glob(filepath.Join(outDir, "*")); len(left) != 0 {
		t.Errorf("nothing may be written, found %v", left)
	}
	return errs
}

// A Cosign that writes a bundle without verificationMaterial.publicKey.hint (Cosign 2.6 without --new-bundle-format
// writes only {"base64Signature":…}) is refused: there is no key to name, and nothing is left behind.
func TestBundleSignatureWithoutKeyHintIsRefused(t *testing.T) {
	tools := fakeTools(t)
	legacy := strings.Replace(fakeCosign,
		`'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","verificationMaterial":{"publicKey":{"hint":"aGludC1vZi10aGUta2V5"}}}'`,
		`'{"base64Signature":"c2ln"}'`, 1)
	if legacy == fakeCosign {
		t.Fatal("the fake cosign's bundle line was not replaced")
	}
	if err := os.WriteFile(filepath.Join(tools, "cosign"), []byte(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	bundleSignRefused(t, ".sigstore.json holds no verificationMaterial.publicKey.hint")
}

// Cosign keeps the user's HOME (a KMS key's client reads its credentials there), and Indie makes no folder of its own
// for Cosign.
func TestBundleCosignKeepsTheUsersHome(t *testing.T) {
	tools := fakeTools(t)
	home, dir := witnessSetup(t)
	signedWitness(t, dir)
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	key := filepath.Join(t.TempDir(), "cosign.key")
	if code, out, errs := bundleRun(t, "--dir", dir, "--out", t.TempDir(), "--identity", "dev@example.com", "--sign-key", key); code != 0 {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	for _, rec := range []string{"cosign.version.rec", "cosign.sign-blob.rec"} {
		if env := filterPrefix(recLines(t, filepath.Join(tools, rec)), "ENV:"); !hasLine(env, "HOME="+userHome) {
			t.Errorf("%s: cosign's HOME is not the user's %s: %v", rec, userHome, relevantEnv(env))
		}
	}
	if _, err := os.Stat(filepath.Join(home, "cosign-home")); !os.IsNotExist(err) {
		t.Errorf("Indie made a cosign-home folder: %v", err)
	}
}

// A version that cannot be compared, and a pre-release of the minimum, are refused before anything is made.
func TestBundleCosignVersionRefusals(t *testing.T) {
	for v, want := range map[string]string{
		"(devel)":    "sign: cosign version (devel) cannot be compared with v2.6.6; nothing signed",
		"v2.6.6-rc1": "sign: cosign v2.6.6-rc1 is older than v2.6.6; nothing signed",
	} {
		t.Run(v, func(t *testing.T) {
			tools := fakeTools(t)
			os.WriteFile(filepath.Join(tools, "cosign.version"), []byte(v), 0o644)
			bundleSignRefused(t, want)
			if _, err := os.Stat(filepath.Join(tools, "cosign.sign-blob.rec")); err == nil {
				t.Error("cosign sign-blob ran after the version was refused")
			}
		})
	}
}

// When Cosign fails and COSIGN_PASSWORD is not set, the line says what to set; with it set, it does not.
func TestBundleCosignFailureNamesThePassword(t *testing.T) {
	const hint = "(set COSIGN_PASSWORD if the key has a password; an empty value for none)"
	for _, set := range []bool{false, true} {
		t.Run(map[bool]string{false: "unset", true: "set"}[set], func(t *testing.T) {
			tools := fakeTools(t)
			os.WriteFile(filepath.Join(tools, "cosign.fail"), nil, 0o644)
			if set {
				t.Setenv("COSIGN_PASSWORD", "")
			} else {
				t.Setenv("COSIGN_PASSWORD", "")
				os.Unsetenv("COSIGN_PASSWORD")
			}
			errs := bundleSignRefused(t, "sign: cosign exited 1: Error: unknown flag: --new-bundle-format")
			if strings.Contains(errs, hint) != !set {
				t.Errorf("COSIGN_PASSWORD set=%v, hint shown=%v:\n%s", set, !set, errs)
			}
		})
	}
}
