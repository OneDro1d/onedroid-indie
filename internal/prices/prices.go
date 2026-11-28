// Package prices holds Valor's public, dated list prices and prices tokens with them.
//
// Tokens are the fact; dollars are derived when a report is made. Each model has one or
// more entries, each in force from its effective_from date (UTC) until the next one, so a
// commit is priced at the price of its own date and a price change never rewrites history.
//
// The list ships in prices.json (embedded). It was seeded from the bundled list of the earlier
// PWW tool this costing logic was first written for; see NOTICE.
package prices

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

//go:embed prices.json
var embedded []byte

// Entry is one model's prices, in dollars per million tokens, from EffectiveFrom on.
type Entry struct {
	EffectiveFrom string  `json:"effective_from"`
	Input         float64 `json:"input"`
	Output        float64 `json:"output"`
	CacheRead     float64 `json:"cache_read"`
	CacheWrite5m  float64 `json:"cache_write_5m"`
	CacheWrite1h  float64 `json:"cache_write_1h"`
	// Source is the page the prices were read from (every entry names it).
	Source string `json:"source"`

	from time.Time
}

// List is a whole price list.
type List struct {
	Kind       string             `json:"kind"`
	Format     int                `json:"format"`
	Currency   string             `json:"currency"`
	Per        string             `json:"per"`
	Source     string             `json:"source"`
	SeededFrom string             `json:"seeded_from,omitempty"`
	Notes      []string           `json:"notes,omitempty"`
	Models     map[string][]Entry `json:"models"`
}

// Tokens are the counts priced: CacheWrite5m and CacheWrite1h are apart (they cost
// differently).
type Tokens struct {
	Input        int64
	Output       int64
	CacheRead    int64
	CacheWrite5m int64
	CacheWrite1h int64
}

// FastSuffix marks fast mode's price key: "<model>:fast".
const FastSuffix = ":fast"

// Key is the price key of a model in fast mode or not.
func Key(model string, fast bool) string {
	m := NormModel(model)
	if fast && !strings.HasSuffix(m, FastSuffix) {
		return m + FastSuffix
	}
	return m
}

// Price is the entry found for a model on a date.
type Price struct {
	Model string
	Entry Entry
	// Backdated: the date is before the model's first entry, so the first entry answers.
	Backdated bool
	// FastAsStandard: a fast key with no row of its own, priced at the standard row (as
	// the earlier JavaScript implementation prices fast tokens of a model with no fast price).
	FastAsStandard bool
}

// Default is the embedded list. It panics only if the embedded file is broken, which the
// tests rule out.
func Default() *List {
	l, err := Parse(embedded)
	if err != nil {
		panic(fmt.Sprintf("onedroid: embedded prices.json: %v", err))
	}
	return l
}

// Parse reads and checks a list: every model id normalised, every entry dated, no price
// negative, and each model's entries in date order with no two on one date.
func Parse(b []byte) (*List, error) {
	var l List
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	if len(l.Models) == 0 {
		return nil, errors.New("the list holds no model")
	}
	out := make(map[string][]Entry, len(l.Models))
	for m, es := range l.Models {
		nm := NormModel(m)
		if nm != m {
			return nil, fmt.Errorf("model %q is keyed as %q", m, nm)
		}
		if len(es) == 0 {
			return nil, fmt.Errorf("model %q has no entry", m)
		}
		for i := range es {
			e := &es[i]
			t, err := time.Parse("2006-01-02", e.EffectiveFrom)
			if err != nil {
				return nil, fmt.Errorf("model %q: effective_from %q is not a date like 2026-10-15", m, e.EffectiveFrom)
			}
			e.from = t
			for _, v := range []float64{e.Input, e.Output, e.CacheRead, e.CacheWrite5m, e.CacheWrite1h} {
				if v < 0 {
					return nil, fmt.Errorf("model %q on %s: a negative price", m, e.EffectiveFrom)
				}
			}
		}
		sort.SliceStable(es, func(i, j int) bool { return es[i].from.Before(es[j].from) })
		for i := 1; i < len(es); i++ {
			if es[i].from.Equal(es[i-1].from) {
				return nil, fmt.Errorf("model %q has two entries on %s", m, es[i].EffectiveFrom)
			}
		}
		out[m] = es
	}
	l.Models = out
	return &l, nil
}

// At answers the price of a price key (a model, or "<model>:fast") on a date (the date's
// UTC day counts), or false when the list has no such model. A fast key with no row of its
// own falls back to the standard row, and says so.
func (l *List) At(model string, at time.Time) (Price, bool) {
	m := NormModel(model)
	es := l.Models[m]
	fallback := false
	if len(es) == 0 && strings.HasSuffix(m, FastSuffix) {
		m = strings.TrimSuffix(m, FastSuffix)
		es = l.Models[m]
		fallback = true
	}
	if len(es) == 0 {
		return Price{}, false
	}
	p, _ := l.at(m, es, at)
	p.FastAsStandard = fallback
	return p, true
}

func (l *List) at(m string, es []Entry, at time.Time) (Price, bool) {
	day := at.UTC().Truncate(24 * time.Hour)
	if day.Before(es[0].from) {
		return Price{Model: m, Entry: es[0], Backdated: true}, true
	}
	i := sort.Search(len(es), func(i int) bool { return es[i].from.After(day) }) - 1
	return Price{Model: m, Entry: es[i]}, true
}

// Latest is the newest date any entry of the list takes effect.
func (l *List) Latest() string {
	latest := ""
	for _, es := range l.Models {
		if d := es[len(es)-1].EffectiveFrom; d > latest {
			latest = d
		}
	}
	return latest
}

// Cost is what tokens cost at an entry, in dollars. Fast mode is a row of its own
// ("<model>:fast"), so the entry already holds its prices.
func (e Entry) Cost(t Tokens) float64 {
	cache := float64(t.CacheRead)*e.CacheRead + float64(t.CacheWrite5m)*e.CacheWrite5m + float64(t.CacheWrite1h)*e.CacheWrite1h
	return (float64(t.Input)*e.Input + float64(t.Output)*e.Output + cache) / 1e6
}

// Check is what every shipped list must also hold: each entry names an
// https source page.
func (l *List) Check() error {
	for m, es := range l.Models {
		for _, e := range es {
			if !strings.HasPrefix(e.Source, "https://") {
				return fmt.Errorf("model %q on %s: no https source URL", m, e.EffectiveFrom)
			}
		}
	}
	return nil
}

var (
	reContext  = regexp.MustCompile(`\[[^\]]*\]$`)
	reProvider = regexp.MustCompile(`^(?:[a-z]{2,4}\.)?anthropic\.`)
	reVersion  = regexp.MustCompile(`-v\d+(?::\d+)?$`)
	reDated    = regexp.MustCompile(`(?:-|@)\d{8}$`)
)

// NormModel is a model id as the list keys it: lower case, without a provider's prefix
// (us.anthropic., anthropic.), a context mark ([1m]), a provider's version suffix (-v1:0)
// or a dated snapshot (-20251001 or @20251001). A ":fast" price key keeps its suffix.
func NormModel(id string) string {
	m := strings.ToLower(strings.TrimSpace(id))
	if strings.HasSuffix(m, FastSuffix) {
		return NormModel(strings.TrimSuffix(m, FastSuffix)) + FastSuffix
	}
	m = reContext.ReplaceAllString(m, "")
	m = reProvider.ReplaceAllString(m, "")
	m = reVersion.ReplaceAllString(m, "")
	m = reDated.ReplaceAllString(m, "")
	return m
}
