# magpie reference

The full manual: every agent magpie wires, every provider option, the gateway, routing, plugins, the CLI, Docker, sync and the files magpie keeps. For the overview, see the [README](../README.md).

Renamed a project folder? See [relocating Claude Code sessions](session-relocation.md).

Every plan you pay for, in one pool, for any agent: Claude Code on your
ChatGPT Pro, Codex on your Claude Max, Claude Desktop on your GLM Coding
Plan. When one runs out, the next takes over. Memory, skills and MCP servers
aren't tied to one agent either. [usemagpie.ai](https://usemagpie.ai)

[![Discord](https://img.shields.io/badge/Discord-join%20the%20community-5865F2?logo=discord&logoColor=white)](https://discord.gg/vGSnD3ZKQF)

`magpie` is a single screen that lists each AI agent on your machine and
the model it is set to. Click a value, pick a model. That is the whole app.

It lives in the menu bar: click the icon and a panel drops down; the same
screen also opens as a normal window (`magpie`, or *Open magpie* in the tray menu),
which opens on the page you last left, as a Mac app comes back as it was,
and there is a terminal version (`magpie tui`) and a plain CLI. The
terminal version serves the gateway while it is open when no other magpie
(the app, `magpie web`, `magpie serve`) does, and says so on its status
line; agents connected to magpie lose it when it quits.

```
  ◉ magpie

  ▸ Claude Code   claude-fable-5-1[1m]                        ~/.claude/settings.json
    Codex         gpt-6-astra   effort medium
    Gemini CLI    gemini-3.1-pro
    OpenCode      anthropic/claude-sonnet-5   small anthropic/claude-haiku-4-5
    MiMo Code     anthropic/claude-sonnet-5
    Pi            openrouter/z-ai/glm-5.2:batch
    Goose         anthropic/claude-sonnet-5
    Cursor CLI    auto
    Copilot CLI   claude-fable-5

  ↑↓ agent  ·  ←→ field  ·  ↵ change  ·  s save profile  ·  p profiles  ·  q quit
```

- **One binary.** About 30 MB with the desktop app (it uses the system
  webview through [Wails](https://wails.io), nothing bundled; a 15 MB
  download on a Mac), and under 30 MB for the terminal-only build. macOS,
  Linux and Windows.
- **Edits config files surgically.** Only the one key you change is touched;
  comments, ordering and indentation in your `settings.json`, `config.toml`,
  `opencode.jsonc` or `config.yaml` survive intact. Writes are atomic.
- **One endpoint for every agent.** magpie runs a local gateway that speaks
  OpenAI chat completions, OpenAI Responses and the Anthropic Messages API,
  and forwards to whichever vendor serves the model. Codex, Claude Code,
  OpenCode and the rest all point at `http://127.0.0.1:3425/v1` and pick
  from one catalog; the translation between APIs happens in magpie, streaming
  and tool calls included.
- **Your subscriptions, shared.** Sign in to Claude Code, Codex (ChatGPT)
  or Copilot and that login shows up as a provider: every other agent can
  use its models through the gateway, with nothing copied and no key to
  paste.
- **Providers with one field.** Pick a preset (Anthropic, OpenAI, Gemini,
  Amazon Bedrock and its Mantle endpoint, DeepSeek, Kimi, GLM, MiniMax, StepFun, LongCat, Qwen, Baidu Qianfan, Tencent Cloud Token Plan,
  Huawei Cloud MaaS, Volcengine Ark, Mistral, Groq, Nous Portal, Meta Model API, xAI, OpenRouter, Cloudflare Workers AI, Synthetic, ai&, Together,
  Fireworks, Fireworks Nexus, SiliconFlow, NVIDIA NIM, ModelScope, AiHubMix, PipeLLM, 302.AI, Ollama, LM Studio…),
  paste a key, done. Custom vendors need a name and a base URL. magpie never
  reads keys from your shell environment.
- **Real model lists, nothing compiled in.** With a key in hand magpie asks
  the vendor which models it serves and offers exactly those; the
  [models.dev](https://models.dev) catalog fills in names, reasoning efforts
  and the list for vendors that have none (a model the vendor's own entry
  doesn't list is named as the other providers serving it name it, so
  glm-5-turbo reads GLM-5-Turbo under Zhipu as under ZCode; an Azure
  deployment keeps its own name), and refreshes itself in the
  background once it goes stale. Where models.dev can't be reached, the
  last copy fetched keeps answering, a first run answers from the copy
  magpie ships with, and a failed fetch is tried again within minutes,
  through the proxy set in Settings. Choose which models each provider exposes,
  or expose them all — a model released this morning is in the picker on
  the next refresh.
- **Each agent's own model list.** Under an agent's name on the Agents page,
  "Showing 5 / 32 models" opens its list: click a model to take it out of
  that agent's picker (Codex's `/model` included, its ChatGPT models too) or
  put it back; other agents still use it, and a new model is shown. Its
  "Only models I pick" switch turns the list around: the models ticked
  when it is switched on stay (every one shown, so it hides none until
  some are unticked or the agent is narrowed to a few providers), and a model added later, of any provider,
  stays out of that agent's picker and its config until it is ticked
  (`magpie visible <agent> --only-picked`, back with `--show-new`). With
  "Add models I pick in a provider" on beside it, a model ticked in a
  provider's editor, as the provider is added or later, is ticked there too
  (`magpie visible <agent> --provider-picks`); other new models still wait.
  A model asked for by name still works either way.
- **Profiles.** Snapshot every agent's settings under a name and switch all of
  them back in one move. The profile in use, the one applying would change
  nothing, is ticked, the tray panel's Profiles button shows its name, and
  `magpie profiles` marks it ✓.
- **Real logos, no framework.** Plain HTML over the system webview; brand
  icons from [lobehub/icons](https://github.com/lobehub/lobe-icons).

## Agents

| Agent        | File                              | Fields          |
| ------------ | --------------------------------- | --------------- |
| Claude Code  | `~/.claude/settings.json`         | provider, model, opus/sonnet/haiku/fable, auto mode, sign-in (through magpie) |
| cc-haha (Claude Code Haha) | `cc-haha/providers.json` in `$CLAUDE_CONFIG_DIR`, else `~/.claude` | model (cc-haha's own Magpie preset as a provider entry: the gateway's address, no key, the model as main and each tier, each model's window and reply limit; made the active provider. What was active, and a Magpie entry of your own as it was, put back on Disconnect; start a new session to use it). Library: Claude Code's `CLAUDE.md`, skills and `~/.claude.json`, which cc-haha reads too |
| Claude Desktop | `Claude/` + `Claude-3p/configLibrary/` in `~/Library/Application Support` (`%LOCALAPPDATA%` on Windows, `~/.config` on Linux). A Desktop installed as an MSIX package on Windows keeps them in its package instead (`%LOCALAPPDATA%\Packages\Claude_<publisher>\LocalCache\Local`, or `AnthropicPBC.Claude_<publisher>` for the Store's package, its own data in `LocalCache\Roaming\Claude`). Desktop 2.31226 and later, packaged, reads the real `%LOCALAPPDATA%\Claude-3p` instead, so for a packaged Desktop magpie writes both ([`desktopdir`](../internal/desktopdir/desktopdir.go)) | provider (its third-party gateway mode: Code and Cowork on magpie, no Anthropic sign-in; restart Desktop), opus/sonnet/haiku/fable, subagent model and subagent effort (magpie's settings, applied by the gateway to subagent tool turns; no restart) |
| Codex        | `~/.codex/config.toml`            | provider, model, effort |
| Gemini CLI   | `~/.gemini/settings.json`, `~/.gemini/.env` | auth, model |
| OpenCode     | `~/.config/opencode/opencode.json(c)` (`$OPENCODE_CONFIG_DIR`) | model, small |
| TeleAgent (one row per account, `teleagent#<uid>`; `teleagent` resolves only when it is the unique prefix) | `~/.config/TeleAgent/users/<uid>/TeleAgent.jsonc` | model, small (all accounts share the `teleagent` model list and `magpie-teleagent` key; original `provider.magpie` and `enabled_providers` are restored on Disconnect). Library: `AGENTS.md`, OpenCode-shaped MCP entries and `skills` beside the config; skills are copies by default, with an explicit per-account link setting taking precedence |
| OpenChamber  | `~/.config/openchamber/preferences.json` (`$OPENCHAMBER_DATA_DIR`; magpie's provider in OpenCode's config) | model, small (its own defaults, over OpenCode's); its OpenCode lists the models picked for OpenChamber |
| MiMo Code    | `~/.config/mimocode/mimocode.json(c)` | model, small |
| DevEco Code  | `~/.config/deveco/deveco.json(c)` (`$DEVECO_CONFIG_DIR`; its key is `magpie-deveco`, as parts of it send OpenCode's User-Agent) | model, small |
| Pi           | `~/.pi/agent/settings.json`       | model           |
| StepCode     | `~/.stepcode/config.toml` (+ `models.json`; `$STEP_CODING_AGENT_DIR`, `$STEPCODE_CONFIG_DIR`) | model |
| MothX        | `~/.mothx/settings.json` (`$MOTHX_DIR`; `%APPDATA%\mothx` on Windows) | model, thinking (`defaultProvider`/`defaultModel`/`defaultThinkingLevel`; magpie as the provider `magpie` beside the user's own, `openai-chat` with `thinkingFormat: "openai"`) |
| PenguinHarness | `~/.penguin/data/default_project/.project_config.toml` (`$PENGUIN_HOME`, `$PENGUIN_PROJECT_ID`; the same on Windows) | model (`default_model`; magpie as `[providers.magpie]`, `openai-responses`, and its models as `[[models]]` entries of that provider) |
| Aside        | `~/.aside/u/0/settings.json` (+ `models.json`; the first account, the only one magpie wires) | model, effort, fast, standard, deep, visual, image |
| OmO (omo-ai) | `~/.omo/agent/settings.json` (+ `models.json`; `$OMO_CODING_AGENT_DIR`, `$SENPI_CODING_AGENT_DIR`) | model |
| Prime Agent  | `~/.prime/agent/settings.json` (+ `models.json`; `$PRIME_AGENT_CODING_AGENT_DIR`) | model, thinking (Pi's fields; its key `magpie-prime-agent` names it, since its requests carry no User-Agent; the global settings alone, `allowedModels` and `subagentDefaultModel` left as they are) |
| mu           | `~/.mu/agent/settings.json` (+ `models.json`; `$MU_AGENT_DIR`, `$KYRN_AGENT_DIR`, `$MU_CODING_AGENT_DIR`, `$KYRN_CODING_AGENT_DIR`, or `~/.kyrn/agent` while there is no `~/.mu`) | model, thinking (Pi's fields; its key `magpie-mu` names it, since its requests say `pi/<version>`; the desktop app uses the same folder; its judge in `~/.mu/mu.json` left alone) |
| Feynman      | `~/.feynman/agent/settings.json` (+ `models.json`; `$FEYNMAN_HOME/.feynman/agent`) | model, thinking (Pi's fields; its key `magpie-feynman` names it, since its requests say `pi/<version>`; `FEYNMAN_MODEL` or `--model` still overrides it for that run; its memory and sessions left alone) |
| Goose        | `~/.config/goose/config.yaml`     | model           |
| Cursor CLI   | `~/.cursor/cli-config.json`       | model           |
| Zed          | `~/.config/zed/settings.json` (`$XDG_CONFIG_HOME` on Linux, `%APPDATA%\Zed` on Windows) | model (a `magpie` OpenAI-compatible provider; its catalog in Zed's picker) |
| VS Code (Chat) | `~/Library/Application Support/Code/User/settings.json` + `chatLanguageModels.json` (`~/.config/Code/User` on Linux, `%APPDATA%\Code\User` on Windows) | model (`chat.defaultModel`; a `magpie` Custom Endpoint group, its catalog in Chat's model picker; VS Code 1.122+, no Copilot sign-in or key needed). Each profile's own pair under `User/profiles/<id>/` (listed in `globalStorage/storage.json`) gets the same, unless the profile uses the default's |
| VS Code Insiders (Chat) | the same files under `Code - Insiders/User` in place of `Code/User` | as VS Code, a row of its own; its models send the token `magpie-vscode-insiders`, since its chat's User-Agent is VS Code's |
| VSCodium (Chat) | the same files under `VSCodium/User` in place of `Code/User` | as VS Code, a row of its own; its models send the token `magpie-vscodium`, so Usage counts them as VSCodium; its Chat features must be turned on (`chat.disableAIFeatures=false`, and `defaultChatAgent` plus `trustedExtensionAuthAccess` for GitHub.copilot-chat in its product.json). With the Marketplace's GitHub Copilot Chat 0.48.1, which has no Custom Endpoint provider, the group is written for its OpenAI Compatible provider (`customoai`, the token sent as `x-api-key`), which lists models only while Copilot Chat is signed in to GitHub with a personal Copilot plan |
| Zoo Code (VS Code) | VS Code's `Code/User/settings.json` (and each profile's): `zoo-code.autoImportSettingsPath` names `globalStorage/zoocodeorganization.zoo-code/settings/magpie-import.json` beside it | model (one provider profile `magpie`, OpenAI Compatible, imported by Zoo Code at start-up) |
| Copilot (JetBrains) | `byok.json` in `~/.config/github-copilot` (`$XDG_CONFIG_HOME/github-copilot` when set, `%USERPROFILE%\AppData\Local\github-copilot` on Windows), the Copilot language server's own file, which Xcode's and Eclipse's Copilot read too | provider (a `magpie` custom endpoint provider beside the user's: every magpie model at the gateway's `/v1/chat/completions`, sent with `magpie-copilot-jetbrains`; a model hidden in Manage Models stays hidden through a sync; off removes magpie's three keys alone). Found by the `github-copilot-intellij` plugin in a JetBrains IDE or Android Studio. Listed after the IDE restarts, and only while Copilot is signed in to GitHub on a plan with Bring Your Own Key (Free, Pro, Pro+; Business and Enterprise when the organisation allows it); the model is picked in Copilot Chat |
| JetBrains Air | `acp.json` in `~/Library/Application Support/JetBrains/Air` (`~/.config/JetBrains/Air` on Linux, `%APPDATA%\JetBrains\Air` on Windows) + `magpie-opencode.json` beside it | model (a `Magpie` ACP agent: OpenCode's `opencode acp` on magpie's provider alone, its models and routing groups in Air's model menu; needs OpenCode installed) |
| Air (JetBrains IDEs) | `~/.jetbrains/acp.json` (`%USERPROFILE%\.jetbrains\acp.json` on Windows; the Air plugin in 2026.2+ IDEs, shared with AI Assistant's custom agents) + `magpie-opencode.json` beside it | model (the same `Magpie` ACP agent as the Air app's, in Air's agent menu in the IDE; needs OpenCode installed; a `Magpie (WSL <distro>)` agent too for each running WSL distro that has OpenCode, for WSL projects) |
| Copilot CLI  | `~/.copilot/settings.json`        | model           |
| Crush        | `~/.config/crush/crush.json`      | large, small    |
| DeepSeek Harness (dsh) | `~/.dsh/profiles/*/cordis.patch.yml` (`$DSH_HOME`; a custom provider, Magpie, its key `MAGPIE_GATEWAY_KEY` in `~/.dsh/.env` and dsh's own key store `~/.dsh/.credentials.yaml`, which the desktop app reads; on one of magpie's models its `web-search-deepseek` row also goes to the gateway, which searches with the model or Settings › Models › Web search, unless dsh has a `DEEPSEEK_API_KEY` or a row of your own), or `~/.dsh/config.yaml` before dsh 0.1.5 | model, effort, protocol |
| Reasonix Studio (2.x, or a native Go `reasonix` 2.x / 1.39.x CLI) | `~/.reasonix/config.toml` + `.env` (`%APPDATA%/reasonix` on Windows; `$REASONIX_HOME`) | model (Executor), planner (Plan), effort (a dedicated `magpie` provider, shared by Studio and the native CLI) |
| Command Code | `~/.commandcode/settings.json` (+ `providers.json`) | model |
| fx           | `~/.fx/settings.json`             | model (a keyless `magpie` provider) |
| omp (oh-my-pi) | `~/.omp/agent/config.yml` (+ `models.yml`) | model |
| Devin        | `~/.config/devin/config.json` (`%APPDATA%\devin\config.json` on Windows) | model |
| Hermes Agent | `~/.hermes/config.yaml` (`%LOCALAPPDATA%\hermes` on Windows; `$HERMES_HOME`), and each profile's under `profiles/` | model |
| Mister Morph | `~/.morph/config.yaml` (`$MISTER_MORPH_CONFIG`) | model, effort (`llm` on the gateway as `openai_response_compatible`, the Responses API; what it had comes back when you switch away) |
| Kimi Code    | `~/.kimi/config.toml` (`$KIMI_SHARE_DIR`) | model (a `magpie` provider; magpie's models in Kimi's /model) |
| Qwen Code    | `~/.qwen/settings.json` (`$QWEN_HOME`) | model (1.x, told by the installed CLI's version, or by the file's `providers` when it can't be learned: a `providers.magpie` member at the gateway with the catalog as its `models[]`, the pick's bare wire id as its `model`, the key naming qwen as its `apiKey`, and `model.name` `magpie/<wire id>`; 0.x: `modelProviders.openai` entries on a `MAGPIE_QWEN_API_KEY` env var in the settings' `env`, bare wire ids. Both: `security.auth.selectedType` openai while wired. A 0.x wiring of magpie's own in a file a 1.x qwen reads is rewired on the next sync. 1.x has no compact share setting. Each model says what it takes: 1.x's `capabilities.vision` and `capabilities.thinking` (`modes`, and the levels of low to max it has), 0.x's `generationConfig.modalities` (image, and the pdf, audio and video its source lists); one the user wrote there by hand stays) |
| Muse Code    | `~/.config/muse/settings.json` (`$XDG_CONFIG_HOME`) | model (endpoint_transport to the gateway, auth none; magpie's models in Muse's list) |
| Empryo       | `~/.empryo/config.json` | defaultModel (a `magpie` provider at the gateway in `providers`) |
| nanobot      | `~/.nanobot/config.json` | model (`agents.defaults`: provider `magpie`, model `magpie/<id>` and its context window; a `magpie` provider at the gateway in `providers`. A `modelPreset` that would go over it is stashed and put back on off. Its gateway and WebUI take a change at their next reply) |
| miniQ        | `~/.local/share/miniq/settings.json` (`%LOCALAPPDATA%\miniq` on Windows, `$MINIQ_DATA_DIR` or the folder `miniq-data-dir.json` names) | model (`provider`: `baseUrl` at the gateway's `/v1`, miniQ's own key, `model` the catalog id, `apiProtocol` `chat_completions`; the user's provider is stashed whole and put back on off. A running daemon is told through its `settings.update` RPC) |
| Paimon       | `~/.config/paimon/config.json` (`$PAIMON_CONFIG_HOME`) | model (`model` `litellm:<id>`, `providers.litellm` at the gateway with magpie's key, and `compaction.context_window` the model's window; what the user had in all three is stashed and put back on off. Paimon reads it at start-up) |
| Ante         | `~/.ante/catalog.json` and `settings.json` (`$ANTE_HOME`) | provider, model (a `magpie` provider on OpenAiCompatible, with no auth of magpie's: the gateway lets this machine in with any token and Ante counts a provider with none as authenticated; magpie's models in Ante's model picker, and Ante started on magpie, which is what its settings' `provider` decides) |
| AstrBot      | `data/cmd_config.json` under `$ASTRBOT_ROOT`, else `~/.astrbot` (the desktop app's) | model (a `magpie` entry in `provider_sources` and magpie's models in `provider`, the user's own entries kept; the default chat model in `agent_runner.config.model.provider_id`, or `provider_settings.default_provider_id` on AstrBot before 4.28's agent runner; restart AstrBot after connecting; Docker installs aren't reached) |
| QwenPaw      | each agent's `agent.json` in its workspace (`~/.qwenpaw/workspaces/<agent>`, the agents listed in `config.json`), under `$QWENPAW_WORKING_DIR`, else a legacy `~/.copaw`, else `~/.qwenpaw` | model (a `magpie` custom provider in `providers/custom/magpie.json` under QwenPaw's secret folder, `$QWENPAW_SECRET_DIR` or `~/.qwenpaw.secret`, OpenAI Chat at the gateway with magpie's models; the agent's `active_model` set to it, what was there put back on Disconnect; one row per agent, `qwenpaw` the default and `qwenpaw#<id>` the others; an agent on an ACP backend isn't listed; restart QwenPaw after the first connect), effort (the agent's `thinking_level`; magpie's models with reasoning levels are declared `thinking_param_style: "effort"` so QwenPaw applies it) |
| OpenClaw     | `openclaw.json` in `~/.openclaw` (`$OPENCLAW_CONFIG_PATH`, `$OPENCLAW_STATE_DIR`, `~/.openclaw-<profile>` for `$OPENCLAW_PROFILE`, `~` as `$OPENCLAW_HOME`) | model (a `magpie` provider in `models.providers`, `openai-completions`, with magpie's models in it; `agents.defaults.model`'s primary set to it, what was there put back on Disconnect; `magpie/*` added to a `modelPolicy.allow` that doesn't let all of magpie's models through; the user's own keys in the provider and its models kept; a chat already on a model keeps it until `/model default`) |
| jcode        | `config.toml` in `$JCODE_HOME`, else `~/.jcode` | model (a `[providers.magpie]` profile, `openai-compatible`, with magpie's models in it; `[provider] default_provider`/`default_model` set to it, what was there put back on Disconnect; the user's own keys in the profile, such as `headers` and a model's `reasoning_effort`, kept; restart open jcode sessions after connecting) |
| Dim (alpha, `dima`) | Dim's built-in **Magpie** provider, through Dim's own daemon (`$DIMCODE_HOME`, else `~/.dimcode-alpha`), and magpie's own `dim.json` beside its settings | model (Dim's Magpie provider gets the gateway's `/v1` and magpie's key, is turned on and made Dim's model, so a plain `dima` runs on magpie; no other provider is touched, and a key or address you set on the Magpie entry yourself is kept. Picking Dim's own again turns the entry off and puts back the model Dim was on. When Dim's daemon can't be reached, a `dima` function in your shell profiles starts it with `DIM_BASE_URL`, `DIM_API_KEY`, `DIM_MODEL` and the token limits for that run instead) |
| Mistral Vibe | `config.toml` in `$VIBE_HOME`, else `~/.vibe` | model (a `[[providers]]` entry named magpie with the gateway's `/v1` and the key as an `Authorization` header in `extra_headers`, since Vibe reads keys only from the environment; one `[[models]]` entry per model, aliased `magpie/<provider>/<model>`; `active_model` set to the alias, what was there put back on Disconnect; a `thinking` level the user set on a model kept; restart open vibe sessions after connecting). Vibe Desktop (bundle `ai.mistral.lechat.desktop`; `le-chat-desktop\Vibe.exe` on Windows) runs the same app server on the same file, lists the agent with no CLI installed, and reads the file when a chat starts |
| Bub | `config.yml` in `$BUB_HOME`, else `~/.bub` | model (a `providers.magpie` entry, Republic's `magpie` type with the gateway's `/v1` and the key naming Bub, `openai` on a Bub 0.5 install; `model` set to `magpie:<provider>/<model>`, what was there, and an entry of your own named magpie, put back on Disconnect; Bub lists the provider's models itself; restart open bub sessions after connecting) |
| oi | `config.json` in `$XDG_CONFIG_HOME/oi`, else `~/.config/oi` (on Windows too) | model (a `providers.magpie` entry, chat completions at the gateway's `/v1` with no key and the catalog as its models, each with its window and reply limit; `model` set to `magpie/<provider>/<model>`; what was there, and an entry of your own named magpie, put back on Disconnect; restart open oi sessions after connecting) |
| MiniMax Code (mcode) | `~/.minimax/config.yaml` (`$MINIMAX_DATA_DIR`, or the folder the desktop app moved it to) | model (a `magpie` custom provider; magpie's models in its /model). A profile (`mcode --profile <name>`, `~/.minimax-<name>`) is a row of its own; connecting it adds magpie's models and keeps its default model |
| Droid (Factory) | `~/.factory/settings.json` (`$FACTORY_HOME_OVERRIDE`) | model (magpie's models as BYOK `customModels`, in Droid's /model) |
| Cline (CLI)  | `~/.cline/data/settings/providers.json` (`$CLINE_DIR`) | model, effort (magpie takes its openai-compatible provider) |
| Qoder (CLI)  | `~/.qoder/settings.json` (`$QODER_CONFIG_DIR`) | model, effort (a `magpie` custom provider; needs a Qoder plan with BYOK) |
| Qoder CN (CLI) | `~/.qoder-cn/settings.json` (`$QODERCN_CONFIG_DIR`) | model, effort (as Qoder; its own accounts, a Qoder CN plan with BYOK) |
| Grok Build CLI | `~/.grok/config.toml` (`$GROK_HOME`) | model, effort |
| Kigi         | `~/.kigi/config.toml` (`$KIGI_SHARE_DIR`) | model, effort (Grok Build's tables; Kigi is its fork) |
| Grok App     | `agent-home/config.toml` in its data folder (`$GROK_APP_HOME`, else `~/Library/Application Support/com.grokapp.grok-app`, `%APPDATA%\grokapp\grok-app\data`, `$XDG_DATA_HOME/grok-app`, or `~/.grok-app`) | model (a `[model.magpie]` custom provider under Accounts, with magpie's models and their effort levels in `app_models`; the route, `[models] default`, stays until the user presses Use on magpie there (one of the App's own routes picked in magpie is written as the route, and magpie's channel goes); a route an older magpie set to `magpie` is put back once; Disconnect drops the channel and puts the route back only if it is still `magpie`, else the one it was on before Connect if none is left; a model or default effort picked in the App kept; instructions, MCP and skills are the Library's Grok App row on agent-home; RTK has no hook for it or for Grok Build) |
| ZCode        | `~/.zcode/v2/provider_config.json` and `config.json`, under the data folder moved in ZCode's settings (`dataBaseDir`); `~` is `$HOME` when set, on Windows too, as ZCode reads it before `%USERPROFILE%` | provider (magpie's models in ZCode's picker) |
| WorkBuddy    | `~/.workbuddy/models.json` (`$WORKBUDDY_CONFIG_DIR`) | provider (magpie's models in WorkBuddy's picker) |
| WorkBuddy AI | `~/.workbuddy-ai/models.json` (the international build) | provider (magpie's models in WorkBuddy AI's picker) |
| CodeBuddy (CodeBuddy Code CLI, CodeBuddy IDE) | `~/.codebuddy/models.json` (`$WORKBUDDY_CONFIG_DIR`, then `$CODEBUDDY_CONFIG_DIR`; in WorkBuddy's folder it is WorkBuddy's file, written as WorkBuddy's row writes it), `settings.json` (`$CODEBUDDY_CONFIG_DIR`) | model (magpie's models in its list; the CLI session's model; the IDE picks from the list) |
| Raycast      | `~/.config/raycast/ai/providers.yaml` in the user's folder, on Mac and Windows | provider (a `magpie` entry in Raycast AI's Custom Providers, magpie's models in its model picker; Raycast Pro; the user's providers, `tools` and comments kept) |
| Kiro Crew    | `~/.kiro/crew/config.json` (`$KIROCREW_HOME`; `config.local.json` over it is left alone) | provider, harness (`agent.acp_backend`, and `agent.member_acp_backend` for a harness that can dispatch: an agent connected to magpie, so its models are magpie's: the one Crew is set to is connected along with it when it isn't yet, and disconnected with it again; the user's value is put back on Disconnect) |
| OpenPencil   | `openpencil/settings.json` in the config folder: `~/Library/Application Support` (macOS), `$XDG_CONFIG_HOME` or `~/.config` (Linux), `%APPDATA%` (Windows) | provider (a `magpie` entry in its `builtin_agents`, magpie's models in its chat's model picker; the user's entries and settings kept; refused while OpenPencil runs, as it writes the file back when it quits) |
| OpenBot      | `OpenBot/openbot-custom-providers-v1.json` in the app data folder: `~/Library/Application Support` (macOS), `%APPDATA%` (Windows), `$XDG_CONFIG_HOME` or `~/.config` (Linux) | provider (a keyless `magpie` endpoint at `/agent/openbot/v1`, magpie's models in its model picker; the user's endpoints kept; OpenBot reads it at start, so restart it) |
| Craft Agents | `~/.craft-agent/config.json` (or `$CRAFT_CONFIG_DIR`) | model (a keyless `pi_compat` connection `magpie` at `/agent/craft-agents/v1`, made the default; the user's connections and default kept and put back on off; new sessions use it) |
| Obsidian     | Copilot for Obsidian 4+'s `.obsidian/plugins/copilot/data.json` in each vault `obsidian.json` lists (`~/Library/Application Support/obsidian`, `%APPDATA%\obsidian`, `$XDG_CONFIG_HOME/obsidian`, Flatpak, Snap) | provider (a keyless `magpie` provider at `/agent/obsidian/v1`, magpie's models in Copilot's chat picker and the default; the user's settings kept; reload Copilot or restart Obsidian) |
| Tuanjie Cowork | `~/.codely/settings.json` | model (a `magpie` entry in `customModelProviders`, the gateway's `/v1` with Cowork's own key, and a `magpie` entry in `customModels` on `wireApi` `chat`; the user's providers and models kept; pick "<model> (magpie)" in Cowork's model menu once, restarting Cowork if it isn't listed yet) |
| NewMax       | `newmax.db` (SQLite, the row `app` of its `settings` table) in `$NEWMAX_USER_DATA_DIR`, else `~/.newmax` (every OS) | provider (a `magpie-gateway` entry in its `providers` and `providerOrder`, magpie's models in its model picker; the rest of the row kept byte for byte; refused while NewMax runs, as it writes its settings back whenever one changes) |
| PopAgent     | the data `providerSettings.document` in its defaults domain `ai.popagent.app` (macOS; the account's own, whatever HOME says) | provider (a custom provider with a fixed id, keyless at `<gateway>/agent/popagent/v1`, magpie's models in its model picker; the rest of the document kept byte for byte; refused while PopAgent runs, as it writes its providers back whenever one changes in it) |
| Tinycast     | the data `aiConnections` in its defaults domain `com.abueammar.tinycast` (macOS; the account's own, whatever HOME says) | provider (an `openAICompatible` connection with a fixed id, keyless at `<gateway>/agent/tinycast/v1`, magpie's models with their reasoning levels in its AI chat's model picker; the user's connections kept byte for byte; Tinycast reads it at start, so the row offers a Restart) |
| Wox          | `wox.db` (SQLite, its `wox_settings` row `AIProviders`) in the folder `~/.wox/.userdata.location` names, else `~/.wox/wox-user` (every OS) | provider (an entry of Wox's own `magpie` provider type, no alias, at the gateway's `/v1` with the key that names Wox; the user's other providers kept byte for byte, and one of their own named `magpie` put back on Disconnect; Wox lists magpie's models from the gateway's `/v1/models`; a running Wox holds what it read at start, so the row says to restart it and offers a Restart on macOS) |
| Juggler      | `accounts.json` and `credentials.json` in Juggler's config folder: `$JUGGLER_CONFIG_DIR`, else `~/.juggler` (macOS, Windows) or `$XDG_CONFIG_HOME/juggler`, `~/.config/juggler` (Linux) | provider (an `openai-compatible` account `custom-magpie` at the gateway's `/v1`, its key `custom_magpie_api_key` the one that names Juggler; the user's other accounts and keys kept byte for byte, and one of their own at `custom-magpie` put back on Disconnect; Juggler lists magpie's models from the gateway's `/v1/models`; a running Juggler lists its accounts as it starts, so the row says to restart it and offers a Restart on macOS) |
| NextAI Translator | `config.json` in its config folder `xyz.yetone.apps.openai-translator` (`~/Library/Application Support` on macOS, `%APPDATA%` on Windows, `$XDG_CONFIG_HOME` or `~/.config` on Linux) | model (`apiModel`; with it `provider` `OpenAI`, `apiURL` the gateway, `apiURLPath` `/v1/chat/completions` and `apiKeys` the key that names NextAI Translator; what the user had in those five is put back on Disconnect, every other setting kept byte for byte; NextAI lists magpie's models from the gateway's `/v1/models`; a running NextAI reads its settings as it starts, so the row says to restart it and offers a Restart on macOS) |
| DeepTutor | `data/user/settings/model_catalog.json` in Open DeepTutor's runtime home `Open DeepTutor/workspace` (`~/Library/Application Support` on macOS, `%LOCALAPPDATA%` on Windows, `$XDG_CONFIG_HOME` or `~/.config` on Linux) | model (a profile `llm-profile-magpie` in `services.llm.profiles`, binding `custom`, `base_url` the gateway's `/v1`, `api_key` the key that names DeepTutor, `api_format` `openai_chat`, made the active one through `services.llm.active_profile_id` and `active_model_id`; Disconnect takes it out and puts back the active ids the user had; the user's own profiles, embedding and search are kept as written; written under DeepTutor's own lock; a running DeepTutor keeps the chat settings it resolved, so the row says to restart it and offers a Restart on macOS; its Settings list magpie's embedding, speech, transcription and image models too, each on its own page; which one a knowledge base or a voice uses is picked there, and magpie never sets or changes it; its Search page can add magpie as well, which then searches with what Settings › Models › Web search has, through the profile's `service_overrides.search`, and is never made the search in use by magpie; Disconnect takes a search added from magpie out too, as DeepTutor's searches fail with its provider gone, and connecting again puts it back); MCP servers from the Library in `data/user/settings/mcp.json` beside it, under `servers` |
| PI-Desktop   | `pi.sqlite` (SQLite, its `providers` table; the key in `secrets/`, AES-256-GCM under `secrets/.machine-key`) in `$PI_DESKTOP_DATA_DIR`, else the data root of `PI-Desktop/storage-location.json` in the app data folder (`~/Library/Application Support`, `%APPDATA%`, `$XDG_CONFIG_HOME` or `~/.config`), else `~/.pi-desktop` | provider (a `magpie` row on Chat Completions at the gateway's `/v1` with PI-Desktop's own key, magpie's models merged into its `config_json`; the user's name, on/off, default model, per-model settings and other settings of the row kept; a running PI-Desktop lists it once restarted) |
| Pi Roam      | `models.json` of each of its Pis: `~/.config/pi/server/<name>/` on macOS and Windows, `$XDG_CONFIG_HOME/pi/server/<name>/` (else `~/.config`) on Linux | provider (`providers.magpie` with magpie's models as Pi's are written, and the key that names Pi Roam; the rest of each file, comments included, kept byte for byte; a Pi added later gets it too while Pi Roam is connected; Disconnect takes it out of each; a file magpie can't read is left alone, and the row says so; a Pi started with `--dir` isn't found) |
| GitHub Copilot | `data.db` (SQLite, its `model_providers` and `provider_models` tables) in `$COPILOT_HOME`, else `~/.copilot`, the folder Copilot CLI keeps its settings in (every OS) | provider (a `custom` provider `magpie` on Chat Completions at the gateway's `/v1`, keyless with an `Authorization` header naming GitHub Copilot, and one row per magpie model; the user's name, other settings and headers, their own providers and the models they added are kept; a running GitHub Copilot lists it once restarted) |
| LiveAgent    | `config.json` (JSONC, K-brain's) in `$LIVEAGENT_HOME`, else `$K_BRAIN_HOME`, else the folder `~/.liveagent/data-dir.json` points to, else `~/.liveagent` (every OS) | provider (`magpie`, `magpie-responses` and `magpie-anthropic` entries in its `providers`, each model on the one of the API it is served on natively: Chat Completions and Responses at the gateway's `/v1` as OpenAI providers whose request format the user can switch in LiveAgent and magpie keeps, Anthropic Messages at its root; magpie's models in its model picker; a model or provider of magpie's deleted in LiveAgent stays out; a default still K-brain's own demo model becomes magpie's first; refused while LiveAgent or its `k-brain` backend runs, as it writes its settings back whenever one changes) |
| T3 Code      | `~/.t3/userdata/settings.json` (`$T3CODE_HOME/userdata`) | provider (a `magpie` provider instance on Claude Code, magpie's models as its custom models; a `magpie-codex` instance on Codex, whose `launchArgs` are Codex's own `-c` overrides to magpie and a `magpie-codex-models.json` catalog beside the settings. The harness is picked in T3's model picker) |
| OpenMausBot  | `~/.openmausbot/config.json` (`$OMB_DATA_DIR`) | provider (a `magpie` engine in `instances`: OpenMausBot's own Claude endpoint shape, Claude Code with `ANTHROPIC_BASE_URL` at the gateway and magpie's models as its `endpointModels`, in its own `CLAUDE_CONFIG_DIR` under `providers/magpie`; with no `claude` CLI for OpenMausBot to run (one named on magpie's engine counts, and is kept), OpenMausBot's own OpenAI-compatible engine instead, back to the Claude endpoint once one is found: `openai-compat`, `url` the gateway's `/v1`, magpie's key and models as `managedModels`. With no `instances` saved, OpenMausBot's default engines are written beside it. OpenMausBot reads it when it starts) |
| Avibe        | `~/.avibe/config/config.json` (`$AVIBE_HOME`; `~/.vibe_remote` from before 3.0), changed through its control socket `state/dispatch.sock` (Windows: `runtime/control-ipc/endpoint.json`) while it runs | provider (a `magpie` model source on its Models page: custom vendor, OpenAI chat completions at the gateway's `/v1`, with Avibe's own key; Avibe lists magpie's models from the gateway and adds the source to Vibey's, Claude Code's, Codex's and OpenCode's routes. Avibe has to be running to connect or disconnect it) |
| Kun          | `~/.kun/data/model-connections.v2.json` (`$KUN_DATA_DIR`), changed through its runtime's admin API (`baseUrl` and `runtimeToken` of `runtime.json` in the same folder) while it runs | model (a `magpie` connection in Settings > Providers: HTTP, OpenAI chat completions at the gateway's `/v1`, with Kun's own key and the models picked for Kun; the model picked is Kun's default. Kun has to be running to connect or disconnect it) |
| Nowledge Mem | `remote_llm.json` in its config folder (`~/Library/Application Support/co.nowledge.mem.desktop`, `%APPDATA%`, `$XDG_CONFIG_HOME`; `$NMEM_APP_CONFIG_DIR`), read only: changed through its backend's API on `127.0.0.1:14242` (`$NMEM_API_URL`) while it runs | model (Mem's own `magpie` provider at the gateway's `/v1` with Mem's own key, made its active AI and turned on; the provider and on/off Mem had come back on disconnect. Mem has to be running to connect or disconnect it) |
| OpenHanako   | `~/.hanako/provider-catalog.json` + `agents/<id>/config.yaml` (`$HANA_HOME`; its local API while it runs) | model (the primary agent's; magpie's models as a provider) |
| AtomCode     | `~/.atomcode/config.toml` (`$ATOMCODE_HOME`) | model, effort (a `magpie` provider account, one model table per catalog model as its own sign-in writes) |
| Open Code Review | `~/.opencodereview/config.json` | model (a `magpie` custom provider made the one in use; its Claude Code, Codex, Cursor, Kimi Code and OpenCode plugins run the same `ocr`) |
| Snow CLI     | `~/.snow/profiles/magpie.json` (`$SNOW_CONFIG_DIR`), made the active profile and copied to `config.json` | model (the user's other profiles' models too; Snow App takes the profile in with "Sync Snow CLI API config") |
| Alma         | Alma's local API (`localhost:23001`, while Alma runs; alma-server's data in `$ALMA_DATA_DIR`, `$XDG_DATA_HOME/alma` or `~/.local/share/alma` on Linux) | model (Alma's default; magpie's models as a provider), and Image Generation's model when it is Auto: the one magpie draws with |
| Shelley      | Shelley's local socket (`~/.config/shelley/shelley.sock`, `$XDG_CONFIG_HOME/shelley`, `$SHELLEY_SOCKET`; while `shelley serve` runs) | model (the default profile's; magpie's models as Shelley custom models of type `openai` at the gateway's `/v1` with Shelley's own key, one per model picked; the profile's model and thinking level are stashed and put back on Disconnect, and magpie's custom models go) |
| Lody | Its own confirmation dialog (`lody://provider/import`); on a server with only the `lody` command, `lody agent-config import-magpie`, which asks nothing | adds selected Claude, Codex, Pi, DSH, Kimi Code, Grok and Bub Providers on the local machine; no settings edited by magpie |

Provider-scoped agents (OpenCode, TeleAgent, MiMo Code, DevEco Code, Pi, OmO, StepCode, MothX, PenguinHarness, Aside, Goose, Crush, omp, Hermes Agent) take `provider/model`.
Only agents that are installed or configured are shown.

### Notes on some agents

#### StepCode

StepCode is configured via [`stepcode.go`](../internal/agent/stepcode.go). Magpie manages global `defaultProvider` and `defaultModel` in `~/.stepcode/config.toml` (or the parent of an absolute `STEP_CODING_AGENT_DIR`) and writes its catalog into `~/.stepcode/models.json` using Pi's provider format. Magpie only manages model selection; StepCode controls thinking levels itself. Project-local `.stepcode/config.toml` overlays take precedence over global settings. Restart StepCode or begin a new session after changing models. Detection is strictly directory-based (`~/.stepcode`), so having Smallstep's unrelated `step` certificate CLI on `PATH` is never mistaken for StepCode.

The optional real CLI verification test is run with `MAGPIE_TEST_STEPCODE_BIN=/path/to/step go test ./internal/agent -run '^TestStepCodeRealCLISandbox$' -count=1`. It runs StepCode in an isolated temporary sandbox with telemetry disabled and without live credentials.

#### MothX

MothX (oschina/mothx, formerly vibecoding) is configured via [`mothx.go`](../internal/agent/mothx.go). Magpie writes its provider `magpie` into `providers` in MothX's global `settings.json` (`$MOTHX_DIR`, else `%APPDATA%\mothx` on Windows, else `~/.mothx`) and sets `defaultProvider`, `defaultModel` and `defaultThinkingLevel`. The provider uses `openai-chat` with `thinkingFormat: "openai"`, so a thinking level goes out as `reasoning_effort` for every model; without it MothX guesses Qwen's or DeepSeek's thinking fields from a model id. What the user adds to magpie's block (headers, a `thinkingFormat` or an `api` of their own) stays; an `api` stays when the gateway serves it at `/v1` (`openai-chat`, `openai-responses`). The key `magpie-mothx` names it, and so does its User-Agent (`Vibecoding Client/<version>`). A project's `.mothx/settings.json` overlays the global one and is left alone. MothX reads its settings at start-up, so restart open `mothx` sessions after a change. Disconnect puts `settings.json` back byte for byte when nothing else changed in it; when MothX or the user changed it meanwhile (its `/model` and `/statusline … global` write the whole file), Disconnect takes out only magpie's provider, its pick and a `providers` object it left empty.

#### PenguinHarness

PenguinHarness (Prism-Shadow/penguin-harness, the `penguin` command, npm `@prismshadow/penguin-cli`) is configured via [`penguin.go`](../internal/agent/penguin.go). It keeps each Project's models in `<root>/<project>/.project_config.toml`, the root being `$PENGUIN_HOME`, else `~/.penguin/data` on every system, and the Project the CLI works in `$PENGUIN_PROJECT_ID`, else `default_project`. Magpie writes `[providers.magpie]` (`openai-responses`, so a thinking level goes out as `reasoning.effort`; the key `magpie-penguin` names it), one `[[models]]` entry per model of magpie's with its name, window, reply cap, whether it reads images and its price, and points `default_model` at one. The user's own models, the command policy and the rest stay. Penguin's server reads the file again when it changes, so no restart is needed; a sync with nothing new leaves the file alone. A file magpie made is private (0600), as Penguin keeps its own, and goes again on Disconnect; otherwise Disconnect takes out magpie's provider, its entries and a vision model among them, and puts back the user's own default. Its User-Agent is the OpenAI SDK's, so usage names it by its key. Installed with `curl -fsSL https://penguin.ooo/install.sh | sh` (`irm https://penguin.ooo/install.ps1 | iex` on Windows); an install.sh tarball updates with `penguin update --yes`, an npm one with npm.

#### Reasonix Studio

Reasonix Studio is detected from its desktop installation or a native Go
`reasonix` 2.x or 1.39.x CLI; historical npm wrappers and a shared config alone
do not count. Tested with
[Studio 2.24.0](https://github.com/esengine/DeepSeek-Reasonix/releases/tag/studio-v2.24.0).

Pick the Executor model in the app, or use
`magpie reasonix magpie/deepseek/deepseek-chat` (`magpie reasonix
magpie/group/code` for a routing group). Select Plan independently with
`magpie reasonix planner magpie/deepseek/deepseek-chat`, or use `magpie reasonix
planner off` to disable the separate planner. `magpie reasonix effort high` sets
an advertised Executor reasoning level. `magpie reasonix default` restores the
previous Executor selection; `magpie reasonix planner default` restores Plan.
Magpie's provider and private `.env` key are removed when neither role needs
them. Restart Studio for new sessions; project/session overrides still take
precedence. Other providers and credentials are preserved. A non-managed
provider named `magpie` is a conflict, reported without overwriting it. Studio
and the native CLI share these files, so updating only Studio does not isolate
their settings.

The released-client stream/tool contract test is run with
`MAGPIE_TEST_REASONIX_CLI=/path/to/reasonix go test ./internal/agent -run
'^TestReasonixStudioCLIIntegration$' -count=1`. It uses isolated settings and
a local test upstream, with no vendor credentials.

#### DeepSeek Harness: the DeepSeek row by hand

Connecting dsh gives it magpie's own routes on dsh's pi-ai adapter
(`magpie`, `magpie-responses`, `magpie-anthropic`, and
`magpie-gemini` from dsh 0.2.2-rc.2). dsh's DeepSeek row
(`llm-deepseek`, the `deepseek-official` route) is dsh's: magpie never
points it anywhere, and Disconnect leaves an entry of yours there alone.
That row does more for DeepSeek's own models than pi-ai does: when dsh's
prompt or tools change mid-session it adds the change to the history
(`systemPromptUpdate: in-history`, `toolUpdate: addition-only`), so
DeepSeek keeps its cache of what came before, and it uploads images
through the Files API (#3298). To keep that and still go through magpie
(usage, sessions, the accounts behind `deepseek/…`), point the row at
the gateway yourself, in `~/.dsh/profiles/<profile>/cordis.patch.yml`
(`desktop` for the app, `web` for `dsh web`, `headless`):

```yaml
- id: llm-deepseek
  config:
    baseURL: http://127.0.0.1:3425
    apiKeyEnv: MAGPIE_DS_KEY
    models:
      - id: deepseek/deepseek-flash
        name: DeepSeek V4.1 Flash (magpie)
        contextWindow: 1000000
        inputModalities: [text, image]
        systemPromptUpdate: in-history
        toolUpdate: addition-only
      - id: deepseek/deepseek-v4-pro
        name: DeepSeek V4 Pro (magpie)
        contextWindow: 1000000
```

- `baseURL` is the gateway's root, with no `/anthropic`: llm-deepseek adds
  `/v1/messages` itself (`http://127.0.0.1:3425/v1` works too).
- The model ids are magpie's (`magpie models`); dsh sends them as written and
  magpie asks DeepSeek for its own name (`deepseek-flash`). A `models` list
  replaces llm-deepseek's defaults, which give the in-history updates to its
  own `deepseek-flash` entry only, so name them again on yours.
- The key is the gateway's, not DeepSeek's: `magpie` on this computer, the
  sharing key from another one. magpie sends DeepSeek your DeepSeek key from
  the provider, as for any agent. Keep it under a name of your own
  (`MAGPIE_DS_KEY`): `DEEPSEEK_API_KEY` is your DeepSeek key's, and magpie
  takes `MAGPIE_GATEWAY_KEY` out on Disconnect. Export it, put it in
  `~/.dsh/.env` (the CLI reads that), or enter it on the DeepSeek row in dsh's
  Models page (dsh's own key store, the one the desktop app reads).
- Start sessions on the row's model in dsh. Picking a model for dsh in magpie
  sets dsh's start on one of magpie's routes again.

What goes through, tried with dsh 0.2.1-rc.2 (`dsh --profile headless`) and
a DeepSeek API key: llm-deepseek's request reaches DeepSeek's Anthropic
endpoint as dsh wrote it, its effort (`output_config.effort`), a system
message in the history, `tool_addition` blocks, the `anthropic-beta` header
and its `dsh_session_log` and `dsh_plugin_packages` fields included. A system
message added after two turns was followed and the turns before it were read
from DeepSeek's cache. The session (`x-deepseek-harness-session-id`) and a
compaction (`x-deepseek-harness-compact`) are recorded as on magpie's own
routes. Neither header, nor `x-deepseek-harness-user-id`, goes on to DeepSeek.

What doesn't:
- magpie has no Files API. llm-deepseek's upload to `/v1/files` is answered
  404, and it sends that request's images inline as base64 instead, every
  turn, up to `maxInlineRequestImageBytes` (20 MiB by default; past it dsh
  takes the oldest images out of the request), where Files would take
  128 MiB (`maxRequestFilesBytes`). Raise it in
  your entry for long sessions with many images, as in
  `maxInlineRequestImageBytes: 67108864`.
- Keep the row on DeepSeek's own models. magpie passes llm-deepseek's fields
  on as they are, `dsh_session_log` (dsh's log of the session) among them, so
  another provider's model on this row would be sent them too.

#### VSCodium Chat

VSCodium's Chat features are disabled by default. To use the Chat model
picker with magpie, set `"chat.disableAIFeatures": false` in VSCodium's
settings and add the `defaultChatAgent` and `trustedExtensionAuthAccess`
entries required by [VSCodium's Copilot guide](https://github.com/VSCodium/vscodium/blob/master/docs/ext-github-copilot.md)
to VSCodium's `product.json`. The guide also explains how to install a
compatible GitHub Copilot Chat extension, since the Open VSX registry does
not normally provide Microsoft's extension. Restart VSCodium, or run
**Developer: Reload Window**, after changing these files. Magpie's models
then appear under the `magpie` custom endpoint group.

#### Zoo Code

Zoo Code (the VS Code extension `ZooCodeOrganization.zoo-code`) keeps its
provider profiles in VS Code's encrypted secret storage, which magpie can't
write. Magpie uses Zoo Code's own `zoo-code.autoImportSettingsPath` setting
instead: it writes a settings file, `magpie-import.json` in Zoo Code's
`globalStorage/zoocodeorganization.zoo-code/settings` folder, with one OpenAI Compatible profile named `magpie` (the
gateway's `/v1`, the key `magpie-zoo-code`, the model picked), and points the
setting at it in VS Code's `settings.json` and each profile's. Zoo Code imports
that file each time it starts, so run **Developer: Reload Window** after a
change. While connected, every start switches Zoo Code back to the `magpie`
profile. Disconnect puts the setting back as it was and deletes the file, but
the imported `magpie` profile stays in Zoo Code: pick another profile there, or
delete it in Zoo Code's settings. Only VS Code (Stable) is wired. Zoo Code for
JetBrains starts its extension with an empty configuration, so the setting
can't reach it there.

#### Zed-compatible Agent paths

Magpie can use a Zed-compatible fork or installation whose executable or
configuration directory is different from the upstream defaults. Set these
variables before starting Magpie:

```sh
export MAGPIE_ZED_BIN=/Applications/ZedG.app/Contents/MacOS/zedg
export MAGPIE_ZED_CONFIG_DIR="$HOME/.config/zed"
export MAGPIE_ZED_PROCESS_NAMES=zedg,ZedG
magpie serve
```

`MAGPIE_ZED_BIN` controls installation detection, `MAGPIE_ZED_CONFIG_DIR`
selects the directory containing `settings.json`, and
`MAGPIE_ZED_PROCESS_NAMES` supplies comma-separated process names used for
restart notices. The existing Zed configuration adapter is reused, so this is
intended for forks that keep Zed's `settings.json` and Agent model schema, such
as [ZedG](https://github.com/x6nux/zed-globalization). These variables affect
the Magpie process in which they are set; put them in the service environment
when running Magpie under systemd or Docker. They configure a Zed-compatible
Agent on the same machine as Magpie; they do not discover or modify an Agent
running on another host. On macOS, if the configured binary does not resolve to
a `.app` bundle, Magpie falls back to the standard Zed application locations
when authorizing the gateway credential.

#### ZCode's command

Magpie finds ZCode by its desktop app or by a `zcode` command, such as the
community's build for Windows (npm's `zcode-app-cli`): both keep their
providers in `~/.zcode`. When the command has another name or is on no PATH, name it
before starting Magpie:

```sh
export MAGPIE_ZCODE_BIN="$HOME/tools/zcode"
magpie serve
```

## Providers and the gateway

Every model an agent can pick is spelled `provider/model` and served by
magpie's gateway, so agents never hold vendor keys or vendor URLs. Add a
provider, and its models appear in every agent's picker:

```sh
magpie presets                          # the vendors magpie knows, grouped: vendors, relays, local
magpie provider add deepseek sk-…       # a preset needs only the key
magpie provider add ollama              # local servers need none
magpie provider add "My Relay" url=https://relay.example.com/v1 key=sk-… models=gpt-5.5,claude-sonnet-5
magpie providers                        # host, key, exposed models, who uses what
magpie provider deepseek                # one provider in detail
magpie provider models deepseek         # re-fetch the vendor's list (add ids to choose which to expose)
magpie provider models deepseek +deepseek-v4 -deepseek-chat   # expose one more, take one out; the rest stay
magpie provider models codex +gpt-5.6-sol   # one ChatGPT's list hides or no longer has is offered too, as you named it
magpie provider models deepseek a b c   # the whole list of models to expose, replacing it (all: the default)
magpie provider refresh deepseek        # re-fetch it, and drop picks it no longer has (the TUI: m)
magpie provider models openrouter free  # serve only the models it lists free, as they change (best: the newest of each family)
magpie provider refresh-every relay 6h  # the gateway fetches its list every 6h (1d, 30m; off; at least 10m; a Remote magpie 10m, any other with a fetched list 6h, unless set)
magpie provider auto-include relay 'gpt-*' 're:claude-.*'  # a newly listed model these match is exposed (none clears)
magpie provider test deepseek           # one tiny request per API, with latency
magpie provider key deepseek sk-…       # replace the key
pbpaste | magpie provider key deepseek -   # read it from stdin, out of the shell's history (--stdin too; add takes - as well)
magpie provider rm deepseek             # refused while a setting is on one of its models, naming the setting and where it is
magpie provider budget deepseek day 5    # past $5 a day (week, month; ¥140 in yuan; off) routing passes it over
magpie provider budget deepseek day 100m tokens  # past 100M tokens a day, from any agent or key (--cache-reads; tokens off)
magpie provider agents claude claude    # only these agents may use it (claude,codex; all: every agent)
magpie provider listed deepseek ungrouped  # agents list its models but for those in a routing group (yes: all; no: none, only its groups)
magpie models                           # the catalog agents see
magpie models infinitary                # what one agent is shown, and the address magpie writes it
magpie claude deepseek/deepseek-chat    # use it
```

`magpie models <agent>` ends on the address that agent is given, without
a key: `/agent/<id>/v1` for an agent an address names (Infinitary,
OpenBot, Craft Agents, Obsidian, PopAgent, Tinycast, Cindy), the distro's
way to the gateway for one in WSL, the gateway's `/v1` otherwise
(`Agent.V1`, #10853).

A word that starts with `-` and is no flag of magpie's is refused with the
command's usage, and nothing is written; a flag typed where a name, a key
or a value goes (`magpie save --force`) is refused too (#8932).

Custom providers take `url=` (an OpenAI-compatible base), `anthropic=` (an
Anthropic-compatible base), or both, plus `responses=` when the vendor has a
separate Responses endpoint, `catalog=` to borrow a models.dev list, and
`models=` to name the models to expose. Anything a preset does not know can
be overridden the same way.

`decisions=` is where OpenAI's Decisions API is asked with the provider's
key, when that isn't where chat goes: a relay for chat, say, beside
`magpie provider set relay decisions=https://api.openai.com/v1` (the
editor's Decisions address). `magpie provider <id>` prints it, and an empty
one asks where chat goes again. A sign-in, a plugin's provider, Azure
OpenAI, Vertex AI and a Remote magpie are asked at their own address and
refuse it.

A model whose vendor answers that it is deprecated or retired (OpenCode
Zen's 410 "Model exo-free has been deprecated.") leaves that provider's
models in `magpie models`, `/v1/models` and every agent's list, even while
the vendor's own list still names it. It comes back once a request for it
as `provider/model` is answered, or after a week.

`magpie provider set <id> header.<Name>=<value>` sends a header of your own
on every request to a key+URL provider (an empty value removes it; signed-in
accounts ignore them). It replaces a header of the same name magpie would
send, except `anthropic-beta`, which is a list: your betas are added after
the ones the agent asked for that request (Claude Code's, its 1M context's
`context-1m-2025-08-07` for a `[1m]` model, fast mode's), each once. A beta
the provider turns away (`Unexpected value(s) … for the anthropic-beta
header`) is dropped from the retry and from then on, yours as well as the
agent's; any other of yours is always sent. The beta of the agent's own
sign-in (`oauth-2025-04-20`, which Claude Code signed in to claude.ai asks)
never goes, as the sign-in never does; one you set yourself does.

`magpie provider set <id> resolve.<host>=<place>[,<place>…]` connects a
host name of the provider's own base URLs to the places listed, as curl's
`--resolve` does (the provider editor's Advanced › Connect to): a place is
an IP address (with a port if it has its own) or `dns:<name>`, looked up at
each connection, tried in order, and the URL's name stays for TLS and Host.
An empty value takes that host out; `resolve=` clears them all. Only a
provider you added with a base URL of its own, or a preset you pointed at a
server of your own, takes them. `magpie provider <id>` lists them as
`connect`.

A key+URL provider is sent the User-Agent the agent sent magpie, as it
sent it, on every API (chat, Anthropic, Responses, Gemini, count_tokens,
embeddings, images, videos): a coding plan that serves only the agents it
names knows them by it, and a gateway of your own behind magpie sees which
agent asked. Through another computer's magpie (Remote magpie) the vendor
at the far end gets the agent's too. A request the agent sent without one,
and magpie's own (its classifier's, the image tool's, model lists), go with
magpie's (`magpie/<version>`). A `header.User-Agent` you set wins over
both. `magpie provider set <id> user-agent=magpie` (the editor's "Send the
agent's own User-Agent" unticked) sends magpie's in its place;
`user-agent=agent` is the default again. A signed-in account, a plugin's
and a vendor whose own client magpie goes as (OpenCode, Cline, Kilo) keep
the User-Agent their sign-in sends, and don't take it.

`magpie provider set <id> search=yes` (the editor's Advanced › Web search,
"Searches the web by itself") is for a relay in front of Anthropic's or
OpenAI's own API that runs web search itself. Claude Code's WebSearch,
Codex's `web_search` tool and Codex's web.run (its `POST /v1/alpha/search`)
then go to the relay as they were sent, with its key, instead of through
magpie's search; the relay's answer goes back as it came. If the relay's
search fails, magpie searches in its place and says why. In a routing group
the member a turn would go to first decides. `search=no`, the default,
keeps magpie's search; Settings › Models › Web search set to magpie's
search for models that search by themselves wins over it.

`POST /firecrawl/v2/search` answers Firecrawl's search from the same
searches Settings › Models › Web search has, for an app that takes an
address for its Firecrawl: give it `http://127.0.0.1:3425/firecrawl`, or
the whole path where the app wants one, and a gateway key where one is
needed. It takes `query` and `limit` and answers each page's `url`, `title`
and `description`; `scrapeOptions` is passed over, so no page's own text
comes with it, and the rest of Firecrawl's API is a 501. A gateway key held
to some MCP servers needs `magpie-web-search` among them.

`magpie usage` (and `--csv`) takes `today`, `7d`, `30d` or `all`, each from a
local midnight, or a window ending now: `--last 24h` (any Go duration, `90m`,
or days as `1d` and `1.5 days`) or `--days 1.5`; the CSV then holds that
window's calls only (#2075). `--agent <id>`, `--key <gateway key>` (its id
or its name, or `none` for calls that carried no key), `--model <id>` (as
the CSV's `model` column has it), `--provider <id>` and `--account <name>`
narrow the summary and the CSV alike, together (#10921): `magpie usage
--agent infinitary --key "Host A" today` is one host's calls when every
host reports as the same agent. `--agent`, `--model` and `--provider` may
be given more than once, for any of them. The token line ends with the
calls' `cache hit` rate, worked out as the API's `cache_hit_rate` is
(below). While magpie can't read its usage log, or an archived part of it,
the command prints what it could read, then says which file it is and that
calls may be missing, and exits with an error (#11204). With nothing read
it prints that error alone, `--csv` too: no header, which would be a file
of no calls.

`magpie usage` also lists **upstream provider keys** to help check upstream bills.
Each request records the fingerprint and saved name of the key that actually
served it, including image calls and account/key failover. The CSV adds
`provider_key_id` and `provider_key_name`. JSON uses `providerKeyId` and `providerKeyName`, distinct from gateway caller
keys. System One calls use the same attribution. No raw credential is stored
in usage records.
Rotating the provider's first key does not move old usage to its replacement;
deleted keys keep their historical identity. Older records appear as
**key not recorded**, never inferred from today's configured key.
These are upstream credentials, not keys clients use to call Magpie.

The CSV's `cache_write_tokens` is still every cache write; the two
columns, `cache_write_5m_tokens` and `cache_write_1h_tokens`, split it by how
long Anthropic keeps it (a record from before the split is all 5-minute).
The app shows the split on a request's Cache and the usage tiles' tooltips.

**Requests and failures** count requests, each once by how it ended: a
request failed when the agent got an error. One that a later try answered
(the next member of a group, another account) is not a failure; the Usage
page, the Requests card, its rankings and group rows, and `magpie usage`
count it as answered on a retry (`retried` in the JSON). On the Requests
card each count is a button for its requests in the list below (the
Failed and Retried filters, `failed=1` and `retried=1`). A try a vendor
refused or turned away keeps its own row, for what it billed and why, marked
handed on, and isn't counted as a request. The CSV's last columns are
`tries` (on the final row, when the request took more than one),
`handed_on`, then `tier_asked`, `tier_sent` and `tier_served`: the
service tier the client asked for (Claude's fast speed reads `fast`), the
one that try went out at (a fast pick sends `priority`, or `ultrafast`
where the pick is set to Ultrafast; Ultrafast becomes
`priority` on an account whose plan doesn't offer it), and the one the
vendor's reply said it ran at, empty when the reply doesn't say. The
ChatGPT backend (Codex signed in with ChatGPT) says `auto` and `default`
whether Fast ran or not, so from it those are left empty too. The JSON
log keeps them as `tier_asked`, `tier_sent` and `tier_served`, and each
try in `/v1/magpie/route` has `tier` and `tier_served`. A request's row
on the Requests page shows them as Service tier (asked, sent when it
differs, answered), and the list puts a bolt after the model of a
request sent Fast (`priority`, Claude's `fast`, or a reply that named
`priority`), two for Ultrafast, after the model served where a narrow
window leaves Sent out; a Fast only asked for has none (`ledFast` in
the Usage page's `page.js`). Then
`upstream_stop`, why the upstream said its reply ended, in its own
words (`stop`, `tool_calls`, `end_turn`, a Responses reply's
`completed`), empty when it said none; a request's row on the Requests
page shows it as Upstream stop reason. After `credits`, the last column,
`sent_model`, is the model id the request went out to the vendor under,
when it is another than `model`: a name set for the model upstream, or the
variant a plugin picked for the effort (Antigravity's
`gemini-3.1-pro-high` for `gemini-3.1-pro` at high). A request's row shows it
as Sent, and each try in `/v1/magpie/route` has it as `wire`.
A cell of the CSV that a spreadsheet would run as a formula, which a relay's
reply, a vendor's error or a caller's model name can hold, begins with a `'`.

**Output speed** (tok/s on the Usage and Routing pages, `magpie usage`) is
all output tokens the vendor counted, reasoning and tool calls included, over
the time from the first output to the last, summed per request: the
tokens of every timed request over the sum of their windows, so concurrent
subagents never add up. The first output is the earlier of the first content
and the first sign the stream gave of reasoning (a reasoning item's or a
thinking block's start — a vendor's `encrypted_content` on the item seals it
only when no reasoning follows the start — or reasoning deltas over 100 ms or
more; a summary is no sign). A reply whose stream didn't show its reasoning
being written (none of it streamed, sealed thinking that came whole, a start
with nothing after it, a summary, or deltas that came at once
or showed far fewer bytes than the reasoning tokens counted) is timed from
when its request went to the vendor: its reasoning was written before the
stream showed anything, so counting it in a window that starts after it read
hidden-reasoning models many times their pace (Anotiaww on X). Requests
recorded before v0.1.5180 count only such a reply's answer, from its first
text, and none that then wrote only tool calls. A reply not streamed, and a burst (under 100 ms, or over 10,000 tok/s)
tell no speed. So does a reply its vendor held back and let go in a burst at
its end, however long the burst took to come: one whose content came in under
a quarter of its window (`flow_ms`, from a tenth of its bytes to nine tenths,
scaled to the whole), or that reasoned and whose answer would have come over
20 times faster than its reasoning came before its first text (its text came
with the burst), or whose window was under a second after a wait over four
times longer (`usage.HeldWindowMs`: 392 tokens 0.25 s after an 8.2 s first
token read 1,539 tok/s from gpt-6.1-sol). The time a burst takes to come is
not the time it took to write, and that time isn't seen. History is read the same way, as it keeps the
reasoning, the first text and the flow; a record from before the flow was kept
is told by its reasoning's pace alone.

A call read from an agent's session file rather than seen by the gateway has
no first token: Claude Code's file has only when the line that asked for a
reply and the reply's last line were written. Such a row on the Requests tab
shows the least its reply wrote at instead (`≥98 tok/s`): its output tokens
over that whole time, the wait for the first token in it, so the speed after
the first token is never under it. Only a reply of 1,000 tokens or more
written over a second or more shows one; a shorter reply's wait is too much
of its time to tell anything; a count of tokens bounds that share, a
duration doesn't (a 5 s reply can be 4 s of wait). Claude Code's, Claude
Desktop's and Codex's rows show one: Claude's line that asked for a reply is
written before it is sent, and a Codex call in a turn of several is timed
from what the model had last been given before the call's first output
item to its last, never from the output of a tool the call itself ran,
which an older rollout writes before the call's token count. OpenCode's rows
show none.
A call whose session file timed it (a Codex turn of one call) shows its own
speed when the time after its first token is a second or more and it wrote
100 tokens or more in it (`usage.CodexWindowMs`, `usage.CodexBodyTokens`).
That time can be one network push rather than the writing: a reply whose
first token came at 6.8 s and the rest 0.2 s later read 1,900 tok/s. When
that call reasoned, the file has its first token but not its first text, so
no speed is measured; it shows the least its answer wrote at instead: its
output less the reasoning, all written after the first token, over the time
from the first token to its end, held to the same second and 100 tokens. Its
whole output over that time would count reasoning written before the first
token and read high. A Codex turn of one call that tells neither shows the
least it wrote at over the whole turn, the wait for the first token in it
(`≥120 tok/s` for 1,200 tokens in 10 s), by the same rule as any floor over
a whole time: 1,000 tokens or more over a second or more. Under that the
wait is too much of the time to tell anything, so an 11-token answer in
2.75 s shows none, as an 815-token Claude Code reply does. Gateway rows and other agents' keep their own
speed. A floor never mixes into a measured speed: the Speed trend and
`magpie usage` count timed calls only.

A group's speed (a row of the Usage page's ranking, by model, provider or
agent, its Output speed card, and the overview's lists) says how many
replies it is of, by one rule: with replies whose speed was measured, their
speed and how many they are (`62 tok/s · 2 timed replies`, not beside "260
requests" alone); with rows that tell a floor, the least those wrote at and
how many (`≥100 tok/s · 30 replies`); with both, both, the one of more
replies first (`≥50 tok/s · 259 replies; 125 tok/s · 1 timed reply`), as a
few measured replies may not stand for the rest; with neither, nothing.
Counts are words, never a bare number in parentheses. The Output speed card
shows the first as its figure, its count beside it, the other under it, and
the mean wait for the first token on a line of its own with how many timed
replies it is of. The tooltip says what each is of. A ranking by speed
orders and bars a group by the figure it shows first (`usage.Totals`
`decode_n`, `floor_out`, `floor_ms`, `floor_n`; `usage.Row.Floor`).

It lists **accounts** too: each Codex, Claude or other subscription account's
tokens and cost, by the account that actually answered — the one that took
over after a failover, the one `X-Magpie-Account` pinned. The account is named
as the Routing view names it (its email or login, never a token); the CSV
adds `provider_account` (JSON `providerAccount`), `magpie usage
--account <name>` keeps one account's calls (`--provider <id>` one provider's,
by the CSV's `provider` column), in the summary and with `--csv`, and the app's Usage page has an
Accounts list and an Account filter on Requests. An older record names the
account its call went out as when its host says so (`chatgpt.com as
dee@example.com`); otherwise it appears as **account not recorded**, never
inferred from today's sign-in. OTLP export never carries the account.

One magpie can serve several computers (an office one, a personal one):
share it on the network (Settings → Network and sharing → Share on local network), and on each
other computer add it as a **Remote magpie** — in the app's Add sheet, under
its own heading, Another computer's magpie, after On this machine; on the
TUI's Providers page (`a`, then its address and key; `w` changes the address,
`m` fetches its list again), or
`magpie provider add remote-magpie sk-magpie-… url=http://192.168.1.20:3425 id=office`.
Each computer's own magpie still wires its agents, while the providers,
routing groups (`office/group/…`) and usage are the shared one's. A request
goes on in the API the agent spoke — Anthropic Messages, Responses, Chat
Completions, token counting — and a model the shared magpie's provider serves
on another API only is turned into that API once, never on both computers.
Its list is the models the shared magpie's agents are shown, each named with
its provider there (`Claude Sonnet 5 · Relay A · office`) — the ids stay ids
(`office/relay-a/claude-sonnet-5`), only these labels carry the names.
Its image and video models are discovered automatically and served through
its image generation/edit and video creation/status/content APIs. System One
is also configured automatically at its `/v1/systemone`: refresh the remote
provider's model list to discover its decision models, including Jev, Clef
and models with custom names. These appear as decision models rather than
chat models. A bare provider id such as `office` asks the first listed
decision model; it does not pick another model to satisfy a key's limits.
If the key permits only another model, use its full `office/provider/model`
id to avoid a 403. Embeddings, rerank and speech-to-text requests use the remote's corresponding
APIs, and its exposed retrieval models are kept when fetching its list.
These remain in agent model lists as on the remote; being listed does not
mean an embedding or rerank model can hold a conversation.
When the shared magpie's computer comes back at another address on the same
network (a router handing it a new IP after a restart), the other computers
find it by themselves: one that can't connect looks on its own networks for
the magpie that answers its key, saves the new address and goes on. This
needs an IP address on a private network; a name (`a-pc.local`) or a
Tailscale address is followed as it is. Over the internet, use Tailscale's
stable address or name, or a public URL in front of the shared magpie.
The remote must serve the requested API and model, and allow the supplied
key to use them. Responses uses HTTP, including SSE, rather than WebSocket.
An older remote without decision-model discovery still serves its existing
APIs; update it and refresh the list to expose System One models here.
Its quotas show too: the Usage page, the menu bar and `magpie quota` list the
shared magpie's cards named with it (`Codex · office`, id `office/codex`), as
that magpie last read them — only the computer holding the sign-ins asks the
vendors, and it answers from what it has kept (`GET /v1/magpie/quotas/cards`).
A card's refresh here has it read that card once more
(`POST /v1/magpie/quotas/refresh`, at most once in 30 seconds a card); the
remote's own card has it read every card, each saved Claude account's
`/usage` too, as its Usage page's Refresh does, and is waited for up to 25
seconds (#5443). Until it has read anything, the remote's one card says so. Their history is shown with
its own. A check-in is pressed on that computer, not here. A Codex card's
reset can be used from here (#3850): **Use one…** asks first, as for this
computer's accounts, and that magpie spends it on its account
(`POST /v1/magpie/quotas/codex-reset`, below). It takes the provider's key
with full access there; a read-only or held key is told so. A GLM team's
resets are still used on bigmodel.cn.

Codex's native image tool first asks the provider that served its conversation
turn for the requested image model. If that provider does not list the model,
or the turn cannot be identified, it uses Settings → Models → Images → Image generation
(including Automatic). Off disables this fallback, not a matching model on the
turn's provider. An explicit `provider/model` keeps its destination; an upstream
image error does not retry through the setting. Magpie Image MCP is not required.

The same model is an MCP server on the gateway at `/mcp/magpie/image`
(Streamable HTTP; tools `generate_image`, `generate_video`,
`generation_result`), for agents that aren't set up from the Library, such
as magpie in Docker in gateway mode. Add `http://<host>:3425/mcp/magpie/image`
as an HTTP MCP server; from another computer send a gateway key as
`Authorization: Bearer <key>`. An image comes back in the tool's answer and
at a URL on the gateway kept for an hour (the same key reads it), a video at
`/v1/videos/<id>/content`. With Image generation Off the tool says so.
`generate_image` and `generate_video` take an optional `model`
(provider/model, one of those the tool's schema lists, for `magpie tool`
`--model`). Left out, the one in Settings is used. One that isn't listed, or
that a gateway key may not use, is refused with the models that may be used.
`generate_video`'s `vendor_params` is an object of the model vendor's own
fields, sent as they are: `{"aspect_ratio": "9:16"}` for a relay's model that
takes no `size` (`magpie tool generate_video "a kite" --vendor-params
'{"aspect_ratio": "9:16"}'`). No `size` is sent unless one is given.
`generate_image` takes the same, for what its other arguments don't cover:
`{"negative_prompt": "text", "seed": 42}`, or `{"output_format": "gif",
"frame_count": 9}` for a model that draws GIFs. The images API
(`/v1/images/generations`, `/v1/images/edits`) sends such fields on too. A
GPT Image or DALL·E model gets only those OpenAI documents, a model on
Alibaba Cloud's own API `negative_prompt`, `prompt_extend`, `seed` and
`watermark`, one on OpenRouter those of its Image API; a ChatGPT account,
Copilot, Grok, Gemini, ModelScope and a model that draws in chat get none.

Magpie Image Recognition (*Library → MCP → Discover*, or
`/mcp/magpie/vision` as an HTTP MCP server) has `read_video` beside
`analyze_image`, for a model that sees but takes no video from its agent,
such as GPT on a ChatGPT subscription in Codex, where a video dropped into
the chat arrives as a path. The model calls it with that `path`, and
optionally `start` and `end` in seconds and `fps`, and gets still frames with
their times and the sound as WAV. A picture that stays the same is given once,
with until when. One call returns at most 32 frames of up to
768 px, 60 seconds of sound and 8 MB, and says what it left out, so a model
looks at the whole video first and then at a short part at a higher rate. The
frames stay in the conversation and are sent again with each turn, so they
use up allowance as pictures do. Whether the sound reaches the model is up to
the agent and the model: some drop audio. It reads MP4, MOV, MKV, WebM and
AVI. macOS decodes an MP4 or MOV with H.264 or HEVC itself; what it can't
(WebM, MKV, and AV1 on most Macs) is read with your own `ffmpeg` and
`ffprobe` when they are installed, from Homebrew too. Windows and Linux need
both, on the `PATH`. magpie never installs them. It needs no image
recognition model, and only an agent on the computer magpie runs on can use
it, with a gateway key that isn't held to models, accounts or a spend limit.

WorkBuddy's daily check-in (签到), in WorkBuddy (China) and, since its 5.12.5
(plugin 0.2.71), WorkBuddy AI, is pressed from the app's Usage card
(*Check in now*), `magpie accounts checkin`, or `c` on the TUI's Usage page,
which checks in every account signed in on this computer at once; its
WorkBuddy lines say how today's went. A shared magpie's accounts are checked
in on that magpie, from its own app, TUI or CLI.

A vendor with two or more accounts lists each under its Daily check-in in
**Settings → Usage**, with its own Off/On (#1902). An account turned off is
left out of the daily check-in and of *Check in now*, the CLI's and the
TUI's too, while the vendor's other accounts are checked in; its Usage card
says its auto check-in is off. The choice is kept in `checkinOff` in
`settings.json`, by the account's entry in the vendor's check-in file
(`workbuddy|<uid>`), and set with `POST /api/settings/checkin-account
{key, on}`.

*Check in all* (the Usage page's, `magpie accounts checkin` and the TUI's
`c`) can leave a vendor's check-in out, or one of its accounts (#9907):
*Take part in Check in all*, the last row of each check-in list in the
provider's editor, is Off/On for one account and, for two or more, a menu
of the ones it takes. The daily check-in and *Check in now* still check
them in. The choice is kept in `checkinAllOffBy` (by the check-in's key:
`workbuddy`, `trae`, `plugin:<provider>`, `relay:<provider>`) and
`checkinAllOff` (by account, as `checkinOff`), and set with `POST
/api/settings/checkin-all {by, off, skip}`.

A plugin whose `auth` hook has `checkin` checks its own accounts in the same
way: once a day while its switch under **Settings → Usage → Plugins** is on,
with the result on each account's Usage card. A check-in the vendor wants a
captcha for is shown as such, with the plugin's message saying where to
answer it when it gives one (plugins#2220), else "check in in its own app";
magpie never solves captchas. A claim only the user can finish on the
vendor's page, such as picking a billing account and accepting its terms,
is shown as "Needs your action" with the plugin's message (`action_required`,
#9960); it isn't counted as checked in or failed, and *Check in now* asks
again once you have done it. See [provider-plugins.md](subsystems/provider-plugins.md#a-plugins-daily-check-in).

When a daily check-in magpie makes by itself keeps failing (three answers in
a row, about an hour), or can only be finished by you, the app shows a
notification, once until that account's check-in works again. It goes to
your alert channels too. Turn it off with **Settings → Usage → Failed
check-in alert** (`checkinAlertOff` in `settings.json`).

A plugin can also declare its own switches for its provider (`auth.options`).
They are listed under **Plugin options** in the provider's editor, an Off/On
each with the plugin's own words (in the window's language when the
plugin gives them, `labels` and `descriptions`), and saved with the
provider. A switch about the whole plugin can say `placement: "top"`, and
is then listed right under the accounts, above Routing. While a switch that
leaves models out (`filtersModels`) is on,
the Models field says the list is filtered. The values are
kept in `pluginOptions` in `settings.json`, and the plugin reads them as it
works. Changing one starts nothing by itself. See
[provider-plugins.md](subsystems/provider-plugins.md#a-plugins-own-options).

The gateway issues **gateway keys** for clients, separate from a provider's
upstream API keys. Turn on **Settings → Network and sharing → Share on local network**, then open
**Gateway → Gateway keys → Add gateway key**. This block appears only while
sharing is on. Create a named key for each client and copy it from its row.
To move from another gateway without touching its clients, enter the key they
already send in **Your own key (optional)** (8–256 characters, no spaces, not
starting with `sk-magpie-`, unlike any other key); left empty, magpie makes
one. A value that is one of your providers' API keys is taken only after you
confirm it, since whoever has the gateway key can then use that provider's
account directly, without magpie. The list shows only its last four characters, and it is counted,
limited and restricted as any other key, from this computer too.
Rename, disable, rotate or remove keys independently; rotation and removal
ask for confirmation. Rotation keeps the name, enabled state, limits and usage
history; other keys are unchanged. Its dialog takes an optional value of
your own, checked as a new key's is (8–256 printable ASCII characters, no
spaces, not starting with `sk-magpie-`, no other gateway key's, and one of
your providers' API keys only once confirmed); left empty, magpie makes one. While sharing is on, **Gateway → Connect**
offers loopback and shared addresses, plus enabled gateway keys, for all
connection examples. With sharing off, Connect keeps the original **API key**
field and local `magpie` token, without a gateway-key picker. Its arbitrary
local option is **This computer**, distinct from the named **Magpie** key.

For a headless gateway, use the CLI before exposing the port:

```sh
magpie gateway-key add "Remote laptop" # prints the new credential once
magpie gateway-key add Family --key -  # keeps a key clients already send, read from stdin
magpie gateway-key list                # ids, names, enabled state and masked keys
magpie gateway-key rotate <id>         # prints the replacement; identity stays the same
magpie gateway-key rotate <id> --key -  # gives it a value of your own instead, read from stdin
magpie gateway-key remove <id>         # revokes remote access
magpie gateway-key limit <id> week --tokens 2m --cost 5   # its own limit
magpie gateway-key limit <id> list     # each limit, used, left and reset
magpie gateway-key limit <id> 10d --tokens 5m   # every 10 days, from now
magpie gateway-key limit <id> total --cost 300  # $300 in total, until reset
magpie gateway-key limit <id> month --reset-day 15 --reset-at 09:30 --zone Asia/Shanghai --cost 20   # a month from the 15th, 09:30 Shanghai
magpie gateway-key limit <id> account --account codex/me@example.com --window 5h --tokens 2m   # with that account's 5 hours
magpie gateway-key limit <id> account --account codex/me@example.com --window Weekly --stop-at 80   # stops once that week is 80% used
magpie gateway-key limit <id> 5h --tokens 200k  # every 5 hours, from now
magpie gateway-key limit <id> add week --cost 20   # one more limit; all must pass
magpie gateway-key limit <id> add month --cost 20 --model openai/*   # a limit of only OpenAI's models
magpie gateway-key limit <id> remove 2 # take off the 2nd limit
magpie gateway-key limit <id> reset    # count its usage from 0 again (reset 2: only the 2nd)
magpie gateway-key limit <id> off      # no limit
magpie gateway-key models <id> openai/gpt-5 anthropic/*   # only these models
magpie gateway-key models <id> all     # every model
magpie gateway-key models <id> none    # no model: a key for MCP servers only
magpie gateway-key accounts <id> codex/me@example.com   # only these accounts
magpie gateway-key accounts <id> codex/!me@example.com  # every account but these, later ones too
magpie gateway-key accounts <id> all    # every account
magpie gateway-key groups add Work codex/me@example.com openai/<key id>   # a named account group
magpie gateway-key accounts <id> @Work   # only the group's accounts (!@Work: every account but them)
magpie gateway-key groups set Work codex/me@example.com   # every key naming Work follows at once
magpie gateway-key mcp <id> github fs/read_file   # only these MCP servers and tools
magpie gateway-key mcp <id> none        # no MCP server (all: every one)
magpie gateway-key quotas <id> on      # told the quotas of what it may use
magpie gateway-key kinds <id> all      # /v1/models lists its image, video, embedding and rerank models too (chat: chat models alone)
magpie gateway-key levels <id> low high  # the lowest and highest thinking levels it may use (any: an open end; one any: every level)
magpie gateway-key admin <id> local     # may manage magpie through /v1/magpie/admin/, from this computer (any: from the network too; off)
magpie gateway-key usage <id> on        # the magpie that uses it may show this computer's usage and routing (off)
magpie gateway-key library <id> any     # may write the Library's instructions and skills through /v1/magpie/admin/library/, and nothing else there (local; off)
```

Each gateway key can have its own **limit**: a token total, an estimated
cost in US$, or both, per day, week or month (calendar windows in local
time: from midnight, from Monday, from the 1st), a month with a reset of
its own (**Per month with a custom reset…**, OoopsHh on X: a day from 1 to
31, a time and an IANA time zone, as a provider key's spend cap has; days
29 to 31 are the month's last day in a shorter one, and with no zone it
follows Settings' time zone; CLI `month --reset-day <1-31> [--reset-at
HH:MM] [--zone <zone>]`, kept as `monthly` beside `"period": "month"`; a
month limit without one renews on the 1st as before), every N days (#1509;
N from 1 to 3650) or every N hours (#2102; N from 1 to 8760, such as 5 for
a subscription's 5-hour pace), or **in total** (`total`, @Cyrus_4433 on X):
a limit that never resets by the clock, counted from when it is set and
started again only by **Reset usage** (`magpie gateway-key limit <id> total
--cost 300`); its 429 says it stays refused until it is reset or raised. Or it follows **an account's window** (`account`, ljayic on X): one
subscription account's own 5 hours, week or month, starting and resetting
when that account's last reading says its window does (Gateway keys → the
key's limit → Window → An account's window, then the account's window; CLI
`--account <provider>/<account> --window <name>`). When that window can't
be read (no reading yet, or its reset has passed with none since), the
limit isn't reset or lifted: it counts from the reset that passed (or from
when the limit was set), its row says it resets with the account's window,
and a refused call is told to retry in 5 minutes while magpie reads the
accounts again. An N-day or N-hour cycle starts when the
limit is set and runs N×24 or N hours, then the next one starts where it
ended, so a restart, a time-zone change or a daylight-saving shift doesn't
move it. Changing only
the caps or **Count cache reads too** keeps the cycle; changing N or the
period, or turning the limit on, starts a new one then. Set it with **Limit** on
the key's row, or in the row's **⋯** where it doesn't fit (saved with Save), or
`magpie gateway-key limit`; the row shows
what the key has used, what is left and when it resets. A key can have up to
five limits, each in a window of its own (#2227), such as $3 every 5 hours and
$20 a week, as a subscription's two windows: **Add a limit** in the editor or
`magpie gateway-key limit <id> add`. A request passes only while every one has
something left; its reservation is held in each window, and its 429 names the
spent limit that resets last. Two limits can't share a window: a window's
tokens and cost caps go in one limit. Setting a window without `add` changes
the key's limit of that window, or its only one. `GET /v1/magpie/limit` gives
each in `limits`, and in `limit` the one holding the key most, which a magpie
from before #2227 reads; such a magpie also keeps only the first limit
(`limit` in caller-keys.json, the rest under `moreLimits`). Tokens counted are a
call's uncached input, output and cache writes, plus cache reads when **Count
cache reads too** is on. Cost is an estimate at the Usage page's prices; a
call with no known price adds none. A call counts in the window it started
in. Once a key is spent, its requests are refused before any provider is
asked, with a 429 in the API's own error shape that names the key, the
limit and the reset time, plus `Retry-After`; other keys are unaffected. The
counts are read from the usage log, so they survive a restart. A request in
flight holds a reservation (its body's size in tokens plus the key's mean
output per call), so requests sent at once overshoot by about one call; a
streamed reply is settled when it ends with the usage its vendor reported.
**Reset usage** in the key's limit editor (or `magpie gateway-key limit
<id> reset`) counts the key's tokens and cost from 0 together, from now: the
editor's resets the limit it is open on, the CLI's every limit, or the nth
with `reset <n>`. An
N-day or N-hour key starts a new cycle then. A day, week or month key keeps
its window's end (midnight, Monday, the 1st, or its own reset): only the calls before the
reset stop counting, so it doesn't drift off the calendar. The reset is
stored with the key (`since` in caller-keys.json, magpie's own: a value a
client sends is ignored), so it survives a restart; the usage log itself is
untouched. Keys saved before keep their JSON as it was.
A key can read its own status with `GET /v1/magpie/limit`; it is told its
own and no other key's, whatever the request names. A key held to a
budget, models or accounts is also told `heldTo` (`budget`, `models`,
`accounts`), `models` (what it may use), `quotas` (whether its owner lets
it see quotas and the status line) and, while that is on,
`quotaProviders` (the providers whose cards it is told); `limited` stays
about its budget alone. A key that may use all of magpie (no budget,
models, accounts or MCP servers, not read-only, issued or expiring, no
cap on requests at once) is told `full: true`; a magpie that adds this
one as a Remote magpie with such a key takes its MCP servers, skills and
prompts at once. A magpie that has this
one as a Remote magpie provider shows each of its keys' limits on its
Usage page this way (#1547), including model-scoped limits with their
models in the window's name, and marks the whole key used up only when a
whole-key limit is spent (#10867). Requests from
this computer that send no gateway key are not limited; a gateway key used
from this computer is.

A limit can count **only some models** (zola_xynb on X): pick them under
**Models** in the limit's editor, or `--model` (again, or a comma list) on
`magpie gateway-key limit`, as `<provider>/<model>` or `<provider>/*`, such
as $20 a month on `openai/*` beside $50 a month on the whole key. Such a
limit counts only the calls those models answered, by the provider and
model in the usage log. Once it is spent, a request naming one of them is
refused with the same 429 (it names the models, and sets no
`X-Magpie-Limit-Reset`, so a magpie using this one as a remote rests only
the model), and a routing group, a model's fallbacks, `count_tokens`,
embeddings, images, videos, the decision groups and magpie's own calls for
the key leave its models out and go on to the others, from the next
request on, midway through a conversation too. Its spent models stay in
the key's model lists. A limit without models is the whole key's, as every
limit before this was; two limits of the same window can share it only
when they count different models. A request through a group holds no
reservation in a model's limit, so requests sent at once through groups
can go over it by about a call each. A magpie from before this reads such
a limit, if it is a key's first, as the whole key's.

A key's holder can also open **`/me`** in a browser at the address they
reach the gateway at (for example `http://192.168.1.10:3999/me`), type
their key, and see its own limits, its usage over today, 7 and 30 days, the
models it may use, and copy-ready setup for Claude Code, Codex and any
OpenAI-compatible client. It shows nothing of other keys, accounts or
providers. Gateway → Gateway keys shows that address with a Copy button,
so it can be handed out with the keys.

A gateway key can also be held to some **models** (#882): pick them with the
**All models** badge on the key's row (in the row's **⋯** where it doesn't
fit), or run `magpie gateway-key models <id>
openai/gpt-5 anthropic/*` (`all` takes the restriction off). A pattern is
`<provider>/<model>` or `<provider>/*`, matched against the provider that
serves the call, so a bare model name is resolved first, or a routing group,
`group/<id>` (`group/*` for every group). A key that names a group may use
the group with every member in it, though not those members asked for by
name. Such a key sees only its models in `/v1/models`, `/v1/codex/models`
and the Anthropic and Gemini lists, and is refused any other model with a
403 in the API's error shape before a provider is asked; a fallback it may
not use is skipped. A routing group of your own is the key's only when it
names it, even when every model in the group is one the key may use (a key
given `google/gemini-3.8` neither sees nor may ask a group you made of that
model alone; kautism on Discord); a group magpie found (`auto/<model>`,
one model several providers serve) is the key's when it may use every
provider's model in it. A key that names accounts and no model may use a
group of yours made only of those accounts' providers' models, as it may
every such model. A key that names a group and accounts may use that group on
those accounts, and none of their providers' other models (falconzyx,
#12105): list `<provider>/*` too for those. A bare name that is both a group of yours and a model
the key may use is that model for the key. A key with no models
listed may use every model.

A decision model (Jev, Clef and the like) is a model too: a routing group
the key names asks its own decision model for every turn, whatever the key
lists, but the key may ask one itself, at `/v1/systemone` or in another
magpie's list of decision models, only when it names it (or its
`<provider>/*`). The menu lists the decision models after their provider's
chat models, each marked as one (Kautism on Discord).

A gateway key can also be held to some **MCP servers and tools** (wakaka
on Discord): pick them under **MCP servers** in the key row's ⋯ menu (a
key held to some then shows a badge that opens the same list), or run
`magpie gateway-key mcp <id> github fs/read_file` (`all` takes the
restriction off, `none` gives the key no MCP server). An entry is a
server's name, every tool of it, or `<server>/<tool>`, that tool alone; the
servers are the Library's (by their names there) and magpie's own:
`magpie-web-search`, `magpie-vision`, `magpie-image`, `magpie-browser` and
`magpie-tools`. Every route that reaches a server holds the key to it: the
MCP hub lists only the servers and tools the key may use and refuses a
call of any other; `/mcp/<name>` and `/mcp/run/<name>` answer 403 for a
server the key may not use, leave the tools it may not use out of
`tools/list` and refuse a `tools/call` of one; magpie's own servers do the
same, and `/v1/magpie/mcp` lists only those the key may use. A key issued
under a held key is held to its issuer's list too. `GET /v1/magpie/limit`
tells a held key its list as `mcp`. A model's own web search, which magpie
serves through its search when the provider has none, is not an MCP call
and is not held by this list.

A key's two surfaces, the models and the MCP servers, are chosen on their
own (ifitscolorful on X): **No model** at the top of the key's models menu,
or `magpie gateway-key models <id> none`, makes a key for MCP servers only,
and **No MCP server** (`gateway-key mcp <id> none`) one for models only. A
key with neither choice, as every key made before, has both. The gateway
refuses a key for MCP servers only every route that uses a model or tells
of them, by the route the request is sent to before anything is read or
sent upstream (`keySurfaceGuard`): chat completions, responses (its
WebSocket too), messages and count_tokens, embeddings, rerank, images,
audio, video, realtime, `/v1/decisions` and `/v1/systemone`, Gemini's,
Ollama's and Codex's routes, a vendor's own API, the chat page, an
artifact page's model, speech, dictation and send-to-agent calls, every
model list, the quotas, the accounts and routing behind them. The answer
is a 403 with `gateway_key_mcp_only`. A key for models only is refused
every MCP route the same way, with `gateway_key_no_mcp`: the hub,
`/mcp/<name>`, `/mcp/run/<name>`, magpie's own servers,
`/v1/magpie/mcp` and an artifact page's MCP calls (before, it reached them and was given no tool). A key
issued under either is held to the same. From another computer, a key for
MCP servers only is given the Library's servers that run as programs on
this computer, as a key with every model is: its MCP list, not a model
limit, is what holds it, so hold it to the servers it needs. magpie's own
servers that ask a model (`magpie-vision`, `magpie-image`) still work for
it, with the model magpie is set to use for them; leave them out of its
MCP list to keep it off them.

A gateway key can also be held to some **accounts** (#905): the accounts
and keys its requests may use, picked in the same menu right after their
provider's models — an account by who is signed in, a key by its
fingerprint — or with
`magpie gateway-key accounts <id> codex/me@example.com openai/<key id>`
(`all` takes the restriction off). An entry `<provider>/!<account>` keeps
that account out instead: the key may use every other account, those
signed in later too, and is held to no model by it (LeiWang_2000 on X;
the menu's "Keep accounts out…"). The list holds a key to some accounts
**of the providers it names**: a provider it names no account of, the key
uses as its models allow. A key that lists accounts and **no model** may use
only the models of those accounts' providers (`access.HeldModels`, each
`<provider>/*`): ticking only an account narrows the key to it, where it
used to leave the key every model of every other provider (Linka on
Discord). Models and accounts together hold each provider apart
(mayne_wong on X): a provider with an account picked is every model of
it on those accounts, unless some of its models are picked, which then
narrow it; a model picked of another provider never takes it away. A
regular expression, or a wildcard before a model's last `/`, may name
any provider's models, so beside one no account adds its provider. The list keeps an account by its stable id, kept
through renames, shown by who is signed in; one gone later — a key
rotated, an account signed out, an account of an agent that keeps no
logins renamed — is kept as it is, matching nothing, so the key is held
closer, never wider. A routing group the key names is its members'
through the accounts it may use only: naming a group is not naming its
accounts, and magpie's own calls for the key — a web search, a picture
described, a Codex title — are of the models the user picked, but their
spend lands on an account, so the accounts hold them too. When every
account or key behind a model is one the key may not use, the request is
refused with a 403 in the API's own error shape naming the model and the
accounts it may use, before a provider is asked — after a usage cap's 429
and before an account barred for the model's — and `/v1/models` lists the
key only the models an account or key it may use serves, the Routing
view's left-out list marking what the key held out. A key with no
accounts listed may use every account, as keys always did.

An **account group** names a set of accounts of any providers
(LeiWang_2000 on X): made in the Gateway page's "Account groups" or with
`magpie gateway-key groups add <name> <accounts…>`, and named in a key's
accounts as `@<group>` to use them or `!@<group>` to keep them out, in the
same menus. A key reads the group as it is on each request, so changing a
group's accounts changes every key that names it; an account signed out
since matches nothing, and a group a key names can't be removed. Groups
are backed up and synced with the gateway keys.

While LAN sharing is enabled, or `MAGPIE_ADDR` puts the gateway on the
network (a host other than loopback or `localhost`: `0.0.0.0` in the Docker
image, a server's address), remote requests require an enabled gateway key
sent as Bearer, `x-api-key`, `x-goog-api-key` or `?key=`; one without gets
401. A request is remote when its peer isn't loopback, which includes
Docker's port publishing (the peer is the bridge, not the host's loopback)
and a WSL distro under NAT. Loopback remains permissive: any token works,
including a stale or disabled gateway key. Only a valid, enabled key is
attributed to its named identity. Neither shared nor on the network, a
remote request is refused (403). A `MAGPIE_ADDR` pinned to one interface's
address asks a key even of this computer's agents calling that address;
`0.0.0.0` with agents on `127.0.0.1` doesn't. The Claude subscription's
own tool calls back to magpie are let in there by their run's one-time
token, without a key (#1546).
Sharing listens on every interface, unless `MAGPIE_ADDR` names a host of its
own: `MAGPIE_ADDR=127.0.0.1:3425` behind Tailscale Serve, or one interface's
address, stays where it is while shared, and what reaches it from elsewhere
still needs an enabled gateway key (#1112).

**Codex on another computer** (#1281) can name the shared magpie its model
provider, with a gateway key, and read magpie's models in Codex's own
catalog shape from `GET /v1/codex/models`. `/v1/models` is OpenAI's list,
which Codex can't read, and `/backend-api/codex/models` is the ChatGPT
backend's, for a Codex signed in to ChatGPT on the gateway's own computer;
a gateway key gets a 401 there.

```toml
model_provider = "magpie"
model = "provider/model"

[model_providers.magpie]
name = "magpie"
base_url = "http://192.168.1.20:3425/v1"
model_catalog_url = "http://192.168.1.20:3425/v1/codex/models"
env_key = "MAGPIE_API_KEY"   # the gateway key
wire_api = "responses"
supports_websockets = false
http_headers = { "x-openai-actor-authorization" = "magpie" }   # Codex's image tool
```

Codex offers its image tool (`image_gen`) on a provider of its own only with
that header; without it the model says built-in image generation is
unavailable.

The list is the models the shared magpie shows Codex (its Agents page
picks), each as the `model_catalog_json` magpie writes for a Codex on its
own computer describes it, and only the models the key may use. Codex 0.161
reads it by default; 0.160 needs `[features] api_key_model_discovery = true`.
Codex before 0.166 reads at most 1 MiB of a catalog, and every entry
carries the instructions official Codex sends its model (about 21 KB), so
for such a Codex past about 48 models the list keeps the first that fit and
the answer's `X-Magpie-Left-Out` header says how many it left out: update
Codex, pick fewer for Codex, or hold the key to fewer. Codex 0.166 and later
read the list whole (magpie knows it by the `client_version` Codex sends).

A request that reaches loopback through a proxy or tunnel on this computer
(Cloudflare Tunnel's `cloudflared`, ngrok, Tailscale serve or funnel, frp's
HTTP proxy, Caddy, nginx) is someone else's, and is answered as one from
another machine (#1022): it carries a forwarding header (`Forwarded`,
`X-Forwarded-For`, `X-Real-IP`, `Cf-Connecting-IP`, `True-Client-IP`,
`Tailscale-User-Login`, or a tunnel's own mark: `Cf-Ray`, `Cdn-Loop`,
`Tailscale-Funnel-Request`, `X-Forwarded-Host`, `Via`), which no agent sends. Without sharing it is refused;
with sharing, a `MAGPIE_ADDR` on the network, or **Settings → Network and
sharing → Advanced → Answer tunnels on this computer** on, it needs an
enabled gateway key, as from the network. This
covers every route: the model APIs, quotas, MCP sign-ins. To serve magpie
through a Cloudflare Tunnel (a named one or a quick
`cloudflared tunnel --url http://127.0.0.1:3425`), Tailscale Funnel or
ngrok, to a cloud agent for instance, turn on **Answer tunnels on this
computer** (`magpie lan tunnels on`), add a gateway key for each client,
point the tunnel's service at `http://127.0.0.1:3425`, and give clients the
tunnel's address with that key. The gateway keeps listening on loopback
alone, so other computers on the network still don't reach it; **Share on
local network** answers tunnels too, and opens it to them. A tunnel to
`magpie web`'s page port still needs sharing on: that port may listen on
the network, and passes on whoever reached it with an `X-Forwarded-For`.
A tunnel that forwards bare TCP (frp's `tcp`, `ssh -R`, socat) adds no header
and can't be told from an agent here: point it at this computer's LAN
address with sharing on, not at loopback. A proxy here that signs its
clients in itself can be trusted with `MAGPIE_TRUST_PROXY=1`, which keeps
what it forwards local, as before. The refusal names each forwarding header
that came and its value. Trae CN's custom models arrive this way with no
proxy of the user's: Trae's servers make the call and Trae's client here
replays it, with an `X-Forwarded-For` of an address on Trae's side
(#3439, #5073), so it needs sharing and a gateway key too. No header's
value makes a request local: a client behind a tunnel can write
`X-Forwarded-For: 127.0.0.1` itself, and a proxy here in front of
another (a tunnel into nginx with `X-Forwarded-For $remote_addr`) puts
loopback in it for everyone.

On loopback the gateway takes any token, since only this computer reaches
it there. To ask a key of this computer's own programs too (another
account on a shared computer, a container on the host's network), turn on
**Settings → Network and sharing → Advanced → Require a key on this
computer** (`magpie lan localkey on`; off by default). magpie makes a
random key once, keeps it in its folder (`local-key`, readable by you
alone), and writes it into every agent it connected, in its key or, for an
agent it writes no key for, first in its address
(`http://127.0.0.1:3425/local-…/v1`); its MCP router entries, the servers
Codex is given through it, plugins (`MAGPIE_KEY`) and magpie's own
commands send it too. Infinitary, whose key you paste in it yourself, has a
random key of its own, set or not: **Copy key** on its row on the Agents
page, ended by disconnecting it there. Claude for Microsoft 365 is a web
page, so it gets a gateway key of its own, listed with the others; **Copy
address** and **Copy key** on its row give what its sign-in asks for, and
disconnecting it removes the key. While the setting is on, the address
in Infinitary's file holds the local key as well. A request on loopback is
then answered only with one of these keys or an enabled gateway key, on every
route: the model APIs, `count_tokens`, `/v1/models`, quotas, the MCP
router and plugins' paths. A request without one is refused 401, with a
reason that names the setting.
What carries a proof of its own is still answered without a key, as from
another computer: the key and join pages, magpie's CA, an image link, an
artifact's page and its runtime's calls, and `GET /` and `/v1`, which
only say which magpie answers. Claude Code signed in with claude.ai is
given the key while the setting is on, in place of its sign-in; connect
it to its own account again after turning the setting off. Turning it off
writes every agent back without the key.

Infinitary refuses a whole reply that has its key anywhere in it, so a key
that is a word (`magpie`, `magpie-infinitary`) loses every turn that names
it, a folder's name included. Infinitary's row on the Agents page names the
old key once Infinitary has sent one (not `magpie` at the plain `/v1`
address, which any agent may send). To change it, copy Infinitary's key on
the Agents page, edit the magpie connection in Infinitary, and paste it over
the old one. For a connection you typed in by hand, turn Infinitary on in
the Agents page first and copy the key only: choosing the file there would
add a second connection. As you save, Infinitary checks each model you added
again, with a few small requests each, and saves nothing while one of them
fails; the old key goes on working. Then leave that model out and save
again: untick it in Infinitary's models on magpie's Agents page for a
connection from magpie's file, or use Infinitary's own **Remove the failing
models** for one typed in by hand.

To let other computers in only from some addresses, list them as IPs and
CIDR ranges in **Settings → Network and sharing → Allowed addresses**, or in
`MAGPIE_ALLOW_IPS` (`203.0.113.7,10.0.0.0/8,2001:db8::/32`), which comes
first. A request from any other address is refused 403, even with an
enabled gateway key, and the refusal names the address it came from. This
computer is always let in. The address is the connection's own, never a
forwarding header, so behind a proxy or tunnel every client has the proxy's
address: limit them at the proxy. A mistyped entry in `MAGPIE_ALLOW_IPS`
lets nothing in rather than everything. When settings.json can't be read, or
doesn't parse and has no good backup, the list read last stays in force; if
none was read since magpie started, only this computer is let in until the
file is repaired. `magpie web`'s page honours the same list.

**HTTPS.** A magpie reached over the internet (a server used as a relay)
can serve HTTPS itself, with no proxy in front:

```sh
magpie serve --tls-cert /etc/letsencrypt/live/relay.example.com/fullchain.pem \
             --tls-key  /etc/letsencrypt/live/relay.example.com/privkey.pem
```

`MAGPIE_TLS_CERT` and `MAGPIE_TLS_KEY` do the same (for Docker), and `magpie
web` and `magpie daemon install` take the same flags; the service keeps the
pair when it is installed again without them, and `--no-tls` takes it away.
The files are PEM: the certificate with its chain after it, and its private
key. One without the other, or files that don't load, refuse to start
rather than serve plain HTTP. The certificate is read again when either
file changes, so a renewal (certbot, acme.sh) is served on the next
connection without a restart; files that don't load then (a renewal half
written) leave the one before in place, and the log says so. Other
computers reach the gateway, and `magpie web`'s page, over `https://` only,
and the network links magpie prints say `https://`; plain HTTP from them is
answered 400. This computer may still call `http://127.0.0.1` on the same
port, as the agents, MCP servers and status checks magpie wires here do,
since no certificate for the server's name covers loopback. A container or
a WSL distro calling through its NAT address is another computer, and uses
`https://`. Gateway keys, sharing and allowed addresses work as over HTTP.

**HTTPS on the local network.** Without a certificate of your own, turn
on Settings → Network and sharing → HTTPS (or `magpie https on`; zhangly1
on X: Claude on another computer needed magpie at `https://`). magpie
serves other computers `https://` with a certificate its own CA (the mTLS
one, in `~/.config/magpie/mtls`) signs for this computer's names, its
addresses and the name the client dialled; this computer keeps plain
`http://`. Each computer that calls magpie trusts the CA once: Save under
magpie's CA puts `magpie-ca.crt` in Downloads, and the gateway serves it
to any address the share lets in, without a key, at
`https://<this computer>:<port>/magpie-ca.crt` (`curl -kO`, then check its
SHA-256 against the one Settings and `magpie https` show). Then:

```sh
# macOS
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain magpie-ca.crt
# Windows, as administrator
certutil -addstore -f Root magpie-ca.crt
# Debian, Ubuntu
sudo cp magpie-ca.crt /usr/local/share/ca-certificates/ && sudo update-ca-certificates
# Claude Code and other Node apps, which keep their own list
export NODE_EXTRA_CA_CERTS=/path/to/magpie-ca.crt
```

Windows' own `curl.exe` checks revocation, which a private CA has none
of, so it needs `--ssl-no-revoke`; Node, browsers and Claude Code don't.

To serve a certificate of your own instead (one your network's CA, or a
public one, signed), Import… under Certificate (or `magpie https import
cert.pem key.pem`): PEM, the certificate with its chain and an
unencrypted key, in one file or several. It is kept in
`~/.config/magpie/https` and read again when it changes; Remove goes back
to magpie's CA. `--tls-cert` comes before both. A page open from another
computer can't turn HTTPS on or off under itself.

**HTTPS for apps on this computer.** Some apps take only an `https://`
base URL (eachg0 on X). With HTTPS on, this computer calls magpie at
`https://localhost:<port>` as well as `http://` (Settings shows the
address under This computer, with Copy). Turn on Trust on this computer
(or `magpie https trust`) and the system trusts it, after its own prompt:

- macOS: the login keychain, trusted for SSL in your own trust settings;
  macOS asks for your password. Safari, Chrome, Apple's `curl`, Go
  programs and apps on Apple's TLS take it.
- Windows: your own Root certificates; Windows asks you to confirm. Edge,
  Chrome and Go programs take it. Windows' `curl.exe` still needs
  `--ssl-no-revoke`.
- Linux: the system's certificates (`update-ca-certificates`, or
  `update-ca-trust`), as root through the desktop's password prompt
  (pkexec); without one, Settings and `magpie https` show the `sudo`
  command to run. OpenSSL, `curl`, Python's `ssl` and Go programs take it.

Node apps (Claude Code among them) keep their own list: once trusted,
Settings shows `NODE_EXTRA_CA_CERTS=<file>` to copy. Python's `requests`
reads certifi's list, not the system's: give it `REQUESTS_CA_BUNDLE`.

What is trusted is a CA of its own, made on that click
(`~/.config/magpie/mtls/local-ca.pem`), not the CA other computers trust.
It is name-constrained: it can sign only server certificates, only for
`localhost` and its subdomains, this computer's own name (and its `.local`
name; a name such as `dev` that is a public suffix is left out),
loopback and the private address ranges (10/8, 172.16/12, 192.168/16,
100.64/10, 169.254/16, fc00::/7, fe80::/10). A certificate it signed for
any other name or address, or for anything but a server, fails
verification. Settings and `magpie https` show its SHA-256. Only this
computer's connections to those names get its certificate; other
computers, WSL included, get the one above. Turning it off (`magpie https
untrust`) takes it out of the system and deletes it and its key. A Node
app here given `NODE_EXTRA_CA_CERTS=magpie-ca.crt` before trusting needs
the new file named instead.

**Client certificates (mTLS).** A magpie open to the internet can also
ask every other computer for a client certificate it issued itself
(hhdaxia on X, #5596), so a stolen gateway key alone gets nowhere. Turn on
Settings → Network and sharing → Require a client certificate (or `magpie
mtls on`). magpie makes its own CA in `~/.config/magpie/mtls`; with no
`--tls-cert` it serves other computers `https://` with a certificate that
CA signs, so they need its `ca.pem`. Issue each device a certificate under
Client certificates (or `magpie mtls issue laptop`): `client.pem`,
`client-key.pem` and `ca.pem` are saved to Downloads/magpie-laptop, and the
key is kept nowhere else. Issuing the same name again, or Revoke (`magpie
mtls revoke laptop`), refuses the old one at once, on connections already
open too. A request from another computer without a good certificate is
refused 403 (or at the handshake), with a gateway key or without. This
computer, and a WSL distro's agent with its key, are answered as before,
over plain `http://127.0.0.1` too. A page open from another computer can't
turn it on without a certificate, nor revoke or reissue its own.

On the other computer, give a Remote magpie (or any provider of your own at
an `https://` address, such as one behind an Nginx that checks client
certificates) the three files under Advanced → Client certificate. They are
shown only to that provider's own host. curl takes them as `--cert
client.pem --key client-key.pem --cacert ca.pem`. Not covered yet: a proxy
or tunnel in front of magpie can't pass a certificate on, so with mTLS on
its requests are refused unless it checks certificates itself and
`MAGPIE_TRUST_PROXY=1` is set; `magpie web`'s page port doesn't hand
gateway calls on under mTLS (call the gateway's own port); there is no
`.p12` for a browser yet (`openssl pkcs12 -export -in client.pem -inkey
client-key.pem -out laptop.p12` makes one).

**A self-signed certificate.** A Remote magpie, a provider of your own,
or a preset pointed at a server of yours (Ollama or LM Studio on another
computer behind `https://`), on a domain whose certificate this computer
doesn't trust, such as a self-signed one, or one macOS calls "not
standards compliant", can be trusted as it is (Zhangzhangi on X): Advanced → Server certificate → Trust
its certificate… shows the certificate the server answers with, its
SHA-256 fingerprint, names and dates. Check the fingerprint against the
server's (`openssl x509 -in cert.pem -noout -fingerprint -sha256`) and
Trust it. From then on that provider's own host is taken with that one
certificate alone, its chain, name and dates unchecked, and any other
certificate is refused; the editor says so in red. A certificate renewed
later has to be trusted again. Verify it again takes the pin off. It is
off by default and kept for that provider alone. A preset's own vendor
addresses never take one: the row shows only for an `https://` address
at a host the preset doesn't name.

Caddy is the alternative that also gets the certificate for you: run
`relay.example.com { reverse_proxy 127.0.0.1:3425 }` with sharing on and a
gateway key per client. A proxy on this computer adds forwarding headers,
so its requests count as another computer's, as above.

**Usage → Overview → Gateway keys** groups calls by the client's key, never
the provider's credential. **Usage → Requests** offers the same filter;
CSV includes `caller_key_id` and `caller_key_name`. Deleted keys keep their
history. The usual local `magpie` token and older records stay unattributed.
Caller attribution includes chat, images, video creation and System One.
Provider attribution stays independent; CSV puts `provider_key_*` before
`caller_key_*`.
An existing LAN key becomes **Magpie** without changing the credential.
`lanKey` remains in settings for older Magpie versions. Disabling or removing
the default key replaces that mirror with a random non-empty revoked value;
rotation does not re-enable it. Turning sharing off and on again neither
re-enables a disabled default key nor makes a removed one again; only
asking for a new sharing key makes one. The key store records migration completion,
even if `lanKeyId` cannot be saved, so reads do not keep retrying that write.
A migration write failure is logged without preventing gateway startup,
CLI key management, or the Settings and key-list pages from opening.
If settings are read-only, changing the default key fails without changing
it: make `settings.json` writable and retry so older versions cannot keep
accepting its old credential. Independent named keys remain manageable.
Gateway credentials stay in `~/.config/magpie/caller-keys.json` (XDG-aware,
mode `0600`), never in usage records or list responses.

Baidu Qianfan's [Token Plans](https://cloud.baidu.com/doc/qianfan/s/Dmrabu8b6)
are available as `baidu-qianfan`: a personal (个人版) and an enterprise (企业版)
plan and pay as you go, each with its own Chat Completions, Responses and
Anthropic Messages endpoints, and a key that works only on its own plan. Add
it with `magpie provider add baidu-qianfan <api-key>` — the id it carried its
first day, `qianfan-token-plan`, is taken too. The plans serve no model list,
so the preset carries their documented models; pay as you go serves its own
at `/v2/models`.

Alibaba's Token Plan is sold in two places, each with its own `sk-sp-` key
that only its own host takes: on the Qwen AI platform as `qwen-token-plan`
(`token-plan.maas.qianwenaiapi.com`), and on Alibaba Cloud Bailian as
`bailian-token-plan` (`token-plan.cn-beijing.maas.aliyuncs.com`). Alibaba Cloud's international
plan is `alibaba-token-plan` (`token-plan.ap-southeast-1.maas.aliyuncs.com`),
and the two at aliyuncs.com show the plan's windows on the Usage page once the
provider's editor is given the Alibaba Cloud account's AccessKey ID and Secret
(the `sk-sp-` key cannot read them). All serve
Chat Completions at `/compatible-mode/v1` and Anthropic Messages at
`/apps/anthropic`, and carry the plans' documented text models for when the
host lists none. Bailian's also answers its decision model,
`decision-model`, on System One at `/compatible-mode/v1/systemone`
with the same key, so a routing group can pick it as its classifier. The
same model on the Qwen AI platform's pay as you go is `qwen-decision`
(`maas.qianwenaiapi.com`), and on a Bailian workspace `bailian-decision`,
at `https://<workspace id>.<region>.maas.aliyuncs.com/compatible-mode/v1`
for each region Bailian's decision API doc lists (Beijing, Singapore,
Virginia, Frankfurt, Tokyo, Hong Kong). Its preview id,
`decision-model-preview`, which magpie asked until 2026-12-15 and the doc
no longer names (a Test of it answered 404), is read as `decision-model` where it is still saved (a
provider's picked models, its fetched list, a group's classifier).
Neither plan has an API for its credits: the console's subscription page
shows them, so magpie shows no plan usage for these keys.

Volcengine Ark's System One API, in beta, is `volcengine-decision`: an Ark
API key, asked at `https://ark.cn-beijing.volces.com/api/v1/systemone` with
the `ark-beta-systemone-api: true` header magpie adds on Ark's host, and its
one decision model `doubao-seed-2-1-lite-260915`. The Coding and Agent
Plans' paths don't serve it, so it bills as pay as you go.

Perplexity's deciders are `perplexity-decision`: a Perplexity API key (made
at console.perplexity.ai), asked at `https://api.perplexity.ai/v1/decisions`
with `pplx-decider-v1.3` or `pplx-decider-flash-v1.3`. `/v1/systemone` sends
them the state, the questions and `images` (as image parts of the state).
An NVIDIA NIM provider (`integrate.api.nvidia.com`) decides with
`perplexity-ai/pplx-decider-v1.3` on its own key with nothing to set; it
takes text only, so an object state goes as its JSON text. A System One URL
you give ending in `/systemone` or `/decisions` is asked as it is; any other
has `/systemone` added.

A Google Gemini provider with an AI Studio key (the `google` preset) decides
with `google/gemini-decision-2` or `google/gemini-decision-1` on Google's
Decisions API, on the same keys; a later `gemini-decision-<n>` Google lists
is one of its decision models once the provider's models are fetched again.
`/v1/systemone` sends it the state, the questions, and `images` and `audio`,
each a list of data: URLs or URLs. A decision model that can't take audio
is refused a request with audio, with a 400 that says so.

Qwen Cloud (qwencloud.com), Alibaba's international Qwen platform, has keys
of its own, made at home.qwencloud.com. Its pay as you go is `qwencloud`,
at `{region}.maas.qwencloudapi.com` in six regions (`ap-southeast-1`, the
default, `us-east-1`, `eu-central-1`, `ap-northeast-1`, `cn-hongkong` and
`cn-beijing`), each region's `sk-ws-` key taken only there. Its Token Plan is
`qwencloud-token-plan` (`token-plan.maas.qwencloudapi.com`, Singapore only,
`sk-sp-` keys), with the plan's documented text models. Both serve Chat
Completions at `/compatible-mode/v1` and Anthropic Messages at
`/apps/anthropic`.

### Management API

A script or a provisioning tool manages providers, accounts, gateway keys and
account groups with no hand-edited file (ljayic on X). The routes are under
`/v1/magpie/admin/` and are the app's own handlers, so a page and a script
can't drift:

| Route | What it does |
| --- | --- |
| `GET providers` | the Providers list, as the app shows it (keys masked) |
| `POST provider/{action}` | `save`, `delete`, `on`, `off`, `name`, `efforts`, `images`, `arrange`, `route`, `affinity`, `sink`, `usefirst`, `test`, `models`, `list`, and each key's or account's setting (`accountcap`, `accountname`, `windowcap`, `accountweight`, `keyspendcap`, `budget`, `keyexpiring`, …) |
| `POST keys/{action}`, `POST login/{action}`, `GET login/usage` | a provider's keys, and its signed-in accounts |
| `POST signin` `{"agent": …}`, `GET signin/{id}`, `POST signin/{id}/cancel`, `POST signin/{id}/callback` | OAuth sign-in: the answer holds the vendor's page and the code to type there. Nothing is opened on this computer and no password is taken |
| `GET gateway-keys[/models\|/mcp\|/account-windows]`, `POST gateway-keys/{action}` | gateway keys: `add-key`, `rename-key`, `rotate-key`, `limit-key`, `models-key`, `accounts-key`, `mcp-key`, `access-key`, `on-key`, `off-key`, `remove-key`, … |
| `GET account-groups`, `POST account-groups/{action}` | named account groups |
| `GET routing-groups`, `GET routing-groups/{id}` | the Routing page's groups and combos, as the app shows them; one by its id or `group/<id>` |
| `POST routing-groups/create`, `POST routing-groups/update` | a group or combo made, or changed: `create` takes the editor's body (`name`, `members`, …) and is 409 for an id in use; `update` takes `id` and only the fields to change, the rest kept (`from` and a new `id` rename it, and the combos naming it follow) |
| `POST routing-groups/{action}` | the Routing page's own: `save`, `delete` (`id` or `ids`; refused while a combo names it), `copy`, `switch`, `arrange`, `pick`, `defaults`, `template`, `share`, `import`, `show`, `refind` (a found group you changed, magpie's again) |

Bodies are the app's own JSON, and each is checked as the app checks it (a
member a provider doesn't serve, an account it doesn't have, a combo of
itself are 400). A member may name one account, `provider/model#<account>`.
A route or action not listed is a 404: Routing's `found` and `skip`, which
set this computer's agents, are not served. Never
served: a provider's saved key, a gateway key's secret after its `add-key` or
`rotate-key` answer, exporting sign-ins, and what changes this computer's
other apps (moving, showing, restarting).

Who may call it: a gateway key set with `magpie gateway-key admin <id>
local|any`, or in the app from the key's menu, Advanced (Off, From this
computer, From any computer); such a key says Manages magpie in its row. `local` is from this computer only; `any` also from the network
when sharing is on. Only a key the user made can have it: a read-only,
Magpie Browser, issued or expiring key, and the default sharing key, can't,
and the API can't set the level on any key, so it can't raise its own
caller. A request with no key is 401, a key without the level 403
(`gateway_key_not_admin`). Browsers never call it, with or without a key:
any request with `Origin` (`null`, a foreign page, a listed page or
`*.localhost` among them) or `Sec-Fetch-*` is 403, and so is one that
reached loopback under another name (a rebound page's GET has neither).
Answers are `Cache-Control: no-store`. The import and export of sign-ins
is left out on purpose: it would hand a script every account's secrets
([#6307](https://github.com/yetone/magpie/issues/6307)).

#### The Library's instructions and skills

A key can be let write the Library's instructions (what agents are given
as their system prompt) and its skills from a script, with no Git sync
(new_niu_ma on X), and with it nothing else of magpie's:

| Route | What it does |
| --- | --- |
| `GET library/instructions` | the instructions, as the Library page shows them; a set kept in a file of yours by its name, with `managed` |
| `POST library/instructions/save` | the page's own save (`shared`, `agents`, `extra`, `texts`, `take` and `rewrite` (agents' ids: their files' edits into the library, or the library's text over them), `create`, `rename`, `remove`, `activate`, `setsOn`, `setAgents`, `join`, and the sub-rules' `subTexts`, `subAdd`, …) |
| `GET library/skills` | `skills`, and `autoUpdateSkills` (Update by themselves) |
| `POST library/skills/{action}` | `install` (`source`), `update` (`name`), `update-all`, `remove` (`name`), `auto-update` (`on`) |

Who may call them: a key set with `magpie gateway-key library <id>
local|any`, or in the app from the key's menu, Advanced, Library API; such
a key says Writes the Library in its row. It is apart from `admin`: a
Library key gets 403 on every other route, and a key that manages magpie
gets 403 here, since what these write goes into every agent's prompt.
Who can hold it, `local` and `any`, Origin and rebinding are as above,
and neither the API nor a managing key can set it, rotate or remove such
a key. A skill is installed only from a repository over https (a GitHub
`owner/repo`, or an `https://` git address): a folder on this computer, a
`file://` or SSH address (which git reaches with this computer's own key)
and a project's folder (`dir`) are 400. `update` and `update-all` fetch as
`install` does, what anyone can download: a skill of yours that needs your
GitHub token or git's sign-in is left as it is and said (`unupdated`), and
updated from magpie as before. A skill installed here is fetched so by
every later update, the automatic one too, until you install it in magpie
yourself; one installed here by an older version has no record of it and
counts as installed by you, until it is removed and installed here again.
`auto-update` turns the switch, and magpie looks within the hour. A skill
removed here always goes to the backups; `noBackup` does nothing. A set
kept in a file of yours, linked there in the Library or by a link in the
library's own folder, is managed in magpie (the page, the TUI, `magpie library`): these routes
list it by name, whether it is on and its agents, with `"managed": true`,
and a save that would change it, or switch it off for another, is 400
with nothing written. What an agent gets besides (`extra`), kept so, is
the same. `create` adds a set with a text of its own (`texts`); one with
a `file` is 400. The answers carry the
instructions or the skills alone, never the MCP servers and their keys,
which stay out, as do skill files one by one, plugins, hooks and
subagents.

The MCP router's `run_code` can save a script as a skill (`save_as`). An
agent on this computer may; one on another computer only with a key set to
`any` here, and a web page never.

### Embeddings and rerank

The gateway serves two retrieval APIs beside chat, at `/v1/embeddings` and
`/v1/rerank` (also without `/v1`). Both take the gateway's key, as chat does,
and the model is named as `/v1/models` names one, `provider/model` or the
bare id.

- `/v1/embeddings` takes OpenAI's body: `model`, `input` (a string or a
  list), and whatever else the vendor takes (`dimensions`,
  `encoding_format`; Voyage's `input_type`, `output_dimension`,
  `output_dtype`, `truncation`).
- `/v1/rerank` takes the body Cohere, Jina and Voyage share: `model`,
  `query`, `documents` (a list of strings), and `top_n` (Cohere, Jina) or
  `top_k` (Voyage), `return_documents`. The answer is the vendor's, its
  results in `results` (Cohere, Jina) or `data` (Voyage), each an `index`
  into `documents` with its `relevance_score`.

The body goes to the provider's `<base>/embeddings` or `<base>/rerank` as
sent, with only `model` changed to the vendor's name for it, and the answer
comes back as the vendor gave it, a refusal with its status and words. The
tokens counted are its `usage.total_tokens`. A model is asked only on its own
API's route: an embedding model named on `/v1/rerank`, or a reranker on
`/v1/embeddings`, is a 404, and neither is in the models agents are offered.
A model several providers serve under one id is a routing group of its kind
made per request (see Routing groups).

Voyage AI (`voyage`, heatonz on Discord) is a preset of only these: an
API key from dashboard.voyageai.com, at `https://api.voyageai.com/v1`. It has
no list of models to fetch, so the preset names them: the embedding models
`voyage-4-large`, `voyage-4`, `voyage-4-lite`, `voyage-code-4`,
`voyage-finance-2`, `voyage-law-2`, `voyage-3-large`, `voyage-3.5`,
`voyage-3.5-lite`, `voyage-code-3` and `voyage-code-2`, and the rerankers
`rerank-3`, `rerank-3-lite`, `rerank-2.5` and `rerank-2.5-lite`. Its Test asks
`voyage-4-large` for one embedding. Its contextualized
(`/v1/contextualizedembeddings`) and multimodal (`/v1/multimodalembeddings`)
embeddings have no route here.

```sh
curl localhost:3425/v1/rerank -H "Authorization: Bearer $MAGPIE_KEY" \
  -d '{"model":"voyage/rerank-3","query":"what eats seeds","documents":["a magpie","a stone"],"top_k":1}'
```

### Decisions

`/v1/decisions` (also without `/v1`) is OpenAI's Decisions API: a model
(`gpt-6-luna`), an `input` every question shares (text, images, a
conversation), and `questions`, each answered with a probability, a choice
or a score. It takes the gateway's key, as chat does, and is sent as given,
only `model` changed, to an OpenAI API key, to Azure OpenAI (at
`/openai/v1/decisions`, the model your deployment's name) or to another
magpie. An API key whose `decisions=` is set is asked there, whatever its
chat URL. Any other provider is refused with a 400 that says so. Only input
tokens are counted, cached ones apart.

A decision model that answers System One instead (Qwen's
`decision-model`, Ark's, a Jev, a Clef, a plugin's, or a decision
group) is asked there: a predicate goes as a `noul` question, a choice's
values as its criteria, a score's levels as its criteria least first, and
`input` as the state (a string as it is, messages as
`{"messages":[{role, content}]}`, JSON parts as their JSON). The answer comes
back in the Decisions shape, in the questions' order, with the input and
output tokens. What System One has no counterpart for (an image where the
model isn't a Clef, a tool call or its output, another field such as
`reasoning`) is refused with a 400 that names it, and nothing is sent. The
other way, `/v1/systemone` with a model only the Decisions API serves
(`openai/gpt-6-luna`) is asked there and answered as System One answers.
A body in System One's shape (`state` and a map of `questions`, as
Perplexity's SDK sends) is taken at `/v1/decisions` too, and answered as
`/v1/systemone` answers it.

```sh
curl localhost:3425/v1/decisions -H "Authorization: Bearer $MAGPIE_KEY" \
  -d '{"model":"gpt-6-luna","input":"The parcel arrived torn open.","questions":[{"type":"predicate","name":"damaged","instructions":"Was the parcel damaged?"}]}'
```

### Google Vertex AI

Google Vertex AI (`google-vertex`), which Google's documentation now calls
Gemini Enterprise Agent Platform, serves Google's Gemini models from your own
Google Cloud project, which is billed for them. It serves the
[partner and open models](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/maas/call-open-model-apis)
too, such as DeepSeek, GLM and gpt-oss. It takes no API key: each
request is signed with a token minted from your Google credentials. First turn
on the Agent Platform API (`aiplatform.googleapis.com`) in the project (billing
has to be on there), then sign in with `gcloud auth application-default login`
or have a service account's key file
([Google's guide](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/start/gcp-auth)).
[Where magpie looks for the credentials, and the kinds it reads](subsystems/providers-accounts.md#responsibilities-and-sources-of-truth).

```sh
magpie provider add google-vertex project=my-project
magpie provider set google-vertex location=us-central1        # global (the default), us, eu or a region
magpie provider set google-vertex credentials=~/keys/vertex.json
magpie provider set google-vertex impersonate=vertex@my-project.iam.gserviceaccount.com
magpie provider set google-vertex impersonate=                # empty clears it
magpie provider test google-vertex
```

`project=` is the project's id. `location=` is `global` (the default, and what
an empty value goes back to), `us`, `eu` or a region such as `us-central1`.
`credentials=` names a credentials file to sign with in place of gcloud's
sign-in, such as a service account's key; a relative path is made full from
the folder the command runs in. `impersonate=` has requests made as that
service account; the account signed in needs the Service Account Token Creator
role on it. The app's editor asks the same in **Project ID**,
**Location**, **Credentials file** and **Service account**; the TUI's `a` asks
for the project alone, and the CLI sets the rest. A key is refused, and so is
an address (`url=` and the like): the project and location make the only one
its token is sent to. Adding, listing and showing it ask Google nothing; the
credentials are read when a request is signed.

Each location serves models of its own, and Vertex AI has no list to ask which,
so magpie gives each location the models it answered with on 2026-10-06
(and Gemini 4: `gemini-4-argon` since 2026-10-13, `gemini-4-carbon` since
2026-11-10, `gemini-4-hydrogen` since 2026-11-12 and `gemini-4-neon` since
2026-11-18, at `global`, `us` and `eu`):

| Location | Models |
| --- | --- |
| `global` | `gemini-3.8-flash`, `gemini-3.7-flash`, `gemini-3.6-flash`, `gemini-3.5-flash`, `gemini-3.5-flash-lite`, `gemini-4-neon`, `gemini-4-carbon`, `gemini-4-hydrogen`, `gemini-4-argon`, `gemini-3.1-pro-preview`, `gemini-3.1-pro-preview-customtools`, `gemini-3.1-flash-lite`, `gemini-3-flash-preview`, `gemini-2.5-pro`, `gemini-2.5-flash`, `gemini-2.5-flash-lite`, `deepseek-ai/deepseek-v4.1-flash-maas`, `zai-org/glm-5.2-maas`, `openai/gpt-oss-120b-maas`, `claude-opus-5-5`, `claude-sonnet-5-5`, `claude-haiku-5-5`, `claude-fable-5-2`, `claude-fable-5-1` |
| `us`, `eu` | `gemini-3.8-flash`, `gemini-3.7-flash`, `gemini-3.6-flash`, `gemini-3.5-flash`, `gemini-3.5-flash-lite`, `gemini-4-neon`, `gemini-4-carbon`, `gemini-4-hydrogen`, `gemini-4-argon`, `gemini-3.1-flash-lite` |
| A region | `gemini-2.5-pro`, `gemini-2.5-flash`, `gemini-2.5-flash-lite` |

A Gemini 4 or later model Google releases after these joins `global`, `us`
and `eu` (and express mode) once [models.dev](https://models.dev)'s
`google-vertex` entry lists it, ahead of the Gemini 4 models above, with no
magpie update: magpie's catalog syncs from models.dev. A preview or a cyber
model, which Google gives on its allowlist, is typed in.

A region that serves one more, as asia-northeast1 serves `gemini-3.5-flash`,
has it typed in with the rest you want:

```sh
magpie provider models google-vertex gemini-2.5-pro gemini-2.5-flash gemini-2.5-flash-lite gemini-3.5-flash
magpie provider models google-vertex all     # back to the location's list
```

`magpie provider set google-vertex location=…` keeps the models picked, so pick
again after a move.

A partner model is one whose id names its publisher before a slash, as
`deepseek-ai/deepseek-v4.1-flash-maas` does. magpie asks it on Google's
OpenAI-compatible chat completions in your project
(`…/locations/<location>/endpoints/openapi/chat/completions`) with the same
credentials, and asks a Gemini model on generateContent, with nothing to set.
The three in the `global` row are the ones Google's docs list as live there on
2026-10-28. Another partner model (one in preview, or one Google lists later,
such as `google/gemma-4-26b-a4b-it-maas`) is typed in under its full id, as
any model is:

```sh
magpie provider models google-vertex gemini-3.8-flash deepseek-ai/deepseek-v4.1-flash-maas google/gemma-4-26b-a4b-it-maas
```

Turn each partner model on for the project in Model Garden first: until then
Google refuses it. `magpie provider test google-vertex` tests Gemini, and a
partner model is tested on its own (right-click it in the app, or
`magpie provider test google-vertex <model>`).

Anthropic's Claude is served too, with nothing more to set: a model whose id
starts with `claude-` is asked on Anthropic's Messages API in your project
(`…/locations/<location>/publishers/anthropic/models/<model>:streamRawPredict`,
`:rawPredict` for one answer whole, `count-tokens:rawPredict` for Claude
Code's token counts), as Claude Code asks it with `CLAUDE_CODE_USE_VERTEX`.
Every agent can use it, whatever API it speaks. `global` lists the current
models under the ids Claude Code gives them for Vertex AI, and a newer one
once models.dev's `google-vertex` entry has it (Claude Opus 5.6 and Sonnet 5.6
as `claude-opus-5-6` and `claude-sonnet-5-6`); an older one goes
under Vertex's id with its date, such as `claude-sonnet-4-5@20250929`, typed
in as any model is. At another location (`us-east5`, `europe-west1`), type in
the Claude models it serves. Turn each Claude model on in Model Garden first,
as a partner model is, and test it on its own.

Google's [Priority PayGo](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/priority-paygo)
and [Flex PayGo](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/flex-paygo)
are asked for with request headers. The editor's **Headers** offers both,
`X-Vertex-AI-LLM-Request-Type` and `X-Vertex-AI-LLM-Shared-Request-Type`, to
add; their values are the ones Google's pages give. From the CLI:
`magpie provider set google-vertex header.<Name>=<value>`. [What was seen of
Priority PayGo](subsystems/providers-accounts.md#constraints-and-failure-behavior).

When a request fails:

- `no Google credentials at <file>`: there is no credentials file there. When
  it is the provider's own, correct `credentials=`, or clear it with
  `credentials=` alone; otherwise run `gcloud auth application-default login`,
  or set `credentials=`.
- `GOOGLE_APPLICATION_CREDENTIALS names <file>, which isn't there`, or
  `GOOGLE_APPLICATION_CREDENTIALS is "…", not a full path` (`CLOUDSDK_CONFIG`
  too): the variable names no file magpie can read, and gcloud's own isn't
  read in its place. Give the whole path (a `~/` at its start is the home),
  unset it, or set `credentials=`.
- `the Google credentials in <file>: the sign-in was refused`, with the advice
  to sign in again: the sign-in expired or was revoked. Run the command the
  advice names for that file: `gcloud auth application-default login` (with
  `--impersonate-service-account=` when the file impersonates one) for
  gcloud's Application Default Credentials, `gcloud auth login <account>`
  for a file under gcloud's `legacy_credentials`. A file of your own is
  written anew, or another one given with `credentials=`. The next request
  reads the new file, with no restart.
- A 403 `PERMISSION_DENIED` naming `aiplatform.endpoints.predict`: the account
  that signs, or the service account it goes as, may not use Vertex AI in the
  project. Give it Agent Platform User (`roles/aiplatform.user`) on the project
  ([the role](https://docs.cloud.google.com/gemini-enterprise-agent-platform/machine-learning/general/access-control#aiplatform.user)).
- `impersonating …: the sign-in was refused (403)`: the account signed in
  needs Service Account Token Creator (`roles/iam.serviceAccountTokenCreator`)
  on that service account.

### Plugins

A subscription magpie doesn't sign in to itself can come from an
[OpenCode](https://opencode.ai) provider plugin or a
[pi](https://github.com/earendil-works/pi) package: the npm packages OpenCode
users install to sign in to a plan (their `auth` hook), and the pi packages
that register a provider (`pi.registerProvider`), work in magpie as they do
there. magpie runs them on [Bun](https://bun.sh), downloaded the first
time a plugin needs it, and the plugin signs in, lists the models and makes
each request; magpie serves them to agents like any provider's.

```sh
magpie plugin add workbuddy              # a community plugin by its name (WorkBuddy, think-tags, Qoder)
magpie plugin add opencode-gemini-auth   # an npm package, or a path to a plugin of your own
magpie plugin add pi-antigravity         # a pi package, the same way
magpie plugin                           # the plugins, what each signs in to, and whether you are
magpie plugin login google-plugin       # its sign-in: the method, its questions, the browser or a key
magpie plugin logout google-plugin
magpie plugin off opencode-gemini-auth  # on brings it back; rm removes it; update updates them all
```

A plugin removed leaves its options behind, any keys in them too, for when
it is added again. `magpie plugin rm --all` deletes them with it, as the
tick box in the app's Remove does.

`magpie plugin add` reads a new plugin's own files before it is installed,
as the app does. When the plugin check warns of them, it prints what it
found and asks before any code of the plugin runs; where there is no
terminal to ask on, the plugin isn't installed. `magpie plugin add --yes
<plugin>` installs it all the same. The check is local rules, which can be
wrong.

A provider id magpie already has (google, openai, anthropic) is
`<id>-plugin`. In the app, Settings → Plugins adds and removes them, and
the providers they sign in to are in Add provider → From plugins.

Sometimes two installed plugins sign in to the same provider id, for
example a third-party plugin and your own copy of it. One of them serves
that id: the one you picked, or else the one added last, except that a
third-party package added after a community plugin (`@magpie-community/`)
doesn't take the id from it. Both plugins stay
listed, and each row in Plugins › Installed says which one serves the
provider. The other row has **Use for <provider>**, which switches the
provider to it. `magpie plugin` prints the same thing, and

```sh
magpie plugin use ~/dev/my-acme-auth acme   # this plugin serves acme from now on
```

makes the pick. Each plugin can still be switched off or removed on its
own.

A package is pi's when its `package.json` has a `pi` manifest, the
`pi-package` keyword, or depends on `@earendil-works/pi-coding-agent`.
magpie installs pi beside it and loads it with pi's own loader; the
providers it registers are what magpie uses, and its commands, tools and
renderers are left alone. Its sign-in runs as in pi: an OAuth login's
questions and pages, and the dialogs and pickers it shows (`ctx.ui`, its
terminal components too), are asked in magpie's sign-in; an API key works
as well. pi's own files (its `auth.json` and what a package keeps) are in
`pi/` under magpie's config directory, not your `~/.pi`, unless
`PI_CODING_AGENT_DIR` says otherwise. Requests reach the package as pi
sends them, and its replies keep their thinking and tool calls.

#### For plugin authors

A plugin is an OpenCode plugin or a pi package; nothing magpie-specific is
needed. For an OpenCode plugin magpie reads a few more fields, which
OpenCode ignores:

- **The provider's icon**: `icon` on the `auth` hook, or `"magpie": {
  "icon": "…" }` in the plugin's `package.json` (for every provider it
  signs in to that names none). An `https://` URL of a picture on a public
  host, which magpie fetches once and keeps, or a `data:image/…` URI;
  PNG, JPEG, GIF, WebP, ICO or SVG, at most 1 MB. Anything else is ignored,
  and the icon the plugin market lists for the plugin is shown instead.
  The `package.json` icon is also the card's picture under Discover →
  Unofficial, on GitHub for a repository tagged `magpie-plugin`.
- **The plugin's name**: `"magpie": { "name": "…" }` in its `package.json`
  names its row in Settings → Plugins, and its sidebar tab when its page
  gives no title, for a plugin the community's list doesn't name (that
  list's name wins). A package's npm name, which Bun keys it by, has to be
  ASCII, so this is where a name like 华为云 HUAWEI goes. One line of at
  most 80 bytes; anything else is ignored. It is the package's own word:
  never shown as reviewed, and never used to find a plugin by name.
  A repository tagged `magpie-plugin` shows it on its card under Discover
  → Unofficial, on GitHub too, in place of the repository's name (npm's
  copy of the package says it when the card installs from npm).
- **What the plugin is**: `"magpie": { "summary": { "en": "…", "zh": "…" } }`
  is its card's line under Discover → Unofficial, on GitHub, in the window's
  language (zh-TW reads `zh`), else in English, else GitHub's description.
  A sentence a language: one line of at most 300 bytes, a language code of
  at most 12; anything else is ignored. The tip of the card's "Unreviewed"
  says when the name or the summary is the package's own.
- **An API key's field**: a `type: "api"` method's `label` titles the key's
  field, as OpenCode's dialog does (one that only says "API key" reads
  "<provider> API key"), and its `placeholder` is the hint inside the field
  (and after the question in `magpie plugin login`). The method's `prompts`
  are asked first, as in OpenCode, and reach `authorize(inputs)`. A prompt of
  `type: "password"` (magpie's own; OpenCode has `text` and `select`) is typed unseen:
  a masked field in the app, no echo in `magpie plugin login` (#1982).
- **Sign-in words in other languages**: beside OpenCode's English, a
  method's `labels`, a prompt's `messages`, and a select option's `labels`
  and `hints`, each an object of language code to text (`{"zh": "…",
  "zh-TW": "…", "ja": "…", "de": "…", "ko": "…"}`), as a page's `titles`
  are. The app shows the window's language, then its first part (`zh` for
  `zh-TW`), else the English; `magpie plugin login` stays English.

```js
export const LemonPlugin = async () => ({
  auth: {
    provider: "lemon",
    icon: "https://lemon.example/icon.png", // or "data:image/svg+xml;base64,…"
    methods: [
      { type: "api", label: "Lemon API key (lemon.example/keys)", placeholder: "sk-lemon-…" },
    ],
  },
})
```

In TypeScript, `icon` and `placeholder` aren't in OpenCode's types: build
the hook as a variable (or cast it), or put the icon in `package.json`.

#### Web search APIs from a plugin

A plugin can add a web search API to Settings › Models › Web search with a
`search` hook (magpie's own; OpenCode ignores it). It is listed after
Tavily, Brave and the rest under its own name, and added, keyed, switched
off, reordered and removed like them (`magpie search add <plugin>:<id> <key>`
on the command line, where the plugin's name or the id alone will do when it
names one API; an empty `magpie search` lists the plugins' APIs). An API
that signs in to the plugin's own provider (agy-cli's) is added by itself
when you sign in to that provider and no search API was ever set up; one you
remove stays removed. A list that has the withdrawn Antigravity plugin's
search gets agy-cli's in front of it, once, while you are signed in to
agy-cli. magpie keeps its keys (several, tried in turn, a refused one
resting), its order and its place in the request log, masks the query
as it does for every search API, and asks the plugin only while the
plugin is on and the Web search plugin is.

```js
export const MojeekSearch = async () => ({
  search: {
    mojeek: {                      // [a-z0-9-], at most 32; the API is `<plugin>:mojeek`
      name: "Mojeek",              // its name in the list
      keysURL: "https://www.mojeek.com/services/api/", // "Get a key" link, optional
      keyOptional: false,          // true: it answers with no key
      url: false,                  // true: the user gives its address (a SearXNG's)
      async execute({ query, count, key, url }, ctx) {
        const r = await fetch(`https://api.mojeek.com/search?fmt=json&q=${encodeURIComponent(query)}&t=${count}&api_key=${key}`, { signal: ctx.abort })
        if (!r.ok) throw Object.assign(new Error(await r.text()), { status: r.status }) // 401, 402, 403, 429 rest the key
        const j = await r.json()
        return j.response.results.map((x) => ({ title: x.title, url: x.url, text: x.desc }))
      },
    },
  },
})
```

`execute` returns `[{ title, url, text?, age? }]` (or `{ results: [...] }`);
magpie strips tags and cuts each page's text. A throw with a numeric
`status` (and `retryAfter`, its Retry-After) is the API refusing the key,
treated as a built-in's 401/402/403/429 is; any other throw is a failure
and the next search API is asked. It has the time a search API has
(a quarter of a search's limit); `ctx.abort` fires then.

A search API whose plugin has what it needs, such as keys typed on the
plugin's own page, says `key: false`. It is added with nothing typed:
Settings says *no key* in the field's place, and shows none for an address
unless `url` is true.
A key it was given before is still passed to `execute`, and listed in its row
to be removed.

A search API can use a sign-in instead of a key: `auth` names a provider
this plugin's `auth` hook signs in to (one with models, or an auth hook
with none). It is added with no key, and its row in Settings says whose
sign-in it uses and how many of that provider's accounts are on. A search
asks one account at a time: the accounts that are on (Providers' switches),
in the order the provider's model requests take them, one resting from a
search refusal last. For each,
`ctx.getAuth()` returns a copy of that one account's sign-in, renewed first
when it is due; the renewal counts within the search's time, and the plugin
never reads `plugin-auth.json`. A token the hook saves with
`client.auth.set({path: {id: "<provider>"}, body})` goes to that same
account. A throw with `status` 429 (or 401, 402, 403)
rests that account for search only, never for the provider's models, and
the next account is asked. Not signed in, or no account on, is said in the
row and in the request log, and the next search API is asked. A plugin with
several providers adds one search entry per provider.

```js
export const SeekCo = async () => ({
  auth: { provider: "seekco", methods: [/* … */], async loader(getAuth) { /* … */ } },
  search: {
    seek: {
      name: "SeekCo",
      auth: "seekco",              // the provider whose sign-in it uses; no key
      async execute({ query, count }, ctx) {
        const a = await ctx.getAuth() // { type: "oauth", access, refresh, expires, accountId, … }
        const r = await fetch(`https://api.seek.example/search?q=${encodeURIComponent(query)}&n=${count}`,
          { headers: { authorization: `Bearer ${a.access}` }, signal: ctx.abort })
        if (!r.ok) throw Object.assign(new Error(await r.text()), { status: r.status })
        return (await r.json()).results
      },
    },
  },
})
```

An `auth` naming a provider this plugin doesn't sign in to is ignored: the
entry is an ordinary keyed one, and its `ctx` has no `getAuth`.

#### Gateway middleware

A plugin can also be gateway middleware: `onRequest(body, ctx)` sees each
request an agent sends before it is routed, `onProvider(body, ctx)` the
body each provider it is tried on is sent (`ctx.provider` has its `id`,
`name`, `account`, `model` and `origin`, the `scheme://host[:port]` it is
sent to, absent for a plugin's provider or one whose protocols go to
different hosts; each try starts from what `onRequest` left), `onAccount(account, ctx)` each subscription account a try is
about to go to (`account.ref` is an anonymous id, stable per install and
per middleware; `{skip: true}` passes the account over for that request),
`onEvent(event, ctx)` each
event of a streamed reply and `onResponse(body, ctx)` a whole one, all in
the agent's own API. A hook returns the changed object, or nothing to
leave it; `onEvent` returns `null` to drop an event, and
`ctx.reject(status, message)` turns a request away. `ctx.caller` is
the agent the request came from, `{agent, name, via}`, through any magpies
that passed it on (as a plugin's `chat.headers` gets `input.caller`), so
`onRequest` can refuse an agent before any provider is asked; the async
request hooks get it too. Declare it with
`"magpie": { "middleware": "./mw.js" }` in `package.json`, or add a single
`*.middleware.js` file:

```js
// alias.middleware.js — magpie plugin add ./alias.middleware.js
export const events = ["message_start"]
export function onRequest(body, ctx) {
  ctx.state.asked = body.model
  if (body.model === "fast") body.model = "deepseek/deepseek-chat"
  return body
}
export function onEvent(ev, ctx) {
  ev.message.model = ctx.state.asked // the agent sees the name it asked for
  return ev
}
```

Middleware runs inside the gateway in [moejs](https://github.com/MoeForge/moejs),
a JavaScript engine written in Go (about a microsecond a streamed event),
not on Bun: no timers, `fetch` or Node APIs, and imports only of files
beside it. A hook that throws or takes too long (15 s a request, 1 s an
event) leaves what it was given as it was. Settings → Plugins shows each
middleware's calls, time and failures. The [plugin guide](https://usemagpie.ai/docs/plugins#middleware)
has the rest.

Middleware runs through the built-in plugin `middleware` (Gateway
middleware in Plugins › Built-in), which stays on while one is on. Turned
off, no middleware runs and agents' requests go as they came. Privacy
masking is the built-in plugin `redact` (Privacy masking), on while
Settings → Privacy & Security asks for any masking; if masking is asked for and it
isn't serving, a request gets a 503 and nothing is sent.

`ctx.options` is the middleware's entry's `options` in `plugins.json`: set
them with its **Options** button in Plugins › Installed, or

```sh
magpie plugin options model-map '{"mapping": {"fast": "deepseek/deepseek-chat"}}'
magpie plugin options model-map off   # clears them
```

The name can be a package's short name (`model-map` for
`@magpie-community/middleware-model-map`). A package's
`"magpie": { "options": {…} }` is the example the editor starts from.
A key that a provider plugin declares as a switch for its provider (the
editor's Plugin options, such as Cursor's `wire_trace`) goes where the
plugin reads it, beside the switches the editor saves: `magpie plugin
options cursor '{"wire_trace": true}'` turns it on, and `off` puts every
switch back to the plugin's default.

Ready-made middleware, under Plugins › Discover › Gateway middleware
(`@magpie-community/middleware-<name>`), mostly New API's channel settings
with the same JSON: `param-override` (`param_override`), `model-map`
(`model_mapping`), `system-prompt`, `word-guard` (sensitive words) and
`think-tags` (strip `<think>…</think>`, or `thinking_to_content`), and
`antigravity-cloak`, which keeps words Antigravity turns a system prompt
away for out of what it sends Antigravity alone (magpie itself already
rewords the lines it knows of: Codex's, Claude Code's, Hermes' earlier
persona, omp's; `magpie provider set antigravity prompt=as-written` turns
that off). A
middleware's entry in the community `registry.json` has
`"kind": "middleware"` and no `providers`.

#### Agent plugins

A plugin can add an agent magpie has no setup of its own for. Its
`package.json` names the module (`"magpie": { "agent": "./agent.js" }`), or
it is a single `*.agent.js` file:

```js
export const agent = {
  id: "aider", name: "Aider", bin: "aider",
  config: "~/.aider.conf.yml",   // json, yaml, toml or env
  model: "model",                // the key of the model
  prefix: "openai/",             // written before magpie's model id
  ua: ["aider", "litellm"],
}
export function connect({ gateway, model, models, decisionModels }) {
  return { "openai-api-base": gateway.v1, "openai-api-key": gateway.key }
}
```

It is then on the Agents page like magpie's own: picking one of magpie's
models writes the model and what `connect` returns, and its own model or
Disconnect puts every key back as it was. It runs in moejs like middleware.
`connect` gets `gateway` (`url`, `v1`, `key`), `model` and `models` (each
`id`, `name`, `context`, `output`, `images`, `efforts`), and `agent`
(`id`, `config`). Each model also has what `/v1/models` says of it, by the
same names: `native_endpoints`, the gateway paths a request for it goes on
untranslated, and `pricing`, USD a token as decimal strings, so an agent
can ask a model on the API that passes straight through and show what a
call costs. Each is left out when it isn't known (a routing group has no
`native_endpoints`, an unpriced model no `pricing`), never empty or 0:

```json
{ "id": "deepseek/pro", "name": "pro · DeepSeek", "context": 0, "output": 0, "images": false, "efforts": [],
  "native_endpoints": ["/v1/chat/completions"],
  "pricing": { "prompt": "0.0000003", "completion": "0.0000012", "input_cache_read": "0.00000003" } }
```

`connect` also gets `decisionModels`: magpie's decision models (Jev, Clef,
a vendor's or a plugin's model marked `decides`, as the routing groups'
pickers offer them), and the routing groups made of them. They are kept
out of `models`, which an agent offers for a conversation, and out of
`/v1/models`. Each has `id`, `name`, `provider` (a group has `group: true`
instead) and `endpoints`, the gateway paths it is asked on: `/v1/systemone`,
and `/v1/decisions`, which the gateway translates to System One for it.
It is `[]` when there are none:

```json
{ "id": "openrouter/~typesafe/jev-latest", "name": "Jev · OpenRouter", "provider": "openrouter",
  "endpoints": ["/v1/systemone", "/v1/decisions"] }
```

An agent that takes the gateway only from how it is started, not from a
file, says so in `launch`: `{ env: { GEMINI_API_KEY: "{key}",
GOOGLE_GEMINI_BASE_URL: "{url}" }, model: "--model" }`. While its model is
one of magpie's, magpie puts a function named after its `bin` in the
user's shells (zsh, bash, fish, PowerShell) that runs `magpie <id> run`,
which starts the agent with those variables and the model flag; its own
model takes the function out. A value is `{key}`, `{url}` or `{v1}`, a
path after the address at most, so nothing else a plugin says reaches a
shell profile. Beside `launch`:

- `merge`: key paths of a json config whose object `connect` returns
  magpie's members of, written beside the user's own and taken out alone
  (`["customModelsConfig.customModels"]`);
- `launch.args`: flags put before the user's arguments, each `{config}`,
  the config's path (`{ "--settings": "{config}" }`); `launch.plain`:
  arguments that start the agent as it is, never on the gateway
  (`["remote-control"]`);
- `base`: for a config handed over by `launch.args`, so magpie's own
  file, the agent's own settings file: `connect` and `own` get it as
  `base`, the user's own model is written there, and stepping out takes
  the config away whole;
- `own({ config, base, model })`: the user's own models for the picker, each
  `{ value, model, direct }`, `direct` naming the vendor it goes to;
- `effort: true`, the Effort field; `wsl: true`, the agent in WSL
  distros too; `aliases`, other names `magpie <name>` takes.

An id magpie's own agents use is refused, except a built-in's that moves
onto a community plugin: with `@magpie-community/agent-agy` installed and
on, `agy` is the plugin's, and what the built-in had wired is handed over
as the plugin's, so nothing changes for the user; with it off or removed,
agy is connected no more and the built-in is back. In the market an agent's entry has
`"kind": "agent"` (`@magpie-community/agent-<name>`). An agent that needs a
runtime (a timer, a file watched) keeps its agent file in moejs and adds a
Bun module as the package's `main`; a package that declares `magpie.agent`
is an agent in the market and on GitHub's list either way, and its
Installed row wears Provider only when that module serves a provider
(plugins#737). The full reference is on the site's Plugins page, under
Agent plugins.

### What a model costs

A call is counted at its **effective price**: what you set for that provider
and model if you did, otherwise what the provider's own catalogue lists, and
otherwise what models.dev lists for the model's maker. A provider you added by
its address, with no catalogue named, has for its own the one models.dev
lists at that address (its `api`), when exactly one does and it isn't a
plan's: a provider at `https://developer.amd.com.cn/radeon/api/v1` is priced
from models.dev's `amd`, whatever you called it. Out of the box that
last one is the whole story, and it is the wrong number for any provider that
does not charge list price — a relay reselling at a discount or a multiplier
is counted at whatever the model's maker charges. Say what a provider
actually charges, and the usage ledger and the session totals use that:

```sh
magpie model price relay-a/gpt-5.5                        # what it is counted at, and where that came from
magpie model price relay-a/gpt-5.5 0.12,0.60,0.01,0.15   # input,output,cache read,cache write
magpie model price relay-a/gpt-5.5 --reset                # take your price off this model
magpie model prices                                       # every model you priced
```

The four numbers are USD per million tokens. All four are asked for, because
a price missing one would understate the rest of every call; `0` is a model
served at no cost, which is a price, not the absence of one. Decimals take a
point or, in the app's boxes, a comma (`0,25`).

A call to a model no price is known for is counted at the price of the model
the reply said answered, at the same provider, when that one has a price: a
relay that sells `kimi-k3` as `moonshot-kimi-k3` answers as `kimi-k3`, so its
calls are counted at `relay-a/kimi-k3`'s price. A model with a price of its
own, `0` included, keeps it when the reply's name is that model however
spelled, the vendor's own alias, or a relay's rename. A call the vendor
genuinely answered with another model — the `swapped` mark `magpie usage
--csv` and the Requests page show — is counted at the model that answered,
which is the one the vendor billed for; a price you set for the model you
asked for, `0` included, still says what that model costs you, and when the
model that answered has no price the asked-for one's is kept.

`magpie model price provider/model` says where a price came from, and for a
model with none, the two commands that give it one.

A call with no price at all is left out of a total's cost, never counted as
free: the Usage page's sum says how many calls it couldn't price beside it
("≈$1.20+", then "3 calls unpriced"; Sessions, which prices by model, says how
many models), and `magpie usage` and the terminal app's Usage page say the
same after their totals. magpie doesn't guess a variant's price from a
similar name (`-auto`, `-max`, `-fast` can each cost differently); give it
one with `magpie model price`, or in the provider's editor under the model.

A **Kimi Code** membership's models are counted at the Kimi API model each
one is, not at the $0 models.dev lists them at for the plan: `k3` and
`k3-256k` at `kimi-k3`, `k3.1-pro` at `kimi-k3.1-pro`, `k3.1-pro-highspeed`
at `kimi-k3.1-pro-highspeed`, `kimi-for-coding-highspeed` at
`kimi-k2.7-code-highspeed`. `kimi-for-coding` is K2.8 Preview, which the API
doesn't sell, so it has no price until you give it one
(`magpie model price kimi-code/kimi-for-coding …`).

A **fifth number** is a 1-hour cache write's price. Anthropic bills a cache
write kept for 5 minutes at 1.25× input and one kept for an hour at 2× input,
and its usage says which were which (`cache_creation.ephemeral_5m_input_tokens`
/ `ephemeral_1h_input_tokens`, from the API and from Claude Code's
transcripts). The fourth number is the 5-minute price; the fifth, when not
given, is 2× input for a Claude model — Anthropic's rule. Copilot bills a
cache write at one price however long it is kept (its `copilot_usage` counts a
1-hour write as the `cache_write` a 5-minute one is), so a model on Copilot has
no 1-hour price unless you give one, Claude's too. Any other model has
no 1-hour price unless you give one: a 1-hour write it reports is counted at
the 5-minute price, and neither `magpie model price` nor the app's boxes show
a 1-hour price for it. A call recorded
before magpie kept the split counts all its writes at the 5-minute price, as
it did.

A **long-context price** is what the whole request costs once its prompt is
over a size, as OpenAI bills gpt-6-astra, gpt-6.1-sol and gpt-6-luna over
272K input (2× input and cache, 1.5× output):

```sh
magpie model price openai/gpt-6-astra 10,50,1,12.5 --tier 272k 20,75,2,25
```

The size counts the prompt the way OpenAI does: uncached input + cache reads
+ cache writes, and the tier applies when that is **over** the size (272,000
is not, 272,001 is). Then every part of the call — input, output, cache — is
at the tier's price, not only the tokens past the size. `--tier` may be given
again for another size. The built-in prices carry a tier only where
models.dev lists one (`cost.tiers` of type `context`), as it does for those
three. Session and day totals sum many calls, so they are counted at the base
price; the ledger and each request are counted at the tier they reached. In
the app, a model's price row has a quiet **Long-context price** row under it,
shown with the list's tier greyed in, or behind a link where there is none.

The order a price is looked for in is: **the price for this model → the price
for `<provider id>/*`, which covers every model of that provider → what the
provider's own catalogue lists → what models.dev lists for the maker →
what models.dev lists for the maker of the model you said it is the same
as.** The last is for a provider's own id that no list prices, as
WorkBuddy's `kimi-k3-1` or a plugin's `qfmodel` (#2344): set **Same as**
on the model in the provider's model editor (`"modelSameAs":
{"workbuddy/kimi-k3-1": "kimi-k3"}` in settings.json) and its calls are
costed at Kimi K3's list price, at the provider's price rate, never at
another provider's tariff. A model with no Same as is never matched to
another by its name. `magpie model price <provider/model>` says when a
price came from it.
`--reset` removes the first, and says so when a `<provider id>/*` price is
still in force; reset that one by name to take it away too.

A price is **one provider's tariff for one model**, not the model's own: the
same model through two providers is two prices, and each keeps its own.
Nothing an agent can see changes. The model list, the agents' own settings
and the pickers that choose a model for a background task — an image, a web
search, a description — all still work from the catalogue; only the cost
reports read the effective price.

Two things worth knowing. The ledger and the session totals re-price when they
are read, so adding or changing a price restates earlier figures: they are
estimates at the effective price, not settled charges. And a price is per
provider and model. Records now identify upstream API keys, but a provider
charging different tariffs per key still cannot be costed exactly from a
single provider-wide price.

### Counting two ids as one model

A vendor can name one model two ways, as `deepseek-v4.1-flash` and
`deepseek-flash`, and Usage, Sessions and `magpie usage` then show it as two
rows. Say they are one, and every place that counts usage by model counts
them under the name you gave:

```sh
magpie model alias deepseek-v4.1-flash deepseek-flash   # count it as deepseek-flash
magpie model alias deepseek-v4.1-flash                  # what it is counted as
magpie model alias deepseek-v4.1-flash --reset          # under its own id again
magpie model aliases                                    # every alias you set
```

It is kept in settings.json as `"usageAliases": {"deepseek-v4.1-flash":
"deepseek-flash"}`, and nothing changes until you write one. Both sides are
model ids with no provider, matched the way routing groups match them: a
vendor's `prefix/`, case, `_` against `-` and a snapshot date make no
difference, and the alias holds at every provider. An alias of an alias is
followed to its end; one that maps a model to itself or loops back to it is
refused.

An alias is how usage is **shown**, nothing more. Requests still ask for the
id the agent picked, the model lists written into agents and the gateway's
`/v1/models` are unchanged, and routing groups and Same as are separate.
Each call is still **priced by the id it was made under** and only then
counted under the alias: the alias's own price is never put on the other
id's calls, and a merged row is priced only when every id in it is. The
Usage page's Requests list and its model filter still show each request's
own id.

### What a model takes

A provider that serves a model models.dev does not list, or lists at the
wrong size, has a window and a reply limit magpie cannot know. Say what they
are:

```sh
magpie model context relay-a/gpt-5.5 262144    # the window a request may hold, or 1m
magpie model output  relay-a/gpt-5.5 131072    # the most a reply may hold, or 128k
magpie model context "relay-a/*" 200000        # every model of that provider
magpie model output  relay-a/gpt-5.5 --reset   # take your limit off this model
```

The `*` is quoted because zsh treats a name it cannot expand as a command
that failed, rather than passing the name on as bash does.

Both are looked for in this order: **this model → this provider's `*` → the
provider's own list → models.dev.** `--reset` removes only the value this
model has of its own.

A provider you keep unlisted, or switch off, takes them like any other: the
numbers are kept, and are what its models take once it is serving again.

A window is a number agents are shown **and a routing input**: at 95% of the
window a request held on a routing-group member moves to one that takes more,
so overstating a window makes that move happen too late. A reply limit is
advertised in `/models` and is what a group advertises the smallest of. The
gateway doesn't lower a limit an agent sends by it. A request that names none
and goes to Anthropic's Messages API, which needs one (Codex's Responses turns,
a Chat client's), is sent it as `max_tokens`, within the window as agents are
told it. Only a model whose limit nobody knows goes at 16384. A reply that
runs into it ends with `stop_reason: max_tokens`, which a Responses client
reads as `incomplete_details.reason: "max_output_tokens"` (#1792).

Saving a window or a reply limit writes that number into the model lists magpie
keeps in the agents' own files — Pi's `contextWindow` and `maxTokens`, OpenCode's
`limit`, and Crush's, droid's, Cline's, Qoder's and Zcode's — which an agent reads
at start-up. A session already running therefore keeps the window it began with,
while the gateway's own `/models` and every request from then on are right at
once.

#### Context window and compaction in a routing group

A routing group's **Context** is the window its client is told for the
group. Its members' windows still decide whether each member can take a
request. For a group, those values are resolved in this order:

1. The group's `context=`, when it is set: a size such as `200k`, or
   `smallest`, the smallest known member window, worked out again as
   members change.
2. With no `context=`, the group is told its largest known member window.
3. A member's effective window is its own `magpie model context`,
   then its provider's `"*"` window, then the provider's list, then
   models.dev.
4. A window set for one agent with `magpie model window` is applied last
   and wins for that agent, including for a `group/<id>` entry.

For example, this tells clients that `group/work` holds 200K tokens:

```sh
magpie group set work context=200k
```

The group window changes the advertised entry, not what an upstream model
can take. A request that no longer fits the member routing would choose is
still moved to another member that can hold it when one is available. A
group set to its largest member can therefore use a long member for a long
conversation, while `context=smallest` asks the client to stay within every
member's window.

**Compact at** is separate. `compact=` tells Codex and Claude Code where
they compact on the group. It comes before the smallest Compact at set on
its members or their providers, and either of those comes before Long
conversations. It does not change the group's advertised Context and is
not an OpenCode compaction setting.

OpenCode uses the effective group window from its magpie provider entry.
For a group set to `context=200k`, OpenCode receives
`limit.context: 200000` and applies its own automatic-compaction policy to
that window.

Choose `group/work` in the OpenCode row for a file magpie writes, or in
the OpenCode configuration or plugin that selects its model. OpenCode
reads a changed limit when it next starts. A lower Context is the
supported way to make OpenCode compact earlier for a cost budget.

#### All of a model at once: `magpie model spec`

`magpie model spec` sets a model's window, reply limit, vision and reasoning
levels in one command, and says where each value magpie goes by came from:

```sh
magpie model spec kenari/glm-5:free                          # what it has, and whether each is yours
magpie model spec kenari/glm-5:free --context 128k --output 16k --vision on --reasoning low-high
magpie model spec kenari/glm-5:free --reasoning low,medium,high   # a list instead of a range
magpie model spec kenari/glm-5:free --reasoning off          # send it no reasoning field
magpie model spec kenari/glm-5:free --reasoning-override none,low,high,max # set its verified supported levels
magpie model spec kenari/glm-5:free --reasoning-override auto # use the catalog's supported levels again
magpie model spec kenari/glm-5:free --vision auto            # take one value of yours off
magpie model spec "kenari/*" --context 200000 --output 32k   # every model of the provider without its own
magpie model spec kenari/glm-5:free --reset                  # take every value of yours off
magpie model specs                                           # the models you gave a spec
```

It writes the same stores `magpie model context`, `output`, `images` and
`efforts` do — the window in providers.json, the rest in settings.json
(`modelOutputs`, `modelImages`, `modelEfforts`, `modelReasonless`) — so the
order above holds for each part, and a catalog refresh keeps them. A model
nothing knew the levels of can be given them (`--reasoning low-high`), and
a request to it is sent at the nearest of those. One that has its own can
only be narrowed to some of them, which narrows what agents are offered:
the vendor is still asked at any level it has, as with
`magpie model efforts`. A bad number, an
unknown flag, a level that isn't one, or a range that runs backwards is
refused, and nothing of the command is written.

`--reasoning-override` sets the complete list of supported levels for that
provider and model in `modelEffortOverrides`. Use the levels verified for that
upstream. Request routing and agent model exports use the override, and any
existing reasoning selection still narrows the levels offered. `none` is a
level that explicitly asks for thinking off. The override survives catalog
refreshes and restarts. Clear it with `--reasoning-override auto`.

Codex's Persistent can be one of the levels, on a provider you added by its
key that asks the model on the Responses API, whatever the model is called:
`--reasoning-override low-persistent`. Codex offers it on that model and it is
sent as Codex sends it, not lowered to `max`; other agents aren't offered it.
On a model asked on another API it is refused, and one given before the API
was changed is left out until it is Responses again. If the vendor turns it
away, the request goes again at the strongest level the vendor names.

In the app the same override is in a model's settings, under "Not in its
list": the levels ticked replace the list's, and none ticked is the list's
again. Persistent is among them where the provider has a Responses URL, greyed
while the model is asked on another API. Beside it, "Serves Fast" (`modelFastOffered`) says a model on a
provider you added by its address serves Codex's Fast though its list
offers no service tier: Codex is offered Fast on it and the `priority` an
agent asks for is sent. It never makes Fast the default. If the upstream
turns the tier away, the request goes again once at the usual speed and the
same effort, and Usage says "not sent fast". Restore default
takes both off.

What you set wins everywhere magpie reads a model: the app's badges and
level chips, the gateway's `/v1/models` (`context_window`,
`max_output_tokens`, `reasoning_levels`), the `max_tokens` a request is sent
with, whether images reach it or are described
first, which model magpie picks to describe images, and the model lists
magpie writes into the agents.

### The name a vendor knows a model by

A relay often serves a model under an id of its own — a prefix it namespaces
with, a dated name, a `-latest` that is not what models.dev calls it. Say
which name to ask for:

```sh
magpie model wire relay-b/model-2                           # what the vendor is asked for
magpie model wire relay-b/model-2 vendor-c/model-2-preview  # ask for it by this
magpie model wire 'relay-b/*' 'vendor-c/*'                  # every model, * being the model
magpie model wire relay-b/model-2 --reset                   # ask for it by its own name again
magpie model wires                                          # every name your vendors are asked for models by
```

Quote the arguments with a `*` in them: zsh reads a bare `*` as a glob and
answers `no matches found`. In the name, `*` stands for the model itself, so
`'relay-b/*' 'vendor-c/*'` sends `vendor-c/model-3` for `model-3` and
`vendor-c/model-2` for `model-2` — one name for a relay that namespaces its
models, each still asked for by its own. A name with no `*` in it sends every
model of that key under that one name, which is the right answer only for a
relay that does serve them all alike. The model's own key wins over the
provider's, and `--reset` takes away only the one it is given, so resetting
`relay-b/model-2` while `'relay-b/*'` is set leaves the provider's name in
force — the CLI says which of the two is in force after every change, naming
the models a name for the whole provider leaves to their own, and
`--reset` over a name that was never given says so rather than ticking a
removal that took nothing away.

Only the request that goes out carries that name, in the model field of a
chat, Responses or Anthropic Messages request and of an Anthropic token
count; image requests are left with the name magpie knows the model by.
Gemini CLI and Antigravity sign-ins go on Code Assist, and there the model
an effort picks is a variant of the model magpie knows — `gemini-3.7-flash`
at `high` is sent as `gemini-3.7-flash-high` — so a `*` in the name is that
variant: `'antigravity/*' 'vendor-c/*'` asks for `vendor-c/gemini-3.7-flash-high`
and `vendor-c/gemini-3.7-flash-low` each by its own, as it does everywhere
else. A name with no `*` in it, or one given for `antigravity/gemini-3.7-flash`
itself, is that one name at every level.

Everything else keeps the name magpie knows the model by: the catalog agents
pick from, the routing groups' membership, `GET /models`, and what a call is
recorded and priced as. What the vendor's own reply said answered is kept
beside that, in the ledger's `served_model`, which is what it is for, and it
is compared with the name the vendor was asked for — so a model answered
under the relay's own id is not read as a swap. That is against the names
in force when the ledger is read, since a record keeps what the vendor
answered and not the name the request went out under: naming a model after
the call re-judges that call, which is then left reading as a swap. What a
provider *supports* — whether it takes a temperature, which reasoning levels
fit — is still asked about the model magpie knows, so a rename upstream does
not change how magpie behaves towards the model.

An upstream name is **one provider's**, not the model's: another provider
serving the same id is asked for it under its own name, or this one. The
model it is given for has to be one that provider serves — `<provider>/*`
is the way to say one for every model — because a name for a model magpie
would never ask the provider for is not a name of its own: the model is
asked for by the name magpie knows it by, and nothing anywhere would say the
name given for it is not the one in force. A relay that serves a model under
an id of its own *and* lists it does get the name; what is refused is a
model the provider's list does not have at all. The model test uses the name
too, so a relay that only knows its own ids does not report a working model
as broken. An image model is the exception that follows the rule above: it is
tested by the name magpie knows it by, on the images API and on the chat it
falls back to, because that is how a drawing is asked for.

### The API a model is asked on

A relay whose one key serves some models on chat completions and others on
Responses, Anthropic's messages or Gemini's generateContent can be told which
API each model is asked on. It is the provider editor's **API this model is
asked on**, under Model settings, and `magpie model api` sets the same
setting from the terminal, so a script can set many models:

```sh
magpie model api relay/gpt-5.5                                  # what it is asked on, and what the provider has
magpie model api relay/gpt-5.5 responses                        # chat, responses, anthropic, gemini or auto
magpie model api relay/claude-opus-5-5 relay/claude-sonnet-5 anthropic   # several at once
magpie model api relay/gpt-5.5 --reset                          # auto again: the vendor's list and every URL
magpie model apis                                               # the models you set an API for
magpie model apis relay                                         # each of relay's models and its API
magpie model tier relay/gpt-5.5 ultrafast                      # fast, ultrafast or usual: the speed every request for it is sent at
```

It is saved as the editor's Save saves it (`provider.SetModelPrefs`, into
`modelAPIs` in settings.json), so a running gateway asks the model on that
API from its next request, and the model lists magpie writes into the agents
are brought up to date. The provider needs a URL for the API (More endpoints
in its editor) and at least two of the four for there to be a choice; Vertex
AI's model ids say their own. An API that isn't one, an API the provider has
no URL for, a model the provider doesn't list, or a flag in place of a model
is refused, and when several models are named all are checked first, so a
refused command writes nothing. A setting kept for a model the vendor no
longer lists can still be taken off with `--reset`.

A key's provider with a System One URL beside a conversation URL can set a
model to `decide` (System One in the editor): the model becomes one of its
decision models. It is asked on the System One URL by its own name, offered
to routing groups as a decision model, and kept out of the conversation
models, and a conversation turn for it is refused. This is how a relay that
serves its decision model under a name of its own, such as an Ark endpoint
id, is used for System One. Auto gives it back to the conversation models. A
provider with no System One URL, one with only that URL, and a signed-in
account refuse it.

```sh
magpie model api ark/ep-decide decide   # asked on System One
```

### Routing groups

A routing group is several models, from one provider or many, that an agent
picks as one: `group/<id>`. The gateway routes each request over every
member's keys and accounts together. A model two of your providers serve
under the same name becomes a group on its own; the Routing view in the app
and `magpie group` make any other:

```sh
magpie groups                           # yours, then those magpie found
magpie group add "Opus anywhere" models=claude/claude-opus-5-5,copilot/claude-opus-5.5 routing=order stays=session
magpie group opus-anywhere              # one group, its models in order
magpie group set opus-anywhere models+=openrouter/anthropic/claude-opus-5.5 routing=usage
magpie group set opus-anywhere first-token=120  # allow up to two minutes to start streaming
magpie group set opus-anywhere models-=copilot/claude-opus-5.5
magpie group set opus-anywhere routing=weight weight=claude/claude-opus-5-5=3,copilot/claude-opus-5.5=1
magpie group add "Autopilot" routing=dynamic goal=balanced floor=workhorse exclude='ollama/*'
magpie group copy opus-anywhere "Opus test"  # the same models, routing and rules, to change on its own
magpie group rm opus-anywhere           # refused while a setting names it; one magpie found is hidden, magpie group restore <id> brings it back
magpie claude group/opus-anywhere       # use it
```

For streamed replies, `first-token` (also `firstToken`) sets how long the
gateway waits for a member's first text, reasoning or tool call before
trying the next member. Give whole seconds (`120` or `120s`), `wait` for
no group timeout, or `default` (also `0` or empty) to follow the setting
for all groups. A provider's own first-token timeout takes priority.
The wait still fits within the time left for the group to try its members.

A group can be shared as text or at a link (Share… in its menu, `magpie
group share <id>`). To manage a link's share from another of your computers
too, a server with only the terminal among them, carry its management token
over:

```sh
magpie group token opus-anywhere --out share.token   # a file only you can read; without --out it is printed
magpie group import - --to opus-anywhere < share.token  # there: manage it with a group of yours
magpie group import - --add < share.token               # or with one added from the share
magpie group share opus-anywhere                     # then share a new version, or --stop it
magpie group share opus-anywhere --auto on           # take the other computers' versions by itself
```

In the app: the share sheet's Advanced → Copy management token, pasted into
Import on the other computer. Anyone who has the token can change or take
down the share, so it is read from stdin or asked for, never taken as an
argument. When the other computer has shared a newer version since,
sharing says so and changes nothing: review it, or put yours over it with
Replace with mine (`--replace`).

`routing=` is `smart` (the default: of the subscriptions with quota to
spare, the one whose allowance renews soonest first), `order` (the first
model until it can't answer, then the next), `rotate` (each turn to the next
member), `usage` (least used first) or `pace` (weekly pace: the account with
the most of its week left per hour until it renews first, so less of a week
is lost at its reset) or `weight` (each model takes its share of the
requests by its weight, smoothly interleaved: `weight=claude/claude-opus-5-5=3`
gives it three requests for every one a model left at weight 1 takes, and
`=0.5` one for every two; a weight is 0.1 to 1000 with one decimal at most,
`weight=` alone clears them all, and a group in the
group counts as one member, `weight=group/fast=2`). `fast` (speed first; also `fastest`, `speed`) sends each request to
the member that answered fastest lately, by the time to its first token
and how fast it wrote: compare the same model on several API channels and
the quickest goes first. `magpie provider set <id> routing=fast` does the
same for one provider's keys. A key has no allowance to weigh, so it goes by its
order or by what magpie sent it lately — except a sub2api key its owner gave
a 5-hour, day or 7-day limit: with the provider's Balance URL set to the
relay's `/v1/usage`, its card shows those windows and routing weighs it by
them as it does a subscription, resting it till the window renews once the
relay says `api key 7天限额已用完` — or till its windows are next read short
of full, its limit raised or its usage reset. A key bought as a plan — Kimi Code, GLM Coding Plan
or Z.ai, MiniMax Coding Plan, OpenCode Go, Command Code, Ollama Cloud, Synthetic — is weighed by its
plan's windows the same way. With one key or account, the Routing page still
shows what it has left. `stays=` is how long a conversation
stays with the key or account that answered it: `auto` (the default, while
the vendor's cache of it is worth keeping), `session`, `turn`, `off` or
`strict` (never moved to another key or account, even past its usage cap:
its errors go to the agent).
`models=` replaces the whole list, in order; a bare model id works when only
one provider serves it.

`context=` sets the window the group advertises and `compact=` sets where
Codex and Claude Code compact on it. [Context window and compaction in a
routing group](#context-window-and-compaction-in-a-routing-group) gives
the precedence, mixed-window behavior and the OpenCode effect.

`listed=no` (the group editor's **Model lists: The group alone**) keeps the
models a group names, and those its patterns match, out of `magpie models`,
`/v1/models` and every agent's list, so a client offers the group alone.
A signed-in subscription's models leave the lists too. Codex alone keeps its
ChatGPT sign-in's own models, which its app reaches on that sign-in.
The group stands in for them only where it is given: a gateway key that
may use none of the groups listing a model alone (a Remote magpie's key
held to `codex/*`) is listed that model, when it may use it, and the
Gateway page's key picker offers each one.
They are still served: the group routes over them, and a request naming one
as `provider/model` is answered. A group in it keeps its own setting, and a
group switched off keeps nothing out. `listed=yes` lists them again. To keep
a whole provider for groups, set its **In agents' lists** (under its models)
to **Only through routing groups** instead.

**In agents' lists** has a third choice, **Hide those in a routing group**
(`magpie provider listed <id> ungrouped`; `u` on the provider in the TUI):
the provider's models in a routing group are listed only as that group, and
the rest stay listed by themselves. So with A and B on two providers, each
listed as the group magpie found of it (`auto/A`, `auto/B`), and C on one,
an agent's list has `auto/A`, `auto/B` and `one/C`; C leaves the list once
it is put in a group, and is back once it is taken out. A model leaves a
list only for a group in that same list: one whose only group is switched
off, or hidden from that agent, stays, and so does a member of a manual
group that isn't the one it uses. A gateway key that may use none of its
groups is listed the model itself. Only lists change: a request naming the
model as `provider/model` is answered as before.

A group can also be of decision models alone (Jev and the like: TypeSafe's,
Bailian's `decision-model`, a plugin's marked models) — never mixed
with models that hold a conversation. It is not offered to agents; it is asked
at `POST /v1/systemone` with `"model":"group/<id>"` (or its id or name), and a
chat group can take it as its classifier. Each of its models' keys and
accounts is asked in the group's routing order: one that fails as a chat
request would fail over (a 429, a 5xx, an unreachable host, an exhausted
key) rests and the next is asked, and the Routing page's Requests list shows
every try. It takes no patterns, rules, classifier, effort or fast mode.

```sh
magpie group add Jevs models=typesafe/jev-latest,bailian-token-plan/decision-model routing=order
curl -s localhost:3425/v1/systemone -H 'Authorization: Bearer magpie' \
  -d '{"model":"group/jevs","state":{"message":"fix the login bug"},"questions":{"intent":{"type":"choice","choices":["bug","feature"]}}}'
```

The Routing page's Requests list defaults to the time-ordered By request view.
Choose By session to group calls by the agent's session ID; the page remembers
your choice across reloads. Once there is a gateway key, By key groups them by
the key each came with (its name now, its agents beside it); a call with no key,
from this computer or kept from before routes named their key, is under No
gateway key.
Codex title helpers with an explicit parent or fork source join their originating
chat, retaining their title badge and contributing to its cost. Titles without
ancestry and ordinary forked chats stay separate.
Codex chat names come from its local name index and follow renames. Other
agents' sessions (Claude Code and the rest the Sessions page reads) take the
name the Sessions page shows for them, read from their own files on this
computer. Unknown or remote-only names fall back to the ID; the full ID
remains in the heading tooltip.
Expand a session to see each request. Each request and session shows its estimated cost at the effective model
prices, including cache reads and writes. Session totals cover the listed
requests only (the live trace or the selected day's retained history), and a
`+` marks a partial estimate. Calls without a session ID are listed separately;
old history without token tiers, or a model without a known price, shows `—`.

Opening the Providers page automatically checks Alma, CC Switch, Claude Code
and Codex for local provider configurations that can be imported. With no
providers yet, a hint shows how many were found and which apps they came from;
otherwise a small **Import local configurations** link sits beside **Add
provider**. Both open the existing picker with only the offered configurations
selected; nothing is added until you confirm the selection. **Ignore** remembers
the offered configurations on this device across window restarts; new or changed
configurations can be offered again. **Add provider → Import…** still includes ignored configurations.
Discovery runs in the background, at most once a minute when opening or
refreshing the page, and refreshes after an import. Configurations already in
magpie, entries that cannot be imported, providers turned off in their source
app, and ID collisions that cannot join as another key are excluded from the
hint. The latter two remain available through manual import. Counts refer to
configurations in source apps, which may include the same provider
in more than one app. Only app names and opaque configuration fingerprints
reach the automatic hint; ignored fingerprints are kept in local browser storage.

The app's Import from other apps dialog can copy providers from Claude Code's
`settings.json` (`CLAUDE_CONFIG_DIR` when set) and Codex's `config.toml`
(`CODEX_HOME` when set) into magpie. Codex imports custom
`[model_providers.*]` entries with an inline `experimental_bearer_token`,
including fixed headers for custom providers in
`[model_providers.*.http_headers]` and models from
`[profiles.*]` or `model_catalog_json`. Review the entries before importing;
subsequent changes to agent settings are not automatically copied to magpie.
Entries that point back to magpie or only name an `env_key` are skipped.

The same dialog reads OpenCode's own sign-ins, `auth.json` in
`$XDG_DATA_HOME/opencode` (`~/.local/share/opencode` when unset, on Windows
too), where `opencode auth login` keeps them. An API key comes in on the
magpie preset at the same address: OpenCode Go's key on OpenCode Go, Zen's
(`opencode`) on OpenCode Zen, and a vendor's (OpenAI, Anthropic, DeepSeek,
OpenRouter and others) on its own. OpenCode keeps no address beside a key,
so one of a provider magpie has no preset for is listed and skipped. Sign-ins
(Claude Pro/Max, Copilot, an enterprise server's token) are listed and
skipped; add the subscription in magpie instead. OpenCode is read only when
you open the dialog: the Providers page's automatic check leaves it out, as
the file holds every sign-in OpenCode has. magpie never writes to it.

### How magpie picks an account

When a subscription has several accounts on (Claude Code's or Codex's
saved accounts, say), or a routing group has several members, the gateway
orders them for each request in these steps. The Routing page shows the
result for every request: who went first, and why.

1. **Who can answer.** The account the agent is signed in to, unless it
   is paused, and the other accounts that are ticked. An account set not
   to serve the model, or held at its usage cap, is never tried (a model
   the plan serves free is not held by the cap). An account whose plan doesn't list the model (a Free one behind a
   Plus) is tried only when no other lists it. A Claude account that has to
   be signed in again stays in the list, but is passed over when its turn
   comes, without resting.
2. **The routing.** What is left is put in order by the routing the
   subscription or group uses (below).
3. **Rate limited ones last**, only with *Sink* on: an account a 429 rate
   limited while it still had quota goes behind every one not rate limited
   since.
4. **The provider's fallback models** come after its own accounts.
5. **Resting ones last.** An account resting after a failure goes to the
   back, behind every fallback. It is never dropped: when it is the only
   one, it is tried anyway.
6. **The conversation's account first.** Once an account has answered a
   conversation, it is moved to the front for the conversation's next
   requests, as *Stays* says. In auto mode that is within a turn, and
   across turns while the last request read from the vendor's cache and
   wrote to it at least 1,024 tokens between them, and it answered in the
   last 5 minutes. A first turn reads nothing and writes the whole prompt,
    so the second stays to read it; a vendor that keeps a prompt cached
    without reporting it (OpenAI's automatic prefix cache, Gemini) is taken
    to have written what it was sent. A change of yours counts at the
   conversation's next turn, cached or not: another routing, the accounts
   in another order, or a group's member put ahead of the one it is on.
   This never brings back an account that is resting, nor one that has used 98%
   of a window (100% In order). *Stays: Strict* does, and asks no other:
   the conversation stays on its account, resting, spent or past its cap,
   and its errors go to the agent.
   By weight in auto mode, a conversation whose account has taken more than
   20 requests over its share, beyond the account the weights pick next,
   goes to that account at its next turn (never within a turn) and is sent
   afresh there once, so one long conversation doesn't keep every request
   on one account while the others sit idle.
   With *Stays: Session* or *Strict* under Quota first, Least used first or
   Use before expiry, a new conversation goes to the account the fewest other
   conversations of the last 30 minutes are on (of those not resting and
   under 90%), so sessions side by side each keep an account of their own;
   a Claude Code subagent goes with its session's account.

So routing decides who goes first only for a conversation nobody has
answered yet. An account that has used 90% goes behind the others for new
conversations, but a conversation already on it stays there until 98%.

**The routings.** Quota first, Least used first and Use before expiry go by the share
used of the fullest window that counts the model, the 5-hour window
included. Quota first and Use before expiry put an account behind the others once a
window is at 90% or more, and behind those once one is at 98% or more,
each of these groups ordered by the share used.

- **Quota first** (the default): of the accounts under 90%, the one whose
  allowance renews soonest goes first, because what it has left is lost at
  the reset. It is not load balancing: every new conversation goes to that
  account too, the others showing "one renewing sooner goes first" on the
  Routing page, until it runs low (its 5 hours at 90%; a week renewing
  soonest is spent to 98%). To spread conversations, set *Stays* to
  *Session*, or pick Least used first. The biggest window decides: the week, then the 5 hours only
  when the weeks renew in the same hour. Reset times are compared to the
  hour, by the clock: 13:55 and 14:05 are different hours, 14:05 and
  14:55 the same. An account
  with no week (Claude Enterprise) goes by its 5 hours. Credits that
  run out before their window renews, or that have no reset at all
  (WorkBuddy's packages, each ending on its own day), count as renewing
  when they run out: of several WorkBuddy accounts, the one whose credits
  left end first goes first. The daily Free Plan credits aren't counted,
  since they end at the same midnight on every account. Accounts that
  renew in the same hours (WorkBuddy's free accounts all at the month's
  end) go by when their credits left run out after that: the one whose
  credits are lost first goes first, and one with none that run out
  after those whose do. A Claude or ChatGPT account
  magpie knows nothing of yet goes first once, to learn what it has left
  from the answer (a ChatGPT account, while another is known: one whose
  usage can't be read is asked so again an hour after its last answer,
  until its answers tell its week); any other unknown account goes after
  those known,
  and is still tried when they fail, ahead of any at 90% or more.
  An account with a month beside its week (Factory) goes by its month:
  when the month holds less than its weeks add up to (Factory's, by
  one user's readings, about two weeks' worth), what a week leaves isn't
  lost at the week's reset, as the
  month still has it to spend later. Once the weeks still to come before
  the month renews can't let through what the month has left (a
  Volcengine Agent Plan: 20,000 a month, 7,000 a week), what a week
  leaves is lost at its reset after all, and the account goes by its
  week. Its row
  on the Routing page says the fullest window's share with when that
  window renews: "32% used · renews in 3 days" is the week's.
- **In order**: the accounts in their order. The first takes every request
  until it is used up (100%) or fails. A routing group set In order tries
  its members in the order given, whatever is known of what each has
  left: a member whose allowance isn't known isn't moved behind one whose
  is. Each member's own accounts go as its provider routes them, and the
  Routing page says an account went after those known only of one
  weighed against a known account of the same member.
- **Before expiry, one by one** (`pace-drain`): picks the account as Use
  before expiry does, the highest pace first, and then stays on it, as
  Until used up does, until it is used up (100%), refused for its quota or
  credit, or fails; then it picks again by pace. A pick isn't left for
  another whose pace has risen since, nor taken back by one that renews;
  so each account's allowance is used up in turn, the one that would lose
  the most at its reset first.
- **In turn**: each turn of a conversation goes to the next account. A new
  conversation goes to the account the fewest other conversations of the
  last 30 minutes are on. On DeepSeek's own API, which keeps a prompt
  cache for hours, a conversation with Stays on Auto stays on its key while
  its cache is warm (an hour since its last answer) and goes round after. An account with any window used up (its week as
  much as its 5 hours) is passed over while another has room, under every
  routing; alone, or with every one used up, it is still asked.
- **Least used first**: the lowest share used first; then the account
  magpie sent the fewest tokens lately (half of them stop counting after an
  hour). An account not known counts as unused. For images, videos, speech,
  transcriptions, embeddings and rerank, which are charged by the picture,
  the second or the character, it is the fewest such requests lately
  instead, counted apart from the tokens of chats, and the Routing page
  says so: "took the fewest requests lately — 2".
- **Use before expiry**: the account with the highest pace first. Pace is the
  share of the week left divided by the hours until the week renews (at
  least 1): 60% left with 20 hours to go is 3 per hour. With two weekly
  windows that count the model (Opus's own and the general one), the lower
  pace counts. Beside a week, the 5 hours cap what of the week can be
  spent before they renew: what they have left, as a share of the week,
  divided by the hours until they renew (at least 1), is the pace when it
  is the lower. How many 5 hours a week holds is the vendor's own counts of
  the two when it tells both in one unit, else what magpie measured from
  its own calls in each whole window (the Usage cards' figure: cost at API
  prices, else tokens), else 7, scaled to the windows' spans; a ratio under
  1 or over the 5 hours a week could hold is not believed. An account 40%
  into its week with 100 hours to go (0.6 per hour) but 12% left of its 5
  hours renewing in 4.5 hours goes by 12 / 7 / 4.5 = 0.38, after one 50%
  into its week with fresh 5 hours (0.5). A window of under an hour is a
  rate cap and doesn't count here. An account with no week (Claude
  Enterprise) goes by its 5 hours, divided by the at most 5 hours until
  they renew, so it almost always goes first. Credits in a
  window that expire before it renews (WorkBuddy's check-in credits) count
  as lost then: their share of the window, divided by the hours until they
  expire (at least 1), is the window's pace when it is the higher, so 70 of
  500 credits expiring in 14 hours (1 per hour) beat a month's 100% over
  28 days. When the vendor doesn't say how much expires, all that is left
  counts. Credits a window counts that outlast its reset (WorkBuddy's extra
  credits in Total credits, which renews with the plan's) are not lost
  there: only the rest is spread over the hours to the reset, and they
  count when they expire. Accounts whose
  pace is within a tenth of the highest in their band count as alike, and
  among them the one magpie sent the fewest tokens lately goes first. A
  Claude or ChatGPT account not known goes first once, as in Quota first (a
  ChatGPT one while another is known); another unknown account counts as
  a fresh week. A ChatGPT account whose usage
  page can't be read is known from the week its answers tell, until a
  reading works again.
- **Speed first**: the account, key or group member that answered this
  model fastest lately first. magpie keeps, in memory, how long each one's
  streamed answers took to their first token and how many tokens a second
  they wrote after it, newer answers counting more (a 20-minute
  half-life), and ranks them by the time a 200-token reply would take.
  A request bigger than those it was timed by (images in it, a very long
  conversation) counts what it takes more to go up, too, where the upload
  was measured in the last hour. No request is sent to measure it, and
  only a big one tells, as the buffers on the way take a smaller one
  whole. On a Mac that is from about 1 to 1.5 MB sent directly, 2 to 5 MB
  through a proxy on your computer. On Linux such a proxy can take a
  request of several MB at once (6 MB over HTTP/1.1, seen in magpie's own
  tests), and then nothing is measured. From what size other ways tell
  on Linux, and any on Windows, wasn't measured. Where it is measured
  on Linux, the upload speed can read higher than it is, so a provider
  with a slow upload may not be put behind (seen in magpie's own tests;
  how often on a real connection wasn't measured). Until one such
  request has gone there in the last hour, the order is as it is
  without it, and requests a plugin or a CLI sends itself are never
  measured. The Routing page says how fast a try's request went up
  beside the time it took ("Sending 3.2 s (310 KB/s)").
  Those within a tenth of each other count as alike and keep their order.
  One with no answer in the last hour isn't measured: one request in five
  goes to such a one, so a channel that was slow once is tried again, and
  so it is before any is measured. An agent's conversation is counted by
  its new turns: the turn a probe falls on goes to the one not measured,
  its tool calls stay there, and the turn after goes back to the fastest.
  Tool calls within a turn, and a conversation kept where it is by Stays:
  Session or Strict, aren't counted in the five. One
  resting after a failure goes behind the others, as in any routing.
  Replies that aren't streamed tell no speed. What was measured outlasts a
  restart. Images, videos, speech, transcriptions, embeddings and
  rerank tell none either: for them Speed first keeps the list order, and
  no request is spent on measuring. A decision (System One) goes by the
  speed the model's chats told, with none spent on measuring too. The
  Routing page says why the first went first: "answered fastest lately —
  first token in 0.8s, 62 tokens a second".
- **Cheapest first** (routing groups only): the member whose model costs
  least now first, by its price a million tokens in and out at the hour of
  the request, as Usage would count a call made then: the price you set
  for it, else its list price, at the provider's price rate and rate
  windows; a model its vendor serves free costs nothing. DeepSeek's own
  API, and Command Code's and OpenCode Go's DeepSeek models, bill double
  in their peak hours (weekdays 01:00–04:00 and 06:00–10:00 UTC), and
  Ollama Cloud's DeepSeek V4.1 Flash and V4 Pro in its own (weekdays
  12:00–18:00 UTC; half price the rest of the time), so a
  DeepSeek model on two providers goes to whichever is cheaper at that
  hour. A tie on that goes to the cheaper cache read; members that still
  cost the same keep their order, and one with no known price goes after
  every priced one. For a schedule of your own instead, a rule with a
  time window sends a member first at its hours, and a Pause rule leaves
  one out at its hours, or only once it has used so many tokens in them
  (`after=100m`). The Routing page says why the first went first:
  "costs least on Ollama now — $0.150 in, $0.600 out a million tokens".
  Images, videos, speech and transcriptions go by what their vendors bill
  for: an image, a second, a minute, a million characters; embeddings and
  rerank by the token. Free ones go first and one with no known price
  last; when those between are billed by different units, they keep the
  list order, which the Routing page says too. The group's preview shows
  each one's price.
- **Free quota by expiry** (routing groups only): the accounts on a free
  plan, or whose model costs nothing there, go first, the one whose free
  quota is lost soonest first: at its next reset, or when its credits
  expire if sooner. For an account that also has weekly or monthly quota,
  its 5-hour reset doesn't count. A model that costs nothing goes by its
  own free tokens' reset where the account's card tells one (WorkBuddy
  AI's 24-hour tokens), not by the plan's credits. A paid one takes
  requests only when no free one has quota left, the paid as Quota first
  orders them. An image,
  video, speech, transcription, embedding or rerank model counts as free
  only where its provider or you say so: a public list's price of 0 is as
  often one it lacks.
- **Free, then cheapest** (routing groups only): the accounts on a free
  plan, or whose model costs nothing there, go first, the one whose free
  quota is lost soonest first, as Free quota by expiry tells it. Once no
  free one has quota left, the member whose model costs least now goes
  first, priced as Cheapest first prices it; of those that cost the same,
  the one whose allowance is lost soonest. One with no known price goes
  after every priced one, and a used-up one last. Of images, videos and
  the like billed by different units, the one whose allowance is lost
  soonest goes first. The Routing page says why the first went first:
  "its free quota is lost soonest, in 1d 2h", or "costs least on relay now
  — $0.500 in, $1.000 out a million tokens".
- **Small context first** (routing groups only): each request goes to the
  member with the smallest context window that holds it, so the big ones
  are kept for the long requests only they can take. A member whose window
  the request is longer than is left out before it is asked, as under every
  routing, and asked only once every one with room is out of its
  allowance. Members of one size go as Quota first orders them, a member all but
  used up still goes after those with room, and one whose window isn't
  known goes after every known one. The window is the one you set for the
  model, else the model list's. The Routing page says why the first went
  first: "Composer 2.5's 200K context window is the smallest that holds
  this request".
- **Smart routing** (`dynamic`, routing groups only): as each new turn
  begins, the group's classifier rates how hard it is (0 to 3) and what
  kind of task it is, and the turn goes to the member that fits it best by
  speed, health, quota pace and what the vendor has cached of the
  conversation, at a reasoning effort picked for it. magpie sorts the members into three
  tiers, Frontier, Workhorse and Fast, by how capable each one is: its
  score on Arena's public leaderboards, fetched once a day, with code and
  questions scored apart. A model with no score yet is placed by its
  price, reasoning, size and age. What a model costs counts separately: a
  turn a cheaper member is good enough for goes to the cheaper one.
  magpie then corrects those scores with your own turns: a model whose
  answers you call wrong, or that loops or is stopped, loses ground for
  that kind of task, and one whose turns go well gains a little. It wears
  off over some weeks, and removing `dynamic-learned.json` starts it over.
  Speed is measured on your own answers too. A model as good as the one
  picked whose speed isn't known gets one turn in five to be timed, and from
  then on is weighed by how fast it was. Only the start of a turn that is
  streamed, isn't a retry and has no cache to lose is used for it, and the
  Routing page says so on that turn.
  The group needs a classifier; picking Smart routing in the editor picks a
  small one, which you can change. If the classifier fails or is slow,
  magpie judges the turn itself and the turn goes on. The agent's tool
  calls stay on the turn's model, which moves on when the conversation
  outgrows its context window. Under **Smart routing policy** in the group's
  editor, or with `magpie group set`:
  - **Objective** (`goal=balanced|quality|saver|speed`): Balanced weighs
    fit, speed, quota and health alike; Quality first prefers the
    stronger models and moves up sooner for coding, debugging and design;
    Quota saver keeps to free and cheap models and a warm cache unless the
    turn needs Frontier; Speed first goes by the time to the first token
    and how fast the model writes.
  - **Minimum tier** (`floor=auto|fast|workhorse|frontier`): the lowest
    tier a turn of yours goes to.
  - **Auto-escalate** (`escalate=on|off`, on by default): the next turn
    goes a tier up, with more reasoning, after a turn that looped, or
    when the classifier reads in your message that the last answer didn't
    work or should be thought again (more readily after a turn you
    stopped).
  - **Side-call offload** (`offload=on|off`, on by default): compaction,
    titles and small subagents go to Fast without asking the classifier.

  The group's rules wait while it is on Smart routing, and are kept for when it
  isn't. A provider's own accounts and a gateway key's routing can't be
  Smart routing. In the app, click **New group ▾ → Smart routing group** to create
  one with **All models** pre-selected (no manual model picking required) and
  an optional **Model blocklist** (`exclude`) to keep specific models or entire
  providers (such as `ollama/*`) out of the pool — or switch to **Selected
  models** to curate a fixed pool. From the CLI, omitting `models=` on
  `routing=dynamic` defaults to `*` (every chat model), and
  `magpie group template dynamic` creates a ready-made pool. The Routing page
  says how the classifier rated the turn and which tier it went to, and lists
  the top candidates. The button at the group's name there opens **Model
  flow**: a task or a whole session as a timeline, a lane for each model,
  with where it changed and why.

  **Smart routing configuration examples:**

  ```sh
  # 1. Zero-config pool of all chat models (no models= needed; auto-picks classifier)
  magpie group add "Autopilot" routing=dynamic
  magpie group autopilot                             # inspect live frontier / workhorse / fast lanes
  magpie claude group/autopilot                      # use in Claude Code (or pick in any agent)

  # 2. All chat models with a model/provider blocklist, Quota saver goal and Workhorse floor
  magpie group add "Autopilot" routing=dynamic goal=saver floor=workhorse \
    exclude='ollama/*,openai/gpt-3.5-turbo'

  # 3. Curated pool with a nested group and primary + fallback classifiers
  magpie group add "Smart coder" \
    models=group/opus-anywhere,codex/gpt-6-astra,deepseek/deepseek-v4-flash \
    routing=dynamic goal=quality \
    classifier=typesafe/jev-latest,deepseek/deepseek-v4-flash

  # 4. Tune policy guardrails and blocklist at any time
  magpie group set autopilot goal=speed floor=auto escalate=on offload=on
  magpie group set autopilot exclude+='*:free'       # append to blocklist (exclude-= removes)
  magpie group set autopilot stays=strict            # lock established sessions onto their chosen model
  ```

  In `~/.config/magpie/providers.json` (inside `"groups"`):

  ```json
  {
    "id": "autopilot",
    "name": "Autopilot",
    "members": [],
    "match": ["*"],
    "exclude": ["ollama/*", "openai/gpt-3.5-turbo"],
    "routing": "dynamic",
    "classifier": "typesafe/jev-latest",
    "classifierMore": ["deepseek/deepseek-v4-flash"],
    "dynamic": {
      "goal": "saver",
      "floor": "workhorse"
    }
  }
  ```

  `"exclude"` accepts exact `provider/model` IDs as well as glob (`ollama/*`,
  `*:free`), `re:`, or `free:` patterns. For a curated pool, list models or
  nested groups in `"members"` (e.g.
  `["group/opus-anywhere", "codex/gpt-6-astra", "deepseek/deepseek-v4-flash"]`)
  instead of or alongside `"match"`. Inside `"dynamic"`, omitted fields use
  their defaults (`"goal": "balanced"`, auto floor, `"noEscalate": false`,
  `"noOffload": false`); set `"noEscalate": true` or `"noOffload": true` to
  turn auto-escalation or side-call offload off. When all four are at their
  defaults, magpie omits `"dynamic"` altogether.

The routings besides Quota first are the built-in plugin `rotation` (Routing
strategies in Plugins › Built-in). It stays on while a provider or group is
routed by one of them. Turned off, the pickers offer Quota first alone, and a
provider or group still set to one of them is tried in its listed order.

Your own routing groups are the built-in plugin `groups` (Routing groups in
Plugins › Built-in), which stays on while you have one. The groups magpie
finds for a model two providers serve don't need it. Turned off, the gateway
doesn't list or serve a group of your own, and the Routing groups page has no New
group button; `magpie groups` still lists them.

**Make first** sets the accounts' order. Under Quota first, the default,
it also sets the routing to In order, so the account made first takes the
next request: Quota first would keep the requests on the account whose
quota renews soonest, and a newly added account's windows, not started
yet, renew last. A routing you picked yourself is kept. How much the order
counts depends on the routing:

| Routing | What the order decides |
| --- | --- |
| In order | Everything: the first takes every request it can. |
| In turn | Where the rotation goes next. |
| Quota first | Only between accounts whose windows all renew in the same hours, or whose shares used are equal. |
| Least used first | Only between accounts with the same share used and the same tokens sent lately. |
| Use before expiry | Only between accounts in the same pace band that magpie sent the same tokens lately, in practice none since magpie started. |
| Speed first | Only between those within a tenth of each other's speed, and among those not measured lately. |
| Cheapest first | Only between those that cost the same now, or are billed by different units (an image, a megapixel), and among those with no known price. |
| Free, then cheapest | Only between those whose quota is lost in the same hour, and among those that tell no such time or have no known price. |
| Small context first | Only between those whose context windows are the same size, after Quota first's order, and among those whose window isn't known. |

For Claude Code and Codex, *Make first* also signs the agent in to that
account, because the account the agent is signed in to is first. With
*Keep … signed in to* on, *Make first* changes only the gateway's order,
and the agent stays signed in where it is kept.

**When an account runs out.** A 429 that says the allowance is used up
rests the account until it is back, and the same request goes to the next
candidate at once, as long as none of the reply has been sent. How long it
rests comes from the first of these that is known: the reset time in the
refusal (Claude Code's `usage limit reached|<time>`, ChatGPT's
`resets_at`), the reset of a window magpie last read as used up (98%, 100%
In order), the vendor's `Retry-After` or rate-limit reset header (an hour
at most), else 15 minutes. A key's provider can rest longer of its own:
`magpie provider quota-rest <id> 6h`, or `until 08:00` for an allowance
that comes back at a time of day (`until 00:00+08:00` on the vendor's
clock). Its own rest stands over a `Retry-After` that asked for more than
the hour. It is never longer than 8 days. The account's
windows are read again right away, and once a reading finds the window it
filled started again (for Claude, a new `/usage`; for any subscription,
its reset gone by), it is back at once, not at the time the refusal
named. A five hours started again while its week is still used up doesn't
bring it back. A 429 that is a short rate limit rests
the account for as long as the vendor asks (an hour at most), or a
minute, doubled each time it comes back right after its rest, up to 30
minutes. A limit that names one model rests that model alone. So does one
from a custom provider or a relay that doesn't say whose limit it is: the
key's other models are still asked, and the key rests once a second of them
is refused so while the first rests. Words about the key or its user (its
quota, its budget) rest the key at once. Out of credit rests half an hour. Any other failure rests a minute, longer each time it fails
again, up to 10 minutes; a subscription that fails with a window used up
rests until that window renews. `magpie provider rest-cap <id> 4h` moves
both of those caps, 30 and 10 minutes, for one provider's keys and
accounts, from 1 minute (every rest a minute) up to 8 days; `default` gives
them back. `magpie provider rest-cap <id> off` is for a relay or an account
pool whose unknown errors come now and then: a key or account of it that
fails without saying why (a 5xx, a dropped connection) doesn't rest at all,
and the next request asks it again. A refused key (401, 403), a model it
doesn't serve, being out of quota or credit, or a rate limit still rests
it as above. `magpie provider limit-rest-cap <id> 30m` bounds those last
ones, out of quota or credit or rate limited, a reset time the vendor names
included, so a key told it is back in five hours is asked again after
half an hour (5 minutes up to 8 days; `default`, as long as the vendor
says). `magpie provider limit-rest <id> quota` rests them only once a quota
is used up: the vendor says so, a window magpie reads is at 100%, or the
vendor names a wait of more than 5 minutes. A 429 with quota left, or with
nothing to tell it by, then rests nothing, and the next request asks it
again; `never` rests nothing for a limit at all, and `both` is the default.
It is *Rests* in a provider's editor, under Advanced, for one you added and
a plugin's. The last key or account left is asked again in place after a 429, a
busy moment or a dropped connection before its error reaches the agent;
`magpie provider retry-in-place <id> no` sends the agent that error at once,
for an agent that retries and fails over by itself. A provider you added
has both in its editor's Advanced fold (#1421).

**When a reply is slow to start, or a queue is full.** *Slow to start* in a
provider's editor, under Advanced, is how many seconds (up to 600) one of its
streamed replies may take to begin. Past it the next key or account, or the
routing group's next member, is asked. The last one left is asked once more,
then waited for as long as it takes. Empty, a request through a routing group
goes by the group's own *Slow to start*. *Queue size* and *Queue wait*, beside
it, bound how many requests wait for each key or account and for how long. A
request that finds the queue full, or has waited that long, goes to the next
one too; with none left its agent gets a 429.

**When an account has sent enough requests.** *Requests per minute* and
*Requests in a window*, in the same fold, count what each key or account
sends the vendor, retries included. Past the first a request waits for room,
up to 2 minutes. The second is for minutes to days: with `100` in `5 hours`
each account sends 100 requests in any 5 hours (up to 10000 in 7 days), and
the next account, key or member of the routing group takes the one after at
once, also in a group that waits for a full member. The account has its
place in the order back once a quarter of its requests are more than 5 hours
old. With none left the agent gets a 429 that says when to try again.
Nothing rests for it, and the count lasts over a restart. From the terminal
it is `magpie provider window <id> 100 5h` (`off` clears it), in the
management API's `save` `windowRequests` and `windowMinutes`, both or
neither.

**How often, and at which errors.** Settings › Models › Advanced
has *Retries*: how many times a failed request is asked again before its
agent is told (Default is magpie's own, two for a busy moment, three for a
429), *Retry on*: the status codes asked again, single codes or ranges as
`429, 500-599` (empty: magpie's own), and *Pass to the agent*: codes the
agent gets at once, never asked again nor sent on to another provider.
While retries remain the agent sees no error; only the last one goes back.
A 429 never waits less than magpie's own pause or its Retry-After, and a
refusal of the request's content or policy, or of the account, is never
asked again, whatever is listed. A provider you added has its own in its
editor's Advanced fold, over Settings' (empty: as in Settings);
`magpie provider retries <id> count=3 on=429,500-599 pass=400-403` sets
them from the terminal, `default` giving each back (#10287).

**When the safety filter refuses.** A reply the vendor's safety filter
refuses before any of it is said rests nobody: it is about what was asked,
not the account. By default the same request is asked of the model's other
accounts, then the routing group's other members, until one answers.
Settings › Models › Routing › *Ask again after a refusal* sets how many more
are asked: 1, 2 or 3, or *Never ask again*. When nobody else is asked, an
agent on Anthropic's Messages API (Claude Code) gets the refusal as the
vendor said it, `stop_reason` `refusal` with its category, which Claude Code
answers by switching to its own fallback model, as it does on Anthropic's
API. Codex and Chat clients get a 400 saying the model refused the request,
which they don't ask again for. Any other 400 is never asked again.

**When a model answers with nothing.** A reply that ends with no text and no
tool call is asked of the routing group's next member, until one answers or
none is left. In a group where many providers serve one model, each may end
the same conversation the same way, and each reads it whole. Write
`"emptyMemberLimit": 2` into magpie's `settings.json`
(`~/.config/magpie/settings.json`) to stop after two providers in a row: the
agent gets the second one's empty reply, and a later member that might have
answered isn't asked. It counts providers, not their keys, holds for groups
whose members all serve one model, and is off unless it is written (#11019).

**How long an agent is told to wait.** When a limit has every account
resting, the agent is told when to ask again, which can be hours away.
Settings › Models › Routing › *Longest wait an agent is told* makes that 1, 5
or 15 minutes at most, so an agent with fallback models of its own moves on
sooner. The accounts rest as long either way.

**A held stream.** A streamed request that may still go to another account
is held while magpie tries. After 3 seconds the agent is sent the stream's
start and kept alive, so a proxy in front doesn't hang up on it; magpie
goes on trying other accounts, but from then a failure reaches the agent
inside the stream, not as an error status.
Settings › Models › Advanced › *Start a held stream after* sets
the wait: 10 or 30 seconds, or *Don't start early*, for an agent that reads a
failure's status to retry or fail over by itself (`keepHeldAfter` in
settings.json, in seconds, -1 for never; #1421).

**Through the gateway, or on its own.** Everything above is the gateway's,
for requests sent through magpie. Claude Code or Codex used on its own
talks to the vendor with the account it is signed in to, and routing
never sees it. For that, magpie looks at the account the agent is signed
in to a minute after it starts and every 5 minutes after (Codex's every
30 minutes while it has written no session for half an hour, read at the
next look once it writes one again; every minute near its cap): once it has used
98% of a window (100% In order), or reached its usage cap, magpie signs
the agent in to the next ticked account, in their order, whose allowance
is known and under that share. A saved Claude account magpie knows
nothing of yet (see below) is read first. When every other account is
past that share too, magpie moves the agent to the one with the most room
left, if it has at least a point more than the account it is on; else the
agent stays. `magpie accounts switch claude next` (or `codex next`) does
the same by hand: the next account after the one the agent is on, in
their order and wrapping round, that has room, or the one with the most
room left when none has. It takes accounts that aren't ticked too, as
*Use* and `switch <email|name>` do, so an account Claude Code or Codex
signed itself in to (which starts unticked) is in the rotation; the
ticks still decide where the gateway's requests go and which accounts
the automatic switch moves to. Once the account it moved the
agent off has every window under 90% again, it signs the agent back in to
it. *Keep … signed in to* turns this off: the agent stays on the first
account, or on the account you picked, whatever it has left. It changes nothing in the gateway's routing.

Removing the account Codex or Claude Code is signed in to (its *Remove*,
or `magpie accounts forget <codex|claude> <email|name>`) signs the agent
in to another of its accounts first, as that one's *Use* would, then
forgets this one; if that switch fails, nothing is removed. Codex's only
account is signed out instead, as `codex logout` does. Claude Code is
never signed out: when the account is the only one it can be signed in
to (an account added by setup-token doesn't count), magpie keeps it and
says so. Add another account first, or sign out in Claude Code itself,
then remove it.

A Codex that isn't connected to magpie goes straight to OpenAI on its own
sign-in, however many of its accounts are on: magpie only moves Codex's
sign-in (`auth.json`) as above. Connected, a request the signed-in account
has no allowance for goes on to the others through the gateway. *Only
switch Codex's sign-in* under Providers › ChatGPT (or `magpie accounts
switch-only codex on`) keeps Codex's requests off magpie even then
(#1907). An `openai_base_url` you wrote yourself stays. The
Codex app and a running `codex app-server` read the sign-in when they
start, so one already open stays on its account until it is opened again;
a new `codex` session takes the new one. Connected to magpie, Codex's
requests go through it as before.

*Only switch Claude Code's sign-in* under Providers › Claude (or `magpie
accounts switch-only claude on`) keeps the Claude accounts to Claude
Code alone, with one account too: magpie still moves Claude Code's own
sign-in as above, and serves no request on them. They leave the model
list, and a request that names them, from any agent, a group, a
fallback or a Claude Code connected to magpie, is refused as kept to
Claude Code, so no turn runs through Claude Code's SDK mode, which
spends more of the allowance than Claude Code used on its own (myduso on
Discord). Their usage is still read and shown.

With either of those ticked, *Switch Codex's account automatically* or
*Switch Claude Code's account automatically* (or `magpie accounts
auto-switch <codex|claude> off`) turns magpie's own move off: the agent
stays on the account you sign it in to, even once that is used up, till
you pick another (xiaoyumuxi on Discord). It is on till you turn it off.
Under it, once there are two accounts to move to, *Next account* says
which it goes to: *In order*, the next in the list, or *Soonest weekly
reset*, the one with room whose weekly allowance resets soonest, as what
that one has left is lost first (`magpie accounts auto-switch
<codex|claude> soonest`, `in-order` for the list again; nidhogg1024 on
X). An account whose 5 hours are used up, or that is past the limit you
set it, is passed over either way.

Pi's own ChatGPT login (its `openai-codex` entry in `auth.json` under
`PI_CODING_AGENT_DIR`, else `~/.pi/agent`) can be signed in to a saved
ChatGPT account too (ErEbus on Discord): tick *Use in Pi* under ⋯ on its
row under Providers › ChatGPT (or `magpie accounts pi <email>`; `off`
signs Pi out of it again). It is off till you pick an account, and magpie
writes no other entry of Pi's file. OpenAI renews an account's sign-in
with a new token each time, so the account Pi uses is renewed in Pi's
file, under Pi's own lock: magpie reads Pi's renewals back into its copy,
and when both want a fresh token at once, the one that takes the lock
second finds the other's and spends nothing. Codex isn't switched to that
account meanwhile, and it isn't kept to an access token.

*Only switch agy's sign-in* under Providers › Antigravity CLI (or
`magpie accounts switch-only agy-cli on`) does the same for agy (#1908):
magpie serves no request on those accounts, and using one signs agy in
to it where agy keeps its own sign-in (the keychain on macOS, Credential
Manager on Windows, the Secret Service or agy's token file on Linux).
The Antigravity app (2.x) reads the same sign-in, so it moves with agy.
The rows of agy and the Antigravity app on Agents then show the account
and switch it, as Claude Code's does. With the setting off they offer the
switch too, naming no account: picking one asks to turn the setting on
first. magpie renews the account with
Google first and keeps a copy of what agy had in `agy-keyring-backup.json`
in magpie's folder. agy and the Antigravity app keep the account they
started on and write it back over a switch, so none is made while one
runs or a turn is under way. A pick in the window is kept instead
(jimlee0824v2 on X): with only the Antigravity app open, idle for two
minutes, magpie quits it, switches agy and opens it again; otherwise a
line says what it waits for, and magpie makes the switch once that has
quit or finished, quitting and reopening the app then if it is still
open and idle. A turn is never cut short, and an app still asking
something in its window after the quit is left open. `magpie accounts
switch` refuses as before, naming what is running, and changes nothing.
agy started with a Gemini API key or Vertex AI in its environment isn't
switched. The warm-up sends nothing on these accounts.

Antigravity (agy TUI)'s accounts have the same tick (or `magpie accounts
switch-only agy-tui on`), and everything here holds for them but one
thing: each has a home of its own, so magpie goes on serving requests on
them. A switch copies the account's sign-in to where agy keeps its own.
It refuses when agy is signed in to an account that isn't in the plugin's
list, since the switch would lose that sign-in: add the account there
first. agy has one sign-in, so one of the two plugins switches it:
ticking it for one unticks it for the other.

These calls go straight to Google, not through magpie, so they are under
Usage › Requests › Not through magpie, read from agy's and the app's own
session files with their models and tokens. magpie notes each switch it
makes in `agy-switches.jsonl` in its folder, and a call made after one
shows the account agy was on then, with Antigravity CLI as its provider
(Q_in_Atl on X). A call from before magpie's first switch, after agy was
signed in to another account by hand, or from the Insiders app or a T3
Code profile (each on a sign-in of its own) still says Local session.

Switching is by hand unless you turn on *Switch agy's account
automatically*, shown under the tick once it is on (or `magpie accounts
auto-switch agy-cli on`, or `agy-tui`). Then, when the account agy is on has used its
allowance, the whole account or one of its pools of models (Gemini,
Claude & GPT), magpie signs agy in to the next account that is on and
has room there, once agy and the app have quit; till then it waits and
looks again every ten seconds, and a line under the switch says which
account is used up and which agy goes to. Unticking
*Only switch agy's sign-in* turns it off too.

**Switch accounts only.** To use magpie only to switch Claude Code (or
Codex) between your accounts, leave it not connected on Agents and sign
your accounts in under Providers › Claude Code. Its row on Agents then
shows the account it is signed in to; click it, and the *Switch accounts
only* menu signs Claude Code in to another of them, with *Only switch
Claude Code's sign-in* and *Manage accounts…* beside. The button says
*Switched*, and a new Claude Code session uses the new account; one
already open keeps its account until it is started again. The tray panel
has it too: set a key under Settings › General › Quick panel shortcut, press
it from any app, open Claude Code's (or Codex's) row and click its
*account* line.

**Switching WorkBuddy's own sign-in.** magpie keeps a copy of each
account the WorkBuddy (or WorkBuddy AI) app has been signed in to on this
computer, as the app wrote it, and sends no request for any of them. Sign
in to another account in the app itself; magpie keeps that one too. The
row of a WorkBuddy not connected on Agents then shows the account it is
signed in to, and its *Switch accounts only* menu signs the app in to
another of them, which the app picks up while it runs. *Forget an
account…* drops one that isn't signed in now. From a terminal:
`magpie accounts signin workbuddy` lists them, and `switch <name>` or
`forget <name>` after it does the same. An account whose sign-in has
lapsed says *Sign-in required*: sign in to it in the app again.

**How often an allowance is read.** Routing uses what was read last and
never waits for a reading, except the first one after magpie starts (3
seconds at most). A reading over a minute old is read again in the
background as a request is routed, and an account that fails for its
quota is read again at once; if a reading was already under way as it
failed, the account is read again as soon as that reading is back. A
reading the Usage page made counts as one, its age from when it was made.
Codex and most other subscriptions read every
account from the vendor this way, one after another: the account in use
first, the last within 8 seconds. With no requests, an account not in use
is read about every 15 minutes, or 5 while its card is on screen or a
usage alert is set, and the one in use as often as before. So after a quiet
spell the number of an account not in use may be older for the first few
seconds, until its reading is back, and no request waits for it. Refresh
reads every account. A Codex account is also known from each
reply ChatGPT sends magpie for it, which says what the account has used:
an account near its usage cap is held from the next turn on (#1295). A
usage cap is set on the account's row for each of its windows, and a
window can have one of its own, set from its meter: a five-hour window at
50% and a weekly one at 40%, or no cap on one window. The account is held
while any window is past its own. A window can also keep pace, set from
the same meter (or `magpie provider account-cap <id> <account> --window
<window> pace`): the account is held once it has used what the window's
pace has freed so far, and goes on by itself once more is free, so the
window lasts until it resets. A window longer than a day frees an even
share of itself a day, about 14% of a 7-day one: the day's share can be
used without a stop, what a day leaves stays free for the days after it,
and once it is used up the account waits for the next day. Days are 24
hours counted from when the window began, so each begins at the time of
day the window resets, and on the last one everything left is free. A
window of a day or less frees its share as its time goes by, the gray
line on its bar: the account goes on once time is two points past what
was used, so it doesn't stop and start with every request, and nothing is
held in the last 2% of its time. The first 5% of any window is always
free to use, so the first requests of one that has just begun go through,
on your only account too. A window whose length or reset isn't known
can't keep pace. Where a row has no meter to turn it off on (its usage can't be
read, or a key's with Usage switched off), its usage cap's menu does. A cap and the pace can both be set on one
window; whichever comes first holds. A magpie older than this one
doesn't know the setting and drops it when it saves the provider, on
every computer that syncs with it. The caps of an account, or of a key
whose usage magpie reads, can stop chosen models only (Stops in the cap's
and the meter's menu once a cap or the pace is set, or `magpie provider
account-cap <id> <account> --models <a,b>`; `--models all` is every model
again): a plan shared by a team can stop its dearest model at 80% of the
week while the others go on. It is one list for all of the account's caps,
its windows' own, amounts and pace too. A request for a model on it is
moved or refused as at any cap; the others go on as if there were no cap,
until the vendor's own limit. What isn't a cap holds every model still: a
window used up, a rest, a spend cap or budget, extra usage kept off and a
cap on Claude's Usage credits window. A model counts at any effort or
context size. An account whose caps stop some models only isn't at its cap
as a whole: the sign-in Codex, pi or Antigravity uses isn't switched away
from it. The list is kept when the cap is lifted. A magpie older than this
one stops every model at the cap, and drops the list when it saves the
provider. A usage cap is still a stop on what
magpie has read, not a guarantee: a turn already under way can take an
account past it, so a 99% cap doesn't promise 1% is left.
Claude is different: magpie never asks
Anthropic itself. It reads only the account Claude Code is signed in to,
by running Claude Code's `/usage`:

- once after magpie starts;
- when you open or refresh the Usage page (in the app or the TUI), or run
  `magpie quota` or `magpie accounts`, at most every 30 seconds;
- otherwise again after 5 to 15 minutes (drawn at random each time), and
  only if Claude Code was used since.

A saved Claude account that isn't signed in is never read. What it has
left is known only from what Claude Code says as that account answers a
request through the gateway, and its Usage card says so until then. So
the windows routing goes by for such an account can be hours old; a window
whose reset has passed counts as empty again.

### Signed-in agents as providers

An agent you have signed in to is a subscription with models behind it, so
magpie offers it as a provider too. Claude Code (an OAuth login in the macOS
Keychain or `~/.claude/.credentials.json`), Codex (a ChatGPT login in
`~/.codex/auth.json`), Copilot (a GitHub login in
`~/.config/github-copilot/apps.json`), Devin (`devin auth login`, kept in
`~/.local/share/devin/credentials.toml`) and Qoder (signed in from magpie with
its OAuth device flow, kept in magpie's own config; Qoder CN is its own
subscription beside it, for accounts on qoder.cn made with an Alibaba Cloud
account or a phone number, which can't sign in on qoder.com) appear in `magpie providers` and in
the Providers tab as *signed in as …*, with their models spelled
`claude/claude-sonnet-5`, `codex/gpt-5.5`, `copilot/claude-sonnet-4.5` or
`devin/swe-2-max` in every other agent's picker. magpie reads the agent's own credentials each
time, refreshes tokens the way the agent does — writing a rotated token
back where the agent will find it — and stores nothing but your model
picks; sign out of the agent and the provider is gone. The model list is
the vendor's own too: magpie asks Anthropic's, Copilot's or Codex's API with
that same sign-in, so a model added upstream appears on the next refresh.
The ChatGPT backend only streams and rejects a few parameters, so magpie
translates non-streaming requests and drops what it would refuse.
Claude subscriptions are different: Anthropic classifies another agent's
system prompt as third-party traffic even when the OAuth request otherwise
looks like Claude Code. magpie therefore drives the genuine local `claude`
binary for every Claude subscription generation. The caller's tools are
bridged into that live turn over MCP, and tool results resume the same Claude
Code process; Pi, OpenCode and every other agent use this path automatically.
The generated harness stays out of Anthropic's system-prompt classifier while
its instructions remain part of the user context. This requires Claude Code
to be installed and signed in.
A Grok subscription (SuperGrok, signed in with Grok Build) talks straight
to the Responses API the grok CLI uses, a Devin subscription to the API the
devin CLI uses, and a Cursor subscription to the agent API cursor-agent
uses, each with the CLI's sign-in and the caller's tools passed through
(Cursor's model calls them as MCP tools; none of Cursor's own tools run).
Google sign-ins — Gemini CLI's and Antigravity's — talk to Google's Code
Assist API directly: magpie reads Gemini CLI's own login from `~/.gemini` or
signs one in itself, and refreshes the token in memory. Google no longer
serves Gemini CLI's sign-in to individual accounts, only to Gemini Code
Assist Standard and Enterprise, which need a Google Cloud project named
(`magpie accounts project gemini <email> <project-id>`, or
`GOOGLE_CLOUD_PROJECT` in `~/.gemini/.env`). Google may suspend an
Antigravity account it sees used from another agent, the built-in's,
agy-tui's and agy-cli's (Google's own agy) alike, so magpie asks before
adding the first one; use an account you can afford to lose. A new
Antigravity account goes through Antigravity (agy TUI): `magpie accounts
add antigravity` installs it and signs in.

Accounts signed in elsewhere can be imported from their files instead of
signed in again: *Import accounts from a file…* under a subscription's
accounts, *Import instead…* where Add provider asks how to sign in, or `magpie accounts import <codex|claude|antigravity|factory|<plugin>>
<file>... [--yes]`. For ChatGPT that takes Codex's `auth.json`, codexbar's
`~/.codexbar/config.json` (every ChatGPT account it switches between) and
the exports of Cockpit Tools, CLIProxyAPI and Sub2API, as many files as
you like. Each ChatGPT sign-in is refreshed before it is added, which
checks it and makes magpie its only holder: the tool the file came from
(Codex on another computer, codexbar, Cockpit Tools, CLIProxyAPI) is
signed out of that account and has to sign in again. A backup carries no
sign-in, so this is also how accounts move to a new computer: import the
file from the old one there. The files are only read. A sign-in magpie
has already is left as it is; a new sign-in to an account magpie has
updates that account in place, on or off and with its proxy as you left
them, and its refresh goes through that account's proxy (else the
subscription's). Two Team seats of one email stay two accounts. A tool
that signs an account in again for you can name it: `--email <email>
--workspace <workspace>` (the ChatGPT workspace, `tokens.account_id`; a
Claude organization's uuid) updates that account only, and a file for any
other account, or one that doesn't say whose it is, is rejected before
the vendor is asked anything; nothing is added. `--proxy <proxy>` sends
this import's refresh through that proxy (`direct`, an address such as
`socks5://127.0.0.1:1080`, or a saved proxy as `@<id>`) without keeping it anywhere. The window's route takes
the same as JSON, `POST /api/signin/import` with `{"agent": "codex",
"files": [...], "proxy": "...", "target": {"email": "...", "workspace":
"..."}}`, and answers each entry `added`, `updated`, `exists`, `rejected`
or `failed`, with why. An entry with only an access token (a ChatGPT
web session) is refused, since it would stop working within days with nothing to renew
it. For Claude it takes Claude Code's `.credentials.json`, CLIProxyAPI's
auth files and claude-swap's export (`cswap --export <file>`, format 1;
an encrypted one is decrypted first, and an API-key account is added as a
key instead). A Claude sign-in is kept as the file has it, magpie asking
Anthropic nothing, with its organization, and a cswap alias becomes the
account's name in magpie when it has none and the name picks no other
account. Claude Code renews it the first time it runs on it, and the
file's copy stops working then: remove the account from cswap (`cswap
--remove-account`) rather than switch to it there again.

### Connecting anything else

The gateway listens on `127.0.0.1:3425` (`MAGPIE_ADDR` changes it) and starts
with the app; `magpie serve` runs it alone. For reverse-proxied or container
deployments, set `MAGPIE_PUBLIC_URL=https://magpie.example.com` to the base
URL shown in the console and CLI, including connection examples. While
other machines are let in (Share on local network, or a `MAGPIE_ADDR` on
the network), the Gateway page's Connect starts at it until you pick
another address there, Settings › About lists it beside the local URL, and
`magpie web` shows it as the gateway's address: on the Gateway page, in
About's Gateway URL and at the sidebar's foot. Local agent configs still
use the local gateway address.

Building an app or agent that should use magpie, or get a row on the
Agents page: see [Integrating your app or agent](integrating.md).

External clients behind a reverse proxy need an enabled gateway key
(Gateway → Gateway keys): with Settings → Network and sharing → Share on local network on, or a
`MAGPIE_ADDR` on the network, magpie asks for one; otherwise it refuses
them, unless the proxy authenticates its clients itself
(`MAGPIE_TRUST_PROXY=1`, below). A public URL with no port of
its own — a reverse proxy's `https://magpie.example.com` — is the address
`magpie web` prints for its own page too. One location is enough: the
page's port (`127.0.0.1:3430`) answers the gateway's client routes as well
(`/v1/…`, `/v1beta/…`, `/mcp/…`, `/backend-api/codex/…` and the same
routes without `/v1`), handing them to the gateway, so a proxy that sends
everything to the page's port serves the page at `https://magpie.example.com/`
and the agents at `https://magpie.example.com/v1`. On the page's port every
one of those routes is answered as a request from another machine, from
loopback too: only while Settings → Network and sharing → Share on local
network is on (or `MAGPIE_ADDR` is on the network), and with an enabled
gateway key, after the allow list. A forward to that port that adds no
forwarding header (frp's `tcp`, `ssh -R`, socat, an nginx `proxy_pass`
without `X-Forwarded-For`) reaches it from loopback, so magpie can't tell
it from an agent on this computer and never answers it as one;
`MAGPIE_TRUST_PROXY=1` doesn't change that. The page's sign-in cookie is
no gateway key, and the page and its `/api` still need the page's key (or
on a LazyCat box the box's sign-in, see [LazyCat](#lazycat)).
Agents on this computer call the gateway's own port (`127.0.0.1:3425`),
which needs no key from loopback. Ollama's `/api/*` and Claude Desktop's
`/api/hello` are the page's own namespace on that port, so a client of
those is given the gateway's own port. On the gateway's own port, a
request a proxy on the same machine forwards over loopback with a
forwarding header needs a gateway key as one from the network does (see
[Providers and the gateway](#providers-and-the-gateway)), and one without
a forwarding header looks like an agent here: put the page's port, not
the gateway's, behind a forward that adds none. A proxy that authenticates
its clients itself can be trusted on the gateway's port with
`MAGPIE_TRUST_PROXY=1`.

It exposes:

| Path                     | API                        |
| ------------------------ | -------------------------- |
| `/v1/chat/completions`   | OpenAI chat completions    |
| `/v1/responses`          | OpenAI Responses (HTTP, streamed as SSE, or a WebSocket as Codex speaks it) |
| `/v1/messages`           | Anthropic Messages         |
| `/v1/messages/count_tokens` | Anthropic token counting |
| `/v1beta/models/{model}:generateContent` | Google Gemini (also `:streamGenerateContent`, `:countTokens`) |
| `/v1/audio/transcriptions`, `/v1/audio/translations` | OpenAI speech to text (multipart, passed through; DeepSeek's own is asked at its API) |
| `/v1/audio/speech`       | OpenAI text to speech (JSON in, the vendor's audio or SSE streamed back; DeepSeek's own is asked at its API) |
| `/v1/realtime`           | OpenAI Realtime, a WebSocket for a talk by voice (below) |
| `/v1/models`, `/v1beta/models` | the catalog            |
| `/v1/codex/models`       | the catalog as Codex's `model_catalog_url` reads it ([Codex on another computer](#providers-and-the-gateway)) |
| `/api/version`, `/api/tags`, `/api/show` | the catalog as an Ollama server lists it, for a client that takes a custom endpoint only as Ollama (below) |
| `/mcp/magpie/hub` | MCP (Streamable HTTP): every MCP server in the Library, as one server, for any app, while *Library → MCP → MCP router* is on. An app that takes MCP servers only as commands runs `magpie mcp hub` instead (command `magpie`, arguments `mcp`, `hub`): the same router over stdio |
| `/mcp/magpie/hub/{agent}` | MCP (Streamable HTTP): the Library's MCP servers ticked for that agent, as one server, while *Library → MCP → MCP router* is on |
| `/v1/magpie/native/{provider}/{path}` | a provider's own API, as it is (GET, POST, PUT, PATCH, DELETE; below) |

With that switch on, each agent that takes an MCP server over HTTP is
given one entry, `magpie`, in place of the Library's servers, and magpie
runs those servers itself, once for every agent: a command is started on
its first call and ended after 10 minutes with none. Each tool is named
`<server>__<tool>`, and a tool turned off in the Library isn't listed. An
agent that reaches no server over HTTP (Claude Desktop), or has an entry
called `magpie` of its own, keeps each server's own entry, and the page
says so. An agent in WSL or on another computer is given the address it
reaches magpie at, with its key. Turning the switch off gives every agent
each server's own entry again. It is guarded as the gateway is: a local
request, or one with a gateway key, and no other web page
([MCP router](subsystems/mcp-router.md)).

`/v1/magpie/native/<provider>/<path>` reaches a provider's own API
through magpie, for what the OpenAI shape doesn't carry. `<provider>` is
the provider's id; `<path>` is joined to its host, not to its base URL,
so `/v1/magpie/native/ark/api/v3/contents/generations/tasks` asks
`https://ark.cn-beijing.volces.com/api/v3/contents/generations/tasks`.
GET, POST, PUT, PATCH and DELETE are passed on with the query and body as
sent, and the answer comes back as it came, a stream as it arrives.
magpie signs it with the provider's key, the way that provider takes one;
the caller's own `Authorization`, `x-api-key`, `x-goog-api-key`, cookies
and `?key=` never go on. It serves a provider added with an API key (a
vendor's or your own), not a subscription, a sign-in or a plugin's
account. A path with a `.` or `..` segment (encoded too), a backslash, a
leading or encoded slash, or a scheme is refused. It takes the gateway key
every route does, and a key held to models, accounts or a spend limit is
refused it. A provider set to Select none is refused its chat models here
too, while Ark's media paths below still reach it. With Settings › Privacy & Security
masking on, a JSON body is masked and
put back in the answer, and a body that isn't JSON is refused. Each
request is a Requests row and a usage record, with tokens when the
answer reports them. Ark's short paths (`images/generations`,
`contents/generations/tasks[/<id>]`) still go under the key's base as
before.

Each `/v1/models` entry includes `reasoning` and `supported_reasoning_levels`
(`[{"effort":"low"}, ...]`), and the same levels as plain names in
`reasoning_levels` (`["low", ...]`, `[]` when there are none), which
clients of the Catwalk schema (Crush and kin) read (#2576). A routing group is marked `reasoning` when any
member thinks; `supported_reasoning_levels` lists the levels the members
that think have in common. A member known not to think doesn't take them
away (#2127), nor does one whose levels nothing knows (#597). A member magpie
knows does not think is sent no reasoning ask when the group routes to it,
so the effort the group is asked for reaches the members that take it and
doesn't turn a vendor away as a 400; a member nothing speaks for is sent
what the agent asked, as before. `native_endpoints`
(`["/v1/messages"]`) names the APIs a request for the model is passed
straight through on; it is left out of a routing group, and of a model every
request to which is translated anyway.

A client that takes a custom endpoint only as an Ollama server (Visual
Studio's and VS Code's Copilot: Manage Models, then Ollama) is given
`http://127.0.0.1:3425` as the Ollama URL, no `/v1`. It reads the models
from `/api/tags`, each one's tools, vision, thinking and window from
`/api/show`, and chats on `/v1/chat/completions`. Ollama's own chat
(`/api/chat`, `/api/generate`, so `ollama run`) isn't served. Copilot sends
no key, so this works on this computer only; behind a reverse proxy with a
single public URL, `/api` goes to `magpie web`'s page (which answers the
gateway's `/v1` routes but not its `/api` ones), so give the gateway's own
port.

Requests pass straight through when the vendor speaks the agent's API and
are translated otherwise, streaming, tool calls and reasoning included. The
key is `magpie` (any value works; the gateway only listens on loopback), and
models are named `provider/model`.

- A routing group is asked by its id (`group/<id>`) or its name.
- A bare model id (`glm-5.3`) works too. When several providers serve it,
  it goes to the routing group magpie found for it, which asks them in the
  order of the Providers page and falls over to the next. With found
  groups off, it goes to the first of them in that order alone.
- Speech to text (`/v1/audio/transcriptions`, `/v1/audio/translations`)
  takes OpenAI's multipart form, its `model` a magpie id such as
  `openai/gpt-transcribe`, `groq/whisper-large-v3` or a custom provider's
  own (a vLLM `qwen3-asr`). The form goes to that provider's OpenAI-style
  base as it was sent, the audio byte for byte; only the model is set to
  the provider's own id, a `prompt` masked as your redaction settings say,
  and `language` sent to OpenAI's `gpt-transcribe` as the `languages[]` it
  reads.
  The answer comes back in the vendor's own format (`json`, `text`, `srt`,
  `vtt`). A provider with no OpenAI-style API is refused; one that has no
  such endpoint answers its own 404.
- DeepSeek's own speech APIs, with a key of DeepSeek's at
  `api.deepseek.com`, are two models: `deepseek/deepseek-transcribe`
  (`/v1/audio/transcriptions`) and `deepseek/deepseek-tts`
  (`/v1/audio/speech`). The ids are magpie's; DeepSeek's APIs name no
  model. They are in Settings › Models › Speech as DeepSeek ASR and
  DeepSeek TTS, and Automatic takes them only when no other provider has a
  model of that kind.
  - `deepseek-transcribe` takes a 16-bit PCM WAV (at 8000, 16000, 22050,
    24000, 32000, 44100 or 48000 Hz) or Opus audio in an Ogg or WebM file,
    at most 8 MiB and 120 seconds; any other file is a 400 that says so.
    `response_format` is `json`, `text` or `verbose_json` (with no
    segments); `srt`, `vtt`, `timestamp_granularities` and
    `/v1/audio/translations` are a 400. `prompt` and `language` have no
    field there and aren't sent.
  - `deepseek-tts` reads up to 10,000 characters in one of DeepSeek's
    voices, `stella` or `tide` (an OpenAI voice becomes the nearer one).
    The answer is a WAV, or its samples alone for `pcm`; asked for `mp3`,
    `opus`, `aac` or `flac` it is a WAV too, and its `Content-Type` says
    so. `speed` and `instructions` are left out; `stream_format: "sse"` is
    a 400.
- Text to speech (`/v1/audio/speech`) takes OpenAI's JSON body
  (`model`, `input`, `voice`, `response_format`, `speed`, `instructions`,
  `stream_format`), its `model` a magpie id such as
  `google/gemini-3.8-flash-tts` or `groq/canopylabs/orpheus-v1-english`.
  The body goes to that provider's OpenAI-style base with only the model
  set to the provider's own id; any other field (Mistral's `voice_id`)
  goes as sent. A Gemini model on Google's own API or Vertex AI is asked
  there instead: `voice` is one of Gemini's (an OpenAI voice becomes the
  nearest), `instructions` say how to speak, `speed` is left out, and the
  answer is a WAV, or its samples alone for `pcm`. Xiaomi MiMo's
  `mimo-v2.5-tts` takes MiMo's own voices (`冰糖`, `Mia`; an OpenAI voice
  becomes `mimo_default`), `instructions`, and `mp3`, `wav` or `pcm`;
  `mimo-v2.5-tts-voicedesign` needs `instructions` that describe the voice,
  and `mimo-v2.5-tts-voiceclone` a recording of it as `voice`
  (`data:audio/wav;base64,…`). Any other answer
  is passed on as it comes, in the vendor's own type: audio (`mp3`,
  `opus`, `aac`, `flac`, `wav`, `pcm`), SSE for `stream_format: "sse"`,
  or the vendor's own JSON (Mistral answers `{"audio_data": base64}`).
  `input` and `instructions` are masked as your redaction settings say;
  the answer is audio, so a masked value is read aloud as its
  placeholder.
- A talk by voice (`/v1/realtime?model=…`, a WebSocket) takes OpenAI's
  realtime events, its `model` a magpie id such as
  `openai/gpt-realtime-2.1` or a realtime model of Alibaba's DashScope.
  Events go both ways as they came, their text masked as your redaction
  settings say and the audio not.
  Volcengine's full-duplex voice (Seeduplex) goes the same way with a key
  of its speech console: add a provider with the address
  `https://openspeech.bytedance.com/api/v3`, that key and the model
  `1.2.6.1`, and open `/v1/realtime?model=<provider>/1.2.6.1`. The client
  sends the events Volcengine documents, `session.create` first, and a
  gateway key in place of the vendor's. Volcengine's page on it names no
  token count, so its tokens may be missing from the usage log.
- Every reply names who answered in `X-Magpie-Provider` (the provider)
  and `X-Magpie-Model` (`provider/model`), and so does the usage log. A
  conversation's reply, a stream too, also says its route's id in
  `X-Magpie-Route`: once the reply is over,
  `GET /v1/magpie/usage/requests?period=last:24h&route=<id>` has a row for
  each of its tries, with its tokens and its `cost` in US dollars
  (`priced` is false when no price is known), and
  `GET /v1/magpie/route?id=<id>` the tries themselves. A
  caller with a gateway key, or from another computer, isn't told: its
  replies carry none of the three, nor a vendor's names for your organization or
  account (`Openai-Organization`, `Anthropic-Organization-Id`). Its
  `/v1/models` gives each model in the fields clients read alone (`id`,
  `object`, `created`, `owned_by`, `display_name` and `name`, the window, reply
  limit, reasoning levels, modalities, tools and `pricing`), without
  magpie's own (`magpie_label`, `magpie_via`, `native_endpoints`,
  `service_tiers` and the rest).
- The `model` in a reply is the one the agent asked for, even when the
  request went out under another name (a routing group's member, an alias, a
  fallback). Settings › Models › Replies › *Model name in replies* changes it
  for every agent, routing groups included: *The model asked for* (the
  group, alias or `provider/model` in the request; a reply the vendor already
  gave that name keeps the vendor's), *The member that answered*
  (`workbuddy/glm-5.3-flash`) or *The vendor's own name*
  (`glm-5.3-flash-202606`). A request can pick for itself with the header
  `X-Magpie-Response-Model: asked`, `member` or `vendor`.

Anything with a base-URL setting can use it:

| Tool speaks | Base URL                   | Environment                                   |
| ----------- | -------------------------- | --------------------------------------------- |
| OpenAI      | `http://127.0.0.1:3425/v1` | `OPENAI_BASE_URL`, `OPENAI_API_KEY=magpie`      |
| Anthropic   | `http://127.0.0.1:3425`    | `ANTHROPIC_BASE_URL`, `ANTHROPIC_API_KEY=magpie` |
| Gemini      | `http://127.0.0.1:3425`    | `GOOGLE_GEMINI_BASE_URL`, `GEMINI_API_KEY=magpie` |

An optional `X-Magpie-Account: <account>` header (the account's email
or login, or its id on the Routing page) pins a request to one account of a
subscription with several: only it is tried, and an unknown account, one
whose plan lacks the model, or one resting is an error rather than another
account's reply. The header is not sent on to the vendor. A header value is
ASCII, so an account named in other letters (`北冥`) is sent percent-encoded
(`X-Magpie-Account: %E5%8C%97%E5%86%A5`, JavaScript's `encodeURIComponent`);
magpie decodes it, and a value that isn't such an encoding is the name as
written.

`GET /v1/magpie/accounts` lists the accounts and API keys of every
provider, those whose vendor tells no quota included, by identifiers only:
`provider`, `id` (a signed-in account's login id, a key's fingerprint,
never the key), `kind` (`account` or `key`), `label`, `user`, `plan`, `on`
and `pin`, `"<provider>/<id>"`. `?provider=<id>` lists one provider's.
`X-Magpie-Account: <pin>` (or the id alone) pins a request to that
account or key, one turned off (`on: false`) too: it is sent that request
alone, routing still leaves it out, and its failure rests nothing. A
gateway key held to models, accounts or limits is told 403 for one that
is off. `?models=1` adds each one's `models`: the id of every
model it can be asked for, its provider's whole list (not the first 24
agents are offered of a provider with no picks), less a model the user
keeps off that account and one on none of the provider's APIs. Each is
asked as `<provider>/<id>`, offered to agents or not. `?models=full`
gives the same models as `/v1/models`' rows instead of ids, built by the
same code: `id` (`<provider>/<id>`), `display_name` and `name`, `reasoning_levels`,
`context_window`, `max_output_tokens`, `modalities`, `pricing`,
`magpie_label` and the rest. It is asked as
`/v1/magpie/quotas` is: this machine, or another with a key of a gateway
shared on the local network; a read-only
key may read it, and a key held to a budget, models or accounts only when
its owner lets it be told quotas, and then only of the accounts it may
use.

A status bar can show where a turn went before its first token arrives:
send `X-Magpie-Session: <id>` with the requests (an agent's own session
header, such as Pi's or Claude Code's, works too) and read
`GET /v1/magpie/route?session=<id>`. It answers the session's latest
request as routing has it so far — `asked` (the model the agent named),
`group`, `rule` (the group's rule that matched, and `rule.pick`, the
effort its decision model picked), `model` and `effort` (the member being
tried now, as `provider/model`, and the reasoning it was sent at), and
`tries`, one per member tried, each failed one a fallback with its `fail`
— then `done`, `status` and `served` once the reply is over; `route` is
`null` before the session has one. The route appears once routing has
decided, before the vendor is asked. `after=<seq>&wait=<seconds>` (up to 60)
holds the answer until the route changes past the `seq` of the last one,
so a UI can follow a turn with one request at a time. Only the session
named is told; like `/v1/magpie/quotas`, it answers this machine, and
another only with the key of a gateway shared on the local network. A key
held to a budget, to some models or to some accounts is told the routes of
its own requests alone: another key's session answers `route: null`.

To see why one request went where it did (#10922), take its `route_id` from
`GET /v1/magpie/usage/requests`, `magpie usage --csv` or `usage.jsonl` and
ask `GET /v1/magpie/route?id=<route id>`, or run `magpie route <route id>`
(`--json` for the same object). Requests are found while Routing's history
keeps their day; `&at=<unix seconds>`, when it was, only makes an old one
quicker to find, and one no longer kept is a 404. `route` is as above, with:

- `order`: every account, key or provider it could go to, in the order they
  were to be tried, each with `account` (its pin, `<provider>/<id>`, as
  `/v1/magpie/accounts` lists it), `used` (the percent of its allowance used,
  when the vendor said), `fallback`, and `rest` when it was sitting out a
  failure as the request came (`why`, `until`, `status`, `failures`);
- `left`: those left out, each with `why`: `no_credits`, `usage_unread`,
  `budget`, `spend_cap`, `spend_unread` (what it spent of either can't be
  read), `usage_cap`, `usage_pace` (ahead of the pace it is kept to),
  `model_off`, `not_allowed` (not for the gateway key, agent or group that
  asked), `no_stand_in`, `context_window`, `not_listed` or `other`;
- each try's `account`, `error`, `ttft_ms`, `wire` and the `rest` it
  brought on;
- `affinity`: whether the conversation was `kept` on who answered it last,
  and `why`;
- where the time went: `sent_ms` (until the answering request was sent), and
  in it `queued_ms`, `retried_ms`, `own_ms` (magpie's own) and `masking_ms`.

`&redact=1` leaves out who each account and key is and masks emails, phone
numbers, keys, public IP addresses and the user's name in a path, in an
error, a name or an id alike; `magpie route` does so unless it is given
`--accounts`. The names of providers, groups and models stay: look it over
before others read it. A key held to a budget, models or accounts is told its
own requests' tries, and nothing of the accounts.

To show the one in use without a session, `GET /v1/magpie/quotas` (and
`magpie quota --json`, the same list) has `lastServedAt` on each
subscription account, plan and key that answered a request through the
gateway in the last 30 days, and `last: true` on the latest. It is kept
in `served.json` beside `providers.json`, so a restart keeps it.

To show what is left of a model's allowance (#9883), match the model to
its accounts, then each account to its entry in `/v1/magpie/quotas` by
`pin`. Every entry that is one account or key of this computer's has
`pin`, the same `"<provider>/<id>"` as `/v1/magpie/accounts` lists and
`X-Magpie-Account` takes. For a `/v1/models` row, take the accounts of
`GET /v1/magpie/accounts?models=1` that are `on`, whose `provider` is the
row's `owned_by` and whose `models` hold the rest of its `id`:

```
GET /v1/models               → {"id":"codex/gpt-5.5","owned_by":"codex",…}
GET /v1/magpie/accounts?models=1
  → {"provider":"codex","id":"acct-1","pin":"codex/acct-1","kind":"account",
     "user":"a@example.com","plan":"plus","on":true,"models":["gpt-5.5",…]}
GET /v1/magpie/quotas?kept=1
  → {"provider":"codex","kind":"subscription","user":"a@example.com",
     "pin":"codex/acct-1","windows":[{"name":"5 hours","used":38,"remaining":62,
     "resetsAt":"2026-12-12T15:00:00Z"},{"name":"Weekly","used":59,…}]}
```

One such account: its entry's `windows` (`used`, `remaining` in percent,
`resetsAt`) or `balance` is the model's allowance. Several: routing picks
among them for each request, so the model has no one allowance; list each
account's, or send `X-Magpie-Account: <pin>` and show that account's
alone. The accounts are known before the first request; `lastServedAt`
only says which answered last. Show none for a routing group's name
(`group/…`, `auto/…`, the user's groups), a key's alias or a bare id
(which aren't `<provider>/<model>`), a model no account that is on lists,
and an account no entry has the `pin` of (a remote magpie's card, a card
two accounts go by). A key held to accounts is told only those of the
accounts it may use, and none until its owner lets it see quotas (403
`gateway_key_held`, `magpie gateway-key quotas <id> on`).

Each subscription window there also has the Usage page's whole-window
estimate (#2333): `holds` (`tokens`, `cost` at API list prices, `priced`)
reckoned from magpie's own calls through the account since the window
began, over the share used. Where it can't be told honestly, `holdsWhy`
says why instead: `low` (under 5% used), `clock` (no reset clock), `span`
(a reset clock but no length, so no known start), `log`
(the window began before magpie's log), `none` (nothing routed in it) or
`credits` (a call in it may have been paid from credits). A window with
neither is one no whole is told for: a pool, a family, money, or a card
with a balance or read on another computer.

`GET /v1/magpie/quotas?kept=1` answers the same list from what magpie last
read, asking no vendor and never waiting for a read, for something that asks
often; `&holds=0` leaves out each window's whole (`holds`, `spend`), a pass
over the usage log that a status line doesn't show. `magpie statusline` is built on it for Claude Code's status line
(#1997): Claude Code runs it on every message with the session's JSON on
stdin, and it prints one line, the model the session's latest turn went to
(from `/v1/magpie/route`), then each subscription and plan with its windows'
use, `*` on the one that answered last:
`→ claude/claude-opus-5-5 | claude a@example.com* 5h 62% 7d 41% | claude B 5h 8% 7d 30%`.
The accounts that answered through the gateway in the last 30 days are
shown, every one when none has; `magpie statusline claude` (a provider, or
an account's email, login or name) keeps only those. It works however Claude
Code signs in to the gateway, unlike the `anthropic-ratelimit-*` headers,
which Claude Code reads only while signed in to claude.ai. The status
line square on Claude Code's row in the Agents page (or `magpie claude
statusline on`) turns it on: it writes `statusLine` in
`~/.claude/settings.json` to run this magpie by its full path
(`"statusLine": {"type": "command", "command": "/Applications/Magpie.app/Contents/MacOS/magpie statusline"}`),
and off, or Disconnect, takes out only a status line that runs
`magpie statusline`. A status line of the user's own (claude-hud, a script)
is never written over: the square isn't shown while one is there, and on is
refused. Claude Code runs a changed status line in its open sessions too,
so nothing needs a restart. It is offered for Claude Code on this computer,
not in a WSL distro. With the gateway not running it prints an empty line.

Claude Code on another computer than magpie (magpie in Docker, on a server)
can't be switched on from the square: magpie can't write that computer's
settings.json, and the command would name a binary inside the container.
`GET` or `POST /v1/magpie/statusline` answers the same line as plain text, so
that computer needs only curl. The optional `?session=<id>` (or, in a POST,
the `session_id` of the JSON Claude Code sends on stdin) adds the model like
`/v1/magpie/route`, and `?only=` (comma separated, repeatable) keeps the
accounts as `magpie statusline claude` does. A caller that isn't this
computer needs a gateway key, a read-only one included (it gets the windows
without the model). A key held to a budget, models or accounts is refused
it (403 `gateway_key_held`) until its owner turns on Quotas for the key
(below); it then sees the accounts it may use of each provider whose every
model it may use, so a key held to `claude/*` gets
`claude <account> 5h 12% 7d 33%` and no other provider's. `?format=json`
answers the same as JSON for a status line that draws its own (claude-hud):
`text` the line, `model` the session's, and `accounts` the cards it shows,
each in `/v1/magpie/quotas`' shape (`windows[].used`, `resetsAt`). On the
computer Claude Code runs on:
`"statusLine": {"type": "command", "command": "curl -fsS -m 1 -H 'Authorization: Bearer <gateway key>' --data-binary @- http://<host>:3425/v1/magpie/statusline || true"}`.
`magpie web` shows this command with its own address under Settings → About.

Codex's TUI has a footer of the same kind from 0.171.0-alpha.12 on: a
status line provider, a stdio MCP server whose tool says it draws one.
`magpie statusline --codex` is that server. Codex reads it about once a
second and passes the thread's id; it answers the model the thread's latest
turn went to, then the account of that provider that answered last, with
its windows, or a relay key's balance:
`→ relay/glm-5  relay $4.20`, or `→ codex/gpt-5.5  codex me@example.com 5h 37% 7d 12%`.
With no route it shows the account that answered last of all, and with the
gateway not running it shows nothing. It is off until the status line square
on Codex's row (or `magpie codex statusline on`) turns it on. That writes
three things into `~/.codex/config.toml`: `[features] tui_extensions_statusline = true`,
`[mcp_servers.quota_line]` running this magpie by its full path with
`args = ["statusline", "--codex"]` and `env_vars = ["MAGPIE_ADDR"]` (Codex hands a server only a few variables of its own), and
`[tui] status_line_provider = { server = "quota_line", tool = "statusline" }`.
Off, or Disconnect, takes out only those, and the flag only when magpie
wrote it. The square isn't offered while the user has a provider of their
own picked, a `quota_line` server of their own or the flag turned off. It
is also not offered until a Codex CLI here is 0.171.0-alpha.12 or newer:
0.170.0 accepts the keys and draws nothing. Codex lists the server's tool
to the model like any MCP tool's. Its name and description say only what it
shows. The Codex app has no such footer.

`magpie heap [<file>]` is for a report of magpie holding too much memory: a
macOS `sample` of the app shows Go's frames as `???`. It asks the running
magpie that serves the gateway (the app, the menu bar, `magpie serve` or
`magpie web`) for `GET /v1/magpie/heap`, a Go heap profile taken after a
collection (`runtime/pprof`'s `heap`, gzipped protobuf, which
`go tool pprof` reads), and writes it to `<file>`, else
`magpie-heap-<date>-<time>.pb.gz` in the working folder, never over a file
there. It prints the file and the runtime's numbers the gateway sends in
`X-Magpie-Heap-Stats`: the process, `HeapAlloc` (and what is live after the
collection), `HeapInuse`, `HeapSys`, `StackSys`, `Sys` (all Go took from
the system; a footprint far above it is outside Go, such as the webview),
`samples` (the stacks Go keeps to write this profile; it samples once in
1 MB, at most 20 frames a stack), `NumGC` and the goroutine count. The
route answers only a program on this computer calling it as `localhost` or
a loopback address: another machine,
a proxy's or tunnel's client, any request with a browser's marks (an
Origin, listed or not, `null`, `Sec-Fetch-*`, a `Mozilla/` user agent) and
any other `Host` are refused 403, with a gateway key too. With
`MAGPIE_ADDR` on an address that isn't loopback, the call isn't from
loopback, so it is refused as well.

`magpie cpu [<file>] [--seconds N]` is for a report of magpie using too
much CPU (@LeiCheng42 on X, while Codex ran). It asks the same running
magpie for `GET /v1/magpie/cpu?seconds=N`, a Go CPU profile recorded for
30 seconds, or N from 5 to 120 (`runtime/pprof`'s CPU profile, gzipped
protobuf, which `go tool pprof` reads). While it records, use magpie as
you do when it is busy, such as running Codex: the gateway goes on serving
every other call, and the profile is of that. It writes the profile to
`<file>`, else `magpie-cpu-<date>-<time>.pb.gz` in the working folder,
and refuses a file that is there before it records, not after. It prints
the file and the numbers the gateway sends in `X-Magpie-CPU-Stats`: the
process, the CPU time it used over the seconds recorded (user and system,
as the system counts it, with the share of one core) and since it started,
its cores and `GOMAXPROCS`, and the goroutine count. Go records one CPU
profile at a time, so a second `magpie cpu` while one records is refused
409; one whose caller hangs up stops recording. The route answers the same
callers as `/v1/magpie/heap`, and refuses the same ones 403.

`magpie goroutines [<file>]` is for a report of magpie stuck at something
while it goes on running, such as an app that kept an old partner list for
days (#3362): killing it to look would end what was stuck. It asks the same
running magpie for `GET /v1/magpie/goroutines`, every goroutine's stack as
text (`runtime/pprof`'s `goroutine` profile at debug 2, the form a crash
prints): each goroutine's state and how long it has waited
(`[select, 4320 minutes]`), its frames with source lines, and who started
it. Arguments are printed as numbers, never what they point at, so it holds
no keys or messages. Nothing is stopped. It writes the dump to `<file>`,
else `magpie-goroutines-<date>-<time>.txt` in the working folder, never
over a file there, and prints the file and the process the gateway names in
`X-Magpie-Goroutine-Stats` (its id, program, version, uptime and goroutine
count). The route answers the same callers as `/v1/magpie/heap`, and
refuses the same ones 403. It answers ahead of everything else a request
passes through first (the allow list, which reads settings.json under its
lock, and the catalog and file holds), so it still answers when those, or
`/v1/models` and agents' requests behind them, are stuck, and the dump
names who holds them.

The app doesn't put `magpie` on a terminal's PATH unless Settings →
Command line is used to put it there; until then, run the app's own
program, which takes every command. On macOS:
`/Applications/magpie.app/Contents/MacOS/magpie goroutines`. On Windows,
in PowerShell, the app as it last started (it records its path for
`start magpie`):
`& (Get-ItemPropertyValue 'HKCU:\Software\Microsoft\Windows\CurrentVersion\App Paths\magpie.exe' '(default)') goroutines | Out-Host`.
`| Out-Host` has PowerShell wait for the app's program, which is built
without a console of its own, and print what it says. The same goes for
`magpie heap` and `magpie cpu`. A portable copy (a `.portable` file or
a `data` folder beside it) records no path, and a copy moved since its
last start leaves the old one: run the program where it is, such as
`& "$HOME\Downloads\magpie-windows-amd64.exe" goroutines | Out-Host`.

`magpie log [--path] [-n N] [-f]` says where magpie's logs are. The app
(its window, the menu bar or tray icon and the panel, opened from the
Finder, the Dock, the Start menu or a terminal) writes what it logs to
`app.log` as well as to stderr: `~/Library/Logs/magpie/app.log` on macOS,
`%LOCALAPPDATA%\magpie\logs\app.log` on Windows,
`$XDG_STATE_HOME/magpie/app.log` (`~/.local/state/magpie/app.log`) on Linux
and the BSDs, and `logs/app.log` in a portable magpie's data folder. A
panic's trace goes there too. At 5 MiB it becomes `app.old.log`, over the
one before, so two files are kept at most. The file is readable by your
user only, and what looks like a key or token is masked in it, though
nothing magpie logs is meant to carry one. Settings › About › Log has its
path and an Open that shows its folder. `magpie log` prints its path, the
older file when there is one, the service's log when `magpie daemon` is
installed and the log of a gateway `magpie tui` left running; `--path`
prints the app's alone, `-n N` its last N lines and `-f` follows it,
across a rotation, until Ctrl+C. `magpie serve`, `magpie web` and the TUI
write no `app.log`: their log is the terminal's, or the service's.

`magpie doctor [--json] [--accounts] [--addr host:port]` says what of this
computer's magpie doesn't work, and why (#10922). It writes no file, asks no
model and reads no usage or model list again:

- `gateway`: whether magpie answers there, its version, or what holds the port;
- `reach`: whether each provider's address takes a connection, by the proxy a
  request to it would take. The connection is closed before a request is put
  on it. A provider whose requests its plugin or Claude Code makes is
  `unknown`;
- `accounts`: each provider's accounts and keys that are on, and for one that
  can't serve now why and until when, by what magpie last read. One resting
  or used up while another can serve is no problem;
- `models`: every listed model and routing group, a problem when nobody is
  left to serve it, its fallbacks included, and the members and picks that
  lead nowhere any more;
- `agents`: what the Agents page says of each connected agent: what keeps it
  off what magpie set, or its copies still running on older models;
- `effort`: a reasoning level a model is listed with and wouldn't be sent at,
  worked out and not asked;
- `usage`: whether `usage.jsonl` can be written, and what its disk has left;
- `config`: a fingerprint of the setup, the same until the setup changes, so
  two reports can be told apart. It says what it covers; a changed key, an
  account's name or a sign-in doesn't change it.

Each finding's `state` is `ok`, `problem` or `unknown`; what can't be told is
`unknown` and never counted as fine. The exit code is 0 when nothing is
wrong, 1 when something is, and 2 when the running magpie couldn't be asked.
With no magpie running, that is the problem, and only the usage log is
checked beside it. Accounts and keys are told by their id, and emails, phone
numbers, keys, public IP addresses and your name in a path are masked, in
`--json` as well; `--accounts` names them. Your providers' names and
addresses are shown, a private relay's or an office host's too: look it over
before you post it.

A gateway key held to a budget, to some models or to some accounts is told
none of this magpie's accounts (#1981): `/v1/magpie/quotas`,
`/v1/magpie/quotas/history`, `/v1/magpie/quotas/cards`,
`POST /v1/magpie/quotas/refresh` and `/v1/magpie/concurrency` answer it
403 with `"code": "gateway_key_held"`, from this machine or another. It
reads its own limit from `GET /v1/magpie/limit`. Another magpie that uses
such a key shows only that key's own card.

Its owner can let such a key be told the quotas of what it may use
(#2216): the **Quotas** badge on the key's row (on hover, or in the
row's **⋯** where it doesn't fit; it reads *Quotas shown* while on), or
`magpie gateway-key quotas <id> on` (`off` again, or no argument to see
which). The four quota routes then tell it
the cards of the accounts and keys that serve a model it may use, by
the model's id or through a routing group it may use (a key held to one
model is told the cards of the accounts that serve that model, and of no
other provider; one held to a group, only those of the accounts the
group sends it on), and of those only the accounts and keys it may use,
account names and balances included. A
card it isn't told is refused a refresh (403 `gateway_key_held`), and a
refresh that names none reads again only the cards it is told. A key
told none of the cards is answered `/v1/magpie/quotas/cards` 403
`gateway_key_held` as before, so another magpie shows its own card, not
that nothing was read. The status line (`/v1/magpie/statusline`) is told
the same cards. `/v1/magpie/concurrency` and `/v1/magpie/usage` still
refuse it.

A Codex account's rate-limit reset can be used through the gateway as
the Usage page's **Use a reset** does (#3850, the same code):
`POST /v1/magpie/quotas/codex-reset?user=<email>` spends one of that
account's resets (`&credit=<id>` one of its `resets.each`, else the one
that runs out first) and answers `{"code": "reset", "windows": 2}`, or
`no_credit` or `nothing_to_reset` with nothing spent. It can't be
undone, so it takes an enabled gateway key with full access, from this
computer too: a request without a key is refused 401 even on loopback, a
browser page or app the gateway otherwise lets in there (Origin `null`, an
app's scheme, a `*.localhost` page) included; a read-only key 403
`gateway_key_read_only`; a key held to a budget, models or accounts 403
`gateway_key_held`, whether or not it is told quotas, and so is a
short-lived key, held to anything or not. The account is
always named (400 without `user`). A second ask for the same account
while one is out is answered 409. Another magpie's Codex card uses this,
and so can an app reading `/v1/magpie/quotas/cards`, such as a DSH
provider plugin, with a key of full access.

When magpie updates, every Remote magpie it uses that runs an older
release is asked to update too: `POST /v1/magpie/update?version=<v>`,
sent with the provider's key a little after start and every hour, at most
once in six hours for a version. Nothing is set up for it. The remote
updates as its own automatic update would (the app restarts into the new
version once nothing is in flight; `magpie serve` puts it in where it runs
from and restarts once idle), or answers why it doesn't: `current`,
`off` (automatic updates or downloads are off there), or `unsupported`
with `why` `container`, `package` (with `manager` and `command`),
`not-writable` or `source`. The provider's row says what came of it. With
automatic updates off here, or a build that isn't a release, nothing is
asked. Like the Codex reset, it takes an enabled gateway key with full
access, from this computer too, and never answers a browser page: a
read-only key is refused 403 `gateway_key_read_only`, and a held or a
short-lived key 403 `gateway_key_held`.

A Remote magpie can also be pushed its update from here, for a computer
whose own link to GitHub is poor: a saved Remote magpie's editor shows
Update, with the version it runs and the one out, and Push update, while
it is behind and can take one. This magpie downloads the release file
for that computer's system (or sends its own copy) with the release's
signed checksums and signature, `POST /v1/magpie/update-push`, and the
remote checks it as its own download: the signature against its
built-in key, the checksum, a version newer than its own and the file it
installs from. It refuses anything else with the reason, which the
editor shows, and restarts into the update once nothing is in flight. It
takes the same key as the ask above. A container, a package manager's
copy, a folder it can't write and a build from source take no push.

An app of your own can read the Usage page's numbers too.
`GET /v1/magpie/usage?period=<period>` is the gateway summary,
the same JSON as the window's `/api/usage` (`path` is left out for another
machine), with every session in `sessions` where the window's lists the
top 100 by tokens; `sessionCount` is how many there are. It counts calls
that went through magpie alone, not the agents' own calls read from their
session files. The complete request ledger is `GET
/v1/magpie/usage/requests`. With `period=<period>&limit=1`, its `total`,
`by.agent`, `through` and `direct` still cover every matching request,
including the session-file calls, while `rows` holds one row. Without
`limit=1`, the same route returns the rows a page at a time (`offset`,
`limit` up to 500), with the same filters as the Requests log:
`period`, `day`, `agent`, `provider`, `model`, `account`, `callerKey`,
`purpose`, `failed`, `retried`, `q`, `via`, `computer`. `callerKey=none`
keeps the calls no gateway key made, and `by.callerKey` splits the page's
calls by key, `none` among them (#2521). The summary takes `agent`,
`callerKey`, `model`, `provider`, `account`, `purpose` and `computer` too,
and every filter given is kept together on both routes (#10921):
`?agent=infinitary&callerKey=<id>` is one host's calls when every host
reports as one agent. `agent`, `model` and `provider` may be given more
than once (`agent=a&agent=b`) for any of them; an agent may be named as its
app shows it (`Infinitary`). What was said in a call is not in either.
While magpie can't read its usage log, or an archived part of it, both
carry `unread`, that file (only `usage log` for another machine): calls may
be missing from what they count until it can be read again (#11204).

Both say how much of the prompt was read from the cache as
`cache_hit_rate`, a fraction from 0 to 1, on the whole reply and on each
group of the summary (by agent, model, provider, account and gateway key):

    cache_read / (input + cache_read + cache_write - cache_unknown)

the same rate the Usage page's Cache hit rate shows and `magpie usage`
prints as `cache hit`. magpie records `input` as the prompt's tokens that
were neither read from nor written to the cache, for every vendor, so the
three together are the whole prompt; `cache_read / (input + cache_read)`
would leave the tokens written to the cache out of it. `cache_unknown` is
the prompt of calls with no cache to count, left out of both sides: those
whose vendor didn't say what it cached (Kiro), and embeddings, reranking,
decisions, images, videos, transcriptions and speech, which no vendor
caches (#12099). A decision is known by its model (Jev, Clef) or by
`/v1/decisions`. `cache_hit_rate` is missing when nothing else is left
(#10921).

A period is `today`, `7d`, `30d` or `all`, which begin at a local
midnight; days picked as `YYYY-MM-DD..YYYY-MM-DD` (either end may name its
minute, `YYYY-MM-DDTHH:MM`); or a window ending now, `last:<duration>`
(`last:24h`, `last:90m`). No `period` is `30d`. A parameter either route
doesn't take, or a value it can't read, is answered 400
(`invalid_request_error`, `code` `invalid_parameter`) with the parameter in
`param` and the way to write it in `message`, never as the 30-day default
(#10921): `period=1d` says `period=last:24h`, and
`failed`, `retried` and `stream` take `1`, `true`, `0` or `false`. Like `/v1/magpie/quotas`, they answer this machine, and another
only with a gateway key. A key held to a budget, to some models or to some
accounts is told its own calls alone: `/v1/magpie/usage` refuses it with a
403, and `/v1/magpie/usage/requests` keeps only its rows, filter lists and
share of the split by key.

A key can let the magpie on another computer show this one's usage (#6211):
**This computer's usage** in the key's menu, under **Advanced**, or
`magpie gateway-key usage <id> on` (`off` again, or no argument to see
which). It is off until its owner turns it on, and a sync or a restore never
does. A read-only or short-lived key, the sharing key and the Magpie Browser
extension's can't have it. The computer that has this magpie as a **Remote magpie** with that key then
lists it in **Usage** › **Requests** among the computers, with its requests
in the totals, and reads them only while that page is open; when this
computer is off, the last ones read stay, with the time they are from. A
request the other computer sent through this one is in both logs and counts
once, as the other computer's.

What it reads is `GET /v1/magpie/usage/days?from=&to=` (`YYYY-MM-DD`; the
last 31 days with neither, 90 days back at most): this computer's id and
name, and by day each request's time, agent, provider, model, kind,
reasoning level, service tier, tokens, durations, status, retries and cost.
Never the conversation, a folder or repository, a session, an account, a
key's name, a provider's address or an error's text: an app this magpie
knows only by its key's name is `other`, and a provider named by its
address is `Custom provider`. Requests that reached this computer through
another magpie aren't among them. Any other key is
answered 403 with `"code": "gateway_key_no_usage"`, and a web page is always
refused. The same permission adds to `GET /v1/magpie/plan` why and until
when a group member's accounts sit out.

To keep a ledger of your own from those requests (rdsaltbo on X, #6060),
read them as changes: `GET /v1/magpie/usage/requests?cursor=start&limit=500`
answers `rows`, `deleted`, `next_cursor` and `has_more`; read again with
`cursor=<next_cursor>` until `has_more` is `false`, keep the last
`next_cursor`, and poll with it. `cursor=now` gives the cursor of this
moment with no rows, to take only what comes after. Without `cursor` the
offset and `limit` read above are unchanged.

To be told each change as it happens instead of polling, ask for the
same read as a stream: `Accept: text/event-stream` (or `stream=1`), with
`cursor=<next_cursor>` (no cursor is `cursor=now`). Each `event: rows` is
one read, the same JSON as above, and its `id` is its `next_cursor`, so a
client that reconnects with `Last-Event-ID` goes on from there. A row is
sent once it is in the ledger, a request magpie turned away itself (a 404
for a model it doesn't know, which no route event tells) included; rows
read from the agents' session files come within 15 seconds, when an idle
stream is sent `event: heartbeat`. A cursor the feed refuses is answered
with the same 400 or 410 before the stream starts, and as `event: reset`
with that error after it, which ends the stream. It is told and ended as
the route events are: this machine, another only with a gateway key while
magpie is shared, a held key its own rows alone, and the stream ends when
its key is turned off or magpie stops being shared.

```sh
curl -N 'http://127.0.0.1:3425/v1/magpie/usage/requests?cursor=now' \
  -H 'Accept: text/event-stream'
```

- **Rows** are upserts by `id`. The `id` (`u_…`) is made of what the record
  itself says (when, whose, the ids below), never a token count, status,
  model name or price, so it is the same on every read and after a restart
  of magpie. A row magpie reads again with different figures (an agent's
  file mends its tokens, an error arrives) comes again with the same `id` and
  a higher `seq`: replace what you hold. `origin` says where the row is from:
  `gateway`, `session` (read from the agent's own file; the gateway never
  saw it), `reported` (`POST /v1/magpie/usage/requests`) or empty.
  Every row is one request, never a session or model total: there is no
  other granularity.
- **Original ids** are under `original_ids`, each only when the source gave
  it, and none is ever made up: `request_id` (the vendor's, or the one the
  agent recorded), `response_id` (a response object the agent recorded),
  `client_response_id` (the one the gateway sent its client, which can be
  magpie's own when it translated the reply), `message_id` (the agent's own
  message id, Claude Code's `msg_…`), `session_id` and `native_session_id`.
  A missing key is a missing id. Use them to deduplicate against another
  collector; use `id` to keep your own ledger idempotent. They are not
  interchangeable.
- **Deleted** are `{id, seq}` of rows that are no longer rows: a call read
  from an agent's file that the gateway turned out to have served (its own
  row, with another `id`, comes in `rows`), or one the user cleared. Drop
  them from your ledger, so a call is never counted twice. Reading with
  `cursor=start` lists the ledger as it is and no deleted ids.
- **A cursor** is opaque and tied to this magpie's feed
  (`usage-feed.jsonl` next to `usage.jsonl`), to the filters and key it was
  given with, and to the moment it was given: a page that was not committed
  is read again and gives the same rows, so rows may come twice and never
  fail to come. The feed finds a change by reading the whole ledger again, a
  call an agent's file brings late with an old time included, so `period`
  and `day` have no say in it; `agent`, `provider`, `model`, `account`,
  `callerKey`, `failed`, `retried`, `q`, `via` and `computer` narrow the rows
  (the cursor still passes the rows they leave out). Deleted ids are kept 30
  days. A cursor magpie can't resume from is refused, never answered with a
  gap: `400 cursor_invalid`, `400 cursor_filter_changed` (read again with
  `cursor=start` for new filters), `410 cursor_expired` (older than the
  deleted ids kept) and `410 cursor_reset` (the feed was lost or replaced).
  After a 410, read `cursor=start` and replace what you hold of the ledger.
  A price change does not make a row new: `cost` is magpie's price at the time
  of the read; keep the tokens, or the `cost` of a `reported` row.
- A key held to a budget, models or accounts gets its own rows and its own
  deleted ids, and a cursor given to another key is refused. `client_ip`
  is left out, as in the offset mode.

A row of a call the gateway served may tell four more things, in both
modes and in `usage.jsonl` (LoneFireBlossom on Discord, #6060). Each is
left out when it has nothing to say, and rows written before they came
have none of them:

- `usage_unknown: true`: the vendor answered (a status under 400) and its
  reply said no usage (a vendor that sends none, a stream cut before its
  usage event). Its `in`, `out` and cache figures are 0 because nobody
  counted them, not because the call was free; the Requests page shows
  them as a dash.
- `asked_effort`: the reasoning effort the request's body asked for, in its
  API's words (`reasoning_effort`, `reasoning.effort`, Anthropic's
  `output_config` effort or thinking budget as the nearest level), before a
  routing group or the model's own levels changed it. `effort` is still
  the one the model took. Codex's Persistent reads `persistent` in both
  here, in `/v1/magpie/route` and in `--csv`: the Responses API says it as
  `disabled`, the word `usage.jsonl` keeps. Any other API's `disabled` is
  given as it was said.
- `upstream_status`: the HTTP status of the vendor's reply to the
  request's last try, which may differ from `status`, what magpie
  answered its client (a fallback after a 500, a reply magpie rewrote).
- `request_type`: `stream` or `sync`, whether the client asked for a
  streamed reply.

What is in flight now, for a status bar such as SketchyBar (#2132):
`GET /v1/magpie/concurrency` answers `requests`, every agent request the
gateway is working on, whether or not any limit is set (those waiting for a
slot among them); `waiting`, how many of those wait for a slot under a
provider's or account's limit; and `tools`, Claude Code turns run through a
Claude subscription that wait on their caller's tool results, which are not
requests. Each is `0` when idle. `data` is each limited key's or account's
own count, empty when no limit is set. `active` lists those requests one
by one, oldest first, `[]` when idle: `id`, `agent`, `model` and
`provider` (once routed), `session` when the agent sends one, `started`
and `ms` since, and `phase` only where the gateway knows it: `slot`
waiting in a key's or account's queue, `rpm` waiting for room in the
minute or in its window of requests, `upstream` out at the vendor (sent, or
its reply streaming). No prompt, reply or key is in it. The read asks no
vendor and isn't counted itself, so it can be polled every second. It
answers as
`/v1/magpie/quotas` does: this machine, another only with a gateway key,
and never a held key.

Each request as it is routed, live, for a display that shows them
(#3387): `GET /v1/magpie/route-events/snapshot` answers `cursor`, `active`
and `routes`, the requests going now; then
`GET /v1/magpie/route-events?after=<cursor>` streams each change after that
cursor as server-sent events, one `route` event a change (`id` is its
cursor, `kind` what changed, `route` the request as it is now: `id`,
`time`, `agent`, `provider`, `model`, `attempt`, `fallback`, `phase`,
`status`, `failed`, `ms`, `ttft_ms`). A display replaces its request of
that `id` and drops it once `phase` is `done` or `dropped`. A 409
`snapshot_required`, an `event: reset`, a restart of magpie or a dropped
connection means: take a snapshot again. No session, account, key, folder,
prompt, reply or error text is in it. It answers as `/v1/magpie/usage`
does: this machine, another only with a gateway key while magpie is
shared, and never a held key. Give a display a read-only key,
`magpie gateway-key add Screen --read-only`, which can spend nothing. See
the [route event contract](subsystems/gateway-routing.md#route-events-for-a-display).

An app that calls its vendor itself, not through magpie, can report those
calls so the Usage page counts them: `POST /v1/magpie/usage/requests` with
`Content-Type: application/json`. The body is one record or an array of up
to 5000 (32 MiB at most), shaped like a `usage.jsonl` line:

```sh
curl -s http://127.0.0.1:3425/v1/magpie/usage/requests \
  -H 'Content-Type: application/json' \
  -d '[{"t":"2026-10-13T08:00:00Z","agent":"my-app","provider":"anthropic",
        "model":"claude-sonnet-4-6","in":1200,"out":340,"cache_read":9000,
        "cache_write":0,"ms":2400,"ttft_ms":610,"status":200,"rid":"req_01"}]'
```

- **Fields:** `t` (RFC 3339), `agent`, `provider`, `model` and `rid` are
  required. `in`, `out`, `cache_read`, `cache_write`, `cache_write_1h`,
  `reasoning`, `ms`, `ttft_ms`, `first_text_ms`, `flow_ms`, `status`,
  `cost` (USD), `effort`, `session` and `err` may be left out.
- **Account and key, as labels:** `providerAccount` (the account the app's
  call went out as) and `providerKeyName` (the name of the vendor key it
  went on) may be given, so the Usage page's Account filter and the rows'
  names find the call beside the gateway's own. They are labels only: a
  reported row spends from no account's windows, no provider budget and no
  gateway key. A key id is not taken.
- **Asked and answered:** `req` is the model the app asked for (an alias
  or a group of its own) and `served` the one its vendor's reply said
  answered (#3534); the Requests page shows them as the requested and
  served model. Each is kept as sent: left out, it is empty, never taken
  from `model`.
- **Speed:** the Requests page tells a reply's speed from `out`, `ms` and
  `ttft_ms` (ms from the request to the reply's first content: text,
  reasoning or a tool call). A reply that reasoned (`reasoning` above 0)
  is timed from its first text, so it tells a speed only with
  `first_text_ms` (ms from the request to its first text), which may not
  be before `ttft_ms` or after `ms`. `flow_ms` is how long the content
  took to come, from where the speed is timed: the time from a tenth of
  it to nine tenths, times 10/8 (at most `ms` × 10/8). A reply whose
  content came in under a quarter of its window, or whose window was under
  a second after a wait over four times longer, was held and let go in a
  burst, and tells no speed. Leave out what you don't know.
- **Pricing:** a record without `cost` is priced at magpie's prices for
  its provider and model.
- **Past times:** `t` is taken as given, however far back, so a history
  can be backfilled; it may not be before 2000-01-01T00:00:00Z or more
  than an hour ahead.
- **Repeats:** a `rid` already reported is skipped, after a restart too,
  so a batch can be sent again.
- **Refusals:** a bad record refuses the whole post with a 400 naming it,
  as `error.index` and `error.param` (`record 3: in: must not be
  negative`), and nothing is written.
- **The reply:** `{"accepted":1,"skipped":0,"records":[{"index":0,"rid":"req_01","status":"accepted"}]}`.
- **Showing:** reported rows carry `source: "reported"`, count in every
  total, and can be listed alone with `via=reported` (`reported` in the
  GET's reply has their totals).
- **Nothing live:** they never count against a gateway key's limit or a
  budget, a subscription window, an alert, a rate limit or routing.
- **Who may post:** the same as the GETs: this machine, or another with a
  gateway key. A web page needs a key even on this machine.

A row's `session` is the conversation it belongs to. A Claude Code
subagent's call keeps its parent conversation there and adds `subagent`,
its agent id (the `agentId` of its lines and its
`<session>/subagents/agent-<id>.jsonl` file), and `parent_agent`: the
subagent that started it (Claude Code's `x-claude-code-parent-agent-id`, or
the `parentAgentId` of the subagent's `.meta.json`); none when the main
conversation did.
Records written before these fields came have neither. Codex's sub-agents are told
apart by `kind` only.

`magpie quota refresh <provider> [<account>]` reads that card again, as its
refresh button on the Usage page does, and prints it alone; the other
vendors aren't asked. Name the account by its login or its alias, or write
`<provider>/<account>`. A second refresh of the same card within 30 seconds
asks nobody and prints what was read, saying so on stderr, so a status line
can run it in a loop. `--json` prints the card as `magpie quota --json` does,
with `readAt` (when it was read) and `error` (why it couldn't be).

With Skydive switched on in the app, `magpie quota` shows each ChatGPT
account's Skydive allowance after its Codex windows ("Skydive 7d 38%"), and
`--json` gives it as `skydive` on the account's card, apart from `windows`:

```
"skydive": {"user":"a@example.com","readAt":"2027-01-01T09:00:00Z","windows":[
  {"name":"7 days","used":38,"resetsAt":"2027-01-04T09:00:00Z","trial":true},
  {"name":"14 days","used":null}]}
```

`used` is null for a share ChatGPT didn't tell, and `unknown: true` with no
windows says that nothing is known. It is shown and nothing else: no
account rests, is passed over or is switched from for it.
`GET /v1/magpie/quotas` leaves it out.

`magpie quota wait <provider|account>` blocks until that subscription (any
of its accounts magpie has on) or that one account has allowance again — no
window that stops it used up — then exits 0, so a long task stopped by its
limit can go on unattended:

```sh
until codex exec "…"; do magpie quota wait codex || break; done
```

It reads the vendors itself, whether or not the gateway runs, and again
shortly after the soonest reset it knows (every 1 to 10 minutes; an
allowance it can't read is asked again less often each time), saying on
stderr what it waits for and until when. Name an account by its email or
login, or as `<provider>/<account>` when two subscriptions share it.
`--timeout 6h` exits 1 if it passes first, `--quiet` says nothing; an
unknown name exits 2 and Ctrl+C 130.

A ChatGPT account that holds credits keeps answering once a usage window is
used up: the vendor spends the credits, so a task goes on. That is the
default. `magpie quota credits <account> off` (or *Use credits* on the
account's Usage card) turns it off for that account: once magpie's latest
reading of its windows, refreshed about every minute, shows one used up,
the gateway holds it as used up till the window renews, and requests go to
the other accounts, groups and fallbacks; with none left, the request gets a
429 saying why, and that the account still has credits when it does, unless
the account spends its resets by itself and its week is used up, when a
reset is spent first. `magpie quota credits <account> last` (or *Only after
everything else* under *Use credits*) keeps the credits but spends them
last: once a window is used up, the account is tried after every other
account, key and fallback that isn't on its credits, so the order goes
subscription, then API key, then the credits.
`magpie quota credits <account> first` (or *Before moving to another
account* under *Use credits*, on the Usage card or under the account's ⋯
in its provider's editor) spends them before moving on: by default magpie
sends requests to an account with room once one is nearly used up, and
signs Codex in to it; with first, while the account holds credits, it keeps
its place in the order and Codex stays signed in to it. First and last are
one or the other. `magpie quota credits` lists the accounts set not to
spend them and those that spend them first or last, `magpie quota credits
<account>` says one's. Off and last change the gateway's routing only,
never the account Codex is signed in to. The credits an account holds show beside its windows in `magpie quota`,
`magpie accounts`, the Usage page and the menu bar panel.

Open Design bills a request to the account's wallet once a plan window is
used up. magpie doesn't spend that wallet unless you let it: by default an
Open Design account with a window used up, by magpie's latest reading, is
held till the window renews, even when it is the only account or every
account is used up, and the request goes to the other accounts, groups and
fallbacks, or gets a 429 saying why. *Use wallet balance* on the account's
Usage card or menu bar card (off by default) lets that account spend it.

An account can have a name of your own, for telling apart seats the vendor
names alike (a team's GLM seats under masked emails): click the account's
name in its provider's editor, or `magpie accounts alias <agent> <email>
<name>` (`--clear` takes it off). The name is magpie's, kept in
providers.json; the vendor's or plugin's sign-in is never written to. It
shows on the account's Usage card, in the menu bar, in `magpie accounts`,
`magpie quota` and `GET /v1/magpie/quotas` (`alias`). The name picks the
account wherever its email does: `magpie accounts switch claude Work`,
`forget`, `alias`, `provider pool <id> --accounts` and `provider
account-cap`. magpie refuses a name two accounts have, or one that is
another account's email, rather than pick one by guess; `next` after
`switch` is always the next account (see above). A GLM Coding Plan
seat added both as a key and as a signed-in ZCode account is shown once, on
the account's card (two cards would count its allowance twice); that card
is then named for the key's provider until you name it yourself, and says
so (`seat`). Once the two are found to be one seat, a failed read of either
doesn't bring the key's card back: only the account signed out, or windows
that no longer agree, do.

The Usage page's cards and the menu bar panel's *Allowances* tab are in one
order: drag a card's logo on the Usage page (or Alt+arrow keys on it), or
press *Arrange* at the foot of the panel's tab and move the rows there. The
same *Arrange* hides a subscription from the panel's tab (*Hide*, *Show*
puts it back), and the tab's foot says how many are hidden. Hiding is the
panel's only: routing, caps, the Usage page and the menu bar's own cells
still have it, and a menu bar cell for it still opens its card. A card or
quota row hidden on the Usage page (its card's *Hide from Overview*) is left
out of the panel's tab too, and of `magpie tui`'s Usage page; a
subscription hidden there whole shows as hidden in the panel's *Arrange*,
whose *Show* brings it back on the Usage page too. Both are
kept in magpie's settings (`usageOrder`, `panelUsageHidden`). Which
allowances the menu bar itself shows beside its icon is picked in Settings.
The same list has *Tokens and cost today* and *Tokens and cost, last 7
days*: every agent's requests as the Usage page's Requests tab sums them,
the agents' own session-file calls among them, all their tokens (input,
output and cache, marked Σ) over the cost in your currency (`usage:today`,
`usage:7d` in `trayUsages`); the tooltip splits the tokens into in, out and
cached. Clicked, one opens the Requests tab at that period.

The *Gateway* tab in the app has this as copy buttons and ready-made
snippets (shell, curl, Python, Node) for each API, the list of model ids,
and the recent calls; `MAGPIE_DEBUG=1` logs every call to the terminal.

**Claude Code** gets `ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN` and the
model variables in the `env` block of `settings.json`; picking a native
model (`opus`, `sonnet`…) removes them and restores whatever was there.
A key in `ANTHROPIC_AUTH_TOKEN` signs Claude Code out of claude.ai while it
runs through magpie: claude.ai's plan limits in `/usage`, its connectors,
voice and `/teleport` are off. Set its sign-in to claude.ai to keep that
login: magpie writes the token empty, Claude Code sends magpie its claude.ai
sign-in, and magpie never passes it on (nor its `oauth-2025-04-20` beta). A
provider that refuses magpie's own key is then reported to Claude Code as
a 502, not as its sign-in refused, so Claude Code doesn't log out. Remote
Control and ultrareview stay off: Claude Code has them only on Anthropic's
own address. The choice is offered where the gateway takes any key, so not
from a WSL distro under NAT while magpie is shared on the network.

**Codex** gets a `[model_providers.magpie]` table, `model_catalog_json`
pointing at `~/.codex/magpie-models.json` (written from the catalog, so the
models show in Codex's own list) and a valid `model`/`effort`; picking a
native model or disconnecting removes `model_provider` and the catalog. The
`[model_providers.magpie]` table stays, so a thread started on magpie can
still be opened. Codex won't load its config at all when `model_provider =
"magpie"` has no table ("Model provider `magpie` not found"). If another
tool leaves that state behind, magpie writes the table back the next time
it syncs. Signed in to ChatGPT (the sign-in field's default), Codex keeps
its own provider and sign-in, and magpie's models join its list through
`openai_base_url`. magpie becomes Codex's provider then only while the
Codex app holds the account: OpenAI no longer allows it and it has no
credits left, except a workspace account still within its overage. The
app sends nothing for a held account, so magpie steps in, and it steps
back once the account has room again. A window at 100% with credits left
doesn't count: Codex stays signed in and keeps sending on those. Your
ChatGPT sign-in is never touched.
Codex reads its model list at start-up, so restart it after a switch.

**OpenCode, Pi, Crush** get a `magpie` provider entry and `magpie/provider/model`.

**Gemini CLI** switches `auth` between API key, Google account and Vertex;
the API key goes to `~/.gemini/.env`. Picking a catalog model points
`GOOGLE_GEMINI_BASE_URL` at the gateway (which speaks the Gemini API), sets
`auth` to API key with the gateway token, and names the model in
`settings.json`; a native model puts the previous auth back.

**Antigravity CLI** (`agy`) takes the gateway, its key and the model only
from how it is started. Picking a catalog model (`magpie agy <model>`)
puts a function named `agy` in a marked block (`# >>> magpie agy >>>`) of
your shell profiles: `.zshrc`, the bash profile a terminal reads, and
`config.fish` (the PowerShell profiles on Windows). In a new terminal,
plain `agy` then runs `magpie agy run`, which starts the real agy with the
gateway, the key and `--model` (yours wins when you give one); off magpie
it starts agy untouched. A terminal open already takes the command the
Launch row copies. Stepping out (`magpie agy default`) takes the block out
again. `magpie agy env` prints what `agy run` adds.

**Dim** alpha (`dima`, npm's `dimcode-alpha`) has a built-in provider
named Magpie. Picking a catalog model (`magpie dim <model>`) fills it in
through Dim's daemon, the way Dim's own app does: the gateway's `/v1`
(`http://127.0.0.1:3425/v1`, or the port magpie is on), magpie's key, the
provider turned on, and the model made Dim's pick, with its token limits
when the gateway doesn't know them. A plain `dima`, or Dim's app, then runs
on magpie. Dim's other providers are never touched. A key or address you
set on the Magpie entry yourself is kept; magpie only picks the model.
`magpie dim default` turns the entry off, clears the key magpie put there
and puts back the model Dim was on before. The pick is kept in magpie's own
`dim.json`. Only when Dim's daemon can't be reached does magpie fall back to
a marked `dima` function in your shell profiles, which runs `magpie dim run`
with `DIM_BASE_URL`, `DIM_API_FORMAT=openai-compatible`, `DIM_API_KEY`,
`DIM_MODEL`, `DIM_MAX_CONTEXT_TOKENS` and `DIM_MAX_OUTPUT_TOKENS` for that
run; `magpie dim env` prints them. No WSL twin.

agy installed in a WSL distro is listed as Antigravity CLI · WSL
<distro>, found by `~/.gemini/antigravity-cli` or the `agy` command there.
A catalog model puts the same marked `agy` function in the distro's
`~/.bashrc`, `~/.zshrc` and `~/.config/fish/config.fish` (each one that is
there, plus the one for your login shell in the distro's `/etc/passwd`).
There is no magpie inside the distro, so this function reads the model
from `settings.json` itself. It names the gateway at the address the
distro reaches it on: Windows' address under NAT, which a sync rewrites
when WSL comes back on another one.

### Import links

A vendor or relay can hand its users a ready-made provider as a link:

```
magpie://import?preset=deepseek&key=sk-…
magpie://import?name=Acme%20Relay&chat=https://api.acme.example/v1&anthropic=https://api.acme.example&key=sk-…&models=gpt-5.5,claude-sonnet-5
```

Opening one brings up magpie with what the link would add: the name, the
hosts your prompts and key would go to, the models. Nothing is saved until
you press *Add*. `magpie import <link>` does the same in a terminal.

| Parameter   | Meaning                                                            |
| ----------- | ------------------------------------------------------------------ |
| `preset`    | a preset id (`magpie presets`); its endpoints are used. Not `google-vertex`, which is asked at your own Google Cloud project |
| `region`    | with a preset that has regions, which one                          |
| `name`      | the provider's name; required without a preset                     |
| `id`        | its id; derived from the name when absent                          |
| `key`       | the API key; the user pastes one when absent                       |
| `chat`      | OpenAI Chat Completions base URL (`…/v1`)                          |
| `responses` | OpenAI Responses base URL (`…/v1`)                                 |
| `anthropic` | Anthropic Messages base URL (the root, without `/v1`)              |
| `gemini`    | Google Gemini API base URL (`…/v1beta`), as the app's editor and the TUI take one |
| `models`    | model ids to expose, comma separated                               |
| `catalog`   | models.dev provider id, for model names and reasoning levels       |
| `website`, `keys` | the vendor's site and its API-key page (https)               |
| `icon`      | an https picture of the vendor's own (PNG, JPEG, GIF, WebP, ICO, SVG, at most 1 MB). magpie downloads it once, after you confirm the import, into its icons folder; without one it falls back to the catalog's logo or a plain mark |
| `balance`   | where the key's balance is read (https), on the host of one of the base URLs, asked with the key; `{key}` in it stands for the key. Without it magpie reads the vendors it knows and asks a relay new-api's and sub2api's balance paths |
| `balance_path` | where the amount is in the JSON reply (`data.balance`, `$ data.quota / 500000`, `;` between several); a part ending in `@` is a time, not an amount: a Unix time in seconds or milliseconds, or a date, shown as its date (`重置: quota.resetsAt@`); needs `balance` |
| `balance_method` | `GET` (the default) or `POST` with no body; needs `balance` |

Base URLs must be https (plain http only to this machine or the local
network). A link sets no other header or token for the balance; one that
needs it is set up in the provider's editor. Web pages and GitHub don't link custom schemes reliably, so link
to `https://usemagpie.ai/import#<same parameters>` instead: it opens
magpie, and offers the download when it is not installed. The parameters
stay in the fragment, which browsers never send to a server. The full guide,
with a link builder: <https://usemagpie.ai/docs/import>.

## Install

Download the app for macOS, Windows or Linux from
[usemagpie.ai](https://usemagpie.ai), or install it from a terminal (on
Linux, the desktop app, with WebKitGTK 4.1 installed for it on a desktop
that lacks it; the terminal build where there is no desktop):

```sh
curl -fsSL https://usemagpie.ai/install.sh | sh
```

On a Linux computer with a desktop (a graphical session, the user's
graphical login when run over ssh, or a desktop installed in `xsessions` /
`wayland-sessions`) but without the app's libraries, the installer
installs WebKitGTK 4.1 (which brings GTK 3) with the distribution's
package manager, says so in one line first, and then installs the desktop
app: `apt-get install -y libwebkit2gtk-4.1-0` on Debian and Ubuntu
(`apt-get update` and once more when the lists are missing or stale),
`dnf install -y webkit2gtk4.1` on Fedora, `pacman -S --needed --noconfirm
webkit2gtk-4.1` on Arch, `zypper --non-interactive install
libwebkit2gtk-4_1-0` on openSUSE, through `sudo` (which asks for the
password) unless it runs as root. It does so only when someone is at the
terminal: `curl … | sh` gives the script the pipe for stdin, so it reads
`/dev/tty`. With no terminal (CI, a Dockerfile), no `sudo`, another
distribution, or an install that fails, it installs the terminal build and
ends with the command that installs the libraries; run it again afterwards
for the app. `--gui` installs the app either way (the libraries too, at a
terminal); `--tui` (or `MAGPIE_CLI=1`) installs the terminal build on a
desktop and installs no package. The libraries are looked up with `ldconfig -p`, in `/sbin`
as well, since a Debian user's `PATH` doesn't have it, and in the usual
library folders where there is no cache. On musl (Alpine) it is always the
terminal build.

Behind a firewall, or without access to GitHub, both the installer and
`magpie update` take `--proxy <url>` (http, https, socks5, socks5h; or
`MAGPIE_PROXY`, and `HTTPS_PROXY` / `ALL_PROXY` as usual) and
`--mirror <prefix>`, a GitHub download mirror of your choosing put before
the release's github.com URL (or `MAGPIE_MIRROR`; `magpie update mirror
<prefix>|off` keeps one for every update, the app's too):

```sh
curl -fsSL https://usemagpie.ai/install.sh | sh -s -- --proxy http://127.0.0.1:7890
magpie update --mirror https://mirror.example/
```

No mirror is used unless you give one, and the SHA-256 every download is
checked against still comes from usemagpie.ai, never from the mirror.

On a network that lets github.com through and not usemagpie.ai (a company
allow list), the app and `magpie update` need no setting: when the feed
fails, the newest release is read from `yetone/magpie-releases` itself
(`api.github.com/repos/yetone/magpie-releases/releases/latest`, or the
release page's redirect when the API is rate-limited), with its
`SHA256SUMS` and `SHA256SUMS.sig` from github.com. They go through the same
check as the feed's: the ed25519 signature against the key built into the
binary, the version in the signed message, each file's hash from the signed
list. A release read this way must be signed whatever its version. On
the Stable and Daily channels it is the channel's pick as GitHub keeps
it: `stable.json` and `daily.json` (`{"version": "0.1.N", "urgent":
false}`) on `yetone/magpie`'s `channels` branch, which
`.github/workflows/channels.yml` copies from the feed each hour and when
a release is out; read through the API, then through github.com (and a
`--mirror`). A pick that can't be read is an error, never the newest
release. A `MAGPIE_UPDATE_FEED` of your own doesn't fall back.

Settings → About → *Update source* (`"updateSource"` in settings.json,
`magpie settings set updateSource github`, this computer's own) chooses where an
update comes from. Automatic (empty, the default) is what is described here:
usemagpie.ai, then GitHub. `site` (usemagpie.ai only) never goes to GitHub,
for the release or for a file. `github` (GitHub only) reads the release from
`yetone/magpie-releases` without asking the feed, and downloads files from
github.com (through a `--mirror` when one is given, then GitHub's API route);
usemagpie.ai is not asked, on any channel (Stable's and Daily's pick come
from GitHub's copy, above), and neither are the release notes: What's new
reads them from GitHub's release list (at most six pages of a hundred);
on Automatic it goes there when the site's notes fail (#8225). A
`MAGPIE_UPDATE_FEED` of your own is never overridden. Every source
is held to the same signature and hashes (`Release.verify`).

Release files are downloaded from usemagpie.ai's copy on Cloudflare R2
(`usemagpie.ai/files/<tag>/<file>`). Every five minutes the site copies the
newest release and the Stable one from GitHub into R2, which takes a file
only with the SHA-256 the release's `SHA256SUMS` gives; the feed names R2
only for a file it holds, and gives each file's github.com address beside it
(`github`). When the site's copy fails, the app, `magpie update` and the
installer go on to github.com's address, through your mirror when one is
set (a mirror is only ever put before a github.com address). A file R2
doesn't hold (an older release) is redirected to github.com.

When github.com's download address fails (it answered 504 for every release
file for hours on 2026-11-08) and no mirror is set, the app, `magpie update`
and the installer download the same file through GitHub's API
(`api.github.com/repos/yetone/magpie-releases/releases/assets/<id>`, asked
with `Accept: application/octet-stream`). The file is checked as before: the
feed's SHA-256, and on the Mac the installed app's signing team. A mirror you
set keeps precedence, and no API route is tried through it. While the
download address fails, usemagpie.ai's feed points each file at
`usemagpie.ai/dl/<tag>/<file>`, which redirects to the API's address, so an
older magpie can update too.

Mac releases are signed and notarised; the Windows and Linux builds are not
signed yet (Windows SmartScreen may ask before the first run).

On the Mac an MCP server, agent or tool that magpie starts and that drives
another app through Apple Events (AppleScript, JXA, appscript) asks under
magpie's name: macOS shows "magpie wants access to control …" the first
time, and Privacy & Security › Automation keeps the answer. The app is
signed with the `com.apple.security.automation.apple-events` entitlement
([`build/darwin/magpie.entitlements`](../build/darwin/magpie.entitlements))
and says why in `NSAppleEventsUsageDescription`. Releases up to v0.1.5371 had
neither, and macOS refused every such event with -1743 without asking. An
answer of Don't Allow stays until it is turned on there, or until
`tccutil reset AppleEvents com.yetone.magpie` makes macOS ask again.

Every build keeps itself current: the app
downloads a new version in the background and installs it when you restart
(*Restart to Update* in the menu) or quit; `magpie update` does the same from
a terminal. A restart goes into the version already downloaded, even with
a newer one out, so a slow network doesn't download again before every
restart. A newer one is downloaded first when it is marked urgent, or when
the one downloaded was the newest three days ago or more. Every release is on
[yetone/magpie-releases](https://github.com/yetone/magpie-releases/releases).

A magpie that uses another magpie (a Remote magpie provider, switched on)
asks it for the file first, at `GET /v1/magpie/update/<sha256>` with its
key, and downloads it as usual when that one hasn't it, can't be reached in
10 seconds, stops sending, or sends other bytes. So on a slow network one
computer downloads a version and the others take it from there. The other
magpie only gives bytes: the release, its signed `SHA256SUMS` and the
attestation are still checked as below, and the bytes are held to the
signed checksum before anything is done with them. It gives only a file of
its own with that hash: the update it holds for its next restart (the
macOS app's zip is kept until then), and on Windows and Linux the program
it runs. Another computer gets it only while magpie is shared on the local
network and the request carries a gateway key. A Remote magpie reached
with a client certificate or through magpie's own HTTPS certificate isn't
asked this way; the update downloads as usual.


### Plugin links

A plugin's author, a page that lists plugins, or the *Share* button on a
plugin's detail sheet can link to one:

```
https://usemagpie.ai/p/opencode-acme-auth
https://usemagpie.ai/p/@magpie-community/opencode-zed-auth
https://usemagpie.ai/p/github/owner/repo
magpie://plugin?name=opencode-acme-auth
magpie://plugin?name=%40magpie-community%2Fopencode-zed-auth
magpie://plugin?name=github%3Aowner%2Frepo
```

Opening a `usemagpie.ai/p/…` share link in a browser automatically launches
the matching `magpie://plugin?name=…` link (with *Open in magpie* and
*Download* buttons if the browser needs a click or magpie isn't installed).
Opening the `magpie://plugin` link brings up magpie's Plugins on the
plugin's sheet: its README, publisher, license and *Install*. Nothing is
installed until you press *Install*. A plugin magpie's list doesn't have
says that magpie doesn't review it. Only an npm package's name or
`github:owner/repo` is taken (no version, ref, path, other git host or URL),
and a link that comes within two seconds of the last is dropped.
`magpie import <link>` prints the plugin and the `magpie plugin add` command
for it, and installs nothing.

A plugin's own page asks the same with `magpie.openPlugin(name)`
([Pages in the window](https://usemagpie.ai/docs/plugins#pages)).

### Signed releases

usemagpie.ai's feed only carries a release; it is not what magpie trusts. From
v0.1.3862 on, release CI in `yetone/magpie-releases` signs each release's
`SHA256SUMS` with an ed25519 key and publishes the signature as
`SHA256SUMS.sig` (base64). The signed text is the line `magpie release
<version>` followed by `SHA256SUMS`, so a signature is good for one version
only. The private key is the `UPDATE_SIGNING_KEY` secret of
`yetone/magpie-releases`, nowhere else. The public key is built into magpie
(`internal/update/signed.go`).

From v0.1.3891 the release workflow also attests every file with
`actions/attest-build-provenance` (a SLSA provenance statement signed through
Sigstore with the run's GitHub identity). Before downloading a file of such a
release, the updater (`internal/update/attest.go`, sigstore-go) fetches the
bundles for the file's signed SHA-256 (from the site's copy first when the file
comes from the site, below, else from
`api.github.com/repos/yetone/magpie-releases/attestations/sha256:<digest>`) and
checks them offline against the Sigstore trusted root embedded in the binary
(`attest_root.json`, public-good instance): certificate chain, certificate
timestamp, Rekor entry, issuer `token.actions.githubusercontent.com`, subject
`release.yml` of `yetone/magpie-releases` on `main` or a `v*` tag, source
repository `yetone/magpie-releases`, and the digest among the statement's
subjects. This is in addition to the ed25519 check, never instead of it. A
bundle that fails, or GitHub saying it has none (404, empty list), refuses the
file. Anything that leaves it unknown (GitHub unreachable, rate limited, 5xx,
not JSON, *Update source* set to the site alone and the site has none) does not stop the update,
since the signature has held; the log says the file went unattested. A
`MAGPIE_UPDATE_FEED` of your own skips it. The embedded root must be renewed
(`gh attestation trusted-root`, first line) when Sigstore rotates its public
good keys; until then a new chain fails as "not attested".

The same bundles are kept on R2 (`site/files.js`, `keepBundles`): the five-minute
cron asks that API for each file's digest of a release from v0.1.3891 on and,
once every file has one, writes `<tag>/attestations.jsonl` (a bundle to a line),
served at `https://usemagpie.ai/files/<tag>/attestations.jsonl` and checked with
`gh attestation verify <file> -R yetone/magpie-releases --bundle
attestations.jsonl`. It is not a release asset (the release's count is
unchanged), is written only whole, and is pruned with its tag.

The updater reads it for a file the feed names on the site
(`https://usemagpie.ai/files/<tag>/<file>`), before asking GitHub's API
(ArcticLampyrid on X). The site is only transport: its bundles go through the
same check (embedded root, identity, the signed digest), so it can't make a bad
one pass. A miss (a pruned tag's 302 to GitHub, which is not followed; any
other status; no bundle in the body; the site unreachable) asks GitHub's API as
before. A bundle from the site that fails asks GitHub's API too, and a valid one
there holds; when that API can't be read, it is a refusal, not unknown. With
*Update source* set to the site alone, the site's bundles are checked and
GitHub is never asked: a miss is unknown, a failing bundle a refusal. With it
set to GitHub, the file and its bundles come from GitHub alone.

The feed hands the app that `SHA256SUMS` and signature (`signed`). The app
checks the signature against its key, takes every file's SHA-256 from the
signed list, and refuses the update when the signature is missing or does not
match, or when the feed's own hash for a file differs from the signed one.
That holds for the Mac app, `magpie update`, the background update and the
Windows and Linux builds alike, so a changed feed, a mirror or a proxy can no
longer swap a file together with its hash. On the Mac the new app's signing
team is still checked too.

Transition: a magpie that has the key refuses any release at or above
v0.1.3862 that is not signed. Releases below it were never signed, and a
magpie older than the key (it ignores `signed`) still updates by the feed's
SHA-256 as before, so nobody is cut off; the first update that lands on a
signed release is trusted that way once, and every one after it is verified.
`MAGPIE_UPDATE_FEED`, which points updates at a server of your own for
testing, lifts the requirement (a signature the server does give is still
checked). `install.sh` does not verify the signature: its first download is
trusted to the site over HTTPS and the SHA-256 the site gives.

### Patches

A release carries, beside each file an update installs, a patch from the
release just before it, and `DELTAS.json` listing them: each patch's
file, the release it is from, and the SHA-256 of what it applies to and
of what it makes. A magpie that runs that release's file as it came takes
the patch, about 4.5 MB, in place of the whole file (45 to 115 MB):
between v0.1.6314 and v0.1.6315 the Linux app's patch is 4,440,457 bytes
for 115,740,504, the Mac app's (arm64) 4,587,443 for its 45,481,383-byte
zip. From further back, or from a build of its own, there is no patch
and the whole file is downloaded as before.

The patches are `zstd -19 --long --patch-from` frames, made in
`yetone/magpie-releases`' publish job by `build/delta` before
`SHA256SUMS` is written, so they and `DELTAS.json` are in the signed list
and attested like every other file (a release has 31 files with them, 17
without). The job decodes each one again with magpie's decoder and fails
when one doesn't make its file. A Mac app's zip changes almost whole from
one version to the next, so its patch is between the two apps' files laid
end to end (`internal/update/delta`, a Tree), and the app is unpacked from
what the patch makes.

Nothing is trusted more for it (`internal/update/patch.go`). The manifest
and the patch are downloaded and checked as any release file is (signed
SHA-256, attestation); what a patch makes for Windows and Linux must have
the signed SHA-256 of the file it stands for, and a Mac's app must match
the manifest's Tree checksum and then passes the same `codesign` and
team check as an app from the zip. A patch that can't be had, doesn't
apply or makes anything else is logged and dropped, and the whole file
is downloaded. An update pushed by another magpie is the whole file.
A Mac updated from a patch keeps no zip, so it can't hand that zip on to
another magpie that updates through it; that one downloads its own.

### Automatic downloads

The app checks for a newer version every six hours by default
(*Settings → About → Update check interval*: 30 minutes, 1, 6 or 24
hours). Each update is the whole app, 43 to 115 MB (a patch of about
4.5 MB from the release just before, above), and magpie releases
many times a day, so with *Download updates automatically* on, magpie
downloads one by itself at most once a day: the newest out when the day
since the last download is over. A check in between only shows that a
newer version is out, with its size, in the Version row and the header's
Update. A version downloaded and waiting for a restart stays until it was
the newest three days ago, then a newer one takes its place. A release
marked urgent is downloaded at once. *Check* in the Version row,
*Download update*, and changing the update channel or the proxy download
at once too. A download under way is never started over for a newer one;
it finishes first. The time of the last
download is kept in `update-fetched.json` beside settings.json, so a
restart into the new version doesn't start the day over. With the switch
off, nothing is downloaded until you click.

### Update channel

magpie takes every version as it comes out unless you choose Daily or
Stable, in *Settings → About → Update channel* or with
`magpie update channel daily` or `magpie update channel stable`
(`magpie update channel every` goes back; `magpie update channel` prints
the one in use). It is saved as `"updateChannel": "daily"` or `"stable"`
in settings.json, and the app and `magpie update` both follow it.

Daily is one version a day. Each day at 20:00 UTC it becomes the newest
release out by then whose Test run on `main` passed (the run on the
release's own commit) and that has all of its 31 files; a day with no
such release keeps the day before's. A release marked urgent goes to Daily
at once. What's new lists every version since yours as one list, and the
Version row names the newest out on Every version as it does on Stable.
The site works it out every quarter hour
(`https://usemagpie.ai/api/latest?channel=daily`,
`usemagpie.ai/download/daily/<platform>`); the Docker image's `daily` tag
follows it.

Stable is one version a week. Each Monday at 00:00 UTC it becomes the
newest release that had been out for three days by then (Friday 00:00
UTC), so every Stable version has had three days of use on the Every
version channel first. A release marked urgent goes to Stable at once.
When Stable moves past several versions, What's new lists the notes of
every version since yours as one list.

A version installed from the site, or kept from Every version when the
channel changed, can be newer than Stable's or Daily's; the app keeps it
and waits until the channel passes it. While it waits, the Version row
says so (*Newer than Daily's 0.1.4395; it updates once Daily passes it*),
names the newest version out on Every version, and offers to switch to
Every version; `magpie update` says the same.

The site's downloads offer Stable's version beside the newest
(`usemagpie.ai/download/stable/<platform>`). A fresh install of it (no
magpie run on this computer before) takes Stable before its first update
check, so it isn't offered the newest at once: it asks the feed for
Stable's version and the newest, and when it is Stable's and a newer one
is out, sets `"updateChannel": "stable"`. A channel you set is kept, and a
version that is both Stable's and the newest stays on Every version.

The update feed works this out from the release list
(`https://usemagpie.ai/api/latest?channel=stable`); nothing is promoted
by hand. A release is urgent when its notes have a line that starts with
`**Urgent release:**` and says why, for example:

```md
**Urgent release:** the gateway sent requests without a key to a page on another site.
```

magpie-releases' release run writes it from an `Urgent: <why>` trailer on
any commit since the version before. It can also be added to a published
release with `gh release edit` while the release is among the newest 100
(about a day of releases); the feed's ledger reads them every quarter
hour. A release is never marked prerelease for this.

### A Mac on an older macOS

When a release's `magpie.app` needs a newer macOS than the one before it
did, the last line of its `SHA256SUMS` says so, under the same signature:

```
# magpie.app needs macOS 13.0 or newer; the last for an older macOS is 0.1.8049
```

magpie on a Mac with an older macOS than that stays on the last version it
runs, or updates to it: it asks the feed again with `older=1` (`older=2`
when that one's app is too new as well, and so on) and takes the answer
only when it is the version the line names. The Version row then says
*Up to date for macOS 12.7.6 · 0.1.8200 needs macOS 13 or newer*, one
notification says it once, and `magpie update` says it too. Where the line
is missing or can't be read, or the Mac's version can't, the release is
taken as any other. The app itself is looked at once more after the
download: one whose `Info.plist` asks for a newer macOS isn't put in. Only
the app is held to this; the terminal's `magpie` isn't.

A magpie from before this would install such a release on any macOS. It is
known by its `User-Agent`, Go's own (`Go-http-client/…`, where one since
says `magpie`), and the feed hands it the version the line names, on every
system, as it doesn't say which it runs on. That version knows the line and
asks for the newest from there. One that reads its updates from GitHub
isn't held back.

### From source

With Go and git:

```sh
git clone --depth 1 https://github.com/yetone/magpie
cd magpie
make install          # the desktop app, into $GOBIN or $(go env GOPATH)/bin
```

Without make, as on Windows, run `go install -tags production .` in the
clone. `go install github.com/yetone/magpie@latest` doesn't work: Go installs
no program by its address when its `go.mod` replaces modules, and magpie's
replaces some with its own copies in `third_party/`. A build from source
doesn't update itself: `git pull`, then install again.

To build in the clone without installing:

```sh
make build            # ./magpie with the desktop app (needs cgo + the platform webview)
make app              # macOS: magpie.app, a menu bar app with no Dock icon
make cli              # terminal-only build, no cgo, cross-compiles anywhere
make release          # dist/: native app build + cli builds for every platform
make release-windows  # dist/: the Windows app, amd64 and arm64 (cross-compiles)
make release-linux    # dist/: the Linux app for this machine's arch
```

The release targets and `make app` pack the UI's files into one zip first
(`make assets-pack`, `build/assetpack`; embedded by `-tags packedassets`),
which takes about 6 MB off each binary. Each file's SHA-256 goes in as its
entry's comment, so a page load names its scripts without unpacking them. `make
assets-pack` also writes the page's scripts without their comments and
indentation, every statement on its own line still (`internal/jsslim`, which
reads what it wrote again and stops the build when it isn't the same script),
and in ASCII (`internal/jsascii`: WebKit keeps a script with one character past
Latin-1 at two bytes a character for as long as a window is open). The page's
own stylesheets go in without their comments, indentation and empty lines, and
in ASCII too (`internal/cssslim`), a fifth smaller.
`build/datapack` gzips the JSON snapshots the library's market and Codex's
catalog ship with, about 0.9 MB more. The chat page's zip goes in with its text
as Zstandard and without the KaTeX .woff and .ttf fonts no browser loads beside
their .woff2 (`build/chatpack`), about 0.6 MB more. `make build`, `make cli`
and the tests embed the tree as it is.

Linux needs `libgtk-3-dev` and `libwebkit2gtk-4.1-dev` for the app build
(the Makefile adds the `gtk3` tag; with plain `go build`, pass `-tags gtk3`);
Windows uses the WebView2 runtime that ships with the OS.

Termux uses the Android terminal build: the installer puts it in
`$PREFIX/bin`, and `make build` selects it automatically. With plain
`go build` or `go install`, pass `-tags nogui`; use `magpie web` or
`magpie tui` for the interface. `magpie autostart on` requires Termux:Boot.

Android has no `/etc/resolv.conf`, where this build's resolver looks for
name servers. On Android (Termux or not, and the Linux build run there
too) magpie asks netd instead, as every app on the device does, so a VPN,
Private DNS or a network that drops plain DNS to public servers resolves
the same as it does for the rest of the phone. When netd can't be asked,
the servers in Termux's `$PREFIX/etc/resolv.conf` are tried next. A device
with an `/etc/resolv.conf` of its own keeps it.

### As a background service

`magpie daemon install` runs `magpie serve` as a service of your own, with
no window and no desktop session: a server, or a machine you reach over
SSH. The system starts it at login (and at boot, see below) and starts it
again when it stops with a failure.

```sh
magpie daemon install    # write the service and start it; again, to take a new PATH or proxy
magpie daemon status     # running or not, its pid, file and logs, whether the gateway answers
magpie daemon restart    # after updating magpie
magpie daemon stop|start
magpie daemon uninstall  # stop it and remove the file
magpie daemon web on     # the service serves the browser page too; off stops it, no word shows it
```

The service serves only the gateway unless asked for the page:
`magpie daemon install --web` (or `magpie daemon web on` once installed)
runs `magpie serve --web`, which serves the gateway and `magpie web`'s
page from one process, so the page shows the service's own gateway,
providers and accounts. It listens on `127.0.0.1:3430`, which answers the
gateway's `/v1` routes too (see [Connecting anything else](#connecting-anything-else)), so one
reverse-proxy location serves both; `--lan` puts it on
`0.0.0.0:3430` and `--addr host:port` anywhere, with the same warning as
`magpie web --lan`: anyone with the link can change your settings. Its key
is made once and kept in the service file (as `MAGPIE_WEB_KEY`, readable by
you alone), so the link stays the same across restarts and reinstalls;
`daemon web off` drops it, and the next `on` makes a new one.
`magpie daemon status` and `magpie web link` print the link; the service's
log has it without the key. `--no-web` installs without it.

`magpie web` beside a running service doesn't take the gateway's port:
when the service serves the page it prints that page's link and exits, and
otherwise its own page uses the service's gateway and says so. A magpie
holding the port but slow to answer (a busy server, or one still starting)
is waited for, not raced: the new one serves the gateway only once the
port is free.

- **Linux:** a systemd user unit, `~/.config/systemd/user/magpie.service`
  (`$XDG_CONFIG_HOME/systemd/user` when set), run with `systemctl --user`,
  no root. Its log: `journalctl --user -u magpie -f`. systemd starts a
  user's units at their first login and stops them at their last, so for
  the gateway to run from boot with no one logged in, run
  `sudo loginctl enable-linger $USER` once; `magpie daemon status` says so
  when it isn't on. From `su` or `sudo -u`, `systemctl --user` can't reach
  your session: log in as the user, or set
  `XDG_RUNTIME_DIR=/run/user/$(id -u)`. On WSL, turn systemd on first
  (`[boot] systemd=true` in `/etc/wsl.conf`). A system without systemd is
  told so; run `magpie serve` under the manager it has.
- **macOS:** a launch agent, `~/Library/LaunchAgents/com.yetone.magpie.serve.plist`,
  loaded with `launchctl bootstrap gui/$UID`. Its log:
  `~/Library/Logs/magpie/serve.log`, beside the app's own `app.log`
  (`magpie log`).
- **Windows:** not a service; `magpie autostart on` opens magpie, which
  serves the gateway, when you log in. Inside WSL, `magpie daemon` works as
  on Linux.

The service gets the environment `magpie daemon install` ran in: `PATH`
(where it finds the agents' CLIs and bun), the proxy variables, `MAGPIE_*`
settings such as `MAGPIE_ADDR` (and the `--tls-cert`/`--tls-key` pair, as
`MAGPIE_TLS_CERT` and `MAGPIE_TLS_KEY`), the XDG folders and the agents' own folder
variables (`CODEX_HOME`, `CLAUDE_CONFIG_DIR`…). To that `PATH` it adds
what a terminal of yours has and the shell may not: nvm's default Node
(not its newest), the other version managers' and npm's folders, and your
login shell's own `PATH`, so plugins and the MCP servers they start find
`node` with nvm loaded lazily or over SSH. When no `node` is found even
then, the install says so. The file is readable by you
alone, since a proxy's address can hold a password. Run the install again
after changing any of them. It runs magpie by the name it has on `PATH`
when that is the same file (Homebrew's link stays right across updates),
and refuses a `go run` build. It is refused while `magpie autostart` is on:
the app opened at login serves the gateway too, and the two would take
turns failing on the port. The app opened by hand while the service runs
uses the service's gateway.

### Docker

`docker build` makes a server image: the terminal-only binary on Debian 13
slim, with bash and curl, so a vendor's `curl … | bash` installer runs and
the CLI it installs (Cursor's, Devin's, Grok Build) finds the glibc it links,
as the plugins' Bun does, and a terminal opens in the container (`docker exec -it magpie bash`, or a
NAS panel's terminal; `magpie` is on its PATH), run as nonroot,
with everything it keeps in a volume at `/config`: magpie's own files
(`/config/magpie`), the sign-ins kept where their agent keeps them (HOME is
`/config/home`, so `~/.codex`, `~/.claude`… are in it), the Bun plugins run
on (`/config/magpie/runtimes/bun`, downloaded once) and the cache
(`/config/cache`). A volume made by an
older image keeps working: magpie adds these folders to it on start, and only
sign-ins made with that older image, which lived outside the volume, have to
be made again.

```sh
docker build -t magpie .
docker run -d --name magpie -p 127.0.0.1:3425:3425 -p 127.0.0.1:3430:3430 -v magpie-config:/config magpie
```

3425 is the gateway for agents. Inside the container it takes any key; a
request from outside it, the host's own included, must carry an enabled
gateway key as its API key, and one without gets 401. Make one in the
browser UI (Gateway → Gateway keys) or with
`docker exec magpie magpie gateway-key add "Docker client"`. Sharing
(Settings → Network and sharing → Share on local network) isn't needed for this; turning it on
also creates a key named **Magpie**. The ports above are published on the
host's loopback; Docker's `-p 3425:3425` puts the gateway on every interface
of the host, for other machines to reach. Upgrading from an earlier image:
an agent outside the container that sends `magpie`, or another key that
isn't an enabled gateway key, now gets 401 ("the API key sent is not an
enabled magpie gateway key"); give it a gateway key.
Inside the container
magpie only sees the container's own address (Docker's 172.17.x), so set
`-e MAGPIE_PUBLIC_URL=http://<the host's or NAS's address>:3425` (the port
published on the host) for the address it shows and prints to be the one
other machines use; behind a reverse proxy, set it to that external base URL
as the browser opens it, `https://<name>[:<port>][/<path>]` (artifacts'
links and the page's printed link keep its scheme, port and path, #8014),
and follow the [authentication requirements above](#connecting-anything-else),
especially when the proxy reaches magpie over loopback.
Other containers on the same host reach the gateway at the host's Docker
bridge address on the published port, `http://172.17.0.1:3425` on the default
bridge; magpie reads it from the container's default route and lists it as
"Other containers on this host" (in the browser UI and in `magpie web`'s log).
On Linux `host.docker.internal` is there only for a container given
`extra_hosts: ["host.docker.internal:host-gateway"]`.

For the browser UI run the image with `magpie web --addr 0.0.0.0:3430 --no-open`
in place of the default `serve`, and open the link
`docker exec magpie magpie web link` prints. Set `MAGPIE_WEB_KEY` to keep one
key across restarts, and a browser stays signed in for 400 days (agents and
tools magpie starts aren't handed it, nor `MAGPIE_UPDATE_HOOK`, its token and
`MAGPIE_OTEL_HEADERS`);
`docker logs magpie` then has the page's addresses without the key. Without it
the link with this run's key is in that log alone, and a browser stays signed
in, closed and opened again too, until magpie starts again with a new key. Set
`MAGPIE_NAME` to title its tab `<name> · magpie`, telling several deployments
apart; a name set in Settings → Network and sharing → Advanced → Name comes
first. A browser keeps cookies per host, not per port, so another service on
the same address can take the sign-in away: by clearing its site data, or by
filling the host's cookie limit (the sign-in is the last Chrome drops). A page
opened without it, such as a bookmark, says why it was turned away and takes
the key in a field, then comes back to the same page. There you add providers, sign in to
subscriptions and import sign-ins from a file. The vendor sends a sign-in's
browser back to `localhost` (ChatGPT to `http://localhost:1455/auth/callback?code=…`),
which is your own machine, not the container, so that page won't load: copy
its whole address from the address bar and paste it into the sign-in's
*Callback URL* field. `docker exec -it magpie /magpie accounts add codex`
does the same in a terminal: open the link it prints, then paste the address
the browser ended on. Keys, sign-ins and plugins live in the volume, so a
restart, or a new container on the same volume, keeps them.

Magpie Browser's extension can't be loaded from the container's folders, so
in the browser UI the Library's Magpie Browser sheet offers *Download the
extension*: a zip pointed at the page's own address (3430 hands the
gateway's routes on), with a gateway key named **Magpie Browser** of its
own, made once and reused while it is on. Unzip it and choose the folder
with Load unpacked on `chrome://extensions`. An extension already loaded
takes the address and a gateway key in its popup. The Magpie Browser key
connects the extension and nothing else: it reaches no model, MCP server
or stats, so a copy of the zip left in Downloads spends nothing. A key a
magpie from before made for the zip with full access is held so the next
time the gateway starts. A browser is the container's own only when it
connects from the container's own computer; the host's Chrome reaches the
container from the bridge (172.17.0.1), so it is the key's alone, and the
container's agents don't use it yet (#5529). To use it from the host, give
the caller of `/mcp/magpie/browser` a key of its own with full access and
connect the extension with that key. A browser that connects with another
key is that key's alone. A browser connecting from outside with no key, or
from a web page's origin, is refused as before. A keyed browser is let go
once its key is turned off, removed or rotated.

The image has a `HEALTHCHECK`: `magpie healthcheck` exits 0 while the gateway
answers on `MAGPIE_ADDR`, under `serve` and `web` alike, so `docker ps` shows
the container as healthy (Compose: `depends_on: condition: service_healthy`)
with no curl in the image. The running magpie writes where it listens, its
pid and how it was started (`app`, `tray`, `web`, `serve`) to `gateway.json` in
its config folder, so `magpie healthcheck`, `magpie update` and the other
commands find it from a shell that doesn't have `MAGPIE_ADDR` (a systemd
service's); `--addr host:port` names it by hand, and `magpie status --json`
prints the role, pid, version and address for a watchdog. Bind-mounting a folder at `/config` in place of a
named volume works too; it has to be writable by uid 65532.

On SIGTERM (`docker stop`, a Kubernetes rolling update, a service manager),
`magpie serve` and `magpie web` drain rather than cut what they serve:
`GET /` answers 503 at once, so `magpie healthcheck` fails and a readiness
probe takes the pod out of its Service; in a Kubernetes pod the gateway
keeps accepting for 5s while that reaches kube-proxy and the ingress; then
it stops accepting and gives the requests in flight, streams included, up
to `MAGPIE_DRAIN` to finish (seconds or a duration such as `90s`; `0`
ends as before, after 2s). Unset, it is 20s in a Kubernetes pod, which
fits the default `terminationGracePeriodSeconds` of 30 with room for
magpie to save its state after, and 7s elsewhere, inside `docker stop`'s
10s; raise it together with the grace the platform gives (`docker stop
-t`, Compose's `stop_grace_period`) for longer turns. Ctrl+C and SIGHUP still
end it at once. In Kubernetes, probe readiness with
`exec: {command: [/magpie, healthcheck]}`: an `httpGet` probe comes from
outside the container and would need a gateway key.

A rolling update (`maxSurge: 1`, `maxUnavailable: 0`) overlaps the new pod
with the old one on one `/config` volume and drops nothing: both answer
requests, and each sign-in renewal and saved file is locked across them
(flock, and host.js's renewal locks, which name the pod beside the pid since
pods share pid numbers). The work only one magpie may do, what
`ListenAndServe` starts after binding (renewing saved sign-ins, check-ins,
retiring moves, plugin and Bun updates, `WhileServing`), runs only in the
magpie holding `gateway.serving.lock` in the config folder: the old pod
until that work has ended, which its stop asks of it at once, beside the
requests it finishes (a loop that doesn't end is waited for 10s at most),
then the new one, which asks each second. A
ReadWriteOnce volume needs the new pod on the old one's node, so the
example Deployment in the Docker page has a required `podAffinity` on its
own label with `topologyKey: kubernetes.io/hostname`. A pod on a version
before v0.1.4526 doesn't take the lock: update from it once with
`strategy: Recreate`.

`/config` belongs on a local disk or block storage (a ReadWriteOnce volume),
not NFS, SMB or another network filesystem, whose locks can't keep magpie's
SQLite files whole (Artifacts' `data.db`, the Sessions search index). On
Linux magpie says so once as it starts, in its log and on the page, when
its config or cache folder is on one (`internal/netfs`).

#### NAS with agents on other machines

Magpie can run on a headless NAS as a shared gateway even when the agents that
use it (Claude Code, Codex, OpenCode, and so on) run on other computers. The
container does not discover agent installations on the NAS host or on remote
machines: configure those agents to use the NAS address and an enabled gateway
key. See [Connecting anything else](#connecting-anything-else) for the
protocol-specific base URLs. Keep `3425` behind a firewall or VPN and do not
expose it publicly without gateway-key authentication.

`magpie agent config` makes those agents' files for you, from the same code
that wires an agent on magpie's own computer, without writing anything there
or needing the agent installed (#7002). Give it the agent (`codex`,
`claude-code`, `opencode` or `dsh`; any other is answered unsupported),
magpie's address as that computer reaches it and the gateway key, or better
the name of the variable that holds it there: Codex reads it through
`env_key`, Claude Code through an `apiKeyHelper` that prints it, OpenCode
through `{env:NAME}` and dsh through `apiKeyEnv`, so the key isn't written in
the files. `--model` is the model the agent starts on and `--models` the only
models its lists hold (magpie's catalog otherwise). Each file comes with its
path under the agent's HOME:

```sh
magpie agent config codex --gateway http://nas.lan:3425 --key-env MAGPIE_KEY --json
```

A script on another machine asks the gateway itself with a gateway key that
isn't held to a budget, models or accounts. The route answers no web page
(any `Origin` or `Sec-Fetch-*` header), no request without a key (from the
NAS too) and another machine only while magpie is shared:

```sh
curl -s http://nas.lan:3425/v1/magpie/agent-config \
  -H "Authorization: Bearer $MAGPIE_KEY" \
  -d '{"agent":"opencode","gateway":"http://nas.lan:3425","key_env":"MAGPIE_KEY","models":["deepseek/deepseek-chat"]}'
# {"agent":"opencode","model":"deepseek/deepseek-chat","files":[{"path":".config/opencode/opencode.json","content":"…","mode":"0644"}],"notes":[…]}
```

An agent magpie can't make files for yet is answered 422 with
`agent_config_unsupported` and the list it can; a bad value 400.

`magpie agent sync <agent>` brings magpie's models in one agent's config on
this computer up to date at once, for a script that starts the agent right
after: the models magpie serves now, each with its context window and
thinking levels. The agent's default model, permissions, sessions and own
providers stay as they are, and nothing keeps running afterwards. It is what
magpie's own catalog sync does for a connected agent, so an open magpie does it
by itself too.

```sh
magpie agent sync minimax-code --profile acp-workers
```

`--profile` names one of the agent's own profiles: MiniMax Code's (`mcode
--profile <name>`, kept in `~/.minimax-<name>`) or omp's. A MiniMax Code
profile that isn't connected yet is connected on the first go, which adds
magpie's models to it and nothing else. An agent that isn't connected, and
whose connecting would give it one of magpie's models as its own, is refused
with a line saying to connect it on the Agents page. A session that is open
reads the new models when it is started again.

Such a page is in **gateway mode**: it shows Sessions, Library, Providers,
Routing, Gateway, Usage, Masking, Plugins and Settings, with no Agents tab.
The Library has its MCP servers, with the MCP router: other
computers' apps connect at the router's address with a gateway key. Its
Skills and Instructions are there too, for a magpie on another computer
that adds this one as an "Another computer's magpie" provider with Use its skills and
prompts on: that magpie takes them and gives them to its own agents.
Sessions lists only the sessions of other computers' agents that came
through this gateway, never this machine's agents' session files
([gateway sessions](subsystems/gateway-sessions.md)). Settings leaves out what is written into this machine's agents (provider in
model names) and the desktop's alerts and tray. Codex's and Claude Code's own
settings (Codex subagents, long conversations, Codex thread titles and the
rest) are on the Agents page, in the agent's opened row, so a gateway has
none of them. `magpie web` is in it by itself in a container that runs
magpie as its app (`gatewaymode.ContainerApp`: PID 1 is magpie or starts
it, as the Docker image does), even when it finds a CLI there that a
subscription's sign-in installed (Cursor's, Devin's); a container that is
a machine you log into (an LXC VPS, a cloud server or GPU box that is a
Docker container) is decided by its agents, as any server is; and when it finds no
agents on its machine, and with `magpie web --gateway`. *Settings › General › Gateway mode* picks Automatic,
On or Off for this machine (it wins over both); Off brings every page back.
The app's own window is never in gateway mode.
`magpie tui` decides it the same way (`magpie tui --gateway` for the flag)
and then has no Agents page; in gateway mode, or with no agent to set on
its machine, it opens on Providers.

For a bind-mounted configuration directory, the directory must be writable by
the non-root container user (uid 65532):

```sh
sudo chown -R 65532:65532 /volume1/docker/magpie/config
```

An example Docker Compose project is:

```yaml
services:
  magpie:
    image: ghcr.io/yetone/magpie:latest
    restart: unless-stopped
    ports:
      # 127.0.0.1: the host alone; every caller outside the container needs a gateway key.
      - "127.0.0.1:3425:3425"
      - "127.0.0.1:3430:3430"
    environment:
      MAGPIE_ADDR: 0.0.0.0:3425
      MAGPIE_PUBLIC_URL: http://<nas-address>:3425
      MAGPIE_WEB_KEY: <random-key>
    volumes:
      - ./config:/config
    command: [web, --addr, 0.0.0.0:3430, --no-open]
```

Open `http://127.0.0.1:3430/?k=<random-key>` through an SSH tunnel to
configure providers, then create a gateway key for each remote agent host.
To let remote agents reach it, change the gateway mapping to `3425:3425` (or
bind it only to the NAS interface or VPN address) and recreate the
container. For Internet access, prefer a
VPN such as Tailscale or WireGuard; a reverse proxy or tunnel forwarding to
Magpie over loopback needs a gateway key from its clients, as the network does.

`MAGPIE_WEB_KEY`, `MAGPIE_UPDATE_HOOK`, `MAGPIE_UPDATE_HOOK_TOKEN` and
`MAGPIE_OTEL_HEADERS` can each stand in a file instead, named by the variable
with `_FILE` at its end, as Docker's secrets are given. The value is then
neither in the compose file nor in what `docker inspect` prints:

```yaml
services:
  magpie:
    environment:
      MAGPIE_WEB_KEY_FILE: /run/secrets/web_key
    secrets: [web_key]

secrets:
  web_key:
    file: ./web_key.txt   # readable by the container's user, 65532
```

magpie reads the file once, as it starts, without the line ends at its end.
With a file it can't read, an empty one, or the variable and its `_FILE` both
set, it says which and doesn't start: a page whose key couldn't be read would
otherwise get a random one.

The image's tags: `latest` is the newest release, and magpie releases
several times a day. `daily` is the desktop app's Daily channel: once a
day at 20:00 UTC, the newest release whose CI run passed, or an urgent one
at once (`.github/workflows/docker-daily.yml` follows
`usemagpie.ai/api/latest?channel=daily`), for Renovate or Watchtower to
update at most daily (with Renovate, pin its digest);
`stable` is the desktop app's Stable channel, one a week. `0.1.N` is one
release, `0.1` the newest of its line, and `edge` every change on `main`.

A magpie in a container can't replace itself, so by default its Update
only says to pull the image. Given an update webhook, its Update asks that
instead: Watchtower's HTTP API, a Portainer or Dokploy redeploy webhook, or
a script of your own that pulls the image and recreates the container. Set
it in Settings › About › Advanced › Update webhook (shown in a container
only), or with `MAGPIE_UPDATE_HOOK` and, when it needs one,
`MAGPIE_UPDATE_HOOK_TOKEN` (one set in Settings comes first). magpie POSTs
it `{"version": "0.1.N", "current": "0.1.M", "image":
"ghcr.io/yetone/magpie:0.1.N"}` as JSON, with `Authorization: Bearer
<token>` when a token is set, follows no redirect, and counts only a 2xx
answer as taken. The version row says what came back: the answer's status,
no answer in 3 minutes (Watchtower answers only once it has recreated the
containers, this one among them, so its answer may never come), or why the
address couldn't be reached. Under `magpie web`, with Automatic updates,
Download updates automatically and Restart automatically on, a newer
version found asks the webhook by itself once nothing is in flight, once a
version (a failed ask is tried again after 30 minutes). `magpie update` in
the container, and an update asked from a remote magpie, ask it too; plain
`serve` has no clock of its own for it. The address and token are this
computer's own: neither is shown again, logged (only the host is), backed
up or synced. With Watchtower beside the magpie above:

```yaml
services:
  magpie:
    # … as above, with:
    environment:
      MAGPIE_UPDATE_HOOK: http://watchtower:8080/v1/update
      MAGPIE_UPDATE_HOOK_TOKEN: ${WATCHTOWER_TOKEN}
  watchtower:
    image: containrrr/watchtower
    command: --http-api-update
    environment:
      WATCHTOWER_HTTP_API_TOKEN: ${WATCHTOWER_TOKEN}
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
```

`--http-api-update` makes Watchtower update only when asked; add
`--http-api-periodic-polls` to keep its own schedule too.

#### LazyCat

On a [LazyCat](https://lazycat.cloud) box (懒猫微服) magpie runs as an
app's service with `magpie web`. With `MAGPIE_WEB_SIGN_IN=lazycat` the page
takes the box's own sign-in for its key: the box's administrators open
magpie from the box's app list (`https://magpie.<box>.heiyu.space`), signed
in to the box, with nothing to paste. The page sets them no cookie of its
own, so signing out of the box signs them out of the page; a browser signed
in with the key's link keeps its cookie. A manifest (`lzc-manifest.yml`) for
it:

```yaml
application:
  subdomain: magpie
  upstreams:
    - location: /
      backend: http://magpie:3430/
  # the gateway's client routes (clientPrefixes, internal/gateway/oneport.go),
  # for agents that aren't signed in to the box: the gateway checks them as
  # everywhere
  public_path:
    - /v1
    - /v1beta
    - /models
    - /chat/completions
    - /responses
    - /messages
    - /images
    - /embeddings
    - /rerank
    - /decisions
    - /audio
    - /videos
    - /realtime
    - /muse-code/models
    - /backend-api/codex
    - /alpha/search
    - /firecrawl
    - /mcp
    - /v0/management
    - /me
    - /deepseek-chat
    - /join
    - /magpie-ca.crt
services:
  magpie:
    image: ghcr.io/yetone/magpie:0.1.N
    command: web --addr 0.0.0.0:3430 --no-open
    environment:
      - MAGPIE_WEB_SIGN_IN=lazycat
    binds:
      # the app's own folder, which the box keeps across updates and the
      # image's user (uid 65532) can write: a folder the box makes for a
      # bind, as /lzcapp/var/config, is root's alone
      - /lzcapp/var:/config
```

The box's ingress sends a browser that isn't signed in to the box's login
page, and puts on every request it passes the app who sent it, in place of
whatever the caller sent: the account (`X-HC-User-ID`), its role
(`X-HC-User-Role`) and what sent it (`X-HC-Source`, `client` for a
browser). The page takes an account whose role is `ADMIN`, from a browser,
each named once, for a request the page itself made or a browser opening
the page in a tab of its own (its Fetch Metadata: `Sec-Fetch-Site`
`same-origin` or `none`, or a navigation to the page from another): the
box's sign-in is the box's cookie, which a browser may send with a request
another app's page on the box makes. Another account, a request another app
or the box itself sent, one with no account, one another page made and one
from a browser that doesn't say where it came from are turned away and told
why; the link with the key, in the app's log, still signs a browser in.
`magpie web` won't start with `MAGPIE_WEB_SIGN_IN=lazycat` without
`LAZYCAT_APP_DOMAIN`, which LazyCat sets in an app's containers, so the
setting isn't taken somewhere else by mistake; that is all magpie can check
of where it runs. The setting says the box's ingress is the only way to the
page's port. The box's sign-in stands in for no gateway key: the gateway's
client routes ask for theirs as everywhere. magpie sends none of the box's
`X-HC-*` headers on to a vendor, the ChatGPT backend or an MCP server,
unless a provider's `PassHeaders` names one.

A `public_path` entry opens its path and what is under it to callers that
aren't signed in to the box (`/v1` opens `/v1/chat/completions`, not
`/v1x`). Keep `/` out of it, so a browser that isn't signed in is sent to
the box's login page. Let nothing but the box's ingress reach the page's
port (3430): not a TCP ingress (`application.ingress`) or the box's LAN port
forwarding. There the box passes every header as the caller wrote it, and
anyone who reaches that port could say they are the box's administrator.
magpie turns away a peer on a public address whatever it sends, but it
can't tell a private one from the ingress: LazyCat's docs
(developer.lazycat.cloud/en/http-request-headers.html) say the ingress sets
`X-HC-*` after authenticating and clears them when it fails, and name no
address for it.
Another app's container reaches the app through the ingress alone, unless
its manifest puts it in the box's own network (`network_mode: host`, as
some of the box's own apps are): from there, as from the box itself, the
page's port can be reached, so such an app is trusted as the box's
administrators are. The gateway's port (3425) can be published: the
gateway checks what reaches it as everywhere, and the box's sign-in
stands in for none of it. magpie takes the app's address from
`LAZYCAT_APP_DOMAIN`, so `MAGPIE_PUBLIC_URL` isn't needed.

### Developing

```sh
make dev
```

builds with `-tags dev` and opens the app with the UI served straight from
`internal/gui/assets`: save `app.css`, `app.js` or `index.html` and the window
reloads itself. With `fswatch` installed (`brew install fswatch`), a change to a
Go file rebuilds and relaunches the app too. The dev build uses its own gateway
port (`DEV_ADDR`, default 127.0.0.1:3426), so a magpie you already run keeps
serving your agents. Point it at a scratch home to keep your real agent
configs out of it:

```sh
HOME=/tmp/magpie-home XDG_CONFIG_HOME=/tmp/magpie-home/.config make dev
```

`MAGPIE_THEME=light|dark` forces the palette and `MAGPIE_DEBUG=1` prints what the
gateway translates.

## Use

```sh
magpie                          # open the app: a window plus the menu bar icon
magpie tray                     # menu bar icon only (use this in your login items)
magpie tui                      # the same thing, in the terminal; serves the gateway while open when no other magpie does; --gateway
magpie web                      # the app's window in a browser (WSL, a server over SSH); --lan, --addr, --no-open, --gateway, --tls-cert/--tls-key
                                # (a new key each run; MAGPIE_WEB_KEY keeps one, for a page run as a service)
                                # (MAGPIE_WEB_KEY_FILE names a file that holds the key, as a Docker secret does)
magpie web link                 # the page's link with its key: with MAGPIE_WEB_KEY set, a log (docker logs, a service's) leaves the key out; --addr
                                # (in a LazyCat app, MAGPIE_WEB_SIGN_IN=lazycat lets the box's administrators in without it)
                                # (behind a reverse proxy, MAGPIE_WEB_URL=https://<the page there> prints the link through it)
magpie serve                    # the gateway alone, no window; --web[=host:port] serves the page too, from the same process
                                # --tls-cert <file> --tls-key <file>: https:// for other computers (see HTTPS under sharing)
magpie https                    # https://: on, off, trust, untrust (this computer), import <files>, remove, ca [--out]
magpie mtls                     # other computers need a client certificate magpie issued: on, off, issue <device>, revoke <device>, list
magpie daemon install           # run magpie serve as a service (systemd, launchd); --web, --lan, --addr serve the page too; --tls-cert/--tls-key, --no-tls
magpie ls                       # list every agent and its current settings
magpie agent sync minimax-code --profile acp-workers   # magpie's models in one agent's config brought up to date now, before a script starts it; its default model, permissions and sessions stay (see below)
magpie agent config codex --gateway http://nas.lan:3425 --key-env MAGPIE_KEY   # an agent's files for another computer, printed, nothing written here
magpie agent config claude-code --gateway http://nas.lan:3425 --key - --model a/m --models a/m,b/n --json   # the key from stdin; --help lists the agents
magpie claude opus              # set a model (agent names accept prefixes: cc, oc, gem …)
magpie codex gpt-5.6-sol
magpie codex effort high        # other fields
magpie codex effort             # one field, as it is now
magpie codex xhigh              # bare effort levels are recognised too
magpie codex deepseek/deepseek-chat   # any catalog model, through the gateway
magpie claude moonshot/kimi-k2.5
magpie claude haiku deepseek/deepseek-v4-flash   # one tier on its own model
magpie claude haiku ""          # back to the main model
magpie codex fast openai/gpt-6.1-sol on   # Codex's requests for it in the vendor's fast mode (off, ultra; the bolt in its model list); with no word, which it is
magpie gemini auth api-key
magpie opencode anthropic/claude-sonnet-5
magpie oc small anthropic/claude-haiku-4-5
magpie mimo anthropic/claude-sonnet-5

magpie save work                # snapshot everything as a profile
magpie use work                 # switch back
magpie profiles
magpie rm work

magpie sync                     # refresh the models.dev catalog and every live model list; one that isn't read is named with why, and stays as it was; a provider's keys that weren't read are counted

magpie settings                 # every setting the window's Settings saves, its value and default (--json too)
magpie settings get usageAlert
magpie settings set noBird on   # checked and saved as the window saves it
magpie settings set redactWords acme,globex
magpie settings set maskingOff on   # masking off as a whole, your own words too; every choice under it is kept for when it is on
magpie settings unmasked-projects add ~/code/site   # send this project's requests to every provider as written while masking is on; in doubt a request is masked (list, remove <folder>, --json)
magpie settings reset theme     # back to its default
magpie settings set dayStart 4   # a day starts at 4:00 (0 to 6): the Usage page and daily and monthly key caps cut days there; the Sessions page does not yet
magpie settings set cardColumns 3   # the Usage page's allowance cards in 3 columns at every window width (1 to 4; 0 fits as many as there is room for)
magpie settings set timeZone Asia/Shanghai   # this magpie's days and times in that zone, not the computer's: Usage, Sessions, the Routing page's days, each card's credits per day, the day card, the TUI and CLI, key caps, the menu bar, quota alerts, and every time the window shows; reset follows the system

magpie quota                    # what is left of every subscription, plan and key balance
magpie quota refresh codex      # read Codex's cards again now (once per 30s)
magpie quota wait codex         # block until a Codex account has allowance again
magpie quota credits me@example.com off   # hold a ChatGPT account at its limit instead of spending credits
magpie quota credits me@example.com last  # spend its credits only after every other account, key and fallback
magpie quota credits me@example.com first # spend its credits before moving to another account

magpie tools                    # the tools magpie's MCP servers give agents, with their parameters
magpie tools generate_image     # one tool in full
magpie tool generate_image "a magpie on a branch, watercolour" --size 1536x1024 -o hero.png
magpie tool generate_image --n 2 --quality high --background transparent "an app icon"   # hero.png, then numbered
magpie tool analyze_image ./shot.png --prompt "what does the error say?"
magpie tool read_video ./clip.mp4 --start 12 --end 13 --fps 20 -o frames/   # its frames and sound, as files
magpie tool web_search "go 1.27 release notes"
```

`magpie tool` calls a tool through the running magpie's own MCP servers
(image generation, image recognition and video reading, web search and plugins' tools), as an
agent's MCP call does, so it has the same tools and parameters, models from
Settings, and the same usage counting. A parameter is `--<param> <value>`; the
words left over are the tool's one required text. An unknown or missing
parameter is refused before anything is called. An image, video or sound it gives is
saved at `-o` (a file or a folder) or in the current folder, never over a file
that is there; `--json` prints the raw answer. It needs magpie running (the
app, `magpie serve` or the service); `MAGPIE_GATEWAY=<url>` points it at
another. For a magpie on another computer, give it a gateway key made there
in `MAGPIE_REMOTE_KEY`. The same two variables point `magpie mcp memory`,
`magpie mcp image` and the other `magpie mcp` servers at it. An app that
takes an MCP server by its URL needs neither: give it
`http://<address>:3425/mcp/magpie/memory`, or `/mcp/magpie/hub` for the MCP
router, with that key as its Bearer token.

In the app, click any value to open a filtered list; type to search or to
enter something that is not listed; `esc` closes the panel. Profiles are the
chips at the bottom: click to apply, `×` to delete, *+ save current* to add.
The *Providers* tab of the window lists your providers with the agents on
each; click a row to change the key or the exposed models, *Test* it, or
click an agent icon to point that agent at one of its models. *Add
provider* shows the presets as tiles: pick one, paste the key.

In *Usage → Requests* and the tray's *Usage* tab, click a daily bar to see
that day's totals and details. Other days turn gray; click the selected day
again to return to the whole period. Changing the period clears the selection.

On macOS, *Settings → Preferences → Session terminal* chooses which installed
app opens a session from the terminal button in *Usage → Sessions*. The list
contains apps registered to open `.command` files, with the current system
default listed once. With no saved choice, magpie follows that default, or
Terminal when the default is not a terminal. The *Resume* button still copies
the command.

Rex (superlogical.com/rex) is listed too when its `rex` program is found,
on `PATH` or inside a `Rex*.app` in `/Applications` or `~/Applications`
(only a native program counts, so the Perl tool also called `rex` is not
taken). Rex claims no `.command` files, so magpie opens it through its CLI,
in a Rex session of its own labelled `magpie`. Outside Rex, `rex run` with no
`-s` adds a tab only when Rex has exactly one session: with none or several it
exits 3 (not found or ambiguous), and the CLI can't tell which session the app
shows. So magpie finds its session with `rex ls --json` and runs
`rex run -s <its ID> --label=<session or agent> -- /bin/sh -c '<command>; exec $SHELL -l'`,
then names the new tab with `rex window rename`. With no such session (or one
that ended since the list) it runs `rex new magpie --window=<session or agent> -- …`,
whose first tab is so named. A tab added from outside shows only in the
app's sidebar, so magpie then brings Rex forward and asks the app to go to
it: it takes the client of kind `app` from `rex client list --json` (the one
attached to its session, else the last app connected) and runs
`rex -C <client> do session.select session_id=<session> window_id=<tab>`.
That needs *Remote Control* on in Rex's settings; with it off, with no app
connected, or with no answer in 3 seconds, the tab stays open where it is.
When Rex's server can't be reached (exit 4) it says to open Rex. The same applies to an agent's *Open in terminal* and a
carried-over session (StringKe, #4565;
[`terminal_rex.go`](../internal/gui/terminal_rex.go)).

Keys in the terminal version:

| Key        | Action                                |
| ---------- | ------------------------------------- |
| `↑` `↓`    | choose agent                          |
| `←` `→`    | choose field (model, effort, small …) |
| `↵`        | open the picker                       |
| type       | filter; enter accepts custom values   |
| `s`        | save current setup as a profile       |
| `p`        | apply or delete (`ctrl+d`) a profile  |
| `S`        | sync the model catalog                |
| `q`        | quit                                  |

Agents read their config at startup, so a running session keeps its model
until you start a new one. In Claude Code, `/model` switches an open session.
When the model is a routing group, what the group routes to can change under an
open session: it follows at its next turn.

### Moving to another machine

```sh
magpie backup                   # writes magpie.magpie-backup, asks for a passphrase twice
magpie backup --no-keys ~/b.magpie-backup   # the same with no API keys in it
magpie restore magpie.magpie-backup         # on the other machine
magpie restore --no-agents b.magpie-backup  # providers, settings, profiles; agents left as they are
magpie restore --no-library b.magpie-backup # the library here left as it is
magpie backup --no-usage ~/b.magpie-backup  # no usage history in it
magpie backup --no-skills --no-mcp ~/b.magpie-backup # the library without its skills and MCP servers
magpie restore --no-mcp b.magpie-backup     # the MCP servers here left as they are
magpie restore --plugins b.magpie-backup    # its plugins installed without asking; --no-plugins: none
```

`--no-skills` and `--no-mcp` leave the library's skills or MCP servers out
of a backup, or out of a restore: the computer restoring keeps its own. A
backup made so needs a magpie that knows it (v0.1.5446 or later); an older
one says to update instead of reading it as every skill or server removed.
Between a Mac or Linux and Windows a server's start written for the other
system never replaces this computer's, and a path in the other computer's
home is read in this one's when the file is there.

A backup holds your providers (with their keys, unless `--no-keys`), the
pictures picked for them, the settings, the profiles, every agent's model and
the library (unless `--no-library`): the instruction sets, the MCP servers and
the skills with their files, templates and other binaries included (a file
over 16 MB is left out, and so are the biggest once the skills' files come to
32 MB; restoring keeps the copy of such a file the other machine already
has). Without keys, a
server's environment variables and headers that look like a key go empty.
Gateway credentials, their names, ids and disabled state travel encrypted
with Settings too. Restoring Settings replaces the gateway-key store with
the backed-up one. `--no-keys` leaves gateway credentials and their legacy
mirror out; restoring it preserves the destination's existing keys instead.
Restoring the library replaces the one there — what it replaces is kept with
the library's backups — and writes it into the agents on that machine.
It is encrypted on your machine (AES-256-GCM, the key derived from the
passphrase with PBKDF2-SHA256); nothing in it can be read without the
passphrase. Restoring replaces providers with the same id and adds the rest;
one that came without a key keeps the key already there. Agent models are set
only for agents installed on that machine. Subscriptions are not in it: sign
in to them on each machine. Their model picks and settings come along, and
show once signed in; the restore, and a sync's status on the other machine,
name the ones still to sign in to. The plugins added from npm or git come
along too (without keys, an option whose name looks like a key is left out);
a plugin's sign-in is not carried, a plugin already there is left as it is,
and one removed on one machine stays on the others. Restoring installs them,
since v0.1.1225. It names the ones that aren't there yet first, a git one by
its address, and asks: Import in the app shows them under a ticked
*Install these, not on this computer yet*, and Import again installs the
ones shown; `magpie restore` asks once. `--plugins` installs them without
asking and `--no-plugins` none. With no terminal to ask on and neither flag,
none is installed, and the restore names them: a script that restores a
backup with its plugins needs `--plugins`. One whose package turns out to be
a plugin already there, from another address, isn't added, and the restore
says so. A plugin added from a folder or a file is never in a backup: making
one and restoring it both name the ones left out (sync carries them, see
below). The usage history comes
along too (unless `--no-usage`): every call in `usage.jsonl`, gzipped, and
the quota cards' history. Restoring merges it with the history there: a call
already there is never added again, so restoring the same backup twice counts
nothing twice (`magpie restore --no-usage` leaves it out). The labels you put
on sessions go with the usage history, and are merged the same way: of two
changes to one label of a session, the later stands. Piped
in, the passphrase is the first line of stdin.

### Keeping machines in sync

*Settings → Sync and backup → WebDAV, S3 or GitHub sync* keeps the same backup
on a server and brings every machine up to date with it, every 3 minutes while
the gateway runs. Choose one of these:

- **WebDAV**: a folder on a WebDAV server such as 坚果云, Nextcloud or a
  Synology.
- **S3**: a bucket on AWS S3, Cloudflare R2, Backblaze B2, MinIO, Garage, a
  NAS or any other S3-compatible server.
- **Azure Blob**: a container in an Azure Storage account, reached with the
  container's SAS URL or the account key.
- **Google Drive**: a folder in your My Drive, signed in with Google in the
  browser. No key is pasted. Only in a build that has magpie's Google
  client; others don't offer it.
- **GitHub**: an existing repository, using a fine-grained token
  with Contents read and write permission. The repository must be private:
  sync refuses a public one, whose history would give anyone every sealed version.
  The address can include a folder, such as `github://owner/repo/magpie-sync`.
  Each update is a commit to that branch, so the repository also provides a
  history of the encrypted backup.

The file is sealed on your machine with the passphrase, so the server only
ever stores ciphertext. Each machine writes only over the version it read (a
conditional write), so an update that another machine made in between is
merged rather than lost.

A change to an agent's model (or any of its fields) on one machine reaches
the others. When sync changes one on a machine and you set it back there,
that machine keeps its own: the other machines' picks no longer change it
there, and its picks stay there, while everything else keeps syncing.
Settings → Sync lists those fields under **Kept on this computer**, and
**Follow the others** takes the synced value again.

A plugin added from a folder or a file goes to the other machines too, as part
of the providers, with its files, whether it is on and its options (without
keys, not the ones whose name looks like a key). There it is a copy in
magpie's own folder, `plugins/synced`, and its dependencies are installed
again. Your folder is only read, on the machine you added it on:

- An edit in your folder reaches the copies within about 15 minutes, or at
  once with **Sync now** on both sides.
- Removing the plugin on any machine removes it on all of them. Your folder
  stays as it is, and so does a copy whose code was changed.
- A copy whose code was changed on its machine isn't updated. Settings → Sync
  says so, and **Update** (`magpie webdav update-plugin <plugin>`, the same
  for `s3`, `azure`, `drive` and `github`) takes the newer version and keeps
  the changed files in magpie's `sync/plugins` folder.
- When a machine already has a plugin of that name with other code, the copy
  comes switched off beside it; removing that copy removes it on that machine
  alone. With the same code, no copy is made.
- Dependencies (`node_modules`), `.git` and other dot folders, logs and
  databases are left out. The dependencies are installed again on the other
  machines; when that fails, the status there says why, and it is tried again
  an hour later, or at once with **Sync now**.
- Files whose name says they hold secrets (`.env`, keys, tokens) and files
  over 16 MiB stay on the machine too, and so do the biggest ones of a plugin
  over 32 MiB; the status names these. When one of the big ones is code, or
  the plugin has more than 5,000 files, it isn't carried at all, and the
  status says so.
- Every machine needs a magpie that has this. An older one syncs the rest as
  before and leaves these files alone.
- What sync did to these plugins isn't in the preview before the first sync,
  and undoing a sync leaves them as they are.

With usage shared, the server keeps the last 90 days of each machine's, and a
machine set up later gets what is there. **Usage kept on the server**
(`magpie webdav usage-days 90|365|all`, the same for `s3`, `azure`, `drive`
and `github`) keeps a year of this machine's usage there, or all of it:

- It is set on each machine, for its own usage. The others read whatever is
  there, so nothing has to be set on the machine that is new.
- Only the days the server doesn't have are put; those it has stay as they
  are. A long history takes several syncs, 100 days at most in each.
- Going back to fewer days takes the older ones off the server at the next
  sync. They stay on this machine and on those that have them already.
- Every machine needs a magpie that has this. An older one reads the last 90
  days, as before.

The Artifacts pages go too when **Artifacts** is ticked in the sync's form
(`magpie webdav set artifacts=yes`, the same for `s3`, `azure`, `drive` and
`github`), on each machine that should have them. It is off by default. Every
page goes with all its versions, sealed with the passphrase:

- A page's data, comments, permissions and shared link stay on their own
  machine, and so does a version with more than 32 MiB of new files. The
  status names the pages whose newest version is one of those. **Largest page
  to sync** in the sync's section raises that to 128 MB, 512 MB or 1 GB for
  the pages of this machine (`magpie webdav page-size 32|128|512|1024`, the
  same for `s3`, `azure`, `drive` and `github`). Such a version goes in parts
  of 8 MiB, over several syncs if it has to, and the other machines take it
  whatever they are set to, from a magpie that knows of parts on.
- A page deleted on one machine is deleted on the others. Where it has data,
  comments or a shared link, it is archived instead.
- When two machines change the same page before they sync, both pages are kept:
  one at the page's address, the other at a new one.
- Turned off on a machine, its pages stay there and leave the server, except
  those another machine still syncs.
- A GitHub repository keeps everything that was ever synced in its history,
  deleted pages too (sealed, as all of it is), and grows with every version.
- What this did isn't in the preview before the first sync, and undoing a sync
  leaves the pages as they are.

```sh
magpie webdav on https://dav.jianguoyun.com/dav/ user=me@example.com
magpie s3 on s3://my-bucket/magpie endpoint=https://<account>.r2.cloudflarestorage.com access-key-id=…
magpie s3 on s3://backups endpoint=http://nas.local:9000 path-style=yes access-key-id=…
magpie s3                       # where it syncs to and how the last sync went; magpie s3 now, off
magpie azure on https://<account>.blob.core.windows.net/<container>/magpie
magpie drive on folder=Backups   # signs in with Google in the browser
magpie github on github://owner/private-backups/settings branch=main
magpie github                   # where it syncs to and how the last sync went; magpie github now, off
```

For S3:

- `endpoint` is empty for AWS.
- `region` defaults to `us-east-1`, or to `auto` on R2.
- `path-style=yes` puts the bucket in the path, which MinIO and most servers
  you run yourself need.
- `user-agent=` is an app's name, for a server that takes a key only from the
  app it was made for, and answers 401 AccessDenied to any other:
  `user-agent=rclone/v1.71.0` on 中科院数据胶囊 (`s3.cstcloud.cn`) with a key
  made for Rclone. WebDAV sync has it too, for an app's password
  (`user-agent=Zotero/8.0`). In Settings it is **User-Agent**, under
  **Advanced** in the sync form. `user-agent=` alone takes it away.
- The secret is asked for and saved like the WebDAV password. It is used only
  with the endpoint and access key it was given for.
- The bucket must already exist.
- The access key needs to read and write `<prefix>/magpie/`. On AWS it also
  needs to list the bucket.
- A server without conditional writes is supported. There magpie checks the
  object's ETag just before each write. Two computers that write in the
  same moment can both pass that check (Aliyun OSS, #1776), and the later
  write is the one kept. The other computer notices at its next sync, a
  few minutes later. It finds a file other than the one it wrote, so it
  merges again from before its own write: what it changed goes back up
  beside the other computer's change. It never takes the other's file as
  having seen its own.
- Shared usage is reconciled only after a complete S3 listing. A missing or
  repeated continuation token, or a listing still truncated after 100 pages,
  reports a sync error and keeps previously downloaded usage days in place.

For Azure Blob:

- Settings → Sync → **Azure Blob** takes the container's SAS URL, pasted
  whole (Storage account → Containers → the container → Shared access
  tokens). Give the SAS Read, Add, Create, Write, Delete and List. The
  account key goes under **Advanced** instead.
- `magpie azure on <the container's URL>` asks for the SAS token (the
  whole SAS URL is taken too) or the account key. Neither is accepted in
  a command line. The one saved is used only with the storage account it
  was given for.
- `endpoint=` is for another Azure cloud, or for the emulator
  (`http://127.0.0.1:10000/devstoreaccount1`). The container must already
  exist.
- Writes are conditional, as on S3. Shared usage is reconciled only after
  a complete listing: a repeated marker, or a listing still unfinished
  after 100 pages, reports a sync error.
- With sync on Azure Blob, the request archive goes to the container, as
  it does to an S3 bucket.

For Google Drive:

- Settings → Sync → **Google Drive** → **Sign in with Google** opens
  Google's page in the browser. Once allowed there, the form says the
  account; the folder in My Drive is under **Advanced** (none is My Drive
  itself). `magpie drive on [folder=…]` does the same from the CLI, and
  prints the page's address too.
- magpie asks Google only for `drive.file`: it sees and changes the files
  and folders it made itself, never the rest of your Drive. A folder you
  made by hand isn't one it can see, so a `folder=` of that name gets a
  folder of magpie's own beside it.
- The sign-in is kept on this computer like any sync password, used only
  with the Google account it was made with, and never put in a backup, the
  synced file or **Copy setup**. Each computer signs in itself. Google ends
  it when the account's password changes or magpie's access is removed
  (Google Account → Security → Third-party connections); sync then says to
  sign in again.
- Drive has no conditional write magpie can rely on, so each write first
  checks that the file is still the revision this computer read, as on an
  S3 server without conditional writes, and a write that lands in the same
  moment as another computer's is merged again at the next sync. Shared
  usage is reconciled only after a complete listing.
- Google sends the browser back to this computer (`127.0.0.1`), so sign in
  from a browser on the computer magpie runs on, not from another one over
  the LAN or magpie web.

For GitHub:

- Create the repository before enabling sync. Leaving Branch empty uses its
  default branch. For an empty repository, the first encrypted backup creates
  the initial commit on that default branch. A selected branch other than the
  default must already exist.
- Give a fine-grained token access to this repository with Contents read and
  write permission. It is asked for by the CLI, never accepted in a command
  line, and is saved separately from the library's GitHub token.
- Folder is optional. Files go in `<folder>/magpie/`; every changed backup
  creates a commit. Unchanged setup creates no backup commit.
- Use the same encryption passphrase on every computer. It must differ from
  the GitHub token. The token and sync connection settings stay on each computer.
- The file limit is 64 MiB. Repository history retains encrypted old versions,
  including usage files if sharing is enabled.
- Switching between WebDAV, S3, Azure Blob, Google Drive and GitHub keeps the other services' settings
  and credentials for switching back; one service syncs at a time.

## OTLP export

Settings → Observability can export gateway request metadata over OTLP/HTTP,
as JSON, or as Protobuf to a collector that answers JSON with 415 (Phoenix):
magpie changes over by itself. Export is off by default. Set the collector's
base URL and optional headers, then enable **OTLP export**. **Export metrics**
is separately off by default; enable it for a collector that accepts duration
and token histograms. No restart is needed for saved settings. The export is
the built-in plugin `otel` (Observability in Plugins › Built-in), which stays
on while settings or the environment say to export.

For `magpie serve`, environment variables override the saved preferences:

```sh
MAGPIE_OTEL_ENABLED=true MAGPIE_OTEL_ENDPOINT=http://localhost:4318 magpie serve
```

- `MAGPIE_OTEL_ENABLED`: `true` or `false`; an endpoint alone does not enable export.
- `MAGPIE_OTEL_ENDPOINT`: an HTTP(S) base URL; `/v1/traces` and `/v1/metrics` are appended.
- `MAGPIE_OTEL_HEADERS`: comma-separated `name=value` pairs, for example
  `Authorization=Bearer%20token`. Percent-encode spaces and commas in values.
- `MAGPIE_OTEL_METRICS`: `true` or `false`, off by default.
- `MAGPIE_OTEL_SESSIONS`: `true` or `false`, off by default; trace supported local
  agent interactions from newly recorded session events.
- `MAGPIE_OTEL_BODIES`: `true` or `false`, off by default; sends each call's
  request and reply as the trace's Langfuse input and output.
- `MAGPIE_OTEL_BODIES_WHOLE`: `true` or `false`, off by default; with bodies on,
  keeps them entire rather than cut at 256 KB. A long reply is written to a
  temporary file; a body too large for the collector is still refused.
- `OTEL_RESOURCE_ATTRIBUTES`: the standard OpenTelemetry variable, merged into
  the resource of both traces and metrics, for example to tell servers apart:

  ```sh
  OTEL_RESOURCE_ATTRIBUTES='service.instance.id=magpie-prod-01,host.name=server-a,deployment.environment.name=production' \
    MAGPIE_OTEL_ENABLED=true MAGPIE_OTEL_ENDPOINT=http://localhost:4318 magpie serve
  ```

  Comma-separated `key=value` pairs, as the
  [OTel resource SDK spec](https://github.com/open-telemetry/opentelemetry-specification/blob/main/specification/resource/sdk.md#specifying-resource-information-via-an-environment-variable)
  has them: keys and values are trimmed and percent-decoded (write `,` as
  `%2C`, `=` as `%3D` and `%` as `%25`; `+` stays a plus), every value is a
  string, and the last of a repeated key wins. Any invalid entry (no `=`, an
  empty key, a bad escape, bytes that aren't UTF-8 once decoded, an empty
  entry such as a trailing comma) discards the whole variable: magpie logs
  which entry, never its contents, and exports with the default resource.
  Nothing else about the machine is looked up or sent.
- `OTEL_SERVICE_NAME`: the resource's `service.name`, over a `service.name` in
  `OTEL_RESOURCE_ATTRIBUTES`. With neither set, or set empty, it is `magpie`.

  Neither variable turns export on, and both are read in the process that
  exports (the app, or `magpie serve`), so restart it after changing them.

For Langfuse, pick **Collector › Langfuse**, then the host (Cloud EU
`https://cloud.langfuse.com`, Cloud US `https://us.cloud.langfuse.com`, Cloud
Japan `https://jp.cloud.langfuse.com`, or **Self-hosted** with your own
address, which also takes any other Langfuse Cloud address, such as
`https://hipaa.cloud.langfuse.com`) and the project's public
and secret keys (Langfuse › Settings › API Keys). magpie saves them as the
endpoint `<host>/api/public/otel` and the header
`Authorization: Basic <base64(public-key:secret-key)>`, kept with the other
OTLP headers (left out of a backup without keys). Nothing is saved until both
keys are there. A first setup also adds `x-langfuse-ingestion-version: 4`
(Langfuse's docs: without it, OTLP data can show up to 10 minutes late), turns
metrics off, since Langfuse takes traces only, and turns export on. A Langfuse
endpoint set up by hand opens in this view with its keys filled in, and
changing a key or the host keeps every other header and the metrics and
export choices as they were. Switching from another collector leaves that
collector's headers behind. For `magpie serve`, the same values go in the
environment: `MAGPIE_OTEL_ENDPOINT=https://cloud.langfuse.com/api/public/otel`
and `MAGPIE_OTEL_HEADERS=Authorization=Basic%20<base64(public-key:secret-key)>,x-langfuse-ingestion-version=4`.

Traces include agent, provider, model, token counts (including cache and
reasoning), HTTP status, timing, route ID, and the name of the gateway key the
request came with (`magpie.gateway_key.name`, absent without a key; never the
key's ID or secret). Attempts with the same route ID
share a trace ID. With **Trace agent
conversations** on, each span of a request also carries its conversation as
`session.id`, so Phoenix's Sessions, Langfuse's and any backend that follows
OpenTelemetry's name group a conversation's requests: the session ID the agent
sends, or, for an agent that sends none (Antigravity's CLI), an ID magpie makes
by hashing how the conversation opens, which holds none of its text. Without a
session of its own, an SDK's or an unknown client's call and an agent's helper
call (a title, a web search) have no `session.id`. Metrics never carry it. Chat, Responses, Anthropic and Gemini gateway requests
also export a parent request span and child spans for every routing attempt,
including unbilled failures, retries and fallbacks, so Langfuse can render a
waterfall. A valid incoming W3C version-00 `traceparent` connects these spans
to the caller's trace. Attempt spans carry token usage; the parent does not
duplicate it. Attempt timings include any wait for a concurrency slot, while
routing and retry delays remain visible as gaps inside the parent span.
Tool execution inside the caller is outside the gateway's trace.

Generation spans include `gen_ai.agent.name` with the recorded agent ID when
it identifies a registered built-in or plugin agent or workflow (#9085).
`magpie.agent` retains its recorded value on every span. Generic clients,
SDKs, unknown labels and Magpie's own routing label omit the standard agent
name. Model calls keep their existing operation name, such as `chat`.
The standard agent name adds no metric dimension.

Model-call spans also send estimated USD input, output and total costs to
Langfuse via `langfuse.observation.cost_details`, using the same effective
prices as Magpie's usage ledger (custom prices first, then catalog prices).
Input cost includes cache reads and writes; reasoning tokens are already
included in output cost. Explicit zero prices are exported too. Unknown
prices are omitted so Langfuse can use its own model pricing. Parent and tool
spans carry no costs, avoiding duplicate counting. Subscription costs at
catalog prices are API-equivalent estimates, not subscription charges.

Enable **Trace agent conversations** to instead export one trace per
user interaction, grouping model calls and tool executions under an agent
root. Conversation IDs group those traces into sessions (`langfuse.session.id` and
`session.id`). Gateway traces
remain available until a visible local store covers that exact agent/session.
For Codex and Pi, a readable session header establishes readiness without
waiting for a model/tool span. The first request checks a header bounded to
256 KiB when needed (including Codex base instructions); subsequent polls keep
idle sessions ready while their files remain among the reader's 200 newest main
files. Claude children have a separate 200-file quota and share the same 8 MiB
polling read budget. Header checks never upload history or bodies. Discovery is shared across
request IDs for two seconds. The request that refreshes discovery waits for the
scan; other unresolved concurrent requests retain gateway traces without waiting.
Polling reuses headers by path, size and mtime.
Other adapters still use recent observations (five minutes).
Only loopback requests without a gateway key can be deduplicated. The native
client session ID takes precedence over a Magpie routing override; unknown
sessions retain gateway traces, including WSL mirrored and Docker Desktop
clients whose sessions are not visible locally. Requests without a session ID
fall back to recent observations for that agent.
Claude Code/Cowork readers also follow `<session>/subagents/*.jsonl` and
`agent-*.jsonl` in any folder below it, as a workflow's (ultracode)
`<session>/subagents/workflows/<run>/` (not its `journal.jsonl`). Child
interactions share their parent session and use separate trace/span IDs, even
when a user UUID is copied. Child final responses are combined across content
blocks and exported when the transcript is unchanged for two seconds; no
`turn_duration` is required.
Their start times remain inferred; a parent tool link is not guessed. Main-thread calls can therefore be deduplicated. Claude
tool-less small requests (`max_tokens` at most 4096), including title/haiku
helpers, retain gateway traces because they may not enter a transcript. This
conservative rule can retain a short tool-less main request as well. Explicitly
classified auxiliary calls also retain gateway traces for other agents. This
includes Codex calls with an explicit kind (subagent, review, memgen, title or
compact): even if a child has a readable rollout, these can appear twice. Only
its unclassified calls use local-session deduplication; a rollout alone does not
prove every auxiliary request was recorded. Keyed and non-loopback clients
always retain gateway traces. Magpie reads new events from local session stores
every two seconds; it does not upload
completed history when enabled. Restarting or changing the destination starts
an observation window. Span IDs remain stable across repeated records.

Pi and Codex have been tested end to end with real clients. The other adapters
are covered by format fixtures but have **not been tested end to end**.

Supported clients and formats:

| Client | Local store | Timing |
| --- | --- | --- |
| Codex | JSONL rollouts (`token_usage_record`, `item_completed`, `response_item`) | Recorded operations and paired native tools; inferred model/native-tool intervals |
| Pi | Version-3 JSONL; optional `timing-final` | Recorded model times; inferred tool intervals |
| Oh My Pi | Pi-compatible JSONL, including `model_usage` | Pi timing; auxiliary calls have inferred zero duration |
| Claude Code / Cowork | `projects/**/*.jsonl` (a project's sessions and those in folders below it), `<session>/subagents/*.jsonl` and `agent-*.jsonl` at any depth below it, repeated assistant blocks and paired tool results | Inferred model/tool starts; recorded transcript boundaries |
| OpenCode | SQLite V1/V2 (`message`/`part` or `session_message`); legacy JSON storage | Recorded model and tool timestamps |
| Gemini CLI | `~/.gemini/tmp/*/chats/session-*.json[l]`, including patches and rewinds | Inferred intervals from message/tool event boundaries |

The adapters follow upstream schemas:
[OpenCode V1](https://github.com/anomalyco/opencode/blob/dev/packages/schema/src/v1/session.ts),
[OpenCode V2](https://github.com/anomalyco/opencode/blob/dev/packages/schema/src/session-message.ts),
[Gemini CLI](https://github.com/google-gemini/gemini-cli/blob/main/packages/core/src/services/chatRecordingTypes.ts),
[Oh My Pi](https://github.com/can1357/oh-my-pi/blob/main/packages/coding-agent/src/session/session-manager.ts).
Claude transcript records are checked against local Claude Code sessions;
its [hook documentation](https://code.claude.com/docs/en/hooks) describes
transcript locations. Separate subagent transcripts are not joined: the parent
agent's task/delegation tool is included, but its children's internal work is
not yet linked. No hooks or client changes are required.

Polling uses a soft 8 MiB reading budget and up to 200 recent files per store.
JSONL files are read incrementally; incomplete lines wait for the next poll.
OpenCode SQLite is opened read-only, including WAL changes, and unchanged
stores are skipped. SQLite message/part updates are read incrementally in bounded
batches on separate read-only connections; oversized conversations resume on the
next poll. OpenCode retains up to 256 messages and an 8 MiB body window per
session; individual rows above 8 MiB export metadata only. Legacy JSON and
Gemini snapshot reads cap at 32 MiB; Gemini retains the current prompt plus
255 recent messages.
Completed observations are deduplicated with bounded metadata. Claude's final
response and Gemini's final token records may take one extra poll to settle.

Inferred timings carry `magpie.timing.source=inferred`. Tool arguments/results
and user input/output follow **Include request and response bodies**, masking
secrets and respecting the whole-body preference. Session directory/title
metadata, credentials and account names are not exported.

Conversation tracing replaces standalone gateway traces for these local
clients to avoid duplicate token usage. Unsupported clients and remote
forwarded requests retain gateway tracing; the local usage ledger is unchanged.
This mode shows agent activity rather than gateway retries or provider-routing
details. It reads this computer's local sessions, including calls made without
Magpie as the proxy.

Metrics group duration and input/output token histograms by agent, provider,
model, operation, error status and gateway key name. Each gateway key name
multiplies a metric's series (one set per name requests came with), which
matters to a collector that limits or bills by series; a name is not unique,
so keys sharing one are counted together. Prompt/reply text is exported only when
**Include request and response bodies** is enabled (`MAGPIE_OTEL_BODIES=true`);
secrets are masked and each body is limited to 256 KiB unless **Include the
whole bodies** is enabled. Conversation IDs are exported only with
conversation tracing; provider account names/keys are never exported.

Whole bodies increase transient memory and allocation costs during read-back,
secret scrubbing and JSON encoding; a 32 MiB request and reply can roughly
double total allocations compared with truncated export. The export limits
queued bodies to 128 MiB, but this does not bound in-flight processing memory.
Recent calls retain only the first 256 KiB of each body.

Export runs in the background with a bounded queue (128 records) and batches
of up to 32 records, flushed every five seconds. A full queue drops telemetry
without delaying gateway requests. Network errors and HTTP 429/502/503/504
are retried up to two times, with retry delays capped at 60 seconds; other
errors and partial rejection are logged
without the collector's response body. Each HTTP attempt times out after
three seconds. Graceful gateway shutdown allows at most three seconds to
drain; `magpie serve` currently exits on SIGTERM without draining, so its last
batch may be lost. This is best-effort export; local usage records remain
available if it fails.
Requests follow magpie's proxy setting, with loopback collectors going direct.
Queued records are discarded if export is disabled or the destination or
credentials change before sending. Redirects are not followed.
Backups without keys omit OTLP headers; restoring one preserves this machine's
headers only when the collector endpoint is unchanged.

## Mirrors

The Plugins page's **Mirrors in China** (国内镜像) switch has what that page
downloads asked of a mirror in China first and of its official address
after: npm's registry (plugin packages, their versions and search) at
`registry.npmmirror.com`, Bun's releases at npmmirror's binary mirror, and
the plugin list at jsDelivr (`cdn.jsdelivr.net/gh/magpie-community/plugins`).
Each is a copy of the very file — Bun's zip is still checked against Bun's
SHA-256s, and a package against the integrity npm gave — and what the
mirror hasn't copied yet is asked of the official address. npm's weekly
download counts stay npmjs's own. `bun add` is pointed at npmmirror too,
unless `BUN_CONFIG_REGISTRY` or `NPM_CONFIG_REGISTRY` names a registry
already. The switch never sends anything through a proxy such as
gh-proxy.

Mirror fallback is off by default. Set `MAGPIE_MIRRORS=on` to use it. When
it is on, the official source is tried first; a mirror is only tried after
a network error, HTTP 429, HTTP 5xx, or GitHub's rate-limit 403. The
defaults are `registry.npmmirror.com` for npm and `gh-proxy.com` for
GitHub. `MAGPIE_NPM_REGISTRY` and `MAGPIE_GITHUB_MIRROR` replace them.

Only two downloads are checked against a checksum that does not come from
the mirror: Magpie's own update assets (their SHA-256 comes from the
unmirrored update feed) and Bun's zip. Bun's default version carries its
SHA-256s in the code, so it can be downloaded through a mirror even when
Bun's official `SHASUMS256.txt` is unreachable; a newer Bun still needs
that official file. Skill tarballs always use the official source, and the plugin-market
registry does unless the Mirrors in China switch is on (jsDelivr, above). npm metadata, plugin README/search results and
version checks are not checksummed; a mirror can report a different
version.

The official source and a mirror share one request budget, so a hanging
official source doesn't make the whole wait twice as long.

Requests that carry credentials, such as an `Authorization`, `Cookie`,
API key, or URL userinfo/query token, never use a mirror; they go to the
official source alone.

```sh
MAGPIE_MIRRORS=on \
MAGPIE_NPM_REGISTRY=https://registry.example.com \
MAGPIE_GITHUB_MIRROR=https://gh.example magpie serve
```

## Files

magpie's folder, `~/.config/magpie`, is kept flat on purpose: backups,
sync, Docker volume mounts and older magpies all find each file by its
name there (#2028). Below, each file says what it is for. A `.lock`
beside a file is held while it is written, across magpies; a `.bak` is
the copy made before a write.

What you set:

- `settings.json` — Settings
- `providers.json` — your providers, keys included (0600); `pluginLeft` in it
  keeps a removed plugin's model picks until it is added again
- `profiles.json` — saved profiles
- `library.json`, `library/` — the library: its instructions, skills, MCP
  servers and hooks, and the agents each goes to
- `plugins.json`, `plugins/` — the plugins added, and their packages
- `plugins.yml` — which built-in plugins are on, and each one's config
- `caller-keys.json` — the gateway keys you made for other callers (0600)

Accounts and sign-ins:

- `logins.json` — the subscription accounts signed in through magpie
  (0600)
- `plugin-auth.json` — the plugins' sign-ins (0600)
- `mcp-signins.json` — sign-ins to MCP servers (0600)
- `cli-identity.json` — who an agent's own CLI last said was signed in
  (`cursor-agent about`), so a start doesn't wait for the CLIs
- `redact.key` — the key behind the placeholders privacy masking puts in
  place of what it hides
- `redact-sent` — where privacy masking masked each text it sent before,
  by a keyed hash of the text and nothing of a value, so a conversation
  goes on with the same bytes, and its vendor's cache, after a restart

What magpie set on your agents:

- `stash.json` — values magpie replaced, restored on switch-back
- `applied.json` — what magpie last set on each agent, and when
- `migrations.json` — which subscriptions moved to their plugin
  ([Built-in subscriptions that a plugin serves](../AGENTS.md))

The gateway and usage:

- `usage.jsonl` — one line per request: the Usage page's numbers
- `routing/` — each day's routing attempts (`<date>.jsonl`, the day in
  magpie's time zone), the Routing page's history
- `affinity.json` — which key or account answered each conversation, so a
  restart keeps it there while the vendor has it cached
- `turn-rules.json` — what a smart group's rules decided for each
  conversation (its rule, reasoning and who answered it), so a turn after a
  restart keeps the member and reasoning its cache is under
- `dynamic-learned.json` — how your turns went with each model on each kind
  of task, for Smart routing: numbers and model names, nothing of what was
  said, sent nowhere
- `speeds.json` — how fast each model at each account answered lately, for
  Smart routing and Speed first: account ids, model names and numbers, sent nowhere
- `vision-cache.jsonl` — successful inline-image descriptions reused after a
  restart (0600); `vision-cache.jsonl.lock` serializes writers during handover
- `served.json` — when each account and key last answered
- `quotas.json` — the last allowance each account reported
- `quota-history.json`, `balance-history.json` — allowance and balance
  readings over time, for the Usage page's charts
- `quota-misses.json` — each account's stretches with no new allowance
  reading and why (a failed read, a cached reading that stood in), for the
  Usage page's charts
- `usage-alerts.json` — the usage alerts already shown, so a restart
  doesn't show them again
- `checkin-alerts.json` — the failed check-ins already told of, so they
  aren't told again
- `client-shapes.json` — the headers the gateway last let through for each
  client, and the `client_metadata` of Codex's last Responses body, for a
  test asked as that client (from the CLI too)
- `gateway-sessions-hidden.json` — gateway sessions you deleted
- `session-labels.json` — the labels you put on sessions: each session's id,
  its labels and when each was put on or taken off (0600). It goes to your
  other computers with shared usage, and into a backup with its usage history
- `session-titles.json` — with session titles shared by sync
  (`session-titles=yes`), the masked titles this computer has put on the
  server (0600). It goes once they are off the server again
- `kept-calls/` — what the calls of sessions you deleted, or whose files
  went, spent, numbers only, so Usage still counts them

Kept for the window:

- `icons/` — providers' icons, fetched once
- `plugin-icons.json`, `plugin-providers.json`, `plugin-updates.json` —
  plugins' icons, the providers each serves, and what the last look at
  npm found for them (updates waiting, and the ones made)
- `trash/` — deleted sessions, until you empty it or restore them
- `last-version`, `whatsnew-quiet-day` — the version that ran last, for
  What's new, and the day you said not to show it again
- `start-menu-shortcut` — the Start menu shortcut was made (Windows)
- `install-id`, `stats-sent` — the [user count](#counting-users)'s
  random id and the last day it went
- `runtimes/bun/` — on an installed Linux or macOS, the Bun plugins run on,
  kept out of the cache, which gets emptied (#8376, #11615); on Windows and
  in a portable magpie it is in the cache

In `~/.cache/magpie`:

- `bun/<version>/magpie-bun` — the Bun plugins run on, named
  so that a proxy app's PROCESS-NAME rule can match it (`magpie-bun.exe` on
  Windows); on an installed Linux or macOS it is in
  `~/.config/magpie/runtimes/bun` and moved there from here once
- `models.json` — models.dev catalog (OpenCode's cache at
  `~/.cache/opencode/models.json` is used when present)
- `models/<provider>.json` — model lists fetched from vendors
- `partner-counts.json` — partner counts not yet sent (at most
  14 days)

`XDG_CONFIG_HOME` and `XDG_CACHE_HOME` are respected.

## Counting users

Once a day, a running magpie (the app, or `magpie serve`) sends one event to
PostHog so we know how many people use it: a random id made up on your
computer (`~/.config/magpie/install-id`, made the first time the event is
sent), magpie's version, and your system and architecture. The day it last
went is in `~/.config/magpie/stats-sent`, so a day is sent once; the
event is tried at start and then every hour.

With it goes what magpie is used with, so we know which agents, providers
and models to look after first, by magpie's own ids only:

- the agents connected to magpie (`claude`, `codex`); an omp profile is
  only `omp`, an agent a plugin adds only `plugin`;
- the providers that are on: a preset's id (`deepseek`), a subscription's
  (`codex`, `copilot`), a community plugin's (`plugin:kiro`); a provider you
  added yourself is only `custom`, another plugin only `plugin`;
- the models the connected agents are set to, as the provider's id and the
  vendor's model id (`deepseek/deepseek-v4`). An id goes as it is only when
  [models.dev](https://models.dev) lists that very id, for a key's provider
  under that provider, or when a subscription's vendor listed it itself
  (`vendorLists` and `pluginLists` in
  [public_model.go](../internal/provider/public_model.go)); any other (a
  local model, a fine-tune, an id typed by hand or changed) is only
  `<provider>/other`. One on a provider of your own is only `custom`, a
  routing group only `group`;
- how many of each, and how many routing groups you have.
- for each partner (a sponsor listed first in the add sheet, which the end
  of the Providers page has too, or in the Plugins page's Discover), by its
  id, how many times a day it was shown, its row was opened, its key page
  was opened and a provider was added from it or its plugin installed (at
  most 20 of each, 5 adds), with where it is listed (`slot`: `providers` or
  `plugins`), and how many times a day the Plugins page was opened (at most
  20), kept in
  `~/.cache/magpie/partner-counts.json` for at most 14 days and sent the
  day after as `magpie partner` and `magpie page` events;
- to usemagpie.ai, not PostHog, which of the plugins Discover lists are
  installed and on (npm names, or `github:owner/repo` for a repository
  tagged `magpie-plugin`; never a folder, a private repository or an
  unlisted package), with the same id, so Discover can say how many use
  each (the ids that reported it in 7 days). The same report names the
  Library's MCP servers that an agent is given and that the market lists
  from what ships with magpie (featured, or the registry snapshot), by
  their market ids only (`context7`, `io.github.owner/name`; at most 50),
  so the market can put the most used first; a server of the user's own,
  one found only by a search, and its address, command or keys never go
  (`library.PublicServers`). A like on a plugin's page
  goes there too, only for a plugin installed here, and is kept in
  `~/.config/magpie/plugin-likes.json`. The code is
  [internal/stats/plugins.go](../internal/stats/plugins.go) and
  [site/pluginstats.js](../site/pluginstats.js).
- to usemagpie.ai too, which of the routing groups shared there were
  imported here from a link and are still here, by their share ids only
  (`POST /api/groups/report`, at most 50), with the same id, so the
  gallery can say how many use each (the ids that reported it in 7 days).
  A group of the user's own, one imported from text, and a group's name or
  members here never go; a computer that never imported one sends nothing.
  A like on a shared group goes there too. The code is
  [internal/groupshare](../internal/groupshare/groupshare.go) and
  [site/groups.js](../site/groups.js).
- to usemagpie.ai too, the same way, which of the rules and sets of
  instructions shared there were imported here from the Rules and
  Instructions markets and are still here, by their share ids only
  (`POST /api/library/report`, at most 100). A rule or set of the user's
  own and what one says here never go; a computer that never imported one
  sends nothing. A like goes there too. The code is
  [internal/libshare](../internal/libshare/libshare.go) and
  [site/libshares.js](../site/libshares.js).

No names, base URLs, accounts, keys, prompts or usage go. Turn that part off
in Settings → Privacy & Security → Share the agents, providers, models and plugins I use; the
day's event then has the id, version and system only. Turn it all off in
Settings → Privacy & Security → Count me as a user, or with `DO_NOT_TRACK=1` or
`MAGPIE_NO_STATS=1`. While settings.json can't be read, nothing is sent: it
may say no. Builds from source never send it. The code is
[internal/stats](../internal/stats/stats.go). Deleting `install-id` makes a
new one at the next send. The [Privacy page](https://usemagpie.ai/docs/privacy)
shows a whole batch and everything else magpie sends by itself.

Partners are also counted where usemagpie.ai sees them, whatever these
settings say, as any website sees its visits. The partner list
(`/api/partners`) gives each partner's website and key page as a
`https://usemagpie.ai/go/<id>/site|keys[/<region>]` link, which sends a
`magpie partner go` event (the partner, which link, the region, where it
is listed, and the country Cloudflare gives) before sending the browser on; and one in ten
fetches of the list sends a `magpie partners fetch` event with weight 10
and the country, while a partner is listed. A sponsor's links on the home
page and in the READMEs, `https://usemagpie.ai/go/<id>/home|readme`, send a
`magpie sponsor go` event (the sponsor, which of the two, the country) the
same way. Each event has an id of its own: no install id, address or account
goes with it. The home page also says which sponsors' cards came on screen,
once a page view, as `magpie sponsor shown`; it goes with the page's own
analytics, under the visitor id those keep, and not at all under Do Not
Track or Global Privacy Control. The code is
[site/worker.js](../site/worker.js) and
[site/public/index.html](../site/public/index.html).

A plugin's, an import link's and the library's icons sit on hosts their
authors picked. magpie fetches each through
`https://usemagpie.ai/api/icon?url=<https URL>`, so the host sees
Cloudflare's address and never the user's. The worker sends only
`Accept: image/*` and its own User-Agent, passes on a PNG, JPEG, GIF, WebP,
ICO or SVG of at most 1 MB and refuses anything else, and counts and keeps
nothing. The code is [internal/iconproxy](../internal/iconproxy/iconproxy.go)
and `icon` in [site/worker.js](../site/worker.js).

## Community

Questions, setups worth sharing, ideas, bugs: come talk to us and other
magpie users on [Discord](https://discord.gg/vGSnD3ZKQF). Issues and pull
requests are welcome here too.

## License

MIT. See [LICENSE](../LICENSE).
