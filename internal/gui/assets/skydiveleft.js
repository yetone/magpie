// skydiveLeft: the line of a ChatGPT account's Skydive allowance, apart from
// its Codex windows (#11412): under them on its Usage card and in its row in
// the Providers editor, while Skydive is on. page.js imports this when the
// first such line is drawn (skydiveLine). A line in sight asks once for each
// reading of the account's Codex allowance (at): magpie asks ChatGPT no more
// often than it asks for that one, and says nothing it wasn't told.
(() => {
  const known = new Map(); // account → what is known of it, null for nothing to show here
  const after = new Map(); // account → the Codex reading it was last asked after
  const want = new Set(); // accounts to ask for
  let asking = false;

  // a window's length in the reader's words, whatever number of days it is
  const length = (w) => {
    const days = /^(\d+) days$/.exec(w.name);
    return days ? t("{n} days", { n: days[1] }) : winName(w);
  };

  function fill(line) {
    const u = known.get(line.dataset.skydive), brief = line.classList.contains("brief");
    if (u === null) return line.replaceChildren();
    const windows = (u?.windows || []).map((w) => {
      const s = el("span", "sky-w"), at = w.resetsAt && new Date(w.resetsAt), trial = w.trial && t("trial");
      s.append(el("span", "", length(w)), el("b", "", w.used == null ? t("Unknown") : quotaText({ used: w.used })));
      if (at && !brief) s.append(el("span", "", resetInText(at)));
      if (trial && !brief) s.append(el("span", "", trial));
      s.title = tipLines(at && resetTip(at), trial);
      return s;
    });
    line.replaceChildren(el("span", "", t("Skydive")), ...(!u || windows.length ? windows : [el("b", "", t("Unknown"))]));
  }

  async function ask() {
    if (asking) return;
    asking = true;
    for (let n = 0; want.size; n++) {
      const users = [...want], q = users.map((u) => "user=" + encodeURIComponent(u)).join("&");
      let more = false, left;
      want.clear();
      try {
        left = await api("usage/skydive?" + q + (usageOff() ? "&kept=1" : ""), undefined, (h) => { more = n < 20 && h.get("X-Magpie-Reading") === "1"; return true; });
      } catch {}
      for (const u of users) {
        const of = Array.isArray(left) ? left.find((x) => x.user.toLowerCase() === u) || null : known.has(u) ? known.get(u) : {};
        // one being read for the first time isn't unknown yet
        if (!more || !of?.unknown || known.has(u)) known.set(u, of);
        if (more) want.add(u);
      }
      document.querySelectorAll("[data-skydive]").forEach(fill);
      if (more) await new Promise((r) => setTimeout(r, 1500));
      else n = 0;
    }
    asking = false;
  }

  const seen = new IntersectionObserver((all) => {
    for (const { isIntersecting, target } of all) {
      if (!isIntersecting) continue;
      seen.unobserve(target);
      const user = target.dataset.skydive;
      if (after.has(user) && after.get(user) === target.dataset.at) continue;
      after.set(user, target.dataset.at);
      want.add(user);
    }
    if (want.size) ask();
  });

  window.skydiveLeft = (user, at, brief) => {
    const line = el("div", "quota-sky" + (brief ? " brief" : ""));
    line.dataset.skydive = user.toLowerCase();
    line.dataset.at = at || "";
    fill(line);
    seen.observe(line);
    return line;
  };
})();
