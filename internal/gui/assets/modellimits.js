// A model's own context window and max output in the provider editor's
// Model settings (sayagoodbyeplz on Discord: WorkBuddy's deepseek-v4.1-flash
// replies 128K, not models.dev's 384K). A size typed here is staged as
// model=size in Advanced's Context window and Max output, which the Save
// sends; Advanced's field is told so it says the same. The placeholder is
// what Advanced gives every model ("*"), else what is listed. app.js
// imports this when it draws a model's row, so it weighs nothing on the core.
// Its own system prompt (liucl on X) is staged as modelPrefs[id].system,
// in a box shown at the row's end (app.css's order), before unsaved.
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
  }), modelSystemFill(at, m, changed), ...modelSpeedFill(at, m, changed), ...modelListFill(at, m, changed)];
};

// What its provider's list leaves out (#8107: a relay listing gpt-6.2-astra
// with none alone and no service tier): the reasoning levels it takes, in
// place of the list's, staged as modelPrefs[id].override ([] the list's),
// and that it serves Fast, as .fastOffered. A fold of their own, open while
// either is set. Neither is a default: agents are offered them.
const LIST_LEVELS = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];
function modelListFill(at, m, changed) {
  const lv = !m.given || m.override;
  if (!lv && !m.offers) return [];
  const id = m.id, prefs = draft.modelPrefs = draft.modelPrefs || {};
  const pref = () => prefs[id] = prefs[id] || {};
  const saved = m.override ? m.efforts || [] : [];
  const listed = m.override ? m.listedEfforts || [] : m.efforts || [];
  const levelsNow = () => prefs[id]?.override ?? saved;
  const fastNow = () => prefs[id]?.fastOffered ?? !!m.fastOffered;
  const d = el("details", "mmore");
  d.open = !!(m.override || m.fastOffered);
  d.append(el("summary", "", t("Not in its list")));
  const out = [];
  if (lv) {
    const row = el("div", "mlevels");
    row.title = t("The reasoning levels {id} takes, in place of the ones its provider's list gives; none ticked: the list's", { id });
    const boxes = LIST_LEVELS.map((l) => {
      const [tk, cb] = tick(t(l), false);
      cb.onchange = () => {
        const next = LIST_LEVELS.filter((x, i) => boxes[i][1].checked);
        stage(next.join() === listed.join() ? [] : next);
      };
      row.append(tk);
      return [tk, cb];
    });
    const draw = () => { const on = levelsNow().length ? levelsNow() : listed; for (const [i, l] of LIST_LEVELS.entries()) boxes[i][1].checked = on.includes(l); };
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
  box.title = t("Sent at this speed with every request for {id} from an agent with no fast pick of its own; where an account has no Ultrafast it goes fast", { id });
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
