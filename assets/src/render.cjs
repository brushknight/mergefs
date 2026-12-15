// Renders hero.html frame by frame at 2x and writes the frames as PNGs (see the Makefile's hero target).
// Usage: node render.cjs <out-dir> [fps] [still-seconds...]
// Each frame is set with window.at(seconds), so the frames do not depend on how fast the machine is.
const path = require('path');
const fs = require('fs');
const { chromium } = require(require.resolve('@playwright/test', { paths: [path.join(__dirname, '../../web')] }));

const W = 1280, H = 640, SECONDS = 12;
const web = path.join(__dirname, '../../web/src');
const read = (p) => fs.readFileSync(path.join(web, p), 'utf8');

(async () => {
  const out = process.argv[2];
  const fps = Number(process.argv[3] || 30);
  const stills = process.argv.slice(4).map(Number);
  fs.mkdirSync(out, { recursive: true });
  const browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: W, height: H }, deviceScaleFactor: 2 });
  await page.route(/^https?:/, (r) => r.abort()); // no network: the font is local
  await page.goto('file://' + path.join(__dirname, 'hero.html'));
  await page.evaluate(({ ssd, nas, fast, safe }) => {
    const fit = (svg) => svg.replace(/width="[\d.]+" height="[\d.]+"/, 'width="220"');
    document.querySelector('[data-art=ssd]').innerHTML = fit(ssd);
    document.querySelector('[data-art=nas]').innerHTML = fit(nas);
    const small = (s) => s.replace('width="20" height="20"', 'width="16" height="16"');
    icon.fast = small(fast);
    icon.safe = small(safe);
  }, { ssd: read('art/ssd.svg'), nas: read('art/nas.svg'), fast: read('icons/fast.svg'), safe: read('icons/safe.svg') });
  await page.evaluate(() => document.fonts.load("600 20px Urbanist"));
  if (!(await page.evaluate(() => document.fonts.check("600 20px Urbanist")))) throw new Error('Urbanist not loaded');
  const shot = async (t, file) => {
    await page.evaluate((s) => window.at(s), t);
    await page.screenshot({ path: path.join(out, file) });
  };
  const frames = Math.round(fps * SECONDS);
  for (let i = 0; i < frames; i++) await shot(i / fps, `f${String(i).padStart(4, '0')}.png`);
  for (const s of stills) await shot(s, `still-${s}.png`);
  await browser.close();
  console.log(`${frames} frames, ${SECONDS} s at ${fps} fps, ${W * 2}x${H * 2}`);
})().catch((e) => { console.error(e); process.exit(1); });
