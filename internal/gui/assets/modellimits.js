// A model's own context window and max output in the provider editor's
// Model settings (sayagoodbyeplz on Discord: WorkBuddy's deepseek-v4.1-flash
// replies 128K, not models.dev's 384K). A size typed here is staged as
// model=size in Advanced's Context window and Max output, which the Save
// sends; Advanced's field is told so it says the same. The placeholder is
// what Advanced gives every model ("*"), else what is listed. app.js
// imports this when it draws a model's row, so it weighs nothing on the core.
// Its own system prompt (liucl on X) is staged as modelPrefs[id].system,
// in a box shown at the row's end (app.css's order), before unsaved.
// Its own note (lixiaoshuang15 on X), one line shown under its name in
// Claude Desktop's model menu and sent nowhere else, is staged as
// modelPrefs[id].note, under an Advanced fold of its own after the system
// prompt, open while it has one: few set it, so the row stays light.
window.modelLimitsFill = function (at, m, p, changed) {
  const id = m.id;
  return [...[
    ["contexts", "Context window", m.listed || m.context, p.contexts, t("The window agents are told {id} takes; empty: the vendor's or models.dev's", { id }), (v) => t("Context window: {v} is not a length like 128k or 1m", { v })],
    ["outputs", "Max output", m.listedOutput || m.output, p.outputs, t("The most a reply of {id} may hold, told to agents as their max tokens and kept to by magpie; empty: the vendor's or models.dev's", { id }), (v) => t("Max output: {v} is not a number of tokens like 32k", { v })],
  ].map(([k, label, listed, saved, tip, said]) => {
    const box = el("label", "msame mlimit");
    box.dataset.limit = k;
    const now = () => parseContexts(draft[k] || "").map || {};
    const own = () => now()[id];
    const shownOf = () => own() ? tokenSize(own()) : "";
    // a window over the listed one isn't told, so "*" shows as the listed
    const placeholder = () => { const all = now()["*"]; return all ? tokenSize(k === "contexts" && listed && listed < all ? listed : all) : listed ? tokenSize(listed) : ""; };
    const i = input(shownOf(), placeholder());
    i.title = tip;
    i.spellcheck = false;
    i.onchange = () => {
      const typed = i.value.trim();
      const cx = parseContexts(draft[k] || "");
      if (cx.error) { i.value = shownOf(); status(said(cx.error), "warn"); return; }
      const n = typed === "" ? 0 : tokensTyped(typed);
      if (!(n > 0) && typed !== "") { i.value = shownOf(); status(said(typed), "warn"); return; }
      if (n) cx.map[id] = n; else delete cx.map[id];
      draft[k] = contextsText(cx.map);
      const adv = at.closest(".editor")?.querySelector("input." + k);
      if (adv) { adv.value = draft[k]; adv.dispatchEvent(new Event("input")); }
      i.value = shownOf();
      changed();
    };
    i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") i.blur(); else if (e.key === "Escape") { i.value = shownOf(); i.blur(); } };
    box.append(el("span", "", t(label)), i);
    at.append(box);
    const again = () => { if (document.activeElement !== i) i.value = shownOf(); i.placeholder = placeholder(); };
    return { i, own, again, saved: () => saved?.[id] || 0 };
  }), modelSystemFill(at, m, changed), ...modelSpeedFill(at, m, changed), ...modelEffortByFill(at, m, changed), ...modelUpstreamFill(at, m, p, changed), modelNoteFill(at, m, changed), ...modelListFill(at, m, p, changed), ...modelPersistFill(at, m, p)];
};

// Codex's Persistent, given to a model by hand (MiPoNianYou on X: a custom
// provider's Astra had none). Only the Responses API has a word for it, so
// its tick is greyed, saying so, while the model is asked on another:
// asksResponses reads the draft as provider.CanSayPersistent reads what is
// saved.
const PERSIST = "persistent";
const hasURL = (p, k) => !!(draft[k] ?? p[k] ?? "").trim() || !p[k] && !!p.speaks?.includes(k);
const asksResponses = (m, p) => {
  const urls = ["chat", "responses", "anthropic", "gemini"].filter((k) => hasURL(p, k));
  if (!p.persists || !urls.includes("responses")) return false;
  const set = draft.modelPrefs?.[m.id]?.api ?? m.api ?? "";
  if (urls.length > 1 && urls.includes(set)) return set === "responses";
  return !m.auto?.length || m.auto.includes("responses");
};
const drawPersist = (tk, can, on) => {
  const cb = tk.querySelector("input");
  cb.disabled = !can;
  cb.checked = can && on;
  tk.title = t("Codex's day-long mode; other agents aren't offered it");
  tk.querySelector(".hint")?.remove();
  if (!can) tk.append(el("span", "hint", t("Responses only")));
};
// the tick in the row's own levels, which app.js draws
function modelPersistFill(at, m, p) {
  const n = (m.efforts || []).indexOf(PERSIST);
  if (n < 0 || !p.persists) return [];
  const kept = () => {
    const x = draft.modelPrefs?.[m.id] || {};
    if (x.reasonless ?? m.reasonless) return [];
    const own = x.efforts ?? m.kept ?? [];
    return own.length || m.given ? own : m.efforts;
  };
  const again = () => {
    const tk = at.parentElement?.querySelectorAll(":scope > .mlevels > label.tick")[n];
    if (tk) drawPersist(tk, asksResponses(m, p), kept().includes(PERSIST));
  };
  return [{ i: { value: "", onchange() {} }, own: () => 0, again, saved: () => 0 }];
}

// Its upstream at OpenRouter (weir2009 on X): the provider of OpenRouter's
// every request for it goes to, from the model's own list of them
// (/api/openrouter/endpoints, read when the menu opens), staged as
// modelPrefs[id].upstream. Empty is OpenRouter's choice; a client's own
// provider field still goes first.
const upstreamLists = {};
// 163840 reads 164K, as a window is said in a list
const roundTokens = (n) => n >= 1e6 ? +(n / 1e6).toFixed(1) + "M" : n >= 1e3 ? Math.round(n / 1e3) + "K" : String(n);
function modelUpstreamFill(at, m, p, changed) {
  if (!p.picksUpstream) return [];
  const id = m.id, prefs = draft.modelPrefs = draft.modelPrefs || {};
  const own = () => (prefs[id]?.upstream ?? m.upstream) || "";
  const key = p.id + "/" + id;
  const box = el("div", "msame mupstream");
  const b = el("button", "sess-pick");
  b.type = "button";
  menuOpener(b);
  b.setAttribute("aria-label", t("Upstream"));
  box.title = t("The provider at OpenRouter every request for {id} goes to, and no other; the default lets OpenRouter pick", { id });
  const nameOf = (v) => upstreamLists[key]?.find((u) => u.slug === v)?.name;
  const draw = () => {
    const v = own();
    b.classList.toggle("set", !!v);
    b.replaceChildren(el("span", "", v ? nameOf(v) || v : t("OpenRouter's choice")), svg(CHEV, 11, 1.6));
  };
  const stage = (v) => {
    const x = prefs[id] = prefs[id] || {};
    if (v === (m.upstream || "")) delete x.upstream; else x.upstream = v;
    draw();
    changed();
  };
  b.onclick = async (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    if (!upstreamLists[key]) {
      try {
        const got = await api("openrouter/endpoints?provider=" + encodeURIComponent(p.id) + "&model=" + encodeURIComponent(id));
        if (Array.isArray(got)) upstreamLists[key] = got;
      } catch {}
      if (!upstreamLists[key]) status(t("OpenRouter's providers for {id} could not be read", { id }), "warn");
      if (!b.isConnected) return;
    }
    const list = upstreamLists[key] || [];
    const opts = [{ v: "", name: "OpenRouter's choice", note: "" }, ...list.map((u) => ({
      v: u.slug, name: u.name, literalName: true,
      note: [u.slug, u.context ? roundTokens(u.context) : "", u.input || u.output ? "$" + +u.input.toFixed(4) + " / $" + +u.output.toFixed(4) : ""].filter(Boolean).join(" · "),
      find: u.slug,
    }))];
    if (own() && !list.some((u) => u.slug === own())) opts.push({ v: own(), name: own(), literalName: true, note: "" });
    draw();
    openProtoMenu(b, opts, own(), stage, "Upstream", "mpick-menu", "left", false, list.length > 8 ? "Filter…" : "");
  };
  draw();
  box.append(el("span", "", t("Upstream")), b);
  at.append(box);
  // the reset's call: empty is OpenRouter's choice
  return [{ i: { value: "", onchange: () => stage("") }, own: () => own() || 0, again: draw, saved: () => m.upstream || 0 }];
}

// What its provider's list leaves out (#8107: a relay listing gpt-6.2-astra
// with none alone and no service tier): the reasoning levels it takes, in
// place of the list's, staged as modelPrefs[id].override ([] the list's),
// and that it serves Fast, as .fastOffered. A fold of their own, open while
// either is set. Neither is a default: agents are offered them.
const LIST_LEVELS = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];
function modelListFill(at, m, p, changed) {
  const lv = !m.given || m.override;
  if (!lv && !m.offers) return [];
  const id = m.id, prefs = draft.modelPrefs = draft.modelPrefs || {};
  const pref = () => prefs[id] = prefs[id] || {};
  const saved = m.override ? m.efforts || [] : [];
  // Persistent last, where it can be said, or could be of an Astra
  const all = p.persists && (hasURL(p, "responses") || /astra/i.test(id + " " + m.name)) ? [...LIST_LEVELS, PERSIST] : LIST_LEVELS;
  const sayable = (l) => l !== PERSIST || asksResponses(m, p);
  // ticking the list's own levels sets nothing
  const listed = () => (m.override ? m.listedEfforts || [] : m.efforts || []).filter((l) => all.includes(l) && sayable(l));
  const levelsNow = () => prefs[id]?.override ?? saved;
  const fastNow = () => prefs[id]?.fastOffered ?? !!m.fastOffered;
  const d = el("details", "mmore adv-fold");
  d.open = !!(m.override || m.fastOffered);
  d.append(el("summary", "", t("Not in its list")));
  const out = [];
  if (lv) {
    const row = el("div", "mlevels");
    row.title = t("The reasoning levels {id} takes, in place of the ones its provider's list gives; none ticked: the list's", { id });
    const boxes = all.map((l) => {
      const [tk, cb] = tick(t(l), false);
      cb.onchange = () => {
        const next = all.filter((x, i) => boxes[i][1].checked);
        stage(next.join() === listed().join() ? [] : next);
      };
      row.append(tk);
      return [tk, cb];
    });
    const draw = () => {
      const on = levelsNow().length ? levelsNow() : listed();
      for (const [i, l] of all.entries()) l === PERSIST ? drawPersist(boxes[i][0], sayable(l), on.includes(l)) : boxes[i][1].checked = on.includes(l);
    };
    const stage = (v) => {
      if (v.join() === saved.join()) delete pref().override; else pref().override = v;
      draw();
      changed();
    };
    draw();
    d.append(row);
    out.push({ i: { value: "", onchange: () => stage([]) }, own: () => levelsNow().join() || 0, again: draw, saved: () => saved.join() || 0 });
  }
  if (m.offers) {
    const [tk, cb] = tick(t("Serves Fast"), fastNow());
    tk.classList.add("mfast");
    tk.title = t("Codex is offered Fast on {id}, and the Fast an agent asks for is sent; turned away, the request goes again once at the usual speed and the same effort", { id });
    const stage = (v) => {
      if (v === !!m.fastOffered) delete pref().fastOffered; else pref().fastOffered = v;
      cb.checked = fastNow();
      changed();
    };
    cb.onchange = () => stage(cb.checked);
    d.append(tk);
    out.push({ i: { value: "", onchange: () => stage(false) }, own: () => fastNow() || 0, again: () => { cb.checked = fastNow(); }, saved: () => !!m.fastOffered || 0 });
  }
  at.append(d);
  return out;
}

// Its speed (kdajenks on X): the standard one, Codex's Fast, or Ultrafast
// where an account offers it, staged as modelPrefs[id].tier. Fast is
// "priority" on the wire; an agent's own fast pick still goes first.
function modelSpeedFill(at, m, changed) {
  if (!m.canFast) return [];
  const id = m.id, prefs = draft.modelPrefs = draft.modelPrefs || {};
  const own = () => (prefs[id]?.tier ?? m.tier) || "";
  const items = [["", t("Standard speed")], ["priority", t("Fast")]];
  if (m.canUltra || own() === "ultrafast") items.push(["ultrafast", t("Ultrafast")]);
  const box = el("div", "mspeed");
  // a Claude account's fast mode is billed as extra usage (k0255947 on X)
  box.title = m.fastExtra ? t("Sent at this speed with every request for {id} from an agent with no fast pick of its own. Fast is quicker, at a higher price, billed by Anthropic as extra usage", { id })
    : t("Sent at this speed with every request for {id} from an agent with no fast pick of its own; where an account has no Ultrafast it goes fast", { id });
  const draw = () => { box.replaceChildren(segs(items, own(), (v) => stage(v))); };
  const stage = (v) => {
    const x = prefs[id] = prefs[id] || {};
    if (v === (m.tier || "")) delete x.tier; else x.tier = v;
    changed();
  };
  draw();
  at.append(box);
  // the reset's call: empty is the standard speed
  const i = { value: "", onchange: () => { stage(""); draw(); } };
  return [{ i, own, again: () => draw(), saved: () => m.tier || 0 }];
}

// Its reasoning picked per turn (GoldenLoaf12h on X): a decision model
// rates each turn as it begins, as a routing group's whose effort is
// picked per turn does, and the model is asked for that level, staged as
// modelPrefs[id].effortBy. Offered where the model reasons and a decision
// model is set up; empty is the agent's own level. The decision models
// are the server's list, the one a routing group's pickers offer
// (providers.deciders, provider.PickerDeciders): a list made here from
// each provider's own models left out a Jev the groups offered
// (GoldenLoaf12h on X).
function modelEffortByFill(at, m, changed) {
  const id = m.id, prefs = draft.modelPrefs = draft.modelPrefs || {};
  const own = () => (prefs[id]?.effortBy ?? m.effortBy) || "";
  const deciders = (providers.deciders || []).filter((d) => typeof d?.id === "string" && d.id.startsWith(d.provider + "/"))
    .map((d) => ({ v: d.id, name: d.id.slice(d.provider.length + 1), literalName: true, note: d.providerName || d.provider }));
  if (!own() && (!m.efforts?.length || !deciders.length)) return [];
  const box = el("div", "msame meffortby");
  const b = el("button", "sess-pick");
  b.type = "button";
  menuOpener(b);
  b.setAttribute("aria-label", t("Effort"));
  box.title = t("How hard {id} reasons: the level the agent asks for, or one a decision model picks as each turn begins, where the agent asks for reasoning", { id });
  const draw = () => {
    const v = own();
    b.classList.toggle("set", !!v);
    b.replaceChildren(el("span", "", v ? deciders.find((x) => x.v === v)?.name || v : t("Agent's")), svg(CHEV, 11, 1.6));
  };
  const stage = (v) => {
    const x = prefs[id] = prefs[id] || {};
    if (v === (m.effortBy || "")) delete x.effortBy; else x.effortBy = v;
    draw();
    changed();
  };
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    const opts = [{ v: "", name: "Agent's", note: "" }, ...deciders];
    if (own() && !deciders.some((x) => x.v === own())) opts.push({ v: own(), name: own(), literalName: true, note: "" });
    openProtoMenu(b, opts, own(), stage, "Decided by", "mpick-menu", "left");
  };
  draw();
  box.append(el("span", "", t("Effort")), b);
  at.append(box);
  // the reset's call: empty is the agent's
  return [{ i: { value: "", onchange: () => stage("") }, own: () => own() || 0, again: draw, saved: () => m.effortBy || 0 }];
}

// one line: its spaces and breaks are one space each, as the server keeps it
function modelNoteFill(at, m, changed) {
  const id = m.id, prefs = draft.modelPrefs = draft.modelPrefs || {};
  const own = () => (prefs[id]?.note ?? m.note) || 0;
  const box = el("label", "msame mnote");
  const i = input(own() || "", t("Shown in Claude Desktop’s model menu"));
  i.maxLength = 160;
  box.title = t("Shown under {id} in Claude Desktop’s model menu, before what magpie says of it, from Desktop’s next start; never sent to a model", { id });
  i.oninput = i.onchange = () => {
    const v = i.value.split(/\s+/).filter(Boolean).join(" "), x = prefs[id] = prefs[id] || {};
    if (v === (m.note || "")) delete x.note; else x.note = v;
    changed();
  };
  let was = "";
  i.onfocus = () => { was = i.value; };
  i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") i.blur(); else if (e.key === "Escape") { i.value = was; i.onchange(); i.blur(); } };
  box.append(el("span", "", t("Note")), i);
  const [d] = advFold({ cls: "madv", open: !!m.note, inner: false });
  d.append(box);
  at.append(d);
  return { i, own, again: () => { if (document.activeElement !== i) i.value = own() || ""; }, saved: () => m.note || 0 };
}

function modelSystemFill(at, m, changed) {
  const id = m.id, prefs = draft.modelPrefs = draft.modelPrefs || {};
  const own = () => (prefs[id]?.system ?? m.system) || 0;
  const box = el("label", "msys");
  const i = el("textarea");
  i.rows = 2;
  i.spellcheck = false;
  i.value = own() || "";
  box.title = t("Sent with every request for {id}, after the agent’s own system prompt, whichever agent sends it; empty: none", { id });
  i.oninput = i.onchange = () => {
    const v = i.value.trim(), x = prefs[id] = prefs[id] || {};
    if (v === (m.system || "")) delete x.system; else x.system = v;
    changed();
  };
  let was = "";
  i.onfocus = () => { was = i.value; };
  i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape") { i.value = was; i.onchange(); i.blur(); } };
  box.append(el("span", "", t("System prompt")), i);
  at.append(box);
  return { i, own, again: () => { if (document.activeElement !== i) i.value = own() || ""; }, saved: () => m.system || 0 };
}

// The Same as box's picker (timfang4162 on X): a button beside it opens the
// models of the models.dev catalog magpie has synced (/api/catalog/models) in
// the app's menu, filtered by id, name and maker. A pick fills the box, which
// stages it as a typed one does.
let catalogModels = null;
window.modelSamePick = (box, same) => {
  const label = t("Pick from models.dev"), b = el("button", "text action mpick");
  b.type = "button";
  b.append(svg(CHEV, 12));
  b.title = label;
  b.setAttribute("aria-label", label);
  b.setAttribute("aria-haspopup", "menu");
  const wrap = el("div", "msame-wrap");
  box.replaceWith(wrap);
  wrap.append(box, b);
  b.onclick = async (e) => {
    e.stopPropagation();
    if (!catalogModels) {
      try {
        const got = await api("catalog/models");
        if (Array.isArray(got) && got.length) catalogModels = got;
      } catch {}
    }
    if (!catalogModels) { status(t("models.dev's list could not be read"), "warn"); return; }
    const opts = catalogModels.map((c) => ({
      v: c.id, name: c.id, literalName: true,
      note: [c.name, c.context ? tokenSize(c.context) : "", c.input || c.cost ? "$" + c.input + " / $" + c.cost : ""].filter(Boolean).join(" · "),
      find: [c.name, c.maker].filter(Boolean).join(" "),
    }));
    openProtoMenu(b, opts, same.value.trim(), (v) => { same.value = v; same.onchange(); }, "Pick from models.dev", "mpick-menu", "left", false, "Filter…");
  };
};
