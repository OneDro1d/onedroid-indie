// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
)

const (
	priceListPath = "/api/witness/price"
	maxPriceBody  = 1 << 20
	priceTimeout  = 15 * time.Second
)

// JudgePrice reads the witness's price list (GET /api/witness/price on the witness's host, no key sent) and gives the
// least credits one judge.supports with one model costs (see findJudgePrice). ok is false when the list cannot be read
// or does not have that shape; the caller then decides what to assume. The request is in the egress log, without a key.
func (c *Client) JudgePrice(ctx context.Context) (credits int, ok bool) {
	v, ok := c.priceList(ctx)
	if !ok {
		return 0, false
	}
	return findJudgePrice(v)
}

// Prices is what one audit needs from the witness's price list: the credits of a judged claim (a quote check plus the top
// model's run, see findJudgePrice) and of one page observation (the list's "observation").
type Prices struct {
	Judge            int
	JudgeKnown       bool // the list gave a judge price; false: Judge is 0 and the caller assumes one
	Observation      int
	ObservationKnown bool
}

// Prices reads the same list as JudgePrice, for the judge price and the observation price. ok is false when the list
// cannot be read.
func (c *Client) Prices(ctx context.Context) (Prices, bool) {
	v, ok := c.priceList(ctx)
	if !ok {
		return Prices{}, false
	}
	var p Prices
	p.Judge, p.JudgeKnown = findJudgePrice(v)
	if m, isMap := v.(map[string]any); isMap {
		p.Observation, p.ObservationKnown = priceNumber(m["observation"])
	}
	return p, true
}

// ReadPrices reads the price list with no key: the list is public and no key is sent, so a person who has not stored a
// key yet is still shown what an audit costs before it starts.
func ReadPrices(ctx context.Context, o Options) (Prices, bool) {
	u, err := checkURL(o.URL)
	if err != nil {
		return Prices{}, false
	}
	return (&Client{o: o, base: u}).Prices(ctx)
}

// priceList fetches and decodes the list; the request is in the egress log, without a key.
func (c *Client) priceList(ctx context.Context) (any, bool) {
	ctx, cancel := context.WithTimeout(ctx, priceTimeout)
	defer cancel()
	target := c.base.Scheme + "://" + c.base.Host + priceListPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", "onedroid-indie/"+c.o.Version)
	client := &http.Client{}
	if c.o.HTTP != nil {
		cp := *c.o.HTTP
		client = &cp
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	start := c.now()
	res, err := client.Do(req)
	var body []byte
	status := 0
	if err == nil {
		status = res.StatusCode
		body, err = io.ReadAll(io.LimitReader(res.Body, maxPriceBody))
		res.Body.Close()
	}
	conn := egress.Conn{TS: start.UTC(), Cmd: c.o.Cmd, Via: "https", Dest: c.base.Host, Method: http.MethodGet, Path: priceListPath,
		BytesIn: len(body), Millis: c.now().Sub(start).Milliseconds()}
	switch {
	case err != nil:
		conn.Err = "price list not read"
	case status != http.StatusOK:
		conn.Err = fmt.Sprintf("HTTP %d", status)
	}
	egress.Append(c.o.Home, conn)
	if conn.Err != "" {
		return nil, false
	}
	var v any
	if json.Unmarshal(body, &v) != nil {
		return nil, false
	}
	return v, true
}

// findJudgePrice reads the price list as the witness serves it (checked 29 Nov 2026): {"check": 1, "model_run": 10,
// "models": [{"rank": 1, "credits_per_run": 10, ...}, ...]}. Indie asks judge.supports for one model (options.models
// {count: 1}), the top-ranked one, so one judged claim costs check + that model's credits_per_run; with no model listed,
// check + model_run. A listed run can cost more when its upstream cost is higher (the list's listed_models rule): this
// is the minimum, which is what the list can tell before the call.
func findJudgePrice(v any) (int, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return 0, false
	}
	check, ok := priceNumber(m["check"])
	if !ok {
		return 0, false
	}
	if models, isList := m["models"].([]any); isList {
		best, bestRank := -1, 0
		for _, e := range models {
			mm, isMap := e.(map[string]any)
			if !isMap {
				continue
			}
			rank, rok := priceNumber(mm["rank"])
			cpr, cok := priceNumber(mm["credits_per_run"])
			if rok && cok && (best < 0 || rank < bestRank) {
				best, bestRank = cpr, rank
			}
		}
		if best >= 0 {
			return check + best, true
		}
	}
	if run, ok := priceNumber(m["model_run"]); ok {
		return check + run, true
	}
	return 0, false
}

func priceNumber(v any) (int, bool) {
	if x, ok := v.(float64); ok && x >= 0 && x == float64(int(x)) && x < 1e9 {
		return int(x), true
	}
	return 0, false
}
