// Renders hero.html frame by frame and writes the frames as PNGs, for img2webp (see the Makefile's hero target).
// Usage: node render.cjs <out-dir> [still-seconds]
// It freezes every CSS animation at each frame's time, so the frames do not depend on how fast the machine is.
const path = require('path');
const fs = require('fs');
const { chromium } = require(require.resolve('@playwright/test', { paths: [path.join(__dirname, '../../web')] }));

const W = 1280, H = 640, FPS = 15, SECONDS = 18;

(async () => {
  const out = process.argv[2];
  const still = process.argv[3] ? Number(process.argv[3]) : 10.4;
  fs.mkdirSync(out, { recursive: true });
  const browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: W, height: H }, deviceScaleFactor: 1 });
  await page.route(/^https?:/, (r) => r.abort()); // no network: fonts are local
  await page.goto('file://' + path.join(__dirname, 'hero.html'));
  await page.evaluate(() => document.fonts.ready);
  const missing = await page.evaluate(async () => {
    const faces = ["500 20px 'Roboto Mono'", "700 20px 'Roboto Mono'", "20px 'Instrument Serif'", "italic 20px 'Instrument Serif'"];
    await Promise.all(faces.map((f) => document.fonts.load(f)));
    return faces.filter((f) => !document.fonts.check(f));
  });
  if (missing.length) throw new Error('fonts not loaded: ' + missing.join(', '));
  const at = (ms) => page.evaluate((t) => document.getAnimations().forEach((a) => { a.pause(); a.currentTime = t; }), ms);
  const frames = FPS * SECONDS;
  for (let i = 0; i < frames; i++) {
    await at((i / FPS) * 1000);
    await page.screenshot({ path: path.join(out, `f${String(i).padStart(4, '0')}.png`) });
  }
  await at(still * 1000);
  await page.screenshot({ path: path.join(out, 'still.png') });
  await browser.close();
  console.log(`${frames} frames, ${SECONDS} s at ${FPS} fps, still at ${still} s`);
})().catch((e) => { console.error(e); process.exit(1); });
