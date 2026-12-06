# Notifications and deep links

Register a native Laravel Go channel with the package:

```go
options.NotificationChannels = []notification.Channel{
    telegraph.NewNotificationChannel(nil),
}
```

The same channel can be registered through a package's Registrar.NotificationChannels.
The nil argument uses the default Telegram HTTP transport. For offline tests,
supply a trusted concurrency-safe http.RoundTripper. NewClientWithTransport
and WebhookConfig.Transport use the same seam. The SDK still constructs the
actual Telegram requests; the API origin stays https://api.telegram.org.
Custom transports are trusted application code and must respect cancellation.
CloseIdleConnections may close idle connections on a shared transport.

## Typed notification route and message

A recipient implements TelegramRoute() telegraph.NotificationRoute, returning
the persisted bot ID and the associated chat's Telegram chat ID (string, not
the local chat row ID). The chat ID must be a canonical nonzero signed
decimal integer. Usernames are not stable recipient identities and are
rejected by the channel before persistence lookup or HTTP delivery.
Laravel may enqueue an invalid route before delivery-time validation;
the channel rejects it when the queued job runs. Direct Client.Chat
still supports usernames. A zero route skips delivery. Routes can also
be used with notification.Routes under telegraph.NotificationChannelName.

Construct the notification payload using the existing fluent builders:

```go
message, err := telegraph.NewNotificationMessage(
    telegraph.HTML("<b>Notice</b>").
        WithoutPreview().
        Keyboard(telegraph.NewKeyboard().Row(
            telegraph.NewButton("Open").Action("open").Param("id", "123"),
        )),
)
```

Return the value (not a pointer) in notification.Messages.Channels. Laravel
validates it before sending or enqueueing. Plain, HTML, Markdown and MarkdownV2 text, preview suppression,
silent/protected delivery, positive reply/thread IDs and URL/action inline
keyboards round-trip through NotificationMessage. HTML and WithoutPreview
retain the original queued JSON semantics. Unsupported keyboard fields and
conflicting or unknown parse modes are rejected. An absent keyboard differs
from an explicitly empty inline_keyboard array. ForceReply, null or missing
inline_keyboard within a nonnil markup, and empty rows are rejected.

Optional NotificationMessage.BotID and ChatID override the corresponding
recipient route fields. Both still resolve to an associated stored chat;
no token or username override is accepted. A native zero route skips the
channel before message overrides, so use an explicit nonzero recipient
route or notification.Routes for on-demand delivery. Attachments are not
part of the pinned PHP notification message contract; see
[Standalone queued requests](queue.md) for typed media delivery.

Use the framework's notification.Send or notification.Queue. Queue jobs
serialize the route and message; bot tokens, SDK clients and request contexts
are not part of that data. Keep application credentials out of message text,
URLs and callback parameters as well. At delivery time the channel resolves
the current stored bot and associated chat, then sends one message.
Missing routes or invalid persistence fail without a Telegram request.
Laravel supplies the application-scoped context during HTTP requests and
jobs; standalone code should use app.Context(ctx).

Notification delivery returns an error, not a message ID. Use the regular
Client.ForChat(chat).Send(ctx, message) when a caller needs the message ID.
The channel returns a terminal queue.Fail error on delivery failure.
Direct sends outside a queue attempt preserve errors.Is/As, including
context cancellation and deadlines. Inside a queue attempt, the pinned
Laravel Go version replaces errors matching the attempt's cancellation
with its context cause before interpreting queue.Fail. The adapter therefore
preserves the safe DeliveryError metadata (Kind=CanceledError and Unknown)
but intentionally omits the context sentinel from that terminal error.
Inspect errors.As and those fields for worker-side cancellation. This also
covers cancellation arriving immediately after the handler returns.
Native Laravel worker tests verify terminal settlement after an ambiguous
transport failure or cancellation during delivery. Worker termination,
lease expiry, failures outside the channel and explicit retries remain
outside that guarantee. Application-level idempotency is the responsibility
of the consumer.

## Deep links

StartLink("example_bot", "abc") yields https://t.me/example_bot?start=abc.
Supply an already encoded opaque start payload of 1–64 ASCII letters, digits,
underscores or hyphens; an empty payload produces an ordinary bot link.
The function checks syntax, not the existence or ownership of the bot
username. Token generation, storage, authorization and expiry belong to the
application. Use the /start handler's Parameter for the resulting command.

## Verification

Run make integration (or make verify) to exercise the library's PostgreSQL
tests and the independent example.com/telegraph-consumer module. The latter
uses the real framework, explicit configuration, an isolated PostgreSQL
cluster and a non-networking HTTP transport. It tests synchronous notification
delivery, the framework sync queue and native Queue/Deliver serialization.
The isolated PostgreSQL integration suite also executes actual native
queue workers for old/new notification snapshots and standalone requests,
including terminal failed-job state. No external broker is required.
