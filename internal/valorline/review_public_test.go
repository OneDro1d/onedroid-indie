package valorline

import (
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

// A ticket or model outside [A-Za-z0-9._:#-] is not a Valor line (review 26 Oct, "before the
// repo goes public").
func TestParseRefusesUnsafeTicketAndModel(t *testing.T) {
	for _, msg := range []string{
		"Valor: id=A ticket=@team model=claude-opus-5-5 in=1 out=0 cr=0 cw5=0 cw1h=0",
		"Valor: id=A ticket==HYPERLINK(x) model=claude-opus-5-5 in=1 out=0 cr=0 cw5=0 cw1h=0",
		"Valor: id=A ticket=CAT-1 model=m|x in=1 out=0 cr=0 cw5=0 cw1h=0",
		"Valor: id=A ticket=CAT-1 model=![x](http://e.example/p) in=1 out=0 cr=0 cw5=0 cw1h=0",
	} {
		if got := Parse(msg); len(got) != 0 {
			t.Errorf("%q parsed: %v", msg, got)
		}
	}
	ok := "Valor: id=A ticket=#12 model=claude-opus-5-5:fast in=1 out=0 cr=0 cw5=0 cw1h=0"
	if got := Parse(ok); len(got) != 1 {
		t.Errorf("%q: %v", ok, got)
	}
}

// What Valor writes it can read back: an unsafe ticket goes to the no-ticket bucket, and an
// unsafe model keeps its spend under a safe name.
func TestLinesWritesOnlySafeFields(t *testing.T) {
	ls := Lines("A", "x|y", map[string]transcript.Tokens{"model with space": tk(3, 0, 0, 0, 0)})
	if len(ls) != 1 || ls[0].Ticket != NoTicket {
		t.Fatalf("ticket: %v", ls)
	}
	back := Parse(ls[0].String())
	if len(back) != 1 || back[0].Tokens.Input != 3 {
		t.Errorf("the written line does not read back: %q -> %v", ls[0].String(), back)
	}
}
