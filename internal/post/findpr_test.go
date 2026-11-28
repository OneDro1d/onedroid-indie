package post_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/post"
)

type recordAPI struct{ paths []string }

func (r *recordAPI) Do(method, path string, body []byte) ([]byte, error) {
	r.paths = append(r.paths, path)
	return []byte("[]"), nil
}

// A branch name is data, not query syntax: `&` would add a parameter and `#` would cut the query
// off. Whatever the name holds, the request carries exactly three parameters and head is the whole
// "owner:branch".
func TestFindPREscapesTheBranch(t *testing.T) {
	branches := []string{"feat/a&state=closed", "feat/x#frag", "fix/100% done", "a+b c", "x&head=evil:main#"}
	for _, br := range branches {
		r := &recordAPI{}
		if _, err := post.FindPR(r, "own/repo", br); err != nil || len(r.paths) != 1 {
			t.Fatalf("%q: %v %v", br, err, r.paths)
		}
		path := r.paths[0]
		if strings.Contains(path, "#") {
			t.Errorf("%q: a raw # reached the path: %s", br, path)
		}
		u, err := url.Parse(path)
		if err != nil {
			t.Fatalf("%q: %v", br, err)
		}
		q := u.Query()
		if u.Path != "repos/own/repo/pulls" || len(q) != 3 || q.Get("state") != "open" || q.Get("per_page") != "5" ||
			q.Get("head") != "own:"+br || len(q["head"]) != 1 {
			t.Errorf("%q: path %s parsed to %v", br, path, q)
		}
	}
}
