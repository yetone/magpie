package uilang

import (
	"os"

	"github.com/yetone/magpie/internal/proc"
)

// System is the first of the Mac's preferred languages, the one the
// page's navigator.language is; an app opened from Finder has no LANG.
func System() string {
	if ls := Systems(); len(ls) > 0 {
		return ls[0]
	}
	return ""
}

// Systems are all of them, the most preferred first.
func Systems() []string {
	if out, err := proc.OutputOf(proc.Command("defaults", "read", "-g", "AppleLanguages")); err == nil {
		if ls := appleLangs(string(out)); len(ls) > 0 {
			return ls
		}
	}
	if l := Env(os.Getenv); l != "" {
		return []string{l}
	}
	return nil
}
