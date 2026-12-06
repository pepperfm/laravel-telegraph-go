# Foundation (M0 baseline)

For the current persistence API and integration checks, see [Bot and chat persistence](persistence.md). The following describes the initial M0 baseline and SDK constraints.

## Module layout

M0 established a single root package, telegraph, with SDK smoke tests in sdk_test.go. The current public API is described in the README and the MVP matrix. Add packages only for real boundaries.

## Reviewed dependencies

- github.com/go-telegram/bot v1.31.1 (Go 1.18 minimum in its metadata). Used by the adapter; version and sums pinned.
- go.laravel.com v0.2.0 (Go 1.27 minimum). Used for package registration, persistence and notifications. No unused require or local replace.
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

The original v0.1.0 integration hooks remain in use. In v0.2.0, db.Writer(ctx) returns a context directly; retain writer routing in schema and sequence checks:
- laravel.Package.Register(*laravel.Registrar) error: registration must be repeatable.
- Registrar.Env/Config, Services, Bare, Migrations and NotificationChannels: reuse framework hooks instead of a separate service container.
- Bare routes have no web/API middleware stack; explicitly secure webhook routes.
- db.Migration, model.Query[T] and notification.NewChannel[N,R,M] provide typed integration points. These hooks are exercised by the current integration suite.

## Tests and checks

SDK smoke tests prove a narrow integration seam, not a finished adapter. No external Telegram network, database, Redis or .env access. HTTP connections are limited to the fixture listener; redirects and proxy use are disabled. The current PostgreSQL tests provision an isolated disposable database and role, verify identity before writes, and clean up only owned resources. Missing isolation blocks database tests.

make check runs format, build, vet, lint, test and module consistency; make verify additionally runs race, govulncheck including test dependencies, disposable PostgreSQL and the independent consumer fixture. Missing tools fail closed.

## Client configuration (M8.1)

NewClient and NewClientWithTransport preserve their behavior. The additive
NewClientWithOptions accepts operator-controlled Endpoint, FilesEndpoint,
ProxyURL, Timeout, ConnectTimeout, PollTimeout, AllowedUpdates, Transport and
Diagnostics. Endpoint defaults to the official API, and FilesEndpoint defaults
to Endpoint. Both use a Telegram-compatible base (the adapter/SDK appends
bot/file paths); HTTPS is required except explicitly configured loopback IPs
for a local server. No userinfo, traversal, query or fragment is allowed in
API/file bases. Only configure trusted destinations; a custom endpoint or proxy
can see sensitive traffic. A caller-owned transport cannot be combined with
ProxyURL or ConnectTimeout. Environment proxies are not used automatically.

Construction is offline. Initialize(ctx) explicitly calls GetMe, returns the
native BotFullInfo and verifies the Telegram identity (distinct from stored
Bot.ID). API timeout defaults to 15 seconds. The SDK polling budget defaults
to 30 seconds; explicit budgets below two seconds are rejected to prevent
unintended short polling after the SDK rounds to whole seconds. Telegram's
getUpdates timeout is one second less (in whole seconds), and the HTTP
polling deadline includes additional network slack. Normal API calls and file
downloads retain the ordinary API deadline; all operations honor caller context.
Polling lifecycle is a separate M8.3 task; configuration alone does not start it.
AllowedUpdates is snapshotted. Diagnostics receives only HTTP status, safe
error kind and API code from the envelope check, synchronously; callbacks must
be concurrency-safe. Raw SDK debug, tokens, bodies and URLs are not emitted.
