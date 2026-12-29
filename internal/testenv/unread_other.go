//go:build !darwin && !linux

package testenv

import "testing"

func changeStamp(*testing.T, string) int64 { return 0 }
