package telegraph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot"
)

const fixtureMessage = `{"ok":true,"result":{"message_id":42,"chat":{"id":-9007199254740993,"type":"private"},"date":1}}`

func fixtureClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	transport := loopbackTransport(server.Listener.Addr().String())
	t.Cleanup(transport.CloseIdleConnections)
	c, err := newClient(Bot{ID: 1, Token: "123:fixture"}, server.URL, transport, 3*time.Second)
	if err != nil {
		t.Fatal("client init failed")
	}
	return c
}

func reply(t *testing.T, w http.ResponseWriter, status int, body string) {
	t.Helper()
	w.WriteHeader(status)
	if _, err := io.WriteString(w, body); err != nil {
		t.Error("response write failed")
	}
}

func TestMessagingWire(t *testing.T) {
	cases := []struct {
		name, method, body string
		fields             map[string]string
		invoke             func(*Client) error
	}{
		{"plain", "sendMessage", fixtureMessage, map[string]string{"chat_id": "-9007199254740993", "text": "plain"}, func(c *Client) error {
			msg, err := c.Chat("-9007199254740993").Send(t.Context(), Text("plain"))
			if err == nil && (msg == nil || msg.ID != 42) {
				t.Error("missing typed message ID")
			}
			return err
		}},
		{"html", "sendMessage", fixtureMessage, map[string]string{"chat_id": "-9007199254740993", "text": "<b>hello</b>", "parse_mode": "HTML", "link_preview_options": `{"is_disabled":true}`, "reply_markup": `{"inline_keyboard":[[{"text":"Open","callback_data":"action:open;id:123"}]]}`}, func(c *Client) error {
			_, err := c.ForChat(Chat{ChatID: "-9007199254740993", TelegraphBotID: 1}).Send(t.Context(), HTML("<b>hello</b>").WithoutPreview().Keyboard(NewKeyboard().Row(NewButton("Open").Action("open").Param("id", "123"))))
			return err
		}},
		{"edit", "editMessageText", fixtureMessage, map[string]string{"chat_id": "-9007199254740993", "message_id": "42", "text": "changed"}, func(c *Client) error {
			r, err := c.Chat("-9007199254740993").EditText(t.Context(), 42, Text("changed"))
			if err == nil && (r.Inline || r.Message == nil || r.Message.ID != 42) {
				t.Error("wrong edit result")
			}
			return err
		}},
		{"clear", "editMessageReplyMarkup", fixtureMessage, map[string]string{"chat_id": "-9007199254740993", "message_id": "42", "reply_markup": `{"inline_keyboard":[]}`}, func(c *Client) error {
			_, err := c.Chat("-9007199254740993").ReplaceKeyboard(t.Context(), 42, NewKeyboard())
			return err
		}},
		{"inline text", "editMessageText", `{"ok":true,"result":true}`, map[string]string{"inline_message_id": "inline-id", "text": "changed", "reply_markup": `{"inline_keyboard":[]}`}, func(c *Client) error {
			r, err := c.EditInlineText(t.Context(), "inline-id", Text("changed").Keyboard(NewKeyboard()))
			if err == nil && (!r.Inline || r.Message != nil) {
				t.Error("wrong inline result")
			}
			return err
		}},
		{"inline keyboard", "editMessageReplyMarkup", `{"ok":true,"result":true}`, map[string]string{"inline_message_id": "inline-id", "reply_markup": `{"inline_keyboard":[]}`}, func(c *Client) error {
			r, err := c.ReplaceInlineKeyboard(t.Context(), "inline-id", NewKeyboard())
			if err == nil && !r.Inline {
				t.Error("wrong inline result")
			}
			return err
		}},
		{"answer", "answerCallbackQuery", `{"ok":true,"result":true}`, map[string]string{"callback_query_id": "query-id", "text": "Done", "show_alert": "true"}, func(c *Client) error {
			return c.AnswerCallback(t.Context(), bot.AnswerCallbackQueryParams{CallbackQueryID: "query-id", Text: "Done", ShowAlert: true})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != "/bot123:fixture/"+tc.method {
					t.Error("wrong method or path")
				}
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					t.Error("multipart parse failed")
					w.WriteHeader(400)
					return
				}
				if len(r.MultipartForm.Value) != len(tc.fields) {
					t.Errorf("unexpected field count: %d", len(r.MultipartForm.Value))
				}
				for key, want := range tc.fields {
					vals := r.MultipartForm.Value[key]
					if len(vals) != 1 || vals[0] != want {
						t.Errorf("field %s mismatch", key)
					}
				}
				if err := r.MultipartForm.RemoveAll(); err != nil {
					t.Error("multipart cleanup failed")
				}
				reply(t, w, 200, tc.body)
			})
			if calls.Load() != 0 {
				t.Fatal("constructor performed network call")
			}
			if err := tc.invoke(c); err != nil {
				t.Fatal(err)
			}
			if calls.Load() != 1 {
				t.Fatal("unexpected request count")
			}
		})
	}
}

func TestDeliveryFailures(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		body        string
		kind        ErrorKind
		code, retry int
		unknown     bool
		cause       error
	}{
		{"api bad request", 200, `{"ok":false,"error_code":400,"description":"private body 123:fixture"}`, APIError, 400, 0, false, bot.ErrorBadRequest},
		{"forbidden", 403, `{"ok":false,"error_code":403,"description":"private body"}`, APIError, 403, 0, false, bot.ErrorForbidden},
		{"rate limit", 429, `{"ok":false,"error_code":429,"parameters":{"retry_after":17}}`, APIError, 429, 17, false, bot.ErrorTooManyRequests},
		{"api rate limit", 200, `{"ok":false,"error_code":429,"parameters":{"retry_after":5}}`, APIError, 429, 5, false, bot.ErrorTooManyRequests},
		{"gateway", 502, "private body", HTTPError, 0, 0, true, nil},
		{"false http success", 500, fixtureMessage, HTTPError, 0, 0, true, nil},
		{"redirect", 307, fixtureMessage, HTTPError, 0, 0, true, nil},
		{"malformed", 200, "{private body 123:fixture", ProtocolError, 0, 0, true, nil},
		{"duplicate ok", 200, `{"ok":false,"error_code":400,"ok":true,"result":{"message_id":42,"chat":{"id":123},"date":1}}`, ProtocolError, 0, 0, true, nil},
		{"success with error code", 200, `{"ok":true,"error_code":400,"result":{"message_id":42,"chat":{"id":123},"date":1}}`, ProtocolError, 0, 0, true, nil},
		{"failure with result", 200, `{"ok":false,"error_code":400,"result":{"message_id":42,"chat":{"id":123},"date":1}}`, ProtocolError, 0, 0, true, nil},
		{"failure with result non2xx", 400, `{"ok":false,"error_code":400,"result":true}`, ProtocolError, 0, 0, true, nil},
		{"duplicate result", 200, `{"ok":true,"result":false,"result":{"message_id":42,"chat":{"id":123},"date":1}}`, ProtocolError, 0, 0, true, nil},
		{"duplicate result member", 200, `{"ok":true,"result":{"message_id":1,"message_id":42,"chat":{"id":123},"date":1}}`, ProtocolError, 0, 0, true, nil},
		{"duplicate retry metadata", 429, `{"ok":false,"error_code":429,"parameters":{"retry_after":1,"retry_after":17}}`, ProtocolError, 0, 0, true, nil},
		{"case variant result", 200, `{"ok":true,"result":{"message_id":1,"chat":{"id":123},"date":1},"Result":{"message_id":42,"chat":{"id":123},"date":1}}`, ProtocolError, 0, 0, true, nil},
		{"success with zero error code", 200, `{"ok":true,"error_code":0,"result":{"message_id":42,"chat":{"id":123},"date":1}}`, ProtocolError, 0, 0, true, nil},
		{"success with null error code", 200, `{"ok":true,"error_code":null,"result":{"message_id":42,"chat":{"id":123},"date":1}}`, ProtocolError, 0, 0, true, nil},
		{"success with error parameters", 200, `{"ok":true,"parameters":{"retry_after":17},"result":{"message_id":42,"chat":{"id":123},"date":1}}`, ProtocolError, 0, 0, true, nil},
		{"missing ok", 200, `{"result":{"message_id":42}}`, ProtocolError, 0, 0, true, nil},
		{"missing result", 200, `{"ok":true}`, ProtocolError, 0, 0, true, nil},
		{"null result", 200, `{"ok":true,"result":null}`, ProtocolError, 0, 0, true, nil},
		{"empty result", 200, `{"ok":true,"result":{}}`, ProtocolError, 0, 0, true, nil},
		{"invalid id", 200, `{"ok":true,"result":{"message_id":0,"chat":{"id":123}}}`, ProtocolError, 0, 0, true, nil},
		{"wrong chat", 200, fixtureMessage, ProtocolError, 0, 0, true, nil},
		{"wrong type", 200, `{"ok":true,"result":true}`, ProtocolError, 0, 0, true, nil},
		{"too large", 200, strings.Repeat("x", maxResponseBytes+1), ProtocolError, 0, 0, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.status == 307 {
					w.Header().Set("Location", "http://127.0.0.1:1/unexpected")
				}
				reply(t, w, tc.status, tc.body)
			})
			msg, err := c.Chat("123").Send(t.Context(), Text("private body"))
			var de *DeliveryError
			if msg != nil || !errors.As(err, &de) {
				t.Fatal("expected safe typed failure with no result")
			}
			if de.Kind != tc.kind || de.Code != tc.code || de.RetryAfter != tc.retry || de.Unknown != tc.unknown {
				t.Fatalf("unexpected error classification: %+v", de)
			}
			if tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatal("safe sentinel lost")
			}
			for _, out := range []string{fmt.Sprint(err), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err), fmt.Sprintf("%#v", c)} {
				if strings.Contains(out, "123:fixture") || strings.Contains(out, "private body") {
					t.Fatal("sensitive diagnostic leaked")
				}
			}
			if calls.Load() != 1 {
				t.Fatal("unexpected retry")
			}
		})
	}
}

func TestMessagingValidation(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); reply(t, w, 200, fixtureMessage) })
	for _, fn := range []func() error{
		func() error { _, err := c.Chat("0").Send(t.Context(), Text("x")); return err },
		func() error { _, err := c.Chat("123").Send(t.Context(), Text("")); return err },
		func() error {
			_, err := c.Chat("123").Send(t.Context(), Text("x").Keyboard(NewKeyboard().Row(NewButton("X"))))
			return err
		},
		func() error {
			_, err := c.ForChat(Chat{ChatID: "123", TelegraphBotID: 2}).Send(t.Context(), Text("x"))
			return err
		},
		func() error { _, err := c.Chat("123").EditText(t.Context(), 0, Text("x")); return err },
		func() error { return c.AnswerCallback(t.Context(), bot.AnswerCallbackQueryParams{}) },
	} {
		err := fn()
		var de *DeliveryError
		if !errors.As(err, &de) || de.Kind != ValidationError || de.Unknown || !errors.Is(err, ErrInvalidInput) {
			t.Fatal("validation failure not distinguished")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := c.Chat("123").Send(ctx, Text("x"))
	var de *DeliveryError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &de) || de.Unknown {
		t.Fatal("pre-cancel failure incorrect")
	}
	if calls.Load() != 0 {
		t.Fatal("validation made request")
	}
	for _, value := range []string{"", "123:bad/path", "123:bad?query", "123:bad#fragment", "123:bad%2f"} {
		if _, err := NewClient(Bot{Token: value}, 0); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("unsafe token accepted")
		}
	}
}

func TestMessagingCancellation(t *testing.T) {
	started := make(chan struct{}, 1)
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		blockingHandler(started)(w, r)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := c.Chat("123").Send(ctx, Text("x")); result <- err }()
	select {
	case <-started:
		cancel()
	case <-ctx.Done():
		t.Fatal("request did not start")
	}
	select {
	case err := <-result:
		var de *DeliveryError
		if !errors.Is(err, context.Canceled) || !errors.As(err, &de) || !de.Unknown {
			t.Fatal("in-flight cancellation lost")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("cancel did not return")
	}
	if calls.Load() != 1 {
		t.Fatal("unexpected retry")
	}
}

func TestConcurrentBuilders(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error("parse failed")
			w.WriteHeader(400)
			return
		}
		var data struct {
			InlineKeyboard [][]struct {
				CallbackData string `json:"callback_data"`
			} `json:"inline_keyboard"`
		}
		if err := json.Unmarshal([]byte(r.FormValue("reply_markup")), &data); err != nil || len(data.InlineKeyboard) != 1 || len(data.InlineKeyboard[0]) != 1 {
			t.Error("invalid markup")
		} else if data.InlineKeyboard[0][0].CallbackData != "action:open;id:"+r.FormValue("text") {
			t.Error("shared builder mutated")
		}
		if err := r.MultipartForm.RemoveAll(); err != nil {
			t.Error("multipart cleanup failed")
		}
		reply(t, w, 200, fixtureMessage)
	})
	b := NewButton("Open").Action("open")
	base := NewKeyboard()
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			id := fmt.Sprint(i)
			m := Text(id).Keyboard(base.Row(b.Param("id", id)))
			if _, err := c.Chat("-9007199254740993").Send(t.Context(), m); err != nil {
				t.Error("send failed")
			}
		})
	}
	wg.Wait()
	if calls.Load() != 12 {
		t.Fatal("unexpected concurrent call count")
	}
}

func TestInvalidEditResults(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		inline     bool
	}{
		{"chat true", `{"ok":true,"result":true}`, false},
		{"inline message", fixtureMessage, true},
		{"wrong message id", fixtureMessage, false},
		{"null inline", `{"ok":true,"result":null}`, true},
		{"false inline", `{"ok":true,"result":false}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, tc.body) })
			var r EditResult
			var err error
			if tc.inline {
				r, err = c.EditInlineText(t.Context(), "id", Text("x"))
			} else {
				r, err = c.Chat("-9007199254740993").EditText(t.Context(), 43, Text("x"))
			}
			var de *DeliveryError
			if !errors.As(err, &de) || de.Kind != ProtocolError || r.Message != nil || r.Inline {
				t.Fatal("invalid edit accepted")
			}
		})
	}
	c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, `{"ok":true,"result":false}`) })
	var de *DeliveryError
	if err := c.AnswerCallback(t.Context(), bot.AnswerCallbackQueryParams{CallbackQueryID: "id"}); !errors.As(err, &de) || de.Kind != ProtocolError {
		t.Fatal("false callback acknowledgement accepted")
	}
}

type failingTransport struct {
	calls  atomic.Int32
	replay atomic.Bool
}

func (f *failingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls.Add(1)
	if req.GetBody != nil {
		f.replay.Store(true)
	}
	if err := req.Body.Close(); err != nil {
		return nil, err
	}
	return nil, errors.New("private body 123:fixture")
}
func TestMessagingTransportFailure(t *testing.T) {
	transport := &failingTransport{}
	c, err := newClient(Bot{ID: 1, Token: "123:fixture"}, telegramEndpoint, transport, time.Second)
	if err != nil {
		t.Fatal("constructor failed")
	}
	m, err := c.Chat("123").Send(t.Context(), Text("private body"))
	var de *DeliveryError
	if m != nil || !errors.As(err, &de) || de.Kind != TransportError || !de.Unknown {
		t.Fatal("transport failure classification")
	}
	if strings.Contains(err.Error(), "private body") || strings.Contains(err.Error(), "123:fixture") || transport.calls.Load() != 1 || transport.replay.Load() {
		t.Fatal("unsafe error or retry")
	}
}
func TestMessagingDeadline(t *testing.T) {
	started := make(chan struct{}, 1)
	c := fixtureClient(t, blockingHandler(started))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	m, err := c.Chat("123").Send(ctx, Text("x"))
	var de *DeliveryError
	if m != nil || !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &de) || !de.Unknown {
		t.Fatal("deadline classification")
	}
	select {
	case <-started:
	default:
		t.Fatal("deadline expired before request arrived")
	}
}

func TestKeyboardValueBuilders(t *testing.T) {
	base := NewButton("Open").Action("open").Param("id", "123")
	left := base.Param("option", "a")
	right := base.Param("option", "b")
	row := []Button{left, right}
	original := NewKeyboard().Row(row...)
	row[0] = NewButton("Mutated")
	extended := original.Row(NewButton("Site").URL("https://example.com"))
	markup, err := extended.Markup()
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(markup)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"inline_keyboard":[[{"text":"Open","callback_data":"action:open;id:123;option:a"},{"text":"Open","callback_data":"action:open;id:123;option:b"}],[{"text":"Site","url":"https://example.com"}]]}`
	if string(encoded) != want {
		t.Fatalf("wire keyboard mismatch: %s", encoded)
	}
	markup.InlineKeyboard[0][0].Text = "modified result"
	flat, err := extended.Flatten().Markup()
	if err != nil || len(flat.InlineKeyboard) != 3 || flat.InlineKeyboard[0][0].Text != "Open" || flat.InlineKeyboard[1][0].CallbackData != "action:open;id:123;option:b" {
		t.Fatal("flatten order or aliasing")
	}
	old, err := original.Markup()
	if err != nil || len(old.InlineKeyboard) != 1 || old.InlineKeyboard[0][0].Text != "Open" {
		t.Fatal("original mutated")
	}
	empty, err := NewKeyboard().Markup()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(empty)
	if err != nil || string(data) != `{"inline_keyboard":[]}` {
		t.Fatal("empty keyboard must be []")
	}
}
func TestInvalidKeyboard(t *testing.T) {
	for _, b := range []Button{
		NewButton(""), NewButton("X"), NewButton("X").URL("https://example.com").Action("x"),
		NewButton("X").URL("javascript:alert(1)"), NewButton("X").URL("https://user:pass@example.com"),
		NewButton("X").URL("https://example.com").Param("x", "y"),
		NewButton("X").Action("x").Param("x", "1").Param("x", "2"),
	} {
		if _, err := NewKeyboard().Row(b).Markup(); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid button accepted")
		}
	}
	if _, err := NewKeyboard().Row().Markup(); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("empty row accepted")
	}
}

func TestCallbackCodec(t *testing.T) {
	params := []CallbackParam{{" id ", " 123 "}, {"empty", ""}, {"lang", "猫"}}
	data, err := EncodeCallback(" open ", params...)
	if err != nil || data != "action:open;id:123;empty:;lang:猫" {
		t.Fatalf("legacy encoding mismatch: %v", err)
	}
	decoded, err := DecodeCallback(data)
	want := Callback{Action: "open", Params: []CallbackParam{{"id", "123"}, {"empty", ""}, {"lang", "猫"}}}
	if err != nil || !reflect.DeepEqual(decoded, want) {
		t.Fatal("decode mismatch")
	}
	for _, tc := range []struct {
		name, value string
		valid       bool
	}{
		{"64 bytes", strings.Repeat("x", 57), true},
		{"65 bytes", strings.Repeat("x", 58), false},
		{"unicode64", strings.Repeat("猫", 19), true},
		{"unicode67", strings.Repeat("猫", 20), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := EncodeCallback(tc.value)
			if (err == nil) != tc.valid {
				t.Fatal("unexpected encoding limit")
			}
			if tc.valid {
				if len(s) != 64 {
					t.Fatal("fixture byte count")
				}
				if _, err := DecodeCallback(s); err != nil {
					t.Fatal("valid limit rejected")
				}
			}
		})
	}
	for _, raw := range []string{"", "x:a", "action:", "action:a;", "action:a;x", "action:a;x:1;x:2", "action:a;action:b", "action:a;x:a:b", "action:a;x: a", "action:a;:x", "action:a;x:\x00", "action:\xff", "action:" + strings.Repeat("x", 58)} {
		if _, err := DecodeCallback(raw); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid callback accepted")
		}
	}
	for _, p := range []CallbackParam{{"action", "b"}, {"x:y", "a"}, {"x", "a;b"}, {"x", "a:b"}, {"", "a"}} {
		if _, err := EncodeCallback("a", p); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid parameter accepted")
		}
	}
}
