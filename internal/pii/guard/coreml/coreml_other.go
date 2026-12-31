//go:build !darwin || !arm64 || !cgo

package coreml

import "errors"

// Available says CoreML is here: only on an Apple silicon Mac
// (coreml_darwin.go). An Intel Mac reads on the CPU: there CoreML failed
// every window in Espresso, and each was read on the CPU again (#8586).
const Available = false

var errNone = errors.New("no CoreML here")

func Compile(pkg, out string) error { return errNone }

type Model struct {
	Device    string
	DeviceErr error
}

func Plan(path string) ([3]float64, error) { return [3]float64{}, errNone }

func System() string { return "" }

func Open(path, device string) (*Model, error) { return nil, errNone }

// ErrClosed is Run's error on a Model that was closed.
var ErrClosed = errors.New("the CoreML model was closed")

func (*Model) Close() {}

func (*Model) Run(out, x, mask []float32, s, h, k int) error { return errNone }
