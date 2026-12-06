package provider

// A model's own proxy (rigentei on X: "因为有些供应商的部分模型有地区限定，
// 能否单独设置供应商的某个模型是否使用代理？"): a vendor that serves some of
// its models only in some regions, while the rest of them work direct.
// The user picks the way out for one model in its right-click menu, kept
// in settings' ModelProxies by "<provider id>/<model id>":
//
//   - absent: the provider's (its account's or key's own, else its Proxy);
//   - "direct": through no proxy, whatever the provider and Settings say;
//   - "global": the proxy in Settings › Network, as a provider set to
//     Global proxy follows it;
//   - a saved proxy ("@id") or an address: that proxy.
//
// The model's choice is over the provider's, its accounts' and its keys'
// alike: it is the more particular of them. A saved proxy that is gone
// fails closed, as a provider's does (netproxy.Parse): a request meant
// for a proxy never goes direct for want of one.
//
// It goes wherever Via goes for the model: the gateway says the model on
// every route that asks one (WithModel) before its request is made —
// chat on each API, count_tokens, System One's decision, embeddings,
// speech and transcription, images and videos and their downloads, a
// plugin's fetch, which takes the proxy ctx names, and a CLI run on the
// provider's behalf (its *_PROXY, from netproxy.Choice) — and the editor's
// test of the model. A request that asks no model (a list, a balance, a
// sign-in) goes the provider's way.

import (
	"context"
	"errors"
	"strings"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
)

// ModelProxyGlobal is ModelProxies' word for the proxy in Settings.
const ModelProxyGlobal = "global"

// ModelProxy is the proxy the user picked for provider pid's model, ""
// for the provider's own.
func ModelProxy(pid, model string) string {
	if pid == "" || model == "" {
		return ""
	}
	return strings.TrimSpace(settings.Shared().ModelProxies[pid+"/"+model])
}

// ProxyChoiceFor is the proxy p's requests for model go through, as
// netproxy.With takes it: the model's own (ModelProxy), else p's
// (ProxyChoice).
func (p Provider) ProxyChoiceFor(model string) string {
	switch v := ModelProxy(p.ID, model); v {
	case "":
		return p.ProxyChoice()
	case ModelProxyGlobal:
		return ""
	default:
		return v
	}
}

// CleanModelProxy reads a model's proxy as the user wrote it: "" (also
// provider, default, auto) for the provider's, "direct" (also none, off),
// "global", a saved proxy that is there, or an http://, https:// or
// socks5:// address.
func CleanModelProxy(v string) (string, error) {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "", "provider", "default", "auto":
		return "", nil
	case "direct", "none", "off":
		return "direct", nil
	case ModelProxyGlobal, "settings":
		return ModelProxyGlobal, nil
	}
	if err := settings.CheckProxy(v); err != nil {
		return "", err
	}
	return v, nil
}

// SetModelProxy gives the model ref ("<provider id>/<model id>") its own
// proxy (CleanModelProxy); "" gives it the provider's back.
func SetModelProxy(ref, v string) error {
	_, err := setModelProxy(ref, v)
	return err
}

func setModelProxy(ref, v string) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	if v, err = CleanModelProxy(v); err != nil {
		return false, errors.New(ref + ": " + err.Error())
	}
	key := p.ID + "/" + model
	s := settings.Load()
	if s.ModelProxies[key] == v {
		return false, nil
	}
	if v == "" {
		delete(s.ModelProxies, key)
	} else {
		if s.ModelProxies == nil {
			s.ModelProxies = map[string]string{}
		}
		s.ModelProxies[key] = v
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}

// modelProxyUses are the models of provider pid that chose ref, by id.
func modelProxyUses(pid, ref string) []string {
	var out []string
	for k, v := range settings.Shared().ModelProxies {
		if id, model, ok := strings.Cut(k, "/"); ok && id == pid && strings.TrimSpace(v) == ref {
			out = append(out, model)
		}
	}
	return out
}

// ViaSignedInFor is ViaSignedIn for a request for model of subscription
// id: through the model's own proxy when the user gave it one.
func ViaSignedInFor(ctx context.Context, id, model string) context.Context {
	switch v := ModelProxy(id, model); v {
	case "":
		return ViaSignedIn(ctx, id)
	case ModelProxyGlobal:
		return netproxy.With(ctx, "")
	default:
		return netproxy.With(ctx, v)
	}
}
