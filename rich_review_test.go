package telegraph

import (
	"strings"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func richParagraphInput(text models.RichText) models.InputRichMessage {
	return models.InputRichMessage{Blocks: []models.InputRichBlock{{
		Type:                    models.RichBlockTypeParagraph,
		InputRichBlockParagraph: &models.InputRichBlockParagraph{Text: text},
	}}}
}

func TestRichReviewDepth(t *testing.T) {
	text := models.RichText{PlainText: "leaf"}
	for range 100 {
		text = models.RichText{Type: models.RichTextTypeBold, RichTextBold: &models.RichTextBold{Text: text}}
	}
	c := noRichBusinessRequest(t)
	_, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{RichMessage: richParagraphInput(text)})
	requireInvalid(t, err)
}

func TestRichReviewMalformedResult(t *testing.T) {
	for _, tc := range []struct{ name, block string }{
		{"unknown block", `{"type":"future_block","text":"content"}`},
		{"unknown text", `{"type":"paragraph","text":{"type":"future_text","text":"content"}}`},
		{"nested unknown block", `{"type":"details","summary":"Details","blocks":[{"type":"future_block"}]}`},
		{"nested unknown text", `{"type":"paragraph","text":[{"type":"bold","text":{"type":"future_text"}}]}`},

		{"missing photo", `{"type":"photo"}`},
		{"missing photo identity", `{"type":"photo","photo":[{"width":10,"height":10}]}`},
		{"missing mentioned user", `{"type":"paragraph","text":{"type":"text_mention","text":"Example"}}`},
		{"missing link address", `{"type":"paragraph","text":{"type":"url","text":"Example"}}`},
		{"missing animation", `{"type":"animation"}`},
		{"missing video", `{"type":"video"}`},
		{"missing audio", `{"type":"audio"}`},
		{"missing document", `{"type":"document"}`},
		{"missing voice", `{"type":"voice_note"}`},
		{"missing map location", `{"type":"map"}`},
		{"missing anchor name", `{"type":"anchor"}`},

		{"missing emoji identity", `{"type":"paragraph","text":{"type":"custom_emoji","alternative_text":"x"}}`},
		{"missing expression", `{"type":"mathematical_expression"}`},
		{"missing reference name", `{"type":"paragraph","text":{"type":"reference_link","text":"Example"}}`},
		{"zero user identity", `{"type":"paragraph","text":{"type":"text_mention","text":"Example","user":{"id":0,"first_name":"Example"}}}`},
		{"invalid coordinates", `{"type":"map","location":{"latitude":91,"longitude":0},"width":200,"height":100,"zoom":7}`},

		{"missing list items", `{"type":"list"}`},
		{"missing list item blocks", `{"type":"list","items":[{"label":"1"}]}`},
		{"missing quote blocks", `{"type":"blockquote"}`},
		{"missing collage blocks", `{"type":"collage"}`},
		{"missing slideshow blocks", `{"type":"slideshow"}`},
		{"missing table cells", `{"type":"table"}`},
		{"missing details blocks", `{"type":"details","summary":"Details"}`},
		{"missing buttons", `{"type":"buttons"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := strings.Replace(richResponse, `{"type":"paragraph","text":"Hello"}`, tc.block, 1)
			c := parityWire(t, "sendRichMessage", map[string]string{
				"chat_id": parityChatID, "rich_message": `{"html":"<p>Hello</p>"}`,
			}, response)
			msg, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{
				RichMessage: models.InputRichMessage{HTML: "<p>Hello</p>"},
			})
			requireProtocol(t, err)
			if msg != nil {
				t.Fatal("malformed rich response exposed a message")
			}
		})
	}
}

func TestRichReviewCycle(t *testing.T) {
	bold := &models.RichTextBold{}
	bold.Text = models.RichText{Type: models.RichTextTypeBold, RichTextBold: bold}
	array := make([]models.RichText, 1)
	array[0] = models.RichText{Array: array}
	for _, text := range []models.RichText{bold.Text, array[0]} {
		c := noRichBusinessRequest(t)
		_, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{RichMessage: richParagraphInput(text)})
		requireInvalid(t, err)
	}
}

func TestRichReviewSharedSubtree(t *testing.T) {
	bold := &models.RichTextBold{Text: models.RichText{PlainText: "shared"}}
	text := models.RichText{Type: models.RichTextTypeBold, RichTextBold: bold}
	c := parityWire(t, "sendRichMessage", map[string]string{
		"chat_id":      parityChatID,
		"rich_message": `{"blocks":[{"type":"paragraph","text":[{"type":"bold","text":"shared"},{"type":"bold","text":"shared"}]}]}`,
	}, richResponse)
	msg, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{
		RichMessage: richParagraphInput(models.RichText{Array: []models.RichText{text, text}}),
	})
	requireMessage(t, msg, err)
}

func TestRichReviewGraphBudget(t *testing.T) {
	text := models.RichText{PlainText: "leaf"}
	for range 18 {
		text = models.RichText{Array: []models.RichText{text, text}}
	}
	c := noRichBusinessRequest(t)
	_, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{RichMessage: richParagraphInput(text)})
	requireInvalid(t, err)
}

func TestRichReviewInvalidInputTag(t *testing.T) {
	for _, text := range []models.RichText{
		{Type: models.RichTextType("future_text")},
		{Type: models.RichTextTypeBold},
		{Type: models.RichTextTypeBold, Array: []models.RichText{{PlainText: "ambiguous"}}},
	} {
		c := noRichBusinessRequest(t)
		_, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{RichMessage: richParagraphInput(text)})
		requireInvalid(t, err)
	}
}

func TestRichReviewRequiredPayloadPositive(t *testing.T) {
	for _, block := range []string{
		`{"type":"list","items":[]}`,
		`{"type":"list","items":[{"label":"1","blocks":[]}]}`,
		`{"type":"details","summary":"Details","blocks":[]}`,
		`{"type":"table","cells":[]}`,
		`{"type":"map","location":{"latitude":0,"longitude":0},"width":200,"height":100,"zoom":7}`,
		`{"type":"photo","photo":[{"file_id":"fixture","file_unique_id":"unique","width":10,"height":10}]}`,
		`{"type":"paragraph","text":{"type":"text_mention","text":"Example","user":{"id":1,"first_name":"Example"}}}`,
		`{"type":"paragraph","text":{"type":"url","text":"Example","url":"https://example.com"}}`,
		`{"type":"divider"}`,
		`{"type":"paragraph","text":""}`,
	} {
		response := strings.Replace(richResponse, `{"type":"paragraph","text":"Hello"}`, block, 1)
		c := parityWire(t, "sendRichMessage", map[string]string{
			"chat_id": parityChatID, "rich_message": `{"html":"<p>Hello</p>"}`,
		}, response)
		msg, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{
			RichMessage: models.InputRichMessage{HTML: "<p>Hello</p>"},
		})
		requireMessage(t, msg, err)
	}
}
