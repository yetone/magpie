package plugin

import (
	"cmp"
	"fmt"

	"github.com/yetone/magpie/internal/update"
)

// safeFrom is the provider the community package pkg serves and its first
// version without a hole that lets a request's own words act on this
// computer, "" for a package that never had one. An older one is updated
// at once (provider.RaiseUnsafe), and is sent nothing until it is.
func safeFrom(pkg string) (provider, from string) {
	switch pkg {
	// agy-tui types a message into the agy program's prompt. Up to 0.1.117
	// the escape that ends a paste, in a caller's words, ended it early,
	// and the rest reached agy as keys, its shell mode's among them: a
	// message ran a command here.
	case "@magpie-community/opencode-agy-tui-auth":
		return "agy-tui", "0.1.118"
	}
	return "", ""
}

// UnsafeError is a plugin installed at a version below its safe one.
type UnsafeError struct{ Package, Version, From string }

// UnsafeWords are in every UnsafeError, for the gateway to know one by once
// it is a reply's body.
const UnsafeWords = "can be made to run commands on this computer"

func (e *UnsafeError) Error() string {
	return fmt.Sprintf("%s %s "+UnsafeWords+" by a message sent to it, so magpie sends it nothing until it is %s or newer: update it on Plugins › Installed", e.Package, cmp.Or(e.Version, "(its version can't be read)"), e.From)
}

// Unsafe is the *UnsafeError of e while the version of it installed is
// below its safe one, or can't be read, and nil otherwise. One run from a
// folder is the user's own copy of the code, with what they changed in it:
// its version says nothing of the hole.
func Unsafe(e Entry) *UnsafeError {
	if IsPath(e.Spec) {
		return nil
	}
	pkg := PackageName(e.Spec)
	_, from := safeFrom(pkg)
	if from == "" {
		return nil
	}
	v := Installed(e.Spec)
	if v != "" && !update.Newer(from, v) {
		return nil
	}
	return &UnsafeError{Package: pkg, Version: v, From: from}
}
