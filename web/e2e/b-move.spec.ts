import { expect, test } from "@playwright/test";

import { label, row, signIn } from "./helpers";

const file = "2026-12-04_unboxing/A/C0001.MP4";

test("a file moves to safe and back, the labels and the footer follow", async ({ page }) => {
  await signIn(page);
  await row(page, "2026-12-04_unboxing").getByRole("button", { name: "Open 2026-12-04_unboxing" }).click();
  await row(page, "2026-12-04_unboxing/A").getByRole("button", { name: "Open A" }).click();
  await expect(row(page, file)).toBeVisible();

  // the service gives every file its safe copy first: "Safe" only once it is checked
  await expect(label(page, file, "safe")).toHaveAttribute("data-label", "Safe", { timeout: 45_000 });
  await expect(label(page, file, "fast")).toHaveAttribute("data-label", "Fast");

  await row(page, file).getByRole("button", { name: "C0001.MP4 to safe" }).click();
  await expect(page.getByTestId("footer")).toContainText("C0001.MP4 to safe");
  await expect(page.getByTestId("footer-progress")).toHaveText(/^\d+%(, .* left)?$/);
  await page.screenshot({ path: "test-results/moving.png" });

  await expect(row(page, file).getByRole("button", { name: "C0001.MP4 to fast" })).toBeVisible({ timeout: 45_000 });
  await expect(label(page, file, "fast")).toHaveAttribute("data-label", "");
  await expect(page.getByTestId("footer")).toContainText("C0001.MP4 is in safe storage, checked");
  // the folder fills by its share: 1 of 2 files on fast
  await expect(label(page, "2026-12-04_unboxing/A", "fast")).toHaveAttribute("data-label", "1");
  await expect(label(page, "2026-12-04_unboxing/A", "safe")).toHaveAttribute("data-label", "All");

  await row(page, file).getByRole("button", { name: "C0001.MP4 to fast" }).click();
  await expect(row(page, file).getByRole("button", { name: "Cancel C0001.MP4" })).toBeVisible();
  await expect(label(page, file, "fast")).toHaveAttribute("data-label", "Fast", { timeout: 45_000 });
  await expect(page.getByTestId("footer")).toContainText("C0001.MP4 is on fast, checked");
  await expect(label(page, "2026-12-04_unboxing/A", "fast")).toHaveAttribute("data-label", "All");
});

test("a running move can be cancelled from the footer", async ({ page }) => {
  await signIn(page);
  await page.getByRole("button", { name: "Expand all" }).click();
  await expect(label(page, file, "safe")).toHaveAttribute("data-label", "Safe", { timeout: 45_000 });
  await row(page, file).getByRole("button", { name: "C0001.MP4 to safe" }).click();
  await expect(page.getByTestId("footer-progress")).toBeVisible();
  await page.getByTestId("footer").getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByTestId("footer")).toContainText("cancelled");
  await expect(label(page, file, "fast")).toHaveAttribute("data-label", "Fast");
});
