//go:build !darwin && !windows

package uilang

import "os"

// System is the system's language, as the environment names it.
func System() string { return Env(os.Getenv) }

// Systems are all of the ones it names, the most preferred first.
func Systems() []string {
	if l := System(); l != "" {
		return []string{l}
	}
	return nil
}
