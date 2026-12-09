const puppeteer = require('puppeteer-core');

(async () => {
  const browser = await puppeteer.launch({
    executablePath: 'C:/Program Files/Google/Chrome/Application/chrome.exe',
    headless: 'new', args: ['--no-sandbox', '--disable-gpu'],
  });
  const page = await browser.newPage();
  page.on('console', (m) => console.log('[console]', m.type(), m.text().slice(0, 200)));
  page.on('pageerror', (e) => console.log('[pageerror]', e.message));
  page.on('requestfailed', (r) => console.log('[reqfail]', r.url(), r.failure() && r.failure().errorText));
  page.on('response', (r) => { if (r.url().includes('/api/')) console.log('[resp]', r.status(), r.url()); });

  await page.goto('http://localhost:18080/', { waitUntil: 'networkidle2' });
  await new Promise((r) => setTimeout(r, 1500));

  const result = await page.evaluate(async () => {
    const t = localStorage.getItem('mini_token');
    const t0 = Date.now();
    try {
      const resp = await fetch('/api/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + t },
        body: JSON.stringify({ question: '北京住宿上限是多少?', mode: 'quick' }),
      });
      const data = await resp.json();
      return { ok: true, status: resp.status, ms: Date.now() - t0, head: (data.answer_md || '').slice(0, 80), meta: data.meta };
    } catch (e) {
      return { ok: false, error: String(e), ms: Date.now() - t0 };
    }
  });
  console.log('RESULT', JSON.stringify(result, null, 1));
  await browser.close();
})().catch((e) => { console.error('FAILED', e.message); process.exit(1); });
