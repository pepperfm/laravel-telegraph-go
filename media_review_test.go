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
