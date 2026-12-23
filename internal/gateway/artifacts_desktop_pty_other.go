//go:build !darwin && !linux && !windows

package gateway

import (
	"errors"
	"os"
	"os/exec"
)

var errNoDesktopPTY = errors.New("native pty unavailable on this platform")

func openDesktopPTY(_, _ int) (*os.File, *os.File, error) {
	return nil, nil, errNoDesktopPTY
}

func resizeDesktopPTY(_ *os.File, _, _ int) error { return nil }

func setDesktopPTYAttr(_ *exec.Cmd) {}
