// Shared plugin landing page (usemagpie.ai/p/<spec>): opening a shared
// plugin link in a browser automatically opens Magpie on that plugin's
// detail dialog (magpie://plugin?name=<spec>), and shows the plugin's
// details, an Open in magpie button, a Download magpie button and a CLI
// install command for anyone who needs a click first or doesn't have
// Magpie installed yet.
//
// Canonical paths:
//   /p/<pkg>                     unscoped npm package
//   /p/@<scope>/<pkg>            scoped npm package
//   /p/github/<owner>/<repo>     GitHub repository (github:owner/repo)
//   /p/<…>?icon                  the plugin's own data:image icon, decoded
// Also redirects /plugin?name=<spec> and /p/github:<owner>/<repo> to the
// canonical /p/... path.

import { esc, langOf, randomNonce, THEME, headers, day } from "./groups.js";
import { dataPicture, isDataPicture, pictureHeaders } from "./picture.js";

const SITE = "https://usemagpie.ai";
const CACHE = "https://cache.usemagpie.ai/";
const UA = { "User-Agent": "magpie-site/1 (+https://usemagpie.ai)" };
const WEEK = 7 * 864e5;
const KEEP = 86400;

const NPM = /^(@[a-z0-9][a-z0-9._~-]*\/)?[a-z0-9][a-z0-9._~-]*$/;
const GITHUB = /^github:([A-Za-z0-9][A-Za-z0-9_.-]{0,38})\/([A-Za-z0-9_.-]{1,100})$/;

const REGISTRY_URLS = [
  "https://raw.githubusercontent.com/magpie-community/plugins/main/registry.json",
  "https://cdn.jsdelivr.net/gh/magpie-community/plugins@main/registry.json",
];

export function validNPM(s) {
  return typeof s === "string" && s.length <= 214 && NPM.test(s);
}

export function validGitHub(s) {
  if (typeof s !== "string" || s.length > 214) return false;
  const m = GITHUB.exec(s);
  return !!m && !m[1].includes("..") && !m[2].includes("..") && m[2] !== "." && m[2] !== ".." && !m[2].toLowerCase().endsWith(".git");
}

export function validPluginSpec(s) {
  return validNPM(s) || validGitHub(s);
}

export function pluginPath(spec) {
  return spec.startsWith("github:") ? "/p/github/" + spec.slice(7) : "/p/" + spec;
}

export function pluginURL(spec) {
  return SITE + pluginPath(spec);
}

export function deepLink(spec) {
  return "magpie://plugin?name=" + encodeURIComponent(spec);
}

// parsePluginPath parses /p/... into { spec, canonical }, or null for an
// unknown or invalid path.
export function parsePluginPath(pathname) {
  if (!pathname.startsWith("/p/")) return null;
  const trailing = pathname.length > 3 && pathname.endsWith("/");
  const rest = pathname.slice(3).replace(/\/+$/, "");
  if (!rest) return null;
  const rawSegs = rest.split("/");
  if (rawSegs.some((s) => !s)) return null;
  let segs;
  try {
    segs = rawSegs.map(decodeURIComponent);
  } catch {
    return null;
  }
  if (segs.length === 1) {
    const s = segs[0];
    if (validNPM(s)) return { spec: s, canonical: !trailing && !s.includes("/") && rawSegs[0] === s };
    if (validGitHub(s)) return { spec: s, canonical: false };
    return null;
  }
  if (segs.length === 2) {
    const [a, b] = segs;
    if (a.includes("/") || b.includes("/")) return null;
    if (a.startsWith("@")) {
      const cand = a + "/" + b;
      if (validNPM(cand)) return { spec: cand, canonical: !trailing && rawSegs[0] === a && rawSegs[1] === b };
    }
    if (a.startsWith("github:")) {
      const cand = a + "/" + b;
      if (validGitHub(cand)) return { spec: cand, canonical: false };
    }
    return null;
  }
  if (segs.length === 3) {
    const [a, b, c] = segs;
    if (a === "github" && !b.includes("/") && !c.includes("/")) {
      const cand = "github:" + b + "/" + c;
      if (validGitHub(cand)) return { spec: cand, canonical: !trailing && rawSegs[1] === b && rawSegs[2] === c };
    }
  }
  return null;
}

const LANG_NAMES = { en: "en", zh: "zh-CN", ja: "ja" };
const DOCS_PATH = { en: "/docs/plugins", zh: "/docs/zh/plugins", ja: "/docs/ja/plugins" };

const T = {
  en: {
    pageTitle: "{name} · magpie plugin",
    ogDesc: "Open {name} in magpie to view its details and install it.",
    opening: "Opening magpie…",
    fallback: "Nothing happened? Open it below, or install magpie first.",
    mobile: "Open this link on the computer where you use magpie.",
    open: "Open in magpie",
    download: "Don’t have magpie? Download it",
    learnMore: "Learn more about magpie",
    community: "magpie community",
    pkg: "Package",
    repo: "Repository",
    author: "Publisher",
    version: "Version",
    stars: "Stars",
    license: "License",
    users: "{n} users",
    likes: "{n} likes",
    cli: "Or install from the terminal",
    copy: "Copy",
    copied: "Copied",
    unofficial: "Unofficial plugin — magpie opens its details first and installs nothing until you press Install.",
    unlisted: "Not listed in magpie’s catalog — nobody at magpie has reviewed it. magpie opens its details first and installs nothing until you press Install.",
    fine: "magpie opens the plugin’s detail dialog — nothing is installed until you press Install.",
    docs: "Plugins",
    gone: "This link doesn’t name a valid magpie plugin.",
    home: "Back to usemagpie.ai",
  },
  zh: {
    pageTitle: "{name} · magpie 插件",
    ogDesc: "在 magpie 中打开 {name} 的详情页并安装。",
    opening: "正在打开 magpie…",
    fallback: "没有反应？点击下方按钮打开，或先安装 magpie。",
    mobile: "请在安装了 magpie 的电脑上打开此链接。",
    open: "在 magpie 中打开",
    download: "还没有 magpie？下载安装",
    learnMore: "了解 magpie",
    community: "magpie 社区",
    pkg: "包名",
    repo: "仓库",
    author: "发布者",
    version: "版本",
    stars: "Star",
    license: "协议",
    users: "{n} 人在用",
    likes: "{n} 个赞",
    cli: "也可以在终端中安装",
    copy: "复制",
    copied: "已复制",
    unofficial: "非官方插件：magpie 会先打开它的详情弹窗，不会在你点击安装前自动安装任何内容。",
    unlisted: "未收录插件：magpie 没有审核过它。magpie 会先打开详情弹窗，确认后再由你点击安装。",
    fine: "打开后只会展示插件详情弹窗，点击安装前不会自动安装。",
    docs: "插件文档",
    gone: "这个链接没有指定有效的 magpie 插件。",
    home: "返回 usemagpie.ai",
  },
  ja: {
    pageTitle: "{name} · magpie プラグイン",
    ogDesc: "magpie で {name} の詳細を開いてインストールします。",
    opening: "magpie を開いています…",
    fallback: "開かない場合は下のボタンを押すか、先に magpie をインストールしてください。",
    mobile: "magpie をインストールしたパソコンでこのリンクを開いてください。",
    open: "magpie で開く",
    download: "magpie がありませんか？ダウンロード",
    learnMore: "magpie について詳しく",
    community: "magpie コミュニティ",
    pkg: "パッケージ",
    repo: "リポジトリ",
    author: "公開元",
    version: "バージョン",
    stars: "Star",
    license: "ライセンス",
    users: "{n} 人が利用中",
    likes: "{n} 件のいいね",
    cli: "ターミナルからインストール",
    copy: "コピー",
    copied: "コピーしました",
    unofficial: "非公式プラグインです。magpie はまず詳細ダイアログを開き、インストールを押すまで何もインストールしません。",
    unlisted: "一覧にないプラグインです。magpie の誰もレビューしていません。まず詳細ダイアログが開き、確認後にご自身でインストールします。",
    fine: "プラグインの詳細ダイアログを開くだけです。インストールを押すまで自動では追加されません。",
    docs: "プラグイン",
    gone: "有効な magpie プラグインを指していないリンクです。",
    home: "usemagpie.ai に戻る",
  },
};

const fill = (s, o) => Object.keys(o).reduce((a, k) => a.split("{" + k + "}").join(String(o[k])), s);

const PUZZLE_SVG = `<svg class="pz" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 3v4.5M15 3v4.5M6.75 7.5h10.5v3.75a5.25 5.25 0 0 1-10.5 0zM12 16.5V21"/></svg>`;

const STYLE = `
body { min-height: 100vh; min-height: 100dvh; display: flex; flex-direction: column; }
.stage { flex: 1; display: grid; place-items: center; padding: 48px 16px 64px; }
.card { width: 100%; max-width: 480px; background: var(--card); border: 1px solid var(--line); border-radius: 20px; box-shadow: var(--shadow); padding: 34px 30px 26px; text-align: center; }
.mark { display: flex; align-items: center; justify-content: center; gap: 14px; margin-bottom: 22px; }
.mark .tile { width: 52px; height: 52px; border-radius: 14px; border: 1px solid var(--line); display: grid; place-items: center; background: var(--bg); font-weight: 650; font-size: 20px; color: var(--ink); overflow: hidden; }
.mark .tile img { width: 32px; height: 32px; object-fit: contain; border-radius: 6px; }
.mark .tile img.bird { width: 30px; height: 30px; border-radius: 0; }
.mark .tile .pz { width: 24px; height: 24px; color: var(--ink2); }
.mark .plus { color: var(--ink3); font-size: 18px; }
h1 { font-size: 23px; letter-spacing: -.02em; line-height: 1.25; margin: 0 0 8px; font-weight: 660; overflow-wrap: anywhere; }
.sub { color: var(--ink2); font-size: 14.5px; margin: 0 0 14px; }
.desc { color: var(--ink2); font-size: 14px; line-height: 1.55; margin: 0 0 20px; overflow-wrap: anywhere; }
dl { text-align: left; margin: 0 0 18px; border-top: 1px solid var(--line); }
dl > div { display: grid; grid-template-columns: 84px minmax(0, 1fr); gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
dt { color: var(--ink3); }
dd { margin: 0; color: var(--ink); overflow-wrap: anywhere; }
dd a { color: inherit; text-decoration: none; border-bottom: 1px solid var(--line); }
dd a:hover { border-bottom-color: var(--ink); }
dd code { font-size: 13px; }
.warn { text-align: left; font-size: 12.5px; line-height: 1.5; color: var(--ink2); background: var(--bg); border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; margin: 0 0 18px; }
.actions { display: grid; gap: 10px; }
.actions .btn { width: 100%; height: 44px; }
.counts { display: flex; justify-content: center; gap: 12px; color: var(--ink3); font-size: 13px; margin: 14px 0 0; }
.cli { margin: 18px 0 0; padding-top: 14px; border-top: 1px solid var(--line); text-align: left; }
.cli-label { font-size: 12px; color: var(--ink3); margin: 0 0 8px; }
.cli-row { display: flex; align-items: center; gap: 8px; background: var(--bg); border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.cli-row code { flex: 1; min-width: 0; font-size: 12.5px; overflow-x: auto; white-space: nowrap; color: var(--ink); }
.cli-row button { flex: none; height: 28px; padding: 0 10px; border: 1px solid var(--line); border-radius: 7px; background: var(--card); color: var(--ink2); font: inherit; font-size: 12px; cursor: pointer; }
.cli-row button:hover { color: var(--ink); border-color: var(--ink3); }
.fine { color: var(--ink3); font-size: 12.5px; margin: 16px 0 0; line-height: 1.55; }
.foot { text-align: center; font-size: 13px; color: var(--ink3); padding: 0 16px 28px; }
.foot a { text-decoration: none; color: var(--ink2); }
.foot a:hover { color: var(--ink); }
@media (max-width: 480px) { .card { padding: 28px 20px 22px; border-radius: 16px; } dl > div { grid-template-columns: 1fr; gap: 4px; } }
`;

// Client script: chooses the right OS download link, handles CLI copy,
// swaps a broken icon for the puzzle glyph, and auto-opens magpie://plugin
// on desktop arrival (falling back cleanly when blocked or uninstalled).
const CLIENT_SCRIPT = `(()=>{
const $=id=>document.getElementById(id);
const open=$("open"),dl=$("dl"),sub=$("sub"),cp=$("copy"),cli=$("cli"),ic=$("icon");
if(ic){ic.addEventListener("error",()=>{const p=ic.parentElement;if(p)p.innerHTML=ic.dataset.fb||""});}
if(cp&&cli){cp.addEventListener("click",()=>{navigator.clipboard&&navigator.clipboard.writeText(cli.textContent).then(()=>{const was=cp.textContent;cp.textContent=cp.dataset.done;setTimeout(()=>{cp.textContent=was},1500)}).catch(()=>{})});}
const ua=navigator.userAgent||"";
const mobile=/iPhone|iPad|iPod|Android/.test(ua);
if(dl&&!mobile){
  if(/Windows/.test(ua))dl.href="/download/windows";
  else if(/Mac/.test(ua))dl.href="/download/mac-arm64";
  else dl.href="/#get";
}
if(mobile){
  if(sub&&sub.dataset.mobile)sub.textContent=sub.dataset.mobile;
  if(open)open.remove();
  if(dl&&dl.dataset.more){dl.href="/";dl.textContent=dl.dataset.more;}
  return;
}
if(!open)return;
const link=open.getAttribute("href");
if(!link||!link.startsWith("magpie://"))return;
let left=false;
addEventListener("blur",()=>{left=true});
document.addEventListener("visibilitychange",()=>{if(document.hidden)left=true});
setTimeout(()=>{location.href=link},350);
setTimeout(()=>{if(!left&&sub&&sub.dataset.fallback)sub.textContent=sub.dataset.fallback},2600);
})();`;

async function cached(name) {
  if (typeof caches === "undefined" || !caches.default) return null;
  try {
    const hit = await caches.default.match(new Request(CACHE + name));
    return hit ? await hit.json() : null;
  } catch {
    return null;
  }
}

function remember(ctx, name, v, ttl) {
  if (typeof caches === "undefined" || !caches.default || !ctx?.waitUntil) return;
  ctx.waitUntil(
    caches.default
      .put(new Request(CACHE + name), new Response(JSON.stringify(v), { headers: { "Content-Type": "application/json", "Cache-Control": `max-age=${ttl}` } }))
      .catch(() => {}),
  );
}

async function registryData(ctx) {
  const hit = await cached("registry");
  if (hit && Array.isArray(hit.plugins)) return hit;
  for (const u of REGISTRY_URLS) {
    try {
      const res = await fetch(u, { headers: UA });
      if (!res.ok) continue;
      const got = await res.json();
      if (!Array.isArray(got?.plugins) || !got.plugins.length) continue;
      remember(ctx, "registry", got, 600);
      remember(ctx, "registry-good", got, KEEP);
      return got;
    } catch {}
  }
  const good = await cached("registry-good");
  return good && Array.isArray(good.plugins) ? good : null;
}

// Known curated/provider icon slugs served from site/public/icons/.
// MONO_ICONS are drawn in currentColor (black in <img>), inverted in dark
// mode via .bird in docs.css.
const LOCAL_ICONS = {
  opencode: "opencode.svg", zcode: "zcode.png", devin: "devin.svg", factory: "factory.svg",
  xai: "xai.svg", grok: "xai.svg", commandcode: "commandcode.svg", mimocode: "mimocode.svg",
  cursor: "cursor.svg", codex: "codex-color.svg", "codex-color": "codex-color.svg",
  openai: "openai.svg", claude: "claude-color.svg", "claude-color": "claude-color.svg",
  copilot: "githubcopilot.svg", githubcopilot: "githubcopilot.svg",
  gemini: "gemini-color.svg", "gemini-color": "gemini-color.svg",
  antigravity: "antigravity-color.svg", "antigravity-color": "antigravity-color.svg",
  deepseek: "deepseek-color.svg", "deepseek-color": "deepseek-color.svg",
  kimi: "kimi.svg", zhipu: "zhipu-color.svg", "zhipu-color": "zhipu-color.svg",
  qwen: "qwen-color.svg", "qwen-color": "qwen-color.svg",
  minimax: "minimax-color.svg", "minimax-color": "minimax-color.svg",
  mistral: "mistral-color.svg", "mistral-color": "mistral-color.svg",
  openrouter: "openrouter.svg", groq: "groq.svg", ollama: "ollama.svg",
  volcengine: "volcengine-color.svg", "volcengine-color": "volcengine-color.svg",
  vercel: "vercel.svg", nvidia: "nvidia-color.svg", "nvidia-color": "nvidia-color.svg",
  modelscope: "modelscope-color.svg", "modelscope-color": "modelscope-color.svg",
  longcat: "longcat.svg", meta: "meta-color.svg", "meta-color": "meta-color.svg",
  vscode: "vscode.svg", pi: "pi.svg",
};
const MONO_ICONS = new Set([
  "opencode.svg", "devin.svg", "factory.svg", "xai.svg", "commandcode.svg", "mimocode.svg",
  "cursor.svg", "openai.svg", "githubcopilot.svg", "kimi.svg", "openrouter.svg", "groq.svg",
  "ollama.svg", "vercel.svg", "longcat.svg", "vscode.svg", "pi.svg",
]);

// safeIcon is where the page's <img> finds a plugin's icon: a curated
// slug from /icons/, an https picture through /api/icon, or a data:image
// URI (a package.json's magpie.icon, as most Discover plugins give theirs)
// from the page's own ?icon, which keeps the page small and its CSP's
// img-src 'self'.
function safeIcon(ic, spec) {
  if (typeof ic !== "string" || !ic) return null;
  const local = LOCAL_ICONS[ic];
  if (local) return { src: "/icons/" + local, mono: MONO_ICONS.has(local) };
  if (isDataPicture(ic)) return { src: pluginPath(spec) + "?icon", mono: false };
  if (!ic.startsWith("https://")) return null;
  try {
    const u = new URL(ic);
    if (u.protocol !== "https:" || u.username || u.password) return null;
    if (u.hostname === "usemagpie.ai" || u.hostname.endsWith(".usemagpie.ai")) return null;
    return { src: "/api/icon?url=" + encodeURIComponent(u.toString()), mono: false };
  } catch {
    return null;
  }
}

function safeSourceURL(spec, tag) {
  if (spec.startsWith("github:")) return "https://github.com/" + spec.slice(7);
  if (tag && typeof tag.url === "string" && tag.url.startsWith("https://github.com/")) return tag.url;
  return "https://www.npmjs.com/package/" + spec;
}

async function countsOf(env, spec, now) {
  const db = env?.PLUGINS;
  if (!db) return { users: 0, likes: 0 };
  try {
    const [u, l] = await db.batch([
      db.prepare("SELECT COUNT(*) AS n FROM installs WHERE plugin = ?1 AND day >= ?2").bind(spec, day(now - WEEK)),
      db.prepare("SELECT COUNT(*) AS n FROM likes WHERE plugin = ?1").bind(spec),
    ]);
    return { users: Number(u?.results?.[0]?.n) || 0, likes: Number(l?.results?.[0]?.n) || 0 };
  } catch {
    return { users: 0, likes: 0 };
  }
}

function gone(lang) {
  const t = T[lang];
  return new Response(
    `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>${esc(t.gone)}</title>` +
      `<style>:root{color-scheme:light dark}body{margin:0;min-height:100vh;display:grid;place-items:center;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;background:Canvas;color:CanvasText;padding:24px;text-align:center}p{opacity:.75}a{color:inherit}</style>` +
      `<p>${esc(t.gone)} <a href="/">${esc(t.home)}</a></p>`,
    { status: 404, headers: { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" } },
  );
}

// listingOf is the plugin's entry in the community registry and in the
// Discover list, each null when it has none.
async function listingOf(spec, ctx, opts) {
  const ghLow = spec.startsWith("github:") ? spec.slice(7).toLowerCase() : "";
  const [regData, tagData] = await Promise.all([
    opts.registry ? opts.registry() : registryData(ctx),
    opts.tagged ? opts.tagged() : Promise.resolve(null),
  ]);
  const reg = (regData?.plugins || []).find((p) => p && p.package === spec) || null;
  const tag = (tagData?.plugins || []).find((p) => p && (p.spec === spec || (ghLow && typeof p.repo === "string" && p.repo.toLowerCase() === ghLow))) || null;
  return { reg, tag };
}

// ownIcon serves /p/<spec>?icon: the data:image icon the plugin's listing
// gives, decoded, as /api/icon serves an https one.
async function ownIcon(spec, ctx, opts) {
  const { reg, tag } = await listingOf(spec, ctx, opts);
  const pic = dataPicture(reg?.icon) || dataPicture(tag?.icon);
  if (!pic) return new Response("no picture\n", { status: 404, headers: { "Cache-Control": "public, max-age=300" } });
  return new Response(pic.bytes, { headers: pictureHeaders(pic.type, 3600) });
}

// page handles /p/... and /plugin?name=... on usemagpie.ai, or returns null
// for any other path.
export async function page(req, env, ctx, opts = {}) {
  const url = new URL(req.url);
  const isP = url.pathname === "/p" || url.pathname.startsWith("/p/");
  const isPlugin = url.pathname === "/plugin" || url.pathname === "/plugin/";
  if (!isP && !isPlugin) return null;
  if (req.method !== "GET" && req.method !== "HEAD") return null;

  const { lang, pinned } = langOf(req);
  const keepLang = pinned ? `?lang=${lang}` : "";

  if (isPlugin) {
    const name = (url.searchParams.get("name") || "").trim();
    if (!validPluginSpec(name)) return gone(lang);
    return Response.redirect(`${SITE}${pluginPath(name)}${keepLang}`, 301);
  }

  const parsed = parsePluginPath(url.pathname);
  if (!parsed) return gone(lang);
  if (url.searchParams.has("icon")) return ownIcon(parsed.spec, ctx, opts);
  if (!parsed.canonical) return Response.redirect(`${SITE}${pluginPath(parsed.spec)}${keepLang}`, 301);

  const spec = parsed.spec;
  const now = opts.now ?? Date.now();

  const isGH = spec.startsWith("github:");
  const gh = isGH ? spec.slice(7) : "";
  const [{ reg, tag }, counts] = await Promise.all([listingOf(spec, ctx, opts), countsOf(env, spec, now)]);

  const t = T[lang];
  const listed = !!(reg || tag);
  const community = !!reg?.community;
  const name = reg?.name || tag?.name || (isGH ? gh.split("/")[1] : spec);
  const summary =
    reg?.summary?.[lang] ||
    reg?.summary?.en ||
    tag?.summary?.[lang] ||
    tag?.summary?.en ||
    tag?.description ||
    "";
  const publisher = community ? t.community : tag?.owner || (isGH ? gh.split("/")[0] : "");
  const version = tag?.version ? (String(tag.version).startsWith("v") ? String(tag.version) : "v" + tag.version) : "";
  const stars = Number(tag?.stars) || 0;
  const license = tag?.license || "";
  const sourceURL = safeSourceURL(spec, tag);
  const icon = safeIcon(reg?.icon, spec) || safeIcon(tag?.icon, spec);
  const link = deepLink(spec);
  const cli = `magpie plugin add ${spec}`;

  const rows = [];
  rows.push(`<div><dt>${esc(isGH ? t.repo : t.pkg)}</dt><dd><a href="${esc(sourceURL)}" rel="noopener noreferrer"><code>${esc(spec)}</code></a></dd></div>`);
  if (publisher) rows.push(`<div><dt>${esc(t.author)}</dt><dd>${esc(publisher)}</dd></div>`);
  if (version) rows.push(`<div><dt>${esc(t.version)}</dt><dd>${esc(version)}</dd></div>`);
  if (stars > 0) rows.push(`<div><dt>${esc(t.stars)}</dt><dd>${esc(stars.toLocaleString("en"))}</dd></div>`);
  if (license) rows.push(`<div><dt>${esc(t.license)}</dt><dd>${esc(license)}</dd></div>`);

  const countParts = [];
  if (counts.users > 0) countParts.push(`<span>${esc(fill(t.users, { n: counts.users.toLocaleString("en") }))}</span>`);
  if (counts.likes > 0) countParts.push(`<span>${esc(fill(t.likes, { n: counts.likes.toLocaleString("en") }))}</span>`);

  const warn = community ? "" : `<p class="warn">${esc(listed ? t.unofficial : t.unlisted)}</p>\n`;
  const tile = icon
    ? `<img id="icon"${icon.mono ? ' class="bird"' : ""} src="${esc(icon.src)}" alt="" data-fb="${esc(PUZZLE_SVG)}">`
    : PUZZLE_SVG;

  const pageTitle = fill(t.pageTitle, { name });
  const ogDesc = summary || fill(t.ogDesc, { name });
  const nonce = randomNonce();

  const html = `<!doctype html>
<html lang="${LANG_NAMES[lang]}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(pageTitle)}</title>
<meta name="description" content="${esc(ogDesc)}">
<meta name="color-scheme" content="light dark">
<meta name="theme-color" content="#fafafa">
${listed ? "" : '<meta name="robots" content="noindex">\n'}<script nonce="${nonce}">${THEME}</script>
<link rel="icon" href="/favicon.png" type="image/png">
<link rel="stylesheet" href="/docs.css">
<meta property="og:title" content="${esc(pageTitle)}">
<meta property="og:description" content="${esc(ogDesc)}">
<meta property="og:url" content="${esc(pluginURL(spec))}">
<meta property="og:image" content="https://usemagpie.ai/img/og.png">
<meta name="twitter:card" content="summary_large_image">
<style>${STYLE}</style>
</head>
<body>
<div class="stage">
  <div class="card">
    <div class="mark"><div class="tile">${tile}</div><span class="plus">→</span><div class="tile"><img class="bird" src="/img/magpie-small.svg" alt="magpie"></div></div>
    <h1>${esc(name)}</h1>
    <p class="sub" id="sub" data-fallback="${esc(t.fallback)}" data-mobile="${esc(t.mobile)}">${esc(t.opening)}</p>
    ${summary ? `<p class="desc">${esc(summary)}</p>\n    ` : ""}<dl>${rows.join("")}</dl>
    ${warn}<div class="actions">
      <a class="btn" id="open" href="${esc(link)}"><img class="bird-inv" src="/img/magpie-small.svg" alt="">${esc(t.open)}</a>
      <a class="btn ghost" id="dl" href="/#get" data-more="${esc(t.learnMore)}">${esc(t.download)}</a>
    </div>
    ${countParts.length ? `<p class="counts">${countParts.join("<span>·</span>")}</p>\n    ` : ""}<div class="cli">
      <p class="cli-label">${esc(t.cli)}</p>
      <div class="cli-row"><code id="cli">${esc(cli)}</code><button type="button" id="copy" data-done="${esc(t.copied)}">${esc(t.copy)}</button></div>
    </div>
    <p class="fine">${esc(t.fine)}</p>
  </div>
</div>
<div class="foot"><a href="/">usemagpie.ai</a> · <a href="${DOCS_PATH[lang]}">${esc(t.docs)}</a></div>
<script nonce="${nonce}">${CLIENT_SCRIPT}</script>
</body>
</html>
`;

  return new Response(req.method === "HEAD" ? null : html, {
    headers: headers(nonce, "public, max-age=60, no-transform"),
  });
}
