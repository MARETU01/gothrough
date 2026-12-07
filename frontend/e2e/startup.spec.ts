import { expect, test } from '@playwright/test';

test('checks access while the initial language is loading', async ({ page }) => {
  let releaseDictionary!: () => void;
  const dictionary = new Promise<void>(resolve => { releaseDictionary = resolve; });
  let dictionaryRequested = false;
  let accessChecks = 0;
  await page.route(/\/src\/i18n\/locales\/zh-CN\.json(?:\?|$)/, async route => {
    dictionaryRequested = true;
    await dictionary;
    await route.continue();
  });
  page.on('request', request => {
    if (new URL(request.url()).pathname === '/api/auth/status') accessChecks++;
  });

  try {
    const status = page.waitForResponse('**/api/auth/status');
    await page.goto('/', { waitUntil: 'commit' });
    expect((await status).ok()).toBe(true);
    await expect.poll(() => dictionaryRequested).toBe(true);
  } finally {
    releaseDictionary();
  }

  await expect(page.getByLabel('访问口令', { exact: true })).toBeVisible();
  expect(accessChecks).toBe(1);
});
