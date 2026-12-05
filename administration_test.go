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
