//go:build darwin && !cgo

package agent

import "errors"

// launchSetenv needs launchd's own calls: a build without cgo says so
// rather than put the key on launchctl's command line (setSessionEnv).
func launchSetenv(string, string) error {
	return errors.New("this build of magpie can't keep the key off a command line (built without cgo)")
}
