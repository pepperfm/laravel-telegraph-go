# Media and files (unreleased)

Available on the development branch, not in v0.2.0. Use the existing
bot-scoped Client and ChatClient. All calls use context.Context, native
go-telegram/bot parameters and models, and the same safe delivery errors
as [messaging](messaging.md). No raw SDK client, new HTTP serializer or
local file path loading is exposed.

## Send media

```go
message, err := client.Chat(chatID).SendPhoto(ctx, bot.SendPhotoParams{
    Photo: &models.InputFileUpload{
        Filename: "photo.jpg",
        Data:     source, // caller-owned io.Reader
    },
    Caption:   "<b>Photo</b>",
    ParseMode: models.ParseModeHTML,
})
```

Pass a file ID or supported URL through
&models.InputFileString{Data: "file-id"} instead of an upload.
Telegram decides which references are allowed by each endpoint. The adapter
does not fetch source URLs, open arbitrary local paths or infer filenames.
To upload a local file, open it explicitly in application code and close it
after the synchronous call. Filenames must be safe single path components.

| ChatClient method | Native parameters |
|---|---|
| SendPhoto | bot.SendPhotoParams |
| SendAnimation | bot.SendAnimationParams |
| SendVoice | bot.SendVoiceParams |
| SendDocument | bot.SendDocumentParams |
| SendVideo | bot.SendVideoParams |
| SendVideoNote | bot.SendVideoNoteParams |
| SendAudio | bot.SendAudioParams |
| SendSticker | bot.SendStickerParams |
| SendLocation | bot.SendLocationParams |
| SendContact | bot.SendContactParams |
| SendDice | bot.SendDiceParams |
| SendVenue | bot.SendVenueParams |
| SendMediaGroup | bot.SendMediaGroupParams |
| EditMessageCaption | bot.EditMessageCaptionParams |
| EditMessageMedia | bot.EditMessageMediaParams |

Sends return *models.Message and error, albums return []*models.Message
and error, edits return EditResult and error. The caller may omit ChatID
or supply the same canonical ID; it cannot override the target. Explicit
business IDs must match returned messages. Native options include captions,
parse modes, entities, thumbnails, covers where supported by SDK, duration,
dimensions, spoiler, streaming flag, silent/protected sends, thread,
reply and keyboard. Ephemeral callback-targeted sends are outside this scope.

## Albums and editing

```go
messages, err := client.Chat(chatID).SendMediaGroup(ctx, bot.SendMediaGroupParams{
    Media: []models.InputMedia{
        &models.InputMediaPhoto{Media: "photo-id"},
        &models.InputMediaVideo{Media: "video-id"},
    },
})
```

Albums contain 2–10 photo/video items or homogeneous audio/document items.
For uploaded album media, set Media to "attach://photo.jpg" and
MediaAttachment to the caller-owned reader. Nested thumbnail uploads use
the SDK InputFileUpload type. Attachment names must be safe and unique
within the operation and must not collide with any native top-level album/edit
field, including omitted fields. Video cover uploads are supported by SendVideo;
the pinned InputMediaVideo cover has no separate upload reader, so use a
file ID or URL for that nested field. Do not mix unrelated media categories.
The adapter validates the returned count, message IDs, expected media types,
a common nonempty MediaGroupID and chat/business scope. Single sends and
chat media edits require the corresponding returned media object; file media
require usable file IDs and unique IDs. This is not exhaustive DTO validation.

EditMessageCaption supports clearing captions; EditMessageMedia supports
the native photo/video/animation/audio/document media types. Inline edits
use Client.EditInlineMessageCaption or Client.EditInlineMessageMedia with
an explicit inline ID. Inline media cannot upload files; pass a file ID
or URL. Unsupported SDK media variants (including voice-note edits) are
rejected before attachment reads or network I/O. Existing caption/markup omission semantics are those of the SDK
and Telegram. Native models remain caller-owned; the adapter copies
descriptors before wrapping readers. Do not mutate them during a call.

## Resource limits and ownership

MaxUploadBytes is 50 MiB of aggregate attachment content per operation,
including thumbnails and covers. The SDK buffers multipart data in memory;
this is not a streaming upload API and memory also includes multipart
overhead, native metadata and allocation capacity. Concurrent requests
each have their own budget; the application owns concurrency limits.
Unknown-length readers are bounded during SDK form preparation, before HTTP.
The configured timeout/context covers that preparation and the request;
cancellation is checked between Read calls. A blocked arbitrary io.Reader
cannot be forcibly interrupted; the caller must supply a cooperative reader
and owns its lifetime. No hidden goroutines, file opens, reader closes or
automatic delivery retries. Local reader failures are safe errors with
Unknown=false; raw errors and payloads are not exposed.

## Download and store

```go
// dst is a caller-owned io.Writer, e.g. a temporary file or storage stream.
written, err := client.DownloadFile(ctx, fileID, dst)
```

GetFile(ctx, fileID) retrieves *models.File through the checked SDK JSON
transport. DownloadFile obtains fresh metadata and uses SDK FileDownloadLink
internally, never returning the credential-bearing URL. It verifies
relative file paths and origin, rejects redirects and non-200/partial
responses, and streams bytes through the same underlying HTTP transport.
MaxDownloadBytes is 20 MiB. Known and unknown lengths are bounded; metadata
or Content-Length mismatches are rejected. The response body is closed
on all paths. The caller owns dst and its close/commit policy; a partial
write count is returned on errors, so use a temporary destination and
commit or rename only on success. A blocked arbitrary writer must be
unblocked by the caller. Laravel-specific disk/storage integration is M8.

## Upstream discrepancy: video-note editing

The pinned DefStudio v1.73.0
[TelegraphEditMediaPayload::videoNote](https://github.com/defstudio/telegraph/blob/805168482dd754126d89eefb2ee4c397aaa3a63b/src/ScopedPayloads/TelegraphEditMediaPayload.php)
emits media type video_note. The pinned go-telegram/bot v1.31.1 does not
expose InputMediaVideoNote; the documented
[Telegram editMessageMedia](https://core.telegram.org/bots/api#editmessagemedia)
does not list video-note editing or such an input media type.
SendVideoNote is implemented. Do not invent a raw request, substitute a
regular video (different semantics), or mark the entire api-edit-message-media
contract complete until this discrepancy is resolved or the scope exception
is explicitly approved. TestMediaEditWire tests supported variants without
registering the exact full parity contract. No live Telegram calls are made.
