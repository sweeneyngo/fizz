const fs = require('node:fs');
const path = require('node:path');
const dest = process.argv[2];
const model = './node_modules/nsfwjs/dist/models/mobilenet_v2_mid';
const weights = fs.readdirSync(model).filter(x=>x.startsWith('group')).sort()
  .map(file => Buffer.from(require(model + '/' + file), 'base64'));
fs.writeFileSync(path.join(dest, 'mobilenet_v2_mid.bin'), Buffer.concat(weights));
fs.writeFileSync(path.join(dest, 'mobilenet_v2_mid.json'), JSON.stringify(require(model + '/model.min.js')));
const wasm = 'node_modules/@tensorflow/tfjs-backend-wasm/dist';
for (const name of fs.readdirSync(wasm).filter(f=>f.endsWith('.wasm'))) {
  fs.copyFileSync(path.join(wasm, name), path.join(dest, name));
}
fs.copyFileSync("node_modules/nsfwjs/LICENSE", path.join(dest,"nsfwjs.LICENSE"));
fs.copyFileSync("tfjs.LICENSE", path.join(dest,"tfjs.LICENSE"));
require('esbuild').buildSync({
  entryPoints:['worker.cjs'], platform:'node', bundle:true, minify:true,
  outfile:path.join(dest,'worker.cjs'), legalComments:'external',
});
fs.writeFileSync(path.join(dest,'node.path'),process.execPath);
