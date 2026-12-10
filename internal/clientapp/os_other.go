//go:build !darwin && !linux && !windows

package clientapp

func appOfExe(string) (App, bool) { return App{}, false }
