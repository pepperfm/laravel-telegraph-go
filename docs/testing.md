# Offline testing

FakeTransport is an opt-in HTTP transport for the real Telegram SDK client.
It works with NewClientWithTransport, ClientOptions.Transport, webhook and
notification transport configuration, QueueOptions.Transport and
ConsoleCommands. Each instance has its own synchronized history and replies;
there is no global facade replacement and no network fallback.

```go
fake := telegraph.NewFakeTransport()
err := fake.ReplyResult("sendMessage", models.Message{
    ID: 42, Date: 1,
    Chat: models.Chat{ID: 123, Type: models.ChatTypePrivate},
})
if err != nil {
    return err
}
client, err := telegraph.NewClientWithTransport(bot, 0, fake)
if err != nil {
    return err
}
defer client.CloseIdleConnections()

_, err = client.Chat("123").Send(ctx, telegraph.Text("Hello"))
if err != nil {
    return err
}
if !fake.Sent("sendMessage", map[string]string{
    "chat_id": "123", "text": "Hello",
}) {
    return errors.New("expected fixture message")
}
```

Use a synthetic valid bot token. The SDK still performs serialization,
validation and response decoding. Replies are repeatable per method and
must be configured explicitly, including for getMe, polling and management
calls. Unknown/unconfigured methods fail closed rather than returning a
generic success envelope. Reply(method, status, body) supplies a raw API
fixture (including malformed responses or Telegram errors); Fail(method)
supplies an opaque transport error. ReplyResult encodes a native typed
result. All response bodies are copied on configuration.

Sent checks a subset of exact wire fields. Use !Sent for absence,
len(fake.Requests()) == 0 for no requests, and Requests for count, order,
bot ID, file path, JSON field decoding and other custom predicates.
A captured request means transport was attempted, not necessarily
successful. History includes unconfigured and failed requests that were
valid at the transport boundary; invalid requests rejected earlier do not
appear. Assert queue dispatch separately using Laravel's native queue test
facilities; FakeTransport sees actual execution, not enqueue.

For multipart uploads, request.Files maps the field name to filename,
size and SHA-256. FakeFile.Matches(filename, fixtureBytes) verifies exact
bytes without keeping the upload in memory or writing temporary files.
For binary download, configure getFile metadata and
Reply(telegraph.FakeDownloadMethod, 200, fixtureBytes); the recorder
captures the separate download request and token-free FilePath, including
paths containing nested file/bot segments and configured gateway prefixes. One binary
reply per fake instance is supported; configure a new reply between cases.

Requests returns independent copies. Reset clears history but retains
replies. Capture is bounded to 256 requests, 256 parts per request, 1 MiB
of field values and the normal 50 MiB upload budget; API replies and
binary replies use the library's corresponding response limits. Oversized
or malformed requests fail closed. Reset between independent tests; when
sharing a fake, configure replies before concurrent requests. The captured
order is the order in which requests finish parsing, not goroutine start order.

No raw URLs, headers, bot credential segment or file bytes are recorded.
Known credential fields are redacted; the request's bot token and supplied
webhook secret are removed from captured values. BotID is the Telegram bot
ID from its token prefix, not the persisted Bot.ID. Arbitrary application
payloads cannot be guaranteed secret-free: use synthetic text, callback
data, file names and replies only, and do not dump Requests or fixture
configuration into production logs. The fake is not a production client
or an emulator of Telegram's complete state.
