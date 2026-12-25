// The comments of a shared link (docs/subsystems/artifacts.md, "Comments on
// a link"): what the link's page draws for them. shares.js puts MARKUP and
// CSS into the page and sends talk as source, beside shell, so talk names
// nothing outside itself.
//
// Every word here was typed by whoever has the link, so all of it goes in
// as text and none of it as HTML, and who is the owner is the server's word
// (live.js), shown beside the name and never read from it. The shared page
// itself is in a frame of another origin: it learns that comment mode is on
// and where the pins are (ids, paths, points), and never a comment's words
// or a name.

export const COMMENTS_CSS = `:root{--fill:rgba(0,0,0,.05)}
@media (prefers-color-scheme:dark){:root{--fill:rgba(255,255,255,.08)}}
.stage{flex:1;min-height:0;display:flex}
.view{position:relative;flex:1;min-width:0;min-height:0;display:flex}
.pins{position:absolute;inset:0;overflow:hidden;pointer-events:none}
.pin{position:absolute;display:grid;place-items:center;width:26px;height:26px;padding:0;border:2px solid #fff;border-radius:13px 13px 13px 3px;background:#0a84ff;color:#fff;font:600 11px/1 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;box-shadow:0 2px 6px rgba(0,0,0,.25);cursor:pointer;pointer-events:auto;transition:transform .12s cubic-bezier(.23,1,.32,1)}
.pin[data-tip=br]{border-radius:13px 13px 3px 13px}
.pin[data-tip=tl]{border-radius:3px 13px 13px 13px}
.pin[data-tip=tr]{border-radius:13px 3px 13px 13px}
.pin[hidden],.hl[hidden],.dragbox[hidden]{display:none}
.pin.resolved{background:#8e8e93}
.pin.open{transform:scale(1.12)}
.pin.draft{pointer-events:none}
@media (hover:hover) and (pointer:fine){.pin:hover{transform:scale(1.08)}}
.hl{position:absolute;box-sizing:border-box;border:2px solid #0a84ff;border-radius:4px;background:rgba(10,132,255,.06)}
.dragbox{position:absolute;box-sizing:border-box;border:2px dashed #0a84ff;border-radius:4px;background:rgba(10,132,255,.1)}
.cmt-drawer{flex:none;box-sizing:border-box;width:320px;display:flex;flex-direction:column;background:var(--bg);border-left:1px solid var(--line);transition:opacity .18s cubic-bezier(.23,1,.32,1),transform .18s cubic-bezier(.23,1,.32,1)}
.cmt-drawer[hidden]{display:none}
.cmt-drawer.in{opacity:0;transform:translateX(12px)}
.cmt-drawer button{font:inherit;color:inherit;background:none;border:0;padding:0;cursor:pointer}
.cmt-drawer [hidden]{display:none}
.cmt-btn[aria-expanded=true]{color:var(--fg)}
.cmt-head{display:flex;align-items:center;gap:8px;padding:10px 10px 6px 16px}
.cmt-head strong{flex:1;font-size:15px;font-weight:600}
.cmt-drawer .cmt-pick{height:26px;padding:0 10px;font-size:12px}
.cmt-drawer .cmt-pick[aria-pressed=true]{background:rgba(10,132,255,.14);color:#0a84ff}
.cmt-list{flex:1;min-height:0;overflow:auto;padding:0 8px 8px;overscroll-behavior:contain}
.cmt-list .empty{padding:28px 16px;text-align:center;color:var(--mute)}
.cmt-item{border-radius:8px;transition:background-color .15s ease}
.cmt-item+.cmt-item{margin-top:2px}
.cmt-item.open{background:var(--fill)}
.cmt-item .fold{display:block;width:100%;box-sizing:border-box;padding:9px 10px;text-align:left}
@media (hover:hover) and (pointer:fine){.cmt-item:not(.open):hover{background:var(--fill)}}
.cmt-where{display:flex;align-items:center;gap:6px;color:var(--mute);font-size:12px}
.cmt-where .num{flex:none;min-width:16px;height:16px;box-sizing:border-box;padding:0 4px;border-radius:8px;background:#0a84ff;color:#fff;font-size:10px;font-weight:600;line-height:16px;text-align:center}
.cmt-item.resolved .num{background:#8e8e93}
.cmt-where .at{flex:1;min-width:0;text-align:left;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.cmt-first{margin-top:3px;display:-webkit-box;-webkit-line-clamp:3;-webkit-box-orient:vertical;overflow:hidden;overflow-wrap:anywhere}
.cmt-meta{margin-top:3px;color:var(--mute);font-size:11px;overflow-wrap:anywhere}
.cmt-top{display:flex;align-items:center;gap:2px;padding:6px 6px 0 10px}
.cmt-top .cmt-where{flex:1;min-width:0}
.cmt-quote{margin:6px 10px 2px;padding:6px 10px;border-radius:6px;background:var(--fill);color:var(--mute);font-size:12px;max-height:54px;overflow:hidden;overflow-wrap:anywhere}
.cmt-msg{padding:6px 10px}
.cmt-msg+.cmt-msg{border-top:1px solid var(--line)}
.cmt-who{display:flex;align-items:baseline;gap:6px;font-size:12px;font-weight:600}
.cmt-who .name{min-width:0;overflow-wrap:anywhere}
.cmt-who .role{font-weight:400;color:var(--mute)}
.cmt-who .role.owner{font-weight:600;color:#0a84ff}
.cmt-who time{flex:none;font-weight:400;font-size:11px;color:var(--mute)}
.cmt-who .icon{margin-left:auto;align-self:center;width:20px;height:20px}
.cmt-text{margin-top:2px;white-space:pre-wrap;overflow-wrap:anywhere}
.cmt-drawer .icon{flex:none;display:grid;place-items:center;width:26px;height:26px;border-radius:6px;color:var(--mute);transition:background-color .15s ease,color .15s ease}
.icon svg{width:16px;height:16px}
.cmt-who .icon svg{width:14px;height:14px}
@media (hover:hover) and (pointer:fine){.cmt-drawer .icon:hover{background:var(--fill);color:var(--fg)}}
.cmt-sure{display:flex;flex-wrap:wrap;align-items:center;gap:6px;padding:4px 10px 8px}
.cmt-drawer .btn{height:28px;padding:0 12px;border-radius:7px;font-weight:500;background:var(--fill);transition:background-color .15s ease,transform .12s cubic-bezier(.23,1,.32,1)}
.cmt-drawer .btn:active:not(:disabled){transform:scale(.97)}
.cmt-drawer .btn:disabled{opacity:.45;cursor:default}
.cmt-drawer .btn.primary{background:#0a84ff;color:#fff}
.cmt-drawer .btn.danger{color:#ff3b30}
.cmt-item.open .btn:not(.primary),.cmt-item.open .cmt-quote{background:var(--line)}
.cmt-drawer .others{display:flex;align-items:center;gap:4px;margin:8px 0 4px;padding:6px 10px;color:var(--mute);font-size:12px;font-weight:500}
.others svg{width:13px;height:13px;transform:rotate(-90deg)}
.others[aria-expanded=true] svg{transform:none}
.cmt-form,.cmt-reply{padding:8px 10px 10px}
.cmt-form{border-top:1px solid var(--line)}
.cmt-spot{display:flex;align-items:center;gap:2px;margin-bottom:6px;color:var(--mute);font-size:12px}
.cmt-spot span{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.cmt-drawer .cmt-spot .icon{width:20px;height:20px}
.cmt-drawer textarea{display:block;box-sizing:border-box;width:100%;min-height:36px;max-height:160px;resize:none;margin:0;padding:8px 10px;border:1px solid var(--line);border-radius:8px;font:inherit;color:inherit;background:var(--bg)}
.cmt-drawer textarea:focus{outline:none;border-color:#0a84ff}
.cmt-row{display:flex;align-items:center;justify-content:flex-end;gap:8px;margin-top:8px}
.cmt-row .err{flex:1;min-width:0;color:#ff3b30;font-size:12px}
.cmt-drawer .cmt-name{margin:10px;height:32px}
@media (max-width:640px){.stage{flex-direction:column}.cmt-drawer{width:auto;height:45%;border-left:0;border-top:1px solid var(--line)}.cmt-drawer.in{transform:translateY(12px)}.cmt-drawer textarea{font-size:16px}.cmt-drawer.reading .cmt-form{display:none}}
@media (prefers-reduced-motion:reduce){.cmt-drawer{transition:opacity .18s ease}.cmt-drawer.in{transform:none}.pin,.cmt-drawer .btn{transition:none}}
`;

export const COMMENTS_MARKUP = `<aside class="cmt-drawer" hidden><div class="cmt-head"><strong></strong><button class="btn cmt-pick" type="button" hidden></button><button class="icon cmt-close" type="button"></button></div><div class="cmt-list"></div><form class="cmt-form" hidden><div class="cmt-spot" hidden><span></span><button class="icon" type="button"></button></div><textarea class="cmt-in" rows="1" maxlength="2000"></textarea><div class="cmt-row"><span class="err" role="status"></span><button class="btn primary" type="submit" disabled></button></div></form><button class="btn cmt-name" type="button" hidden></button></aside>`;

// talk draws the comments and answers what shell tells of them:
//   session(s)   a session is here, or a new one
//   up()         the socket is open, so no change is missed from now on
//   down()       it closed, or couldn't be opened
//   heard(m)     a {t: "comments"} message from it
//   off()        the owner stopped comments
//   hello(can)   the frame's document is ready; can: elements can be picked
//   framed(d)    a message from it
//   bye()        it is gone
//   esc()        Escape was pressed
//   named()      a name was given
//   stay()       the page is about to load again
// h is {id, lang, toFrame(msg), signIn(), tab, at}: tab.get(k) and
// tab.set(k, v) keep a value where the browser won't; at is where the
// comments are asked for, when that isn't the site (a page magpie shares on
// the local network, internal/artifact/lanview.html)
export function talk(h) {
  const WORDS = {
    en: { title: "Comments", add: "Add a comment", post: "Comment", reply: "Reply", resolve: "Resolve", reopen: "Reopen", resolved: "Resolved ({n})", others: "Other versions ({n})", version: "Version {n}", page: "The whole page", del: "Delete", all: "Delete everything from this visitor", cancel: "Cancel", close: "Close", visitor: "Visitor", owner: "Owner", one: "1 reply", many: "{n} replies", none: "No comments yet", pick: "Click the page to comment on a part of it", aim: "Pick a place", unaim: "Stop picking", name: "Add your name to comment", again: "Couldn't load the comments; try again", fail: "Couldn't post; try again", busy: "Too many this hour; try again later", full: "No more comments fit on this page", off: "Comments are closed" },
    zh: { title: "评论", add: "添加评论", post: "评论", reply: "回复", resolve: "解决", reopen: "重新打开", resolved: "已解决（{n}）", others: "其他版本（{n}）", version: "版本 {n}", page: "整个页面", del: "删除", all: "删除这位访客的全部评论", cancel: "取消", close: "关闭", visitor: "访客", owner: "作者", one: "1 条回复", many: "{n} 条回复", none: "还没有评论", pick: "点页面上的任意一处来评论", aim: "选取位置", unaim: "退出选取", name: "填写名字后评论", again: "评论没加载出来，点此重试", fail: "没发出去，请重试", busy: "这一小时发得太多，请稍后再试", full: "评论数量已到上限", off: "评论已停止" },
    "zh-tw": { title: "留言", add: "新增留言", post: "留言", reply: "回覆", resolve: "解決", reopen: "重新開啟", resolved: "已解決（{n}）", others: "其他版本（{n}）", version: "版本 {n}", page: "整個頁面", del: "刪除", all: "刪除這位訪客的所有留言", cancel: "取消", close: "關閉", visitor: "訪客", owner: "作者", one: "1 則回覆", many: "{n} 則回覆", none: "還沒有留言", pick: "點頁面上的任一處來留言", aim: "選取位置", unaim: "結束選取", name: "填寫名字後留言", again: "留言沒載入，點此重試", fail: "沒有送出，請再試一次", busy: "這一小時送出太多，請稍後再試", full: "留言數量已達上限", off: "留言已停止" },
    ja: { title: "コメント", add: "コメントを追加", post: "コメント", reply: "返信", resolve: "解決", reopen: "再開", resolved: "解決済み（{n}）", others: "他のバージョン（{n}）", version: "バージョン {n}", page: "ページ全体", del: "削除", all: "この訪問者のコメントをすべて削除", cancel: "キャンセル", close: "閉じる", visitor: "訪問者", owner: "作成者", one: "返信 1 件", many: "返信 {n} 件", none: "コメントはまだありません", pick: "ページの好きな場所をクリックしてコメント", aim: "場所を選ぶ", unaim: "選択を終了", name: "名前を入力してコメント", again: "コメントを読み込めませんでした。もう一度試す", fail: "送信できませんでした。もう一度お試しください", busy: "送信が多すぎます。しばらくしてからお試しください", full: "コメントの上限に達しました", off: "コメントは終了しました" },
    de: { title: "Kommentare", add: "Kommentar hinzufügen", post: "Kommentieren", reply: "Antworten", resolve: "Erledigen", reopen: "Wieder öffnen", resolved: "Erledigt ({n})", others: "Andere Versionen ({n})", version: "Version {n}", page: "Die ganze Seite", del: "Löschen", all: "Alles von diesem Besucher löschen", cancel: "Abbrechen", close: "Schließen", visitor: "Besucher", owner: "Inhaber", one: "1 Antwort", many: "{n} Antworten", none: "Noch keine Kommentare", pick: "Klicke auf die Seite, um eine Stelle zu kommentieren", aim: "Stelle wählen", unaim: "Auswahl beenden", name: "Namen eingeben und kommentieren", again: "Kommentare nicht geladen; noch einmal versuchen", fail: "Nicht gesendet; versuch es noch einmal", busy: "Zu viele in dieser Stunde; versuch es später", full: "Mehr Kommentare passen nicht auf diese Seite", off: "Kommentare sind geschlossen" },
  };
  const W = WORDS[h.lang] || WORDS.en, TAG = { en: "en", zh: "zh-CN", "zh-tw": "zh-TW", ja: "ja", de: "de" }[h.lang] || "en";
  const say = (w, n) => w.replace("{n}", n);
  const $ = (s, at) => (at || document).querySelector(s);
  const btn = $(".cmt-btn"), drawer = $(".cmt-drawer"), list = $(".cmt-list"), form = $(".cmt-form"), box = $(".cmt-in"), spot = $(".cmt-spot"), namer = $(".cmt-name"), picker = $(".cmt-pick"), pinBox = $(".pins");
  const post = $("[type=submit]", form), err = $(".err", form);
  const DRAFT = "~"; // the pin of a comment not sent yet
  let session = null, threads = [], loaded = false, failed = false, loading = null, early = [];
  let sure = "", showResolved = false, showOthers = false, canPick = false, placed = {};

  // what this tab has typed and not sent, and whether the comments are
  // open: a new version, a name given and a sign-out all load the page
  // again, and none of them may lose words
  const KEEP = "magpie.comments." + h.id;
  let keep = { open: false, pick: true, thread: "", text: "", spot: null, label: "", quote: "", replies: {}, sent: null };
  try {
    keep = Object.assign(keep, h.tab.get(KEEP) || JSON.parse(sessionStorage.getItem(KEEP) || "{}"));
  } catch {}
  let late = 0; // browsers limit how often a tab's own may be set, and typing is faster
  const stay = () => {
    if (late) h.tab.set(KEEP, keep);
    late = clearTimeout(late) || 0;
  };
  const save = () => {
    try {
      sessionStorage.setItem(KEEP, JSON.stringify(keep));
      h.tab.set(KEEP, null);
    } catch {
      late = late || setTimeout(stay, 500);
    }
  };

  // -- DOM: text goes in as text ------------------------------------------
  const E = (tag, cls, ...kids) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (tag === "button") e.type = "button";
    e.append(...kids.filter((k) => k != null));
    return e;
  };
  const SHAPES = { check: "m5 12.5 4.5 4.5L19 7.5", reopen: "M5 12a7 7 0 1 0 2.1-5M6.5 3.5v4h4", trash: "M5 7h14M10 7V5h4v2M7 7l1 12h8l1-12", close: "m7 7 10 10M17 7 7 17", down: "m7 10 5 5 5-5" };
  const shape = (name) => {
    const NS = "http://www.w3.org/2000/svg", s = document.createElementNS(NS, "svg"), p = document.createElementNS(NS, "path");
    s.setAttribute("viewBox", "0 0 24 24");
    s.setAttribute("aria-hidden", "true");
    for (const [k, v] of [["d", SHAPES[name]], ["fill", "none"], ["stroke", "currentColor"], ["stroke-width", "1.8"], ["stroke-linecap", "round"], ["stroke-linejoin", "round"]]) p.setAttribute(k, v);
    s.append(p);
    return s;
  };
  const icon = (b, name, title) => {
    b.replaceChildren(shape(name));
    b.title = title;
    b.setAttribute("aria-label", title);
    return b;
  };
  const press = (cls, words, f) => {
    const b = E("button", cls, words);
    b.addEventListener("click", f);
    return b;
  };
  const grow = (t) => {
    t.style.height = "auto";
    t.style.height = Math.min(t.scrollHeight + 2, 160) + "px";
  };
  const rtf = new Intl.RelativeTimeFormat(TAG, { numeric: "auto", style: "short" });
  const when = (at) => {
    const s = (Date.now() - at) / 1000, t = E("time");
    t.textContent = s < 45 ? rtf.format(0, "second") : s < 3600 ? rtf.format(-Math.round(s / 60), "minute") : s < 86400 ? rtf.format(-Math.round(s / 3600), "hour") : s < 86400 * 30 ? rtf.format(-Math.round(s / 86400), "day") : new Date(at).toLocaleDateString(TAG);
    t.title = new Date(at).toLocaleString(TAG);
    return t;
  };
  // who wrote it: what they are is the server's word and comes before the
  // name, which is set apart so nothing typed in it can pass for either
  const who = (c) => {
    const role = E("span", c.owner ? "role owner" : "role", c.owner ? W.owner : W.visitor);
    return c.authorName ? [role, "·", E("bdi", "name", c.authorName)] : [role];
  };

  // -- the server ----------------------------------------------------------
  const ask = async (body) => {
    try {
      const r = await fetch(h.at || "/api/shares/" + h.id + "/rt/comments", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(Object.assign({ t: session.commentToken }, body)) });
      const j = await r.json().catch(() => ({}));
      return { ok: r.ok, status: r.status, code: (j.error && j.error.code) || "", j };
    } catch {
      return { ok: false, status: 0, code: "", j: {} };
    }
  };
  const why = (r) => (r.code === "limit_reached" ? W.full : r.status === 429 ? W.busy : r.code === "comments_off" ? W.off : W.fail);
  async function load() {
    if (!session) return;
    const mine = (loading = {});
    early = [];
    const r = await ask({ op: "list" });
    if (loading !== mine) return; // asked again since, or comments stopped
    loading = null;
    failed = !r.ok;
    if (r.ok) {
      const first = !loaded;
      loaded = true;
      threads = r.j.threads || [];
      early.forEach(take);
      if (first) settle(), unfold(threads.find((t) => t.id === keep.thread));
    }
    draw();
  }
  // settle lets go of words that were on their way when the page was left,
  // and got there: still in their box, they would be sent twice
  function settle() {
    const s = keep.sent;
    if (!s) return;
    keep.sent = null;
    const there = (t) => (s.thread ? t.id === s.thread && t.comments.slice(1) : t.comments.slice(0, 1)) || [];
    if (threads.some((t) => there(t).some((c) => mine(c) && c.text === s.text.trim()))) {
      if (s.thread) delete keep.replies[s.thread];
      else (box.value = ""), typed(), aim(null);
    }
    save();
  }
  // take is one change, as the socket or the answer to a write tells it.
  // Told twice, or told of what the list already had, it changes nothing.
  function take(m) {
    const at = threads.find((t) => t.id === m.id);
    if (m.thread) threads.some((t) => t.id === m.thread.id) || threads.push(m.thread);
    else if (m.reply) at && !at.comments.some((c) => c.id === m.reply.id) && at.comments.push(m.reply);
    else if (typeof m.resolved === "boolean") at && (at.resolved = m.resolved);
    else if (m.gone || m.purged) {
      const left = (c) => (m.gone ? c.id !== m.gone : c.authorId !== m.purged);
      threads = threads.filter(left);
      for (const t of threads) t.comments = t.comments.filter(left);
    }
  }
  function heard(m) {
    if (loading) early.push(m);
    if (loaded) {
      take(m);
      draw();
    } else if (!loading) load();
  }

  // -- the drawer ----------------------------------------------------------
  const isOwner = () => !!(session && session.permissions && session.permissions.canManageAccess);
  const mayWrite = () => !!(session && session.viewer.id && session.permissions && session.permissions.canComment);
  // nobody's name yet, and one would be enough to comment
  const needsName = () => !!session && !session.viewer.id && session.defaultRole !== "view";
  const mine = (c) => isOwner() || (!!session.viewer.id && c.authorId === session.viewer.id);
  const here = () => threads.filter((t) => t.here);
  const spotted = () => here().filter((t) => t.anchor);

  function show(on) {
    if (on === !drawer.hidden) return;
    keep.open = on;
    if (!on) sure = keep.thread = "";
    save();
    btn.setAttribute("aria-expanded", String(on));
    if (on) {
      drawer.classList.add("in");
      drawer.hidden = false;
      requestAnimationFrame(() => requestAnimationFrame(() => drawer.classList.remove("in")));
      grow(box);
    } else drawer.hidden = true;
    draw();
    mode();
  }
  // unfold opens the list t is under
  function unfold(t) {
    if (t && !t.here) showOthers = true;
    else if (t && t.resolved) showResolved = true;
  }
  function open(id) {
    keep.thread = id;
    sure = "";
    save();
    const t = threads.find((x) => x.id === id);
    unfold(t);
    show(true);
    draw();
    if (t && t.here && t.anchor) h.toFrame({ type: "reveal", path: t.anchor.path });
  }

  const cards = new Map(); // by thread: {el, top, reply, sig}
  function card(t) {
    let c = cards.get(t.id);
    if (c) return c;
    c = { el: E("div", "cmt-item"), top: E("div"), sig: "" };
    c.el.append(c.top);
    cards.set(t.id, c);
    return c;
  }
  // the box a reply is typed in is made once and stays put, so a change
  // from someone else never takes the words or the caret away
  function replyBox(c, id) {
    const t = E("textarea"), go = E("button", "btn primary", W.reply), no = E("span", "err"), f = E("form", "cmt-reply", t, E("div", "cmt-row", no, go));
    go.type = "submit";
    no.setAttribute("role", "status");
    t.rows = 1;
    t.maxLength = 2000;
    t.placeholder = W.reply;
    t.value = keep.replies[id] || "";
    const typed = () => {
      go.disabled = !t.value.trim();
      if (t.value) keep.replies[id] = t.value;
      else delete keep.replies[id];
      no.textContent = "";
      grow(t);
      save();
    };
    t.addEventListener("input", typed);
    wire(f, t, go, no, () => ({ op: "reply", thread: id, text: t.value }), () => {
      t.value = "";
      typed();
    });
    c.reply = f;
    c.el.append(f);
    typed();
  }
  function fill(t, num) {
    const c = card(t), on = keep.thread === t.id, may = session && mine(t);
    const sig = JSON.stringify([t, num, on, sure, mayWrite(), may, Math.floor(Date.now() / 30000)]);
    if (c.sig === sig) return c.el;
    c.sig = sig;
    c.el.className = "cmt-item" + (on ? " open" : "") + (t.resolved ? " resolved" : "");
    const at = t.here ? t.label || W.page : t.version ? say(W.version, t.version) + (t.label ? " · " + t.label : "") : t.label || W.page;
    const where = [num ? E("span", "num", String(num)) : null, E("span", "at", at)];
    if (!on) {
      if (c.reply) c.reply = c.reply.remove();
      const n = t.comments.length - 1, first = t.comments[0];
      const b = press("fold", E("div", "cmt-where", ...where), () => open(t.id));
      b.setAttribute("aria-expanded", "false");
      b.append(E("div", "cmt-first", first.text), E("div", "cmt-meta", ...who(first).flatMap((x) => [x, " "]), "· ", when(first.at), n ? " · " + (n === 1 ? W.one : say(W.many, n)) : null));
      c.top.replaceChildren(b);
      return c.el;
    }
    const head = press("cmt-where", "", () => {
      sure = keep.thread = "";
      save();
      draw();
    });
    head.setAttribute("aria-expanded", "true");
    head.replaceChildren(...where.filter(Boolean));
    const top = E("div", "cmt-top", head);
    if (may) {
      const r = icon(E("button", "icon"), t.resolved ? "reopen" : "check", t.resolved ? W.reopen : W.resolve);
      r.addEventListener("click", async () => {
        r.disabled = true;
        const got = await ask({ op: "resolve", thread: t.id, resolved: !t.resolved });
        r.disabled = false;
        if (!got.ok) return note(why(got));
        if (got.j.resolved) keep.thread = "";
        heard({ id: t.id, resolved: got.j.resolved });
      });
      top.append(r, trash(t.id));
    }
    const msgs = t.comments.map((m, i) => {
      const line = E("div", "cmt-who", ...who(m), when(m.at), i && mine(m) ? trash(m.id) : null);
      return E("div", "cmt-msg", line, E("div", "cmt-text", m.text), i && sure === m.id ? asking(m) : null);
    });
    c.top.replaceChildren(top, ...(t.quote ? [E("div", "cmt-quote", t.quote)] : []), ...(sure === t.id ? [asking(t)] : []), ...msgs);
    if (mayWrite() && !c.reply) replyBox(c, t.id);
    else if (!mayWrite() && c.reply) c.reply = c.reply.remove();
    return c.el;
  }
  const trash = (id) => {
    const b = icon(E("button", "icon"), "trash", W.del);
    b.addEventListener("click", () => {
      sure = sure === id ? "" : id;
      draw();
    });
    return b;
  };
  // a delete asks once more, in place; the owner may clear everything one
  // visitor wrote from there too
  function asking(c) {
    const run = (body, told) => async (e) => {
      e.target.disabled = true;
      const got = await ask(body);
      if (!got.ok) {
        e.target.disabled = false;
        return note(why(got));
      }
      sure = "";
      heard(told);
    };
    return E(
      "div",
      "cmt-sure",
      press("btn danger", W.del, run({ op: "delete", thread: c.id }, { gone: c.id })),
      isOwner() && !c.owner ? press("btn danger", W.all, run({ op: "purge", author: c.authorId }, { purged: c.authorId })) : null,
      press("btn", W.cancel, () => {
        sure = "";
        draw();
      }),
    );
  }
  let noted = 0;
  function note(words) {
    err.textContent = words;
    clearTimeout(noted);
    noted = setTimeout(() => (err.textContent = ""), 6000);
  }
  // put makes at's children els, in order, moving none that stay
  function put(at, els) {
    for (const e of [...at.children]) els.includes(e) || e.remove();
    let next = at.firstElementChild;
    for (const e of els) {
      if (e === next) next = next.nextElementSibling;
      else at.insertBefore(e, next);
    }
  }
  const fold = (flip) => press("others", shape("down"), flip);
  const foldResolved = fold(() => ((showResolved = !showResolved), draw())), foldOthers = fold(() => ((showOthers = !showOthers), draw()));
  const empty = E("div", "empty"), retry = press("empty", W.again, () => load());
  foldResolved.append(E("span"));
  foldOthers.append(E("span"));
  function draw() {
    const mineNow = here(), live = mineNow.filter((t) => !t.resolved), done = mineNow.filter((t) => t.resolved), rest = threads.filter((t) => !t.here);
    btn.textContent = W.title + (live.length ? " " + live.length : "");
    for (const id of cards.keys()) threads.some((t) => t.id === id) || cards.delete(id);
    if (!drawer.hidden) {
      const nums = new Map(spotted().map((t, i) => [t.id, i + 1]));
      const els = live.map((t) => fill(t, nums.get(t.id)));
      if (failed && !loaded) els.push(retry);
      else if (loaded && !live.length) {
        empty.textContent = picking() ? W.pick : W.none;
        els.push(empty);
      }
      for (const [f, ts, on, w] of [[foldResolved, done, showResolved, W.resolved], [foldOthers, rest, showOthers, W.others]]) {
        if (!ts.length) continue;
        f.setAttribute("aria-expanded", String(on));
        f.lastChild.textContent = say(w, ts.length);
        els.push(f, ...(on ? ts.map((t) => fill(t, nums.get(t.id))) : []));
      }
      put(list, els);
      foot();
    }
    pins();
  }
  function foot() {
    form.hidden = !mayWrite();
    // a phone has no room for two boxes: an open comment's is its reply's
    drawer.classList.toggle("reading", !!keep.thread && !keep.spot && !box.value);
    namer.hidden = !needsName();
    picker.hidden = !(canPick && mayWrite());
    picker.textContent = keep.pick ? W.unaim : W.aim;
    picker.setAttribute("aria-pressed", String(keep.pick));
    spot.hidden = !keep.spot;
    spot.firstChild.textContent = keep.label;
    post.disabled = !box.value.trim();
  }

  // -- a new comment -------------------------------------------------------
  // wire sends a form's comment, once, and keeps what is typed until it is
  // there
  function wire(f, t, go, no, body, done) {
    let busy = false;
    f.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (busy || !t.value.trim() || !session) return;
      busy = go.disabled = true;
      no.textContent = "";
      const text = t.value, sent = body();
      keep.sent = { thread: sent.thread || "", text };
      save();
      const r = await ask(sent);
      keep.sent = null;
      save();
      busy = false;
      go.disabled = !t.value.trim();
      if (r.ok) {
        if (t.value === text) done(sent);
        return heard(r.j.reply ? { id: r.j.threadId, reply: r.j.reply } : { thread: r.j.thread });
      }
      // the page changed under it: the words are kept, and come back with
      // the new version
      if (r.code === "changed") return stay(), location.reload();
      no.textContent = why(r);
    });
    t.addEventListener("keydown", (e) => {
      if (e.key !== "Enter" || e.isComposing || !(/Mac|iP(hone|ad|od)/.test(navigator.platform) ? e.metaKey : e.ctrlKey)) return;
      e.preventDefault();
      f.requestSubmit();
    });
  }
  wire(
    form,
    box,
    post,
    err,
    () => Object.assign({ op: "create", version: session.version, text: box.value }, keep.spot ? { anchor: keep.spot, label: keep.label, quote: keep.quote } : {}),
    (sent) => {
      box.value = "";
      typed();
      // a place picked while the answer was on its way is the next comment's
      if (keep.spot === (sent.anchor || null)) aim(null);
      requestAnimationFrame(() => {
        const last = here().filter((t) => !t.resolved).pop();
        if (last && cards.has(last.id)) cards.get(last.id).el.scrollIntoView({ block: "nearest" });
      });
    },
  );
  const typed = () => {
    keep.text = box.value;
    save();
    post.disabled = !box.value.trim();
    grow(box);
  };
  box.addEventListener("input", () => {
    err.textContent = "";
    typed();
  });
  // aim points the comment being written at a part of the page, or at the
  // whole of it
  function aim(d) {
    keep.spot = d ? d.anchor : null;
    keep.label = d ? d.label : "";
    keep.quote = d ? d.quote : "";
    save();
    foot();
    pins();
  }

  // -- the page in the frame -----------------------------------------------
  const pinEls = new Map(), hl = E("div", "hl"), dragbox = E("div", "dragbox");
  hl.hidden = dragbox.hidden = true;
  pinBox.append(hl, dragbox);
  let asked = "";
  // while a place is picked the page's own buttons do nothing; the button
  // that says so in the drawer's head gives them back
  const picking = () => canPick && keep.pick && !drawer.hidden && mayWrite();
  function pick(on) {
    keep.pick = on;
    save();
    draw();
    mode();
  }
  function mode() {
    h.toFrame({ type: "mode", on: picking() });
    if (!picking()) hl.hidden = dragbox.hidden = true;
  }
  // pins asks the frame where they are, and draws them where it said last
  function pins() {
    const shown = spotted().filter((t) => !t.resolved || (showResolved && !drawer.hidden) || t.id === keep.thread);
    const at = shown.map((t) => ({ id: t.id, path: t.anchor.path, x: t.anchor.x, y: t.anchor.y }));
    if (keep.spot && !drawer.hidden) at.push({ id: DRAFT, path: keep.spot.path, x: keep.spot.x, y: keep.spot.y });
    const now = JSON.stringify(at);
    if (now !== asked) {
      asked = now;
      h.toFrame({ type: "pins", list: at });
    }
    drawPins(at.map((p) => p.id));
  }
  function drawPins(ids) {
    const w = pinBox.clientWidth, tall = pinBox.clientHeight, all = spotted();
    for (const [id, p] of pinEls) {
      if (ids.includes(id)) continue;
      p.remove();
      pinEls.delete(id);
    }
    for (const id of ids) {
      let p = pinEls.get(id);
      if (!p) {
        p = E("button", "pin");
        if (id === DRAFT) p.classList.add("draft"), p.setAttribute("aria-hidden", "true"), (p.tabIndex = -1);
        else
          p.addEventListener("click", () => {
            // read from the page, a comment leaves the page as it is
            if (drawer.hidden) keep.pick = false;
            open(id);
            const c = cards.get(id);
            if (c) c.el.scrollIntoView({ block: "nearest" });
          });
        pinEls.set(id, p);
        pinBox.append(p);
      }
      const t = all.find((x) => x.id === id), at = placed[id];
      if (t) {
        p.textContent = String(all.indexOf(t) + 1);
        p.setAttribute("aria-label", t.label || W.title);
        p.classList.toggle("resolved", t.resolved);
        p.classList.toggle("open", keep.thread === id);
      }
      p.hidden = !at || at.left < -13 || at.top < -13 || at.left > w - 13 || at.top > tall - 13;
      if (p.hidden) continue;
      p.dataset.tip = at.tip;
      p.style.left = at.left + "px";
      p.style.top = at.top + "px";
    }
  }
  const num = (v) => typeof v === "number" && isFinite(v);
  const rect = (e, r) => {
    e.hidden = !(picking() && r && num(r.x) && num(r.y) && num(r.w) && num(r.h));
    if (!e.hidden) for (const [k, v] of [["left", r.x], ["top", r.y], ["width", r.w], ["height", r.h]]) e.style[k] = v + "px";
  };
  // what the frame says is the shared page's word: places on it, and a
  // few words of its own to name one
  function framed(d) {
    if (d.type === "placed" && d.map && typeof d.map === "object") {
      placed = {};
      for (const id of pinEls.keys()) {
        const at = d.map[id];
        if (at && num(at.left) && num(at.top)) placed[id] = { left: at.left, top: at.top, tip: String(at.tip).slice(0, 2) };
      }
      drawPins([...pinEls.keys()]);
    } else if (d.type === "hover") rect(hl, d.rect);
    else if (d.type === "drag-box") rect(dragbox, d.rect);
    else if (!picking()) return;
    else if (d.type === "escape") esc();
    else if (d.type === "compose" && d.anchor && typeof d.anchor.path === "string") {
      const a = { path: d.anchor.path };
      for (const k of ["x", "y", "w", "h"]) if (num(d.anchor[k])) a[k] = d.anchor[k];
      hl.hidden = true;
      aim({ anchor: a, label: typeof d.label === "string" ? d.label.slice(0, 80) : "", quote: typeof d.quote === "string" ? d.quote.slice(0, 500) : "" });
      box.focus();
    }
  }
  function hello(can) {
    canPick = can;
    asked = "";
    placed = {};
    if (session) draw();
    mode();
  }
  function bye() {
    canPick = false;
    placed = {};
    hl.hidden = dragbox.hidden = true;
    if (session) draw();
  }
  // Escape takes back one step: a delete asked for, the place picked, then
  // the comments themselves
  function esc() {
    if (drawer.hidden) return;
    if (sure) {
      sure = "";
      draw();
    } else if (keep.spot) aim(null);
    else show(false);
  }

  drawer.lang = TAG;
  $(".cmt-head strong").textContent = W.title;
  icon($(".cmt-close"), "close", W.close).addEventListener("click", () => show(false));
  icon($("button", spot), "close", W.page).addEventListener("click", () => {
    aim(null);
    box.focus();
  });
  box.placeholder = W.add;
  post.textContent = W.post;
  box.value = keep.text;
  namer.textContent = W.name;
  namer.addEventListener("click", h.signIn);
  btn.setAttribute("aria-expanded", "false");
  picker.addEventListener("click", () => pick(!keep.pick));
  btn.addEventListener("click", () => {
    if (drawer.hidden) keep.pick = true;
    show(drawer.hidden);
    // a phone's keyboard would cover the page to pick from
    if (!drawer.hidden && mayWrite() && matchMedia("(hover: hover)").matches) box.focus();
  });
  addEventListener("resize", () => drawPins([...pinEls.keys()]));
  setInterval(() => !drawer.hidden && session && draw(), 60000);

  return {
    session(s) {
      const first = !session;
      session = s;
      btn.hidden = false;
      if (first && keep.open) show(true);
      else draw(), mode();
    },
    // a name was given here: the page loads again, with the comments open
    named() {
      keep.open = keep.pick = true;
      save();
    },
    stay,
    up: load,
    // no socket: they are read once at least
    down: () => loaded || loading || load(),
    heard,
    off() {
      loading = null;
      threads = [];
      loaded = false;
      show(false);
      btn.hidden = true;
      draw();
    },
    hello,
    framed,
    bye,
    esc,
  };
}
