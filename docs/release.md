# Release 1.2.0

This release targets Laravel Go v0.7.0 and requires Go 1.27.5. Update notification implementations to accept a context as the first argument of `Messages`. The adapter API, queue payloads and database schema are unchanged. Keep v1.1.0 for Laravel Go 0.3.

## Release 1.0.1

The 1.0.1 patch reorganizes source and test files without changing the public
API or dependencies. The stable release scope established in 1.0.0 covers the supported Go API and 92 of 103 behavioral
contracts against the pinned DefStudio Telegraph reference. Eleven
upstream/API gaps are deliberately deferred. This is not a claim of full
PHP parity. M7 and M8 stay open until the strict parity gate passes.

## Deferred SDK/API contracts

| Contract | Limitation in the pinned SDK/API |
| --- | --- |
| api-edit-message-media | Video-note editing is not represented by the supported API |
| api-promote-chat-member, member-permissions | Explicit false promotion/demotion rights cannot reliably be serialized |
| api-edit-forum-topic, topic-data | Explicit empty icon reset cannot be serialized |
| api-edit-chat-invite-link, chat-options | Explicit zero/false/empty resets and subscription options are not representable |
| api-get-chat-menu-button | Default menu lookup requires a nullable chat ID |
| rich-content | Native list item value conflates absent and explicit zero |
| polling-one-shot | No public SDK GetUpdates method |
| custom-api-request | No public general SDK API request method |

No raw transport fallback or duplicate SDK models are introduced to hide
these limitations. Re-evaluate the gaps when upstream supports the
necessary wire semantics. Add compatible functionality in minor releases;
breaking public API changes require a new major version.

## Laravel Go 0.3 support (1.1.0)

The 1.1.0 release targets Laravel Go v0.3.0 and requires Go 1.27.5. The complete local make verify passed, including race tests, govulncheck, 19 PostgreSQL scenarios and the independent consumer. Existing releases retain their documented dependency baseline; keep v1.0.1 for Laravel Go 0.2 applications. Verify the application before deploying; live Telegram and mixed-version deployments were not tested.

## Upgrade from 0.2.x

Use the existing module path with the new semantic version:

```sh
go get github.com/pepperfm/laravel-telegraph-go@v1.0.1
```

Go 1.27.4 minimum, Laravel Go v0.2.0 and go-telegram/bot v1.31.1 remain
the tested baseline. Existing constructors, package registration, callback
encoding, canonical webhook route and PostgreSQL schema are retained.
Run Preflight on the target writer before the native migrator. New
features are opt-in: configure client options, typed routes, storage,
notifications, queued jobs and console commands explicitly. See
[registration](registration.md), [errors](errors.md) and [persistence](persistence.md).
No automatic worker startup, polling, webhook deletion or retry is added.

## Verification and publication

- Check go.mod, dependency versions, license and upstream notices.
- Run make verify (format, build, vet, lint, test, modules, inventory,
  race, vulnerability scan, isolated PostgreSQL and independent consumer).
- Run make release-parity. It permits only the explicitly approved missing
  contract IDs above, rejects skipped or failed tests, and requires a
  passing TestParity parent. make parity remains strict and is expected
  to fail until the upstream gaps are resolved.
- Verify versioned module installation in an independent consumer.
- Scan the exact public candidate and outgoing commits for private
  context and credentials. Tag only a clean, verified commit.

Publish the Go-compatible tag v1.0.1 and use 1.0.1 as the GitHub Release
title. Never replace an existing release tag. The Git tag publishes
the Go module; the GitHub Release carries changelog notes. After publishing,
use a fresh temporary Go module with normal public proxy and checksum
settings, no replace, and verify:

```sh
go mod init example.com/telegraph-release-check
go get github.com/pepperfm/laravel-telegraph-go@v1.0.1
go list -m -json github.com/pepperfm/laravel-telegraph-go
go mod download -json github.com/pepperfm/laravel-telegraph-go@v1.0.1
go mod verify
```

Compile an import of the package. Report actual registry or availability
blockers; a local replace alone does not establish public installability.
