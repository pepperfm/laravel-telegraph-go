//go:build integration

package telegraph_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	telegraph "github.com/pepperfm/laravel-telegraph-go"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/laraveltest"
	"go.laravel.com/notification"
)

type recipient struct{ Route telegraph.NotificationRoute }

func (r recipient) TelegramRoute() telegraph.NotificationRoute { return r.Route }

type notice struct{ Message telegraph.NotificationMessage }

func (n notice) Messages(context.Context, recipient) (notification.Messages, error) {
	return notification.Messages{Channels: []any{n.Message}}, nil
}

type consumerTransport struct {
	t         *testing.T
	calls     atomic.Int32
	fail      atomic.Bool
	malformed atomic.Bool
	wait      atomic.Bool
}

func (f *consumerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls.Add(1)
	if r.URL.Scheme != "https" || r.URL.Host != "api.telegram.org" || r.Method != "POST" {
		return nil, errors.New("unexpected fixture destination")
	}
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	defer func() {
		if err := r.Body.Close(); err != nil {
			f.t.Error("fixture body close failed")
		}
	}()
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	form, err := reader.ReadForm(1 << 20)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := form.RemoveAll(); err != nil {
			f.t.Error("fixture cleanup failed")
		}
	}()
	r.Form = form.Value
	if f.wait.Load() {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	var result string
	switch filepath.Base(r.URL.Path) {
	case "sendMessage":
		if r.FormValue("chat_id") != "123" {
			f.t.Error("wrong recipient")
		}
		if r.FormValue("text") == "<b>Notice</b>" {
			if r.FormValue("parse_mode") != "HTML" || r.FormValue("link_preview_options") != `{"is_disabled":true}` || !strings.Contains(r.FormValue("reply_markup"), "action:open;id:123") {
				f.t.Error("wrong notification payload")
			}
		}
		result = `{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}`
	case "editMessageText", "editMessageReplyMarkup":
		if r.FormValue("chat_id") != "123" || r.FormValue("message_id") != "42" {
			f.t.Error("wrong callback target")
		}
		if filepath.Base(r.URL.Path) == "editMessageReplyMarkup" && r.FormValue("reply_markup") != `{"inline_keyboard":[]}` {
			f.t.Error("wrong clear keyboard")
		}
		result = `{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}`
	case "answerCallbackQuery":
		if r.FormValue("callback_query_id") != "query-id" {
			f.t.Error("wrong callback ID")
		}
		result = "true"
	default:
		return nil, errors.New("unexpected fixture operation")
	}
	body := `{"ok":true,"result":` + result + "}"
	if f.malformed.Load() {
		body = `{"ok":true,"result":{"chat":{"id":123,"type":"private"},"date":1}}`
	}
	if f.fail.Load() {
		body = `{"ok":false,"error_code":403,"description":"fixture private diagnostic"}`
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func consumerDB(t *testing.T) string {
	t.Helper()
	root := os.Getenv("TELEGRAPH_TEST_CLUSTER")
	if filepath.Dir(root) != "/tmp" || !strings.HasPrefix(filepath.Base(root), "telegraph-pg.") || root != filepath.Clean(root) {
		t.Fatal("private cluster required")
	}
	tmp, err := os.OpenRoot("/tmp")
	if err != nil {
		t.Fatal("temporary directory unavailable")
	}
	t.Cleanup(func() {
		if err := tmp.Close(); err != nil {
			t.Error("temporary directory close failed")
		}
	})
	info, err := tmp.Lstat(filepath.Base(root))
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		t.Fatal("invalid cluster")
	}
	fixture, err := tmp.OpenRoot(filepath.Base(root))
	if err != nil {
		t.Fatal("cluster directory unavailable")
	}
	t.Cleanup(func() {
		if err := fixture.Close(); err != nil {
			t.Error("cluster directory close failed")
		}
	})
	socket := filepath.Join(root, "socket")
	info, err = fixture.Lstat("socket/.s.PGSQL.5432")
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatal("missing cluster socket")
	}
	u := url.URL{Scheme: "postgres", User: url.User("telegraph_test"), Host: "localhost", Path: "/telegraph_test"}
	u.RawQuery = url.Values{"host": {socket}, "port": {"5432"}, "sslmode": {"disable"}, "connect_timeout": {"3"}}.Encode()
	return u.String()
}

func TestConsumerIntegration(t *testing.T) {
	transport := &consumerTransport{t: t}
	channel := telegraph.NewNotificationChannel(transport)
	cfg := laraveltest.Config()
	cfg.App.BasePath = t.TempDir()
	cfg.Database = config.Database{Connection: config.Connection{URL: consumerDB(t), MaxConnections: 8}}
	cfg.Queue.Default = "sync"
	offline := telegraph.NewFakeTransport()
	options := laravel.Options{
		Env: config.NewEnv(nil), Config: cfg, Drivers: []db.Driver{postgres.Driver},
		Packages: []laravel.Package{telegraph.NewWithQueue(telegraph.QueueOptions{Transport: offline})},
		Register: func(r *laravel.Registrar) error {
			r.NotificationChannels(channel)
			r.Commands(telegraph.ConsoleCommands(offline)...)
			return nil
		},
	}
	// The disposable cluster is verified before any destructive fixture SQL.
	app, err := laravel.New(options)
	if err != nil {
		t.Fatal("consumer app setup failed")
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error("app close failed")
		}
	})
	ctx := app.Context(t.Context())
	ok, err := db.SelectOne[bool](ctx, `select current_database()='telegraph_test' and current_user='telegraph_test'
 and current_setting('cluster_name')=? and inet_server_addr() is null
 and (select datdba=(select oid from pg_roles where rolname=current_user) from pg_database where datname=current_database())
 and not (select rolsuper or rolcreatedb or rolcreaterole from pg_roles where rolname=current_user)`, filepath.Base(os.Getenv("TELEGRAPH_TEST_CLUSTER")))
	if err != nil || !ok {
		t.Fatal("cluster ownership verification failed")
	}
	for _, q := range []string{"drop schema public cascade", "create schema public authorization telegraph_test"} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal("fixture schema setup failed")
		}
	}
	migrations, err := laravel.Migrations(options)
	if err != nil {
		t.Fatal("migration registration failed")
	}
	migrator := db.Migrator{DB: db.From(ctx), Migrations: migrations}
	if _, err := migrator.Migrate(ctx); err != nil {
		t.Fatal("fresh migration failed")
	}
	store, err := telegraph.From(ctx).Store(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, created, err := store.FirstOrCreateBot(ctx, "123:fixture", nil)
	if err != nil || !created {
		t.Fatal("bot creation failed")
	}
	// Use the same public APIs that an external application uses.
	c, err := telegraph.NewClientWithTransport(b, 0, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	link, err := telegraph.StartLink("example_bot", "abc")
	if err != nil || link != "https://t.me/example_bot?start=abc" {
		t.Fatal("deep link failed")
	}
	var starts, actions int
	hook, err := telegraph.NewWebhook(telegraph.WebhookConfig{BotID: b.ID, Secret: "fixture_webhook_key_123", Transport: transport, Policy: func(_ context.Context, e telegraph.UpdateContext) error {
		if e.Chat == nil || e.From == nil || e.Chat.Type != "private" || e.From.IsBot || e.From.ID != e.Chat.ID {
			return telegraph.ErrWebhookRejected
		}
		return nil
	}},
		telegraph.Command("start", func(ctx context.Context, e telegraph.UpdateContext) error {
			starts++
			if e.Parameter != "abc" || e.StoredChat != nil {
				return errors.New("unexpected start context")
			}
			_, _, err := e.AssociateChat(ctx, nil)
			return err
		}),
		telegraph.Action("open", func(ctx context.Context, e telegraph.UpdateContext) error {
			actions++
			if e.StoredChat == nil || e.Callback == nil || len(e.Callback.Params) != 1 || e.Callback.Params[0].Value != "123" {
				return errors.New("unexpected callback context")
			}
			if _, err := e.EditText(ctx, telegraph.Text("Opened")); err != nil {
				return err
			}
			if _, err := e.ReplaceKeyboard(ctx, telegraph.NewKeyboard()); err != nil {
				return err
			}
			return e.Answer(ctx, "Done", false)
		}))
	if err != nil {
		t.Fatal(err)
	}
	// Mount a real Bare route in a second application using the verified DB.
	options.Routes = laravel.Routes{Bare: hook.Routes}
	web, err := laravel.New(options)
	if err != nil {
		t.Fatal("route setup failed")
	}
	t.Cleanup(func() {
		if err := web.Close(); err != nil {
			t.Error("web close failed")
		}
	})
	send := func(body, key, path string) int {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set(telegraph.WebhookAuthHeader, key)
		}
		out := httptest.NewRecorder()
		web.ServeHTTP(out, r)
		// The package owns only the registered route. Laravel renders its
		// own 404 response for unmatched routes.
		if path == hook.Path() && out.Body.Len() != 0 {
			t.Errorf("webhook returned a body: status=%d", out.Code)
		}
		for _, private := range []string{body, key, b.Token, "fixture private diagnostic"} {
			if private != "" && strings.Contains(out.Body.String(), private) {
				t.Error("response exposed private input")
			}
		}
		return out.Code
	}
	const start = `{"update_id":1,"message":{"message_id":42,"date":1,"chat":{"id":123,"type":"private"},"from":{"id":123,"is_bot":false,"first_name":"Example"},"entities":[{"type":"bot_command","offset":0,"length":6}],"text":"/start abc"}}`
	const callback = `{"update_id":2,"callback_query":{"id":"query-id","from":{"id":123,"is_bot":false,"first_name":"Example"},"chat_instance":"instance","data":"action:open;id:123","message":{"message_id":42,"date":1,"chat":{"id":123,"type":"private"}}}}`
	const key = "fixture_webhook_key_123"
	if send(start, "", hook.Path()) != 403 || send(start, "incorrect_fixture_key", hook.Path()) != 403 || send(start, key, "/telegraph/bots/999/webhook") != 404 || send(strings.Replace(start, `"id":123,"is_bot"`, `"id":124,"is_bot"`, 1), key, hook.Path()) != 403 || starts != 0 {
		t.Fatal("unauthorized dispatch")
	}
	if _, err := store.FindChat(ctx, b.ID, "123"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unexpected chat")
	}
	if send(start, key, hook.Path()) != 200 || starts != 1 {
		t.Fatal("start flow failed")
	}
	chat, err := store.FindChat(ctx, b.ID, "123")
	if err != nil || chat.ID <= 0 {
		t.Fatal("chat association failed")
	}
	m := telegraph.HTML("<b>Notice</b>").WithoutPreview().Keyboard(telegraph.NewKeyboard().Row(telegraph.NewButton("Open").Action("open").Param("id", "123")))
	n, err := telegraph.NewNotificationMessage(m)
	if err != nil {
		t.Fatal(err)
	}
	to := recipient{telegraph.NotificationRoute{BotID: b.ID, ChatID: chat.ChatID}}
	if err := notification.Send(ctx, notice{n}, to); err != nil {
		t.Fatal(err)
	}
	if err := notification.Send(ctx, notice{n}, recipient{}); err != nil {
		t.Fatal(err)
	}
	if transport.calls.Load() != 1 {
		t.Fatal("zero route did not skip")
	}
	// Exercise the native queue serialization contract and worker delivery.
	var queued notification.QueuedMessage
	notifier, err := notification.New(notification.Options{Channels: []notification.Channel{channel}, Queue: func(_ context.Context, q notification.QueuedMessage) error { queued = q; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	if err := notifier.Queue(ctx, notice{n}, to); err != nil {
		t.Fatal(err)
	}
	if queued.Channel != telegraph.NotificationChannelName || strings.Contains(string(queued.Data), "123:fixture") || !strings.Contains(string(queued.Data), `"chat_id":"123"`) || transport.calls.Load() != 1 {
		t.Fatal("unsafe or unexpected queued payload")
	}
	if err := notifier.Deliver(ctx, queued.Channel, queued.Data); err != nil {
		t.Fatal(err)
	}
	if err := notification.Queue(ctx, notice{n}, to); err != nil {
		t.Fatal(err)
	}
	if transport.calls.Load() != 3 {
		t.Fatal("queue delivery count")
	}
	msg, err := c.ForChat(chat).Send(ctx, m)
	if err != nil || msg.ID != 42 {
		t.Fatal("direct message ID")
	}
	if send(strings.Replace(callback, "action:open;id:123", "bad;callback", 1), key, hook.Path()) != 400 || actions != 0 {
		t.Fatal("malformed callback accepted")
	}
	firstStatus := send(callback, key, hook.Path())
	secondStatus := send(callback, key, hook.Path())
	if firstStatus != 200 || secondStatus != 200 || actions != 2 || transport.calls.Load() != 10 {
		t.Fatal("callback flow/repeated update mismatch")
	}
	// A stored username must not be used as a stable notification destination.
	if _, _, err := store.FirstOrCreateChat(ctx, b.ID, "@example_channel", nil); err != nil {
		t.Fatal("username fixture setup failed")
	}
	usernameCalls := 0
	usernameChannel := telegraph.NewNotificationChannel(usernameTransport(func(r *http.Request) (*http.Response, error) {
		usernameCalls++
		if err := r.Body.Close(); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":77,"chat":{"id":-999,"type":"channel"},"date":1}}`)), Request: r}, nil
	}))
	var usernameJob notification.QueuedMessage
	usernameNotifier, err := notification.New(notification.Options{Channels: []notification.Channel{usernameChannel}, Queue: func(_ context.Context, q notification.QueuedMessage) error {
		usernameJob = q
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	usernameRecipient := recipient{telegraph.NotificationRoute{BotID: b.ID, ChatID: "@example_channel"}}
	if err := usernameNotifier.Send(ctx, notice{n}, usernameRecipient); !errors.Is(err, telegraph.ErrInvalidInput) || usernameCalls != 0 {
		t.Fatal("username notification delivered instead of rejected")
	}
	if err := usernameNotifier.Queue(ctx, notice{n}, usernameRecipient); err != nil {
		t.Fatal(err)
	}
	if err := usernameNotifier.Deliver(ctx, usernameJob.Channel, usernameJob.Data); !errors.Is(err, telegraph.ErrInvalidInput) || usernameCalls != 0 {
		t.Fatal("queued username notification delivered instead of rejected")
	}
	// Direct SDK-style username targeting remains supported.
	usernameClient, err := telegraph.NewClientWithTransport(b, 0, usernameTransport(func(r *http.Request) (*http.Response, error) {
		usernameCalls++
		if err := r.Body.Close(); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":77,"chat":{"id":-999,"type":"channel"},"date":1}}`)), Request: r}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer usernameClient.CloseIdleConnections()
	if msg, err := usernameClient.Chat("@example_channel").Send(ctx, telegraph.Text("Direct")); err != nil || msg == nil || msg.Chat.ID != -999 || usernameCalls != 1 {
		t.Fatal("direct username delivery regressed")
	}
	transport.fail.Store(true)
	err = notification.Send(ctx, notice{n}, to)
	var de *telegraph.DeliveryError
	if !errors.As(err, &de) || de.Code != 403 || strings.Contains(err.Error(), "fixture private diagnostic") || transport.calls.Load() != 11 {
		t.Fatal("delivery error or retry mismatch")
	}
	transport.fail.Store(false)
	transport.malformed.Store(true)
	msg, err = c.ForChat(chat).Send(ctx, m)
	if msg != nil || !errors.As(err, &de) || de.Kind != telegraph.ProtocolError || !de.Unknown || transport.calls.Load() != 12 {
		t.Fatal("missing message ID or retry mismatch")
	}
	transport.malformed.Store(false)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := notification.Send(cancelled, notice{n}, to); !errors.Is(err, context.Canceled) || transport.calls.Load() != 12 {
		t.Fatal("pre-cancelled notification reached transport")
	}
	transport.wait.Store(true)
	// Use a short client deadline, not a short DB deadline.
	shortClient, err := telegraph.NewClientWithTransport(b, 100*time.Millisecond, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer shortClient.CloseIdleConnections()
	if _, err := shortClient.ForChat(chat).Send(ctx, m); !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &de) || !de.Unknown || transport.calls.Load() != 13 {
		t.Fatal("timeout classification or retry mismatch")
	}
	transport.wait.Store(false)
	if err := notification.Queue(ctx, notice{telegraph.NotificationMessage{}}, to); !errors.Is(err, telegraph.ErrInvalidInput) || transport.calls.Load() != 13 {
		t.Fatal("invalid notification queued")
	}
	// Verify the additional public opt-ins from this independent module.
	if err := offline.Reply("sendMessage", 200, []byte(`{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}}`)); err != nil {
		t.Fatal(err)
	}
	request, err := telegraph.NewQueuedRequest(to.Route, telegraph.NotificationMessage{Text: "consumer fixture"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := request.Dispatch(ctx); err != nil || !offline.Sent("sendMessage", map[string]string{"chat_id": "123", "text": "consumer fixture"}) {
		t.Fatal("public standalone job", err)
	}
	if err := offline.Reply("getWebhookInfo", 200, []byte(`{"ok":true,"result":{"url":"","has_custom_certificate":false,"pending_update_count":0}}`)); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := app.Call(ctx, console.New(nil, &stdout, &stderr), "telegraph:debug-webhook", "-n", "--bot=1"); err != nil || !strings.Contains(stdout.String(), "configured: false") || len(offline.Requests()) != 2 {
		t.Fatal("public console registration", err)
	}
	if _, err := db.Exec(ctx, "delete from telegraph_bots where id=?", b.ID); err != nil {
		t.Fatal("fixture delete failed")
	}
	if err := notifier.Deliver(ctx, queued.Channel, queued.Data); !errors.Is(err, sql.ErrNoRows) || transport.calls.Load() != 13 {
		t.Fatal("stale queued route delivered")
	}
	if send(callback, key, hook.Path()) != 403 {
		t.Fatal("deleted bot accepted")
	}
	if _, err := db.Exec(ctx, "drop table telegraph_chats"); err != nil {
		t.Fatal("fixture schema failure setup failed")
	}
	if err := notifier.Deliver(ctx, queued.Channel, queued.Data); err == nil || transport.calls.Load() != 13 {
		t.Fatal("invalid schema allowed delivery")
	}
	if send(callback, key, hook.Path()) != 500 {
		t.Fatal("schema failure acknowledged")
	}
	t.Logf("consumer flow passed: %d explicit API calls", transport.calls.Load())
}

type usernameTransport func(*http.Request) (*http.Response, error)

func (f usernameTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
