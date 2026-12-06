package telegraph

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const parityChatID = "-9007199254740993"
const parityOK = `{"ok":true,"result":true}`
const fixtureBusinessMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"business_connection_id":"business-fixture"}}`

// parityWire checks the exact endpoint, multipart fields and request count.
// Requests use fixtureClient's isolated loopback transport.
func parityWire(t *testing.T, method string, fields map[string]string, response string) *Client {
	t.Helper()
	return parityMultipart(t, method, fields, nil, response)
}

type expectedUpload struct {
	filename, contents string
}

func parityMultipart(t *testing.T, method string, fields map[string]string, files map[string]expectedUpload, response string) *Client {
	t.Helper()
	var calls atomic.Int32
	client := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/"+method) {
			t.Error("unexpected HTTP method or endpoint")
		}
		// SDK methods without parameters may use an empty POST instead of multipart.
		if len(fields) == 0 && len(files) == 0 && r.Header.Get("Content-Type") == "" {
			data, err := io.ReadAll(io.LimitReader(r.Body, 1))
			if err != nil || len(data) != 0 || r.URL.RawQuery != "" {
				t.Error("unexpected parameterless request body or query")
			}
			reply(t, w, http.StatusOK, response)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error("multipart parse failed")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(r.MultipartForm.Value) != len(fields) {
			t.Errorf("wrong field count: got %d, want %d", len(r.MultipartForm.Value), len(fields))
		}
		for key, want := range fields {
			vals := r.MultipartForm.Value[key]
			if len(vals) != 1 {
				t.Errorf("field %s missing or repeated", key)
				continue
			}
			if strings.HasPrefix(want, "{") || strings.HasPrefix(want, "[") {
				if !equalWireJSON(vals[0], want) {
					t.Errorf("field %s JSON mismatch", key)
				}
			} else if vals[0] != want {
				t.Errorf("field %s mismatch", key)
			}
		}
		if len(r.MultipartForm.File) != len(files) {
			t.Errorf("wrong file field count: %d", len(r.MultipartForm.File))
		}
		for key, want := range files {
			headers := r.MultipartForm.File[key]
			if len(headers) != 1 || headers[0].Filename != want.filename {
				t.Errorf("invalid file part %s", key)
				continue
			}
			f, err := headers[0].Open()
			if err != nil {
				t.Errorf("file part %s open failed", key)
				continue
			}
			data, err := io.ReadAll(io.LimitReader(f, int64(len(want.contents)+1)))
			closeErr := f.Close()
			if err != nil || closeErr != nil || string(data) != want.contents {
				t.Errorf("file part %s contents mismatch", key)
			}
		}
		if err := r.MultipartForm.RemoveAll(); err != nil {
			t.Error("multipart cleanup failed")
		}
		reply(t, w, http.StatusOK, response)
	})
	t.Cleanup(func() {
		if calls.Load() != 1 {
			t.Errorf("request count = %d, want 1", calls.Load())
		}
	})
	return client
}

func equalWireJSON(got, want string) bool {
	if !json.Valid([]byte(got)) || !json.Valid([]byte(want)) {
		return false
	}
	gotDecoder := json.NewDecoder(strings.NewReader(got))
	wantDecoder := json.NewDecoder(strings.NewReader(want))
	gotDecoder.UseNumber()
	wantDecoder.UseNumber()
	var gotValue, wantValue any
	return gotDecoder.Decode(&gotValue) == nil &&
		wantDecoder.Decode(&wantValue) == nil &&
		reflect.DeepEqual(gotValue, wantValue)
}

func requireInvalid(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected validation error, got %v", err)
	}
	var de *DeliveryError
	if !errors.As(err, &de) || de.Kind != ValidationError || de.Unknown {
		t.Fatal("wrong validation classification")
	}
}

func requireProtocol(t *testing.T, err error) {
	t.Helper()
	var de *DeliveryError
	if !errors.As(err, &de) || de.Kind != ProtocolError || !de.Unknown {
		t.Fatalf("expected ambiguous protocol error, got %v", err)
	}
}

func requireMessage(t *testing.T, message *models.Message, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if message == nil || message.ID != 42 || int64(message.Chat.ID) != -9007199254740993 {
		t.Fatal("invalid typed message result")
	}
}

func requireEdit(t *testing.T, result EditResult, err error, inline bool) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if result.Inline != inline {
		t.Fatal("wrong edit variant")
	}
	if inline {
		if result.Message != nil {
			t.Fatal("inline edit fabricated a message")
		}
	} else {
		requireMessage(t, result.Message, nil)
	}
}

// TestParity registers the contract IDs from the M6 inventory; future slices
// add subtests to this root, without changing existing contract names.
func TestParity(t *testing.T) {
	t.Run("api-send-message", paritySendMessage)
	t.Run("api-edit-message-text", parityEditMessage)
	t.Run("api-delete-message", parityDeleteMessage)
	t.Run("api-delete-messages", parityDeleteMessages)
	t.Run("api-pin-chat-message", parityPinMessage)
	t.Run("api-unpin-chat-message", parityUnpinMessage)
	t.Run("api-unpin-all-chat-messages", parityUnpinAll)
	t.Run("api-forward-message", parityForward)
	t.Run("api-copy-message", parityCopy)
	t.Run("message-options", parityMessageOptions)
	t.Run("api-answer-callback-query", parityAnswerCallback)
	t.Run("api-edit-message-reply-markup", parityEditMarkup)
	t.Run("keyboard-builders", parityKeyboardBuilders)
	registerMediaParity(t)
	registerAdministrationParity(t)
	registerInteractiveParity(t)
	registerRichBusinessParity(t)
	t.Run("client-options", parityClientOptions)
	t.Run("api-set-webhook", paritySetWebhook)
	t.Run("api-delete-webhook", parityDeleteWebhook)
	t.Run("api-get-webhook-info", parityWebhookInfo)
	t.Run("webhook-ingress", parityWebhookIngress)
	t.Run("webhook-routing", parityWebhookRouting)
	t.Run("typed-updates", parityTypedUpdates)
	t.Run("polling-lifecycle", parityPollingLifecycle)
	registerPersistenceParity(t)
	t.Run("scoped-storage", parityScopedStorage)
	registerNotificationParity(t)
	t.Run("offline-fakes", parityOfflineFakes)
	registerConsoleParity(t)
	t.Run("error-contract", parityErrorContract)
	registerLaravelParity(t)
}

func paritySendMessage(t *testing.T) {
	t.Run("native params", func(t *testing.T) {
		c := parityWire(t, "sendMessage", map[string]string{
			"chat_id": parityChatID, "text": "typed", "parse_mode": "MarkdownV2",
			"business_connection_id": "business-fixture", "message_thread_id": "7",
			"protect_content": "true", "disable_notification": "true",
			"reply_parameters":     `{"message_id":12,"allow_sending_without_reply":true}`,
			"link_preview_options": `{"is_disabled":false}`,
		}, fixtureBusinessMessage)
		disabled := false
		params := bot.SendMessageParams{
			ChatID: int64(-9007199254740993), Text: "typed", ParseMode: models.ParseModeMarkdown,
			BusinessConnectionID: "business-fixture", MessageThreadID: 7, ProtectContent: true, DisableNotification: true,
			ReplyParameters:    &models.ReplyParameters{MessageID: 12, AllowSendingWithoutReply: true},
			LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled},
		}
		msg, err := c.Chat(parityChatID).SendMessage(t.Context(), params)
		requireMessage(t, msg, err)
		if params.ChatID != int64(-9007199254740993) || params.ReplyParameters.MessageID != 12 || disabled {
			t.Fatal("caller-owned params mutated")
		}
	})
	t.Run("fluent", func(t *testing.T) {
		c := parityWire(t, "sendMessage", map[string]string{"chat_id": parityChatID, "text": "plain"}, fixtureMessage)
		msg, err := c.Chat(parityChatID).Send(t.Context(), Text("plain"))
		requireMessage(t, msg, err)
	})
}

func parityEditMessage(t *testing.T) {
	t.Run("chat", func(t *testing.T) {
		c := parityWire(t, "editMessageText", map[string]string{
			"chat_id": parityChatID, "message_id": "42", "text": "changed", "business_connection_id": "business-fixture",
			"entities": `[{"type":"bold","offset":0,"length":7}]`,
		}, fixtureBusinessMessage)
		p := bot.EditMessageTextParams{MessageID: 42, Text: "changed", BusinessConnectionID: "business-fixture",
			Entities: []models.MessageEntity{{Type: models.MessageEntityTypeBold, Offset: 0, Length: 7}},
		}
		result, err := c.Chat(parityChatID).EditMessageText(t.Context(), p)
		requireEdit(t, result, err, false)
		if p.ChatID != nil {
			t.Fatal("mutated caller params")
		}
	})
	t.Run("inline", func(t *testing.T) {
		c := parityWire(t, "editMessageText", map[string]string{"inline_message_id": "inline-id", "text": "changed", "parse_mode": "Markdown"}, parityOK)
		result, err := c.EditInlineMessageText(t.Context(), bot.EditMessageTextParams{InlineMessageID: "inline-id", Text: "changed", ParseMode: models.ParseModeMarkdownV1})
		requireEdit(t, result, err, true)
	})
	t.Run("wrong variant", func(t *testing.T) {
		c := parityWire(t, "editMessageText", map[string]string{"chat_id": parityChatID, "message_id": "42", "text": "x"}, parityOK)
		_, err := c.Chat(parityChatID).EditMessageText(t.Context(), bot.EditMessageTextParams{MessageID: 42, Text: "x"})
		requireProtocol(t, err)
	})
}

func parityDeleteMessage(t *testing.T) {
	c := parityWire(t, "deleteMessage", map[string]string{"chat_id": parityChatID, "message_id": "42"}, parityOK)
	if err := c.Chat(parityChatID).DeleteMessage(t.Context(), 42); err != nil {
		t.Fatal(err)
	}
}

func parityDeleteMessages(t *testing.T) {
	c := parityWire(t, "deleteMessages", map[string]string{"chat_id": parityChatID, "message_ids": "[42,43]"}, parityOK)
	ids := []int{42, 43}
	if err := c.Chat(parityChatID).DeleteMessages(t.Context(), ids); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []int{42, 43}) {
		t.Fatal("caller IDs mutated")
	}
}

func parityPinMessage(t *testing.T) {
	c := parityWire(t, "pinChatMessage", map[string]string{"chat_id": parityChatID, "message_id": "42", "disable_notification": "true"}, parityOK)
	if err := c.Chat(parityChatID).PinChatMessage(t.Context(), bot.PinChatMessageParams{MessageID: 42, DisableNotification: true}); err != nil {
		t.Fatal(err)
	}
}

func parityUnpinMessage(t *testing.T) {
	c := parityWire(t, "unpinChatMessage", map[string]string{"chat_id": parityChatID, "message_id": "42"}, parityOK)
	if err := c.Chat(parityChatID).UnpinChatMessage(t.Context(), 42); err != nil {
		t.Fatal(err)
	}
}

func parityUnpinAll(t *testing.T) {
	c := parityWire(t, "unpinAllChatMessages", map[string]string{"chat_id": parityChatID}, parityOK)
	if err := c.Chat(parityChatID).UnpinAllChatMessages(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func parityForward(t *testing.T) {
	c := parityWire(t, "forwardMessage", map[string]string{
		"chat_id": parityChatID, "from_chat_id": "@source", "message_id": "9", "message_thread_id": "7", "disable_notification": "true", "protect_content": "true",
	}, fixtureMessage)
	p := bot.ForwardMessageParams{FromChatID: "@source", MessageID: 9, MessageThreadID: 7, DisableNotification: true, ProtectContent: true}
	msg, err := c.Chat(parityChatID).ForwardMessage(t.Context(), p)
	requireMessage(t, msg, err)
	if p.ChatID != nil {
		t.Fatal("caller params mutated")
	}
}

func parityCopy(t *testing.T) {
	c := parityWire(t, "copyMessage", map[string]string{
		"chat_id": parityChatID, "from_chat_id": "-9007199254740994", "message_id": "9", "caption": "copy", "parse_mode": "HTML",
		"reply_parameters": `{"message_id":12}`, "reply_markup": `{"inline_keyboard":[]}`,
	}, `{"ok":true,"result":{"message_id":73}}`)
	p := bot.CopyMessageParams{FromChatID: int64(-9007199254740994), MessageID: 9, Caption: "copy", ParseMode: models.ParseModeHTML,
		ReplyParameters: &models.ReplyParameters{MessageID: 12}, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
	}
	id, err := c.Chat(parityChatID).CopyMessage(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	if id == nil || id.ID != 73 || p.ChatID != nil {
		t.Fatal("wrong copy result or mutated input")
	}
}

func parityMessageOptions(t *testing.T) {
	t.Run("fluent options", func(t *testing.T) {
		c := parityWire(t, "sendMessage", map[string]string{
			"chat_id": parityChatID, "text": "*hello*", "parse_mode": "MarkdownV2", "disable_notification": "true", "protect_content": "true",
			"message_thread_id": "7", "reply_parameters": `{"message_id":12}`, "link_preview_options": `{"is_disabled":true}`,
		}, fixtureMessage)
		base := MarkdownV2("*hello*")
		msg, err := c.Chat(parityChatID).Send(t.Context(), base.Silent().ProtectContent().InThread(7).ReplyTo(12).WithoutPreview())
		requireMessage(t, msg, err)
		if base.hasSendOptions() || base.withoutPreview {
			t.Fatal("builder mutated")
		}
	})
	t.Run("legacy markdown", func(t *testing.T) {
		c := parityWire(t, "sendMessage", map[string]string{"chat_id": parityChatID, "text": "*hello*", "parse_mode": "Markdown"}, fixtureMessage)
		msg, err := c.Chat(parityChatID).Send(t.Context(), Markdown("*hello*"))
		requireMessage(t, msg, err)
	})
	t.Run("html", func(t *testing.T) {
		c := parityWire(t, "sendMessage", map[string]string{"chat_id": parityChatID, "text": "<b>x</b>", "parse_mode": "HTML"}, fixtureMessage)
		msg, err := c.Chat(parityChatID).Send(t.Context(), HTML("<b>x</b>"))
		requireMessage(t, msg, err)
	})
}

func parityAnswerCallback(t *testing.T) {
	c := parityWire(t, "answerCallbackQuery", map[string]string{"callback_query_id": "query-id", "text": "Done", "show_alert": "true", "cache_time": "8", "url": "https://example.com"}, parityOK)
	if err := c.AnswerCallback(t.Context(), bot.AnswerCallbackQueryParams{CallbackQueryID: "query-id", Text: "Done", ShowAlert: true, CacheTime: 8, URL: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
}

func parityEditMarkup(t *testing.T) {
	t.Run("chat", func(t *testing.T) {
		c := parityWire(t, "editMessageReplyMarkup", map[string]string{"chat_id": parityChatID, "message_id": "42", "reply_markup": `{"inline_keyboard":[[{"text":"Copy","copy_text":{"text":"value"}}]]}`}, fixtureMessage)
		p := bot.EditMessageReplyMarkupParams{MessageID: 42, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Copy", CopyText: &models.CopyTextButton{Text: "value"}}}}}}
		result, err := c.Chat(parityChatID).EditMessageReplyMarkup(t.Context(), p)
		requireEdit(t, result, err, false)
	})
	t.Run("inline clear", func(t *testing.T) {
		c := parityWire(t, "editMessageReplyMarkup", map[string]string{"inline_message_id": "inline-id", "reply_markup": `{"inline_keyboard":[]}`}, parityOK)
		result, err := c.EditInlineMessageReplyMarkup(t.Context(), bot.EditMessageReplyMarkupParams{InlineMessageID: "inline-id", ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}}})
		requireEdit(t, result, err, true)
	})
	t.Run("omitted markup", func(t *testing.T) {
		c := parityWire(t, "editMessageReplyMarkup", map[string]string{"chat_id": parityChatID, "message_id": "42"}, fixtureMessage)
		result, err := c.Chat(parityChatID).EditMessageReplyMarkup(t.Context(), bot.EditMessageReplyMarkupParams{MessageID: 42})
		requireEdit(t, result, err, false)
	})
}

func parityKeyboardBuilders(t *testing.T) {
	t.Run("inline variants", func(t *testing.T) {
		query := ""
		markup := models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: "URL", URL: "https://example.com", Style: "primary"}, {Text: "Action", CallbackData: "action:open"}},
			{{Text: "Web App", WebApp: &models.WebAppInfo{URL: "https://example.com/app"}},
				{Text: "Login", LoginURL: &models.LoginURL{URL: "https://example.com/login"}}},
			{{Text: "Switch", SwitchInlineQuery: &query}, {Text: "Current", SwitchInlineQueryCurrentChat: &query},
				{Text: "Copy", CopyText: &models.CopyTextButton{Text: "value"}}},
		}}
		c := parityWire(t, "sendMessage", map[string]string{
			"chat_id": parityChatID, "text": "inline", "reply_markup": `{"inline_keyboard":[[{"text":"URL","url":"https://example.com","style":"primary"},{"text":"Action","callback_data":"action:open"}],[{"text":"Web App","web_app":{"url":"https://example.com/app"}},{"text":"Login","login_url":{"url":"https://example.com/login"}}],[{"text":"Switch","switch_inline_query":""},{"text":"Current","switch_inline_query_current_chat":""},{"text":"Copy","copy_text":{"text":"value"}}]]}`,
		}, fixtureMessage)
		msg, err := c.Chat(parityChatID).SendMessage(t.Context(), bot.SendMessageParams{Text: "inline", ReplyMarkup: markup})
		requireMessage(t, msg, err)
	})
	t.Run("reply keyboard", func(t *testing.T) {
		markup := &models.ReplyKeyboardMarkup{
			Keyboard: [][]models.KeyboardButton{
				{{Text: "Contact", RequestContact: true, Style: "success"}, {Text: "Location", RequestLocation: true}},
				{{Text: "Poll", RequestPoll: &models.KeyboardButtonPollType{Type: "regular"}}, {Text: "Quiz", RequestPoll: &models.KeyboardButtonPollType{Type: "quiz"}}},
				{{Text: "Web App", WebApp: &models.WebAppInfo{URL: "https://example.com/app"}}, {Text: "Text"}},
			},
			IsPersistent: true, ResizeKeyboard: true, OneTimeKeyboard: true, Selective: true, InputFieldPlaceholder: "Choose",
		}
		c := parityWire(t, "sendMessage", map[string]string{
			"chat_id": parityChatID, "text": "reply", "reply_markup": `{"keyboard":[[{"text":"Contact","style":"success","request_contact":true},{"text":"Location","request_location":true}],[{"text":"Poll","request_poll":{"type":"regular"}},{"text":"Quiz","request_poll":{"type":"quiz"}}],[{"text":"Web App","web_app":{"url":"https://example.com/app"}},{"text":"Text"}]],"is_persistent":true,"resize_keyboard":true,"one_time_keyboard":true,"selective":true,"input_field_placeholder":"Choose"}`,
		}, fixtureMessage)
		msg, err := c.Chat(parityChatID).SendMessage(t.Context(), bot.SendMessageParams{Text: "reply", ReplyMarkup: markup})
		requireMessage(t, msg, err)
	})
	t.Run("force reply", func(t *testing.T) {
		c := parityWire(t, "sendMessage", map[string]string{
			"chat_id": parityChatID, "text": "reply", "reply_markup": `{"force_reply":true,"selective":true,"input_field_placeholder":"Type"}`,
		}, fixtureMessage)
		msg, err := c.Chat(parityChatID).SendMessage(t.Context(), bot.SendMessageParams{Text: "reply", ReplyMarkup: models.ForceReply{ForceReply: true, Selective: true, InputFieldPlaceholder: "Type"}})
		requireMessage(t, msg, err)
	})
	t.Run("remove reply keyboard", func(t *testing.T) {
		c := parityWire(t, "sendMessage", map[string]string{
			"chat_id": parityChatID, "text": "remove", "reply_markup": `{"remove_keyboard":true,"selective":true}`,
		}, fixtureMessage)
		msg, err := c.Chat(parityChatID).SendMessage(t.Context(), bot.SendMessageParams{Text: "remove", ReplyMarkup: &models.ReplyKeyboardRemove{RemoveKeyboard: true, Selective: true}})
		requireMessage(t, msg, err)
	})
	t.Run("immutable layout", func(t *testing.T) {
		original := NewKeyboard().Row(NewButton("A").Action("a"), NewButton("B").Action("b")).Row(NewButton("C").Action("c"), NewButton("A").Action("a"))
		chunked, err := original.Chunk(3)
		if err != nil {
			t.Fatal(err)
		}
		result := chunked.RightToLeft().ReplaceButton("A", NewButton("New").Action("new")).DeleteButton("B")
		markup, err := result.Markup()
		if err != nil {
			t.Fatal(err)
		}
		expected := [][]models.InlineKeyboardButton{
			{{Text: "C", CallbackData: "action:c"}, {Text: "New", CallbackData: "action:new"}},
			{{Text: "New", CallbackData: "action:new"}},
		}
		if !reflect.DeepEqual(markup.InlineKeyboard, expected) {
			t.Fatal("wrong layout")
		}
		initial, err := original.Markup()
		if err != nil || len(initial.InlineKeyboard) != 2 || initial.InlineKeyboard[0][0].Text != "A" || initial.InlineKeyboard[0][1].Text != "B" || initial.InlineKeyboard[1][1].Text != "A" {
			t.Fatal("original builder mutated")
		}
		cleared, err := NewKeyboard().Row(NewButton("A").Action("a")).DeleteButton("A").Markup()
		if err != nil || cleared.InlineKeyboard == nil || len(cleared.InlineKeyboard) != 0 {
			t.Fatal("delete must produce explicit empty markup")
		}
		if _, err := original.Chunk(0); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid chunk accepted")
		}
		flat, err := original.Flatten().Markup()
		if err != nil || len(flat.InlineKeyboard) != 4 || flat.InlineKeyboard[2][0].Text != "C" {
			t.Fatal("flatten lost row order")
		}
	})
}

func TestTypedMessageValidation(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, fixtureMessage) })
	chat := c.Chat(parityChatID)
	for _, tc := range []struct {
		name   string
		invoke func() error
	}{
		{"scope mismatch", func() error {
			_, err := chat.SendMessage(t.Context(), bot.SendMessageParams{ChatID: "123", Text: "x"})
			return err
		}},
		{"numeric precision", func() error {
			_, err := chat.SendMessage(t.Context(), bot.SendMessageParams{ChatID: float64(-9007199254740993), Text: "x"})
			return err
		}},
		{"invalid stored owner", func() error {
			_, err := c.ForChat(Chat{ChatID: parityChatID, TelegraphBotID: 2}).SendMessage(t.Context(), bot.SendMessageParams{Text: "x"})
			return err
		}},
		{"typed nil markup", func() error {
			var m *models.InlineKeyboardMarkup
			_, err := chat.SendMessage(t.Context(), bot.SendMessageParams{Text: "x", ReplyMarkup: m})
			return err
		}},
		{"unknown markup", func() error {
			_, err := chat.SendMessage(t.Context(), bot.SendMessageParams{Text: "x", ReplyMarkup: "raw"})
			return err
		}},
		{"nil inline rows", func() error {
			_, err := chat.SendMessage(t.Context(), bot.SendMessageParams{Text: "x", ReplyMarkup: models.InlineKeyboardMarkup{}})
			return err
		}},
		{"send options in edit", func() error { _, err := chat.EditText(t.Context(), 42, Text("x").Silent()); return err }},
		{"invalid reply", func() error { _, err := chat.Send(t.Context(), Text("x").ReplyTo(0)); return err }},
		{"invalid thread", func() error { _, err := chat.Send(t.Context(), Text("x").InThread(0)); return err }},
		{"reply keyboard in edit", func() error {
			_, err := chat.EditMessageReplyMarkup(t.Context(), bot.EditMessageReplyMarkupParams{MessageID: 42, ReplyMarkup: models.ForceReply{ForceReply: true}})
			return err
		}},
		{"conflicting inline target", func() error {
			_, err := chat.EditMessageText(t.Context(), bot.EditMessageTextParams{MessageID: 42, Text: "x", InlineMessageID: "inline"})
			return err
		}},
		{"conflicting chat target", func() error {
			_, err := c.EditInlineMessageText(t.Context(), bot.EditMessageTextParams{InlineMessageID: "inline", ChatID: parityChatID, Text: "x"})
			return err
		}},
		{"empty deletion", func() error { return chat.DeleteMessages(t.Context(), nil) }},
		{"oversized deletion", func() error { return chat.DeleteMessages(t.Context(), make([]int, 101)) }},
		{"invalid deletion", func() error { return chat.DeleteMessages(t.Context(), []int{1, 0}) }},
		{"zero deletion", func() error { return chat.DeleteMessage(t.Context(), 0) }},
		{"pin scope mismatch", func() error {
			return chat.PinChatMessage(t.Context(), bot.PinChatMessageParams{ChatID: "123", MessageID: 42})
		}},
		{"implicit unpin", func() error { return chat.UnpinChatMessage(t.Context(), 0) }},
		{"missing forward source", func() error {
			_, err := chat.ForwardMessage(t.Context(), bot.ForwardMessageParams{MessageID: 1})
			return err
		}},
		{"invalid copy source", func() error {
			_, err := chat.CopyMessage(t.Context(), bot.CopyMessageParams{FromChatID: 0, MessageID: 1})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) { requireInvalid(t, tc.invoke()) })
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := chat.DeleteMessage(ctx, 42)
	var de *DeliveryError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &de) || de.Unknown {
		t.Fatal("pre-cancel failure incorrect")
	}
	if calls.Load() != 0 {
		t.Fatal("invalid request reached transport")
	}
}

func TestTypedMessageResultFailures(t *testing.T) {
	t.Run("false bool", func(t *testing.T) {
		c := parityWire(t, "deleteMessage", map[string]string{"chat_id": parityChatID, "message_id": "42"}, `{"ok":true,"result":false}`)
		requireProtocol(t, c.Chat(parityChatID).DeleteMessage(t.Context(), 42))
	})
	t.Run("invalid copy ID", func(t *testing.T) {
		c := parityWire(t, "copyMessage", map[string]string{"chat_id": parityChatID, "from_chat_id": "123", "message_id": "42"}, `{"ok":true,"result":{"message_id":0}}`)
		id, err := c.Chat(parityChatID).CopyMessage(t.Context(), bot.CopyMessageParams{FromChatID: "123", MessageID: 42})
		requireProtocol(t, err)
		if id != nil {
			t.Fatal("invalid ID returned")
		}
	})
	t.Run("wrong forward chat", func(t *testing.T) {
		c := parityWire(t, "forwardMessage", map[string]string{"chat_id": "123", "from_chat_id": "456", "message_id": "42"}, fixtureMessage)
		msg, err := c.Chat("123").ForwardMessage(t.Context(), bot.ForwardMessageParams{FromChatID: "456", MessageID: 42})
		requireProtocol(t, err)
		if msg != nil {
			t.Fatal("wrong chat result returned")
		}
	})
	t.Run("API rejection", func(t *testing.T) {
		c := parityWire(t, "pinChatMessage", map[string]string{"chat_id": parityChatID, "message_id": "42"}, `{"ok":false,"error_code":429,"parameters":{"retry_after":3}}`)
		err := c.Chat(parityChatID).PinChatMessage(t.Context(), bot.PinChatMessageParams{MessageID: 42})
		var de *DeliveryError
		if !errors.Is(err, bot.ErrorTooManyRequests) || !errors.As(err, &de) || de.Code != 429 || de.RetryAfter != 3 {
			t.Fatal("safe API error metadata lost")
		}
	})
}

func TestNotificationSendOptions(t *testing.T) {
	for _, m := range []Message{Markdown("x"), MarkdownV2("x"), Text("x").Silent(), Text("x").ProtectContent(), Text("x").ReplyTo(42), Text("x").InThread(7)} {
		n, err := NewNotificationMessage(m)
		if err != nil {
			t.Fatal("supported send option rejected", err)
		}
		actual, err := n.message()
		if err != nil || actual.mode != m.mode || actual.silent != m.silent || actual.protectContent != m.protectContent || actual.replyID != m.replyID || actual.threadID != m.threadID {
			t.Fatal("notification lost send options", err)
		}
	}
	for _, m := range []Message{Text("x").ReplyTo(0), Text("x").InThread(-1)} {
		_, err := NewNotificationMessage(m)
		requireInvalid(t, err)
	}
}

type richEditProbeReader struct {
	reads *atomic.Int32
	data  *strings.Reader
}

func (r richEditProbeReader) Read(p []byte) (int, error) {
	r.reads.Add(1)
	return r.data.Read(p)
}

func TestTextEditRejectsRichAttachments(t *testing.T) {
	for _, inline := range []bool{false, true} {
		name := "chat"
		if inline {
			name = "inline"
		}
		t.Run(name, func(t *testing.T) {
			var reads, calls atomic.Int32
			c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				response := fixtureMessage
				if inline {
					response = parityOK
				}
				reply(t, w, 200, response)
			})
			p := bot.EditMessageTextParams{
				Text: "ordinary text",
				RichMessage: &models.InputRichMessage{Blocks: []models.InputRichBlock{{
					Type: models.RichBlockTypePhoto,
					InputRichBlockPhoto: &models.InputRichBlockPhoto{
						Type:  models.RichBlockTypePhoto,
						Photo: models.InputMediaPhoto{Media: "attach://photo", MediaAttachment: richEditProbeReader{reads: &reads, data: strings.NewReader("synthetic bytes")}},
					},
				}}},
			}
			var result EditResult
			var err error
			if inline {
				p.InlineMessageID = "inline-id"
				result, err = c.EditInlineMessageText(t.Context(), p)
			} else {
				p.MessageID = 42
				result, err = c.Chat(parityChatID).EditMessageText(t.Context(), p)
			}
			requireInvalid(t, err)
			if result.Message != nil || result.Inline || reads.Load() != 0 || calls.Load() != 0 {
				t.Fatal("rich text edit must fail before reading attachment or calling transport")
			}
		})
	}
}

func TestBusinessMessageResultScope(t *testing.T) {
	for _, op := range []string{"sendMessage", "editMessageText", "editMessageReplyMarkup"} {
		t.Run(op, func(t *testing.T) {
			for _, tc := range []struct {
				name, response string
				valid          bool
			}{
				{"matching", fixtureBusinessMessage, true},
				{"missing", fixtureMessage, false},
				{"mismatched", `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"business_connection_id":"other-business"}}`, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					fields := map[string]string{"chat_id": parityChatID, "business_connection_id": "business-fixture"}
					if op != "sendMessage" {
						fields["message_id"] = "42"
					}
					if op != "editMessageReplyMarkup" {
						fields["text"] = "x"
					}
					c := parityWire(t, op, fields, tc.response)
					chat := c.Chat(parityChatID)
					var msg *models.Message
					var err error
					switch op {
					case "sendMessage":
						msg, err = chat.SendMessage(t.Context(), bot.SendMessageParams{Text: "x", BusinessConnectionID: "business-fixture"})
					case "editMessageText":
						var result EditResult
						result, err = chat.EditMessageText(t.Context(), bot.EditMessageTextParams{MessageID: 42, Text: "x", BusinessConnectionID: "business-fixture"})
						msg = result.Message
					case "editMessageReplyMarkup":
						var result EditResult
						result, err = chat.EditMessageReplyMarkup(t.Context(), bot.EditMessageReplyMarkupParams{MessageID: 42, BusinessConnectionID: "business-fixture"})
						msg = result.Message
					}
					if tc.valid {
						requireMessage(t, msg, err)
						if msg.BusinessConnectionID != "business-fixture" {
							t.Fatal("business identity lost")
						}
					} else {
						requireProtocol(t, err)
						if msg != nil {
							t.Fatal("mismatched business message returned")
						}
					}
				})
			}
		})
	}
}

func TestWireJSONPrecision(t *testing.T) {
	for _, tc := range []struct {
		got, want string
		equal     bool
	}{
		{`{"chat_id":9007199254740992}`, `{"chat_id":9007199254740993}`, false},
		{`{"reply":{"chat_id":-9007199254740993},"x":true}`, `{"x":true,"reply":{"chat_id":-9007199254740993}}`, true},
		{`[1,2]`, `[1,3]`, false},
		{`{"id":42} null`, `{"id":42}`, false},
	} {
		if equalWireJSON(tc.got, tc.want) != tc.equal {
			t.Errorf("unexpected JSON comparison for %s / %s", tc.got, tc.want)
		}
	}
}
