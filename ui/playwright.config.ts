import { defineConfig } from "@playwright/test";

// The flow tests run in a browser against a real controller, which serves the
// UI that its binary embeds. just react-flows starts the controller of the
// integration suite and gives its URL and its tokens in FLOWS_*. bun test does
// not read *.flow.ts, so react-unit does not run them.
export default defineConfig({
  testDir: "./flows",
  testMatch: "*.flow.ts",
  forbidOnly: true,
  reporter: "list",
  use: {
    baseURL: process.env.FLOWS_URL,
    // The controller's API certificate is self-signed.
    ignoreHTTPSErrors: true,
    trace: "retain-on-failure",
  },
});
