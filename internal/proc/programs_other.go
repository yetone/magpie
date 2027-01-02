//go:build !darwin

package proc

import "errors"

func programs(string) ([]Program, error) { return nil, errors.New("only asked on a Mac") }
