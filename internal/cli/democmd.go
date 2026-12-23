// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/OneDro1d/onedroid-indie/demo"
)

const demoUsage = "usage: onedroid demo   (three replayed scenarios in a new folder of their own; no Claude login, no tokens, nothing of yours is changed)\n"

// demoCmd runs the scenarios of demo/ with this binary. The scripts are the ones a clone runs, embedded; they and
// everything they write go into one new folder, which is kept and named at the end with the line that removes it.
// It answers 0 when every check passed, 1 when one failed, 2 when the demo could not run.
func demoCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Fprint(stdout, demoUsage)
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintf(stderr, "onedroid demo: takes no arguments, got %q\n%s", args[0], demoUsage)
		return 2
	}
	if runtime.GOOS == "windows" {
		fmt.Fprintln(stderr, "onedroid demo: native Windows is not supported; run it in WSL")
		return 2
	}
	// before anything is written: without one of these, every scenario would fail with a long log
	sh, shErr := exec.LookPath("sh")
	_, gitErr := exec.LookPath("git")
	for _, m := range []struct {
		name string
		err  error
	}{{"sh", shErr}, {"git", gitErr}} {
		if m.err != nil {
			fmt.Fprintf(stderr, "onedroid demo: needs %s, which is not on your PATH; nothing was run\n", m.name)
		}
	}
	if shErr != nil || gitErr != nil {
		return 2
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "onedroid demo: cannot find this program's own path: %v\n", err)
		return 2
	}
	dir, scripts, err := demoFolder()
	if err != nil {
		fmt.Fprintf(stderr, "onedroid demo: cannot write the scenarios: %v\n", err)
		return 2
	}
	// said first, so that a run stopped with Ctrl-C has named its folder too
	fmt.Fprintf(stdout, "Three replayed scenarios, in a new folder of their own: %s\nNo Claude login, no tokens; your own settings and record are not touched.\n\n", dir)
	cmd := exec.Command(sh, filepath.Join(scripts, "run-all.sh"), dir)
	cmd.Env = append(os.Environ(), "ONEDROID="+self)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return 1
	}
	fmt.Fprintf(stderr, "onedroid demo: the scenarios did not run to their end: %v\n", err)
	return 2
}

// demoFolder makes the run's folder and writes the embedded scripts into a folder inside it.
func demoFolder() (dir, scripts string, err error) {
	tmp, err := filepath.Abs(os.TempDir()) // TMPDIR may be relative, and scenarios change folder
	if err != nil {
		return "", "", err
	}
	if dir, err = os.MkdirTemp(tmp, "onedroid-demo."); err != nil {
		return "", "", err
	}
	scripts = filepath.Join(dir, "scripts")
	if err = writeDemo(scripts); err != nil {
		os.RemoveAll(dir) // made just now, and holds nothing but part of the scripts
		return "", "", err
	}
	return dir, scripts, nil
}

func writeDemo(to string) error {
	if err := os.Mkdir(to, 0o700); err != nil {
		return err
	}
	files, err := fs.ReadDir(demo.Scripts, ".")
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := demo.Scripts.ReadFile(f.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(to, f.Name()), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}
