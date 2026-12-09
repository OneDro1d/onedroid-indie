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

// Prices is what one audit needs from the witness's price list: the least credits of a judged claim (the per-claim minimum
// plus the run fee, see findJudgePrice) and of one page observation (the list's "observation").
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
	return c.publicJSON(ctx, priceListPath)
}

// publicJSON fetches and decodes one of the witness's public lists (GET path on the witness's host, no key sent); the
// request is in the egress log, without a key.
func (c *Client) publicJSON(ctx context.Context, path string) (any, bool) {
	ctx, cancel := context.WithTimeout(ctx, priceTimeout)
	defer cancel()
	target := c.base.Scheme + "://" + c.base.Host + path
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
	conn := egress.Conn{TS: start.UTC(), Cmd: c.o.Cmd, Via: "https", Dest: c.base.Host, Method: http.MethodGet, Path: path,
		BytesIn: len(body), Millis: c.now().Sub(start).Milliseconds()}
	switch {
	case err != nil:
		conn.Err = listName(path) + " not read"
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

// findJudgePrice reads the price list as the witness serves it (read 3 Dec 2026) and gives the least credits one
// judge.supports claim costs. The list says a claim that calls a model is priced per claim as max(10, ceil(sum of
// usage.cost x 1.055 x 2 / US$0.001)) + the run fee 2, and that credits_per_run on the model list "is not charged per
// run"; the witness adds no "check" line for it. So the least a judged claim costs is the per-claim minimum plus the run
// fee: unlisted_models.min_per_run (else, for a list in the old shape, the top-ranked model's credits_per_run, else
// model_run, else 10) + unlisted_models.run_fee (else listed_models.run_fee, else 2) = 10 + 2 = 12 on the list read that
// day. A claim costs more when its models' reported cost passes the minimum, which the list cannot tell before the call,
// so this is a minimum, and the caller says so.
//
// A list in the old shape (check, model_run, models; no unlisted_models) is read the same way, which gives its old price
// less the check line plus the run fee: the old top model's credits_per_run (else model_run) + 2. That is one credit more
// than that list charged (check 1), on purpose: the estimate guards --max-credits, and a run refused for one credit is
// raised with a flag, while one that starts and costs more than the ceiling cannot be taken back. ok is false when the
// list names no minimum at all (none of min_per_run, model_run or a model's credits_per_run), even when it names a run
// fee, or has no object shape.
func findJudgePrice(v any) (int, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return 0, false
	}
	unlisted, _ := m["unlisted_models"].(map[string]any)
	listed, _ := m["listed_models"].(map[string]any)
	least, found := priceNumber(unlisted["min_per_run"])
	if !found {
		least, found = topModelRun(m["models"])
	}
	if !found {
		least, found = priceNumber(m["model_run"])
	}
	fee, feeFound := priceNumber(unlisted["run_fee"])
	if !feeFound {
		fee, feeFound = priceNumber(listed["run_fee"])
	}
	if !found {
		// a run fee alone is no judge price: the minimum would be assumed, and the caller says so
		return 0, false
	}
	if !feeFound {
		fee = defaultJudgeRunFee
	}
	return least + fee, true
}

const defaultJudgeRunFee = 2 // credits: the run fee when the list names a minimum but no fee

// topModelRun is the credits_per_run of the top-ranked model of an old-shape list.
func topModelRun(models any) (int, bool) {
	list, isList := models.([]any)
	if !isList {
		return 0, false
	}
	best, bestRank, found := 0, 0, false
	for _, e := range list {
		mm, isMap := e.(map[string]any)
		if !isMap {
			continue
		}
		rank, rok := priceNumber(mm["rank"])
		cpr, cok := priceNumber(mm["credits_per_run"])
		if rok && cok && (!found || rank < bestRank) {
			best, bestRank, found = cpr, rank, true
		}
	}
	return best, found
}

func priceNumber(v any) (int, bool) {
	if x, ok := v.(float64); ok && x >= 0 && x == float64(int(x)) && x < 1e9 {
		return int(x), true
	}
	return 0, false
}
