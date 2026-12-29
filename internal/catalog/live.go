package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/redirect"
	"github.com/yetone/magpie/internal/termsafe"
	"github.com/yetone/magpie/internal/urlmemo"
)

// A vendor's own /models endpoint is the truth about what it serves today;
// models.dev lags and keeps legacy names around. magpie asks the vendor when
// it has a key, remembers the answer next to the models.dev cache, and lets
// the catalog fill in display names and reasoning levels.

// LivePath is where the fetched model list of one provider is kept.
func LivePath(provider string) string {
	return appdir.JoinFile(appdir.Join(filepath.Dir(CachePath()), "models"), provider, ".json")
}

type liveFile struct {
	Fetched time.Time `json:"fetched"`
	// Hidden is the ids the vendor's list has but marks hidden, each once,
	// a space between them: they aren't in Models, which is what it offers
	// (SaveLiveHiding, LiveHidden). On one line after Fetched, which
	// liveKey leaves out with it.
	Hidden string `json:"hidden,omitempty"`
	// Typed is set on a list saved since lists keep the OpenAI APIs a
	// relay names for a model (Model.Types): LiveTyped. liveKey leaves its
	// line out too.
	Typed  bool    `json:"typed,omitempty"`
	Base   string  `json:"base"`
	Models []Model `json:"models"`
	// Sides, for a provider whose protocols are served at bases of their
	// own, is what each of those bases listed, before the lists were
	// merged into Models. A base that can't be asked keeps its own part
	// from the list saved before (#904).
	Sides map[string][]Model `json:"sides,omitempty"`
	// Kinded is set on a list saved since lists keep the models made for
	// another API, tagged (Model.Serves): LiveKinded.
	Kinded bool `json:"kinded,omitempty"`
	// Since is when each model of the list was first in it, as the saves
	// before this one had it: what tells a list fetched before a model
	// came (another account's list has had it only since) from one that
	// leaves it out (LiveSince).
	Since map[string]time.Time `json:"since,omitempty"`
	// Asked is what the list was asked as, where the vendor's answer
	// depends on it: the Codex client version a ChatGPT account's list
	// was asked for (the backend lists a model only to a client new
	// enough for it). "" when not said, or saved before it was kept.
	Asked string `json:"asked,omitempty"`
	// byID is the chat models by their id, in the list's order, made
	// once a read: asked for every model of a list, a copy and a scan of
	// the list each time cost 2,500 models' /v1/models seconds (K.Liu on
	// Discord)
	byID map[string][]Model
	// chat is Chat(Models), made once a read, for the readers that only
	// read it (LiveShared): Models itself, clipped, when no model of the
	// list is left out, so a list with none to leave out holds nothing
	// more
	chat []Model
	// drawers is the models that make images, made once a read
	// (LiveDrawersShared)
	drawers []Model
	// key names what the file holds but for when it was fetched (LiveKey)
	key string
}

func readLive(provider string) (liveFile, error) {
	return filememo.Read("live models", LivePath(provider), func(b []byte) (liveFile, error) {
		var f liveFile
		if err := json.Unmarshal(b, &f); err != nil {
			return f, err
		}
		f.key = liveKey(b, f.Since != nil)
		// a list saved before Unique was: each model once from its first
		// read, not from its next fetch
		f.Models = fitted(Unique(f.Models))
		mendKinds(f.Models, f.Base)
		for b, side := range f.Sides {
			f.Sides[b] = fitted(Unique(side))
			mendKinds(f.Sides[b], f.Base)
		}
		f.chat = chatOf(f.Models)
		f.drawers = keptWhere(f.Models, func(m *Model) bool { return m.Draws })
		// each id's models are its place in chat, not a copy of it: the
		// copies were a third model list held for every list read
		f.byID = make(map[string][]Model, len(f.chat))
		for i := range f.chat {
			id := f.chat[i].ID
			if had, ok := f.byID[id]; ok {
				f.byID[id] = append(had, f.chat[i])
				continue
			}
			f.byID[id] = f.chat[i : i+1 : i+1]
		}
		return f, nil
	})
}

// mendKinds reads a list saved before Kinds as Kinds reads it now: an
// OpenCode Go list kept with media types ("image/jpeg") said its models
// took no image until it was fetched again, so a model that sees is told
// so from the first read after the update, not the next fetch.
//
// A list saved while DrawsID read grok-imagine-video as an image model
// (it says "imagine") is read as namesVideo reads it now, from the first
// read, not the next fetch (iceloon on X): a video model where the list
// is xAI's own, else one to talk to that the user can mark.
func mendKinds(ms []Model, base string) {
	for i := range ms {
		m := &ms[i]
		if m.Draws && namesVideo(m.ID) && !slices.Contains(m.OutputModalities, "image") && !slices.Contains(m.OutputModalities, "text") {
			m.Draws, m.Films = false, xaiFilms(base, m.ID)
		}
		if m.InputModalities == nil {
			continue
		}
		m.InputModalities, m.OutputModalities = Kinds(m.InputModalities), Kinds(m.OutputModalities)
		if m.ImageInput != nil && !*m.ImageInput && slices.Contains(m.InputModalities, "image") {
			yes := true
			m.ImageInput, m.Images = &yes, true
		}
	}
}

// xaiFilms is whether id, on the list fetched at base, is one of xAI's
// own video models: a grok-imagine-video listed by api.x.ai, which makes
// it at its videos API (POST /v1/videos/generations) as the gateway asks
// it there (gateway filmsXAI). A relay's is no video model until its list
// or the user says so (#1399), since it may not serve one.
func xaiFilms(base, id string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	return err == nil && strings.EqualFold(u.Hostname(), "api.x.ai") && strings.HasPrefix(strings.ToLower(id), "grok-imagine-video")
}

// LiveKey names the list saved for provider by what it holds, not by
// when it was fetched: each account's list is fetched again every 45
// minutes and on every start, and saved again with only its fetch time
// moved (saveLive). Usage keyed its whole index on the file's mtime, so
// each of those saves dropped it, and every start and every refresh read
// the whole session history again (~1.5 GB allocated, seconds of CPU).
// "missing" when there is no list; ok is false when it can't be read.
func LiveKey(provider string) (key string, ok bool) {
	f, err := readLive(provider)
	if errors.Is(err, os.ErrNotExist) {
		return "missing", true
	}
	if err != nil {
		return "", false
	}
	return f.key, true
}

// liveKey hashes a saved list's bytes without its fetch time, the first
// key saveLive writes, and the ids it hides and its typed mark, the next
// two: no call is priced
// or named by those, and Usage's index of a long history isn't read again
// for them. A list saved before Since was kept is dated by its fetch
// (LiveSince), so its fetch time is part of what it holds.
func liveKey(b []byte, dropFetched bool) string {
	h := sha256.New()
	if i := bytes.Index(b, []byte(`"fetched":`)); dropFetched && i >= 0 {
		if j := bytes.IndexByte(b[i:], '\n'); j >= 0 {
			rest := b[i+j:]
			for _, name := range []string{`"hidden":`, `"typed":`} {
				if next := rest[1:]; bytes.HasPrefix(bytes.TrimLeft(next, " "), []byte(name)) {
					if k := bytes.IndexByte(next, '\n'); k >= 0 {
						rest = next[k:]
					}
				}
			}
			h.Write(b[:i])
			h.Write(rest)
			return hex.EncodeToString(h.Sum(nil))
		}
	}
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

// LiveByID are the models of Live with this id, in the list's order
// (one since Unique; a slice for the callers that read it so): what a look through Live finds, without
// the list copied for each model asked about.
func LiveByID(provider, model string) []Model {
	f, err := readLive(provider)
	if err != nil {
		return nil
	}
	return slices.Clone(f.byID[model])
}

// LiveByIDShared is LiveByID without the copy, for a caller that only
// reads it: asked for a model's APIs, price or tiers for every model a
// page lists, the copies were 32 MB of a live magpie's 2.6 GB in a minute
// and a half.
func LiveByIDShared(provider, model string) []Model {
	f, err := readLive(provider)
	if err != nil {
		return nil
	}
	return slices.Clip(f.byID[model])
}

// LiveByIDs is LiveByIDShared for many models of one provider: its list
// read once, not for each model asked about. Only for reading.
func LiveByIDs(provider string) map[string][]Model {
	f, err := readLive(provider)
	if err != nil {
		return nil
	}
	return f.byID
}

// LiveBase is the address provider's list was last fetched from, "" with
// none.
func LiveBase(provider string) string {
	f, err := readLive(provider)
	if err != nil {
		return ""
	}
	return f.Base
}

// LiveListed is whether Live lists any model, without the list copied.
func LiveListed(provider string) bool {
	f, err := readLive(provider)
	return err == nil && len(f.byID) > 0
}

// Live returns the model list last fetched from the provider, if any: the
// models to talk to, without the ones that draw (LiveDrawers).
func Live(provider string) (models []Model, fetched time.Time, ok bool) {
	f, err := readLive(provider)
	if err != nil {
		return nil, time.Time{}, false
	}
	if len(f.chat) == 0 {
		return nil, time.Time{}, false
	}
	return slices.Clone(f.chat), f.Fetched, true
}

// LiveShared is Live without the copy, for a caller that only reads it:
// the list read, shared by every caller until the file changes. A
// provider's models were built from a copy of its whole fetched list
// each time, ~5 MB of what a working magpie allocated in two minutes.
func LiveShared(provider string) (models []Model, fetched time.Time, ok bool) {
	f, err := readLive(provider)
	if err != nil || len(f.chat) == 0 {
		return nil, time.Time{}, false
	}
	return f.chat, f.Fetched, true
}

// LiveAll is the whole model list last fetched from the provider, the
// models that draw or make videos among them, with each one's keys: what
// tells which of the provider's keys serves an image model (#1657), which
// Live, the models to talk to, leaves out.
func LiveAll(provider string) (models []Model, ok bool) {
	f, err := readLive(provider)
	if err != nil || len(f.Models) == 0 {
		return nil, false
	}
	return f.Models, true
}

// LiveSplit returns the provider's fetched list as every endpoint's own part
// of it: sides[base] is what that endpoint listed, and all is the whole list
// those parts were merged into. ok is false where there is no list at all;
// sides is nil for a list saved without its parts, where every endpoint
// answered alike.
func LiveSplit(provider string) (sides map[string][]Model, all []Model, ok bool) {
	f, err := readLive(provider)
	if err != nil || len(f.Models) == 0 {
		return nil, nil, false
	}
	return f.Sides, f.Models, true
}

// LiveDrawers are the models in the provider's fetched list that make
// images, in the list's order.
func LiveDrawers(provider string) []Model {
	return slices.Clone(LiveDrawersShared(provider))
}

// LiveDrawersShared is LiveDrawers as read once and shared, read only:
// the Routing page and each Providers poll copied the image models out
// one by one for every provider, to copy them again.
func LiveDrawersShared(provider string) []Model {
	f, err := readLive(provider)
	if err != nil {
		return nil
	}
	return f.drawers
}

// LiveVideomakers are the models in the provider's fetched list that make
// videos, in the list's order.
func LiveVideomakers(provider string) []Model {
	f, err := readLive(provider)
	if err != nil {
		return nil
	}
	var out []Model
	for _, m := range f.Models {
		if m.Films {
			out = append(out, m)
		}
	}
	return out
}

// LiveServing are the models in the provider's fetched list made for the
// API serves names (Model.Serves), in the list's order; "" is every such
// model, whatever its API.
func LiveServing(provider, serves string) []Model {
	f, err := readLive(provider)
	if err != nil {
		return nil
	}
	var out []Model
	for _, m := range f.Models {
		if m.Serves != "" && (serves == "" || m.Serves == serves) {
			out = append(out, m)
		}
	}
	return out
}

// LiveKinded is whether the provider's fetched list was saved since lists
// keep the models made for other APIs (Model.Serves): one saved before
// left them out, and is fetched again once to have them (#5339).
func LiveKinded(provider string) bool {
	f, err := readLive(provider)
	return err == nil && f.Kinded
}

// LiveTyped is whether the provider's fetched list was saved since lists
// keep the OpenAI APIs a relay names for a model (Model.Types).
func LiveTyped(provider string) bool {
	f, err := readLive(provider)
	return err == nil && f.Typed
}

// LiveOutdated is whether the provider's fetched list was saved under
// rules older than the fetch's now, and is fetched again once: a list
// saved before lists kept the models made for other APIs (LiveKinded),
// or a Jina AI list saved with the ids its API doesn't take
// ("jina-ai/jina-embeddings-v3"), its jina-clip and jina-colbert models
// among the chat models (fenglian980510 on X). A list that can't be read
// is fetched again too.
func LiveOutdated(provider string) bool {
	f, err := readLive(provider)
	if err != nil || !f.Kinded {
		return true
	}
	if !JinaAPI(f.Base) {
		return false
	}
	return slices.ContainsFunc(f.Models, func(m Model) bool { return strings.HasPrefix(m.ID, "jina-ai/") })
}

// Chat is ms without the models that draw, make videos or are made for
// another API (Model.Serves).
func Chat(ms []Model) []Model {
	out := make([]Model, 0, len(ms))
	for _, m := range ms {
		if !m.Draws && !m.Films && m.Serves == "" {
			out = append(out, m)
		}
	}
	return out
}

// chatOf is Chat(ms), clipped so an append to it copies it, never writes
// into the room Chat leaves; ms itself when it has no model to leave out.
func chatOf(ms []Model) []Model {
	if !slices.ContainsFunc(ms, func(m Model) bool { return m.Draws || m.Films || m.Serves != "" }) {
		return slices.Clip(ms)
	}
	return keptWhere(ms, func(m *Model) bool { return !m.Draws && !m.Films && m.Serves == "" })
}

// keptWhere is the models of ms that keep says to, in a slice of just
// their number: Chat's room for every model of the list, and an append's
// doubling, were kept with each list read for as long as it was.
func keptWhere(ms []Model, keep func(*Model) bool) []Model {
	n := 0
	for i := range ms {
		if keep(&ms[i]) {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	out := make([]Model, 0, n)
	for i := range ms {
		if keep(&ms[i]) {
			out = append(out, ms[i])
		}
	}
	return out
}

// fitted is ms in a slice of just its length: what json.Unmarshal leaves
// is grown by doubling, up to twice the list, and a read list is kept
// until its file changes.
func fitted(ms []Model) []Model {
	if cap(ms)-len(ms) <= len(ms)/16 {
		return slices.Clip(ms)
	}
	out := make([]Model, len(ms))
	copy(out, ms)
	return out
}

// Unique is ms with each model id once (#6582: some APIs list a model
// more than once, and every copy was a row of its own in the pickers, the
// gateway's /v1/models and the agents' lists). The first keeps its place,
// and what it leaves unsaid is taken from the copies after it, as the
// lookups by id (LiveByID's callers) already took the first copy that
// said it: a name other than the id, a window, an output cap, levels, a
// price, the APIs, tiers, the magpies on its way and the keys that list
// it. ms comes back as it is when no id is in it twice.
func Unique(ms []Model) []Model {
	if len(ms) < 2 {
		return ms
	}
	at := make(map[string]int, len(ms))
	dup := false
	for _, m := range ms {
		if _, ok := at[m.ID]; ok {
			dup = true
			break
		}
		at[m.ID] = 0
	}
	if !dup {
		return ms
	}
	clear(at)
	out := make([]Model, 0, len(ms))
	for _, m := range ms {
		i, ok := at[m.ID]
		if !ok {
			at[m.ID] = len(out)
			out = append(out, m)
			continue
		}
		k := &out[i]
		if (k.Name == "" || k.Name == k.ID) && m.Name != "" {
			k.Name = m.Name
		}
		if k.Context == 0 {
			k.Context = m.Context
		}
		if k.Output == 0 {
			k.Output = m.Output
		}
		if len(k.Efforts) == 0 {
			k.Efforts = m.Efforts
		}
		if k.Price == nil {
			k.Price = m.Price
		}
		if len(k.APIs) == 0 {
			k.APIs = m.APIs
		}
		if len(k.Types) == 0 {
			k.Types = m.Types
		}
		if len(k.Tiers) == 0 {
			k.Tiers = m.Tiers
		}
		if len(k.Via) == 0 {
			k.Via = m.Via
		}
		if k.Local == "" {
			k.Local = m.Local
		}
		if !k.CardsTold {
			k.Cards, k.CardsTold = m.Cards, m.CardsTold
		}
		if k.Prefers == "" {
			k.Prefers = m.Prefers
		}
		if m.ChatPDF {
			k.ChatPDF = true
		}
		if m.ChatOffice {
			k.ChatOffice = true
		}
		if k.Ends == "" {
			k.Ends = m.Ends
		}
		if k.ImageInput == nil && m.ImageInput != nil {
			k.ImageInput, k.Images = m.ImageInput, m.Images
		}
		if m.Draws {
			k.Draws = true
		}
		if m.Films {
			k.Films = true
		}
		for _, key := range m.Keys {
			if !slices.Contains(k.Keys, key) {
				k.Keys = append(slices.Clip(k.Keys), key)
			}
		}
	}
	return out
}

// SaveLive stores a fetched list; an empty list forgets it.
func SaveLive(provider, base string, models []Model) error {
	return saveLive(provider, base, "", models, nil, nil)
}

// SaveLiveAsked is SaveLive for a list whose answer depends on what it was
// asked as (liveFile.Asked), kept beside it for LiveAsked.
func SaveLiveAsked(provider, base, asked string, models []Model) error {
	return saveLive(provider, base, asked, models, nil, nil)
}

// SaveLiveHiding is SaveLiveAsked for a list that also names models it
// marks hidden, kept by their ids alone (LiveHidden).
func SaveLiveHiding(provider, base, asked string, models []Model, hidden []string) error {
	return saveLive(provider, base, asked, models, nil, hidden)
}

// LiveHidden is the ids the provider's fetched list has but marks hidden
// (SaveLiveHiding); none when there is no list, or it was saved before
// they were kept.
func LiveHidden(provider string) []string {
	f, err := readLive(provider)
	if err != nil {
		return nil
	}
	return strings.Fields(f.Hidden)
}

// LiveAsked is what the provider's fetched list was asked as
// (SaveLiveAsked): "" when it wasn't said, or there is no list.
func LiveAsked(provider string) string {
	f, err := readLive(provider)
	if err != nil {
		return ""
	}
	return f.Asked
}

// LiveSince is when the provider's fetched list first had model, as far
// as magpie kept it: since the first save that listed it, or, for a list
// saved before that was kept, since that list's own fetch (no earlier
// one is known). ok is false when the list doesn't have it, or there is
// none.
func LiveSince(provider, model string) (since time.Time, ok bool) {
	f, err := readLive(provider)
	if err != nil || !slices.ContainsFunc(f.Models, func(m Model) bool { return m.ID == model }) {
		return time.Time{}, false
	}
	if t, ok := f.Since[model]; ok {
		return t, true
	}
	return f.Fetched, true
}

// LiveEnds is the last day (2006-01-02) the provider's fetched list gives
// model (Model.Ends), "" when it says none.
func LiveEnds(provider, model string) string {
	f, err := readLive(provider)
	if err != nil {
		return ""
	}
	for i := range f.Models {
		if f.Models[i].ID == model {
			return f.Models[i].Ends
		}
	}
	return ""
}

// LiveListedSince is whether the provider's list was fetched after t and
// has model.
func LiveListedSince(provider, model string, t time.Time) bool {
	f, err := readLive(provider)
	return err == nil && f.Fetched.After(t) && slices.ContainsFunc(f.Models, func(m Model) bool { return m.ID == model })
}

// LiveNewest is when the newest model in provider's list was first in it
// (LiveSince); zero when there is no list.
func LiveNewest(provider string) time.Time {
	f, err := readLive(provider)
	if err != nil {
		return time.Time{}
	}
	var newest time.Time
	for _, m := range f.Models {
		t, ok := f.Since[m.ID]
		if !ok {
			t = f.Fetched
		}
		if t.After(newest) {
			newest = t
		}
	}
	return newest
}

// LiveRecent is which models of provider's list were first in it within d
// before now, other than those of its first save: models its vendor
// listed lately, which the editor marks new where it has no record yet of
// what the user has seen there (canlee886 on X: a model a background
// fetch brought sat unseen under Picked only). A list saved before each
// model's time was kept has none.
func LiveRecent(provider string, d time.Duration, now time.Time) map[string]bool {
	f, err := readLive(provider)
	if err != nil || len(f.Since) == 0 {
		return nil
	}
	first := now
	for _, t := range f.Since {
		if t.Before(first) {
			first = t
		}
	}
	var out map[string]bool
	for id, t := range f.Since {
		if t.After(first) && now.Sub(t) < d {
			if out == nil {
				out = map[string]bool{}
			}
			out[id] = true
		}
	}
	return out
}

// SaveLiveSides is SaveLive, keeping what each endpoint answered with beside
// the merged list (LiveSplit): a provider whose protocols sit at bases of
// their own asks every base, and a base that can't be asked next time has to
// know which of the models were its own to keep (#904).
func SaveLiveSides(provider, base string, models []Model, sides map[string][]Model) error {
	return saveLive(provider, base, "", models, sides, nil)
}

func saveLive(provider, base, asked string, models []Model, sides map[string][]Model, hidden []string) error {
	p := LivePath(provider)
	if len(models) == 0 {
		err := os.Remove(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err == nil {
			Touched()
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	// each model once, in the list and in each endpoint's part (Unique),
	// whichever way the list was fetched
	models = Unique(models)
	if sides != nil {
		sides = maps.Clone(sides)
		for b, ms := range sides {
			sides[b] = Unique(ms)
		}
	}
	now := time.Now()
	hidden = slices.Compact(slices.Sorted(slices.Values(hidden)))
	f := liveFile{Fetched: now, Hidden: strings.Join(hidden, " "), Base: base, Models: models, Sides: sides, Kinded: true, Typed: true,
		Since: liveSince(provider, models, now), Asked: asked}
	same := sameLive(p, f)
	b, _ := json.MarshalIndent(f, "", "  ")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return err
	}
	if same {
		// the list as it was, fetched again (an account's each 45
		// minutes, KeepAccountsListed): only when it was fetched is other.
		// Its next read looks at the file, and nothing else is told:
		// Touched had every agent's lists built and compared again, and
		// Forget moved the stamp dsh's rounds build magpie's models by,
		// ~40 MB of allocations a time in a magpie at rest.
		filememo.Look(p)
		return nil
	}
	Touched()
	return nil
}

// sameLive is whether the list saved at p is f but for when it was
// fetched: the bytes on the disk are f's, written at the time they say.
func sameLive(p string, f liveFile) bool {
	old, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	var at struct {
		Fetched time.Time `json:"fetched"`
	}
	if json.Unmarshal(old, &at) != nil {
		return false
	}
	f.Fetched = at.Fetched
	b, err := json.MarshalIndent(f, "", "  ")
	return err == nil && bytes.Equal(b, old)
}

// liveSince is Since for models about to be saved for provider at now:
// what the list saved before said of each model it had too, now for one it
// didn't. A list saved before Since was kept had each of its models since
// its fetch at least.
func liveSince(provider string, models []Model, now time.Time) map[string]time.Time {
	prev, err := readLive(provider)
	out := make(map[string]time.Time, len(models))
	for _, m := range models {
		if _, ok := out[m.ID]; ok || m.ID == "" {
			continue
		}
		out[m.ID] = now
		if err != nil {
			continue
		}
		if t, ok := prev.Since[m.ID]; ok {
			out[m.ID] = t
		} else if slices.ContainsFunc(prev.Models, func(o Model) bool { return o.ID == m.ID }) {
			out[m.ID] = prev.Fetched
		}
	}
	return out
}

// Changed, when set, is told that the models magpie offers may be others
// now: a provider added, edited or removed, a vendor's list fetched anew.
// The agent package sets it, to bring the model lists agents keep in files
// of their own up to date.
var Changed func()

// Forget, when set, is told so first: the provider package drops the
// catalog a request holds (provider.Hold).
var Forget func()

// Touched tells Forget and Changed, if set.
func Touched() {
	if Forget != nil {
		Forget()
	}
	if Changed != nil {
		Changed()
	}
}

// Fetch asks an endpoint for its models. base is an API base URL of any
// flavour (…/v1, …/anthropic, …/api); the usual list paths are tried
// around it. The result keeps the server's order. anthropic sends the
// Anthropic version header, which the official API requires but which a
// dual-protocol relay like OpenRouter reads as a request for its
// Anthropic-flavoured catalog — namespaced, differently named ids.
func Fetch(ctx context.Context, base, key string, anthropic bool, headers map[string]string) ([]Model, error) {
	ms, _, err := FetchAt(ctx, base, key, anthropic, headers)
	return ms, err
}

// FetchAt is Fetch, and says which URL answered. An OpenAI-style base
// with a version in its path (…/v1, …/api/plan/v3, …/api/paas/v4,
// …/v1beta/openai) names the vendor's API as it is and is asked only as
// written, at base/models: a /v1 is looked for only around a base without
// one (a bare host, a relay's …/api), where it may have been left out. An
// Anthropic base is the root /v1/messages is asked at, so /v1/models
// under it is its own list. When no URL answers, the error names each one
// asked and what it said.
func FetchAt(ctx context.Context, base, key string, anthropic bool, headers map[string]string) ([]Model, string, error) {
	return FetchAtListed(ctx, base, key, anthropic, headers, nil)
}

// ErrAsked is what FetchAtListed says when every list URL of the base was
// already asked for this key and none of them answered: there is nothing
// left to ask there, which is not a refusal of the base and is not
// reported as one to the user. A caller asking several bases of one
// provider reads it as "this base said nothing new" and moves on.
var ErrAsked = errors.New("every list of this base was already asked for this key")

// FetchAtListed is FetchAt over a provider's several bases, and over
// what one of them has already asked. listed is the record of this key's
// requests so far (NewListed), and the key of a request is the list URL
// it is made at and the authentication it is made with — Bearer, or the
// Anthropic version header with it.
//
// Two rules follow, and both are what make a multi-protocol vendor's
// models findable without asking its list twice (#1006). A list URL this
// key has already listed is not asked again, by any protocol: the answer
// is the answer, so a …/v1 base and the bare host beside it that speaks
// Anthropic are one /v1/models, fetched once. And a request already made
// is not made again — but a URL refused under one authentication is not
// refused under the next, so the Gemini list of a base whose Chat request
// was answered 401 is asked, with x-goog-api-key, instead of being taken
// for a list already had.
func FetchAtListed(ctx context.Context, base, key string, anthropic bool, headers map[string]string, listed *Listed) ([]Model, string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil, "", errors.New("no base URL")
	}
	all := listURLs(base, anthropic)
	for _, u := range all {
		if ms, ok := listed.listed(u); ok {
			return ms, u, nil
		}
	}
	auth := listAuthFor(anthropic)
	var urls []string
	for _, u := range all {
		if !listed.asked(auth, u) {
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		return nil, "", fmt.Errorf("%s: no model list: %w", base, ErrAsked)
	}

	var errs []string
	var refused *ListError
	for _, u := range urls {
		ms, err := fetchOne(ctx, u, key, anthropic, headers)
		listed.record(auth, u, ms)
		if err == nil && len(ms) > 0 {
			return ms, u, nil
		}
		if err == nil {
			err = errors.New(u + ": no models listed")
		}
		errs = append(errs, err.Error())
		if le := (*ListError)(nil); errors.As(err, &le) && refused == nil {
			refused = le
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, "", ListsFailed{"no model list: " + strings.Join(errs, "; "), refused}
}

// ListsFailed is a model list asked at none of its URLs, in the words
// each was refused with, carrying the first error status a vendor
// answered (ListError) for errors.As to find.
type ListsFailed struct {
	Msg    string
	Status *ListError
}

func (e ListsFailed) Error() string { return e.Msg }

func (e ListsFailed) Unwrap() error {
	if e.Status == nil {
		return nil
	}
	return e.Status
}

// listAuthFor names how a list request is authenticated, which is half of
// what makes it the request it is: Chat and Responses both send Bearer,
// an Anthropic base sends the Anthropic version header as well.
func listAuthFor(anthropic bool) string {
	if anthropic {
		return "anthropic"
	}
	return "bearer"
}

// Listed is what one fetch of a provider has asked for one key: every
// list URL it asked at, under the authentication it asked it with, and
// the models of the ones that answered. A caller asking several bases of
// one provider passes the same Listed to each of them (FetchAtListed), so
// no list is fetched twice and no request is made twice.
type Listed struct {
	askedAt map[string]map[string]bool // authentication -> list URL -> asked
	lists   map[string][]Model         // list URL -> the models it listed
}

// NewListed is an empty record of one fetch's model list requests.
func NewListed() *Listed {
	return &Listed{askedAt: map[string]map[string]bool{}, lists: map[string][]Model{}}
}

// asked reports whether the list at u has already been asked with this
// authentication for this key. A nil Listed asks nothing and records
// nothing, so a caller that keeps no record pays for every URL as before.
func (l *Listed) asked(auth, u string) bool {
	if l == nil {
		return false
	}
	return l.askedAt[auth][u]
}

// record notes a request made at u with this authentication, and the
// models it answered with, if it answered with any.
func (l *Listed) record(auth, u string, ms []Model) {
	if l == nil {
		return
	}
	if l.askedAt[auth] == nil {
		l.askedAt[auth] = map[string]bool{}
	}
	l.askedAt[auth][u] = true
	if len(ms) > 0 {
		l.lists[u] = ms
	}
}

// listed is what the list at u answered with, if it answered.
func (l *Listed) listed(u string) ([]Model, bool) {
	if l == nil {
		return nil, false
	}
	ms, ok := l.lists[u]
	return ms, ok
}

// listURLs is the list URLs a base is asked at, in the order they are
// asked (FetchAtListed).
func listURLs(base string, anthropic bool) []string {
	var urls []string
	add := func(u string) {
		for _, x := range urls {
			if x == u {
				return
			}
		}
		urls = append(urls, u)
	}
	if anthropic && listsUnderV1(base) {
		add(base + "/v1/models")
	}
	add(base + "/models")
	if anthropic || !Versioned(base) {
		add(base + "/v1/models")
		root := base
		for _, suffix := range []string{"/anthropic", "/apps/anthropic", "/api/anthropic", "/v1", "/api", "/api/v1"} {
			if strings.HasSuffix(root, suffix) {
				root = strings.TrimSuffix(root, suffix)
			}
		}
		add(root + "/v1/models")
		add(root + "/models")
		if u := RelayOpenAIList(base); u != "" {
			add(u)
		}
	}
	return urls
}

// messagesListUnderV1 are the hosts whose Messages API keeps its model
// list at the base's /v1/models and has nothing at its /models. Each was
// asked without a key on 2026-12-23: /models answered 404, as a path made
// up under it did, and /v1/models 200 or 401. OpenCode's docs give
// https://opencode.ai/inference/go/v1/models, and Anthropic's
// https://api.anthropic.com/v1/models.
var messagesListUnderV1 = map[string]bool{
	"ai-gateway.vercel.sh":          true,
	"api-maas.teleai.com.cn":        true,
	"api.aiand.com":                 true,
	"api.anthropic.com":             true,
	"api.commandcode.ai":            true,
	"api.fireworks.ai":              true,
	"api.kimi.ai":                   true,
	"api.kimi.com":                  true,
	"api.minimax.io":                true,
	"api.minimaxi.com":              true,
	"api.stepfun.ai":                true,
	"api.stepfun.com":               true,
	"api.x.ai":                      true,
	"cf.api.fan":                    true,
	"opencode.ai":                   true,
	"openrouter.ai":                 true,
	"tokenhub-intl.tencentmaas.com": true,
	"tokenhub.tencentmaas.com":      true,
}

// listsUnderV1 reports whether an Anthropic base's list is asked at its
// /v1/models first (messagesListUnderV1). OpenCode Go's was asked at
// …/anthropic/models first and answered 404 on every fetch, six hours
// apart, before the list beside it answered (jinpwng on X, #11236). Every
// other base is asked at /models first, as before: a relay answering both
// may list less at one than at the other, and which of the two a provider
// has saved is not to change under it. A base with a version in it says
// itself where its list is.
func listsUnderV1(base string) bool {
	u, err := url.Parse(base)
	return err == nil && messagesListUnderV1[strings.ToLower(u.Hostname())] && !Versioned(base)
}

// RelayOpenAIList is the model list of a relay that serves OpenAI's API
// under …/openai with no /v1 in the base, and its list at the root's
// /api/v1/models alone: claude-relay-service mounts its unified routes
// (/v1/chat/completions) and Codex's (/responses, /v1/responses) under
// /openai, and the models list on /api and /claude only (src/app.js,
// src/routes/api.js). "" for any other base. A list found there means
// chat is at the base's /v1 (Cyrus_4433 on X: …/openai was asked
// …/openai/chat/completions and answered 404 Not Found).
func RelayOpenAIList(base string) string {
	base = strings.TrimRight(base, "/")
	if !strings.HasSuffix(base, "/openai") || Versioned(base) {
		return ""
	}
	return strings.TrimSuffix(base, "/openai") + "/api/v1/models"
}

// Versioned reports whether an API base URL has a version in its path — a
// segment like v1, v3, v4 or v1beta — and so names the vendor's API as it
// is, with no /v1 left out of it.
func Versioned(base string) bool {
	rest := base
	if _, after, ok := strings.Cut(base, "://"); ok {
		rest = after
	}
	_, path, _ := strings.Cut(rest, "/")
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	for _, seg := range strings.Split(path, "/") {
		if len(seg) >= 2 && (seg[0] == 'v' || seg[0] == 'V') && seg[1] >= '0' && seg[1] <= '9' {
			return true
		}
	}
	return false
}

// FetchURL asks for the model list at exactly url.
func FetchURL(ctx context.Context, url, key string, anthropic bool, headers map[string]string) ([]Model, error) {
	ms, err := fetchOne(ctx, strings.TrimSpace(url), key, anthropic, headers)
	if err == nil && len(ms) == 0 {
		err = errors.New(url + ": no models listed")
	}
	return ms, err
}

// modelPages caps how many pages of one model list are followed before
// the list is taken to be unreadable: a real catalog is one or two pages
// at PageLimit, and a relay that pages for ever stops here rather than
// being asked until it says so.
const modelPages = 20

// PageLimit is the page size asked of a list that pages, which Anthropic
// accepts: a real catalog of its own fits in one or two pages of it.
const PageLimit = 1000

// fetchOne asks the model list at url to its end: the first page as the
// URL stands, and every page after it with the id it ended at (Paged), so
// a list that pages is the whole list and not the twenty of its first
// page — a base whose only list is a paged one (Anthropic's own) has no
// other answer to fall back on, and was left with none (#1006).
func fetchOne(ctx context.Context, url, key string, anthropic bool, headers map[string]string) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var out []Model
	err := Paged(url, func(at string) (bool, string, error) {
		ms, more, last, err := fetchPage(ctx, at, key, anthropic, headers)
		if err != nil {
			return false, "", err
		}
		out = append(out, ms...)
		return more, last, nil
	})
	if err != nil {
		return nil, err
	}
	// a model the list (or its pages) names more than once is one model
	return Unique(out), nil
}

// Paged asks a model list that pages for every page of itself: page asks
// for one page, at the URL given, and says whether another page follows
// and the id it starts after. The first page is asked at list as it
// stands, so a list that does not page is asked exactly as it always was,
// and each page after it at the same list with limit=PageLimit and
// after_id set to the id the page before ended at. It stops when a page
// says none follows.
//
// What does not stop it leaves the list unread, and an unread list is no
// answer at all, as a page of it was (#904): a page that fails, a list
// that pages without naming the id to carry on from, one that answers the
// page just asked again under that same id, and one still paging after
// modelPages pages. Half a list is not a list — it is missing every model
// of the pages after, which the caller would take for models the vendor
// dropped, and would then drop from the user's picks.
//
// A caller that has to ask the list itself, for the headers it takes or
// the shape it reads, pages it here rather than with a rule of its own
// (provider.kiloModels).
//
// A vendor that takes a smaller page than PageLimit is still read to the
// end: a page refused for the size asked is asked again at a smaller one
// (smallerPage), and the pages after it at that size (Ledun on X: Ant
// Digital's MaaS answers limit=1000 "400 limit must be between 1 and
// 100", and the list was left unread).
func Paged(list string, page func(at string) (more bool, last string, err error)) error {
	after := ""
	size := PageLimit
	for n := 0; ; n++ {
		var more bool
		var last string
		for {
			at := list
			if after != "" {
				u, err := url.Parse(list)
				if err != nil {
					return fmt.Errorf("%s: not a URL to page: %w", list, err)
				}
				q := u.Query()
				q.Set("after_id", after)
				if size > 0 {
					q.Set("limit", strconv.Itoa(size))
				} else {
					q.Del("limit")
				}
				u.RawQuery = q.Encode()
				at = u.String()
			}
			var err error
			more, last, err = page(at)
			if err == nil {
				break
			}
			// the first page is asked as the list stands, with no size of
			// magpie's to lower
			smaller, ok := 0, false
			if after != "" {
				smaller, ok = smallerPage(err, size)
			}
			if !ok {
				return err
			}
			size = smaller
		}
		if !more {
			return nil
		}
		if last == "" || last == after {
			return fmt.Errorf("%s: only a page of the model list (has_more, last id %q), not the whole list", list, last)
		}
		// as many models as modelPages pages of PageLimit, at the size
		// asked now (the vendor's own, when none is, taken as 100 or more)
		if pages := modelPages * PageLimit / max(size, 100); n+1 >= pages {
			return fmt.Errorf("%s: still paging after %d pages of the model list (last id %q)", list, pages, last)
		}
		after = last
	}
}

// smallerPage is the page size to ask a list again at, after a page
// asked at size (0: no size asked) was refused for it: a vendor whose
// pages are smaller than magpie asks answers 400 (Ant Digital's MaaS:
// "limit must be between 1 and 100") or 422, a validator's status. The
// size the refusal names comes first (the largest number in its words
// that is under size), then 100, the most OpenAI-style lists take, then
// no size at all, the vendor's own; ok is false when none is left to try,
// or the refusal is not one of a page size: another status, or words
// about something else (Google's 400 "API key not valid" is not asked
// again three times).
func smallerPage(err error, size int) (int, bool) {
	var le *ListError
	if size <= 0 || !errors.As(err, &le) || (le.Status != http.StatusBadRequest && le.Status != http.StatusUnprocessableEntity) {
		return 0, false
	}
	if m := strings.ToLower(le.Msg); m != "" && !strings.Contains(m, "limit") && !strings.Contains(m, "page") && !strings.Contains(m, "size") {
		return 0, false
	}
	named := 0
	for _, d := range pageDigits.FindAllString(le.Msg, -1) {
		if n, err := strconv.Atoi(d); err == nil && n > 1 && n < size && n > named {
			named = n
		}
	}
	switch {
	case named > 0:
		return named, true
	case size > 100:
		return 100, true
	}
	return 0, true
}

var pageDigits = lazyre.New(`[0-9]+`)

// fetchPage asks one page of the model list at url, and says whether
// another page follows, and the id it starts after. The caller bounds the
// time a whole list may take (fetchOne), and which key header to ask with
// is learned once and kept for the list that learned it (listAuth).
func fetchPage(ctx context.Context, url, key string, anthropic bool, headers map[string]string) ([]Model, bool, string, error) {
	auth := listAuthOf(ctx)
	ask := func(only string) (*http.Response, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "magpie")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("x-api-key", key)
			// a vendor that takes one of the two alone
			OneAuth(req.Header, only)
		}
		if anthropic {
			req.Header.Set("anthropic-version", "2023-06-01")
		}
		// The user's own headers, after the defaults so a private auth scheme
		// wins. Written directly so the name keeps the exact case the user typed.
		for k, v := range headers {
			PutUserHeader(req.Header, k, v)
		}
		if sign := listSignerOf(ctx); sign != nil {
			if err := sign(req); err != nil {
				return nil, nil, err
			}
		}
		res, err := redirect.Keyed(http.DefaultClient).Do(req)
		if err != nil {
			return nil, nil, err
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		return res, b, nil
	}
	res, b, err := ask(auth.only)
	if err != nil {
		return nil, false, "", err
	}
	if auth.learned != nil && auth.only == "" && key != "" && BothAuthRefused(res.StatusCode, b) {
		// refused for sending both: each alone, the one taken kept
		for _, only := range OneAuthOrder {
			if res, b, err = ask(only); err != nil {
				return nil, false, "", err
			}
			if res.StatusCode != http.StatusUnauthorized && res.StatusCode != http.StatusForbidden {
				auth.learned(only)
				break
			}
		}
	}
	if res.StatusCode != http.StatusOK {
		return nil, false, "", listRefused(ctx, url, res, b)
	}
	return ReadPage(url, b, headers)
}

// ReadPage reads b, a page of the model list at url asked with headers; on
// its own for a list with rules beside it (provider.nexusModels).
func ReadPage(url string, b []byte, headers map[string]string) ([]Model, bool, string, error) {
	var v struct {
		Data    []liveModel `json:"data"`
		Models  []liveModel `json:"models"`
		HasMore bool        `json:"has_more"`
		LastID  string      `json:"last_id"`
	}
	// each row as it was sent too, for one that is a Codex catalog entry
	// (Model.Codex): rows decoded, so these decode alike
	var raw struct {
		Data   []json.RawMessage `json:"data"`
		Models []json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		// Together AI's list is the array alone, no "data" around it
		// (together-python's models.list reads the answer as a list)
		if json.Unmarshal(b, &v.Data) != nil {
			return nil, false, "", fmt.Errorf("%s: not a model list", url)
		}
		json.Unmarshal(b, &raw.Data)
	} else {
		json.Unmarshal(b, &raw)
	}
	rows := v.Data
	raws := raw.Data
	if len(rows) == 0 {
		rows, raws = v.Models, raw.Models
	}
	// A list that says it has more is a page of the vendor's catalog, not
	// the catalog: a model the user picked that lives on a later page is
	// not in this reply, and a base that answers without a model is read
	// as one that dropped it (#904). The pick would go for good, on a list
	// that never said the model was gone. So the pages are followed to the
	// end of the list (Paged), and only a list that cannot be read to its
	// end says nothing about what this base serves today, which keeps what
	// it listed last time. The shape is a convention, not a vendor's —
	// Anthropic's and OpenAI's /v1/models both page with has_more and
	// last_id.
	var out []Model
	vercel, together, jina := VercelGateway(url), TogetherAPI(url), JinaAPI(url)
	for i, r := range rows {
		id := r.ID
		if id == "" {
			id = r.Name
		}
		// Jina AI's list names each model "jina-ai/<model>", the shape
		// OpenRouter asks of the providers it lists, but its API takes
		// "<model>" alone: every request schema in its OpenAPI spec
		// (api.jina.ai/openapi.json) picks its shape by a bare id
		// ("jina-embeddings-v3", "jina-reranker-v3", "jina-ocr-v1"). So
		// the model is the id its API and docs use, the one a request
		// goes on with (fenglian980510 on X)
		if jina {
			id = strings.TrimPrefix(id, "jina-ai/")
		}
		var codex json.RawMessage
		if i < len(raws) && CodexEntry(raws[i]) {
			codex = raws[i]
			if id == "" {
				id = r.Slug // Codex's catalog names a model by its slug alone
			}
		}
		// an id with a control character in it is no model's: a terminal's
		// sequence, or a line of its own, for wherever the list is printed
		if id == "" || strings.ContainsFunc(id, unicode.IsControl) {
			continue
		}
		// one that goes from here and comes back (magpie_via.go)
		if loops(r.Via) {
			continue
		}
		// Another magpie's list is already what its user exposed. Keep
		// its retrieval models too; a vendor's general list still leaves
		// out models agents can't chat with.
		modelType, _ := r.Type.(string)
		decision := r.Kind == "decision" || strings.EqualFold(modelType, "decision")
		ins, outs := Kinds(r.Modalities.Input), Kinds(r.Modalities.Output)
		if ins == nil && outs == nil {
			// Volcengine Ark's names: {"input_modalities": […],
			// "output_modalities": ["video"]}
			ins, outs = Kinds(r.Modalities.InputModalities), Kinds(r.Modalities.OutputModalities)
		}
		if ins == nil && outs == nil && (r.Inputs != nil || r.Outputs != nil) {
			// the same names at the row's top level, the shape OpenRouter
			// asks of a provider's list (Jina AI's): "output_modalities":
			// ["embeddings"] for an embedding model
			ins, outs = Kinds(strs(r.Inputs)), Kinds(strs(r.Outputs))
		}
		if ins == nil && r.Modalities.Flat != nil {
			// a flat "modalities": ["text", "image"] array, where no input
			// list was named separately
			ins = Kinds(r.Modalities.Flat)
		}
		// a model the list says makes videos: another magpie's kind, or,
		// where the list marks no kind, Ark's domain "VideoGeneration" or
		// an output of video without text (doubao-seedance-*, wan2-1-*),
		// which is no model to chat with (axelburks on Discord: Ark's
		// Seedance sat among its chat models, not under Video models);
		// OpenAI's sora ids, whose bare list marks no kind and says no
		// modalities at all (#4954)
		// and xAI's own grok-imagine-video, which its list marks as
		// nothing (xaiFilms)
		// another magpie (X-Magpie-Drawers) already classifies every row by
		// kind ("image", "video", "decision", or serving API) and prefixes ids
		// with its upstream provider id, so trust its kind instead of re-running
		// name heuristics against prefixed ids (#10826).
		remote := headers["X-Magpie-Drawers"] != ""
		films := r.Kind == "video" || !remote && (r.Kind == "" && (r.Domain == "VideoGeneration" || slices.Contains(outs, "video") && !slices.Contains(outs, "text")) || FilmsID(id) || r.Kind == "" && xaiFilms(url, id))
		drawer := !films && !decision && (r.Kind == "image" || !remote && (DrawsID(id) && !strings.Contains(bareID(id), "deep-research") ||
			r.Kind == "" && (r.Domain == "ImageGeneration" || slices.Contains(outs, "image") && !slices.Contains(outs, "text"))))
		// and none the list says answers without text (Ark's 3D models)
		md := mdModel{ID: id}
		md.Modalities.Output = outs
		// one made for another API (embeddings, rerank, speech,
		// transcriptions) is kept, said so, for that API's routes and
		// groups (#5339); another magpie's list keeps them as it lists
		// them
		serves := ""
		if !drawer && !films && !decision && headers["X-Magpie-Drawers"] == "" {
			serves = ServesOf(id)
		}
		// Vercel's AI Gateway says what each row is (its "type"), which
		// the id and modalities don't always: its decision models
		// (liquid/d1, typesafe-ai/jev) and realtime voices answer no
		// chat, its voices and transcribers (elevenlabs/eleven-v3,
		// elevenlabs/scribe-v2) serve their own APIs. A "-batch" id
		// (anthropic/claude-sonnet-4.6-batch) is for its batch API alone:
		// "Synchronous requests don't accept -batch IDs"
		// Together AI's says it too (together-python's ModelType: chat,
		// language, code, image, embedding, moderation, rerank, audio,
		// transcribe, video), and its ids often don't: its embedding
		// togethercomputer/m2-bert-80M-32k-retrieval, its reranker
		// Salesforce/Llama-Rank-V1. Another list's row that says
		// "embedding" or "rerank" means the same
		// a model whose only output is embeddings (Jina's jina-clip-v2 and
		// jina-colbert-v2, whose ids don't say so) is one for that API
		if serves == "" && !drawer && !films && !decision && headers["X-Magpie-Drawers"] == "" && !slices.Contains(outs, "text") &&
			(slices.Contains(outs, "embeddings") || slices.Contains(outs, "embedding")) {
			serves = ServesEmbedding
		}
		// another magpie's row marked for one of those APIs
		// (provider.ServingHeader): its TTS and ASR models, which no id
		// rule here may know (Hank on Discord), as it serves them
		if headers["X-Magpie-Drawers"] != "" {
			switch r.Kind {
			case ServesEmbedding, ServesRerank, ServesSpeech, ServesTranscription:
				drawer, films, serves = false, false, r.Kind
			}
		}
		switch strings.ToLower(modelType) {
		case "embedding", "embeddings":
			drawer, films, serves = false, false, ServesEmbedding
		case "rerank", "reranking":
			drawer, films, serves = false, false, ServesRerank
		}
		if together {
			switch modelType {
			case "moderation":
				continue
			case "image":
				drawer, films, serves = true, false, ""
			case "video":
				drawer, films, serves = false, true, ""
			case "audio":
				serves = ServesSpeech
			case "transcribe":
				serves = ServesTranscription
			}
		}
		if vercel {
			if strings.HasSuffix(id, "-batch") {
				continue
			}
			switch modelType {
			case "evaluation":
				decision, drawer, films, serves = true, false, false, ""
			case "realtime":
				continue
			case "image":
				drawer, films, serves = true, false, ""
			case "video":
				drawer, films, serves = false, true, ""
			case "embedding":
				serves = ServesEmbedding
			case "reranking":
				serves = ServesRerank
			case "speech":
				serves = ServesSpeech
			case "transcription":
				serves = ServesTranscription
			}
		}
		if !drawer && !films && !decision && serves == "" && headers["X-Magpie-Drawers"] == "" && !textModel(md) {
			continue
		}
		name, plain := r.DisplayName, ""
		// OpenRouter's "Anthropic: Claude …" is a vendor-prefixed name;
		// leave it to the catalog rather than changing every display name.
		if name == "" && !strings.Contains(r.Name, ": ") {
			name = r.Name
		}
		if r.Label != "" {
			name = r.Label
			if r.DisplayName != "" && r.DisplayName != r.Label {
				plain = r.DisplayName
			}
		}
		if name == "" {
			name = id
		}
		by, shown, byShown := strings.TrimSpace(r.By), strings.TrimSpace(r.LabelShown), strings.TrimSpace(r.ByShown)
		if r.Label == "" || shown == name {
			shown = ""
		}
		if by == "" || byShown == by {
			byShown = ""
		}
		input := imageInput(ins)
		apis := EndpointAPIs(r.Endpoints)
		if native := EndpointAPIs(r.Native); len(native) > 0 {
			apis = native
		}
		if len(apis) == 0 {
			apis = targetAPIs(r.TypeTarget)
		}
		m := Model{ID: id, Name: name, Plain: plain, Shown: shown, By: by, ByShown: byShown, ImageInput: input, APIs: apis, Draws: drawer, Films: films, Decides: decision, Serves: serves,
			InputModalities: ins, OutputModalities: outs}
		if n, ok := positiveTokens(r.ContextLength); ok {
			m.Context = n
		} else if n, ok := positiveTokens(r.Window); ok {
			m.Context = n
		} else if n, ok := positiveTokens(r.MaxInput); ok {
			m.Context = n
		}
		if n, ok := positiveTokens(r.Output); ok {
			m.Output = n
		}
		m.Efforts = levelsOf(r.Levels)
		m.LlamaCpp = r.OwnedBy == "llamacpp"
		if SyntheticAPI(url) {
			syntheticFacts(&m, r)
		}
		if r.WebSearch == "native" || r.WebSearch == "magpie" {
			m.WebSearch = r.WebSearch
		}
		if input != nil {
			m.Images = *input
		}
		m.Tiers = tiersOf(r.Tiers)
		m.Ends = endsOn(r.ShutdownDate)
		var pr *Price
		if len(r.Price) > 0 && json.Unmarshal(r.Price, &pr) == nil && pr != nil && pr.Within(PriceMost) &&
			!slices.ContainsFunc(pr.Tiers, func(t Tier) bool { return t.Above <= 0 }) {
			m.Price = pr
		}
		if codex != nil {
			codexFacts(&m, r, codex)
		} else if n, ok := positiveTokens(r.MaxWindow); ok && headers["X-Magpie-Drawers"] != "" && m.Context > 0 && n > m.Context {
			// another magpie's word on the most its model may be raised
			// to above context_length (Copilot's tiered windows, #7296)
			m.MaxContext = n
		}
		kimiFacts(&m, r)
		if images, ok := r.SupportsImages.(bool); ok && m.ImageInput == nil {
			m.ImageInput, m.Images = &images, images
		}
		m.Free = m.Free || goFree(r.Go)
		m.Via = slices.Clip(r.Via)
		m.Local = localLogo(r.Local)
		m.PickedOnly = r.PickedOnly && (drawer || films)
		if r.Cards != nil {
			m.Cards, m.CardsTold = cardPaths(r.Cards), true
		}
		if p := EndpointAPIs([]string{r.Prefers}); len(p) == 1 {
			m.Prefers = p[0]
		}
		m.ChatPDF = r.ChatPDF
		m.ChatOffice = r.ChatOffice
		m.Types = openAITypes(r.Types)
		for _, s := range []*string{&m.Name, &m.Plain, &m.Shown, &m.By, &m.ByShown} {
			*s = termsafe.Line(*s)
		}
		if m.Name == "" {
			m.Name = id
		}
		out = append(out, m)
	}
	return out, v.HasMore, v.LastID, nil
}

// errorMessage is the message of a vendor's JSON error reply
// ({"error":{"message":…}}, {"error":"…"}, {"message":…}), cut short.
func errorMessage(b []byte) string {
	var v struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	msg := v.Message
	var e struct {
		Message string `json:"message"`
	}
	var s string
	if json.Unmarshal(v.Error, &e) == nil && e.Message != "" {
		msg = e.Message
	} else if json.Unmarshal(v.Error, &s) == nil && s != "" {
		msg = s
	}
	msg = strings.TrimSpace(msg)
	if r := []rune(msg); len(r) > 160 {
		msg = string(r[:160]) + "…"
	}
	return msg
}

// liveModalities decodes a vendor row's modalities whether it is an object
// (OpenCode/models.dev or Volcengine Ark), a flat string list, or an
// unexpected JSON value that should be ignored rather than failing the list.
type liveModalities struct {
	Input            []string
	Output           []string
	InputModalities  []string
	OutputModalities []string
	Flat             []string
}

func (m *liveModalities) UnmarshalJSON(data []byte) error {
	*m = liveModalities{}
	var obj struct {
		Input            []string `json:"input"`
		Output           []string `json:"output"`
		InputModalities  []string `json:"input_modalities"`
		OutputModalities []string `json:"output_modalities"`
	}
	if json.Unmarshal(data, &obj) == nil {
		m.Input = obj.Input
		m.Output = obj.Output
		m.InputModalities = obj.InputModalities
		m.OutputModalities = obj.OutputModalities
		return nil
	}
	var flat []string
	if json.Unmarshal(data, &flat) == nil {
		m.Flat = flat
		return nil
	}
	return nil
}

// endsOn is the day a list's shutdown_date gives (2027-01-06, or a time on
// it), "" for null, none or anything that is no date: a day that can't be
// read is not known, never past.
func endsOn(v any) string {
	s, _ := v.(string)
	day, _, _ := strings.Cut(strings.TrimSpace(s), "T")
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return ""
	}
	return day
}

type liveModel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	OwnedBy     any    `json:"owned_by"` // llama-server says "llamacpp"; not a string everywhere
	// object ({"input":[…],"output":[…]} or Volcengine Ark's
	// {"input_modalities":[…],"output_modalities":[…]}), or a flat string
	// array (["text","image"]); any odd value mustn't lose the whole list
	Modalities liveModalities `json:"modalities"`
	// a boolean image input flag (WorkBuddy2API Panel's list has it),
	// read only when no input kinds were listed
	SupportsImages any `json:"supports_images"`
	// what Volcengine Ark's list says a model is for: "LLM",
	// "VideoGeneration", "ImageGeneration"…
	Domain string `json:"domain"`
	// the day the vendor stops serving the model, or null (OpenAI's); any,
	// as an odd value mustn't lose the whole list
	ShutdownDate any `json:"shutdown_date"`
	// the paths the model is served on, where the vendor says: Command
	// Code's Claude models on /messages alone, its open ones on
	// /chat/completions and /responses
	Endpoints []string `json:"supported_endpoints"`
	// the kinds of API a New API relay's channels serve the model on
	// ("openai", "openai-response", "anthropic"); any, as a vendor's odd
	// value mustn't lose the whole list (openAITypes, #2822)
	Types any `json:"supported_endpoint_types"`
	// the context window, where the list tells it (OpenRouter, Command
	// Code, LiteLLM's max_input_tokens); any, as a vendor's odd value
	// mustn't lose the whole list
	ContextLength any `json:"context_length"`
	MaxInput      any `json:"max_input_tokens"`
	// what another magpie's list tells of each model: the APIs its own
	// provider serves it on, where a request goes on as it is rather
	// than translated (native_endpoints), its longest reply and its
	// reasoning levels. any, as a vendor's odd value mustn't lose the
	// whole list
	Native []string `json:"native_endpoints"`
	Output any      `json:"max_output_tokens"`
	Levels any      `json:"supported_reasoning_levels"`
	// another magpie's name for the model with its provider there after
	// it, and "image", "video" or "decision" for its other models
	Label string `json:"magpie_label"`
	// Label and By as that magpie's own lists say them, when the user
	// gave the subscription a name there (Model.Shown, Model.ByShown)
	LabelShown string `json:"magpie_label_shown"`
	ByShown    string `json:"magpie_by_shown"`
	// the provider serving the model there, the first in a chain of
	// magpies (Model.By)
	By string `json:"magpie_by"`
	// the logo of the server on one of that magpie's user's computers
	// that runs the model there (Model.Local); any, as an odd value
	// mustn't lose the whole list
	Local any    `json:"magpie_local"`
	Kind  string `json:"kind"`
	// how another magpie searches the web for the model: "native" or
	// "magpie" (Model.WebSearch)
	WebSearch string `json:"web_search"`
	// the service tiers another magpie offers its Codex on the model
	// (Fast's "priority"), as Codex's catalog writes them ({"id":…}) or
	// as plain ids: kept as Model.Tiers (#1234). any, as an odd value
	// mustn't lose the whole list
	Tiers any `json:"service_tiers"`
	// what another magpie counts a call to the model at, asked for with
	// its X-Magpie-Prices header: the price its user set, else its list
	// price. Raw, as an odd value mustn't lose the whole list
	Price json.RawMessage `json:"magpie_price"`
	// the magpies another magpie's model passes through to its vendor,
	// itself last (magpie_via.go)
	Via []string `json:"magpie_via"`
	// an image or video model another magpie's Automatic never picks
	// (Model.PickedOnly)
	PickedOnly bool `json:"magpie_picked_only"`
	// the provider paths there of a routing group's members (Model.Cards);
	// nil when that magpie didn't say
	Cards []string `json:"magpie_cards"`
	// the path another magpie asks the model on best (magpie_prefers): its
	// provider's own best API for it, or a routing group's
	// (provider.PreferredEndpoint), which native_endpoints, in the order
	// that magpie's provider speaks them, doesn't tell
	Prefers string `json:"magpie_prefers"`
	// whether the remote magpie safely accepts inline PDFs as Chat file
	// parts for this model (Model.ChatPDF)
	ChatPDF bool `json:"magpie_chat_pdf"`
	// whether the remote magpie safely accepts inline Office/OpenDocument
	// files as Chat file parts for this model (Model.ChatOffice)
	ChatOffice bool `json:"magpie_chat_office"`
	// the protocol family PipeLLM routes the model by: openai, anthropic
	// or gemini
	TypeTarget string `json:"type_target"`
	// what Vercel's AI Gateway says a model is: "language", "image",
	// "video", "embedding", "reranking", "speech", "transcription",
	// "realtime" or "evaluation" (read for its list alone; Anthropic's
	// rows say "model"). any, as a vendor's non-string value (e.g. a
	// numeric enum, #10273) mustn't lose the whole list
	Type any `json:"type"`
	// a Codex catalog entry's (CodexEntry): its id, its window and the
	// most it may be raised to, and what it takes. any, as an odd value
	// mustn't lose the whole list
	Slug      string `json:"slug"`
	Window    any    `json:"context_window"`
	MaxWindow any    `json:"max_context_window"`
	Inputs    any    `json:"input_modalities"`
	// what a model gives, at the row's top level: OpenRouter's shape for
	// a provider's list (Jina AI's), ["embeddings"] for an embedding
	// model. any, as an odd value mustn't lose the whole list
	Outputs any `json:"output_modalities"`
	// what Kimi Code's list (/coding/v1/models) says of a model's
	// thinking and tools, flat and nested: supports_thinking_type
	// "only" is a model that always thinks, supports_dynamic_tools one
	// that loads tools mid-conversation, think_efforts' default_effort
	// the effort it thinks at unasked (Model.AlwaysThinks, DynamicTools,
	// DefaultEffort). any, as an odd value mustn't lose the whole list
	ThinkingType any `json:"supports_thinking_type"`
	DynTools     any `json:"supports_dynamic_tools"`
	ThinkEfforts any `json:"think_efforts"`
	Reasoning    any `json:"reasoning"`
	Tools        any `json:"tools"`
	// Synthetic's own list names its reasoning levels and reply limit
	// differently; any, so an odd value leaves the older fields usable.
	ReasoningParameters any `json:"reasoning_parameters"`
	SupportedFeatures   any `json:"supported_features"`
	OutputLength        any `json:"max_output_length"`
	// what OpenCode Go's list (/zen/go/v1/models) says of a model on its
	// plans: monthly_usage, the requests each plan's month holds, is null
	// on a model its windows don't count, one of its free ones (beam-free,
	// hy4-flash-free), which Go serves with every window used up (#7496).
	// Raw, as an odd value mustn't lose the whole list
	Go json.RawMessage `json:"go"`
}

// localLogo is a list's magpie_local as kept: a logo's name ("ollama",
// "mlx-serve"), or "generic" for a value that says a server of the user's
// runs the model but names no logo this magpie can draw by; "" when the
// list says none.
func localLogo(v any) string {
	s, _ := v.(string)
	if s = strings.TrimSpace(s); s == "" {
		return ""
	}
	if len(s) > 48 || strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return "generic"
	}
	return s
}

// goFree says OpenCode Go's word on a model (liveModel's Go) is that its
// plan's windows don't count it: a monthly_usage that is null, not left
// out. An object Go fills in per plan, or anything else, is a model that
// draws on them.
func goFree(raw json.RawMessage) bool {
	var g map[string]json.RawMessage
	if json.Unmarshal(raw, &g) != nil {
		return false
	}
	u, ok := g["monthly_usage"]
	return ok && string(bytes.TrimSpace(u)) == "null"
}

// kimiFacts reads what Kimi Code's model list says of a model's thinking
// and tools into m, from its flat fields or their nested forms
// (reasoning.type, reasoning.effort.default, tools.dynamic_load).
func kimiFacts(m *Model, r liveModel) {
	field := func(v any, keys ...string) any {
		for _, k := range keys {
			o, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = o[k]
		}
		return v
	}
	if t, _ := r.ThinkingType.(string); t == "only" {
		m.AlwaysThinks = true
	} else if t, _ := field(r.Reasoning, "type").(string); t == "only" && r.ThinkingType == nil {
		m.AlwaysThinks = true
	}
	if b, ok := r.DynTools.(bool); ok {
		m.DynamicTools = b
	} else if b, ok := field(r.Tools, "dynamic_load").(bool); ok {
		m.DynamicTools = b
	}
	if d, _ := field(r.ThinkEfforts, "default_effort").(string); d != "" {
		m.DefaultEffort = d
	} else if d, _ := field(r.Reasoning, "effort", "default").(string); d != "" {
		m.DefaultEffort = d
	}
}

// positiveTokens returns v as a whole positive token count within int range;
// strings, negatives, zero, fractions and out-of-range numbers return false so
// an odd vendor field never corrupts or drops the rest of the list.
func positiveTokens(v any) (int, bool) {
	n, ok := v.(float64)
	if !ok || n <= 0 || n >= math.Exp2(strconv.IntSize-1) || math.Trunc(n) != n {
		return 0, false
	}
	return int(n), true
}

// codexFacts reads what a Codex catalog entry says of its model into m:
// the window, the most it may be raised to and whether it takes images,
// where the row says nothing else of them. The entry itself is kept
// whole in m.Codex.
func codexFacts(m *Model, r liveModel, raw json.RawMessage) {
	m.Codex = raw
	if n, ok := positiveTokens(r.Window); ok && m.Context == 0 {
		m.Context = n
	}
	if n, ok := positiveTokens(r.MaxWindow); ok && n > m.Context {
		m.MaxContext = n
	}
	if xs, ok := r.Inputs.([]any); ok && m.InputModalities == nil {
		in := []string{}
		for _, x := range xs {
			if s, ok := x.(string); ok {
				in = append(in, s)
			}
		}
		in = Kinds(in)
		m.InputModalities, m.ImageInput = in, imageInput(in)
		m.Images = *m.ImageInput
	}
}

// tiersOf are the ids of a list's service_tiers, as Codex's catalog
// writes them ([{"id":"priority","name":"Fast"}]) or as plain ids.
func tiersOf(v any) []string {
	xs, _ := v.([]any)
	var out []string
	for _, x := range xs {
		id, _ := x.(string)
		if o, ok := x.(map[string]any); ok {
			id, _ = o["id"].(string)
		}
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// levelsOf are the efforts of a list's supported_reasoning_levels, as
// magpie and Codex write them ([{"effort":"high"}]) or as plain names.
func levelsOf(v any) []string {
	xs, _ := v.([]any)
	var out []string
	for _, x := range xs {
		e, _ := x.(string)
		if o, ok := x.(map[string]any); ok {
			e, _ = o["effort"].(string)
		}
		if e != "" && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// EndpointAPIs names the APIs of a model list's supported_endpoints —
// "chat", "responses", "anthropic" — leaving out any magpie doesn't speak
// (Copilot's websocket one); nil when it names none of them.
func EndpointAPIs(endpoints []string) []string {
	var out []string
	for _, e := range endpoints {
		var api string
		switch strings.TrimPrefix(strings.TrimSuffix(e, "/"), "/v1") {
		case "/chat/completions":
			api = "chat"
		case "/responses":
			api = "responses"
		case "/messages":
			api = "anthropic"
		}
		if api != "" && !slices.Contains(out, api) {
			out = append(out, api)
		}
	}
	return out
}

// openAITypes are which of OpenAI's two APIs a relay's
// supported_endpoint_types names, "chat" and "responses"; nil unless it
// names Responses, as Chat is where such a model is asked anyway. "openai"
// is Chat Completions in New API, whose Responses is "openai-response";
// other relays write "chat", "openai-chat" and "responses" (#2822).
func openAITypes(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, e := range list {
		t, _ := e.(string)
		var api string
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "openai", "chat", "openai-chat":
			api = "chat"
		case "openai-response", "openai-responses", "responses":
			api = "responses"
		}
		if api != "" && !slices.Contains(out, api) {
			out = append(out, api)
		}
	}
	if !slices.Contains(out, "responses") {
		return nil
	}
	return out
}

// targetAPIs are the APIs a model is served on by its type_target, as
// PipeLLM's list says it: its own /v1/chat/completions and /v1/responses
// take the openai family alone, /v1/messages the anthropic one (asked
// there rather than through a converter), and its converter for Chat
// (/openai/v1) every family, Gemini's too.
func targetAPIs(target string) []string {
	switch target {
	case "openai":
		return []string{"chat", "responses"}
	case "anthropic":
		return []string{"anthropic"}
	case "gemini":
		return []string{"chat"}
	}
	return nil
}

// Decorate fills in names and reasoning levels for live models from the
// catalog's entry for the same id, keeping the live order.
func Decorate(live []Model, known []Model) []Model {
	// known's models by index, not copied whole into the maps: each list
	// of hundreds copied every model twice, 640 MB of what a live magpie
	// allocated in two hours
	byID := make(map[string]int32, len(known))
	var bySame map[string]int32
	for i, m := range known {
		byID[m.ID] = int32(i)
	}
	find := func(ix map[string]int32, id string) (Model, bool) {
		if i, ok := ix[id]; ok {
			return known[i], true
		}
		return Model{}, false
	}
	out := make([]Model, 0, len(live))
	fallback := make([]string, len(live))
	for i, m := range live {
		k, ok := find(byID, m.ID)
		if i := strings.LastIndexByte(m.ID, '/'); !ok && i >= 0 {
			k, ok = find(byID, m.ID[i+1:]) // a gateway's "deepseek/deepseek-chat"
		}
		if !ok && len(known) > 0 {
			// the same model under another spelling (SameModel): Ark's
			// list says glm-5-3-flash-260828 where its plan's catalog
			// says glm-5.3-flash. Of several, the first known.
			if bySame == nil {
				bySame = make(map[string]int32, len(known))
				for j, x := range known {
					if _, dup := bySame[SameModel(x.ID)]; !dup {
						bySame[SameModel(x.ID)] = int32(j)
					}
				}
			}
			k, ok = find(bySame, SameModel(m.ID))
		}
		if ok {
			if m.Name == "" || m.Name == m.ID {
				fallback[i] = k.Name
			}
			if !m.TemplateEffort { // the loaded GGUF's template knows its own levels
				m.Efforts = k.Efforts
			}
			m.Released, m.Provider = k.Released, k.Provider
			m.Reasoning = m.Reasoning || k.Reasoning
			if m.ImageInput == nil {
				m.ImageInput = k.ImageInput
				m.Images = m.Images || k.Images
				m.InputModalities = k.InputModalities
			}
			if m.OutputModalities == nil {
				m.OutputModalities = k.OutputModalities
			}
			if m.Context == 0 {
				m.Context = k.Context
			}
			if m.Output == 0 {
				m.Output = k.Output
			}
			if k.Temperature != nil {
				m.Temperature = k.Temperature
			}
		}
		out = append(out, m)
	}
	fillNames(nil, out, fallback, false)
	return out
}

// PriceMost is the most a vendor could charge for a million tokens, in
// USD. A price told by another computer (another magpie, a relay, a
// plugin's vendor) with a part above it is no price: 1e307 is a number,
// but a call's cost at it isn't one, and a page with such a cost in it
// can't be written as JSON at all.
const PriceMost = 1e6

// Within reports whether each part of a price, its tiers' too, is a number
// from 0 to most.
func (p Price) Within(most float64) bool {
	ok := func(vs ...float64) bool {
		for _, v := range vs {
			if !(v >= 0 && v <= most) { // NaN is neither
				return false
			}
		}
		return true
	}
	if !ok(p.Input, p.Output, p.CacheRead, p.CacheWrite, p.CacheWrite1h) {
		return false
	}
	for _, t := range p.Tiers {
		if !ok(t.Input, t.Output, t.CacheRead, t.CacheWrite, t.CacheWrite1h) {
			return false
		}
	}
	return true
}

// TogetherAPI says u is Together AI's API, whose model list says what
// each model is for (its "type").
func TogetherAPI(u string) bool {
	x, err := url.Parse(strings.TrimSpace(u))
	return err == nil && strings.EqualFold(x.Hostname(), "api.together.xyz")
}

// JinaAPI reports whether u is at Jina AI's API (api.jina.ai), whose
// model list names a model by an id its API doesn't take (fetchPage).
func JinaAPI(u string) bool {
	x, err := url.Parse(strings.TrimSpace(u))
	return err == nil && strings.EqualFold(x.Hostname(), "api.jina.ai")
}

// strs is the strings of v, a JSON array read as any; nil for anything
// else.
func strs(v any) []string {
	xs, ok := v.([]any)
	if !ok {
		return nil
	}
	out := []string{}
	for _, x := range xs {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// VercelGateway reports whether u is at Vercel's AI Gateway
// (ai-gateway.vercel.sh), whose model list marks each row's type.
func VercelGateway(u string) bool {
	x, err := urlmemo.Parse(strings.TrimSpace(u))
	return err == nil && strings.EqualFold(x.Hostname(), "ai-gateway.vercel.sh")
}

// ListError is a model list the vendor answered with an error status:
// Status is it, for a caller to tell a refused key (401) from the rest.
type ListError struct {
	URL, StatusText, Msg string
	Status               int
}

func (e *ListError) Error() string {
	if e.Msg != "" {
		return fmt.Sprintf("%s: %s (%s)", e.URL, e.StatusText, e.Msg)
	}
	return fmt.Sprintf("%s: %s", e.URL, e.StatusText)
}
