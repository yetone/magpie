package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// A key of a team's GLM Coding Plan, pasted alone (no organization and
// project typed into its provider, no ZCode account's seat magpie holds),
// is asked for its team's quota with the team's project found from the
// key itself (#10141, Lyn6969): the key's own account lists its
// organizations and their projects at /api/biz/customer/getCustomerInfo,
// asked with the bare key at the plan's host, and a team coding plan's
// project is the one of projectType 2. ZCode tells a team project the same
// way (isBigModelTeamCodingPlanProject, zcode_team.go), and stablyai/orca
// finds a key's team the same way (zcode-team-plan.ts,
// discoverZcodeTeamScopes): the reply is the platform's envelope,
//
//	{"code":200,"msg":"…","success":true,"data":{"organizations":[
//	  {"organizationId":"…","projects":[{"projectId":"…","projectType":2}]}]}}
//
// with projectType a number or a string. What is found is kept a while
// for the key, so a refresh asks one quota rather than the account again.

const (
	// zhipuTeamProbes is how many team projects one read tries, so an
	// account of many teams isn't asked them all at once
	zhipuTeamProbes = 3
	zhipuFoundFor   = 30 * time.Minute // a team found, renewed each time it answers
	zhipuNoneFor    = 15 * time.Minute // an account that listed no team that answered
)

var zhipuFound struct {
	sync.Mutex
	m map[string]zhipuFoundEntry // by keyID
}

type zhipuFoundEntry struct {
	team  ZhipuTeam // zero when none was found
	until time.Time
}

func zhipuFoundGet(id string) (zhipuFoundEntry, bool) {
	zhipuFound.Lock()
	defer zhipuFound.Unlock()
	e, ok := zhipuFound.m[id]
	if ok && time.Now().After(e.until) {
		delete(zhipuFound.m, id)
		return zhipuFoundEntry{}, false
	}
	return e, ok
}

func zhipuFoundSet(id string, team ZhipuTeam, d time.Duration) {
	zhipuFound.Lock()
	defer zhipuFound.Unlock()
	if zhipuFound.m == nil {
		zhipuFound.m = map[string]zhipuFoundEntry{}
	}
	zhipuFound.m[id] = zhipuFoundEntry{team, time.Now().Add(d)}
}

func zhipuFoundDrop(id string) {
	zhipuFound.Lock()
	defer zhipuFound.Unlock()
	delete(zhipuFound.m, id)
}

// zhipuPassing is a read that told nothing of the plan: the network, a
// 429 or 5xx, a reply that isn't what the endpoint gives.
type zhipuPassing struct{ err error }

func (e zhipuPassing) Error() string { return e.err.Error() }

// zhipuTeamUnknown is a key with no plan of its own whose team's plan
// couldn't be looked up: unknown, never "no plan".
type zhipuTeamUnknown struct{ err error }

func (e zhipuTeamUnknown) Error() string {
	return "whether this key is on a team's GLM Coding Plan couldn't be told: " + e.err.Error()
}

// after is the card's error for a key whose own plan read as err (nil
// when the key has none) and whose team's plan is unknown.
func (e zhipuTeamUnknown) after(err error) error {
	if err == nil {
		return e
	}
	return fmt.Errorf("%v; %v", err, e)
}

// zhipuFoundTeamWindows is the windows of the team project key's own
// account lists, tried at each of roots; want, when the user typed one of
// the two, narrows the projects to it. No windows and a nil err is a key
// on no team's plan; a zhipuTeamUnknown is one that couldn't be told.
func zhipuFoundTeamWindows(ctx context.Context, roots []string, quotaURL, key string, want *ZhipuTeam) (string, []QuotaWindow, error) {
	var w ZhipuTeam
	if want != nil {
		w = *want
	}
	fits := func(t ZhipuTeam) bool {
		return (w.Org == "" || t.Org == w.Org) && (w.Project == "" || t.Project == w.Project)
	}
	id := keyID(key)
	_, again := refreshing(ctx) // a card read again asks afresh
	if e, ok := zhipuFoundGet(id); ok && fits(e.team) {
		if e.team == (ZhipuTeam{}) {
			if !again {
				return "", nil, nil
			}
		} else {
			plan, ws, err := zhipuTeamAsk(ctx, roots, quotaURL, key, &e.team)
			if err == nil && len(ws) > 0 {
				zhipuFoundSet(id, e.team, zhipuFoundFor)
				return plan, ws, nil
			}
			if errors.As(err, new(zhipuPassing)) {
				return "", nil, zhipuTeamUnknown{err}
			}
		}
	}
	zhipuFoundDrop(id)
	teams, err := zhipuKeyTeams(ctx, roots, key)
	if err != nil {
		return "", nil, zhipuTeamUnknown{err}
	}
	var passing error
	tried := 0
	for _, t := range teams {
		if !fits(t) {
			continue
		}
		if tried == zhipuTeamProbes {
			break
		}
		tried++
		plan, ws, err := zhipuTeamAsk(ctx, roots, quotaURL, key, &t)
		if err == nil && len(ws) > 0 {
			zhipuFoundSet(id, t, zhipuFoundFor)
			return plan, ws, nil
		}
		if errors.As(err, new(zhipuPassing)) {
			passing = err
		}
	}
	if passing != nil {
		return "", nil, zhipuTeamUnknown{passing}
	}
	zhipuFoundSet(id, ZhipuTeam{}, zhipuNoneFor)
	return "", nil, nil
}

// zhipuKeyTeams is the team coding plan projects key's own account lists,
// from the first of roots that tells them; an error when none could.
func zhipuKeyTeams(ctx context.Context, roots []string, key string) ([]ZhipuTeam, error) {
	var last error
	for _, root := range roots {
		teams, err := zhipuKeyTeamsAt(ctx, root, key)
		if err == nil {
			return teams, nil
		}
		last = err
	}
	return nil, last
}

// zhipuKeyTeamsAt reads getCustomerInfo at root. A reply that isn't the
// envelope with an organizations list is an error, not a list of none.
func zhipuKeyTeamsAt(ctx context.Context, root, key string) ([]ZhipuTeam, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/api/biz/customer/getCustomerInfo", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US,en")
	req.Header.Set("Content-Type", "application/json")
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("the key's account: %s", vendorSaid(b, res.Status))
	}
	var env struct {
		Code json.RawMessage `json:"code"`
		Msg  string          `json:"msg"`
		Data *struct {
			Organizations *[]struct {
				ID       any `json:"organizationId"`
				Projects []struct {
					ID   any `json:"projectId"`
					Type any `json:"projectType"`
				} `json:"projects"`
			} `json:"organizations"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, fmt.Errorf("the key's account: the reply isn't JSON")
	}
	if c := strings.Trim(string(env.Code), `"`); c != "" && c != "0" && c != "200" && c != "null" {
		return nil, fmt.Errorf("the key's account: %s", firstNonEmpty(strings.TrimSpace(env.Msg), "error "+c))
	}
	if env.Data == nil || env.Data.Organizations == nil {
		return nil, fmt.Errorf("the key's account lists no organizations")
	}
	var out []ZhipuTeam
	seen := map[ZhipuTeam]bool{}
	for _, o := range *env.Data.Organizations {
		org := zhipuHeaderValue(o.ID)
		if org == "" {
			continue
		}
		for _, p := range o.Projects {
			n, ok := zcodeNum(p.Type)
			project := zhipuHeaderValue(p.ID)
			t := ZhipuTeam{org, project}
			if !ok || n != 2 || project == "" || seen[t] {
				continue
			}
			seen[t] = true
			out = append(out, t)
		}
	}
	return out, nil
}

// zhipuHeaderValue is an ID the reply gives, as a header can carry it: a
// string of printable ASCII, else "".
func zhipuHeaderValue(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	s = strings.TrimSpace(s)
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return ""
		}
	}
	return s
}
