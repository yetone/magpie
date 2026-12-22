package provider

import (
	"net"
	"strings"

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
func (p Provider) OnThisDevice() bool {
	if p.ThisDevice {
		return true
	}
	return !p.SyncLocal && p.OnLoopback()
}

// OnLoopback is whether every URL p is reached at is on this computer's
// loopback (localhost, 127.0.0.0/8, ::1, or the unspecified address a
// local server's own docs give), with at least one set.
func (p Provider) OnLoopback() bool {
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
