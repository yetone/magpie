//go:build darwin && cgo

package proc

/*
#include <libproc.h>
#include <stdlib.h>
#include <sys/proc_info.h>
#include <arpa/inet.h>

// magpie_conn_owner walks every process's sockets for the TCP one whose
// own port is lport and whose peer's is fport. -1 when the processes
// can't be listed, 0 when none has it.
static int magpie_conn_owner(int lport, int fport, int self) {
	int n = proc_listallpids(NULL, 0);
	if (n <= 0) return -1;
	n += 64;
	pid_t *pids = calloc((size_t)n, sizeof(pid_t));
	if (pids == NULL) return -1;
	n = proc_listallpids(pids, n * (int)sizeof(pid_t));
	int found = 0;
	for (int i = 0; i < n && found == 0; i++) {
		pid_t pid = pids[i];
		if (pid <= 0 || pid == self) continue;
		int size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, NULL, 0);
		if (size <= 0) continue;
		size += 16 * PROC_PIDLISTFD_SIZE; // room for what it opens meanwhile
		struct proc_fdinfo *fds = malloc((size_t)size);
		if (fds == NULL) continue;
		size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, fds, size);
		int count = size > 0 ? size / PROC_PIDLISTFD_SIZE : 0;
		for (int j = 0; j < count; j++) {
			if (fds[j].proc_fdtype != PROX_FDTYPE_SOCKET) continue;
			struct socket_fdinfo si;
			if (proc_pidfdinfo(pid, fds[j].proc_fd, PROC_PIDFDSOCKETINFO, &si, sizeof si) < (int)sizeof si) continue;
			if (si.psi.soi_kind != SOCKINFO_TCP) continue;
			struct in_sockinfo *in = &si.psi.soi_proto.pri_tcp.tcpsi_ini;
			if (ntohs((uint16_t)in->insi_lport) == lport && ntohs((uint16_t)in->insi_fport) == fport) {
				found = pid;
				break;
			}
		}
		free(fds);
	}
	free(pids);
	return found;
}

static int magpie_parent(int pid) {
	struct proc_bsdshortinfo info;
	if (proc_pidinfo(pid, PROC_PIDT_SHORTBSDINFO, 0, &info, sizeof info) < (int)sizeof info) return 0;
	return (int)info.pbsi_ppid;
}
*/
import "C"

import (
	"errors"
	"net/netip"
	"os"
)

func connOwner(client, server netip.AddrPort) (int, error) {
	pid := int(C.magpie_conn_owner(C.int(client.Port()), C.int(server.Port()), C.int(os.Getpid())))
	switch {
	case pid < 0:
		return 0, errors.New("can't list the processes")
	case pid == 0:
		return 0, ErrNoOwner
	}
	return pid, nil
}

func parent(pid int) int { return int(C.magpie_parent(C.int(pid))) }
