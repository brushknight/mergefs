import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "e2e",
  timeout: 90_000,
  reporter: "list",
  workers: 1, // one server for all: the tests run in order
  use: { baseURL: "http://127.0.0.1:18494", trace: "retain-on-failure" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: {
    command: "sh e2e/serve.sh",
    url: "http://127.0.0.1:18494/healthz",
    reuseExistingServer: false,
    timeout: 30_000,
  },
});
