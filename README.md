# laravel-telegraph-go

Fluent Telegram Bot API integration for Laravel Go, inspired by [DefStudio Telegraph](https://github.com/defstudio/telegraph) and powered by [go-telegram/bot](https://github.com/go-telegram/bot).

## Status

Pre-release foundation. The Go module and SDK compatibility tests are available; the fluent messaging API, Laravel Go package registration, persistence and webhook routing are planned, not implemented.

- Module: `github.com/pepperfm/laravel-telegraph-go`
- Package: `telegraph`
- Go: 1.27.4 or newer
- SDK: `github.com/go-telegram/bot v1.31.1`
- Laravel Go target: `go.laravel.com v0.1.0` (source reviewed; runtime integration pending)

The first release targets core messaging, inline keyboards, webhooks and persistent bot/chat models. A later 1.0 release targets the full supported SDK surface.

## Development

```sh
make check
make verify
```

Install compatible golangci-lint v2 and govulncheck before verification. A C compiler is required for race tests. Missing tools fail verification rather than silently skipping checks.

Tests use an isolated loopback HTTP server, never a real Telegram bot or a database. See [development and integration notes](docs/foundation.md).

## License

MIT. See [LICENSE](LICENSE) and [SDK license](third_party/go-telegram-bot/LICENSE).
