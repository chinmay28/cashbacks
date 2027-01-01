// Builds the unpacked extension into dist/.
//   node build.mjs
import { build } from "esbuild";
import { copyFile, mkdir, rm, writeFile } from "node:fs/promises";
import { deflateSync } from "node:zlib";

const out = "dist";
await rm(out, { recursive: true, force: true });
await mkdir(`${out}/icons`, { recursive: true });

await build({
  entryPoints: {
    background: "src/background.ts",
    content: "src/content.ts",
    options: "src/options.ts",
    popup: "src/popup.ts",
  },
  outdir: out,
  bundle: true,
  format: "iife",
  target: "chrome116",
  sourcemap: false,
  minify: false, // kept readable so the loaded code can be inspected
  legalComments: "none",
  logLevel: "info",
});

for (const f of ["manifest.json", "src/options.html", "src/popup.html", "src/ui.css"]) {
  await copyFile(f, `${out}/${f.replace(/^src\//, "")}`);
}

// ---- icons: a rounded green square with a white ring, drawn here so that
// the repository carries no binary files ----

function crc32(buf) {
  let c = ~0;
  for (const b of buf) {
    c ^= b;
    for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (0xedb88320 & -(c & 1));
  }
  return ~c >>> 0;
}

function chunk(type, data) {
  const head = Buffer.alloc(8);
  head.writeUInt32BE(data.length, 0);
  head.write(type, 4, "ascii");
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(Buffer.concat([head.subarray(4), data])), 0);
  return Buffer.concat([head, data, crc]);
}

function icon(size) {
  const raw = Buffer.alloc((size * 4 + 1) * size);
  const r = size * 0.22; // corner radius
  const c = (size - 1) / 2;
  const outer = size * 0.3;
  const inner = size * 0.17;
  for (let y = 0; y < size; y++) {
    const row = y * (size * 4 + 1);
    raw[row] = 0; // filter: none
    for (let x = 0; x < size; x++) {
      const dx = Math.max(r - x - 0.5, x + 0.5 - (size - r), 0);
      const dy = Math.max(r - y - 0.5, y + 0.5 - (size - r), 0);
      const inside = dx * dx + dy * dy <= r * r;
      const d = Math.hypot(x - c, y - c);
      const ring = d <= outer && d >= inner;
      const px = row + 1 + x * 4;
      const [R, G, B] = ring ? [255, 255, 255] : [26, 127, 75];
      raw[px] = R;
      raw[px + 1] = G;
      raw[px + 2] = B;
      raw[px + 3] = inside ? 255 : 0;
    }
  }
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(size, 0);
  ihdr.writeUInt32BE(size, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 6; // RGBA
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(raw)),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

for (const size of [16, 48, 128]) {
  await writeFile(`${out}/icons/icon${size}.png`, icon(size));
}
console.log(`built ${out}/`);
