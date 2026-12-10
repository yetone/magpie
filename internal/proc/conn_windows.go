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

func parent(pid int) int {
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
