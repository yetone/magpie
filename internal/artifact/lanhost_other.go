//go:build !darwin && !windows

package artifact

import (
	"os"
	"strings"
)

// machineID names this computer: the id its system was installed with,
// which a copy of magpie's folder on another one doesn't carry. "" when it
// can't be read.
func machineID() string {
	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) != "" {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}
