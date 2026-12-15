import { expect, test } from "@playwright/test";

import { label, row, signIn } from "./helpers";

test("expand all and collapse all", async ({ page }) => {
  await signIn(page);
  const items = page.getByRole("treeitem");
  await expect(row(page, "notes.txt")).toBeVisible();
  const top = await items.count();
  await page.getByRole("button", { name: "Expand all" }).click();
  await expect(row(page, "2026-11-20_travel/day 1/C0003.MP4")).toBeVisible();
  expect(await items.count()).toBeGreaterThan(top + 5);
  await page.getByRole("button", { name: "Collapse all" }).click();
  await expect(items).toHaveCount(top);
});

test("search replaces the list, marks the letters and counts the folders", async ({ page }) => {
  await signIn(page);
  await page.getByLabel("Search").fill("C00");
  await expect(page.getByTestId("found")).toHaveText("3 files");
  await expect(page.getByText("in 2 folders")).toBeVisible();
  await expect(page.locator("mark").first()).toHaveText("C00");
  await expect(row(page, "2026-11-20_travel/day 1/C0003.MP4")).toContainText("2026-11-20_travel / day 1");
  await expect(page.getByRole("button", { name: "All to fast" })).toBeVisible();
  await page.getByRole("button", { name: "Clear the search" }).click();
  await expect(page.getByTestId("found")).toHaveCount(0);
  await expect(row(page, "notes.txt")).toBeVisible();
});

test("the row menu opens on right-click and on the dots; Get info shows both storages", async ({ page }) => {
  await signIn(page);
  await expect(label(page, "notes.txt", "safe")).toHaveAttribute("data-label", "Safe", { timeout: 45_000 });
  await row(page, "notes.txt").click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu.getByRole("menuitem", { name: "To fast", exact: true })).toBeDisabled();
  await expect(menu.getByRole("menuitem", { name: "Keep on fast only" })).toBeDisabled();
  await expect(menu.getByRole("menuitem", { name: "Delete from both storages" })).toBeEnabled();
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);

  await row(page, "notes.txt").getByRole("button", { name: "More for notes.txt" }).click();
  await page.getByRole("menuitem", { name: "Get info" }).click();
  const info = page.getByRole("dialog", { name: "notes.txt" });
  await expect(info).toContainText("working copy");
  await expect(info).toContainText(/checked/);
  await expect(info).toContainText("BLAKE3");
  await page.screenshot({ path: "test-results/info.png" });
  await info.getByRole("button", { name: "Close" }).click();
});

test("pin keeps a file on fast", async ({ page }) => {
  await signIn(page);
  await row(page, "notes.txt").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Pin to fast" }).click();
  await expect(row(page, "notes.txt").getByRole("button", { name: "notes.txt to safe" })).toBeDisabled();
  await row(page, "notes.txt").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Unpin" }).click();
  await expect(row(page, "notes.txt").getByRole("button", { name: "notes.txt to safe" })).toBeEnabled();
});

test("All to safe on search sends the search, and the matched files move", async ({ page }) => {
  await signIn(page);
  const files = ["2026-11-20_travel/C0101.MP4", "2026-11-20_travel/day 1/C0003.MP4"];
  await page.getByLabel("Search").fill("travel/");
  await expect(page.getByTestId("found")).toHaveText("2 files");
  for (const f of files) await expect(row(page, f).getByTestId("safe-label")).toHaveAttribute("data-label", "Safe", { timeout: 45_000 });
  const req = page.waitForRequest((r) => r.url().endsWith("/api/v1/moves") && r.method() === "POST");
  await page.getByRole("button", { name: "All to safe" }).click();
  expect((await req).postDataJSON()).toEqual({ query: "travel/", to: "slow" });
  for (const f of files) await expect(row(page, f).getByTestId("fast-label")).toHaveAttribute("data-label", "", { timeout: 45_000 });
  await expect(row(page, "2026-12-04_unboxing/A/C0002.MP4")).toHaveCount(0); // not matched, not listed

  // and back, the same way
  await page.getByRole("button", { name: "All to fast" }).click();
  for (const f of files) await expect(row(page, f).getByTestId("fast-label")).toHaveAttribute("data-label", "Fast", { timeout: 45_000 });
});
