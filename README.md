# laravel-telegraph-go

Fluent Telegram Bot API integration for Laravel Go, inspired by [DefStudio Telegraph](https://github.com/defstudio/telegraph) and powered by [go-telegram/bot](https://github.com/go-telegram/bot).

[![Go Reference](https://pkg.go.dev/badge/github.com/pepperfm/laravel-telegraph-go.svg)](https://pkg.go.dev/github.com/pepperfm/laravel-telegraph-go)
[![Go module](https://img.shields.io/github/v/tag/pepperfm/laravel-telegraph-go?label=Go%20module)](https://pkg.go.dev/github.com/pepperfm/laravel-telegraph-go)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Looking for the Rust adapter? See [Laravel Telegraph for Rust](https://github.com/pepperfm/laravel-telegraph-rust) ([crates.io](https://crates.io/crates/laravel-telegraph), [API reference](https://docs.rs/laravel-telegraph)).

## v0.2.x

The v0.2.0 compatibility release targets Laravel Go v0.2.0 and retains the MVP integration scope: persistent bot/chat models,
fluent messaging, inline keyboards, webhooks, deep links and native notifications.
Functional parity with DefStudio Telegraph is planned for 1.0; additional SDK-only capabilities are separate. See [SDK inventory and parity scope](docs/sdk-inventory.md). Native long polling is described in [Long polling](docs/polling.md). Typed state storage is described in [Scoped storage](docs/storage.md). Explicit asynchronous delivery is described in [Standalone queued requests](docs/queue.md). See also [Offline testing](docs/testing.md) and [Console workflows](docs/console.md). See [Error contract](docs/errors.md) and [Laravel registration](docs/registration.md).
For the extended client configuration and typed webhook API, see [Client configuration](docs/foundation.md#client-configuration-m81) and [Webhooks](docs/webhooks.md).

| Component | Required / tested |
|---|---|
| Go | 1.27.4 minimum |
| Laravel Go | go.laravel.com v0.2.0 |
| Telegram SDK | github.com/go-telegram/bot v1.31.1 |
| Persistence | PostgreSQL, Laravel Go PostgreSQL driver |

## Installation

Install the library in your Go module:

```sh
go get github.com/pepperfm/laravel-telegraph-go@v0.2.0
```

Import the module as:

```go
import telegraph "github.com/pepperfm/laravel-telegraph-go"
```

Register the package and PostgreSQL driver in your application's options:

```go
options := laravel.Options{
    Packages: []laravel.Package{telegraph.New()},
    Drivers:  []db.Driver{postgres.Driver},
}
```

Supply the application's own database configuration and use its standard
migrator. Run Preflight against the target writer before migration. See
[registration, schema and persistence](docs/persistence.md) for the exact
requirements. The package does not start a server, worker or polling loop.

## Messaging

Unreleased main (M7.1–2) adds typed message operations, Markdown modes, native inline/reply markup and explicit delete/forward/copy/pin operations. These are not available in v0.2.0.

See [messaging and inline keyboards](docs/messaging.md) for client creation, send/edit, callbacks, callback encoding and delivery errors.

## Media and files (unreleased)

See [media operations and bounded file transfers](docs/media.md). Native SDK
media sends, albums, documented media edits, metadata and streaming downloads
are implemented. Full PHP edit-media parity remains unresolved for video notes.

## Administration (unreleased)

See [chat, membership, forum and bot administration](docs/administration.md).
Native SDK operations are available on ChatClient or Client with explicit
targets. Known SDK representation gaps remain open in the parity matrix.

## Polls, inline mode, payments and games (unreleased)

See [interactive operations](docs/interactive.md) for native poll/quiz,
inline answers, invoices, pre-checkout, Star refunds and games.
The adapter does not store orders, payment state, or game scores.

## Rich messages and business operations (unreleased)

See [rich messages and business operations](docs/rich-business.md) for native
HTML/Markdown and structured content, scoped business reads and explicit
business-connection deletion. Known rich DTO representation gaps remain open.

## Webhooks

See [webhook setup and dispatch](docs/webhooks.md) for the canonical route, registration, authentication, handlers and acknowledgement semantics. The package is a standalone Go adapter; it does not promise PHP Telegraph backwards compatibility.

## Notifications and deep links

See [notifications and deep links](docs/notifications.md) and the [MVP contract matrix](docs/mvp-contracts.md) for native Laravel Go integration and verification.

## v0.2.0 scope and limitations

- PostgreSQL persistence only; no PHP migration or backwards compatibility guarantee.
- Plain and HTML text; URL and action inline keyboards; send, edit text,
  replace markup and callback acknowledgement.
- Synchronous authenticated message/callback webhook dispatch. Polling, media,
  payments and other SDK operations outside the MVP are not included.
- Use Laravel's own queue and application authorization/idempotency.
  No implicit outbound retries or exactly-once delivery guarantee.
- Use non-nil contexts; framework-bound APIs require a Laravel application
  context. Treat SDK models and application callbacks as trusted code.

See the [MVP matrix](docs/mvp-contracts.md) and [release checklist](docs/release.md).

## Development

```sh
make check
make verify
```

Install compatible golangci-lint v2 and govulncheck before verification. A C compiler is required for race tests. Missing tools fail verification rather than silently skipping checks.

SDK tests use an isolated loopback HTTP server; PostgreSQL integration tests and an independent Laravel Go consumer module use a private disposable cluster. No real Telegram or application database. See [development notes](docs/foundation.md) and [persistence and PostgreSQL test setup](docs/persistence.md).

## License

MIT. See [LICENSE](LICENSE) and [SDK license](third_party/go-telegram-bot/LICENSE) and [Laravel Go license](third_party/laravel-go/LICENSE.md).
