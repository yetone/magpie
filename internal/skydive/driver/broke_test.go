package driver_test

import (
	"context"
	"testing"

	"github.com/yetone/magpie/internal/skydive/driver"
)

// What the gateway panics on while it asks the model ends that task, which
// the user is told, and neither the session nor magpie.
func TestAModelThatPanics(t *testing.T) {
	m := newMac(t, driver.Options{})
	m.reply = func(_ context.Context, n int, _ driver.Ask) (driver.Reply, error) {
		if n == 1 {
			panic("on purpose")
		}
		return driver.Reply{Text: "It is a mail."}, nil
	}
	m.types("what is this")
	m.ends("magpie broke on this (its log says where)")
	m.types("again")
	m.ends("It is a mail.")
	m.did()
}
