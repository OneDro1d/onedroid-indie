// SPDX-License-Identifier: Apache-2.0

package redact

import (
	"strings"
	"testing"
)

// The fourth check of #26: no test needed entropyTolerance. These values have exactly a rule's entropy bar in exact
// arithmetic, but their float sum in sorted order lands just below it, so without the tolerance each is kept on every
// call (mutant E1). They must be redacted, every time. All values are made up.
func TestRedactValuesExactlyOnTheEntropyBar(t *testing.T) {
	cases := []struct{ name, in, v string }{
		{"secret-assignment 3.0, counts 18 8 6 3 3 1x10", "password=ZqqZZ82ZZ53ZqwZqXZZt3RwZ3qXZw3q9M3ZZZqZLp3qnXZZZ", "ZqqZZ82ZZ53ZqwZqXZZt3RwZ3qXZw3q9M3ZZZqZLp3qnXZZZ"},
		{"secret-assignment 3.0, counts 18 6 6 4 4 2 1x8", "export DB_PASSWORD=qZM333ZZnXZXZZZpwZZtwXqZw9ZZZqq2ZZ8wZZq3393XLZqR", "qZM333ZZnXZXZZZpwZZtwXqZw9ZZZqq2ZZ8wZZq3393XLZqR"},
		{"bearer 3.0, counts 18 4 4 4 3 3 3 3 2 2 2", "Authorization: Bearer ZZpZLpLZXXwZ32qZq3XZqZZw3Zq399pXZZZnM9ZZZnMwL2ZZ", "ZZpZLpLZXXwZ32qZq3XZqZZw3Zq399pXZZZnM9ZZZnMwL2ZZ"},
		{"url-credential 2.5, counts 18 12 8 2 2 2 1 1 1 1", "postgres://app:ZZZZqq3Zqqq3ZZ39Zq3XZpq3ZLMZZZwqq3Z2ZqZXwqZZ3q93@db.local:5432/x", "ZZZZqq3Zqqq3ZZ39Zq3XZpq3ZLMZZZwqq3Z2ZqZXwqZZ3q93"},
	}
	for _, c := range cases {
		for i := 0; i < 200; i++ {
			if out := Redact(c.in); strings.Contains(out, c.v) {
				t.Errorf("%s: call %d kept the value: %q", c.name, i, out)
				break
			}
		}
	}
	// The tolerance absorbs rounding only: a larger one would redact values clearly under a rule's bar (mutants E3, E6).
	if entropyTolerance <= 0 || entropyTolerance > 1e-6 {
		t.Errorf("entropyTolerance = %g, want a rounding allowance in (0, 1e-6]", entropyTolerance)
	}
}
