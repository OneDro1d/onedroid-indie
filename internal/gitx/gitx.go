// Package gitx runs git for Valor: with a timeout, never a pager or a prompt, never a
// signature check in its output, and with the repository's own config unable to start a
// program (fsmonitor) while Valor reads.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Timeout is the default time a git call may take.
const Timeout = 10 * time.Second

// ErrTimeout is in the error of a git call that ran out of its time (errors.Is), so a caller can tell a slow git from
// any other failure.
var ErrTimeout = errors.New("timed out")

// Run runs git in dir and returns its trimmed standard output.
func Run(dir string, args ...string) (string, error) {
	return RunTimeout(Timeout, dir, args...)
}

// RunTimeout is Run with its own timeout.
func RunTimeout(d time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	// log.showSignature=true would put the signature check's output in front of `git show`
	// and `git log` output, so post-commit would never recognise its commit (review 26 Oct,
	// bug 8).
	full := append([]string{"-c", "core.fsmonitor=false", "-c", "core.pager=cat", "-c", "log.showSignature=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("git %s: %w after %s", strings.Join(args, " "), ErrTimeout, d)
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New("git " + strings.Join(args, " ") + ": " + msg)
	}
	return strings.TrimRight(out.String(), "\r\n"), nil
}

// Opts is a git call with more than a directory: extra environment, standard input, and raw output.
type Opts struct {
	Dir     string
	Env     []string // added to the environment, e.g. GIT_INDEX_FILE=…
	Stdin   []byte
	Timeout time.Duration // 0 = Timeout
	Without *NoPrograms   // set: none of the repository's own programs runs (untrusted.go)
}

// RunRaw runs git with o and returns its standard output untouched (a blob's bytes stay exact).
func RunRaw(o Opts, args ...string) ([]byte, error) {
	d := o.Timeout
	if d == 0 {
		d = Timeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	pre, env := []string{"-c", "core.fsmonitor=false", "-c", "core.pager=cat", "-c", "log.showSignature=false"}, append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	if o.Without != nil {
		pre, env = append([]string{}, o.Without.Args...), append([]string{}, o.Without.Env...)
	}
	cmd := exec.CommandContext(ctx, "git", append(pre, args...)...)
	cmd.Dir = o.Dir
	cmd.Env = append(env, o.Env...)
	if o.Stdin != nil {
		cmd.Stdin = bytes.NewReader(o.Stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("git %s: %w after %s", args[0], ErrTimeout, d)
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New("git " + args[0] + ": " + msg)
	}
	return out.Bytes(), nil
}

// RunOpts is RunRaw with the output trimmed, as Run returns it.
func RunOpts(o Opts, args ...string) (string, error) {
	b, err := RunRaw(o, args...)
	return strings.TrimRight(string(b), "\r\n"), err
}

// Lines splits output into non-empty lines.
func Lines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
