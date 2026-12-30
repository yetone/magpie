// Settings' search, through Plugins › Built-in too: a built-in's switch,
// and the settings it has there or on its own page (Gateway's Recent calls
// at a time), were found by nothing in Settings, and one switched off took
// its Settings rows away with it, so a search for it said no setting
// matched (the scattered settings audit after netube99 on X). Each built-in
// whose name, words or settings match is listed after Settings' own rows,
// off ones too, and Open goes to its row in Plugins › Built-in. Loaded by
// app.js the first time a search runs, as provlinks.js is.

// the built-in an Open is for: its row is lit (and scrolled to once) each
// time Plugins › Built-in draws it in the next few seconds, as the list is
// drawn again when the plugins are read
let featAt = null, featAtEnd = 0;
{
  const draw = window.renderBuiltins;
  window.renderBuiltins = (box, list, done) => {
    draw(box, list, done);
    const row = featAt && box.querySelector(`.feat-row[data-id="${featAt.id}"]`);
    if (!row) return;
    if (!featAt.scrolled) row.scrollIntoView({ block: "center" });
    featAt.scrolled = true;
    row.classList.add("flash");
  };
}
// fq is finder.js's findQuery; dry counts them and draws nothing
// words is each built-in's, all of them and its names' alone, read once for
// the list there is and the language shown
let words = null, wordsOf = null, wordsIn = "";
const wordsRead = (list) => {
  const say = (s) => (s ? s + " " + t(s) : "");
  wordsOf = list;
  wordsIn = document.documentElement.lang;
  words = list.map((f) => {
    const props = Object.values(f.schema?.properties || {});
    return [[say(f.name), say(f.sub), ...props.map((p) => say(p.title) + " " + say(p.description))].join(" ").toLowerCase(),
      [say(f.name), ...props.map((p) => say(p.title))].join(" ").toLowerCase()];
  });
};
window.setFeatsFind = function (fq, dry) {
  const list = (fq?.key && prefs?.builtins) || [];
  if (list.length && (wordsOf !== list || wordsIn !== document.documentElement.lang)) wordsRead(list);
  const found = list.filter((f, i) => fq.test(...words[i]));
  if (dry) return found.length;
  let box = document.getElementById("setFeats");
  if (!box) {
    box = el("section", "set-page set-feats");
    box.id = "setFeats";
    box.append(el("div", "list prefs"));
    $("#view-settings").append(box);
  }
  const rows = box.firstChild;
  // drawn again only when it changes, and a row that says the same stays
  // (keepKids in finder.js)
  const says = (f) => document.documentElement.lang + " " + f.id + (f.on ? "+" : "-") + (f.optional ? "?" : "");
  const key = document.documentElement.lang + " " + found.map(says).join(" ");
  if (box.dataset.key === key) return found.length;
  box.dataset.key = key;
  const had = new Map([...rows.children].map((r) => [r.says, r]));
  keepKids(rows, found.map((f) => {
    if (had.has(says(f))) return had.get(says(f));
    const r = el("div", "row pref feat-find");
    r.says = says(f);
    r.dataset.id = f.id;
    const who = el("div", "who");
    who.append(el("div", "name", t(f.name)));
    const sub = [f.on || f.optional ? "" : t("Off"), f.sub ? t(f.sub) : ""].filter(Boolean).join(" · ");
    if (sub) who.append(el("div", "sub", sub));
    const go = el("button", "text", t("Open"));
    go.type = "button";
    go.onclick = () => {
      // one that is installed (Skydive) is a card in Discover, not a switch
      if (f.optional) { window.pluginTabTo?.("discover"); return show("plugins"); }
      featAt = { id: f.id, scrolled: false };
      clearTimeout(featAtEnd);
      featAtEnd = setTimeout(() => { featAt = null; }, 3000);
      window.pluginTabTo?.("builtin");
      show("plugins");
    };
    r.append(who, go);
    return r;
  }));
  box.dataset.part = t("Plugins") + " › " + t("Built-in");
  box.hidden = !found.length;
  return found.length;
};
