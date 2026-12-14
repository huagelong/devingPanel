const { test, expect } = require("@playwright/test");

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
