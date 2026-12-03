# Messaging and inline keyboards

Create a client from a stored Bot (or a Bot containing a token) and reuse
it for that bot. NewClient validates the token path syntax and performs no
GetMe or other network call. The default timeout is 15 seconds; pass a
positive duration to override it. Calls take context.Context. The production
endpoint is https://api.telegram.org, with no environment proxy or redirects.
The adapter uses the pinned SDK to serialize requests and decode models.

```go
client, err := telegraph.NewClient(storedBot, 10*time.Second)
if err != nil {
    return err
}
keyboard := telegraph.NewKeyboard().Row(
    telegraph.NewButton("Open").Action("open").Param("id", "123"),
    telegraph.NewButton("Website").URL("https://example.com"),
)
message, err := client.ForChat(storedChat).Send(ctx,
    telegraph.HTML("<b>Hello</b>").
        WithoutPreview().
        Keyboard(keyboard),
)
if err != nil {
    return err
}
messageID := message.ID
```

Text sends plain text; HTML sets parse_mode to HTML (escape untrusted text
before including it in markup). WithoutPreview uses link_preview_options
with is_disabled=true. Chat accepts a decimal signed nonzero Telegram ID
or @channel username; ForChat additionally checks the stored bot ID.
It never creates or updates database records. Use the same client across
calls. Message, Button and Keyboard are independent value builders; keep
their returned values. Row copies its arguments; Flatten places each
button in its own row. Markup returns a fresh SDK InlineKeyboardMarkup.

## Edit and answer

- ChatClient.EditText(ctx, messageID, message) edits a chat message.
- ChatClient.ReplaceKeyboard(ctx, messageID, keyboard) edits only the markup.
- Client.EditInlineText and Client.ReplaceInlineKeyboard use inline message IDs.
- Client.AnswerCallback(ctx, bot.AnswerCallbackQueryParams{...}) acknowledges
  a callback using the SDK's typed parameters.

An omitted keyboard omits reply_markup from the request; an attached empty
NewKeyboard() sends {"inline_keyboard":[]}, explicitly requesting removal.
Telegram determines how omitted fields affect edits. EditResult.Message is
the SDK message for a chat edit; EditResult.Inline is true for a successful
inline edit, with Message nil. No message ID is fabricated. A missing, zero,
incorrect or invalid message ID (or wrong numeric chat ID) is a protocol
failure; the result of delivery may still be unknown.

## Legacy callbacks

EncodeCallback and DecodeCallback use action:name;key:value in insertion
order, matching the action-first payloads produced by DefStudio Telegraph.
Param takes a string; use strconv to format integers. The encoder trims the
same ASCII edge characters as PHP trim. Empty parameter values are supported.
The complete payload must be valid UTF-8 and at most 64 bytes. Empty action
or keys, duplicate keys (including action), embedded NUL, colon and semicolon
in values, malformed pairs and noncanonical whitespace are rejected. PHP
splits values on colon and overwrites duplicate keys; rejecting those
ambiguous cases prevents silent truncation/overwrites. No escaping scheme
is invented. Decoding does not authorize or dispatch an action.
Only URL and action buttons are supported in this milestone.

## Delivery failures

Use errors.As(err, &deliveryError) for *DeliveryError. Kind distinguishes
validation, transport, HTTP, API, protocol and cancellation. HTTPStatus,
Code, RetryAfter (seconds) and MigrateToChatID carry safe numeric metadata
when available. errors.Is supports ErrInvalidInput, context cancellation/
deadline and known SDK API sentinels. Raw response descriptions, request
URLs, bodies and underlying transport errors are not returned.

Non-2xx is never success, even with ok:true. The response envelope uses
strict JSON decoding: duplicate names (including case variants of known
envelope/parameter fields), malformed values and contradictory success/error
fields are rejected. A success must contain a non-null result and no
error_code or parameters. An API failure must contain a valid error_code,
no result, and optional object-shaped error parameters. Contradictions
are ProtocolError with Unknown=true, not a confirmed rejection. A non-2xx
non-object gateway response remains HTTPError. Valid API error metadata is
preserved. The SDK still decodes the typed success result.
Responses are limited to 2 MiB for these operations.
The adapter does not automatically retry, follow redirects or replay
ambiguous POST requests. DeliveryError.Unknown indicates the operation
may have reached Telegram; do not assume that a timeout or cancel implies
non-delivery. Validation and pre-canceled contexts make no request. The
library does not implement delivery deduplication.

Tests use a private loopback HTTP listener or a non-networking transport.
NewClientWithTransport accepts a trusted http.RoundTripper for offline tests;
the official Telegram origin is retained. See [webhooks](webhooks.md) and
[notifications](notifications.md) for framework integration.
