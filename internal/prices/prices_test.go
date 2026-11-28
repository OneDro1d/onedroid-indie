package prices

import (
	"math"
	"strings"
	"testing"
	"time"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func day(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestNormModel(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"claude-opus-5-5", "claude-opus-5-5"},
		{"Claude-Opus-5-5", "claude-opus-5-5"},
		{"claude-haiku-4-5-20251001", "claude-haiku-4-5"},
		{"claude-sonnet-4-5@20250929", "claude-sonnet-4-5"},
		{"us.anthropic.claude-sonnet-4-5-20250929-v1:0", "claude-sonnet-4-5"},
		{"anthropic.claude-opus-4-6-v1", "claude-opus-4-6"},
		{"claude-opus-5-5[1m]", "claude-opus-5-5"},
		{"  claude-fable-5  ", "claude-fable-5"},
		{"<synthetic>", "<synthetic>"},
		{"", ""},
	} {
		if got := NormModel(c.in); got != c.want {
			t.Errorf("NormModel(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestEmbeddedList(t *testing.T) {
	l := Default()
	if l.Currency != "USD" || l.Per != "1M tokens" {
		t.Fatalf("currency/per = %q/%q", l.Currency, l.Per)
	}
	// Seeded from the earlier implementation's bundled list (list of 2026-10-15).
	for _, c := range []struct {
		model                  string
		in, out, cr, cw5, cw1h float64
		fastIn, fastOut        float64
	}{
		{"claude-opus-5-5", 4, 20, 0.2, 5, 8, 8, 40},
		{"claude-opus-4-8", 5, 25, 0.5, 6.25, 10, 10, 50},
		{"claude-sonnet-5-5", 2, 10, 0.1, 2.5, 4, 0, 0},
		{"claude-haiku-5-5", 0.1, 0.5, 0.01, 0.125, 0.2, 0, 0},
		{"claude-fable-5-1", 10, 50, 0.25, 12.5, 20, 0, 0},
		// The live run of 23 Nov (demo/live.sh --model all) showed Fable as "unpriced": no row for claude-fable-5-2.
		{"claude-fable-5-2", 8, 40, 0.2, 10, 16, 16, 80},
		{"claude-mythos-5-2", 8, 40, 0.2, 10, 16, 16, 80},
	} {
		p, ok := l.At(c.model, day("2026-10-21T12:00:00Z"))
		if !ok {
			t.Fatalf("%s: not in the list", c.model)
		}
		e := p.Entry
		if e.Input != c.in || e.Output != c.out || e.CacheRead != c.cr || e.CacheWrite5m != c.cw5 || e.CacheWrite1h != c.cw1h {
			t.Errorf("%s: got %+v", c.model, e)
		}
		// Fast mode is a price key of its own: "<model>:fast", a row of its own.
		f, ok := l.At(Key(c.model, true), day("2026-10-21T12:00:00Z"))
		if c.fastIn > 0 {
			k := c.fastIn / c.in
			fe := f.Entry
			if !ok || f.FastAsStandard || fe.Input != c.fastIn || fe.Output != c.fastOut || !near(fe.CacheRead, c.cr*k) || !near(fe.CacheWrite5m, c.cw5*k) || !near(fe.CacheWrite1h, c.cw1h*k) {
				t.Errorf("%s:fast = %+v (fallback %v)", c.model, fe, f.FastAsStandard)
			}
		} else if !ok || !f.FastAsStandard || f.Entry.Input != c.in {
			t.Errorf("%s:fast with no row of its own must fall back to the standard row: %+v", c.model, f)
		}
	}
	// Decided 2026-10-22: the published price wins (Claude Code's table says 0.20).
	p, _ := l.At("claude-sonnet-5-5", day("2026-10-21T00:00:00Z"))
	if p.Entry.CacheRead != 0.1 || !strings.Contains(p.Entry.Source, "pricing") {
		t.Errorf("sonnet 5.5 = %+v", p.Entry)
	}
	if err := l.Check(); err != nil {
		t.Error(err)
	}
	if Key("claude-opus-5-5-20261001", true) != "claude-opus-5-5:fast" || Key("claude-opus-5-5:fast", true) != "claude-opus-5-5:fast" || NormModel("Claude-Opus-5-5-20261001:FAST") != "claude-opus-5-5:fast" {
		t.Error("Key / NormModel of a fast key")
	}
	if l.Latest() != "2026-11-23" { // the Fable 5.2 and Mythos 5.2 rows
		t.Errorf("Latest = %q", l.Latest())
	}
}

func TestAtIsDated(t *testing.T) {
	l, err := Parse([]byte(`{"currency":"USD","per":"1M tokens","models":{"m":[
		{"effective_from":"2026-11-01","input":2,"output":0,"cache_read":0,"cache_write_5m":0,"cache_write_1h":0},
		{"effective_from":"2026-10-01","input":1,"output":0,"cache_read":0,"cache_write_5m":0,"cache_write_1h":0},
		{"effective_from":"2026-12-01","input":3,"output":0,"cache_read":0,"cache_write_5m":0,"cache_write_1h":0}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		at        string
		input     float64
		backdated bool
	}{
		{"2026-09-30T23:59:59Z", 1, true},
		{"2026-10-01T00:00:00Z", 1, false},
		{"2026-10-31T23:59:59Z", 1, false},
		{"2026-11-01T00:00:00Z", 2, false},
		{"2026-11-01T00:30:00+02:00", 1, false}, // 31 Oct 22:30 UTC
		{"2026-12-24T10:00:00Z", 3, false},
	} {
		p, ok := l.At("M-20260101", day(c.at))
		if !ok || p.Entry.Input != c.input || p.Backdated != c.backdated {
			t.Errorf("At(%s) = %+v ok=%v, want input %v backdated %v", c.at, p, ok, c.input, c.backdated)
		}
	}
	if _, ok := l.At("nobody", time.Now()); ok {
		t.Error("an unknown model is not priced")
	}
}

func TestParseRefuses(t *testing.T) {
	for name, src := range map[string]string{
		"not json":       `{`,
		"no model":       `{"models":{}}`,
		"unnormalised":   `{"models":{"Claude-X":[{"effective_from":"2026-10-01","input":1,"output":1,"cache_read":0,"cache_write_5m":0,"cache_write_1h":0}]}}`,
		"no entry":       `{"models":{"x":[]}}`,
		"bad date":       `{"models":{"x":[{"effective_from":"21.10.2026","input":1,"output":1,"cache_read":0,"cache_write_5m":0,"cache_write_1h":0}]}}`,
		"negative":       `{"models":{"x":[{"effective_from":"2026-10-01","input":-1,"output":1,"cache_read":0,"cache_write_5m":0,"cache_write_1h":0}]}}`,
		"two on one day": `{"models":{"x":[{"effective_from":"2026-10-01","input":1,"output":1,"cache_read":0,"cache_write_5m":0,"cache_write_1h":0},{"effective_from":"2026-10-01","input":2,"output":1,"cache_read":0,"cache_write_5m":0,"cache_write_1h":0}]}}`,
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Vectors after the earlier implementation's cost tests and its tokensCost: 1-hour writes at their own
// price, fast mode scaling the cache prices.
func TestCost(t *testing.T) {
	opus := Entry{Input: 4, Output: 20, CacheRead: 0.2, CacheWrite5m: 5, CacheWrite1h: 8}
	opusFast := Entry{Input: 8, Output: 40, CacheRead: 0.4, CacheWrite5m: 10, CacheWrite1h: 16}
	sonnet := Entry{Input: 2, Output: 10, CacheRead: 0.1, CacheWrite5m: 2.5, CacheWrite1h: 4}
	for _, c := range []struct {
		name string
		e    Entry
		tok  Tokens
		want float64
	}{
		{"one million input", opus, Tokens{Input: 1e6}, 4},
		{"one million output", opus, Tokens{Output: 1e6}, 20},
		{"cache read", opus, Tokens{CacheRead: 1e6}, 0.2},
		{"5m write", opus, Tokens{CacheWrite5m: 1e6}, 5},
		{"1h write", opus, Tokens{CacheWrite1h: 1e6}, 8},
		{"mixed", opus, Tokens{Input: 12034, Output: 8811, CacheRead: 402113, CacheWrite5m: 7000, CacheWrite1h: 13110},
			(12034*4 + 8811*20 + 402113*0.2 + 7000*5 + 13110*8) / 1e6},
		{"fast row: doubled input and output, cache scaled by 2", opusFast, Tokens{Input: 1e6, Output: 1e6, CacheRead: 1e6, CacheWrite5m: 1e6, CacheWrite1h: 1e6},
			8 + 40 + (0.2+5+8)*2},
		{"zero", sonnet, Tokens{}, 0},
	} {
		if got := c.e.Cost(c.tok); !near(got, c.want) {
			t.Errorf("%s: cost = %v, want %v", c.name, got, c.want)
		}
	}
}
