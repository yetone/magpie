package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The page is DeepSeek's release, as published: its zip is the one
// whose sha256 the release has, its one API origin is magpie's own path,
// and magpie.js (served as chatPageScript) is loaded before its script.
func TestChatPageIsTheRelease(t *testing.T) {
	sum := sha256.Sum256(chatDemoRelease(t))
	if hex.EncodeToString(sum[:]) != chatDemoSHA256 {
		t.Fatal("the embedded chat-demo zip isn't v0.1.1's")
	}
	files, err := chatPageFiles()
	if err != nil {
		t.Fatal(err)
	}
	main := string(files[chatDemoMain])
	if strings.Contains(main, "api.deepseek.com") || strings.Count(main, chatOrigin) != 1 {
		t.Fatal("the page still calls DeepSeek, or magpie's origin isn't in it once")
	}
	if _, ok := files["LICENSE"]; !ok {
		t.Fatal("the release's MIT license isn't served with it")
	}
	index := string(files["index.html"])
	js, page := strings.Index(index, `src="`+chatPageScript+`"`), strings.Index(index, `src="`+chatDemoMain+`"`)
	if js < 0 || page < 0 || js > page {
		t.Fatalf("magpie.js isn't loaded before the page's script: %s", index)
	}
	if !bytes.Equal(files[chatPageScript], chatPageJS) {
		t.Fatalf("%s isn't magpie.js", chatPageScript)
	}
}

// No path the page is served at names magpie: EasyPrivacy blocks any URL
// with /magpie.js in it (a generic rule, for another vendor's tracker),
// and uBlock Origin took the page's model picker and the model under each
// reply with it (toastiety on Discord). Every file index.html loads is
// served, under a name without magpie in it.
func TestChatPageNamesNoMagpie(t *testing.T) {
	files, err := chatPageFiles()
	if err != nil {
		t.Fatal(err)
	}
	for name := range files {
		if strings.Contains(strings.ToLower(ChatPagePath+"/"+name), "magpie") {
			t.Errorf("the page serves %s/%s, which a rule like EasyPrivacy's /magpie.js blocks", ChatPagePath, name)
		}
	}
	h, _, _ := keyPageGateway(t)
	remote := "192.168.1.9:5000"
	index := keyPageReq{method: "GET", path: ChatPagePath + "/", from: remote}.do(h)
	if index.Code != 200 {
		t.Fatal(index.Code, index.Body.String())
	}
	refs := regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllStringSubmatch(index.Body.String(), -1)
	if len(refs) < 3 {
		t.Fatalf("index.html loads %d files: %s", len(refs), index.Body.String())
	}
	for _, m := range refs {
		u, err := url.Parse(m[1])
		if err != nil || u.IsAbs() || strings.HasPrefix(u.Path, "/") {
			t.Errorf("index.html loads %q, not one of the page's own files", m[1])
			continue
		}
		if strings.Contains(strings.ToLower(u.Path), "magpie") {
			t.Errorf("index.html loads %s, which a rule like EasyPrivacy's /magpie.js blocks", u.Path)
		}
		if w := (keyPageReq{method: "GET", path: ChatPagePath + "/" + u.Path, from: remote}).do(h); w.Code != 200 {
			t.Errorf("index.html loads %s, served %d", u.Path, w.Code)
		}
	}
}

// The page is called magpie's chat wherever the release names itself
// "API 使用 demo": the tab's title, and the sidebar's head in Chinese and
// English. DeepSeek's MIT license is served with it as released.
func TestChatPageCallsItselfMagpieChat(t *testing.T) {
	files, err := chatPageFiles()
	if err != nil {
		t.Fatal(err)
	}
	index, main := string(files["index.html"]), string(files[chatDemoMain])
	if !strings.Contains(index, "<title>magpie chat</title>") {
		t.Errorf("the tab isn't titled magpie chat: %s", index)
	}
	if n := strings.Count(main, `appName:"magpie chat"`); n != 2 {
		t.Errorf("the sidebar's head is magpie chat in %d of the page's 2 languages", n)
	}
	for name, b := range files {
		for _, old := range []string{"API 使用 demo", "API usage demo"} {
			if bytes.Contains(b, []byte(old)) {
				t.Errorf("%s still says %q", name, old)
			}
		}
	}
	if lic := string(files["LICENSE"]); !strings.Contains(lic, "MIT License") || !strings.Contains(lic, "DeepSeek") {
		t.Error("the release's MIT license, with DeepSeek's copyright, isn't served with it")
	}
}

// magpie.js keeps a past conversation's "…" shown while its menu is open
// by the release's own class names: they are the release's, a row's "…"
// is hidden but on hover, and its menu is placed in <body>.
func TestChatPageMenuClasses(t *testing.T) {
	files, err := chatPageFiles()
	if err != nil {
		t.Fatal(err)
	}
	var css []byte
	for name, b := range files {
		if strings.HasPrefix(name, "static/css/") && strings.HasSuffix(name, ".css") {
			css = append(css, b...)
		}
	}
	js := string(chatPageJS)
	for _, want := range []string{
		`.action-ff6fc9{flex-shrink:0;margin-left:4px;display:none}`,
		`:is(.item-ff6fc9:hover,.item-ff6fc9.active-ff6fc9) .action-ff6fc9{display:flex}`,
		`.menu-_5f384{`,
	} {
		if !bytes.Contains(css, []byte(want)) {
			t.Errorf("the release's CSS has no %s", want)
		}
	}
	for _, name := range []string{`"item-ff6fc9"`, `"action-ff6fc9"`, `"menu-_5f384"`} {
		if !strings.Contains(js, name) {
			t.Errorf("magpie.js doesn't name %s", name)
		}
	}
	if main := string(files[chatDemoMain]); !strings.Contains(main, `(0,tj.createPortal)((0,a.jsx)("div",{ref:o,className:sf.MK,style:u??void 0,role:"menu"`) {
		t.Error("the history menu isn't put in <body> as magpie.js expects")
	}
}

// magpie.js gives the sidebar's head a line tall enough for its
// descenders by the release's own class name: the release's head is that
// class, in a 22px line that clips (chat-page-heading.test.cjs measures it).
func TestChatPageHeadClass(t *testing.T) {
	files, err := chatPageFiles()
	if err != nil {
		t.Fatal(err)
	}
	var css []byte
	for name, b := range files {
		if strings.HasPrefix(name, "static/css/") && strings.HasSuffix(name, ".css") {
			css = append(css, b...)
		}
	}
	if want := `.appName-ac14ac{white-space:nowrap;text-overflow:ellipsis;min-width:0;color:var(--dsw-alias-brand-primary);padding-left:4px;font-size:20px;font-weight:600;line-height:22px;overflow:hidden}`; !bytes.Contains(css, []byte(want)) {
		t.Errorf("the release's CSS has no %s", want)
	}
	if main := string(files[chatDemoMain]); !strings.Contains(main, `JB:"appName-ac14ac"`) || !strings.Contains(main, `className:so.JB,children:n("appName")`) {
		t.Error("the sidebar's head isn't the release's appName-ac14ac")
	}
	if !strings.Contains(string(chatPageJS), `.appName-ac14ac{line-height:28px}`) {
		t.Error("magpie.js doesn't give .appName-ac14ac a 28px line")
	}
	if !strings.Contains(string(chatPageJS), `.appName-ac14ac::before{`) || !strings.Contains(string(chatPageJS), `favicon.svg`) {
		t.Error("magpie.js doesn't show magpie's icon before .appName-ac14ac")
	}
	if !strings.Contains(string(chatPageJS), `#magpie-model .mm-item span{flex:1;line-height:20px;`) {
		t.Error("magpie.js doesn't give #magpie-model .mm-item span a 20px line-height for descenders")
	}
	if idx := string(files["index.html"]); !strings.Contains(idx, `<link rel="icon" href="favicon.svg" type="image/svg+xml">`) {
		t.Errorf("index.html doesn't link favicon.svg: %s", idx)
	}
	if !bytes.Equal(files[chatPageIconFile], chatPageIcon) || !bytes.Contains(chatPageIcon, []byte("<svg")) {
		t.Error("favicon.svg isn't served with magpie's bird SVG")
	}
}

// A reply says which model wrote it (toastiety on Discord: "how do I
// know what model it's using?"). message_start names the model that
// answers; the page keeps it on the reply, saved with the conversation,
// and the reply's actions end with a .magpie-by for it, which magpie.js
// names from the model list. A reply that holds only the page's own
// deepseek-flash, one from before, shows none.
// chat-page-model.test.cjs checks it in both engines.
func TestChatPageRepliesSayTheirModel(t *testing.T) {
	files, err := chatPageFiles()
	if err != nil {
		t.Fatal(err)
	}
	main := string(files[chatDemoMain])
	for _, want := range []string{
		`case"message_start":return{...i,model:t.message.model||i.model,`,
		`n.model&&"deepseek-flash"!==n.model?(0,a.jsx)("span",{className:"magpie-by","data-model":n.model,title:n.model}):null]})`,
	} {
		if strings.Count(main, want) != 1 {
			t.Errorf("the page's script has %d of %s", strings.Count(main, want), want)
		}
	}
	js := string(chatPageJS)
	for _, want := range []string{`".magpie-by{`, `getAttribute("data-model")`, `var text = nameOf(id);`} {
		if !strings.Contains(js, want) {
			t.Errorf("magpie.js doesn't have %s", want)
		}
	}

	rec := httptest.NewRecorder()
	turn := &chatTurn{w: rec, model: "anth/claude-sonnet-4-5"}
	turn.start()
	line, _, _ := strings.Cut(strings.TrimPrefix(rec.Body.String(), "event: message_start\ndata: "), "\n")
	var ev struct {
		Message struct {
			Model string `json:"model"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(line), &ev); err != nil || ev.Message.Model != "anth/claude-sonnet-4-5" {
		t.Errorf("message_start %q names %q (%v)", rec.Body.String(), ev.Message.Model, err)
	}
}

// The picker's list says which provider serves each model, since two may
// list one of the same name (big fish on Discord: 多个提供商的模型名相同的话
// 完全无法区分): not where the name shown says it, and a routing group is
// one. A caller the gateway is shared with is told the provider's id, which
// it has from /v1/models, never the owner's name for it.
func TestChatPageModelsSayTheirProvider(t *testing.T) {
	s, _ := easeled(t)
	for _, p := range []provider.Provider{
		{ID: "relaya", Name: "Boss's Relay", Key: "k", Chat: "http://127.0.0.1:1", Models: []string{"gpt-6.3-astra"}},
		{ID: "relayb", Name: "Relay B", Key: "k", Chat: "http://127.0.0.1:1", Models: []string{"gpt-6.3-astra", "glm-5.3"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetModelName("relayb/glm-5.3", "GLM of Relay B"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "fast", Name: "Fast", Members: []string{"relaya/gpt-6.3-astra", "relayb/gpt-6.3-astra"}}); err != nil {
		t.Fatal(err)
	}
	_, secrets := newCaller(t, "a friend")
	h := lanGuard(s.Handler())
	type row struct {
		Name  string `json:"display_name"`
		By    string `json:"by"`
		Group bool   `json:"group"`
	}
	list := func(key, from string) (map[string]row, string) {
		req := httptest.NewRequest("GET", ChatPagePath+"/models", nil)
		req.RemoteAddr, req.Host = from, "127.0.0.1:3425"
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var l struct {
			Data []struct {
				ID string `json:"id"`
				row
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil || rec.Code != 200 {
			t.Fatalf("the list answers %d %s (%v)", rec.Code, rec.Body, err)
		}
		rows := map[string]row{}
		for _, m := range l.Data {
			rows[m.ID] = m.row
		}
		return rows, rec.Body.String()
	}
	same := func(who string, got map[string]row, want map[string]row) {
		t.Helper()
		for id, w := range want {
			if g, ok := got[id]; !ok || g.By != w.By || g.Group != w.Group {
				t.Errorf("%s: %s is told as %+v (listed %v), want by %q, group %v", who, id, g, ok, w.By, w.Group)
			}
		}
	}
	own, _ := list("magpie-deepseek-chat", "127.0.0.1:5000")
	same("the owner", own, map[string]row{
		"relaya/gpt-6.3-astra": {By: "Boss's Relay"},
		"relayb/gpt-6.3-astra": {By: "Relay B"},
		"relayb/glm-5.3":       {}, // its name says it
		"group/fast":           {Group: true},
	})
	if a, b := own["relaya/gpt-6.3-astra"].Name, own["relayb/gpt-6.3-astra"].Name; a != b {
		t.Fatalf("the two models are named %q and %q, not alike", a, b)
	}
	lent, body := list(secrets[0], "127.0.0.1:5000")
	same("a key's holder", lent, map[string]row{
		"relaya/gpt-6.3-astra": {By: "relaya"},
		"relayb/gpt-6.3-astra": {By: "relayb"},
		"group/fast":           {Group: true},
	})
	if strings.Contains(body, "Boss") {
		t.Errorf("a key's holder is told the owner's name for a provider: %s", body)
	}

	// model ids as names say the provider themselves
	st := settings.Load()
	st.IDNames = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	ids, _ := list("magpie-deepseek-chat", "127.0.0.1:5000")
	same("ids as names", ids, map[string]row{
		"relaya/gpt-6.3-astra": {},
		"relayb/gpt-6.3-astra": {},
		"group/fast":           {Group: true},
	})
}

// big fish on Discord, after v0.1.7244: with another magpie added here as
// a Remote, its models of one name (its deepseek/… and provider1/…) all
// said "remote magpie" in the chat page's picker, with no telling which is
// which. Each says the provider there too (by, the Remote's name in via),
// upstream-providers off or on, the Remote's groups say group, and a list
// from before magpie_by says the start of the id. A key's holder is told
// the ids alone, which their list names already.
func TestChatPageSaysTheRemotesProvider(t *testing.T) {
	fresh(t)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[`+
			`{"id":"deepseek/deepseek-v4.1-flash","object":"model","owned_by":"deepseek","magpie_by":"DeepSeek of Boss","native_endpoints":["/v1/chat/completions"]},`+
			`{"id":"provider1/deepseek-v4.1-flash","object":"model","owned_by":"provider1","magpie_by":"Provider One","native_endpoints":["/v1/chat/completions"]},`+
			`{"id":"old/deepseek-v4.1-flash","object":"model","owned_by":"old","native_endpoints":["/v1/chat/completions"]},`+
			`{"id":"group/fast","object":"model","owned_by":"home","magpie_by":"routing group"}]}`)
	}))
	t.Cleanup(remote.Close)
	if _, err := provider.Add(provider.Provider{ID: "home", Name: "Boss's magpie", Key: "magpie", Preset: provider.RemoteMagpiePreset, Chat: remote.URL}); err != nil {
		t.Fatal(err)
	}
	p, _ := provider.Find("home")
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, secrets := newCaller(t, "a friend")
	h := lanGuard(New().Handler())
	type row struct {
		By    string `json:"by"`
		Via   string `json:"via"`
		Group bool   `json:"group"`
	}
	check := func(who, key string, want map[string]row) {
		t.Helper()
		req := httptest.NewRequest("GET", ChatPagePath+"/models", nil)
		req.RemoteAddr, req.Host = "127.0.0.1:5000", "127.0.0.1:3425"
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var l struct {
			Data []struct {
				ID string `json:"id"`
				row
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil || rec.Code != 200 {
			t.Fatalf("the list answers %d %s (%v)", rec.Code, rec.Body, err)
		}
		got := map[string]row{}
		for _, m := range l.Data {
			got[m.ID] = m.row
		}
		for id, w := range want {
			if g, ok := got[id]; !ok || g != w {
				t.Errorf("%s: %s is told as %+v (listed %v), want %+v", who, id, g, ok, w)
			}
		}
		if who == "a key's holder" && strings.Contains(rec.Body.String(), "Boss") {
			t.Errorf("a key's holder is told the owner's name for a provider: %s", rec.Body)
		}
	}
	own := map[string]row{
		"home/deepseek/deepseek-v4.1-flash":  {By: "DeepSeek of Boss", Via: "Boss's magpie"},
		"home/provider1/deepseek-v4.1-flash": {By: "Provider One", Via: "Boss's magpie"},
		"home/old/deepseek-v4.1-flash":       {By: "old", Via: "Boss's magpie"},
		"home/group/fast":                    {Group: true, Via: "Boss's magpie"},
	}
	check("the owner", "magpie-deepseek-chat", own)
	check("a key's holder", secrets[0], map[string]row{
		"home/deepseek/deepseek-v4.1-flash":  {By: "deepseek", Via: "home"},
		"home/provider1/deepseek-v4.1-flash": {By: "provider1", Via: "home"},
		"home/group/fast":                    {Group: true, Via: "home"},
	})
	p, _ = provider.Find("home")
	p.UpstreamProviders = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	check("upstream-providers=on", "magpie-deepseek-chat", own)
}

// On this computer magpie.js hides Settings › Data's API key cell
// (canlee886 on X): the cell is a .cell-_85c1b whose child is the
// .apiKey-_85c1b block, and the cell after it draws the line between
// them. A release that names them otherwise shows the cell again.
func TestChatPageKeyClasses(t *testing.T) {
	files, err := chatPageFiles()
	if err != nil {
		t.Fatal(err)
	}
	var css []byte
	for name, b := range files {
		if strings.HasPrefix(name, "static/css/") && strings.HasSuffix(name, ".css") {
			css = append(css, b...)
		}
	}
	for _, want := range []string{`.cell-_85c1b{`, `.cell-_85c1b+.cell-_85c1b{box-shadow:`, `.apiKey-_85c1b{`} {
		if !bytes.Contains(css, []byte(want)) {
			t.Errorf("the release's CSS has no %s", want)
		}
	}
	main := string(files[chatDemoMain])
	for _, want := range []string{`Hn:"cell-_85c1b"`, `Kz:"apiKey-_85c1b"`, `className:lX.Hn,children:(0,a.jsxs)("div",{className:lX.Kz`} {
		if !strings.Contains(main, want) {
			t.Errorf("the page's script has no %s", want)
		}
	}
	js := string(chatPageJS)
	for _, name := range []string{`"cell-_85c1b"`, `"apiKey-_85c1b"`, `store.set(KEY, "magpie-deepseek-chat")`} {
		if !strings.Contains(js, name) {
			t.Errorf("magpie.js doesn't name %s", name)
		}
	}
}

// The page's files are the same bytes for everyone, so another computer
// opens them with no key while magpie is shared; every call they make,
// the model list included, needs one. The page can load nothing from
// elsewhere and can't be framed.
func TestChatPageOpensWithoutAKey(t *testing.T) {
	h, _, secrets := keyPageGateway(t)
	remote := "192.168.1.9:5000"
	w := keyPageReq{method: "GET", path: ChatPagePath, from: remote}.do(h)
	if w.Code != http.StatusFound || w.Header().Get("Location") != ChatPagePath+"/" {
		t.Fatal("bare path", w.Code, w.Header())
	}
	for _, p := range []string{"/", "/" + chatDemoMain, "/" + chatPageScript, "/LICENSE"} {
		w := keyPageReq{method: "GET", path: ChatPagePath + p, from: remote}.do(h)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", p, w.Code, w.Body.String())
		}
		csp := w.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self'", "connect-src 'self'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", p, csp, want)
			}
		}
		if w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %v", p, w.Header())
		}
	}
	for _, q := range []keyPageReq{
		{method: "GET", path: ChatPagePath + "/models"},
		{method: "GET", path: ChatPagePath + "/no-such-file"},
		{method: "GET", path: ChatPagePath + "/static/../index.html"},
		{method: "POST", path: ChatPagePath + "/anthropic/v1/messages"},
		{method: "POST", path: ChatPagePath + "/anthropic/v1/files"},
		{method: "DELETE", path: ChatPagePath + "/anthropic/v1/files/file_x"},
		{method: "POST", path: ChatPagePath + "/v1/tools/asr"},
		{method: "POST", path: ChatPagePath + "/v1/tools/tts"},
		{method: "POST", path: ChatPagePath + "/"},
	} {
		q.from = remote
		if w := q.do(h); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s with no key: %d", q.method, q.path, w.Code)
		}
	}
	// Alice's key may use plan/m1 alone: the picker lists that, and a
	// model she may not use, picked before, isn't chatted with
	w = keyPageReq{method: "GET", path: ChatPagePath + "/models", from: remote, header: map[string]string{"Authorization": "Bearer " + secrets[0]}}.do(h)
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Default string `json:"default"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Data) != 1 || list.Data[0].ID != "plan/m1" || list.Default != "plan/m1" {
		t.Fatalf("Alice's models: %d %s", w.Code, w.Body.String())
	}
	r := httptest.NewRequest("GET", ChatPagePath+"/models", nil)
	r.AddCookie(&http.Cookie{Name: chatModelCookie, Value: "plan%2Fm2"})
	if got := chatModel(r); got != "plan/m1" && got != "plan/m2" {
		t.Fatal("the picker's model", got)
	}
}

// A conversation the page sends back is what the model is asked: the
// page's DeepSeek identity isn't, its reminder of the day is a system
// line, a file it attached is the file, one magpie no longer has says
// so, and a page read before goes after the question it was read for,
// its text from the result's signature.
func TestChatPageConversation(t *testing.T) {
	fresh(t)
	r := httptest.NewRequest("POST", ChatPagePath+"/anthropic/v1/messages", nil)
	chatFiles.Lock()
	chatFiles.m["file_txt"] = &chatUpload{owner: chatOwner(r), name: "notes.md", mime: "text/plain", kind: "text", data: []byte("# Notes\nhello")}
	chatFiles.m["file_bob"] = &chatUpload{owner: "someone else", name: "bob.txt", mime: "text/plain", kind: "text", data: []byte("Bob's")}
	chatFiles.Unlock()
	t.Cleanup(func() {
		chatFiles.Lock()
		delete(chatFiles.m, "file_txt")
		delete(chatFiles.m, "file_bob")
		chatFiles.Unlock()
	})
	body := `{"model":"deepseek-flash","system":"` + chatDemoSystem + `",
		"thinking":{"type":"enabled"},"title":{"enabled":true},
		"tools":[{"type":"deepseek_web_search","name":"deepseek_web_search"},{"type":"deepseek_read_url","name":"deepseek_read_url"}],
		"messages":[
		{"role":"latest_reminder","content":"2026-11-14,Saturday,,Web,zh-CN"},
		{"role":"user","content":[{"type":"text","text":"Read https://go.dev for me\nplease"},{"type":"document","source":{"type":"file","file_id":"file_txt"}}]},
		{"role":"assistant","content":[
			{"type":"thinking","thinking":"hm","signature":""},
			{"type":"server_tool_use","id":"t1","name":"deepseek_read_url","kind":"read_link","input":{"action":"read_link","url":"https://go.dev"}},
			{"type":"web_fetch_tool_result","tool_use_id":"t1","kind":"read_link","content":{"type":"web_fetch_result","url":"https://go.dev/","content":{"type":"document","source":{"type":"text","media_type":"text/plain","data":""},"title":"Go"},"published_at":null},"signature":"` + chatSign("Go is a language.") + `"},
			{"type":"text","text":"Go is a language."}]},
		{"role":"user","content":[{"type":"text","text":"And Bob's?"},{"type":"document","source":{"type":"file","file_id":"file_bob"}}]}]}`
	var in chatRequest
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		t.Fatal(err)
	}
	out, title := chatUpstream(r, &in, "deep/deepseek-v4.1-flash")
	if title != "Read https://go.dev for …" {
		t.Fatalf("title %q", title)
	}
	sys, _ := out["system"].(string)
	if strings.Contains(sys, "DeepSeek") || !strings.Contains(sys, "2026-11-14, Saturday") || !strings.Contains(sys, "zh-CN") || strings.Contains(sys, "The user is in") {
		t.Fatalf("system %q", sys)
	}
	got, _ := json.Marshal(out["messages"])
	for _, want := range []string{
		`"text":"File notes.md`,                                                       // the attached file
		`Content of https://go.dev/:\n\nGo is a language.`,                            // the page read before
		`{"content":[{"text":"Go is a language.","type":"text"}],"role":"assistant"}`, // no unsigned thinking, no tool blocks
		`no longer available`,                                                         // Bob's file isn't this caller's
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("messages lack %s:\n%s", want, got)
		}
	}
	if strings.Contains(string(got), "Bob's\"") || strings.Contains(string(got), "deepseek_read_url") {
		t.Errorf("messages: %s", got)
	}
	tools, _ := json.Marshal(out["tools"])
	if !strings.Contains(string(tools), `"web_search_20250305"`) || !strings.Contains(string(tools), `"name":"read_url"`) || strings.Contains(string(tools), "deepseek") {
		t.Errorf("tools %s", tools)
	}
	if out["stream"] != true {
		t.Error("not streamed")
	}
}

// A question the page searches for asks the model for a thorough,
// cited answer from the results (heyiwei5 on X: searched answers were a
// few lines); read_url is named only when the page reads links, and a
// question not searched for gets no such line. The line goes to the
// model's vendor, so it names neither magpie nor a vendor.
func TestChatPageSearchLine(t *testing.T) {
	fresh(t)
	r := httptest.NewRequest("POST", ChatPagePath+"/anthropic/v1/messages", nil)
	system := func(tools string) string {
		t.Helper()
		var in chatRequest
		body := `{"model":"deepseek-flash","system":"` + chatDemoSystem + `","tools":[` + tools + `],
			"messages":[{"role":"latest_reminder","content":"2026-11-14,Saturday,,Web,zh-CN"},{"role":"user","content":"What changed in Go 1.26?"}]}`
		if err := json.Unmarshal([]byte(body), &in); err != nil {
			t.Fatal(err)
		}
		out, _ := chatUpstream(r, &in, "deep/deepseek-v4.1-flash")
		sys, _ := out["system"].(string)
		return sys
	}
	search := `{"type":"deepseek_web_search","name":"deepseek_web_search"}`
	read := `{"type":"deepseek_read_url","name":"deepseek_read_url"}`

	both := system(search + "," + read)
	if !strings.Contains(both, "thoroughly") || !strings.Contains(both, "cite the pages") || !strings.Contains(both, "with read_url") || !strings.Contains(both, "2026-11-14, Saturday") {
		t.Errorf("searching and reading: %q", both)
	}
	if only := system(search); !strings.Contains(only, "thoroughly") || strings.Contains(only, "read_url") {
		t.Errorf("searching only: %q", only)
	}
	for _, tools := range []string{"", read} {
		if sys := system(tools); strings.Contains(sys, "thoroughly") || strings.Contains(sys, "cite") {
			t.Errorf("not searching (%s): %q", tools, sys)
		}
	}
	names := regexp.MustCompile(`(?i)\b(magpie|deepseek|claude|anthropic|openai|chatgpt|gpt\S*|gemini|google|bing|grok|xai|kimi|moonshot|qwen|alibaba|zhipu|glm|mistral|llama|meta|copilot|github|codex|cursor|brave|tavily|exa|perplexity|jina|serper|volcengine|doubao|minimax)\b`)
	for _, line := range []string{chatSearchLine, chatReadLine, both} {
		line = strings.ReplaceAll(line, "2026-11-14, Saturday", "")
		if m := names.FindString(line); m != "" {
			t.Errorf("the line names %q: %q", m, line)
		}
	}
}

// A question the page asks is answered by a magpie model that can't
// search: magpie searches for it (shown as DeepSeek's search, with the
// pages found), reads a link it asks for (shown as DeepSeek's link
// reading, the model given the page's text), and the answer comes in
// the same reply, titled, with every round's tokens.
func TestChatPageSearchesAndReadsLinks(t *testing.T) {
	fresh(t)
	search := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"claude-haiku-4-5"}]}`)
		case "/v1/messages":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"s","type":"message","role":"assistant","model":"claude-haiku-4-5","content":[
				{"type":"server_tool_use","id":"srv","name":"web_search","input":{"query":"go"}},
				{"type":"web_search_tool_result","tool_use_id":"srv","content":[
					{"type":"web_search_result","title":"Go downloads","url":"https://www.go.dev/dl/","encrypted_content":"EqoB","page_age":"1 day ago"}]},
				{"type":"text","text":"Go 1.27.1 is out."}],
				"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":5}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer search.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><head><title>Release notes</title></head><body><p>Go 1.27.1 fixes the linker.</p></body></html>`)
	}))
	defer site.Close()
	was := webFetchClient
	webFetchClient = site.Client()
	defer func() { webFetchClient = was }()

	var mu sync.Mutex
	var asked []string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case strings.Contains(string(b), "fixes the linker"):
			io.WriteString(w, sse(`data: {"id":"c","choices":[{"index":0,"delta":{"role":"assistant","content":"The linker is fixed."}}]}`,
				`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":40,"completion_tokens":4}}`,
				`data: [DONE]`))
		case strings.Contains(string(b), "Go downloads"):
			io.WriteString(w, sse(`data: {"id":"c","choices":[{"index":0,"delta":{"role":"assistant","content":"Reading it, from https://www.go.dev/dl/."}}]}`,
				`data: {"id":"c","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_2","type":"function","function":{"name":"read_url","arguments":"{\"url\":\"`+site.URL+`/notes\"}"}}]}}]}`,
				`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":30,"completion_tokens":3}}`,
				`data: [DONE]`))
		default:
			io.WriteString(w, sse(`data: {"id":"c","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"latest go\"}"}}]}}]}`,
				`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":20,"completion_tokens":2}}`,
				`data: [DONE]`))
		}
	}))
	defer model.Close()
	hosts := searchHosts[provider.Anthropic]
	searchHosts[provider.Anthropic] = append(hosts, provider.HostOf(search.URL))
	defer func() { searchHosts[provider.Anthropic] = hosts }()
	for _, p := range []provider.Provider{
		{ID: "srch", Name: "Search", Key: "k", Anthropic: search.URL},
		{ID: "deep", Name: "Deep", Key: "k", Chat: model.URL, Models: []string{"deepseek-v4.1-flash"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := provider.Find("srch")
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}

	body := `{"model":"deepseek-flash","system":"` + chatDemoSystem + `","thinking":{"type":"disabled"},"title":{"enabled":true},
		"tools":[{"type":"deepseek_web_search","name":"deepseek_web_search"},{"type":"deepseek_read_url","name":"deepseek_read_url"}],
		"messages":[{"role":"latest_reminder","content":"2026-11-14,Saturday,Beijing,Web,en-US"},{"role":"user","content":"What's new in Go?"}]}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", ChatPagePath+"/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "magpie-deepseek-chat")
	New().Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
	evs := events(rec.Body.String())
	var kinds []string
	var text string
	var delta map[string]any
	var cited []string
	indices := map[float64]bool{}
	for _, ev := range evs {
		switch ev["type"] {
		case "content_block_start":
			cb := ev["content_block"].(map[string]any)
			i := ev["index"].(float64)
			if indices[i] {
				t.Fatalf("index %v twice: %s", i, rec.Body.String())
			}
			indices[i] = true
			k := cb["type"].(string)
			if n, ok := cb["name"].(string); ok {
				k += ":" + n
			}
			kinds = append(kinds, k)
			switch cb["type"] {
			case "server_tool_use":
				in := cb["input"].(map[string]any)
				if cb["name"] == "deepseek_web_search" && (cb["kind"] != "search" || in["action"] != "search" || in["queries"].([]any)[0] != "latest go") {
					t.Errorf("search call %v", cb)
				}
				if cb["name"] == "deepseek_read_url" && (cb["kind"] != "read_link" || in["url"] != site.URL+"/notes") {
					t.Errorf("read call %v", cb)
				}
			case "web_search_tool_result":
				items := cb["content"].([]any)
				it := items[0].(map[string]any)
				if cb["kind"] != "search" || it["url"] != "https://www.go.dev/dl/" || it["site_name"] != "go.dev" || it["page_age"] != "1 day ago" {
					t.Errorf("search result %v", cb)
				}
			case "web_fetch_tool_result":
				c := cb["content"].(map[string]any)
				doc := c["content"].(map[string]any)
				sig, _ := cb["signature"].(string)
				kept, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(sig, chatSigned))
				if cb["kind"] != "read_link" || c["type"] != "web_fetch_result" || doc["title"] != "Release notes" || !strings.Contains(string(kept), "fixes the linker") {
					t.Errorf("read result %v", cb)
				}
			}
		case "content_block_delta":
			switch d := ev["delta"].(map[string]any); d["type"] {
			case "text_delta":
				text += d["text"].(string)
			case "citations_delta":
				c := d["citation"].(map[string]any)
				cited = append(cited, c["type"].(string)+" "+c["url"].(string))
			}
		case "message_delta":
			delta = ev
		}
	}
	want := []string{"server_tool_use:deepseek_web_search", "web_search_tool_result", "text", "server_tool_use:deepseek_read_url", "web_fetch_tool_result", "text"}
	if !slices.Equal(kinds, want) {
		t.Fatalf("blocks %v, want %v\n%s", kinds, want, rec.Body.String())
	}
	// the page shows a line's sources from its citations, as Anthropic's
	// search gives them
	if !slices.Equal(cited, []string{"web_search_result_location https://www.go.dev/dl/"}) {
		t.Errorf("citations %v\n%s", cited, rec.Body.String())
	}
	if !strings.Contains(text, "Reading it, from https://www.go.dev/dl/.") || !strings.HasSuffix(text, "The linker is fixed.") {
		t.Errorf("text %q", text)
	}
	d, _ := delta["delta"].(map[string]any)
	u, _ := delta["usage"].(map[string]any)
	if d["stop_reason"] != "end_turn" || d["title"] != "What's new in Go?" || u["output_tokens"].(float64) < 4+3 {
		t.Errorf("message_delta %v", delta)
	}
	if evs[len(evs)-1]["type"] != "message_stop" {
		t.Error("no message_stop")
	}
	mu.Lock()
	defer mu.Unlock()
	first := asked[0]
	if strings.Contains(first, "DeepSeek") || strings.Contains(first, "深度求索") || !strings.Contains(first, "The user is in Beijing") || !strings.Contains(first, `"read_url"`) {
		t.Errorf("the model was asked %s", first)
	}
}

// A file the page can't send (a Word document) is answered 415, and the
// page says what it takes and what to save the file as, where it said
// "upload failed"; its own check of a file's name says the same, no longer
// that DOC, XLSX and PPT are taken (#8544).
func TestChatPageUnsupportedFileExplainsFormats(t *testing.T) {
	files, err := chatPageFiles()
	if err != nil {
		t.Fatal(err)
	}
	main := string(files[chatDemoMain])
	for _, want := range []string{
		`S=e=>415===e?.status?{key:"uploadUnsupportedFormat"}:"serverBusy"`,
		`uploadUnsupportedFormat:"` + chatUnsupportedZh + `"`,
		`uploadUnsupportedFormat:"` + chatUnsupportedEn + `"`,
	} {
		if strings.Count(main, want) != 1 {
			t.Errorf("the page's upload error doesn't say %q once", want)
		}
	}
	if strings.Contains(main, "DOC, XLSX, PPT") || strings.Contains(main, "DOC、XLSX、PPT") {
		t.Error("the page still says DOC, XLSX and PPT are taken")
	}
}

// A file the page uploads is kept for its own caller, as what a model
// can take: an image, a PDF or text; anything else is refused with what
// to do instead, and the page's DELETE drops it.
func TestChatPageFiles(t *testing.T) {
	fresh(t)
	h := New().Handler()
	upload := func(name string, data []byte) (int, map[string]any) {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		mw.WriteField("purpose", "user_data")
		fw, _ := mw.CreateFormFile("file", name)
		fw.Write(data)
		mw.Close()
		r := httptest.NewRequest("POST", ChatPagePath+"/anthropic/v1/files", &b)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	for _, c := range []struct {
		name string
		data []byte
		mime string
	}{
		{"a.png", png, "image/png"},
		{"a.pdf", []byte("%PDF-1.7\n..."), "application/pdf"},
		{"a.md", []byte("# 标题\ntext"), "text/plain"},
	} {
		code, out := upload(c.name, c.data)
		if code != 200 || out["type"] != "file" || out["mime_type"] != c.mime || out["filename"] != c.name || out["size_bytes"].(float64) != float64(len(c.data)) {
			t.Fatalf("%s: %d %v", c.name, code, out)
		}
		id := out["id"].(string)
		r := httptest.NewRequest("POST", "/", nil)
		f := chatFileOf(r, id)
		if f == nil {
			t.Fatalf("%s isn't kept", c.name)
		}
		blk := chatFileBlock(f)
		if c.mime == "image/png" && blk["type"] != "image" || c.mime == "application/pdf" && blk["type"] != "document" || c.mime == "text/plain" && blk["type"] != "text" {
			t.Errorf("%s as %v", c.name, blk["type"])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("DELETE", ChatPagePath+"/anthropic/v1/files/"+id, nil))
		if w.Code/100 != 2 || chatFileOf(r, id) != nil {
			t.Errorf("%s not deleted: %d", c.name, w.Code)
		}
	}
	if code, out := upload("a.docx", []byte("PK\x03\x04\x00\x00binary\x00")); code != http.StatusUnsupportedMediaType || !strings.Contains(out["error"].(map[string]any)["message"].(string), "PDF") {
		t.Errorf("docx: %d %v", code, out)
	}
}

// heyiwei5 on X: the page couldn't draw. With an image model to draw
// with, the model is given generate_image; its call is drawn as the
// image MCP server draws, and the page is shown the image as a markdown
// image at its file's URL on the page's own origin (which its CSP lets
// load, MAGPIE_PUBLIC_URL or not), never its bytes, which would be kept
// in the page's history. The model is told it is shown, not given the
// image. Off in Settings, there is no tool, and the picker is told so.
func TestChatPageDrawsImages(t *testing.T) {
	s, e := easeled(t)
	t.Cleanup(s.imageStore.running.Wait)
	t.Setenv("MAGPIE_PUBLIC_URL", "https://elsewhere.example.net")
	var mu sync.Mutex
	var asked []string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(string(b), "link or repeat it") {
			io.WriteString(w, sse(`data: {"id":"c","choices":[{"index":0,"delta":{"role":"assistant","content":"Here is your magpie."}}]}`,
				`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5}}`,
				`data: [DONE]`))
			return
		}
		io.WriteString(w, sse(`data: {"id":"c","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"generate_image","arguments":"{\"prompt\":\"a magpie on a branch\",\"reference_images\":[\"/etc/passwd\"]}"}}]}}]}`,
			`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":20,"completion_tokens":2}}`,
			`data: [DONE]`))
	}))
	defer model.Close()
	if err := provider.Save(provider.Provider{ID: "deep", Name: "Deep", Key: "k", Chat: model.URL, Models: []string{"deepseek-v4.1-flash"}}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(s.Handler())
	const origin = "http://127.0.0.1:3425"
	ask := func() *httptest.ResponseRecorder {
		body := `{"model":"deepseek-flash","system":"` + chatDemoSystem + `","thinking":{"type":"disabled"},
			"tools":[{"type":"deepseek_read_url","name":"deepseek_read_url"}],
			"messages":[{"role":"user","content":"Draw a magpie"}]}`
		req := httptest.NewRequest("POST", ChatPagePath+"/anthropic/v1/messages", strings.NewReader(body))
		req.RemoteAddr, req.Host = "127.0.0.1:5000", "127.0.0.1:3425"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("x-api-key", "magpie-deepseek-chat")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	images := func() any {
		req := httptest.NewRequest("GET", ChatPagePath+"/models", nil)
		req.RemoteAddr, req.Host = "127.0.0.1:5000", "127.0.0.1:3425"
		req.Header.Set("Authorization", "Bearer magpie-deepseek-chat")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var list map[string]any
		json.Unmarshal(rec.Body.Bytes(), &list)
		return list["images"]
	}
	if got := images(); got != true {
		t.Fatalf("the picker isn't told the page draws: %v", got)
	}
	rec := ask()
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var texts []string
	for _, ev := range events(rec.Body.String()) {
		switch ev["type"] {
		case "content_block_start":
			cb := ev["content_block"].(map[string]any)
			if cb["type"] == "text" {
				texts = append(texts, "")
			} else {
				t.Errorf("block %v", cb)
			}
		case "content_block_delta":
			d := ev["delta"].(map[string]any)
			texts[len(texts)-1] += d["text"].(string)
		}
	}
	if len(texts) != 2 || texts[1] != "Here is your magpie." {
		t.Fatalf("texts %q\n%s", texts, rec.Body.String())
	}
	u, ok := strings.CutPrefix(texts[0], "![image]("+origin+ImageMCPFiles)
	if !ok || !strings.HasSuffix(u, ")") || !strings.Contains(u, ".png?t=") {
		t.Fatalf("the image isn't shown at the page's origin: %q", texts[0])
	}
	got := imageGet(h, "127.0.0.1:5000", origin+ImageMCPFiles+strings.TrimSuffix(u, ")"))
	if got.Code != 200 || got.Body.String() != string(pngBytes) {
		t.Fatalf("the image's URL: %d %q", got.Code, got.Body.String())
	}
	sent := e.got("/v1/images/generations")
	if len(sent) != 1 || !strings.Contains(sent[0], `"prompt":"a magpie on a branch"`) || len(e.got("/v1/images/edits")) != 0 {
		t.Fatalf("drawn with %v, edits %v", sent, e.got("/v1/images/edits"))
	}
	mu.Lock()
	first, second := asked[0], asked[len(asked)-1]
	mu.Unlock()
	if !strings.Contains(first, `"name":"generate_image"`) || strings.Contains(first, "reference_images") {
		t.Errorf("the model wasn't given generate_image as the page's: %s", first)
	}
	if b64 := base64.StdEncoding.EncodeToString(pngBytes); strings.Contains(second, b64) || strings.Contains(second, ImageMCPFiles) || !strings.Contains(second, "link or repeat it") {
		t.Errorf("the model was given the image, or not told it is shown: %s", second)
	}

	st := settings.Load()
	st.ImageGen = "off"
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if got := images(); got != false {
		t.Fatalf("off, the picker is told the page draws: %v", got)
	}
	var in chatRequest
	json.Unmarshal([]byte(`{"messages":[{"role":"user","content":"Draw a magpie"}]}`), &in)
	r := httptest.NewRequest("POST", ChatPagePath+"/anthropic/v1/messages", nil)
	if out, _ := chatUpstream(r, &in, "deep/deepseek-v4.1-flash"); out["tools"] != nil {
		t.Errorf("off, the model is given %v", out["tools"])
	}
}

// The images a page is shown are at its own origin, which its request's
// Origin names (behind a proxy too), else the address it called.
func TestChatPageOrigin(t *testing.T) {
	for _, c := range []struct{ host, origin, want string }{
		{"127.0.0.1:3425", "", "http://127.0.0.1:3425"},
		{"127.0.0.1:3425", "https://chat.example.net", "https://chat.example.net"},
		{"192.168.1.9:3425", "null", "http://192.168.1.9:3425"},
		{"192.168.1.9:3425", "http://192.168.1.9:3425/x", "http://192.168.1.9:3425"},
	} {
		r := httptest.NewRequest("POST", ChatPagePath+"/anthropic/v1/messages", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := chatPageOrigin(r); got != c.want {
			t.Errorf("%s from %q: %s, want %s", c.host, c.origin, got, c.want)
		}
	}
}
