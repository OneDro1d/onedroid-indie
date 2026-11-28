package ticket

import (
	"reflect"
	"testing"
)

func mustNew(t *testing.T, o Options) *Finder {
	t.Helper()
	f, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestKeysDefault(t *testing.T) {
	f := mustNew(t, Options{})
	for _, c := range []struct {
		text string
		want []string
	}{
		// The default skips look-alikes (vectors from the earlier implementation).
		{"UTF-8 and SHA-256 and PLAN-2026 then CAT-12", []string{"CAT-12"}},
		{"feat/CAT-101-x", []string{"CAT-101"}},
		{"please fix PAY-7 now", []string{"PAY-7"}},
		{"TL-42: the change", []string{"TL-42"}},
		{"ISO-8601 RFC-7231 GPT-4 ADR-043 TBD-1 HTTP-2 CVE-2026 X-1", nil},
		{"OPS-9 and CAT-1 and OPS-9", []string{"OPS-9", "CAT-1", "OPS-9"}},
		{"cat-12 lower case is not a key", nil},
		{"ABC-123x glued", nil},
		{"A-1 one letter", nil},
		{"AB1-77 digits in the project", []string{"AB1-77"}},
		// Known misses of the default pattern (open question 7): a custom pattern covers them.
		{"PROJ-B28", nil},
		{"tracker item 13087146599", nil},
		{"fixes #42", nil},
		{"", nil},
	} {
		if got := f.Keys(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Keys(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestCustomPattern(t *testing.T) {
	// A custom pattern replaces the default.
	f := mustNew(t, Options{Pattern: `#\d+`})
	if got := f.Keys("fixes #42 and CAT-1"); !reflect.DeepEqual(got, []string{"#42"}) {
		t.Errorf("got %v", got)
	}
	// A custom pattern skips the deny list, and covers PROJ-B28 and long numeric ids.
	f = mustNew(t, Options{Pattern: `\b(?:[A-Z][A-Z0-9]+-[A-Z]?\d+|\d{9,12})\b`})
	if got := f.Keys("SHA-256 PROJ-B28 item 13087146599"); !reflect.DeepEqual(got, []string{"SHA-256", "PROJ-B28", "13087146599"}) {
		t.Errorf("got %v", got)
	}
	// An unreadable pattern: the default answers, and the error says why.
	f, err := New(Options{Pattern: `([`})
	if err == nil || f.Key("CAT-3") != "CAT-3" {
		t.Errorf("bad pattern: err=%v key=%q", err, f.Key("CAT-3"))
	}
	// A key is at most 64 characters.
	f = mustNew(t, Options{Pattern: `K-\d+`})
	long := "K-" + "1234567890123456789012345678901234567890123456789012345678901234567890"
	if k := f.Key(long); len(k) != 64 {
		t.Errorf("len = %d", len(k))
	}
}

func TestHashNumbersOptIn(t *testing.T) {
	off := mustNew(t, Options{})
	on := mustNew(t, Options{HashNumbers: true})
	for _, c := range []struct {
		text    string
		off, on []string
	}{
		{"fixes #42", nil, []string{"#42"}},
		{"CAT-7: closes #9", []string{"CAT-7"}, []string{"CAT-7", "#9"}},
		{"#5 first, then CAT-7", []string{"CAT-7"}, []string{"#5", "CAT-7"}},
		// GitHub's squash suffix is the PR number, not a ticket.
		{"Add the reader (#145)", nil, nil},
		{"Add the reader (#145)\n\nCloses #12", nil, []string{"#12"}},
		{"see &#123; and a/#7 and x#8 and ##9", nil, nil},
	} {
		if got := off.Keys(c.text); !reflect.DeepEqual(got, c.off) {
			t.Errorf("off: Keys(%q) = %v, want %v", c.text, got, c.off)
		}
		if got := on.Keys(c.text); !reflect.DeepEqual(got, c.on) {
			t.Errorf("on: Keys(%q) = %v, want %v", c.text, got, c.on)
		}
	}
}

func TestOf(t *testing.T) {
	f := mustNew(t, Options{})
	for _, c := range []struct {
		branch, msg, key string
		from             From
	}{
		{"feat/CAT-101-x", "TL-42: x", "CAT-101", FromBranch},
		{"main", "TL-42: x", "TL-42", FromMessage},
		{"main", "tidy up", "", FromNone},
		{"fix/SHA-256-bump", "PAY-7", "PAY-7", FromMessage},
	} {
		k, from := f.Of(c.branch, c.msg, "")
		if k != c.key || from != c.from {
			t.Errorf("Of(%q,%q) = %q,%q want %q,%q", c.branch, c.msg, k, from, c.key, c.from)
		}
	}
}

func TestOfPromptFallback(t *testing.T) {
	f := mustNew(t, Options{})
	if k, from := f.Of("main", "tidy up", "CAT-9"); k != "CAT-9" || from != FromPrompt {
		t.Errorf("prompt fallback: %q %q", k, from)
	}
	if k, from := f.Of("main", "TL-1 x", "CAT-9"); k != "TL-1" || from != FromMessage {
		t.Errorf("the message wins over the prompt: %q %q", k, from)
	}
}

func TestExtraPatterns(t *testing.T) {
	// Extra patterns in valor.yml (e.g. PROJ-B28, a long numeric id with a team
	// prefix), beside the default and its deny list.
	f := mustNew(t, Options{Extra: []string{"PROJ-B[0-9]+", "REQ#[0-9]{6,}"}})
	for _, c := range []struct {
		text string
		want []string
	}{
		{"fix PROJ-B28 and CAT-1", []string{"PROJ-B28", "CAT-1"}},
		{"REQ#18419436504 board item", []string{"REQ#18419436504"}},
		{"SHA-256 still denied, PROJ-B7 taken", []string{"PROJ-B7"}},
		{"xPROJ-B28 glued", nil},
	} {
		if got := f.Keys(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Keys(%q) = %v, want %v", c.text, got, c.want)
		}
	}
	if _, err := New(Options{Extra: []string{"("}}); err == nil {
		t.Error("a broken extra pattern is reported")
	}
}
