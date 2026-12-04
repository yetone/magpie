//go:build linux && cgo && gtk3 && !nogui

package gui

import "C"

// The export lives apart from webprocess_gtk3.go, whose cgo preamble
// defines functions.
//
//export magpieWebProcessGone
func magpieWebProcessGone(id C.uint, reason C.int) {
	if f, ok := webProcessGone.Load(uint(id)); ok {
		f.(func(int))(int(reason))
	}
}

//export magpieWebViewGone
func magpieWebViewGone(id C.uint) {
	webProcessGone.Delete(uint(id))
}
