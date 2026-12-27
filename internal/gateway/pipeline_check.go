package gateway

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Pipelines magpie serves besides chat, each of which Settings › Models
// can check with one real call (EV_John_Liu on X).
const (
	PipelineImage         = "image"
	PipelineTranscription = "transcription"
	PipelineSpeech        = "speech"
	PipelineSearch        = "search"
)

// Pipelines lists them in the order Settings shows them.
var Pipelines = []string{PipelineImage, PipelineTranscription, PipelineSpeech, PipelineSearch}

// CheckAgent is the agent a check's calls are counted for, so Usage and
// Routing name them apart from an agent's own.
const CheckAgent = "check"

// PipelineCheck is what one check found. Unset is that nothing is set up
// to serve the pipeline, which isn't a failure of anything set up.
type PipelineCheck struct {
	Kind   string `json:"kind"`
	OK     bool   `json:"ok"`
	Unset  bool   `json:"unset,omitempty"`
	Model  string `json:"model,omitempty"`
	Status int    `json:"status,omitempty"`
	Millis int64  `json:"ms"`
	Error  string `json:"error,omitempty"`
	// Searches is the web search check's part per searcher: the provider
	// that searches, and each search API on, each asked once
	// (heyiwei5 on X: a second API was never checked).
	Searches []SearchCheck `json:"searches,omitempty"`
}

// SearchCheck is what one searcher's search found in a check: its name,
// and ok with how long it took, or its error.
type SearchCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Millis int64  `json:"ms"`
	Error  string `json:"error,omitempty"`
}

// FirstServing is the first model of kind's API (catalog.ServesSpeech,
// catalog.ServesTranscription) a provider that is on lists, in the
// Providers order, as provider/model, which the gateway resolves to that
// provider; "" when none does. It is what Settings › Models › Speech's
// Automatic takes (audioModel). A model the user disabled is passed over.
//
// One unticked in its provider's editor (provider.HiddenAPIModels) is
// passed over too, as Images' Automatic passes over a hidden image model,
// and one its vendor no longer serves (autoAudio).
func FirstServing(kind string) string {
	a := autoAudio{day: provider.EndToday()}
	servingEach(kind, a.take)
	return a.pick()
}

// ServingAll is every model of kind's API FirstServing takes from, in its
// order, each once: what Settings › Models › Speech offers.
func ServingAll(kind string) []string {
	var refs []string
	servingEach(kind, func(r string) bool {
		if !slices.Contains(refs, r) {
			refs = append(refs, r)
		}
		return true
	})
	return refs
}

// servingLists counts the lists servingEach went through, every
// provider's models judged again each time (ServingLists).
var servingLists atomic.Int64

// ServingLists is how many times every provider's models were judged for
// an API (servingEach): a test counts what one answer cost with it.
func ServingLists() int64 { return servingLists.Load() }

// servingEach calls fn with each model of kind's API a provider that is
// on lists, in FirstServing's order, until fn says to stop. A speech model
// that needs a voice made for it first is none of them (needsVoiceMade).
func servingEach(kind string, fn func(ref string) bool) {
	servingLists.Add(1)
	off := provider.DisabledModels()
	for _, p := range provider.All() {
		if !p.On() || p.DecideOnly() || p.ServesNone() {
			continue
		}
		var ids []string
		// judged by what the user said of it first (provider.ServesOf)
		for _, id := range p.Models {
			if p.ServesOf(id) == kind {
				ids = append(ids, id)
			}
		}
		// A plugin's own list, of every account it is signed in to, in
		// its order: its audio-only models (WorkBuddy's workbuddy-tts,
		// workbuddy-transcribe) are in no chat list (#7969). A model is
		// judged by what the plugin says it gives, then by its id
		// (provider.PluginServing, #8663), and listed by the user's local
		// id.
		if p.IsPlugin() {
			if pp, ok := provider.PluginOf(p.ID); ok {
				for _, m := range pp.Models {
					if local := p.ListedModelID(m.ID); p.ServesOf(local) == kind {
						ids = append(ids, local)
					}
				}
			}
		}
		for _, m := range catalog.LiveServing(p.ID, kind) {
			ids = append(ids, m.ID)
		}
		for _, m := range provider.KeptListing(p).Available {
			if p.ServesOf(m.ID) == kind {
				ids = append(ids, m.ID)
			}
		}
		for _, m := range p.PlanRetrieval(kind) {
			ids = append(ids, m.ID)
		}
		if kind == catalog.ServesTranscription && !p.ListsOff() && p.TranscribesCodex() {
			ids = append(ids, p.ListedModelID(provider.CodexTranscriber))
		}
		for _, id := range ids {
			if kind == catalog.ServesSpeech && needsVoiceMade(p, id) {
				continue
			}
			if !slices.ContainsFunc(off, func(pat string) bool { return provider.DisabledBy(pat, p.ID, id) }) {
				if !fn(p.ID + "/" + id) {
					return
				}
			}
		}
	}
}

// CheckPipeline makes the smallest real call kind's pipeline serves, as an
// agent would through this gateway: a one-dot drawing, a second of silence
// to transcribe, a word to speak, one web search. It costs the user what
// that call costs, so it is made only when they ask.
func (s *Server) CheckPipeline(ctx context.Context, kind string) PipelineCheck {
	c := PipelineCheck{Kind: kind}
	start := time.Now()
	switch kind {
	case PipelineImage:
		m, ok := drawer()
		if !ok {
			c.Unset, c.Error = true, "No model draws images"
			return c
		}
		c.Model = m
		body := map[string]any{"prompt": "a dot", "n": 1}
		if strings.Contains(m, "gpt-image") {
			body["quality"] = "low"
		}
		b, _ := json.Marshal(body)
		s.checkCall(ctx, &c, "/v1/images/generations", "application/json", b)
	case PipelineTranscription, PipelineSpeech:
		api := catalog.ServesTranscription
		if kind == PipelineSpeech {
			api = catalog.ServesSpeech
		}
		ref, ok := audioModel(api)
		if !ok {
			c.Unset = true
			c.Error = "No provider lists a speech-to-text model"
			if kind == PipelineSpeech {
				c.Error = "No provider lists a text-to-speech model"
			}
			if AudioOff(api) {
				c.Error = "Speech to text is off"
				if kind == PipelineSpeech {
					c.Error = "Text to speech is off"
				}
			} else {
				c.Error = audioNone(api, c.Error)
			}
			return c
		}
		c.Model = ref
		if kind == PipelineSpeech {
			b, _ := json.Marshal(map[string]any{"input": "Hi.", "voice": "alloy"})
			s.checkCall(ctx, &c, "/v1/audio/speech", "application/json", b)
			c.Model = cmp.Or(AudioModel(api), ref) // another when ref turned out retired
			break
		}
		var form bytes.Buffer
		w := multipart.NewWriter(&form)
		f, _ := w.CreateFormFile("file", "silence.wav")
		_, _ = f.Write(silentWAV(time.Second))
		_ = w.Close()
		s.checkCall(ctx, &c, "/v1/audio/transcriptions", w.FormDataContentType(), form.Bytes())
		c.Model = cmp.Or(AudioModel(api), ref)
	case PipelineSearch:
		s.checkSearch(ctx, &c)
		if c.Unset {
			return c
		}
	default:
		c.Error = "no such pipeline: " + kind
		return c
	}
	c.Millis = time.Since(start).Milliseconds()
	return c
}

// checkSearch asks every searcher a search may go to once, together: the
// provider that searches (searcher), unless provider search is off, and
// each search API on, in the order a search asks them. A search itself
// stops at the first that answers, so checking it alone said nothing of
// the rest (heyiwei5 on X). Each is asked by the path a search takes to it
// (searchBy, askSearchAPIKeys), with no other in its place, so a row's ok
// is that searcher's own. c is ok when every one is.
func (s *Server) checkSearch(ctx context.Context, c *PipelineCheck) {
	ctx = netproxy.With(context.WithValue(ctx, searchForKey{}, &CallFor{Agent: CheckAgent}), "")
	ctx = withSearchCount(ctx, 1)
	const query = "magpie"
	if !searchServed() {
		c.Unset, c.Error = true, errSearchOff.Error()
		return
	}
	type one struct {
		name string
		ask  func(context.Context) error
	}
	var ones []one
	for _, a := range provider.SearchAPIs() {
		ones = append(ones, one{a.Name(), func(ctx context.Context) error { return s.checkSearchAPI(ctx, a, query) }})
	}
	if settings.Ref().Searcher != "off" {
		if p, model, ok := searcher(); ok {
			by := one{searcherName(p, model), func(ctx context.Context) error {
				ctx, cancel := sideDeadline(context.WithValue(ctx, searchingKey{}, true), "search", searchTimeout, searchWaitMost)
				defer cancel()
				_, _, err := s.searchBy(ctx, p, model, query, searchEffort(p, model))
				return err
			}}
			if settings.Ref().SearchFirst == settings.SearchFirstAPI {
				ones = append(ones, by)
			} else {
				ones = append([]one{by}, ones...)
			}
		}
	}
	if len(ones) == 0 {
		c.Unset, c.Error = true, errNoSearcher.Error()
		return
	}
	c.Searches = make([]SearchCheck, len(ones))
	var wg sync.WaitGroup
	for i, o := range ones {
		wg.Go(func() {
			start := time.Now()
			err := unbroken("a check of "+o.name, func() error { return o.ask(ctx) })
			r := SearchCheck{Name: o.name, OK: err == nil, Millis: time.Since(start).Milliseconds()}
			if err != nil {
				r.Error = err.Error()
			}
			c.Searches[i] = r
		})
	}
	wg.Wait()
	var bad []string
	for _, r := range c.Searches {
		if !r.OK {
			bad = append(bad, r.Name+": "+r.Error)
		}
	}
	c.OK, c.Error = len(bad) == 0, strings.Join(bad, "; ")
}

// checkSearchAPI asks one search API for query by the path a search takes
// to it, its keys in turn; finding nothing is a failure.
func (s *Server) checkSearchAPI(ctx context.Context, a provider.SearchAPI, query string) error {
	q, err := maskedQuery(ctx, query, nil)
	if err != nil {
		return err
	}
	pages, err := s.askSearchAPIKeys(ctx, a, q)
	if err == nil && len(pages) == 0 {
		err = errFoundNothing
	}
	return err
}

// CheckSearchAPI checks the one search API of vendor, as Settings' row of
// it asks: one real search, through its keys as a search goes. One
// switched off is asked too, so it can be tried before it is turned on;
// one missing its key or address says so without a call.
func (s *Server) CheckSearchAPI(ctx context.Context, vendor string) PipelineCheck {
	c := PipelineCheck{Kind: PipelineSearch}
	all := provider.StoredSearchAPIs()
	i := slices.IndexFunc(all, func(a provider.SearchAPI) bool { return a.Vendor == vendor })
	if i < 0 {
		c.Error = "no such search API: " + vendor
		return c
	}
	a := all[i]
	r := SearchCheck{Name: a.Name()}
	if err := a.Problem(); err != nil {
		r.Error = err.Error()
	} else {
		ctx = netproxy.With(context.WithValue(ctx, searchForKey{}, &CallFor{Agent: CheckAgent}), "")
		start := time.Now()
		err := s.checkSearchAPI(withSearchCount(ctx, 1), a, "magpie")
		r.OK, r.Millis = err == nil, time.Since(start).Milliseconds()
		if err != nil {
			r.Error = err.Error()
		}
	}
	c.Searches = []SearchCheck{r}
	c.OK, c.Millis, c.Error = r.OK, r.Millis, r.Error
	return c
}

// checkCall posts body to the gateway's own route, as CheckAgent, and
// reads the answer into c: ok on a 200 with a body, else the vendor's
// error in its words.
func (s *Server) checkCall(ctx context.Context, c *PipelineCheck, path, ctype string, body []byte) {
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, URL()+path, bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Authorization", "Bearer "+TokenFor(CheckAgent))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	c.Status = rec.Code
	b := rec.Body.Bytes()
	if rec.Code == http.StatusOK && len(b) > 0 {
		c.OK = true
		return
	}
	if rec.Code == http.StatusOK {
		c.Error = "the answer was empty"
		return
	}
	c.Error = provider.APIError(b, http.StatusText(rec.Code))
}

// silentWAV is d of silence as a 16 kHz mono 16-bit WAV file.
func silentWAV(d time.Duration) []byte {
	const rate = 16000
	return pcmWAV(make([]byte, int(d.Seconds()*rate)*2), rate)
}
