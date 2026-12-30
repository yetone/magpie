// The Library's skill parts for the page tests: Find skills reads an
// address typed in Discover's search, so that part is opened first.
exports.skillPart = (page, part) => page.locator(`#view-library .lib-skillparts .opt[data-seg="${part}"]`).click();

exports.skillSource = async (page) => {
  const field = page.locator('#view-library input[data-lib="market-skills"]');
  if (!await field.isVisible()) await exports.skillPart(page, "discover");
  await field.waitFor();
  return field;
};
