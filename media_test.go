package telegraph

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestMediaEditRejectsVoiceNote(t *testing.T) {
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
			media := &models.InputMediaVoiceNote{Media: "voice-id"}
			if !inline {
				media.Media = "attach://voice.ogg"
				media.MediaAttachment = richEditProbeReader{reads: &reads, data: strings.NewReader("voice bytes")}
			}
			p := bot.EditMessageMediaParams{Media: media}
			var result EditResult
			var err error
			if inline {
				p.InlineMessageID = "inline-id"
				result, err = c.EditInlineMessageMedia(t.Context(), p)
			} else {
				p.MessageID = 42
				result, err = c.Chat(parityChatID).EditMessageMedia(t.Context(), p)
			}
			requireInvalid(t, err)
			if result.Message != nil || result.Inline || reads.Load() != 0 || calls.Load() != 0 {
				t.Fatal("unsupported media reached I/O")
			}
		})
	}
}

func TestMediaReservedAttachmentNames(t *testing.T) {
	for _, name := range []string{"media", "chat_id", "message_id", "business_connection_id", "reply_markup", "message_thread_id", "direct_messages_topic_id", "reply_parameters", "disable_notification", "protect_content", "allow_paid_broadcast", "message_effect_id", "inline_message_id"} {
		for _, kind := range []string{"album", "edit", "thumbnail"} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				var reads, calls atomic.Int32
				c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, fixtureAlbum) })
				r := richEditProbeReader{reads: &reads, data: strings.NewReader("bytes")}
				var err error
				switch kind {
				case "album":
					_, err = c.Chat(parityChatID).SendMediaGroup(t.Context(), bot.SendMediaGroupParams{Media: []models.InputMedia{&models.InputMediaPhoto{Media: "attach://" + name, MediaAttachment: r}, &models.InputMediaPhoto{Media: "file-id"}}})
				case "edit":
					_, err = c.Chat(parityChatID).EditMessageMedia(t.Context(), bot.EditMessageMediaParams{MessageID: 42, Media: &models.InputMediaPhoto{Media: "attach://" + name, MediaAttachment: r}})
				case "thumbnail":
					_, err = c.Chat(parityChatID).SendMediaGroup(t.Context(), bot.SendMediaGroupParams{Media: []models.InputMedia{&models.InputMediaVideo{Media: "file-id", Thumbnail: &models.InputFileUpload{Filename: name, Data: r}}, &models.InputMediaPhoto{Media: "file-id"}}})
				}
				requireInvalid(t, err)
				if reads.Load() != 0 || calls.Load() != 0 {
					t.Fatal("reserved field reached I/O")
				}
			})
		}
	}
}

func TestMediaRejectsMissingResult(t *testing.T) {
	for _, tc := range []struct {
		name   string
		invoke func(context.Context, ChatClient) (*models.Message, error)
	}{
		{"photo", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendPhoto(ctx, bot.SendPhotoParams{Photo: fileRef("file-id")})
		}},
		{"animation", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendAnimation(ctx, bot.SendAnimationParams{Animation: fileRef("file-id")})
		}},
		{"voice", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendVoice(ctx, bot.SendVoiceParams{Voice: fileRef("file-id")})
		}},
		{"document", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendDocument(ctx, bot.SendDocumentParams{Document: fileRef("file-id")})
		}},
		{"video", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendVideo(ctx, bot.SendVideoParams{Video: fileRef("file-id")})
		}},
		{"video note", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendVideoNote(ctx, bot.SendVideoNoteParams{VideoNote: fileRef("file-id")})
		}},
		{"audio", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendAudio(ctx, bot.SendAudioParams{Audio: fileRef("file-id")})
		}},
		{"sticker", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendSticker(ctx, bot.SendStickerParams{Sticker: fileRef("file-id")})
		}},
		{"location", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendLocation(ctx, bot.SendLocationParams{})
		}},
		{"venue", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendVenue(ctx, bot.SendVenueParams{Title: "Place", Address: "Street"})
		}},
		{"contact", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendContact(ctx, bot.SendContactParams{PhoneNumber: "+12025550123", FirstName: "Person"})
		}},
		{"dice", func(ctx context.Context, c ChatClient) (*models.Message, error) {
			return c.SendDice(ctx, bot.SendDiceParams{})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, fixtureMessage) })
			msg, err := tc.invoke(t.Context(), c.Chat(parityChatID))
			requireProtocol(t, err)
			if msg != nil {
				t.Fatal("missing media result accepted")
			}
		})
	}
	t.Run("edit", func(t *testing.T) {
		c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, fixtureMessage) })
		r, err := c.Chat(parityChatID).EditMessageMedia(t.Context(), bot.EditMessageMediaParams{MessageID: 42, Media: &models.InputMediaPhoto{Media: "photo-id"}})
		requireProtocol(t, err)
		if r.Message != nil || r.Inline {
			t.Fatal("missing edited media accepted")
		}
	})
}

func TestMediaAlbumGroupIdentity(t *testing.T) {
	const head = `{"ok":true,"result":[{"message_id":42,"chat":{"id":-9007199254740993},"date":1,"photo":[{"file_id":"photo-id","file_unique_id":"unique-id","width":1,"height":1}]`
	const tail = `},{"message_id":43,"chat":{"id":-9007199254740993},"date":1,"photo":[{"file_id":"photo-id-2","file_unique_id":"unique-id-2","width":1,"height":1}]`
	for _, tc := range []struct {
		name, a, b string
		valid      bool
	}{
		{"matching", `,"media_group_id":"group-id"`, `,"media_group_id":"group-id"`, true},
		{"missing", "", "", false},
		{"mismatch", `,"media_group_id":"group-a"`, `,"media_group_id":"group-b"`, false},
		{"one missing", `,"media_group_id":"group-id"`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := head + tc.a + tail + tc.b + "}]}"
			c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, response) })
			r, err := c.Chat(parityChatID).SendMediaGroup(t.Context(), bot.SendMediaGroupParams{Media: []models.InputMedia{&models.InputMediaPhoto{Media: "a"}, &models.InputMediaPhoto{Media: "b"}}})
			if tc.valid {
				if err != nil || len(r) != 2 || r[0].MediaGroupID != "group-id" || r[1].MediaGroupID != "group-id" {
					t.Fatal("valid album rejected")
				}
			} else {
				requireProtocol(t, err)
				if r != nil {
					t.Fatal("invalid group accepted")
				}
			}
		})
	}
}

type mediaCancelWriter struct{ cancel context.CancelFunc }

func (w mediaCancelWriter) Write(p []byte) (int, error) { w.cancel(); return len(p), nil }

type mediaCloseErrorBody struct {
	io.Reader
	closed atomic.Int32
}

func (b *mediaCloseErrorBody) Close() error {
	b.closed.Add(1)
	return errors.New("private close failure")
}

func TestDownloadCancellationAndClose(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		body := &mediaTestBody{Reader: cancelMediaReader{cancel}}
		c, gets := downloadTestClient(t, fixtureFile, 200, 6, body)
		dst := new(bytes.Buffer)
		n, err := c.DownloadFile(ctx, "file-id", dst)
		var de *DeliveryError
		if n != 0 || dst.Len() != 0 || !errors.Is(err, context.Canceled) || !errors.As(err, &de) || de.Unknown || gets.Load() != 1 || body.closed.Load() != 1 {
			t.Fatal("read cancellation failed")
		}
	})
	t.Run("write", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		body := &mediaTestBody{Reader: strings.NewReader("abcdef")}
		c, gets := downloadTestClient(t, fixtureFile, 200, 6, body)
		n, err := c.DownloadFile(ctx, "file-id", mediaCancelWriter{cancel})
		var de *DeliveryError
		if n != 6 || !errors.Is(err, context.Canceled) || !errors.As(err, &de) || de.Unknown || gets.Load() != 1 || body.closed.Load() != 1 {
			t.Fatal("write cancellation failed")
		}
	})
	t.Run("close", func(t *testing.T) {
		body := &mediaCloseErrorBody{Reader: strings.NewReader("abcdef")}
		var gets atomic.Int32
		c, err := newClient(Bot{ID: 1, Token: "123:fixture"}, telegramEndpoint, mediaTestTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodPost {
				return fakeResponse(r, 200, int64(len(fixtureFile)), io.NopCloser(strings.NewReader(fixtureFile))), nil
			}
			gets.Add(1)
			return fakeResponse(r, 200, 6, body), nil
		}), DefaultTimeout)
		if err != nil {
			t.Fatal(err)
		}
		n, err := c.DownloadFile(t.Context(), "file-id", io.Discard)
		var de *DeliveryError
		if n != 6 || !errors.As(err, &de) || de.Kind != TransportError || de.Unknown || strings.Contains(err.Error(), "private") || gets.Load() != 1 || body.closed.Load() != 1 {
			t.Fatal("body close failure not handled")
		}
	})
}

type mediaOwnedReader struct {
	*strings.Reader
	closed bool
}

func (r *mediaOwnedReader) Close() error { r.closed = true; return nil }
func TestMediaReaderOwnership(t *testing.T) {
	for _, fail := range []bool{false, true} {
		r := &mediaOwnedReader{Reader: strings.NewReader("photo bytes")}
		response := fixturePhotoMessage
		if fail {
			response = `{"ok":false,"error_code":400}`
		}
		c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, response) })
		_, err := c.Chat(parityChatID).SendPhoto(t.Context(), bot.SendPhotoParams{Photo: &models.InputFileUpload{Filename: "a.jpg", Data: r}})
		if (err != nil) != fail || r.closed {
			t.Fatal("reader ownership changed")
		}
	}
}

const fixturePhotoMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"photo":[{"file_id":"photo-id","file_unique_id":"photo-unique","width":32,"height":24}]}}`
const fixtureAnimationMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"animation":{"file_id":"animation-id","file_unique_id":"animation-unique","width":32,"height":24,"duration":3}}}`
const fixtureVoiceMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"voice":{"file_id":"voice-id","file_unique_id":"voice-unique","duration":5}}}`
const fixtureDocumentMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"document":{"file_id":"document-id","file_unique_id":"document-unique","file_name":"sample.txt","mime_type":"text/plain"}}}`
const fixtureVideoMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"video":{"file_id":"video-id","file_unique_id":"video-unique","width":640,"height":480,"duration":10}}}`
const fixtureVideoNoteMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"video_note":{"file_id":"note-id","file_unique_id":"note-unique","length":128,"duration":6}}}`
const fixtureAudioMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"audio":{"file_id":"audio-id","file_unique_id":"audio-unique","title":"Track","performer":"Artist","duration":9}}}`
const fixtureStickerMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"sticker":{"file_id":"sticker-id","file_unique_id":"sticker-unique","type":"regular","width":32,"height":32,"is_animated":false,"is_video":false,"emoji":"🙂"}}}`
const fixtureLocationMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"location":{"latitude":0,"longitude":12.25,"horizontal_accuracy":3.5,"live_period":60,"heading":42,"proximity_alert_radius":25}}}`
const fixtureContactMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"contact":{"phone_number":"+12025550123","first_name":"Example","last_name":"Person","vcard":"BEGIN:VCARD\nEND:VCARD"}}}`
const fixtureDiceMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"dice":{"emoji":"🎲","value":4}}}`
const fixtureVenueMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"venue":{"location":{"latitude":1.5,"longitude":2.5},"title":"Place","address":"Example Street","foursquare_id":"square-id","foursquare_type":"category","google_place_id":"place-id","google_place_type":"type"}}}`
const fixtureBusinessPhotoMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"photo":[{"file_id":"photo-id","file_unique_id":"photo-unique","width":32,"height":24}],"business_connection_id":"business-fixture"}}`
const fixtureAlbum = `{"ok":true,"result":[{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"photo":[{"file_id":"photo-id","file_unique_id":"photo-unique","width":32,"height":24}],"media_group_id":"group-id"},{"message_id":43,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"video":{"file_id":"video-id","file_unique_id":"video-unique","width":640,"height":480,"duration":10},"media_group_id":"group-id"}]}`
const fixturePhotoAlbum = `{"ok":true,"result":[{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"photo":[{"file_id":"photo-id","file_unique_id":"photo-unique","width":32,"height":24}],"media_group_id":"group-id"},{"message_id":43,"chat":{"id":-9007199254740993,"type":"private"},"date":1,"photo":[{"file_id":"photo-2-id","file_unique_id":"photo-2-unique","width":48,"height":36}],"media_group_id":"group-id"}]}`

func fileRef(s string) models.InputFile { return &models.InputFileString{Data: s} }

func registerMediaParity(t *testing.T) {
	t.Run("api-send-photo", parityPhoto)
	t.Run("api-send-animation", parityAnimation)
	t.Run("api-send-voice", parityVoice)
	t.Run("api-send-document", parityDocument)
	t.Run("api-send-video", parityVideo)
	t.Run("api-send-video-note", parityVideoNote)
	t.Run("api-send-audio", parityAudio)
	t.Run("api-send-sticker", paritySticker)
	t.Run("api-send-location", parityLocation)
	t.Run("api-send-contact", parityContact)
	t.Run("api-send-dice", parityDice)
	t.Run("api-send-venue", parityVenue)
	t.Run("api-send-media-group", parityAlbum)
	t.Run("api-edit-message-caption", parityEditCaption)
	// api-edit-message-media remains unresolved: PHP also emits video_note,
	// which the pinned SDK and documented Bot API cannot represent.
	t.Run("api-get-file", parityGetFile)
	t.Run("file-download", parityDownload)
	t.Run("media-options", parityMediaOptions)
}

func parityPhoto(t *testing.T) {
	upload := &models.InputFileUpload{Filename: "photo.jpg", Data: strings.NewReader("photo bytes")}
	c := parityMultipart(t, "sendPhoto", map[string]string{
		"chat_id": parityChatID, "caption": "caption", "parse_mode": "HTML", "has_spoiler": "true",
	}, map[string]expectedUpload{"photo": {"photo.jpg", "photo bytes"}}, fixturePhotoMessage)
	original := upload.Data
	msg, err := c.Chat(parityChatID).SendPhoto(t.Context(), bot.SendPhotoParams{Photo: upload, Caption: "caption", ParseMode: models.ParseModeHTML, HasSpoiler: true})
	requireMessage(t, msg, err)
	if len(msg.Photo) != 1 || msg.Photo[0].FileID != "photo-id" || msg.Photo[0].Width != 32 {
		t.Fatal("typed photo result not preserved")
	}
	if upload.Data != original || upload.Filename != "photo.jpg" {
		t.Fatal("caller upload mutated")
	}
}

func parityAnimation(t *testing.T) {
	c := parityMultipart(t, "sendAnimation", map[string]string{
		"chat_id": parityChatID, "animation": "animation-id", "duration": "3", "width": "32", "height": "24",
	}, map[string]expectedUpload{"thumbnail": {"thumb.jpg", "thumb bytes"}}, fixtureAnimationMessage)
	msg, err := c.Chat(parityChatID).SendAnimation(t.Context(), bot.SendAnimationParams{Animation: fileRef("animation-id"), Duration: 3, Width: 32, Height: 24,
		Thumbnail: &models.InputFileUpload{Filename: "thumb.jpg", Data: strings.NewReader("thumb bytes")},
	})
	requireMessage(t, msg, err)
	if msg.Animation == nil || msg.Animation.FileID != "animation-id" || msg.Animation.Duration != 3 {
		t.Fatal("typed animation result not preserved")
	}
}

func parityVoice(t *testing.T) {
	c := parityWire(t, "sendVoice", map[string]string{"chat_id": parityChatID, "voice": "voice-id", "duration": "5", "caption": "voice"}, fixtureVoiceMessage)
	msg, err := c.Chat(parityChatID).SendVoice(t.Context(), bot.SendVoiceParams{Voice: fileRef("voice-id"), Duration: 5, Caption: "voice"})
	requireMessage(t, msg, err)
	if msg.Voice == nil || msg.Voice.FileID != "voice-id" || msg.Voice.Duration != 5 {
		t.Fatal("typed voice result not preserved")
	}
}

func parityDocument(t *testing.T) {
	c := parityMultipart(t, "sendDocument", map[string]string{
		"chat_id": parityChatID, "disable_content_type_detection": "true", "caption": "document",
	}, map[string]expectedUpload{"document": {"sample.txt", "sample bytes"}}, fixtureDocumentMessage)
	msg, err := c.Chat(parityChatID).SendDocument(t.Context(), bot.SendDocumentParams{
		Document: &models.InputFileUpload{Filename: "sample.txt", Data: strings.NewReader("sample bytes")}, Caption: "document", DisableContentTypeDetection: true,
	})
	requireMessage(t, msg, err)
	if msg.Document == nil || msg.Document.FileID != "document-id" || msg.Document.FileName != "sample.txt" {
		t.Fatal("typed document result not preserved")
	}
}

func parityVideo(t *testing.T) {
	c := parityMultipart(t, "sendVideo", map[string]string{
		"chat_id": parityChatID, "video": "https://example.com/video.mp4", "supports_streaming": "true", "duration": "10", "width": "640", "height": "480",
	}, map[string]expectedUpload{"thumbnail": {"thumb.jpg", "thumb"}, "cover": {"cover.jpg", "cover"}}, fixtureVideoMessage)
	msg, err := c.Chat(parityChatID).SendVideo(t.Context(), bot.SendVideoParams{
		Video: fileRef("https://example.com/video.mp4"), SupportsStreaming: true, Duration: 10, Width: 640, Height: 480,
		Thumbnail: &models.InputFileUpload{Filename: "thumb.jpg", Data: strings.NewReader("thumb")},
		Cover:     &models.InputFileUpload{Filename: "cover.jpg", Data: strings.NewReader("cover")},
	})
	requireMessage(t, msg, err)
	if msg.Video == nil || msg.Video.FileID != "video-id" || msg.Video.Width != 640 {
		t.Fatal("typed video result not preserved")
	}
}

func parityVideoNote(t *testing.T) {
	c := parityWire(t, "sendVideoNote", map[string]string{"chat_id": parityChatID, "video_note": "note-id", "duration": "6", "length": "128"}, fixtureVideoNoteMessage)
	msg, err := c.Chat(parityChatID).SendVideoNote(t.Context(), bot.SendVideoNoteParams{VideoNote: fileRef("note-id"), Duration: 6, Length: 128})
	requireMessage(t, msg, err)
	if msg.VideoNote == nil || msg.VideoNote.FileID != "note-id" || msg.VideoNote.Length != 128 {
		t.Fatal("typed videonote result not preserved")
	}
}

func parityAudio(t *testing.T) {
	c := parityWire(t, "sendAudio", map[string]string{"chat_id": parityChatID, "audio": "audio-id", "title": "Track", "performer": "Artist", "duration": "9", "caption": "audio"}, fixtureAudioMessage)
	msg, err := c.Chat(parityChatID).SendAudio(t.Context(), bot.SendAudioParams{Audio: fileRef("audio-id"), Title: "Track", Performer: "Artist", Duration: 9, Caption: "audio"})
	requireMessage(t, msg, err)
	if msg.Audio == nil || msg.Audio.FileID != "audio-id" || msg.Audio.Title != "Track" {
		t.Fatal("typed audio result not preserved")
	}
}

func paritySticker(t *testing.T) {
	c := parityWire(t, "sendSticker", map[string]string{"chat_id": parityChatID, "sticker": "sticker-id", "emoji": "🙂"}, fixtureStickerMessage)
	msg, err := c.Chat(parityChatID).SendSticker(t.Context(), bot.SendStickerParams{Sticker: fileRef("sticker-id"), Emoji: "🙂"})
	requireMessage(t, msg, err)
	if msg.Sticker == nil || msg.Sticker.FileID != "sticker-id" || msg.Sticker.Emoji != "🙂" {
		t.Fatal("typed sticker result not preserved")
	}
}

func parityLocation(t *testing.T) {
	c := parityWire(t, "sendLocation", map[string]string{"chat_id": parityChatID, "latitude": "0", "longitude": "12.25", "horizontal_accuracy": "3.5", "live_period": "60", "heading": "42", "proximity_alert_radius": "25"}, fixtureLocationMessage)
	msg, err := c.Chat(parityChatID).SendLocation(t.Context(), bot.SendLocationParams{Latitude: 0, Longitude: 12.25, HorizontalAccuracy: 3.5, LivePeriod: 60, Heading: 42, ProximityAlertRadius: 25})
	requireMessage(t, msg, err)
	if msg.Location == nil || msg.Location.Latitude != 0 || msg.Location.Longitude != 12.25 {
		t.Fatal("typed location result not preserved")
	}
}

func parityContact(t *testing.T) {
	c := parityWire(t, "sendContact", map[string]string{"chat_id": parityChatID, "phone_number": "+12025550123", "first_name": "Example", "last_name": "Person", "vcard": "BEGIN:VCARD\nEND:VCARD"}, fixtureContactMessage)
	msg, err := c.Chat(parityChatID).SendContact(t.Context(), bot.SendContactParams{PhoneNumber: "+12025550123", FirstName: "Example", LastName: "Person", VCard: "BEGIN:VCARD\nEND:VCARD"})
	requireMessage(t, msg, err)
	if msg.Contact == nil || msg.Contact.PhoneNumber != "+12025550123" || msg.Contact.FirstName != "Example" {
		t.Fatal("typed contact result not preserved")
	}
}

func parityDice(t *testing.T) {
	c := parityWire(t, "sendDice", map[string]string{"chat_id": parityChatID, "emoji": "🎲"}, fixtureDiceMessage)
	msg, err := c.Chat(parityChatID).SendDice(t.Context(), bot.SendDiceParams{Emoji: "🎲"})
	requireMessage(t, msg, err)
	if msg.Dice == nil || msg.Dice.Emoji != "🎲" || msg.Dice.Value != 4 {
		t.Fatal("typed dice result not preserved")
	}
}

func parityVenue(t *testing.T) {
	c := parityWire(t, "sendVenue", map[string]string{
		"chat_id": parityChatID, "latitude": "1.5", "longitude": "2.5", "title": "Place", "address": "Example Street", "foursquare_id": "square-id", "foursquare_type": "category", "google_place_id": "place-id", "google_place_type": "type",
	}, fixtureVenueMessage)
	msg, err := c.Chat(parityChatID).SendVenue(t.Context(), bot.SendVenueParams{Latitude: 1.5, Longitude: 2.5, Title: "Place", Address: "Example Street", FoursquareID: "square-id", FoursquareType: "category", GooglePlaceID: "place-id", GooglePlaceType: "type"})
	requireMessage(t, msg, err)
	if msg.Venue == nil || msg.Venue.Title != "Place" || msg.Venue.Location.Longitude != 2.5 {
		t.Fatal("typed venue result not preserved")
	}
}

func parityAlbum(t *testing.T) {
	photoReader := strings.NewReader("photo bytes")
	thumbReader := strings.NewReader("thumb bytes")
	photo := &models.InputMediaPhoto{Media: "attach://photo.jpg", Caption: "photo", MediaAttachment: photoReader}
	thumbnail := &models.InputFileUpload{Filename: "thumb.jpg", Data: thumbReader}
	video := &models.InputMediaVideo{Media: "video-id", Thumbnail: thumbnail, Caption: "video"}
	c := parityMultipart(t, "sendMediaGroup", map[string]string{
		"chat_id": parityChatID, "media": `[{"type":"photo","media":"attach://photo.jpg","caption":"photo"},{"type":"video","media":"video-id","thumbnail":"attach://thumb.jpg","caption":"video"}]`,
		"message_thread_id": "7", "disable_notification": "true",
	}, map[string]expectedUpload{"photo.jpg": {"photo.jpg", "photo bytes"}, "thumb.jpg": {"thumb.jpg", "thumb bytes"}}, fixtureAlbum)
	items := []models.InputMedia{photo, video}
	result, err := c.Chat(parityChatID).SendMediaGroup(t.Context(), bot.SendMediaGroupParams{Media: items, MessageThreadID: 7, DisableNotification: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 || result[0].ID != 42 || result[1].ID != 43 || result[0].MediaGroupID != "group-id" || result[1].MediaGroupID != "group-id" || len(result[0].Photo) != 1 || result[0].Photo[0].FileID != "photo-id" || result[1].Video == nil || result[1].Video.FileID != "video-id" || photo.MediaAttachment != photoReader || video.Thumbnail != thumbnail || thumbnail.Data != thumbReader || items[0] != photo || items[1] != video {
		t.Fatal("wrong album result or mutated input")
	}
}

func parityEditCaption(t *testing.T) {
	t.Run("chat", func(t *testing.T) {
		c := parityWire(t, "editMessageCaption", map[string]string{
			"chat_id": parityChatID, "message_id": "42", "caption": "<b>caption</b>", "parse_mode": "HTML", "show_caption_above_media": "true",
		}, fixturePhotoMessage)
		r, err := c.Chat(parityChatID).EditMessageCaption(t.Context(), bot.EditMessageCaptionParams{MessageID: 42, Caption: "<b>caption</b>", ParseMode: models.ParseModeHTML, ShowCaptionAboveMedia: true})
		requireEdit(t, r, err, false)
	})
	t.Run("inline clear", func(t *testing.T) {
		c := parityWire(t, "editMessageCaption", map[string]string{"inline_message_id": "inline-id"}, parityOK)
		r, err := c.EditInlineMessageCaption(t.Context(), bot.EditMessageCaptionParams{InlineMessageID: "inline-id"})
		requireEdit(t, r, err, true)
	})
}

// TestMediaEditWire verifies the implemented media variants without claiming
// completion of the unresolved full PHP edit-media contract.
func TestMediaEditWire(t *testing.T) {
	t.Run("chat upload", func(t *testing.T) {
		c := parityMultipart(t, "editMessageMedia", map[string]string{
			"chat_id": parityChatID, "message_id": "42", "media": `{"type":"document","media":"attach://file.txt","caption":"new","disable_content_type_detection":true}`,
		}, map[string]expectedUpload{"file.txt": {"file.txt", "file contents"}}, fixtureDocumentMessage)
		media := &models.InputMediaDocument{Media: "attach://file.txt", Caption: "new", DisableContentTypeDetection: true, MediaAttachment: strings.NewReader("file contents")}
		original := media.MediaAttachment
		result, err := c.Chat(parityChatID).EditMessageMedia(t.Context(), bot.EditMessageMediaParams{MessageID: 42, Media: media})
		requireEdit(t, result, err, false)
		if result.Message.Document == nil || result.Message.Document.FileID != "document-id" {
			t.Fatal("missing edited document")
		}
		if media.MediaAttachment != original {
			t.Fatal("mutated caller media")
		}
	})
	t.Run("inline ref", func(t *testing.T) {
		c := parityWire(t, "editMessageMedia", map[string]string{
			"inline_message_id": "inline-id", "media": `{"type":"photo","media":"photo-id","caption":"new"}`,
		}, parityOK)
		r, err := c.EditInlineMessageMedia(t.Context(), bot.EditMessageMediaParams{InlineMessageID: "inline-id", Media: &models.InputMediaPhoto{Media: "photo-id", Caption: "new"}})
		requireEdit(t, r, err, true)
	})
	for _, tc := range []struct {
		name, wire string
		media      models.InputMedia
		response   string
	}{
		{"animation", `{"type":"animation","media":"animation-id","duration":3}`, &models.InputMediaAnimation{Media: "animation-id", Duration: 3}, fixtureAnimationMessage},
		{"video", `{"type":"video","media":"video-id","supports_streaming":true}`, &models.InputMediaVideo{Media: "video-id", SupportsStreaming: true}, fixtureVideoMessage},
		{"audio", `{"type":"audio","media":"audio-id","title":"Track"}`, &models.InputMediaAudio{Media: "audio-id", Title: "Track"}, fixtureAudioMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := parityWire(t, "editMessageMedia", map[string]string{"chat_id": parityChatID, "message_id": "42", "media": tc.wire}, tc.response)
			r, err := c.Chat(parityChatID).EditMessageMedia(t.Context(), bot.EditMessageMediaParams{MessageID: 42, Media: tc.media})
			requireEdit(t, r, err, false)
		})
	}
}

func parityMediaOptions(t *testing.T) {
	c := parityWire(t, "sendPhoto", map[string]string{
		"chat_id": parityChatID, "photo": "photo-id", "business_connection_id": "business-fixture", "message_thread_id": "7", "disable_notification": "true", "protect_content": "true",
		"reply_parameters": `{"message_id":42,"chat_id":-9007199254740994}`, "reply_markup": `{"inline_keyboard":[]}`,
		"caption": "hello", "caption_entities": `[{"type":"bold","offset":0,"length":5}]`,
	}, fixtureBusinessPhotoMessage)
	params := bot.SendPhotoParams{
		Photo: fileRef("photo-id"), BusinessConnectionID: "business-fixture", MessageThreadID: 7, DisableNotification: true, ProtectContent: true,
		ReplyParameters: &models.ReplyParameters{MessageID: 42, ChatID: int64(-9007199254740994)},
		ReplyMarkup:     models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
		Caption:         "hello", CaptionEntities: []models.MessageEntity{{Type: models.MessageEntityTypeBold, Offset: 0, Length: 5}},
	}
	msg, err := c.Chat(parityChatID).SendPhoto(t.Context(), params)
	requireMessage(t, msg, err)
	if msg.BusinessConnectionID != "business-fixture" || params.ChatID != nil || params.ReplyParameters.ChatID != int64(-9007199254740994) {
		t.Fatal("scope or caller params corrupted")
	}
}
