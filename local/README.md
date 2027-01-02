# Fizz and Immich on one Mac

This mode writes generated test media to a dedicated Immich 4.0.1 instance at http://127.0.0.1:12283. Keep that port and the Colima profile named fizz reserved for this stack. The Mac user controls both test logins. Keep Artwork isolated. The optional personal album below is a separate, explicit destination for one operator. Never use this stack for real multi-user hosting.

## Run

From the checkout, with Homebrew Colima, Docker CLI, docker-compose, Go 1.27.5, Python 3, Node.js and npm installed, run the following once.

```sh
local/stack install
local/stack status
local/fizz admin list
local/fizz member show 107
```

Use `local/stack stop` to stop Fizz and its VM. Use `local/stack start` after logout or reboot. Install rebuilds the binaries and restarts Fizz. It keeps existing sessions and settings. Login startup is optional.

Open Immich with **fizz-admin@example.com** or **fizz-member@example.com**. Run `local/fizz password admin` or `local/fizz password member` to copy the corresponding random password to your Mac clipboard. Paste it in Immich, then clear your clipboard. Look for Artwork under Albums. The admin owns it and the member is an editor.

## Exercise the integration

Run `local/fizz admin sync` and `local/fizz admin show 107` to see model scores on a generated landscape PNG and animated GIF. Label both files with `local/fizz admin label 107 SFW --file 1` and `--file 2`, then approve the pair with `local/fizz admin approve 107`. Repeat as member. Existing approvals retain their original model and tags. On a fresh queue 101 and 102 share the same bytes. 105 is link-only. Cleanup stays off.

The install script uses the npm lockfile to build a local CPU worker and downloads the pinned 22.6 MB model from Hugging Face, checking its SHA-256. Only the installed bundle and Node executable are needed for inference. The container uses Node 24. If the worker is unavailable, items need manual review. Reinstall after changing Node versions and sync again. Review with `local/fizz admin label 104 SFW --file 1` or use `NSFW` if appropriate. Labels alone never approve transfers.

With FFmpeg installed, run the additional integration test against the dedicated instance.

```sh
FIZZ_TEST_LOCAL="$HOME/Library/Application Support/FizzLocal" go test -count=1 ./internal/service -run TestLocalImmich -v
```

This writes generated files, including one silent MP4 per owner, and checks previews and video responses through each test account. Videos sent by the test do not appear in the CLI queue. Status counts verified queue assets. The shared album count includes both owners and the extra video test. Repeated uploads of identical bytes reuse existing assets.

## Clean Fizz recovery drill

Start the dedicated local Immich instance and install the Mac model first. From this checkout, run these opt-in checks sequentially.

```sh
state="$HOME/Library/Application Support/FizzLocal"
FIZZ_TEST_LOCAL="$state" FIZZ_MODEL_DIR="$state/model" go test -p 1 -count=1 ./internal/classifier ./internal/service -run 'Test(LocalImmich|LocalRecovery|LocalWorker|CorruptWeights|DestinationBinding)$' -v
```

The recovery test builds new CLI and server binaries. It reads the two local fixture accounts and copies the model, creates a temporary database and re-encrypts the fixture settings with a new key. It runs the generated source on a temporary loopback port with the live X and personal Immich routes disabled. It leaves generated assets in the local Artwork album. It never copies the installed database or CLI sessions.

To rehearse recovery, the test stops the temporary server, backs up its database and encrypted configuration, and keeps the key separately. A fresh directory gets the model and restored files. The wrong key must fail. With the right key, issue new invites for both accounts before restarting to revoke restored sessions. Verify the two identities, artwork ownership, decisions, opt-out and duplicate handling. The test removes its temporary installations on exit.

This covers recovery of Fizz against an existing local Immich instance. Protect the Immich database and original media separately. A Fizz backup cannot restore lost originals.

## Isolation

The stack uses a dedicated VM, named Docker volumes and no Mac folder mounts. Database and cache ports stay private. Fizz runs through launchd on 127.0.0.1:18787. Its private state under ~/Library/Application Support/FizzLocal includes login sessions, a database password file, encrypted test credentials and the server key. Anyone who can read that whole directory can decrypt the credentials. Keep it private and outside Git. The Fizz database is bound to the destination and owner IDs. The uploader can read its account, assets, tags and albums, upload files, tag assets and add them to the album. It cannot delete assets. The bootstrap and preview tests use short-lived login sessions.

The original connect x, sync and list commands operate on generated fixtures only. The server uses the [Immich Compose release](https://github.com/immich-app/immich/releases/tag/v4.0.1) images without the optional ML container.

## Browser review on a Mac

After [connecting X](#private-x-links), open [Fizz on this Mac](http://127.0.0.1:18787/ui/). Run the command shown in your tab, then select **Check pairing**. Pairing replaces the previous tab’s access. Press Shift+Escape to lock the tab. Access expires after 12 hours, a server restart or the end of your admin session.

- Leave thumbnails enabled to load previews and new post details. These may show sensitive images and use X credits. Uncheck the option before pairing to browse without automatic reads.
- **Preview** saves an encrypted copy on the Fizz server for reuse. The media limit is 128 MiB. Videos start muted. Closing the preview releases the browser copy.
- Open **…** for the local ID, classification, source and activity. Reload after making changes in the CLI.

### Check X usage

Open [Usage](http://127.0.0.1:18787/ui/#usage) directly to skip thumbnail loading, or run `local/fizz admin x usage`. Add `--json` or `--month YYYY-MM` for structured output or an earlier UTC month. These reports use local data only.

The estimate counts each resource once per category per UTC day starting with the first tracked read. It assumes owner pricing for likes and bookmarks. Web requests have local limits of $10 per UTC month and 500 requests per UTC day. These limits cannot guarantee a cap on the X invoice.

To compare with actual spend, enter the app’s monthly USD usage from the [X Developer Console](https://console.x.com/) in **Usage**, or run `local/fizz admin x usage --month YYYY-MM --actual-usd AMOUNT --confirm`. Exclude credit purchases, remaining balances and other apps. This replaces the local entry for that month without changing billing.

## Interactive review and optional daily checks

Use `local/fizz admin x refresh --confirm` for a one-time membership check. This spends X credits and reads both feeds to the end. It accepts an explicit zero count. If a page fails, repeats a cursor, exceeds the budget or lacks a valid count, the previous membership stays in place. Use `--budget-cents N --day-limit N` to specify cumulative ceilings for this run. A refresh never downloads media, removes an Immich copy or enables scheduled checks.

- `local/fizz admin x current` shows outcomes for current likes and bookmarks, including completed imports. One post can have several attachments.
- `local/fizz admin x queue` shows only actionable entries. Before the first refresh it shows previously discovered links. Run another refresh after removing a like or bookmark. A partial sync can add new links but cannot establish absence.
- `local/fizz admin x history` keeps decisions and all past sources. Add `--status inactive` to see entries absent from both feeds. A returning post keeps its original ID and decisions.

Run `local/fizz admin x inbox` or add `--status review`. Type `o` to open the original in your Mac browser, `n` or `p` to move, `first` to reset your position, or `q` to save your place. Each filter resumes separately. Inspect reads metadata. Assess downloads for classification. Import and manual SFW or NSFW decisions can put an original in your Immich timeline. Retry can repeat the prior transfer. Each action asks for a separate yes. Skip changes only local history.

After connecting and checking your use case and budget, opt in on a trusted Mac with these commands. Choose smaller limits as needed.

```sh
local/stack login-on
local/fizz admin x schedule --enabled --budget-cents 1000 --day-limit 500 --confirm
local/fizz admin x schedule
```

The per-user login agent starts the loopback server without starting the test VM. Use `local/stack login-status` to check it. Use `local/stack login-off` to remove startup while keeping the current process running. Use `local/fizz admin x schedule --disabled --confirm` to stop scheduled reads.

Daily checks run while awake and logged in. They catch up after sleep, reserve against the same UTC limits as manual requests, and check up to 20 tracked source posts and their Immich copies per day, oldest first. The daily counter counts feed pages and lookup batches. OAuth requests are separate. Scheduled checks cannot download media or import files. Transient X errors retry after 5 minutes, 30 minutes and 2 hours subject to provider cooldown. Mac notifications show counts only, subject to OS permissions.

If bookmarks seem incomplete, `local/fizz admin x check-bookmarks --confirm` checks the grant owner and reads the default page without filters. It reserves 52 cents for two requests, adds any returned links and never discards saved posts.

Optional daily discovery stops at overlap. Every 14 days Fizz also follows pagination to check membership, one page every five minutes within budget. After two complete nonempty scans of each feed miss a post, pending items leave the queue. View them with `local/fizz admin x history --status inactive`. Either feed can restore them. Sources in history show where a post has ever appeared. Empty feeds, errors or loss of more than half the known links cannot establish absence. Feed visibility can change for other reasons, so absence cannot prove an unlike. Copies and decisions remain intact.

## Private X links

The Mac server on port 18787 has a separate X queue. Sync saves links only. The separate personal media commands below require explicit confirmation. Owners can request reads or opt into daily checks. No delegated reads, unlikes, bookmark removals or billing changes. The original fixture commands do not affect this connection.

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

Reads can consume existing X credits. By default Fizz limits each user to ten total feed pages and metadata lookups per UTC day. Fizz also stops at 100 estimated US cents per owner per UTC month. It reserves one cent per authorization attempt and six cents per requested page, including a possible identity check. This conservative local meter is separate from the X invoice. It does not change or guarantee provider billing limits. There is no automatic credit purchase. Rate limits pause new requests until the provider retry time. Use `local/fizz admin pause` to pause fetching or `local/fizz admin x disconnect` to clear the local X grant and links. Remove Fizz in X's connected-app settings to revoke the provider grant.

## History and individual library imports

From the Fizz checkout, use these commands to read the local encrypted index without spending X credits.

```sh
local/fizz admin x history
local/fizz admin x history --source bookmarks --page 2
local/fizz admin x queue
local/fizz admin x review
local/fizz admin x history --status failed
local/fizz admin x detail ID
```

Each page shows up to 50 entries. IDs stay stable across restarts. Detail includes a private source link, attachment key, attempts, model score and event times. Keep JSON output private. The summary counts unique posts separately from attachment outcomes. The same post in both feeds has one entry with both sources. An inspected post with several files has one row per attachment. A post without eligible media keeps its reason.

- Use `x backfill --source likes --confirm` or `x backfill --source bookmarks --confirm` for one older page of IDs. Repeat until no next page is returned. `--source folders` lists folder IDs and advances one folder page at a time without storing folder names. Use `--restart` once to start that feed again. A failed page keeps the last checkpoint. A fresh sync never discards history. Results represent what the API returned, and do not guarantee full account coverage.
- Backfill defaults to at most 100 links per page. Use `--page-size 10` for smaller pages. The default local monthly reserve cap is 100 cents and the daily limit is 10 reads. For a confirmed history request, personal x-reconcile or personal x-long, `--budget-cents N --day-limit N` sets cumulative ceilings up to 1000 cents and 500 reads. Both include previous reservations. These flags do not change X billing. A reservation assumes standard rates and may exceed actual charges.
- `x inspect ID --confirm` looks up metadata for one indexed post. Without an ID it checks the current live window of up to 20 posts. This creates pending attachment rows without downloading media. Saved public details are reused. A preview, assessment or import keeps an encrypted copy on the server for retries. Legacy attachments without saved details do not automatically buy another lookup. Use `x detail ID` to review what you are authorizing.
- Only for eligible attachments with permission to copy, store and classify, and no protected music, use `x assess ID --confirm` to score locally, or `x import ID --confirm` to classify and upload a confident result directly to the connected Immich library. New originals can appear in the timeline, including NSFW media, audio and metadata. If Immich already has the file, Fizz adds the SFW or NSFW label you chose yourself. It never replaces an existing label and never adds one from the classifier alone. The pilot album commands below remain separate.
- Review the source before choosing `x resolve ID SFW --confirm` or `x resolve ID NSFW --confirm`. This manually labels and uploads the selected attachment. `x retry ID --confirm` repeats the failed operation, including any upload previously requested. A failed assessment only retries assessment. `x skip ID --confirm` and `x reopen ID --confirm` change the local queue only. Nothing unlikes, unbookmarks or deletes media.
- Encrypted history and tracked copies remain after disconnect. Reconnect the original accounts for access. Back up the local database and its separate encryption key securely. The archive records discovery and decisions, never original media bytes. A crash during the initial upload may still require manual verification in Immich.

## Private X media

Only the local admin can run this pilot. Check your approved X use, permission to retain and classify each attachment, and any music rights first. Use a private Fizz Test connection with tagging enabled. Never pipe a whole feed into the importer. A public URL does not grant permission.

1. Run `local/fizz admin personal x-scan --confirm --json`. This looks up the saved window of up to 20 distinct post IDs. Each standard post plus author costs an estimated 1.5 cents plus a one-cent reserve per lookup for possible identity refresh. Leave budget for reconciliation. The JSON contains private post IDs and temporary attachment handles in Items[].Files[].ID. Keep it local.
2. For each permitted attachment run `local/fizz admin personal x-import HANDLE --confirm`. This confirms rights and permitted retention for that attachment only. Handles expire after ten minutes, a new scan or restart. Only direct attachments of public current posts qualify. Reposts, quoted posts and unavailable results stay links. Downloads use HTTPS X media hosts without credentials or redirects. An oversized MP4 can fall back to a smaller MP4. Fizz holds no staged original after the command.
3. For clips over 32 frames Fizz samples at two-second intervals with a 180-frame limit. Longer clips use more widely spaced keyframes based on duration. A clip can trigger NSFW or review. Fizz never labels media SFW by itself. Lower scores and incomplete scans require review. Files needing review stay links. New uploads require checksum, private membership and label readback. Retry a failed placement or tag with the same handle or scan again. Inspect Immich manually if the initial upload outcome is unknown.
4. Run `local/fizz admin personal x-reconcile --confirm` promptly after import and regularly while retaining copies. This checks tracked posts even after the queue changes. Lookups consume credits. Review alerts immediately, including failures. Update or remove stale originals in Immich as required by [X policy](https://docs.x.com/developer-terms/policy), then repeat the check. A verified matching trashed asset clears the alert. An inaccessible asset does not. The local 24-hour review target never extends an earlier request deadline.

Use `local/fizz admin personal x-verify --confirm` to check the destination and labels without any X reads. Use `local/fizz admin personal x-long --confirm --json` to reconcile copies and find remaining clips at least six minutes long in the saved window. This mode uses separate post and user lookups to check only relevant authors. Other posts can appear as unknown. It reserves the standard post and user rates plus one cent per request for potential refresh.

The encrypted tracking record stores source post, author and media IDs, destination identity, checksums and classifier result separately from credentials. It survives disconnect. Reconnect the same accounts to check retained copies. The album pilot is limited to 20 source posts. Direct imports use the library. Reconciliation checks up to 20 least recently checked source posts at a time. Review alerts promptly. Fizz never deletes a remote asset.

## Manual imports

Install FFmpeg for GIF and MP4 support. In Terminal, type the import command followed by a space and drag selected files onto the window. Use media you have permission to process and share. These examples use the test admin.

```sh
local/fizz admin immich-check
local/fizz admin import photo.jpg another.png animation.gif clip.mp4
local/fizz admin list --source manual
local/fizz admin show ID
local/fizz admin thresholds 90
local/fizz admin label ID SFW
local/fizz admin label ID reset
local/fizz admin rescore ID
local/fizz admin queue ID --album Artwork --confirm
local/fizz admin jobs --watch
```

Replace ID with the returned item ID. Imports are separate from X, fixture cleanup and delegate access. The client sends original bytes to the configured Fizz server. The private SQLite database holds staged originals **unencrypted** until completion or dismissal. Protect its volume and backups. Linked metadata stays in the queue. Each file is limited to 128 MiB, each owner to 512 MiB staged. JPEG and PNG stills support up to 24 megapixels and 8192 pixels per side. MP4s with an index at the end use an unlinked private temporary file and require FFmpeg with fd support. Scores for GIFs and clips cover up to 32 decoded frames. Longer sequences and unavailable models need manual review. The classifier only considers visuals. Check audio and embedded metadata yourself before sharing.

A matching SHA-256 reuses the item. A similar first frame suggests another import to check, never an automatic merge. Pending manual scores at or above the threshold are labeled NSFW. Everything else needs your decision, and only you can choose SFW. Threshold changes preserve overrides and queued decisions. Use label with SFW, NSFW or reset. A score is a model estimate, not a guarantee.

Each approval shares the **original** with the shared Artwork album, including metadata and audio. Use approve instead of queue for immediate transfer with the same flags. One queued job per owner runs each minute with up to three retries after one, two and four minutes. The watcher prints changes and rings the terminal bell. Closing it leaves the server running. Use pause and resume to hold work, cancel ID to stop queued attempts, dismiss ID to release staged bytes, or retry ID with the same album and confirmation flags. Cancellation cannot undo an upload. No bulk approval of manual files. The default fixture server only supports review for imports.

For a personal Immich identity check, run `local/fizz admin probe https://YOUR-HOST` with a user.read key entered at the hidden terminal prompt. This direct HTTPS check only reads the version and signed-in identity. It does not save the key or change the upload destination.

## Switch from Fizz Test to the library

Run these commands after connecting a personal account. The switch verifies each tracked X copy against its owner, checksum and tag before saving the new destination. Resolve unfinished uploads and any mismatches first.

```sh
local/fizz admin personal library --confirm
local/fizz admin personal status
local/fizz admin personal x-verify --confirm
```

The switch changes local tracking only. Existing originals and the test album stay in Immich. Future approved uploads go to the owner's library. The generated test upload command is disabled in this mode. After switching, album permissions are optional. Keep `user.read`, `asset.read`, `asset.upload` and, for tagging, `tag.read`, `tag.create` and `tag.asset`. Reconnecting with retained library copies verifies the original owner without creating an album. Check the tagging setting after reconnecting.

## Private Fizz Test album

On a trusted single-user Mac, the admin can connect one HTTPS Immich 4 account. In Account Settings → API Keys, create or edit a dedicated key. Clear **Select all** and check only the six individual permissions `user.read`, `album.create`, `album.read`, `albumAsset.create`, `asset.upload` and `asset.read`. These permissions extend beyond one album. Fizz pins the owner and newly created album ID. No sharing, cleanup or scheduled uploads. For optional tagging, add tag.read, tag.create and tag.asset. The original appears in the Immich timeline, including any metadata and audio.

```sh
local/fizz admin personal connect https://YOUR-HOST --confirm
local/fizz admin personal status
local/fizz admin personal test --confirm
local/fizz admin personal status
```

Use the hidden prompt on the Mac. The key goes to the loopback service and is stored encrypted with the server key. Protect that key separately from database backups. The connection command creates a new private album named Fizz Test. A timeout can leave an empty album, so check Immich before repeating setup. The test uploads a generated landscape PNG. Fizz verifies the returned owner, checksum, type, private album and membership. Repeating the test should leave the count unchanged. A matching asset outside the test album is left untouched.

For an actual upload, use `local/fizz admin import FILE`, review with `local/fizz admin show ID`, correct the label if necessary and use `local/fizz admin personal upload ID --confirm`. Only one pending, labeled, unqueued import can be sent. Normal approve and queue commands still target local Artwork. An interrupted placement can leave an asset in the timeline. Retry the same command to reuse a recorded upload. If the upload response was lost, check Immich manually. Fizz will not adopt an unconfirmed duplicate.

Run `local/fizz admin personal disconnect --confirm` to forget the connection, then revoke the key in Immich. This does not delete any remote media. Reconnecting creates a new album.


### Personal labels

Run `local/fizz admin personal tags --enabled --confirm` to apply the reviewed SFW or NSFW label on new personal uploads. Disable with `--disabled`. Immich grants tag access account-wide. Fizz checks the owner, private album membership, checksum and existing labels before assignment. It never removes a tag. A duplicate does not grant permission to label an existing library asset.

If placement succeeds but tagging fails, the upload stays complete. Use `local/fizz admin personal tag ID --confirm` to retry only the label on a verified Fizz-created asset. A conflicting label needs manual review in Immich. Tags are metadata and do not hide photos.
