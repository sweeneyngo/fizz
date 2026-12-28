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

The X connection reads the generated feed. No X credentials or external uploads are involved. The server uses the [Immich Compose release](https://github.com/immich-app/immich/releases/tag/v4.0.1) images without the optional ML container.
