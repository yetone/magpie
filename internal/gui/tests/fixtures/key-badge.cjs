// Clicks a badge a gateway key hasn't set, as a person gets to it: on the key's
// row while the pointer is there, or in the row's ⋯ where it doesn't fit.
exports.clickUnset = async (row, badge) => {
  await row.hover();
  if (await badge.isVisible()) return badge.click();
  const name = (await badge.textContent()).trim();
  await row.locator(".gw-key-more").click();
  await row.page().locator(".row-menu").getByRole("menuitem", { name, exact: true }).click();
};
