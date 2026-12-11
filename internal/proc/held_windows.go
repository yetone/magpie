package proc

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// appMemory reads the working set of root and of every process under it
// (WebView2's msedgewebview2 processes are), from one Toolhelp snapshot.
// A process is taken as a child only when it started after its parent:
// Windows hands a parent's id on once that parent ends.
func appMemory(root int) ([]Held, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	type entry struct {
		ppid int
		name string
	}
	all := map[int]entry{}
	kids := map[int][]int{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == 0 {
			continue
		}
		pid, ppid := int(e.ProcessID), int(e.ParentProcessID)
		all[pid] = entry{ppid, windows.UTF16ToString(e.ExeFile[:])}
		if pid != ppid {
			kids[ppid] = append(kids[ppid], pid)
		}
	}
	if err != windows.ERROR_NO_MORE_FILES {
		return nil, err
	}
	if _, ok := all[root]; !ok {
		return nil, errors.New("no such process")
	}
	var out []Held
	read := func(pid int) (int64, windows.Filetime, bool) {
		var zero windows.Filetime
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			return 0, zero, false
		}
		defer windows.CloseHandle(h)
		var created, exited, kernel, user windows.Filetime
		if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
			return 0, zero, false
		}
		var c processMemoryCounters
		c.cb = uint32(unsafe.Sizeof(c))
		if ok, _, _ := processMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.cb)); ok == 0 {
			return 0, zero, false
		}
		return int64(c.workingSetSize), created, true
	}
	n, start, ok := read(root)
	if !ok {
		return nil, errors.New("the process can't be read")
	}
	out = append(out, Held{PID: root, PPID: all[root].ppid, Name: all[root].name, Bytes: n})
	type step struct {
		pid     int
		started int64
	}
	seen := map[int]bool{root: true}
	for queue := []step{{root, start.Nanoseconds()}}; len(queue) > 0; queue = queue[1:] {
		for _, k := range kids[queue[0].pid] {
			if seen[k] {
				continue
			}
			seen[k] = true
			n, started, ok := read(k)
			if !ok || started.Nanoseconds() < queue[0].started {
				continue
			}
			out = append(out, Held{PID: k, PPID: queue[0].pid, Name: all[k].name, Bytes: n})
			queue = append(queue, step{k, started.Nanoseconds()})
		}
	}
	return out, nil
}
