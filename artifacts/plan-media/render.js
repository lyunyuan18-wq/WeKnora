const fs = require('fs'), path = require('path'), { execFileSync } = require('child_process');
const CHROME = 'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe';
const DIR = __dirname;
for (const f of fs.readdirSync(DIR).filter(f => f.endsWith('.svg'))) {
  const svg = fs.readFileSync(path.join(DIR, f), 'utf8');
  const w = +svg.match(/width="(\d+)"/)[1], h = +svg.match(/height="(\d+)"/)[1];
  const html = `<!doctype html><meta charset="utf-8"><style>html,body{margin:0;padding:0;background:#fff}svg{display:block}</style>${svg}`;
  const hf = path.join(DIR, f + '.html');
  fs.writeFileSync(hf, html, 'utf8');
  const out = path.join(DIR, f.replace(/\.svg$/, '.png'));
  execFileSync(CHROME, [
    '--headless=new', '--disable-gpu', '--hide-scrollbars',
    '--force-device-scale-factor=2', '--default-background-color=ffffff',
    `--window-size=${w},${h}`, `--screenshot=${out}`,
    'file:///' + hf.split(path.sep).join('/'),
  ], { stdio: 'pipe' });
  fs.unlinkSync(hf);
  console.log('rendered', f.replace(/\.svg$/, '.png'), `${w}x${h}`, fs.statSync(out).size);
}
