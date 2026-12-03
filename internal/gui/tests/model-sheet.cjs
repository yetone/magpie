// Model settings opens in a sheet of its own over the provider editor
// (modelsheet.js, jwaitq on Discord), drawn once its module has loaded, and
// holds the rest of the editor inert till its Done closes it. A test that
// works in it waits for it to open, and closes it before the editor's Save,
// as a person does.
exports.sheetIn = (page) => page.locator(".msheet .mnhead").waitFor();
exports.sheetDone = async (page) => {
  const s = page.locator(".msheet");
  if (!(await s.count())) return;
  await s.locator(".mnhead > button:not(.mbig)").click();
  await s.waitFor({ state: "detached" });
};
