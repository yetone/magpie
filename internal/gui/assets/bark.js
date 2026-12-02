// Settings › Usage's Bark rows (EV_John_Liu on X): the server and device key
// every alert also goes to, a Telegram bot and a Discord webhook beside it
// (gandli on X), a Pushover app (VersunPan on X), a DingTalk robot and a
// ServerChan SendKey (yingxianyu on X), and a daily summary to each; under
// Advanced, the Bot API server Telegram's go to where api.telegram.org is
// blocked (Hexguu on X). app.js imports this when
// renderSettings draws them (renderBark), so it weighs nothing on the core.
// The page never has a key, token or webhook back: each is written here,
// and settings tell only that one is set.

let barkDraft = { server: "", key: "" };
let chatDraft = { telegramToken: "", telegramChat: "", discordWebhook: "", pushoverUser: "", pushoverToken: "", dingtalkWebhook: "", dingtalkSecret: "", serverChanKey: "" };
let tgApiDraft = null;

const barkSaved = (ns) => { prefs = ns; if (state) state.settings = ns; renderSettings(); status(t("Saved"), "ok", 1500); };

// a field of a chat channel's draft, kept across a repaint
function chatField(k, placeholder, type, label) {
  const i = input(chatDraft[k], placeholder, type);
  i.className = "words chat-" + k;
  i.setAttribute("aria-label", label);
  i.oninput = () => { chatDraft[k] = i.value; };
  return i;
}

// one chat channel's row: its fields and Save while it isn't set; once it
// is, what can be shown of it, Test and Remove. Save asks for each field
// but those keys in optional names.
function chatPaint(to, sent, set, shown, fields, keys, optional = []) {
  const box = $("#" + to + "Box");
  box.replaceChildren();
  const save = (body, done) => writingPrefs(api("settings/alert-channels", body))
    .then((ns) => { if (done) for (const k of keys) chatDraft[k] = ""; barkSaved(ns); })
    .catch((e) => statusTErr(e));
  if (set) {
    const test = el("button", "text bark-test", t("Test"));
    test.onclick = () => {
      test.disabled = true;
      api("alert-channels/test", { to }).then(() => status(sent, "ok", 1500), statusTErr).finally(() => { test.disabled = false; });
    };
    const x = el("button", "text bark-remove", t("Remove"));
    x.onclick = () => save(Object.fromEntries(keys.map((k) => [k, ""])));
    if (shown) box.append(el("code", "bark-server", shown));
    box.append(el("code", "bark-key", "••••••••"), test, x);
    return;
  }
  const go = el("button", "text bark-save", t("Save"));
  go.onclick = () => {
    const empty = fields.find((i, n) => !i.value.trim() && !optional.includes(keys[n]));
    if (empty) return empty.focus();
    save(Object.fromEntries(keys.map((k, n) => [k, fields[n].value.trim()])), true);
  };
  for (const i of fields) i.addEventListener("keydown", (e) => { if (e.key === "Enter") go.onclick(); });
  box.append(...fields, go);
}

window.barkPaint = function (s) {
  const box = $("#barkBox");
  const set = !!s.barkKeySet;
  const save = (body, done) => writingPrefs(api("settings/bark", body))
    .then((ns) => { if (done) barkDraft = { server: "", key: "" }; barkSaved(ns); })
    .catch((e) => statusTErr(e));
  box.replaceChildren();
  if (set) {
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
    box.append(srv, key, go);
  }
  chatPaint("telegram", t("Sent to Telegram"), !!s.telegramSet, s.telegramChat || "", [
    chatField("telegramToken", t("Bot token"), "password", t("Bot token")),
    chatField("telegramChat", t("Chat ID"), "text", t("Chat ID")),
  ], ["telegramToken", "telegramChat"]);
  chatPaint("discord", t("Sent to Discord"), !!s.discordSet, "", [
    chatField("discordWebhook", t("Webhook URL"), "password", t("Webhook URL")),
  ], ["discordWebhook"]);
  chatPaint("pushover", t("Sent to Pushover"), !!s.pushoverSet, "", [
    chatField("pushoverUser", t("User key"), "password", t("User key")),
    chatField("pushoverToken", t("API token"), "password", t("API token")),
  ], ["pushoverUser", "pushoverToken"]);
  chatPaint("dingtalk", t("Sent to DingTalk"), !!s.dingtalkSet, "", [
    chatField("dingtalkWebhook", t("Webhook URL"), "password", t("Webhook URL")),
    chatField("dingtalkSecret", t("Secret (optional)"), "password", t("Secret (optional)")),
  ], ["dingtalkWebhook", "dingtalkSecret"], ["dingtalkSecret"]);
  chatPaint("serverchan", t("Sent to ServerChan"), !!s.serverChanSet, "", [
    chatField("serverChanKey", "SendKey", "password", "SendKey"),
  ], ["serverChanKey"]);
  tgApiPaint(s);
  // the daily summary, with its time of day, once there is somewhere for it
  // to go; taking the last one away turns it off
  const any = set || !!s.telegramSet || !!s.discordSet || !!s.pushoverSet || !!s.dingtalkSet || !!s.serverChanSet;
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
  if (saved) $("#alertMore").open = true;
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
