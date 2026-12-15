package provider

import (
	"bytes"
	"encoding/json"
	"time"
)

// When the user last changed each provider (Provider.Edited) is what a
// sync that finds a provider changed on two computers goes by (davsync).
// providers.json's own time said nothing of it: magpie writes the file by
// itself too, a Remote magpie's list fetched every 10 minutes moving gone
// picks into Delisted (dropGonePicks) and taking new ones by a rule
// (takeMatching), and that write made the computer that fetched look like
// the one edited last. Its sync then put its older picks over the ones
// the user had just made on the other computer (Luxzinw on X: two
// computers on one Remote magpie). So store stamps a provider only on a
// write that is the user's, and magpie's own writes say so.

// stampMode is how store sets each provider's Edited.
type stampMode int

const (
	// stampEdits: the user's change. A provider it changes, or adds, is
	// stamped now; one it leaves as it was keeps its stamp.
	stampEdits stampMode = iota
	// stampKept: magpie's own change, a list fetched or a value learned,
	// made the same on every computer: each provider keeps its stamp.
	stampKept
	// stampGiven: another computer's providers, brought in by a sync:
	// each keeps the stamp it came with, of the edit made there.
	stampGiven
)

// storeKept is store for a change magpie made by itself (stampKept).
func storeKept(f file) error {
	f.stamps = stampKept
	return store(f)
}

// stampEdited is ps with each one's Edited as mode says, was being the
// providers stored before this write.
func stampEdited(ps, was []Provider, mode stampMode, now time.Time) []Provider {
	if mode == stampGiven {
		return ps
	}
	before := make(map[string]Provider, len(was))
	for _, p := range was {
		before[p.ID] = p
	}
	out := make([]Provider, len(ps))
	for i, p := range ps {
		w, had := before[p.ID]
		switch {
		case mode == stampKept && had:
			p.Edited = w.Edited
		case mode == stampKept:
			// new, and not the user's: no edit of theirs to stamp
		case !had || !sameButEdited(p, w):
			p.Edited = now
		default:
			p.Edited = w.Edited
		}
		out[i] = p
	}
	return out
}

// sameButEdited is whether a and b are stored the same but for Edited.
func sameButEdited(a, b Provider) bool {
	a.Edited, b.Edited = time.Time{}, time.Time{}
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && bytes.Equal(x, y)
}
