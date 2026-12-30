package update

import "golang.org/x/sys/unix"

// macOSVersion is this Mac's macOS, "12.7.6", or "" when it doesn't say.
func macOSVersion() string {
	v, err := unix.Sysctl("kern.osproductversion")
	if err != nil {
		return ""
	}
	return v
}
