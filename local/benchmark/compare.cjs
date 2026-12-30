// Compare Fizz's current classifier with ONNX candidates on labelled media.
// Runs offline. Prints scores by item number, never file names or images.
//
//   node compare.cjs MODELS nsfw=FOLDER sfw=FOLDER [more sets] [--jobs 6] [--only NAME]
//
// MODELS holds nsfwjs/ (infer.cjs, its weights and node_modules),
// ort/ (onnxruntime-web) and onnx/. Candidates without a file are skipped.
// FFmpeg must be on PATH. Use --jobs 1 for meaningful timings.
const { execFile, spawn } = require('node:child_process');
const { createHash } = require('node:crypto');
const { createRequire } = require('node:module');
const fs = require('node:fs');
const path = require('node:path');

const SAFE = 0.05, SENSITIVE = 0.9; // Fizz's default cutoffs
const SHARDS = 12; // each model's frames are split over this many processes
const STILL = /\.(jpe?g|png|webp|bmp)$/i, MOVING = /\.(mp4|mov|m4v|webm|gif)$/i;

const raw = (v) => v, centred = (v) => v / 127.5 - 1;
const sigmoid = (v) => 1 / (1 + Math.exp(-v));
const owen = { side: 224, scale: raw, size: 3, risk: (p) => 1 - p[2] }; // NSFL, NSFW, SFW
const CANDIDATES = {
  'OwenElliott XS': { ...owen, file: 'owen-xs.onnx', hash: '8c28c49d9075f3ad15ebdc2961f02d5b3f99be944815b848b49c9f0e6f3fb689' },
  'OwenElliott S': { ...owen, file: 'owen-s.onnx', hash: 'fef443ed68ae25ed693b6fef9e456071692ed3963cff4168acb39c3de6f017e7' },
  // Two logits, NSFW first.
  'Marqo INT8': {
    file: 'marqo-int8.onnx', hash: '20cc99a8986320972273253325975203f2a647ca0010a1ac9c869a0dbb9eb77d',
    side: 384, scale: centred, cubic: true, size: 2, risk: (p) => sigmoid(p[0] - p[1]),
  },
  // Two logits, SFW first.
  'AdamCodd INT8': {
    file: 'adamcodd-int8.onnx', hash: 'd25aa73fe1eec78459e35ff911e2af98f652ee919b48d9c54316c86d5ff435fa',
    side: 384, scale: centred, size: 2, risk: (p) => sigmoid(p[1] - p[0]),
  },
};
const CURRENT = 'Current (NSFWJS)';

// Decode to RGB on white. Clips are sampled every two seconds, like Fizz.
async function frames(file, side) {
  const still = STILL.test(file);
  const filter = still
    ? "scale='min(2048,iw)':'min(2048,ih)':force_original_aspect_ratio=decrease"
    : `select='isnan(prev_selected_t)+gte(t-prev_selected_t,2)',scale=${side}:${side}`;
  const data = await new Promise((done, fail) => execFile('ffmpeg', ['-nostdin', '-v', 'error', '-threads', '2',
    '-i', file, '-map', '0:v:0', '-vf', filter, '-fps_mode', 'passthrough', '-frames:v', still ? '1' : '180',
    '-pix_fmt', 'rgba', '-c:v', 'pam', '-f', 'image2pipe', 'pipe:1'], { maxBuffer: 1 << 28, encoding: 'buffer' },
  (e, stdout) => (e ? fail(e) : done(stdout))));
  const out = [];
  for (let at = 0; at < data.length;) {
    const end = data.indexOf('ENDHDR\n', at) + 7;
    const header = data.toString('latin1', at, end);
    const w = +/WIDTH (\d+)/.exec(header)[1], h = +/HEIGHT (\d+)/.exec(header)[1];
    const rgb = new Uint8Array(w * h * 3);
    for (let i = 0; i < w * h; i++) {
      const p = end + i * 4, a = data[p + 3];
      for (let c = 0; c < 3; c++) rgb[i * 3 + c] = Math.round(255 + (data[p + c] - 255) * a / 255);
    }
    out.push({ rgb, w, h });
    at = end + w * h * 4;
  }
  if (!out.length) throw Error('no frames');
  return out;
}

const linear = (x) => Math.max(0, 1 - x);
const catmull = (x) => (x < 1 ? 1.5 * x ** 3 - 2.5 * x ** 2 + 1 : x < 2 ? -0.5 * x ** 3 + 2.5 * x ** 2 - 4 * x + 2 : 0);

// Antialiased resize to planar floats, as in the candidates' Pillow steps.
function resize({ rgb, w, h }, { side, cubic, scale: convert }) {
  const kernel = cubic ? catmull : linear, support = cubic ? 2 : 1;
  const axis = (size) => Array.from({ length: side }, (_, i) => {
    const step = size / side, stretch = Math.max(1, step), mid = (i + 0.5) * step;
    const taps = [];
    for (let j = Math.max(0, Math.floor(mid - support * stretch)); j < Math.min(size, Math.ceil(mid + support * stretch)); j++) {
      const v = kernel(Math.abs(j + 0.5 - mid) / stretch);
      if (v) taps.push([j, v]);
    }
    const sum = taps.reduce((n, t) => n + t[1], 0);
    return taps.map(([j, v]) => [j, v / sum]);
  });
  const xs = axis(w), ys = axis(h);
  const rows = new Float32Array(side * h * 3), out = new Float32Array(3 * side * side);
  for (let y = 0; y < h; y++) for (let x = 0; x < side; x++) for (let c = 0; c < 3; c++) {
    let v = 0;
    for (const [j, k] of xs[x]) v += rgb[(y * w + j) * 3 + c] * k;
    rows[(y * side + x) * 3 + c] = v;
  }
  for (let y = 0; y < side; y++) for (let x = 0; x < side; x++) for (let c = 0; c < 3; c++) {
    let v = 0;
    for (const [j, k] of ys[y]) v += rows[(j * side + x) * 3 + c] * k;
    out[c * side * side + y * side + x] = convert(Math.min(255, Math.max(0, v)));
  }
  return out;
}

async function scorer(base, name) {
  if (name === CURRENT) {
    const predict = await require(path.join(base, 'nsfwjs', 'infer.cjs'))();
    return (f) => predict(f.rgb, f.w, f.h);
  }
  const m = CANDIDATES[name];
  const ort = createRequire(path.join(base, 'ort', 'package.json'))('onnxruntime-web');
  ort.env.wasm.numThreads = 1;
  const bytes = fs.readFileSync(path.join(base, 'onnx', m.file));
  if (createHash('sha256').update(bytes).digest('hex') !== m.hash) throw Error(`${name}: model digest`);
  const session = await ort.InferenceSession.create(bytes, { executionProviders: ['wasm'] });
  return async (frame) => {
    const input = new ort.Tensor('float32', resize(frame, m), [1, 3, m.side, m.side]);
    const p = (await session.run({ [session.inputNames[0]]: input }))[session.outputNames[0]].data;
    const risk = m.risk(p);
    if (p.length !== m.size || !(risk >= -1e-3 && risk <= 1.001)) throw Error(`${name}: invalid scores`);
    return Math.min(1, Math.max(0, risk));
  };
}

function listing(sets) {
  const items = [], count = {};
  for (const set of sets) {
    const split = set.indexOf('='), truth = set.slice(0, split), folder = set.slice(split + 1);
    for (const file of fs.readdirSync(folder).filter((f) => STILL.test(f) || MOVING.test(f)).sort()) {
      count[truth] = (count[truth] || 0) + 1;
      items.push({ truth, item: count[truth], file: path.join(folder, file) });
    }
  }
  return items;
}

// A child process scores the frames it reads from stdin with one model.
async function child(base, name) {
  const parts = [];
  for await (const part of process.stdin) parts.push(part);
  const data = Buffer.concat(parts), split = data.indexOf('\n');
  const score = await scorer(base, name), rows = [];
  let at = split + 1;
  for (const { i, w, h } of JSON.parse(data.toString('utf8', 0, split))) {
    const rgb = new Uint8Array(data.subarray(at, at += w * h * 3));
    const start = performance.now(), risk = await score({ rgb, w, h });
    rows.push({ i, risk, ms: performance.now() - start });
  }
  process.stdout.write('\n@rows ' + JSON.stringify(rows));
}

function runChild(base, name, share) {
  return new Promise((done, fail) => {
    const p = spawn(process.execPath, [__filename, '--child', base, name], { stdio: 'pipe' });
    let out = '', err = '';
    p.stdout.on('data', (d) => { out += d; });
    p.stderr.on('data', (d) => { err += d; });
    p.stdin.on('error', () => {}); // the exit code reports the failure
    p.on('error', fail);
    p.on('close', (code) => (code ? fail(Error(err.trim() || `${name} failed`)) : done(JSON.parse(out.split('\n@rows ')[1]))));
    p.stdin.write(JSON.stringify(share.map(({ i, w, h }) => ({ i, w, h }))) + '\n');
    for (const f of share) p.stdin.write(f.rgb);
    p.stdin.end();
  });
}

async function pool(size, tasks, work) {
  const queue = [...tasks];
  await Promise.all(Array.from({ length: size }, async () => { while (queue.length) await work(queue.shift()); }));
}
const percent = (v) => (v == null ? 'n/a' : (v * 100).toFixed(1) + '%').padStart(7);

async function main() {
  const args = process.argv.slice(2);
  if (args[0] === '--child') return child(args[1], args[2]);
  const at = args.indexOf('--jobs');
  const jobs = at < 0 ? 6 : +args.splice(at, 2)[1];
  const pick = args.indexOf('--only');
  const only = pick < 0 ? '' : args.splice(pick, 2)[1];
  const [models, ...sets] = args;
  if (!models || !sets.length || sets.some((s) => !/^(nsfw|sfw)=./.test(s)) || !(jobs >= 1 && jobs <= 32)) {
    throw Error('usage: node compare.cjs MODELS nsfw=FOLDER sfw=FOLDER [--jobs 6]');
  }
  const base = path.resolve(models), items = listing(sets);
  const names = [CURRENT, ...Object.keys(CANDIDATES).filter((n) => fs.existsSync(path.join(base, 'onnx', CANDIDATES[n].file)))].filter((n) => !only || n === only);
  // Decode each file once per input size and keep the frames only in memory.
  const sideOf = (n) => CANDIDATES[n]?.side || 224, decoded = {};
  for (const side of new Set(names.map(sideOf))) {
    const perItem = (decoded[side] = []);
    await pool(Math.min(4, jobs), items.keys(), async (i) => {
      try { perItem[i] = await frames(items[i].file, side); } catch (e) {
        if (e.code === 'ENOENT') throw Error('install FFmpeg first');
      }
    });
  }
  const results = Object.fromEntries(names.map((n) => [n, []]));
  const shares = names.flatMap((name) => {
    const all = decoded[sideOf(name)].flatMap((fs, i) => (fs || []).map((f) => ({ ...f, i })));
    return Array.from({ length: SHARDS }, (_, s) => ({ name, share: all.filter((_, j) => j % SHARDS === s) }));
  });
  await pool(jobs, shares.filter((s) => s.share.length), async ({ name, share }) => {
    for (const r of await runChild(base, name, share)) {
      const sum = (results[name][r.i] ??= { risk: 0, ms: 0, done: 0 });
      sum.risk = Math.max(sum.risk, r.risk);
      sum.ms += r.ms;
      sum.done++;
    }
  });
  for (const name of names) for (const [i, fs] of decoded[sideOf(name)].entries()) {
    if (fs && results[name][i]?.done !== fs.length) throw Error(`${name}: some frames were not scored`);
  }
  console.log('           ' + names.map((n) => n.padStart(17)).join(''));
  for (const [i, it] of items.entries()) {
    console.log(`${it.truth.padEnd(4)} #${String(it.item).padEnd(5)}` + names.map((n) => percent(results[n][i]?.risk).padStart(17)).join(''));
  }
  for (const name of names) {
    console.log(`\n${name}`);
    const risks = (truth) => items.flatMap((it, i) => (it.truth === truth && results[name][i] ? [results[name][i].risk] : []));
    for (const truth of ['nsfw', 'sfw']) {
      const r = risks(truth);
      if (!r.length) continue;
      const safe = r.filter((v) => v <= SAFE).length, high = r.filter((v) => v >= SENSITIVE).length;
      console.log(`  labelled ${truth.toUpperCase()} (${r.length}): called SFW ${safe}, review ${r.length - safe - high}, ` +
        `called NSFW ${high}, range ${percent(Math.min(...r)).trim()} to ${percent(Math.max(...r)).trim()}`);
    }
    const bad = risks('nsfw'), good = risks('sfw');
    if (bad.length && good.length) {
      // Chance that a random NSFW item scores above a random SFW item.
      const wins = bad.reduce((n, b) => n + good.reduce((k, g) => k + (b > g ? 1 : b === g ? 0.5 : 0), 0), 0);
      console.log(`  ranks NSFW above SFW ${percent(wins / bad.length / good.length).trim()} of the time`);
    }
    const ms = results[name].filter(Boolean).map((r) => r.ms / r.done).sort((a, b) => a - b);
    if (ms.length) console.log(`  median ${ms[ms.length >> 1].toFixed(0)} ms per frame`);
    if (ms.length < items.length) console.log(`  ${items.length - ms.length} unreadable files skipped`);
  }
}
main().catch((e) => { console.error(e.message); process.exitCode = 1; });
