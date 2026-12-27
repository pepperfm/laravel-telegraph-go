# Changelog

## 1.2.0 - 2026-12-27

- Target Laravel Go v0.7.0. Applications on Laravel Go 0.3 should stay on v1.1.0.
- Update notification examples and tests for the new context argument to `Messages`.
- Use the module's Go version and toolchain for the offline consumer test.

## 1.1.0 - 2026-12-11

- Target Laravel Go v0.3.0 without changing the adapter's public API or persistence schema.
- Require Go 1.27.5 and update golang.org/x/net to v0.64.0 (and its required golang.org/x/crypto version) to address vulnerabilities reported by govulncheck.
- Complete local make verify on Laravel Go v0.3.0: race tests, vulnerability scan, 19 PostgreSQL scenarios and independent consumer.

## 1.0.1 - 2026-12-06

- Consolidate implementation and test files by responsibility; move the independent consumer fixture to `tests/consumer/`.
- Preserve all public declarations, behavior, test cases, build constraints, dependencies, schema, and the 1.0.0 release scope.

## 1.0.0 - 2026-12-06

Stable supported Go API; 92/103 verified behavioral contracts. The 11 upstream/API gaps are explicitly deferred; see [release limitations](docs/release.md#deferred-sdkapi-contracts). This release does not claim complete PHP parity.

### Added and hardened

- M8.11–12: verify typed error/diagnostics contracts, guard malformed API and binary transport responses, validate native registration and exercise all opt-ins in one application and independent consumer.

- M8 fake/console review: require canonical decimal bot IDs and preserve nested download paths in offline SDK capture.

- M8.9–10: opt-in offline SDK fake with bounded, redacted request capture and file assertions; native Laravel console workflows for explicit bot/chat and webhook management.

- M8 notification/queue review: preserve terminal cancellation through native worker settlement and reject unsupported or null inline keyboard markup.

- M8.7–8: extended notification snapshots and stored route overrides, native terminal delivery errors, explicit versioned text/media request jobs with private disk references and one-attempt policy.

- M8 scoped storage review: compact database-compatible cache keys, consistent invalid-value errors and documented native memo/lazy handle behavior.

- M8.5–6: bot-scoped internal chat lookup and ordered chat listing; typed, isolated cache/file storage with explicit cache TTL, bounded JSON and per-key lifecycle. No schema changes.

- M8 polling safety: require decoder agreement, preserve unknown update no-op behavior and startup context error identity.

- M8.3: native long-polling lifecycle, safe terminal errors, cancellation, initial checkpoint and bounded batch validation. One-shot polling and custom API requests remain upstream gaps.

- M8 poll safety: validate required poll fields, options and counters in updates and embedded messages; distinguish omitted vote selections from retractions and preserve native persistent option IDs. Share core poll validation with SendPoll.

- M8 webhook safety: reject incomplete typed updates and malformed reaction variants; preserve explicit zero values and legacy ignored updates. Reject polling budgets below two seconds and reuse GetMe for explicit initialization.

- M8.1–2: explicit client configuration/initialization, independent API and polling timeouts, trusted API/file endpoints, safe diagnostics, native typed webhook routing and middleware, subscription options, and an isolated M8 parity gate/report. Preserve legacy constructors and synchronous command/action dispatch.

- Rich-message safety: reject known variants with missing primary media identities, user identities, link targets and other essential representable payloads; preserve valid zero coordinates and empty text.

- Rich-message safety: bound native DTO graph traversal before SDK serialization and reject incomplete or unknown rich response variants as protocol errors.

- M7.12–13: add native rich-message sends and business message read/delete operations. Native rich result variants are supported; exact nullable list-item value preservation remains an SDK gap.

- Interactive safety: check plain poll result content, reject anonymous polls with added options, apply invoice keyboard rules to native inline invoice content, and preserve provider-specific JSON for direct invoices and links.

- M7.8–11: add native SDK polls and quizzes, inline answers (including cache/pagination/private switch), invoice sends and links, explicit pre-checkout decisions, Star refunds and game sends with typed results and wire coverage.

- Administration safety: reject promotion when CanRestrictMembers is false under the pinned SDK, verify invitation creator and requested options, and distinguish nil command lists from intentional clearing.

- M7.4–7: add native SDK chat settings, invitations, reactions, menu buttons, moderation, membership queries, profile photos, forum topics, bot identity and command operations. Keep explicit-false promotion/demotion, invite resets, topic icon removal and default-menu retrieval as documented SDK gaps.

- M7.3: add native SDK media sends, albums, documented media/caption edits, file metadata and bounded downloads to caller-owned writers. Aggregate upload limit: 50 MiB; download limit: 20 MiB. PHP video-note editing remains an explicit upstream/API discrepancy, not claimed as covered.

- M7.1–2: extend the existing message builder with Markdown modes, silent/protected sends, replies and threads. Add native SDK send/edit/markup, delete, forward, copy and pin/unpin operations and immutable keyboard layout helpers.
- Native inline/reply keyboard variants use SDK models; preserve v0.2.x APIs and reject new direct-message options that the queued notification snapshot cannot represent yet.
- Functional parity with pinned DefStudio Telegraph remains the long-term target; the stable release explicitly defers eleven SDK/API gaps.

## v0.2.0

- Update Laravel Go to v0.2.0 and adapt schema preflight, validation and sequence checks to the context-returning writer API.
- Keep the existing Telegraph public API, PostgreSQL schema, callback encoding and Telegram SDK v1.31.1 unchanged.
- Minimum Go remains 1.27.4. Full SDK coverage remains planned for v1.0.0.

## v0.1.1

- Improve package discovery with registry links, badges and a link to the Rust adapter.
- No changes to the public API, dependencies or runtime behavior.

## v0.1.0

First release candidate; the tag is created only after release verification and approval.

### Added

- Laravel Go package registration and PostgreSQL bot/chat models, migration, preflight and typed store.
- Fluent plain/HTML messages, preview suppression, URL/action inline keyboards and ordered callback encoding.
- Send, edit text, replace markup, inline edits and callback acknowledgement using SDK models and typed delivery errors.
- Canonical bot-bound webhook registration, secret authentication, bounded decoding, explicit synchronous command/action dispatch and application policy hook.
- Deep links, native Laravel Go notifications, serializable recipient/message payloads and an injectable HTTP transport for offline tests.
- Unit, race, disposable PostgreSQL and independent Laravel Go integration tests.

### Compatibility

Go 1.27.4 minimum; Laravel Go v0.1.0; go-telegram/bot v1.31.1.
PostgreSQL only for persistence. The package is a standalone Go adapter;
PHP backwards compatibility, polling, media and full SDK coverage are
outside this release. Applications own authorization and deduplication.
