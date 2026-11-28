package transcript

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// The store writes compactly (files by folder, "read to the end" as a bare offset) and reads
// both that and the plain form older versions wrote.
func TestStoreCompactRoundTrip(t *testing.T) {
	s := NewStore()
	s.Files[`C:\h\.claude\projects\p\a.jsonl`] = &FileState{Offset: 10, Size: 10}
	s.Files[`C:\h\.claude\projects\p\s\subagents\agent-x.jsonl`] = &FileState{Offset: 5, Size: 9}
	s.Files["/home/u/.claude/projects/p/b.jsonl"] = &FileState{Offset: 7, Size: 7, Turn: 2, Sticky: []string{"c:/r"}}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"files"`) || !strings.Contains(string(b), `"a.jsonl":10`) {
		t.Errorf("not compact: %s", b)
	}
	var back Store
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Files, back.Files) {
		t.Errorf("round trip:\n%+v\n%+v", s.Files, back.Files)
	}
	old := `{"files":{"/p/a.jsonl":{"offset":3,"size":4}}}`
	var o Store
	if err := json.Unmarshal([]byte(old), &o); err != nil || o.Files["/p/a.jsonl"] == nil || o.Files["/p/a.jsonl"].Offset != 3 || o.Files["/p/a.jsonl"].Size != 4 {
		t.Errorf("plain form: %+v %v", o.Files, err)
	}
}
