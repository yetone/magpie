package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/probelog"
	"github.com/yetone/magpie/internal/steady"
)

// The models of Amazon Bedrock that its preset doesn't name yet. The
// preset's are given by hand, as bedrock-runtime has no list to ask, so
// one AWS launched since wasn't there until magpie's next release (kun-qian
// #11158). Bedrock's control plane has the list
// (ListFoundationModels, ListInferenceProfiles), which an account may be
// refused; until it answered, models.dev's, as last read, stands in.
//
// They come after the preset's and are served only where the user's picks
// take in what is newly listed, a rule of theirs matches one, or under
// Best in family beside the preset's own: with nothing picked the same
// models are served as before.

// bedrockFamily is a family of models AWS documents on one of the APIs
// magpie asks bedrock-runtime by.
type bedrockFamily struct {
	re *lazyre.RE
	// api is where its models are asked, as APIFor has it.
	api Protocol
	// from is the first version of it that api serves, whose major and
	// minor numbers re's last two groups are; 0 for every one re matches.
	from [2]int
	// profile: bedrock-runtime serves it by an inference profile alone
	// (global.openai.gpt-6.2-sol). Its id without one is Mantle's.
	profile bool
}

// bedrockFamilies are the families of models AWS's "API compatibility by
// model" says bedrock-runtime serves on the API each is asked by, for
// every customer and at the account's default settings
// (docs.aws.amazon.com/bedrock/latest/userguide/models-api-compatibility.html
// and each model's card, read 2026-12-24). A model of any other family is
// left out: which API it takes isn't known, and a row that only answers
// with an error is worse than a missing one. So are, by name: GPT-5.5 and
// 5.4 and Grok 4.3, which Mantle alone serves; GLM 5.3 and 5.4, for
// eligible customers; Claude Fable 5, which Fable 5.1 took over from and
// needs the data retention mode (bedrockReviewed); Claude Mythos, for
// organizations Anthropic approved; the Claude before Opus 4.7, Sonnet 5
// and Haiku 4.5, which aren't on /anthropic/v1/messages.
var bedrockFamilies = []bedrockFamily{
	{re: lazyre.New(`^anthropic\.claude-opus-(\d{1,2})(?:-(\d{1,2}))?` + bedrockDated), api: Anthropic, from: [2]int{4, 7}},
	{re: lazyre.New(`^anthropic\.claude-sonnet-(\d{1,2})(?:-(\d{1,2}))?` + bedrockDated), api: Anthropic, from: [2]int{5, 0}},
	{re: lazyre.New(`^anthropic\.claude-haiku-(\d{1,2})(?:-(\d{1,2}))?` + bedrockDated), api: Anthropic, from: [2]int{4, 5}},
	{re: lazyre.New(`^anthropic\.claude-fable-(\d{1,2})(?:-(\d{1,2}))?` + bedrockDated), api: Anthropic, from: [2]int{5, 1}},
	{re: lazyre.New(`^openai\.gpt-(\d+)(?:\.(\d+))?-(?:astra|sol|terra|luna)$`), api: Responses, from: [2]int{5, 6}, profile: true},
	{re: lazyre.New(`^amazon\.ergo-(\d+)(?:\.(\d+))?$`), api: Chat, from: [2]int{1, 0}, profile: true},
	{re: lazyre.New(`^xai\.grok-(\d+)(?:\.(\d+))?$`), api: Chat, from: [2]int{4, 6}, profile: true},
	{re: lazyre.New(`^moonshotai\.kimi-k(\d+)(?:\.(\d+))?$`), api: Chat, from: [2]int{3, 0}, profile: true},
	{re: lazyre.New(`^(?:moonshotai\.kimi-k2\.5|zai\.glm-(?:4\.7|4\.7-flash|5)|openai\.gpt-oss-(?:120b|20b)-1:0)$`), api: Chat},
	{re: lazyre.New(`^(?:minimax\.minimax-m2(?:\.\d+)?|deepseek\.v3(?:\.\d+)?(?:-v\d+:\d+)?)$`), api: Chat},
	{re: lazyre.New(`^mistral\.(?:mistral-large-3|devstral-2|magistral-small|ministral-3)-[a-z0-9-]+(?::\d+)?$`), api: Chat},
	{re: lazyre.New(`^(?:qwen\.qwen3|nvidia\.nemotron-(?:nano|super))-[a-z0-9-]+(?::\d+)?$`), api: Chat},
}

// bedrockDated ends a Claude's id: its day and Bedrock's own version.
const bedrockDated = `(?:-\d{8})?(?:-v\d+(?::\d+)?)?$`

// bedrockAPIOf is the API bedrock-runtime serves a model by, of its id in
// lowercase without a geography, and whether by an inference profile
// alone; "" when AWS's docs name none (bedrockFamilies).
func bedrockAPIOf(id string) (api Protocol, profile bool) {
	for _, f := range bedrockFamilies {
		m := f.re.FindStringSubmatch(id)
		if m == nil {
			continue
		}
		if f.from != [2]int{} {
			major, _ := strconv.Atoi(m[1])
			minor, _ := strconv.Atoi(m[2])
			if slices.Compare([]int{major, minor}, f.from[:]) < 0 {
				continue
			}
		}
		return f.api, f.profile
	}
	return "", false
}

// bedrockRow is one model id AWS's lists have in a Region.
type bedrockRow struct {
	ID string `json:"id"`
	// Name and Images are AWS's word, for a model models.dev doesn't have.
	Name   string `json:"name,omitempty"`
	Images bool   `json:"images,omitempty"`
}

// bedrockKept is what AWS last answered a provider, kept beside its other
// lists (bedrockPath).
type bedrockKept struct {
	// Host is the control plane asked, a Region's: another Region's
	// answer isn't this one's.
	Host  string    `json:"host"`
	Asked time.Time `json:"asked"`
	// Failed: the last ask got no answer. Models are the ones of the
	// last that did.
	Failed bool         `json:"failed,omitempty"`
	Models []bedrockRow `json:"models,omitempty"`
}

func bedrockPath(id string) string { return catalog.LivePath(id + ".bedrock") }

// readBedrock is what AWS answered the provider id at host, nil for none.
func readBedrock(id, host string) *bedrockKept {
	if id == "" || host == "" {
		return nil
	}
	k, err := filememo.Read("bedrock-new", bedrockPath(id), func(b []byte) (*bedrockKept, error) {
		k := &bedrockKept{}
		return k, json.Unmarshal(b, k)
	})
	if err != nil || k == nil || k.Host != host {
		return nil
	}
	return k
}

// takesNewBedrock reports whether p lists the models of Bedrock its preset
// doesn't name: a bedrock-runtime provider of the preset's, whose list the
// user neither switched off nor said the address or the catalog of.
func (p *Provider) takesNewBedrock() bool {
	return p.Preset == "bedrock" && p.ownList() && !p.ListsOff() && strings.TrimSpace(p.ModelsURL) == "" && len(p.Catalogs()) == 0
}

var bedrockRegion = lazyre.New(`^[a-z]{2}(?:-[a-z]+)+-\d$`)

// bedrockControl is the host of the control plane of the Region p asks:
// bedrock[-fips].{region}.amazonaws.com[.cn], made from the
// bedrock-runtime host every address of p's names. "" when one of them is
// anything else (a relay, a VPC endpoint, a proxy on this computer) or the
// user has p's connection go somewhere of their own: the key is AWS's
// alone, and AWS is only asked where p already asks it.
func (p *Provider) bedrockControl() string {
	if len(p.Resolve) > 0 || len(p.Addresses) > 0 || p.InsecureTLS || p.ServerPin != "" || p.ServerCA != "" || p.ClientCert != "" {
		return ""
	}
	host := ""
	for _, base := range []string{p.Chat, p.Responses, p.Anthropic} {
		if base = strings.TrimSpace(base); base == "" {
			continue
		}
		u, err := url.Parse(base)
		if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
			return ""
		}
		h := strings.ToLower(u.Hostname())
		region, service := bedrockHostScope(h)
		if service != "bedrock" || !bedrockRegion.MatchString(region) {
			return ""
		}
		h = strings.Replace(h, "bedrock-runtime", "bedrock", 1)
		if host != "" && h != host {
			return ""
		}
		host = h
	}
	return host
}

// bedrockGeos are the geographies of Bedrock's inference profiles, in the
// order one is taken for a model: the preset's global., then the narrowest
// of those AWS lists, which are the ones its Region may call.
var bedrockGeos = []string{"global.", "us-gov.", "eu.", "ca.", "jp.", "au.", "in.", "us.", "apac."}

// bedrockGeoNames end the name of a model under each geography, as
// models.dev's names of Bedrock's end.
var bedrockGeoNames = map[string]string{"global.": " (Global)", "us-gov.": " (GovCloud)", "eu.": " (EU)", "ca.": " (Canada)",
	"jp.": " (JP)", "au.": " (AU)", "in.": " (India)", "us.": " (US)", "apac.": " (APAC)"}

// splitBedrock is id, in lowercase, as its geography ("" for none) and the
// model's id without it. An ARN is read by what it ends in.
func splitBedrock(id string) (geo, bare string) {
	id = strings.ToLower(id[strings.LastIndex(id, "/")+1:])
	if b, ok := catalog.Unprofiled(id); ok {
		return strings.TrimSuffix(id, b), b
	}
	return "", id
}

// bedrockWhere is where the user has p's requests go, by the ids they
// ticked or typed: the geographies of those, and whether in the Region
// alone, by an id that has none though the model has profiles (profiled).
// Neither when they chose nothing, or a global. one as the preset's are.
// Someone who chose eu. isn't offered global. as if it were the same.
func (p *Provider) bedrockWhere(profiled func(bare string) bool) (geos []string, inRegion bool) {
	ids := slices.Clone(p.Models)
	for i, id := range ids {
		ids[i] = p.OwnModelID(id)
	}
	ids = append(ids, p.addedIDs()...)
	for _, id := range ids {
		switch geo, bare := splitBedrock(id); {
		case geo == "":
			inRegion = inRegion || profiled(bare)
		case !slices.Contains(geos, geo):
			geos = append(geos, geo)
		}
	}
	// a rule of theirs that names one (eu.anthropic.*) says so too
	for _, r := range slices.Concat(p.Match, p.AutoInclude) {
		r = strings.ToLower(strings.TrimPrefix(r, RegexpPrefix))
		r = strings.ReplaceAll(strings.TrimPrefix(strings.TrimPrefix(r, "(?i)"), "^"), `\.`, ".")
		if i := slices.IndexFunc(bedrockGeos, func(g string) bool { return strings.HasPrefix(r, g) }); i >= 0 && !slices.Contains(geos, bedrockGeos[i]) {
			geos = append(geos, bedrockGeos[i])
		}
	}
	if slices.Contains(geos, "global.") {
		return nil, false
	}
	return geos, inRegion
}

// newBedrock are the models p lists after its preset's: of AWS's answer,
// or, with none for p's Region, of the models.dev catalog on this
// computer. got is an answer just taken; nil for the one kept. What it
// gives is shared: only for reading.
func (p *Provider) newBedrock(got *bedrockKept) []catalog.Model {
	if !p.takesNewBedrock() {
		return nil
	}
	if got != nil && !got.Failed {
		return p.newBedrockOf(got)
	}
	host := p.bedrockControl()
	region, _ := bedrockHostScope(p.Host())
	key := strings.Join([]string{"bedrock-new", p.ID, host, region, strings.Join(p.Models, " "), strings.Join(p.addedIDs(), " "),
		strings.Join(p.Match, " "), strings.Join(p.AutoInclude, " ")}, "\x00")
	return keptOf(key, func() []catalog.Model { return p.newBedrockOf(readBedrock(p.ID, host)) })
}

func (p *Provider) newBedrockOf(got *bedrockKept) []catalog.Model {
	preset := Preset("bedrock").Models
	// what models.dev says of each model, under any of its geographies
	type known struct {
		listed, retired, profile bool
		released                 string
	}
	docs := map[string]known{}
	for _, m := range catalog.ProviderShared("amazon-bedrock") {
		geo, bare := splitBedrock(m.ID)
		k := docs[bare]
		k.listed, k.released = true, max(k.released, m.Released)
		k.retired = k.retired || catalog.Deprecated("amazon-bedrock", m.ID)
		k.profile = k.profile || geo != ""
		docs[bare] = k
	}
	answered := got != nil && len(got.Models) > 0
	// the ids each model has, by geography
	ids := map[string]map[string]bedrockRow{}
	put := func(r bedrockRow) {
		geo, bare := splitBedrock(r.ID)
		if ids[bare] == nil {
			ids[bare] = map[string]bedrockRow{}
		}
		ids[bare][geo] = r
	}
	if answered {
		for _, r := range got.Models {
			put(r)
		}
	} else {
		// by its profiles alone: which Region has a model's own id,
		// models.dev doesn't say
		for _, m := range catalog.ProviderShared("amazon-bedrock") {
			if geo, _ := splitBedrock(m.ID); geo != "" {
				put(bedrockRow{ID: m.ID})
			}
		}
	}
	has := map[string]bool{}
	named := map[string]bool{}
	for _, id := range preset {
		geo, bare := splitBedrock(id)
		has[id], named[bare] = true, true
		if geo != "" {
			k := docs[bare]
			k.profile = true
			docs[bare] = k
		}
	}
	geos, inRegion := p.bedrockWhere(func(bare string) bool {
		if has[bare] {
			// one the preset lists so: there was no profile to pick
			return false
		}
		for geo := range ids[bare] {
			if geo != "" {
				return true
			}
		}
		return docs[bare].profile
	})
	chosen := len(geos) > 0 || inRegion
	switch region, _ := bedrockHostScope(p.Host()); {
	case chosen:
	case answered:
		geos, inRegion = bedrockGeos, true
	case strings.HasPrefix(region, "us-gov-"):
		// AWS GovCloud (US) and AWS China have none of the global ones
		geos = []string{"us-gov."}
	case !strings.HasPrefix(region, "cn-"):
		geos = []string{"global."}
	}
	if inRegion {
		geos = append(slices.Clip(geos), "")
	}
	type found struct {
		m        catalog.Model
		listed   bool // models.dev has it
		released string
	}
	var out []found
	for bare, by := range ids {
		api, profile := bedrockAPIOf(bare)
		if api == "" || docs[bare].retired || !chosen && named[bare] {
			continue
		}
		for _, geo := range geos {
			r, ok := by[geo]
			if !ok || geo == "" && profile || has[r.ID] {
				continue
			}
			m := catalog.Model{ID: r.ID, Name: r.ID}
			if !docs[bare].listed {
				// launched since the catalog was read: AWS's word for it
				if r.Name != "" {
					m.Name = r.Name + bedrockGeoNames[geo]
				}
				if r.Images {
					v := true
					m.ImageInput, m.Images = &v, true
				}
			}
			out = append(out, found{m, docs[bare].listed, docs[bare].released})
			if !chosen {
				break
			}
		}
	}
	// the newest first: one models.dev doesn't have yet, then by its dates
	slices.SortFunc(out, func(a, b found) int {
		return cmp.Or(cmp.Compare(btoi(a.listed), btoi(b.listed)), cmp.Compare(b.released, a.released), cmp.Compare(a.m.ID, b.m.ID))
	})
	ms := make([]catalog.Model, len(out))
	for i, f := range out {
		ms[i] = f.m
	}
	return ms
}

// FoundOnBedrock are the ids of the models p lists after its preset's
// (newBedrock), its own ids.
func (p *Provider) FoundOnBedrock() map[string]bool {
	ms := p.newBedrock(nil)
	if len(ms) == 0 {
		return nil
	}
	out := make(map[string]bool, len(ms))
	for _, m := range ms {
		out[m.ID] = true
	}
	return out
}

// withoutFound is avail less the models found for Bedrock (FoundOnBedrock):
// what p served with nothing picked before there were any.
func (p *Provider) withoutFound(avail []catalog.Model) []catalog.Model {
	found := p.FoundOnBedrock()
	if len(found) == 0 {
		return avail
	}
	return slices.DeleteFunc(slices.Clone(avail), func(m catalog.Model) bool { return found[p.OwnModelID(m.ID)] })
}

// AWSMayRefuse reports whether model, on p, is one an account may not be
// served although it is listed: one Amazon Bedrock wants the account's
// data retention mode changed for (NeedsAWSReview), or one found for it
// that the user didn't pick, as AWS's list says what a Region has, not
// what an account is allowed. What magpie chooses by itself is such a one
// only when there is no other.
func (p *Provider) AWSMayRefuse(model string) bool {
	return p.NeedsAWSReview(model) || !slices.Contains(p.Models, model) && p.FoundOnBedrock()[p.OwnModelID(model)]
}

// bedrockAskFor is how long AWS is waited for with its lists: they come
// with a save or a connection test, which is the user waiting.
var bedrockAskFor = 6 * time.Second

// bedrockPages is how many pages of inference profiles are read, at a
// thousand each.
const bedrockPages = 10

// asksBedrock reports whether p's Region can be asked for its models: its
// host is AWS's own (bedrockControl) and there is a key to ask with.
func (p *Provider) asksBedrock() bool {
	return p.takesNewBedrock() && p.bedrockControl() != "" && (p.Key != "" || p.SignsWithAccessKey())
}

// askBedrock asks AWS which models p's Region has, with p's own key over
// p's own proxy; nil when it isn't to be asked (asksBedrock) or ctx ended.
// It takes bedrock:ListFoundationModels and bedrock:ListInferenceProfiles,
// which an account that may only ask models is refused: that is Failed, a
// line in the log and nothing else, no error of the provider's. The model
// list the preset gives and a chat both work without it.
func (p *Provider) askBedrock(ctx context.Context) *bedrockKept {
	if !p.asksBedrock() {
		return nil
	}
	host := p.bedrockControl()
	k := &bedrockKept{Host: host, Asked: time.Now()}
	// not a row of the Requests page: a refused one would be a red one each
	// day, for a list that isn't needed
	actx, cancel := context.WithTimeout(probelog.Taken(p.ownRequests(p.Via(ctx), probelog.KindList)), bedrockAskFor)
	defer cancel()
	var err error
	if k.Models, err = p.bedrockModels(actx, host); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		k.Failed = true
		log.Printf("%s: AWS gave no list of Bedrock's models at %s (%v); the ones magpie knows are listed", p.ID, host, err)
	}
	return k
}

// bedrockModels are the ids p's Region serves text by: of its foundation
// models (GET /foundation-models) those served on demand, and of its
// inference profiles (GET /inference-profiles) those of such a model.
func (p *Provider) bedrockModels(ctx context.Context, host string) ([]bedrockRow, error) {
	var fm struct {
		ModelSummaries []struct {
			ModelID                 string   `json:"modelId"`
			ModelName               string   `json:"modelName"`
			InputModalities         []string `json:"inputModalities"`
			OutputModalities        []string `json:"outputModalities"`
			InferenceTypesSupported []string `json:"inferenceTypesSupported"`
			ModelLifecycle          struct {
				Status string `json:"status"`
			} `json:"modelLifecycle"`
		} `json:"modelSummaries"`
	}
	if err := p.bedrockGet(ctx, "https://"+host+"/foundation-models", &fm); err != nil {
		return nil, err
	}
	var out []bedrockRow
	models := map[string]bedrockRow{}
	for _, m := range fm.ModelSummaries {
		if st := m.ModelLifecycle.Status; m.ModelID == "" || st != "" && st != "ACTIVE" ||
			len(m.OutputModalities) > 0 && !slices.Contains(m.OutputModalities, "TEXT") {
			continue
		}
		r := bedrockRow{ID: m.ModelID, Name: m.ModelName, Images: slices.Contains(m.InputModalities, "IMAGE")}
		models[strings.ToLower(m.ModelID)] = r
		if slices.Contains(m.InferenceTypesSupported, "ON_DEMAND") {
			out = append(out, r)
		}
	}
	q := url.Values{"maxResults": {"1000"}, "type": {"SYSTEM_DEFINED"}}
	for range bedrockPages {
		var ip struct {
			InferenceProfileSummaries []struct {
				InferenceProfileID string `json:"inferenceProfileId"`
				Status             string `json:"status"`
			} `json:"inferenceProfileSummaries"`
			NextToken string `json:"nextToken"`
		}
		if err := p.bedrockGet(ctx, "https://"+host+"/inference-profiles?"+q.Encode(), &ip); err != nil {
			return nil, err
		}
		for _, f := range ip.InferenceProfileSummaries {
			geo, bare := splitBedrock(f.InferenceProfileID)
			r, ok := models[bare]
			if geo == "" || !ok || f.Status != "" && f.Status != "ACTIVE" {
				continue
			}
			r.ID = f.InferenceProfileID
			out = append(out, r)
		}
		if ip.NextToken == "" {
			break
		}
		q.Set("nextToken", ip.NextToken)
	}
	slices.SortFunc(out, func(a, b bedrockRow) int { return cmp.Compare(a.ID, b.ID) })
	return slices.CompactFunc(out, func(a, b bedrockRow) bool { return a.ID == b.ID }), nil
}

// bedrockGet reads one answer of Bedrock's control plane into v. The key
// goes to u alone: an answer that sends it on is an answer without a list.
// The error says the status and not AWS's sentence, which names the
// account.
func (p *Provider) bedrockGet(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if p.SignsWithAccessKey() {
		if err := p.signAWS(req, nil); err != nil {
			return err
		}
	} else {
		req.Header.Set("Authorization", "Bearer "+p.Key)
	}
	c := &http.Client{Transport: http.DefaultClient.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(v)
}

// saveBedrock keeps what AWS answered the provider id. An ask that failed
// leaves the models the last one at that host gave.
func saveBedrock(id string, k *bedrockKept) error {
	old := readBedrock(id, k.Host)
	if k.Failed && old != nil {
		k.Models = old.Models
	}
	path := bedrockPath(id)
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := steady.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	if old != nil && slices.Equal(old.Models, k.Models) || old == nil && len(k.Models) == 0 {
		// the same models, asked again: nobody builds a list anew for it
		filememo.Look(path)
		return nil
	}
	catalog.Touched()
	return nil
}

// refreshNewBedrock asks AWS for p's models and keeps the answer, for a
// saved provider's fetch (fetchList).
func (p *Provider) refreshNewBedrock(ctx context.Context) {
	if p.ID == "" {
		return
	}
	if k := p.askBedrock(ctx); k != nil {
		if err := saveBedrock(p.ID, k); err != nil {
			log.Println(p.ID + ": " + err.Error())
		}
	}
}

// bedrockEvery is how often the gateway asks AWS by itself which models
// there are, where the user set no RefreshEvery, and the least it waits
// after an ask that failed: a key that may not read the list is refused it
// once a day.
const bedrockEvery = 24 * time.Hour

// bedrockTried is when refreshDueBedrock last asked for each provider at
// its host, for an answer that couldn't be kept.
var bedrockTried = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

// refreshDueBedrock asks AWS for the models of each Bedrock provider whose
// last ask is that old, one after another, and answers the ids it asked.
// Bedrock's have no list on a schedule (lists), so refreshDueLists passes
// them by.
func refreshDueBedrock(ctx context.Context, now time.Time) []string {
	var asked []string
	for _, p := range ownStored().own {
		if p.Off || !p.asksBedrock() {
			continue
		}
		every := bedrockEvery
		if strings.TrimSpace(p.RefreshEvery) != "" {
			if every = p.RefreshInterval(); every == 0 {
				continue // off
			}
		}
		host := p.bedrockControl()
		var at time.Time
		wait := every
		if k := readBedrock(p.ID, host); k != nil && !k.Asked.After(now) {
			if at = k.Asked; k.Failed {
				wait = max(every, bedrockEvery)
			}
		}
		key := p.ID + "\x00" + host
		bedrockTried.Lock()
		tried, ok := bedrockTried.m[key]
		if ok && tried.After(at) {
			at, wait = tried, max(every, bedrockEvery)
		}
		due := now.Sub(at) >= wait
		if due {
			bedrockTried.m[key] = now
		}
		bedrockTried.Unlock()
		if !due {
			continue
		}
		if ctx.Err() != nil {
			return asked
		}
		asked = append(asked, p.ID)
		p := p.clone()
		fctx, cancel := context.WithTimeout(ctx, time.Minute)
		_, _, taken, err := p.RefetchTaking(fctx)
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("%s: %v", p.ID, err)
		} else if len(taken) > 0 {
			log.Printf("%s: %s", p.ID, strings.TrimPrefix(listNote(" taken by rule: ", taken), "; "))
		}
	}
	return asked
}
