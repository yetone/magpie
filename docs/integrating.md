# Integrating your app or agent with magpie

For developers of an AI app, agent or client who want it to work well with
magpie. There are three levels, from no work on magpie's side to a row of
your own on the Agents page. The web version is
<https://usemagpie.ai/docs/integrate>.

| You want                                              | Route                          | Change to magpie |
| ----------------------------------------------------- | ------------------------------ | ---------------- |
| Your app's requests served by magpie, counted under its own name in Usage | [Talk to the gateway](#1-talk-to-the-gateway) | none |
| A row on the Agents page: detected, its model picked there, put back on disconnect | [An agent adapter](#2-a-row-on-the-agents-page) | a pull request |
| A new model source (a subscription, a vendor), or rewriting requests | [A plugin](#3-plugins) | none |

## 1. Talk to the gateway

magpie runs a local LLM gateway. Every model the user has in magpie
(subscriptions, API keys, local models, routing groups) is served there
under one id each, so your app needs one provider entry, not one per
vendor.

**Find it.** The gateway listens on `127.0.0.1:3425`, or on the port in
`port` of magpie's `settings.json` (`~/.config/magpie/settings.json`, the
same path under the user's folder on Windows; `$XDG_CONFIG_HOME/magpie`
when that is set). `GET /api/hello` answers
`{"name":"magpie","version":"…"}` when it is magpie. Read that file, never
write it. magpie must be running (the app or `magpie serve`). An app that
finds nothing there should offer its own providers as usual.

**Endpoints.** Requests go straight through when the vendor speaks your
API, and are translated otherwise, streaming, tool calls, images and
reasoning included:

| Path | API |
| ---- | --- |
| `/v1/chat/completions` | OpenAI Chat Completions |
| `/v1/responses` | OpenAI Responses |
| `/v1/messages`, `/v1/messages/count_tokens` | Anthropic Messages |
| `/v1beta/models/{model}:generateContent` (and `:streamGenerateContent`) | Google Gemini |
| `/v1/models` | the catalog |

So the base URL is `http://127.0.0.1:<port>/v1` for an OpenAI client and
`http://127.0.0.1:<port>` for an Anthropic or Gemini one.

**The key names your app.** On this machine the gateway takes any key.
Send `magpie-<your-app-id>` (`Authorization: Bearer magpie-acme`, or
`x-api-key`) and every call is counted as `acme` in Usage, the Requests
log and the routing rules that match on agents. Without it, magpie counts
the call by the first word of your `User-Agent` (`Acme/1.4 (darwin)` is
`Acme`); an SDK's own User-Agent (`OpenAI/JS …`, `ai-sdk/…`) would count it
as that SDK. With an SDK's User-Agent or none, a gateway key the user made
names the call by its own name (a key named `Home Assistant` counts as
`Home-Assistant`); an Electron app is counted by the name its User-Agent
gives before Chrome's, and a web page by its site. From another computer
(Settings → Network and sharing → Share on local network) the key must be
one of the user's gateway keys, and the User-Agent, or else the key's name,
names your app.

**Models.** `GET /v1/models` lists what the user has turned on: `id`
(`provider/model`, or a routing group's name, which you send as it is),
`display_name` (and `name`, the same), `owned_by` (the provider), `reasoning` and
`supported_reasoning_levels` (`[{"effort":"low"},…]`, and the same as
plain names in `reasoning_levels`), `context_window`
and `max_output_tokens` when known, `modalities` when magpie knows whether
it takes images. List them from there rather than shipping a list: the
user adds and removes providers in magpie. Reasoning is asked in your
API's own field (`reasoning_effort`, `reasoning.effort`, Anthropic's
`thinking` or `output_config.effort`). `?format=text` gives the ids one a
line. The list holds chat models only. Ask for image, video, embedding,
rerank, text-to-speech, speech-to-text and OpenAI Decisions models with
`?kind=image,video,embedding,rerank,speech,transcription,decision` (or
`?kind=chat,image`, any of them, or `?kind=all`). Each of them is marked
`"kind": "image"`, `"video"`, `"embedding"`, `"rerank"`, `"speech"`,
`"transcription"` or `"decision"` and goes to `/v1/images/generations`,
`/v1/videos`, `/v1/embeddings`, `/v1/rerank`, `/v1/audio/speech`,
`/v1/audio/transcriptions` or `/v1/decisions`, never to a chat route. A
Decisions model that chats too is one row in a list with both, the chat
model's. Cherry Studio, which
can't ask and tells an image or embedding model from a chat one by its
id, is listed every kind but speech, transcription and decision. So is a gateway
key set to (Gateway keys › the key's menu › Advanced › Models listed, or
`magpie gateway-key kinds <id> all`), for an app that can't ask either,
and only the models the key may use. `GET /v1/models/{id}` finds a model
of any kind by its id.

**A vendor's own fields.** `/v1/images/generations` and `/v1/videos`
take OpenAI's fields and pass the others on to a vendor that takes them:
Volcengine Ark's `content` (reference video and audio, `draft_task`),
`ratio`, `resolution`, `duration: -1`, `tools`, `watermark`,
`sequential_image_generation` and the rest. A video's answer carries
Ark's own fields too (`content.last_frame_url`, `usage`, `resolution`).
For the rest of a vendor's API use
`/v1/magpie/native/<provider>/<path>`: GET, POST, PUT, PATCH or DELETE,
with `<path>` joined to the provider's host (not its base URL), sent and
answered in the vendor's own shape on the user's key for that provider,
a stream as it comes. So Ark's task list is `GET
/v1/magpie/native/ark/api/v3/contents/generations/tasks`. It serves a
provider added with an API key, not a subscription or sign-in. Ark's
short paths (`images/generations`, `contents/generations/tasks[/<id>]`)
still work under the key's base. It takes the same gateway key as every
route, and a key held to models, accounts or a budget is refused it. A
provider set to Select none serves no chat model here; its Ark media
paths still work for a key picked for images and video.

**Optional.** Send `X-Magpie-Session: <id>` with a conversation's requests
and `GET /v1/magpie/route?session=<id>` says which model a routing group
picked for the turn and the fallbacks it tried, before the first token
(long-poll with `after=<seq>&wait=<s>`). `GET /v1/magpie/quotas` lists the
user's subscription allowances, each with the `pin` of its account. A
model's allowance is that of the one account serving it: the accounts of
`GET /v1/magpie/accounts?models=1` that are `on`, whose `provider` is the
model's `owned_by` and whose `models` hold the rest of its id, each
matched to its quotas entry by `pin`. With several there is no one
allowance (routing picks among them; pin a request with
`X-Magpie-Account: <pin>` to use one), and a routing group, a key's alias
or a bare id has none
([details](reference.md#connecting-anything-else)). `GET /v1/magpie/usage` and
`/v1/magpie/usage/requests` the Usage page's numbers and its requests
(with `session`, and `subagent`/`parent_agent` for a Claude Code
subagent's call). `/v1/magpie/usage` is the gateway summary alone.
`/v1/magpie/usage/requests?period=<period>&limit=1` returns the complete
totals and agent split, including calls read from the agents' own session
files, while returning one row. They answer only this machine, or another
with a gateway key; a key held to a budget, models or accounts sees its own
calls and routes alone, and is refused the quotas unless its owner lets it
see those of what it may use (`magpie gateway-key quotas <id> on`, #2216;
its own limit, and what holds it, is `GET /v1/magpie/limit`).
To keep a ledger of your own, read the requests as changes with `GET
/v1/magpie/usage/requests?cursor=start` (stable `id`s, the vendors' ids
under `original_ids`, `next_cursor`; `cursor=now` for what comes after).
Calls your app makes to its vendor itself can be reported with `POST
/v1/magpie/usage/requests` (one record or up to 5000 a post, in
`usage.jsonl`'s shape, each with a `rid`; past times are kept, so a
history can be backfilled). They show on the Usage page as reported, and
never count against a key's limit. [Connecting anything else](reference.md#connecting-anything-else)
has the details.

**Keep the user's providers.** Add magpie as one more provider (named
Magpie) beside the ones the user set up in your app, rather than replacing
them, so turning magpie off is picking another provider.

## 2. A row on the Agents page

The agents magpie lists (Claude Code, Codex, OpenCode, dsh, Alma, Cindy…)
are adapters in [`internal/agent`](../internal/agent), one file each,
listed in [`agents.go`](../internal/agent/agents.go). A row gets your
app's name and icon, shows when your app is installed, lets the user pick
its model (and reasoning) from magpie's catalog, follows the catalog as
providers change, and on disconnect puts back what your app had before.
There is no runtime registration: a row is added by a pull request to
this repository, and ships in the next release.

An adapter is an [`Agent`](../internal/agent/agent.go) value. What your
app offers decides its shape:

- **magpie edits your config file** (most adapters; [`fx.go`](../internal/agent/fx.go),
  [`empryo.go`](../internal/agent/empryo.go)). `Dir`, `Path` and `Bin` find
  the app; each `Field` (`model`, `effort`, …) has `Get`, `Set` and
  `Options`. Connecting adds a `magpie` provider at the gateway, keyed
  `magpie-<id>`, and sets your model to one of magpie's; `Set("")` (the
  agent's default) or `Unwire` takes magpie's entries out and restores
  what was there. Only the keys magpie sets are touched; the user's other
  settings, providers and comments stay. `Notice` says when your app must
  be restarted to see a change; `Sync` rewrites a model list your app keeps
  in a file rather than asking `/v1/models`.
- **Your app takes a provider only through its own import link, which the
  user confirms in your app** ([`cindy.go`](../internal/agent/cindy.go)).
  `Import` returns the link (`yourapp://provider/import?…` carrying the
  gateway's URL, the key `magpie-<id>` and the endpoints), the row's button
  opens it, and the user says yes once, in your app. `Added` reads,
  read-only, whether your app has magpie already. Leave `Added` nil if your
  app has no public status reader (as [Lody](../internal/agent/lody.go) does);
  the row then asks the user to confirm in your app without claiming an
  import status. magpie writes nothing of yours. This suits an app that keeps
  its providers in a database or encrypted.
- **Your app has a local API while it runs** (Alma, at `localhost:23001`;
  Shelley, on its Unix socket): magpie adds itself as a provider and sets the
  default model through it.

A pull request needs: the adapter and its registration, `UA` (what your
User-Agent begins with, lower-case) so Usage knows your calls, an icon in
`internal/gui/assets/icons`, tests that run under a temporary `HOME`
(connect, switch, disconnect restoring the original file), and a row in
the [Agents table](reference.md#agents). What helps us most is a stable,
documented config format or import link, and where your app keeps it on
each system.

## 3. Plugins

A plugin is an npm package magpie runs; the user installs it from
Settings → Plugins or with `magpie plugin add <package>`. There are two
kinds ([plugin guide](https://usemagpie.ai/docs/plugins)):

- **Provider plugins**, OpenCode's `auth` hook or a pi package: a new
  source of models, such as a subscription magpie doesn't sign in to
  itself. They sign in, list models and make requests.
- **Gateway middleware**: rewrites requests and replies as they pass
  (`onRequest`, `onAccount`, `onProvider`, `onEvent`, `onResponse`).

A plugin can't add a row to the Agents page or write another app's
config, so it is not how an app registers itself.

## What isn't there

- No API or link lets another app register itself as an agent, or install
  a plugin, without the user: plugins are installed in magpie by the user,
  and agent rows come from adapters in magpie's source.
- `magpie://import` links add a *provider* (a source of models, with its
  key), not an agent or an app; see [Import links](reference.md#import-links).
- `magpie://plugin?name=<npm package or github:owner/repo>` (and its web
  share link `https://usemagpie.ai/p/…`) and a plugin page's
  `magpie.openPlugin(name)` open the plugin's sheet in Plugins, where the
  user reads it and presses Install; neither installs it. See
  [Plugin links](reference.md#plugin-links).

Questions, or an adapter you'd like to discuss first: open an issue at
<https://github.com/yetone/magpie/issues> or ask on
[Discord](https://discord.gg/vGSnD3ZKQF).
