package report

import (
	"sort"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/prices"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

// UsageMsg is one assistant message of a recorded session, priced at list price on its own UTC day.
type UsageMsg struct {
	Session string
	Day     string // UTC, 2006-01-02; "unknown" when the line carried no time
	Model   string
	Tokens  transcript.Tokens
	USD     *float64 // nil: the model is not in the price list
}

// Usage is what the transcripts of the recorded sessions say was spent: per message, so it can be
// grouped per day or per session. Every dollar here is a list-price estimate.
type Usage struct {
	Msgs     []UsageMsg
	Total    Group
	Sessions []string // the recorded sessions asked for
	Missing  []string // recorded sessions whose transcript was not found under any root
	Unpriced []string // models not in the price list
	PricesOf string
}

// ReadUsage reads the transcripts (a session's own file and its sub-agents') of the recorded
// sessions from the Claude Code projects folders in roots. A transcript of a session that was not
// recorded is not read. Only counts, model and time are kept; text is never decoded.
func ReadUsage(sessions []string, roots []string, pl *prices.List) Usage {
	u := Usage{Sessions: sessions, PricesOf: pl.Latest(), Total: Group{Name: "total"}}
	files := map[string][]transcript.File{}
	for _, root := range roots {
		for _, f := range transcript.List(root) {
			files[f.Session] = append(files[f.Session], f)
		}
	}
	unpriced := map[string]bool{}
	for _, id := range sessions {
		fs := files[id]
		if len(fs) == 0 {
			u.Missing = append(u.Missing, id)
			continue
		}
		sort.Slice(fs, func(i, j int) bool { return fs[i].Path < fs[j].Path })
		for _, f := range fs {
			res, err := transcript.ReadFile(f, &transcript.FileState{}, transcript.Options{Final: true})
			if err != nil {
				continue
			}
			for _, m := range res.Messages {
				msg := UsageMsg{Session: id, Day: "unknown", Model: m.Model, Tokens: m.Tokens}
				at := m.At
				if !at.IsZero() {
					msg.Day = at.UTC().Format("2006-01-02")
				} else {
					at = time.Now()
				}
				if p, ok := pl.At(prices.Key(m.Model, m.Fast), at); ok {
					k := m.Tokens
					usd := p.Entry.Cost(prices.Tokens{Input: k.Input, Output: k.Output, CacheRead: k.CacheRead, CacheWrite5m: k.CacheWrite5m, CacheWrite1h: k.CacheWrite1h})
					msg.USD = &usd
				} else {
					unpriced[m.Model] = true
				}
				u.Msgs = append(u.Msgs, msg)
				addMsg(&u.Total, msg)
			}
		}
	}
	for m := range unpriced {
		u.Unpriced = append(u.Unpriced, m)
	}
	sort.Strings(u.Unpriced)
	sort.Strings(u.Missing)
	return u
}

func addMsg(g *Group, m UsageMsg) {
	g.Tokens.Add(m.Tokens)
	g.Lines++
	if m.USD != nil {
		g.USD += *m.USD
	} else {
		g.Unpriced = true
	}
}

// ByDay totals per UTC day, oldest first.
func (u Usage) ByDay() []Group {
	by := map[string]*Group{}
	for _, m := range u.Msgs {
		addMsg(get(by, m.Day), m)
	}
	out := sorted(by)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// BySession totals per recorded session, dearest first.
func (u Usage) BySession() []Group {
	by := map[string]*Group{}
	for _, m := range u.Msgs {
		addMsg(get(by, m.Session), m)
	}
	return sorted(by)
}
