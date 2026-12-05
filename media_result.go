package telegraph

import "github.com/go-telegram/bot/models"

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
