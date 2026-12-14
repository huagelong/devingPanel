const { test, expect } = require("@playwright/test");
const { advanceRelease } = require("./release-wizard.cjs");

for (const reducedMotion of ["no-preference", "reduce"]) {
  test(`host columns track the sidebar with ${reducedMotion}`, async ({ page }) => {
    await page.emulateMedia({ reducedMotion });
    await page.setViewportSize({ width: 1221, height: 850 });
    await page.goto("/#/hosts");
    const toggle = page.locator('[data-action="sidebar-toggle"]');
    const columns = page.locator(".host-list th:visible");
    await expect(columns).toHaveCount(8);
    await page.locator(".compact-host-facts summary").first().focus();
    await toggle.evaluate(button => button.click());
    await expect(columns).toHaveCount(11);
    await expect(page.locator(".resource-name").first()).toBeFocused();
    await toggle.evaluate(button => { button.click(); button.click(); button.click(); });
    await expect(page.locator("#sidebar")).toHaveCSS("width", "224px");
    await expect(columns).toHaveCount(8);
    expect(await page.locator(".host-list .table-wrap").evaluate(wrap => wrap.scrollWidth <= wrap.clientWidth)).toBe(true);
  });
}

for (const width of [1440, 390]) {
  test(`keyboard refresh keeps the host row and filter at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.goto("/#/hosts");
    await page.locator('[name="host-filter"]').fill("web-1");
    const host = page.locator('[data-context="host:1"]');
    const refresh = host.locator('[data-action="host-refresh:1"]');
    if (width < 768) await host.locator(".compact-host-facts summary").click();
    await refresh.press("Enter");
    await expect(refresh).toBeFocused();
    await expect(page.locator(".host-list tbody tr:visible")).toHaveCount(1);
    await expect(host.locator("dd").last()).not.toHaveText("12-10 14:12");
    if (width < 768) await expect(host.locator("dd").last()).toBeVisible();
    await page.keyboard.press("Tab");
    await expect(host.locator(".menu summary")).toBeFocused();
  });
}

test("page switches keep navigation labels visible", async ({ page }) => {
  await page.goto("/#/hosts");
  const label = await page.locator(".nav-label").first().elementHandle();
  await page.locator('#sidebar [href="#/projects"]').click();
  await expect(page.locator('#sidebar [href="#/projects"]')).toHaveAttribute("aria-current", "page");
  expect(await label.evaluate(node => node.isConnected && getComputedStyle(node).opacity === "1")).toBe(true);
});

test("theme changes apply foreground and background in the same frame", async ({ page }) => {
  await page.goto("/#/hosts");
  const pairs = await page.evaluate(async () => {
    const colors = () => [getComputedStyle(document.body).color, getComputedStyle(document.body).backgroundColor].join();
    const samples = [colors()];
    document.querySelector('[data-action="theme"]').click();
    for (let frame = 0; frame < 15; frame++) {
      await new Promise(requestAnimationFrame);
      samples.push(colors());
    }
    return [...new Set(samples)];
  });
  expect(pairs).toHaveLength(2);
});

test("running release has no invented percentage and stops on pause", async ({ page }) => {
  await page.goto("/#/deploy");
  await advanceRelease(page);
  await page.getByRole("button", { name: "开始发布" }).click();
  const indicator = page.locator(".global-progress");
  await expect(indicator).toHaveAttribute("role", "progressbar");
  await expect(indicator).not.toHaveAttribute("aria-valuenow");
  await page.emulateMedia({ reducedMotion: "reduce" });
  await expect(indicator).toHaveCSS("transform", "none");
  expect(await indicator.evaluate(node => node.getAnimations({ subtree: true }).length)).toBe(0);
  await page.evaluate(() => { state.deploy.paused = true; renderShellProgress(); });
  await expect(indicator).toHaveCount(0);
  await expect(page.locator(".release-indicator")).toHaveCount(0);
});

for (const width of [1440, 1000, 390]) {
  test(`navigation motion and focus at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.goto("/#/hosts");
    const drawer = page.locator("#sidebar");
    const toggle = page.locator(`[data-action="${width < 768 ? "menu" : "sidebar-toggle"}"]`);
    if (width < 768) {
      await toggle.click();
      await expect(drawer.locator("nav a").first()).toBeFocused();
      await page.keyboard.press("Escape");
      await expect(toggle).toBeFocused();
      await expect(drawer).toBeHidden();
      await toggle.click();
    } else {
      const icon = drawer.locator("nav a .icon").first();
      const original = await icon.boundingBox();
      await toggle.click();
      await expect(drawer).toHaveCSS("width", "60px");
      await expect(toggle).toHaveAttribute("aria-pressed", "true");
      expect((await icon.boundingBox()).x).toBeCloseTo(original.x, 0);
      await toggle.click();
      await expect(drawer).toHaveCSS("width", "224px");
    }
    await drawer.locator('[href="#/projects"]').click();
    await expect(page.locator("#content")).toHaveAttribute("data-page", "projects");
    await expect(page.locator(".workspace")).not.toHaveAttribute("inert", "");
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  });
}

test("reduced motion keeps feedback, focus and immediate progress", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/#/hosts");
  await page.locator('[data-action="sidebar-toggle"]').click();
  await page.locator('[data-action="host-new"]').first().click();
  await expect(page.locator("#dialog")).toBeVisible();
  await page.keyboard.press("Escape");
  await page.locator('[data-action="host-refresh:1"]').click();
  await page.evaluate(() => toast("完成", { tone: "success" }));
  await expect(page.locator(".toast--success")).toContainText("完成");
  expect(await page.evaluate(() => document.getAnimations().length)).toBe(0);
});

test("release updates reuse the active progress bar without replaying navigation", async ({ page }) => {
  await page.goto("/#/deploy");
  const result = await page.evaluate(() => {
    const target = { status: "传输中", tone: "info", phase: "传输中", percent: 25 };
    const task = { rows: [target], running: true, logs: [], message: "", ids: [1], project: "demo", tag: "v1" };
    document.querySelector("#content").innerHTML = releaseRun(task, true);
    updateReleaseRun(task);
    const before = document.querySelector(".release-cell .progress");
    target.percent = 75;
    updateReleaseRun(task);
    return { same: before === document.querySelector(".release-cell .progress"),
      percent: before.getAttribute("aria-valuenow"), replay: document.querySelector("#content").getAnimations().length };
  });
  expect(result).toEqual({ same: true, percent: "75", replay: 0 });
});
