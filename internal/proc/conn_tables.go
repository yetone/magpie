package proc

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// The readers of each system's connection table, built everywhere so
// their tests run on every machine.

// connInode is the inode of the connected socket (st 01) whose own port
// is lport and whose peer's is fport, in a /proc/net/tcp table; "" when
// there is none.
func connInode(table string, lport, fport uint16) string {
	lw, fw := fmt.Sprintf(":%04X", lport), fmt.Sprintf(":%04X", fport)
	for _, l := range strings.Split(table, "\n")[1:] {
		f := strings.Fields(l)
		if len(f) < 10 || f[3] != "01" || !strings.HasSuffix(strings.ToUpper(f[1]), lw) || !strings.HasSuffix(strings.ToUpper(f[2]), fw) {
			continue
		}
		if f[9] != "0" {
			return f[9]
		}
	}
	return ""
}

// tableOwner reads a MIB_TCPTABLE_OWNER_PID (or its IPv6 twin): a count,
// then rows of rowSize bytes, each with its ports (in network order, in
// the low two bytes of a DWORD) at local and remote and its owner at
// owner.
func tableOwner(b []byte, rowSize, local, remote, owner int, lport, fport uint16, self int) (int, bool) {
	if len(b) < 4 {
		return 0, false
	}
	n := int(binary.LittleEndian.Uint32(b))
	port := func(row []byte, at int) uint16 { return binary.BigEndian.Uint16(row[at : at+2]) }
	for i := 0; i < n; i++ {
		at := 4 + i*rowSize
		if at+rowSize > len(b) {
			break
		}
		row := b[at : at+rowSize]
		pid := int(binary.LittleEndian.Uint32(row[owner:]))
		if port(row, local) == lport && port(row, remote) == fport && pid != self && pid != 0 {
			return pid, true
		}
	}
	return 0, false
}
