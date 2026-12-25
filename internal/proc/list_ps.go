//go:build !windows && !linux

package proc

import "context"

func list(ctx context.Context, _ string) ([]Process, error) { return psList(ctx) }

func family(ctx context.Context) ([]Kin, error) { return psFamily(ctx) }
