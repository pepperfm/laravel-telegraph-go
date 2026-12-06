package telegraph

import (
	"context"
	"slices"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// SendPoll sends a text poll or quiz using native SDK options. Poll media
// is outside the pinned PHP contract and is not accepted by this wrapper.
func (c ChatClient) SendPoll(ctx context.Context, p bot.SendPollParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.validMediaScope(p.ChatID, p.MessageThreadID, 0, p.ReplyMarkup, p.ReplyParameters) || !validPollParams(p) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendPoll(ctx, &p)
	message, err := deliveredMessage(result, err, c.chatID, p.BusinessConnectionID)
	if err != nil {
		return nil, err
	}
	if !validPollResult(message.Poll, p) {
		return nil, badResult()
	}
	return message, nil
}

func validPollParams(p bot.SendPollParams) bool {
	if !validBoundedText(p.Question, 1, 300) || len(p.Options) < 1 || len(p.Options) > 12 ||
		p.Media != nil || p.ExplanationMedia != nil || p.CloseDate < 0 || p.OpenPeriod < 0 ||
		(p.AllowAddingOptions && (p.IsAnonymous == nil || *p.IsAnonymous)) ||
		(p.CloseDate != 0 && p.OpenPeriod != 0) || (p.OpenPeriod != 0 && (p.OpenPeriod < 5 || p.OpenPeriod > 2628000)) ||
		!validBoundedText(p.Explanation, 0, 200) || !validBoundedText(p.Description, 0, 1024) ||
		strings.Count(p.Explanation, "\n") > 2 {
		return false
	}
	for _, option := range p.Options {
		if !validBoundedText(option.Text, 1, 100) || option.Media != nil {
			return false
		}
	}
	switch p.Type {
	case "", "regular":
		return len(p.CorrectOptionIDs) == 0 && p.Explanation == "" && p.ExplanationParseMode == "" && len(p.ExplanationEntities) == 0
	case "quiz":
		if len(p.CorrectOptionIDs) == 0 || (!p.AllowsMultipleAnswers && len(p.CorrectOptionIDs) != 1) {
			return false
		}
		last := -1
		for _, id := range p.CorrectOptionIDs {
			if id <= last || id >= len(p.Options) {
				return false
			}
			last = id
		}
		return !p.AllowAddingOptions
	default:
		return false
	}
}

// validPollContent checks the shared essential native poll payload, independent
// of the options supplied when sending or the origin of an incoming update.
func validPollContent(poll *models.Poll) bool {
	if poll == nil || !validMessageText(poll.ID) || !validBoundedText(poll.Question, 1, 300) ||
		len(poll.Options) == 0 || poll.TotalVoterCount < 0 ||
		(poll.Type != "regular" && poll.Type != "quiz") {
		return false
	}
	for _, option := range poll.Options {
		if !validBoundedText(option.Text, 1, 100) || option.VoterCount < 0 {
			return false
		}
	}
	return true
}

func validPollResult(poll *models.Poll, p bot.SendPollParams) bool {
	if !validPollContent(poll) || len(poll.Options) != len(p.Options) || poll.IsClosed != p.IsClosed ||
		poll.AllowsMultipleAnswers != p.AllowsMultipleAnswers {
		return false
	}
	kind := p.Type
	if kind == "" {
		kind = "regular"
	}
	anonymous := true
	if p.IsAnonymous != nil {
		anonymous = *p.IsAnonymous
	}
	if poll.Type != kind || poll.IsAnonymous != anonymous ||
		(p.QuestionParseMode == "" && poll.Question != p.Question) ||
		(p.DescriptionParseMode == "" && poll.Description != p.Description) ||
		(p.ExplanationParseMode == "" && poll.Explanation != p.Explanation) {
		return false
	}
	if kind == "quiz" && !slices.Equal(poll.CorrectOptionIDs, p.CorrectOptionIDs) {
		return false
	}
	if kind == "regular" && len(poll.CorrectOptionIDs) != 0 {
		return false
	}
	for i, option := range poll.Options {
		// With a parse mode, Telegram returns parsed text rather than markup.
		// Explicit entities do not change the supplied text.
		requested := p.Options[i]
		if requested.TextParseMode == "" && option.Text != requested.Text {
			return false
		}
	}
	return true
}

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

// SendGame sends an existing BotFather game to this chat.
func (c ChatClient) SendGame(ctx context.Context, p bot.SendGameParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.validMediaScope(p.ChatID, p.MessageThreadID, 0, p.ReplyMarkup, p.ReplyParameters) ||
		!validMessageText(p.GameShorName) || !specialKeyboard(p.ReplyMarkup, false) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendGame(ctx, &p)
	message, err := deliveredMessage(result, err, c.chatID, p.BusinessConnectionID)
	if err != nil {
		return nil, err
	}
	game := message.Game
	if game == nil || !validMessageText(game.Title) || !validMessageText(game.Description) || len(game.Photo) == 0 {
		return nil, badResult()
	}
	for _, photo := range game.Photo {
		if !validFileRef(photo.FileID) || !validFileRef(photo.FileUniqueID) {
			return nil, badResult()
		}
	}
	return message, nil
}
