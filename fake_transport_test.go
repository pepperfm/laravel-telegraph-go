package telegraph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"go.laravel.com/console"
)

func fakeFixture(t *testing.T, f *FakeTransport) *Client {
	t.Helper()
	c, err := NewClientWithTransport(Bot{ID: 1, Token: "123:fixture"}, 0, f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	return c
}

func fakeReplyJSON(t *testing.T, f *FakeTransport, method, body string) {
	t.Helper()
	if err := f.Reply(method, 200, []byte(body)); err != nil {
		t.Fatal(err)
	}
}

func TestOfflineFake(t *testing.T) {
	f := NewFakeTransport()
	c := fakeFixture(t, f)
	other := NewFakeTransport()
	const msg = `{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}}`
	fakeReplyJSON(t, f, "sendMessage", msg)
	if _, err := c.Chat("123").Send(t.Context(), HTML("<b>fixture</b>").Silent().Keyboard(NewKeyboard().Row(NewButton("Open").Action("open")))); err != nil {
		t.Fatal(err)
	}
	if !f.Sent("sendMessage", map[string]string{"chat_id": "123", "text": "<b>fixture</b>", "parse_mode": "HTML", "disable_notification": "true"}) || f.Sent("sendMessage", map[string]string{"text": "absent"}) || other.Sent("sendMessage", nil) {
		t.Fatal("sent/absence assertion")
	}
	records := f.Requests()
	if len(records) != 1 || records[0].BotID != 123 {
		t.Fatal("request identity")
	}
	records[0].Fields["text"] = "changed"
	if !f.Sent("sendMessage", map[string]string{"text": "<b>fixture</b>"}) {
		t.Fatal("capture aliases caller")
	}
	if _, err := c.GetMe(t.Context()); err == nil {
		t.Fatal("unconfigured response did not fail closed")
	}
	var d *DeliveryError
	if err := f.Fail("sendMessage"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Chat("123").Send(t.Context(), Text("failure")); !errors.As(err, &d) || !d.Unknown || d.Kind != TransportError {
		t.Fatal("transport failure", err)
	}
	fakeReplyJSON(t, f, "sendMessage", `{"ok":false,"error_code":429,"description":"fixture-private","parameters":{"retry_after":3}}`)
	if _, err := c.Chat("123").Send(t.Context(), Text("rate limit")); !errors.As(err, &d) || d.Code != 429 || d.RetryAfter != 3 || strings.Contains(err.Error(), "fixture-private") {
		t.Fatal("API error", err)
	}
	f.Reset()
	if len(f.Requests()) != 0 || f.Sent("sendMessage", nil) {
		t.Fatal("reset failed")
	}
	if _, err := c.Chat("123").Send(t.Context(), Text("after reset")); !errors.As(err, &d) || d.Code != 429 {
		t.Fatal("reset removed reply", err)
	}
}

func TestOfflineFakeMediaAndRedaction(t *testing.T) {
	f := NewFakeTransport()
	c := fakeFixture(t, f)
	fakeReplyJSON(t, f, "sendDocument", `{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"},"date":1,"document":{"file_id":"fixture_file","file_unique_id":"unique"}}}`)
	if _, err := c.Chat("123").SendDocument(t.Context(), bot.SendDocumentParams{Document: &models.InputFileUpload{Filename: "report.txt", Data: strings.NewReader("fixture bytes")}}); err != nil {
		t.Fatal(err)
	}
	r := f.Requests()[0]
	if !r.Files["document"].Matches("report.txt", []byte("fixture bytes")) {
		t.Fatal("attachment bytes mismatch")
	}
	r.Files["document"] = FakeFile{}
	if !f.Requests()[0].Files["document"].Matches("report.txt", []byte("fixture bytes")) {
		t.Fatal("file capture aliases caller")
	}
	if err := f.ReplyResult("setWebhook", true); err != nil {
		t.Fatal(err)
	}
	if err := c.RegisterWebhook(t.Context(), "https://example.test"+webhookPath(1), fixtureWebhookKey, false); err != nil {
		t.Fatal(err)
	}
	if !f.Sent("setWebhook", map[string]string{"secret_token": "[redacted]"}) {
		t.Fatal("secret retained")
	}
	fakeReplyJSON(t, f, "sendMessage", `{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}}`)
	if _, err := c.Chat("123").Send(t.Context(), Text("123:fixture")); err != nil {
		t.Fatal(err)
	}
	if !f.Sent("sendMessage", map[string]string{"text": "[redacted]"}) {
		t.Fatal("bot credential retained")
	}
	raw, err := json.Marshal(f.Requests())
	if err != nil || bytes.Contains(raw, []byte(fixtureWebhookKey)) || bytes.Contains(raw, []byte("123:fixture")) {
		t.Fatal("credential capture")
	}
	if strings.Contains(fmt.Sprintf("%+v %#v", f, r), "fixture bytes") {
		t.Fatal("format leaked content")
	}
	fakeReplyJSON(t, f, "getFile", `{"ok":true,"result":{"file_id":"fixture_file","file_unique_id":"unique","file_path":"docs/a.txt","file_size":6}}`)
	if err := f.Reply(FakeDownloadMethod, 200, []byte("binary")); err != nil {
		t.Fatal(err)
	}
	var dst bytes.Buffer
	if n, err := c.DownloadFile(t.Context(), "fixture_file", &dst); err != nil || n != 6 || dst.String() != "binary" {
		t.Fatal("binary fixture", err)
	}
	if !f.Sent("getFile", map[string]string{"file_id": "fixture_file"}) || !f.Sent(FakeDownloadMethod, nil) || f.Requests()[len(f.Requests())-1].FilePath != "docs/a.txt" {
		t.Fatal("download assertions")
	}
}

func TestOfflineFakeConcurrent(t *testing.T) {
	f := NewFakeTransport()
	c := fakeFixture(t, f)
	fakeReplyJSON(t, f, "sendMessage", `{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}}`)
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			if _, err := c.Chat("123").Send(t.Context(), Text(fmt.Sprintf("fixture %d", i))); err != nil {
				t.Error(err)
			}
			_ = f.Requests()
		})
	}
	wg.Wait()
	if len(f.Requests()) != 32 {
		t.Fatal("concurrent capture count")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Chat("123").Send(ctx, Text("cancelled")); !errors.Is(err, context.Canceled) || len(f.Requests()) != 32 {
		t.Fatal("cancellation", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.test/unexpected", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := f.RoundTrip(req)
	if resp != nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Error("unexpected response close failed")
		}
	}
	if !errors.Is(err, ErrFakeTransport) || resp != nil {
		t.Fatal("unexpected URL accepted")
	}
}

func TestOfflineFakeBounds(t *testing.T) {
	f := NewFakeTransport()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://api.telegram.org/bot123:fixture/sendMessage", io.NopCloser(strings.NewReader("x")))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := f.RoundTrip(req)
	if resp != nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Error("unexpected response close failed")
		}
	}
	if !errors.Is(err, ErrFakeTransport) || resp != nil || len(f.Requests()) != 0 {
		t.Fatal("malformed request accepted")
	}
	c := fakeFixture(t, f)
	if err := f.Reply("sendMessage", 200, make([]byte, maxResponseBytes+1)); !errors.Is(err, ErrFakeTransport) {
		t.Fatal("oversized fixture accepted")
	}
	if err := f.ReplyResult("getMe", models.BotFullInfo{ID: 123, IsBot: true, FirstName: "Fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Initialize(t.Context()); err != nil {
		t.Fatal("typed reply", err)
	}
}

func parityOfflineFakes(t *testing.T) {
	t.Run("sent and failure", TestOfflineFake)
	t.Run("media and redaction", TestOfflineFakeMediaAndRedaction)
	t.Run("concurrency", TestOfflineFakeConcurrent)
	t.Run("bounded", TestOfflineFakeBounds)
	t.Run("nested download paths", TestFakeReviewDownloadPath)
}

func TestConsoleReviewBotID(t *testing.T) {
	for _, operation := range []string{"new-chat", "set-webhook", "unset-webhook", "debug-webhook"} {
		t.Run(operation, func(t *testing.T) {
			for _, value := range []string{"010", "0x8", "0b1000", "0o10", "1_0", "+10", "-1", "0", "9223372036854775808", " 10", ""} {
				t.Run("flag "+value, func(t *testing.T) {
					cmd := &telegraphCommand{operation: operation}
					flags := flag.NewFlagSet(cmd.Name(), flag.ContinueOnError)
					flags.SetOutput(&bytes.Buffer{})
					if err := func() error { cmd.Flags(flags); return flags.Parse([]string{"--bot=" + value}) }(); err != nil {
						// The parser may reject invalid input before Run.
						return
					}
					out := console.New(strings.NewReader("10\n"), &bytes.Buffer{}, &bytes.Buffer{})
					if id, err := cmd.storedBotID(t.Context(), out); id != 0 || !errors.Is(err, ErrInvalidInput) {
						t.Error("invalid explicit bot ID accepted or replaced by prompt")
					}
				})
			}
			for _, value := range []string{"010", "0x8", "+10", "0", "-1", "9223372036854775808"} {
				t.Run("prompt "+value, func(t *testing.T) {
					cmd := &telegraphCommand{operation: operation}
					out := console.New(strings.NewReader(value+"\n"), &bytes.Buffer{}, &bytes.Buffer{})
					if id, err := cmd.storedBotID(t.Context(), out); id != 0 || !errors.Is(err, ErrInvalidInput) {
						t.Error("invalid prompted bot ID accepted")
					}
				})
			}
			for _, tc := range []struct {
				value string
				want  int64
			}{{"8", 8}, {"10", 10}, {"9223372036854775807", 9223372036854775807}} {
				t.Run("canonical "+tc.value, func(t *testing.T) {
					cmd := &telegraphCommand{operation: operation}
					flags := flag.NewFlagSet(cmd.Name(), flag.ContinueOnError)
					flags.SetOutput(&bytes.Buffer{})
					cmd.Flags(flags)
					if err := flags.Parse([]string{"--bot=" + tc.value}); err != nil {
						t.Fatal(err)
					}
					out := console.New(nil, &bytes.Buffer{}, &bytes.Buffer{})
					if id, err := cmd.storedBotID(t.Context(), out); err != nil || id != tc.want {
						t.Fatal("canonical flag rejected", err)
					}
					prompt := console.New(strings.NewReader(tc.value+"\n"), &bytes.Buffer{}, &bytes.Buffer{})
					if id, err := (&telegraphCommand{operation: operation}).storedBotID(t.Context(), prompt); err != nil || id != tc.want {
						t.Fatal("canonical prompt rejected", err)
					}
				})
			}
		})
	}
}

func TestFakeReviewDownloadPath(t *testing.T) {
	for _, endpoint := range []string{"", "https://example.test/gateway/file/bot-assets"} {
		t.Run(endpoint, func(t *testing.T) {
			for _, path := range []string{"docs/file/bot-assets/report.txt", "file/bot-assets/report.txt", "docs/file/bot/photo.txt", "docs/report.txt"} {
				t.Run(path, func(t *testing.T) {
					f := NewFakeTransport()
					c, err := NewClientWithOptions(Bot{ID: 1, Token: "123:fixture"}, ClientOptions{Endpoint: endpoint, Transport: f})
					if err != nil {
						t.Fatal(err)
					}
					defer c.CloseIdleConnections()
					fakeReplyJSON(t, f, "getFile", `{"ok":true,"result":{"file_id":"fixture_file","file_unique_id":"unique","file_path":"`+path+`","file_size":6}}`)
					if err := f.Reply(FakeDownloadMethod, 200, []byte("binary")); err != nil {
						t.Fatal(err)
					}
					var dst bytes.Buffer
					if n, err := c.DownloadFile(t.Context(), "fixture_file", &dst); err != nil || n != 6 || dst.String() != "binary" {
						t.Fatal("valid download path failed", err)
					}
					records := f.Requests()
					if len(records) != 2 || records[1].Method != FakeDownloadMethod || records[1].BotID != 123 || records[1].FilePath != path {
						t.Fatal("download path capture mismatch")
					}
				})
			}
		})
	}
}
