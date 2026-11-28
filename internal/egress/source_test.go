// SPDX-License-Identifier: Apache-2.0

package egress

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The network-cut test (scripts/egress-test.sh) proves every command works with no network, and the
// egress log shows the kit's GitHub calls. Neither shows that no command ever TRIES another host: a
// try under the cut fails silently and leaves no row. This test closes that gap from the code: in
// the kit's own source (tests aside), only internal/post and internal/plane may open an outbound connection, run a
// network tool, or hand git a subcommand that reaches a remote. internal/post's calls all go
// through the egress log (cmd/valor recordEgress), and so do internal/plane's (its call).
func TestOnlyPostReachesTheNetwork(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	// internal/plane talks to the connected plane only, and only after `onedroid connect`. internal/claimcheck talks to
	// the claim witness only, and only after the user turned the claims check on with their own key.
	allowed := []string{filepath.Join(root, "internal", "post"), filepath.Join(root, "internal", "plane"),
		filepath.Join(root, "internal", "claimcheck")}
	dialers := map[string]map[string]bool{
		"net":  {"Dial": true, "DialTimeout": true, "DialTCP": true, "DialUDP": true, "DialIP": true, "DialUnix": true},
		"tls":  {"Dial": true, "DialWithDialer": true},
		"http": {"Get": true, "Post": true, "Head": true, "PostForm": true, "NewRequest": true, "NewRequestWithContext": true, "DefaultClient": true, "DefaultTransport": true, "Client": true, "Transport": true},
	}
	tools := map[string]bool{"gh": true, "curl": true, "wget": true, "nc": true, "ncat": true, "ssh": true, "scp": true, "rsync": true, "ftp": true, "telnet": true}
	gitRemote := map[string]bool{"fetch": true, "pull": true, "push": true, "clone": true, "ls-remote": true, "archive": true, "remote-https": true, "submodule": true}

	files := 0
	var found []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "testdata" || n == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		files++
		for _, a := range allowed {
			if strings.HasPrefix(p, a+string(filepath.Separator)) {
				return nil
			}
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && dialers[id.Name][x.Sel.Name] {
					found = append(found, rel+": "+id.Name+"."+x.Sel.Name)
				}
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					if s, err := strconv.Unquote(x.Value); err == nil && (tools[s] || gitRemote[s]) {
						found = append(found, rel+": "+strconv.Quote(s))
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 20 {
		t.Fatalf("scanned only %d files from %s: the walk is wrong", files, root)
	}
	for _, f := range found {
		t.Errorf("a way out outside internal/post and internal/plane: %s", f)
	}
}
