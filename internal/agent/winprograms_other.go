//go:build !windows

package agent

func readWindowsPrograms() []winProgram { return nil }
