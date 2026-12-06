package telegraph

import (
	"context"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

func TestWebhookReviewMalformedTypedUpdates(t *testing.T) {
	const chat = `{"id":123,"type":"private"}`
	const user = `{"id":123,"first_name":"Example","is_bot":false}`
	const noFlag = `{"id":123,"first_name":"Example"}`
	const reaction = `"message_reaction":{"chat":` + chat + `,"message_id":42,"user":` + user + `,"date":1,`
	cases := []struct{ name, body string }{
		{"inline missing bot flag", `"inline_query":{"id":"fixture","from":` + noFlag + `,"query":"hello","offset":""}`},
		{"inline noncanonical bot flag", `"inline_query":{"id":"fixture","from":{"id":123,"first_name":"Example","IS_BOT":true},"query":"hello","offset":""}`},
		{"successful payment missing amount", `"message":{"message_id":42,"date":1,"chat":` + chat + `,"from":` + user + `,"successful_payment":{"currency":"XTR","invoice_payload":"fixture","telegram_payment_charge_id":"charge","provider_payment_charge_id":""}}`},
		{"edited missing bot flag", `"edited_message":{"message_id":42,"date":1,"chat":` + chat + `,"from":` + noFlag + `,"text":"edited"}`},
		{"precheckout missing amount", `"pre_checkout_query":{"id":"fixture","from":` + user + `,"currency":"XTR","invoice_payload":"fixture"}`},
		{"precheckout null amount", `"pre_checkout_query":{"id":"fixture","from":` + user + `,"currency":"XTR","invoice_payload":"fixture","total_amount":null}`},
		{"business missing identity", `"business_connection":{"user":` + user + `}`},
		{"business missing enabled", `"business_connection":{"id":"fixture","user":` + user + `,"user_chat_id":123,"date":1}`},
		{"unknown reaction", reaction + `"old_reaction":[],"new_reaction":[{"type":"future_reaction","content":"fixture"}]}`},
		{"missing emoji", reaction + `"old_reaction":[],"new_reaction":[{"type":"emoji"}]}`},
		{"missing custom emoji", reaction + `"old_reaction":[{"type":"custom_emoji"}],"new_reaction":[]}`},
		{"missing old reactions", reaction + `"new_reaction":[]}`},
		{"null new reactions", reaction + `"old_reaction":[],"new_reaction":null}`},
		{"invalid reaction count", `"message_reaction_count":{"chat":` + chat + `,"message_id":42,"date":1,"reactions":[{"type":{"type":"future_reaction"},"total_count":1}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var called int
			h := func(context.Context, UpdateContext) error { called++; return nil }
			w, store := webhookFixture(t, WebhookConfig{Policy: h})
			if err := w.RegisterUpdate("typed", func(*models.Update) bool { called++; return true }, h); err != nil {
				t.Fatal(err)
			}
			out := invokeWebhook(w, webhookRequest(t, w, `{"update_id":123,`+tc.body+`}`))
			if out.Code != 400 || called != 0 || store.chatReads.Load() != 0 || store.writes.Load() != 0 {
				t.Fatalf("malformed event status=%d calls=%d", out.Code, called)
			}
		})
	}
}

func TestWebhookReviewPollTimeoutBoundary(t *testing.T) {
	for _, timeout := range []time.Duration{time.Second, 1100 * time.Millisecond, 2*time.Second - 1} {
		_, err := NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{PollTimeout: timeout})
		requireInvalid(t, err)
	}
	c, err := NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{PollTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	c.CloseIdleConnections()
}

func TestWebhookReviewValidTypedUpdates(t *testing.T) {
	const user = `{"id":123,"first_name":"Example","is_bot":false}`
	const chat = `{"id":123,"type":"private"}`
	const reaction = `"message_reaction":{"chat":` + chat + `,"message_id":42,"user":` + user + `,"date":1,`
	cases := []struct {
		name, body string
		check      func(*models.Update) bool
	}{
		{"empty inline query", `"inline_query":{"id":"fixture","from":` + user + `,"query":"","offset":""}`, func(u *models.Update) bool {
			return u.InlineQuery != nil && u.InlineQuery.From != nil && !u.InlineQuery.From.IsBot && u.InlineQuery.Query == ""
		}},
		{"zero amount", `"pre_checkout_query":{"id":"fixture","from":` + user + `,"currency":"XTR","invoice_payload":"fixture","total_amount":0}`, func(u *models.Update) bool {
			return u.PreCheckoutQuery != nil && u.PreCheckoutQuery.TotalAmount == 0
		}},
		{"disabled business", `"business_connection":{"id":"fixture","user":` + user + `,"user_chat_id":123,"date":1,"is_enabled":false}`, func(u *models.Update) bool {
			return u.BusinessConnection != nil && !u.BusinessConnection.IsEnabled && u.BusinessConnection.UserChatID == 123 && u.EffectiveChat() == nil
		}},
		{"removed reaction", reaction + `"old_reaction":[{"type":"emoji","emoji":"👍"}],"new_reaction":[]}`, func(u *models.Update) bool {
			return u.MessageReaction != nil && len(u.MessageReaction.OldReaction) == 1 && len(u.MessageReaction.NewReaction) == 0
		}},
		{"paid and custom reaction", reaction + `"old_reaction":[{"type":"paid"}],"new_reaction":[{"type":"custom_emoji","custom_emoji_id":"123"}]}`, func(u *models.Update) bool {
			return u.MessageReaction != nil && u.MessageReaction.OldReaction[0].ReactionTypePaid != nil && u.MessageReaction.NewReaction[0].ReactionTypeCustomEmoji != nil
		}},
		{"zero reaction count", `"message_reaction_count":{"chat":` + chat + `,"message_id":42,"date":1,"reactions":[{"type":{"type":"emoji","emoji":"👍"},"total_count":0}]}`, func(u *models.Update) bool {
			return u.MessageReactionCount != nil && u.MessageReactionCount.Reactions[0].TotalCount == 0
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, store := webhookFixture(t, WebhookConfig{})
			var calls int
			if err := w.RegisterUpdate("typed", func(*models.Update) bool { return true }, func(_ context.Context, e UpdateContext) error {
				calls++
				if !tc.check(e.Update) {
					t.Error("valid update data lost")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			out := invokeWebhook(w, webhookRequest(t, w, `{"update_id":123,`+tc.body+`}`))
			if out.Code != 200 || calls != 1 || store.writes.Load() != 0 {
				t.Fatalf("valid event status=%d calls=%d", out.Code, calls)
			}
		})
	}
}

func TestWebhookReviewLegacyNoop(t *testing.T) {
	w, store := webhookFixture(t, WebhookConfig{})
	for _, body := range []string{
		`{"update_id":123,"edited_message":{}}`,
		`{"update_id":123,"future_update":{}}`,
	} {
		out := invokeWebhook(w, webhookRequest(t, w, body))
		if out.Code != 200 || store.writes.Load() != 0 || store.chatReads.Load() != 0 {
			t.Fatalf("legacy ignored event status=%d", out.Code)
		}
	}
}
