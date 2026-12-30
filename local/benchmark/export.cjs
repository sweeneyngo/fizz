// Copy labelled originals from Immich into private folders for compare.cjs.
// Never changes Immich: it only lists tags, searches and downloads.
//
//   node export.cjs IMMICH_URL OUTPUT_FOLDER [--limit 100] [--sfw-album ID]
//
// The API key is typed at a hidden prompt. It needs exactly tag.read,
// asset.read and asset.download, and broader keys are refused.
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');

const NEED = ['tag.read', 'asset.read', 'asset.download'];
const MAX = 128 << 20; // Fizz's media limit
const UUID = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i;
const TYPES = {
  'image/jpeg': 'jpg', 'image/png': 'png', 'image/webp': 'webp', 'image/bmp': 'bmp',
  'image/gif': 'gif', 'video/mp4': 'mp4', 'video/quicktime': 'mov', 'video/webm': 'webm',
};

function options(argv) {
  const usage = Error('usage: node export.cjs IMMICH_URL OUTPUT_FOLDER [--limit 100] [--sfw-album ID]');
  const [site, folder, ...rest] = argv;
  if (!site || !folder) throw usage;
  const o = { limit: 100, album: '', out: path.resolve(folder) };
  for (let i = 0; i < rest.length; i += 2) {
    if (rest[i] === '--limit' && /^[1-9]\d{0,3}$/.test(rest[i + 1] || '')) o.limit = +rest[i + 1];
    else if (rest[i] === '--sfw-album' && UUID.test(rest[i + 1] || '')) o.album = rest[i + 1];
    else throw usage;
  }
  const url = new URL(site);
  const local = /^(localhost|127\.\d+\.\d+\.\d+|\[::1\])$/.test(url.hostname);
  const lan = /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)[\d.]+$/.test(url.hostname);
  if (url.username || url.password) throw Error('Leave credentials out of the URL.');
  if (url.protocol !== 'https:' && !(url.protocol === 'http:' && (local || lan))) {
    throw Error('Use HTTPS, or HTTP with an address on your own network.');
  }
  if (url.protocol === 'http:' && !local) console.log('Note: HTTP sends the key unencrypted over your network.');
  o.api = url.origin + '/api';
  return o;
}

// Private media must never land in a Git checkout or mix with other files.
function checkFolder(out) {
  for (let dir = out; ; dir = path.dirname(dir)) {
    if (fs.existsSync(path.join(dir, '.git'))) throw Error('Choose a folder outside any Git repository.');
    if (dir === path.dirname(dir)) break;
  }
  if (fs.existsSync(out) && fs.readdirSync(out).length) throw Error('Choose a new or empty folder.');
}

function askKey() {
  const input = process.stdin;
  return new Promise((resolve, reject) => {
    let key = '';
    const hidden = input.isTTY;
    if (hidden) {
      process.stdout.write('Immich API key (hidden): ');
      input.setRawMode(true);
    }
    const finish = (error) => {
      if (hidden) {
        input.setRawMode(false);
        process.stdout.write('\n');
      }
      input.pause();
      input.removeAllListeners('data');
      input.removeAllListeners('end');
      if (error) reject(error);
      else if (!/^[\x21-\x7e]+$/.test(key)) reject(Error('No valid key entered.'));
      else resolve(key);
    };
    input.setEncoding('utf8');
    input.on('end', () => finish());
    input.on('data', (text) => {
      for (const c of text) {
        if (c === '\r' || c === '\n') return finish();
        if (c === '\u0003') return finish(Error('Cancelled.'));
        if (c === '\u007f' || c === '\b') key = key.slice(0, -1);
        else key += c;
      }
    });
  });
}

function client(api, key) {
  return async (route, body) => {
    let res;
    try {
      res = await fetch(api + route, {
        method: body ? 'POST' : 'GET',
        headers: { 'x-api-key': key, ...(body && { 'Content-Type': 'application/json' }) },
        body: body && JSON.stringify(body),
        redirect: 'error', // never forward the key to another address
        signal: AbortSignal.timeout(300000),
      });
    } catch {
      throw Error('Couldn’t reach Immich, or it redirected. Check the URL.');
    }
    if (res.status === 401) throw Error('Immich rejected the key.');
    if (res.status === 403) throw Error(`The key lacks a permission. It needs ${NEED.join(', ')}.`);
    if (!res.ok) throw Error(`Immich returned ${res.status}.`);
    return res;
  };
}

async function find(call, filter, limit) {
  const found = [];
  for (let page = 1; page && found.length < limit;) {
    const { assets } = await (await call('/search/metadata', { ...filter, page, size: 250 })).json();
    found.push(...assets.items.filter((a) => UUID.test(a.id) && !a.isTrashed && !a.isOffline));
    page = Number(assets.nextPage) || 0;
  }
  return found.slice(0, limit);
}

async function download(call, asset) {
  const res = await call(`/assets/${asset.id}/original`);
  const parts = [];
  let size = 0;
  for await (const part of res.body) {
    size += part.length;
    if (size > MAX) throw Error('too large');
    parts.push(part);
  }
  const data = Buffer.concat(parts);
  if (createHash('sha1').update(data).digest('base64') !== asset.checksum) throw Error('checksum mismatch');
  return data;
}

async function main() {
  const o = options(process.argv.slice(2));
  checkFolder(o.out);
  const call = client(o.api, await askKey());

  const { permissions } = await (await call('/api-keys/me')).json();
  const extra = permissions.filter((p) => !NEED.includes(p));
  const missing = NEED.filter((p) => !permissions.includes(p));
  if (extra.length || missing.length) {
    throw Error(`Create a key with only ${NEED.join(', ')}. ` +
      (extra.length ? 'This one allows more.' : `This one lacks ${missing.join(', ')}.`));
  }

  const tags = await (await call('/tags')).json();
  const tagged = async (label) => {
    const tag = tags.find((t) => t.value.toUpperCase() === label);
    return tag ? find(call, { tagIds: [tag.id] }, o.limit) : [];
  };
  const nsfw = await tagged('NSFW');
  const sfw = await tagged('SFW');
  if (o.album) sfw.push(...await find(call, { albumIds: [o.album] }, o.limit));
  const both = new Set(nsfw.map((a) => a.id));
  const sets = { nsfw, sfw: [...new Map(sfw.map((a) => [a.id, a])).values()].filter((a) => !both.has(a.id)).slice(0, o.limit) };

  for (const [name, assets] of Object.entries(sets)) {
    const folder = path.join(o.out, name);
    fs.mkdirSync(folder, { recursive: true, mode: 0o700 });
    let saved = 0;
    const skipped = {};
    for (const asset of assets) {
      const ext = TYPES[asset.originalMimeType];
      try {
        if (!ext) throw Error('unsupported type');
        const data = await download(call, asset);
        fs.writeFileSync(path.join(folder, `${String(saved + 1).padStart(4, '0')}.${ext}`), data, { mode: 0o600, flag: 'wx' });
        saved++;
      } catch (e) {
        skipped[e.message] = (skipped[e.message] || 0) + 1;
      }
    }
    const reasons = Object.entries(skipped).map(([why, n]) => `${n} skipped: ${why}`);
    console.log([`${name.toUpperCase()}: ${saved} saved`, ...reasons].join(', '));
  }
  console.log('Nothing in Immich changed. Delete the export folder and the key when you’re done.');
}
main().catch((e) => { console.error(e.message); process.exitCode = 1; });
