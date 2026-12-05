# Messaging and keyboards

The expanded typed API below is available on the unreleased main branch (M7.1–2); the v0.2.0 tag retains the original MVP API.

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
defer client.CloseIdleConnections()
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

## Callback payloads

EncodeCallback and DecodeCallback use the package's action:name;key:value
format in insertion order. Param takes a string; use strconv to format integers.
The encoder trims ASCII edge characters (space, tab, newline, carriage return,
NUL and vertical tab). Empty parameter values are supported. The complete payload
must be valid UTF-8 and at most 64 bytes. Empty action or keys, duplicate keys
(including action), embedded NUL, colon and semicolon in values, malformed pairs
and noncanonical whitespace are rejected. No escaping scheme is invented.
Decoding does not authorize or dispatch an action. This is the Go package's own
contract, not a PHP compatibility guarantee.
The fluent Button supports URL/action buttons. Advanced button types use native SDK markup (see below).

## Typed messages and chat operations (unreleased)

For simple sends, use the existing value builder with explicit options:
```go
message, err := client.Chat(chatID).Send(ctx,
    telegraph.MarkdownV2("*Hello*").
        Silent().
        ProtectContent().
        InThread(7).
        ReplyTo(42).
        WithoutPreview(),
)
```

Markdown uses Telegram's legacy Markdown; MarkdownV2 selects MarkdownV2.
ReplyTo and InThread require positive IDs. Silent, ProtectContent, ReplyTo
and InThread are send-only options and are rejected by EditText and
EditInlineText. The notification snapshot remains the 0.2.x schema until M8;
it rejects new options that it cannot represent.

Use native SDK params for advanced fields such as message entities,
business connection IDs, link previews, replies and keyboard variants:
```go
message, err := client.Chat(chatID).SendMessage(ctx, bot.SendMessageParams{
    Text: "Choose",
    ReplyMarkup: models.ReplyKeyboardMarkup{
        Keyboard: [][]models.KeyboardButton{
            {{Text: "Contact", RequestContact: true}},
            {{Text: "Location", RequestLocation: true}},
        },
        ResizeKeyboard: true,
    },
})
```

Import github.com/go-telegram/bot and github.com/go-telegram/bot/models
for these types. The typed params are passed by value. For all chat-scoped
methods, omit ChatID or supply the same canonical string/int/int64 ID as
the ChatClient; a different target is rejected before I/O. Numeric IDs
are not converted through floating point. ForChat continues to check stored
bot ownership. Source IDs for forward/copy and explicit reply chat IDs may
be different because those operations explicitly target a source.
Callers retain ownership of nested SDK data and must not mutate it during
the call. The adapter does not validate every Telegram-specific combination
of SDK fields; Telegram validates semantics not covered by the adapter.
Only regular message replies are in the current parity scope, not ephemeral
message replies or rich-message editing. Text edit methods reject non-nil
RichMessage before reading attachments or issuing any request. Rich sends are available separately; rich editing remains outside pinned PHP parity.
Send and chat edits with an explicit business connection ID also require
a matching business connection in the returned message. Use explicit inline edit methods
with an inline ID and no conflicting chat/message/business ID.

| ChatClient method | Result |
|---|---|
| SendMessage(ctx, bot.SendMessageParams) | *models.Message |
| EditMessageText(ctx, bot.EditMessageTextParams) | EditResult |
| EditMessageReplyMarkup(ctx, bot.EditMessageReplyMarkupParams) | EditResult |
| DeleteMessage(ctx, id) | error |
| DeleteMessages(ctx, ids) | error (1–100 positive IDs) |
| PinChatMessage(ctx, bot.PinChatMessageParams) | error |
| UnpinChatMessage(ctx, id) | error (explicit positive ID) |
| UnpinAllChatMessages(ctx) | error |
| ForwardMessage(ctx, bot.ForwardMessageParams) | *models.Message |
| CopyMessage(ctx, bot.CopyMessageParams) | *models.MessageID |

Result-bearing methods also return an error. CopyMessage does not fabricate a
full message from a message ID. False, malformed or mismatched successful
results are protocol errors. Client.EditInlineMessageText and
Client.EditInlineMessageReplyMarkup accept the corresponding SDK params;
the existing fluent edit methods delegate to the same typed path.
Destructive operations are explicit; no automatic deletion, retry or unpin.

## Native keyboard variants (unreleased)

Native markup supports InlineKeyboardMarkup, ReplyKeyboardMarkup,
ReplyKeyboardRemove and ForceReply values or non-nil pointers. Use inline
markup for edits, and send a new message for reply-keyboard removal or
ForceReply. A non-nil empty inline row slice is an explicit removal;
omitting ReplyMarkup is different. Native buttons can use URL, callback data,
WebApp, LoginURL, CopyText, SwitchInlineQuery and
SwitchInlineQueryCurrentChat (use a pointer to an empty string for an empty
query), style, contact/location requests, poll/quiz requests and text.
ReplyKeyboardMarkup carries persistent, resize, one-time, selective and
placeholder options. Native callback data intended for Telegraph's Action
handler must be encoded with EncodeCallback; native markup does not
automatically encode callback strings.

The fluent Keyboard additionally supports Chunk(size) (returns an error
for nonpositive size), RightToLeft(), ReplaceButton(label, button) and
DeleteButton(label). These return independent layouts; replacement/removal
applies to all matching labels. Flatten makes single-button rows.
For native inline/reply keyboard models, use explicit nested slices to
express row layout (including PHP's width-based layouts), slices.Chunk for
grouping, slices.Reverse for RTL within rows, and slices.DeleteFunc or
ordinary Go loops for replacement/removal. Native SDK model JSON is usable
directly; no second builder or PHP array representation is required.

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
