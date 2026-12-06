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

	"github.com/go-telegram/bot/models"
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

func TestWebhookReviewMalformedTypedUpdates(t *testing.T) {
	const chat = `{"id":123,"type":"private"}`
	const user = `{"id":123,"first_name":"Example","is_bot":false}`
	const noFlag = `{"id":123,"first_name":"Example"}`
	const reaction = `"message_reaction":{"chat":` + chat + `,"message_id":42,"user":` + user + `,"date":1,`
	cases := []struct{ name, body string }{
		{"inline missing bot flag", `"inline_query":{"id":"fixture","from":` + noFlag + `,"query":"hello","offset":""}`},
		{"inline noncanonical bot flag", `"inline_query":{"id":"fixture","from":{"id":123,"first_name":"Example","IS_BOT":true},"query":"hello","offset":""}`},
		{"successful payment missing amount", `"message":{"message_id":42,"date":1,"chat":` + chat + `,"from":` + user + `,"successful_payment":{"currency":"XTR","invoice_payload":"fixture","telegram_payment_charge_id":"charge","provider_payment_charge_id":""}}`},
		{"edited missing bot flag", `"edited_message":{"message_id":42,"date":1,"chat":` + chat + `,"from":` + noFlag + `,"text":"edited"}`},
		{"precheckout missing amount", `"pre_checkout_query":{"id":"fixture","from":` + user + `,"currency":"XTR","invoice_payload":"fixture"}`},
		{"precheckout null amount", `"pre_checkout_query":{"id":"fixture","from":` + user + `,"currency":"XTR","invoice_payload":"fixture","total_amount":null}`},
		{"business missing identity", `"business_connection":{"user":` + user + `}`},
		{"business missing enabled", `"business_connection":{"id":"fixture","user":` + user + `,"user_chat_id":123,"date":1}`},
		{"unknown reaction", reaction + `"old_reaction":[],"new_reaction":[{"type":"future_reaction","content":"fixture"}]}`},
		{"missing emoji", reaction + `"old_reaction":[],"new_reaction":[{"type":"emoji"}]}`},
		{"missing custom emoji", reaction + `"old_reaction":[{"type":"custom_emoji"}],"new_reaction":[]}`},
		{"missing old reactions", reaction + `"new_reaction":[]}`},
		{"null new reactions", reaction + `"old_reaction":[],"new_reaction":null}`},
		{"invalid reaction count", `"message_reaction_count":{"chat":` + chat + `,"message_id":42,"date":1,"reactions":[{"type":{"type":"future_reaction"},"total_count":1}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var called int
			h := func(context.Context, UpdateContext) error { called++; return nil }
			w, store := webhookFixture(t, WebhookConfig{Policy: h})
			if err := w.RegisterUpdate("typed", func(*models.Update) bool { called++; return true }, h); err != nil {
				t.Fatal(err)
			}
			out := invokeWebhook(w, webhookRequest(t, w, `{"update_id":123,`+tc.body+`}`))
			if out.Code != 400 || called != 0 || store.chatReads.Load() != 0 || store.writes.Load() != 0 {
				t.Fatalf("malformed event status=%d calls=%d", out.Code, called)
			}
		})
	}
}

func TestWebhookReviewPollTimeoutBoundary(t *testing.T) {
	for _, timeout := range []time.Duration{time.Second, 1100 * time.Millisecond, 2*time.Second - 1} {
		_, err := NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{PollTimeout: timeout})
		requireInvalid(t, err)
	}
	c, err := NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{PollTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	c.CloseIdleConnections()
}

func TestWebhookReviewValidTypedUpdates(t *testing.T) {
	const user = `{"id":123,"first_name":"Example","is_bot":false}`
	const chat = `{"id":123,"type":"private"}`
	const reaction = `"message_reaction":{"chat":` + chat + `,"message_id":42,"user":` + user + `,"date":1,`
	cases := []struct {
		name, body string
		check      func(*models.Update) bool
	}{
		{"empty inline query", `"inline_query":{"id":"fixture","from":` + user + `,"query":"","offset":""}`, func(u *models.Update) bool {
			return u.InlineQuery != nil && u.InlineQuery.From != nil && !u.InlineQuery.From.IsBot && u.InlineQuery.Query == ""
		}},
		{"zero amount", `"pre_checkout_query":{"id":"fixture","from":` + user + `,"currency":"XTR","invoice_payload":"fixture","total_amount":0}`, func(u *models.Update) bool {
			return u.PreCheckoutQuery != nil && u.PreCheckoutQuery.TotalAmount == 0
		}},
		{"disabled business", `"business_connection":{"id":"fixture","user":` + user + `,"user_chat_id":123,"date":1,"is_enabled":false}`, func(u *models.Update) bool {
			return u.BusinessConnection != nil && !u.BusinessConnection.IsEnabled && u.BusinessConnection.UserChatID == 123 && u.EffectiveChat() == nil
		}},
		{"removed reaction", reaction + `"old_reaction":[{"type":"emoji","emoji":"👍"}],"new_reaction":[]}`, func(u *models.Update) bool {
			return u.MessageReaction != nil && len(u.MessageReaction.OldReaction) == 1 && len(u.MessageReaction.NewReaction) == 0
		}},
		{"paid and custom reaction", reaction + `"old_reaction":[{"type":"paid"}],"new_reaction":[{"type":"custom_emoji","custom_emoji_id":"123"}]}`, func(u *models.Update) bool {
			return u.MessageReaction != nil && u.MessageReaction.OldReaction[0].ReactionTypePaid != nil && u.MessageReaction.NewReaction[0].ReactionTypeCustomEmoji != nil
		}},
		{"zero reaction count", `"message_reaction_count":{"chat":` + chat + `,"message_id":42,"date":1,"reactions":[{"type":{"type":"emoji","emoji":"👍"},"total_count":0}]}`, func(u *models.Update) bool {
			return u.MessageReactionCount != nil && u.MessageReactionCount.Reactions[0].TotalCount == 0
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, store := webhookFixture(t, WebhookConfig{})
			var calls int
			if err := w.RegisterUpdate("typed", func(*models.Update) bool { return true }, func(_ context.Context, e UpdateContext) error {
				calls++
				if !tc.check(e.Update) {
					t.Error("valid update data lost")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			out := invokeWebhook(w, webhookRequest(t, w, `{"update_id":123,`+tc.body+`}`))
			if out.Code != 200 || calls != 1 || store.writes.Load() != 0 {
				t.Fatalf("valid event status=%d calls=%d", out.Code, calls)
			}
		})
	}
}

func TestWebhookReviewLegacyNoop(t *testing.T) {
	w, store := webhookFixture(t, WebhookConfig{})
	for _, body := range []string{
		`{"update_id":123,"edited_message":{}}`,
		`{"update_id":123,"future_update":{}}`,
	} {
		out := invokeWebhook(w, webhookRequest(t, w, body))
		if out.Code != 200 || store.writes.Load() != 0 || store.chatReads.Load() != 0 {
			t.Fatalf("legacy ignored event status=%d", out.Code)
		}
	}
}

func TestWebhookPollReviewMalformed(t *testing.T) {
	const user = `{"id":123,"first_name":"Example","is_bot":false}`
	const poll = `"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false`
	const chat = `{"id":123,"type":"private"}`
	cases := []struct{ name, body string }{
		{"id only", `"poll":{"id":"fixture"}`},
		{"missing option contents", `"poll":{"id":"fixture","question":"Question","options":[{}],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"negative count", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":-1}],"total_voter_count":-1,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"missing anonymous flag", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"total_voter_count":0,"is_closed":false,"type":"regular","allows_multiple_answers":false}`},
		{"missing option count", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A"}],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"missing total count", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"invalid kind", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"future","allows_multiple_answers":false}`},
		{"empty options", `"poll":{"id":"fixture","question":"Question","options":[],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`},
		{"answer missing ids", `"poll_answer":{"poll_id":"fixture","user":` + user + `}`},
		{"answer null ids", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":null}`},
		{"answer negative id", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":[-1]}`},
		{"answer null element", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":[null]}`},
		{"embedded poll", `"message":{"message_id":42,"date":1,"chat":` + chat + `,"poll":{"id":"fixture"}}`},
		{"embedded edited poll", `"edited_message":{"message_id":42,"date":1,"chat":` + chat + `,"poll":{` + poll + `,"allows_multiple_answers":null}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			h := func(context.Context, UpdateContext) error { calls++; return nil }
			w, store := webhookFixture(t, WebhookConfig{Policy: h})
			if err := w.RegisterUpdate("poll", func(*models.Update) bool { calls++; return true }, h); err != nil {
				t.Fatal(err)
			}
			out := invokeWebhook(w, webhookRequest(t, w, `{"update_id":123,`+tc.body+`}`))
			if out.Code != 400 || calls != 0 || store.chatReads.Load() != 0 || store.writes.Load() != 0 {
				t.Fatalf("invalid poll status=%d calls=%d", out.Code, calls)
			}
		})
	}
}

func TestWebhookPollReviewValid(t *testing.T) {
	const user = `{"id":123,"first_name":"Example","is_bot":false}`
	const chat = `{"id":123,"type":"private"}`
	const poll = `{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":0}],"total_voter_count":0,"is_closed":false,"is_anonymous":false,"type":"regular","allows_multiple_answers":false}`
	cases := []struct {
		name, body string
		check      func(*models.Update) bool
	}{
		{"zero counters and false flags", `"poll":` + poll, func(u *models.Update) bool {
			p := u.Poll
			return p != nil && p.TotalVoterCount == 0 && p.Options[0].VoterCount == 0 && !p.IsClosed && !p.IsAnonymous && !p.AllowsMultipleAnswers
		}},
		{"retracted vote", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":[]}`, func(u *models.Update) bool {
			return u.PollAnswer != nil && u.PollAnswer.OptionIDs != nil && len(u.PollAnswer.OptionIDs) == 0
		}},
		{"zero option ID", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":[0]}`, func(u *models.Update) bool {
			return u.PollAnswer != nil && len(u.PollAnswer.OptionIDs) == 1 && u.PollAnswer.OptionIDs[0] == 0
		}},
		{"persistent option ID", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_persistent_ids":["option-a"]}`, func(u *models.Update) bool {
			return u.PollAnswer != nil && len(u.PollAnswer.OptionPersistentIDs) == 1 && u.PollAnswer.OptionPersistentIDs[0] == "option-a"
		}},
		{"persistent retraction", `"poll_answer":{"poll_id":"fixture","voter_chat":` + chat + `,"option_persistent_ids":[]}`, func(u *models.Update) bool {
			return u.PollAnswer != nil && u.PollAnswer.VoterChat != nil && u.PollAnswer.OptionPersistentIDs != nil && len(u.PollAnswer.OptionPersistentIDs) == 0
		}},
		{"embedded poll", `"message":{"message_id":42,"date":1,"chat":` + chat + `,"poll":` + poll + `}`, func(u *models.Update) bool {
			return u.Message != nil && u.Message.Poll != nil && u.Message.Poll.Question == "Question"
		}},
		{"embedded edited poll", `"edited_message":{"message_id":42,"date":1,"chat":` + chat + `,"poll":` + poll + `}`, func(u *models.Update) bool {
			return u.EditedMessage != nil && u.EditedMessage.Poll != nil && u.EditedMessage.Poll.Question == "Question"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, store := webhookFixture(t, WebhookConfig{})
			var calls int
			if err := w.RegisterUpdate("poll", func(*models.Update) bool { return true }, func(_ context.Context, e UpdateContext) error {
				calls++
				if !tc.check(e.Update) {
					t.Error("valid poll payload lost")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			out := invokeWebhook(w, webhookRequest(t, w, `{"update_id":123,`+tc.body+`}`))
			if out.Code != 200 || calls != 1 || store.writes.Load() != 0 {
				t.Fatalf("valid poll status=%d calls=%d", out.Code, calls)
			}
		})
	}
}

func TestWebhookManagementWire(t *testing.T) {
	for _, drop := range []bool{false, true} {
		var calls atomic.Int32
		c := fixtureClient(t, func(rw http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			// The SDK omits multipart entirely for a parameterless delete.
			if r.URL.Path != "/bot123:fixture/deleteWebhook" || drop {
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					t.Error("parse failed")
					rw.WriteHeader(400)
					return
				}
			} else if r.ContentLength > 0 {
				t.Error("unexpected body on parameterless delete")
			}
			switch r.URL.Path {
			case "/bot123:fixture/setWebhook":
				if r.FormValue("url") != "https://example.com/telegraph/bots/1/webhook" || r.FormValue("secret_token") != fixtureWebhookKey || r.FormValue("allowed_updates") != `["message","callback_query"]` {
					t.Error("wrong registration payload")
				}
			case "/bot123:fixture/deleteWebhook":
			default:
				t.Error("unexpected API method")
			}
			if r.MultipartForm != nil && (r.FormValue("drop_pending_updates") == "true") != drop {
				t.Error("wrong drop pending behavior")
			}
			if r.MultipartForm != nil {
				if err := r.MultipartForm.RemoveAll(); err != nil {
					t.Error("cleanup failed")
				}
			}
			reply(t, rw, 200, `{"ok":true,"result":true}`)
		})
		if err := c.RegisterWebhook(t.Context(), "https://example.com/telegraph/bots/1/webhook", fixtureWebhookKey, drop); err != nil {
			t.Fatal(err)
		}
		if err := c.DeleteWebhook(t.Context(), drop); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 2 {
			t.Fatal("unexpected API calls")
		}
	}
}
func TestWebhookManagementValidation(t *testing.T) {
	c := fixtureClient(t, func(rw http.ResponseWriter, _ *http.Request) {
		t.Error("invalid request reached network")
		rw.WriteHeader(500)
	})
	for _, target := range []string{"http://example.com/telegraph/bots/1/webhook", "https://localhost/telegraph/bots/1/webhook", "https://127.0.0.1/telegraph/bots/1/webhook", "https://10.0.0.1/telegraph/bots/1/webhook", "https://user:pass@example.com/telegraph/bots/1/webhook", "https://example.com/telegraph/bots/1/webhook?x=1", "https://example.com/telegraph/bots/1/webhook#x", "https://example.com:1234/telegraph/bots/1/webhook", "https://example.com/other", "https://example.com/telegraph/bots/2/webhook"} {
		if err := c.RegisterWebhook(t.Context(), target, fixtureWebhookKey, false); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid URL accepted")
		}
	}
	if err := c.RegisterWebhook(t.Context(), "https://example.com/telegraph/bots/1/webhook", "short", false); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("short key accepted")
	}
}
func TestWebhookInfo(t *testing.T) {
	for _, tc := range []struct{ url, want string }{
		{"https://example.com/telegraph/bots/1/webhook", "https://example.com/telegraph/bots/1/webhook"},
		{"https://example.com/private", "[redacted]"},
		{"", ""},
	} {
		c := fixtureClient(t, func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/bot123:fixture/getWebhookInfo" {
				t.Error("unexpected API method")
			}
			body := `{"ok":true,"result":{"url":"` + tc.url + `","has_custom_certificate":false,"pending_update_count":3,"last_error_message":"private body"}}`
			reply(t, rw, 200, body)
		})
		info, err := c.WebhookInfo(t.Context())
		if err != nil || info == nil || info.URL != tc.want || info.PendingUpdateCount != 3 || strings.Contains(info.LastErrorMessage, "private") {
			t.Fatal("info metadata mismatch")
		}
	}
}

func TestWebhookInfoRequiredFields(t *testing.T) {
	for _, tc := range []struct {
		name, result string
		valid        bool
	}{
		{"disabled", `{"url":"","has_custom_certificate":false,"pending_update_count":0}`, true},
		{"empty", `{}`, false},
		{"missing url", `{"has_custom_certificate":false,"pending_update_count":0}`, false},
		{"missing certificate", `{"url":"","pending_update_count":0}`, false},
		{"missing count", `{"url":"","has_custom_certificate":false}`, false},
		{"null url", `{"url":null,"has_custom_certificate":false,"pending_update_count":0}`, false},
		{"null certificate", `{"url":"","has_custom_certificate":null,"pending_update_count":0}`, false},
		{"null count", `{"url":"","has_custom_certificate":false,"pending_update_count":null}`, false},
		{"negative count", `{"url":"","has_custom_certificate":false,"pending_update_count":-1}`, false},
		{"wrong count type", `{"url":"","has_custom_certificate":false,"pending_update_count":"0"}`, false},
		{"duplicate case", `{"url":"","URL":"https://example.com/telegraph/bots/1/webhook","has_custom_certificate":false,"pending_update_count":0}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, `{"ok":true,"result":`+tc.result+"}") })
			info, err := c.WebhookInfo(t.Context())
			if tc.valid {
				if err != nil || info == nil || info.URL != "" || info.PendingUpdateCount != 0 {
					t.Fatal("valid disabled webhook rejected")
				}
				return
			}
			var de *DeliveryError
			if info != nil || !errors.As(err, &de) || de.Kind != ProtocolError || !de.Unknown {
				t.Fatal("invalid webhook info accepted")
			}
		})
	}
}
