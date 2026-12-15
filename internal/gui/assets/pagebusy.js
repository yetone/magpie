// The header's pill for a plugin's page at work that the reader left
// (pluginpages.js renderBusy; chen on Discord: a chat left mid-answer was
// easy to forget). It is index.html's #pageBusy, before the header's
// icons: it names the first such page in the window's language, and a
// click takes the reader back to it. It is there only while a page says
// it is busy (magpie.busy) and another page is shown; it fades in, and
// out quicker, then is hidden. pluginpages.js imports this once a page
// says it is busy, so it weighs nothing on the core.
window.pageBusy = function (pages, titled) {
  const b = $("#pageBusy");
  let at = null;
  for (const [k, p] of pages) if (p.busy && p.shown === false && p.frame?.isConnected) { at = k; break; }
  clearTimeout(b.fading);
  if (!at) {
    b.classList.remove("in");
    b.fading = setTimeout(() => { b.hidden = true; }, 150);
    return;
  }
  const say = t("{name} is running", { name: titled(pages.get(at).entry) });
  b.onclick = () => { show(at); b.blur(); };
  b.lastChild.textContent = say;
  b.dataset.tt = say;
  b.setAttribute("aria-label", say);
  if (b.hidden) {
    b.hidden = false;
    void b.offsetWidth; // drawn clear first, so it fades in
  }
  b.classList.add("in");
};
