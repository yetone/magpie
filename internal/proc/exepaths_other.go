//go:build !darwin

package proc

import "errors"

func exePaths() ([]string, error) { return nil, errors.ErrUnsupported }
