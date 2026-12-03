# laravel-telegraph-go

Fluent Telegram Bot API integration for Laravel Go, inspired by [DefStudio Telegraph](https://github.com/defstudio/telegraph) and powered by [go-telegram/bot](https://github.com/go-telegram/bot).

## Status

Pre-release: Laravel Go package registration, PostgreSQL bot/chat persistence, fluent messaging, inline keyboards, webhook routing, deep links and native notification integration are available.

- Module: `github.com/pepperfm/laravel-telegraph-go`
- Package: `telegraph`
- Go: 1.27.4 or newer
- SDK: `github.com/go-telegram/bot v1.31.1`
- Laravel Go: `go.laravel.com v0.1.0` (PostgreSQL persistence tested)

The first release targets core messaging, inline keyboards, webhooks and persistent bot/chat models. A later 1.0 release targets the full supported SDK surface.

## Messaging

See [messaging and inline keyboards](docs/messaging.md) for client creation, send/edit, callbacks, callback encoding and delivery errors.

## Webhooks

See [webhook setup and dispatch](docs/webhooks.md) for the canonical route, registration, authentication, handlers and acknowledgement semantics. The package is a standalone Go adapter; it does not promise PHP Telegraph backwards compatibility.

## Notifications and deep links

See [notifications and deep links](docs/notifications.md) and the [MVP contract matrix](docs/mvp-contracts.md) for native Laravel Go integration and verification.

## Development

```sh
make check
make verify
```

Install compatible golangci-lint v2 and govulncheck before verification. A C compiler is required for race tests. Missing tools fail verification rather than silently skipping checks.

SDK tests use an isolated loopback HTTP server; PostgreSQL integration tests and an independent Laravel Go consumer module use a private disposable cluster. No real Telegram or application database. See [development notes](docs/foundation.md) and [persistence and PostgreSQL test setup](docs/persistence.md).

## License

MIT. See [LICENSE](LICENSE) and [SDK license](third_party/go-telegram-bot/LICENSE) and [Laravel Go license](third_party/laravel-go/LICENSE.md).
