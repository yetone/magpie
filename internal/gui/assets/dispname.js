// A subscription's Display name under Advanced › Models: the user's own
// short name for it, shown where its vendor's would be
// (provider.DisplayName, VIDDsys39 on X). app.js imports this when it
// draws the editor, so it weighs nothing on the core; the draft holds the
// name once it is typed in, and a save without it keeps the one it has.
window.dispName = function (p, draft, at) {
  const vendor = p.vendorName || p.name;
  const i = input(draft.displayName ?? p.displayName, vendor);
  i.classList.add("display-name");
  i.maxLength = 40;
  i.oninput = () => (draft.displayName = i.value.trim());
  at.replaceWith(...field(t("Display name"), i, t("Shown in place of {name}, beside its models too", { name: vendor })));
};
