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
validates it before sending or enqueueing. Plain/HTML text, preview
suppression and URL/action inline keyboards round-trip through the
serializable NotificationMessage. Unsupported keyboard fields are rejected
rather than silently dropped. New direct-message Markdown modes and send-only
options (silent/protect/reply/thread) are rejected by NewNotificationMessage
until the notification contract is expanded in M8. A nil keyboard differs from an explicitly
empty keyboard.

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
The channel does not retry. Laravel's queue may retry jobs, including after
an ambiguous transport failure. A repeated update may also dispatch again.
Application-level idempotency is the responsibility of the consumer.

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
delivery, the framework sync queue and native Queue/Deliver serialization,
not an external queue worker or Redis service.
