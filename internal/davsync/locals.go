package davsync

// The plugins added from a folder or a file (cheez_ai on X). No registry has
// them, so with the providers synced each computer puts its own at
// magpie/usage/<id>.magpie-plugin, files and all, one file a plugin, sealed
// with the passphrase as the shared usage beside them is, and brings the
// others' in: a copy in magpie's own folder there (plugin.PutLocal), never
// the author's. They are nothing of the backup, so a backup file has none of
// them and an older magpie never sees them.
//
// A record is written only by the computer its plugin comes from. A plugin
// removed, there or where its copy is, leaves magpie/usage/<id>.magpie-plugin-gone:
// whatever else is on the server, it goes everywhere, its author's folder
// left as it is. So a record or a list that is missing says nothing, and
// takes nothing away. One added again has another id (plugin.Local.ID).
//
// A computer that follows the server brings the others' in and puts nothing.

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

const (
	pluginExt     = ".magpie-plugin"
	pluginGoneExt = ".magpie-plugin-gone"
)

func pluginFile(name string) bool {
	return strings.HasSuffix(name, pluginExt) || strings.HasSuffix(name, pluginGoneExt)
}

// localsEvery is how often a sync looks at them, here and on the server; a
// sync asked for (SyncNow), and one after a plugin was added or removed
// here, look whatever the time. localsAgain is how long a record put that
// the server doesn't list waits to be put again, as a server that lists only
// some of its files never lists it; localsRetry how long one that couldn't
// be brought in does.
var (
	localsEvery = 15 * time.Minute
	localsAgain = 24 * time.Hour
	localsRetry = time.Hour
)

// localsSkipped leaves them out of a sync, as agentsSkipped does the agents.
var localsSkipped bool

// localsState is what was put and brought in, kept with the sync's state.
type localsState struct {
	At time.Time `json:"at,omitzero"`
	// List is what plugins.json listed at the last look (plugin.LocalsStamp)
	List string                `json:"list,omitempty"`
	Sent map[string]sentPlugin `json:"sent,omitempty"` // this computer's, as put
	Got  map[string]gotPlugin  `json:"got,omitempty"`  // the others', as read last
	// Gone are the ones removed on some computer. NotHere are the copies
	// removed on this one alone, which no one is told of: they aren't
	// brought in again.
	Gone    map[string]bool `json:"gone,omitempty"`
	NotHere map[string]bool `json:"notHere,omitempty"`
	// Stay are the Gone ones left on this computer, as they serve a
	// provider kept on it (stays)
	Stay map[string]bool `json:"stay,omitempty"`
	// Take are the ones whose newer version is asked for over what was
	// changed here (TakePlugin)
	Take map[string]bool `json:"take,omitempty"`
	Say  LocalPlugins    `json:"say,omitzero"`
}

type sentPlugin struct {
	Sum  string    `json:"sum"` // plugin.Local.Sum
	At   time.Time `json:"at"`
	Name string    `json:"name"`
}

type gotPlugin struct {
	Ver    string `json:"ver,omitempty"` // the file's, as listed
	Name   string `json:"name,omitempty"`
	Sum    string `json:"sum,omitempty"`
	Code   string `json:"code,omitempty"`   // plugin.Local.Code
	Edited bool   `json:"edited,omitempty"` // left for what was changed here
	// Why is what stopped it, and Tried when
	Why   string    `json:"why,omitempty"`
	Tried time.Time `json:"tried,omitzero"`
}

// LocalPlugins is what Sync's status says of the plugins added from a folder
// or a file: nothing of one that syncs whole.
type LocalPlugins struct {
	// TooBig are this computer's that don't go, and Stays the files of the
	// others that don't go with them: too big, or holding secrets by their
	// names
	TooBig []string      `json:"tooBig,omitempty"`
	Stays  []PluginFiles `json:"stays,omitempty"`
	// Off are other computers' that came switched off, as this computer has
	// another plugin of the name
	Off []string `json:"off,omitempty"`
	// Edited are the copies changed here with a newer version waiting
	Edited []EditedPlugin `json:"edited,omitempty"`
	// Failed are the ones that couldn't be read or put in, and why
	Failed []PluginFailed `json:"failed,omitempty"`
	// Error is why none could be synced
	Error string `json:"error,omitempty"`
}

type (
	PluginFiles struct {
		Name  string   `json:"name"`
		Files []string `json:"files"`
	}
	EditedPlugin struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	PluginFailed struct {
		Name string `json:"name,omitempty"` // "" for one never read
		Why  string `json:"why"`
	}
)

func (p LocalPlugins) none() bool {
	return len(p.TooBig)+len(p.Stays)+len(p.Off)+len(p.Edited)+len(p.Failed) == 0 && p.Error == ""
}

// gonePlugin is what a .magpie-plugin-gone file holds.
type gonePlugin struct {
	ID string    `json:"id"`
	By string    `json:"by"` // the computer it was removed on
	At time.Time `json:"at"`
}

// shareLocals puts this computer's plugins added by their path on the server
// and brings the others' in. Its failure is kept apart from the sync's, as
// usage's is.
func shareLocals(ctx context.Context, c Config, st *state, force bool) {
	if localsSkipped || !c.syncs("providers") {
		return
	}
	p := st.Locals
	if p == nil {
		p = &localsState{}
		st.Locals = p
	}
	list, err := plugin.LocalsStamp()
	if err == nil && !force && len(p.Take) == 0 && list == p.List && time.Since(p.At) < localsEvery {
		return
	}
	fs, ok := filesOf(c)
	if !ok {
		return
	}
	p.Say = LocalPlugins{}
	if err == nil {
		err = (&localsSync{c: c, localsState: p, fs: fs, force: force}).run(ctx)
	}
	if err != nil {
		p.Say.Error = err.Error()
		return
	}
	p.At, p.List = time.Now(), list
}

// localsSync is one look at them.
type localsSync struct {
	*localsState
	c     Config
	fs    files
	force bool

	me     string
	listed map[string]string
	// own are this computer's, copies the others' here, by id
	own, copies map[string]plugin.LocalHere
	// codes are own's, and unread the names of the ones that couldn't be
	// read: whether another computer's is the same isn't known
	codes, unread map[string]bool
	// unsure are the ones a gone file is there for that couldn't be read:
	// left as they are this time
	unsure map[string]bool
}

func (s *localsSync) run(ctx context.Context) (err error) {
	s.me, _ = usage.Computer()
	if err := s.read(); err != nil {
		return err
	}
	if s.listed, err = s.fs.list(ctx); err != nil {
		return err
	}
	for _, m := range []*map[string]bool{&s.Gone, &s.NotHere, &s.unsure} {
		if *m == nil {
			*m = map[string]bool{}
		}
	}
	if s.Sent == nil {
		s.Sent = map[string]sentPlugin{}
	}
	if s.Got == nil {
		s.Got = map[string]gotPlugin{}
	}
	s.goneThere(ctx)
	if err := s.goneHere(ctx); err != nil {
		return err
	}
	put := false
	for _, f := range slices.Sorted(maps.Keys(s.listed)) {
		id, ok := strings.CutSuffix(f, pluginExt)
		if _, sent := s.Sent[id]; !ok || sent || !plugin.ValidLocal(id) || s.Gone[id] || s.unsure[id] || s.NotHere[id] {
			continue
		}
		if _, ok := s.own[id]; ok {
			continue
		}
		put = s.bring(ctx, id, s.listed[f]) || put
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if put {
		if err := s.read(); err != nil {
			return err
		}
	}
	for _, h := range sortedLocals(s.copies) {
		if h.Twin {
			s.Say.Off = append(s.Say.Off, h.Name)
		}
	}
	return s.send(ctx)
}

func (s *localsSync) read() error {
	here, err := plugin.Locals(s.me)
	if err != nil {
		return err
	}
	s.own, s.copies = map[string]plugin.LocalHere{}, map[string]plugin.LocalHere{}
	s.codes, s.unread = map[string]bool{}, map[string]bool{}
	for _, h := range here {
		if h.Got {
			s.copies[h.ID] = h
			continue
		}
		s.own[h.ID] = h
		switch {
		case h.Err != nil:
			s.unread[h.Name] = true
			if was, ok := s.Sent[h.ID]; ok {
				s.unread[was.Name] = true
			}
		case !h.TooBig:
			s.codes[h.Code()] = true
		}
	}
	return nil
}

func sortedLocals(m map[string]plugin.LocalHere) []plugin.LocalHere {
	return slices.SortedFunc(maps.Values(m), func(a, b plugin.LocalHere) int {
		return strings.Compare(a.Name+"\x00"+a.ID, b.Name+"\x00"+b.ID)
	})
}

func (s *localsSync) failed(name string, err error) {
	s.Say.Failed = append(s.Say.Failed, PluginFailed{Name: name, Why: err.Error()})
}

// goneThere takes away what was removed on another computer.
func (s *localsSync) goneThere(ctx context.Context) {
	for f := range s.listed {
		id, ok := strings.CutSuffix(f, pluginGoneExt)
		if !ok || !plugin.ValidLocal(id) || s.Gone[id] {
			continue
		}
		_, own := s.own[id]
		_, here := s.copies[id]
		_, sent := s.Sent[id]
		if _, there := s.listed[id+pluginExt]; !own && !here && !sent && !there {
			continue
		}
		b, err := readSealed(ctx, s.fs, f, s.c.Passphrase)
		var g gonePlugin
		if err == nil {
			err = json.Unmarshal(b, &g)
		}
		if err == nil && g.ID != id { // named for another: left alone
			err = fmt.Errorf("%s is of the plugin %q", f, g.ID)
		}
		if err != nil {
			s.unsure[id] = true
			s.failed(cmp.Or(s.own[id].Name, s.copies[id].Name), fmt.Errorf("reading %s: %w", f, err))
			continue
		}
		s.Gone[id] = true
	}
	for id := range s.Gone {
		if stays, known := s.stays(id); !known {
			continue // for the next look
		} else if stays {
			delete(s.Sent, id)
			delete(s.Got, id)
			s.unput(ctx, id)
			continue
		}
		if h, ok := s.own[id]; ok {
			// off the list alone: its folder is its author's
			if err := removePlugin(h.Spec); err != nil {
				s.failed(h.Name, err)
				continue
			}
			delete(s.own, id)
			delete(s.codes, h.Code())
		}
		if h, ok := s.copies[id]; ok {
			if err := s.takeAway(h); err != nil {
				s.failed(h.Name, err)
				continue
			}
		}
		delete(s.Sent, id)
		delete(s.Got, id)
		s.unput(ctx, id)
	}
}

// stays is whether the plugin id, removed on another computer, is left here:
// it serves a provider kept on this computer (Only on this device), or did
// when it was removed there. It is this computer's alone from then on. known
// is false when which providers are kept here couldn't be read.
func (s *localsSync) stays(id string) (stays, known bool) {
	h, ok := s.own[id]
	if !ok {
		h, ok = s.copies[id]
	}
	if !ok || h.Spec == "" {
		delete(s.Stay, id)
		return false, true
	}
	if s.Stay[id] {
		return true, true
	}
	kept, err := provider.PluginsKeptHere()
	if err != nil {
		s.failed(h.Name, err)
		return false, false
	}
	if !slices.Contains(kept, plugin.Name(h.Spec)) {
		return false, true
	}
	if s.Stay == nil {
		s.Stay = map[string]bool{}
	}
	s.Stay[id] = true
	return true, true
}

// takeAway removes the copy h. One whose code was changed here stays, no
// sync's any more.
func (s *localsSync) takeAway(h plugin.LocalHere) error {
	if h.Spec != "" && len(h.Edited) > 0 {
		delete(s.copies, h.ID)
		return plugin.LetGoLocal(h.ID)
	}
	if h.Spec != "" {
		if err := removePlugin(h.Spec); err != nil {
			return err
		}
	}
	delete(s.copies, h.ID)
	return plugin.DropLocal(h.ID)
}

// unput takes the record of a plugin that is gone off the server, whoever
// put it: no computer reads it again.
func (s *localsSync) unput(ctx context.Context, id string) {
	if _, there := s.listed[id+pluginExt]; !there || s.c.FollowServer {
		return
	}
	if err := s.fs.remove(ctx, id+pluginExt); err != nil {
		log.Printf("davsync: taking the removed plugin %s off the server: %v", id, err)
	}
}

// goneHere tells the others of what the user removed here: one of this
// computer's own, or a copy. Not of a copy that came switched off beside this
// computer's own of the same name, which the user has no use for here: told,
// it would take the plugin from the computer that does use it. Nor of any
// while this computer follows the server.
func (s *localsSync) goneHere(ctx context.Context) error {
	tell := func(id string) error {
		b, err := sealedJSON(gonePlugin{ID: id, By: s.me, At: time.Now().UTC().Truncate(time.Second)}, s.c.Passphrase)
		if err != nil {
			return err
		}
		if err := s.fs.write(ctx, id+pluginGoneExt, b); err != nil {
			return err
		}
		s.Gone[id] = true
		s.unput(ctx, id)
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(s.Sent)) {
		if _, ok := s.own[id]; ok || s.unsure[id] || s.c.FollowServer {
			continue
		}
		if err := tell(id); err != nil {
			return err
		}
		delete(s.Sent, id)
	}
	for _, h := range sortedLocals(s.copies) {
		if h.Spec != "" || !h.Listed || s.unsure[h.ID] {
			continue
		}
		if s.c.FollowServer || h.CameOff {
			s.NotHere[h.ID] = true
		} else if err := tell(h.ID); err != nil {
			return err
		}
		if err := plugin.DropLocal(h.ID); err != nil {
			return err
		}
		delete(s.copies, h.ID)
		delete(s.Got, h.ID)
	}
	return nil
}

// bring puts another computer's plugin id here, its record at version ver on
// the server, or leaves it as it is here; whether it was put in is told.
func (s *localsSync) bring(ctx context.Context, id, ver string) bool {
	was := s.Got[id]
	h, here := s.copies[id]
	take := s.Take[id]
	delete(s.Take, id)
	var l plugin.Local
	if ver != "" && was.Ver == ver && !take {
		switch {
		case here && h.Err != nil:
			s.failed(h.Name, h.Err)
			return false
		case s.codes[was.Code]:
			s.sameHere(h, here)
			return false
		case !here && s.unread[was.Name]:
			return false
		case here && h.Done != "" && h.Done == was.Sum:
			return false
		case here && was.Edited && len(h.Edited) > 0:
			s.Say.Edited = append(s.Say.Edited, EditedPlugin{ID: id, Name: h.Name})
			return false
		case was.Why != "" && !s.force && time.Since(was.Tried) < localsRetry:
			s.failed(was.Name, errors.New(was.Why))
			return false
		case here && h.Whole && h.Sum() == was.Sum: // its dependencies, or the list, are left
			l = h.Local
		}
	}
	got := gotPlugin{Ver: ver, Name: cmp.Or(h.Name, was.Name), Tried: time.Now().UTC().Truncate(time.Second)}
	stopped := func(err error) bool {
		got.Why = err.Error()
		s.Got[id] = got
		s.failed(got.Name, err)
		return false
	}
	if l.Files == nil {
		f := id + pluginExt
		b, err := readSealed(ctx, s.fs, f, s.c.Passphrase)
		if err == nil {
			err = json.Unmarshal(b, &l)
		}
		if err == nil && l.ID != id { // named for another: left alone
			err = fmt.Errorf("it is of the plugin %q", l.ID)
		}
		if err != nil {
			return stopped(fmt.Errorf("reading %s: %w", f, err))
		}
	}
	got.Name, got.Sum, got.Code = l.Name, l.Sum(), l.Code()
	if s.codes[got.Code] {
		s.Got[id] = got
		s.sameHere(h, here)
		return false
	}
	if !here && s.unread[l.Name] {
		s.Got[id] = got
		return false
	}
	_, err := plugin.PutLocal(ctx, l, take)
	if errors.Is(err, plugin.ErrEdited) {
		got.Edited = true
		s.Say.Edited = append(s.Say.Edited, EditedPlugin{ID: id, Name: l.Name})
	} else if err != nil {
		return stopped(err)
	}
	s.Got[id] = got
	return true
}

// sameHere is another computer's plugin being one this computer has of its
// own, file for file: it has no copy here, and one that came switched off
// when the two differed goes.
func (s *localsSync) sameHere(h plugin.LocalHere, here bool) {
	if !here || !h.Twin || len(h.Edited) > 0 {
		return
	}
	if err := s.takeAway(h); err != nil {
		s.failed(h.Name, err)
	}
}

// send puts this computer's own on the server, each when it changed.
func (s *localsSync) send(ctx context.Context) error {
	if s.c.FollowServer {
		return nil
	}
	for _, h := range sortedLocals(s.own) {
		if s.Gone[h.ID] || s.unsure[h.ID] {
			continue
		}
		if h.Err != nil {
			s.failed(h.Name, h.Err)
			continue
		}
		if h.TooBig {
			s.Say.TooBig = append(s.Say.TooBig, h.Name)
			continue
		}
		if stays := slices.Sorted(slices.Values(slices.Concat(h.Left, h.Secret, h.Skipped))); len(stays) > 0 {
			s.Say.Stays = append(s.Say.Stays, PluginFiles{Name: h.Name, Files: stays})
		}
		l := h.Local
		l.Options = provider.CarriedOptions(l.Options, s.c.Keys)
		sum := l.Sum()
		_, there := s.listed[h.ID+pluginExt]
		if was := s.Sent[h.ID]; was.Sum == sum && (there || !s.force && time.Since(was.At) < localsAgain) {
			continue
		}
		b, err := sealedJSON(l, s.c.Passphrase)
		if err != nil {
			return err
		}
		if err := s.fs.write(ctx, h.ID+pluginExt, b); err != nil {
			return err
		}
		s.Sent[h.ID] = sentPlugin{Sum: sum, At: time.Now().UTC().Truncate(time.Second), Name: h.Name}
	}
	return nil
}

// sealedJSON is v as readSealed reads it back.
func sealedJSON(v any, pass string) ([]byte, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return sealedBytes(plain, pass)
}

// sealedBytes is plain as unseal gives it back.
func sealedBytes(plain []byte, pass string) ([]byte, error) {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write(plain)
	w.Close()
	return backup.SealData(z.Bytes(), pass)
}

// TakePlugin has the copy of another computer's plugin id, changed here with
// a newer version waiting (LocalPlugins.Edited), take that version, and
// syncs. The files changed here are kept in plugin.LocalsKept.
func TakePlugin(ctx context.Context, id string) error {
	err := locked(func() error {
		if _, ok := Load(); !ok {
			return ErrOff
		}
		st := loadState()
		if st.Locals == nil || !slices.ContainsFunc(st.Locals.Say.Edited, func(e EditedPlugin) bool { return e.ID == id }) {
			return errors.New("no newer version of that plugin is waiting")
		}
		if st.Locals.Take == nil {
			st.Locals.Take = map[string]bool{}
		}
		st.Locals.Take[id] = true
		saveState(st)
		return nil
	})
	if err != nil {
		return err
	}
	return SyncNow(ctx)
}
