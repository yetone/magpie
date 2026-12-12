package proc

import (
	"errors"
	"net/netip"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getExtendedTcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

const tcpTableOwnerPIDConnections = 4 // TCP_TABLE_OWNER_PID_CONNECTIONS

// connOwner reads the TCP table with each connection's owner
// (GetExtendedTcpTable), IPv4's for a v4 client and IPv6's for a v6 one,
// and takes the row with client's port as its own and server's as its
// peer's.
func connOwner(client, server netip.AddrPort) (int, error) {
	family, rowSize, local, remote, owner := uint32(windows.AF_INET), 24, 8, 16, 20 // MIB_TCPROW_OWNER_PID
	if client.Addr().Unmap().Is6() {
		family, rowSize, local, remote, owner = windows.AF_INET6, 56, 20, 44, 52 // MIB_TCP6ROW_OWNER_PID
	}
	b, err := tcpTable(family)
	if err != nil {
		return 0, err
	}
	pid, ok := tableOwner(b, rowSize, local, remote, owner, client.Port(), server.Port(), os.Getpid())
	if !ok {
		return 0, ErrNoOwner
	}
	return pid, nil
}

func tcpTable(family uint32) ([]byte, error) {
	if err := getExtendedTcpTable.Find(); err != nil {
		return nil, err
	}
	size := uint32(64 << 10)
	for range 4 {
		b := make([]byte, size)
		r, _, _ := getExtendedTcpTable.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), tcpTableOwnerPIDConnections, 0)
		switch windows.Errno(r) {
		case 0:
			return b[:size], nil
		case windows.ERROR_INSUFFICIENT_BUFFER:
			size += 4 << 10 // connections opened meanwhile
			continue
		default:
			return nil, windows.Errno(r)
		}
	}
	return nil, errors.New("the TCP table kept growing")
}

// parent asks pid's own process for the one that started it
// (NtQueryInformationProcess's ProcessBasicInformation), and only when it
// can't be opened (a protected process, another user's) takes a snapshot
// of every process. The snapshot was the only way before: 6ms a call on a
// Windows 11 box with a few hundred processes, and naming the app behind a
// new connection asks up to four times.
func parent(pid int) int {
	if p, ok := parentOf(pid); ok {
		return p
	}
	return parentInSnapshot(pid)
}

// parentOf is pid's parent as its own process tells it; false when it
// can't be asked.
func parentOf(pid int) (int, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var b windows.PROCESS_BASIC_INFORMATION
	if err := windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&b), uint32(unsafe.Sizeof(b)), nil); err != nil {
		return 0, false
	}
	return int(b.InheritedFromUniqueProcessId), true
}

// parentInSnapshot is pid's parent as a snapshot of every process has it.
func parentInSnapshot(pid int) int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if int(e.ProcessID) == pid {
			return int(e.ParentProcessID)
		}
	}
	return 0
}
