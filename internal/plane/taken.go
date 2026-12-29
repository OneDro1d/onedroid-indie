// SPDX-License-Identifier: Apache-2.0

package plane

// taken.go: a run request runs once on this machine. Before its scenarios start, the request's id is written to
// <VALOR_HOME>/runs-taken/, and an id that is there is never run again. The folder is beside plane/, not in it:
// `onedroid disconnect` removes plane/, and a request must stay taken over a disconnect and a new connect.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/runset"
)

// takenKeep is how long a taken request is remembered after it expired: an expired request is refused anyway, and
// the day covers a clock that was put right in between.
const takenKeep = 24 * time.Hour

// Taken says when this machine took a run request.
type Taken struct {
	RequestID string    `json:"request_id"`
	TakenAt   time.Time `json:"taken_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// TakenDir is the folder of the taken requests.
func TakenDir(home string) string { return filepath.Join(home, "runs-taken") }

// takenPath names the file by the id's hash: ids that differ only in case are two files on every file system.
func takenPath(home, requestID string) string {
	return filepath.Join(TakenDir(home), runset.SHA256([]byte(requestID))+".json")
}

// WasTaken says whether this machine took requestID before, and when. A file that is there and cannot be read still
// says taken (with no time). An error means the folder could not be asked: the caller must not run the request.
func WasTaken(home, requestID string) (Taken, bool, error) {
	p := takenPath(home, requestID)
	if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
		return Taken{}, false, nil
	} else if err != nil {
		return Taken{}, false, err
	}
	t := Taken{RequestID: requestID}
	if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &t) != nil {
		t = Taken{RequestID: requestID}
	}
	return t, true, nil
}

// Take marks requestID as taken. Of two runners that try at once, one succeeds: first is false for the other. On an
// error nothing may be run: without the mark the same request could run again.
func Take(home, requestID string, expires, now time.Time) (first bool, err error) {
	if err := safefile.PrivateDir(TakenDir(home)); err != nil {
		return false, err
	}
	forgetTaken(home, now)
	f, err := os.OpenFile(takenPath(home, requestID), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	b, _ := json.Marshal(Taken{RequestID: requestID, TakenAt: now.UTC(), ExpiresAt: expires.UTC()})
	_, werr := f.Write(append(b, '\n'))
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		return false, fmt.Errorf("request %s: %w", requestID, err)
	}
	return true, nil
}

// forgetTaken removes the marks of requests that expired more than takenKeep ago. A mark that cannot be read is kept
// until no request made when it was written can still be valid.
func forgetTaken(home string, now time.Time) {
	des, err := os.ReadDir(TakenDir(home))
	if err != nil {
		return
	}
	for _, de := range des {
		if !de.Type().IsRegular() || !strings.HasSuffix(de.Name(), ".json") {
			continue
		}
		p := filepath.Join(TakenDir(home), de.Name())
		var t Taken
		if b, err := os.ReadFile(p); err != nil || json.Unmarshal(b, &t) != nil || t.ExpiresAt.IsZero() {
			fi, err := de.Info()
			if err != nil {
				continue
			}
			t.ExpiresAt = fi.ModTime().Add(runset.MaxLifetime + runset.MaxAhead)
		}
		if now.After(t.ExpiresAt.Add(takenKeep)) {
			os.Remove(p)
		}
	}
}

// ---------- a result the plane has not taken yet ----------

func unsentPath(home, requestID string) string {
	return filepath.Join(Dir(home), "runs", requestID+".unsent.json")
}

// KeepUnsent keeps a result's body until the plane has it, so it can be sent again without running anything.
func KeepUnsent(home, requestID string, body []byte) error {
	if err := safefile.PrivateDir(filepath.Join(Dir(home), "runs")); err != nil {
		return err
	}
	return writeAtomic(unsentPath(home, requestID), body)
}

// Unsent returns the kept body of a result the plane has not taken, if there is one.
func Unsent(home, requestID string) ([]byte, bool) {
	b, err := os.ReadFile(unsentPath(home, requestID))
	return b, err == nil && json.Valid(b)
}

// DropUnsent forgets a kept body: the plane has the result.
func DropUnsent(home, requestID string) { os.Remove(unsentPath(home, requestID)) }
