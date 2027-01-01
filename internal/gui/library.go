package gui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/libshare"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skillscan"
)

// The problems of the last change to the library stay on the page until the
// next one, so a reload still says what an agent couldn't be given.
var lastProblems struct {
	sync.Mutex
	p []library.Problem
}

type libraryJSON struct {
	*library.View
	Result *library.Result `json:"result,omitempty"`
	Home   string          `json:"home"` // for the page to show paths under it as ~
	// Problems are every one still standing, the page's list of what an
	// agent couldn't be given: not only those a chip can carry
	Problems []library.Problem `json:"problems,omitempty"`
	// SubagentModels are what a subagent's model may be set to: the models
	// and routing groups Codex's lists show, the only agent that takes one
	// (library.Subagent.Model). CodexSubagentModel is the model the
	// gateway puts every Codex subagent on when set on the Agents page,
	// which a subagent's own then gives way to.
	SubagentModels     []subagentModel `json:"subagentModels"`
	CodexSubagentModel string          `json:"codexSubagentModel,omitempty"`
}

// subagentModel is a model a subagent may be set to run on.
type subagentModel struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Note  string `json:"note,omitempty"`
	Group bool   `json:"group,omitempty"`
	// Provider, ProviderName, Icon and Icons place it in the model
	// picker as the Agents page does: under its provider, with its logo
	// (a group's: its providers', stacked)
	Provider string   `json:"provider,omitempty"`
	PName    string   `json:"providerName,omitempty"`
	Icon     string   `json:"icon,omitempty"`
	Icons    []string `json:"icons,omitempty"`
	Context  int      `json:"context,omitempty"`
	// Efforts are the efforts Codex runs it at, when the catalog knows
	Efforts []string `json:"efforts,omitempty"`
}

func subagentModels() []subagentModel {
	out := []subagentModel{}
	set := settings.Shared() // Model IDs as names, read once for the list
	for _, e := range provider.CodexSubagentModels() {
		m := subagentModel{ID: e.ID, Name: e.Shown(&set), Note: e.Provider.Shown(), Group: e.Group != "", Efforts: e.Efforts, Icons: e.Icons, Context: e.Context}
		if e.Provider != nil && !m.Group {
			m.Provider, m.PName, m.Icon = e.Provider.ID, e.Provider.Shown(), e.Provider.Icon
		}
		if a := e.Provider.Account; a != nil && a.User != "" {
			m.Note = e.Provider.AccountShown(a.User)
		}
		if m.Group {
			m.Note = ""
		}
		out = append(out, m)
	}
	return out
}

// codexSubagentEffort refuses an effort the model a Codex subagent runs
// on lacks, its own or the one the Agents page puts Codex's subagents on:
// Codex refuses to start a subagent at one (the Agents page's subagent
// effort is held to the same). With neither, the lead picks the model,
// and any effort goes.
func codexSubagentEffort(s library.Subagent) error {
	if s.Effort == "" || !slices.ContainsFunc(s.Agents, func(a string) bool { return a == "codex" || strings.HasPrefix(a, "codex@") }) {
		return nil
	}
	m := strings.TrimSpace(s.Model)
	if m == "" {
		m = provider.CodexSubagentModel()
	}
	if m == "" {
		return nil
	}
	for _, e := range subagentModels() {
		if e.ID == m && len(e.Efforts) > 0 && !slices.Contains(e.Efforts, strings.ToLower(strings.TrimSpace(s.Effort))) {
			return fmt.Errorf("Codex runs %s at %s, not %s: it would refuse to start this subagent", e.Name, strings.Join(e.Efforts, ", "), s.Effort)
		}
	}
	return nil
}

func libraryView(res *library.Result) (libraryJSON, error) { return libraryRead(res, false) }

// libraryRead is libraryView, or with glance the page but for what takes
// reading the agents' skill folders through (library.Glance), for the
// page to show at once while the rest is read (#541).
func libraryRead(res *library.Result, glance bool) (libraryJSON, error) {
	lastProblems.Lock()
	if res != nil {
		lastProblems.p = res.Standing(lastProblems.p)
	}
	p := lastProblems.p
	lastProblems.Unlock()
	read := library.Read
	if glance {
		read = library.Glance
	}
	v, err := read(p)
	if v != nil {
		libraryPluginIcons(v.Servers)
		if !glance { // the whole page is asked for right after one
			askServerIcons(v)
		}
	}
	home, _ := os.UserHomeDir()
	return libraryJSON{View: v, Result: res, Home: home, Problems: p,
		SubagentModels: subagentModels(), CodexSubagentModel: provider.CodexSubagentModel()}, err
}

// askServerIcons has the MCP servers' websites asked for the icons they
// lack, behind the answer, which says whether any is; tests stand in for it.
var askServerIcons = (*library.View).AskIcons

func libraryPluginIcons(servers []library.ServerView) {
	for i := range servers {
		s := &servers[i]
		if s.Plugin != "" && s.Icon == "" {
			s.Icon = provider.PluginOwnIcon(plugin.InstalledIcon(s.Plugin))
		}
	}
}

// instructionsJSON answers a change to the instructions: what the page's
// Instructions tab shows, without reading the rest of the library again.
// That read goes through every agent's skill folders, which on Windows made
// each instruction made, saved or removed take up to a minute (#1624).
type instructionsJSON struct {
	Part         string                    `json:"part"` // "instructions": the page keeps the rest it has
	Instructions *library.InstructionsView `json:"instructions"`
	Result       *library.Result           `json:"result,omitempty"`
	Problems     []library.Problem         `json:"problems,omitempty"`
}

// mcpJSON answers a change to the MCP servers alone
// (library.Result.MCPOnly): the part of the page it can change
// (library.ReadMCP), the page keeping the rest it has. Reading the whole
// page again went through every agent's skill folders as well, seconds of
// each Save on Windows (zysicyj on X).
type mcpJSON struct {
	Part     string            `json:"part"` // "mcp"
	MCP      *library.View     `json:"mcp"`
	Result   *library.Result   `json:"result,omitempty"`
	Problems []library.Problem `json:"problems"`
}

func mcpView(res *library.Result) (mcpJSON, error) {
	lastProblems.Lock()
	lastProblems.p = res.Standing(lastProblems.p)
	p := lastProblems.p
	lastProblems.Unlock()
	v, err := library.ReadMCP(p)
	if v != nil {
		libraryPluginIcons(v.Servers)
		askServerIcons(v)
	}
	return mcpJSON{Part: "mcp", MCP: v, Result: res, Problems: p}, err
}

func instructionsView(res *library.Result) (instructionsJSON, error) {
	return instructionsViewOf(res, library.ReadInstructions)
}

// instructionsViewOf is instructionsView of what read tells: the page's
// own, or the management API's.
func instructionsViewOf(res *library.Result, read func() (*library.InstructionsView, error)) (instructionsJSON, error) {
	lastProblems.Lock()
	// an instruction change wrote only the instructions: the problems the
	// last change had with servers and skills still stand
	p := []library.Problem{}
	for _, x := range lastProblems.p {
		if x.What != "instructions" {
			p = append(p, x)
		}
	}
	if res != nil {
		p = append(p, res.Problems...)
	}
	lastProblems.p = p
	lastProblems.Unlock()
	iv, err := read()
	return instructionsJSON{Part: "instructions", Instructions: iv, Result: res, Problems: p}, err
}

// marketJSON is a market's list, and why it may be short: a search that
// couldn't reach the registry still shows what magpie has of its own.
type marketJSON struct {
	Items any    `json:"items"`
	Error string `json:"error,omitempty"`
	// Custom is a server to add by hand, for a search that is an address
	// nothing listed is at
	Custom *library.Custom `json:"custom,omitempty"`
	// Direct is the Pi package a search names outright (an npm name, npm:,
	// a git address), to install as named when nothing listed is it
	Direct *library.PiMarketPackage `json:"direct,omitempty"`
	// Failed is the source the search couldn't reach, and Cause why; the
	// items are then what the others found (#1589)
	Failed string `json:"failed,omitempty"`
	Cause  string `json:"cause,omitempty"`
}

func marketOf(items any, err error) marketJSON {
	m := marketJSON{Items: items, Error: errText(err)}
	if se := (*library.SearchError)(nil); errors.As(err, &se) {
		m.Failed, m.Cause = se.Source, se.Err.Error()
	}
	return m
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// revealable is every path the Library page shows: the only ones it may
// ask to be shown in the file manager.
func revealable(v *library.View) []string {
	out := []string{v.Dir, v.Backups}
	for _, a := range v.Agents {
		out = append(out, a.Instructions, a.MCP, a.Skills)
	}
	for _, s := range v.Skills {
		out = append(out, library.SkillPath(s.Name))
		if s.Kind == "folder" {
			out = append(out, s.Source)
		}
	}
	for _, s := range v.FoundSkills {
		out = append(out, s.Path, s.Link, s.Shared)
	}
	// an agent's own by a library skill's name, and where it links to
	for _, s := range v.SameNameSkills {
		out = append(out, s.Path, s.Link, s.LibPath)
	}
	for _, h := range v.FoundHooks {
		out = append(out, h.File)
	}
	for _, s := range v.Subagents {
		// the file it is kept in, to edit it in
		if s.Path != "" {
			out = append(out, s.Path)
		}
	}
	for _, r := range v.Rules {
		for _, f := range r.Files {
			out = append(out, f)
		}
	}
	for _, p := range v.Projects {
		out = append(out, p.Dir)
		for _, e := range p.Placed {
			out = append(out, filepath.Join(p.Dir, filepath.FromSlash(e)))
		}
		for f := range p.Wrote {
			out = append(out, filepath.Join(p.Dir, filepath.FromSlash(f)))
		}
	}
	return out
}

func libraryRoutes(mux *http.ServeMux, w Windows) {
	libShareRoutes(mux)
	libraryUnusedRoutes(mux)
	librarySkillUseRoutes(mux)
	browserRoutes(mux, w)
	memoryRoutes(mux)
	memoryDistillRoutes(mux)
	memoryClaudeMemRoutes(mux)
	memorySemanticRoutes(mux)
	mux.HandleFunc("GET /api/library", func(rw http.ResponseWriter, r *http.Request) {
		v, err := libraryRead(nil, r.URL.Query().Get("glance") == "1")
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// what saving the page's instructions would write into an agent's
	// file and beside it, its texts not saved yet included; written
	// nowhere (instr_pack.go)
	mux.HandleFunc("POST /api/library/instr-preview", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent    string                        `json:"agent"`
			Texts    map[string]*string            `json:"texts"`
			SubTexts map[string]map[string]*string `json:"subTexts"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.PreviewInstructions(in.Agent, in.Texts, in.SubTexts)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("GET /api/library/skill", func(rw http.ResponseWriter, r *http.Request) {
		f, err := library.ReadSkillFile(r.URL.Query().Get("name"), r.URL.Query().Get("file"))
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, f)
	})
	// the skill check (library.ScanSkill): every library skill's summary,
	// or one skill's findings by its name. Read on this computer only.
	mux.HandleFunc("GET /api/library/check/skills", func(rw http.ResponseWriter, r *http.Request) {
		if name := r.URL.Query().Get("name"); name != "" {
			rep, err := library.ScanSkill(name)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, rep)
			return
		}
		m, err := library.ScanSkills()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, m)
	})
	// a market skill's check before it is added: its files are fetched
	// as adding it would, and kept for the add
	mux.HandleFunc("POST /api/library/check/market", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Source, ID, Job string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		ctx, done := library.WithDownload(r.Context(), in.Job)
		defer done()
		rep, err := library.ScanMarketSkillCtx(ctx, in.Source, in.ID)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, rep)
	})
	// the MCP server check (library.ScanServer): every library server's
	// summary, or one server's findings by its name. Its settings, and the
	// code it runs where it is on this computer; nothing is fetched.
	mux.HandleFunc("GET /api/library/check/servers", func(rw http.ResponseWriter, r *http.Request) {
		if name := r.URL.Query().Get("name"); name != "" {
			rep, err := library.ScanServer(name)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, rep)
			return
		}
		m, err := library.ScanServers()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, m)
	})
	// the plugin check (library.ScanPlugin): every library Claude Code
	// plugin's summary, or one's findings by its name. Its files as
	// installed here; nothing is fetched (gandli on X).
	mux.HandleFunc("GET /api/library/check/plugins", func(rw http.ResponseWriter, r *http.Request) {
		if name := r.URL.Query().Get("name"); name != "" {
			rep, err := library.ScanPlugin(name)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, rep)
			return
		}
		m, err := library.ScanPlugins()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, m)
	})
	// the check of the prompts handed to agents as text
	// (library.ScanSubagent, ScanCommand): every library subagent's or
	// slash command's summary, or one's findings by its name (gandli on X)
	checkOf := func(one func(string) (*skillscan.Report, error), all func() (map[string]library.ScanSummary, error)) http.HandlerFunc {
		return func(rw http.ResponseWriter, r *http.Request) {
			if name := r.URL.Query().Get("name"); name != "" {
				rep, err := one(name)
				if err != nil {
					fail(rw, err)
					return
				}
				writeJSON(rw, rep)
				return
			}
			m, err := all()
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, m)
		}
	}
	mux.HandleFunc("GET /api/library/check/subagents", checkOf(library.ScanSubagent, library.ScanSubagents))
	mux.HandleFunc("GET /api/library/check/commands", checkOf(library.ScanCommand, library.ScanCommands))
	// the skill check of the skills outside the library: the agents' own
	// and a project's, by the key their rows have (Hexguu on X)
	mux.HandleFunc("GET /api/library/check/found-skills", checkOf(library.ScanFoundSkill, library.ScanFoundSkills))
	// and of the MCP servers the agents have that the library doesn't
	mux.HandleFunc("GET /api/library/check/found-servers", checkOf(library.ScanFoundServer, library.ScanFoundServers))
	mux.HandleFunc("GET /api/library/check/found-plugins", checkOf(library.ScanFoundPlugin, library.ScanFoundPlugins))
	// a market server's check before it is added, filled in as adding it
	// would: its package is read only where a runner keeps it already
	mux.HandleFunc("POST /api/library/check/market-server", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     string
			Values map[string]string
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		rep, err := library.ScanMarketServer(in.ID, in.Values)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, rep)
	})
	// the market: what it offers for a search, and each skill's description
	// once asked for, which skills.sh gives one at a time
	mux.HandleFunc("GET /api/library/market/servers", func(rw http.ResponseWriter, r *http.Request) {
		list, err := library.MarketServers(r.URL.Query().Get("q"))
		for i := range list {
			// magpie's own that can't answer yet says why on its row
			list[i].Unready = gateway.OwnUnready(list[i].ID)
		}
		m := marketOf(list, err)
		m.Custom = library.CustomAt(r.URL.Query().Get("q"), list)
		writeJSON(rw, m)
	})
	mux.HandleFunc("GET /api/library/market/skills", func(rw http.ResponseWriter, r *http.Request) {
		list, err := library.MarketSkills(r.URL.Query().Get("q"))
		writeJSON(rw, marketOf(list, err))
	})
	// apart from the list above: GitHub is slow or out of reach for some, and
	// the page waits for it only briefly once skills.sh has answered
	mux.HandleFunc("GET /api/library/market/skill-repos", func(rw http.ResponseWriter, r *http.Request) {
		list, err := library.SkillRepos(r.URL.Query().Get("q"))
		writeJSON(rw, marketOf(list, err))
	})
	mux.HandleFunc("GET /api/library/market/pi", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		list, err := library.MarketPiPackages(q)
		m := marketOf(list, err)
		m.Direct = library.PiDirectAt(q, list)
		writeJSON(rw, m)
	})
	mux.HandleFunc("GET /api/library/market/claude", func(rw http.ResponseWriter, r *http.Request) {
		list, err := library.MarketClaudePlugins(r.URL.Query().Get("q"))
		writeJSON(rw, marketOf(list, err))
	})
	mux.HandleFunc("POST /api/library/market/about", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ IDs []string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if len(in.IDs) > 60 {
			in.IDs = in.IDs[:60]
		}
		writeJSON(rw, library.SkillsAbout(in.IDs))
	})
	// the descriptions a page shows, in its language: "" for each that
	// isn't translated yet (library.TranslateAbouts)
	mux.HandleFunc("POST /api/library/market/translate", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Lang  string
			Items []library.TranslateItem
			// Installed: they are the installed skills' (skillAbouts)
			Installed bool
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<20)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Installed {
			writeJSON(rw, skillAbouts(r.Context(), in.Lang, in.Items))
			return
		}
		if translateOff() {
			// turned off in Settings: shown as written
			writeJSON(rw, map[string]any{"texts": make([]string, len(in.Items))})
			return
		}
		if translateAsks() {
			// not asked yet: shown as written, and the page asks whether
			// to translate them with the model it would be (none, or every
			// one already in the page's language: nothing to ask)
			out := map[string]any{"texts": make([]string, len(in.Items)), "unanswered": true}
			if slices.ContainsFunc(in.Items, func(it library.TranslateItem) bool { return library.NeedsTranslation(in.Lang, it.Text) }) {
				if m, _ := translateAuto(); m != "" {
					out["ask"] = map[string]string{"model": m}
				}
			}
			writeJSON(rw, out)
			return
		}
		writeJSON(rw, map[string]any{"texts": library.TranslateAbouts(r.Context(), in.Lang, in.Items)})
	})
	mux.HandleFunc("GET /api/library/icon", func(rw http.ResponseWriter, r *http.Request) {
		b, ct, err := library.Icon(r.URL.Query().Get("u"))
		if err != nil {
			http.Error(rw, err.Error(), http.StatusNotFound)
			return
		}
		rw.Header().Set("Content-Type", ct)
		rw.Header().Set("Cache-Control", "max-age=604800")
		rw.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'") // an SVG opened on its own runs nothing
		rw.Write(b)
	})
	// a server's own icon, picked in the window's file picker
	// (library/server_icon.go); with no data the server goes back to the
	// icon found for it
	mux.HandleFunc("POST /api/library/mcp-icon", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Data string }
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 2*library.MaxServerIcon)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		b, err := base64.StdEncoding.DecodeString(in.Data)
		if err != nil {
			fail(rw, err)
			return
		}
		res, err := library.SetServerIcon(in.Name, b)
		if err != nil {
			fail(rw, err)
			return
		}
		if res.MCPOnly() {
			v, err := mcpView(res)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, v)
			return
		}
		v, err := libraryView(res)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("GET /api/library/mcp-icon/{name}", func(rw http.ResponseWriter, r *http.Request) {
		f, ctype := library.ServerIconFile(r.PathValue("name"))
		if f == "" {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", ctype)
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		// an SVG is only ever drawn as an image, never run
		rw.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		// named after its content: a new picture is a new name
		rw.Header().Set("Cache-Control", "max-age=31536000, immutable")
		http.ServeFile(rw, r, f)
	})
	// what differs between the library's skill and an agent's own copy of
	// it, at the path the page lists it by (#9872, skill_ownway.go)
	mux.HandleFunc("POST /api/library/skills/diff", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Path string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		d, err := library.SkillCopyDiff(in.Name, in.Path)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, d)
	})
	mux.HandleFunc("POST /api/library/skills/probe", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Source, Job string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		ctx, done := library.WithDownload(r.Context(), in.Job)
		defer done()
		p, err := library.ProbeSkillsCtx(ctx, in.Source)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, p)
	})
	// how far a skill's download has come, by the job the page named
	// when it asked for the install (download.go); 204 once it is over
	mux.HandleFunc("GET /api/library/download", func(rw http.ResponseWriter, r *http.Request) {
		st, ok := library.Download(r.URL.Query().Get("job"))
		if !ok {
			rw.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(rw, st)
	})
	// a skill's download stopped by the reader: nothing of it is kept
	mux.HandleFunc("POST /api/library/download/cancel", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Job string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		library.CancelDownload(in.Job)
		rw.WriteHeader(http.StatusNoContent)
	})
	// the Claude Code plugins at an address: a folder, a repository, a
	// marketplace.json (plugin.go); nothing is written
	mux.HandleFunc("POST /api/library/plugins/probe", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Source string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		p, err := library.ProbePlugins(in.Source)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, p)
	})
	// the subagents at an address: a repository, a folder in one, a file,
	// a folder here (subagent_import.go); nothing is written
	mux.HandleFunc("POST /api/library/subagents/probe", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Source string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		p, err := library.ProbeSubagents(in.Source)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, p)
	})
	// the slash commands the agents here have of their own
	// (command_import.go); nothing is written
	mux.HandleFunc("POST /api/library/commands/probe", func(rw http.ResponseWriter, r *http.Request) {
		p, err := library.ProbeCommands()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, p)
	})
	// which skills GitHub has changed: the page as it is, each skill from
	// there carrying what the check found of it. With Update by themselves
	// on, the ones changed there are updated too, and the result says so
	// (skill_autoupdate.go)
	mux.HandleFunc("POST /api/library/skills/check", func(rw http.ResponseWriter, r *http.Request) {
		_, up, err := library.CheckSkillsUpdating()
		if err != nil {
			fail(rw, err)
			return
		}
		v, err := libraryView(up)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// which Claude plugins changed at their sources: the page as it is,
	// each plugin with a source carrying what the check found of it
	// (plugin_check.go)
	mux.HandleFunc("POST /api/library/plugins/check", func(rw http.ResponseWriter, r *http.Request) {
		if _, err := library.CheckPlugins(); err != nil {
			fail(rw, err)
			return
		}
		v, err := libraryView(nil)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// Group again: the skills traced to their repositories once more, the
	// page as it is then with how many joined a group
	mux.HandleFunc("POST /api/library/skills/regroup", func(rw http.ResponseWriter, r *http.Request) {
		n, err := library.RegroupSkills()
		if err != nil {
			fail(rw, err)
			return
		}
		v, err := libraryView(nil)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, struct {
			libraryJSON
			Regrouped int `json:"regrouped"`
		}{v, n})
	})
	// Pi's extensions and packages, for each Pi here (this computer's and
	// each WSL distro's): switched on or off as Pi itself does it, and
	// copied from one Pi to another
	mux.HandleFunc("GET /api/library/pi", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, library.ReadPiExtensions())
	})
	// What the agents' own plugins (Codex's marketplaces) and packages (Pi's)
	// declare, read and never written (#7244). Asked for when the Library
	// is opened, not part of the polled /api/library.
	mux.HandleFunc("GET /api/library/native", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, library.ReadNative())
	})
	// A plugin's release pin and its repository's newer stable tags
	// (#7549), asked for when its detail opens: git ls-remote, not polled.
	mux.HandleFunc("GET /api/library/plugin-tags", func(rw http.ResponseWriter, r *http.Request) {
		v, err := library.PluginTags(r.URL.Query().Get("name"))
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/pi", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Pi, Ext, Pkg string
			On           bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var v *library.PiExtensions
		var err error
		switch {
		case in.Ext != "" && in.Pkg == "":
			v, err = library.SetPiExtension(in.Pi, in.Ext, in.On)
		case in.Pkg != "" && in.Ext == "":
			v, err = library.SetPiPackage(in.Pi, in.Pkg, in.On)
		default:
			err = errors.New("name one extension or one package")
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/pi/copy", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ From, To, Ext, Pkg string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.CopyPi(in.From, in.To, in.Ext, in.Pkg)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// a package from Pi's market installed into a Pi, or one of a Pi's
	// packages removed, by Pi's own install and remove
	mux.HandleFunc("POST /api/library/pi/install", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Pi, Source string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.InstallPiPackage(in.Pi, in.Source)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/pi/remove", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Pi, Source string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.RemovePiPackage(in.Pi, in.Source)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// omp's plugins, for omp and each of its profiles: switched on or off
	// as `omp plugin enable|disable` does, installed and uninstalled by
	// omp's own command
	mux.HandleFunc("GET /api/library/omp", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, library.ReadOmpPlugins())
	})
	mux.HandleFunc("POST /api/library/omp", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Omp, ID string
			On      bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.SetOmpPlugin(in.Omp, in.ID, in.On)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/omp/install", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Omp, Source string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.InstallOmpPlugin(in.Omp, in.Source)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/omp/remove", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Omp, ID string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.RemoveOmpPlugin(in.Omp, in.ID)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// RTK:which agents have its hook, switching one on or off, and
	// installing rtk when the page is asked to
	mux.HandleFunc("GET /api/library/rtk", func(rw http.ResponseWriter, r *http.Request) {
		v := library.ReadRTK()
		// its latest release, and what the package manager it was installed
		// with has of that release, when GitHub answers in time: the page is
		// drawn without them otherwise, and has them next time
		if v.Path != "" {
			checked := make(chan *library.RTKView, 1)
			go func() { c := *v; c.CheckLatest(); checked <- &c }()
			select {
			case v = <-checked:
			case <-time.After(3 * time.Second):
			}
			// what the package manager has is asked after the answer goes out:
			// `winget show` refreshes its sources and takes seconds, which is
			// longer than the wait above, so asking it there held the whole tab
			// for a tag that then never arrived (#1025). It is one read of the
			// tab away, and the answer is kept for hours either way.
			go library.CheckChannel(v)
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/rtk", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent string
			On    bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.SetRTK(in.Agent, in.On)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/rtk/upgrade", func(rw http.ResponseWriter, r *http.Request) {
		v, err := library.UpgradeRTK()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// rtk put on the PATH the agents get, when magpie found it off it
	mux.HandleFunc("POST /api/library/rtk/path", func(rw http.ResponseWriter, r *http.Request) {
		v, err := library.PathRTK()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// distro: in that WSL distro, by rtk's own Linux installer run there
	mux.HandleFunc("POST /api/library/rtk/install", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Distro string }
		// {} or no body: this computer; a body that can't be read, nowhere
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			http.Error(rw, "bad body", http.StatusBadRequest)
			return
		}
		var v *library.RTKView
		var err error
		if in.Distro != "" {
			v, err = library.InstallRTKIn(in.Distro)
		} else {
			v, err = library.InstallRTK()
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// context-mode: which agents have it, and switching one on or off with
	// that agent's own install and uninstall
	mux.HandleFunc("GET /api/library/ctxmode", func(rw http.ResponseWriter, r *http.Request) {
		v := library.ReadCtxMode()
		// npm's latest context-mode, as billion-context's below: drawn
		// without it when the registry doesn't answer in time
		checked := make(chan *library.CtxModeView, 1)
		go func() { c := *v; c.CheckLatest(); checked <- &c }()
		select {
		case v = <-checked:
		case <-time.After(3 * time.Second):
		}
		writeJSON(rw, v)
	})
	// updating context-mode for one agent that has it, with that agent's
	// own update command
	mux.HandleFunc("POST /api/library/ctxmode/update", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Agent string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.UpdateCtxMode(in.Agent)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/ctxmode", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent string
			On    bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.SetCtxMode(in.Agent, in.On)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// billion-context: which agents have its plugin, switching one on or
	// off, and installing bili when the page is asked to
	mux.HandleFunc("GET /api/library/bili", func(rw http.ResponseWriter, r *http.Request) {
		v := library.ReadBili()
		// npm's latest, when the registry answers in time: the page is
		// drawn without it otherwise, and has it next time (it is kept
		// for hours either way)
		if v.Path != "" {
			checked := make(chan *library.BiliView, 1)
			go func() { c := *v; c.CheckLatest(); checked <- &c }()
			select {
			case v = <-checked:
			case <-time.After(3 * time.Second):
			}
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/bili/update", func(rw http.ResponseWriter, r *http.Request) {
		v, err := library.UpdateBili()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/bili", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent string
			On    bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.SetBili(in.Agent, in.On)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// billion-context.json's settings the tab changes, with the models
	// magpie can give its summaries; a change is written and every
	// running billion-context asked to reload it
	mux.HandleFunc("GET /api/library/bili/settings", func(rw http.ResponseWriter, r *http.Request) {
		v, err := library.ReadBiliSettings()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, biliSettingsView{v, servedModels()})
	})
	mux.HandleFunc("POST /api/library/bili/settings", func(rw http.ResponseWriter, r *http.Request) {
		var c library.BiliChange
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			fail(rw, err)
			return
		}
		v, err := library.SetBiliSettings(c)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, biliSettingsView{v, servedModels()})
	})
	// distro: in that WSL distro, by billion-context's npm install run there
	mux.HandleFunc("POST /api/library/bili/install", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Distro string }
		// {} or no body: this computer; a body that can't be read, nowhere
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			http.Error(rw, "bad body", http.StatusBadRequest)
			return
		}
		var v *library.BiliView
		var err error
		if in.Distro != "" {
			v, err = library.InstallBiliIn(in.Distro)
		} else {
			v, err = library.InstallBili()
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// a project's folder, from the system's picker; "" when it's cancelled
	mux.HandleFunc("POST /api/library/projects/choose", func(rw http.ResponseWriter, r *http.Request) {
		dir, err := w.ChooseFolder("Choose a project")
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]string{"dir": dir})
	})
	mux.HandleFunc("POST /api/library/reveal", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Path string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Path == "" {
			http.Error(rw, "no path", http.StatusBadRequest)
			return
		}
		v, err := library.Read(nil)
		if err != nil {
			fail(rw, err)
			return
		}
		if !slices.Contains(revealable(v), in.Path) {
			http.Error(rw, "not a path the library shows", http.StatusForbidden)
			return
		}
		// a file is shown in its folder; one not written yet, the folder it will be in
		p := in.Path
		for {
			fi, err := os.Stat(p)
			if err == nil && fi.IsDir() {
				break
			}
			up := filepath.Dir(p)
			if up == p {
				break
			}
			p = up
		}
		if err := w.OpenFolder(p); err != nil {
			fail(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	// magpie signs in to a remote server once, for every agent given it (#615)
	mux.HandleFunc("POST /api/library/mcp-signin", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Name  string
			Add   bool // as another account of the server, called Label
			Label string
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == "" {
			http.Error(rw, "no server", http.StatusBadRequest)
			return
		}
		var st mcpauth.State
		var err error
		if in.Add {
			st, err = library.SignInServerAccount(r.Context(), in.Name, in.Label)
		} else {
			st, err = library.SignInServer(r.Context(), in.Name)
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, openMCPSignIn(w, st))
	})
	mux.HandleFunc("GET /api/library/mcp-signin/{id}", func(rw http.ResponseWriter, r *http.Request) {
		st, ok := mcpauth.Progress(r.PathValue("id"))
		if !ok {
			http.NotFound(rw, r)
			return
		}
		writeJSON(rw, st)
	})
	mux.HandleFunc("POST /api/library/mcp-signin/{id}/cancel", func(rw http.ResponseWriter, r *http.Request) {
		mcpauth.Cancel(r.PathValue("id"))
		rw.WriteHeader(http.StatusNoContent)
	})
	// a browser that couldn't reach magpie's callback (magpie on a server or
	// in Docker) finishes the sign-in by pasting the address it ended on (@OoopsHh on X)
	mux.HandleFunc("POST /api/library/mcp-signin/{id}/callback", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ URL string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.URL == "" {
			http.Error(rw, "no address", http.StatusBadRequest)
			return
		}
		if err := mcpauth.Submit(r.PathValue("id"), in.URL); err != nil {
			fail(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	// a server's accounts (Elorynth on X): Kind "signin" is magpie's OAuth
	// sign-ins to it, "header" the sets of headers it is asked with; ID "" in
	// a use is the server's own headers
	mux.HandleFunc("POST /api/library/mcp-account", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Name, Kind, Op, ID, Label string
			Headers                   map[string]string
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == "" {
			http.Error(rw, "no server", http.StatusBadRequest)
			return
		}
		var err error
		switch in.Kind + "/" + in.Op {
		case "signin/use":
			err = library.UseSignIn(in.Name, in.ID)
		case "signin/remove":
			err = library.RemoveSignIn(in.Name, in.ID)
		case "header/add":
			_, err = library.AddServerAccount(in.Name, in.Label, in.Headers)
		case "header/use":
			_, err = library.UseServerAccount(in.Name, in.ID)
		case "header/remove":
			_, err = library.RemoveServerAccount(in.Name, in.ID)
		default:
			http.Error(rw, "not an account call", http.StatusBadRequest)
			return
		}
		if err != nil {
			fail(rw, err)
			return
		}
		v, err := libraryView(nil)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/library/mcp-signout", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == "" {
			http.Error(rw, "no server", http.StatusBadRequest)
			return
		}
		if err := library.SignOutServer(in.Name); err != nil {
			fail(rw, err)
			return
		}
		v, err := libraryView(nil)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// whether the servers work, by connecting to them: those named, or every
	// one; a server checked this session as it is now is answered from then
	mux.HandleFunc("POST /api/library/mcp/check", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Names []string
			Fresh bool
			// Look reads the agents' sign-ins in the keychain too: a
			// click's, which macOS may ask the user about first
			Look bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var m map[string]library.ServerHealth
		var err error
		if in.Look && len(in.Names) > 0 {
			m, err = library.CheckServersLooking(r.Context(), in.Names)
		} else {
			m, err = library.CheckServers(r.Context(), in.Names, in.Fresh)
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]any{"servers": m})
	})
	// Reconnect: the server connected to anew where magpie holds it (the
	// router, Codex's sessions), so a change in its tools reaches the
	// agents without a restart (zhao_jiaxi_3261 on X), then checked afresh
	// for the page. The connections are the gateway's: in the magpie
	// serving it when that isn't this one.
	mux.HandleFunc("POST /api/library/mcp/reconnect", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == "" {
			http.Error(rw, "name the server to reconnect", http.StatusBadRequest)
			return
		}
		var err error
		if served.Load() != nil {
			err = library.ReconnectServer(r.Context(), in.Name)
		} else {
			err = ownerReconnect(r.Context(), in.Name)
		}
		m, cerr := library.CheckServers(r.Context(), []string{in.Name}, true)
		if cerr != nil {
			fail(rw, cerr)
			return
		}
		out := map[string]any{"servers": m}
		if err != nil {
			out["error"] = err.Error()
		}
		writeJSON(rw, out)
	})
	// the servers as an agent's project file has them, for the user to
	// paste into a project magpie doesn't keep (#1478); nothing is written
	mux.HandleFunc("POST /api/library/mcp/config", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent string
			Names []string
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		c, err := library.ConfigOfServers(in.Agent, in.Names)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, c)
	})
	// every change answers with the page as it is after it, and what it did
	mux.HandleFunc("POST /api/library/{what}/{action}", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Name string
			Old  string
			// Agents is named as the page sends it, so that it is this
			// and not the instructions' own Agents that "agents" fills
			Agents []string `json:"agents"`
			// Description is a new skill's (skills/create)
			Description string `json:"description"`
			Source      string
			Paths       []string
			Names       []string // the skills to update, of those a check found changed; to bring in, of those found in the agents
			New         []string // by ID, the new skills of a folder taken whole that an update of the skills named takes in with them
			Server      library.Server
			Hook        library.Hook   // a hook saved (#1790)
			Env         library.EnvVar // a variable saved
			// a subagent saved (#2283)
			Subagent library.Subagent
			Command  library.Command
			Rule     library.Rule
			// the shared rule on usemagpie.ai a rule saved was taken from
			// (rules/save), or the shared set to add (instructions/from-market)
			From   *libshare.From    `json:"from"`
			Agent  string            // the agent whose own skill is in the library's way
			App    string            // the app the MCP hub is added to (servers/hub-open)
			Note   string            // what the MCP router says of itself (servers/hub-note), or a skill's note (skills/note)
			ID     string            // a market server's, or a market skill's in its repository
			Job    string            // the page's name for an install's download, to watch and stop it (download.go)
			Values map[string]string // what a market server needs
			Dir    string            // a project's folder
			Instr  *string           `json:"instr"` // a project's own instructions (projects/instructions)
			With   *[]string         `json:"with"`  // the other projects that share them (projects/instructions)
			Copy   bool              // a project gets copies, not links
			Keep   bool              // a project removed keeps what magpie put in it
			On     bool              // every skill or server given to the agents, or taken from them
			How    string            // link or copy: how skills are given to Agent, or to every agent with none (#896)
			Tag    string            // the release tag a pinned plugin is upgraded to (plugins/upgrade, #7549)
			Path   string            // the agent's copy of a skill that wins (skills/pick-copy, #9872); "" the library's

			// a subagent's front matter as its editor's text, in
			// Subagent.Shape's words; nil keeps what it had
			FrontText *string `json:"frontText"`
			// Replace updates a skill changed here all the same, its
			// changed version kept with the backups (#1449)
			Replace bool
			// Seen updates a skill whose update has new warnings, once
			// they were shown (library.HeldUpdate.Seen), and installs
			// what warns, several's by comma (library.UnseenError)
			Seen string `json:"seen"`
			// NoBackup deletes a skill's folder on skills/remove… rather
			// than moving it to the backups, as the reader picked
			NoBackup bool `json:"noBackup"`
			// Delete takes one brought in from the agents out for good on
			// skills/remove, rather than giving it back to them
			Delete bool `json:"delete"`
			// a skill's file saved: its place in the skill, its new text,
			// and what it held when the page opened it
			File, Text, Was string
			// every agent's own skills in the library's way, by agent
			// (skills/use-library-all, skills/keep-own-all)
			Own map[string][]string `json:"own"`
			// the set an agent's own instructions go into, or the name of
			// a new one for it alone (instructions/import)
			Set    string `json:"set"`
			NewSet string `json:"newSet"`
			// a tool's default argument (servers/tool-default)
			Tool, Arg, Value string
			library.InstructionsChange
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var res *library.Result
		var err error
		switch r.PathValue("what") + "/" + r.PathValue("action") {
		case "instructions/save":
			c := in.InstructionsChange
			c.Agents = in.Agents
			res, err = library.SaveInstructions(c)
			if err == nil && c.Remove != "" {
				shareNote(libshare.Forget(libshare.Instructions, []string{c.Remove}))
			}
		case "instructions/from-market":
			// a set shared on usemagpie.ai, fetched again rather than
			// taken from the page, added as a set of its own
			res, err = setFromMarket(r.Context(), in.ID)
		case "instructions/import":
			res, err = library.ImportInstructionsInto(in.Name, in.Set, in.NewSet)
		case "servers/save":
			res, err = library.SaveServer(in.Old, in.Server)
		case "servers/agents":
			res, err = library.ServerAgents(in.Name, in.Agents)
		case "servers/hub":
			// magpie as the agents' one MCP server (#2679)
			res, err = library.SetMCPHub(in.On)
		case "servers/router":
			// one server through the router or each agent's own entry,
			// from its row (MetalHqa on X), as its editor's switch saves
			res, err = library.ServerHub(in.Name, !in.On)
		case "servers/hub-note":
			// what the router says of itself to the agents, this
			// computer's own (settings.RouterNote)
			err = settings.SetRouterNote(in.Note)
		case "servers/hub-tools":
			// every tool given whole, not on demand (settings.RouterAllTools)
			err = settings.SetRouterAllTools(in.On)
		case "servers/hub-code":
			// the router's run_code (settings.RouterNoCode)
			err = settings.SetRouterNoCode(!in.On)
		case "servers/no-track":
			// the servers' telemetry turned off (settings.MCPTelemetry)
			res, err = library.SetMCPNoTrack(in.On)
		case "servers/hub-open":
			// the hub added to another app through its install link,
			// built here: the page names the app, never the link
			var link string
			if link, err = library.HubLink(in.App); err == nil {
				err = w.OpenURL(link)
			}
		case "servers/tools":
			// the tools its agents leave out (nf1qaz2w on Discord)
			res, err = library.ServerTools(in.Name, in.Names)
		case "servers/tools-shown":
			// the tools its agents always give their model (nuzar_0 on X)
			res, err = library.ServerShownTools(in.Name, in.Names)
		case "servers/tool-default":
			// what one of its tools is given for an argument a call
			// leaves out (rigentei on X); Value is JSON, "" for nothing
			res, err = library.ServerToolDefault(in.Name, in.Tool, in.Arg, in.Value)
		case "servers/plugin-on":
			// a plugin's tools off for every agent, or on again, from its
			// row on the Plugins page (Name is the plugin's)
			res, err = library.PluginServerOn(in.Name, in.On)
		case "servers/on":
			// off for every agent, project and app at the router's
			// address, kept with its settings, or on again as it was
			// (swang20201 on X)
			res, err = library.ServerOn(in.Name, in.On)
		case "servers/on-some":
			// those with no call in 30 days, off at once (gandli on X)
			res, err = library.ServersOn(in.Names, in.On)
		case "servers/forget-remote":
			// an agent on another computer off the lists now, its servers
			// with it, until it connects again (五斤二十一 on Discord)
			res, err = library.ForgetRemote(in.Agent)
		case "servers/agents-all":
			res, err = library.EveryServerAgents(in.Agents, in.On)
		case "servers/agents-some":
			res, err = library.SomeServersAgents(in.Names, in.Agents, in.On)
		case "servers/remove":
			res, err = library.RemoveServer(in.Name)
		case "servers/remove-all":
			res, err = library.RemoveServers(in.Names)
		case "servers/import":
			res, err = library.ImportServer(in.Name)
		case "servers/import-some":
			res, err = library.ImportServers(in.Names)
		case "servers/remove-found":
			res, err = library.RemoveFoundServer(in.Name)
		case "servers/copy-native":
			// one an agent's own plugin declares, Dir its folder
			res, err = library.CopyNativeServer(in.Agent, in.Dir, in.Name)
		case "hooks/save":
			res, err = library.SaveHook(in.Old, in.Hook)
		case "env/save":
			res, err = library.SaveEnv(in.Old, in.Env)
		case "env/agents":
			res, err = library.EnvAgents(in.Name, in.Agents)
		case "env/remove":
			res, err = library.RemoveEnv(in.Name)
		case "hooks/agents":
			res, err = library.HookAgents(in.Name, in.Agents)
		case "hooks/agents-some":
			res, err = library.SomeHooksAgents(in.Names, in.Agents, in.On)
		case "hooks/remove":
			res, err = library.RemoveHooks([]string{in.Name})
		case "hooks/remove-all":
			res, err = library.RemoveHooks(in.Names)
		case "hooks/import":
			// hooks the agents run that magpie didn't give them, by
			// their keys (@InkCoalW on X)
			res, err = library.ImportHooks(in.Names)
		case "hooks/import-some":
			// many at once, each that can be: Bring in all and the
			// Select of In your agents (normalcoder_ on X)
			res, err = library.ImportSomeHooks(in.Names)
		case "hooks/remove-found":
			// out of the agents' own files, each copied to the backups first
			res, err = library.RemoveFoundHooks(in.Names)
		case "plugins/install":
			res, err = unseenInstall(library.InstallPluginsSeen(in.Source, in.Names, in.Agents, in.Seen))
		case "plugins/agents":
			res, err = library.PluginAgents(in.Name, in.Agents)
		case "plugins/on":
			res, err = library.PluginOn(in.Name, in.On)
		case "plugins/update":
			res, err = heldPlugin(library.UpdatePluginSeen(in.Name, in.Seen))
			if res != nil {
				// not an install: the page says whether it changed, or
				// which of its parts were left out
				res.Installed = nil
			}
		case "plugins/update-some":
			if len(in.Names) == 0 {
				err = errors.New("no plugins to update")
			} else {
				res, err = library.UpdatePlugins(in.Names)
			}
		case "plugins/update-all":
			res, err = library.UpdatePlugins(nil)
		case "plugins/upgrade":
			res, err = heldPlugin(library.UpgradePluginSeen(in.Name, in.Tag, in.Seen))
		case "plugins/remove":
			res, err = library.RemovePlugin(in.Name)
		case "subagents/save":
			if in.FrontText != nil {
				// a model typed there is the one the picker sets
				if in.Subagent.Front, err = library.SubagentFrontOf(*in.FrontText, in.Subagent.Shape); err == nil {
					in.Subagent.TakeFrontModel()
				}
			}
			if err == nil {
				err = codexSubagentEffort(in.Subagent)
			}
			if err == nil {
				res, err = library.SaveSubagent(in.Old, in.Subagent)
			}
		case "subagents/agents":
			res, err = library.SubagentAgentsSet(in.Name, in.Agents)
		case "subagents/agents-all":
			res, err = library.EverySubagentAgents(in.Agents, in.On)
		case "subagents/remove":
			res, err = library.RemoveSubagents([]string{in.Name})
		case "subagents/remove-all":
			res, err = library.RemoveSubagents(in.Names)
		case "commands/save":
			res, err = library.SaveCommand(in.Old, in.Command)
		case "commands/agents":
			res, err = library.CommandAgentsSet(in.Name, in.Agents)
		case "commands/remove":
			res, err = library.RemoveCommands([]string{in.Name})
		case "rules/save":
			res, err = library.SaveRule(in.Old, in.Rule)
			if err == nil {
				name := strings.TrimSpace(in.Rule.Name)
				shareNote(libshare.Renamed(libshare.Rules, in.Old, name))
				if f := in.From; f != nil && in.Old == "" && libshare.ValidID(f.ID) {
					shareNote(libshare.Imported(libshare.Key(libshare.Rules, name), libshare.Page{ID: f.ID, Version: f.Version, Title: f.Title}))
				}
			}
		case "rules/agents":
			res, err = library.RuleAgentsSet(in.Name, in.Agents)
		case "rules/remove":
			res, err = library.RemoveRules([]string{in.Name})
			if err == nil {
				shareNote(libshare.Forget(libshare.Rules, []string{in.Name}))
			}
		case "commands/import":
			res, err = library.ImportCommands(in.Paths)
		case "subagents/import":
			res, err = unseenInstall(library.ImportSubagentsSeen(in.Source, in.Paths, in.Agents, in.Seen))
		case "skills/install":
			ctx, done := library.WithDownload(r.Context(), in.Job)
			// with a dir, into that project, for the agents named there
			res, err = unseenInstall(library.InstallSkillsSeen(ctx, in.Source, in.Paths, in.Dir, in.Agents, in.Seen))
			done()
		case "skills/add-calls":
			// the skills of its repository a skill calls, added when the
			// user asks (skill_calls.go)
			ctx, done := library.WithDownload(r.Context(), in.Job)
			res, err = unseenInstall(library.AddSkillCallsSeen(ctx, in.Name, in.Seen))
			done()
		case "skills/create":
			res, err = library.CreateSkill(in.Name, in.Description, in.Agents)
		case "skills/update":
			res, err = library.UpdateSkillSeenCtx(r.Context(), in.Name, in.Replace, in.Seen)
			var gone *library.GoneError
			var warned *library.WarnedError
			if errors.As(err, &gone) {
				// removed from its source: the page shows it so, not a failure
				res, err = &library.Result{Changed: []string{}, Problems: []library.Problem{}, Gone: []string{gone.Name}}, nil
			} else if errors.As(err, &warned) {
				// nor is this: the page shows the new warnings and asks
				res, err = &library.Result{Changed: []string{}, Problems: []library.Problem{}, Warned: []library.HeldUpdate{warned.HeldUpdate}}, nil
			}
		case "skills/remove-gone":
			res, err = library.RemoveGoneSkillsHow(in.Names, !in.NoBackup)
		case "skills/update-all":
			res, err = library.UpdateSkillsCtx(r.Context())
		case "skills/update-some":
			res, err = library.UpdateSomeSkillsAdding(in.Names, in.New)
		case "skills/agents":
			res, err = library.SkillAgents(in.Name, in.Agents)
		case "skills/save":
			// a skill's file edited in the page, given to its agents again
			res, err = library.SaveSkillFile(in.Name, in.File, in.Text, in.Was)
		case "skills/here":
			res, err = library.SkillHere(in.Name, in.On)
		case "skills/note":
			// the user's own note on it, which no agent is given
			res, err = library.SkillNote(in.Name, in.Note)
		case "skills/agents-all":
			res, err = library.EverySkillAgents(in.Agents, in.On)
		case "skills/agents-some":
			res, err = library.SomeSkillsAgents(in.Names, in.Agents, in.On)
		case "skills/remove":
			if in.Delete {
				res, err = library.DeleteSkill(in.Name, !in.NoBackup)
			} else {
				res, err = library.RemoveSkillsHow([]string{in.Name}, !in.NoBackup)
			}
		case "skills/remove-all":
			res, err = library.RemoveSkillsHow(in.Names, !in.NoBackup)
		case "skills/group":
			res, err = library.GroupSkills(in.Old, in.Name, in.Names)
		case "skills/ungroup":
			res, err = library.UngroupSkills(in.Name, in.Names)
		case "skills/add-new":
			res, err = library.AddNewSkills(in.Names)
		case "skills/ignore-new":
			err = library.IgnoreNewSkills(in.Names)
		case "skills/import":
			res, err = library.ImportSkill(in.Name)
		case "skills/import-all":
			res, err = library.ImportSkills(in.Names)
		case "skills/remove-found":
			res, err = library.RemoveFoundSkillsHow([]string{in.Name}, !in.NoBackup)
		case "skills/remove-found-some":
			res, err = library.RemoveFoundSkillsHow(in.Names, !in.NoBackup)
		case "skills/take-over":
			// found in the agents since: brought in and handed over at once
			res, err = library.TakeOverSkills(in.Names)
		case "skills/leave-found":
			err = library.LeaveFoundSkills(in.Names)
		case "skills/found-skip":
			// agents whose skills aren't looked for (windy on Discord);
			// a result, so the page says what changed
			if err = library.SetFoundSkip(in.Agents); err == nil {
				res = &library.Result{Changed: []string{}, Problems: []library.Problem{}}
			}
		case "skills/hand-over":
			// out of ~/.agents/skills, into the library's own folder (tnt1223)
			res, err = library.HandOverSkills(oneOrMore(in.Name, in.Names))
		case "skills/use-library":
			res, err = library.UseLibrarySkills(oneOrMore(in.Name, in.Names), in.Agent)
		case "skills/how":
			res, err = library.SetSkillHow(in.Agent, in.How)
		case "skills/where":
			// each agent's own folder, or ~/.agents/skills too (skills_shared.go)
			res, err = library.SetSkillsWhere(in.How)
		case "skills/auto-update":
			// fetched again by themselves when changed there (skill_autoupdate.go)
			res, err = library.SetAutoUpdateSkillsCtx(r.Context(), in.On)
		case "skills/own-way":
			// how an agent's own skill by a library skill's name is
			// settled: keep, library or ask (#9872, skill_ownway.go)
			res, err = library.SetSkillOwnWay(in.How)
		case "skills/pick-copy":
			// one of the copies that differ wins: Path is an agent's
			// copy's path, "" the library's (#9872)
			res, err = library.PickSkillCopy(in.Name, in.Path)
		case "skills/router":
			// magpie's one skill listing the rest (skill_router.go)
			res, err = library.SetSkillRouter(in.On)
		case "skills/router-name":
			// that one skill's name in place of magpie-skills; "" for it
			// again (qingnianxiaozhe on X)
			res, err = library.SetSkillRouterName(in.Name)
		case "skills/router-direct":
			// a skill kept out of the router, each agent's own link
			res, err = library.SkillRouterHow(in.Name, in.On)
		case "skills/keep-own":
			res, err = library.KeepAgentSkills(oneOrMore(in.Name, in.Names), in.Agent)
		case "skills/use-library-all", "skills/keep-own-all":
			// the warning's every agent at once, one sync for them all
			res, err = library.SettleOwnSkills(in.Own, r.PathValue("action") == "use-library-all")
		case "market/server":
			res, err = library.InstallServer(in.ID, in.Values, in.Agents)
		case "market/skill":
			ctx, done := library.WithDownload(r.Context(), in.Job)
			res, err = unseenInstall(library.InstallMarketSkillSeen(ctx, in.Source, in.ID, in.Dir, in.Agents, in.Seen))
			done()
		case "projects/add":
			res, err = library.AddProject(in.Dir)
		case "projects/remove":
			res, err = library.RemoveProject(in.Dir, in.Keep)
		case "projects/skill":
			res, err = library.ProjectSkill(in.Dir, in.Name, in.Agents)
		case "projects/skills":
			res, err = library.ProjectSkills(in.Dir, in.Names, in.Agents)
		case "projects/skill-everywhere":
			// one of the project's own skills (Path, under the project) given
			// to the agents user-wide, only ever by the user (jasonidae on X)
			res, err = library.ProjectSkillEverywhere(r.Context(), in.Dir, in.Path)
		case "projects/skill-adopt":
			// one of the project's own skills (Path) taken into the library
			// for this project alone: Take over (jasonidae on X)
			res, err = library.ProjectSkillTakeOver(in.Dir, in.Path)
		case "projects/subagents":
			res, err = library.ProjectSubagents(in.Dir, oneOrMore(in.Name, in.Names), in.Agents)
		case "projects/server":
			res, err = library.ProjectServer(in.Dir, in.Name, in.Agents)
		case "projects/plugin":
			res, err = library.ProjectPlugin(in.Dir, in.Name, in.Agents)
		case "projects/hooks":
			// some library hooks in this project, for these agents
			res, err = library.ProjectHooks(in.Dir, oneOrMore(in.Name, in.Names), in.Agents)
		case "projects/claude-plugin":
			// a plugin Claude Code has installed, on for this project alone
			// (agents ["claude"]) or taken out of its settings ([])
			if len(in.Agents) > 1 || len(in.Agents) == 1 && in.Agents[0] != "claude" {
				http.Error(rw, "only Claude Code reads a project's enabledPlugins", http.StatusBadRequest)
				return
			}
			res, err = library.ProjectClaudePlugin(in.Dir, in.Name, len(in.Agents) == 1)
		case "projects/pi":
			// a Pi package of the project's .pi/settings.json: "on", "off"
			// (kept, loads nothing), "removed", or "adopt" for one it declares
			if in.How == "adopt" {
				res, err = library.ProjectPiAdopt(in.Dir, in.Name)
			} else {
				res, err = library.ProjectPi(in.Dir, in.Name, in.How)
			}
		case "projects/server-off":
			// a Library server turned off in this project only
			res, err = library.ProjectServerOff(in.Dir, in.Name, in.Agents)
		case "projects/skill-off":
			res, err = library.ProjectSkillsOff(in.Dir, oneOrMore(in.Name, in.Names), in.Agents)
		case "projects/copy":
			res, err = library.ProjectCopy(in.Dir, in.Copy)
		case "projects/main-only":
			res, err = library.ProjectMainOnly(in.Dir, in.On)
		case "projects/instructions":
			// the text, the agents (sent as [] for none), the projects
			// sharing the text (with), or any of them
			c := library.ProjectInstr{Text: in.Instr, With: in.With}
			if in.Agents != nil {
				c.Agents = &in.Agents
			}
			res, err = library.ProjectInstructions(in.Dir, c)
		case "all/sync":
			res, err = library.Sync()
		default:
			http.NotFound(rw, r)
			return
		}
		if err != nil {
			fail(rw, err)
			return
		}
		if res.MCPOnly() {
			v, err := mcpView(res)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, v)
			return
		}
		if r.PathValue("what") == "instructions" {
			v, err := instructionsView(res)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, v)
			return
		}
		v, err := libraryView(res)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
}

// oneOrMore is the skills an agent's own are settled for: the several the
// Library's warning sends for one agent together (#1896), or the one.
func oneOrMore(name string, names []string) []string {
	if len(names) > 0 {
		return names
	}
	return []string{name}
}

// biliSettingsView is billion-context.json's settings with the models
// the tab's picker offers
type biliSettingsView struct {
	*library.BiliSettings
	Models []modelRef `json:"models"`
}

// unseenInstall is an install that waits for warnings the user wasn't shown
// yet, as no failure: the page shows them and asks (UnseenError).
func unseenInstall(res *library.Result, err error) (*library.Result, error) {
	var unseen *library.UnseenError
	if errors.As(err, &unseen) {
		return &library.Result{Changed: []string{}, Problems: []library.Problem{}, Warned: unseen.Held}, nil
	}
	return res, err
}

// heldPlugin is an update of a plugin that waits for its new warnings to be
// seen, as no failure: the page shows them and asks (skills/update).
func heldPlugin(res *library.Result, err error) (*library.Result, error) {
	var warned *library.WarnedError
	if errors.As(err, &warned) {
		return &library.Result{Changed: []string{}, Problems: []library.Problem{}, Warned: []library.HeldUpdate{warned.HeldUpdate}}, nil
	}
	return res, err
}
