package telegraph

import (
	"reflect"

	"github.com/go-telegram/bot/models"
)

const (
	maxRichGraphDepth = 256
	maxRichGraphNodes = 100000
)

// Walk the exported native DTO graph before invoking SDK JSON marshalers.
// A depth bound rejects cycles even when a custom marshaler restarts encoding;
// a node budget also bounds shared subtrees. No dynamic method dispatch.
func validRichGraph(value any) bool {
	remaining := maxRichGraphNodes
	return walkRichGraph(reflect.ValueOf(value), 0, &remaining)
}

func walkRichGraph(value reflect.Value, depth int, remaining *int) bool {
	if depth > maxRichGraphDepth || *remaining <= 0 {
		return false
	}
	*remaining = *remaining - 1
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface:
		return value.IsNil() || walkRichGraph(value.Elem(), depth+1, remaining)
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			if !walkRichGraph(value.Index(i), depth+1, remaining) {
				return false
			}
		}
	case reflect.Map:
		iter := value.MapRange()
		for iter.Next() {
			if !walkRichGraph(iter.Key(), depth+1, remaining) ||
				!walkRichGraph(iter.Value(), depth+1, remaining) {
				return false
			}
		}
	case reflect.Struct:
		if !validRichVariant(value.Interface()) {
			return false
		}
		for i := 0; i < value.NumField(); i++ {
			field := value.Type().Field(i)
			if !field.IsExported() || field.Tag.Get("json") == "-" {
				continue
			}
			if !walkRichGraph(value.Field(i), depth+1, remaining) {
				return false
			}
		}
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32,
		reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Uint64, reflect.Uintptr, reflect.Float32, reflect.Float64,
		reflect.Complex64, reflect.Complex128, reflect.String:
		return true
	case reflect.Invalid, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return false
	}
	return true
}

func validRichVariant(value any) bool {
	switch v := value.(type) {
	case models.RichText:
		return validRichTextVariant(v)
	case models.RichBlock:
		return validRichResultVariant(v)
	case models.RichBlockListItem:
		return v.Blocks != nil
	default:
		return true
	}
}
func validRichTextVariant(v models.RichText) bool {
	if v.Array != nil {
		return v.Type == "" && v.PlainText == ""
	}
	switch v.Type {
	case "":
		return true
	case models.RichTextTypeBold:
		return v.RichTextBold != nil
	case models.RichTextTypeItalic:
		return v.RichTextItalic != nil
	case models.RichTextTypeUnderline:
		return v.RichTextUnderline != nil
	case models.RichTextTypeStrikethrough:
		return v.RichTextStrikethrough != nil
	case models.RichTextTypeSpoiler:
		return v.RichTextSpoiler != nil
	case models.RichTextTypeDateTime:
		return v.RichTextDateTime != nil
	case models.RichTextTypeTextMention:
		return v.RichTextTextMention != nil && v.RichTextTextMention.User != nil && v.RichTextTextMention.User.ID > 0
	case models.RichTextTypeSubscript:
		return v.RichTextSubscript != nil
	case models.RichTextTypeSuperscript:
		return v.RichTextSuperscript != nil
	case models.RichTextTypeMarked:
		return v.RichTextMarked != nil
	case models.RichTextTypeCode:
		return v.RichTextCode != nil
	case models.RichTextTypeCustomEmoji:
		return v.RichTextCustomEmoji != nil && validMessageText(v.RichTextCustomEmoji.CustomEmojiID)
	case models.RichTextTypeMathematicalExpression:
		return v.RichTextMathematicalExpression != nil && validMessageText(v.RichTextMathematicalExpression.Expression)
	case models.RichTextTypeURL:
		return v.RichTextURL != nil && validMessageText(v.RichTextURL.URL)
	case models.RichTextTypeEmailAddress:
		return v.RichTextEmailAddress != nil && validMessageText(v.RichTextEmailAddress.EmailAddress)
	case models.RichTextTypePhoneNumber:
		return v.RichTextPhoneNumber != nil && validMessageText(v.RichTextPhoneNumber.PhoneNumber)
	case models.RichTextTypeBankCardNumber:
		return v.RichTextBankCardNumber != nil && validMessageText(v.RichTextBankCardNumber.BankCardNumber)
	case models.RichTextTypeTonAddress:
		return v.RichTextTonAddress != nil && validMessageText(v.RichTextTonAddress.Address)
	case models.RichTextTypeMention:
		return v.RichTextMention != nil && validMessageText(v.RichTextMention.Username)
	case models.RichTextTypeHashtag:
		return v.RichTextHashtag != nil && validMessageText(v.RichTextHashtag.Hashtag)
	case models.RichTextTypeCashtag:
		return v.RichTextCashtag != nil && validMessageText(v.RichTextCashtag.Cashtag)
	case models.RichTextTypeBotCommand:
		return v.RichTextBotCommand != nil && validMessageText(v.RichTextBotCommand.BotCommand)
	case models.RichTextTypeButton:
		return v.RichTextButton != nil
	case models.RichTextTypeAnchor:
		return v.RichTextAnchor != nil && validMessageText(v.RichTextAnchor.Name)
	case models.RichTextTypeAnchorLink:
		return v.RichTextAnchorLink != nil && validMessageText(v.RichTextAnchorLink.AnchorName)
	case models.RichTextTypeReference:
		return v.RichTextReference != nil && validMessageText(v.RichTextReference.Name)
	case models.RichTextTypeReferenceLink:
		return v.RichTextReferenceLink != nil && validMessageText(v.RichTextReferenceLink.ReferenceName)
	default:
		return false
	}
}
func validRichResultVariant(v models.RichBlock) bool {
	switch v.Type {
	case models.RichBlockTypeParagraph:
		return v.RichBlockParagraph != nil
	case models.RichBlockTypeSectionHeading:
		return v.RichBlockSectionHeading != nil
	case models.RichBlockTypePreformatted:
		return v.RichBlockPreformatted != nil
	case models.RichBlockTypeFooter:
		return v.RichBlockFooter != nil
	case models.RichBlockTypeDivider:
		return v.RichBlockDivider != nil
	case models.RichBlockTypeMathematicalExpression:
		return v.RichBlockMathematicalExpression != nil && validMessageText(v.RichBlockMathematicalExpression.Expression)
	case models.RichBlockTypeAnchor:
		return v.RichBlockAnchor != nil && validMessageText(v.RichBlockAnchor.Name)
	case models.RichBlockTypeList:
		return v.RichBlockList != nil && v.RichBlockList.Items != nil
	case models.RichBlockTypeBlockQuotation:
		return v.RichBlockBlockQuotation != nil && v.RichBlockBlockQuotation.Blocks != nil
	case models.RichBlockTypeExpandableBlockQuotation:
		return v.RichBlockExpandableBlockQuotation != nil && v.RichBlockExpandableBlockQuotation.Blocks != nil
	case models.RichBlockTypePullQuotation:
		return v.RichBlockPullQuotation != nil
	case models.RichBlockTypeCollage:
		return v.RichBlockCollage != nil && v.RichBlockCollage.Blocks != nil
	case models.RichBlockTypeSlideshow:
		return v.RichBlockSlideshow != nil && v.RichBlockSlideshow.Blocks != nil
	case models.RichBlockTypeTable:
		return v.RichBlockTable != nil && v.RichBlockTable.Cells != nil
	case models.RichBlockTypeDetails:
		return v.RichBlockDetails != nil && v.RichBlockDetails.Blocks != nil
	case models.RichBlockTypeMap:
		return v.RichBlockMap != nil && validRichMap(v.RichBlockMap)
	case models.RichBlockTypeButtons:
		return v.RichBlockButtons != nil && v.RichBlockButtons.Buttons != nil
	case models.RichBlockTypeAnimation:
		animation := v.RichBlockAnimation
		return animation != nil && validRichFileIdentity(animation.Animation.FileID, animation.Animation.FileUniqueID)
	case models.RichBlockTypeAudio:
		audio := v.RichBlockAudio
		return audio != nil && validRichFileIdentity(audio.Audio.FileID, audio.Audio.FileUniqueID)
	case models.RichBlockTypeDocument:
		document := v.RichBlockDocument
		return document != nil && validRichFileIdentity(document.Document.FileID, document.Document.FileUniqueID)
	case models.RichBlockTypePhoto:
		return v.RichBlockPhoto != nil && validRichPhotos(v.RichBlockPhoto.Photo)
	case models.RichBlockTypeVideo:
		video := v.RichBlockVideo
		return video != nil && validRichFileIdentity(video.Video.FileID, video.Video.FileUniqueID)
	case models.RichBlockTypeVoiceNote:
		voicenote := v.RichBlockVoiceNote
		return voicenote != nil && validRichFileIdentity(voicenote.VoiceNote.FileID, voicenote.VoiceNote.FileUniqueID)
	case models.RichBlockTypeThinking:
		return v.RichBlockThinking != nil
	default:
		return false
	}
}

// Require usable media identities without duplicating Telegram's file schema.
func validRichFileIdentity(id, uniqueID string) bool {
	return validFileRef(id) && validFileRef(uniqueID)
}

func validRichPhotos(photos []models.PhotoSize) bool {
	if len(photos) == 0 {
		return false
	}
	for _, photo := range photos {
		if !validRichFileIdentity(photo.FileID, photo.FileUniqueID) {
			return false
		}
	}
	return true
}

// Location is a value field in the SDK: absent coordinates and (0, 0) are
// indistinguishable after decoding. Do not reject valid zero coordinates.
func validRichMap(m *models.RichBlockMap) bool {
	return m.Width > 0 && m.Height > 0 && m.Zoom >= 0 &&
		validCoordinates(m.Location.Latitude, m.Location.Longitude)
}
