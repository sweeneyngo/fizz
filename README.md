# Fizz

A small, self-hosted, CLI-first Go service for turning social-media likes and bookmarks into a review queue and transferring approved, eligible photos/videos to a shared Immich album. This repository is a specification; implementation has not started.

## Goal and workflow

Two people use Fizz on one server. Each has their own X and Immich account. Sweeney is an admin; the second person is a member. Both explicitly opt into the workflow. They can continue liking/bookmarking on X normally, then review their queue via CLI. Fizz imports approved items to their own Immich account and adds them to an existing shared album. Only after every selected attachment is verified and the album operation succeeds does Fizz remove the corresponding like/bookmark, if the account owner opted into cleanup. Never clear an entire source list indiscriminately.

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

## Proposed CLI (acceptance contract, not implemented)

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

## Implementation backlog (agent-ready)

### M0 — Feasibility (start here; integration gates)
- [ ] T01 X access and compliance spike: verify available read/cleanup endpoints, scopes, OAuth refresh, actual API pricing, source rights and sharing/deletion obligations. Produce a short decision with official references and explicit go/no-go for real media and auto-cleanup. Use mock responses; no live credentials needed for development. Acceptance: confirmed API interface, pagination, ownership check, cost controls and policy-compatible use-case approval process; if not approved, link-only fallback.
- [ ] T02 Immich round-trip spike: on a test instance/account, using generated fixture photos/videos only and authorized testing, verify upload, exact duplicate response, asset lookup, album add permissions for the two separate users, metadata and cleanup behavior; document version and limitations. Acceptance: repeat import does not create extra copies in the same owner library; correct shared album ownership and editor access; cross-account duplicate behavior explicitly tested. This spike can run in parallel with T01.

### M1 — Foundation (T03 first; other work may stub interfaces)
- [ ] T03 Scaffold Go module, typed domain models, interfaces and SQLite migrations. Add a minimal Docker image/compose and environment example (no secrets); mock adapters. Acceptance: service boots, DB migration is repeatable, typed state transitions reject invalid changes, tests run locally.
- [ ] T04 Fizz auth and permissions: invite-only admin/member, scoped access policies, delegated consent and revocation, secure connection storage. Acceptance: two-person authorization matrix tests; member cannot see/change admin or other member; admin cannot bypass grants/protected content or retrieve secrets; revocation stops pending work. Own auth package.
- [ ] T05 X adapter: OAuth callback, refresh and encrypted connection persistence via auth interface; typed paginated likes/bookmarks retrieval and individual removal. Acceptance: fake HTTP API exercises pagination, 401/429, token expiry, duplicate membership, consent checks, no raw tokens in logs. Real access gated by T01. Own source/x.
- [ ] T06 Immich adapter: key validation, upload/duplicate handling, get asset and add to shared album; typed safe errors. Acceptance: mock tests cover new, duplicate, partial, wrong owner, inaccessible album and version mismatch. Real use gated by T02. Own destination/immich.

### M2 — End-to-end queue (T03 interfaces stable; T04–T06 merge before live path)
- [ ] T07 Discovery worker: idempotent sync, user source settings, lease/backoff, cost caps and optional schedule. Acceptance: overlapping likes/bookmarks produce one post with separate memberships; pagination/restart safe; independent user queues; disabled/revoked account never polls. Own jobs/discovery.
- [ ] T08 Transfer + cleanup worker: durable attachment jobs, hash and duplicate result verification, album placement, source cleanup after owner consent; no destructive batch calls. Acceptance: two-attachment partial failure never removes source; restart after upload/album/cleanup failure never duplicates successful work; no source cleanup on skip, rejected rights, revoke or wrong destination. Own jobs/transfer.
- [ ] T09 Source compliance reconciliation: retained source mapping, update/deletion workflow, per-source safe ownership checks. Acceptance: source-delete, edit and newly protected test cases; deadlines/failed checks visible; unrelated/shared multi-reference media preserved unless removal required and authorized. No real retention until this policy gate is satisfied. Own jobs/compliance.
- [ ] T10 CLI and API: implement commands above, scoped authentication, readable list/status and JSON, dry-run and explicit bulk scope, preview/link metadata. Acceptance: admin/member end-to-end tests, meaningful errors and exit codes, no secret output, all commands work with fake adapters. Own cmd/fizz and httpapi.

### M3 — Release candidate
- [ ] T11 Docker runbook and security checks: persistent volumes, HTTPS or private access, backup/restore, key rotation, secrets, budget limits, health check. Acceptance: clean installation + restart/restore on test server; no secrets in git/image; two users can disconnect safely; clear setup/permissions for shared album.
- [ ] T12 Acceptance walkthrough: two authorized test users, synthetic non-copyright fixtures, process overlapping likes/bookmarks, duplicate, multi-attachment failure, retry and cleanup, explicit opt-out; demonstrate one shared album and per-user ownership. Use mock source until official approval and real consent. Only run live approved tests on dedicated test accounts. Report what was verified and blocked. Stop at working CLI; gather feedback before building GUI.

## Engineering workflow

Keep work small and parallelizable after T03 contracts; use component-owned packages and minimal integration changes. No repeated heavy local/full CI per change. Per PR run gofmt check, go vet and targeted Go tests; hosted CI runs go test ./... and build; use deterministic httptest/temporary SQLite, no network credentials or actual external account actions. Batch integration and cross-platform container tests at milestone boundaries. Use ordinary PRs, document material decisions or blockers in issues/README, do not duplicate logs. Do not merge failing changes or bypass permission/security gates. Review only changed risks. No production deployment or external account mutations without owner authorization.

Estimate: 2–4 focused development days for a functional mock-backed CLI, with real access approval, compliance and round-trip validation potentially adding time. Priority is a reliable and maintainable workflow rather than feature breadth.
