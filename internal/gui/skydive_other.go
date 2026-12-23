//go:build !darwin && !nogui

package gui

// Skydive's window is the Mac app's (skydive_darwin.go).
type skydiveHost struct{}

func (h *host) startSkydive(int) {}
func (h *host) leaveSkydive()    {}
func (h *host) zoomSkydive()     {}
