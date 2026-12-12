import { expect, test } from "@playwright/test";

test("open a folder, move a file to slow, see its progress, bring it back", async ({ page }) => {
  await page.goto("/");
  await page.getByLabel(/Token/).fill("e2e-token");
  await page.getByRole("button", { name: "Open" }).click();

  await expect(page.getByTestId("drive-fast")).toContainText("Fast · NVMe");
  await expect(page.getByTestId("drive-slow")).toContainText("Slow · HDD");

  await page.getByRole("button", { name: "Open 2026-12-04_unboxing" }).click();
  await page.getByRole("button", { name: "Open A", exact: true }).click();
  const row = page.locator('[role="treeitem"][data-path="2026-12-04_unboxing/A/C0001.MP4"]');
  await expect(row).toBeVisible();

  // the service gives every file its slow copy first
  await expect(row.getByText("slow", { exact: true })).toBeVisible({ timeout: 45_000 });

  await row.getByRole("button", { name: "Move C0001.MP4 to slow" }).click();
  await expect(page.getByTestId("foot")).toContainText(/Moving C0001\.MP4 to slow · \d+%/);
  await expect(page.getByLabel("Move progress")).toBeVisible();

  await expect(row.getByRole("button", { name: "Move C0001.MP4 to fast" })).toBeVisible({ timeout: 45_000 });
  await expect(row.getByText("fast", { exact: true })).toHaveCount(0);
  await expect(page.getByTestId("foot")).toContainText("Moved C0001.MP4 to slow · verified");
  await page.screenshot({ path: "test-results/after-move.png", fullPage: true });

  // the folder sums up: 1 of 2 files on fast
  const folder = page.locator('[role="treeitem"][data-path="2026-12-04_unboxing/A"]');
  await expect(folder.getByText("fast 1/2")).toBeVisible();

  await row.getByRole("button", { name: "Move C0001.MP4 to fast" }).click();
  await expect(row.getByText("fast", { exact: true })).toBeVisible({ timeout: 45_000 });
  await expect(folder.getByText("fast 2/2")).toBeVisible();
});

test("a wrong token is refused", async ({ page }) => {
  await page.goto("/");
  await page.getByLabel(/Token/).fill("nope");
  await page.getByRole("button", { name: "Open" }).click();
  await expect(page.getByText("That token did not work.")).toBeVisible();
});
