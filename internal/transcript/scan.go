package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Store is the reading state of every file, kept between runs (see internal/mark).
type Store struct {
	Files map[string]*FileState `json:"files"`
}

// NewStore is an empty store.
func NewStore() *Store { return &Store{Files: map[string]*FileState{}} }

// ScanResult is what one scan over the roots gave.
type ScanResult struct {
	Messages  []Message
	Partial   bool // the deadline stopped it; the next scan resumes where it stopped
	FilesSeen int
	FilesRead int
	Bytes     int64
	Skips     Skips
	Errors    int // files that could not be read (left for the next scan)
}

// Scan reads every transcript under the roots from its kept offset. A file not in the
// store and last written before opt.Since is not opened. Files are read in path order;
// the deadline is checked between files and inside each one.
func Scan(roots []string, st *Store, opt Options) ScanResult {
	if st.Files == nil {
		st.Files = map[string]*FileState{}
	}
	var res ScanResult
	var files []File
	for _, r := range roots {
		files = append(files, List(r)...)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	res.FilesSeen = len(files)
	for _, f := range files {
		if !opt.Deadline.IsZero() && time.Now().After(opt.Deadline) {
			res.Partial = true
			break
		}
		size, mtime := f.Size, f.MTime
		if !f.Stat {
			info, err := os.Stat(f.Path)
			if err != nil {
				continue
			}
			size, mtime = info.Size(), info.ModTime()
		}
		fs := st.Files[f.Path]
		if fs == nil {
			if !opt.Since.IsZero() && mtime.Before(opt.Since) {
				continue
			}
			fs = &FileState{}
		}
		// The stat-only pass: nothing appended since the kept offset, nothing open: not opened.
		if size == fs.Offset && !(opt.Final && len(fs.Open) > 0) {
			st.Files[f.Path] = fs
			continue
		}
		r, err := ReadFile(f, fs, opt)
		if err != nil {
			res.Errors++
			continue
		}
		st.Files[f.Path] = fs
		res.FilesRead++
		res.Bytes += r.Bytes
		res.Skips.add(r.Skips)
		res.Messages = append(res.Messages, r.Messages...)
		if r.Partial {
			res.Partial = true
			break
		}
	}
	return res
}

// LoadStore reads a store from a file; a missing or unreadable file is an empty store.
func LoadStore(path string) *Store {
	b, err := os.ReadFile(path)
	if err != nil {
		return NewStore()
	}
	var s Store
	if json.Unmarshal(b, &s) != nil || s.Files == nil {
		return NewStore()
	}
	return &s
}

// SaveStore writes a store atomically (a temporary file renamed over the old one).
func SaveStore(path string, s *Store) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return safefile.WriteAtomic(path, b, 0o600) // a random temp file: a link at a fixed ".tmp" is never followed
}

// ---------- the store on disk ----------

// The store is written compactly (it is in mark.json, pending.json, scan.json and every
// commit's start, on every commit): files grouped by folder, and a file whose state is
// only "read to the end" written as its offset alone. With 1,800 transcripts this is about
// a quarter of the plain form. The plain form ({"files": {path: state}}) still reads.
type storeDisk struct {
	Version int                                   `json:"v,omitempty"`
	Dirs    map[string]map[string]json.RawMessage `json:"dirs,omitempty"`
	Files   map[string]*FileState                 `json:"files,omitempty"`
}

func plainState(fs *FileState) bool {
	return fs.Size == fs.Offset && len(fs.Open) == 0 && len(fs.Done) == 0 && fs.Turn == 0 && len(fs.Turns) == 0 && len(fs.Sticky) == 0
}

// MarshalJSON writes the compact form.
func (s Store) MarshalJSON() ([]byte, error) {
	d := storeDisk{Version: 3, Dirs: map[string]map[string]json.RawMessage{}}
	for p, fs := range s.Files {
		if fs == nil {
			continue
		}
		i := strings.LastIndexAny(p, `/\`)
		dir, base := p[:i+1], p[i+1:]
		var raw []byte
		var err error
		if plainState(fs) {
			raw = strconv.AppendInt(nil, fs.Offset, 10)
		} else if raw, err = json.Marshal(fs); err != nil {
			return nil, err
		}
		if d.Dirs[dir] == nil {
			d.Dirs[dir] = map[string]json.RawMessage{}
		}
		d.Dirs[dir][base] = raw
	}
	return json.Marshal(d)
}

// UnmarshalJSON reads the compact form or the plain one.
func (s *Store) UnmarshalJSON(b []byte) error {
	var d storeDisk
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	s.Files = d.Files
	if s.Files == nil {
		s.Files = map[string]*FileState{}
	}
	for dir, files := range d.Dirs {
		for base, raw := range files {
			fs := &FileState{}
			if len(raw) > 0 && raw[0] != '{' {
				n, err := strconv.ParseInt(string(raw), 10, 64)
				if err != nil {
					return err
				}
				fs.Offset, fs.Size = n, n
			} else if err := json.Unmarshal(raw, fs); err != nil {
				return err
			}
			s.Files[dir+base] = fs
		}
	}
	return nil
}
