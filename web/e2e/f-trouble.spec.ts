import { expect, test } from "@playwright/test";

import { row, signIn } from "./helpers";

// The trouble sheet, on the real binary: only the one answer each case needs is replaced.

test("no answer from mergefs", async ({ page }) => {
  await signIn(page);
  await page.route("/healthz", (r) => r.abort());
  await page.route("/api/v1/**", (r) => r.abort());
  await page.reload();
  await expect(page.getByTestId("trouble")).toContainText("No answer from mergefs");
  await expect(page.getByTestId("trouble")).toContainText("It tries again by itself");
  await page.unroute("/healthz");
  await page.unroute("/api/v1/**");
  await expect(page.getByTestId("trouble")).toHaveCount(0, { timeout: 15_000 });
});

test("the merged folder is not mounted", async ({ page }) => {
  await page.route("/healthz", (r) =>
    r.fulfill({ json: { ok: false, db: true, media: "not mounted", version: "test" } }),
  );
  await signIn(page);
  const t = page.getByTestId("trouble");
  await expect(t).toContainText("Merged folder not mounted");
  await expect(t).toContainText("Your files are still on both storages");
  await expect(t).toContainText("docker restart mergefs-mount");
});

test("a move that failed can be tried again", async ({ page }) => {
  await signIn(page);
  let calls = 0;
  await page.route("/api/v1/moves", (r) => {
    calls++;
    return r.fulfill({ status: 409, json: { error: "No space left on safe storage" } });
  });
  await page.getByRole("button", { name: "Expand all" }).click();
  await row(page, "2026-12-04_unboxing/A/C0002.MP4").getByRole("button", { name: "C0002.MP4 to safe" }).click();
  const t = page.getByTestId("trouble");
  await expect(t).toContainText("C0002.MP4 was not moved");
  await expect(t).toContainText("No space left on safe storage");
  await t.getByRole("button", { name: "Try again" }).click();
  await expect.poll(() => calls).toBe(2);
});

test("files that just changed stay on fast until moved anyway", async ({ page }) => {
  await signIn(page);
  const bodies: { force?: boolean; paths: string[] }[] = [];
  await page.route("/api/v1/moves", (r) => {
    bodies.push(r.request().postDataJSON());
    return r.fulfill({
      json: { jobs: [], skipped: [{ path: "2026-11-20_travel/C0101.MP4", reason: "changed recently" }] },
    });
  });
  await page.getByRole("button", { name: "Expand all" }).click();
  await row(page, "2026-11-20_travel/C0101.MP4").getByRole("button", { name: "C0101.MP4 to safe" }).click();
  const t = page.getByTestId("trouble");
  await expect(t).toContainText("1 file stayed on fast");
  await expect(t).toContainText("It changed a moment ago");
  await t.getByRole("button", { name: "Move anyway" }).click();
  await expect.poll(() => bodies.length).toBe(2);
  expect(bodies[1]).toEqual({ paths: ["2026-11-20_travel/C0101.MP4"], to: "slow", force: true });
});
