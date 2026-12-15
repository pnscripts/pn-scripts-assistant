// make-icon.mjs: draws every icon file of the program from its three SVG
// masters in assets/icon (the mark „Орбита“, chosen by the owner 15.12.2026):
//   pn-scripts-assistant.svg        48 px and up (the ring glows)
//   pn-scripts-assistant-small.svg  24 and 32 px (no glow, a thicker ring)
//   pn-scripts-assistant-tiny.svg   16 px (only the ring and the orb)
// Writes the Linux hicolor PNGs (clients/internal/brain/desktop/icons), the
// AppImage and window PNG (assets/pn-scripts-assistant.png, 512), the Windows
// .ico (packaging/windows) and the macOS .icns (packaging/macos).
//
// Run: NODE_PATH=<dir with playwright-core> node scripts/make-icon.mjs
// Needs Google Chrome (headless, muted). Regenerating is a deliberate act;
// the files are committed and IconFilesTest checks them.
import { createRequire } from 'module';
import fs from 'fs';
import path from 'path';
import { fileURLToPath } from 'url';

const require = createRequire(import.meta.url);
const { chromium } = require('playwright-core');
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const master = (size) => path.join(root, 'assets', 'icon',
  size <= 16 ? 'pn-scripts-assistant-tiny.svg' : size <= 32 ? 'pn-scripts-assistant-small.svg' : 'pn-scripts-assistant.svg');

const browser = await chromium.launch({ executablePath: process.env.CHROME || '/usr/bin/google-chrome', headless: true,
  args: ['--mute-audio', '--disable-speech-api', '--disable-speech-synthesis-api'] });
const page = await browser.newPage({ viewport: { width: 1100, height: 1100 } });

async function png(size) {
  const svg = fs.readFileSync(master(size)).toString('base64');
  await page.setContent(`<html><body style="margin:0;background:transparent"><img id="i" width="${size}" height="${size}" src="data:image/svg+xml;base64,${svg}"></body></html>`);
  await page.waitForFunction(() => document.getElementById('i').complete);
  return page.screenshot({ clip: { x: 0, y: 0, width: size, height: size }, omitBackground: true });
}

const drawn = {};
for (const s of [16, 24, 32, 48, 64, 128, 256, 512, 1024]) drawn[s] = await png(s);
await browser.close();

const write = (rel, body) => { const p = path.join(root, rel); fs.mkdirSync(path.dirname(p), { recursive: true }); fs.writeFileSync(p, body); };

for (const s of [16, 24, 32, 48, 64, 128, 256, 512]) write(`clients/internal/brain/desktop/icons/pn-scripts-assistant-${s}.png`, drawn[s]);
write('assets/pn-scripts-assistant.png', drawn[512]);
// The favicon of the program's pages and of setup (desktop.Favicon).
write('clients/internal/brain/desktop/icons/pn-scripts-assistant.svg', fs.readFileSync(master(32)));
write('clients/internal/brain/server/assets/favicon.svg', fs.readFileSync(master(32)));

// Windows: one PNG entry per size (read since Vista); 256 is written as 0.
{
  const sizes = [256, 128, 64, 48, 32, 24, 16];
  const head = Buffer.alloc(6); head.writeUInt16LE(0, 0); head.writeUInt16LE(1, 2); head.writeUInt16LE(sizes.length, 4);
  let offset = 6 + 16 * sizes.length;
  const entries = [], bodies = [];
  for (const s of sizes) {
    const e = Buffer.alloc(16), body = drawn[s];
    e.writeUInt8(s >= 256 ? 0 : s, 0); e.writeUInt8(s >= 256 ? 0 : s, 1);
    e.writeUInt16LE(1, 4); e.writeUInt16LE(32, 6); e.writeUInt32LE(body.length, 8); e.writeUInt32LE(offset, 12);
    entries.push(e); bodies.push(body); offset += body.length;
  }
  write('packaging/windows/pn-scripts-assistant.ico', Buffer.concat([head, ...entries, ...bodies]));
}

// macOS: PNG entries by type (icp4 16, icp5 32, icp6 64, ic07 128, ic08 256,
// ic09 512, ic10 1024 = 512 at twice the density).
{
  const types = [['icp4', 16], ['icp5', 32], ['icp6', 64], ['ic07', 128], ['ic08', 256], ['ic09', 512], ['ic10', 1024]];
  const parts = types.map(([t, s]) => { const h = Buffer.alloc(8); h.write(t, 0, 'ascii'); h.writeUInt32BE(8 + drawn[s].length, 4); return Buffer.concat([h, drawn[s]]); });
  const body = Buffer.concat(parts);
  const h = Buffer.alloc(8); h.write('icns', 0, 'ascii'); h.writeUInt32BE(8 + body.length, 4);
  write('packaging/macos/pn-scripts-assistant.icns', Buffer.concat([h, body]));
}

console.log('drew the icon at', Object.keys(drawn).join(', '));
