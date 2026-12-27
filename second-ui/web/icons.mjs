// Draws the icons in icons/: a ring on a rounded square. Run by hand after a change.
import { writeFileSync } from "node:fs";
import { crc32, deflateSync } from "node:zlib";

const back = [0x1f, 0x29, 0x37];
const mark = [0xf9, 0xfa, 0xfb];

function png(size) {
  const rows = [];
  const half = size / 2;
  for (let y = 0; y < size; y++) {
    const row = [0]; // no filter
    for (let x = 0; x < size; x++) {
      let ring = 0, inside = 0;
      for (let sy = 0; sy < 4; sy++)
        for (let sx = 0; sx < 4; sx++) {
          const dx = x + (sx + 0.5) / 4 - half, dy = y + (sy + 0.5) / 4 - half;
          const r = Math.hypot(dx, dy) / size;
          if (r <= 0.32 && r >= 0.17) ring++;
          const corner = size * 0.22;
          if (Math.hypot(Math.max(Math.abs(dx) - half + corner, 0), Math.max(Math.abs(dy) - half + corner, 0)) <= corner) inside++;
        }
      row.push(...back.map((c, i) => Math.round(c + ((mark[i] - c) * ring) / 16)), Math.round((255 * inside) / 16));
    }
    rows.push(Buffer.from(row));
  }
  const chunk = (type, data) => {
    const body = Buffer.concat([Buffer.from(type), data]);
    const out = Buffer.alloc(8 + body.length + 4 - 4);
    out.writeUInt32BE(data.length, 0);
    body.copy(out, 4);
    out.writeUInt32BE(crc32(body), 4 + body.length);
    return out;
  };
  const head = Buffer.alloc(13);
  head.writeUInt32BE(size, 0);
  head.writeUInt32BE(size, 4);
  head.set([8, 6, 0, 0, 0], 8);
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", head),
    chunk("IDAT", deflateSync(Buffer.concat(rows))),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

const put = (name, data) => writeFileSync(new URL(`./icons/${name}`, import.meta.url), data);
for (const [name, size] of [["favicon-16x16", 16], ["favicon-32x32", 32], ["apple-touch-icon", 180], ["icon-192x192", 192], ["icon-512x512", 512]])
  put(`${name}.png`, png(size));
// An .ico may hold a PNG.
const small = png(48);
const ico = Buffer.alloc(22);
ico.set([0, 0, 1, 0, 1, 0, 48, 48, 0, 0, 1, 0, 32, 0], 0);
ico.writeUInt32LE(small.length, 14);
ico.writeUInt32LE(22, 18);
put("favicon.ico", Buffer.concat([ico, small]));
