package telegraph

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
	"go.laravel.com/queue"
)

func TestStartLink(t *testing.T) {
	for _, tc := range []struct{ username, payload, want string }{
		{"example_bot", "", "https://t.me/example_bot"},
		{"ExampleBot", "Ab_1-2", "https://t.me/ExampleBot?start=Ab_1-2"},
		{"example_bot", strings.Repeat("x", 64), "https://t.me/example_bot?start=" + strings.Repeat("x", 64)},
		{"@example_bot", "x", ""}, {"example/bot", "x", ""}, {"", "x", ""},
		{"example_bot", strings.Repeat("x", 65), ""}, {"example_bot", "a&b", ""},
		{"example_bot", "a b", ""}, {"example_bot", "a=", ""}, {"example_bot", "猫", ""},
	} {
		got, err := StartLink(tc.username, tc.payload)
		if tc.want == "" {
			if got != "" || !errors.Is(err, ErrInvalidInput) {
				t.Fatal("invalid deep link accepted")
			}
		} else if err != nil || got != tc.want {
			t.Fatal("valid deep link rejected")
		}
	}
}

func TestNotificationMessageRoundTrip(t *testing.T) {
	for _, m := range []Message{
		Text("hello"), HTML("<b>Notice</b>").WithoutPreview(),
		Text("clear").Keyboard(NewKeyboard()),
		HTML("<b>Notice</b>").WithoutPreview().Keyboard(NewKeyboard().Row(NewButton("Open").Action("open").Param("id", "123"), NewButton("Visit").URL("https://example.com")).Flatten()),
	} {
		dto, err := NewNotificationMessage(m)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := json.Marshal(dto)
		if err != nil {
			t.Fatal(err)
		}
		var restored NotificationMessage
		if err := json.Unmarshal(wire, &restored); err != nil {
			t.Fatal(err)
		}
		actual, err := restored.message()
		if err != nil {
			t.Fatal(err)
		}
		again, err := NewNotificationMessage(actual)
		if err != nil {
			t.Fatal(err)
		}
		wire2, err := json.Marshal(again)
		if err != nil || string(wire) != string(wire2) {
			t.Fatal("notification round-trip mismatch")
		}
		if m.hasKeyboard != (restored.Keyboard != nil) {
			t.Fatal("keyboard presence changed")
		}
	}
}
func TestNotificationMessageValidation(t *testing.T) {
	for _, n := range []NotificationMessage{
		{},
		{Text: "x", Keyboard: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{}}}},
		{Text: "x", Keyboard: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "x", URL: "https://example.com", CallbackData: "action:open"}}}}},
		{Text: "x", Keyboard: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "x", CallbackData: "invalid"}}}}},
		{Text: "x", Keyboard: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "x", URL: "https://example.com", Pay: true}}}}},
	} {
		if err := n.Validate(); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid DTO accepted")
		}
	}
	if _, err := NewNotificationMessage(Text("")); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid builder accepted")
	}
}

func TestNotificationNumericChatID(t *testing.T) {
	for _, id := range []string{"1", "123", "-100123", "9007199254740993", "-9007199254740993", "9223372036854775807", "-9223372036854775808"} {
		if !validNumericChatID(id) || !validChatID(id) {
			t.Errorf("valid numeric ID rejected: %q", id)
		}
	}
	for _, id := range []string{"", "0", "-0", "+1", "01", "-01", " 123", "123 ", "1.2", "9223372036854775808", "-9223372036854775809", "@example_channel"} {
		if validNumericChatID(id) {
			t.Errorf("invalid numeric ID accepted: %q", id)
		}
	}
	if !validChatID("@example_channel") {
		t.Fatal("direct username targeting regressed")
	}
}

func TestNotificationReviewMarkup(t *testing.T) {
	route := NotificationRoute{BotID: 1, ChatID: "123"}
	for _, tc := range []struct {
		name, raw string
	}{
		{"force reply", `{"text":"x","keyboard":{"inline_keyboard":[],"force_reply":true}}`},
		{"null rows", `{"text":"x","keyboard":{"inline_keyboard":null}}`},
		{"missing rows", `{"text":"x","keyboard":{}}`},
		{"empty row", `{"text":"x","keyboard":{"inline_keyboard":[[]]}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n NotificationMessage
			if err := json.Unmarshal([]byte(tc.raw), &n); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(n.Validate(), ErrInvalidInput) {
				t.Error("invalid notification markup accepted")
			}
			if _, err := NewQueuedRequest(route, n, nil); !errors.Is(err, ErrInvalidInput) {
				t.Error("invalid queued markup accepted")
			}
			if _, err := NewQueuedRequest(route, n, &QueuedAttachment{Kind: QueuedPhoto, FileID: "fixture_id"}); !errors.Is(err, ErrInvalidInput) {
				t.Error("invalid media markup accepted")
			}
		})
	}
	for _, markup := range []*models.InlineKeyboardMarkup{nil, {InlineKeyboard: [][]models.InlineKeyboardButton{}}} {
		n := NotificationMessage{Text: "x", Keyboard: markup}
		job, err := NewQueuedRequest(route, n, nil)
		if err != nil || (job.Message.Keyboard == nil) != (markup == nil) {
			t.Fatal("valid absent/empty keyboard lost", err)
		}
		if markup != nil && job.Message.Keyboard.InlineKeyboard == nil {
			t.Fatal("explicit empty keyboard normalized to null")
		}
	}
}

type cancellationReviewKey struct{}
type cancellationReviewJob struct {
	CancelAfter bool
}

func (cancellationReviewJob) JobName() string           { return "fixture.cancel-review" }
func (cancellationReviewJob) JobOptions() queue.Options { return queue.Options{Tries: 3} }
func (j cancellationReviewJob) Handle(ctx context.Context) error {
	cancel, ok := ctx.Value(cancellationReviewKey{}).(context.CancelFunc)
	if !ok {
		return errors.New("fixture cancellation hook missing")
	}
	if !j.CancelAfter {
		cancel()
	}
	err := terminalQueueFailure(ctx, canceledDelivery(context.Canceled, true))
	if j.CancelAfter {
		cancel()
	}
	return err
}

func TestNotificationReviewTerminalFailure(t *testing.T) {
	q, err := queue.New(queue.Config{
		Default:     "sync",
		Connections: map[string]queue.Connection{"sync": {Driver: queue.SyncDriver}},
		Jobs:        []any{cancellationReviewJob{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := q.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, tc := range []struct {
		name  string
		after bool
	}{{"already canceled", false}, {"canceled after handler wraps error", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ctx = context.WithValue(ctx, cancellationReviewKey{}, cancel)
			res := q.Attempt(ctx, cancellationReviewJob{CancelAfter: tc.after}, 1, "")
			var delivery *DeliveryError
			if res.Outcome != queue.Failed || res.Retryable ||
				!errors.As(res.Err, &delivery) || delivery.Kind != CanceledError || !delivery.Unknown {
				t.Fatal("terminal cancellation metadata lost")
			}
		})
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		err := terminalQueueFailure(t.Context(), canceledDelivery(cause, true))
		var delivery *DeliveryError
		if !errors.Is(err, cause) || !errors.As(err, &delivery) || !delivery.Unknown {
			t.Fatal("ordinary synchronous error identity lost")
		}
	}
}

func parityNotificationSnapshot(t *testing.T) {
	t.Run("legacy", TestNotificationMessageRoundTrip)
	t.Run("validation", TestNotificationMessageValidation)
	t.Run("options", TestNotificationSendOptions)
	t.Run("new JSON", func(t *testing.T) {
		n, err := NewNotificationMessage(MarkdownV2("*Notice*").WithoutPreview().Silent().ProtectContent().ReplyTo(42).InThread(7).Keyboard(NewKeyboard().Row(NewButton("Open").Action("open"))))
		if err != nil {
			t.Fatal(err)
		}
		n.BotID = 42
		n.ChatID = parityChatID
		raw, err := json.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		var restored NotificationMessage
		if err := json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		m, err := restored.message()
		if err != nil || m.mode != models.ParseModeMarkdown || !m.silent || !m.protectContent || m.replyID != 42 || m.threadID != 7 || !m.withoutPreview || !m.hasKeyboard {
			t.Fatal("snapshot lost options", err)
		}
		target, err := restored.target(NotificationRoute{BotID: 1, ChatID: "123"})
		if err != nil || target.BotID != 42 || target.ChatID != parityChatID {
			t.Fatal("explicit route override", err)
		}
		n.ChatID = ""
		target, err = n.target(NotificationRoute{BotID: 1, ChatID: "123"})
		if err != nil || target.BotID != 42 || target.ChatID != "123" {
			t.Fatal("partial route override", err)
		}
		for _, bad := range []NotificationMessage{
			{Text: "x", HTML: true, ParseMode: models.ParseModeMarkdown},
			{Text: "x", ParseMode: "unsupported"}, {Text: "x", BotID: -1},
			{Text: "x", ChatID: "@channel"}, {Text: "x", ThreadID: -1}, {Text: "x", ReplyTo: -1},
		} {
			requireInvalid(t, bad.Validate())
		}
	})
}

func parityQueuedRequestValidation(t *testing.T) {
	route := NotificationRoute{BotID: 1, ChatID: parityChatID}
	n, err := NewNotificationMessage(Text("notice").Keyboard(NewKeyboard().Row(NewButton("Open").Action("open"))))
	if err != nil {
		t.Fatal(err)
	}
	job, err := NewQueuedRequest(route, n, nil)
	if err != nil {
		t.Fatal(err)
	}
	n.Keyboard.InlineKeyboard[0][0].Text = "changed"
	if job.Message.Keyboard.InlineKeyboard[0][0].Text != "Open" {
		t.Fatal("snapshot aliases caller keyboard")
	}
	if job.JobName() != "telegraph.send-request" || job.JobOptions().Tries != 1 || job.JobOptions().RetryFor != 0 {
		t.Fatal("job identity/retry policy")
	}
	raw, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "endpoint") || strings.Contains(string(raw), "transport") {
		t.Fatal("unsafe job fields")
	}
	var decoded QueuedRequest
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded.Validate() != nil || decoded.Route != route {
		t.Fatal("job roundtrip", err)
	}
	for _, a := range []QueuedAttachment{
		{Kind: "unknown", FileID: "id"},
		{Kind: QueuedPhoto, FileID: "https://example.com/image.jpg"},
		{Kind: QueuedPhoto, FileID: "id", Path: "x", Filename: "x"},
		{Kind: QueuedPhoto, Path: "../escape", Filename: "x"},
		{Kind: QueuedPhoto, Path: "x", Filename: "../x"},
		{Kind: QueuedSticker, FileID: "id"},
	} {
		_, err := NewQueuedRequest(route, NotificationMessage{Text: "caption"}, &a)
		requireInvalid(t, err)
	}
	for _, kind := range []QueuedMediaKind{QueuedPhoto, QueuedDocument, QueuedVideo, QueuedAnimation, QueuedAudio, QueuedVoice, QueuedVideoNote, QueuedSticker} {
		a := QueuedAttachment{Kind: kind, FileID: "fixture_id"}
		j, err := NewQueuedRequest(route, NotificationMessage{}, &a)
		if err != nil {
			t.Fatal("media-only request", err)
		}
		a.FileID = "changed"
		if j.Attachment.FileID != "fixture_id" {
			t.Fatal("attachment aliases caller")
		}
	}
	job.Version = 2
	requireInvalid(t, job.Validate())
	job.Version = 1
	job.Route.BotID = 0
	requireInvalid(t, job.Validate())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := decoded.Dispatch(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("dispatch cancellation", err)
	}
}

func TestNotificationSnapshotParity(t *testing.T) { parityNotificationSnapshot(t) }
func TestQueueRequestValidation(t *testing.T)     { parityQueuedRequestValidation(t) }

// Check each allowlisted method through the real SDK multipart serializer.
func TestQueuedMediaWire(t *testing.T) {
	for _, kind := range []QueuedMediaKind{QueuedPhoto, QueuedDocument, QueuedVideo, QueuedAnimation, QueuedAudio, QueuedVoice, QueuedVideoNote, QueuedSticker} {
		t.Run(string(kind), func(t *testing.T) {
			names := map[QueuedMediaKind]string{
				QueuedPhoto: "sendPhoto", QueuedDocument: "sendDocument", QueuedVideo: "sendVideo",
				QueuedAnimation: "sendAnimation", QueuedAudio: "sendAudio", QueuedVoice: "sendVoice",
				QueuedVideoNote: "sendVideoNote", QueuedSticker: "sendSticker",
			}
			fields := map[string]string{"chat_id": parityChatID, string(kind): "fixture_id", "disable_notification": "true", "protect_content": "true", "message_thread_id": "7", "reply_parameters": `{"message_id":42}`}
			n := NotificationMessage{Silent: true, ProtectContent: true, ThreadID: 7, ReplyTo: 42}
			if kind != QueuedSticker && kind != QueuedVideoNote {
				n.Text = "*caption*"
				n.ParseMode = models.ParseModeMarkdownV1
				fields["caption"] = n.Text
				fields["parse_mode"] = string(n.ParseMode)
			}
			media := `{"file_id":"fixture_id","file_unique_id":"unique","width":1,"height":1}`
			if kind == QueuedPhoto {
				media = "[" + media + "]"
			}
			result := `{"ok":true,"result":{"message_id":42,"chat":{"id":` + parityChatID + `,"type":"private"},"date":1,"` + string(kind) + `":` + media + `}}`
			client := parityWire(t, names[kind], fields, result)
			a := QueuedAttachment{Kind: kind, FileID: "fixture_id"}
			if err := a.validate(n); err != nil {
				t.Fatal(err)
			}
			if err := a.send(t.Context(), client.Chat(parityChatID), n, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}
