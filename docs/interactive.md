# Polls, inline mode, payments and games (unreleased)

These operations use native go-telegram/bot v1.31.1 params and models,
the existing Client/ChatClient, context and safe delivery errors.
They are not part of v0.2.0. All examples are compile-tested. No raw
fallback, additional transport, hidden retries or application state is added.

| Receiver | Method | Native argument |
|---|---|---|
| ChatClient | SendPoll | bot.SendPollParams |
| Client | AnswerInlineQuery | bot.AnswerInlineQueryParams |
| Client | AnswerPreCheckoutQuery | bot.AnswerPreCheckoutQueryParams |
| ChatClient | SendInvoice | bot.SendInvoiceParams |
| Client | CreateInvoiceLink | bot.CreateInvoiceLinkParams |
| Client | RefundStarPayment | bot.RefundStarPaymentParams |
| ChatClient | SendGame | bot.SendGameParams |

All methods accept context.Context first. Chat-scoped sends return
*models.Message and error, CreateInvoiceLink returns a string and error,
and the remaining operations return error. The adapter checks target
scope, required inputs, result variant and relevant response fields.
Telegram enforces server-dependent constraints; callers own authorization.

## Polls and quizzes

```go
anonymous := false
message, err := client.Chat(chatID).SendPoll(ctx, bot.SendPollParams{
    Question:         "Choose an answer",
    Type:             "quiz",
    Options:          []models.InputPollOption{{Text: "A"}, {Text: "B"}},
    CorrectOptionIDs: []int{0},
    IsAnonymous:      &anonymous,
})
```

The native API supports regular polls, multiple answers, nonanonymous
polls, closing time or open period, quiz explanations and zero-based
correct answer IDs. Use CorrectOptionIDs rather than the old singular
correct_option_id (replaced by Telegram). Text and option counts are
checked against current API constraints. Timed polls accept OpenPeriod
of 5–2628000 seconds; absolute CloseDate is checked by Telegram against
server time. The SDK's native Poll and PollAnswer preserve incoming data.
The adapter checks that plain question, description, explanation and option
texts match the requested content. For a field with parse mode, Telegram
may return transformed text; the adapter checks its structure rather than
reimplementing Telegram's parser. Adding options requires an explicitly
nonanonymous regular poll. The SDK omits AllowsRevoting=false, so the
regular-poll default (revoting enabled) cannot be explicitly disabled
through the pinned SDK. This newer SDK-only option is outside PHP parity.
New poll media fields are outside the pinned PHP contract; all poll,
explanation and option attachments are rejected before reader/transport
I/O. They require a separate SDK-only extension with bounded uploads.

## Inline answers

```go
err := client.AnswerInlineQuery(ctx, bot.AnswerInlineQueryParams{
    InlineQueryID: queryID,
    DisableCache:  true,
    IsPersonal:    true,
    Results: []models.InlineQueryResult{
        &models.InlineQueryResultArticle{
            ID:    "example",
            Title: "Help",
            InputMessageContent: models.InputTextMessageContent{
                MessageText: "Help",
            },
        },
    },
})
```

Pass native article, photo, gif, mpeg4 gif, video, audio, voice, document,
location, venue, contact, game and cached result variants. At most 50
results, unique IDs of 1–64 bytes, and offsets of at most 64 bytes.
A nil result slice is sent as an empty list. Optional media dimensions,
format and other server-dependent requirements are handled by Telegram.
Use DisableCache for explicit cache_time=0; CacheTime=0 alone leaves the
server default. IsPersonal and NextOffset control privacy and pagination.
No local result cache or URL fetching is performed. Inline invoice content uses
the same first-position pay-button and keyboard checks as SendInvoice.

Use Button with native models.InlineQueryResultsButton and StartParameter
for the private-chat switch, or WebApp for a Mini App (exactly one).
Use an empty URL to hide the article URL. Bot API 8.2 removed hide_url;
legacy PHP wire fields are not a compatibility goal.

## Payments

```go
message, err := client.Chat(chatID).SendInvoice(ctx, bot.SendInvoiceParams{
    Title:       "Order",
    Description: "Example order",
    Payload:     orderID,
    Currency:    "XTR",
    Prices:      []models.LabeledPrice{{Label: "Item", Amount: 10}},
})
```

Use whole integer amounts in the currency's smallest units. The adapter
checks positive total, integer overflow, valid payload byte length,
ordered tips, provider metadata, and the Star-specific single-price,
no-provider and no-tip constraints. Discount components may be negative.
Currency-specific server limits and provider-specific validation remain
with Telegram. ProviderData for invoice sends and links accepts
valid JSON without imposing a provider-specific shape. Inline invoice
content requires a JSON object as documented by Telegram. For XTR, Telegram ignores several traditional payment
provider/contact/shipping options; do not rely on them for Stars.
Use the normal SDK options for currency, provider token, photo, contact
details, shipping and start parameter. CreateInvoiceLink supports the
native subscription period where allowed by Telegram.

Pre-checkout must explicitly accept or reject with an error message.
The application must verify order identity, amount/currency and inventory
before acceptance. SuccessfulPayment, RefundedPayment, PreCheckoutQuery,
OrderInfo and ShippingAddress are native SDK DTOs. Invoice creation or
checkout acceptance does not prove that payment succeeded. Do not fulfill
an order until a valid successful payment update has been processed.
RefundStarPayment requires an explicit user and Telegram charge ID;
authorization and deduplication are the application's responsibility.

No secrets or payloads are added to delivery errors. The adapter does
not store provider tokens, payment records or run a checkout workflow.

## Games

SendGame uses bot.SendGameParams.GameShorName (the exact spelling in the
pinned SDK) to send an existing BotFather game. Message options include
business connection, thread, effect, notification, protection and
paid-broadcast flags. Native Game contains title, description, photo,
text, entities and animation. Telegram supplies a default play button;
an explicit game keyboard must put its CallbackGame button first.
Likewise an invoice keyboard must put its Pay button first.
Score methods are SDK-only and outside the pinned PHP endpoint inventory.

## Verified SDK wire differences

- Bot API 8.2 removed hide_url and documents the empty-URL replacement:
  [changelog](https://core.telegram.org/bots/api-changelog#january-1-2025).
- The current official Bot API parser chooses start_parameter before
  web_app. The pinned SDK emits web_app:null with a private switch,
  which the parser does not inspect in that branch.
- The SDK CallbackGame emits zero user_id and score; the official
  keyboard parser selects the game-button type by presence of the
  callback_game field and ignores its contents. Nonzero SDK score fields
  on a game button are rejected to prevent misleading configuration.
  These two wire differences are checked against the public
  [Bot API server source](https://github.com/tdlib/telegram-bot-api/blob/master/telegram-bot-api/Client.cpp)
  (get_inline_query_results_button / get_inline_keyboard_button_type)
  and exact local SDK wire tests. No live Telegram requests were made.

The existing unresolved contracts in earlier milestones remain open.
