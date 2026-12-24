package plugin

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"time"
)

// manifestKind is the part of a package.json that says what kind of plugin
// it is: what Bun loads of the package's own (main, exports), its keywords,
// and what magpie runs of it. A tagged repository's package.json
// (readTagged) and npm's copy of a version a search found (npmKinds) are
// read through it alike, so a plugin is the same kind found either way.
type manifestKind struct {
	Main    string          `json:"main"`
	Exports json.RawMessage `json:"exports"`
	// npm's keywords, any shape: a list that isn't one names none
	Keywords any `json:"keywords"`
	Magpie   struct {
		Middleware string `json:"middleware"`
		Agent      string `json:"agent"`
		Hooks      string `json:"hooks"`
		Page       struct {
			File string `json:"file"`
		} `json:"page"`
		PrivacyModels *PrivacyLauncher `json:"privacyModels"`
		PrivacyRules  *PrivacyRulePack `json:"privacyRules"`
		// Providers is read apart (banRisk): any shape
		Providers json.RawMessage `json:"providers"`
	} `json:"magpie"`
}

// runs is whether Bun loads a module of the package's own (main, exports).
func (m manifestKind) runs() bool { return hasHostEntry(m.Main, m.Exports) }

// kind is what Discover calls the package: "middleware", "agent", "page",
// "hooks", "privacy" or "tools", "" for a provider.
func (m manifestKind) kind() string {
	runs := m.runs()
	mg := m.Magpie
	switch {
	case !runs && strings.TrimSpace(mg.Middleware) != "":
		return "middleware"
	// a package that adds an agent is an agent plugin, its Bun module
	// (main) only what keeps the agent working, not a provider
	// (plugins#737)
	case strings.TrimSpace(mg.Agent) != "":
		return "agent"
	// a page with a module of its own (the local service its page talks
	// to, magpie.page.service) is a page when it says so in its keywords,
	// as every page in the plugins repository does; a provider or
	// middleware with a page of settings beside it says "magpie-page"
	// nowhere and stays what it is (plugins#1226)
	case strings.TrimSpace(mg.Page.File) != "" && (!runs || keyword(m.Keywords, pageKeyword)):
		return "page"
	// gateway hooks alone (magpie.hooks) need no entry of their own, as
	// the host loads them: the hooks file is the one to find (#3821)
	case !runs && strings.TrimSpace(mg.Hooks) != "":
		return "hooks"
	// a local masking model or rule pack alone (magpie.privacyModels,
	// magpie.privacyRules) runs its own launcher in magpie with no JS host
	// entry (#10170)
	case !runs && (privacyModelsPresent(mg.PrivacyModels, mg.PrivacyRules) || privacyRulesPresent(mg.PrivacyRules)):
		return "privacy"
	case runs && keyword(m.Keywords, "magpie-tools"):
		return "tools"
	}
	return ""
}

// A version npm has is never written over, so what its package.json says
// it is, and the ban risk it declares, hold for good: npmKindOf keeps them
// by registry, name and version, and a search asks npm only of versions it hasn't read. A read that
// failed is kept nowhere and asked again by the next search. npmKindReading
// is each read under way, closed once it ends, so searches typed one after
// another don't read a version twice at once. kindMu guards both.
var (
	kindMu         sync.Mutex
	npmKindOf      = map[string]npmKindSaid{}
	npmKindReading = map[string]chan struct{}{}
)

// npmKindMax is how many versions' kinds are kept before the lot is let go
// (a few dozen bytes each); npmKindAtOnce is how many are read at once;
// npmKindWait is how long a search waits for them (moved by tests).
var (
	npmKindMax    = 4096
	npmKindAtOnce = 8
	npmKindWait   = 4 * time.Second
)

// forgetNPMKinds lets go of every kind read, as ReloadInfo does npm's
// answers.
func forgetNPMKinds() {
	kindMu.Lock()
	npmKindOf = map[string]npmKindSaid{}
	kindMu.Unlock()
}

// npmKindSaid is what a version's package.json says that npm's search doesn't.
type npmKindSaid struct {
	kind string
	risk BanRisk
}

// npmKinds puts on each hit the kind its version's own package.json gives
// it and the ban risk it declares, as npm's registry in use has that
// version: npm's search says nothing of the magpie field. One whose package.json couldn't be read in
// npmKindWait is KindUnknown, never a provider.
func npmKinds(ctx context.Context, hits []Hit) {
	if len(hits) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, npmKindWait)
	defer cancel()
	sem := make(chan struct{}, npmKindAtOnce)
	var wg sync.WaitGroup
	for i := range hits {
		wg.Add(1)
		go func() {
			defer wg.Done()
			k, ok := npmKind(ctx, sem, hits[i].Package, hits[i].Version)
			hits[i].Kind, hits[i].BanRisk, hits[i].KindUnknown = k.kind, k.risk, !ok
		}()
	}
	wg.Wait()
}

// npmKind is what name at version says, and whether it is known.
func npmKind(ctx context.Context, sem chan struct{}, name, version string) (npmKindSaid, bool) {
	if !pkgName.MatchString(name) || strings.TrimSpace(version) == "" {
		return npmKindSaid{}, false
	}
	base, _, _ := npmBase(name)
	key := base + " " + name + "@" + version
	for {
		kindMu.Lock()
		if k, ok := npmKindOf[key]; ok {
			kindMu.Unlock()
			return k, true
		}
		wait, reading := npmKindReading[key]
		if !reading {
			npmKindReading[key] = make(chan struct{})
		}
		kindMu.Unlock()
		if !reading {
			break
		}
		// another search is reading it: its answer, or a read of our own
		// once it failed
		select {
		case <-wait:
		case <-ctx.Done():
			return npmKindSaid{}, false
		}
	}
	k, ok := readNPMKind(ctx, sem, name, version)
	kindMu.Lock()
	if ok {
		if len(npmKindOf) >= npmKindMax {
			npmKindOf = map[string]npmKindSaid{}
		}
		npmKindOf[key] = k
	}
	close(npmKindReading[key])
	delete(npmKindReading, key)
	kindMu.Unlock()
	return k, ok
}

// readNPMKind reads what name at version says from the registry in use.
func readNPMKind(ctx context.Context, sem chan struct{}, name, version string) (npmKindSaid, bool) {
	select {
	case sem <- struct{}{}:
	case <-ctx.Done():
		return npmKindSaid{}, false
	}
	defer func() { <-sem }()
	b, err := fetchNPM(ctx, name, "/"+npmPath(name)+"/"+url.PathEscape(version), 2<<20)
	if err != nil {
		return npmKindSaid{}, false
	}
	// an answer that isn't that version's package.json (a proxy's page of
	// its own) says nothing of it
	var m struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		manifestKind
	}
	if json.Unmarshal(b, &m) != nil || m.Name != name || m.Version != version {
		return npmKindSaid{}, false
	}
	return npmKindSaid{m.kind(), banRisk(m.Magpie.Providers)}, true
}
