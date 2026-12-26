package videoread

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
)

// open opens the file at path once, and judges what it opened rather than
// what path names: a file put in its place later is never read.
func open(path string) (*source, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("the path has to be an absolute one")
	}
	f, err := openFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("there is no %s on the computer magpie runs on, and it reads files of that computer only", path)
	}
	if err != nil {
		return nil, err
	}
	s := &source{file: f}
	if err := s.judge(); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *source) judge() error {
	st, err := s.file.Stat()
	if err != nil {
		return err
	}
	if st.IsDir() {
		return errors.New("it is a folder")
	}
	if !st.Mode().IsRegular() {
		return errors.New("it is not a regular file")
	}
	head := make([]byte, sniffBytes)
	n, err := s.file.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return err
	}
	if s.kind = sniff(head[:n]); s.kind == notVideo {
		return errors.New("its content is not a video this reads: MP4, MOV, MKV, WebM or AVI")
	}
	return nil
}

// ready gives the opened file the path it is decoded by. That may copy all
// of it (see pin on macOS), so only a read whose turn it is does this.
func (s *source) ready(ctx context.Context) (err error) {
	if s.dir, err = appdir.MkdirTemp("", "magpie-video-"); err != nil {
		return err
	}
	if err := s.pin(ctx); err != nil {
		return fmt.Errorf("it couldn't be opened for decoding: %w", err)
	}
	return nil
}

// stillAt is whether path still names the opened file. One replaced or
// deleted meanwhile can't be opened again on macOS.
func (s *source) stillAt(path string) bool {
	opened, err := s.file.Stat()
	if err != nil {
		return false
	}
	named, err := os.Stat(path)
	return err == nil && os.SameFile(opened, named)
}

func (s *source) close() {
	s.file.Close()
	if s.dir != "" {
		os.RemoveAll(s.dir)
	}
}
