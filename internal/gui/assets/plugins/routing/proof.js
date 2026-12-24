// proof.js: how a routing group's saved figure was worked out, unfolded
// under its row on the Routing groups page's savings card (the owner,
// 12-05: 每一个组节省钱的证据也要列出来…点击的时候展示出来). Each member
// that answered a call, with its calls, tokens and what they cost at its
// own list price, beside what the same tokens would have cost on the
// group's priciest member, named with its prices; the total, which is
// the row's figure; the calls of no known price, counted apart; and the
// latest calls one by one. GET /api/groups/saved/proof reads it from the
// same pass as the row (savedProof in group_savings_proof.go).
//
// saved.js asks for the open group's box as it draws the rows
// (savedProof.box) and, when a row's click opens or closes one, for the
// glide (savedProof.moved): its height opens with a strong ease-out, a
// little faster closing; with motion reduced it only fades.
(() => {
  // every figure in Settings' currency, as the row over it says its own
  // (saved.js's inSum: a sum across providers), the prices too, so the
  // table adds up in one currency
  const money = (v) => savedMoney(v);
  // a call's cents: small sums keep the digits that say them
  const cents = (v) => { const [sign, c] = inSum(v); return sign + c.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: Math.abs(c) < 1 ? 4 : 2 }); };
  const perM = (v) => { const [sign, p] = inSum(+v || 0); return sign + +p.toFixed(4); };
  const calm = () => document.documentElement.dataset.motion === "reduce" || matchMedia("(prefers-reduced-motion: reduce)").matches;
  const EASE = "cubic-bezier(.23, 1, .32, 1)", OPEN = 240, CLOSE = 180;
  // boxes: one a period and group, kept so a draw of the rows again (a
  // minute's reading, a period's) puts the same one back, not a new one
  const boxes = new Map();
  const keyOf = (period, id) => period + "\n" + id;

  function head(cells) {
    const tr = el("tr");
    for (const [text, cls] of cells) tr.append(el("th", cls || "", text));
    const thead = el("thead");
    thead.append(tr);
    return thead;
  }
  function row(cells, cls) {
    const tr = el("tr", cls || "");
    for (const [text, c, title] of cells) {
      const td = el("td", c || "", text);
      if (title) td.title = title;
      tr.append(td);
    }
    return tr;
  }
  const n = (v) => (v ? fmtN(v) : "0");
  // the 1-hour writes, among the writes, billed at their own rate, are
  // named apart wherever there are any (ManTouMT, #9328), so the cost can
  // be worked out from what the table says
  const cacheOf = (m) => {
    const cw = m.cache_write || 0, h = m.cache_write_1h || 0;
    const writes = h > 0 ? t("Cache write 5m") + " " + n(cw - h) + " · " + t("Cache write 1h") + " " + n(h) : t("Cache write") + " " + n(cw);
    return [n((m.cache_read || 0) + cw), "num", t("Cache read") + " " + n(m.cache_read || 0) + " · " + writes];
  };
  // a price per 1M tokens, the words' values: the 1-hour write's rate is
  // said when the calls it is for have 1-hour writes
  const rates = (pr) => ({ in: perM(pr?.input), out: perM(pr?.output), cr: perM(pr?.cache_read), cw: perM(pr?.cache_write), cw1h: perM(pr?.cache_write_1h ?? pr?.cache_write) });
  const nameOf = (m) => m.name || m.member;

  function fill(box, p) {
    box.drawnIn = inSum(1).join(" ");
    const dear = p.memberName || p.member;
    const dearOf = dear + (p.memberProvider ? " (" + p.memberProvider + ")" : "");
    const at = t("At {model}", { model: dear });
    const oneHour = (p.members || []).some((m) => m.cache_write_1h > 0);
    const lead = el("p", "sv-plead", t(oneHour
      ? "Each call's tokens at its own model's list price, against the same tokens at {model}'s: {in} input, {out} output, {cr} cache read, {cw} 5-minute cache write, {cw1h} 1-hour cache write per 1M tokens."
      : "Each call's tokens at its own model's list price, against the same tokens at {model}'s: {in} input, {out} output, {cr} cache read, {cw} cache write per 1M tokens.", {
      model: dearOf, ...rates(p.price),
    }));
    const tbl = el("table", "sv-ptbl sv-pmembers");
    tbl.append(head([[t("Model")], [t("In / out per 1M"), "num"], [t("Calls"), "num"], [t("Input"), "num"], [t("Output"), "num"], [t("Cache"), "num"], [t("Cost"), "num"], [at, "num"], [t("Difference"), "num"]]));
    const body = el("tbody");
    for (const m of p.members || []) {
      const priced = m.calls > 0;
      const name = [nameOf(m), "sv-pname", m.provider ? m.provider + " · " + m.member : m.member];
      if (!priced) {
        body.append(row([name, ["—", "num"], [n(m.unpriced), "num"], ["—", "num"], ["—", "num"], ["—", "num"], ["—", "num", t(m.unpriced === 1 ? "{n} call had no known price and is not counted" : "{n} calls had no known price and are not counted", { n: m.unpriced })], ["—", "num"], ["—", "num"]], "unpriced"));
        continue;
      }
      const price = m.price ? [perM(m.price.input) + " / " + perM(m.price.output), "num", t(m.cache_write_1h > 0 ? "{in} input, {out} output, {cr} cache read, {cw} 5-minute cache write, {cw1h} 1-hour cache write per 1M tokens" : "{in} input, {out} output, {cr} cache read, {cw} cache write per 1M tokens", rates(m.price))] : ["—", "num"];
      const less = m.alone - m.cost;
      body.append(row([name, price, [n(m.calls), "num"], [n(m.in), "num"], [n(m.out), "num"], cacheOf(m), [cents(m.cost), "num"], [cents(m.alone), "num"], [cents(less), "num" + (less >= 0.00005 ? " less" : "")]]));
    }
    tbl.append(body);
    const foot = el("tfoot");
    const saved = p.alone - p.cost;
    foot.append(row([[t("Total")], ["", "num"], [n(p.calls), "num"], ["", "num"], ["", "num"], ["", "num"], [money(p.cost), "num"], [money(p.alone), "num"], [money(saved), "num" + (saved >= 0.005 ? " less" : "")]]));
    tbl.append(foot);
    const scroll = el("div", "sv-pscroll");
    scroll.append(tbl);
    const parts = [lead, scroll];
    if (p.unpriced > 0) parts.push(el("p", "sv-pnote", t(p.unpriced === 1 ? "{n} call had no known price and is not counted" : "{n} calls had no known price and are not counted", { n: p.unpriced }) + "."));
    // a member with peak hours costs twice what the table says in them, and
    // a call then is weighed against the priciest member at that hour, which
    // may be another (catalog.Peak, dear.at): said, as the figures can't be
    // worked out from the prices above without it (chen, 12-23)
    if (p.peakCalls > 0) parts.push(el("p", "sv-pnote", t(p.peakCalls === 1 ? "{n} call was made in peak hours, when {models} cost twice the list price; it is weighed against the group's priciest member at that hour." : "{n} calls were made in peak hours, when {models} cost twice the list price; each is weighed against the group's priciest member at that hour.", {
      n: p.peakCalls, models: listNames((p.peakMembers || []).map((m) => nameOf(m) + (m.provider ? " (" + m.provider + ")" : ""))),
    })));
    // a call on a model listed above the priciest member is weighed at its
    // own price (dear.weigh), and one that cost more all the same says why:
    // the sums over it say neither (iTialx on X, 12-24)
    if (p.own > 0) parts.push(el("p", "sv-pnote", t(p.own === 1 ? "{n} call ran at a higher list price than {model}'s, for example on a model no longer in the group or past a long prompt's price step. It is weighed at its own price, so it saved nothing." : "{n} calls ran at a higher list price than {model}'s, for example on a model no longer in the group or past a long prompt's price step. Each is weighed at its own price, so it saved nothing.", { n: p.own, model: dearOf })));
    const lost = window.savedLost(p);
    if (lost) parts.push(el("p", "sv-pnote", lost));
    if ((p.recent || []).length) {
      const more = el("button", "text sv-pmore", t("Latest calls"));
      more.type = "button";
      more.setAttribute("aria-expanded", "false");
      const calls = el("table", "sv-ptbl sv-pcalls");
      calls.append(head([[t("Time")], [t("Agent")], [t("Model")], [t("Input"), "num"], [t("Output"), "num"], [t("Cache"), "num"], [t("Cost"), "num"], [at, "num"]]));
      const cb = el("tbody");
      for (const c of p.recent) {
        cb.append(row([[stamp(c.t), "sv-ptime"], [c.agentName || c.agent || "—"], [c.name || c.member, "sv-pname", c.member],
          [n(c.in), "num"], [n(c.out), "num"], cacheOf(c),
          [c.priced ? cents(c.cost) : "—", "num"], [c.priced ? cents(c.alone) : "—", "num"]], c.priced ? "" : "unpriced"));
      }
      calls.append(cb);
      const wrap = el("div", "sv-pscroll sv-pcallsbox");
      wrap.append(calls);
      wrap.hidden = true;
      more.onclick = (e) => {
        const open = wrap.hidden;
        const from = box.getBoundingClientRect().height;
        wrap.hidden = !open;
        more.setAttribute("aria-expanded", String(open));
        if (e.detail !== 0) more.blur();
        glide(box, from, open);
      };
      parts.push(more, wrap);
    }
    box.replaceChildren(...parts);
  }

  // glide: box from a height to its own now, opening or closing; motion
  // reduced, what is new fades in
  function glide(box, from, opening) {
    const to = box.getBoundingClientRect().height;
    for (const a of box.getAnimations()) if (a.id === "sv-pglide") a.cancel();
    if (calm()) {
      if (opening) box.animate([{ opacity: 0 }, { opacity: 1 }], { duration: OPEN, easing: EASE }).id = "sv-pglide";
      return;
    }
    if (Math.abs(to - from) < 1) return;
    const a = box.animate([{ height: from + "px", overflow: "hidden" }, { height: to + "px", overflow: "hidden" }], { duration: opening ? OPEN : CLOSE, easing: EASE });
    a.id = "sv-pglide";
  }

  // load reads the evidence into box. One opened while it is read is
  // held shut (opening) and opens once it is in, from nothing
  async function load(box, g, period) {
    box.dataset.state = "loading";
    let p = null;
    try {
      p = await api("groups/saved/proof?" + new URLSearchParams({ group: g.id, period }));
    } catch {}
    const from = !box.isConnected || box.dataset.opening ? 0 : box.getBoundingClientRect().height;
    if (p && p.id) {
      box.proof = p;
      fill(box, p);
      box.dataset.state = "";
    } else {
      box.dataset.state = "error";
      box.forRow = null; // tried again on the next draw
      box.replaceChildren(el("p", "sv-pnote", t("Couldn't read the calls behind this figure")));
    }
    const opening = !!box.dataset.opening;
    delete box.dataset.opening;
    box.style.removeProperty("height");
    box.style.removeProperty("overflow");
    if (!box.isConnected || box.dataset.leaving) return;
    if (opening) open(box);
    else glide(box, from, true);
  }
  // open: box glides open from nothing; motion reduced, it fades in
  function open(box) {
    for (const a of box.getAnimations()) if (a.id === "sv-pglide") a.cancel();
    let a;
    if (calm()) a = box.animate([{ opacity: 0 }, { opacity: 1 }], { duration: OPEN, easing: EASE });
    else {
      const to = box.getBoundingClientRect().height;
      a = box.animate([{ height: "0px", opacity: 0, overflow: "hidden" }, { height: to + "px", opacity: 1, overflow: "hidden" }], { duration: OPEN, easing: EASE });
    }
    a.id = "sv-pglide";
  }

  // box: the evidence of group g's row over period, under its row; read
  // again when the row says another figure than the evidence did
  function box(g, period) {
    const key = keyOf(period, g.id);
    let b = boxes.get(key);
    if (!b) {
      b = el("div", "sv-proof");
      b.id = "sv-proof-" + boxes.size;
      b.setAttribute("role", "region");
      b.append(el("p", "sv-pnote", t("Loading…")));
      boxes.set(key, b);
    }
    // a box going away that is wanted again stays
    if (b.dataset.leaving) {
      delete b.dataset.leaving;
      b.inert = false;
      b.removeAttribute("aria-hidden");
      for (const a of b.getAnimations()) a.cancel();
    }
    b.setAttribute("aria-label", g.name || g.id);
    // once for each reading of the row whose figure the evidence's isn't:
    // its sums, its calls, or its calls of no known price, which add to
    // no sum (ManTouMT, #9323)
    const p = b.proof;
    if (b.dataset.state !== "loading" && b.forRow !== g && (!p || p.cost !== g.cost || p.alone !== g.alone || p.calls !== g.calls || (p.unpriced || 0) !== (g.unpriced || 0))) {
      b.forRow = g;
      load(b, g, period);
    } else if (p && b.dataset.state !== "loading" && b.drawnIn !== inSum(1).join(" ")) fill(b, p); // Settings' currency moved
    return b;
  }

  // moved: a row's click opened group now's box (null: none) and closed
  // was's; the one opened glides open, the one closed is put back under
  // its row to glide shut, then goes
  function moved(hero, period, was, now) {
    const opened = now ? boxes.get(keyOf(period, now)) : null;
    if (opened?.isConnected) {
      if (opened.dataset.state === "loading") {
        // shut till what it says is in (load opens it)
        opened.dataset.opening = "1";
        opened.style.height = "0px";
        opened.style.overflow = "hidden";
      } else open(opened);
    }
    const closed = was && was !== now ? boxes.get(keyOf(period, was)) : null;
    const after = closed && hero.querySelector(`.sv-group[data-id="${CSS.escape(was)}"]`);
    if (!closed || !after) return;
    closed.dataset.leaving = "1";
    closed.inert = true;
    closed.setAttribute("aria-hidden", "true");
    after.after(closed);
    const from = closed.getBoundingClientRect().height;
    const frames = calm() ? [{ opacity: 1 }, { opacity: 0 }] : [{ height: from + "px", opacity: 1, overflow: "hidden" }, { height: "0px", opacity: 0, overflow: "hidden" }];
    const a = closed.animate(frames, { duration: CLOSE, easing: EASE, fill: "forwards" });
    a.onfinish = () => {
      if (!closed.dataset.leaving) return;
      a.cancel();
      closed.remove();
    };
  }

  window.savedProof = { box, moved };
})();
