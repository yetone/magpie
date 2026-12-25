//go:build !darwin || !cgo

package proc

import "os/exec"

// RunOf is cmd.Run, OutputOf cmd.Output and CombinedOutputOf
// cmd.CombinedOutput. On macOS they start the program without a fork
// (spawn_darwin.go); elsewhere os/exec does already (Linux's child shares
// the memory until it runs, Windows has no fork).
func RunOf(cmd *exec.Cmd) error { return cmd.Run() }

func OutputOf(cmd *exec.Cmd) ([]byte, error) { return cmd.Output() }

func CombinedOutputOf(cmd *exec.Cmd) ([]byte, error) { return cmd.CombinedOutput() }
