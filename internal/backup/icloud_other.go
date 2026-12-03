//go:build !darwin

package backup

import "io/fs"

// dataless is a Mac's only (icloud_darwin.go).
func dataless(fs.FileInfo) bool { return false }
