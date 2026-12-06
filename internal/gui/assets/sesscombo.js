// sesscombo.js: openSessCombo, a filter's menu with a search field over
// it: thousands of folders open at once, as only the first matches are
// drawn, and a few letters of a name or path find the one wanted.
// sessPick (app.js) imports it at the first press, so the core scripts
// don't carry it.
{
  const SESS_COMBO_MAX = 150;
  window.openSessCombo = (anchor, all, opts, value, choose, head) => {
    closeProtoMenu();
    const box = el("div", "pop proto-menu sess-menu");
    box.setAttribute("role", "menu");
    const top = el("div", "sc-top");
    const q = el("input", "sc-q");
    q.type = "search";
    q.placeholder = t("Search {n}…", { n: fmtN(opts.length) });
    q.setAttribute("aria-label", t(head));
    q.autocomplete = "off";
    q.spellcheck = false;
    top.append(el("div", "pm-head", t(head)), q);
    const list = el("div", "sc-list");
    box.append(top, list);
    let items = [];
    const iconed = opts.some((o) => o.icon);
    const item = (o) => {
      const b = el("button", "pm-item" + (o.v === value ? " on" : ""));
      b.type = "button";
      b.setAttribute("role", "menuitemradio");
      b.setAttribute("aria-checked", o.v === value);
      const tick = el("span", "pm-tick");
      if (o.v === value) tick.append(svg(CHECK, 12, 1.9));
      const words = el("span", "pm-words");
      words.append(el("span", "pm-name", o.name), el("span", "pm-note", o.note));
      b.title = o.v;
      // a menu of agents shows each one's icon; "All" keeps the room blank
      b.append(tick, ...(iconed ? [o.icon ? icon(o.icon) : el("span", "ic")] : []), words);
      b.onclick = (e) => { e.stopPropagation(); closeProtoMenu(); choose(o.v); };
      hoverFocus(b);
      return b;
    };
    const draw = () => {
      const words = q.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
      const hit = !words.length ? opts : opts.filter((o) => { const h = (o.name + " " + o.v).toLowerCase(); return words.every((w) => h.includes(w)); });
      const shown = hit.slice(0, SESS_COMBO_MAX);
      // the one picked stays in reach when it is past the first ones
      const cur = !words.length && value && !shown.some((o) => o.v === value) && opts.find((o) => o.v === value);
      items = [...(words.length ? [] : [{ v: "", name: t(all), note: "" }]), ...(cur ? [cur] : []), ...shown].map(item);
      list.replaceChildren(...items);
      bareTicks(box, items);
      if (!hit.length) list.append(el("div", "sc-none", t("No match")));
      else if (hit.length > shown.length) list.append(el("div", "sc-more", t("{n} more — type to narrow", { n: fmtN(hit.length - shown.length) })));
    };
    draw();
    q.oninput = () => { draw(); box.scrollTop = 0; };
    document.body.append(box);
    placeMenu(box, anchor);
    anchor.classList.add("open");
    const scroll = (e) => { if (scrollCloses(box, e)) closeProtoMenu(); };
    const keys = (e) => {
      const i = items.indexOf(document.activeElement);
      if ((e.key === "ArrowDown" || e.key === "ArrowUp") && items.length) {
        stepFocus(e, items, i);
      } else if (e.key === "Enter" && document.activeElement === q) {
        e.preventDefault();
        const o = items[0];
        if (o) o.click();
      } else if (i >= 0 && e.key.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey) {
        // typing on a row goes on in the search
        q.focus(NO_SCROLL);
      }
    };
    holdMenu(box, anchor, keys, scroll);
    if (typeFirst()) q.focus(NO_SCROLL);
  };
}
