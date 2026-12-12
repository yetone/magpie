// A Remote magpie's editor rows that only it has, drawn where app.js left
// `at` once this loads, so they weigh nothing on the core:
// - Model names (lcc580 on X): its models named with the provider serving
//   each there;
// - Update (KaCli on Discord), on a saved one: when the magpie there runs
//   an older release than the one out, and can put one in, Push update
//   downloads the release here, for that computer's system, and sends it
//   there with its signed checksums, for it to check as its own download
//   and restart into once idle. Nothing shows while it is current, can't
//   update itself or can't be asked.
// live is whether the editor that asked is still the one open.
window.remoteMagpieRows = async function (p, at, live) {
  if (!live()) return;
  const d = draft;
  const [l, c] = tick(t("With the provider serving it there"), !!d.upstreamProviders);
  l.classList.add("upstream-providers");
  c.onchange = () => { d.upstreamProviders = c.checked; d.onUpstreamProviders?.(); };
  at.before(...field(t("Model names"), l));
  if (!p?.id) return at.remove();

  let look;
  try { look = await api("provider/pushlook", { id: p.id }); } catch { return at.remove(); }
  if (!live() || look?.state !== "behind") return at.remove();
  const box = el("div", "push-update");
  const was = t("It runs {have} · {latest} is out", { have: look.have, latest: look.latest });
  const say = el("span", "hint", was);
  const go = el("button", "text action push-go", t("Push update"));
  go.onclick = async (e) => {
    e.preventDefault();
    go.disabled = true;
    go.classList.add("busy");
    go.textContent = t("Pushing…");
    // a reason from the try before goes while this one is under way
    say.className = "hint";
    say.textContent = was;
    try {
      const out = await api("provider/pushupdate", { id: p.id });
      go.remove();
      say.textContent = out?.state === "updating" ? t("Pushed. It restarts into {v} once nothing is in flight.", { v: out.version }) : t("It runs the latest");
    } catch (err) {
      go.disabled = false;
      go.classList.remove("busy");
      go.textContent = t("Push update");
      say.className = "hint err";
      say.textContent = err.message;
    }
  };
  box.append(say, go);
  at.replaceWith(...field(t("Update"), box));
};
