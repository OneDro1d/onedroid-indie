// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// failedRow marks a proven row that says all tests pass when the test run it cites failed (internal/verdict/failedrow.go).
// The pointer only proves that the command ran and printed that output.
func failedRow(l auditLine, row claims.Checked, v *verdict.Verdict, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput) auditLine {
	if l.Mark != markGreen || v == nil {
		return l
	}
	var ids []string
	for _, raw := range row.Evidence {
		var p pointer
		if json.Unmarshal(raw, &p) == nil && p.Command != "" {
			ids = append(ids, citedRun(p, entries, upTo, dir, outs))
		}
	}
	why, disproven := v.FailedRun(ids, row.Text, row.ExpectValue() == "pass")
	if why == "" {
		return l
	}
	l.Mark, l.Why, l.Prove = markOrange, why, "say in the claim what that run showed, or make the tests pass, run them again and cite the new run"
	if disproven {
		l.Mark = markRed
	}
	return l
}
