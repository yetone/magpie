package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// zhipuBoosterReply is /api/biz/boosterPack/usage/remaining in the shape
// bigmodel.cn's BoostPackCard reads it (wd-paas-front chunk 1007, fetched
// 2026-12-01): remainingPercent, totalMagnitude and totalBalance in the
// console's {code, msg, data, success} envelope. No account was asked; the
// figures are a 30k pack (credits-pack's 30,000 积分) with 4,350 spent.
const zhipuBoosterReply = `{"code":200,"msg":"操作成功","data":{"remainingPercent":85.5,"totalMagnitude":30000,"totalBalance":25650,"unusedPackCount":0,"nearestExpireTime":"2027-01-31 10:00:00"},"success":true}`

// larchsis on X: a GLM Coding Plan used up, a booster pack (加油包) bought,
// and the Usage page still showed the plan used up with no word of the
// pack. The pack is read beside the plan's windows, as its own row; while
// it holds credits Zhipu goes on past a used up window on it, so each
// window that stops the key is on credits and routing doesn't hold the
// key till the week renews. No packs, a spent pack or a read that fails
// changes nothing, and Z.ai, which sells none, isn't asked.
func TestZhipuBoosterPack(t *testing.T) {
	isolate(t)
	quota := `{"code":200,"msg":"操作成功","success":true,"data":{"level":"pro","limits":[
		{"type":"CREDIT_LIMIT","unit":3,"number":5,"percentage":100,"nextResetTime":4102444800000},
		{"type":"CREDIT_LIMIT","unit":6,"number":1,"percentage":100,"nextResetTime":4102444800000},
		{"type":"TIME_LIMIT","unit":5,"number":1,"percentage":3,"nextResetTime":4102444800000}]}}`
	booster := ""
	asked := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Header.Get("X-Host")+r.URL.Path)
		switch r.URL.Path {
		case "/api/monitor/usage/quota/limit":
			w.Write([]byte(quota))
		case zhipuBoosterPath:
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "glm-key" {
				t.Errorf("booster asked %s with %q", r.Method, r.Header.Get("Authorization"))
			}
			w.Write([]byte(booster))
		default:
			t.Errorf("asked %s%s", r.Header.Get("X-Host"), r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	read := func(host, reply string) []QuotaWindow {
		t.Helper()
		booster, asked = reply, nil
		p := Provider{ID: "zhipu", Chat: "https://" + host + "/api/coding/paas/v4", Key: "glm-key"}
		src, ok := planQuotaSourceOf(p)
		if !ok {
			t.Fatal("no plan source")
		}
		_, ws, team, err := planKeyWindows(context.Background(), p, src, p.Key)
		if err != nil || team || len(ws) < 3 {
			t.Fatalf("%s: %+v team=%v %v", host, ws, team, err)
		}
		return ws
	}
	onCredits := func(ws []QuotaWindow) bool {
		return keyAllowanceOf(Provider{ID: "zhipu", Key: "glm-key"}, ws, time.Now()).OnCredits()
	}

	ws := read("open.bigmodel.cn", zhipuBoosterReply)
	if len(ws) != 4 || !ws[0].Credits || !ws[1].Credits || ws[2].Credits || !ws[2].Aside {
		t.Fatalf("windows with a pack left: %+v", ws)
	}
	if b := ws[3]; b.Name != "Booster pack" || b.Balance == nil || *b.Balance != 25650 || b.Unit != "credits" || !b.Aside || b.Credits {
		t.Fatalf("the pack's row: %+v", b)
	}
	// credits left have no share of a window to draw in Left over time
	if p, drawn := pointOf(ws[3], time.Now(), time.Now()); drawn {
		t.Fatalf("the pack is drawn at %v%% left", p.Left)
	}
	if !onCredits(ws) {
		t.Fatal("a key with a pack left is held when its plan is used up")
	}

	// the figures as text, and a reply with no totalBalance read from the
	// share of the total
	for name, reply := range map[string]string{
		"text":       strings.NewReplacer(`85.5`, `"85.5"`, `30000`, `"30000"`, `25650`, `"25650.000000"`).Replace(zhipuBoosterReply),
		"no balance": strings.Replace(zhipuBoosterReply, `"totalBalance":25650,`, ``, 1),
	} {
		ws = read("open.bigmodel.cn", reply)
		if len(ws) != 4 || ws[3].Balance == nil || *ws[3].Balance != 25650 || !ws[0].Credits {
			t.Fatalf("%s: %+v", name, ws)
		}
	}

	// a pack used up is said as 0 left, and holds nothing up
	ws = read("open.bigmodel.cn", `{"code":200,"data":{"remainingPercent":0,"totalMagnitude":10000,"totalBalance":0},"success":true}`)
	if len(ws) != 4 || *ws[3].Balance != 0 || ws[0].Credits || ws[1].Credits || onCredits(ws) {
		t.Fatalf("a spent pack: %+v", ws)
	}

	// no packs ("0个 可使用"), a refusal, a reply that isn't the console's:
	// the plan's windows as they were
	for name, reply := range map[string]string{
		"none":     `{"code":200,"data":{"remainingPercent":null,"totalMagnitude":null,"totalBalance":null,"unusedPackCount":0},"success":true}`,
		"no data":  `{"code":200,"data":null,"success":true}`,
		"refused":  `{"code":1000,"msg":"身份验证失败。","success":false}`,
		"not json": `<html>502 Bad Gateway</html>`,
	} {
		ws = read("open.bigmodel.cn", reply)
		if len(ws) != 3 || ws[0].Credits || ws[1].Credits || onCredits(ws) {
			t.Fatalf("%s: %+v", name, ws)
		}
	}

	// Z.ai's console has no booster packs: not asked there
	ws = read("api.z.ai", zhipuBoosterReply)
	if len(ws) != 3 || ws[0].Credits || len(asked) != 1 || asked[0] != "api.z.ai/api/monitor/usage/quota/limit" {
		t.Fatalf("z.ai: %+v, asked %v", ws, asked)
	}
}
