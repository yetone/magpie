package cli

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log"
	"maps"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/daemon"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/stats"
	"github.com/yetone/magpie/internal/termsafe"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

var amber = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#F2B544"})

const providerUsage = `usage:
  magpie providers                        list providers, keys and who uses them
  magpie presets                          list the vendors magpie knows out of the box
  magpie provider <id>                    show one provider and its models
  magpie provider show <id>               the same
  magpie provider add <preset> <key|->    add a preset vendor   e.g. magpie provider add deepseek sk-… (- reads the key from stdin)
                                          again, it adds another (deepseek-2); k=v pairs too: id, name, header.X-Foo
  magpie provider add <name> k=v…         add a custom vendor   k: url, anthropic, responses, gemini, decide, decisions, key, models, catalog, icon, header.X-Foo, balance, balance.path, balance.method, balance.token, models.url, media.url, media.api, list, search, user-agent,
                                          access.key, access.secret (a Volcengine access key, or a Tencent Cloud SecretId and SecretKey, for its plan's windows;
                                          on Amazon Bedrock an AWS access key, which signs requests in place of an API key),
                                          access.token (a temporary AWS access key's session token)
  magpie provider set <id> k=v…           change a provider's settings, with the same k=v pairs as add;
                                          quota.<name>.used=$data.month.used quota.<name>.limit=100
                                          quota.<name>.url=… quota.<name>.method=GET|POST quota.<name>.reset=…
                                          quota.<name>.period=day|week|month quota.<name>.models=a,b
                                          quota.<name>.stats=true quota.<name>.alert=80
                                          quota.<name>.expiring=sum(a.*.expiring) quota.<name>.expires=a.*.expires_at
                                          (an allowance the vendor keeps apart under this key; quota.<name>= with
                                          an empty value removes one)
                                          codex=as-sent sends Codex's Responses requests as Codex sent them
                                          (a relay that checks they are Codex's own), codex=default fits them;
                                          user-agent=agent, the default, sends the User-Agent the agent gave
                                          (pi, opencode…); user-agent=magpie sends magpie's in its place;
                                          compaction=native asks the provider Codex's own compaction and hands
                                          Codex its sealed item as it came (a Responses API, a ChatGPT account,
                                          Copilot), compaction=magpie, the default, has magpie summarise
                                          routing=smart|order|rotate|usage|pace|weight|free|fast|drain|pace-drain spreads
                                          requests over its keys or accounts (fast: the one that answered fastest lately
                                          first; drain: one until it is used up, then the next, never back to an earlier
                                          one; pace-drain: the one with the most left per hour until it renews, kept
                                          until it is used up, then picked again);
                                          prompt=as-written sends Antigravity the system prompt exactly as written;
                                          prompt=default, the default, rewords the lines Google answers with a
                                          false 429 (Codex's, Claude Code's, Hermes' old persona, oh-my-pi's)
                                          additional-tools=on sends a tool Claude Code's tool search loads to its
                                          Responses API where it was loaded (an additional_tools item, which
                                          keeps the cache); OpenAI's API and a ChatGPT (Codex) account do so by
                                          default; additional-tools=off puts it with the other tools,
                                          additional-tools=default is magpie's
                                          resolve.<host>=<IP>[,dns:<name>…] connects a host of its base URLs there
                                          (curl --resolve: the URL's name stays for TLS and Host); empty takes the
                                          host's out, resolve= clears them all
                                          image-files=off sends DeepSeek's API an agent's images inline on every
                                          turn; image-files=on, the default, uploads each once (for a day)
                                          and names it by its file id
                                          native-fetch=on lets DeepSeek's own Anthropic API read pages in search
                                          turns with DeepSeek's own web tools and Fetch API; native-fetch=off,
                                          the default, runs plain web search only
                                          flex=on asks Volcengine Ark's pay as you go at its Flex tier
                                          (service_tier flex, 在线推理（低优）) where a request names no tier;
                                          flex=off, the default, at Ark's default
                                          addresses=<url>[,<url>…], on a Remote magpie, its other addresses (the same
                                          computer through Tailscale, EasyTier…), and on a provider added with its
                                          own base URL, its backup base URLs, typed as the base URL is: a request
                                          goes to the one that last answered, and on to the next only when it
                                          takes no connection (an error or a 5xx answer stays); addresses= clears them
                                          upstream-providers=on, on a Remote magpie, names its models by the
                                          provider serving each there (Claude · Office › RelayA); off, the
                                          default, as that magpie's own list names them
                                          patience=2m keeps a request to it alone (not through a group) that long
                                          while it is busy or briefly rate limited, asking again after a pause
                                          (at most 4m); patience=off hands the agent the error at once;
                                          patience=default, 1m
                                          socket=auto sends its Responses turns over the Responses WebSocket,
                                          over HTTP when it can't, and over HTTP alone for 10m once the host
                                          refuses it; socket=on tries it every turn; socket=off sends them
                                          over HTTP alone; socket=default, auto on api.openai.com, else off
                                          errors=pass sends the agent its errors as the vendor sent them:
                                          asked once, nothing read into them, no other provider tried;
                                          errors=magpie, the default, has magpie handle them
                                          stream=only always asks the vendor streamed, gathering SSE into
                                          JSON when a client sends stream:false (for stream-only relays);
                                          stream=off asks the vendor for every reply whole, for a relay
                                          whose streams hang; stream=on, the default, follows the request
  magpie provider key <id> <key|->        change the API key (- or --stdin reads it from stdin, out of the shell's history)
  magpie provider keys <id> [add [key…|-]]   print every key, one a line, or add keys (as words,
                                          or one a line on stdin), to carry them to another magpie
  magpie provider icon <id> <file|name>   give a custom provider a picture (PNG, JPEG, SVG…) or a built-in icon
  magpie provider fallback <id> <provider/model>…   where requests go when it's out of quota or down (none clears)
  magpie provider models <id> [ids…]      fetch the vendor's model list, or choose which models to expose:
                                          ids… replace the list, +id adds one, -id takes one out, all: the default,
                                          none: serve none of them, its balance and usage still shown,
                                          best: only the newest of each family it lists (Opus 5.6 replaces 5.5 once listed; Bedrock serves both),
                                          free: only those it lists free, as they change (both fetch its list every 6h)
  magpie provider refresh <id>            fetch the vendor's model list again (as the app's Fetch models)
  magpie provider refresh-every <id> [6h|1d|off]
                                          have the gateway (magpie serve, the app) fetch the list again by itself
                                          once it is that old (at least 10m; off: only when asked)
  magpie provider auto-include <id> [rule…|none]
                                          rules over a model's id, in any case (a glob with *, e.g. 'gpt-*' '*claude*',
                                          or 're:…' a regular expression, where (?-i) makes case matter): the listed models one matches are exposed
                                          now, and each one a later fetch newly lists; picks are only added to
  magpie provider account-models <id> [account|key [ids…|all]]
                                          the models one account or key alone serves; all: every model the provider has
  magpie provider account-cap <id> [account [percent|off]]
                                          use a subscription account up to a share of each usage window (e.g. 70):
                                          at it, routing takes the account for used up until the window renews
  magpie provider account-cap <id> <account> --window <name> [percent|none|default]
                                          a share for one window alone (e.g. "5 hours" 50): none is no cap on it,
                                          default has it follow the account's cap
  magpie provider account-cap <id> <account> --window <name> pace|no-pace
                                          keep a window to its pace, with or without a share: past its first 5%,
                                          the account stops once it has used what is free so far, and goes on
                                          once more is: a window longer than a day frees an even share a day,
                                          unused shares stay free, a shorter one frees it as time goes by
                                          (no-pace: no longer)
  magpie provider account-cap <id> <account> --window <name> --amount <n|off>
                                          a fixed amount of a window counted in a unit (e.g. "Daily credits" 300),
                                          by the vendor's count, spending outside magpie included
  magpie provider account-cap <id> <account> --models <a,b|all>
                                          the models alone the account's caps stop: past a cap its other models
                                          go on (all: a cap stops every model)
  magpie provider pool <id> [--accounts a,b,… [--for 7d]] [--cap percent|off] [--stop on|off] [--careful on|off]
                                          a subscription's accounts as one pool: which are in use and in what order,
                                          each one's cap, --stop: answer 429 at the caps rather than go on to the
                                          fallbacks, --careful: read usage again near a cap, holding what can't be read,
                                          --for: the accounts left out are used again after that long (7d, 12h)
  magpie provider account-concurrency <id> [account|key [n|off|default]]
                                          how many requests one account or key has out at once, over every model,
                                          routing group and agent: its own, off for none, default for the provider's
  magpie provider spend-cap <id> [key [usd [day|month|total]|off]]
                                          how much an API key may spend, in USD as the Usage page prices its calls,
                                          a day (the default), a month or in all from now: at it, routing takes the
                                          key for used up and goes on to the other keys and the fallbacks
  magpie provider budget <id> [day|week|month <amount>|<n> tokens [--cache-reads]|tokens off|off]
                                          how much a provider of API keys may spend a day, a week or a month, every
                                          key and model together, in USD (or ¥) as the Usage page prices its calls,
                                          or how many tokens it may use (100m tokens: uncached input, output and
                                          cache writes; --cache-reads counts cache reads too), whoever asks: at one,
                                          routing skips the provider until that period renews
  magpie provider key-rate <id> [key [rate|default | factor <f>|default]]
                                          the price rate one API key bills at against the official price, as a relay
                                          bills its key groups apart (e.g. 0.5): the Usage page counts that key's calls
                                          at it; default has it bill at the provider's rate. factor multiplies a rate
                                          read from the relay (top-up rate) for that key, e.g. 1.5; default for none
  magpie provider endpoint-rate <id> [chat|responses|anthropic|gemini [rate|default]]
                                          the price rate one API of a provider bills at against the official price,
                                          as a router bills each maker's models apart (e.g. gemini 0.5): the Usage
                                          page counts calls on that API at it; default has it bill at the provider's
                                          rate. A key's own rate (key-rate) stands over it
  magpie provider key-balance <id> [key [usd|¥cny|off] [--refill monthly[:day]|weekly[:mon…sun]|daily|off] [--expiring amount@yyyy-mm-dd|off]… [--expiring-remove [amount@]yyyy-mm-dd]…]
                                          the balance on an API key whose vendor tells none, typed from its own page
                                          in USD or in yuan (¥100): the Usage page shows it less what magpie prices the
                                          key's calls at since; with --refill it is whole again each month or week;
                                          --expiring adds credit that counts through a day and is spent first
                                          (each one a grant, the soonest spent first; off takes every one off)
  magpie provider key-balance-token <id> <key> <token|-> [user-id] | <id> <key> off
                                          the access token (and new-api user ID) of the account an API key is of,
                                          where the provider's balance token is another account's: that key's balance
                                          is asked with them. - keeps the saved token; off asks it as the provider says
  magpie provider key-access-key <id> <key> <access-key-id> <secret|-> | <id> <key> off
                                          the Volcengine AccessKey ID and Secret of the account an API key is of,
                                          where the provider's access key is another account's: that key's plan usage
                                          is read with them, on a card of its own. - keeps the saved Secret; off reads
                                          it with the provider's
  magpie provider account-weight <id> [account [n|default]]
                                          a subscription account's share of the requests with routing=weight:
                                          one weighing 3 takes three for each one weighing 1 takes (default 1)
  magpie provider queue <id> [length [seconds] | refuse]
                                          how many may wait for each account or key past its limit, and how long;
                                          past either a request is turned away with a 429 (0: no bound). refuse
                                          queues none: past the limit a request goes to the next account, key or
                                          member at once, else is turned away with a 429
  magpie provider rpm <id> [n|off]        how many requests each account or key sends the vendor in any minute;
                                          one more waits for room, up to 2 minutes, then is turned away with a 429
  magpie provider window <id> [<n> <time>|off]
                                          how many requests each account or key sends the vendor in any 30m, 5h or
                                          2d (up to 7d); past them the next account serves, or none does until the
                                          first of them is that old (a 429)
  magpie provider sessions <id> [n|off]   how many conversations each account or key serves at once; a new one
                                          past them goes to the next account, idle 30 minutes frees one
  magpie provider first-token <id> [seconds|off]
                                          how long a streamed reply may take to begin before the next account or key
                                          is asked; the last is asked again once, then waited for (off: the group's, or none)
  magpie provider at-once <id> [n|off|default]
                                          how many of its accounts or keys take requests at the same time, the first
                                          in the list; the next takes over when one runs out or fails (off: no limit,
                                          default: what its plugin says)
  magpie provider quota-rest <id> [30m|6h|7d|until 08:00|until 00:00+08:00|default]
                                          how long a key sits out once the vendor says it is out of its allowance
                                          without saying when it is back (default: 15 minutes; at most 8 days),
                                          or until the time of day a daily allowance comes back, on this
                                          computer's clock or at the vendor's offset from UTC
  magpie provider rest-cap <id> [1m|30m|6h|1d|off|default]
                                          the most a key or account sits out while it keeps failing or being
                                          rate limited, its rest doubling each time from a minute (default:
                                          10 minutes for a failure, 30 for a rate limit; at most 8 days);
                                          off: one that fails without saying why (a relay's 5xx) doesn't
                                          rest at all, while out of quota, its key refused or rate limited
                                          still rests it
  magpie provider agents <id> [all|<agent>,…]
                                          the agents that alone may use it (claude,codex; magpie for magpie's
                                          own requests), or all: another agent isn't shown its models, and a
                                          request of its for one goes to the model's fallbacks or is refused
  magpie provider limit-rest <id> [both|quota|never]
                                          what sets a key or account aside: out of quota or rate limited
                                          (both, the default), only once its quota is used up, so a 429 with
                                          quota left doesn't, or never; for a provider you added or a plugin's
  magpie provider limit-rest-cap <id> [5m|30m|2h|1d|default]
                                          the most a key or account sits out once the vendor says it is out of
                                          quota or credit or rate limited, a reset time it names included
                                          (default: as long as the vendor says)
  magpie provider retry-in-place <id> yes|no
                                          no: the last one left isn't asked again after a 429, a busy moment
                                          or a dropped connection; the agent is told at once (default: yes)
  magpie provider retries <id> [count=0..10|default] [on=<codes>|default] [pass=<codes>|default]
                                          how many times a failed request is asked again, at which status
                                          codes (429, 500-599), and which go to the agent at once; default:
                                          as in Settings (#10287)
  magpie provider listed <id> [yes|no|ungrouped]
                                          no: its models serve only through routing groups, not in the list;
                                          ungrouped: one leaves an agent's list only while a routing group in
                                          that list has it (default: yes; without a value, how it is now)
  magpie provider this-device <id> yes|no
                                          yes: kept on this computer; sync neither sends it out nor lets
                                          another computer's copy replace or remove it
  magpie provider report-agents <id> yes|no
                                          a Remote magpie: yes lists this computer's connected agents and the
                                          models they are set to on its Agents page (default: no)
  magpie provider off|on <id>             switch it off (kept, but no agent or request uses it), or on again
  magpie provider off <id> --for 1h       switch it off for a while (1h, 1d, 7d, 30d), then on again by itself
  magpie provider test <id> [--as codex|claude-code] [model…]
                                          send a tiny request through each endpoint, or to each model;
                                          --as asks it as that agent does, for a relay that serves only it
  magpie provider rm <id>                 remove a provider

  e.g. magpie provider add "My Relay" url=https://relay.example.com/v1 key=sk-…
       magpie provider add "Own Claude" anthropic=https://gw.example.com key=sk-… catalog=anthropic
       magpie provider add "My Relay" url=https://relay.example.com/v1 key=sk-… header.X-Org-Id=acme
       magpie provider add remote-magpie sk-magpie-… url=http://192.168.1.20:3425 id=office
                                   (another computer's magpie, shared on its network: its models and routing
                                    groups as office/…, each request sent on in the API the agent spoke)
       magpie provider add bailian-decision sk-… workspace=<workspace id>   (or region= ap-southeast-1, us-east-1, eu-central-1,
                                    ap-northeast-1 or cn-hongkong for that region's workspace, or token-plan with an sk-sp- key)
       magpie provider add bailian-token-plan sk-sp-…   (Bailian's Token Plan: its chat models, and its decision model for routing groups;
                                    qwen-token-plan is the Qwen AI platform's, qwen-decision its pay-as-you-go decision model)
       magpie provider add qwencloud sk-ws-… region=us-east-1   (Qwen Cloud, Alibaba's international platform, pay as you go;
                                    qwencloud-token-plan sk-sp-… is its Token Plan)
       magpie provider add google-vertex project=my-project impersonate=vertex@my-project.iam.gserviceaccount.com
                                   (Google Vertex AI in your Google Cloud project, with no key: signed with gcloud's
                                    Application Default Credentials (gcloud auth application-default login) unless
                                    credentials=<file> names another, a service account key too; impersonate= needs
                                    roles/iam.serviceAccountTokenCreator on that account; location= global (the
                                    default), us, eu or a region such as us-central1; set changes them, empty clears)
       magpie provider add google-vertex AQ.Ab8R…   (Vertex AI express mode: an API key, no project or gcloud; Gemini
                                    models only. project= beside it asks that project's address with the key;
                                    url=https://my-proxy.example.com asks a gateway that answers as Vertex AI does)
       magpie provider add "My Decider" decide=https://decide.example.com/v1 key=sk-… models=my-decision-model
                                   (a System One API, POST …/systemone: it routes groups, its models are never an agent's)
       magpie provider set my-relay decisions=https://api.openai.com/v1
                                   (OpenAI's Decisions API, POST …/decisions, asked there with its key, chat staying at
                                    its url; decisions= alone asks it where chat goes again)
       magpie provider add anthropic sk-… id=anthropic-ws2 name="Anthropic WS2" header.anthropic-workspace-id=wrkspc_…
       magpie provider set my-relay models.url=https://relay.example.com/api/models catalog=
       magpie provider set my-relay media.url=https://relay.example.com/v3 media.api=ark
                                   (its images and videos at /v3 in Volcengine Ark's format, chat at its url)
       magpie provider set volcengine list=off models=ep-20261108-abcde
                                   (its model list is never asked for: only the models given by id are served)
       magpie provider set my-relay resolve.relay.example.com=10.0.0.5,dns:gw.corp.example
                                   (Advanced › Connect to: connects to 10.0.0.5, then gw.corp.example's
                                    address, while TLS and Host still say relay.example.com)
       magpie provider set office addresses=http://100.101.2.3:3425,http://10.144.0.2:3425
                                   (Advanced › Other addresses: the office magpie through Tailscale and
                                    EasyTier, asked when its own address takes no connection)
       magpie provider set my-relay addresses=https://backup.relay.example.com/v1
                                   (Advanced › Other addresses: the relay's backup, asked at the same paths
                                    when its base URL takes no connection)
       magpie provider set my-relay search=yes
                                   (the relay answers Claude Code's WebSearch and Codex's web search itself, web_search
                                    and web.run's /alpha/search: those go to it as sent, not through magpie's search)
       magpie provider add lmstudio address=http://192.168.1.5:1234
       magpie provider set lmstudio address=192.168.1.5:1234
                                   (Ollama, LM Studio, oMLX, MLX-Serve, llama.cpp, GPUStack, Strata or Magnitude on
                                    another port or computer: each of its URLs moves there, keeping its path; address=
                                    alone puts it back at the default)
       magpie provider set ollama unmasked=yes
                                   (Settings' redaction leaves its requests as written, at any address: your call,
                                    so mind a relay that passes them on to a vendor; a subscription or a plugin's
                                    provider too, whose vendor gets them so; never another magpie)
       magpie provider set local-model replay-reasoning=on
                                   (a Chat upstream gets a conversation's reasoning_content back, for a local
                                    or relayed thinking model whose host and model aren't known to want it;
                                    turns that carry no reasoning are not filled with a space)
       magpie provider set claude fallback-for-others=no
                                   (no other model's fallback, nor a routing group's next after one:
                                    a local model that is down or full doesn't send its requests on to it)
       magpie provider set modelscope free=yes
                                   (every model of it counts as free, so a Free first routing spends it before
                                    paid ones, as a free daily quota; prices and Usage's costs stay as listed)
       magpie provider set my-relay billing=plan
                                   (marks it on a plan, or billing=payg pay as you go, on Providers and Routing;
                                    billing=auto goes back to magpie's reading of its endpoints)
       magpie provider set 100milionseek max-images=8 max-images.gemini-3-flash=10
                                   (the most images one request to it may carry, counted over the whole
                                    conversation: past it the oldest are left out, each replaced by a line
                                    of text, the latest message's images kept; max-images.<model> for one
                                    of its models; 0 or empty clears it)
       magpie provider set my-relay image-size=1024
                                   (every image of a request to it, the whole conversation's, fitted to 1024 px
                                    on its long edge and written again smaller before it is sent; an image at
                                    a URL, or one that wouldn't come out smaller, goes as it came;
                                    image-size=off, the default, sends them as they came)
       magpie provider add "My Relay" url=https://relay.example.com/v1 key=sk-… balance=https://relay.example.com/api/usage/token balance.path='$data.total_available / 500000'
       magpie provider set my-relay balance.path='(1 - credits.monthlyCredits / 70) %'
       magpie provider set my-relay balance.path='剩余: $left; 重置: quota.resetsAt@'
                                   (a part ending in "@" is a time, not an amount: Unix seconds or milliseconds, or a date, shown as its date)
       magpie provider set my-relay balance.method=POST
                                   (a balance endpoint that answers only a POST: asked with no body)
       magpie provider set my-relay balance=https://relay.example.com/api/user/self balance.path='$data.quota / 500000' balance.token=<access token> header.New-Api-User=<user id>
                                   (a new-api relay's whole account: its access token and user id, from its personal settings)
                                   (balance.path: where the amount is in the reply, or a sum of those with + - * / and
                                    brackets; $ or ¥ in front adds the sign, % after it shows a percent of 1;
                                    several go apart by ; each with a label: '5h: a.used / a.cap %; $credits.left';
                                    a list's items are a.*.used, or a[status=active].used for those that match,
                                    in sum() max() min() count(): 'sum(a.*.used) / sum(a.*.cap) %'; one the reply
                                    hasn't shows — and the others still show)
       magpie provider set my-relay context=272k context.gpt-6=1m
                                   (context: how long a request agents are told the models take, over what the
                                    vendor or models.dev says; context.<model> for one of them; empty clears)
       magpie provider set opencode-go family=ocgo
       magpie provider set my-relay id=relay   (renames it: groups and agents on my-relay/… move to relay/…)
                                   (family: a tag for which agents are shown its models, see magpie visible)`

// firstKeyShown is p's first key as magpie providers shows it: by the
// name the user gave it (KeyShown), the mask muted beside it, else masked.
func firstKeyShown(p provider.Provider) string {
	if p.KeyName == "" {
		return muted.Render(provider.Mask(p.Key))
	}
	return provider.KeyShown(p.KeyName, p.Key) + " " + muted.Render(provider.Mask(p.Key))
}

// keyColumn is what magpie providers says of p's key or account.
func keyColumn(p provider.Provider) string {
	switch {
	case p.Off:
		return faint.Render("○ switched off")
	case p.Account != nil && signedOut(p):
		// every account in use refused: listed to be signed in again,
		// as the app's row says, never "signed in"
		return amber.Render("○ "+p.AccountShown(p.Account.User)+" is signed out") + muted.Render(" · sign in again")
	case p.Account != nil:
		return green.Render("●") + " " + muted.Render("signed in as "+p.AccountShown(p.Account.User))
	case p.IsVertex() && !p.Ready():
		// no project an address can be made of (providers.json edited
		// by hand): nothing is asked, as the app's row says
		return amber.Render("○ needs a project or an API key")
	case p.IsVertex() && p.Key != "":
		return green.Render("●") + " " + firstKeyShown(p)
	case p.IsVertex():
		// no key: a token minted from the user's Google credentials,
		// traded for a service account's when it impersonates one
		who := "Google credentials"
		if p.Vertex != nil && p.Vertex.Impersonate != "" {
			who += " as " + p.Vertex.Impersonate
		}
		return green.Render("●") + " " + muted.Render(who)
	case p.Key != "":
		return green.Render("●") + " " + firstKeyShown(p)
	case p.Ready():
		return green.Render("●") + " " + muted.Render("no key needed")
	default:
		return amber.Render("○ no key")
	}
}

// signedOut is Provider.SignedOut, for a test to stand in for.
var signedOut = func(p provider.Provider) bool { return p.SignedOut() }

// providers: `magpie providers`
func providers() error {
	all := provider.All()
	// a providers.json that can't be read is not "no providers yet": what
	// is listed is then the signed-in accounts alone, and it ends in why
	bad := provider.FileError()
	if len(all) == 0 && len(provider.Excluded()) == 0 {
		if bad != nil {
			return bad
		}
		fmt.Println(muted.Render("no providers yet ·"), "magpie provider add deepseek sk-…", muted.Render("· magpie presets lists the vendors"))
		return nil
	}
	uses := usesByProvider()
	type row struct{ name, id, host, key, models, uses string }
	var rows []row
	w := [5]int{}
	for _, p := range all {
		r := row{name: bold.Render(p.Shown()), id: muted.Render(p.ID), host: p.Host()}
		if p.Preset == "" && p.Account == nil {
			r.name += " " + faint.Render("custom")
		}
		r.key = keyColumn(p)
		n := len(p.Exposed())
		if t, ok := p.Listed(); ok {
			r.models = fmt.Sprintf("%d of %d models", n, len(p.Available())) + muted.Render(" · fetched "+ago(t))
		} else {
			r.models = fmt.Sprintf("%d models", n)
		}
		if u := uses[p.ID]; len(u) > 0 {
			r.uses = green.Render("← " + strings.Join(u, ", "))
		}
		if p.Off {
			// the user's own switch, kept as they set it: how to undo it
			// is said beside it, never done for them
			r.uses = strings.TrimSpace(muted.Render("magpie provider on "+p.ID) + "  " + r.uses)
		}
		if e := p.ListError(); e != "" {
			r.uses += amber.Render("  ! couldn't list its models: " + e)
		}
		if len(p.Fallback) > 0 {
			r.uses += muted.Render("  ⤷ " + strings.Join(p.Fallback, " → "))
		}
		for i, s := range []string{r.name, r.id, r.host, r.key, r.models} {
			w[i] = max(w[i], lipgloss.Width(s))
		}
		rows = append(rows, r)
	}
	for _, r := range rows {
		fmt.Printf("  %s  %s  %s  %s  %s  %s\n", pad(r.name, w[0]), pad(r.id, w[1]), pad(r.host, w[2]), pad(r.key, w[3]), pad(r.models, w[4]), r.uses)
	}
	for _, x := range provider.Excluded() {
		name := x.Agent
		if x.Name != "" {
			name = x.Name
		} else if a, err := agent.Find(x.Agent); err == nil {
			name = a.Name
		}
		fmt.Println()
		if x.SignedOut {
			fmt.Println(" ", amber.Render("!"), name+"'s saved accounts are not offered: "+x.Why)
			continue
		}
		back := ""
		if x.Provider != "" {
			back = " · magpie provider add " + x.Provider + " brings it back"
		}
		fmt.Println(" ", muted.Render(name+" is signed in but not offered: "+x.Why+back))
	}
	return bad
}

// usesByProvider maps provider ids to the agents currently routed to them.
func usesByProvider() map[string][]string {
	out := map[string][]string{}
	for _, a := range agent.Detected() {
		if len(a.Fields) == 0 {
			continue
		}
		v := a.Fields[0].Get()
		v = strings.TrimPrefix(v, "magpie/")
		if provider.IsGroupRef(v) {
			continue // a routing group, of no one provider
		}
		if pid, _, ok := strings.Cut(v, "/"); ok {
			out[pid] = append(out[pid], a.Name)
		}
	}
	return out
}

// presets: `magpie presets`
func presets() error {
	have := map[string]bool{}
	for _, p := range provider.All() {
		have[p.ID], have[p.Preset] = true, true
	}
	kind := provider.Kind("")
	// partners first, as the app lists them: their heading says they pay
	all := []provider.PresetDef{}
	var shown []string
	for _, pa := range provider.PartnersNow(3 * time.Second) {
		all = append(all, pa.PresetDef)
		shown = append(shown, pa.ID)
	}
	provider.CountPartner(provider.PartnerShown, shown...)
	provider.NoticePartners(shown...)
	for _, pr := range append(all, provider.Presets()...) {
		if pr.Kind != kind {
			kind = pr.Kind
			fmt.Println(faint.Render("  " + map[provider.Kind]string{provider.KindPartner: "partners (sponsors)", provider.KindVendor: "vendors", provider.KindRelay: "relays", provider.KindLocal: "local", provider.KindRemote: "another computer's magpie"}[kind]))
		}
		name := bold.Render(pr.Name)
		if pr.Sponsored && pr.Kind != provider.KindPartner {
			name += " " + faint.Render("sponsored")
		}
		state := muted.Render("magpie provider add " + pr.ID + " <key>")
		if pr.NoKey {
			state = muted.Render("magpie provider add " + pr.ID)
		}
		if pr.ID == provider.VertexPreset {
			state = muted.Render("magpie provider add " + pr.ID + " project=<project id>")
		}
		if have[pr.ID] {
			state = green.Render("✓ added")
		}
		fmt.Printf("  %s  %s  %s\n", pad(name, 28), pad(muted.Render(pr.ID), 14), state)
	}
	return nil
}

// models: `magpie models [<agent>]` — the catalog every agent sees, or the
// one agent is shown and what is kept from it
func models(args []string) error {
	entries := provider.Catalog()
	bad := provider.FileError() // as in providers: said, not "no models yet"
	var hidden []provider.Entry
	agentID := ""
	v1 := advertisedURL() + "/v1"
	if len(args) > 0 {
		q := strings.TrimPrefix(args[0], "--agent=")
		if q == "--agent" && len(args) > 1 {
			q = args[1]
		}
		a, err := agent.Find(q)
		if err != nil {
			return err
		}
		agentID = a.ID
		v1 = a.V1(advertisedURL()) // the address magpie writes it (#10853)
		entries, hidden = provider.CatalogFor(agentID)
	}
	if _, only := provider.PickedModels(agentID); len(entries) == 0 && len(hidden) > 0 && len(provider.KeptEntries(agentID)) == len(hidden) {
		fmt.Println(amber.Render("!"), agentID, "is shown none of them: every provider is kept to other agents", muted.Render("· magpie provider agents <id> all"))
	} else if len(entries) == 0 && agentID != "" && only {
		fmt.Println(amber.Render("!"), agentID, "is shown none of them: it is shown only the models picked for it, and none is", muted.Render("· tick some in its list on the Agents page, or magpie visible "+agentID+" --show-new"))
	} else if len(entries) == 0 && agentID != "" {
		names, _ := provider.VisibleTo(agentID)
		fmt.Println(amber.Render("!"), agentID, "is shown none of them: nothing is in", strings.Join(names, ", "), muted.Render("· magpie visible "+agentID+" all shows it every model"))
	} else if len(entries) == 0 && bad != nil {
		return bad
	} else if len(entries) == 0 {
		fmt.Println(muted.Render("no models yet · add a provider first:"), "magpie provider add deepseek sk-…")
		return nil
	}
	w := 0
	for _, e := range entries {
		w = max(w, len(e.ID))
	}
	// turned off for every agent on the Gateway page: still served, through
	// a routing group or a request that names it
	off := provider.AgentsOff()
	last := ""
	for _, e := range entries {
		head, name := e.Provider.ID, e.Provider.Shown()
		if e.Group != "" {
			head, name = provider.GroupPrefix, "Routing groups"
		}
		if head != last {
			last = head
			fmt.Println(faint.Render("  " + name))
		}
		line := "  " + pad(e.ID, w)
		if e.Name != "" && e.Name != e.Model {
			line += "  " + muted.Render(e.Name)
		}
		if len(e.Efforts) > 0 {
			line += faint.Render("  " + strings.Join(e.Efforts, "/"))
		}
		if agentID == "" && off[e.ID] {
			line += faint.Render("  off for agents")
		}
		fmt.Println(line)
	}
	if agentID != "" {
		explainHidden(agentID, hidden)
	}
	// the models a provider's list has that it doesn't expose, which a
	// group naming one finds "not served" (MOMO on Discord: 35 of 37)
	for _, p := range provider.All() {
		if !p.On() || p.Unlisted || p.ServesNone() {
			continue
		}
		if ids, why := notExposed(p); len(ids) > 0 {
			fmt.Println(faint.Render("  "+p.Name+": "+plural(len(ids), "more model")+" in its list, not exposed ("+why+"): ") + muted.Render(listSome(ids, 6)))
			fmt.Println(faint.Render("    magpie provider models " + p.ID + " +<model> exposes one"))
		}
	}
	fmt.Println(faint.Render("  " + v1))
	return bad
}

// notExposed are the models p's list has that it doesn't expose, and why:
// the user picked others, or no picks and the list is longer than magpie
// exposes by default.
func notExposed(p provider.Provider) ([]string, string) {
	shown := map[string]bool{}
	for _, m := range p.Exposed() {
		shown[m.ID] = true
	}
	var out []string
	for _, m := range p.Available() {
		if !shown[m.ID] {
			out = append(out, m.ID)
		}
	}
	why := "not picked"
	if away := p.PicksAway(); len(away) > 0 {
		why = "only " + listSome(away, 6) + " picked, not in its list now"
	} else if !p.Picking() && p.BestInFamily {
		why = "best in family: an older one of its family"
		// a family past the first 48 is left out whole (#9871,
		// provider's bestMany)
		if len(shown) >= 48 && len(p.BestOf(p.Available())) > len(shown) {
			why += fmt.Sprintf(", or past the first %d", len(shown))
		}
	} else if !p.Picking() && p.FreeOnly {
		why = "free only: not listed free"
	} else if !p.Picking() {
		why = fmt.Sprintf("none picked, so only the first %d", len(shown))
	}
	return out, why
}

// listSome is ids joined, the first n of them and how many more.
func listSome(ids []string, n int) string {
	if len(ids) > n {
		return strings.Join(ids[:n], ", ") + fmt.Sprintf(" … %d more", len(ids)-n)
	}
	return strings.Join(ids, ", ")
}

// providerCmd: `magpie provider <verb> …`
func providerCmd(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("%s", providerUsage)
	}
	verb, rest := args[1], args[2:]
	switch verb {
	case "show":
		if len(rest) == 0 {
			p, err := provider.Find(verb)
			if err != nil {
				return err
			}
			return showProvider(*p)
		}
		if len(rest) != 1 {
			return fmt.Errorf("magpie provider show <id>")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		return showProvider(*p)
	case "add":
		return addProvider(rest)
	case "set":
		// the same k=v pairs as add, on a provider already here
		if len(rest) < 2 {
			return fmt.Errorf("magpie provider set <id> k=v…\n\n%s", providerUsage)
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		// id= renames it: the rest is saved under the id it has, then the
		// groups and agents on its models move to the new one
		from := p.ID
		before := *p
		if err := applyPairs(p, rest[1:]); err != nil {
			return err
		}
		to := strings.ToLower(strings.TrimSpace(p.ID))
		p.ID = from
		// models= is picks the user makes now, from the list as it is,
		// though they are the ones saved before (provider.SavePicks)
		save := provider.Save
		if slices.ContainsFunc(rest[1:], func(kv string) bool { return strings.HasPrefix(kv, "models=") }) {
			save = provider.SavePicks
		}
		var groupsByModel map[string][]string
		if !slices.Equal(before.Models, p.Models) {
			groupsByModel = routingGroupsByModel(before.ID)
		}
		if err := save(*p); err != nil {
			return err
		}
		if to != from {
			moved, err := agent.RenameProvider(from, to)
			if err != nil {
				return err
			}
			p.ID = to
			if len(moved) > 0 {
				fmt.Println(green.Render("✓"), strings.Join(moved, ", "), "moved to", to+"/…")
			}
		}
		fmt.Println(green.Render("✓"), "saved", p.Name, muted.Render("("+p.ID+")"))
		if !slices.Equal(before.Models, p.Models) {
			// models= replaces the picks, as provider models does
			printPicksChange(before, *p, nil, groupsByModel)
			if err := joinPicks(*p, &before); err != nil {
				return err
			}
		}
		return nil
	case "key":
		if len(rest) != 2 {
			return fmt.Errorf("magpie provider key <id> <key | ->")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		key, err := keyArg(rest[1], "magpie provider key <id> <key | ->")
		if err != nil {
			return err
		}
		p.Key = key
		if err := provider.Save(*p); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), p.Name, "key", muted.Render(provider.Mask(p.Key)))
		return nil
	case "icon":
		if len(rest) != 2 {
			return fmt.Errorf("magpie provider icon <id> <picture file | built-in name | \"\">")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		if p.Account != nil || p.Preset != "" {
			return fmt.Errorf("%s has its own icon; only a custom provider takes one", p.Name)
		}
		p.Icon = rest[1]
		if err := applyPairs(p, []string{"icon=" + rest[1]}); err != nil {
			return err
		}
		if p.Icon == "" {
			p.Icon = "generic"
		}
		if err := provider.Save(*p); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), p.Name, "icon", muted.Render(p.Icon))
		return nil
	case "fallback":
		// where requests go when this provider is out of quota, rate
		// limited or down; "none" clears the list
		if len(rest) < 1 {
			return fmt.Errorf("magpie provider fallback <id> [provider/model… | group/<id>… | none]")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		if len(rest) > 1 {
			p.Fallback = nil
			if !(len(rest) == 2 && rest[1] == "none") {
				for _, id := range rest[1:] {
					// a routing group's id ("group/<id>") resolves too: the
					// gateway sends the request through the group
					if _, _, ok := provider.Resolve(id); !ok {
						return fmt.Errorf("magpie knows no model or group %q (magpie models lists them)", id)
					}
					p.Fallback = append(p.Fallback, id)
				}
			}
			if err := provider.Save(*p); err != nil {
				return err
			}
			if p, err = provider.Find(p.ID); err != nil {
				return err
			}
		}
		if len(p.Fallback) == 0 {
			fmt.Println(p.Name, muted.Render("has no fallback · magpie provider fallback "+p.ID+" <provider/model>…"))
			return nil
		}
		fmt.Println(green.Render("✓"), p.Name, "falls back to", strings.Join(p.Fallback, muted.Render(" → ")),
			muted.Render("· when out of quota, rate limited or down"))
		return nil
	case "rm", "remove", "delete":
		if len(rest) != 1 {
			return fmt.Errorf("magpie provider rm <id>")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		moved, err := agent.Reseat(func() error { return provider.Delete(p.ID) })
		if err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), "removed", p.Name)
		printMoved(moved)
		return nil
	case "test":
		// with models named, a request to each of them; else one per endpoint
		// --as codex|claude-code, anywhere after test: asked as that agent asks
		as := ""
		for i := 0; i < len(rest); i++ {
			if v, ok := strings.CutPrefix(rest[i], "--as="); ok {
				as, rest = v, slices.Delete(slices.Clone(rest), i, i+1)
				i--
			} else if rest[i] == "--as" && i+1 < len(rest) {
				as, rest = rest[i+1], slices.Delete(slices.Clone(rest), i, i+2)
				i--
			}
		}
		if len(rest) < 1 {
			return fmt.Errorf("magpie provider test <id> [--as codex|claude-code] [model…]")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		res, wait := p.Test, 30*time.Second
		if models := rest[1:]; len(models) > 0 {
			res, wait = func(ctx context.Context) []provider.Result { return p.TestModels(ctx, models) }, 90*time.Second
		}
		ctx, cancel := context.WithTimeout(provider.TestAs(context.Background(), as), wait)
		defer cancel()
		ok := true
		for _, r := range res(ctx) {
			if r.OK {
				fmt.Printf("  %s %-10s %s\n", green.Render("✓"), r.Protocol, muted.Render(fmt.Sprintf("%d ms · %s", r.Millis, r.Model)))
			} else {
				ok = false
				msg := r.Error
				if r.Status != 0 {
					msg = fmt.Sprintf("%d · %s", r.Status, r.Error)
				}
				if len(rest) > 1 {
					msg = r.Model + " · " + msg
				}
				fmt.Printf("  %s %-10s %s\n", amber.Render("✗"), r.Protocol, msg)
			}
		}
		if !ok {
			// through Main's exit, which ends the plugin host the test
			// started (#7146)
			return exitError{code: 1}
		}
		return nil
	case "account-models", "account-model":
		return accountModelsCmd(rest)
	case "account-cap", "account-caps":
		return accountCapCmd(rest)
	case "pool":
		return poolCmd(rest)
	case "account-concurrency", "account-limit":
		return accountConcurrencyCmd(rest)
	case "key-balance", "key-balances":
		return keyBalanceCmd(rest)
	case "key-balance-token":
		return keyBalanceTokenCmd(rest)
	case "key-access-key":
		return keyAccessKeyCmd(rest)
	case "spend-cap", "spend-caps":
		return spendCapCmd(rest)
	case "budget", "budgets":
		return budgetCmd(rest)
	case "key-rate", "key-rates":
		return keyRateCmd(rest)
	case "endpoint-rate", "endpoint-rates":
		return endpointRateCmd(rest)
	case "keys":
		return keysCmd(rest, os.Stdin, os.Stdout)
	case "account-weight", "account-weights":
		return accountWeightCmd(rest)
	case "queue":
		return queueCmd(rest)
	case "rpm":
		return rpmCmd(rest)
	case "window":
		return windowCmd(rest)
	case "sessions":
		return sessionLimitCmd(rest)
	case "first-token":
		return firstTokenCmd(rest)
	case "at-once", "accounts-at-once":
		return atOnceCmd(rest)
	case "refresh-every":
		return refreshEveryCmd(rest)
	case "auto-include":
		return autoIncludeCmd(rest)
	case "quota-rest":
		return quotaRestCmd(rest)
	case "rest-cap":
		return restCapCmd(rest)
	case "agents":
		return onlyAgentsCmd(rest)
	case "limit-rest":
		return limitRestCmd(rest)
	case "limit-rest-cap":
		return limitRestCapCmd(rest)
	case "retry-in-place":
		// no: the last one left isn't asked again after a 429, a busy
		// moment or a dropped connection (provider.RetryInPlaceOff, #1421)
		if len(rest) != 2 || (rest[1] != "yes" && rest[1] != "no") {
			return fmt.Errorf("magpie provider retry-in-place <id> yes|no")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		p.RetryInPlaceOff = rest[1] == "no"
		if err := provider.Save(*p); err != nil {
			return err
		}
		if p.RetryInPlaceOff {
			fmt.Printf("%s · the last one left isn't asked again in place: a 429, a busy moment or a dropped connection goes to the agent at once\n", p.Name)
		} else {
			fmt.Printf("%s · the last one left is asked again in place after a 429, a busy moment or a dropped connection (magpie's own)\n", p.Name)
		}
		return nil
	case "retries":
		return retriesCmd(rest)
	case "listed":
		// no: the provider's models leave the list agents see and serve
		// only through the routing groups they are in; ungrouped: only those
		// in a group the list has do (#2105)
		if len(rest) != 1 && (len(rest) != 2 || !slices.Contains([]string{"yes", "no", "ungrouped"}, rest[1])) {
			return fmt.Errorf("magpie provider listed <id> yes|no|ungrouped")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		if len(rest) == 2 {
			p.Unlisted, p.HideGrouped = rest[1] == "no", rest[1] == "ungrouped"
			if err := provider.Save(*p); err != nil {
				return err
			}
		}
		said := "its models are listed"
		switch {
		case p.Unlisted:
			said = "serves only through routing groups"
		case p.HideGrouped:
			said = "its models are listed, but for those a listed routing group has"
		}
		if len(rest) == 1 {
			fmt.Println(p.Name, "·", said)
		} else {
			fmt.Println(green.Render("✓"), p.Name, muted.Render(said))
		}
		return nil
	case "this-device":
		// yes: sync neither sends the provider out nor lets another
		// computer's copy replace or remove it (treydtw on X)
		if len(rest) != 2 || (rest[1] != "yes" && rest[1] != "no") {
			return fmt.Errorf("magpie provider this-device <id> yes|no")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		if err := provider.SetThisDevice(p.ID, rest[1] == "yes"); err != nil {
			return err
		}
		if rest[1] == "yes" {
			fmt.Println(green.Render("✓"), p.Name, muted.Render("stays on this device: sync doesn't send it out or change it"))
		} else {
			fmt.Println(green.Render("✓"), p.Name, muted.Render("syncs with your other computers"))
		}
		return nil
	case "report-agents":
		// yes: this computer's connected agents, and the models they are
		// set to, are told to the Remote magpie for its Agents page
		// (#8318; AGI_on_the_way on X: a server with no window has no
		// other way to turn it on)
		if len(rest) != 2 || (rest[1] != "yes" && rest[1] != "no") {
			return fmt.Errorf("magpie provider report-agents <id> yes|no")
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		if !p.IsRemoteMagpie() {
			return fmt.Errorf("%s is no Remote magpie: only another magpie lists this computer's agents", p.Name)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*provider.RemoteAgentReportWait)
		defer cancel()
		if rest[1] == "no" {
			if err := agent.StopReportingAgents(ctx, p.ID); err != nil {
				fmt.Println(green.Render("✓"), p.Name, muted.Render("no longer told this computer's agents; it couldn't be told to forget them: "+err.Error()))
				return nil
			}
			fmt.Println(green.Render("✓"), p.Name, muted.Render("no longer lists this computer's agents"))
			return nil
		}
		agent.SetReportAgents(p.ID, true)
		if err := agent.ReportAgentsNow(ctx, p.ID); err != nil {
			fmt.Println(green.Render("✓"), p.Name, muted.Render("will list this computer's agents once magpie serve runs and reaches it; now: "+err.Error()))
			return nil
		}
		fmt.Println(green.Render("✓"), p.Name, muted.Render("lists this computer's agents on its Agents page"))
		return nil
	case "off", "on":
		// off: kept with its keys, but agents are given none of its
		// models and no request goes to it; with --for, for that long,
		// then on again by itself (KaCli Core H on Discord)
		const offUsage = "magpie provider off <id> [--for 1h|1d|7d|30d], or magpie provider on <id>"
		var offFor time.Duration
		var err error
		switch {
		case len(rest) == 1:
		case verb == "off" && len(rest) == 3 && rest[1] == "--for":
			if offFor, err = parseOffFor(rest[2], offUsage); err != nil {
				return err
			}
		case verb == "off" && len(rest) == 2 && strings.HasPrefix(rest[1], "--for="):
			if offFor, err = parseOffFor(strings.TrimPrefix(rest[1], "--for="), offUsage); err != nil {
				return err
			}
		default:
			return errors.New(offUsage)
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		moved, err := agent.Reseat(func() error {
			if offFor > 0 {
				return provider.SetOffFor(p.ID, time.Now().Add(offFor))
			}
			return provider.SetOff(p.ID, verb == "off")
		})
		if err != nil {
			return err
		}
		defer printMoved(moved)
		if offFor > 0 {
			fmt.Println(green.Render("✓"), p.Name, muted.Render("is switched off until "+time.Now().Add(offFor).Format("Jan 2 15:04")+", then on again by itself"))
		} else if verb == "off" {
			fmt.Println(green.Render("✓"), p.Name, muted.Render("is switched off: agents are given none of its models"))
		} else {
			fmt.Println(green.Render("✓"), p.Name, muted.Render("is switched on"))
		}
		return nil
	case "models", "refresh", "fetch":
		if len(rest) < 1 {
			return fmt.Errorf("magpie provider %s <id> [model ids to expose…]", verb)
		}
		p, err := provider.Find(rest[0])
		if err != nil {
			return err
		}
		if len(rest) > 1 && verb != "models" {
			return fmt.Errorf("magpie provider %s <id> fetches its list · magpie provider models <id> <ids…> picks from it", verb)
		}
		if len(rest) > 1 {
			before := *p
			// none: no model served at all, the provider kept for its
			// balance and usage (#1818); best: the newest of each family
			// the vendor lists (Best in family); free: the models it lists
			// free (Free only); all is the vendor's list again
			none := len(rest) == 2 && rest[1] == "none"
			best := len(rest) == 2 && rest[1] == "best"
			free := len(rest) == 2 && rest[1] == "free"
			picks, err := editPicks(*p, rest[1:])
			if none || best || free {
				picks, err = nil, nil
			}
			if err != nil {
				return err
			}
			groupsByModel := routingGroupsByModel(p.ID)
			p.Models, p.NoModels, p.BestInFamily, p.FreeOnly = picks, none, best, free
			if len(picks) == 0 {
				p.DropAway() // all asks for the list, not for the picks it lacks now
			}
			p.ByHand = append(p.ByHand, namedPicks(p.ID, picks, rest[1:])...)
			if err := provider.Save(*p); err != nil {
				return err
			}
			printPicksChange(before, *p, rest[1:], groupsByModel)
			if err := joinPicks(*p, &before); err != nil {
				return err
			}
			return showProvider(*p)
		}
		ctx, cancel := context.WithTimeout(plugin.UserRefresh(context.Background()), 30*time.Second)
		defer cancel()
		before, had := p.ListedIDs()
		ctx, keys := provider.CountKeysRead(ctx)
		ms, dropped, taken, err := p.RefetchTaking(ctx)
		if err != nil {
			// a Remote magpie not connected to: what to check there
			return provider.WithRemoteReachHint(*p, err)
		}
		// and how the list differs from the one before (chen on Discord)
		said := []any{green.Render("✓"), len(ms), "models from", fetchedFrom(*p)}
		if q, err := provider.Find(p.ID); err == nil {
			if c := listChangeNote(q.ListChangeSince(before, had)); c != "" {
				said = append(said, muted.Render("· "+c))
			}
		}
		fmt.Println(said...)
		if keys.Unread > 0 {
			fmt.Println(amber.Render("!"), keysUnread(keys.Unread, keys.Keys, keys.Err))
		}
		if len(taken) > 0 {
			fmt.Println(green.Render("+"), "newly listed, taken by its auto-include rules:", strings.Join(taken, ", "))
		}
		if len(dropped) > 0 {
			fmt.Println(amber.Render("!"), "gone from its list, so no longer picked:", strings.Join(dropped, ", "))
		}
		if q, err := provider.Find(p.ID); err == nil {
			p = q // without the picks just dropped
		}
		return showProvider(*p)
	}
	// `magpie provider <id>`
	p, err := provider.Find(verb)
	if err != nil {
		return err
	}
	return showProvider(*p)
}

// addProvider: `magpie provider add <preset> [key]` or `magpie provider add <name> k=v…`
func addProvider(rest []string) error {
	if len(rest) == 0 {
		return fmt.Errorf("magpie provider add <preset> <key>   or   magpie provider add <name> k=v…\n\n%s", providerUsage)
	}
	if len(rest) == 1 && slices.ContainsFunc(provider.Excluded(), func(x provider.Exclusion) bool { return x.Provider == strings.ToLower(rest[0]) }) {
		// a signed-in account the user removed comes back with its picks
		if err := provider.ShowAccount(strings.ToLower(rest[0])); err != nil {
			return err
		}
		return announce(strings.ToLower(rest[0]))
	}
	var p provider.Provider
	if pr, err := provider.FromPreset(strings.ToLower(rest[0])); err == nil {
		p = pr
		if len(rest) > 1 && !strings.Contains(rest[1], "=") {
			key, err := keyArg(rest[1], fmt.Sprintf("magpie provider add %s <key | ->", rest[0]))
			if err != nil {
				return err
			}
			p.Key = key
			rest = rest[2:]
		} else {
			rest = rest[1:]
		}
	} else {
		if strings.HasPrefix(rest[0], "-") {
			return fmt.Errorf("magpie provider add <preset> <key>   or   magpie provider add <name> k=v…\n\n%s", providerUsage)
		}
		p = provider.Provider{Name: rest[0]}
		rest = rest[1:]
	}
	if err := applyPairs(&p, rest); err != nil {
		return err
	}
	// adding a preset that is already here adds another of it (deepseek-2),
	// for another key or another header, rather than replacing the first
	id, err := provider.Add(p)
	if err != nil && p.IsVertex() && (p.Vertex == nil || strings.TrimSpace(p.Vertex.Project) == "") {
		// the pair that gives the project, which Save's words don't name
		return fmt.Errorf("%w · magpie provider add %s project=<your Google Cloud project's id>, or give an API key", err, p.Preset)
	}
	if err != nil {
		return err
	}
	return announce(id)
}

// keyArg resolves a CLI key argument: "-" or "--stdin" reads one key from
// stdin, and any other leading-"-" flag is rejected with usage.
func keyArg(v, usage string) (string, error) {
	if v == "-" || v == "--stdin" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			return "", err
		}
		s := strings.TrimSpace(string(b))
		if s == "" {
			return "", fmt.Errorf("no key came on stdin")
		}
		return s, nil
	}
	// a flag is never a key (--help, --bogus)
	if strings.HasPrefix(v, "-") {
		return "", fmt.Errorf("%s is a flag, not a key: nothing was changed\n\nusage: %s", v, usage)
	}
	return v, nil
}

// saveNew saves a provider the user just added, then asks the vendor for
// its models.
func saveNew(p provider.Provider) error {
	if err := provider.Save(p); err != nil {
		return err
	}
	id := p.ID
	if _, err := provider.Find(id); err != nil {
		id = p.Name
	}
	return announce(id)
}

// joinPicks ticks p's models picked since before for the agents shown
// only their picks that take a provider's in (eiyuuzaki2333 on X), and
// says which.
func joinPicks(p provider.Provider, before *provider.Provider) error {
	if q, err := provider.Find(p.ID); err == nil {
		p = *q // as saved: a remote magpie's pick its list dropped is set aside (goneKeptAside)
	}
	joined, err := provider.JoinPicks(p, before)
	if err != nil {
		return err
	}
	if len(joined) > 0 {
		fmt.Println(green.Render("✓"), "picked for", strings.Join(joined, ", "), "too")
	}
	return nil
}

// announce says a provider was added and asks the vendor for its models.
func announce(id string) error {
	saved, err := provider.Find(id)
	if err != nil {
		return err
	}
	fmt.Println(green.Render("✓"), "added", saved.Name, muted.Render("("+saved.ID+")"))
	if err := joinPicks(*saved, nil); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if saved.ListsOff() {
		// its list is never asked for: the models given by id are its
	} else if ms, err := saved.Fetch(ctx); err == nil {
		fmt.Println(green.Render("✓"), len(ms), "models from", fetchedFrom(*saved))
	} else if !saved.DecideOnly() {
		// the URLs asked and what they said; the base stays as given,
		// and a Remote magpie not connected to says what to check on
		// its computer (provider's remote_reach.go)
		fmt.Println(amber.Render("!"), muted.Render(provider.WithRemoteReachHint(*saved, err).Error()))
	}
	if saved.IsRemoteMagpie() {
		addedRemote(saved.ID)
	}
	n := len(saved.Exposed())
	if saved.DecideOnly() {
		fmt.Println("  it routes groups: magpie group set <id> effort=auto classifier="+saved.ID+"/"+saved.Jev(),
			muted.Render("· or a rule's intent=…"))
		return nil
	}
	if n == 0 {
		fmt.Println(amber.Render("!"), "no models exposed yet ·", "magpie provider models", saved.ID, "<ids…>")
	} else {
		fmt.Printf("  %d models in the catalog · %s\n", n, muted.Render("magpie models"))
	}
	return nil
}

// addedRemote: a Remote magpie just added with a key that may use all of
// it, the user's own hub, takes its MCP servers, skills and prompts, as
// the app's editor does (library.AddedRemote, starballl on X).
func addedRemote(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	mcp, shared := library.AddedRemote(ctx, id, true, true)
	cancel()
	if mcp {
		fmt.Println(green.Render("✓"), "its MCP servers are in the Library")
	}
	if !shared {
		return
	}
	ctx, cancel = context.WithTimeout(context.Background(), 2*provider.RemoteLibraryWait)
	defer cancel()
	if r, err := library.UseRemoteLibrary(ctx, id); err != nil {
		fmt.Println(amber.Render("!"), "its skills and prompts:", muted.Render(err.Error()))
	} else {
		fmt.Println(green.Render("✓"), "its skills and prompts are in the Library", muted.Render(fmt.Sprintf("(%d)", len(r.Added))))
	}
}

func showProvider(p provider.Provider) error { return showProviderAsking(p, true) }

// showProviderAsking is showProvider; with ask false (an import not yet
// confirmed) the balance query is named, not asked: nothing goes out with
// the key before the user says yes.
func showProviderAsking(p provider.Provider, ask bool) error {
	kv := func(k, v string) {
		// a plugin's provider is reached through the plugin, not a URL
		if v != "" && !strings.HasPrefix(v, "plugin://") {
			// v may hold a vendor's or plugin's words (the account's
			// plan): it can't drive the terminal
			fmt.Printf("  %s %s\n", muted.Render(pad(k, 10)), termsafe.Frame(v))
		}
	}
	name := bold.Render(p.Shown()) + muted.Render("  "+p.ID)
	if p.Preset == "" && p.Account == nil {
		name += faint.Render("  custom")
	}
	fmt.Println(" ", name)
	kv("chat", p.Chat)
	kv("responses", p.Responses)
	kv("anthropic", p.Anthropic)
	kv("gemini", p.Gemini)
	if p.Decide != p.Chat {
		kv("decide", p.Decide)
	}
	kv("decisions", p.Decisions)
	if p.Searches {
		kv("search", "by itself"+muted.Render("  a client's web search goes to it as sent"))
	}
	if p.NativeFetch {
		kv("native-fetch", "on"+muted.Render("  DeepSeek search turns read pages with DeepSeek's own web tools and Fetch API"))
	}
	if p.PassesErrors() {
		kv("errors", "pass"+muted.Render("  sent to the agent as the vendor sent them, asked once"))
	}
	if p.AsksWhole() {
		kv("stream", "off"+muted.Render("  replies asked whole and streamed to the agent"))
	} else if p.AsksStreamOnly() {
		kv("stream", "only"+muted.Render("  non-streaming requests asked streamed and gathered into JSON"))
	}
	if len(p.OnlyAgents) > 0 {
		kv("agents", strings.Join(p.OnlyAgents, ", ")+muted.Render("  no other agent may use it"))
	}
	if v := p.LimitRests(); v != provider.LimitRestBoth {
		kv("limit-rest", v+muted.Render("  "+limitRestSaid(v)))
	}
	if p.MagpieUserAgent {
		kv("user-agent", "magpie's"+muted.Render("  not the one the agent gave"))
	}
	if p.Unredacted {
		why := "  Settings' redaction leaves its requests as written"
		if !p.SkipsRedaction() {
			why = "  but masked: no address"
		}
		kv("unmasked", "yes"+muted.Render(why))
	}
	if p.ReplayReasoning {
		kv("replay-reasoning", "on"+muted.Render("  a Chat upstream gets the history's reasoning_content back; turns without reasoning stay without it"))
	}
	if p.NoStandIn {
		kv("fallback-for-others", "no"+muted.Render("  never takes another model's request"))
	}
	if p.ImageSide > 0 {
		kv("image-size", fmt.Sprintf("%d px", p.ImageSide)+muted.Render("  each image is fitted to it and written again smaller before it is sent"))
	}
	if len(p.MaxImages) > 0 {
		kv("max-images", maxImagesText(p.MaxImages)+muted.Render("  a request past it has its oldest images left out"))
	}
	switch b := p.BillingKind(); {
	case b == "":
	case p.Billing != "":
		kv("billing", billingWord(b)+muted.Render("  by your word"))
	default:
		kv("billing", billingWord(b))
	}
	if p.CountFree {
		kv("free", "yes"+muted.Render("  counted free by Free first and Cheapest routing; prices and Usage's costs stay as listed"))
	}
	if p.NativeCompaction {
		kv("compaction", "native"+muted.Render("  Codex's own, sealed by the key or account that answers it"))
	}
	if p.Socket != "" {
		kv("socket", p.Socket)
	} else if p.SocketByDefault() {
		kv("socket", "auto (default)")
	}
	switch {
	case p.Account != nil:
		who := p.AccountShown(p.Account.User)
		if p.Account.Plan != "" {
			who += muted.Render("  " + p.Account.Plan)
		}
		from := p.Account.Agent + "'s own sign-in"
		if p.IsPlugin() {
			from = p.Name + "'s sign-in"
			if provider.PluginServes(p.ID) {
				from = p.ID + "'s own sign-in" // as the built-in said
			}
		}
		kv("account", who+muted.Render("  from "+from))
	case p.IsVertex():
		// no key: where its requests go, and the Google credentials that
		// sign them
		v := provider.Vertex{}
		if p.Vertex != nil {
			v = *p.Vertex
		}
		project := v.Project
		if !p.Ready() {
			project = amber.Render(cmp.Or(project, "not set")) + muted.Render("  magpie provider set "+p.ID+" project=…")
		}
		if p.Key != "" {
			// an API key: express mode, or the project's address
			kv("key", firstKeyShown(p))
			if v.BaseURL != "" {
				kv("url", v.BaseURL)
			}
			if p.VertexExpress() {
				kv("mode", "express: Gemini models, no project")
				break
			}
		}
		kv("project", project)
		kv("location", v.Location)
		creds := v.Credentials
		if creds == "" {
			creds = "gcloud's Application Default Credentials" + muted.Render("  gcloud auth application-default login")
		}
		kv("signs with", creds)
		kv("as", v.Impersonate)
	case p.Key != "":
		kv("key", firstKeyShown(p))
	case p.Ready():
		kv("key", muted.Render("none needed"))
	default:
		kv("key", amber.Render("not set")+muted.Render("  magpie provider key "+p.ID+" …"))
	}
	kv("catalog", p.Catalog)
	kv("website", p.Website)
	kv("keys", p.KeysURL)
	if !ask {
		if u, field := provider.BalanceQuery(p); u != "" {
			if p.BalanceMethod != "" {
				u = strings.ToUpper(p.BalanceMethod) + " " + u
			}
			kv("balance", u+" "+muted.Render(field+"  asked once added"))
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	if !ask {
		cancel()
	} else if amount, untold, ok, err := provider.BalanceUntold(ctx, p); ok {
		from := ""
		// where it was asked: a panel's key query when its account query
		// has no token left to ask with
		if u, field := provider.BalanceQuery(p); u != "" {
			if p.BalanceMethod != "" {
				u = strings.ToUpper(p.BalanceMethod) + " " + u
			}
			from = muted.Render("  from " + u + " " + field)
		}
		if err != nil {
			kv("balance", amber.Render("unavailable")+muted.Render("  "+err.Error())+from)
		} else {
			// what the vendor's API leaves out, as the card says it:
			// "(grants not included)"
			shown := bold.Render(amount)
			if len(untold) > 0 {
				shown += muted.Render(" (" + provider.SplitWords(untold) + ")")
			}
			kv("balance", shown+from)
		}
	}
	cancel()
	for _, g := range p.QuotaGroups {
		kv("quota", quotaGroupText(g))
	}
	for _, k := range slices.Sorted(maps.Keys(p.Headers)) {
		kv("header", k+": "+muted.Render(p.Headers[k]))
	}
	for _, h := range slices.Sorted(maps.Keys(p.Resolve)) {
		kv("connect", h+muted.Render(" → ")+strings.Join(p.Resolve[h], ", "))
	}
	if d := p.RefreshInterval(); d > 0 {
		kv("refresh", "every "+p.RefreshSchedule()+muted.Render("  the gateway fetches its list by itself"))
	}
	if len(p.AutoInclude) > 0 {
		kv("include", strings.Join(p.AutoInclude, " ")+muted.Render("  newly listed models these match are exposed"))
	}
	ms := p.Exposed()
	src := "models.dev"
	if t, ok := p.Listed(); ok {
		src = fetchedFrom(p) + " · fetched " + ago(t)
	}
	kv("models", fmt.Sprintf("%d exposed of %d %s", len(ms), len(p.Available()), muted.Render("from "+src)))
	if ids, why := notExposed(p); len(ids) > 0 {
		kv("not shown", fmt.Sprintf("%s %s", listSome(ids, 8), muted.Render("· "+why+" · magpie provider models "+p.ID+" +<model> exposes one")))
	}
	names := p.ModelNames()
	for i, m := range ms {
		if i == 12 {
			fmt.Println(faint.Render(fmt.Sprintf("             … %d more", len(ms)-12)))
			break
		}
		line := "             " + p.ID + "/" + m.ID
		if n, ok := names[m.ID]; ok {
			m.Name = n
		}
		if m.Name != "" && m.Name != m.ID {
			line += muted.Render("  " + m.Name)
		}
		fmt.Println(line)
	}
	if u := usesByProvider()[p.ID]; len(u) > 0 {
		kv("used by", green.Render(strings.Join(u, ", ")))
	}
	return nil
}

// atAddress moves p's URLs to addr (provider.AtAddress). A provider
// saved with none, the gateway taking its preset's, is moved from the
// preset's; an empty addr puts a local server's back at its preset's.
func atAddress(p *provider.Provider, addr string) error {
	pr := provider.Preset(p.Preset)
	if pr != nil && pr.Kind != provider.KindLocal {
		pr = nil
	}
	if pr != nil && (strings.TrimSpace(addr) == "" || p.Chat+p.Responses+p.Anthropic+p.Decide == "") {
		p.Chat, p.Responses, p.Anthropic, p.Decide = pr.Chat, pr.Responses, pr.Anthropic, pr.Decide
	}
	if strings.TrimSpace(addr) == "" {
		if pr == nil {
			return fmt.Errorf("address= needs an address, such as http://192.168.1.5:1234")
		}
		return nil
	}
	if p.Chat+p.Responses+p.Anthropic+p.Decide == "" {
		return fmt.Errorf("%s has no URL to move: url= gives its base URL", cmp.Or(p.Name, p.ID))
	}
	return p.AtAddress(addr)
}

func applyPairs(p *provider.Provider, pairs []string) error {
	workspace := ""
	quotaEdits := map[string]quotaGroupEdit{}
	compactionSet, decisionsSet := false, false
	for _, kv := range pairs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return fmt.Errorf("expected key=value, got %q\n\n%s", kv, providerUsage)
		}
		if p.IsVertex() && slices.Contains([]string{"url", "baseurl"}, strings.ToLower(k)) {
			// an API key's gateway: Google's token never goes there, so
			// it is kept only with a key (Save says so)
			x := provider.Vertex{}
			if p.Vertex != nil {
				x = *p.Vertex
			}
			x.BaseURL = strings.TrimSpace(v)
			p.Vertex = &x
			continue
		}
		if p.IsVertex() && slices.Contains([]string{"chat", "openai", "responses", "anthropic", "gemini", "decide", "decisions", "media.url", "address"}, strings.ToLower(k)) {
			// asked only at the address its project and location make, so
			// that its Google token goes nowhere else: one given here, any
			// that Save clears for Vertex AI, would be dropped without a
			// word (gaudimla, #11134)
			return fmt.Errorf("%s is asked at its Google Cloud project's own address (project= and location= say where), or at url= with an API key", p.Name)
		}
		if len(k) > len("quota.") && strings.EqualFold(k[:len("quota.")], "quota.") {
			if err := setQuotaGroupPair(p, k[len("quota."):], v, quotaEdits); err != nil {
				return err
			}
			continue
		}
		switch strings.ToLower(k) {
		case "id":
			p.ID = v
		case "name":
			// a subscription keeps its vendor's name beside the one it is
			// shown under
			if p.Account != nil {
				p.DisplayName = v
			} else {
				p.Name = v
			}
		case "url", "chat", "openai":
			p.Chat = v
		case "responses":
			p.Responses = v
		case "address":
			// a local server (Ollama, LM Studio, oMLX …) on another port
			// or computer: every URL it has moves there, each API keeping
			// its path, as the window's Server address does
			if err := atAddress(p, v); err != nil {
				return err
			}
		case "anthropic":
			p.Anthropic = v
		case "gemini":
			// a Gemini API's base (…/v1beta), Google's or one that
			// answers as it does (#1346)
			p.Gemini = v
		case "decide":
			// a System One root (…/systemone is asked under it): the
			// provider routes groups, its models any name (#647)
			p.Decide = v
		case "decisions":
			// where OpenAI's Decisions API is asked with its key, apart
			// from Chat's (#5749, #11134); empty is where Chat goes
			p.Decisions = v
			decisionsSet = strings.TrimSpace(v) != ""
		case "workspace":
			workspace = strings.TrimSpace(v)
		case "project", "location", "credentials", "impersonate":
			// Google Vertex AI's project and location, and the Google
			// credentials that sign its requests in place of a key; empty
			// clears one, and location= is global again
			if !p.IsVertex() {
				return fmt.Errorf("%s= is Google Vertex AI's, and %s isn't Vertex AI", strings.ToLower(k), p.Name)
			}
			x := provider.Vertex{}
			if p.Vertex != nil {
				x = *p.Vertex
			}
			switch v = strings.TrimSpace(v); strings.ToLower(k) {
			case "project":
				x.Project = v
			case "location":
				x.Location = v
			case "credentials":
				// a file named from where the command runs: the gateway,
				// which runs nowhere in particular, needs its full path
				if v != "" && !filepath.IsAbs(v) && !strings.HasPrefix(v, "~") {
					if abs, err := filepath.Abs(v); err == nil {
						v = abs
					}
				}
				x.Credentials = v
			default:
				x.Impersonate = v
			}
			p.Vertex = &x
		case "region", "plan":
			pr := provider.Preset(p.Preset)
			if p.IsVertex() {
				// what Google Cloud calls a region is Vertex AI's location
				return fmt.Errorf("%s has no regions or plans to pick: location= says where it is asked (global, us, eu or a region such as us-central1)", p.Name)
			}
			if pr == nil || len(pr.Regions) == 0 {
				return fmt.Errorf("%s has no regions or plans to pick", p.Name)
			}
			var ids []string
			for _, r := range pr.Regions {
				ids = append(ids, r.ID)
			}
			id := provider.RegionID(p.Preset, v)
			i := slices.IndexFunc(pr.Regions, func(r provider.Region) bool { return strings.EqualFold(r.ID, id) })
			if i < 0 {
				return fmt.Errorf("%s=%s: %s's are %s", k, v, pr.Name, strings.Join(ids, ", "))
			}
			r := pr.Regions[i]
			p.Chat, p.Responses, p.Anthropic, p.Decide = r.Chat, r.Responses, r.Anthropic, r.Decide
			if r.KeysURL != "" {
				p.KeysURL = r.KeysURL
			}
		case "key":
			p.Key = v
		case "catalog":
			p.Catalog = v
		case "models":
			if p.Models = splitIDs(v, nil); len(p.Models) == 0 {
				p.DropAway()
			}
			p.ByHand = append(p.ByHand, p.Models...) // named here, listed or not
		case "website":
			p.Website = v
		case "keys":
			p.KeysURL = v
		case "balance":
			p.BalanceURL = v
		case "balance.path":
			p.BalancePath = v
		case "balance.method":
			// GET (the default) or POST, for an endpoint that answers
			// only a POST (#2368)
			switch strings.ToUpper(strings.TrimSpace(v)) {
			case "GET", "":
				p.BalanceMethod = ""
			case "POST":
				p.BalanceMethod = "POST"
			default:
				return fmt.Errorf("balance.method=GET|POST, not %q", v)
			}
		case "balance.token":
			p.BalanceToken = v
		case "access.key":
			// a Volcengine account's access key, which Ark tells its
			// Coding or Agent Plan's windows to (#1427), a Tencent Cloud
			// SecretId, which TokenHub tells Token Plan 企业版's usage to
			// (#1574), or an AWS access key, which signs Bedrock's
			// requests (#7687)
			p.AccessKeyID = v
		case "access.secret":
			p.SecretAccessKey = v
		case "access.token":
			// a temporary AWS access key's session token (#7687)
			p.SessionToken = v
		case "models.url":
			p.ModelsURL = v
		case "media.url":
			// where its images and videos APIs are, apart from chat
			// (chenxiang on Discord: Ark's at /v3, chat at /v1)
			p.MediaURL = v
		case "media.api":
			// the format they are asked in: auto, openai or ark
			if a := provider.MediaAPIOf(v); a != "" || strings.EqualFold(strings.TrimSpace(v), "auto") || strings.TrimSpace(v) == "" {
				p.MediaAPI = a
			} else {
				return fmt.Errorf("media.api=auto|openai|ark, not %q", v)
			}
		case "list":
			// off: the vendor's model list is never asked for, and only
			// the models given by id are served (axelburks on Discord)
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "off", "no":
				p.ListOff = true
			case "on", "yes", "":
				p.ListOff = false
			default:
				return fmt.Errorf("list=on|off, not %q", v)
			}
		case "codex":
			// as-sent: Codex's requests go to it as Codex sent them, for
			// a relay that checks they are Codex's own (#1758)
			switch strings.ToLower(v) {
			case "as-sent", "yes", "on":
				p.CodexAsSent = true
			case "default", "no", "off":
				p.CodexAsSent = false
			default:
				return fmt.Errorf("codex=as-sent|default, not %q", v)
			}
		case "image-files":
			// off: DeepSeek's own API is sent an agent's images inline on
			// every turn, not uploaded once and named by file id (#5407)
			switch strings.ToLower(v) {
			case "off", "no", "inline":
				p.ImageFilesOff = true
			case "on", "yes", "default":
				p.ImageFilesOff = false
			default:
				return fmt.Errorf("image-files=on|off, not %q", v)
			}
		case "native-fetch":
			// on: DeepSeek's own Anthropic API reads pages in search turns
			// with DeepSeek's own web tools and Fetch API
			switch strings.ToLower(v) {
			case "on", "yes":
				p.NativeFetch = true
			case "off", "no", "default":
				p.NativeFetch = false
			default:
				return fmt.Errorf("native-fetch=on|off, not %q", v)
			}
		case "flex":
			// on: Ark's pay as you go asked at its Flex tier (ark_flex.go)
			switch strings.ToLower(v) {
			case "on", "yes":
				p.Flex = true
			case "off", "no", "default":
				p.Flex = false
			default:
				return fmt.Errorf("flex=on|off, not %q", v)
			}
		case "addresses":
			// a Remote magpie's other addresses (Provider.Addresses,
			// evjohnicu on X), or the backup base URLs of a provider added
			// with a base URL of the user's own (acezan on Discord); empty
			// clears them. A preset's, a subscription's and a plugin's
			// address is its vendor's.
			if p.Account != nil || p.IsVertex() || p.Preset != "" && !p.IsRemoteMagpie() {
				return fmt.Errorf("addresses are a Remote magpie's or a provider's added with its own base URL; %s is neither", p.ID)
			}
			p.Addresses = strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' })
		case "upstream-providers":
			// on: a Remote magpie's models named by the provider serving
			// each there (Provider.UpstreamProviders, lcc580 on X)
			if !p.IsRemoteMagpie() {
				return fmt.Errorf("upstream-providers is a Remote magpie's; %s is not one", p.ID)
			}
			switch strings.ToLower(v) {
			case "on", "yes":
				p.UpstreamProviders = true
			case "off", "no", "default":
				p.UpstreamProviders = false
			default:
				return fmt.Errorf("upstream-providers=on|off, not %q", v)
			}
		case "prompt":
			// as-written: Antigravity's subscription is sent the system
			// prompt exactly as the agent wrote it, the lines Google turns
			// away with a 429 included; default rewords those lines
			// (Provider.PromptAsWritten)
			switch strings.ToLower(v) {
			case "as-written", "as-sent", "on", "yes":
				p.PromptAsWritten = true
			case "default", "no", "off":
				p.PromptAsWritten = false
			default:
				return fmt.Errorf("prompt=as-written|default, not %q", v)
			}
		case "additional-tools":
			// on: a tool an Anthropic client's tool search loads goes to
			// the provider's Responses API in an additional_tools item
			// where it was loaded, which keeps the cached prefix (#2660);
			// off: in the tools, where magpie's default sends the item
			// (OpenAI's API, a ChatGPT account, #4738); default: magpie's
			switch strings.ToLower(v) {
			case "on", "yes":
				p.AdditionalTools, p.AdditionalToolsOff = true, false
			case "off", "no":
				p.AdditionalTools, p.AdditionalToolsOff = false, true
			case "default":
				p.AdditionalTools, p.AdditionalToolsOff = false, false
			default:
				return fmt.Errorf("additional-tools=on|off|default, not %q", v)
			}
		case "socket":
			// its Responses turns over the Responses WebSocket magpie
			// speaks to chatgpt.com (#5781): auto leaves a host that
			// refuses it to HTTP for a while, on tries it every turn
			s, ok := provider.ParseSocket(v)
			if !ok {
				return fmt.Errorf("socket=auto|on|off|default, not %q", v)
			}
			p.Socket = s
		case "patience":
			// how long a request to the provider alone is kept while it
			// is busy, as a group's Patience (zoecats on Discord)
			n, err := patienceArg(v)
			if err != nil {
				return err
			}
			p.Patience = n
		case "errors":
			// pass: its errors go to the agent as the vendor sent them,
			// asked once, nothing inferred, no other provider tried and
			// none rested for (ne9ko9 on Discord); magpie: handled by
			// magpie, the default
			var on bool
			switch strings.ToLower(v) {
			case "pass", "pass-through", "passthrough", "on", "yes":
				on = true
			case "magpie", "default", "off", "no":
			default:
				return fmt.Errorf("errors=pass|magpie, not %q", v)
			}
			if on && !p.TakesPassErrors() {
				return fmt.Errorf("%s isn't a provider with an API key; errors= is for one", p.Name)
			}
			p.PassErrors = on
		case "stream":
			// only: always ask upstream streamed and gather SSE into JSON
			// for non-streaming requests (#10980, okerivy); off: every
			// reply asked whole and streamed to the agent (Jacknam23118929
			// on X); on/default: follow the request
			var off, only bool
			switch strings.ToLower(v) {
			case "off", "whole", "no":
				off = true
			case "only", "stream-only", "always":
				only = true
			case "on", "default", "yes":
			default:
				return fmt.Errorf("stream=on|only|off, not %q", v)
			}
			if (off || only) && !p.TakesStreamOff() {
				return fmt.Errorf("%s isn't a provider with an API key; stream= is for one", p.Name)
			}
			p.StreamOff = off
			p.StreamOnly = only
		case "user-agent", "ua":
			// agent, the default: a request goes with the User-Agent the
			// agent that sent it gave (#1851); magpie: magpie's own. A
			// header.User-Agent the user set stands over both
			var on bool
			switch strings.ToLower(v) {
			case "agent", "pass", "yes", "on":
				on = true
			case "magpie", "default", "no", "off":
			default:
				return fmt.Errorf("user-agent=agent|magpie, not %q", v)
			}
			if on && p.Account != nil {
				return fmt.Errorf("%s signs in as its own client, which sends the User-Agent it does; user-agent= is for a provider with an API key", p.Name)
			}
			// an account goes as its own client either way
			p.MagpieUserAgent = !on && p.Account == nil
		case "search":
			// yes: the vendor searches the web by itself, a web search a
			// client offers going to it as it was sent, Codex's web.run
			// (/alpha/search) too (a relay in front of Anthropic's or
			// OpenAI's API; YIXIE233 on X)
			if v != "yes" && v != "no" {
				return fmt.Errorf("search=yes|no, not %q", v)
			}
			p.Searches = v == "yes"
		case "compaction":
			compactionSet = true
			// native: Codex's compaction_trigger goes to the provider as
			// Codex sent it, its sealed compaction back to Codex as it
			// came (#1099); magpie: magpie's summary, the default
			switch strings.ToLower(v) {
			case "native", "yes", "on":
				p.NativeCompaction = true
			case "magpie", "default", "no", "off":
				p.NativeCompaction = false
			default:
				return fmt.Errorf("compaction=native|magpie, not %q", v)
			}
		case "unmasked":
			// yes: the provider gets the requests as written, unmasked by
			// Settings' redaction (lc, AcMilan on Discord): the user's word
			// at any address, a subscription's or a plugin's provider's too
			// (isee1_1), another magpie's too, which then masks by its own
			// settings (provider.SkipsRedaction)
			if v != "yes" && v != "no" {
				return fmt.Errorf("unmasked=yes|no, not %q", v)
			}
			p.Unredacted = v == "yes"
		case "replay-reasoning", "replayreasoning":
			// on: a Chat upstream gets the history's reasoning_content
			// back even when its host and model aren't known to want it
			// (provider.ReplayReasoning); a tool turn with no reasoning
			// still goes without one
			switch strings.ToLower(v) {
			case "on", "yes":
				p.ReplayReasoning = true
			case "off", "no", "default":
				p.ReplayReasoning = false
			default:
				return fmt.Errorf("replay-reasoning=on|off, not %q", v)
			}
		case "image-size", "imagesize":
			// the long edge every image of a request to it is fitted to
			// before it is sent (loved0ln on X), off for as they came
			switch n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), "px")); {
			case strings.EqualFold(v, "off") || v == "" || err == nil && n == 0:
				p.ImageSide = 0
			case err != nil || n < provider.ImageSideLeast || n > provider.ImageSideMost:
				return fmt.Errorf("image-size: off or a long edge in pixels from %d to %d, not %q", provider.ImageSideLeast, provider.ImageSideMost, v)
			default:
				p.ImageSide = n
			}
		case "max-images", "maximages":
			// how many images one request to it may carry (#6849:
			// 100milionseek and Coarena take 8 and refuse the ninth, and
			// the count is over the whole conversation); past it the
			// oldest ones are left out, the latest message's kept
			if err := setMaxImages(p, "*", v); err != nil {
				return err
			}
		case "fallback-for-others":
			// no: never a fallback for another model, nor a routing
			// group's next after one (sonnnnnnnnnnnna on X: a local
			// uncensored model's request reaching a vendor that bans for
			// it); yes, the default, again (provider.NoStandIn)
			switch strings.ToLower(v) {
			case "yes", "on":
				p.NoStandIn = false
			case "no", "off":
				p.NoStandIn = true
			default:
				return fmt.Errorf("fallback-for-others=yes|no, not %q", v)
			}
		case "free":
			// yes: every model of it counts as free for Free first and
			// Cheapest routing, by the user's word (jiabubu on Discord:
			// ModelScope's free daily quota); prices and Usage's costs
			// stay as listed (provider.CountFree)
			switch strings.ToLower(v) {
			case "yes", "on":
				p.CountFree = true
			case "no", "off":
				p.CountFree = false
			default:
				return fmt.Errorf("free=yes|no, not %q", v)
			}
		case "billing":
			// plan or payg: how the provider bills, by the user's word,
			// marked on Providers and Routing (EV_John_Liu on X); auto:
			// magpie's reading of it (provider.BillingKind)
			switch strings.ToLower(v) {
			case "plan":
				p.Billing = provider.BillingPlan
			case "payg", "pay-as-you-go":
				p.Billing = provider.BillingPAYG
			case "auto", "":
				p.Billing = ""
			default:
				return fmt.Errorf("billing=plan|payg|auto, not %q", v)
			}
		case "context":
			if err := setContext(p, "*", v); err != nil {
				return err
			}
		case "resolve":
			// resolve= takes every connect address out
			if strings.TrimSpace(v) != "" {
				return fmt.Errorf("resolve.<host>=<IP or dns:name>[,…] gives a host's connect addresses; resolve= alone clears them all, not %q", v)
			}
			p.Resolve = nil
		case "family", "tag":
			p.Family = strings.TrimSpace(v)
		case "routing", "strategy":
			// how requests spread over its keys or accounts, as the
			// provider editor's Routing says: a group's names, but a
			// provider has no member to pick by hand
			r, err := parseRouting(v)
			if err != nil {
				return err
			}
			if r == provider.Manual || r == provider.Dynamic || r == provider.Cheapest || r == provider.FreeExpiring || r == provider.FreeCheapest || r == provider.SmallFirst {
				// cheap: its keys and accounts all bill the provider's one
				// price, so there is nothing to weigh; expiring weighs
				// several subscriptions' free quota, a group's members
				// (free-cheap too, and then their prices); fit
				// weighs models' windows, and a provider's serve one
				return fmt.Errorf("routing=%s is a group's: a provider's keys or accounts are routed smart, order, rotate, usage, pace, weight, free, fast, drain or pace-drain", r)
			}
			p.Routing = r
		case "icon":
			// a picture on disk is kept by magpie; anything else is one of
			// the built-in icons' names
			if st, err := os.Stat(v); err == nil && !st.IsDir() {
				icon, err := provider.StoreIconFile(v)
				if err != nil {
					return err
				}
				v = icon
			}
			p.Icon = v
		default:
			// header.X-Foo=bar sets a custom request header (name kept as
			// typed, replacing one of the same name in any case); an empty
			// value leaves it out
			if len(k) > len("header.") && strings.EqualFold(k[:len("header.")], "header.") {
				name := k[len("header."):]
				for h := range p.Headers {
					if strings.EqualFold(h, name) {
						delete(p.Headers, h)
					}
				}
				if strings.TrimSpace(v) == "" {
					continue
				}
				if p.Headers == nil {
					p.Headers = map[string]string{}
				}
				p.Headers[name] = v
				continue
			}
			if len(k) > len("resolve.") && strings.EqualFold(k[:len("resolve.")], "resolve.") {
				// resolve.<host>=<IP or dns:name>[,…] connects the host
				// of its base URLs to those places, as curl --resolve
				// (quantum_lsfc on X); empty takes the host's out. Save
				// checks the host and each place (netproxy.CheckResolve)
				host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(k[len("resolve."):]), "."))
				delete(p.Resolve, host)
				var places []string
				for pl := range strings.SplitSeq(v, ",") {
					if pl = strings.TrimSpace(pl); pl != "" {
						places = append(places, pl)
					}
				}
				if len(places) == 0 {
					continue
				}
				if p.Resolve == nil {
					p.Resolve = map[string][]string{}
				}
				p.Resolve[host] = places
				continue
			}
			if len(k) > len("max-images.") && strings.EqualFold(k[:len("max-images.")], "max-images.") {
				if err := setMaxImages(p, k[len("max-images."):], v); err != nil {
					return err
				}
				continue
			}
			if len(k) > len("context.") && strings.EqualFold(k[:len("context.")], "context.") {
				if err := setContext(p, k[len("context."):], v); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("unknown field %q\n\n%s", k, providerUsage)
		}
	}
	if p.Socket != "" && p.Socket != provider.SocketOff && !p.TakesSocket() {
		return fmt.Errorf("socket=%s: %s has no Responses API of its own to speak a WebSocket to; only ChatGPT or a provider with responses= and a key can", p.Socket, p.Name)
	}
	if decisionsSet && !p.TakesDecisions() {
		// told now that the other pairs are in (url= can make it Azure's):
		// a sign-in's Save drops it, and the rest are never asked there
		return fmt.Errorf("decisions=: %s is asked for decisions at its own address; only a provider with an API key takes another, and not Azure, a plugin's or a Remote magpie", p.Name)
	}
	if p.NativeCompaction && !p.CarriesCompaction() {
		if compactionSet {
			return fmt.Errorf("compaction=native: %s can't carry Codex's own compaction; a Responses provider or account must support compaction, and plugins must declare it", p.Name)
		}
		p.NativeCompaction = false
	}
	if p.NativeFetch && !p.TakesNativeFetch() {
		return fmt.Errorf("native-fetch=on: %s isn't DeepSeek's own Anthropic API", p.Name)
	}
	if workspace != "" {
		// Bailian's decision model is asked at the workspace's own host
		if !strings.Contains(p.Decide, provider.WorkspaceID) {
			return fmt.Errorf("workspace= fills in a Bailian workspace's host, and %s's decision API names none", p.Name)
		}
		p.Decide = strings.ReplaceAll(p.Decide, provider.WorkspaceID, workspace)
	}
	if len(quotaEdits) > 0 {
		normal := provider.NormalQuotaGroups(p.QuotaGroups)
		for _, edit := range quotaEdits {
			if !edit.want {
				continue
			}
			if !slices.ContainsFunc(normal, func(g provider.QuotaGroup) bool {
				return strings.EqualFold(g.Name, edit.name)
			}) {
				return fmt.Errorf("quota.%s: used= needs a value, and a provider keeps at most %d groups", edit.name, provider.QuotaGroupsMax)
			}
		}
	}
	return nil
}

type quotaGroupEdit struct {
	name string
	want bool
}

// setQuotaGroupPair changes one field of a custom provider's quota group.
// Its name is everything between quota. and the last known field, so a
// quoted name can hold spaces or dots.
func setQuotaGroupPair(p *provider.Provider, rest, value string, edits map[string]quotaGroupEdit) error {
	rest = strings.TrimSpace(rest)
	field := ""
	name := rest
	if i := strings.LastIndex(rest, "."); i >= 0 && quotaGroupField(rest[i+1:]) {
		name, field = strings.TrimSpace(rest[:i]), strings.ToLower(strings.TrimSpace(rest[i+1:]))
	}
	if name == "" {
		return fmt.Errorf("quota group: quota.<name>.<field>=, with a name between quota. and .%s", field)
	}
	if field == "" {
		if value != "" {
			return fmt.Errorf("quota.%s= removes a group and takes no value; set quota.%s.<field>= to change one", name, name)
		}
		p.QuotaGroups = slices.DeleteFunc(p.QuotaGroups, func(g provider.QuotaGroup) bool {
			return strings.EqualFold(g.Name, name)
		})
		edits[strings.ToLower(name)] = quotaGroupEdit{name: name}
		return nil
	}
	i := slices.IndexFunc(p.QuotaGroups, func(g provider.QuotaGroup) bool {
		return strings.EqualFold(g.Name, name)
	})
	if i < 0 {
		p.QuotaGroups = append(p.QuotaGroups, provider.QuotaGroup{Name: name})
		i = len(p.QuotaGroups) - 1
	}
	g := &p.QuotaGroups[i]
	switch field {
	case "used":
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("quota.%s.used= needs a balance field or share; quota.%s= with an empty value removes the group", name, name)
		}
		g.Used = value
	case "limit":
		g.Limit = value
	case "url":
		g.URL = value
	case "method":
		switch strings.ToUpper(strings.TrimSpace(value)) {
		case "", "GET":
			g.Method = ""
		case "POST":
			g.Method = "POST"
		default:
			return fmt.Errorf("quota.%s.method=GET|POST, not %q", name, value)
		}
	case "reset":
		g.Reset = value
	case "expiring":
		g.RunsOut = value
	case "expires":
		g.RunsOutAt = value
	case "period":
		switch period := strings.ToLower(strings.TrimSpace(value)); period {
		case "", "day", "week", "month":
			g.Period = period
		default:
			return fmt.Errorf("quota.%s.period=day|week|month, or empty for none, not %q", name, value)
		}
	case "models":
		g.Models = splitIDs(value, nil)
	case "stats":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "", "false", "no", "off", "0":
			g.StatsOnly = false
		case "true", "yes", "on", "1":
			g.StatsOnly = true
		default:
			return fmt.Errorf("quota.%s.stats=true|false, not %q", name, value)
		}
	case "alert":
		value = strings.TrimSpace(value)
		if value == "" {
			g.Alert = 0
			break
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 100 {
			return fmt.Errorf("quota.%s.alert= a whole percentage from 0 to 100, not %q", name, value)
		}
		g.Alert = n
	default:
		return fmt.Errorf("quota.%s.%s: unknown field", name, field)
	}
	edits[strings.ToLower(name)] = quotaGroupEdit{name: g.Name, want: true}
	return nil
}

func quotaGroupField(field string) bool {
	return slices.Contains([]string{"used", "limit", "url", "method", "reset", "expiring", "expires", "period", "models", "stats", "alert"}, strings.ToLower(field))
}

func quotaGroupText(g provider.QuotaGroup) string {
	parts := []string{g.Name, "used " + g.Used}
	if g.Limit != "" {
		parts = append(parts, "limit "+g.Limit)
	}
	if g.URL != "" {
		url := g.URL
		if g.Method != "" {
			url = g.Method + " " + url
		}
		parts = append(parts, "URL "+url)
	}
	if g.Reset != "" {
		parts = append(parts, "reset "+g.Reset)
	}
	if g.Period != "" {
		parts = append(parts, "period "+g.Period)
	}
	if g.RunsOut != "" || g.RunsOutAt != "" {
		parts = append(parts, "expiring "+g.RunsOut+" at "+g.RunsOutAt)
	}
	if len(g.Models) > 0 {
		parts = append(parts, "models "+strings.Join(g.Models, ","))
	}
	if g.StatsOnly {
		parts = append(parts, "statistics only")
	}
	if g.Alert > 0 {
		parts = append(parts, fmt.Sprintf("alert %d%%", g.Alert))
	}
	return strings.Join(parts, " · ")
}

// setContext sets the context agents are told model takes ("*" for all
// the provider's); empty or 0 leaves it to the vendor and models.dev again.
func setContext(p *provider.Provider, model, v string) error {
	n := 0
	if strings.TrimSpace(v) != "" {
		var err error
		if n, err = parseTokens(v); err != nil {
			return fmt.Errorf("context: %w", err)
		}
	}
	if n == 0 {
		delete(p.Contexts, model)
		return nil
	}
	if p.Contexts == nil {
		p.Contexts = map[string]int{}
	}
	p.Contexts[model] = n
	return nil
}

// setMaxImages sets the most images one request to model may carry ("*"
// for all the provider's models); empty or 0 clears it.
func setMaxImages(p *provider.Provider, model, v string) error {
	v = strings.TrimSpace(v)
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > provider.MaxImagesLimit {
		return fmt.Errorf("max-images: a whole number from 0 to %d, not %q (0 clears it)", provider.MaxImagesLimit, v)
	}
	if n == 0 {
		delete(p.MaxImages, model)
		return nil
	}
	if p.MaxImages == nil {
		p.MaxImages = map[string]int{}
	}
	p.MaxImages[model] = n
	return nil
}

// maxImagesText is a provider's MaxImages as `provider <id>` shows it: the
// one for all its models first, then model=n.
func maxImagesText(m map[string]int) string {
	var out []string
	if n := m["*"]; n > 0 {
		out = append(out, strconv.Itoa(n))
	}
	for _, id := range slices.Sorted(maps.Keys(m)) {
		if id != "*" {
			out = append(out, id+"="+strconv.Itoa(m[id]))
		}
	}
	return strings.Join(out, ", ")
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return t.Format("Jan 2")
	}
}

// keysUnread says how many of a provider's keys a fetch of its list didn't
// read, and why: those keep the models they had (#9997).
func keysUnread(n, of int, err error) string {
	return fmt.Sprintf("%d of %d keys not read, which keep the models they had: %s", n, of, termsafe.Text(err.Error()))
}

// refreshLive is `magpie sync`: models.dev's catalog, then the model list
// of every ready provider not switched off (provider.RefreshAll). A list
// that changed says how, as `magpie provider <id> models` does, and one
// that wasn't read says why; its provider keeps the list it had. A catalog
// that wasn't read is its error, with the lists asked for all the same.
func refreshLive(ctx context.Context) error {
	lists, err := provider.RefreshAll(ctx)
	if err == nil {
		fmt.Println(green.Render("✓"), "catalog saved to", catalog.CachePath())
	}
	var names []string
	for _, l := range lists {
		if l.Unread > 0 {
			fmt.Fprintf(os.Stderr, "%s %s: %s\n", amber.Render("!"), l.ID, keysUnread(l.Unread, l.Keys, l.Err))
		} else if l.Err != nil {
			fmt.Fprintf(os.Stderr, "%s %s: its list wasn't read: %v\n", amber.Render("!"), l.ID, termsafe.Text(l.Err.Error()))
			continue
		}
		n := fmt.Sprint(l.Models)
		if c := l.Change; c != nil && len(c.Added)+len(c.Removed) > 0 {
			n += " · " + listChangeNote(c)
		}
		names = append(names, fmt.Sprintf("%s (%s)", l.ID, n))
	}
	if len(names) > 0 {
		fmt.Println(green.Render("✓"), "model lists:", strings.Join(names, ", "))
	}
	if err != nil {
		return fmt.Errorf("the models.dev catalog wasn't read: %w", err)
	}
	return nil
}

// keyNote says who the gateway takes any key from: this machine (in a
// container, the container) alone. Shared from Settings, or put on the
// network by MAGPIE_ADDR (a server, a Docker image), it takes others with
// an enabled gateway key.
func keyNote() string {
	// pinned to one network address, the gateway hears this machine from
	// that address too, never from loopback, so the token printed beside
	// this is refused here as well (#8879)
	if u, err := url.Parse(gateway.URL()); err == nil && gateway.OnNetwork() && !net.ParseIP(u.Hostname()).IsLoopback() {
		return "(not taken here: it listens on " + u.Hostname() + " alone, so this machine needs an enabled gateway key too — magpie gateway-key add <name>)"
	}
	if gateway.KeyHere() {
		return "(asked of this computer's apps too: Advanced › Require a key on this computer; from other machines, an enabled gateway key)"
	}
	if settings.Shared().LAN || gateway.OnNetwork() {
		if gateway.InContainer() {
			return "(anything works inside the container; from its host and other machines, an enabled gateway key — magpie gateway-key add <name>)"
		}
		return "(anything works from this machine; from others, an enabled gateway key — magpie gateway-key add <name>)"
	}
	return "(anything works; the gateway only listens on localhost)"
}

// containerNote follows the addresses magpie finds for itself in a
// container, which are the container's own: other machines reach it at
// the host's, and other containers on the host at the bridge's gateway
// (jiezhengj on Discord: 172.17.0.1 on a NAS), containerLine's.
const containerNote = "these are the container's own addresses: other machines use the host's, and MAGPIE_PUBLIC_URL=http://<host>:<port> puts it here"

// containerLine is where other containers on this host reach the gateway
// while magpie runs in one, "" when that isn't known. In a LazyCat app on
// the box's bridge network it says how the box's LAN address gets the
// port, which LazyCat publishes only to its client's devices (mtoolstec
// on X).
func containerLine() string {
	if gateway.LazyCatURL() != "" && !gateway.LazyCatBox() {
		port := gateway.Port()
		return muted.Render("  only devices with the LazyCat client reach " + gateway.LazyCatURL() + "; for the box's LAN IP on port " + port + ", forward port " + port + " to Magpie in LazyCat's LAN port forwarding app")
	}
	if u := gateway.ContainerHostURL(); u != "" {
		return muted.Render("  other containers on this host ") + u
	}
	return ""
}

// shareLines are where other machines reach the gateway while it is shared
// from Settings, for the banner.
func shareLines() []string {
	if s := settings.Load(); !s.LAN || s.LANKey == "" {
		return nil
	}
	var out []string
	for _, u := range gateway.LANURLs() {
		out = append(out, muted.Render("  network ")+" "+u)
	}
	if gateway.ContainerAddrs() {
		out = append(out, muted.Render("  "+containerNote))
	}
	if l := containerLine(); l != "" {
		out = append(out, l)
	}
	return out
}

// advertisedURL is what the CLIs print for other machines: the public
// address when MAGPIE_PUBLIC_URL is valid, otherwise the one reached from
// this machine.
func advertisedURL() string {
	if u := gateway.PublicURL(); u != "" {
		return u
	}
	return gateway.URL()
}

// printServe prints where `magpie serve`'s gateway is, its key, and what
// keeps it from serving well: an unreadable providers file, no models,
// signed-out agents, magpie's folder on a network filesystem.
func printServe() {
	public := advertisedURL()
	fmt.Println(green.Render("●"), "magpie gateway on", bold.Render(gateway.URL()))
	fmt.Println(muted.Render("  OpenAI  "), public+"/v1/chat/completions", muted.Render("·"), public+"/v1/responses")
	fmt.Println(muted.Render("  Anthropic"), public+"/v1/messages")
	fmt.Println(muted.Render("  key     "), gateway.OwnKey(), muted.Render(keyNote()))
	if l := tlsLine(); l != "" {
		fmt.Println(l)
	}
	for _, l := range shareLines() {
		fmt.Println(l)
	}
	n := len(provider.Catalog())
	if err := provider.FileError(); err != nil {
		fmt.Println(amber.Render("!"), err) // served without it, as no providers
	}
	if l := netfsLine(); l != "" {
		fmt.Println(l)
	}
	if n == 0 {
		fmt.Println(amber.Render("!"), "no models yet ·", "magpie provider add deepseek sk-…")
	} else {
		fmt.Printf("  %d models · %s\n", n, muted.Render("magpie models"))
	}
	for _, x := range provider.Excluded() {
		if x.SignedOut {
			fmt.Println(amber.Render("!"), x.Agent+":", x.Why)
		}
	}
}

// serve: `magpie serve` — the gateway alone, in the foreground.
func serve() error {
	s := gateway.New()
	go stats.Run(version, "serve")
	catalog.Seed()         // the shipped copy, when models.dev can't be reached
	go catalog.KeepFresh() // new models' prices, in a gateway left running
	// ListenAndServe fetches missing account lists while serving, including
	// accounts signed in by another process after startup (#7945)
	// Codex's background app-server, restarted when it has the list from
	// before a change and no codex session is on it
	go agent.KeepCodexDaemonCurrent(context.Background())
	go agent.KeepCodexRolloutsPortable(context.Background())
	// the Antigravity app's WSL mode follows its row (Windows only)
	go agent.KeepAntigravityWSLFollowed(context.Background())
	// a launch agent an older magpie wrote, brought up to date (#2961)
	daemon.Mend()
	printServe()
	// an update put in where this runs from is restarted into
	// (serve_follow.go)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	follow := newServeFollow(s, stop)
	if follow != nil {
		gateway.SetRestarter(follow.answer)
		gateway.SetForceRestarter(follow.answerNow)
		go follow.run(ctx)
	}
	// another magpie using this one updated (serve_update.go), and this
	// one's own Remote magpies follow it
	gateway.SetUpdater(serveUpdateAsked(follow))
	gateway.SetPusher(servePusher{follow}) // an update pushed to it
	go provider.KeepRemotesUpdated(ctx, version)
	// the models a Remote magpie's agents are on, as the app follows them
	go agent.KeepFollowingRemote(ctx, 30*time.Second)
	// and the skills and prompts of a Remote magpie whose Library is
	// used here, as the app's KeepLinked reads them (frankittee)
	go library.KeepBorrowing(ctx, 30*time.Second)
	// memory kept as the app's backend keeps it: conversations read and
	// the nightly tidy through this gateway, retention, and memories read
	// for search by meaning; Docker's default runs this (#7399)
	serveMemory = gui.KeepMemory(ctx, s)
	drained := make(chan struct{})
	// a SIGTERM (Kubernetes', Docker's, a service manager's) finishes the
	// requests in flight first (serve_drain.go)
	finish := stopGatewayOnSignalAs(func(sig os.Signal) {
		drainOnSignal(s, sig)
		stop()
		<-drained
	})
	err := s.ListenAndServe(ctx)
	close(drained)
	finish()
	if exe := follow.restartTo(); exe != "" {
		// the plugin hosts end, waited for, first, as magpie web's
		// reexec does (#3285)
		log.Printf("magpie serve: restarting into %s", exe)
		return serveRestart(exe, os.Args[1:], os.Environ(), plugin.EndHosts)
	}
	return err
}

// serveMemory is closed once the memory workers serve started have
// returned, after it stops; a variable for tests.
var serveMemory <-chan struct{}

// importCmd adds the provider a magpie://import link describes, after
// showing it: magpie import [-y] <link>.
func importCmd(args []string) error {
	yes := false
	var link string
	for _, a := range args {
		switch a {
		case "-y", "--yes":
			yes = true
		default:
			link = a
		}
	}
	if link == "" {
		return errors.New("magpie import [-y] 'magpie://import?…'")
	}
	// a routing group shared on usemagpie.ai is added as a group, a copy
	// the user can change or remove like any of theirs
	if u, err := url.Parse(link); err == nil && strings.EqualFold(u.Scheme, provider.Scheme) && strings.EqualFold(u.Host, "group") {
		return groupImportCmd([]string{link})
	}
	// a plugin link installs nothing by itself, here too: it says how
	if plugin.IsLink(link) {
		name, err := plugin.ParseLink(link)
		if err != nil {
			return err
		}
		fmt.Println("The link names the plugin " + name + ". Read what it does, then install it with:")
		fmt.Println("  magpie plugin add " + name)
		return nil
	}
	p, err := provider.ParseImport(link)
	if err != nil {
		return err
	}
	if err := showProviderAsking(p, false); err != nil {
		return err
	}
	if old, err := provider.Find(p.ID); err == nil {
		fmt.Println(amber.Render("!"), "replaces your", old.Name)
	}
	if !yes {
		if st, err := os.Stdin.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
			return errors.New("not a terminal: add -y to import without asking")
		}
		fmt.Print("Add it? [y/N] ")
		var answer string
		_, _ = fmt.Scanln(&answer)
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			return errors.New("nothing added")
		}
	}
	if p.Key == "" && !p.Ready() {
		fmt.Println(amber.Render("!"), "the link has no key · magpie provider key", p.ID, "<key>")
	}
	return saveNew(p)
}

// fetchedFrom is where a provider's models were fetched: its API's host, or
// for a subscription run through its own CLI (Kiro, Devin, Cursor …), which
// has none, its name.
func fetchedFrom(p provider.Provider) string {
	if h := p.Host(); h != "" {
		return h
	}
	return p.Name
}

// accountModelsCmd: `magpie provider account-models <id> [account|key
// [ids…|all]]` — the models one account or key of a provider alone serves
// (#474), each account's with none named, all for every one the provider has.
func accountModelsCmd(rest []string) error {
	if len(rest) < 1 {
		return fmt.Errorf("magpie provider account-models <id> [account|key [model ids…|all]]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 2 {
		ms := rest[2:]
		if len(ms) == 1 && (ms[0] == "all" || ms[0] == "-") {
			ms = nil
		}
		if err := provider.SetAccountModels(p.ID, rest[1], ms); err != nil {
			return err
		}
	}
	refs := p.AccountRefs()
	if len(rest) > 1 {
		ref, _, err := provider.AccountModelsOf(p.ID, rest[1])
		if err != nil {
			return err
		}
		refs = []string{ref}
	}
	if len(refs) == 0 {
		fmt.Println(muted.Render(p.Name + " has no account or key"))
		return nil
	}
	label := accountLabels(*p)
	for _, r := range refs {
		name := r
		if l, ok := label[r]; ok {
			name = l
		}
		_, ms, _ := provider.AccountModelsOf(p.ID, r)
		if len(ms) == 0 {
			fmt.Println(name, muted.Render("· every model "+p.Name+" serves"))
		} else {
			fmt.Println(name, "· only", strings.Join(ms, ", "))
		}
	}
	return nil
}

// accountLabels is how the account commands list p's accounts and keys
// that a bare name doesn't tell apart: a key by its name or mask and its
// KeyID, an account by the name the user gave it (AccountShown) and its
// own, a plugin's account by its stable id too, which they take too
// (#8143). A plugin names an API key "API key …57c6", hard to type.
func accountLabels(p provider.Provider) map[string]string {
	label := map[string]string{}
	for _, k := range p.KeyList() {
		label[k.ID] = keyLabel(k)
	}
	if p.Account != nil {
		for _, a := range p.AccountIDs() {
			shown, ids := p.AccountShown(a.User), []string{}
			if shown != a.User {
				ids = append(ids, a.User)
			}
			if p.IsPlugin() {
				ids = append(ids, a.ID)
			}
			if len(ids) > 0 {
				label[a.User] = shown + " " + muted.Render(strings.Join(ids, " · "))
			}
		}
	}
	return label
}

// keyLabel is how a command lists one of a provider's keys: by how it is
// shown (KeyInfo.Shown), then, muted, its mask and fingerprint, which the
// commands take.
func keyLabel(k provider.KeyInfo) string {
	if k.Name != "" {
		return k.Shown() + " " + muted.Render(k.Masked+" · "+k.ID)
	}
	return k.Shown() + " " + muted.Render(k.ID)
}

// accountCapCmd shows, or sets with a share or off, the usage cap of a
// subscription's accounts: the share of each window one is used to at most
// (provider.AccountCaps); with --window <name>, the share of that window
// alone (provider.AccountWindowCaps), or pace and no-pace, whether it is
// kept to its pace too (provider.AccountWindowPaces); with --amount too, a fixed amount of
// that window's own unit, credits or requests (provider.AccountWindowAmounts).
// --models names the models alone all of the account's caps stop, all for
// every one (provider.AccountCapModels).
func accountCapCmd(rest []string) error {
	usage := fmt.Errorf("magpie provider account-cap <id> [account [percent|off]]\n       magpie provider account-cap <id> <account> --window <name> [percent|none|default|pace|no-pace]\n       magpie provider account-cap <id> <account> --window <name> --amount <n|off>\n       magpie provider account-cap <id> <account> --models <a,b|all>")
	window, windowSet := "", false
	amount, amountSet := "", false
	models, modelsSet := "", false
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		for _, f := range []struct {
			name string
			v    *string
			set  *bool
		}{{"--window", &window, &windowSet}, {"--amount", &amount, &amountSet}, {"--models", &models, &modelsSet}} {
			if v, ok := strings.CutPrefix(a, f.name+"="); ok {
				*f.v, *f.set = v, true
				rest = slices.Delete(slices.Clone(rest), i, i+1)
				i--
				break
			}
			if a == f.name {
				if i+1 >= len(rest) {
					return usage
				}
				*f.v, *f.set = rest[i+1], true
				rest = slices.Delete(slices.Clone(rest), i, i+2)
				i--
				break
			}
		}
	}
	if len(rest) < 1 || windowSet && (len(rest) < 2 || strings.TrimSpace(window) == "") || amountSet && (!windowSet || len(rest) != 2) || modelsSet && len(rest) < 2 {
		return usage
	}
	var stops []string
	if modelsSet {
		var err error
		if stops, err = parseCapModels(models); err != nil {
			return err
		}
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if !p.TakesUsageCap() {
		return fmt.Errorf("%s has keys with no usage windows magpie reads, not subscription accounts with windows to cap", p.Name)
	}
	if amountSet {
		n, err := parseWindowAmount(amount)
		if err != nil {
			return err
		}
		if err := provider.SetWindowAmount(p.ID, rest[1], []string{window}, n); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if len(rest) > 2 {
		if pace, ok := parseWindowPace(rest[2]); ok {
			if !windowSet {
				return fmt.Errorf("a pace is kept window by window: name one with --window, e.g. --window weekly pace")
			}
			if err := provider.SetWindowPace(p.ID, rest[1], window, pace); err != nil {
				return err
			}
		} else if windowSet {
			cap, err := parseWindowCap(rest[2])
			if err != nil {
				return err
			}
			err = provider.SetWindowCap(p.ID, rest[1], window, cap)
			if err != nil {
				return err
			}
		} else {
			cap, err := provider.ParseCap(rest[2])
			if err != nil {
				return err
			}
			if err := provider.SetAccountCap(p.ID, rest[1], cap); err != nil {
				return err
			}
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if modelsSet {
		if err := provider.SetAccountCapModels(p.ID, rest[1], stops); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
		if ref, ok := p.AccountRefOf(rest[1]); ok {
			caps := p.CapsOf(ref)
			for _, m := range caps.Models {
				if !p.CapModelListed(m) {
					fmt.Println(muted.Render(m + " isn't a model " + p.Name + " lists now; it is stopped once it is"))
				}
			}
			if len(caps.Models) > 0 && !caps.StopsSome() {
				fmt.Println(muted.Render("the account has no cap yet that goes by them"))
			}
		}
	}
	refs := p.AccountRefs()
	if len(rest) > 1 {
		// by its name or the name the user gave it, as the caps are set
		r, ok := p.AccountRefOf(rest[1])
		if !ok {
			return fmt.Errorf("%s has no account %q", p.Name, rest[1])
		}
		refs = []string{r}
	}
	if len(refs) == 0 {
		fmt.Println(muted.Render(p.Name + " has no account"))
		return nil
	}
	label := accountLabels(*p)
	for _, r := range refs {
		name := cmp.Or(label[r], r)
		caps := p.CapsOf(r)
		if caps.All > 0 {
			fmt.Printf("%s · capped at %s%% of each usage window\n", name, provider.FormatCap(caps.All))
		} else if len(caps.Windows) > 0 || len(caps.Amounts) > 0 || len(caps.Paces) > 0 {
			fmt.Println(name, muted.Render("· no cap on its other windows: used to 100%"))
		} else {
			fmt.Println(name, muted.Render("· no cap: used to 100%"))
		}
		for _, w := range slices.Sorted(maps.Keys(caps.Windows)) {
			if c := caps.Window(w); c >= 100 {
				fmt.Printf("  %s · no cap on this window\n", w)
			} else {
				fmt.Printf("  %s · capped at %s%%\n", w, provider.FormatCap(c))
			}
		}
		for _, w := range slices.Sorted(maps.Keys(caps.Amounts)) {
			fmt.Printf("  %s · capped at %s of its unit\n", w, strconv.FormatFloat(caps.Amounts[w], 'f', -1, 64))
		}
		for _, w := range slices.Sorted(maps.Keys(caps.Paces)) {
			fmt.Printf("  %s · kept to its pace\n", w)
		}
		if caps.StopsSome() {
			fmt.Printf("  stops only %s; its other models go on past a cap\n", strings.Join(caps.Models, ", "))
		}
	}
	return nil
}

// parseCapModels reads the models a cap stops as --models takes them: ids
// separated by commas, or all (or none left out) for every model.
func parseCapModels(s string) ([]string, error) {
	var ms []string
	for m := range strings.SplitSeq(s, ",") {
		if m = strings.TrimSpace(m); m == "" {
			continue
		}
		if strings.HasPrefix(m, "-") {
			return nil, fmt.Errorf("--models takes model ids separated by commas, or all, not %q", m)
		}
		ms = append(ms, m)
	}
	if len(ms) == 0 {
		return nil, errors.New("--models takes model ids separated by commas, or all for every model")
	}
	if len(ms) == 1 && strings.EqualFold(ms[0], "all") {
		return nil, nil
	}
	return ms, nil
}

// parseWindowAmount reads a window's fixed amount as the CLI takes it: a
// number above 0, "300" or "1,000", or off (0) to lift it.
func parseWindowAmount(s string) (float64, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "off" || t == "none" || t == "default" || t == "0" {
		return 0, nil
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(t, ",", ""), 64)
	if err != nil || !(n > 0) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("a window's amount is a number above 0, in the window's own unit, or off, not %q", s)
	}
	return n, nil
}

// parseWindowPace reads whether a window is kept to its pace as the CLI
// takes it; ok is false for any other value.
func parseWindowPace(s string) (on, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "pace":
		return true, true
	case "no-pace":
		return false, true
	}
	return false, false
}

// parseWindowCap reads a window's own share as the CLI takes it: "50",
// "50%", "99.9", none (off, 100) for no cap on that window, default (-) to
// follow the account's cap.
func parseWindowCap(s string) (float64, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "default", "account", "-", "0":
		return 0, nil
	case "none", "off", "no", "100", "100%":
		return 100, nil
	}
	n, err := provider.ParseCap(s)
	if err != nil {
		return 0, fmt.Errorf("a window's cap is a share from %s to %s (percent), with one decimal place at most, none for no cap on it, default to follow the account's cap, or pace or no-pace to keep it to its pace or not, not %q", provider.FormatCap(provider.MinCap), provider.FormatCap(provider.MaxCap), s)
	}
	return n, nil
}

// accountConcurrencyCmd shows, or sets, the limit on requests at once of a
// provider's accounts or keys (#892): each one's own, else the provider's
// Concurrency. What runs and waits now is the gateway's, at GET
// /v1/magpie/concurrency and on the app's account rows.
func accountConcurrencyCmd(rest []string) error {
	if len(rest) < 1 {
		return fmt.Errorf("magpie provider account-concurrency <id> [account|key [n|off|default]]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 2 {
		limit, err := provider.ParseLimit(rest[2])
		if err != nil {
			return err
		}
		if err := provider.SetAccountConcurrency(p.ID, rest[1], limit); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	refs := p.AccountRefs()
	if len(rest) > 1 {
		ref, ok := p.AccountRefOf(rest[1])
		if !ok {
			return fmt.Errorf("%s has no account or key %q", p.Name, rest[1])
		}
		refs = []string{ref}
	}
	if len(refs) == 0 {
		fmt.Println(muted.Render(p.Name + " has no account or key"))
		return nil
	}
	label := accountLabels(*p)
	base := p.Concurrency()
	for _, r := range refs {
		name := r
		if l, ok := label[r]; ok {
			name = l
		}
		n, own := p.AccountConcurrencyOf(r)
		switch {
		case own && n > 0:
			fmt.Printf("%s · at most %d at once (its own)\n", name, n)
		case own:
			fmt.Println(name, "· no limit at once (its own)")
		case base > 0:
			fmt.Println(name, muted.Render(fmt.Sprintf("· at most %d at once (%s's)", base, p.Name)))
		default:
			fmt.Println(name, muted.Render("· no limit at once"))
		}
	}
	return nil
}

// accountWeightCmd shows, or sets, the weight of a subscription's accounts
// under By weight routing (provider.AccountWeights): each one's share of
// the requests, 1 when none is set.
func accountWeightCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 3 {
		return fmt.Errorf("magpie provider account-weight <id> [account [n|default]]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if p.Account == nil {
		return fmt.Errorf("%s has keys, not subscription accounts: a key's weight is set beside it in the app", p.Name)
	}
	if len(rest) > 2 {
		w, err := provider.ParseWeight(rest[2])
		if err != nil {
			return err
		}
		if err := provider.SetAccountWeight(p.ID, rest[1], w); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	refs := p.AccountRefs()
	if len(rest) > 1 {
		ref, ok := p.AccountRefOf(rest[1])
		if !ok {
			return fmt.Errorf("%s has no account %q", p.Name, rest[1])
		}
		refs = []string{ref}
	}
	if len(refs) == 0 {
		fmt.Println(muted.Render(p.Name + " has no account"))
		return nil
	}
	label := accountLabels(*p)
	for _, r := range refs {
		name := cmp.Or(label[r], r)
		if w := p.AccountWeight(r); w != 1 {
			fmt.Printf("%s · weight %s\n", name, provider.FormatWeight(w))
		} else {
			fmt.Println(name, muted.Render("· weight 1"))
		}
	}
	if p.Routing != provider.Weighted {
		fmt.Println(muted.Render("Weights count with routing=weight: magpie provider set " + p.ID + " routing=weight"))
	}
	return nil
}

// queueCmd shows, or sets, how many requests may wait for each of a
// provider's accounts or keys past its limit, and for how many seconds
// (#892).
func queueCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 3 {
		return fmt.Errorf("magpie provider queue <id> [length [seconds] | refuse]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) == 2 && (rest[1] == "refuse" || rest[1] == "no-queue") {
		// none waits (hxy920830 on X): past the limit a request goes on,
		// or is turned away
		if err := provider.SetNoQueue(p.ID, true); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	} else if len(rest) > 1 {
		num := func(s, what string) (int, error) {
			if s == "off" || s == "none" || s == "-" {
				return 0, nil
			}
			n, err := strconv.Atoi(s)
			if err != nil {
				return 0, fmt.Errorf("the %s is a whole number, or off, not %q", what, s)
			}
			return n, nil
		}
		ql, err := num(rest[1], "queue length")
		if err != nil {
			return err
		}
		qw := p.QueueWait
		if len(rest) > 2 {
			if qw, err = num(rest[2], "wait in seconds"); err != nil {
				return err
			}
		}
		if err := provider.SetQueue(p.ID, ql, qw); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	length, wait := "no bound", "as long as it takes"
	if p.QueueLimit > 0 {
		length = fmt.Sprintf("%d", p.QueueLimit)
	}
	if p.QueueWait > 0 {
		wait = fmt.Sprintf("%ds", p.QueueWait)
	}
	if p.NoQueue {
		fmt.Printf("%s · no queue: past its limit a request goes to the next account, key or member, else is turned away with a 429\n", p.Name)
		return nil
	}
	fmt.Printf("%s · queue for each account or key: %s waiting, each for %s\n", p.Name, length, wait)
	return nil
}

// rpmCmd shows, or sets, how many requests each of a provider's accounts
// or keys sends the vendor in any minute (coeo91 on Discord: OpenRouter's
// free models take 20).
func rpmCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 2 {
		return fmt.Errorf("magpie provider rpm <id> [n|off]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		n := 0
		switch s := strings.ToLower(strings.TrimSpace(rest[1])); s {
		case "off", "none", "no", "-":
		default:
			if n, err = strconv.Atoi(s); err != nil {
				return fmt.Errorf("requests a minute is a whole number, or off, not %q", rest[1])
			}
		}
		if err := provider.SetRPM(p.ID, n); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if n := p.RPMLimit(); n > 0 {
		fmt.Printf("%s · each account or key: at most %d requests a minute\n", p.Name, n)
	} else {
		fmt.Printf("%s · each account or key: no limit on requests a minute\n", p.Name)
	}
	return nil
}

// windowCmd shows, or sets, how many requests each of a provider's accounts
// or keys sends the vendor in any stretch of so long (CryptoSarom on X),
// after which its next account serves.
func windowCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 3 {
		return fmt.Errorf("magpie provider window <id> [<n> <time>|off]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		n, minutes := 0, 0
		off := false
		switch strings.ToLower(strings.TrimSpace(rest[1])) {
		case "off", "none", "no", "-":
			off = true
		}
		switch {
		case off && len(rest) > 2:
			return fmt.Errorf("off takes no time: magpie provider window %s off", p.ID)
		case !off:
			if n, err = strconv.Atoi(strings.TrimSpace(rest[1])); err != nil || n < 1 {
				return fmt.Errorf("the requests in a window are a whole number, or off, not %q", rest[1])
			}
			if len(rest) < 3 {
				return fmt.Errorf("the requests in a window need its time too: magpie provider window %s %d 5h", p.ID, n)
			}
			d, err := lastWindow(strings.ToLower(rest[2]))
			if err != nil || d%time.Minute != 0 {
				return fmt.Errorf("the time is whole minutes, hours or days, as 30m, 5h or 2d, not %q", rest[2])
			}
			minutes = int(d / time.Minute)
		}
		if err := provider.SetWindow(p.ID, n, minutes); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if n, per := p.WindowLimit(); n > 0 {
		fmt.Printf("%s · each account or key: at most %s in %s\n", p.Name, plural(n, "request"), provider.MinutesInWords(int(per/time.Minute)))
	} else {
		fmt.Printf("%s · each account or key: no limit on the requests in a window\n", p.Name)
	}
	return nil
}

// sessionLimitCmd shows, or sets, how many conversations each of a provider's
// accounts or keys serves at once (gakiclin1 on X); a new one past them
// is sent to its next account.
func sessionLimitCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 2 {
		return fmt.Errorf("magpie provider sessions <id> [n|off]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		n := 0
		switch s := strings.ToLower(strings.TrimSpace(rest[1])); s {
		case "off", "none", "no", "-":
		default:
			if n, err = strconv.Atoi(s); err != nil {
				return fmt.Errorf("conversations at once is a whole number, or off, not %q", rest[1])
			}
		}
		if err := provider.SetSessions(p.ID, n); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if n := p.SessionLimit(); n > 0 {
		fmt.Printf("%s · each account or key: at most %d conversations at once\n", p.Name, n)
	} else {
		fmt.Printf("%s · each account or key: no limit on conversations at once\n", p.Name)
	}
	return nil
}

// firstTokenCmd shows, or sets, how many seconds a provider's streamed
// reply may take to begin before its next account or key is asked
// (GoForceX on X).
func firstTokenCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 2 {
		return fmt.Errorf("magpie provider first-token <id> [seconds|off]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		n := 0
		switch s := strings.ToLower(strings.TrimSpace(rest[1])); s {
		case "off", "none", "no", "-":
		default:
			if n, err = strconv.Atoi(strings.TrimSuffix(s, "s")); err != nil {
				return fmt.Errorf("a first token's wait is a whole number of seconds, or off, not %q", rest[1])
			}
		}
		if err := provider.SetFirstToken(p.ID, n); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if p.FirstToken > 0 {
		fmt.Printf("%s · each streamed reply: the next account or key is asked after %ds with no first token\n", p.Name, p.FirstToken)
	} else {
		fmt.Printf("%s · each streamed reply: no first-token wait of its own\n", p.Name)
	}
	return nil
}

// atOnceCmd shows, or sets, how many of a provider's accounts or keys take
// requests at the same time (01huadalang on Discord: three ZCode accounts
// at once got the address refused with a 405, two didn't). The others wait
// in reserve, in the list's order.
func atOnceCmd(rest []string) error {
	usage := fmt.Errorf("magpie provider at-once <id> [n|off|default]")
	if len(rest) < 1 || len(rest) > 2 {
		return usage
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		var n *int
		switch s := strings.ToLower(strings.TrimSpace(rest[1])); s {
		case "default", "plugin":
		case "off", "none", "no", "-":
			n = new(int)
		default:
			v, err := strconv.Atoi(s)
			if err != nil {
				return fmt.Errorf("accounts at once is a whole number, off or default, not %q", rest[1])
			}
			n = &v
		}
		if err := provider.SetAtOnce(p.ID, n); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if n := p.AtOnce(); n > 0 {
		fmt.Printf("%s · %d of its accounts or keys take requests at once, the first in the list; the others wait in reserve\n", p.Name, n)
	} else {
		fmt.Printf("%s · every account or key takes requests\n", p.Name)
	}
	return nil
}

// quotaRestCmd shows, or sets, how long a provider's keys sit out once the
// vendor says one is out of its allowance without saying when it is back
// (#1772: Ollama Cloud's weekly limit, asked again every 15 minutes).
func quotaRestCmd(rest []string) error {
	usage := fmt.Errorf("magpie provider quota-rest <id> [30m|6h|7d|until 08:00|until 00:00+08:00|default]")
	if len(rest) == 3 && (rest[1] == "until" || rest[1] == "at") {
		rest = []string{rest[0], rest[2]}
	}
	if len(rest) < 1 || len(rest) > 2 {
		return usage
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		// a time of day (#2008): until the daily allowance comes back
		if strings.Contains(rest[1], ":") {
			err = provider.SetQuotaResetAt(p.ID, rest[1])
		} else {
			var minutes int
			if minutes, err = restMinutes(rest[1]); err == nil {
				if err = provider.SetQuotaRest(p.ID, minutes); err == nil && minutes == 0 {
					err = provider.SetQuotaResetAt(p.ID, "")
				}
			}
		}
		if err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if t, ok := provider.NextResetAt(p.QuotaResetAt, time.Now()); ok {
		fmt.Printf("%s · a key out of its allowance, with no word of when it is back, sits out until %s (next %s)\n", p.Name, p.QuotaResetAt, t.Local().Format("Jan 2 15:04"))
	} else if d := p.QuotaRestFor(); d > 0 {
		fmt.Printf("%s · a key out of its allowance, with no word of when it is back, sits out %s\n", p.Name, restWords(d))
	} else {
		fmt.Printf("%s · a key out of its allowance, with no word of when it is back, sits out 15 minutes (magpie's own)\n", p.Name)
	}
	return nil
}

// restCapCmd sets or shows the most a provider's keys and accounts sit out
// while they keep failing or being rate limited (#2008).
func restCapCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 2 {
		return fmt.Errorf("magpie provider rest-cap <id> [1m|30m|6h|1d|off|default]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		minutes, err := restCapMinutes(rest[1])
		if err != nil {
			return err
		}
		if err := provider.SetRestCap(p.ID, minutes); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if p.NoFailRest() {
		fmt.Printf("%s · a key or account that fails without saying why doesn't rest: the next request asks it again. Out of quota or credit, its key refused or its model not served still rests it; rate limited, at most 30 minutes (magpie's own)\n", p.Name)
	} else if p.RestCap > 0 {
		fmt.Printf("%s · a key or account that keeps failing sits out at most %s\n", p.Name, restWords(time.Duration(p.RestCap)*time.Minute))
	} else {
		fmt.Printf("%s · a key or account that keeps failing sits out at most 10 minutes, 30 when rate limited (magpie's own)\n", p.Name)
	}
	return nil
}

// onlyAgentsCmd sets or shows the agents a provider is kept to
// (provider.SetOnlyAgents).
func onlyAgentsCmd(rest []string) error {
	const usage = "magpie provider agents <id> [all|<agent>,…]"
	if len(rest) < 1 || len(rest) > 1 && strings.HasPrefix(rest[1], "-") {
		return errors.New(usage)
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		only, err := agentIDsOf(strings.Join(rest[1:], ","))
		if err != nil {
			return err
		}
		if err := provider.SetOnlyAgents(p.ID, only); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if len(p.OnlyAgents) == 0 {
		fmt.Println(green.Render("✓"), bold.Render(p.ID), muted.Render("every agent may use it"))
		return nil
	}
	fmt.Println(green.Render("✓"), bold.Render(p.ID), strings.Join(p.OnlyAgents, ", "), muted.Render("no other agent may use it"))
	return nil
}

// agentIDsOf is the agents named in a comma-separated list by their ids,
// nil for "all" alone. One magpie doesn't know is refused: kept to a name
// misspelled, a provider would serve nobody.
func agentIDsOf(list string) ([]string, error) {
	var out []string
	all := false
	for _, w := range strings.Split(list, ",") {
		switch w = strings.TrimSpace(w); {
		case w == "":
		case strings.EqualFold(w, "all"):
			all = true
		case strings.EqualFold(w, gateway.OwnAgent):
			out = append(out, gateway.OwnAgent)
		default:
			a, err := agent.Find(w)
			if err != nil {
				return nil, err
			}
			out = append(out, a.ID)
		}
	}
	if all && len(out) > 0 {
		return nil, errors.New("all, or the agents by name, not both")
	}
	if !all && len(out) == 0 {
		return nil, errors.New("which agents? all for every one")
	}
	return out, nil
}

// limitRestCmd sets or shows what a provider's keys and accounts rest for
// (provider.LimitRests).
func limitRestCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 2 {
		return fmt.Errorf("magpie provider limit-rest <id> [both|quota|never]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		if err := provider.SetLimitRests(p.ID, strings.ToLower(rest[1])); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	fmt.Printf("%s · %s\n", p.Name, limitRestSaid(p.LimitRests()))
	return nil
}

// limitRestSaid says what a provider's keys and accounts rest for.
func limitRestSaid(v string) string {
	switch v {
	case provider.LimitRestQuota:
		return "a key or account rests only once its quota is used up: rate limited with quota left, the next request asks it as usual"
	case provider.LimitRestNever:
		return "a key or account never rests for a limit: the next request asks it as usual"
	}
	return "a key or account rests when it is out of quota or rate limited (magpie's own)"
}

// limitRestCapCmd sets or shows the most a provider's keys and accounts
// sit out for a limit, a time the vendor names included (#1421).
func limitRestCapCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 2 {
		return fmt.Errorf("magpie provider limit-rest-cap <id> [5m|30m|2h|1d|default]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		minutes, err := restMinutes(rest[1])
		if err != nil {
			return err
		}
		if err := provider.SetLimitRestCap(p.ID, minutes); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if p.LimitRestCap > 0 {
		fmt.Printf("%s · a key or account out of quota or credit, or rate limited, sits out at most %s, a time the vendor names included\n", p.Name, restWords(time.Duration(p.LimitRestCap)*time.Minute))
	} else {
		fmt.Printf("%s · a key or account out of quota or credit, or rate limited, sits out as long as the vendor says (magpie's own)\n", p.Name)
	}
	return nil
}

// restCapMinutes reads a rest cap as restCapCmd takes it: as restMinutes
// does, but off (or never) is provider.RestCapOff, no rest after an
// unknown failure, and a cap under a minute is turned away with what to
// set instead, as the first rest is a minute already.
func restCapMinutes(s string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "off", "never", "no":
		return provider.RestCapOff, nil
	}
	if d, err := time.ParseDuration(strings.TrimSpace(s)); err == nil && d > 0 && d < time.Minute {
		return 0, fmt.Errorf("the shortest rest cap is 1m, which rests a minute every time, not longer; off doesn't rest after an unknown failure at all")
	}
	return restMinutes(s)
}

// restMinutes reads a rest as quotaRestCmd takes it: default (0), a
// number of minutes, a Go duration (90m, 6h) or a number of days (7d).
func restMinutes(s string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "default", "off", "none", "-", "0":
		return 0, nil
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, nil
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil {
			return n * 24 * 60, nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < time.Minute {
		return 0, fmt.Errorf("a rest is minutes, or as 30m, 6h or 7d, or default, not %q", s)
	}
	return int(d / time.Minute), nil
}

// restWords is a rest as a person says it: 7 days, 6 hours, 90 minutes.
func restWords(d time.Duration) string {
	switch {
	case d%(24*time.Hour) == 0:
		return plural(int(d/(24*time.Hour)), "day")
	case d%time.Hour == 0:
		return plural(int(d/time.Hour), "hour")
	}
	return plural(int(d/time.Minute), "minute")
}

// printMoved says which agents a change moved off models it stopped
// serving (agent.Reseat).
func printMoved(moved []agent.Move) {
	for _, m := range moved {
		if m.Error != "" {
			fmt.Println("!", m.String())
			continue
		}
		fmt.Println(green.Render("✓"), "moved", m.String())
	}
}

// editPicks works out a provider's picks from `magpie provider models <id>
// args…`: plain ids replace them, all (or -) gives the default back, and
// +id / -id add one to or take one out of the models exposed now, so a
// user adding a model keeps the rest (MOMO on Discord: 35 exposed → 8).
func editPicks(p provider.Provider, args []string) ([]string, error) {
	if len(args) == 1 && (args[0] == "-" || args[0] == "all") {
		return nil, nil
	}
	edits := 0
	for _, a := range args {
		if len(a) > 1 && (a[0] == '+' || a[0] == '-') {
			edits++
		}
	}
	if edits == 0 {
		return slices.Clone(args), nil
	}
	if edits != len(args) {
		return nil, fmt.Errorf("give either the whole list (magpie provider models %s a b c) or only changes (+a -b), not both", p.ID)
	}
	picks := slices.Clone(p.Models)
	if len(picks) == 0 {
		// no picks yet: the change is to the models exposed by default
		for _, m := range p.Exposed() {
			picks = append(picks, m.ID)
		}
	}
	for _, a := range args {
		id := strings.TrimPrefix(a[1:], p.ID+"/")
		if a[0] == '+' {
			if !slices.Contains(picks, id) {
				picks = append(picks, id)
			}
			continue
		}
		i := slices.Index(picks, id)
		if i < 0 {
			return nil, fmt.Errorf("%s/%s isn't exposed, so there is nothing to take out", p.ID, id)
		}
		picks = slices.Delete(picks, i, i+1)
	}
	if len(picks) == 0 {
		// no picks means the default list, not none
		return nil, fmt.Errorf("that leaves no model exposed · to serve none of %s's models: magpie provider models %s none; to keep them for routing groups alone: magpie provider listed %s no", p.Name, p.ID, p.ID)
	}
	return picks, nil
}

// namedPicks are the picks args names, for Provider.ByHand: every id of a
// whole list, and each +id of a change. Those of them a ChatGPT or Copilot
// account's list doesn't have are offered as typed (provider.Save), where
// a pick kept from before is not once the list drops it.
func namedPicks(pid string, picks, args []string) []string {
	var out []string
	for _, a := range args {
		if len(a) > 1 && a[0] == '+' {
			a = strings.TrimPrefix(a[1:], pid+"/")
		}
		if slices.Contains(picks, a) {
			out = append(out, a)
		}
	}
	return out
}

// routingGroupsByModel records the groups routing to a provider's models
// before a save rebuilds found groups and pattern matches (#9080)
func routingGroupsByModel(pid string) map[string][]string {
	out := map[string][]string{}
	find := provider.GroupFinder()
	for _, g := range provider.Groups() {
		_, members, _ := find(provider.GroupPrefix + g.ID)
		for _, m := range members {
			if m.Provider.ID == pid && !slices.Contains(out[m.Model], g.ID) {
				out[m.Model] = append(out[m.Model], g.ID)
			}
		}
	}
	return out
}

// printPicksChange says what a change to a provider's picks did: how many
// models were exposed before and after, and which went or came. A list
// that replaced the old one says so, and how to add one instead.
func printPicksChange(before, after provider.Provider, args []string, groupsByModel map[string][]string) {
	asked := after.Models
	if q, err := provider.Find(after.ID); err == nil {
		after = *q // as saved: a remote magpie's pick its list dropped is set aside (goneKeptAside)
	}
	ids := func(p provider.Provider) []string {
		var out []string
		for _, m := range p.Exposed() {
			out = append(out, m.ID)
		}
		return out
	}
	was, now := ids(before), ids(after)
	var gone, added []string
	for _, id := range was {
		if !slices.Contains(now, id) {
			gone = append(gone, id)
		}
	}
	for _, id := range now {
		if !slices.Contains(was, id) {
			added = append(added, id)
		}
	}
	replaced := len(args) > 0 && !strings.HasPrefix(args[0], "+") && !(len(args[0]) > 1 && args[0][0] == '-')
	if len(args) == 0 {
		replaced = true // provider set models=
	}
	what := "exposed models"
	if replaced && len(after.Models) > 0 {
		what = "exposed models replaced"
	}
	fmt.Println(green.Render("✓"), what+":", len(was), "→", len(now))
	list := func(ms []string) string {
		if len(ms) > 8 {
			return strings.Join(ms[:8], ", ") + fmt.Sprintf(" … %d more", len(ms)-8)
		}
		return strings.Join(ms, ", ")
	}
	if len(added) > 0 {
		fmt.Println(" ", green.Render("+"), list(added))
	}
	if len(gone) > 0 {
		fmt.Println(" ", amber.Render("-"), list(gone))
	}
	if replaced && len(gone) > 0 && len(after.Models) > 0 {
		fmt.Println(muted.Render("  the ids given are now the whole list · to add one and keep the rest: magpie provider models " + after.ID + " +<model>"))
	}
	for _, id := range gone {
		for _, group := range groupsByModel[id] {
			fmt.Println(" ", amber.Render("!"), after.ID+"/"+id, "is a member of group", provider.GroupPrefix+group, "and will stop being routed to")
		}
	}
	avail := map[string]bool{}
	for _, m := range after.Available() {
		avail[m.ID] = true
	}
	for _, id := range added {
		if len(avail) > 0 && !avail[id] {
			fmt.Println(" ", amber.Render("!"), after.ID+"/"+id, muted.Render("isn't in "+after.Name+"'s list; exposed as given"))
		}
	}
	for _, id := range asked {
		if !slices.Contains(after.Models, id) && slices.Contains(after.Delisted, id) {
			fmt.Println(" ", amber.Render("!"), after.ID+"/"+id, muted.Render("left "+after.Name+"'s list; set aside until it lists it again"))
		}
	}
}

// refreshEveryCmd shows, or sets, how often the gateway fetches a
// provider's list by itself (#2135).
func refreshEveryCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 2 {
		return fmt.Errorf("magpie provider refresh-every <id> [30m|6h|1d|off]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		if err := provider.SetRefreshEvery(p.ID, rest[1]); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if d := p.RefreshInterval(); d > 0 {
		fmt.Printf("%s · its model list is fetched by the gateway every %s (magpie serve, or the app, running)\n", p.Name, p.RefreshSchedule())
	} else {
		fmt.Printf("%s · its model list is fetched only when asked (magpie provider refresh %s, or Fetch models)\n", p.Name, p.ID)
	}
	return nil
}

// autoIncludeCmd shows, or sets, the rules a provider's newly listed models
// are exposed by (#2135); none clears them.
func autoIncludeCmd(rest []string) error {
	if len(rest) < 1 {
		return fmt.Errorf("magpie provider auto-include <id> [rule…|none]")
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		rules := rest[1:]
		if len(rules) == 1 && (rules[0] == "none" || rules[0] == "off") {
			rules = nil
		}
		taken, err := provider.SetAutoInclude(p.ID, rules)
		if err != nil {
			return err
		}
		if len(taken) > 0 {
			fmt.Println(green.Render("+"), "exposed now, as its rules match them:", strings.Join(taken, ", "))
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	if len(p.AutoInclude) == 0 {
		fmt.Printf("%s · no auto-include rules: a newly listed model is exposed as its picks say\n", p.Name)
		return nil
	}
	fmt.Printf("%s · a newly listed model is exposed when one of these matches its id: %s\n", p.Name, strings.Join(p.AutoInclude, " "))
	return nil
}

// patienceArg reads patience=: off, default, or a time up to
// provider.PatienceLongest seconds, as 90, 90s or 2m.
func patienceArg(v string) (int, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "off", "no", "none", "0":
		return provider.PatienceOff, nil
	case "default", "":
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		n, nerr := strconv.Atoi(v)
		if nerr != nil {
			return 0, fmt.Errorf("patience=off|default|<time, e.g. 2m>, not %q", v)
		}
		d = time.Duration(n) * time.Second
	}
	if d == 0 {
		return provider.PatienceOff, nil
	}
	if d < 0 || d > provider.PatienceLongest*time.Second {
		return 0, fmt.Errorf("patience is at most %s, not %q", provider.PatienceLongest*time.Second, v)
	}
	return int((d + time.Second - 1) / time.Second), nil
}

// billingWord is how a provider bills, in words (provider.BillingKind).
func billingWord(b string) string {
	switch b {
	case provider.BillingPlan:
		return "plan"
	case provider.BillingPAYG:
		return "pay as you go"
	case provider.BillingMixed:
		return "plan and pay as you go"
	}
	return b
}

// listChangeNote is how a fetched list differs from the one before it
// (provider.ListChange), as the app's Fetch models says it: "3 new models
// · 1 fewer model", or "same as last time"; nothing on a first fetch.
func listChangeNote(c *provider.ListChange) string {
	if c == nil {
		return ""
	}
	var parts []string
	switch n := len(c.Added); {
	case n == 1:
		parts = append(parts, "1 new model")
	case n > 1:
		parts = append(parts, fmt.Sprintf("%d new models", n))
	}
	switch n := len(c.Removed); {
	case n == 1:
		parts = append(parts, "1 fewer model")
	case n > 1:
		parts = append(parts, fmt.Sprintf("%d fewer models", n))
	}
	if len(parts) == 0 {
		return "same as last time"
	}
	return strings.Join(parts, " · ")
}

// retriesCmd shows or sets a provider's own retry rules (#10287, HeavenZhi
// on X): count= how many times a failed request is asked again, on= the
// status codes asked again, pass= those handed to the agent at once; each
// default to go back to Settings'.
func retriesCmd(rest []string) error {
	const usage = "magpie provider retries <id> [count=0..10|default] [on=<codes>|default] [pass=<codes>|default]"
	if len(rest) < 1 {
		return errors.New(usage)
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	count, on, pass := p.RetryCount, p.RetryCodes, p.PassCodes
	for _, a := range rest[1:] {
		k, v, ok := strings.Cut(a, "=")
		v = strings.TrimSpace(v)
		if v == "default" {
			v = ""
		}
		switch {
		case !ok:
			return errors.New(usage)
		case k == "count" && v == "":
			count = nil
		case k == "count":
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("count is 0 to %d or default, not %q", settings.RetryCountMost, v)
			}
			count = &n
		case k == "on":
			on = v
		case k == "pass":
			pass = v
		default:
			return errors.New(usage)
		}
	}
	if err := settings.RetryRulesOK(count, on, pass); err != nil {
		return err
	}
	if len(rest) > 1 {
		p.RetryCount, p.RetryCodes, p.PassCodes = count, on, pass
		if err := provider.Save(*p); err != nil {
			return err
		}
	}
	times := "as in Settings"
	if count != nil {
		times = strconv.Itoa(*count)
	}
	or := func(s string) string {
		if s == "" {
			return "as in Settings"
		}
		return s
	}
	fmt.Printf("%s · asked again: %s · on: %s · to the agent at once: %s\n", p.Name, times, or(on), or(pass))
	return nil
}
