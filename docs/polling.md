# Long polling

Call `Webhook.StartPolling(ctx)` from an application-owned process, with
the Laravel application context. The same bot-bound router, explicit
command/action registrations, typed routes, policy and middleware apply.
Construction is offline. The webhook configuration still requires a valid
secret, but polling does not use or transmit it.

```go
router, err := telegraph.NewWebhookWithOptions(
    telegraph.WebhookConfig{BotID: botID, Secret: webhookSecret},
    telegraph.WebhookOptions{
        Client: telegraph.ClientOptions{
            PollTimeout: 30 * time.Second,
            AllowedUpdates: bot.AllowedUpdates{"message", "callback_query"},
        },
    },
    telegraph.Command("start", handleStart),
)
if err != nil {
    return err
}
return router.StartPolling(ctx)
```

The example assumes an application-provided context, persisted bot ID,
secret and handler. The adapter resolves the persisted bot before polling,
rechecks its identity for each update, and reuses the native SDK client.
No chat is created automatically. The per-event timeout and authorization
pipeline apply. One run per router is allowed; concurrent calls fail with
ErrPollingActive. Do not run independent routers for the same bot or combine
active Telegram webhook delivery with polling. A 409 conflict is explicit;
no implicit webhook registration, removal or drop-pending call is made.

## Offsets and cancellation

SDK Start owns the queue, dispatch and offset; one synchronous SDK worker is
configured. ClientOptions.LastUpdateID is a nonnegative last acknowledged ID
(not the next offset); the SDK sends ID+1, default 1. Negative offsets and
overflowing checkpoints are rejected. Each run creates a fresh SDK client
and starts at the configured checkpoint. Telegram may redeliver unconfirmed
updates; the adapter does not persist checkpoints.

The SDK confirms handoff, not durable handler completion. Even with a
synchronous worker, a subsequent poll may acknowledge an update while the
handler runs. Cancellation or failure can leave an acknowledged update
unprocessed or cause redelivery. Exactly-once is not guaranteed. Consumers
own deduplication and business transaction semantics. Cancel the caller
context to stop; handlers must cooperate, and non-cooperative handlers can
prevent shutdown.

## Errors

Use errors.Is with context.Canceled, context.DeadlineExceeded, ErrPollingActive
or ErrPollingStopped. Use errors.As for DeliveryError (API/protocol errors)
or PollingDispatchError (safe pipeline status). Handler errors, panic,
policy rejection, timeout and changed bot identity terminate the run.
Transient read errors use native bounded backoff and optional safe diagnostics.
API/HTTP 4xx and malformed batches stop polling; for rate limits, honor
DeliveryError.RetryAfter before restarting. Required fields in the bounded
batch are checked before SDK dispatch. The strict webhook decoder and pinned
SDK decoder must agree on the native DTO; ambiguous payloads reject the
batch. Unknown kinds recognized by neither decoder settle as no-ops without
invoking catch-all handlers. Startup cancellation and deadlines preserve
context error identity. Raw payloads and handler errors are
not exposed. No automatic retry of application handler operations.

## Upstream gaps

Pinned go-telegram/bot v1.31.1 has no public one-shot GetUpdates or general
raw API request method. Those contracts remain open; no parallel transport
or simulated one-shot Start/cancel is provided.
