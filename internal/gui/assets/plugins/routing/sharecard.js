// Share on the Routing groups page's savings card hands on a picture of
// it, not a sentence (the owner, 12-05: 应该分享的是个图片吧？是一个完美
// 的截图): a card drawn on a canvas in the window's own colours, light or
// dark, with the bird, what routing saved and how much less, the period,
// its days drawn (spent against each group's priciest member, the room
// between them soft green), the groups that saved most, and usemagpie.ai.
// Share copies it at once and opens a sheet with the picture, Copy image
// and Save image. The window's webview can't put a picture on the
// clipboard, so magpie does (POST /api/image, pageimage.go); in magpie web
// the browser does it itself (pageshare.js). Run after app.js, whose
// helpers (el, t, api, status, openModal, cancelAsk, web) it uses;
// saved.js calls savedShare from Share.
(() => {
  const W = 1200, H = 630, SCALE = 2;
  // the card's frame, and the content's edges inside it
  const FRAME = 24, L = 72, R = W - 72;
  // in Settings' currency, as the card says it (saved.js)
  const money = (v) => savedMoney(v);
  const savedOf = (s) => (s ? s.alone - s.cost : 0);
  const pctOf = (s) => (s.alone > 0 ? Math.round((savedOf(s) / s.alone) * 100) : 0);
  const dayWord = (day) => {
    const [y, m, d] = day.split("-").map(Number);
    return new Date(y, m - 1, d).toLocaleDateString(intlLang(), { month: "short", day: "numeric" });
  };
  // the window's tokens as it shows them now, light or dark
  function colours() {
    const c = getComputedStyle(document.body), v = (k, or) => c.getPropertyValue(k).trim() || or;
    return {
      bg: v("--bg", "#f4f4f6"), card: v("--card", "#ffffff"), line: v("--line", "#e3e3e8"), line2: v("--line-2", "#ececf0"),
      fg: v("--fg", "#1c1c21"), fg2: v("--fg-2", "#4b4b53"), muted: v("--muted", "#68686f"), faint: v("--faint", "#6e6e76"),
      green: v("--green", "#189a58"), greenSoft: v("--green-soft", "#e4f6ec"),
      font: c.fontFamily || "-apple-system, BlinkMacSystemFont, \"Segoe UI\", system-ui, sans-serif",
    };
  }
  // words to lines no wider than max: a CJK character is a word of its own
  function wrap(ctx, text, max) {
    const parts = text.match(/[⺀-鿿가-힯＀-￯]|[^\s⺀-鿿가-힯＀-￯]+\s*|\s+/g) || [];
    const lines = [];
    let line = "";
    for (const p of parts) {
      if (line && ctx.measureText((line + p).trimEnd()).width > max) {
        lines.push(line.trimEnd());
        line = p.trimStart();
      } else line += p;
    }
    if (line.trim()) lines.push(line.trimEnd());
    return lines;
  }
  // a text cut to max with an ellipsis
  function fit(ctx, text, max) {
    if (ctx.measureText(text).width <= max) return text;
    let s = text;
    while (s.length > 1 && ctx.measureText(s + "…").width > max) s = s.slice(0, -1);
    return s.trimEnd() + "…";
  }
  function rounded(ctx, x, y, w, h, r) {
    ctx.beginPath();
    ctx.moveTo(x + r, y);
    ctx.arcTo(x + w, y, x + w, y + h, r);
    ctx.arcTo(x + w, y + h, x, y + h, r);
    ctx.arcTo(x, y + h, x, y, r);
    ctx.arcTo(x, y, x + w, y, r);
    ctx.closePath();
  }

  // savedCard draws the card of a period's savings: a canvas of W×H at
  // SCALE, what it said in its `said` (the tests read it)
  function savedCard(s, when) {
    const c = colours();
    const canvas = document.createElement("canvas");
    canvas.width = W * SCALE;
    canvas.height = H * SCALE;
    const ctx = canvas.getContext("2d");
    ctx.scale(SCALE, SCALE);
    const said = [];
    const font = (size, weight = 400) => { ctx.font = `${weight} ${size}px ${c.font}`; };
    const text = (str, x, y, colour, align = "left") => {
      ctx.fillStyle = colour;
      ctx.textAlign = align;
      ctx.fillText(str, x, y);
      said.push(str);
    };
    ctx.textBaseline = "alphabetic";

    // the window's backdrop, the card on it
    ctx.fillStyle = c.bg;
    ctx.fillRect(0, 0, W, H);
    rounded(ctx, FRAME, FRAME, W - 2 * FRAME, H - 2 * FRAME, 28);
    ctx.fillStyle = c.card;
    ctx.fill();
    ctx.lineWidth = 1;
    ctx.strokeStyle = c.line;
    ctx.stroke();

    // the bird and magpie, the period at the right
    const d = document.getElementById("bird")?.getAttribute("d");
    if (d) {
      ctx.save();
      ctx.translate(L, 62);
      ctx.scale(36 / 44, 36 / 44);
      ctx.fillStyle = c.fg;
      ctx.fill(new Path2D(d), "evenodd");
      ctx.restore();
    }
    font(26, 600);
    text("magpie", L + (d ? 48 : 0), 90, c.fg);
    font(20);
    text(when, R, 89, c.muted, "right");

    // the left column: what was saved, large, and how much less
    const COL = 488;
    font(22, 500);
    const label = t("Smart routing"), gap = 28;
    text(label, L, 186, c.fg2);
    const labelBottom = 186 + ctx.measureText(label).actualBoundingBoxDescent;
    let size = 112;
    const sum = t("Saved {sum}", { sum: money(savedOf(s)) });
    font(size, 600);
    while (size > 28 && ctx.measureText(sum).width > COL) font((size -= 4), 600);
    if ("letterSpacing" in ctx) ctx.letterSpacing = `${-0.03 * size}px`;
    // as far under the label, and the percent as far under it, at any size
    const ink = ctx.measureText(sum), sumY = Math.round(labelBottom + gap + ink.actualBoundingBoxAscent);
    text(sum, L - 4 * (size / 112), sumY, c.fg);
    if ("letterSpacing" in ctx) ctx.letterSpacing = "0px";
    font(30, 600);
    const less = t("{pct}% less", { pct: pctOf(s) });
    const pctY = Math.round(sumY + ink.actualBoundingBoxDescent + gap + ctx.measureText(less).actualBoundingBoxAscent);
    text(less, L, pctY, c.green);
    font(21);
    const lines = wrap(ctx, t("than each group's priciest model alone: {cost} spent instead of {alone}", { cost: money(s.cost), alone: money(s.alone) }), COL);
    lines.slice(0, 4).forEach((line, i) => text(i === 3 && lines.length > 4 ? fit(ctx, line + "…", COL) : line, L, pctY + 38 + i * 31, c.muted));

    // the right column: the days, spent against the priciest members
    const CX = 640, CW = R - CX, CY = 214, CH = 150;
    const days = s.days || [];
    // its key: a line for what was spent, a dashed one for the priciest,
    // smaller till both fit the column (German's are long), cut at the last
    const spentWord = t("Spent with routing"), aloneWord = t("On each group's priciest model");
    let keySize = 17;
    font(keySize);
    while (keySize > 13 && 90 + ctx.measureText(spentWord).width + ctx.measureText(aloneWord).width > CW) font(--keySize);
    ctx.lineCap = "round";
    const key = (x, dashed, colour, word) => {
      ctx.beginPath();
      ctx.setLineDash(dashed ? [5, 5] : []);
      ctx.strokeStyle = colour;
      ctx.lineWidth = dashed ? 2 : 3;
      ctx.moveTo(x, 179);
      ctx.lineTo(x + 22, 179);
      ctx.stroke();
      word = fit(ctx, word, R - x - 32);
      text(word, x + 32, 185, c.muted);
      return x + 32 + ctx.measureText(word).width + 26;
    };
    key(key(CX, false, c.green, spentWord), true, c.faint, aloneWord);
    ctx.setLineDash([]);
    // by both lines, as the page's chart: neither leaves its place
    const n = days.length, max = Math.max(...days.map((x) => Math.max(x.alone, x.cost)), 0);
    if (n && max > 0) {
      const x = (i) => (n === 1 ? (i ? CX + CW : CX) : CX + (i / (n - 1)) * CW);
      const y = (v) => CY + CH - (v / max) * (CH - 6);
      const pts = (k) => (n === 1 ? [[x(0), y(days[0][k])], [x(1), y(days[0][k])]] : days.map((dd, i) => [x(i), y(dd[k])]));
      const alone = pts("alone"), cost = pts("cost");
      ctx.beginPath();
      alone.forEach(([a, b], i) => (i ? ctx.lineTo(a, b) : ctx.moveTo(a, b)));
      [...cost].reverse().forEach(([a, b]) => ctx.lineTo(a, b));
      ctx.closePath();
      ctx.fillStyle = c.greenSoft;
      ctx.fill();
      const stroke = (p, colour, width, dash) => {
        ctx.beginPath();
        ctx.setLineDash(dash);
        ctx.strokeStyle = colour;
        ctx.lineWidth = width;
        ctx.lineJoin = "round";
        p.forEach(([a, b], i) => (i ? ctx.lineTo(a, b) : ctx.moveTo(a, b)));
        ctx.stroke();
      };
      stroke(alone, c.faint, 2, [5, 5]);
      stroke(cost, c.green, 3, []);
      ctx.setLineDash([]);
    }
    ctx.beginPath();
    ctx.strokeStyle = c.line2;
    ctx.lineWidth = 1;
    ctx.moveTo(CX, CY + CH + 0.5);
    ctx.lineTo(R, CY + CH + 0.5);
    ctx.stroke();
    if (n > 1) {
      font(16);
      text(dayWord(days[0].day), CX, CY + CH + 26, c.muted);
      text(t("Today"), R, CY + CH + 26, c.muted, "right");
    }

    // the groups that saved most, under the days
    const groups = (s.groups || []).filter((g) => savedOf(g) >= 0.01).slice(0, 3);
    groups.forEach((g, i) => {
      const top = 412 + i * 40;
      ctx.beginPath();
      ctx.strokeStyle = c.line2;
      ctx.lineWidth = 1;
      ctx.moveTo(CX, top + 0.5);
      ctx.lineTo(R, top + 0.5);
      ctx.stroke();
      font(16, 600);
      const pct = t("{pct}% less", { pct: pctOf(g) });
      const pw = Math.max(ctx.measureText(pct).width, 76);
      text(pct, R, top + 26, c.green, "right");
      font(19, 600);
      const m = money(savedOf(g)), mw = ctx.measureText(m).width;
      text(m, R - pw - 18, top + 27, c.fg, "right");
      font(19);
      text(fit(ctx, g.name || g.id, CW - pw - mw - 40), CX, top + 27, c.fg2);
    });

    // the foot
    ctx.beginPath();
    ctx.strokeStyle = c.line2;
    ctx.moveTo(L, 546.5);
    ctx.lineTo(R, 546.5);
    ctx.stroke();
    font(19, 500);
    text("usemagpie.ai", L, 584, c.muted);
    canvas.said = said;
    return canvas;
  }
  window.savedCard = savedCard;

  const pngOf = (canvas) => new Promise((res, rej) => canvas.toBlob((b) => (b ? res(b) : rej(new Error(t("Couldn't draw the picture")))), "image/png"));
  // hand: the picture copied or saved, by magpie in the app, by the
  // browser in magpie web; what was saved, its path
  async function hand(png, save, name) {
    if (web) {
      await import("../../pageshare.js");
      return pageShare("", save, { png, name });
    }
    const bytes = new Uint8Array(await png.arrayBuffer());
    let bin = "";
    for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    return api("image", { action: save ? "save" : "copy", name, png: btoa(bin) });
  }

  // savedShare: Share's picture, copied at once, in a sheet with Copy
  // image and Save image; spec is {s, when, text}, text what the picture
  // says to a reader who can't see it
  window.savedShare = function ({ s, when, text }) {
    const canvas = savedCard(s, when);
    savedCard.said = canvas.said;
    const png = pngOf(canvas);
    const name = "magpie-saved-" + new Date().toISOString().slice(0, 10);
    const ed = el("div", "editor sv-sheet");
    const head = el("div", "ehead");
    head.append(el("b", "", t("Share what routing saved")));
    const pic = el("img", "sv-pic");
    pic.alt = text;
    pic.width = W;
    pic.height = H;
    png.then((b) => {
      pic.src = URL.createObjectURL(b);
      pic.onload = () => setTimeout(() => URL.revokeObjectURL(pic.src), 0);
    }, () => {});
    const bar = el("div", "bar");
    const save = el("button", "text sv-save", t("Save image"));
    const copyB = el("button", "text primary sv-copy", t("Copy image"));
    save.type = copyB.type = "button";
    let flash = 0;
    const copied = () => {
      status(t("Copied"), "ok");
      copyB.textContent = t("Copied");
      copyB.classList.add("done");
      clearTimeout(flash);
      flash = setTimeout(() => { copyB.textContent = t("Copy image"); copyB.classList.remove("done"); }, 1600);
    };
    const doCopy = async () => {
      copyB.disabled = true;
      try { await hand(await png, false, name); copied(); } catch (err) { statusErr(err); }
      copyB.disabled = false;
    };
    copyB.onclick = (e) => { e.stopPropagation(); doCopy(); };
    save.onclick = async (e) => {
      e.stopPropagation();
      save.disabled = true;
      try {
        const r = await hand(await png, true, name);
        if (r?.path) status(t("Saved to {path}", { path: r.path }), "ok");
      } catch (err) { statusErr(err); }
      save.disabled = false;
    };
    bar.append(save, el("span", "grow"), copyB);
    ed.append(head, pic, bar);
    confirmAsk = ed;
    openModal(ed);
    copyB.focus(NO_SCROLL);
    // copied at once; a browser that can't copy a picture here waits for
    // the reader's Save image instead of saying so as the sheet opens
    if (!web || (navigator.clipboard?.write && window.ClipboardItem)) doCopy();
  };
})();
