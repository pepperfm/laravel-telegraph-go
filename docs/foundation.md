# Foundation (M0 baseline)

For the current persistence API and integration checks, see [Bot and chat persistence](persistence.md). The following describes the initial M0 baseline and SDK constraints.

## Module layout

A single root package, telegraph, with SDK smoke tests in sdk_test.go. No exported API, production transport, ORM, runtime logger or Laravel registration yet. Add packages only for real boundaries.

## Reviewed dependencies

- github.com/go-telegram/bot v1.31.1 (Go 1.18 minimum in its metadata). Imported by smoke tests; version and sums pinned.
- go.laravel.com v0.1.0 (Go 1.27 minimum). Source reviewed, but not imported until package registration/persistence. No unused require or local replace.
- The module requires Go 1.27.4 or newer. The patch-level minimum addresses vulnerabilities reported in the standard library by govulncheck. Laravel Go itself requires Go 1.27.

## SDK integration contracts

- bot.New performs GetMe unless WithSkipGetMe is selected. WithHTTPClient, WithServerURL and WithSkipGetMe support explicit transport configuration and offline testing.
- SendMessage takes context.Context and *bot.SendMessageParams and returns *models.Message and error. The SDK owns Telegram models. Link previews and reply markup are supported by typed fields.
- Errors include sentinel API errors and TooManyRequestsError/MigrateError types. Check errors.Is/As; do not silently retry non-idempotent operations.
- The SDK decodes the API envelope rather than independently rejecting every non-2xx HTTP status. Malformed responses can include raw response bodies in errors. Future handling must prevent false delivery success and disclosure of sensitive response contents; do not enable upstream debug or default update logging indiscriminately.
- Start, StartWebhook and ProcessUpdate have distinct lifecycle contracts. WebhookHandler depends on running workers; a custom Laravel route must explicitly define acknowledgement, secret validation, dispatch and cancellation behavior. WithAllowedUpdates only controls polling. Verify bot identity and secret before dispatch.
- WithSkipGetMe means the SDK has no confirmed username for addressed commands until GetMe succeeds. Do not equate the token ID prefix with authentication.
- Do not mutate a shared client's token concurrently; prefer separate bot clients.

## Laravel Go integration

Source-reviewed v0.1.0 hooks for subsequent milestones:
- laravel.Package.Register(*laravel.Registrar) error: registration must be repeatable.
- Registrar.Env/Config, Services, Bare, Migrations and NotificationChannels: reuse framework hooks instead of a separate service container.
- Bare routes have no web/API middleware stack; explicitly secure webhook routes.
- db.Migration, model.Query[T] and notification.NewChannel[N,R,M] provide typed integration points. Compile/runtime and legacy schema compatibility will be verified in M1/M3.

## Tests and checks

SDK smoke tests prove a narrow integration seam, not a finished adapter. No external Telegram network, database, Redis or .env access. HTTP connections are limited to the fixture listener; redirects and proxy use are disabled. Future PostgreSQL tests must provision an isolated disposable database and role, verify identity before writes, and clean up only owned resources. Missing isolation blocks database tests; implementation belongs to M1.

make check runs format, build, vet, lint, test and module consistency; make verify additionally runs race and govulncheck including test dependencies. Missing tools fail closed.
