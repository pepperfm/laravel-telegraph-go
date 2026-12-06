//go:build integration

package telegraph

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
)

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
