// A vendor's own rows in its provider editor's Advanced, drawn before the
// anchor app.js leaves for them: DeepSeek's image files (#5407) and web
// fetch in native search (#9689), and Volcengine Ark's Flex tier on its
// pay as you go (AMC_Azi on Discord; provider/ark_flex.go). No provider
// takes both a DeepSeek row and Flex. app.js imports this when
// the editor draws such a provider, so it weighs nothing on the core.
window.vendorRows = function rows(at, d, p) {
  if (p.takesImageFiles) {
    const [tk, cb] = tick(t("Upload images once and send them by file id"), !d.imageFilesOff);
    tk.classList.add("image-files");
    cb.onchange = () => { d.imageFilesOff = !cb.checked; };
    at.before(...field(t("Images"), tk, t("Off: an agent's images are sent inline on every turn.")));
  }
  if (p.takesNativeFetch) {
    const [tk, cb] = tick(t("Web fetch in native search"), !!d.nativeFetch);
    tk.classList.add("native-fetch");
    cb.onchange = () => { d.nativeFetch = cb.checked; };
    at.before(...field(t("Web search"), tk, t("Off: search turns run plain web search without reading pages. On: uses DeepSeek's own web tools and Fetch API.")));
  }
  // off by default; a service_tier the client or Extra body sends wins
  if (p.takesFlex) {
    const [tk, cb] = tick(t("Flex (low priority)"), !!d.flex);
    tk.classList.add("ark-flex");
    cb.onchange = () => { d.flex = cb.checked; };
    at.before(...field(t("Service tier"), tk));
  }
};

// vendorBody puts those rows' values in the editor's Save, for a provider
// that takes them; one that doesn't is sent none.
window.vendorBody = function body(b, d, p) {
  if (p?.takesImageFiles) b.imageFilesOff = !!d.imageFilesOff;
  if (p?.takesNativeFetch) b.nativeFetch = !!d.nativeFetch;
  if (p?.takesFlex) b.flex = !!d.flex;
};
