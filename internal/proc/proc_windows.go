//go:build windows

package proc

import (
	"syscall"
	"unsafe"
)

var (
	ntdll                     = syscall.NewLazyDLL("ntdll.dll")
	ntQueryInformationProcess = ntdll.NewProc("NtQueryInformationProcess")
)

const (
	processQueryLimitedInformation = 0x1000
	processCommandLineInformation  = 60 // Windows 8.1 and later
)

func parents() map[uint32]uint32 {
	out := map[uint32]uint32{}
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer syscall.CloseHandle(snap)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	if syscall.Process32First(snap, &e) != nil {
		return out
	}
	for {
		out[e.ProcessID] = e.ParentProcessID
		if syscall.Process32Next(snap, &e) != nil {
			break
		}
	}
	return out
}

func cmdline(pid uint32) string {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	if ntQueryInformationProcess.Find() != nil {
		return ""
	}
	buf := make([]byte, 64<<10)
	var n uint32
	r, _, _ := ntQueryInformationProcess.Call(uintptr(h), processCommandLineInformation, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)))
	if r != 0 {
		return ""
	}
	// A UNICODE_STRING: Length (bytes), MaximumLength, then a pointer into buf.
	type unicodeString struct {
		Length    uint16
		MaxLength uint16
		Buffer    *uint16
	}
	us := (*unicodeString)(unsafe.Pointer(&buf[0]))
	if us.Buffer == nil || us.Length == 0 {
		return ""
	}
	chars := unsafe.Slice(us.Buffer, int(us.Length)/2)
	return syscall.UTF16ToString(chars)
}

func ancestors(n int) []string {
	pp := parents()
	var out []string
	pid := uint32(syscall.Getpid())
	for i := 0; i < n; i++ {
		parent, ok := pp[pid]
		if !ok || parent == 0 || parent == pid {
			break
		}
		out = append(out, cmdline(parent))
		pid = parent
	}
	return out
}
