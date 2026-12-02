// The tray panel's newest artifacts (docs/subsystems/artifacts.md, Asked
// on X by @WJaunita45604): under the Agents tab's list, the five pages
// agents made last, each opened in the browser as Work › Artifacts opens
// it, and Open Artifacts for the rest in the window. With none, or with
// the Library turned off, the section isn't there. Read each time the
// panel is shown (at most once in two seconds), and only the five
// (/api/artifacts?recent=5): what it shows is what the page shows, read
// from this computer.
(() => {
  if (mode !== "panel") return;
  const box = $("#panelArt");
  if (!box) return;
  const N = 5, DOC = "M4.5 2.5h5l3 3v8h-8zM9.5 2.5v3h3M6.5 8.5h4M6.5 11h3";
  const list = box.querySelector(".list");
  let readAt = -1e9, arts = [];
  box.querySelector(".pa-all").onclick = (e) => { api("window/main?view=artifacts", {}); e.currentTarget.blur(); };
  const open = (url) => api("open", { url }).catch(statusErr);

  function row(a) {
    const r = el("div", "row art-row pa-row");
    r.dataset.id = a.id;
    r.tabIndex = 0;
    r.setAttribute("role", "link");
    r.title = a.description || a.title;
    const ic = el("span", "art-ic");
    ic.append(svg(DOC, 16, 1.4));
    r.append(ic, el("span", "name", a.title), el("span", "pa-ago", ago(a.updated)));
    r.onclick = () => open(a.url);
    r.onkeydown = (e) => { if (e.key === "Enter" && e.target === r) open(a.url); };
    return r;
  }

  function draw() {
    const was = box.hidden;
    box.hidden = !arts.length || featuresOff.has("library");
    list.replaceChildren(...(box.hidden ? [] : arts.map(row)));
    if (!(was && box.hidden)) fit();
  }

  async function read() {
    if (featuresOff.has("library")) { arts = []; return draw(); }
    if (performance.now() - readAt < 2000) return draw(); // "just now" moves on
    readAt = performance.now();
    try {
      const r = await api("artifacts?recent=" + N);
      arts = (r?.artifacts || []).slice(0, N);
    } catch { return; } // one not read keeps what is shown
    draw();
  }

  read();
  document.addEventListener("visibilitychange", () => { if (!document.hidden) read(); });
  addEventListener("focus", read);
})();
