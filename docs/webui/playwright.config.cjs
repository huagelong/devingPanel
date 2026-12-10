const { defineConfig } = require("@playwright/test");
const baseURL = `http://127.0.0.1:${Number(process.env.PORT) || 4173}`;

module.exports = defineConfig({
  testDir: "./tests",
  timeout: 30000,
  fullyParallel: true,
  use: {
    baseURL,
    viewport: { width: 1440, height: 1000 },
    headless: true,
  },
  webServer: {
    command: "node serve.cjs",
    url: baseURL,
    reuseExistingServer: !process.env.CI,
  },
});
