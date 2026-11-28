package post_test

import (
	"github.com/OneDro1d/onedroid-indie/internal/post"
	"github.com/OneDro1d/onedroid-indie/internal/post/posttest"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpsertCreatesThenUpdates(t *testing.T) {
	f := &posttest.Fake{}
	url, created, err := post.Upsert(f, "o/r", 7, "<!-- m -->", "<!-- m -->\nfirst")
	if err != nil || !created || !strings.HasSuffix(url, "-1") {
		t.Fatalf("%q %v %v", url, created, err)
	}
	url, created, err = post.Upsert(f, "o/r", 7, "<!-- m -->", "<!-- m -->\nsecond")
	if err != nil || created || len(f.Comments) != 1 || !strings.Contains(f.Comments[1], "second") {
		t.Fatalf("%q %v %v %v", url, created, err, f.Comments)
	}
}

// Valor's comment is its own: one that starts with the marker and was written by the signed-in
// account. Another account's comment quoting the marker, or one that only mentions it, is
// never updated (review 26 Oct, "before the repo goes public").
func TestUpsertNeverTakesAnotherComment(t *testing.T) {
	f := &posttest.Fake{
		Others:   map[int64]posttest.Comment{50: {Author: "other", Body: "<!-- m -->\nquoted by someone else"}},
		Comments: map[int64]string{40: "this comment mentions <!-- m --> in passing"},
	}
	_, created, err := post.Upsert(f, "o/r", 7, "<!-- m -->", "<!-- m -->\nfirst")
	if err != nil || !created {
		t.Fatalf("created=%v err=%v: an existing comment was taken for Valor's (calls %v)", created, err, f.Calls)
	}
	if f.Others[50].Body != "<!-- m -->\nquoted by someone else" {
		t.Errorf("another account's comment was overwritten: %q", f.Others[50].Body)
	}
	if f.Comments[40] != "this comment mentions <!-- m --> in passing" {
		t.Errorf("a comment that only mentions the marker was overwritten: %q", f.Comments[40])
	}
}

func TestReads(t *testing.T) {
	f := &posttest.Fake{}
	pr, err := post.GetPR(f, "o/r", 7)
	if err != nil || pr.Title != "CAT-7: a change" || pr.Head.SHA != "h1" {
		t.Fatalf("%+v %v", pr, err)
	}
	if n, _ := post.FindPR(f, "o/r", "feat/x"); n != 7 {
		t.Errorf("FindPR = %d", n)
	}
	cs, err := post.Commits(f, "o/r", 7)
	if err != nil || len(cs) != 1 || cs[0].Commit.Author.Name != "Dev" || cs[0].Commit.Committer.Date.Day() != 22 {
		t.Fatalf("%+v %v", cs, err)
	}
	if a := post.Argus(f, "o/r", "h1"); a != "failure (Argus / dev)" {
		t.Errorf("Argus = %q", a)
	}
	if a := post.Argus(f, "o/r", "nope"); a != "not run" {
		t.Errorf("Argus = %q", a)
	}
}

func TestRepoFromRemote(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:OneDro1d/onedroid-indie.git":      "OneDro1d/onedroid-indie",
		"https://github.com/OneDro1d/onedroid-indie":      "OneDro1d/onedroid-indie",
		"https://github.com/OneDro1d/onedroid-indie.git/": "OneDro1d/onedroid-indie",
		"ssh://git@github.com/o/r.git":                    "o/r",
	} {
		if got, ok := post.RepoFromRemote(in); !ok || got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
	if _, ok := post.RepoFromRemote("https://gitlab.com/o/r"); ok {
		t.Error("not GitHub")
	}
}

func TestHTTPSendsTheTokenForTheCallOnly(t *testing.T) {
	var auth, method, got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, method = r.Header.Get("Authorization"), r.Method
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		w.Write([]byte(`{"html_url":"u"}`))
	}))
	defer srv.Close()
	h := post.HTTP{Base: srv.URL, Token: "test-token-not-real"}
	if _, err := h.Do("POST", "repos/o/r/issues/1/comments", []byte(`{"body":"x"}`)); err != nil {
		t.Fatal(err)
	}
	if auth != "token test-token-not-real" || method != "POST" || got != `{"body":"x"}` {
		t.Errorf("%q %q %q", auth, method, got)
	}
}
