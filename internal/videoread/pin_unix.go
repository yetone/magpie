//go:build !windows && !darwin

package videoread

import "context"

// pin has the process open the file by the descriptor it is given: on Linux
// that opens the same inode afresh, whatever became of its path.
func (s *source) pin(context.Context) error {
	s.path, s.inher = "/dev/fd/3", true
	return nil
}
