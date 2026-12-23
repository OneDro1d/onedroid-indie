// SPDX-License-Identifier: Apache-2.0

package egress

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Run is one program the kit ran at the user's request (Syft, Cosign, Semgrep), with its network features off. A run is not
// a connection, so it is kept in its own file, <VALOR_HOME>/programs.jsonl, and "The kit opened no connections" (P1)
// stays true when only programs ran.
type Run struct {
	TS   time.Time `json:"ts"`
	Cmd  string    `json:"cmd"`
	Text string    `json:"text"` // "ran syft (no network features)", "ran cosign (no transparency log)"
}

// ProgramsPath is the programs log's file in a store directory.
func ProgramsPath(home string) string { return filepath.Join(home, "programs.jsonl") }

// AppendRun adds one line to the programs log.
func AppendRun(home string, r Run) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return safefile.Append(ProgramsPath(home), append(b, '\n'))
}

// ReadRuns returns the programs log's lines, oldest first; none when there is no log.
func ReadRuns(home string) ([]Run, error) {
	f, err := os.Open(ProgramsPath(home))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Run
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		var r Run
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return out, fmt.Errorf("%s line %d: %v", ProgramsPath(home), n, err)
		}
		out = append(out, r)
	}
	return out, sc.Err()
}
