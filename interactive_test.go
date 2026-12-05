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
