/** @param {import("@playwright/test").Page} page */
export async function openOrganizationSwitcher(page) {
  const dialog = page.getByRole("dialog", { name: "切换企业", exact: true });
  if (!(await dialog.isVisible())) {
    const panel = page.getByRole("dialog", { name: "账户快捷操作", exact: true });
    if (!(await panel.isVisible())) await page.getByRole("button", { name: "我的账户", exact: true }).click();
    await panel.getByRole("button", { name: "切换企业", exact: true }).click();
  }
  return dialog;
}

/** @param {import("@playwright/test").Page} page @param {string} id */
export async function selectWorkbenchOrganization(page, id) {
  const dialog = await openOrganizationSwitcher(page);
  const option = dialog.locator("input[value=" + JSON.stringify(id) + "]");
  await dialog.getByRole("radio").and(option).check();
  await dialog.getByRole("button", { name: "确认切换", exact: true }).click();
}
