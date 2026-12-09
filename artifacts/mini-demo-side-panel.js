const puppeteer = require('puppeteer-core');
const fs = require('fs');

const BASE = 'http://localhost:18080';
const OUT = 'D:/workspace/WeKnora/artifacts/';
const sleep = (ms) => new Promise((x) => setTimeout(x, ms));

(async () => {
  const browser = await puppeteer.launch({
    executablePath: 'C:/Program Files/Google/Chrome/Application/chrome.exe',
    headless: 'new', args: ['--no-sandbox', '--disable-gpu'],
  });
  const page = await browser.newPage();
  await page.setViewport({ width: 1600, height: 950 });
  const errs = [];
  page.on('pageerror', (e) => errs.push('pageerror: ' + e.message));

  await page.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  await page.evaluate(async () => {
    const resp = await fetch('/api/login', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: 'li' }),
    });
    const d = await resp.json();
    localStorage.setItem('mini_token', d.token);
  });
  await page.reload({ waitUntil: 'networkidle2' });
  await sleep(1000);

  // 维基问答提问
  await page.evaluate(() => {
    const radios = Array.from(document.querySelectorAll('.t-radio-button'));
    const w = radios.find((r) => r.textContent.includes('维基问答'));
    if (w) w.click();
  });
  await sleep(300);
  await page.type('.chat-input textarea', '北京住宿上限是多少?');
  await page.keyboard.press('Enter');
  // 等待答案(带引用)出现
  await page.waitForFunction(() => document.querySelectorAll('.cite-chip').length > 0, { timeout: 60000 });
  await sleep(500);

  // 点击引用 chip → 右侧应滑出 Wiki 页面板
  await page.evaluate(() => document.querySelector('.cite-chip').click());
  await page.waitForFunction(() => {
    const p = document.querySelector('.side-panel.open');
    return p && p.querySelector('.side-panel-body .markdown');
  }, { timeout: 15000 });
  await sleep(600);
  const wikiState = await page.evaluate(() => {
    const p = document.querySelector('.side-panel.open');
    return {
      open: !!p,
      title: (p.querySelector('.side-panel-title') || {}).textContent || '',
      hasSummary: !!p.querySelector('.wiki-summary'),
      sources: p.querySelectorAll('.wiki-source-row').length,
    };
  });
  console.log('WIKI_PANEL', JSON.stringify(wikiState));
  await page.screenshot({ path: OUT + 'mini-demo-panel-wiki.png' });

  // 面板内点「打开原文」→ 切到文档视图
  await page.evaluate(() => {
    const b = Array.from(document.querySelectorAll('.side-panel button')).find((x) => x.textContent.includes('打开原文'));
    if (b) b.click();
  });
  await page.waitForFunction(() => {
    const p = document.querySelector('.side-panel.open');
    return p && p.querySelector('.panel-content');
  }, { timeout: 15000 });
  await sleep(600);
  const docState = await page.evaluate(() => {
    const p = document.querySelector('.side-panel.open');
    return {
      title: (p.querySelector('.side-panel-title') || {}).textContent || '',
      meta: (p.querySelector('.cite-meta') || {}).textContent || '',
      contentLen: ((p.querySelector('.panel-content') || {}).textContent || '').length,
      hasMark: !!p.querySelector('#cite-mark'),
    };
  });
  console.log('DOC_PANEL', JSON.stringify(docState));
  await page.screenshot({ path: OUT + 'mini-demo-panel-doc.png' });

  // 关闭面板
  await page.evaluate(() => document.querySelector('.side-panel-close').click());
  await sleep(500);
  const closed = await page.evaluate(() => !document.querySelector('.side-panel.open'));
  console.log('CLOSED', closed);

  // 快速问答引用 → 文档面板带高亮
  await page.evaluate(() => {
    const radios = Array.from(document.querySelectorAll('.t-radio-button'));
    const q = radios.find((r) => r.textContent.includes('快速问答'));
    if (q) q.click();
  });
  await sleep(300);
  const chipsBefore = await page.evaluate(() => document.querySelectorAll('.msg-ai .cite-chip').length);
  await page.type('.chat-input textarea', '北京住宿上限是多少?');
  await page.keyboard.press('Enter');
  await page.waitForFunction((n) => document.querySelectorAll('.msg-ai .cite-chip').length > n, { timeout: 60000 }, chipsBefore);
  await sleep(500);
  await page.evaluate(() => {
    const chips = Array.from(document.querySelectorAll('.msg-ai .cite-chip'));
    chips[chips.length - 1].click();
  });
  await page.waitForFunction(() => {
    const p = document.querySelector('.side-panel.open');
    return p && p.querySelector('.panel-content');
  }, { timeout: 15000 });
  await sleep(600);
  const quickState = await page.evaluate(() => {
    const p = document.querySelector('.side-panel.open');
    return {
      title: (p.querySelector('.side-panel-title') || {}).textContent || '',
      hasMark: !!p.querySelector('#cite-mark'),
      markText: (p.querySelector('#cite-mark') || { textContent: '' }).textContent.slice(0, 40),
    };
  });
  console.log('QUICK_PANEL', JSON.stringify(quickState));
  await page.screenshot({ path: OUT + 'mini-demo-panel-quick.png' });

  console.log('pageerrors:', JSON.stringify(errs));
  await browser.close();
})().catch((e) => { console.error('FAILED', e.message); process.exit(1); });
