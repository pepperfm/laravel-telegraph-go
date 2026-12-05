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

const fixtureFile = `{"ok":true,"result":{"file_id":"file-id","file_unique_id":"unique-id","file_size":6,"file_path":"photos/file.jpg"}}`

func parityGetFile(t *testing.T) {
	c := parityWire(t, "getFile", map[string]string{"file_id": "file-id"}, fixtureFile)
	file, err := c.GetFile(t.Context(), "file-id")
	if err != nil {
		t.Fatal(err)
	}
	if file == nil || file.FileID != "file-id" || file.FileUniqueID != "unique-id" || file.FilePath != "photos/file.jpg" || file.FileSize != 6 {
		t.Fatal("wrong file metadata")
	}
}

type observedWriter struct {
	bytes.Buffer
	closed bool
}

func (w *observedWriter) Close() error { w.closed = true; return nil }

func parityDownload(t *testing.T) {
	var meta, binary atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			meta.Add(1)
			if !strings.HasSuffix(r.URL.Path, "/getFile") || r.ParseMultipartForm(1<<20) != nil || r.FormValue("file_id") != "file-id" {
				t.Error("wrong getFile request")
			}
			if r.MultipartForm != nil {
				if err := r.MultipartForm.RemoveAll(); err != nil {
					t.Error("multipart cleanup")
				}
			}
			reply(t, w, 200, fixtureFile)
		case http.MethodGet:
			binary.Add(1)
			if r.URL.Path != "/file/bot123:fixture/photos/file.jpg" || r.URL.RawQuery != "" {
				t.Error("wrong binary request")
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			reply(t, w, 200, "abcdef")
		default:
			t.Error("unexpected method")
		}
	})
	dst := &observedWriter{}
	n, err := c.DownloadFile(t.Context(), "file-id", dst)
	if err != nil {
		t.Fatal(err)
	}
	if n != 6 || dst.String() != "abcdef" || dst.closed || meta.Load() != 1 || binary.Load() != 1 {
		t.Fatal("wrong download bytes, ownership or request count")
	}
}

type mediaTestTransport func(*http.Request) (*http.Response, error)

func (f mediaTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type mediaTestBody struct {
	io.Reader
	closed atomic.Int32
}

func (b *mediaTestBody) Close() error { b.closed.Add(1); return nil }

func fakeResponse(r *http.Request, status int, length int64, body io.ReadCloser) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: body, ContentLength: length, Request: r}
}

func downloadTestClient(t *testing.T, metadata string, status int, length int64, body *mediaTestBody) (*Client, *atomic.Int32) {
	t.Helper()
	var downloads atomic.Int32
	transport := mediaTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			return fakeResponse(r, 200, int64(len(metadata)), io.NopCloser(strings.NewReader(metadata))), nil
		}
		downloads.Add(1)
		response := fakeResponse(r, status, length, body)
		if status == 307 {
			response.Header.Set("Location", "https://example.com/redirect")
		}
		return response, nil
	})
	c, err := NewClientWithTransport(Bot{ID: 1, Token: "123:fixture"}, 0, transport)
	if err != nil {
		t.Fatal(err)
	}
	return c, &downloads
}

type zeroMediaReader struct{}

func (zeroMediaReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type shortMediaWriter struct{}

func (shortMediaWriter) Write(p []byte) (int, error) { return min(2, len(p)), nil }

func TestDownloadFailures(t *testing.T) {
	for _, tc := range []struct {
		name, metadata string
		status         int
		length         int64
		data           io.Reader
		writes         int64
		gets           int32
		kind           ErrorKind
	}{
		{"traversal", strings.Replace(fixtureFile, "photos/file.jpg", "../file.jpg", 1), 200, 6, strings.NewReader("abcdef"), 0, 0, ProtocolError},
		{"encoded traversal", strings.Replace(fixtureFile, "photos/file.jpg", "photos/%2e%2e/file.jpg", 1), 200, 6, strings.NewReader("abcdef"), 0, 0, ProtocolError},
		{"absolute path", strings.Replace(fixtureFile, "photos/file.jpg", "/file.jpg", 1), 200, 6, strings.NewReader("abcdef"), 0, 0, ProtocolError},
		{"missing path", strings.Replace(fixtureFile, "photos/file.jpg", "", 1), 200, 6, strings.NewReader("abcdef"), 0, 0, ValidationError},
		{"metadata too large", strings.Replace(fixtureFile, "\"file_size\":6", "\"file_size\":20971521", 1), 200, 6, strings.NewReader("abcdef"), 0, 0, ValidationError},
		{"redirect", fixtureFile, 307, 6, strings.NewReader("abcdef"), 0, 1, HTTPError},
		{"partial response", fixtureFile, 206, 6, strings.NewReader("abcdef"), 0, 1, HTTPError},
		{"oversized length", fixtureFile, 200, 7, strings.NewReader("abcdefg"), 0, 1, ProtocolError},
		{"short content", fixtureFile, 200, -1, strings.NewReader("abc"), 3, 1, ProtocolError},
		{"unknown length overflow", strings.Replace(fixtureFile, "\"file_size\":6,", "", 1), 200, -1, io.LimitReader(zeroMediaReader{}, MaxDownloadBytes+1), MaxDownloadBytes, 1, ProtocolError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &mediaTestBody{Reader: tc.data}
			c, gets := downloadTestClient(t, tc.metadata, tc.status, tc.length, body)
			n, err := c.DownloadFile(t.Context(), "file-id", io.Discard)
			var de *DeliveryError
			if !errors.As(err, &de) || de.Kind != tc.kind || n != tc.writes || gets.Load() != tc.gets || body.closed.Load() != tc.gets {
				t.Fatalf("unexpected result: n=%d gets=%d close=%d err=%v", n, gets.Load(), body.closed.Load(), err)
			}
		})
	}
	t.Run("short writer", func(t *testing.T) {
		body := &mediaTestBody{Reader: strings.NewReader("abcdef")}
		c, gets := downloadTestClient(t, fixtureFile, 200, 6, body)
		n, err := c.DownloadFile(t.Context(), "file-id", shortMediaWriter{})
		var de *DeliveryError
		if n != 2 || !errors.As(err, &de) || de.Kind != TransportError || gets.Load() != 1 || body.closed.Load() != 1 {
			t.Fatal("partial write not reported")
		}
	})
}

type cancelMediaReader struct{ cancel context.CancelFunc }

func (r cancelMediaReader) Read(p []byte) (int, error) { r.cancel(); return copy(p, "x"), nil }

type errorMediaReader struct{}

func (errorMediaReader) Read([]byte) (int, error) {
	return 0, errors.New("synthetic private reader error")
}

func TestMediaUploadBudget(t *testing.T) {
	t.Run("shared budget", func(t *testing.T) {
		budget := newUploadBudget(t.Context())
		budget.remaining = 5
		a, err := budget.reader(strings.NewReader("abc"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := budget.reader(strings.NewReader("def"))
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, a)
		if n != 3 || err != nil {
			t.Fatal("first upload failed")
		}
		_, err = io.Copy(io.Discard, b)
		requireInvalid(t, err)
	})
	t.Run("exact boundary", func(t *testing.T) {
		budget := newUploadBudget(t.Context())
		budget.remaining = 3
		reader, err := budget.reader(strings.NewReader("abc"))
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, reader)
		if n != 3 || err != nil || budget.remaining != 0 {
			t.Fatal("exact limit rejected")
		}
	})
	t.Run("real album aggregate", func(t *testing.T) {
		var calls atomic.Int32
		c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, fixtureAlbum) })
		params := bot.SendMediaGroupParams{Media: []models.InputMedia{
			&models.InputMediaPhoto{Media: "attach://a.jpg", MediaAttachment: io.LimitReader(zeroMediaReader{}, MaxUploadBytes/2)},
			&models.InputMediaPhoto{Media: "attach://b.jpg", MediaAttachment: io.LimitReader(zeroMediaReader{}, MaxUploadBytes/2+1)},
		}}
		result, err := c.Chat(parityChatID).SendMediaGroup(t.Context(), params)
		requireInvalid(t, err)
		if result != nil || calls.Load() != 0 {
			t.Fatal("oversized album reached transport")
		}
	})
	t.Run("cancel during read", func(t *testing.T) {
		var calls atomic.Int32
		c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, fixtureMessage) })
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		msg, err := c.Chat(parityChatID).SendPhoto(ctx, bot.SendPhotoParams{Photo: &models.InputFileUpload{Filename: "a.jpg", Data: cancelMediaReader{cancel}}})
		var de *DeliveryError
		if msg != nil || !errors.Is(err, context.Canceled) || !errors.As(err, &de) || de.Unknown || calls.Load() != 0 {
			t.Fatal("upload cancellation failed")
		}
	})
	t.Run("reader error", func(t *testing.T) {
		var calls atomic.Int32
		c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, fixtureMessage) })
		_, err := c.Chat(parityChatID).SendDocument(t.Context(), bot.SendDocumentParams{Document: &models.InputFileUpload{Filename: "a.txt", Data: errorMediaReader{}}})
		var de *DeliveryError
		if !errors.As(err, &de) || de.Kind != TransportError || de.Unknown || strings.Contains(err.Error(), "private") || calls.Load() != 0 {
			t.Fatal("reader error leaked or request reached transport")
		}
	})
}

func TestMediaValidation(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, fixtureMessage) })
	chat := c.Chat(parityChatID)
	for _, tc := range []struct {
		name   string
		invoke func() error
	}{
		{"missing file", func() error { _, err := chat.SendPhoto(t.Context(), bot.SendPhotoParams{}); return err }},
		{"typed nil file", func() error {
			var f *models.InputFileUpload
			_, err := chat.SendPhoto(t.Context(), bot.SendPhotoParams{Photo: f})
			return err
		}},
		{"typed nil reader", func() error {
			var r *strings.Reader
			_, err := chat.SendPhoto(t.Context(), bot.SendPhotoParams{Photo: &models.InputFileUpload{Filename: "a.jpg", Data: r}})
			return err
		}},
		{"bad filename", func() error {
			_, err := chat.SendPhoto(t.Context(), bot.SendPhotoParams{Photo: &models.InputFileUpload{Filename: "../a.jpg", Data: strings.NewReader("x")}})
			return err
		}},
		{"conflicting scope", func() error {
			_, err := chat.SendVideo(t.Context(), bot.SendVideoParams{ChatID: "123", Video: fileRef("file-id")})
			return err
		}},
		{"inline upload", func() error {
			_, err := c.EditInlineMessageMedia(t.Context(), bot.EditMessageMediaParams{InlineMessageID: "inline-id", Media: &models.InputMediaPhoto{Media: "attach://a.jpg", MediaAttachment: strings.NewReader("x")}})
			return err
		}},
		{"nil media", func() error {
			var m *models.InputMediaPhoto
			_, err := chat.EditMessageMedia(t.Context(), bot.EditMessageMediaParams{MessageID: 42, Media: m})
			return err
		}},
		{"invalid album count", func() error {
			_, err := chat.SendMediaGroup(t.Context(), bot.SendMediaGroupParams{Media: []models.InputMedia{&models.InputMediaPhoto{Media: "file-id"}}})
			return err
		}},
		{"mixed album", func() error {
			_, err := chat.SendMediaGroup(t.Context(), bot.SendMediaGroupParams{Media: []models.InputMedia{&models.InputMediaPhoto{Media: "file-id"}, &models.InputMediaAudio{Media: "audio-id"}}})
			return err
		}},
		{"duplicate attach", func() error {
			_, err := chat.SendMediaGroup(t.Context(), bot.SendMediaGroupParams{Media: []models.InputMedia{
				&models.InputMediaPhoto{Media: "attach://a.jpg", MediaAttachment: strings.NewReader("x")},
				&models.InputMediaPhoto{Media: "attach://a.jpg", MediaAttachment: strings.NewReader("y")},
			}})
			return err
		}},
		{"invalid coordinates", func() error {
			_, err := chat.SendLocation(t.Context(), bot.SendLocationParams{Latitude: 91})
			return err
		}},
		{"invalid file writer", func() error { var dst *bytes.Buffer; _, err := c.DownloadFile(t.Context(), "file-id", dst); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) { requireInvalid(t, tc.invoke()) })
	}
	if calls.Load() != 0 {
		t.Fatal("invalid request reached transport")
	}
}

func TestMediaAlbumResponse(t *testing.T) {
	for _, response := range []string{
		`{"ok":true,"result":[]}`,
		`{"ok":true,"result":[null,null]}`,
		strings.Replace(fixturePhotoAlbum, `"message_id":43`, `"message_id":42`, 1),
		fixtureAlbum,
		strings.Replace(fixturePhotoAlbum, `"message_id":43,"chat":{"id":-9007199254740993`, `"message_id":43,"chat":{"id":123`, 1),
	} {
		c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, response) })
		result, err := c.Chat(parityChatID).SendMediaGroup(t.Context(), bot.SendMediaGroupParams{Media: []models.InputMedia{&models.InputMediaPhoto{Media: "a"}, &models.InputMediaPhoto{Media: "b"}}})
		requireProtocol(t, err)
		if result != nil {
			t.Fatal("invalid album returned")
		}
	}
}
