// magpie's addition to DeepSeek's chat page: the key on this computer,
// which of magpie's models answers, and the images a model draws. The
// page asks for one model of DeepSeek's; magpie answers with the one
// picked here, which it reads from the magpie_chat_model cookie.
(function () {
  "use strict";
  var KEY = "chat-demo:api-key";
  var COOKIE = "magpie_chat_model";
  var PICKED = "magpie:chat-model";
  var local = /^(localhost|127\.0\.0\.1|\[::1\])$/.test(location.hostname);
  var store = {
    get: function (k) { try { return localStorage.getItem(k); } catch (e) { return null; } },
    set: function (k, v) { try { localStorage.setItem(k, v); } catch (e) {} },
  };
  // On this computer the page needs no key of the user's: magpie takes
  // its own agent's, set on every load, and Settings › Data doesn't show
  // the page's "Enter an API Key to get started" for it (canlee886 on X:
  // the gateway's key is magpie's, yet the page asked for one). The key
  // grants nothing: loopback needs none, and another computer's request
  // needs an enabled gateway key, which the page still asks for there.
  // Set every time, so a key typed before (one since disabled) can't
  // stand in the way with nowhere left to change it. The class names are
  // the release's (TestChatPageKeyClasses).
  var CELL = "cell-_85c1b", APIKEY = "apiKey-_85c1b";
  if (local) {
    store.set(KEY, "magpie-deepseek-chat");
    var nokey = document.createElement("style");
    var row = "." + CELL + ":has(> ." + APIKEY + ")";
    // the cell after it draws the line between them: gone with it
    nokey.textContent = row + "{display:none}" + row + "+." + CELL + "{box-shadow:none}";
    document.head.appendChild(nokey);
  }

  function setCookie(id) {
    document.cookie = COOKIE + "=" + encodeURIComponent(id) + "; Path=/deepseek-chat; SameSite=Strict; Max-Age=31536000";
  }
  var picked = store.get(PICKED);
  if (picked) setCookie(picked);

  // A past conversation's "…" shows only while the pointer is on its row
  // (the page's .item:hover .action). Its menu (Rename, Delete) is put in
  // <body> and placed from the "…" again whenever that changes size, so
  // on the way to Delete the pointer left the row, the "…" was hidden
  // and the menu went to the top-left corner (Zaneyunlive on X). The row
  // whose "…" opened the menu keeps it shown while the menu is open.
  // The class names are the release's (TestChatPageMenuClasses).
  var ROW = "item-ff6fc9", ACTION = "action-ff6fc9", MENU = "menu-_5f384", OPEN = "data-magpie-menu";
  var keep = document.createElement("style");
  keep.textContent = "." + ROW + "[" + OPEN + "] ." + ACTION + "{display:flex}";
  document.head.appendChild(keep);
  function menuOpen() {
    for (var c = document.body.firstElementChild; c; c = c.nextElementSibling) if (c.classList.contains(MENU)) return true;
    return false;
  }
  function release() {
    if (menuOpen()) return;
    var rows = document.querySelectorAll("[" + OPEN + "]");
    for (var i = 0; i < rows.length; i++) rows[i].removeAttribute(OPEN);
  }
  // capture: before the page's own click opens or closes the menu
  document.addEventListener("click", function (e) {
    var act = e.target instanceof Element && e.target.closest("." + ACTION);
    var row = act && act.closest("." + ROW);
    if (!row) return;
    var rows = document.querySelectorAll("[" + OPEN + "]");
    for (var i = 0; i < rows.length; i++) if (rows[i] !== row) rows[i].removeAttribute(OPEN);
    row.setAttribute(OPEN, "");
    // a click that closed the menu leaves no menu: let go of the row
    setTimeout(release, 0);
  }, true);
  new MutationObserver(release).observe(document.body, { childList: true });

  // The sidebar's head ("magpie chat") is 20px text in a 22px line that
  // clips what overflows it, so the g and p lost their descenders (Kevin8,
  // Chrome on Windows). A 28px line holds the font's whole height, and it
  // stays centred where it was in its 48px row, with magpie's bird icon
  // tinted in the head's own colour before the name (Kevin8 on Discord).
  var head = document.createElement("style");
  head.textContent = [
    ".appName-ac14ac{line-height:28px}",
    '.appName-ac14ac::before{content:"";display:inline-block;vertical-align:-3px;width:20px;height:20px;margin-right:6px;background:currentColor;-webkit-mask:url("favicon.svg") center/contain no-repeat;mask:url("favicon.svg") center/contain no-repeat}',
  ].join("\n");
  document.head.appendChild(head);

  // An image a model draws comes as a markdown image at magpie's image
  // file URL (chatTurn.draw), which the page's markdown shows as a link
  // with the URL for its text. The link shows the image instead, and
  // still opens it. The URL's token opens it for an hour: after that the
  // link says so.
  var FILES = "/mcp/magpie/image/files/";
  var WORDS = {
    en: { gone: "Images are kept for an hour; this one has expired.", draw: "To draw images, pick a model in magpie: Settings › Models › Images", group: "Routing group" },
    zh: { gone: "图片只保留一小时，这张已过期。", draw: "要生成图片，请在 magpie 的 设置 › 模型 › 图像 中选择模型", group: "路由组" },
    "zh-TW": { gone: "圖片只保留一小時，這張已過期。", draw: "要生成圖片，請在 magpie 的 設定 › 模型 › 影像 中選擇模型", group: "路由組" },
    ja: { gone: "画像は 1 時間だけ保存されます。この画像は期限切れです。", draw: "画像を生成するには、magpie の 設定 › モデル › 画像 でモデルを選んでください", group: "ルーティンググループ" },
    de: { gone: "Bilder werden eine Stunde lang aufbewahrt; dieses ist abgelaufen.", draw: "Zum Erzeugen von Bildern ein Modell in magpie wählen: Einstellungen › Modelle › Bilder", group: "Weiterleitungsgruppe" },
    ko: { gone: "이미지는 1시간만 보관돼요. 이 이미지는 만료됐어요.", draw: "이미지를 생성하려면 magpie의 설정 › 모델 › 이미지에서 모델을 선택해 주세요", group: "라우팅 그룹" },
  };
  // The page speaks zh-CN or en-US (its <html lang>): its Chinese is in
  // Traditional characters where the browser is, and its English is
  // the browser's Japanese, German or Korean, which the page doesn't have.
  function words() {
    var page = (document.documentElement.lang || "").toLowerCase();
    var nav = (navigator.language || "en").toLowerCase();
    if (page.indexOf("zh") === 0) return /^zh-(tw|hk|mo|hant)/.test(nav) ? WORDS["zh-TW"] : WORDS.zh;
    if (page === "" && nav.indexOf("zh") === 0) return /^zh-(tw|hk|mo|hant)/.test(nav) ? WORDS["zh-TW"] : WORDS.zh;
    return WORDS[/^(ja|de|ko)/.test(nav) ? nav.slice(0, 2) : "en"];
  }
  var shot = document.createElement("style");
  shot.textContent = [
    // the width is the anchor's: a percentage on the image would size
    // the anchor to its natural width; the page's own link border goes
    "a[data-magpie-image],.ds-markdown a[data-magpie-image]:not(.ds-a){display:block;width:fit-content;max-width:min(100%,512px);margin:8px 0;border:0;padding:0;font-size:0;line-height:0;text-decoration:none}",
    "a[data-magpie-image] img{display:block;max-width:100%;height:auto;border-radius:8px}",
    "a[data-magpie-image=gone]{opacity:.6;pointer-events:none}",
    "a[data-magpie-image=gone] img{display:none}",
    "a[data-magpie-image] .mi-gone{font-size:13px;line-height:1.4}",
  ].join("\n");
  document.head.appendChild(shot);
  function drawn(a) {
    try {
      var u = new URL(a.href);
      return u.origin === location.origin && u.pathname.indexOf(FILES) === 0;
    } catch (e) { return false; }
  }
  function reset(a) {
    a.removeAttribute("data-magpie-image");
    var added = a.querySelectorAll(".mi-img,.mi-gone");
    for (var i = 0; i < added.length; i++) added[i].remove();
  }
  function show(a) {
    if (a.hasAttribute("data-magpie-image") || !drawn(a)) return;
    a.setAttribute("data-magpie-image", "");
    var img = document.createElement("img");
    img.className = "mi-img";
    img.alt = "";
    img.decoding = "async";
    img.addEventListener("error", function () {
      a.setAttribute("data-magpie-image", "gone");
      var s = document.createElement("span");
      s.className = "mi-gone";
      s.textContent = words().gone;
      a.appendChild(s);
    });
    img.src = a.href;
    a.appendChild(img);
  }
  function shows(root) {
    var links = root.querySelectorAll ? root.querySelectorAll('a[href*="' + FILES + '"]') : [];
    for (var i = 0; i < links.length; i++) show(links[i]);
  }
  new MutationObserver(function (records) {
    for (var i = 0; i < records.length; i++) {
      var r = records[i];
      if (r.type === "attributes") {
        if (r.target.tagName === "A") { reset(r.target); show(r.target); }
        continue;
      }
      for (var j = 0; j < r.addedNodes.length; j++) {
        var n = r.addedNodes[j];
        if (n.nodeType !== 1) continue;
        if (n.tagName === "A") show(n);
        shows(n);
      }
    }
  }).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["href"] });
  shows(document);

  // A reply says which model wrote it (toastiety on Discord: "how do I
  // know what model it's using?"): chatpage.go's chatByTo leaves a
  // .magpie-by with the model's id at the end of the reply's actions, and
  // its name is written here, the picker's name for it once the list is
  // read, else the id (a model no longer listed). One that shares its name
  // with another model says its provider too.
  var models = Object.create(null);
  // A Remote magpie's model is by a provider there, via the Remote: the
  // menu says both. The button and the reply say the one there alone,
  // unless another model of the name is by one called the same.
  function ofIt(m) { return m.group ? words().group : m.by || ""; }
  function byOf(m) { return m.via && !m.alone ? m.via + " \u203a " + ofIt(m) : ofIt(m); }
  function nameOf(id) {
    var m = models[id];
    if (!m) return id;
    var by = m.shared && byOf(m);
    return m.name + (by ? " \u00b7 " + by : "");
  }
  var by = document.createElement("style");
  by.textContent = ".magpie-by{font-size:12px;line-height:20px;color:var(--dsw-alias-label-tertiary,#8e8e93);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:320px;cursor:default}";
  document.head.appendChild(by);
  function label(s) {
    var id = s.getAttribute("data-model") || "";
    var text = nameOf(id);
    if (s.textContent !== text) s.textContent = text;
  }
  function labels(root) {
    if (root.classList && root.classList.contains("magpie-by")) label(root);
    var all = root.querySelectorAll ? root.querySelectorAll(".magpie-by") : [];
    for (var i = 0; i < all.length; i++) label(all[i]);
  }
  new MutationObserver(function (records) {
    for (var i = 0; i < records.length; i++) {
      var r = records[i];
      if (r.type === "attributes") { label(r.target); continue; }
      for (var j = 0; j < r.addedNodes.length; j++) if (r.addedNodes[j].nodeType === 1) labels(r.addedNodes[j]);
    }
  }).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["data-model"] });

  var css = [
    // 20px line-height on the button and menu spans so descenders (g, p, q, y)
    // in custom routing group names aren't clipped by overflow:hidden on
    // Windows Segoe UI / Microsoft YaHei (Kevin8 on Discord).
    "#magpie-model{position:fixed;top:12px;right:64px;z-index:2147483000;font:13px/20px system-ui,-apple-system,sans-serif;color-scheme:inherit}",
    "#magpie-model button{all:unset;box-sizing:border-box;cursor:pointer}",
    "#magpie-model .mm-btn{display:inline-flex;align-items:center;gap:6px;height:30px;padding:0 10px;border-radius:8px;max-width:260px;color:#3a3a3c;color:light-dark(#3a3a3c,#e5e5ea);background:transparent;transition:background-color .15s ease}",
    "#magpie-model .mm-btn span{line-height:20px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}",
    "#magpie-model .mm-btn .mm-by{flex:none;max-width:110px}",
    "#magpie-model .mm-btn svg{flex:none;opacity:.6}",
    "@media (hover:hover) and (pointer:fine){#magpie-model .mm-btn:hover{background:rgba(127,127,127,.12)}}",
    "#magpie-model .mm-btn:active{transform:scale(.97)}",
    "#magpie-model .mm-menu{position:absolute;top:36px;right:0;min-width:220px;max-width:min(420px,calc(100vw - 68px));max-height:min(420px,calc(100vh - 72px));overflow:auto;padding:4px;border-radius:10px;background:#fff;background:light-dark(#fff,#2c2c2e);box-shadow:0 0 0 .5px rgba(0,0,0,.12),0 8px 28px rgba(0,0,0,.16);transform-origin:top right;opacity:0;transform:scale(.95);transition:opacity .15s cubic-bezier(.23,1,.32,1),transform .15s cubic-bezier(.23,1,.32,1);pointer-events:none}",
    "#magpie-model.open .mm-menu{opacity:1;transform:none;pointer-events:auto;transition-duration:.2s}",
    "#magpie-model .mm-item{display:flex;align-items:center;gap:8px;width:100%;padding:5px 10px;border-radius:6px;color:#1c1c1e;color:light-dark(#1c1c1e,#f2f2f7)}",
    "#magpie-model .mm-item span{flex:1;line-height:20px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}",
    "#magpie-model .mm-item .mm-by{flex:none;max-width:45%}",
    // a long Remote's name gives way before its provider's
    "#magpie-model .mm-by.mm-far{display:inline-flex}",
    "#magpie-model .mm-far i{all:unset;white-space:pre;overflow:hidden;text-overflow:ellipsis;flex:none;max-width:calc(100% - 2em)}",
    "#magpie-model .mm-far .mm-via{flex:0 1 auto;min-width:2em;max-width:none}",
    "#magpie-model .mm-by{font-size:12px;color:#8e8e93;color:light-dark(#6e6e73,#98989d)}",
    "#magpie-model .mm-item:hover,#magpie-model .mm-item:focus-visible{background:rgba(127,127,127,.14)}",
    "#magpie-model .mm-item .mm-on{visibility:hidden}",
    "#magpie-model .mm-item[aria-checked=true] .mm-on{visibility:visible}",
    "#magpie-model .mm-note{margin:4px 0 0;padding:8px 10px 6px;border-top:.5px solid rgba(127,127,127,.25);font-size:12px;line-height:1.4;color:#8e8e93;color:light-dark(#6e6e73,#98989d)}",
    "@media (max-width:640px){#magpie-model{right:56px}}",
    "@media (prefers-reduced-motion:reduce){#magpie-model .mm-menu{transform:none}}",
  ].join("\n");

  var chevron = '<svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M2 3.5 5 6.5 8 3.5" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/></svg>';
  var check = '<svg class="mm-on" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><path d="M2.5 6.2 5 8.5 9.5 3.5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg>';

  function el(tag, cls, html) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (html) e.innerHTML = html;
    return e;
  }

  // far writes who serves m in e, the Remote it is behind first when all
  // of it is said.
  function far(e, m, all) {
    var via = all && m.via;
    e.classList.toggle("mm-far", !!via);
    e.textContent = via ? "" : ofIt(m);
    if (!via) return;
    var a = el("i", "mm-via"), b = el("i");
    a.textContent = m.via;
    b.textContent = " \u203a " + ofIt(m);
    e.append(a, b);
  }

  function mount(list) {
    if (!list.data || !list.data.length || document.getElementById("magpie-model")) return;
    var named = Object.create(null);
    list.data.forEach(function (m) {
      var name = m.display_name || m.id, key = name.toLowerCase();
      models[m.id] = { name: name, by: m.by, via: m.via, group: m.group };
      (named[key] = named[key] || []).push(models[m.id]);
    });
    Object.keys(named).forEach(function (k) {
      named[k].forEach(function (m) {
        m.shared = named[k].length > 1;
        m.alone = !named[k].some(function (o) { return o !== m && ofIt(o).toLowerCase() === ofIt(m).toLowerCase(); });
      });
    });
    labels(document.body);
    var current = list.data.some(function (m) { return m.id === picked; }) ? picked : list["default"];
    var style = el("style");
    style.textContent = css;
    document.head.appendChild(style);
    var box = el("div");
    box.id = "magpie-model";
    var btn = el("button", "mm-btn");
    btn.setAttribute("aria-haspopup", "menu");
    btn.setAttribute("aria-expanded", "false");
    var name = el("span");
    var by = el("span", "mm-by");
    btn.appendChild(name);
    btn.insertAdjacentHTML("beforeend", chevron);
    var menu = el("div", "mm-menu");
    menu.setAttribute("role", "menu");
    list.data.forEach(function (m) {
      var it = el("button", "mm-item");
      it.setAttribute("role", "menuitemradio");
      it.dataset.id = m.id;
      it.title = m.id;
      var s = el("span");
      s.textContent = models[m.id].name;
      it.appendChild(s);
      if (m.group || m.by) it.appendChild(el("span", "mm-by"));
      it.insertAdjacentHTML("beforeend", check);
      it.addEventListener("click", function () {
        current = m.id;
        store.set(PICKED, m.id);
        setCookie(m.id);
        draw();
        toggle(false);
        btn.focus();
      });
      menu.appendChild(it);
    });
    // the menu says every model's provider; the button only where the name
    // alone could be another model's
    function draw() {
      var m = models[current] || { name: current };
      name.textContent = m.name;
      if (m.shared) far(by, m, !m.alone); else by.textContent = "";
      if (by.textContent) name.after(by); else by.remove();
      btn.title = current;
      menu.querySelectorAll(".mm-item").forEach(function (it) {
        it.setAttribute("aria-checked", String(it.dataset.id === current));
        var of = it.querySelector(".mm-by");
        if (of) far(of, models[it.dataset.id], true);
      });
    }
    function toggle(open) {
      box.classList.toggle("open", open);
      btn.setAttribute("aria-expanded", String(open));
      if (open) {
        draw(); // in the language the page is in now
        if (note) note.textContent = words().draw;
        var on = menu.querySelector('[aria-checked="true"]');
        if (on) { on.scrollIntoView({ block: "nearest" }); on.focus(); }
      }
    }
    btn.addEventListener("click", function () { toggle(!box.classList.contains("open")); });
    document.addEventListener("mousedown", function (e) { if (!box.contains(e.target)) toggle(false); });
    box.addEventListener("keydown", function (e) {
      if (e.key === "Escape") { toggle(false); btn.focus(); return; }
      if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
      var items = Array.prototype.slice.call(menu.querySelectorAll(".mm-item"));
      var i = items.indexOf(document.activeElement);
      if (i < 0) { toggle(true); e.preventDefault(); return; }
      i = (i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
      items[i].focus();
      e.preventDefault();
    });
    // no image model: the models can't draw, and the picker says where
    // one is set
    var note = null;
    if (list.images === false) {
      note = el("div", "mm-note");
      note.textContent = words().draw;
      menu.appendChild(note);
    }
    draw();
    box.appendChild(btn);
    box.appendChild(menu);
    document.body.appendChild(box);
  }

  var tries = 0;
  function load() {
    var key = store.get(KEY);
    if (!key) {
      // the page asks for the key; once it is typed the models can be read
      if (tries++ < 600) setTimeout(load, 1000);
      return;
    }
    fetch("models", { headers: { Authorization: "Bearer " + key } })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (list) {
        if (list) mount(list);
        else if (tries++ < 600) setTimeout(load, 3000);
      })
      .catch(function () { if (tries++ < 600) setTimeout(load, 3000); });
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", load);
  else load();
})();
