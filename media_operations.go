package telegraph

import (
	"context"
	"math"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func (c ChatClient) validMediaScope(chatID any, threadID, directTopicID int, markup models.ReplyMarkup, reply *models.ReplyParameters) bool {
	return c.acceptsChat(chatID) && threadID >= 0 && directTopicID >= 0 &&
		validReplyMarkup(markup, false) && validReplyParameters(reply)
}

func validCoordinates(lat, lon float64) bool {
	return !math.IsNaN(lat) && !math.IsNaN(lon) && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

// mediaContext includes SDK's synchronous attachment preparation in the deadline.
func (c *Client) mediaContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, c.http.Timeout)
}

// SendPhoto sends native SDK parameters to this chat.
func (c ChatClient) SendPhoto(ctx context.Context, p bot.SendPhotoParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	var err error
	p.Photo, err = budget.inputFile(p.Photo, true, false, false)
	if err != nil {
		return nil, err
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendPhoto(ctx, &p)
	if err != nil {
		return nil, budget.delivery(err)
	}
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "photo")
}

// SendAnimation sends native SDK parameters to this chat.
func (c ChatClient) SendAnimation(ctx context.Context, p bot.SendAnimationParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	var err error
	p.Animation, err = budget.inputFile(p.Animation, true, false, false)
	if err != nil {
		return nil, err
	}
	p.Thumbnail, err = budget.inputFile(p.Thumbnail, false, false, false)
	if err != nil {
		return nil, err
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendAnimation(ctx, &p)
	if err != nil {
		return nil, budget.delivery(err)
	}
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "animation")
}

// SendVoice sends native SDK parameters to this chat.
func (c ChatClient) SendVoice(ctx context.Context, p bot.SendVoiceParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	var err error
	p.Voice, err = budget.inputFile(p.Voice, true, false, false)
	if err != nil {
		return nil, err
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendVoice(ctx, &p)
	if err != nil {
		return nil, budget.delivery(err)
	}
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "voice")
}

// SendDocument sends native SDK parameters to this chat.
func (c ChatClient) SendDocument(ctx context.Context, p bot.SendDocumentParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	var err error
	p.Document, err = budget.inputFile(p.Document, true, false, false)
	if err != nil {
		return nil, err
	}
	p.Thumbnail, err = budget.inputFile(p.Thumbnail, false, false, false)
	if err != nil {
		return nil, err
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendDocument(ctx, &p)
	if err != nil {
		return nil, budget.delivery(err)
	}
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "document")
}

// SendVideo sends native SDK parameters to this chat.
func (c ChatClient) SendVideo(ctx context.Context, p bot.SendVideoParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	var err error
	p.Video, err = budget.inputFile(p.Video, true, false, false)
	if err != nil {
		return nil, err
	}
	p.Thumbnail, err = budget.inputFile(p.Thumbnail, false, false, false)
	if err != nil {
		return nil, err
	}
	p.Cover, err = budget.inputFile(p.Cover, false, false, false)
	if err != nil {
		return nil, err
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendVideo(ctx, &p)
	if err != nil {
		return nil, budget.delivery(err)
	}
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "video")
}

// SendVideoNote sends native SDK parameters to this chat.
func (c ChatClient) SendVideoNote(ctx context.Context, p bot.SendVideoNoteParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	var err error
	p.VideoNote, err = budget.inputFile(p.VideoNote, true, false, false)
	if err != nil {
		return nil, err
	}
	p.Thumbnail, err = budget.inputFile(p.Thumbnail, false, false, false)
	if err != nil {
		return nil, err
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendVideoNote(ctx, &p)
	if err != nil {
		return nil, budget.delivery(err)
	}
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "video_note")
}

// SendAudio sends native SDK parameters to this chat.
func (c ChatClient) SendAudio(ctx context.Context, p bot.SendAudioParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	var err error
	p.Audio, err = budget.inputFile(p.Audio, true, false, false)
	if err != nil {
		return nil, err
	}
	p.Thumbnail, err = budget.inputFile(p.Thumbnail, false, false, false)
	if err != nil {
		return nil, err
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendAudio(ctx, &p)
	if err != nil {
		return nil, budget.delivery(err)
	}
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "audio")
}

// SendSticker sends native SDK parameters to this chat.
func (c ChatClient) SendSticker(ctx context.Context, p bot.SendStickerParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	var err error
	p.Sticker, err = budget.inputFile(p.Sticker, true, false, false)
	if err != nil {
		return nil, err
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendSticker(ctx, &p)
	if err != nil {
		return nil, budget.delivery(err)
	}
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "sticker")
}

// SendLocation sends native SDK parameters to this chat.
func (c ChatClient) SendLocation(ctx context.Context, p bot.SendLocationParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	if !validCoordinates(p.Latitude, p.Longitude) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendLocation(ctx, &p)
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "location")
}

// SendVenue sends native SDK parameters to this chat.
func (c ChatClient) SendVenue(ctx context.Context, p bot.SendVenueParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	if !validCoordinates(p.Latitude, p.Longitude) {
		return nil, invalidDelivery()
	}
	if !validMessageText(p.Title) || !validMessageText(p.Address) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendVenue(ctx, &p)
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "venue")
}

// SendContact sends native SDK parameters to this chat.
func (c ChatClient) SendContact(ctx context.Context, p bot.SendContactParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.EphemeralMessageParameters != nil || !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	if !validMessageText(p.PhoneNumber) || !validMessageText(p.FirstName) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendContact(ctx, &p)
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "contact")
}

// SendDice sends native SDK parameters to this chat.
func (c ChatClient) SendDice(ctx context.Context, p bot.SendDiceParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, p.ReplyMarkup, p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendDice(ctx, &p)
	return deliveredMedia(result, err, c.chatID, p.BusinessConnectionID, "dice")
}

// SendMediaGroup sends an album of 2–10 native SDK media items.
// All uploads share a single attachment budget.
func (c ChatClient) SendMediaGroup(ctx context.Context, p bot.SendMediaGroupParams) ([]*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.validMediaScope(p.ChatID, p.MessageThreadID, p.DirectMessagesTopicID, nil, p.ReplyParameters) || len(p.Media) < 2 || len(p.Media) > 10 {
		return nil, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	items := make([]models.InputMedia, len(p.Media))
	// Telegram allows photo/video groups or homogeneous audio/document groups.
	kind := albumKind(p.Media[0])
	if kind == "" {
		return nil, invalidDelivery()
	}
	for i, m := range p.Media {
		if albumKind(m) != kind {
			return nil, invalidDelivery()
		}
		item, err := budget.media(m, false)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	p.ChatID = c.chatID
	p.Media = items
	result, err := c.client.sdk.SendMediaGroup(ctx, &p)
	if err != nil {
		return nil, budget.delivery(err)
	}
	if len(result) != len(items) {
		return nil, badResult()
	}
	seen := make(map[int]struct{}, len(result))
	var groupID string
	for i, m := range result {
		if !matchesMessageScope(m, c.chatID, p.BusinessConnectionID) ||
			!validMediaResult(m, inputMediaKind(items[i])) || !validMessageText(m.MediaGroupID) {
			return nil, badResult()
		}
		if i == 0 {
			groupID = m.MediaGroupID
		} else if m.MediaGroupID != groupID {
			return nil, badResult()
		}
		if _, ok := seen[m.ID]; ok {
			return nil, badResult()
		}
		seen[m.ID] = struct{}{}
	}
	return result, nil
}

func albumKind(m models.InputMedia) string {
	switch m.(type) {
	case *models.InputMediaPhoto, *models.InputMediaVideo:
		return "visual"
	case *models.InputMediaAudio:
		return "audio"
	case *models.InputMediaDocument:
		return "document"
	default:
		return ""
	}
}

func validCaption(s string) bool {
	return s == "" || validMessageText(s)
}

func (c ChatClient) validMediaEdit(chatID any, messageID int, inlineID string, markup models.ReplyMarkup) bool {
	return c.acceptsChat(chatID) && messageID > 0 && inlineID == "" && validReplyMarkup(markup, true)
}

func validInlineMediaEdit(chatID any, messageID int, inlineID, businessID string, markup models.ReplyMarkup) bool {
	return chatID == nil && messageID == 0 && businessID == "" && validText(inlineID) && validReplyMarkup(markup, true)
}

// EditMessageCaption edits or clears a chat message caption.
func (c ChatClient) EditMessageCaption(ctx context.Context, p bot.EditMessageCaptionParams) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if !c.validMediaEdit(p.ChatID, p.MessageID, p.InlineMessageID, p.ReplyMarkup) || !validCaption(p.Caption) {
		return EditResult{}, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.EditMessageCaption(ctx, &p)
	return edited(result, err, false, p.MessageID, c.chatID, p.BusinessConnectionID)
}

// EditInlineMessageCaption edits or clears an inline message caption.
func (c *Client) EditInlineMessageCaption(ctx context.Context, p bot.EditMessageCaptionParams) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if !validInlineMediaEdit(p.ChatID, p.MessageID, p.InlineMessageID, p.BusinessConnectionID, p.ReplyMarkup) || !validCaption(p.Caption) {
		return EditResult{}, invalidDelivery()
	}
	result, err := c.sdk.EditMessageCaption(ctx, &p)
	return edited(result, err, true, 0, "", "")
}

// EditMessageMedia replaces media in a chat message using native SDK types.
func (c ChatClient) EditMessageMedia(ctx context.Context, p bot.EditMessageMediaParams) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if !c.validMediaEdit(p.ChatID, p.MessageID, p.InlineMessageID, p.ReplyMarkup) {
		return EditResult{}, invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	media, err := budget.media(p.Media, false)
	if err != nil {
		return EditResult{}, err
	}
	p.ChatID = c.chatID
	p.Media = media
	result, err := c.client.sdk.EditMessageMedia(ctx, &p)
	if err != nil {
		return EditResult{}, budget.delivery(err)
	}
	edit, err := edited(result, nil, false, p.MessageID, c.chatID, p.BusinessConnectionID)
	if err != nil {
		return EditResult{}, err
	}
	if !validMediaResult(edit.Message, inputMediaKind(media)) {
		return EditResult{}, badResult()
	}
	return edit, nil
}

// EditInlineMessageMedia replaces inline media with a file ID or URL.
// Telegram does not accept uploads for inline edits.
func (c *Client) EditInlineMessageMedia(ctx context.Context, p bot.EditMessageMediaParams) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if !validInlineMediaEdit(p.ChatID, p.MessageID, p.InlineMessageID, p.BusinessConnectionID, p.ReplyMarkup) {
		return EditResult{}, invalidDelivery()
	}
	ctx, cancel := c.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	media, err := budget.media(p.Media, true)
	if err != nil {
		return EditResult{}, err
	}
	p.Media = media
	result, err := c.sdk.EditMessageMedia(ctx, &p)
	if err != nil {
		return EditResult{}, budget.delivery(err)
	}
	return edited(result, nil, true, 0, "", "")
}

// Check the expected result variant, not every Telegram model field.
func deliveredMedia(result *models.Message, err error, target, businessID, kind string) (*models.Message, error) {
	message, err := deliveredMessage(result, err, target, businessID)
	if err != nil {
		return nil, err
	}
	if !validMediaResult(message, kind) {
		return nil, badResult()
	}
	return message, nil
}

func inputMediaKind(media models.InputMedia) string {
	switch media.(type) {
	case *models.InputMediaPhoto:
		return "photo"
	case *models.InputMediaVideo:
		return "video"
	case *models.InputMediaAnimation:
		return "animation"
	case *models.InputMediaAudio:
		return "audio"
	case *models.InputMediaDocument:
		return "document"
	default:
		return ""
	}
}

func validMediaResult(m *models.Message, kind string) bool {
	if m == nil {
		return false
	}
	switch kind {
	case "photo":
		if len(m.Photo) == 0 {
			return false
		}
		for _, p := range m.Photo {
			if !validFileRef(p.FileID) || !validFileRef(p.FileUniqueID) {
				return false
			}
		}
		return true
	case "video":
		return m.Video != nil && validFileRef(m.Video.FileID) && validFileRef(m.Video.FileUniqueID)
	case "animation":
		return m.Animation != nil && validFileRef(m.Animation.FileID) && validFileRef(m.Animation.FileUniqueID)
	case "audio":
		return m.Audio != nil && validFileRef(m.Audio.FileID) && validFileRef(m.Audio.FileUniqueID)
	case "document":
		return m.Document != nil && validFileRef(m.Document.FileID) && validFileRef(m.Document.FileUniqueID)
	case "voice":
		return m.Voice != nil && validFileRef(m.Voice.FileID) && validFileRef(m.Voice.FileUniqueID)
	case "video_note":
		return m.VideoNote != nil && validFileRef(m.VideoNote.FileID) && validFileRef(m.VideoNote.FileUniqueID)
	case "sticker":
		return m.Sticker != nil && validFileRef(m.Sticker.FileID) && validFileRef(m.Sticker.FileUniqueID)
	case "location":
		return m.Location != nil && validCoordinates(m.Location.Latitude, m.Location.Longitude)
	case "venue":
		return m.Venue != nil && validMessageText(m.Venue.Title) && validMessageText(m.Venue.Address) && validCoordinates(m.Venue.Location.Latitude, m.Venue.Location.Longitude)
	case "contact":
		return m.Contact != nil && validMessageText(m.Contact.PhoneNumber) && validMessageText(m.Contact.FirstName)
	case "dice":
		return m.Dice != nil && validMessageText(m.Dice.Emoji) && m.Dice.Value > 0
	default:
		return false
	}
}
