package netguard

import (
	"errors"
	"testing"
)

func TestHold(t *testing.T) {
	if err := Held("api.openai.com:443"); err != nil {
		t.Fatalf("held before anything held it: %v", err)
	}
	no := errors.New("no")
	undo := Hold(func(addr string) error {
		if addr == "127.0.0.1:1" {
			return nil
		}
		return no
	})
	if err := Held("127.0.0.1:1"); err != nil {
		t.Errorf("an address let by: %v", err)
	}
	if err := Held("api.openai.com:443"); err != no {
		t.Errorf("a refused address: %v", err)
	}
	inner := Hold(nil)
	if err := Held("api.openai.com:443"); err != nil {
		t.Errorf("held by nothing: %v", err)
	}
	inner()
	if err := Held("api.openai.com:443"); err != no {
		t.Errorf("not put back: %v", err)
	}
	undo()
	if err := Held("api.openai.com:443"); err != nil {
		t.Errorf("still held: %v", err)
	}
}
