// The header of magpie web on a phone (app.js phoneWeb): the magpie, the
// icons and what comes and goes between them, the Update pill and a page at
// work (pagebusy.js). Whatever is up, every button stays in the window: the
// pill downloading pushed Settings past an iPhone's edge (rigentei on X).
// Imported by phonetabs.js.
//
// While a click on the pill is at work its words are a ring: the percent
// inside, or its arrow with the ring turning while there is none, and the
// speed or the step beside it. The pill's own words, which app.js writes,
// stay for a screen reader.
const pill = $("#update"), label = pill.querySelector("span"), bar = $(".top"), acts = $(".actions"), c = bar.classList;
const ring = el("i", "up-ring"), say = el("em", "up-say");
ring.innerHTML = '<svg viewBox="0 0 32 32" width="32" height="32"><g fill="none" stroke="currentColor" stroke-width="2"><circle cx="16" cy="16" r="14.5" opacity=".22"/><circle class="up-arc" cx="16" cy="16" r="14.5" pathLength="100" stroke-linecap="round" transform="rotate(-90 16 16)"/></g></svg><b></b>';
for (const x of [ring, say]) x.setAttribute("aria-hidden", "true");
const arc = ring.querySelector(".up-arc"), num = ring.lastChild;
pill.append(ring, say);
// the speed in three digits at most, and the room of the widest kept whatever
// it is, so nothing in the header moves as it changes
const speed = (b) => speedText(b > 999499 ? Math.max(b, 1e6) : b).replace(/(\d\d)[.,]\d/, "$1");

function draw() {
  const on = phoneWeb() && pill.classList.contains("busy");
  c.toggle("ph-ring", on);
  if (on) {
    const u = updateLast?.state === "downloading" ? updateLast : {}, step = UPDATE_STEPS[u.step];
    // the bytes, still said while it reconnects; the steps after them have none
    const p = u.total > 0 && (!step || u.step === "retry") ? Math.min(100, Math.floor(((u.done || 0) / u.total) * 100)) : -1;
    ring.classList.toggle("turn", p < 0);
    arc.style.strokeDasharray = (p < 0 ? 25 : p) + " 100";
    if (p < 0) num.replaceChildren(pill.querySelector("svg").cloneNode(true)); else num.textContent = p + "%";
    num.classList.toggle("full", p > 99); // a digit more in the same ring
    say.dataset.room = !step && u.speed ? speed(888e6) : "";
    say.textContent = step ? t(step) : u.speed ? speed(u.speed) : p < 0 ? label.textContent : "";
  }
  fit();
}

// fit: what gives way when the header is too narrow, as little as will do.
// The name goes before the pills' words; not while the pill is at work,
// whose words change by the second and would have the name come and go. Then
// the magpie, and at the largest text Find, which Settings' own box is too.
const BARE = "ph-bare", MARK = "ph-mark", NONE = "ph-none", FEW = "ph-few";
function fit() {
  c.remove(BARE, MARK, NONE, FEW);
  if (!phoneWeb()) return;
  const edge = bar.getBoundingClientRect().right - parseFloat(getComputedStyle(bar).paddingRight) + 0.5;
  c.add("ph-fit"); // nothing shrinks while it is measured
  for (const gone of [[], c.contains("ph-ring") ? [] : [BARE], [MARK], [MARK, BARE], [MARK, BARE, NONE], [MARK, BARE, NONE, FEW]]) {
    c.remove(BARE, MARK);
    c.add(...gone);
    if (acts.getBoundingClientRect().right <= edge) break;
  }
  c.remove("ph-fit");
}

new MutationObserver(draw).observe(label, { childList: true, characterData: true, subtree: true });
new MutationObserver(draw).observe(pill, { attributes: true, attributeFilter: ["class", "hidden"] });
// on the next frame: in the observer's call WebKit reports a ResizeObserver
// loop (quotaFit too); until then the css alone keeps the buttons in
let soon = 0;
const sized = new ResizeObserver(() => { soon ||= requestAnimationFrame(() => { soon = 0; fit(); }); });
for (const x of [bar, acts, $(".brand")]) sized.observe(x);
matchMedia(PHONE_NAV).addEventListener?.("change", draw);
draw();
