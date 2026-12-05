package telegraph

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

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
