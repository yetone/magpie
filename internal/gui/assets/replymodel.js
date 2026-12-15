// replyModelPick: Settings › Models › Replies' Model name in replies, its
// picker (replyModel): the model asked for, the member that answered
// (#822) or the vendor's own name (ZoeCats). app.js draws the row and
// imports this to fill it, so it weighs nothing on the core.
const REPLY_MODELS = [
  ["", "The model asked for", "The group, alias or provider/model the agent asked for. A reply the vendor named as asked keeps the vendor's name"],
  ["member", "The member that answered", "magpie's provider/model that answered (workbuddy/glm-5.3-flash), for every agent, groups included"],
  ["vendor", "The vendor's own name", "As the vendor wrote it (glm-5.3-flash-202606), for every agent, groups included"],
];
window.replyModelPick = function (s, keep) {
  const cur = REPLY_MODELS.find(([v]) => v === (s.replyModel || "")) || REPLY_MODELS[0], b = el("button", "sess-pick reply-model");
  b.type = "button";
  b.title = t("Model name in replies");
  menuOpener(b);
  b.append(el("span", "", t(cur[1])), svg(CHEV, 11, 1.6));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, REPLY_MODELS.map(([v, name, note]) => ({ v, name, note })), cur[0], (v) => v !== cur[0] && savePrefs({ ...keep, replyModel: v }), "Model name in replies", "sess-menu", "right");
  };
  return b;
};
