//go:build !linux

package proc

import "context"

func matching(ctx context.Context, pattern string) ([]Process, error) { return pgrep(ctx, pattern) }
