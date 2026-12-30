const fs = require('node:fs');
const path = require('node:path');
const { createHash } = require('node:crypto');
const dest = process.argv[2];
const source = 'https://huggingface.co/OwenElliott/image-safety-classifier-s/resolve/68667681a0a99593d9d1abcc70d83b6a400e6406/';
const files = [
  ['onnx/image-safety-classifier-s.onnx', 'model.onnx', 'fef443ed68ae25ed693b6fef9e456071692ed3963cff4168acb39c3de6f017e7'],
  ['LICENSE', 'model.LICENSE', '974725c4c00d30a75dad1883552348f5b264f73de6945dbd7540ffe60e84ac2a'],
  ['LICENSE-APACHE-SwiftFormer', 'swiftformer.LICENSE', '06f726d93a7dfe8d712608d54d8849fed18b5a2ef6bf6243d9811a4c671ab5a5'],
];

async function build() {
  for (const [remote, name, sha256] of files) {
    const reply = await fetch(source + remote, { signal: AbortSignal.timeout(300000) });
    if (!reply.ok) throw Error(`${name}: HTTP ${reply.status}`);
    const data = Buffer.from(await reply.arrayBuffer());
    if (createHash('sha256').update(data).digest('hex') !== sha256) throw Error(`${name}: digest`);
    fs.writeFileSync(path.join(dest, name), data);
  }
  for (const ext of ['mjs', 'wasm']) {
    const name = 'ort-wasm-simd-threaded.' + ext;
    fs.copyFileSync('node_modules/onnxruntime-web/dist/' + name, path.join(dest, name));
  }
  fs.copyFileSync('onnxruntime.LICENSE', path.join(dest, 'onnxruntime.LICENSE'));
  require('esbuild').buildSync({
    entryPoints: ['worker.cjs'], platform: 'node', bundle: true, minify: true,
    outfile: path.join(dest, 'worker.cjs'), legalComments: 'external',
  });
  fs.writeFileSync(path.join(dest, 'node.path'), process.execPath);
}
build().catch(e => { console.error(e.message); process.exitCode = 1; });
