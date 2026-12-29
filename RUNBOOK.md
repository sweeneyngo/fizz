# Run Fizz locally

For the real local Immich destination, use the [Mac setup](local/README.md). The steps below run the offline walkthrough.

This build works with two invited accounts, a generated feed and a simulated shared album called Artwork. Every image is a small color swatch. Never enter an X or Immich credential. The only login input is a one-time Fizz invite.

## Build and verify

With Go 1.27.5 and Python 3 for the walkthrough, run from the checkout.

```sh
go build -o bin/ ./cmd/...
export PATH="$PWD/bin:$PATH"
python3 walk.py
```

The walkthrough starts a temporary loopback server, exercises both real CLI sessions and restores a backup mid-transfer. It shuts down the server and removes its temporary files. Python is unnecessary for normal use.

## Try it by hand

Keep the database and invite files in a private directory outside the checkout. Run the server in one terminal.

```sh
umask 077
mkdir -p "$HOME/.local/share/fizz"
cd "$HOME/.local/share/fizz"
fizz-server --invite admin --out admin.key
fizz-server --invite member --out member.key
fizz-server
```

In another terminal use the same binary directory on PATH. Give the other person their own invite through a private channel. For local testing on one machine, repeat these steps with `member` in place of `admin` and a separate FIZZ_HOME.

```sh
export FIZZ_HOME="$HOME/.local/share/fizz/admin"
fizz login < "$HOME/.local/share/fizz/admin.key"
fizz connect x
fizz connect immich
fizz config sync --source likes --enabled
fizz config sync --source bookmarks --enabled
fizz config album --album Artwork --enabled --confirm
fizz sync --user me
fizz show 103
fizz approve --all --user me --dry-run
fizz approve 103 --album Artwork
fizz show 104
fizz label 104 SFW --file 1
fizz approve 104
fizz status --json
```

101 is on both lists. 102 has the same bytes. 103 has two files, including a GIF with a red second frame. 104 needs a decision. 105 stays a link. 106 is restricted and never enters the queue. Only the mock interprets colors as labels. Use `fizz help` for filters and commands.

- Run `fizz config delegate --enabled` as member for admin review. Use `--disabled` to end access. Admin can then no longer read or act on the member queue.
- Cleanup starts off. Only the owner can run `fizz config cleanup --enabled --confirm`. This applies to future approvals. Disabling it cancels pending cleanup. Dismissal never removes a source action.
- `fizz config refresh --enabled` refreshes on list after 15 minutes. `fizz config poll --enabled` schedules hourly scans. Each scan reads at most ten pages per enabled source. Reconciliation checks connected, unpaused accounts every minute independently. These schedules exercise fixtures only.
- Run with `--simulate` to enable `fizz simulate tag`, `album` or `cleanup` for one failure. Use `fizz retry ID` after inspecting the error. Simulate a change with `fizz simulate private 101`, `deleted 101` or `edited 101`.
- Use `fizz pause`, `resume`, `disconnect x` and `disconnect immich` per owner. Reissue an invite with a fresh file name to invalidate that user's session. Sessions expire after 30 days. Discard consumed invites. CLI sessions are stored in a private file bound to FIZZ_URL. On Windows restrict the config directory ACL to the user.

## Docker CLI setup

Run `./setup` from this checkout with Docker Compose on Linux or macOS. Follow the prompts to start the review server and optionally create a second local test login. The wizard keeps the two sessions inside the private fizzreview volume. Anyone with local Docker control can access both. Only use a Docker context you control. On this Mac with Colima, set `DOCKER_CONTEXT=colima-fizz` in the shell first.

```sh
./setup admin import photo.jpg clip.mp4
./setup admin list --source manual
./setup admin show ID
./setup admin label ID SFW
./setup admin dismiss ID
./setup stop
./setup start
```

Stdin carries the selected files. No host folders are mounted. The model runs on CPU in the container. A model error leaves items for manual review. The container cannot share manual files to Immich or read X. For the isolated Immich integration use the Mac stack. Back up the stopped volume privately, including pending originals, database and sessions. Run the wizard again to reuse existing sessions. Use `docker compose -p fizzreview` for direct wizard project commands. When a session expires after 30 days, issue a new one inside the container. This invalidates the previous login for that user.

```sh
docker compose -p fizzreview exec -T fizz sh -ec '
  umask 077
  export FIZZ_HOME=/data/admin
  fizz-server --invite admin --out /data/admin/renew
  fizz login < /data/admin/renew
  rm /data/admin/renew
'
```

## Container and recovery

`docker compose up --build -d` publishes only on loopback. Provision each user with `docker compose exec fizz fizz-server --invite admin --out /data/admin.key` and copy the invite to a private file with `docker compose cp fizz:/data/admin.key ./admin.key` outside version control. Keep permissions restricted. Repeat for member. Check `docker compose ps` and `curl -f http://127.0.0.1:8787/healthz`. Use a private network and a TLS reverse proxy for another machine. Never expose the raw container port or log authorization headers. Set FIZZ_URL to the HTTPS origin without a trailing slash.

Stop the server before copying the database. For Compose use `docker compose stop`, back up the data volume with permissions intact, and restart with `docker compose start`. Restore into a fresh private directory or volume with the same owner and mode 0600 for fizz.db. Verify status and reissue both invites before reopening access. Old backups include session hashes. Keep backups private. There are no provider credentials or provider encryption keys in this build.

## Private owner recovery

Build with `go build -o bin/fizz-backup ./cmd/fizz-backup`. Run as the database owner. Set DB, SERVER_KEY, RECOVERY_KEY, ARCHIVE, NEW_KEY and NEW_DB to absolute paths in trusted private directories. Use a new archive filename per backup. The recovery key is a different file from either live server key.

```sh
umask 077
# Generate the recovery key once. Preserve a separate offline copy.
bin/fizz-backup --key "$RECOVERY_KEY" key
bin/fizz-backup --db "$DB" --key "$SERVER_KEY" --recovery-key "$RECOVERY_KEY" --archive "$ARCHIVE" export

# Restore into an empty location with a fresh runtime key.
bin/fizz-backup --key "$NEW_KEY" key
bin/fizz-backup --db "$NEW_DB" --key "$NEW_KEY" --recovery-key "$RECOVERY_KEY" --archive "$ARCHIVE" restore
```

This takes a consistent, read-only owner snapshot for a connected X account with initialized history, direct Immich library tracking and daily checks disabled. It encrypts the X grant, budget, history, copy ledger and personal connection. It also encrypts the owner’s saved post details, creator names and handles, cached thumbnails and recovered Immich cards. Export and restore work offline. A missing thumbnail stays missing. A damaged encrypted card stops the backup. Full originals, test accounts, invites, sessions and scheduled jobs are excluded. Protect the key separately from archives. These archives do not back up Immich files. Keep the full original Mac state privately for rollback.

Use the current backup binary for both new and older archives. Older archives lack card data. Earlier binaries reject new archives. Restore verifies the authenticated archive and reads the re-encrypted records back before publishing a new database. It refuses to replace any existing file. Rehearse recovery offline. Before switching hosts, stop writes on the old instance and export one last time. Never operate both copies against X. Refresh-token rotation can invalidate earlier backups. After use on a new host, recover from its latest snapshot and reconcile recent transfers before resuming.
