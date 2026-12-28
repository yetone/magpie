package plugin

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"
)

// A download that goes on for waitTold is one the page says the host of, on
// the button that says Installing… or Updating… till then: with a registry
// that sends nothing, those words stood there for minutes with nothing to
// go by (#11353).

// waitTold is how long a download goes on before WaitingFor has it. Tests
// shorten it.
var waitTold = 10 * time.Second

// download is one under way: names it is looked for by (what was typed,
// the spec, its package), and the host asked.
type download struct {
	names []string
	host  string
	since time.Time
}

var (
	downloadsMu sync.Mutex
	downloads   = map[*download]bool{}
)

type typedAsKey struct{}

// withTyped is ctx for an install of what the user typed, which may stand
// for a package of another name (resolve).
func withTyped(ctx context.Context, typed string) context.Context {
	return context.WithValue(ctx, typedAsKey{}, WithoutUser(strings.TrimSpace(typed)))
}

// downloading keeps that spec's package is being had from host until the
// func it gives is called.
func downloading(ctx context.Context, spec, host string) func() {
	d := &download{names: []string{spec, Name(spec)}, host: host, since: time.Now()}
	if typed, _ := ctx.Value(typedAsKey{}).(string); typed != "" {
		d.names = append(d.names, typed)
	}
	downloadsMu.Lock()
	defer downloadsMu.Unlock()
	downloads[d] = true
	return func() {
		downloadsMu.Lock()
		defer downloadsMu.Unlock()
		delete(downloads, d)
	}
}

// WaitingFor is the host each plugin's download has been waiting for, or
// reading from, for waitTold and longer, by each name the plugin goes by.
func WaitingFor() map[string]string {
	downloadsMu.Lock()
	defer downloadsMu.Unlock()
	out := map[string]string{}
	for d := range downloads {
		if d.host == "" || time.Since(d.since) < waitTold {
			continue
		}
		for _, n := range d.names {
			out[n] = d.host
		}
	}
	return out
}

// silentAt is a download's error with the host that sent nothing, which
// Bun's own words leave out.
type silentAt struct {
	error
	host string
}

func (e *silentAt) Error() string { return e.error.Error() }
func (e *silentAt) Unwrap() error { return e.error }

// NoAnswerError is plugins not installed or updated because the host they
// are downloaded from sent nothing. What was installed before still is.
type NoAnswerError struct {
	Host    string
	Plugins []string
	// Git is whether it is a git repository's host, which another npm
	// registry is no way round
	Git bool
	Err error
}

func (e *NoAnswerError) Error() string {
	s := strings.Join(e.Plugins, ", ") + " couldn't be downloaded: " + e.Host + " didn't answer. Check the network or proxy, "
	if !e.Git {
		s += "or set another npm registry (magpie plugin registry), "
	}
	return s + "then try again"
}

func (e *NoAnswerError) Unwrap() error { return e.Err }

// noAnswer is err, of installing or updating spec, in words the user can
// act on when it is a host that sent nothing; Bun's own go to the log.
func noAnswer(ctx context.Context, spec string, err error) error {
	if err == nil || !wentSilent(err) || ctx.Err() != nil {
		return err
	}
	e := &NoAnswerError{Plugins: []string{WithoutUser(Name(spec))}, Err: err}
	var at *silentAt
	var quiet *hostQuiet
	switch {
	case errors.As(err, &at):
		e.Host = at.host
	case errors.As(err, &quiet):
		e.Host = quiet.host
	default:
		e.Host = silentHost(ctx, downloadHost(ctx, spec), err)
	}
	if e.Host == "" {
		return err
	}
	e.Git = IsGit(spec) && e.Host == downloadHost(ctx, spec)
	log.Printf("plugins: %s: %v", e.Plugins[0], err)
	return e
}

// joinUpdates is errs, of the updates of es, as one error: those that
// failed as one host didn't answer said together, any other with its
// plugin's name before it.
func joinUpdates(es []Entry, errs []error) error {
	var out []error
	type at struct {
		host string
		git  bool
	}
	silent := map[at]*NoAnswerError{}
	for i, err := range errs {
		if err == nil {
			continue
		}
		var e *NoAnswerError
		if !errors.As(err, &e) {
			out = append(out, fmt.Errorf("%s: %w", es[i].Spec, err))
			continue
		}
		k := at{e.Host, e.Git}
		if had := silent[k]; had != nil {
			had.Plugins = append(had.Plugins, e.Plugins...)
			had.Err = errors.Join(had.Err, e.Err)
			continue
		}
		silent[k] = &NoAnswerError{Host: e.Host, Plugins: slices.Clone(e.Plugins), Git: e.Git, Err: e.Err}
		out = append(out, silent[k])
	}
	return errors.Join(out...)
}
