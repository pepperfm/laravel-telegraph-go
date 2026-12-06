package telegraph

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const richResponse = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"rich_message":{"blocks":[{"type":"paragraph","text":"Hello"}]}}}`
const businessFixture = "business-fixture"
const businessChatID int64 = 9007199254740993
const businessChat = "9007199254740993"

func registerRichBusinessParity(t *testing.T) {
	t.Run("api-send-rich-message", paritySendRichMessage)
	t.Run("api-read-business-message", parityReadBusinessMessage)
	t.Run("api-delete-business-messages", parityDeleteBusinessMessages)
	t.Run("business-context", parityBusinessContext)
}

func paritySendRichMessage(t *testing.T) {
	p := bot.SendRichMessageParams{RichMessage: models.InputRichMessage{HTML: "<p>Hello</p>"}}
	fields := map[string]string{"chat_id": parityChatID, "rich_message": `{"html":"<p>Hello</p>"}`}
	t.Run("html", func(t *testing.T) {
		c := parityWire(t, "sendRichMessage", fields, richResponse)
		msg, err := c.Chat(parityChatID).SendRichMessage(t.Context(), p)
		requireMessage(t, msg, err)
		if msg.RichMessage.Blocks[0].RichBlockParagraph.Text.PlainText != "Hello" || p.ChatID != nil {
			t.Fatal("wrong rich result or caller-owned params mutated")
		}
	})
	t.Run("errors", func(t *testing.T) {
		checkRichBusinessErrors(t, "sendRichMessage", fields, []string{fixtureMessage, `{"ok":true,"result":true}`}, func(ctx context.Context, c *Client) error {
			msg, err := c.Chat(parityChatID).SendRichMessage(ctx, p)
			if msg != nil {
				t.Error("failed rich send exposed a result")
			}
			return err
		})
	})
	t.Run("validation", func(t *testing.T) {
		c := noRichBusinessRequest(t)
		for _, params := range []bot.SendRichMessageParams{
			{},
			{ChatID: "@other", RichMessage: p.RichMessage},
			{BusinessConnectionID: "\x00", RichMessage: p.RichMessage},
			{MessageThreadID: -1, RichMessage: p.RichMessage},
			{RichMessage: models.InputRichMessage{HTML: "<p>Hello</p>", Markdown: "Hello"}},
			{RichMessage: models.InputRichMessage{Blocks: []models.InputRichBlock{{Type: models.RichBlockTypeParagraph}}}},
		} {
			_, err := c.Chat(parityChatID).SendRichMessage(t.Context(), params)
			requireInvalid(t, err)
		}
	})
}

func parityReadBusinessMessage(t *testing.T) {
	p := bot.ReadBusinessMessageParams{BusinessConnectionID: businessFixture, MessageID: 42}
	fields := map[string]string{"business_connection_id": businessFixture, "chat_id": businessChat, "message_id": "42"}
	t.Run("numeric scope", func(t *testing.T) {
		c := parityWire(t, "readBusinessMessage", fields, parityOK)
		if err := c.Chat(businessChat).ReadBusinessMessage(t.Context(), p); err != nil || p.ChatID != 0 {
			t.Fatal("read failed or caller-owned params mutated", err)
		}
	})
	t.Run("explicit matching numeric scope", func(t *testing.T) {
		c := parityWire(t, "readBusinessMessage", fields, parityOK)
		explicit := p
		explicit.ChatID = businessChatID
		if err := c.Chat(businessChat).ReadBusinessMessage(t.Context(), explicit); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("errors", func(t *testing.T) {
		checkRichBusinessErrors(t, "readBusinessMessage", fields, invalidBusinessResults(), func(ctx context.Context, c *Client) error {
			return c.Chat(businessChat).ReadBusinessMessage(ctx, p)
		})
	})
	t.Run("validation", func(t *testing.T) {
		c := noRichBusinessRequest(t)
		requireInvalid(t, c.Chat("@username").ReadBusinessMessage(t.Context(), p))
		requireInvalid(t, c.Chat(parityChatID).ReadBusinessMessage(t.Context(), p))
		chat := c.Chat(businessChat)
		for _, params := range []bot.ReadBusinessMessageParams{
			{BusinessConnectionID: businessFixture, ChatID: 123, MessageID: 42},
			{MessageID: 42},
			{BusinessConnectionID: businessFixture},
		} {
			requireInvalid(t, chat.ReadBusinessMessage(t.Context(), params))
		}
	})
}

func parityDeleteBusinessMessages(t *testing.T) {
	p := bot.DeleteBusinessMessagesParams{BusinessConnectionID: businessFixture, MessageIDs: []int{42, 43}}
	fields := map[string]string{"business_connection_id": businessFixture, "message_ids": "[42,43]"}
	t.Run("explicit IDs", func(t *testing.T) {
		c := parityWire(t, "deleteBusinessMessages", fields, parityOK)
		if err := c.DeleteBusinessMessages(t.Context(), p); err != nil || !slices.Equal(p.MessageIDs, []int{42, 43}) {
			t.Fatal("delete failed or caller-owned IDs mutated", err)
		}
	})
	t.Run("errors", func(t *testing.T) {
		checkRichBusinessErrors(t, "deleteBusinessMessages", fields, invalidBusinessResults(), func(ctx context.Context, c *Client) error {
			return c.DeleteBusinessMessages(ctx, p)
		})
	})
	t.Run("validation", func(t *testing.T) {
		c := noRichBusinessRequest(t)
		requireInvalid(t, c.DeleteBusinessMessages(t.Context(), bot.DeleteBusinessMessagesParams{MessageIDs: p.MessageIDs}))
		for _, ids := range [][]int{nil, {}, {42, 0}, {42, -1}, slices.Repeat([]int{42}, 101)} {
			requireInvalid(t, c.DeleteBusinessMessages(t.Context(), bot.DeleteBusinessMessagesParams{BusinessConnectionID: businessFixture, MessageIDs: ids}))
		}
	})
}

func parityBusinessContext(t *testing.T) {
	t.Run("explicit connection per send", func(t *testing.T) {
		for _, connection := range []string{"business-first", "business-second", ""} {
			fields := map[string]string{"chat_id": parityChatID, "text": "Hello"}
			result := fixtureMessage
			if connection != "" {
				fields["business_connection_id"] = connection
				result = strings.ReplaceAll(fixtureBusinessMessage, businessFixture, connection)
			}
			c := parityWire(t, "sendMessage", fields, result)
			msg, err := c.Chat(parityChatID).SendMessage(t.Context(), bot.SendMessageParams{Text: "Hello", BusinessConnectionID: connection})
			requireMessage(t, msg, err)
			if msg.BusinessConnectionID != connection {
				t.Fatal("wrong result connection")
			}
		}
	})
	t.Run("foreign connection rejected", func(t *testing.T) {
		c := parityWire(t, "sendMessage", map[string]string{
			"chat_id": parityChatID, "text": "Hello", "business_connection_id": "business-other",
		}, fixtureBusinessMessage)
		msg, err := c.Chat(parityChatID).SendMessage(t.Context(), bot.SendMessageParams{Text: "Hello", BusinessConnectionID: "business-other"})
		requireProtocol(t, err)
		if msg != nil {
			t.Fatal("foreign business result returned")
		}
	})
}

func invalidBusinessResults() []string {
	return []string{`{"ok":true,"result":false}`, `{"ok":true,"result":"true"}`, `{"ok":true,"result":null}`}
}

func noRichBusinessRequest(t *testing.T) *Client {
	t.Helper()
	return fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Error("unexpected HTTP request")
		w.WriteHeader(http.StatusBadRequest)
	})
}

func checkRichBusinessErrors(t *testing.T, method string, fields map[string]string, malformed []string, call func(context.Context, *Client) error) {
	t.Helper()
	t.Run("safe API error", func(t *testing.T) {
		c := parityWire(t, method, fields, `{"ok":false,"error_code":429,"description":"private upstream diagnostic","parameters":{"retry_after":17}}`)
		err := call(t.Context(), c)
		var de *DeliveryError
		if !errors.As(err, &de) || !errors.Is(err, bot.ErrorTooManyRequests) ||
			de.Kind != APIError || de.Code != 429 || de.RetryAfter != 17 || de.Unknown ||
			strings.Contains(err.Error(), "private upstream diagnostic") {
			t.Fatal("wrong API error classification or redaction")
		}
	})
	t.Run("protocol errors", func(t *testing.T) {
		for _, response := range malformed {
			c := parityWire(t, method, fields, response)
			requireProtocol(t, call(t.Context(), c))
		}
	})
	t.Run("canceled before delivery", func(t *testing.T) {
		c := noRichBusinessRequest(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := call(ctx, c)
		var de *DeliveryError
		if !errors.Is(err, context.Canceled) || !errors.As(err, &de) || de.Kind != CanceledError || de.Unknown {
			t.Fatal("wrong cancellation classification")
		}
	})
}

func TestRichContentSupported(t *testing.T) {
	t.Run("markdown options", func(t *testing.T) {
		p := bot.SendRichMessageParams{
			BusinessConnectionID: businessFixture, MessageThreadID: 7, DirectMessagesTopicID: 9,
			DisableNotification: true, ProtectContent: true, AllowPaidBroadcast: true, MessageEffectID: "effect",
			SuggestedPostParameters: &models.SuggestedPostParameters{Price: &models.SuggestedPostPrice{Currency: "XTR", Amount: 10}, SendDate: 1800000000},
			RichMessage:             models.InputRichMessage{Markdown: "**Hello**", SkipEntityDetection: true, IsRTL: true},
		}
		fields := map[string]string{
			"chat_id": parityChatID, "business_connection_id": businessFixture, "message_thread_id": "7", "direct_messages_topic_id": "9",
			"disable_notification": "true", "protect_content": "true", "allow_paid_broadcast": "true", "message_effect_id": "effect",
			"suggested_post_parameters": `{"price":{"currency":"XTR","amount":10},"send_date":1800000000}`,
			"rich_message":              `{"markdown":"**Hello**","skip_entity_detection":true,"is_rtl":true}`,
		}
		response := strings.Replace(richResponse, `"date":1`, `"date":1,"business_connection_id":"business-fixture"`, 1)
		c := parityWire(t, "sendRichMessage", fields, response)
		msg, err := c.Chat(parityChatID).SendRichMessage(t.Context(), p)
		requireMessage(t, msg, err)
		if msg.BusinessConnectionID != businessFixture {
			t.Fatal("wrong rich result business connection")
		}
	})
	t.Run("native structured blocks", func(t *testing.T) {
		const blocks = `[{"type":"details","summary":"Summary","is_open":true,"blocks":[{"type":"paragraph","text":["Hello ",{"type":"bold","text":"world"}]},{"type":"photo","photo":{"type":"photo","media":"file-id"}}]}]`
		var p bot.SendRichMessageParams
		if err := json.Unmarshal([]byte(blocks), &p.RichMessage.Blocks); err != nil {
			t.Fatal(err)
		}
		p.ReplyParameters = &models.ReplyParameters{MessageID: 11}
		p.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Open", URL: "https://example.com"}}}}
		c := parityWire(t, "sendRichMessage", map[string]string{
			"chat_id": parityChatID, "rich_message": `{"blocks":` + blocks + `}`,
			"reply_parameters": `{"message_id":11}`, "reply_markup": `{"inline_keyboard":[[{"text":"Open","url":"https://example.com"}]]}`,
		}, richResponse)
		msg, err := c.Chat(parityChatID).SendRichMessage(t.Context(), p)
		requireMessage(t, msg, err)
	})
	t.Run("rich result SDK gap", verifyRichListValueGap)
}

func verifyRichListValueGap(t *testing.T) {
	cases := []struct{ name, field string }{{"absent", ""}, {"explicit zero", `,"value":0`}}
	var encodings []string
	for _, tc := range cases {
		result := strings.Replace(richResponse, `{"type":"paragraph","text":"Hello"}`, `{"type":"list","items":[{"label":"0","blocks":[{"type":"paragraph","text":"Hello"}]`+tc.field+`}]}`, 1)
		c := parityWire(t, "sendRichMessage", map[string]string{"chat_id": parityChatID, "rich_message": `{"html":"<ol start=\"0\"><li>Hello</li></ol>"}`}, result)
		msg, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{RichMessage: models.InputRichMessage{HTML: `<ol start="0"><li>Hello</li></ol>`}})
		requireMessage(t, msg, err)
		item := msg.RichMessage.Blocks[0].RichBlockList.Items[0]
		encoded, err := json.Marshal(item)
		if err != nil || item.Value != 0 || item.Label != "0" || strings.Contains(string(encoded), `"value"`) {
			t.Fatalf("pinned SDK gap changed for %s", tc.name)
		}
		encodings = append(encodings, string(encoded))
	}
	if encodings[0] != encodings[1] {
		t.Fatal("pinned SDK now distinguishes list value presence")
	}
}

func TestRichResultVariants(t *testing.T) {
	// The pinned PHP factories cover 21 block tags and 25 tagged text types
	// alongside plain text and sequences. Keep representative fields for each.
	const texts = `["Plain ",
		{"type":"bold","text":{"type":"italic","text":"nested"}},
		{"type":"underline","text":"text"},
		{"type":"strikethrough","text":"text"},
		{"type":"spoiler","text":"text"},
		{"type":"date_time","text":"Date","unix_time":1800000000,"date_time_format":"D"},
		{"type":"text_mention","text":"Person","user":{"id":9007199254740993,"is_bot":false,"first_name":"Example"}},
		{"type":"subscript","text":"2"},
		{"type":"superscript","text":"2"},
		{"type":"marked","text":"text"},
		{"type":"code","text":"x"},
		{"type":"custom_emoji","custom_emoji_id":"123","alternative_text":"⭐"},
		{"type":"mathematical_expression","expression":"x^2"},
		{"type":"url","text":"Example","url":"https://example.com"},
		{"type":"email_address","text":"Email","email_address":"example@example.com"},
		{"type":"phone_number","text":"Phone","phone_number":"+12025550123"},
		{"type":"bank_card_number","text":"Card","bank_card_number":"0000"},
		{"type":"mention","text":"Example","username":"example"},
		{"type":"hashtag","text":"Example","hashtag":"example"},
		{"type":"cashtag","text":"Example","cashtag":"EXAMPLE"},
		{"type":"bot_command","text":"Start","bot_command":"/start"},
		{"type":"anchor","name":"section"},
		{"type":"anchor_link","text":"Section","anchor_name":"section"},
		{"type":"reference","text":"Source","name":"source"},
		{"type":"reference_link","text":"Source","reference_name":"source"}]`
	const paragraph = `{"type":"paragraph","text":"Plain"}`
	const photo = `{"type":"photo","photo":[{"file_id":"photo","file_unique_id":"p","width":10,"height":10,"file_size":128}],"has_spoiler":true,"caption":{"text":"Photo","credit":"Author"}}`
	const blocks = `[{"type":"paragraph","text":` + texts + `},
		{"type":"heading","text":"Heading","size":2},
		{"type":"pre","text":"x","language":"go"},
		{"type":"footer","text":"Footer"},
		{"type":"divider"},
		{"type":"mathematical_expression","expression":"x^2"},
		{"type":"anchor","name":"section"},
		{"type":"list","items":[{"label":"3","blocks":[` + paragraph + `],"has_checkbox":true,"is_checked":true,"value":3,"type":"1"}]},
		{"type":"blockquote","blocks":[` + paragraph + `],"credit":"Author"},
		{"type":"pullquote","text":"Quote","credit":"Author"},
		{"type":"collage","blocks":[` + photo + `],"caption":{"text":"Collage"}},
		{"type":"slideshow","blocks":[` + photo + `],"caption":{"text":"Slideshow"}},
		{"type":"table","cells":[[{"text":"Header","is_header":true,"colspan":2,"rowspan":2,"align":"center","valign":"middle"}]],"is_bordered":true,"is_striped":true,"caption":"Table"},
		{"type":"details","summary":"Summary","blocks":[` + paragraph + `],"is_open":true},
		{"type":"map","location":{"latitude":1.5,"longitude":2.5},"zoom":7,"width":200,"height":100,"caption":{"text":"Map"}},
		{"type":"animation","animation":{"file_id":"animation","file_unique_id":"an","width":10,"height":10,"duration":2},"has_spoiler":true,"caption":{"text":"Animation"}},
		{"type":"audio","audio":{"file_id":"audio","file_unique_id":"a","duration":2},"caption":{"text":"Audio"}},
		` + photo + `,
		{"type":"video","video":{"file_id":"video","file_unique_id":"v","width":10,"height":10,"duration":2},"has_spoiler":true,"caption":{"text":"Video"}},
		{"type":"voice_note","voice_note":{"file_id":"voice","file_unique_id":"vn","duration":2},"caption":{"text":"Voice"}},
		{"type":"thinking","text":"Thinking"}]`
	const rich = `{"blocks":` + blocks + `,"is_rtl":true}`
	result := strings.Replace(richResponse, `{"blocks":[{"type":"paragraph","text":"Hello"}]}`, rich, 1)
	c := parityWire(t, "sendRichMessage", map[string]string{"chat_id": parityChatID, "rich_message": `{"markdown":"Example"}`}, result)
	msg, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{RichMessage: models.InputRichMessage{Markdown: "Example"}})
	requireMessage(t, msg, err)
	payload, err := json.Marshal(msg.RichMessage)
	if err != nil || !equalWireJSON(string(payload), rich) {
		t.Fatalf("rich response mismatch: %v\nactual: %s\nexpected: %s", err, payload, rich)
	}
}

func TestRichMediaReferences(t *testing.T) {
	t.Run("HTML media reference", func(t *testing.T) {
		c := parityWire(t, "sendRichMessage", map[string]string{
			"chat_id": parityChatID, "rich_message": `{"html":"<img src=\"tg://photo?id=image\">","media":[{"id":"image","media":{"type":"photo","media":"file-id"}}]}`,
		}, richResponse)
		msg, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{
			RichMessage: models.InputRichMessage{HTML: `<img src="tg://photo?id=image">`, Media: []models.InputRichMessageMedia{
				{ID: "image", Media: &models.InputMediaPhoto{Media: "file-id"}},
			}},
		})
		requireMessage(t, msg, err)
	})
	t.Run("nested upload rejected before read", func(t *testing.T) {
		reader := strings.NewReader("synthetic image")
		media := models.InputMediaPhoto{Media: "attach://photo", MediaAttachment: reader}
		c := noRichBusinessRequest(t)
		_, err := c.Chat(parityChatID).SendRichMessage(t.Context(), bot.SendRichMessageParams{
			RichMessage: models.InputRichMessage{Blocks: []models.InputRichBlock{{
				Type: models.RichBlockTypeDetails,
				InputRichBlockDetails: &models.InputRichBlockDetails{Blocks: []models.InputRichBlock{{
					Type: models.RichBlockTypePhoto, InputRichBlockPhoto: &models.InputRichBlockPhoto{Photo: media},
				}}},
			}}},
		})
		requireInvalid(t, err)
		if reader.Len() != len("synthetic image") {
			t.Fatal("unsupported upload reader consumed")
		}
	})
}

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
