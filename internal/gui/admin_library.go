package gui

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/libshare"
)

// The management API's Library routes (new_niu_ma on X): the Library's
// instructions and skills, written from a script on another computer
// without Git sync, by a key that carries Library (access.Key.Library) and
// nothing else under AdminPath needs (gateway's admin decides who reaches
// them). Each write is the Library page's own, so the two can't drift: the
// instructions' is library.SaveInstructions, held to the texts magpie
// keeps itself (library.SaveInstructionsAPI), and a skill's is the page's
// action (POST /api/library/skills/…). A body is read here once, into the
// fields the route takes (adminInstructions, adminSkill), and only those
// are passed on. What they answer is cut down to the instructions, or the
// skills, since the page's whole view carries the MCP servers, and with
// them their keys and headers.
//
// Left out on purpose: the MCP servers, plugins, hooks, subagents and the
// rest, a skill from a folder on this computer or over SSH (git would sign
// in with this computer's own key, library.RemoteSkillSource), a skill
// installed into a project's folder, and a skill's files read or edited
// one by one.

// adminLibrarySkillActions are the skills actions the API takes.
var adminLibrarySkillActions = []string{"install", "update", "update-all", "remove", "auto-update"}

// adminSkillsJSON is what the skills routes answer: the Library's skills,
// whether they update by themselves, and what a write did.
type adminSkillsJSON struct {
	Skills           []library.SkillView `json:"skills"`
	AutoUpdateSkills bool                `json:"autoUpdateSkills"`
	Result           *library.Result     `json:"result,omitempty"`
}

func adminSkills(res *library.Result) (adminSkillsJSON, error) {
	v, err := library.Read(nil)
	out := adminSkillsJSON{Skills: []library.SkillView{}, Result: res}
	if v != nil {
		out.Skills, out.AutoUpdateSkills = v.Skills, v.AutoUpdateSkills
	}
	return out, err
}

// adminInstructions is what instructions/save takes: the page's own save,
// but for a set linked to a file, which is added in magpie.
type adminInstructions struct {
	Shared   *string            `json:"shared"`
	Agents   []string           `json:"agents"`
	Extra    map[string]*string `json:"extra"`
	Rewrite  []string           `json:"rewrite"`
	Take     []string           `json:"take"`
	Texts    map[string]*string `json:"texts"`
	Activate string             `json:"activate"`
	Create   *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		File string `json:"file"` // refused
	} `json:"create"`
	Rename *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"rename"`
	Remove    string                        `json:"remove"`
	On        map[string]bool               `json:"setsOn"`
	SetAgents map[string][]string           `json:"setAgents"`
	Join      map[string]string             `json:"join"`
	SubTexts  map[string]map[string]*string `json:"subTexts"`
	SubLock   *library.SubLockChange        `json:"subLock"`
	SubAdd    *library.SubChange            `json:"subAdd"`
	SubMove   *library.SubChange            `json:"subMove"`
	SubRemove *library.SubChange            `json:"subRemove"`
	SubOrder  *library.SubOrderChange       `json:"subOrder"`
}

func (in adminInstructions) change() library.InstructionsChange {
	c := library.InstructionsChange{
		Shared: in.Shared, Agents: in.Agents, Extra: in.Extra, Rewrite: in.Rewrite, Take: in.Take,
		Texts: in.Texts, Activate: in.Activate, Remove: in.Remove, On: in.On, SetAgents: in.SetAgents, Join: in.Join,
		SubTexts: in.SubTexts, SubLock: in.SubLock, SubAdd: in.SubAdd, SubMove: in.SubMove, SubRemove: in.SubRemove, SubOrder: in.SubOrder,
	}
	if x := in.Create; x != nil {
		c.Create = &library.InstrSet{ID: x.ID, Name: x.Name, File: x.File}
	}
	if x := in.Rename; x != nil {
		c.Rename = &library.InstrSet{ID: x.ID, Name: x.Name}
	}
	return c
}

// adminSkill is what the skills actions take, passed on to the page's
// under the same names. Dir is refused, and NoBackup does nothing: a skill
// removed here always goes to the backups.
type adminSkill struct {
	Source   string   `json:"source,omitempty"` // install
	Paths    []string `json:"paths"`
	Agents   []string `json:"agents"`
	Dir      string   `json:"dir,omitempty"`
	Name     string   `json:"name,omitempty"`    // update, remove
	Replace  bool     `json:"replace,omitempty"` // update
	Seen     string   `json:"seen,omitempty"`    // install, update
	Delete   bool     `json:"delete,omitempty"`  // remove
	NoBackup bool     `json:"noBackup,omitempty"`
	On       bool     `json:"on,omitempty"` // auto-update
}

// of is the fields the action takes, alone.
func (in adminSkill) of(action string) adminSkill {
	switch action {
	case "install":
		return adminSkill{Source: in.Source, Paths: in.Paths, Agents: in.Agents, Dir: in.Dir, Seen: in.Seen}
	case "update":
		return adminSkill{Name: in.Name, Replace: in.Replace, Seen: in.Seen}
	case "remove":
		return adminSkill{Name: in.Name, Delete: in.Delete}
	case "auto-update":
		return adminSkill{On: in.On}
	}
	return adminSkill{}
}

// adminLibraryRoutes adds the Library's routes to mux, served by app's.
func adminLibraryRoutes(mux *http.ServeMux, app http.Handler) {
	toApp := func(w http.ResponseWriter, r *http.Request, to string, body []byte) {
		// what the key has installed or updated is fetched as anyone
		// could, never with the user's GitHub token or git sign-ins
		// (library.Anonymous)
		r2 := r.Clone(library.Anonymous(r.Context()))
		r2.URL.Path, r2.URL.RawPath = to, ""
		r2.Body = io.NopCloser(bytes.NewReader(body))
		r2.ContentLength = int64(len(body))
		app.ServeHTTP(w, r2)
	}
	mux.HandleFunc("GET /library/instructions", func(w http.ResponseWriter, r *http.Request) {
		v, err := instructionsViewOf(nil, library.ReadInstructionsAPI)
		if err != nil {
			adminError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, v)
	})
	// the page's save, which answers with the instructions alone
	mux.HandleFunc("POST /library/instructions/save", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			adminError(w, http.StatusBadRequest, err.Error())
			return
		}
		var in adminInstructions
		if err := json.Unmarshal(body, &in); err != nil {
			adminError(w, http.StatusBadRequest, err.Error())
			return
		}
		res, err := library.SaveInstructionsAPI(in.change())
		if err != nil {
			fail(w, err)
			return
		}
		if in.Remove != "" {
			shareNote(libshare.Forget(libshare.Instructions, []string{in.Remove}))
		}
		v, err := instructionsViewOf(res, library.ReadInstructionsAPI)
		if err != nil {
			adminError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("GET /library/skills", func(w http.ResponseWriter, r *http.Request) {
		v, err := adminSkills(nil)
		if err != nil {
			adminError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("POST /library/skills/{action}", func(w http.ResponseWriter, r *http.Request) {
		action := r.PathValue("action")
		if !slices.Contains(adminLibrarySkillActions, action) {
			adminError(w, http.StatusNotFound, "this action is not in the management API")
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			adminError(w, http.StatusBadRequest, err.Error())
			return
		}
		var in adminSkill
		if err := json.Unmarshal(body, &in); err != nil {
			adminError(w, http.StatusBadRequest, err.Error())
			return
		}
		if in = in.of(action); action == "install" {
			if in.Dir != "" {
				adminError(w, http.StatusBadRequest, "the management API installs skills into the Library, not into a project's folder")
				return
			}
			if err := library.RemoteSkillSource(in.Source); err != nil {
				adminError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if body, err = json.Marshal(in); err != nil {
			adminError(w, http.StatusBadRequest, err.Error())
			return
		}
		// the page's own action, its whole view put aside for the skills
		rec := httptest.NewRecorder()
		toApp(rec, r, "/api/library/skills/"+action, body)
		if rec.Code != http.StatusOK {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(rec.Code)
			w.Write(rec.Body.Bytes())
			return
		}
		var did struct {
			Result *library.Result `json:"result"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &did)
		v, err := adminSkills(did.Result)
		if err != nil {
			adminError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, v)
	})
}
