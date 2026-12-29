# Fizz

Fizz is a private, single-owner app for saving photos and videos from your X likes and bookmarks to [Immich](https://immich.app/). You choose what to keep. Fizz leaves your likes and bookmarks alone.

## Save media

On a hosted installation, sign in from your phone or computer. The server handles imports.

1. **Refresh links** to find new posts. Use **Full refresh including removals** to check older likes and bookmarks too.
2. Open **Queue** to review each attachment. **Preview** opens the original without adding it to Immich.
3. Tap **SFW** or **NSFW** to save the original to your Immich timeline with that tag. **Skip** leaves it out.

**Current** shows posts still liked or bookmarked at the last check. **History** keeps earlier decisions and import results. Removing a like or bookmark never deletes your Immich copy.

## What costs money?

Checking feeds and loading new post details can spend X credits. Fizz saves post text, creator details and thumbnails as it loads them. Reopening a saved card uses the local copy. Saved details can go stale.

**Usage** estimates costs from tracked reads. For actual spend, check the Fizz app in the [X Developer Console](https://console.x.com/).

## Get started

| I want to… | Guide |
| --- | --- |
| Try Fizz without X or Immich credentials | [Docker quick start](RUNBOOK.md#docker-cli-setup) |
| Connect X and Immich on a Mac | [Mac setup](local/README.md) |
| Run Fizz on a private server | [Server setup](deploy/README.md#install-and-recover) |

Before connecting X, check that your approved use covers storage and classification. Only save media you have permission to copy. Run one installation per connected account.

## Backups

Once enabled, [daily encrypted backups](deploy/README.md#daily-encrypted-backups) keep the latest 30 verified snapshots, including history, saved post details and thumbnails. [Restoring Fizz](RUNBOOK.md#private-owner-recovery) works offline. Back up Immich originals separately.

[Roadmap](ROADMAP.md) · [Test coverage and limits](GATES.md) · [Runbook](RUNBOOK.md)
