const { advanceRelease } = require("./release-wizard.cjs");
const { test, expect } = require("@playwright/test");
const { installProjectDirectory, connectProjectDirectory } = require("./project-directory.cjs");

test("authorizing an existing project preserves edits and uses the file as the saved baseline", async ({ page }) => {
  await installProjectDirectory(page);
  await page.goto("/#/projects/1/build");
  await page.evaluate(() => {
    window.testFiles["devingpanel.yaml"] = window.testFiles["devingpanel.yaml"].replace("image: myapp", "image: loaded/myapp");
  });
  const tag = page.locator('[name="manifest-tag"]');
  await tag.fill("inspect-{timestamp}");
  await page.locator('.project-save-bar [data-action="manifest-connect"]').click();
  await expect(page.locator('.project-save-bar [data-action="manifest-save"]')).toBeEnabled();
  await expect(tag).toHaveValue("inspect-{timestamp}");
  await expect(page.locator('[name="manifest-image-0"]')).toHaveValue("loaded/myapp");
  await expect(page.locator("#project-draft")).toBeVisible();
  expect(await page.evaluate(() => window.testFiles["devingpanel.yaml"])).toContain("{git-sha}");
  await page.locator('[data-action="manifest-discard"]').click();
  await expect(tag).toHaveValue("{git-sha}");
  await tag.fill("inspect-{timestamp}");
  await connectProjectDirectory(page);
  await expect(tag).toHaveValue("inspect-{timestamp}");
  await page.getByRole("button", { name: "保存", exact: true }).click();
  await expect.poll(() => page.evaluate(() => window.testFiles["devingpanel.yaml"])).toContain("inspect-{timestamp}");
  expect(await page.evaluate(() => window.testFiles["devingpanel.yaml"])).toContain("image: loaded/myapp");
});

test("partial deployment names excluded hosts through execution and history", async ({ page }) => {
  await freeze(page);
  await page.goto("/#/deploy");
  await advanceRelease(page);
  const scope = page.locator(".release-scope");
  await expect(scope).toContainText("本次发布范围 2/3 台");
  await expect(scope).toContainText("web-3 · 离线 · 未发布");
  await page.getByRole("button", { name: "开始发布" }).click();
  await page.clock.runFor(12600);
  await expect(scope).toContainText("web-3 · 离线 · 未发布");
  await page.getByRole("tab", { name: "历史" }).click();
  await page.locator('tbody tr').first().getByRole("button", { name: "详情" }).click();
  await expect(page.locator("#sheet .release-scope")).toContainText("web-3 · 离线 · 未发布");
});

test("narrow host facts expand while project files can be authorized from the save bar", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/#/hosts");
  const first = page.locator(".host-list tbody tr").first();
  await expect(first.getByText("42%", { exact: true }).filter({ visible: true })).toHaveCount(0);
  await first.getByText("更多主机信息", { exact: true }).press("Enter");
  await expect(first.locator(".compact-host-facts")).toHaveAttribute("open", "");
  await expect(first.locator(".compact-host-facts").getByText("42%")).toBeVisible();
  await installProjectDirectory(page);
  await page.goto("/#/projects/1/build");
  await page.reload();
  await expect(page.locator("#project-readiness")).toContainText("可演示发布");
  await expect(page.locator('.project-save-bar [data-action="manifest-save"]')).toBeDisabled();
  await page.locator('.project-save-bar [data-action="manifest-connect"]').click();
  await expect(page.locator('.project-save-bar [data-action="manifest-save"]')).toBeEnabled();
  await expect(page).toHaveURL(/\/build$/);
});

test("host dialog and history empty states follow page specifications", async ({ page }) => {
  await page.goto("/#/hosts");
  await page.getByRole("button", { name: "添加主机" }).click();
  await expect(page.locator("#dialog.host-dialog")).toHaveCSS("max-width", "512px");
  await page.locator('#dialog [data-action="close"]').first().click();

  await page.goto("/#/dashboard");
  await page.getByRole("button", { name: "原型预览选项" }).click();
  await page.locator('[name="preview-view"]').selectOption("empty");
  await page.getByRole("button", { name: "应用", exact: true }).click();
  await expect(page.getByText("暂无发布记录")).toBeVisible();
  await expect(page.locator("main .empty")).toHaveCount(1);

  await page.goto("/#/deploy/0/history");
  await page.getByRole("button", { name: "原型预览选项" }).click();
  await page.locator('[name="preview-view"]').selectOption("empty");
  await page.getByRole("button", { name: "应用", exact: true }).click();
  await expect(page.locator("main .empty")).toContainText("暂无发布记录");
  await expect(page.locator("main .empty").getByRole("button", { name: "去发布" })).toBeVisible();
});

test("permission preview shows a return path without claiming a real permission check", async ({ page }) => {
  await page.goto("/#/hosts");
  await page.getByRole("button", { name: "原型预览选项" }).click();
  await page.locator('[name="preview-view"]').selectOption("denied");
  await page.getByRole("button", { name: "应用", exact: true }).click();
  await expect(page.locator("main .empty")).toContainText("无权访问此页面");
  await page.getByRole("button", { name: "返回总览" }).click();
  await expect(page).toHaveURL(/#\/dashboard$/);
  await expect(page.locator(".page-head h1")).toHaveText("总览");

  await page.getByRole("button", { name: "原型预览选项" }).click();
  await page.locator('[name="preview-view"]').selectOption("denied");
  await page.getByRole("button", { name: "应用", exact: true }).click();
  await page.getByRole("button", { name: "返回总览" }).click();
  await expect(page.locator("main .hosts-grid")).toBeVisible();
});

test("tabs retain focus after keyboard navigation and rerender", async ({ page }) => {
  await page.goto("/#/deploy");
  await page.getByRole("tab", { name: "执行" }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("tab", { name: "历史" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tab", { name: "历史" })).toBeFocused();
  await expect(page.getByRole("tab", { name: "执行" })).toHaveAttribute("tabindex", "-1");
  await page.keyboard.press("Home");
  await expect(page.getByRole("tab", { name: "执行" })).toBeFocused();

  await page.goto("/#/settings/backup");
  await page.getByRole("tab", { name: "本地备份" }).focus();
  await page.keyboard.press("End");
  await expect(page.getByRole("tab", { name: "S3 备份" })).toBeFocused();
  await expect(page.getByRole("tab", { name: "S3 备份" })).toHaveAttribute("aria-selected", "true");
});

test("core pages fit measured widths and forced colors keep tab selection visible", async ({ page }) => {
  for (const width of [1440, 1024, 768, 700, 390]) {
    await page.setViewportSize({ width, height: 900 });
    for (const route of ["dashboard", "hosts", "projects/1/build", "deploy", "settings/appearance"]) {
      await page.goto("/#/" + route);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    }
  }
  await page.emulateMedia({ forcedColors: "active" });
  await page.goto("/#/deploy");
  const selectedBorder = await page.getByRole("tab", { name: "执行" }).evaluate((tab) => getComputedStyle(tab).borderBottomColor);
  const otherBorder = await page.getByRole("tab", { name: "历史" }).evaluate((tab) => getComputedStyle(tab).borderBottomColor);
  expect(selectedBorder).not.toBe(otherBorder);
});

async function freeze(page) {
  await page.clock.install({ time: new Date("2026-10-24T04:00:00Z") });
  await page.clock.pauseAt(new Date("2026-10-24T04:00:01Z"));
}
test("release review precedes the start button on desktop and narrow windows", async ({ page }) => {
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await page.goto("/#/deploy");
    await page.reload();
    await expect(page.getByRole("button", { name: "开始发布" })).toHaveCount(0);
    await advanceRelease(page);
    const review = page.locator(".release-workspace");
    const start = review.getByRole("button", { name: "开始发布" });
    await expect(start).toBeVisible();
    const targets = await review.locator(".target-chips").boundingBox();
    const button = await start.boundingBox();
    expect(button.y).toBeGreaterThanOrEqual(targets.y + targets.height);
    await page.getByRole("button", { name: "上一步" }).click();
    await expect(start).toHaveCount(0);
    await expect(page.locator("#release-step-title")).toBeFocused();
    await advanceRelease(page);
    await expect(start).toBeEnabled();
  }
});

test("narrow navigation shows its drawer state and uses a single project tab strip", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/#/projects/1/build");
  const menu = page.getByRole("button", { name: "打开导航" });
  await expect(menu).toHaveAttribute("aria-controls", "sidebar");
  await expect(menu).toHaveAttribute("aria-expanded", "false");
  await menu.focus();
  await page.keyboard.press("Enter");
  await expect(menu).toHaveAttribute("aria-expanded", "true");
  await page.keyboard.press("Escape");
  await expect(menu).toHaveAttribute("aria-expanded", "false");
  await expect(menu).toBeFocused();
  await expect(page.getByRole("tab")).toHaveCount(6);
  await expect(page.locator(".tab-scroll-hint")).toBeHidden();
});

test("confirmation defaults to all bindings and blocks release until offline targets are removed", async ({ page }) => {
  await page.goto("/#/projects");
  await page.locator('[data-action="project-deploy:1"]').click();
  await page.getByRole("button", { name: "下一步", exact: true }).click();
  await expect(page.locator("#release-step-title")).toHaveText("确认发布");
  await expect(page.locator(".target-name")).toHaveText(["1. web-1", "2. web-2", "3. web-3"]);
  const start = page.getByRole("button", { name: "开始发布", exact: true });
  await expect(start).toBeDisabled();
  await expect(page.locator("#release-issue")).toContainText("有目标主机离线");
  await page.getByRole("button", { name: "调整目标", exact: true }).click();
  const offline = page.getByRole("checkbox", { name: "web-3" });
  await expect(offline).toBeChecked();
  await offline.uncheck();
  await page.getByRole("button", { name: "完成调整", exact: true }).click();
  await expect(start).toBeEnabled();
  await expect(page.locator(".release-plan .target-chip")).toHaveCount(2);
  await expect(page.locator(".release-plan")).toContainText("在线");
  await expect(page.locator(".release-scope")).toContainText("web-3 · 离线 · 未发布");
  await page.getByRole("button", { name: "上一步" }).click();
  await page.getByRole("button", { name: "下一步", exact: true }).click();
  await expect(page.locator(".release-plan .target-chip")).toHaveCount(3);
  await expect(start).toBeDisabled();
});

test("normal mode can release every same-architecture binding", async ({ page }) => {
  await page.goto("/#/deploy");
  await freeze(page);
  await page.evaluate(() => {
    state.stage = "p0";
    const third = hosts.find((host) => host.id === 3);
    third.online = true;
    third.arch = "arm64";
    render();
  });
  await page.getByRole("button", { name: "下一步", exact: true }).click();
  const start = page.getByRole("button", { name: "开始发布", exact: true });
  await expect(page.locator("#release-issue")).toContainText("混合架构发布仍在验收");
  await expect(start).toBeDisabled();
  await page.evaluate(() => {
    hosts.find((host) => host.id === 3).arch = hosts[0].arch;
    render();
  });
  await expect(start).toBeEnabled();
  await start.click();
  await expect(page.locator("tbody tr td:nth-child(2) strong")).toHaveText(["web-1", "web-2", "web-3"]);
});

test("undoing a skipped host restores the paused message and recovery controls", async ({ page }) => {
  await page.goto("/#/deploy");
  await expect(page.locator(".release-targets")).toHaveCount(0);
  await freeze(page);
  await page.getByRole("button", { name: "原型预览选项" }).click();
  await page.locator('[name="preview-scenario"]').selectOption("failure");
  await page.getByRole("button", { name: "应用", exact: true }).click();
  await advanceRelease(page);
  await page.getByRole("button", { name: "开始发布", exact: true }).click();
  await expect(page.locator(".release-workspace")).toHaveCount(0);
  await expect(page.locator("#release-run-title")).toBeFocused();
  await expect(page.locator("#build-log")).toBeHidden();
  await page.clock.runFor(6300);
  const skip = page.getByRole("button", { name: "跳过此台继续" });
  await expect(page.getByRole("group", { name: "跳过此台" })).toContainText("跳过此台继续");
  await skip.click();
  await page.getByRole("button", { name: "撤销" }).click();
  await expect(page.locator(".release-message")).toContainText("发布已暂停");
  await expect(page.locator(".release-run-head .badge")).toHaveText("已暂停");
  await expect(page.locator("tbody .badge")).toHaveText(["失败", "等待"]);
  await expect(page.getByRole("button", { name: "重试该主机" })).toBeFocused();
  await page.clock.runFor(1800);
  await expect(page.locator("tbody .badge")).toHaveText(["失败", "等待"]);
});
test("verification during stop waits for other active batch members", async ({
  page,
}) => {
  await page.goto("/#/deploy");
  await freeze(page);
  await page.getByRole("button", { name: "原型预览选项" }).click();
  await page.locator('[name="preview-scenario"]').selectOption("unknown");
  await page.getByRole("button", { name: "应用", exact: true }).click();
  await advanceRelease(page);
  await page.getByRole("button", { name: "调整目标", exact: true }).click();
  await page.locator('[name="parallel"]').selectOption("2");
  await page.getByRole("button", { name: "完成调整", exact: true }).click();
  await page.getByRole("button", { name: "开始发布", exact: true }).click();
  await page.clock.runFor(6300);
  await expect(page.locator("tbody .badge")).toHaveText([
    "待核实",
    "健康检查中",
  ]);
  await page.locator('[data-action="deploy-stop"]').first().click();
  await page.getByRole("button", { name: "终止发布", exact: true }).click();
  await page.getByRole("button", { name: "重新核实状态", exact: true }).click();
  await expect(page.locator('[name="deploy-project"]')).toHaveCount(0);
  await expect(page.locator("tbody .badge")).toHaveText(["失败", "健康检查中"]);
  await page.clock.runFor(900);
  await expect(page.locator("tbody .badge")).toHaveText(["失败", "成功"]);
  await page.locator('[data-action="deploy-new"]').click();
  await expect(page.locator('[name="deploy-project"]')).toBeEnabled();
});
test("next release target count matches execution after binding changes", async ({
  page,
}) => {
  await installProjectDirectory(page);
  await page.goto("/#/deploy");
  await freeze(page);
  await advanceRelease(page);
  await page.getByRole("button", { name: "开始发布", exact: true }).click();
  await page.clock.runFor(12600);
  await expect(page.locator("tbody .badge")).toHaveText(["成功", "成功"]);
  await page.goto("/#/projects/1/targets");
  await connectProjectDirectory(page);
  await expect(page.locator('[name="manifest-host-2"]')).toHaveValue("web-3");
  await page.locator('[data-action="manifest-target-remove:2"]').click();
  await page.locator('[data-action="manifest-target-remove:1"]').click();
  await page.getByRole("button", { name: "保存本机绑定", exact: true }).click();
  await page.getByRole("button", { name: "确认保存" }).click();
  await page.locator('nav a[href="#/deploy"]').click();
  await expect(page.locator(".release-message")).toContainText("成功 · 2/2 健康成功");
  await page.locator('[data-action="deploy-new"]').click();
  await page.locator('[data-action="deploy-step:2"]').click();
  await page.getByRole("button", { name: "调整目标", exact: true }).click();
  await expect(page.getByText("已选 1 台", { exact: true })).toBeVisible();
  await expect(page.locator('[name="parallel"] option')).toHaveCount(1);
  await page.getByRole("button", { name: "完成调整", exact: true }).click();
  await expect(page.locator("#release-tag")).toHaveText("a1b2c3d");
  await expect(page.locator('[name="release-tag"]')).toHaveCount(0);
  const start = page.getByRole("button", { name: "开始发布", exact: true });
  await expect(start).toBeEnabled();
  await expect(page.getByText("复用本机镜像，跳过构建", { exact: true })).toBeVisible();
  await expect(page.locator(".release-targets")).toHaveCount(0);
  await start.click();
  await page.locator(".release-log summary").click();
  await expect(page.locator("#build-log")).toContainText("复用本机镜像，跳过构建");
  await expect(page.locator("#build-log")).not.toContainText("本地 Docker build 启动");
  await page.clock.runFor(12600);
  await expect(page.locator("tbody .badge")).toHaveText(["成功"]);
  await page.getByRole("tab", { name: "历史" }).click();
  expect(await page.evaluate(() => new Set(history.filter((record) => record.tag === "a1b2c3d").slice(0, 2).map((record) => record.id)).size)).toBe(2);
});

test("release review keeps configured host order and shows the image that will be used", async ({ page }) => {
  await page.goto("/#/deploy");
  await page.locator('[data-action="deploy-step:2"]').click();
  await page.getByRole("button", { name: "调整目标", exact: true }).click();
  const first = page.getByRole("checkbox", { name: "web-1" });
  await first.uncheck();
  await expect(page.locator(".target-chip strong")).toHaveText(["web-1", "web-2", "web-3"]);
  await expect(page.locator(".release-scope")).toContainText("web-1 · 本次未选 · 未发布");
  await first.check();
  await page.getByRole("checkbox", { name: "web-3" }).uncheck();
  await page.getByRole("button", { name: "完成调整", exact: true }).click();
  await expect(page.locator(".target-name")).toHaveText(["1. web-1", "2. web-2"]);
  await expect(page.locator(".release-review")).toContainText("SSH save / SFTP / load");
  await expect(page.locator(".release-review")).toContainText("部署服务");
  await expect(page.locator(".release-review-images code")).toHaveText("myapp:a1b2c3d-amd64");
  await page.getByRole("button", { name: "开始发布" }).click();
  await expect(page.locator("tbody tr td:nth-child(2) strong")).toHaveText(["web-1", "web-2"]);
});

test("release ticks keep the focused log and rendered rows with twenty hosts", async ({ page }) => {
  await freeze(page);
  await page.goto("/#/deploy");
  await page.evaluate(() => {
    const ids = Array.from({ length: 20 }, (_, index) => index + 100);
    ids.forEach((id) => hosts.push({ ...hosts[0], id, name: "demo-" + id }));
    projects[0].hostIds = ids;
    projects[0].targetDraft = targetRowsFor(projects[0]);
    render();
  });
  await advanceRelease(page);
  await page.getByRole("button", { name: "开始发布" }).click();
  await page.evaluate(() => state.deploy.logs.push(...Array.from({ length: 100 }, (_, index) => "Demo log " + index)));
  await page.locator(".release-log summary").click();
  await page.clock.runFor(5400);
  const log = page.locator("#build-log");
  await expect(log).toContainText(/RUN · running[\s\S]*transforming modules[\s\S]*128 modules transformed[\s\S]*RUN · completed/);
  await log.focus();
  await page.evaluate(() => {
    window.releaseNodes = ["#topbar", "#release-run-title", "tbody tr", "#build-log"].map((selector) => document.querySelector(selector));
    document.querySelector("#build-log").scrollTop = 0;
  });
  await page.clock.runFor(1800);
  await expect(page.locator("tbody tr")).toHaveCount(20);
  await expect(log).toBeFocused();
  expect(await log.evaluate((el) => el.scrollTop)).toBe(0);
  expect(await page.evaluate(() => ["#topbar", "#release-run-title", "tbody tr", "#build-log"].every((selector, index) => document.querySelector(selector) === window.releaseNodes[index]))).toBe(true);
});

test("confirmation keeps its timestamp after leaving the page and uses it exactly once", async ({ page }) => {
  await freeze(page);
  await page.goto("/#/deploy");
  await page.evaluate(() => { projects[0].tag = "{timestamp}"; });
  await advanceRelease(page);
  const tag = await page.locator("#release-tag").innerText();
  await page.locator('#sidebar a[href="#/dashboard"]').click();
  await page.clock.runFor(3000);
  await page.locator('#sidebar a[href="#/deploy"]').click();
  await expect(page.locator("#release-tag")).toHaveText(tag);
  await page.locator('[data-action="deploy-start"]').evaluate((button) => {
    button.click();
    button.click();
  });
  await expect(page.locator(".release-run-head")).toContainText(tag);
  await page.clock.runFor(12600);
  await expect(page.locator(".release-message")).toContainText("成功");
  await page.getByRole("tab", { name: "历史" }).click();
  await expect(page.locator("tbody tr").filter({ hasText: tag })).toHaveCount(1);
});

test("all-offline targets link to hosts and a removed project returns to project selection", async ({ page }) => {
  await page.goto("/#/deploy");
  await page.evaluate(() => { hosts.forEach((host) => { host.online = false; }); });
  await page.locator('[data-action="deploy-step:2"]').click();
  await expect(page.locator("#release-issue")).toContainText("当前没有在线的目标主机");
  await expect(page.locator('[data-action="deploy-start"]')).toBeDisabled();
  await page.getByRole("link", { name: "查看主机", exact: true }).click();
  await expect(page).toHaveURL(/#\/hosts$/);
  await page.evaluate(() => { projects.push({ ...projects[0], id: 99, name: "Replacement" }); projects.shift(); });
  await page.locator('#sidebar a[href="#/deploy"]').click();
  await expect(page.locator(".release-workspace")).toHaveAttribute("data-step", "1");
  await expect(page.locator('[name="deploy-project"]')).toHaveValue("99");
});

test("narrow navigation exposes Docker status, quick jump and linked tab panels", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/#/dashboard");
  expect(await page.locator("#topbar").ariaSnapshot()).toContain("本地 Docker 可用");
  await expect(page.locator(".host-readings").first()).toContainText("磁盘");
  await expect(page.locator(".host-summary [role=progressbar]")).toHaveCount(0);
  await page.getByRole("button", { name: "打开导航" }).click();
  await page.getByRole("button", { name: "快速跳转", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "快速跳转" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("button", { name: "打开导航" })).toBeFocused();
  for (const route of ["deploy", "projects/1/build", "hosts/1", "containers/1", "settings/backup"]) {
    await page.goto("/#/" + route);
    const tab = page.getByRole("tab", { selected: true });
    const panel = page.getByRole("tabpanel");
    await expect(panel).toHaveAttribute("id", await tab.getAttribute("aria-controls"));
    await expect(panel).toHaveAttribute("aria-labelledby", await tab.getAttribute("id"));
    const nextId = await tab.evaluate((el) => (el.nextElementSibling || el.parentElement.firstElementChild).id);
    await tab.focus();
    await page.keyboard.press("ArrowRight");
    await expect(tab).toHaveAttribute("id", nextId);
    await expect(tab).toBeFocused();
    await expect(panel).toHaveAttribute("id", await tab.getAttribute("aria-controls"));
  }
});
test("project tag rule saves to YAML after directory authorization", async ({ page }) => {
  await installProjectDirectory(page);
  await page.goto("/#/projects/1/build");
  await connectProjectDirectory(page);
  const tag = page.locator('[name="manifest-tag"]');
  await expect(tag).toHaveValue("{git-sha}");
  await tag.fill("release-{timestamp}");
  await page.getByRole("button", { name: "保存", exact: true }).click();
  await expect.poll(() => page.evaluate(() => window.testFiles["devingpanel.yaml"])).toContain("release-{timestamp}");
});
test("renaming preserves history and a new same-name project inherits none", async ({
  page,
}) => {
  await installProjectDirectory(page);
  await page.goto("/#/projects");
  await page.locator(".menu > summary").click();
  await expect(page.getByRole("link", { name: "详情", exact: true })).toHaveCount(0);
  await page.getByRole("link", { name: "编辑" }).click();
  await expect(page).toHaveURL(/#\/projects\/1\/basic$/);
  await connectProjectDirectory(page);
  await page.locator('[name="manifest-name"]').fill("renamed-app");
  await page.getByRole("button", { name: "保存", exact: true }).click();
  await expect(page.locator("h1")).toHaveText("renamed-app");
  await expect(page.locator('[name="path"]')).toHaveAttribute("readonly", "");
  await page.getByRole("tab", { name: "发布历史", exact: true }).click();
  await expect(page.locator("tbody tr")).toHaveCount(3);
  await page.locator('nav a[href="#/projects"]').click();
  await page.getByRole("button", { name: "新建项目", exact: true }).click();
  await page.locator('[name="name"]').fill("myapp");
  await page.locator('[data-action="project-save"]').click();
  await page.getByRole("tab", { name: "发布历史", exact: true }).click();
  await expect(page.getByText("暂无发布记录")).toBeVisible();
});
test("sample history belongs to the new project and opens its details", async ({ page }) => {
  await page.goto("/#/projects");
  await page.getByRole("button", { name: "新建项目", exact: true }).click();
  await page.locator('[name="name"]').fill("1111");
  await page.locator('[data-action="project-save"]').click();
  await page.getByRole("tab", { name: "发布历史", exact: true }).click();
  await page.getByRole("button", { name: "填充演示记录" }).click();
  await expect(page.locator("main tbody tr")).toHaveCount(3);
  await expect(page.getByText("共 3 条")).toBeVisible();
  await page.getByRole("button", { name: "详情" }).first().click();
  await expect(page.locator("#sheet")).toContainText("1111");
  await page.goto("/#/projects/1/history");
  await expect(page.locator("main tbody tr")).toHaveCount(3);
});
test("project history actually paginates, including exact page boundaries", async ({
  page,
}) => {
  await page.goto("/#/projects/1/history");
  await page.evaluate(() => {
    const original = structuredClone(history[0]);
    history.splice(0);
    for (let i = 0; i < 41; i++)
      history.push({ ...original, id: 100 + i, tag: "release-" + i });
    render();
  });
  await expect(page.locator("tbody tr")).toHaveCount(20);
  await expect(page.getByRole("button", { name: "上一页" })).toBeDisabled();
  await page.getByRole("button", { name: "下一页" }).click();
  await expect(page.locator("tbody tr")).toHaveCount(20);
  await expect(page.locator("tbody tr").first()).toContainText("release-20");
  await page.getByRole("button", { name: "下一页" }).click();
  await expect(page.locator("tbody tr")).toHaveCount(1);
  await expect(page.getByRole("button", { name: "下一页" })).toBeDisabled();
  await page.getByRole("button", { name: "上一页" }).click();
  await expect(page.locator("tbody tr")).toHaveCount(20);
});
test("custom retention one immediately warns and alert settings survive navigation", async ({
  page,
}) => {
  await page.goto("/#/settings");
  await page.locator('[name="retention"]').selectOption("custom");
  await page.locator('[name="retention-custom"]').fill("1");
  await page.locator('[name="retention-custom"]').blur();
  await expect(
    page.getByText("仅保留当前版本，该主机无法回滚到上一版本。"),
  ).toBeVisible();
  await page.getByRole("button", { name: "原型预览选项" }).click();
  await page.locator('[name="preview-stage"]').selectOption("p2");
  await page.getByRole("button", { name: "应用", exact: true }).click();
  await page.locator('.settings-nav a[href="#/settings/alerts"]').click();
  await page.locator('[name="threshold-cpu"]').fill("75");
  await page.locator('[name="threshold-cpu"]').blur();
  await page.locator('[name="threshold-memory"]').fill("80");
  await page.locator('[name="threshold-memory"]').blur();
  await page.locator('[name="alert-duration"]').selectOption("10 分钟");
  await page.locator('nav a[href="#/dashboard"]').click();
  await page.locator('nav a[href="#/settings"]').click();
  await page.locator('.settings-nav a[href="#/settings/alerts"]').click();
  await expect(page.locator('[name="threshold-cpu"]')).toHaveValue("75");
  await expect(page.locator('[name="threshold-memory"]')).toHaveValue("80");
  await expect(page.locator('[name="alert-duration"]')).toHaveValue("10 分钟");
});
