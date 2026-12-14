import { expect, test } from "@playwright/test";

import { signIn } from "./helpers";

test("first visit asks for the token; a wrong one is refused", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByText("docker logs mergefs")).toBeVisible();
  await page.getByLabel("Token", { exact: true }).fill("nope");
  await page.getByRole("button", { name: "Open" }).click();
  await expect(page.getByText("That token did not work")).toBeVisible();
});

test("the right token opens both storages and the merged folder", async ({ page }) => {
  await signIn(page);
  await expect(page.getByTestId("storage-safe")).toContainText("Safe storage");
  await expect(page.getByTestId("storage-fast")).toContainText(/ of .*B/);
  await expect(page.getByTestId("storage-fast")).toContainText(/ free/);
  await expect(page.getByText("your apps open this one")).toBeVisible();
  await expect(page.getByLabel("Search")).toHaveAttribute("placeholder", /Search \d+ files/);
  // the token stays in this browser
  await page.reload();
  await expect(page.getByTestId("storage-fast")).toBeVisible();
});
