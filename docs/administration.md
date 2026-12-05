# Administration (unreleased)

These operations use the existing bot-scoped Client and ChatClient and
native go-telegram/bot params/results. They are not available in v0.2.0.
All operations are explicit synchronous calls with context.Context, safe
DeliveryError, and the same checked SDK transport. No local chat model
is modified by reading or changing Telegram state. Permissions and
authorization are enforced by Telegram; application authorization remains
the caller's responsibility.

For ChatClient params, omit ChatID or supply the same canonical ID.
The wrapper fills the target on a copy of the input. User IDs and thread
IDs must be positive. Numeric IDs use int64 without floating-point
conversion. A username target is resolved by Telegram. Do not mutate
caller-owned nested native SDK values during synchronous calls.

## Chats

| ChatClient method | Additional arguments after ctx |
|---|---|
| SendChatAction | bot.SendChatActionParams |
| SetChatTitle | bot.SetChatTitleParams |
| SetChatDescription | bot.SetChatDescriptionParams |
| SetChatPhoto | bot.SetChatPhotoParams |
| DeleteChatPhoto | none |
| SetMessageReaction | bot.SetMessageReactionParams |
| ExportChatInviteLink | none |
| CreateChatInviteLink | bot.CreateChatInviteLinkParams |
| EditChatInviteLink | bot.EditChatInviteLinkParams |
| RevokeChatInviteLink | link string |
| LeaveChat | none |
| GetChat | none |
| SetChatMenuButton | bot.SetChatMenuButtonParams |
| GetChatMenuButton | none |
| ApproveChatJoinRequest | userID int64 |
| DeclineChatJoinRequest | userID int64 |

GetChat returns *models.ChatFullInfo. ExportChatInviteLink returns a
string, and the create/edit/revoke invite methods return
*models.ChatInviteLink; they also return an error. GetChatMenuButton returns
models.MenuButton and error. The other operations return error, with a
false success result treated as a protocol error. Creating/revoking links
does not implicitly leave the chat or update the database. Invite results
must belong to the current Telegram bot; create and edit must return a
non-primary link with the requested options. Creation checks default values
as well; editing checks only options actually sent by the pinned SDK.
Revocation validates the requested link and revoked state, including primary
links. Export creates
a new primary link; Telegram revokes the previous primary link.

SetChatPhoto requires an explicit models.InputFileUpload, not an arbitrary
local path or remote URL. It shares the media upload budget/cancellation
path with a 10 MiB limit, never closes the reader, and leaves format and
dimension validation to Telegram. SetMessageReaction accepts one native
emoji or custom-emoji reaction, or an empty slice to clear reactions.
Paid reactions cannot be set by bots. Menu buttons support default,
commands, and WebApp variants (HTTPS); chat-specific menus require a
numeric private chat ID. Client.SetChatMenuButton with omitted ChatID
changes the bot's default menu.

## Members

```go
err := client.Chat(chatID).BanChatMember(ctx, bot.BanChatMemberParams{
    UserID:         userID,
    UntilDate:      until,
    RevokeMessages: true,
})
```

| ChatClient method | Additional arguments after ctx |
|---|---|
| GetChatMemberCount | none |
| GetChatMember | userID int64 |
| GetChatAdministrators | bot.GetChatAdministratorsParams |
| SetChatPermissions | bot.SetChatPermissionsParams |
| BanChatMember | bot.BanChatMemberParams |
| UnbanChatMember | bot.UnbanChatMemberParams |
| RestrictChatMember | bot.RestrictChatMemberParams |
| PromoteChatMember | bot.PromoteChatMemberParams |

GetChatMemberCount returns int, GetChatMember returns *models.ChatMember
(native tagged union), GetChatAdministrators returns []models.ChatMember.
All also return error. The adapter checks the member variant and user ID;
administrator lists must contain unique owner/administrator IDs. Permissions
use native models.ChatPermissions. RestrictChatMember requires a non-nil
permissions value. SetChatPermissions and RestrictChatMember accept
complete SDK permission values, not a merge patch. PromoteChatMember
supports granting rights, not explicit false rights (see gaps below).
Until the SDK preserves false values, CanRestrictMembers must be explicitly
true. Telegram defaults an omitted value to true when promoting channel
administrators; the adapter rejects false before I/O, rather than granting
a permission the caller did not request. No implicit chat lookup or
automatic elevation is performed. This conservative restriction applies
to all chat targets. This is not a full rights replacement or demotion API.
For unban, set OnlyIfBanned explicitly to true if already-present members
must not be removed (the PHP helper defaults to this, the SDK does not).

Client.GetUserProfilePhotos(ctx, bot.GetUserProfilePhotosParams) returns
*models.UserProfilePhotos with native nested PhotoSize arrays, total count
and pagination. File metadata and downloads use GetFile/DownloadFile.

## Topics

CreateForumTopic(ctx, bot.CreateForumTopicParams) returns *models.ForumTopic
and error. Its MessageThreadID can be used in existing message sends,
media sends and chat actions. EditForumTopic accepts
bot.EditForumTopicParams. CloseForumTopic, ReopenForumTopic and
DeleteForumTopic accept an explicit positive thread ID and return error.
Deletion is not implicit; these operations do not mutate local data.

## Bot identity and commands

Client.GetMe(ctx) returns *models.BotFullInfo and error; the Telegram ID
must match the SDK's bot identity (not the persisted model's local ID).
Client.SetMyCommands, GetMyCommands and DeleteMyCommands take the native
corresponding bot params. The SDK's seven BotCommandScope types and
optional lowercase two-letter language code are supported.
GetMyCommands returns []models.BotCommand and error, including an empty
non-nil slice for no registered commands. SetMyCommands rejects nil Commands;
clear commands using an explicit empty slice or DeleteMyCommands. Commands use names without
leading slash, unique per list, with descriptions and a maximum of 100.

```go
err := client.SetMyCommands(ctx, bot.SetMyCommandsParams{
    Commands: []models.BotCommand{
        {Command: "help", Description: "Help"},
    },
    Scope:        &models.BotCommandScopeAllPrivateChats{},
    LanguageCode: "en",
})
```

## Explicit SDK gaps (pinned v1.31.1)

These operations are partly implemented, not claimed as full PHP parity.
The original PHP source is pinned to DefStudio v1.73.0 at
[80516848](https://github.com/defstudio/telegraph/tree/805168482dd754126d89eefb2ee4c397aaa3a63b).
See the [Telegram Bot API](https://core.telegram.org/bots/api) for
supported wire semantics.

- PromoteChatMemberParams uses non-pointer booleans with omitempty.
  Explicit false rights are omitted; the PHP demote method explicitly
  sends false for all privileges. Grant-only promotion requires explicit
  CanRestrictMembers=true; false is rejected because of the channel-specific
  Telegram default. Demotion/selective revocation cannot be promised
  through this SDK.
- EditChatInviteLinkParams omits zero/false/empty fields. Nonempty name,
  positive expiry/member limit and enabling join requests work, but
  explicit clearing/resetting or disabling join requests cannot be
  expressed reliably. An all-zero edit is rejected.
- EditForumTopicParams omits an empty icon_custom_emoji_id, while
  Telegram uses an explicit empty string to remove a custom icon.
  Rename and setting a nonempty icon work; icon removal is unresolved.
- GetChatMenuButtonParams.ChatID has no omitempty; the SDK serializes
  nil as a literal null form value. Chat-specific reads and default
  menu writes work. A documented default read omits chat_id; do not
  claim it through an unverified null encoding.
- Native ChatInviteLink lacks the subscription period/price fields
  present in the pinned PHP DTO. Do not create a duplicate model;
  the ordinary invitation operations use the SDK result.

Offline wire tests verify these SDK omissions. A mock HTTP success is
not evidence that Telegram implements missing parameters. No raw
fallback, dependency update, fabricated response or scope exception
has been introduced. The exact unresolved behavioral contract IDs are
api-edit-chat-invite-link, api-edit-forum-topic, api-get-chat-menu-button,
api-promote-chat-member, chat-options, member-permissions and topic-data.
Resolve these through native SDK improvements or an explicitly approved
scope decision before closing the full parity milestone.
