package provider

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// nexusTestRow is a row as /v1/serverless/models gives it: named by the
// model's path, and with no tags on a Flex one.
func nexusTestRow(model, mode, display, more string) string {
	row := fmt.Sprintf(`{"id":"accounts/fireworks/models/%s","display_name":"%s","serverless_mode":"%s"`,
		model, display, mode)
	if mode != "standard" && mode != "priority" && mode != "" {
		row += `,"usage_identifier":"accounts/fireworks/routers/` + model + "-" + mode + `"`
	}
	return row + more + "}"
}

const (
	nexusCoding   = `,"context_length":262144,"use_cases":["chat","coding"],"input_modalities":["text","image"],"output_modalities":["text"]`
	nexusTextOnly = `,"context_length":131072,"use_cases":["coding"],"input_modalities":["text"],"output_modalities":["text"]`
	nexusUntagged = `,"context_length":262144,"input_modalities":["text","image"],"output_modalities":["text"]`
	nexusChat     = `,"context_length":8192,"use_cases":["chat"],"input_modalities":["text"],"output_modalities":["text"]`
	nexusFree     = `{"nexusPlans":[{"tier":"PRO","state":"ACTIVE","allowModelChoice":true}]}`
	nexusHeld     = `{"nexusPlans":[{"tier":"PRO","state":"ACTIVE"}]}`
)

var (
	nexusGLM   = "accounts/fireworks/models/glm-5p3"
	nexusGLMs  = "accounts/fireworks/routers/glm-5p3-"
	nexusFlash = "accounts/fireworks/models/glm-5p3-flash"
	nexusDeep  = "accounts/fireworks/models/deepseek-v4p1-flash"
)

var nexusList = `{"data":[` + strings.Join([]string{
	nexusTestRow("glm-5p3", "standard", "GLM-5.3", nexusCoding+`,"aliases":["accounts/fireworks/routers/glm-latest"]`),
	nexusTestRow("glm-5p3", "priority", "GLM-5.3", nexusCoding),
	nexusTestRow("glm-5p3", "spot", "GLM-5.3", nexusCoding),
	nexusTestRow("glm-5p3", "flex", "GLM-5.3", nexusUntagged),
	nexusTestRow("glm-5p3", "flex-spot", "GLM-5.3", nexusUntagged),
	nexusTestRow("glm-5p3", "fast", "GLM-5.3", nexusCoding),
	nexusTestRow("glm-5p3-flash", "standard", "GLM 5.3 Flash", nexusTextOnly),
	nexusTestRow("glm-5p3-flash", "ultrafast", "GLM 5.3 Flash", nexusTextOnly),
	nexusTestRow("deepseek-v4p1-flash", "standard", "DeepSeek V4.1 Flash", nexusCoding),
	nexusTestRow("poet", "standard", "Poet", nexusChat),
	nexusTestRow("poet", "flex", "Poet", nexusUntagged),
	`{"id":"firerouter/auto","display_name":"FireRouter Auto","serverless_mode":"auto","usage_identifier":"auto"}`,
}, ",") + `]}`

var nexusAll = []string{
	"auto",
	nexusGLM,
	nexusGLMs + "flex",
	nexusGLMs + "fast",
	nexusFlash,
	"accounts/fireworks/routers/glm-5p3-flash-ultrafast",
	nexusDeep,
}

type nexusReply struct {
	status int
	body   string
}

// nexusFake answers as Fireworks' API does for a key: its account, its
// plan, and its coding catalog.
type nexusFake struct {
	mu           sync.Mutex
	plans        map[string]nexusReply
	pages        []nexusReply
	verifyStatus int
	failList     error
	asked        []string
}

func (f *nexusFake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *nexusFake) askedPaths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

func (f *nexusFake) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w := httptest.NewRecorder()
	w.Header().Set("Content-Type", "application/json")
	f.asked = append(f.asked, r.URL.Host+r.URL.Path)
	switch r.URL.Host {
	case "list.example.com":
		if r.URL.Path == "/models" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.WriteString(`{"data":[{"id":"custom/model","name":"Custom Model"}]}`)
			return w.Result(), nil
		}
	case "api.fireworks.ai":
		switch r.URL.Path {
		case "/verifyApiKey":
			if f.verifyStatus != 0 {
				w.WriteHeader(f.verifyStatus)
				return w.Result(), nil
			}
			w.Header().Set("x-fireworks-account-id", "accounts/acct-one")
			w.WriteHeader(http.StatusOK)
			return w.Result(), nil
		case "/v1/accounts/acct-one/nexusPlans":
			key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			reply, ok := f.plans[key]
			if !ok {
				reply = nexusReply{status: http.StatusNotFound}
			}
			if reply.status == 0 {
				reply.status = http.StatusOK
			}
			w.WriteHeader(reply.status)
			_, _ = w.WriteString(reply.body)
			return w.Result(), nil
		case "/v1/serverless/models":
			if f.failList != nil {
				return nil, f.failList
			}
			n := 0
			_, _ = fmt.Sscan(r.URL.Query().Get("pageToken"), &n)
			if n < 0 || n >= len(f.pages) {
				w.WriteHeader(http.StatusNotFound)
				return w.Result(), nil
			}
			reply := f.pages[n]
			if reply.status == 0 {
				reply.status = http.StatusOK
			}
			w.WriteHeader(reply.status)
			_, _ = w.WriteString(reply.body)
			return w.Result(), nil
		}
	}
	w.WriteHeader(http.StatusNotFound)
	return w.Result(), nil
}

func nexusOn(t *testing.T, f *nexusFake, keys ...string) Provider {
	t.Helper()
	keyLimitsHome(t)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = f
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	p, err := FromPreset("fireworks-nexus")
	if err != nil {
		t.Fatal(err)
	}
	p.ID, p.Key = "fireworks-nexus", keys[0]
	for _, k := range keys[1:] {
		p.Keys = append(p.Keys, KeyAccount{Key: k})
	}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func nexusModelByID(t *testing.T, ms []catalog.Model, id string) catalog.Model {
	t.Helper()
	for _, m := range ms {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("no model %s in %v", id, modelIDs(ms))
	return catalog.Model{}
}

// A Nexus key's list is what its plan lets it use: auto, and the coding
// models with their Ultra-fast, Fast and Flex modes when it may name one.
func TestNexusModels(t *testing.T) {
	for name, c := range map[string]struct {
		plans nexusReply
		free  bool
	}{
		"may choose":           {nexusReply{body: nexusFree}, true},
		"held to auto":         {nexusReply{body: nexusHeld}, false},
		"a team's, ending":     {nexusReply{body: `{"nexusPlans":[{"tier":"TEAMS","state":"CANCELING","allowModelChoice":true}]}`}, true},
		"unpaid":               {nexusReply{body: `{"nexusPlans":[{"tier":"PRO","state":"PAST_DUE","allowModelChoice":true}]}`}, false},
		"an old one before it": {nexusReply{body: `{"nexusPlans":[{"tier":"PRO","state":"ENDED"},{"tier":"PRO","state":"ACTIVE","allowModelChoice":true}]}`}, true},
		"ended":                {nexusReply{body: `{"nexusPlans":[{"tier":"PRO","state":"ENDED","allowModelChoice":true}]}`}, false},
		"enterprise":           {nexusReply{body: `{"nexusPlans":[{"tier":"ENTERPRISE","state":"ACTIVE"}]}`}, true},
		"in small letters":     {nexusReply{body: `{"nexusPlans":[{"tier":"pro","state":"ACTIVE"}]}`}, false},
		"no plan":              {nexusReply{body: `{}`}, true},
		"no plan, 403":         {nexusReply{status: http.StatusForbidden}, true},
		"no plan, 404":         {nexusReply{status: http.StatusNotFound}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &nexusFake{
				plans: map[string]nexusReply{"k": c.plans},
				pages: []nexusReply{{body: nexusList}},
			}
			p := nexusOn(t, f, "k")
			ms, err := p.Fetch(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			want := nexusAll
			if !c.free {
				want = []string{"auto"}
			}
			if got := modelIDs(ms); !slices.Equal(got, want) {
				t.Fatalf("models %v; want %v", got, want)
			}
			if all, err := p.ListAll(t.Context()); err != nil || !slices.Equal(modelIDs(all), want) {
				t.Fatalf("ListAll %v, %v; want %v", modelIDs(all), err, want)
			}
			if ms[0].Context != 1_048_575 || ms[0].Output != 131_072 || !ms[0].Images {
				t.Errorf("auto: %+v", ms[0])
			}
			if !c.free {
				return
			}
			glm := nexusModelByID(t, ms, nexusGLM)
			if glm.Name != "GLM-5.3" || glm.Context != 262144 || !glm.Images {
				t.Errorf("GLM-5.3: %+v", glm)
			}
			flex := nexusModelByID(t, ms, nexusGLMs+"flex")
			if flex.Name != "GLM-5.3 (Flex)" || flex.Context != 262144 || !flex.Images {
				t.Errorf("GLM-5.3 Flex: %+v", flex)
			}
			fast := nexusModelByID(t, ms, nexusGLMs+"fast")
			if fast.Name != "GLM-5.3 (Fast)" || fast.Context != 262144 || !fast.Images {
				t.Errorf("GLM-5.3 Fast: %+v", fast)
			}
			ultra := nexusModelByID(t, ms, "accounts/fireworks/routers/glm-5p3-flash-ultrafast")
			if ultra.Name != "GLM 5.3 Flash (Ultra-fast)" || ultra.Context != 131072 || ultra.Images {
				t.Errorf("GLM 5.3 Flash Ultra-fast: %+v", ultra)
			}
			deep := nexusModelByID(t, ms, nexusDeep)
			if deep.Name != "DeepSeek V4.1 Flash" || deep.Context != 262144 || !deep.Images {
				t.Errorf("DeepSeek V4.1 Flash: %+v", deep)
			}
		})
	}
}

// A list that couldn't be read whole changes nothing, and its error doesn't
// name the account. On a plan now held to auto the user's other picks are set
// aside, and are back when it may choose again.
func TestNexusModelsKept(t *testing.T) {
	plans := map[string]nexusReply{"k": {body: nexusFree}}
	pages := []nexusReply{{body: nexusList}}
	f := &nexusFake{plans: plans, pages: pages}
	p := nexusOn(t, f, "k")
	p.Models = []string{"auto", nexusGLMs + "fast"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	next := func(token string) string {
		return strings.TrimSuffix(nexusList, "}") + `,"nextPageToken":"` + token + `"}`
	}
	for name, c := range map[string]struct {
		plans  nexusReply
		pages  []nexusReply
		fail   error
		verify int
	}{
		"plan refused":     {plans: nexusReply{status: http.StatusUnauthorized}},
		"plan busy":        {plans: nexusReply{status: http.StatusServiceUnavailable}},
		"plan unreadable":  {plans: nexusReply{body: "<html>"}},
		"plan not named":   {plans: nexusReply{body: `{"nexusPlans":[{"state":"ACTIVE"}]}`}},
		"list unreadable":  {plans: nexusReply{body: nexusFree}, pages: []nexusReply{{body: "<html>"}}},
		"half a list":      {plans: nexusReply{body: nexusFree}, pages: []nexusReply{{body: next("1")}, {body: "<html>"}}},
		"no end":           {plans: nexusReply{body: nexusFree}, pages: []nexusReply{{body: next("0")}}},
		"verify refused":   {plans: nexusReply{body: nexusFree}, verify: http.StatusForbidden},
		"list unreachable": {plans: nexusReply{body: nexusFree}, fail: errors.New("connection refused")},
	} {
		if c.pages == nil { // a list is there: it is the plan that stops it
			c.pages = pages
		}
		f.set(func() {
			plans["k"] = c.plans
			f.pages = c.pages
			f.failList = c.fail
			f.verifyStatus = c.verify
		})
		if ms, err := p.Fetch(t.Context()); err == nil || strings.Contains(err.Error(), "acct-one") {
			t.Errorf("%s: %v, %v", name, modelIDs(ms), err)
		}
		if ms, _, _ := catalog.Live(p.ID); !slices.Equal(modelIDs(ms), nexusAll) {
			t.Errorf("%s: kept %v", name, modelIDs(ms))
		}
	}
	for _, c := range []struct {
		plans       string
		lists, pick []string
	}{
		{nexusHeld, []string{"auto"}, []string{"auto"}},
		{nexusFree, nexusAll, []string{"auto", nexusGLMs + "fast"}},
	} {
		f.set(func() {
			plans["k"] = nexusReply{body: c.plans}
			f.pages = []nexusReply{{body: nexusList}}
			f.failList = nil
			f.verifyStatus = 0
		})
		if ms, err := p.Fetch(t.Context()); err != nil || !slices.Equal(modelIDs(ms), c.lists) {
			t.Errorf("listed %v, %v; want %v", modelIDs(ms), err, c.lists)
		}
		if q, err := Find(p.ID); err != nil || !slices.Equal(q.Models, c.pick) {
			t.Errorf("picked %v, %v; want %v", q.Models, err, c.pick)
		}
	}
}

// Every page is read, by either name of its token; a list with no tags at
// all is listed whole.
func TestNexusModelPages(t *testing.T) {
	p := nexusOn(t, &nexusFake{
		plans: map[string]nexusReply{"k": {body: nexusFree}},
		pages: []nexusReply{
			{body: `{"data":[` + nexusTestRow("a", "standard", "A", nexusUntagged) + `],"nextPageToken":"1"}`},
			{body: `{"data":[` + nexusTestRow("b", "standard", "B", nexusUntagged) + `],"next_page_token":"2"}`},
			{body: `{"data":[` + nexusTestRow("a", "flex", "A", nexusUntagged) + `],"nextPageToken":""}`},
		},
	}, "k")
	ms, err := p.Fetch(t.Context())
	want := []string{"auto", "accounts/fireworks/models/a", "accounts/fireworks/models/b", "accounts/fireworks/routers/a-flex"}
	if err != nil || !slices.Equal(modelIDs(ms), want) {
		t.Fatalf("%v, %v; want %v", modelIDs(ms), err, want)
	}
}

// Two keys on different plans: each model is asked for with the keys that
// may use it.
func TestNexusModelsTwoKeys(t *testing.T) {
	p := nexusOn(t, &nexusFake{
		plans: map[string]nexusReply{"held": {body: nexusHeld}, "free": {body: nexusFree}},
		pages: []nexusReply{{body: nexusList}},
	}, "held", "free")
	ms, err := p.Fetch(t.Context())
	if err != nil || len(ms) != len(nexusAll) {
		t.Fatalf("%v, %v; want %v", modelIDs(ms), err, nexusAll)
	}
	for _, m := range ms {
		if held := slices.Contains(m.Keys, keyID("held")); held != (m.ID == "auto") || !slices.Contains(m.Keys, keyID("free")) {
			t.Errorf("%s is asked for with %v", m.ID, m.Keys)
		}
	}
}

// The user's own Models URL is asked, and a relay's address with the
// relay's key; neither tells Fireworks' API anything.
func TestNexusModelsElsewhere(t *testing.T) {
	for name, change := range map[string]func(*Provider){
		"a Models URL": func(p *Provider) { p.ModelsURL = "https://list.example.com/models" },
		"a relay":      func(p *Provider) { p.Chat, p.Responses, p.Anthropic = "https://relay.example.com/v1", "", "" },
		"half a relay": func(p *Provider) { p.Responses = "https://relay.example.com/v1" },
	} {
		t.Run(name, func(t *testing.T) {
			f := &nexusFake{
				plans: map[string]nexusReply{"k": {body: nexusFree}},
				pages: []nexusReply{{body: nexusList}},
			}
			p := nexusOn(t, f, "k")
			change(&p)
			ms, err := p.Fetch(t.Context())
			if name == "a Models URL" {
				if err != nil || !slices.Equal(modelIDs(ms), []string{"custom/model"}) {
					t.Fatalf("Models URL: %v, %v", modelIDs(ms), err)
				}
			}
			for _, at := range f.askedPaths() {
				if strings.Contains(at, "acct-one") || strings.HasSuffix(at, "/verifyApiKey") || strings.HasSuffix(at, "/v1/serverless/models") {
					t.Errorf("Fireworks was asked for %s", at)
				}
			}
		})
	}
}
