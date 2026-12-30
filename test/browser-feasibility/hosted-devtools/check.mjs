import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {resolve} from 'node:path';
import {createRequire} from 'node:module';
import {startFixture} from './fixture.mjs';

const [source, executable, scratch, ...engines] = process.argv.slice(2).map((value, index) =>
  index < 3 ? resolve(value) : value);
const require = createRequire(new URL('../../../web/package.json', import.meta.url));
const {chromium, firefox, webkit} = require('playwright');
const {expect} = require('@playwright/test');
const playwright = {chromium, firefox, webkit};
const fixture = await startFixture(source, executable, process.env.TMPDIR ?? scratch);
try {
  for (const name of engines.length ? engines : Object.keys(playwright)) {
    const browser = await playwright[name].launch();
    try {
      await checkViewer(browser, name);
    } finally {
      await browser.close();
    }
  }
} finally {
  await fixture.close();
}

async function checkViewer(browser, name) {
  const context = await browser.newContext({ignoreHTTPSErrors: true, viewport: {width: 1440, height: 850}});
  const page = await context.newPage();
  page.setDefaultTimeout(6000);
  page.on('pageerror', error => console.error(`${name} inspector JavaScript: ${error.message}`));
  try {
    assert.equal((await context.request.get(fixture.viewer)).status(), 401);
    await context.addCookies([{name: 'hy_fixture', value: fixture.credential, url: fixture.origin,
      secure: true, httpOnly: true, sameSite: 'Strict'}]);
    const socket = page.waitForEvent('websocket', ws => ws.url() === fixture.websocket);
    assert.equal((await page.goto(fixture.viewer, {waitUntil: 'domcontentloaded'})).status(), 200);
    await socket;
    const inspector = page.frameLocator('iframe');
    const tab = label => inspector.getByRole('tab', {name: label, exact: true});
    await expect(tab('Elements')).toBeVisible();
    const captured = page.locator('img');
    await expect.poll(() => captured.evaluate(img => img.naturalWidth)).toBeGreaterThan(0);
    await expect(captured).toHaveAttribute('data-target', fixture.target);
    await expect(inspector.locator('.webkit-html-tag').filter({hasText: 'html'}).first()).toBeVisible();
    console.log(`${name} ${browser.version()}: authenticated WSS, Elements DOM and live capture image`);
    const embeddedCapture = inspector.getByRole('button', {name: 'Toggle screencast'});
    if (await embeddedCapture.count() && await embeddedCapture.getAttribute('aria-pressed') === 'true') await embeddedCapture.click();
    await checkPanels(page, inspector, tab, name);
    if (name === 'chromium') await fixture.checkAuthorization();
  } catch (error) {
    await page.screenshot({path: resolve(scratch, `${name}-failure.png`)}).catch(() => {});
    const frames = await page.frames().at(-1).locator('body').ariaSnapshot({timeout: 1500}).catch(() => '');
    console.error(frames.slice(0, 6500));
    throw error;
  } finally {
    await context.close();
    await fixture.reset();
  }
}

async function checkPanels(page, inspector, tab, name) {
  if (name === 'chromium') {
    await inspector.getByRole('treeitem', {name: /Hosted fixture/}).click();
    const color = inspector.locator('.webkit-css-property').filter({hasText: /^color$/}).first();
    await expect(color).toBeVisible();
    const value = color.locator('..').locator('.value');
    await value.click();
    await inspector.getByRole('textbox', {name: 'R in RGBA'}).fill('70');
    await inspector.getByRole('textbox', {name: 'G in RGBA'}).fill('90');
    await inspector.getByRole('textbox', {name: 'B in RGBA'}).fill('110');
    await inspector.getByRole('treeitem', {name: /Hosted fixture/}).click();
    await expect.poll(async () => (await fixture.evaluate('getComputedStyle(document.querySelector("#sample")).color'))).toBe('rgb(70, 90, 110)');
    console.log('Chromium Elements: selected fixture node and edited its CSS');
  }
  await selectTab(inspector, tab, 'Console');
  const prompt = inspector.locator('#console-prompt [contenteditable=true]');
  await consoleCommand(page, prompt, 'document.querySelector("#sample").textContent + "-via-console"');
  await expect(inspector.getByText('Hosted fixture-via-console', {exact: false}).last()).toBeVisible();
  if (name === 'chromium') {
    await extendedPanels(page, inspector, tab);
    await selectTab(inspector, tab, 'Console');
  }
  const image = page.getByRole('img', {name: 'Renderer capture'});
  const imageDigest = async () => createHash('sha256').update(await image.getAttribute('src') ?? '').digest('hex');
  const beforeNavigation = await imageDigest();
  const nextDocumentLog = inspector.locator('.console-message-text')
    .filter({hasText: /^synthetic console log: second document$/});
  await expect(nextDocumentLog).toHaveCount(0);
  await page.getByRole('button', {name: 'Next'}).click();
  await expect(page.getByText('Captured next page')).toBeVisible();
  await expect(nextDocumentLog.last()).toBeVisible();
  await expect.poll(imageDigest).not.toBe(beforeNavigation);
  await consoleCommand(page, prompt, 'document.querySelector("#sample").textContent + "-after-nav"');
  await expect(inspector.getByText('Second fixture-after-nav', {exact: false}).last()).toBeVisible();
  const reconnected = page.waitForEvent('framenavigated', frame => frame.url().includes('&restart='));
  await page.getByRole('button', {name: 'Reconnect'}).click();
  await reconnected;
  await expect(inspector.getByRole('tabpanel', {name: 'Console panel'})).toBeAttached();
  await consoleCommand(page, prompt, 'document.querySelector("#sample").textContent + "-reconnected"');
  await expect(inspector.getByText('Second fixture-reconnected', {exact: false}).last()).toBeVisible();
  const sequence = Number(await image.getAttribute('data-sequence'));
  assert(Number.isSafeInteger(sequence) && sequence > 0);
  await expect.poll(() => image.evaluate((img, baseline) => Number(img.dataset.sequence) > baseline.sequence &&
    img.dataset.target === baseline.target && img.naturalWidth > 0, {sequence, target: fixture.target})).toBe(true);
  await expect(page.getByText('Captured next page')).toBeVisible();
  console.log(`${name}: second-document Console marker and newer decoded capture on the same target after reconnect evaluation`);
}

async function consoleCommand(page, prompt, expression) {
  await prompt.click();
  await page.keyboard.insertText(expression);
  await page.keyboard.press('Enter');
}

async function selectTab(inspector, tab, label) {
  if (await tab(label).isVisible()) await tab(label).click();
  else {
    await inspector.getByRole('button', {name: 'More tabs', exact: true}).first().click();
    await inspector.getByRole('menuitem', {name: label, exact: true}).click();
  }
}

async function extendedPanels(page, inspector, tab) {
  await selectTab(inspector, tab, 'Network');
  assert.equal(await fixture.evaluate("window.requestFixture(); 'started'"), 'started');
  await inspector.getByText('response', {exact: true}).first().click();
  await inspector.getByRole('tab', {name: 'Response', exact: true}).click();
  await expect(inspector.getByText('synthetic-network-response', {exact: true})).toBeVisible();
  console.log('Chromium Network: fixture request and response body');

  await selectTab(inspector, tab, 'Sources');
  await page.keyboard.press('ControlOrMeta+p');
  await inspector.getByRole('option', {name: /^target\.js /}).click();
  const line = inspector.locator('.cm-lineNumbers .cm-gutterElement').getByText('7', {exact: true});
  await line.click();
  await fixture.evaluate("setTimeout(window.runFixture, 50); 'scheduled'");
  const resume = inspector.getByRole('button', {name: /^Resume script execution/}).first();
  await expect(resume).toBeVisible();
  await resume.click();
  await expect.poll(() => fixture.evaluate("document.querySelector('#sample').dataset.breakpoint")).toBe('synthetic-source-breakpoint');
  console.log('Chromium Sources: set line breakpoint, paused and resumed');

  await selectTab(inspector, tab, 'Application');
  const local = inspector.getByRole('treeitem', {name: 'Local storage', exact: true});
  await local.click();
  await local.press('ArrowRight');
  await inspector.getByRole('treeitem', {name: /127\.0\.0\.1/}).first().click();
  await expect(inspector.getByRole('cell', {name: 'synthetic-storage-value', exact: true})).toBeVisible();
  await fixture.checkTargetCookie();
  const cookies = inspector.getByRole('treeitem', {name: 'Cookies', exact: true});
  await cookies.click();
  await cookies.press('ArrowRight');
  await inspector.getByRole('treeitem', {name: /127\.0\.0\.1/}).last().click();
  await expect(inspector.getByRole('cell', {name: 'synthetic-cookie-value', exact: true})).toBeVisible();
  console.log('Chromium Application: owned origin local storage and cookies');

  const device = inspector.getByRole('button', {name: /^Toggle device toolbar/});
  const initialWidth = await fixture.evaluate('innerWidth');
  await device.click();
  const width = inspector.getByRole('spinbutton', {name: 'Width', exact: true});
  await width.fill('375');
  await width.press('Tab');
  await expect.poll(() => fixture.evaluate('innerWidth')).toBe(375);
  await device.click();
  await expect.poll(() => fixture.evaluate('innerWidth')).toBe(initialWidth);
  console.log('Chromium Emulation: responsive width 375 and viewport restored');

  assert.equal(await fixture.evaluate("document.querySelector('iframe').contentDocument.body.textContent"), 'Synthetic owned iframe');
  await fixture.evaluate("window.startFixtureWorker(); 'started'");
  await expect.poll(() => fixture.observed.has('worker-attached')).toBe(true);
  await expect.poll(() => fixture.evaluate("document.querySelector('#sample').dataset.worker")).toBe('synthetic-worker-result');
  console.log('Chromium descendants: same-origin frame and authorized dedicated worker');
}
