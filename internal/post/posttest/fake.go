// Package posttest is a GitHub stand-in for tests of onedroid post.
package posttest

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Fake is a GitHub with one PR, for tests. Comments are the signed-in account's (Login, "dev"
// by default); Others are comments by other accounts, keyed by id, with their author.
type Fake struct {
	Calls    []string
	Comments map[int64]string
	Others   map[int64]Comment
	Login    string
	next     int64
}

// Comment is a comment by another account.
type Comment struct {
	Author string
	Body   string
}

// queryOf parses the query string of a request path, the way GitHub would.
func queryOf(path string) url.Values {
	_, raw, _ := strings.Cut(path, "?")
	v, _ := url.ParseQuery(raw)
	return v
}

func (f *Fake) login() string {
	if f.Login == "" {
		return "dev"
	}
	return f.Login
}

func (f *Fake) Do(method, path string, body []byte) ([]byte, error) {
	f.Calls = append(f.Calls, method+" "+path)
	if f.Comments == nil {
		f.Comments = map[int64]string{}
	}
	switch {
	case method == "GET" && path == "user":
		return json.Marshal(map[string]string{"login": f.login()})
	case method == "GET" && path == "repos/o/r/pulls/7":
		return []byte(`{"number":7,"title":"CAT-7: a change","state":"open","head":{"sha":"h1","ref":"feat/x"}}`), nil
	case method == "GET" && strings.HasPrefix(path, "repos/o/r/pulls?") && queryOf(path).Get("head") == "o:feat/x":
		return []byte(`[{"number":7}]`), nil
	case method == "GET" && strings.HasPrefix(path, "repos/o/r/pulls/7/commits"):
		return []byte(`[{"sha":"c1","commit":{"message":"x\n\nValor: id=A ticket=- model=claude-opus-5-5 in=1000000 out=0 cr=0 cw5=0 cw1h=0","author":{"name":"Dev"},"committer":{"date":"2026-10-22T10:00:00Z"}}}]`), nil
	case method == "GET" && strings.HasPrefix(path, "repos/o/r/issues/7/comments"):
		var cs []map[string]any
		// Others first: a comment quoting the marker that comes before Valor's must not win.
		for id, c := range f.Others {
			cs = append(cs, map[string]any{"id": id, "body": c.Body, "user": map[string]string{"login": c.Author}})
		}
		for id, b := range f.Comments {
			cs = append(cs, map[string]any{"id": id, "body": b, "user": map[string]string{"login": f.login()}})
		}
		cs = append(cs, map[string]any{"id": 999, "body": "someone else's comment", "user": map[string]string{"login": "other"}})
		return json.Marshal(cs)
	case method == "GET" && strings.HasPrefix(path, "repos/o/r/commits/h1/check-runs"):
		return []byte(`{"check_runs":[{"name":"build","status":"completed","conclusion":"success"},{"name":"Argus / dev","status":"completed","conclusion":"failure"}]}`), nil
	case method == "POST" && path == "repos/o/r/issues/7/comments":
		var b map[string]string
		json.Unmarshal(body, &b)
		f.next++
		f.Comments[f.next] = b["body"]
		return []byte(fmt.Sprintf(`{"html_url":"https://github.com/o/r/pull/7#issuecomment-%d"}`, f.next)), nil
	case method == "PATCH" && strings.HasPrefix(path, "repos/o/r/issues/comments/"):
		var id int64
		fmt.Sscan(strings.TrimPrefix(path, "repos/o/r/issues/comments/"), &id)
		var b map[string]string
		json.Unmarshal(body, &b)
		if c, ok := f.Others[id]; ok {
			// GitHub lets a maintainer's token edit another account's comment.
			c.Body = b["body"]
			f.Others[id] = c
			return []byte(fmt.Sprintf(`{"html_url":"https://github.com/o/r/pull/7#issuecomment-%d"}`, id)), nil
		}
		if _, ok := f.Comments[id]; !ok {
			return nil, fmt.Errorf("no comment %d", id)
		}
		f.Comments[id] = b["body"]
		return []byte(fmt.Sprintf(`{"html_url":"https://github.com/o/r/pull/7#issuecomment-%d"}`, id)), nil
	}
	return nil, fmt.Errorf("fake: no route %s %s", method, path)
}
