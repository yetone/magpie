package videoread

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// copyLimit is the largest video copied to be read, off a disk whose files
// can't be opened by inode.
var copyLimit int64 = 2 << 30

// byInode is the path that opens the file with st's inode, on the disks
// that have them (APFS, HFS+).
var byInode = func(st *syscall.Stat_t) string { return fmt.Sprintf("/.vol/%d/%d", st.Dev, st.Ino) }

// pin names the opened file by its inode, which stays its own while it is
// open. AVFoundation opens a path and takes no descriptor. Where there are
// no such names (exFAT, a network disk), a copy of the opened file is read.
func (s *source) pin(ctx context.Context) error {
	st, err := s.file.Stat()
	if err != nil {
		return err
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		p := byInode(sys)
		if named, err := os.Stat(p); err == nil && os.SameFile(named, st) {
			s.path = p
			return nil
		}
	}
	if st.Size() > copyLimit {
		return fmt.Errorf("it is on a disk it can't be read from in place, and at %d MB it is too large to copy: put it on this Mac's own disk", st.Size()>>20)
	}
	s.path = filepath.Join(s.dir, "video")
	to, err := os.OpenFile(s.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, &untilDone{ctx, io.NewSectionReader(s.file, 0, st.Size())})
	if e := to.Close(); err == nil {
		err = e
	}
	return err
}

// untilDone reads r until ctx ends.
type untilDone struct {
	ctx context.Context
	r   io.Reader
}

func (u *untilDone) Read(b []byte) (int, error) {
	if u.ctx.Err() != nil {
		return 0, context.Cause(u.ctx)
	}
	return u.r.Read(b)
}
