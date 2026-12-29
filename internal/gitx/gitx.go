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

// raw runs git with the environment and the standard input given, and returns its standard output untouched (a blob's
// bytes stay exact).
func raw(d time.Duration, dir string, env []string, stdin []byte, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env = dir, env
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		for len(args) > 2 && args[0] == "-c" {
			args = args[2:]
		}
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
