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
		filepath.Join(root, "internal", "claimcheck"),
		// internal/extprog runs only syft, cosign (B13) and semgrep (B15), by name, with their network features off
		filepath.Join(root, "internal", "extprog")}
	readOnlySeen := map[string]bool{}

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
		if readOnly[rel] {
			readOnlySeen[rel] = true
		}
		found = append(found, scanFile(rel, f)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for f := range readOnly {
		if !readOnlySeen[f] {
			t.Errorf("read-only exception %s names no file: remove it or fix the path", f)
		}
	}
	if files < 20 {
		t.Fatalf("scanned only %d files from %s: the walk is wrong", files, root)
	}
	for _, f := range found {
		t.Errorf("a way out outside internal/post, internal/plane and internal/claimcheck: %s", f)
	}
}

var (
	// dialers is keyed by import path, so a package imported under another name is still caught. net's Lookup* (DNS)
	// are matched by prefix (lookupPrefix). os.StartProcess starts a program with no os/exec import (talos, #215).
	dialers = map[string]map[string]bool{
		"net": {"Dial": true, "DialTimeout": true, "DialTCP": true, "DialUDP": true, "DialIP": true, "DialUnix": true,
			"Dialer": true, "Resolver": true, "DefaultResolver": true},
		"crypto/tls": {"Dial": true, "DialWithDialer": true, "Dialer": true},
		"net/http":   {"Get": true, "Post": true, "Head": true, "PostForm": true, "NewRequest": true, "NewRequestWithContext": true, "DefaultClient": true, "DefaultTransport": true, "Client": true, "Transport": true},
		"os":         {"StartProcess": true},
		// the rest of the standard library's ways out (talos, #216 follow-up); go.mod has no third-party module
		"net/rpc":           {"Dial": true, "DialHTTP": true, "DialHTTPPath": true},
		"net/smtp":          {"Dial": true, "SendMail": true},
		"net/http/httputil": {"NewSingleHostReverseProxy": true, "ReverseProxy": true},
		"syscall":           {"Connect": true, "Socket": true, "ForkExec": true, "StartProcess": true, "Exec": true},
	}
	lookupPrefix = map[string]string{"net": "Lookup"}
	tools        = map[string]bool{"gh": true, "curl": true, "wget": true, "nc": true, "ncat": true, "ssh": true, "scp": true, "rsync": true, "ftp": true, "telnet": true,
		"nmap": true, "dig": true}
	// readOnly files may NAME the tools and git subcommands above, because they only read recorded command text (the
	// hosts a command names, the git subcommand a claim cites, the folder a command writes to). In exchange they may not import a package that runs a
	// program or opens a connection, and the dialer check below still applies to them (talos, #212 follow-up).
	readOnly = map[string]bool{filepath.Join("internal", "recorder", "hosts.go"): true, filepath.Join("internal", "verdict", "gitcmd.go"): true, filepath.Join("internal", "witnesson", "commands.go"): true,
		filepath.Join("internal", "verdict", "underfolder.go"): true, filepath.Join("internal", "verdict", "optionvalues.go"): true}
	readOnlyBans = map[string]bool{"os/exec": true, "net/http": true, "crypto/tls": true, "net/rpc": true, "net/smtp": true, "syscall": true}
	gitRemote    = map[string]bool{"fetch": true, "pull": true, "push": true, "clone": true, "ls-remote": true, "archive": true, "remote-https": true, "submodule": true}
)

// TestScanFileCatchesEachWayOut feeds scanFile small files that each take one way out (talos, #215 follow-up: a
// read-only file could start a program through os.StartProcess with no banned import, and DNS lookups were in no list).
func TestScanFileCatchesEachWayOut(t *testing.T) {
	hosts := filepath.Join("internal", "recorder", "hosts.go")
	other := filepath.Join("internal", "other", "x.go")
	cases := []struct{ name, rel, src, want string }{
		{"talos's probe in a read-only file", hosts, `package p; import "os"; func z() { _, _ = os.StartProcess("x", nil, nil) }`, "os.StartProcess"},
		{"StartProcess anywhere", other, `package p; import "os"; func z() { _, _ = os.StartProcess("x", nil, nil) }`, "os.StartProcess"},
		{"a Dialer value", other, `package p; import "net"; var d net.Dialer`, "net.Dialer"},
		{"a Resolver value", other, `package p; import "net"; var r = &net.Resolver{}`, "net.Resolver"},
		{"the default resolver", other, `package p; import "net"; var r = net.DefaultResolver`, "net.DefaultResolver"},
		{"a DNS lookup", other, `package p; import "net"; func z() { _, _ = net.LookupHost("x") }`, "net.LookupHost"},
		{"another DNS lookup", other, `package p; import "net"; func z() { _, _ = net.LookupTXT("x") }`, "net.LookupTXT"},
		{"net under another name", other, `package p; import n "net"; func z() { _, _ = n.Dial("tcp", "x") }`, "net.Dial"},
		{"net/http under another name", other, `package p; import h "net/http"; func z() { _, _ = h.Get("x") }`, "http.Get"},
		{"net dot-imported", other, `package p; import . "net"; func z() { _, _ = Dial("tcp", "x") }`, `a dot import of "net"`},
		// talos, #216 follow-up: the rest of the standard library's ways out
		{"an RPC dial", other, `package p; import "net/rpc"; func z() { _, _ = rpc.Dial("tcp", "x") }`, "rpc.Dial"},
		{"an RPC over HTTP dial", other, `package p; import "net/rpc"; func z() { _, _ = rpc.DialHTTP("tcp", "x") }`, "rpc.DialHTTP"},
		{"an RPC over HTTP path dial", other, `package p; import "net/rpc"; func z() { _, _ = rpc.DialHTTPPath("tcp", "x", "/") }`, "rpc.DialHTTPPath"},
		{"an SMTP dial", other, `package p; import "net/smtp"; func z() { _, _ = smtp.Dial("x:25") }`, "smtp.Dial"},
		{"an SMTP send", other, `package p; import "net/smtp"; func z() { _ = smtp.SendMail("x:25", nil, "a", nil, nil) }`, "smtp.SendMail"},
		{"net/smtp dot-imported", other, `package p; import . "net/smtp"; func z() { _, _ = Dial("x:25") }`, `a dot import of "net/smtp"`},
		{"a reverse proxy", other, `package p; import "net/http/httputil"; var p = httputil.NewSingleHostReverseProxy(nil)`, "httputil.NewSingleHostReverseProxy"},
		{"a reverse proxy value", other, `package p; import "net/http/httputil"; var p httputil.ReverseProxy`, "httputil.ReverseProxy"},
		{"a raw connect", other, `package p; import "syscall"; func z() { _ = syscall.Connect(0, nil) }`, "syscall.Connect"},
		{"a raw socket", other, `package p; import "syscall"; func z() { _, _ = syscall.Socket(0, 0, 0) }`, "syscall.Socket"},
		{"a fork and exec", other, `package p; import "syscall"; func z() { _, _ = syscall.ForkExec("x", nil, nil) }`, "syscall.ForkExec"},
		{"a raw start", other, `package p; import "syscall"; func z() { _, _, _ = syscall.StartProcess("x", nil, nil) }`, "syscall.StartProcess"},
		{"an exec in place", other, `package p; import "syscall"; func z() { _ = syscall.Exec("x", nil, nil) }`, "syscall.Exec"},
	}
	for _, c := range cases {
		f, err := parser.ParseFile(token.NewFileSet(), c.rel, c.src, 0)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := strings.Join(scanFile(c.rel, f), "\n")
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: want a finding naming %s, got %q", c.name, c.want, got)
		}
	}
	// a package named net that is not the standard library's, and plain os use, are not ways out
	clean := []string{
		`package p; import "os"; func z() { _ = os.Getenv("HOME") }`,
		`package p; import net "example.com/mynet"; func z() { net.Dial() }`,
		`package p; func z() { var net struct{ Dial func() }; net.Dial() }`,
	}
	for _, src := range clean {
		f, err := parser.ParseFile(token.NewFileSet(), other, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := scanFile(other, f); len(got) != 0 {
			t.Errorf("%q: want no finding, got %q", src, got)
		}
	}
}

// scanFile returns each way out that the file rel (its path from the repository's top folder) holds.
func scanFile(rel string, f *ast.File) []string {
	var found []string
	names := !readOnly[rel]
	local := map[string]string{} // the name a file uses for an import -> its path, for the packages in dialers
	for _, im := range f.Imports {
		path, err := strconv.Unquote(im.Path.Value)
		if err != nil {
			continue
		}
		if !names && readOnlyBans[path] {
			found = append(found, rel+": a read-only file imports "+path)
		}
		if _, watched := dialers[path]; !watched {
			continue
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if im.Name != nil {
			name = im.Name.Name
		}
		if name == "." {
			found = append(found, rel+": a dot import of "+strconv.Quote(path))
			continue
		}
		local[name] = path
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			id, ok := x.X.(*ast.Ident)
			if !ok {
				break
			}
			path, imported := local[id.Name]
			if !imported {
				break
			}
			sel := x.Sel.Name
			if dialers[path][sel] || (lookupPrefix[path] != "" && strings.HasPrefix(sel, lookupPrefix[path])) {
				found = append(found, rel+": "+path[strings.LastIndex(path, "/")+1:]+"."+sel)
			}
		case *ast.BasicLit:
			if x.Kind == token.STRING && names {
				if s, err := strconv.Unquote(x.Value); err == nil && (tools[s] || gitRemote[s]) {
					found = append(found, rel+": "+strconv.Quote(s))
				}
			}
		}
		return true
	})
	return found
}
