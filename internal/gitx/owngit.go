package gitx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// owngit.go: git on a folder nobody has vouched for. A repository's settings can name programs that git then runs:
// filters, hooks, an fsmonitor, an ssh command, and whatever a later git adds. Valor works in such folders without asking
// anybody. So it does its work in a git folder of its own, which has none of the repository's settings and hooks and uses
// only its objects. In the repository's own folder git is only asked for paths, plain settings and refs.

// Own is a git folder of the kit's own over the objects of the repository whose worktree is Top.
type Own struct {
	Dir    string // the folder; Close removes it
	Top    string
	Common string // the repository's git folder, the one its worktrees share

	env      []string
	left     func() time.Duration
	reftable bool
}

// ownSettings are the settings taken over: how a file's content and name are read, and which files are ignored. None
// names a program. Attributes can still name a filter, which then has no program.
var ownSettings = []string{"core.attributesfile", "core.autocrlf", "core.checkstat", "core.eol", "core.excludesfile", "core.filemode",
	"core.ignorecase", "core.longpaths", "core.precomposeunicode", "core.sharedrepository", "core.sparsecheckout",
	"core.sparsecheckoutcone", "core.symlinks", "core.trustctime"}

// outside is the caller's environment without git's own variables: one can name a program, or another repository.
func outside() []string {
	var env []string
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "GIT_") {
			env = append(env, v)
		}
	}
	// a partial clone fetches an object that is missing, by whatever command its settings name for it
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=")
}

// OpenOwn makes the folder. left is the time each git call may take.
func OpenOwn(top string, left func() time.Duration) (o *Own, err error) {
	o = &Own{Top: top, left: left}
	out, err := o.Ask("rev-parse", "--show-object-format", "--git-common-dir", "--git-path", "objects", "--git-path", "index",
		"--git-path", "info/exclude", "--git-path", "info/attributes", "--git-path", "info/sparse-checkout")
	if err != nil {
		return nil, err
	}
	l := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	if len(l) != 7 {
		return nil, errors.New("git rev-parse: a path of the repository holds a line break")
	}
	for i, p := range l[1:] {
		if p = filepath.FromSlash(p); !filepath.IsAbs(p) {
			p = filepath.Join(top, p)
		}
		l[i+1] = filepath.Clean(p)
	}
	o.Common = l[1]
	table := filepath.Join(o.Common, "reftable")
	if fi, serr := os.Stat(table); serr == nil {
		o.reftable = fi.IsDir()
	}
	settings, err := o.settings(l[0])
	if err != nil {
		return nil, err
	}

	if o.Dir, err = os.MkdirTemp("", "valor-git-*"); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			o.Close()
		}
	}()
	in := func(name string) string { return filepath.Join(o.Dir, name) }
	for _, d := range []string{"info", "refs"} {
		if err = os.Mkdir(in(d), 0o700); err != nil {
			return nil, err
		}
	}
	for name, text := range map[string]string{"config": settings, "HEAD": "ref: refs/heads/none\n", "none": ""} {
		if err = os.WriteFile(in(name), []byte(text), 0o600); err != nil {
			return nil, err
		}
	}
	if o.reftable {
		if err = os.WriteFile(in("refs/heads"), []byte("the refs are in reftable\n"), 0o600); err == nil {
			err = os.Symlink(table, in("reftable"))
		}
		if err != nil {
			return nil, fmt.Errorf("this repository keeps its refs as a reftable, which needs a link: %w", err)
		}
	}
	files := map[string]string{l[3]: "index", l[4]: "info/exclude", l[5]: "info/attributes", l[6]: "info/sparse-checkout"}
	// a split index names a second file, which git looks for in its own folder
	shared, _ := filepath.Glob(filepath.Join(globQuote(filepath.Dir(l[3])), "sharedindex.*"))
	for _, f := range shared {
		files[f] = filepath.Base(f)
	}
	for from, to := range files {
		if err = copyFile(from, in(to)); err != nil {
			return nil, err
		}
	}
	o.env = append(outside(), "GIT_DIR="+o.Dir, "GIT_WORK_TREE="+top, "GIT_OBJECT_DIRECTORY="+l[2], "GIT_INDEX_FILE="+in("index"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+in("none"), "GIT_LITERAL_PATHSPECS=1")
	return o, nil
}

// Close removes the folder.
func (o *Own) Close() { os.RemoveAll(o.Dir) }

// Run runs git in the folder of the kit's own, on the repository's objects and worktree.
func (o *Own) Run(env []string, stdin []byte, args ...string) ([]byte, error) {
	return raw(o.left(), o.Top, append(append([]string{}, o.env...), env...), stdin, args)
}

// Ask asks git something about the repository itself. Only for commands that read refs, settings or paths: the
// repository's own settings are in force here.
func (o *Own) Ask(args ...string) (string, error) {
	pre := []string{"-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull}
	env := outside()
	for _, k := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM"} { // where the person keeps the settings
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	b, err := raw(o.left(), o.Top, env, nil, append(pre, args...))
	return strings.TrimRight(string(b), "\r\n"), err
}

// settings is the text of the folder's config file: the settings taken over, as the repository and the person have them.
func (o *Own) settings(format string) (string, error) {
	out, err := o.Ask("config", "-z", "--list")
	if err != nil {
		return "", err
	}
	version, ext := 0, ""
	if format != "sha1" {
		version, ext = 1, "\tobjectFormat = "+quoteSetting(format)+"\n"
	}
	if o.reftable {
		version, ext = 1, ext+"\trefStorage = reftable\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[core]\n\trepositoryFormatVersion = %d\n\tbare = false\n", version)
	for _, kv := range strings.Split(out, "\x00") {
		key, value, has := strings.Cut(kv, "\n")
		for _, s := range ownSettings {
			if key == s && has {
				fmt.Fprintf(&b, "\t%s = %s\n", strings.TrimPrefix(s, "core."), quoteSetting(value))
			} else if key == s { // a name with no value is a yes
				fmt.Fprintf(&b, "\t%s\n", strings.TrimPrefix(s, "core."))
			}
		}
	}
	if ext != "" {
		b.WriteString("[extensions]\n" + ext)
	}
	return b.String(), nil
}

func quoteSetting(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\b", `\b`).Replace(v) + `"`
}

// NewRef makes a ref that must not be there yet. git itself would run the repository's hooks for it, so the ref is written
// as git writes one: a lock file beside it, then renamed.
func (o *Own) NewRef(name, sha string) error {
	if _, err := o.Ask("show-ref", "--verify", "-q", name); err == nil {
		return fmt.Errorf("the ref %s is there already", name)
	}
	if o.reftable {
		_, err := o.Run(nil, nil, "update-ref", name, sha, "")
		return err
	}
	dir := filepath.Join(o.Common, "refs")
	fi, err := os.Stat(dir)
	if err != nil {
		return err
	}
	shared := fi.Mode().Perm()&0o020 != 0 // core.sharedRepository: others of the group write here too
	parts := strings.Split(strings.TrimPrefix(name, "refs/"), "/")
	for _, p := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, p)
		err := os.Mkdir(dir, 0o777)
		if err == nil && shared {
			err = os.Chmod(dir, fi.Mode()&(fs.ModePerm|fs.ModeSetgid))
		}
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if d, err := os.Lstat(dir); err != nil || !d.IsDir() {
			return fmt.Errorf("%s is not a folder", dir) // a link could lead out of the repository
		}
	}
	ref := filepath.Join(dir, parts[len(parts)-1])
	f, err := os.OpenFile(ref+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	_, err = f.WriteString(sha + "\n")
	if err == nil && shared {
		err = f.Chmod(fi.Mode().Perm() & 0o666)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if _, serr := os.Lstat(ref); serr == nil {
			err = fmt.Errorf("the ref %s is there already", name)
		}
	}
	if err == nil {
		err = os.Rename(ref+".lock", ref)
	}
	if err != nil {
		os.Remove(ref + ".lock")
	}
	return err
}

// copyFile copies a regular file with its date; one that is not there, or is no file, is left out as git leaves it out.
// The date matters: git reads a file again when it is not older than the index, as it may have changed in the same tick.
func copyFile(from, to string) error {
	fi, err := os.Stat(from)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		return err
	}
	return os.Chtimes(to, fi.ModTime(), fi.ModTime())
}

// globQuote is path as filepath.Glob takes it literally. Windows has no escape there, and no "*" or "?" in a name.
func globQuote(path string) string {
	if os.PathSeparator == '\\' {
		return path
	}
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(path)
}
