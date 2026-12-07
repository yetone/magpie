// Magpie agent plugin for Yi Agent.
//
// Yi Agent keeps its user-managed model catalog and active pointers in
// `~/.yi-agent/models.json` and merges read-only Magpie entries from the
// sibling `~/.yi-agent/magpie.models.json` overlay
// (see `yi-agent-rs/crates/yi-agent-runtime/src/models.rs`).
//
// This plugin keeps the two files strictly separated:
//   - `config` (`~/.yi-agent/magpie.models.json`): `connect()` writes only the
//     Magpie-managed `models` array here, so the user's own entries in
//     `models.json` are never touched or lost while connected.
//   - `startup` (`~/.yi-agent/models.json`): Magpie sets `default_model` to
//     `magpie/<id>` on connect and restores it on disconnect (leaving it alone
//     if the user later switches to one of their own models inside Yi Agent).
//
// This file runs in Magpie's agent runtime (moejs), NOT Node.js or Bun:
//   - no Node APIs (fs, process, fetch, timers)
//   - imports are limited to files inside this plugin
//   - loading and connect() each get one second
// So it is a pure, dependency-free mapping with no I/O.
//
// Deliberately there is no `main`/`exports` in package.json: a file referenced
// only by `magpie.agent` is loaded as an agent. A `main` would make Magpie load
// it as a provider too and call every exported function as a plugin, which
// would break `connect`.

// Written before a Magpie model id. `agent.prefix` and `connect()` must agree
// on this: Magpie writes `default_model = prefix + model.id`, and the entry we
// emit in `magpie.models.json` must carry that exact string as its `name`, or
// Yi Agent can't resolve it.
const PREFIX = "magpie/";

// `context_length` in Yi Agent is Option<u32>. A value outside this range would
// make serde reject the whole entry, so it is omitted instead of passed through.
const U32_MAX = 4294967295;

// Reasoning effort tiers accepted by Yi Agent, in UI display order
// (mirrors `REASONING_TIERS` in `yi-agent-runtime/src/models.rs`).
const REASONING_TIERS = [
  "none",
  "minimal",
  "low",
  "medium",
  "high",
  "xhigh",
  "max",
];

// Magpie's Agents page draws the row icon from the agent module's own `icon`
// (agentplug Desc.Icon) and does not fall back to package.json's
// `magpie.icon` — that one only feeds the Installed list. Both reference the
// same HTTPS PNG URL in this repo so the two rows match without inlining a
// ~72 KB base64 blob; a test keeps them identical.
const ICON_URL =
  "https://raw.githubusercontent.com/YichenGong/yi-agent/main/integrations/magpie-agent-yi-agent/icon.png";

export const agent = {
  id: "yi-agent",
  name: "Yi Agent",
  bin: "yi-agent",
  // Lets Magpie detect Desktop-only installs where `yi-agent` is not on PATH
  // and `models.json` has not been written yet.
  dir: "~/.yi-agent",
  icon: ICON_URL,
  // Dedicated overlay file owned by Magpie so `~/.yi-agent/models.json` keeps
  // all user-defined models intact while connected.
  config: "~/.yi-agent/magpie.models.json",
  format: "json",
  // Startup model pointer lives in `~/.yi-agent/models.json` beside the user's
  // own entries; Magpie stashes and restores only `default_model` there.
  startup: {
    config: "~/.yi-agent/models.json",
    format: "json",
    model: "default_model",
  },
  prefix: PREFIX,
  notice:
    "Yi Agent Desktop picks up magpie.models.json and models.json changes automatically for new or resumed threads, subagents, and when opening the model picker (existing open threads keep their current model until switched). A running yi-agent TUI does not — restart it, or run /model default after connecting or switching.",
};

// Picks the OpenAI wire channel from Magpie's `native_endpoints`:
// - `/v1/responses` available natively -> "responses"
// - otherwise (Chat-native, Anthropic-native, translated subscriptions, or
//   heterogeneous groups) -> "chat", because Yi Agent's `"auto"` defaults to
//   `/v1/responses` and Magpie exposes `/v1/responses` for every model.
function pickApiStyle(model) {
  const endpoints =
    model && Array.isArray(model.native_endpoints) ? model.native_endpoints : null;
  if (!endpoints || endpoints.length === 0) {
    return "chat";
  }
  if (endpoints.includes("/v1/responses")) {
    return "responses";
  }
  return "chat";
}

// Maps Magpie's `efforts` array onto Yi Agent's `reasoning_capabilities` slot
// for the entry's active channel. Only emitted when Magpie reports at least one
// supported tier: Magpie sends `efforts: []` for models whose capability is
// unknown too, and writing `supported: []` (with no `error`) tells Yi Agent's
// allowlist that zero tiers are allowed.
function buildReasoningCapabilities(model, apiStyle) {
  const raw = model && Array.isArray(model.efforts) ? model.efforts : [];
  if (raw.length === 0) {
    return undefined;
  }
  const seen = new Set(raw.filter((tier) => typeof tier === "string"));
  const supported = REASONING_TIERS.filter((tier) => seen.has(tier));
  if (supported.length === 0) {
    return undefined;
  }
  const channel = apiStyle === "responses" ? "responses" : "chat";
  return {
    [channel]: {
      supported,
      probed_at: 1,
    },
  };
}

// A Magpie model id (e.g. "anthropic/claude-sonnet-4-5") mapped to a Yi Agent
// catalog entry. Every model is surfaced as provider "openai" pointing at the
// gateway's OpenAI-compatible `/v1` endpoint; the gateway translates the request
// to whatever API the model speaks.
function toEntry(model, gateway) {
  const id = model && typeof model.id === "string" ? model.id : "";
  const apiStyle = pickApiStyle(model);
  const entry = {
    name: PREFIX + id,
    provider: "openai",
    api_url: gateway.v1,
    api_key: gateway.key,
    model: id,
    api_style: apiStyle,
  };
  const context = model && model.context;
  if (
    typeof context === "number" &&
    Number.isInteger(context) &&
    context > 0 &&
    context <= U32_MAX
  ) {
    entry.context_length = context;
  }
  const caps = buildReasoningCapabilities(model, apiStyle);
  if (caps !== undefined) {
    entry.reasoning_capabilities = caps;
  }
  return entry;
}

// `connect(input)` returns the keys Magpie writes into
// `~/.yi-agent/magpie.models.json`. It is called again when Magpie's models
// change, so the overlay stays in sync with Magpie's directory without
// touching the user's own entries, `subagent_model`, or `subagent_role_models`
// in `~/.yi-agent/models.json`. It receives:
//   gateway: { url, v1, key }   — the gateway address and the agent's own key
//   model:   the currently selected model when startup is wired (may be omitted
//            during a catalog sync after the user switched to their own model)
//   models:  every model Magpie offers the agent, in the same shape
//   agent:   { id, config }
export function connect(input) {
  const gateway = input.gateway || {};
  const list = Array.isArray(input.models) ? input.models : [];
  const entries = list
    .map((m) => toEntry(m, gateway))
    .filter((e) => e.model !== "");

  return {
    models: entries,
  };
}

// Test seams only. Magpie ignores every export other than `agent`/`connect`.
export const _internal = {
  PREFIX,
  REASONING_TIERS,
  pickApiStyle,
  buildReasoningCapabilities,
  toEntry,
};
