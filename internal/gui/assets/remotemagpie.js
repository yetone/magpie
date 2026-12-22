// A Remote magpie's editor rows that only it has, drawn where app.js left
// `at` once this loads, so they weigh nothing on the core:
// - its switches, on one not under an account: its MCP servers, skills
//   and prompts start ticked and send nothing until changed, for magpie to
//   turn on with a key that may use all of that magpie, the user's own hub
//   (library.AddedRemote, starballl on X; KoiLx0 on X: its skills and
//   prompts); an agent connected there, installed here, connected here
//   too, one disconnected here stays so (agent.SetConnectAgents); this
//   computer's agents listed on its Agents page (#8318,
//   agent.SetReportAgents), under the same head, in sight beside the
//   Library's: the other magpie's Agents page says to tick it
//   (AGI_on_the_way on X didn't find it under Advanced). Both agent
//   switches start off.
// - Model names (lcc580 on X): its models named with the provider serving
//   each there;
// - Update (KaCli on Discord), on a saved one: when the magpie there runs
//   an older release than the one out, and can put one in, Push update
//   downloads the release here, for that computer's system, and sends it
//   there with its signed checksums, for it to check as its own download
//   and restart into once idle. Nothing shows while it is current, can't
//   update itself or can't be asked.
// - Taken out here (Blues on Discord), under Use its skills and prompts:
//   the skills and prompts taken from it that were removed here since,
//   which it doesn't take again; Bring back takes them in again
//   (library.BringBack). Turning the switch off and on was the only way.
// live is whether the editor that asked is still the one open.
const takenOutSay = (skills, sets) => {
  const names = (skills || []).join(", ");
  if (names && sets) return t("Removed here: {names} and {n} prompt sets", { names, n: sets });
  if (names) return t("Removed here: {names}", { names });
  return sets ? t("Removed here: {n} prompt sets", { n: sets }) : "";
};

function takenOut(p, ticks) {
  const was = takenOutSay(p.libraryTakenOut, p.libraryTakenSets);
  if (!was) return;
  const box = el("div", "taken-out");
  const say = el("span", "hint", was);
  const go = el("button", "text action taken-back", t("Bring back"));
  go.onclick = async (e) => {
    e.preventDefault();
    go.disabled = true;
    go.classList.add("busy");
    say.className = "hint";
    say.textContent = was;
    try {
      const out = await api("provider/libraryback", { id: p.id });
      p.libraryTakenOut = out?.takenOut;
      p.libraryTakenSets = out?.takenSets;
      const left = takenOutSay(out?.takenOut, out?.takenSets);
      if (!left) return box.replaceChildren(el("span", "hint", t("Brought back")));
      go.disabled = false;
      go.classList.remove("busy");
      say.textContent = left;
    } catch (err) {
      go.disabled = false;
      go.classList.remove("busy");
      say.className = "hint err";
      say.textContent = err.message;
    }
  };
  box.append(say, go);
  ticks.append(box);
}

window.remoteMagpieRows = async function (p, at, live) {
  if (!live()) return;
  const d = draft;
  let ticks;
  if (!p?.account) for (const [k, say, head] of [
    ["libraryMCP", t("Add its MCP servers to the Library"), t("MCP servers")],
    ["libraryShared", t("Use its skills and prompts"), t("Skills and prompts")],
    ["connectAgents", t("Connect new agents to this remote"), t("Agents")],
    ["reportAgents", t("List this computer's agents on this remote")],
  ]) {
    const [l, c] = tick(say, !p && k.startsWith("library") ? d[k] ?? true : (d[k] ??= !!p?.[k]));
    l.classList.add(k.replace(/(?=[A-Z])/, "-").toLowerCase());
    c.onchange = () => (d[k] = c.checked);
    // a head starts a field; a tick with none joins the one before
    if (head) at.before(...field(head, (ticks = el("div", "agent-ticks"))));
    ticks.append(l);
    if (k === "libraryShared" && p?.libraryShared) takenOut(p, ticks);
  }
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
