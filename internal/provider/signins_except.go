package provider

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/plugin"
)

// Subscriptions whose sign-ins a sync leaves out on one computer
// (Ethereal499 on X: Claude's accounts kept out, since Claude is wary of
// the place they are used from). Their accounts here never go up, and
// theirs on the server are never put in here; the server's are carried
// through as they are, for the computers that do sync them, and nothing
// here is taken away for their missing there.

// Except splits s by subscription: kept is s without the sign-ins of the
// subscriptions named in except (provider ids, a built-in's or its
// plugin's, either naming both), held is theirs alone. With none named,
// kept is s itself and held nil; a nil s gives nil for both.
func (s *SignIns) Except(except []string) (kept, held *SignIns) {
	if s == nil || len(except) == 0 {
		return s, nil
	}
	out := exceptIDs(except)
	if len(out) == 0 {
		return s, nil
	}
	kept, held = &SignIns{}, &SignIns{}
	for _, l := range s.Logins {
		if out[l.Agent] {
			held.Logins = append(held.Logins, l)
		} else {
			kept.Logins = append(kept.Logins, l)
		}
	}
	for k, raw := range s.Plugins {
		to := kept
		if out[plugin.ProviderOf(k)] {
			to = held
		}
		if to.Plugins == nil {
			to.Plugins = map[string]json.RawMessage{}
		}
		to.Plugins[k] = raw
	}
	if agent, _, _ := strings.Cut(s.Codex, "|"); s.Codex != "" && out[agent] {
		held.Codex = s.Codex
	} else {
		kept.Codex = s.Codex
	}
	for id, name := range s.Stay {
		if out[id] {
			if held.Stay == nil {
				held.Stay = map[string]string{}
			}
			held.Stay[id] = name
		} else {
			if kept.Stay == nil {
				kept.Stay = map[string]string{}
			}
			kept.Stay[id] = name
		}
	}
	for id, name := range s.Local {
		if out[id] {
			if held.Local == nil {
				held.Local = map[string]string{}
			}
			held.Local[id] = name
		} else {
			if kept.Local == nil {
				kept.Local = map[string]string{}
			}
			kept.Local[id] = name
		}
	}
	if len(held.Logins) == 0 && held.Plugins == nil && held.Codex == "" && len(held.Stay) == 0 && len(held.Local) == 0 {
		held = nil
	}
	return kept, held
}

// With is s with held's sign-ins put back beside its own, as Except took
// them out: held's plugins and Codex only where s has none of its own.
func (s *SignIns) With(held *SignIns) *SignIns {
	if held == nil {
		return s
	}
	out := &SignIns{}
	if s != nil {
		out.Logins, out.Codex = append(out.Logins, s.Logins...), s.Codex
		out.Plugins = maps.Clone(s.Plugins)
	}
	out.Logins = append(out.Logins, held.Logins...)
	for k, raw := range held.Plugins {
		if _, ok := out.Plugins[k]; ok {
			continue
		}
		if out.Plugins == nil {
			out.Plugins = map[string]json.RawMessage{}
		}
		out.Plugins[k] = raw
	}
	if out.Codex == "" {
		out.Codex = held.Codex
	}
	for _, from := range []*SignIns{s, held} {
		if from == nil {
			continue
		}
		for id, name := range from.Stay {
			if out.Stay == nil {
				out.Stay = map[string]string{}
			}
			if _, ok := out.Stay[id]; !ok {
				out.Stay[id] = name
			}
		}
		for id, name := range from.Local {
			if out.Local == nil {
				out.Local = map[string]string{}
			}
			if _, ok := out.Local[id]; !ok {
				out.Local[id] = name
			}
		}
	}
	return out
}

// exceptIDs are the provider ids in except, each with its other id: the
// plugin signed in beside a subscription (claude-plugin) and the
// subscription a -plugin id stands beside.
func exceptIDs(except []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range except {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		out[id], out[id+"-plugin"] = true, true
		if base, ok := strings.CutSuffix(id, "-plugin"); ok && base != "" {
			out[base] = true
		}
	}
	return out
}

// Kept are the subscriptions, by id, that s names as signed in where it was
// collected and never carried (Stay and Local), sorted; nil for none.
func (s *SignIns) Kept() []string {
	if s == nil {
		return nil
	}
	ids := slices.Collect(maps.Keys(s.Stay))
	for id := range s.Local {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// LetGo is s without the subscriptions named in ids in its Stay and Local:
// a computer that named them at its last sync and has them signed in no
// more, so the server's file stops telling the others to sign in to them
// (#9861). One another computer still has signed in is named again by its
// next sync. s itself is left as it is.
func (s *SignIns) LetGo(ids []string) *SignIns {
	if s == nil || len(ids) == 0 {
		return s
	}
	out := *s
	out.Stay, out.Local = maps.Clone(s.Stay), maps.Clone(s.Local)
	for _, id := range ids {
		delete(out.Stay, id)
		delete(out.Local, id)
	}
	if len(out.Stay) == 0 {
		out.Stay = nil
	}
	if len(out.Local) == 0 {
		out.Local = nil
	}
	return &out
}
