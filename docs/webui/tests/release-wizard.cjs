async function advanceRelease(page) {
  await page.locator('[data-action="deploy-step:2"]').click();
  const offlineBadge = /^(离线|Offline)$/;
  const offline = page.locator(".release-plan .target-chip").filter({ has: page.getByText(offlineBadge) });
  if (await offline.count()) {
    const adjust = page.locator('[data-action="deploy-adjust-targets"]');
    await adjust.click();
    for (const checkbox of await page.locator(".release-target-picker .target-chip").filter({ has: page.getByText(offlineBadge) }).getByRole("checkbox").all()) {
      await checkbox.uncheck();
    }
    await adjust.click();
  }
}
module.exports = { advanceRelease };
