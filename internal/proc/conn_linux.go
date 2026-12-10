package proc

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// connOwner reads /proc: the connected socket (st 01) with client's port
// as its own and server's as its peer's, from /proc/net/tcp and tcp6, then
// the process holding it, among those whose descriptors this user may
// read.
func connOwner(client, server netip.AddrPort) (int, error) {
	inode := ""
	read := false
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		read = true
		if inode = connInode(string(b), client.Port(), server.Port()); inode != "" {
			break
		}
	}
	if !read {
		return 0, fmt.Errorf("can't read /proc/net/tcp")
	}
	if inode == "" {
		return 0, ErrNoOwner
	}
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return 0, err
	}
	want, self := "socket:["+inode+"]", os.Getpid()
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil || pid == self {
			continue
		}
		fds, err := os.ReadDir(filepath.Join("/proc", d.Name(), "fd"))
		if err != nil {
			continue
		}
		for _, fd := range fds {
			if l, err := os.Readlink(filepath.Join("/proc", d.Name(), "fd", fd.Name())); err == nil && l == want {
				return pid, nil
			}
		}
	}
	return 0, ErrNoOwner
}

// parent is the fourth field of /proc/<pid>/stat, after the name in
// parentheses, which may itself hold spaces and parentheses.
func parent(pid int) int {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}
