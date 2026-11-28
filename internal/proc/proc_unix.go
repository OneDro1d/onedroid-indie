//go:build !windows

package proc

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

func ancestors(n int) []string {
	var out []string
	pid := os.Getppid()
	for i := 0; i < n && pid > 1; i++ {
		cmd, ppid := info(pid)
		if cmd == "" && ppid == 0 {
			break
		}
		out = append(out, cmd)
		pid = ppid
	}
	return out
}

func info(pid int) (string, int) {
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
		if err != nil {
			return "", 0
		}
		// argv as the kernel keeps it, NUL between arguments: kept, so a message with spaces
		// (or the word --amend) stays one argument.
		cmd := strings.TrimRight(string(b), "\x00")
		st, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return cmd, 0
		}
		// pid (comm) state ppid ...: comm may hold spaces, so read after the last ')'.
		s := string(st)
		if i := strings.LastIndexByte(s, ')'); i >= 0 {
			f := strings.Fields(s[i+1:])
			if len(f) >= 2 {
				pp, _ := strconv.Atoi(f[1])
				return cmd, pp
			}
		}
		return cmd, 0
	}
	out, err := exec.Command("ps", "-o", "ppid=,args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", 0
	}
	f := strings.Fields(strings.TrimSpace(string(out)))
	if len(f) == 0 {
		return "", 0
	}
	pp, _ := strconv.Atoi(f[0])
	return strings.Join(f[1:], " "), pp
}
