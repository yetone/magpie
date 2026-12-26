package provider

import (
	"net"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/urlmemo"
)

// A model server on this computer's loopback (Ollama, LM Studio, llama.cpp
// and the other local presets at their own address, or any provider whose
// URLs are on localhost) answers only here: another computer that syncs it
// gets a provider it can't reach, and one that has no such server can't
// remove it without taking it from this computer too (A11enChanne1 on X: a
// Mac that runs no local model and a Windows PC that does, on one sync).
// Such a provider is kept on this computer, as Only on this device keeps
// one (ThisDevice), unless the user turned that off for it (SyncLocal),
// as for a server each computer runs alike. A local preset at a LAN
// address is reachable from the others, and syncs.

// OnThisDevice is whether sync keeps p on this computer: neither sent out
// nor replaced or removed by another computer's copy of its id.
func (p *Provider) OnThisDevice() bool {
	if p.ThisDevice {
		return true
	}
	return !p.SyncLocal && p.OnLoopback()
}

// OnLoopback is whether every URL p is reached at is on this computer's
// loopback (localhost, 127.0.0.0/8, ::1, or the unspecified address a
// local server's own docs give), with at least one set.
func (p *Provider) OnLoopback() bool {
	n := 0
	for _, raw := range []string{p.Chat, p.Responses, p.Anthropic, p.Gemini, p.Decide, p.Decisions} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !loopbackURL(raw) {
			return false
		}
		n++
	}
	return n > 0
}

func loopbackURL(raw string) bool {
	u, err := urlmemo.Parse(WithScheme(raw, "http"))
	if err != nil {
		return false
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// KeptHere is the ids of the providers sync keeps on this computer
// (OnThisDevice). A providers.json that can't be read is an error, never
// none: read as none, a sync would send what replaces or removes them
// elsewhere.
func KeptHere() ([]string, error) {
	f, err := read()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range f.Providers {
		if p.OnThisDevice() {
			out = append(out, p.ID)
		}
	}
	return out, nil
}

// PluginsKeptHere is the installed plugins, by name (plugin.Name), that
// serve a provider sync keeps on this computer (KeptHere): removed on
// another computer, one stays here, or the provider kept would have nothing
// left to serve it (#7229). One not known to serve anything (the plugins
// not listed yet, or it failed to load) is named too while a provider kept
// here has no plugin known to be its own.
func PluginsKeptHere() ([]string, error) {
	f, err := read()
	if err != nil {
		return nil, err
	}
	kept := map[string]bool{}
	for _, p := range f.Providers {
		if p.OnThisDevice() && OnlyPicks(p) { // one with an endpoint is the user's own
			kept[p.ID] = true
		}
	}
	if len(kept) == 0 {
		return nil, nil
	}
	listed, _ := plugin.Listed()
	entries := plugin.Load().Plugins
	serves := map[string][]string{} // what each serves, by its spec
	for _, pp := range listed {
		serves[pp.Spec] = append(serves[pp.Spec], PluginID(pp.ID))
	}
	for _, e := range entries {
		serves[e.Spec] = append(serves[e.Spec], MovedOnto(e.Spec)...)
	}
	orphan := false
	for id := range kept {
		orphan = orphan || !slices.Contains(accountIDs, id) && !slices.ContainsFunc(entries, func(e plugin.Entry) bool {
			return slices.Contains(serves[e.Spec], id)
		})
	}
	var out []string
	for _, e := range entries {
		ids := serves[e.Spec]
		if len(ids) == 0 && orphan || slices.ContainsFunc(ids, func(id string) bool { return kept[id] }) {
			if name := plugin.Name(e.Spec); !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out, nil
}
