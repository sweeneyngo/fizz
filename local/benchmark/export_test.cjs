// Runs export.cjs against a fake Immich on loopback. No real media or keys.
const assert = require('node:assert');
const { spawn } = require('node:child_process');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');

const uuid = (n) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const NEED = ['tag.read', 'asset.read', 'asset.download'];
const KEY = 'fake-test-key';
const asset = (n, extra) => ({
  id: uuid(n), originalMimeType: 'image/png', isTrashed: false, isOffline: false,
  checksum: createHash('sha1').update('media ' + n).digest('base64'), ...extra,
});

async function run(t, { permissions = NEED, redirect = false, args = [], out } = {}) {
  const seen = [];
  const sets = {
    [uuid(901)]: [asset(1), asset(2), asset(3, { originalMimeType: 'image/heic' }), asset(4, { checksum: 'wrong' }), asset(5, { isTrashed: true })],
    [uuid(902)]: [asset(1), asset(6)],
    [uuid(903)]: [asset(6), asset(7)],
  };
  const server = http.createServer(async (req, res) => {
    let body = '';
    for await (const part of req) body += part;
    seen.push(`${req.method} ${req.url}`);
    const send = (v) => res.setHeader('Content-Type', 'application/json').end(JSON.stringify(v));
    if (redirect) return res.writeHead(302, { Location: 'http://127.0.0.1:9/' }).end();
    if (req.headers['x-api-key'] !== KEY) return res.writeHead(401).end();
    if (req.url === '/api/api-keys/me') return send({ permissions });
    if (req.url === '/api/tags') return send([{ id: uuid(901), value: 'NSFW' }, { id: uuid(902), value: 'sfw' }]);
    if (req.url === '/api/search/metadata') {
      const q = JSON.parse(body), all = sets[(q.tagIds || q.albumIds)[0]];
      // One item per page exercises pagination.
      return send({ assets: { items: all.slice(q.page - 1, q.page), nextPage: q.page < all.length ? String(q.page + 1) : null } });
    }
    const n = /^\/api\/assets\/(.+)\/original$/.exec(req.url);
    return n ? res.end('media ' + Number(n[1].slice(-12))) : res.writeHead(404).end();
  });
  await new Promise((done) => server.listen(0, '127.0.0.1', done));
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fizz-export-'));
  t.after(() => { server.close(); fs.rmSync(tmp, { recursive: true, force: true }); });
  out ||= path.join(tmp, 'out');
  const child = spawn(process.execPath, [path.join(__dirname, 'export.cjs'), `http://127.0.0.1:${server.address().port}`, out, ...args]);
  let text = '';
  child.stdout.on('data', (d) => { text += d; });
  child.stderr.on('data', (d) => { text += d; });
  child.stdin.on('error', () => {}); // refused before the key prompt
  child.stdin.end(KEY + '\n');
  const code = await new Promise((done) => child.on('close', done));
  assert(!text.includes(KEY), 'key printed');
  return { code, text, seen, out };
}

test('exports verified media and only reads', async (t) => {
  const r = await run(t, { args: ['--sfw-album', uuid(903)] });
  assert.equal(r.code, 0, r.text);
  assert.deepEqual(fs.readdirSync(path.join(r.out, 'nsfw')), ['0001.png', '0002.png']);
  // Item 1 has both labels, so it stays out of SFW. Item 6 appears once.
  assert.deepEqual(fs.readdirSync(path.join(r.out, 'sfw')), ['0001.png', '0002.png']);
  assert.equal(fs.readFileSync(path.join(r.out, 'sfw', '0002.png'), 'utf8'), 'media 7');
  assert.match(r.text, /1 skipped: unsupported type/);
  assert.match(r.text, /1 skipped: checksum mismatch/);
  assert(r.seen.every((s) => s.startsWith('GET ') || s === 'POST /api/search/metadata'), r.seen.join());
});

test('refuses keys with more or fewer permissions', async (t) => {
  for (const permissions of [['all'], [...NEED, 'asset.delete'], NEED.slice(1)]) {
    const r = await run(t, { permissions });
    assert.equal(r.code, 1);
    assert.deepEqual(r.seen, ['GET /api/api-keys/me']);
    assert(!fs.existsSync(r.out));
  }
});

test('refuses redirects and folders inside a repository', async (t) => {
  const moved = await run(t, { redirect: true });
  assert.equal(moved.code, 1);
  const repo = fs.mkdtempSync(path.join(os.tmpdir(), 'fizz-repo-'));
  t.after(() => fs.rmSync(repo, { recursive: true, force: true }));
  fs.mkdirSync(path.join(repo, '.git'));
  const inside = await run(t, { out: path.join(repo, 'media') });
  assert.equal(inside.code, 1);
  assert.deepEqual(inside.seen, []);
});

test('refuses plain HTTP outside the local network', async () => {
  const child = spawn(process.execPath, [path.join(__dirname, 'export.cjs'), 'http://example.com', path.join(os.tmpdir(), 'fizz-never')]);
  let text = '';
  child.stderr.on('data', (d) => { text += d; });
  assert.equal(await new Promise((done) => child.on('close', done)), 1);
  assert.match(text, /HTTPS/);
});
