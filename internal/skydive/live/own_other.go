//go:build !(darwin && cgo && !nogui)

package live

import (
	"errors"

	"github.com/yetone/magpie/internal/skydive"
)

func ownApp(string) string { return "" }

// Own says the engine is an app of its own: never here.
func Own() bool { return false }

// OldGrants says magpie itself has permissions the engine needed of it.
func OldGrants() bool { return false }

// GiveBack takes them from it.
func GiveBack() error { return errors.ErrUnsupported }

func spawnOwn(string) (skydive.Process, error) {
	return skydive.Process{}, errors.ErrUnsupported
}
