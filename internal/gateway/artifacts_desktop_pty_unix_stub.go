//go:build !windows

package gateway

import "errors"

var errPlatformPTYFallback = errors.New("use unix pty")

func startPlatformPTY(_ string, _ []string, _ string, _ []string, _, _ int) (desktopPTYHandle, error) {
	return nil, errPlatformPTYFallback
}
