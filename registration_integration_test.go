//go:build integration

package telegraph

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/laraveltest"
	"go.laravel.com/notification"
)

func TestPostgresLaravelRegistration(t *testing.T) {
	ctx, _ := postgresFixture(t)
	f := NewFakeTransport()
	p := NewWithQueue(QueueOptions{Transport: f})
	cfg := laraveltest.Config()
	cfg.App.BasePath = t.TempDir()
	socket := filepath.Join(os.Getenv("TELEGRAPH_TEST_CLUSTER"), "socket")
	u := url.URL{Scheme: "postgres", User: url.User("telegraph_test"), Host: "localhost", Path: "/telegraph_test"}
	u.RawQuery = url.Values{"host": {socket}, "port": {"5432"}, "sslmode": {"disable"}, "connect_timeout": {"3"}}.Encode()
	cfg.Database = config.Database{Connection: config.Connection{URL: u.String(), MaxConnections: 8}}
	cfg.Queue.Default = "sync"
	var handled int
	w, err := NewWebhook(WebhookConfig{BotID: 1, Secret: fixtureWebhookKey, Transport: f}, Command("start", func(ctx context.Context, e UpdateContext) error {
		if From(ctx) != p || e.Bot.ID != 1 || e.Chat == nil || e.Chat.ID != 123 || e.StoredChat == nil {
			return errors.New("fixture scope mismatch")
		}
		handled++
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	options := laravel.Options{
		Env: config.NewEnv(nil), Config: cfg, Drivers: []db.Driver{postgres.Driver},
		Packages: []laravel.Package{p},
		Register: func(r *laravel.Registrar) error {
			r.Bare(w.Routes)
			r.NotificationChannels(NewNotificationChannel(f))
			r.Commands(ConsoleCommands(f)...)
			return nil
		},
	}
	// Repeated native collection must remain side-effect-free, including opt-ins.
	for range 2 {
		migrations, err := laravel.Migrations(options)
		if err != nil || len(migrations) != 1 || migrations[0].Name != migrationName {
			t.Fatal("migration collection", err)
		}
	}
	if n, err := tableCount(ctx); err != nil || n != 0 {
		t.Fatal("registration unexpectedly created schema", err)
	}
	app, err := laravel.New(options)
	if err != nil {
		t.Fatal("combined registration", err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error("app close", err)
		}
	})
	scope := app.Context(ctx)
	if From(scope) != p || len(f.Requests()) != 0 {
		t.Fatal("service identity or construction IO")
	}
	if _, err := p.Store(scope); !errors.Is(err, ErrSchema) {
		t.Fatal("unmigrated store accepted", err)
	}
	migrations, err := laravel.Migrations(options)
	if err != nil {
		t.Fatal(err)
	}
	if err := Preflight(scope); err != nil {
		t.Fatal(err)
	}
	migrator := db.Migrator{DB: db.From(scope), Migrations: migrations}
	if _, err := migrator.Migrate(scope); err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Migrate(scope); err != nil {
		t.Fatal("repeat migrate", err)
	}
	s, err := p.Store(scope)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TELEGRAPH_FIXTURE_REGISTRATION", "123:fixture")
	call := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if err := app.Call(scope, console.New(nil, &stdout, &stderr), args...); err != nil {
			t.Fatal("registered command failed", err)
		}
		if strings.Contains(stdout.String()+stderr.String(), "123:fixture") {
			t.Fatal("credential leaked")
		}
		return stdout.String()
	}
	call("telegraph:new-bot", "-n", "--token-env=TELEGRAPH_FIXTURE_REGISTRATION")
	b, err := s.FindBotByToken(scope, "123:fixture")
	if err != nil || b.ID != 1 {
		t.Fatal("registered bot", err)
	}
	call("telegraph:new-chat", "-n", fmt.Sprintf("--bot=%d", b.ID), "--chat=123")
	chat, err := s.FindChat(scope, b.ID, "123")
	if err != nil || chat.ID <= 0 {
		t.Fatal("registered chat", err)
	}
	send := func(key, path string) int {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(startUpdate))
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set(WebhookAuthHeader, key)
		}
		out := httptest.NewRecorder()
		app.ServeHTTP(out, r)
		return out.Code
	}
	if send("", w.Path()) != 403 || send(fixtureWebhookKey, "/telegraph/bots/999/webhook") != 404 || handled != 0 {
		t.Fatal("route isolation")
	}
	if send(fixtureWebhookKey, w.Path()) != 200 || handled != 1 {
		t.Fatal("native bare route did not dispatch")
	}
	if len(f.Requests()) != 0 {
		t.Fatal("implicit Telegram request")
	}
	fakeReplyJSON(t, f, "sendMessage", `{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}}`)
	route := NotificationRoute{BotID: b.ID, ChatID: chat.ChatID}
	msg := NotificationMessage{Text: "native registration"}
	if err := notification.Send(scope, integrationNotice{msg}, integrationRecipient{route}); err != nil {
		t.Fatal("registered notification channel", err)
	}
	job, err := NewQueuedRequest(route, msg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := job.Dispatch(scope); err != nil {
		t.Fatal("registered sync job", err)
	}
	if len(f.Requests()) != 2 || !f.Sent("sendMessage", map[string]string{"chat_id": "123", "text": "native registration"}) {
		t.Fatal("registered integrations wire")
	}
	// Store resolves the current writer and transaction, not a process-global DB.
	rollback := errors.New("fixture rollback")
	err = db.Transaction(scope, func(tx context.Context) error {
		scoped, err := From(tx).Store(tx)
		if err != nil {
			return err
		}
		if _, _, err := scoped.FirstOrCreateChat(tx, b.ID, "999", nil); err != nil {
			return err
		}
		if _, err := scoped.FindChat(tx, b.ID, "999"); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal("transaction scope", err)
	}
	if _, err := s.FindChat(scope, b.ID, "999"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("transaction escaped", err)
	}
}

func registerLaravelParity(t *testing.T) {
	t.Run("laravel-registration", func(t *testing.T) {
		t.Run("base registration", TestPackageRegistration)
		t.Run("scope and invalid registration", TestRegistrationBoundary)
		t.Run("native composition", TestPostgresLaravelRegistration)
		t.Run("adoption", TestPostgresAdoption)
	})
}

type consoleFixture struct {
	ctx   context.Context
	app   *laravel.App
	store *Store
	fake  *FakeTransport
}

func newConsoleFixture(t *testing.T) consoleFixture {
	t.Helper()
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	cfg := laraveltest.Config()
	cfg.App.BasePath = t.TempDir()
	socket := filepath.Join(os.Getenv("TELEGRAPH_TEST_CLUSTER"), "socket")
	u := url.URL{Scheme: "postgres", User: url.User("telegraph_test"), Host: "localhost", Path: "/telegraph_test"}
	u.RawQuery = url.Values{"host": {socket}, "port": {"5432"}, "sslmode": {"disable"}, "connect_timeout": {"3"}}.Encode()
	cfg.Database = config.Database{Connection: config.Connection{URL: u.String(), MaxConnections: 8}}
	f := NewFakeTransport()
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(nil), Config: cfg, Drivers: []db.Driver{postgres.Driver},
		Packages: []laravel.Package{New()},
		Commands: ConsoleCommands(f),
	})
	if err != nil {
		t.Fatal("console fixture application", err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error("app close", err)
		}
	})
	return consoleFixture{ctx: app.Context(ctx), app: app, store: fixtureStore(t, ctx, conn), fake: f}
}

func (f consoleFixture) call(ctx context.Context, input string, args ...string) (string, string, error) {
	var stdout, stderr bytes.Buffer
	c := console.New(nil, &stdout, &stderr)
	if input != "" {
		c.Input = strings.NewReader(input)
	}
	err := f.app.Call(ctx, c, args...)
	return stdout.String(), stderr.String(), err
}

func TestPostgresConsoleParity(t *testing.T) {
	f := newConsoleFixture(t)
	const token = "123:fixture_console"
	const secret = fixtureWebhookKey
	t.Setenv("TELEGRAPH_FIXTURE_BOT", token)
	t.Setenv("TELEGRAPH_FIXTURE_WEBHOOK", secret)
	check := func(input string, wantErr bool, args ...string) string {
		t.Helper()
		stdout, stderr, err := f.call(f.ctx, input, args...)
		joined := stdout + stderr
		if err != nil {
			joined += err.Error()
		}
		for _, s := range []string{token, secret, "fixture-private-diagnostic", "private.example.test"} {
			if strings.Contains(joined, s) {
				t.Fatal("console output leaked fixture")
			}
		}
		if (err != nil) != wantErr {
			t.Fatalf("command %s unexpected result: %v", args[0], err)
		}
		return stdout
	}
	// No implicit calls or destructive defaults, including missing secret input.
	check("", true, "telegraph:new-bot", "-n")
	check("", true, "telegraph:new-bot", "-n", "--token-env=TELEGRAPH_FIXTURE_MISSING")
	if f.fake.Sent("getMe", nil) {
		t.Fatal("create bot made network request")
	}
	out := check("", false, "telegraph:new-bot", "-n", "--token-env=TELEGRAPH_FIXTURE_BOT", "--name=fixture")
	if !strings.Contains(out, "created: true") {
		t.Fatal("create bot result")
	}
	b, err := f.store.FindBotByToken(f.ctx, token)
	if err != nil || b.ID <= 0 {
		t.Fatal("bot persistence", err)
	}
	botFlag := fmt.Sprintf("--bot=%d", b.ID)
	// Invalid explicit IDs must never fall back to an interactive prompt.
	for _, value := range []string{"010", "0x8", "0", "+1", ""} {
		check(fmt.Sprintf("%d\n", b.ID), true, "telegraph:unset-webhook", "--bot="+value)
	}
	if len(f.fake.Requests()) != 0 {
		t.Fatal("invalid bot ID reached transport")
	}

	out = check("", false, "telegraph:new-bot", "-n", "--token-env=TELEGRAPH_FIXTURE_BOT", "--name=changed")
	if !strings.Contains(out, "created: false") {
		t.Fatal("duplicate bot result")
	}
	again, err := f.store.FindBot(f.ctx, b.ID)
	if err != nil || again.Name == nil || *again.Name != "fixture" {
		t.Fatal("duplicate bot changed name", err)
	}
	check("", true, "telegraph:new-chat", "-n", "--chat=123")
	check("", true, "telegraph:new-chat", "-n", botFlag, "--chat=@fixture")
	out = check("", false, "telegraph:new-chat", "-n", botFlag, "--chat="+parityChatID, "--name=fixture-chat")
	if !strings.Contains(out, "created: true") {
		t.Fatal("create chat result")
	}
	chat, err := f.store.FindChat(f.ctx, b.ID, parityChatID)
	if err != nil || chat.ID <= 0 {
		t.Fatal("chat persistence", err)
	}
	out = check("", false, "telegraph:new-chat", "-n", botFlag, "--chat="+parityChatID)
	if !strings.Contains(out, "created: false") {
		t.Fatal("duplicate chat result")
	}
	if len(f.fake.Requests()) != 0 {
		t.Fatal("create commands made network request")
	}
	// Scripted secret prompt exercises the same Console.Secret API used by terminal input.
	out = check("456:fixture_prompt\n", false, "telegraph:new-bot")
	if !strings.Contains(out, "created: true") {
		t.Fatal("interactive create")
	}
	if _, err := f.store.FindBotByToken(f.ctx, "456:fixture_prompt"); err != nil {
		t.Fatal("prompt persistence", err)
	}
	target := "https://example.test" + webhookPath(b.ID)
	for _, method := range []string{"setWebhook", "deleteWebhook"} {
		if err := f.fake.ReplyResult(method, true); err != nil {
			t.Fatal(err)
		}
	}
	fakeReplyJSON(t, f.fake, "getWebhookInfo", `{"ok":true,"result":{"url":"https://private.example.test/not-a-canonical-route","has_custom_certificate":false,"pending_update_count":7,"max_connections":40,"last_error_message":"fixture-private-diagnostic"}}`)
	check("", true, "telegraph:set-webhook", "-n", botFlag, "--url="+target)
	check("", true, "telegraph:set-webhook", "-n", botFlag, "--url=https://example.test/wrong", "--secret-env=TELEGRAPH_FIXTURE_WEBHOOK")
	if len(f.fake.Requests()) != 0 {
		t.Fatal("invalid webhook sent")
	}
	check("", false, "telegraph:set-webhook", "-n", botFlag, "--url="+target, "--secret-env=TELEGRAPH_FIXTURE_WEBHOOK", "--max-connections=10")
	if !f.fake.Sent("setWebhook", map[string]string{"url": target, "secret_token": "[redacted]", "max_connections": "10"}) {
		t.Fatal("set webhook wire")
	}
	r := f.fake.Requests()[0]
	if r.Fields["drop_pending_updates"] == "true" {
		t.Fatal("implicit pending drop")
	}
	check("", false, "telegraph:unset-webhook", "-n", botFlag)
	if f.fake.Requests()[1].Fields["drop_pending_updates"] == "true" {
		t.Fatal("implicit deletion pending drop")
	}
	check("", false, "telegraph:unset-webhook", "-n", botFlag, "--drop-pending-updates")
	if !f.fake.Sent("deleteWebhook", map[string]string{"drop_pending_updates": "true"}) {
		t.Fatal("explicit pending drop missing")
	}
	out = check("", false, "telegraph:debug-webhook", "-n", botFlag)
	if !strings.Contains(out, "pending_update_count: 7") || !strings.Contains(out, "configured: true") {
		t.Fatal("debug output missing metadata")
	}
	fakeReplyJSON(t, f.fake, "deleteWebhook", `{"ok":false,"error_code":403,"description":"fixture-private-diagnostic"}`)
	_, _, err = f.call(f.ctx, "", "telegraph:unset-webhook", "-n", botFlag)
	var d *DeliveryError
	if !errors.As(err, &d) || d.Code != 403 {
		t.Fatal("console typed error lost", err)
	}
	before := len(f.fake.Requests())
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	_, _, err = f.call(ctx, "", "telegraph:debug-webhook", "-n", botFlag)
	if !errors.Is(err, context.Canceled) || len(f.fake.Requests()) != before {
		t.Fatal("console cancellation", err)
	}
}

func registerConsoleParity(t *testing.T) {
	t.Run("console-workflows", func(t *testing.T) {
		t.Run("strict bot IDs", TestConsoleReviewBotID)
		t.Run("native console", TestPostgresConsoleParity)
	})
}

func TestPostgresWebhook(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	store := fixtureStore(t, ctx, conn)
	b := fixtureBot(t, ctx, store, "123:fixture")
	handled := 0
	associate := false
	w, err := NewWebhook(WebhookConfig{BotID: b.ID, Secret: fixtureWebhookKey}, Command("start", func(ctx context.Context, e UpdateContext) error {
		handled++
		if e.Bot.ID != b.ID || e.Chat == nil || e.Chat.ID != 123 || e.Parameter != "abc" || e.StoredChat != nil {
			return errors.New("unexpected context")
		}
		if associate {
			_, _, err := e.AssociateChat(ctx, nil)
			return err
		}
		return nil
	}))
	if err != nil {
		t.Fatal("webhook init failed")
	}
	w.newClient = func(Bot, time.Duration) (*Client, error) { return &Client{}, nil }
	send := func(body string, authorized bool) int {
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, w.Path(), strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if authorized {
			r.Header.Set(WebhookAuthHeader, fixtureWebhookKey)
		}
		return invokeWebhook(w, r).Code
	}
	if send(startUpdate, false) != 403 || send("{}", true) != 400 || handled != 0 {
		t.Fatal("rejected update dispatched")
	}
	if send(startUpdate, true) != 200 || handled != 1 {
		t.Fatal("unknown chat dispatch failed")
	}
	if _, err := store.FindChat(ctx, b.ID, "123"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unexpected automatic association")
	}
	associate = true
	if send(startUpdate, true) != 200 || handled != 2 {
		t.Fatal("explicit association failed")
	}
	chat, err := store.FindChat(ctx, b.ID, "123")
	if err != nil || chat.ID <= 0 {
		t.Fatal("association not persisted")
	}
	count, err := db.SelectOne[int](ctx, "select count(*) from telegraph_chats")
	if err != nil || count != 1 {
		t.Fatal("unexpected persisted chats")
	}
	execFixture(t, ctx, "delete from telegraph_bots where id=?", b.ID)
	if send(startUpdate, true) != 403 || handled != 2 {
		t.Fatal("deleted bot accepted")
	}
}
