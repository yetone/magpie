package mcpnap

import "golang.org/x/sys/unix"

// unread is the ioctl that says how much there is to read, FIONREAD.
const unread = unix.TIOCINQ
