//go:build !darwin && !linux && !windows

package proc

import "time"

func work(int) (time.Duration, error) { return 0, ErrNoWork }
