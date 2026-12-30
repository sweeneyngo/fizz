# Fizz roadmap

[Overview](README.md) · [Acceptance record](GATES.md) · [Runbook](RUNBOOK.md)

## V0 release checklist

The hosted pilot serves one owner through Cloudflare Access. Scheduled X checks are off. Daily encrypted backups are enabled. The CLI and local two-user walkthrough remain available separately. The original brief below records earlier scope decisions.

| Area | Verified | Still open |
| --- | --- | --- |
| Web review | Signed-in desktop and phone-width checks, signed-out denial, direct post links, single and list views, approval dialogs | Confirm one authorized transfer in the hosted UI. Check the exact file, tag and history outcome in Immich. |
| Discovery | Read-only likes and bookmarks, historical pagination, membership refresh and durable decisions | Confirm the original X use case, including display, offline copies, inference and retention. Resolve change and removal obligations before broader use. |
| Recovery | Simulated token rotation, Access expiry and incomplete feeds. Local two-user recovery with generated sources | Verify reconnect on an isolated installation without invalidating the live account. |
| Classifier | CPU inference, threshold checks, repeatability on generated benign scenes, sampled video checks | Missed NSFW cases remain unmeasured. Keep uncertain decisions manual. |
| Operations | [Daily encrypted backups](deploy/README.md#daily-encrypted-backups) keep 30 verified snapshots. An isolated restore served saved thumbnails and creator IDs offline. | Verify off-host recovery and back up Immich originals separately. |

## After V0

Consider additional users or sources only after confirming permissions, isolation and retention. Keep unattended imports and destructive X actions disabled.

## Original design and acceptance criteria

The original brief below preserves task IDs, proposed commands and acceptance criteria. Its checkboxes are historical. Use the checklist above for current priorities and the [Mac guide](local/README.md) for supported commands. The V0 scope supersedes older references to V0.5.

<details>
<summary>Read the full design brief and task breakdown</summary>

## V0 release scope (latest owner decisions, December 27, 2026)

This section supersedes older V0.5 terminology and the original no-ML assumption: ship the CLI and two-user import workflow with lightweight NSFW tagging as the only ML feature. Stop at V0 when the acceptance walkthrough passes; do not build speculative later features. No GUI, custom training, general tag generation, cross-account deduplication, Discord/Telegram integration or additional source adapters in V0. Keep the core deliberately small.

### V0 autotag

- Classify each eligible asset locally before shared-album placement: SFW, NSFW, or needs review. Treat source sensitivity metadata as a hint, not a definitive label. Apply confirmed labels using Immich's native tags (https://docs.immich.app/features/tags/); display confidence, model version and manual override in the CLI. Needs-review, unreadable, missing model or inference failures must never silently become SFW; keep them pending for a user decision. Do not display sensitive previews by default; respect each user's grants and sharing consent. An NSFW label is not a determination of legality, age or permission to retain content, and does not bypass the source eligibility gate.
- Keep inference private and CPU-only; no media sent to third-party AI services, no GPU requirement, no model training or fine-tuning, no heavy Python/PyTorch stack. Prefer an existing compatible ONNX/TFLite or similarly compact runtime, called behind one typed Go classifier interface with a deterministic mock. Pin the model version, hash, license, label order and preprocessing; validate allowed inference use under source terms before operating on real X media. Avoid vendoring big model binaries in Git; document controlled download and verify digest.
- **Update, December 29, 2026:** Fizz now uses a 22.6 MB model, above the target below, because the smaller one missed NSFW media. Only the owner can label media SFW. See [the classifier decision](GATES.md#classifier-decision).
- Weight-size target under 10 MB, ideally under 3 MB, stretch goal near 1 MB only without meaningful quality loss. Distinguish downloaded weights, incremental runtime/container size, peak memory and CPU latency. Compare the existing [NSFWJS MobileNetV2 (~2.6 MB)](https://github.com/SashiDo/content-moderation-image-api), [Marqo INT8 ONNX (~6.7 MB)](https://huggingface.co/kasimtmc/nsfw-image-detection-384-onnx) and [original Marqo (~22.4 MB)](https://huggingface.co/Marqo/nsfw-image-detection-384) as reference candidates, not promises of accuracy. Verify actual artifact and license. Prefer the smallest candidate that meets quality on a modest permitted evaluation batch of photos, illustrations and borderline safe material. Report false negatives, false positives, uncertain rate and latency; compare against human-confirmed labels. Avoid obtaining restricted material for tests. No custom compression research unless owners later ask; a 1 MB digit classifier does not establish feasibility on diverse images.
- For animated GIFs/video, inspect a bounded sample of decoded frames (configurable resource/time cap); any high-risk frame triggers NSFW or review. Invalid/incomplete/unsupported footage goes to needs review. Frame sampling is imperfect and does not prove the whole video safe. Do not download protected music or unauthorized material. Process and discard temporary data responsibly. Cache inference by checksum plus model and threshold version within the authorized owner's scope; do not repeat inference unnecessarily after successful import. Manual label wins over new model inference. Verify tags and album placement alongside asset existence before considering the transfer complete; independently retry tagging/album operations without re-uploading. No automatic deletion based solely on classifier output.

Suggested independent tasks (add to existing backlog, no extra milestone):
- [ ] T13 Lightweight classifier spike (M0, parallel with T01/T02): choose the smallest practical pretrained model using small permitted representative examples; measure artifact size, runtime footprint, CPU latency, confusion counts and needs-review rate; document rationale, limits, model license, threshold, and safe fallback. No training, no large dataset, no live protected-content retrieval. Acceptance: reproducible benchmark command and one candidate chosen, or clear manual review fallback if no suitable candidate.
- [ ] T14 V0 tagging integration (M2, depends on T03/T13; coordinate T06/T08/T10): local classifier adapter, typed per-attachment status and manual override, bounded image/video classification, native tag application and verification. Acceptance: mock tests cover safe/unsafe/uncertain, errors, partial video decode, manual override, user permission, zero duplicate inference on retry, tag failure preventing source cleanup. Real model check once per milestone, no heavy model evaluation on every PR. Extend T12 with an authorized synthetic/benign test upload and tag verification; model real-content accuracy tested separately on permitted examples. Estimated additional effort: roughly half to one day for images and another day for video/validation, subject to runtime compatibility.

### Duplicate policy (confirmed)

Use Immich for same-owner exact-byte deduplication and Fizz for source/post/attachment idempotency. [Immich detects duplicates per user](https://docs.immich.app/features/partner-sharing/); each account may own its own copy even in the shared album. This is acceptable in V0. Do not build cross-account duplicate reuse, similarity indexing or merging. A duplicate upload response is not enough: verify the asset exists, is usable (not trashed), accessible to the correct owner and added to the target album. Test repeat upload for A and B independently and a shared album; if cleanup fails retry it without another upload. Keep existing T02/T08 tests lean.

### Future extension points (explicitly deferred)

- V1 autotag: classify against a user-specified fixed vocabulary, multi-label scores and manual edits. V2: open-ended generated tags only if useful beyond Immich semantic search. Do not build either now. Use a generic small classification result/tag representation, not a speculative ML platform.
- Other source platforms (e.g. Reddit/Bluesky, authorized share URLs) should implement the existing source adapter interface: connect/authorize, pull saved items and attachments, capability-aware cleanup and reconciliation; obey each provider's official APIs, data permissions, rate limits and retention rules. No source-specific assumptions in the core; no extra connectors or plugin marketplace for V0.
- Discord webhooks and Telegram bots could notify users of new items, failed jobs or completed imports, and issue authorized queue commands later. Keep CLI and any future UI/bot transport thin: the authenticated server's typed command/service layer owns authorization, consent, idempotency and state transitions. A notification adapter can consume simple job-result events later; no event bus or chatbot in V0. Require explicit enrollment linking chat identity to a Fizz account, verify recipient/audience, preserve admin/member grants, prevent replay, never expose secrets or private/sensitive media in notifications, and require explicit confirmation for bulk or destructive operations. Bots must not bypass provider consent or send unsolicited messages. Future platform choices are independent of current release readiness.




## Goal and workflow

Two people use Fizz on one server. Each has their own X and Immich account. One person is an admin and the other is a member. Both explicitly opt into the workflow. They can continue liking/bookmarking on X normally, then review their queue via CLI. Fizz imports approved items to their own Immich account and adds them to an existing shared album. Only after every selected attachment is verified and the album operation succeeds does Fizz remove the corresponding like/bookmark, if the account owner opted into cleanup. Never clear an entire source list indiscriminately.

    X account A -> queue A -> Immich account A --+
                                                +-> shared album
    X account B -> queue B -> Immich account B --+

## Product decisions

- CLI first; no GUI, mobile app, AI, broad platform integrations, or public signup in V0.5. Future simple gallery consumes the same authenticated API.
- Go, SQLite, one Dockerized server with persistent database, one CLI binary (macOS/Windows/Linux). Single deployment; no Redis, message broker, Kubernetes or microservices.
- Support likes and bookmarks as independent opt-in sources, manual refresh and on-visit refresh; optional configurable background polling (default off). Source actions are individually configurable; no automated liking. Future manual share-link and other platforms use adapters.
- Admin can see and manage both queues only within the member's explicit delegated access. Member can see/manage only their own queue, upload destination, consent, and sync preferences. Admin cannot retrieve someone else's tokens, override their cleanup consent, or access protected/private posts they are not entitled to see.
- Each user authorizes their X connection via OAuth using their own account; no sharing passwords or copying browser cookies. Each supplies their own least-privilege Immich API key once, through a secure input. Never commit secrets or expose them in logs, CLI output, URLs or error messages. Encrypt credentials at rest using a separately configured server key; support revoke/disconnect/pause. Separate Fizz login/session from external OAuth grants. Invitation-only enrollment, server-side authorization, HTTPS, safe default listen address.
- Explicit owner consent required for delegated admin review, automated source cleanup, and shared album destination. The user can revoke consent immediately. Only eligible shareable media can enter the shared album; do not ingest protected posts, DMs, or restricted/copyright-ineligible media. Retain attribution and original source ID/URL. Use official APIs only; no scraping or evading rate limits.

## Important feasibility gate (before real integrations)

X's developer agreement/policy requires the intended use to be disclosed and approved; access via API is not a license to permanently store arbitrary content. Offline X-derived content must track source edits, deletion and privacy changes, including timely removal when required. Do not promise immutable archives. Validate the use case, allowed media retention, configured access tier, and authorized shared-album use; record what was actually confirmed. If disallowed or unclear, stop that operation; use link-only queues or separately user-provided/authorized files instead. No real live requests or account writes until actual owners consent and credentials are configured. Test with generated non-music fixtures and mocks.

References (recheck against actual API versions):
- X: https://docs.x.com/x-api/posts/bookmarks/introduction, https://docs.x.com/x-api/users/get-liked-posts, https://docs.x.com/x-api/getting-started/pricing, https://docs.x.com/fundamentals/authentication/oauth-2-0/user-access-token
- X rules: https://docs.x.com/developer-terms/agreement, https://docs.x.com/developer-terms/policy, https://help.x.com/en/rules-and-policies/x-automation
- Immich: https://docs.immich.app/guides/python-file-upload/, https://docs.immich.app/features/command-line-interface/, https://docs.immich.app/features/sharing/

## Architecture and data model

Suggested packages: cmd/fizz (CLI), cmd/fizz-server (HTTP API and worker), internal/domain (typed models/state machine), internal/store (SQLite migrations, transactions), internal/auth (sessions and owner grants), internal/source/x (OAuth and API), internal/destination/immich (API), internal/jobs (poll, transfer, reconciliation), internal/httpapi. Small interfaces and test doubles. Keep core domain independent from network and CLI.

- Users: id, role (admin/member), enabled, grants, session hashes. Connections: user_id, provider, encrypted tokens, scopes, account identity, sync preference, cleanup consent/version, status. Immich connection includes instance/album IDs and key; verify user's ownership and album editor permission.
- Posts/queue items: unique (user_id, source, post_id); source membership (liked/bookmarked) separate so overlap creates one item, not two. Only retain permitted metadata; source URL, author, post date, attachment count. Store source memberships observed, last sync, approval and actor, disposition, retries. Text-only/unsupported items can remain links; never silently remove their source action.
- Attachments: source media ID, MIME, size, optional checksum, destination owner/asset ID, album membership, lifecycle status. Avoid permanent staging of binaries; use bounded temporary files, clean after transfer. Protect against path traversal, SSRF, huge files and unsafe MIME; strict configured origins and validated redirects.
- Jobs: unique operation key, lease, attempts, retry-after, last sanitized error; recover expired leases on restart. One worker process and bounded concurrency. Per-user costs/limits. Preserve source-to-destination mapping for compliance without exposing private data.
- Audit: actor, subject, item, operation, result, time; no credentials, private content, or raw tokens.

## Queue and transfer lifecycle

    discovered -> pending review -> approved -> transferring
       |                 |                        |
       |                 +-> dismissed            +-> retryable failure
       |                                          |
       +-> unavailable                            v
                                            verified -> cleanup pending -> complete

- Sync: explicit pull at login/list when stale; manual sync; optional scheduled sync only if enabled. Fetch paginated X lists, upsert source membership by user/post, handle both sources, reconcile user-removed memberships only after a complete scan, tolerate interruptions. Cache queue, rate-limit, handle 429/Retry-After, cap spend per user and avoid fetching unchanged backlog repeatedly. X's owner-read discount applies only to the app owner; budget other user's reads separately. Do not rely on a bookmark webhook unless officially supported and verified. Refresh tokens securely and handle revocation.
- Review: list filters (user, source, status, date), inspect post URL/metadata with permission, select IDs or explicit bulk approval scoped to a user, select album; dismiss retains source by default. User can explicitly request cleanup of dismissed items separately; never implicitly remove them. Revalidate source access and applicable media rights before transfer.
- Transfer: fetch only explicitly eligible, authorized media using documented APIs; map each selected attachment to its destination, verify returned asset and correct album membership. Preserve attribution/date where supported; check file size, type and checksum. No permanent archive of arbitrary external content; no protected music retrieval. Use source/attachment IDs for job idempotency. Let Immich handle byte-identical upload deduplication where supported, but verify duplicate result resolves to the correct accessible asset and album. Do not assume cross-user deduplication: two destination accounts may own separate copies. Track per-user source membership and destination asset IDs in Fizz; optional shared-album cross-user duplicate reuse only if it is authorized, verified, and preserves ownership and source compliance. No separate image similarity engine in V0.5.
- Cleanup: only after all selected attachments and album placement are verified; only with that owner's consent and relevant current source membership. Remove individually using the documented endpoint, record acknowledged result, then complete. Do not remove unrelated likes/bookmarks. If upload partially succeeds, retry only remaining work. If cleanup fails, keep verified assets and retry cleanup independently without uploading again. If user cancels or revokes consent, stop pending jobs before more external changes.
- Compliance: keep source mapping and periodically revalidate API-derived retained content, independently of discovery sync; record policy obligations and configured limit. Update/remove only Fizz-managed affected assets and associated album entries promptly when required, never delete unrelated user media or shared deduped assets without verifying ownership/reference scope. If a request requires removal, honor required deadline. No ability to maintain compliance = don't retain media via that source.

## CLI acceptance contract

    fizz login
    fizz connect x
    fizz connect immich
    fizz config sync --source bookmarks --enabled
    fizz config sync --source likes --enabled
    fizz sync --user me
    fizz sync --all                  # admin with grants
    fizz list --user all --status pending
    fizz show <id>
    fizz approve <id> --album Artwork
    fizz approve --all --user me --dry-run
    fizz dismiss <id>
    fizz status
    fizz retry <id>
    fizz disconnect x

Return clear tables and optional --json for scripts. Confirm bulk approval/cleanup scope; read-only commands never mutate content except explicitly configured stale discovery sync. Only server talks to providers; CLI authenticates to Fizz API, not SQLite or server shell. Store CLI session token in OS credential storage or restricted local config.

## Original task breakdown

### M0 · Feasibility (start here; integration gates)
- [ ] T01 X access and compliance spike: verify available read/cleanup endpoints, scopes, OAuth refresh, actual API pricing, source rights and sharing/deletion obligations. Produce a short decision with official references and explicit go/no-go for real media and auto-cleanup. Use mock responses; no live credentials needed for development. Acceptance: confirmed API interface, pagination, ownership check, cost controls and policy-compatible use-case approval process; if not approved, link-only fallback.
- [ ] T02 Immich round-trip spike: on a test instance/account, using generated fixture photos/videos only and authorized testing, verify upload, exact duplicate response, asset lookup, album add permissions for the two separate users, metadata and cleanup behavior; document version and limitations. Acceptance: repeat import does not create extra copies in the same owner library; correct shared album ownership and editor access; cross-account duplicate behavior explicitly tested. This spike can run in parallel with T01.

### M1 · Foundation (T03 first; other work may stub interfaces)
- [ ] T03 Scaffold Go module, typed domain models, interfaces and SQLite migrations. Add a minimal Docker image/compose and environment example (no secrets); mock adapters. Acceptance: service boots, DB migration is repeatable, typed state transitions reject invalid changes, tests run locally.
- [ ] T04 Fizz auth and permissions: invite-only admin/member, scoped access policies, delegated consent and revocation, secure connection storage. Acceptance: two-person authorization matrix tests; member cannot see/change admin or other member; admin cannot bypass grants/protected content or retrieve secrets; revocation stops pending work. Own auth package.
- [ ] T05 X adapter: OAuth callback, refresh and encrypted connection persistence via auth interface; typed paginated likes/bookmarks retrieval and individual removal. Acceptance: fake HTTP API exercises pagination, 401/429, token expiry, duplicate membership, consent checks, no raw tokens in logs. Real access gated by T01. Own source/x.
- [ ] T06 Immich adapter: key validation, upload/duplicate handling, get asset and add to shared album; typed safe errors. Acceptance: mock tests cover new, duplicate, partial, wrong owner, inaccessible album and version mismatch. Real use gated by T02. Own destination/immich.

### M2 · End-to-end queue (T03 interfaces stable; T04–T06 merge before live path)
- [ ] T07 Discovery worker: idempotent sync, user source settings, lease/backoff, cost caps and optional schedule. Acceptance: overlapping likes/bookmarks produce one post with separate memberships; pagination/restart safe; independent user queues; disabled/revoked account never polls. Own jobs/discovery.
- [ ] T08 Transfer + cleanup worker: durable attachment jobs, hash and duplicate result verification, album placement, source cleanup after owner consent; no destructive batch calls. Acceptance: two-attachment partial failure never removes source; restart after upload/album/cleanup failure never duplicates successful work; no source cleanup on skip, rejected rights, revoke or wrong destination. Own jobs/transfer.
- [ ] T09 Source compliance reconciliation: retained source mapping, update/deletion workflow, per-source safe ownership checks. Acceptance: source-delete, edit and newly protected test cases; deadlines/failed checks visible; unrelated/shared multi-reference media preserved unless removal required and authorized. No real retention until this policy gate is satisfied. Own jobs/compliance.
- [ ] T10 CLI and API: implement commands above, scoped authentication, readable list/status and JSON, dry-run and explicit bulk scope, preview/link metadata. Acceptance: admin/member end-to-end tests, meaningful errors and exit codes, no secret output, all commands work with fake adapters. Own cmd/fizz and httpapi.

### M3 · Release candidate
- [ ] T11 Docker runbook and security checks: persistent volumes, HTTPS or private access, backup/restore, key rotation, secrets, budget limits, health check. Acceptance: clean installation + restart/restore on test server; no secrets in git/image; two users can disconnect safely; clear setup/permissions for shared album.
- [ ] T12 Acceptance walkthrough: two authorized test users, synthetic non-copyright fixtures, process overlapping likes/bookmarks, duplicate, multi-attachment failure, retry and cleanup, explicit opt-out; demonstrate one shared album and per-user ownership. Use mock source until official approval and real consent. Only run live approved tests on dedicated test accounts. Report what was verified and blocked. Stop at working CLI; gather feedback before building GUI.

## Engineering workflow

Keep work small and parallelizable after T03 contracts; use component-owned packages and minimal integration changes. No repeated heavy local/full CI per change. Per PR run gofmt check, go vet and targeted Go tests; hosted CI runs go test ./... and build; use deterministic httptest/temporary SQLite, no network credentials or actual external account actions. Batch integration and cross-platform container tests at milestone boundaries. Use ordinary PRs, document material decisions or blockers in issues/README, do not duplicate logs. Do not merge failing changes or bypass permission/security gates. Review only changed risks. No production deployment or external account mutations without owner authorization.

</details>
