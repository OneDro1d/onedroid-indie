package gitx

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// untrusted.go: git on a folder nobody has vouched for. A repository can name programs that git then runs: filters,
// hooks, an fsmonitor, an ssh command. Valor works in such folders without asking anybody, so there none of them may run.

// NoPrograms is the setting of a series of git calls in one repository: Args go before the command, Env is the whole
// environment. Every GIT_ variable of the caller is dropped: it can name a program, or another repository.
type NoPrograms struct {
	Args []string
	Env  []string
}

var reFilterKey = regexp.MustCompile(`(?s)^filter\.(.+)\.[^.]+$`)

// WithoutPrograms reads which filters the repository at dir has settings for and returns the setting that turns each of
// them off, with hooks, fsmonitor, automatic upkeep and every fetch. Reading the settings runs nothing.
func WithoutPrograms(d time.Duration, dir string) (*NoPrograms, error) {
	n := &NoPrograms{Args: []string{"-c", "core.fsmonitor=false", "-c", "core.pager=cat", "-c", "log.showSignature=false",
		"-c", "core.hooksPath=" + os.DevNull, "-c", "gc.auto=0", "-c", "maintenance.auto=false"}}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "GIT_") {
			n.Env = append(n.Env, v)
		}
	}
	// a partial clone fetches an object that is missing, by whatever command its settings name for it
	n.Env = append(n.Env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=")

	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(append([]string{}, n.Args...), "config", "-z", "--name-only", "--get-regexp", `^filter\.`)...)
	cmd.Dir, cmd.Env = dir, n.Env
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("git config: %w after %s", ErrTimeout, d)
		}
		if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 1 { // 1: there are none
			return nil, fmt.Errorf("git config: %w", err)
		}
	}
	seen, off := map[string]bool{}, []string{}
	for _, key := range strings.Split(string(out), "\x00") {
		m := reFilterKey.FindStringSubmatch(key)
		if m == nil || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		for _, kv := range [][2]string{{"clean", ""}, {"smudge", ""}, {"process", ""}, {"required", "false"}} {
			i := len(off) / 2
			off = append(off, fmt.Sprintf("GIT_CONFIG_KEY_%d=filter.%s.%s", i, m[1], kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, kv[1]))
		}
	}
	// by the environment, not by -c: a filter's name may hold a "="
	n.Env = append(append(n.Env, off...), fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(off)/2))
	return n, nil
}
