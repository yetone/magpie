# Asynchronous gateway hooks

Opt-in Bun hooks add external context before routing and observe completed replies.
The gateway makes one model request per client request. Tool declarations, tool
execution and subsequent inference rounds belong to the client.

```mermaid
sequenceDiagram
    participant Client
    participant Magpie
    participant Hook as Bun gateway hook
    participant Model
    Client->>Magpie: Request
    Magpie->>Hook: await onRequest(body, ctx with host-derived origin)
    Hook-->>Magpie: Context-enriched body, or original on failure
    Magpie->>Model: One inference request
    Model-->>Client: Live response through Magpie
    Magpie--)Hook: onResponse(completedReply, ctx)
    Note over Hook: Bounded best-effort notification
```

## Entry and request contract

Declare `"magpie": {"hooks": "./context.hooks.ts"}` in package.json,
or install a `*.hooks.js`, `.mjs`, `.ts` or `.mts` file using `magpie plugin add`.
The names are apart from the JS gateway middleware's (`magpie.middleware`,
its alias `magpie.gateway`, `*.gateway.js`), so a hook that imports `node:fs`
is never also loaded as middleware.
Bun runs TypeScript directly. A gateway-only package does not need provider
main/exports, a client MCP installation, or a client skill.
Discover lists a GitHub repository tagged `magpie-plugin` whose package.json has
`magpie.hooks` and no main or exports as a Request hook, picked out with
middleware (`TaggedRepos` checks that the hooks file is committed, as it does
middleware's; `TestTaggedHooksAlone`, `plugin-github-hooks.test.cjs`).

`export async function onRequest(body, ctx)` receives the client protocol JSON
before routing. Return a JSON object to add context; return `undefined` to keep
it. Mutations are rolled back when a hook throws, times out, returns invalid data,
or changes client tool declarations, tool choice, `model` or `stream` (the
gateway checked the caller's key against the model, and the client reads the
reply it asked for). A rolled-back hook counts as failed and gets no `onResponse`
for that request. It cannot reject requests or register tools. The synchronous middleware API remains available separately.

Context fields: `protocol` (`chat`, `responses`, `anthropic`, `gemini`), `model`,
`stream`, `path`, `origin`, `key`, `agent`, `caller`, `session`, `cwd`, `query`, `kind`, package `options`, private
request `state`, an `AbortSignal` and `report(code, bytes)`. Headers and client
credentials are not forwarded to the hook. Query extraction keeps original model
input intact while excluding client environment/instruction notices from recall.
Empty identity fields must not be interpreted as authenticated user identity.

`cwd` and `query` come with the facts the gateway reads of a request for
itself (`hookSaid`), which are read on from the conversation's last request
(`facts_past.go`, [gateway sessions](gateway-sessions.md)), so a hook costs no
parse of the whole conversation (`TestHookSaidReadsLittle`). Words of the user
longer than 16 KB (`factsAsked`) aren't kept with the facts; that request is
parsed for them.

`caller` is `{agent, name, via}`, the agent the request came from through
any magpies that passed it on: the JS middleware's `ctx.caller` and
`chat.headers`' `input.caller`, from one function (`pluginCaller` in
`internal/gateway/plugin_caller.go`). `agent` stays `agentOf(r)`, the
client that sent this request (`magpie` for one passed on). It is the same
in `onRequest` and that request's `onResponse`, absent when the gateway
knows no agent, and each hook gets its own copy of the context, so one
hook's change to it reaches no other (`TestAsyncGatewayHookToldTheCaller`).
A request hook still can't refuse a request; a middleware's `ctx.reject`
can, before a provider is picked.

`kind` is `"subagent"` when the client says the request is a subagent's
(Claude Code's `x-claude-code-agent-id`, Codex's `x-openai-subagent:
collab_spawn`; `hookKind` in `internal/gateway/middleware.go`) and `""`
otherwise. It is read from each request's own headers and is the same in
`onRequest` and that request's `onResponse`; a main-conversation request
after a subagent in the same session is `""`. The prompt and tool history
are never used to guess it.

`origin` is host-derived: `local` for a direct loopback request without
forwarding headers or a named gateway key; `magpie-key` for the sharing key
magpie made itself (`access.Identity.Default`: the key marked `lan`, the one
`LANKeyID` names, or an older magpie's settings-only key) when it comes from
this computer (`ownComputer`: loopback, one of this computer's own
addresses, or a WSL distro's network; never with forwarding headers, a
trusted proxy's included, nor through magpie web's page port), which is
where magpie writes it into the owner's own agents; `gateway-key` for any
other named key, on loopback too (one the owner made for someone else, a
value a user brought, a `sk-magpie-` key that didn't authenticate), and for
the sharing key from anywhere else: Gateway keys lists it with a Copy
button and offers it to connect other computers, so a friend may hold it;
otherwise `remote`. magpie has no "this named key is mine" mark, so every
key the owner made reads `gateway-key`. A plugin that serves the owner's own
agents beyond `local` checks `magpie-key`, never `gateway-key`
(plugins#526). Hosts before `magpie-key` (v0.1.2208) sent `gateway-key` for
the sharing key too, so a plugin that trusts only `local` sees both as
not local, as before. Forwarded traffic stays
remote even with `MAGPIE_TRUST_PROXY=1`. No key secret, peer address or
client-supplied origin claim is exposed. Missing origin on an older host means
unknown. This classification is not a user identity; plugins that export
conversations must obtain their own explicit opt-in and default to skipping
non-local or unknown origins. It is available in both lifecycle callbacks.

`key` is `{id, name}`, the gateway key the request authenticated with, as
Gateway keys lists it (`hookKey` in `internal/gateway/middleware.go`, from
`access.Caller`): set with `magpie-key` and with a named key's
`gateway-key`, absent for a request with no key. It never holds the
secret. A plugin uses it to leave one key's requests alone, such as an
app's own background model wired to magpie under its own key (plugins#1772,
Nowledge Mem's organising model). It is a label the owner chose, not a
person: the key can be shared or renamed. `TestAsyncGatewayOrigin` checks
it in both callbacks for every origin and that no hook's context holds the
key's secret.

The `gatewayTimeoutMs` option is an integer from 100 to 300000 ms, five minutes
(default 1000 ms); a value outside the range is clamped to the nearer bound, and
one that isn't an integer gets the default. Until the user saves one, the
package's own `magpie.options.gatewayTimeoutMs` applies, the value its options
editor shows (plugins#2864: Hindsight declared 5000 and was cut at 1000), up to
30000: only the user can give a hook minutes. The gateway's own limit on a
request with no route yet (`unroutedMost`) leaves out the time the hooks were
given (`noteHooks`, [gateway-routing.md](gateway-routing.md)). The agent waits as
long, and its own timeout has to allow it. The request hook chain's budget is the hooks'
timeouts summed within two to ten seconds, or the longest hook's own timeout when
that is longer, so a slow deep recall configured for 15 seconds gets them (#5890,
plugins#926). Starting the host, including waiting for one already starting
during provider discovery, is bounded to eleven seconds; the request RPC, from
when the host has started, to the budget plus one second, never under eleven
seconds (`gatewayWait` in `gateway.go`, which mirrors host.js's `gatewayTimeout`
and `gatewayBudget`). The host's chain counts its budget from when it has the
request, so the RPC's wait starts there too: when it counted the start as well,
a first request after a slow start lost every hook's change, the ones done in
time included (#7379). `GatewaySignIn` waits the same way. The first request
waits for the start rather than skipping its hook because startup holds the
host lock. Client cancellation aborts the wait
and request-hook I/O. Hooks run in
plugin order. Failure keeps the last accepted request; diagnostics contain fixed
outcome codes and byte counts rather than private content.

## Hooks that read only the last item

An agent sends its whole conversation with every request, megabytes late in
a long one. A package whose hooks look at no more than its newest item says
so beside them: `"magpie": {"hooks": "./x.hooks.mjs", "hooksRead": "last"}`.
Its `onRequest` is given `body` with `messages`, `input` or `contents` cut to
the last item and every other member as it came (`lastOf` in `host.js`), and
may not return a body: one that does counts as failed, since the rest of the
conversation would be lost. Its `onResponse` gets no `ctx.request`.
`ctx.cwd`, `ctx.query` and the rest of the context are as for every hook.

When every hook package that is on says this (`gatewaySeen.last`), the
gateway sends the host the cut request only (`GatewayContext.Last`,
`lastItemOnly` in `internal/gateway/gateway_hooks.go`), with `last: true` on
the line, and takes the host's `unchanged` for its own whole bytes. Nothing of the
request goes to the host again with the reply, and the run doesn't hold it
until then (`GatewayRun.Forgets`; a hook without `onResponse` needs it no more
than one that reads the last item). With one hook on that says nothing, the
host gets the whole request and cuts it for those that do. A host still
running a hook that says nothing, whose package.json was replaced since,
answers a cut request `{whole: true}` without running any hook, and is asked
again with all of it. An older magpie doesn't know the field and gives the
hook everything. `TestHooksReadLast*`, `TestHookReadingLastWritesNoRequest`,
`TestHookLoadedBeforeItReadLast`, `TestLastItemOnly` and
`TestHookReadingLastThroughTheGateway` hold this.

## Completion notification

`export async function onResponse(reply, ctx)` is optional. It observes the
client-facing reply after response middleware finishes writing it. Streaming
bytes are forwarded immediately; a bounded copy is consolidated into that
protocol's response shape only for this callback, through the same decoder,
collector and renderer the gateway translates with (a Responses stream's
`response.completed` response is the reply as it is). The callback cannot rewrite
client output. `ctx.request` contains the accepted request (not for a hook that
reads only the last item), `ctx.success` reports
completion, and the same per-hook `ctx.state` links recall with capture.

Notification is fire-and-forget, with a fresh timeout signal independent of the
finished HTTP request. It never waits for an observer's network operation before
returning client EOF. The run ends with the request handler, not with the client's
connection: a client that hangs up once the reply is whole (Codex closes on
`response.completed`) still gets a successful capture. Request failure, an
incomplete stream (a client gone mid-reply included) or a capture over 8 MiB
prevents successful capture (`success: false`, possibly a null
reply). This is best-effort delivery, not a durable queue: shutdown, host
retirement and capacity limits may discard notifications. Hooks must not blindly
retry non-idempotent external writes.

## Sign-in notification

`export async function onSignIn(event, ctx)` is optional, and a hooks file may
export it alone, with no `onRequest` (a hook without `onRequest` is passed by
for requests). It hears of a subscription account that has to be signed in
again, or whose sign-in ends soon (shannnnnks on X: of several Codex accounts
behind the gateway, one is signed out now and then). `event` is
`{provider, providerName, account, state, endsAt?}`: the provider's id and
name, the account's label as the Providers page shows it (its email for most
sign-ins), and `state` `signed-out`, or `ending` with `endsAt` (an ISO time)
for a Claude sign-in within seven days of its end. No token, credential mark
or vendor text is sent. `ctx` has the package `options` and an `AbortSignal`;
each hook gets its own timeout (`gatewayTimeoutMs`) within the chain's budget,
and one that throws or times out is logged and holds up none after it.

The accounts and the test are the app's sign-in alert's
([providers-accounts](providers-accounts.md), `provider.WatchSignIns`): an
account in use of a subscription switched on whose row says Sign in again
(any mark on a Claude, Copilot or plugin account; a built-in's revoked or
refused sign-in, ChatGPT's `token_revoked` and refused refresh among them),
told once until it has read usable for 30 minutes (`signInSettles`). The
magpie serving the gateway looks a
minute after it starts and every two minutes after
(`keepHooksToldOfSignIns`, `tellHooksOfSignIns` in
`internal/gateway/signin_hooks.go`), reading magpie's own files only. What
the hooks were told is kept in `signin-hooks.json` beside `providers.json`,
apart from the app's `signin-alerts.json`, so the desktop notification and
the hooks are each told, and a restart tells neither again. With no hook
installed (`plugin.HasGateway`) nothing is looked at or marked, so a hook
installed later hears of an account already signed out. Delivery
(`plugin.GatewaySignIn`) is fire-and-forget and best-effort like
`onResponse`: the mark is set as it is handed over, and a host that fails
to start loses it. An older host never calls `onSignIn`, and fails
to load a hooks file without `onRequest`.

Every request asks whether a plugin has hooks at all (`plugin.HasGateway`),
which reads `plugins.json` and each plugin's `package.json`, one it read
before only when the file changed since (`hookPackageOf`). The requests in
flight share one look (`gatewayLook` in `internal/plugin/gateway.go`): it is
gone by for a second after it ends, and while the next one is made for up to
five more (`lookFor`, `lookLate`); past that they wait for it. A change this
magpie makes (a plugin added, updated, switched or removed: `lookAgain`) is
looked at by the next request, one made by hand or by another magpie within
that second, or six when the disk is slow. magpie's other files, a sign-in
or a reading saved, cause no look, and neither does a reply's end: the run
keeps the budget its request began with (`GatewayRun.wait`).

Host request state is limited to 128 runs and expires 15 minutes after the
hooks' budget. The
response RPC has the request RPC's limit (the budget plus one second, at least
eleven seconds); each callback uses the configured bounded hook timeout. Request-owned state is released after notification.

The host answers the request RPC over one stdout line, which Go reads up to
`maxWireLine` (32 MiB, told to the host at init as `lineMax`); a longer line
used to kill the shared host and every plugin's request with it (#5699). When
no hook changed the request, the answer is `{id, token, unchanged: true}` with
no body, and the gateway sends the caller's own bytes, as it does with no hook
installed. A changed body that makes the answer longer than the line gives up
that hook run: the request goes on unchanged, its run is closed and gets no
`onResponse`, and a warning is logged. Any other answer or event too long for
a line fails only its own call (#7306): a plugin's error text, an RPC result.

## Sources and verification

- `internal/plugin/gateway.go`: entry discovery, cancellation, completion dispatch.
- `internal/plugin/host.js`: async execution, rollback, state and deadlines.
- `internal/gateway/middleware.go`: `gatewayHooks`, before routing and around the
  middleware, so `onResponse` sees what the agent got. `serveAgent` runs it for
  every agent request; Codex's own ChatGPT sign-in passthrough
  (`codex_backend.go`) runs it without the synchronous middleware. The
  requests magpie makes on its own call `serve` directly and run no hooks:
  Codex's compaction and its fallback turn, titles, System One's
  classifier, search and vision (#4847). A request over a provider's byte
  cap is fitted in the gateway itself, not by a hook (`body_cap.go`), as is
  one over a model's image cap (`image_cap.go`, #6849). The cap is the
  smaller of the user's `MaxImages` (by model id, `"*"` for all; the
  editor's Advanced › Images per request, `magpie provider set <id>
  max-images=8 max-images.<model>=10`) and the one a 400 taught that
  provider's model: Copilot's words on a Copilot account, and
  100milionseek's and Coarena's own words, which name their vendor, on any
  provider. Every image counts, those in a tool_result too. An image the
  request carries again byte for byte is left out where it came earlier
  first (`imageShownLater`, the latest copy kept); then the oldest go,
  with every earlier copy of one; the latest user message's are kept, and
  a request with no cap or within it goes as the same bytes. Session files are never touched.
  A provider given an image size (`ImageSide`, the editor's Advanced ›
  Image size, `magpie provider set <id> image-size=1024`; loved0ln on X)
  has every inline image of its requests fitted to that long edge and
  written again as small as it goes before the caps above are met
  (`image_shrink.go`, `imagesShrunk`): the whole conversation's, a
  tool_result's too, in Messages, Chat, Responses, Gemini and Code
  Assist, on the plugin passthrough as well, through `fitAll`'s cache,
  budget and workers. An image at a URL, one that wouldn't come out
  smaller and, with no size set, every one goes as it came, and the rest
  of the body byte for byte. The native route (`native.go`) sends bodies
  as they came and is not fitted.
- `internal/gateway/gateway_hooks.go`: bounded response observation and
  `gatewayReply`, a stream made one reply.
- `internal/gateway/signin_hooks.go`: sign-in events, and
  `internal/plugin/gateway.go`'s `GatewaySignIn` and host.js's
  `gatewaySignIn` that deliver them.
- `internal/plugin/gateway_test.go` and `internal/gateway/gateway_hook_test.go`:
  failures, cancellation, ownership and real HTTP streaming.
  `internal/plugin/gateway_budget_test.go`: a 12-second recall and response
  given 15 seconds, the default and 10000 ms still cut by the host, two
  8000 ms hooks still sharing ten seconds, an over-long timeout
  clamped, caller cancellation under a long budget, and the Go mirror of the
  budget.
  `internal/plugin/gateway_wire_test.go`: a body over 32 MiB that no hook
  changed, one whose hook timed out, and one a hook grew past the line each
  keep the request and the host; a small rewrite still arrives; and
  `TestPluginAnswerTooLongFailsThatCallOnly` fails only a fetch whose error
  text is over the line.
  `TestGatewaySignInHook` (a sign-in-only hook, options, a throwing hook)
  and `TestRevokedAccountToldToHooksOnce` (a revoked ChatGPT account told
  once, not before a hook is installed, with no token) guard sign-ins.

Follow [provider plugin verification](provider-plugins.md#verification) to use
isolated HOME and resolved Go/Bun executables. Targeted race acceptance:

```sh
go test -race -tags nogui ./internal/plugin ./internal/gateway -run '^TestGateway|^TestAsyncGateway' -count=1
```

Service deployment, automatic installation and gateway-owned tool loops are
outside this contract. A concrete companion integration is PowerContext recall
via `/v1/context/prepare` and conversation capture via `/v1/sources/content`.
