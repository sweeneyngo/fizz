# Fizz and Immich on one Mac

This mode writes generated test media to a dedicated Immich 4.0.1 instance at http://127.0.0.1:12283. Keep that port and the Colima profile named fizz reserved for this stack. The Mac user controls both test logins. Never use this setup for a personal library or real multi-user hosting.

## Run

From the checkout, with Homebrew Colima, Docker CLI, docker-compose, Go 1.27.5, Python 3, Node.js and npm installed, run the following once.

```sh
local/stack install
local/stack status
local/fizz admin list
local/fizz member show 107
```

Use `local/stack stop` to stop Fizz and its VM. Use `local/stack start` after logout or reboot. Install rebuilds the binaries and restarts Fizz. It keeps existing sessions and settings. No login item is installed.

Open Immich with **fizz-admin@example.com** or **fizz-member@example.com**. Run `local/fizz password admin` or `local/fizz password member` to copy the corresponding random password to your Mac clipboard. Paste it in Immich, then clear your clipboard. Look for Artwork under Albums. The admin owns it and the member is an editor.

## Exercise the integration

Run `local/fizz admin sync` and `local/fizz admin show 107` to see MobileNetV2Mid scores on a generated landscape PNG and animated GIF. Approve a pending pair with `local/fizz admin approve 107`. Repeat as member. Existing approvals retain their original model and tags. On a fresh queue 101 and 102 share the same bytes. 105 is link-only. Cleanup stays off.

The install script uses the npm lockfile to build a local CPU worker. Only the installed bundle and Node executable are needed for inference. Tested on Node 25.9 and npm 11.12. NSFWJS declares Node 22.13.0, so npm warns on the tested version. If the worker is unavailable, items need manual review. Reinstall after changing Node versions and sync again. Review with `local/fizz admin label 104 SFW --file 1` or use `NSFW` if appropriate. Labels alone never approve transfers.

With FFmpeg installed, run the additional integration test against the dedicated instance.

```sh
FIZZ_TEST_LOCAL="$HOME/Library/Application Support/FizzLocal" go test -count=1 ./internal/service -run TestLocalImmich -v
```

This writes generated files, including one silent MP4 per owner, and checks previews and video responses through each test account. Videos sent by the test do not appear in the CLI queue. Status counts verified queue assets. The shared album count includes both owners and the extra video test. Repeated uploads of identical bytes reuse existing assets.

## Isolation

The stack uses a dedicated VM, named Docker volumes and no Mac folder mounts. Database and cache ports stay private. Fizz runs through launchd on 127.0.0.1:18787. Its private state under ~/Library/Application Support/FizzLocal includes login sessions, a database password file, encrypted test credentials and the server key. Anyone who can read that whole directory can decrypt the credentials. Keep it private and outside Git. The Fizz database is bound to the destination and owner IDs. The uploader can read its account, assets, tags and albums, upload files, tag assets and add them to the album. It cannot delete assets. The bootstrap and preview tests use short-lived login sessions.

The original connect x, sync and list commands operate on generated fixtures only. The server uses the [Immich Compose release](https://github.com/immich-app/immich/releases/tag/v4.0.1) images without the optional ML container.

## Private X links

The Mac server on port 18787 has a separate X queue. It never feeds the classifier or Immich. X reads only run on explicit requests by the account owner. No background polling, delegated reads, unlikes, bookmark removals, downloads or billing changes. The original fixture commands do not affect this connection.

For a fresh installation, configure a native public OAuth 2.0 client with the exact callback `http://127.0.0.1:18787/callback`. Run `local/fizz admin x setup` and enter only the client ID in the three-minute local form. No client secret is used. The encrypted client registration survives restarts. Check it with `local/fizz admin x status`.

Before connecting, verify the current X prices and existing spending limits and confirm that the use case approved by X covers a private read-only queue for the account owner's own likes and bookmarks. The confirmation flag records this decision for that connection. An active developer account alone does not establish it. Once confirmed, run the following separately.

```sh
local/fizz admin x connect --confirm
# Finish authorization in the default browser on this Mac.
local/fizz admin x status
local/fizz admin x sync
local/fizz admin x list
```

X authorization requests tweet.read, users.read, offline.access, like.read and bookmark.read. Sign-in and refresh check the X user ID. A different account needs a disconnect first. Each Fizz owner authorizes separately. Both Mac test logins belong to the same OS user, so do not use these sessions for a second person's private account on a shared machine.

Sync fetches a recent window of up to ten posts per source. Use `--source likes` or `--source bookmarks` to narrow a sync or list. `x more --source bookmarks` reads the next page. Refreshing a source replaces its window, including previously paged results. A failed combined sync preserves both prior windows. The list merges overlaps and shows links only. Avoid sharing its output. CLI JSON is available with `--json`.

Reads can consume existing X credits. Fizz limits each user to ten feed page attempts per UTC day. Fizz also stops at 100 estimated US cents per owner per UTC month. It reserves one cent per authorization attempt and six cents per requested page, including a possible identity check. This conservative local meter is separate from the X invoice. It does not change or guarantee provider billing limits. There is no automatic credit purchase. Rate limits pause new requests until the provider retry time. Use `local/fizz admin pause` to pause fetching or `local/fizz admin x disconnect` to clear the local X grant and links. Remove Fizz in X's connected-app settings to revoke the provider grant.
