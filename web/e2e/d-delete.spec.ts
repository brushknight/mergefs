import { expect, test } from "@playwright/test";

import { row, signIn } from "./helpers";

test("a single file: one red button, no typing", async ({ page }) => {
  await signIn(page);
  await row(page, "notes.txt").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Delete from both storages" }).click();
  const d = page.getByRole("dialog", { name: "Delete notes.txt?" });
  await expect(d).toContainText("This can't be undone");
  await expect(d.getByRole("textbox")).toHaveCount(0);
  await d.getByRole("button", { name: "Delete from both" }).click();
  await expect(row(page, "notes.txt")).toHaveCount(0);
});

test("a folder: the button waits for its name", async ({ page }) => {
  await signIn(page);
  await row(page, "old_renders").getByRole("button", { name: "More for old_renders" }).click();
  await page.getByRole("menuitem", { name: "Delete from both storages" }).click();
  const d = page.getByRole("dialog", { name: "Delete old_renders?" });
  await expect(d).toContainText("2 files");
  const go = d.getByRole("button", { name: "Delete from both" });
  await expect(go).toBeDisabled();
  await d.getByLabel("Type the folder name").fill("old_render");
  await expect(go).toBeDisabled();
  await page.screenshot({ path: "test-results/delete.png" });
  // Cancel is the main button and closes it
  await d.getByRole("button", { name: "Cancel" }).click();
  await expect(d).toHaveCount(0);
  await expect(row(page, "old_renders")).toBeVisible();

  await row(page, "old_renders").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Delete from both storages" }).click();
  await page.getByLabel("Type the folder name").fill("old_renders");
  await page.getByRole("button", { name: "Delete from both" }).click();
  await expect(row(page, "old_renders")).toHaveCount(0);
});

test("a folder that changed since the dialog opened is not deleted", async ({ page }) => {
  await signIn(page);
  // the service sees a different count than the dialog showed (as when a file arrived meanwhile)
  await page.route(/\/api\/v1\/files\?.*files=/, (r) => r.continue({ url: r.request().url().replace(/files=\d+/, "files=99") }));
  await row(page, "2026-11-20_travel").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Delete from both storages" }).click();
  const d = page.getByRole("dialog", { name: "Delete 2026-11-20_travel?" });
  await d.getByLabel("Type the folder name").fill("2026-11-20_travel");
  await d.getByRole("button", { name: "Delete from both" }).click();
  await expect(d).toContainText("look again");
  await d.getByRole("button", { name: "Cancel" }).click();
  await expect(row(page, "2026-11-20_travel")).toBeVisible();
});
