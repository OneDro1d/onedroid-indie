// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/internal/prices"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/report"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

// repoTops resolves each --repo PATH to its repository's top folder, each repository once.
func repoTops(paths []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		top, err := gitx.Run(abs, "rev-parse", "--show-toplevel")
		if err != nil {
			return nil, fmt.Errorf("--repo %s: not a git repository", p)
		}
		if !seen[top] {
			seen[top] = true
			out = append(out, top)
		}
	}
	return out, nil
}

// reportUsage is `report --by day|session`: the recorded sessions' transcripts, priced at list price.
func reportUsage(by string, asJSON bool, csvOut string, stdout, stderr io.Writer) int {
	list, err := recorder.Sessions(recorder.Store{Dir: recorder.Home()})
	if err != nil {
		fmt.Fprintln(stderr, "onedroid report: the record could not be read:", err)
		return 1
	}
	ids := make([]string, 0, len(list))
	for _, s := range list {
		ids = append(ids, s.ID)
	}
	b, err := report.ReadUsage(ids, transcript.Roots(), prices.Default()).Breakdown(by)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid report:", err)
		return 2
	}
	return writeBreakdown(b, asJSON, csvOut, stdout, stderr)
}

// writeBreakdown writes a grouped report the way writeReport writes the default one.
func writeBreakdown(b report.Breakdown, asJSON bool, csvOut string, stdout, stderr io.Writer) int {
	if csvOut != "" {
		var w io.Writer = stdout
		if csvOut != "-" {
			f, err := os.Create(csvOut)
			if err != nil {
				fmt.Fprintln(stderr, "onedroid:", err)
				return 1
			}
			defer f.Close()
			w = f
		}
		if err := b.CSV(w); err != nil {
			fmt.Fprintln(stderr, "onedroid:", err)
			return 1
		}
		if csvOut == "-" {
			return 0
		}
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(b)
		return 0
	}
	b.Text(stdout)
	return 0
}
