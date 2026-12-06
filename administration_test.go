package telegraph

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestAdministrationValidation(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, parityOK) })
	chat := c.Chat(parityChatID)
	for _, tc := range []struct {
		name   string
		invoke func() error
	}{
		{"scope mismatch", func() error { return chat.SetChatTitle(t.Context(), bot.SetChatTitleParams{ChatID: "123", Title: "x"}) }},
		{"owner mismatch", func() error { return c.ForChat(Chat{ChatID: parityChatID, TelegraphBotID: 2}).LeaveChat(t.Context()) }},
		{"missing title", func() error { return chat.SetChatTitle(t.Context(), bot.SetChatTitleParams{}) }},
		{"bad action", func() error { return chat.SendChatAction(t.Context(), bot.SendChatActionParams{Action: "invalid"}) }},
		{"photo reference", func() error { return chat.SetChatPhoto(t.Context(), bot.SetChatPhotoParams{Photo: fileRef("file-id")}) }},
		{"paid reaction", func() error {
			return chat.SetMessageReaction(t.Context(), bot.SetMessageReactionParams{MessageID: 42, Reaction: []models.ReactionType{{Type: models.ReactionTypeTypePaid}}})
		}},
		{"nil reaction variant", func() error {
			return chat.SetMessageReaction(t.Context(), bot.SetMessageReactionParams{MessageID: 42, Reaction: []models.ReactionType{{Type: models.ReactionTypeTypeEmoji}}})
		}},
		{"conflicting invite options", func() error {
			_, err := chat.CreateChatInviteLink(t.Context(), bot.CreateChatInviteLinkParams{MemberLimit: 1, CreatesJoinRequest: true})
			return err
		}},
		{"empty invite edit", func() error {
			_, err := chat.EditChatInviteLink(t.Context(), bot.EditChatInviteLinkParams{InviteLink: adminInvite})
			return err
		}},
		{"bad invite", func() error { _, err := chat.RevokeChatInviteLink(t.Context(), "not-a-link"); return err }},
		{"invalid member", func() error { return chat.BanChatMember(t.Context(), bot.BanChatMemberParams{UserID: 0}) }},
		{"nil permissions", func() error {
			return chat.RestrictChatMember(t.Context(), bot.RestrictChatMemberParams{UserID: adminUserID})
		}},
		{"unsupported demotion", func() error {
			return chat.PromoteChatMember(t.Context(), bot.PromoteChatMemberParams{UserID: adminUserID})
		}},
		{"invalid menu scope", func() error {
			return chat.SetChatMenuButton(t.Context(), bot.SetChatMenuButtonParams{MenuButton: models.MenuButtonCommands{}})
		}},
		{"invalid menu URL", func() error {
			return c.SetChatMenuButton(t.Context(), bot.SetChatMenuButtonParams{MenuButton: models.MenuButtonWebApp{Text: "Open", WebApp: models.WebAppInfo{URL: "http://example.com"}}})
		}},
		{"typed nil menu", func() error {
			var m *models.MenuButtonWebApp
			return c.SetChatMenuButton(t.Context(), bot.SetChatMenuButtonParams{MenuButton: m})
		}},
		{"invalid thread", func() error { return chat.DeleteForumTopic(t.Context(), 0) }},
		{"unsupported icon reset", func() error { return chat.EditForumTopic(t.Context(), bot.EditForumTopicParams{MessageThreadID: 7}) }},
		{"invalid profile limit", func() error {
			_, err := c.GetUserProfilePhotos(t.Context(), bot.GetUserProfilePhotosParams{UserID: adminUserID, Limit: 101})
			return err
		}},
		{"invalid command", func() error {
			return c.SetMyCommands(t.Context(), bot.SetMyCommandsParams{Commands: []models.BotCommand{{Command: "/start", Description: "Start"}}})
		}},
		{"duplicate command", func() error {
			return c.SetMyCommands(t.Context(), bot.SetMyCommandsParams{Commands: []models.BotCommand{{Command: "start", Description: "Start"}, {Command: "start", Description: "Again"}}})
		}},
		{"invalid language", func() error { return c.DeleteMyCommands(t.Context(), bot.DeleteMyCommandsParams{LanguageCode: "EN"}) }},
		{"nil scope", func() error {
			var s *models.BotCommandScopeChat
			return c.DeleteMyCommands(t.Context(), bot.DeleteMyCommandsParams{Scope: s})
		}},
		{"missing member scope", func() error {
			return c.DeleteMyCommands(t.Context(), bot.DeleteMyCommandsParams{Scope: &models.BotCommandScopeChatMember{ChatID: parityChatID}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) { requireInvalid(t, tc.invoke()) })
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := chat.LeaveChat(ctx)
	var de *DeliveryError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &de) || de.Unknown || calls.Load() != 0 {
		t.Fatal("validation or cancellation reached transport")
	}
}

func TestAdministrationMalformedResults(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		invoke         func(*Client) error
	}{
		{"false bool", `{"ok":true,"result":false}`, func(c *Client) error { return c.Chat(parityChatID).LeaveChat(t.Context()) }},
		{"wrong chat", `{"ok":true,"result":{"id":123,"type":"supergroup"}}`, func(c *Client) error { _, err := c.Chat(parityChatID).GetChat(t.Context()); return err }},
		{"wrong user", `{"ok":true,"result":{"status":"member","user":{"id":123}}}`, func(c *Client) error {
			_, err := c.Chat(parityChatID).GetChatMember(t.Context(), adminUserID)
			return err
		}},
		{"missing member variant", `{"ok":true,"result":{"status":"unknown"}}`, func(c *Client) error {
			_, err := c.Chat(parityChatID).GetChatMember(t.Context(), adminUserID)
			return err
		}},
		{"not administrator", `{"ok":true,"result":[{"status":"member","user":{"id":123}}]}`, func(c *Client) error {
			_, err := c.Chat(parityChatID).GetChatAdministrators(t.Context(), bot.GetChatAdministratorsParams{})
			return err
		}},
		{"negative count", `{"ok":true,"result":-1}`, func(c *Client) error { _, err := c.Chat(parityChatID).GetChatMemberCount(t.Context()); return err }},
		{"invalid invite", `{"ok":true,"result":"not-a-link"}`, func(c *Client) error { _, err := c.Chat(parityChatID).ExportChatInviteLink(t.Context()); return err }},
		{"wrong revoked link", strings.Replace(fixtureInvite, `"is_revoked":false`, `"is_revoked":true`, 1), func(c *Client) error {
			_, err := c.Chat(parityChatID).RevokeChatInviteLink(t.Context(), "https://t.me/+other")
			return err
		}},
		{"invalid menu", `{"ok":true,"result":{"type":"unknown"}}`, func(c *Client) error { _, err := c.Chat("123").GetChatMenuButton(t.Context()); return err }},
		{"wrong bot identity", `{"ok":true,"result":{"id":999,"is_bot":true,"first_name":"Example"}}`, func(c *Client) error { _, err := c.GetMe(t.Context()); return err }},
		{"invalid topic", `{"ok":true,"result":{"message_thread_id":0,"name":"Topic"}}`, func(c *Client) error {
			_, err := c.Chat(parityChatID).CreateForumTopic(t.Context(), bot.CreateForumTopicParams{Name: "Topic"})
			return err
		}},
		{"missing profile photos", `{"ok":true,"result":{"total_count":1,"photos":[[]]}}`, func(c *Client) error {
			_, err := c.GetUserProfilePhotos(t.Context(), bot.GetUserProfilePhotosParams{UserID: adminUserID})
			return err
		}},
		{"invalid commands", `{"ok":true,"result":[{"command":"/bad","description":"Bad"}]}`, func(c *Client) error { _, err := c.GetMyCommands(t.Context(), bot.GetMyCommandsParams{}); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, tc.response) })
			requireProtocol(t, tc.invoke(c))
		})
	}
}

func TestChatPhotoBudget(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, parityOK) })
	err := c.Chat(parityChatID).SetChatPhoto(t.Context(), bot.SetChatPhotoParams{Photo: &models.InputFileUpload{Filename: "photo.jpg", Data: &limitedAdminReader{remaining: (10 << 20) + 1}}})
	requireInvalid(t, err)
	if calls.Load() != 0 {
		t.Fatal("oversized photo reached transport")
	}
}

type limitedAdminReader struct{ remaining int }

func (r *limitedAdminReader) Read(p []byte) (int, error) {
	n := min(len(p), r.remaining)
	clear(p[:n])
	r.remaining -= n
	if n == 0 {
		return 0, errors.New("reader exhausted")
	}
	return n, nil
}

// Verify SDK zero-value omissions explicitly, without claiming their PHP
// equivalent behavior (demotion, icon reset, invite reset, default menu read).
func TestAdministrationSDKGaps(t *testing.T) {
	t.Run("promote omits false", func(t *testing.T) {
		c := parityWire(t, "promoteChatMember", map[string]string{"chat_id": parityChatID, "user_id": "9007199254740992", "can_manage_chat": "true", "can_restrict_members": "true"}, parityOK)
		if err := c.Chat(parityChatID).PromoteChatMember(t.Context(), bot.PromoteChatMemberParams{UserID: adminUserID, CanManageChat: true, CanRestrictMembers: true}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("topic omits icon reset", func(t *testing.T) {
		c := parityWire(t, "editForumTopic", map[string]string{"chat_id": parityChatID, "message_thread_id": "7", "name": "Renamed"}, parityOK)
		if err := c.Chat(parityChatID).EditForumTopic(t.Context(), bot.EditForumTopicParams{MessageThreadID: 7, Name: "Renamed", IconCustomEmojiID: ""}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("invite omits reset", func(t *testing.T) {
		c := parityWire(t, "editChatInviteLink", map[string]string{"chat_id": parityChatID, "invite_link": adminInvite, "name": "Guests"}, fixtureInvite)
		if _, err := c.Chat(parityChatID).EditChatInviteLink(t.Context(), bot.EditChatInviteLinkParams{InviteLink: adminInvite, Name: "Guests"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("default menu get SDK sends null", func(t *testing.T) {
		c := parityWire(t, "getChatMenuButton", map[string]string{"chat_id": "null"}, `{"ok":true,"result":{"type":"default"}}`)
		result, err := c.sdk.GetChatMenuButton(t.Context(), &bot.GetChatMenuButtonParams{})
		if err != nil || result.Type != models.MenuButtonTypeDefault {
			t.Fatal("unexpected SDK behavior")
		}
	})
}

func TestPromotionRejectsImplicitRestrictionRight(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		reply(t, w, 200, parityOK)
	})
	for _, p := range []bot.PromoteChatMemberParams{
		{UserID: adminUserID, CanDeleteMessages: true},
		{UserID: adminUserID, CanManageChat: true},
		{UserID: adminUserID, CanPostMessages: true},
		{UserID: adminUserID, IsAnonymous: true},
	} {
		requireInvalid(t, c.Chat(parityChatID).PromoteChatMember(t.Context(), p))
	}
	if calls.Load() != 0 {
		t.Fatal("unsafe promotion reached transport")
	}
}

func TestInviteResultScope(t *testing.T) {
	for _, op := range []string{"create", "edit", "revoke"} {
		for _, tc := range []struct {
			name, old, new string
			applicable     bool
		}{
			{"foreign creator", `"id":123`, `"id":999`, true},
			{"human creator", `"is_bot":true`, `"is_bot":false`, true},
			{"primary", `"is_primary":false`, `"is_primary":true`, op != "revoke"},
			{"join policy", `"creates_join_request":true`, `"creates_join_request":false`, op != "revoke"},
			{"wrong name", `"name":"Guests"`, `"name":"Other"`, op != "revoke"},
			{"wrong expiry", `"expire_date":1800000000`, `"expire_date":1800000001`, op != "revoke"},
			{"conflicting limit", `"creates_join_request":true`, `"creates_join_request":true,"member_limit":5`, true},
		} {
			if !tc.applicable {
				continue
			}
			t.Run(op+"/"+tc.name, func(t *testing.T) {
				response := strings.Replace(fixtureInvite, tc.old, tc.new, 1)
				if op == "revoke" {
					response = strings.Replace(response, `"is_revoked":false`, `"is_revoked":true`, 1)
				}
				c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, response) })
				chat := c.Chat(parityChatID)
				var result *models.ChatInviteLink
				var err error
				switch op {
				case "create":
					result, err = chat.CreateChatInviteLink(t.Context(), bot.CreateChatInviteLinkParams{Name: "Guests", ExpireDate: 1800000000, CreatesJoinRequest: true})
				case "edit":
					result, err = chat.EditChatInviteLink(t.Context(), bot.EditChatInviteLinkParams{InviteLink: adminInvite, Name: "Guests", ExpireDate: 1800000000, CreatesJoinRequest: true})
				case "revoke":
					result, err = chat.RevokeChatInviteLink(t.Context(), adminInvite)
				}
				requireProtocol(t, err)
				if result != nil {
					t.Fatal("unexpected invitation accepted")
				}
			})
		}
	}
}

func TestInviteMemberLimitResult(t *testing.T) {
	response := strings.Replace(fixtureInvite, `"creates_join_request":true`, `"creates_join_request":false,"member_limit":4`, 1)
	for _, edit := range []bool{false, true} {
		c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, response) })
		chat := c.Chat(parityChatID)
		var result *models.ChatInviteLink
		var err error
		if edit {
			result, err = chat.EditChatInviteLink(t.Context(), bot.EditChatInviteLinkParams{InviteLink: adminInvite, Name: "Guests", MemberLimit: 5})
		} else {
			result, err = chat.CreateChatInviteLink(t.Context(), bot.CreateChatInviteLinkParams{Name: "Guests", MemberLimit: 5})
		}
		requireProtocol(t, err)
		if result != nil {
			t.Fatal("incorrect member limit accepted")
		}
	}
}

func TestCommandsRequireExplicitEmptySlice(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, parityOK) })
	requireInvalid(t, c.SetMyCommands(t.Context(), bot.SetMyCommandsParams{}))
	if calls.Load() != 0 {
		t.Fatal("nil commands reached transport")
	}
}

const adminUserID int64 = 9007199254740992
const adminInvite = "https://t.me/+example"
const fixtureInvite = `{"ok":true,"result":{"invite_link":"https://t.me/+example","creator":{"id":123,"is_bot":true,"first_name":"Example"},"creates_join_request":true,"is_primary":false,"is_revoked":false,"name":"Guests","expire_date":1800000000}}`

func registerAdministrationParity(t *testing.T) {
	t.Run("api-send-chat-action", func(t *testing.T) {
		c := parityWire(t, "sendChatAction", map[string]string{"chat_id": "-9007199254740993", "action": "typing", "message_thread_id": "7", "business_connection_id": "business-fixture"}, parityOK)
		if err := c.Chat(parityChatID).SendChatAction(t.Context(), bot.SendChatActionParams{Action: models.ChatActionTyping, MessageThreadID: 7, BusinessConnectionID: "business-fixture"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-set-chat-title", func(t *testing.T) {
		c := parityWire(t, "setChatTitle", map[string]string{"chat_id": "-9007199254740993", "title": "New title"}, parityOK)
		if err := c.Chat(parityChatID).SetChatTitle(t.Context(), bot.SetChatTitleParams{Title: "New title"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-set-chat-description", func(t *testing.T) {
		c := parityWire(t, "setChatDescription", map[string]string{"chat_id": "-9007199254740993", "description": ""}, parityOK)
		if err := c.Chat(parityChatID).SetChatDescription(t.Context(), bot.SetChatDescriptionParams{Description: ""}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-delete-chat-photo", func(t *testing.T) {
		c := parityWire(t, "deleteChatPhoto", map[string]string{"chat_id": "-9007199254740993"}, parityOK)
		if err := c.Chat(parityChatID).DeleteChatPhoto(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-leave-chat", func(t *testing.T) {
		c := parityWire(t, "leaveChat", map[string]string{"chat_id": "-9007199254740993"}, parityOK)
		if err := c.Chat(parityChatID).LeaveChat(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-approve-chat-join-request", func(t *testing.T) {
		c := parityWire(t, "approveChatJoinRequest", map[string]string{"chat_id": "-9007199254740993", "user_id": "9007199254740992"}, parityOK)
		if err := c.Chat(parityChatID).ApproveChatJoinRequest(t.Context(), 9007199254740992); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-decline-chat-join-request", func(t *testing.T) {
		c := parityWire(t, "declineChatJoinRequest", map[string]string{"chat_id": "-9007199254740993", "user_id": "9007199254740992"}, parityOK)
		if err := c.Chat(parityChatID).DeclineChatJoinRequest(t.Context(), 9007199254740992); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-ban-chat-member", func(t *testing.T) {
		c := parityWire(t, "banChatMember", map[string]string{"chat_id": "-9007199254740993", "user_id": "9007199254740992", "until_date": "1800000000", "revoke_messages": "true"}, parityOK)
		if err := c.Chat(parityChatID).BanChatMember(t.Context(), bot.BanChatMemberParams{UserID: 9007199254740992, UntilDate: 1800000000, RevokeMessages: true}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-unban-chat-member", func(t *testing.T) {
		c := parityWire(t, "unbanChatMember", map[string]string{"chat_id": "-9007199254740993", "user_id": "9007199254740992", "only_if_banned": "true"}, parityOK)
		if err := c.Chat(parityChatID).UnbanChatMember(t.Context(), bot.UnbanChatMemberParams{UserID: 9007199254740992, OnlyIfBanned: true}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-set-chat-permissions", func(t *testing.T) {
		c := parityWire(t, "setChatPermissions", map[string]string{"chat_id": "-9007199254740993", "permissions": `{"can_send_messages":true,"can_send_audios":false,"can_send_documents":false,"can_send_photos":false,"can_send_videos":false,"can_send_video_notes":false,"can_send_voice_notes":false,"can_send_polls":true}`, "use_independent_chat_permissions": "true"}, parityOK)
		if err := c.Chat(parityChatID).SetChatPermissions(t.Context(), bot.SetChatPermissionsParams{Permissions: models.ChatPermissions{CanSendMessages: true, CanSendPolls: true}, UseIndependentChatPermissions: true}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-restrict-chat-member", func(t *testing.T) {
		c := parityWire(t, "restrictChatMember", map[string]string{"chat_id": "-9007199254740993", "user_id": "9007199254740992", "until_date": "1800000000", "permissions": `{"can_send_messages":false,"can_send_audios":false,"can_send_documents":false,"can_send_photos":true,"can_send_videos":false,"can_send_video_notes":false,"can_send_voice_notes":false}`, "use_independent_chat_permissions": "true"}, parityOK)
		if err := c.Chat(parityChatID).RestrictChatMember(t.Context(), bot.RestrictChatMemberParams{UserID: 9007199254740992, UntilDate: 1800000000, Permissions: &models.ChatPermissions{CanSendPhotos: true}, UseIndependentChatPermissions: true}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-close-forum-topic", func(t *testing.T) {
		c := parityWire(t, "closeForumTopic", map[string]string{"chat_id": "-9007199254740993", "message_thread_id": "7"}, parityOK)
		if err := c.Chat(parityChatID).CloseForumTopic(t.Context(), 7); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-reopen-forum-topic", func(t *testing.T) {
		c := parityWire(t, "reopenForumTopic", map[string]string{"chat_id": "-9007199254740993", "message_thread_id": "7"}, parityOK)
		if err := c.Chat(parityChatID).ReopenForumTopic(t.Context(), 7); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-delete-forum-topic", func(t *testing.T) {
		c := parityWire(t, "deleteForumTopic", map[string]string{"chat_id": "-9007199254740993", "message_thread_id": "7"}, parityOK)
		if err := c.Chat(parityChatID).DeleteForumTopic(t.Context(), 7); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("api-set-chat-photo", paritySetChatPhoto)
	t.Run("api-set-message-reaction", parityReaction)
	t.Run("api-export-chat-invite-link", parityExportInvite)
	t.Run("api-create-chat-invite-link", parityCreateInvite)
	t.Run("api-revoke-chat-invite-link", parityRevokeInvite)
	t.Run("api-get-chat", parityGetChat)
	t.Run("api-set-chat-menu-button", paritySetMenu)
	t.Run("api-get-chat-member-count", parityMemberCount)
	t.Run("api-get-chat-member", parityGetMember)
	t.Run("api-get-chat-administrators", parityAdministrators)
	t.Run("api-get-user-profile-photos", parityUserPhotos)
	t.Run("api-create-forum-topic", parityCreateTopic)
	t.Run("api-get-me", parityGetMe)
	t.Run("api-set-my-commands", paritySetCommands)
	t.Run("api-get-my-commands", parityGetCommands)
	t.Run("api-delete-my-commands", parityDeleteCommands)
	t.Run("command-data", parityCommandData)
}

func paritySetChatPhoto(t *testing.T) {
	r := &mediaOwnedReader{Reader: strings.NewReader("photo bytes")}
	c := parityMultipart(t, "setChatPhoto", map[string]string{"chat_id": parityChatID}, map[string]expectedUpload{"photo": {"photo.jpg", "photo bytes"}}, parityOK)
	p := bot.SetChatPhotoParams{Photo: &models.InputFileUpload{Filename: "photo.jpg", Data: r}}
	if err := c.Chat(parityChatID).SetChatPhoto(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if r.closed || p.ChatID != nil {
		t.Fatal("photo ownership changed")
	}
}

func parityReaction(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		reaction   []models.ReactionType
	}{
		{"emoji", `[{"type":"emoji","emoji":"👍"}]`, []models.ReactionType{{Type: models.ReactionTypeTypeEmoji, ReactionTypeEmoji: &models.ReactionTypeEmoji{Emoji: "👍"}}}},
		{"custom", `[{"type":"custom_emoji","custom_emoji_id":"1234567890123456789"}]`, []models.ReactionType{{Type: models.ReactionTypeTypeCustomEmoji, ReactionTypeCustomEmoji: &models.ReactionTypeCustomEmoji{CustomEmojiID: "1234567890123456789"}}}},
		{"clear", "[]", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			big := false
			c := parityWire(t, "setMessageReaction", map[string]string{"chat_id": parityChatID, "message_id": "42", "reaction": tc.wire, "is_big": "false"}, parityOK)
			p := bot.SetMessageReactionParams{MessageID: 42, Reaction: tc.reaction, IsBig: &big}
			if err := c.Chat(parityChatID).SetMessageReaction(t.Context(), p); err != nil {
				t.Fatal(err)
			}
			for _, r := range tc.reaction {
				if r.ReactionTypeEmoji != nil && r.ReactionTypeEmoji.Type != "" {
					t.Fatal("emoji variant mutated")
				}
				if r.ReactionTypeCustomEmoji != nil && r.ReactionTypeCustomEmoji.Type != "" {
					t.Fatal("custom emoji variant mutated")
				}
			}
		})
	}
}

func parityExportInvite(t *testing.T) {
	c := parityWire(t, "exportChatInviteLink", map[string]string{"chat_id": parityChatID}, `{"ok":true,"result":"https://t.me/+example"}`)
	result, err := c.Chat(parityChatID).ExportChatInviteLink(t.Context())
	if err != nil || result != adminInvite {
		t.Fatal("wrong invite link")
	}
}

func parityCreateInvite(t *testing.T) {
	t.Run("join request", func(t *testing.T) {
		c := parityWire(t, "createChatInviteLink", map[string]string{"chat_id": parityChatID, "name": "Guests", "expire_date": "1800000000", "creates_join_request": "true"}, fixtureInvite)
		p := bot.CreateChatInviteLinkParams{Name: "Guests", ExpireDate: 1800000000, CreatesJoinRequest: true}
		result, err := c.Chat(parityChatID).CreateChatInviteLink(t.Context(), p)
		if err != nil || result == nil || result.InviteLink != adminInvite || !result.CreatesJoinRequest || result.Name != "Guests" || result.ExpireDate != 1800000000 || result.Creator.ID != 123 || p.ChatID != nil {
			t.Fatal("invite options not preserved")
		}
	})
	t.Run("member limit", func(t *testing.T) {
		response := strings.Replace(fixtureInvite, `"creates_join_request":true`, `"creates_join_request":false,"member_limit":5`, 1)
		response = strings.Replace(response, `,"expire_date":1800000000`, "", 1)
		c := parityWire(t, "createChatInviteLink", map[string]string{"chat_id": parityChatID, "name": "Guests", "member_limit": "5"}, response)
		result, err := c.Chat(parityChatID).CreateChatInviteLink(t.Context(), bot.CreateChatInviteLinkParams{Name: "Guests", MemberLimit: 5})
		if err != nil || result == nil || result.MemberLimit != 5 || result.CreatesJoinRequest {
			t.Fatal("wrong member limit")
		}
	})
}

func TestEditInviteWire(t *testing.T) {
	c := parityWire(t, "editChatInviteLink", map[string]string{"chat_id": parityChatID, "invite_link": adminInvite, "name": "Guests", "expire_date": "1800000000", "creates_join_request": "true"}, fixtureInvite)
	result, err := c.Chat(parityChatID).EditChatInviteLink(t.Context(), bot.EditChatInviteLinkParams{InviteLink: adminInvite, Name: "Guests", ExpireDate: 1800000000, CreatesJoinRequest: true})
	if err != nil || result == nil || result.InviteLink != adminInvite || result.Name != "Guests" {
		t.Fatal("wrong edited invite")
	}
}

func parityRevokeInvite(t *testing.T) {
	response := strings.Replace(fixtureInvite, `"is_revoked":false`, `"is_revoked":true`, 1)
	c := parityWire(t, "revokeChatInviteLink", map[string]string{"chat_id": parityChatID, "invite_link": adminInvite}, response)
	result, err := c.Chat(parityChatID).RevokeChatInviteLink(t.Context(), adminInvite)
	if err != nil || result == nil || !result.IsRevoked || result.InviteLink != adminInvite {
		t.Fatal("wrong revoked invite")
	}
}

func parityGetChat(t *testing.T) {
	c := parityWire(t, "getChat", map[string]string{"chat_id": parityChatID}, `{"ok":true,"result":{"id":-9007199254740993,"type":"supergroup","title":"Forum","is_forum":true,"description":"Example","invite_link":"https://t.me/+example","max_reaction_count":1}}`)
	result, err := c.Chat(parityChatID).GetChat(t.Context())
	if err != nil || result == nil || result.ID != -9007199254740993 || result.Type != models.ChatTypeSupergroup || result.Title != "Forum" || !result.IsForum || result.Description != "Example" || result.InviteLink != adminInvite {
		t.Fatal("chat details not preserved")
	}
}

func paritySetMenu(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		button     models.InputMenuButton
	}{
		{"commands", `{"type":"commands"}`, &models.MenuButtonCommands{}},
		{"default", `{"type":"default"}`, models.MenuButtonDefault{}},
		{"webapp", `{"type":"web_app","text":"Open","web_app":{"url":"https://example.com/app"}}`, &models.MenuButtonWebApp{Text: "Open", WebApp: models.WebAppInfo{URL: "https://example.com/app"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := parityWire(t, "setChatMenuButton", map[string]string{"chat_id": "123456789", "menu_button": tc.wire}, parityOK)
			p := bot.SetChatMenuButtonParams{MenuButton: tc.button}
			if err := c.Chat("123456789").SetChatMenuButton(t.Context(), p); err != nil {
				t.Fatal(err)
			}
			if p.ChatID != nil {
				t.Fatal("caller scope mutated")
			}
			if v, ok := tc.button.(*models.MenuButtonCommands); ok && v.Type != "" {
				t.Fatal("menu input mutated")
			}
			if v, ok := tc.button.(*models.MenuButtonWebApp); ok && v.Type != "" {
				t.Fatal("menu input mutated")
			}
		})
	}
	t.Run("bot default", func(t *testing.T) {
		c := parityWire(t, "setChatMenuButton", map[string]string{"menu_button": `{"type":"commands"}`}, parityOK)
		if err := c.SetChatMenuButton(t.Context(), bot.SetChatMenuButtonParams{MenuButton: models.MenuButtonCommands{}}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestGetChatMenuWire(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		kind       models.MenuButtonType
	}{
		{"commands", `{"type":"commands"}`, models.MenuButtonTypeCommands},
		{"default", `{"type":"default"}`, models.MenuButtonTypeDefault},
		{"webapp", `{"type":"web_app","text":"Open","web_app":{"url":"https://example.com/app"}}`, models.MenuButtonTypeWebApp},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := parityWire(t, "getChatMenuButton", map[string]string{"chat_id": "123456789"}, `{"ok":true,"result":`+tc.wire+"}")
			result, err := c.Chat("123456789").GetChatMenuButton(t.Context())
			if err != nil || result.Type != tc.kind {
				t.Fatal("wrong menu variant")
			}
			if tc.kind == models.MenuButtonTypeWebApp && (result.WebApp == nil || result.WebApp.Text != "Open" || result.WebApp.WebApp.URL != "https://example.com/app") {
				t.Fatal("webapp details missing")
			}
		})
	}
}

func parityMemberCount(t *testing.T) {
	c := parityWire(t, "getChatMemberCount", map[string]string{"chat_id": parityChatID}, `{"ok":true,"result":42}`)
	n, err := c.Chat(parityChatID).GetChatMemberCount(t.Context())
	if err != nil || n != 42 {
		t.Fatal("wrong member count")
	}
}

func parityGetMember(t *testing.T) {
	for _, tc := range []struct {
		status, extra string
		kind          models.ChatMemberType
	}{
		{"creator", `,"is_anonymous":true`, models.ChatMemberTypeOwner},
		{"administrator", `,"can_manage_chat":true,"can_delete_messages":true`, models.ChatMemberTypeAdministrator},
		{"member", "", models.ChatMemberTypeMember},
		{"restricted", `,"is_member":true,"can_send_messages":false,"until_date":1800000000`, models.ChatMemberTypeRestricted},
		{"left", "", models.ChatMemberTypeLeft},
		{"kicked", `,"until_date":1800000000`, models.ChatMemberTypeBanned},
	} {
		t.Run(tc.status, func(t *testing.T) {
			response := `{"ok":true,"result":{"status":"` + tc.status + `","user":{"id":9007199254740992,"is_bot":false,"first_name":"Example"}` + tc.extra + "}}"
			c := parityWire(t, "getChatMember", map[string]string{"chat_id": parityChatID, "user_id": "9007199254740992"}, response)
			result, err := c.Chat(parityChatID).GetChatMember(t.Context(), adminUserID)
			if err != nil || result == nil || result.Type != tc.kind {
				t.Fatal("wrong member status")
			}
			user := memberUser(result)
			if user == nil || user.ID != adminUserID || user.FirstName != "Example" {
				t.Fatal("wrong member identity")
			}
			if result.Administrator != nil && !result.Administrator.CanDeleteMessages {
				t.Fatal("lost rights")
			}
			if result.Restricted != nil && (!result.Restricted.IsMember || result.Restricted.CanSendMessages || result.Restricted.UntilDate != 1800000000) {
				t.Fatal("lost restrictions")
			}
		})
	}
}

func parityAdministrators(t *testing.T) {
	includeBots := false
	c := parityWire(t, "getChatAdministrators", map[string]string{"chat_id": parityChatID, "return_bots": "false"}, `{"ok":true,"result":[{"status":"creator","user":{"id":9007199254740992,"first_name":"Owner"}},{"status":"administrator","user":{"id":9007199254740993,"first_name":"Admin"},"can_manage_chat":true,"can_manage_topics":true}]}`)
	result, err := c.Chat(parityChatID).GetChatAdministrators(t.Context(), bot.GetChatAdministratorsParams{ReturnBots: &includeBots})
	if err != nil || len(result) != 2 || result[0].Owner == nil || result[0].Owner.User == nil || result[0].Owner.User.ID != adminUserID || result[1].Administrator == nil || !result[1].Administrator.CanManageTopics {
		t.Fatal("wrong administrator results")
	}
}

func TestPromotionWire(t *testing.T) {
	c := parityWire(t, "promoteChatMember", map[string]string{"chat_id": parityChatID, "user_id": "9007199254740992", "can_manage_chat": "true", "can_delete_messages": "true", "can_manage_topics": "true", "can_restrict_members": "true"}, parityOK)
	p := bot.PromoteChatMemberParams{UserID: adminUserID, CanManageChat: true, CanDeleteMessages: true, CanManageTopics: true, CanRestrictMembers: true}
	if err := c.Chat(parityChatID).PromoteChatMember(t.Context(), p); err != nil {
		t.Fatal(err)
	}
}

func parityUserPhotos(t *testing.T) {
	c := parityWire(t, "getUserProfilePhotos", map[string]string{"user_id": "9007199254740992", "offset": "1", "limit": "2"}, `{"ok":true,"result":{"total_count":3,"photos":[[{"file_id":"photo-id","file_unique_id":"unique-id","width":32,"height":24}]]}}`)
	result, err := c.GetUserProfilePhotos(t.Context(), bot.GetUserProfilePhotosParams{UserID: adminUserID, Offset: 1, Limit: 2})
	if err != nil || result == nil || result.TotalCount != 3 || len(result.Photos) != 1 || len(result.Photos[0]) != 1 || result.Photos[0][0].FileID != "photo-id" {
		t.Fatal("wrong profile photos")
	}
}

func parityCreateTopic(t *testing.T) {
	c := parityWire(t, "createForumTopic", map[string]string{"chat_id": parityChatID, "name": "Topic", "icon_color": "7322096", "icon_custom_emoji_id": "1234567890123456789"}, `{"ok":true,"result":{"message_thread_id":7,"name":"Topic","icon_color":7322096,"icon_custom_emoji_id":"1234567890123456789"}}`)
	result, err := c.Chat(parityChatID).CreateForumTopic(t.Context(), bot.CreateForumTopicParams{Name: "Topic", IconColor: 7322096, IconCustomEmojiID: "1234567890123456789"})
	if err != nil || result == nil || result.MessageThreadID != 7 || result.Name != "Topic" || result.IconCustomEmojiID != "1234567890123456789" {
		t.Fatal("wrong forum topic")
	}
}

func TestEditTopicWire(t *testing.T) {
	c := parityWire(t, "editForumTopic", map[string]string{"chat_id": parityChatID, "message_thread_id": "7", "name": "Renamed", "icon_custom_emoji_id": "1234567890123456789"}, parityOK)
	if err := c.Chat(parityChatID).EditForumTopic(t.Context(), bot.EditForumTopicParams{MessageThreadID: 7, Name: "Renamed", IconCustomEmojiID: "1234567890123456789"}); err != nil {
		t.Fatal(err)
	}
}
func parityGetMe(t *testing.T) {
	c := parityWire(t, "getMe", map[string]string{}, `{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"Example","username":"example_bot","supports_inline_queries":true,"can_join_groups":true}}`)
	result, err := c.GetMe(t.Context())
	if err != nil || result == nil || result.ID != 123 || !result.IsBot || result.Username != "example_bot" || !result.SupportsInlineQueries || !result.CanJoinGroups {
		t.Fatal("wrong bot identity")
	}
}

func paritySetCommands(t *testing.T) {
	c := parityWire(t, "setMyCommands", map[string]string{"commands": `[{"command":"start","description":"Start"},{"command":"help","description":"Help"}]`, "scope": `{"type":"chat_member","chat_id":-9007199254740993,"user_id":9007199254740992}`, "language_code": "en"}, parityOK)
	p := bot.SetMyCommandsParams{Commands: []models.BotCommand{{Command: "start", Description: "Start"}, {Command: "help", Description: "Help"}}, Scope: &models.BotCommandScopeChatMember{ChatID: int64(-9007199254740993), UserID: adminUserID}, LanguageCode: "en"}
	if err := c.SetMyCommands(t.Context(), p); err != nil {
		t.Fatal(err)
	}
}

func parityGetCommands(t *testing.T) {
	c := parityWire(t, "getMyCommands", map[string]string{"scope": `{"type":"all_private_chats"}`, "language_code": "en"}, `{"ok":true,"result":[{"command":"help","description":"Help"}]}`)
	result, err := c.GetMyCommands(t.Context(), bot.GetMyCommandsParams{Scope: &models.BotCommandScopeAllPrivateChats{}, LanguageCode: "en"})
	if err != nil || len(result) != 1 || result[0].Command != "help" || result[0].Description != "Help" {
		t.Fatal("wrong commands")
	}
}

func parityDeleteCommands(t *testing.T) {
	c := parityWire(t, "deleteMyCommands", map[string]string{"scope": `{"type":"chat","chat_id":"-9007199254740993"}`, "language_code": "en"}, parityOK)
	if err := c.DeleteMyCommands(t.Context(), bot.DeleteMyCommandsParams{Scope: &models.BotCommandScopeChat{ChatID: parityChatID}, LanguageCode: "en"}); err != nil {
		t.Fatal(err)
	}
}

func parityCommandData(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		scope      models.BotCommandScope
	}{
		{"default", `{"type":"default"}`, &models.BotCommandScopeDefault{}},
		{"private", `{"type":"all_private_chats"}`, &models.BotCommandScopeAllPrivateChats{}},
		{"groups", `{"type":"all_group_chats"}`, &models.BotCommandScopeAllGroupChats{}},
		{"admins", `{"type":"all_chat_administrators"}`, &models.BotCommandScopeAllChatAdministrators{}},
		{"chat", `{"type":"chat","chat_id":-9007199254740993}`, &models.BotCommandScopeChat{ChatID: int64(-9007199254740993)}},
		{"chat admins", `{"type":"chat_administrators","chat_id":"-9007199254740993"}`, &models.BotCommandScopeChatAdministrators{ChatID: parityChatID}},
		{"chat member", `{"type":"chat_member","chat_id":-9007199254740993,"user_id":9007199254740992}`, &models.BotCommandScopeChatMember{ChatID: int64(-9007199254740993), UserID: adminUserID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := parityWire(t, "getMyCommands", map[string]string{"scope": tc.wire}, `{"ok":true,"result":[]}`)
			result, err := c.GetMyCommands(t.Context(), bot.GetMyCommandsParams{Scope: tc.scope})
			if err != nil || result == nil || len(result) != 0 {
				t.Fatal("empty command list not preserved")
			}
		})
	}
	t.Run("empty replacement", func(t *testing.T) {
		c := parityWire(t, "setMyCommands", map[string]string{"commands": "[]"}, parityOK)
		if err := c.SetMyCommands(t.Context(), bot.SetMyCommandsParams{Commands: []models.BotCommand{}}); err != nil {
			t.Fatal(err)
		}
	})
}
