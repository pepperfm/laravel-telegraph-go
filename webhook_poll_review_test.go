package telegraph

import (
	"context"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestWebhookPollReviewMalformed(t *testing.T) {
	const user = `{"id":123,"first_name":"Example","is_bot":false}`
	const poll = `"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false`
	const chat = `{"id":123,"type":"private"}`
	cases := []struct{ name, body string }{
		{"id only", `"poll":{"id":"fixture"}`},
		{"missing option contents", `"poll":{"id":"fixture","question":"Question","options":[{}],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"negative count", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":-1}],"total_voter_count":-1,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"missing anonymous flag", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"total_voter_count":0,"is_closed":false,"type":"regular","allows_multiple_answers":false}`},
		{"missing option count", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A"}],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"missing total count", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"invalid kind", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"future","allows_multiple_answers":false}`},
		{"empty options", `"poll":{"id":"fixture","question":"Question","options":[],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"answer missing ids", `"poll_answer":{"poll_id":"fixture","user":` + user + `}`},
		{"answer null ids", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":null}`},
		{"answer negative id", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":[-1]}`},
		{"answer null element", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":[null]}`},
		{"embedded poll", `"message":{"message_id":42,"date":1,"chat":` + chat + `,"poll":{"id":"fixture"}}`},
		{"embedded edited poll", `"edited_message":{"message_id":42,"date":1,"chat":` + chat + `,"poll":{` + poll + `,"allows_multiple_answers":null}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			h := func(context.Context, UpdateContext) error { calls++; return nil }
			w, store := webhookFixture(t, WebhookConfig{Policy: h})
			if err := w.RegisterUpdate("poll", func(*models.Update) bool { calls++; return true }, h); err != nil {
				t.Fatal(err)
			}
			out := invokeWebhook(w, webhookRequest(t, w, `{"update_id":123,`+tc.body+`}`))
			if out.Code != 400 || calls != 0 || store.chatReads.Load() != 0 || store.writes.Load() != 0 {
				t.Fatalf("invalid poll status=%d calls=%d", out.Code, calls)
			}
		})
	}
}

func TestWebhookPollReviewValid(t *testing.T) {
	const user = `{"id":123,"first_name":"Example","is_bot":false}`
	const chat = `{"id":123,"type":"private"}`
	const poll = `{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"total_voter_count":0,"is_closed":false,"is_anonymous":false,"type":"regular","allows_multiple_answers":false}`
	cases := []struct {
		name, body string
		check      func(*models.Update) bool
	}{
		{"zero counters and false flags", `"poll":` + poll, func(u *models.Update) bool {
			p := u.Poll
			return p != nil && p.TotalVoterCount == 0 && p.Options[0].VoterCount == 0 && !p.IsClosed && !p.IsAnonymous && !p.AllowsMultipleAnswers
		}},
		{"retracted vote", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":[]}`, func(u *models.Update) bool {
			return u.PollAnswer != nil && u.PollAnswer.OptionIDs != nil && len(u.PollAnswer.OptionIDs) == 0
		}},
		{"zero option ID", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":[0]}`, func(u *models.Update) bool {
			return u.PollAnswer != nil && len(u.PollAnswer.OptionIDs) == 1 && u.PollAnswer.OptionIDs[0] == 0
		}},
		{"persistent option ID", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_persistent_ids":["option-a"]}`, func(u *models.Update) bool {
			return u.PollAnswer != nil && len(u.PollAnswer.OptionPersistentIDs) == 1 && u.PollAnswer.OptionPersistentIDs[0] == "option-a"
		}},
		{"persistent retraction", `"poll_answer":{"poll_id":"fixture","voter_chat":` + chat + `,"option_persistent_ids":[]}`, func(u *models.Update) bool {
			return u.PollAnswer != nil && u.PollAnswer.VoterChat != nil && u.PollAnswer.OptionPersistentIDs != nil && len(u.PollAnswer.OptionPersistentIDs) == 0
		}},
		{"embedded poll", `"message":{"message_id":42,"date":1,"chat":` + chat + `,"poll":` + poll + `}`, func(u *models.Update) bool {
			return u.Message != nil && u.Message.Poll != nil && u.Message.Poll.Question == "Question"
		}},
		{"embedded edited poll", `"edited_message":{"message_id":42,"date":1,"chat":` + chat + `,"poll":` + poll + `}`, func(u *models.Update) bool {
			return u.EditedMessage != nil && u.EditedMessage.Poll != nil && u.EditedMessage.Poll.Question == "Question"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, store := webhookFixture(t, WebhookConfig{})
			var calls int
			if err := w.RegisterUpdate("poll", func(*models.Update) bool { return true }, func(_ context.Context, e UpdateContext) error {
				calls++
				if !tc.check(e.Update) {
					t.Error("valid poll payload lost")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			out := invokeWebhook(w, webhookRequest(t, w, `{"update_id":123,`+tc.body+`}`))
			if out.Code != 200 || calls != 1 || store.writes.Load() != 0 {
				t.Fatalf("valid poll status=%d calls=%d", out.Code, calls)
			}
		})
	}
}
