// Settings › Privacy & Security's Try it row (renderMaskTry): text typed here is
// masked as a request would be now, and shown as the vendor would get it,
// with what was found and what would be done. It is sent to this magpie
// only, kept nowhere, and nothing of it is remembered
// (/api/masking/preview). Imported when the row is drawn, out of app.js.
let maskTry = { text: "", res: null, seq: 0, timer: 0 };
window.renderMaskTry = function renderMaskTry(s) {
  const box = $("#maskTryList");
  if (!box) return;
  box.replaceChildren();
  const r = el("div", "row pref mask-try");
  const who = el("div", "who");
  // the section head names it; the row says only what it does
  who.append(el("div", "sub", t("Paste text an agent might send: it is masked here as a request would be, and kept nowhere")));
  const area = el("textarea", "mask-try-in");
  area.value = maskTry.text;
  area.rows = 3;
  area.spellcheck = false;
  area.placeholder = t("Deploy with key sk-proj-… and mail ops@company.com");
  area.setAttribute("aria-label", t("Try it"));
  const out = el("div", "mask-try-out");
  out.setAttribute("aria-live", "polite");
  area.onkeydown = (e) => e.stopPropagation();
  area.oninput = () => {
    maskTry.text = area.value;
    clearTimeout(maskTry.timer);
    maskTry.timer = setTimeout(() => maskTryRun(out), 250);
  };
  r.append(who, area, out);
  box.append(r);
  maskTryDraw(out);
};
function maskTryRun(out) {
  const seq = ++maskTry.seq, text = maskTry.text;
  if (!text.trim()) { maskTry.res = null; maskTryDraw(out); return; }
  api("masking/preview", { text }).then((res) => {
    if (seq !== maskTry.seq) return;
    maskTry.res = res;
    maskTryDraw(out);
  }).catch((e) => { if (seq === maskTry.seq) statusTErr(e); });
}
function maskTryDraw(out) {
  out.replaceChildren();
  const res = maskTry.res;
  if (!res || !maskTry.text.trim()) { out.hidden = true; return; }
  out.hidden = false;
  const hits = res.hits || [];
  const info = new Map(hits.map((h) => [h.placeholder, h]));
  const head = el("div", "mo-lh");
  head.append(el("span", "label", t("What the vendor would get")));
  out.append(head);
  if (hits.some((h) => h.action === "block")) {
    out.append(el("div", "mask-try-note block", t("This request would be held back: nothing is sent")));
  }
  const text = el("div", "mask-try-text");
  let at = 0;
  for (const m of maskMatches(res.text, info)) {
    text.append(document.createTextNode(res.text.slice(at, m.index)));
    const h = info.get(m[0]);
    const kind = h?.kind || m[0].slice(2, -2).replace(/_[^_]*$/, "");
    const mark = el("mark", "mo-ph", m[0]);
    mark.style.setProperty("--k", maskColor(kind));
    mark.title = maskKindName(kind);
    text.append(mark);
    at = m.index + m[0].length;
  }
  text.append(document.createTextNode(res.text.slice(at)));
  out.append(text);
  if (!hits.length) out.append(el("div", "mask-try-note", t("Nothing here would be masked")));
  // each value once, by its placeholder, with what is done with it
  const seen = new Set(), list = el("div", "mask-try-hits");
  for (const h of hits) {
    if (seen.has(h.placeholder)) continue;
    seen.add(h.placeholder);
    const line = el("div", "mr-val");
    const act = h.action === "block" ? t("Held back") : h.action === "warn" ? t("Sent as written") : t("Masked");
    line.append(maskDot(h.kind), el("span", "mr-k", maskKindName(h.kind)), el("span", "mr-shape", maskShape(h.head, h.len)),
      el("span", "mr-by" + (h.by === "model" ? " model" : ""), maskByName(h.by)), el("span", "mr-act " + (h.action || "mask"), act));
    list.append(line);
  }
  if (seen.size) out.append(list);
  if (res.off) out.append(el("div", "mask-try-note", t("Masking is off: this is what Mask secrets and Mask personal data would do")));
}
