package gui

import (
	"cmp"
	"context"
	"encoding/base64"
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
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/autostart"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/egress"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazy"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
	"github.com/yetone/magpie/internal/upstream"
	"github.com/yetone/magpie/internal/usage"
)

// The providers page: the vendors the user added, the presets they can add
// with one key, the gateway that fronts them, and who is routed where.

// givenPersistent are the levels a model whose own aren't known can be
// given where Persistent is one of them (provider.HandLevels).
var givenPersistent = append(slices.Clone(provider.Levels), provider.PersistentEffort)

type modelJSON struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`              // the user's name for it, if they gave one
	Default string   `json:"default,omitempty"` // its own name, when the user gave it another
	Plain   string   `json:"plain,omitempty"`   // a remote magpie's model's name there alone, when Name has its provider there after it (catalog.Model's)
	By      string   `json:"by,omitempty"`      // a remote magpie's model's provider there, the first in a chain (catalog.Model's)
	Kept    []string `json:"kept,omitempty"`    // the reasoning levels the user keeps of Efforts, when not all
	Efforts []string `json:"efforts,omitempty"`
	Given   bool     `json:"given,omitempty"` // its levels aren't known: Efforts are those it can be given, Kept those it was
	// Twin: the agents' lists show another model by its name, so it keeps
	// its provider's after it under Off too (provider.NamesListed)
	Twin bool `json:"twin,omitempty"`
	// Reasonless: the user said it takes no reasoning ask
	// (provider.SetModelReasonless): none of Efforts is kept, and none is sent
	Reasonless bool    `json:"reasonless,omitempty"`
	Images     bool    `json:"images"`              // agents are told it can see images
	ImageSet   bool    `json:"imageSet,omitempty"`  // the user said so, rather than its vendor
	Own        bool    `json:"ownImages,omitempty"` // its vendor's answer, which a staged Restore default shows
	On         bool    `json:"on"`                  // exposed to agents
	Best       bool    `json:"best,omitempty"`      // the newest of its family in the list: what Best in family serves (provider.NewestInFamily)
	Found      bool    `json:"found,omitempty"`     // listed for Bedrock after its preset's, so not served with none picked (provider.FoundOnBedrock)
	Context    int     `json:"context,omitempty"`   // the window agents are told: the user's, else Listed
	Whole      int     `json:"whole,omitempty"`     // the window prompt and reply share, when models.dev gives one larger than Context, its input limit (catalog.WholeOf; plugins#2380): what the context badge says
	Output     int     `json:"output,omitempty"`    // the reply limit agents are told: provider.ReplyLimit within Context (provider.OutputWithin)
	Listed     int     `json:"listed,omitempty"`    // its window before the user's: its vendor's list's, else models.dev's; absent when Context
	Max        int     `json:"max,omitempty"`       // the most its context may be set to, above Listed
	Free       bool    `json:"free,omitempty"`      // costs the subscription nothing
	Zero       bool    `json:"zero,omitempty"`      // listed at $0 on this provider (provider.PricedFree), where Free is the vendor's word
	Rate       float64 `json:"rate,omitempty"`      // the credits a request costs the subscription, as a multiple
	RateWas    float64 `json:"rateWas,omitempty"`   // the rate before a discount running now
	Tag        string  `json:"tag,omitempty"`       // its plugin's own few words on it (m.tag), drawn beside Load
	TagListed  *string `json:"tagListed,omitempty"` // the tag it was listed with, when its plugin changed it since (Tag is then the changed one)
	// Load is how busy its plugin last said the model is, a percent, when
	// that was within plugin.LoadFresh (magpie.load); nil when unknown.
	// Over accounts that differ it is the least busy one's, LoadTo the
	// busiest's, and Loads each named account's, a lone one's too (Axel
	// Burks on Discord: each account's plan, permissions and pool make its
	// load its own)
	Load   *float64               `json:"load,omitempty"`
	LoadTo *float64               `json:"loadTo,omitempty"`
	Loads  []provider.AccountLoad `json:"loads,omitempty"`

	API   string   `json:"api,omitempty"`   // the one API the user said it is asked on
	Auto  []string `json:"auto,omitempty"`  // the APIs its vendor's list says it is served on, what Auto asks it on
	NoAPI bool     `json:"noAPI,omitempty"` // the provider has a URL for none of them: agents aren't offered it (provider.NoAPIFor, #2094)
	Same  string   `json:"same,omitempty"`  // the model the user said it is the same as, for the groups magpie finds (#583)
	Merge string   `json:"merge,omitempty"` // what those groups merge it by when the user says nothing; absent when ID
	Kind  string   `json:"kind,omitempty"`  // what the user said it makes: image or video (#1399)
	// Inputs are the media beyond text and images its source listed it
	// takes, video and audio (catalog.Model.InputModalities; pingqipai3 on X)
	Inputs []string `json:"inputs,omitempty"`
	// Maker is the logo of the model's maker, as its id or else its name
	// says (agent.ModelIcon, what the agents' pickers draw beside it), ""
	// for one magpie doesn't know: the editor draws its models by maker
	// (modelorder.js; WJaunita45604 on X)
	Maker string `json:"maker,omitempty"`
	// Route: one of a Remote magpie's routing groups, as its list said
	// (catalog.Model.RoutingGroup), which the editor draws first under
	// Routing groups, not by a maker its name looks like (maohy915 on X)
	Route bool `json:"route,omitempty"`
	// Local: a server on a computer of the Remote magpie's user runs it
	// there, as its list said (catalog.Model.Local), which the editor
	// draws after the routing groups under that server's name (By), not
	// among the makers (maohy915 on X)
	Local bool `json:"local,omitempty"`
	// Released is the day it came out, its list's or else models.dev's
	// (catalog.ReleasedOf): a maker's models are drawn the newest first
	// (elis_pina on X); "" when neither dates it
	Released string `json:"released,omitempty"`
	// Headers are the request headers the user gave the model, sent after
	// the provider's (provider.SetModelHeaders)
	Headers map[string]string `json:"headers,omitempty"`
	// System is the system prompt the user gave the model, added after the
	// agent's own (provider.SetModelSystemPrompt)
	System string `json:"system,omitempty"`
	// Note is the one line the user gave the model, shown under its name
	// in Claude Desktop's model menu (provider.SetModelNote)
	Note string `json:"note,omitempty"`
	// Tier is the speed the user gave the model, "priority" or "ultrafast"
	// (provider.SetModelTier); CanFast says it has a fast mode to give,
	// CanUltra that an account offers the faster one (kdajenks on X),
	// FastExtra that it is a Claude account's, billed by Anthropic as
	// extra usage (provider.FastExtra)
	Tier      string `json:"tier,omitempty"`
	CanFast   bool   `json:"canFast,omitempty"`
	CanUltra  bool   `json:"canUltra,omitempty"`
	FastExtra bool   `json:"fastExtra,omitempty"`
	// Upstream is the provider at OpenRouter the user sends the model to
	// (provider.SetModelUpstream), "" for OpenRouter's own choice
	Upstream string `json:"upstream,omitempty"`
	// Proxy is the model's own way out (provider.SetModelProxy), "" for
	// the provider's
	Proxy string `json:"proxy,omitempty"`
	// EffortBy is the decision model that picks the model's reasoning for
	// each turn (provider.SetModelEffortBy), "" for the agent's
	EffortBy string `json:"effortBy,omitempty"`
	// Listed is the reasoning levels the vendor's list gives a model the
	// user said takes others (Override, provider.ModelEffortOverrides,
	// #8107), which Efforts are then. FastOffered is the user's word that
	// it serves Fast though the list offers no tier, which Offers says
	// can be given (provider.FastOffered)
	ListedEfforts []string `json:"listedEfforts,omitempty"`
	Override      bool     `json:"override,omitempty"`
	FastOffered   bool     `json:"fastOffered,omitempty"`
	Offers        bool     `json:"offers,omitempty"`
	// Vendor is the provider's own id of a model the user lists by
	// another (provider.SetModelID), "" for one listed by its own; IDs
	// says the provider's models can be given ids at all (a key's)
	Vendor string `json:"vendor,omitempty"`
	IDs    bool   `json:"ids,omitempty"`
	// Desktop is the number Claude Desktop's menu says beside this model
	// (gateway.DesktopNumber), so a row of that menu can be matched to its
	// provider (#2578): only for a model Claude Desktop, installed here,
	// is shown and names after its own catalog, "" for every other.
	Desktop string `json:"desktop,omitempty"`
	// Disabled is the pattern of Settings' disabled models (#1867) that
	// turns it off, "" for a model that isn't
	Disabled string `json:"disabled,omitempty"`
	// what it costs, USD per million tokens (#819): the price the user set
	// for it, and its list price, its vendor's else its maker's, before the
	// provider's price rate
	Price *catalog.Price `json:"price,omitempty"`
	List  *catalog.Price `json:"list,omitempty"`
	// RemoteList says the list price is what the other magpie counts the
	// model at, as its list told (a Remote magpie's), not models.dev's
	RemoteList bool `json:"remoteList,omitempty"`
	// PeakHours, for a list price with peak hours, says whether now is in
	// them and when that next changes, holidays counted here so the GUI
	// needs no holiday table (yapechan on Discord)
	PeakHours *peakHoursJSON `json:"peakHours,omitempty"`
	// ListedOutput is its reply limit before the user's Max output: its
	// vendor's list's, else models.dev's, within Listed; Model settings'
	// Max output shows it when none is set (sayagoodbyeplz on Discord)
	ListedOutput int `json:"listedOutput,omitempty"` // absent when Output
	// Keys are the ids of the provider's keys in use whose own list has
	// the model, in the keys' order, when some of them don't (cliddO11 on
	// X): absent when every key lists it. At most keysShown, with KeyCount
	// how many there are when more.
	Keys     []string `json:"keys,omitempty"`
	KeyCount int      `json:"keyCount,omitempty"`
}

// keysShown is the most key ids a model of the editor names: past that the
// editor says how many, and a provider of a thousand keys sends no list of
// them with each model.
const keysShown = 6

// keysApart is which of on (the provider's keys in use, in order; at is
// each one's place in it) listed a model, by listed (catalog.Model.Keys),
// and how many: none when every one of them did or none did, or when on is
// a single key.
func keysApart(listed, on []string, at map[string]int) ([]string, int) {
	if len(on) < 2 || len(listed) == 0 {
		return nil, 0
	}
	idx := make([]int, 0, len(listed))
	for _, id := range listed {
		if i, ok := at[id]; ok {
			idx = append(idx, i)
		}
	}
	slices.Sort(idx)
	idx = slices.Compact(idx)
	if len(idx) == 0 || len(idx) == len(on) {
		return nil, 0
	}
	n := len(idx)
	ids := make([]string, 0, min(n, keysShown))
	for _, i := range idx[:min(n, keysShown)] {
		ids = append(ids, on[i])
	}
	return ids, n
}

type providerJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// a subscription's name of the user's own, and its vendor's while
	// Name is that one (provider.DisplayName)
	DisplayName string            `json:"displayName,omitempty"`
	VendorName  string            `json:"vendorName,omitempty"`
	Icon        string            `json:"icon"`
	IconFrom    string            `json:"iconFrom,omitempty"` // the address Icon was fetched from (provider.IconFrom)
	Preset      string            `json:"preset"`
	Host        string            `json:"host"`
	Chat        string            `json:"chat"`
	Responses   string            `json:"responses"`
	Anthropic   string            `json:"anthropic"`
	Gemini      string            `json:"gemini,omitempty"` // a Gemini API's base (#1346)
	Decide      string            `json:"decide,omitempty"` // a decision API: it only routes groups
	Catalog     string            `json:"catalog"`
	Website     string            `json:"website"`
	KeysURL     string            `json:"keysUrl"`
	Headers     map[string]string `json:"headers,omitempty"`
	// JSON fields added to each request's body (provider.ExtraBody, #1604)
	ExtraBody provider.ExtraBody `json:"extraBody,omitempty"`
	// headers of the vendor's reply passed on (provider.ReplyHeaders, #4145)
	ReplyHeaders []string `json:"replyHeaders,omitempty"`
	// headers of the agent's request passed on (provider.PassHeaders)
	PassHeaders []string `json:"passHeaders,omitempty"`
	// the API the user gave a custom provider's Base URL as (BaseAPI)
	BaseAPI string `json:"baseAPI,omitempty"`
	// the Decisions URL the user set (#5749), "" to ask under Chat's
	Decisions string `json:"decisions,omitempty"`
	// whether its editor shows the Decisions URL (TakesDecisions)
	TakesDecisions bool `json:"takesDecisions,omitempty"`
	// the name the user wrote and the addresses they gave it, which Hide
	// accounts hides with the accounts (hideWords)
	HideWords []string `json:"hideWords,omitempty"`
	// the vendor searches the web by itself (provider.Searches)
	Searches bool `json:"searches"`
	// on the Cline API: its DeepSeek models are served by DeepSeek's own
	// API alone and its GLM models by Z.ai's (provider.PinUpstream), which
	// only it offers
	Cline       bool `json:"cline,omitempty"`
	PinUpstream bool `json:"pinUpstream"`
	// on this machine or the local network, set to go unmasked by
	// Settings' redaction (provider.Unredacted)
	Unredacted bool `json:"unredacted"`
	// a Chat upstream gets a conversation's reasoning_content back
	// (provider.ReplayReasoning)
	ReplayReasoning bool `json:"replayReasoning"`
	// every model of it counted free by the user's word, for Free first
	// and Cheapest (provider.CountFree)
	CountFree bool `json:"countFree,omitempty"`
	// how it bills, by the user's word ("" for magpie's reading), and as
	// it is taken: plan, payg, mixed or "" when unknown
	// (provider.BillingKind; EV_John_Liu on X)
	Billing     string `json:"billing,omitempty"`
	BillingKind string `json:"billingKind,omitempty"`
	// a provider the user added whose own HTTPS host's certificate is
	// taken as it is (provider.InsecureTLS, #2383); TakesInsecureTLS: it
	// may be, being the user's own and not a preset's or a sign-in's
	InsecureTLS      bool `json:"insecureTLS"`
	TakesInsecureTLS bool `json:"takesInsecureTLS"`
	// spoken HTTP/1.1 to, never HTTP/2 (provider.HTTP1); selected at a
	// provider's own endpoint independently of certificate verification
	HTTP1      bool `json:"http1"`
	TakesHTTP1 bool `json:"takesHTTP1"`
	// the client certificate, its key and the server CA it is reached
	// with (provider.ClientCert, #5596), as shown; TakesClientCert: it
	// may have them, being the user's own or Remote magpie
	ClientCert      string `json:"clientCert,omitempty"`
	ClientKey       string `json:"clientKey,omitempty"`
	ServerCA        string `json:"serverCA,omitempty"`
	TakesClientCert bool   `json:"takesClientCert,omitempty"`
	// the server certificate its own hosts are taken with alone, their
	// certificate otherwise unchecked (provider.ServerPin)
	ServerPin string `json:"serverPin,omitempty"`
	// Resolve: the connect addresses of its hosts (provider.Resolve);
	// TakesResolve: it may have them
	Resolve      map[string][]string `json:"resolve,omitempty"`
	TakesResolve bool                `json:"takesResolve,omitempty"`
	// Addresses: a Remote magpie's other addresses, or a custom
	// provider's backup base URLs (provider.Addresses); TakesAddresses:
	// it may have them
	Addresses      []string `json:"addresses,omitempty"`
	TakesAddresses bool     `json:"takesAddresses,omitempty"`
	// TakesServerPin: an https:// address of the user's own to pin
	// (provider.PinHosts), a preset's pointed at their own server too
	TakesServerPin bool `json:"takesServerPin,omitempty"`
	// its Responses turns over the Responses WebSocket (provider.Socket,
	// #5781, #9074, #10767): auto, on, off or "" (provider.SocketMode);
	// TakesSocket: ChatGPT, or a provider of a key with a Responses URL;
	// SocketDefault: unset goes over WebSocket (auto) vs HTTP only;
	// SocketFallback: active HTTP fallback window when auto shunned the host.
	Socket         string              `json:"socket"`
	TakesSocket    bool                `json:"takesSocket"`
	SocketDefault  bool                `json:"socketDefault,omitempty"`
	SocketFallback *socketFallbackJSON `json:"socketFallback,omitempty"`
	// asked as usual after a quota refusal or a 429, never set aside for
	// it (provider.LimitRestOff); TakesLimitRestOff: the editor offers it,
	// for a plugin's provider too (provider.TakesLimitRestOff)
	LimitRestOff bool `json:"limitRestOff"`
	// set aside for a limit only once a quota is used up
	// (provider.RateRestOff)
	RateRestOff       bool `json:"rateRestOff,omitempty"`
	TakesLimitRestOff bool `json:"takesLimitRestOff,omitempty"`
	// the most, in minutes, a limit rests it (provider.LimitRestCap), and
	// whether the last one left is never asked again in place
	// (provider.RetryInPlaceOff), offered with LimitRestOff (#1421)
	LimitRestCap    int  `json:"limitRestCap,omitempty"`
	RetryInPlaceOff bool `json:"retryInPlaceOff,omitempty"`
	// its own retry rules over Settings' (provider.RetryCount,
	// RetryCodes, PassCodes, #10287): no count is Settings'
	RetryCount *int   `json:"retryCount,omitempty"`
	RetryCodes string `json:"retryCodes,omitempty"`
	PassCodes  string `json:"passCodes,omitempty"`
	// a Remote magpie's models named by the provider serving each there
	// (provider.UpstreamProviders, lcc580 on X)
	UpstreamProviders bool `json:"upstreamProviders,omitempty"`
	// DeepSeek's own API sent an agent's images inline on every turn, not
	// once by file id (provider.ImageFilesOff, #5407); TakesImageFiles:
	// it is DeepSeek's own API, so the editor offers it
	ImageFilesOff   bool `json:"imageFilesOff"`
	TakesImageFiles bool `json:"takesImageFiles,omitempty"`
	// DeepSeek's own Anthropic API reads pages in search turns using
	// DeepSeek's native web tools and Fetch API (provider.NativeFetch);
	// TakesNativeFetch: it is DeepSeek's own Anthropic API, so the editor
	// offers it
	NativeFetch      bool `json:"nativeFetch"`
	TakesNativeFetch bool `json:"takesNativeFetch,omitempty"`
	// Volcengine Ark's pay as you go asked at its Flex tier
	// (provider.Flex, 在线推理（低优）); TakesFlex: a key of it is asked
	// there, so the editor offers it
	Flex      bool `json:"flex"`
	TakesFlex bool `json:"takesFlex,omitempty"`
	// TakesCheckin: a relay whose own daily check-in magpie can press with
	// the access token saved for its balance (provider.RelayCheckinTakes,
	// dsl_492), so its editor offers it under Advanced
	TakesCheckin bool `json:"takesCheckin,omitempty"`
	// Codex's compaction asked of it as Codex sent it, its sealed item
	// back as it came (provider.NativeCompaction, #1099); CarriesCompaction: its
	// wire can carry it, so the editor offers it
	NativeCompaction  bool `json:"nativeCompaction"`
	CarriesCompaction bool `json:"carriesCompaction,omitempty"`
	// requests go with the agent's own User-Agent, not magpie's
	// (provider.MagpieUserAgent off, #1851); OwnClient: they go as a client of
	// the vendor's own whatever is set (provider.OwnClient), so the
	// editor offers no such choice
	PassUserAgent bool `json:"passUserAgent"`
	OwnClient     bool `json:"ownClient,omitempty"`
	// its errors go to the agent as the vendor sent them, asked once
	// (provider.PassErrors, ne9ko9); TakesPassErrors: it is a provider
	// of a key, so the editor offers it
	PassErrors      bool `json:"passErrors"`
	TakesPassErrors bool `json:"takesPassErrors,omitempty"`
	// its replies are asked whole and streamed to the agent by magpie
	// (provider.StreamOff, Jacknam23118929 on X), or always asked streamed
	// and gathered into JSON for non-streaming callers (provider.StreamOnly,
	// #10980); the editor offers both in its Streaming menu (TakesStreamOff)
	StreamOff  bool `json:"streamOff"`
	StreamOnly bool `json:"streamOnly"`
	// which header its key goes in on a third-party Anthropic API
	// (provider.AuthHeader: "" both, "x-api-key", "bearer"), and whether
	// it is one that sends both by default (provider.BothAuth)
	AuthHeader string `json:"authHeader"`
	BothAuth   bool   `json:"bothAuth,omitempty"`
	// the proxy its requests go through: "" the global one, "direct"
	// none, or an address (#237)
	Proxy string `json:"proxy"`
	// the proxy of each of a subscription's accounts that has one of its
	// own, by its name in lower case; the others follow Proxy
	AccountProxies map[string]string `json:"accountProxies,omitempty"`
	// the models each account or key the user narrowed serves alone, by
	// its name in lower case or its key's id (#474); the others serve all
	AccountModels map[string][]string `json:"accountModels,omitempty"`
	// the model ids each account or key was given beyond the provider's
	// list, by the same keys (provider.AccountAdded)
	AccountAdded map[string][]string `json:"accountAdded,omitempty"`
	// the usage cap each account the user capped is held at, in percent
	// of its windows, one decimal place at most, by its name in lower case
	// (provider.AccountCaps, Provider.CapShares)
	AccountCaps map[string]float64 `json:"accountCaps,omitempty"`
	// the share of a window each account is held at where the user set
	// one for that window apart, by the account and then the window's
	// capId (provider.AccountWindowCaps); 100 is none on that window
	AccountWindowCaps map[string]map[string]float64 `json:"accountWindowCaps,omitempty"`
	// AccountWindowAmounts: a window capped at a fixed amount of its own
	// unit in place of a share (provider.AccountWindowAmounts)
	AccountWindowAmounts map[string]map[string]float64 `json:"accountWindowAmounts,omitempty"`
	// AccountWindowPaces: the windows kept to their pace, with or without
	// a share or an amount (provider.AccountWindowPaces)
	AccountWindowPaces map[string]map[string]bool `json:"accountWindowPaces,omitempty"`
	// AccountCapModels: the models alone an account's or key's caps stop,
	// where they don't stop every one (provider.AccountCapModels)
	AccountCapModels map[string][]string `json:"accountCapModels,omitempty"`
	// the names the user gave its accounts, by the account in lower
	// case (provider.AccountNames, #1515), and the name of the key plan
	// each account was found to stand in for (provider.SeatNameOf): the
	// name an account has until the user gives it one
	AccountNames map[string]string `json:"accountNames,omitempty"`
	AccountSeats map[string]string `json:"accountSeats,omitempty"`
	// the name a plugin's usage gives each account where it isn't the
	// accountId the account is kept by (Provider.PluginUser, #4416): a
	// masked phone for an IAM id, the name the account goes by until the
	// user gives it one
	AccountUsers map[string]string `json:"accountUsers,omitempty"`
	// where a custom provider's balance is asked (see provider.Balance)
	BalanceURL    string `json:"balanceURL,omitempty"`
	BalancePath   string `json:"balancePath,omitempty"`
	BalanceMethod string `json:"balanceMethod,omitempty"`
	// BalanceEvery is the least time, in minutes, between two reads of
	// one key's balance (provider.BalanceEvery), 0 for magpie's pace
	BalanceEvery int `json:"balanceEvery,omitempty"`
	// QuotaGroups are a custom provider's named allowances
	// (provider.QuotaGroup), each a window on its card
	QuotaGroups []provider.QuotaGroup `json:"quotaGroups,omitempty"`
	// NoBalanceProbe: the look for a balance query is turned off
	NoBalanceProbe bool `json:"noBalanceProbe,omitempty"`
	// the query magpie found by itself for a relay added by hand with no
	// Balance URL, and its field (provider.BalanceFound)
	BalanceFound      string `json:"balanceFound,omitempty"`
	BalanceFoundField string `json:"balanceFoundField,omitempty"`
	// BalanceQuery: a relay's or partner's preset, whose editor has the
	// Balance URL and field under Advanced, as a custom provider's does,
	// to name a query or put right the one found (#9603)
	BalanceQuery bool `json:"balanceQuery,omitempty"`
	// whether magpie looks for a balance query for it at all (the switch
	// aside), and whether it looked and found none
	BalanceProbe      bool `json:"balanceProbe,omitempty"`
	BalanceUndetected bool `json:"balanceUndetected,omitempty"`
	// its keys may have a balance typed by hand, their vendor telling
	// none (provider.TakesOwnBalance)
	TakesOwnBalance bool   `json:"takesOwnBalance,omitempty"`
	ModelsURL       string `json:"modelsURL,omitempty"`
	// where its images and videos are asked, and in which format
	// (provider.MediaURL, MediaAPI)
	MediaURL string `json:"mediaURL,omitempty"`
	MediaAPI string `json:"mediaAPI,omitempty"`
	// its vendor's list is never asked for, and only the models added by
	// id are served (provider.Provider.ListOff); TakesListOff: a key's
	// provider, where it can be turned off
	ListOff      bool `json:"listOff,omitempty"`
	TakesListOff bool `json:"takesListOff,omitempty"`
	// TakesModelHeaders: a key's provider, whose models can each be given
	// headers of their own (provider.SetModelHeaders); a signed-in
	// account's and a plugin's carry their sign-in's
	TakesModelHeaders bool `json:"takesModelHeaders,omitempty"`
	// PicksUpstream: a key's provider at openrouter.ai, whose models can
	// each be sent to one provider of OpenRouter's (provider.PicksUpstream)
	PicksUpstream bool `json:"picksUpstream,omitempty"`
	// DecideAPIKind: a provider whose models can each be asked on its
	// System One URL once it has one beside a conversation URL
	// (provider.DecideAPI); the editor offers System One then
	DecideAPIKind bool `json:"decideAPIKind,omitempty"`
	// an account-wide balance token (provider.BalanceToken): whether the
	// vendor takes one, and whether one is saved; never the token itself
	BalanceToken struct {
		Takes bool `json:"takes"`
		Set   bool `json:"set"`
	} `json:"balanceToken"`
	// a key can carry its own account's balance query, where the
	// provider's token is another account's (provider.KeyBalanceAuth)
	KeyBalanceAuth bool `json:"keyBalanceAuth,omitempty"`
	// a key can carry its own account's Volcengine access key, which its
	// plan's windows are read with where the provider's is another
	// account's (provider.KeyAccessKeys)
	KeyAccessKey bool `json:"keyAccessKey,omitempty"`
	// a StepFun provider's Step Plan windows, told to its key or to a
	// platform sign-in: which site's, whether one is kept, and whether the
	// key is told them
	StepPlan *stepPlanJSON `json:"stepPlan,omitempty"`
	// a Qwen AI platform Token Plan's windows, told only to a sign-in on
	// the platform: whether magpie has one, and whose
	QianwenPlan *qianwenPlanJSON `json:"qianwenPlan,omitempty"`
	// an OpenCode provider's free models, signed with the OpenCode
	// account signed in to in magpie: whether there is one, and whose
	// (never its token)
	OpenCodeAccount *provider.OpenCodeAccountState `json:"opencodeAccount,omitempty"`
	// a Baidu Qianfan Token Plan Personal's month, told only to a sign-in
	// on Baidu Cloud's console, brought from the user's browser as
	// StepFun's is: whether one is kept, and where and how to get one
	QianfanPlan *stepPlanJSON `json:"qianfanPlan,omitempty"`
	// a Zhipu or Z.ai key's team, for a team's GLM Coding Plan (#236):
	// set, if empty, for those providers alone, which the editor asks it of
	ZhipuTeam *provider.ZhipuTeam `json:"zhipuTeam,omitempty"`
	// a Volcengine account's access key or a Tencent Cloud account's
	// SecretId and SecretKey, which its plan's windows are read with
	// (provider.AccessKeyVendor): whether the provider takes one, whose,
	// its ID, and whether a Secret is saved; never the Secret itself
	AccessKey *accessKeyJSON `json:"accessKey,omitempty"`
	// a Google Vertex AI provider's project, location and Google
	// credentials, which it is asked with in place of a key: set for it
	// alone, which the editor asks them of
	Vertex *provider.Vertex `json:"vertex,omitempty"`
	// ModelTest is why its models can't each be sent a test request, ""
	// when they can (provider.ModelTest): the editor says so on a chip's
	// right-click rather than offer no menu
	ModelTest string `json:"modelTest,omitempty"`
	// TestsAs is the agents a model's test can be asked as
	// (provider.TestAs), for a relay that serves only them: the chip's
	// right-click offers each, and says why one can't be when it can't
	TestsAs byKey[string] `json:"testsAs,omitempty"`
	// TestPicks is the accounts or keys, on or off, when there are two
	// or more or one is off (provider.TestPicks): the chip's right-click
	// offers a test on one of them, an account off tested before it is
	// turned on
	TestPicks []provider.TestPick `json:"testPicks,omitempty"`
	// ServedCheck is how many of its signed-in accounts are on and can be
	// asked which model answers them, one only for ChatGPT's
	// (servedCheckable; gateway.ServedStats, gateway.CheckServed): the
	// account rows say which the backend moved, and a chip's right-click
	// checks each
	ServedCheck int `json:"servedCheck,omitempty"`
	// DecideTest is set when its decision models can each be sent a
	// System One question (provider.AsksDecideModels): a mixed
	// provider's Jev too, beside its conversation models
	DecideTest bool `json:"decideTest,omitempty"`
	// MarksKinds is set when its models can be said to make images or
	// videos (provider.MarksKinds, #1399): a chip's right-click offers it
	MarksKinds bool `json:"marksKinds,omitempty"`
	// Deciders explicitly identifies decision models for OpenRouter and
	// remote magpie. An empty remote list suppresses name-based guessing.
	Deciders *[]string `json:"deciders,omitempty"`

	Key struct {
		Set      bool   `json:"set"`
		Masked   string `json:"masked"`
		Optional bool   `json:"optional"`
	} `json:"key"`
	// AnonKey is the key Add another key adds when nothing is pasted
	// (provider.AnonymousKey: OpenCode Zen's public, #1795), while the
	// provider doesn't have it yet
	AnonKey string   `json:"anonKey,omitempty"`
	Ready   bool     `json:"ready"`
	Chosen  []string `json:"chosen"` // the user's explicit picks, if any
	// Match are the patterns its models are picked by (Provider.Match),
	// and Matched the models of its list they match now, beside Chosen
	Match   []string `json:"match,omitempty"`
	Matched []string `json:"matched,omitempty"`
	// Speaks: the APIs a provider of keys has a URL for, which a model's
	// own API set in the editor is checked against (NoAPI); none for a
	// sign-in, whose models are never left out for it
	Speaks []string `json:"speaks,omitempty"`
	// Persists: its models may be given Codex's Persistent by hand
	// (provider.SetsPersistent), on Responses
	Persists bool     `json:"persists,omitempty"`
	Fallback []string `json:"fallback"` // where requests go when this one can't take them
	Routing  string   `json:"routing"`  // how requests spread over its keys or accounts
	Affinity string   `json:"affinity"` // how long a conversation stays with who answered it
	// Sink: a key or account rate limited with quota left goes to the
	// back of the order (provider.Provider.Sink)
	Sink bool `json:"sink,omitempty"`
	// UseFirst: Smart puts it ahead of the other providers serving the
	// same model (provider.Provider.UseFirst), set on its own with usefirst
	UseFirst bool `json:"useFirst,omitempty"`
	// NoStandIn: never a fallback for, or a routing group's next after,
	// another provider's model (provider.Provider.NoStandIn), set on its
	// own with standin
	NoStandIn bool `json:"noStandIn,omitempty"`
	// KeepLogin: magpie keeps Codex or Claude Code signed in to the first
	// account rather than moving it on when that runs low (#524)
	KeepLogin bool `json:"keepLogin,omitempty"`
	// KeepLoginAs: the account it is kept signed in to instead of the
	// first, the gateway still trying them in their order
	KeepLoginAs string `json:"keepLoginAs,omitempty"`
	// Daybreak: the editor's Daybreak switch, "auto", "on" or "off", when a
	// ChatGPT account in magpie lists a model it may ask under OpenAI's
	// Daybreak (provider.CodexOffersDaybreak) or the choice is set; ""
	// offers none (IcyLiqu1d on X)
	Daybreak string `json:"daybreak,omitempty"`
	// SwitchOnly: magpie only moves Codex's own sign-in between its
	// accounts, never routing its requests for failover (#1907); on
	// Claude's, the accounts are kept to Claude Code's own sign-in and
	// serve no request through magpie (myduso on Discord)
	SwitchOnly bool `json:"switchOnly,omitempty"`
	// Isolated: Claude's accounts are kept apart from Claude Code's own
	// sign-in, which magpie neither reads nor switches (#9811)
	Isolated bool `json:"isolated,omitempty"`
	// KeptTo: the agent whose own sign-in alone its accounts are kept to
	// (provider.Provider.KeptToAgent), so it serves no request through
	// magpie; its row says so in place of its models
	KeptTo string `json:"keptTo,omitempty"`
	// SignInMoves: how magpie moves Codex's or Claude Code's own sign-in
	// between its accounts (provider.SignInMovesOf), said beside them
	SignInMoves *provider.SignInMoves `json:"signInMoves,omitempty"`
	// RestartApp: magpie restarts the Codex app's app-server for an
	// account change it makes by itself (provider.Provider.RestartApp)
	RestartApp bool `json:"restartApp,omitempty"`
	// AutoSwitch: under SwitchOnly, magpie moves Codex's or Claude Code's
	// sign-in, or signs agy in, to the next account with room by itself
	// (provider.Provider.AutoSwitchOn)
	AutoSwitch bool `json:"autoSwitch"`
	// SwitchNext: which account that move goes to (provider.Provider.SwitchNext)
	SwitchNext string `json:"switchNext,omitempty"`
	// PiAutoSwitch: magpie rotates Pi's own ChatGPT login (~/.pi/agent/auth.json)
	// when the account Pi uses runs out of allowance (ErEbus on Discord).
	PiAutoSwitch bool `json:"piAutoSwitch,omitempty"`
	// PiPool: optional list of ChatGPT accounts Pi's automatic rotation picks
	// from; empty means all eligible enabled accounts not held by Codex.
	PiPool []string `json:"piPool,omitempty"`
	// CodexContinue: the word magpie sends in a Codex session whose task
	// the used-up account stopped, once it switched Codex to another
	// (provider.Provider.CodexContinue); "" is off
	CodexContinue string `json:"codexContinue,omitempty"`
	// AgyWait: the switch AutoSwitch waits to make until agy and the
	// Antigravity app have quit (provider.AgyWaiting)
	AgyWait *provider.AgyWait `json:"agyWait,omitempty"`
	// Self: a Remote magpie that turned out to be this magpie (sync
	// brought it from the computer that uses this one), left out of
	// routing unless KeepSelf (provider.Provider.SelfAnswered)
	Self     bool `json:"self,omitempty"`
	KeepSelf bool `json:"keepSelf,omitempty"`
	// ThisDevice: kept on this computer, out of sync: marked so, or on its
	// loopback (provider.Provider.OnThisDevice)
	ThisDevice bool `json:"thisDevice,omitempty"`
	// LibraryMCP: a Remote magpie whose router is a Library server, or
	// is to be one (library.RemoteMCPOn)
	LibraryMCP bool `json:"libraryMCP,omitempty"`
	// LibraryShared: a Remote magpie whose Library's skills and prompts
	// are used here (library.BorrowedOn), and LibraryNote what its last
	// read said went wrong or was left as the user's (KoiLx0 on X)
	LibraryShared bool   `json:"libraryShared,omitempty"`
	LibraryNote   string `json:"libraryNote,omitempty"`
	// LibraryTakenOut and LibraryTakenSets: what was taken from it and
	// the user took out here since, which it doesn't take again until
	// Bring back (library.TakenOut, Blues on Discord)
	LibraryTakenOut  []string `json:"libraryTakenOut,omitempty"`
	LibraryTakenSets int      `json:"libraryTakenSets,omitempty"`
	// ConnectAgents: a Remote magpie whose connected agents are
	// connected here too, those installed here (agent.ConnectsAgents)
	ConnectAgents bool `json:"connectAgents,omitempty"`
	// ReportAgents: a Remote magpie told this computer's agents, for its
	// Agents page (agent.ReportsAgents)
	ReportAgents bool `json:"reportAgents,omitempty"`
	// RemoteUpdate: a Remote magpie's word on its last ask to follow
	// this magpie's version (remoteUpdateNote)
	RemoteUpdate *remoteUpdateJSON `json:"remoteUpdate,omitempty"`
	// CapStop and CapCareful: how its accounts end at their caps
	// (plugins#349), set on their own with capstop and capcareful
	CapStop    bool `json:"capStop,omitempty"`
	CapCareful bool `json:"capCareful,omitempty"`
	// how many requests each of its keys or accounts has out at once, the
	// rest queued: the user's (null: not set), and what its plugin says
	// when the user set none (provider.Concurrency)
	MaxConcurrency    *int `json:"maxConcurrency"`
	PluginConcurrency int  `json:"pluginConcurrency,omitempty"`
	// how many of its keys or accounts take requests at once, the rest
	// held back as reserves: the user's (null: not set), and what its
	// plugin says when the user set none (provider.AtOnce; 01huadalang
	// on Discord, ZCode)
	MaxAccounts    *int `json:"maxAccounts"`
	PluginAccounts int  `json:"pluginAccounts,omitempty"`
	// each key's or account's own limit over it (#892), by its name in
	// lower case or its key id; 0 there is none
	AccountConcurrency map[string]int `json:"accountConcurrency,omitempty"`
	// each subscription account's weight under By weight routing, by its
	// name in lower case; one not in it weighs 1 (provider.AccountWeights)
	AccountWeights map[string]float64 `json:"accountWeights,omitempty"`
	// how many may wait for each key or account, and for how many seconds
	// (0: no bound)
	QueueLimit int `json:"queueLimit,omitempty"`
	QueueWait  int `json:"queueWait,omitempty"`
	// none waits: past the limit a request goes to the next key, account
	// or member at once, else a 429 (provider.Provider.NoQueue)
	NoQueue bool `json:"noQueue,omitempty"`
	// the seconds its streamed replies may take to begin before the next
	// key, account or member is asked, 0 for none of its own
	// (provider.Provider.FirstToken)
	FirstToken int `json:"firstToken,omitempty"`
	// how many requests each key or account sends the vendor in any
	// minute, 0 for no limit (coeo91 on Discord)
	MaxRPM int `json:"maxRPM,omitempty"`
	// how many requests each key or account sends the vendor in any
	// stretch of so many minutes, both 0 for no limit
	// (provider.Provider.WindowRequests)
	WindowRequests int `json:"windowRequests,omitempty"`
	WindowMinutes  int `json:"windowMinutes,omitempty"`
	// how many conversations each key or account serves at once, 0 for
	// no limit (provider.Provider.MaxSessions)
	MaxSessions int `json:"maxSessions,omitempty"`
	// MaxImages is how many images one request to it may carry, by the
	// user's word: by model id, "*" for all (provider.Provider.MaxImages)
	MaxImages map[string]int `json:"maxImages,omitempty"`
	// ImageSide is the long edge, in pixels, its requests' images are
	// fitted to, 0 for as they came (provider.Provider.ImageSide)
	ImageSide int `json:"imageSide,omitempty"`
	// RateWindows are the time-of-day windows it bills at its own rate
	// (#2463), as the editor opens on them
	RateWindows []provider.RateWindow `json:"rateWindows,omitempty"`
	// RateNow is what it bills at now, the price rate times the window
	// of the hour (rateNowOf), 0 for 1×: read on this computer's clock,
	// which calls are counted on, not the browser's
	RateNow float64 `json:"rateNow,omitempty"`
	// each key's own rate on the official price, by its id, where it
	// bills apart from PriceRate (@tnt12231 on X)
	KeyPriceRates map[string]float64 `json:"keyPriceRates,omitempty"`
	// what one of a sub2api relay's dollars cost the user, and each key's
	// group rate read from the relay, by its id (@YIXIE233 on X)
	TopUpRate     float64            `json:"topUpRate,omitempty"`
	RateReadHours int                `json:"rateReadHours,omitempty"`
	KeyGroupRates map[string]float64 `json:"keyGroupRates,omitempty"`
	// what each key's read group rate is multiplied by, by its id, where
	// it isn't 1 (@YIXIE233 on X)
	KeyRateFactors map[string]float64 `json:"keyRateFactors,omitempty"`
	// each API's own rate on the official price, by chat, responses,
	// anthropic or gemini, and the APIs it has, where it has two or more
	// to rate apart (@iXerol on X)
	EndpointPriceRates map[string]float64 `json:"endpointPriceRates,omitempty"`
	RateEndpoints      []string           `json:"rateEndpoints,omitempty"`
	// the account or key each agent set to one uses, by the agent's id
	// (nb5p on Discord)
	AgentAccounts map[string]string `json:"agentAccounts,omitempty"`
	// the accounts and keys an agent may be set to, when there are two or
	// more to choose from
	AgentChoices []agentChoiceJSON `json:"agentChoices,omitempty"`
	// the agents that alone may use it, every one when none (CyberCaius on
	// Discord)
	OnlyAgents []string `json:"onlyAgents,omitempty"`

	// what it charges against the official price, 0 for that (#819)
	PriceRate float64     `json:"priceRate,omitempty"`
	Models    []modelJSON `json:"models"`            // everything the vendor lists, exposed ones flagged
	Exposed   int         `json:"exposed"`           // how many reach the agents
	Draws     int         `json:"draws,omitempty"`   // how many of its ticked models draw images (gateway.Drawers less HiddenDrawers)
	DrawIDs   []string    `json:"drawIds,omitempty"` // those models' ids, listed apart in its editor
	// the names those are shown by where one isn't its id: a ChatGPT
	// account's gpt-image-2 is its one GPT Image, whichever model its
	// backend draws with (StarBits on X read the id as an old model)
	DrawNames map[string]string `json:"drawNames,omitempty"`
	// its vendor draws with the model it picks, whichever is named: a
	// ChatGPT account's one GPT Image (gateway.VendorPicksDrawer)
	DrawPicks bool `json:"drawPicks,omitempty"`
	// those of them unticked in its editor (provider.HiddenDrawers)
	HiddenDrawers []string `json:"hiddenDrawers,omitempty"`
	// with none listed to chat with, how many embedding and rerank models
	// it lists: served on /v1/embeddings and /v1/rerank, with no pick
	Retrieval int `json:"retrieval,omitempty"`
	// its embedding and rerank models (gateway.RetrievalModels), listed
	// apart in its editor: they need no pick, and agents don't chat with
	// them, so they aren't among Models (@rfiacne on X couldn't find them)
	EmbedIDs  []string `json:"embedIds,omitempty"`
	RerankIDs []string `json:"rerankIds,omitempty"`
	// Models made for the two audio APIs, apart from chat models that
	// take audio: read-only rows, like the embedding and rerank models
	TranscribeIDs []string          `json:"transcribeIds,omitempty"`
	SpeechIDs     []string          `json:"speechIds,omitempty"`
	AudioNames    map[string]string `json:"audioNames,omitempty"`
	// those of the four kinds unticked in its editor
	// (provider.HiddenAPIModels)
	HiddenAPIModels []string `json:"hiddenApiModels,omitempty"`
	// its OpenAI Decisions models (provider.OpenAIDecisionModels; new_niu_ma
	// on X), its editor's Decisions row, and of them those the user added
	// by hand (provider.DecisionIDs); those unticked are in HiddenAPIModels
	DecisionModels []string `json:"decisionModels,omitempty"`
	DecisionIDs    []string `json:"decisionIds,omitempty"`
	// whether it has any of those kinds: the core's one test for
	// drawing their rows (retrievalRows), which costs it no room
	APIModels bool `json:"apiModels,omitempty"`
	// its video models (gateway.Videomakers), listed apart in its editor
	// as its image models are, and those unticked there
	// (provider.HiddenVideomakers)
	FilmIDs           []string          `json:"filmIds,omitempty"`
	FilmNames         map[string]string `json:"filmNames,omitempty"`
	HiddenVideomakers []string          `json:"hiddenVideomakers,omitempty"`
	// what the user said those image and video models make
	// (provider.ModelKind), by id: they aren't among Models, whose kind is
	// said there, and a chip's right-click starts from it (iceloon on X)
	MediaKinds map[string]string `json:"mediaKinds,omitempty"`
	Unlisted   bool              `json:"unlisted"` // its models serve only through routing groups
	// HideGrouped: one in a routing group is listed only through it
	// (provider.Provider.HideGrouped), LeftTo those now, by model id, with
	// the groups' names
	HideGrouped bool            `json:"hideGrouped,omitempty"`
	LeftTo      byKey[[]string] `json:"leftTo,omitempty"`
	NoModels    bool            `json:"noModels"` // Select none: none of its models served (#1818)
	// PicksAway are the picks it serves none without, its list having left
	// them out for now (provider.PicksAway): the row and the editor say so
	PicksAway []string `json:"picksAway,omitempty"`
	// Best in family: with nothing picked, only the newest model of each
	// family it lists is served (provider.Provider.BestInFamily)
	BestInFamily bool `json:"bestInFamily"`
	// Free only: with nothing picked, only the models it lists free are
	// served (provider.Provider.FreeOnly)
	FreeOnly bool `json:"freeOnly"`
	// Groups are the routing groups ("group/<id>") each of its models is
	// in, by model id: what an unlisted one is still used through, and the
	// editor names those in none
	Groups byKey[[]string] `json:"groups,omitempty"`
	// KeptBy are the routing groups listing alone (Group.Unlists) that
	// keep each of its models out of agents' lists, by model id: its own
	// "Only through routing groups" switched off doesn't bring those back
	KeptBy   byKey[[]string] `json:"keptBy,omitempty"`
	Off      bool            `json:"off"`                // switched off: kept, but agents get none of its models
	OffUntil *time.Time      `json:"offUntil,omitempty"` // switched off for a while: on again by itself then (provider.SetOffFor)
	Contexts map[string]int  `json:"contexts,omitempty"` // the windows the user set, "*" for all its models
	Outputs  map[string]int  `json:"outputs,omitempty"`  // the reply limits the user set (provider.OutputsOf)
	Compacts map[string]int  `json:"compacts,omitempty"` // where Codex and Claude Code compact on its models (provider.CompactsOf)
	Fetched  *time.Time      `json:"fetched,omitempty"`  // when the list came from the vendor; the page says how long ago in its language
	// Recent are the models its vendor's list first had in the last week,
	// its first fetch aside (provider.RecentIDs): those the editor marks
	// new where it has no record yet of what the user has seen
	Recent []string `json:"recent,omitempty"`
	// ListError is why a plugin's account has only the plugin's defaults
	// (provider.ListError): the editor says so under its models
	ListError string             `json:"listError,omitempty"`
	Agents    []providerAgent    `json:"agents"` // detected agents, current ones flagged
	Sponsored bool               `json:"sponsored"`
	KeyList   []provider.KeyInfo `json:"keyList"`           // its keys, in the order requests try them
	Account   *accountJSON       `json:"account,omitempty"` // a signed-in agent, see provider.Account
	// Move is where a built-in subscription stands with the community
	// plugin that can run it (provider.Move): set for those that have one
	Move *moveJSON `json:"move,omitempty"`
	// ProxyGone names a saved proxy this provider (or one of its accounts)
	// chooses that isn't on this computer: its requests fail until another
	// is picked, as a missing proxy never means a direct connection.
	ProxyGone string `json:"proxyGone,omitempty"`
	// Egress is where the Claude subscription's accounts' way out to the
	// internet is (internal/egress): the worst of their proxies' lookups,
	// set on the Claude row when it has accounts.
	Egress *egress.Result `json:"egress,omitempty"`
	// a subscription account's rests in force, by its user in lower case:
	// its own and each of its models' (maxleebeta on Discord: WorkBuddy's
	// 429 "将在 … 重置" rested a model, credits left, and nothing here said so)
	AccountRests map[string][]provider.KeyRest `json:"accountRests,omitempty"`
	// Budgets are a provider of API keys' budgets (provider.Budgets,
	// #1410), each with what magpie's usage says it spent in the period
	Budgets []budgetJSON `json:"budgets,omitempty"`
}

// budgetJSON is a provider's budget, what was spent of it as the gateway
// counts it (gateway.budgetHeld), and when it renews. Held: spent, or
// Unknown: the usage log can't be read, which holds the provider too.
// Used is, for a budget of tokens, the tokens it counts used.
type budgetJSON struct {
	provider.SpendCap
	Spent   float64   `json:"spent"`
	Used    int64     `json:"used,omitempty"`
	Reset   time.Time `json:"reset"`
	Held    bool      `json:"held,omitempty"`
	Unknown bool      `json:"unknown,omitempty"`
	// UnreadFile is as provider.KeySpend's
	UnreadFile *provider.UnreadFile `json:"unreadFile,omitempty"`
}

type moveJSON struct {
	Package string `json:"package"`
	// State is "" (built-in, never moved), "plugin", "back" or "failed";
	// a retired built-in's row is its plugin's, "plugin"
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// Why is a failed move's reason, which the page says in its language
	Why *provider.MoveWhy `json:"why,omitempty"`
}

// accessKeyJSON is a provider's account access key as the editor sees
// it: whose ("volcengine", "tencent"), the ID, and whether a Secret is
// saved, never the Secret.
type accessKeyJSON struct {
	Vendor    string `json:"vendor"`
	ID        string `json:"id"`
	SecretSet bool   `json:"secretSet"`
	// TokenSet is that an AWS access key has a session token saved, which
	// is never sent here either
	TokenSet bool `json:"tokenSet,omitempty"`
}

// presetAccessKey is whose account access key a preset's plans are read
// with ("volcengine", "tencent", "" for none) and, when only some of its
// regions are such a plan (Tencent Cloud's Token Plan 企业版 beside its
// personal plan and pay as you go, #1574), their ids; nil when all are.
func presetAccessKey(pr provider.PresetDef) (string, []string) {
	vendor := provider.AccessKeyVendor(provider.Provider{Chat: pr.Chat, Responses: pr.Responses, Anthropic: pr.Anthropic})
	var ids []string
	for _, r := range pr.Regions {
		if v := provider.AccessKeyVendor(provider.Provider{Chat: r.Chat, Responses: r.Responses, Anthropic: r.Anthropic}); v != "" {
			ids = append(ids, r.ID)
			if vendor == "" {
				vendor = v
			}
		}
	}
	if vendor == "" || len(ids) == len(pr.Regions) {
		return vendor, nil
	}
	return vendor, ids
}

// stepPlanJSON: whether a StepFun provider's own platform sign-in is kept,
// and where and how the user gets one
type stepPlanJSON struct {
	Site        string `json:"site"`
	SignedIn    bool   `json:"signedIn"`
	URL         string `json:"url"`
	Bookmarklet string `json:"bookmarklet"`
	// Ended: the vendor has ended the kept sign-in, and a new one is asked
	// for (Baidu Qianfan's alone tells it)
	Ended bool `json:"ended,omitempty"`
	// KeyReads: the provider's key is told its Step Plan's windows
	// (provider.StepPlanByKey), so no sign-in is asked for
	KeyReads bool `json:"keyReads,omitempty"`
}

// qianwenPlanJSON: whether magpie has a sign-in to the Qwen AI platform
// for the provider, and its account; Bailian: the plan is Alibaba Cloud
// Bailian's in Beijing, the same service, which the editor says
type qianwenPlanJSON struct {
	SignedIn bool   `json:"signedIn"`
	Account  string `json:"account,omitempty"`
	Bailian  bool   `json:"bailian,omitempty"`
}

type accountJSON struct {
	provider.Account
	Agent string `json:"agent"`     // the agent's id
	Name  string `json:"agentName"` // the agent's name, for "from Codex CLI's sign-in"
	Icon  string `json:"agentIcon"`
	// Logins are the agent's accounts magpie remembers, to switch between
	Logins []provider.Login `json:"logins,omitempty"`
	// Builtin is a plugin's provider id, for a plugin beside a built-in
	// subscription (cursor-plugin's cursor): its plan named as the built-in's
	Builtin string `json:"builtin,omitempty"`
	// WSL is the distro Claude Code runs in, for a Windows with none of its own
	WSL string `json:"wsl,omitempty"`
	// NoUsage: magpie reads none of these accounts' usage
	// (provider.UsageWithheld), so each row says why, not "No allowance
	// reported" (KorwinTeo on X)
	NoUsage bool `json:"noUsage,omitempty"`
	// agy-cli's or agy-tui's: the account agy and the Antigravity app are really
	// signed in to, which its row is marked by (provider.MarkAgyOn, #1762)
	provider.AgySignIn
}

// agentNamed is agent.Find among the agents built once for the request
// (provider.Held). Each account's row named its agent, and Find built all
// of them again for it: with the owner's config 58 MB of the 1.4 GB a
// magpie allocated over 20 window polls.
func agentNamed(q string) (*agent.Agent, error) {
	return agent.FindIn(heldAgents(), q)
}

// heldAgents is agent.All, built once while a request holds it: the
// Providers page, the state and the drift each looked at a list of their
// own beside the one accountLabel looks names up in, every agent built
// again (~0.2 MB a poll with real accounts). Shared, so read only.
func heldAgents() []*agent.Agent { return provider.Held("agent.All", agent.All) }

// accountLabel is the name and logo an account is shown with: its agent's,
// the subscription's for one no agent magpie configures, and a plugin's
// provider's for a plugin's sign-in, whose agent is "plugin" (#694 listed a
// removed Qoder as "plugin", with no logo).
func accountLabel(p provider.Provider) (name, icon string) {
	a := p.Account
	if a == nil {
		return p.Shown(), p.Icon
	}
	name, icon = a.Agent, "generic"
	if a.Agent == "factory" {
		// a Factory subscription is magpie's own sign-in, not Droid's
		name, icon = "Factory", "factory"
	} else if a.Agent == provider.MiMoID {
		// a Xiaomi MiMo account, not MiMo Code (the agent "mimo" also names)
		name, icon = "Xiaomi MiMo", "mimocode"
	} else if a.Agent == provider.ChatGPTAPIID {
		// a ChatGPT plan through OpenAI's API, not Codex's backend
		name, icon = "ChatGPT API", "openai"
	} else if ag, err := agentNamed(a.Agent); err == nil {
		name, icon = ag.Name, ag.Icon
	} else if a.Agent == "cursor" {
		// a Cursor subscription is served by the gateway, not an agent magpie configures
		name, icon = "Cursor CLI", "cursor"
	} else if a.Agent == "kiro" {
		// Kiro's sign-in is magpie's own, kiro-cli's or the Kiro IDE's
		name, icon = "Kiro", "kiro-color"
	} else if a.Agent == "antigravity" {
		name, icon = "Antigravity", "antigravity-color"
	} else if a.Agent == provider.WorkBuddyAIID {
		// WorkBuddy AI, the international build, isn't an agent magpie configures
		name, icon = "WorkBuddy AI", "workbuddy-color"
	} else if a.Agent == provider.CommandCodePlanID {
		// Command Code's CLI keeps the key its sign-in made
		name, icon = "Command Code", "commandcode"
	}
	if !p.IsPlugin() {
		return name, icon
	}
	if pp, ok := provider.PluginOf(p.ID); ok {
		// a plugin's sign-in: named for the provider it signs in to
		name, icon = pp.Name, pluginIcon(pp)
		if name == "" {
			name = p.Shown()
		}
		if provider.PluginServes(pp.ID) {
			icon = p.Icon // the built-in's, as it was
		}
		return name, icon
	}
	// its plugin not listed now: the provider's own name and logo
	name, icon = p.Shown(), p.Icon
	if icon == "" {
		icon = "generic"
	}
	return name, icon
}

type providerAgent struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Icon    string `json:"icon"`
	Current bool   `json:"current"` // this agent is on one of this provider's models now
	Model   string `json:"model,omitempty"`
	Group   string `json:"group,omitempty"` // through this routing group, one of whose members it is
	// Hides are this provider's models (by model id) the agent's own model
	// list leaves out, set on the Agents page (provider.PicksOff): the
	// editor's model picks are every agent's, so it says which agent
	// doesn't show one it has ticked (Kylin_Cloud on X)
	Hides []string `json:"hides,omitempty"`
}

type presetJSON struct {
	provider.PresetDef
	Added bool `json:"added"`
	// ZhipuTeam: a key of it may be on a team's GLM Coding Plan, whose
	// organization and project the editor offers to take
	ZhipuTeam bool `json:"zhipuTeam,omitempty"`
	// AccessKey: a plan whose windows are read with the account's access
	// key (Volcengine Ark's, Tencent Cloud's Token Plan 企业版), which the
	// editor offers to take; AccessKeyVendor whose, and AccessKeyRegions
	// the regions it is asked at when not all of them (presetAccessKey)
	AccessKey        bool     `json:"accessKey,omitempty"`
	AccessKeyVendor  string   `json:"accessKeyVendor,omitempty"`
	AccessKeyRegions []string `json:"accessKeyRegions,omitempty"`
	// Vertex: it is Google Vertex AI, whose editor asks for a Google Cloud
	// project and the Google credentials to sign with, not a key
	Vertex bool `json:"vertex,omitempty"`
	// OwnClient: its requests go as a client of the vendor's own
	// (provider.OwnClient), whatever User-Agent the agent gave
	OwnClient bool `json:"ownClient,omitempty"`
	// a partner's tagline by language, and the languages it is listed in
	Notes map[string]string `json:"notes,omitempty"`
	Langs []string          `json:"langs,omitempty"`
	// New: a partner listed since the add sheet last showed the partners,
	// and not added; the add button marks it
	New bool `json:"new,omitempty"`
}

// pluginPartnerJSON is a plugin's partner as the Plugins page lists it: its
// package, its name and logo, its tagline by language and the languages
// it is listed in, and its site (a usemagpie.ai/go link, siteHost the
// host it sends the browser to).
type pluginPartnerJSON struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Plugin   string            `json:"plugin"`
	Icon     string            `json:"icon,omitempty"`
	Notes    map[string]string `json:"notes,omitempty"`
	Langs    []string          `json:"langs,omitempty"`
	Website  string            `json:"website,omitempty"`
	SiteHost string            `json:"siteHost,omitempty"`
	// New is a partner Discover hasn't shown the user yet, whose plugin
	// they don't have: Plugins in the sidebar says so (provider.PartnerNoticed)
	New bool `json:"new,omitempty"`
}

// pluginPartners are the Plugins page's partners listed now, each new
// until Discover has shown it, unless its plugin is installed already.
func pluginPartners() []pluginPartnerJSON {
	pps := provider.PluginPartners()
	if len(pps) == 0 {
		return nil
	}
	installed := plugin.Load().Plugins
	out := make([]pluginPartnerJSON, 0, len(pps))
	for _, pa := range pps {
		have := slices.ContainsFunc(installed, func(e plugin.Entry) bool { return plugin.PackageName(e.Spec) == pa.Plugin })
		out = append(out, pluginPartnerJSON{ID: pa.ID, Name: pa.Name, Plugin: pa.Plugin, Icon: pa.Icon, Notes: pa.Notes, Langs: pa.Langs, Website: pa.Website, SiteHost: pa.SiteHost, New: !have && !provider.PartnerNoticed(pa.ID)})
	}
	return out
}

type gatewayJSON struct {
	URL     string   `json:"url"`
	LAN     bool     `json:"lan"`
	LANURLs []string `json:"lanURLs,omitempty"`
	// PublicURL is MAGPIE_PUBLIC_URL when it is among LANURLs: Connect
	// starts there until the user picks an address (#1551)
	PublicURL string `json:"publicURL,omitempty"`
	// PublicKind is gateway.URLKind's of PublicURL, which Connect and
	// the list above it name it by
	PublicKind string `json:"publicKind,omitempty"`
	// LANPublic are those of LANURLs at an internet address, which anyone
	// online reaches, not only this network
	LANPublic []string `json:"lanPublic,omitempty"`
	// Container: LANURLs are a container's own addresses, which other
	// devices, and containers on other Docker networks, can't reach: the
	// page offers the host's it was opened at first (lanShown)
	Container bool `json:"container,omitempty"`
	// ContainerHost: where other containers on this host reach the
	// gateway while magpie runs in one (gateway.ContainerHostURL)
	ContainerHost string `json:"containerHost,omitempty"`
	// LazyCat: a LazyCat app's domain, which only devices with LazyCat's
	// client reach; LazyCatBox: the box's LAN addresses are listed too
	LazyCat    string `json:"lazyCat,omitempty"`
	LazyCatBox bool   `json:"lazyCatBox,omitempty"`
	// OnNetwork: MAGPIE_ADDR puts it beyond loopback (a server, a Docker
	// image), so every caller is shown a gateway key, and LAN is true too:
	// callers from elsewhere, a container's host among them, need one
	OnNetwork bool `json:"onNetwork,omitempty"`
	Running   bool `json:"running"`
	Mine      bool `json:"mine"` // this process serves it
	// Paused: the user paused it (gatewaypause.go), and nothing serves it
	Paused bool `json:"paused,omitempty"`
	Window bool `json:"window"` // the magpie serving it shows its routing
	// Version is another magpie's, serving it, and Older says it is older
	// than this one: agents' requests are then sent as that version sends
	// them, without this one's fixes (#506)
	Version string `json:"version,omitempty"`
	Older   bool   `json:"older,omitempty"`
	// Pid and Serves are the serving magpie's own: which process it is and
	// how it was started, for the Routing page to name the one that is
	// routing (#2606)
	Pid    int            `json:"pid,omitempty"`
	Serves string         `json:"serves,omitempty"`
	Models int            `json:"models"`
	Calls  []gateway.Call `json:"calls"`
	// Lanes are the keys and accounts with requests out or waiting under
	// a limit on requests at once (#892), by provider#keyid or
	// provider@account
	Lanes  map[string]gateway.Lane `json:"lanes,omitempty"`
	Groups []gwGroupJSON           `json:"groups"` // the catalog's routing groups, listed before the models
	// DecisionGroups are the routing groups of decision models the
	// gateway answers System One for (provider.ServedDecisionGroups),
	// which the catalog keeps out: listed after the groups, as System
	// One's, and offered in its snippets (KaCli on Discord)
	DecisionGroups []gwGroupJSON `json:"decisionGroups"`
	// Media are the models of the kinds agents don't chat with that the
	// gateway serves (gatewayMedia), listed under the chat models by kind
	Media   []gwMediaJSON `json:"media"`
	Archive archiveJSON   `json:"archive"` // the request archive's switch, and where it goes
}

// gwMediaJSON is a model of a kind agents don't chat with, as the Gateway
// page lists it under its kind with the route it is asked on (SeraphHsing
// and tmr11235 on X: an embedding model's route was only in a tooltip in
// its provider's editor).
type gwMediaJSON struct {
	Kind     string `json:"kind"`           // image, video, embedding, rerank, transcription, speech or decision
	ID       string `json:"id"`             // provider/model, what a request names
	Name     string `json:"name,omitempty"` // where it isn't the model's id
	Provider string `json:"provider"`       // the provider's id
	Path     string `json:"path"`           // the route (gateway.MediaPaths)
}

// gatewayMedia are p's models that /v1/models lists by kind, read from its
// row (info): those of a provider switched on, less those unticked in its
// editor, those disabled in Settings › Models, which the gateway refuses,
// and embeddings no key may be asked for on /v1/embeddings
// (gateway.EmbeddingListed), as apiListed, drawerObjects and
// videomakerObjects leave them.
func gatewayMedia(p provider.Provider, info providerJSON) []gwMediaJSON {
	if !p.On() || p.DecideOnly() || provider.DisabledUnknown() {
		return nil
	}
	var out []gwMediaJSON
	embeds := gateway.EmbeddingListed(p)
	add := func(kind string, ids, hidden []string, names map[string]string) {
		for _, id := range ids {
			if slices.Contains(hidden, id) || kind == catalog.ServesEmbedding && !embeds(id) {
				continue
			}
			if _, off := provider.ModelDisabled(&p, id); off {
				continue
			}
			out = append(out, gwMediaJSON{Kind: kind, ID: p.ID + "/" + id, Name: names[id], Provider: p.ID, Path: gateway.MediaPaths[kind]})
		}
	}
	add(provider.KindImage, info.DrawIDs, info.HiddenDrawers, info.DrawNames)
	add(provider.KindVideo, info.FilmIDs, info.HiddenVideomakers, info.FilmNames)
	add(catalog.ServesEmbedding, info.EmbedIDs, info.HiddenAPIModels, nil)
	add(catalog.ServesRerank, info.RerankIDs, info.HiddenAPIModels, nil)
	// Select none serves no audio model (servedModels)
	if !p.ServesNone() {
		add(catalog.ServesTranscription, info.TranscribeIDs, info.HiddenAPIModels, info.AudioNames)
		add(catalog.ServesSpeech, info.SpeechIDs, info.HiddenAPIModels, info.AudioNames)
	}
	// an OpenAI key's Decisions models (new_niu_ma on X), Select none's
	// too: /v1/decisions asks those ticked, whatever is ticked to chat with
	add(gateway.KindDecision, info.DecisionModels, info.HiddenAPIModels, nil)
	return out
}

// gwGroupJSON is a routing group as the Gateway view lists it.
type gwGroupJSON struct {
	ID        string   `json:"id"` // group/<id>, what a request names
	Name      string   `json:"name"`
	Icons     []string `json:"icons"`     // its providers', one each
	Providers []string `json:"providers"` // their names, in the group's order
	// what agents are told of it, as of a model: its reasoning levels,
	// whether it takes images (every member does) and the context and
	// output its members all hold
	Efforts []string `json:"efforts,omitempty"`
	// Shared: the levels every member has, beside which Efforts may hold
	// Codex's Persistent or Ultra (provider.Entry.Shared); Named: Efforts
	// are the levels the user named on the group (Entry.LevelsNamed), which
	// the row's tooltip says, not "every model has" (zyh6036 on X)
	Shared  []string `json:"shared,omitempty"`
	Named   bool     `json:"named,omitempty"`
	Images  bool     `json:"images,omitempty"`
	Inputs  []string `json:"inputs,omitempty"` // video and audio, when one of its models takes them (provider.Entry.Inputs)
	Context int      `json:"context,omitempty"`
	Output  int      `json:"output,omitempty"`
	Members []string `json:"members,omitempty"` // the models it sends to, provider/model, in its order
	// Follows: whose window Context is, when not its largest model's:
	// "smallest" for a group that follows its smallest member, "own" for
	// one the user named a length for (provider.ContextSmallest), which
	// the row's tooltip says
	Follows string `json:"follows,omitempty"`
}

// addMembers adds ms' "provider/model" ids to g.Members, each once in ms'
// order, and their providers' names to g.Providers, each once (and its
// icon to g.Icons with icons). The ids are written into one buffer for
// the group, not a string each (~75 of a Providers refresh's
// allocations); the names are gathered on the stack and each list is
// made once, at its size.
func (g *gwGroupJSON) addMembers(ms []provider.Member, icons bool) {
	if len(ms) == 0 {
		return
	}
	n := 0
	for _, m := range ms {
		n += len(m.Provider.ID) + 1 + len(m.Model)
	}
	ids := sized(n)
	g.Members = slices.Grow(g.Members, len(ms))
	var nameBuf, iconBuf [16]string
	names, shown := append(nameBuf[:0], g.Providers...), append(iconBuf[:0], g.Icons...)
	for _, m := range ms {
		if !hasJoined(g.Members, m.Provider.ID, m.Model) {
			g.Members = append(g.Members, ids.join(m.Provider.ID, m.Model))
		}
		if !slices.Contains(names, m.Provider.Shown()) {
			names = append(names, m.Provider.Shown())
			if icons {
				shown = append(shown, m.Provider.Icon)
			}
		}
	}
	g.Providers = make([]string, len(names))
	copy(g.Providers, names)
	if icons {
		g.Icons = make([]string, len(shown))
		copy(g.Icons, shown)
	}
}

// groupFollows is gwGroupJSON.Follows for g.
func groupFollows(g provider.Group) string {
	switch {
	case g.Context == provider.ContextSmallest:
		return "smallest"
	case g.Context > 0:
		return "own"
	}
	return ""
}

// mediaInputs is which of video and audio a model's input kinds hold, in
// that order: what the Gateway list shows beside its images (images have
// their own flag, and pdf and text go without saying).
func mediaInputs(kinds []string) []string {
	var out []string
	for _, k := range []string{"video", "audio"} {
		if slices.Contains(catalog.Kinds(kinds), k) {
			out = append(out, k)
		}
	}
	return out
}

type excludedJSON struct {
	provider.Exclusion
	Name string `json:"agentName"`
	Icon string `json:"agentIcon"`
}

type providersJSON struct {
	Providers []providerJSON `json:"providers"`
	Presets   []presetJSON   `json:"presets"`
	// PluginPartners are the partners whose product is a plugin: the
	// Plugins page lists them first in Discover
	PluginPartners []pluginPartnerJSON `json:"pluginPartners,omitempty"`
	Excluded       []excludedJSON      `json:"excluded"` // sign-ins magpie found but will not share
	Gateway        gatewayJSON         `json:"gateway"`
	// Deciders are the decision models magpie offers, as a routing
	// group's pickers offer them (deciderRefs): a model's Effort is
	// decided by one of them
	Deciders []modelRef `json:"deciders"`
	// CodexDaemon is the account Codex's background app-server is still
	// signed in to after Codex was switched to another; "" when none is
	// left behind (provider.CodexDaemonStale).
	CodexDaemon string `json:"codexDaemon,omitempty"`
	// CodexApp is the account the Codex desktop app is still signed in to
	// after Codex was switched to another, until it is quit and opened
	// again (provider.CodexAppStale)
	CodexApp string `json:"codexApp,omitempty"`
	// CodexProjects says the open Codex app shows fewer projects than
	// Codex's accounts have, after a switch (provider.CodexAppProjectsShort)
	CodexProjects bool `json:"codexProjects,omitempty"`
	// Plugins are the providers the plugins sign in to, for the add sheet
	Plugins []pluginSubJSON `json:"plugins"`
	// OnPlugins are the built-in subscriptions moved onto their plugins,
	// which the add sheet offers as the plugin's alone
	OnPlugins []string `json:"onPlugins,omitempty"`
	// Movable are the built-in subscriptions a community plugin can run,
	// deprecated in magpie itself: the add sheet marks them so
	Movable []string `json:"movable,omitempty"`
	// ProviderGroups are the user's own groups of this list (#7230,
	// provgroups.go), for the page to draw it in them; nothing else here
	// follows them
	ProviderGroups []settings.ProviderGroup `json:"providerGroups,omitempty"`
	// ProviderUngroupedAt and ProviderUngroupedFolded are where among them
	// the page draws the providers in none, and that header folded
	ProviderUngroupedAt     *int `json:"providerUngroupedAt,omitempty"`
	ProviderUngroupedFolded bool `json:"providerUngroupedFolded,omitempty"`
	// MovesTo is the plugin each of them goes to, for the add sheet's
	// offer to install it before signing in
	MovesTo byKey[string] `json:"movesTo,omitempty"`
	// NoNew are the ones whose plugin magpie gives to nobody new
	// (plugin.WithdrawnOf): the add sheet offers one only to a user who
	// still has its accounts
	NoNew []string `json:"noNew,omitempty"`
	// Unmoved are the retired built-ins whose accounts haven't moved onto
	// their plugins yet, served by nothing until they do, with why
	Unmoved []provider.MoveCandidate `json:"unmoved,omitempty"`
	// Withdrawn are the plugins this magpie still has on that magpie gives
	// to nobody new, for the page to say the risk and what to use instead
	Withdrawn []withdrawnJSON `json:"withdrawn,omitempty"`
	// AgyMove are the withdrawn Antigravity plugin's accounts (by email)
	// that the user's own Antigravity (local agy CLI) can take as they
	// are, which it doesn't have yet (provider.MoveToAgy; none without
	// agy-cli installed), and AgyMoved what moving them did, account by
	// account
	AgyMove  []string                   `json:"agyMove,omitempty"`
	AgyMoved []provider.ImportedAccount `json:"agyMoved,omitempty"`
	// Moved is the agents the change moved off models it stopped serving
	// (agent.Reseat), for the page to say so.
	Moved []agent.Move `json:"moved,omitempty"`
	// AgyPick is what became of a pick of agy's account something running
	// held back: made around the idle Antigravity app, or kept to be made
	// once it has finished (provider.SwitchLoginHow)
	AgyPick *provider.AgyPick `json:"agyPick,omitempty"`
	// Placed names the region of its preset a provider saved was moved to,
	// its key refused where it was and taken there (MoveToKeyPlace).
	Placed string `json:"placed,omitempty"`
	// Unreached is a Remote magpie just saved that this computer couldn't
	// connect to, and how (provider.RemoteReachOf), for the page to say
	// what to check on its computer.
	Unreached *provider.RemoteReach `json:"unreached,omitempty"`
	// Added and Had: of the keys pasted at once (keys/import), how many
	// were new and how many the provider had already.
	Added int `json:"added,omitempty"`
	Had   int `json:"had,omitempty"`
	// Removed: of the keys removed at once (keys/remove-many), how many.
	Removed int `json:"removed,omitempty"`
	// Unremoved: of the providers removed at once (providers/delete), the
	// ones left, each with why
	Unremoved []unremovedJSON `json:"unremoved,omitempty"`
	// FileError is why providers.json can't be read (provider.FileError):
	// the page says so over what is listed, which is then the signed-in
	// accounts alone, never "add your first provider".
	FileError string `json:"fileError,omitempty"`
	// Fetching: accounts' lists are still being asked for
	// (provider.FetchingNew); the page asks again until they are in
	Fetching bool `json:"fetching,omitempty"`
}

// unremovedJSON is a provider providers/delete couldn't remove, and why.
type unremovedJSON struct {
	ID    string `json:"id"`
	Error string `json:"error"`
	// Used is the settings on its models, when they are why
	Used []provider.Used `json:"used,omitempty"`
}

// agentModel is the model an agent is on, as magpie's catalog names it.
func agentModel(a *agent.Agent) string {
	if len(a.Fields) == 0 {
		return ""
	}
	return strings.TrimPrefix(a.Fields[0].Get(), "magpie/")
}

// agentUse is what an agent is on now: read once for the page, not again
// for each provider (reading it may ask the agent itself, as Alma's does).
type agentUse struct {
	*agent.Agent
	pid, model string
	group      provider.Group
	members    []provider.Member
	inGroup    bool
	// off is the agent's own model list's picks (provider.PicksOff), nil
	// when it leaves nothing out, or another agent sharing its list (a WSL
	// one, an omp profile) says it already. The models turned off for
	// every agent on the Gateway page aren't among them: each agent would
	// name each one, so the editor's line would list every agent
	off func(id string) bool
}

func agentUses(agents []*agent.Agent, findGroup func(string) (provider.Group, []provider.Member, bool)) []agentUse {
	out := make([]agentUse, 0, len(agents))
	lists := map[string]bool{}
	for _, a := range agents {
		u := agentUse{Agent: a}
		if id := a.ListsFor(); !lists[id] {
			lists[id] = true
			if _, only := provider.PickedModels(id); only || len(provider.HiddenModels(id)) > 0 {
				u.off = provider.PicksOff(id)
			}
		}
		v := agentModel(a)
		if provider.IsGroupRef(v) {
			u.group, u.members, u.inGroup = findGroup(v)
		} else if pid, model, ok := strings.Cut(v, "/"); ok {
			if _, err := provider.Find(pid); err == nil {
				u.pid, u.model = pid, model
			}
		}
		out = append(out, u)
	}
	return out
}

// groupsOnce is find with each group's members found once: every agent
// on a group, and the gateway's list after them, asked for the same
// group's again, a Member over a kilobyte each (8 MB of forty polls of
// the Providers page with real accounts). The page only reads them.
func groupsOnce(find func(string) (provider.Group, []provider.Member, bool)) func(string) (provider.Group, []provider.Member, bool) {
	type found struct {
		g  provider.Group
		ms []provider.Member
		ok bool
	}
	seen := map[string]found{}
	return func(id string) (provider.Group, []provider.Member, bool) {
		if f, ok := seen[id]; ok {
			return f.g, f.ms, f.ok
		}
		g, ms, ok := find(id)
		seen[id] = found{g, ms, ok}
		return g, ms, ok
	}
}

// presetOwnClient says a provider added from pr goes as a client of its
// vendor's own (provider.OwnClient): OpenCode's, Cline's, Kilo's, another
// magpie.
func presetOwnClient(pr provider.PresetDef) bool {
	return (&provider.Provider{Preset: pr.ID, Chat: pr.Chat, Responses: pr.Responses, Anthropic: pr.Anthropic}).OwnClient()
}

// desktopNumbers are the numbers Claude Desktop's menu says beside the
// models it names after its own catalog (gateway.DesktopNumber), by
// "provider/model": none when Claude Desktop isn't installed, and only for
// the models it is shown (provider.CatalogFor), so no other chip carries
// a number nothing shows (#2578).
func desktopNumbers(agents []agentUse) map[string]string {
	if !slices.ContainsFunc(agents, func(u agentUse) bool { return u.Agent != nil && u.ID == "claude-desktop" }) {
		return nil
	}
	shown, _ := provider.CatalogFor("claude-desktop")
	out := map[string]string{}
	for _, e := range shown {
		if n := gateway.DesktopNumber(e); n != "" {
			out[e.ID] = n
		}
	}
	return out
}

// markAgyOn is provider.MarkAgyOn, which a test replaces: it reads agy's
// keyring.
var markAgyOn = provider.MarkAgyOn

func providerInfo(p provider.Provider, agents []agentUse) providerJSON {
	return providerInfoWith(p, p.Listing(), agents, desktopNumbers(agents))
}

// providerInfoWith is providerInfo with the Claude Desktop numbers read
// once for the whole list (desktopNumbers), and the provider's models
// given: the vendor's list read once for the picks, what is exposed and
// the newest of each family, as each read builds it whole.
func providerInfoWith(p provider.Provider, ls provider.Listing, agents []agentUse, desktop map[string]string) providerJSON {
	return providerInfoIn(p, ls, agents, desktop, &infoSets{})
}

// infoSets are the model-id sets providerInfoWith builds for a provider:
// what it exposes, the newest of each family, and those listed. A
// Providers refresh keeps one of each for all its providers, emptied from
// one to the next: three made for each provider were ~230 of a refresh's
// ~1,360 allocations.
type infoSets struct {
	exposed, newest, seen map[string]bool
	// left is provider.LeftToGroups, read by leftToGroups
	left func() map[string][]string
	// rows is where a poll's model rows are made, when it has one
	rows *modelRows
}

// leftToGroups is provider.LeftToGroups for no agent in particular, read
// once for the providers that share s.
func (s *infoSets) leftToGroups() map[string][]string {
	if s.left == nil {
		s.left = sync.OnceValue(func() map[string][]string { return provider.LeftToGroups("") })
	}
	return s.left()
}

// modelRows is a Providers poll's model rows, made in what the poll
// before made: each poll made every model's row anew, 1,200 rows of
// ~640 bytes (750 KB) with 40 providers of 30 models, a fifth of what a
// poll allocated.
type modelRows struct {
	buf        []modelJSON
	used, want int
}

// rowsWanted is how many rows the last poll made, for the next one's
// first take when its rows are new: none is made twice in one poll.
var rowsWanted atomic.Int64

var modelRowsPool = sync.Pool{New: func() any { return new(modelRows) }}

// take is room for n rows, empty: a slice whose append never reaches
// another provider's rows. Made alone when r is nil or full.
func (r *modelRows) take(n int) []modelJSON {
	if r == nil {
		return make([]modelJSON, 0, n)
	}
	r.want += n
	if r.buf == nil && r.used == 0 {
		if w := int(rowsWanted.Load()); w >= n {
			r.buf = make([]modelJSON, w)
		}
	}
	if r.used+n > len(r.buf) {
		return make([]modelJSON, 0, n)
	}
	m := r.buf[r.used : r.used : r.used+n]
	r.used += n
	return m
}

// done empties r for the next poll, once nothing of this one's rows is
// read: nothing they held is kept alive by the pool.
func (r *modelRows) done() {
	clear(r.buf[:r.used])
	if r.want > len(r.buf) || r.want < len(r.buf)/2 {
		r.buf = nil
	}
	rowsWanted.Store(int64(r.want))
	r.used, r.want = 0, 0
}

// empty is *m with nothing in it, made at n when there is none yet.
func (infoSets) empty(m *map[string]bool, n int) map[string]bool {
	if *m == nil {
		*m = make(map[string]bool, n)
	} else {
		clear(*m)
	}
	return *m
}

// capAsked is the cap a request names, 0, none, for one left out.
func capAsked(share *float64) float64 {
	if share == nil {
		return 0
	}
	return *share
}

func providerInfoIn(p provider.Provider, ls provider.Listing, agents []agentUse, desktop map[string]string, sets *infoSets) providerJSON {
	avail := ls.Available
	accountCaps, windowCaps := p.CapShares()
	out := providerJSON{
		ID: p.ID, Name: p.Shown(), DisplayName: p.DisplayName, Icon: p.Icon, IconFrom: p.IconFrom, Preset: p.Preset, Host: p.Host(),
		Chat: p.Chat, Responses: p.Responses, Decisions: p.Decisions, TakesDecisions: p.TakesDecisions(), Anthropic: p.Anthropic, Gemini: p.Gemini, Decide: p.Decide, BaseAPI: p.BaseAPI, ModelTest: p.ModelTest(), TestsAs: p.TestClients(), TestPicks: p.TestPicks(), DecideTest: p.AsksDecideModels(), MarksKinds: p.MarksKinds(),
		Catalog: p.Catalog, Website: p.Website, KeysURL: p.KeysURL,
		Proxy: p.Proxy, AccountProxies: p.AccountProxies, AccountModels: p.AccountModels, AccountAdded: p.AccountAdded, AccountCaps: accountCaps, AccountWindowCaps: windowCaps, AccountWindowAmounts: p.AccountWindowAmounts, AccountWindowPaces: p.AccountWindowPaces, AccountCapModels: p.AccountCapModels, AccountNames: p.AccountNames, Headers: p.Headers, ExtraBody: p.ExtraBody, ReplyHeaders: p.ReplyHeaders, PassHeaders: p.PassHeaders, Searches: p.Searches, Cline: p.ClinePinnable(), PinUpstream: p.PinUpstream, Unredacted: p.Unredacted, ReplayReasoning: p.ReplayReasoning, CountFree: p.CountFree, Billing: p.Billing, BillingKind: p.BillingKind(), InsecureTLS: p.InsecureTLS, TakesInsecureTLS: p.TakesInsecureTLS(), HTTP1: p.HTTP1, TakesHTTP1: p.TakesHTTP1(), ClientCert: tilde(p.ClientCert), ClientKey: tilde(p.ClientKey), ServerCA: tilde(p.ServerCA), TakesClientCert: p.TakesClientCert(), ServerPin: p.ServerPin, TakesServerPin: p.TakesServerPin(), Resolve: p.Resolve, TakesResolve: p.TakesResolve(), Addresses: p.Addresses, TakesAddresses: p.TakesAddresses(), Socket: p.Socket, TakesSocket: p.TakesSocket(), SocketDefault: p.SocketByDefault(), SocketFallback: socketFallbackFor(p), LimitRestOff: p.LimitRestOff, RateRestOff: p.RateRestOff, TakesLimitRestOff: p.TakesLimitRestOff(), LimitRestCap: p.LimitRestCap, RetryInPlaceOff: p.RetryInPlaceOff, RetryCount: p.RetryCount, RetryCodes: p.RetryCodes, PassCodes: p.PassCodes, UpstreamProviders: p.UpstreamProviders, ImageFilesOff: p.ImageFilesOff, TakesImageFiles: p.TakesImageFiles(), NativeFetch: p.NativeFetch, TakesNativeFetch: p.TakesNativeFetch(), Flex: p.Flex, TakesFlex: p.TakesFlex(), TakesCheckin: provider.RelayCheckinTakes(p), NativeCompaction: p.NativeCompaction, CarriesCompaction: p.CarriesCompaction(), PassUserAgent: !p.MagpieUserAgent, OwnClient: p.OwnClient(), PassErrors: p.PassErrors, TakesPassErrors: p.TakesPassErrors(), StreamOff: p.StreamOff, StreamOnly: p.StreamOnly, AuthHeader: p.AuthHeader, BothAuth: p.BothAuth(), BalanceURL: p.BalanceURL, BalancePath: p.BalancePath, BalanceMethod: p.BalanceMethod, BalanceEvery: p.BalanceEvery, QuotaGroups: p.QuotaGroups, NoBalanceProbe: p.NoBalanceProbe, ModelsURL: p.ModelsURL, MediaURL: p.MediaURL, MediaAPI: p.MediaAPI, ListOff: p.ListsOff(), TakesListOff: p.Account == nil && !p.IsPlugin() && !p.DecideOnly(), TakesModelHeaders: p.Account == nil, PicksUpstream: p.PicksUpstream(), DecideAPIKind: p.DecideAPIKind(),
		Ready: p.Ready(), Chosen: p.PicksOf(avail), Agents: make([]providerAgent, 0, len(agents)),
		Fallback: p.Fallback, Routing: p.Routing, Sink: p.Sink, UseFirst: p.UseFirst, NoStandIn: p.NoStandIn, Affinity: p.Affinity, KeepLogin: p.KeepLogin, KeepLoginAs: p.KeepLoginAs, SwitchOnly: p.SwitchOnly, Isolated: p.Isolated, RestartApp: p.RestartApp, AutoSwitch: p.AutoSwitchOn(), SwitchNext: p.SwitchNext, PiAutoSwitch: p.PiAutoSwitch, PiPool: p.PiPool, CodexContinue: p.CodexContinue, Self: p.SelfAnswered(), KeepSelf: p.KeepSelf, ThisDevice: p.OnThisDevice(), CapStop: p.CapStop, CapCareful: p.CapCareful, Unlisted: p.Unlisted, HideGrouped: p.HideGrouped, NoModels: p.ServesNone(), PicksAway: p.PicksAway(), BestInFamily: p.BestInFamily && !p.Picking() && !p.NoModels, FreeOnly: p.FreeOnly && !p.Picking() && !p.NoModels, Off: p.Off, OffUntil: p.OffUntilAt(), Contexts: p.Contexts,
		MaxConcurrency: p.MaxConcurrency, PluginConcurrency: p.PluginConcurrency(), MaxAccounts: p.MaxAccounts, PluginAccounts: p.PluginAtOnce(), PriceRate: p.PriceRate, KeyPriceRates: p.KeyPriceRates, TopUpRate: p.TopUpRate, RateReadHours: p.RateReadHours, KeyGroupRates: keyGroupRatesOf(p), KeyRateFactors: p.KeyRateFactors, EndpointPriceRates: p.EndpointPriceRates, RateEndpoints: rateEndpointsOf(p), AgentAccounts: p.AgentAccounts,
		RateWindows: p.RateWindows, RateNow: rateNowOf(p, time.Now()),
		AccountConcurrency: p.AccountConcurrency, AccountWeights: p.AccountWeightsShown(), QueueLimit: p.QueueLimit, QueueWait: p.QueueWait, NoQueue: p.NoQueue, FirstToken: p.FirstToken, MaxRPM: p.MaxRPM, WindowRequests: p.WindowRequests, WindowMinutes: p.WindowMinutes, MaxSessions: p.MaxSessions, MaxImages: p.MaxImages, ImageSide: p.ImageSide,
		Outputs: provider.OutputsOf(p.ID), Compacts: provider.CompactsOf(p.ID),
	}
	if p.ShownAs != "" {
		out.VendorName = p.Name
	}
	if len(p.Match) > 0 {
		out.Match = p.Match
		out.Matched = p.MatchedOf(avail, out.Chosen)
	}
	out.ServedCheck = servedCheckable(p, out.TestPicks)
	if p.Account != nil && p.Account.Agent == p.ID {
		out.SignInMoves = provider.SignInMovesOf(p.ID)
	}
	if p.KeptToAgent() {
		out.KeptTo = p.KeptAgentName()
	}
	if p.AutoSwitch && (p.ID == provider.AgyCLIID || p.ID == provider.AgyTUIID) {
		out.AgyWait = provider.AgyWaiting()
	}
	out.AgentChoices, out.OnlyAgents = agentChoicesOf(p), p.OnlyAgents
	if p.Account != nil {
		for _, r := range p.AccountRefs() {
			if s := provider.SeatNameOf(p.ID, r); s != "" {
				if out.AccountSeats == nil {
					out.AccountSeats = map[string]string{}
				}
				out.AccountSeats[strings.ToLower(strings.TrimSpace(r))] = s
			}
			if u := p.PluginUser(r); u != "" {
				if out.AccountUsers == nil {
					out.AccountUsers = map[string]string{}
				}
				out.AccountUsers[strings.ToLower(strings.TrimSpace(r))] = u
			}
		}
	}
	out.BalanceQuery = provider.TakesBalanceQuery(p)
	if p.BalanceURL == "" {
		out.BalanceFound, out.BalanceFoundField, _ = provider.BalanceFound(p)
		out.BalanceProbe, out.BalanceUndetected = provider.BalanceProbeState(p)
	}
	if out.Fallback == nil {
		out.Fallback = []string{}
	}
	if p.Account == nil {
		if sp := p.Speaks(); len(sp) > 0 {
			out.Speaks = make([]string, len(sp))
			for i, s := range sp {
				out.Speaks[i] = string(s)
			}
		}
	}
	out.Persists = p.SetsPersistent()
	if out.Chosen == nil {
		out.Chosen = []string{}
	}
	out.HideWords = hideWords(p)
	if pr := provider.Preset(p.Preset); pr != nil {
		out.Sponsored = pr.Sponsored
		out.Key.Optional = pr.NoKey
	}
	out.BalanceToken.Takes, out.BalanceToken.Set = provider.TakesBalanceToken(p), p.BalanceToken != ""
	out.KeyBalanceAuth = provider.TakesKeyBalanceAuth(p)
	out.KeyAccessKey = provider.TakesKeyAccessKey(p)
	if provider.TakesZhipuTeam(p) {
		out.ZhipuTeam = &provider.ZhipuTeam{}
		if p.ZhipuTeam != nil {
			*out.ZhipuTeam = *p.ZhipuTeam
		}
	}
	// a provider of a preset with such a plan among its regions takes one
	// wherever it is, the editor showing it at those regions; a custom
	// provider none until it has one (provider.AsksAccessKey, ysm119)
	vendor := provider.AsksAccessKey(p)
	if pr := provider.Preset(p.Preset); vendor == "" && pr != nil {
		vendor, _ = presetAccessKey(*pr)
	}
	if vendor != "" || p.AccessKeyID != "" || p.SecretAccessKey != "" {
		out.AccessKey = &accessKeyJSON{Vendor: vendor, ID: p.AccessKeyID, SecretSet: p.SecretAccessKey != "", TokenSet: p.SessionToken != ""}
	}
	if p.IsVertex() {
		out.Vertex = &provider.Vertex{}
		if p.Vertex != nil {
			*out.Vertex = *p.Vertex
		}
	}
	if site := provider.StepFunSite(p); site != "" {
		out.StepPlan = &stepPlanJSON{site, provider.StepFunSignedIn(p.ID), provider.StepFunSignInURL(site), provider.StepFunBookmarklet(), false, provider.StepPlanByKey(p)}
	}
	// Alibaba Cloud's plan in Beijing given its account's access key is
	// read with that (alibaba_usage.go): no sign-in to offer
	if provider.QianwenPlan(p) && !provider.QianwenByAccessKey(p) {
		out.QianwenPlan = &qianwenPlanJSON{provider.QianwenSignedIn(p.ID), provider.QianwenAccount(p.ID), provider.QianwenOnBailian(p)}
	}
	if provider.OpenCodeAccountFor(p) {
		a := provider.OpenCodeAccountNow()
		out.OpenCodeAccount = &a
	}
	if provider.QianfanPlan(p) {
		out.QianfanPlan = &stepPlanJSON{"", provider.QianfanSignedIn(p.ID), provider.QianfanSignInURL, provider.QianfanBookmarklet(), provider.QianfanEnded(p.ID), false}
	}
	out.Key.Set = p.Key != ""
	out.Key.Masked = provider.Mask(p.Key)
	out.ProxyGone = provider.ProxyGone(p)
	if p.ID == "claude" {
		if cs := provider.ClaudeProxies(); len(cs) > 0 {
			r := egress.Worst(cs)
			out.Egress = &r
		}
	}
	if provider.BuiltinRetired(p.ID) {
		// only its plugin's row is listed now: built-in accounts not moved
		// yet are providersJSON.Unmoved's
		out.Move = &moveJSON{Package: provider.MovePackage(p.ID), State: provider.MovePlugin}
	} else if provider.Movable(p.ID) {
		m, _ := provider.MigrationOf(p.ID)
		out.Move = &moveJSON{Package: provider.MovePackage(p.ID), State: m.State, Error: m.Err, Why: m.Why}
		if m.State == provider.MoveMoving {
			out.Move.State = ""
		}
	}
	if anon := p.AnonymousKey(); anon != "" && p.Account == nil && !p.HasKey(anon) {
		out.AnonKey = anon
	}
	out.KeyList = p.KeyList()
	if out.KeyList == nil {
		out.KeyList = []provider.KeyInfo{}
	}
	// a key the gateway passes over after a failure says so on its row,
	// with the vendor's words, as an account's row does (accountRests):
	// without them a key's "400 · out of credit" said nothing of what its
	// vendor answered (@YsiCing on X)
	restKey := p.RestKeys()
	for i, k := range out.KeyList {
		if !k.On {
			continue
		}
		key := restKey(k)
		if r, ok := keyRestOf(key); ok {
			out.KeyList[i].Rest = &provider.KeyRest{Why: r.Why, Status: r.Status, Until: r.Until, Key: key, Probed: r.Probed, By: r.By, Vendor: r.Vendor, Error: r.Error, Rate: r.Rate}
		} else if n, ok := limitNoticeOf(key); ok {
			out.KeyList[i].Rest = noticeRest(n)
		} else if h, ok := conversationHoldOf(key); ok {
			out.KeyList[i].Rest = holdRest(h)
		}
	}
	keyModelRests(p.ID, out.KeyList, restKey)
	// and one with a spend cap, what it has spent of it (the gateway
	// holds it at the cap by the same count, gateway.spendHeld)
	for i, k := range out.KeyList {
		sc, ok := p.KeySpendCap(k.ID)
		if !ok {
			continue
		}
		start, reset := sc.Window(time.Now())
		spent, err := usage.KeySpent(k.ID, start, reset)
		ks := &provider.KeySpend{SpendCap: sc, Spent: spent, Held: err != nil || spent >= sc.USD, Unknown: err != nil, UnreadFile: usage.UnreadFileOf(err)}
		if !reset.IsZero() {
			ks.Reset = &reset
		}
		out.KeyList[i].Spend = ks
	}
	// and its budgets, what it has spent of each (the gateway holds the
	// provider at them by the same count, gateway.budgetHeld)
	for _, b := range p.BudgetsOn() {
		start, reset := b.Window(time.Now())
		use, err := usage.ProviderUsed(p.ID, start, reset)
		j := budgetJSON{SpendCap: b, Spent: use.USD, Reset: reset, Held: err != nil || use.USD >= b.USD, Unknown: err != nil, UnreadFile: usage.UnreadFileOf(err)}
		if b.IsTokens() {
			j.Spent, j.Used = 0, use.Tokens(b.CacheReads)
			j.Held = err != nil || j.Used >= b.Tokens
		}
		out.Budgets = append(out.Budgets, j)
	}
	// a key whose windows magpie reads takes a usage cap as an account
	// does, and says when the cap holds it (the gateway holds it by the
	// same reading, gateway.keyCapHeld)
	if p.TakesUsageCap() && p.Account == nil {
		now := time.Now()
		for i, k := range out.KeyList {
			out.KeyList[i].UsageCap = true
			ka, ok := p.KeyAccountOf(k.ID)
			if !ok {
				continue
			}
			if h := p.KeyCapHeld(ka, "", now, keyAllowance); h != nil {
				// and the models it still serves at the cap: OpenCode
				// Go's free ones, which no window counts (#7773)
				out.KeyList[i].CapHeld = &provider.KeyCapState{Used: h.Used, Cap: h.Cap, Back: h.Back, Free: p.KeyCapLeaves(ka, now, keyAllowance), Pace: h.Pace}
				if h.Pace {
					out.KeyList[i].CapHeld.Window = h.Window
				}
			} else if h, stops := p.KeyCapStops(ka, now, keyAllowance); h != nil {
				// a cap on chosen models (AccountCapModels) holds those
				// alone: the key itself isn't held
				out.KeyList[i].CapHeld = &provider.KeyCapState{Used: h.Used, Cap: h.Cap, Back: h.Back, Stops: stops, Pace: h.Pace}
				if h.Pace {
					out.KeyList[i].CapHeld.Window = h.Window
				}
			} else if h := p.KeyCapFree(ka, now, keyAllowance); h != nil {
				out.KeyList[i].CapHeld = &provider.KeyCapState{Used: h.Used, Cap: h.Cap, Back: h.Back, Some: h.Window, Pace: h.Pace}
			}
		}
	}
	// and one with a balance typed, what is left of it (the card on the
	// Usage page shows the same, provider.ownBalanceCard)
	out.TakesOwnBalance = p.TakesOwnBalance()
	for i, k := range out.KeyList {
		if e, ok := p.OwnBalanceEstimate(k.ID); ok {
			out.KeyList[i].Balance = &e
		}
	}
	if !out.Key.Set && p.Ready() {
		out.Key.Optional = true
	}
	for id, gs := range provider.MemberGroups() {
		if m, ok := strings.CutPrefix(id, p.ID+"/"); ok {
			if out.Groups == nil {
				out.Groups = map[string][]string{}
			}
			out.Groups[m] = gs
		}
	}
	for id, gs := range provider.GroupKept() {
		if m, ok := strings.CutPrefix(id, p.ID+"/"); ok {
			if out.KeptBy == nil {
				out.KeptBy = map[string][]string{}
			}
			out.KeptBy[m] = gs
		}
	}
	if p.HideGrouped && !p.Unlisted {
		for id, gs := range sets.leftToGroups() {
			if m, ok := strings.CutPrefix(id, p.ID+"/"); ok {
				if out.LeftTo == nil {
					out.LeftTo = map[string][]string{}
				}
				out.LeftTo[m] = gs
			}
		}
	}
	if a := p.Account; a != nil {
		out.Account = &accountJSON{Account: *a, Agent: a.Agent}
		out.Account.Name, out.Account.Icon = accountLabel(p)
		out.Account.Logins = provider.Logins(a.Agent)
		if a.Agent == "claude" {
			out.Account.WSL = provider.ClaudeInWSL()
		}
		if pp, ok := provider.PluginOf(p.ID); ok && p.IsPlugin() {
			// a plugin's sign-in: the page follows it by the provider's id
			out.Account.Agent, out.Account.Builtin = p.ID, pp.ID
			// agy-cli's and agy-tui's rows are read when the user refreshes
			// each one, as any other plugin's row is refreshed, once its
			// plugin reads usage at all (agy-tui 0.1.14): before, agy-tui's
			// rows still say magpie doesn't read it (#8908)
			asked := provider.UsageReadWhenAsked(p.ID) && (pp.ID == provider.AgyCLIID || pp.Usage)
			out.Account.NoUsage = provider.UsageWithheld(pp.ID) && !asked
			out.Account.Logins = provider.Logins(p.ID)
			// agy's sign-in is marked on the rows of the plugin that
			// switches it: agy-tui's while its Only switch agy's sign-in is
			// on, or else agy-cli's
			if s := provider.AgySwitcher(); pp.ID == s || s == "" && pp.ID == provider.AgyCLIID {
				out.Account.AgySignIn = markAgyOn(out.Account.Logins)
			}
			if out.Icon == "" || out.Icon == "generic" {
				out.Icon = out.Account.Icon
			}
		}
	}
	if p.Account != nil {
		out.AccountRests = accountRests(p.ID)
	}
	// both made at their size (grown from empty, exposed was the most
	// allocations of a Providers refresh's, ~100 of ~1,700), and once a
	// refresh (sets)
	exposedList := ls.Exposed
	exposed := sets.empty(&sets.exposed, len(exposedList))
	for _, m := range exposedList {
		exposed[m.ID] = true
	}
	newest := sets.empty(&sets.newest, len(ls.Newest))
	for _, m := range ls.Newest {
		newest[m.ID] = true
	}
	names, kept := p.ModelNames(), p.ModelEfforts()
	// only read, so the settings every look shares: a copy of its own for
	// each provider was 16 MB of what twenty window polls allocated
	held := settings.Shared()
	sames := held.ModelSameAs
	// a list fetched before magpie kept each model's most: the one Codex
	// CLI keeps says it
	var most []catalog.Model
	if p.Account != nil && p.Account.Agent == "codex" {
		most = catalog.Codex()
		// the Daybreak switch, where an account's list offers it
		if !p.IsPlugin() {
			out.Daybreak = provider.CodexDaybreakShown()
		}
	}
	// read once for the list: read for each model, three times over, it
	// was most of the Providers page's wait with many models (lml on
	// Discord, Windows)
	set := held
	noAPI := p.NoAPIListed()
	found := p.FoundOnBedrock()
	fast := provider.FastCheckOf(p)
	// the provider's, not a model's: asked once, not for each model
	offers := provider.FastOfferable(p)
	ultraModels := lazy.Value(provider.UltraModels)
	// the provider's catalogs worked out once, and each model priced once
	// for its list price and whether it is free
	pricer := p.Pricer()
	disabled := provider.DisabledPattern()
	// each model's provider/model ref, made once: the settings' maps and
	// every agent's hidden list are looked up by it
	var refs []string
	var refsOf joiner
	// the keys in use, whose lists say which model each has (fetchPerKey)
	var onKeys []string
	for _, k := range out.KeyList {
		if k.On {
			onKeys = append(onKeys, k.ID)
		}
	}
	keyAt := make(map[string]int, len(onKeys))
	for i, id := range onKeys {
		keyAt[id] = i
	}
	hasResponses := slices.Contains(out.Speaks, string(provider.Responses))
	// each model's load over the accounts, the accounts read once
	loadSpan := p.ModelLoadSpans(time.Now())
	if loadSpan == nil {
		loadSpan = func(string) (provider.LoadSpan, bool) { return provider.LoadSpan{}, false }
	}
	// the names the agents' lists show, counted once for the list (Twin)
	// each kind of peak hours' state, worked out once for the list
	type peakKey struct {
		k       catalog.Peak
		credits bool
	}
	peakKinds := map[peakKey]*peakHoursJSON{}
	peaksNow := func(k catalog.Peak, credits bool) *peakHoursJSON {
		key := peakKey{k: k, credits: credits}
		if peakKinds[key] == nil {
			h := peakHoursAt(k, peakClock())
			h.Credits = credits
			peakKinds[key] = h
		}
		return peakKinds[key]
	}
	listedNames := lazy.Value(func() map[string]provider.NameCount { return provider.NamesListed("") })
	named := func(m catalog.Model, on bool) modelJSON {
		ref := refsOf.join(p.ID, m.ID)
		refs = append(refs, ref)
		images := m.Images || catalog.SeesImages(m.ID)
		if m.ImageInput != nil {
			images = *m.ImageInput
		}
		own := images
		said, imageSet := provider.ImageOverrideIn(&set, p.ID, m.ID)
		if imageSet {
			images = said
		}
		window, listedWindow := p.WindowsIn(m, &set)
		output, listedOutput := p.ReplyLimitsIn(m, &set)
		j := modelJSON{ID: m.ID, Name: m.Name, Efforts: p.ListedEfforts(m), On: on, Context: window, Output: provider.OutputWithin(window, output), Listed: listedWindow, ListedOutput: provider.OutputWithin(listedWindow, listedOutput), Max: m.MaxContext, Free: m.Free, Rate: m.Rate, RateWas: m.RateWas, Tag: m.Tag, Images: images, ImageSet: imageSet, Own: own, Best: newest[m.ID], Inputs: mediaInputs(provider.InputsOf(m))}
		j.Maker, j.Released = modelMaker(m.ID, m.Name), cmp.Or(m.Released, catalog.ReleasedOf(m.ID))
		if levels := p.Sayable(m.ID, held.ModelEffortOverrides[ref]); len(levels) > 0 {
			j.ListedEfforts, j.Efforts, j.Override = j.Efforts, slices.Clone(levels), true
		}
		j.FastOffered, j.Offers = held.ModelFastOffered[ref], offers
		list, listed, free := pricer.Prices(&set, m.ID)
		j.Zero = !m.Free && free
		if j.Keys, j.KeyCount = keysApart(m.Keys, onKeys, keyAt); j.KeyCount == len(j.Keys) {
			j.KeyCount = 0
		}
		// a plugin reports a model's load by its own id, not one the user
		// lists it by (axelburks on Discord), and by the account
		ownID := p.OwnModelID(m.ID)
		// the tag its plugin changed since it listed the model (magpie.tag)
		if tag, ok := p.PluginTag(m.ID); ok {
			listed := j.Tag
			j.Tag, j.TagListed = tag, &listed
		}
		// copied out only when there is one: a pointer taken into the
		// span itself put it on the heap for every model of every poll
		if s, ok := loadSpan(m.ID); ok {
			lo, hi := s.Lo, s.Hi
			j.Load = &lo
			if hi != lo {
				j.LoadTo = &hi
			}
			j.Loads = s.Named()
		}
		if i := slices.IndexFunc(most, func(c catalog.Model) bool { return c.ID == m.ID }); j.Max == 0 && i >= 0 {
			j.Max = most[i].MaxContext
		}
		if n, ok := names[m.ID]; ok {
			j.Default = cmp.Or(m.Name, m.ID)
			j.Name = n
		} else if held.IDNames {
			// Model IDs as names: by its id, as the agents' lists name it
			// (#8645)
			j.Name = ref
		} else {
			j.Plain = m.Plain
			j.Name = cmp.Or(m.Shown, j.Name)
		}
		j.Twin = on && !held.IDNames && listedNames()[strings.ToLower(cmp.Or(j.Plain, j.Name, m.ID))].Models > 1
		if p.IsRemoteMagpie() {
			j.By = cmp.Or(m.ByShown, m.By)
			if m.RoutingGroup() {
				// drawn first, with no maker (modelOrder)
				j.Route, j.Maker, j.Released = true, "", ""
			}
			j.Local = m.Local != "" && !m.RoutingGroup() && m.By != ""
		}
		if api, ok := p.ModelAPI(m.ID); ok {
			j.API = string(api)
		}
		apis := p.ListedAPIs(m.ID)
		for _, a := range apis {
			if slices.Contains(provider.Protocols, a) {
				j.Auto = append(j.Auto, string(a))
			}
		}
		j.NoAPI = noAPI(m.ID, apis)
		j.Found = found[ownID]
		j.Same = sames[ref]
		if ownID != m.ID {
			j.Vendor = ownID
		}
		j.IDs = p.TakesModelIDs()
		j.Kind = p.ModelKind(m.ID)
		if p.Account == nil {
			j.Headers = held.ModelHeaders[ref]
		}
		j.System = held.ModelSystemPrompts[ref]
		j.Note = held.ModelNotes[ref]
		j.Upstream = held.ModelUpstreams[ref]
		j.Proxy = held.ModelProxies[ref]
		j.EffortBy = held.ModelEffortDeciders[ref]
		if j.CanFast = fast.Can(p, m.ID); j.CanFast {
			j.Tier = held.ModelTiers[ref]
			j.CanUltra = provider.UltraOn(p, m.ID, ultraModels())
			j.FastExtra = provider.FastExtra(p, m.ID)
		}
		// a value the page reads as its default isn't sent: the window and
		// reply limit the vendor listed are the ones in use unless the user
		// set their own, and most models merge by their own id
		if j.Merge = provider.MergeName(p, m.ID, m.Name); j.Merge == m.ID {
			j.Merge = ""
		}
		if j.Listed == j.Context {
			j.Listed = 0
		}
		// GPT-5.4 and later: 922,000 of prompt (Context), 1,050,000 in all,
		// as OpenAI names it; only a window models.dev gives as an input
		// limit has one
		if w := catalog.WholeOf(m.ID, j.Context); w > j.Context {
			j.Whole = w
		}
		if j.ListedOutput == j.Output {
			j.ListedOutput = 0
		}
		j.Desktop = desktop[ref]
		j.Disabled = disabled(p.ID, m.ID)
		if mp, ok := held.ModelPrices[ref]; ok {
			if pr, bad := mp.Price(); bad == "" {
				j.Price = &pr
			}
		}
		// each price copied out only when it is the one kept, as the load
		// span above
		if listed {
			price := list
			j.List, j.RemoteList = &price, p.RemotePriced(m.ID)
		} else if _, said := provider.SaidBeforeDated(&held, p.ID, m.ID); !said {
			if pr, ok := provider.MakerPrice(m.ID); ok {
				price := pr
				j.List = &price
			}
		}
		if j.List != nil {
			// an off-peak price, doubled at peak hours: the editor says so
			if k := p.PeakOf(m.ID); k != "" {
				j.List.Peak = k
			}
		} else if pr, ok := provider.SamePriceIn(&held, p.ID, m.ID); ok {
			price := pr
			j.List = &price // the model it is the same as, beside it (#2344)
		}
		if j.List != nil && j.List.Peak != "" {
			j.PeakHours = peaksNow(j.List.Peak, false)
		} else if k := p.CreditPeakOf(m.ID); k != "" {
			j.PeakHours = peaksNow(k, true)
		}
		if len(j.Efforts) == 0 {
			j.Efforts, j.Given = provider.Levels, true
			// Persistent beside them where the provider has a Responses URL
			// to say it on, or the model is one that has it: the page greys
			// it while the model is asked on another API
			if out.Persists && (hasResponses || provider.OffersPersistent(m.ID)) {
				j.Efforts = givenPersistent
			}
		}
		if k, ok := kept[m.ID]; ok {
			k = p.Sayable(m.ID, k)
			j.Kept = slices.DeleteFunc(slices.Clone(j.Efforts), func(e string) bool { return !slices.Contains(k, e) })
		}
		if provider.Reasonless(p.ID, m.ID) {
			// none of its levels is kept: each is there to tick again
			j.Reasonless, j.Kept = true, nil
		}
		return j
	}
	// the rows counted before any is made, so the list is made once at its
	// size: grown by append for the decision models and the picks it
	// lacked, and again to put those picks in front, it was 8 MB of what
	// twenty polls of the Providers page allocated with real accounts
	seen := sets.empty(&sets.seen, len(avail))
	for _, m := range avail {
		seen[m.ID] = true
	}
	// Keep an explicit empty list for remote magpie: the editor must not
	// guess that a Jev Router chat model answers System One.
	var deciders []string
	if p.IsRemoteMagpie() {
		deciders = []string{}
	}
	var deciderSet map[string]bool
	var unlisted []catalog.Model // decision models the vendor list lacks
	for _, m := range p.DecisionModels() {
		deciders = append(deciders, m.ID)
		if deciderSet == nil {
			deciderSet = map[string]bool{}
		}
		deciderSet[m.ID] = true
		if !seen[m.ID] {
			seen[m.ID] = true
			unlisted = append(unlisted, m)
		}
	}
	// Fold a vendor's decision-model alias in avail (Google's
	// models/gemini-decision-<n>, Bailian's decision-model-preview) onto the
	// canonical id in DecisionModels so the editor does not draw a duplicate
	// chip outside deciders (Anotiaww on X).
	var skipAlias map[string]string
	if deciderSet != nil {
		for _, m := range avail {
			if sent := p.DecideModelSent(m.ID); sent != m.ID && deciderSet[sent] && p.DecidesModel(m.ID) && !p.ChatsToo(m.ID) {
				if skipAlias == nil {
					skipAlias = map[string]string{}
				}
				skipAlias[m.ID] = sent
				if exposed[m.ID] {
					exposed[sent] = true
					delete(exposed, m.ID)
				}
			}
		}
	}
	if skipAlias != nil && slices.ContainsFunc(out.Chosen, func(id string) bool { return skipAlias[id] != "" }) {
		folded := make([]string, 0, len(out.Chosen))
		for _, id := range out.Chosen {
			if sent := skipAlias[id]; sent != "" {
				id = sent
			}
			if !slices.Contains(folded, id) {
				folded = append(folded, id)
			}
		}
		out.Chosen = folded
	}
	// picks the vendor list does not know go first, so they are visible,
	// the last one picked foremost
	// counted first: a catalog.Model is large, and growing the list by
	// append for a provider whose picks the vendor list lacks was 6 MB of
	// what forty polls of the Providers page allocated with real accounts
	nFront := 0
	for _, m := range exposedList {
		if !seen[m.ID] {
			nFront++
		}
	}
	var front []catalog.Model
	if nFront > 0 {
		front = make([]catalog.Model, 0, nFront)
	}
	for _, m := range exposedList {
		if !seen[m.ID] {
			front = append(front, m)
			// one picked by hand that is a decision model all the same
			// (OpenRouter's inception/mercury-decide:free, coeo91 on
			// Discord) is tested and marked as one in the editor
			if deciders != nil && p.DecidesModel(m.ID) {
				deciders = append(deciders, m.ID)
			}
		}
	}
	out.Models = sets.rows.take(len(front) + len(avail) - len(skipAlias) + len(unlisted))
	refs = make([]string, 0, cap(out.Models))
	refBytes := cap(out.Models) * (len(p.ID) + 1)
	for _, l := range [][]catalog.Model{front, avail, unlisted} {
		for _, m := range l {
			refBytes += len(m.ID)
		}
	}
	refsOf = sized(refBytes)
	for i := len(front) - 1; i >= 0; i-- {
		out.Models = append(out.Models, named(front[i], true))
	}
	for _, m := range avail {
		if skipAlias != nil && skipAlias[m.ID] != "" {
			continue
		}
		out.Models = append(out.Models, named(m, exposed[m.ID]))
	}
	for _, m := range unlisted {
		out.Models = append(out.Models, named(m, exposed[m.ID]))
	}
	if deciders != nil {
		out.Deciders = &deciders
	}
	out.Exposed = len(exposed)
	for _, m := range gateway.RetrievalModels(p, catalog.ServesEmbedding) {
		out.EmbedIDs = append(out.EmbedIDs, m.ID)
	}
	for _, m := range gateway.RetrievalModels(p, catalog.ServesRerank) {
		out.RerankIDs = append(out.RerankIDs, m.ID)
	}
	for _, m := range p.AudioModelsWithAvailable(ls.Available) {
		if m.Serves == catalog.ServesTranscription {
			out.TranscribeIDs = append(out.TranscribeIDs, m.ID)
		} else {
			out.SpeechIDs = append(out.SpeechIDs, m.ID)
		}
		if m.Name != "" && m.Name != m.ID {
			if out.AudioNames == nil {
				out.AudioNames = map[string]string{}
			}
			out.AudioNames[m.ID] = m.Name
		}
	}
	out.DecisionModels, out.DecisionIDs = p.OpenAIDecisionModels(), p.DecisionIDs
	out.APIModels = len(out.EmbedIDs)+len(out.RerankIDs)+len(out.TranscribeIDs)+len(out.SpeechIDs)+len(out.DecisionModels) > 0
	for _, ids := range [][]string{out.EmbedIDs, out.RerankIDs, out.TranscribeIDs, out.SpeechIDs, out.DecisionModels} {
		for _, id := range ids {
			if p.APIModelHidden(id) {
				out.HiddenAPIModels = append(out.HiddenAPIModels, id)
			}
		}
	}
	if len(out.Models) == 0 {
		// a vendor of embedding and rerank models alone (heatonz)
		out.Retrieval = len(out.EmbedIDs) + len(out.RerankIDs)
	}
	// its image models aren't among those agents chat with; the editor
	// lists them apart, as Settings → Models → Images is where one is picked
	for _, m := range gateway.DrawersOf(p, func() []catalog.Model { return ls.Available }) {
		out.DrawIDs = append(out.DrawIDs, m.ID)
		if held.IDNames {
			// by its id too, as the chat models above (#8645)
			m.Name = provider.ShownName(&held, p.ID+"/"+m.ID, m.Name)
		}
		if m.Name != "" && m.Name != m.ID {
			if out.DrawNames == nil {
				out.DrawNames = map[string]string{}
			}
			out.DrawNames[m.ID] = m.Name
		}
	}
	for _, id := range out.DrawIDs {
		if p.DrawerHidden(id) {
			out.HiddenDrawers = append(out.HiddenDrawers, id)
		}
	}
	out.Draws = len(out.DrawIDs) - len(out.HiddenDrawers)
	out.DrawPicks = len(out.DrawIDs) > 0 && gateway.VendorPicksDrawer(p)
	// its video models likewise (axelburks on Discord: an Ark key's
	// Seedance had nowhere to be ticked)
	for _, m := range gateway.VideomakersOf(p, func() []catalog.Model { return ls.Available }) {
		out.FilmIDs = append(out.FilmIDs, m.ID)
		if held.IDNames {
			m.Name = provider.ShownName(&held, p.ID+"/"+m.ID, m.Name)
		}
		if m.Name != "" && m.Name != m.ID {
			if out.FilmNames == nil {
				out.FilmNames = map[string]string{}
			}
			out.FilmNames[m.ID] = m.Name
		}
		if p.VideomakerHidden(m.ID) {
			out.HiddenVideomakers = append(out.HiddenVideomakers, m.ID)
		}
	}
	for _, id := range append(slices.Clone(out.DrawIDs), out.FilmIDs...) {
		if k := p.ModelKind(id); k != "" {
			if out.MediaKinds == nil {
				out.MediaKinds = map[string]string{}
			}
			out.MediaKinds[id] = k
		}
	}
	if t, ok := p.Listed(); ok {
		out.Fetched = &t
		out.Recent = p.RecentIDs(avail, time.Now())
	}
	out.ListError = p.ListError()
	for _, a := range agents {
		pa := providerAgent{ID: a.ID, Name: a.Name, Icon: a.Icon, Current: a.pid == p.ID, Model: a.model}
		if a.inGroup {
			for _, m := range a.members {
				if m.Provider.ID == p.ID {
					pa.Current, pa.Model, pa.Group = true, m.Model, a.group.Name
					break
				}
			}
		}
		if a.off != nil {
			for i, m := range out.Models {
				if a.off(refs[i]) {
					pa.Hides = append(pa.Hides, m.ID)
				}
			}
		}
		out.Agents = append(out.Agents, pa)
	}
	return out
}

// keyRestOf is gateway.RestOf, swapped in tests.
var keyRestOf = gateway.RestOf

type socketFallbackJSON struct {
	Reason string    `json:"reason,omitempty"`
	Until  time.Time `json:"until"`
}

// socketFallbackOf is gateway.SocketFallback, swapped in tests.
var socketFallbackOf = gateway.SocketFallback

// socketFallbackFor returns the active HTTP fallback window for p when p's
// effective Responses WebSocket mode is auto (#10767).
func socketFallbackFor(p provider.Provider) *socketFallbackJSON {
	if !p.TakesSocket() || p.SocketMode() != provider.SocketAuto {
		return nil
	}
	raw := strings.TrimSpace(p.Responses)
	if p.ID == "codex" && p.PluginProvider() == "" {
		raw = provider.CodexBase
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	until, reason, ok := socketFallbackOf(u.Host)
	if !ok {
		return nil
	}
	return &socketFallbackJSON{Reason: reason, Until: until}
}

// restsUnder is gateway.RestsUnder, swapped in tests.
var restsUnder = gateway.RestsUnder

// limitNoticeOf and limitNoticesUnder are gateway.LimitNoticeOf and
// gateway.LimitNoticesUnder, swapped in tests.
var (
	limitNoticeOf     = gateway.LimitNoticeOf
	limitNoticesUnder = gateway.LimitNoticesUnder
)

// conversationHoldOf and conversationHoldsUnder are
// gateway.ConversationHoldOf and gateway.ConversationHoldsUnder, swapped
// in tests.
var (
	conversationHoldOf     = gateway.ConversationHoldOf
	conversationHoldsUnder = gateway.ConversationHoldsUnder
)

// keyAllowance is provider.KeyAllowance, swapped in tests.
var keyAllowance = provider.KeyAllowance

// keyModelRests puts on each key of ks that is on its models' own rests
// in force, then the notices of those whose rests ended before the limit
// did, as the gateway keys them (restKey(k)/model, gateway.restID). A
// refusal at OpenCode Go or Zen rests the paid model alone since
// v0.1.4818, and the key row showed only a whole key's rest, so it said
// nothing of which models were out, or, with an old whole-key notice,
// that all of them were (xzhih on X, #7773).
func keyModelRests(id string, ks []provider.KeyInfo, restKey func(provider.KeyInfo) string) {
	of := map[string]int{}
	for i, k := range ks {
		if k.On {
			of[restKey(k)] = i
		}
	}
	if len(of) == 0 {
		return
	}
	add := func(key string, r provider.KeyRest) bool {
		base, model, ok := strings.Cut(key, "/")
		i, mine := of[base]
		if !ok || !mine || model == "" {
			return false
		}
		r.Model = cmp.Or(r.Model, model)
		ks[i].Rests = append(ks[i].Rests, r)
		return true
	}
	resting := map[string]bool{}
	for _, r := range restsUnder(id) {
		if add(r.Key, provider.KeyRest{Why: r.Why, Status: r.Status, Until: r.Until, Key: r.Key, Probed: r.Probed, By: r.By, Vendor: r.Vendor, Model: r.Model, Error: r.Error, Rate: r.Rate}) {
			resting[r.Key] = true
		}
	}
	for _, n := range limitNoticesUnder(id) {
		if !resting[n.Key] {
			add(n.Key, *noticeRest(n))
		}
	}
}

// noticeRest is a rate limit or quota the gateway rests on no more, as
// the row shows it: Notice set, Until when the vendor said it lifts.
func noticeRest(n gateway.LimitNotice) *provider.KeyRest {
	return &provider.KeyRest{Why: n.Why, Status: n.Status, Until: n.Until, Key: n.Key, Model: n.Model, Error: n.Error, Rate: n.Rate, Notice: true, At: n.At}
}

// holdRest is a conversation its vendor refused, kept from the account or
// key for now, as the row shows it: By "conversation", nothing resting.
func holdRest(h gateway.Rest) *provider.KeyRest {
	return &provider.KeyRest{Why: h.Why, Status: h.Status, Until: h.Until, Key: h.Key, By: h.By, Conversations: h.Conversations, Vendor: h.Vendor, Error: h.Error}
}

// accountRests are the rests in force of a subscription's accounts, by
// user in lower case: an account's own (provider@user) and each of its
// models' (provider@user/model), as the gateway keys them (restKey,
// restID); then the rate limits and quotas whose rests ended before the
// limit did (gateway.LimitNotice, @eachg0 on X), and a conversation xAI
// refused on one, held from it for now (gateway.ConversationHoldsUnder);
// nil when there are none.
func accountRests(id string) map[string][]provider.KeyRest {
	var out map[string][]provider.KeyRest
	add := func(key string, r provider.KeyRest) {
		user, model, _ := strings.Cut(strings.TrimPrefix(key, id+"@"), "/")
		if user == "" {
			return
		}
		if out == nil {
			out = map[string][]provider.KeyRest{}
		}
		r.Model = cmp.Or(r.Model, model)
		out[user] = append(out[user], r)
	}
	resting := map[string]bool{}
	for _, r := range restsUnder(id + "@") {
		resting[r.Key] = true
		add(r.Key, provider.KeyRest{Why: r.Why, Status: r.Status, Until: r.Until, Key: r.Key, Probed: r.Probed, By: r.By, Vendor: r.Vendor, Model: r.Model, Error: r.Error, Rate: r.Rate})
	}
	for _, n := range limitNoticesUnder(id + "@") {
		if !resting[n.Key] {
			add(n.Key, *noticeRest(n))
		}
	}
	for _, h := range conversationHoldsUnder(id + "@") {
		// one that rests says so, and until when, instead
		if !resting[h.Key] {
			add(h.Key, *holdRest(h))
		}
	}
	return out
}

func providersState() providersJSON { return providersStateIn(nil) }

// providersStateIn is providersState with its model rows made in rows,
// when given.
func providersStateIn(rows *modelRows) providersJSON {
	// an account signed in since start-up is listed with its vendor's
	// models, not magpie's own list of them (#204): asked behind the page,
	// which is told so and asks again, never waited for (#541)
	provider.FetchNewBehind(8 * time.Second)
	agents := agent.DetectedIn(heldAgents())
	s := providersJSON{Providers: []providerJSON{}, Presets: []presetJSON{}, Excluded: []excludedJSON{}}
	s.OnPlugins = provider.OnPlugins()
	s.Movable = provider.MovableIDs()
	// a retired built-in whose plugin is installed is the plugin's, moved
	// or not: the add sheet signs in to it through the plugin alone
	for _, id := range s.Movable {
		if _, ok := provider.PluginOf(id); ok && provider.BuiltinRetired(id) && !slices.Contains(s.OnPlugins, id) {
			s.OnPlugins = append(s.OnPlugins, id)
		}
	}
	for _, id := range s.Movable {
		if s.MovesTo == nil {
			s.MovesTo = map[string]string{}
		}
		s.MovesTo[id] = provider.MovePackage(id)
		if _, ok := plugin.WithdrawnOf(s.MovesTo[id]); ok {
			s.NoNew = append(s.NoNew, id)
		}
	}
	s.AgyMove = provider.AgyMoveUsers()
	for _, c := range provider.MoveCandidates() {
		// Antigravity's plugin is retired too: its accounts go to the
		// user's agy-cli (the one that can take them, auth.import), on
		// AgyMove's line
		if c.ID == "antigravity" && len(s.AgyMove) > 0 {
			continue
		}
		if provider.BuiltinRetired(c.ID) {
			s.Unmoved = append(s.Unmoved, c)
		}
	}
	s.Withdrawn = withdrawnLines()
	if err := provider.FileError(); err != nil {
		s.FileError = err.Error()
	}
	hidden := map[string]provider.Provider{}
	for _, p := range provider.Hidden() {
		hidden[p.ID] = p
	}
	for _, x := range provider.Excluded() {
		e := excludedJSON{Exclusion: x, Name: x.Agent, Icon: "generic"}
		if p, ok := hidden[x.Provider]; ok && x.Provider != "" {
			// a removed account as its row was named: a plugin's by the
			// provider it signs in to, not its agent "plugin" (#694)
			e.Name, e.Icon = accountLabel(p)
		} else if a, err := agentNamed(x.Agent); err == nil {
			e.Name, e.Icon = a.Name, a.Icon
		}
		s.Excluded = append(s.Excluded, e)
	}
	// kept across polls while the catalog is the same (KeptGroupFinder)
	findGroup := groupsOnce(provider.KeptGroupFinder())
	s.Deciders = deciderRefs(nil)
	uses := agentUses(agents, findGroup)
	desktop := desktopNumbers(uses)
	have := map[string]bool{}
	var remoteMCP map[string]bool // read once, at the first Remote magpie
	var connects map[string]bool  // the same
	var reports map[string]bool   // the same
	all := provider.All()
	// both lists made once at their size: each grown by append was 6 MB of
	// what forty polls of the Providers page allocated with real accounts
	s.Providers = make([]providerJSON, 0, len(all))
	media := []gwMediaJSON{}
	partners, presets := provider.Partners(), provider.Presets()
	s.Presets = make([]presetJSON, 0, len(partners)+len(presets))
	sets := infoSets{rows: rows} // one for every provider's info
	for _, p := range all {
		// a preset is added once any provider is its, whatever its id
		have[p.ID], have[p.Preset] = true, true
		info := providerInfoIn(p, provider.KeptListing(p), uses, desktop, &sets)
		if p.IsRemoteMagpie() {
			if remoteMCP == nil {
				remoteMCP = library.RemoteMCPOn()
			}
			info.LibraryMCP = remoteMCP[p.ID]
			info.LibraryShared = library.BorrowedOn()[p.ID]
			info.LibraryNote = library.BorrowNote(p.ID)
			if info.LibraryShared {
				info.LibraryTakenOut, info.LibraryTakenSets = library.TakenOut(p.ID)
			}
			if connects == nil {
				connects = agent.ConnectsAgents()
			}
			info.ConnectAgents = connects[p.ID]
			if reports == nil {
				reports = agent.ReportsAgents()
			}
			info.ReportAgents = reports[p.ID]
			info.RemoteUpdate = remoteUpdateNote(p.ID, time.Now())
		}
		s.Providers = append(s.Providers, info)
		media = append(media, gatewayMedia(p, info)...)
	}
	// partners first, as the add sheet lists them
	for _, pa := range partners {
		s.Presets = append(s.Presets, presetJSON{PresetDef: pa.PresetDef, Added: have[pa.ID], Notes: pa.Notes, Langs: pa.Langs, New: !have[pa.ID] && !provider.PartnerNoticed(pa.ID), OwnClient: presetOwnClient(pa.PresetDef)})
	}
	for _, pr := range presets {
		bases := provider.Provider{Chat: pr.Chat, Responses: pr.Responses, Anthropic: pr.Anthropic}
		team := provider.TakesZhipuTeam(bases)
		vendor, keyRegions := presetAccessKey(pr)
		s.Presets = append(s.Presets, presetJSON{PresetDef: pr, Added: have[pr.ID], ZhipuTeam: team, AccessKey: vendor != "", AccessKeyVendor: vendor, AccessKeyRegions: keyRegions, Vertex: pr.ID == provider.VertexPreset, OwnClient: presetOwnClient(pr)})
	}
	s.PluginPartners = pluginPartners()
	cat, models := provider.CatalogGroups()
	s.Gateway = gatewayJSON{URL: gateway.URL(), OnNetwork: gateway.OnNetwork(), Models: models, Calls: []gateway.Call{}, Groups: []gwGroupJSON{}, DecisionGroups: []gwGroupJSON{}, Media: media}
	shared := settings.Shared()
	s.Gateway.LAN = shared.LAN || s.Gateway.OnNetwork
	s.ProviderGroups, s.ProviderUngroupedAt, s.ProviderUngroupedFolded = shared.ProviderGroups, shared.ProviderUngroupedAt, shared.ProviderUngroupedFolded
	if s.Gateway.LAN {
		s.Gateway.LANURLs = gateway.LANURLs()
		s.Gateway.LANPublic = gateway.PublicURLs(s.Gateway.LANURLs)
		s.Gateway.Container, s.Gateway.ContainerHost = gateway.ContainerAddrs(), gateway.ContainerHostURL()
		s.Gateway.LazyCat, s.Gateway.LazyCatBox = gateway.LazyCatURL(), gateway.LazyCatBox()
		if u := gateway.PublicURL(); slices.Contains(s.Gateway.LANURLs, u) {
			s.Gateway.PublicURL, s.Gateway.PublicKind = u, gateway.URLKind(u)
		}
	}
	for _, e := range cat {
		if e.Group == "" {
			continue
		}
		// its lists are [] when empty, never null, which the page can't
		// read as a list (#1585)
		g := gwGroupJSON{ID: e.ID, Name: e.Name, Icons: append([]string{}, e.Icons...), Providers: []string{}, Efforts: e.Efforts, Shared: e.Shared, Named: e.LevelsNamed, Images: e.Images, Inputs: mediaInputs(e.Inputs), Context: e.Context, Output: e.PublishedOutput()}
		if gr, ms, ok := findGroup(e.ID); ok {
			g.Follows = groupFollows(gr)
			g.addMembers(ms, false)
		}
		s.Gateway.Groups = append(s.Gateway.Groups, g)
	}
	for _, d := range provider.ServedDecisionGroups() {
		g := gwGroupJSON{ID: provider.GroupPrefix + d.Group.ID, Name: cmp.Or(d.Group.Name, d.Group.ID), Icons: []string{}, Providers: []string{}}
		g.addMembers(d.Members, true) // an icon for each provider, as a chat group's
		s.Gateway.DecisionGroups = append(s.Gateway.DecisionGroups, g)
	}
	s.Gateway.Paused = pausedNow()
	if gw := served.Load(); gw != nil {
		s.Gateway.Running, s.Gateway.Mine, s.Gateway.Window = true, true, true
		// the calls without their bodies, which only an opened row reads
		// (GET /api/gateway/call)
		s.Gateway.Calls = gw.RecentRows()
		s.Gateway.Lanes = gw.Lanes()
	} else {
		o := gateway.ServedBy()
		s.Gateway.Running, s.Gateway.Window, s.Gateway.Version = o.Running, o.Window, o.Version
		s.Gateway.Older = o.Running && update.Newer(gateway.Version, o.Version)
		// the process that is routing, for the Routing page to name it
		// (#2606): another magpie on this computer, whose routing this
		// console shows through OwnerTrace, and its lanes for the rows
		s.Gateway.Pid, s.Gateway.Serves = o.Pid, o.Serves
		if o.Running {
			if l, ok := gateway.OwnerLanes(); ok {
				s.Gateway.Lanes = l
			}
		}
	}
	s.Gateway.Archive = archiveState()
	s.CodexDaemon = provider.CodexDaemonStale()
	s.CodexApp = provider.CodexAppStale()
	s.CodexProjects = provider.CodexAppProjectsShort()
	s.Plugins = pluginSubs()
	// and a plugin's, listed again after a sign-in (#8562): it may wait
	// its turn longer than FetchNewBehind waits for it
	s.Fetching = provider.FetchingNew() || provider.PluginListsComing()
	return s
}

// failMove is fail with why the move failed, for the page to say it in
// its reader's language.
func failMove(rw http.ResponseWriter, err error) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(rw).Encode(map[string]any{"error": err.Error(), "why": provider.WhyOf(err)})
}

// errRetired answers a move back to a built-in subscription, which magpie
// no longer runs: its plugin does.
var errRetired = errors.New("magpie's built-in subscriptions are retired: their community plugins run them")

// moveProvider and adoptProvider are provider.Move and Adopt, for tests
// to stand in for.
var (
	moveProvider  = provider.Move
	adoptProvider = provider.Adopt
	moveToAgy     = provider.MoveToAgy
)

// moveContext keeps a move going though the page that asked for it goes
// (closed, reloaded): stopped halfway, a move leaves accounts in neither
// place until it is run again.
func moveContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
}

// appLink hands an app's import link over once something here opens it
// (agent.OpenAppLink); tests stand in for the system's answer.
var appLink = agent.OpenAppLink

// fetchClaudeCode starts magpie's download of Claude Code for a Claude
// account added without a sign-in (provider.FetchClaudeCode); a var so
// tests download nothing.
var fetchClaudeCode = provider.FetchClaudeCode

func providerRoutes(mux *http.ServeMux, w Windows) {
	importAppsRoutes(mux)
	pluginRoutes(mux, w)
	traceRoutes(mux)
	contextRoutesAPI(mux)
	tuneRoutes(mux)
	groupRoutes(mux)
	localHostsRoutes(mux)
	catalogModelsRoutes(mux)
	openRouterUpstreamRoutes(mux)
	// how each key's or account's requests stand under its limit on
	// requests at once (#892), read every two seconds while a provider's
	// rows are shown; empty when the gateway runs elsewhere
	mux.HandleFunc("GET /api/lanes", func(rw http.ResponseWriter, r *http.Request) {
		lanes := map[string]gateway.Lane{}
		if gw := served.Load(); gw != nil {
			lanes = gw.Lanes()
		} else if l, ok := gateway.OwnerLanes(); ok {
			// another magpie on this computer serves the gateway: its lanes
			// are the ones to show (the rows read the same wherever it runs)
			lanes = l
		}
		writeJSON(rw, lanes)
	})
	// what the vendors' own status pages say of the APIs the providers
	// call (#971), so a vendor's outage isn't taken for a sign-in or quota
	// problem. Asked by the Providers and Usage pages; a page is read at
	// most once in upstream.Fresh, and the first look waits a little for it.
	mux.HandleFunc("GET /api/upstream", func(rw http.ResponseWriter, r *http.Request) {
		of := map[string]string{}
		var ids []string
		for _, p := range provider.All() {
			if v := upstream.VendorOf(p.Chat, p.Responses, p.Anthropic); v != "" {
				of[p.ID] = v
				if !slices.Contains(ids, v) {
					ids = append(ids, v)
				}
			}
		}
		writeJSON(rw, map[string]any{"vendors": upstream.Wait(4*time.Second, ids...), "providers": of})
	})
	mux.HandleFunc("GET /api/providers", func(rw http.ResponseWriter, r *http.Request) {
		// ?wait: an account just signed in opens in the editor with its
		// vendor's list, worth the wait there (#204)
		if r.URL.Query().Has("wait") {
			provider.FetchNew(8 * time.Second)
		}
		// ?last=1: the list kept from the last read, at once (#1519);
		// null when none is kept
		if r.URL.Query().Get("last") == "1" {
			if b, ok := lastKnownProviders(); ok {
				rw.Header().Set("Content-Type", "application/json")
				rw.Write(b)
			} else {
				writeJSON(rw, nil)
			}
			return
		}
		// the rows made in the last poll's, given back once written and
		// kept: nothing reads them after
		rows := modelRowsPool.Get().(*modelRows)
		s := providersStateIn(rows)
		if sum, ok := writeProvidersJSON(rw, s); ok {
			keepProvidersSummed(s, sum)
		}
		rows.done()
		modelRowsPool.Put(rows)
	})
	// Recent-call bodies are read only when their row is opened, not with
	// every Providers or Gateway refresh (#1521): forty calls' bodies made
	// /api/providers 20 MB. The ring may have moved on by then. ?route= is
	// the Routing page's request instead of the ring's number (Fate on
	// Discord: a request there is opened to its request and response).
	mux.HandleFunc("GET /api/gateway/call", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		if gw := served.Load(); gw != nil {
			var c gateway.Call
			ok := false
			if id, err := strconv.ParseUint(r.URL.Query().Get("id"), 10, 64); err == nil {
				c, ok = gw.RecentCall(id)
			} else if route, err := strconv.ParseInt(r.URL.Query().Get("route"), 10, 64); err == nil {
				c, ok = gw.RouteCall(route)
			}
			if gateway.HidesRequestText() {
				// Show request content off (llxth1 on X): the call's
				// headers while the ring has it, and that its bodies
				// aren't kept; nor read from the archive here
				out := map[string]any{"hidden": true}
				if ok {
					out["headers"] = c.Headers()
				}
				writeJSON(rw, out)
				return
			}
			if ok {
				writeJSON(rw, map[string]any{
					"requestBody": c.RequestBody, "responseBody": c.ResponseBody,
					"requestTruncated": c.RequestTruncated, "responseTruncated": c.ResponseTruncated,
					// the headers both ways, the client's and each upstream
					// request's, masked (usrname1833 on Discord)
					"headers": c.Headers(),
				})
				return
			}
		}
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(http.StatusNotFound)
		writeJSON(rw, map[string]string{"error": "This request is no longer in the recent calls."})
	})
	// the order the Providers tab lists them in, which is the order they
	// are tried in too (#499)
	mux.HandleFunc("POST /api/providers/arrange", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Order []string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := provider.SetOrder(in.Order); err != nil {
			fail(rw, err)
			return
		}
		writeProvidersJSON(rw, providersState())
	})
	// several providers removed at once (eiyuuzaki2333 on X: many relays
	// added, removed one at a time), each by provider.Delete as the
	// editor's Remove does, with the agents on their models moved once,
	// after the last (agent.Reseat), not through the others going too.
	// One that can't be removed is left and named in Unremoved; none
	// removed at all is refused as the editor's Remove is.
	mux.HandleFunc("POST /api/providers/delete", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var ids []string
		for _, id := range in.IDs {
			if id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			fail(rw, errors.New("no provider picked"))
			return
		}
		var unremoved []unremovedJSON
		moved, err := agent.Reseat(func() error {
			var first error
			for _, id := range ids {
				if err := provider.Delete(id); err != nil {
					u := unremovedJSON{ID: id, Error: err.Error()}
					var inUse *provider.InUse
					if errors.As(err, &inUse) {
						u.Used = inUse.Of
					}
					unremoved = append(unremoved, u)
					first = cmp.Or(first, err)
				}
			}
			if len(unremoved) == len(ids) {
				return first
			}
			return nil
		})
		if err != nil {
			fail(rw, err)
			return
		}
		st := providersState()
		st.Moved, st.Unremoved = moved, unremoved
		writeJSON(rw, st)
		keepProviders(st) // as a provider action's: the panel's switch draws it
	})
	// a picture for a provider, picked in the editor: kept by content before
	// the provider is saved, which then points at it. The page sends it as
	// base64 in JSON — the app's web view hands a scheme handler no body for
	// a File or Blob, so a picture posted as it is arrived empty — and the
	// bytes as they are are still taken.
	mux.HandleFunc("POST /api/icons", func(rw http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(io.LimitReader(r.Body, 2*provider.MaxIcon))
		if err != nil {
			fail(rw, err)
			return
		}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			var in struct{ Data string }
			if err := json.Unmarshal(b, &in); err != nil {
				fail(rw, err)
				return
			}
			if b, err = base64.StdEncoding.DecodeString(in.Data); err != nil {
				fail(rw, err)
				return
			}
		}
		icon, err := provider.StoreIcon(b)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]string{"icon": icon})
	})
	// the site's own icon, found from the provider's base URL (#12)
	mux.HandleFunc("POST /api/icons/favicon", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ URL, Name string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		icon, err := provider.FaviconFor(r.Context(), in.URL, in.Name)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]string{"icon": icon})
	})
	// a picture's address typed for the icon, or with none the letter tile;
	// one that can't be used gives the tile too, and failed says why
	mux.HandleFunc("POST /api/icons/url", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ URL, Name, Base string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		icon, failed, err := provider.IconFromURL(r.Context(), in.URL, in.Name, in.Base)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]string{"icon": icon, "failed": failed})
	})
	mux.HandleFunc("GET /api/icons/{name}", func(rw http.ResponseWriter, r *http.Request) {
		// a big picture comes scaled to what the window draws (#909)
		f, ctype := provider.IconServed(r.PathValue("name"))
		if f == "" {
			http.NotFound(rw, r)
			return
		}
		if ctype == "" {
			ctype = assetType(f)
		}
		if ctype != "" {
			rw.Header().Set("Content-Type", ctype)
		}
		// an SVG is only ever drawn as an image, never run
		rw.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		rw.Header().Set("Cache-Control", "max-age=31536000, immutable")
		http.ServeFile(rw, r, f)
	})
	mux.HandleFunc("POST /api/provider/{action}", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			provider.Provider
			// Proxy is the proxy its requests go through (#237), "" to
			// follow the global one; a save that leaves it out keeps it
			Proxy *string `json:"proxy"`
			// Decisions is the Decisions URL (#5749), "" to ask under
			// Chat's; a save that leaves it out keeps it
			Decisions *string `json:"decisions"`
			// InsecureTLS is whether the certificate of its own HTTPS
			// host is taken unchecked (#2383); a save that leaves it out
			// keeps it
			InsecureTLS *bool `json:"insecureTLS"`
			// ClientCert, ClientKey and ServerCA are the PEM files of a
			// client certificate it shows and a CA its server may be
			// signed by (#5596, provider.ClientCert); a save that leaves
			// them out keeps them
			ClientCert *string `json:"clientCert"`
			ClientKey  *string `json:"clientKey"`
			ServerCA   *string `json:"serverCA"`
			// ServerPin is the SHA-256 of the server certificate its own
			// hosts are taken with alone (provider.ServerPin), "" to check
			// them as usual; a save that leaves it out keeps it
			ServerPin *string `json:"serverPin"`
			// Resolve is the connect addresses of its hosts
			// (provider.Resolve); left out keeps what it had
			Resolve *map[string][]string `json:"resolve"`
			// Addresses are a Remote magpie's other addresses, or a
			// custom provider's backup base URLs (provider.Addresses);
			// left out keeps what it had
			Addresses *[]string `json:"addresses"`
			// HTTP1 is whether its own hosts are spoken HTTP/1.1 to; a
			// save that leaves it out keeps it
			HTTP1 *bool `json:"http1"`
			// Socket is how its Responses turns go over the Responses
			// WebSocket (#5781): auto, on, off, or "" for its default; a save
			// that leaves it out keeps it
			Socket *string `json:"socket"`
			// DisplayName is a subscription's name of the user's own, ""
			// for its vendor's; left out, it is kept
			DisplayName *string `json:"displayName"`
			// LimitRestOff is whether a quota refusal or a 429 leaves it
			// asked as usual; a save that leaves it out keeps it
			LimitRestOff *bool `json:"limitRestOff"`
			// RateRestOff is whether only a used-up quota rests it, not a
			// passing 429; a save that leaves it out keeps it
			RateRestOff *bool `json:"rateRestOff"`
			// LimitRestCap is the most, in minutes, a limit rests it, 0
			// for the vendor's time; RetryInPlaceOff whether the last one
			// left is never asked again in place (#1421). A save that
			// leaves either out keeps it
			LimitRestCap    *int  `json:"limitRestCap"`
			RetryInPlaceOff *bool `json:"retryInPlaceOff"`
			// BalanceEvery is the least time, in minutes, between two
			// reads of one key's balance, 0 for magpie's pace; a save that
			// leaves it out keeps it
			BalanceEvery *int `json:"balanceEvery"`
			// RetryCount, RetryCodes and PassCodes are its own retry
			// rules (#10287): a count of -1, or "", is Settings'; a save
			// that leaves one out keeps it
			RetryCount *int    `json:"retryCount"`
			RetryCodes *string `json:"retryCodes"`
			PassCodes  *string `json:"passCodes"`
			// ImageSide is the long edge its requests' images are fitted
			// to, 0 for as they came; a save that leaves it out keeps it
			ImageSide *int `json:"imageSide"`
			// NoBalanceProbe turns off the look for a relay's balance query;
			// a save that leaves it out keeps it
			NoBalanceProbe *bool `json:"noBalanceProbe"`
			// UpstreamProviders, on a Remote magpie, names its models by the
			// provider serving each there; a save that leaves it out keeps it
			UpstreamProviders *bool `json:"upstreamProviders"`
			// ImageFilesOff is whether DeepSeek's own API is sent an
			// agent's images inline (#5407); a save that leaves it out
			// keeps it, as `magpie provider set <id> image-files=off` set it
			ImageFilesOff *bool `json:"imageFilesOff"`
			// NativeFetch is whether DeepSeek's own Anthropic API reads pages
			// in search turns using DeepSeek's native web tools and Fetch API;
			// a save that leaves it out keeps it, as `magpie provider set <id>
			// native-fetch=on` set it
			NativeFetch *bool `json:"nativeFetch"`
			// Flex is whether Ark's pay as you go is asked at its Flex
			// tier; a save that leaves it out keeps it, as `magpie
			// provider set <id> flex=on` set it
			Flex *bool `json:"flex"`
			// ReplayReasoning is whether a Chat upstream gets a
			// conversation's reasoning_content back (provider.ReplayReasoning);
			// a save that leaves it out keeps it, as `magpie provider set <id>
			// replay-reasoning=on` set it
			ReplayReasoning *bool `json:"replayReasoning"`
			// PassErrors is whether its errors go to the agent as the
			// vendor sent them (ne9ko9); a save that leaves it out keeps
			// it, as `magpie provider set <id> errors=pass` set it
			PassErrors *bool `json:"passErrors"`
			// StreamOff is whether its replies are asked whole, and
			// StreamOnly whether non-streaming requests are always asked
			// streamed and gathered back into JSON (#10980); leaving either
			// out preserves what was saved.
			StreamOff  *bool `json:"streamOff"`
			StreamOnly *bool `json:"streamOnly"`
			// MaxConcurrency is how many requests each of its keys or
			// accounts has out at once: a number (0 none), null for what
			// its plugin says or none; a save that leaves it out keeps it
			MaxConcurrency json.RawMessage `json:"maxConcurrency"`
			// MaxAccounts is how many of its keys or accounts take
			// requests at once: a number (0 none), null for what its
			// plugin says or none; a save that leaves it out keeps it
			MaxAccounts json.RawMessage `json:"maxAccounts"`
			// QueueLimit and QueueWait are how many may wait for each key
			// or account and for how many seconds (#892): numbers, 0 or
			// null for no bound; a save that leaves them out keeps them
			QueueLimit json.RawMessage `json:"queueLimit"`
			QueueWait  json.RawMessage `json:"queueWait"`
			// NoQueue is whether none waits (provider.Provider.NoQueue);
			// a save that leaves it out keeps it
			NoQueue *bool `json:"noQueue"`
			// FirstToken is how many seconds its streamed replies may
			// take to begin (provider.Provider.FirstToken): a number, 0
			// or null for none of its own; a save that leaves it out
			// keeps it
			FirstToken json.RawMessage `json:"firstToken"`
			// MaxRPM is how many requests each key or account sends the
			// vendor in any minute: a number, 0 or null for no limit; a
			// save that leaves it out keeps it
			MaxRPM json.RawMessage `json:"maxRPM"`
			// WindowRequests and WindowMinutes are how many it sends in
			// any stretch of so many minutes: two numbers, both 0 or null
			// for no limit; a save that leaves one out keeps it
			WindowRequests json.RawMessage `json:"windowRequests"`
			WindowMinutes  json.RawMessage `json:"windowMinutes"`
			// MaxSessions is how many conversations each key or account
			// serves at once: a number, 0 or null for no limit; a save
			// that leaves it out keeps it
			MaxSessions json.RawMessage `json:"maxSessions"`
			// Limit, for accountconcurrency: the account's or key's own
			// limit, 0 for none, null for the provider's (#892)
			Limit *int `json:"limit"`
			// RateWindows are the time-of-day windows it bills at its own
			// rate (#2463); a list as checked (CheckRateWindows), null or
			// [] for none; left out, they are kept
			RateWindows json.RawMessage `json:"rateWindows"`
			// PriceRate is what it charges against the official price
			// (#819): a number, null or 0 for none; left out, it is kept
			PriceRate json.RawMessage `json:"priceRate"`
			// TopUpRate is what one of a sub2api relay's dollars cost
			// (@YIXIE233 on X): a number, null or 0 for none; left out,
			// it is kept
			TopUpRate json.RawMessage `json:"topUpRate"`
			// RateReadHours is how often, in hours, its keys' group rates
			// are read (@YIXIE233 on X): 1 to 168, null or 0 for the
			// default six; left out, it is kept
			RateReadHours json.RawMessage `json:"rateReadHours"`
			AccountOrder  []string        `json:"accountOrder"`
			// First: the arrange is the user's Make first, which routes
			// a provider under Smart In order (provider.MadeFirst)
			First bool `json:"first"`
			// New is set by the editor's Add: the provider is one more, never
			// one replacing the provider that has its id or name
			New bool `json:"new"`
			// ClearBalanceToken drops the saved balance token, which a
			// blank one in the form otherwise keeps
			ClearBalanceToken bool `json:"clearBalanceToken"`
			// PresetBalance: a preset's editor drew its Balance URL and
			// field, so they are saved as sent, an emptied one cleared;
			// a save without it keeps what the CLI set
			PresetBalance bool `json:"presetBalance"`
			// AccessKeyID is a Volcengine access key's ID or a Tencent
			// Cloud SecretId, "" for none; a save that leaves it out keeps
			// it. Its Secret (SecretAccessKey, a Tencent SecretKey) is kept
			// when sent blank, unless ClearAccessKey drops it.
			AccessKeyID    *string `json:"accessKeyID"`
			ClearAccessKey bool    `json:"clearAccessKey"`
			// ClearSessionToken drops an AWS access key's session token
			// (SessionToken), which a blank one keeps while the key's ID
			// is the same (#7687)
			ClearSessionToken bool `json:"clearSessionToken"`
			// From is the id the provider had: another is a rename
			From string `json:"from"`
			// LibraryMCP, on a Remote magpie, is its editor's switch: its
			// router a Library server (library.SetRemoteMCP); left out,
			// it stays as it is
			LibraryMCP *bool `json:"libraryMCP"`
			// MediaURL and MediaAPI are a custom provider's Image and
			// video URL and its format (moreurls.js), sent once changed;
			// left out, they are kept
			MediaURL *string `json:"mediaURL"`
			MediaAPI *string `json:"mediaAPI"`
			// QuotaGroups are a custom provider's named allowances
			// (quotagroups.js), [] for none; left out, they are kept
			QuotaGroups *[]provider.QuotaGroup `json:"quotaGroups"`
			// LibraryShared, on a Remote magpie, is the switch for its
			// Library's skills and prompts (library.SetBorrow)
			LibraryShared *bool `json:"libraryShared"`
			// ConnectAgents, on a Remote magpie, is the switch that
			// connects here the agents it has connected
			// (agent.SetConnectAgents)
			ConnectAgents *bool `json:"connectAgents"`
			// ReportAgents, on a Remote magpie, is the switch that tells
			// it this computer's agents (agent.SetReportAgents)
			ReportAgents *bool `json:"reportAgents"`
			// CopyOf, with New, is the provider the new one is a copy of
			// (#268): its key and what else the form doesn't carry are
			// taken from it when left out
			CopyOf string `json:"copyOf"`
			// Model and ModelName, for name: the name the user gives one
			// of its models, "" for its own again
			Model     string `json:"model"`
			ModelName string `json:"modelName"`
			// Efforts, for efforts: the reasoning levels it offers, none
			// for all it has
			Efforts []string `json:"efforts"`
			// Images, for images: whether the model takes images. Nil
			// gives the vendor's answer back.
			Images *bool `json:"images"`
			// ModelPrefs, for save: the names, levels and images the
			// editor's Model settings changed, by model id, made with the
			// rest of the Save and not a click at a time
			ModelPrefs map[string]provider.ModelPref `json:"modelPrefs"`
			// Outputs, for save: the reply limits the editor's Max output
			// says, by model id, "*" for all (provider.SetModelOutputs); a
			// save that leaves it out keeps them
			Outputs map[string]int `json:"outputs"`
			// Compacts, for save: the thresholds the editor's Compact at
			// says, by model id, "*" for all (provider.SetModelCompacts,
			// #876); a save that leaves it out keeps them
			Compacts map[string]int `json:"compacts"`
			// Routing and Affinity, for route, affinity and save: how
			// requests spread over its keys or accounts, and how long a
			// conversation stays with the one that answered it. The
			// editor's Save sends them only when picked there, a save
			// that leaves them out keeping them: the Routing page's Stays
			// was lost at each Save of the provider's editor, which never
			// sent it.
			Routing  *string `json:"routing"`
			Affinity *string `json:"affinity"`
			// Sink, for sink and save: whether one rate limited with
			// quota left goes to the back (provider.Provider.Sink); a
			// save that leaves it out keeps it
			Sink *bool `json:"sink"`
			// NativeCompaction, for save: Codex's compaction asked of it
			// as Codex sent it (provider.Provider.NativeCompaction); a save
			// that leaves it out keeps it
			NativeCompaction *bool `json:"nativeCompaction"`
			// PassUserAgent, for save: the editor's Send the agent's own
			// User-Agent (provider.Provider.MagpieUserAgent off); a save
			// that leaves it out keeps it
			PassUserAgent *bool `json:"passUserAgent"`
			// AuthHeader, for save: which header the key goes in on a
			// third-party Anthropic API (provider.Provider.AuthHeader); a
			// save that leaves it out keeps it, one learned too
			AuthHeader *string `json:"authHeader"`
			// Test, for test: models to send a request each, in place of
			// one per endpoint
			Test []string `json:"test"`
			// Every, for test with Test: each model asked on every key
			// that's on (provider.TestEveryKey), answered by key
			Every bool `json:"every"`
			// As, for test: the agent the request is asked as
			// (provider.TestAs: "codex", "claude-code"), "" as magpie
			As string `json:"as"`
			// Run, for test and teststop: the window's name for one
			// test, which its Stop ends (testRuns)
			Run string `json:"run"`
			// DetectModels, for detect: models to ask on each API, each
			// answered on its own, in place of Model
			DetectModels []string `json:"detectModels"`
			// Picked, for detect with no Model: the models the form has
			// picked and not saved yet, one of which each API is asked
			// for before the saved picks or the vendor's list (#1545)
			Picked []string `json:"picked"`
			// Account and Allow, for accountmodels: the account (its name)
			// or key (its id) and the models it alone serves, none for all
			// the provider's (#474)
			Account string   `json:"account"`
			Allow   []string `json:"allow"`
			// Offered, for accountmodels: every model the picker showed,
			// kept as what the list was picked from (AccountModelsSeen)
			Offered []string `json:"offered"`
			// Agent, for agentaccount: the agent Account is set for, ""
			// for every one (nb5p on Discord)
			Agent string `json:"agent"`
			// Agents, for onlyagents: the agents the provider is kept to,
			// none for every one
			Agents []string `json:"agents"`
			// AllKeys, for key: every key the provider holds, one a line,
			// for Copy all keys (provider.AllKeys)
			AllKeys bool `json:"allKeys"`
			// Cap, for accountcap: the share (0.1–99.9, one decimal place
			// at most) of its windows the account is used to at most, 0
			// for no cap; for windowcap, the share of Window alone
			// (0.1–99.9, 100 for none on it), 0 to have it follow the
			// account's cap. Left out it is 0, but beside CapModels, which
			// then leaves the cap as it is
			Cap    *float64 `json:"cap"`
			Window string   `json:"window"`
			// CapModels, for accountcap: the models alone every cap of the
			// account stops, none for every model; left out, the list
			// stays (provider.AccountCapModels)
			CapModels *[]string `json:"capModels"`
			// Windows, for windowcap, in place of Window: a family's
			// windows, which the GUI shows as one meter
			Windows []string `json:"windows"`
			// Amount, for windowcap in place of Cap: a fixed amount of the
			// window's own unit the account is used to at most, 0 to lift it
			// (provider.AccountWindowAmounts)
			Amount *float64 `json:"amount"`
			// Pace, for windowcap in place of Cap: whether the window is
			// kept to its pace; its share or amount stays
			// (provider.AccountWindowPaces)
			Pace *bool `json:"pace"`
			// Weight, for accountweight: the account's share under By
			// weight routing, provider.MinWeight to provider.MaxKeyWeight
			// (0 or 1: none)
			Weight float64 `json:"weight"`
			// Spend, for keyspendcap: the spend cap set on the key Account
			// (its id), in USD a day, a month or in all (or in CNY, its USD
			// worked out when it is saved); none, or an amount of 0, takes
			// it off
			Spend *provider.SpendCap `json:"spend"`
			// Period, for budget: the budget's period (day, week or month)
			// that Spend sets, none taking it off; Spend with tokens sets
			// its budget of tokens, and with Tokens none takes that off
			Period string `json:"period"`
			Tokens bool   `json:"tokens"`
			// Balance, for keyownbalance: the balance typed for the key
			// Account (its id), counted from now, in USD or, with Currency
			// "cny", in yuan; none takes it off
			Balance  *float64 `json:"balance"`
			Currency string   `json:"currency"`
			// Refill, for keybalancerefill: when the key's balance typed
			// is whole again; none for never
			Refill *provider.Refill `json:"refill"`
			// Expiring, for keyexpiring: a grant of credit that expires
			// on the key's balance typed, {amount, until}, added beside
			// the others; with Remove, the grant {at} (or every one
			// {until}) taken off; none takes every grant off
			Expiring *provider.Expiring `json:"expiring"`
			Remove   bool               `json:"remove"`
			// Alias, for accountname: the account's name of the user's
			// own, "" to take it off (#1515)
			Alias string `json:"alias"`
			// Typed, for test and models: the request carries the editor's
			// form, which is tried as it stands before a Save (see typed)
			Typed bool `json:"typed"`
			// PluginOptions, for models: a plugin provider's options as
			// the editor's form holds them before a Save (only those
			// changed), which its Fetch models lists by and saves nowhere
			// (plugin.WithTypedOptions)
			PluginOptions map[string]bool `json:"pluginOptions"`
			// Base, for detect: the base URL typed, asked as each API
			// takes it where the form has no URL of that API's own
			Base string `json:"base"`
			// NoModels, for save: the editor's Select none, kept with no
			// model picked (#1818); a save that leaves it out keeps it
			NoModels *bool `json:"noModels"`
			// BestInFamily, for save: the editor's Best in family, kept
			// with no model picked; a save that leaves it out keeps it
			BestInFamily *bool `json:"bestInFamily"`
			// FreeOnly, for save: the editor's Free only, kept with no
			// model picked; a save that leaves it out keeps it
			FreeOnly *bool `json:"freeOnly"`
			// ListOff, for save and model preview: Fetch the model list unticked; a save
			// that leaves it out keeps it
			ListOff *bool `json:"listOff"`
			// Hours, for off: switched off for that many hours, then on
			// again by itself (provider.SetOffFor); none until switched on
			Hours float64 `json:"hours"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(rw, err)
			return
		}
		in := req.Provider
		if req.Decisions != nil {
			in.Decisions = *req.Decisions
		}
		if !provider.BillingOK(in.Billing) {
			fail(rw, fmt.Errorf("billing is plan, payg or empty, not %q", in.Billing))
			return
		}
		if req.NoModels != nil {
			in.NoModels = *req.NoModels
		}
		if req.BestInFamily != nil {
			in.BestInFamily = *req.BestInFamily
		}
		if req.FreeOnly != nil {
			in.FreeOnly = *req.FreeOnly
		}
		if req.ListOff != nil {
			in.ListOff = *req.ListOff
		}
		if req.Routing != nil {
			in.Routing = *req.Routing
		}
		if req.Affinity != nil {
			in.Affinity = *req.Affinity
		}
		if req.Sink != nil {
			in.Sink = *req.Sink
		}
		if req.NativeCompaction != nil {
			in.NativeCompaction = *req.NativeCompaction
		}
		if req.PassUserAgent != nil {
			in.MagpieUserAgent = !*req.PassUserAgent
		}
		if req.AuthHeader != nil {
			in.AuthHeader = *req.AuthHeader
		}
		var moved []agent.Move
		var agyMoved []provider.ImportedAccount
		var placed string // the name of the region a saved provider was moved to, its key being that place's
		// a Remote magpie saved that this computer couldn't connect to
		var unreached *provider.RemoteReach
		switch r.PathValue("action") {
		case "show":
			// a signed-in account the user removed, back with its picks
			if err := provider.ShowAccount(in.ID); err != nil {
				fail(rw, err)
				return
			}
		case "move":
			// a built-in subscription's accounts onto its community plugin,
			// with the models the editor has picked kept first: a failed
			// move says to untick one the plugin doesn't serve, and the
			// editor's Try again is pressed with it unticked but not saved
			// (noting_ever on X: deep-model unticked, and the move failed
			// on it all the same)
			if in.Models != nil && !in.NoModels {
				var err error
				if moved, err = agent.Reseat(func() error { return provider.SetModels(in.ID, in.Models) }); err != nil {
					fail(rw, err)
					return
				}
			}
			ctx, cancel := moveContext(r)
			defer cancel()
			if err := moveProvider(ctx, in.ID); err != nil {
				failMove(rw, err)
				return
			}
		case "adopt":
			// a built-in subscription not signed in to, onto its plugin
			// first: the plugin installed, and its sign-in the plugin's
			ctx, cancel := moveContext(r)
			defer cancel()
			if err := adoptProvider(ctx, in.ID); err != nil {
				failMove(rw, err)
				return
			}
		case "toagy":
			// the retired Antigravity plugin's accounts onto Antigravity
			// (local agy CLI), which signs in with the same Google client
			// (@tongzhenbao on X)
			ctx, cancel := moveContext(r)
			defer cancel()
			var err error
			if agyMoved, err = moveToAgy(ctx); err != nil {
				failMove(rw, err)
				return
			}
		case "moveback":
			// the built-ins are retired: there is no going back to one
			fail(rw, errRetired)
			return
		case "quiet":
			// a removed account's "Add it back" line, dismissed (#116)
			if err := provider.QuietAccount(in.ID); err != nil {
				fail(rw, err)
				return
			}
		case "tuck", "untuck":
			// a removed account hidden from the Add sheet's "Removed from
			// magpie" too, or listed there again (#116)
			if err := provider.TuckAccount(in.ID, r.PathValue("action") == "tuck"); err != nil {
				fail(rw, err)
				return
			}
		case "forget":
			// a removed account signed out for good: adding it back
			// later signs in afresh rather than bringing it back (#694)
			if err := provider.ForgetAccount(in.ID); err != nil {
				fail(rw, err)
				return
			}
		case "keychain-retry":
			// Try again beside Codex's sign-in the macOS keychain didn't
			// give: a refusal kept is dropped and the item read once
			// (#2367); its answer, or that the prompt is still up
			if err := provider.RetryCodexKeychain(); err != nil {
				fail(rw, err)
				return
			}
		case "save":
			// a socket= it doesn't know is refused, not saved as the default
			if req.Socket != nil {
				mode, ok := provider.ParseSocket(*req.Socket)
				if !ok {
					fail(rw, fmt.Errorf("socket=auto|on|off|default, not %q", *req.Socket))
					return
				}
				*req.Socket = mode
			}
			// a preset needs nothing but the key; a saved provider keeps
			// its key when the form left it blank
			if pr, err := provider.FromPreset(in.Preset); err == nil && in.Chat == "" && in.Responses == "" && in.Anthropic == "" && in.Gemini == "" {
				pr.Key, pr.KeyName, pr.Models, pr.Fallback, pr.Headers, pr.BalanceToken, pr.Contexts = in.Key, in.KeyName, in.Models, in.Fallback, in.Headers, in.BalanceToken, in.Contexts
				pr.MaxImages = in.MaxImages
				pr.ZhipuTeam = in.ZhipuTeam
				pr.NoModels = in.NoModels
				pr.BestInFamily = in.BestInFamily
				pr.FreeOnly = in.FreeOnly
				pr.Delisted = in.Delisted // [] gives up the picks away (DropAway)
				pr.ListOff = in.ListOff
				pr.ExtraBody = in.ExtraBody
				pr.ReplyHeaders = in.ReplyHeaders
				pr.PassHeaders = in.PassHeaders
				pr.SecretAccessKey = in.SecretAccessKey
				pr.SessionToken = in.SessionToken
				pr.Vertex = in.Vertex
				pr.Searches = in.Searches
				pr.PinUpstream = in.PinUpstream
				pr.Unredacted = in.Unredacted
				pr.ReplayReasoning = in.ReplayReasoning
				pr.CountFree = in.CountFree
				pr.Billing = in.Billing
				pr.NativeCompaction = in.NativeCompaction
				pr.MagpieUserAgent = in.MagpieUserAgent
				pr.AuthHeader = in.AuthHeader
				pr.Decisions = in.Decisions
				// and what its editor sets beside them: how requests spread
				// over its keys, how long a conversation stays, the one
				// rate limited to the back, which models are listed and each key's proxy.
				// A decision-only preset (TypeSafe Jev) has no chat URL, so
				// every save of its editor came here, and In order went
				// back to Smart (fflake33 on Discord)
				pr.Routing, pr.Affinity, pr.Sink = in.Routing, in.Affinity, in.Sink
				pr.Unlisted, pr.HideGrouped = in.Unlisted, in.HideGrouped
				// the models unticked in its editor; a body that leaves a
				// kind out (its editor drew without modelorder.js, whose
				// mediaHidden sends them) keeps it, and [] clears it
				for _, h := range []struct{ to, in *[]string }{{&pr.HiddenDrawers, &in.HiddenDrawers}, {&pr.HiddenVideomakers, &in.HiddenVideomakers}, {&pr.HiddenAPIModels, &in.HiddenAPIModels}, {&pr.DecisionIDs, &in.DecisionIDs}} {
					if *h.in != nil {
						*h.to = *h.in
					}
				}
				pr.AccountProxies = in.AccountProxies
				if in.Name != "" {
					pr.Name = in.Name
				}
				if in.ID != "" {
					pr.ID = in.ID
				}
				// a decision API's address the user gave, such as the
				// Cloudflare one naming the account
				if d := strings.TrimSpace(in.Decide); d != "" && pr.Decide != "" {
					pr.Decide = d
				}
				in = pr
			}
			// fields the body can't be given are refused, not dropped
			// unseen (#1604)
			if why := provider.ExtraBodyOK(in.ExtraBody); why != "" {
				fail(rw, errors.New(why))
				return
			}
			// and reply headers magpie never passes on (#4145)
			if why := provider.ReplyHeadersOK(in.ReplyHeaders); why != "" {
				fail(rw, errors.New(why))
				return
			}
			// and request headers that carry magpie's key or the
			// connection's own
			if why := provider.RequestHeadersOK(in.PassHeaders); why != "" {
				fail(rw, errors.New(why))
				return
			}
			cc, keepCC, err := concurrencyOf(req.MaxConcurrency)
			if err != nil {
				fail(rw, err)
				return
			}
			in.MaxConcurrency = cc
			ma, keepMA, err := limitOf(req.MaxAccounts, "accounts at once")
			if err != nil {
				fail(rw, err)
				return
			}
			in.MaxAccounts = ma
			ql, keepQL, err := queueOf(req.QueueLimit, "queue length")
			if err != nil {
				fail(rw, err)
				return
			}
			qw, keepQW, err := queueOf(req.QueueWait, "queue wait")
			if err != nil {
				fail(rw, err)
				return
			}
			if err := provider.CheckQueue(ql, qw); err != nil {
				fail(rw, err)
				return
			}
			in.QueueLimit, in.QueueWait = ql, qw
			ft, keepFT, err := queueOf(req.FirstToken, "first token wait")
			if err != nil {
				fail(rw, err)
				return
			}
			if ft < 0 || ft > provider.FirstTokenLongest {
				fail(rw, fmt.Errorf("a reply is given from 1 to %d seconds to begin, or 0 for none of its own, not %d", provider.FirstTokenLongest, ft))
				return
			}
			in.FirstToken = ft
			rpm, keepRPM, err := queueOf(req.MaxRPM, "requests a minute")
			if err != nil {
				fail(rw, err)
				return
			}
			if err := provider.CheckRPM(rpm); err != nil {
				fail(rw, err)
				return
			}
			in.MaxRPM = rpm
			window, keepWindow, err := queueOf(req.WindowRequests, "requests in a window")
			if err != nil {
				fail(rw, err)
				return
			}
			minutes, keepMinutes, err := queueOf(req.WindowMinutes, "window's minutes")
			if err != nil {
				fail(rw, err)
				return
			}
			in.WindowRequests, in.WindowMinutes = window, minutes
			if req.New { // one saved before is checked with what it keeps
				if err := provider.CheckWindow(window, minutes); err != nil {
					fail(rw, err)
					return
				}
			}
			sessions, keepSessions, err := queueOf(req.MaxSessions, "conversations at once")
			if err != nil {
				fail(rw, err)
				return
			}
			if err := provider.CheckSessions(sessions); err != nil {
				fail(rw, err)
				return
			}
			in.MaxSessions = sessions
			rate, keepRate, err := priceRateOf(req.PriceRate)
			if err != nil {
				fail(rw, err)
				return
			}
			in.PriceRate = rate
			topUp, keepTopUp, err := topUpRateOf(req.TopUpRate)
			if err != nil {
				fail(rw, err)
				return
			}
			in.TopUpRate = topUp
			every, keepEvery, err := rateReadHoursOf(req.RateReadHours)
			if err != nil {
				fail(rw, err)
				return
			}
			in.RateReadHours = every
			// each key's own rate, by its id (@tnt12231 on X): {} takes
			// them all off, left out they are kept
			for k, r := range in.KeyPriceRates {
				if bad := provider.KeyPriceRateOK(r); bad != "" {
					fail(rw, fmt.Errorf("%s, not %v (key %s)", bad, r, k))
					return
				}
			}
			// each key's factor on its read rate (@YIXIE233 on X): {}
			// takes them all off, left out they are kept
			for k, f := range in.KeyRateFactors {
				if bad := provider.KeyRateFactorOK(f); bad != "" {
					fail(rw, fmt.Errorf("%s, not %v (key %s)", bad, f, k))
					return
				}
			}
			// each API's own rate (@iXerol on X): {} takes them all off,
			// left out they are kept
			for k, r := range in.EndpointPriceRates {
				if ep, err := provider.ParseEndpoint(k); err != nil || string(ep) != k {
					fail(rw, fmt.Errorf("an API is chat, responses, anthropic or gemini, not %q", k))
					return
				}
				if bad := provider.KeyPriceRateOK(r); bad != "" {
					fail(rw, fmt.Errorf("%s, not %v (%s)", bad, r, k))
					return
				}
			}
			wins, keepWins, err := rateWindowsOf(req.RateWindows)
			if err != nil {
				fail(rw, err)
				return
			}
			if !keepWins {
				in.RateWindows = wins
			}
			// many keys pasted into the key field (361 on Discord: a provider
			// added with hundreds): the first is the key, the others its
			// accounts, as Paste several adds them
			var moreKeys []string
			if ks := provider.SplitKeys(in.Key); len(ks) > 1 {
				saved := req.From
				if saved == "" {
					saved = in.ID
				}
				if o, err := provider.Find(saved); req.New || err != nil || o.Key != in.Key {
					in.Key, moreKeys = ks[0], ks[1:]
				}
			}
			in.KeyName = strings.TrimSpace(in.KeyName)
			if len(moreKeys) > 0 || strings.TrimSpace(in.Key) == "" {
				in.KeyName = ""
			}
			if req.AccessKeyID != nil {
				in.AccessKeyID = strings.TrimSpace(*req.AccessKeyID)
			}
			if req.MediaURL != nil {
				in.MediaURL = *req.MediaURL
			}
			if req.MediaAPI != nil {
				in.MediaAPI = *req.MediaAPI
			}
			if req.QuotaGroups != nil {
				in.QuotaGroups = *req.QuotaGroups
			}
			in.SecretAccessKey = strings.TrimSpace(in.SecretAccessKey)
			in.SessionToken = strings.TrimSpace(in.SessionToken)
			{
				var count *int
				if req.RetryCount != nil && *req.RetryCount != -1 {
					count = req.RetryCount
				}
				if err := settings.RetryRulesOK(count, ptrStr(req.RetryCodes), ptrStr(req.PassCodes)); err != nil {
					fail(rw, err)
					return
				}
			}
			var old *provider.Provider
			if req.New && in.NativeCompaction && !in.CarriesCompaction() {
				fail(rw, fmt.Errorf("%s can't carry Codex's native compaction: a Responses provider or account must support compaction, and plugins must declare it", cmp.Or(in.Name, in.ID)))
				return
			}
			if req.New {
				// a second one of a preset, or a name already in use, is
				// added beside the first under the next free id
				if req.Proxy != nil {
					in.Proxy = *req.Proxy
				}
				if req.InsecureTLS != nil {
					in.InsecureTLS = *req.InsecureTLS
				}
				in = withCerts(in, nil, req.ClientCert, req.ClientKey, req.ServerCA, req.ServerPin, req.Resolve, req.Addresses)
				if req.HTTP1 != nil {
					in.HTTP1 = *req.HTTP1
				}
				if req.Socket != nil {
					in.Socket, _ = provider.ParseSocket(*req.Socket)
				}
				if req.LimitRestOff != nil {
					in.LimitRestOff = *req.LimitRestOff
				}
				if req.RateRestOff != nil {
					in.RateRestOff = *req.RateRestOff
				}
				if req.LimitRestCap != nil {
					in.LimitRestCap = *req.LimitRestCap
				}
				if req.BalanceEvery != nil {
					in.BalanceEvery = *req.BalanceEvery
				}
				if req.ImageSide != nil {
					in.ImageSide = *req.ImageSide
				}
				if req.RetryInPlaceOff != nil {
					in.RetryInPlaceOff = *req.RetryInPlaceOff
				}
				in.RetryCount, in.RetryCodes, in.PassCodes = retryRulesOf(req.RetryCount, req.RetryCodes, req.PassCodes, nil)
				if req.NoBalanceProbe != nil {
					in.NoBalanceProbe = *req.NoBalanceProbe
				}
				if req.UpstreamProviders != nil {
					in.UpstreamProviders = *req.UpstreamProviders && in.IsRemoteMagpie()
				}
				if req.ImageFilesOff != nil {
					in.ImageFilesOff = *req.ImageFilesOff
				}
				if req.NativeFetch != nil {
					in.NativeFetch = *req.NativeFetch
				}
				if req.Flex != nil {
					in.Flex = *req.Flex
				}
				if req.ReplayReasoning != nil {
					in.ReplayReasoning = *req.ReplayReasoning
				}
				if req.PassErrors != nil {
					in.PassErrors = *req.PassErrors
				}
				if req.StreamOff != nil && *req.StreamOff && req.StreamOnly != nil && *req.StreamOnly {
					fail(rw, errors.New("streamOff and streamOnly cannot both be set"))
					return
				}
				if req.StreamOff != nil {
					in.StreamOff = *req.StreamOff
				}
				if req.StreamOnly != nil {
					in.StreamOnly = *req.StreamOnly
				}
				if req.NoQueue != nil {
					in.NoQueue = *req.NoQueue
				}
				add := provider.Add
				if req.CopyOf != "" {
					add = func(p provider.Provider) (string, error) { return provider.AddCopy(p, req.CopyOf) }
				}
				id, err := add(in)
				if err != nil {
					fail(rw, err)
					return
				}
				in.ID = id
			} else {
				// a rename saves the rest under the id it had, then moves it
				to := strings.ToLower(strings.TrimSpace(in.ID))
				rename := req.From != "" && req.From != to
				if rename {
					if to == "" || to != provider.Slug(to) {
						fail(rw, fmt.Errorf("a provider's id must be lowercase letters, digits and dashes, not %q", in.ID))
						return
					}
					in.ID = req.From
				}
				old, _ = provider.Find(in.ID)
				if req.Proxy != nil {
					in.Proxy = *req.Proxy
				} else if old != nil {
					in.Proxy = old.Proxy
				}
				if req.Decisions == nil && old != nil {
					in.Decisions = old.Decisions
				}
				if req.InsecureTLS != nil {
					in.InsecureTLS = *req.InsecureTLS
				} else if old != nil {
					in.InsecureTLS = old.InsecureTLS
				}
				in = withCerts(in, old, req.ClientCert, req.ClientKey, req.ServerCA, req.ServerPin, req.Resolve, req.Addresses)
				if req.HTTP1 != nil {
					in.HTTP1 = *req.HTTP1
				} else if old != nil {
					in.HTTP1 = old.HTTP1
				}
				if req.Socket != nil {
					in.Socket, _ = provider.ParseSocket(*req.Socket)
				} else if old != nil {
					in.Socket = old.Socket
				}
				if req.DisplayName != nil {
					in.DisplayName = *req.DisplayName
				} else if old != nil {
					in.DisplayName = old.DisplayName
				}
				if req.LimitRestOff != nil {
					in.LimitRestOff = *req.LimitRestOff
				} else if old != nil {
					in.LimitRestOff = old.LimitRestOff
				}
				if req.RateRestOff != nil {
					in.RateRestOff = *req.RateRestOff
				} else if old != nil {
					in.RateRestOff = old.RateRestOff
				}
				if req.LimitRestCap != nil {
					in.LimitRestCap = *req.LimitRestCap
				} else if old != nil {
					in.LimitRestCap = old.LimitRestCap
				}
				if req.BalanceEvery != nil {
					in.BalanceEvery = *req.BalanceEvery
				} else if old != nil {
					in.BalanceEvery = old.BalanceEvery
				}
				if req.ImageSide != nil {
					in.ImageSide = *req.ImageSide
				} else if old != nil {
					in.ImageSide = old.ImageSide
				}
				if req.RetryInPlaceOff != nil {
					in.RetryInPlaceOff = *req.RetryInPlaceOff
				} else if old != nil {
					in.RetryInPlaceOff = old.RetryInPlaceOff
				}
				in.RetryCount, in.RetryCodes, in.PassCodes = retryRulesOf(req.RetryCount, req.RetryCodes, req.PassCodes, old)
				if req.NoBalanceProbe != nil {
					in.NoBalanceProbe = *req.NoBalanceProbe
				} else if old != nil {
					in.NoBalanceProbe = old.NoBalanceProbe
				}
				if req.UpstreamProviders != nil {
					in.UpstreamProviders = *req.UpstreamProviders && in.IsRemoteMagpie()
				} else if old != nil {
					in.UpstreamProviders = old.UpstreamProviders
				}
				// DeepSeek's images sent inline, set here or with `magpie
				// provider set <id> image-files=off` (#5407)
				if req.ImageFilesOff != nil {
					in.ImageFilesOff = *req.ImageFilesOff
				} else if old != nil {
					in.ImageFilesOff = old.ImageFilesOff
				}
				// DeepSeek's native web fetch, set here or with `magpie
				// provider set <id> native-fetch=on`
				if req.NativeFetch != nil {
					in.NativeFetch = *req.NativeFetch
				} else if old != nil {
					in.NativeFetch = old.NativeFetch
				}
				// Ark's Flex, set here or with `magpie provider set <id>
				// flex=on`
				if req.Flex != nil {
					in.Flex = *req.Flex
				} else if old != nil {
					in.Flex = old.Flex
				}
				if req.ReplayReasoning != nil {
					in.ReplayReasoning = *req.ReplayReasoning
				} else if old != nil {
					in.ReplayReasoning = old.ReplayReasoning
				}
				if req.PassErrors != nil {
					in.PassErrors = *req.PassErrors
				} else if old != nil {
					in.PassErrors = old.PassErrors
				}
				if req.StreamOff != nil && *req.StreamOff && req.StreamOnly != nil && *req.StreamOnly {
					fail(rw, errors.New("streamOff and streamOnly cannot both be set"))
					return
				}
				if req.StreamOff != nil {
					in.StreamOff = *req.StreamOff
					if *req.StreamOff && req.StreamOnly == nil {
						in.StreamOnly = false
					}
				} else if old != nil {
					in.StreamOff = old.StreamOff
				}
				if req.StreamOnly != nil {
					in.StreamOnly = *req.StreamOnly
					if *req.StreamOnly && req.StreamOff == nil {
						in.StreamOff = false
					}
				} else if old != nil && !(req.StreamOff != nil && *req.StreamOff) {
					in.StreamOnly = old.StreamOnly
				}
				if keepCC && old != nil {
					in.MaxConcurrency = old.MaxConcurrency
				}
				if keepMA && old != nil {
					in.MaxAccounts = old.MaxAccounts
				}
				if keepQL && old != nil {
					in.QueueLimit = old.QueueLimit
				}
				if keepQW && old != nil {
					in.QueueWait = old.QueueWait
				}
				if req.NoQueue != nil {
					in.NoQueue = *req.NoQueue
				} else if old != nil {
					in.NoQueue = old.NoQueue
				}
				if keepFT && old != nil {
					in.FirstToken = old.FirstToken
				}
				if keepRPM && old != nil {
					in.MaxRPM = old.MaxRPM
				}
				if keepWindow && old != nil {
					in.WindowRequests = old.WindowRequests
				}
				if keepMinutes && old != nil {
					in.WindowMinutes = old.WindowMinutes
				}
				// checked once the one left out is the provider's: neither
				// says a limit without the other
				if err := provider.CheckWindow(in.WindowRequests, in.WindowMinutes); err != nil {
					fail(rw, err)
					return
				}
				if keepSessions && old != nil {
					in.MaxSessions = old.MaxSessions
				}
				if keepRate && old != nil {
					in.PriceRate = old.PriceRate
				}
				if keepTopUp && old != nil {
					in.TopUpRate = old.TopUpRate
				}
				if keepEvery && old != nil {
					in.RateReadHours = old.RateReadHours
				}
				if in.TopUpRate > 0 && (old == nil || old.TopUpRate != in.TopUpRate || old.RateReadHours != in.RateReadHours) {
					defer provider.ReadKeyRatesSoon()
				}
				if in.KeyPriceRates == nil && old != nil {
					in.KeyPriceRates = old.KeyPriceRates
				}
				if in.KeyRateFactors == nil && old != nil {
					in.KeyRateFactors = old.KeyRateFactors
				}
				if in.EndpointPriceRates == nil && old != nil {
					in.EndpointPriceRates = old.EndpointPriceRates
				}
				if keepWins && old != nil {
					in.RateWindows = old.RateWindows
				}
				// how long its keys rest out of quota is set in
				// providers.json or with `magpie provider quota-rest`,
				// which the form doesn't show: kept as it was (#1772)
				if in.QuotaRest == 0 && old != nil {
					in.QuotaRest = old.QuotaRest
				}
				// and the time of day they are back, set with `magpie
				// provider quota-rest <id> until 08:00` (#2008)
				if in.QuotaResetAt == "" && old != nil {
					in.QuotaResetAt = old.QuotaResetAt
				}
				// and the most they sit out while they keep failing, set
				// with `magpie provider rest-cap` (#2008)
				if in.RestCap == 0 && old != nil {
					in.RestCap = old.RestCap
				}
				// and Codex's requests as sent, set with `magpie provider
				// set <id> codex=as-sent` (#1758)
				if !in.CodexAsSent && old != nil {
					in.CodexAsSent = old.CodexAsSent
				}
				// and Antigravity's prompt as written, set with `magpie
				// provider set antigravity prompt=as-written`
				if !in.PromptAsWritten && old != nil {
					in.PromptAsWritten = old.PromptAsWritten
				}
				// and that magpie filled the Gemini URL in once, which the
				// form doesn't send: a URL cleared in it stays cleared
				if !in.GeminiFilled && old != nil {
					in.GeminiFilled = old.GeminiFilled
				}
				// and additional_tools taken, set with `magpie provider
				// set <id> additional-tools=on` (#2660)
				if !in.AdditionalTools && old != nil {
					in.AdditionalTools = old.AdditionalTools
				}
				if !in.AdditionalToolsOff && old != nil {
					in.AdditionalToolsOff = old.AdditionalToolsOff
				}
				// and how long a request to it alone is kept while it is
				// busy, set with `magpie provider set <id> patience=`
				if in.Patience == 0 && old != nil {
					in.Patience = old.Patience
				}
				// each account's own proxy likewise: {} clears them
				if in.AccountProxies == nil && old != nil {
					in.AccountProxies = old.AccountProxies
				}
				// each account's own models are set on their own, with
				// accountmodels
				if old != nil {
					in.AccountModels, in.AccountModelsAll, in.AccountModelsSeen = old.AccountModels, old.AccountModelsAll, old.AccountModelsSeen
					in.AccountAdded = old.AccountAdded
				}
				// and their usage caps, with accountcap and windowcap, their
				// limits on requests at once, with accountconcurrency, and
				// their weights, with accountweight
				if old != nil {
					in.AccountCaps, in.AccountWindowCaps, in.AccountWindowAmounts = old.AccountCaps, old.AccountWindowCaps, old.AccountWindowAmounts
					in.AccountWindowPaces, in.AccountCapModels = old.AccountWindowPaces, old.AccountCapModels
					in.AccountCapsPermille, in.AccountWindowCapsPermille = old.AccountCapsPermille, old.AccountWindowCapsPermille
					in.AccountConcurrency = old.AccountConcurrency
					in.AccountWeights, in.AccountWeightTenths = old.AccountWeights, old.AccountWeightTenths
					in.AccountNames = old.AccountNames     // with accountname
					in.AgentAccounts = old.AgentAccounts   // with agentaccount
					in.OnlyAgents = old.OnlyAgents         // with onlyagents
					in.KeySpendCaps = old.KeySpendCaps     // with keyspendcap
					in.Budgets = old.Budgets               // with budget
					in.KeyOwnBalances = old.KeyOwnBalances // with keyownbalance
					in.KeyBalanceAuth = old.KeyBalanceAuth // with keys/balance
					in.KeyAccessKeys = old.KeyAccessKeys   // with keys/accesskey
				}
				// the image models unticked in its editor likewise: []
				// shows them all (321sssrt on X)
				if in.HiddenDrawers == nil && old != nil {
					in.HiddenDrawers = old.HiddenDrawers
				}
				if in.HiddenVideomakers == nil && old != nil {
					in.HiddenVideomakers = old.HiddenVideomakers
				}
				if in.HiddenAPIModels == nil && old != nil {
					in.HiddenAPIModels = old.HiddenAPIModels
				}
				// and the Decisions models added by hand, which an editor
				// without the Decisions row leaves out: [] clears them
				if in.DecisionIDs == nil && old != nil {
					in.DecisionIDs = old.DecisionIDs
				}
				// a Zhipu key's team likewise: {} clears it
				if in.ZhipuTeam == nil && old != nil {
					in.ZhipuTeam = old.ZhipuTeam
				}
				// and its extra body fields: {} clears them
				if in.ExtraBody == nil && old != nil {
					in.ExtraBody = old.ExtraBody
				}
				// and the reply headers passed on: [] clears them
				if in.ReplyHeaders == nil && old != nil {
					in.ReplyHeaders = old.ReplyHeaders
				}
				if in.PassHeaders == nil && old != nil {
					in.PassHeaders = old.PassHeaders
				}
				// Select none likewise, while nothing is picked (#1818)
				if req.NoModels == nil && old != nil {
					in.NoModels = old.NoModels
				}
				// and Best in family (normalize drops it under a pick)
				if req.BestInFamily == nil && old != nil {
					in.BestInFamily = old.BestInFamily
				}
				// and Free only
				if req.FreeOnly == nil && old != nil {
					in.FreeOnly = old.FreeOnly
				}
				// and the patterns its models are picked by: [] clears
				// them, so a save from an editor that sends none keeps them
				if in.Match == nil && old != nil {
					in.Match = old.Match
				}
				// and the list turned off
				if req.ListOff == nil && old != nil {
					in.ListOff = old.ListOff
				}
				// a Volcengine access key likewise: its ID kept when left
				// out or sent blank (an editor opened before the key was
				// given sends ""), its Secret when sent blank, unless the
				// form dropped it (#1821)
				if in.AccessKeyID == "" && old != nil && !req.ClearAccessKey {
					in.AccessKeyID = old.AccessKeyID
				}
				if in.SecretAccessKey == "" && old != nil && !req.ClearAccessKey {
					in.SecretAccessKey = old.SecretAccessKey
				}
				// an AWS access key's session token likewise, while the
				// key is the one it was given with: another key's would
				// only get its requests refused (#7687)
				if in.SessionToken == "" && old != nil && !req.ClearAccessKey && !req.ClearSessionToken && in.AccessKeyID == old.AccessKeyID {
					in.SessionToken = old.SessionToken
				}
				// and a Vertex AI provider's project and credentials
				if in.Vertex == nil && old != nil {
					in.Vertex = old.Vertex
				}
				if in.Key == "" && old != nil {
					in.Key = old.Key
				}
				if in.BalanceToken == "" && old != nil && !req.ClearBalanceToken {
					in.BalanceToken = old.BalanceToken
				}
				if old != nil {
					// the other keys are kept apart, in the Accounts list
					in.Keys = old.Keys
					// the editor's picks, or as they were
					if req.Routing == nil {
						in.Routing = old.Routing
					}
					if req.Affinity == nil {
						in.Affinity = old.Affinity
					}
					if req.Sink == nil {
						in.Sink = old.Sink
					}
					if req.NativeCompaction == nil {
						in.NativeCompaction = old.NativeCompaction && (old.Account != nil && old.CarriesCompaction() || in.CarriesCompaction())
					}
					if req.PassUserAgent == nil {
						in.MagpieUserAgent = old.MagpieUserAgent
					}
					if req.AuthHeader == nil {
						in.AuthHeader = old.AuthHeader
					}
					// its list's schedule and rules are set on their own, from
					// the CLI (#2135)
					in.RefreshEvery, in.AutoInclude = old.RefreshEvery, old.AutoInclude
					in.KeepLogin = old.KeepLogin // set on its own, with keeplogin
					in.KeepLoginAs = old.KeepLoginAs
					in.SwitchOnly, in.RestartApp = old.SwitchOnly, old.RestartApp       // switchonly, restartapp
					in.AutoSwitch, in.AutoSwitchSet = old.AutoSwitch, old.AutoSwitchSet // autoswitch
					in.SwitchNext = old.SwitchNext                                      // switchnext
					in.PiAutoSwitch, in.PiPool = old.PiAutoSwitch, old.PiPool           // piautoswitch, pipool
					in.CodexContinue = old.CodexContinue                                // codexcontinue
					in.Isolated = old.Isolated                                          // isolated
					in.KeepSelf = old.KeepSelf                                          // keepself
					in.ThisDevice, in.SyncLocal = old.ThisDevice, old.SyncLocal         // thisdevice
					in.CapStop, in.CapCareful = old.CapStop, old.CapCareful             // capstop, capcareful
					in.UseFirst = old.UseFirst                                          // usefirst
					in.NoStandIn = old.NoStandIn                                        // standin
					in.Off, in.OffUntil = old.Off, old.OffUntil                         // and this with off and on
					if in.Contexts == nil {
						in.Contexts = old.Contexts // a save that doesn't say
					}
					if in.MaxImages == nil {
						in.MaxImages = old.MaxImages // likewise
					}
					if in.Key == old.Key {
						in.KeyName, in.KeyProtocol, in.KeyWeight, in.KeyWeightTenths, in.KeyPlan = old.KeyName, old.KeyProtocol, old.KeyWeight, old.KeyWeightTenths, old.KeyPlan
					}
					// what the editor doesn't show, set from the CLI or the
					// TUI, is kept: its tag, website and key page, and on a
					// preset's provider its Balance and Models URLs too,
					// which only a custom one's editor has fields for
					in.Family = cmp.Or(in.Family, old.Family)
					in.Website = cmp.Or(in.Website, old.Website)
					in.KeysURL = cmp.Or(in.KeysURL, old.KeysURL)
					if provider.Preset(in.Preset) != nil {
						if !req.PresetBalance || !provider.TakesBalanceQuery(*old) {
							in.BalanceURL = cmp.Or(in.BalanceURL, old.BalanceURL)
							in.BalancePath = cmp.Or(in.BalancePath, old.BalancePath)
							in.BalanceMethod = cmp.Or(in.BalanceMethod, old.BalanceMethod)
						}
						in.ModelsURL = cmp.Or(in.ModelsURL, old.ModelsURL)
					}
					if req.MediaURL == nil {
						in.MediaURL = old.MediaURL
					}
					if req.MediaAPI == nil {
						in.MediaAPI = old.MediaAPI
					}
					if req.QuotaGroups == nil {
						in.QuotaGroups = old.QuotaGroups
					}
				}
				// the Base URL's API, as picked in the editor; a save that
				// doesn't say keeps it
				if in.BaseAPI == "" && old != nil {
					in.BaseAPI = old.BaseAPI
				}
				// a save that doesn't say keeps the icon, and where it came from
				if in.Icon == "" && old != nil && in.Preset == "" {
					in.Icon, in.IconFrom = old.Icon, old.IconFrom
				}
				// native compaction only where the wire carries it: a
				// signed-in account is told by the one saved
				if in.NativeCompaction && !in.CarriesCompaction() && (old == nil || old.Account == nil || !old.CarriesCompaction()) {
					fail(rw, fmt.Errorf("%s can't carry Codex's native compaction: a Responses provider or account must support compaction, and plugins must declare it", cmp.Or(in.Name, in.ID)))
					return
				}
				// the editor's picks are made from the list it shows: a
				// model listed since, served beside the picks and unticked
				// there, stays out (provider.SavePicks)
				if err := provider.SavePicks(in); err != nil {
					fail(rw, err)
					return
				}
				if rename {
					if _, err := agent.RenameProvider(in.ID, to); err != nil {
						fail(rw, err)
						return
					}
					in.ID = to
				}
			}
			// the models ticked here that weren't before are ticked for the
			// agents shown only their picks that take a provider's in
			// (eiyuuzaki2333 on X), so a model isn't ticked twice; before
			// the list is fetched, so a model its vendor adds stays out
			if p, err := provider.Find(in.ID); err == nil {
				if _, err := provider.JoinPicks(*p, old); err != nil {
					fail(rw, err)
					return
				}
			}
			if len(moreKeys) > 0 {
				// those it has already are passed over, not an error
				if added, had, err := provider.AddKeys(in.ID, moreKeys, in.KeyProtocol); err != nil && !(added == 0 && had > 0) {
					fail(rw, err)
					return
				}
			}
			if len(req.ModelPrefs) > 0 {
				if err := provider.SetModelPrefs(in.ID, req.ModelPrefs); err != nil {
					fail(rw, err)
					return
				}
			}
			// a Remote magpie's router given a server or taken out, before
			// its list below asks it
			askHub := false
			if req.LibraryMCP != nil {
				if p, err := provider.Find(in.ID); err == nil && p.IsRemoteMagpie() && library.RemoteMCPOn()[in.ID] != *req.LibraryMCP {
					if _, err := library.SetRemoteMCP(in.ID, *req.LibraryMCP); err != nil {
						fail(rw, err)
						return
					}
					askHub = *req.LibraryMCP
				}
			}
			if req.ConnectAgents != nil {
				if p, err := provider.Find(in.ID); err == nil && p.IsRemoteMagpie() && agent.ConnectsAgents()[in.ID] != *req.ConnectAgents {
					agent.SetConnectAgents(in.ID, *req.ConnectAgents)
					if *req.ConnectAgents {
						go agent.FollowRemotePicks(context.Background())
					}
				}
			}
			if req.ReportAgents != nil {
				if p, err := provider.Find(in.ID); err == nil && p.IsRemoteMagpie() && agent.ReportsAgents()[in.ID] != *req.ReportAgents {
					agent.SetReportAgents(in.ID, *req.ReportAgents)
					if *req.ReportAgents {
						go agent.FollowRemotePicks(context.Background())
					}
				}
			}
			if req.LibraryShared != nil {
				if p, err := provider.Find(in.ID); err == nil && p.IsRemoteMagpie() && library.BorrowedOn()[in.ID] != *req.LibraryShared {
					if _, err := library.SetBorrow(in.ID, *req.LibraryShared); err != nil {
						fail(rw, err)
						return
					}
					if *req.LibraryShared {
						go remoteLibraryRead(in.ID)
					}
				}
			}
			provider.ForgetBalances()
			if old == nil || old.AccessKeyID != in.AccessKeyID || old.SecretAccessKey != in.SecretAccessKey {
				// the plan's windows are read afresh with the new access key
				provider.ForgetPlanQuotas()
			}
			// a new key means a new vendor list is worth a try; keep it short
			// (not for one switched off, which is asked nothing)
			if p, err := provider.Find(in.ID); err == nil && p.Ready() && !p.Off {
				ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
				// and each key it didn't have before is given the models
				// its own list has, in the one round of the two where the
				// list is fetched (FetchNewKeys)
				had := map[string]map[string]bool{in.ID: {}}
				if old != nil {
					for _, k := range old.KeyList() {
						had[in.ID][k.ID] = true
					}
				}
				if old == nil || old.Key != p.Key {
					if _, err := p.FetchNewKeys(ctx, had); err != nil {
						// a Remote magpie this computer couldn't connect
						// to is saved all the same, and the page says
						// what to check on its computer (remote_reach.go;
						// EKvan on Discord)
						unreached = provider.RemoteReachOf(*p, err)
						// a key its vendor's other place keeps (Sidrune AI's
						// China key at Global): the provider moves there
						if q, at := provider.MoveToKeyPlace(ctx, *p, err); at != "" {
							placed = at
							q.FetchNewKeys(ctx, had)
						}
					}
				} else {
					if askHub {
						provider.AskRemoteHub(ctx, in.ID)
					}
					if old.Contexts["*"] != p.Contexts["*"] && p.ListHoldsWindow() {
						// a window set for all its models over a list
						// that gives one of them less may be over a list
						// older than the vendor's word: asked again now,
						// so the page and the agents have the window on
						// this save (list_holds_window.go; qzcn2 on X)
						p.FetchNewKeys(ctx, had)
					} else {
						provider.PrefillNewKeys(ctx, had, in.ID)
					}
				}
				cancel()
				// a Remote magpie just added with a key that may use all
				// of it, the user's own hub: its MCP servers, skills and
				// prompts come with it, unless a switch was set by hand
				// (starballl on X). After its list, which tells a magpie
				// that is this one.
				if req.New && p.IsRemoteMagpie() && (req.LibraryMCP == nil || req.LibraryShared == nil) {
					ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
					if _, shared := library.AddedRemote(ctx, in.ID, req.LibraryMCP == nil, req.LibraryShared == nil); shared {
						go remoteLibraryRead(in.ID)
					}
					cancel()
				}
			}
			// after the list is fetched: a limit has to name a model it has
			if req.Outputs != nil {
				if err := provider.SetModelOutputs(in.ID, req.Outputs); err != nil {
					fail(rw, err)
					return
				}
			}
			if req.Compacts != nil {
				if err := provider.SetModelCompacts(in.ID, req.Compacts); err != nil {
					fail(rw, err)
					return
				}
			}
		case "key":
			// the saved key, for the editor's Show button; it never
			// leaves this machine (the panel is served on loopback).
			// With Account, the key of that id: each of several keys'
			// rows copies its own (#1480). With AllKeys, every one of
			// them, one a line, as Paste several takes them in another
			// magpie (@emilochen on X); never logged.
			if req.AllKeys {
				keys, err := provider.AllKeys(in.ID)
				if err != nil {
					fail(rw, err)
					return
				}
				writeJSON(rw, map[string]any{"key": strings.Join(keys, "\n"), "count": len(keys)})
				return
			}
			if req.Account != "" {
				k, err := provider.KeyOf(in.ID, req.Account)
				if err != nil {
					fail(rw, err)
					return
				}
				writeJSON(rw, map[string]string{"key": k})
				return
			}
			p, err := provider.Find(in.ID)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, map[string]string{"key": p.Key})
			return
		case "name":
			// the agents' own model lists follow, through catalog.Changed
			if err := provider.SetModelName(in.ID+"/"+req.Model, req.ModelName); err != nil {
				fail(rw, err)
				return
			}
		case "efforts":
			if err := provider.SetModelEfforts(in.ID+"/"+req.Model, req.Efforts); err != nil {
				fail(rw, err)
				return
			}
		case "images":
			if err := provider.SetModelImage(in.ID+"/"+req.Model, req.Images); err != nil {
				fail(rw, err)
				return
			}
		case "arrange":
			// Promoting the first row is the same account switch as Make first:
			// keep the agents' catalogs in sync with the new primary sign-in.
			var err error
			moved, err = agent.Reseat(func() error {
				if err := provider.SetAccountOrder(in.ID, req.AccountOrder); err != nil || !req.First {
					return err
				}
				_, err := provider.MadeFirst(in.ID)
				return err
			})
			if err != nil {
				fail(rw, err)
				return
			}
			agent.SyncCatalogSoon()
		case "accountmodels":
			if err := provider.SetAccountModels(in.ID, req.Account, req.Allow, req.Offered...); err != nil {
				fail(rw, err)
				return
			}
		case "accountadded":
			// the model ids the account or key serves beyond the
			// provider's list, in Allow; none takes them off
			if err := provider.SetAccountAdded(in.ID, req.Account, req.Allow); err != nil {
				fail(rw, err)
				return
			}
		case "agentaccount":
			// the account or key Agent uses alone, "" for every one
			if err := provider.SetAgentAccount(in.ID, usage.AgentOf(req.Agent), req.Account); err != nil {
				fail(rw, err)
				return
			}
		case "onlyagents":
			// the agents that alone may use it, none for every one
			if err := provider.SetOnlyAgents(in.ID, req.Agents); err != nil {
				fail(rw, err)
				return
			}
		case "keylisted":
			// the models the key Account's own fetched list has, for the
			// key picker's Select all available; nothing saved
			ms := provider.KeyListed(in.ID, req.Account)
			writeJSON(rw, map[string]any{"models": ms, "known": ms != nil})
			return
		case "accountcap":
			if req.CapModels != nil {
				if err := provider.SetAccountCapModels(in.ID, req.Account, *req.CapModels); err != nil {
					fail(rw, err)
					return
				}
			}
			if req.Cap != nil || req.CapModels == nil {
				if err := provider.SetAccountCap(in.ID, req.Account, capAsked(req.Cap)); err != nil {
					fail(rw, err)
					return
				}
			}
		case "accountname":
			if err := provider.SetAccountName(in.ID, req.Account, req.Alias); err != nil {
				fail(rw, err)
				return
			}
		case "windowcap":
			if len(req.Windows) == 0 {
				req.Windows = []string{req.Window}
			}
			set := func() error { return provider.SetWindowCaps(in.ID, req.Account, req.Windows, capAsked(req.Cap)) }
			if req.Amount != nil {
				// a fixed amount of the window's unit, 0 to lift it
				set = func() error { return provider.SetWindowAmount(in.ID, req.Account, req.Windows, *req.Amount) }
			}
			if req.Pace != nil {
				set = func() error { return provider.SetWindowPaces(in.ID, req.Account, req.Windows, *req.Pace) }
			}
			if err := set(); err != nil {
				fail(rw, err)
				return
			}
		case "accountconcurrency":
			if err := provider.SetAccountConcurrency(in.ID, req.Account, req.Limit); err != nil {
				fail(rw, err)
				return
			}
		case "keyspendcap":
			var c *provider.SpendCap
			if req.Spend != nil && (req.Spend.USD > 0 || req.Spend.CNY != nil) {
				c = &provider.SpendCap{USD: req.Spend.USD, CNY: req.Spend.CNY, Period: req.Spend.Period, Monthly: req.Spend.Monthly}
			}
			if err := provider.SetKeySpendCap(in.ID, req.Account, c); err != nil {
				fail(rw, err)
				return
			}
		case "budget":
			var c *provider.SpendCap
			// a spend given is a budget, checked: none (null) takes it
			// off, an amount of 0 or below is refused, never taken for off
			if req.Spend != nil {
				c = &provider.SpendCap{USD: req.Spend.USD, CNY: req.Spend.CNY, Tokens: req.Spend.Tokens, CacheReads: req.Spend.CacheReads}
			}
			set := provider.SetBudget
			if req.Tokens || c != nil && (c.Tokens != 0 || c.CacheReads) {
				set = provider.SetTokenBudget
			}
			if err := set(in.ID, req.Period, c); err != nil {
				fail(rw, err)
				return
			}
		case "keyownbalance":
			var b *provider.OwnBalance
			switch {
			case req.Balance == nil:
			case req.Currency == "cny":
				b = &provider.OwnBalance{CNY: req.Balance}
			case req.Currency == "" || req.Currency == "usd":
				b = &provider.OwnBalance{USD: *req.Balance}
			default:
				fail(rw, fmt.Errorf("a balance is in usd or cny, not %q", req.Currency))
				return
			}
			if err := provider.SetKeyOwnBalance(in.ID, req.Account, b); err != nil {
				fail(rw, err)
				return
			}
		case "keybalancerefill":
			if err := provider.SetKeyBalanceRefill(in.ID, req.Account, req.Refill); err != nil {
				fail(rw, err)
				return
			}
		case "keyexpiring":
			var err error
			switch {
			case req.Expiring == nil:
				err = provider.ClearKeyExpiring(in.ID, req.Account)
			case req.Remove:
				err = provider.RemoveKeyExpiring(in.ID, req.Account, *req.Expiring)
			default:
				err = provider.AddKeyExpiring(in.ID, req.Account, *req.Expiring)
			}
			if err != nil {
				fail(rw, err)
				return
			}
		case "accountweight":
			if err := provider.SetAccountWeight(in.ID, req.Account, req.Weight); err != nil {
				fail(rw, err)
				return
			}
		case "route":
			if err := provider.SetRouting(in.ID, in.Routing); err != nil {
				fail(rw, err)
				return
			}
		case "off", "on":
			// switched off, it stays with its keys, but agents are given
			// none of its models; the files they keep them in follow,
			// through catalog.Changed, and the agents on one of its models
			// are moved to another
			var err error
			if moved, err = agent.Reseat(func() error {
				if r.PathValue("action") == "off" && req.Hours > 0 {
					return provider.SetOffFor(in.ID, time.Now().Add(time.Duration(req.Hours*float64(time.Hour))))
				}
				return provider.SetOff(in.ID, r.PathValue("action") == "off")
			}); err != nil {
				fail(rw, err)
				return
			}
			provider.ForgetBalances()
		case "keeplogin":
			// Codex or Claude Code stays signed in to the first account, or
			// to one of the user's choosing (keepLoginAs), which signs it in
			// to that one now, and back to the first when let go (#524)
			var err error
			moved, err = agent.Reseat(func() error {
				if in.KeepLogin && in.KeepLoginAs != "" {
					return provider.SetKeepLoginAs(in.ID, in.KeepLoginAs)
				}
				return provider.SetKeepLogin(in.ID, in.KeepLogin)
			})
			if err != nil {
				fail(rw, err)
				return
			}
			agent.SyncCatalogSoon()
		case "switchonly":
			// magpie only switches Codex's own sign-in, its requests going
			// straight to OpenAI, or routes them for failover again
			// (#1907); the agent's config follows at once
			if err := provider.SetSwitchOnly(in.ID, in.SwitchOnly); err != nil {
				fail(rw, err)
				return
			}
			agent.SyncCatalogSoon()
		case "isolated":
			// Claude's accounts kept apart from Claude Code's own sign-in,
			// each in a directory of magpie's, or read and switched again
			// (#9811)
			if err := provider.SetClaudeIsolated(in.ID, in.Isolated); err != nil {
				fail(rw, err)
				return
			}
			agent.SyncCatalogSoon()
		case "restartapp":
			// the Codex app's app-server restarted for an account change
			// magpie makes by itself, or left be (atom0964 on Discord)
			if err := provider.SetRestartApp(in.ID, in.RestartApp); err != nil {
				fail(rw, err)
				return
			}
		case "autoswitch":
			// Codex or Claude Code moved to the next account by itself, or
			// left to the manual pick (#8542); agy keeps its off-by-default
			// switch (#1908)
			if err := provider.SetAutoSwitch(in.ID, in.AutoSwitch); err != nil {
				fail(rw, err)
				return
			}
		case "switchnext":
			// which account that move goes to: the next in order, or the
			// one whose week resets soonest (nidhogg1024 on X)
			if err := provider.SetSwitchNext(in.ID, in.SwitchNext); err != nil {
				fail(rw, err)
				return
			}
		case "piautoswitch":
			// Pi's own ChatGPT login rotated automatically when spent
			// (ErEbus on Discord)
			if err := provider.SetPiAutoSwitch(in.ID, in.PiAutoSwitch); err != nil {
				fail(rw, err)
				return
			}
		case "codexcontinue":
			// a Codex task the used-up account stopped gone on with after
			// the switch, or not (AAAblwzw on X)
			if err := provider.SetCodexContinue(in.ID, in.CodexContinue); err != nil {
				fail(rw, err)
				return
			}
		case "pipool":
			// optional candidate ChatGPT account pool for Pi automatic rotation
			if err := provider.SetPiPool(in.ID, in.PiPool); err != nil {
				fail(rw, err)
				return
			}

		case "keepself":
			// a Remote magpie that is this magpie, used anyway or left out
			// (hanslin1666 on Discord)
			if err := provider.SetKeepSelf(in.ID, in.KeepSelf); err != nil {
				fail(rw, err)
				return
			}
		case "thisdevice":
			// kept on this computer: sync neither sends the provider out nor
			// lets another computer's copy replace or remove it (treydtw on X)
			if err := provider.SetThisDevice(in.ID, in.ThisDevice); err != nil {
				fail(rw, err)
				return
			}
		case "capstop":
			// a request ends at the accounts' caps, 429, or goes on to the
			// fallbacks (plugins#349)
			if err := provider.SetCapStop(in.ID, in.CapStop); err != nil {
				fail(rw, err)
				return
			}
		case "capcareful":
			// usage read again near a cap, an account held while it can't
			// be (plugins#349)
			if err := provider.SetCapCareful(in.ID, in.CapCareful); err != nil {
				fail(rw, err)
				return
			}
		case "affinity":
			if err := provider.SetAffinity(in.ID, in.Affinity); err != nil {
				fail(rw, err)
				return
			}
		case "sink":
			if err := provider.SetSink(in.ID, in.Sink); err != nil {
				fail(rw, err)
				return
			}
		case "usefirst":
			// ahead of the other providers where Smart weighs them
			// together (hzh_1119 on Discord)
			if err := provider.SetUseFirst(in.ID, in.UseFirst); err != nil {
				fail(rw, err)
				return
			}
		case "standin":
			// never a fallback for another model's request, so a local
			// model's request can't reach a vendor that bans for it
			// (sonnnnnnnnnnnna on X), or one again
			if err := provider.SetNoStandIn(in.ID, in.NoStandIn); err != nil {
				fail(rw, err)
				return
			}
		case "delete":
			var err error
			if moved, err = agent.Reseat(func() error { return provider.Delete(in.ID) }); err != nil {
				fail(rw, err)
				return
			}
		case "teststop":
			if stop, ok := testRuns.LoadAndDelete(req.Run); ok && req.Run != "" {
				stop.(context.CancelFunc)()
			}
			rw.WriteHeader(http.StatusNoContent)
			return
		case "test":
			var p *provider.Provider
			if req.New {
				// the Add form's provider before its Save (star_flow_ai
				// on X: a model could be tested only once saved and the
				// form opened again): asked, never written
				q, err := unsavedProvider(in, req.CopyOf)
				if err != nil {
					fail(rw, err)
					return
				}
				q = withCerts(typed(q, in, req.Decisions, req.Proxy, req.InsecureTLS, req.HTTP1), &q, req.ClientCert, req.ClientKey, req.ServerCA, req.ServerPin, req.Resolve, req.Addresses)
				p, req.Typed = &q, false
			} else {
				var err error
				if p, err = provider.Find(in.ID); err != nil {
					fail(rw, err)
					return
				}
			}
			// the account or key the test is pinned to (provider.TestOn;
			// tmr11235 on X: "Test on account…" was posted but never read)
			ctx := provider.TestOn(r.Context(), req.Account)
			if req.Run != "" {
				var stop context.CancelFunc
				ctx, stop = context.WithCancel(ctx)
				defer stop()
				testRuns.Store(req.Run, stop)
				defer testRuns.Delete(req.Run)
			}
			saved := *p
			if req.Typed {
				q := withCerts(typed(*p, in, req.Decisions, req.Proxy, req.InsecureTLS, req.HTTP1), p, req.ClientCert, req.ClientKey, req.ServerCA, req.ServerPin, req.Resolve, req.Addresses)
				p = &q
			}
			// Staged per-model API picks (right-click Asked on or Model settings)
			// apply to unsaved tests without writing settings (Anotiaww on X).
			if (req.Typed || req.New) && len(req.ModelPrefs) > 0 {
				var apis map[string]provider.Protocol
				for id, pref := range req.ModelPrefs {
					if pref.API != nil {
						if apis == nil {
							apis = make(map[string]provider.Protocol, len(req.ModelPrefs))
						}
						apis[id] = provider.Protocol(strings.ToLower(strings.TrimSpace(*pref.API)))
					}
				}
				if len(apis) > 0 {
					q := p.WithModelAPIs(apis)
					p = &q
				}
			}
			if len(req.Test) > 0 {
				// an image model's test draws a picture, which takes longer;
				// every key's, a minute more a key, ten at most
				wait, every := 3*time.Minute, req.Every && req.Account == ""
				if every {
					wait = min(10*time.Minute, wait+time.Duration(len(p.KeysOn()))*time.Minute)
				}
				ctx, cancel := context.WithTimeout(provider.TestAs(ctx, req.As), wait)
				defer cancel()
				if every {
					if ks := p.TestEveryKey(ctx, req.Test); ks != nil {
						if !req.New {
							for _, k := range ks {
								liftAnswered(saved, *p, k.ID, k.Results)
							}
						}
						writeJSON(rw, map[string]any{"keys": ks})
						return
					}
				}
				rs := p.TestModels(ctx, req.Test)
				if !req.New {
					// a model that answered on a key resting or noted for a
					// limit is let go as a routed answer lets it go
					// (sidifensen1 on Discord: the 429 line stayed after a
					// test that answered)
					liftAnswered(saved, *p, req.Account, rs)
				}
				writeJSON(rw, map[string]any{"results": rs})
				return
			}
			ctx, cancel := context.WithTimeout(provider.TestAs(ctx, req.As), 25*time.Second)
			defer cancel()
			if req.New {
				// no saved row to draw again
				writeJSON(rw, map[string]any{"results": p.Test(ctx)})
				return
			}
			rs := p.Test(ctx)
			liftAnswered(saved, *p, req.Account, rs)
			writeJSON(rw, struct {
				Results  []provider.Result `json:"results"`
				Provider providerJSON      `json:"provider"`
			}{rs, providerInfo(saved, agentUses(agent.Detected(), provider.GroupFinder()))})
			return
		case "detect":
			// which APIs answer at the URL typed (Model, or one from the
			// list for each), the form as it stands: a new provider's,
			// or a saved one's with its key when none is typed — a copy
			// not saved yet with the key of the one it copies (CopyOf),
			// as its Add takes it. Nothing is written: the provider is
			// only asked, never kept, listed or routed to (#1545).
			var p provider.Provider
			from := in.ID
			if from == "" && req.New {
				from = req.CopyOf
			}
			if from != "" {
				saved, err := provider.Find(from)
				if err != nil {
					fail(rw, err)
					return
				}
				p = *saved
			}
			p = withCerts(typed(p, in, req.Decisions, req.Proxy, req.InsecureTLS, req.HTTP1), &p, req.ClientCert, req.ClientKey, req.ServerCA, req.ServerPin, req.Resolve, req.Addresses)
			if strings.TrimSpace(req.Base) != "" {
				// an API whose URL the form sent blank (the one the Base
				// URL is typed for, which the editor leaves out) is asked
				// at the URL typed, as a new provider's is: a saved one's
				// URL for it is what the form is changing. Kept, it was
				// asked whatever was typed (@roeaeor on X: every Detect
				// asked the saved …/v1/responses)
				for _, f := range []struct {
					to *string
					v  string
				}{{&p.Chat, in.Chat}, {&p.Responses, in.Responses}, {&p.Anthropic, in.Anthropic}, {&p.Gemini, in.Gemini}} {
					if strings.TrimSpace(f.v) == "" {
						*f.to = ""
					}
				}
			}
			if strings.TrimSpace(in.Decide) != "" {
				// a decision API is asked its smallest question, at
				// POST …/systemone (#647)
				ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
				defer cancel()
				writeJSON(rw, map[string]any{"results": []provider.Detection{p.DetectDecide(ctx, req.Model)}})
				return
			}
			if len(req.DetectModels) > 0 {
				// model by model, a few at a time (01huadalang: 应该能
				// 看出来选择的模型支持情况)
				ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
				defer cancel()
				each, sum, err := p.DetectModels(ctx, req.Base, req.DetectModels)
				if err != nil {
					fail(rw, err)
					return
				}
				writeJSON(rw, map[string]any{"results": sum, "models": each})
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
			defer cancel()
			got, err := p.Detect(ctx, req.Base, req.Model, req.Picked...)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, map[string]any{"results": got})
			return
		case "balance":
			// the editor's check of a balance as it stands in the form,
			// before a Save: the saved provider with the form's URL, field,
			// headers and token (a blank one keeping the saved)
			p, err := provider.Find(in.ID)
			if err != nil {
				fail(rw, err)
				return
			}
			q := *p
			q.BalanceURL, q.BalancePath = strings.TrimSpace(in.BalanceURL), strings.TrimSpace(in.BalancePath)
			q.BalanceMethod = in.BalanceMethod
			if req.NoBalanceProbe != nil {
				q.NoBalanceProbe = *req.NoBalanceProbe
			}
			if q.BalanceURL == "" {
				// no URL named: the check looks for one again, whatever was
				// found before (provider.ForgetBalanceProbe)
				provider.ForgetBalanceProbe(q)
			}
			if in.Headers != nil {
				q.Headers = in.Headers
			}
			if in.BalanceToken != "" {
				q.BalanceToken = in.BalanceToken
			} else if req.ClearBalanceToken {
				q.BalanceToken = ""
			}
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			if req.QuotaGroups != nil {
				q.QuotaGroups = provider.NormalQuotaGroups(*req.QuotaGroups)
			}
			amount, ok, groups, err := provider.BalanceWithGroups(ctx, q)
			out := map[string]any{"ok": ok, "amount": amount}
			if len(groups) > 0 {
				out["groups"] = groups
			}
			if err != nil {
				out["error"] = err.Error()
			}
			if u, field, looked := provider.BalanceFound(q); looked {
				// asked where relays tell a key its balance: where, or that
				// neither told it
				out["looked"], out["found"], out["foundField"] = true, u, field
				out["undetected"] = u == ""
			}
			writeJSON(rw, out)
			return
		case "unfetch":
			// the vendor's list, forgotten until the next Refresh
			if err := catalog.SaveLive(in.ID, "", nil); err != nil {
				fail(rw, err)
				return
			}
		case "libraryback":
			// what the user took out here of a Remote magpie's skills and
			// prompts, taken in again (library.BringBack, Blues on
			// Discord: the switch turned off and on was the only way)
			p, err := provider.Find(in.ID)
			if err != nil {
				fail(rw, err)
				return
			}
			if !p.IsRemoteMagpie() || !library.BorrowedOn()[p.ID] {
				fail(rw, errors.New("only a Remote magpie whose skills and prompts are used here brings them back"))
				return
			}
			n, err := library.BringBack(p.ID)
			if err != nil {
				fail(rw, err)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 2*provider.RemoteLibraryWait)
			defer cancel()
			if _, err := library.UseRemoteLibrary(ctx, p.ID); err != nil {
				fail(rw, err)
				return
			}
			skills, sets := library.TakenOut(p.ID)
			writeJSON(rw, map[string]any{"forgot": n, "takenOut": skills, "takenSets": sets})
			return
		case "pushlook", "pushupdate":
			// a Remote magpie's update pushed from here (KaCli on Discord,
			// provider.PushRemoteUpdate): pushlook is whether it is behind
			// and can take one, pushupdate the push
			p, err := provider.Find(in.ID)
			if err != nil {
				fail(rw, err)
				return
			}
			if p.Preset != provider.RemoteMagpiePreset {
				fail(rw, errors.New("only a Remote magpie takes an update pushed from here"))
				return
			}
			if r.PathValue("action") == "pushlook" {
				ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
				defer cancel()
				look, err := provider.RemotePushLook(ctx, *p, update.Latest)
				if err != nil {
					fail(rw, err)
					return
				}
				writeJSON(rw, look)
				return
			}
			// it goes on if the page goes away: the file is sent once
			out, err := provider.PushRemoteUpdate(context.WithoutCancel(r.Context()), *p, update.Latest)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, out)
			return
		case "peekcert":
			// the certificate the form's HTTPS address shows, taken
			// unchecked, for its editor to offer it to be trusted
			// (provider.ServerPin, Zhangzhangi on X)
			var p provider.Provider
			if pr, err := provider.FromPreset(in.Preset); err == nil {
				p = pr
			}
			if old, err := provider.Find(in.ID); err == nil && in.ID != "" {
				p = *old
			}
			p = withCerts(typed(p, in, req.Decisions, req.Proxy, req.InsecureTLS, req.HTTP1), &p, req.ClientCert, req.ClientKey, req.ServerCA, req.ServerPin, req.Resolve, req.Addresses)
			if req.MediaURL != nil {
				p.MediaURL = *req.MediaURL
			}
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			seen, err := p.PeekServerCert(ctx)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, seen)
			return
		case "list":
			// the vendor's list for the form as it stands, nothing saved:
			// the add form's Fetch models, picked from before the provider
			// is (#578: 添加供应商的时候，希望添加可以获取全模型的按钮)
			var p provider.Provider
			if pr, err := provider.FromPreset(in.Preset); err == nil {
				p = pr
			}
			if p.Name == "" {
				p.Name = cmp.Or(strings.TrimSpace(in.Name), "the vendor")
			}
			p = withCerts(typed(p, in, req.Decisions, req.Proxy, req.InsecureTLS, req.HTTP1), &p, req.ClientCert, req.ClientKey, req.ServerCA, req.ServerPin, req.Resolve, req.Addresses)
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			all, err := p.ListAll(ctx)
			if err != nil {
				fail(rw, err)
				return
			}
			type listed struct {
				ID   string `json:"id"`
				Name string `json:"name,omitempty"`
			}
			ms := catalog.Chat(all)
			out := make([]listed, 0, len(ms))
			for _, m := range ms {
				x := listed{ID: m.ID}
				if m.Name != m.ID {
					x.Name = m.Name
				}
				out = append(out, x)
			}
			// embedding and rerank models need no pick: they are served
			// on /v1/embeddings and /v1/rerank as listed (heatonz), and
			// the form lists them by kind, as a saved provider's editor
			// does (solider1394 on X: a count alone read as no models)
			var embed, rerank, transcribe, speech []string
			for _, m := range all {
				switch m.Serves {
				case catalog.ServesEmbedding:
					embed = append(embed, m.ID)
				case catalog.ServesRerank:
					rerank = append(rerank, m.ID)
				case catalog.ServesTranscription:
					transcribe = append(transcribe, m.ID)
				case catalog.ServesSpeech:
					speech = append(speech, m.ID)
				}
			}
			writeJSON(rw, map[string]any{"models": out, "embedIds": embed, "rerankIds": rerank, "transcribeIds": transcribe, "speechIds": speech, "apiModels": len(embed)+len(rerank)+len(transcribe)+len(speech) > 0})
			return
		case "models":
			p, err := provider.Find(in.ID)
			if err != nil {
				fail(rw, err)
				return
			}
			// as long as the plugins' host bounds one providers RPC itself
			// (30s, plugin.refreshDeadline): a plugin's Fetch models is one
			// listing of every provider, which may spend all of it (#4065)
			// the user's own refresh: a plugin that keeps its list asks
			// its vendor again (plugin.UserRefresh)
			ctx, cancel := context.WithTimeout(plugin.UserRefresh(r.Context()), 30*time.Second)
			defer cancel()
			// the plugin's options as the form has them, not as saved
			// (withtee on X: "Free models only" turned off, then Fetch
			// models, still listed the free models alone until a Save)
			ctx = plugin.WithTypedOptions(ctx, p.PluginProvider(), req.PluginOptions)
			ask := *p
			if req.Typed {
				ask = withCerts(typed(*p, in, req.Decisions, req.Proxy, req.InsecureTLS, req.HTTP1), p, req.ClientCert, req.ClientKey, req.ServerCA, req.ServerPin, req.Resolve, req.Addresses)
			}
			// Re-enabled before Save (#11022). Preview the list with the
			// saved key and typed endpoints. Refetch would update the live
			// catalog and could drop saved picks even if the user cancels.
			if req.Typed && p.ListsOff() && req.ListOff != nil && !*req.ListOff {
				ask.ListOff = false
				ms, err := ask.List(ctx)
				if err != nil {
					fail(rw, provider.WithRemoteReachHint(ask, err))
					return
				}
				preview := make([]modelJSON, 0, len(ms))
				for _, m := range ms {
					preview = append(preview, modelJSON{ID: m.ID, Name: m.Name})
				}
				writeJSON(rw, struct {
					Count   int         `json:"count"`
					Preview []modelJSON `json:"preview"`
				}{len(preview), preview})
				return
			}
			// the list before, for how the fetched one differs from it
			before, had := p.ListedIDs()
			ctx, keys := provider.CountKeysRead(ctx)
			ms, dropped, err := ask.Refetch(ctx)
			if err != nil {
				// a Remote magpie not connected to: what to check there
				fail(rw, provider.WithRemoteReachHint(ask, err))
				return
			}
			if keys.Unread > 0 {
				log.Printf("%s: %d of %d keys not read: %v", p.ID, keys.Unread, keys.Keys, keys.Err)
			}
			// the picks the vendor's list no longer has are gone from
			// the saved provider: the editor takes them out of its draft
			// too, or its Save wrote them back
			if q, err := provider.Find(p.ID); err == nil {
				p = q
			}
			if p.ListFollowed() {
				// and those set aside before it: another magpie's list
				// is followed in the background, so an editor opened
				// before still holds a pick that list dropped, and its
				// Save put it back (CryptoSarom on X); so is a plugin's,
				// whose listing after a sign-out sets aside the models
				// only the removed account listed, and any list fetched
				// on a schedule (provider.KeptListEvery)
				for _, m := range p.Delisted {
					if !slices.Contains(dropped, m) {
						dropped = append(dropped, m)
					}
				}
			}
			writeJSON(rw, struct {
				Count   int      `json:"count"`
				Dropped []string `json:"dropped,omitempty"`
				// Change is how the list differs from the one fetched
				// before it, none on a first fetch (chen on Discord)
				Change *provider.ListChange `json:"change,omitempty"`
				// Unread of Keys keys had no list read (#9997)
				Unread   int          `json:"unread,omitempty"`
				Keys     int          `json:"keys,omitempty"`
				Provider providerJSON `json:"provider"`
			}{fetchedCount(*p, len(ms)), dropped, p.ListChangeSince(before, had), keys.Unread, keys.Keys, providerInfo(*p, agentUses(agent.Detected(), provider.GroupFinder()))})
			return
		default:
			http.NotFound(rw, r)
			return
		}
		st := providersState()
		st.Moved = moved
		st.AgyMoved = agyMoved
		st.Placed = placed
		st.Unreached = unreached
		writeJSON(rw, st)
		// the tray panel's account switch draws the kept list: a change
		// made here is in it at once
		keepProviders(st)
	})
	// How much of its allowance each of an agent's accounts has used.
	mux.HandleFunc("GET /api/login/usage", func(rw http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		// and each account's daily check-in, for its row's Check in now,
		// and when each window began, for the time gone by on its meter
		// (fysly on X)
		agent := r.URL.Query().Get("agent")
		// those not in use may be read yet: the editor asks again, as the
		// Usage page does
		read, more := provider.LoginUsageParts(ctx, agent)
		if more {
			rw.Header().Set("X-Magpie-Reading", "1")
		}
		// each named as the user named its account, as the Usage page does
		writeJSON(rw, provider.NamedBy(provider.LoginCheckins(agent, provider.WithWindowStartsOf(provider.WithCapped(read), usage.Clock()))))
	})
	// Switching the account an agent is signed in to, among those magpie
	// remembers, and forgetting one.
	mux.HandleFunc("POST /api/login/{action}", func(rw http.ResponseWriter, r *http.Request) {
		if r.PathValue("action") == "forget-many" {
			forgetSelectedLogins(rw, r)
			return
		}
		var in struct {
			Agent, User string
			// Hours is how long an account turned off stays off, 0 for
			// until it is turned on again (infiniter on Discord)
			Hours float64
			// First: the switch is the user's Make first, which routes
			// a provider under Smart In order (provider.MadeFirst)
			First bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var change func() error
		// a pick of agy's account that what runs held back
		var agyPick *provider.AgyPick
		switch r.PathValue("action") {
		case "switch":
			change = func() error {
				pick, err := provider.SwitchLoginHow(in.Agent, in.User)
				agyPick = pick
				if err == nil && (pick == nil || !pick.Waiting) {
					provider.NoteReordered(in.Agent)
					if in.First {
						_, err = provider.MadeFirst(in.Agent)
					}
				}
				return err
			}
		case "forget":
			change = func() error { return provider.ForgetLogin(in.Agent, in.User) }
		case "on", "off":
			change = func() error {
				if r.PathValue("action") == "off" && in.Hours > 0 {
					return provider.SetLoginOffFor(in.Agent, in.User, time.Now().Add(time.Duration(in.Hours*float64(time.Hour))))
				}
				return provider.SetLoginOn(in.Agent, in.User, r.PathValue("action") == "on")
			}
		case "access-only", "renewed":
			// kept access token only, never renewed (EastonXvii on X), or
			// renewed by magpie again
			change = func() error {
				return provider.SetLoginAccessOnly(in.Agent, in.User, r.PathValue("action") == "access-only")
			}
		case "pi", "pi-off":
			// pi's own ChatGPT login signed in to this account, or out of
			// it (ErEbus on Discord)
			if in.Agent != "codex" {
				http.Error(rw, "only a ChatGPT account signs pi in", http.StatusBadRequest)
				return
			}
			change = func() error {
				return provider.SetPiLogin(in.User, r.PathValue("action") == "pi")
			}
		default:
			http.NotFound(rw, r)
			return
		}
		// the last account signed out or off takes the sign-in's models
		// away: the agents on them are moved to others
		moved, err := agent.Reseat(change)
		if err != nil {
			fail(rw, err)
			return
		}
		// an agent on its own models goes through magpie while more of
		// its accounts are on, and straight to its vendor again once not
		agent.SyncCatalogSoon()
		st := providersState()
		st.Moved = moved
		st.AgyPick = agyPick
		writeJSON(rw, st)
		st.AgyPick = nil  // this answer's alone
		keepProviders(st) // as a provider action's: the panel's switch draws it
	})
	// whether a Claude subscription's runs are Claude Code's interactive
	// mode or -p, and why -p, for the Claude Code provider page; read when
	// the page opens, not in /api/providers' polls
	mux.HandleFunc("GET /api/claude/mode", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, gateway.ClaudeModeNow())
	})
	// each hidden Claude Code's screen as it stands, for the Claude
	// editor's look at where a run is (#8075); asked while it is open
	mux.HandleFunc("GET /api/claude/screens", func(rw http.ResponseWriter, r *http.Request) {
		runs, err := claudeScreens(r.Context())
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, runs)
	})
	// Codex's background app-server, left on the account before a switch
	// or on the model list before a change (the Agents row's Restart):
	// restarting it (Codex 0.162's sessions on it reconnect, after a turn
	// running, for up to a minute; an older Codex's end), or letting it be.
	mux.HandleFunc("POST /api/codex/daemon/{action}", func(rw http.ResponseWriter, r *http.Request) {
		switch r.PathValue("action") {
		case "restart":
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
			defer cancel()
			if err := provider.RestartCodexDaemon(ctx); err != nil {
				fail(rw, err)
				return
			}
			agent.CodexDaemonRestarted()
		case "dismiss":
			provider.DismissCodexDaemon()
		case "dismiss-app":
			provider.DismissCodexApp()
		case "dismiss-projects":
			provider.DismissCodexAppProjects()
		case "restart-app":
			// the Codex app left on the account before: its app-server
			// restarted now, after the user said yes (nb5p_hQ on X)
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
			defer cancel()
			if err := agent.RestartSwitchedCodexApp(ctx); err != nil {
				fail(rw, err)
				return
			}
		default:
			http.NotFound(rw, r)
			return
		}
		writeProvidersJSON(rw, providersState())
	})
	// The Codex desktop app left on the model list before a change (the
	// Agents row's Restart): quit it and open it again.
	mux.HandleFunc("POST /api/codex/app/reopen", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Bundle string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		if err := agent.ReopenCodexApp(ctx, in.Bundle); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]bool{"ok": true})
	})
	// A provider's several keys: add one, put one in use, name or remove it.
	mux.HandleFunc("POST /api/keys/{action}", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID, Key, Name, Ref string
			Refs               []string
			Protocol           provider.Protocol
			Weight             float64
			Plan               string
			// a key's own account's balance query (action balance):
			// a blank token keeps the saved one, Clear drops both
			Token, User string
			Clear       bool
			// a key's own account's access key (action accesskey): a
			// blank Secret keeps the saved one for the same ID
			AccessKeyID, Secret string
			// Hours is how long a key turned off stays off, 0 for until
			// it is turned on again (infiniter on Discord), as login/off
			Hours float64
		}
		var added, had, removed int
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var err error
		var moved []agent.Move
		// the keys it had, so a key added, or removed, has what was kept
		// of it let go (keysChanged)
		var before map[string]bool
		switch r.PathValue("action") {
		case "add", "import", "remove", "remove-many":
			before = keyRefs(in.ID)
		}
		// the keys it had, so a key added is given its own models
		// (FetchNewKeys)
		var held map[string]map[string]bool
		if a := r.PathValue("action"); a == "add" || a == "import" {
			held = provider.KeysHeld(in.ID)
		}
		switch r.PathValue("action") {
		case "add":
			err = provider.AddKey(in.ID, in.Name, in.Key, in.Protocol)
		case "import":
			// many keys pasted at once, one a line or comma separated
			added, had, err = provider.AddKeys(in.ID, provider.SplitKeys(in.Key), in.Protocol)
		case "protocol":
			err = provider.SetKeyProtocol(in.ID, in.Ref, in.Protocol)
		case "weight":
			err = provider.SetKeyWeight(in.ID, in.Ref, in.Weight)
		case "plan":
			// the plan a key is for (KeyAccount.Plan): its endpoints and
			// its models are that plan's
			err = provider.SetKeyPlan(in.ID, in.Ref, in.Plan)
		case "use":
			err = provider.UseKey(in.ID, in.Ref)
		case "remove":
			// the last key gone, or off, takes the provider's models away
			moved, err = agent.Reseat(func() error { return provider.RemoveKey(in.ID, in.Ref) })
		case "remove-many":
			// the keys picked in a long list, or every dead one, at once
			moved, err = agent.Reseat(func() (err error) { removed, err = provider.RemoveKeys(in.ID, in.Refs); return err })
		case "rename":
			err = provider.RenameKey(in.ID, in.Ref, in.Name)
		case "replace":
			err = replaceKey(in.ID, in.Ref, in.Key)
		case "balance":
			// the access token and user id of the account the key is
			// of, where it isn't the provider's (key_balance_auth.go)
			err = provider.SetKeyBalanceAuth(in.ID, in.Ref, in.Token, in.User, in.Clear)
		case "accesskey":
			// the AccessKey ID and Secret of the account the key is of,
			// which its plan is read with where the provider's is another
			// account's (key_access_key.go)
			err = provider.SetKeyAccessKey(in.ID, in.Ref, in.AccessKeyID, in.Secret, in.Clear)
		case "on", "off":
			moved, err = agent.Reseat(func() error {
				if r.PathValue("action") == "off" && in.Hours > 0 {
					return provider.SetKeyOffFor(in.ID, in.Ref, time.Now().Add(time.Duration(in.Hours*float64(time.Hour))))
				}
				return provider.SetKeyOn(in.ID, in.Ref, r.PathValue("action") == "on")
			})
		default:
			http.NotFound(rw, r)
			return
		}
		keysChanged(in.ID, before)
		if err != nil {
			fail(rw, err)
			return
		}
		// a key that now takes requests has its models asked for: which
		// models a key sees is known only from its own list, and an off
		// key's isn't asked (#76), so until then a relay that hands out a
		// key per group would send the key nothing, or everything
		if a := r.PathValue("action"); a == "add" || a == "import" || a == "on" || a == "plan" {
			if p, err := provider.Find(in.ID); err == nil && p.Ready() && !p.Off && (len(p.KeysOn()) > 1 || a == "plan") {
				ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
				// and a key added is given the models its own list has, as
				// read then (Young on Discord)
				p.FetchNewKeys(ctx, held)
				cancel()
			}
		}
		st := providersState()
		st.Moved, st.Added, st.Had, st.Removed = moved, added, had, removed
		writeJSON(rw, st)
	})
	// Adding a subscription: magpie opens the vendor's sign-in in the
	// browser and the window follows it until the account is in.
	mux.HandleFunc("POST /api/signin", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent, Site string // Site: ZCode's "zai" or "bigmodel"
			// Proxy is the one picked to sign in through, kept as the
			// account's (#1663); none picked, the one its requests go through
			Proxy *string
			User  string // the account signed in to again
			// LinkOnly keeps this sign-in to its link: the page is not opened
			// here, to be copied to a browser on another computer
			LinkOnly bool
			// Away: the page is magpie web on another computer, which
			// opens the page itself (remotePage in app.js). Either way the
			// browser isn't this computer's: Claude's sign-in gives its
			// code page, which that computer can show (YaCo on Discord)
			Away bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		st, err := provider.StartSignInWith(in.Agent, provider.SignInOptions{Site: in.Site, Proxy: in.Proxy, User: in.User, Away: in.LinkOnly || in.Away})
		if err != nil {
			fail(rw, err)
			return
		}
		// one that installs a CLI first has no URL yet: the window opens it
		// once there is one
		writeJSON(rw, openSignIn(w, st, in.LinkOnly))
	})
	mux.HandleFunc("GET /api/signin/{id}", func(rw http.ResponseWriter, r *http.Request) {
		st, ok := provider.SignInStatus(r.PathValue("id"))
		if !ok {
			http.NotFound(rw, r)
			return
		}
		writeJSON(rw, st)
	})
	mux.HandleFunc("POST /api/signin/{id}/cancel", func(rw http.ResponseWriter, r *http.Request) {
		provider.CancelSignIn(r.PathValue("id"))
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/signin/{id}/callback", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ URL string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := provider.SubmitSignInCallback(r.PathValue("id"), in.URL); err != nil {
			fail(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	// A Claude account from a setup-token (`claude setup-token`), which
	// Claude Code takes in CLAUDE_CODE_OAUTH_TOKEN: nothing is asked of
	// Anthropic, and the token is never echoed back.
	mux.HandleFunc("POST /api/signin/claude-token", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Token string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		user, err := provider.AddClaudeSetupToken(in.Token)
		if err != nil {
			fail(rw, err)
			return
		}
		// the account's requests run through Claude Code, which no
		// sign-in downloaded for it (Alex on Discord, in Docker)
		fetchClaudeCode()
		writeJSON(rw, map[string]string{"user": user})
	})
	// Accounts brought in from another tool's export (Antigravity's, from
	// Antigravity Cockpit, Antigravity Manager, CLIProxyAPI; ChatGPT's and
	// Claude's from CLIProxyAPI or the agents' own files), each file's
	// text as it is; each checked with the vendor before it is kept.
	mux.HandleFunc("POST /api/signin/import", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent string
			Files []string
			// ChatGPT accounts kept with the file's access token only,
			// never renewed (EastonXvii on X)
			AccessOnly bool
			// for an outside tool that signed an account in again
			// (xjdata on X): the proxy this import's requests go through,
			// kept nowhere, and the one account it may update
			Proxy  *string
			Target *provider.ImportTarget
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		loginImport := in.Agent == "codex" || in.Agent == "claude"
		pluginImport := !loginImport && in.Agent != "factory" && provider.PluginImportable(in.Agent)
		if in.Target != nil && !loginImport {
			fail(rw, fmt.Errorf("a target is taken for ChatGPT and Claude accounts only, not %s", in.Agent))
			return
		}
		if in.Proxy != nil && !loginImport && !pluginImport {
			fail(rw, fmt.Errorf("a proxy is taken for ChatGPT and Claude accounts and plugin imports only, not %s", in.Agent))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		imp := provider.ImportGoogleAccounts
		if loginImport {
			// ChatGPT and Claude sign-ins: CLIProxyAPI's auth files, Codex
			// CLI's auth.json, Claude Code's .credentials.json
			imp = func(ctx context.Context, agent string, files []string) ([]provider.ImportedAccount, error) {
				return provider.ImportLoginsWith(ctx, agent, files, provider.ImportOptions{
					AccessOnly: in.AccessOnly && agent == "codex", Proxy: in.Proxy, Target: in.Target})
			}
		} else if in.Agent == "factory" {
			// Factory API keys (fk-…), as droid takes FACTORY_API_KEY (#506)
			imp = func(ctx context.Context, _ string, files []string) ([]provider.ImportedAccount, error) {
				return provider.ImportFactoryKeys(ctx, files)
			}
		} else if pluginImport {
			// a plugin's subscription whose plugin reads such files itself
			// (auth.import): WorkBuddy's sign-in file (marchen_cc on X)
			imp = func(ctx context.Context, agent string, files []string) ([]provider.ImportedAccount, error) {
				return provider.ImportPluginFilesWithProxy(ctx, agent, files, in.Proxy)
			}
		}
		// the address a sign-in's browser ended on, pasted here rather than
		// in the sign-in's Callback URL field, finishes that sign-in: it is
		// no account file, and never goes to the vendor as a token
		res, rest := provider.PastedSignIns(in.Files)
		if in.Target != nil {
			// a targeted import takes account files only
			res, rest = nil, in.Files
		}
		if len(rest) > 0 {
			more, err := imp(ctx, in.Agent, rest)
			if err != nil && len(res) == 0 {
				fail(rw, err)
				return
			}
			if err != nil {
				more = []provider.ImportedAccount{{Status: "failed", Error: err.Error()}}
			}
			res = append(res, more...)
		}
		if in.Agent == "claude" && slices.ContainsFunc(res, func(a provider.ImportedAccount) bool {
			return a.Status == "added" || a.Status == "updated" || a.Status == "exists"
		}) {
			// as for a setup-token: no sign-in downloaded Claude Code
			// for an account imported
			fetchClaudeCode()
		}
		agent.SyncCatalogSoon()
		writeJSON(rw, struct {
			Results   []provider.ImportedAccount `json:"results"`
			Providers providersJSON              `json:"providers"`
		}{res, providersState()})
	})
	// ChatGPT and Claude accounts taken out as a file Sub2API, CLIProxyAPI
	// or magpie imports (heyiwei5 and Rk1ngggg on X). The file holds live
	// sign-ins: it is written 0600 into Downloads, never sent to the page,
	// and its tokens are never logged.
	mux.HandleFunc("POST /api/signin/export", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent, Format string
			Users         []string
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		res, err := provider.ExportLogins(in.Agent, in.Format, in.Users)
		if err != nil {
			fail(rw, err)
			return
		}
		dir := downloads()
		stamp := time.Now().Format("2006-01-02")
		if in.Format == provider.ExportCLIProxy {
			// one file an account, in a folder of their own
			base := filepath.Join(dir, "magpie-cliproxyapi-"+in.Agent+"-"+stamp)
			dir = base
			for i := 2; ; i++ {
				if _, err := os.Stat(dir); err != nil {
					break
				}
				dir = fmt.Sprintf("%s-%d", base, i)
			}
		} else {
			res.Files[0].Name = "magpie-sub2api-" + in.Agent + "-" + stamp + ".json"
		}
		paths, err := provider.WriteExport(res, dir)
		if err != nil {
			fail(rw, err)
			return
		}
		shown := dir
		if len(paths) == 1 {
			shown = paths[0]
		}
		_ = w.OpenFolder(dir) // saved either way; the path is in the answer
		writeJSON(rw, struct {
			Path     string                     `json:"path"`
			Accounts []string                   `json:"accounts"`
			Skipped  []provider.ImportedAccount `json:"skipped"`
		}{tilde(shown), res.Accounts, res.Skipped})
	})
	// StepFun's Step Plan windows: the session the user copied from their
	// browser with magpie's bookmarklet, the provider's own (two on one
	// site can be two accounts, #2384), on the provider's platform
	stepfunOf := func(rw http.ResponseWriter, r *http.Request) (string, string, bool) {
		p, err := provider.Find(r.PathValue("id"))
		if err != nil || provider.StepFunSite(*p) == "" {
			http.NotFound(rw, r)
			return "", "", false
		}
		return p.ID, provider.StepFunSite(*p), true
	}
	mux.HandleFunc("POST /api/stepfun/{id}/session", func(rw http.ResponseWriter, r *http.Request) {
		id, site, ok := stepfunOf(rw, r)
		if !ok {
			return
		}
		var in struct{ Text string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if err := provider.SaveStepFunPaste(ctx, id, site, in.Text); err != nil {
			fail(rw, err)
			return
		}
		writeProvidersJSON(rw, providersState())
	})
	mux.HandleFunc("POST /api/stepfun/{id}/signout", func(rw http.ResponseWriter, r *http.Request) {
		id, _, ok := stepfunOf(rw, r)
		if !ok {
			return
		}
		if err := provider.SignOutStepFun(id); err != nil {
			fail(rw, err)
			return
		}
		writeProvidersJSON(rw, providersState())
	})
	// Baidu Qianfan's Token Plan Personal: the console session the user
	// copied from their browser, the provider's own, or with ref a key's:
	// the sign-in of the account that key is of (enocxzlw on X)
	qianfanOf := func(rw http.ResponseWriter, r *http.Request) (*provider.Provider, bool) {
		p, err := provider.Find(r.PathValue("id"))
		if err != nil || !provider.QianfanPlan(*p) {
			http.NotFound(rw, r)
			return nil, false
		}
		return p, true
	}
	mux.HandleFunc("POST /api/qianfan/{id}/session", func(rw http.ResponseWriter, r *http.Request) {
		p, ok := qianfanOf(rw, r)
		if !ok {
			return
		}
		var in struct{ Text, Ref string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		var err error
		if in.Ref != "" {
			err = provider.SaveQianfanKeyPaste(p.Via(ctx), p.ID, in.Ref, in.Text)
		} else {
			err = provider.SaveQianfanPaste(p.Via(ctx), p.ID, in.Text)
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeProvidersJSON(rw, providersState())
	})
	mux.HandleFunc("POST /api/qianfan/{id}/signout", func(rw http.ResponseWriter, r *http.Request) {
		p, ok := qianfanOf(rw, r)
		if !ok {
			return
		}
		var in struct{ Ref string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil && err != io.EOF {
			fail(rw, err)
			return
		}
		var err error
		if in.Ref != "" {
			err = provider.SignOutQianfanKey(p.ID, in.Ref)
		} else {
			err = provider.SignOutQianfan(p.ID)
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeProvidersJSON(rw, providersState())
	})
	// a Mistral Vibe plan's key: a sign-in to Mistral in the user's
	// browser, as Vibe's own, traded for the key the editor then saves
	mux.HandleFunc("POST /api/mistral/signin", func(rw http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		id, u, err := provider.StartMistralSignIn(ctx)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		}{id, u})
	})
	mux.HandleFunc("GET /api/mistral/signin/{id}", func(rw http.ResponseWriter, r *http.Request) {
		state, why, key := provider.MistralSignInState(r.PathValue("id"))
		writeJSON(rw, struct {
			State string `json:"state"`
			Error string `json:"error,omitempty"`
			Key   string `json:"key,omitempty"`
		}{state, why, key})
	})
	mux.HandleFunc("POST /api/mistral/signin/{id}/cancel", func(rw http.ResponseWriter, r *http.Request) {
		provider.CancelMistralSignIn(r.PathValue("id"))
		rw.WriteHeader(http.StatusNoContent)
	})
	// the Qwen AI platform's Token Plan windows (Alibaba Cloud Bailian's
	// in Beijing too): a sign-in to the platform, approved in the user's
	// browser, the provider's own, or a key's own with ?ref= its id; none
	// for a Beijing plan given its account's access key, read with that
	qianwenOf := func(rw http.ResponseWriter, r *http.Request, ref string) (string, bool) {
		p, err := provider.Find(r.PathValue("id"))
		if err != nil || !provider.QianwenPlan(*p) || provider.QianwenByAccessKey(*p) {
			http.NotFound(rw, r)
			return "", false
		}
		if ref = cmp.Or(ref, r.URL.Query().Get("ref")); ref == "" {
			return p.ID, true
		}
		entry, err := provider.QianwenKeyEntry(p.ID, ref)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusNotFound)
			return "", false
		}
		return entry, true
	}
	mux.HandleFunc("POST /api/qianwen/{id}/signin", func(rw http.ResponseWriter, r *http.Request) {
		id, ok := qianwenOf(rw, r, "")
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		u, err := provider.StartQianwenSignIn(ctx, id)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, struct {
			URL string `json:"url"`
		}{u})
	})
	mux.HandleFunc("GET /api/qianwen/{id}/signin", func(rw http.ResponseWriter, r *http.Request) {
		id, ok := qianwenOf(rw, r, "")
		if !ok {
			return
		}
		state, why := provider.QianwenSignInState(id)
		writeJSON(rw, struct {
			State string `json:"state"`
			Error string `json:"error,omitempty"`
		}{state, why})
	})
	mux.HandleFunc("POST /api/qianwen/{id}/signin/cancel", func(rw http.ResponseWriter, r *http.Request) {
		id, ok := qianwenOf(rw, r, "")
		if !ok {
			return
		}
		provider.CancelQianwenSignIn(id)
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/qianwen/{id}/signout", func(rw http.ResponseWriter, r *http.Request) {
		// a key's ref in the body, as qianfan/{id}/signout takes it
		var in struct{ Ref string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil && err != io.EOF {
			fail(rw, err)
			return
		}
		id, ok := qianwenOf(rw, r, in.Ref)
		if !ok {
			return
		}
		if err := provider.SignOutQianwen(id); err != nil {
			fail(rw, err)
			return
		}
		writeProvidersJSON(rw, providersState())
	})
	// the OpenCode account whose token signs Zen's free models, signed
	// in to with OpenCode's own device sign-in (opencode_account.go)
	mux.HandleFunc("POST /api/opencode/signin", func(rw http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		u, code, err := provider.StartOpenCodeSignIn(ctx)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, struct {
			URL  string `json:"url"`
			Code string `json:"code"`
		}{u, code})
	})
	mux.HandleFunc("GET /api/opencode/signin", func(rw http.ResponseWriter, r *http.Request) {
		state, why := provider.OpenCodeSignInState()
		writeJSON(rw, struct {
			State string `json:"state"`
			Error string `json:"error,omitempty"`
		}{state, why})
	})
	mux.HandleFunc("POST /api/opencode/signin/cancel", func(rw http.ResponseWriter, r *http.Request) {
		provider.CancelOpenCodeSignIn()
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/opencode/signout", func(rw http.ResponseWriter, r *http.Request) {
		if err := provider.SignOutOpenCodeAccount(); err != nil {
			fail(rw, err)
			return
		}
		writeProvidersJSON(rw, providersState())
	})
	// the page copies through here first: in the app's window the
	// clipboard API is refused or missing, depending on the system
	mux.HandleFunc("POST /api/copy", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Text string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Text == "" || !w.Copy(in.Text) {
			http.Error(rw, "", http.StatusNotImplemented)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	// the add sheet and the Plugins page count what they showed of the
	// partners and what was opened of them (provider.CountPartner); only
	// listed partners count.
	// Those shown are no longer new (provider.NoticePartners).
	mux.HandleFunc("POST /api/partner", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			What string
			IDs  []string
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
		if len(in.IDs) <= provider.MaxPartners {
			provider.CountPartner(in.What, in.IDs...)
			if in.What == provider.PartnerShown {
				provider.NoticePartners(in.IDs...)
			}
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	// a page opened whose openings are counted (provider.CountPage): the
	// Plugins page, where its partners are listed
	mux.HandleFunc("POST /api/page", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Page string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in)
		provider.CountPage(in.Page)
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/open", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ URL string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		// and System Settings' Login Items, where Open at login is allowed
		// again: that one pane, not System Settings' scheme at large
		if strings.HasPrefix(in.URL, "https://") || strings.HasPrefix(in.URL, "http://") || strings.HasPrefix(in.URL, agent.CindyScheme) || strings.HasPrefix(in.URL, agent.LodyScheme) || strings.HasPrefix(in.URL, agent.AionUiScheme) || strings.HasPrefix(in.URL, agent.CherryStudioScheme) || in.URL == autostart.LoginItemsURL {
			open, said := w.OpenURL, ""
			// an app's import link is handed over only when something
			// here opens it: the system says nothing when nothing does,
			// and Add magpie did nothing at all (sungt, 10-29)
			app := func(u string) error { return appLink(u, w.OpenURL) }
			switch {
			case strings.HasPrefix(in.URL, agent.LodyScheme):
				// Lody on Linux is run with the link, which xdg-open
				// turned away; on a server its own command adds magpie,
				// with nothing left to confirm (agent.OpenLody)
				open = func(u string) error {
					added, err := agent.OpenLody(u, app)
					if added {
						said = lodyAddedSaid
					}
					return err
				}
			case strings.HasPrefix(in.URL, agent.CindyScheme), strings.HasPrefix(in.URL, agent.AionUiScheme), strings.HasPrefix(in.URL, agent.CherryStudioScheme):
				open = app
			}
			// Open again on a sign-in says why it didn't open (#2043)
			if err := open(in.URL); err != nil {
				fail(rw, err)
				return
			}
			if said != "" {
				writeJSON(rw, map[string]string{"said": said})
				return
			}
		}
		rw.WriteHeader(http.StatusNoContent)
	})
}

func forgetSelectedLogins(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Agent string
		Users []string
	}
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<20)).Decode(&in); err != nil {
		fail(rw, err)
		return
	}
	var results []provider.LoginRemoval
	moved, err := agent.Reseat(func() (err error) {
		results, err = provider.ForgetSelectedLogins(in.Agent, in.Users)
		return err
	})
	if err != nil {
		fail(rw, err)
		return
	}
	agent.SyncCatalogSoon()
	st := providersState()
	st.Moved = moved
	writeJSON(rw, struct {
		Providers providersJSON           `json:"providers"`
		Results   []provider.LoginRemoval `json:"results"`
	}{st, results})
	keepProviders(st)
}

// testRuns: the provider tests under way by the name the window gave each
// (Run), each with what ends it: Stop ends the test's requests to the
// vendor, here as well as by the fetch it aborts, which WebView2 doesn't
// end the request's context for (RIck on Discord: a test couldn't be
// stopped)
var testRuns sync.Map

// unsavedProvider is the provider an Add form would make, before its
// Save, for a test of it: the one it copies (copyOf) with that one's key,
// else its preset's, else none, as typed() then fills in from the form.
// Its id is none, so nothing a test may write back (a base URL given
// without its /v1, setV1) reaches a saved provider, and no setting kept
// for a saved one's id is read for it.
func unsavedProvider(in provider.Provider, copyOf string) (provider.Provider, error) {
	var p provider.Provider
	if copyOf != "" {
		saved, err := provider.Find(copyOf)
		if err != nil {
			return p, err
		}
		p = *saved
	} else if pr, err := provider.FromPreset(in.Preset); err == nil {
		p = pr
	}
	p.ID = ""
	p.Name = cmp.Or(strings.TrimSpace(in.Name), p.Name, "the vendor")
	return p, nil
}

// typed is the saved provider p as the editor's form has it (in), for
// Refresh and Test models before a Save: a key pasted to replace the saved
// one is the one asked with, and the URLs, headers, extra body and proxy
// typed are where and how. Nothing is saved. What the form left blank (the
// key above all) is the saved one's; the provider's other keys are kept. A
// Vertex AI provider's project, location, credentials file and service
// account are the ones typed, spelled as a Save keeps them, unless no
// project is. A Decisions URL emptied (decisions "") is asked at its
// default, one left out (nil) at the saved one.
func typed(p, in provider.Provider, decisions, proxy *string, insecureTLS, http1 *bool) provider.Provider {
	if k := strings.TrimSpace(in.Key); k != "" && k != p.Key {
		p.Key, p.KeyName, p.KeyProtocol, p.KeyWeight, p.KeyWeightTenths, p.KeyPlan = k, "", "", 0, 0, ""
	}
	if v := in.Vertex.Normal(); p.IsVertex() && (v != nil && v.Project != "" || in.Vertex != nil && p.Key != "") {
		p.Vertex = v // with a key the project may be none: express mode
	}
	for _, f := range []struct {
		to *string
		v  string
	}{{&p.Chat, in.Chat}, {&p.Responses, in.Responses}, {&p.Anthropic, in.Anthropic}, {&p.Gemini, in.Gemini}, {&p.Decide, in.Decide}, {&p.ModelsURL, in.ModelsURL}} {
		if v := strings.TrimSpace(f.v); v != "" {
			*f.to = v
		}
	}
	// a System One URL typed as the endpoint itself (…/v1/systemone) is
	// asked as a Save keeps it, at its root (provider.DecideBase)
	p.Decide = provider.DecideBase(provider.WithScheme(p.Decide, "https"))
	// and a Decisions URL pasted whole (…/v1/decisions) at its base, never
	// at /decisions/decisions
	if decisions != nil {
		p.Decisions = provider.DecisionsBaseOf(*decisions)
	}
	if in.Headers != nil {
		p.Headers = in.Headers
	}
	if in.ExtraBody != nil {
		p.ExtraBody = in.ExtraBody
	}
	// the Decisions models added and ticked in its Decisions row, so
	// Test asks the one ticked first before a Save (new_niu_ma on X)
	if in.DecisionIDs != nil {
		p.DecisionIDs = in.DecisionIDs
	}
	if in.HiddenAPIModels != nil {
		p.HiddenAPIModels = in.HiddenAPIModels
	}
	if proxy != nil {
		p.Proxy = *proxy
	}
	// asked unsaved as it would be saved: Via applies each setting only
	// when the provider takes it (TakesInsecureTLS, TakesHTTP1)
	if insecureTLS != nil {
		p.InsecureTLS = *insecureTLS
	}
	if http1 != nil {
		p.HTTP1 = *http1
	}
	return p
}

// withCerts is p with the client certificate, key and server CA a save
// or an unsaved test typed (#5596; the connect addresses, Resolve, and a
// Remote magpie's other addresses with them), each one left out kept from old (nil:
// none); a ~ is taken as home, as a save keeps it, so an unsaved test
// reads the same files.
func withCerts(p provider.Provider, old *provider.Provider, cert, key, ca, pin *string, resolve *map[string][]string, addrs *[]string) provider.Provider {
	var kept provider.Provider
	if old != nil {
		kept = *old
	}
	pick := func(typed *string, was string) string {
		if typed == nil {
			return was
		}
		v, err := provider.CertPath(*typed)
		if err != nil {
			return strings.TrimSpace(*typed) // the save says why
		}
		return v
	}
	p.ClientCert = pick(cert, kept.ClientCert)
	p.ClientKey = pick(key, kept.ClientKey)
	p.ServerCA = pick(ca, kept.ServerCA)
	p.ServerPin = kept.ServerPin
	if pin != nil {
		p.ServerPin = strings.TrimSpace(*pin) // Save keeps it as netproxy.NormalPin has it, or says why
	}
	p.Resolve = kept.Resolve
	if resolve != nil {
		p.Resolve = *resolve // Save keeps it as netproxy.CheckResolve has it, or says why
	}
	p.Addresses = kept.Addresses
	if addrs != nil {
		p.Addresses = *addrs // Save writes them as the base URL is, or says why
	}
	return p
}

// queueOf is a save's queueLimit or queueWait: keep when the save left it
// out, 0 for null, else the number.
func queueOf(raw json.RawMessage, what string) (n int, keep bool, err error) {
	if len(raw) == 0 {
		return 0, true, nil
	}
	var v *int
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, false, fmt.Errorf("the %s must be a whole number, not %s", what, raw)
	}
	if v == nil {
		return 0, false, nil
	}
	return *v, false, nil
}

// priceRateOf is a save's priceRate: keep when the save left it out, 0
// for null, else the rate.
func priceRateOf(raw json.RawMessage) (r float64, keep bool, err error) {
	if len(raw) == 0 {
		return 0, true, nil
	}
	var n *float64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, false, fmt.Errorf("a price rate is a number, like 0.8, not %s", raw)
	}
	if n == nil {
		return 0, false, nil
	}
	if bad := provider.PriceRateOK(*n); bad != "" {
		return 0, false, fmt.Errorf("%s, not %v", bad, *n)
	}
	return *n, false, nil
}

// topUpRateOf is a save's topUpRate: keep when the save left it out, 0
// for null, else the rate.
func topUpRateOf(raw json.RawMessage) (r float64, keep bool, err error) {
	if len(raw) == 0 {
		return 0, true, nil
	}
	var n *float64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, false, fmt.Errorf("a top-up rate is a number, like 0.07, not %s", raw)
	}
	if n == nil {
		return 0, false, nil
	}
	if bad := provider.TopUpRateOK(*n); bad != "" {
		return 0, false, fmt.Errorf("%s, not %v", bad, *n)
	}
	return *n, false, nil
}

// rateReadHoursOf is a save's rateReadHours: keep when the save left it
// out, 0 for null, else the hours.
func rateReadHoursOf(raw json.RawMessage) (h int, keep bool, err error) {
	if len(raw) == 0 {
		return 0, true, nil
	}
	var n *int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, false, fmt.Errorf("rates are read every whole number of hours, like 3, not %s", raw)
	}
	if n == nil {
		return 0, false, nil
	}
	if bad := provider.RateReadHoursOK(*n); bad != "" {
		return 0, false, fmt.Errorf("%s, not %d", bad, *n)
	}
	return *n, false, nil
}

// keyGroupRatesOf is each of p's keys' group rate read from its relay, by
// the key's id: nil when none was read.
func keyGroupRatesOf(p provider.Provider) map[string]float64 {
	if p.Account != nil || p.Key == "" {
		return nil
	}
	var out map[string]float64
	for _, k := range p.KeyList() {
		if g, ok := p.KeyGroupRate(k.ID); ok {
			if out == nil {
				out = map[string]float64{}
			}
			out[k.ID] = g
		}
	}
	return out
}

// rateWindowsOf is a save's rateWindows: keep when the save left it out,
// none for null or an empty list, else the windows as checked
// (CheckRateWindows).
func rateWindowsOf(raw json.RawMessage) (ws []provider.RateWindow, keep bool, err error) {
	if len(raw) == 0 {
		return nil, true, nil
	}
	var list *[]provider.RateWindow
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, false, fmt.Errorf("rate windows are a list of windows, not %s", raw)
	}
	if list == nil || len(*list) == 0 {
		return nil, false, nil
	}
	if bad := provider.CheckRateWindows(*list); bad != "" {
		return nil, false, errors.New(bad)
	}
	return *list, false, nil
}

// rateNowOf is what p bills at at t (#2463): its price rate times the
// rate of the window holding t, 0 when that comes to 1× or p has no
// windows (a price rate alone is the editor's to show).
func rateNowOf(p provider.Provider, t time.Time) float64 {
	if len(p.RateWindows) == 0 {
		return 0
	}
	r := 1.0
	if p.PriceRate > 0 {
		r = p.PriceRate
	}
	if w := p.RateAt(t); w > 0 {
		r *= w
	}
	if r == 1 {
		return 0
	}
	return r
}

// concurrencyOf is a save's maxConcurrency: keep when the save left it
// out, nil for null (the plugin's, or none), else the number, 0 for none.
func concurrencyOf(raw json.RawMessage) (n *int, keep bool, err error) {
	return limitOf(raw, "max concurrent requests")
}

// limitOf is a save's limit named what, read as concurrencyOf reads
// maxConcurrency: keep when left out, nil for null, else 0 to 1000.
func limitOf(raw json.RawMessage, what string) (n *int, keep bool, err error) {
	if len(raw) == 0 {
		return nil, true, nil
	}
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, false, fmt.Errorf("%s must be a whole number, not %s", what, raw)
	}
	if n != nil && (*n < 0 || *n > 1000) {
		return nil, false, fmt.Errorf("%s must be from 0 to 1000, not %d", what, *n)
	}
	return n, false, nil
}

// fetchedCount is the number of models a refetch says it found: the
// models the editor lists from it, not the vendor's ids. Antigravity lists
// a model once per thinking level, which the editor shows as one model
// with those levels (and Cursor and Devin fold theirs the same way), so
// "Antigravity: 23 models" sat over 17 chips (#2069). The ids counted
// stand when the provider offers none.
func fetchedCount(p provider.Provider, ids int) int {
	if n := len(p.Available()); n > 0 {
		return n
	}
	return ids
}

// withdrawnJSON is a withdrawn plugin the page names. Beside is set when
// agy-cli, where its accounts move (provider.MoveToAgy), is on and signed
// in with every account the withdrawn one has: nothing is left to move,
// so the page offers to turn the withdrawn one off rather than to use
// another plugin (a user signed in to agy-cli was still told to use it).
// Holder names agy-cli then: Instead is agy-tui, the plugin new sign-ins
// are pointed to (the owner, 12-11: 只建议用 agy-tui), which doesn't hold
// the moved accounts.
type withdrawnJSON struct {
	plugin.Withdrawal
	Beside bool   `json:"beside,omitempty"`
	Holder string `json:"holder,omitempty"`
}

// withdrawnLines are the withdrawn plugins still on. One turned off
// sends nothing anywhere, so it gets no line.
func withdrawnLines() []withdrawnJSON {
	list := plugin.Load().Plugins
	var out []withdrawnJSON
	for _, w := range plugin.WithdrawnKept() {
		if w.Off {
			continue
		}
		line := withdrawnJSON{Withdrawal: w}
		// agy-cli, which the accounts were moved to, on
		agyOn := slices.ContainsFunc(list, func(e plugin.Entry) bool { return !e.Off && plugin.PackageName(e.Spec) == provider.AgyCLIPackage })
		if agyOn && w.ID == "antigravity" && provider.AgyHasEvery() {
			line.Beside, line.Holder = true, "Antigravity (local agy CLI)"
		}
		out = append(out, line)
	}
	return out
}

// remoteLibraryRead reads the Library of the Remote magpie id, its "Use
// its skills and prompts" switch just turned on; a variable for the tests.
var remoteLibraryRead = func(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*provider.RemoteLibraryWait)
	defer cancel()
	if _, err := library.UseRemoteLibrary(ctx, id); err != nil {
		log.Printf("library: the Library of %s: %v", id, err)
	}
}

// agentChoiceJSON is an account or key an agent may be set to use
// (provider.SetAgentAccount), by its id and the name it is shown by.
type agentChoiceJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// agentChoicesOf is p's accounts and keys to set an agent to, none when
// it has one only: there is nothing to choose.
func agentChoicesOf(p provider.Provider) []agentChoiceJSON {
	ids := p.AccountIDs()
	if len(ids) < 2 {
		return nil
	}
	out := make([]agentChoiceJSON, 0, len(ids))
	for _, a := range ids {
		out = append(out, agentChoiceJSON{ID: a.ID, Name: a.Shown(p)})
	}
	return out
}

// rateEndpointsOf is the APIs p's editor rates apart, chat, responses,
// anthropic or gemini: none where it has fewer than two, there being
// nothing to tell apart from its price rate.
func rateEndpointsOf(p provider.Provider) []string {
	if p.Account != nil {
		return nil
	}
	eps := p.RateEndpoints()
	if len(eps) < 2 {
		return nil
	}
	out := make([]string, len(eps))
	for i, ep := range eps {
		out[i] = string(ep)
	}
	return out
}

// ptrStr is *s, "" for none.
func ptrStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// retryRulesOf are a provider's retry rules as a save sends them (#10287):
// each left out is old's (none for a new one), a count of -1 none.
func retryRulesOf(count *int, retry, pass *string, old *provider.Provider) (*int, string, string) {
	var c *int
	r, p := "", ""
	if old != nil {
		c, r, p = old.RetryCount, old.RetryCodes, old.PassCodes
	}
	if count != nil {
		c = nil
		if *count >= 0 {
			n := *count
			c = &n
		}
	}
	if retry != nil {
		r = strings.TrimSpace(*retry)
	}
	if pass != nil {
		p = strings.TrimSpace(*pass)
	}
	return c, r, p
}

// peakHoursJSON is a model's peak hours as the GUI shows them: whether now
// is in them, the next times that changes (Unix ms; a list drawn later, or
// kept from before, counts the ones gone by), and a weekday's hours, in
// UTC, for the GUI to give in the user's own time.
type peakHoursJSON struct {
	Now     bool     `json:"now"`
	Changes []int64  `json:"changes,omitempty"`
	Hours   [][2]int `json:"hours"`
	// Credits marks a plan whose listed credit rate holds in peak hours and
	// is halved off-peak (WorkBuddy China's DeepSeek models), rather than a
	// USD list price doubled at peak.
	Credits bool `json:"credits,omitempty"`
}

// peakClock is the clock the peak hours are read at, held by a test.
var peakClock = time.Now

// peakChanges is how many changes the GUI is given: two weekdays' worth,
// so a list kept for a day still says the next one.
const peakChanges = 8

func peakHoursAt(k catalog.Peak, now time.Time) *peakHoursJSON {
	j := &peakHoursJSON{Now: k.At(now), Hours: k.Hours()}
	for _, c := range k.Changes(now, peakChanges) {
		j.Changes = append(j.Changes, c.UnixMilli())
	}
	return j
}
