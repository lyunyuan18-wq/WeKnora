const puppeteer = require('puppeteer-core');

const OUT = 'D:/workspace/WeKnora/artifacts/';
const BASE = 'http://localhost:18080';

async function token(user) {
  const r = await fetch(BASE + '/api/login', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ user_id: user }),
  });
  return (await r.json()).token;
}

(async () => {
  const browser = await puppeteer.launch({
    executablePath: 'C:/Program Files/Google/Chrome/Application/chrome.exe',
    headless: 'new', args: ['--no-sandbox', '--disable-gpu'],
  });
  const page = await browser.newPage();
  await page.setViewport({ width: 1440, height: 900 });
  const errs = [];
  page.on('console', (m) => { if (m.type() === 'error') errs.push(m.text()); });
  page.on('pageerror', (e) => errs.push('pageerror: ' + e.message));

  const loginAs = async (user) => {
    const t = await token(user);
    await page.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
    await page.evaluate((tk) => { localStorage.setItem('mini_token', tk); }, t);
    await page.reload({ waitUntil: 'networkidle2' });
    await new Promise((r) => setTimeout(r, 1200));
  };

  // 1) 员工视角:问答 + 引用
  await loginAs('li');
  await page.type('.chat-input textarea', '北京住宿上限是多少?');
  await page.keyboard.press('Enter');
  await new Promise((r) => setTimeout(r, 15000));
  await page.screenshot({ path: OUT + 'mini-demo-chat-answer.png' });

  // 2) 管理员视角:文档管理
  await loginAs('admin');
  await page.evaluate(() => {
    const items = document.querySelectorAll('.menu-item');
    if (items[1]) items[1].click();
  });
  await new Promise((r) => setTimeout(r, 2000));
  await page.screenshot({ path: OUT + 'mini-demo-docs.png' });

  // 3) 财务视角:Wiki 两个读者范围页
  await loginAs('wang');
  await page.evaluate(() => {
    const items = document.querySelectorAll('.menu-item');
    if (items[2]) items[2].click();
  });
  await new Promise((r) => setTimeout(r, 1500));
  await page.evaluate(() => {
    const item = document.querySelector('.wiki-item');
    if (item) item.click();
  });
  await new Promise((r) => setTimeout(r, 2000));
  await page.screenshot({ path: OUT + 'mini-demo-wiki.png' });

  console.log('console errors:', JSON.stringify(errs.slice(0, 8)));
  await browser.close();
})().catch((e) => { console.error('FAILED', e.message); process.exit(1); });
