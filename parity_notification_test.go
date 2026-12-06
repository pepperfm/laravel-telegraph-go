package telegraph

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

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
