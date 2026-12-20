// A release's notes grouped by area (tw2k on X: under 新功能 and 改进 the
// lines were one heap, with no way to tell which part of magpie each was
// about, or which mattered). yetone/magpie-releases' scripts/notes.sh asks
// DeepSeek for the release's entries, each naming the commits it came
// from (notes-cli.mjs); the area is then read from those commits' subject
// prefixes ("gateway:", "library:", "provider, gui:"), never from the
// model's wording, and the notes are written as
//
//   ## Features
//   ### Routing
//   - …
//   ### Library
//   - …
//   ## Bug Fixes
//   ### Other
//   - …
//
// with the kinds and the areas each in AREAS' and KINDS' order, an
// entry's own place (most important first, as the model put it) kept
// inside its area. The headings are the app's own page names, in English
// and, below the <!-- lang:zh --> marker, the GUI's Chinese for them
// (internal/gui/assets/i18n.js; notes.test.mjs holds the two the same).
// whatsnew.js reads an area heading in any language the GUI has, and
// worker.js takes them out again for an app from before AREAS_FROM.

// AREAS: most important first. key is the heading in English and the
// GUI's i18n key; prefixes are the subject prefixes that name it (a
// trailing " tests" is dropped first); words are looked for in a subject
// whose prefix is the GUI as a whole (GENERIC).
export const AREAS = [
  { key: "Routing", zh: "路由", prefixes: ["gateway", "routing", "routing groups", "groups", "group", "middleware", "egress", "gateway keys", "warm-up", "warmup", "compact", "context", "tune", "fallback", "proxy", "netproxy", "lan", "mcp proxy", "loop guard", "rules"], words: /\brout(?:ing|es?)\b|\bgateway\b|\b(?:routing )?groups?\b|\bfallbacks?\b/i },
  { key: "Agents", zh: "Agent", prefixes: ["agent", "agents", "codex", "claude", "claudetui", "claude code", "dsh", "opencode", "pi", "air", "tuidrive", "wsl", "kimi", "hermes", "gemini cli", "omp", "jcode", "snow", "openclaw", "openmausbot", "aside", "ante", "proc"], words: /\bagents?\b|\bClaude Code\b|\bCodex\b/i },
  { key: "Providers", zh: "供应商", prefixes: ["provider", "providers", "catalog", "accounts", "account", "signin", "sign-in", "quota", "balance", "checkin", "check-in", "zcode", "models", "codexcat", "subscriptions", "keys", "presets", "quotas", "copilot", "chatgpt", "workbuddy", "volcengine", "bailian"], words: /\bproviders?\b|\bsubscriptions?\b|\baccounts?\b|\bsign-?ins?\b|\bpresets?\b/i },
  { key: "Plugins", zh: "插件", prefixes: ["plugin", "plugins", "plugin host", "plugin panels", "agy", "antigravity", "registry"], words: /\bplugins?\b/i },
  { key: "Usage", zh: "用量", prefixes: ["usage", "spend", "ledger", "costs", "pricing"], words: /\busage\b|\bspend(?:ing)?\b/i },
  { key: "Sessions", zh: "会话", prefixes: ["sessions", "session", "chat page", "chat"], words: /\bsessions?\b/i },
  { key: "Library", zh: "资源库", prefixes: ["library", "memory", "mcpauth", "mcp router", "mcp", "hub", "skillscan", "skills", "instructions", "search", "web search", "transcribe"], words: /\blibrary\b|\bMCP\b|\bskills?\b|\bmemory\b|\bhooks?\b/i },
  { key: "Masking", zh: "脱敏", prefixes: ["redact", "pii", "masking", "imgmask", "maskrec", "privacy"], words: /\bmask(?:ing|ed)?\b|\bredact/i },
  { key: "Artifacts", zh: "Artifacts", prefixes: ["artifacts", "artifact"], words: /\bartifacts?\b/i },
  { key: "Settings", zh: "设置", prefixes: ["settings", "update", "updates", "whatsnew", "what's new", "sync", "davsync", "backup", "alerts", "tray", "cli", "notes", "i18n"], words: /\bsettings\b|\bwhat's new\b|\bupdates?\b|\btray\b/i },
  { key: "Interface", zh: "界面", prefixes: ["gui", "web", "panel", "edit", "names", "tui", "ui", "theme"], words: null },
  { key: "Other", zh: "其他", prefixes: [], words: null },
];
const OTHER = AREAS.length - 1, INTERFACE = AREAS.findIndex((a) => a.key === "Interface");

// GENERIC: prefixes that say only "the GUI"; such a subject's area is the
// first of AREAS' words it says ("gui: the Providers page …"), else
// Interface
const GENERIC = new Set(["gui", "web", "panel", "edit", "tui", "ui"]);
const BY_PREFIX = new Map(AREAS.flatMap((a, i) => a.prefixes.map((p) => [p, i])));

// KINDS: the notes' big headings, what's new first, in English and in the
// GUI's Chinese (i18n.js, as tHeading shows them)
export const KINDS = [
  { id: "feature", en: "Features", zh: "新功能" },
  { id: "improvement", en: "Improvements", zh: "改进" },
  { id: "performance", en: "Performance Improvements", zh: "性能改进" },
  { id: "fix", en: "Bug Fixes", zh: "错误修复" },
];

// areaOf is the index in AREAS of the area a commit subject is about: the
// first area its prefix names, as the commit's author put its own part
// first ("agent, gateway, library:" is Agents, "provider, gui:"
// Providers); a GUI-wide prefix is read by its subject's words, and only
// when no other prefix names an area; Other for a subject with no prefix,
// or one that names nothing above.
export function areaOf(subject) {
  const m = /^([^:\n]{1,60}):\s/.exec(String(subject || ""));
  if (!m) return OTHER;
  let generic = OTHER;
  // split outside parentheses first, then split scopes inside parentheses so
  // "fix(gateway, provider): …" keeps both scopes intact (#10854)
  const split = (s) => s.split(/[,/]| and /).map((n) => n.trim().toLowerCase().replace(/\s+tests?$/, "")).filter(Boolean);
  const parts = [];
  let depth = 0, start = 0;
  for (let i = 0; i < m[1].length; i++) {
    const ch = m[1][i];
    if (ch === "(") depth++;
    else if (ch === ")" && depth > 0) depth--;
    else if (depth === 0) {
      if (ch === "," || ch === "/") {
        parts.push(m[1].slice(start, i));
        start = i + 1;
      } else if (m[1].slice(i, i + 5) === " and ") {
        parts.push(m[1].slice(start, i));
        i += 4;
        start = i + 1;
      }
    }
  }
  parts.push(m[1].slice(start));
  for (const part of parts) {
    const outer = split(part.replace(/\([^)]*\)/g, ""));
    const scopes = [...part.matchAll(/\(([^)]*)\)/g)].flatMap((x) => split(x[1]));
    for (const name of [...outer, ...scopes]) {
      const i = BY_PREFIX.get(name);
      if (i === undefined) continue;
      if (!GENERIC.has(name)) return i;
      if (generic === OTHER) generic = wordsArea(String(subject).slice(m[0].length));
    }
  }
  return generic;
}

// wordsArea is the area whose word comes first in s, else Interface
function wordsArea(s) {
  let best = INTERFACE, at = Infinity;
  AREAS.forEach((a, i) => {
    const m = a.words && a.words.exec(s);
    if (m && m.index < at) at = m.index, best = i;
  });
  return best;
}

// prompt is what DeepSeek is asked for the commits' entries: JSON, each
// entry naming its kind and the commits (by their number) it came from
export function prompt(subjects) {
  return `Below are the git commit subjects of one release of magpie, numbered. Write its changelog for users.

Answer with JSON only, no other text:
{"entries": [{"kind": "feature" | "improvement" | "performance" | "fix", "commits": [numbers], "text": "one sentence"}]}

- One entry per change a user can notice. Commits about the same change make one entry, naming all of them.
- Skip trivial commits: tests, docs, lessons, refactors and other changes users don't notice.
- feature: something new a user can do. improvement: something that works better. performance: something faster, or using less memory or CPU. fix: something that was broken.
- Order the entries most important first: what users of magpie's main parts notice (routing and the gateway, agents, providers and subscriptions) before small polish (styling, wording, replays, animations).
- Use clear, non-technical language. Keep product names (magpie, Claude Code, Codex, …) and issue numbers (#123) as written.

Commits:
${subjects.map((s, i) => `${i + 1}. ${s}`).join("\n")}`;
}

// entries reads DeepSeek's answer: the JSON object, also inside a ```json
// fence or after a word or two, each entry with its text, kind (an
// unknown one an improvement) and area: the area most of the commits it
// names are about, the more important one on a tie (a commit it can't
// name counts for nothing; with none, Other). Null when the
// answer has no entry, so notes.sh asks for the plain changelog instead.
export function entries(answer, subjects) {
  const s = String(answer || "");
  const a = s.indexOf("{"), b = s.lastIndexOf("}");
  if (a < 0 || b < a) return null;
  let got;
  try { got = JSON.parse(s.slice(a, b + 1)); } catch { return null; }
  const list = Array.isArray(got) ? got : got && Array.isArray(got.entries) ? got.entries : null;
  if (!list) return null;
  const out = [];
  for (const e of list) {
    const text = typeof e?.text === "string" ? e.text.replace(/\s+/g, " ").trim() : "";
    if (!text) continue;
    const kind = KINDS.some((k) => k.id === e.kind) ? e.kind : "improvement";
    const count = new Array(AREAS.length).fill(0);
    for (const n of new Set(Array.isArray(e.commits) ? e.commits : [e.commits])) {
      const i = Number(n);
      if (Number.isInteger(i) && i >= 1 && i <= subjects.length) {
        const a = areaOf(subjects[i - 1]);
        if (a !== OTHER) count[a]++;
      }
    }
    let area = OTHER;
    count.forEach((c, i) => { if (c > count[area] || (c && c === count[area] && i < area)) area = i; });
    out.push({ kind, area, text });
  }
  return out.length ? out : null;
}

// render writes entries as the notes' markdown in lang ("en" or "zh"),
// texts[i] standing in for entries[i].text when given (the translation)
export function render(list, lang = "en", texts = null) {
  const out = [];
  for (const k of KINDS) {
    const of = list.map((e, i) => ({ ...e, text: texts ? texts[i] : e.text })).filter((e) => e.kind === k.id);
    if (!of.length) continue;
    if (out.length) out.push("");
    out.push("## " + (lang === "zh" ? k.zh : k.en));
    AREAS.forEach((a, i) => {
      const here = of.filter((e) => e.area === i);
      if (!here.length) return;
      out.push("### " + (lang === "zh" ? a.zh : a.key));
      for (const e of here) out.push("- " + e.text);
    });
  }
  return out.join("\n");
}

// zhPrompt asks for the entries' texts in Chinese, as a JSON array of as
// many strings in the same order
export function zhPrompt(list) {
  return `Translate each of these release-note lines into Simplified Chinese. Keep markdown, links, code spans, issue numbers (#123) and product names (magpie, Claude Code, Codex, …) as they are. Use plain words.

Answer with a JSON array of ${list.length} strings, in the same order, and nothing else.

${JSON.stringify(list.map((e) => e.text), null, 1)}`;
}

// zhTexts reads zhPrompt's answer: the array, or null when it isn't one
// of as many strings
export function zhTexts(answer, list) {
  const s = String(answer || "");
  const a = s.indexOf("["), b = s.lastIndexOf("]");
  if (a < 0 || b < a) return null;
  let got;
  try { got = JSON.parse(s.slice(a, b + 1)); } catch { return null; }
  if (!Array.isArray(got) || got.length !== list.length) return null;
  const texts = got.map((x) => (typeof x === "string" ? x.replace(/\s+/g, " ").trim() : ""));
  return texts.every(Boolean) ? texts : null;
}

// isAreaHeading says whether a line is an area heading as render writes it, in
// either language
const AREA_NAMES = new Set(AREAS.flatMap((a) => [a.key.toLowerCase(), a.zh.toLowerCase()]));
export const isAreaHeading = (line) => {
  const m = /^\s{0,3}###\s+(.*?)\s*#*\s*$/.exec(line);
  return !!m && AREA_NAMES.has(m[1].toLowerCase());
};

// withoutAreas is md with its area headings taken out, each entry left
// under its kind: the notes as an app before AREAS_FROM drew them (its
// merged What's new made each ### heading a section of its own, so the
// entries lost their kind)
export function withoutAreas(md) {
  return String(md || "").split(/\r?\n/).filter((l) => !isAreaHeading(l)).join("\n");
}
