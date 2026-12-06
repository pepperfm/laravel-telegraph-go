# Webhooks

The package exposes a single credential-free route for each persisted bot:
`POST /telegraph/bots/{id}/webhook`. The ID is the local Bot.ID, not a
Telegram user ID or the numeric prefix of a token. The package does not
provide aliases or middleware for other URL formats.

```go
hook, err := telegraph.NewWebhook(
    telegraph.WebhookConfig{
        BotID: storedBot.ID,
        Secret: webhookSecret,
        Username: "example_bot", // optional, confirmed by operator
    },
    telegraph.Command("start", func(ctx context.Context, e telegraph.UpdateContext) error {
        _, err := e.Reply(ctx, telegraph.Text("Welcome"))
        return err
    }),
    telegraph.Action("open", func(ctx context.Context, e telegraph.UpdateContext) error {
        if _, err := e.EditText(ctx, telegraph.Text("Opened")); err != nil {
            return err
        }
        return e.Answer(ctx, "Done", false)
    }),
)
if err != nil {
    return err
}
// Set laravel.Options.Routes.Bare = hook.Routes, or call hook.Routes
// from an existing Bare registration callback.
```

Register the route before enabling delivery. Configure the same independently
generated secret for the route and Telegram. Use a unique random secret for
each bot (16–256 ASCII letters, digits, underscore or hyphen). Do not use
the bot token as the secret. Keep it in application configuration, outside
source control.

```go
client, err := telegraph.NewClient(storedBot, 10*time.Second)
if err != nil {
    return err
}
defer client.CloseIdleConnections()
return client.RegisterWebhook(ctx, publicOrigin + hook.Path(), webhookSecret, false)
```

RegisterWebhook requires a stored bot ID and the canonical path for that ID
on an HTTPS URL. Query strings, userinfo, fragments, obvious local/private
addresses and unsupported ports are rejected. The caller must ensure the
origin is publicly reachable and has a valid TLS certificate; the library
does not perform DNS or connectivity probes. The legacy RegisterWebhook method registers message and callback_query only.
RegisterWebhookWithOptions allows an explicit subscription and MaxConnections.
A nil AllowedUpdates inherits ClientOptions or the legacy defaults; a non-nil
empty slice requests Telegram's default update set. No implicit pending drop. DeleteWebhook(ctx, dropPending) unregisters delivery;
neither method starts polling. Pending updates are retained unless the
caller explicitly passes true. WebhookInfo returns SDK status metadata,
with noncanonical URLs and upstream diagnostic text redacted. The response
must contain non-null url, has_custom_certificate and pending_update_count
fields of their expected types; missing fields are protocol errors, not an
indication that the webhook is disabled.

## Ingress and dispatch

Use Laravel Go Bare routes. The raw Router.Handle API leaves request bodies
unparsed. Authentication happens before reading the body or opening
persistence. Missing, duplicate, malformed and incorrect secret headers
are rejected. The configured secret is compared by fixed-size SHA-256
digest using constant-time comparison. The stored bot is resolved from the
writer connection; a missing bot is rejected. Request bodies are limited
to 1 MiB, including requests without Content-Length. Only application/json
without Content-Encoding is accepted.

The decoder requires a positive update_id and exactly one object-shaped
update member, rejects malformed or duplicate JSON fields and trailing
data, and uses native SDK models, retaining the stricter legacy message/callback
validators. Unknown object-shaped update kinds are acknowledged without dispatch.
Known updates without matching routes remain no-ops; typed routes validate
essential event identities and required wire fields before invoking application
code. Missing/null required values are distinguished from explicit false, zero
and empty arrays. Incoming reaction variants must have their required payloads;
unknown reaction variants are rejected. Incoming polls (including message-embedded
polls) require their core question, type, options, counters and boolean fields.
Poll answers require an explicit numeric or persistent option-ID array; an
empty array represents a retracted vote. This is not a full Telegram schema
validator. Legacy-only webhooks ignore other object-shaped update kinds. A
single route snapshot governs decoding and dispatch for each request.

Handlers are registered explicitly before serving. Duplicate registrations,
invalid names and nil handlers are errors. Legacy command/action registration is immutable after construction. Commands require a bot_command entity at offset zero whose UTF-16 length
matches the complete ASCII command token, including an optional username.
Ordinary text and code-formatted commands do not match legacy commands. The remaining
trimmed text becomes Parameter. Addressed commands are
accepted only for an explicitly configured matching username (case
insensitive); if no username is configured, addressed commands are ignored.
Callback actions use EncodeCallback/DecodeCallback; no reflective dispatch.

Additional routes use RegisterUpdate(name, match, handler), where match receives
a native *models.Update. Registered legacy command/action handlers have priority;
otherwise the first matching typed route runs. UnregisterUpdate removes a route
for subsequent dispatch snapshots. Matchers must be pure and concurrency-safe.
Use native fields for ordinary text, business messages, reactions, pre-checkout
and successful payments, inline queries, polls, join requests, member/bot
status changes and migration messages. The SDK's EffectiveUser/EffectiveChat
project native actor/context data without fabricating a chat for inline or poll
events. WriteAccessAllowed is native message data, not Mini App authentication.
Explicit typed fallback routes can intentionally handle unmatched legacy
commands/actions; callback decoding rules still apply. No implicit chat creation.

NewWebhookWithOptions accepts ClientOptions and ordered UpdateMiddleware.
Policy runs before middleware and the selected handler; matchers run only
after webhook authentication and must not perform side effects. Middleware may
short-circuit, return a safe error, or call next synchronously at most once.
The library rejects repeated next calls. Do not retain next, mutate event
identity or use a background handler. Concurrent dispatch uses route snapshots.

UpdateContext exposes the SDK Update, Message, From, Chat and callback data,
plus the resolved Bot, Client and optional StoredChat. A missing sender on
a message is represented by nil; callback sender is required. Inline
callbacks have no chat, and inaccessible callback messages are represented
separately. Reply sends to the event chat; EditText and ReplaceKeyboard
require an accessible callback message or inline message ID; Answer
acknowledges the callback. These use the M2 client and typed results/errors.

Unknown chats are not automatically persisted. After checking application
authorization, a handler may call AssociateChat(ctx, name) explicitly.
An optional WebhookConfig.Policy runs before middleware and the selected handler, and
may return ErrWebhookRejected. The library does not enforce private-chat,
sender ownership, or other domain rules. Policy and handlers are trusted
application code; keep policy free of side effects, and do not retain
request-scoped context for background work.

## Acknowledgement and deployment

| Outcome | HTTP status |
|---|---|
| Handled successfully or ignored | 200 |
| Malformed update or callback | 400 |
| Missing/wrong/duplicate secret, unknown bot, policy denial | 403 |
| Wrong path | 404 |
| Unsupported method | 405 |
| Oversized body | 413 |
| Unsupported content type/encoding | 415 |
| Persistence/handler failure or panic | 500 |
| Request canceled or cooperative deadline exceeded | 503 |

The webhook responds only after the synchronous handler returns. No
background SDK worker or ProcessUpdate is used. The existing error-returning
handler pipeline is retained because SDK ProcessUpdate does not return handler
errors to the caller. Responses contain no raw
payloads, credentials or application error strings. A handler can still
cause side effects before a failure; Telegram may retry any non-2xx
response. Use application-level idempotency based on bot and update ID.
There is no exactly-once guarantee or automatic retry of outbound messages.

DefaultWebhookTimeout is 10 seconds, configurable in WebhookConfig. The
deadline propagates to database operations and outbound calls. Go cannot
forcibly stop an uncooperative handler or context-insensitive body reader;
configure the HTTP server and reverse proxy with bounded read/header/write
timeouts and request limits. Run the server with a trusted HTTPS proxy or
TLS configuration. Never log the secret header, body, bot tokens or
upstream diagnostic content in custom logging/tracing. The canonical
route itself contains no credentials. Configure access logging accordingly.

Tests use fake loopback Telegram endpoints, a real Laravel Bare route,
and disposable PostgreSQL. No live Telegram, polling or automatic DB
writes occur during registration.
