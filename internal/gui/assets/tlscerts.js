// A provider editor's certificate rows under Advanced, for an https://
// address: Client certificate (#5596, mTLS), and Server certificate
// (Zhangzhangi on X), the pin it trusts, shown as off, or the certificate
// the server shows, to trust after checking its fingerprint. app.js
// imports this when it draws the editor, so it weighs nothing on the core.
// colonHex is a SHA-256 pin as fingerprints are read: AB:CD:…
const colonHex = (h) => (String(h).toUpperCase().match(/../g) || []).join(":");
function drawPin(pin, draft, peek, seen) {
  const again = (s) => drawPin(pin, draft, peek, s);
  pin.replaceChildren();
  if (draft.serverPin) {
    const off = el("div", "pin-off", t("Certificate not verified: only this one is accepted"));
    const fp = el("code", "pin-fp", colonHex(draft.serverPin));
    const drop = el("button", "text action pin-drop", t("Verify it again"));
    drop.onclick = (e) => { e.preventDefault(); draft.serverPin = ""; again(); };
    pin.append(off, fp, drop);
    return;
  }
  if (!seen) {
    const go = el("button", "text action pin-peek", t("Trust its certificate…"));
    go.onclick = async (e) => {
      e.preventDefault();
      go.classList.add("busy");
      go.disabled = true;
      try { again(await peek()); } catch (err) {
        again();
        pin.append(el("div", "hint err", err.message));
      } finally { go.classList.remove("busy"); }
    };
    pin.append(go);
    return;
  }
  const card = el("div", "pin-seen");
  card.append(el("code", "pin-fp", colonHex(seen.sha256)));
  const until = new Date(seen.notAfter).toLocaleDateString(intlLang(), { year: "numeric", month: "short", day: "numeric" });
  card.append(el("div", "hint", t("{subject}, issued by {issuer}, until {date}", { subject: seen.subject || "—", issuer: seen.issuer || "—", date: until })));
  if (seen.checks) card.append(el("div", "hint", t("This computer already trusts it: nothing to pin.")));
  else card.append(el("div", "hint err", seen.why));
  const acts = el("div", "pin-acts");
  if (!seen.checks) {
    const yes = el("button", "text action pin-trust", t("Trust this certificate"));
    yes.onclick = (e) => { e.preventDefault(); draft.serverPin = seen.sha256; again(); };
    acts.append(yes);
  }
  const no = el("button", "text action pin-cancel", t("Cancel"));
  no.onclick = (e) => { e.preventDefault(); again(); };
  acts.append(no);
  card.append(acts);
  pin.append(card);
}

// tlsCertRows draws the rows where app.js left at. Server certificate is
// for an https:// address at a host the user chose (provider.PinHosts):
// every one of theirs and Remote magpie's, and a preset's pointed at their
// own server, never the vendor's own hosts; save has the Save body carry
// the pin. The client certificate's fields are saved by app.js itself.
window.tlsTyped = (draft, body) => {
  for (const k of ["clientCert", "clientKey", "serverCA", "serverPin"]) if (draft[k] != null) body[k] = draft[k].trim();
  if (draft.resolve) body.resolve = draft.resolve;
  if (draft.addresses) body.addresses = draft.addresses;
  if (draft.mediaURL != null) body.mediaURL = draft.mediaURL;
};

window.tlsCertRows = function ({ p, pr, draft, at, certTakes, http1Takes, onHTTPS, addresses, asTyped, show, save }) {
  if (!at.isConnected) return;
  const rows = [], saves = [];
  const keep = (f) => saves.push(f);
  save((body, own) => { if (!own) for (const f of saves) f(body); if (draft.resolve) body.resolve = draft.resolve; if (draft.addresses) body.addresses = draft.addresses; });
  // The HTTP-version choice is independent of certificate verification.
  if (http1Takes()) {
    const [tickRow, box] = tick(t("HTTP/1.1 only"), !!draft.http1);
    box.onchange = () => { draft.http1 = box.checked; };
    const row = field(t("HTTP version"), tickRow);
    rows.push(row);
    show(shownWhile(row, onHTTPS));
  }
  // a Remote magpie's other addresses (evjohnicu on X), or a provider of
  // the user's own's backup base URLs (acezan on Discord), first
  const remote = (p?.preset || pr?.id) === "remote-magpie";
  if (p ? !!p.takesAddresses : remote || !pr) rows.push(addressesRow(p, draft, remote));
  const takes = certTakes() || (p ? !!p.takesServerPin || (!!p.preset && !p.account) : !!pr) && (p?.preset || pr?.id) !== "google-vertex";
  if (takes) rows.push(pinRow({ p, pr, draft, certTakes, addresses, asTyped, show, save: keep }));
  if (certTakes()) {
    const box = el("div", "client-cert");
    for (const [k, label, hold] of [["clientCert", t("Certificate"), "client.pem"], ["clientKey", t("Key"), "client-key.pem"], ["serverCA", t("Server CA"), "ca.pem"]]) {
      const i = input(draft[k] || "", "~/magpie-laptop/" + hold);
      i.className = "words cert-" + k;
      i.setAttribute("aria-label", label);
      i.oninput = () => { draft[k] = i.value; };
      box.append(i);
    }
    const crow = field(t("Client certificate"), box, t("PEM files, for a server that asks for one (mTLS)"));
    rows.push(crow);
    show(shownWhile(crow, onHTTPS));
  }
  // connect addresses (quantum_lsfc on X), for a provider of the user's own
  if (p ? !!p.takesResolve : !pr) rows.push(resolveRow(draft));
  at.replaceWith(...rows.flat());
};

// resolveText and resolveOf turn a provider's connect addresses into the
// lines the box shows and back: host = place, place. A line without a
// place keeps its host with none, so Save says what it lacks.
const resolveText = (m) => Object.entries(m || {}).map(([h, ps]) => `${h} = ${ps.join(", ")}`).join("\n");
const resolveOf = (text) => {
  const out = {};
  for (const line of text.split("\n")) {
    if (!line.trim()) continue;
    const i = line.indexOf("=");
    const host = (i < 0 ? line : line.slice(0, i)).trim();
    out[host] = i < 0 ? [] : line.slice(i + 1).split(/[,\s]+/).filter(Boolean);
  }
  return out;
};
function resolveRow(draft) {
  const box = el("textarea", "words resolve-rules");
  box.rows = 2;
  box.spellcheck = false;
  box.value = resolveText(draft.resolve);
  box.placeholder = "api.example.com = dns:gateway.corp, 10.0.0.1";
  box.onkeydown = (e) => e.stopPropagation();
  box.oninput = () => { draft.resolve = resolveOf(box.value); };
  return field(t("Connect to"), box, t("Where a host's connection goes, as curl --resolve: the name in the URL stays for TLS and Host. Tried in order; if none connects, it connects as usual. Not used through a proxy."));
}

// addressesRow: the same magpie reached other ways (Tailscale, EasyTier…),
// or a provider of the user's own's backup base URLs, one per line; a
// request goes to the one that last answered, and on to the next when it
// takes no connection (provider.Addresses).
function addressesRow(p, draft, remote) {
  draft.addresses ??= [...(p?.addresses || [])];
  const box = el("textarea", "words other-addresses");
  box.rows = 2;
  box.spellcheck = false;
  box.value = draft.addresses.join("\n");
  box.placeholder = remote ? "http://100.101.2.3:3425" : "https://backup.example.com/v1";
  box.onkeydown = (e) => e.stopPropagation();
  box.oninput = () => { draft.addresses = box.value.split(/[\s,]+/).filter(Boolean); };
  return field(t("Other addresses"), box, remote
    ? t("The same magpie reached another way, such as Tailscale or EasyTier, one per line. When an address takes no connection, the next is tried.")
    : t("Backup base URLs, one per line. When an address takes no connection, the next is tried; an error the server answers is not sent elsewhere."));
}

function pinRow({ p, pr, draft, certTakes, addresses, asTyped, show, save }) {
  const host = (u) => { try { return new URL(String(u).trim()).hostname.toLowerCase(); } catch { return ""; } };
  const own = new Set([pr?.chat, pr?.responses, pr?.anthropic, pr?.decide, ...(pr?.regions || []).flatMap((r) => [r.chat, r.responses, r.anthropic])].filter(Boolean).map(host));
  // the addresses provider.PinHosts has: each one it is asked at, so a pin
  // for its Decisions, images or backup address alone is shown and kept
  const addrs = () => {
    const us = addresses().filter((u) => /^\s*https:\/\//i.test(u));
    return certTakes() ? us : us.filter((u) => host(u) && !own.has(host(u)));
  };
  const pin = el("div", "server-pin");
  drawPin(pin, draft, () => api("provider/peekcert", { ...asTyped(), decisions: draft.decisions, id: p?.id || "", preset: draft.preset || "" }));
  const row = field(t("Server certificate"), pin, t("For your own server with a self-signed certificate. Check the fingerprint against the server's before you trust it; a certificate renewed later has to be trusted again."));
  show(shownWhile(row, () => addrs().length || draft.serverPin));
  save((body) => { if (addrs().length || draft.serverPin) body.serverPin = addrs().length ? (draft.serverPin || "").trim() : ""; });
  return row;
}
