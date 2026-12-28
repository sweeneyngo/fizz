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

## Container and recovery

`docker compose up --build -d` publishes only on loopback. Provision each user with `docker compose exec fizz fizz-server --invite admin --out /data/admin.key` and copy the invite to a private file with `docker compose cp fizz:/data/admin.key ./admin.key` outside version control. Keep permissions restricted. Repeat for member. Check `docker compose ps` and `curl -f http://127.0.0.1:8787/healthz`. Use a private network and a TLS reverse proxy for another machine. Never expose the raw container port or log authorization headers. Set FIZZ_URL to the HTTPS origin without a trailing slash.

Stop the server before copying the database. For Compose use `docker compose stop`, back up the data volume with permissions intact, and restart with `docker compose start`. Restore into a fresh private directory or volume with the same owner and mode 0600 for fizz.db. Verify status and reissue both invites before reopening access. Old backups include session hashes. Keep backups private. There are no provider credentials or provider encryption keys in this build.
