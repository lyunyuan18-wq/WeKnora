const puppeteer = require('puppeteer-core');
const path = require('path');

const OUT = 'D:/workspace/WeKnora/artifacts/';
const BASE = 'http://localhost:18080';

(async () => {
  const browser = await puppeteer.launch({
    executablePath: 'C:/Program Files/Google/Chrome/Application/chrome.exe',
    headless: 'new', args: ['--no-sandbox', '--disable-gpu'],
  });
  const page = await browser.newPage();
  await page.setViewport({ width: 1440, height: 900 });
  const errs = [];
  page.on('pageerror', (e) => errs.push('pageerror: ' + e.message));

  // 登录管理员
  await page.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  const r = await page.evaluate(async () => {
    const resp = await fetch('/api/login', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: 'admin' }),
    });
    const d = await resp.json();
    localStorage.setItem('mini_token', d.token);
    return d.token;
  });
  await page.reload({ waitUntil: 'networkidle2' });
  await new Promise((x) => setTimeout(x, 1200));

  // 打开文档页并点「上传文档」
  await page.evaluate(() => {
    const items = document.querySelectorAll('.menu-item');
    if (items[1]) items[1].click();
  });
  await new Promise((x) => setTimeout(x, 1200));
  await page.evaluate(() => {
    const btns = Array.from(document.querySelectorAll('button'));
    const b = btns.find((x) => x.textContent.includes('上传文档'));
    if (b) b.click();
  });
  await new Promise((x) => setTimeout(x, 1200));

  // 选文件 → 标题应自动取文件名、生效日期默认当天
  const input = await page.$('input[type=file]');
  await input.uploadFile(path.resolve('D:/workspace/WeKnora/mini-demo/seed/data/财务审核手册.md'));
  await new Promise((x) => setTimeout(x, 800));

  const state = await page.evaluate(() => {
    const inputs = Array.from(document.querySelectorAll('.t-dialog input'));
    const texts = Array.from(document.querySelectorAll('.t-dialog input')).map((i) => i.value);
    return {
      inputs: texts,
      hasLevelSelect: !!Array.from(document.querySelectorAll('.t-dialog label'))
        .find((l) => l.textContent.trim() === '密级'),
      hint: (document.querySelector('.derived-hint') || {}).textContent || '',
    };
  });
  console.log('STATE', JSON.stringify(state));
  await page.screenshot({ path: OUT + 'mini-demo-upload-dialog.png' });
  console.log('pageerrors:', JSON.stringify(errs));
  await browser.close();
})().catch((e) => { console.error('FAILED', e.message); process.exit(1); });
