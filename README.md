# Fizz

Review your X likes and bookmarks in a terminal. Choose which photos and videos to save to Immich, then check what was imported, skipped or left for review.

[Quick start](#quick-start) · [Mac setup](local/README.md) · [Runbook](RUNBOOK.md) · [Roadmap](ROADMAP.md)

## How it works

1. **Refresh links.** Fizz reads likes and bookmarks together. A post in both feeds appears once. Removing it from both takes it out of the queue on the next complete refresh.
2. **Review each attachment.** Open the original post or inspect its metadata. You decide whether to download media, import it or skip it.
3. **Check the result.** A local CPU model suggests SFW or NSFW. Uncertain results wait for review. Fizz verifies the uploaded file and its Immich tag before marking the import complete.

The queue shows work still to do. History keeps past decisions and verified imports, even when a post leaves the queue. Refreshing links never deletes an Immich copy or changes your X account.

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
