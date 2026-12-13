import { expect, test, type Page } from '@playwright/test';
import { readFile } from 'node:fs/promises';

async function navigate(page: Page, path: string) {
  const toggle = page.getByRole('button', { name: /展开导航菜单|Open navigation menu/ });
  if (await toggle.isVisible()) await toggle.click();
  await page.locator(`.navigation a[href="${path}"]`).click();
}

async function showTools(page: Page) {
  const toggle = page.getByRole('button', { name: '展开导航菜单' });
  if (await toggle.isVisible()) await toggle.click();
}

test.beforeEach(async ({ page }) => {
  await page.goto('/');
  await page.getByLabel('访问口令', { exact: true }).fill('e2e-only-password');
  await page.getByRole('button', { name: '解锁空间' }).click();
  await expect(page.getByRole('heading', { name: 'GoThrough', exact: true })).toBeVisible();
});

test('requires a new deletion confirmation after another session replaces the file', { tag: '@desktop-only' }, async ({ page, request }) => {
  const name = 'delete-confirmation-' + Date.now() + '.txt';
  const fileURL = '/api/files/' + encodeURIComponent(name);
  const upload = await page.request.post('/api/upload/init', { data: { filename: name, total_size: 0 } });
  expect(upload.ok()).toBe(true);
  const { session_id } = await upload.json();
  expect((await page.request.post('/api/upload/complete', { data: { session_id } })).ok()).toBe(true);
  await navigate(page, '/files');
  await page.getByRole('searchbox').fill(name);
  const remove = page.getByRole('button', { name: '删除 ' + name, exact: true });
  const confirm = page.getByRole('button', { name: '确认删除 ' + name, exact: true });
  await remove.click();
  await expect(confirm).toBeVisible();

  expect((await request.post('/api/auth/login', { data: { password: 'e2e-only-password' } })).ok()).toBe(true);
  const preview = await request.get(fileURL + '?preview=info');
  expect(preview.ok()).toBe(true);
  const { version } = await preview.json();
  expect((await request.put(fileURL, { data: { version, text: 'replacement' } })).ok()).toBe(true);

  const conflict = page.waitForResponse(response => response.url().endsWith('/api/batch-delete'));
  await confirm.click();
  expect((await (await conflict).json()).results).toMatchObject([{ path: name, deleted: false, code: 'SELECTION_CHANGED' }]);
  await expect(page.getByRole('alert')).toContainText('重新选择并确认');
  await expect(confirm).toHaveCount(0);
  expect(await (await request.get(fileURL)).text()).toBe('replacement');

  await remove.click();
  const deleted = page.waitForResponse(response => response.url().endsWith('/api/batch-delete'));
  await confirm.click();
  expect((await (await deleted).json()).results).toEqual([{ path: name, deleted: true }]);
  expect((await request.get(fileURL)).status()).toBe(404);
});

test('navigation works with touch widths, keyboard dismissal, and English text', async ({ page }) => {
  for (const width of [320, 768, 1280]) {
    await page.setViewportSize({ width, height: 640 });
    const toggle = page.getByRole('button', { name: '展开导航菜单' });
    if (width <= 768) {
      await toggle.click();
      await expect(page.locator('.navigation a[href="/files"]')).toBeVisible();
      const language = page.getByRole('combobox', { name: '界面语言' });
      if (width === 320 && await language.evaluate(element => getComputedStyle(element).appearance === 'base-select')) {
        await language.click();
        await expect.poll(() => language.evaluate(element => element.matches(':open'))).toBe(true);
        await page.keyboard.press('Escape');
        await expect.poll(() => language.evaluate(element => element.matches(':open'))).toBe(false);
        await expect(language).toBeFocused();
        await expect(page.locator('.navigation a[href="/files"]')).toBeVisible();
      }
      await page.keyboard.press('Escape');
      await expect(toggle).toBeFocused();
      await expect(page.locator('.navigation a[href="/files"]')).toBeHidden();
    } else await expect(page.locator('.navigation a[href="/files"]')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  }
  await page.setViewportSize({ width: 320, height: 480 });
  await showTools(page);
  await page.getByRole('combobox', { name: '界面语言' }).selectOption('en');
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  const toggle = page.getByRole('button', { name: 'Open navigation menu' });
  if (await toggle.isVisible()) await toggle.click();
  await expect(page.locator('.navigation a[href="/clipboard"]')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('aligns the page frame and feature headings when switching routes', async ({ page }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole('combobox', { name: '界面语言' }).selectOption('en');
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');

  const measureLayout = () => page.getByRole('main').evaluate(main => {
    const frame = main.firstElementChild!.getBoundingClientRect();
    const title = main.querySelector('h1')!.getBoundingClientRect();
    return {
      topGap: frame.top + scrollY - document.querySelector('.navigation')!.getBoundingClientRect().height,
      titleInset: title.top - frame.top,
      width: frame.width,
      fits: document.documentElement.scrollWidth <= innerWidth,
    };
  });

  for (const [width, height] of [[1440, 900], [768, 900], [667, 375], [320, 568]]) {
    await page.setViewportSize({ width, height });
    await navigate(page, '/');
    await expect(page.getByRole('heading', { level: 1, name: 'GoThrough' })).toBeVisible();
    const home = await measureLayout();

    await navigate(page, '/upload');
    await expect(page.getByRole('heading', { level: 1, name: 'Upload files' })).toBeVisible();
    const upload = await measureLayout();

    await navigate(page, '/files');
    await expect(page.getByRole('heading', { level: 1, name: 'Uploaded files' })).toBeVisible();
    const files = await measureLayout();

    await navigate(page, '/clipboard');
    await expect(page.getByRole('heading', { level: 1, name: 'Shared clipboard' })).toBeVisible();
    const clipboard = await measureLayout();

    for (const feature of [upload, files, clipboard]) {
      expect(feature.topGap).toBeCloseTo(home.topGap);
      expect(feature.titleInset).toBeCloseTo(upload.titleInset);
      expect(feature.fits).toBe(true);
    }
    expect(clipboard.width).toBeCloseTo(upload.width);
    if (width === 1440) expect(files.width).toBeGreaterThan(upload.width);
    else expect(files.width).toBeCloseTo(upload.width);
  }
});

test('uploads, previews, edits, and downloads a file, then publishes clipboard text', async ({ page }, testInfo) => {
  // Resizing WebKit and capturing both language layouts can exceed the default timeout.
  test.setTimeout(60_000);
  const name = `文件 with spaces-${testInfo.project.name}-${Date.now()}.txt`;
  await navigate(page, '/upload');
  await page.getByLabel('上传文件', { exact: true }).setInputFiles({ name, mimeType: 'text/plain', buffer: Buffer.from('original text') });
  await page.getByRole('button', { name: '开始上传', exact: true }).click();
  await expect(page.getByText('上传成功', { exact: true })).toBeVisible();
  await navigate(page, '/files');
  await page.getByRole('searchbox').fill(name);
  const row = page.locator('tbody tr').filter({ hasText: name });
  await expect(row).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const downloadButton = row.getByRole('link', { name: `下载 ${name}`, exact: true });
  for (const language of ['zh-CN', 'en']) {
    await showTools(page);
    await page.getByRole('combobox', { name: /界面语言|Interface language/ }).selectOption(language);
    const toggle = page.getByRole('button', { name: language === 'en' ? 'Close navigation menu' : '收起导航菜单', exact: true });
    if (await toggle.isVisible()) await page.keyboard.press('Escape');
    for (const width of [320, 600, 768, 1024, 1025, 1280]) {
      await page.setViewportSize({ width, height: 844 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      expect(await row.evaluate(element => getComputedStyle(element).display)).toBe(width === 1280 ? 'table-row' : 'grid');
      for (const action of await row.locator('[data-slot="button"]').all()) {
        if (!(await action.isVisible())) continue;
        const bounds = await action.boundingBox();
        expect(bounds!.x).toBeGreaterThanOrEqual(0);
        expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(width);
      }
      await row.getByRole('button', { name: (language === 'en' ? 'Delete ' : '删除 ') + name, exact: true }).click();
      const confirmation = row.getByRole('button', { name: (language === 'en' ? 'Confirm deletion of ' : '确认删除 ') + name, exact: true });
      await expect(confirmation).toBeVisible();
      const bounds = await confirmation.boundingBox();
      expect(bounds!.x).toBeGreaterThanOrEqual(0);
      expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(width);
      if ((language === 'zh-CN' && width === 768) || (language === 'en' && [320, 1025, 1280].includes(width))) {
        await page.screenshot({ path: testInfo.outputPath('file-layout-' + language + '-' + width + '.png'), fullPage: true });
      }
      await row.getByRole('button', { name: language === 'en' ? 'Cancel' : '取消', exact: true }).click();
    }
  }
  await page.getByRole('combobox', { name: /界面语言|Interface language/ }).selectOption('zh-CN');
  await downloadButton.scrollIntoViewIfNeeded();
  await expect(downloadButton).toBeInViewport();
  await row.getByRole('button', { name: `预览 ${name}`, exact: true }).click();
  const dialog = page.getByRole('tabpanel');
  await expect(dialog.getByText('original text', { exact: true })).toBeVisible();
  await dialog.getByRole('button', { name: '编辑', exact: true }).click();
  await dialog.getByLabel('文件内容').fill('edited text');
  await dialog.getByRole('button', { name: '保存', exact: true }).click();
  await expect(dialog.getByText('文件已保存', { exact: true })).toBeVisible();
  await dialog.getByRole('button', { name: '关闭', exact: true }).click();
  const downloading = page.waitForEvent('download');
  await downloadButton.click();
  const download = await downloading;
  expect(await readFile((await download.path())!, 'utf8')).toBe('edited text');
  const deletion = page.waitForResponse(response => response.url().endsWith('/api/batch-delete') && response.request().method() === 'POST');
  await row.getByRole('button', { name: '删除 ' + name, exact: true }).click();
  await row.getByRole('button', { name: '确认删除 ' + name, exact: true }).click();
  expect((await (await deletion).json()).results).toEqual([{ path: name, deleted: true }]);
  await expect(row).toHaveCount(0);
  // Simulate a browser that does not expose the Clipboard API before the page renders.
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined }));
  await navigate(page, '/clipboard');
  const text = `Shared from ${testInfo.project.name} ${Date.now()}`;
  await page.getByLabel('输入或粘贴文本', { exact: true }).fill(text);
  await page.getByRole('button', { name: '发布', exact: true }).click();
  await expect(page.locator('.clipboard-entry pre').filter({ hasText: text })).toBeVisible();
  await page.getByRole('button', { name: '手动复制记录 1', exact: true }).click();
  await expect(page.locator('#clipboard-manual-text')).toHaveValue(text);
});

test('fits file and clipboard controls in compact layouts', async ({ page }) => {
  for (const language of ['zh-CN', 'en']) {
    await page.setViewportSize({ width: 1280, height: 844 });
    await page.getByRole('combobox', { name: /界面语言|Interface language/ }).selectOption(language);
    await expect(page.locator('html')).toHaveAttribute('lang', language);
    await page.locator('.navigation a[href="/files"]').click();
    const diskToggle = page.locator('.files-disk-toggle');
    const meter = page.locator('.files-disk-meter');
    await expect(meter).toBeVisible();
    for (const [width, height] of [[320, 568], [667, 375]]) {
      await page.setViewportSize({ width, height });
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      await expect(diskToggle).toHaveAttribute('aria-expanded', 'false');
      await expect(meter).toBeHidden();
      expect(await page.getByRole('searchbox').evaluate(element => element.getBoundingClientRect().bottom + scrollY)).toBeLessThan(height);
      await diskToggle.click();
      await expect(meter).toBeVisible();
      await diskToggle.click();
    }
    await page.setViewportSize({ width: 1280, height: 844 });
    await page.locator('.navigation a[href="/clipboard"]').click();
    await expect(page.locator('#clipboard-image')).toBeEnabled();
    for (const [width, height] of [[320, 568], [360, 640], [667, 375], [768, 1024]]) {
      await page.setViewportSize({ width, height });
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    }
  }
});

test('keeps navigation and the upload queue available if a page module fails', { tag: '@desktop-only' }, async ({ page }, testInfo) => {
  let releaseChunk!: () => void;
  const holdChunk = new Promise<void>(resolve => { releaseChunk = resolve; });
  let releasePage!: () => void;
  const holdPage = new Promise<void>(resolve => { releasePage = resolve; });
  let chunkStarted = false;
  await page.route('**/api/upload/chunk?*', async route => {
    chunkStarted = true;
    await holdChunk;
    await route.continue().catch(() => {});
  });
  await page.route(url => url.pathname.endsWith('/src/pages/Files/FilesPage.tsx'), async route => {
    await holdPage;
    await route.abort().catch(() => {});
  });
  const panelWidth = () => page.locator('main > .content-container').evaluate(element => element.getBoundingClientRect().width);
  const name = `route-error-${testInfo.project.name}-${Date.now()}.txt`;
  try {
    await navigate(page, '/upload');
    await page.getByLabel('上传文件', { exact: true }).setInputFiles({ name, mimeType: 'text/plain', buffer: Buffer.from('continue in background') });
    await page.getByRole('button', { name: '开始上传', exact: true }).click();
    await expect.poll(() => chunkStarted).toBe(true);
    const uploadWidth = await panelWidth();
    await navigate(page, '/files');
    await expect(page.getByText('正在加载页面…')).toBeVisible();
    const loadingWidth = await panelWidth();
    expect(loadingWidth).toBeGreaterThan(uploadWidth);
    releasePage();
    await expect(page.getByRole('alert')).toContainText('此页面加载失败');
    expect(await panelWidth()).toBeCloseTo(loadingWidth);
    await expect(page.getByRole('navigation', { name: '主导航' })).toBeVisible();
    await navigate(page, '/upload');
    await expect(page.getByRole('button', { name: '全部暂停', exact: true })).toBeVisible();
    releaseChunk();
    await expect(page.getByText('上传成功', { exact: true })).toBeVisible();
  } finally {
    releasePage();
    releaseChunk();
  }
});

test('resumes the same upload after unlocking and skips chunks already stored', async ({ page }, testInfo) => {
  const name = `resume-${testInfo.project.name}-${Date.now()}.txt`;
  const content = Buffer.from('stored before the response');
  let chunkRequests = 0;
  let initRequests = 0;
  page.on('request', request => {
    if (new URL(request.url()).pathname === '/api/upload/init') initRequests++;
  });
  await page.route('**/api/upload/chunk?*', async route => {
    if (++chunkRequests !== 1) return route.continue();
    // WebKit interception does not retain the body of Blob uploads.
    const response = await route.fetch({ postData: content });
    expect(response.status()).toBe(200);
    await route.fulfill({ status: 401, json: { code: 'AUTH_REQUIRED' } });
  });
  await navigate(page, '/upload');
  await page.getByLabel('上传文件', { exact: true }).setInputFiles({ name, mimeType: 'text/plain', buffer: content });
  await page.getByRole('button', { name: '开始上传', exact: true }).click();
  await expect(page.getByText('上传队列已保留，重新解锁后可继续上传。')).toBeVisible();
  await page.getByLabel('访问口令', { exact: true }).fill('e2e-only-password');
  const status = page.waitForResponse(response => new URL(response.url()).pathname.startsWith('/api/upload/status/'));
  await page.getByRole('button', { name: '解锁空间' }).click();
  expect((await (await status).json()).received_chunks).toEqual([0]);
  await expect(page.getByText('上传成功', { exact: true })).toBeVisible();
  expect(initRequests).toBe(1);
  expect(chunkRequests).toBe(1);
});

test('repairs a missing chunk within the original upload session', { tag: '@desktop-only' }, async ({ page }, testInfo) => {
  const name = `repair-${testInfo.project.name}-${Date.now()}.txt`;
  const sessions: string[] = [];
  let initRequests = 0;
  page.on('request', request => {
    if (new URL(request.url()).pathname === '/api/upload/init') initRequests++;
  });
  await page.route('**/api/upload/chunk?*', async route => {
    const url = new URL(route.request().url());
    sessions.push(url.searchParams.get('session_id')!);
    if (sessions.length === 1) await route.fulfill({ json: { received: 1 } });
    else await route.continue();
  });
  await navigate(page, '/upload');
  await page.getByLabel('上传文件', { exact: true }).setInputFiles({ name, mimeType: 'text/plain', buffer: Buffer.from('stored on repair') });
  const rejection = page.waitForResponse(response => new URL(response.url()).pathname === '/api/upload/complete' && response.status() === 400);
  await page.getByRole('button', { name: '开始上传', exact: true }).click();
  expect(await (await rejection).json()).toMatchObject({ code: 'MISSING_CHUNKS', missing_chunks: [0] });
  await expect(page.getByText('上传成功', { exact: true })).toBeVisible();
  expect(initRequests).toBe(1);
  expect(sessions).toEqual([sessions[0], sessions[0]]);
});

test('keeps active transfers when logout is cancelled and cleans them after confirmation', { tag: '@desktop-only' }, async ({ page, request }) => {
  let release!: () => void;
  let started = false;
  const gate = new Promise<void>(resolve => { release = resolve; });
  await page.route('**/api/upload/chunk?*', async route => { started = true; await gate; await route.abort().catch(() => {}); });
  try {
    await navigate(page, '/upload');
    await page.getByLabel('上传文件', { exact: true }).setInputFiles({ name: 'pending.txt', mimeType: 'text/plain', buffer: Buffer.from('pending') });
    const initialized = page.waitForResponse(response => new URL(response.url()).pathname === '/api/upload/init');
    await page.getByRole('button', { name: '开始上传', exact: true }).click();
    const { session_id } = await (await initialized).json();
    const status = `/api/upload/status/${session_id}`;
    await expect.poll(() => started).toBe(true);
    await navigate(page, '/');
    await showTools(page);
    await page.getByRole('button', { name: '锁定退出', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: '确认锁定退出？' });
    await expect(dialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(page.getByRole('heading', { name: 'GoThrough', exact: true })).toBeVisible();
    expect((await page.request.get(status)).status()).toBe(200);
    await page.getByRole('button', { name: '锁定退出', exact: true }).click();
    await dialog.getByRole('button', { name: '中断上传并退出', exact: true }).click();
    await expect(page.getByLabel('访问口令', { exact: true })).toBeVisible();
    expect((await page.request.get(status)).status()).toBe(401);
    expect((await request.post('/api/auth/login', { data: { password: 'e2e-only-password' } })).ok()).toBe(true);
    await expect.poll(async () => (await request.get(status)).status()).toBe(404);
  } finally { release(); }
});

test('cleans an upload even when its initialization response arrives after logout', { tag: '@desktop-only' }, async ({ page, request }) => {
  let release!: () => void;
  let sessionID = '';
  const gate = new Promise<void>(resolve => { release = resolve; });
  await page.route('**/api/upload/init', async route => {
    const response = await route.fetch();
    if (response.ok()) sessionID = (await response.json()).session_id;
    await gate;
    await route.fulfill({ response });
  });
  try {
    await navigate(page, '/upload');
    await page.getByLabel('上传文件', { exact: true }).setInputFiles({ name: 'late-init.txt', mimeType: 'text/plain', buffer: Buffer.from('late') });
    await page.getByRole('button', { name: '开始上传', exact: true }).click();
    await expect.poll(() => sessionID).not.toBe('');
    await showTools(page);
    await page.getByRole('button', { name: '锁定退出', exact: true }).click();
    await page.getByRole('button', { name: '中断上传并退出', exact: true }).click();
    await expect(page.getByLabel('访问口令', { exact: true })).toBeVisible();
    expect((await request.post('/api/auth/login', { data: { password: 'e2e-only-password' } })).ok()).toBe(true);
    await expect.poll(async () => (await request.get(`/api/upload/status/${sessionID}`)).status()).toBe(404);
    const response = page.waitForResponse(result => new URL(result.url()).pathname === '/api/upload/init');
    release();
    expect((await response).status()).toBe(200);
    await expect(page.getByLabel('访问口令', { exact: true })).toBeVisible();
  } finally { release(); }
});

test('opens files from the explorer and keeps independent drafts across tabs', async ({ page }, testInfo) => {
  const directory = `workspace-${testInfo.project.name}-${Date.now()}`;
  const first = directory + '/first.txt';
  const second = directory + '/second.txt';
  for (const relative_path of [first, second]) {
    const init = await page.request.post('/api/upload/init', { data: { filename: relative_path.split('/').at(-1), relative_path, total_size: 0 } });
    expect(init.ok()).toBe(true);
    const { session_id } = await init.json();
    expect((await page.request.post('/api/upload/complete', { data: { session_id } })).ok()).toBe(true);
  }
  await navigate(page, '/files');
  const explorer = page.getByRole('navigation', { name: '资源管理器' });
  const toggle = page.getByRole('button', { name: '资源管理器', exact: true });
  const folder = explorer.getByRole('button', { name: '展开文件夹 ' + directory, exact: true });
  await expect(page.getByRole('tab', { name: '文件列表', exact: true })).toBeVisible();
  if (await toggle.isVisible()) await toggle.click();
  await folder.click();
  await explorer.getByRole('button', { name: '在标签中打开 ' + first, exact: true }).click();
  const firstPanel = page.getByRole('tabpanel', { name: first });
  await firstPanel.getByRole('button', { name: '编辑', exact: true }).click();
  await firstPanel.getByLabel('文件内容').fill('first draft');

  if (await toggle.isVisible()) await toggle.click();
  await explorer.getByRole('button', { name: '在标签中打开 ' + second, exact: true }).click();
  const secondPanel = page.getByRole('tabpanel', { name: second });
  await secondPanel.getByRole('button', { name: '编辑', exact: true }).click();
  await secondPanel.getByLabel('文件内容').fill('second draft');
  const firstTab = page.getByRole('tab', { name: first, exact: true });
  const secondTab = page.getByRole('tab', { name: second, exact: true });
  await secondTab.focus();
  await page.keyboard.press('ArrowLeft');
  await expect(firstTab).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(firstPanel.getByLabel('文件内容')).toHaveValue('first draft');
  await expect(page.getByRole('tab')).toHaveCount(3);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

  await page.getByRole('button', { name: '关闭标签 ' + second, exact: true }).click();
  await page.getByRole('button', { name: '继续编辑' }).click();
  await secondTab.click();
  await expect(secondPanel.getByLabel('文件内容')).toHaveValue('second draft');
  await page.getByRole('button', { name: '关闭标签 ' + second, exact: true }).click();
  await page.getByRole('button', { name: '放弃修改' }).click();
  await expect(secondTab).toHaveCount(0);
  await expect(firstPanel.getByLabel('文件内容')).toHaveValue('first draft');
  await page.getByRole('tab', { name: '文件列表', exact: true }).click();
  await navigate(page, '/clipboard');
  await expect(page.getByRole('button', { name: '放弃修改' })).toBeVisible();
  await page.getByRole('button', { name: '继续编辑' }).click();
  await firstTab.click();
  await expect(firstPanel.getByLabel('文件内容')).toHaveValue('first draft');
});

test('browses server-side directory pages and searches full paths', { tag: '@desktop-only' }, async ({ page }, testInfo) => {
  const directory = `paged-${testInfo.project.name}-${Date.now()}`;
  for (let index = 0; index < 25; index++) {
    const filename = `file-${String(index).padStart(2, '0')}.txt`;
    const init = await page.request.post('/api/upload/init', { data: { filename, relative_path: `${directory}/${filename}`, total_size: 0 } });
    expect(init.ok()).toBe(true);
    const { session_id } = await init.json();
    expect((await page.request.post('/api/upload/complete', { data: { session_id } })).ok()).toBe(true);
  }
  await navigate(page, '/files');
  await page.getByRole('button', { name: `打开文件夹 ${directory}`, exact: true }).click();
  await expect(page.locator('tbody tr')).toHaveCount(20);
  await page.getByRole('combobox', { name: '文件排序' }).selectOption('name_asc');
  await expect(page.locator('tbody tr').first()).toContainText('file-00.txt');
  await page.getByRole('button', { name: '下一页', exact: true }).click();
  await expect(page.locator('tbody tr')).toHaveCount(5);
  await expect(page.locator('tbody tr').first()).toContainText('file-20.txt');
  const response = page.waitForResponse(response => response.url().includes('view=browser') && response.url().includes('q=file-24') && response.status() === 200);
  await page.getByRole('searchbox').fill('file-24');
  const result = await (await response).json();
  expect(result.files.length).toBeLessThanOrEqual(20);
  await expect(page.locator('tbody tr').filter({ hasText: `${directory}/file-24.txt` })).toBeVisible();
  await page.getByRole('searchbox').fill('');
  await expect(page.locator('tbody tr')).toHaveCount(20);
});

test('selects files and folders, downloads a ZIP, and confirms bulk deletion', async ({ page }, testInfo) => {
  const directory = `bulk-${testInfo.project.name}-${Date.now()}`;
  const loose = directory + '-loose.txt';
  for (const relative_path of [`${directory}/inside.txt`, loose]) {
    const init = await page.request.post('/api/upload/init', { data: { filename: relative_path.split('/').at(-1), relative_path, total_size: 0 } });
    expect(init.ok()).toBe(true);
    const { session_id } = await init.json();
    expect((await page.request.post('/api/upload/complete', { data: { session_id } })).ok()).toBe(true);
  }
  await navigate(page, '/files');
  const folderLink = page.getByRole('link', { name: `下载文件夹 ${directory}`, exact: true });
  await expect(folderLink).toHaveAttribute('href', '/api/batch-download?path=' + directory);
  const folderDownloading = page.waitForEvent('download');
  await folderLink.click();
  const folderDownload = await folderDownloading;
  expect(folderDownload.suggestedFilename()).toBe('files.zip');
  const folderZip = await readFile((await folderDownload.path())!);
  expect(folderZip.includes(Buffer.from(directory + '/inside.txt'))).toBe(true);
  expect(folderZip.includes(Buffer.from(loose))).toBe(false);
  await page.getByRole('checkbox', { name: `选择 ${directory}`, exact: true }).check();
  await page.getByRole('checkbox', { name: `选择 ${loose}`, exact: true }).check();
  await expect(page.getByText('已选 2 项', { exact: true })).toBeVisible();
  const downloading = page.waitForEvent('download');
  await page.getByRole('link', { name: '下载 ZIP', exact: true }).click();
  const download = await downloading;
  expect(download.suggestedFilename()).toBe('files.zip');
  const zip = await readFile((await download.path())!);
  expect(zip.subarray(0, 2).toString()).toBe('PK');
  expect(zip.includes(Buffer.from(directory + '/inside.txt'))).toBe(true);
  expect(zip.includes(Buffer.from(loose))).toBe(true);
  await page.getByRole('button', { name: '删除所选', exact: true }).click();
  await expect(page.getByRole('group', { name: '确认删除所选的 2 项？' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: '删除所选', exact: true })).toBeFocused();
  await showTools(page);
  await page.getByRole('combobox', { name: '界面语言' }).selectOption('en');
  const toggle = page.getByRole('button', { name: 'Close navigation menu' });
  if (await toggle.isVisible()) await page.keyboard.press('Escape');
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible();
  for (const [width, height] of [[320, 480], [768, 640], [1280, 800], [844, 390]]) {
    await page.setViewportSize({ width, height });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    if (width === 320 || width === 1280) await page.screenshot({ path: testInfo.outputPath(`bulk-${width}.png`), fullPage: true });
  }
  await page.setViewportSize({ width: 320, height: 480 });
  await page.getByRole('button', { name: 'Delete selected', exact: true }).click();
  const confirmation = page.getByRole('group', { name: 'Delete the 2 selected items?' });
  await expect(confirmation).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const deleted = page.waitForResponse(response => response.url().endsWith('/api/batch-delete') && response.request().method() === 'POST');
  let resume!: () => void;
  const pending = new Promise<void>(resolve => { resume = resolve; });
  await page.route('**/api/batch-delete', async route => { await pending; await route.continue(); });
  try {
    await confirmation.getByRole('button').first().click();
    await expect(page.getByText(/Large folders may take a while/)).toBeVisible();
    const stop = page.getByRole('button', { name: 'Stop deletion', exact: true });
    for (const [width, height] of [[320, 480], [768, 640], [1280, 800], [844, 390]]) {
      await page.setViewportSize({ width, height });
      await expect(stop).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      const bounds = await stop.boundingBox();
      expect(bounds!.x).toBeGreaterThanOrEqual(0);
      expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(width);
      if (width === 320 || width === 768) await page.screenshot({ path: testInfo.outputPath(`deleting-${width}.png`), fullPage: true });
    }
  } finally {
    resume();
  }
  expect((await (await deleted).json()).results.every((result: { deleted: boolean }) => result.deleted)).toBe(true);
  await expect(page.getByText('Deleted 2 items', { exact: true })).toBeVisible();
  await expect(page.getByText('0 selected', { exact: true })).toBeVisible();
  await expect(page.getByRole('checkbox', { name: `Select ${directory}`, exact: true })).toHaveCount(0);
});

test('creates empty folders and edits, renames and moves text files', async ({ page }) => {
  const folder = '项目-' + Date.now();
  const original = folder + '.txt';
  const renamed = folder + '.md';
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const dialog = page.getByRole('dialog');
  await navigate(page, '/files');
  await button('新建文件夹').click();
  await dialog.getByRole('textbox').fill(folder);
  await button('创建').click();
  await expect(button('打开文件夹 ' + folder)).toBeVisible();
  await button('新建文本文件').click();
  await dialog.getByRole('textbox').fill(original);
  await button('创建').click();
  const editor = page.getByLabel('文件内容', { exact: true });
  await editor.fill('Hello GoThrough');
  await page.getByRole('tab', { name: '文件列表' }).click();
  await button('重命名 ' + original).click();
  await expect(dialog.getByText('请先保存或关闭相关文件的未保存草稿。')).toBeVisible();
  await page.keyboard.press('Escape');
  await page.getByRole('tab', { name: original }).click();
  await expect(editor).toHaveValue('Hello GoThrough');
  await button('保存').click();
  await expect(page.getByText('文件已保存', { exact: true })).toBeVisible();
  await page.getByRole('tab', { name: '文件列表' }).click();
  await button('重命名 ' + original).click();
  await dialog.getByRole('textbox').fill(folder);
  await button('重命名').click();
  await expect(dialog.getByText('同名文件或文件夹已存在，或该名称正在上传。')).toBeVisible();
  await dialog.getByRole('textbox').fill(renamed);
  await button('重命名').click();
  await button('移动 ' + renamed).click();
  await dialog.getByRole('button', { name: folder, exact: true }).click();
  await button('移动到此处').click();
  await expect(page.getByRole('tab', { name: folder + '/' + renamed })).toBeVisible();
  await button('打开文件夹 ' + folder).click();
  await expect(button(renamed)).toBeVisible();
  await page.reload();
  await button(renamed).click();
  await expect(page.getByText('Hello GoThrough', { exact: true })).toBeVisible();
  await expect(page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).resolves.toBe(true);
});
