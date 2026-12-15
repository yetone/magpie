package plugin

import (
	"errors"
	"strings"
	"testing"
)

// Options are weighed as a page sends them: compact, with < > & as
// written, so a prompt full of tags isn't refused at a sixth of the limit
// (#5688). One byte over is refused with the size, whichever way they
// come (SetOptions, SetPageOptions).
func TestOptionsFitMaxOptions(t *testing.T) {
	at := func(n int) map[string]any {
		// {"data":"…"} is the value and 11 bytes
		return map[string]any{"data": strings.Repeat("<", n-11)}
	}
	if err := optionsFit(at(MaxOptions)); err != nil {
		t.Fatalf("options of exactly MaxOptions: %v", err)
	}
	var big *OptionsTooLargeError
	if err := optionsFit(at(MaxOptions + 1)); !errors.As(err, &big) || big.Size != MaxOptions+1 {
		t.Fatalf("one byte over: %v", err)
	}
	if err := SetPageOptions("/nowhere/page", at(MaxOptions+1)); !errors.As(err, &big) {
		t.Errorf("a page's set over the limit: %v", err)
	}
	if err := SetOptions("nowhere", at(MaxOptions+1)); !errors.As(err, &big) {
		t.Errorf("a set over the limit: %v", err)
	}
	if optionsFit(nil) != nil {
		t.Error("no options")
	}
}
