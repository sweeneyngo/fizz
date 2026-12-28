# V0 acceptance record

**Enabled** Two local accounts, invitation and session rotation, consent, discovery, review, approval, duplicate resolution, tagging, placement, individual cleanup, retry and source changes. The default mode simulates both providers. An explicit Mac test mode runs real Immich 4.0.1 on loopback. Each account has an isolated library. Both reference the same Artwork album. The server commits a command and its fixture effects in a single SQLite transaction. The one-process worker serializes commands. A crashed fixture transaction rolls back. This design cannot guarantee atomicity across real external services.

**Private Mac pilot** Only explicit owner commands can inspect live attachments and send individually authorized media directly to the owner's library or to a private test album. See [the CLI instructions](local/README.md#private-x-media). Tests use mock X and Immich transports. Shared X transfers, unattended retention, automatic deletion and claims about classifier accuracy remain outside this pilot. Provider access alone cannot confirm a particular use case.

## Server acceptance

The single-owner web release passed private sign-in and anonymous denial checks, a 53-item synthetic browser walk, and an encrypted snapshot restore on the deployment host. No original media is included in the Fizz archive. A live web import still needs separate owner approval and verification.

## Local integration and recovery

The [Mac recovery drill](local/README.md#clean-fizz-recovery-drill) passed with local Immich 4.0.1. Two fixture owners shared Artwork. Generated PNG, GIF and silent MP4 assets passed ownership, native label, membership, preview and video playback checks. Injected tag and second-attachment readback failures recovered without another upload. The CLI restored saved decisions and rejected revoked access, rotated sessions and an incorrect backup key.

The source was generated. Live X accounts, personal libraries, a fresh Immich installation and disaster recovery of the Immich volumes are outside this test.

## X

[Authentication mapping](https://docs.x.com/fundamentals/authentication/guides/v2-authentication-mapping) and [user tokens](https://docs.x.com/fundamentals/authentication/oauth-2-0/user-access-token) describe authorization code with PKCE. Bind /2/users/me to the intended owner. Use tweet.read, users.read, like.read and bookmark.read as needed, offline.access for refresh, and no write scopes. The live adapter has no removal operation. GET /2/users/{id}/liked_tweets and /bookmarks use pagination_token and meta.next_token. DELETE /2/users/{id}/likes/{post} and /bookmarks/{post} require an explicit negative membership acknowledgment. Do not reconcile missing entries after a partial scan.

[Pricing](https://docs.x.com/x-api/getting-started/pricing) lists $0.005 per standard post read and $0.010 per user read when checked. Do not assume owner discounts for the member. Verify actual console prices and configure separate hard spend limits before enabling requests. Fixture page limits are not a live spend control.

[Policy](https://docs.x.com/developer-terms/policy) and [agreement](https://docs.x.com/developer-terms/agreement) require use-case review and prompt handling of changes. Plan for removal or update as soon as possible and within 24 hours of applicable requests, or sooner where required. Confirm permitted display, retention, local inference, redistribution to the second account and [automated actions](https://help.x.com/en/rules-and-policies/x-automation) with the provider first. Before approval, leave the connection disabled. Link sync retains IDs and membership. Explicit private imports also retain an encrypted source map for manual reconciliation. See [local usage](local/README.md#private-x-links). A live release also needs durable per-operation checkpoints, token rotation, revocation, cost controls and removal deadlines with alerts. Never delete an unrelated duplicate.

## Immich

The [API](https://api.immich.app/endpoints/assets/uploadAsset) and [native tags](https://docs.immich.app/features/tags/) informed the simulated v4 contract. Check the actual instance version and least-privilege API permissions. Both users must opt into the same album ID with owner/editor access. Resolve each owner's SFW and NSFW tags independently. Verify upload ID, checksum, owner, online and trash status, tag and album membership even on duplicates. A synthetic HTTP test exercises multipart upload and partial failures. On macOS, Immich 4.0.1 accepted two scoped keys, one per test owner. Both users saw the shared Artwork album with six generated assets after a VM restart, then ten after adding two landscape pairs. Verified owner-specific duplicates, tag and album readback, all thumbnails and both silent MP4 playback endpoints. The live test simulates a tag mismatch and rehydrates the saved checksum map before retrying. See [the runbook](local/README.md). Automatic deletion, real source attribution, real account onboarding and production recovery remain outside this test.

## Classifier decision

The hosted and Mac installations use NSFWJS MobileNetV2Mid. The default offline walkthrough retains the deterministic mock. Run `local/benchmark/run` on Apple Silicon to download the pinned candidates and samples, run each sequentially, and remove the temporary workspace. No weights are stored in Git. The Marqo benchmark is a separate Go module with no ONNX dependency in Fizz.

The benign batch contains ten [scikit-image samples](https://github.com/scikit-image/scikit-image/tree/v0.25.2/skimage/data) and six [Twemoji illustrations](https://github.com/twitter/twemoji/tree/v14.0.2) by Twitter and other contributors, [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). It includes people, sports, objects, animals and textures. None is an explicit example. This small batch cannot measure missed NSFW cases, general accuracy, or calibration. The benchmark used no user media.

| CPU configuration on M3 Pro | Weights | False positives | Review | Median | p95 | Peak process RSS |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| MobileNetV2, reference loader | 2.62 MB | 0/16 | 1/16 | 28.3 ms | 33.4 ms | 853 MiB |
| MobileNetV2Mid, reference loader | 4.30 MB | 0/16 | 0/16 | 24.2 ms | 26.4 ms | 1623 MiB |
| MobileNetV2Mid, binary loader | 4.30 MB | 0/16 | 0/16 | 24.3 ms | 26.3 ms | 208 MiB |
| Marqo INT8 on ONNX Runtime 1.32 | 6.66 MB | 0/16 | 16/16 | 45.1 ms | 58.7 ms | 172 MiB |

Timings include preprocessing and inference after one warmup. They exclude image decoding, IPC and download. Peak RSS includes model initialization. The selected loader matches all 16 reference scores to five decimal places without expanding base64 shards at runtime. Its installed bundle is 7.95 MB total including weights, graph, WASM and license notices. It uses the existing Node executable. ONNX Runtime alone added about 45 MiB. Original Marqo weights exceed the 10 MB target at 22.4 MB and were excluded. The models have different score distributions. These numbers describe one conservative operating point, not a ranking of recall.

[NSFWJS 4.4.0](https://www.npmjs.com/package/nsfwjs/v/4.4.0) ships the two MobileNet models under the package MIT license. [TensorFlow.js](https://github.com/tensorflow/tfjs) is Apache-2.0. The npm lockfile pins package integrity. The worker checks the graph and decoded weights at startup. MobileNetV2Mid SHA-256 is `fee38f0bcbad1a223b8301c014bbf78984365aef5ab08fc3289ed4229ab67f0e`. The [Marqo export](https://huggingface.co/kasimtmc/nsfw-image-detection-384-onnx/tree/8a2d1b7d93d38688c6f9a38767c16acd7de4280b) declares Apache-2.0. The benchmark verifies its hash, uses RGB 384×384 bicubic, NCHW scaled to [-1,1] and softmax in NSFW, SFW order.

The selected worker receives RGB frames over private pipes, composites transparency on white in Go, divides channels by 255, and resizes bilinearly to 224×224 with aligned corners. Output order is Drawing, Hentai, Neutral, Porn, Sexy. Threshold version t1 sums Hentai, Porn and Sexy. At most 0.05 is SFW, at least 0.90 is NSFW, and the rest needs review. Confidence is the larger of the two aggregate scores. Overrides take priority. Errors require review. GIF and video processing use bounded frames, with the highest risk taking precedence. Frame samples cannot guarantee whole-video safety. No label grants rights to store or share any media.


### Repeatability check

With the installed worker, `FIZZ_MODEL_DIR="/path/to/model" go test -count=1 -v ./internal/classifier` runs real inference. The release check scored 18 synthetic landscapes twice across three aspect ratios, two opacity levels and three brightness settings. All 18 were labeled SFW, with repeat scores within 0.000001. The scenes share one design. This measures repeatability on benign inputs only.

The confidence value is derived from the score, not a calibrated probability of safety. The boundary tests cover both thresholds and reject invalid scores. Tests with a generated video use a simulated late risk signal. Sampled clips cannot automatically clear the SFW gate, and an explicit manual override can still be wrong.
