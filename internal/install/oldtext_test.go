package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The scripts earlier versions wrote said "OneDroid Valor" / "Valor never blocks a commit" in their
// comments. Only Marker identifies a hook as the kit's, so that wording may change without
// orphaning an install made before.
var oldWording = strings.NewReplacer(
	"(OneDroid Indie)", "(OneDroid Valor)",
	"# onedroid never blocks a commit", "# Valor never blocks a commit",
	" onedroid's part always ends", " Valor's part always ends",
)

func TestWrittenHooksCarryNoProductNameValor(t *testing.T) {
	for _, h := range ValorHooks {
		for name, s := range map[string]string{"local": localScript(h, "/bin/x"), "global": globalScript(h, "/bin/x", "", "/g")} {
			for _, bad := range []string{"OneDroid Valor", "Valor never", "Valor's part"} {
				if strings.Contains(s, bad) {
					t.Errorf("%s %s script says %q:\n%s", name, h, bad, s)
				}
			}
			if !strings.Contains(s, Marker) {
				t.Errorf("%s %s script lacks the marker", name, h)
			}
		}
	}
}

func TestOptInTemplateCarriesNoProductNameValor(t *testing.T) {
	if strings.Contains(OptInTemplate, "OneDroid Valor") {
		t.Errorf("opt-in header still names the product Valor:\n%s", OptInTemplate)
	}
	if !strings.Contains(OptInTemplate, `"Valor:" lines`) { // the commit line keeps its name
		t.Errorf("the data name Valor: must stay in the explanation")
	}
}

// A hook an earlier version wrote (old comment text, same marker) is still the kit's: a new init
// rewrites it in place without chaining it as a foreign hook, and uninstall removes it.
func TestHooksWrittenWithTheOldTextAreStillRecognisedMovedAndRemoved(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	bin, _ := fakeValor(t)
	hooks := filepath.Join(repo, ".git", "hooks")
	for _, h := range ValorHooks {
		old := oldWording.Replace(localScript(h, bin))
		if !strings.Contains(old, "OneDroid Valor") || !strings.Contains(old, "Valor never blocks") {
			t.Fatalf("setup: the old wording was not rebuilt:\n%s", old)
		}
		if err := writeHook(filepath.Join(hooks, h), old); err != nil {
			t.Fatal(err)
		}
		if !IsValorHook(filepath.Join(hooks, h)) {
			t.Fatalf("old %s hook not recognised", h)
		}
	}
	rep, err := Local(repo, Options{Binary: bin})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Chained) != 0 {
		t.Errorf("an old-text hook was chained as a foreign one: %v", rep.Chained)
	}
	for _, h := range ValorHooks {
		p := filepath.Join(hooks, h)
		if _, err := os.Stat(p + ChainedSuffix); err == nil {
			t.Errorf("%s%s exists", p, ChainedSuffix)
		}
		if b := read(p); strings.Contains(b, "OneDroid Valor") || !strings.Contains(b, Marker) {
			t.Errorf("%s was not moved to the new text:\n%s", h, b)
		}
	}
	// Back to old text, then uninstall.
	for _, h := range ValorHooks {
		writeHook(filepath.Join(hooks, h), oldWording.Replace(localScript(h, bin)))
	}
	rep, err = UninstallLocal(repo)
	if err != nil || len(rep.Written) != len(ValorHooks) {
		t.Fatalf("uninstall removed %v: %v", rep.Written, err)
	}
	for _, h := range ValorHooks {
		if _, err := os.Stat(filepath.Join(hooks, h)); err == nil {
			t.Errorf("old-text hook %s survived uninstall", h)
		}
	}
}

func TestGlobalWrappersWrittenWithTheOldTextAreRemoved(t *testing.T) {
	isolate(t)
	dir := filepath.Join(t.TempDir(), "g")
	os.MkdirAll(dir, 0o755)
	for _, h := range ClientHooks {
		old := oldWording.Replace(globalScript(h, "/bin/x", "", filepath.ToSlash(dir)))
		if hookHasValor(h) && !strings.Contains(old, "OneDroid Valor") {
			t.Fatalf("setup: old wording not rebuilt for %s", h)
		}
		writeHook(filepath.Join(dir, h), old)
	}
	rep, err := UninstallGlobal(Options{GlobalDir: dir})
	if err != nil || len(rep.Written) != len(ClientHooks) {
		t.Fatalf("removed %d of %d: %v", len(rep.Written), len(ClientHooks), err)
	}
}
