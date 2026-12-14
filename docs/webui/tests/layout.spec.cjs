const { advanceRelease } = require("./release-wizard.cjs");
const { test, expect } = require("@playwright/test");
const { installProjectDirectory, connectProjectDirectory } = require("./project-directory.cjs");

for (const width of [1440, 390]) {
  test(`business buttons use text and compact tools have names at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    for (const locale of ["zh-CN", "en"]) {
      await page.goto("/#/hosts");
      await page.evaluate(language => { I18n.setLocale(language); render(); }, locale);
      for (const route of ["hosts", "hosts/1", "projects", "projects/1/basic", "projects/1/build", "projects/1/compose", "projects/1/targets", "settings/backup"]) {
        await page.goto(`/#/${route}`);
        await expect(page.locator("#content")).toHaveAttribute("data-page", route.split("/")[0]);
        const buttons = page.locator("#content button:visible");
        await expect(buttons.first()).toBeVisible();
        const invalid = await buttons.evaluateAll(elements => elements.filter(element => {
          const bounds = element.getBoundingClientRect();
          if (bounds.left < -1 || bounds.right > innerWidth + 1) return true;
          if (element.matches(".icon-btn")) return !element.getAttribute("aria-label") || !element.title;
          return !element.textContent.trim() || !!element.querySelector("svg.icon");
        }).map(element => element.dataset.action));
        expect(invalid, `${locale} ${route}`).toEqual([]);
      }
    }
  });
}

test("renaming a group preserves the new group draft", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 850 });
  await page.goto("/#/hosts");
  await page.getByRole("button", { name: "管理分组" }).click();
  const name = page.locator('[name="group-name"]');
  await name.fill("staging");
  await name.press("Enter");
  await expect(name).toHaveValue("");
  await name.fill("second");
  await page.locator('[data-action="group-rename:1"]').click();
  await page.locator('[name="rename-group"]').fill("renamed");
  await page.locator('.group-entry [data-action="host-groups"]').click();
  await expect(name).toHaveValue("second");
  await expect(page.locator(".group-row").last()).toContainText("staging");
  await page.locator('[data-action="group-rename:1"]').click();
  await page.locator('[name="rename-group"]').fill("renamed");
  await page.locator('[data-action="group-rename-save:1"]').click();
  await expect(name).toHaveValue("second");
  await expect(page.locator(".group-row").last()).toContainText("renamed");
});

test("monitor trends and target selectors fit desktop and narrow windows", async ({ page }) => {
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 850 });
    await page.goto("/#/hosts/1/monitor");
    const trend = page.locator(".monitor-trend");
    await expect(trend).toHaveJSProperty("open", false);
    await page.setViewportSize({ width: 1600, height: 850 });
    await expect(trend).toHaveJSProperty("open", true);
    const containers = await page.locator(".monitor-layout .resource-section").boundingBox();
    expect(containers.x).toBeGreaterThan((await trend.boundingBox()).x);
    await page.setViewportSize({ width, height: 850 });
    await expect(trend).toHaveJSProperty("open", false);
    await trend.locator("summary").click();
    await expect(trend.locator("svg")).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.goto("/#/projects/1/targets");
    const row = page.locator(".manifest-target").first();
    await expect(row.locator("input")).toHaveCount(2);
    await expect(row.locator("input").last()).toHaveAttribute("list", "target-aliases");
    await expect(page.locator('#target-aliases option[value="web-1"]')).toHaveCount(1);
    const alias = await row.locator("input").last().boundingBox();
    const remove = await row.locator('[data-action^="manifest-target-remove"]').boundingBox();
    if (width === 390) expect(remove.y).toBeGreaterThanOrEqual(alias.y + alias.height);
    else expect(remove.x).toBeGreaterThan(alias.x + alias.width);
  }
});

test("tag pattern explains when each rule applies", async ({ page }) => {
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto("/#/projects/1/build");
    const field = page.getByRole("textbox", { name: "Tag 规则" });
    await expect(field).toHaveAccessibleDescription(/默认规则.*可复用同名本机镜像.*重新构建同一提交/);
    const help = page.locator("#manifest-tag-help");
    await expect(help).toBeVisible();
    expect(await help.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
  }
});

test("release confirmation aligns version facts and host rows at both widths", async ({ page }) => {
  for (const width of [1200, 390]) {
    await page.setViewportSize({ width, height: 1080 });
    await page.goto("/#/deploy");
    await page.reload();
    await page.getByRole("button", { name: "下一步", exact: true }).click();
    const version = await page.locator(".release-review-summary").boundingBox();
    const targets = await page.locator(".release-plan").boundingBox();
    if (width === 1200) {
      expect(version.y).toBe(targets.y);
      expect(targets.x).toBeGreaterThan(version.x);
    } else {
      expect(version.x).toBe(targets.x);
      expect(targets.y).toBeGreaterThan(version.y);
    }
    await expect(page.locator(".release-plan .target-name")).toHaveText(["1. web-1", "2. web-2", "3. web-3"]);
    await expect(page.getByRole("button", { name: "开始发布", exact: true })).toBeDisabled();
    expect(await page.locator(".release-review").evaluate((review) => review.scrollWidth <= review.clientWidth)).toBe(true);
    if (process.env.PANEL_LAYOUT_CAPTURE) {
      await page.screenshot({ path: `${process.env.PANEL_LAYOUT_CAPTURE}/release-confirm-web-${width}.png` });
    }
  }
});

test("release result uses one summary, one ordered host table and one build log at both widths", async ({ page }) => {
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto("/#/deploy");
    await page.reload();
    await advanceRelease(page);
    await page.getByRole("button", { name: "开始发布" }).click();
    const result = page.locator(".release-targets");
    await expect(result.locator(".release-run-summary")).toHaveCount(1);
    await expect(result.locator("tbody tr strong")).toHaveText(["web-1", "web-2"]);
    await expect(result.locator(".release-log")).toHaveCount(1);
    await expect(result.locator(".release-log")).not.toHaveAttribute("open", "");
    expect(await result.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
    if (process.env.PANEL_LAYOUT_CAPTURE) {
      await page.screenshot({ path: `${process.env.PANEL_LAYOUT_CAPTURE}/release-result-web-${width}.png` });
    }
  }
});

test("dashboard attention uses each project's latest release and limits visible reminders", async ({ page }) => {
  await page.goto("/#/dashboard");
  await expect(page.locator(".attention-list")).toContainText("web-3");
  await expect(page.locator('.attention [data-action="history:2"]')).toHaveCount(0);
  await page.evaluate(() => {
    history.unshift({ ...history[1], id: 99, time: "2026-11-27 12:00:00" });
    render();
  });
  await page.locator('.attention [data-action="history:99"]').click();
  await expect(page.locator("#sheet .history-log")).toContainText("健康检查超过 120s");
  const sheet = page.locator("#sheet");
  await sheet.evaluate((el) => el.style.setProperty("--sheet-top", "44px"));
  const bounds = await sheet.boundingBox();
  expect(bounds.y).toBe(44);
  expect(bounds.y + bounds.height).toBe(page.viewportSize().height);
  await sheet.evaluate((el) => el.style.removeProperty("--sheet-top"));
  expect((await sheet.boundingBox()).y).toBe(0);
  await page.locator('#sheet [data-action="close"]').click();
  await page.evaluate(() => {
    for (let i = 0; i < 12; i++) hosts.push({ ...hosts[2], id: i + 10, name: `offline-${i}` });
    render();
  });
  await expect(page.locator(".attention-item")).toHaveCount(4);
  await expect(page.locator(".attention-more")).toContainText("还有 10 项");
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test("resource actions stay in view when desktop navigation reduces the table width", async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 900 });
  for (const route of ["hosts", "projects", "containers/1", "deploy/0/history"]) {
    await page.goto(`/#/${route}`);
    await expect(page.locator(".resource-table .table-wrap").first()).toHaveClass(/compact-table/);
    await expect(page.locator(".resource-table thead").first()).toBeInViewport();
    const actions = page.locator(".resource-table .action-col .actions").first();
    await expect(actions).toBeVisible();
    const box = await actions.boundingBox();
    expect(box.x).toBeGreaterThanOrEqual(224);
    expect(box.x + box.width).toBeLessThanOrEqual(1024);
    expect(await page.locator(".resource-table .table-wrap").first().evaluate((wrap) => wrap.scrollWidth <= wrap.clientWidth)).toBe(true);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(page.locator("thead")).toBeInViewport();
});

test("narrow resource rows keep names and actions visible with extra fields on demand", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  for (const [route, name, detail, value] of [
    ["hosts", "web-1", "更多主机信息", "42%"],
    ["projects", "myapp", "更多项目信息", "本地路径"],
    ["containers/1", "", "更多容器信息", "端口"],
    ["deploy/0/history", "", "更多发布信息", "耗时"],
  ]) {
    await page.goto(`/#/${route}`);
    const row = page.locator(".resource-table tbody tr").first();
    await expect(row.locator(".actions")).toBeVisible();
    expect((await row.boundingBox()).height).toBeLessThan(175);
    if (name) {
      const link = row.getByRole("link", { name, exact: true });
      expect((await link.boundingBox()).height).toBeGreaterThanOrEqual(44);
    }
    await row.getByText(detail, { exact: true }).press("Enter");
    await expect(row.locator(".resource-details").getByText(value, { exact: true })).toBeVisible();
  }
  await page.goto("/#/hosts");
  await page.getByRole("searchbox", { name: "过滤主机" }).fill("no-match");
  await page.getByRole("button", { name: "清除筛选" }).click();
  await expect(page.getByRole("searchbox", { name: "过滤主机" })).toBeFocused();
  await expect(page.getByRole("link", { name: "web-1", exact: true })).toBeVisible();
});

test("project row menu is visible only inside the viewport", async ({ page }) => {
  for (const width of [1366, 390]) {
    await page.setViewportSize({ width, height: 768 });
    await page.goto("about:blank");
    await page.goto("/#/projects");
    const table = page.locator(".project-list .table-wrap");
    await expect(table).toHaveClass(width === 390 ? /records/ : /compact-table/);
    const trigger = page.locator(".project-list .menu > summary").first();
    await trigger.press("Enter");
    const menu = page.locator(".project-list .menu[open] .menu-list").first();
    await expect(menu).toBeVisible();
    const box = await menu.boundingBox();
    expect(box.x).toBeGreaterThanOrEqual(8);
    expect(box.x + box.width).toBeLessThanOrEqual(width - 8);
    expect(box.y + box.height).toBeLessThanOrEqual(760);
    await trigger.press("Escape");
    await expect(trigger).toBeFocused();
  }
});

test("history details buttons align across release results", async ({ page }) => {
  for (const width of [1500, 390]) {
    await page.setViewportSize({ width, height: 840 });
    await page.goto("/#/deploy/0/history");
    const buttons = page.locator('.history-list [data-action^="history:"]');
    await expect(buttons.first()).toBeVisible();
    const boxes = await buttons.evaluateAll((items) => items.map((item) => {
      const { x, width, height } = item.getBoundingClientRect();
      return { x, width, height, ghost: item.classList.contains("ghost") };
    }));
    expect(boxes.length).toBeGreaterThan(1);
    for (const box of boxes) expect(box).toEqual({ ...boxes[0], ghost: true });
  }
});

test("long release tags fit narrow history tables", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 740 });
  await page.goto("/#/deploy/0/history");
  const tag = "release-" + "a".repeat(95);
  await page.evaluate((tag) => { history[0].tag = tag; render(); }, tag);
  for (const route of ["deploy/0/history", "projects/1/history"]) {
    await page.goto(`/#/${route}`);
    const historyTable = page.locator(".history-list .table-wrap");
    await expect(historyTable.getByText(tag, { exact: true })).toBeVisible();
    expect(await historyTable.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
  }
});

test("container cleanup previews and confirms the same selected host", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/#/containers/1");
  await page.locator('[name="container-host"]').selectOption("2");
  await page.locator('[data-action="prune:2"]').click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.locator(".cleanup-target")).toContainText("web-2");
  await expect(dialog).toContainText("不清理卷");
  await expect(dialog).toContainText("未使用的带标签镜像");
  await expect(dialog.locator(".notice.warning")).toBeVisible();
  await expect(dialog.locator("tbody tr")).toHaveCount(4);
  expect(await dialog.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
  await dialog.locator('[data-action="prune-confirm-dialog:2"]').click();
  await expect(dialog.locator(".cleanup-target")).toContainText("web-2");
  await dialog.locator('[data-action="prune-confirm:2"]').click();
  await expect(page.locator("#toasts")).toContainText("web-2");
});

test("detail controls and English status labels fit their own containers", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("devingpanel-language", "en"));
  for (const [width, route, selector] of [
    [320, "projects/1/targets", ".project-workspace"],
    [320, "containers/1/images", ".resource-table .table-wrap"],
    [1024, "hosts/1", ".resource-section .table-wrap"],
  ]) {
    await page.setViewportSize({ width, height: 880 });
    await page.goto("/#/" + route);
    await expect(page.locator(selector)).toBeVisible();
    expect(await page.locator(selector).evaluate((element) => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1);
  }
});

test("persistent project save controls stay usable below long drafts and notifications", async ({ page }) => {
  await installProjectDirectory(page);
  await page.goto("/#/projects/1/build");
  await connectProjectDirectory(page);
  await page.clock.install();
  await page.clock.pauseAt(new Date());
  await page.locator('[name="manifest-tag"]').fill("layout-{timestamp}");
  await expect(page.locator("#project-draft")).toBeVisible();
  await page.evaluate(() => toast("测试通知"));
  await page.locator('.project-save-bar [data-action="manifest-save"]').click();
  await expect.poll(() => page.evaluate(() => window.testFiles["devingpanel.yaml"])).toContain("layout-{timestamp}");
  await page.getByRole("button", { name: "添加构建", exact: true }).click();
  await expect(page.locator("#project-build-count")).toHaveText("2");
  await page.setViewportSize({ width: 390, height: 844 });
  const lastInput = page.locator('[name="manifest-image-1"]');
  await lastInput.focus();
  await lastInput.scrollIntoViewIfNeeded();
  const inputBox = await lastInput.boundingBox();
  const footerBox = await page.locator(".project-save-bar").boundingBox();
  expect(inputBox.y + inputBox.height).toBeLessThanOrEqual(footerBox.y);
  await expect(page.locator('.project-save-bar [data-action="manifest-save"]')).toBeInViewport();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});


test("dashboard task clears on completion while the overview stays open", async ({ page }) => {
  await page.goto("/#/deploy");
  await page.clock.install();
  await page.clock.pauseAt(new Date());
  await advanceRelease(page);
  await page.getByRole("button", { name: "开始发布", exact: true }).click();
  await page.locator('#sidebar a[href="#/dashboard"]').click();
  await expect(page.locator("#dashboard-task")).toContainText("进行中");
  await page.clock.runFor(12600);
  await expect(page.locator("#dashboard-task")).toHaveCount(0);
  await expect(page.locator(".release-activity > li").first()).toContainText("a1b2c3d");
  await expect(page.locator(".release-activity > li").first()).toContainText("成功");
});
