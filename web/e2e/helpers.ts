import { expect, type Page } from "@playwright/test";

export async function signIn(page: Page) {
  await page.goto("/");
  await page.getByLabel("Token", { exact: true }).fill("e2e-token");
  await page.getByRole("button", { name: "Open" }).click();
  await expect(page.getByTestId("storage-fast")).toContainText("Fast SSD");
}

export function row(page: Page, path: string) {
  return page.locator(`[role="treeitem"][data-path="${path}"]`);
}

export function label(page: Page, path: string, slot: "fast" | "safe") {
  return row(page, path).getByTestId(`${slot}-label`);
}
