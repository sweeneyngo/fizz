const tf = require('@tensorflow/tfjs');
const wasm = require('@tensorflow/tfjs-backend-wasm');
const fs = require('node:fs');
const path = require('node:path');
const { createHash } = require('node:crypto');

function read(file, sha256) {
  const data = fs.readFileSync(path.join(__dirname, file));
  if (createHash('sha256').update(data).digest('hex') !== sha256) throw Error('digest');
  return data;
}

async function load() {
  wasm.setThreadsCount(1);
  wasm.setWasmPaths(__dirname + '/');
  if (!(await tf.setBackend('wasm'))) throw Error('CPU backend unavailable');
  const graph = JSON.parse(read('mobilenet_v2_mid.json', '935a537cc627402ee7303f75e59083809ab857ae99969523ba1aa726c65c8161'));
  const weights = read('mobilenet_v2_mid.bin', 'fee38f0bcbad1a223b8301c014bbf78984365aef5ab08fc3289ed4229ab67f0e');
  const model = await tf.loadGraphModel(tf.io.fromMemory({
    modelTopology: graph.modelTopology,
    weightSpecs: graph.weightsManifest[0].weights,
    weightData: weights.buffer.slice(weights.byteOffset, weights.byteOffset + weights.length),
  }));
  return (rgb, w, h) => tf.tidy(() => {
    const image = tf.tensor3d(rgb, [h, w, 3], 'int32').toFloat().div(255);
    const x = tf.image.resizeBilinear(image, [224, 224], true);
    const p = model.predict(x.expandDims()).dataSync();
    if (p.length !== 5 || p.some(v => !Number.isFinite(v) || v < 0 || v > 1) ||
        Math.abs(p.reduce((a,b) => a+b, 0) - 1) > 0.0001) throw Error('invalid scores');
    // Drawing, Hentai, Neutral, Porn, Sexy
    return Math.min(1, p[1] + p[3] + p[4]);
  });
}
module.exports = load;
