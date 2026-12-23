// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// Scenario 3 opens the dashboard. It took a port from its own process number and waited two seconds, so a port in use or a
// busy machine failed the demo. The dashboard now picks a free port, and the scenario waits for the address it prints.
func TestTheDemoReadsTheDashboardsPortFromItsOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Windows is not supported")
	}
	for _, name := range []string{"sh", "git", "curl"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("no %s here: %v", name, err)
		}
	}
	od := filepath.Join(t.TempDir(), "onedroid")
	if out, err := exec.Command("go", "build", "-o", od, "../../cmd/onedroid").CombinedOutput(); err != nil {
		t.Fatalf("build onedroid: %v: %s", err, out)
	}
	script, err := filepath.Abs("../3-cost-per-commit.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		ui     string // what the stand-in for onedroid does before it starts the dashboard
		take   bool   // hold the port that the process number gives
		result string
		fails  string
	}{
		"the port of the process number is taken": {take: true, result: "Result: 18 passed, 0 failed."},
		"a slow start": {ui: "sleep 4", result: "Result: 18 passed, 0 failed."},
		"the dashboard never starts": {ui: "echo no dashboard today; exit 1", result: "Result: 15 passed, 1 failed.",
			fails: "FAIL  the dashboard printed its address within 20 seconds"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			stand := filepath.Join(root, "stand-in")
			text := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = ui ]; then\n\t%s\nfi\nexec '%s' \"$@\"\n", c.ui+"\n\t:", od)
			if err := os.WriteFile(stand, []byte(text), 0o700); err != nil {
				t.Fatal(err)
			}
			// the shell says its process number and waits; exec keeps the number for the script
			cmd := exec.Command("sh", "-c", `echo $$; read -r go; exec sh "$0"`, script)
			cmd.Dir = root
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "TMPDIR=" + root, "ONEDROID=" + stand}
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			cmd.Stderr = cmd.Stdout
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			r := bufio.NewReader(stdout)
			first, _ := r.ReadString('\n')
			pid, err := strconv.Atoi(strings.TrimSpace(first))
			if err != nil {
				t.Fatalf("no process number: %q", first)
			}
			if c.take {
				// an error here means that something else holds the port, which serves the test as well
				if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", 20000+pid%20000)); err == nil {
					defer l.Close()
					go http.Serve(l, http.NotFoundHandler())
				}
			}
			fmt.Fprintln(in, "go")
			in.Close()
			var out strings.Builder
			if _, err := r.WriteTo(&out); err != nil {
				t.Fatal(err)
			}
			err = cmd.Wait()
			if (err != nil) != (c.fails != "") || !strings.Contains(out.String(), c.result) || !strings.Contains(out.String(), c.fails) {
				t.Errorf("want %q %q, got %v\n%s", c.result, c.fails, err, out.String())
			}
			if c.fails != "" && !strings.Contains(out.String(), "no dashboard today") {
				t.Errorf("what the dashboard printed is not shown:\n%s", out.String())
			}
		})
	}
}
