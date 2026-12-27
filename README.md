# laravel-telegraph-go

Fluent Telegram Bot API integration for Laravel Go, inspired by [DefStudio Telegraph](https://github.com/defstudio/telegraph) and powered by [go-telegram/bot](https://github.com/go-telegram/bot).

[![Go Reference](https://pkg.go.dev/badge/github.com/pepperfm/laravel-telegraph-go.svg)](https://pkg.go.dev/github.com/pepperfm/laravel-telegraph-go)
[![Go module](https://img.shields.io/github/v/tag/pepperfm/laravel-telegraph-go?label=Go%20module)](https://pkg.go.dev/github.com/pepperfm/laravel-telegraph-go)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Looking for the Rust adapter? See [Laravel Telegraph for Rust](https://github.com/pepperfm/laravel-telegraph-rust) ([crates.io](https://crates.io/crates/laravel-telegraph), [API reference](https://docs.rs/laravel-telegraph)).

## 1.2.0

Telegraph 1.2.0 targets Laravel Go v0.7.0. Notification implementations now take a context in `Messages(context.Context, Recipient) (notification.Messages, error)`. See the [integration example](integration_examples_test.go).

A stable Go-first adapter for Laravel Go, covering fluent and typed messaging,
media, administration, interactive and business operations, authenticated
webhooks, long polling, persistence, scoped storage, notifications, queues,
offline testing and console workflows.

The release supports 92 of 103 behavioral contracts against the pinned
DefStudio Telegraph reference. Eleven documented SDK/API gaps are deferred,
not represented as implemented. See [SDK inventory and parity scope](docs/sdk-inventory.md)
and [release compatibility and limitations](docs/release.md).

For configuration see [client options](docs/foundation.md#client-configuration-m81),
[Laravel registration](docs/registration.md), [errors](docs/errors.md),
[long polling](docs/polling.md), [storage](docs/storage.md), [queues](docs/queue.md),
[offline testing](docs/testing.md) and [console workflows](docs/console.md).

| Component | Required / tested |
|---|---|
| Go | 1.27.5 minimum |
| Laravel Go | go.laravel.com v0.7.0 |
| Telegram SDK | github.com/go-telegram/bot v1.31.1 |
| Persistence | PostgreSQL, Laravel Go PostgreSQL driver |

## Installation

For Laravel Go 0.7, install v1.2.0. Keep v1.1.0 for Laravel Go 0.3 and v1.0.1 for Laravel Go 0.2.

```sh
go get github.com/pepperfm/laravel-telegraph-go@v1.2.0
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

Typed message operations include Markdown modes, native inline/reply markup and explicit delete/forward/copy/pin operations.

See [messaging and inline keyboards](docs/messaging.md) for client creation, send/edit, callbacks, callback encoding and delivery errors.

## Media and files

See [media operations and bounded file transfers](docs/media.md). Native SDK
media sends, albums, documented media edits, metadata and streaming downloads
are implemented. Full PHP edit-media parity remains unresolved for video notes.

## Administration

See [chat, membership, forum and bot administration](docs/administration.md).
Native SDK operations are available on ChatClient or Client with explicit
targets. Known SDK representation gaps remain open in the parity matrix.

## Polls, inline mode, payments and games

See [interactive operations](docs/interactive.md) for native poll/quiz,
inline answers, invoices, pre-checkout, Star refunds and games.
The adapter does not store orders, payment state, or game scores.

## Rich messages and business operations

See [rich messages and business operations](docs/rich-business.md) for native
HTML/Markdown and structured content, scoped business reads and explicit
business-connection deletion. Known rich DTO representation gaps remain open.

## Webhooks

See [webhook setup and dispatch](docs/webhooks.md) for the canonical route, registration, authentication, handlers and acknowledgement semantics. The package is a standalone Go adapter; it does not promise PHP Telegraph backwards compatibility.

## Notifications and deep links

See [notifications and deep links](docs/notifications.md) and the [MVP contract matrix](docs/mvp-contracts.md) for native Laravel Go integration and verification.

## Scope and limitations

- PostgreSQL persistence only; no PHP migration or backwards compatibility guarantee.
- Native SDK request/result types; the documented [SDK gaps](docs/release.md#deferred-sdkapi-contracts)
  are not part of the supported 1.0.0 surface. No parallel raw API transport.
- Use Laravel's own queue and application authorization/idempotency.
  No implicit outbound retries or exactly-once delivery guarantee.
- Use non-nil contexts; framework-bound APIs require a Laravel application
  context. Treat SDK models and application callbacks as trusted code.

See the [MVP matrix](docs/mvp-contracts.md) and [release checklist](docs/release.md).

## Development

The public `telegraph` package is organized by responsibility. Unit and
parity regression tests live beside the implementation; executable examples
are grouped by domain. Integration-only tests retain their build constraints,
and the independent consumer fixture lives in `tests/consumer/`. Avoid
creating a separate package merely to group files.

```sh
make check
make verify
make release-parity
```

Install compatible golangci-lint v2 and govulncheck before verification. A C compiler is required for race tests. Missing tools fail verification rather than silently skipping checks.

SDK tests use an isolated loopback HTTP server; PostgreSQL integration tests and an independent Laravel Go consumer module use a private disposable cluster. No real Telegram or application database. See [development notes](docs/foundation.md) and [persistence and PostgreSQL test setup](docs/persistence.md).

## License

MIT. See [LICENSE](LICENSE) and [SDK license](third_party/go-telegram-bot/LICENSE) and [Laravel Go license](third_party/laravel-go/LICENSE.md).
