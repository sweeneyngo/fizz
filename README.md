# Fizz

Review your X likes and bookmarks in a terminal or a local browser. Choose which photos and videos to save to Immich, then check what was imported, skipped or left for review.

[Quick start](#quick-start) · [Mac setup](local/README.md) · [Runbook](RUNBOOK.md) · [Roadmap](ROADMAP.md)

## How it works

1. **Refresh links.** Fizz reads likes and bookmarks together. A post in both feeds appears once. Removing it from both takes it out of the queue on the next complete refresh.
2. **Review each attachment.** Open the original post or inspect its metadata. You decide whether to download media, import it or skip it.
3. **Check the result.** A local CPU model suggests SFW or NSFW. Uncertain results wait for review. Fizz verifies the uploaded file and its Immich tag before marking the import complete.

The queue shows work still to do. History keeps past decisions and verified imports, even when a post leaves the queue. Refreshing links never deletes an Immich copy or changes your X account.

## Local review on Mac

Once the [Mac service](local/README.md) has an admin login and a connected X account, open [Fizz on this Mac](http://127.0.0.1:18787/ui/). Run `local/fizz admin ui CODE` from your checkout using the code shown in your own tab. Select **Check pairing**. Pairing replaces the previous grant. Lock the tab when finished. A grant ends after 12 hours, a server restart or expiry of the admin login.

**Reload saved data** reads the same index as the CLI. **Refresh links** requests a paid X check after confirmation. Manual web actions use local ceilings of $10 per UTC month and 500 requests per UTC day. No automatic checks are enabled. The artwork is decorative. **Open on X** visits the original post in a separate tab.

Review the attachment and rights before confirming any download. **Assess only** classifies locally. Import and manual labels can put an original in your Immich timeline. A retry can resume a transfer. Approvals expire after two minutes and work once.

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

Fizz is a **V0 CLI preview** built with Go and SQLite. Live connections are for one operator on a trusted Mac. Shared X imports and automatic source cleanup remain disabled. Keep the database, encryption key and CLI output private.

See the [acceptance record and classifier benchmarks](GATES.md) for tested behavior and known limitations. The [roadmap](ROADMAP.md) tracks the remaining release checks.
