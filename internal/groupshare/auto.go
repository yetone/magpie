package groupshare

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// sumOf is s's content (content), to tell later whether a group is still
// it.
func sumOf(s provider.SharedGroup) string { return hexSum(content(s)) }

func hexSum(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// isSum is whether sum is s's (sumOf), or the one a magpie that counted
// its name in kept of it (NG_shiyu on X: renaming a group here had its
// newer versions wait).
func isSum(s provider.SharedGroup, sum string) bool {
	return sum != "" && (sum == sumOf(s) || sum == hexSum(content(s, "name")))
}

// sumHere is p's content when group gid here has it, "" when it has
// another: a model p names was replaced or left out as it was imported.
func sumHere(gid string, p Page) string {
	s, err := provider.PublicGroup(gid)
	if err != nil || !sameHere(gid, p) {
		return ""
	}
	return sumOf(s)
}

// SetAuto has group gid, shared from here, take the versions the user's
// other computers share without asking, or not. A share made before Sum
// was kept has the page read once, to learn whether the group is as it
// was shared.
func SetAuto(ctx context.Context, gid string, on bool) error {
	talkMu.Lock()
	defer talkMu.Unlock()
	mu.Lock()
	r, err := read()
	mu.Unlock()
	if err != nil {
		return err
	}
	m, ok := r.Mine[gid]
	if !ok {
		return fmt.Errorf("%s isn't shared from this computer", nameOf(gid))
	}
	sum := m.Sum
	if on && sum == "" {
		p, err := Fetch(ctx, m.ID)
		if err != nil {
			return err
		}
		if p.Version == m.Version {
			sum = sumHere(gid, p)
		}
	}
	return change(func(r *record) {
		if m, ok := r.Mine[gid]; ok {
			m.Auto, m.Sum = on, sum
			r.Mine[gid] = m
		}
	})
}

// Behind records that group gid was saved from an editor opened when it
// was at version of its share: one taken meanwhile (TakeNewer, or in
// another window) isn't in what was saved, so the group is of the earlier
// version again, and the next update from here is told of the newer one
// (NewerError) rather than sent over it.
func Behind(gid string, version int) error {
	if m, ok := Shared()[gid]; !ok || version < 1 || m.Version <= version {
		return nil
	}
	return change(func(r *record) {
		if m, ok := r.Mine[gid]; ok && m.Version > version {
			m.Version, m.Sum = version, ""
			r.Mine[gid] = m
		}
	})
}

// errLook is a newer version that waits for the user.
var errLook = errors.New("waits for a look")

// TakeNewer takes the versions the user's other computers shared of the
// groups set to (SetAuto), and says which groups it changed. One the user
// changed here since it was last shared or taken waits for them, as does
// a version this computer can't have as it is (provider.TakeShared). The
// group as it was is in its history.
func TakeNewer(ctx context.Context) ([]string, error) {
	auto := func(m Mine) bool { return m.Auto && m.Sum != "" }
	waits := Shared()
	maps.DeleteFunc(waits, func(_ string, m Mine) bool { return !auto(m) })
	if len(waits) == 0 {
		return nil, nil
	}
	ups, err := Updates(ctx)
	if err != nil {
		return nil, err
	}
	var took []string
	var errs []error
	for _, gid := range slices.Sorted(maps.Keys(waits)) {
		if !ups[gid].Own {
			continue
		}
		switch err := takeNewer(ctx, gid); {
		case err == nil:
			took = append(took, gid)
		case !errors.Is(err, errLook) && !errors.Is(err, provider.ErrNotTaken):
			errs = append(errs, fmt.Errorf("%s: %w", gid, err))
		}
	}
	return took, errors.Join(errs...)
}

func takeNewer(ctx context.Context, gid string) error {
	talkMu.Lock()
	defer talkMu.Unlock()
	m := Shared()[gid]
	if s, err := provider.PublicGroup(gid); err != nil || !m.Auto || !isSum(s, m.Sum) {
		return errLook // changed here: nothing is asked for
	}
	p, err := Fetch(ctx, m.ID)
	if err != nil {
		return err
	}
	if p.Version <= m.Version {
		return errLook
	}
	// read as an import reads it: checked, and in this magpie's format;
	// one an older magpie shared may name the user's own providers
	if p.Group, err = provider.Publicly(p.Group); err != nil {
		return err
	}
	raw, err := json.Marshal(p.Group)
	if err != nil {
		return err
	}
	s, err := provider.ReadShared(string(raw))
	if err != nil {
		return err
	}
	s.Group.ID = gid
	named, own := Worded(s, &p, true)
	if err := provider.TakeShared(gid, named, func(was, is provider.SharedGroup) bool {
		_, now := Worded(s, &p, true) // renamed here meanwhile
		return isSum(was, m.Sum) && sameGroup(is, p.Group) && now == own
	}); err != nil {
		return err
	}
	return Imported(gid, p, own)
}

// KeepTaking takes the newer versions (TakeNewer) once an hour, as often
// as usemagpie.ai is asked for them at all (Updates), until ctx ends.
func KeepTaking(ctx context.Context) {
	remember()
	for wait := 2 * time.Minute; ; wait = time.Hour + time.Minute {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		took, err := TakeNewer(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("groups: a newer shared version wasn't taken: %v", err)
		}
		for _, gid := range took {
			log.Printf("groups: %s is the version shared from another computer now (%d)", gid, Shared()[gid].Version)
		}
	}
}
