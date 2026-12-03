//go:build integration

package telegraph

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
)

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
