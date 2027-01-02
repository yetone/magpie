package agent

import (
	"net/url"
	"strings"
	"sync"
)

// About holds an agent's official homepage (with magpie's referral query
// parameters) and a short introduction for the Agents page's Details view,
// whether the agent is installed on this machine or not.
type About struct {
	Website      string            `json:"website,omitempty"`
	Description  string            `json:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
}

const (
	referralSource   = "magpie"
	referralMedium   = "app"
	referralCampaign = "agents"
)

// ReferralURL validates raw as an http(s) URL and appends magpie's referral
// parameters (utm_source=magpie&utm_medium=app&utm_campaign=agents) without
// overwriting parameters already present on the URL. An empty or non-http(s)
// address returns "".
func ReferralURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return ""
	}
	if u.Path == "" {
		u.Path = "/"
	}
	q := u.Query()
	var add []string
	for _, kv := range [][2]string{
		{"utm_source", referralSource},
		{"utm_medium", referralMedium},
		{"utm_campaign", referralCampaign},
	} {
		if !q.Has(kv[0]) {
			add = append(add, kv[0]+"="+kv[1])
		}
	}
	if len(add) > 0 {
		extra := strings.Join(add, "&")
		if u.RawQuery == "" {
			u.RawQuery = extra
		} else {
			u.RawQuery += "&" + extra
		}
	}
	return u.String()
}

// aboutID maps an agent id (including WSL twins like "codex@wsl:Ubuntu" and
// extra profiles like "omp#work", "claude#work", "claude-desktop#magpie")
// to its canonical built-in agent id.
func aboutID(id string) string {
	id, _, _ = strings.Cut(id, "@wsl:")
	id, _, _ = strings.Cut(id, "#")
	return id
}

// About returns the agent's official website (with referral parameters) and
// short description. Plugin agents may supply their own; built-in agents and
// moved built-ins resolve from the precomputed built-in catalog with no
// per-call allocation.
func (a *Agent) About() About {
	ab := agentAbouts()[aboutID(a.ID)]
	if a.Website != "" {
		if u := ReferralURL(a.Website); u != "" {
			ab.Website = u
		}
	}
	if a.Description != "" {
		ab.Description = a.Description
	}
	if len(a.Descriptions) > 0 {
		ab.Descriptions = a.Descriptions
	}
	return ab
}

// hasBuiltinAbout reports whether id resolves to a built-in catalog entry.
func hasBuiltinAbout(id string) bool {
	_, ok := agentAbouts()[aboutID(id)]
	return ok
}

// agentAbouts holds the canonical website (tagged with referral query
// parameters) and English description for every built-in agent, made on
// first use: an MCP server or a status line never asks, and each one made
// the map and parsed every URL at start.
// Every English description here has translations in internal/gui/assets/i18n.js.
var agentAbouts = sync.OnceValue(func() map[string]About {
	m := builtinAbouts()
	for id, ab := range m {
		ab.Website = ReferralURL(ab.Website)
		m[id] = ab
	}
	return m
})

func builtinAbouts() map[string]About {
	return map[string]About{
		"claude": {
			Website:     "https://code.claude.com",
			Description: "Anthropic's agentic coding CLI that reads your codebase, edits files, and runs commands in the terminal.",
		},
		"cc-haha": {
			Website:     "https://github.com/NanmiCoder/cc-haha",
			Description: "Community fork of Claude Code with both a desktop app and CLI.",
		},
		"claude-desktop": {
			Website:     "https://claude.ai/download",
			Description: "Anthropic's desktop app for Claude chat, Cowork, and local Code sessions.",
		},
		"claude-office": {
			Website:     "https://claude.com/claude-for-microsoft-365",
			Description: "Anthropic's add-in that brings Claude into Excel, Word, PowerPoint, and Outlook.",
		},
		"claude-science": {
			Website:     "https://claude.com/product/claude-science",
			Description: "Anthropic's desktop research workbench for scientific analysis.",
		},
		"codex": {
			Website:     "https://openai.com/codex",
			Description: "OpenAI's coding agent for the terminal, desktop app, and editor.",
		},
		"gemini": {
			Website:     "https://geminicli.com",
			Description: "Google's open-source terminal coding agent powered by Gemini.",
		},
		"agy": {
			Website:     "https://antigravity.google",
			Description: "Google Antigravity's command-line coding agent.",
		},
		"dim": {
			Website:     "https://github.com/arcships/dim",
			Description: "Event-driven, plugin-based coding agent runtime and CLI.",
		},
		"antigravity": {
			Website:     "https://antigravity.google",
			Description: "Google's agentic desktop IDE and development environment.",
		},
		"opencode": {
			Website:     "https://opencode.ai",
			Description: "Open-source coding agent for the terminal, desktop, and web.",
		},
		"openchamber": {
			Website:     "https://openchamber.dev",
			Description: "Desktop, web, and VS Code interface for OpenCode.",
		},
		"mimocode": {
			Website:     "https://github.com/XiaomiMiMo/MiMo-Code",
			Description: "Xiaomi's terminal coding agent and desktop app built on OpenCode.",
		},
		"deveco": {
			Website:     "https://developer.huawei.com/consumer/cn/doc/doccenter-deveco-studio/ide-deveco-code-overview",
			Description: "Huawei's AI coding CLI for HarmonyOS development.",
		},
		"pi": {
			Website:     "https://pi.dev",
			Description: "Minimal, extensible terminal coding agent harness.",
		},
		"stepcode": {
			Website:     "https://platform.stepfun.ai/step-code",
			Description: "StepFun's AI coding agent for the terminal and desktop.",
		},
		"mothx": {
			Website:     "https://github.com/oschina/mothx",
			Description: "Open-source Go terminal coding agent.",
		},
		"penguin": {
			Website:     "https://penguin.ooo",
			Description: "Project-oriented AI coding harness for the terminal and desktop.",
		},
		"aside": {
			Website:     "https://aside.com",
			Description: "AI browser with a CLI and MCP server for web automation and developer workflows.",
		},
		"omo": {
			Website:     "https://omo.dev",
			Description: "Multi-agent orchestration fork of Pi for terminal coding.",
		},
		"prime-agent": {
			Website:     "https://github.com/PrimeIntellect-ai/prime-agent",
			Description: "Prime Intellect's Rust terminal coding agent.",
		},
		"mu": {
			Website:     "https://github.com/qybaihe/mu",
			Description: "Pi-based coding agent and desktop app with a judgment kernel.",
		},
		"feynman": {
			Website:     "https://github.com/Companion-Inc/feynman",
			Description: "Research-focused AI agent built on Pi.",
		},
		"goose": {
			Website:     "https://block.github.io/goose",
			Description: "Open-source AI agent from Block for the terminal and desktop.",
		},
		"cursor": {
			Website:     "https://cursor.com",
			Description: "Cursor's command-line AI coding agent.",
		},
		"cursor-local": {
			Website:     "https://cursor.com",
			Description: "Cursor build with a local agent runtime that connects to custom model endpoints.",
		},
		"zed": {
			Website:     "https://zed.dev",
			Description: "High-performance, multiplayer code editor with a built-in AI agent.",
		},
		"vscode": {
			Website:     "https://code.visualstudio.com",
			Description: "Visual Studio Code with built-in AI chat and custom model endpoints.",
		},
		"vscode-insiders": {
			Website:     "https://code.visualstudio.com/insiders",
			Description: "Daily preview build of Visual Studio Code with built-in AI chat.",
		},
		"vscodium": {
			Website:     "https://vscodium.com",
			Description: "Community-driven, freely licensed binary distribution of VS Code.",
		},
		"zoo-code": {
			Website:     "https://github.com/Zoo-Code-Org/Zoo-Code",
			Description: "Open-source VS Code coding agent extension forked from Roo Code.",
		},
		"copilot-jetbrains": {
			Website:     "https://github.com/features/copilot",
			Description: "GitHub Copilot plugin for JetBrains IDEs with custom model support.",
		},
		"air": {
			Website:     "https://www.jetbrains.com/air",
			Description: "JetBrains' standalone agentic development environment.",
		},
		"air-ide": {
			Website:     "https://www.jetbrains.com/air",
			Description: "JetBrains Air agent integration inside JetBrains IDEs.",
		},
		"copilot": {
			Website:     "https://github.com/features/copilot",
			Description: "GitHub Copilot's command-line AI coding assistant.",
		},
		"copilot-app": {
			Website:     "https://github.com/features/copilot",
			Description: "GitHub Copilot's standalone desktop app.",
		},
		"crush": {
			Website:     "https://github.com/charmbracelet/crush",
			Description: "Charm's glamorous terminal-based AI coding agent.",
		},
		"dsh": {
			Website:     "https://github.com/deepseek-ai/deepseek-harness",
			Description: "DeepSeek's plugin-based AI agent harness for the terminal, web, and desktop.",
		},
		"dsh-desktop": {
			Website:     "https://github.com/dataelement/dsh-desktop",
			Description: "Cross-platform desktop shell for DeepSeek Harness with its own data folder.",
		},
		"ds-bot": {
			Website:     "https://github.com/Fei2411/DS-Bot",
			Description: "Desktop AI assistant app built on DeepSeek Harness.",
		},
		"reasonix": {
			Website:     "https://reasonix.io",
			Description: "Open-source coding agent for the terminal, desktop, browser, and editor.",
		},
		"commandcode": {
			Website:     "https://commandcode.ai",
			Description: "AI coding agent for the terminal that adapts to your coding style.",
		},
		"fx": {
			Website:     "https://fx.sh",
			Description: "Vercel Labs' lightweight AI coding CLI.",
		},
		"omp": {
			Website:     "https://github.com/can1357/oh-my-pi",
			Description: "oh-my-pi, a Pi fork with multi-role model routing and IDE integration.",
		},
		"devin": {
			Website:     "https://devin.ai",
			Description: "Cognition's autonomous AI software engineering agent.",
		},
		"hermes": {
			Website:     "https://github.com/NousResearch/hermes-agent",
			Description: "Nous Research's self-improving AI agent with persistent memory and skills.",
		},
		"morph": {
			Website:     "https://mistermorph.com",
			Description: "Go-based engineering agent CLI and reusable agent core.",
		},
		"kimi": {
			Website:     "https://www.kimi.com/code?aff=magpie",
			Description: "Moonshot AI's coding agent CLI for terminal software development.",
		},
		"qwen": {
			Website:     "https://github.com/QwenLM/qwen-code",
			Description: "Alibaba Qwen's open-source terminal coding agent.",
		},
		"muse": {
			Website:     "https://developer.meta.com/ai/products/muse-code",
			Description: "Meta's sandboxed terminal coding agent.",
		},
		"oi": {
			Website:     "https://oi.egoist.dev",
			Description: "Minimalist terminal coding agent by egoist.",
		},
		"empryo": {
			Website:     "https://empryo.com",
			Description: "Graph-powered AI coding harness that edits code by symbols.",
		},
		"nanobot": {
			Website:     "https://github.com/HKUDS/nanobot",
			Description: "Lightweight personal AI assistant for chat apps, CLI, and WebUI.",
		},
		"miniq": {
			Website:     "https://github.com/LeadingThink/miniQ",
			Description: "Desktop AI coworker and terminal client powered by a local daemon.",
		},
		"paimon": {
			Website:     "https://github.com/aisk/paimon",
			Description: "Terminal coding agent built on Pydantic AI.",
		},
		"ante": {
			Website:     "https://antigma.ai",
			Description: "AI coding agent with a customizable provider catalog.",
		},
		"astrbot": {
			Website:     "https://github.com/AstrBotDevs/AstrBot",
			Description: "Open-source multi-platform AI chatbot and agent framework.",
		},
		"qwenpaw": {
			Website:     "https://qwenpaw.agentscope.io",
			Description: "AgentScope's personal AI assistant workstation supporting multiple chat apps.",
		},
		"openclaw": {
			Website:     "https://openclaw.ai",
			Description: "Open-source local personal AI assistant accessible across chat apps.",
		},
		"jcode": {
			Website:     "https://github.com/1jehuang/jcode",
			Description: "Fast, self-improving coding agent written in Rust.",
		},
		"vibe": {
			Website:     "https://github.com/mistralai/mistral-vibe",
			Description: "Mistral AI's open-source terminal coding agent.",
		},
		"bub": {
			Website:     "https://github.com/bubbuild/bub",
			Description: "Open-source terminal AI coding assistant with MCP and skill support.",
		},
		"minimax-code": {
			Website:     "https://code.minimax.io",
			Description: "MiniMax's AI coding CLI and desktop app.",
		},
		"droid": {
			Website:     "https://factory.ai",
			Description: "Factory's terminal AI software engineering agent.",
		},
		"cline": {
			Website:     "https://cline.bot",
			Description: "Autonomous AI coding agent for the terminal and editors.",
		},
		"qoder": {
			Website:     "https://qoder.com",
			Description: "Alibaba's agentic coding platform and CLI (international edition).",
		},
		"qoder-cn": {
			Website:     "https://qoder.cn",
			Description: "Alibaba's agentic coding platform and CLI (China edition).",
		},
		"grok": {
			Website:     "https://x.ai/build",
			Description: "xAI's command-line AI coding agent.",
		},
		"kigi": {
			Website:     "https://kigicli.dev",
			Description: "Open-source Rust CLI coding agent with graph engineering, forked from Grok Build.",
		},
		"grok-app": {
			Website:     "https://github.com/RongleCat/grok-app",
			Description: "Desktop Tauri frontend for the Grok Build CLI.",
		},
		"zcode": {
			Website:     "https://zcode.z.ai",
			Description: "Z.ai's desktop AI coding agent harness.",
		},
		"workbuddy": {
			Website:     "https://www.workbuddy.cn",
			Description: "Tencent's desktop AI agent workbench for everyday work (China edition).",
		},
		"workbuddy-ai": {
			Website:     "https://www.workbuddy.ai",
			Description: "Tencent's desktop AI agent workbench for everyday work (international edition).",
		},
		"codebuddy": {
			Website:     "https://www.codebuddy.ai",
			Description: "Tencent's AI coding CLI and IDE assistant.",
		},
		"pencil": {
			Website:     "https://pen.dev",
			Description: "AI-powered design canvas that lands designs directly in code.",
		},
		"infinitary": {
			Website:     "https://github.com/infinitary-labs/infinitary-apps",
			Description: "Open-source desktop AI studio with a crew of agents and mobile companion.",
		},
		"paseo": {
			Website:     "https://paseo.sh",
			Description: "Desktop and mobile workspace for running coding agents like Claude Code and Codex.",
		},
		"openpencil": {
			Website:     "https://github.com/ZSeven-W/openpencil",
			Description: "Open-source AI design canvas desktop app with custom model agents.",
		},
		"openbot": {
			Website:     "https://openbot.run",
			Description: "Desktop workspace that runs Codex, Claude Code, OpenCode, and other agents.",
		},
		"craft-agents": {
			Website:     "https://thecraftagents.com",
			Description: "Open-source desktop workspace for running Claude and Pi agent sessions.",
		},
		"obsidian": {
			Website:     "https://obsidian.md",
			Description: "Local-first knowledge base wired through the Copilot for Obsidian plugin.",
		},
		"tuanjie-cowork": {
			Website:     "https://codely.tuanjie.cn",
			Description: "Unity China's desktop AI coworker app.",
		},
		"newmax": {
			Website:     "https://newmax.cc",
			Description: "Desktop AI agent app built on the Claude Agent SDK.",
		},
		"popagent": {
			Website:     "https://popagent.ai",
			Description: "Native macOS SwiftUI desktop AI agent app.",
		},
		"pi-desktop": {
			Website:     "https://github.com/vastsa/pi-desktop",
			Description: "Desktop GUI app built on Pi's agent runtime.",
		},
		"liveagent": {
			Website:     "https://github.com/Stack-Cairn/LiveAgent",
			Description: "Cross-platform Tauri desktop AI agent app.",
		},
		"raycast": {
			Website:     "https://raycast.com",
			Description: "Launcher and productivity tool with AI chat and custom model providers.",
		},
		"tinycast": {
			Website:     "https://tinycast.dev",
			Description: "Lightweight macOS launcher with AI chat and Quick AI.",
		},
		"wox": {
			Website:     "https://github.com/Wox-launcher/Wox",
			Description: "Cross-platform launcher for macOS, Windows, and Linux with AI chat.",
		},
		"pi-roam": {
			Website:     "https://github.com/earendil-works/pi",
			Description: "Server you run yourself to open Pi sessions in a browser or on a phone.",
		},
		"juggler": {
			Website:     "https://juggler.studio",
			Description: "Cross-platform AI coding workbench with a desktop app and local server.",
		},
		"nextai-translator": {
			Website:     "https://github.com/nextai-translator/nextai-translator",
			Description: "Cross-platform desktop app for AI-powered translation, polishing, and summarizing.",
		},
		"deeptutor": {
			Website:     "https://github.com/HKUDS/DeepTutor",
			Description: "AI tutoring app with a CLI, web UI, and desktop client.",
		},
		"kirocrew": {
			Website:     "https://github.com/kirodotdev/KiroCrew",
			Description: "Persistent multi-session agent harness with a desktop app, CLI, and dashboard.",
		},
		"t3code": {
			Website:     "https://t3.codes",
			Description: "Open-source control plane for orchestrating coding agents from desktop or phone.",
		},
		"orca": {
			Website:     "https://orca.dev",
			Description: "Open-source desktop workspace that orchestrates your local coding agents.",
		},
		"openmausbot": {
			Website:     "https://openmausbot.com",
			Description: "Open-source local-first multi-bot chat app running your coding CLIs.",
		},
		"avibe": {
			Website:     "https://github.com/avibe-bot/avibe",
			Description: "Local-first AI agent OS with its own Vibey partner and coding CLI runner.",
		},
		"kun": {
			Website:     "https://kun-agent.com",
			Description: "Local-first AI workbench with a desktop app and TUI runtime.",
		},
		"nowledge-mem": {
			Website:     "https://mem.nowledge.co",
			Description: "Local-first personal memory app with AI search, distilling, and chat.",
		},
		"hanako": {
			Website:     "https://openhanako.com",
			Description: "Desktop personal AI agent with memory, personality, and autonomy.",
		},
		"atomcode": {
			Website:     "https://atomgit.com/atomgit_atomcode/atomcode",
			Description: "Open-source terminal coding agent written in Rust.",
		},
		"open-code-review": {
			Website:     "https://github.com/alibaba/open-code-review",
			Description: "Go CLI and agent plugin for automated AI code review of diffs.",
		},
		"snow": {
			Website:     "https://github.com/MayDay-wpf/snow-cli",
			Description: "Terminal AI coding assistant with multi-profile API configuration.",
		},
		"alma": {
			Website:     "https://alma.now",
			Description: "Cross-platform desktop AI agent harness and herdr GUI client.",
		},
		"shelley": {
			Website:     "https://shelley.dev",
			Description: "Web-based coding agent built for browser and mobile workflows.",
		},
		"cindy": {
			Website:     "https://cindy.app",
			Description: "Open-source desktop AI agent app that runs Claude Code, Codex, and Pi.",
		},
		"aionui": {
			Website:     "https://github.com/iOfficeAI/AionUi",
			Description: "Open-source desktop cowork app for CLI coding agents and multi-model chat.",
		},
		"cherrystudio": {
			Website:     "https://cherryai.com",
			Description: "All-in-one desktop AI workstation for chat, agents, and multi-provider models.",
		},
		"lody": {
			Website:     "https://lody.ai",
			Description: "Team workspace for sharing parallel AI coding agents across desktop and phone.",
		},
	}
}
