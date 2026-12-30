// Private stdin/stdout protocol. Accept only bounded RGB frames, never paths.
const fs = require('node:fs');
const load = require('./infer.cjs');

function read(size) {
  const b = Buffer.allocUnsafe(size);
  for (let offset = 0; offset < size;) {
    const n = fs.readSync(0, b, offset, size - offset);
    if (!n) process.exit(0);
    offset += n;
  }
  return b;
}

async function serve() {
  const predict = await load();
  await predict(new Uint8Array(3), 1, 1);
  fs.writeSync(1, 'READY\n');
  for (;;) {
    const header = read(8);
    const w = header.readUInt32BE(0), h = header.readUInt32BE(4);
    if (!w || !h || w > 2048 || h > 2048) throw Error('invalid frame');
    const score = await predict(read(w * h * 3), w, h);
    const reply = Buffer.alloc(8);
    reply.writeDoubleBE(score);
    fs.writeSync(1, reply);
  }
}
serve().catch(() => process.exit(1));
