//go:build !darwin && !windows

package dirent

import "time"

func stats(string, Listing, Listing) (Listing, bool) { return nil, false }

func eachIn(string, func(string, Stat) bool) bool { return false }

func changedDeltaOfFile(string, time.Time) uint32 { return 0 }
