// OwenElliott/image-safety-classifier-s. Normalization and softmax are in the graph.
const ort = require('onnxruntime-web/wasm');
const fs = require('node:fs');
const path = require('node:path');
const { createHash } = require('node:crypto');
const { pathToFileURL } = require('node:url');

const SIDE = 224;
const SHA256 = 'fef443ed68ae25ed693b6fef9e456071692ed3963cff4168acb39c3de6f017e7';

// Antialiased bilinear weights for one axis, matching the model's Pillow resize.
function axis(size) {
  const step = size / SIDE, reach = Math.max(1, step);
  return Array.from({ length: SIDE }, (_, i) => {
    const mid = (i + 0.5) * step;
    const first = Math.max(0, Math.floor(mid - reach)), last = Math.min(size, Math.ceil(mid + reach));
    const weights = Float64Array.from({ length: last - first }, (_, k) => Math.max(0, 1 - Math.abs(first + k + 0.5 - mid) / reach));
    const sum = weights.reduce((a, b) => a + b, 0);
    return { first, weights: weights.map(v => v / sum) };
  });
}

// Packed RGB bytes to planar floats in 0 to 255.
function resize(rgb, w, h) {
  const rows = new Float32Array(SIDE * h * 3), out = new Float32Array(SIDE * SIDE * 3);
  axis(w).forEach(({ first, weights }, x) => {
    for (let y = 0; y < h; y++) for (let c = 0; c < 3; c++) {
      let v = 0;
      for (let k = 0, p = (y * w + first) * 3 + c; k < weights.length; k++, p += 3) v += rgb[p] * weights[k];
      rows[(y * SIDE + x) * 3 + c] = v;
    }
  });
  axis(h).forEach(({ first, weights }, y) => {
    for (let x = 0; x < SIDE; x++) for (let c = 0; c < 3; c++) {
      let v = 0;
      for (let k = 0, p = (first * SIDE + x) * 3 + c; k < weights.length; k++, p += SIDE * 3) v += rows[p] * weights[k];
      out[(c * SIDE + y) * SIDE + x] = v;
    }
  });
  return out;
}

async function load() {
  const model = fs.readFileSync(path.join(__dirname, 'model.onnx'));
  if (createHash('sha256').update(model).digest('hex') !== SHA256) throw Error('digest');
  ort.env.wasm.numThreads = 1;
  ort.env.wasm.wasmPaths = pathToFileURL(__dirname + path.sep).href;
  const session = await ort.InferenceSession.create(model, { executionProviders: ['wasm'] });
  return async (rgb, w, h) => {
    const input = new ort.Tensor('float32', resize(rgb, w, h), [1, 3, SIDE, SIDE]);
    const p = (await session.run({ [session.inputNames[0]]: input }))[session.outputNames[0]].data;
    if (p.length !== 3 || p.some(v => !Number.isFinite(v) || v < 0 || v > 1) ||
        Math.abs(p[0] + p[1] + p[2] - 1) > 0.0001) throw Error('invalid scores');
    // NSFL, NSFW, SFW
    return Math.min(1, p[0] + p[1]);
  };
}
module.exports = load;
