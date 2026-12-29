# Fizz

A private review queue for X likes and bookmarks. Choose which photos and videos to save directly to your Immich library, then see what happened to each one.

**v0 · Single-owner pilot**  ·  [Hosted app](#hosted-app) · [Local quick start](#quick-start) · [Usage](#x-usage) · [Roadmap](ROADMAP.md)

## Hosted app

Sign in through Cloudflare Access from your phone or computer. The server runs Fizz, so **you can turn off your Mac**. Everyday use needs no Terminal, SSH session or pairing code. Use SSH for deployment and maintenance. The separate [SSH-only setup](deploy/README.md#server-local-use-over-ssh) requires an open connection.

| In Fizz | What happens |
| --- | --- |
| **Refresh links** | The first check covers both feeds. Later checks stop after a page overlaps the previous window. Choose **Full refresh including removals** to check older posts. Daily checks are off. |
| **Queue** | Review one item at a time or switch to **List** to filter by source and status. Open **…** for Details and Activity. |
| **Open on X** or **Preview** | Visit the original post or tap to load a full preview in Fizz. Closing the preview releases the browser copy. The private server keeps an encrypted copy for subsequent previews and imports. Previewing alone never imports a file. |
| **SFW** or **NSFW** | Tap a tag once to approve and start the individual import. The original goes into your Immich timeline with its metadata and any audio. No album is required. |
| **Skip** | Record the decision without changing X. You can reopen a skipped item while it is current. |
| **Usage** | See estimated resource charges, the monthly spend you enter and the local request budget separately. Open the app with `#usage` to avoid thumbnail requests. |

Fizz skips text-only posts using attachment fields from the feeds. Checking feeds and inspecting new links can use X credits. Fizz saves the first public response for each eligible post, including creator details and media references, in the encrypted owner database. It fetches the small thumbnail when shown and the original only on an approved preview or transfer. Each file is encrypted separately and reused across sessions and restarts. Visible thumbnails can contain sensitive material. Fizz never unlikes or unbookmarks posts.

Saved cards are snapshots. They can become stale. No scheduled checks run. Use the original link to review changes. An expired media link or missing snapshot will not trigger a paid fallback. Older items without saved details are marked unavailable. The Fizz recovery archive excludes these snapshots and files. Keep the server database and its key protected and back up Immich separately.

## What stays in the queue?

**Queue** shows outstanding work. **Current** includes completed decisions for posts still liked or bookmarked. **History** also includes past sources, skips and verified imports.

If you remove a like but keep the bookmark, the post stays current. Once it leaves both feeds, the next complete refresh takes it out of the queue. An incomplete refresh cannot establish that a post is gone. Refreshing leaves your history and Immich files intact.

Fizz verifies the file and tag in Immich before marking an import complete. Its local CPU classifier can suggest a label. Uncertain results need review, and sampled video frames can miss sensitive content.

## Choose a setup

| Goal | Start here |
| --- | --- |
| Try a file without X or Immich credentials | [Docker quick start](#quick-start) |
| Connect X and a personal Immich library | [Mac setup](local/README.md#private-x-links) |
| Move an existing owner database to a server | [Server setup, backup and recovery](deploy/README.md) |
| Try two accounts with generated media | [Offline walkthrough](RUNBOOK.md#build-and-verify) |
| Test a shared album with local Immich | [Mac test stack](local/README.md#run) |

Keep the Mac service stopped after moving to the server. Never run two installations against the same connected account. The commands below target a local installation.

## Quick start

For a local review session on Linux or macOS, install Docker with Compose and run these commands from the checkout.

```sh
./setup
./setup admin status
```

Try a file you own, then stop the server when finished.

```sh
./setup admin import ./photo.jpg
./setup admin list --source manual
./setup stop
```

The Docker setup keeps files in a local volume and runs the classifier on CPU. It needs no X or Immich credentials. Use `./setup start` to resume.

## Local review on Mac

Once the [Mac service](local/README.md) has an admin login and a connected X account, open [Fizz on this Mac](http://127.0.0.1:18787/ui/). Run the command shown in your own tab, then select **Check pairing**. Pairing replaces the previous grant. Shift+Escape locks the tab. A grant ends after 12 hours, a server restart or expiry of the admin login.

- With `local/fizz admin ui CODE --thumbnails`, visible current attachments can load sensitive thumbnails automatically. Uncheck the option before pairing or omit the flag to browse locally without automatic X reads.
- **Preview** authorizes saving one encrypted photo or video on the Fizz server. Playback starts muted. Close the preview to release it. No preview is added to Immich. Full previews use the existing 128 MiB media limit.
- Reload the page to pick up CLI changes. **Refresh links** checks membership on X after confirmation. Feed and new post reads use the same $10 monthly and 500 daily local ceilings. Nothing runs on a schedule.
- **Details** shows the local ID, classification, source link and last full check. Past entries stay in history without automatic media requests.

Review the attachment and rights before confirming any download. Choosing a label approves the download and saves the original with that label after local inspection. A retry can resume a transfer. Approvals expire after two minutes and work once.

### Mac CLI

After connecting your accounts, run a manual refresh. X reads can spend API credits. Check your budget and approved use case first.

```sh
local/fizz admin x refresh --confirm
local/fizz admin x current
local/fizz admin x queue
local/fizz admin x inbox
local/fizz admin x history
```

Use `x current` to see all current outcomes, including completed imports. In the inbox, type `o` to open a post, `n` for the next entry or `q` to leave and resume later. Each transfer requires confirmation. [More CLI commands](local/README.md#history-and-individual-library-imports)

## X usage

Web reads have local limits of $10 per UTC month and 500 requests per UTC day. These limits use estimates and cannot guarantee a cap on the provider invoice.

Open [Usage](http://127.0.0.1:18787/ui/#usage) directly to avoid loading thumbnails, or run `local/fizz admin x usage`. Add `--json` for structured data or `--month YYYY-MM` for a previous UTC month. These reports use local data only.

The estimate counts returned posts, users, media and owned reads once per type and UTC day. It uses [X list prices](https://docs.x.com/x-api/getting-started/pricing) and assumes owner pricing for likes and bookmarks. It starts at the first tracked read, with no backfill. Reports expose only totals. The encrypted account record uses daily fingerprints to recognize repeats and replaces them on the next day with reads. X may charge differently.

Fizz groups new X reservations by feature and UTC day. A batch can include multiple posts, an empty page can still reserve budget, and failed reads still count. Earlier reservations still count toward the local limit. Usage shows only tracked activity by feature and date. The amounts exclude hosting, storage and network costs.

To compare, enter the Fizz app’s month-to-date USD spend from the [X Developer Console](https://console.x.com/) in Usage, or run `local/fizz admin x usage --month YYYY-MM --actual-usd AMOUNT --confirm`. Use the same UTC month. Leave it blank if Fizz’s spend cannot be isolated. A credit balance or top-up does not measure spend.

The latest entry for each month is stored locally with the budget reserved at that moment. Updating the entry replaces the previous total. It never changes the budget or bills the account. The feature breakdown counts requests, not charges.

## Project status

Fizz runs on Go and SQLite. The hosted pilot supports one owner. Shared X imports and automatic source cleanup remain disabled.

- **Release checks.** A live import through the hosted UI and an isolated reconnect test remain open. The [acceptance record](GATES.md) covers tested behavior and classifier limits.
- **X permissions.** Confirm that your approved use case covers previews, classification, storage and retention before using those features. Only transfer media you have permission to copy. Source changes and takedown requests need manual attention.
- **Recovery.** Encrypted Fizz backups run on demand. Back up Immich originals separately. Keep the database, encryption key and CLI output private.

See the [v0 checklist](ROADMAP.md#v0-release-checklist) for remaining work and the [runbook](RUNBOOK.md) for local operations.
