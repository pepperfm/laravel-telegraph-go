package telegraph

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

const fixtureWebhookKey = "fixture_" + "authentication_123"
const startUpdate = `{"update_id":123,"message":{"message_id":42,"date":1,"chat":{"id":123,"type":"private"},"from":{"id":123,"is_bot":false,"first_name":"Example"},"entities":[{"type":"bot_command","offset":0,"length":6}],"text":"/start abc"}}`
const callbackUpdate = `{"update_id":124,"callback_query":{"id":"query-id","from":{"id":123,"is_bot":false,"first_name":"Example"},"chat_instance":"instance","data":"action:open;id:123","message":{"message_id":42,"date":1,"chat":{"id":123,"type":"private"}}}}`

type webhookFixtureStore struct {
	bot                                Bot
	botErr                             error
	chat                               *Chat
	opens, botReads, chatReads, writes atomic.Int32
}

func (s *webhookFixtureStore) FindBot(_ context.Context, id int64) (Bot, error) {
	s.botReads.Add(1)
	if s.botErr != nil {
		return Bot{}, s.botErr
	}
	if s.bot.ID != id {
		return Bot{}, sql.ErrNoRows
	}
	return s.bot, nil
}
func (s *webhookFixtureStore) FindChat(_ context.Context, id int64, chatID string) (Chat, error) {
	s.chatReads.Add(1)
	if s.chat == nil || s.chat.TelegraphBotID != id || s.chat.ChatID != chatID {
		return Chat{}, sql.ErrNoRows
	}
	return *s.chat, nil
}
func (s *webhookFixtureStore) FirstOrCreateChat(_ context.Context, id int64, chatID string, name *string) (Chat, bool, error) {
	s.writes.Add(1)
	return Chat{ID: 99, TelegraphBotID: id, ChatID: chatID, Name: name}, true, nil
}
func webhookFixture(t *testing.T, cfg WebhookConfig, handlers ...Registration) (*Webhook, *webhookFixtureStore) {
	t.Helper()
	if cfg.BotID == 0 {
		cfg.BotID = 1
	}
	if cfg.Secret == "" {
		cfg.Secret = fixtureWebhookKey
	}
	w, err := NewWebhook(cfg, handlers...)
	if err != nil {
		t.Fatal("webhook init failed")
	}
	store := &webhookFixtureStore{bot: Bot{ID: 1, Token: "123:fixture"}}
	w.openStore = func(context.Context) (webhookStore, error) { store.opens.Add(1); return store, nil }
	// Never construct a real Telegram client in this fixture.
	w.newClient = func(Bot, time.Duration) (*Client, error) { return &Client{}, nil }
	return w, store
}
func webhookRequest(t *testing.T, w *Webhook, body string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, w.Path(), strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(WebhookAuthHeader, fixtureWebhookKey)
	return r
}
func invokeWebhook(w http.Handler, r *http.Request) *httptest.ResponseRecorder {
	out := httptest.NewRecorder()
	w.ServeHTTP(out, r)
	return out
}

type trackedBody struct {
	io.Reader
	reads int
}

func (b *trackedBody) Read(p []byte) (int, error) { b.reads++; return b.Reader.Read(p) }
func (*trackedBody) Close() error                 { return nil }

func TestWebhookRejectedRequests(t *testing.T) {
	for _, tc := range []struct {
		name   string
		modify func(*http.Request)
		status int
	}{
		{"absent key", func(r *http.Request) { r.Header.Del(WebhookAuthHeader) }, 403},
		{"wrong key", func(r *http.Request) { r.Header.Set(WebhookAuthHeader, strings.Repeat("x", 20)) }, 403},
		{"duplicate key", func(r *http.Request) { r.Header.Add(WebhookAuthHeader, fixtureWebhookKey) }, 403},
		{"comma key", func(r *http.Request) { r.Header.Set(WebhookAuthHeader, fixtureWebhookKey+","+fixtureWebhookKey) }, 403},
		{"method", func(r *http.Request) { r.Method = http.MethodGet }, 405},
		{"other bot", func(r *http.Request) { r.URL.Path = "/telegraph/bots/2/webhook" }, 404},
		{"query", func(r *http.Request) { r.URL.RawQuery = "x=1" }, 404},
		{"type", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
		{"duplicate type", func(r *http.Request) { r.Header.Add("Content-Type", "application/json") }, 415},
		{"encoding", func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") }, 415},
		{"length", func(r *http.Request) { r.ContentLength = MaxWebhookBodyBytes + 1 }, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, store := webhookFixture(t, WebhookConfig{}, Command("start", func(context.Context, UpdateContext) error { t.Error("rejected request dispatched"); return nil }))
			r := webhookRequest(t, w, startUpdate)
			tracked := &trackedBody{Reader: r.Body}
			r.Body = tracked
			tc.modify(r)
			out := invokeWebhook(w, r)
			if out.Code != tc.status || out.Body.Len() != 0 || tracked.reads != 0 || store.opens.Load() != 0 || store.writes.Load() != 0 {
				t.Fatalf("reject status/body/read mismatch: %d", out.Code)
			}
		})
	}
}
func TestWebhookInvalidUpdates(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status int
	}{
		{"", 400}, {"null", 400}, {"{}", 400}, {"[]", 400},
		{startUpdate + "{}", 400},
		{strings.Replace(startUpdate, `"update_id":123`, `"update_id":123,"update_id":124`, 1), 400},
		{strings.Replace(startUpdate, `"update_id":123`, `"update_id":null`, 1), 400},
		{strings.Replace(startUpdate, `"update_id":123`, `"update_id":0`, 1), 400},
		{strings.Replace(startUpdate, `"message_id":42`, `"message_id":0`, 1), 400},
		{strings.Replace(startUpdate, `"date":1,`, "", 1), 400},
		{strings.Replace(startUpdate, `"is_bot":false,`, "", 1), 400},
		{strings.Replace(startUpdate, `"type":"private"`, `"type":"bad"`, 1), 400},
		{strings.Replace(callbackUpdate, `"from":{"id":123,"is_bot":false,"first_name":"Example"},`, "", 1), 400},
		{strings.Replace(callbackUpdate, "action:open;id:123", "action:open;id:1;id:2", 1), 400},
		{strings.Replace(callbackUpdate, `"message":{`, `"inline_message_id":"inline-id","message":{`, 1), 400},
		{strings.Replace(callbackUpdate, `"message":{`, `"game_short_name":"game","message":{`, 1), 400},
		{`{"update_id":123,"message":null}`, 400},
		{`{"update_id":123,"message":{},"callback_query":{}}`, 400},
		{strings.Repeat(" ", MaxWebhookBodyBytes+1), 413},
	} {
		w, store := webhookFixture(t, WebhookConfig{}, Command("start", func(context.Context, UpdateContext) error { t.Error("invalid update dispatched"); return nil }), Action("open", func(context.Context, UpdateContext) error { t.Error("invalid callback dispatched"); return nil }))
		r := webhookRequest(t, w, tc.body)
		r.ContentLength = -1
		r.TransferEncoding = []string{"chunked"}
		if out := invokeWebhook(w, r); out.Code != tc.status || out.Body.Len() != 0 || store.writes.Load() != 0 || store.chatReads.Load() != 0 {
			t.Fatalf("invalid update status %d, want %d", out.Code, tc.status)
		}
	}
}
func TestWebhookDispatch(t *testing.T) {
	cases := []struct {
		name, body, command, parameter string
		call                           bool
		chat, from, inaccessible       bool
	}{
		{"start", startUpdate, "start", "abc", true, true, true, false},
		{"addressed", strings.Replace(strings.Replace(startUpdate, "/start abc", "/start@ExampleBot abc", 1), `"length":6`, `"length":17`, 1), "start", "abc", true, true, true, false},
		{"foreign", strings.Replace(strings.Replace(startUpdate, "/start abc", "/start@OtherBot abc", 1), `"length":6`, `"length":15`, 1), "", "", false, false, false, false},
		{"unknown", strings.Replace(strings.Replace(startUpdate, "/start abc", "/unknown", 1), `"length":6`, `"length":8`, 1), "", "", false, false, false, false},
		{"group", strings.Replace(startUpdate, `"type":"private"`, `"type":"group"`, 1), "start", "abc", true, true, true, false},
		{"no sender", strings.Replace(startUpdate, `"from":{"id":123,"is_bot":false,"first_name":"Example"},`, "", 1), "start", "abc", true, true, false, false},
		{"callback", callbackUpdate, "", "", true, true, true, false},
		{"unknown action", strings.Replace(callbackUpdate, "action:open", "action:unknown", 1), "", "", false, false, false, false},
		{"inaccessible", strings.Replace(callbackUpdate, `"date":1`, `"date":0`, 1), "", "", true, true, true, true},
		{"inline", `{"update_id":125,"callback_query":{"id":"query-id","from":{"id":123,"is_bot":false,"first_name":"Example"},"chat_instance":"instance","data":"action:open;id:123","inline_message_id":"inline-id"}}`, "", "", true, false, true, false},
		{"unsupported", `{"update_id":126,"edited_message":{}}`, "", "", false, false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			handler := func(ctx context.Context, e UpdateContext) error {
				calls++
				if _, ok := ctx.Deadline(); !ok {
					t.Error("missing deadline")
				}
				if e.Bot.ID != 1 || e.StoredChat != nil || e.Update == nil || e.Client == nil || e.Command != tc.command || e.Parameter != tc.parameter || (e.Chat != nil) != tc.chat || (e.From != nil) != tc.from || (e.InaccessibleMessage != nil) != tc.inaccessible {
					t.Error("invalid context")
				}
				if tc.command == "" && (e.Callback == nil || e.Callback.Action != "open" || len(e.Callback.Params) != 1 || e.Callback.Params[0].Value != "123") {
					t.Error("callback context")
				}
				return nil
			}
			w, store := webhookFixture(t, WebhookConfig{Username: "examplebot"}, Command("start", handler), Action("open", handler))
			out := invokeWebhook(w, webhookRequest(t, w, tc.body))
			if out.Code != 200 || (calls == 1) != tc.call || calls > 1 || store.writes.Load() != 0 {
				t.Fatalf("dispatch mismatch: status=%d calls=%d", out.Code, calls)
			}
		})
	}
}
func TestWebhookConfigAndFailures(t *testing.T) {
	h := func(context.Context, UpdateContext) error { return nil }
	for _, cfg := range []WebhookConfig{{}, {BotID: 1, Secret: "short"}, {BotID: 1, Secret: strings.Repeat("x", 257)}, {BotID: 1, Secret: strings.Repeat("!", 20)}, {BotID: 1, Secret: fixtureWebhookKey, Timeout: -1}, {BotID: 1, Secret: fixtureWebhookKey, Username: "@bad"}} {
		if _, err := NewWebhook(cfg); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid config accepted")
		}
	}
	cfg := WebhookConfig{BotID: 1, Secret: fixtureWebhookKey}
	for _, rs := range [][]Registration{{Command("start", h), Command("start", h)}, {Action("open", h), Action("open", h)}, {Command("start", nil)}, {Command("/start", h)}, {Action("x;y", h)}} {
		if _, err := NewWebhook(cfg, rs...); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid registration accepted")
		}
	}
	if _, err := NewWebhook(cfg, Command("open", h), Action("open", h)); err != nil {
		t.Fatal("separate registries rejected")
	}
	for _, tc := range []struct {
		name    string
		handler UpdateHandler
		policy  UpdateHandler
		botErr  error
		status  int
	}{
		{"unknown bot", h, nil, sql.ErrNoRows, 403},
		{"db failure", h, nil, ErrPersistence, 500},
		{"policy", func(context.Context, UpdateContext) error { t.Error("policy denied handler"); return nil }, func(context.Context, UpdateContext) error { return ErrWebhookRejected }, nil, 403},
		{"handler error", func(context.Context, UpdateContext) error { return errors.New("private body") }, nil, nil, 500},
		{"panic", func(context.Context, UpdateContext) error { panic("private body") }, nil, nil, 500},
		{"timeout", func(ctx context.Context, _ UpdateContext) error { <-ctx.Done(); return ctx.Err() }, nil, nil, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, store := webhookFixture(t, WebhookConfig{Timeout: 50 * time.Millisecond, Policy: tc.policy}, Command("start", tc.handler))
			store.botErr = tc.botErr
			out := invokeWebhook(w, webhookRequest(t, w, startUpdate))
			if out.Code != tc.status || out.Body.Len() != 0 || store.writes.Load() != 0 {
				t.Fatalf("status=%d", out.Code)
			}
		})
	}
}
func TestWebhookLaravelRoute(t *testing.T) {
	var logs bytes.Buffer
	w, store := webhookFixture(t, WebhookConfig{}, Command("start", func(context.Context, UpdateContext) error { return errors.New("private body") }))
	cfg := laraveltest.Config()
	cfg.App.BasePath = t.TempDir()
	cfg.Database.URL = ""
	app, err := laravel.New(laravel.Options{Env: config.NewEnv(nil), Config: cfg, Routes: laravel.Routes{Bare: w.Routes}, Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	if err != nil {
		t.Fatal("app init failed")
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error("app close failed")
		}
	})
	r := webhookRequest(t, w, "invalid JSON")
	r.Header.Del(WebhookAuthHeader)
	body := &trackedBody{Reader: r.Body}
	r.Body = body
	if out := invokeWebhook(app, r); out.Code != 403 || body.reads != 0 || store.opens.Load() != 0 {
		t.Fatalf("framework pre-parsed rejected request: %d", out.Code)
	}
	if out := invokeWebhook(app, webhookRequest(t, w, startUpdate)); out.Code != 500 || out.Body.Len() != 0 {
		t.Fatalf("route status=%d", out.Code)
	}
	r = webhookRequest(t, w, startUpdate)
	r.Method = http.MethodGet
	if out := invokeWebhook(app, r); out.Code != 405 {
		t.Fatalf("route method status=%d", out.Code)
	}
	for _, value := range []string{fixtureWebhookKey, "123:fixture", "private body", startUpdate} {
		if strings.Contains(logs.String(), value) {
			t.Fatal("sensitive log content")
		}
	}
}
func TestWebhookConcurrentDispatch(t *testing.T) {
	var calls atomic.Int32
	w, store := webhookFixture(t, WebhookConfig{}, Command("start", func(context.Context, UpdateContext) error { calls.Add(1); return nil }))
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if invokeWebhook(w, webhookRequest(t, w, startUpdate)).Code != 200 {
				t.Error("dispatch failed")
			}
		})
	}
	wg.Wait()
	if calls.Load() != 16 || store.writes.Load() != 0 {
		t.Fatal("concurrent dispatch mismatch")
	}
}
func TestWebhookContextPrimitives(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(rw http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error("parse failed")
			rw.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/bot123:fixture/sendMessage", "/bot123:fixture/editMessageText", "/bot123:fixture/editMessageReplyMarkup":
			if r.FormValue("chat_id") != "123" {
				t.Error("wrong target")
			}
			reply(t, rw, 200, `{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}}`)
		case "/bot123:fixture/answerCallbackQuery":
			if r.FormValue("callback_query_id") != "query-id" {
				t.Error("wrong callback")
			}
			reply(t, rw, 200, `{"ok":true,"result":true}`)
		default:
			t.Error("wrong API method")
			rw.WriteHeader(400)
		}
		if err := r.MultipartForm.RemoveAll(); err != nil {
			t.Error("form cleanup")
		}
	})
	w, store := webhookFixture(t, WebhookConfig{}, Action("open", func(ctx context.Context, e UpdateContext) error {
		if _, _, err := e.AssociateChat(ctx, nil); err != nil {
			return err
		}
		if _, err := e.Reply(ctx, Text("hello")); err != nil {
			return err
		}
		if _, err := e.EditText(ctx, Text("changed")); err != nil {
			return err
		}
		if _, err := e.ReplaceKeyboard(ctx, NewKeyboard()); err != nil {
			return err
		}
		return e.Answer(ctx, "Done", false)
	}))
	w.newClient = func(Bot, time.Duration) (*Client, error) { return c, nil }
	if out := invokeWebhook(w, webhookRequest(t, w, callbackUpdate)); out.Code != 200 || calls.Load() != 4 || store.writes.Load() != 1 {
		t.Fatalf("context primitives failed: %d", out.Code)
	}
	var e UpdateContext
	if _, _, err := e.AssociateChat(t.Context(), nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid associate")
	}
	if _, err := e.Reply(t.Context(), Text("x")); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid reply")
	}
	if _, err := e.EditText(t.Context(), Text("x")); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid edit")
	}
	if _, err := e.ReplaceKeyboard(t.Context(), NewKeyboard()); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid keyboard")
	}
	if err := e.Answer(t.Context(), "x", false); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid answer")
	}
}

func TestWebhookCommandEntities(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		calls      int
		param      string
	}{
		{"command", startUpdate, 1, "abc"},
		{"no entity", strings.Replace(startUpdate, `"entities":[{"type":"bot_command","offset":0,"length":6}],`, "", 1), 0, ""},
		{"code", strings.Replace(startUpdate, "bot_command", "code", 1), 0, ""},
		{"bold", strings.Replace(startUpdate, "bot_command", "bold", 1), 0, ""},
		{"offset", strings.Replace(startUpdate, `"offset":0`, `"offset":1`, 1), 0, ""},
		{"short entity", strings.Replace(startUpdate, `"length":6`, `"length":5`, 1), 0, ""},
		{"long entity", strings.Replace(startUpdate, `"length":6`, `"length":10`, 1), 0, ""},
		{"unicode parameter", strings.Replace(startUpdate, "/start abc", "/start 猫 🐈", 1), 1, "猫 🐈"},
		{"addressed", strings.Replace(strings.Replace(startUpdate, "/start abc", "/start@ExampleBot 猫", 1), `"length":6`, `"length":17`, 1), 1, "猫"},
		{"negative length", strings.Replace(startUpdate, `"length":6`, `"length":-1`, 1), 0, ""},
		{"overflow length", strings.Replace(startUpdate, `"length":6`, `"length":9223372036854775807`, 1), 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			w, store := webhookFixture(t, WebhookConfig{Username: "examplebot"}, Command("start", func(_ context.Context, e UpdateContext) error {
				calls++
				if e.Parameter != tc.param {
					t.Error("wrong parameter")
				}
				return nil
			}))
			out := invokeWebhook(w, webhookRequest(t, w, tc.body))
			if out.Code != 200 || calls != tc.calls || store.writes.Load() != 0 {
				t.Fatalf("status=%d calls=%d want=%d", out.Code, calls, tc.calls)
			}
			if tc.calls == 0 && store.chatReads.Load() != 0 {
				t.Error("ignored message resolved a chat")
			}
		})
	}
}
