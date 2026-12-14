import { expect, test } from "@playwright/test";

import { signIn } from "./helpers";

test("settings: the merged folder address, storages, access, sign out", async ({ page }) => {
  await signIn(page);
  await page.getByRole("button", { name: "Settings" }).click();
  const s = page.getByRole("dialog", { name: "Settings" });
  await expect(s).toContainText("Merged folder");
  await expect(s).toContainText("Set in .env on the server");
  await expect(s).toContainText("claude mcp add --transport http mergefs");

  await s.getByRole("button", { name: "Edit" }).click();
  await s.getByLabel("SMB address").fill("not an address");
  await s.getByRole("button", { name: "Save" }).click();
  await expect(s.locator(".text-warn").first()).toBeVisible();
  await s.getByLabel("SMB address").fill("smb://server/media");
  await s.getByRole("button", { name: "Save" }).click();
  await expect(s).toContainText("\\\\server\\media");
  await expect(page.getByTestId("merged-address")).toHaveText("smb://server/media");
  await page.screenshot({ path: "test-results/settings.png" });

  await s.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByLabel("Token", { exact: true })).toBeVisible();
});

test("light and dark", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light" });
  await signIn(page);
  const light = await page.evaluate(() => getComputedStyle(document.body).color);
  await page.screenshot({ path: "test-results/light.png", fullPage: true });
  await page.emulateMedia({ colorScheme: "dark" });
  await page.getByLabel("Search").fill("C00");
  await expect(page.getByTestId("found")).toBeVisible();
  const dark = await page.evaluate(() => getComputedStyle(document.body).color);
  expect(dark).not.toBe(light);
  await page.screenshot({ path: "test-results/dark-search.png", fullPage: true });
});
