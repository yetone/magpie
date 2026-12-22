// Package settingsmcp is the tools of magpie's settings MCP server
// (gateway.SettingsMCPPath, `magpie mcp settings`): how magpie is set up,
// read with no key, token or sign-in in it, and the changes the Agents
// page's model pickers and Settings › Models make, through the same saves
// (agent.Pick, settingsapi.Apply), as `magpie <agent> <model>` and
// `magpie settings set` make them.
//
// What it never does: read or write a key, token, cookie or proxy
// password; add, remove, sign in or out of a provider or account; move a
// subscription; change a gateway key or a routing group; connect an
// agent to magpie or take it out. Those stay in the window and the CLI,
// where the user sees what they do.
package settingsmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
)

func init() { gateway.SettingsMCP = tools{} }

const (
	getConfigTool     = "get_config"
	listModelsTool    = "list_models"
	listSettingsTool  = "list_settings"
	setSettingTool    = "set_setting"
	setAgentModelTool = "set_agent_model"
)

// Hidden are the settings whose values are never read here: a proxy's
// address may carry its password, OpenTelemetry's headers a token, and
// the words to mask are the user's secrets by design.
var Hidden = []string{"proxy", "pluginProxy", "updateProxy", "syncProxy", "otel", "redactWords"}

// Writable are the settings set_setting changes, each with what it is:
// Settings › Models' choices, which the gateway reads on each request and
// which need nothing of the window's (its Dock, fonts, tray menu, alerts
// and update checks follow the others). Every other setting of
// settingsapi.Keys is read only here.
var Writable = map[string]string{
	"replyModel":       "how a reply names the model that wrote it",
	"retryAfterCap":    "the most seconds a Retry-After passed on to an agent says, unset to pass it as it is",
	"keepHeldAfter":    "seconds a held stream waits before its agent is sent the stream's 200 and kept alive, -1 never, unset for 3",
	"retryCount":       "how many times a failed request is asked again in place, 0 to 10, unset for magpie's own",
	"retryCodes":       "the HTTP statuses a failed request is asked again at, as \"429, 500-599\", empty for magpie's own",
	"passCodes":        "the HTTP statuses handed to the agent at once, never asked again, as \"400-403\"",
	"vision":           "the model that describes an image to a model that can't see: a model id, \"off\", or empty for magpie's pick",
	"visionEffort":     "how hard the image recognition model thinks, empty for thinking off where the model can go without",
	"translate":        "the model the Plugins page's and the Library's listings are translated with: a model id, \"off\" to show them as written, or empty for magpie's pick, which the user is asked for first",
	"groupDraft":       "the model that drafts routing groups from a description: a model id, or empty for magpie's pick",
	"groupDraftEffort": "how hard the model that drafts routing groups thinks, empty for thinking off where the model can go without",
	"imageGen":         "the model an image request that names none is drawn with: a model id, \"off\", or empty for magpie's pick",
	"videoGen":         "the model a video request that names none is made with, empty for magpie's pick",
	"speechToText":     "the model speech is turned into text with when a request names none (voice input, dictation, /v1/audio/transcriptions): a model id, \"off\", or empty for magpie's pick",
	"textToSpeech":     "the model text is read aloud with when a request names none (read-aloud, /v1/audio/speech): a model id, \"off\", or empty for magpie's pick",
	"imageTimeout":     "minutes a vendor is given to draw an image, 0 for the default",
	"imageResolution":  "the resolution an image is drawn at when the request names no size, empty for the model's own",
	"classifyTimeout":  "seconds a routing group's classifier is given, 0 for the default",
	"groupSink":        "whether a routing group sends a request on past a member that is busy, for groups that say nothing of their own",
	"groupFirstToken":  "seconds a group member may take to its first token, 0 to wait, for groups that say nothing of their own",
	"groupPatience":    "seconds a request is kept while every member of a group is busy, 0 for the default, -1 for off",
	"fallback":         "where every provider's requests go on to, in order, once the provider and its own fallbacks can't take them: model ids and routing groups (group/<id>) from list_models",
	"searcher":         "the provider or model a model that can't search the web is searched for with, \"off\" for search APIs only, empty for magpie's pick",
	"searcherThen":     "the searchers tried next, in order, when the first fails",
	"searcherEffort":   "how hard the searcher's model thinks, empty for none",
	"searchFirst":      "what is searched with first when both a provider and a search API can",
}

type tools struct{}

func (tools) Tools() []any {
	read := map[string]any{"readOnlyHint": true, "openWorldHint": false}
	write := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	return []any{
		map[string]any{
			"name":        getConfigTool,
			"title":       "How magpie is set up",
			"description": "The agents on this computer and the models each is on, the providers with their models and accounts counted, and the routing groups. No key, token or sign-in is in it.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
			"annotations": read,
		},
		map[string]any{
			"name":        listModelsTool,
			"title":       "Models",
			"description": "The models agents can be put on: each one's id (what set_agent_model and the model settings take), name, effort levels, context window and whether it takes images. Routing groups are listed as group/<id> or auto/<name>.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "Only models whose id or name has these words"},
				"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 500, "default": 100, "description": "How many to give at most"},
			}},
			"annotations": read,
		},
		map[string]any{
			"name":        listSettingsTool,
			"title":       "Settings",
			"description": "Every setting: its key, type, value now, default, choices, and whether set_setting can change it. A setting that can hold a password or the user's private words shows (hidden).",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "Only settings whose key has these letters"},
			}},
			"annotations": read,
		},
		map[string]any{
			"name":  setSettingTool,
			"title": "Change a setting",
			"description": "Sets one of the model and routing settings list_settings marks writable, checked and saved as the Settings page saves it. Only when the user asks for the change. " +
				"value is the setting's JSON (a string, number, true/false or list); null puts it back to its default.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
				"key":   map[string]any{"type": "string", "description": "The setting's key, as list_settings gives it"},
				"value": map[string]any{"description": "The value, or null for the default"},
			}, "required": []string{"key", "value"}},
			"annotations": write,
		},
		map[string]any{
			"name":  setAgentModelTool,
			"title": "Put an agent on a model",
			"description": "Sets a model or effort field of an agent that is connected to magpie, as the Agents page's picker does: a model field to one of the models list_models gives, an effort field to one of its levels. Only when the user asks for the change. " +
				"The agent may need a restart to read it; the answer says so.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
				"agent": map[string]any{"type": "string", "description": "The agent's id, as get_config gives it"},
				"field": map[string]any{"type": "string", "description": "The field's key, as get_config gives it (model when not given)"},
				"value": map[string]any{"type": "string", "description": "A model id from list_models, or an effort level"},
			}, "required": []string{"agent", "value"}},
			"annotations": write,
		},
	}
}

func (tools) Call(ctx context.Context, name string, args json.RawMessage) (string, error) {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	switch name {
	case getConfigTool:
		return asJSON(config())
	case listModelsTool:
		var in struct {
			Query string `json:"query"`
			Limit flexInt
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "", fmt.Errorf("the arguments don't read: %v", err)
		}
		return asJSON(models(in.Query, int(in.Limit)))
	case listSettingsTool:
		var in struct {
			Query string `json:"query"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "", fmt.Errorf("the arguments don't read: %v", err)
		}
		rows, err := settingRows(in.Query)
		if err != nil {
			return "", err
		}
		return asJSON(rows)
	case setSettingTool:
		var in struct {
			Key   string          `json:"key"`
			Value json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "", fmt.Errorf("the arguments don't read: %v", err)
		}
		return setSetting(strings.TrimSpace(in.Key), in.Value)
	case setAgentModelTool:
		var in struct{ Agent, Field, Value string }
		if err := json.Unmarshal(args, &in); err != nil {
			return "", fmt.Errorf("the arguments don't read: %v", err)
		}
		return setAgentModel(strings.TrimSpace(in.Agent), strings.TrimSpace(in.Field), strings.TrimSpace(in.Value))
	}
	return "", fmt.Errorf("no tool %q", name)
}

func asJSON(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", " ")
	return string(b), err
}

// flexInt is a count given as a number or a string of one.
type flexInt int

func (n *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		return nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return fmt.Errorf("limit is a whole number, not %s", b)
	}
	*n = flexInt(v)
	return nil
}

// Config is get_config's answer.
type Config struct {
	Agents    []Agent    `json:"agents"`
	Providers []Provider `json:"providers"`
	Groups    []Group    `json:"groups"`
	// Unread is why the providers couldn't be read, when they couldn't
	Unread string `json:"unread,omitempty"`
}

// Agent is an agent found on this computer.
type Agent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Wired bool   `json:"connected"`
	// Fields are the agent's model and effort fields, with what each is
	// set to ("" is the agent's default) and whether set_agent_model
	// changes it
	Fields []AgentField `json:"fields,omitempty"`
}

type AgentField struct {
	Key      string `json:"key"`
	Label    string `json:"label,omitempty"`
	Value    string `json:"value"`
	Settable bool   `json:"settable"`
}

// Provider is a provider or subscription, with no key, token, header or
// account name of it.
type Provider struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // subscription, preset or custom
	Host     string   `json:"host,omitempty"`
	Off      bool     `json:"off,omitempty"`
	Accounts int      `json:"accounts"`
	Models   int      `json:"models"`
	Fallback []string `json:"fallback,omitempty"`
	Routing  string   `json:"routing,omitempty"`
	Problem  string   `json:"problem,omitempty"`
}

// Group is a routing group.
type Group struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Note     string   `json:"note,omitempty"`
	Members  []string `json:"members"`
	Routing  string   `json:"routing,omitempty"`
	Affinity string   `json:"affinity,omitempty"`
	Rules    int      `json:"rules,omitempty"`
}

func config() Config {
	c := Config{Agents: []Agent{}, Providers: []Provider{}, Groups: []Group{}}
	for _, a := range agent.Detected() {
		out := Agent{ID: a.ID, Name: a.Name, Wired: a.Wired()}
		vals := a.Values()
		for _, f := range a.Fields {
			if !shownField(f) || f.Quiet && vals[f.Key] == "" {
				continue
			}
			out.Fields = append(out.Fields, AgentField{Key: f.Key, Label: f.Label, Value: vals[f.Key], Settable: out.Wired && settable(f)})
		}
		c.Agents = append(c.Agents, out)
	}
	if err := provider.FileError(); err != nil {
		c.Unread = err.Error()
	}
	for _, p := range provider.All() {
		kind := "custom"
		switch {
		case p.Account != nil:
			kind = "subscription"
		case p.Preset != "":
			kind = "preset"
		}
		accounts := len(p.Keys)
		if p.Key != "" {
			accounts++
		}
		if p.Account != nil {
			accounts = len(p.AccountsOn())
		}
		c.Providers = append(c.Providers, Provider{
			ID: p.ID, Name: p.Name, Kind: kind, Host: bareHost(p.Host()), Off: p.Off,
			Accounts: accounts, Models: len(p.Exposed()), Fallback: p.Fallback, Routing: p.Routing, Problem: p.ListError(),
		})
	}
	for _, g := range provider.Groups() {
		c.Groups = append(c.Groups, Group{
			ID: g.Ref(), Name: g.Name, Note: g.Note, Members: g.Members,
			Routing: g.Routing, Affinity: g.Affinity, Rules: len(g.Rules),
		})
	}
	return c
}

// bareHost is a host with any user and password a base URL had before it
// taken off.
func bareHost(h string) string {
	if i := strings.LastIndex(h, "@"); i >= 0 {
		h = h[i+1:]
	}
	return h
}

// secretWord: a field whose key says it holds a secret or a sign-in is
// never read here, whatever agent it is of.
func secretWord(key string) bool {
	k := strings.ToLower(key)
	for _, w := range []string{"key", "secret", "token", "login", "account", "password", "cookie", "auth"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// effortField: the field is a thinking level.
func effortField(f agent.Field) bool {
	k := strings.ToLower(f.Key)
	return k == "effort" || strings.HasSuffix(k, "_effort") || strings.HasSuffix(k, " effort")
}

// modelField: the field is a model, by its key.
func modelField(f agent.Field) bool {
	k := strings.ToLower(f.Key)
	return k == "model" || strings.Contains(k, "model") || slices.Contains([]string{"small", "subagent", "planner", "advisor"}, k)
}

// shownField: get_config gives the field's value.
func shownField(f agent.Field) bool {
	return !secretWord(f.Key) && (modelField(f) || effortField(f))
}

// settable: set_agent_model changes the field. The user's own settings
// of the agent (Own), a field a pick rewires the agent by (Rewire) and one
// with no picker are not.
func settable(f agent.Field) bool {
	return shownField(f) && !f.Own && f.Rewire == nil && f.Options != nil
}

// Model is one model list_models gives.
type Model struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
	Context int      `json:"context,omitempty"`
	Images  bool     `json:"images,omitempty"`
	Group   bool     `json:"group,omitempty"`
}

// Models is list_models' answer.
type Models struct {
	Models []Model `json:"models"`
	// More is how many more matched than were given
	More int `json:"more,omitempty"`
}

func models(query string, limit int) Models {
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)
	words := strings.Fields(strings.ToLower(query))
	out := Models{Models: []Model{}}
	for _, e := range provider.Catalog() {
		hay := strings.ToLower(e.ID + " " + e.Name)
		if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
			continue
		}
		if len(out.Models) == limit {
			out.More++
			continue
		}
		out.Models = append(out.Models, Model{ID: e.ID, Name: e.Name, Efforts: e.Efforts, Context: e.Context, Images: e.Images, Group: e.Group != ""})
	}
	return out
}

// Setting is one setting list_settings gives.
type Setting struct {
	Key      string   `json:"key"`
	Type     string   `json:"type"`
	Value    any      `json:"value"`
	Default  any      `json:"default,omitempty"`
	Choices  []string `json:"choices,omitempty"`
	Writable bool     `json:"writable"`
	What     string   `json:"what,omitempty"`
}

const hiddenValue = "(hidden)"

func settingRows(query string) ([]Setting, error) {
	cur, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	def := settings.Defaults()
	q := strings.ToLower(strings.TrimSpace(query))
	rows := []Setting{}
	for _, k := range settingsapi.Keys {
		if q != "" && !strings.Contains(strings.ToLower(k), q) {
			continue
		}
		f, _ := settingsapi.Field(k)
		row := Setting{Key: k, Type: typeWord(f.Type), Choices: settingsapi.Choices[k], What: Writable[k]}
		_, row.Writable = Writable[k]
		if slices.Contains(Hidden, k) {
			row.Value = hiddenValue
		} else {
			row.Value, _ = settingsapi.Value(cur, k)
			row.Default, _ = settingsapi.Value(def, k)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func typeWord(t reflect.Type) string {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int64, reflect.Int32, reflect.Float64, reflect.Float32:
		return "number"
	case reflect.String:
		return "string"
	case reflect.Slice:
		if t.Elem().Kind() == reflect.String {
			return "list of strings"
		}
	}
	return "JSON"
}

// setSetting saves key as value says, or as its default for null, as
// `magpie settings set` and `reset` save it (settingsapi.Apply): every
// other setting stays as it is, and a value that doesn't check out
// writes nothing.
func setSetting(key string, value json.RawMessage) (string, error) {
	if _, ok := Writable[key]; !ok {
		if settingsapi.Known(key) {
			return "", fmt.Errorf("%s is changed in magpie's Settings, not here: nothing was changed", key)
		}
		return "", fmt.Errorf("no setting %q (list_settings names them): nothing was changed", key)
	}
	f, _ := settingsapi.Field(key)
	cur, err := settings.LoadChecked()
	if err != nil {
		return "", fmt.Errorf("magpie's settings can't be read (%v): nothing was changed", err)
	}
	was, _ := settingsapi.Value(cur, key)
	value = json.RawMessage(strings.TrimSpace(string(value)))
	if len(value) == 0 || string(value) == "null" {
		d, _ := settingsapi.Value(settings.Defaults(), key)
		b, err := json.Marshal(d)
		if err != nil {
			return "", err
		}
		if string(b) == "null" && f.Type.Kind() == reflect.Slice {
			b = []byte("[]")
		}
		value = b
	} else {
		v, err := typed(key, f.Type, value)
		if err != nil {
			return "", fmt.Errorf("%w: nothing was changed", err)
		}
		value = v
	}
	body, err := settingsapi.Body(cur, key, value)
	if err != nil {
		return "", err
	}
	if _, _, err := settingsapi.Apply(body, false); err != nil {
		return "", fmt.Errorf("%w: nothing was changed", err)
	}
	now, _ := settingsapi.Value(settings.Load(), key)
	return asJSON(map[string]any{"key": key, "was": was, "now": now})
}

// typed is value as the JSON a setting of type t is saved as: a switch
// given as "on" or "off" and a number given as a string read as such,
// anything else as it is, held to t.
func typed(key string, t reflect.Type, value json.RawMessage) (json.RawMessage, error) {
	base := t
	if base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	var s string
	if base.Kind() != reflect.String && json.Unmarshal(value, &s) == nil {
		s = strings.TrimSpace(s)
		switch base.Kind() {
		case reflect.Bool:
			switch strings.ToLower(s) {
			case "on", "true", "yes":
				value = json.RawMessage("true")
			case "off", "false", "no":
				value = json.RawMessage("false")
			}
		case reflect.Int, reflect.Int64, reflect.Int32, reflect.Float64, reflect.Float32:
			if _, err := strconv.ParseFloat(s, 64); err == nil {
				value = json.RawMessage(s)
			}
		case reflect.Slice:
			list := []string{}
			for v := range strings.SplitSeq(s, ",") {
				if v = strings.TrimSpace(v); v != "" {
					list = append(list, v)
				}
			}
			value, _ = json.Marshal(list)
		}
	}
	v := reflect.New(t)
	dec := json.NewDecoder(strings.NewReader(string(value)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v.Interface()); err != nil || dec.More() {
		return nil, fmt.Errorf("%s is a %s, not %s", key, typeWord(t), value)
	}
	return json.Marshal(v.Elem().Interface())
}

// setAgentModel sets an agent's model or effort field as the Agents
// page's picker does (agent.Pick), held to what keeps the agent on
// magpie: a model of magpie's catalog, or one of the field's levels. An
// agent not connected isn't connected here, and nothing is put back to
// the agent's own default, which can take magpie out of it.
func setAgentModel(id, key, value string) (string, error) {
	if id == "" {
		return "", errors.New("say which agent (get_config gives their ids): nothing was changed")
	}
	a, err := agent.Find(id)
	if err != nil {
		return "", fmt.Errorf("%v: nothing was changed", err)
	}
	if key == "" {
		key = "model"
	}
	f := a.Field(key)
	if f == nil || !settable(*f) {
		var keys []string
		for _, f := range a.Fields {
			if settable(f) {
				keys = append(keys, f.Key)
			}
		}
		if len(keys) == 0 {
			return "", fmt.Errorf("%s has no field that is set here: nothing was changed", a.Name)
		}
		return "", fmt.Errorf("%s's %q isn't set here (these are: %s): nothing was changed", a.Name, key, strings.Join(keys, ", "))
	}
	if !a.Wired() {
		return "", fmt.Errorf("%s isn't connected to magpie: it is connected on magpie's Agents page, and nothing was changed", a.Name)
	}
	if value == "" || strings.EqualFold(value, "default") {
		return "", fmt.Errorf("a value is needed: putting %s's %s back to its own default is done on magpie's Agents page, and nothing was changed", a.Name, f.Label)
	}
	opts := a.Picks(*f, a.Values())
	if effortField(*f) {
		if !slices.ContainsFunc(opts, func(o agent.Option) bool { return o.Value != "" && o.Value == value }) {
			var levels []string
			for _, o := range opts {
				if o.Value != "" {
					levels = append(levels, o.Value)
				}
			}
			return "", fmt.Errorf("%q isn't one of %s's %s levels (%s): nothing was changed", value, a.Name, f.Label, strings.Join(levels, ", "))
		}
	} else {
		spelled, err := a.Spell(f.Key, value)
		if err != nil {
			return "", fmt.Errorf("%v: nothing was changed", err)
		}
		bare := strings.TrimPrefix(value, "magpie/")
		if !slices.ContainsFunc(opts, func(o agent.Option) bool {
			return o.Ref != "" && (o.Value == spelled || o.Ref == bare)
		}) {
			return "", fmt.Errorf("%q isn't one of magpie's models offered to %s (list_models gives them): nothing was changed", value, a.Name)
		}
		value = spelled
	}
	before := f.Get()
	if err := a.Pick(f.Key, value); err != nil {
		return "", fmt.Errorf("%v: nothing was changed", err)
	}
	out := map[string]any{"agent": a.ID, "field": f.Key, "was": before, "now": f.Get()}
	if a.Notice != nil && !f.Live {
		if n := a.Notice(); n != "" {
			out["notice"] = n
		}
	}
	return asJSON(out)
}
