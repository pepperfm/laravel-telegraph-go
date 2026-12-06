package telegraph

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestInteractiveValidation(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, parityOK) })
	chat := c.Chat(parityChatID)
	poll := func(p bot.SendPollParams) error { _, err := chat.SendPoll(t.Context(), p); return err }
	invoice := func(change func(*bot.SendInvoiceParams)) error {
		p := starInvoice()
		change(&p)
		_, err := chat.SendInvoice(t.Context(), p)
		return err
	}
	inline := func(results ...models.InlineQueryResult) error {
		return c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", Results: results})
	}
	var nilArticle *models.InlineQueryResultArticle
	var nilContent *models.InputTextMessageContent
	article := &models.InlineQueryResultArticle{ID: "a", Title: "Article", InputMessageContent: models.InputTextMessageContent{MessageText: "Message"}}
	for _, tc := range []struct {
		name   string
		invoke func() error
	}{
		{"poll missing question", func() error { return poll(bot.SendPollParams{Options: pollOptions()}) }},
		{"poll too many options", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: make([]models.InputPollOption, 13)})
		}},
		{"poll empty option", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: []models.InputPollOption{{Text: ""}}})
		}},
		{"poll invalid close period", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: pollOptions(), OpenPeriod: 4})
		}},
		{"poll conflicting duration", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: pollOptions(), OpenPeriod: 60, CloseDate: 1800000000})
		}},
		{"poll wrong type", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: pollOptions(), Type: "other"})
		}},
		{"poll regular correct index", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: pollOptions(), CorrectOptionIDs: []int{0}})
		}},
		{"quiz missing answer", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: pollOptions(), Type: "quiz"})
		}},
		{"quiz out of range", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: pollOptions(), Type: "quiz", CorrectOptionIDs: []int{2}})
		}},
		{"quiz duplicate answer", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: pollOptions(), Type: "quiz", AllowsMultipleAnswers: true, CorrectOptionIDs: []int{0, 0}})
		}},
		{"quiz multiple single mode", func() error {
			return poll(bot.SendPollParams{Question: "Choose", Options: pollOptions(), Type: "quiz", CorrectOptionIDs: []int{0, 1}})
		}},
		{"poll wrong scope", func() error { return poll(bot.SendPollParams{ChatID: 123, Question: "Choose", Options: pollOptions()}) }},
		{"inline nil variant", func() error { return inline(nil) }},
		{"inline typed nil", func() error { return inline(nilArticle) }},
		{"inline typed nil content", func() error {
			return inline(&models.InlineQueryResultArticle{ID: "a", Title: "Article", InputMessageContent: nilContent})
		}},
		{"inline duplicate ID", func() error { return inline(article, article) }},
		{"inline too many", func() error { return inline(make([]models.InlineQueryResult, 51)...) }},
		{"inline missing article content", func() error { return inline(&models.InlineQueryResultArticle{ID: "a", Title: "Article"}) }},
		{"inline oversized ID", func() error {
			return inline(&models.InlineQueryResultCachedPhoto{ID: strings.Repeat("ж", 33), PhotoFileID: "file-id"})
		}},
		{"inline negative cache", func() error {
			return c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", CacheTime: -1})
		}},
		{"inline oversized offset", func() error {
			return c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", NextOffset: strings.Repeat("a", 65)})
		}},
		{"inline conflicting button", func() error {
			return c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", Button: &models.InlineQueryResultsButton{Text: "Open", StartParameter: "start", WebApp: &models.WebAppInfo{URL: "https://example.com"}}})
		}},
		{"inline invalid switch", func() error {
			return c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", Button: &models.InlineQueryResultsButton{Text: "Open", StartParameter: "a b"}})
		}},
		{"checkout reject without reason", func() error {
			return c.AnswerPreCheckoutQuery(t.Context(), bot.AnswerPreCheckoutQueryParams{PreCheckoutQueryID: "query-id"})
		}},
		{"checkout accept with reason", func() error {
			return c.AnswerPreCheckoutQuery(t.Context(), bot.AnswerPreCheckoutQueryParams{PreCheckoutQueryID: "query-id", OK: true, ErrorMessage: "Unexpected"})
		}},
		{"invoice zero price", func() error { return invoice(func(p *bot.SendInvoiceParams) { p.Prices[0].Amount = 0 }) }},
		{"invoice negative total", func() error { return invoice(func(p *bot.SendInvoiceParams) { p.Prices[0].Amount = -1 }) }},
		{"invoice overflow", func() error {
			return invoice(func(p *bot.SendInvoiceParams) {
				p.Currency = "USD"
				p.ProviderToken = "synthetic-provider"
				p.Prices = []models.LabeledPrice{{Label: "A", Amount: math.MaxInt}, {Label: "B", Amount: 1}}
			})
		}},
		{"invoice star provider", func() error {
			return invoice(func(p *bot.SendInvoiceParams) { p.ProviderToken = "synthetic-provider" })
		}},
		{"invoice star multiple prices", func() error {
			return invoice(func(p *bot.SendInvoiceParams) {
				p.Prices = append(p.Prices, models.LabeledPrice{Label: "B", Amount: 1})
			})
		}},
		{"invoice star tips", func() error { return invoice(func(p *bot.SendInvoiceParams) { p.MaxTipAmount = 100 }) }},
		{"invoice missing provider", func() error { return invoice(func(p *bot.SendInvoiceParams) { p.Currency = "USD" }) }},
		{"invoice payload bytes", func() error { return invoice(func(p *bot.SendInvoiceParams) { p.Payload = strings.Repeat("ж", 65) }) }},
		{"invoice unsorted tips", func() error {
			return invoice(func(p *bot.SendInvoiceParams) {
				p.Currency = "USD"
				p.ProviderToken = "synthetic-provider"
				p.MaxTipAmount = 100
				p.SuggestedTipAmounts = []int{50, 20}
			})
		}},
		{"invoice invalid provider JSON", func() error { return invoice(func(p *bot.SendInvoiceParams) { p.ProviderData = "not json" }) }},
		{"invoice pay button misplaced", func() error {
			return invoice(func(p *bot.SendInvoiceParams) {
				p.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "URL", URL: "https://example.com"}, {Text: "Pay", Pay: true}}}}
			})
		}},
		{"invoice link invalid subscription", func() error {
			_, err := c.CreateInvoiceLink(t.Context(), bot.CreateInvoiceLinkParams{Title: "Order", Description: "Example", Payload: "order", Currency: "XTR", Prices: []models.LabeledPrice{{Label: "Item", Amount: 10}}, SubscriptionPeriod: 1})
			return err
		}},
		{"refund zero user", func() error {
			return c.RefundStarPayment(t.Context(), bot.RefundStarPaymentParams{TelegramPaymentChargeID: "charge-id"})
		}},
		{"refund missing charge", func() error {
			return c.RefundStarPayment(t.Context(), bot.RefundStarPaymentParams{UserID: adminUserID})
		}},
		{"game missing name", func() error { _, err := chat.SendGame(t.Context(), bot.SendGameParams{}); return err }},
		{"game wrong button", func() error {
			_, err := chat.SendGame(t.Context(), bot.SendGameParams{GameShorName: "example_game", ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Pay", Pay: true}}}}})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) { requireInvalid(t, tc.invoke()) })
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := c.RefundStarPayment(ctx, bot.RefundStarPaymentParams{UserID: adminUserID, TelegramPaymentChargeID: "charge-id"})
	var de *DeliveryError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &de) || de.Unknown || calls.Load() != 0 {
		t.Fatal("validation/cancellation reached transport")
	}
}

func TestPollMediaRejectedBeforeIO(t *testing.T) {
	var reads, calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, fixturePoll) })
	media := &models.InputMediaPhoto{Media: "attach://a.jpg", MediaAttachment: richEditProbeReader{reads: &reads, data: strings.NewReader("bytes")}}
	for _, p := range []bot.SendPollParams{
		{Question: "Choose", Options: pollOptions(), Media: media},
		{Question: "Choose", Options: pollOptions(), ExplanationMedia: media},
		{Question: "Choose", Options: []models.InputPollOption{{Text: "A", Media: media}, {Text: "B"}}},
	} {
		_, err := c.Chat(parityChatID).SendPoll(t.Context(), p)
		requireInvalid(t, err)
	}
	if reads.Load() != 0 || calls.Load() != 0 {
		t.Fatal("out-of-scope media reached I/O")
	}
}

func TestInteractiveMalformedResults(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		invoke         func(*Client) error
	}{
		{"missing poll", fixtureMessage, func(c *Client) error {
			_, err := c.Chat(parityChatID).SendPoll(t.Context(), bot.SendPollParams{Question: "Choose", Options: pollOptions()})
			return err
		}},
		{"wrong anonymity", strings.Replace(fixturePoll, `"is_anonymous":true`, `"is_anonymous":false`, 1), func(c *Client) error {
			_, err := c.Chat(parityChatID).SendPoll(t.Context(), bot.SendPollParams{Question: "Choose", Options: pollOptions()})
			return err
		}},
		{"missing invoice", fixtureMessage, func(c *Client) error {
			_, err := c.Chat(parityChatID).SendInvoice(t.Context(), starInvoice())
			return err
		}},
		{"wrong amount", strings.Replace(fixtureStarInvoice, `"total_amount":10`, `"total_amount":11`, 1), func(c *Client) error {
			_, err := c.Chat(parityChatID).SendInvoice(t.Context(), starInvoice())
			return err
		}},
		{"wrong currency", strings.Replace(fixtureStarInvoice, `"currency":"XTR"`, `"currency":"USD"`, 1), func(c *Client) error {
			_, err := c.Chat(parityChatID).SendInvoice(t.Context(), starInvoice())
			return err
		}},
		{"bad invoice link", `{"ok":true,"result":"not-a-link"}`, func(c *Client) error {
			_, err := c.CreateInvoiceLink(t.Context(), bot.CreateInvoiceLinkParams{Title: "Order", Description: "Example order", Payload: "order-1", Currency: "XTR", Prices: []models.LabeledPrice{{Label: "Item", Amount: 10}}})
			return err
		}},
		{"missing game", fixtureMessage, func(c *Client) error {
			_, err := c.Chat(parityChatID).SendGame(t.Context(), bot.SendGameParams{GameShorName: "example_game"})
			return err
		}},
		{"false checkout", `{"ok":true,"result":false}`, func(c *Client) error {
			return c.AnswerPreCheckoutQuery(t.Context(), bot.AnswerPreCheckoutQueryParams{PreCheckoutQueryID: "checkout-id", OK: true})
		}},
		{"false refund", `{"ok":true,"result":false}`, func(c *Client) error {
			return c.RefundStarPayment(t.Context(), bot.RefundStarPaymentParams{UserID: adminUserID, TelegramPaymentChargeID: "charge-id"})
		}},
		{"false inline", `{"ok":true,"result":false}`, func(c *Client) error {
			return c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, tc.response) })
			requireProtocol(t, tc.invoke(c))
		})
	}
}

// Native incoming DTOs, not a second application-level payment model.
func TestInteractiveNativeData(t *testing.T) {
	var answer models.PollAnswer
	if err := json.Unmarshal([]byte(`{"poll_id":"poll-id","user":{"id":9007199254740992,"first_name":"Example"},"option_ids":[0,1]}`), &answer); err != nil {
		t.Fatal(err)
	}
	if answer.PollID != "poll-id" || answer.User == nil || answer.User.ID != adminUserID || len(answer.OptionIDs) != 2 || answer.OptionIDs[0] != 0 {
		t.Fatal("poll answer data lost")
	}
	var checkout models.PreCheckoutQuery
	if err := json.Unmarshal([]byte(`{"id":"checkout-id","from":{"id":9007199254740992,"first_name":"Example"},"currency":"USD","total_amount":900,"invoice_payload":"order-1","shipping_option_id":"delivery","order_info":{"name":"Example","phone_number":"+12025550123","email":"example@example.com","shipping_address":{"country_code":"US","state":"Example","city":"Example","street_line1":"Street","street_line2":"2","post_code":"00000"}}}`), &checkout); err != nil {
		t.Fatal(err)
	}
	if checkout.From == nil || checkout.From.ID != adminUserID || checkout.TotalAmount != 900 || checkout.OrderInfo == nil || checkout.OrderInfo.ShippingAddress == nil || checkout.OrderInfo.ShippingAddress.CountryCode != "US" {
		t.Fatal("checkout data lost")
	}
	var successful models.SuccessfulPayment
	if err := json.Unmarshal([]byte(`{"currency":"XTR","total_amount":10,"invoice_payload":"order-1","telegram_payment_charge_id":"charge-id","provider_payment_charge_id":"provider-id","subscription_expiration_date":1800000000,"is_recurring":true,"is_first_recurring":true}`), &successful); err != nil {
		t.Fatal(err)
	}
	if successful.TotalAmount != 10 || successful.TelegramPaymentChargeID != "charge-id" || !successful.IsRecurring || !successful.IsFirstRecurring || successful.SubscriptionExpirationDate != 1800000000 {
		t.Fatal("payment data lost")
	}
	var refund models.RefundedPayment
	if err := json.Unmarshal([]byte(`{"currency":"XTR","total_amount":10,"invoice_payload":"order-1","telegram_payment_charge_id":"charge-id"}`), &refund); err != nil {
		t.Fatal(err)
	}
	if refund.Currency != "XTR" || refund.TotalAmount != 10 || refund.TelegramPaymentChargeID != "charge-id" || refund.InvoicePayload != "order-1" {
		t.Fatal("refund data lost")
	}
}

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

const fixturePoll = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"poll":{"id":"poll-id","question":"Choose","options":[{"text":"A","voter_count":0},{"text":"B","voter_count":0}],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}}}`
const fixtureQuiz = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"poll":{"id":"quiz-id","question":"Choose","options":[{"text":"A","voter_count":0},{"text":"B","voter_count":0}],"total_voter_count":0,"is_closed":false,"is_anonymous":false,"type":"quiz","allows_multiple_answers":false,"correct_option_ids":[0],"explanation":"A is correct","close_date":1800000000}}}`
const fixtureInvoice = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"invoice":{"title":"Order","description":"Example order","start_parameter":"order_1","currency":"USD","total_amount":900}}}`
const fixtureStarInvoice = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"invoice":{"title":"Order","description":"Example order","start_parameter":"","currency":"XTR","total_amount":10}}}`
const fixtureGame = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"game":{"title":"Game","description":"Play","photo":[{"file_id":"photo-id","file_unique_id":"unique-id","width":32,"height":24}],"text":"Score","text_entities":[{"type":"bold","offset":0,"length":5}],"animation":{"file_id":"animation-id","file_unique_id":"animation-unique","width":32,"height":24,"duration":2}}}}`

func pollOptions() []models.InputPollOption {
	return []models.InputPollOption{{Text: "A"}, {Text: "B"}}
}

func registerInteractiveParity(t *testing.T) {
	t.Run("api-send-poll", parityPoll)
	t.Run("poll-quiz-options", parityQuizOptions)
	t.Run("api-answer-inline-query", parityInlineAnswer)
	t.Run("inline-results", parityInlineResults)
	t.Run("api-answer-pre-checkout-query", parityPreCheckout)
	t.Run("api-send-invoice", parityInvoice)
	t.Run("api-create-invoice-link", parityInvoiceLink)
	t.Run("api-refund-star-payment", parityRefund)
	t.Run("invoice-options", parityInvoiceOptions)
	t.Run("api-send-game", parityGame)
	t.Run("game-options", parityGameOptions)
}

func parityPoll(t *testing.T) {
	c := parityWire(t, "sendPoll", map[string]string{"chat_id": parityChatID, "question": "Choose", "options": `[{"text":"A"},{"text":"B"}]`}, fixturePoll)
	p := bot.SendPollParams{Question: "Choose", Options: pollOptions()}
	msg, err := c.Chat(parityChatID).SendPoll(t.Context(), p)
	requireMessage(t, msg, err)
	if msg.Poll == nil || msg.Poll.ID != "poll-id" || msg.Poll.Type != "regular" || !msg.Poll.IsAnonymous || len(msg.Poll.Options) != 2 || msg.Poll.Options[0].Text != "A" || p.ChatID != nil {
		t.Fatal("poll result or input mismatch")
	}
}
func parityQuizOptions(t *testing.T) {
	t.Run("quiz first answer and nonanonymous", func(t *testing.T) {
		anonymous := false
		c := parityWire(t, "sendPoll", map[string]string{"chat_id": parityChatID, "question": "Choose", "options": `[{"text":"A"},{"text":"B"}]`, "type": "quiz", "is_anonymous": "false", "correct_option_ids": "[0]", "explanation": "A is correct", "close_date": "1800000000"}, fixtureQuiz)
		p := bot.SendPollParams{Question: "Choose", Options: pollOptions(), Type: "quiz", IsAnonymous: &anonymous, CorrectOptionIDs: []int{0}, Explanation: "A is correct", CloseDate: 1800000000}
		msg, err := c.Chat(parityChatID).SendPoll(t.Context(), p)
		requireMessage(t, msg, err)
		if msg.Poll == nil || msg.Poll.IsAnonymous || len(msg.Poll.CorrectOptionIDs) != 1 || msg.Poll.CorrectOptionIDs[0] != 0 || msg.Poll.Explanation != "A is correct" || msg.Poll.CloseDate != 1800000000 {
			t.Fatal("quiz result mismatch")
		}
	})
	t.Run("multiple answers", func(t *testing.T) {
		c := parityWire(t, "sendPoll", map[string]string{"chat_id": parityChatID, "question": "Choose", "options": `[{"text":"A"},{"text":"B"}]`, "allows_multiple_answers": "true", "open_period": "60"}, strings.Replace(fixturePoll, `"allows_multiple_answers":false`, `"allows_multiple_answers":true,"open_period":60`, 1))
		msg, err := c.Chat(parityChatID).SendPoll(t.Context(), bot.SendPollParams{Question: "Choose", Options: pollOptions(), AllowsMultipleAnswers: true, OpenPeriod: 60})
		requireMessage(t, msg, err)
		if !msg.Poll.AllowsMultipleAnswers || msg.Poll.OpenPeriod != 60 {
			t.Fatal("wrong multiple answer poll")
		}
	})
}

func parityInlineAnswer(t *testing.T) {
	t.Run("empty zero cache", func(t *testing.T) {
		c := parityWire(t, "answerInlineQuery", map[string]string{"inline_query_id": "query-id", "results": "[]", "cache_time": "0"}, parityOK)
		if err := c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", DisableCache: true}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("article personal pagination", func(t *testing.T) {
		c := parityWire(t, "answerInlineQuery", map[string]string{"inline_query_id": "query-id", "results": `[{"type":"article","id":"a","title":"Article","input_message_content":{"message_text":"<b>Hello</b>","parse_mode":"HTML"}}]`, "cache_time": "30", "is_personal": "true", "next_offset": "next"}, parityOK)
		article := &models.InlineQueryResultArticle{ID: "a", Title: "Article", InputMessageContent: models.InputTextMessageContent{MessageText: "<b>Hello</b>", ParseMode: models.ParseModeHTML}}
		if err := c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", Results: []models.InlineQueryResult{article}, CacheTime: 30, IsPersonal: true, NextOffset: "next"}); err != nil {
			t.Fatal(err)
		}
	})
}
func parityPreCheckout(t *testing.T) {
	for _, tc := range []struct {
		name, wire, message string
		ok                  bool
	}{{"accept", "true", "", true}, {"reject", "false", "Order unavailable", false}} {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]string{"pre_checkout_query_id": "checkout-id", "ok": tc.wire}
			if tc.message != "" {
				fields["error_message"] = tc.message
			}
			c := parityWire(t, "answerPreCheckoutQuery", fields, parityOK)
			if err := c.AnswerPreCheckoutQuery(t.Context(), bot.AnswerPreCheckoutQueryParams{PreCheckoutQueryID: "checkout-id", OK: tc.ok, ErrorMessage: tc.message}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func starInvoice() bot.SendInvoiceParams {
	return bot.SendInvoiceParams{Title: "Order", Description: "Example order", Payload: "order-1", Currency: "XTR", Prices: []models.LabeledPrice{{Label: "Item", Amount: 10}}}
}

func parityInvoice(t *testing.T) {
	c := parityWire(t, "sendInvoice", map[string]string{"chat_id": parityChatID, "title": "Order", "description": "Example order", "payload": "order-1", "currency": "XTR", "prices": `[{"label":"Item","amount":10}]`}, fixtureStarInvoice)
	p := starInvoice()
	msg, err := c.Chat(parityChatID).SendInvoice(t.Context(), p)
	requireMessage(t, msg, err)
	if msg.Invoice == nil || msg.Invoice.Currency != "XTR" || msg.Invoice.TotalAmount != 10 || p.ChatID != nil {
		t.Fatal("wrong invoice")
	}
}
func parityInvoiceLink(t *testing.T) {
	c := parityWire(t, "createInvoiceLink", map[string]string{"title": "Order", "description": "Example order", "payload": "order-1", "currency": "XTR", "prices": `[{"label":"Item","amount":10}]`, "subscription_period": "2592000"}, `{"ok":true,"result":"https://t.me/$example"}`)
	link, err := c.CreateInvoiceLink(t.Context(), bot.CreateInvoiceLinkParams{Title: "Order", Description: "Example order", Payload: "order-1", Currency: "XTR", Prices: []models.LabeledPrice{{Label: "Item", Amount: 10}}, SubscriptionPeriod: 2592000})
	if err != nil || link != "https://t.me/$example" {
		t.Fatal("wrong invoice link")
	}
}
func parityRefund(t *testing.T) {
	c := parityWire(t, "refundStarPayment", map[string]string{"user_id": "9007199254740992", "telegram_payment_charge_id": "charge-id"}, parityOK)
	if err := c.RefundStarPayment(t.Context(), bot.RefundStarPaymentParams{UserID: adminUserID, TelegramPaymentChargeID: "charge-id"}); err != nil {
		t.Fatal(err)
	}
}

func parityInvoiceOptions(t *testing.T) {
	c := parityWire(t, "sendInvoice", map[string]string{
		"chat_id": parityChatID, "title": "Order", "description": "Example order", "payload": "order-1", "provider_token": "synthetic-provider", "currency": "USD", "prices": `[{"label":"Item","amount":1000},{"label":"Discount","amount":-100}]`, "max_tip_amount": "200", "suggested_tip_amounts": "[50,100]", "start_parameter": "order_1", "provider_data": `{"order":"example"}`, "photo_url": "https://example.com/image.jpg", "photo_size": "100", "photo_width": "32", "photo_height": "24", "need_name": "true", "need_phone_number": "true", "need_email": "true", "need_shipping_address": "true", "send_phone_number_to_provider": "true", "send_email_to_provider": "true", "is_flexible": "true", "reply_markup": `{"inline_keyboard":[[{"text":"Pay","pay":true}]]}`,
	}, fixtureInvoice)
	p := bot.SendInvoiceParams{Title: "Order", Description: "Example order", Payload: "order-1", ProviderToken: "synthetic-provider", Currency: "USD", Prices: []models.LabeledPrice{{Label: "Item", Amount: 1000}, {Label: "Discount", Amount: -100}}, MaxTipAmount: 200, SuggestedTipAmounts: []int{50, 100}, StartParameter: "order_1", ProviderData: `{"order":"example"}`, PhotoURL: "https://example.com/image.jpg", PhotoSize: 100, PhotoWidth: 32, PhotoHeight: 24, NeedName: true, NeedPhoneNumber: true, NeedEmail: true, NeedShippingAddress: true, SendPhoneNumberToProvider: true, SendEmailToProvider: true, IsFlexible: true, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Pay", Pay: true}}}}}
	msg, err := c.Chat(parityChatID).SendInvoice(t.Context(), p)
	requireMessage(t, msg, err)
	if msg.Invoice == nil || msg.Invoice.TotalAmount != 900 || msg.Invoice.StartParameter != "order_1" || p.ChatID != nil {
		t.Fatal("invoice options mismatch")
	}
}

func parityGame(t *testing.T) {
	c := parityWire(t, "sendGame", map[string]string{"chat_id": parityChatID, "game_short_name": "example_game"}, fixtureGame)
	msg, err := c.Chat(parityChatID).SendGame(t.Context(), bot.SendGameParams{GameShorName: "example_game"})
	requireMessage(t, msg, err)
	if msg.Game == nil || msg.Game.Title != "Game" || msg.Game.Animation == nil || msg.Game.Animation.FileID != "animation-id" || msg.Game.Photo[0].FileID != "photo-id" || len(msg.Game.TextEntities) != 1 {
		t.Fatal("game result mismatch")
	}
}
func parityGameOptions(t *testing.T) {
	response := strings.Replace(fixtureGame, `"date":1,`, `"date":1,"business_connection_id":"business-fixture",`, 1)
	c := parityWire(t, "sendGame", map[string]string{"chat_id": parityChatID, "game_short_name": "example_game", "business_connection_id": "business-fixture", "message_thread_id": "7", "message_effect_id": "effect-id", "disable_notification": "true", "protect_content": "true", "allow_paid_broadcast": "true", "reply_markup": `{"inline_keyboard":[[{"text":"Play","callback_game":{"user_id":0,"score":0}}]]}`}, response)
	p := bot.SendGameParams{GameShorName: "example_game", BusinessConnectionID: "business-fixture", MessageThreadID: 7, MessageEffectID: "effect-id", DisableNotification: true, ProtectContent: true, AllowPaidBroadcast: true, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Play", CallbackGame: &models.CallbackGame{}}}}}}
	msg, err := c.Chat(parityChatID).SendGame(t.Context(), p)
	requireMessage(t, msg, err)
	if msg.BusinessConnectionID != "business-fixture" || msg.Game == nil || p.ChatID != nil {
		t.Fatal("game options mismatch")
	}
}

func parityInlineResults(t *testing.T) {
	// Both encodings are supported by the official Bot API parser:
	// start_parameter is checked before web_app, even if web_app is null.
	for _, tc := range []struct {
		name, wire string
		button     *models.InlineQueryResultsButton
	}{
		{"private switch", `{"text":"Connect","web_app":null,"start_parameter":"connect_1"}`, &models.InlineQueryResultsButton{Text: "Connect", StartParameter: "connect_1"}},
		{"webapp", `{"text":"Open","web_app":{"url":"https://example.com/app"}}`, &models.InlineQueryResultsButton{Text: "Open", WebApp: &models.WebAppInfo{URL: "https://example.com/app"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := parityWire(t, "answerInlineQuery", map[string]string{"inline_query_id": "query-id", "results": "[]", "button": tc.wire, "cache_time": "0"}, parityOK)
			if err := c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", Button: tc.button, DisableCache: true}); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, tc := range []struct {
		name, wire string
		result     models.InlineQueryResult
	}{
		{"article", `{"type":"article","id":"a","title":"Article","description":"Example","thumbnail_url":"https://example.com/thumb.jpg","thumbnail_width":32,"thumbnail_height":24,"input_message_content":{"message_text":"*hello*","parse_mode":"MarkdownV2"},"reply_markup":{"inline_keyboard":[[{"text":"Open","url":"https://example.com"}]]}}`, &models.InlineQueryResultArticle{ID: "a", Title: "Article", Description: "Example", ThumbnailURL: "https://example.com/thumb.jpg", ThumbnailWidth: 32, ThumbnailHeight: 24, InputMessageContent: models.InputTextMessageContent{MessageText: "*hello*", ParseMode: models.ParseMode("MarkdownV2")}, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Open", URL: "https://example.com"}}}}}},
		{"photo", `{"type":"photo","id":"a","photo_url":"https://example.com/photo.jpg","thumbnail_url":"https://example.com/thumb.jpg","photo_width":32,"photo_height":24,"caption":"<b>Photo</b>","parse_mode":"HTML"}`, &models.InlineQueryResultPhoto{ID: "a", PhotoURL: "https://example.com/photo.jpg", ThumbnailURL: "https://example.com/thumb.jpg", PhotoWidth: 32, PhotoHeight: 24, Caption: "<b>Photo</b>", ParseMode: models.ParseModeHTML}},
		{"gif", `{"type":"gif","id":"a","gif_url":"https://example.com/a.gif","thumbnail_url":"https://example.com/thumb.jpg","gif_width":32,"gif_height":24,"gif_duration":3,"caption":"GIF"}`, &models.InlineQueryResultGif{ID: "a", GifURL: "https://example.com/a.gif", ThumbnailURL: "https://example.com/thumb.jpg", GifWidth: 32, GifHeight: 24, GifDuration: 3, Caption: "GIF"}},
		{"mpeg4", `{"type":"mpeg4_gif","id":"a","mpeg4_url":"https://example.com/a.mp4","thumbnail_url":"https://example.com/thumb.jpg","mpeg4_width":32,"mpeg4_height":24,"mpeg4_duration":3,"thumbnail_mime_type":"image/jpeg"}`, &models.InlineQueryResultMpeg4Gif{ID: "a", Mpeg4URL: "https://example.com/a.mp4", ThumbnailURL: "https://example.com/thumb.jpg", Mpeg4Width: 32, Mpeg4Height: 24, Mpeg4Duration: 3, ThumbnailMimeType: "image/jpeg"}},
		{"video", `{"type":"video","id":"a","video_url":"https://example.com/a.mp4","mime_type":"video/mp4","thumbnail_url":"https://example.com/thumb.jpg","title":"Video","video_width":32,"video_height":24,"video_duration":3}`, &models.InlineQueryResultVideo{ID: "a", VideoURL: "https://example.com/a.mp4", MimeType: "video/mp4", ThumbnailURL: "https://example.com/thumb.jpg", Title: "Video", VideoWidth: 32, VideoHeight: 24, VideoDuration: 3}},
		{"audio", `{"type":"audio","id":"a","audio_url":"https://example.com/a.mp3","title":"Track","performer":"Artist","audio_duration":3,"caption":"Audio"}`, &models.InlineQueryResultAudio{ID: "a", AudioURL: "https://example.com/a.mp3", Title: "Track", Performer: "Artist", AudioDuration: 3, Caption: "Audio"}},
		{"voice", `{"type":"voice","id":"a","voice_url":"https://example.com/a.ogg","title":"Voice","voice_duration":3,"caption":"Voice"}`, &models.InlineQueryResultVoice{ID: "a", VoiceURL: "https://example.com/a.ogg", Title: "Voice", VoiceDuration: 3, Caption: "Voice"}},
		{"document", `{"type":"document","id":"a","title":"Document","document_url":"https://example.com/a.pdf","mime_type":"application/pdf","description":"PDF","caption":"<b>PDF</b>","parse_mode":"HTML"}`, &models.InlineQueryResultDocument{ID: "a", Title: "Document", DocumentURL: "https://example.com/a.pdf", MimeType: "application/pdf", Description: "PDF", Caption: "<b>PDF</b>", ParseMode: models.ParseModeHTML}},
		{"location", `{"type":"location","id":"a","latitude":0,"longitude":12.25,"title":"Location","horizontal_accuracy":3.5,"live_period":60,"heading":42,"proximity_alert_radius":25}`, &models.InlineQueryResultLocation{ID: "a", Latitude: 0, Longitude: 12.25, Title: "Location", HorizontalAccuracy: 3.5, LivePeriod: 60, Heading: 42, ProximityAlertRadius: 25}},
		{"venue", `{"type":"venue","id":"a","latitude":1.5,"longitude":2.5,"title":"Venue","address":"Street","foursquare_id":"square-id","foursquare_type":"category","google_place_id":"place-id","google_place_type":"type"}`, &models.InlineQueryResultVenue{ID: "a", Latitude: 1.5, Longitude: 2.5, Title: "Venue", Address: "Street", FoursquareID: "square-id", FoursquareType: "category", GooglePlaceID: "place-id", GooglePlaceType: "type"}},
		{"contact", `{"type":"contact","id":"a","phone_number":"+12025550123","first_name":"Example","last_name":"Person","vcard":"BEGIN:VCARD\nEND:VCARD","thumbnail_url":"https://example.com/thumb.jpg","thumbnail_width":32,"thumbnail_height":24}`, &models.InlineQueryResultContact{ID: "a", PhoneNumber: "+12025550123", FirstName: "Example", LastName: "Person", VCard: "BEGIN:VCARD\nEND:VCARD", ThumbnailURL: "https://example.com/thumb.jpg", ThumbnailWidth: 32, ThumbnailHeight: 24}},
		{"cached photo", `{"type":"photo","id":"a","photo_file_id":"file-id"}`, &models.InlineQueryResultCachedPhoto{ID: "a", PhotoFileID: "file-id"}},
		{"game", `{"type":"game","id":"a","game_short_name":"example_game"}`, &models.InlineQueryResultGame{ID: "a", GameShortName: "example_game"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := parityWire(t, "answerInlineQuery", map[string]string{"inline_query_id": "query-id", "results": "[" + tc.wire + "]"}, parityOK)
			if err := c.AnswerInlineQuery(t.Context(), bot.AnswerInlineQueryParams{InlineQueryID: "query-id", Results: []models.InlineQueryResult{tc.result}}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
