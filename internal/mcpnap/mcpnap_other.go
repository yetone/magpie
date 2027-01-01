//go:build !darwin && !linux

package mcpnap

import (
	"errors"
	"io"
	"os"
)

// Input is f: a process can't turn into another program here.
func Input(f *os.File, small func() string, exec Exec, s Server) io.Reader { return f }

// Napping reports whether this process is a server's nap.
func Napping() bool { return false }

// Wait is the nap, which there is none of here.
func Wait() error { return errors.New("magpie's MCP servers don't nap on this system") }
