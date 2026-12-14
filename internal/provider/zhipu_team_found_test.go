package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/agentenv"
)

// forgetZhipuFound drops the teams found for keys, before and after a test.
func forgetZhipuFound(t *testing.T) {
	t.Helper()
	drop := func() {
		zhipuFound.Lock()
		zhipuFound.m = nil
		zhipuFound.Unlock()
		planQuotaCache.Lock()
		planQuotaCache.data = nil
		planQuotaCache.Unlock()
	}
	drop()
	t.Cleanup(drop)
}

// #10141 (Lyn6969): a key of a team's GLM Coding Plan pasted alone — no
// organization or project typed in, no ZCode account — is on no plan of
// its own ("当前用户不存在coding plan"), and its own account lists the
// team's project (projectType 2) at getCustomerInfo, asked with the bare
// key at the plan's host. Its card is the team's windows, asked with that
// project, on bigmodel.cn and on Z.ai; a project typed in is asked alone;
// an account that can't be read is unknown, never "no plan".
func TestZhipuKeyFindsItsTeam(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", h)
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	forgetZhipuFound(t)
	var mu sync.Mutex
	infoAsked := map[string][]string{}  // key → hosts getCustomerInfo was asked at
	infoHdr := map[string]http.Header{} // key → its getCustomerInfo request
	teamAsked := map[string][]string{}  // key → org/project its team quota was asked with
	teamHdr := map[string]http.Header{} // key → its last team quota request
	windows := map[string]string{       // the team project each key's windows are on
		"bm-k": "t1/tp1", "zai-k": "zt/ztp", "typed-k": "org-x/proj-x", "nar-k": "t2/tp2",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		key, host := r.Header.Get("Authorization"), r.Header.Get("X-Host")
		switch r.URL.Path {
		case "/api/biz/customer/getCustomerInfo":
			infoAsked[key] = append(infoAsked[key], host)
			infoHdr[key] = r.Header.Clone()
			switch {
			case key == "down-k":
				w.WriteHeader(http.StatusServiceUnavailable)
			case host == "api.z.ai" && key == "zai-k":
				w.Write([]byte(`{"code":200,"msg":"操作成功","success":true,"data":{"organizations":[
					{"organizationId":"zo","organizationName":"Default","projects":[{"projectId":"zp","projectName":"Default","projectType":1}]},
					{"organizationId":"zt","organizationName":"Team","projects":[{"projectId":"ztp","projectName":"Team","projectType":2}]}]}}`))
			case host == "open.bigmodel.cn" && (key == "bm-k" || key == "nar-k"):
				// the account's own project, a team project with no seat,
				// then the team's of the seat, and another team's
				w.Write([]byte(`{"code":200,"msg":"操作成功","success":true,"data":{"organizations":[
					{"organizationId":"o1","organizationName":"默认机构","projects":[{"projectId":"p1","projectName":"默认项目","projectType":"1"}]},
					{"organizationId":"t0","organizationName":"Old","projects":[{"projectId":"tp0","projectName":"old team","projectType":2}]},
					{"organizationId":"t1","organizationName":"Acme","projects":[{"projectId":"tp1","projectName":"team","projectType":"2"}]},
					{"organizationId":"t2","organizationName":"Beta","projects":[{"projectId":"tp2","projectName":"beta","projectType":2}]}]}}`))
			default:
				w.WriteHeader(http.StatusUnauthorized)
			}
		case "/api/monitor/usage/quota/limit":
			if r.URL.Query().Get("type") != "2" {
				w.Write([]byte(`{"code":500,"msg":"当前用户不存在coding plan","success":false}`))
				return
			}
			on := r.Header.Get("Bigmodel-Organization") + "/" + r.Header.Get("Bigmodel-Project")
			teamAsked[key] = append(teamAsked[key], on)
			teamHdr[key] = r.Header.Clone()
			if on != windows[key] || (host != "open.bigmodel.cn" && host != "api.z.ai") {
				w.Write([]byte(`{"code":500,"msg":"当前用户不存在coding plan","success":false}`))
				return
			}
			w.Write([]byte(`{"code":200,"msg":"操作成功","success":true,"data":{"limits":[
				{"type":"CREDIT_LIMIT","unit":3,"percentage":42,"currentValue":420,"usage":1000,"nextResetTime":1790000000000},
				{"type":"CREDIT_LIMIT","unit":6,"percentage":10,"currentValue":1000,"usage":10000,"nextResetTime":1790500000000}]}}`))
		default:
			t.Errorf("asked %s%s with %q", host, r.URL.Path, key)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	for _, p := range []Provider{
		{ID: "bm", Name: "BM", Chat: "https://open.bigmodel.cn/api/coding/paas/v4", Key: "bm-k"},
		{ID: "zai", Name: "Zai", Chat: "https://api.z.ai/api/coding/paas/v4", Key: "zai-k"},
		{ID: "typed", Name: "Typed", Chat: "https://open.bigmodel.cn/api/coding/paas/v4", Key: "typed-k", ZhipuTeam: &ZhipuTeam{"org-x", "proj-x"}},
		{ID: "nar", Name: "Narrowed", Chat: "https://open.bigmodel.cn/api/coding/paas/v4", Key: "nar-k", ZhipuTeam: &ZhipuTeam{Org: "t2"}},
		{ID: "down", Name: "Down", Chat: "https://open.bigmodel.cn/api/coding/paas/v4", Key: "down-k"},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	read := func() map[string]SubscriptionQuota {
		got := map[string]SubscriptionQuota{}
		for _, q := range PlanQuotas(context.Background()) {
			got[q.Provider] = q
		}
		return got
	}
	team := func(q SubscriptionQuota) bool {
		return q.Error == "" && q.Plan == "GLM Coding Team" && len(q.Windows) == 2 &&
			q.Windows[0].Name == "5 hours" && q.Windows[0].Used == 42 && q.Windows[1].Name == "7 days"
	}
	got := read()
	mu.Lock()
	for _, id := range []string{"bm", "zai", "typed", "nar"} {
		if !team(got[id]) {
			t.Errorf("%s: %+v", id, got[id])
		}
	}
	// found at the key's own host, with the bare key, as Orca asks it
	if hs := strings.Join(infoAsked["bm-k"], ","); hs != "open.bigmodel.cn" {
		t.Errorf("bm's account asked at %s", hs)
	}
	if hs := strings.Join(infoAsked["zai-k"], ","); hs != "api.z.ai" {
		t.Errorf("zai's account asked at %s", hs)
	}
	if hd := infoHdr["bm-k"]; hd.Get("Authorization") != "bm-k" || hd.Get("Accept-Language") != "en-US,en" {
		t.Errorf("bm's account asked with %v", hd)
	}
	// the team projects in turn, the account's own never
	if on := strings.Join(teamAsked["bm-k"], ","); !strings.HasSuffix(on, "t1/tp1") || strings.Contains(on, "o1/") {
		t.Errorf("bm's team asked on %s", on)
	}
	if hd := teamHdr["zai-k"]; hd.Get("Bigmodel-Organization") != "zt" || hd.Get("Bigmodel-Project") != "ztp" || hd.Get("Set-Language") != "en" {
		t.Errorf("zai's team asked with %v", hd)
	}
	// a project typed in is asked alone; the account is never looked up
	if n := len(infoAsked["typed-k"]); n != 0 {
		t.Errorf("typed's account asked %d times", n)
	}
	if on := strings.Join(teamAsked["typed-k"], ","); on != "org-x/proj-x" {
		t.Errorf("typed's team asked on %s", on)
	}
	// an organization typed in alone narrows the projects to its own
	if on := strings.Join(teamAsked["nar-k"], ","); on != "t2/tp2" {
		t.Errorf("narrowed team asked on %s", on)
	}
	// an account that can't be read: unknown, never "no plan" alone
	if q := got["down"]; len(q.Windows) != 0 || !strings.Contains(q.Error, "当前用户不存在coding plan") || !strings.Contains(q.Error, "couldn't be told") {
		t.Errorf("down: %+v", q)
	}
	infoAsked, teamAsked = map[string][]string{}, map[string][]string{}
	mu.Unlock()

	// the team found is kept for the key: the next read asks its quota alone
	planQuotaCache.Lock()
	planQuotaCache.data = nil
	planQuotaCache.Unlock()
	got = read()
	mu.Lock()
	defer mu.Unlock()
	if !team(got["bm"]) || !team(got["zai"]) {
		t.Fatalf("again: %+v %+v", got["bm"], got["zai"])
	}
	if n := len(infoAsked["bm-k"]) + len(infoAsked["zai-k"]); n != 0 {
		t.Errorf("accounts asked again %d times", n)
	}
	if on := strings.Join(teamAsked["bm-k"], ","); on != "t1/tp1" {
		t.Errorf("bm's team asked again on %s", on)
	}
}

// What getCustomerInfo answers: only an envelope with an organizations
// list tells the key's teams; anything else is an error, never none.
func TestZhipuKeyTeamsReply(t *testing.T) {
	var body string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	for _, c := range []struct {
		name, body string
		status     int
		want       string // the teams, "org/project" joined by ","
		err        bool
	}{
		{name: "teams", body: `{"code":200,"msg":"ok","success":true,"data":{"organizations":[
			{"organizationId":"o1","projects":[{"projectId":"p1","projectType":1},{"projectId":"tp","projectType":"2"},{"projectId":"tp","projectType":2}]},
			{"organizationId":"o2","projects":[{"projectId":"q","projectType":2.0},{"projectId":"项目","projectType":2},{"projectId":7,"projectType":2},{"projectType":2}]},
			{"organizationId":"","projects":[{"projectId":"x","projectType":2}]},
			{"projects":[{"projectId":"y","projectType":2}]}]}}`, want: "o1/tp,o2/q"},
		{name: "none", body: `{"code":0,"data":{"organizations":[]}}`, want: ""},
		{name: "own project only", body: `{"code":200,"data":{"organizations":[{"organizationId":"o","projects":[{"projectId":"p","projectType":1}]}]}}`, want: ""},
		{name: "refused", body: `{"code":1001,"msg":"Authorization Token非法","success":false}`, err: true},
		{name: "no organizations", body: `{"code":200,"msg":"ok","success":true,"data":{"customerId":"c"}}`, err: true},
		{name: "no data", body: `{"code":200,"success":true}`, err: true},
		{name: "html", body: `<html>busy</html>`, err: true},
		{name: "empty", body: ``, err: true},
		{name: "401", body: `{"code":1000,"msg":"身份验证失败。"}`, status: 401, err: true},
		{name: "502", body: `bad gateway`, status: 502, err: true},
	} {
		body, status = c.body, http.StatusOK
		if c.status != 0 {
			status = c.status
		}
		teams, err := zhipuKeyTeamsAt(context.Background(), srv.URL, "k")
		var s []string
		for _, t := range teams {
			s = append(s, t.Org+"/"+t.Project)
		}
		if (err != nil) != c.err || strings.Join(s, ",") != c.want {
			t.Errorf("%s: %q %v", c.name, s, err)
		}
	}
}
