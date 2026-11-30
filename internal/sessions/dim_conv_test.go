package sessions

import (
	"slices"
	"testing"
)

// quentin_hsu on X: Routing named no Dim request. A Dim session lists
// the gateway's key for its requests (DimConv of its first prompt) among
// its Convs. The input/message events are the ones real dim
// 0.1.0-alpha.30 kept for two sessions (the home folder renamed): its
// runtime's <dim-state> raw blocks first, then the prompt typed, on chat
// completions and on Responses. The gateway's TestDimRequestsAreKeyedBy
// TheirFirstPrompt hashes the requests sent in the same sessions.
func TestDimSessionConvIsItsFirstPrompt(t *testing.T) {
	setup(t)
	_, w := dimFixture(t, "wal")
	const chat, resp = "27c0396c-9f5f-478d-a671-d64505b5d3b1", "2a193630-0593-4c37-86ab-812e26f649e3"
	state := []string{
		`{"blocks":[{"type":"raw","text":"<dim-state source=\"dim/environment/clients\">No client connection is attached.</dim-state>"}]}`,
		`{"blocks":[{"type":"raw","text":"<dim-state source=\"dim/environment/context\">\n<cwd>/Users/me/proj</cwd>\n<home>/Users/me</home>\n<shell>/bin/zsh</shell>\n<shell_edition>zsh</shell_edition>\n<shell_guidance>Use POSIX shell syntax. Quote paths with single quotes and escape an embedded single quote as '\\''.</shell_guidance>\n<shell_output_encoding>utf8</shell_output_encoding>\n<platform>darwin</platform>\n<timezone>Asia/Shanghai</timezone>\n</dim-state>","key":"state:dim/environment/context:{\"kind\":\"branch\",\"timeline\":\"main\"}"}],"mode":"append"}`,
		`{"blocks":[{"type":"raw","text":"<dim-state source=\"dim/environment/date\">2026-12-01</dim-state>","key":"state:dim/environment/date:{\"kind\":\"branch\",\"timeline\":\"main\"}"}],"mode":"append"}`,
		`{"blocks":[{"type":"raw","text":"<dim-state source=\"dim/settings/execution\">Execution sandbox: off. New processes run with the host's normal access.</dim-state>"}]}`,
		`{"blocks":[{"type":"raw","text":"<dim-state source=\"dim/environment/clients\">1 client connection attached:\n- cli \"dimcode\" (claimed)</dim-state>"}]}`,
	}
	prompts := map[string]struct{ data, typed string }{
		chat: {`{"submission_id":"8d564c97-9aa9-40c9-91cf-d1e335369224","user":{"content":[{"type":"text","text":"Please fix the flaky login test"}]},"mode":"queue"}`, "Please fix the flaky login test"},
		resp: {`{"submission_id":"887495f5-b3af-4023-b090-02be67b30bb2","user":{"content":[{"type":"text","text":"修一下 \"login\" 测试\nsecond line\ttab"}]},"mode":"queue"}`, "修一下 \"login\" 测试\nsecond line\ttab"},
	}
	at := dimBase + 400_000
	for _, id := range []string{chat, resp} {
		w.session(id, "", "client", "fake-model", at, "/Users/me/proj", prompts[id].typed)
		for _, d := range state {
			at += 10
			w.event(id, "input/message", at, d)
		}
		at += 100
		w.event(id, "input/message", at, prompts[id].data)
		// the session's later prompts and runtime state change nothing
		at += 100
		w.event(id, "input/message", at, state[0])
		w.event(id, "input/message", at+50, dimUser("and the signup test"))
	}
	list := List(0)
	for id, p := range prompts {
		s := dimListed(t, list, id)
		if want := DimConv(p.typed); !slices.Equal(s.Convs, []string{want}) {
			t.Errorf("%s: Convs %v, want [%s]", id, s.Convs, want)
		}
	}
	// the title Routing asks for the session a route is named by
	if got := Titles([]string{"dim:" + chat})["dim:"+chat]; got != "Please fix the flaky login test" {
		t.Errorf("title of dim:%s = %q", chat, got)
	}
	// the fixture's shop: its first prompt is the first of two text blocks
	shop := dimListed(t, list, dimShop)
	if want := DimConv("列出这个项目里的 Go 文件"); !slices.Equal(shop.Convs, []string{want}) {
		t.Errorf("shop: Convs %v, want [%s]", shop.Convs, want)
	}
	// no prompt, no key
	if got := DimConv(" \n"); got != "" {
		t.Errorf("DimConv of no words = %q", got)
	}
}
