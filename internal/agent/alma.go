package agent

// Alma (a desktop AI chat app) keeps its providers and settings in the app,
// not in a file magpie can edit: they are reached through its local REST API
// (http://localhost:23001, while Alma runs).
//
//	GET  /api/providers              [{"id","name","type","baseURL","enabled","models":["<id>",…],"availableModels":[{"id","name",…}]},…]
//	POST /api/providers              {"name","type","apiKey","baseURL","enabled"} → the provider
//	PUT  /api/providers/:id          the fields to change
//	PUT  /api/providers/:id/models   {"models":["<id>",…],"availableModels":[{"id","name","capabilityOverrides"}]}:
//	                                 models, kept as given, are the ones Alma offers; a model's
//	                                 capabilityOverrides, when sent, take the place of the ones it had
//	GET  /api/settings, PUT it back  the whole settings; chat.defaultModel is "<providerId>:<model>",
//	                                 imageGen.model the same ("" for Auto), memory.embeddingModel
//	                                 too ("" or none for Alma's own); keys left out keep their value
//	GET  /api/providers/:id/models   {"models":[{"id","name","capabilities"},…]}: every one of
//	                                 availableModels, with its capabilityOverrides laid over; Settings ›
//	                                 Memory's embedding model picker lists those whose capabilities say
//	                                 "embedding": true (or whose id reads as one), and an openai
//	                                 provider with none of them OpenAI's three names in their place
//	                                 (EmbeddingModelSelector.tsx; settings_memory_embed.go natively)
//
// magpie is one provider there, named magpie, of type openai at the
// gateway's /v1, under the id of Alma's own Magpie preset (almaPresetID);
// a Magpie the user set up in Alma first is used in its place, and kept
// when magpie is switched off (almaMade). Choosing one of its models
// makes it Alma's default model,
// and the model magpie draws with Alma's image generation model when Alma
// has none picked (almaSetImage).
// Alma not running is no error: there is nothing to read or keep current.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	syncatomic "sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
)

// almaAPI is where Alma's API answers. Under test it is nothing, so no test
// reaches a real Alma; a test points it at a fake one.
var almaAPI = func() string {
	if testing.Testing() {
		return ""
	}
	return "http://localhost:23001"
}()

// almaClient gives up quickly on a local app that doesn't answer: for a
// look, which the Agents page takes at every poll.
var almaClient = &http.Client{Timeout: 1500 * time.Millisecond, Transport: liveTransport(nil)}

// almaChangeClient waits longer, for a change and what it reads first. Alma
// lists its providers once it has its plugins' models and models.dev's:
// before Alma 0.4.3279, one that had never stored models.dev's catalog and
// couldn't reach it took ten seconds over a list for as long as it was
// trying the download (#6091). An Alma that isn't running turns the
// connection away long before this.
var almaChangeClient = &http.Client{Timeout: 15 * time.Second, Transport: liveTransport(nil)}

// almaSlow is an Alma that took the connection and didn't answer in time:
// it runs, so it is never errAlmaDown.
type almaSlow struct {
	what  string // the method and path asked
	after time.Duration
}

func (e almaSlow) Error() string {
	return fmt.Sprintf("Alma is open but didn't answer within %s (%s) — try again in a moment", e.after, e.what)
}

func (e almaSlow) Unwrap() error { return context.DeadlineExceeded }

// errAlmaDown is Alma not answering.
var errAlmaDown = errors.New("Alma isn't running — open Alma and try again")

// almaSide is one Alma magpie manages: this computer's (almaHere), or one
// in a WSL distro (almaIn), whose API Windows reaches at its own
// localhost too (WSL's localhost forwarding, or mirrored networking's
// shared loopback), as Alma listens on 127.0.0.1 alone.
type almaSide struct {
	id   string            // its agent's id: its stash keys and what magpie applied go under it
	api  func(bool) string // where its API answers (recent allows cached health/port); "" when it doesn't
	down error             // what not answering says
	v1   func() string     // the gateway's /v1 as this Alma reaches it
	key  func() string     // the key its magpie provider is given
	// installed: still there with Alma not answering (almaSet)
	installed func() bool
	// ours: a provider named magpie at base is this magpie's, not the
	// user's own magpie on another machine
	ours func(base string) bool
}

// almaHere is this computer's Alma.
var almaHere = &almaSide{id: "alma", api: almaHereAPI, down: errAlmaDown, v1: gatewayV1,
	key:       func() string { return agentKey("alma") },
	installed: func() bool { return almaInstalled() },
	ours:      func(base string) bool { return !onAnotherMachine(base) }}

// skey is a stash key of this computer's Alma ("alma.takeout") as this
// side's.
func (s *almaSide) skey(k string) string {
	if s.id == "alma" {
		return k
	}
	_, rest, _ := strings.Cut(k, ".")
	return s.id + "." + rest
}

// almaHereAPI is almaAPI, but on Windows not an Alma in a WSL distro
// answering there through WSL's localhost (almaWSLVet): that one is its
// own agent (almaIn), which reaches the gateway at another address, and
// this computer's was wired to it with 127.0.0.1, which a distro under
// NAT doesn't reach Windows at (Oxidane1 on X). When a WSL Alma took
// almaAPI's port first, Windows' own Alma moves to the next free port in
// almaWSLAPIs, where it answers with no uid.
func almaHereAPI(recent bool) string {
	if almaAPI == "" || !almaWSLVet {
		return almaAPI
	}
	if h, ok := almaHealthAt(almaAPI, recent); ok && h.UID != nil {
		for _, base := range almaWSLAPIs() {
			if base == almaAPI {
				continue
			}
			if oh, ook := almaHealthAt(base, recent); ook && oh.UID == nil {
				return base
			}
		}
		return "" // a POSIX Alma: Windows' own has no uid (Alma's /api/health)
	}
	return almaAPI
}

// almaWSLVet is whether an Alma answering at almaAPI may be a WSL
// distro's: on Windows. A test says so.
var almaWSLVet = runtime.GOOS == "windows" && !testing.Testing()

// almaHealth is what Alma's /api/health says of itself (electron/server.ts,
// server-go's internal/health): deviceId is the id kept in its data
// folder's device-id file (Alma 0.4.1427 on; made at the first ask), uid
// its user's on a POSIX system, none on Windows.
type almaHealth struct {
	Status   string `json:"status"`
	DeviceID string `json:"deviceId"`
	UID      *int   `json:"uid"`
}

// almaHealthRead is what each address's /api/health last said, for
// almaReadFor.
var almaHealthRead struct {
	sync.Mutex
	at map[string]time.Time
	h  map[string]almaHealth
	ok map[string]bool
}

// almaHealthAt asks base's /api/health; ok is false when nothing answered
// it as Alma. When recent is false (explicit writes/syncs), a cached result
// is re-checked so a freshly started Alma is reached at once.
func almaHealthAt(base string, recent bool) (almaHealth, bool) {
	if recent {
		almaHealthRead.Lock()
		if at, seen := almaHealthRead.at[base]; seen && time.Since(at) < almaReadFor {
			h, ok := almaHealthRead.h[base], almaHealthRead.ok[base]
			almaHealthRead.Unlock()
			return h, ok
		}
		almaHealthRead.Unlock()
	}
	var h almaHealth
	ok := false
	if resp, err := almaClient.Get(strings.TrimRight(base, "/") + "/api/health"); err == nil {
		ok = resp.StatusCode == http.StatusOK && json.Unmarshal(almaBody(resp), &h) == nil && h.Status != ""
		resp.Body.Close()
	}
	almaHealthRead.Lock()
	if almaHealthRead.at == nil {
		almaHealthRead.at, almaHealthRead.h, almaHealthRead.ok = map[string]time.Time{}, map[string]almaHealth{}, map[string]bool{}
	}
	almaHealthRead.at[base], almaHealthRead.h[base], almaHealthRead.ok[base] = time.Now(), h, ok
	almaHealthRead.Unlock()
	return h, ok
}

// almaApp is Alma's desktop app as its packages install it
// (electron-builder.yml and desktop-native/PACKAGING.md in Alma's repo):
// Alma.app (com.yetone.alma) on a Mac; Alma\Alma.exe under
// %LOCALAPPDATA%\Programs on Windows, or the folder its installer
// registered under the guid electron-builder makes of the appId; on
// Linux /opt/alma (the native deb and rpm) or /opt/Alma (the Electron
// ones), or a desktop entry named Alma for alma:// links (an AppImage's).
var almaApp = desktopApp{id: "com.yetone.alma", names: []string{"Alma.app"},
	win: filepath.Join("Alma", "Alma.exe"), guid: "53efb302-dbc3-52a1-8bb5-041beae96976",
	onLinux: &linuxApp{dirs: []string{"/opt/alma", "/opt/Alma"}, exe: "alma", name: "Alma", scheme: "alma"}}

// almaInstalled reports whether Alma is installed here: its desktop app,
// or on Linux alma-server, Alma without a desktop, on PATH. A var so a
// test can say.
var almaInstalled = func() bool {
	if almaApp.installed() {
		return true
	}
	if almaOS == "darwin" || almaOS == "windows" {
		return false
	}
	_, err := proc.LookPath("alma-server")
	return err == nil
}

// almaTakeOut, in the stash, is magpie's provider left in an Alma that was
// gone when it was turned off (almaSet): Alma uninstalled keeps its data,
// and only Alma itself can change it. It is taken out once Alma answers
// again (Sync), installed again with that data.
const almaTakeOut = "alma.takeout"

// almaProvider is what magpie reads of one of Alma's providers.
type almaProvider struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Type    string           `json:"type"`
	BaseURL string           `json:"baseURL"`
	APIKey  string           `json:"apiKey"`
	Enabled bool             `json:"enabled"`
	Models  almaModelIDs     `json:"models"`
	Known   []map[string]any `json:"availableModels"`
}

// almaModelIDs is a provider's models, the ids Alma offers. Alma keeps
// them as ids or, for some providers, as the models themselves
// ({"id","name","enabled","capabilityOverrides",…}), and reads either as
// its id; so does magpie — one provider listing objects left every one
// of Alma's unread ("cannot unmarshal object into Go struct field
// almaProvider.models of type string"), and Alma showed as not set.
type almaModelIDs []string

func (ids *almaModelIDs) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		*ids = nil
		return nil
	}
	out := almaModelIDs{}
	for _, r := range raw {
		var id string
		if json.Unmarshal(r, &id) != nil {
			var m struct {
				ID any `json:"id"`
			}
			if json.Unmarshal(r, &m) != nil || m.ID == nil {
				continue
			}
			id = fmt.Sprint(m.ID)
		}
		if id != "" {
			out = append(out, id)
		}
	}
	*ids = out
	return nil
}

// almaDo sends one request to this computer's Alma's API and decodes its
// reply into out.
func almaDo(method, path string, body, out any) error { return almaHere.do(method, path, body, out) }

// do sends one request to the side's Alma's API and decodes its reply into
// out.
func (s *almaSide) do(method, path string, body, out any) error {
	return s.ask(method, path, body, out, false)
}

// almaLook is a GET that may be answered with what Alma said a moment ago,
// for showing what Alma is on: its providers run to most of a megabyte and
// take most of a second, and one look at the Agents page asks for them
// several times over. What is changed goes by almaDo's own GETs, never
// by these.
func (s *almaSide) look(path string, out any) error {
	return s.ask("GET", path, nil, out, true)
}

func (s *almaSide) ask(method, path string, body, out any, recent bool) error {
	b, err := s.send(method, path, body, recent)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	return json.Unmarshal(b, out)
}

// almaRead is what Alma last answered each GET with, for almaLook. Any
// change sent to Alma forgets it all.
var almaRead struct {
	sync.Mutex
	at   map[string]time.Time
	body map[string][]byte
	gen  int // changes sent so far: a GET answered across one is not kept
}

// almaReadFor is how long almaLook takes an answer as current. Tests,
// which change their fake Alma behind magpie's back, see every change.
var almaReadFor = func() time.Duration {
	if testing.Testing() {
		return 0
	}
	return 5 * time.Second
}()

func almaSend(method, path string, body any, recent bool) ([]byte, error) {
	return almaHere.send(method, path, body, recent)
}

// send is one request to the side's Alma: s.down when it isn't running,
// almaSlow when it runs and doesn't answer in time. recent is a look: it
// waits less, and may be answered with what Alma said before.
func (s *almaSide) send(method, path string, body any, recent bool) ([]byte, error) {
	api := s.api(recent && method == "GET")
	if api == "" {
		return nil, s.down
	}
	// by the side too: a WSL distro's Alma answers at the same address
	// as Windows' own
	key := s.id + " " + api + path
	almaRead.Lock()
	if method != "GET" {
		for k := range almaRead.at {
			// the settings say nothing of the providers, whose list a
			// slow Alma takes its time over: it stands after a pick
			if path != "/api/settings" || strings.HasSuffix(k, path) {
				delete(almaRead.at, k)
				delete(almaRead.body, k)
			}
		}
		almaRead.gen++
	} else if at, ok := almaRead.at[key]; ok && recent && time.Since(at) < almaReadFor {
		b := almaRead.body[key]
		almaRead.Unlock()
		return b, nil
	}
	gen := almaRead.gen
	var prev []byte // what this GET was last answered with
	if method == "GET" {
		prev = almaRead.body[key]
	}
	almaRead.Unlock()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, strings.TrimRight(api, "/")+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := almaChangeClient
	if recent {
		client = almaClient
	}
	// Whether anything took the connection tells a slow Alma from none:
	// Windows tries a port nobody listens on for about two seconds, longer
	// than a look waits, so that runs out of time too.
	var reached syncatomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { reached.Store(true) }}))
	resp, err := client.Do(req)
	var b []byte
	if err == nil {
		defer resp.Body.Close()
		b, err = readAlmaBody(resp, prev)
	}
	if err != nil {
		if reached.Load() && errors.Is(err, context.DeadlineExceeded) {
			if recent && len(prev) > 0 {
				// Alma is busy: what it said last stands, and is not asked
				// for again at once by the page's other looks
				almaRead.Lock()
				if almaRead.gen == gen && almaRead.at != nil {
					almaRead.at[key] = time.Now()
				}
				almaRead.Unlock()
				return prev, nil
			}
			return nil, almaSlow{method + " " + path, client.Timeout}
		}
		if resp != nil {
			return nil, fmt.Errorf("Alma: %s %s: its answer broke off", method, path)
		}
		return nil, s.down
	}
	if resp.StatusCode/100 != 2 {
		msg := strings.TrimSpace(string(b))
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return nil, fmt.Errorf("Alma: %s %s: %d %s", method, path, resp.StatusCode, msg)
	}
	if method == "GET" && len(bytes.TrimSpace(b)) == 0 {
		// read as no providers, or as settings with nothing in them, it
		// would be written back so
		return nil, fmt.Errorf("Alma: %s %s: an empty answer", method, path)
	}
	if method == "GET" {
		almaRead.Lock()
		if almaRead.gen == gen {
			if almaRead.at == nil {
				almaRead.at, almaRead.body = map[string]time.Time{}, map[string][]byte{}
			}
			almaRead.at[key], almaRead.body[key] = time.Now(), b
		}
		almaRead.Unlock()
	}
	return b, nil
}

func almaBody(resp *http.Response) []byte { return almaBodyAgain(resp, nil) }

func almaBodyAgain(resp *http.Response, prev []byte) []byte {
	b, _ := readAlmaBody(resp, prev)
	return b
}

// readAlmaBody reads up to 16 MB of an answer to a GET Alma last answered
// with prev: while what comes is prev's bytes it is only compared, a chunk
// at a time, and prev itself is the answer. The Agents page asks for
// Alma's providers past almaReadFor at each poll, and each answer, the
// same 227 KB as the last on a live magpie, was read into a buffer of its
// own: 2.6 MB in two minutes, the most any one read allocated. prev is
// shared and only read; where the answer differs from it, it is read into
// a buffer of its own from there.
func readAlmaBody(resp *http.Response, prev []byte) ([]byte, error) {
	r := io.LimitReader(resp.Body, 16<<20)
	if len(prev) == 0 || (resp.ContentLength >= 0 && resp.ContentLength != int64(len(prev))) {
		// Read straight into a buffer of the length Alma says it is.
		if n := resp.ContentLength; n > 0 && n <= 16<<20 {
			b := make([]byte, n)
			got, err := io.ReadFull(r, b)
			return b[:got], err
		}
		return io.ReadAll(r)
	}
	cp := almaChunks.Get().(*[32 << 10]byte)
	defer almaChunks.Put(cp)
	same := 0
	for {
		n, err := r.Read(cp[:])
		if n > 0 && (same+n > len(prev) || !bytes.Equal(cp[:n], prev[same:same+n])) {
			// it differs from here: what came so far, then the rest
			b := make([]byte, 0, max(resp.ContentLength, int64(same+n)))
			buf := bytes.NewBuffer(append(append(b, prev[:same]...), cp[:n]...))
			if err == nil {
				_, err = buf.ReadFrom(r)
			} else if err == io.EOF {
				err = nil
			}
			return buf.Bytes(), err
		}
		same += n
		if err != nil {
			if err == io.EOF {
				err = nil
			}
			if same == len(prev) {
				return prev, err
			}
			return prev[:same:same], err
		}
	}
}

// almaChunks are the buffers almaBodyAgain compares an answer through.
var almaChunks = sync.Pool{New: func() any { return new([32 << 10]byte) }}

// providers lists Alma's providers; seen, as look has them.
func (s *almaSide) providers() ([]almaProvider, error) {
	var ps []almaProvider
	err := s.do("GET", "/api/providers", nil, &ps)
	return ps, err
}

// almaProvidersSeen is almaProviders as almaLook has them, decoded once
// per answer: the answer is kept 5s (almaReadFor), and the Agents page's
// model field, its check and the options each decoded it again, all of
// Alma's providers with their models, 390MB in 37 minutes of a live
// magpie. What it gives is shared, only for reading, and holds each
// provider's id, name, type, baseURL and enabled only: no models and no
// key, which almaProviders reads for a change.
func almaProvidersSeen() ([]almaProvider, error) { return almaHere.providersSeen() }

func (s *almaSide) providersSeen() ([]almaProvider, error) {
	b, err := s.send("GET", "/api/providers", nil, true)
	if err != nil {
		return nil, err
	}
	almaSeen.Lock()
	defer almaSeen.Unlock()
	// the same bytes asked again (past almaReadFor, each poll of the
	// Agents page) are the same providers: 4 MB a minute decoded again on
	// a live magpie with Alma's 227 KB answer
	if len(b) > 0 && len(b) == len(almaSeen.body) && (&b[0] == &almaSeen.body[0] || bytes.Equal(b, almaSeen.body)) {
		return almaSeen.ps, nil
	}
	// only what a look reads: Alma's answer changes every few seconds
	// (its plugin providers' timestamps), and decoding each provider's
	// models and availableModels with it was 37 MB of a live magpie's 452 MB
	// in five minutes, from a 311 KB answer
	var seen []almaSeenProvider
	if len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, &seen); err != nil {
			return nil, err
		}
	}
	ps := make([]almaProvider, len(seen))
	for i, p := range seen {
		ps[i] = almaProvider{ID: p.ID, Name: p.Name, Type: p.Type, BaseURL: p.BaseURL, Enabled: p.Enabled}
	}
	almaSeen.body, almaSeen.ps = b, ps
	return ps, nil
}

// almaSeenProvider is what a look at Alma's providers reads of each
// (almaMagpie, its check): never its models, its key or what it offers.
type almaSeenProvider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	BaseURL string `json:"baseURL"`
	Enabled bool   `json:"enabled"`
}

// almaSeen is the answer almaProvidersSeen decoded last, by its bytes.
var almaSeen struct {
	sync.Mutex
	body []byte
	ps   []almaProvider
}

// almaMagpie is magpie's provider among Alma's: the one named magpie, or
// an OpenAI-shaped one at the gateway. Nil if there is none. One named
// magpie at another machine's address is the user's own, a magpie on a
// server say (Alex on Discord), and never this magpie's.
func almaMagpie(ps []almaProvider) *almaProvider { return almaHere.magpie(ps) }

func (s *almaSide) magpie(ps []almaProvider) *almaProvider {
	for i := range ps {
		if ps[i].Name == magpieID && (ps[i].Type == "openai" || ps[i].Type == "custom") && s.ours(ps[i].BaseURL) {
			return &ps[i]
		}
	}
	for i := range ps {
		if (ps[i].Type == "openai" || ps[i].Type == "custom") && ps[i].BaseURL != "" &&
			(sameHost(ps[i].BaseURL, s.v1()) || chainsToGateway(ps[i].BaseURL, s.v1())) {
			return &ps[i]
		}
	}
	return nil
}

// prefix is what stands before the gateway's address in base, the baseURL
// of magpie's provider in Alma: a local proxy's route
// (billion-context's http://127.0.0.1:8787/bili/), which stays when magpie
// writes the baseURL, after the gateway's port moved too. "" without one.
func (s *almaSide) prefix(base string) string {
	base = strings.TrimSuffix(strings.TrimSpace(base), "/")
	if p, ok := strings.CutSuffix(base, s.v1()); ok && p != "" && loopbackWithPath(strings.TrimSuffix(p, "/")) {
		return p
	}
	return biliToMagpie(base)
}

// almaThrough, in the stash, is the prefix AlmaThrough put magpie's
// provider in Alma behind: what AlmaURL goes by while Alma is closed, and
// whether magpie put it there.
const almaThrough = "alma.through"

// AlmaThrough points magpie's provider in Alma (a, this computer's Alma) at
// the gateway through prefix, an address a local proxy takes the gateway's
// after (billion-context's http://127.0.0.1:8787/bili/), or back at the
// gateway with "". Alma must be running, and on magpie already. A model pick
// and a sync keep the prefix (JohnWangggg on Discord).
func AlmaThrough(a *Agent, prefix string) error {
	if a == nil || a.ID != "alma" || a.through == nil {
		return errors.New("not Alma")
	}
	return a.through(prefix)
}

// AlmaURL is the baseURL of magpie's provider in Alma (a, this computer's
// Alma), "" without one. While Alma is closed, where only Alma can say, it is
// the one AlmaThrough left there: the proxy is then up when Alma opens.
func AlmaURL(a *Agent) string {
	if a == nil || a.ID != "alma" {
		return ""
	}
	return almaHere.url()
}

func (s *almaSide) url() string {
	ps, err := s.providersSeen()
	if err != nil {
		if p := stashShared()[s.skey(almaThrough)]; p != "" {
			return p + s.v1()
		}
		return ""
	}
	if p := s.magpie(ps); p != nil {
		return p.BaseURL
	}
	return ""
}

// through is AlmaThrough on this side.
func (s *almaSide) through(prefix string) error {
	ps, err := s.providers()
	if err != nil {
		return err
	}
	p := s.magpie(ps)
	if prefix != "" && (p == nil || !p.Enabled) {
		return errors.New("connect Alma to magpie first: pick one of magpie's models for it on the Agents page")
	}
	if p != nil && p.BaseURL != prefix+s.v1() {
		if err := s.repoint(p, map[string]any{"baseURL": prefix + s.v1()}); err != nil {
			return err
		}
	}
	if prefix != "" {
		stash(map[string]string{s.skey(almaThrough): prefix})
	} else {
		s.unthrough()
	}
	return nil
}

// unthrough forgets the prefix AlmaThrough left.
func (s *almaSide) unthrough() {
	if stashShared()[s.skey(almaThrough)] != "" {
		forget(s.skey(almaThrough))
	}
}

// repoint sends body, a change with a baseURL in it, to p. Alma empties a
// provider's availableModels when its baseURL changes (updateProvider in its
// electron/server.ts), so magpie's list is put again after it, whatever p
// listed before, with the overrides p had.
func (s *almaSide) repoint(p *almaProvider, body map[string]any) error {
	if err := s.do("PUT", "/api/providers/"+p.ID, body, nil); err != nil {
		return err
	}
	return s.putModels(p)
}

// almaModels is magpie's catalog as Alma is shown it: the ids Alma offers,
// and each one's name and what magpie knows it can do (almaCaps).
func almaModels() (ids []string, known []map[string]any) {
	ids, known = []string{}, []map[string]any{}
	tiers := gateway.TiersFor("alma")
	for _, m := range sharedModels("alma") {
		ids = append(ids, m.ID)
		k := map[string]any{"id": m.ID, "name": m.Name}
		caps := almaCaps(m)
		// every chat model magpie lists takes tools, as its /v1/models
		// says (gateway's toolsTold). Alma looks function calling up on
		// models.dev by the id, finds none for a routing group's name or a
		// plugin's model, and puts the tools in the prompt instead
		// (hermesToolMiddleware): no native tools went out, and DeepSeek
		// answered with its DSML call text, shown raw (ethanchi on
		// Discord). One the user set in Alma is kept (almaUserFirst).
		caps["functionCalling"] = true
		// Alma's composer has a Fast switch on a model with the priority
		// tier, and asks for service_tier "priority" with it on (#11898)
		if ts := tiers[m.ID]; len(ts) > 0 {
			caps["serviceTiers"] = ts
		}
		k["capabilityOverrides"] = caps
		known = append(known, k)
	}
	// the model magpie draws with, which Alma offers for its image
	// generation, said to make images (Settings › Image Generation lists
	// a provider's models that make images, and shows one it doesn't list
	// as unavailable)
	if d := gateway.Drawer(); d != "" {
		if i := slices.Index(ids, d); i >= 0 {
			caps, _ := known[i]["capabilityOverrides"].(map[string]any)
			if caps == nil {
				caps = map[string]any{}
				known[i]["capabilityOverrides"] = caps
			}
			caps["imageOutput"] = true
		} else {
			// named as Alma's list names a chat model (#8645: it was the
			// bare model id whatever Provider in model names said)
			_, name, _ := strings.Cut(d, "/")
			ims := gateway.ImageModelsFor("alma")
			if i := slices.IndexFunc(ims, func(m gateway.ImageModel) bool { return m.ID == d }); i >= 0 {
				name = ims[i].Name
			}
			ids = append(ids, d)
			known = append(known, map[string]any{"id": d, "name": name, "capabilityOverrides": map[string]any{"imageOutput": true}})
		}
	}
	return ids, append(known, almaEmbedders(ids, known)...)
}

// almaEmbedders are the embedding models magpie serves on /v1/embeddings
// (gateway.EmbeddingModelsFor), as Alma's provider lists them: in
// availableModels alone, said to embed, so Settings › Memory offers them
// and no chat picker does. Alma's picker found none on magpie's provider
// and offered OpenAI's three names in their place, which magpie doesn't
// serve (南京最清纯 on Discord). Alma sends the model picked to the
// provider's baseURL + /embeddings, the gateway's. One already listed
// (ids or known) isn't listed twice.
func almaEmbedders(ids []string, known []map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range gateway.EmbeddingModelsFor("alma") {
		if slices.Contains(ids, m.ID) || slices.ContainsFunc(known, func(k map[string]any) bool { return k["id"] == m.ID }) {
			continue
		}
		out = append(out, map[string]any{"id": m.ID, "name": m.Name, "capabilityOverrides": map[string]any{"embedding": true}})
	}
	return out
}

// almaLevels are the reasoning levels of an API's that Alma knows, in its
// order: its own read of a provider's /models keeps these and drops the
// rest (KNOWN_LEVELS in its electron/gateway-model-hints.ts). Alma knows
// persistent too since v0.4.2715, but that is a mode of Codex's own, which
// magpie offers no other agent (provider.AgentEfforts); a user who switches
// it on in Alma keeps it (almaKeeps).
var almaLevels = []string{"low", "medium", "high", "xhigh", "max"}

// almaCaps is what Alma is told of m, as the model's capabilityOverrides.
// Alma works a model's capabilities out from models.dev by its id, and
// magpie's ids (codex/gpt-5.5) aren't models.dev's, so such a model came
// out with no reasoning and Alma offered no thinking for it (#730). A model
// that reasons says so, with those of its levels Alma knows, and its
// window, output limit and images when magpie knows them.
func almaCaps(m catalog.Model) map[string]any {
	caps := map[string]any{}
	if m.Reasoning || len(m.Efforts) > 0 {
		caps["reasoning"] = true
		var levels []string
		for _, l := range almaLevels {
			if slices.Contains(m.Efforts, l) {
				levels = append(levels, l)
			}
		}
		if len(levels) > 0 {
			caps["reasoningLevels"] = levels
		}
	}
	if m.Images {
		caps["vision"] = true
	}
	if m.Context > 0 {
		caps["contextWindow"] = m.Context
	}
	if n := maxTokens(m); n > 0 {
		caps["maxOutputTokens"] = n
	}
	// what a call costs, as magpie's usage pages count it: Alma prices a
	// model by models.dev's id too, so it counted every one of magpie's at
	// $0, "unpriced" (#919). Its pricing is USD per million tokens, as
	// magpie's is, with one cache write price: the 5-minute one.
	if p := m.Price; p != nil {
		pr := map[string]any{"input": p.Input, "output": p.Output}
		if p.CacheRead > 0 {
			pr["cacheRead"] = p.CacheRead
		}
		if p.CacheWrite > 0 {
			pr["cacheWrite"] = p.CacheWrite
		}
		caps["pricing"] = pr
	}
	return caps
}

// almaUserFirst are the overrides whose value a model already has in Alma
// is kept over magpie's: magpie never wrote them before saying so, so one
// there is the user's own (Model Options › Tool Calling, Embedding), and
// magpie only fills it in where it is missing.
var almaUserFirst = []string{"functionCalling", "embedding"}

// almaOnlyOurs are the overrides Alma has no field of the user's for: one a
// model has there is what magpie wrote, and goes when magpie no longer says
// it, a model's Fast once its account lost it.
var almaOnlyOurs = []string{"serviceTiers"}

// almaWrote, in the stash, is what magpie last wrote as each model's
// overrides in Alma, by model id, as JSON. Alma keeps the user's own there
// too (Model Options), and doesn't say whose one is: one that differs from
// what magpie wrote is the user's, and stays (almaKeeps).
const almaWrote = "alma.wrote"

// wrote is almaWrote, read.
func (s *almaSide) wrote() map[string]map[string]any {
	var m map[string]map[string]any
	if v := stashShared()[s.skey(almaWrote)]; v != "" {
		_ = json.Unmarshal([]byte(v), &m)
	}
	return m
}

// noteWrote puts on record what Alma has of magpie's now: known, and for an
// override of the user's that stays, what magpie wrote before it.
func (s *almaSide) noteWrote(p *almaProvider, known []map[string]any, wrote map[string]map[string]any) {
	had := almaHad(p)
	rec := map[string]map[string]any{}
	for _, k := range known {
		id, _ := k["id"].(string)
		mine, _ := k["capabilityOverrides"].(map[string]any)
		r := map[string]any{}
		for key, v := range mine {
			if slices.Contains(almaUserFirst, key) || slices.Contains(almaOnlyOurs, key) {
				continue // neither asks the record
			}
			if w, ok := wrote[id][key]; ok && almaKeeps(key, had[id][key], v, wrote[id]) {
				v = w
			}
			r[key] = v
		}
		if len(r) > 0 {
			rec[id] = r
		}
	}
	b, err := json.Marshal(rec)
	if err != nil || string(b) == stashShared()[s.skey(almaWrote)] {
		return
	}
	stash(map[string]string{s.skey(almaWrote): string(b)})
}

// almaHad is the overrides each model of p has in Alma, by model id.
func almaHad(p *almaProvider) map[string]map[string]any {
	had := map[string]map[string]any{}
	for _, k := range p.Known {
		id, _ := k["id"].(string)
		if o, ok := k["capabilityOverrides"].(map[string]any); ok && id != "" {
			had[id] = o
		}
	}
	return had
}

// almaKeeps reports whether had, the override a model has in Alma under
// key, stays over magpie's own, mine: the user set it. wrote is what magpie
// last wrote for the model. With nothing on record (a magpie before
// almaWrote put its own back at every sync) only levels with persistent in
// them are known to be the user's: no magpie had written that one.
func almaKeeps(key string, had, mine any, wrote map[string]any) bool {
	if had == nil || slices.Contains(almaOnlyOurs, key) || sameJSONValue(had, mine) {
		return false
	}
	if slices.Contains(almaUserFirst, key) {
		return true
	}
	if w, ok := wrote[key]; ok {
		return !sameJSONValue(had, w)
	}
	levels, _ := had.([]any)
	return key == "reasoningLevels" && slices.Contains(levels, any("persistent"))
}

// almaWithOverrides is known with each model's overrides laid over the ones
// it has in Alma: the overrides sent take the place of a model's, so one
// the user set there (almaKeeps), or that magpie says nothing of, is sent
// back as it was, and one of almaOnlyOurs goes when magpie doesn't say it.
func almaWithOverrides(p *almaProvider, known []map[string]any, wrote map[string]map[string]any) []map[string]any {
	had := almaHad(p)
	out := make([]map[string]any, len(known))
	for i, k := range known {
		id, _ := k["id"].(string)
		o := had[id]
		mine, _ := k["capabilityOverrides"].(map[string]any)
		if len(o) == 0 {
			// none of the user's to keep. A model with some gets them back
			// even when magpie has nothing to say of it: after its baseURL
			// changed Alma has none left to keep (repoint)
			out[i] = k
			continue
		}
		merged := map[string]any{}
		for key, v := range o {
			merged[key] = v
		}
		for key, v := range mine {
			if almaKeeps(key, o[key], v, wrote[id]) {
				continue
			}
			merged[key] = v
		}
		for _, key := range almaOnlyOurs {
			if _, said := mine[key]; !said {
				delete(merged, key)
			}
		}
		kk := map[string]any{}
		for key, v := range k {
			kk[key] = v
		}
		kk["capabilityOverrides"] = merged
		out[i] = kk
	}
	return out
}

// almaSameModels reports whether Alma already offers these models, in this
// order, each under its name and with what magpie says of it, or what the
// user set in its place.
func almaSameModels(p *almaProvider, ids []string, known []map[string]any, wrote map[string]map[string]any) bool {
	if !slices.Equal(p.Models, ids) || len(p.Known) != len(known) {
		return false
	}
	for i, k := range known {
		if p.Known[i]["id"] != k["id"] || p.Known[i]["name"] != k["name"] {
			return false
		}
		id, _ := k["id"].(string)
		mine, _ := k["capabilityOverrides"].(map[string]any)
		had, _ := p.Known[i]["capabilityOverrides"].(map[string]any)
		for key, v := range mine {
			if almaKeeps(key, had[key], v, wrote[id]) {
				continue
			}
			if !sameJSONValue(had[key], v) {
				return false
			}
		}
		for _, key := range almaOnlyOurs {
			if _, said := mine[key]; !said && had[key] != nil {
				return false
			}
		}
	}
	return true
}

// sameJSONValue reports whether a and b read the same as JSON: a value
// read back from Alma (float64, []any) against one magpie made (int,
// []string).
func sameJSONValue(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// syncModels puts magpie's catalog into its provider in Alma, if it
// isn't there already.
func (s *almaSide) syncModels(p *almaProvider) error {
	ids, known := almaModels()
	if wrote := s.wrote(); almaSameModels(p, ids, known, wrote) {
		s.noteWrote(p, known, wrote)
		return nil
	}
	return s.putModels(p)
}

// putModels is syncModels without asking whether they are there.
func (s *almaSide) putModels(p *almaProvider) error {
	ids, known := almaModels()
	wrote := s.wrote()
	if err := s.do("PUT", "/api/providers/"+p.ID+"/models", map[string]any{"models": ids, "availableModels": almaWithOverrides(p, known, wrote)}, nil); err != nil {
		return err
	}
	s.noteWrote(p, known, wrote)
	return nil
}

// wire makes sure Alma has magpie's provider, pointed at the gateway,
// turned on and listing the catalog, and returns its id.
func (s *almaSide) wire() (string, error) {
	ps, err := s.providers()
	if err != nil {
		return "", err
	}
	p := s.magpie(ps)
	if p == nil {
		var made almaProvider
		body := map[string]any{"name": magpieID, "type": "openai",
			"apiKey": s.key(), "baseURL": s.v1(), "enabled": true, "icon": almaPresetID}
		// under the id of Alma's own Magpie preset, so Alma's Providers
		// page shows it as that preset, set up, and offers no second one
		// (realLemonawa on X); a provider of that id already there, at
		// another address, is the user's, and keeps it
		if !slices.ContainsFunc(ps, func(o almaProvider) bool { return o.ID == almaPresetID }) {
			body["id"] = almaPresetID
		}
		if err := s.do("POST", "/api/providers", body, &made); err != nil {
			return "", err
		}
		if made.ID == "" {
			// a reply without the provider: look it up
			if ps, err = s.providers(); err != nil {
				return "", err
			}
			if p = s.magpie(ps); p == nil {
				return "", errors.New("Alma didn't keep magpie's provider")
			}
			made = *p
		}
		p = &made
	} else if base := s.prefix(p.BaseURL) + s.v1(); p.BaseURL != base || !p.Enabled {
		if !p.Enabled && !almaMade(p) {
			// a Magpie of the user's own in Alma, turned off: off again
			// when magpie is (almaSet)
			stash(map[string]string{s.skey(almaWasOff): p.ID})
		}
		return p.ID, s.repoint(p, map[string]any{"baseURL": base, "apiKey": s.key(), "enabled": true})
	} else if err := s.keyed(p); err != nil {
		return "", err
	}
	return p.ID, s.syncModels(p)
}

// almaPresetID is the id of Alma's own Magpie provider, its preset on
// the Providers page and in its quick setup: {"id":"magpie","name":"Magpie",
// "type":"custom","apiFormat":"openai-chat","icon":"magpie","apiKey":
// "magpie-alma","baseURL":"http://127.0.0.1:3425/v1"} (provPredefBody in
// Alma's desktop-native/internal/app/settings_providers_detail.go, and
// NewProvidersSettings.tsx). Alma takes a provider of this id as that
// preset set up, and offers it again while none has it.
const almaPresetID = "magpie"

// almaWasOff, in the stash, is the id of the user's own Magpie provider in
// Alma that magpie turned on to use it, for turning it off again.
const almaWasOff = "alma.wasoff"

// almaMade says p is the provider magpie made in Alma: magpie names its
// own magpie, and Alma's preset is Magpie. One the user made, the preset or
// one of their own pointed at the gateway, magpie uses, and never removes.
func almaMade(p *almaProvider) bool { return p.Name == magpieID }

// almaKey is the key magpie's provider in Alma is given. Alma's requests
// carry the AI SDK's User-Agent and nothing of Alma's, so the key is how
// the gateway knows them for Alma's.
func almaKey() string { return almaHere.key() }

// almaKeyed gives magpie's provider the key almaKey in place of one magpie
// gave it before: gateway.Token, from before there was one, or the key
// named for Alma while the gateway's address beyond loopback wants the LAN
// key, or the other way round (#1647); a key Alma gives back some other way
// (encrypted) is left be. The key alone is sent: a baseURL, even the same
// one, would have Alma drop its models.
func (s *almaSide) keyed(p *almaProvider) error {
	if p.APIKey == s.key() || !givenKey(p.APIKey, "alma") {
		return nil
	}
	return s.do("PUT", "/api/providers/"+p.ID, map[string]any{"apiKey": s.key()}, nil)
}

// almaSettings reads Alma's whole settings, every key kept as it is;
// seen, as almaLook has them.
func almaSettings() (map[string]any, error) { return almaHere.settingsOf(false) }

func almaSettingsSeen() (map[string]any, error) { return almaHere.settingsOf(true) }

func (s *almaSide) settingsOf(recent bool) (map[string]any, error) {
	var m map[string]any
	if err := s.ask("GET", "/api/settings", nil, &m, recent); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func almaDefault(s map[string]any) string {
	chat, _ := s["chat"].(map[string]any)
	v, _ := chat["defaultModel"].(string)
	return v
}

// almaDefaultSeen is almaDefault of the settings Alma last answered
// (almaSettingsSeen), the one member read and an answer of the same bytes
// read once: every Drift poll decoded all of Alma's settings into maps
// for it, 2.8 GB in 4.5 hours of a live magpie with Alma on.
func almaDefaultSeen() (string, error) { return almaHere.defaultSeen() }

func (s *almaSide) defaultSeen() (string, error) {
	b, err := s.send("GET", "/api/settings", nil, true)
	if err != nil {
		return "", err
	}
	almaDefaultRead.Lock()
	defer almaDefaultRead.Unlock()
	if r := almaDefaultRead.body; len(b) > 0 && len(b) == len(r) && (&b[0] == &r[0] || bytes.Equal(b, r)) {
		return almaDefaultRead.v, nil
	}
	v, err := almaDefaultOf(b)
	if err != nil {
		return "", err
	}
	almaDefaultRead.body, almaDefaultRead.v = b, v
	return v, nil
}

// almaDefaultRead is the answer almaDefaultSeen last read, and its model.
var almaDefaultRead struct {
	sync.Mutex
	body []byte
	v    string
}

// almaDefaultOf is almaDefault of settings b, as almaSettingsOf would
// decode them: an empty answer is none, one that isn't an object an error.
func almaDefaultOf(b []byte) (string, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		return "", nil
	}
	var s map[string]json.RawMessage
	if err := json.Unmarshal(b, &s); err != nil {
		return "", err
	}
	var chat map[string]json.RawMessage
	if json.Unmarshal(s["chat"], &chat) != nil {
		return "", nil
	}
	var v string
	if json.Unmarshal(chat["defaultModel"], &v) != nil {
		return "", nil
	}
	return v, nil
}

// almaSetDefault sets chat.defaultModel, putting the rest of the settings
// back as they were: Alma takes only the whole object.
func (s *almaSide) setDefault(v string) error {
	m, err := s.settingsOf(false)
	if err != nil {
		return err
	}
	if almaDefault(m) == v {
		return nil
	}
	chat, ok := m["chat"].(map[string]any)
	if !ok {
		chat = map[string]any{}
		m["chat"] = chat
	}
	chat["defaultModel"] = v
	return s.do("PUT", "/api/settings", m, nil)
}

// almaImage is Alma's image generation model, "" for Auto.
func almaImage(s map[string]any) string {
	ig, _ := s["imageGen"].(map[string]any)
	v, _ := ig["model"].(string)
	return v
}

// almaSetImage makes the model magpie draws with Alma's image generation
// model (Sorghum on Discord), on magpie's provider pid, when Alma has one
// of magpie's that magpie no longer offers it (the drawer it was given
// before, almaModels) or, with fill, none picked (Auto): fill is the user
// choosing one of magpie's models for Alma, not Sync, which leaves an Auto
// the user may have gone back to. One the user picked, theirs or magpie's,
// is left as it is. Nothing when magpie draws with none.
func (s *almaSide) setImage(pid string, fill bool) error {
	d := gateway.Drawer()
	if d == "" {
		return nil
	}
	m, err := s.settingsOf(false)
	if err != nil {
		return err
	}
	cur, want := almaImage(m), pid+":"+d
	if cur == want {
		return nil
	}
	if cur == "" && !fill {
		return nil
	}
	if cur != "" {
		ref, ours := strings.CutPrefix(cur, pid+":")
		if !ours {
			return nil
		}
		if ids, _ := almaModels(); slices.Contains(ids, ref) {
			return nil
		}
	}
	return s.putImage(m, want)
}

// almaEmbed is Alma's memory embedding model, "" for Alma's own.
func almaEmbed(s map[string]any) string {
	mem, _ := s["memory"].(map[string]any)
	v, _ := mem["embeddingModel"].(string)
	return v
}

// almaUnsetEmbed puts Alma's memory embedding model back to its own when
// it is one of provider pid's, the rest of the settings as they were.
// "" is how Alma's own picker says its default (saveEmbeddingModel); a
// key left out of the PUT keeps its value there. With the provider gone
// or off, Alma would send the model's id to another provider of its own.
func (s *almaSide) unsetEmbed(pid string) error {
	m, err := s.settingsOf(false)
	if err != nil {
		return err
	}
	if p, _, _ := strings.Cut(almaEmbed(m), ":"); p != pid {
		return nil
	}
	m["memory"].(map[string]any)["embeddingModel"] = ""
	return s.do("PUT", "/api/settings", m, nil)
}

// almaPutImage sets imageGen.model to v, the rest of the settings put
// back as they were.
func (s *almaSide) putImage(m map[string]any, v string) error {
	ig, ok := m["imageGen"].(map[string]any)
	if !ok {
		ig = map[string]any{}
		m["imageGen"] = ig
	}
	ig["model"] = v
	return s.do("PUT", "/api/settings", m, nil)
}

// get is Alma's default model, one of magpie's as magpie/<model>. With
// Alma not running it is what magpie last set there, so that isn't taken
// for something else having changed it.
func (s *almaSide) get() string {
	v, err := s.defaultSeen()
	if err != nil {
		if stashShared()[s.skey(almaTakeOut)] != "" {
			return ""
		}
		return appliedOf(s.id).Fields["model"]
	}
	pid, model, ok := strings.Cut(v, ":")
	if !ok {
		return v
	}
	ps, err := s.providersSeen()
	if err != nil {
		return appliedOf(s.id).Fields["model"]
	}
	if p := s.magpie(ps); p != nil && p.ID == pid {
		return magpieID + "/" + model
	}
	return v
}

func (s *almaSide) set(v string) (err error) {
	defer func() {
		// put on magpie again: nothing is left to take out
		if v != "" && err == nil && stashShared()[s.skey(almaTakeOut)] != "" {
			forget(s.skey(almaTakeOut))
		}
	}()
	if v == "" {
		// back to Alma's own: its default model is its to pick, and
		// magpie's provider comes out
		m, err := s.settingsOf(false)
		if errors.Is(err, s.down) && !s.installed() {
			// Alma uninstalled: nothing of it to change, and opening it
			// to turn magpie off can't be done (aooo_han on X: "得先运行
			// 起来"). Its data, which only it changes, loses magpie's
			// provider if it is installed again (Sync).
			stash(map[string]string{s.skey(almaTakeOut): "1"})
			s.unthrough()
			return nil
		}
		if err != nil {
			return err
		}
		ps, err := s.providers()
		if err != nil {
			return err
		}
		p := s.magpie(ps)
		if p == nil {
			s.unthrough()
			return nil
		}
		if pid, _, _ := strings.Cut(almaDefault(m), ":"); pid == p.ID {
			if err := s.setDefault(""); err != nil {
				return err
			}
		}
		// an image generation model of magpie's goes back to Auto too
		if pid, _, _ := strings.Cut(almaImage(m), ":"); pid == p.ID {
			if m, err = s.settingsOf(false); err != nil {
				return err
			}
			if err := s.putImage(m, ""); err != nil {
				return err
			}
		}
		if !almaMade(p) {
			// the user's own Magpie in Alma (its preset, set up there
			// first): Alma no longer starts on it, and it stays, as it
			// was before magpie used it, with an embedding model on it
			// left as the user picked it while it stays on; off the
			// proxy magpie put it behind, not off one the user did
			if stashShared()[s.skey(almaThrough)] != "" {
				if err := s.through(""); err != nil {
					return err
				}
			}
			if stashShared()[s.skey(almaWasOff)] == p.ID {
				if err := s.unsetEmbed(p.ID); err != nil {
					return err
				}
				if err := s.do("PUT", "/api/providers/"+p.ID, map[string]any{"enabled": false}, nil); err != nil {
					return err
				}
				forget(s.skey(almaWasOff))
			}
			return nil
		}
		// a memory embedding model of magpie's goes back to Alma's own
		if err := s.unsetEmbed(p.ID); err != nil {
			return err
		}
		if err := s.do("DELETE", "/api/providers/"+p.ID, nil, nil); err != nil {
			return err
		}
		s.unthrough()
		return nil
	}
	if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok {
		id, err := s.wire()
		if err != nil {
			return err
		}
		if err := s.setDefault(id + ":" + ref); err != nil {
			return err
		}
		if err := s.setImage(id, true); err != nil {
			return err
		}
		s.reread()
		return nil
	}
	if _, _, ok := strings.Cut(v, ":"); !ok {
		return fmt.Errorf("expected providerId:model or magpie/<model>, got %q", v)
	}
	if err := s.setDefault(v); err != nil {
		return err
	}
	s.reread()
	return nil
}

// reread asks for the settings and the providers again after a change, which
// forgot them, and waits as a change does. Apply looks at both next to
// record the pick, and a look, which waits less, would miss a slow Alma's.
// The change is made either way.
func (s *almaSide) reread() {
	_, _ = s.settingsOf(false)
	if _, err := s.providersSeen(); err != nil {
		_, _ = s.providers()
	}
}

// own lists the models Alma reaches through its other providers.
func (s *almaSide) own() []Option {
	var ms []struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Provider   string `json:"provider"`
		ProviderID string `json:"providerId"`
	}
	if s.look("/api/models", &ms) != nil {
		return nil
	}
	ps, _ := s.providersSeen()
	mine := ""
	if p := s.magpie(ps); p != nil {
		mine = p.ID
	}
	var out []Option
	for _, m := range ms {
		pid, model, _ := strings.Cut(m.ID, ":")
		if m.ProviderID != "" {
			pid = m.ProviderID
		}
		if pid == mine {
			continue
		}
		out = append(out, Option{Value: m.ID, Label: m.Name, Group: m.Provider, Icon: modelIcon("", model)})
	}
	return out
}

// almaDir is where Alma keeps its data, there once Alma was installed and
// opened: ~/Library/Application Support/alma on a Mac, the user config
// folder elsewhere. On Linux alma-server, Alma without a desktop, keeps it
// in ALMA_DATA_DIR, else $XDG_DATA_HOME/alma (~/.local/share/alma), and
// answers on the same port: with only the desktop's folder looked for it
// was never found, so its magpie provider never got Alma's key and its
// requests read as the AI SDK's (Lutra.x on Discord). The desktop's folder
// comes first; "" when neither is there.
func almaDir(goos string) string {
	var dirs []string
	if d, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(d, "alma"))
	}
	if goos != "darwin" && goos != "windows" {
		if d := appdir.Getenv("ALMA_DATA_DIR"); d != "" {
			dirs = append(dirs, d)
		}
		if d := appdir.Getenv("XDG_DATA_HOME"); d != "" {
			dirs = append(dirs, filepath.Join(d, "alma"))
		} else if h, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs, filepath.Join(h, ".local", "share", "alma"))
		}
	}
	for _, d := range dirs {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	if len(dirs) > 0 {
		return dirs[0]
	}
	return ""
}

// almaOS is the system almaDir looks for Alma's data on; a test sets it.
var almaOS = runtime.GOOS

func alma() *Agent {
	dir := almaDir(almaOS)
	a := almaAgent(almaHere, dir, func() bool {
		_, err := os.Stat(dir)
		return dir != "" && err == nil
	})
	a.UA = []string{"alma"}
	a.Path = almaAPI
	a.through = almaHere.through
	return a
}

// almaAgent is the agent of the side's Alma, whose data is in dir; there
// says it has been opened, so there is something to keep current.
func almaAgent(s *almaSide, dir string, there func() bool) *Agent {
	a := &Agent{
		ID: s.id, Name: "Alma", Icon: "alma",
		Dir: dir,
		Unwire: func() error {
			if prefixed(s.get()) {
				return nil
			}
			return s.set("")
		},
		Check: func() string {
			def, err := s.defaultSeen()
			if err != nil {
				return ""
			}
			ps, err := s.providersSeen()
			if err != nil {
				return ""
			}
			p := s.magpie(ps)
			if p == nil {
				return ""
			}
			if pid, _, _ := strings.Cut(def, ":"); pid != p.ID {
				return ""
			}
			if !p.Enabled {
				return noticeProviderOff.say("agent", "Alma")
			}
			return wiringOff("Alma", "providers", func(k string) (string, bool) { return p.BaseURL, p.BaseURL != "" },
				"baseURL", s.v1())
		},
		Sync: func() error {
			if almaAPI == "" || !there() {
				return nil
			}
			ps, err := s.providers()
			if err != nil {
				return nil // not running, or too busy: kept current the next time
			}
			if stashShared()[s.skey(almaTakeOut)] != "" {
				// turned off while Alma was gone, and here again
				if err := s.set(""); err != nil {
					return err
				}
				forget(s.skey(almaTakeOut))
				return nil
			}
			p := s.magpie(ps)
			if p == nil || s.prefix(p.BaseURL) == "" {
				s.unthrough() // taken off the proxy in Alma itself
			}
			if p == nil {
				return nil
			}
			if !almaMade(p) && stashShared()[s.id+disconnectedKey] == "1" {
				// the user's own Magpie in Alma, with magpie switched off
				// for Alma: left as the user keeps it
				return nil
			}
			if err := s.keyed(p); err != nil {
				return err
			}
			if err := s.syncModels(p); err != nil {
				return err
			}
			return s.setImage(p.ID, false)
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: s.get,
			Set: s.set,
			Options: func(map[string]string) []Option {
				return withVia(s.own(), "alma", magpieID+"/")
			},
		}},
	}
	// A provider the user set up in Alma can be used directly as before.
	// Its presence alone joins Alma only after magpie has connected it.
	a.Joined = func() bool {
		if !a.setUp() || stashShared()[s.skey(almaTakeOut)] != "" {
			return false
		}
		ps, err := s.providersSeen()
		if err != nil {
			return false
		}
		p := s.magpie(ps)
		return p != nil && p.Enabled
	}
	return a
}
