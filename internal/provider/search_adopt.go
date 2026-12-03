package provider

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"
)

// AdoptSignedInSearch puts the search API of a plugin the user is signed
// in to on the search list (Kayphoon, #7632: agy-cli signed in, and
// magpie's web search still said none was set up), while the list has
// never held one: one the user set up, switched off or removed (the last
// of them included, SearchesSet) is theirs, and nothing is added then. It
// gives the API's id, "" when none was added. The gateway asks the search
// APIs only when no provider searches (or first, when the user put them
// first), so the one added adds a way to search and takes none away.
//
// A list that holds a withdrawn plugin's search API gets its successor's
// beside it instead, once (carrySearch).
//
// An API of a provider that acts only when asked (askedOnly, Antigravity's)
// is never added or carried: it is the user's to put on the list. The ones
// magpie added before are taken off once (dropQuietSearches).
func AdoptSignedInSearch() (string, error) {
	f, err := read()
	if err != nil {
		return "", err
	}
	if !f.QuietSearchesDropped && len(f.Searches) > 0 {
		// an empty list has nothing to take off, and one the user fills
		// is marked as theirs (SetSearchAPI), so nothing is written then
		f.QuietSearchesDropped = true
		for _, id := range dropQuietSearches(&f) {
			log.Printf("web search: took off %s, which magpie had added; Antigravity's search is the user's to add", id)
		}
		if err := store(f); err != nil {
			return "", err
		}
	}
	if f.SearchesSet || len(f.Searches) > 0 {
		return carrySearch(f)
	}
	for _, v := range AllSearchVendors()[len(SearchVendors):] {
		if AskedOnly(v.Auth) || !signedInSearch(v) {
			continue
		}
		if err := SetSearchAPI(SearchAPI{Vendor: v.ID}); err != nil {
			return "", err
		}
		return v.ID, nil
	}
	return "", nil
}

// signedInSearch is a plugin's search API that rides its provider's
// sign-in (Auth, no URL of its own), while that provider is signed in and
// on.
func signedInSearch(v SearchVendor) bool {
	if v.Auth == "" || v.NeedURL {
		return false
	}
	_, p := SearchSignIn(v)
	return p != nil && !p.Off
}

// quietSearch says search API id rides the sign-in of a provider that acts
// only when asked (askedOnly): its vendor's Auth, or, for a plugin not
// loaded, the plugin's short name its id starts with (agy-cli:agy).
func quietSearch(id string) bool {
	if v, ok := SearchVendorOf(id); ok && v.Auth != "" {
		return AskedOnly(v.Auth)
	}
	short, _, ok := strings.Cut(id, ":")
	return ok && AskedOnly(short)
}

// bareSearch is an entry as AdoptSignedInSearch and carrySearch put it on
// the list: its vendor alone, or switched off or mixed as the API it was
// carried from was.
func bareSearch(a SearchAPI) bool {
	return a.Key == "" && len(a.KeyList) == 0 && a.Pick == "" && a.URL == ""
}

// dropQuietSearches takes off the search APIs of a provider that acts only
// when asked that magpie put on the list itself, before it held them back
// (🙌DPRK🙌 on Discord, 12-03): the list's only entry, its vendor alone,
// as AdoptSignedInSearch added it to a list that had held none (and the
// list is the user's to fill again, SearchesSet cleared); and the one
// carrySearch put in front of a withdrawn plugin's, switched off and mixed
// as that one is. One the user changed (switched off, mixed or moved) is
// theirs and stays; so does one they added by hand next to another. It
// gives the ids taken off.
func dropQuietSearches(f *file) []string {
	if len(f.Searches) == 1 {
		a := f.Searches[0]
		if quietSearch(a.Vendor) && bareSearch(a) && !a.Off && !a.Mix {
			f.Searches, f.SearchesSet = nil, false
			return []string{a.Vendor}
		}
	}
	var out []string
	for i := 0; i+1 < len(f.Searches); i++ {
		a, old := f.Searches[i], f.Searches[i+1]
		to, ok := searchSuccessors[old.Vendor]
		if !ok || !AskedOnly(to) || !slices.Contains(f.SearchesCarried, old.Vendor) {
			continue
		}
		if short, _, _ := strings.Cut(a.Vendor, ":"); short != to {
			continue
		}
		if !bareSearch(a) || a.Off != old.Off || a.Mix != old.Mix {
			continue
		}
		f.Searches = slices.Delete(f.Searches, i, i+1)
		out = append(out, a.Vendor)
	}
	return out
}

// searchSuccessors are the search APIs of withdrawn plugins, each with the
// provider whose plugin took their accounts over: the Antigravity plugin's
// Google Search, which Kayphoon (#7632) had set up by hand while agy-cli
// had no search, went on as agy's own search_web (agy-cli:agy). agy-cli
// acts only when asked now (askedOnly), and one whose successor does is
// carried no more.
var searchSuccessors = map[string]string{"antigravity:antigravity": agyCLIID}

// carrySearch puts the successor's search API in front of a withdrawn
// plugin's on the list (searchSuccessors), once its provider is signed
// in: switched off or mixed as the old one is, the old one kept after it,
// so a search asks agy first and nothing the user set goes away. Each old
// API is carried once (SearchesCarried): the successor removed or moved
// after that stays as the user left it. It gives the successor's id, ""
// when none was added.
func carrySearch(f file) (string, error) {
	added := ""
	changed := false
	for i := 0; i < len(f.Searches); i++ {
		old := f.Searches[i]
		to, ok := searchSuccessors[old.Vendor]
		if !ok || AskedOnly(to) || slices.Contains(f.SearchesCarried, old.Vendor) {
			continue
		}
		var v SearchVendor
		for _, c := range AllSearchVendors()[len(SearchVendors):] {
			if c.Auth == to && signedInSearch(c) {
				v = c
				break
			}
		}
		if v.ID == "" {
			continue // not signed in yet: asked again the next time
		}
		f.SearchesCarried = append(f.SearchesCarried, old.Vendor)
		changed = true
		if slices.ContainsFunc(f.Searches, func(a SearchAPI) bool { return a.Vendor == v.ID }) {
			continue // the user set it up already, where they wanted it
		}
		f.Searches = slices.Insert(f.Searches, i, SearchAPI{Vendor: v.ID, Off: old.Off, Mix: old.Mix})
		i++
		added = v.ID
	}
	if !changed {
		return "", nil
	}
	if err := store(f); err != nil {
		return "", err
	}
	return added, nil
}

// KeepSearchAdopted runs AdoptSignedInSearch soon after the gateway starts
// (a plugin's searches are noted once its host has loaded it) and then
// every hour, for a sign-in made before the plugin gave a search API: a
// plugin's update adds its search hook to accounts signed in already.
func KeepSearchAdopted(ctx context.Context) {
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		adoptSearchLogged()
		t.Reset(time.Hour)
	}
}

func adoptSearchLogged() {
	id, err := AdoptSignedInSearch()
	switch {
	case err != nil:
		log.Printf("adding a signed-in plugin's web search: %s", err)
	case id != "":
		log.Printf("web search: added %s, the search API of a plugin signed in", id)
	}
}
