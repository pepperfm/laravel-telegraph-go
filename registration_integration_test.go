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
