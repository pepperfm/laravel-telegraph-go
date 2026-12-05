package telegraph

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestPollResultContent(t *testing.T) {
	for _, tc := range []struct{ name, old, new string }{
		{"question", `"question":"Choose"`, `"question":"Other question"`},
		{"option", `"text":"A"`, `"text":"Other option"`},
		{"quiz explanation", `"explanation":"A is correct"`, `"explanation":"Incorrect explanation"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := fixturePoll
			p := bot.SendPollParams{Question: "Choose", Options: pollOptions()}
			if tc.name == "quiz explanation" {
				anonymous := false
				p.Type = "quiz"
				p.IsAnonymous = &anonymous
				p.CorrectOptionIDs = []int{0}
				p.Explanation = "A is correct"
				p.CloseDate = 1800000000
				response = fixtureQuiz
			}
			response = strings.Replace(response, tc.old, tc.new, 1)
			c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, response) })
			result, err := c.Chat(parityChatID).SendPoll(t.Context(), p)
			requireProtocol(t, err)
			if result != nil {
				t.Fatal("mismatched poll result accepted")
			}
		})
	}
	t.Run("formatted poll", func(t *testing.T) {
		c := parityWire(t, "sendPoll", map[string]string{"chat_id": parityChatID, "question": "Choose &amp; vote", "question_parse_mode": "HTML", "options": `[{"text":"A &amp; B","text_parse_mode":"HTML"},{"text":"B"}]`}, strings.Replace(strings.Replace(fixturePoll, `"question":"Choose"`, `"question":"Choose & vote"`, 1), `"text":"A"`, `"text":"A & B"`, 1))
		result, err := c.Chat(parityChatID).SendPoll(t.Context(), bot.SendPollParams{Question: "Choose &amp; vote", QuestionParseMode: models.ParseModeHTML, Options: []models.InputPollOption{{Text: "A &amp; B", TextParseMode: models.ParseModeHTML}, {Text: "B"}}})
		requireMessage(t, result, err)
	})
}

func TestPollAddingOptionsScope(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, fixturePoll) })
	anonymous := true
	for _, value := range []*bool{nil, &anonymous} {
		result, err := c.Chat(parityChatID).SendPoll(t.Context(), bot.SendPollParams{Question: "Choose", Options: pollOptions(), IsAnonymous: value, AllowAddingOptions: true})
		requireInvalid(t, err)
		if result != nil {
			t.Fatal("anonymous poll accepted")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid poll reached transport")
	}
	t.Run("nonanonymous", func(t *testing.T) {
		anonymous := false
		c := parityWire(t, "sendPoll", map[string]string{"chat_id": parityChatID, "question": "Choose", "options": `[{"text":"A"},{"text":"B"}]`, "is_anonymous": "false", "allow_adding_options": "true"}, strings.Replace(fixturePoll, `"is_anonymous":true`, `"is_anonymous":false`, 1))
		result, err := c.Chat(parityChatID).SendPoll(t.Context(), bot.SendPollParams{Question: "Choose", Options: pollOptions(), IsAnonymous: &anonymous, AllowAddingOptions: true})
		requireMessage(t, result, err)
	})
}

func inlineInvoiceContent() models.InputInvoiceMessageContent {
	return models.InputInvoiceMessageContent{Title: "Order", Description: "Example order", Payload: "order-1", Currency: "XTR", Prices: []models.LabeledPrice{{Label: "Item", Amount: 10}}}
}

func TestInlineInvoiceKeyboard(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, parityOK) })
	content := inlineInvoiceContent()
	for _, tc := range []struct {
		name   string
		markup models.ReplyMarkup
	}{
		{"misplaced", models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "URL", URL: "https://example.com"}, {Text: "Pay", Pay: true}}}}},
		{"duplicate", models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Pay", Pay: true}, {Text: "Pay", Pay: true}}}}},
		{"conflicting", models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Pay", Pay: true, URL: "https://example.com"}}}}},
		{"game", models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Play", CallbackGame: &models.CallbackGame{}}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, v := range []models.InputMessageContent{content, &content} {
				for _, r := range []models.InlineQueryResult{
					&models.InlineQueryResultArticle{ID: "a", Title: "Order", InputMessageContent: v, ReplyMarkup: tc.markup},
					&models.InlineQueryResultCachedPhoto{ID: "a", PhotoFileID: "file-id", InputMessageContent: v, ReplyMarkup: tc.markup},
				} {
					requireInvalid(t, c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", Results: []models.InlineQueryResult{r}}))
				}
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatal("invalid payment keyboard reached transport")
	}
	t.Run("pay first", func(t *testing.T) {
		c := parityWire(t, "answerInlineQuery", map[string]string{"inline_query_id": "query-id", "results": `[{"type":"article","id":"a","title":"Order","input_message_content":{"title":"Order","description":"Example order","payload":"order-1","currency":"XTR","prices":[{"label":"Item","amount":10}]},"reply_markup":{"inline_keyboard":[[{"text":"Pay","pay":true},{"text":"URL","url":"https://example.com"}]]}}]`}, parityOK)
		err := c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", Results: []models.InlineQueryResult{&models.InlineQueryResultArticle{ID: "a", Title: "Order", InputMessageContent: &content, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Pay", Pay: true}, {Text: "URL", URL: "https://example.com"}}}}}}})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestProviderDataShape(t *testing.T) {
	t.Run("send", func(t *testing.T) {
		c := parityWire(t, "sendInvoice", map[string]string{"chat_id": parityChatID, "title": "Order", "description": "Example order", "payload": "order-1", "currency": "USD", "prices": `[{"label":"Item","amount":900}]`, "provider_token": "synthetic-provider", "provider_data": `["example"]`, "start_parameter": "order_1"}, fixtureInvoice)
		p := bot.SendInvoiceParams{Title: "Order", Description: "Example order", Payload: "order-1", Currency: "USD", Prices: []models.LabeledPrice{{Label: "Item", Amount: 900}}, ProviderToken: "synthetic-provider", ProviderData: `["example"]`, StartParameter: "order_1"}
		result, err := c.Chat(parityChatID).SendInvoice(t.Context(), p)
		requireMessage(t, result, err)
	})
	t.Run("link", func(t *testing.T) {
		c := parityWire(t, "createInvoiceLink", map[string]string{"title": "Order", "description": "Example order", "payload": "order-1", "currency": "USD", "prices": `[{"label":"Item","amount":900}]`, "provider_token": "synthetic-provider", "provider_data": `["example"]`}, `{"ok":true,"result":"https://t.me/$example"}`)
		result, err := c.CreateInvoiceLink(t.Context(), bot.CreateInvoiceLinkParams{Title: "Order", Description: "Example order", Payload: "order-1", Currency: "USD", Prices: []models.LabeledPrice{{Label: "Item", Amount: 900}}, ProviderToken: "synthetic-provider", ProviderData: `["example"]`})
		if err != nil || result != "https://t.me/$example" {
			t.Fatal("valid provider JSON rejected")
		}
	})
	t.Run("inline requires object", func(t *testing.T) {
		var calls atomic.Int32
		c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, parityOK) })
		content := inlineInvoiceContent()
		content.ProviderData = "[]"
		requireInvalid(t, c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", Results: []models.InlineQueryResult{&models.InlineQueryResultArticle{ID: "a", Title: "Order", InputMessageContent: content}}}))
		if calls.Load() != 0 {
			t.Fatal("invalid inline provider data reached transport")
		}
	})
}
