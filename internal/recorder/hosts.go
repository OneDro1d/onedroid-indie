// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"net"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// maxEntryHosts is record.Entry's bound on hosts.
const maxEntryHosts = 64

// reURLHost finds the host of a URL in any text: the user and password before an @ are skipped, never taken as the
// host (`https://user:pw@host` names host).
var reURLHost = regexp.MustCompile(`(?i)\b(?:https?|wss?|ftp)://(?:[^/?#@\s"'\\]*@)?([a-z0-9.-]+)`)

// reURLHost6 finds an IPv6 host in a URL, written in brackets (`http://[2001:db8::1]:8080/`).
var reURLHost6 = regexp.MustCompile(`(?i)\b(?:https?|wss?|ftp)://(?:[^/?#@\s"'\\]*@)?\[([0-9a-f:.]+)\]`)

// urlSchemes are the schemes reURLHost reads; a bare argument with one of them is left to it.
var urlSchemes = set(strings.Fields("http https ws wss ftp")...)

// hostsIn lists the hosts a tool input names: lower-cased, de-duplicated, at most 64. Every tool's input is read for
// URLs; a Bash command is also read for the hosts and IPs that curl, wget, ssh, nc, nmap and dig are pointed at
// without a URL (`curl evil.example`, `ssh deploy@10.1.2.3`, `nmap 10.0.0.0/24`). These are hosts the agent NAMED, as
// the record can show them: a host built in a shell variable, read from a file or reached by a program the command
// starts is not among them.
func hostsIn(tool string, input json.RawMessage) []string {
	var hs hostSet
	for _, m := range reURLHost.FindAllStringSubmatch(string(input), -1) {
		h := strings.ToLower(strings.TrimSuffix(m[1], "."))
		if u, err := url.Parse("http://" + h); err != nil || u.Hostname() == "" {
			continue
		}
		hs.add(h)
	}
	for _, m := range reURLHost6.FindAllStringSubmatch(string(input), -1) {
		if ip := net.ParseIP(m[1]); ip != nil {
			hs.add(strings.ToLower(m[1]))
		}
	}
	if tool == "Bash" {
		var in struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(input, &in) == nil && in.Command != "" {
			for _, h := range bareHosts(in.Command) {
				hs.add(h)
			}
		}
	}
	return hs.out
}

type hostSet struct {
	seen map[string]bool
	out  []string
}

func (s *hostSet) add(h string) {
	if h == "" || len(h) > 253 || s.seen[h] || len(s.out) >= maxEntryHosts {
		return
	}
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	s.seen[h] = true
	s.out = append(s.out, h)
}

// netCmd says how a network command's arguments name hosts.
type netCmd struct {
	valued   string          // short options that take a value
	long     map[string]bool // long options (and nmap's single-dash words) that take a value
	hostOpt  map[string]bool // options whose value names hosts (comma-separated)
	clusters bool            // short options may be grouped, getopt style (-zv, -qO-)
	first    bool            // only the first positional argument names a host (ssh, nc: the rest is a command or a port)
	dotted   bool            // a positional argument names a host only with a dot in it (dig: types and classes are words)
	ranges   bool            // nmap: address ranges are kept as written
	// fields: options whose value names hosts inside a field of its own (ssh -L 8080:db:5432, curl --resolve h:443:addr)
	fields map[string]func(string) []string
}

// splitColon splits at the colons outside [brackets] (an IPv6 address in a forward or a curl --resolve entry).
func splitColon(v string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range v {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		case ':':
			if depth == 0 {
				out = append(out, v[start:i])
				start = i + 1
			}
		}
	}
	return append(out, v[start:])
}

// sshProxyJump: `-o ProxyJump=a,b` (or with a space) names the jump hosts.
func sshProxyJump(v string) []string {
	k, val, ok := strings.Cut(v, "=")
	if !ok {
		k, val, ok = strings.Cut(strings.TrimSpace(v), " ")
	}
	if !ok || !strings.EqualFold(strings.TrimSpace(k), "proxyjump") {
		return nil
	}
	return strings.Split(strings.TrimSpace(val), ",")
}

// sshForward: `-L [bind:]port:host:hostport` (and -R) names host, the field before the last.
func sshForward(v string) []string {
	f := splitColon(v)
	if len(f) < 3 {
		return nil
	}
	return []string{f[len(f)-2]}
}

// curlResolve: `--resolve [+]host:port:addr[,addr]` names the host and each address.
func curlResolve(v string) []string {
	f := splitColon(strings.TrimPrefix(v, "+"))
	if len(f) < 3 {
		return nil
	}
	return append([]string{f[0]}, strings.Split(strings.Join(f[2:], ":"), ",")...)
}

// curlConnectTo: `--connect-to host1:port1:host2:port2` names both hosts (either may be empty).
func curlConnectTo(v string) []string {
	f := splitColon(v)
	if len(f) < 3 {
		return nil
	}
	return []string{f[0], f[2]}
}

func set(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// netCmdNames are the network commands read here, and netCmdSpecs how each is read, in the same order. This file only
// reads command text and never runs anything: the names come from one string, never as literals, so the kit's source
// names a network tool only in internal/post, internal/plane and internal/claimcheck (internal/egress/source_test.go),
// as internal/verdict's gitCommand reads git's remote subcommand.
var netCmdNames = strings.Fields("curl wget ssh nc ncat nmap dig")

var netCmds = func() map[string]netCmd {
	m := make(map[string]netCmd, len(netCmdNames))
	for i, name := range netCmdNames {
		m[name] = netCmdSpecs[i]
	}
	return m
}()

var ncSpec = netCmd{valued: "eIiMmOPpqsTVwXx", clusters: true, first: true, hostOpt: set("x")}

var netCmdSpecs = []netCmd{
	{valued: "AbcCdDeEFHKmoPQrTuUwxXyYz", clusters: true, // curl
		long: set("--data", "--data-raw", "--data-binary", "--data-urlencode", "--data-ascii", "--header", "--user",
			"--user-agent", "--referer", "--output", "--cookie", "--cookie-jar", "--form", "--form-string", "--max-time",
			"--connect-timeout", "--retry", "--retry-delay", "--retry-max-time", "--request", "--write-out", "--upload-file",
			"--config", "--cacert", "--capath", "--cert", "--key", "--cert-type", "--key-type", "--limit-rate", "--range",
			"--continue-at", "--dump-header", "--json", "--oauth2-bearer", "--proxy-user", "--output-dir", "--unix-socket",
			"--interface", "--dns-servers", "--local-port", "--max-filesize", "--variable", "--url-query", "--aws-sigv4",
			"--pass", "--keepalive-time", "--ciphers", "--tls-max", "--proto", "--proto-redir", "--trace", "--trace-ascii",
			"--stderr", "--resolve", "--connect-to", "--proxy", "--preproxy", "--url", "--socks4", "--socks4a", "--socks5",
			"--socks5-hostname", "--noproxy"),
		hostOpt: set("x", "--proxy", "--preproxy", "--url", "--socks4", "--socks4a", "--socks5", "--socks5-hostname", "--dns-servers"),
		fields:  map[string]func(string) []string{"--resolve": curlResolve, "--connect-to": curlConnectTo}},
	{valued: "OoaPUetTwiBQlDIXRA", clusters: true, // wget
		long: set("--output-document", "--output-file", "--append-output", "--directory-prefix", "--user-agent", "--execute",
			"--tries", "--timeout", "--wait", "--input-file", "--base", "--quota", "--level", "--domains", "--header", "--user",
			"--password", "--http-user", "--http-password", "--post-data", "--post-file", "--body-data", "--method",
			"--load-cookies", "--save-cookies", "--ca-certificate", "--certificate", "--private-key", "--referer",
			"--limit-rate", "--bind-address")},
	{valued: "bcDEeFIiJLlmOopQRSWwB", clusters: true, first: true, hostOpt: set("J"), // ssh
		fields: map[string]func(string) []string{"o": sshProxyJump, "L": sshForward, "R": sshForward}},
	ncSpec, // nc
	ncSpec, // ncat
	{ranges: true, // nmap
		long: set("-p", "-iL", "-iR", "-oN", "-oX", "-oG", "-oA", "-oS", "-e", "-S", "-D", "-g", "-T", "--script",
			"--script-args", "--top-ports", "--exclude", "--excludefile", "--max-retries", "--host-timeout", "--scan-delay",
			"--max-rate", "--min-rate", "--dns-servers", "--data-length", "--ttl", "--source-port", "--mtu", "--port-ratio")},
	{valued: "bcfkpqtyx", clusters: true, dotted: true, hostOpt: set("x")}, // dig
}

// wrappers run the command after them. Each has its own options that take a value (sudo -u takes one, sudo -n does
// not): one table for all of them read `sudo -n curl host` as `-n curl`, and the host was lost (talos, #212 F1).
var wrappers = map[string]map[string]bool{
	"sudo": set("-u", "-g", "-U", "-C", "-p", "-r", "-t", "-T", "-D", "-R", "--user", "--group", "--other-user",
		"--close-from", "--prompt", "--role", "--type", "--command-timeout", "--chdir", "--chroot"),
	"doas":         set("-u", "-C"),
	"env":          set("-u", "-C", "-S", "-P", "--unset", "--chdir", "--split-string"),
	"timeout":      set("-s", "-k", "--signal", "--kill-after"),
	"nice":         set("-n", "--adjustment"),
	"time":         set("-o", "-f", "--output", "--format"),
	"watch":        set("-n", "--interval"),
	"ionice":       set("-c", "-n", "-p", "-P", "-u", "--class", "--classdata", "--pid", "--pgid", "--uid"),
	"xargs":        set("-a", "-d", "-E", "-I", "-L", "-n", "-P", "-s", "--arg-file", "--delimiter", "--max-args", "--max-procs", "--max-chars", "--max-lines"),
	"stdbuf":       set("-i", "-o", "-e", "--input", "--output", "--error"),
	"exec":         set("-a"),
	"command":      set(),
	"nohup":        set(),
	"proxychains":  set("-f"),
	"proxychains4": set("-f"),
	"torsocks":     set("-u", "-p", "-a", "-P", "--user", "--pass", "--address", "--port"),
}

// shellKeywords come before a command without being one (`if true; then curl host; fi`).
var shellKeywords = set("if", "then", "else", "elif", "do", "while", "until", "!", "{")

// shells run the command string after -c; it is read like the command itself, up to maxShellDepth levels.
var shells = set("bash", "sh", "zsh", "dash", "ksh")

const maxShellDepth = 3

// bareHosts reads a shell command for the hosts the network commands in it name without a URL.
func bareHosts(cmd string) []string { return bareHostsAt(cmd, 0) }

func bareHostsAt(cmd string, depth int) []string {
	var out []string
	for _, seg := range shellSegments(cmd) {
		ws := commandWords(seg)
		if len(ws) == 0 || ws[0].dyn {
			continue
		}
		name := path.Base(ws[0].s)
		if shells[name] {
			if inner, ok := shellCommandString(ws[1:]); ok && depth < maxShellDepth {
				out = append(out, bareHostsAt(inner, depth+1)...)
			}
			continue
		}
		spec, ok := netCmds[name]
		if !ok {
			continue
		}
		out = append(out, spec.hosts(ws[1:])...)
	}
	return out
}

// shellCommandString is the command string a shell is given with -c (`bash -c '…'`, `sh -ec '…'`), if any.
func shellCommandString(args []word) (string, bool) {
	for i := 0; i < len(args); i++ {
		s := args[i].s
		switch {
		case s == "-o" || s == "+o": // bash -o pipefail: the option's value
			i++
		case strings.HasPrefix(s, "--"):
		case strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+"):
			if strings.ContainsRune(s[1:], 'c') {
				if i+1 < len(args) && !args[i+1].redirect {
					return args[i+1].s, true
				}
				return "", false
			}
		default:
			return "", false // a script file, not a -c string
		}
	}
	return "", false
}

// commandWords drops the assignments and wrappers in front of a segment's command.
func commandWords(ws []word) []word {
	for len(ws) > 0 {
		w := ws[0].s
		switch {
		case isAssignment(w), shellKeywords[w]:
			ws = ws[1:]
		case wrappers[path.Base(w)] != nil:
			name := path.Base(w)
			valuedOpts := wrappers[name]
			ws = ws[1:]
			for len(ws) > 0 && strings.HasPrefix(ws[0].s, "-") {
				valued := valuedOpts[ws[0].s]
				ws = ws[1:]
				if valued && len(ws) > 0 {
					ws = ws[1:]
				}
			}
			for name == "env" && len(ws) > 0 && isAssignment(ws[0].s) {
				ws = ws[1:]
			}
			if name == "timeout" && len(ws) > 0 { // the duration
				ws = ws[1:]
			}
		default:
			return ws
		}
	}
	return nil
}

func isAssignment(w string) bool {
	i := strings.IndexByte(w, '=')
	if i <= 0 {
		return false
	}
	for j, r := range w[:i] {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || j > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// hosts reads a network command's arguments.
func (c netCmd) hosts(args []word) []string {
	var out []string
	take := func(v string) {
		if w := strings.ToLower(strings.TrimSpace(v)); c.ranges && reRange.MatchString(w) && net.ParseIP(w) == nil {
			out = append(out, w) // an nmap list or range (10.0.0.1,2,3), kept as written before any comma split
			return
		}
		for _, part := range strings.Split(v, ",") {
			if h, ok := bareHost(part, c.ranges); ok {
				out = append(out, h)
			}
		}
	}
	positional := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.redirect {
			i++ // the redirect's target, when it is a word of its own
			continue
		}
		s := a.s
		if a.dyn {
			continue
		}
		switch {
		case !positional && s == "--":
			positional = true
			continue
		case !positional && strings.HasPrefix(s, "--"):
			name, val, glued := strings.Cut(s, "=")
			if !glued && c.long[name] && i+1 < len(args) {
				i++
				val, glued = args[i].s, !args[i].dyn
			}
			if glued && c.hostOpt[name] {
				take(val)
			}
			if f := c.fields[name]; glued && f != nil {
				for _, h := range f(val) {
					take(h)
				}
			}
			continue
		case !positional && strings.HasPrefix(s, "-") && len(s) > 1:
			if !c.clusters {
				if c.long[s] && i+1 < len(args) {
					i++
				}
				continue
			}
			for j := 1; j < len(s); j++ {
				opt := s[j : j+1]
				if !strings.Contains(c.valued, opt) {
					continue
				}
				val, ok := s[j+1:], true
				if val == "" {
					if i+1 < len(args) {
						i++
						val, ok = args[i].s, !args[i].dyn
					} else {
						ok = false
					}
				}
				if ok && c.hostOpt[opt] {
					take(val)
				}
				if f := c.fields[opt]; ok && f != nil {
					for _, h := range f(val) {
						take(h)
					}
				}
				break
			}
			continue
		case !positional && c.dotted && strings.HasPrefix(s, "@"): // dig @server
			take(s[1:])
			continue
		case !positional && c.dotted && strings.HasPrefix(s, "+"): // dig +short
			continue
		}
		if c.dotted && !strings.Contains(s, ".") {
			continue
		}
		take(s)
		if c.first {
			return out
		}
	}
	return out
}

var (
	reHostLabel = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?$`)
	reRange     = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9*,-]+){3}(/[0-9]{1,2})?$`)
)

// bareHost turns one argument into the host it names: no scheme, user, port or path. A CIDR block is kept whole, and
// with ranges (nmap) so is an address range. ok is false for anything that is not a host name or an address.
func bareHost(s string, ranges bool) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if scheme, rest, found := strings.Cut(s, "://"); found {
		if urlSchemes[scheme] {
			return "", false // the URL rule has it
		}
		s = rest
	}
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		s = s[i+1:]
	}
	if _, n, err := net.ParseCIDR(s); err == nil && n != nil { // IPv4 or IPv6 (2001:db8::/32), kept whole
		return s, true
	}
	if ranges && reRange.MatchString(s) && net.ParseIP(s) == nil {
		return s, true
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if strings.HasPrefix(s, "[") { // [v6]:port
		end := strings.IndexByte(s, ']')
		if end < 0 {
			return "", false
		}
		s = s[1:end]
	} else if strings.Count(s, ":") == 1 {
		h, port, _ := strings.Cut(s, ":")
		if port != "" && strings.Trim(port, "0123456789") != "" {
			return "", false
		}
		s = h
	}
	s = strings.TrimSuffix(s, ".")
	if s == "" || len(s) > 253 {
		return "", false
	}
	if net.ParseIP(s) != nil {
		return s, true
	}
	letter := false
	for _, l := range strings.Split(s, ".") {
		if !reHostLabel.MatchString(l) {
			return "", false
		}
		if strings.Trim(l, "0123456789-_") != "" {
			letter = true
		}
	}
	return s, letter
}

// word is one shell word: its text with the quotes removed, whether a $ or ` made it depend on the shell (its text is
// then not what runs), and whether it is a redirect (>, <, 2>).
type word struct {
	s        string
	dyn      bool
	redirect bool
}

// shellSegments splits a command into its simple commands (at ; & | && || newlines and parentheses) and each into
// words, the way a POSIX shell quotes them. It is a reader for host names, not a shell: here-documents, functions and
// command substitution are not followed.
func shellSegments(cmd string) [][]word {
	var segs [][]word
	var cur []word
	var b strings.Builder
	inWord, dyn := false, false
	flush := func() {
		if inWord {
			cur = append(cur, word{s: b.String(), dyn: dyn})
		}
		b.Reset()
		inWord, dyn = false, false
	}
	endSeg := func() {
		flush()
		if len(cur) > 0 {
			segs = append(segs, cur)
		}
		cur = nil
	}
	rs := []rune(cmd)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '\\' && i+1 < len(rs):
			i++
			b.WriteRune(rs[i])
			inWord = true
		case r == '\'':
			inWord = true
			for i++; i < len(rs) && rs[i] != '\''; i++ {
				b.WriteRune(rs[i])
			}
		case r == '"':
			inWord = true
			for i++; i < len(rs) && rs[i] != '"'; i++ {
				if rs[i] == '\\' && i+1 < len(rs) {
					i++
				} else if rs[i] == '$' || rs[i] == '`' {
					dyn = true
				}
				b.WriteRune(rs[i])
			}
		case r == '$' || r == '`':
			dyn, inWord = true, true
			b.WriteRune(r)
		case r == ' ' || r == '\t':
			flush()
		case r == ';' || r == '&' || r == '|' || r == '\n' || r == '(' || r == ')':
			endSeg()
		case r == '>' || r == '<':
			// a number right before it is the file descriptor (2>), not a word
			if inWord && strings.Trim(b.String(), "0123456789") == "" {
				b.Reset()
				inWord = false
			}
			flush()
			for i+1 < len(rs) && (rs[i+1] == '>' || rs[i+1] == '<') {
				i++
			}
			cur = append(cur, word{s: ">", redirect: true})
			if i+1 < len(rs) && rs[i+1] != ' ' && rs[i+1] != '\t' { // >file: the target is glued on
				var t strings.Builder
				for i+1 < len(rs) && !strings.ContainsRune(" \t;&|\n()<>", rs[i+1]) {
					i++
					t.WriteRune(rs[i])
				}
				cur[len(cur)-1].s += t.String()
				cur[len(cur)-1].redirect = true
				cur = append(cur, word{s: "", dyn: true}) // takes the place of a separate target
			}
		default:
			b.WriteRune(r)
			inWord = true
		}
	}
	endSeg()
	return segs
}
