const puppeteer = require('puppeteer-core');

const BASE = 'http://localhost:18080';
const sleep = (ms) => new Promise((x) => setTimeout(x, ms));

(async () => {
  const browser = await puppeteer.launch({
    executablePath: 'C:/Program Files/Google/Chrome/Application/chrome.exe',
    headless: 'new', args: ['--no-sandbox', '--disable-gpu'],
  });
  const page = await browser.newPage();
  await page.setViewport({ width: 1440, height: 900 });
  const errs = [];
  page.on('pageerror', (e) => errs.push('pageerror: ' + e.message));

  await page.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  await page.evaluate(async () => {
    const resp = await fetch('/api/login', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: 'admin' }),
    });
    const d = await resp.json();
    localStorage.setItem('mini_token', d.token);
  });
  await page.reload({ waitUntil: 'networkidle2' });
  await sleep(1200);

  // 文档页 → 上传文档
  await page.evaluate(() => {
    const items = document.querySelectorAll('.menu-item');
    if (items[1]) items[1].click();
  });
  await sleep(800);
  await page.evaluate(() => {
    const b = Array.from(document.querySelectorAll('button')).find((x) => x.textContent.includes('上传文档'));
    if (b) b.click();
  });
  await sleep(800);

  // 添加一行授权
  await page.evaluate(() => {
    const b = Array.from(document.querySelectorAll('.t-dialog button')).find((x) => x.textContent.includes('添加一行'));
    if (b) b.click();
  });
  await sleep(500);

  // 第二行的类型下拉 → 选「部门」
  const rowInfo = () => page.evaluate(() => {
    const rows = Array.from(document.querySelectorAll('.t-dialog .grant-row'));
    return rows.map((r) => Array.from(r.querySelectorAll('.t-select')).map((s) => {
      const v = s.querySelector('.t-select__single, .t-input__inner');
      return v ? (v.value || v.textContent.trim()) : s.textContent.trim();
    }));
  });

  async function pickType(rowIdx, label) {
    await page.evaluate((idx) => {
      const rows = Array.from(document.querySelectorAll('.t-dialog .grant-row'));
      const sel = rows[idx].querySelectorAll('.t-select')[0];
      sel.querySelector('.t-input, input').click();
    }, rowIdx);
    await sleep(500);
    await page.evaluate((text) => {
      const opt = Array.from(document.querySelectorAll('.t-select-option')).find((o) => o.textContent.trim() === text && o.offsetParent);
      if (opt) opt.click();
    }, label);
    await sleep(500);
  }

  await pickType(1, '部门');
  const afterDept = await rowInfo();

  await pickType(1, '角色');
  const afterRole = await rowInfo();

  await pickType(1, '用户');
  const afterUser = await rowInfo();

  console.log('DEPT ', JSON.stringify(afterDept));
  console.log('ROLE ', JSON.stringify(afterRole));
  console.log('USER ', JSON.stringify(afterUser));
  await page.screenshot({ path: 'D:/workspace/WeKnora/artifacts/mini-demo-grant-select.png' });
  console.log('pageerrors:', JSON.stringify(errs));
  await browser.close();
})().catch((e) => { console.error('FAILED', e.message); process.exit(1); });
