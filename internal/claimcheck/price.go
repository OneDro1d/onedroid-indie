// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
)

const (
	priceListPath = "/api/witness/price"
	maxPriceBody  = 1 << 20
	priceTimeout  = 15 * time.Second
)

var reJudgeKey = regexp.MustCompile(`(?i)judge`)

// JudgePrice reads the witness's price list (GET /api/witness/price on the witness's host, no key sent) and gives the
// credits one judge.supports costs: the first number under a key whose name holds "judge", as a number or as the claim_price,
// credits, price or total of an object. ok is false when the list cannot be read or names no such price; the caller then
// decides what to assume. The request is in the egress log, without a key.
func (c *Client) JudgePrice(ctx context.Context) (credits int, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, priceTimeout)
	defer cancel()
	target := c.base.Scheme + "://" + c.base.Host + priceListPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, false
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
		return 0, false
	}
	var v any
	if json.Unmarshal(body, &v) != nil {
		return 0, false
	}
	return findJudgePrice(v)
}

func findJudgePrice(v any) (int, bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if reJudgeKey.MatchString(k) {
				if n, ok := priceNumber(val); ok {
					return n, true
				}
			}
		}
		for _, val := range x {
			if n, ok := findJudgePrice(val); ok {
				return n, true
			}
		}
	case []any:
		for _, val := range x {
			if n, ok := findJudgePrice(val); ok {
				return n, true
			}
		}
	}
	return 0, false
}

func priceNumber(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		if x >= 0 && x == float64(int(x)) {
			return int(x), true
		}
	case map[string]any:
		for _, k := range []string{"claim_price", "credits", "price", "total"} {
			if n, ok := priceNumber(x[k]); ok {
				return n, true
			}
		}
	}
	return 0, false
}
