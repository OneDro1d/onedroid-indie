package valorline

import (
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

func tk(in, out, cr, cw5, cw1h int64) transcript.Tokens {
	return transcript.Tokens{Input: in, Output: out, CacheRead: cr, CacheWrite5m: cw5, CacheWrite1h: cw1h}
}

func TestStringAndParse(t *testing.T) {
	l := Line{ID: "01JBX", Ticket: "ABC-123", Model: "claude-opus-5-5:fast", Tokens: tk(2100, 900, 50000, 0, 4000)}
	want := "Valor: id=01JBX ticket=ABC-123 model=claude-opus-5-5:fast in=2100 out=900 cr=50000 cw5=0 cw1h=4000"
	if l.String() != want {
		t.Fatalf("String = %q", l.String())
	}
	if (Line{ID: "x", Model: "m"}).String() != "Valor: id=x ticket=- model=m in=0 out=0 cr=0 cw5=0 cw1h=0" {
		t.Error("no ticket is -")
	}
	// Anywhere in a message: a squash's list marks, CRLF, a later field, junk lines.
	msg := "Squashed (#12)\n\n* first\n\n  Valor: id=A ticket=T-1 model=m1 in=1 out=2 cr=3 cw5=4 cw1h=5\r\n" +
		"* second\nValor: id=B ticket=- model=m2 in=10 out=0 cr=0 cw5=0 cw1h=0 v=2\n" +
		"Valor: id=C model=m3 in=x out=1\n" + // not a whole number: not a line
		"Valor: ticket=T model=m4 in=1\n" + // no id: not a line
		"See Valor: id=D model=m5 in=1\n" // not at a line start
	got := Parse(msg)
	if len(got) != 2 || got[0].ID != "A" || got[0].Tokens != tk(1, 2, 3, 4, 5) || got[1].Ticket != NoTicket || got[1].Tokens.Input != 10 {
		t.Fatalf("Parse = %+v", got)
	}
}

func TestDedupe(t *testing.T) {
	a := Line{ID: "A", Model: "m", Tokens: tk(1, 1, 0, 0, 0)}
	a2 := Line{ID: "A", Model: "m", Tokens: tk(5, 5, 0, 0, 0)} // amended copy: larger
	b := Line{ID: "A", Model: "n", Tokens: tk(1, 0, 0, 0, 0)}
	got := Dedupe([]Line{a, b, a, a2})
	if len(got) != 2 || got[0].Tokens.Input != 5 || got[1].Model != "n" {
		t.Errorf("Dedupe = %+v", got)
	}
}

func TestInsert(t *testing.T) {
	ls := []Line{{ID: "X", Ticket: "T-1", Model: "m", Tokens: tk(1, 2, 3, 4, 5)}}
	v := ls[0].String()
	for _, c := range []struct{ name, msg, want string }{
		{"subject only", "fix: x\n", "fix: x\n\n" + v + "\n"},
		{"no newline", "fix: x", "fix: x\n\n" + v + "\n"},
		{"body", "fix: x\n\nbody line\n", "fix: x\n\nbody line\n\n" + v + "\n"},
		{"trailer block: before the first trailer", "fix: x\n\nbody\n\nCo-Authored-By: A <a@b>\n",
			"fix: x\n\nbody\n\n" + v + "\nCo-Authored-By: A <a@b>\n"},
		{"editor buffer: above the comments", "fix: x\n\n# Please enter the commit message\n# On branch main\n",
			"fix: x\n\n" + v + "\n\n# Please enter the commit message\n# On branch main\n"},
		{"a subject that looks like a trailer is not a trailer block", "docs: x\n", "docs: x\n\n" + v + "\n"},
	} {
		if got := Insert(c.msg, ls, "#"); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestStripAndReplace(t *testing.T) {
	old := Line{ID: "X", Model: "m", Tokens: tk(1, 0, 0, 0, 0)}
	msg := Insert("fix: x\n\nbody\n\nCo-Authored-By: A <a@b>\n", []Line{old}, "#")
	msg = Insert(msg, []Line{{ID: "Y", Model: "n"}}, "#")
	s := Strip(msg)
	if strings.Contains(s, "Valor:") || s != "fix: x\n\nbody\n\nCo-Authored-By: A <a@b>\n" {
		t.Errorf("Strip = %q", s)
	}
	// A paragraph of only Valor lines goes with them.
	s = Strip("fix\n\nValor: id=A model=m in=1\n\nend\n")
	if s != "fix\n\nend\n" {
		t.Errorf("Strip paragraph = %q", s)
	}
	if Strip("plain\n") != "plain\n" {
		t.Error("nothing to strip")
	}
}

func TestHasText(t *testing.T) {
	for _, c := range []struct {
		msg      string
		verbatim bool
		want     bool
	}{
		{"", false, false},
		{"\n\n# Please enter\n#\n", false, false},
		{"Valor: id=A model=m in=1\n# x\n", false, false},
		{"fix\n# x\n", false, true},
		{"#123 fix\n", true, true}, // -m keeps it
		{"#123 fix\n", false, false},
		{"   \n", true, false},
	} {
		if got := HasText(c.msg, "#", c.verbatim); got != c.want {
			t.Errorf("HasText(%q, %v) = %v", c.msg, c.verbatim, got)
		}
	}
}

func TestLinesAndID(t *testing.T) {
	ls := Lines("I", "", map[string]transcript.Tokens{"b": tk(1, 0, 0, 0, 0), "a": tk(0, 1, 0, 0, 0), "z": {}})
	if len(ls) != 2 || ls[0].Model != "a" || ls[1].Model != "b" || ls[0].Ticket != "" {
		t.Errorf("Lines = %+v", ls)
	}
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	a, b := NewID(now), NewID(now)
	if len(a) != 26 || a == b || a[:10] != b[:10] || strings.Trim(a, crockford) != "" {
		t.Errorf("NewID: %q %q", a, b)
	}
	if NewID(now.Add(time.Hour)) <= a {
		t.Error("ids sort by time")
	}
	if !HasID("x\n\n"+Line{ID: a, Model: "m"}.String()+"\n", a) || HasID("x", a) {
		t.Error("HasID")
	}
}
