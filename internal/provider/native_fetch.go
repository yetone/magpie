package provider

import "github.com/yetone/magpie/internal/settings"

// DeepSeekOwnAnthropic reports whether p targets DeepSeek's own Anthropic
// API directly (not an account sign-in, not a plugin, host == api.deepseek.com).
func (p *Provider) DeepSeekOwnAnthropic() bool {
	return p.Account == nil && !p.IsPlugin() && HostOf(p.Base(Anthropic)) == DeepSeekHost
}

// TakesNativeFetch says whether NativeFetch has any effect on p: p reaches
// DeepSeek's own Anthropic API directly. The editor offers native-fetch only
// then.
func (p *Provider) TakesNativeFetch() bool {
	return p.DeepSeekOwnAnthropic()
}

// CarryNativeFetch turns NativeFetch on, once, for each provider that
// takes it when Settings' "Fetch pages in search turns" (settings.SearchFetch)
// is on: before #9689 that setting was what gave a DeepSeek search turn
// its native web tools and page reads, and the provider's own switch
// starts off. It runs at start-up (cli's startUp), and only on a
// providers.json no magpie with the switch has written
// (NativeFetchCarried): a NativeFetch the user turned off after that, or
// a provider added after it, stays as it is. It writes only when it turns
// one on, so an upgrade doesn't touch providers.json otherwise (a sync
// reads its time as an edit). Settings that can't be read are unknown:
// nothing is carried then, and it is asked again on the next start. It
// gives how many providers it turned on.
func CarryNativeFetch() (int, error) {
	f, err := read()
	if err != nil || f.NativeFetchCarried {
		return 0, err
	}
	s, err := settings.LoadChecked()
	if err != nil {
		return 0, err
	}
	if !s.SearchFetch {
		return 0, nil
	}
	n := 0
	for i, p := range f.Providers {
		if p.TakesNativeFetch() && !p.NativeFetch {
			f.Providers[i].NativeFetch = true
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, storeKept(f) // carried over once, on every computer alike
}
