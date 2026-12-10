package proc

import (
	"encoding/binary"
	"testing"
)

// A row is taken only connected (01), with the client's port its own and
// the server's its peer's: magpie's own row (the ports the other way
// round) and a listener on the client's port are not it.
func TestConnInode(t *testing.T) {
	table := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:0D61 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 111 1 0000000000000000 100 0 0 10 0
   1: 0100007F:0D61 0100007F:C350 01 00000000:00000000 00:00000000 00000000  1000        0 222 1 0000000000000000 20 4 30 10 -1
   2: 0100007F:C350 0100007F:0D61 01 00000000:00000000 00:00000000 00000000  1000        0 333 1 0000000000000000 20 4 30 10 -1
   3: 0100007F:C351 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 444 1 0000000000000000 100 0 0 10 0
`
	if got := connInode(table, 50000, 3425); got != "333" {
		t.Fatalf("inode %q, want 333", got)
	}
	if got := connInode(table, 50001, 3425); got != "" {
		t.Fatalf("no such connection, read %q", got)
	}
}

// Rows are read with their ports in network order and the owner after
// them, in both tables' layouts; magpie's own row is skipped.
func TestTableOwner(t *testing.T) {
	for _, c := range []struct {
		name                          string
		rowSize, local, remote, owner int
	}{{"v4", 24, 8, 16, 20}, {"v6", 56, 20, 44, 52}} {
		b := make([]byte, 4+3*c.rowSize)
		binary.LittleEndian.PutUint32(b, 3)
		row := func(i int, lport, fport uint16, pid uint32) {
			r := b[4+i*c.rowSize:]
			binary.BigEndian.PutUint16(r[c.local:], lport)
			binary.BigEndian.PutUint16(r[c.remote:], fport)
			binary.LittleEndian.PutUint32(r[c.owner:], pid)
		}
		row(0, 3425, 50000, 10) // magpie's own end
		row(1, 50000, 3425, 10) // the same ports, held by magpie: skipped
		row(2, 50000, 3425, 77)
		if pid, ok := tableOwner(b, c.rowSize, c.local, c.remote, c.owner, 50000, 3425, 10); !ok || pid != 77 {
			t.Fatalf("%s: owner %d %v, want 77", c.name, pid, ok)
		}
		if _, ok := tableOwner(b, c.rowSize, c.local, c.remote, c.owner, 50001, 3425, 10); ok {
			t.Fatalf("%s: found a connection nobody has", c.name)
		}
	}
}
