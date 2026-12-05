package telegraph

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// AnswerInlineQuery delivers native result models through the SDK. It
// does not fetch remote content or cache results in the application.
func (c *Client) AnswerInlineQuery(ctx context.Context, p bot.AnswerInlineQueryParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !validText(p.InlineQueryID) || p.CacheTime < 0 || len(p.Results) > 50 ||
		!validByteText(p.NextOffset, 0, 64) || !validInlineResultsButton(p.Button) {
		return invalidDelivery()
	}
	seen := make(map[string]struct{}, len(p.Results))
	for _, result := range p.Results {
		id, ok := inlineResultID(result)
		if !ok || !validByteText(id, 1, 64) {
			return invalidDelivery()
		}
		if _, ok := seen[id]; ok {
			return invalidDelivery()
		}
		seen[id] = struct{}{}
	}
	if p.Results == nil {
		p.Results = []models.InlineQueryResult{}
	}
	return deliveredOK(c.sdk.AnswerInlineQuery(ctx, &p))
}

func validInlineResultsButton(button *models.InlineQueryResultsButton) bool {
	if button == nil {
		return true
	}
	if !validMessageText(button.Text) {
		return false
	}
	if button.WebApp != nil {
		return button.StartParameter == "" && validHTTPSLink(button.WebApp.URL)
	}
	// A start parameter is the current equivalent of switch_pm_parameter.
	// The pinned SDK emits web_app:null for this variant.
	return validStartParameter(button.StartParameter)
}

func validInlineContent(content models.InputMessageContent) bool {
	if content == nil {
		return true
	}
	if nilIO(content) {
		return false
	}
	switch v := content.(type) {
	case models.InputTextMessageContent:
		return validBoundedText(v.MessageText, 1, 4096)
	case *models.InputTextMessageContent:
		return validInlineContent(*v)
	case models.InputLocationMessageContent:
		return validCoordinates(v.Latitude, v.Longitude)
	case *models.InputLocationMessageContent:
		return validInlineContent(*v)
	case models.InputVenueMessageContent:
		return validCoordinates(v.Latitude, v.Longitude) && validMessageText(v.Title) && validMessageText(v.Address)
	case *models.InputVenueMessageContent:
		return validInlineContent(*v)
	case models.InputContactMessageContent:
		return validMessageText(v.PhoneNumber) && validMessageText(v.FirstName)
	case *models.InputContactMessageContent:
		return validInlineContent(*v)
	case models.InputInvoiceMessageContent:
		_, ok := validInvoice(v.Title, v.Description, v.Payload, v.ProviderToken, v.Currency, v.Prices, v.MaxTipAmount, v.SuggestedTipAmounts)
		return ok && validInvoicePhoto(v.PhotoURL, v.PhotoSize, v.PhotoWidth, v.PhotoHeight) && validInlineProviderData(v.ProviderData) &&
			(!v.SendPhoneNumberToProvider || v.NeedPhoneNumber) && (!v.SendEmailToProvider || v.NeedEmail) && (!v.IsFlexible || v.NeedShippingAddress)
	case *models.InputInvoiceMessageContent:
		return validInlineContent(*v)
	default:
		return false
	}
}

// Inline invoices use the same keyboard rules as directly sent invoices.
func validInlineMessage(content models.InputMessageContent, markup models.ReplyMarkup) bool {
	if !validReplyMarkup(markup, true) || !validInlineContent(content) {
		return false
	}
	switch content.(type) {
	case models.InputInvoiceMessageContent, *models.InputInvoiceMessageContent:
		return specialKeyboard(markup, true)
	default:
		return true
	}
}

// Validate native variant identity and nested content before SDK marshaling.
// Telegram remains responsible for endpoint-specific optional media fields.
func inlineResultID(result models.InlineQueryResult) (string, bool) {
	if nilIO(result) {
		return "", false
	}
	switch v := result.(type) {
	case *models.InlineQueryResultArticle:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.Title) &&
			v.InputMessageContent != nil
	case *models.InlineQueryResultPhoto:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.PhotoURL) &&
			validMessageText(v.ThumbnailURL)
	case *models.InlineQueryResultGif:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.GifURL) &&
			validMessageText(v.ThumbnailURL)
	case *models.InlineQueryResultMpeg4Gif:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.Mpeg4URL) &&
			validMessageText(v.ThumbnailURL)
	case *models.InlineQueryResultVideo:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.VideoURL) &&
			validMessageText(v.MimeType) &&
			validMessageText(v.ThumbnailURL) &&
			validMessageText(v.Title)
	case *models.InlineQueryResultAudio:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.AudioURL) &&
			validMessageText(v.Title)
	case *models.InlineQueryResultVoice:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.VoiceURL) &&
			validMessageText(v.Title)
	case *models.InlineQueryResultDocument:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.Title) &&
			validMessageText(v.DocumentURL) &&
			validMessageText(v.MimeType)
	case *models.InlineQueryResultLocation:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) && validCoordinates(v.Latitude, v.Longitude) && validMessageText(v.Title)
	case *models.InlineQueryResultVenue:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) && validCoordinates(v.Latitude, v.Longitude) && validMessageText(v.Title) && validMessageText(v.Address)
	case *models.InlineQueryResultContact:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) && validMessageText(v.PhoneNumber) && validMessageText(v.FirstName)
	case *models.InlineQueryResultGame:
		return v.ID, validReplyMarkup(v.ReplyMarkup, true) && validMessageText(v.GameShortName) && specialKeyboard(v.ReplyMarkup, false)
	case *models.InlineQueryResultCachedPhoto:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validFileRef(v.PhotoFileID)
	case *models.InlineQueryResultCachedGif:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validFileRef(v.GifFileID)
	case *models.InlineQueryResultCachedMpeg4Gif:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validFileRef(v.Mpeg4FileID)
	case *models.InlineQueryResultCachedSticker:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validFileRef(v.StickerFileID)
	case *models.InlineQueryResultCachedDocument:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.Title) &&
			validFileRef(v.DocumentFileID)
	case *models.InlineQueryResultCachedVideo:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.Title) &&
			validFileRef(v.VideoFileID)
	case *models.InlineQueryResultCachedVoice:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validMessageText(v.Title) &&
			validFileRef(v.VoiceFileID)
	case *models.InlineQueryResultCachedAudio:
		return v.ID, validInlineMessage(v.InputMessageContent, v.ReplyMarkup) &&
			validFileRef(v.AudioFileID)
	default:
		return "", false
	}
}
