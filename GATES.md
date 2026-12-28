# V0 acceptance record

**Enabled** Two local accounts, invitation and session rotation, consent, discovery, review, approval, duplicate resolution, tagging, placement, individual cleanup, retry and source changes. The default mode simulates both providers. An explicit Mac test mode runs real Immich 4.0.1 on loopback. Each account has an isolated library. Both reference the same simulated Artwork album. The server commits a command and its fixture effects in a single SQLite transaction. The one-process worker serializes commands. A crashed fixture transaction rolls back. This design cannot guarantee atomicity across real external services.

**Blocked** Personal Immich libraries, live X integrations, real content retention, real cleanup and real model inference. No runtime flag changes this. No owner credentials, test server or approved evaluation batch were supplied. Only the dedicated local Immich server was contacted. The X contract uses an injected transport and a reserved .invalid domain. Local Immich uses a fixed loopback endpoint. OAuth and encrypted credential helpers are exercised in isolation. They are not a live onboarding path.

## X

[Authentication mapping](https://docs.x.com/fundamentals/authentication/guides/v2-authentication-mapping) and [user tokens](https://docs.x.com/fundamentals/authentication/oauth-2-0/user-access-token) describe authorization code with PKCE. Bind /2/users/me to the intended owner. Use tweet.read, users.read, like.read and bookmark.read as needed, offline.access for refresh, and corresponding write scopes only after cleanup consent. The protocol test uses both read scopes. GET /2/users/{id}/liked_tweets and /bookmarks use pagination_token and meta.next_token. DELETE /2/users/{id}/likes/{post} and /bookmarks/{post} require an explicit negative membership acknowledgment. Do not reconcile missing entries after a partial scan.

[Pricing](https://docs.x.com/x-api/getting-started/pricing) lists $0.005 per standard post read and $0.010 per user read when checked. Do not assume owner discounts for the member. Verify actual console prices and configure separate hard spend limits before enabling requests. Fixture page limits are not a live spend control.

[Policy](https://docs.x.com/developer-terms/policy) and [agreement](https://docs.x.com/developer-terms/agreement) require use-case review and prompt handling of changes. Plan for removal or update as soon as possible and within 24 hours of applicable requests, or sooner where required. Confirm permitted display, retention, local inference, redistribution to the second account and [automated actions](https://help.x.com/en/rules-and-policies/x-automation) with the provider first. Until approved, no X content, including live links, is fetched. A live release also needs durable per-operation checkpoints, token rotation, revocation, cost controls and removal deadlines with alerts. Never delete an unrelated duplicate.

## Immich

The [API](https://api.immich.app/endpoints/assets/uploadAsset) and [native tags](https://docs.immich.app/features/tags/) informed the simulated v4 contract. Check the actual instance version and least-privilege API permissions. Both users must opt into the same album ID with owner/editor access. Resolve each owner's SFW and NSFW tags independently. Verify upload ID, checksum, owner, online and trash status, tag and album membership even on duplicates. A synthetic HTTP test exercises multipart upload and partial failures. On macOS, Immich 4.0.1 accepted two scoped keys, one per test owner. Both users saw the shared Artwork album with six generated assets after a VM restart. Verified owner-specific duplicates, tag and album readback, all thumbnails and both silent MP4 playback endpoints. The live test simulates a tag mismatch and rehydrates the saved checksum map before retrying. See [the runbook](local/README.md). Automatic deletion, real source attribution, real account onboarding and production recovery remain outside this test.

## Classifier decision

Use manual review for anything outside the generated fixture suite. No pretrained model was selected. Registry metadata, decimal sizes and license declarations only, without downloading weights:

| Candidate | Size | Evidence |
| --- | ---: | --- |
| [NSFWJS MobileNetV2](https://github.com/SashiDo/content-moderation-image-api) | 2.6 MB advertised | 224 px TensorFlow.js. Weight license and digest unverified. |
| [Marqo INT8](https://huggingface.co/kasimtmc/nsfw-image-detection-384-onnx/tree/8a2d1b7d93d38688c6f9a38767c16acd7de4280b) | 6,661,897 bytes | Apache-2.0 declared. Registry SHA-256 20cc99a8986320972273253325975203f2a647ca0010a1ac9c869a0dbb9eb77d |
| [Marqo original](https://huggingface.co/Marqo/nsfw-image-detection-384/tree/0c26ec22111b83f106d72a55f611ec35962bcb65) | 22,404,720 bytes | Apache-2.0 declared. Registry SHA-256 6bf2e0f64a1d20169736c2836e3a787b12379fdc08ba87f7d94a7a3d58eeefce |

Before selecting weights, verify license, pinned revision, file digest, preprocessing and label order. Measure false negatives, false positives, uncertainty, CPU time, incremental runtime size and peak memory on permitted human-labeled photos, illustrations and borderline examples. These results are unknown. No training or real media evaluation was run.

`go test ./internal/providers -bench Fixture -benchmem` measures only fixture decoding and color rules. On an M3 Pro a short run took about 4.6 to 5.3 microseconds per synthetic input and allocated 52 to 61 KB per operation. Allocation totals do not measure peak memory. The mock handles generated PNGs and up to 12 full GIF frames at 256×256 or smaller and at most 1 MiB. Truncation, unknown formats, missing classifier and errors require review. An optional local FFmpeg test decodes a generated silent MP4 with frame and time limits. The CLI feed and image omit FFmpeg and contain no MP4s. No weight or ML runtime is bundled.
