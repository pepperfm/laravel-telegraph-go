# Rich messages and business operations

Use the native SDK types from github.com/go-telegram/bot and its models package.
The adapter reuses the established transport, context cancellation and delivery
errors. It does not duplicate Telegram DTOs.

## Rich messages

ChatClient.SendRichMessage accepts bot.SendRichMessageParams with exactly one
nonempty content source: HTML, Markdown or native InputRichBlock values.
The method supplies the scoped ChatID, rejects mismatches, and checks the
returned message ID, chat, explicit business connection and rich content.
The native rich DTO graph is validated before encoding and after delivery.
Cyclic or excessively nested input, unknown text variants and an oversized
graph are rejected before HTTP. The graph walk is bounded to 256 traversal
levels and 100,000 visited values (including nested DTO fields); unknown or
incomplete decoded tagged variants are protocol errors with unknown delivery
outcome. Shared acyclic subtrees are supported within these limits.
Known variants also require usable primary media file identifiers, positive
mentioned user IDs, link/reference/anchor targets and custom emoji identifiers.
Required nested block, list, table and button collections must be present;
explicit empty collections remain distinguishable from omitted or null ones.
Maps require positive dimensions, nonnegative zoom and valid coordinate
ranges. These checks cover representable missing/invalid payloads, not the
entire Telegram schema: in particular, an omitted SDK value-typed Location
cannot be distinguished from valid (0, 0) coordinates after decoding.

Reply parameters, keyboards, silent/protected sends, RTL and entity detection
options use the native SDK fields. Existing media references (file IDs or URLs)
are supported; upload readers, ephemeral messages and rich editing are outside
the pinned PHP scope and are rejected before transport. Callers must not mutate
nested SDK values during a call.

## Business operations

ChatClient.ReadBusinessMessage accepts bot.ReadBusinessMessageParams. The
chat must have a positive numeric private-chat ID; the supplied ChatID may be
omitted or match it. Set BusinessConnectionID and a positive MessageID.

Client.DeleteBusinessMessages accepts bot.DeleteBusinessMessagesParams with a
nonempty BusinessConnectionID and 1–100 positive message IDs. The Telegram
endpoint does not take a ChatID; the caller must select messages from a single
chat and Telegram checks connection rights. The library does not infer a
business connection, persist business state or grant permissions.

Ordinary SendMessage and SendRichMessage accept an explicit business connection
per call. An unexpected connection in the response to an explicitly scoped
send is a protocol error.

## Pinned SDK limitations

RichBlockListItem.Value is an int with omitempty in go-telegram/bot v1.31.1.
It cannot distinguish a missing value from an explicit zero after decoding,
whereas the PHP DTO has a nullable value. TestRichContentSupported reproduces
the loss using a local HTTP fixture. The rich-content parity contract remains
open; supported rich variants are tested separately. No raw transport or
duplicate DTO is introduced to hide the discrepancy.
