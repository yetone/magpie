package gui

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// The management API (gateway.AdminPath, ljayic on X) serves the app's own
// handlers for providers, accounts and gateway keys, so that what a script
// does and what the pages do can't drift. adminRoutes lists, by the path
// under /v1/magpie/admin/, what is served and which of the app's /api route
// answers it; a route not listed is a 404, whatever the app has, and
// TestAdminRoutesEveryAPIRoute fails when the list holds a route that is
// not the app's.
//
// Left out on purpose, because they tell a secret or act on this
// computer's apps and not on magpie's own objects: a provider's saved key
// ("key"), a gateway key's secret ("copy-key"), exporting sign-ins, and
// the actions that move, restart or rewrite an agent. Setting a key's
// Admin ("admin-key") is left out so that a key can't give another more
// than it was given: only the command line and the app do.
type adminRoute struct {
	pattern string // "GET /providers": the method, and the path under AdminPath
	to      string // the app's route under /api it is served by, "" for the same path
	// actions, when set, are the {action}s the route takes; any other is 404
	actions []string
}

var adminRoutes = []adminRoute{
	{pattern: "GET /providers"},
	{pattern: "POST /provider/{action}", actions: adminProviderActions},
	{pattern: "POST /keys/{action}"},
	{pattern: "POST /login/{action}"},
	{pattern: "GET /login/usage"},
	{pattern: "GET /signin/{id}"},
	{pattern: "POST /signin/{id}/cancel"},
	{pattern: "POST /signin/{id}/callback"},
	{pattern: "GET /gateway-keys", to: "/caller-keys"},
	{pattern: "GET /gateway-keys/models", to: "/caller-keys/models"},
	{pattern: "GET /gateway-keys/account-windows", to: "/caller-keys/account-windows"},
	{pattern: "GET /gateway-keys/mcp", to: "/caller-keys/mcp"},
	{pattern: "POST /gateway-keys/{action}", to: "/caller-keys/{action}", actions: adminKeyActions},
	{pattern: "GET /account-groups"},
	{pattern: "POST /account-groups/{action}"},
	{pattern: "GET /routing-groups", to: "/groups"},
	{pattern: "POST /routing-groups/{action}", to: "/groups/{action}", actions: adminGroupActions},
}

// adminGroupActions are the Routing page's actions on its groups (#6307):
// saving one (its members, combos of groups and each member's account
// among them), removing, copying, switching, ordering, picking a Manual
// group's member, the defaults every group follows, a template, a group
// shared as text or imported from it, and a found group brought back
// ("show") or given back to magpie ("refind"). Not "found" and "skip": they
// are the page's switch for groups magpie finds, and moving the agents
// set to one rewrites this computer's agents. "create" and "update" are
// the API's own, served by adminGroupWrite before they reach "save".
var adminGroupActions = []string{
	"save", "delete", "copy", "switch", "arrange", "pick", "defaults",
	"template", "share", "import", "show", "refind",
}

// adminProviderActions are the provider actions the API takes: saving and
// removing a provider, switching it, and the settings of its keys and
// accounts, and trying it. Not "key" (it tells the saved key), nor the
// actions on this computer's apps (show, move, adopt, restartapp, …).
var adminProviderActions = []string{
	"save", "delete", "on", "off", "name", "efforts", "images", "arrange",
	"accountmodels", "accountadded", "agentaccount", "onlyagents", "keylisted", "accountcap", "accountname", "windowcap",
	"accountconcurrency", "keyspendcap", "budget", "keyownbalance", "keybalancerefill",
	"keyexpiring", "accountweight", "route", "affinity", "sink", "usefirst",
	"test", "teststop", "detect", "balance", "models", "list",
}

// adminKeyActions are access.Update's actions but "admin-key",
// "memory-key", "library-key", "usage-key" and "copy-key".
var adminKeyActions = []string{
	"add-key", "rotate-key", "rename-key", "icon-key", "limit-key", "reset-limit-key",
	"models-key", "aliases-key", "accounts-key", "mcp-key", "quotas-key", "kinds-key",
	"concurrency-key", "sessions-key", "skydive-key", "tier-key", "efforts-key", "routing-key", "redact-key", "group-key", "issuer-key", "access-key",
	"on-key", "off-key", "remove-key", "move-key",
}

var (
	adminOnce sync.Once
	adminMux  http.Handler
)

func init() { gateway.SetAdminHandler(http.HandlerFunc(serveAdmin)) }

func serveAdmin(w http.ResponseWriter, r *http.Request) {
	adminOnce.Do(func() { adminMux = adminAPI() })
	// the gateway decides who reaches which route (gateway's admin); this
	// holds the same line again, so that no route is let in by one alone:
	// the Library's routes take a key that carries Library, and a key
	// that carries Library alone reaches nothing else
	who := access.Caller(r.Context())
	if gateway.AdminLibrary(r.URL.Path) {
		if who.Library == "" {
			adminError(w, http.StatusForbidden, "this gateway key may not write the Library's instructions and skills")
			return
		}
	} else if who.KeyID != "" && who.Admin == "" {
		adminError(w, http.StatusForbidden, "this gateway key may not manage magpie")
		return
	}
	adminMux.ServeHTTP(w, r)
}

// adminAPI is the management API's routes. The app's handlers are built
// with no window (nil Windows), so none opens a browser or a folder here.
func adminAPI() http.Handler {
	app := http.NewServeMux()
	providerRoutes(app, nil)
	callerKeyRoutes(app)
	libraryRoutes(app, nil)
	mux := http.NewServeMux()
	adminLibraryRoutes(mux, app)
	for _, ar := range adminRoutes {
		mux.HandleFunc(ar.pattern, func(w http.ResponseWriter, r *http.Request) {
			if ar.actions != nil && !slices.Contains(ar.actions, r.PathValue("action")) {
				adminError(w, http.StatusNotFound, "this action is not in the management API")
				return
			}
			if strings.HasPrefix(ar.pattern, "POST /gateway-keys/") && !adminMayChangeKey(w, r) {
				return
			}
			if ar.pattern == "POST /provider/{action}" && !adminKeepsWhereKeysGo(w, r) {
				return
			}
			to := r.URL.Path
			if ar.to != "" {
				to = strings.ReplaceAll(ar.to, "{action}", r.PathValue("action"))
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path, r2.URL.RawPath = "/api"+to, ""
			app.ServeHTTP(w, r2)
		})
	}
	// One routing group, as GET routing-groups lists it; and create and
	// update, which are the app's save with the id checked first.
	mux.HandleFunc("GET /routing-groups/{id...}", func(w http.ResponseWriter, r *http.Request) {
		g, ok := adminGroup(r.PathValue("id"))
		if !ok {
			adminError(w, http.StatusNotFound, "magpie has no routing group "+strconv.Quote(r.PathValue("id")))
			return
		}
		writeJSON(w, g)
	})
	mux.HandleFunc("POST /routing-groups/create", func(w http.ResponseWriter, r *http.Request) { adminGroupWrite(app, w, r, true) })
	mux.HandleFunc("POST /routing-groups/update", func(w http.ResponseWriter, r *http.Request) { adminGroupWrite(app, w, r, false) })
	// Signing in: the vendor's page and the code to type there are the
	// answer, for the caller to open on a computer with a browser. Never
	// opened here, and never given a password: the vendor's page takes it.
	mux.HandleFunc("POST /signin", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent, Site string
			Proxy       *string
			User        string
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			adminError(w, http.StatusBadRequest, err.Error())
			return
		}
		st, err := provider.StartSignInWith(in.Agent, provider.SignInOptions{Site: in.Site, Proxy: in.Proxy, User: in.User})
		if err != nil {
			adminError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, st)
	})
	return mux
}

// adminMayChangeKey refuses, with 403, a key action through the API on
// another key that may manage magpie. Rotating one hands the caller its
// new secret (or sets one the caller chose), so a key allowed from this
// computer only would become one allowed from anywhere, or take over a
// peer's; and turning one off or removing it locks its owner out. A key
// that manages magpie is changed by the command line and the app, as its
// Admin is set there (admin-key is left out above). So is a key let use
// Magpie Memory from another computer (access.Key.Memory): its secret
// reads and writes what goes into every agent's instructions here, which
// managing magpie doesn't give, and memory-key is left out above too; and
// a key that may write the Library (access.Key.Library), for the same
// reason, library-key left out as well; and a key that may show this
// computer's usage (access.Key.Usage), which tells of everybody's
// requests, with usage-key. The
// caller's own key stays its to change.
//
// A key group (access.Key.Group) carries a change to one key onto every
// key of the group (access.GroupShared), and a key made in a group or
// joining one has the group's settings written to each of its keys. So
// those actions are refused too when another key of the group the action
// reaches is one of these, the caller's own key aside: else setting the
// models, limits or redaction of a plain key in a managing key's group
// would set the managing key's. The body is read and put back for the
// handler.
func adminMayChangeKey(w http.ResponseWriter, r *http.Request) bool {
	body, ok := adminBody(w, r)
	if !ok {
		return false
	}
	var in struct {
		Key   string `json:"key"`
		Group string `json:"group"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		adminError(w, http.StatusBadRequest, err.Error())
		return false
	}
	action := r.PathValue("action")
	joins := (action == "add-key" || action == "group-key") && strings.TrimSpace(in.Group) != ""
	if in.Key == "" && !joins {
		return true // add-key in no group, or a body the handler refuses itself
	}
	caller := access.Caller(r.Context()).KeyID
	keys, err := access.List()
	if err != nil {
		// unknown: refused, not let through
		adminError(w, http.StatusServiceUnavailable, "the gateway keys can't be read: "+err.Error())
		return false
	}
	if in.Key != "" && in.Key != caller {
		for _, k := range keys {
			if k.ID == in.Key {
				if why := adminKeptKey(k); why != "" {
					adminError(w, http.StatusForbidden, "this key "+why+", so the management API doesn't change it: use `magpie gateway-key` or the app")
					return false
				}
			}
		}
	}
	// the group the action reaches: the one joined, or the key's own for
	// a setting its group shares
	group := ""
	if joins {
		group = strings.TrimSpace(in.Group)
	} else if access.GroupShared(action) {
		for _, k := range keys {
			if k.ID == in.Key {
				group = k.Group
			}
		}
	}
	if group == "" {
		return true
	}
	for _, k := range keys {
		if k.Group != group || k.ID == caller || k.ID == in.Key {
			continue
		}
		if why := adminKeptKey(k); why != "" {
			adminError(w, http.StatusForbidden, "the key group "+strconv.Quote(group)+" has a key that "+why+", and a change to one key of a group is made to each, so the management API doesn't change the group's keys: use `magpie gateway-key` or the app")
			return false
		}
	}
	return true
}

// adminKeptKey is why the management API leaves k to the command line
// and the app (adminMayChangeKey), "" when it doesn't.
func adminKeptKey(k access.Key) string {
	switch {
	case k.Admin != "":
		return "may manage magpie"
	case k.Memory:
		return "may use Magpie Memory from another computer"
	case k.Library != "":
		return "may write the Library's instructions and skills"
	case k.Usage:
		return "may show this computer's usage"
	}
	return ""
}

// adminGroup is the routing group id as the Routing page reads it
// (groupsState), by its id or by the ref agents pick it by (group/<id>,
// auto/<model>).
func adminGroup(id string) (groupJSON, bool) {
	id = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(id, "magpie/")))
	for _, g := range groupsState().Groups {
		if g.ID == id || g.Ref == id {
			return g, true
		}
	}
	return groupJSON{}, false
}

// adminGroupWrite serves routing-groups/create and /update, each the
// app's own save (POST /api/groups/save), so a group is checked exactly
// as the Routing page's editor has it checked. Create refuses, with 409,
// an id a group has already, where save would write over it; update
// refuses one magpie has no group for (404), and takes the group as it is
// with the fields the body sends put over it, so a script changes one
// field without sending the rest. Its "from" names the group to change
// when "id" gives it a new one (a rename, which moves the agents set to
// it as the page's does).
func adminGroupWrite(app http.Handler, w http.ResponseWriter, r *http.Request, create bool) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		adminError(w, http.StatusBadRequest, err.Error())
		return
	}
	var in map[string]json.RawMessage
	if err := json.Unmarshal(body, &in); err != nil || in == nil {
		adminError(w, http.StatusBadRequest, "the body is a routing group as JSON")
		return
	}
	str := func(k string) string {
		var v string
		_ = json.Unmarshal(in[k], &v)
		return strings.TrimSpace(v)
	}
	id, from := strings.ToLower(str("id")), strings.ToLower(str("from"))
	if id == "" {
		id = provider.GroupSlug(str("name")) // as SaveGroup names one
	}
	if create {
		if from != "" {
			adminError(w, http.StatusBadRequest, "create makes a new group: it takes no \"from\" (rename one with update)")
			return
		}
		if _, ok := adminGroup(id); ok && id != "" {
			adminError(w, http.StatusConflict, "magpie has a routing group "+strconv.Quote(id)+" already: change it with update")
			return
		}
	} else {
		if from == "" {
			from = id
		}
		cur, ok := adminGroup(from)
		if !ok || from == "" {
			adminError(w, http.StatusNotFound, "magpie has no routing group "+strconv.Quote(from))
			return
		}
		if from != id && id != "" {
			if _, taken := adminGroup(id); taken {
				adminError(w, http.StatusConflict, "magpie has a routing group "+strconv.Quote(id)+" already")
				return
			}
		}
		raw, err := json.Marshal(cur.Group)
		if err != nil {
			adminError(w, http.StatusInternalServerError, err.Error())
			return
		}
		var merged map[string]json.RawMessage
		if err := json.Unmarshal(raw, &merged); err != nil {
			adminError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if _, ok := in["members"]; ok {
			// new members: what the old ones' patterns matched, and the
			// order they were placed in, are found again from them
			for _, k := range []string{"matched", "placed"} {
				if _, sent := in[k]; !sent {
					delete(merged, k)
				}
			}
		}
		for k, v := range in {
			merged[k] = v
		}
		from = cur.ID
		if id == "" {
			id = from
		}
		merged["from"], _ = json.Marshal(from)
		merged["id"], _ = json.Marshal(id)
		in = merged
	}
	out, err := json.Marshal(in)
	if err != nil {
		adminError(w, http.StatusBadRequest, err.Error())
		return
	}
	r2 := r.Clone(r.Context())
	r2.Method = http.MethodPost
	r2.URL.Path, r2.URL.RawPath = "/api/groups/save", ""
	r2.Body = io.NopCloser(bytes.NewReader(out))
	r2.ContentLength = int64(len(out))
	app.ServeHTTP(w, r2)
}

func adminError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// adminKeepsWhereKeysGo refuses, with 403, a provider action through the
// API that would send a saved provider's keys somewhere it doesn't send
// them. Every provider action takes the saved provider the body names
// (id, a copy's copyOf, detect's from, or, for a save with no id, the one
// its preset or name falls on: adminSaveID) with the body's fields laid
// over it, a blank key keeping the saved one: so a save with a Chat URL of
// the caller's, or a test, list, models, detect or balance asked at one,
// would hand the caller the user's key, which the API never tells
// ("key" is not one of its actions). A field of the body is let through
// when it is in adminProviderFree (names, models, limits and the
// actions' own parameters, which send nothing elsewhere) or when it is
// what the saved provider has; any other (a URL, header, proxy,
// certificate, address, type, …, and a field added later) is 403. Names
// are matched as encoding/json matches them, without case. A body naming
// no saved provider is a new one with no saved keys, and goes through.
// The body is read and put back for the handler.
func adminKeepsWhereKeysGo(w http.ResponseWriter, r *http.Request) bool {
	body, ok := adminBody(w, r)
	if !ok {
		return false
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		adminError(w, http.StatusBadRequest, err.Error())
		return false
	}
	in := map[string]json.RawMessage{} // no two differ by case alone (adminBody)
	for k, v := range raw {
		in[strings.ToLower(k)] = v
	}
	str := func(name string) (s string) {
		_ = json.Unmarshal(in[name], &s) // the handler refuses one that isn't
		return s
	}
	ids := []string{str("id"), str("copyof"), str("from")}
	if r.PathValue("action") == "save" {
		var beside bool
		if _ = json.Unmarshal(in["new"], &beside); !beside {
			ids = append(ids, adminSaveID(str))
		}
	}
	var saved []map[string]any
	for _, id := range ids {
		if id = strings.ToLower(strings.TrimSpace(id)); id == "" {
			continue
		}
		p, err := provider.Find(id)
		if err != nil || p == nil {
			if adminRemovedAccount(id) {
				adminError(w, http.StatusForbidden, strconv.Quote(id)+" is an account removed from magpie: add it again in the app first")
				return false
			}
			continue
		}
		low, ok := adminProviderFields(p)
		if !ok {
			adminError(w, http.StatusServiceUnavailable, "magpie couldn't read the provider "+strconv.Quote(id))
			return false
		}
		saved = append(saved, low)
	}
	if len(saved) == 0 {
		return true
	}
	for k, v := range in {
		if adminProviderFree[k] {
			continue
		}
		// one that can't be read (1e999, which the handler skips in a field
		// it doesn't know) isn't what the saved provider has
		var got any
		unread := json.Unmarshal(v, &got) != nil
		for _, old := range saved {
			if was, ok := old[k]; !unread && (ok && reflect.DeepEqual(was, got) || !ok && adminZero(got)) {
				continue
			}
			adminError(w, http.StatusForbidden, "the management API doesn't change a saved provider's "+strconv.Quote(k)+
				", as its saved keys would be sent with it: change it in the app or with `magpie provider`")
			return false
		}
	}
	return true
}

// adminSaveID is the id a save that isn't of a new provider goes under,
// which its body may leave out: the preset's then, which the handler looks
// up and lays the body over as if it was given, else what provider.Save
// makes of the name, whose provider it replaces. "" when that is a new
// one. str reads a field of the body.
func adminSaveID(str func(string) string) string {
	id, name := str("id"), str("name")
	if pr, err := provider.FromPreset(str("preset")); err == nil &&
		str("chat") == "" && str("responses") == "" && str("anthropic") == "" && str("gemini") == "" {
		id, name = cmp.Or(id, pr.ID), cmp.Or(name, pr.Name)
	}
	// a rename is saved under the id it had, a blank one too
	if from := str("from"); from != "" {
		id = from
	}
	if id = strings.TrimSpace(id); id != "" {
		return id
	}
	id = provider.Slug(strings.TrimSpace(name))
	if p, err := provider.Find(id); err == nil && p.ID != id {
		return "" // one of that name under another id stays as it is
	}
	return id
}

// adminRemovedAccount is whether id is an account the user removed from
// magpie. provider.Find doesn't find it, but what is saved under it is kept,
// its proxies too, for when the user adds it again.
func adminRemovedAccount(id string) bool {
	return slices.ContainsFunc(provider.Hidden(), func(p provider.Provider) bool { return p.ID == id })
}

// adminProviderFields is a saved provider as JSON, its field names
// lower-cased.
func adminProviderFields(p *provider.Provider) (map[string]any, bool) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, false
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil, false
	}
	low := make(map[string]any, len(m))
	for k, v := range m {
		low[strings.ToLower(k)] = v
	}
	return low, true
}

// adminZero is whether a JSON value says nothing: null, "", false, 0, []
// or {}, as a field the saved provider leaves out (omitempty) reads.
func adminZero(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case bool:
		return !v
	case float64:
		return v == 0
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}
	return false
}

// adminProviderFree are the provider actions' fields, lower-cased, that
// change nothing about where a provider's requests go or what goes with
// them: which provider, its name and picture, a key of the caller's own,
// its models and their settings, routing among its keys, limits, retries
// and rests, prices and spend, how a reply is read, dropping a saved
// secret, and the actions' own parameters. Any field not listed must be
// what the saved provider has (adminKeepsWhereKeysGo).
var adminProviderFree = map[string]bool{
	"id": true, "copyof": true, "from": true, "new": true, "first": true,
	"name": true, "icon": true, "iconfrom": true, "key": true, "keyname": true,
	"keyweight": true, "keyplan": true,

	"models": true, "model": true, "modelname": true, "efforts": true, "images": true,
	"byhand": true, "modelprefs": true, "outputs": true, "compacts": true, "detectmodels": true,
	"picked": true, "allow": true, "offered": true, "alias": true, "typed": true,
	"nomodels": true, "bestinfamily": true, "freeonly": true, "listoff": true,
	"fallback": true, "accountmodels": true, "accountmodelsall": true,

	"routing": true, "affinity": true, "sink": true, "usefirst": true, "nostandin": true,
	"accountorder": true, "accountweights": true, "accountconcurrency": true,
	"account": true, "agent": true, "allkeys": true, "weight": true,

	"maxconcurrency": true, "maxaccounts": true, "queuelimit": true, "queuewait": true,
	"noqueue": true, "firsttoken": true, "maxrpm": true, "maxsessions": true,
	"windowrequests": true, "windowminutes": true,
	"maximages": true, "imageside": true, "limit": true, "ratewindows": true,
	"limitrestoff": true, "raterestoff": true, "limitrestcap": true, "retryinplaceoff": true,
	"retrycount": true, "retrycodes": true, "passcodes": true, "restcap": true,
	"quotarest": true, "quotaresetat": true, "hours": true,

	"pricerate": true, "topuprate": true, "ratereadhours": true, "countfree": true,
	"billing": true, "cap": true, "window": true, "windows": true, "amount": true,
	"spend": true, "period": true, "tokens": true, "balance": true, "currency": true, "refill": true,
	"expiring": true, "nobalanceprobe": true,

	"streamoff": true, "streamonly": true, "passerrors": true, "replayreasoning": true,
	"nativecompaction": true, "imagefilesoff": true, "flex": true,
	"clearbalancetoken": true, "clearaccesskey": true, "clearsessiontoken": true,

	"test": true, "every": true, "as": true, "run": true, "remove": true,
}
