# Fizz

Review your X likes and bookmarks in a private web app or from the CLI. Choose which photos and videos to save to Immich, then check what was imported, skipped or left for review.

[Hosted app](#hosted-app) · [Quick start](#quick-start) · [Mac setup](local/README.md) · [Runbook](RUNBOOK.md) · [Roadmap](ROADMAP.md)

## How it works

1. **Refresh links.** Fizz reads likes and bookmarks together. A post in both feeds appears once. Removing it from both takes it out of the queue on the next complete refresh.
2. **Review each attachment.** Open the original post or inspect its metadata. You decide whether to download media, import it or skip it.
3. **Check the result.** A local CPU model suggests SFW or NSFW. Uncertain results wait for review. Fizz verifies the uploaded file and its Immich tag before marking the import complete.

The queue shows work still to do. History keeps past decisions and verified imports, even when a post leaves the queue. Refreshing links never deletes an Immich copy or changes your X account.

## Hosted app

Open your protected Fizz address in a browser and sign in through Cloudflare Access. In this mode Fizz runs on the server. You can close Terminal and turn off the setup computer. SSH is for maintenance. The [server guide](deploy/README.md) covers deployment, backup and recovery.

- **Queue** opens one item at a time. Use the arrows or switch to List for source and status filters. **Current** includes completed decisions. **History** also includes past sources.
- **Open on X** takes you to the original. Visible thumbnails may load automatically and can be sensitive. **Preview** asks before fetching the full file. Closing a preview releases the browser copy.
- **SFW** and **NSFW** open an import confirmation for that label. Confirming can put the original in your Immich timeline, including sound and metadata. **Skip** keeps the decision in History. Reopen a skipped item while it is current. Use the ellipsis for Details and Activity.
- **Usage** compares local estimates with an actual monthly total you enter. Open the hosted URL with `#usage` to avoid thumbnail requests. Web reads have local ceilings of $10 per UTC month and 500 requests per UTC day. These limits track estimates, not the provider invoice.
- The owner server runs no scheduled discovery or imports. Refresh links manually. A failed or incomplete refresh cannot establish that a post is gone. Source changes and takedown requests still need prompt attention.

Verify the approved X use case and your rights to the selected media before transferring it. Keep the old Mac service stopped after moving to the server. Never run two copies against the same connected account.

## Local review on Mac

Once the [Mac service](local/README.md) has an admin login and a connected X account, open [Fizz on this Mac](http://127.0.0.1:18787/ui/). Run the command shown in your own tab, then select **Check pairing**. Pairing replaces the previous grant. Shift+Escape locks the tab. A grant ends after 12 hours, a server restart or expiry of the admin login.

- With `local/fizz admin ui CODE --thumbnails`, visible current attachments can load sensitive thumbnails automatically. Uncheck the option before pairing or omit the flag to browse locally without automatic X reads.
- **Preview** asks before downloading one photo or video for this tab. Playback starts muted. Close the preview to release it. No preview is added to Immich. Full previews use the existing 128 MiB media limit.
- Reload the page to pick up CLI changes. **Refresh links** checks membership on X after confirmation. X metadata reads, including those for thumbnails and previews, use the same $10 monthly and 500 daily local ceilings. Nothing runs on a schedule.
- **Details** shows the local ID, classification, source link and last full check. Past entries stay in history without automatic media requests.

Review the attachment and rights before confirming any download. **Assess only** classifies locally. Import and manual labels can put an original in your Immich timeline. A retry can resume a transfer. Approvals expire after two minutes and work once.

## X usage

Open [Usage](http://127.0.0.1:18787/ui/#usage) directly to avoid loading thumbnails, or run `local/fizz admin x usage`. Add `--json` for structured data or `--month YYYY-MM` for a previous UTC month. These reports use local data only.

Fizz groups new X reservations by feature and UTC day. A batch can include multiple posts, an empty page can still reserve budget, and failed reads still count. Earlier reservations appear under **Before tracking**. The amounts exclude hosting, storage and network costs.

To compare, enter the Fizz app’s month-to-date USD spend from the [X Developer Console](https://console.x.com/) in Usage, or run `local/fizz admin x usage --month YYYY-MM --actual-usd AMOUNT --confirm`. Use the same UTC month. Leave it blank if Fizz’s spend cannot be isolated. A credit balance or top-up does not measure spend.

The latest entry for each month is stored locally with the estimate at that moment. Updating the entry replaces the comparison for that month. It never changes the budget or bills the account. Actual spend is monthly, while the feature split is estimated.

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

## Choose a workflow

| Goal | Guide |
| --- | --- |
| Review local files in Docker | [Docker setup and storage](RUNBOOK.md#docker-cli-setup) |
| Try two accounts with generated media | [Offline walkthrough](RUNBOOK.md#build-and-verify) |
| Test a shared album with local Immich | [Mac test stack](local/README.md#run) |
| Connect X and a personal Immich library | [Private Mac pilot](local/README.md#private-x-links) |

## Using the Mac pilot

After connecting your accounts, run a manual refresh. X reads can spend API credits. Check your budget and approved use case first.

```sh
local/fizz admin x refresh --confirm
local/fizz admin x current
local/fizz admin x queue
local/fizz admin x inbox
local/fizz admin x history
```

Use `x current` to see all current outcomes, including completed imports. In the inbox, type `o` to open a post, `n` for the next entry or `q` to leave and resume later. Each transfer requires confirmation. [More CLI commands](local/README.md#history-and-individual-library-imports)

## Project status

Fizz is a **single-owner V0 pilot** built with Go and SQLite. The hosted app and the Mac workflow are alternative installations. The two-user walkthrough uses generated sources. Shared X imports and automatic source cleanup remain disabled. Keep the database, encryption key and CLI output private.

See the [acceptance record and classifier benchmarks](GATES.md) for tested behavior and known limitations. The [roadmap](ROADMAP.md) tracks the remaining release checks.
