// SPDX-License-Identifier: Apache-2.0

package cli

// B13: `onedroid claims bundle --sbom <folder|archive>` runs Syft and adds sbom.spdx.json to the bundle as a content
// file; `--sign-key <path>` runs Cosign over <bundle>/manifest.json. Both are programs the user installed, run only
// when asked (internal/extprog), with their network features off. Asked for and not possible: exit 1, nothing written.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
	"github.com/OneDro1d/onedroid-indie/internal/extprog"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

type bundleExtras struct {
	sbom, signKey string
	home          string
	syft, cosign  string // paths on PATH
	cosignVersion string
}

func (x *bundleExtras) wanted() bool { return x.sbom != "" || x.signKey != "" }

// preflight finds each asked-for program and reads Cosign's version before anything is made.
func (x *bundleExtras) preflight() error {
	if x.sbom != "" {
		p, err := extprog.Find("syft")
		if err != nil {
			return errors.New("sbom: syft not found on PATH")
		}
		x.syft = p
	}
	if x.signKey != "" {
		p, err := extprog.Find("cosign")
		if err != nil {
			return errors.New("sign: cosign not found on PATH")
		}
		x.cosign = p
		out, code, err := extprog.Run(p, []string{"version"}, x.cosignEnv())
		if err != nil {
			return fmt.Errorf("sign: cosign could not be run: %v", err)
		}
		if code != 0 {
			return fmt.Errorf("sign: cosign exited %d: %s", code, extprog.LastLine(out))
		}
		v, err := extprog.ParseCosignVersion(out)
		if err != nil {
			return fmt.Errorf("sign: %v", err)
		}
		if !extprog.Readable(v) {
			return fmt.Errorf("sign: cosign version %s cannot be compared with %s; nothing signed", v, extprog.MinCosign)
		}
		if !extprog.AtLeast(v, extprog.MinCosign) {
			return fmt.Errorf("sign: cosign %s is older than %s; nothing signed", v, extprog.MinCosign)
		}
		x.cosignVersion = v
	}
	return nil
}

func (x *bundleExtras) cosignEnv() []string {
	return extprog.CosignEnv(os.Environ())
}

func (x *bundleExtras) record(text string) {
	// a log that cannot be written never stops the run
	_ = egress.AppendRun(x.home, egress.Run{TS: time.Now().UTC(), Cmd: "claims bundle", Text: text})
}

// runSyft makes sbom.spdx.json in a temporary folder of Indie's home (removed again here; the bundle's own folder is
// never touched before the bundle is written) and returns its bytes and the bundle line. The folder argument is unused.
func (x *bundleExtras) runSyft(_ string) ([]byte, string, error) {
	if err := safefile.Home(x.home); err != nil {
		return nil, "", err
	}
	cfg := filepath.Join(x.home, "syft.yaml")
	if err := os.WriteFile(cfg, []byte(extprog.SyftConfig), 0o600); err != nil {
		return nil, "", err
	}
	tmp, err := os.MkdirTemp(x.home, "sbom-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(tmp)
	sbom := filepath.Join(tmp, "sbom.spdx.json")
	out, code, err := extprog.Run(x.syft, extprog.SyftArgs(x.sbom, sbom, cfg), extprog.SyftEnv(os.Environ()))
	if err != nil {
		return nil, "", fmt.Errorf("sbom: syft could not be run: %v", err)
	}
	x.record("ran syft (no network features)")
	if code != 0 {
		return nil, "", fmt.Errorf("sbom: syft exited %d: %s", code, extprog.LastLine(out))
	}
	data, err := os.ReadFile(sbom)
	if err != nil {
		return nil, "", errors.New("sbom: syft wrote no sbom.spdx.json")
	}
	var doc struct {
		Creation struct {
			Creators []string `json:"creators"`
		} `json:"creationInfo"`
		Packages []json.RawMessage `json:"packages"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil, "", errors.New("sbom: syft wrote a file that is not SPDX JSON")
	}
	ver := "unknown version"
	for _, c := range doc.Creation.Creators {
		if v, ok := strings.CutPrefix(c, "Tool: syft-"); ok {
			ver = v
		}
	}
	return data, fmt.Sprintf("SBOM: sbom.spdx.json (Syft %s, %d packages)", ver, len(doc.Packages)), nil
}

// sign runs Cosign over <folder>/manifest.json, then writes <folder>.trusted-root.json. On any failure it removes what
// it made, and the caller removes the folder.
func (x *bundleExtras) sign(folder string) (string, error) {
	sig := folder + ".sigstore.json"
	root := folder + ".trusted-root.json"
	for _, f := range []string{sig, root} {
		if _, err := os.Lstat(f); err == nil {
			return "", fmt.Errorf("sign: %s already exists: a signature is never rewritten", f)
		}
	}
	out, code, err := extprog.Run(x.cosign, extprog.CosignArgs(x.signKey, sig, filepath.Join(folder, "manifest.json")), x.cosignEnv())
	if err != nil {
		return "", fmt.Errorf("sign: cosign could not be run: %v", err)
	}
	x.record("ran cosign (no transparency log)")
	if code != 0 {
		os.Remove(sig)
		msg := fmt.Sprintf("sign: cosign exited %d: %s", code, extprog.LastLine(out))
		if _, set := os.LookupEnv("COSIGN_PASSWORD"); !set && !strings.Contains(x.signKey, "://") {
			msg += " (set COSIGN_PASSWORD if the key has a password; an empty value for none)"
		}
		return "", errors.New(msg)
	}
	key := ""
	if i := strings.Index(x.signKey, "://"); i > 0 {
		key = "key held by " + x.signKey[:i]
	} else {
		b, err := os.ReadFile(sig)
		var doc struct {
			VM struct {
				PublicKey struct {
					Hint string `json:"hint"`
				} `json:"publicKey"`
			} `json:"verificationMaterial"`
		}
		if err != nil || json.Unmarshal(b, &doc) != nil || doc.VM.PublicKey.Hint == "" {
			os.Remove(sig)
			return "", fmt.Errorf("sign: %s holds no verificationMaterial.publicKey.hint", sig)
		}
		key = "key " + doc.VM.PublicKey.Hint
	}
	if err := os.WriteFile(root, []byte(extprog.TrustedRoot), 0o644); err != nil {
		os.Remove(sig)
		return "", err
	}
	return fmt.Sprintf("signed: %s (Cosign %s, %s, no transparency log)", sig, x.cosignVersion, key), nil
}

func verifyCommand(folder string) string {
	return fmt.Sprintf("cosign verify-blob --key cosign.pub --bundle %s.sigstore.json --insecure-ignore-tlog=true --trusted-root %s.trusted-root.json %s/manifest.json",
		folder, folder, folder)
}

// bundleExtrasFile is what `onedroid claims footer` reads to add the bundle's two lines.
type bundleExtrasRecord struct {
	Session string `json:"session_id"`
	Seq     int64  `json:"sequence"`
	Name    string `json:"name"` // the bundle folder's name, no path
	SBOM    string `json:"sbom,omitempty"`
	Scan    string `json:"scan,omitempty"`
	Signed  string `json:"signed,omitempty"`
}

func bundleExtrasPath(home, session string, seq int64) string {
	return filepath.Join(home, "bundles", fmt.Sprintf("%s-%d.json", sessionDirName(session), seq))
}

func writeBundleExtras(home string, r bundleExtrasRecord) error {
	if err := os.MkdirAll(filepath.Join(home, "bundles"), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(r)
	return os.WriteFile(bundleExtrasPath(home, r.Session, r.Seq), append(b, '\n'), 0o600)
}

// footerWithBundle is footerText plus, when the turn's bundle has an SBOM, a scan or a signature, those lines and the verify
// command. It prints the bundle's name, never a path of this machine.
func footerWithBundle(s recorder.Store, a turnAudit) string {
	text := footerText(a)
	b, err := os.ReadFile(bundleExtrasPath(s.Dir, a.Session, a.Seq))
	if err != nil {
		return text
	}
	var r bundleExtrasRecord
	if json.Unmarshal(b, &r) != nil || (r.SBOM == "" && r.Scan == "" && r.Signed == "") {
		return text
	}
	r = r.hideKeys(s)
	var w strings.Builder
	w.WriteString(text)
	fmt.Fprintf(&w, "\nBundle `%s`:\n", r.Name)
	if r.SBOM != "" {
		fmt.Fprintf(&w, "- %s\n", r.SBOM)
	}
	if r.Scan != "" {
		fmt.Fprintf(&w, "- %s\n", r.Scan)
	}
	if r.Signed != "" {
		fmt.Fprintf(&w, "- %s\n", r.Signed)
		fmt.Fprintf(&w, "\nVerify the signature offline: `%s`\n", verifyCommand(r.Name))
	}
	return w.String()
}

// printPrograms lists the programs the kit ran (B13). They are not connections.
func printPrograms(w io.Writer, runs []egress.Run) {
	if len(runs) == 0 {
		return
	}
	fmt.Fprintf(w, "Programs the kit ran at your request (not connections), from %s:\n", egress.ProgramsPath(recorder.Home()))
	for _, r := range runs {
		fmt.Fprintf(w, "  %s  %s  %s\n", r.TS.Local().Format("2006-01-02 15:04:05"), r.Cmd, r.Text)
	}
}
