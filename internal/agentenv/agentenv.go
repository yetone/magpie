// Package agentenv names the environment variables through which an agent
// really installed on this machine reaches magpie: the one list a test
// sandbox clears, so that a test meets only the agents it put there itself.
//
// A sandbox fakes magpie's own folders through HOME, USERPROFILE and the XDG
// variables (appdir decides those), and an agent's folder through the
// variable that agent's own CLI reads before it falls back to its folder in
// the home: CLAUDE_CONFIG_DIR, CODEX_HOME, QODER_CONFIG_DIR and the rest.
// Any one of them left over from the developer's shell points magpie at a
// real agent, whose sessions and settings a test then reads — and, where
// magpie writes what it wires, writes into (#522). Qoder's CLI sets both of
// its variables for every child it starts, and magpie manages Qoder, so
// writing magpie from inside Qoder was one way to meet this.
//
// Each package keeps its own sandbox, because a test in internal/sessions
// cannot import internal/agent, which imports it, to ask which variables
// there are; this is the list they all clear. A name here is one magpie
// reads, and TestVarsAreRead says so, so a variable magpie stopped reading
// does not linger — that is how GEMINI_CLI_HOME and OPENCODE_CONFIG came to
// be cleared by a sandbox while OPENCODE_CONFIG_DIR, the one magpie reads,
// was not. What is deliberately not here: APPDATA and LOCALAPPDATA, Windows'
// folders rather than an agent's, which a sandbox sets to a folder of its
// own instead of clearing; and CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC, a
// behaviour flag whose one test sets it on purpose to read what magpie then
// does.
package agentenv

// Vars are the variables, by the agent they belong to. A sandbox clears all
// of them, and sets back the ones its own fixtures need.
var Vars = []string{
	// Claude Code, Codex and Copilot CLI
	"CLAUDE_CONFIG_DIR", "CODEX_HOME", "COPILOT_HOME", "COPILOT_PROVIDERS_CONFIG",
	// Claude Code's temp folder, the images its sessions were given
	"CLAUDE_CODE_TMPDIR",
	// the Git Bash Claude Code runs hooks in on Windows, which magpie's split
	// plugin hooks are written for
	"CLAUDE_CODE_GIT_BASH_PATH",
	// Zed, or a fork of it that keeps its settings (ZedG)
	"MAGPIE_ZED_BIN", "MAGPIE_ZED_CONFIG_DIR", "MAGPIE_ZED_PROCESS_NAMES",
	// ZCode's command, when it isn't zcode on PATH
	"MAGPIE_ZCODE_BIN",
	// Codex's state database, when it is kept apart from CODEX_HOME
	"CODEX_SQLITE_HOME",
	// Gemini CLI's session/config home
	"GEMINI_CLI_HOME",
	// Antigravity's gateway, which wins over its settings.json
	"AGY_LLM_GATEWAY_URL",
	// the WSL distro the Antigravity app runs its language server in
	"ANTIGRAVITY_WSL_DISTRO",
	// Cline: its folder, its data, its sessions and its MCP settings file
	"CLINE_DIR", "CLINE_DATA_DIR", "CLINE_SESSION_DATA_DIR", "CLINE_MCP_SETTINGS_PATH", "CLINE_GLOBAL_SETTINGS_PATH",
	// Pi and its forks (OmO, Senpi), whose profile and config are apart
	"PI_CODING_AGENT_DIR", "PI_CODING_AGENT_SESSION_DIR", "PI_CONFIG_DIR", "PI_PROFILE",
	"OMO_CODING_AGENT_DIR", "SENPI_CODING_AGENT_DIR",
	// Raft (slock), whose agents keep their Pi sessions in its folder
	"SLOCK_HOME",
	"PRIME_AGENT_CODING_AGENT_DIR",
	// mu's agent folder (agentDirFor in kyrn/bin/mu.mjs), KYRN_ its old name
	"MU_AGENT_DIR", "KYRN_AGENT_DIR", "MU_CODING_AGENT_DIR", "KYRN_CODING_AGENT_DIR",
	// the folder Feynman's .feynman goes in (getFeynmanHome in
	// src/config/paths.ts)
	"FEYNMAN_HOME",
	// StepCode: config root resolution and folder overrides, and the folder
	// it keeps its sessions in instead
	"STEP_CODING_AGENT_DIR", "STEPCODE_CONFIG_DIR", "STEP_CODING_AGENT_SESSION_DIR",
	// MothX's config folder ($MOTHX_DIR/settings.json)
	"MOTHX_DIR",
	// Kiro Crew's CLI search path adds $BUN_INSTALL/bin
	"BUN_INSTALL",
	// pnpm's global bin, where `pnpm add -g` puts an agent's CLI and which
	// its update needs (cliupdate.go)
	"PNPM_HOME",
	// the package caches the MCP check reads a runner's server from
	// (library/mcp_scan.go): npm's (npx), bun's and uv's
	"NPM_CONFIG_CACHE", "BUN_INSTALL_CACHE_DIR", "UV_CACHE_DIR",
	// Shelley's socket ($SHELLEY_SOCKET), which magpie tells it through
	"SHELLEY_SOCKET",
	// PenguinHarness's data root and the Project its CLI works in
	// ($PENGUIN_HOME/$PENGUIN_PROJECT_ID/.project_config.toml)
	"PENGUIN_HOME", "PENGUIN_PROJECT_ID",
	// and where its installer puts the penguin CLI ($PENGUIN_INSTALL_DIR/bin)
	"PENGUIN_INSTALL_DIR",
	// Devin CLI's sessions folder ($DEVIN_SESSIONS_DIR/cli)
	"DEVIN_SESSIONS_DIR",
	// omp
	"OMP_PROFILE",
	// Qoder's two builds, the global site's and China's
	"QODER_CONFIG_DIR", "QODERCN_CONFIG_DIR",
	// Grok: its home, and where its CLI is installed
	"GROK_HOME", "GROK_BIN_DIR",
	// Kigi's home (its config.toml), ~/.kigi without it
	"KIGI_SHARE_DIR",
	// Grok App's data folder (its agent-home/config.toml), else the OS's app-data one
	"GROK_APP_HOME",
	// Kimi Code and its shared folder
	"KIMI_CODE_HOME", "KIMI_SHARE_DIR",
	// Qwen Code's home, ~/.qwen without it
	"QWEN_HOME",
	// Ante
	"ANTE_HOME",
	// NewMax's data folder (its newmax.db), ~/.newmax without it
	"NEWMAX_USER_DATA_DIR",
	// LiveAgent's data folder (K-brain's config.json), else the one
	// ~/.liveagent/data-dir.json points to, else ~/.liveagent
	"LIVEAGENT_HOME", "K_BRAIN_HOME",
	// OpenMausBot's data folder (its config.json), ~/.openmausbot without it
	"OMB_DATA_DIR",
	// Avibe's home (its config/config.json and its control socket), ~/.avibe without it
	"AVIBE_HOME",
	// context-mode's data folder (its projects/*/context.db), ~/.context-mode
	// without it
	"CONTEXT_MODE_DATA_DIR",
	// Kun's data folder (its runtime.json and model-connections.v2.json),
	// ~/.kun/data without it
	"KUN_DATA_DIR",
	// Nowledge Mem's config folder (its remote_llm.json), and where its
	// backend listens (the nmem CLI's), 127.0.0.1:14242 without it
	"NMEM_APP_CONFIG_DIR",
	"NMEM_API_URL",
	// AstrBot's root, the folder holding its data/ (else ~/.astrbot, the desktop app's)
	"ASTRBOT_ROOT",
	// Dim alpha's folder (dima), ~/.dimcode-alpha without it
	"DIMCODE_HOME",
	// Mistral Vibe's folder (config.toml, skills, AGENTS.md), ~/.vibe without it
	"VIBE_HOME",
	// Bub's folder (config.yml, mcp.json), ~/.bub without it
	"BUB_HOME",
	// jcode's folder, ~/.jcode without it
	"JCODE_HOME",
	// OpenClaw: its config file, its state folder (openclaw.json in it), a
	// named profile's folder (~/.openclaw-<profile>) and its own ~
	"OPENCLAW_CONFIG_PATH", "OPENCLAW_STATE_DIR", "OPENCLAW_PROFILE", "OPENCLAW_HOME",
	// MiMo Code, MiniMax Code, OpenHanako, Hermes, dsh, WorkBuddy, CodeBuddy Code
	"MIMOCODE_HOME", "MINIMAX_DATA_DIR", "MAVIS_DATA_DIR", "HANA_HOME", "PASEO_HOME", "HERMES_HOME", "DSH_HOME", "DSH_DESKTOP_NEXT_HOME",

	// dsh-web's search provider, which magpie leaves to the user when set
	"DSH_WEB_SEARCH_PROVIDER",
	"WORKBUDDY_CONFIG_DIR", "CODEBUDDY_CONFIG_DIR",
	// DS Bot's data folder, and its Electron userData holding locations.json
	"DS_BOT_HOME", "DS_BOT_SHELL_DATA",
	// DevEco Code's extra config folder, read after ~/.config/deveco
	"DEVECO_CONFIG_DIR",
	// alma-server's data folder (Alma without a desktop, on Linux)
	"ALMA_DATA_DIR",
	// miniQ's data folder, its settings.json and daemon.json in it
	"MINIQ_DATA_DIR",
	// Paimon's config folder, its config.json in it
	"PAIMON_CONFIG_HOME",
	// Craft Agents' config folder, its config.json in it
	"CRAFT_CONFIG_DIR",
	// Reasonix Studio and its native CLI share this config home
	"REASONIX_HOME",
	// Reasonix's state folder, where it reads REASONIX.md
	"REASONIX_STATE_HOME",
	// the skills CLI's lock ($XDG_STATE_HOME/skills/.skill-lock.json), which
	// the Library groups skills by; the desktop app has it from the login shell
	"XDG_STATE_HOME",
	// PI-Desktop's data folder, where Sessions reads its chat titles
	"PI_DESKTOP_DATA_DIR",
	// PI-Desktop's user-wide folder (~/.agents without it), its MCP
	// servers and skills in it
	"PI_DESKTOP_AGENTS_DIR",
	// Mister Morph's config file
	"MISTER_MORPH_CONFIG",
	// T3 Code's base folder (its settings in userdata/)
	"T3CODE_HOME",
	// AtomCode's config folder
	"ATOMCODE_HOME",
	// Snow CLI's config folder, ~/.snow without it
	"SNOW_CONFIG_DIR",
	// Juggler's config folder, ~/.juggler (macOS, Windows) or
	// $XDG_CONFIG_HOME/juggler without it
	"JUGGLER_CONFIG_DIR",
	// QwenPaw's working folder (~/.qwenpaw, or a legacy ~/.copaw, without
	// it) and its secret folder, <working folder>.secret without it
	"QWENPAW_WORKING_DIR", "QWENPAW_SECRET_DIR",
	// billion-context's config file, the Library's billion-context tab
	// changes; $XDG_CONFIG_HOME/billion-context/billion-context.json without it
	"BILI_CONFIG_FILE",
	// Cursor's CLI: its config folder (its chats) and its data folder
	"CURSOR_CONFIG_DIR", "CURSOR_DATA_DIR",
	// OpenCode and OpenChamber; OpenCode's inline config, which a sent run's
	// guard goes on top of (gateway's sendOpencode)
	"OPENCODE_CONFIG_DIR", "OPENCODE_DB", "OPENCODE_CONFIG_CONTENT", "OPENCHAMBER_DATA_DIR",
	// Kiro Crew's home, and the adapters it runs Codex, Claude Code and Pi
	// through
	"KIROCREW_HOME", "CODEX_ACP_BIN", "CLAUDE_AGENT_ACP_BIN", "PI_ACP_BIN",
	// Droid's home, Windsurf's API server, ZCode's credential seed: what
	// makes an account or an installation visible that the test didn't make
	"FACTORY_HOME_OVERRIDE", "WINDSURF_API_SERVER_URL", "ZCODE_CREDENTIAL_SECRET",
	// nvm's and fnm's folders, which hold the Node versions an agent's CLI
	// is installed under, and which of them a terminal uses
	"NVM_DIR", "FNM_DIR",
	// mise's and asdf's folders, whose shims stand for an agent's CLI and
	// whose installs hold the Node versions it is under
	"MISE_DATA_DIR", "ASDF_DIR",
	// Tern's folder, which holds the omp it installs (proc.ternOmp)
	"TERN_CONFIG_DIR",
	// cargo's folder, whose bin holds an rtk cargo installed: the Library
	// finds rtk there and upgrades it with cargo (cargoBins)
	"CARGO_HOME",
	// claude-mem's data folder, its claude-mem.db in it, which the Memory
	// page imports from (internal/claudemem); ~/.claude-mem without it
	"CLAUDE_MEM_DATA_DIR",
	// Google Cloud's credentials file and gcloud's folder, which Vertex AI's
	// tokens are minted from (and Gemini CLI's own, on Vertex AI)
	"GOOGLE_APPLICATION_CREDENTIALS", "CLOUDSDK_CONFIG",
}

// NotPaths are the Vars that name no folder or file under the working
// folder: a profile's name, a server's address, a secret, a config given as
// its text (OPENCODE_CONFIG_CONTENT), or a name its agent puts under a folder
// of its own (PI_CONFIG_DIR under the home, OPENCODE_DB in OpenCode's data
// folder), which a relative value is meant for.
var NotPaths = map[string]bool{
	"PI_PROFILE": true, "OMP_PROFILE": true,
	"WINDSURF_API_SERVER_URL": true, "ZCODE_CREDENTIAL_SECRET": true,
	"AGY_LLM_GATEWAY_URL": true, "NMEM_API_URL": true, "ANTIGRAVITY_WSL_DISTRO": true,
	"PI_CONFIG_DIR": true, "OPENCODE_DB": true, "OPENCODE_CONFIG_CONTENT": true,
	"STEPCODE_CONFIG_DIR": true,
	"MAGPIE_ZED_BIN":      true, "MAGPIE_ZED_PROCESS_NAMES": true,
	"MAGPIE_ZCODE_BIN":   true,
	"PENGUIN_PROJECT_ID": true,
	"OPENCLAW_PROFILE":   true,
}

// ClaudeProviders are Claude Code's switches that send its requests to a
// cloud's endpoint (Amazon Bedrock, Vertex AI, …) in place of
// ANTHROPIC_BASE_URL, so a Claude Code wired to magpie with one on never
// reaches it (jw1dev on X). The login shell is asked for them
// (proc.LoginEnv), for magpie to say when a terminal's Claude Code has one
// on, but they are never set in magpie's own environment, and a test's
// sandbox clears them. They are Claude Code 2.1.300's (Ie() in its bundle).
var ClaudeProviders = []string{
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
	"CLAUDE_CODE_USE_ANTHROPIC_AWS", "CLAUDE_CODE_USE_ANTHROPIC_GOOGLE_CLOUD", "CLAUDE_CODE_USE_MANTLE",
}
