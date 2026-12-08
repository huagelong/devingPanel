async function advanceRelease(page) {
  await page.locator('[data-action="deploy-step:2"]').click();
  await page.locator('[data-action="deploy-step:3"]').click();
}
module.exports = { advanceRelease };
