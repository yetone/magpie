package plugin

import (
	"context"
	"os"
	"strings"
)

// NotLoadedError is a request for a provider whose plugin the host runs
// without: it failed as it loaded, or its folder can't be read now. The
// provider is still listed, from what magpie kept of it (Cached), and its
// requests are refused, sent nowhere.
type NotLoadedError struct {
	Provider string
	// Package is the plugin's, "" when magpie doesn't know which it was.
	Package string
	// Why is the first line of what the host said of its load, "" when it
	// said nothing.
	Why string
}

// NotLoadedWords are in every NotLoadedError, for the gateway to know one
// by once it is a reply's body.
const NotLoadedWords = "isn't loaded, so magpie sends its requests nowhere"

func (e *NotLoadedError) Error() string {
	who := e.Package
	if who == "" {
		who = "the plugin serving " + e.Provider
	}
	s := who + " " + NotLoadedWords
	if e.Why != "" {
		s += ": " + e.Why
	}
	return s + " (see it on Plugins › Installed)"
}

// noServer begins what host.js says of a provider no plugin it loaded signs
// in to (NO_SERVER there).
const noServer = "no loaded plugin serves "

// notLoaded is err, or, when it is the host's word that no plugin it loaded
// serves provider, the *NotLoadedError with why.
func notLoaded(ctx context.Context, provider string, err error) error {
	if err == nil || !strings.HasPrefix(err.Error(), noServer) {
		return err
	}
	e := &NotLoadedError{Provider: provider}
	for _, p := range Cached() {
		if p.ID != provider {
			continue
		}
		e.Package = brief(PackageName(p.Spec))
		loaded, _ := Plugins(ctx)
		for _, l := range loaded {
			if l.Spec == p.Spec {
				e.Why = brief(l.Error)
			}
		}
		break
	}
	return e
}

// brief is the first line of s, a load's error (a JS stack often) or a
// plugin's folder, short enough for a reply and with the user's home as ~:
// the reply goes to whoever asked, a shared key's holder among them.
func brief(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		s = strings.ReplaceAll(s, home, "~")
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return strings.TrimSpace(s)
}
