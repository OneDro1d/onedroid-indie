package claimcheck

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// A rate limit (HTTP 429) is a refusal before any work: nothing was checked, kept, shared or charged. So the call is sent
// again after the wait the witness names ("retry after N s"), longer each time, at most maxRateRetries times and never
// past ctx. A claim_check resend carries the same idempotency key, so it can never make a second record.
const (
	maxRateRetries = 5
	maxRateWait    = 30 * time.Second
)

var retryAfterRe = regexp.MustCompile(`retry after (\d+) ?s`)

// rateLimited reports whether err is a rate limit, and the wait it names (1 s when it names none).
func rateLimited(err error) (time.Duration, bool) {
	var se *ServiceError
	if !errors.As(err, &se) || (se.Status != http.StatusTooManyRequests && se.Code != "rate_limited") {
		return 0, false
	}
	wait := time.Second
	if m := retryAfterRe.FindStringSubmatch(se.Message); m != nil {
		if n, e := strconv.Atoi(m[1]); e == nil && n > 0 {
			wait = time.Duration(n) * time.Second
		}
	}
	return wait, true
}

// sleep waits d, or until ctx ends.
func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.wait != nil {
		return c.wait(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// withRateRetry runs f, and runs it again after a rate limit. The last error is returned as it came.
func (c *Client) withRateRetry(ctx context.Context, f func() error) error {
	for try := 0; ; try++ {
		err := f()
		wait, limited := rateLimited(err)
		if !limited || try >= maxRateRetries {
			return err
		}
		wait *= time.Duration(try + 1)
		if wait > maxRateWait {
			wait = maxRateWait
		}
		if c.sleep(ctx, wait) != nil {
			return err
		}
	}
}
