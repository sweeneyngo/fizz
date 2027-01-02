# Single-owner server

The host image runs the Fizz review UI, the local classifier and the existing manual actions. It starts no scheduler, exposes no CLI endpoint and cannot enable a schedule. Only use a restored owner database. The Mac test instance and the hosted instance must not both operate on a connected account.

## Server-local use over SSH

Set FIZZ_PUBLIC_URL=http://127.0.0.1:18788/fizz/ and keep the default Compose port bound to server loopback. This is the only supported HTTP URL. Never expose the listener on a LAN interface or publish it through a proxy in this mode. No Pages or Cloudflare connection is needed.

On your computer, run `ssh -o ExitOnForwardFailure=yes -L 127.0.0.1:18788:127.0.0.1:18788 user@server`. Keep that shell open, change into the deploy directory there, then visit http://127.0.0.1:18788/fizz/ in a browser on your computer. Run the pairing command shown in that tab in the SSH shell. Lock with Shift+Escape before exiting SSH.

## Cloudflare Access for one owner

Prefer a dedicated HTTPS hostname. For a shared site, protect both the exact /fizz path and /fizz/* with an exact owner email policy. Scripts elsewhere on the same origin can access a signed-in session, so every application on that origin must be trusted. Serve the UI and API together through an outbound Cloudflare Tunnel to the Fizz service. Preserve Host, Origin and Cf-Access-Jwt-Assertion. Disable caching and request logging. Do not put the tunnel token in Compose, arguments or source control. Mount a private token file only in the connector.

Set FIZZ_PUBLIC_URL to the exact HTTPS URL. In the private deployment environment, set FIZZ_ACCESS_TEAM to the team slug, FIZZ_ACCESS_AUD to the 64-character application audience and FIZZ_ACCESS_EMAIL to the single allowed address. Partial settings prevent startup. With all three set, the server validates the signed application token on every request. Shell pairing is disabled. Each signed session has its own confirmation ticket. Current thumbnails may load automatically within X limits. Full previews and imports still need confirmation. Shift+Escape opens Cloudflare logout.

Check that anonymous visitors reach Access, direct requests without a signed token return 401 and the allowed owner can open Usage on a second device without pairing. Never run another container against the same database during cutover. To revert, stop the connector before switching back to the loopback configuration.

## Manual pairing for HTTPS

Set FIZZ_PUBLIC_URL to the exact HTTPS origin or that origin followed by /fizz/. Prefer an isolated hostname. Every script on a shared origin can potentially access the signed-in tab. Use a trusted TLS reverse proxy or tunnel, protect all routes with an owner-only access policy, preserve Host, Origin and the path, disable caching, and redact request headers, bodies and query strings from logs. Allow long responses for confirmed media requests. Never forward the Mac listener. The Compose port is loopback only.

The login page returns a public three-minute request code and a separate random tab credential. Pair only a tab you personally opened. SSH to the server, enter the deploy directory and run the command shown on that tab. The container CLI sends the code over a private Unix socket. Entering a code does not by itself grant the holder access. The browser must hold the matching tab credential. One owner tab at a time, up to 12 hours. Pairing another tab or restarting revokes the previous grant. Shift+Escape locks the current tab. Only add --thumbnails to permit automatic current thumbnail reads. Open #usage directly for a local-only check.

## Install and recover

1. Build the image with Docker Compose from this directory. Use a private environment file outside the repository or exported variables. Set FIZZ_PUBLIC_URL, FIZZ_STATE (absolute path outside the repository), and optionally FIZZ_TAG (release revision) and FIZZ_PORT (default 18788).
2. Prepare private data, keys and backups directories below FIZZ_STATE, accessible to the container user 10001. Use mode 0700 for directories and 0600 for files. Keep the recovery key separate from the database and restrict access to Docker.
3. Follow the [owner recovery procedure](../RUNBOOK.md#private-owner-recovery). The image includes fizz-backup. Restore offline with a new runtime key at keys/server.key and a fresh data/owner.db. The live app only mounts the data directory and runtime key. Do not reuse the deployment recovery key for online credentials. Keep the source archive and migration key protected separately.
4. From deploy, run `docker compose up -d --build`. Check the public URL through the trusted gateway. Verify unauthenticated API requests are denied, pair, compare Usage and History with the last source snapshot, then confirm the queue and the import confirmation dialog without submitting it. No X grant changes are required to use a working refresh token. The host has no OAuth setup routes. If X ends the grant, [reconnect from the server](#reconnect-x).
5. Place a dedicated archive key at keys/recovery.key. Export FIZZ_STATE and FIZZ_TAG into the shell and run `./owner-backup` for an encrypted snapshot and an isolated temporary restore. The script uses the installed image and does not contact X or Immich. Automatic backups require the separate schedule below. Protect recovery material separately. A single server does not cover host loss.
6. To recover, stop the service, retain its state, restore into a fresh directory and key, point Compose to that directory and repeat the checks. Never resume the older instance blindly after token rotation or an import. This backup protects Fizz state. Use Immich's own backup process for original files.

## Reconnect X

One refused request never disconnects X. If Fizz still says to reconnect, X has
ended the grant. From the live deploy directory on the server, run

```sh
(
  set -e
  trap 'docker compose start fizz' EXIT
  docker compose stop fizz
  docker compose run --rm --no-deps fizz reconnect-x
)
```

Open the printed link in any browser and approve the same X account. The next
page starts with `http://127.0.0.1:18787/callback` and won't load. Paste its full
address into the shell right away. Treat that address as a password until the
command finishes. Another X account is refused. History and decisions stay as
they are. Each attempt adds one cent to the monthly X estimate.

## Daily encrypted backups

On a UTC Linux host with cron, Docker Compose, flock and logger, install this
one line in the deployment user’s crontab. Adjust the two paths if needed.
Use the stable release link so a deploy switches the backup image too.
Each release needs a private, untracked `deploy/.env` (mode 0600) containing
`FIZZ_PUBLIC_URL` and the installed revision in `FIZZ_TAG`. The scheduled
job refuses the default local image. Check the selected image from deploy
with `env -i PATH=/usr/bin:/bin HOME="$HOME" FIZZ_STATE="$HOME/fizz/state" docker compose --env-file .env config --images fizz` before enabling cron.

```cron
15 3-23 * * * cd "$HOME/fizz/release/deploy" && FIZZ_STATE="$HOME/fizz/state" ./daily-backup
```

The first attempt is at 03:15 UTC. Missed and failed runs can catch up
every hour through 23:15. A host lock prevents concurrent runs. After success
the remaining checks exit before running Docker. Run the command after the
five schedule fields to start immediately. Check `state/daily.verified`
for the UTC date, `state/daily.log` for counts and `journalctl -t fizz-backup`
for results. Remove the cron line to stop scheduling without deleting data.

The container has no network and mounts the live database and keys read-only.
It restores each encrypted snapshot with a fresh runtime key in temporary memory
and checks the contents before publishing `state/backups/daily/YYYY-MM-DD.fizz`.
The latest 30 successful dates are kept. Reserve this directory for daily archives.
Manual and release backups stay in the parent directory and never expire here.
Use the same recovery key and [restore procedure](../RUNBOOK.md#private-owner-recovery).
This job never refreshes X feeds or copies Immich originals. Keep separate
off-host copies of archives and recovery material for server loss.

## GitHub Pages at /fizz/

The Pages workflow packages only index.html, app.css and app.js. Treat these files as public, including through direct origin access. Never include credentials, backups, queue data or media. Cloudflare Access protects the custom domain. The server must still authenticate each request. The signed owner deployment serves both the UI and API through the private tunnel. Publishing static files alone does not update that installation.

1. Select GitHub Actions as the Pages source. Keep the inherited domain. Configure owner-only Access on www.ifuxyl.dev/fizz and all its descendants, including the API. Verify the exact allowed email and the apex redirect. Run `python3 deploy/pages.py check` to check anonymous redirects. This cannot verify who can sign in.
2. From a clean checkout of current main with the owner signed in to gh, run `python3 deploy/publish.py`. The Mac checks Access before dispatch and after deployment because Cloudflare challenges hosted runners. The command grants a ten-minute release window for that commit and clears FIZZ_PAGES_READY on exit. Run only one release at a time. If interrupted, check Actions and remove the variable. Pushes and reruns cannot publish. A failed post-check does not roll back a live release. To withdraw it, unpublish in Pages settings.
3. Until the server is connected the UI shows Server offline. Set FIZZ_PUBLIC_URL=https://www.ifuxyl.dev/fizz/ on the owner host. Route only POST /fizz/api through an authenticated private tunnel, preserving Host and Origin with caching disabled. For signed owner mode, route the UI and API together as described above. Check anonymous denial and verify sign-in without pairing.

### Recover older library thumbnails

On the owner server, temporarily add only `asset.view` to the existing
Immich key. Verify a backup first. From the live deploy directory run

```sh
(
  set -e
  trap 'docker compose start fizz' EXIT
  docker compose stop fizz
  docker compose run --rm --no-deps -T fizz backfill-immich
)
```

Remove the temporary permission after checking the counts. The command
checks the owner, checksum and tag before saving each small thumbnail.
It skips existing cards and makes no X requests. It never downloads
originals or changes Immich. Recovered posters are encrypted in owner.db
and included in new owner backups along with saved post and creator details
and cached thumbnails. Both backup containers run without a network.
Check the counts printed by export and restore. No Immich permission
change is needed to restore these cards. Older backups lack the cards
and may need the recovery command above.
