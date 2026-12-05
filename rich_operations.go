package telegraph

import (
	"context"
	"encoding/json"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// SendRichMessage sends HTML, Markdown or native blocks to this chat. Media may
// reference existing files or URLs. The caller retains ownership of nested SDK
// data and must not mutate it during the call.
func (c ChatClient) SendRichMessage(ctx context.Context, p bot.SendRichMessageParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.acceptsChat(p.ChatID) || p.MessageThreadID < 0 || p.DirectMessagesTopicID < 0 ||
		(p.BusinessConnectionID != "" && !validText(p.BusinessConnectionID)) ||
		p.EphemeralMessageParameters != nil || !validReplyMarkup(p.ReplyMarkup, p.BusinessConnectionID != "") ||
		!validReplyParameters(p.ReplyParameters) || !validRichInput(ctx, p.RichMessage) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendRichMessage(ctx, &p)
	result, err = deliveredMessage(result, err, c.chatID, p.BusinessConnectionID)
	if err != nil {
		return nil, err
	}
	if result.RichMessage == nil || len(result.RichMessage.Blocks) == 0 || !validRichGraph(result.RichMessage.Blocks) {
		return nil, badResult()
	}
	return result, nil
}

func validRichInput(ctx context.Context, m models.InputRichMessage) bool {
	sources := 0
	for _, text := range []string{m.HTML, m.Markdown} {
		if text != "" {
			if !validMessageText(text) {
				return false
			}
			sources++
		}
	}
	if len(m.Blocks) != 0 {
		sources++
	}
	if sources != 1 || (len(m.Blocks) != 0 && len(m.Media) != 0) {
		return false
	}

	// Rich uploads are SDK-only. Reject their readers before SDK form building.
	budget := newUploadBudget(ctx)
	mediaIDs := make(map[string]struct{}, len(m.Media))
	for _, item := range m.Media {
		if _, exists := mediaIDs[item.ID]; exists || !validStartParameter(item.ID) || !validRichMediaReference(budget, item.Media) {
			return false
		}
		mediaIDs[item.ID] = struct{}{}
	}
	if !validRichGraph(m.Blocks) || !validRichBlockReferences(budget, m.Blocks, 0) {
		return false
	}
	// The SDK's native tagged unions validate the selected variant on marshal.
	_, err := json.Marshal(m)
	return err == nil
}

func validRichMediaReference(b *uploadBudget, media models.InputMedia) bool {
	if voice, ok := media.(*models.InputMediaVoiceNote); ok {
		return voice != nil && validFileRef(voice.Media) && nilIO(voice.MediaAttachment)
	}
	_, err := b.media(media, true)
	return err == nil
}

// Follow the SDK's attachment traversal and bound nesting before native encoding.
func validRichBlockReferences(b *uploadBudget, blocks []models.InputRichBlock, depth int) bool {
	if depth > 64 {
		return false
	}
	for _, block := range blocks {
		if !validRichBlockReference(b, block, depth+1) {
			return false
		}
	}
	return true
}

func validRichBlockReference(b *uploadBudget, block models.InputRichBlock, depth int) bool {
	switch block.Type {
	case models.RichBlockTypeAnimation:
		v := block.InputRichBlockAnimation
		return v != nil && validRichMediaReference(b, &v.Animation)
	case models.RichBlockTypeAudio:
		v := block.InputRichBlockAudio
		return v != nil && validRichMediaReference(b, &v.Audio)
	case models.RichBlockTypeDocument:
		v := block.InputRichBlockDocument
		return v != nil && validRichMediaReference(b, &v.Document)
	case models.RichBlockTypePhoto:
		v := block.InputRichBlockPhoto
		return v != nil && validRichMediaReference(b, &v.Photo)
	case models.RichBlockTypeVideo:
		v := block.InputRichBlockVideo
		return v != nil && validRichMediaReference(b, &v.Video)
	case models.RichBlockTypeVoiceNote:
		v := block.InputRichBlockVoiceNote
		return v != nil && validRichMediaReference(b, &v.VoiceNote)
	case models.RichBlockTypeList:
		v := block.InputRichBlockList
		if v == nil {
			return false
		}
		for _, item := range v.Items {
			if !validRichBlockReferences(b, item.Blocks, depth) {
				return false
			}
		}
	case models.RichBlockTypeBlockQuotation:
		v := block.InputRichBlockBlockQuotation
		return v != nil && validRichBlockReferences(b, v.Blocks, depth)
	case models.RichBlockTypeExpandableBlockQuotation:
		v := block.InputRichBlockExpandableBlockQuotation
		return v != nil && validRichBlockReferences(b, v.Blocks, depth)
	case models.RichBlockTypeDetails:
		v := block.InputRichBlockDetails
		return v != nil && validRichBlockReferences(b, v.Blocks, depth)
	case models.RichBlockTypeCollage:
		v := block.InputRichBlockCollage
		return v != nil && validRichBlockReferences(b, v.Blocks, depth)
	case models.RichBlockTypeSlideshow:
		v := block.InputRichBlockSlideshow
		return v != nil && validRichBlockReferences(b, v.Blocks, depth)
	case models.RichBlockTypeParagraph, models.RichBlockTypeSectionHeading,
		models.RichBlockTypePreformatted, models.RichBlockTypeFooter,
		models.RichBlockTypeDivider, models.RichBlockTypeMathematicalExpression,
		models.RichBlockTypeAnchor, models.RichBlockTypePullQuotation,
		models.RichBlockTypeTable, models.RichBlockTypeMap,
		models.RichBlockTypeButtons, models.RichBlockTypeThinking:
		return true
	default:
		return false
	}
	return true
}
