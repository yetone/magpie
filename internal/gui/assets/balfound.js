// A relay added by hand with no Balance URL has its balance found by
// magpie where relays tell a key it (provider/balance_probe.go). Under the
// Balance URL the editor says where, with Use to copy it into the fields,
// so an amount read at the wrong query can be put right. app.js imports
// this when the editor draws a relay's balance with no Balance URL, and
// for a custom provider's Account balance warning (balanceFix).
let balFoundAt = null;
// the User ID typed for a new-api relay, as New-Api-User's row of the
// headers (app.js's nauRow and digitRow): its only writer
function setNewAPIUser(rows, id) {
  for (let i = rows.length; i--;) if (digitRow(rows[i])) rows.splice(i, 1);
  let row = rows.find(nauRow);
  if (!row && !id) return;
  if (!row) row = rows.find((r) => !(r[0] || "").trim() && !(r[1] || "").trim()) || (rows.push(["", "", false]), rows.at(-1));
  row[0] = row[0] || "New-Api-User";
  row[1] = id;
}
window.balFound = function (box, p, draft, bal, pathOf) {
  const line = el("div", "bal-found");
  line.hidden = true;
  balFoundAt = { line, draft, bal, pathOf, p };
  box.append(line);
  // the look for it can be turned off, for a relay that has no balance
  let row = null;
  if (p.balanceProbe) {
    const [rk, cb] = tick(t("Auto-detect"), !draft.noBalanceProbe);
    row = rk;
    cb.onchange = () => { draft.noBalanceProbe = !cb.checked; if (!cb.checked) line.hidden = true; };
    box.append(row);
  }
  bal.addEventListener("input", () => {
    const typed = !!bal.value.trim();
    line.hidden = !line.dataset.show || typed;
    if (row) row.hidden = typed;
  });
  window.balFoundShow({ found: p.balanceFound, foundField: p.balanceFoundField, undetected: p.balanceUndetected });
};
// what the editor's Check balance found (app.js), drawn again
window.balFoundShow = function (r) {
  const s = balFoundAt;
  if (!s || !s.line.isConnected) return;
  const { line, draft, bal, pathOf } = s;
  line.replaceChildren();
  const miss = !r.found && !!r.undetected && !draft.noBalanceProbe;
  line.dataset.url = r.found || "";
  line.dataset.show = r.found || miss ? "1" : "";
  line.hidden = !line.dataset.show || !!(draft.balanceURL || "").trim();
  if (miss) {
    const none = el("span", "", t("Not detected"));
    none.title = t("magpie asked this relay where relays tell a key its balance, and found none. Put in a Balance URL of your own, or detect again");
    const again = el("button", "text action", t("Detect again"));
    again.type = "button";
    again.onclick = () => document.querySelector(".editor .bal-check")?.click();
    line.append(none, again);
    return;
  }
  if (!r.found) return;
  const txt = el("span", "", t("Found by magpie: {url}", { url: r.found + (r.foundField ? " " + r.foundField : "") }));
  txt.title = t("magpie asked this relay where relays tell a key its balance, and reads it here. If the amount is wrong, put in your own Balance URL and field; magpie looks again each day");
  const use = el("button", "text action", t("Use"));
  use.type = "button";
  use.title = t("Put this query in the Balance URL and Balance field, to change it");
  use.onclick = () => {
    draft.balanceURL = bal.value = r.found;
    draft.balancePath = r.foundField || "";
    const f = pathOf();
    if (f) { f.value = draft.balancePath; f.placeholder = balanceFieldOf(r.found); }
    line.hidden = true;
    bal.focus();
  };
  line.append(txt, use);
};

// An account token needs a Balance URL; /api/usage/token and sub2api's
// /v1/usage take API keys only. Other URLs are left alone. It fills the
// box app.js draws under a custom provider's Account balance.
window.balanceFix = function (p, box) {
  const origin = (u) => { try { const x = new URL(u); return /^https?:$/.test(x.protocol) ? x.origin : ""; } catch { return ""; } };
  box.refresh = () => {
    // this file comes in after the editor is drawn: closed by then, the
    // editor's draft is gone and its box is nobody's
    if (!draft || !box.isConnected) return;
    box.replaceChildren();
    box.className = "bal-fix";
    const tok = !!draft.balanceToken || (!!p?.balanceToken?.set && !draft.clearBalanceToken);
    if (!tok) return;
    const u = (draft.balanceURL || "").trim();
    let path = "";
    try { path = new URL(u).pathname.replace(/\/+$/, ""); } catch {}
    let why = "";
    if (path === "/api/usage/token") why = t("…/api/usage/token takes the API key, not this token: for the account's balance, new-api uses /api/user/self; sub2api uses /api/v1/user/profile.");
    else if (path === "/v1/usage") why = t("…/v1/usage takes the API key, not this token: for the account's balance, a sub2api panel uses /api/v1/user/profile.");
    else if (!u) why = t("The token needs a Balance URL: a new-api relay uses /api/user/self; a sub2api panel uses /api/v1/user/profile to read the account's balance.");
    if (why) {
      box.classList.add("warn");
      box.append(el("span", "", why));
      const site = origin(u) || origin(draft.chat || draft.anthropic || draft.responses || "");
      if (!site) return;
      // sub2api's /v1/usage has one account query beside it: its panel's
      for (const to of (path === "/v1/usage" ? ["/api/v1/user/profile"] : ["/api/user/self", "/api/v1/user/profile"]).map((q) => site + q)) {
        const use = el("button", "text action", t("Use {url}", { url: to }));
        use.onclick = () => {
          draft.balanceURL = to;
          // An unrelated expression belongs to the user, so changing the
          // endpoint must not overwrite it.
          if (!(draft.balancePath || "").trim() || /total_(available|granted|used)|unlimited_quota|^\s*\$?remaining\s*$/.test(draft.balancePath)) draft.balancePath = balanceFieldOf(to);
          const ed = box.closest(".editor");
          const bal = ed?.querySelector(".bal-url");
          const field = ed?.querySelector(".bal-path");
          if (bal) bal.value = draft.balanceURL;
          if (field) { field.value = draft.balancePath; field.placeholder = balanceFieldOf(draft.balanceURL); }
          // the Balance URL's own fold, not the first one in the editor
          if (bal) shown(bal);
          box.refresh();
        };
        box.append(use);
      }
      return;
    }
    // new-api wants the user's id in New-Api-User (zxc56823)
    if (path === "/api/user/self") {
      draft.headers = draft.headers || [];
      const have = newAPIUserOf(draft.headers);
      const row = el("label", "bal-uid");
      const uid = input(have, t("in the site's personal settings"));
      uid.inputMode = "numeric";
      const bad = () => uid.classList.toggle("bad", !!uid.value.trim() && !/^\d+$/.test(uid.value.trim()));
      bad();
      uid.oninput = () => {
        setNewAPIUser(draft.headers, uid.value.trim());
        bad();
        box.closest(".editor")?.querySelector(".headers")?.render?.();
      };
      row.append(el("span", "bal-uid-name", t("User ID")), uid);
      box.append(row);
      if (!have) box.append(el("span", "bal-uid-why", t("A new-api relay also asks for your user ID with the token. It is in the site's personal settings.")));
    }
  };
  box.refresh();
};
