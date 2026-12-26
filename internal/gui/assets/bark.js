// Settings › Usage's Bark rows (EV_John_Liu on X): the server and device key
// every alert also goes to, a Telegram bot and a Discord webhook beside it
// (gandli on X), a Pushover app (VersunPan on X), a DingTalk robot and a
// ServerChan SendKey (yingxianyu on X), an ntfy topic (KFCMacdonald_s on X),
// and a daily summary to each; under Advanced, the Bot API server Telegram's
// go to where api.telegram.org is blocked (Hexguu on X), and an ntfy server of
// one's own with its access token. app.js imports this when
// renderSettings draws them (renderBark), so it weighs nothing on the core.
// The page never has a key, token, topic or webhook back: each is written
// here, and settings tell only that one is set.

let barkDraft = { server: "", key: "" };
let chatDraft = { telegramToken: "", telegramChat: "", discordWebhook: "", pushoverUser: "", pushoverToken: "", dingtalkWebhook: "", dingtalkSecret: "", serverChanKey: "", ntfyTopic: "", ntfyServer: "", ntfyToken: "" };
let tgApiDraft = null;

const barkSaved = (ns) => { prefs = ns; if (state) state.settings = ns; renderSettings(); status(t("Saved"), "ok", 1500); };

// a field of a chat channel's draft, kept across a repaint; hint is what it
// shows while empty, where that isn't its name
function chatField(k, label, type, hint = label) {
  const i = input(chatDraft[k], hint, type);
  i.className = "words chat-" + k;
  i.setAttribute("aria-label", label);
  i.oninput = () => { chatDraft[k] = i.value; };
  return i;
}

// one chat channel's row: its fields and Save while it isn't set; once it
// is, what can be shown of it, Test and Remove. Save asks for each field
// but those keys in optional names.
function chatPaint(to, sent, set, shown, specs, optional = [], hidden = true) {
  const box = $("#" + to + "Box");
  const keys = specs.map(([key]) => key);
  const save = (body, done) => writingPrefs(api("settings/alert-channels", body))
    .then((ns) => { if (done) for (const k of keys) chatDraft[k] = ""; barkSaved(ns); })
    .catch((e) => statusTErr(e));
  if (set) {
    box.replaceChildren();
    const test = sent && el("button", "text bark-test", t("Test"));
    if (test) test.onclick = () => {
      test.disabled = true;
      api("alert-channels/test", { to }).then(() => status(sent, "ok", 1500), statusTErr).finally(() => { test.disabled = false; });
    };
    const x = el("button", "text bark-remove", t("Remove"));
    x.onclick = () => save(Object.fromEntries(keys.map((k) => [k, ""])));
    if (shown) box.append(el("code", "bark-server", shown));
    if (hidden) box.append(el("code", "bark-key", "••••••••"));
    if (test) box.append(test);
    box.append(x);
    return;
  }
  // A settings refresh can land while the user is typing or pressing Enter.
  const previous = box.querySelector(".bark-save");
  if (previous) {
    for (const [key, label, , hint = label] of specs) {
      const field = box.querySelector(".chat-" + key);
      field.placeholder = hint;
      field.setAttribute("aria-label", label);
    }
    previous.textContent = t("Save");
    return;
  }
  const fields = specs.map((spec) => chatField(...spec));
  const go = el("button", "text bark-save", t("Save"));
  go.onclick = () => {
    const empty = fields.find((i, n) => !i.value.trim() && !optional.includes(keys[n]));
    if (empty) return empty.focus();
    save(Object.fromEntries(keys.map((k, n) => [k, fields[n].value.trim()])), true);
  };
  for (const i of fields) i.addEventListener("keydown", (e) => { if (e.key === "Enter") go.onclick(); });
  box.replaceChildren(...fields, go);
}

window.barkPaint = function (s) {
  const box = $("#barkBox");
  const set = !!s.barkKeySet;
  const save = (body, done) => writingPrefs(api("settings/bark", body))
    .then((ns) => { if (done) barkDraft = { server: "", key: "" }; barkSaved(ns); })
    .catch((e) => statusTErr(e));
  if (set) {
    box.replaceChildren();
    const server = el("code", "bark-server", (s.barkServer || "https://api.day.app").replace(/^https?:\/\//, ""));
    server.title = s.barkServer || "https://api.day.app";
    const test = el("button", "text bark-test", t("Test"));
    test.onclick = () => {
      test.disabled = true;
      api("bark/test", {}).then(() => status(t("Sent to Bark"), "ok", 1500), statusTErr).finally(() => { test.disabled = false; });
    };
    const x = el("button", "text bark-remove", t("Remove"));
    x.onclick = () => save({ key: "" });
    box.append(server, el("code", "bark-key", "••••••••"), test, x);
  } else if (box.querySelector(".bark-key-input")) {
    // a repaint while the key is typed keeps the fields, as chatPaint does
    box.querySelector(".bark-server-input").setAttribute("aria-label", t("Server"));
    const key = box.querySelector(".bark-key-input");
    key.placeholder = t("Device key");
    key.setAttribute("aria-label", t("Device key"));
    box.querySelector(".bark-save").textContent = t("Save");
  } else {
    const srv = input(barkDraft.server, "https://api.day.app", "url");
    srv.className = "words bark-server-input";
    srv.setAttribute("aria-label", t("Server"));
    srv.oninput = () => { barkDraft.server = srv.value; };
    const key = input(barkDraft.key, t("Device key"), "password");
    key.className = "words bark-key-input";
    key.setAttribute("aria-label", t("Device key"));
    key.oninput = () => { barkDraft.key = key.value; };
    const go = el("button", "text bark-save", t("Save"));
    go.onclick = () => {
      if (!key.value.trim()) return key.focus();
      save({ server: srv.value.trim(), key: key.value.trim() }, true);
    };
    for (const i of [srv, key]) i.addEventListener("keydown", (e) => { if (e.key === "Enter") go.onclick(); });
    box.replaceChildren(srv, key, go);
  }
  chatPaint("telegram", t("Sent to Telegram"), !!s.telegramSet, s.telegramChat || "", [
    ["telegramToken", t("Bot token"), "password"],
    ["telegramChat", t("Chat ID"), "text"],
  ]);
  chatPaint("discord", t("Sent to Discord"), !!s.discordSet, "", [
    ["discordWebhook", t("Webhook URL"), "password"],
  ]);
  chatPaint("pushover", t("Sent to Pushover"), !!s.pushoverSet, "", [
    ["pushoverUser", t("User key"), "password"],
    ["pushoverToken", t("API token"), "password"],
  ]);
  chatPaint("dingtalk", t("Sent to DingTalk"), !!s.dingtalkSet, "", [
    ["dingtalkWebhook", t("Webhook URL"), "password"],
    ["dingtalkSecret", t("Secret (optional)"), "password"],
  ], ["dingtalkSecret"]);
  chatPaint("serverchan", t("Sent to ServerChan"), !!s.serverChanSet, "", [
    ["serverChanKey", "SendKey", "password"],
  ]);
  // the topic is shown as it is typed: ntfy takes any name, so a slip in one
  // is sent where nobody reads
  const ntfyAt = (s.ntfyServer || "https://ntfy.sh").replace(/^https?:\/\//, "");
  chatPaint("ntfy", t("Sent to ntfy"), !!s.ntfySet, ntfyAt, [
    ["ntfyTopic", t("Topic"), "text"],
  ]);
  tgApiPaint(s);
  // the server and its token are saved and removed as one, so a token is
  // never left to go to another server
  const ntfyOwn = !!s.ntfyServer || !!s.ntfyTokenSet;
  if (ntfyOwn) $("#usageMore").open = true;
  chatPaint("ntfyServer", "", ntfyOwn, ntfyAt, [
    ["ntfyServer", t("ntfy server"), "url", "https://ntfy.sh"],
    ["ntfyToken", t("Access token (optional)"), "password"],
  ], ["ntfyServer", "ntfyToken"], !!s.ntfyTokenSet);
  // the daily summary, with its time of day, once there is somewhere for it
  // to go; taking the last one away turns it off
  const any = set || !!s.telegramSet || !!s.discordSet || !!s.pushoverSet || !!s.dingtalkSet || !!s.serverChanSet || !!s.ntfySet;
  $("#barkDailyRow").hidden = !any;
  const daily = $("#barkDailySegs");
  daily.replaceChildren();
  if (!any) return;
  const at = s.barkDaily || "";
  // sent with the browser's zone, the one it is typed in (plugins#1346)
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  if (at) {
    const i = input(at, "21:00", "time");
    i.className = "at";
    i.setAttribute("aria-label", t("Time of day"));
    blurOnEnter(i);
    i.onchange = () => { if (i.value && i.value !== at) save({ daily: i.value, zone }); };
    daily.append(i);
  }
  daily.append(segs([["off", t("Off")], ["on", t("On")]], at ? "on" : "off", (v) => save({ daily: v === "on" ? "21:00" : "", zone })));
};

// Advanced's Telegram Bot API server: "" is Telegram's own, and a saved one
// opens the fold, so it is seen
function tgApiPaint(s) {
  const box = $("#telegramApiBox");
  const saved = s.telegramAPI || "";
  if (saved) $("#usageMore").open = true;
  // Keep the active input and the button receiving a mouse press through
  // a repaint caused by another alert setting being saved.
  const field = box.querySelector(".tg-api-input");
  if (field) {
    const value = tgApiDraft ?? saved;
    if (field.value !== value) field.value = value;
    field.setAttribute("aria-label", t("Telegram API server"));
    const go = box.querySelector(".bark-save"), label = t("Save");
    if (go.textContent !== label) go.textContent = label;
    return;
  }
  const i = input(tgApiDraft ?? saved, "https://api.telegram.org", "url");
  i.className = "words tg-api-input";
  i.setAttribute("aria-label", t("Telegram API server"));
  i.oninput = () => { tgApiDraft = i.value; };
  const go = el("button", "text bark-save", t("Save"));
  // A settings repaint may scroll the button away from a stationary pointer.
  // Keep the press on it unless the user moves out of the button.
  let pressed;
  go.onpointerdown = (e) => {
    if (e.button !== 0) return;
    pressed = go.getBoundingClientRect();
    go.setPointerCapture(e.pointerId);
  };
  go.onpointercancel = () => { pressed = null; };
  const save = () => writingPrefs(api("settings/alert-channels", { telegramAPI: i.value.trim() }))
    .then((ns) => { tgApiDraft = null; barkSaved(ns); })
    .catch((e) => statusTErr(e));
  go.onclick = (e) => {
    const start = pressed;
    pressed = null;
    if (start && e.detail && !go.contains(document.elementFromPoint(e.clientX, e.clientY)) &&
        (e.clientX < start.left || e.clientX >= start.right || e.clientY < start.top || e.clientY >= start.bottom)) return;
    save();
  };
  i.addEventListener("keydown", (e) => { if (e.key === "Enter") save(); });
  box.replaceChildren(i, go);
}
