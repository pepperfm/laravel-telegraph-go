package telegraph

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func validByteText(s string, minLen, maxLen int) bool {
	return len(s) >= minLen && len(s) <= maxLen && validBoundedText(s, 0, maxLen)
}

func validCurrency(currency string) bool {
	if len(currency) != 3 {
		return false
	}
	for _, r := range currency {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func validStartParameter(s string) bool {
	if len(s) < 1 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// invoiceTotal checks the integer sum without rejecting discount components.
func invoiceTotal(prices []models.LabeledPrice) (int, bool) {
	if len(prices) == 0 {
		return 0, false
	}
	total := 0
	for _, price := range prices {
		if !validMessageText(price.Label) ||
			(price.Amount > 0 && total > math.MaxInt-price.Amount) ||
			(price.Amount < 0 && total < math.MinInt-price.Amount) {
			return 0, false
		}
		total += price.Amount
	}
	return total, total > 0
}

// Shared validation for the native send/link params, without a separate
// invoice model. Currency-specific amount limits are enforced by Telegram.
func validInvoice(title, description, payload, provider, currency string, prices []models.LabeledPrice, maxTip int, tips []int) (int, bool) {
	if !validBoundedText(title, 1, 32) || !validBoundedText(description, 1, 255) ||
		!validByteText(payload, 1, 128) || !validCurrency(currency) || maxTip < 0 || len(tips) > 4 {
		return 0, false
	}
	total, ok := invoiceTotal(prices)
	if !ok {
		return 0, false
	}
	if currency == "XTR" {
		if provider != "" || len(prices) != 1 || maxTip != 0 || len(tips) != 0 {
			return 0, false
		}
	} else if !validMessageText(provider) {
		return 0, false
	}
	previous := 0
	for _, tip := range tips {
		if tip <= previous || tip > maxTip {
			return 0, false
		}
		previous = tip
	}
	return total, true
}

func validInvoicePhoto(photoURL string, size, width, height int) bool {
	if size < 0 || width < 0 || height < 0 {
		return false
	}
	if photoURL == "" {
		return size == 0 && width == 0 && height == 0
	}
	u, err := url.Parse(photoURL)
	return validMessageText(photoURL) && err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

func validProviderData(s string) bool {
	return s == "" || json.Valid([]byte(s))
}

// Inline invoice content specifically requires a JSON object.
func validInlineProviderData(s string) bool {
	return s == "" || (strings.HasPrefix(strings.TrimSpace(s), "{") && validProviderData(s))
}

// specialKeyboard allows Telegram's default button or an explicit keyboard
// with its required pay/game button at the first position.
func specialKeyboard(markup models.ReplyMarkup, pay bool) bool {
	if markup == nil {
		return true
	}
	if !validReplyMarkup(markup, true) {
		return false
	}
	var rows [][]models.InlineKeyboardButton
	switch m := markup.(type) {
	case models.InlineKeyboardMarkup:
		rows = m.InlineKeyboard
	case *models.InlineKeyboardMarkup:
		rows = m.InlineKeyboard
	default:
		return false
	}
	if len(rows) == 0 {
		return true
	}
	if len(rows[0]) == 0 {
		return false
	}
	for i, row := range rows {
		if len(row) == 0 {
			return false
		}
		for j, button := range row {
			if i == 0 && j == 0 {
				if pay {
					if !button.Pay || button.CallbackGame != nil {
						return false
					}
				} else if button.CallbackGame == nil || button.Pay || *button.CallbackGame != (models.CallbackGame{}) {
					// The SDK exposes score-operation fields on CallbackGame,
					// but Telegram's button parser ignores their values.
					return false
				}
				if !validMessageText(button.Text) {
					return false
				}
				if button.URL != "" || button.CallbackData != "" || button.WebApp != nil || button.LoginURL != nil ||
					button.SwitchInlineQuery != nil || button.SwitchInlineQueryCurrentChat != nil || button.SwitchInlineQueryChosenChat != nil ||
					button.CopyText != nil || button.Disabled != nil {
					return false
				}
			} else if button.Pay || button.CallbackGame != nil {
				return false
			}
		}
	}
	return true
}

// AnswerPreCheckoutQuery explicitly accepts or rejects a payment query.
// Order verification, authorization and fulfillment belong to the application.
func (c *Client) AnswerPreCheckoutQuery(ctx context.Context, p bot.AnswerPreCheckoutQueryParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !validText(p.PreCheckoutQueryID) || (p.OK && p.ErrorMessage != "") ||
		(!p.OK && !validMessageText(p.ErrorMessage)) {
		return invalidDelivery()
	}
	return deliveredOK(c.sdk.AnswerPreCheckoutQuery(ctx, &p))
}

// SendInvoice sends a native invoice to this chat. No payment state is stored.
func (c ChatClient) SendInvoice(ctx context.Context, p bot.SendInvoiceParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	total, ok := validInvoice(p.Title, p.Description, p.Payload, p.ProviderToken, p.Currency, p.Prices, p.MaxTipAmount, p.SuggestedTipAmounts)
	if !ok || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) ||
		!specialKeyboard(p.ReplyMarkup, true) || !validInvoicePhoto(p.PhotoURL, p.PhotoSize, p.PhotoWidth, p.PhotoHeight) ||
		!validProviderData(p.ProviderData) || (p.StartParameter != "" && !validStartParameter(p.StartParameter)) ||
		(p.SendPhoneNumberToProvider && !p.NeedPhoneNumber) || (p.SendEmailToProvider && !p.NeedEmail) || (p.IsFlexible && !p.NeedShippingAddress) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendInvoice(ctx, &p)
	message, err := deliveredMessage(result, err, c.chatID, "")
	if err != nil {
		return nil, err
	}
	invoice := message.Invoice
	if invoice == nil || invoice.Currency != p.Currency || invoice.TotalAmount != total ||
		invoice.Title != p.Title || invoice.Description != p.Description || invoice.StartParameter != p.StartParameter {
		return nil, badResult()
	}
	return message, nil
}

// CreateInvoiceLink creates a payment link using the same native price options.
func (c *Client) CreateInvoiceLink(ctx context.Context, p bot.CreateInvoiceLinkParams) (string, error) {
	if err := c.ready(ctx); err != nil {
		return "", err
	}
	total, ok := validInvoice(p.Title, p.Description, p.Payload, p.ProviderToken, p.Currency, p.Prices, p.MaxTipAmount, p.SuggestedTipAmounts)
	if !ok || !validInvoicePhoto(p.PhotoURL, p.PhotoSize, p.PhotoWidth, p.PhotoHeight) || !validProviderData(p.ProviderData) ||
		(p.SendPhoneNumberToProvider && !p.NeedPhoneNumber) || (p.SendEmailToProvider && !p.NeedEmail) || (p.IsFlexible && !p.NeedShippingAddress) ||
		(p.BusinessConnectionID != "" && p.Currency != "XTR") ||
		(p.SubscriptionPeriod != 0 && (p.Currency != "XTR" || p.SubscriptionPeriod != 2592000 || total > 10000)) {
		return "", invalidDelivery()
	}
	result, err := c.sdk.CreateInvoiceLink(ctx, &p)
	if err != nil {
		return "", safeDelivery(err)
	}
	if !validHTTPSLink(result) {
		return "", badResult()
	}
	return result, nil
}

// RefundStarPayment refunds the explicitly supplied user's Telegram charge.
// Authorization, idempotency and accounting are the caller's responsibility.
func (c *Client) RefundStarPayment(ctx context.Context, p bot.RefundStarPaymentParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if p.UserID <= 0 || !validText(p.TelegramPaymentChargeID) {
		return invalidDelivery()
	}
	return deliveredOK(c.sdk.RefundStarPayment(ctx, &p))
}
