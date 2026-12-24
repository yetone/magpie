// Package live is a Skydive session of this magpie's: the engine is the app
// in magpie.app, or magpie's own binary again where there is none, and its
// offer goes through magpie's gateway.
package live

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive"
)

// New is a client with no session yet.
func New() *skydive.Client {
	return &skydive.Client{Spawn: spawn, Offer: offer, Used: used}
}

// engineEnv is what the engine's process keeps of magpie's environment:
// it shares the screen with a model, so it holds no key of anybody's.
var engineEnv = []string{"HOME", "USER", "LOGNAME", "PATH", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "__CF_USER_TEXT_ENCODING"}

func spawn() (skydive.Process, error) {
	exe, err := os.Executable()
	if err != nil {
		return skydive.Process{}, err
	}
	if own := ownApp(exe); own != "" {
		return spawnOwn(own)
	}
	c := proc.Command(exe, skydive.EngineCommand)
	c.Env = engineEnviron()
	in, err := c.StdinPipe()
	if err != nil {
		return skydive.Process{}, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return skydive.Process{}, err
	}
	if err := c.Start(); err != nil {
		return skydive.Process{}, err
	}
	wait := func() error { return c.Wait() } // the client's, once it has read out to its end
	return skydive.Process{In: in, Out: out, Wait: wait, Kill: func() { _ = c.Process.Kill() }}, nil
}

func engineEnviron() []string {
	env := []string{}
	for _, k := range engineEnv {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// loopback goes to the gateway on this computer, never by a proxy.
var loopback = &http.Client{Timeout: 40 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}

// offer posts a session's offer to magpie's gateway, as any client would.
func offer(ctx context.Context, body string) skydive.Reply {
	fail := func(err error) skydive.Reply {
		b, _ := json.Marshal(map[string]any{"error": map[string]string{"message": err.Error()}})
		return skydive.Reply{Status: http.StatusBadGateway, Body: string(b)}
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, gateway.URL()+skydive.SignalPath, strings.NewReader(body))
	if err != nil {
		return fail(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+gateway.OwnKeyFor("skydive"))
	if id := settings.Load().SkydivePrefs.Account; id != "" && ofChatGPT(body) {
		r.Header.Set(gateway.AccountHeader, "codex/"+id)
	}
	res, err := loopback.Do(r)
	if err != nil {
		return fail(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return fail(err)
	}
	return skydive.Reply{Status: res.StatusCode, Body: string(b), Account: res.Header.Get(gateway.AccountHeader)}
}

// ofChatGPT says an offer is for ChatGPT's own model: the account chosen on
// the Skydive page is a ChatGPT one, which another model's session isn't
// opened on.
func ofChatGPT(offer string) bool {
	var o struct{ Session struct{ Model string } }
	return json.Unmarshal([]byte(offer), &o) == nil && provider.SkydiveModel(o.Session.Model)
}

// used is how much of its fullest window the account has spent, and false
// while that isn't known.
func used(ctx context.Context, account string) (float64, bool) {
	agent, id, _ := strings.Cut(account, "/")
	if id == "" {
		return 0, false
	}
	q, ok := provider.LoginUsageByID(ctx, agent, id)
	if !ok {
		return 0, false
	}
	return fullest(q.Windows)
}

// fullest is the highest reading of the windows every model shares.
func fullest(ws []provider.QuotaWindow) (most float64, known bool) {
	for _, w := range ws {
		if w.Text || w.Unlimited || w.Lane != "" || len(w.ForModels) > 0 || w.NotReadSince != nil {
			continue
		}
		most, known = max(most, w.Used), true
	}
	return most, known
}
