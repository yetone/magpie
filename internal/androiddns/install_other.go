//go:build !linux

package androiddns

// Install does nothing here: only a Linux or Android build can run on
// Android, where Go's resolver finds no resolv.conf (see androiddns.go).
func Install() {}
