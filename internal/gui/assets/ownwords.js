// magpie's own words, beside the accounts Hide accounts hides.
// A provider named 备用, 测试 or Key, or an account called Work, is hidden
// where the user's name stands, and not in what magpie itself says: the
// button 测试, the badge 默认, "API Key" in a hint (0xBCD18E on X). magpieSays
// answers for one name found in one text, and in doubt it says no: the name
// is the user's, and hides. app.js imports this once accounts hide, so it
// weighs nothing on a page that shows them; till it is in, every name found
// hides, and the page is masked again when it comes.
//
// An element remembers what it was written with (tookSaid, i18n.js): _says
// and _asked vouch for the phrase t() gave for it. What t() gives back as it
// was asked, as on an English page, may be data passed through it (a menu's
// t(o.name)), so that counts on a control or a heading alone (HEADS). _late
// vouches for a name within it, never for one it is whole. A page's own words
// carry theirs in data-en, data-en-title and data-en-placeholder; a writer
// says _own.
const HEADS = "button, label, input, th, h1, h2, h3, h4, h5, h6, .k, .label";
// phrases are what magpie says on this page, as one string to look a name
// up in: every translation, or on an English page the English of them
// (english), which a page given its own language alone hasn't got
// (onelang.go), and asks for once: a name found on it hides till then.
let phrases = "", phrasesFor = null, english = "", slotted = null;
const phrasesOf = new Map(); // a name → the phrases it is in
const judged = new Map(); // a name, its place and its text → magpieSays
const joined = (ps) => "\0" + ps.join("\0") + "\0";
// a phrase as its fixed parts, between its {slots}
const cut = (whole) => Object.assign(whole.split(/\{\w+\}/), { whole, slots: whole.match(/\{\w+\}/g) });
function phrasesWith(w) {
  if (phrasesFor !== locale) {
    phrasesFor = locale;
    phrasesOf.clear();
    judged.clear();
    slotted = null;
    const here = I18N[locale === "en" ? [...wordsHere][1] : locale];
    phrases = locale !== "en" ? joined(Object.values(here || {})) : here ? joined(Object.keys(here)) : english;
    if (!phrases) fetch("words.js?l=ja").then((r) => r.ok ? r.text() : "").then((s) => {
      const keys = s.split("\n").map((l) => /^\s*("(?:[^"\\]|\\.)*"):/.exec(l)?.[1]).filter(Boolean);
      english = joined(keys.map((k) => JSON.parse(k)));
      phrasesFor = null;
      if (keys.length) window.hideAccounts?.again();
    }).catch(() => {});
  }
  let ps = phrasesOf.get(w);
  if (ps) return ps;
  ps = [];
  for (let i = phrases.indexOf(w); i >= 0;) {
    const end = phrases.indexOf("\0", i);
    ps.push(cut(phrases.slice(phrases.lastIndexOf("\0", i) + 1, end).replace(/^window: /, "")));
    i = phrases.indexOf(w, end);
  }
  phrasesOf.set(w, ps);
  return ps;
}
const letters = (s) => s.match(/[\p{L}\p{N}]/gu)?.length || 0;
// fit lays a phrase's parts over s, whose slots may hold anything: where
// each part stands at the earliest and at the latest, null when s isn't it
function fit(parts, s) {
  const last = parts.length - 1, end = s.length - parts[last].length;
  if (!last) return s === parts.whole ? [[0], [0]] : null;
  if (end < parts[0].length || !s.startsWith(parts[0]) || !s.endsWith(parts[last])) return null;
  const early = [0], late = [];
  for (let k = 1, from = parts[0].length; k < last; k++) {
    const p = s.indexOf(parts[k], from);
    if (p < 0 || (from = p + parts[k].length) > end) return null;
    early.push(p);
  }
  early.push(late[last] = end);
  for (let k = last - 1; k > 0; k--) late[k] = s.lastIndexOf(parts[k], late[k + 1] - parts[k].length);
  late[0] = 0;
  return [early, late];
}
// the fixed part the n characters at i stand in, as the phrase can only be
// laid; and whether they can be what fills a slot of it, but for one of
// a figure or a time, which no name does
const FIGURE = /^\{(n|m|when|time|date|weekday|ago|days|hours|secs|ms|duration|pct|size|tokens|turns|total|usd|price|amount)\}$/;
const partAt = (parts, at, i, n) => at ? parts.findIndex((p, k) => at[0][k] === at[1][k] && at[0][k] <= i && i + n <= at[0][k] + p.length) : -1;
const inSlot = (parts, at, s, i, n) => at && parts.some((p, k) => {
  const before = i - (parts[k - 1]?.length || 0), end = i + n;
  return k && !FIGURE.test(parts.slots[k - 1]) && (k > 1 ? before >= at[0][k - 1] && s.startsWith(parts[k - 1], before) : !before) && (parts[k + 1] === undefined ? end === at[1][k] : end <= at[1][k] && s.startsWith(p, end));
});
// said: whether they are magpie's in s, which it wrote as the phrase own
const said = (ps, own, s, i, n) => {
  const p = ps.find((p) => p.whole === own);
  return !!p && (partAt(p, fit(p, s), i, n) >= 0 || s.startsWith(own + LEAD) && i + n <= own.length);
};
// slottedOver: magpie's phrases with a slot that may lie over s, which begins
// and ends as they do: kept by their first letter, by their last where a
// slot comes first, and apart where they have neither
const endsOf = (first, last) => first ? first[0] : last ? "\0" + last[last.length - 1] : "";
function slottedOver(s) {
  if (!slotted) {
    slotted = new Map();
    for (const whole of phrases.split("\0")) {
      const p = whole.includes("{") ? cut(whole) : [];
      if (p.length < 2 || !letters(p.join(""))) continue;
      const k = endsOf(p[0], p[p.length - 1]);
      if (!slotted.has(k)) slotted.set(k, []);
      slotted.get(k).push(p);
    }
  }
  return [endsOf(s), endsOf("", s), ""].flatMap((k) => slotted.get(k) || []);
}
// read: whether they are, by the text alone: one phrase of magpie's, or
// several with " · ", a new line or a sentence's end between them, says
// more there than the name does, and none has a slot the name may fill.
// The mark that ends a sentence is matched and stays with it: a lookbehind
// for it is a syntax error before Safari 16.4, and takes the whole file.
const BETWEEN = /[.!?:;。！？：；]?(?: · |\n(?:• )?)|(?:[.!?:;](?=\s)|[。！？：；])\s*/g;
function read(ps, s, i, n) {
  const spans = [], from = [...new Set([0, /\S/.exec(s).index])], to = [...new Set([s.length, s.trimEnd().length])];
  for (const m of s.matchAll(BETWEEN)) {
    const gap = m.index + (/^\S/.test(m[0]) ? 1 : 0);
    if (gap >= i + n) to.push(gap);
    else if (m.index + m[0].length <= i) from.push(m.index + m[0].length);
  }
  for (const f of from) for (const e of to) spans.push([s.slice(f, e), i - f]);
  const name = letters(s.slice(i, i + n));
  // letters is dear, and most phrases don't lie over s at all
  const saysMore = (p, [s, i]) => { const k = partAt(p, fit(p, s), i, n); return k >= 0 && letters(p[k]) > name; };
  if (!ps.some((p) => spans.some((o) => saysMore(p, o)))) return false;
  return !spans.some(([s, i]) => slottedOver(s).some((p) => inSlot(p, fit(p, s), s, i, n)));
}
// magpieSays: whether the name w found at i of the text s, in the element
// e, is magpie's own word there
function magpieSays(s, i, w, e) {
  // a bit of a text cut up already is judged as the whole it was, at
  // each place it could be
  if (e.className === "pii-run") {
    const kids = [...e.childNodes], raw = (n) => n.dataset?.raw ?? n.data, all = kids.map(raw).join("");
    let at = 0;
    return kids.every((n) => { const from = at; at += raw(n).length; return n.data !== s || magpieSays(all, from + i, w, e.parentElement); });
  }
  if (e._own && s.startsWith(e._own) && i + w.length <= e._own.length) return true;
  const ps = phrasesWith(w), { en, enTitle, enPlaceholder } = e.dataset;
  if (!ps.length) return false;
  const mine = (asked) => asked && said(ps, I18N[locale]?.[asked] ?? asked, s, i, w.length);
  if (e._says === s && (s !== w || s !== e._asked || e.matches(HEADS)) && mine(e._asked) || mine(en) || mine(enTitle) || mine(enPlaceholder)) return true;
  if (s.trim() === w) return false;
  if (e._late === s && ps.some((p) => p.whole === s)) return true;
  const key = w + "\0" + i + "\0" + s;
  let is = judged.get(key);
  if (is === undefined) {
    if (judged.size > 2000) judged.clear();
    judged.set(key, is = read(ps, s, i, w.length));
  }
  return is;
}
window.magpieSays = magpieSays;
