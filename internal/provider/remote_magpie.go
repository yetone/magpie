package provider

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// A remote magpie is another computer's magpie gateway, shared on its
// network (Settings → Network and sharing → Share on local network), as a provider: the
// computers' agents stay wired by their own magpie, while the providers,
// routing groups and usage are the one magpie's they all share. Its
// address serves every API magpie does, so the provider speaks them all
// — Chat Completions and Responses at <address>/v1, Anthropic's Messages
// at the address — and a request goes on in the API the agent spoke. Its
// model list tells, of each model, the APIs its own provider serves it on
// (native_endpoints), and a request for one goes on one of those: turned
// into another API once, here, when it must be, never on both computers.

// Its list also has the image models the other magpie draws with, which
// it gives only to a magpie that asks for them (DrawersHeader), each
// marked "kind": "image": an older magpie would have taken one whose id
// doesn't say it draws for a model to chat with. They go on to the other
// magpie's images API, which asks their vendor as it would its own.
// Each model's label is the other magpie's name for it, with its provider
// there after it ("Claude Sonnet 5 · RelayA"), as its own agents see it:
// two of its providers' models of one name are told apart here too.
// Provider in model names Off here names each by its name there alone
// (display_name, catalog.Model's Plain), whatever that magpie's own
// setting put after it (ARNO on Discord).

// Its video models come the same way (VideomakersHeader), marked "kind":
// "video", and go on to its videos API (#545). One of either its own
// Automatic never picks (a WorkBuddy plan's, which costs the plan's
// credits) says "magpie_picked_only", and this magpie's doesn't pick it
// either: it is drawn with when picked or named (hxy920830 on X).

// Its models made for the other APIs come the same way (ServingHeader):
// its embedding, rerank, text-to-speech and speech-to-text models, each
// marked "kind": "embedding", "rerank", "speech" or "transcription", for
// this magpie's /v1/embeddings, /v1/rerank and /v1/audio routes, their
// groups and Settings › Models › Speech, and they go on to that API of
// the other magpie's. Before it they weren't listed here at all: its
// image and video models came across, its TTS and ASR models didn't
// (Hank on Discord).

// Its list also tells what each model costs there (PricesHeader): the
// price the other magpie counts its usage at — what its user set for the
// model by hand, else its provider's list price, at that provider's price
// rate — so its calls cost the same here (Sorghum on Discord). It is this
// provider's list price for the model: a price set here for it still comes
// first, as one set for any provider's list price does. A magpie tells it
// only to its own computer and to one sharing it with a gateway key, and
// one from before it tells nothing, which leaves the models priced as
// they were: by models.dev.

// Its decision models are requested with DecidersHeader, marked
// "kind": "decision", and asked at its System One API, including models
// whose names aren't Jev's.

// DrawersHeader asks a magpie's model list for its image models as well.
const DrawersHeader = "X-Magpie-Drawers"

// VideomakersHeader asks a magpie's model list for its video models as
// well: a magpie that doesn't send it would take grok-imagine-video, whose
// id says "imagine", for an image model.
const VideomakersHeader = "X-Magpie-Videomakers"

// ServingHeader asks a magpie's model list for its models made for the
// other APIs as well: embedding, rerank, speech and transcription. A
// magpie that doesn't send it is told none of them, as before; one from
// before it, asked, tells none.
const ServingHeader = "X-Magpie-Serving"

// PricesHeader asks a magpie's model list for what each model costs
// there ("magpie_price"): a magpie that doesn't send it is told nothing
// more than before.
const PricesHeader = "X-Magpie-Prices"

// DecidersHeader asks a magpie's model list for its decision models too.
const DecidersHeader = "X-Magpie-Deciders"

// SelvesHeader names magpies by their catalog.Self, comma-separated. On
// a model list it asks for, it is the magpie asking: the list it gets
// leaves out what would lead back to it, a model it had from the asker
// and a routing group whose every member goes back there (@eachg0 on X:
// two magpies each the other's remote, and the found group of a model
// both had held the asker's own one). On a request passed on to a remote
// magpie it is every magpie the request has come through, this one
// last: the remote passes over a member that goes back to one of them,
// and a magpie that finds itself in it before the last answers 508
// (the gateway's withCaller). Only a remote magpie is sent it.
const SelvesHeader = "X-Magpie-Selves"

// RemoteMagpiePreset is the preset's id.
const RemoteMagpiePreset = "remote-magpie"

// IsRemoteMagpie reports whether the provider is another magpie.
func (p *Provider) IsRemoteMagpie() bool { return p.Preset == RemoteMagpiePreset }

// remoteMagpieEndpoints puts every API on the address given, however it
// was typed: the bare host and port (plain http, which magpie serves),
// …/v1, or the Anthropic root. Its other addresses (Addresses) are
// written the same way, each once, and none the same as the first.
func (p *Provider) remoteMagpieEndpoints() {
	if !p.IsRemoteMagpie() {
		return // a custom provider's are written once its URLs are (customAddresses)
	}
	root := ""
	for _, u := range []string{p.Chat, p.Responses, p.Anthropic, p.Decide} {
		if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" {
			root = u
			break
		}
	}
	if root == "" {
		return
	}
	root = magpieRoot(root)
	p.Chat, p.Responses, p.Anthropic = root+"/v1", root+"/v1", root
	p.Decide = p.Chat
	var also []string
	for _, a := range p.Addresses {
		if a = strings.TrimRight(strings.TrimSpace(a), "/"); a == "" {
			continue
		}
		if a = magpieRoot(a); !strings.EqualFold(a, root) && !slices.ContainsFunc(also, func(b string) bool { return strings.EqualFold(a, b) }) {
			also = append(also, a)
		}
	}
	p.Addresses = also
}

// magpieRoot is the root of a magpie's address however it was typed: a
// bare host and port is plain http, and an API's path is taken off.
func magpieRoot(u string) string {
	root := strings.TrimRight(WithScheme(strings.TrimRight(strings.TrimSpace(u), "/"), "http"), "/")
	for _, suf := range []string{
		"/v1/messages/count_tokens", "/v1/messages",
		"/v1/chat/completions", "/v1/responses", "/v1/systemone",
		"/v1/embeddings", "/v1/rerank", "/v1/decisions",
		"/v1/audio/transcriptions", "/v1/audio/translations", "/v1/audio/speech",
		"/v1/images/generations", "/v1/images/edits",
		"/v1/videos", "/v1",
	} {
		if b, ok := strings.CutSuffix(root, suf); ok {
			return b
		}
	}
	return root
}

// TakesAddresses is whether the provider may have other addresses
// (Addresses): a Remote magpie, and one the user added with a base URL
// of their own (TakesInsecureTLS: acezan on Discord, a relay reached at
// more than one address). A preset's, a subscription's and a plugin's
// never do: their vendor's address is the vendor's.
func (p *Provider) TakesAddresses() bool {
	return p.Account == nil && (p.IsRemoteMagpie() || p.TakesInsecureTLS())
}

// customAddresses writes the other addresses of a provider of the user's
// own as its base URLs are written (https when no scheme is typed, no
// trailing slash), each once and none its base URL; any other provider's
// are dropped. They are kept as typed, not as roots, so the base URL
// edited later still decides how they map (customRoots).
func (p *Provider) customAddresses() {
	if !p.TakesAddresses() {
		p.Addresses = nil
		return
	}
	base, _ := p.customBase()
	var also []string
	for _, a := range p.Addresses {
		if a = p.customAddress(a); a == "" {
			continue
		}
		if !strings.EqualFold(a, base) && !slices.ContainsFunc(also, func(b string) bool { return strings.EqualFold(a, b) }) {
			also = append(also, a)
		}
	}
	p.Addresses = also
}

// customAddress is another address of a provider of the user's own as
// its base URL is written: https when no scheme is typed, no trailing
// slash, and an endpoint pasted whole cut to its base as the base URL's
// API is (openAIBase, anthropicBase…).
func (p *Provider) customAddress(a string) string {
	_, api := p.customBase()
	return customCut(api, a)
}

// customCut is u written as a base URL of api is (normalize): https when
// no scheme is typed, no trailing slash, an endpoint pasted whole cut to
// its base.
func customCut(api, u string) string {
	u = strings.TrimRight(WithScheme(strings.TrimRight(strings.TrimSpace(u), "/"), "https"), "/")
	if u == "" {
		return ""
	}
	switch api {
	case "chat", "responses":
		return openAIBase(u)
	case "anthropic":
		return anthropicBase(u)
	case "gemini":
		return GeminiBase(u)
	case "decide":
		return DecideBase(u)
	}
	return u
}

// customBase is the base URL a provider of the user's own was given, as a
// save writes it, and its API: the one it was typed for (BaseAPI), else
// its first.
func (p *Provider) customBase() (string, string) {
	if b := p.baseOf(p.BaseAPI); b != "" {
		return customCut(p.BaseAPI, b), p.BaseAPI
	}
	for _, api := range []string{"chat", "responses", "anthropic", "gemini", "decide"} {
		if b := p.baseOf(api); b != "" {
			return customCut(api, b), api
		}
	}
	return "", ""
}

// maxAddresses is how many other addresses a provider takes.
const maxAddresses = 8

// checkAddresses holds a provider's other addresses to what can be
// asked: each an http or https URL with a host.
func (p *Provider) checkAddresses() error {
	if len(p.Addresses) == 0 {
		return nil
	}
	if len(p.Addresses) > maxAddresses {
		return fmt.Errorf("%s: at most %d other addresses", p.ID, maxAddresses)
	}
	for _, a := range p.Addresses {
		u, err := url.Parse(a)
		if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("%s: %q is not an address (http://host:port)", p.ID, a)
		}
	}
	return nil
}

// failoverRoots is the addresses requests on p's behalf may go to, its
// own first, when it has others (netproxy.WithFailover); an unsaved
// test's are taken as a save would write them.
func (p *Provider) failoverRoots() []string {
	if len(p.Addresses) == 0 || !p.TakesAddresses() {
		return nil
	}
	if !p.IsRemoteMagpie() {
		return p.customRoots()
	}
	if p.Anthropic == "" {
		return nil
	}
	out := []string{p.Anthropic}
	for _, a := range p.Addresses {
		if strings.TrimSpace(a) != "" {
			out = append(out, magpieRoot(a))
		}
	}
	return out
}

// customRoots is the roots a provider of the user's own is failed over
// between. Its own is its base URL's scheme and host with the path every
// one of its URLs at that host shares (Chat …/v1, Anthropic at the host,
// Gemini …/v1beta: the host alone), so a request to any of them is under
// it and goes to the same path at another root. Another address is
// typed as the base URL is: a bare host keeps the paths as they are
// (https://b.example), one with the base URL's own path below the root
// has it taken off (https://b.example/relay/v1 for a base URL of
// https://a.example/v1 is https://b.example/relay), and any other path
// is the root's in its place.
func (p *Provider) customRoots() []string {
	base, _ := p.customBase()
	b, err := url.Parse(base)
	if base == "" || err != nil || b.Host == "" || b.Scheme != "http" && b.Scheme != "https" {
		return nil
	}
	path := b.Path
	for _, u := range []string{customCut("chat", p.Chat), customCut("responses", p.Responses), customCut("anthropic", p.Anthropic),
		customCut("gemini", p.Gemini), customCut("decide", p.Decide), customCut("", p.Decisions), customCut("", p.MediaURL), customCut("", p.ModelsURL), customCut("", p.BalanceURL)} {
		e, err := url.Parse(u)
		if u == "" || err != nil || !strings.EqualFold(e.Scheme, b.Scheme) || !strings.EqualFold(hostPort(e), hostPort(b)) {
			continue
		}
		path = sharedPath(path, e.Path)
	}
	tail := strings.TrimRight(b.Path, "/")[len(path):]
	out := []string{b.Scheme + "://" + b.Host + path}
	for _, a := range p.Addresses {
		u, err := url.Parse(p.customAddress(a))
		if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
			continue
		}
		at := u.Path
		if at == "" {
			at = path
		} else if tail != "" && strings.HasSuffix(at, tail) {
			at = strings.TrimSuffix(at, tail)
		}
		r := u.Scheme + "://" + u.Host + at
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, r) }) {
			out = append(out, r)
		}
	}
	return out
}

// sharedPath is the longest run of whole segments a and b both start
// with, without a trailing slash: "/v1" and "/v1beta" share "".
func sharedPath(a, b string) string {
	as := strings.Split(strings.Trim(a, "/"), "/")
	bs := strings.Split(strings.Trim(b, "/"), "/")
	out := ""
	for i := 0; i < len(as) && i < len(bs) && as[i] != ""; i++ {
		if as[i] != bs[i] {
			break
		}
		out += "/" + as[i]
	}
	return out
}

// listHeaders are the headers p's model list is asked with: a remote
// magpie is asked for its image, video, decision, embedding, rerank,
// speech and transcription models too, and its prices.
// Its key goes as x-api-key whatever the user's headers say (remoteKey).
// A list is no turn of a conversation: ${sessionId} and ${threadId} in a
// value are an id of the list's own (conversation.go).
func (p *Provider) listHeaders() map[string]string {
	h := p.SentHeaders(context.Background())
	if !p.IsRemoteMagpie() {
		return h
	}
	h = maps.Clone(h)
	if h == nil {
		h = map[string]string{}
	}
	for k := range h {
		if strings.EqualFold(k, "x-api-key") {
			delete(h, k)
		}
	}
	h[DrawersHeader] = "1"
	h[VideomakersHeader] = "1"
	h[PricesHeader] = "1"
	h[DecidersHeader] = "1"
	h[ServingHeader] = "1"
	h[SelvesHeader] = catalog.Self()
	return h
}

// listHeadersAt is listHeaders for a list asked at u: at OpenCode's
// gateway with a session of the list's own (OpenCodeSession), unless the
// user set one on the provider.
func (p *Provider) listHeadersAt(u string) map[string]string {
	h := p.listHeaders()
	if p.Account == nil && !p.IsPlugin() && (p.Preset == "commandcode" || CommandCodeURL(u)) {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(h)), func(k string) bool { return strings.EqualFold(k, CommandCodeSessionHeader) }) {
			h = maps.Clone(h)
			if h == nil {
				h = map[string]string{}
			}
			h[CommandCodeSessionHeader] = OwnConversation("magpie-").Session
		}
	}
	if !OpenCodeURL(u) {
		return h
	}
	for k := range h {
		if strings.EqualFold(k, "x-opencode-session") {
			return h
		}
	}
	h = maps.Clone(h)
	if h == nil {
		h = map[string]string{}
	}
	id := openCodeSession("")
	h["X-Opencode-Session"], h["X-Opencode-Session-Id"] = id, id
	// as OpenCode 2 asks its gateway (#3491), unless the user set their own
	if !slices.ContainsFunc(slices.Collect(maps.Keys(h)), func(k string) bool { return strings.EqualFold(k, "User-Agent") }) {
		h["User-Agent"] = OpenCodeUserAgent()
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(h)), func(k string) bool { return strings.EqualFold(k, "x-opencode-client") }) {
		h["X-Opencode-Client"] = "cli"
	}
	return h
}

// remotePrice is what a remote magpie's list said its model of the id own
// costs there, if it said.
func (p *Provider) remotePrice(own string) (catalog.Price, bool) {
	if !p.IsRemoteMagpie() {
		return catalog.Price{}, false
	}
	for _, m := range p.liveByOwnID(own) {
		if m.Price != nil {
			return *m.Price, true
		}
	}
	return catalog.Price{}, false
}

// RemotePriced reports whether the model's list price is the one a remote
// magpie's list gave, for the editor to say whose it is.
func (p *Provider) RemotePriced(model string) bool {
	_, ok := p.remotePrice(p.OwnModelID(model))
	return ok
}

// RemoteVia is the magpies a remote magpie's model passes through to its
// vendor, as its list said, that magpie last (catalog's magpie_via.go);
// nil for another provider's, or a list from a magpie from before.
func (p *Provider) RemoteVia(model string) []string {
	if !p.IsRemoteMagpie() {
		return nil
	}
	for _, m := range p.liveByID(model) {
		if len(m.Via) > 0 {
			return m.Via
		}
	}
	return nil
}

// RemoteGroupModel reports whether model is one of a remote magpie's
// routing groups, as its list said (magpie_by), not a model it serves:
// a group here that holds one takes on its way (the gateway's viaOf).
func (p *Provider) RemoteGroupModel(model string) bool {
	if !p.IsRemoteMagpie() {
		return false
	}
	for _, m := range p.liveByID(model) {
		if m.RoutingGroup() {
			return true
		}
	}
	return false
}

// RemotePrefers is the API a remote magpie's list says it asks the model
// on best (magpie_prefers, PreferredEndpoint there); "" for another
// provider's model, or one from a magpie from before it said.
func (p *Provider) RemotePrefers(model string) Protocol {
	if !p.IsRemoteMagpie() {
		return ""
	}
	for _, m := range p.liveByID(model) {
		if m.Prefers != "" {
			return Protocol(m.Prefers)
		}
	}
	return ""
}

// RemoteChatPDF reports whether a remote magpie's list says it safely accepts
// inline PDFs as Chat Completions file parts for model (magpie_chat_pdf).
func (p *Provider) RemoteChatPDF(model string) bool {
	if !p.IsRemoteMagpie() {
		return false
	}
	for _, m := range p.liveByID(model) {
		if m.ChatPDF {
			return true
		}
	}
	return false
}

// RemoteChatOffice reports whether a remote magpie's list says it safely
// accepts inline Office/OpenDocument files as Chat Completions file parts for
// model (magpie_chat_office).
func (p *Provider) RemoteChatOffice(model string) bool {
	if !p.IsRemoteMagpie() {
		return false
	}
	for _, m := range p.liveByID(model) {
		if m.ChatOffice {
			return true
		}
	}
	return false
}
