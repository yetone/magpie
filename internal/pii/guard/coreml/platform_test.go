package coreml

import (
	"go/build"
	"testing"
)

// Intel Macs use Guard's CPU reader. Only Apple Silicon builds with cgo
// should link the native prediction backend.
func TestDarwinPredictionBackend(t *testing.T) {
	for _, tc := range []struct {
		arch string
		cgo  bool
		ml   bool
	}{{"amd64", true, false}, {"arm64", true, true}, {"amd64", false, false}, {"arm64", false, false}} {
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "darwin", tc.arch, tc.cgo
		pkg, err := ctx.ImportDir(".", 0)
		if err != nil {
			t.Fatal(err)
		}
		if native := len(pkg.CgoFiles) != 0; native != tc.ml {
			t.Errorf("darwin/%s cgo=%t: native prediction backend = %t, want %t", tc.arch, tc.cgo, native, tc.ml)
		}
	}
}
