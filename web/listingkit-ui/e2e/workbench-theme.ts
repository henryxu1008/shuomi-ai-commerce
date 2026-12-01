import type { Page } from "@playwright/test";

export async function openThemeSettings(page: Page) {
  await page.getByRole("button", { name: "显示主题", exact: true }).click();
  return page.getByRole("dialog", { name: "显示主题设置", exact: true });
}

export async function selectColorMode(page: Page, value: string) {
  const settings = await openThemeSettings(page);
  await settings.getByRole("combobox", { name: "明暗模式", exact: true }).selectOption(value);
  await page.keyboard.press("Escape");
}
